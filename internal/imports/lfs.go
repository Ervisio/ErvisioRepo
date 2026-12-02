package imports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/lfs"
	"github.com/Ervisio/ErvisioRepo/internal/quota"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// Import of the Git LFS objects of a remote, for every provider: after
// the git data and the pull request heads are in, the LFS pointers
// reachable from the refs of the repository are listed, the objects the
// repository does not reference yet are asked to the batch API of the
// remote, and each one is streamed into the LFS storage, hashed and
// charged like an upload. A retried import asks only what is missing.

// LFSStore stores the LFS objects of the imports (*lfs.Server).
type LFSStore interface {
	// Missing returns the oids the repository does not reference yet.
	Missing(ctx context.Context, repoID uuid.UUID, oids []string) ([]string, error)
	// ImportObject stores size bytes of body as the object oid of the
	// repository, checking its sha256 and charging the quota.
	ImportObject(ctx context.Context, repoID uuid.UUID, oid string, size int64, body io.Reader) error
}

const (
	// lfsBatch objects per batch request: the hrefs of an answer expire,
	// so a batch is downloaded right after it is asked.
	lfsBatch   = 50
	lfsWorkers = 4
)

// stepLFS imports the LFS objects; a failure is a note, not a failed
// import: the git data is there, and the pointer files with it.
func (s *Service) stepLFS(ctx context.Context, imp dbgen.Import) error {
	store, _ := s.lfs.Load().(LFSStore)
	if store == nil {
		s.note(ctx, imp.ID, "Git LFS is not enabled on this server: only the LFS pointer files were imported")
		return nil
	}
	err := s.importLFS(ctx, imp, store)
	if err == nil || errors.Is(err, gitstore.ErrBusy) || ctx.Err() != nil {
		return err
	}
	msg := remotes.SafeError(err)
	s.o.Log.WarnContext(ctx, "import of LFS objects failed", "import", imp.ID, "repo", imp.RepoID.UUID, "error", msg)
	s.note(ctx, imp.ID, "LFS objects could not be imported: "+msg)
	return nil
}

// lfsTally counts the outcome of the objects.
type lfsTally struct {
	mu                    sync.Mutex
	done, missing, failed int
	bytes                 int64
	quotaFull             bool
	firstError            string
	invalid, alreadyHad   int
}

func (t *lfsTally) add(f func(*lfsTally)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(t)
}

