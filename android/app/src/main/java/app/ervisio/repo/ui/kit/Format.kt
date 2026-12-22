package app.ervisio.repo.ui.kit

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.text.format.DateFormat
import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import app.ervisio.repo.R
import app.ervisio.repo.data.Run
import app.ervisio.repo.ui.theme.KitIcon
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

private fun instant(time: String?): Instant? = time?.let { runCatching { java.time.OffsetDateTime.parse(it).toInstant() }.getOrNull() }

/** "5 min ago" within a day, then the date; the year only when it is not this one. */
@Composable
fun ago(time: String?): String {
    val at = instant(time) ?: return ""
    val now = System.currentTimeMillis()
    // The phone's clock may run a little behind the server's.
    if (now - at.toEpochMilli() in -DateUtils.MINUTE_IN_MILLIS until DateUtils.MINUTE_IN_MILLIS) return stringResource(R.string.now)
    if (now - at.toEpochMilli() in 0 until DateUtils.DAY_IN_MILLIS) {
        return DateUtils.getRelativeTimeSpanString(at.toEpochMilli(), now, DateUtils.MINUTE_IN_MILLIS, DateUtils.FORMAT_ABBREV_ALL).toString()
    }
    return day(at.atZone(ZoneId.systemDefault()).toLocalDate())
}

@Composable
fun day(date: LocalDate): String {
    val locale: Locale = LocalConfiguration.current.locales[0]
    val pattern = DateFormat.getBestDateTimePattern(locale, if (date.year == LocalDate.now().year) "dMMM" else "dMMMyyyy")
    return date.format(DateTimeFormatter.ofPattern(pattern, locale))
}

@Composable
fun took(start: String?, end: String?): String {
    val from = instant(start) ?: return ""
    val seconds = Duration.between(from, instant(end) ?: Instant.now()).seconds.coerceAtLeast(0)
    return when {
        seconds >= 3600 -> stringResource(R.string.duration_hours, seconds / 3600, seconds % 3600 / 60)
        seconds >= 60 -> stringResource(R.string.duration_minutes, seconds / 60, seconds % 60)
        else -> stringResource(R.string.duration_seconds, seconds)
    }
}

@Composable
fun size(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes)

class RunState(val icon: KitIcon, val tone: Tone, val label: Int, val spinning: Boolean = false)

fun runState(status: String, conclusion: String): RunState = when {
    status == "in_progress" -> RunState(KitIcon.Clock, Tone.Accent, R.string.run_running, spinning = true)
    status == "blocked" || status == "waiting" -> RunState(KitIcon.Clock, Tone.Warn, R.string.run_waiting)
    status != "completed" -> RunState(KitIcon.Clock, Tone.Accent, R.string.run_queued)
    conclusion == "success" -> RunState(KitIcon.Check, Tone.Ok, R.string.run_success)
    conclusion == "cancelled" -> RunState(KitIcon.Skip, Tone.Plain, R.string.run_cancelled)
    conclusion == "skipped" || conclusion == "neutral" -> RunState(KitIcon.Skip, Tone.Plain, R.string.run_skipped)
    else -> RunState(KitIcon.X, Tone.Err, R.string.run_failed)
}

val Run.state get() = runState(status, conclusion)

@Composable
fun StateGlyph(state: RunState, label: Boolean = false) =
    if (state.spinning) Box(Modifier.size(20.dp), Alignment.Center) { Spinner(17.dp, state.tone.color()) } else Glyph(state.icon, state.tone.color(), label = if (label) stringResource(state.label) else null)

fun Context.browse(url: String) {
    val uri = url.toUri()
    if (uri.scheme != "https" && uri.scheme != "http" && uri.scheme != "mailto") return
    runCatching { startActivity(Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
}

fun Context.copy(text: String) = getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(null, text))
