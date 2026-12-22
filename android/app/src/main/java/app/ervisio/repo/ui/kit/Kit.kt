package app.ervisio.repo.ui.kit

import androidx.compose.foundation.border
import androidx.compose.ui.draw.shadow
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type

/** Background of buttons and fields: the surface on a page, the page colour on a sheet. */
private val LocalControl = compositionLocalOf<Color?> { null }

private val control: Color
    @Composable get() = LocalControl.current ?: C.surface

private val vectors = HashMap<Pair<KitIcon, Float>, ImageVector>()

private fun vector(icon: KitIcon, stroke: Float) = vectors.getOrPut(icon to stroke) {
    ImageVector.Builder(icon.name, 24.dp, 24.dp, 24f, 24f).apply {
        icon.paths.split('|').forEach {
            addPath(
                PathParser().parsePathString(it).toNodes(),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = stroke,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }
    }.build()
}

/** An icon of the web kit. [label] only when no text beside it says the same. */
@Composable
fun Glyph(icon: KitIcon, tint: Color = C.ink3, size: Dp = 20.dp, label: String? = null, stroke: Float = 1.75f, modifier: Modifier = Modifier) =
    Icon(vector(icon, stroke), label, modifier.size(size), tint)

@Composable
fun IconButton(icon: KitIcon, label: String, tint: Color = C.ink2, onClick: () -> Unit) = Box(
    Modifier.size(48.dp).clip(RoundedCornerShape(14.dp)).clickable(role = Role.Button, onClick = onClick),
    Alignment.Center,
) { Glyph(icon, tint, 22.dp, label) }

@Composable
fun Heading(text: String, modifier: Modifier = Modifier) =
    Text(text, modifier.semantics { heading() }, color = C.ink, style = Type.heading)

@Composable
fun SectionLabel(text: String, trail: String = "", modifier: Modifier = Modifier, style: TextStyle = Type.small.copy(fontWeight = FontWeight.SemiBold, fontSize = 14.sp)) = Row(
    modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 8.dp).semantics(mergeDescendants = true) { heading() },
    Arrangement.SpaceBetween,
) {
    Text(text, Modifier.alignByBaseline(), C.ink, style = style)
    if (trail.isNotEmpty()) Text(trail, Modifier.alignByBaseline(), C.ink2, style = Type.small)
}

/** The label right above a field. */
@Composable
fun FieldLabel(text: String) = Text(text, Modifier.padding(start = 4.dp, top = 4.dp), C.ink, style = Type.small, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)

/** Container surface of the site: raised outside, page colour inside. */
@Composable
fun Card(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) = Column(
    modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(C.surface).padding(5.dp).clip(RoundedCornerShape(12.dp)).background(C.bg),
    content = content,
)

