package app.ervisio.repo.ui.screens

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.ervisio.repo.BuildConfig
import app.ervisio.repo.LocalAccount
import app.ervisio.repo.LocalApp
import app.ervisio.repo.R
import app.ervisio.repo.data.Notification
import app.ervisio.repo.data.Repo
import app.ervisio.repo.data.RepoRef
import app.ervisio.repo.data.keepFresh
import app.ervisio.repo.notify.InboxJob
import app.ervisio.repo.ui.LocalNav
import app.ervisio.repo.ui.Route
import app.ervisio.repo.ui.Section
import app.ervisio.repo.ui.kit.*
import app.ervisio.repo.ui.picture
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.ThemeMode
import app.ervisio.repo.ui.theme.Type
import java.net.URI
import kotlinx.coroutines.delay

private const val HOME_TODOS = 5

@Composable
fun HomeScreen() {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val todos = account.myTodos()
    val repos = account.repos()
    val drafts = account.drafts.keys.filter { it.server == account.api.server }.sortedBy { "${it.repo} ${it.path}" }
    var all by rememberSaveable { mutableStateOf(false) }
    val app = LocalApp.current
    Page(todos, repos.first) {
        item { SectionLabel(stringResource(R.string.home_todo), style = Type.title) }
        loaded(todos) { mine ->
            val open = mine.items.filter { !it.item.completed }
            if (open.isEmpty()) item { Card { ListRow(stringResource(R.string.home_todo_none), lead = { Glyph(KitIcon.Check, C.ok) }) } }
            cardItems(if (all) open else open.take(HOME_TODOS), { "todo:${it.item.id}" }) { t ->
                // Organization lists are only shown: they have no page in the app yet.
                val repo = RepoRef(t.board.owner, t.board.name).takeIf { t.board.kind == "repo" }
                TodoRow(t.item, t.board.name, onTick = repo?.let { r ->
                    {
                        todos.put(mine.copy(items = mine.items - t))
                        app.change({ todos.refresh() }) { account.putTodo(r, account.api.editTodo(r, t.item.id) { status(true) }) }
                    }
                }) { if (repo != null) nav.open(repo, Section.Todo) }
            }
            if (open.size > HOME_TODOS) {
                gap(8)
                item { Btn(if (all) stringResource(R.string.show_less) else stringResource(R.string.show_all, open.size), Modifier.fillMaxWidth()) { all = !all } }
            }
        }
        if (drafts.isNotEmpty()) {
            gap(10)
            item { SectionLabel(stringResource(R.string.edit_drafts), style = Type.title) }
            cardItems(drafts, { "draft:$it" }) { d ->
                ListRow(if (d.create) stringResource(R.string.edit_new) else d.path.substringAfterLast('/'), sub = "${d.repo.name}, ${d.ref}", lead = { Glyph(KitIcon.Edit) }, trail = { Glyph(KitIcon.Right, size = 18.dp) }) {
                    nav.push(Route.Edit(d.repo, d.ref, d.path, d.create))
                }
            }
        }
        gap(10)
        item { SectionLabel(stringResource(R.string.projects), style = Type.title) }
        paged(repos, { "repo:${it.id}" }, empty = { EmptyState(KitIcon.Folder, stringResource(R.string.projects_none), stringResource(R.string.projects_none_text)) }) { ProjectRow(it, true) { nav.open(it.ref) } }
    }
}

@Composable
private fun ProjectRow(repo: Repo, withRun: Boolean, current: Boolean = false, onClick: () -> Unit) {
    val account = LocalAccount.current
    // Only the rows on screen ask for their last run.
    val runs = if (withRun) account.queries.query("repo:${repo.ref}:last") { account.api.runs(repo.ref, "", 1, 1).firstOrNull() }.keepFresh() else null
    val failed = runs?.data?.state?.takeIf { it.tone == Tone.Err }
    ListRow(
        repo.name,
        Modifier.background(if (current) C.sel else Color.Transparent),
        listOf(repo.owner, ago(repo.updatedAt)).filter { it.isNotEmpty() }.joinToString(", "),
        lead = { Avatar(repo.name, repo.picture()) },
        trail = {
            val run = runs?.data
            if (current) Glyph(KitIcon.Check, C.accent) else if (failed != null) Chip(stringResource(failed.label), Tone.Err) else if (run != null) StateGlyph(run.state, label = true)
        },
        onClick = onClick,
    )
}

