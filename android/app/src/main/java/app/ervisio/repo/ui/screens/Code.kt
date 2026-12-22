package app.ervisio.repo.ui.screens

import androidx.compose.foundation.Image
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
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

/** The branch, tag or commit shown in a project; empty while its default branch is not known. */
@Composable
private fun currentRef(repo: RepoRef): String {
    val account = LocalAccount.current
    return account.refs[repo] ?: account.repo(repo).keepFresh().data?.defaultBranch.orEmpty()
}

@Composable
fun CodeScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val app = LocalApp.current
    val context = LocalContext.current
    val info = account.repo(repo).keepFresh()
    val ref = account.refs[repo].orEmpty()
    val tree = account.queries.query("repo:$repo:tree:$ref:") { account.api.tree(repo, ref, "") }
    val tip = account.queries.query("repo:$repo:tip:$ref") { account.api.commits(repo, ref, 0, 1).firstOrNull() }
    val readme = account.queries.query("repo:$repo:readme:$ref") { account.api.readme(repo, ref) }
    var picking by rememberSaveable { mutableStateOf(false) }
    // The branch a new file goes to: none on a tag or without the right to write.
    val into = when {
        info.data?.canWrite != true -> null
        tree.error != null && ref.isEmpty() -> info.data?.defaultBranch
        else -> tree.data?.ref?.branch
    }
    val clone = account.api.server + "/$repo.git"
    Page(tree, tip, readme, info) {
        item {
            Buttons {
                Btn(ref.ifEmpty { info.data?.defaultBranch ?: "…" }, Modifier.weight(1f), KitIcon.Branch, drop = true, mono = true) { picking = true }
                if (into != null) SquareBtn(KitIcon.Plus, stringResource(R.string.edit_new)) { nav.push(Route.Edit(repo, into, "", create = true)) }
                Btn(stringResource(R.string.clone), icon = KitIcon.Copy) { context.copy(clone); app.say(R.string.clone_copied) }
            }
        }
        gap()
        val failed = tree.error
        if (failed is ApiException && failed.status in setOf(404, 409) && info.loaded) {
            item { EmptyState(KitIcon.Code, stringResource(R.string.repo_empty), stringResource(R.string.repo_empty_text)) }
            return@Page
        }
        loaded(tree) { t ->
            val last = tip.data
            cardItems(t.entries, { it.path }, header = { if (last != null) CommitStrip(last) { nav.open(repo, Section.Commits) } else Spacer(Modifier.height(5.dp)) }) { EntryRow(it, repo, ref) }
            if (t.entries.isEmpty()) item { EmptyState(KitIcon.Code, stringResource(R.string.repo_empty), stringResource(R.string.repo_empty_text)) }
        }
        val text = readme.data
        if (text != null) {
            gap(18)
            item { SectionLabel(text.path) }
            item { FileMarkdown(repo, ref, text.path, text.content, Modifier.padding(horizontal = 4.dp)) }
        }
    }
    if (picking) RefSheet(repo, ref) { picking = false }
}

@Composable
private fun CommitStrip(c: GitCommit, onClick: () -> Unit) = Row(
    Modifier.fillMaxWidth().clickable(onClick = onClick).heightIn(min = 48.dp).padding(horizontal = 16.dp, vertical = 8.dp),
    Arrangement.spacedBy(10.dp),
    Alignment.CenterVertically,
) {
    Avatar(c.author.label, c.author.user?.avatarUrl.orEmpty(), 22.dp, round = true)
    Text(c.summary, Modifier.weight(1f), C.ink2, style = Type.body, maxLines = 1, overflow = TextOverflow.Ellipsis)
    Text(ago(c.author.date), color = C.ink2, style = Type.small)
    Glyph(KitIcon.Clock, size = 18.dp)
}

@Composable
private fun EntryRow(e: TreeEntry, repo: RepoRef, ref: String) {
    val nav = LocalNav.current
    ListRow(
        e.name,
        lead = { Glyph(if (e.type == "tree") KitIcon.Folder else if (e.type == "submodule") KitIcon.Link else KitIcon.File, if (e.type == "tree") C.accent else C.ink3) },
        trail = { Trail(ago(e.lastCommit?.date)) },
        onClick = if (e.type == "submodule") null else ({ nav.push(if (e.type == "tree") Route.Dir(repo, ref, e.path) else Route.File(repo, ref, e.path)) }),
    )
}

