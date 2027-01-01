package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.Manifest
import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.*
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.widget.*
import androidx.core.app.NotificationCompat
import androidx.core.app.Person
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.lang.ref.WeakReference
import java.util.concurrent.TimeUnit
import okhttp3.*
import org.json.JSONObject

private const val CALL=4111
private const val SUMMARY=4112
private const val SERVICE=4113
private const val DM=4114
private const val CALLS="morse.incoming"
private const val MESSAGES="morse.messages"
private const val WATCH="morse.connection"
private const val GROUP="lifeos.morse"
private const val FLAGS=PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
private val Context.prefs get()=getSharedPreferences("morse.delivery",Context.MODE_PRIVATE)
private val Context.manager get()=getSystemService(NotificationManager::class.java)
private fun Context.granted() = manager.areNotificationsEnabled() &&
 (Build.VERSION.SDK_INT<33 || checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)==PackageManager.PERMISSION_GRANTED)
private fun Context.full()=Build.VERSION.SDK_INT<34 || manager.canUseFullScreenIntent()

// Only the service indicator belongs here. Keep calls and messages on their own channels.
private fun Context.indicatorSettings() = Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)
    .putExtra(Settings.EXTRA_APP_PACKAGE,packageName)
    .putExtra(Settings.EXTRA_CHANNEL_ID,WATCH)
private fun Context.indicatorChannel() {
    manager.createNotificationChannel(NotificationChannel(WATCH,"Morse connection",NotificationManager.IMPORTANCE_LOW).apply{
        description="Background status only. Turning this off keeps message and call alerts on."
        setShowBadge(false)
        setSound(null,null)
        enableVibration(false)
    })
}

internal object MorseAlerts {
    private var activity=WeakReference<Activity>(null)
    var channel:MethodChannel?=null
    var visible=false
    var current=""
    private var pending=""
    private var deadline=0L
    var screen=WeakReference<MorseIncoming>(null)
    var service=WeakReference<MorseInbox>(null)
    private var retiredAlertsCleared=false
    fun resume(a:Activity){
        // Remove the previous release's notification channel even with alerts disabled.
        if(!retiredAlertsCleared){
            runCatching {
                a.manager.cancel(4115)
                a.manager.deleteNotificationChannel("games.chess")
                a.getSharedPreferences("games",Context.MODE_PRIVATE).edit().remove("chess").apply()
                retiredAlertsCleared=true
            }
        }
        activity=WeakReference(a)
        if(pending.isNotEmpty())channel?.invokeMethod("launch",null)
    }
    fun pause(a:Activity){if(activity.get()===a) activity.clear()}
    fun request(action:String){
        pending=action
        deadline=SystemClock.elapsedRealtime()+40000
    }
    fun take():String{
        val open=pending
        pending=""
        return if(SystemClock.elapsedRealtime()<deadline)open else ""
    }
    fun clear(c:Context,id:String){
        if(id!=current)return
        current=""
        c.manager.cancel(CALL)
        screen.get()?.finish()
    }
    fun incoming(c:Context,i:Intent) {
        val foreground=activity.get()?:return
        if(!visible&&!c.getSystemService(KeyguardManager::class.java).isKeyguardLocked)
            runCatching{foreground.startActivity(i)}
    }
    fun handle(a:Activity,call:MethodCall,r:MethodChannel.Result){
        val cfg=a.prefs
        when(call.method){
            "take"->{r.success(take());return}
            "visible"->{visible=call.arguments==true;r.success(null);return}
            "forget","disable"->{
                if(call.method=="disable")cfg.edit().putBoolean("enabled",false).apply()
                else cfg.edit().remove("key").remove("origin").apply()
                pending="";visible=false
                a.stopService(Intent(a,MorseInbox::class.java))
                clear(a,current)
                a.manager.activeNotifications.filter{it.id==DM || it.id==SUMMARY}.forEach{a.manager.cancel(it.tag,it.id)}
            }
            "indicator"->{
                a.indicatorChannel()
                runCatching{a.startActivity(a.indicatorSettings())}.onFailure{
                    runCatching{a.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE,a.packageName))}
                }
            }
            "settings"->{
                val intent=if(!a.granted()||Build.VERSION.SDK_INT<34)
                    Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE,a.packageName)
                else Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT,Uri.parse("package:"+a.packageName))
                runCatching{a.startActivity(intent)}
            }
            "enable","bind"->{
                val base=call.argument<String>("origin").orEmpty()
                val key=call.argument<String>("key").orEmpty()
                if(Uri.parse(base).scheme!="https"||!key.matches(Regex("[a-zA-Z0-9_-]{32,256}"))){r.error("config","Check server",null);return}
                val editor=cfg.edit().putString("origin",base).putString("key",key)
                if(call.method=="enable")editor.putBoolean("enabled",true)
                editor.apply()
                if(cfg.getBoolean("enabled",true)&&a.granted()){
                    runCatching{a.startForegroundService(Intent(a,MorseInbox::class.java))}.onFailure{
                        r.error("start","Open LifeOS to start alerts",null);return
                    }
                }
            }
            "status"->Unit
            else->{r.notImplemented();return}
        }
        r.success(mapOf("enabled" to cfg.getBoolean("enabled",true),"allowed" to a.granted(),"full" to a.full(),"running" to (service.get()!=null)))
    }
}