func (s *Service) importLFS(ctx context.Context, imp dbgen.Import, store LFSStore) error {
	repoID := imp.RepoID.UUID
	l, err := s.o.Tier.Acquire(ctx, repoID, gitstore.Read)
	if err != nil {
		return fmt.Errorf("acquire repository: %w", err)
	}
	ptrs, err := lfs.ScanPointers(ctx, l.Path)
	l.Release()
	if err != nil {
		return err
	}
	if len(ptrs) == 0 {
		return nil
	}
	oids := make([]string, 0, len(ptrs))
	for oid := range ptrs {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	missing, err := store.Missing(ctx, repoID, oids)
	if err != nil {
		return err
	}
	t := &lfsTally{alreadyHad: len(oids) - len(missing)}
	var want []remotes.LFSObject
	var size, wanted int64
	for _, oid := range oids {
		size += max(ptrs[oid], 0)
	}
	for _, oid := range missing {
		if n := ptrs[oid]; n >= 0 {
			want = append(want, remotes.LFSObject{OID: oid, Size: n})
			wanted += n
		} else {
			t.invalid++
		}
	}
	// Every object of the repository counts: those it has are done.
	tr := importprogress.From(ctx)
	tr.Phase(importprogress.LFS)
	tr.Total(int64(len(oids)))
	tr.BytesTotal(size)
	tr.Add(int64(len(oids) - len(want)))
	tr.AddBytes(size - wanted)
	tr.Rebase()
	if len(want) == 0 {
		return nil
	}
	r, err := s.o.Remotes.OpenURL(ctx, refOf(imp), imp.Url, imp.Provider)
	if err != nil {
		return err
	}
	c, err := r.LFS(ctx)
	if err != nil {
		return err
	}
	for start := 0; start < len(want) && !t.quotaFull; start += lfsBatch {
		chunk := want[start:min(start+lfsBatch, len(want))]
		res, err := c.Batch(ctx, chunk)
		switch {
		case errors.Is(err, remotes.ErrNoLFS):
			s.note(ctx, imp.ID, fmt.Sprintf("the remote has no Git LFS server: %d LFS objects are not in the repository, only their pointer files", len(want)))
			return nil
		case errors.Is(err, remotes.ErrAuth):
			return errors.New("the LFS server of the remote asked for credentials or refused them")
		case err != nil:
			return err
		}
		s.downloadLFS(ctx, c, store, repoID, chunk, res, t)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	s.noteLFS(ctx, imp.ID, t, len(want))
	return nil
}

// downloadLFS downloads the objects of one batch answer with a few
// workers.
func (s *Service) downloadLFS(ctx context.Context, c *remotes.LFSClient, store LFSStore, repoID uuid.UUID,
	asked []remotes.LFSObject, res []remotes.LFSResult, t *lfsTally) {
	sizes := make(map[string]int64, len(asked))
	for _, o := range asked {
		sizes[o.OID] = o.Size
	}
	jobs := make(chan remotes.LFSResult)
	var wg sync.WaitGroup
	for range lfsWorkers {
		wg.Go(func() {
			for r := range jobs {
				s.downloadOne(ctx, c, store, repoID, sizes[r.OID], r, t)
			}
		})
	}
	seen := map[string]bool{}
	var todo []remotes.LFSResult
	for _, r := range res {
		if _, ok := sizes[r.OID]; ok && !seen[r.OID] { // never trust an oid that was not asked
			seen[r.OID] = true
			todo = append(todo, r)
		}
	}
	t.add(func(t *lfsTally) { t.missing += len(asked) - len(todo) })
	tr := importprogress.From(ctx)
	tr.Add(int64(len(asked) - len(todo)))
	for _, o := range asked {
		if !seen[o.OID] {
			tr.AddBytes(o.Size)
		}
	}
	for _, r := range todo {
		stop := false
		t.add(func(t *lfsTally) { stop = t.quotaFull })
		if stop || ctx.Err() != nil {
			break
		}
		jobs <- r
	}
	close(jobs)
	wg.Wait()
}

func (s *Service) downloadOne(ctx context.Context, c *remotes.LFSClient, store LFSStore, repoID uuid.UUID, size int64,
	r remotes.LFSResult, t *lfsTally) {
	// The bytes count in the progress as they arrive, the rest of the
	// object once it is done with, whatever the outcome.
	tr := importprogress.From(ctx)
	var read int64
	defer func() {
		tr.Add(1)
		tr.AddBytes(max(size, read) - read)
	}()
	if r.Error != nil {
		t.add(func(t *lfsTally) {
			if r.Error.Code == 404 || r.Error.Code == 410 {
				t.missing++
			} else {
				t.failed++
				if t.firstError == "" {
					t.firstError = fmt.Sprintf("the remote answered %d for %s", r.Error.Code, r.OID)
				}
			}
		})
		return
	}
	err := c.Download(ctx, r, func(body io.Reader) error {
		return store.ImportObject(ctx, repoID, r.OID, size, &progressReader{r: body, tr: tr, n: &read})
	})
	t.add(func(t *lfsTally) {
		switch {
		case err == nil:
			t.done++
			t.bytes += size
		case quota.IsExceeded(err):
			t.quotaFull = true
		default:
			t.failed++
			if t.firstError == "" {
				t.firstError = r.OID + ": " + remotes.SafeError(err)
			}
		}
	})
}

// progressReader reports the bytes read to the progress of the import.
type progressReader struct {
	r  io.Reader
	tr *importprogress.Tracker
	n  *int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		*p.n += int64(n)
		p.tr.AddBytes(int64(n))
	}
	return n, err
}

// noteLFS records the outcome of the import of the LFS objects.
func (s *Service) noteLFS(ctx context.Context, id uuid.UUID, t *lfsTally, asked int) {
	msg := fmt.Sprintf("Git LFS: %d of %d objects imported (%s)", t.done, asked, byteSize(t.bytes))
	if t.alreadyHad > 0 {
		msg += fmt.Sprintf(", %d already present", t.alreadyHad)
	}
	if t.missing > 0 {
		msg += fmt.Sprintf(", %d missing on the remote", t.missing)
	}
	if t.invalid > 0 {
		msg += fmt.Sprintf(", %d pointer files without a size", t.invalid)
	}
	if t.failed > 0 {
		msg += fmt.Sprintf(", %d failed (first: %s)", t.failed, t.firstError)
	}
	if t.quotaFull {
		msg += "; stopped: the storage quota of the owner is full"
	}
	s.note(ctx, id, msg)
}

func byteSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}
