package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Limits of one shared Todo list and of its items.
const (
	maxTodoItems      = 500
	maxTodoCategories = 64
	maxTodoTitle      = 240
	maxTodoNotes      = 4000
	maxTodoLinks      = 8
)

const (
	todoStatusTodo  = "todo"
	todoStatusDoing = "doing"
	todoStatusDone  = "done"
	todoDateLayout  = "2006-01-02"
)

// storedTodoLink is a link as kept in shared_todos.items. Titles and states
// are resolved on every read, never stored.
type storedTodoLink struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	Repo string `json:"repo,omitempty"`
}

// storedTodoItem is one element of shared_todos.items. The first four keys
// and completedByUserId predate the extended fields; every other key is
// optional so lists written before them still decode.
type storedTodoItem struct {
	ID            uuid.UUID        `json:"id"`
	Title         string           `json:"title"`
	Completed     bool             `json:"completed"`
	CategoryID    *uuid.UUID       `json:"categoryId,omitempty"`
	Status        string           `json:"status,omitempty"`
	AssigneeID    *uuid.UUID       `json:"assigneeId,omitempty"`
	Due           string           `json:"due,omitempty"`
	Priority      string           `json:"priority,omitempty"`
	Notes         string           `json:"notes,omitempty"`
	Links         []storedTodoLink `json:"links,omitempty"`
	CompletedByID *uuid.UUID       `json:"completedByUserId,omitempty"`
	CompletedAt   *time.Time       `json:"completedAt,omitempty"`
	CreatedByID   *uuid.UUID       `json:"createdById,omitempty"`
	CreatedAt     *time.Time       `json:"createdAt,omitempty"`
	UpdatedAt     *time.Time       `json:"updatedAt,omitempty"`
}

// status is the stored status, or the one implied by completed for items
// written before statuses existed.
func (it storedTodoItem) status() string {
	if it.Status != "" {
		return it.Status
	}
	if it.Completed {
		return todoStatusDone
	}
	return todoStatusTodo
}

// sameContent reports whether a and b differ only in position and attribution.
func (it storedTodoItem) sameContent(b storedTodoItem) bool {
	return it.Title == b.Title && it.Completed == b.Completed && sameUUID(it.CategoryID, b.CategoryID) &&
		it.status() == b.status() && sameUUID(it.AssigneeID, b.AssigneeID) && it.Due == b.Due &&
		it.Priority == b.Priority && it.Notes == b.Notes && slices.Equal(it.Links, b.Links)
}

func sameUUID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// todoInvalid is a validation failure answered with 400 and its text.
type todoInvalid string

func (e todoInvalid) Error() string { return string(e) }

func todoTextValid(text string, maxLength int) bool {
	return text != "" && utf8.RuneCountInString(text) <= maxLength && strings.IndexFunc(text, unicode.IsControl) < 0
}

func parseTodoStatus(v v1gen.TodoStatus) (string, error) {
	if !v.Valid() {
		return "", todoInvalid("status must be todo, doing or done")
	}
	return string(v), nil
}

// parseTodoPriority keeps "none" as the empty string.
func parseTodoPriority(v v1gen.TodoPriority) (string, error) {
	if !v.Valid() {
		return "", todoInvalid("priority must be none, low, medium or high")
	}
	if v == v1gen.TodoPriorityNone {
		return "", nil
	}
	return string(v), nil
}

func parseTodoNotes(text string) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxTodoNotes {
		return "", todoInvalid(fmt.Sprintf("notes are at most %d characters", maxTodoNotes))
	}
	bad := strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' })
	if bad >= 0 || !utf8.ValidString(text) {
		return "", todoInvalid("notes contain control characters")
	}
	return text, nil
}

func parseTodoDue(text string) (string, error) {
	if text == "" {
		return "", nil
	}
	day, err := time.Parse(todoDateLayout, text)
	if err != nil || day.Year() < 1900 || day.Year() > 9999 {
		return "", todoInvalid("due must be a date as YYYY-MM-DD")
	}
	return day.Format(todoDateLayout), nil
}

func todoDueOf(d *openapi_types.Date) (string, error) {
	if d == nil {
		return "", nil
	}
	return parseTodoDue(d.Format(todoDateLayout))
}

