package app.ervisio.repo.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import app.ervisio.repo.data.AppJson
import app.ervisio.repo.data.RepoRef
import kotlinx.serialization.Serializable

@Serializable
enum class Section { Code, Todo, Pulls, Actions, Issues, Releases, Commits, Branches, Tags, Settings }

/** The sections with a tab of their own; the others live in the More sheet. */
val BarSections = listOf(Section.Code, Section.Todo, Section.Pulls, Section.Actions)
val MoreSections = Section.entries - BarSections.toSet()

@Serializable
sealed interface Route {
    @Serializable data object Home : Route
    @Serializable data object Inbox : Route
    @Serializable data object Me : Route

    /** Without a project it searches the projects, with one it searches its code. */
    @Serializable data class Search(val within: RepoRef? = null) : Route

    /** A page of a project: the bar below shows [section] as the current one. */
    @Serializable
    sealed interface InRepo : Route {
        val repo: RepoRef
        val section: Section
    }

    @Serializable data class Project(override val repo: RepoRef, override val section: Section) : InRepo
    @Serializable data class Dir(override val repo: RepoRef, val ref: String, val path: String) : InRepo { override val section get() = Section.Code }
    @Serializable data class File(override val repo: RepoRef, val ref: String, val path: String, val line: Int = 0) : InRepo { override val section get() = Section.Code }

    /** Edits [path] of the branch [ref]; with [create], writes a new file in the folder [path]. */
    @Serializable data class Edit(override val repo: RepoRef, val ref: String, val path: String, val create: Boolean = false) : InRepo { override val section get() = Section.Code }
    @Serializable data class Commit(override val repo: RepoRef, val sha: String) : InRepo { override val section get() = Section.Commits }
    @Serializable data class Issue(override val repo: RepoRef, val number: Int) : InRepo { override val section get() = Section.Issues }
    @Serializable data class NewIssue(override val repo: RepoRef) : InRepo { override val section get() = Section.Issues }
    @Serializable data class Pull(override val repo: RepoRef, val number: Int) : InRepo { override val section get() = Section.Pulls }
    @Serializable data class NewPull(override val repo: RepoRef, val base: String = "", val title: String = "") : InRepo { override val section get() = Section.Pulls }
    @Serializable data class Run(override val repo: RepoRef, val id: String) : InRepo { override val section get() = Section.Actions }
    @Serializable data class Log(override val repo: RepoRef, val run: String, val job: String, val name: String) : InRepo { override val section get() = Section.Actions }
    @Serializable data class Release(override val repo: RepoRef, val id: String) : InRepo { override val section get() = Section.Releases }
}

class Nav(initial: List<Route>) {
    val stack = mutableStateListOf<Route>().apply { addAll(initial) }
    val top get() = stack.last()

    /** Whether the last move went deeper; the page transition follows it. */
    var forward by mutableStateOf(true)
        private set

    /** The section each project was left on. */
    private val left = HashMap<RepoRef, Section>()

    val canPop get() = stack.size > 1

    fun push(route: Route) {
        forward = true
        if (top != route) stack.add(route)
    }

    fun pop() {
        forward = false
        if (canPop) stack.removeAt(stack.lastIndex)
    }

    /** Swaps the page on top, for example a form with what it created. */
    fun replace(route: Route) {
        forward = true
        stack[stack.lastIndex] = route
    }

    fun home(route: Route = Route.Home) {
        forward = false
        stack.clear()
        stack.add(Route.Home)
        if (route != Route.Home) stack.add(route)
    }

    /** Opens a project, on the section it was left on unless one is given. Back always leads home. */
    fun open(repo: RepoRef, section: Section? = null) {
        (top as? Route.InRepo)?.let { left[it.repo] = it.section }
        forward = true
        val target = Route.Project(repo, section ?: left[repo] ?: Section.Code)
        val from = stack.firstOrNull { it is Route.Inbox || it is Route.Me } ?: Route.Home
        stack.clear()
        stack.add(Route.Home)
        if (from != Route.Home) stack.add(from)
        stack.add(target)
    }

    companion object {
        val Saver = listSaver<Nav, String>(
            save = { nav -> nav.stack.map { AppJson.encodeToString(Route.serializer(), it) } },
            restore = { saved -> Nav(saved.map { AppJson.decodeFromString(Route.serializer(), it) }) },
        )
    }
}

@Composable
fun rememberNav(): Nav = rememberSaveable(saver = Nav.Saver) { Nav(listOf(Route.Home)) }

val LocalNav = staticCompositionLocalOf<Nav> { error("no navigation") }
