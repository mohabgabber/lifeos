package co.gabber.expenseledger

import android.Manifest
import android.app.job.*
import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.util.Base64
import io.flutter.plugin.common.MethodCall
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import org.json.JSONArray
import org.json.JSONObject
import java.net.URI
import java.security.MessageDigest
import java.time.Instant
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.net.ssl.HttpsURLConnection

// The job can submit summaries, never sign in or read a server record.
// The encrypted payload is coupled to this owner and this enrollment.
internal object DailySync {
    private const val JOB=91639
    private const val WAKE=91640
    private const val CONFIG="upload"
    private val connect=setOf("training","rest","vitals","recovery")
    private val serial=Mutex()
    private fun jobs(c:Context)=c.getSystemService(JobScheduler::class.java)
    private fun prefs(c:Context)=DailyStore.prefs(c)
    private fun uri(origin:String):URI {
        val base=URI(origin)
        require(base.scheme=="https" && !base.host.isNullOrBlank() && base.userInfo==null &&
            base.path.isNullOrEmpty() && base.query==null && base.fragment==null)
        return base.resolve("/api/v1/daily/device-import")
    }
    private fun cipher(id:String,raw:ByteArray?=null):Cipher {
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        if(raw==null) cipher.init(Cipher.ENCRYPT_MODE,DailyStore.key())
        else cipher.init(Cipher.DECRYPT_MODE,DailyStore.key(),GCMParameterSpec(128,raw,0,12))
        cipher.updateAAD("sync/$id".toByteArray())
        return cipher
    }
    private fun seal(id:String,data:JSONObject):String {
        val cipher=cipher(id)
        return Base64.encodeToString(cipher.iv+cipher.doFinal(data.toString().toByteArray()),Base64.NO_WRAP)
    }
    private fun open(id:String,payload:String):JSONObject {
        val raw=Base64.decode(payload,Base64.NO_WRAP)
        return JSONObject(String(cipher(id,raw).doFinal(raw,12,raw.size-12),Charsets.UTF_8))
    }
    fun status(c:Context,id:String):DailyData {
        val p=prefs(c)
        val own=DailyStore.owner(c)==id
        return mapOf("automatic" to (own&&p.contains(CONFIG)),
            "lastSync" to if(own)p.getLong("lastSync",0) else 0L,
            "syncState" to if(own)p.getString("syncState","").orEmpty() else "",
            "connectSupported" to DailyHealth.supports(c))
    }
    fun stop(c:Context,reason:String="") {
        prefs(c).edit().remove(CONFIG).remove("lastSync").remove("deep").remove("syncCache").putString("syncState",reason).commit()
        jobs(c).cancel(JOB)
        jobs(c).cancel(WAKE)
    }
    private fun builder(c:Context,id:Int)=JobInfo.Builder(id,ComponentName(c,DailySyncJob::class.java))
        .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY).setPersisted(true)
        .setBackoffCriteria(60000L,JobInfo.BACKOFF_POLICY_EXPONENTIAL)
    fun schedule(c:Context) {
        if(!prefs(c).contains(CONFIG)||jobs(c).getPendingJob(JOB)!=null)return
        val task=builder(c,JOB).setPeriodic(20*60000L,5*60000L).build()
        check(jobs(c).schedule(task)==JobScheduler.RESULT_SUCCESS)
    }
    fun wake(c:Context) {
        if(prefs(c).contains(CONFIG)&&jobs(c).getPendingJob(WAKE)==null){
            jobs(c).schedule(builder(c,WAKE).setMinimumLatency(1000).build())
        }
    }
    fun configure(c:Context,id:String,call:MethodCall)=synchronized(DailyStore) {
        if(call.argument<Boolean>("on")!=true){
            if(id==DailyStore.owner(c))stop(c)
            return@synchronized
        }
        val sources=requireNotNull(call.argument<List<String>>("sources"))
        require(sources.isNotEmpty() && sources.all{it=="phone"||DailyStore.on(c,it)})
        if(DailyStore.owner(c).isEmpty() && sources==listOf("phone"))prefs(c).edit().putString("member",id).commit()
        require(id==DailyStore.owner(c))
        val data=JSONObject().put("sources",JSONArray(sources))
        for(k in listOf("origin","ticket","counter"))data.put(k,call.argument<String>(k).orEmpty())
        uri(data.getString("origin"))
        require(data.getString("ticket").matches(Regex("[A-Za-z0-9_-]{43}")))
        val sealed=seal(id,data)
        stop(c)
        check(prefs(c).edit().putString(CONFIG,sealed).putString("syncState","queued").commit())
        try { schedule(c);wake(c) } catch(e:Exception){stop(c);throw e}
    }

    // Uses the restricted enrollment. Only selected group targets and
    // foreground intervals are exchanged, never the installed app list.
    fun limitSync(c:Context,id:String,body:JSONObject):JSONObject? {
        if(id!=DailyStore.owner(c))return null
        val config=open(id,prefs(c).getString(CONFIG,null)?:return null)
        val sources=config.getJSONArray("sources")
        if((0 until sources.length()).none{sources.getString(it)=="usage"})return null
        val connection=uri(config.getString("origin")).toURL().openConnection() as HttpsURLConnection
        try {
            connection.requestMethod="POST"
            connection.instanceFollowRedirects=false
            connection.useCaches=false
            connection.connectTimeout=4000
            connection.readTimeout=6000
            connection.setRequestProperty("X-Ledger","1")
            connection.setRequestProperty("X-Client","android")
            connection.setRequestProperty("Authorization","Device "+config.getString("ticket"))
            connection.setRequestProperty("Content-Type","application/json")
            connection.doOutput=true
            connection.outputStream.use{it.write(JSONObject().put("limitsTicket",DailyPrivate.get(c,id,"limitAccess").getString("ticket")).put("limits",body).toString().toByteArray())}
            if(connection.responseCode!=200 || DailyStore.owner(c)!=id)return null
            return connection.inputStream.bufferedReader().use{JSONObject(it.readText())}
        }finally{connection.disconnect()}
    }
    private fun post(config:JSONObject,readings:List<JSONObject>):Int {
        val connection=uri(config.getString("origin")).toURL().openConnection() as HttpsURLConnection
        try {
            connection.requestMethod="POST"
            connection.instanceFollowRedirects=false
            connection.useCaches=false
            connection.connectTimeout=10000
            connection.readTimeout=22000
            connection.setRequestProperty("X-Ledger","1")
            connection.setRequestProperty("X-Client","android")
            connection.setRequestProperty("Authorization","Device "+config.getString("ticket"))
            connection.setRequestProperty("Content-Type","application/json")
            connection.doOutput=true
            val content=JSONObject().put("samples",JSONArray(readings)).toString().toByteArray()
            connection.setFixedLengthStreamingMode(content.size)
            connection.outputStream.use{it.write(content)}
            return connection.responseCode
        }finally{connection.disconnect()}
    }
    private fun hash(o:JSONObject)=Base64.encodeToString(MessageDigest.getInstance("SHA-256")
        .digest(o.toString().toByteArray()),Base64.NO_WRAP)
    private fun calendar(c:Context)=c.checkSelfPermission(Manifest.permission.READ_CALENDAR)==PackageManager.PERMISSION_GRANTED
    private fun steps(c:Context,key:String):List<JSONObject>{
        val data=StepCounterService.report(c,key)
        return (data["days"] as? List<*>)?.mapNotNull{day->
            val d=day as? Map<*,*> ?:return@mapNotNull null
            val total=d["steps"] as? Long ?:return@mapNotNull null
            if(total<=0)return@mapNotNull null
            fun instant(k:String)=Instant.parse(d[k].toString()).toEpochMilli()
            JSONObject(entry("measurement","Steps","Phone sensor",instant("at"),instant("end"),d["external"].toString(),
                "category" to "steps","value" to total,"unit" to "steps"))
        }.orEmpty()
    }

    suspend fun upload(c:Context)=serial.withLock {
        val p=prefs(c)
        val id=DailyStore.owner(c)
        val payload=p.getString(CONFIG,null)?:return@withLock
        fun current()=id.isNotBlank() && DailyStore.owner(c)==id && p.getString(CONFIG,null)==payload
        if(!current())return@withLock
        try{
            val config=open(id,payload)
            val list=config.getJSONArray("sources")
            val sources=(0 until list.length()).map{list.getString(it)}.toSet()
            val counter=config.getString("counter")
            val hc=connect.intersect(sources)
            val client=if(hc.isEmpty())null else runCatching{DailyHealth.client(c)}.getOrNull()
            val pending=mutableListOf<JSONObject>()
            val stamp=System.currentTimeMillis()
            val deep=stamp-p.getLong("deep",0)>12*HOUR
            var limited=false
            if("usage" in sources) {
                if(!DailyUsage.granted(c))limited=true
                else DailyUsage.capture(c,id)
            }
            val signals=JSONObject(DailyStore.summary(c,id))
            for(k in signals.keys())if(k.substringBefore('/') in sources)pending+=signals.getJSONObject(k)
            if("phone" in sources)pending+=steps(c,counter)
            suspend fun allowed()=runCatching{client?.permissionController?.getGrantedPermissions()}.getOrNull().orEmpty()
            val granted=allowed()
            if(hc.isNotEmpty()){
                if(client==null || DailyHealth.BACKGROUND !in granted || !DailyHealth.supports(c)) limited=true
                else {
                    if(hc.any{DailyHealth.permissions(it).none{key->key in granted}})limited=true
                    runCatching { DailyHealth.collect(c,client,hc,if(deep)7L else 1L) }
                        .onSuccess{rows->pending.addAll(rows.map{JSONObject(it)})}
                        .onFailure{limited=true}
                }
            }
            if("calendar" in sources) {
                if(!calendar(c))limited=true
                else runCatching{DailyHealth.calendar(c)}.onSuccess{rows->pending.addAll(rows.map{JSONObject(it)})}.onFailure{limited=true}
            }
            if(sources.any{it=="sleep"||it=="movement"||it=="phone"}&&!StepCounterService.permitted(c))limited=true
            val cache=p.getString("syncCache",null)?.let{runCatching{open(id,it)}.getOrNull()}?:JSONObject()
            val changes=pending.filter{cache.optString(it.getString("external"))!=hash(it)}
            val batches=changes.chunked(40).ifEmpty{listOf(emptyList())}
            for(batch in batches){
                currentCoroutineContext().ensureActive()
                if(!current())return@withLock
                val live=allowed()
                val safe=batch.filter{
                    when(it.getString("external").substringBefore('/')){
                        "steps"->StepCounterService.permitted(c) && StepCounterService.report(c,counter)["state"]=="granted"
                        "movement","sleep"->StepCounterService.permitted(c)
                        "usage","fallback"->DailyUsage.granted(c)
                        "calendar"->calendar(c)
                        "connect"->DailyHealth.BACKGROUND in live&&live.containsAll(granted)
                        else->false
                    }
                }
                if(safe.size!=batch.size)limited=true
                if(!current())return@withLock
                when(post(config,safe)){
                    200->for(item in safe)cache.put(item.getString("external"),hash(item))
                    401,403,423->{
                        synchronized(DailyStore){if(current())stop(c,"access")}
                        return@withLock
                    }
                    else->throw java.io.IOException("Daily sync deferred")
                }
            }
            // Bound the encrypted digest cache. The server also deduplicates
            // every reading, including after an interrupted transfer.
            if(cache.length()>1400){
                val keys=pending.map{it.getString("external")}.toSet()
                cache.keys().asSequence().filter{it !in keys}.toList().forEach{cache.remove(it)}
            }
            synchronized(DailyStore){
                if(current()){
                    val save=p.edit().putString("syncCache",seal(id,cache)).putLong("lastSync",stamp)
                        .putString("syncState",if(limited)"limited" else "synced")
                    if(deep&&!limited)save.putLong("deep",stamp)
                    save.apply()
                }
            }
        }catch(e:CancellationException){throw e}
        catch(e:Exception){
            synchronized(DailyStore){if(current())p.edit().putString("syncState","retry").apply()}
            throw e
        }
    }
}

class DailySyncJob:JobService(){
    private val scope=CoroutineScope(SupervisorJob()+Dispatchers.Main)
    private val running=mutableMapOf<Int,Job>()
    override fun onStartJob(p:JobParameters):Boolean{
        running[p.jobId]=scope.launch{
            val failed=runCatching{withContext(Dispatchers.IO){DailySync.upload(applicationContext)}}.isFailure
            if(isActive){running.remove(p.jobId);jobFinished(p,failed)}
        }
        return true
    }
    override fun onStopJob(p:JobParameters):Boolean{running.remove(p.jobId)?.cancel();return true}
    override fun onDestroy(){scope.cancel();super.onDestroy()}
}
