package app.ervisio.repo.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The parts of api/openapi.yaml the app uses. Every field has a default, so an older or newer server
// that leaves one out still decodes.

@Serializable data class Meta(val name: String = "", val version: String = "", val publicUrl: String = "")

@Serializable
data class User(val username: String = "", val displayName: String = "", val email: String = "", val role: String = "", val avatarUrl: String = "") {
    val label get() = displayName.ifBlank { username }
}

@Serializable
data class Repo(
    val id: String = "",
    val owner: String = "",
    val name: String = "",
    val description: String = "",
    val visibility: String = "",
    val defaultBranch: String = "main",
    val avatarUrl: String = "",
    val ownerAvatarUrl: String = "",
    val permission: String = "none",
    val starsCount: Int = 0,
    val totalSizeBytes: Long = 0,
    val openIssuesCount: Int = 0,
    val openPullsCount: Int = 0,
    val openTodoCount: Int = 0,
    val updatedAt: String = "",
) {
    val ref get() = RepoRef(owner, name)
    val canWrite get() = permission in setOf("write", "maintain", "admin")
    val canAdmin get() = permission == "admin"
}

@Serializable
data class RepoRef(val owner: String, val name: String) {
    override fun toString() = "$owner/$name"
}

@Serializable data class CommitUser(val username: String = "", val displayName: String = "", val avatarUrl: String = "") {
    val label get() = displayName.ifBlank { username }
}

@Serializable data class CommitSummary(val sha: String = "", val summary: String = "", val author: String = "", val date: String = "", val authorUser: CommitUser? = null)
@Serializable data class GitPerson(val name: String = "", val date: String = "", val user: CommitUser? = null) {
    val label get() = user?.label ?: name
}
@Serializable data class GitCommit(val sha: String = "", val author: GitPerson = GitPerson(), val summary: String = "", val message: String = "")
@Serializable data class CommitPage(val commits: List<GitCommit> = emptyList(), val hasMore: Boolean = false)
@Serializable data class ResolvedRef(val ref: String = "", val kind: String = "", val name: String = "", val commit: String = "") {
    /** Short name of the branch; null for a tag or a commit. */
    val branch get() = name.removePrefix("refs/heads/").takeIf { kind == "branch" }
}

@Serializable data class TreeEntry(val name: String, val path: String, val type: String = "blob", val size: Long = 0, val lastCommit: CommitSummary? = null)
@Serializable data class Readme(val path: String = "", val content: String = "")
@Serializable data class Tree(val ref: ResolvedRef = ResolvedRef(), val path: String = "", val entries: List<TreeEntry> = emptyList(), val truncated: Boolean = false)
@Serializable class LfsPointer
@Serializable
data class Blob(
    val ref: ResolvedRef = ResolvedRef(),
    val path: String = "",
    val oid: String = "",
    val mode: String = "",
    val size: Long = 0,
    val binary: Boolean = false,
    val lfs: LfsPointer? = null,
    val content: String = "",
    val truncated: Boolean = false,
    val contentType: String = "",
) {
    /** Text of a regular file on a branch: the server refuses to edit anything else. */
    val editable get() = ref.branch != null && !binary && !truncated && lfs == null && mode.startsWith("100")
}
@Serializable data class FileEditResult(val branch: String = "", val commit: GitCommit = GitCommit())

@Serializable data class Branch(val name: String, val commit: CommitSummary = CommitSummary(), val default: Boolean = false, val ahead: Int = 0, val behind: Int = 0)
@Serializable data class BranchPage(val items: List<Branch> = emptyList(), val hasMore: Boolean = false)
@Serializable data class GitTag(val name: String, val commit: CommitSummary = CommitSummary())
@Serializable data class TagPage(val items: List<GitTag> = emptyList(), val hasMore: Boolean = false)

@Serializable data class DiffLine(val type: String = "context", val oldLine: Int = 0, val newLine: Int = 0, val text: String = "")
@Serializable data class DiffHunk(val header: String = "", val lines: List<DiffLine> = emptyList())
@Serializable
data class FileDiff(
    val status: String = "modified",
    val oldPath: String = "",
    val newPath: String = "",
    val binary: Boolean = false,
    val additions: Int = 0,
    val deletions: Int = 0,
    val hunks: List<DiffHunk> = emptyList(),
    val truncated: Boolean = false,
)
@Serializable data class Diff(val files: List<FileDiff> = emptyList(), val additions: Int = 0, val deletions: Int = 0, val truncated: Boolean = false)
@Serializable data class CommitDetail(val commit: GitCommit = GitCommit(), val diff: Diff = Diff())

