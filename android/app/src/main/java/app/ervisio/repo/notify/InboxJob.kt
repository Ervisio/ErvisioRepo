package app.ervisio.repo.notify

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.content.edit
import app.ervisio.repo.ErvisioRepoApp
import app.ervisio.repo.MainActivity
import app.ervisio.repo.R
import app.ervisio.repo.data.Api
import java.time.Instant
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * Asks the server for new notifications every 15 minutes, the shortest period Android allows.
 * The server has no push channel, so nothing goes through Google's servers.
 */
class InboxJob : JobService() {
    private var work: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        val account = (application as ErvisioRepoApp).state.account ?: return false
        work = CoroutineScope(Dispatchers.Main).launch {
            val retry = runCatching { check(this@InboxJob, account.api) }.isFailure
            jobFinished(params, retry)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        work?.cancel()
        return true
    }

    companion object {
        private const val JOB = 1
        private const val CHANNEL = "inbox"
        const val EXTRA_INBOX = "inbox"

        fun schedule(context: Context) {
            // What is already there was seen in the app: only newer activity rings.
            prefs(context).edit { putLong("seen", System.currentTimeMillis()) }
            val job = JobInfo.Builder(JOB, ComponentName(context, InboxJob::class.java))
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setPeriodic(TimeUnit.MINUTES.toMillis(15))
                .setPersisted(true)
                .build()
            context.getSystemService(JobScheduler::class.java).schedule(job)
        }

        fun cancel(context: Context) = context.getSystemService(JobScheduler::class.java).cancel(JOB)

        fun allowed(context: Context) =
            Build.VERSION.SDK_INT < 33 || context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

        private fun prefs(context: Context) = context.getSharedPreferences("inbox", MODE_PRIVATE)

        private fun millis(time: String) = runCatching { Instant.parse(time).toEpochMilli() }.getOrDefault(0)

        @SuppressLint("MissingPermission") // checked by allowed()
        private suspend fun check(context: Context, api: Api) {
            if (!allowed(context)) return
            val seen = prefs(context).getLong("seen", 0)
            val fresh = api.notifications(0, 20).filter { it.unread && millis(it.updatedAt) > seen }
            if (fresh.isEmpty()) return
            prefs(context).edit { putLong("seen", fresh.maxOf { millis(it.updatedAt) }) }
            val manager = context.getSystemService(NotificationManager::class.java)
            manager.createNotificationChannel(NotificationChannel(CHANNEL, context.getString(R.string.tab_inbox), NotificationManager.IMPORTANCE_DEFAULT))
            val open = PendingIntent.getActivity(
                context,
                0,
                Intent(context, MainActivity::class.java).putExtra(EXTRA_INBOX, true).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            fresh.take(5).forEach {
                val text = Notification.Builder(context, CHANNEL)
                    .setSmallIcon(R.drawable.ic_stat)
                    .setContentTitle(it.title)
                    .setContentText("${it.owner}/${it.repo}: ${it.summary}")
                    .setContentIntent(open)
                    .setAutoCancel(true)
                    .build()
                manager.notify(it.id.hashCode(), text)
            }
        }
    }
}
