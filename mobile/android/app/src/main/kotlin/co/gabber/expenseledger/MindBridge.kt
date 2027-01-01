package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.pm.PackageManager
import android.os.Build
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

internal class MindBridge(private val activity: Activity) {
    val voice = JournalVoice(activity)
    private val manager = activity.getSystemService(NotificationManager::class.java)
    private val channel = "mind.intervals"
    private var pending: MethodChannel.Result? = null

    fun returned(requestCode: Int) {
        voice.returned(requestCode)
        if (requestCode != 7827) return
        pending?.success(enabled())
        pending = null
    }

    private fun enabled(): Boolean = manager.areNotificationsEnabled() &&
        manager.getNotificationChannel(channel)?.importance != NotificationManager.IMPORTANCE_NONE

    fun handle(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "authorize" -> {
                manager.createNotificationChannel(NotificationChannel(channel, "Timer reminders", NotificationManager.IMPORTANCE_DEFAULT))
                if (Build.VERSION.SDK_INT >= 33 && activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                    if (pending != null) {
                        result.error("busy", "Finish the permission request first.", null)
                        return
                    }
                    pending = result
                    activity.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 7827)
                } else result.success(enabled())
            }
            "status" -> result.success(enabled())
            "notify" -> {
                if (!enabled()) {
                    result.success(false)
                    return
                }
                val title = when (call.argument<String>("phase")) {
                    "focus" -> "Time to focus"
                    "break", "long break" -> "Time for a break"
                    else -> "Session complete"
                }
                val notice = Notification.Builder(activity, channel)
                    .setContentTitle(title)
                    .setSmallIcon(R.drawable.lifeos_monochrome)
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setTimeoutAfter(90000)
                    .build()
                try {
                    manager.notify(7827, notice)
                    result.success(true)
                } catch (_: SecurityException) {
                    result.success(false)
                }
            }
            else -> voice.handle(call, result)
        }
    }
}
