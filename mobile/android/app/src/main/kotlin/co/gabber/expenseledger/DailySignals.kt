package co.gabber.expenseledger

import android.app.PendingIntent
import android.app.job.*
import android.content.*
import android.os.SystemClock
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.google.android.gms.location.*
import com.google.android.gms.tasks.Tasks
import java.security.KeyStore
import java.time.ZoneId
import java.util.concurrent.TimeUnit
import javax.crypto.*
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject
import kotlinx.coroutines.*

internal typealias DailyData = Map<String,Any>
internal const val HOUR = 3600000L
internal fun entry(kind:String, title:String, source:String, from:Long, until:Long, key:String, vararg extra:Pair<String,Any>):DailyData {
    val data = mutableMapOf<String,Any>("kind" to kind, "title" to title, "source" to source,
        "zone" to ZoneId.systemDefault().id,"start" to from,"end" to until)
    data.putAll(extra)
    return mapOf("external" to key, "entry" to data)
}

// The worker and receivers never receive a session token. The OS delivers
// changepoints, and we keep only short-lived, member-bound summaries.
internal object DailyStore {
    private const val KEY="lifeos.daily.signals"
    private const val JOB=91636
    val sources=setOf("usage","during","sleep","movement","calendar","training","rest","vitals","recovery","fallback")
    fun prefs(c:Context)=c.getSharedPreferences(KEY,Context.MODE_PRIVATE)
    fun owner(c:Context)=prefs(c).getString("member","").orEmpty()
    fun on(c:Context,k:String)=owner(c).isNotEmpty() && prefs(c).getBoolean(k,false)
    @Synchronized fun key():SecretKey{
        val keys=KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (keys.getKey(KEY,null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance("AES","AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(KEY,KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }
    @Synchronized fun clear(c:Context){
        DailySync.stop(c)
        if(prefs(c).contains("quietRule"))DailyQuiet.disable(c)
        val p=prefs(c)
        p.edit().clear().commit()
        c.stopService(Intent(c,FocusWindow::class.java))
        c.stopService(Intent(c,DailyPlaces::class.java))
        c.getSystemService(JobScheduler::class.java).cancel(JOB)
        for (k in listOf("sleep","movement")) runCatching { subscribe(c,k,false) }
    }
    @Synchronized fun bind(c:Context,id:String) {
        require(id.matches(Regex("[a-f0-9]{64}")))
        if(owner(c)!=id){clear(c);prefs(c).edit().putString("member",id).commit()}
    }
    @Synchronized fun toggle(c:Context,id:String,k:String,enabled:Boolean){
        require(k in sources && id.matches(Regex("[a-f0-9]{64}")))
        if(owner(c)!=id){clear(c);prefs(c).edit().putString("member",id).commit()}
        if(enabled && k in listOf("sleep","movement")) subscribe(c,k,true)
        DailySync.stop(c)
        prefs(c).edit().putBoolean(k,enabled).putLong("since/$k",System.currentTimeMillis()).commit()
        if(!enabled){
            if(k in listOf("sleep","movement")) runCatching{subscribe(c,k,false)}
            if(k=="usage") { prefs(c).edit().remove(DailyPrivate.SCHEDULE).commit(); c.stopService(Intent(c,FocusWindow::class.java)); prefs(c).edit().putBoolean("during",false).putBoolean("fallback",false).commit() }
            edit(c,id){ root ->
                if(k=="during") {
                    for (key in root.keys().asSequence().filter{ it.startsWith("usage/") }) {
                        val data=root.optJSONObject(key)?.optJSONObject("entry")?.optJSONObject("values")?:continue
                        data.keys().asSequence().filter { it.startsWith("during:") || it=="workScreen" || it=="meetingScreen" }.toList().forEach { data.remove(it) }
                    }
                }
                root.keys().asSequence().filter {it.startsWith("$k/")||k=="usage"&&it.startsWith("fallback/")}.toList().forEach{root.remove(it)}
            }
        }
        val scheduler=c.getSystemService(JobScheduler::class.java)
        if(on(c,"usage")){
            scheduler.schedule(JobInfo.Builder(JOB,ComponentName(c,DailyCapture::class.java))
                .setPersisted(true).setPeriodic(if(on(c,"fallback")) HOUR/2 else 6*HOUR,10*60000L).setRequiresBatteryNotLow(true).build())
        }else scheduler.cancel(JOB)
    }
    private fun subscribe(c:Context,k:String,enable:Boolean){
        val client=ActivityRecognition.getClient(c)
        val pi=PendingIntent.getBroadcast(c,506,Intent(c,DailySignals::class.java).setAction(k),
            PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        if(!enable){
            if(k=="sleep")client.removeSleepSegmentUpdates(pi) else client.removeActivityTransitionUpdates(pi)
            pi.cancel()
            return
        }
        check(StepCounterService.permitted(c))
        if(k=="sleep") Tasks.await(client.requestSleepSegmentUpdates(pi,SleepSegmentRequest.getDefaultSleepSegmentRequest()),10,TimeUnit.SECONDS)
        else {
            val transitions=activities.keys.flatMap{type->
                listOf(ActivityTransition.ACTIVITY_TRANSITION_ENTER,ActivityTransition.ACTIVITY_TRANSITION_EXIT).map{
                    ActivityTransition.Builder().setActivityType(type).setActivityTransition(it).build()
                }
            }
            Tasks.await(client.requestActivityTransitionUpdates(ActivityTransitionRequest(transitions),pi),10,TimeUnit.SECONDS)
        }
    }
    val activities=mapOf(DetectedActivity.WALKING to "Walking",DetectedActivity.RUNNING to "Running",
        DetectedActivity.ON_BICYCLE to "Cycling", DetectedActivity.STILL to "Stationary")
    fun resume(c:Context){
        if(!StepCounterService.permitted(c))return
        for(k in listOf("sleep","movement")) if(on(c,k))runCatching{subscribe(c,k,true)}
    }
    private fun read(c:Context,id:String):JSONObject{
        check(owner(c)==id && id.isNotBlank())
        val raw=prefs(c).getString("data",null)?:return JSONObject()
        val b=Base64.decode(raw,Base64.NO_WRAP)
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE,key(),GCMParameterSpec(128,b,0,12))
        cipher.updateAAD(id.toByteArray())
        return JSONObject(String(cipher.doFinal(b,12,b.size-12)))
    }
    @Synchronized fun edit(c:Context,id:String,block:(JSONObject)->Unit){
        if(id.isEmpty()||owner(c)!=id)return
        val root=read(c,id)
        block(root)
        val cutoff=System.currentTimeMillis()-9*24*HOUR
        root.keys().asSequence().filter{
            (root.optJSONObject(it)?.optJSONObject("entry")?.optLong("end")?:root.optLong(it))<cutoff
        }.toList().forEach {root.remove(it)}
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE,key());cipher.updateAAD(id.toByteArray())
        val out=cipher.iv+cipher.doFinal(root.toString().toByteArray())
        if(owner(c)==id)prefs(c).edit().putString("data",Base64.encodeToString(out,Base64.NO_WRAP)).commit()
    }
    @Synchronized fun summary(c:Context,id:String):String{
        if(owner(c)!=id)return "{}"
        val v=read(c,id)
        val usage=DailyUsage.granted(c)
        v.keys().asSequence().filter{
            val k=it.substringBefore('/')
            !on(c,k)||v.optJSONObject(it)==null||k in listOf("usage","fallback")&&!usage||
                k in listOf("sleep","movement")&&!StepCounterService.permitted(c)
        }.toList().forEach{v.remove(it)}
        return v.toString()
    }
}
class DailySignals:BroadcastReceiver(){
    override fun onReceive(c:Context,intent:Intent){
        val result=goAsync()
        val owner=DailyStore.owner(c)
        CoroutineScope(Dispatchers.IO).launch{
            try{
                val action=intent.action
                if(action in listOf(Intent.ACTION_BOOT_COMPLETED,Intent.ACTION_MY_PACKAGE_REPLACED)){
                    runCatching{DailyPrivate.resume(c,owner)}
                    runCatching{DailyQuiet.update(c,owner,restore=action==Intent.ACTION_BOOT_COMPLETED)}
                    DailySync.schedule(c);DailyStore.resume(c);return@launch
                }
                if(!StepCounterService.permitted(c)||owner.isBlank())return@launch
                DailyStore.edit(c,owner){v->
                    if(action=="sleep"&&DailyStore.on(c,"sleep")&&SleepSegmentEvent.hasEvents(intent)){
                        for(x in SleepSegmentEvent.extractEvents(intent)){
                            val a=x.startTimeMillis;val b=x.endTimeMillis
                            if(b-a !in 10*60000L..20*HOUR || b>System.currentTimeMillis() || b<DailyStore.prefs(c).getLong("since/sleep",0))continue
                            val confidence=when(x.status){
                                SleepSegmentEvent.STATUS_SUCCESSFUL->"high estimate"
                                SleepSegmentEvent.STATUS_MISSING_DATA->"low estimate"
                                else->continue
                            }
                            val id="sleep/gms/$a"
                            v.put(id,JSONObject(entry("sleep","Sleep","Sleep API",a,b,id,"confidence" to confidence)))
                        }
                    }
                    if(action=="movement"&&DailyStore.on(c,"movement")&&ActivityTransitionResult.hasResult(intent)){
                        val now=System.currentTimeMillis()
                        for(e in ActivityTransitionResult.extractResult(intent)?.transitionEvents.orEmpty()){
                            val label=DailyStore.activities[e.activityType]?:continue
                            val at=now-SystemClock.elapsedRealtime()+e.elapsedRealTimeNanos/1000000L
                            if(at<DailyStore.prefs(c).getLong("since/movement",0))continue
                        val pending="movement/active/$label"
                            if(e.transitionType==ActivityTransition.ACTIVITY_TRANSITION_ENTER)v.put(pending,at)
                            else{
                                val start=v.optLong(pending);v.remove(pending)
                                if(at-start !in 60000L..16*HOUR)continue
                                val id="movement/$label/$start"
                                val cat=if(label=="Stationary")"Stationary" else "Exercise"
                                v.put(id,JSONObject(entry("activity",label,"Activity recognition",start,at,id,"category" to cat,"confidence" to "estimate")))
                            }
                        }
                    }
                }
                if(action=="sleep")DailySync.wake(c)
            }catch(_:Exception){}finally{result.finish()}
        }
    }
}
class DailyCapture:JobService(){
    private var running:Job?=null
    override fun onStartJob(p:JobParameters):Boolean{
        running=CoroutineScope(Dispatchers.IO).launch{
            val failed=runCatching{DailyUsage.capture(this@DailyCapture,DailyStore.owner(this@DailyCapture))}.isFailure
            if(isActive)jobFinished(p,failed)
        }
        return true
    }
    override fun onStopJob(p:JobParameters):Boolean{running?.cancel();return true}
}
