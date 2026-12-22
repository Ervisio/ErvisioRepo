package app.ervisio.repo

import android.app.Application
import android.content.Context
import androidx.annotation.StringRes
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.core.content.edit
import app.ervisio.repo.data.Api
import app.ervisio.repo.data.ApiException
import app.ervisio.repo.data.Drafts
import app.ervisio.repo.data.Queries
import app.ervisio.repo.data.Repo
import app.ervisio.repo.data.RepoRef
import app.ervisio.repo.data.Session
import app.ervisio.repo.data.SessionStore
import app.ervisio.repo.data.TodoBoard
import app.ervisio.repo.data.Updates
import app.ervisio.repo.notify.InboxJob
import app.ervisio.repo.ui.theme.ThemeMode
import java.io.File
import java.io.IOException
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch

class ErvisioRepoApp : Application() {
    val state by lazy { AppState(this) }
}

/** The signed-in account with what it loaded. */
class Account(val session: Session, val api: Api, val drafts: Drafts, val scope: CoroutineScope) {
    val queries = Queries(scope)

    /** Branch chosen in each project; absent means the default one. */
    val refs = mutableStateMapOf<RepoRef, String>()

    fun repo(r: RepoRef) = queries.query("repo:$r:info") { api.repo(r) }
    fun todo(r: RepoRef) = queries.query("repo:$r:todo") { api.todo(r) }
    fun repos() = queries.pager<Repo>("me:repos", { it.id }) { offset, limit -> api.repos(offset, limit) }
    fun myTodos() = queries.query("me:todos") { api.myTodos() }
    fun unread() = queries.query("inbox:unread") { api.unread() }
    fun me() = queries.query("me:user") { api.me() }

    /** After a commit made here: the code, the history and the branches are no longer what was loaded. */
    fun codeChanged(r: RepoRef) = queries.drop(*listOf("tree:", "blob:", "tip:", "readme:", "commits", "branches").map { "repo:$r:$it" }.toTypedArray())

    /** The answer of a ToDo change is the whole list: show it and correct the counters. */
    fun putTodo(r: RepoRef, board: TodoBoard) {
        todo(r).put(board)
        repo(r).run { data?.let { put(it.copy(openTodoCount = board.open)) } }
        queries.invalidate("me:todos")
    }
}

class AppState(private val app: Application) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val sessions = SessionStore(app)
    private val prefs = app.getSharedPreferences("settings", Context.MODE_PRIVATE)

    private val drafts = Drafts(File(app.filesDir, "drafts"), scope)
    val updates = Updates(app, scope)

    var account by mutableStateOf(sessions.load()?.let(::account))
        private set

    /** The server refused the token: the sign-in page says why the user is back there. */
    var expired by mutableStateOf(false)
        private set

    var theme by mutableStateOf(ThemeMode.entries.firstOrNull { it.name == prefs.getString("theme", null) } ?: ThemeMode.System)
        private set
    var notify by mutableStateOf(prefs.getBoolean("notify", false))
        private set

    val messages = Channel<String>(Channel.CONFLATED)

    fun signIn(session: Session) {
        sessions.save(session)
        expired = false
        account = account(session)
    }

    fun signOut(expired: Boolean = false) {
        account?.scope?.coroutineContext?.get(Job)?.cancelChildren()
        sessions.clear()
        // An expired access keeps the edits: the same person signs in again.
        if (!expired) drafts.clear()
        changeNotify(false)
        this.expired = expired
        account = null
    }

    fun changeTheme(mode: ThemeMode) {
        theme = mode
        prefs.edit { putString("theme", mode.name) }
    }

    fun changeNotify(on: Boolean) {
        notify = on
        prefs.edit { putBoolean("notify", on) }
        if (on) InboxJob.schedule(app) else InboxJob.cancel(app)
    }

    fun say(@StringRes text: Int, vararg args: Any) {
        messages.trySend(app.getString(text, *args))
    }

    /** Runs a change asked by the user; a failure is told in a message, never swallowed. */
    fun change(failed: () -> Unit = {}, block: suspend () -> Unit): Job = (account?.scope ?: scope).launch {
        try {
            block()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed()
            messages.trySend(e.describe(app))
        }
    }

    private fun account(session: Session): Account {
        val own = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        // Answered from a background thread, possibly after another sign-in.
        val api = Api(session) { scope.launch { if (account?.session === session) signOut(expired = true) } }
        return Account(session, api, drafts, own)
    }
}

/** What went wrong, in the user's language; the server's own detail when it explains a refusal. */
fun Throwable.describe(context: Context): String = when (this) {
    is ApiException -> when {
        status == 401 -> context.getString(R.string.error_session)
        status == 404 -> context.getString(R.string.error_not_found)
        status == 429 -> context.getString(R.string.error_rate)
        status >= 500 -> context.getString(R.string.error_server)
        detail.isNotBlank() -> detail.replaceFirstChar(Char::uppercase)
        status == 403 -> context.getString(R.string.error_forbidden)
        else -> context.getString(R.string.error_status, status)
    }
    is IOException -> context.getString(R.string.error_network)
    else -> context.getString(R.string.error_unknown)
}

val LocalApp = staticCompositionLocalOf<AppState> { error("no app state") }
val LocalAccount = staticCompositionLocalOf<Account> { error("not signed in") }
