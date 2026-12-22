package app.ervisio.repo.data

import android.app.Application
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInfo
import android.content.pm.PackageInstaller
import android.os.Build
import android.os.SystemClock
import androidx.annotation.StringRes
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import androidx.core.content.IntentCompat
import androidx.core.content.edit
import androidx.core.content.pm.PackageInfoCompat
import app.ervisio.repo.BuildConfig
import app.ervisio.repo.R
import app.ervisio.repo.net.Http
import java.io.File
import java.io.IOException
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** A newer APK attached to a release of ErvisioRepo. */
class Update(val version: String, val url: String, val size: Long, val sha256: String, val page: String)

@Serializable
private data class GitHubRelease(
    @SerialName("html_url") val page: String = "",
    val draft: Boolean = false,
    val prerelease: Boolean = false,
    val assets: List<GitHubAsset> = emptyList(),
)

@Serializable
private data class GitHubAsset(val name: String = "", val size: Long = 0, val digest: String? = null, @SerialName("browser_download_url") val url: String = "")

/**
 * Looks for a newer APK in the public releases of ErvisioRepo on GitHub, the place the server takes its own updates from,
 * and hands it to the system installer. No account and no token are involved. The version is the one in the name of the
 * file (ErvisioRepo-1.2.3.apk): the tag is the version of the server.
 */
class Updates(private val app: Application, private val scope: CoroutineScope) {
    private val prefs = app.getSharedPreferences("updates", Context.MODE_PRIVATE)
    private var checkedAt = 0L
    private var checking: Job? = null
    private var installing: Job? = null
    private var receiver: BroadcastReceiver? = null
    @Volatile private var current = -1
    private var confirming = false
    private var returning: Job? = null

    var found by mutableStateOf<Update?>(null)
        private set

    /** The sheet that offers [found] is open. */
    var asking by mutableStateOf(false)
        private set

    /** Downloaded part from 0 to 1; null while nothing is being installed. */
    var progress by mutableStateOf<Float?>(null)
        private set

    @get:StringRes
    var error by mutableStateOf<Int?>(null)
        private set

    val enabled = BuildConfig.UPDATES_URL.isNotEmpty()

    /** The check of every opening: silent when there is nothing new or no network. */
    fun check() {
        if (!enabled || checkedAt != 0L && SystemClock.elapsedRealtime() - checkedAt < CHECK_EVERY_MS || checking?.isActive == true) return
        checking = scope.launch {
            try {
                val update = look() ?: return@launch
                val later = prefs.getString("later", null) == update.version && System.currentTimeMillis() - prefs.getLong("later_at", 0) in 0..LATER_MS
                if (!later) asking = true
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Told only to who asks for the check, in the profile.
            }
        }
    }

    /** The check asked by the user: false when this is the newest version. */
    suspend fun checkNow(): Boolean {
        val update = look()
        if (update != null) asking = true
        return update != null
    }

    private suspend fun look(): Update? {
        val answer = Http.send("GET", BuildConfig.UPDATES_URL)
        if (!answer.ok) throw ApiException(answer.status, "")
        val releases = try {
            AppJson.decodeFromString<List<GitHubRelease>>(answer.text())
        } catch (e: IllegalArgumentException) {
            throw IOException("unexpected answer", e)
        }
        val current = numbers(BuildConfig.VERSION_NAME) ?: return null
        val newest = releases.filter { !it.draft && !it.prerelease }
            .flatMap { release -> release.assets.filter { it.name.endsWith(".apk", true) }.mapNotNull { asset -> numbers(asset.name)?.let { Triple(it, asset, release) } } }
            .maxWithOrNull { a, b -> compare(a.first, b.first) }
        checkedAt = SystemClock.elapsedRealtime()
        found = newest?.takeIf { compare(it.first, current) > 0 }?.let { (version, asset, release) ->
            Update(version.joinToString("."), asset.url, asset.size, asset.digest.orEmpty().removePrefix("sha256:"), release.page)
        }
        return found
    }

    fun ask() {
        asking = found != null
    }

    /** Closes the offer: the same version is offered by itself again after a day. */
    fun later() {
        asking = false
        error = null
        installing?.cancel()
        confirming = false
        progress = null
        found?.let { prefs.edit { putString("later", it.version).putLong("later_at", System.currentTimeMillis()) } }
    }

