package app.ervisio.repo.ui.kit

import androidx.compose.ui.unit.sp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.ervisio.repo.R
import app.ervisio.repo.data.Diff
import app.ervisio.repo.data.DiffLine
import app.ervisio.repo.data.FileDiff
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Palette
import app.ervisio.repo.ui.theme.Type
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private const val MAX_LINE = 2000

private val KEYWORDS = (
    "abstract as async await base break case catch chan class const constructor continue data def default defer del delete do elif else enum except export extends extern " +
        "false final finally fn for from func fun function go goto if impl implements import in inline interface internal is let local loop match mod module mut namespace new nil none None " +
        "not null object of open operator or and override package pass private protected pub public raise range readonly return sealed select self static struct super suspend switch template " +
        "then this throw throws trait true True False try type typedef typeof union unless unsafe until use using val var virtual void when where while with yield end select from insert update create table"
    ).split(' ').toSet()

private val HASH = setOf("py", "sh", "bash", "yml", "yaml", "toml", "rb", "pl", "conf", "ini", "cmake", "ps1", "make", "mk", "dockerfile", "makefile", "gitignore", "env", "properties")
private val PLAIN = setOf("md", "txt", "log", "csv", "svg", "lock")

private val WORD = Regex("""[A-Za-z_$][\w$]*""")
private val NUMBER = Regex("""\b(?:0x[0-9a-fA-F_]+|\d[\d_]*(?:\.\d+)?)""")
private val STRING = Regex(""""(?:\\.|[^"\\])*"?|'(?:\\.|[^'\\])*'?|`(?:\\.|[^`\\])*`?""")

/** Colours keywords, calls, strings, numbers and comments: enough to read, the same for every language. */
internal class Highlighter(path: String, private val p: Palette) {
    private val name = path.substringAfterLast('/').lowercase()
    private val kind = name.substringAfterLast('.', name)
    private val hash = kind in HASH
    private val dash = kind == "sql" || kind == "lua"
    val plain = kind in PLAIN

    /** Paints one line. Takes and returns whether a block comment is open. */
    fun scan(line: String, inComment: Boolean, paint: (from: Int, to: Int, color: Color) -> Unit): Boolean {
        var comment = inComment
        var i = 0
        while (i < line.length) {
            if (comment) {
                val end = line.indexOf("*/", i)
                paint(i, if (end < 0) line.length else end + 2, p.synCom)
                if (end < 0) return true
                comment = false
                i = end + 2
                continue
            }
            val c = line[i]
            when {
                !hash && line.startsWith("//", i) || hash && c == '#' || dash && line.startsWith("--", i) -> { paint(i, line.length, p.synCom); return false }
                !hash && line.startsWith("/*", i) -> comment = true
                c == '"' || c == '\'' || c == '`' -> {
                    val end = STRING.matchAt(line, i)!!.range.last + 1
                    paint(i, end, p.synStr)
                    i = end
                }
                c.isLetter() || c == '_' || c == '$' -> {
                    val end = (WORD.matchAt(line, i)?.range?.last ?: i) + 1
                    when {
                        line.substring(i, end) in KEYWORDS -> paint(i, end, p.synKw)
                        line.getOrNull(end) == '(' -> paint(i, end, p.synFn)
                    }
                    i = end
                }
                c.isDigit() -> {
                    val end = (NUMBER.matchAt(line, i)?.range?.last ?: i) + 1
                    paint(i, end, p.synNum)
                    i = end
                }
                else -> i++
            }
        }
        return comment
    }
}

private fun highlight(text: String, path: String, p: Palette): List<AnnotatedString> {
    val lines = text.removeSuffix("\n").split('\n').map { it.removeSuffix("\r").take(MAX_LINE).replace("\t", "    ") }
    val highlighter = Highlighter(path, p)
    if (highlighter.plain) return lines.map(::AnnotatedString)
    var comment = false
    return lines.map { line ->
        buildAnnotatedString {
            append(line)
            comment = highlighter.scan(line, comment) { from, to, color -> addStyle(SpanStyle(color), from, to) }
        }
    }
}

/** A whole file with line numbers; it scrolls both ways and only draws what is on screen. */
@Composable
fun CodeView(text: String, path: String, line: Int, modifier: Modifier = Modifier) {
    val p = C
    val lines by produceState<List<AnnotatedString>?>(null, text, path, p) { value = withContext(Dispatchers.Default) { highlight(text, path, p) } }
    val shown = lines
    if (shown == null) {
        SkeletonRows()
        return
    }
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val advance = remember(density) { measurer.measure("0".repeat(100), Type.mono).size.width / 100f }
    val gutter = with(density) { (advance * (shown.size.toString().length + 1)).toDp() } + 14.dp
    val width = with(density) { (advance * (shown.maxOfOrNull { it.length } ?: 0)).toDp() } + gutter + 28.dp
    val state = rememberLazyListState((line - 4).coerceAtLeast(0))
    BoxWithConstraints(modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(C.bg)) {
        LazyColumn(Modifier.horizontalScroll(rememberScrollState()).width(maxOf(width, maxWidth)).fillMaxHeight(), state, PaddingValues(vertical = 10.dp)) {
            itemsIndexed(shown) { i, code ->
                Row(Modifier.fillMaxWidth().background(if (i + 1 == line) C.sel else Color.Transparent)) {
                    Text("${i + 1}", Modifier.width(gutter).padding(end = 10.dp), C.ink3, style = Type.mono, textAlign = TextAlign.End, softWrap = false)
                    Text(code, color = C.ink, style = Type.mono, softWrap = false)
                }
            }
        }
    }
}

