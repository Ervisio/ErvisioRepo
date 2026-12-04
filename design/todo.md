# ToDo

Variant Studio `033-todo-compatta`, decision of 2026-12-04: **B — Solo l'essenziale**. It replaces the shared Todo of rounds `002-shared-todo` A and `002-todo-overview` A (one list per repository or organization, a `ToDo 3/12` button in the Code toolbar, a panel in the organization aside). The list is the same data; what changes is where it lives and what an item carries.

## Where it lives

- **Repository tab** `/owner/name/todo`, between Pull requests and Actions, with the open count. The tab and the count exist only for people who can open the list (the server sends `openTodoCount` only to them). `?view=board` opens the Kanban, `?tab=mine|late|done` filters, `?cat=` picks a category, `?item=` opens an item.
- **My ToDo** `/todo`, in the site menu: items assigned to me, plus the ones I wrote for nobody, across every list I can open, grouped by repository or organization, tabs Open · Overdue · Done.
- **Quick add** from any page: `N` outside text fields, or New ▸ New ToDo. Title and list; the list defaults to the repository or organization on screen, else the last one used (`localStorage` `erepo.todo.lastBoard`). On the repository tab `N` focuses the page's own add line instead.
- **Organization panel** below Main languages: the same compact rows, the detail in a dialog, the folded state as before (per viewer).

## Item

Status (to do, in progress, done), assignee, due day, priority (none, low, medium, high), category, notes in Markdown (up to 4000 characters) and up to 8 links to issues, pull requests, branches or commits. Created by / at and completed by / at are kept by the server.

## Look

- One 38 px row: three-state box, title, a flag only for high priority, a link mark when there are links, the due day as plain text (red and bold when late, amber mixed toward `--ink` when today), a 20 px avatar or a dashed person when unassigned, ⋯ on hover or focus.
- Category groups in `--surface` boxes with a coloured dot (hues `--h-file`, `--h-log`, `--h-usr`, `--h-plg`, `--h-term`, `--h-svc` by position); done items behind a closed "Done · n" line.
- Inline detail on `--bg` with a 2 px `--accent` rule on the left: status pills, assignee menu, native date field, priority, category, notes, links, "Created by … · when", Esc closes and returns focus to the title.
- Kanban: three `--surface` columns with `--bg` cards (title, then due / flag / avatar; done cards show when they were completed). Dragging across columns changes the status, inside a column it reorders; the card menu moves by keyboard. Under 900 px the columns scroll sideways.
- Small text on `--surface` is `--ink2`; link chips keep their text in `--ink2` and colour only the icon (open `--ok`, merged or closed issue `--h-svc`, closed pull request `--err`, branch `--accent`).
- On phones rows grow to 44 px, titles wrap and the menu stays visible.

## Code

`web/src/pages/todo/`: `TodoPage.tsx` (tab), `TodoList.tsx` (rows, groups, add line, menus, drag and drop, dialogs), `TodoDetail.tsx`, `TodoKanban.tsx`, `MyTodoPage.tsx`, `QuickAdd.tsx`, `SharedTodo.tsx` (organization panel), `bits.tsx`, `board.ts`, `parse.ts`, `todo.css`; copy in `web/src/i18n/{en,it}/todo.json`. The shortcut lives in `web/src/ui/shell/QuickTodo.tsx`. Single-field changes go through `PATCH …/todo/items/{id}`, additions through `POST …/todo/items`; reordering, categories and deletions still `PUT` the whole list with its revision, and a conflict reloads the list.
