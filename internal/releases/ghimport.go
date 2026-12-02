package releases

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/quota"
)

// Import of the releases of a GitHub repository and their assets
// (ghsync.Importer). The git import runs first, so the tags exist; a
// release whose tag is missing (a draft) gets no commit. Assets are
// streamed from GitHub into the release storage class, charged to the
// quota of the repository owner. Releases and assets are recorded with
// their github_import_map rows, so a retry skips what is done.

type GitHubAsset struct {
	ID          int64              `json:"id"`
	Name        string             `json:"name"`
	Label       string             `json:"label"`
	ContentType string             `json:"content_type"`
	Size        int64              `json:"size"`
	State       string             `json:"state"`
	Uploader    *ghsync.GitHubUser `json:"uploader"`
}

type GitHubRelease struct {
	ID          int64              `json:"id"`
	TagName     string             `json:"tag_name"`
	Target      string             `json:"target_commitish"`
	Name        *string            `json:"name"`
	Body        *string            `json:"body"`
	Draft       bool               `json:"draft"`
	Prerelease  bool               `json:"prerelease"`
	Author      *ghsync.GitHubUser `json:"author"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
	PublishedAt *time.Time         `json:"published_at"`
	UploadURL   string             `json:"upload_url"`
	Assets      []GitHubAsset      `json:"assets"`
}

// GitHubImporter returns the importer of the releases of a GitHub
// repository.
func (s *Service) GitHubImporter() ghsync.Importer { return releaseImporter{s} }

type releaseImporter struct{ s *Service }

func (releaseImporter) Name() string { return ghsync.ImportReleases }

// assetWorkers is how many release assets are downloaded at a time.
const assetWorkers = 3

// releaseAsset is an asset to import and its release.
type releaseAsset struct {
	rel dbgen.Release
	ga  GitHubAsset
}

func (im releaseImporter) Import(ctx context.Context, ic ghsync.ImportContext) error {
	s := im.s
	repo, err := s.q.GetRepo(ctx, ic.RepoID)
	if err != nil {
		return fmt.Errorf("get repository: %w", err)
	}
	tr := importprogress.From(ctx)
	tr.Phase(importprogress.Releases)
	var all []GitHubRelease
	if err := ghsync.Each(ctx, ic.API, ic.Repo()+"/releases", func(gr GitHubRelease) error {
		all = append(all, gr)
		return nil
	}); err != nil {
		return fmt.Errorf("import releases: %w", err)
	}
	tr.Total(int64(len(all)))
	n := 0
	var assets []releaseAsset
	for _, gr := range all {
		rel, created, err := s.importRelease(ctx, ic, gr)
		tr.Add(1)
		if err != nil {
			return fmt.Errorf("import releases: %w", err)
		}
		if rel.ID == uuid.Nil {
			continue
		}
		if created {
			n++
		}
		if len(gr.Assets) == 0 {
			continue
		}
		path := ic.Repo() + "/releases/" + strconv.FormatInt(gr.ID, 10) + "/assets"
		if err := ghsync.Each(ctx, ic.API, path, func(ga GitHubAsset) error {
			assets = append(assets, releaseAsset{rel: rel, ga: ga})
			return nil
		}); err != nil {
			return fmt.Errorf("import releases: %w", err)
		}
	}
	a, err := s.importAssets(ctx, ic, repo.Repo.OwnerID, assets)
	if err != nil {
		return fmt.Errorf("import releases: %w", err)
	}
	ic.Log.InfoContext(ctx, "github releases imported", "repo", ic.RepoID, "releases", n, "assets", a)
	return nil
}

// importAssets downloads the assets a few at a time; the first failure
// stops the others. It returns how many were imported.
func (s *Service) importAssets(ctx context.Context, ic ghsync.ImportContext, ownerID uuid.UUID, assets []releaseAsset) (int, error) {
	tr := importprogress.From(ctx)
	tr.Phase(importprogress.Assets)
	var size int64
	for _, x := range assets {
		size += max(x.ga.Size, 0)
	}
	tr.Total(int64(len(assets)))
	tr.BytesTotal(size)
	// Those an earlier attempt imported count as done at once.
	todo := make([]releaseAsset, 0, len(assets))
	for _, x := range assets {
		_, ok, err := ic.Mapped(ctx, s.q, ghsync.MapAsset, x.ga.ID)
		if err != nil {
			return 0, err
		}
		if !ok {
			todo = append(todo, x)
			continue
		}
		tr.Add(1)
		tr.AddBytes(max(x.ga.Size, 0))
	}
	tr.Rebase()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var imported atomic.Int64
	jobs := make(chan releaseAsset)
	var wg sync.WaitGroup
	for range assetWorkers {
		wg.Go(func() {
			for x := range jobs {
				ok, err := s.importAsset(ctx, ic, ownerID, x.rel, x.ga)
				tr.Add(1)
				if err != nil {
					cancel(err)
					return
				}
				if ok {
					imported.Add(1)
				}
			}
		})
	}
send:
	for _, x := range todo {
		select {
		case jobs <- x:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return int(imported.Load()), err
	}
	return int(imported.Load()), nil
}

// tagCommit returns the commit of refs/tags/<tag>, or "" when the tag does
// not exist.
func (s *Service) tagCommit(ctx context.Context, repoID uuid.UUID, tag string) (string, error) {
	if s.o.Git == nil {
		return "", nil
	}
	l, err := s.o.Git.Acquire(ctx, repoID, gitstore.Read)
	if err != nil {
		return "", fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	out, err := git.Run(ctx, l.Path, "rev-parse", "--verify", "--quiet", "--end-of-options", "refs/tags/"+tag+"^{commit}")
	if isExit1(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve tag: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// importRelease creates the release gr, or maps it to the local release of
// its tag. The zero release means gr cannot be imported.
func (s *Service) importRelease(ctx context.Context, ic ghsync.ImportContext, gr GitHubRelease) (dbgen.Release, bool, error) {
	if id, ok, err := ic.Mapped(ctx, s.q, ghsync.MapRelease, gr.ID); err != nil {
		return dbgen.Release{}, false, err
	} else if ok {
		rel, err := s.q.GetRelease(ctx, dbgen.GetReleaseParams{ID: id, RepoID: ic.RepoID})
		if errors.Is(err, pgx.ErrNoRows) {
			return dbgen.Release{}, false, nil // deleted since
		}
		if err != nil {
			return dbgen.Release{}, false, fmt.Errorf("get release: %w", err)
		}
		return rel, false, nil
	}
	return s.createImportedRelease(ctx, ic, gr, false)
}

func (s *Service) createImportedRelease(ctx context.Context, ic ghsync.ImportContext, gr GitHubRelease, sync bool) (dbgen.Release, bool, error) {
	tag := gr.TagName
	if tag == "" || len(tag) > 255 || strings.ContainsAny(tag, "\x00 ~^:?*[\\") {
		ic.Log.WarnContext(ctx, "github release skipped: unusable tag", "repo", ic.RepoID, "release", gr.ID)
		return dbgen.Release{}, false, nil
	}
	sha, err := s.tagCommit(ctx, ic.RepoID, tag)
	if err != nil {
		return dbgen.Release{}, false, err
	}
	if sync && sha == "" {
		return dbgen.Release{}, false, nil
	}
	author, ext, body, err := ic.Author(ctx, gr.Author, ptrStr(gr.Body), 125000)
	if err != nil {
		return dbgen.Release{}, false, err
	}
	if sync {
		body = ghsync.Clip(ptrStr(gr.Body), 125000)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return dbgen.Release{}, false, fmt.Errorf("release id: %w", err)
	}
	published := ghsync.TimePtr(gr.PublishedAt)
	if gr.Draft {
		published = ghsync.TimePtr(nil)
	}
	createdAt := gr.CreatedAt
	if sync && createdAt.IsZero() {
		createdAt = published.Time
	}
	createdStamp := ghsync.Stamp(createdAt)
	updated := createdStamp
	if published.Valid {
		updated = published
	}
	if sync && !gr.UpdatedAt.IsZero() && gr.UpdatedAt.After(updated.Time) {
		updated = ghsync.Time(gr.UpdatedAt)
	}
	var rel dbgen.Release
	created := false
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		var err error
		rel, err = q.ImportRelease(ctx, dbgen.ImportReleaseParams{ID: id, RepoID: ic.RepoID, Tag: tag,
			Name: ghsync.Clip(ptrStr(gr.Name), 255), Body: body, Draft: gr.Draft, Prerelease: gr.Prerelease,
			Target: ghsync.Clip(gr.Target, 255), CommitSha: sha, AuthorID: author, ExternalAuthorID: ext,
			CreatedAt: createdStamp, UpdatedAt: updated, PublishedAt: published})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if rel, err = q.GetReleaseByTag(ctx, dbgen.GetReleaseByTagParams{RepoID: ic.RepoID, Tag: tag}); err != nil {
				return fmt.Errorf("get release by tag: %w", err)
			}
		case err != nil:
			return fmt.Errorf("import release: %w", err)
		default:
			created = true
		}
		return ic.Remember(ctx, q, ghsync.MapRelease, gr.ID, rel.ID)
	})
	return rel, created, err
}

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// importAsset streams the GitHub asset ga into the storage of rel.
// Assets too large, beyond the quota or whose name is taken are skipped
// with a warning.
func (s *Service) importAsset(ctx context.Context, ic ghsync.ImportContext, ownerID uuid.UUID, rel dbgen.Release, ga GitHubAsset) (bool, error) {
	if _, ok, err := ic.Mapped(ctx, s.q, ghsync.MapAsset, ga.ID); err != nil || ok {
		return false, err
	}
	return s.storeGitHubAsset(ctx, ic, ownerID, rel, ga)
}

func (s *Service) storeGitHubAsset(ctx context.Context, ic ghsync.ImportContext, ownerID uuid.UUID, rel dbgen.Release, ga GitHubAsset) (bool, error) {
	if ga.Size < 0 {
		ic.Log.WarnContext(ctx, "github release asset skipped", "repo", ic.RepoID, "tag", rel.Tag, "asset", ga.Name,
			"reason", "negative size")
		return false, nil
	}
	path := ic.Repo() + "/releases/assets/" + strconv.FormatInt(ga.ID, 10)
	ok, err := s.storeImportedAsset(ctx, ic, ownerID, rel, ga, func(ctx context.Context, fn func(io.Reader, int64) error) error {
		return ic.API.Download(ctx, path, func(body io.Reader) error { return fn(body, ga.Size) })
	})
	if errors.Is(err, ErrAssetSkipped) {
		ic.Log.WarnContext(ctx, "github release asset skipped", "repo", ic.RepoID, "tag", rel.Tag, "reason", err.Error())
		return false, nil
	}
	return ok, err
}

// ImportRelease creates the release gr (of GitHub, or of another provider
// in its shape: GitHubRelease.ID is the key of the import map), or maps it
// to the local release of its tag; created is false when an earlier
// attempt imported it. The zero release means gr cannot be imported (an
// unusable tag) or was deleted since. Its Assets are not read: each one
// goes through ImportAsset.
func (s *Service) ImportRelease(ctx context.Context, ic ghsync.ImportContext, gr GitHubRelease) (rel dbgen.Release, created bool, err error) {
	return s.importRelease(ctx, ic, gr)
}

// Download streams a file to fn with its size, -1 when the server did not
// announce it.
type Download func(ctx context.Context, fn func(body io.Reader, size int64) error) error

// ErrAssetSkipped: an imported asset was left out (invalid name, larger
// than the asset size limit or of unknown size, beyond the storage quota,
// name taken); the message says which asset and why.
var ErrAssetSkipped = errors.New("release asset skipped")

// ImportAsset streams the asset ga of the imported release rel from
// download into the release storage class, charged to the quota of the
// repository owner, in one transaction with its import map row. ga.Size
// < 0 means unknown: the size the download announces counts then. ok is
// false when an earlier attempt imported it; ErrAssetSkipped (wrapped)
// when it was left out.
func (s *Service) ImportAsset(ctx context.Context, ic ghsync.ImportContext, rel dbgen.Release, ga GitHubAsset, download Download) (ok bool, err error) {
	if _, ok, err := ic.Mapped(ctx, s.q, ghsync.MapAsset, ga.ID); err != nil || ok {
		if ok {
			importprogress.From(ctx).AddBytes(max(ga.Size, 0))
		}
		return false, err
	}
	repo, err := s.q.GetRepo(ctx, rel.RepoID)
	if err != nil {
		return false, fmt.Errorf("get repository: %w", err)
	}
	return s.storeImportedAsset(ctx, ic, repo.Repo.OwnerID, rel, ga, download)
}

// errTooLarge stops a download whose announced size is over the limit.
var errTooLarge = errors.New("larger than the asset size limit")

func (s *Service) storeImportedAsset(ctx context.Context, ic ghsync.ImportContext, ownerID uuid.UUID, rel dbgen.Release, ga GitHubAsset, download Download) (bool, error) {
	// The bytes count in the progress of the import as they arrive; once
	// the asset is done with, imported or skipped, the rest of its size
	// does too. A failed download takes its bytes back.
	tr := importprogress.From(ctx)
	var read int64
	skip := func(why string) (bool, error) {
		tr.AddBytes(max(ga.Size, read) - read)
		return false, fmt.Errorf("%w: %s of %s: %s", ErrAssetSkipped, ga.Name, rel.Tag, why)
	}
	if err := ValidateAssetName(ga.Name); err != nil {
		return skip(err.Error())
	}
	if ga.Size > s.o.MaxAssetSize {
		return skip(errTooLarge.Error())
	}
	cl, err := s.class()
	if err != nil {
		return false, err
	}
	uploader, err := ic.User(ctx, ga.Uploader)
	if err != nil {
		return false, err
	}
	label := ghsync.Clip(ga.Label, 255)
	ctype := assetType(ga.Name, ga.ContentType)
	err = download(ctx, func(body io.Reader, announced int64) error {
		size := ga.Size
		if size < 0 {
			size = announced
		}
		switch {
		case size < 0:
			return errUnknownSize
		case size > s.o.MaxAssetSize:
			return errTooLarge
		}
		if tr != nil {
			body = &countingReader{r: body, tr: tr, n: &read}
		}
		_, err := s.storeAsset(ctx, ownerID, rel.RepoID, rel.ID,
			UploadInput{Name: ga.Name, Label: label, Size: size, Body: body}, ctype, cl, uploader,
			func(q *dbgen.Queries, row dbgen.ReleaseAsset) error {
				return ic.Remember(ctx, q, ghsync.MapAsset, ga.ID, row.ID)
			})
		return err
	})
	switch {
	case errors.Is(err, errUnknownSize), errors.Is(err, errTooLarge):
		return skip(err.Error())
	case errors.Is(err, ErrNameTaken):
		return skip("an asset with this name exists")
	case quota.IsExceeded(err):
		return skip("storage quota exceeded")
	case err != nil:
		tr.AddBytes(-read)
		return false, fmt.Errorf("import asset %s: %w", ga.Name, err)
	}
	tr.AddBytes(max(ga.Size, read) - read)
	return true, nil
}

// errUnknownSize: the server did not announce the size of an asset.
var errUnknownSize = errors.New("the server did not give its size")

// countingReader reports the bytes read to the progress of the import.
type countingReader struct {
	r  io.Reader
	tr *importprogress.Tracker
	n  *int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		*c.n += int64(n)
		c.tr.AddBytes(int64(n))
	}
	return n, err
}
