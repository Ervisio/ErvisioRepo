package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// todoScope is one shared Todo list (of a repository or an organization)
// opened by a signed-in member.
type todoScope struct {
	q     *dbgen.Queries
	repos Repos
	who   auth.Principal
	repo  uuid.NullUUID
	org   uuid.NullUUID
	user  uuid.UUID
	// repoRow and ownerKind describe the repository of a repository list.
	repoRow   dbgen.Repo
	ownerKind string
}

// isTodoPath reports whether path is one of the shared Todo endpoints:
// /orgs/{org}/todo[/items[/{id}]|/people], the same under
// /repos/{owner}/{name}, and /user/todos.
func isTodoPath(path string) bool {
	seg := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	if len(seg) == 2 && seg[0] == "user" && seg[1] == "todos" {
		return true
	}
	var rest []string
	switch {
	case len(seg) >= 3 && seg[0] == "orgs" && seg[2] == "todo":
		rest = seg[3:]
	case len(seg) >= 4 && seg[0] == "repos" && seg[3] == "todo":
		rest = seg[4:]
	default:
		return false
	}
	switch len(rest) {
	case 0:
		return true
	case 1:
		return rest[0] == "items" || rest[0] == "people"
	case 2:
		return rest[0] == "items"
	}
	return false
}

func boundTodoRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") && isTodoPath(r.URL.Path) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Body != nil && (r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodPost) {
				r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			}
		}
		next.ServeHTTP(w, r)
	})
}

type todoProblem problemResponse

func (p todoProblem) write(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	return problemResponse(p).write(w)
}

func (p todoProblem) VisitGetOrgTodoResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p todoProblem) VisitPutOrgTodoResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p todoProblem) VisitPatchOrgTodoResponse(w http.ResponseWriter) error { return p.write(w) }
func (p todoProblem) VisitGetRepoTodoResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitPutRepoTodoResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitPatchRepoTodoResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p todoProblem) VisitCreateOrgTodoItemResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitUpdateOrgTodoItemResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitListOrgTodoPeopleResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitCreateRepoTodoItemResponse(w http.ResponseWriter) error { return p.write(w) }
func (p todoProblem) VisitUpdateRepoTodoItemResponse(w http.ResponseWriter) error { return p.write(w) }
func (p todoProblem) VisitListRepoTodoPeopleResponse(w http.ResponseWriter) error { return p.write(w) }
func (p todoProblem) VisitListMyTodosResponse(w http.ResponseWriter) error        { return p.write(w) }
func (p todoProblem) VisitDeleteOrgTodoItemResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p todoProblem) VisitDeleteRepoTodoItemResponse(w http.ResponseWriter) error { return p.write(w) }

var errTodoNotFound = errors.New("todo list not found")
var errTodoItemNotFound = errors.New("todo item not found")
var errTodoConflict = errors.New("the todo list changed; reload and try again")
var errTodoUnavailable = errors.New("todo lists are not available")

func todoFailure(err error) (todoProblem, error) {
	var invalid todoInvalid
	switch {
	case errors.As(err, &invalid):
		return todoProblem(badRequest(invalid.Error())), nil
	case errors.Is(err, errTodoNotFound):
		return todoProblem{status: http.StatusNotFound, detail: errTodoNotFound.Error()}, nil
	case errors.Is(err, errTodoItemNotFound):
		return todoProblem{status: http.StatusNotFound, detail: errTodoItemNotFound.Error()}, nil
	case errors.Is(err, errTodoConflict):
		return todoProblem{status: http.StatusConflict, detail: errTodoConflict.Error()}, nil
	case errors.Is(err, errTodoUnavailable):
		return todoProblem{status: http.StatusServiceUnavailable, detail: errTodoUnavailable.Error()}, nil
	default:
		return todoProblem{}, err
	}
}

// todoPerson reports whether who is a person (not an app, job or bot token).
func todoPerson(who auth.Principal) bool {
	return who.UserID != uuid.Nil && !who.Automated() && who.UserApp == nil && who.App == nil
}

