package app.ervisio.repo.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import app.ervisio.repo.R

val Figtree = FontFamily(
    Font(R.font.figtree_400, FontWeight.Normal),
    Font(R.font.figtree_500, FontWeight.Medium),
    Font(R.font.figtree_600, FontWeight.SemiBold),
    Font(R.font.figtree_700, FontWeight.Bold),
)
val JetBrainsMono = FontFamily(Font(R.font.jetbrains_mono_400, FontWeight.Normal), Font(R.font.jetbrains_mono_500, FontWeight.Medium))

private val LocalPalette = staticCompositionLocalOf { DarkPalette }

/** The palette of the current theme, with the names of design/tokens.css. */
val C: Palette
    @Composable @ReadOnlyComposable
    get() = LocalPalette.current

/** The five text styles of the app. */
object Type {
    private fun style(size: Float, line: Float, weight: FontWeight, tracking: Float = 0f) =
        TextStyle(fontFamily = Figtree, fontSize = size.sp, lineHeight = line.sp, fontWeight = weight, letterSpacing = tracking.em, fontFeatureSettings = "tnum")

    val heading = style(26f, 30f, FontWeight.SemiBold, -0.015f)
    val title = style(17f, 22f, FontWeight.SemiBold)
    val body = style(15f, 21f, FontWeight.Normal)
    val label = style(15f, 20f, FontWeight.Medium)
    val small = style(13f, 18f, FontWeight.Normal)
    val mono = TextStyle(fontFamily = JetBrainsMono, fontSize = 12.5.sp, lineHeight = 19.sp, fontFeatureSettings = "liga 0, calt 0", lineHeightStyle = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.None))
}

@Composable
fun AppTheme(mode: ThemeMode, content: @Composable () -> Unit) {
    val dark = when (mode) {
        ThemeMode.System -> isSystemInDarkTheme()
        ThemeMode.Light -> false
        ThemeMode.Dark -> true
    }
    val p = if (dark) DarkPalette else LightPalette
    val base = if (dark) darkColorScheme() else lightColorScheme()
    val scheme = base.copy(
        primary = p.accFill, onPrimary = p.onAccent, primaryContainer = p.sel, onPrimaryContainer = p.ink,
        secondary = p.accent, onSecondary = p.bg, secondaryContainer = p.raise, onSecondaryContainer = p.ink,
        background = p.bg, onBackground = p.ink, surface = p.surface, onSurface = p.ink, onSurfaceVariant = p.ink2,
        surfaceVariant = p.raise, surfaceContainer = p.surface, surfaceContainerLow = p.surface, surfaceContainerHigh = p.raise,
        surfaceContainerHighest = p.raise, outline = p.line, outlineVariant = p.line, error = p.err, onError = p.onAccent,
        inverseSurface = p.ink, inverseOnSurface = p.bg, inversePrimary = p.accent, surfaceTint = p.surface,
    )
    CompositionLocalProvider(LocalPalette provides p) {
        MaterialTheme(colorScheme = scheme, typography = Typography(bodyLarge = Type.body, bodyMedium = Type.body, labelLarge = Type.label, titleLarge = Type.title), content = content)
    }
}

enum class ThemeMode { System, Light, Dark }
