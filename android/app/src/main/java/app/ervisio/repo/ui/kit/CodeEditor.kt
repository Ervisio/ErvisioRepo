package app.ervisio.repo.ui.kit

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Rect
import android.os.Build
import android.text.Editable
import android.text.InputType
import android.text.Spanned
import android.text.TextUtils
import android.text.TextWatcher
import android.text.style.ForegroundColorSpan
import android.text.style.TabStopSpan
import android.util.TypedValue
import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.ScrollView
import androidx.compose.ui.graphics.toArgb
import app.ervisio.repo.R
import app.ervisio.repo.ui.theme.Palette
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * A text editor for code. It is a platform view: EditText only lays out again the lines that change, so a file of
 * thousands of lines stays quick to type in, and it brings undo, selection and paste. Long lines wrap.
 */
@SuppressLint("ViewConstructor")
class CodeEditor(context: Context, text: String, path: String, private val palette: Palette, label: String, private val onEdit: () -> Unit) : ScrollView(context) {
    private class CodeColour(color: Int) : ForegroundColorSpan(color)

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val highlighter = Highlighter(path, palette)
    private val field = Field(context)
    private var ready = false

    /** Start of every line of the text. */
    private var starts = intArrayOf(0)

    /** Colours of the whole text as from, to, colour; empty while they are worked out after an edit. */
    private var tokens = IntArray(0)
    private var painted = 0..-1
    private var painting: Job? = null

    /** What the Tab key writes: the indentation the file already uses. */
    private val indent = when {
        Regex("^\t", RegexOption.MULTILINE).containsMatchIn(text) || path.endsWith(".go") -> "\t"
        else -> Regex("^( {2,8})\\S", RegexOption.MULTILINE).findAll(text).take(200).minOfOrNull { it.groupValues[1].length }?.let { " ".repeat(if (it >= 4) 4 else 2) } ?: "    "
    }

    val text get() = field.text.toString()
    val selection get() = field.selectionEnd.coerceAtLeast(0)