/** The projects sheet: a filter over what is loaded, then every project. */
@Composable
fun ProjectPicker(current: RepoRef?, onPick: (RepoRef) -> Unit) {
    val repos = LocalAccount.current.repos()
    repos.first.keepFresh()
    var filter by remember { mutableStateOf("") }
    if (repos.items.size > 8) Field(filter, { filter = it }, stringResource(R.string.filter_projects))
    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 460.dp)) {
        loaded(repos.first) {
            val shown = repos.items.filter { filter.isBlank() || filter.trim().lowercase() in "${it.owner}/${it.name}".lowercase() }
            cardItems(shown, { it.id }) { ProjectRow(it, false, it.ref == current) { onPick(it.ref) } }
            if (!repos.ended) item { LaunchedEffect(shown.size) { repos.loadMore() }; Box(Modifier.fillMaxWidth().padding(12.dp), Alignment.Center) { Spinner() } }
        }
    }
}

@Composable
fun InboxScreen() {
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    val inbox = account.queries.pager<Notification>("inbox:all", { it.id }) { offset, limit -> account.api.notifications(offset, limit) }
    fun read(change: suspend () -> Unit) = app.change {
        change()
        account.queries.invalidate("inbox:")
    }
    Page(inbox.first, account.unread()) {
        item {
            // With large text the button goes under the title.
            FlowRow(
                Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 8.dp).heightIn(min = 48.dp),
                Arrangement.SpaceBetween,
                Arrangement.spacedBy(8.dp),
                Alignment.CenterVertically,
            ) {
                Heading(stringResource(R.string.tab_inbox))
                if (inbox.items.any { it.unread }) Btn(stringResource(R.string.inbox_read_all), icon = KitIcon.Check) { read { account.api.markAllRead() } }
            }
        }
        paged(inbox, { it.id }, empty = { EmptyState(KitIcon.Bell, stringResource(R.string.inbox_none), stringResource(R.string.inbox_none_text)) }) { n ->
            val repo = RepoRef(n.owner, n.repo)
            ListRow(
                n.title,
                sub = "$repo${if (n.number > 0) " #${n.number}" else ""}\n${n.summary}",
                titleLines = 2,
                titleStyle = if (n.unread) Type.label.copy(fontWeight = FontWeight.SemiBold) else Type.body,
                lead = { Glyph(subjectIcon(n.subjectType), if (n.unread) C.accent else C.ink3) },
                trail = {
                    Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Trail(ago(n.updatedAt))
                        if (n.unread) Box(Modifier.size(8.dp).clip(CircleShape).background(C.accent))
                    }
                },
            ) {
                if (n.unread) read { account.api.markRead(n.id) }
                when (n.subjectType) {
                    "issue" -> nav.push(Route.Issue(repo, n.number))
                    "pull_request" -> nav.push(Route.Pull(repo, n.number))
                    "release" -> nav.open(repo, Section.Releases)
                    else -> nav.open(repo, Section.Commits)
                }
            }
        }
    }
}

private fun subjectIcon(type: String) = when (type) {
    "issue" -> KitIcon.Issue
    "pull_request" -> KitIcon.Pr
    "release" -> KitIcon.Pkg
    else -> KitIcon.Commit
}

