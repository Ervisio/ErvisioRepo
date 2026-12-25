package unlicense

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

func asGit(repo repos.Repo) gitbrowse.Repo {
	return gitbrowse.Repo{ID: repo.ID, OwnerID: repo.OwnerID, Name: repo.Name, DefaultBranch: repo.DefaultBranch}
}

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (g *gateway) listRepositories(w http.ResponseWriter, r *http.Request, s auth.Session) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 || offset > 1000000 {
		problem(w, 400, "invalid_offset")
		return
	}
	const size = 50
	rows, err := g.repositories.ListMine(r.Context(), s.Principal(), offset, size+1)
	if err != nil {
		failure(w)
		return
	}
	items := make([]map[string]string, 0, min(len(rows), size))
	for _, row := range rows[:min(len(rows), size)] {
		items = append(items, map[string]string{"owner": row.Owner, "name": row.Name, "branch": row.DefaultBranch, "visibility": string(row.Visibility)})
	}
	reply(w, map[string]any{"items": items, "more": len(rows) > size})
}

func (g *gateway) archive(w http.ResponseWriter, r *http.Request, s auth.Session) {
	var in struct{ Owner, Name, Ref string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		problem(w, 400, "invalid_source")
		return
	}
	repo, err := g.repositories.Get(r.Context(), s.Principal(), in.Owner, in.Name)
	if err != nil {
		problem(w, 404, "repository_unavailable")
		return
	}
	started := false
	err = g.browse.Archive(r.Context(), asGit(repo), in.Ref, gitbrowse.FormatZip, func(ref gitbrowse.Resolved, filename string) (io.Writer, error) {
		info := map[string]any{"owner": repo.Owner, "name": repo.Name, "id": repo.ID, "head": ref.Commit, "prefix": strings.TrimSuffix(filename, ".zip") + "/"}
		if ref.Kind == gitbrowse.KindBranch && authz.Allowed(repo.Permission, authz.ActPush) {
			info["branch"] = strings.TrimPrefix(ref.Name, "refs/heads/")
		}
		data, e := json.Marshal(info)
		if e != nil {
			return nil, e
		}
		w.Header().Set("X-Unlicense-Source", base64.StdEncoding.EncodeToString(data))
		w.Header().Set("Content-Type", "application/zip")
		started = true
		return w, nil
	})
	if err != nil {
		if started {
			panic(http.ErrAbortHandler)
		}
		problem(w, 404, "repository_unavailable")
	}
}

type publication struct {
	Action, Owner, Name, ID, Branch, Head, Prefix, Confirm string
	Modified, Removed                                      []string
}

// A missing archive member is never an implicit deletion. Only a removal
// explicitly listed in the confirmed review can delete an existing path.
func (in publication) changes(z *zip.Reader) ([]gitbrowse.FileEdit, error) {
	invalid := errors.New("invalid archive")
	if len(z.File) > 100000 || len(in.Modified)+len(in.Removed) > gitbrowse.MaxSnapshotFiles {
		return nil, invalid
	}
	wanted := map[string]bool{}
	for _, p := range in.Modified {
		wanted[p] = true
	}
	var edits []gitbrowse.FileEdit
	budget := int64(256 << 20)
	for _, f := range z.File {
		if f.FileInfo().IsDir() || (in.Action == "replace" && !wanted[f.Name]) {
			continue
		}
		name := strings.TrimPrefix(f.Name, in.Prefix)
		if !strings.HasPrefix(f.Name, in.Prefix) || !fs.ValidPath(name) || !f.Mode().IsRegular() || len(edits) >= gitbrowse.MaxSnapshotFiles {
			return nil, invalid
		}
		stream, e := f.Open()
		if e != nil {
			return nil, e
		}
		content, e := io.ReadAll(io.LimitReader(stream, budget+1))
		_ = stream.Close()
		budget -= int64(len(content))
		if e != nil || budget < 0 {
			return nil, invalid
		}
		op := gitbrowse.OpCreate
		if in.Action == "replace" {
			op = gitbrowse.OpUpdate
		}
		edits = append(edits, gitbrowse.FileEdit{Path: name, Op: op, Content: content})
		delete(wanted, f.Name)
	}
	if in.Action == "replace" {
		if len(wanted) != 0 {
			return nil, invalid
		}
		for _, p := range in.Removed {
			name := strings.TrimPrefix(p, in.Prefix)
			if !strings.HasPrefix(p, in.Prefix) || !fs.ValidPath(name) {
				return nil, invalid
			}
			edits = append(edits, gitbrowse.FileEdit{Path: name, Op: gitbrowse.OpDelete})
		}
	}
	if len(edits) == 0 {
		return nil, invalid
	}
	return edits, nil
}

