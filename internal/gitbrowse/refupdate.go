package gitbrowse

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// Errors of UpdateRef; each wraps ErrConflict or ErrNotFound.
var (
	ErrRefExists      = fmt.Errorf("%w: reference already exists", ErrConflict)
	ErrRefMissing     = fmt.Errorf("%w: reference does not exist", ErrNotFound)
	ErrObjectMissing  = fmt.Errorf("%w: object does not exist", ErrNotFound)
	ErrNotFastForward = fmt.Errorf("%w: update is not a fast forward", ErrConflict)
)

// Ref update operations.
const (
	RefCreate = "create"
	RefUpdate = "update"
	RefDelete = "delete"
)

// RefChange is a direct change of a branch or a tag (the git refs API).
type RefChange struct {
	Op  string // RefCreate, RefUpdate or RefDelete
	Ref string // full name: refs/heads/<branch> or refs/tags/<tag>
	// SHA is the full id of the new target (create, update): a commit, or
	// a commit or an annotated tag object for a tag.
	SHA string
	// Force allows an update that is not a fast-forward.
	Force   bool
	ActorID uuid.UUID
	// target works out SHA (create) once the Write lease is held.
	target func(ctx context.Context, rp string) (string, error)
}

// RefChangeResult is the ref after the change.
type RefChangeResult struct {
	Ref string
	Old string // "" when created
	New string // "" when deleted
}

// UpdateRef creates, moves or deletes a branch or a tag. Like Edit it holds
// the Write lease and runs a compare-and-swap update-ref inside a githooks
// session, so branch and tag protection apply and the journal records the
// change like a push. No object is written, so the quota is not involved.
func (s *Service) UpdateRef(ctx context.Context, repo Repo, c RefChange) (RefChangeResult, error) {
	res := RefChangeResult{Ref: c.Ref}
	if err := checkRefChange(c, repo); err != nil {
		return res, err
	}
	l, err := s.o.Tier.Acquire(ctx, repo.ID, gitstore.Write)
	if err != nil {
		return res, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	rp := l.Path

	old, err := refValue(ctx, rp, c.Ref)
	if err != nil {
		return res, err
	}
	switch {
	case c.Op == RefCreate && old != "":
		return res, ErrRefExists
	case c.Op != RefCreate && old == "":
		return res, ErrRefMissing
	}
	res.Old = old
	if c.target != nil {
		if c.SHA, err = c.target(ctx, rp); err != nil {
			return res, err
		}
	}
	change := git.RefChange{Ref: c.Ref, New: c.SHA, Old: old}
	if c.Op == RefCreate {
		change.Old = strings.Repeat("0", len(c.SHA))
	}
	if c.Op != RefDelete {
		if err := checkTarget(ctx, rp, c); err != nil {
			return res, err
		}
		if old == c.SHA {
			res.New = c.SHA
			return res, nil
		}
		if c.Op == RefUpdate && !c.Force {
			ok, err := git.IsAncestor(ctx, rp, nil, old, c.SHA)
			if err != nil {
				return res, fmt.Errorf("check fast-forward: %w", err)
			}
			if !ok {
				return res, ErrNotFastForward
			}
		}
	}

	var env []string
	var sess *githooks.Session
	if s.o.Hooks != nil {
		sess, err = s.o.Hooks.Begin(ctx, l, c.ActorID, "web")
		if err != nil {
			return res, fmt.Errorf("begin hook session: %w", err)
		}
		defer sess.Close()
		env = sess.Env()
	}
	if err := git.UpdateRefs(ctx, rp, env, []git.RefChange{change}); err != nil {
		if sess != nil && sess.Rejected() != "" {
			return res, fmt.Errorf("%w: %s", ErrRejected, sess.Rejected())
		}
		if errors.Is(err, git.ErrInvalid) {
			return res, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if exitCode(err) == 128 {
			return res, fmt.Errorf("%w: %s changed, reload and retry", ErrConflict, c.Ref)
		}
		return res, fmt.Errorf("update ref: %w", err)
	}
	res.New = c.SHA
	s.log.InfoContext(ctx, "ref updated", "repo", repo.ID, "user", c.ActorID, "op", c.Op, "ref", c.Ref,
		"old", old, "new", c.SHA)
	return res, nil
}

// CreateBranch creates the branch name at the commit of from (a branch, tag
// or commit id; empty = the default branch), like a push.
func (s *Service) CreateBranch(ctx context.Context, repo Repo, name, from string, actor uuid.UUID) (Branch, error) {
	res, err := s.UpdateRef(ctx, repo, RefChange{Op: RefCreate, Ref: "refs/heads/" + name, ActorID: actor,
		target: func(ctx context.Context, rp string) (string, error) {
			r, err := s.resolve(ctx, rp, repo, from)
			return r.Commit, err
		}})
	if err != nil {
		return Branch{}, err
	}
	c, err := s.summaryOf(ctx, repo, res.New)
	return Branch{Name: name, Commit: c}, err
}

// TagInput is a tag to create.
type TagInput struct {
	Name string
	// Target is a branch, tag or commit id; empty = the default branch.
	Target string
	// Message makes an annotated tag, by the actor.
	Message string
	ActorID uuid.UUID
}

// CreateTag creates a tag, annotated when it has a message, like a push.
func (s *Service) CreateTag(ctx context.Context, repo Repo, in TagInput) (Tag, error) {
	msg := strings.TrimSpace(strings.ReplaceAll(in.Message, "\r\n", "\n"))
	if len(msg) > MaxCommitMessage || strings.ContainsRune(msg, 0) || !utf8.ValidString(msg) {
		return Tag{}, invalidf("the message must be valid UTF-8 up to %d bytes", MaxCommitMessage)
	}
	var env []string
	if msg != "" {
		var err error
		if env, err = s.Identity(ctx, in.ActorID); err != nil {
			return Tag{}, err
		}
	}
	commit := ""
	_, err := s.UpdateRef(ctx, repo, RefChange{Op: RefCreate, Ref: "refs/tags/" + in.Name, ActorID: in.ActorID,
		target: func(ctx context.Context, rp string) (string, error) {
			r, err := s.resolve(ctx, rp, repo, in.Target)
			if err != nil {
				return "", err
			}
			commit = r.Commit
			if msg == "" {
				return commit, nil
			}
			return s.writeTag(ctx, rp, in.Name, commit, msg, env)
		}})
	if err != nil {
		return Tag{}, err
	}
	c, err := s.summaryOf(ctx, repo, commit)
	subject, _, _ := strings.Cut(msg, "\n")
	return Tag{Name: in.Name, Commit: c, Annotated: msg != "", Message: subject}, err
}

// writeTag stores a tag object of commit; env holds the identity of the
// tagger (see Identity).
func (s *Service) writeTag(ctx context.Context, rp, name, commit, msg string, env []string) (string, error) {
	who := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		who[k] = v
	}
	obj := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger %s <%s> %d +0000\n\n%s\n", commit, name,
		who["GIT_COMMITTER_NAME"], who["GIT_COMMITTER_EMAIL"], time.Now().Unix(), msg)
	oid, err := gitIn(ctx, rp, []byte(obj), nil, "mktag")
	if err != nil {
		return "", fmt.Errorf("write tag: %w", err)
	}
	return oid, nil
}