// todoRepoAccess reports whether who can open the Todo list of r: access
// through ownership, collaboration, a team or organization membership.
// Public visibility and instance administration do not count.
func todoRepoAccess(ctx context.Context, q *dbgen.Queries, who auth.Principal, r dbgen.Repo, ownerKind string) (bool, error) {
	facts, err := repos.Facts(ctx, q, who, r, ownerKind)
	if err != nil {
		return false, fmt.Errorf("get todo repository membership: %w", err)
	}
	facts.Visibility = authz.Private
	facts.InstanceAdmin = false
	return authz.RepoPermission(facts) >= authz.PermRead, nil
}

func todoOrgAccess(ctx context.Context, q *dbgen.Queries, user, org uuid.UUID) (bool, error) {
	role, err := q.GetOrgMemberRole(ctx, dbgen.GetOrgMemberRoleParams{OrgID: org, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get todo organization membership: %w", err)
	}
	return authz.OrgRole(role).Member(), nil
}

func (s *v1Server) todoScope(ctx context.Context, owner, name string, repository bool) (todoScope, error) {
	who := principal(ctx)
	if !todoPerson(who) {
		return todoScope{}, errTodoNotFound
	}
	if s.db == nil {
		return todoScope{}, errTodoUnavailable
	}
	q := dbgen.New(s.db)
	scope := todoScope{q: q, repos: s.repos, who: who, user: who.UserID}
	if !repository {
		org, err := q.GetOrgByName(ctx, name)
		if errors.Is(err, pgx.ErrNoRows) {
			return todoScope{}, errTodoNotFound
		}
		if err != nil {
			return todoScope{}, fmt.Errorf("get todo organization: %w", err)
		}
		ok, err := todoOrgAccess(ctx, q, who.UserID, org.ID)
		if err != nil {
			return todoScope{}, err
		}
		if !ok {
			return todoScope{}, errTodoNotFound
		}
		scope.org = uuid.NullUUID{UUID: org.ID, Valid: true}
		return scope, nil
	}

	row, err := q.GetRepoByPath(ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return todoScope{}, errTodoNotFound
	}
	if err != nil {
		return todoScope{}, fmt.Errorf("get todo repository: %w", err)
	}
	ok, err := todoRepoAccess(ctx, q, who, row.Repo, row.OwnerKind)
	if err != nil {
		return todoScope{}, err
	}
	if !ok {
		return todoScope{}, errTodoNotFound
	}
	scope.repo = uuid.NullUUID{UUID: row.Repo.ID, Valid: true}
	scope.repoRow, scope.ownerKind = row.Repo, row.OwnerKind
	return scope, nil
}

// checkAssignee fails unless user is an active person who can open the list.
func (s todoScope) checkAssignee(ctx context.Context, user uuid.UUID) error {
	const msg = "the assignee must be someone who can open this list"
	if s.org.Valid {
		ok, err := todoOrgAccess(ctx, s.q, user, s.org.UUID)
		if err != nil {
			return err
		}
		if !ok {
			return todoInvalid(msg)
		}
		return nil
	}
	u, err := s.q.GetUserByID(ctx, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return todoInvalid(msg)
	}
	if err != nil {
		return fmt.Errorf("get todo assignee: %w", err)
	}
	if u.SuspendedAt.Valid || u.IsBot {
		return todoInvalid(msg)
	}
	ok, err := todoRepoAccess(ctx, s.q, auth.Principal{UserID: u.ID, Username: u.Username, Role: u.Role, Method: auth.MethodSession}, s.repoRow, s.ownerKind)
	if err != nil {
		return err
	}
	if !ok {
		return todoInvalid(msg)
	}
	return nil
}

func (s todoScope) snapshot(ctx context.Context) (dbgen.GetSharedTodoRow, error) {
	row, err := s.q.GetSharedTodo(ctx, dbgen.GetSharedTodoParams{RepoID: s.repo, OrgID: s.org})
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.GetSharedTodoRow{}, nil
	}
	if err != nil {
		return dbgen.GetSharedTodoRow{}, fmt.Errorf("get shared todo: %w", err)
	}
	return row, nil
}

func (s todoScope) board(ctx context.Context, revision int64, categories []v1gen.TodoCategory, items []storedTodoItem) (v1gen.TodoBoard, error) {
	public, err := s.publicItems(ctx, items)
	if err != nil {
		return v1gen.TodoBoard{}, err
	}
	return v1gen.TodoBoard{Revision: revision, Categories: categories, Items: public}, nil
}