@Composable
fun DirScreen(route: Route.Dir) {
    val (repo, ref, path) = route
    val account = LocalAccount.current
    val nav = LocalNav.current
    val tree = account.queries.query("repo:$repo:tree:$ref:$path") { account.api.tree(repo, ref, path) }
    Page(tree) {
        item {
            val into = tree.data?.ref?.branch
            Row(Modifier.padding(bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                PathTitle(path, Modifier.weight(1f))
                if (into != null && account.repo(repo).keepFresh().data?.canWrite == true) SquareBtn(KitIcon.Plus, stringResource(R.string.edit_new)) { nav.push(Route.Edit(repo, into, path, create = true)) }
            }
        }
        loaded(tree) { t ->
            cardItems(t.entries, { it.path }) { EntryRow(it, repo, ref) }
            if (t.truncated) item { Text(stringResource(R.string.tree_truncated), Modifier.padding(12.dp), C.ink2, style = Type.small) }
        }
    }
}

@Composable
internal fun PathTitle(path: String, modifier: Modifier = Modifier.padding(bottom = 12.dp), note: String = "") = Column(modifier.padding(horizontal = 4.dp)) {
    if ('/' in path) Text(path.substringBeforeLast('/'), color = C.ink2, style = Type.mono, maxLines = 1, overflow = TextOverflow.StartEllipsis)
    Text(path.substringAfterLast('/'), color = C.ink, style = Type.title, maxLines = 2, overflow = TextOverflow.Ellipsis)
    if (note.isNotEmpty()) Text(note, color = C.ink2, style = Type.small)
}

private val PICTURES = setOf("png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "avif")

@Composable
fun FileScreen(route: Route.File) {
    val (repo, ref, path, line) = route
    val account = LocalAccount.current
    val context = LocalContext.current
    val app = LocalApp.current
    val kind = path.substringAfterLast('.').lowercase()
    val nav = LocalNav.current
    val raw = account.api.rawUrl(repo, ref, path)
    if (kind in PICTURES) {
        val image = rememberRemoteImage(raw)
        Page {
            item { PathTitle(path) }
            item { if (image != null) Image(image, path, Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)), contentScale = androidx.compose.ui.layout.ContentScale.FillWidth) else SkeletonRows(4) }
        }
        return
    }
    val blob = account.queries.query("repo:$repo:blob:$ref:$path") { account.api.blob(repo, ref, path) }.keepFresh()
    val b = blob.data
    if (b == null || b.binary) {
        Page(blob) {
            item { PathTitle(path) }
            loaded(blob) { item { EmptyState(KitIcon.File, stringResource(R.string.file_binary), stringResource(R.string.file_binary_text, size(it.size))) } }
        }
        return
    }
    val lines = remember(b) { b.content.removeSuffix("\n").count { it == '\n' } + 1 }
    val prose = kind == "md" || kind == "markdown"
    var source by rememberSaveable { mutableStateOf(!prose || line > 0) }
    Column(Modifier.padding(horizontal = 14.dp)) {
        if (prose) PathTitle(path)
        Buttons {
            if (prose) Segments(listOf(false to stringResource(R.string.file_preview), true to stringResource(R.string.file_source)), source, Modifier.weight(1f)) { source = it }
            else PathTitle(path, Modifier.weight(1f), pluralStringResource(R.plurals.lines, lines, lines) + ", " + size(b.size))
            SquareBtn(KitIcon.Copy, stringResource(R.string.copy)) { context.copy(b.content); app.say(R.string.copied) }
            val branch = b.ref.branch
            if (branch != null && b.editable && account.repo(repo).keepFresh().data?.canWrite == true) {
                val draft = DraftKey(account.api.server, repo, branch, path) in account.drafts.keys
                Btn(stringResource(if (draft) R.string.edit_resume else R.string.edit), icon = KitIcon.Edit, primary = true) { nav.push(Route.Edit(repo, branch, path)) }
            }
        }
        if (b.truncated) Text(stringResource(R.string.file_truncated), Modifier.padding(4.dp), C.ink2, style = Type.small)
        Spacer(Modifier.height(10.dp))
        if (source) {
            Card(Modifier.weight(1f)) { CodeView(b.content, path, line, Modifier.weight(1f)) }
            Spacer(Modifier.height(10.dp))
        } else {
            LazyColumn(Modifier.weight(1f)) { item { FileMarkdown(repo, ref, path, b.content, Modifier.padding(start = 4.dp, end = 4.dp, bottom = 24.dp)) } }
        }
    }
}