// DeleteBranch deletes a branch other than the default one, like a push.
func (s *Service) DeleteBranch(ctx context.Context, repo Repo, name string, actor uuid.UUID) error {
	_, err := s.UpdateRef(ctx, repo, RefChange{Op: RefDelete, Ref: "refs/heads/" + name, ActorID: actor})
	return err
}

// DeleteTag deletes a tag, like a push.
func (s *Service) DeleteTag(ctx context.Context, repo Repo, name string, actor uuid.UUID) error {
	_, err := s.UpdateRef(ctx, repo, RefChange{Op: RefDelete, Ref: "refs/tags/" + name, ActorID: actor})
	return err
}

// summaryOf returns the short form of a commit.
func (s *Service) summaryOf(ctx context.Context, repo Repo, sha string) (CommitSummary, error) {
	out := CommitSummary{SHA: sha}
	err := s.read(ctx, repo, func(rp string) error {
		list, err := commitsOf(ctx, rp, 1, sha)
		if err != nil || len(list) == 0 {
			return err
		}
		c := list[0]
		out = CommitSummary{SHA: c.SHA, Summary: c.Summary, Author: c.Author.Name, Date: c.Author.Date, AuthorEmail: c.Author.Email}
		return nil
	})
	return out, err
}

// checkRefChange validates the arguments of a ref change.
func checkRefChange(c RefChange, repo Repo) error {
	switch c.Op {
	case RefCreate, RefUpdate, RefDelete:
	default:
		return invalidf("unknown operation %q", c.Op)
	}
	if c.ActorID == uuid.Nil {
		return invalidf("an actor is required")
	}
	switch {
	case strings.HasPrefix(c.Ref, "refs/heads/"):
		if err := git.ValidateBranchName(strings.TrimPrefix(c.Ref, "refs/heads/")); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if c.Op == RefDelete && strings.TrimPrefix(c.Ref, "refs/heads/") == repo.DefaultBranch {
			return invalidf("the default branch cannot be deleted")
		}
	case strings.HasPrefix(c.Ref, "refs/tags/"):
		if err := git.ValidateTagName(strings.TrimPrefix(c.Ref, "refs/tags/")); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	default:
		return invalidf("only refs/heads/ and refs/tags/ references can be changed")
	}
	if c.Op == RefDelete {
		if c.SHA != "" {
			return invalidf("a deletion takes no sha")
		}
		return nil
	}
	if c.target != nil {
		return nil
	}
	if c.SHA == "" {
		return invalidf("sha is required")
	}
	if err := git.ValidateObjectID(c.SHA); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return nil
}

// refValue returns the object id ref points to (not peeled), or "" if it
// does not exist.
func refValue(ctx context.Context, rp, ref string) (string, error) {
	out, err := run(ctx, rp, editTimeout, "for-each-ref", "--format=%(refname)%00%(objectname)", ref)
	if err != nil {
		return "", fmt.Errorf("read ref: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if name, oid, ok := strings.Cut(line, "\x00"); ok && name == ref {
			return oid, nil
		}
	}
	return "", nil
}

// checkTarget checks that the new target exists and has a type the ref
// may point to: a commit for a branch, a commit or a tag object for a tag.
func checkTarget(ctx context.Context, rp string, c RefChange) error {
	out, err := run(ctx, rp, editTimeout, "cat-file", "-t", c.SHA)
	if exitCode(err) == 128 || exitCode(err) == 1 {
		return ErrObjectMissing
	}
	if err != nil {
		return fmt.Errorf("read object: %w", err)
	}
	typ := strings.TrimSpace(string(out))
	if typ == "commit" || (typ == "tag" && strings.HasPrefix(c.Ref, "refs/tags/")) {
		return nil
	}
	return invalidf("%s is a %s, not a commit", c.SHA, typ)
}