class MorseInbox:Service(){
    private val handler=Handler(Looper.getMainLooper())
    private val http=OkHttpClient.Builder().followRedirects(false).followSslRedirects(false)
        .pingInterval(28,TimeUnit.SECONDS).build()
    private var socket:WebSocket?=null
    private var foreground=false
    private var retry=1
    private val unread=mutableMapOf<String,Int>()
    private val latest=mutableMapOf<String,Long>()
    private var lastAlert=0L
    private val deliver=Runnable{showMessages()}
    override fun onBind(intent:Intent?)=null
    override fun onCreate(){
        super.onCreate()
        MorseAlerts.service=WeakReference(this)
        indicatorChannel()
        manager.createNotificationChannel(NotificationChannel(MESSAGES,"Morse messages",NotificationManager.IMPORTANCE_DEFAULT))
        manager.createNotificationChannel(NotificationChannel(CALLS,"Incoming Morse calls",NotificationManager.IMPORTANCE_HIGH).apply{
            enableVibration(true)
            setSound(Settings.System.DEFAULT_RINGTONE_URI,android.media.AudioAttributes.Builder().setUsage(android.media.AudioAttributes.USAGE_NOTIFICATION_RINGTONE).build())
        })
    }
    private fun link(key:String)=PendingIntent.getActivity(this,0,Intent(this,MorseOpen::class.java)
        .setAction(key).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),FLAGS)
    override fun onStartCommand(intent:Intent?,flags:Int,startId:Int):Int{
        if(!foreground){
            val settings=PendingIntent.getActivity(this,SERVICE,indicatorSettings(),FLAGS)
            val note=NotificationCompat.Builder(this,WATCH).setSmallIcon(R.drawable.lifeos_monochrome)
                .setContentTitle("Morse connection")
                .setContentText("Tap to hide this status. Calls and messages stay on.")
                .setContentIntent(settings).setOnlyAlertOnce(true).setShowWhen(false)
                .setCategory(NotificationCompat.CATEGORY_SERVICE).setPriority(NotificationCompat.PRIORITY_LOW)
                .setVisibility(NotificationCompat.VISIBILITY_SECRET).setSilent(true).build()
            startForeground(SERVICE,note)
            foreground=true
        }
        if(!prefs.getBoolean("enabled",true)||!granted()||!prefs.contains("key")){stopSelf();return START_NOT_STICKY}
        handler.removeCallbacks(reconnect)
        socket?.cancel();connect()
        return START_STICKY
    }
    private val reconnect=Runnable{connect()}
    private fun connect(){
        if(!prefs.contains("key")||!prefs.getBoolean("enabled",true)){stopSelf();return}
        val origin=prefs.getString("origin","").orEmpty()
        if(!origin.startsWith("https://")){stopSelf();return}
        val req=Request.Builder().url(origin+"/api/v1/hobbies/wire?bell=1")
            .header("Authorization","Morse "+prefs.getString("key","")).build()
        socket=http.newWebSocket(req,object:WebSocketListener(){
            override fun onMessage(webSocket:WebSocket,text:String){
                val msg=runCatching{JSONObject(text)}.getOrNull()?:return
                handler.post{if(socket===webSocket)handle(msg)}
            }
            override fun onFailure(webSocket:WebSocket,t:Throwable,response:Response?){
                val code=response?.code
                response?.close()
                handler.post{if(socket===webSocket){
                    if(code==401||code==403){prefs.edit().remove("key").apply();stopSelf()}
                    else later()
                }}
            }
            override fun onClosing(webSocket:WebSocket,code:Int,reason:String){webSocket.close(1000,null)}
            override fun onClosed(webSocket:WebSocket,code:Int,reason:String){handler.post{if(socket===webSocket)later()}}
        })
    }
    private fun later(){
        socket=null;MorseAlerts.clear(this,MorseAlerts.current)
        handler.removeCallbacks(reconnect)
        handler.postDelayed(reconnect,retry*1000L)
        retry=minOf(90,retry*2)
    }
    fun decline(id:String){
        if(MorseAlerts.current!=id)return
        socket?.send(JSONObject().put("op","decline").put("call",id).toString())
        MorseAlerts.clear(this,id)
    }
    private fun handle(x:JSONObject){
        val id=x.optString("call")
        val thread=x.optString("thread")
        when(x.optString("event")){
            "ready"->retry=1
            "ping"->socket?.send("{\"op\":\"pong\"}")
            "ring"->if(id.isNotEmpty()&&id!=MorseAlerts.current)ring(id,x.optLong("until"))
            "clear"->MorseAlerts.clear(this,id)
            "read"->{unread.remove(thread);manager.cancel(thread,DM);queue()}
            "summary"->{
                unread.clear()
                x.optJSONArray("groups")?.let{groups->for(i in 0 until groups.length()){
                    val row=groups.getJSONObject(i)
                    upsert(row)
                }}
                manager.activeNotifications.filter{it.id==DM&&!unread.containsKey(it.tag)}.forEach{manager.cancel(it.tag,DM)}
                queue()
            }
            "unread"->{upsert(x);queue()}
        }
    }
    private fun upsert(x:JSONObject){
        val k=x.optString("thread")
        if(k.isNotEmpty()){unread[k]=x.optInt("count");latest[k]=x.optLong("id")}
    }
    private fun queue(){
        MorseAlerts.channel?.invokeMethod("changed",null)
        if(!handler.hasCallbacks(deliver))handler.postDelayed(deliver,1100L)
    }
    private fun showMessages(){
        if(unread.isEmpty()){manager.cancel(SUMMARY);return}
        var audible=SystemClock.elapsedRealtime()-lastAlert>=30000L||lastAlert==0L
        for((key,count)in unread){
            val seq=latest[key]?:continue
            if(seq<=prefs.getLong("sent."+key,0))continue
            val msg=if(count==1)"One new message" else "$count new messages"
            val note=NotificationCompat.Builder(this,MESSAGES).setSmallIcon(R.drawable.lifeos_monochrome)
                .setContentTitle("Morse chat").setContentText(msg).setNumber(count)
                .setGroup(GROUP).setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
                .setOnlyAlertOnce(true).setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
                .setAutoCancel(true).setContentIntent(link("dm:"+key)).setSilent(!audible).build()
            if(!granted())return
            manager.notify(key,DM,note)
            prefs.edit().putLong("sent."+key,seq).apply()
            if(audible){lastAlert=SystemClock.elapsedRealtime();audible=false}
        }
        if(unread.size>1)manager.notify(SUMMARY,NotificationCompat.Builder(this,MESSAGES)
            .setSmallIcon(R.drawable.lifeos_monochrome).setContentTitle("Morse chat")
            .setContentText("${unread.values.sum()} messages in ${unread.size} conversations")
            .setGroup(GROUP).setGroupSummary(true).setSilent(true).setContentIntent(link("chat")).build())
        else manager.cancel(SUMMARY)
    }
    private fun ring(id:String,until:Long){
        val ttl=(until-System.currentTimeMillis()).coerceIn(1000L,40000L)
        MorseAlerts.current=id
        val show=Intent(this,MorseIncoming::class.java).setAction(id).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        val display=PendingIntent.getActivity(this,CALL,show,FLAGS)
        val reject=PendingIntent.getBroadcast(this,CALL,Intent(this,MorseDecline::class.java).setAction(id),FLAGS)
        val caller=Person.Builder().setName("Incoming Morse call").setImportant(true).build()
        val b=NotificationCompat.Builder(this,CALLS).setSmallIcon(R.drawable.lifeos_monochrome)
            .setStyle(NotificationCompat.CallStyle.forIncomingCall(caller,reject,link(id)))
            .setContentText("Morse signals only").setContentIntent(display).setOngoing(true)
            .setCategory(NotificationCompat.CATEGORY_CALL).setPriority(NotificationCompat.PRIORITY_MAX)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE).setTimeoutAfter(ttl)
        if(full())b.setFullScreenIntent(display,true)
        if(granted())manager.notify(CALL,b.build())
        MorseAlerts.incoming(this,show)
        handler.postDelayed({MorseAlerts.clear(this,id)},ttl)
    }
    override fun onDestroy(){
        handler.removeCallbacksAndMessages(null)
        socket?.cancel();socket=null
        MorseAlerts.clear(this,MorseAlerts.current)
        MorseAlerts.service.clear()
        super.onDestroy()
    }
}