/** Markdown of a file of the project: its relative links open in the app, its pictures come from the project. */
@Composable
private fun FileMarkdown(repo: RepoRef, ref: String, path: String, text: String, modifier: Modifier) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val base = path.substringBeforeLast('/', "")
    fun local(link: String): String? {
        if ("://" in link || link.startsWith("//") || link.startsWith("#") || link.startsWith("mailto:")) return null
        val clean = link.substringBefore('#').substringBefore('?').let { if (it.startsWith("/")) it else "$base/$it" }
        val parts = ArrayList<String>()
        clean.split('/').forEach { if (it == "..") parts.removeLastOrNull() else if (it.isNotEmpty() && it != ".") parts += it }
        return parts.joinToString("/").ifEmpty { null }
    }
    Markdown(text, modifier, { link -> local(link)?.let { account.api.rawUrl(repo, ref, it) } ?: link }) { link ->
        val target = local(link)
        if (target != null) nav.push(if ('.' in target.substringAfterLast('/')) Route.File(repo, ref, target) else Route.Dir(repo, ref, target))
        target != null || link.startsWith("#")
    }
}

@Composable
private fun branches(repo: RepoRef): Pager<Branch> {
    val account = LocalAccount.current
    return account.queries.pager("repo:$repo:branches", { it.name }) { offset, limit -> account.api.branches(repo, offset, limit) }
}

@Composable
private fun tags(repo: RepoRef): Pager<GitTag> {
    val account = LocalAccount.current
    return account.queries.pager("repo:$repo:tags", { it.name }) { offset, limit -> account.api.tags(repo, offset, limit) }
}

@Composable
private fun RefSheet(repo: RepoRef, current: String, onClose: () -> Unit) {
    val account = LocalAccount.current
    var tagsShown by rememberSaveable { mutableStateOf(false) }
    val byDefault = account.repo(repo).data?.defaultBranch
    fun pick(name: String) {
        if (name == byDefault) account.refs.remove(repo) else account.refs[repo] = name
        onClose()
    }
    Sheet(stringResource(R.string.pick_ref), onClose) {
        Segments(listOf(false to stringResource(R.string.section_branches), true to stringResource(R.string.section_tags)), tagsShown) { tagsShown = it }
        if (tagsShown) {
            val list = tags(repo)
            list.first.keepFresh()
            LazyColumn(Modifier.heightIn(max = 420.dp)) {
                paged(list, { it.name }, empty = { EmptyState(KitIcon.Tag, stringResource(R.string.tags_none), stringResource(R.string.tags_none_text)) }) { RefRow(KitIcon.Tag, it.name, it.name == current) { pick(it.name) } }
            }
        } else {
            BranchList(repo, current.ifEmpty { byDefault.orEmpty() }, ::pick)
        }
    }
}

@Composable
fun BranchList(repo: RepoRef, current: String, onPick: (String) -> Unit) {
    val list = branches(repo)
    list.first.keepFresh()
    LazyColumn(Modifier.heightIn(max = 420.dp)) {
        paged(list, { it.name }, empty = { EmptyState(KitIcon.Branch, stringResource(R.string.repo_empty), stringResource(R.string.repo_empty_text)) }) { RefRow(KitIcon.Branch, it.name, it.name == current) { onPick(it.name) } }
    }
}

@Composable
private fun RefRow(icon: KitIcon, name: String, on: Boolean, onClick: () -> Unit) =
    ListRow(name, titleStyle = Type.mono, titleLines = 2, lead = { Glyph(icon) }, trail = { if (on) Glyph(KitIcon.Check, C.accent) }, onClick = onClick)

