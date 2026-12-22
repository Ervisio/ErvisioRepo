package app.ervisio.repo.ui.kit

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.ervisio.repo.R
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.JetBrainsMono
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Palette
import app.ervisio.repo.ui.theme.Type

/** The Markdown people write in READMEs, issues and release notes. HTML tags are dropped, their text and pictures stay. */
private sealed interface Block {
    class Head(val level: Int, val text: String) : Block
    class Para(val text: String) : Block
    class Code(val text: String) : Block
    class Quote(val blocks: List<Block>) : Block
    class Item(val depth: Int, val mark: String, val done: Boolean?, val text: String) : Block
    class Table(val rows: List<List<String>>) : Block
    class Picture(val url: String, val alt: String) : Block
    data object Rule : Block
}

private val HEAD = Regex("""^(#{1,6})\s+(.*?)\s*#*$""")
private val ITEM = Regex("""^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$""")
private val TASK = Regex("""^\[([ xX])]\s+(.*)$""")
private val RULE = Regex("""^\s*([-*_])(\s*\1){2,}\s*$""")
private val DIVIDER = Regex("""^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$""")
private val FENCE = Regex("""^\s*(`{3,}|~{3,})""")
private val PICTURE = Regex("""!\[([^\]]*)]\(\s*<?([^)\s>]+)>?[^)]*\)|<img\b[^>]*?\bsrc=["']([^"']+)["'][^>]*>""", RegexOption.IGNORE_CASE)
private val COMMENT = Regex("""<!--.*?-->""", RegexOption.DOT_MATCHES_ALL)
private val TAG = Regex("""</?[a-zA-Z][^>\n]*>""")
private val INLINE = Regex(
    """(?<code>`+)(?<ct>.+?)\k<code>|\[(?<lt>(?:[^\[\]]|\[[^\]]*])*)]\(\s*<?(?<lu>[^)\s>]+)>?[^)]*\)|<(?<au>https?://[^>\s]+)>|(?<bu>https?://[^\s<>)\]]+[^\s<>)\].,;:!?'"])|\*\*(?<b1>.+?)\*\*|__(?<b2>.+?)__|~~(?<st>.+?)~~|\*(?<i1>[^*\s](?:[^*]*[^*\s])?)\*|(?<![\w])_(?<i2>[^_\s](?:[^_]*[^_\s])?)_(?![\w])|\\(?<es>[\\`*_{}\[\]()#+\-.!|>~])""",
)

private fun parse(source: String): List<Block> {
    val lines = COMMENT.replace(source, "").replace("\r\n", "\n").replace("\t", "    ").lines()
    val out = ArrayList<Block>()
    val para = ArrayList<String>()
    fun flush() {
        if (para.isEmpty()) return
        val text = para.joinToString("\n")
        para.clear()
        PICTURE.findAll(text).forEach { m -> out += Block.Picture(m.groupValues[2].ifEmpty { m.groupValues[3] }, m.groupValues[1]) }
        val rest = TAG.replace(PICTURE.replace(text, "").replace(Regex("""\[\s*]\([^)]*\)"""), ""), "").lines()
            .joinToString(" ") { if (it.endsWith("  ") || it.endsWith("\\")) it.trimEnd(' ', '\\') + "\n" else it.trim() }.trim()
        if (rest.isNotEmpty()) out += Block.Para(rest)
    }
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val fence = FENCE.find(line)?.groupValues?.get(1)
        val head = HEAD.matchEntire(line)
        val item = ITEM.matchEntire(line)
        when {
            fence != null -> {
                flush()
                val body = ArrayList<String>()
                val indent = line.indexOfFirst { it != ' ' }
                while (++i < lines.size && !lines[i].trim().startsWith(fence)) body += lines[i].let { if (it.take(indent).isBlank()) it.drop(indent) else it }
                out += Block.Code(body.joinToString("\n"))
            }
            line.isBlank() -> flush()
            head != null -> { flush(); out += Block.Head(head.groupValues[1].length, TAG.replace(head.groupValues[2], "")) }
            RULE.matches(line) -> { flush(); out += Block.Rule }
            line.trimStart().startsWith(">") -> {
                flush()
                val body = ArrayList<String>()
                while (i < lines.size && lines[i].trimStart().startsWith(">")) body += lines[i++].trimStart().drop(1).removePrefix(" ")
                out += Block.Quote(parse(body.joinToString("\n")))
                continue
            }
            '|' in line && i + 1 < lines.size && '-' in lines[i + 1] && '|' in lines[i + 1] && DIVIDER.matches(lines[i + 1]) -> {
                flush()
                val rows = arrayListOf(cells(line))
                i += 2
                while (i < lines.size && '|' in lines[i]) rows += cells(lines[i++])
                out += Block.Table(rows)
                continue
            }
            item != null -> {
                flush()
                var text = item.groupValues[3]
                // Lines wrapped under the item belong to it.
                while (i + 1 < lines.size && lines[i + 1].startsWith("  ") && lines[i + 1].isNotBlank() && ITEM.matchEntire(lines[i + 1]) == null && FENCE.find(lines[i + 1]) == null) text += " " + lines[++i].trim()
                val task = TASK.matchEntire(text)
                val mark = item.groupValues[2].let { if (it[0].isDigit()) it.dropLast(1) + "." else "•" }
                out += Block.Item((item.groupValues[1].length / 2).coerceAtMost(4), mark, task?.let { it.groupValues[1] != " " }, TAG.replace(PICTURE.replace(task?.groupValues?.get(2) ?: text, ""), ""))
            }
            else -> para += line
        }
        i++
    }
    flush()
    return out
}

