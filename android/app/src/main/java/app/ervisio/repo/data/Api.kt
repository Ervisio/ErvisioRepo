package app.ervisio.repo.data

import android.os.Build
import app.ervisio.repo.net.Http
import app.ervisio.repo.net.HttpResponse
import java.io.IOException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

val AppJson = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
}

class ApiException(val status: Int, val detail: String) : IOException("HTTP $status")

/** The ErvisioRepo REST API (`api/openapi.yaml`) of one signed-in server. */
class Api(private val session: Session, private val onUnauthorized: () -> Unit) {
    val server get() = session.server

    suspend fun meta() = get<Meta>("/meta")
    suspend fun me() = get<User>("/user")
    suspend fun repos(offset: Int, limit: Int) = get<List<Repo>>("/user/repos", "offset" to offset, "limit" to limit)
    suspend fun searchRepos(q: String) = get<List<Repo>>("/search/repos", "q" to q, "limit" to 50)
    suspend fun myTodos() = get<MyTodos>("/user/todos")
    suspend fun notifications(offset: Int, limit: Int) = get<List<Notification>>("/notifications", "all" to true, "offset" to offset, "limit" to limit)
    suspend fun unread() = get<UnreadCount>("/notifications/count").unread
    suspend fun markRead(id: String) = run { call("PATCH", "/notifications/threads/$id") }
    suspend fun markAllRead() = run { call("PUT", "/notifications", buildJsonObject { }) }

    suspend fun repo(r: RepoRef) = get<Repo>(at(r))
    suspend fun describe(r: RepoRef, text: String) = send<Repo>("PATCH", at(r)) { put("description", text) }
    suspend fun tree(r: RepoRef, ref: String, path: String) = get<Tree>(at(r, "/tree"), "ref" to ref, "path" to path, "lastCommits" to true)
    suspend fun blob(r: RepoRef, ref: String, path: String) = get<Blob>(at(r, "/blob"), "ref" to ref, "path" to path)
    suspend fun readme(r: RepoRef, ref: String): Readme? = try {
        get<Readme>(at(r, "/readme"), "ref" to ref)
    } catch (e: ApiException) {
        if (e.status == 404) null else throw e
    }
    fun rawUrl(r: RepoRef, ref: String, path: String) = url(at(r, "/raw"), "ref" to ref, "path" to path)
    /** Commits one file. [op] is create, update or delete; [sha] the version the edit started from. */
    suspend fun edit(r: RepoRef, op: String, path: String, content: String?, sha: String, branch: String, newBranch: String, message: String) =
        send<FileEditResult>("POST", at(r, "/contents")) {
            put("op", op)
            put("path", path)
            if (content != null) put("content", content)
            if (sha.isNotEmpty()) put("sha", sha)
            put("branch", branch)
            if (newBranch.isNotEmpty()) put("newBranch", newBranch)
            put("message", message)
        }
    suspend fun commits(r: RepoRef, ref: String, offset: Int, limit: Int) = get<CommitPage>(at(r, "/commits"), "ref" to ref, "offset" to offset, "limit" to limit).commits
    suspend fun commit(r: RepoRef, sha: String) = get<CommitDetail>(at(r, "/commits/$sha"))
    suspend fun branches(r: RepoRef, offset: Int, limit: Int) = get<BranchPage>(at(r, "/branches"), "offset" to offset, "limit" to limit).items
    suspend fun tags(r: RepoRef, offset: Int, limit: Int) = get<TagPage>(at(r, "/tags"), "offset" to offset, "limit" to limit).items
    suspend fun searchCode(r: RepoRef, ref: String, q: String) = get<CodeSearch>(at(r, "/search/code"), "q" to q, "ref" to ref, "ignoreCase" to true, "limit" to 100)

