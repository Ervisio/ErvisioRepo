package app.ervisio.repo.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.ervisio.repo.LocalAccount
import app.ervisio.repo.LocalApp
import app.ervisio.repo.R
import app.ervisio.repo.data.Repo
import app.ervisio.repo.data.RepoRef
import app.ervisio.repo.data.keepFresh
import app.ervisio.repo.ui.kit.Avatar
import app.ervisio.repo.ui.kit.Glyph
import app.ervisio.repo.ui.kit.IconButton
import app.ervisio.repo.ui.kit.Sheet
import app.ervisio.repo.ui.screens.*
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type

val Section.icon get() = when (this) {
    Section.Code -> KitIcon.Code
    Section.Todo -> KitIcon.Todo
    Section.Pulls -> KitIcon.Pr
    Section.Actions -> KitIcon.Play
    Section.Issues -> KitIcon.Issue
    Section.Releases -> KitIcon.Pkg
    Section.Commits -> KitIcon.Commit
    Section.Branches -> KitIcon.Branch
    Section.Tags -> KitIcon.Tag
    Section.Settings -> KitIcon.Gear
}

val Section.title get() = when (this) {
    Section.Code -> R.string.section_code
    Section.Todo -> R.string.section_todo
    Section.Pulls -> R.string.section_pulls
    Section.Actions -> R.string.section_actions
    Section.Issues -> R.string.section_issues
    Section.Releases -> R.string.section_releases
    Section.Commits -> R.string.section_commits
    Section.Branches -> R.string.section_branches
    Section.Tags -> R.string.section_tags
    Section.Settings -> R.string.section_settings
}

private enum class Overlay { Projects, More }

/** Header, page and bottom bar. The bar changes between the account and the open project. */
@Composable
fun Shell() {
    val app = LocalApp.current
    val nav = LocalNav.current
    var overlay by rememberSaveable { mutableStateOf<Overlay?>(null) }
    val snackbar = remember { SnackbarHostState() }
    LaunchedEffect(app) { for (text in app.messages) snackbar.showSnackbar(text) }
    BackHandler(nav.canPop) { nav.pop() }
    val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0

    Column(Modifier.fillMaxSize().background(C.bg)) {
        val sides = Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))
        Header(sides.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top))) { overlay = Overlay.Projects }
        Box(Modifier.weight(1f).then(sides).then(if (typing) Modifier.imePadding() else Modifier)) {
            Pages()
            SnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter)) {
                Snackbar(Modifier.padding(12.dp), shape = RoundedCornerShape(12.dp), containerColor = C.ink, contentColor = C.bg) { Text(it.visuals.message, style = Type.label) }
            }
        }
        if (!typing) Bar { overlay = Overlay.More }
    }

    val repo = (nav.top as? Route.InRepo)?.repo
    when {
        repo == null -> Unit
        overlay == Overlay.Projects -> ProjectsSheet(repo) { overlay = null }
        overlay == Overlay.More -> MoreSheet(repo) { overlay = null }
    }
}

private val Route.root get() = this is Route.Project || this is Route.Home || this is Route.Inbox || this is Route.Me

@Composable
private fun Pages() {
    val nav = LocalNav.current
    val holder = rememberSaveableStateHolder()
    val focus = LocalFocusManager.current
    LaunchedEffect(nav.top) { focus.clearFocus() }
    // A page that was closed starts over when it is opened again. The main ones keep their place.
    val open = nav.stack.toList()
    val known = remember { HashSet<String>() }
    LaunchedEffect(open) {
        val now = open.mapTo(HashSet()) { it.toString() }
        (known - now).forEach(holder::removeState)
        known.clear()
        open.filterNot { it.root }.mapTo(known) { it.toString() }
    }
    AnimatedContent(
        nav.top,
        Modifier.fillMaxSize(),
        transitionSpec = {
            val enter = fadeIn(tween(180))
            val from = if (nav.forward) 1 else -1
            // Tabs only fade; pages under them move sideways.
            (if (initialState.root && targetState.root) enter else enter + slideInHorizontally(tween(220)) { from * it / 14 }) togetherWith fadeOut(tween(90))
        },
        label = "page",
    ) { route ->
        holder.SaveableStateProvider(route.toString()) {
            Box(Modifier.fillMaxSize(), Alignment.TopCenter) {
                // On a tablet a column of rows wider than this is hard to follow.
                Box(Modifier.widthIn(max = 840.dp).fillMaxSize()) { PageOf(route) }
            }
        }
    }
}