@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    sub: String = "",
    titleLines: Int = 1,
    titleStyle: TextStyle = Type.label,
    lead: (@Composable () -> Unit)? = null,
    trail: (@Composable () -> Unit)? = null,
    onClick: (() -> Unit)? = null,
) = Row(
    modifier.fillMaxWidth().then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier).heightIn(min = 48.dp).padding(horizontal = 12.dp, vertical = 8.dp),
    Arrangement.spacedBy(12.dp),
    Alignment.CenterVertically,
) {
    lead?.invoke()
    Column(Modifier.weight(1f)) {
        Text(title, color = C.ink, style = titleStyle, maxLines = titleLines, overflow = TextOverflow.Ellipsis)
        if (sub.isNotEmpty()) Text(sub, color = C.ink2, style = Type.small, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
    trail?.invoke()
}

@Composable
fun Trail(vararg lines: String) = Column(horizontalAlignment = Alignment.End) {
    lines.filter { it.isNotEmpty() }.forEach { Text(it, color = C.ink2, style = Type.small, textAlign = TextAlign.End, maxLines = 1) }
}

@Composable
fun Btn(
    text: String,
    modifier: Modifier = Modifier,
    icon: KitIcon? = null,
    primary: Boolean = false,
    danger: Boolean = false,
    drop: Boolean = false,
    enabled: Boolean = true,
    busy: Boolean = false,
    mono: Boolean = false,
    /** A picker among form fields: text on the left, arrow at the end. */
    field: Boolean = false,
    fill: Color = C.accFill,
    onClick: () -> Unit,
) {
    val fg = if (primary) C.onAccent else if (danger) C.err else C.ink
    Row(
        modifier.alpha(if (enabled) 1f else .5f).clip(RoundedCornerShape(12.dp)).background(if (primary) fill else control)
            .clickable(enabled && !busy, role = Role.Button, onClick = onClick).defaultMinSize(48.dp, 48.dp).padding(horizontal = 14.dp),
        Arrangement.spacedBy(8.dp, if (field) Alignment.Start else Alignment.CenterHorizontally),
        Alignment.CenterVertically,
    ) {
        if (busy) Spinner(18.dp, fg) else if (icon != null) Glyph(icon, if (primary || danger) fg else C.ink2, 18.dp)
        Text(text, Modifier.weight(1f, fill = field), fg, style = if (mono) Type.mono else Type.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (drop) Glyph(KitIcon.Down, C.ink2, 16.dp)
    }
}

/** A square button that only has an icon. */
@Composable
fun SquareBtn(icon: KitIcon, label: String, primary: Boolean = false, enabled: Boolean = true, onClick: () -> Unit) = Box(
    Modifier.alpha(if (enabled) 1f else .5f).size(48.dp).clip(RoundedCornerShape(12.dp)).background(if (primary) C.accFill else control)
        .clickable(enabled, role = Role.Button, onClick = onClick),
    Alignment.Center,
) { Glyph(icon, if (primary) C.onAccent else C.ink2, 20.dp, label) }

enum class Tone { Plain, Ok, Err, Warn, Accent, Merged }

@Composable
fun Tone.color() = when (this) {
    Tone.Plain -> C.ink2
    Tone.Ok -> C.ok
    Tone.Err -> C.err
    Tone.Warn -> C.warn
    Tone.Accent -> C.accent
    Tone.Merged -> C.hSvc
}

@Composable
private fun Tone.soft() = when (this) {
    Tone.Plain -> C.raise
    Tone.Ok -> C.okS
    Tone.Err -> C.errS
    Tone.Warn -> C.warnS
    Tone.Accent -> C.sel
    Tone.Merged -> C.hSvcS
}

@Composable
fun Chip(text: String, tone: Tone = Tone.Plain, icon: KitIcon? = null, modifier: Modifier = Modifier, mono: Boolean = false) = Row(
    modifier.clip(RoundedCornerShape(50)).background(tone.soft()).padding(horizontal = 10.dp, vertical = 4.dp),
    Arrangement.spacedBy(5.dp),
    Alignment.CenterVertically,
) {
    val ink = if (tone == Tone.Plain) C.ink else tone.color()
    if (icon != null) Glyph(icon, ink, 14.dp)
    Text(text, color = ink, style = if (mono) Type.mono else Type.small, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

/** Open, merged or closed: the filled pill the site uses for an issue or a pull request. */
@Composable
fun StatePill(text: String, icon: KitIcon, color: Color) = Row(
    Modifier.clip(RoundedCornerShape(50)).background(color).padding(horizontal = 11.dp, vertical = 5.dp),
    Arrangement.spacedBy(5.dp),
    Alignment.CenterVertically,
) {
    Glyph(icon, C.onState, 14.dp)
    Text(text, color = C.onState, style = Type.small, fontWeight = FontWeight.SemiBold, maxLines = 1)
}

@Composable
fun <T> Segments(options: List<Pair<T, String>>, selected: T, modifier: Modifier = Modifier, onSelect: (T) -> Unit) = Row(
    modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(control).padding(4.dp).selectableGroup(),
) {
    // As on the site the chosen one is on the page colour; on a sheet the track already is.
    val sheet = LocalControl.current != null
    options.forEach { (value, text) ->
        val on = value == selected
        val shape = RoundedCornerShape(9.dp)
        Box(
            Modifier.weight(1f).then(if (on) Modifier.shadow(1.dp, shape).background(if (sheet) C.raise else C.bg, shape).border(1.dp, C.line, shape) else Modifier).clip(shape)
                .selectable(on, role = Role.RadioButton) { onSelect(value) }.heightIn(min = 44.dp).padding(horizontal = 4.dp),
            Alignment.Center,
        ) { Text(text, color = if (on) C.ink else C.ink2, style = Type.label, fontSize = 14.sp, textAlign = TextAlign.Center, maxLines = 1, overflow = TextOverflow.Ellipsis) }
    }
}

@Composable
fun Field(
    value: String,
    onChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    minLines: Int = 1,
    options: KeyboardOptions = KeyboardOptions.Default,
    onDone: (() -> Unit)? = null,
    background: Color = control,
) = BasicTextField(
    value,
    onChange,
    modifier.fillMaxWidth().semantics { contentDescription = placeholder },
    singleLine = minLines == 1,
    minLines = minLines,
    maxLines = if (minLines == 1) 1 else 12,
    textStyle = Type.body.copy(color = C.ink, fontSize = 16.sp),
    cursorBrush = SolidColor(C.accent),
    keyboardOptions = options,
    keyboardActions = KeyboardActions(onAny = { onDone?.invoke() }),
    decorationBox = { inner ->
        Box(Modifier.clip(RoundedCornerShape(12.dp)).background(background).heightIn(min = 48.dp).padding(horizontal = 14.dp, vertical = 12.dp), Alignment.CenterStart) {
            if (value.isEmpty()) Text(placeholder, Modifier.align(if (minLines == 1) Alignment.CenterStart else Alignment.TopStart), C.ink2, style = Type.body, fontSize = 16.sp)
            inner()
        }
    },
)

@Composable
fun Spinner(size: Dp = 20.dp, color: Color = C.accent) = CircularProgressIndicator(Modifier.size(size), color, strokeWidth = 2.dp)

@Composable
fun EmptyState(icon: KitIcon, title: String, text: String, modifier: Modifier = Modifier, action: String? = null, onAction: () -> Unit = {}) = Column(
    modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 48.dp),
    Arrangement.spacedBy(8.dp),
    Alignment.CenterHorizontally,
) {
    Box(Modifier.size(56.dp).clip(RoundedCornerShape(16.dp)).background(C.sel), Alignment.Center) { Glyph(icon, C.accent, 26.dp) }
    Spacer(Modifier.height(4.dp))
    Text(title, color = C.ink, style = Type.title, textAlign = TextAlign.Center)
    Text(text, color = C.ink2, style = Type.body, textAlign = TextAlign.Center)
    if (action != null) {
        Spacer(Modifier.height(8.dp))
        Btn(action, primary = true, onClick = onAction)
    }
}

/** Rows in the shape of the list that is loading. */
@Composable
fun SkeletonRows(count: Int = 7) {
    val alpha by rememberInfiniteTransition("skeleton").animateFloat(.45f, 1f, infiniteRepeatable(tween(800, easing = LinearEasing), RepeatMode.Reverse), "alpha")
    Card {
        repeat(count) { i ->
            Row(Modifier.fillMaxWidth().height(52.dp).padding(horizontal = 12.dp).alpha(alpha), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                Box(Modifier.size(20.dp).clip(RoundedCornerShape(6.dp)).background(C.raise))
                Box(Modifier.weight(1f)) { Box(Modifier.fillMaxWidth(.4f + (i * 37 % 45) / 100f).height(12.dp).clip(RoundedCornerShape(6.dp)).background(C.raise)) }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Sheet(title: String, onClose: () -> Unit, content: @Composable ColumnScope.() -> Unit) = ModalBottomSheet(
    onClose,
    sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    shape = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp),
    containerColor = C.surface,
    contentColor = C.ink,
    scrimColor = Color(0xFF010409).copy(alpha = if (C.dark) .66f else .45f),
) {
    Column(Modifier.padding(horizontal = 14.dp).navigationBarsPadding().padding(bottom = 14.dp), Arrangement.spacedBy(10.dp)) {
        if (title.isNotEmpty()) Text(title, Modifier.padding(horizontal = 4.dp).semantics { heading() }, C.ink, style = Type.title, fontSize = 18.sp)
        CompositionLocalProvider(LocalControl provides C.bg) { content() }
    }
}

@Composable
fun Buttons(content: @Composable RowScope.() -> Unit) = Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp), Alignment.CenterVertically, content)

private val tints = listOf(0xFF1F6FEB, 0xFF8250DF, 0xFFBC4C00, 0xFF1A7F37, 0xFFBF3989, 0xFF0E7490).map { Color(it) }

/** The project's or person's picture, or its initials on a colour that stays the same for that name. */
@Composable
fun Avatar(name: String, url: String, size: Dp = 34.dp, round: Boolean = false) {
    val shape = if (round) RoundedCornerShape(50) else RoundedCornerShape(size * .3f)
    val image = rememberRemoteImage(url)
    Box(Modifier.size(size).clip(shape).background(if (image != null) C.raise else tints[Math.floorMod(name.hashCode(), tints.size)]), Alignment.Center) {
        if (image != null) {
            Image(image, null, Modifier.size(size), contentScale = androidx.compose.ui.layout.ContentScale.Crop)
        } else {
            Text(initials(name), color = Color.White, fontSize = (size.value * .38f).sp, style = Type.label, lineHeight = (size.value * .5f).sp, fontWeight = FontWeight.SemiBold)
        }
    }
}

private fun initials(name: String): String {
    val capitals = name.filter { it.isUpperCase() }
    val words = name.split('-', '_', '.', ' ').filter { it.isNotEmpty() }
    return when {
        capitals.length >= 2 -> capitals.take(2)
        words.size >= 2 -> "${words[0][0]}${words[1][0]}"
        else -> name.take(2)
    }.uppercase()
}
