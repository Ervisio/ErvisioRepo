package app.ervisio.repo.ui.screens

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextDecoration
import java.time.LocalDate
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.put
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.ervisio.repo.LocalAccount
import app.ervisio.repo.LocalApp
import app.ervisio.repo.R
import app.ervisio.repo.data.*
import app.ervisio.repo.ui.LocalNav
import app.ervisio.repo.ui.Route
import app.ervisio.repo.ui.Section
import app.ervisio.repo.ui.kit.*
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type

/** Both ways of saying it: older boards only know completed. */
fun JsonObjectBuilder.status(done: Boolean) = put("status", if (done) "done" else "todo")

@Composable
fun TodoScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val todo = account.todo(repo)
    val canWrite = account.repo(repo).keepFresh().data?.canWrite == true
    var draft by rememberSaveable { mutableStateOf("") }
    var saving by remember { mutableStateOf(false) }
    var doneShown by rememberSaveable { mutableStateOf(false) }
    var editing by rememberSaveable { mutableStateOf<String?>(null) }

    fun add() {
        val title = draft.trim()
        if (title.isEmpty() || saving) return
        saving = true
        app.change {
            try {
                account.putTodo(repo, account.api.addTodo(repo, title))
                draft = ""
            } finally {
                saving = false
            }
        }
    }

    fun tick(item: TodoItem) {
        val board = todo.data ?: return
        val done = !item.completed
        // Shown at once; the server's answer or a reload settles it.
        todo.put(board.copy(items = board.items.map { if (it.id == item.id) it.copy(completed = done, status = if (done) "done" else "todo") else it }))
        app.change({ todo.refresh() }) { account.putTodo(repo, account.api.editTodo(repo, item.id) { status(done) }) }
    }

    Page(todo) {
        if (canWrite) {
            item {
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(C.surface).padding(5.dp), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
                    Field(draft, { draft = it.take(240) }, stringResource(R.string.todo_add_hint), Modifier.weight(1f), options = KeyboardOptions(KeyboardCapitalization.Sentences, imeAction = ImeAction.Done), onDone = ::add, background = C.bg)
                    SquareBtn(KitIcon.Plus, stringResource(R.string.add), primary = true, enabled = draft.isNotBlank() && !saving, onClick = ::add)
                }
            }
            gap()
        }
        loaded(todo) { board ->
            val (done, open) = board.items.partition { it.completed }
            if (open.isEmpty()) item { EmptyState(KitIcon.Todo, stringResource(R.string.todo_none), stringResource(R.string.todo_none_text)) }
            val names = board.categories.associate { it.id to it.name }
            // In the order of the site: uncategorized first, then each category.
            (listOf(null) + board.categories.map { it.id }).forEach { category ->
                val items = open.filter { it.categoryId.takeIf { id -> id in names } == category }
                if (items.isEmpty()) return@forEach
                if (category != null) item(key = "cat:$category") { SectionLabel(names.getValue(category), "${items.size}", Modifier.padding(top = 6.dp)) }
                cardItems(items, { it.id }) { TodoRow(it, onTick = if (canWrite) ({ tick(it) }) else null) { editing = it.id } }
            }
            if (done.isNotEmpty()) {
                gap()
                item { Btn(stringResource(if (doneShown) R.string.todo_hide_done else R.string.todo_show_done, done.size), Modifier.fillMaxWidth()) { doneShown = !doneShown } }
                if (doneShown) {
                    gap(8)
                    cardItems(done, { it.id }) { TodoRow(it, onTick = if (canWrite) ({ tick(it) }) else null) { editing = it.id } }
                }
            }
        }
    }
    val item = todo.data?.items?.firstOrNull { it.id == editing }
    if (item != null) TodoSheet(repo, item, todo.data?.categories.orEmpty(), canWrite) { editing = null }
}

