package app.ervisio.repo.ui.screens

import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.KeyboardCapitalization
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

internal val SENTENCES = KeyboardOptions(KeyboardCapitalization.Sentences)

@Composable
private fun ListHead(title: Int, action: Int, onAction: () -> Unit) = Row(Modifier.padding(horizontal = 4.dp, vertical = 8.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
    Heading(stringResource(title), Modifier.weight(1f))
    Btn(stringResource(action), icon = KitIcon.Plus, onClick = onAction)
}

@Composable
fun IssuesScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    var state by rememberSaveable { mutableStateOf("open") }
    val list = account.queries.pager<Issue>("repo:$repo:issues:$state", { it.number }) { offset, limit -> account.api.issues(repo, state, offset, limit) }
    Page(list.first) {
        item { ListHead(R.string.section_issues, R.string.issue_new_short) { nav.push(Route.NewIssue(repo)) } }
        item { Segments(listOf("open" to stringResource(R.string.state_open_many), "closed" to stringResource(R.string.state_closed_many)), state) { state = it } }
        gap()
        paged(list, { it.number }, empty = {
            if (state == "open") EmptyState(KitIcon.Issue, stringResource(R.string.issues_none), stringResource(R.string.issues_none_text), action = stringResource(R.string.issue_new)) { nav.push(Route.NewIssue(repo)) }
            else EmptyState(KitIcon.Issue, stringResource(R.string.issues_none_closed), stringResource(R.string.issues_none_closed_text))
        }) { i ->
            ListRow(
                i.title, sub = stringResource(R.string.number_by, i.number, i.by), titleLines = 2,
                lead = { if (i.state == "open") Glyph(KitIcon.Issue, C.ok) else Glyph(KitIcon.Check, C.hSvc) },
                trail = { Trail(ago(i.createdAt), if (i.commentCount > 0) pluralStringResource(R.plurals.comments, i.commentCount, i.commentCount) else "") },
            ) { nav.push(Route.Issue(repo, i.number)) }
        }
    }
}

@Composable
fun NewIssueScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    var title by rememberSaveable { mutableStateOf("") }
    var body by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 14.dp, vertical = 8.dp), Arrangement.spacedBy(12.dp)) {
        Heading(stringResource(R.string.issue_new), Modifier.padding(horizontal = 4.dp))
        Field(title, { title = it.take(255) }, stringResource(R.string.title), options = SENTENCES)
        Field(body, { body = it }, stringResource(R.string.describe_markdown), minLines = 8, options = SENTENCES)
        Btn(stringResource(R.string.issue_create), Modifier.fillMaxWidth(), primary = true, enabled = title.isNotBlank(), busy = busy) {
            busy = true
            app.change({ busy = false }) {
                val made = account.api.createIssue(repo, title.trim(), body.trim())
                account.queries.invalidate("repo:$repo:issues")
                account.repo(repo).refresh()
                nav.replace(Route.Issue(repo, made.number))
            }
        }
    }
}

@Composable
private fun Labels(labels: List<Label>) {
    if (labels.isEmpty()) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        labels.forEach { l ->
            val dot = runCatching { Color(0xFF000000 or l.color.removePrefix("#").toLong(16)) }.getOrDefault(C.ink3)
            Row(Modifier.clip(RoundedCornerShape(50)).background(C.raise).padding(horizontal = 10.dp, vertical = 4.dp), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
                Box(Modifier.size(9.dp).clip(RoundedCornerShape(50)).background(dot))
                Text(l.name, color = C.ink, style = Type.small)
            }
        }
    }
}

