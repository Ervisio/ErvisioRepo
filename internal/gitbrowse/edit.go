package gitbrowse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/quota"
)

// Web edit operations. The last three are for multi-file edits only:
// OpWrite creates the file or replaces it, OpEdit replaces pieces of its
// text, OpMove renames it (or a whole directory).
const (
	OpCreate = "create"
	OpUpdate = "update"
	OpDelete = "delete"
	OpWrite  = "write"
	OpEdit   = "edit"
	OpMove   = "move"
)

// ErrQuota: a web edit would exceed the owner's storage quota.
var ErrQuota = errors.New("storage quota exceeded")

// MaxSnapshotFiles bounds an internal, revision-pinned archive commit.
const MaxSnapshotFiles = 20000

// CheckSnapshot validates a snapshot before allocating a new repository.
func (s *Service) CheckSnapshot(fc FileChanges, repo Repo) error { return s.checkChanges(&fc, repo) }

// MaxCommitMessage bounds the message of a web edit.
const MaxCommitMessage = 64 << 10

// MaxEditFiles bounds the files of one multi-file edit; maxMoveFiles bounds
// the files of a moved directory and blobWriters the blobs written at once.
const (
	MaxEditFiles = 100
	maxMoveFiles = 10000
	blobWriters  = 4
)

// editTimeout bounds each git command of a web edit.
const editTimeout = time.Minute

// Edit is a web edit of one file.
type Edit struct {
	Op   string // OpCreate, OpUpdate or OpDelete
	Path string
	// Content is the new content (create, update).
	Content []byte
	// Branch is the branch the edit starts from; empty = the default branch.
	Branch string
	// NewBranch, when set, receives the commit instead of Branch.
	NewBranch string
	// ExpectedOID is the blob the editor started from (update, delete);
	// a different current blob is a conflict. Empty skips the check.
	ExpectedOID string
	Message     string // empty = "<Op> <Path>"
	AuthorID    uuid.UUID
	// Extra are more new files written in the same commit (OpCreate only),
	// as for the first commit of a new repository.
	Extra []NewFile
}

// NewFile is a regular file created by an edit.
type NewFile struct {
	Path    string
	Content []byte
}

// FileEdit is one file of a multi-file edit.
type FileEdit struct {
	Op   string // OpCreate, OpUpdate, OpDelete, OpWrite, OpEdit or OpMove
	Path string
	// From is the current path of a moved file or directory; Path must not
	// exist.
	From string
	// Content is the new content (create, update, write).
	Content []byte
	// Edits are applied in order to the current text (edit, and move of a
	// file).
	Edits []TextEdit
	// ExpectedOID is the blob the change started from (all but create);
	// a different current blob is a conflict. Empty skips the check.
	ExpectedOID string

	// cur is the entry changed, filled under the lease; its mode is kept.
	cur treeEntry
	// blob is the content to store, nil when the change needs none, and oid
	// the id of the file once written.
	blob []byte
	oid  string
}

// source is the path the change starts from.
func (e *FileEdit) source() string {
	if e.Op == OpMove {
		return e.From
	}
	return e.Path
}

// FileChanges is a web edit of several files in one commit.
type FileChanges struct {
	// ExpectedParent pins an archive edit to its imported revision. An empty
	// value requires an unborn default branch. Ordinary web edits leave it nil.
	ExpectedParent *string
	// Branch is the branch the edit starts from; empty = the default branch.
	Branch string
	// NewBranch, when set, receives the commit instead of Branch.
	NewBranch string
	Message   string // empty = a summary of the changes
	AuthorID  uuid.UUID
	Changes   []FileEdit
}

// EditResult is the commit of a web edit.
type EditResult struct {
	Branch string
	Commit Commit
	// Files are the files written, with their new blob ids; deleted files
	// and moved directories are left out.
	Files []EditedFile
}

// EditedFile is a file written by an edit.
type EditedFile struct {
	Path string
	OID  string
}

// treeEntry is one line of ls-tree.
type treeEntry struct {
	mode, typ, oid, name string
}