private val FileDiff.path get() = newPath.ifEmpty { oldPath }

/** The files of a diff, each folding under its own header. [folded] holds the ones whose state was flipped. */
fun LazyListScope.diff(diff: Diff, flipped: Set<String>, onFlip: (String) -> Unit) {
    if (diff.truncated) item { Text(stringResource(R.string.diff_truncated), Modifier.padding(4.dp), C.ink2, style = Type.small) }
    diff.files.forEach { file ->
        // Big files start folded, so the list of files stays readable.
        val big = diff.files.size > 30 || file.additions + file.deletions > 300
        val open = big == (file.path in flipped)
        item(key = "file:${file.path}", contentType = "file") {
            Row(
                Modifier.padding(top = 10.dp).fillMaxWidth().clip(if (open) RoundedCornerShape(topStart = 14.dp, topEnd = 14.dp) else RoundedCornerShape(14.dp)).background(C.surface)
                    .clickable(onClickLabel = stringResource(if (open) R.string.collapse else R.string.expand)) { onFlip(file.path) }.heightIn(min = 48.dp).padding(horizontal = 12.dp, vertical = 8.dp),
                Arrangement.spacedBy(10.dp),
                Alignment.CenterVertically,
            ) {
                Glyph(if (open) KitIcon.Down else KitIcon.Right, C.ink3, 16.dp)
                Column(Modifier.weight(1f)) {
                    Text(file.path, color = C.ink, style = Type.mono, maxLines = 2, overflow = TextOverflow.StartEllipsis)
                    if (file.status == "renamed") Text(stringResource(R.string.diff_renamed, file.oldPath), color = C.ink2, style = Type.small, maxLines = 1, overflow = TextOverflow.StartEllipsis)
                }
                Text("+${file.additions}", color = C.ok, style = Type.mono)
                Text("−${file.deletions}", color = C.err, style = Type.mono)
            }
        }
        if (!open) return@forEach
        if (file.binary || file.hunks.isEmpty()) {
            item(contentType = "note") { Note(stringResource(if (file.binary) R.string.diff_binary else R.string.diff_empty)) }
        }
        file.hunks.forEach { hunk ->
            item(contentType = "hunk") { Text(hunk.header, Modifier.fillMaxWidth().background(C.sel).padding(horizontal = 12.dp, vertical = 5.dp), C.ink2, style = Type.mono) }
            items(hunk.lines, contentType = { "line" }) { DiffRow(it) }
        }
        if (file.truncated) item(contentType = "note") { Note(stringResource(R.string.diff_truncated)) }
        item(contentType = "end") { Spacer(Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(bottomStart = 14.dp, bottomEnd = 14.dp)).background(C.surface)) }
    }
}

@Composable
private fun Note(text: String) = Text(text, Modifier.fillMaxWidth().background(C.surface).padding(12.dp), C.ink2, style = Type.small)

@Composable
private fun DiffRow(line: DiffLine) {
    val (mark, tint, soft) = when (line.type) {
        "add" -> Triple("+", C.ok, C.okS)
        "delete" -> Triple("−", C.err, C.errS)
        else -> Triple(" ", C.ink3, Color.Transparent)
    }
    Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min).background(C.surface).background(soft)) {
        Text("${if (line.type == "delete") line.oldLine else line.newLine}".takeIf { line.type != "no-newline" }.orEmpty(), Modifier.width(44.dp).padding(end = 8.dp), C.ink3, style = Type.mono, textAlign = TextAlign.End, softWrap = false)
        Text(mark, Modifier.width(14.dp), tint, style = Type.mono)
        Text(line.text.take(MAX_LINE).replace("\t", "    "), Modifier.weight(1f).padding(end = 10.dp), C.ink, style = Type.mono)
    }
}

@Composable
fun DiffSummary(diff: Diff) = Row(Modifier.padding(horizontal = 4.dp, vertical = 8.dp), Arrangement.spacedBy(8.dp)) {
    Text(pluralStringResource(R.plurals.files_changed, diff.files.size, diff.files.size), Modifier.alignByBaseline(), C.ink, style = Type.small, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
    Text("+${diff.additions}", Modifier.alignByBaseline(), C.ok, style = Type.mono)
    Text("−${diff.deletions}", Modifier.alignByBaseline(), C.err, style = Type.mono)
}