/** One message of the conversation. A link such as #12 is left to the site. */
@Composable
private fun Message(by: String, picture: String, at: String, body: String) = Card(Modifier.padding(bottom = 10.dp)) {
    Row(Modifier.fillMaxWidth().background(C.surface).padding(horizontal = 8.dp, vertical = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
        Avatar(by, picture, 24.dp, round = true)
        Text(by, Modifier.weight(1f), C.ink, style = Type.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(ago(at), color = C.ink2, style = Type.small)
    }
    Box(Modifier.clip(RoundedCornerShape(12.dp)).background(C.bg).fillMaxWidth().padding(14.dp)) {
        if (body.isBlank()) Text(stringResource(R.string.no_description), color = C.ink2, style = Type.body) else Markdown(body)
    }
}

@Composable
private fun CommentBox(repo: RepoRef, number: Int, comments: Pager<Comment>, extra: @Composable RowScope.() -> Unit = {}) {
    val account = LocalAccount.current
    val app = LocalApp.current
    var text by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.padding(top = 4.dp), Arrangement.spacedBy(8.dp)) {
        Field(text, { text = it }, stringResource(R.string.comment_hint), minLines = 3, options = SENTENCES)
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp, Alignment.End), Alignment.CenterVertically) {
            extra()
            Btn(stringResource(R.string.comment), icon = KitIcon.Send, primary = true, enabled = text.isNotBlank(), busy = busy) {
                busy = true
                app.change {
                    try {
                        account.api.comment(repo, number, text.trim())
                        text = ""
                        comments.first.refresh()
                    } finally {
                        busy = false
                    }
                }
            }
        }
    }
}

@Composable
private fun comments(repo: RepoRef, number: Int): Pager<Comment> {
    val account = LocalAccount.current
    return account.queries.pager("repo:$repo:comments:$number", { it.id }) { offset, limit -> account.api.comments(repo, number, offset, limit) }
}

private fun androidx.compose.foundation.lazy.LazyListScope.conversation(issue: Issue, comments: Pager<Comment>) {
    item(key = "body") { Message(issue.by, issue.authorUser?.avatarUrl.orEmpty(), issue.createdAt, issue.body) }
    items(comments.items.size, key = { comments.items[it].id }) { i -> comments.items[i].let { Message(it.by, it.authorUser?.avatarUrl.orEmpty(), it.createdAt, it.body) } }
    if (!comments.ended) item { LaunchedEffect(comments.items.size) { comments.loadMore() }; Box(Modifier.fillMaxWidth().padding(12.dp), Alignment.Center) { Spinner() } }
}