// Edit commits e without a working tree; see EditFiles.
func (s *Service) Edit(ctx context.Context, repo Repo, e Edit) (EditResult, error) {
	switch e.Op {
	case OpCreate, OpUpdate, OpDelete:
	default:
		return EditResult{}, invalidf("unknown operation %q", e.Op)
	}
	if len(e.Extra) > 0 && e.Op != OpCreate {
		return EditResult{}, invalidf("extra files need a create")
	}
	if strings.TrimSpace(e.Message) == "" && e.Path != "" {
		e.Message = map[string]string{OpCreate: "Create ", OpUpdate: "Update ", OpDelete: "Delete "}[e.Op] + e.Path
	}
	fc := FileChanges{Branch: e.Branch, NewBranch: e.NewBranch, Message: e.Message, AuthorID: e.AuthorID,
		Changes: []FileEdit{{Op: e.Op, Path: e.Path, Content: e.Content, ExpectedOID: e.ExpectedOID}}}
	for _, f := range e.Extra {
		fc.Changes = append(fc.Changes, FileEdit{Op: OpCreate, Path: f.Path, Content: f.Content})
	}
	return s.EditFiles(ctx, repo, fc)
}

// EditFiles commits the changes of fc at once without a working tree
// (hash-object, a temporary index, commit-tree) and moves the branch with a
// compare-and-swap update-ref. It holds the Write lease and runs update-ref
// inside a githooks session, so that the journal records the change like a
// push.
func (s *Service) EditFiles(ctx context.Context, repo Repo, fc FileChanges) (EditResult, error) {
	var res EditResult
	if err := s.checkChanges(&fc, repo); err != nil {
		return res, err
	}
	if s.q == nil {
		return res, fmt.Errorf("%w: web edits need the database", ErrUnavailable)
	}
	author, err := s.identity(ctx, fc.AuthorID)
	if err != nil {
		return res, err
	}
	l, err := s.o.Tier.Acquire(ctx, repo.ID, gitstore.Write)
	if err != nil {
		return res, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	rp := l.Path

	parent, err := branchTip(ctx, rp, fc.Branch)
	if err != nil {
		return res, err
	}
	if fc.ExpectedParent != nil && parent != *fc.ExpectedParent {
		return res, fmt.Errorf("%w: branch changed since import", ErrConflict)
	}
	if parent == "" && (fc.Branch != repo.DefaultBranch || fc.NewBranch != "" || s.hasCommits(ctx, rp)) {
		return res, notFoundf("branch %q", fc.Branch)
	}
	target := fc.Branch
	if fc.NewBranch != "" {
		target = fc.NewBranch
		if tip, err := branchTip(ctx, rp, target); err != nil {
			return res, err
		} else if tip != "" {
			return res, fmt.Errorf("%w: branch %q already exists", ErrConflict, target)
		}
	}
	if err := s.prepareChanges(ctx, rp, parent, fc.Changes); err != nil {
		return res, err
	}
	var added int64
	for i := range fc.Changes {
		added += int64(len(fc.Changes[i].blob))
	}
	if added > 0 {
		err := quota.Check(ctx, s.q, repo.OwnerID, quota.Delta{Bytes: added})
		var ex *quota.ExceededError
		if errors.As(err, &ex) {
			return res, fmt.Errorf("%w: %d of %d bytes used", ErrQuota, ex.Used, ex.Limit)
		}
		if err != nil {
			return res, fmt.Errorf("check quota: %w", err)
		}
	}
	updates, err := s.treeUpdates(ctx, rp, parent, fc.Changes)
	if err != nil {
		return res, err
	}
	tree, err := git.UpdateTree(ctx, rp, parent, updates, editTimeout)
	if err != nil {
		return res, fmt.Errorf("write tree: %w", err)
	}
	if parent != "" {
		old, err := run(ctx, rp, editTimeout, "rev-parse", "--verify", parent+"^{tree}")
		if err != nil {
			return res, fmt.Errorf("read tree: %w", err)
		}
		if strings.TrimSpace(string(old)) == tree {
			return res, invalidf("the edit changes nothing")
		}
	}

	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	commit, err := gitIn(ctx, rp, []byte(fc.Message), author, append(args, "-F", "-")...)
	if err != nil {
		return res, fmt.Errorf("write commit: %w", err)
	}

	ref := "refs/heads/" + target
	cmd := "create " + ref + " " + commit + "\n"
	if fc.NewBranch == "" && parent != "" {
		cmd = "update " + ref + " " + commit + " " + parent + "\n"
	}
	var env []string
	var sess *githooks.Session
	if s.o.Hooks != nil {
		sess, err = s.o.Hooks.Begin(ctx, l, fc.AuthorID, "web")
		if err != nil {
			return res, fmt.Errorf("begin hook session: %w", err)
		}
		defer sess.Close()
		env = sess.Env()
	}
	if _, err := gitIn(ctx, rp, []byte(cmd), env, "update-ref", "--stdin"); err != nil {
		if sess != nil && sess.Rejected() != "" {
			return res, fmt.Errorf("%w: %s", ErrRejected, sess.Rejected())
		}
		if exitCode(err) == 128 {
			return res, fmt.Errorf("%w: branch %q changed, reload and retry", ErrConflict, target)
		}
		return res, fmt.Errorf("update ref: %w", err)
	}
	op := fc.Changes[0].Op
	if len(fc.Changes) > 1 {
		op = "multi"
	}
	s.log.InfoContext(ctx, "web edit committed", "repo", repo.ID, "user", fc.AuthorID,
		"op", op, "files", len(fc.Changes), "branch", target, "commit", commit)

	res = EditResult{Branch: target, Commit: Commit{SHA: commit}}
	for i := range fc.Changes {
		if c := &fc.Changes[i]; c.oid != "" {
			res.Files = append(res.Files, EditedFile{Path: c.Path, OID: c.oid})
		}
	}
	if cs, err := commitsOf(ctx, rp, 1, commit); err == nil && len(cs) > 0 {
		res.Commit = cs[0]
	}
	return res, nil
}

// checkChanges validates and normalises the arguments of an edit.
func (s *Service) checkChanges(fc *FileChanges, repo Repo) error {
	if fc.AuthorID == uuid.Nil {
		return invalidf("an author is required")
	}
	if len(fc.Changes) == 0 {
		return invalidf("no changes")
	}
	limit := MaxEditFiles
	if fc.ExpectedParent != nil {
		limit = MaxSnapshotFiles
	}
	if len(fc.Changes) > limit {
		return invalidf("at most %d files per commit", limit)
	}
	seen, sources := map[string]bool{}, map[string]bool{}
	for i := range fc.Changes {
		c := &fc.Changes[i]
		switch c.Op {
		case OpCreate, OpUpdate, OpDelete, OpWrite:
			if len(c.Edits) > 0 || c.From != "" {
				return invalidf("%s takes no edits and no from", c.Op)
			}
		case OpEdit:
			if len(c.Edits) == 0 || c.From != "" {
				return invalidf("edit needs edits and takes no from")
			}
			c.Content = nil
		case OpMove:
			c.From = strings.TrimSuffix(c.From, "/")
			if c.From == "" || git.ValidateTreePath(c.From) != nil {
				return invalidf("move needs a valid from")
			}
			if c.From == c.Path || strings.HasPrefix(c.Path, c.From+"/") {
				return invalidf("%q cannot move to %q", c.From, c.Path)
			}
			if sources[c.From] {
				return invalidf("%q is given twice", c.From)
			}
			sources[c.From] = true
			c.Content = nil
		default:
			return invalidf("unknown operation %q", c.Op)
		}
		if c.Path == "" {
			return invalidf("path is required")
		}
		if err := git.ValidateTreePath(c.Path); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if seen[c.Path] {
			return invalidf("%q is given twice", c.Path)
		}
		seen[c.Path] = true
		if c.ExpectedOID != "" {
			if err := git.ValidateObjectID(c.ExpectedOID); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalid, err)
			}
		}
		if c.Op == OpDelete {
			c.Content = nil
		} else if int64(len(c.Content)) > s.o.MaxEditSize {
			return fmt.Errorf("%w: the file exceeds %d bytes; use git or Git LFS", ErrTooLarge, s.o.MaxEditSize)
		}
	}
	for i := range fc.Changes {
		// A moved path may be written again, but not changed or deleted.
		if c := &fc.Changes[i]; sources[c.Path] && c.Op != OpCreate && c.Op != OpWrite && c.Op != OpMove {
			return invalidf("%q is given twice", c.Path)
		}
	}
	// Resolved refs carry the full name (refs/heads/main): accept it too.
	fc.Branch = strings.TrimPrefix(fc.Branch, "refs/heads/")
	if fc.Branch == "" {
		fc.Branch = repo.DefaultBranch
	}
	if err := git.ValidateBranchName(fc.Branch); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if fc.NewBranch != "" {
		if err := git.ValidateBranchName(fc.NewBranch); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	fc.Message = strings.TrimSpace(strings.ReplaceAll(fc.Message, "\r\n", "\n"))
	if fc.Message == "" {
		fc.Message = fmt.Sprintf("Update %d files", len(fc.Changes))
		if len(fc.Changes) == 1 {
			fc.Message = "Update " + fc.Changes[0].Path
		}
	}
	if len(fc.Message) > MaxCommitMessage || strings.ContainsRune(fc.Message, 0) || !utf8.ValidString(fc.Message) {
		return invalidf("the commit message must be valid UTF-8 up to %d bytes", MaxCommitMessage)
	}
	fc.Message += "\n"
	return nil
}

