package gitjournal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// Bounds of the facts recorded with each ref snapshot (peeled tags, cold
// fetch facts). Past them a fact stays unknown and cold fetches of the
// repository take the hot path.
const (
	factsTimeout    = 30 * time.Second
	maxFactObjects  = 300_000 // objects of a push checked against its pack
	maxFrontierTips = 500
	maxFactIdxSize  = 32 << 20
)

// isFetchRef reports whether a ref is a branch or a tag: the refs whose
// objects the cold fetch accounts for.
func isFetchRef(name string) bool {
	return strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/tags/")
}

// readIndex parses the index of a pack written by writePack, or returns
// nil when it is too large to keep for the facts.
func readIndex(p *packFile) *git.PackIndex {
	st, err := os.Stat(p.Idx)
	if err != nil || st.Size() > maxFactIdxSize {
		return nil
	}
	b, err := os.ReadFile(p.Idx)
	if err != nil {
		return nil
	}
	x, err := git.ParsePackIndex(b)
	if err != nil || x.PackChecksum() != p.SHA {
		return nil
	}
	return x
}

// addFacts records in snap, the snapshot following prev, its peeled tags
// and the facts of the cold fetch. pack is the journal pack holding the
// objects of the seq ("" for none) and idx its index, nil when unknown.
// Failures leave the facts unknown: the snapshot is valid without them.
func (j *Journal) addFacts(ctx context.Context, path string, prev, snap *gitstore.RefsSnapshot, pack string, idx *git.PackIndex) {
	ctx, cancel := context.WithTimeout(ctx, factsTimeout)
	defer cancel()
	if err := addPeeled(ctx, path, prev, snap); err != nil {
		j.log.WarnContext(ctx, "git journal: peel refs", "path", path, "error", err)
		return
	}
	f := &gitstore.RefsFetch{Pack: pack}
	var err error
	if f.Closed, err = closedOver(ctx, path, prev, snap, idx); err != nil {
		j.log.WarnContext(ctx, "git journal: check pushed objects", "path", path, "error", err)
	}
	if f.Frontier, err = frontier(ctx, path, snap); err != nil {
		j.log.WarnContext(ctx, "git journal: find independent tips", "path", path, "error", err)
		f.Frontier = nil
	}
	snap.Fetch = f
}

// addPeeled sets snap.Peeled and snap.Complex, reusing what prev knows
// about the objects it shares with snap.
func addPeeled(ctx context.Context, path string, prev, snap *gitstore.RefsSnapshot) error {
	known := map[string]git.PeelInfo{}
	if prev != nil && prev.Known() {
		for name, oid := range prev.Refs {
			known[oid] = git.PeelInfo{Peeled: prev.Peeled[name], Complex: slices.Contains(prev.Complex, name)}
		}
	}
	var ask []string
	for _, oid := range tips(snap.Refs) {
		if _, ok := known[oid]; !ok {
			ask = append(ask, oid)
		}
	}
	got, err := git.Peel(ctx, path, ask)
	if err != nil {
		return err
	}
	peeled := map[string]string{}
	var complexRefs []string
	for name, oid := range snap.Refs {
		info, ok := known[oid]
		if !ok {
			info = got[oid]
		}
		if info.Peeled != "" {
			peeled[name] = info.Peeled
		}
		if info.Complex {
			complexRefs = append(complexRefs, name)
		}
	}
	slices.Sort(complexRefs)
	snap.Peeled, snap.Complex = peeled, complexRefs
	return nil
}

// fetchTips returns the distinct objects of the branches and tags of s.
func fetchTips(s *gitstore.RefsSnapshot) map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	for name, oid := range s.Refs {
		if isFetchRef(name) {
			out[oid] = true
		}
	}
	return out
}

// closedOver reports whether every object reachable from the branches and
// tags of snap and not from those of prev is in the pack indexed by idx.
// rev-list may list more objects than strictly needed (never fewer), which
// only makes the answer more conservative.
func closedOver(ctx context.Context, path string, prev, snap *gitstore.RefsSnapshot, idx *git.PackIndex) (bool, error) {
	before := fetchTips(prev)
	var added []string
	for oid := range fetchTips(snap) {
		if !before[oid] {
			added = append(added, oid)
		}
	}
	if len(added) == 0 {
		return true, nil
	}
	if idx == nil {
		return false, nil
	}
	exclude, err := existing(ctx, path, nil, slices.Sorted(maps.Keys(before)))
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	proc, err := git.Start(ctx, git.Cmd{RepoPath: path, Args: []string{"rev-list", "--objects", "--stdin"},
		Stdin: strings.NewReader(revInput(added, exclude)), Stdout: pw})
	if err != nil {
		return false, fmt.Errorf("list pushed objects: %w", err)
	}
	waitErr := make(chan error, 1)
	go func() {
		err := proc.Wait()
		_ = pw.CloseWithError(err)
		waitErr <- err
	}()
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	ok, n := true, 0
	for sc.Scan() {
		oid, _, _ := strings.Cut(sc.Text(), " ")
		n++
		if n > maxFactObjects || !idx.Has(oid) {
			ok = false
			break
		}
	}
	if !ok {
		cancel()
	}
	_, _ = io.Copy(io.Discard, pr)
	err = <-waitErr
	if !ok {
		return false, nil
	}
	if err := errors.Join(err, sc.Err()); err != nil {
		return false, fmt.Errorf("list pushed objects: %w", err)
	}
	return true, nil
}

// frontier returns the commits of the branches and tags of snap that no
// other branch or tag reaches; nil when unknown (a ref that is not a
// commit or a tag of a commit, too many tips).
func frontier(ctx context.Context, path string, snap *gitstore.RefsSnapshot) ([]string, error) {
	commits := map[string]bool{}
	for name, oid := range snap.Refs {
		if !isFetchRef(name) {
			continue
		}
		if slices.Contains(snap.Complex, name) {
			return nil, nil
		}
		if p := snap.Peeled[name]; p != "" {
			oid = p
		}
		commits[oid] = true
	}
	if len(commits) > maxFrontierTips {
		return nil, nil
	}
	list := make([]string, 0, len(commits))
	for c := range commits {
		list = append(list, c)
	}
	slices.Sort(list)
	if len(list) <= 1 {
		return list, nil
	}
	out, err := git.Run(ctx, path, append([]string{"merge-base", "--independent"}, list...)...)
	if err != nil {
		return nil, err
	}
	var heads []string
	for line := range strings.Lines(string(out)) {
		oid := strings.TrimSpace(line)
		if err := git.ValidateObjectID(oid); err != nil || !commits[oid] {
			return nil, fmt.Errorf("merge-base: unexpected line %q", oid)
		}
		heads = append(heads, oid)
	}
	if len(heads) == 0 {
		return nil, errors.New("merge-base: no commit")
	}
	slices.Sort(heads)
	return heads, nil
}
