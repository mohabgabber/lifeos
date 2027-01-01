package co.gabber.expenseledger

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.os.Handler
import android.os.Looper

/** The authenticated Flutter engine owns the bytes. No secrets or file names
 * cross the service boundary or survive a process restart. */
class DeviceDownloads : Service() {
    companion object {
        @Volatile var running = false
            private set
    }
    private val timer = Handler(Looper.getMainLooper())
    private val expire = Runnable { stopSelf() }
    override fun onBind(intent: Intent?) = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val manager = getSystemService(NotificationManager::class.java)
        val channel = "lifeos.downloads"
        manager.createNotificationChannel(NotificationChannel(channel, "Offline downloads",
            NotificationManager.IMPORTANCE_LOW))
        val percent = intent?.getIntExtra("percent", -1) ?: -1
        val count = intent?.getIntExtra("count", 0) ?: 0
        val notification = Notification.Builder(this, channel)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle("LifeOS downloads")
            .setContentText(if (count == 1) "Saving a file" else "Saving $count files")
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setProgress(100, percent.coerceIn(0, 100), percent < 0)
        packageManager.getLaunchIntentForPackage(packageName)?.let {
            notification.setContentIntent(PendingIntent.getActivity(this, 0, it,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        }
        startForeground(16425, notification.build())
        running = true
        timer.removeCallbacks(expire)
        timer.postDelayed(expire, 180000L)
        return START_NOT_STICKY
    }
    override fun onTimeout(startId: Int, fgsType: Int) { stopSelf() }
    override fun onDestroy() {
        running = false
        timer.removeCallbacks(expire)
        super.onDestroy()
    }
}