private fun cells(line: String) = line.trim().removePrefix("|").removeSuffix("|").split(Regex("""(?<!\\)\|""")).map { TAG.replace(it, " ").replace("\\|", "|").trim() }

private val ENTITIES = mapOf("&nbsp;" to " ", "&lt;" to "<", "&gt;" to ">", "&quot;" to "\"", "&#39;" to "'", "&amp;" to "&")

private fun AnnotatedString.Builder.inline(source: String, p: Palette, open: (String) -> Unit) {
    var at = 0
    for (m in INLINE.findAll(source)) {
        append(source.substring(at, m.range.first))
        at = m.range.last + 1
        val group = { name: String -> m.groups[name]?.value }
        fun link(url: String, body: AnnotatedString.Builder.() -> Unit) {
            withLink(LinkAnnotation.Clickable(url, TextLinkStyles(SpanStyle(p.accent, textDecoration = TextDecoration.Underline))) { open(url) }) { body() }
        }
        when {
            group("ct") != null -> withStyle(SpanStyle(fontFamily = JetBrainsMono, fontSize = 13.sp, background = p.raise)) { append(group("ct")!!.trim()) }
            group("lu") != null -> link(group("lu")!!) { inline(PICTURE.replace(group("lt").orEmpty(), ""), p) {} }
            group("au") != null || group("bu") != null -> (group("au") ?: group("bu"))!!.let { link(it) { append(it) } }
            group("b1") != null || group("b2") != null -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { inline((group("b1") ?: group("b2"))!!, p, open) }
            group("st") != null -> withStyle(SpanStyle(textDecoration = TextDecoration.LineThrough)) { inline(group("st")!!, p, open) }
            group("i1") != null || group("i2") != null -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) { inline((group("i1") ?: group("i2"))!!, p, open) }
            group("es") != null -> append(group("es")!!)
        }
    }
    append(source.substring(at))
}

/**
 * [resolve] turns a relative picture address into one that can be loaded, [open] handles a tapped link
 * (absolute links go to the browser when it returns false).
 */
@Composable
fun Markdown(source: String, modifier: Modifier = Modifier, resolve: (String) -> String = { it }, open: (String) -> Boolean = { false }) {
    val blocks = remember(source) { parse(ENTITIES.entries.fold(source) { text, (from, to) -> text.replace(from, to) }) }
    val context = LocalContext.current
    SelectionContainer(modifier) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) { Blocks(blocks, resolve) { if (!open(it)) context.browse(it) } }
    }
}

