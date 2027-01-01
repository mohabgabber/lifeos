package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.*
import android.content.*
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.service.notification.Condition
import android.service.notification.ZenPolicy
import kotlinx.coroutines.*

// A phone must approve its own policy. An unlocked Daily client only supplies
// bounded private calendar times, never a rule id, filter or approval flag.
internal object DailyQuiet {
    private const val RULE="quietRule"
    private const val ENABLED="quietEnabled"
    private const val SNOOZE="quietSkip"
    private const val ACTIVE="quietActive"
    private const val PREFIX="quiet-period/"
    private const val CHANNEL="daily.quiet"
    private const val ALERT=8569
    val choices=setOf("quietMeetings","quietShifts","quietFocus")
    private fun manager(c: Context)=c.getSystemService(NotificationManager::class.java)
    private fun alarm(c: Context)=c.getSystemService(AlarmManager::class.java)
    private fun condition(c: Context)=Uri.parse("condition://"+c.packageName+"/daily/quiet")
    private fun trigger(c: Context, skip:Boolean=false)=PendingIntent.getBroadcast(
        c,if(skip)8570 else 8571,
        Intent(c,QuietReceiver::class.java).setAction(if(skip)"skip" else "clock"),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
    )
    fun state(c: Context, id: String): Map<String,Boolean> {
        val p=DailyStore.prefs(c)
        val own=DailyStore.owner(c)==id
        return choices.associateWith { own && p.getBoolean(it,false) } + mapOf(
            "quietAccess" to manager(c).isNotificationPolicyAccessGranted,
            "quietAlerts" to (manager(c).areNotificationsEnabled() &&
                manager(c).getNotificationChannel(CHANNEL)?.importance != NotificationManager.IMPORTANCE_NONE),
            "quietActive" to (own && p.getBoolean(ACTIVE,false)),
            "quietEnabled" to (own && p.getBoolean(ENABLED,false))
        )
    }

    private fun rule(c:Context, key:String):AutomaticZenRule? {
        if(key.isBlank() || !manager(c).isNotificationPolicyAccessGranted)return null
        return manager(c).getAutomaticZenRule(key)?.takeIf{ it.conditionId==condition(c) }
    }
    private fun signal(c:Context,key:String,active:Boolean) {
        val state=if(active)Condition.STATE_TRUE else Condition.STATE_FALSE
        val uri=condition(c)
        val status=if(Build.VERSION.SDK_INT>=35)Condition(uri,"Quiet period",state,Condition.SOURCE_SCHEDULE)
                   else Condition(uri,"Quiet period",state)
        manager(c).setAutomaticZenRuleState(key,status)
    }

    // Called only from a visible device-side confirmation.
    fun approve(c:Context,id:String,selected:Set<String>)=synchronized(DailyStore){
        require(id.matches(Regex("[a-f0-9]{64}")) && selected.all{it in choices})
        val p=DailyStore.prefs(c)
        if(selected.isEmpty()){
            if(DailyStore.owner(c)==id) disable(c)
            return@synchronized
        }
        val nm=manager(c)
        nm.createNotificationChannel(NotificationChannel(CHANNEL,"Quiet periods",NotificationManager.IMPORTANCE_LOW))
        require(nm.isNotificationPolicyAccessGranted && state(c,id)["quietAlerts"]==true)
        require(DailyStore.owner(c).isBlank() || id==DailyStore.owner(c))
        var key=p.getString(RULE,"").orEmpty()
        val existing=rule(c,key)
        if(existing==null) {
            val policy=ZenPolicy.Builder()
                .allowAlarms(true).allowMedia(true).allowSystem(true)
                .allowCalls(ZenPolicy.PEOPLE_TYPE_ANYONE).allowRepeatCallers(true)
                .allowMessages(ZenPolicy.PEOPLE_TYPE_ANYONE)
                .allowReminders(true).allowEvents(true).build()
            val r=AutomaticZenRule("Daily quiet periods",null,ComponentName(c,QuietSettings::class.java),
                condition(c),policy,NotificationManager.INTERRUPTION_FILTER_PRIORITY,true)
            key=requireNotNull(nm.addAutomaticZenRule(r))
        } else require(existing.isEnabled)
        val edit=p.edit().putString("member",id).putString(RULE,key).putBoolean(ENABLED,true)
        for(k in choices)edit.putBoolean(k,k in selected)
        check(edit.commit())
    }
    fun disable(c:Context)=synchronized(DailyStore){
        val p=DailyStore.prefs(c)
        val key=p.getString(RULE,"").orEmpty()
        val removed=runCatching {
            if (!manager(c).isNotificationPolicyAccessGranted) false
            else if (rule(c,key)==null) true
            else {
                runCatching { signal(c,key,false) }
                manager(c).removeAutomaticZenRule(key)
            }
        }.getOrDefault(false)
        alarm(c).cancel(trigger(c))
        manager(c).cancel(ALERT)
        val edit=p.edit().remove(ACTIVE).remove(ENABLED).remove(SNOOZE)
        if(removed)edit.remove(RULE)
        choices.forEach{edit.remove(it)}
        edit.commit()
        val owner=DailyStore.owner(c)
        if(owner.isNotEmpty())runCatching{DailyStore.edit(c,owner){data->
            data.keys().asSequence().filter{it.startsWith(PREFIX)}.toList().forEach{data.remove(it)}
        }}
        Unit
    }