@Composable
fun ProfileScreen() {
    val app = LocalApp.current
    val account = LocalAccount.current
    val context = LocalContext.current
    val me = account.me()
    val meta = account.queries.query("me:meta") { account.api.meta() }
    var asking by rememberSaveable { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) app.changeNotify(true) else app.say(R.string.notify_denied)
    }
    // The permission can be taken away in the system settings.
    LaunchedEffect(Unit) { if (app.notify && !InboxJob.allowed(context)) app.changeNotify(false) }

    Page(me, meta) {
        loaded(me) { user ->
            item {
                Row(Modifier.padding(horizontal = 4.dp, vertical = 10.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                    Avatar(user.username, user.avatarUrl, 56.dp)
                    Column {
                        Heading(user.label)
                        Text(if (user.displayName.isBlank()) user.email else user.username, color = C.ink2, style = Type.body, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
        gap(8)
        item {
            Card {
                val set = { on: Boolean ->
                    if (!on) app.changeNotify(false)
                    else if (InboxJob.allowed(context)) app.changeNotify(true)
                    else if (Build.VERSION.SDK_INT >= 33) ask.launch(Manifest.permission.POST_NOTIFICATIONS)
                }
                ListRow(
                    stringResource(R.string.notify_title),
                    Modifier.toggleable(app.notify, role = Role.Switch, onValueChange = set),
                    stringResource(R.string.notify_text),
                    lead = { Glyph(KitIcon.Bell) },
                    trail = { Switch(app.notify, null, colors = SwitchDefaults.colors(checkedTrackColor = C.accFill, checkedThumbColor = C.onAccent, uncheckedTrackColor = C.raise, uncheckedThumbColor = C.ink2, uncheckedBorderColor = C.ink3)) },
                )
            }
        }
        gap(10)
        item { SectionLabel(stringResource(R.string.theme)) }
        item { Segments(listOf(ThemeMode.System to stringResource(R.string.theme_system), ThemeMode.Light to stringResource(R.string.theme_light), ThemeMode.Dark to stringResource(R.string.theme_dark)), app.theme, onSelect = app::changeTheme) }
        gap(18)
        item {
            Card {
                ListRow(URI(account.api.server).host.orEmpty(), sub = meta.data?.let { stringResource(R.string.server_version, it.version) }.orEmpty(), lead = { Glyph(KitIcon.Globe) }, trail = { Glyph(KitIcon.Right, size = 18.dp) }) { context.browse(account.api.server) }
                ListRow(stringResource(R.string.security), sub = stringResource(R.string.security_text), lead = { Glyph(KitIcon.Lock) }, trail = { Glyph(KitIcon.Right, size = 18.dp) }) { context.browse(account.api.server + "/settings?section=security") }
                ListRow(stringResource(R.string.sign_out), lead = { Glyph(KitIcon.Logout, C.err) }) { asking = true }
            }
        }
        gap(10)
        item {
            val updates = app.updates
            val new = updates.found
            var checking by remember { mutableStateOf(false) }
            Card {
                ListRow(
                    stringResource(R.string.app_version, BuildConfig.VERSION_NAME),
                    sub = if (new != null) stringResource(R.string.update_title, new.version) else if (updates.enabled) stringResource(R.string.update_check) else "",
                    lead = { Glyph(KitIcon.Download, if (new != null) C.accent else C.ink3) },
                    trail = { if (checking) Spinner(18.dp) },
                    onClick = if (!updates.enabled || checking) null else ({
                        if (new != null) updates.ask() else {
                            checking = true
                            app.change({ checking = false }) {
                                if (!updates.checkNow()) app.say(R.string.update_none)
                                checking = false
                            }
                        }
                    }),
                )
            }
        }
    }
    if (asking) {
        Sheet(stringResource(R.string.sign_out_title), { asking = false }) {
            Text(stringResource(R.string.sign_out_text), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
            Btn(stringResource(R.string.sign_out_tokens), Modifier.fillMaxWidth(), KitIcon.Globe) { context.browse(account.api.server + "/settings?section=tokens") }
            Btn(stringResource(R.string.sign_out), Modifier.fillMaxWidth(), primary = true) { app.signOut() }
            Btn(stringResource(R.string.cancel), Modifier.fillMaxWidth()) { asking = false }
        }
    }
}

@Composable
fun SearchScreen(within: RepoRef?) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    var text by rememberSaveable { mutableStateOf("") }
    var query by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { if (text.isEmpty()) focus.requestFocus() }
    LaunchedEffect(text) {
        delay(350)
        query = text.trim()
    }
    Column {
        Field(text, { text = it }, stringResource(if (within == null) R.string.search_projects_hint else R.string.search_code_hint), Modifier.padding(horizontal = 14.dp, vertical = 6.dp).focusRequester(focus), onDone = { query = text.trim() })
        when {
            query.length < 2 -> EmptyState(KitIcon.Search, stringResource(if (within == null) R.string.search_projects else R.string.search_code), stringResource(R.string.search_start))
            within == null -> {
                val found = remember(query) { account.queries.query("search:$query") { account.api.searchRepos(query) } }
                Page(found) {
                    gap(4)
                    loaded(found) { list ->
                        if (list.isEmpty()) item { NothingFound(query) }
                        cardItems(list, { it.id }) { ProjectRow(it, false) { nav.open(it.ref) } }
                    }
                }
            }
            else -> {
                val ref = account.refs[within].orEmpty()
                val found = remember(query) { account.queries.query("repo:$within:search:$ref:$query") { account.api.searchCode(within, ref, query) } }
                Page(found) {
                    gap(4)
                    loaded(found) { result ->
                        if (result.matches.isEmpty()) item { NothingFound(query) }
                        cardItems(result.matches) { m ->
                            Column(Modifier.fillMaxWidth().clickable { nav.push(Route.File(within, ref, m.path, m.line)) }.padding(horizontal = 12.dp, vertical = 9.dp), Arrangement.spacedBy(3.dp)) {
                                Text("${m.path}:${m.line}", color = C.accent, style = Type.small, maxLines = 1, overflow = TextOverflow.StartEllipsis)
                                Text(m.text.trim().take(300), color = C.ink, style = Type.mono, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            }
                        }
                        if (result.truncated) item { Text(stringResource(R.string.search_truncated), Modifier.padding(12.dp), C.ink2, style = Type.small) }
                    }
                }
            }
        }
    }
}

@Composable
private fun NothingFound(query: String) = EmptyState(KitIcon.Search, stringResource(R.string.search_none), stringResource(R.string.search_none_text, query))
