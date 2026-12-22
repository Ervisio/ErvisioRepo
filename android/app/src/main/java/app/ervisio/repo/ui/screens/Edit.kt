package app.ervisio.repo.ui.screens

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.ervisio.repo.LocalAccount
import app.ervisio.repo.LocalApp
import app.ervisio.repo.R
import app.ervisio.repo.data.*
import app.ervisio.repo.describe
import app.ervisio.repo.ui.LocalNav
import app.ervisio.repo.ui.Route
import app.ervisio.repo.ui.kit.*
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.delay

private val PLAIN_KEYS = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri)
private const val SAVE_AFTER_MS = 700L

/** Android lays out the whole text when the editor opens: past this a mid-range phone would seem stuck. */
private const val MAX_LINES = 10_000

private enum class Asking { Commit, Delete, Discard }

/** What is on the server when a commit is refused because the file changed. [text] is null once it was deleted there. */
private class Newer(val op: String, val oid: String, val text: String?)

private fun Blob.draft(): Draft {
    // The editor works with plain line ends; a file that only has Windows ones gets them back.
    val lines = content.count { it == '\n' }
    val crlf = lines > 0 && Regex("\r\n").findAll(content).count() == lines
    return Draft(path, oid, if (crlf) content.replace("\r\n", "\n") else content, crlf)
}

private val Draft.content get() = if (crlf) text.replace("\n", "\r\n") else text

/**
 * Edits a file, or writes a new one, and commits it. Leaving the page never loses anything: what is not committed stays
 * as a draft on the phone until it is committed or discarded.
 */
@Composable
fun EditScreen(route: Route.Edit) {
    val (repo, branch, path, create) = route
    val account = LocalAccount.current
    val key = DraftKey(account.api.server, repo, branch, path, create)
    // The version being edited. Its text is what the editor opened with: the current one is in the editor.
    var base by remember { mutableStateOf<Draft?>(null) }
    var changed by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    LaunchedEffect(attempt) {
        error = null
        try {
            val draft = account.drafts.load(key)
            changed = draft != null
            base = draft ?: if (create) Draft(if (path.isEmpty()) "" else "$path/") else account.api.blob(repo, branch, path).also { if (!it.editable || it.content.count { c -> c == '\n' } > MAX_LINES) throw ApiException(409, "") }.draft()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e
        }
    }
    val failed = error
    val from = base
    when {
        failed is ApiException && failed.status == 409 -> EmptyState(KitIcon.File, stringResource(R.string.edit_not_allowed), stringResource(R.string.edit_not_allowed_text))
        failed != null -> ErrorState(failed) { attempt++ }
        from == null -> Column(Modifier.padding(horizontal = 14.dp)) { SkeletonRows() }
        else -> Editor(route, key, from, changed, { changed = it }, reload = { base = null; attempt++ })
    }
}