    fun install() {
        val update = found ?: return
        if (progress != null) return
        progress = 0f
        error = null
        installing = scope.launch {
            val file = File(app.cacheDir, "update.apk")
            try {
                val sha256 = Http.download(update.url, file) { done -> if (update.size > 0) progress = (done.toFloat() / update.size).coerceIn(0f, 1f) }
                if (update.sha256.isNotEmpty() && !update.sha256.equals(sha256, true) || !isUpdate(file)) {
                    fail(R.string.update_damaged)
                    return@launch
                }
                commit(file)
            } catch (e: CancellationException) {
                progress = null
                throw e
            } catch (_: IOException) {
                fail(R.string.update_download_failed)
            } catch (_: Exception) {
                fail(R.string.update_refused)
            } finally {
                file.delete()
            }
        }
    }

    /** Back from the installer: when it was closed without an answer nobody tells, and the update can be asked again. */
    fun resumed() {
        if (!confirming) return
        returning = scope.launch {
            delay(ANSWER_MS)
            confirming = false
            progress = null
        }
    }

    fun paused() {
        returning?.cancel()
    }

    private fun fail(@StringRes text: Int) {
        progress = null
        error = text
    }

    /** The signature is checked by Android, which only replaces the app with one signed with the same key. */
    private suspend fun isUpdate(file: File) = withContext(Dispatchers.IO) {
        val packages = app.packageManager
        val new: PackageInfo = packages.getPackageArchiveInfo(file.path, 0) ?: return@withContext false
        new.packageName == app.packageName && PackageInfoCompat.getLongVersionCode(new) > PackageInfoCompat.getLongVersionCode(packages.getPackageInfo(app.packageName, 0))
    }

    private suspend fun commit(file: File) {
        val installer = app.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(app.packageName)
            setSize(file.length())
        }
        listen()
        withContext(Dispatchers.IO) {
            current = -1
            installer.mySessions.forEach { old -> runCatching { installer.abandonSession(old.sessionId) } }
            val id = installer.createSession(params)
            current = id
            try {
                installer.openSession(id).use { session ->
                    session.openWrite("app", 0, file.length()).use { out ->
                        file.inputStream().use { it.copyTo(out) }
                        session.fsync(out)
                    }
                    // The installer adds its answer to the intent, so it has to stay mutable.
                    val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
                    session.commit(PendingIntent.getBroadcast(app, id, Intent(action).setPackage(app.packageName), flags).intentSender)
                }
            } catch (e: Exception) {
                runCatching { installer.abandonSession(id) }
                throw e
            }
        }
    }

    private val action = app.packageName + ".INSTALLED"

    private fun listen() {
        if (receiver != null) return
        receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
                val session = intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)
                // An attempt given up earlier answers too.
                if (session != current) return
                confirming = status == PackageInstaller.STATUS_PENDING_USER_ACTION
                when (status) {
                    PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                        val confirm = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_INTENT, Intent::class.java)
                        if (confirm == null || runCatching { app.startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isFailure) fail(R.string.update_refused)
                    }
                    PackageInstaller.STATUS_SUCCESS, PackageInstaller.STATUS_FAILURE_ABORTED -> progress = null
                    PackageInstaller.STATUS_FAILURE_CONFLICT -> fail(R.string.update_key)
                    PackageInstaller.STATUS_FAILURE_STORAGE -> fail(R.string.update_storage)
                    else -> fail(R.string.update_refused)
                }
            }
        }
        ContextCompat.registerReceiver(app, receiver, IntentFilter(action), ContextCompat.RECEIVER_NOT_EXPORTED)
    }

    private companion object {
        const val CHECK_EVERY_MS = 60 * 60_000L
        const val ANSWER_MS = 1500L
        const val LATER_MS = 24 * 60 * 60_000L
        val VERSION = Regex("""(\d{1,6})\.(\d{1,6})\.(\d{1,6})""")

        fun numbers(text: String) = VERSION.find(text)?.groupValues?.drop(1)?.map(String::toInt)

        fun compare(a: List<Int>, b: List<Int>) = a.zip(b) { x, y -> x.compareTo(y) }.firstOrNull { it != 0 } ?: 0
    }
}
