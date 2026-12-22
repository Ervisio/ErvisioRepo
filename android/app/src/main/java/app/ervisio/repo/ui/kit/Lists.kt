package app.ervisio.repo.ui.kit

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import app.ervisio.repo.R
import app.ervisio.repo.data.Pager
import app.ervisio.repo.data.Query
import app.ervisio.repo.data.keepFresh
import app.ervisio.repo.describe
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon

/** A scrolling page fed by [queries]: pull to refresh reloads them all. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Page(vararg queries: Query<*>, state: LazyListState = rememberLazyListState(), content: LazyListScope.() -> Unit) {
    queries.forEach { it.keepFresh() }
    var pulled by remember { mutableStateOf(false) }
    val loading = queries.any { it.loading }
    LaunchedEffect(loading) { if (!loading) pulled = false }
    val pull = rememberPullToRefreshState()
    PullToRefreshBox(
        pulled && loading,
        { pulled = true; queries.forEach { it.refresh() } },
        Modifier.fillMaxSize(),
        pull,
        indicator = { PullToRefreshDefaults.Indicator(pull, pulled && loading, Modifier.align(Alignment.TopCenter), containerColor = C.raise, color = C.accent) },
    ) {
        LazyColumn(Modifier.fillMaxSize(), state, PaddingValues(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 20.dp), content = content)
    }
}

fun LazyListScope.gap(size: Int = 14) = item { Spacer(Modifier.height(size.dp)) }

/** Rows inside one card, still lazy: each row draws its own slice of the card. */
fun <T> LazyListScope.cardItems(items: List<T>, key: ((T) -> Any)? = null, header: (@Composable () -> Unit)? = null, row: @Composable LazyItemScope.(T) -> Unit) {
    if (header != null) {
        item(contentType = "header") {
            Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp)).background(C.surface)) { header() }
        }
    }
    itemsIndexed(items, key = key?.let { k -> { _, item -> k(item) } }, contentType = { _, _ -> "row" }) { i, item ->
        val top = i == 0
        val end = i == items.lastIndex
        val outerTop = if (top && header == null) 16.dp else 0.dp
        val outerEnd = if (end) 16.dp else 0.dp
        val innerTop = if (top) 12.dp else 0.dp
        val innerEnd = if (end) 12.dp else 0.dp
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(outerTop, outerTop, outerEnd, outerEnd)).background(C.surface)
                .padding(start = 5.dp, end = 5.dp, top = if (top && header == null) 5.dp else 0.dp, bottom = if (end) 5.dp else 0.dp)
                .clip(RoundedCornerShape(innerTop, innerTop, innerEnd, innerEnd)).background(C.bg),
        ) { row(item) }
    }
}

/** Shows what a query holds, its loading shape or its error. */
fun <T> LazyListScope.loaded(query: Query<T>, content: LazyListScope.(T) -> Unit) {
    val error = query.error
    @Suppress("UNCHECKED_CAST")
    when {
        query.loaded -> content(query.data as T)
        error != null -> item { ErrorState(error) { query.refresh() } }
        else -> item { SkeletonRows() }
    }
}

/** A paged list in a card; [empty] when there is nothing. */
fun <T> LazyListScope.paged(
    pager: Pager<T>,
    key: (T) -> Any,
    header: (@Composable () -> Unit)? = null,
    empty: @Composable () -> Unit,
    row: @Composable LazyItemScope.(T) -> Unit,
) = loaded(pager.first) {
    val items = pager.items
    if (items.isEmpty()) {
        item { empty() }
        return@loaded
    }
    cardItems(items, key, header, row)
    if (!pager.ended) {
        item(contentType = "more") {
            val failed = pager.moreError
            LaunchedEffect(items.size) { if (failed == null) pager.loadMore() }
            Box(Modifier.fillMaxWidth().padding(16.dp), Alignment.Center) {
                if (failed != null) Btn(stringResource(R.string.retry)) { pager.loadMore() } else Spinner()
            }
        }
    }
}

@Composable
fun ErrorState(error: Throwable, onRetry: () -> Unit) =
    EmptyState(KitIcon.Alert, stringResource(R.string.error_title), error.describe(LocalContext.current), action = stringResource(R.string.retry), onAction = onRetry)