@Composable
private fun Editor(route: Route.Edit, key: DraftKey, opened: Draft, changed: Boolean, onChanged: (Boolean) -> Unit, reload: () -> Unit) {
    val (repo, branch, folder, create) = route
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    val context = LocalContext.current
    // Text as it is on the server; null when a draft was opened, that differs from it by definition.
    val original = remember { if (changed) null else opened.text }
    var path by rememberSaveable { mutableStateOf(opened.path) }
    var oid by rememberSaveable { mutableStateOf(opened.oid) }
    var edits by remember { mutableIntStateOf(0) }
    var cursor by rememberSaveable { mutableIntStateOf(0) }
    var asking by rememberSaveable { mutableStateOf<Asking?>(null) }
    var message by rememberSaveable { mutableStateOf("") }
    var newBranch by rememberSaveable { mutableStateOf("") }
    var onNew by rememberSaveable { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var refused by remember { mutableStateOf("") }
    var newer by remember { mutableStateOf<Newer?>(null) }
    val label = stringResource(R.string.edit_content, path)
    val palette = C
    val editor = remember { CodeEditor(context, opened.text, opened.path.ifEmpty { "x.txt" }, palette, label) { edits++; onChanged(true) } }
    // The commit or the discard has already decided what happens to the draft.
    var closed by remember { mutableStateOf(false) }

    fun draft() = Draft(path, oid, editor.text, opened.crlf)
    fun keep() {
        cursor = editor.selection
        if (!changed || closed) return
        account.drafts.save(key, draft())
    }
    LaunchedEffect(edits, path) {
        if (edits == 0 && path == opened.path) return@LaunchedEffect
        delay(SAVE_AFTER_MS)
        if (original != null && path == opened.path && editor.text == original) {
            onChanged(false)
            account.drafts.remove(key)
        } else {
            onChanged(true)
            keep()
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { keep() }
    val keepNow by rememberUpdatedState(::keep)
    DisposableEffect(editor) {
        if (cursor > 0) editor.moveTo(cursor)
        onDispose { keepNow(); editor.close() }
    }
    var told by rememberSaveable { mutableStateOf(!changed) }
    LaunchedEffect(Unit) { if (!told) app.say(R.string.edit_restored); told = true }

    fun done(result: FileEditResult, op: String, title: String) {
        closed = true
        account.drafts.remove(key)
        account.codeChanged(repo)
        editor.hideKeyboard()
        app.say(R.string.edit_committed, result.branch)
        val target = if (op == "delete") null else Route.File(repo, result.branch, path)
        if (nav.top != route) return
        // Out of the editor, and out of the page of a file that is gone.
        nav.pop()
        val under = nav.top as? Route.File
        val same = under?.path == folder && !create
        if (result.branch != branch) {
            account.refs[repo] = result.branch
            if (target != null) nav.push(target)
            nav.push(Route.NewPull(repo, branch, title))
        } else if (target == null) {
            if (same) nav.pop()
        } else if (!same) {
            nav.push(target)
        }
    }

    fun commit(op: String, fallback: String) {
        if (busy) return
        busy = true
        refused = ""
        val text = message.trim().ifEmpty { fallback }
        val mine = draft()
        app.change({ busy = false }) {
            try {
                val result = account.api.edit(repo, op, path.trim(), if (op == "delete") null else mine.content, oid, branch, if (onNew) newBranch.trim() else "", text)
                asking = null
                done(result, op, text.lineSequence().first())
            } catch (e: ApiException) {
                // The path of an update or a delete is only missing when somebody deleted the file.
                val current = if (e.status != 409 && e.status != 404 || op == "create") null else try {
                    account.api.blob(repo, branch, path).let { Newer(op, it.oid, it.content) }
                } catch (gone: ApiException) {
                    if (gone.status == 404) Newer(op, "", null) else throw gone
                }
                when {
                    current == null || current.oid == oid -> refused = e.describe(context)
                    // The answer to a commit that did go through was lost on the way.
                    op == "update" && !onNew && current.text == mine.content -> { asking = null; done(FileEditResult(branch), op, text) }
                    else -> { asking = null; newer = current }
                }
            } catch (e: java.io.IOException) {
                refused = e.describe(context)
            }
            busy = false
        }
    }

    val name = path.trim().trimStart('/')
    val valid = name.isNotEmpty() && !name.endsWith('/')
    val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    Column(Modifier.padding(horizontal = 14.dp)) {
        Buttons {
            if (create) Field(path, { path = it.take(1024); onChanged(true) }, stringResource(R.string.edit_file_name), Modifier.weight(1f), options = PLAIN_KEYS)
            else PathTitle(path, Modifier.weight(1f), stringResource(if (changed) R.string.edit_changed else R.string.edit_on_branch, branch))
            if (changed) SquareBtn(KitIcon.Trash, stringResource(R.string.edit_discard)) { asking = Asking.Discard }
            else if (!create) SquareBtn(KitIcon.Trash, stringResource(R.string.edit_delete)) { asking = Asking.Delete }
            Btn(stringResource(R.string.edit_commit), icon = KitIcon.Commit, primary = true, enabled = if (create) valid else changed) { editor.hideKeyboard(); refused = ""; asking = Asking.Commit }
        }
        Spacer(Modifier.height(10.dp))
        Card(Modifier.weight(1f)) { AndroidView({ editor }, Modifier.weight(1f).fillMaxWidth()) }
        if (typing) Keys(editor) else Spacer(Modifier.height(10.dp))
    }

    val what = asking
    if (what == Asking.Discard) {
        Sheet(stringResource(R.string.edit_discard_title), { asking = null }) {
            Text(stringResource(if (create) R.string.edit_discard_new else R.string.edit_discard_text), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
            Btn(stringResource(R.string.edit_discard), Modifier.fillMaxWidth(), KitIcon.Trash, danger = true) {
                asking = null
                closed = true
                account.drafts.remove(key)
                editor.hideKeyboard()
                nav.pop()
            }
            Btn(stringResource(R.string.cancel), Modifier.fillMaxWidth()) { asking = null }
        }
    } else if (what != null) {
        val op = if (what == Asking.Delete) "delete" else if (create || oid.isEmpty()) "create" else "update"
        val fallback = stringResource(when (op) { "create" -> R.string.edit_message_create; "delete" -> R.string.edit_message_delete; else -> R.string.edit_message_update }, name)
        Sheet(if (what == Asking.Delete) stringResource(R.string.edit_delete_title, path.substringAfterLast('/')) else stringResource(R.string.edit_commit_title), { if (!busy) asking = null }) {
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), Arrangement.spacedBy(10.dp)) {
                Text(name, Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.mono)
                FieldLabel(stringResource(R.string.edit_message))
                Field(message, { message = it.take(5000) }, fallback, minLines = 2, options = SENTENCES)
                Segments(listOf(false to stringResource(R.string.edit_on, branch), true to stringResource(R.string.edit_new_branch)), onNew) { onNew = it }
                if (onNew) {
                    Field(newBranch, { newBranch = it.take(255).replace(' ', '-') }, stringResource(R.string.edit_branch_name), options = PLAIN_KEYS)
                    Text(stringResource(R.string.edit_new_branch_text, branch), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.small)
                }
                if (refused.isNotEmpty()) Text(refused, Modifier.padding(horizontal = 4.dp), C.err, style = Type.body)
            }
            val ready = !onNew || newBranch.isNotBlank()
            if (op == "delete") Btn(stringResource(R.string.edit_delete), Modifier.fillMaxWidth(), KitIcon.Trash, danger = true, enabled = ready, busy = busy) { commit(op, fallback) }
            else Btn(stringResource(R.string.edit_commit), Modifier.fillMaxWidth(), KitIcon.Commit, primary = true, enabled = ready, busy = busy) { commit(op, fallback) }
        }
    }

    val other = newer
    if (other != null) {
        Sheet(stringResource(R.string.edit_conflict), { newer = null }) {
            Text(stringResource(if (other.text == null) R.string.edit_conflict_gone else R.string.edit_conflict_text, path), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
            Btn(stringResource(R.string.edit_copy_mine), Modifier.fillMaxWidth(), KitIcon.Copy) { context.copy(editor.text); app.say(R.string.copied) }
            if (other.text != null) Btn(stringResource(R.string.edit_load_latest), Modifier.fillMaxWidth(), KitIcon.Download) {
                newer = null
                closed = true
                account.drafts.remove(key)
                reload()
            }
            if (other.op == "update") Btn(stringResource(R.string.edit_overwrite), Modifier.fillMaxWidth(), KitIcon.Upload, danger = true) {
                newer = null
                oid = other.oid
                asking = Asking.Commit
            }
            Btn(stringResource(R.string.cancel), Modifier.fillMaxWidth()) { newer = null }
        }
    }
}

private const val SYMBOLS = "{}()[]<>\"'`=:;,./\\-_+*&|!?#$@%"

/** What code needs and phone keyboards hide behind a second page. */
@Composable
private fun Keys(editor: CodeEditor) = Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).height(48.dp)) {
    Key("⇥", stringResource(R.string.edit_tab), 26) { editor.type("\t") }
    Key("↶", stringResource(R.string.edit_undo), 26) { editor.undo() }
    Key("↷", stringResource(R.string.edit_redo), 26) { editor.redo() }
    SYMBOLS.forEach { c -> Key("$c", "$c") { editor.type("$c") } }
}

@Composable
private fun Key(text: String, label: String, size: Int = 18, onClick: () -> Unit) = Box(
    Modifier.width(42.dp).fillMaxHeight().clickable(role = Role.Button, onClick = onClick).semantics { contentDescription = label },
    Alignment.Center,
) { Text(text, color = C.ink, style = Type.mono, fontSize = size.sp) }