    fun update(c:Context,id:String,items:List<Map<String,Any>>?=null,skip:Boolean=false,restore:Boolean=false)=synchronized(DailyStore){
        val p=DailyStore.prefs(c)
        if(id.isBlank()||id!=DailyStore.owner(c)||!p.getBoolean(ENABLED,false))return@synchronized
        val nm=manager(c)
        val key=p.getString(RULE,"").orEmpty()
        val now=System.currentTimeMillis()
        val windows=mutableListOf<QuietPeriods.Window>()
        try {
            if(rule(c,key)?.isEnabled!=true || state(c,id)["quietAlerts"]!=true){
                disable(c)
                return@synchronized
            }
            DailyStore.edit(c,id){data->
                for(k in data.keys().asSequence().filter{it.startsWith(PREFIX)}.toList()){
                    val end=data.optLong(k)
                    if(items!=null||end<=now)data.remove(k)
                    else windows.add(QuietPeriods.Window(k.removePrefix(PREFIX).toLong(),end))
                }
                if(items!=null)for(row in items.take(256)){
                    val kind=row["kind"] as? String?:continue
                    if(kind !in choices || !p.getBoolean(kind,false))continue
                    val start=(row["start"] as? Number)?.toLong()?:continue
                    val end=(row["end"] as? Number)?.toLong()?:continue
                    if(start>0 && start<=now+168*QuietPeriods.HOUR && end>now && end-start in 1..12*QuietPeriods.HOUR){
                        data.put(PREFIX+start,maxOf(end,data.optLong(PREFIX+start)))
                        windows.add(QuietPeriods.Window(start,end))
                    }
                }
            }
            var snooze=p.getLong(SNOOZE,0L)
            if(skip){
                snooze=QuietPeriods.merge(windows,now).firstOrNull{it.start<=now}?.end?:snooze
                p.edit().putLong(SNOOZE,snooze).commit()
            }
            val (active,at)=QuietPeriods.next(windows,now,snooze)
            if(at>0)alarm(c).setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP,at,trigger(c))
            else alarm(c).cancel(trigger(c))
            if(restore || p.getBoolean(ACTIVE,false)!=active){
                signal(c,key,active)
                p.edit().putBoolean(ACTIVE,active).commit()
            }
            if(active){
                val n=Notification.Builder(c,CHANNEL)
                    .setContentTitle("Quiet period").setSmallIcon(R.drawable.lifeos_monochrome)
                    .setContentIntent(DailyLinks.link(c,"Quiet")).setOngoing(true)
                    .setVisibility(Notification.VISIBILITY_PRIVATE).setOnlyAlertOnce(true)
                    .addAction(Notification.Action.Builder(null,"End early",trigger(c,true)).build())
                nm.notify(ALERT,n.build())
            } else nm.cancel(ALERT)
        } catch(e:Exception){
            disable(c)
            throw e
        }
    }
}

class QuietReceiver:BroadcastReceiver(){
    override fun onReceive(c:Context,intent:Intent){
        val pending=goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                runCatching{DailyQuiet.update(c,DailyStore.owner(c),skip=intent.action=="skip")}
            } finally { pending.finish() }
        }
    }
}

// No external extras or rule identifiers are trusted. Existing app and device
// locks still protect the settings sheet.
class QuietSettings:Activity(){
    override fun onCreate(saved:Bundle?){
        super.onCreate(saved)
        if(!getSystemService(KeyguardManager::class.java).isKeyguardLocked)DailyLinks.open("Quiet")
        startActivity(Intent(this,MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
        finish()
    }
}