private fun LazyListScope.sectionTitle(title: Int) = item { Heading(stringResource(title), Modifier.padding(horizontal = 4.dp, vertical = 8.dp)) }

@Composable
fun BranchesScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val list = branches(repo)
    Page(list.first) {
        sectionTitle(R.string.section_branches)
        paged(list, { it.name }, empty = { EmptyState(KitIcon.Branch, stringResource(R.string.repo_empty), stringResource(R.string.repo_empty_text)) }) { b ->
            ListRow(b.name, sub = b.commit.summary, titleStyle = Type.mono, lead = { Glyph(KitIcon.Branch) }, trail = { if (b.default) Chip(stringResource(R.string.branch_default)) else Trail(ago(b.commit.date)) }) {
                if (b.default) account.refs.remove(repo) else account.refs[repo] = b.name
                nav.open(repo, Section.Code)
            }
        }
    }
}

@Composable
fun TagsScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val list = tags(repo)
    Page(list.first) {
        sectionTitle(R.string.section_tags)
        paged(list, { it.name }, empty = { EmptyState(KitIcon.Tag, stringResource(R.string.tags_none), stringResource(R.string.tags_none_text)) }) { t ->
            ListRow(t.name, sub = t.commit.summary, titleStyle = Type.mono, lead = { Glyph(KitIcon.Tag) }, trail = { Trail(ago(t.commit.date)) }) {
                account.refs[repo] = t.name
                nav.open(repo, Section.Code)
            }
        }
    }
}

@Composable
fun CommitsScreen(repo: RepoRef) {
    val account = LocalAccount.current
    val nav = LocalNav.current
    val ref = currentRef(repo)
    val list = account.queries.pager<GitCommit>("repo:$repo:commits:$ref", { it.sha }) { offset, limit -> account.api.commits(repo, ref, offset, limit) }
    Page(list.first) {
        item {
            Row(Modifier.padding(horizontal = 4.dp, vertical = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                Heading(stringResource(R.string.section_commits))
                if (ref.isNotEmpty()) Chip(ref, icon = KitIcon.Branch, modifier = Modifier.weight(1f, fill = false))
            }
        }
        paged(list, { it.sha }, empty = { EmptyState(KitIcon.Commit, stringResource(R.string.repo_empty), stringResource(R.string.repo_empty_text)) }) { c ->
            ListRow(c.summary, sub = "${c.author.label}, ${ago(c.author.date)}", titleLines = 2, lead = { Avatar(c.author.label, c.author.user?.avatarUrl.orEmpty(), 28.dp, round = true) }, trail = { Text(c.sha.take(7), color = C.ink2, style = Type.mono) }) { nav.push(Route.Commit(repo, c.sha)) }
        }
    }
}

@Composable
fun CommitScreen(route: Route.Commit) {
    val account = LocalAccount.current
    val app = LocalApp.current
    val context = LocalContext.current
    val detail = account.queries.query("repo:${route.repo}:commit:${route.sha}") { account.api.commit(route.repo, route.sha) }
    var flipped by rememberSaveable { mutableStateOf(emptySet<String>()) }
    Page(detail) {
        loaded(detail) { d ->
            item {
                Column(Modifier.padding(horizontal = 4.dp, vertical = 4.dp), Arrangement.spacedBy(8.dp)) {
                    Text(d.commit.summary, color = C.ink, style = Type.title, fontWeight = FontWeight.SemiBold)
                    val body = d.commit.message.removePrefix(d.commit.summary).trim()
                    if (body.isNotEmpty()) Text(body, color = C.ink2, style = Type.body)
                    Text("${d.commit.author.label}, ${ago(d.commit.author.date)}", color = C.ink2, style = Type.small)
                }
            }
            item { Btn(route.sha.take(12), Modifier.padding(top = 4.dp, bottom = 6.dp), KitIcon.Copy, mono = true) { context.copy(route.sha); app.say(R.string.copied) } }
            item { DiffSummary(d.diff) }
            diff(d.diff, flipped) { flipped = if (it in flipped) flipped - it else flipped + it }
        }
    }
}
