package app.ervisio.repo.data

import android.os.SystemClock
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** One loaded value. It outlives the screen, so going back shows it at once while it refreshes. */
class Query<T>(private val scope: CoroutineScope, private val fetch: suspend () -> T) {
    var data by mutableStateOf<T?>(null)
        private set
    var loaded by mutableStateOf(false)
        private set
    var error by mutableStateOf<Throwable?>(null)
        private set
    var loading by mutableStateOf(false)
        private set
    private var job: Job? = null
    private var at = 0L

    val stale get() = !loaded || SystemClock.elapsedRealtime() - at > FRESH_MS

    fun refresh(): Job {
        job?.takeIf { it.isActive }?.let { return it }
        return scope.launch {
            loading = true
            try {
                put(fetch())
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e
            } finally {
                loading = false
            }
        }.also { job = it }
    }

    /** Stores a value the app already has, for example the answer to a change. */
    fun put(value: T) {
        data = value
        loaded = true
        error = null
        at = SystemClock.elapsedRealtime()
    }

    private companion object {
        const val FRESH_MS = 20_000
    }
}

/** A list loaded page by page. [fetch] receives how many items are already there. */
class Pager<T>(private val scope: CoroutineScope, private val key: (T) -> Any, private val fetch: suspend (offset: Int, limit: Int) -> List<T>) {
    val first: Query<List<T>> = Query(scope) { fetch(0, PAGE).also { more = emptyList(); ended = it.size < PAGE; moreError = null } }
    private var more by mutableStateOf<List<T>>(emptyList())
    var ended by mutableStateOf(true)
        private set
    var moreError by mutableStateOf<Throwable?>(null)
        private set
    private var job: Job? = null

    /** A page boundary can move while scrolling: the key drops what came twice. */
    val items: List<T> get() = (first.data.orEmpty() + more).distinctBy(key)

    fun loadMore() {
        if (ended || first.loading || job?.isActive == true) return
        val offset = first.data.orEmpty().size + more.size
        job = scope.launch {
            try {
                val page = fetch(offset, PAGE)
                // A refresh meanwhile started the list again.
                if (offset != first.data.orEmpty().size + more.size) return@launch
                more = more + page
                ended = page.size < PAGE
                moreError = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                moreError = e
            }
        }
    }

    companion object {
        const val PAGE = 30
    }
}

/** Every query of the signed-in account, by key. Dropped as a whole on sign-out. */
class Queries(private val scope: CoroutineScope) {
    private val all = HashMap<String, Any>()

    @Suppress("UNCHECKED_CAST")
    fun <T> query(key: String, fetch: suspend () -> T): Query<T> = all.getOrPut(key) { Query(scope, fetch) } as Query<T>

    @Suppress("UNCHECKED_CAST")
    fun <T> pager(key: String, id: (T) -> Any, fetch: suspend (Int, Int) -> List<T>): Pager<T> =
        all.getOrPut(key) { Pager(scope, id, fetch) } as Pager<T>

    /** Forgets the queries whose key starts with one of [prefixes]: they load again when a screen needs them. */
    fun drop(vararg prefixes: String) {
        all.keys.removeAll { key -> prefixes.any(key::startsWith) }
    }

    /** Reloads the queries whose key starts with [prefix], after a change that touches them. */
    fun invalidate(prefix: String) = all.filterKeys { it.startsWith(prefix) }.values.forEach {
        when (it) {
            is Query<*> -> if (it.loaded) it.refresh()
            is Pager<*> -> if (it.first.loaded) it.first.refresh()
        }
    }
}

/** Loads the query when it is shown and what it holds is old. */
@Composable
fun <T> Query<T>.keepFresh(): Query<T> {
    LaunchedEffect(this) { if (stale) refresh() }
    return this
}
