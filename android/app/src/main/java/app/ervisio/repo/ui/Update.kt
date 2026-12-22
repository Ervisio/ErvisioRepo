package app.ervisio.repo.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import app.ervisio.repo.BuildConfig
import app.ervisio.repo.R
import app.ervisio.repo.data.Updates
import app.ervisio.repo.ui.kit.Btn
import app.ervisio.repo.ui.kit.Sheet
import app.ervisio.repo.ui.kit.browse
import app.ervisio.repo.ui.kit.size
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type

/** Offers the newer version, downloads it and leaves the last word to Android's installer. */
@Composable
fun UpdateSheet(updates: Updates) {
    val update = updates.found ?: return
    val context = LocalContext.current
    val progress = updates.progress
    val error = updates.error
    Sheet(stringResource(R.string.update_title, update.version), updates::later) {
        Text(stringResource(R.string.update_text, BuildConfig.VERSION_NAME, size(update.size)), Modifier.padding(horizontal = 4.dp), C.ink2, style = Type.body)
        if (progress != null) {
            Box(Modifier.padding(horizontal = 4.dp, vertical = 6.dp).fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)).background(C.sel)) {
                Box(Modifier.fillMaxWidth(progress).fillMaxHeight().background(C.accFill))
            }
        }
        if (error != null) Text(stringResource(error), Modifier.padding(horizontal = 4.dp), C.err, style = Type.body)
        val label = when {
            progress == null -> stringResource(R.string.update_now)
            progress < 1f -> stringResource(R.string.update_downloading, (progress * 100).toInt())
            else -> stringResource(R.string.update_installing)
        }
        Btn(label, Modifier.fillMaxWidth(), KitIcon.Download, primary = true, busy = progress != null) { updates.install() }
        if (progress == null) Btn(stringResource(R.string.update_notes), Modifier.fillMaxWidth(), KitIcon.Globe) { context.browse(update.page) }
        Btn(stringResource(if (progress == null) R.string.update_later else R.string.cancel), Modifier.fillMaxWidth()) { updates.later() }
    }
}
