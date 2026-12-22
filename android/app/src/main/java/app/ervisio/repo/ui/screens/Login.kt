package app.ervisio.repo.ui.screens

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.ervisio.repo.LocalApp
import app.ervisio.repo.R
import app.ervisio.repo.data.AppJson
import app.ervisio.repo.data.DeviceCode
import app.ervisio.repo.data.DeviceLogin
import app.ervisio.repo.data.Session
import app.ervisio.repo.describe
import app.ervisio.repo.net.Http
import app.ervisio.repo.ui.kit.Btn
import app.ervisio.repo.ui.kit.Field
import app.ervisio.repo.ui.kit.Heading
import app.ervisio.repo.ui.kit.Spinner
import app.ervisio.repo.ui.kit.browse
import app.ervisio.repo.ui.kit.copy
import app.ervisio.repo.ui.theme.C
import app.ervisio.repo.ui.theme.KitIcon
import app.ervisio.repo.ui.theme.Type
import java.io.IOException
import java.net.URI
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

const val DEFAULT_SERVER = "https://git.ervisio.app"

/** "git.example.com/" becomes "https://git.example.com"; null when it is not an address. */
private fun origin(text: String): String? = runCatching {
    val uri = URI(text.trim().let { if ("://" in it) it else "https://$it" })
    if (uri.host == null || uri.scheme !in setOf("https", "http")) return null
    "${uri.scheme}://${uri.host}${if (uri.port != -1) ":${uri.port}" else ""}"
}.getOrNull()

@Composable
fun LoginScreen() {
    val app = LocalApp.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var address by rememberSaveable { mutableStateOf(DEFAULT_SERVER) }
    var custom by rememberSaveable { mutableStateOf(false) }
    // Kept as text so that a rotation, or Android closing the app behind the browser, does not lose the code.
    var pending by rememberSaveable { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by rememberSaveable { mutableStateOf<String?>(null) }
    val code = remember(pending) { pending?.let { AppJson.decodeFromString<DeviceCode>(it) } }
    val expired = stringResource(R.string.login_code_expired)
    val denied = stringResource(R.string.login_denied)
    val invalid = stringResource(R.string.login_bad_address)

    fun page(c: DeviceCode) = c.verificationUri + "?user_code=" + Http.encode(c.userCode)

    fun start() {
        val server = origin(address)
        if (server == null) {
            error = invalid
            return
        }
        address = server
        busy = true
        error = null
        scope.launch {
            try {
                val c = DeviceLogin(server).start()
                // The browser is only sent to the server the user chose.
                if (!Http.sameOrigin(server, c.verificationUri)) throw IOException("unexpected sign-in address")
                pending = AppJson.encodeToString(DeviceCode.serializer(), c)
                context.browse(page(c))
            } catch (e: IOException) {
                error = e.describe(context)
            } finally {
                busy = false
            }
        }
    }

    if (code != null) {
        LaunchedEffect(code) {
            val login = DeviceLogin(address)
            var wait = code.interval.coerceAtLeast(1)
            while (true) {
                delay(wait * 1000L)
                // Without a network for a moment the next round tries again.
                when (val answer = try { login.poll(code) } catch (_: IOException) { DeviceLogin.Poll.Pending }) {
                    DeviceLogin.Poll.Pending -> Unit
                    is DeviceLogin.Poll.SlowDown -> wait = maxOf(wait + 5, answer.interval)
                    is DeviceLogin.Poll.Done -> { app.signIn(Session(address, answer.token)); return@LaunchedEffect }
                    is DeviceLogin.Poll.Failed -> {
                        error = if (answer.error == "access_denied") denied else expired
                        pending = null
                        return@LaunchedEffect
                    }
                }
            }
        }
    }

    Box(Modifier.fillMaxSize().background(C.bg).safeDrawingPadding(), Alignment.Center) {
        Column(Modifier.widthIn(max = 460.dp).fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp), Arrangement.spacedBy(14.dp)) {
            Spacer(Modifier.height(72.dp))
            Image(painterResource(R.drawable.logo), null, Modifier.size(84.dp, 60.dp))
            Spacer(Modifier.height(4.dp))
            if (code == null) {
                Heading(stringResource(R.string.login_title))
                Text(stringResource(R.string.login_text), color = C.ink2, style = Type.body, fontSize = 16.sp, lineHeight = 23.sp)
                val note = error ?: if (app.expired) stringResource(R.string.error_session) else null
                if (note != null) Text(note, Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(C.errS).padding(14.dp), C.ink, style = Type.body)
                if (custom) Field(address, { address = it }, stringResource(R.string.login_server), options = KeyboardOptions(keyboardType = KeyboardType.Uri, autoCorrectEnabled = false), onDone = ::start)
                Spacer(Modifier.height(4.dp))
                Btn(if (custom) stringResource(R.string.login_action) else stringResource(R.string.login_action_at, URI(DEFAULT_SERVER).host), Modifier.fillMaxWidth(), KitIcon.Globe, primary = true, busy = busy, onClick = ::start)
                if (!custom) Btn(stringResource(R.string.login_other), Modifier.fillMaxWidth()) { custom = true; address = "" }
                else Btn(stringResource(R.string.login_default, URI(DEFAULT_SERVER).host), Modifier.fillMaxWidth()) { custom = false; address = DEFAULT_SERVER }
            } else {
                Heading(stringResource(R.string.login_confirm))
                Text(stringResource(R.string.login_confirm_text), color = C.ink2, style = Type.body, fontSize = 16.sp, lineHeight = 23.sp)
                Text(code.userCode, Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(C.surface).padding(vertical = 22.dp), C.ink, style = Type.mono, fontSize = 30.sp, lineHeight = 38.sp, fontWeight = FontWeight.Medium, textAlign = TextAlign.Center)
                Btn(stringResource(R.string.login_open), Modifier.fillMaxWidth(), KitIcon.Globe, primary = true) { context.browse(page(code)) }
                Btn(stringResource(R.string.login_copy), Modifier.fillMaxWidth(), KitIcon.Copy) { context.copy(code.userCode) }
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally), Alignment.CenterVertically) {
                    Spinner(18.dp)
                    Text(stringResource(R.string.login_waiting), color = C.ink2, style = Type.body)
                }
                Btn(stringResource(R.string.cancel), Modifier.fillMaxWidth()) { pending = null }
            }
            Spacer(Modifier.height(24.dp))
        }
    }
}