@Serializable data class Label(val id: String = "", val name: String = "", val color: String = "")
@Serializable
data class Issue(
    val number: Int = 0,
    val title: String = "",
    val body: String = "",
    val state: String = "open",
    val author: String = "",
    val authorUser: CommitUser? = null,
    val labels: List<Label> = emptyList(),
    val commentCount: Int = 0,
    val locked: Boolean = false,
    val createdAt: String = "",
) {
    val by get() = authorUser?.label?.ifBlank { null } ?: author
}
@Serializable data class Comment(val id: String = "", val author: String = "", val authorUser: CommitUser? = null, val body: String = "", val createdAt: String = "") {
    val by get() = authorUser?.label?.ifBlank { null } ?: author
}
@Serializable data class PullRef(val repo: String = "", val ref: String = "", val sha: String = "")
@Serializable
data class PullRequest(
    val issue: Issue = Issue(),
    val state: String = "open",
    val draft: Boolean = false,
    val head: PullRef = PullRef(),
    val base: PullRef = PullRef(),
)
@Serializable data class Mergeability(val state: String = "", val mergeable: String = "unknown", val canMerge: Boolean = false, val headSha: String = "")

@Serializable
data class Run(
    val id: String = "",
    val runNumber: Int = 0,
    val workflowName: String = "",
    val workflowPath: String = "",
    val event: String = "",
    val ref: String = "",
    val sha: String = "",
    val title: String = "",
    val status: String = "",
    val conclusion: String = "",
    val actor: String = "",
    val triggerActor: String = "",
    val startedAt: String? = null,
    val completedAt: String? = null,
    val createdAt: String = "",
) {
    val active get() = status != "completed"
    val name get() = workflowName.ifBlank { workflowPath.substringAfterLast('/') }
}
@Serializable data class RunPage(val totalCount: Int = 0, val runs: List<Run> = emptyList())
@Serializable data class Workflow(val path: String = "", val name: String = "")
@Serializable data class Job(val id: String = "", val name: String = "", val status: String = "", val conclusion: String = "", val startedAt: String? = null, val completedAt: String? = null) {
    val active get() = status != "completed"
}
@Serializable data class LogLine(val index: Long = 0, val content: String = "")
@Serializable data class LogPage(val lines: List<LogLine> = emptyList(), val next: Long = 0, val complete: Boolean = false)

@Serializable data class Asset(val id: String = "", val name: String = "", val size: Long = 0, val contentType: String = "", val downloadCount: Int = 0)
@Serializable
data class Release(
    val id: String = "",
    val tag: String = "",
    val name: String = "",
    val body: String = "",
    val draft: Boolean = false,
    val prerelease: Boolean = false,
    val latest: Boolean = false,
    val author: String = "",
    val createdAt: String = "",
    val publishedAt: String? = null,
    val assets: List<Asset> = emptyList(),
) {
    val date get() = publishedAt ?: createdAt
}

@Serializable data class TodoPerson(val username: String = "", val displayName: String = "")
@Serializable
data class TodoItem(
    val id: String = "",
    val title: String = "",
    val completed: Boolean = false,
    val status: String = "",
    val priority: String = "none",
    val categoryId: String? = null,
    val due: String? = null,
    val notes: String? = null,
    val assignee: TodoPerson? = null,
    val createdAt: String? = null,
) {
    /** Items written by older clients carry no status. */
    val state get() = status.ifBlank { if (completed) "done" else "todo" }
}
@Serializable data class TodoCategory(val id: String = "", val name: String = "")
@Serializable data class TodoBoard(val revision: Long = 0, val categories: List<TodoCategory> = emptyList(), val items: List<TodoItem> = emptyList()) {
    val open get() = items.count { !it.completed }
}
@Serializable data class TodoView(val board: TodoBoard = TodoBoard())
@Serializable data class TodoSaved(val item: TodoItem = TodoItem(), val board: TodoBoard = TodoBoard())
@Serializable data class BoardRef(val kind: String = "repo", val owner: String = "", val name: String = "", val fullName: String = "")
@Serializable data class MyTodo(val board: BoardRef = BoardRef(), val item: TodoItem = TodoItem())
@Serializable data class MyTodos(val items: List<MyTodo> = emptyList(), val openCount: Int = 0)

@Serializable
data class Notification(
    val id: String = "",
    val owner: String = "",
    val repo: String = "",
    val subjectType: String = "",
    val number: Int = 0,
    val title: String = "",
    val reason: String = "",
    val summary: String = "",
    val unread: Boolean = false,
    val updatedAt: String = "",
)
@Serializable data class UnreadCount(val unread: Int = 0)

@Serializable data class CodeMatch(val path: String = "", val line: Int = 0, val text: String = "")
@Serializable data class CodeSearch(val matches: List<CodeMatch> = emptyList(), val truncated: Boolean = false)

@Serializable data class Problem(val title: String = "", val detail: String = "")

@Serializable
data class DeviceCode(
    @SerialName("device_code") val deviceCode: String = "",
    @SerialName("user_code") val userCode: String = "",
    @SerialName("verification_uri") val verificationUri: String = "",
    @SerialName("expires_in") val expiresIn: Int = 900,
    val interval: Int = 5,
    val error: String? = null,
)
@Serializable data class TokenAnswer(@SerialName("access_token") val accessToken: String? = null, val error: String? = null, val interval: Int? = null)
