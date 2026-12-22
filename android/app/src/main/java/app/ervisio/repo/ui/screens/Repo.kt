package app.ervisio.repo.ui.screens

import kotlinx.coroutines.launch
import android.app.DownloadManager
import android.content.Context
import android.os.Build
import android.os.Environment
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.core.net.toUri
import java.io.IOException
import kotlinx.coroutines.delay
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

private const val POLL_MS = 4_000L

private val Run.branch get() = ref.removePrefix("refs/heads/").removePrefix("refs/tags/")

@Composable
fun ActionsScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    var workflow by rememberSaveable { mutableStateOf("") }
    var filtering by rememberSaveable { mutableStateOf(false) }
    var starting by rememberSaveable { mutableStateOf(false) }
    val workflows = account.queries.query("repo:$repo:workflows") { account.api.workflows(repo) }
    val list = account.queries.pager<Run>("repo:$repo:runs:$workflow", { it.id }) { offset, limit -> account.api.runs(repo, workflow, offset / limit + 1, limit) }
    val active = list.items.any { it.active }
    LaunchedEffect(list, active) { while (active) { delay(POLL_MS * 2); list.first.refresh() } }
    val all = stringResource(R.string.workflows_all)
    fun name(path: String) = workflows.data?.firstOrNull { it.path == path }?.name?.ifBlank { null } ?: path.substringAfterLast('/')
    Page(list.first, workflows) {
        item {
            Buttons {
                Btn(if (workflow.isEmpty()) all else name(workflow), Modifier.weight(1f), drop = true) { filtering = true }
                if (account.repo(repo).data?.canWrite == true && !workflows.data.isNullOrEmpty()) Btn(stringResource(R.string.run_start), icon = KitIcon.Play) { starting = true }
            }
        }
        gap()
        paged(list, { it.id }, empty = { EmptyState(KitIcon.Play, stringResource(R.string.runs_none), stringResource(R.string.runs_none_text)) }) { r ->
            val by = r.triggerActor.ifBlank { r.actor }
            ListRow(
                "${r.name} #${r.runNumber}",
                sub = stringResource(R.string.run_by, stringResource(r.state.label), by),
                lead = { StateGlyph(r.state) },
                trail = { Trail(ago(r.createdAt), took(r.startedAt, r.completedAt)) },
            ) { nav.push(Route.Run(repo, r.id)) }
        }
    }
    if (filtering) Sheet(stringResource(R.string.workflows), { filtering = false }) {
        LazyColumn(Modifier.heightIn(max = 460.dp)) {
            cardItems(listOf(Workflow("", all)) + workflows.data.orEmpty(), { it.path }) { w ->
                ListRow(w.name.ifBlank { name(w.path) }, trail = { if (w.path == workflow) Glyph(KitIcon.Check, C.accent) }) { workflow = w.path; filtering = false }
            }
        }
    }
    if (starting) StartSheet(repo, workflows.data.orEmpty(), workflow) { starting = false }
}

@Composable
private fun StartSheet(repo: RepoRef, workflows: List<Workflow>, chosen: String, onClose: () -> Unit) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    var workflow by rememberSaveable { mutableStateOf(chosen.ifEmpty { workflows.singleOrNull()?.path.orEmpty() }) }
    var ref by rememberSaveable { mutableStateOf(account.refs[repo] ?: account.repo(repo).data?.defaultBranch.orEmpty()) }
    var branches by rememberSaveable { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    Sheet(stringResource(if (branches) R.string.pick_ref else R.string.run_start_title), { if (!busy) onClose() }) {
        if (branches) {
            BranchList(repo, ref) { ref = it; branches = false }
            return@Sheet
        }
        LazyColumn(Modifier.heightIn(max = 320.dp)) {
            cardItems(workflows, { it.path }) { w ->
                ListRow(w.name.ifBlank { w.path }, sub = w.path.substringAfterLast('/'), lead = { Glyph(KitIcon.Play) }, trail = { if (w.path == workflow) Glyph(KitIcon.Check, C.accent) }) { workflow = w.path }
            }
        }
        Btn(ref, Modifier.fillMaxWidth(), KitIcon.Branch, drop = true, mono = true, field = true) { branches = true }
        Text(stringResource(R.string.run_start_note), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.small)
        Btn(stringResource(R.string.run_start), Modifier.fillMaxWidth(), KitIcon.Play, primary = true, enabled = workflow.isNotEmpty() && ref.isNotEmpty(), busy = busy) {
            busy = true
            app.change({ busy = false; onClose() }) {
                val run = account.api.dispatch(repo, workflow, ref)
                account.queries.invalidate("repo:$repo:runs")
                onClose()
                nav.push(Route.Run(repo, run.id))
            }
        }
    }
}

