package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.Notification
import android.app.NotificationManager
import android.app.NotificationChannel
import android.app.KeyguardManager
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.graphics.BitmapFactory
import android.net.Uri
import android.service.quicksettings.TileService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import android.widget.RemoteViews
import io.flutter.plugin.common.MethodChannel

// Launcher cards default to shortcuts. Only a per-widget explicit opt-in can
// expose summary data. No bearer token, title, amount or image is persisted.
internal object Glances {
    private val types = mapOf(
        "health" to HealthGlance::class.java,
        "daily" to DailyGlance::class.java,
        "limits" to LimitsGlance::class.java,
        "music" to MusicGlance::class.java,
        "learning" to AcademyGlance::class.java,
        "markets" to MarketsGlance::class.java,
        "projects" to ProjectsGlance::class.java,
        "finance" to FinanceGlance::class.java,
        "forecasts" to ForecastGlance::class.java
    )
    private val labels = mapOf(
        "health" to listOf("Health","Water","Meal","#6AE4AF"),
        "limits" to listOf("Limits","Limits","Open","#91ADFF"),
        "daily" to listOf("Daily","Focus","Agenda","#72DCCF"),
        "music" to listOf("Music","Player","Library","#EFA7FA"),
        "learning" to listOf("Academy","Cards","Study","#B8BDFF"),
        "markets" to listOf("Markets","Watchlist","Explore","#87C5FF"),
        "projects" to listOf("Projects","My tasks","Open","#C7ADFF"),
        "finance" to listOf("Finance","Expense","Open","#8DE5BD"),
        "forecasts" to listOf("Forecast","Weather","Open","#AFDFFF")
    )
    private var channel:MethodChannel?=null
    private val snapshots=mutableMapOf<String,Map<*,*>>()
    private val clock=Handler(Looper.getMainLooper())
    private var observing=false
    private val tileState=mutableMapOf<String,Long>()
    private val tileTypes=mapOf("focus" to DailyTile::class.java,"timer" to ActivityTimerTile::class.java,"shield" to ShieldTile::class.java)
    fun tileActive(c:Context,key:String)=!locked(c)&&(tileState[key]?:0L)>System.currentTimeMillis()
    private fun updateTile(c:Context,key:String,end:Long){
        val type=tileTypes[key]?:return
        tileState[key]=end
        TileService.requestListeningState(c,ComponentName(c,type))
    }
    private const val CHANGE="co.gabber.expenseledger.GLANCE"
    private fun prefs(c:Context)=c.getSharedPreferences("lifeos.widget.keys",Context.MODE_PRIVATE)
    private fun locked(c:Context)=c.getSystemService(KeyguardManager::class.java).isKeyguardLocked
    private var sleeping=false
    private var availability="Open LifeOS"
    private val issues=mutableMapOf<String,String>()
    private fun registered(c:Context,key:String):IntArray {
        val component=types[key] ?:return intArrayOf()
        return AppWidgetManager.getInstance(c).getAppWidgetIds(ComponentName(c,component))
    }
    fun valid(s:String):Boolean {
        val p=s.split("/")
        return p.size==3 && p[0]=="mini" && types.containsKey(p[1]) && p[2] in setOf("left","right","open")
    }
    private fun notify(c:Context){
        channel?.invokeMethod("visible",active(c))
    }
    private fun active(c:Context)=types.keys.filter { key ->
        registered(c,key).any { prefs(c).getBoolean("shown.$it",false) }
    }
    private var liveClock:Map<*,*>?=null
    private const val CLOCK_ID=7782
    private fun timer(c:Context,p:Map<*,*>?){
        val manager=c.getSystemService(NotificationManager::class.java)
        liveClock=null
        val now=System.currentTimeMillis()
        val until=(p?.get("until") as? Number)?.toLong()?:0L
        val elapsed=(p?.get("countFrom") as? Number)?.toLong()?:0L
        val end=(p?.get("end") as? Number)?.toLong()?:0L
        val stamp=(p?.get("stamp") as? Number)?.toLong()?:0L
        val ttl=if(end>0)minOf(end,until)-now else until-now
        if(p==null||ttl<=0||stamp<=0||!manager.areNotificationsEnabled()){
            manager.cancel(CLOCK_ID)
            return
        }
        runCatching {
            val channel="daily.clock"
            manager.createNotificationChannel(NotificationChannel(channel,"Daily timer controls",NotificationManager.IMPORTANCE_LOW))
            val n=Notification.Builder(c,channel).setOngoing(true).setOnlyAlertOnce(true)
                .setSmallIcon(R.drawable.lifeos_monochrome).setContentTitle(p["title"] as? String?:"Daily timer")
                .setCategory(Notification.CATEGORY_REMINDER).setVisibility(Notification.VISIBILITY_SECRET)
                .setContentIntent(DailyLinks.link(c,"Focus")).setTimeoutAfter(ttl)
            if(end>0)n.setWhen(if(elapsed>0)elapsed else end).setUsesChronometer(true).setChronometerCountDown(elapsed<=0)
            for((i,op)in listOf("left","right").withIndex()){
                val action=Intent(c,DailyGlance::class.java).setAction(CHANGE)
                    .setData(Uri.parse("lifeos-widget://timer/$op/$stamp")).putExtra("id",-77)
                    .putExtra("op",op).putExtra("stamp",stamp)
                val pending=PendingIntent.getBroadcast(c,7800+i,action,PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
                n.addAction(Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource(c,R.drawable.lifeos_monochrome),p[op] as String,pending).build())
            }
            manager.notify(CLOCK_ID,n.build())
            liveClock=p
        }
    }
    fun clear(c:Context,forget:Boolean=false){
        undoUntil=0L
        timer(c,null)
        snapshots.clear()
        issues.clear()
        availability="Open LifeOS"
        tileTypes.keys.forEach{updateTile(c,it,0L)}
        if(forget)prefs(c).edit().clear().apply()
        clock.removeCallbacksAndMessages(null)
        types.keys.forEach { render(c,it) }
    }
    private fun expire(c:Context){
        clock.removeCallbacksAndMessages(null)
        val now=System.currentTimeMillis()
        val expired=snapshots.filterValues{((it["until"] as? Number)?.toLong()?:0L)<=now}.keys
        expired.forEach {snapshots.remove(it);render(c,it)}
        val end=snapshots.values.mapNotNull{(it["until"] as? Number)?.toLong()}.minOrNull()?:return
        clock.postDelayed({expire(c)},(end-now).coerceIn(50L,1800000L))
    }
    fun attach(c:Context,bus:MethodChannel){
        channel?.setMethodCallHandler(null)
        channel=bus
        clear(c)
        bus.setMethodCallHandler{call,result->
            when(call.method){
                "visible"->{result.success(active(c));return@setMethodCallHandler}
                "close"->clear(c)
                "status"->{
                    availability=when(call.arguments as? String){"login"->"Sign in";"locked"->"Locked";"offline"->"Offline";else->"Open to refresh"}
                    for(key in types.keys)if(!snapshots.containsKey(key))render(c,key)
                }
                "clock"->timer(c,call.arguments as? Map<*,*>)
                "clockPermission"->{
                    result.success(c.getSystemService(NotificationManager::class.java).areNotificationsEnabled())
                    return@setMethodCallHandler
                }
                "tile"->{
                    val key=call.argument<String>("type").orEmpty()
                    val end=if(call.argument<Boolean>("active")==true)call.argument<Number>("until")?.toLong()?:0L else 0L
                    if(key!="shield")updateTile(c,if(key=="focus")"timer" else "focus",0L)
                    updateTile(c,key,end)
                }
                "update"->{
                    val k=call.argument<String>("id").orEmpty()
                    val p=call.arguments as? Map<*,*>
                    if(types.containsKey(k)&&p!=null){
                        if((p["until"] as? Number)?.toLong()?.let{it>System.currentTimeMillis()}==true) snapshots[k]=p else snapshots.remove(k)
                        val reason=p["state"] as? String
                        if(reason in setOf("Offline","Locked","Sign in","No data"))issues[k]=reason!! else issues.remove(k)
                        render(c,k)
                        expire(c)
                    }
                }
                else->{result.notImplemented();return@setMethodCallHandler}
            }
            result.success(null)
        }
        if(!observing){
            val receiver=object:BroadcastReceiver(){
                override fun onReceive(context:Context,intent:Intent){
                    sleeping=intent.action==Intent.ACTION_SCREEN_OFF
                    DailySummary.refresh(c)
                    types.keys.forEach{render(c,it)}
                    if(!sleeping)notify(c)
                }
            }
            val filter=IntentFilter(Intent.ACTION_SCREEN_OFF).apply{addAction(Intent.ACTION_USER_PRESENT);addAction(Intent.ACTION_SCREEN_ON)}
            if(Build.VERSION.SDK_INT>=33)c.registerReceiver(receiver,filter,Context.RECEIVER_NOT_EXPORTED) else c.registerReceiver(receiver,filter)
            observing=true
        }
    }
    private var undoUntil=0L
    private val waterClock=Handler(Looper.getMainLooper())
    fun hasUndo(c:Context)=!locked(c)&&!sleeping&&SystemClock.elapsedRealtime()<undoUntil
    fun water(c:Context,undo:Boolean,complete:(String)->Unit) {
        val bus=channel
        if(bus==null||locked(c)||sleeping){complete("open");return}
        var settled=false
        fun finish(outcome:String){
            if(settled)return
            settled=true
            val app=c.applicationContext
            if(outcome=="saved"){
                undoUntil=SystemClock.elapsedRealtime()+15000L
                waterClock.postDelayed({
                    TileService.requestListeningState(app,ComponentName(app,WaterTile::class.java))
                },15100L)
            }else if(outcome=="undone"||outcome=="expired")undoUntil=0L
            if(outcome!="open"&&!locked(app)){
                val status=when(outcome){
                    "saved"->"Water logged · tap Undo within 15 seconds"
                    "undone"->"Water entry removed"
                    "busy"->"Saving water…"
                    "expired"->"Water action expired"
                    else->"Check Health before trying again"
                }
                android.widget.Toast.makeText(app,status,android.widget.Toast.LENGTH_SHORT).show()
            }
            complete(outcome)
        }
        waterClock.postDelayed({finish("unconfirmed")},18000L)
        bus.invokeMethod("quickWater",undo,object:MethodChannel.Result{
            override fun success(result:Any?)=finish(result as? String ?: "unconfirmed")
            override fun error(errorCode:String,errorMessage:String?,errorDetails:Any?)=finish("unconfirmed")
            override fun notImplemented()=finish("open")
        })
    }
    fun change(c:Context,key:String,id:Int,op:String,stamp:Long){
        if(locked(c)||sleeping)return
        if(key=="daily"&&id== -77&&op in setOf("left","right")){
            val p=liveClock?:return
            val now=System.currentTimeMillis()
            if((p["stamp"] as? Number)?.toLong()!=stamp||((p["until"] as? Number)?.toLong()?:0L)<=now)return
            val end=(p["end"] as? Number)?.toLong()?:0L
            if(end>0&&end<=now)return
            channel?.invokeMethod("action",mapOf("id" to key,"action" to op,"label" to p[op],"stamp" to stamp,"clock" to true))
            return
        }
        if(id !in registered(c,key))return
        if(op=="style"){
            val p=prefs(c)
            p.edit().putInt("style.$id",(p.getInt("style.$id",0)+1)%3).apply()
            render(c,key)
            return
        }
        if(op=="config"){
            val p=prefs(c)
            val show=!p.getBoolean("shown.$id",false)
            p.edit().putBoolean("shown.$id",show).apply()
            render(c,key)
            notify(c)
            return
        }
        if(op in setOf("left","right")&&key in setOf("health","music","daily","learning","markets","limits","projects")&&prefs(c).getBoolean("shown.$id",false)){
            val row=snapshots[key]?:return
            if(stamp<0 || (row["stamp"] as? Number)?.toLong()!=stamp)return
            if(((row["until"] as? Number)?.toLong()?:0L)>System.currentTimeMillis()){
                if(key=="health"&&op=="left"){
                    water(c,row[op]=="Undo"){if(it=="open")android.widget.Toast.makeText(c,"Open Health to log water",android.widget.Toast.LENGTH_SHORT).show()}
                    return
                }
                channel?.invokeMethod("action",mapOf("id" to key,"action" to op,"label" to row[op],"stamp" to row["stamp"]))
            }
        }
    }
    fun render(c:Context,k:String){
        val m=AppWidgetManager.getInstance(c)
        val texts=labels[k]?:return
        for(id in registered(c,k)){
            val enabled=prefs(c).getBoolean("shown.$id",false)
            val data=snapshots[k]?.takeIf{enabled&&!sleeping&&!locked(c)&&((it["until"] as? Number)?.toLong()?:0L)>System.currentTimeMillis()}
            val options=m.getAppWidgetOptions(id)
            val compact=options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH)<255
            val height=options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_HEIGHT)
            val scale=c.resources.configuration.fontScale.coerceAtLeast(1f)
            val short=height<145*scale
            val tiny=height<120 || height<102*scale
            val rv=RemoteViews(c.packageName,R.layout.lifeos_glance)
            val style=prefs(c).getInt("style.$id",0)
            val light=style==1
            val tint=android.graphics.Color.parseColor(if(light)"#125F55" else texts[3])
            rv.setInt(R.id.glanceRoot,"setBackgroundResource",when(style){
                1->R.drawable.lifeos_glance_light
                2->R.drawable.lifeos_glance_transparent
                else->R.drawable.lifeos_glance_bg
            })
            for(text in listOf(R.id.glanceClock,R.id.glanceTitle,R.id.glanceDetail,R.id.glanceConfig)){
                rv.setTextColor(text,android.graphics.Color.parseColor(if(light)"#102C38" else "#F4FAFF"))
            }
            val hidden=locked(c)||sleeping
            val stamp=(data?.get("stamp") as? Number)?.toLong()?:-1L
            rv.setTextViewText(R.id.glanceName,texts[0])
            rv.setTextColor(R.id.glanceName,tint)
            rv.setTextViewText(R.id.glanceTitle,data?.get("title") as? String?:if(hidden)"Locked" else if(enabled)(issues[k]?:availability) else "Quick actions")
            rv.setTextViewText(R.id.glanceDetail,data?.get("detail") as? String?:if(hidden)"Unlock to view" else if(enabled)"Open LifeOS for an update" else "Show previews · Tap name for style")
            rv.setViewVisibility(R.id.glanceActions,if(tiny)View.GONE else View.VISIBLE)
            rv.setInt(R.id.glanceTitle,"setMaxLines",if(tiny||height>=170*scale)2 else 1)
            rv.setViewVisibility(R.id.glanceDetail,if(short)View.GONE else View.VISIBLE)
            rv.setTextViewText(R.id.glanceConfig,if(enabled)"Hide" else "Show")
            val art=data?.get("art") as? ByteArray
            val bitmap=if(art!=null&&!compact)BitmapFactory.decodeByteArray(art,0,art.size) else null
            rv.setViewVisibility(R.id.glanceArt,if(bitmap==null)View.GONE else View.VISIBLE)
            rv.setImageViewBitmap(R.id.glanceArt,bitmap)
            fun tap(op:String,broadcast:Boolean=false):PendingIntent{
                val flags=PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
                val request=31*id+listOf("open","config","left","right","style").indexOf(op)
                return if(broadcast)PendingIntent.getBroadcast(c,request,Intent(c,types.getValue(k)).setAction(CHANGE).setData(Uri.parse("lifeos-widget://action/$id/$op/$stamp")).putExtra("stamp",stamp).putExtra("id",id).putExtra("op",op),flags)
                else PendingIntent.getActivity(c,request,Intent(c,DailyLaunch::class.java).setAction("mini/$k/$op").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),flags)
            }
            rv.setOnClickPendingIntent(R.id.glanceRoot,tap("open"))
            rv.setContentDescription(R.id.glanceName,texts[0]+". Change widget background")
            rv.setOnClickPendingIntent(R.id.glanceName,tap("style",true))
            rv.setOnClickPendingIntent(R.id.glanceConfig,tap("config",true))
            for((index,button)in listOf(R.id.glanceLeft,R.id.glanceRight).withIndex()){
                val op=if(index==0)"left" else "right"
                val label=data?.get(op) as? String?:texts[index+1]
                val direct=when(k){
                    "health"->label in setOf("Water","Undo")
                    "music"->label in setOf("Play","Pause","Next")
                    "daily"->label in setOf("Pause","Resume","Finish")
                    "projects"->label in setOf("Done","Review","Undo","Next","Cancel")
                    "limits"->label=="Next"
                    "learning"->label in setOf("Reveal","Good","Again")
                    "markets"->label=="Next"
                    else->false
                }
                rv.setTextViewText(button,if(k=="projects"&&label=="Done")"☑ Done" else label)
                rv.setContentDescription(button,texts[0]+". "+label)
                rv.setTextColor(button,tint)
                rv.setOnClickPendingIntent(button,tap(op,direct&&data!=null))
            }
            val end=(data?.get("end") as? Number)?.toLong()?:0L
            val running=end>System.currentTimeMillis()
            rv.setViewVisibility(R.id.glanceClock,if(running)View.VISIBLE else View.GONE)
            val from=(data?.get("countFrom") as? Number)?.toLong()?:0L
            rv.setChronometerCountDown(R.id.glanceClock,from==0L)
            rv.setChronometer(R.id.glanceClock,SystemClock.elapsedRealtime()+(if(from>0)from else end)-System.currentTimeMillis(),null,running)
            rv.setContentDescription(R.id.glanceRoot,"Open "+texts[0])
            m.updateAppWidget(id,rv)
        }
    }
    fun deleted(c:Context,ids:IntArray){
        val p=prefs(c).edit()
        ids.forEach{p.remove("shown.$it").remove("style.$it")}
        p.apply()
        notify(c)
    }
}
abstract class LifeOSGlance(private val key:String):AppWidgetProvider(){
    override fun onUpdate(c:Context,m:AppWidgetManager,ids:IntArray){Glances.render(c,key)}
    override fun onAppWidgetOptionsChanged(c:Context,m:AppWidgetManager,id:Int,b:Bundle){Glances.render(c,key)}
    override fun onDeleted(c:Context,ids:IntArray){Glances.deleted(c,ids)}
    override fun onReceive(c:Context,i:Intent){
        if(i.action=="co.gabber.expenseledger.GLANCE")Glances.change(c,key,i.getIntExtra("id",-1),i.getStringExtra("op").orEmpty(),i.getLongExtra("stamp",-1L))
        else super.onReceive(c,i)
    }
}
class HealthGlance:LifeOSGlance("health")
class DailyGlance:LifeOSGlance("daily")
class MusicGlance:LifeOSGlance("music")
class AcademyGlance:LifeOSGlance("learning")
class MarketsGlance:LifeOSGlance("markets")
class ProjectsGlance:LifeOSGlance("projects")
class FinanceGlance:LifeOSGlance("finance")
class ForecastGlance:LifeOSGlance("forecasts")

class LimitsGlance:LifeOSGlance("limits")
