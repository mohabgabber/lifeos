package co.gabber.expenseledger

import android.app.job.*
import android.content.ComponentName
import android.content.Context
import java.net.URI
import javax.net.ssl.HttpsURLConnection
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject

// Only the scoped coordinate uploader receives this ticket. It cannot fetch
// coordinates or perform any other account operation.
internal object DailyRoute {
    private const val JOB=91641
    private const val SLOT="routeWriter"
    private fun jobs(c:Context)=c.getSystemService(JobScheduler::class.java)
    private fun prefs(c:Context)=DailyStore.prefs(c)
    private fun uri(origin:String):URI {
        val base=URI(origin)
        require(base.scheme=="https" && !base.host.isNullOrBlank() && base.userInfo==null &&
            base.path.isNullOrEmpty() && base.query==null && base.fragment==null)
        return base.resolve("/api/v1/daily/route-import")
    }
    fun on(c:Context)=prefs(c).contains(SLOT)
    fun stop(c:Context){
        jobs(c).cancel(JOB)
        prefs(c).edit().remove(SLOT).remove("routeState").commit()
    }
    fun configure(c:Context,id:String,origin:String,ticket:String)=synchronized(DailyStore){
        check(id==DailyStore.owner(c))
        if(ticket.isBlank()){ stop(c);return@synchronized }
        uri(origin)
        require(ticket.matches(Regex("[A-Za-z0-9_-]{43}")))
        DailyPrivate.set(c,id,SLOT,JSONObject().put("origin",origin).put("ticket",ticket))
        prefs(c).edit().putString("routeState","Queued").commit()
        wake(c)
    }
    fun wake(c:Context) {
        if(!on(c)||jobs(c).getPendingJob(JOB)!=null)return
        val task=JobInfo.Builder(JOB,ComponentName(c,DailyRouteJob::class.java))
            .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY).setPersisted(true)
            .setBackoffCriteria(60000L,JobInfo.BACKOFF_POLICY_EXPONENTIAL).setMinimumLatency(1000L).build()
        jobs(c).schedule(task)
    }
    // Serialize JobScheduler retries and immediate uploads on the recorder's IO worker.
    // Never hold the location history or daily settings lock across a network request.
    private val uploadLock=Any()
    fun flush(c:Context) {
        if(!on(c))return
        if(runCatching{sync(c)}.getOrDefault(true))runCatching{wake(c)}
        DailyPlaces.refresh(c)
    }
    fun sync(c:Context):Boolean = synchronized(uploadLock){sendPending(c)}
    private fun sendPending(c:Context):Boolean {
        val id=DailyStore.owner(c)
        if(id.isBlank()||!on(c))return false
        val raw=prefs(c).getString(SLOT,null)?:return false
        fun current()=id==DailyStore.owner(c)&&raw==prefs(c).getString(SLOT,null)
        val config=DailyPrivate.get(c,id,SLOT)
        repeat(32){
            if(!current())return false
            val batch=DailyPlaces.pending(c,id,prefs(c).getLong("routeThrough",0))
            if(batch.length()==0){
                if(current())prefs(c).edit().putString("routeState",if(prefs(c).getLong("routeThrough",0)==0L)"Waiting for a location reading" else "Up to date").commit()
                return false
            }
            val conn=uri(config.getString("origin")).toURL().openConnection() as HttpsURLConnection
            val code=try{
                conn.requestMethod="POST"
                conn.instanceFollowRedirects=false
                conn.useCaches=false
                conn.connectTimeout=10000
                conn.readTimeout=18000
                conn.setRequestProperty("X-Ledger","1")
                conn.setRequestProperty("X-Client","android")
                conn.setRequestProperty("Authorization","Route "+config.getString("ticket"))
                conn.setRequestProperty("Content-Type","application/json")
                conn.doOutput=true
                val body=JSONObject().put("points",batch).toString().toByteArray()
                conn.setFixedLengthStreamingMode(body.size)
                if(!current())return false
                conn.outputStream.use{it.write(body)}
                conn.responseCode
            }finally{conn.disconnect()}
            synchronized(DailyStore){
                if(!current())return false
                if(code !in 200..299){
                    prefs(c).edit().putString("routeState",if(code==401||code==403)"Reopen Daily to reconnect" else "Waiting to retry").commit()
                    return code!=401
                }
                prefs(c).edit().putLong("routeThrough",batch.getJSONObject(batch.length()-1).getLong("at"))
                    .putLong("routeSuccess",System.currentTimeMillis()).putString("routeState","Syncing").commit()
            }
        }
        return true
    }
}
class DailyRouteJob:JobService(){
    private var work:Job?=null
    override fun onStartJob(p:JobParameters):Boolean{
        work=CoroutineScope(Dispatchers.IO).launch{
            val retry=runCatching{DailyRoute.sync(this@DailyRouteJob)}.getOrDefault(true)
            if(isActive){
                DailyPlaces.refresh(this@DailyRouteJob)
                jobFinished(p,retry)
            }
        }
        return true
    }
    override fun onStopJob(p:JobParameters):Boolean{work?.cancel();return true}
}