var (
	todoRepoPattern   = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)
	todoCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)
)

// parseTodoLinks validates and normalizes links: issue and pull numbers
// without "#", lower-case commit IDs, no duplicates. Links of an
// organization list must name their repository.
func parseTodoLinks(in []v1gen.TodoLink, orgList bool) ([]storedTodoLink, error) {
	if len(in) > maxTodoLinks {
		return nil, todoInvalid(fmt.Sprintf("an item has at most %d links", maxTodoLinks))
	}
	out := make([]storedTodoLink, 0, len(in))
	for _, l := range in {
		link := storedTodoLink{Kind: string(l.Kind), Ref: strings.TrimSpace(l.Ref)}
		if l.Repo != nil {
			link.Repo = strings.TrimSpace(*l.Repo)
		}
		if link.Repo != "" && !todoRepoPattern.MatchString(link.Repo) {
			return nil, todoInvalid("link repository must be owner/name")
		}
		if orgList && link.Repo == "" {
			return nil, todoInvalid("links of an organization list need a repository")
		}
		switch l.Kind {
		case v1gen.TodoLinkIssue, v1gen.TodoLinkPull:
			n, err := strconv.ParseInt(strings.TrimPrefix(link.Ref, "#"), 10, 64)
			if err != nil || n <= 0 {
				return nil, todoInvalid("issue and pull request links need a number")
			}
			link.Ref = strconv.FormatInt(n, 10)
		case v1gen.TodoLinkBranch:
			if err := git.ValidateBranchName(link.Ref); err != nil {
				return nil, todoInvalid("branch link is not a valid branch name")
			}
		case v1gen.TodoLinkCommit:
			if !todoCommitPattern.MatchString(link.Ref) {
				return nil, todoInvalid("commit link needs 4 to 64 hexadecimal digits")
			}
			link.Ref = strings.ToLower(link.Ref)
		default:
			return nil, todoInvalid("link kind must be issue, pull, branch or commit")
		}
		if !slices.Contains(out, link) {
			out = append(out, link)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// todoItemFromWrite reads an item written by a client that sends status.
func todoItemFromWrite(w v1gen.TodoItemWrite, orgList bool) (storedTodoItem, error) {
	it := storedTodoItem{ID: w.Id, Title: w.Title, Completed: w.Completed, CategoryID: w.CategoryId, AssigneeID: w.AssigneeId}
	var err error
	if it.Status, err = parseTodoStatus(*w.Status); err != nil {
		return it, err
	}
	if it.Completed != (it.Status == todoStatusDone) {
		return it, todoInvalid("completed must be true exactly when status is done")
	}
	if w.Priority != nil {
		if it.Priority, err = parseTodoPriority(*w.Priority); err != nil {
			return it, err
		}
	}
	if it.Due, err = todoDueOf(w.Due); err != nil {
		return it, err
	}
	if w.Notes != nil {
		if it.Notes, err = parseTodoNotes(*w.Notes); err != nil {
			return it, err
		}
	}
	if w.Links != nil {
		if it.Links, err = parseTodoLinks(*w.Links, orgList); err != nil {
			return it, err
		}
	}
	return it, nil
}

// legacyTodoStatus follows completed for an item written without status:
// checking it makes it done, unchecking a done item makes it todo and an
// unchanged box keeps the stored status (todo or doing).
func legacyTodoStatus(stored string, completed bool) string {
	switch {
	case completed:
		return todoStatusDone
	case stored == todoStatusDoing:
		return todoStatusDoing
	default:
		return todoStatusTodo
	}
}

// stamp sets the attribution of it, compared with the stored old: author and
// creation time of new items, the last content change, and who checked it.
func stamp(it, old storedTodoItem, existed bool, actor uuid.UUID, now time.Time) storedTodoItem {
	it.CreatedByID, it.CreatedAt, it.UpdatedAt = old.CreatedByID, old.CreatedAt, old.UpdatedAt
	if !existed {
		it.CreatedByID, it.CreatedAt, it.UpdatedAt = &actor, &now, &now
	} else if !old.sameContent(it) {
		it.UpdatedAt = &now
	}
	switch {
	case !it.Completed:
		it.CompletedByID, it.CompletedAt = nil, nil
	case existed && old.Completed:
		it.CompletedByID, it.CompletedAt = old.CompletedByID, old.CompletedAt
	default:
		it.CompletedByID, it.CompletedAt = &actor, &now
	}
	it.Status = it.status()
	return it
}

// mergeItems turns a full list written by a client into stored items. Items
// without status come from older clients: they keep the stored extended
// fields. Every assignee that changed must be able to open the list.
func (s todoScope) mergeItems(ctx context.Context, written []v1gen.TodoItemWrite, previous []storedTodoItem, now time.Time) ([]storedTodoItem, error) {
	stored := make(map[uuid.UUID]storedTodoItem, len(previous))
	for _, it := range previous {
		stored[it.ID] = it
	}
	out := make([]storedTodoItem, 0, len(written))
	for _, w := range written {
		old, existed := stored[w.Id]
		var it storedTodoItem
		if w.Status == nil {
			it = old
			it.ID, it.Title, it.Completed, it.CategoryID = w.Id, w.Title, w.Completed, w.CategoryId
			it.Status = legacyTodoStatus(old.status(), w.Completed)
		} else {
			var err error
			if it, err = todoItemFromWrite(w, s.org.Valid); err != nil {
				return nil, err
			}
		}
		it = stamp(it, old, existed, s.user, now)
		if it.AssigneeID != nil && (!existed || !sameUUID(old.AssigneeID, it.AssigneeID)) {
			if err := s.checkAssignee(ctx, *it.AssigneeID); err != nil {
				return nil, err
			}
		}
		out = append(out, it)
	}
	return out, nil
}

func decodeTodoItems(row dbgen.GetSharedTodoRow) ([]storedTodoItem, error) {
	var items []storedTodoItem
	if row.Revision != 0 {
		if err := json.Unmarshal(row.Items, &items); err != nil {
			return nil, fmt.Errorf("decode todo items: %w", err)
		}
	}
	return items, nil
}

func decodeTodoCategories(raw []byte) ([]v1gen.TodoCategory, error) {
	categories := []v1gen.TodoCategory{}
	if len(raw) == 0 {
		return categories, nil
	}
	if err := json.Unmarshal(raw, &categories); err != nil {
		return nil, fmt.Errorf("decode todo categories: %w", err)
	}
	return categories, nil
}

// todoPeople loads the profiles an item list mentions: assignees, authors
// and the members who checked items.
func todoPeople(ctx context.Context, q *dbgen.Queries, items []storedTodoItem) (map[uuid.UUID]*v1gen.UserSummary, error) {
	people := make(map[uuid.UUID]*v1gen.UserSummary)
	var ids []uuid.UUID
	add := func(id *uuid.UUID) {
		if id == nil {
			return
		}
		if _, seen := people[*id]; !seen {
			people[*id] = nil
			ids = append(ids, *id)
		}
	}
	for _, it := range items {
		add(it.AssigneeID)
		add(it.CreatedByID)
		if it.Completed {
			add(it.CompletedByID)
		}
	}
	if len(ids) == 0 {
		return people, nil
	}
	rows, err := q.ListActiveUserSummariesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get todo profiles: %w", err)
	}
	for _, row := range rows {
		people[row.ID] = &v1gen.UserSummary{Username: row.Username, DisplayName: row.DisplayName, AvatarUrl: row.AvatarUrl}
	}
	return people, nil
}

// todoLinkKey names an issue or pull request: the repository (empty for the
// list's own) and the number.
type todoLinkKey struct {
	repo   string
	number string
}

func publicTodoItem(it storedTodoItem, people map[uuid.UUID]*v1gen.UserSummary, issues map[todoLinkKey]dbgen.ListTodoLinkedIssuesRow) v1gen.TodoItem {
	status := v1gen.TodoStatus(it.status())
	priority := v1gen.TodoPriorityNone
	if it.Priority != "" {
		priority = v1gen.TodoPriority(it.Priority)
	}
	out := v1gen.TodoItem{
		Id: it.ID, Title: it.Title, Completed: it.Completed, CategoryId: it.CategoryID,
		Status: &status, Priority: &priority, AssigneeId: it.AssigneeID,
		CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt,
	}
	lookup := func(id *uuid.UUID) *v1gen.UserSummary {
		if id == nil {
			return nil
		}
		return people[*id]
	}
	out.Assignee, out.CreatedBy = lookup(it.AssigneeID), lookup(it.CreatedByID)
	if it.Completed {
		out.CompletedBy, out.CompletedAt = lookup(it.CompletedByID), it.CompletedAt
	}
	if it.Due != "" {
		if day, err := time.Parse(todoDateLayout, it.Due); err == nil {
			out.Due = &openapi_types.Date{Time: day}
		}
	}
	if it.Notes != "" {
		notes := it.Notes
		out.Notes = &notes
	}
	if len(it.Links) > 0 {
		links := make([]v1gen.TodoLink, len(it.Links))
		for i, l := range it.Links {
			links[i] = v1gen.TodoLink{Kind: v1gen.TodoLinkKind(l.Kind), Ref: l.Ref}
			if l.Repo != "" {
				repo := l.Repo
				links[i].Repo = &repo
			}
			if l.Kind != string(v1gen.TodoLinkIssue) && l.Kind != string(v1gen.TodoLinkPull) {
				continue
			}
			if row, ok := issues[todoLinkKey{repo: strings.ToLower(l.Repo), number: l.Ref}]; ok {
				title, state := row.Title, v1gen.TodoLinkState(row.State)
				if row.Merged {
					state = v1gen.TodoLinkMerged
				}
				links[i].Title, links[i].State = &title, &state
			}
		}
		out.Links = &links
	}
	return out
}

// resolveLinks reads the title and state of the issues and pull requests the
// items link to, in repositories the caller can read: the list's own, or
// another one only when the repository lookup grants the caller access.
func (s todoScope) resolveLinks(ctx context.Context, items []storedTodoItem) (map[todoLinkKey]dbgen.ListTodoLinkedIssuesRow, error) {
	numbers := make(map[string][]int64)
	for _, it := range items {
		for _, l := range it.Links {
			if l.Kind != string(v1gen.TodoLinkIssue) && l.Kind != string(v1gen.TodoLinkPull) {
				continue
			}
			n, err := strconv.ParseInt(l.Ref, 10, 64)
			if err != nil {
				continue
			}
			repo := strings.ToLower(l.Repo)
			if !slices.Contains(numbers[repo], n) {
				numbers[repo] = append(numbers[repo], n)
			}
		}
	}
	out := make(map[todoLinkKey]dbgen.ListTodoLinkedIssuesRow)
	for repo, list := range numbers {
		id, ok, err := s.linkedRepo(ctx, repo)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		rows, err := s.q.ListTodoLinkedIssues(ctx, dbgen.ListTodoLinkedIssuesParams{RepoID: id, Numbers: list})
		if err != nil {
			return nil, fmt.Errorf("get todo linked issues: %w", err)
		}
		for _, row := range rows {
			out[todoLinkKey{repo: repo, number: strconv.FormatInt(row.Number, 10)}] = row
		}
	}
	return out, nil
}

// linkedRepo finds the repository of a link: "" is the list's repository.
func (s todoScope) linkedRepo(ctx context.Context, path string) (uuid.UUID, bool, error) {
	if path == "" {
		return s.repo.UUID, s.repo.Valid, nil
	}
	if s.repos == nil {
		return uuid.Nil, false, nil
	}
	owner, name, _ := strings.Cut(path, "/")
	r, err := s.repos.Get(ctx, s.who, owner, name)
	var moved *repos.MovedError
	switch {
	case errors.Is(err, repos.ErrNotFound), errors.As(err, &moved):
		return uuid.Nil, false, nil
	case err != nil:
		return uuid.Nil, false, fmt.Errorf("get todo linked repository: %w", err)
	}
	return r.ID, true, nil
}

// publicItems resolves people and links of stored items for a response.
func (s todoScope) publicItems(ctx context.Context, items []storedTodoItem) ([]v1gen.TodoItem, error) {
	people, err := todoPeople(ctx, s.q, items)
	if err != nil {
		return nil, err
	}
	issues, err := s.resolveLinks(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]v1gen.TodoItem, len(items))
	for i, it := range items {
		out[i] = publicTodoItem(it, people, issues)
	}
	return out, nil
}