func (s todoScope) get(ctx context.Context) (v1gen.TodoViewJSONResponse, error) {
	row, err := s.snapshot(ctx)
	if err != nil {
		return v1gen.TodoViewJSONResponse{}, err
	}
	categories := []v1gen.TodoCategory{}
	if row.Revision != 0 {
		if categories, err = decodeTodoCategories(row.Categories); err != nil {
			return v1gen.TodoViewJSONResponse{}, err
		}
	}
	items, err := decodeTodoItems(row)
	if err != nil {
		return v1gen.TodoViewJSONResponse{}, err
	}
	board, err := s.board(ctx, row.Revision, categories, items)
	if err != nil {
		return v1gen.TodoViewJSONResponse{}, err
	}
	collapsed, err := s.q.GetSharedTodoPreference(ctx, dbgen.GetSharedTodoPreferenceParams{
		RepoID: s.repo, OrgID: s.org, UserID: s.user,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return v1gen.TodoViewJSONResponse{}, fmt.Errorf("get todo preference: %w", err)
	}
	cacheControl := "no-store"
	return v1gen.TodoViewJSONResponse{
		Body:    v1gen.TodoView{Board: board, Collapsed: collapsed},
		Headers: v1gen.TodoViewResponseHeaders{CacheControl: &cacheControl},
	}, nil
}

func validateTodoBoard(board *v1gen.TodoBoardWrite) string {
	if board == nil || board.Revision < 0 || board.Categories == nil || board.Items == nil {
		return "revision, categories and items are required"
	}
	if len(board.Categories) > maxTodoCategories || len(board.Items) > maxTodoItems {
		return fmt.Sprintf("at most %d categories and %d items are allowed", maxTodoCategories, maxTodoItems)
	}
	categories := make(map[uuid.UUID]struct{}, len(board.Categories))
	for i := range board.Categories {
		category := &board.Categories[i]
		category.Name = strings.TrimSpace(category.Name)
		if category.Id == uuid.Nil || !todoTextValid(category.Name, 80) {
			return "every category needs a valid ID and a name of 1 to 80 characters"
		}
		if _, duplicate := categories[category.Id]; duplicate {
			return "category IDs must be unique"
		}
		categories[category.Id] = struct{}{}
	}
	items := make(map[uuid.UUID]struct{}, len(board.Items))
	for i := range board.Items {
		item := &board.Items[i]
		item.Title = strings.TrimSpace(item.Title)
		if item.Id == uuid.Nil || !todoTextValid(item.Title, maxTodoTitle) {
			return fmt.Sprintf("every item needs a valid ID and a title of 1 to %d characters", maxTodoTitle)
		}
		if _, duplicate := items[item.Id]; duplicate {
			return "item IDs must be unique"
		}
		items[item.Id] = struct{}{}
		if item.CategoryId != nil {
			if _, ok := categories[*item.CategoryId]; !ok {
				return "item category does not exist"
			}
		}
	}
	return ""
}

func (s todoScope) put(ctx context.Context, write v1gen.TodoBoardWrite) (v1gen.TodoBoardJSONResponse, error) {
	row, err := s.snapshot(ctx)
	if err != nil {
		return v1gen.TodoBoardJSONResponse{}, err
	}
	if row.Revision != write.Revision {
		return v1gen.TodoBoardJSONResponse{}, errTodoConflict
	}
	previous, err := decodeTodoItems(row)
	if err != nil {
		return v1gen.TodoBoardJSONResponse{}, err
	}
	items, err := s.mergeItems(ctx, write.Items, previous, time.Now().UTC())
	if err != nil {
		return v1gen.TodoBoardJSONResponse{}, err
	}
	revision, err := s.save(ctx, write.Revision, write.Categories, items)
	if err != nil {
		return v1gen.TodoBoardJSONResponse{}, err
	}
	board, err := s.board(ctx, revision, write.Categories, items)
	if err != nil {
		return v1gen.TodoBoardJSONResponse{}, err
	}
	cacheControl := "no-store"
	return v1gen.TodoBoardJSONResponse{Body: board, Headers: v1gen.TodoBoardResponseHeaders{CacheControl: &cacheControl}}, nil
}

func (s todoScope) save(ctx context.Context, expected int64, categories []v1gen.TodoCategory, items []storedTodoItem) (int64, error) {
	rawCategories, err := json.Marshal(categories)
	if err != nil {
		return 0, fmt.Errorf("encode todo categories: %w", err)
	}
	rawItems, err := json.Marshal(items)
	if err != nil {
		return 0, fmt.Errorf("encode todo items: %w", err)
	}
	// Attribution is derived from the expected revision and committed with the items in the same CAS.
	revision, err := s.q.SaveSharedTodo(ctx, dbgen.SaveSharedTodoParams{
		RepoID: s.repo, OrgID: s.org, ExpectedRevision: expected, Categories: rawCategories, Items: rawItems,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errTodoConflict
	}
	if err != nil {
		return 0, fmt.Errorf("save shared todo: %w", err)
	}
	return revision, nil
}

func (s todoScope) patch(ctx context.Context, collapsed bool) error {
	if err := s.q.SaveSharedTodoPreference(ctx, dbgen.SaveSharedTodoPreferenceParams{
		RepoID: s.repo, OrgID: s.org, UserID: s.user, Collapsed: collapsed,
	}); err != nil {
		return fmt.Errorf("save todo preference: %w", err)
	}
	return nil
}

// todoEdit changes the stored items of the latest revision and returns the
// ID of the item it touched.
type todoEdit func(categories []v1gen.TodoCategory, items []storedTodoItem, now time.Time) ([]storedTodoItem, uuid.UUID, error)

// editItem applies edit to the latest revision, retrying when another write
// lands in between, so single-item changes never conflict.
func (s todoScope) editItem(ctx context.Context, edit todoEdit) (v1gen.TodoItemSavedJSONResponse, error) {
	for range 5 {
		row, err := s.snapshot(ctx)
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		categories, err := decodeTodoCategories(row.Categories)
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		previous, err := decodeTodoItems(row)
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		items, id, err := edit(categories, previous, time.Now().UTC())
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		revision, err := s.save(ctx, row.Revision, categories, items)
		if errors.Is(err, errTodoConflict) {
			continue
		}
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		board, err := s.board(ctx, revision, categories, items)
		if err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
		out := v1gen.TodoItemSaved{Board: board}
		for _, it := range board.Items {
			if it.Id == id {
				out.Item = it
			}
		}
		cacheControl := "no-store"
		return v1gen.TodoItemSavedJSONResponse{Body: out, Headers: v1gen.TodoItemSavedResponseHeaders{CacheControl: &cacheControl}}, nil
	}
	return v1gen.TodoItemSavedJSONResponse{}, errTodoConflict
}

// remove drops one item from the latest revision, retrying like editItem.
func (s todoScope) remove(ctx context.Context, id uuid.UUID) (v1gen.TodoBoardJSONResponse, error) {
	for range 5 {
		row, err := s.snapshot(ctx)
		if err != nil {
			return v1gen.TodoBoardJSONResponse{}, err
		}
		categories, err := decodeTodoCategories(row.Categories)
		if err != nil {
			return v1gen.TodoBoardJSONResponse{}, err
		}
		items, err := decodeTodoItems(row)
		if err != nil {
			return v1gen.TodoBoardJSONResponse{}, err
		}
		at := slices.IndexFunc(items, func(it storedTodoItem) bool { return it.ID == id })
		if at < 0 {
			return v1gen.TodoBoardJSONResponse{}, errTodoItemNotFound
		}
		items = slices.Delete(slices.Clone(items), at, at+1)
		revision, err := s.save(ctx, row.Revision, categories, items)
		if errors.Is(err, errTodoConflict) {
			continue
		}
		if err != nil {
			return v1gen.TodoBoardJSONResponse{}, err
		}
		board, err := s.board(ctx, revision, categories, items)
		if err != nil {
			return v1gen.TodoBoardJSONResponse{}, err
		}
		cacheControl := "no-store"
		return v1gen.TodoBoardJSONResponse{Body: board, Headers: v1gen.TodoBoardResponseHeaders{CacheControl: &cacheControl}}, nil
	}
	return v1gen.TodoBoardJSONResponse{}, errTodoConflict
}

func todoCategoryExists(categories []v1gen.TodoCategory, id uuid.UUID) bool {
	for _, c := range categories {
		if c.Id == id {
			return true
		}
	}
	return false
}

func (s todoScope) create(ctx context.Context, in v1gen.TodoItemCreate) (v1gen.TodoItemSavedJSONResponse, error) {
	it := storedTodoItem{ID: uuid.New(), Title: strings.TrimSpace(in.Title), Status: todoStatusTodo, CategoryID: in.CategoryId, AssigneeID: in.AssigneeId}
	if in.Id != nil {
		if *in.Id == uuid.Nil {
			return v1gen.TodoItemSavedJSONResponse{}, todoInvalid("item ID must not be empty")
		}
		it.ID = *in.Id
	}
	if !todoTextValid(it.Title, maxTodoTitle) {
		return v1gen.TodoItemSavedJSONResponse{}, todoInvalid(fmt.Sprintf("the title needs 1 to %d characters", maxTodoTitle))
	}
	var err error
	if in.Status != nil {
		if it.Status, err = parseTodoStatus(*in.Status); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	it.Completed = it.Status == todoStatusDone
	if in.Priority != nil {
		if it.Priority, err = parseTodoPriority(*in.Priority); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if it.Due, err = todoDueOf(in.Due); err != nil {
		return v1gen.TodoItemSavedJSONResponse{}, err
	}
	if in.Notes != nil {
		if it.Notes, err = parseTodoNotes(*in.Notes); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.Links != nil {
		if it.Links, err = parseTodoLinks(*in.Links, s.org.Valid); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if it.AssigneeID != nil {
		if err := s.checkAssignee(ctx, *it.AssigneeID); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	return s.editItem(ctx, func(categories []v1gen.TodoCategory, items []storedTodoItem, now time.Time) ([]storedTodoItem, uuid.UUID, error) {
		if len(items) >= maxTodoItems {
			return nil, uuid.Nil, todoInvalid(fmt.Sprintf("the list already has %d items", maxTodoItems))
		}
		for _, old := range items {
			if old.ID == it.ID {
				return nil, uuid.Nil, todoInvalid("an item with this ID already exists")
			}
		}
		if it.CategoryID != nil && !todoCategoryExists(categories, *it.CategoryID) {
			return nil, uuid.Nil, todoInvalid("item category does not exist")
		}
		return append(items, stamp(it, storedTodoItem{}, false, s.user, now)), it.ID, nil
	})
}

// optionalUUID reads "" as nil and anything else as a UUID.
func optionalUUID(text, field string) (*uuid.UUID, error) {
	if text == "" {
		return nil, nil
	}
	id, err := uuid.Parse(text)
	if err != nil || id == uuid.Nil {
		return nil, todoInvalid(field + " must be a UUID or empty")
	}
	return &id, nil
}

func (s todoScope) update(ctx context.Context, id uuid.UUID, in v1gen.TodoItemPatch) (v1gen.TodoItemSavedJSONResponse, error) {
	// Validate the request once; the edit below runs again on a conflict.
	var (
		title, status, priority, due, notes string
		category, assignee                  *uuid.UUID
		links                               []storedTodoLink
		err                                 error
	)
	if in.Title != nil {
		if title = strings.TrimSpace(*in.Title); !todoTextValid(title, maxTodoTitle) {
			return v1gen.TodoItemSavedJSONResponse{}, todoInvalid(fmt.Sprintf("the title needs 1 to %d characters", maxTodoTitle))
		}
	}
	if in.Status != nil {
		if status, err = parseTodoStatus(*in.Status); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.Priority != nil {
		if priority, err = parseTodoPriority(*in.Priority); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.Due != nil {
		if due, err = parseTodoDue(strings.TrimSpace(*in.Due)); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.Notes != nil {
		if notes, err = parseTodoNotes(*in.Notes); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.CategoryId != nil {
		if category, err = optionalUUID(strings.TrimSpace(*in.CategoryId), "categoryId"); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.AssigneeId != nil {
		if assignee, err = optionalUUID(strings.TrimSpace(*in.AssigneeId), "assigneeId"); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	if in.Links != nil {
		if links, err = parseTodoLinks(*in.Links, s.org.Valid); err != nil {
			return v1gen.TodoItemSavedJSONResponse{}, err
		}
	}
	checked := false
	return s.editItem(ctx, func(categories []v1gen.TodoCategory, items []storedTodoItem, now time.Time) ([]storedTodoItem, uuid.UUID, error) {
		at := -1
		for i, it := range items {
			if it.ID == id {
				at = i
			}
		}
		if at < 0 {
			return nil, uuid.Nil, errTodoItemNotFound
		}
		old := items[at]
		it := old
		it.Status = old.status()
		if in.Title != nil {
			it.Title = title
		}
		if in.Status != nil {
			it.Status = status
		}
		it.Completed = it.Status == todoStatusDone
		if in.Priority != nil {
			it.Priority = priority
		}
		if in.Due != nil {
			it.Due = due
		}
		if in.Notes != nil {
			it.Notes = notes
		}
		if in.Links != nil {
			it.Links = links
		}
		if in.CategoryId != nil {
			if category != nil && !todoCategoryExists(categories, *category) {
				return nil, uuid.Nil, todoInvalid("item category does not exist")
			}
			it.CategoryID = category
		}
		if in.AssigneeId != nil {
			it.AssigneeID = assignee
			if assignee != nil && !sameUUID(old.AssigneeID, assignee) && !checked {
				if err := s.checkAssignee(ctx, *assignee); err != nil {
					return nil, uuid.Nil, err
				}
				checked = true
			}
		}
		next := slices.Clone(items)
		next[at] = stamp(it, old, true, s.user, now)
		return next, id, nil
	})
}

func (s todoScope) people(ctx context.Context) ([]v1gen.TodoPerson, error) {
	out := []v1gen.TodoPerson{}
	if s.org.Valid {
		rows, err := s.q.ListTodoOrgPeople(ctx, s.org.UUID)
		if err != nil {
			return nil, fmt.Errorf("list todo organization people: %w", err)
		}
		for _, r := range rows {
			out = append(out, v1gen.TodoPerson{Id: r.ID, Username: r.Username, DisplayName: r.DisplayName, AvatarUrl: r.AvatarUrl})
		}
		return out, nil
	}
	rows, err := s.q.ListTodoRepoPeople(ctx, s.repo.UUID)
	if err != nil {
		return nil, fmt.Errorf("list todo repository people: %w", err)
	}
	for _, r := range rows {
		out = append(out, v1gen.TodoPerson{Id: r.ID, Username: r.Username, DisplayName: r.DisplayName, AvatarUrl: r.AvatarUrl})
	}
	return out, nil
}

func (s *v1Server) GetOrgTodo(ctx context.Context, req v1gen.GetOrgTodoRequestObject) (v1gen.GetOrgTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.get(ctx)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.GetOrgTodo200JSONResponse{TodoViewJSONResponse: out}, nil
}

func (s *v1Server) GetRepoTodo(ctx context.Context, req v1gen.GetRepoTodoRequestObject) (v1gen.GetRepoTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.get(ctx)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.GetRepoTodo200JSONResponse{TodoViewJSONResponse: out}, nil
}

func (s *v1Server) PutOrgTodo(ctx context.Context, req v1gen.PutOrgTodoRequestObject) (v1gen.PutOrgTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	if detail := validateTodoBoard(req.Body); detail != "" {
		return todoProblem(badRequest(detail)), nil
	}
	out, err := scope.put(ctx, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.PutOrgTodo200JSONResponse{TodoBoardJSONResponse: out}, nil
}

// todoDrops reports whether saving next deletes an item or a category of
// board.
func todoDrops(board v1gen.TodoBoard, next v1gen.TodoBoardWrite) bool {
	return slices.ContainsFunc(board.Items, func(old v1gen.TodoItem) bool {
		return !slices.ContainsFunc(next.Items, func(i v1gen.TodoItemWrite) bool { return i.Id == old.Id })
	}) || slices.ContainsFunc(board.Categories, func(old v1gen.TodoCategory) bool {
		return !slices.ContainsFunc(next.Categories, func(c v1gen.TodoCategory) bool { return c.Id == old.Id })
	})
}

func (s *v1Server) PutRepoTodo(ctx context.Context, req v1gen.PutRepoTodoRequestObject) (v1gen.PutRepoTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	if detail := validateTodoBoard(req.Body); detail != "" {
		return todoProblem(badRequest(detail)), nil
	}
	if !destructiveAllowed(ctx) {
		view, err := scope.get(ctx)
		if err != nil {
			return todoFailure(err)
		}
		if todoDrops(view.Body.Board, *req.Body) {
			return todoProblem(errDestructive), nil
		}
	}
	out, err := scope.put(ctx, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.PutRepoTodo200JSONResponse{TodoBoardJSONResponse: out}, nil
}

func (s *v1Server) PatchOrgTodo(ctx context.Context, req v1gen.PatchOrgTodoRequestObject) (v1gen.PatchOrgTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	if err := scope.patch(ctx, req.Body.Collapsed); err != nil {
		return todoFailure(err)
	}
	return v1gen.PatchOrgTodo204Response{}, nil
}

func (s *v1Server) PatchRepoTodo(ctx context.Context, req v1gen.PatchRepoTodoRequestObject) (v1gen.PatchRepoTodoResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	if err := scope.patch(ctx, req.Body.Collapsed); err != nil {
		return todoFailure(err)
	}
	return v1gen.PatchRepoTodo204Response{}, nil
}

func (s *v1Server) CreateOrgTodoItem(ctx context.Context, req v1gen.CreateOrgTodoItemRequestObject) (v1gen.CreateOrgTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	out, err := scope.create(ctx, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.CreateOrgTodoItem201JSONResponse{TodoItemSavedJSONResponse: out}, nil
}

func (s *v1Server) CreateRepoTodoItem(ctx context.Context, req v1gen.CreateRepoTodoItemRequestObject) (v1gen.CreateRepoTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	out, err := scope.create(ctx, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.CreateRepoTodoItem201JSONResponse{TodoItemSavedJSONResponse: out}, nil
}

func (s *v1Server) UpdateOrgTodoItem(ctx context.Context, req v1gen.UpdateOrgTodoItemRequestObject) (v1gen.UpdateOrgTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	out, err := scope.update(ctx, req.ItemId, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.UpdateOrgTodoItem200JSONResponse{TodoItemSavedJSONResponse: out}, nil
}

func (s *v1Server) UpdateRepoTodoItem(ctx context.Context, req v1gen.UpdateRepoTodoItemRequestObject) (v1gen.UpdateRepoTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	if req.Body == nil {
		return todoProblem(badRequest("missing body")), nil
	}
	out, err := scope.update(ctx, req.ItemId, *req.Body)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.UpdateRepoTodoItem200JSONResponse{TodoItemSavedJSONResponse: out}, nil
}

func (s *v1Server) DeleteOrgTodoItem(ctx context.Context, req v1gen.DeleteOrgTodoItemRequestObject) (v1gen.DeleteOrgTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.remove(ctx, req.ItemId)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.DeleteOrgTodoItem200JSONResponse{TodoBoardJSONResponse: out}, nil
}

func (s *v1Server) DeleteRepoTodoItem(ctx context.Context, req v1gen.DeleteRepoTodoItemRequestObject) (v1gen.DeleteRepoTodoItemResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.remove(ctx, req.ItemId)
	if err != nil {
		return todoFailure(err)
	}
	return v1gen.DeleteRepoTodoItem200JSONResponse{TodoBoardJSONResponse: out}, nil
}

func (s *v1Server) ListOrgTodoPeople(ctx context.Context, req v1gen.ListOrgTodoPeopleRequestObject) (v1gen.ListOrgTodoPeopleResponseObject, error) {
	scope, err := s.todoScope(ctx, "", req.Org, false)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.people(ctx)
	if err != nil {
		return todoFailure(err)
	}
	cacheControl := "no-store"
	return v1gen.ListOrgTodoPeople200JSONResponse{Body: out, Headers: v1gen.ListOrgTodoPeople200ResponseHeaders{CacheControl: &cacheControl}}, nil
}

func (s *v1Server) ListRepoTodoPeople(ctx context.Context, req v1gen.ListRepoTodoPeopleRequestObject) (v1gen.ListRepoTodoPeopleResponseObject, error) {
	scope, err := s.todoScope(ctx, req.Owner, req.Name, true)
	if err != nil {
		return todoFailure(err)
	}
	out, err := scope.people(ctx)
	if err != nil {
		return todoFailure(err)
	}
	cacheControl := "no-store"
	return v1gen.ListRepoTodoPeople200JSONResponse{Body: out, Headers: v1gen.ListRepoTodoPeople200ResponseHeaders{CacheControl: &cacheControl}}, nil
}