@Composable
fun IssueScreen(route: Route.Issue) {
    val (repo, number) = route
    val account = LocalAccount.current
    val app = LocalApp.current
    val issue = account.queries.query("repo:$repo:issue:$number") { account.api.issue(repo, number) }
    val comments = comments(repo, number)
    val info = account.repo(repo).data
    val me = account.me().keepFresh().data?.username
    var busy by remember { mutableStateOf(false) }
    Page(issue, comments.first) {
        loaded(issue) { i ->
            val open = i.state == "open"
            item {
                Column(Modifier.padding(start = 4.dp, end = 4.dp, bottom = 14.dp), Arrangement.spacedBy(10.dp)) {
                    Text(i.title, color = C.ink, style = Type.title.copy(fontSize = Type.heading.fontSize * .85f, lineHeight = Type.heading.lineHeight * .92f))
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        StatePill(stringResource(if (open) R.string.state_open else R.string.state_closed), if (open) KitIcon.Issue else KitIcon.Check, if (open) C.stOpen else C.stMerged)
                        Text(stringResource(R.string.number_by, i.number, i.by), color = C.ink2, style = Type.small)
                    }
                    Labels(i.labels)
                }
            }
            conversation(i, comments)
            if (!i.locked || info?.canWrite == true) item {
                CommentBox(repo, number, comments) {
                    if (info?.canWrite == true || i.author == me) {
                        Btn(stringResource(if (open) R.string.issue_close else R.string.issue_reopen), busy = busy) {
                            busy = true
                            app.change {
                                try {
                                    issue.put(account.api.setIssueState(repo, number, if (open) "closed" else "open"))
                                    account.queries.invalidate("repo:$repo:issues")
                                    account.repo(repo).refresh()
                                } finally {
                                    busy = false
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

private class PullLook(val label: Int, val tone: Tone)

private val PullRequest.look get() = when {
    state == "merged" -> PullLook(R.string.state_merged, Tone.Merged)
    state == "closed" -> PullLook(R.string.state_closed, Tone.Err)
    draft -> PullLook(R.string.state_draft, Tone.Plain)
    else -> PullLook(R.string.state_open, Tone.Ok)
}

@Composable
fun PullsScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    var state by rememberSaveable { mutableStateOf("open") }
    val list = account.queries.pager<PullRequest>("repo:$repo:pulls:$state", { it.issue.number }) { offset, limit -> account.api.pulls(repo, state, offset, limit) }
    val canWrite = account.repo(repo).data?.canWrite == true
    Page(list.first) {
        item {
            Buttons {
                Segments(listOf("open" to stringResource(R.string.state_open_many), "merged" to stringResource(R.string.state_merged_many), "closed" to stringResource(R.string.state_closed_many)), state, Modifier.weight(1f)) { state = it }
                if (canWrite) SquareBtn(KitIcon.Plus, stringResource(R.string.pull_new)) { nav.push(Route.NewPull(repo)) }
            }
        }
        gap()
        paged(list, { it.issue.number }, empty = {
            if (state == "open") EmptyState(KitIcon.Pr, stringResource(R.string.pulls_none), stringResource(R.string.pulls_none_text), action = if (canWrite) stringResource(R.string.pull_new) else null) { nav.push(Route.NewPull(repo)) }
            else EmptyState(KitIcon.Pr, stringResource(R.string.pulls_none_here), stringResource(R.string.pulls_none_here_text))
        }) { p ->
            ListRow(p.issue.title, sub = "#${p.issue.number}  ${p.head.ref}", titleLines = 2, lead = { Glyph(KitIcon.Pr, p.look.tone.color()) }, trail = { if (p.draft && p.state == "open") Chip(stringResource(R.string.state_draft)) else Trail(ago(p.issue.createdAt)) }) { nav.push(Route.Pull(repo, p.issue.number)) }
        }
    }
}

@Composable
fun NewPullScreen(route: Route.NewPull) {
    val repo = route.repo
    val account = LocalAccount.current
    val app = LocalApp.current
    val nav = LocalNav.current
    val byDefault = account.repo(repo).keepFresh().data?.defaultBranch.orEmpty()
    var title by rememberSaveable { mutableStateOf(route.title) }
    var body by rememberSaveable { mutableStateOf("") }
    var head by rememberSaveable { mutableStateOf(account.refs[repo].orEmpty()) }
    var base by rememberSaveable { mutableStateOf(route.base) }
    var picking by rememberSaveable { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    val into = base.ifEmpty { byDefault }
    Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 14.dp, vertical = 8.dp), Arrangement.spacedBy(12.dp)) {
        Heading(stringResource(R.string.pull_new), Modifier.padding(horizontal = 4.dp))
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            FieldLabel(stringResource(R.string.pull_from))
            Btn(head.ifEmpty { stringResource(R.string.pull_pick) }, Modifier.fillMaxWidth(), KitIcon.Branch, drop = true, mono = head.isNotEmpty(), field = true) { picking = 1 }
        }
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            FieldLabel(stringResource(R.string.pull_into))
            Btn(into, Modifier.fillMaxWidth(), KitIcon.Branch, drop = true, mono = true, field = true) { picking = 2 }
        }
        Field(title, { title = it.take(255) }, stringResource(R.string.title), options = SENTENCES)
        Field(body, { body = it }, stringResource(R.string.describe_markdown), minLines = 6, options = SENTENCES)
        Btn(stringResource(R.string.pull_create), Modifier.fillMaxWidth(), primary = true, enabled = title.isNotBlank() && head.isNotEmpty() && head != into, busy = busy) {
            busy = true
            app.change({ busy = false }) {
                val made = account.api.createPull(repo, title.trim(), body.trim(), head, into)
                account.queries.invalidate("repo:$repo:pulls")
                account.repo(repo).refresh()
                nav.replace(Route.Pull(repo, made.issue.number))
            }
        }
    }
    if (picking > 0) Sheet(stringResource(R.string.pick_ref), { picking = 0 }) {
        BranchList(repo, if (picking == 1) head else into) { if (picking == 1) head = it else base = it; picking = 0 }
    }
}

@Composable
fun PullScreen(route: Route.Pull) {
    val (repo, number) = route
    val account = LocalAccount.current
    val pull = account.queries.query("repo:$repo:pull:$number") { account.api.pull(repo, number) }
    val comments = comments(repo, number)
    val diff = account.queries.query("repo:$repo:pulldiff:$number") { account.api.pullDiff(repo, number) }
    val merge = account.queries.query("repo:$repo:mergeability:$number") { account.api.mergeability(repo, number) }
    val canWrite = account.repo(repo).data?.canWrite == true
    var files by rememberSaveable { mutableStateOf(false) }
    var flipped by rememberSaveable { mutableStateOf(emptySet<String>()) }
    var merging by rememberSaveable { mutableStateOf(false) }
    Page(pull, comments.first, diff, merge) {
        loaded(pull) { p ->
            item {
                Column(Modifier.padding(start = 4.dp, end = 4.dp, bottom = 14.dp), Arrangement.spacedBy(10.dp)) {
                    Text(p.issue.title, color = C.ink, style = Type.title.copy(fontSize = Type.heading.fontSize * .85f, lineHeight = Type.heading.lineHeight * .92f))
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        when (p.look.tone) {
                            Tone.Ok -> StatePill(stringResource(p.look.label), KitIcon.Pr, C.stOpen)
                            Tone.Merged -> StatePill(stringResource(p.look.label), KitIcon.Pr, C.stMerged)
                            Tone.Err -> StatePill(stringResource(p.look.label), KitIcon.Pr, C.stClosed)
                            else -> Chip(stringResource(p.look.label), p.look.tone, KitIcon.Pr)
                        }
                        Text(stringResource(R.string.number_by, p.issue.number, p.issue.by), color = C.ink2, style = Type.small)
                    }
                    Text("${p.head.ref} → ${p.base.ref}", color = C.ink2, style = Type.mono)
                    Labels(p.issue.labels)
                }
            }
            if (p.state == "open") item {
                val m = merge.data
                val ready = m?.canMerge == true && !p.draft
                Column(Modifier.padding(bottom = 14.dp), Arrangement.spacedBy(8.dp)) {
                    if (m != null && !ready) Row(Modifier.padding(horizontal = 4.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
                        Glyph(KitIcon.Alert, C.warn, 18.dp)
                        Text(stringResource(if (p.draft) R.string.merge_draft else if (m.mergeable == "conflict") R.string.merge_conflict else R.string.merge_blocked), color = C.ink2, style = Type.body)
                    }
                    if (canWrite) Btn(stringResource(R.string.merge), Modifier.fillMaxWidth(), KitIcon.Pr, primary = true, enabled = ready, fill = C.stOpen) { merging = true }
                }
            }
            item { Segments(listOf(false to stringResource(R.string.conversation), true to stringResource(R.string.files)), files) { files = it } }
            gap()
            if (!files) {
                conversation(p.issue, comments)
                if (!p.issue.locked || canWrite) item { CommentBox(repo, number, comments) }
            } else {
                loaded(diff) { d ->
                    item { DiffSummary(d) }
                    diff(d, flipped) { flipped = if (it in flipped) flipped - it else flipped + it }
                }
            }
        }
    }
    val sha = merge.data?.headSha
    if (merging && sha != null) MergeSheet(repo, number, sha) { merging = false }
}

@Composable
private fun MergeSheet(repo: RepoRef, number: Int, sha: String, onClose: () -> Unit) {
    val account = LocalAccount.current
    val app = LocalApp.current
    var method by rememberSaveable { mutableStateOf("merge") }
    var busy by remember { mutableStateOf(false) }
    Sheet(stringResource(R.string.merge_title, number), { if (!busy) onClose() }) {
        Segments(listOf("merge" to stringResource(R.string.merge_commit), "squash" to stringResource(R.string.merge_squash), "rebase" to stringResource(R.string.merge_rebase)), method) { method = it }
        Text(stringResource(when (method) { "squash" -> R.string.merge_squash_text; "rebase" -> R.string.merge_rebase_text; else -> R.string.merge_commit_text }), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
        Btn(stringResource(R.string.merge_confirm), Modifier.fillMaxWidth(), KitIcon.Pr, primary = true, busy = busy, fill = C.stOpen) {
            busy = true
            app.change({ busy = false; onClose() }) {
                account.api.merge(repo, number, method, sha)
                onClose()
                app.say(R.string.merged)
                account.queries.invalidate("repo:$repo:")
            }
        }
    }
}