    init {
        // The text can be larger than what Android accepts in a saved state: the draft keeps it.
        isSaveEnabled = false
        isFillViewport = true
        isVerticalScrollBarEnabled = true
        field.contentDescription = label
        addView(field, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT))
        show(text)
        ready = true
    }

    /** Replaces the whole text without telling it as an edit. */
    fun show(text: String) {
        ready = false
        field.setText(text)
        val tab = (field.paint.measureText("0") * 4)
        // Without stops of its own a tab is a few pixels wide.
        for (i in 1..24) field.text.setSpan(TabStopSpan.Standard((tab * i).toInt()), 0, field.text.length, Spanned.SPAN_INCLUSIVE_INCLUSIVE)
        changed()
        ready = true
    }

    /** Puts the cursor at [offset] and scrolls to it. */
    fun moveTo(offset: Int) = field.post {
        field.setSelection(offset.coerceIn(0, field.length()))
        field.bringPointIntoView(field.selectionEnd)
    }

    fun lineStart(line: Int) = starts[(line - 1).coerceIn(starts.indices)]

    /** Writes [text] at the cursor, from the row of keys over the keyboard. */
    fun type(text: String) {
        val from = minOf(field.selectionStart, field.selectionEnd).coerceAtLeast(0)
        val to = maxOf(field.selectionStart, field.selectionEnd).coerceAtLeast(0)
        field.text.replace(from, to, if (text == "\t") indent else text)
    }

    fun undo() = field.onTextContextMenuItem(android.R.id.undo)
    fun redo() = field.onTextContextMenuItem(android.R.id.redo)

    fun hideKeyboard() {
        context.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(windowToken, 0)
    }

    fun close() = scope.cancel()

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        // The keyboard has just taken half of the page: keep the cursor in sight.
        if (h < oldh && field.isFocused) post { field.bringPointIntoView(field.selectionEnd) }
        post(::paint)
    }

    override fun onScrollChanged(l: Int, t: Int, oldl: Int, oldt: Int) {
        super.onScrollChanged(l, t, oldl, oldt)
        field.follow()
        paint()
    }

    private fun changed() {
        // Read at once: asking an Editable for one character at a time is slow on a long file.
        val text = CharArray(field.length()).also { TextUtils.getChars(field.text, 0, it.size, it, 0) }
        val found = IntArray(text.count { it == '\n' } + 1)
        var n = 1
        for (i in text.indices) if (text[i] == '\n') found[n++] = i + 1
        starts = found
        field.fitGutter(found.size)
        if (highlighter.plain) return
        painting?.cancel()
        painting = scope.launch {
            if (ready) delay(HIGHLIGHT_AFTER_MS)
            val copy = String(text)
            tokens = withContext(Dispatchers.Default) { colours(copy) { ensureActive() } }
            painted = 0..-1
            paint()
        }
    }

    private fun colours(text: String, alive: () -> Unit): IntArray {
        var out = IntArray(4096)
        var n = 0
        var comment = false
        var start = 0
        while (start <= text.length) {
            alive()
            val end = text.indexOf('\n', start).let { if (it < 0) text.length else it }
            // A line longer than this is generated code: nobody reads its colours.
            if (end - start < MAX_LINE) {
                comment = highlighter.scan(text.substring(start, end), comment) { from, to, color ->
                    if (n + 3 > out.size) out = out.copyOf(out.size * 2)
                    out[n++] = start + from
                    out[n++] = start + to
                    out[n++] = color.toArgb()
                }
            }
            start = end + 1
        }
        return out.copyOf(n)
    }

    /** Colours the lines around the visible ones: thousands of spans at once would slow the typing down. */
    private fun paint() {
        val layout = field.layout ?: return
        val text = field.text
        if (tokens.isEmpty() || painting?.isActive == true && painted.isEmpty().not() || height == 0) return
        val top = scrollY - field.paddingTop
        val first = layout.getLineStart(layout.getLineForVertical(top.coerceAtLeast(0)))
        val last = layout.getLineEnd(layout.getLineForVertical((top + height).coerceAtLeast(0)))
        if (first >= painted.first && last <= painted.last) return
        val from = layout.getLineStart(layout.getLineForVertical((top - height).coerceAtLeast(0)))
        val to = layout.getLineEnd(layout.getLineForVertical((top + 2 * height).coerceAtLeast(0)))
        text.getSpans(0, text.length, CodeColour::class.java).forEach(text::removeSpan)
        // The tokens are in order: find the first that ends after the window starts.
        var low = 0
        var high = tokens.size / 3
        while (low < high) {
            val middle = (low + high) / 2
            if (tokens[middle * 3 + 1] <= from) low = middle + 1 else high = middle
        }
        var i = low * 3
        while (i < tokens.size && tokens[i] < to) {
            if (tokens[i + 1] <= text.length) text.setSpan(CodeColour(tokens[i + 2]), tokens[i], tokens[i + 1], Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            i += 3
        }
        painted = from..to
    }

    @SuppressLint("AppCompatCustomView", "ViewConstructor")
    private inner class Field(context: Context) : EditText(context) {
        private val numbers = Paint(Paint.ANTI_ALIAS_FLAG)
        private val visible = Rect()
        private val drawn = Rect()
        private val scrolled get() = this@CodeEditor.scrollY
        private var digits = 0
        private val dp = resources.displayMetrics.density

        init {
            isSaveEnabled = false
            background = null
            gravity = android.view.Gravity.TOP
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            // What is typed here may be private: keyboards are asked not to learn from it.
            imeOptions = EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
            importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
            typeface = resources.getFont(R.font.jetbrains_mono_400)
            fontFeatureSettings = "liga 0, calt 0"
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
            setLineSpacing(3 * dp, 1f)
            includeFontPadding = false
            if (Build.VERSION.SDK_INT >= 28) isFallbackLineSpacing = false
            setTextColor(palette.ink.toArgb())
            highlightColor = palette.accent.copy(alpha = .3f).toArgb()
            if (Build.VERSION.SDK_INT >= 29) {
                textCursorDrawable?.mutate()?.let { it.setTint(palette.accent.toArgb()); textCursorDrawable = it }
                textSelectHandle?.mutate()?.let { it.setTint(palette.accent.toArgb()); setTextSelectHandle(it) }
                textSelectHandleLeft?.mutate()?.let { it.setTint(palette.accent.toArgb()); setTextSelectHandleLeft(it) }
                textSelectHandleRight?.mutate()?.let { it.setTint(palette.accent.toArgb()); setTextSelectHandleRight(it) }
            }
            numbers.typeface = typeface
            numbers.textSize = textSize * .9f
            numbers.color = palette.ink3.toArgb()
            numbers.textAlign = Paint.Align.RIGHT
            addTextChangedListener(object : TextWatcher {
                private var breakAt = -1
                override fun beforeTextChanged(s: CharSequence, start: Int, count: Int, after: Int) = Unit

                override fun onTextChanged(s: CharSequence, start: Int, before: Int, count: Int) {
                    breakAt = if (ready && before == 0 && count == 1 && s[start] == '\n' && selectionEnd == start + 1) start else -1
                }

                override fun afterTextChanged(s: Editable) {
                    if (!ready) return
                    val at = breakAt
                    breakAt = -1
                    if (at >= 0) {
                        // A new line starts where the one before it did.
                        val line = s.lastIndexOf('\n', at - 1) + 1
                        val space = s.substring(line, at).takeWhile { it == ' ' || it == '\t' }
                        if (space.isNotEmpty()) {
                            s.insert(at + 1, space)
                            return
                        }
                    }
                    changed()
                    onEdit()
                }
            })
        }

        fun fitGutter(lines: Int) {
            val now = maxOf(2, lines.toString().length)
            if (now == digits) return
            digits = now
            setPadding((numbers.measureText("0") * now + 20 * dp).toInt(), (10 * dp).toInt(), (12 * dp).toInt(), (24 * dp).toInt())
        }

        /** Draws again when the scroll gets out of the rows drawn last time. */
        fun follow() {
            val page = this@CodeEditor.height
            if (scrolled < drawn.top && drawn.top > 0 || scrolled + page > drawn.bottom && drawn.bottom < height) invalidate()
        }

        /** Before its first measure the field is 0 wide: laying out the text then would break it at every character, for nothing. */
        override fun onPreDraw() = width == 0 || super.onPreDraw()

        /** Code copied from a page must not bring its fonts and colours along. */
        override fun onTextContextMenuItem(id: Int) = super.onTextContextMenuItem(if (id == android.R.id.paste) android.R.id.pasteAsPlainText else id)

        override fun onDraw(canvas: Canvas) {
            // Inside a ScrollView the whole text is drawn at every key: only the page in sight and the ones next to it are needed.
            val page = this@CodeEditor.height
            drawn.set(0, scrolled - page, width, scrolled + 2 * page)
            canvas.save()
            canvas.clipRect(drawn)
            val layout = layout
            if (layout != null && canvas.getClipBounds(visible)) {
                val x = paddingLeft - 10 * dp
                val from = layout.getLineForVertical((visible.top - paddingTop).coerceAtLeast(0))
                val to = layout.getLineForVertical((visible.bottom - paddingTop).coerceAtLeast(0))
                for (row in from..to) {
                    // Only the first row of a wrapped line has its number.
                    val line = starts.binarySearch(layout.getLineStart(row))
                    if (line >= 0) canvas.drawText("${line + 1}", x, (paddingTop + layout.getLineBaseline(row)).toFloat(), numbers)
                }
            }
            super.onDraw(canvas)
            canvas.restore()
        }
    }

    private companion object {
        const val HIGHLIGHT_AFTER_MS = 200L
        const val MAX_LINE = 2000
    }
}