@Composable
fun RunScreen(route: Route.Run) {
    val (repo, id) = route
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    val run = account.queries.query("repo:$repo:run:$id") { account.api.run(repo, id) }
    val jobs = account.queries.query("repo:$repo:jobs:$id") { account.api.jobs(repo, id) }
    var busy by remember { mutableStateOf(false) }
    val active = run.data?.active == true
    LaunchedEffect(active) {
        while (active) {
            delay(POLL_MS)
            run.refresh()
            jobs.refresh()
        }
    }
    fun change(block: suspend () -> Unit) {
        busy = true
        app.change {
            try {
                block()
                account.queries.invalidate("repo:$repo:runs")
                account.queries.invalidate("repo:$repo:last")
            } finally {
                busy = false
            }
        }
    }
    Page(run, jobs) {
        loaded(run) { r ->
            item {
                Column(Modifier.padding(start = 4.dp, end = 4.dp, bottom = 14.dp), Arrangement.spacedBy(8.dp)) {
                    Heading("${r.name} #${r.runNumber}")
                    if (r.title.isNotBlank() && r.title != r.name) Text(r.title, color = C.ink, style = Type.body, maxLines = 3, overflow = TextOverflow.Ellipsis)
                    Text("${r.triggerActor.ifBlank { r.actor }}, ${ago(r.createdAt)}", color = C.ink2, style = Type.small)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Chip(stringResource(r.state.label), r.state.tone, r.state.icon)
                        Chip(r.branch, icon = KitIcon.Branch, mono = true)
                        Chip(r.sha.take(7), icon = KitIcon.Commit, mono = true)
                    }
                }
            }
            if (account.repo(repo).data?.canWrite == true) item {
                if (r.active) Btn(stringResource(R.string.run_cancel), Modifier.fillMaxWidth(), KitIcon.Stop, danger = true, busy = busy) { change { account.api.cancel(repo, id); run.refresh() } }
                else Btn(stringResource(R.string.run_again), Modifier.fillMaxWidth(), KitIcon.Play, primary = true, busy = busy) {
                    change { val next = account.api.rerun(repo, id); if (next.id == id) { run.put(next); jobs.refresh() } else nav.replace(Route.Run(repo, next.id)) }
                }
            }
            item { SectionLabel(stringResource(R.string.jobs), took(r.startedAt, r.completedAt), Modifier.padding(top = 10.dp)) }
        }
        if (run.loaded) loaded(jobs) { list ->
            cardItems(list, { it.id }) { j ->
                val state = runState(j.status, j.conclusion)
                ListRow(j.name, sub = stringResource(state.label), lead = { StateGlyph(state) }, trail = {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) { Trail(took(j.startedAt, j.completedAt)); Glyph(KitIcon.Right, size = 18.dp) }
                }) { nav.push(Route.Log(repo, id, j.id, j.name)) }
            }
        }
    }
}

private val ANSI = Regex("\u001B\\[[0-9;?]*[ -/]*[@-~]")
private val COMMAND = Regex("""^##\[(\w+)]|^::(\w+)[^:]*::""")

