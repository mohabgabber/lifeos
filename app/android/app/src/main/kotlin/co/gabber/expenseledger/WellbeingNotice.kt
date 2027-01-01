package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.*
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Context
import android.os.PowerManager

internal object WellbeingNotice {
    val labels=listOf("Drink water","Stretch","Look away","Stand up","Breathe")
    private const val CHANNEL="wellbeing-breaks-v1"
    fun active(c:Context):Boolean {
        if(!c.getSystemService(PowerManager::class.java).isInteractive||
            c.getSystemService(KeyguardManager::class.java).isKeyguardLocked) return false
        if(!DailyUsage.granted(c)) return true // screen on and unlocked is the available OS signal
        val now=System.currentTimeMillis()
        val events=c.getSystemService(UsageStatsManager::class.java).queryEvents(now-60000,now)
        val event=Event()
        while(events.hasNextEvent()){
            events.getNextEvent(event)
            if(event.eventType==Event.USER_INTERACTION||event.eventType==Event.ACTIVITY_RESUMED||
                event.eventType==Event.KEYGUARD_HIDDEN) return true
        }
        return false
    }
    fun show(c:Context,label:String,claim:String):Boolean {
        if(label !in labels||!c.getSystemService(PowerManager::class.java).isInteractive||
            c.getSystemService(KeyguardManager::class.java).isKeyguardLocked)return false
        val manager=c.getSystemService(NotificationManager::class.java)
        if(!manager.areNotificationsEnabled())return false
        manager.createNotificationChannel(NotificationChannel(CHANNEL,"Wellbeing breaks",NotificationManager.IMPORTANCE_HIGH))
        if(manager.getNotificationChannel(CHANNEL).importance==NotificationManager.IMPORTANCE_NONE)return false
        manager.notify(5728,Notification.Builder(c,CHANNEL)
            .setSmallIcon(R.drawable.lifeos_monochrome).setContentTitle(label)
            .setContentText("Take a moment with your LifeOS cat")
            .setContentIntent(DailyLinks.link(c,"pause/$label",claim))
            .setAutoCancel(true).setTimeoutAfter(180000L)
            .setCategory(Notification.CATEGORY_REMINDER).setVisibility(Notification.VISIBILITY_PRIVATE).build())
        return true
    }
}
