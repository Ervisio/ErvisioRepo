package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// myTodo is one item of the caller with its list, before the response.
type myTodo struct {
	board    v1gen.TodoBoardRef
	category *v1gen.TodoCategory
	item     storedTodoItem
	position int64
}

// myTodoBoards remembers, per list, whether the caller may open it and its
// categories, so every list is checked once.
type myTodoBoards struct {
	q          *dbgen.Queries
	who        auth.Principal
	access     map[uuid.UUID]bool
	categories map[uuid.UUID][]v1gen.TodoCategory
}

func (b *myTodoBoards) allowed(ctx context.Context, row dbgen.ListSharedTodoItemsForUserRow) (bool, error) {
	id := row.RepoID.UUID
	if row.OrgID.Valid {
		id = row.OrgID.UUID
	}
	if ok, seen := b.access[id]; seen {
		return ok, nil
	}
	ok := false
	switch {
	case row.OrgID.Valid:
		// Organization lists are open to sessions only, like their own endpoints.
		if b.who.Method == auth.MethodSession {
			var err error
			if ok, err = todoOrgAccess(ctx, b.q, b.who.UserID, row.OrgID.UUID); err != nil {
				return false, err
			}
		}
	case row.RepoID.Valid:
		r, err := b.q.GetRepo(ctx, row.RepoID.UUID)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return false, fmt.Errorf("get todo repository: %w", err)
		}
		if ok, err = todoRepoAccess(ctx, b.q, b.who, r.Repo, r.OwnerKind); err != nil {
			return false, err
		}
	}
	b.access[id] = ok
	return ok, nil
}

func (b *myTodoBoards) category(row dbgen.ListSharedTodoItemsForUserRow, id *uuid.UUID) (*v1gen.TodoCategory, error) {
	if id == nil {
		return nil, nil
	}
	key := row.RepoID.UUID
	if row.OrgID.Valid {
		key = row.OrgID.UUID
	}
	list, seen := b.categories[key]
	if !seen {
		var err error
		if list, err = decodeTodoCategories(row.Categories); err != nil {
			return nil, err
		}
		b.categories[key] = list
	}
	for _, c := range list {
		if c.Id == *id {
			c := c
			return &c, nil
		}
	}
	return nil, nil
}

func todoBoardRef(row dbgen.ListSharedTodoItemsForUserRow) v1gen.TodoBoardRef {
	if row.OrgID.Valid {
		return v1gen.TodoBoardRef{Kind: v1gen.TodoBoardOrg, Name: row.OwnerName, FullName: row.OwnerName}
	}
	owner := row.OwnerName
	return v1gen.TodoBoardRef{Kind: v1gen.TodoBoardRepo, Owner: &owner, Name: row.RepoName, FullName: owner + "/" + row.RepoName}
}

// ListMyTodos returns the caller's items across the lists they can open.
func (s *v1Server) ListMyTodos(ctx context.Context, req v1gen.ListMyTodosRequestObject) (v1gen.ListMyTodosResponseObject, error) {
	who := principal(ctx)
	if !todoPerson(who) {
		return todoFailure(errTodoNotFound)
	}
	if s.db == nil {
		return todoFailure(errTodoUnavailable)
	}
	state := v1gen.MyTodoStateOpen
	if req.Params.State != nil {
		if !req.Params.State.Valid() {
			return todoProblem(badRequest("state must be open, done or all")), nil
		}
		state = *req.Params.State
	}
	q := dbgen.New(s.db)
	rows, err := q.ListSharedTodoItemsForUser(ctx, who.UserID.String())
	if err != nil {
		return nil, fmt.Errorf("list my todo items: %w", err)
	}
	boards := &myTodoBoards{q: q, who: who, access: map[uuid.UUID]bool{}, categories: map[uuid.UUID][]v1gen.TodoCategory{}}
	out := v1gen.MyTodoList{Items: []v1gen.MyTodo{}}
	var mine []myTodo
	for _, row := range rows {
		ok, err := boards.allowed(ctx, row)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		var it storedTodoItem
		if err := json.Unmarshal(row.Item, &it); err != nil {
			return nil, fmt.Errorf("decode my todo item: %w", err)
		}
		done := it.status() == todoStatusDone
		if done {
			out.DoneCount++
		} else {
			out.OpenCount++
		}
		if (state == v1gen.MyTodoStateOpen && done) || (state == v1gen.MyTodoStateDone && !done) {
			continue
		}
		category, err := boards.category(row, it.CategoryID)
		if err != nil {
			return nil, err
		}
		mine = append(mine, myTodo{board: todoBoardRef(row), category: category, item: it, position: row.Position})
	}
	sort.SliceStable(mine, func(i, j int) bool {
		a, b := mine[i], mine[j]
		if (a.item.Due == "") != (b.item.Due == "") {
			return a.item.Due != ""
		}
		if a.item.Due != b.item.Due {
			return a.item.Due < b.item.Due
		}
		if a.board.FullName != b.board.FullName {
			return a.board.FullName < b.board.FullName
		}
		return a.position < b.position
	})
	items := make([]storedTodoItem, len(mine))
	for i, m := range mine {
		items[i] = m.item
	}
	people, err := todoPeople(ctx, q, items)
	if err != nil {
		return nil, err
	}
	for _, m := range mine {
		// Links stay unresolved here: rows show only that an item has some.
		out.Items = append(out.Items, v1gen.MyTodo{Board: m.board, Category: m.category, Item: publicTodoItem(m.item, people, nil)})
	}
	cacheControl := "no-store"
	return v1gen.ListMyTodos200JSONResponse{Body: out, Headers: v1gen.ListMyTodos200ResponseHeaders{CacheControl: &cacheControl}}, nil
}

// repoOpenTodos counts the open items of a repository list for getRepo; ok is
// false when the caller cannot open the list.
func (s *v1Server) repoOpenTodos(ctx context.Context, owner, name string) (int64, bool, error) {
	scope, err := s.todoScope(ctx, owner, name, true)
	if errors.Is(err, errTodoNotFound) || errors.Is(err, errTodoUnavailable) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := scope.q.CountOpenSharedTodoItems(ctx, dbgen.CountOpenSharedTodoItemsParams{RepoID: scope.repo})
	if err != nil {
		return 0, false, fmt.Errorf("count open todo items: %w", err)
	}
	return n, true, nil
}
