package app.ervisio.repo

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import app.ervisio.repo.notify.InboxJob
import app.ervisio.repo.ui.LocalNav
import app.ervisio.repo.ui.Route
import app.ervisio.repo.ui.Shell
import app.ervisio.repo.ui.UpdateSheet
import app.ervisio.repo.ui.rememberNav
import app.ervisio.repo.ui.screens.LoginScreen
import app.ervisio.repo.ui.theme.AppTheme
import app.ervisio.repo.ui.theme.C

class MainActivity : ComponentActivity() {
    private var openInbox by mutableStateOf(false)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val app = (application as ErvisioRepoApp).state
        if (savedInstanceState == null) openInbox = intent.getBooleanExtra(InboxJob.EXTRA_INBOX, false)
        setContent {
            AppTheme(app.theme) {
                val dark = C.dark
                SideEffect {
                    val bars = if (dark) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                    enableEdgeToEdge(bars, bars)
                }
                CompositionLocalProvider(LocalApp provides app) {
                    val account = app.account
                    if (account == null) {
                        LoginScreen()
                    } else {
                        key(account) {
                            val nav = rememberNav()
                            LaunchedEffect(openInbox) {
                                if (openInbox) nav.home(Route.Inbox)
                                openInbox = false
                            }
                            CompositionLocalProvider(LocalAccount provides account, LocalNav provides nav) { Shell() }
                        }
                    }
                    if (app.updates.asking) UpdateSheet(app.updates)
                }
            }
        }
    }

    override fun onStart() {
        super.onStart()
        (application as ErvisioRepoApp).state.updates.check()
    }

    override fun onResume() {
        super.onResume()
        (application as ErvisioRepoApp).state.updates.resumed()
    }

    override fun onPause() {
        (application as ErvisioRepoApp).state.updates.paused()
        super.onPause()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.getBooleanExtra(InboxJob.EXTRA_INBOX, false)) openInbox = true
    }
}