@Composable
private fun PageOf(route: Route) {
    when (route) {
        Route.Home -> HomeScreen()
        Route.Inbox -> InboxScreen()
        Route.Me -> ProfileScreen()
        is Route.Search -> SearchScreen(route.within)
        is Route.Project -> when (route.section) {
            Section.Code -> CodeScreen(route.repo)
            Section.Todo -> TodoScreen(route.repo)
            Section.Pulls -> PullsScreen(route.repo)
            Section.Actions -> ActionsScreen(route.repo)
            Section.Issues -> IssuesScreen(route.repo)
            Section.Releases -> ReleasesScreen(route.repo)
            Section.Commits -> CommitsScreen(route.repo)
            Section.Branches -> BranchesScreen(route.repo)
            Section.Tags -> TagsScreen(route.repo)
            Section.Settings -> RepoSettingsScreen(route.repo)
        }
        is Route.Dir -> DirScreen(route)
        is Route.File -> FileScreen(route)
        is Route.Edit -> EditScreen(route)
        is Route.Commit -> CommitScreen(route)
        is Route.Issue -> IssueScreen(route)
        is Route.NewIssue -> NewIssueScreen(route.repo)
        is Route.Pull -> PullScreen(route)
        is Route.NewPull -> NewPullScreen(route)
        is Route.Run -> RunScreen(route)
        is Route.Log -> LogScreen(route)
        is Route.Release -> ReleaseScreen(route)
    }
}