func (g *gateway) publish(w http.ResponseWriter, r *http.Request, s auth.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	if r.ParseMultipartForm(8<<20) != nil { //nolint:gosec // MaxBytesReader above caps the full request, including files.
		problem(w, 413, "archive_limit")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	var in publication
	if json.Unmarshal([]byte(r.PostFormValue("plan")), &in) != nil || in.Confirm != in.Owner+"/"+in.Name || git.ValidateRepoName(in.Name) != nil ||
		(in.Action != "new" && in.Action != "replace") {
		problem(w, 400, "confirm_target")
		return
	}
	file, header, err := r.FormFile("archive")
	if err != nil {
		problem(w, 400, "invalid_source")
		return
	}
	defer file.Close()
	z, err := zip.NewReader(file, header.Size)
	if err != nil {
		problem(w, 400, "invalid_source")
		return
	}
	edits, err := in.changes(z)
	if err != nil {
		problem(w, 422, "archive_limit")
		return
	}
	ctx := r.Context()
	hash, err := g.q.UnlicenseSession(ctx, auth.HashToken(readCookie(r, accessCookie)))
	if err != nil {
		redirect(w, home)
		return
	}
	live, err := g.sessions.LookupHash(ctx, hash)
	if err != nil || live.ID != s.ID {
		redirect(w, home)
		return
	}
	who := live.Principal()
	var repo repos.Repo
	if in.Action == "replace" {
		repo, err = g.repositories.Get(ctx, who, in.Owner, in.Name)
		if err != nil || repo.ID.String() != in.ID || repo.Owner != in.Owner || repo.Name != in.Name || in.Branch == "" || git.ValidateObjectID(in.Head) != nil ||
			!authz.Allowed(repo.Permission, authz.ActPush) || !who.AllowsDestructive() {
			problem(w, 403, "push_denied")
			return
		}
	} else {
		if in.Owner != who.Username {
			problem(w, 403, "push_denied")
			return
		}
		in.Head, in.Branch = "", "main"
		repo.DefaultBranch = in.Branch
	}
	fc := gitbrowse.FileChanges{Branch: in.Branch, AuthorID: s.UserID, ExpectedParent: &in.Head, Changes: edits, Message: "Apply reviewed Unlicense changes"}
	if err = g.browse.CheckSnapshot(fc, asGit(repo)); err != nil {
		problem(w, 422, "invalid_changes")
		return
	}
	if in.Action == "new" {
		repo, err = g.repositories.Create(ctx, who, repos.CreateInput{Name: in.Name, Visibility: "private", DefaultBranch: in.Branch}, identity.Client{UserAgent: r.UserAgent()})
		if err != nil {
			problem(w, 409, "creation_failed")
			return
		}
	}
	result, err := g.browse.EditFiles(ctx, asGit(repo), fc)
	if err != nil {
		if in.Action == "new" {
			problem(w, 409, "empty_repository")
			return
		}
		problem(w, 409, "commit_rejected")
		return
	}
	reply(w, map[string]string{"commit": result.Commit.SHA, "branch": result.Branch, "url": g.repo.Scheme + "://" + g.repo.Host + "/" + repo.Owner + "/" + repo.Name})
}
