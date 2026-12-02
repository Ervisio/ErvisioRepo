package ghsync

import (
	"context"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// The pieces of the engine that the imports of any URL and the external
// upstreams (internal/imports) reuse: fetch into a scratch namespace
// outside any hook session, then write the refs through one.

// RefEdit is one change of a ref: an empty New deletes; with Verify the
// ref must hold Old ("" = must not exist).
type RefEdit struct {
	Ref, New, Old string
	Verify        bool
}

func edits(in []RefEdit) []edit {
	out := make([]edit, 0, len(in))
	for _, e := range in {
		out = append(out, edit{ref: e.Ref, newSHA: e.New, oldSHA: e.Old, verify: e.Verify})
	}
	return out
}

// ListRefs returns the commits of the refs under the given prefixes of the
// repository at repoPath, by ref name.
func ListRefs(ctx context.Context, repoPath string, prefixes ...string) (map[string]string, error) {
	return listRefs(ctx, repoPath, prefixes...)
}

// FetchInto fetches every branch and tag of url into ns+"heads/" and
// ns+"tags/" of the leased repository, outside any hook session (ns is a
// scratch namespace such as "refs/sync/import/"). It returns the scratch
// refs and the remote refs by their remote names.
func FetchInto(ctx context.Context, l *gitstore.Lease, url string, env []string, ns string) (scratch, refs map[string]string, err error) {
	if !strings.HasPrefix(ns, "refs/") || !strings.HasSuffix(ns, "/") {
		return nil, nil, invalidf("invalid scratch namespace")
	}
	return fetchRemote(ctx, l, remote{url: url, env: env}, peer{label: "the remote", scratch: ns})
}

// WriteRefs applies edits in one update-ref transaction inside a hook
// session of protocol, as the sync bot: the journal records it and branch
// protection checks it. It returns the refusal of the hooks or the git
// error.
func (s *Service) WriteRefs(ctx context.Context, l *gitstore.Lease, in []RefEdit, protocol string) error {
	return s.updateRefsAs(ctx, l, edits(in), protocol)
}

// DropRefs deletes refs outside any hook session: the scratch refs of a
// fetch whose result was not written.
func DropRefs(ctx context.Context, repoPath string, refs []string) error {
	es := make([]edit, 0, len(refs))
	for _, r := range refs {
		if err := git.ValidateRefName(r); err != nil {
			return err
		}
		es = append(es, edit{ref: r})
	}
	return updateRefsRaw(ctx, repoPath, es)
}