@Composable
private fun Header(modifier: Modifier, onProjects: () -> Unit) {
    val nav = LocalNav.current
    val route = nav.top
    val repo = (route as? Route.InRepo)?.repo
    Row(modifier.fillMaxWidth().height(60.dp).padding(horizontal = 6.dp), Arrangement.spacedBy(2.dp), Alignment.CenterVertically) {
        when {
            route is Route.Search -> {
                IconButton(KitIcon.Back, stringResource(R.string.back), C.ink) { nav.pop() }
                Text(if (route.within == null) stringResource(R.string.search_projects) else stringResource(R.string.search_in, route.within.name), Modifier.weight(1f).padding(start = 4.dp), C.ink, style = Type.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            repo == null -> {
                Row(Modifier.weight(1f).padding(start = 12.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                    Image(painterResource(R.drawable.logo), null, Modifier.size(38.dp, 27.dp))
                    Text(stringResource(R.string.app_name), color = C.ink, style = Type.title)
                }
                IconButton(KitIcon.Search, stringResource(R.string.search)) { nav.push(Route.Search()) }
            }
            else -> {
                if (route is Route.Project) IconButton(KitIcon.Home, stringResource(R.string.tab_home)) { nav.home() } else IconButton(KitIcon.Back, stringResource(R.string.back), C.ink) { nav.pop() }
                RepoSwitch(repo, Modifier.weight(1f), onProjects)
                IconButton(KitIcon.Search, stringResource(R.string.search_code)) { nav.push(Route.Search(repo)) }
            }
        }
    }
}

@Composable
private fun RepoSwitch(repo: RepoRef, modifier: Modifier, onClick: () -> Unit) {
    val info = LocalAccount.current.repo(repo).keepFresh().data
    Row(
        modifier.clip(RoundedCornerShape(12.dp)).clickable(onClickLabel = stringResource(R.string.switch_project), role = Role.Button, onClick = onClick).heightIn(min = 48.dp).padding(horizontal = 6.dp),
        Arrangement.spacedBy(10.dp),
        Alignment.CenterVertically,
    ) {
        Avatar(repo.name, info.picture())
        Column(Modifier.weight(1f, fill = false)) {
            Text(repo.name, color = C.ink, style = Type.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(repo.owner, color = C.ink2, style = Type.small, fontSize = 12.5.sp, lineHeight = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Glyph(KitIcon.Down, C.ink3, 16.dp)
    }
}

fun Repo?.picture() = this?.run { avatarUrl.ifBlank { ownerAvatarUrl } }.orEmpty()

@Composable
private fun Bar(onMore: () -> Unit) {
    val nav = LocalNav.current
    val account = LocalAccount.current
    val route = nav.top
    val within = (route as? Route.InRepo)?.repo ?: (route as? Route.Search)?.within
    Row(
        Modifier.fillMaxWidth().background(C.surface).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom)).padding(start = 4.dp, end = 4.dp, top = 8.dp, bottom = 4.dp).selectableGroup(),
        Arrangement.Center,
    ) {
        if (within == null) {
            val unread = account.unread().keepFresh().data ?: 0
            Tab(KitIcon.Home, stringResource(R.string.tab_home), route is Route.Home || route is Route.Search) { nav.home() }
            Tab(KitIcon.Bell, stringResource(R.string.tab_inbox), route is Route.Inbox, unread) { nav.home(Route.Inbox) }
            Tab(KitIcon.User, stringResource(R.string.tab_profile), route is Route.Me) { nav.home(Route.Me) }
        } else {
            val section = (route as? Route.InRepo)?.section ?: Section.Code
            val info = account.repo(within).keepFresh().data
            BarSections.forEach {
                val badge = when (it) {
                    Section.Todo -> info?.openTodoCount
                    Section.Pulls -> info?.openPullsCount
                    else -> null
                }
                Tab(it.icon, stringResource(if (it == Section.Pulls) R.string.section_pulls_short else it.title), it == section, badge ?: 0) { nav.open(within, it) }
            }
            Tab(KitIcon.Dots, stringResource(R.string.tab_more), section in MoreSections, onClick = onMore)
        }
    }
}

@Composable
private fun RowScope.Tab(icon: KitIcon, label: String, on: Boolean, badge: Int = 0, onClick: () -> Unit) {
    val source = remember { MutableInteractionSource() }
    val open = if (badge > 0) stringResource(R.string.badge_open, badge) else ""
    Column(
        Modifier.weight(1f).widthIn(max = 140.dp).selectable(on, source, null, role = Role.Tab, onClick = onClick).semantics { if (open.isNotEmpty()) stateDescription = open }.heightIn(min = 56.dp),
        Arrangement.spacedBy(3.dp),
        Alignment.CenterHorizontally,
    ) {
        Box(Modifier.size(60.dp, 32.dp), Alignment.Center) {
            Box(Modifier.matchParentSize().clip(RoundedCornerShape(16.dp)).background(if (on) C.accFill else Color.Transparent).indication(source, ripple()), Alignment.Center) {
                Glyph(icon, if (on) C.onAccent else C.ink2, 21.dp)
            }
            if (badge > 0) {
                Text(
                    if (badge > 99) "99+" else "$badge",
                    Modifier.align(Alignment.TopEnd).offset(x = (-5).dp, y = (-2).dp).clip(RoundedCornerShape(50)).background(C.ink).widthIn(min = 18.dp).padding(horizontal = 4.dp),
                    C.bg, fontSize = 12.sp, lineHeight = 18.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center, style = Type.small,
                )
            }
        }
        Text(label, color = if (on) C.ink else C.ink2, style = Type.small, fontSize = 12.sp, lineHeight = 16.sp, fontWeight = if (on) FontWeight.SemiBold else FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun ProjectsSheet(current: RepoRef, onClose: () -> Unit) {
    val nav = LocalNav.current
    Sheet(stringResource(R.string.your_projects), onClose) {
        ProjectPicker(current) {
            onClose()
            nav.open(it)
        }
    }
}

@Composable
private fun MoreSheet(repo: RepoRef, onClose: () -> Unit) {
    val nav = LocalNav.current
    val info = LocalAccount.current.repo(repo).data
    Sheet(repo.name, onClose) {
        MoreSections.chunked(3).forEach { row ->
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
                row.forEach { section ->
                    val count = if (section == Section.Issues) info?.openIssuesCount ?: 0 else 0
                    Column(
                        Modifier.weight(1f).clip(RoundedCornerShape(14.dp)).background(C.bg).clickable(role = Role.Button) { onClose(); nav.open(repo, section) }.heightIn(min = 92.dp).padding(horizontal = 4.dp, vertical = 14.dp),
                        Arrangement.spacedBy(8.dp, Alignment.CenterVertically),
                        Alignment.CenterHorizontally,
                    ) {
                        Glyph(section.icon, C.accent, 24.dp)
                        Text(stringResource(section.title) + if (count > 0) " ($count)" else "", color = C.ink, style = Type.label, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
}