/** The log of a job, following it while it runs. */
@Composable
fun LogScreen(route: Route.Log) {
    val account = LocalAccount.current
    val context = LocalContext.current
    val app = LocalApp.current
    val lines = remember { mutableStateListOf<LogLine>() }
    var complete by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    val state = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val jobs = account.queries.query("repo:${route.repo}:jobs:${route.run}") { account.api.jobs(route.repo, route.run) }.keepFresh()
    // The end of the log is the end of the job: ask how it went.
    LaunchedEffect(complete) { if (complete) jobs.refresh() }
    val job = jobs.data?.firstOrNull { it.id == route.job }
    val broken = job != null && !job.active && runState(job.status, job.conclusion).tone == Tone.Err
    // A failed job opens where it broke.
    var placed by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(complete, broken) {
        if (!complete || !broken || placed || lines.isEmpty()) return@LaunchedEffect
        placed = true
        val at = lines.indexOfFirst { line -> COMMAND.find(ANSI.replace(line.content, ""))?.groupValues?.drop(1)?.any { it == "error" } == true }
        state.scrollToItem(if (at >= 0) (at - 2).coerceAtLeast(0) else lines.lastIndex)
    }
    LaunchedEffect(attempt) {
        error = null
        var next = lines.lastOrNull()?.let { it.index + 1 } ?: 0L
        while (!complete) {
            try {
                // Follows the end only when the user is already there.
                val atEnd = !state.canScrollForward
                val page = account.api.log(route.repo, route.job, next)
                lines += page.lines
                complete = page.complete
                if (atEnd && lines.isNotEmpty() && !page.complete) state.scrollToItem(lines.lastIndex)
                if (page.next > next) next = page.next else if (!complete) delay(POLL_MS / 2)
            } catch (e: IOException) {
                error = e
                break
            }
        }
    }
    Column(Modifier.padding(horizontal = 14.dp)) {
        Row(Modifier.padding(start = 4.dp, bottom = 10.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            val look = job?.let { runState(it.status, it.conclusion) }
            if (look != null) StateGlyph(look)
            Column(Modifier.weight(1f)) {
                Text(route.name, color = C.ink, style = Type.title, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (look != null) Text(listOf(stringResource(look.label), took(job.startedAt, job.completedAt)).filter { it.isNotEmpty() }.joinToString(", "), color = C.ink2, style = Type.small)
            }
            Btn(stringResource(R.string.copy), icon = KitIcon.Copy, enabled = lines.isNotEmpty()) { context.copy(lines.joinToString("\n") { ANSI.replace(it.content, "") }.takeLast(400_000)); app.say(R.string.copied) }
        }
        val failed = error
        when {
            failed != null && lines.isEmpty() -> ErrorState(failed) { attempt++ }
            lines.isEmpty() && complete -> EmptyState(KitIcon.Terminal, stringResource(R.string.log_none), stringResource(R.string.log_none_text))
            lines.isEmpty() -> SkeletonRows()
            else -> Box(Modifier.weight(1f).padding(bottom = 10.dp).fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(C.surface).padding(5.dp).clip(RoundedCornerShape(12.dp)).background(C.bg)) {
                SelectionContainer {
                    LazyColumn(Modifier.fillMaxSize(), state, contentPadding = PaddingValues(vertical = 8.dp)) {
                        itemsIndexed(lines) { i, line ->
                            val text = remember(line) { ANSI.replace(line.content, "") }
                            val command = COMMAND.find(text)
                            val color = when (command?.groupValues?.drop(1)?.firstOrNull { it.isNotEmpty() }) {
                                "error" -> C.err
                                "warning" -> C.warn
                                "group", "command" -> C.accent
                                else -> C.ink
                            }
                            Row(Modifier.padding(end = 10.dp)) {
                                Text("${i + 1}", Modifier.width(44.dp).padding(end = 10.dp), C.ink3, style = Type.mono, textAlign = androidx.compose.ui.text.style.TextAlign.End, softWrap = false)
                                Text(if (command != null) text.removeRange(command.range) else text, color = color, style = Type.mono)
                            }
                        }
                        if (failed != null) item { Btn(stringResource(R.string.retry), Modifier.padding(12.dp)) { attempt++ } }
                    }
                }
                if (state.canScrollForward) Box(Modifier.align(Alignment.BottomEnd).padding(10.dp)) {
                    SquareBtn(KitIcon.Down, stringResource(R.string.log_end)) { scope.launch { state.scrollToItem(lines.lastIndex) } }
                }
            }
        }
    }
}

@Composable
private fun releases(repo: RepoRef): Pager<Release> {
    val account = LocalAccount.current
    return account.queries.pager("repo:$repo:releases", { it.id }) { offset, limit -> account.api.releases(repo, offset, limit) }
}

@Composable
fun ReleasesScreen(repo: RepoRef) {
    val nav = LocalNav.current
    val list = releases(repo)
    Page(list.first) {
        item { Heading(stringResource(R.string.section_releases), Modifier.padding(horizontal = 4.dp, vertical = 8.dp)) }
        val latest = list.items.firstOrNull { it.latest } ?: list.items.firstOrNull { !it.draft }
        if (latest != null) {
            item {
                Card {
                    Column(Modifier.fillMaxWidth().clickable { nav.push(Route.Release(repo, latest.id)) }.padding(16.dp), Arrangement.spacedBy(8.dp)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                            Chip(stringResource(R.string.release_latest), Tone.Ok)
                            Text(latest.tag, color = C.ink2, style = Type.mono)
                        }
                        Text(latest.name.ifBlank { latest.tag }, color = C.ink, style = Type.heading.copy(fontSize = Type.heading.fontSize * .85f))
                        Text("${latest.author}, ${ago(latest.date)}", color = C.ink2, style = Type.body)
                        if (latest.assets.isNotEmpty()) Btn(pluralStringResource(R.plurals.download_files, latest.assets.size, latest.assets.size), Modifier.fillMaxWidth(), KitIcon.Download, primary = true) { nav.push(Route.Release(repo, latest.id)) }
                    }
                }
            }
            if (list.items.size > 1) item { SectionLabel(stringResource(R.string.releases_all), modifier = Modifier.padding(top = 10.dp)) }
        }
        if (list.items.size != 1 || latest == null) paged(list, { it.id }, empty = { EmptyState(KitIcon.Pkg, stringResource(R.string.releases_none), stringResource(R.string.releases_none_text)) }) { r ->
            ListRow(r.name.ifBlank { r.tag }, sub = r.tag, lead = { Glyph(KitIcon.Tag) }, trail = {
                if (r.draft) Chip(stringResource(R.string.state_draft)) else if (r.prerelease) Chip(stringResource(R.string.release_pre), Tone.Warn) else Trail(ago(r.date))
            }) { nav.push(Route.Release(repo, r.id)) }
        }
    }
}

@Composable
fun ReleaseScreen(route: Route.Release) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val context = LocalContext.current
    val list = releases(route.repo)
    Page(list.first) {
        loaded(list.first) {
            val r = list.items.firstOrNull { it.id == route.id }
            if (r == null) {
                item { EmptyState(KitIcon.Pkg, stringResource(R.string.error_title), stringResource(R.string.error_not_found)) }
                return@loaded
            }
            item {
                Column(Modifier.padding(start = 4.dp, end = 4.dp, bottom = 14.dp), Arrangement.spacedBy(8.dp)) {
                    Heading(r.name.ifBlank { r.tag })
                    Text("${r.tag}, ${r.author}, ${ago(r.date)}", color = C.ink2, style = Type.small)
                }
            }
            if (r.assets.isNotEmpty()) {
                item { SectionLabel(stringResource(R.string.files), "${r.assets.size}") }
                cardItems(r.assets, { it.id }) { a ->
                    ListRow(a.name, sub = size(a.size), titleLines = 2, lead = { Glyph(KitIcon.File) }, trail = { Glyph(KitIcon.Download, C.accent) }) {
                        app.say(R.string.download_started, a.name)
                        app.change { download(context, account.api, route.repo, r.id, a) }
                    }
                }
                gap(18)
            }
            if (r.body.isNotBlank()) item { Markdown(r.body, Modifier.padding(horizontal = 4.dp)) }
        }
    }
}

