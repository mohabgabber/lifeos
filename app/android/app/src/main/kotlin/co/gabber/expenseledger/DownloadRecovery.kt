package co.gabber.expenseledger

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

import android.os.Handler
import android.os.Looper
import io.flutter.FlutterInjector
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.embedding.engine.dart.DartExecutor
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

// JobScheduler stores network constraints only. A new signed-in headless
// engine validates access on every restart. Interactive use always takes over.
class DownloadRecovery : JobService() {
    companion object {
        private const val JOB = 16426
        private const val CHANNEL = "lifeos.downloads"
        @Volatile private var enginePresent = false
        @Volatile private var active: DownloadRecovery? = null
        private val files = Executors.newSingleThreadExecutor()
        fun foreground() {
            enginePresent = true
            active?.complete("foreground")
        }
        fun schedule(context: Context, enabled: Boolean, wifi: Boolean) {
            val scheduler = context.getSystemService(JobScheduler::class.java)
            context.getSystemService(NotificationManager::class.java).cancel(JOB)
            enginePresent = enabled
            if (!enabled) {
                scheduler.cancel(JOB)
                return
            }
            val network = if (wifi) JobInfo.NETWORK_TYPE_UNMETERED else JobInfo.NETWORK_TYPE_ANY
            val work = JobInfo.Builder(JOB, ComponentName(context, DownloadRecovery::class.java))
                .setPersisted(true)
                .setMinimumLatency(120000L)
                .setRequiredNetworkType(network)
                .setRequiresStorageNotLow(true)
                .setBackoffCriteria(300000L, JobInfo.BACKOFF_POLICY_LINEAR)
                .build()
            check(scheduler.schedule(work) == JobScheduler.RESULT_SUCCESS)
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private val manager get() = getSystemService(NotificationManager::class.java)
    private var params: JobParameters? = null
    private var engine: FlutterEngine? = null
    private val timeout = Runnable { complete("retry") }

    private fun notice(progress: Int?, unlock: Boolean = false) {
        val launch = packageManager.getLaunchIntentForPackage(packageName) ?: return
        if (!manager.areNotificationsEnabled()) return
        manager.createNotificationChannel(NotificationChannel(
            CHANNEL, "Offline downloads", NotificationManager.IMPORTANCE_LOW))
        val intent = PendingIntent.getActivity(this, JOB, launch,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val notification = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setOnlyAlertOnce(true).setOngoing(!unlock)
            .setContentTitle("LifeOS")
            .setContentText(if (unlock) "Open LifeOS to check access and resume downloads."
                            else "Resuming offline downloads")
            .setContentIntent(intent).setAutoCancel(unlock)
        progress?.let { notification.setProgress(100,it.coerceIn(0,100),it < 0) }
        runCatching { manager.notify(JOB,notification.build()) }
    }

    override fun onStartJob(params: JobParameters): Boolean {
        if (DeviceDownloads.running || enginePresent || active != null) {
            main.post { jobFinished(params,true) }
            return true
        }
        this.params = params
        active = this
        main.postDelayed(timeout, 8 * 60 * 1000L)
        main.post {
            if (active !== this) return@post
            try {
                notice(-1)
                val loader = FlutterInjector.instance().flutterLoader()
                loader.startInitialization(applicationContext)
                loader.ensureInitializationCompleteAsync(applicationContext, null, main) {
                    if (active === this) runCatching {
                        startWorker(loader.findAppBundlePath())
                    }.onFailure { complete("unlock") }
                }
            } catch (_: Exception) {
                complete("unlock")
            }
        }
        return true
    }

    private fun startWorker(bundle: String) {
        val worker = FlutterEngine(applicationContext)
        engine = worker
        MethodChannel(worker.dartExecutor.binaryMessenger,"lifeos/recovery")
            .setMethodCallHandler { call, reply ->
                if (worker !== engine) return@setMethodCallHandler
                when (call.method) {
                    "progress" -> {
                        notice(call.arguments as? Int)
                        reply.success(null)
                    }
                    "finish" -> {
                        reply.success(null)
                        main.post { if (engine === worker) complete(call.arguments as? String ?: "unlock") }
                    }
                    "musicDownloads", "cinemaDownloads", "mediaBlock", "prepare", "store" -> {
                        files.execute {
                            val value = runCatching {
                                check(active === this)
                                CinemaProvider.offline(applicationContext, call)
                            }
                            main.post {
                                if (worker === engine) value.fold(
                                    { reply.success(it) },
                                    { reply.error("storage","Check device storage.",null) })
                            }
                        }
                    }
                    else -> reply.notImplemented()
                }
            }
        worker.dartExecutor.executeDartEntrypoint(DartExecutor.DartEntrypoint(bundle,"recoverDeviceDownloads"))
    }

    private fun complete(result: String) {
        val work = params ?: return
        params = null
        main.removeCallbacks(timeout)
        active = null
        engine?.destroy()
        engine = null
        manager.cancel(JOB)
        if (result == "unlock") notice(null,true)
        if (result != "stopped") jobFinished(work,result == "retry" || result == "foreground")
    }

    override fun onStopJob(params: JobParameters): Boolean {
        complete("stopped")
        return true
    }
}