// parseTreeLine parses "<mode> <type> <oid>\t<name>".
func parseTreeLine(line string) (treeEntry, bool) {
	meta, name, ok := strings.Cut(line, "\t")
	f := strings.Fields(meta)
	if !ok || len(f) != 3 {
		return treeEntry{}, false
	}
	return treeEntry{mode: f[0], typ: f[1], oid: f[2], name: name}, true
}

// gitIn runs git with stdin and returns the trimmed stdout.
func gitIn(ctx context.Context, rp string, stdin []byte, env []string, args ...string) (string, error) {
	var out bytes.Buffer
	err := git.Exec(ctx, git.Cmd{RepoPath: rp, Args: args, Env: env, Stdin: bytes.NewReader(stdin),
		Stdout: &out, Timeout: editTimeout})
	return strings.TrimSpace(out.String()), err
}

// identity returns the author and committer environment of a user: the
// display name and the verified e-mail, or a no-reply address.
func (s *Service) identity(ctx context.Context, userID uuid.UUID) ([]string, error) {
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("load author: %w", err)
	}
	name := identClean(u.DisplayName)
	if name == "" {
		name = u.Username
	}
	email := u.Username + "@" + s.o.NoReplyDomain
	if u.IsBot {
		// GitHub's bot address: <numeric id>+<login>@<no-reply domain>.
		n, err := s.apiID(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		email = strconv.FormatInt(n, 10) + "+" + u.Username + "@" + s.o.NoReplyDomain
	}
	if u.Email.Valid && u.EmailVerifiedAt.Valid {
		if e := identClean(u.Email.String); e != "" {
			email = e
		}
	}
	return []string{
		"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email,
	}, nil
}

// apiID is the numeric id of the GitHub-compatible API of id (ghapi_ids),
// assigned on first use.
func (s *Service) apiID(ctx context.Context, id uuid.UUID) (int64, error) {
	if err := s.q.AssignGitHubAPIIDs(ctx, []uuid.UUID{id}); err != nil {
		return 0, fmt.Errorf("assign api id: %w", err)
	}
	rows, err := s.q.ListGitHubAPIIDs(ctx, []uuid.UUID{id})
	if err != nil {
		return 0, fmt.Errorf("get api id: %w", err)
	}
	if len(rows) == 0 {
		return 0, errors.New("get api id: missing")
	}
	return rows[0].ID, nil
}

// identClean drops the characters git does not accept in an identity.
func identClean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '<' || r == '>' || r < ' ' {
			return -1
		}
		return r
	}, s))
}