    suspend fun issues(r: RepoRef, state: String, offset: Int, limit: Int) = get<List<Issue>>(at(r, "/issues"), "state" to state, "offset" to offset, "limit" to limit)
    suspend fun issue(r: RepoRef, n: Int) = get<Issue>(at(r, "/issues/$n"))
    suspend fun createIssue(r: RepoRef, title: String, body: String) = send<Issue>("POST", at(r, "/issues")) { put("title", title); put("body", body) }
    suspend fun setIssueState(r: RepoRef, n: Int, state: String) = send<Issue>("PATCH", at(r, "/issues/$n")) { put("state", state) }
    suspend fun comments(r: RepoRef, n: Int, offset: Int, limit: Int) = get<List<Comment>>(at(r, "/issues/$n/comments"), "offset" to offset, "limit" to limit)
    suspend fun comment(r: RepoRef, n: Int, body: String) = send<Comment>("POST", at(r, "/issues/$n/comments")) { put("body", body) }

    suspend fun pulls(r: RepoRef, state: String, offset: Int, limit: Int) = get<List<PullRequest>>(at(r, "/pulls"), "state" to state, "offset" to offset, "limit" to limit)
    suspend fun pull(r: RepoRef, n: Int) = get<PullRequest>(at(r, "/pulls/$n"))
    suspend fun pullDiff(r: RepoRef, n: Int) = get<Diff>(at(r, "/pulls/$n/diff"))
    suspend fun mergeability(r: RepoRef, n: Int) = get<Mergeability>(at(r, "/pulls/$n/mergeability"))
    suspend fun createPull(r: RepoRef, title: String, body: String, head: String, base: String) =
        send<PullRequest>("POST", at(r, "/pulls")) { put("title", title); put("body", body); put("head", head); put("base", base) }

    /** [sha] is the head the user saw: the server refuses the merge when the branch moved since. */
    suspend fun merge(r: RepoRef, n: Int, method: String, sha: String) = run {
        call("PUT", at(r, "/pulls/$n/merge"), buildJsonObject { put("method", method); put("sha", sha) })
    }

    suspend fun runs(r: RepoRef, workflow: String, page: Int, perPage: Int) = get<RunPage>(at(r, "/actions/runs"), "workflow" to workflow, "page" to page, "perPage" to perPage).runs
    suspend fun run(r: RepoRef, id: String) = get<Run>(at(r, "/actions/runs/$id"))
    suspend fun jobs(r: RepoRef, id: String) = get<List<Job>>(at(r, "/actions/runs/$id/jobs"))
    suspend fun rerun(r: RepoRef, id: String) = decode<Run>(call("POST", at(r, "/actions/runs/$id/rerun")))
    suspend fun cancel(r: RepoRef, id: String) = run { call("POST", at(r, "/actions/runs/$id/cancel")) }
    suspend fun workflows(r: RepoRef) = get<List<Workflow>>(at(r, "/actions/workflows"))
    suspend fun dispatch(r: RepoRef, workflow: String, ref: String) = send<Run>("POST", at(r, "/actions/workflows/${Http.encode(workflow)}/dispatches")) { put("ref", ref) }
    suspend fun log(r: RepoRef, job: String, from: Long) = get<LogPage>(at(r, "/actions/jobs/$job/logs"), "from" to from)

    suspend fun releases(r: RepoRef, offset: Int, limit: Int) = get<List<Release>>(at(r, "/releases"), "offset" to offset, "limit" to limit)

    /** Resolves an asset to the address to download: storage links must not see the token. */
    suspend fun assetUrl(r: RepoRef, release: String, asset: String): Pair<String, Boolean> {
        val own = url(at(r, "/releases/$release/assets/$asset/download"))
        val answer = Http.send("GET", own, session.token, accept = "*/*", follow = false)
        val location = answer.location
        if (location != null && answer.status in 300..399) return location to false
        check(answer)
        return own to true
    }

    suspend fun todo(r: RepoRef) = get<TodoView>(at(r, "/todo")).board
    suspend fun addTodo(r: RepoRef, title: String) = send<TodoSaved>("POST", at(r, "/todo/items")) { put("title", title) }.board
    suspend fun editTodo(r: RepoRef, id: String, change: JsonObjectBuilder.() -> Unit) = send<TodoSaved>("PATCH", at(r, "/todo/items/$id"), change).board
    suspend fun deleteTodo(r: RepoRef, id: String) = run { call("DELETE", at(r, "/todo/items/$id")) }