class MorseDecline:BroadcastReceiver(){
    override fun onReceive(c:Context,i:Intent){MorseAlerts.service.get()?.decline(i.action.orEmpty())}
}

// All entry points are explicit, immutable PendingIntents into private activities.
// Only the authenticated client can exchange the pending ID for an accepted call.
class MorseOpen:Activity(){
    override fun onCreate(savedInstanceState:Bundle?){
        super.onCreate(savedInstanceState)
        val key=intent.action.orEmpty()
        if(savedInstanceState==null&&(key=="chat"||key.startsWith("dm:")||key==MorseAlerts.current)){
            MorseAlerts.request(key)
            if(key==MorseAlerts.current)MorseAlerts.clear(this,key)
            startActivity(Intent(this,MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
        }
        finish()
    }
}
class MorseIncoming:Activity(){
    override fun onCreate(savedInstanceState:Bundle?){
        super.onCreate(savedInstanceState)
        val id=intent.action.orEmpty()
        if(id.isEmpty()||MorseAlerts.current!=id){finish();return}
        MorseAlerts.screen=WeakReference(this)
        setShowWhenLocked(true);setTurnScreenOn(true)
        val dark=Color.rgb(14,22,27)
        val mint=Color.rgb(99,218,181)
        val amber=Color.rgb(250,190,101)
        val unit=resources.displayMetrics.density
        fun dp(v:Int)=(v*unit).toInt()
        val view=LinearLayout(this).apply{
            orientation=LinearLayout.VERTICAL;gravity=Gravity.CENTER
            setPadding(dp(20),dp(26),dp(20),dp(28))
            background=GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,intArrayOf(Color.rgb(54,44,30),dark))
        }
        fun label(s:String,size:Float,color:Int)=TextView(this).apply{
            text=s;textSize=size;gravity=Gravity.CENTER;setTextColor(color);setPadding(0,dp(8),0,dp(8))
        }
        view.addView(label("— · —    ·    — · — —",24f,amber))
        view.addView(label("Incoming Morse call",28f,Color.WHITE))
        view.addView(label("Signals only · Saved to your conversation",14f,Color.LTGRAY))
        val actions=LinearLayout(this).apply{gravity=Gravity.CENTER;setPadding(0,dp(55),0,0)}
        fun action(s:String,color:Int,f:()->Unit){
            val b=Button(this).apply{
                text=s;isAllCaps=false;textSize=17f;setTextColor(dark)
                background=GradientDrawable().apply{setColor(color);cornerRadius=dp(30).toFloat()}
                setOnClickListener{f()}
            }
            actions.addView(b,LinearLayout.LayoutParams(dp(122),dp(60)).apply{setMargins(dp(6),0,dp(6),0)})
        }
        action("Decline",Color.rgb(255,145,150)){MorseAlerts.service.get()?.decline(id);finish()}
        action("Accept",mint){
            if(MorseAlerts.current==id)startActivity(Intent(this,MorseOpen::class.java).setAction(id))
            finish()
        }
        view.addView(actions)
        setContentView(ScrollView(this).apply{isFillViewport=true;addView(view)})
    }
    override fun onDestroy(){if(MorseAlerts.screen.get()===this)MorseAlerts.screen.clear();super.onDestroy()}
}