@Composable
private fun Blocks(blocks: List<Block>, resolve: (String) -> String, open: (String) -> Unit): Unit = blocks.forEach { b ->
    when (b) {
        is Block.Head -> Inline(b.text, Type.title.copy(fontSize = listOf(24, 20, 17, 16, 15, 15)[b.level - 1].sp, lineHeight = listOf(30, 26, 23, 22, 21, 21)[b.level - 1].sp), open, Modifier.padding(top = 6.dp).semantics { heading() })
        is Block.Para -> Inline(b.text, Type.body, open)
        is Block.Code -> CodeBlock(b.text)
        is Block.Rule -> Box(Modifier.fillMaxWidth().height(1.dp).background(C.line))
        is Block.Picture -> Picture(resolve(b.url), b.alt)
        is Block.Table -> Table(b.rows, open)
        is Block.Quote -> Row(Modifier.height(IntrinsicSize.Min), Arrangement.spacedBy(12.dp)) {
            Box(Modifier.width(3.dp).fillMaxHeight().clip(RoundedCornerShape(50)).background(C.line))
            Column(Modifier.weight(1f), Arrangement.spacedBy(8.dp)) { Blocks(b.blocks, resolve, open) }
        }
        is Block.Item -> Row(Modifier.padding(start = (b.depth * 18).dp), Arrangement.spacedBy(8.dp)) {
            if (b.done != null) {
                val label = stringResource(if (b.done) R.string.todo_done else R.string.todo_open)
                Box(
                    Modifier.padding(top = 2.dp).size(17.dp).clip(RoundedCornerShape(5.dp)).background(if (b.done) C.accFill else C.raise),
                    Alignment.Center,
                ) { Glyph(KitIcon.Check, if (b.done) C.onAccent else C.raise, 12.dp, label, 3f) }
            } else {
                Text(b.mark, Modifier.widthIn(min = 12.dp), C.ink2, style = Type.body)
            }
            Inline(b.text, Type.body, open, Modifier.weight(1f))
        }
    }
}

@Composable
private fun Inline(text: String, style: TextStyle, open: (String) -> Unit, modifier: Modifier = Modifier) {
    val p = C
    Text(remember(text, p) { buildAnnotatedString { inline(text, p, open) } }, modifier, p.ink, style = style)
}

@Composable
private fun CodeBlock(text: String) {
    val context = LocalContext.current
    Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(C.surface)) {
        Box(Modifier.horizontalScroll(rememberScrollState()).padding(start = 14.dp, top = 14.dp, bottom = 14.dp, end = 52.dp)) { Text(text, color = C.ink, style = Type.mono, softWrap = false) }
        Box(Modifier.align(Alignment.TopEnd).clip(RoundedCornerShape(14.dp)).background(C.surface)) {
            IconButton(KitIcon.Copy, stringResource(R.string.copy)) { context.copy(text) }
        }
    }
}

@Composable
private fun Picture(url: String, alt: String) {
    val image = rememberRemoteImage(url)
    // Badges are SVG: Android cannot draw them, their text stands in.
    if (image == null) {
        if (alt.isNotBlank()) Text(alt, color = C.ink2, style = Type.small)
        return
    }
    Image(image, alt.ifBlank { null }, Modifier.widthIn(max = (image.width / 1.5f).dp).fillMaxWidth().clip(RoundedCornerShape(12.dp)), contentScale = androidx.compose.ui.layout.ContentScale.FillWidth)
}

@Composable
private fun Table(rows: List<List<String>>, open: (String) -> Unit) = Column(
    Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(C.surface).horizontalScroll(rememberScrollState()).width(IntrinsicSize.Max).padding(horizontal = 12.dp, vertical = 6.dp),
) {
    // Column widths follow the longest cell, within reason.
    val widths = List(rows.maxOf { it.size }) { c -> (rows.maxOf { it.getOrElse(c) { "" }.length } * 7.5f + 14).coerceIn(48f, 230f).dp }
    rows.forEachIndexed { i, row ->
        if (i > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(C.line))
        Row(Modifier.padding(vertical = 8.dp)) {
            widths.forEachIndexed { c, w ->
                Inline(row.getOrElse(c) { "" }, if (i == 0) Type.small.copy(fontWeight = FontWeight.SemiBold) else Type.small, open, Modifier.width(w).padding(end = 12.dp))
            }
        }
    }
}
