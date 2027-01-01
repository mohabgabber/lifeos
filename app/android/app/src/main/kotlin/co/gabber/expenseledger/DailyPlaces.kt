package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.Manifest
import android.app.*
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.os.Handler
import android.os.Looper
import com.google.android.gms.location.*
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.round

/** Member-bound foreground recording and encrypted route sync. Stop remains effective across process restarts. */
class DailyPlaces:Service(){
    companion object {
        private const val SLOT="placeHistory"
        private const val CHANNEL="daily.places"
        private const val ID=6128
        @Volatile private var runningFor=""
        private const val ENABLED="placesContinuous"
        private const val AMBIENT="placesAmbient"
        private const val PROMPTED="placesPrompted"
        private fun preferences(c:Context)=c.getSharedPreferences("lifeos.daily.placeSettings",Context.MODE_PRIVATE)
        // Android permissions are global to this installation. Remember the
        // consenting account and opt-outs separately from private place data.
        fun firstUse(c:Context,id:String,owner:Boolean):Boolean {
            val settings=preferences(c)
            if(settings.getBoolean("off/$id",false))return false
            val bound=DailyStore.owner(c)
            if(bound.isNotEmpty()&&bound!=id)return false
            if(bound==id&&DailyStore.prefs(c).getBoolean(PROMPTED,false))return false
            if(!granted(c))return true
            val previous=settings.getString("approved","").orEmpty()
            // Upgrade the owner's previous time-limited recording in place.
            return previous==id||(previous.isEmpty()&&bound==id&&owner)
        }
        fun enabled(c:Context,id:String)=id.isNotEmpty()&&id==DailyStore.owner(c)&&DailyStore.on(c,ENABLED)
        fun running(id:String)=id.isNotEmpty()&&id==runningFor
        fun prepare(c:Context,id:String){
            DailyStore.bind(c,id)
            DailyStore.prefs(c).edit().putBoolean(PROMPTED,true).commit()
            // A dismissed or interrupted system prompt must not be repeated.
            preferences(c).edit().putBoolean("off/$id",true).commit()
        }
        private fun stop(c:Context,id:String){
            if(id.isEmpty()||id!=DailyStore.owner(c))return
            runningFor=""
            preferences(c).edit().putBoolean("off/$id",true).commit()
            DailyStore.prefs(c).edit().putBoolean(ENABLED,false).commit()
            c.stopService(Intent(c,DailyPlaces::class.java))
        }
        fun notifications(c:Context):Boolean{
            val manager=c.getSystemService(NotificationManager::class.java)
            return manager.areNotificationsEnabled()&&manager.getNotificationChannel(CHANNEL)?.importance!=NotificationManager.IMPORTANCE_NONE
        }
        fun resume(c:Context) {
            val id=DailyStore.owner(c)
            if(!enabled(c,id)||running(id)||!granted(c)||!notifications(c))return
            runCatching{c.startForegroundService(Intent(c,DailyPlaces::class.java).putExtra("owner",id))}
        }
        fun granted(c:Context)=c.checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION)==PackageManager.PERMISSION_GRANTED
        private fun data(c:Context,id:String)=DailyPrivate.get(c,id,SLOT)
        private fun points(data:JSONObject):List<DailyPlaceRules.Reading>{

            val rows=data.optJSONArray("samples")?:return emptyList()
            return (0 until rows.length()).mapNotNull{index->
                val row=rows.getJSONArray(index)
                DailyPlaceRules.Reading(row.getLong(0),row.getDouble(1),row.getDouble(2),row.getInt(3),row.optDouble(4).takeIf{it.isFinite()},row.optDouble(5).takeIf{it.isFinite()})
            }
        }
        private fun places(data:JSONObject):List<DailyPlaceRules.Zone>{
            val zones=data.optJSONArray("zones")?:return emptyList()
            return (0 until zones.length()).map{index->
                val z=zones.getJSONArray(index)
                DailyPlaceRules.Zone(z.getString(0),z.getDouble(1),z.getDouble(2),z.getInt(3))
            }
        }
        @Synchronized private fun capture(c:Context,id:String,start:Long,x:Location,light:Float?,pressure:Float?){
            if(id!=runningFor||!enabled(c,id)||!granted(c)||x.time<start||x.time>System.currentTimeMillis()+10000L||!x.hasAccuracy()||x.accuracy>5000f)return
            val payload=data(c,id)
            val old=points(payload)
            if(old.isNotEmpty()&&x.time-old.last().at<55000)return
            val samples=JSONArray()
            // Evict from the local cache only after a durable server acknowledgment.
            val through=DailyStore.prefs(c).getLong("routeThrough",0)
            old.drop(maxOf(0,minOf(old.size-4799,old.count{it.at<=through}))).forEach{samples.put(JSONArray(listOf(it.at,it.lat,it.lon,it.accuracy,it.light,it.pressure)))}
            samples.put(JSONArray(listOf(x.time,round(x.latitude*10000)/10000,round(x.longitude*10000)/10000,maxOf(1,x.accuracy.toInt()),light,pressure)))
            if(id==runningFor&&enabled(c,id))DailyPrivate.set(c,id,SLOT,payload.put("samples",samples))
            DailyStore.prefs(c).edit().putLong("lastRouteFix",x.time).apply()
            if(DailyRoute.on(c)){
                DailyStore.prefs(c).edit().putString("routeState","Queued").apply()
                DailyRoute.wake(c)
            }
            refresh(c)
        }
        @Synchronized fun pending(c:Context,id:String,through:Long):JSONArray{
            val list=JSONArray()
            var first=0L
            for(p in points(data(c,id))){
                if(p.at<=through)continue
                if(first==0L)first=p.at
                if(list.length()>=256||p.at-first>604800000L)break
                list.put(JSONObject().put("at",p.at).put("lat",p.lat).put("lon",p.lon).put("accuracy",p.accuracy))
            }
            return list
        }
        fun refresh(c:Context){
            val id=DailyStore.owner(c)
            if(running(id)&&enabled(c,id))runCatching{c.getSystemService(NotificationManager::class.java).notify(ID,notice(c,id))}
        }
        private fun notice(c:Context,id:String):Notification{
            val stopIntent=PendingIntent.getService(c,ID,Intent(c,DailyPlaces::class.java)
                .putExtra("owner",id).setAction("stop"),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val last=DailyStore.prefs(c).getLong("lastRouteFix",0)
            val status=when {
                !c.getSystemService(android.location.LocationManager::class.java).isLocationEnabled -> "Turn on Android location services"
                System.currentTimeMillis()-last>900000L -> "Waiting for a location reading"
                !DailyRoute.on(c) -> "Open Daily to reconnect private sync"
                else -> "Private sync · "+DailyStore.prefs(c).getString("routeState","Queued")
            }
            return Notification.Builder(c,CHANNEL).setSmallIcon(R.drawable.lifeos_monochrome)
                .setVisibility(Notification.VISIBILITY_PRIVATE).setOngoing(true).setOnlyAlertOnce(true)
                .setContentTitle("Daily · Location tracking is on").setContentText(status)
                .addAction(Notification.Action.Builder(null,"Stop location",stopIntent).build()).build()
        }
        @Synchronized fun describe(c:Context,id:String,verb:String,name:String,at:Long,radius:Int,enabled:Boolean):Map<String,Any>{
            if(id!=DailyStore.owner(c))return mapOf("running" to false)
            if(verb=="stopPlaces"||verb=="forgetPlaces")stop(c,id)
            if(verb=="forgetPlaces")DailyRoute.stop(c)
            if(verb=="forgetPlaces")DailyStore.prefs(c).edit().remove(SLOT).remove(AMBIENT).commit()
            val payload=data(c,id)
            if(verb=="syncNewPlaces"){
                payload.put("syncAfter",if(enabled)System.currentTimeMillis() else 0L)
                DailyPrivate.set(c,id,SLOT,payload)
            }
            val readings=points(payload)
            var regions=places(payload)
            if(verb=="labelPlace"||verb=="unlabelPlace"){
                require(name.isNotBlank()&&name.length<=40)
                regions=regions.filterNot{it.name.equals(name,true)}
                if(verb=="labelPlace"){
                    val point=readings.first{it.at==at}
                    require(radius in 100..5000&&radius>=point.accuracy&&regions.size<40)
                    regions=regions+DailyPlaceRules.Zone(name,point.lat,point.lon,radius)
                }
                val a=JSONArray()
                regions.forEach{a.put(JSONArray(listOf(it.name,it.lat,it.lon,it.radius)))}
                DailyPrivate.set(c,id,SLOT,payload.put("zones",a))
            }
            val visits=DailyPlaceRules.visits(readings,regions)
            return mapOf("running" to running(id),"enabled" to DailyPlaces.enabled(c,id),
                "ambient" to DailyStore.on(c,AMBIENT),
                "services" to c.getSystemService(android.location.LocationManager::class.java).isLocationEnabled,
                "granted" to granted(c),"notifications" to notifications(c),
                "count" to readings.size, "routeOn" to DailyRoute.on(c), "routeState" to DailyStore.prefs(c).getString("routeState","").orEmpty(), "routeSuccess" to DailyStore.prefs(c).getLong("routeSuccess",0), "syncAfter" to payload.optLong("syncAfter"),
                "samples" to readings.asReversed().take(4800).map{mapOf("at" to it.at,"lat" to it.lat,"lon" to it.lon,"accuracy" to it.accuracy,"lux" to it.light,"pressure" to it.pressure)},
                "labels" to regions.map{mapOf("name" to it.name,"radius" to it.radius)},
                "visits" to visits.asReversed().map{mapOf("name" to it.name,"from" to it.start,"to" to it.end)})
        }
        @Synchronized fun recent(c:Context,id:String):List<DailyData>{
            if(DailyStore.owner(c)!=id||!DailyStore.prefs(c).contains(SLOT))return emptyList()
            val p=data(c,id)
            val since=p.optLong("syncAfter")
            if(since<=0)return emptyList()
            return DailyPlaceRules.visits(points(p),places(p)).filter{it.start>=since}.takeLast(100).map{
                entry("place",it.name,"Daily places",it.start,it.end,"visit/"+it.start,"confidence" to "estimate")
            }
        }
        fun begin(c:Context,id:String,ambient:Boolean){
            require(granted(c)&&DailyStore.owner(c)==id)
            val manager=c.getSystemService(NotificationManager::class.java)
            manager.createNotificationChannel(NotificationChannel(CHANNEL,"Daily places",NotificationManager.IMPORTANCE_LOW))
            check(notifications(c))
            check(DailyStore.prefs(c).edit().putBoolean(AMBIENT,ambient).putBoolean(ENABLED,true).commit())
            preferences(c).edit().remove("off/$id").putString("approved",id).commit()
            resume(c)
        }
    }
    private val scope=CoroutineScope(SupervisorJob()+Dispatchers.IO)
    private val handler=Handler(Looper.getMainLooper())
    private val client by lazy{LocationServices.getFusedLocationProviderClient(this)}
    private var callback:LocationCallback?=null
    private var nativeListener:android.location.LocationListener?=null
    private val manager by lazy{getSystemService(android.location.LocationManager::class.java)}
    private fun removeLocationListeners(){
        callback?.let{runCatching{client.removeLocationUpdates(it)}}
        callback=null
        nativeListener?.let{runCatching{manager.removeUpdates(it)}}
        nativeListener=null
    }
    // Balanced Play Services can go silent with Wi-Fi scanning disabled.
    // Use a bounded platform fix when the primary provider has gone quiet.
    private fun watchFixes(id:String,start:Long,ambient:Boolean){
        if(!enabled(this,id)||id!=runningFor||!granted(this)||!notifications(this)) {stopSelf();return}
        val now=System.currentTimeMillis()
        if(now-DailyStore.prefs(this).getLong("lastRouteFix",0)>=300000L){
            val fallback=android.location.LocationListener{loc->observe(id,start,loc,ambient)}
            nativeListener=fallback
            val providers=mutableListOf(android.location.LocationManager.NETWORK_PROVIDER)
            if(checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION)==PackageManager.PERMISSION_GRANTED)
                providers.add(android.location.LocationManager.GPS_PROVIDER)
            for(provider in providers){
                runCatching{
                    if(manager.isProviderEnabled(provider)){
                        manager.requestLocationUpdates(provider,60000L,0f,fallback,mainLooper)
                    }
                }
            }
            handler.postDelayed({
                runCatching{manager.removeUpdates(fallback)}
                if(nativeListener===fallback)nativeListener=null
            },30000L)
            refresh(this)
        }
        handler.postDelayed({watchFixes(id,start,ambient)},180000L)
    }
    // Only sample for up to eight seconds per location update, never hold a wake lock.
    private val sensors by lazy{getSystemService(SensorManager::class.java)}
    private val listeners=mutableSetOf<SensorEventListener>()
    private fun observe(id:String,start:Long,x:Location,ambient:Boolean){
        var light:Float?=null
        var pressure:Float?=null
        fun save(){
            scope.launch{
                try{
                    capture(this@DailyPlaces,id,start,x,light,pressure)
                    if(DailyRoute.on(this@DailyPlaces)&&enabled(this@DailyPlaces,id)) {
                        DailyRoute.flush(this@DailyPlaces)
                    }
                }
                catch(_:Exception){stopSelf()}
            }
        }
        if(!ambient){save();return}
        val listener=object:SensorEventListener{
            override fun onAccuracyChanged(sensor:Sensor?,accuracy:Int){}
            override fun onSensorChanged(event:SensorEvent){
                val n=event.values.firstOrNull()?.takeIf{it.isFinite()}?:return
                when(event.sensor.type){
                    Sensor.TYPE_LIGHT->light=n
                    Sensor.TYPE_PRESSURE->pressure=n
                }
            }
        }
        listeners.add(listener)
        for(kind in listOf(Sensor.TYPE_LIGHT,Sensor.TYPE_PRESSURE)){
            sensors.getDefaultSensor(kind)?.let{runCatching{sensors.registerListener(listener,it,SensorManager.SENSOR_DELAY_NORMAL)}}
        }
        handler.postDelayed({
            if(listeners.remove(listener)){
                sensors.unregisterListener(listener)
                save()
            }
        },8000)
    }
    private fun clearListeners(){
        for(item in listeners)sensors.unregisterListener(item)
        listeners.clear()
    }
    override fun onBind(intent:Intent?)=null
    @android.annotation.SuppressLint("MissingPermission")
    override fun onStartCommand(i:Intent?,flags:Int,startId:Int):Int {
        // Android supplies a null intent when recreating a sticky service.
        val id=if(i==null) DailyStore.owner(this) else i.getStringExtra("owner").orEmpty()
        if(i?.action=="stop"){
            DailyPlaces.stop(this,id)
            stopSelf(startId)
            return START_NOT_STICKY
        }
        if(!enabled(this,id)||!granted(this)||!notifications(this)){
            stopSelf(startId);return START_NOT_STICKY
        }
        val ambient=DailyStore.on(this,AMBIENT)
        try{
            startForeground(ID,notice(this,id))
            DailyRoute.wake(this)
            val start=System.currentTimeMillis()
            runningFor=id
            handler.removeCallbacksAndMessages(null)
            clearListeners()
            removeLocationListeners()
            val listener=object:LocationCallback(){
                override fun onLocationResult(result:LocationResult){
                    if(!enabled(this@DailyPlaces,id)||id!=runningFor||!granted(this@DailyPlaces)||!notifications(this@DailyPlaces)){stopSelf(startId);return}
                    for(fix in result.locations)observe(id,start,fix,ambient)
                }
            }
            callback=listener
            val request=LocationRequest.Builder(Priority.PRIORITY_BALANCED_POWER_ACCURACY,120000L)
                .setMinUpdateIntervalMillis(60000L).setMaxUpdateAgeMillis(0L).build()
            runCatching{
                client.requestLocationUpdates(request,listener,mainLooper)
                client.getCurrentLocation(Priority.PRIORITY_BALANCED_POWER_ACCURACY,null)
                    .addOnSuccessListener { fix->
                        if(fix!=null && callback===listener && id==runningFor)observe(id,start,fix,ambient)
                    }
            }
            watchFixes(id,start,ambient)
            if(DailyRoute.on(this))scope.launch{DailyRoute.flush(this@DailyPlaces)}
        }catch(_:Exception){stopSelf(startId);return START_NOT_STICKY}
        return START_STICKY
    }
    override fun onDestroy(){
        runningFor=""
        handler.removeCallbacksAndMessages(null)
        removeLocationListeners()
        clearListeners()
        scope.cancel()
        super.onDestroy()
    }
}