@Composable
fun TodoRow(item: TodoItem, board: String = "", onTick: (() -> Unit)?, onOpen: () -> Unit) {
    val label = stringResource(if (item.completed) R.string.todo_reopen else R.string.todo_complete, item.title)
    Row(Modifier.fillMaxWidth().clickable(onClick = onOpen).heightIn(min = 52.dp).padding(end = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier.size(48.dp).then(if (onTick != null) Modifier.toggleable(item.completed, role = Role.Checkbox) { onTick() } else Modifier).semantics { contentDescription = label },
            Alignment.Center,
        ) { Check(item.completed) }
        Column(Modifier.weight(1f).padding(vertical = 8.dp)) {
            Text(item.title, color = if (item.completed) C.ink2 else C.ink, style = Type.label, maxLines = 3, overflow = TextOverflow.Ellipsis, textDecoration = if (item.completed) TextDecoration.LineThrough else null)
            val due = item.due?.let { runCatching { LocalDate.parse(it) }.getOrNull() }
            val facts = listOfNotNull(
                board.ifEmpty { null },
                if (item.state == "doing") stringResource(R.string.todo_doing) else null,
                due?.let { stringResource(R.string.todo_due, day(it)) },
                item.assignee?.let { it.displayName.ifBlank { it.username } },
            ).ifEmpty { listOfNotNull(ago(item.createdAt).ifEmpty { null }) }
            if (facts.isNotEmpty()) Text(facts.joinToString(", "), color = if (!item.completed && due != null && due < LocalDate.now()) C.err else C.ink2, style = Type.small, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (!item.completed) when (item.priority) {
            "high" -> Glyph(KitIcon.Flag, C.err, 18.dp, stringResource(R.string.priority_high))
            "medium" -> Glyph(KitIcon.Flag, C.warn, 18.dp, stringResource(R.string.priority_medium))
        }
    }
}

@Composable
private fun Check(on: Boolean) = Box(
    Modifier.size(22.dp).clip(RoundedCornerShape(7.dp)).background(if (on) C.accFill else C.ink3).padding(if (on) 0.dp else 2.dp).clip(RoundedCornerShape(5.dp)).background(if (on) C.accFill else C.bg),
    Alignment.Center,
) { if (on) Glyph(KitIcon.Check, C.onAccent, 15.dp, stroke = 3f) }

@Composable
private fun TodoSheet(repo: RepoRef, item: TodoItem, categories: List<TodoCategory>, canWrite: Boolean, onClose: () -> Unit) {
    val account = LocalAccount.current
    val app = LocalApp.current
    var title by rememberSaveable(item.id) { mutableStateOf(item.title) }
    var notes by rememberSaveable(item.id) { mutableStateOf(item.notes.orEmpty()) }
    var state by rememberSaveable(item.id) { mutableStateOf(item.state) }
    var priority by rememberSaveable(item.id) { mutableStateOf(item.priority) }
    var category by rememberSaveable(item.id) { mutableStateOf(item.categoryId.orEmpty()) }
    var deleting by remember { mutableStateOf(false) }
    Sheet(stringResource(R.string.todo_title), onClose) {
        if (!canWrite) {
            Text(item.title, Modifier.padding(horizontal = 4.dp), C.ink, style = Type.body)
            if (notes.isNotEmpty()) Markdown(notes, Modifier.padding(horizontal = 4.dp))
            return@Sheet
        }
        Field(title, { title = it.take(240) }, stringResource(R.string.todo_text), minLines = 2, options = KeyboardOptions(KeyboardCapitalization.Sentences))
        Segments(listOf("todo" to stringResource(R.string.todo_open), "doing" to stringResource(R.string.todo_doing), "done" to stringResource(R.string.todo_done)), state) { state = it }
        FieldLabel(stringResource(R.string.priority))
        Segments(listOf("none" to stringResource(R.string.priority_none), "low" to stringResource(R.string.priority_low), "medium" to stringResource(R.string.priority_medium), "high" to stringResource(R.string.priority_high)), priority) { priority = it }
        if (categories.isNotEmpty()) {
            FieldLabel(stringResource(R.string.category))
            Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) {
                (listOf(TodoCategory("", stringResource(R.string.category_none))) + categories).forEach { c -> Btn(c.name, icon = if (c.id == category) KitIcon.Check else null) { category = c.id } }
            }
        }
        Field(notes, { notes = it.take(4000) }, stringResource(R.string.notes), minLines = 2, options = KeyboardOptions(KeyboardCapitalization.Sentences))
        if (deleting) {
            Buttons {
                Btn(stringResource(R.string.cancel), Modifier.weight(1f)) { deleting = false }
                Btn(stringResource(R.string.todo_delete), Modifier.weight(1f), KitIcon.Trash, danger = true) {
                    onClose()
                    app.change {
                        account.api.deleteTodo(repo, item.id)
                        account.putTodo(repo, account.api.todo(repo))
                    }
                }
            }
            return@Sheet
        }
        Buttons {
            SquareBtn(KitIcon.Trash, stringResource(R.string.delete)) { deleting = true }
            Btn(stringResource(R.string.save), Modifier.weight(1f), primary = true, enabled = title.isNotBlank()) {
                onClose()
                app.change {
                    // Only what changed: someone may be editing the rest on the site.
                    account.putTodo(repo, account.api.editTodo(repo, item.id) {
                        if (title.trim() != item.title) put("title", title.trim())
                        if (state != item.state) put("status", state)
                        if (priority != item.priority) put("priority", priority)
                        if (category != item.categoryId.orEmpty()) put("categoryId", category)
                        if (notes != item.notes.orEmpty()) put("notes", notes)
                    })
                }
            }
        }
    }
}
