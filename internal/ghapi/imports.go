package ghapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Imports serves the Source Imports endpoints (satisfied by
// *imports.Service). GitHub retired them, but migration scripts still
// call them: PUT starts the import of a Git repository into an existing
// empty repository, GET follows it and DELETE cancels it.
type Imports interface {
	StartInto(ctx context.Context, who auth.Principal, repo repos.Repo, in imports.StartInput, c identity.Client) (imports.Import, error)
	GetRepoImport(ctx context.Context, who auth.Principal, owner, name string) (imports.Import, error)
	CancelRepoImport(ctx context.Context, who auth.Principal, owner, name string) error
}

// sourceImportBody is the request of PUT /repos/{owner}/{repo}/import.
type sourceImportBody struct {
	VCSURL      *string `json:"vcs_url"`
	VCS         *string `json:"vcs"`
	VCSUsername *string `json:"vcs_username"`
	VCSPassword *string `json:"vcs_password"`
	TFVCProject *string `json:"tfvc_project"`
}

// otherVCS are the version control systems GitHub imported and the
// server refuses.
var otherVCS = map[string]string{
	"subversion": "Subversion repositories cannot be imported: only Git is supported",
	"mercurial":  "Mercurial repositories cannot be imported: only Git is supported",
	"tfvc":       "Team Foundation Version Control repositories cannot be imported: only Git is supported",
}

// ghSourceImport is the import object of the Source Imports API.
type ghSourceImport struct {
	VCS             string  `json:"vcs"`
	UseLFS          bool    `json:"use_lfs"`
	VCSURL          string  `json:"vcs_url"`
	Status          string  `json:"status"`
	StatusText      string  `json:"status_text"`
	FailedStep      *string `json:"failed_step"`
	ErrorMessage    *string `json:"error_message"`
	ImportPercent   *int    `json:"import_percent"`
	CommitCount     *int    `json:"commit_count"`
	PushPercent     *int    `json:"push_percent"`
	HasLargeFiles   bool    `json:"has_large_files"`
	LargeFilesSize  int64   `json:"large_files_size"`
	LargeFilesCount int     `json:"large_files_count"`
	AuthorsCount    int     `json:"authors_count"`
	URL             string  `json:"url"`
	HTMLURL         string  `json:"html_url"`
	AuthorsURL      string  `json:"authors_url"`
	RepositoryURL   string  `json:"repository_url"`
}

func (c *call) sourceImportObj(owner, name string, i imports.Import) ghSourceImport {
	api := c.s.repoAPI(owner, name)
	out := ghSourceImport{VCS: "git", UseLFS: i.LFS, VCSURL: i.URL, URL: api + "/import",
		HTMLURL: c.s.repoHTML(owner, name), AuthorsURL: api + "/import/authors", RepositoryURL: api}
	switch i.Status {
	case imports.StatusPending:
		out.Status, out.StatusText = "detecting", "Detecting source"
	case imports.StatusRunning:
		out.Status, out.StatusText = "importing", "Importing..."
	case imports.StatusDone:
		done := 100
		out.Status, out.StatusText, out.ImportPercent, out.PushPercent = "complete", "Done", &done, &done
	default:
		out.Status, out.StatusText = "error", "Error"
		if i.AuthFailed() {
			out.Status, out.StatusText = "auth_failed", "Authentication failed"
		}
		out.FailedStep, out.ErrorMessage = &i.Step, &i.LastError
	}
	return out
}

// startSourceImport starts the import of a Git repository into the
// repository, which must be empty (repository admins). The credentials
// are saved as a credential of the caller; only the git data is imported.
func (c *call) startSourceImport() error {
	if c.s.d.Imports == nil {
		return errNotFound
	}
	repo, err := c.loadRepoWrite()
	if err != nil {
		return err
	}
	var b sourceImportBody
	if err := c.decode(&b); err != nil {
		return err
	}
	if strings.TrimSpace(deref(b.VCSURL)) == "" {
		return errf(http.StatusUnprocessableEntity, "Validation Failed: vcs_url is required")
	}
	if vcs := strings.ToLower(deref(b.VCS)); vcs != "" && vcs != "git" {
		if why, ok := otherVCS[vcs]; ok {
			return errf(http.StatusUnprocessableEntity, "Validation Failed: %s", why)
		}
		return errf(http.StatusUnprocessableEntity, "Validation Failed: vcs must be git")
	}
	in := imports.StartInput{URL: *b.VCSURL, Include: []string{}, Source: imports.SourceGitHub,
		Secret: &imports.Secret{Username: deref(b.VCSUsername), Password: deref(b.VCSPassword)}}
	imp, err := c.s.d.Imports.StartInto(c.ctx, c.who, repo, in, c.client())
	if err != nil {
		return err
	}
	obj := c.sourceImportObj(repo.Owner, repo.Name, imp)
	c.w.Header().Set("Location", obj.URL)
	return c.ok(http.StatusCreated, obj)
}

// getSourceImport answers the state of the last import into the
// repository; a cancelled one is gone, as on GitHub.
func (c *call) getSourceImport() error {
	if c.s.d.Imports == nil {
		return errNotFound
	}
	if err := c.read(); err != nil {
		return err
	}
	imp, err := c.s.d.Imports.GetRepoImport(c.ctx, c.who, c.owner, c.repo)
	if err != nil {
		return err
	}
	if imp.Status == imports.StatusCancelled {
		return errNotFound
	}
	return c.ok(http.StatusOK, c.sourceImportObj(c.owner, c.repo, imp))
}

// cancelSourceImport stops the running import of the repository.
func (c *call) cancelSourceImport() error {
	if c.s.d.Imports == nil {
		return errNotFound
	}
	if err := c.write(); err != nil {
		return err
	}
	if err := c.s.d.Imports.CancelRepoImport(c.ctx, c.who, c.owner, c.repo); err != nil {
		return err
	}
	return c.noContent()
}