    /** Image bytes. The token goes along only for addresses of this server. */
    suspend fun bytes(address: String): ByteArray {
        val token = session.token.takeIf { Http.sameOrigin(server, address) }
        val answer = Http.send("GET", address, token, accept = "image/*")
        if (!answer.ok) throw ApiException(answer.status, "")
        return answer.body
    }

    fun authorization() = "Bearer ${session.token}"

    private fun at(r: RepoRef, tail: String = "") = "/repos/${Http.encode(r.owner)}/${Http.encode(r.name)}$tail"

    private fun url(path: String, vararg query: Pair<String, Any?>): String {
        val q = query.filter { it.second != null && it.second != "" }.joinToString("&") { (k, v) -> "$k=${Http.encode(v.toString())}" }
        return server + "/api/v1" + path + if (q.isEmpty()) "" else "?$q"
    }

    private suspend inline fun <reified T> get(path: String, vararg query: Pair<String, Any?>): T =
        decode(check(Http.send("GET", url(path, *query), session.token)))

    private suspend inline fun <reified T> send(method: String, path: String, noinline body: JsonObjectBuilder.() -> Unit): T =
        decode(call(method, path, buildJsonObject(body)))

    private suspend fun call(method: String, path: String, body: JsonObject? = null): HttpResponse =
        check(Http.send(method, url(path), session.token, body?.toString()?.toByteArray()))

    private inline fun <reified T> decode(answer: HttpResponse): T = try {
        AppJson.decodeFromString<T>(answer.text())
    } catch (e: IllegalArgumentException) {
        throw IOException("unexpected answer", e)
    }

    private fun check(answer: HttpResponse): HttpResponse {
        if (answer.ok) return answer
        if (answer.status == 401) onUnauthorized()
        val problem = runCatching { AppJson.decodeFromString<Problem>(answer.text()) }.getOrNull()
        throw ApiException(answer.status, problem?.detail?.ifBlank { null } ?: problem?.title.orEmpty())
    }
}

/** Sign-in with the OAuth device flow: the password never enters the app. */
class DeviceLogin(private val server: String) {
    sealed interface Poll {
        data object Pending : Poll
        class SlowDown(val interval: Int) : Poll
        class Done(val token: String) : Poll
        class Failed(val error: String) : Poll
    }

    suspend fun start(): DeviceCode {
        val name = "ErvisioRepo Android (${Build.MODEL})".take(40)
        val answer = post("/login/device/code", "client_id" to CLIENT_ID, "scope" to SCOPE, "device_name" to name)
        if (!answer.ok) throw ApiException(answer.status, "")
        val code = decode<DeviceCode>(answer)
        if (code.error != null || code.userCode.isEmpty()) throw ApiException(answer.status, code.error.orEmpty())
        return code
    }

    suspend fun poll(code: DeviceCode): Poll {
        val answer = decode<TokenAnswer>(
            post(
                "/login/oauth/access_token",
                "client_id" to CLIENT_ID,
                "device_code" to code.deviceCode,
                "grant_type" to "urn:ietf:params:oauth:grant-type:device_code",
            ),
        )
        return when {
            answer.accessToken != null -> Poll.Done(answer.accessToken)
            answer.error == "authorization_pending" -> Poll.Pending
            answer.error == "slow_down" -> Poll.SlowDown(answer.interval ?: 0)
            else -> Poll.Failed(answer.error.orEmpty())
        }
    }

    private suspend fun post(path: String, vararg fields: Pair<String, String>) =
        Http.send("POST", server + path, body = Http.form(*fields), contentType = "application/x-www-form-urlencoded")

    private inline fun <reified T> decode(answer: HttpResponse): T = try {
        AppJson.decodeFromString<T>(answer.text())
    } catch (e: IllegalArgumentException) {
        throw IOException("not an ErvisioRepo server", e)
    }

    private companion object {
        /** The public client of eg, the first-party command line client (internal/credentials/device.go). */
        const val CLIENT_ID = "Ov23liErvisioEgCli01"

        /** repo: code, issues, pulls, ToDo. workflow: run, rerun and cancel. notifications: mark as read. */
        const val SCOPE = "repo workflow notifications"
    }
}
