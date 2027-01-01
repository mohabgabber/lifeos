package co.gabber.expenseledger

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.health.connect.client.PermissionController
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

internal class DailyBridge(private val c:Activity){
    private val scope=CoroutineScope(Dispatchers.Main+SupervisorJob())
    private var waiting:(()->Unit)?=null
    private val pulse by lazy{WorkoutPulse(c)}
    private val request=8249
    // Take this on the main dispatcher in channel arrival order before IO.
    private val quietChanges=Mutex()
    private fun calendar()=c.checkSelfPermission(Manifest.permission.READ_CALENDAR)==PackageManager.PERMISSION_GRANTED
    private suspend fun granted(k:String):Boolean=when(k){
        "usage"->DailyUsage.granted(c)
        "calendar"->calendar()
        "sleep","movement"->StepCounterService.permitted(c)
        "fallback","during"->DailyStore.on(c,"usage")&&DailyUsage.granted(c)
        else->DailyHealth.client(c)?.permissionController?.getGrantedPermissions()?.any{it in DailyHealth.permissions(k)}==true
    }
    private suspend fun state(id:String):Map<String,Any>{
        val own=DailyStore.owner(c)==id
        val enabled=DailyStore.sources.associateWith{k->own&&DailyStore.on(c,k)&&runCatching{granted(k)}.getOrDefault(false)}
        return enabled+DailyQuiet.state(c,id)+DailySync.status(c,id)+mapOf(
            "limitsActive" to (own&&FocusWindow.enforcing),
            "places" to (own&&DailyStore.prefs(c).contains("placeHistory")),
            "locationRunning" to DailyPlaces.running(id),
            "background" to runCatching{granted("background")}.getOrDefault(false),
            "healthAvailable" to runCatching{DailyHealth.client(c)!=null}.getOrDefault(false),"overlay" to Settings.canDrawOverlays(c),"usageAccess" to DailyUsage.granted(c))
    }
    fun handle(call:MethodCall,r:MethodChannel.Result){
        if(call.method=="reset"||call.method=="stopPulse"){
            pulse.stop()
            if(call.method=="stopPulse"){r.success(null);return}
        }
        if(call.method=="wellbeingNotice"){
            val label=call.argument<String>("label").orEmpty()
            val id=call.argument<String>("id").orEmpty()
            r.success(runCatching{WellbeingNotice.show(c,label,id)}.getOrDefault(false))
            return
        }
        if(call.method=="wellbeingActive"){
            scope.launch {
                val active=kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO){
                    runCatching{WellbeingNotice.active(c)}.getOrDefault(false)
                }
                r.success(active)
            }
            return
        }
        if(call.method=="wellbeingPermission"){
            if(android.os.Build.VERSION.SDK_INT>=33 && c.checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)!=android.content.pm.PackageManager.PERMISSION_GRANTED)
                c.requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS),7123)
            r.success(null);return
        }
        if(call.method=="pulse"){
            try{
                if(call.argument<Boolean>("ask")==true&&pulse.supported()&&!pulse.granted()&&waiting==null){
                    waiting={r.success(mapOf("granted" to pulse.granted(),"sensor" to true))}
                    c.requestPermissions(arrayOf(pulse.permission),request)
                }else r.success(pulse.read())
            }catch(_:Exception){waiting=null;r.error("pulse","Heart sensor unavailable",null)}
            return
        }
        if(call.method=="bell"){
            runCatching {
                val tone=android.media.ToneGenerator(android.media.AudioManager.STREAM_MUSIC,30)
                tone.startTone(android.media.ToneGenerator.TONE_PROP_ACK,300)
                android.os.Handler(c.mainLooper).postDelayed({tone.release()},500)
            }
            r.success(null);return
        }
        if(call.method=="routeUpgrade"){
            val current=DailyStore.owner(c)
            r.success(DailyPlaces.enabled(c,current)&&(!DailyRoute.on(c)||DailyStore.prefs(c).getString("routeState","")=="Reopen Daily to reconnect"))
            return
        }
        if(call.method=="shortcutLimit"){
            r.success(c.getSystemService(android.content.pm.ShortcutManager::class.java).maxShortcutCountPerActivity); return
        }
        if(call.method=="configureShortcuts"){
            val keys=(call.arguments as? List<*>)?.filterIsInstance<String>().orEmpty()
            r.success(runCatching { DailyLinks.configure(c,keys) }.getOrDefault(false));return
        }
        if(call.method=="shortcut"){r.success(DailyLinks.take(c));return}
        if(call.method=="reset" || call.method=="hideDashboard"){
            runCatching { DailySync.stop(c) }
            runCatching { DailyWidgetSync.forget(c) }
            runCatching { DailySummary.clear(c) }
            runCatching { Glances.clear(c, true) }
            if(call.method=="hideDashboard"){r.success(null);return}
            scope.launch{quietChanges.withLock{withContext(Dispatchers.IO){DailyStore.clear(c)}};r.success(null)}
            return
        }
        val id=call.argument<String>("owner").orEmpty()
        if(!id.matches(Regex("[a-f0-9]{64}"))){r.error("owner","Open Daily again.",null);return}
        if(call.method=="widgetEnroll"){
            scope.launch {
                runCatching { DailyWidgetSync.enable(c.applicationContext,call) }
                    .onSuccess { r.success(null) }
                    .onFailure { r.error("widget","Could not schedule widget refresh.",null) }
            }
            return
        }
        if(call.method=="dashboard"){
            runCatching {
                val configured = DailyWidgetSync.reconcile(c,call.argument<String>("binding"))
                DailySummary.update(c,call)
                mapOf("configured" to configured)
            }
                .onSuccess { r.success(it) }
                .onFailure { r.error("widget","Open Daily to refresh the widget.",null) }
            return
        }
        val k=call.argument<String>("source").orEmpty()
        val on=call.argument<Boolean>("on")==true
        fun applyChange(asked:Boolean){
            scope.launch{
                try{
                    when(call.method){
                        "automatic"->withContext(Dispatchers.IO){DailySync.configure(c,id,call)}
                    "toggle"->{
                            require(k in DailyStore.sources || (k=="background" && on && DailyHealth.supports(c)))
                            if(on&&!granted(k)){
                                if(asked||k=="fallback"||k=="during"){r.success(state(id));return@launch}
                                check(waiting==null)
                                val permissions=when(k){
                                    "calendar"->setOf(Manifest.permission.READ_CALENDAR)
                                    "movement","sleep"->setOf(Manifest.permission.ACTIVITY_RECOGNITION)
                                    else->DailyHealth.permissions(k)
                                }
                                waiting={applyChange(true)}
                                when{
                                    k=="usage"->c.startActivityForResult(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS),request)
                                    k in listOf("calendar","movement","sleep")||Build.VERSION.SDK_INT>=34->c.requestPermissions(permissions.toTypedArray(),request)
                                    else->c.startActivityForResult(PermissionController.createRequestPermissionResultContract().createIntent(c,permissions),request)
                                }
                                return@launch
                            }
                            if(k!="background")withContext(Dispatchers.IO){DailyStore.toggle(c,id,k,on)}
                        }
                        "collect"->{
                            val data=withContext(Dispatchers.IO){
                                val out=mutableListOf<DailyData>()
                                if(id==DailyStore.owner(c)){
                                    runCatching{
                                        val windows=call.argument<List<Map<String,Any>>>("windows")
                                        DailyUsage.capture(c,id,windows?.let { ScheduleUsage.parse(it) })
                                    }
                                    runCatching{out.addAll(DailyPlaces.recent(c,id))}
                                    if(DailyStore.on(c,"calendar")&&calendar())runCatching{out.addAll(DailyHealth.calendar(c))}
                                    if(call.argument<Boolean>("body")==true)runCatching{
                                        DailyHealth.client(c)?.let{out.addAll(DailyHealth.collect(c,it))}
                                    }
                                }
                                if(id!=DailyStore.owner(c))emptyMap() else mapOf("items" to out,"signals" to DailyStore.summary(c,id))
                            }
                            r.success(data);return@launch
                        }
                        "overlay"->c.startActivity(Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,Uri.parse("package:"+c.packageName)))
                        "limitIcons"->{
                            require(id==DailyStore.owner(c))
                            val names=call.argument<List<String>>("targets").orEmpty().distinct().take(40)
                            val images=withContext(Dispatchers.IO){
                                val installed=FocusWindow.installed(c)
                                names.filter{it in installed}.mapNotNull { pkg ->
                                    runCatching{
                                        val icon=c.packageManager.getApplicationIcon(pkg)
                                        val image=android.graphics.Bitmap.createBitmap(64,64,android.graphics.Bitmap.Config.ARGB_8888)
                                        try{
                                            icon.setBounds(0,0,64,64)
                                            icon.draw(android.graphics.Canvas(image))
                                            val bytes=java.io.ByteArrayOutputStream()
                                            check(image.compress(android.graphics.Bitmap.CompressFormat.PNG,100,bytes))
                                            pkg to bytes.toByteArray()
                                        }finally{image.recycle()}
                                    }.getOrNull()
                                }.toMap()
                            }
                            r.success(images);return@launch
                        }
                        "boundaryApps"->{
                            val apps=withContext(Dispatchers.IO){FocusWindow.installed(c)}
                            r.success(mapOf("apps" to apps));return@launch
                        }
                        "stopFocus","stopBoundaries"->{
                            if (DailyStore.owner(c)==id && call.method=="stopBoundaries")DailyStore.prefs(c).edit().remove(DailyPrivate.SCHEDULE).remove("limitAccess").apply()
                            if (DailyStore.owner(c)==id && FocusWindow.running)
                                c.startService(Intent(c,FocusWindow::class.java).setAction(call.method).putExtra("owner",id))
                        }
                        "boundaries"->{
                            require(id==DailyStore.owner(c)&&DailyStore.on(c,"usage")&&DailyUsage.granted(c))
                            require(Settings.canDrawOverlays(c))
                            val limits=call.argument<Map<String,Int>>("limits").orEmpty()
                            val apps=withContext(Dispatchers.IO){FocusWindow.installed(c)}
                            require(limits.size in 1..100 && limits.all{it.key in apps&&it.value in 1..1440})
                            val days=call.argument<List<Int>>("days").orEmpty()
                            require(days.size in 1..7 && days.all{it in 1..7})
                            val from=call.argument<Int>("from")?:0
                            val to=call.argument<Int>("to")?:0
                            require(from in 0..23 && to in 0..23)
                            val plan=Intent(c,FocusWindow::class.java)
                                .putExtra("mode","Boundaries")
                                .putExtra("groups",call.argument<String>("groups").orEmpty())
                                .putExtra("owner",id)
                                .putStringArrayListExtra("blocked",ArrayList(limits.keys))
                                .putExtra("days",days.toIntArray())
                                .putExtra("repeat",call.argument<Boolean>("repeat")==true)
                                .putExtra("puzzle",call.argument<Boolean>("puzzle")==true)
                                .putExtra("reminder",call.argument<String>("reminder").orEmpty().take(140))
                                .putExtra("from",from)
                                .putExtra("to",to)
                            limits.forEach{ (pkg,n)->plan.putExtra("max/$pkg",n) }
                            val restore=call.argument<Boolean>("reboot")==true && plan.getBooleanExtra("repeat",false)
                            if(restore)require(c.getSystemService(android.app.NotificationManager::class.java).areNotificationsEnabled())
                            withContext(Dispatchers.IO){
                                val ticket=call.argument<String>("limitsTicket").orEmpty()
                                  if(ticket.isNotEmpty())DailyPrivate.set(c,id,"limitAccess",org.json.JSONObject().put("ticket",ticket))
                                  if(restore)DailyPrivate.remember(c,id,plan)
                                else if(id==DailyStore.owner(c))DailyStore.prefs(c).edit().remove(DailyPrivate.SCHEDULE).commit()
                            }
                            check(id==DailyStore.owner(c))
                            try { c.startForegroundService(plan) } catch(e:Exception){
                                DailyStore.prefs(c).edit().remove(DailyPrivate.SCHEDULE).apply()
                                throw e
                            }
                        }
                        "focus"->{
                            require(id==DailyStore.owner(c)&&DailyStore.on(c,"usage")&&DailyUsage.granted(c))
                            val apps=withContext(Dispatchers.IO){FocusWindow.installed(c)}
                            val list=call.argument<List<String>>("blocked").orEmpty().filter{it in apps}
                            require(list.isNotEmpty())
                            val mode=call.argument<String>("strength")?:"Gentle"
                            require(mode=="Gentle" || ((mode=="Strict" || mode=="Deep focus") && Settings.canDrawOverlays(c)))
                            c.startForegroundService(Intent(c,FocusWindow::class.java)
                                .putExtra("owner",id)
                                .putStringArrayListExtra("blocked",ArrayList(list))
                                .putExtra("mode",mode)
                                .putExtra("delay",call.argument<Int>("delay")?:15)
                                .putExtra("minutes",call.argument<Int>("minutes")?:25))
                        }
                        "quietSettings"->c.startActivity(Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS))
                        "quietAlerts"->c.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE,c.packageName))
                        "quietSave","quietSync","quietSkip"->quietChanges.withLock { withContext(Dispatchers.IO){
                            if(call.method=="quietSave"){
                                val selected=call.argument<List<String>>("selected").orEmpty().toSet()
                                DailyQuiet.approve(c,id,selected)
                            }
                            DailyQuiet.update(c,id,call.argument<List<Map<String,Any>>>("times"),call.method=="quietSkip")
                        }}
                        "routeStatus"->{
                            val bound=id==DailyStore.owner(c)
                            r.success(mapOf("bound" to bound,"enabled" to DailyPlaces.enabled(c,id),"configured" to (bound&&DailyRoute.on(c)),
                                "retry" to (bound&&DailyStore.prefs(c).getString("routeState","")=="Reopen Daily to reconnect")))
                            return@launch
                        }
                        "routeConfig"->{
                            withContext(Dispatchers.IO){
                                DailyRoute.configure(c,id,call.argument<String>("origin").orEmpty(),call.argument<String>("ticket").orEmpty())
                                DailyPlaces.refresh(c)
                            }
                            r.success(emptyMap<String,Any>());return@launch
                        }
                        "setupPlaces","places","startPlaces","stopPlaces","forgetPlaces","labelPlace","unlabelPlace","syncNewPlaces"->{
                            val setup=call.method=="setupPlaces"
                            if(setup&&!asked){
                                val owner=call.argument<Boolean>("householdOwner")==true
                                if(!DailyPlaces.firstUse(c,id,owner)||waiting!=null){
                                    r.success(mapOf("running" to DailyPlaces.running(id)));return@launch
                                }
                            }
                            if(setup||call.method=="startPlaces"){
                                if(!asked){
                                    check(waiting==null)
                                    DailyPlaces.prepare(c,id)
                                    val missing=mutableListOf<String>()
                                    if(!DailyPlaces.granted(c)){
                                        missing.add(Manifest.permission.ACCESS_COARSE_LOCATION)
                                        missing.add(Manifest.permission.ACCESS_FINE_LOCATION)
                                    }
                                    if(Build.VERSION.SDK_INT>=33&&c.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED){
                                        missing.add(Manifest.permission.POST_NOTIFICATIONS)
                                    }
                                    if(missing.isNotEmpty()){
                                        waiting={applyChange(true)}
                                        c.requestPermissions(missing.toTypedArray(),request)
                                        return@launch
                                    }
                                }
                                check(id==DailyStore.owner(c))
                                DailyPlaces.begin(c,id,call.argument<Boolean>("ambient")==true)
                                if(setup){
                                    delay(600)
                                    r.success(mapOf("running" to DailyPlaces.running(id)))
                                    return@launch
                                }
                            }
                            val summary=withContext(Dispatchers.IO){DailyPlaces.describe(c,id,call.method,
                                call.argument<String>("name").orEmpty().trim(),call.argument<Number>("at")?.toLong()?:0L,
                                call.argument<Int>("radius")?:500,call.argument<Boolean>("enabled")==true)}
                            r.success(summary);return@launch
                        }
                        "status"->Unit
                        else->{r.notImplemented();return@launch}
                    }
                    r.success(state(id))
                }catch(_:Exception){
                    waiting=null
                    r.error("unavailable","This source is unavailable. Check Android settings and permissions.",null)
                }
            }
        }
        applyChange(false)
    }
    fun returned(code:Int):Boolean{
        if(code!=request)return false
        val callback=waiting;waiting=null;callback?.invoke()
        return true
    }
    fun close(){waiting=null;pulse.stop();scope.cancel()}
}
