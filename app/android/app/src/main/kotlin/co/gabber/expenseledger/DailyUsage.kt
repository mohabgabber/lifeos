package co.gabber.expenseledger

import android.app.AlarmManager
import android.app.AppOpsManager
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Context
import android.os.BatteryManager
import android.os.Process
import java.time.*
import kotlin.math.abs
import org.json.JSONObject

internal object DailyUsage{
    fun granted(c:Context)=runCatching{
        c.getSystemService(AppOpsManager::class.java).unsafeCheckOpNoThrow(
            AppOpsManager.OPSTR_GET_USAGE_STATS,Process.myUid(),c.packageName
        )==AppOpsManager.MODE_ALLOWED
    }.getOrDefault(false)
    fun capture(c:Context,id:String,windows:List<ScheduleUsage.Window>?=null){
        if(!DailyStore.on(c,"usage")||!granted(c)||id!=DailyStore.owner(c))return
        val settings=DailyStore.prefs(c)
        val now=System.currentTimeMillis()
        val zone=ZoneId.systemDefault()
        val today=LocalDate.now(zone)
        val since=settings.getLong("since/usage",now)
        val first=maxOf(since,today.minusDays(7).atStartOfDay(zone).toInstant().toEpochMilli(),
            settings.getLong("captured",0)-36*HOUR)
        if(now<=first)return
        val events=c.getSystemService(UsageStatsManager::class.java).queryEvents(first,now)?:return
        val days=sortedMapOf<LocalDate,MutableMap<String,Double>>()
        val gaps=mutableListOf<Pair<Long,Long>>()
        val screens=if(!windows.isNullOrEmpty()&&DailyStore.on(c,"during"))mutableListOf<Pair<Long,Long>>() else null
        fun day(at:Long)=days.getOrPut(Instant.ofEpochMilli(at).atZone(zone).toLocalDate()){mutableMapOf()}
        fun increment(map:MutableMap<String,Double>,key:String,n:Double=1.0){map[key]=(map[key]?:0.0)+n}
        var screen=0L;var app="";var entered=0L;var off=0L;var last=""
        fun span(start:Long,end:Long,pkg:String?=null){
            if(start<=0||start>=end||end-start>26*HOUR)return
            if(pkg==null)screens?.add(start to end)
            var cursor=start
            while(cursor<end){
                val wall=Instant.ofEpochMilli(cursor).atZone(zone)
                val until=minOf(end,wall.withMinute(0).withSecond(0).withNano(0).plusHours(1).toInstant().toEpochMilli())
                if(until<=cursor)break
                val minutes=(until-cursor)/60000.0;val v=day(cursor)
                if(pkg==null){
                    increment(v,"screen",minutes);increment(v,"h"+wall.hour,minutes)
                // Record occupied 15-second midpoints for cross-device overlap.
                val startOfDay=wall.toLocalDate().atStartOfDay(zone).toInstant().toEpochMilli()
                var tick=(cursor-startOfDay+7499L)/15000L
                while(startOfDay+tick*15000L+7500L<until){
                    val slot="slot:"+(tick/36)
                    v[slot]=((v[slot]?.toLong()?:0L) or (1L shl (tick%36).toInt())).toDouble()
                    tick++
                }
                    if(wall.hour>=22||wall.hour<6)increment(v,"night",minutes)
                    v["longest"]=maxOf(v["longest"]?:0.0,(until-start)/60000.0)
                }else if(pkg.isNotEmpty()&&pkg.length<=170)increment(v,"app:$pkg",minutes)
                cursor=until
            }
        }
        fun closeApp(t:Long){span(entered,t,app);app="";entered=0}
        fun closeScreen(t:Long){closeApp(t);span(screen,t);screen=0;last=""}
        val event=Event()
        while(events.hasNextEvent()){
            events.getNextEvent(event)
            val t=event.timeStamp
            if(t !in first..now)continue
            when(event.eventType){
                Event.SCREEN_INTERACTIVE->{
                    if(screen==0L){screen=t;increment(day(t),"activations")}
                    if(off!=0L&&t-off in 3*HOUR..12*HOUR)gaps.add(off to t)
                    off=0L
                }
                Event.SCREEN_NON_INTERACTIVE->{closeScreen(t);off=t}
                Event.KEYGUARD_HIDDEN->{increment(day(t),"unlocks");if(screen==0L)screen=t}
                Event.KEYGUARD_SHOWN->closeScreen(t)
                Event.DEVICE_SHUTDOWN,Event.DEVICE_STARTUP->{closeScreen(t);off=0}
                Event.ACTIVITY_RESUMED->{
                    val name=event.packageName?:continue
                    if(screen==0L&&off==0L)screen=t
                    if(name==app||screen==0L)continue
                    closeApp(t)
                    if(last!=name){
                        if(last.isNotBlank())increment(day(t),"switches")
                        increment(day(t),"launches")
                        if(name.length<=160)increment(day(t),"launch:$name")
                    }
                    last=name;app=name;entered=t
                }
                Event.ACTIVITY_PAUSED,Event.ACTIVITY_STOPPED->if(event.packageName==app)closeApp(t)
            }
        }
        closeScreen(now)
        if(!granted(c)||!DailyStore.on(c,"usage"))return
        DailyStore.edit(c,id){root->
            for((date,v) in days){
                val a=date.atStartOfDay(zone).toInstant().toEpochMilli()
                if(first>a&&first>since)continue
                val end=minOf(now,date.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli())
                val duration=v.remove("screen")?:continue
                val key="usage/$date/"+zone.id
                val small=v.entries.sortedByDescending{if(it.key.startsWith("app:")||it.key.startsWith("launch:"))it.value else Double.MAX_VALUE}.take(680).associate{it.key to kotlin.math.round(it.value*100)/100}
                val breakdown=if(!DailyStore.on(c,"during")) emptyMap() else if(windows!=null) {
                    ScheduleUsage.minutes(windows,screens.orEmpty(),maxOf(a,first,settings.getLong("since/during",now)),end)
                } else {
                    // A background capture has no Planner data. Keep the last foreground totals.
                    val data=root.optJSONObject(key)?.optJSONObject("entry")?.optJSONObject("values")
                    data?.keys()?.asSequence()?.filter { it.startsWith("during:") || it=="workScreen" || it=="meetingScreen" }
                      ?.associateWith { data.getDouble(it) }.orEmpty()
                }
                root.put(key,JSONObject(entry("usage","Screen time","Android",a,end,key,
                    "value" to duration,"unit" to "min","values" to (small+breakdown))))
            }
            // Never infer rest from a screen-off interval alone. Only opt-in
            // windows with a charging sample AND an earlier alarm match qualify.
            if(DailyStore.on(c,"fallback")){
                if(c.getSystemService(BatteryManager::class.java).isCharging)root.put("fallback/charge/$now",now)
                c.getSystemService(AlarmManager::class.java).nextAlarmClock?.triggerTime?.let{root.put("fallback/alarm/$it",it)}
                val keys=root.keys().asSequence().toList()
                for((start,end) in gaps){
                    if(start<settings.getLong("since/fallback",now))continue
                    if(keys.none{it.startsWith("fallback/charge/")&&root.optLong(it) in start..end}||
                        keys.none{it.startsWith("fallback/alarm/")&&abs(root.optLong(it)-end)<45*60000L}) continue
                    val key="fallback/night/$start"
                    root.put(key,JSONObject(entry("sleep","Possible sleep","Screen, charging and alarm",start,end,key,
                        "confidence" to "low estimate")))
                }
            }
        }
        if(DailyStore.owner(c)==id)settings.edit().putLong("captured",now).apply()
    }
}