/** Hands the file to Android's download manager: it goes on with the app closed and ends in a notification. */
private suspend fun download(context: Context, api: Api, repo: RepoRef, release: String, asset: Asset) {
    val (url, own) = api.assetUrl(repo, release, asset.id)
    val name = asset.name.replace(Regex("""[\\/:*?"<>|]"""), "_")
    val request = DownloadManager.Request(url.toUri())
        .setTitle(asset.name)
        .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
        .setMimeType(if (name.endsWith(".apk")) "application/vnd.android.package-archive" else asset.contentType.ifBlank { "application/octet-stream" })
    if (own) request.addRequestHeader("Authorization", api.authorization())
    // Before Android 10 the shared folder needs a permission; the app's own folder does not.
    if (Build.VERSION.SDK_INT >= 29) request.setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name)
    else request.setDestinationInExternalFilesDir(context, Environment.DIRECTORY_DOWNLOADS, name)
    context.getSystemService(DownloadManager::class.java).enqueue(request)
}

@Composable
fun RepoSettingsScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val context = LocalContext.current
    val info = account.repo(repo)
    Page(info) {
        item { Heading(stringResource(R.string.section_settings), Modifier.padding(horizontal = 4.dp, vertical = 8.dp)) }
        loaded(info) { r ->
            item {
                Card {
                    ListRow(stringResource(R.string.visibility), trail = { Trail(stringResource(when (r.visibility) { "public" -> R.string.visibility_public; "internal" -> R.string.visibility_internal; else -> R.string.visibility_private })) }, lead = { Glyph(if (r.visibility == "public") KitIcon.Globe else KitIcon.Lock) })
                    ListRow(stringResource(R.string.default_branch), trail = { Text(r.defaultBranch, color = C.ink2, style = Type.mono, maxLines = 1) }, lead = { Glyph(KitIcon.Branch) })
                    ListRow(stringResource(R.string.size), trail = { Trail(size(r.totalSizeBytes)) }, lead = { Glyph(KitIcon.Db) })
                }
            }
            gap(8)
            item {
                var text by rememberSaveable(r.id) { mutableStateOf(r.description) }
                var busy by remember { mutableStateOf(false) }
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    SectionLabel(stringResource(R.string.description))
                    if (!r.canAdmin) {
                        Text(r.description.ifBlank { stringResource(R.string.no_description) }, Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
                    } else {
                        Field(text, { text = it.take(1000) }, stringResource(R.string.description), minLines = 3)
                        Btn(stringResource(R.string.save), Modifier.fillMaxWidth(), primary = true, enabled = text.trim() != r.description, busy = busy) {
                            busy = true
                            app.change {
                                try {
                                    info.put(account.api.describe(repo, text.trim()))
                                    app.say(R.string.saved)
                                } finally {
                                    busy = false
                                }
                            }
                        }
                    }
                }
            }
            gap(18)
            item {
                Card {
                    if (r.canAdmin) ListRow(stringResource(R.string.settings_site), sub = stringResource(R.string.settings_site_text), titleLines = 2, lead = { Glyph(KitIcon.Gear) }, trail = { Glyph(KitIcon.Right, size = 18.dp) }) { context.browse("${account.api.server}/$repo/settings") }
                    ListRow(stringResource(R.string.open_site), lead = { Glyph(KitIcon.Globe) }, trail = { Glyph(KitIcon.Right, size = 18.dp) }) { context.browse("${account.api.server}/$repo") }
                }
            }
        }
    }
}
