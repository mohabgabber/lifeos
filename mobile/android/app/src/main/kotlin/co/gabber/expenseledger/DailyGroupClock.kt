package co.gabber.expenseledger

import android.content.Context
import android.os.SystemClock
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import org.json.JSONArray
import org.json.JSONObject
import java.time.Instant
import java.time.ZoneId
import java.util.UUID

/** Owned by the active opt-in foreground service. Network I/O never delays
 * removing an overlay when its package loses focus. */
internal class DailyGroupClock(
    private val c: Context,
    private val account: String,
    private val scope: CoroutineScope,
    raw:String,
    private val approved:Set<String>,
    private val warn:()->Unit
) {
    private var groups=JSONArray(raw)
    // Never silently extend coverage beyond the packages approved on this device.
    var passID=""
        private set
    private var anotherSync=false
    private var reserveAgain=false
    private val queue=mutableListOf<JSONObject>()
    private val writing=Mutex()
    private var mutableRow:JSONObject?=null
    private var savedAt= -5000L
    private var sequence=0L
    private var written=0L
    private suspend fun save(number:Long, rows:String){
        writing.withLock {
            if(number<=written)return
            withContext(Dispatchers.IO){
                if(DailyStore.owner(c)==account)DailyPrivate.set(c,account,"limitQueue",JSONObject(rows))
            }
            written=number
        }
    }
    private var sending=false
    private var lastSync=-60000L
    private var lastSuccess=-60000L
    private var previous=SystemClock.elapsedRealtime()
    private var lastHere=0L
    private var session=0L
    private var chosen=""
    private var previousPackage=""
    private var warned=false
    private var emergency=false
    private var ready=false
    private var cooldownUntil=0L
    private var lastWall=System.currentTimeMillis()
    var active:JSONObject?=null
        private set
    var blocked=""
        private set
    var remaining=0L
        private set
    val maximum get()=minOf(remaining, (active?.optInt("session")?.takeIf{it>0}?:1440)*60000L)
    init {
        scope.launch {
            val saved=withContext(Dispatchers.IO){runCatching{DailyPrivate.get(c,account,"limitQueue")}.getOrNull()}
            saved?.optJSONArray("rows")?.let{rows->
                for(i in 0 until rows.length()){
                    val v=rows.getJSONObject(i)
                    if(v.optLong("start")>=System.currentTimeMillis()-7*86400000L)queue.add(v)
                }
            }
            ready=true
            refresh()
        }
    }
    private fun refresh(reserve:Boolean=true){
        if(!ready||DailyStore.owner(c)!=account)return
        if(sending){anotherSync=true;reserveAgain=reserve;return}
        sending=true
        lastSync=SystemClock.elapsedRealtime()
        mutableRow=null
        queue.removeAll { it.optLong("start")<System.currentTimeMillis()-7*86400000L }
        val batch=queue.take(90)
        val setup=JSONObject().put("kind","android").put("enabled",true).put("targets",JSONArray(approved.toList()))
        val request=JSONObject().put("setup",setup).put("group",chosen).put("reserve",reserve&&chosen.isNotEmpty()).put("intervals",JSONArray(batch))
        val current=JSONObject().put("rows",JSONArray(queue)).toString()
        val version=++sequence
        scope.launch {
            try {
                if(batch.isNotEmpty())save(version,current)
                val response=withContext(Dispatchers.IO){
                    DailySync.limitSync(c,account,request)
                }?:return@launch
                if(DailyStore.owner(c)!=account)return@launch
                val fresh=response.getJSONArray("groups")
                groups=fresh
                lastSuccess=SystemClock.elapsedRealtime()
                queue.removeAll(batch.toSet())
                if(batch.isNotEmpty())save(++sequence,JSONObject().put("rows",JSONArray(queue)).toString())
            }catch(e:CancellationException){throw e}
            catch(_:Exception){/* The encrypted outbox survives a network outage. */}
            finally{
                sending=false
                if(anotherSync&&isActive){anotherSync=false;refresh(reserveAgain)}
            }
        }
    }
    private fun event(kind:String,delta:Long=0){
        if(chosen.isEmpty()||previousPackage.isEmpty())return
        val now=System.currentTimeMillis()
        val prev=queue.lastOrNull()
        if(kind.isEmpty()&&!sending&&prev!=null&&prev===mutableRow&&prev.optString("event").isEmpty()&&prev.optString("target")==previousPackage&&prev.optString("group")==chosen&&now-prev.getLong("end") in delta..(delta+20)&&now-prev.getLong("start")<=120000)prev.put("end",now)
        else queue.add(JSONObject().put("id",UUID.randomUUID().toString()).put("group",chosen).put("target",previousPackage).put("start",now-delta).put("end",now).put("event",kind).put("challenge",active?.optString("intervention")?:""))
        mutableRow=queue.lastOrNull()
        val tick=SystemClock.elapsedRealtime()
        // Flush transitions immediately and bound the in-flight tail without
        // blocking overlay dismissal on an encrypted storage write.
        if(kind.isNotEmpty()||tick-savedAt>=1000L){
            val snapshot=JSONObject().put("rows",JSONArray(queue)).toString()
            val version=++sequence
            savedAt=tick
            scope.launch {
                try {save(version,snapshot)}catch(e:CancellationException){throw e}
                catch(_:Exception){savedAt= -5000L}
            }
        }
    }
    private fun schedule(g:JSONObject,wall:Long):String{
        val at=Instant.ofEpochMilli(wall).atZone(ZoneId.of(g.getString("zone")))
        if(g.optBoolean("once")&&g.optString("activeDay")!=at.toLocalDate().toString())return "Allowed"
        val minute=at.hour*60+at.minute
        val ranges=g.optJSONArray("ranges")?:return "Restricted"
        var result=""
        for(i in 0 until ranges.length()){
            val r=ranges.getJSONObject(i)
            val from=r.getInt("from")
            val to=r.getInt("to")
            if(from<to&&minute !in from until to||from>to&&minute in to until from)continue
            val day=if(from>to&&minute<to)at.minusDays(1)else at
            val days=r.getJSONArray("days")
            if((0 until days.length()).none{days.getInt(it)==day.dayOfWeek.value})continue
            val rule=r.getString("rule")
            if(rule=="Blocked")return rule
            if(result.isEmpty()||rule=="Restricted")result=rule
        }
        return result.ifEmpty{"Restricted"}
    }
    fun grant(minutes:Int,exception:Boolean=false){
        passID=UUID.randomUUID().toString()
        emergency=exception
        session=if(exception)120000L else minOf(maximum,minutes*60000L)
        warned=false
        event(if(exception)"emergency" else "open")
        refresh()
    }
    fun attempt(){event("attempt")}
    fun leave(manual:Boolean=false){
        if(manual&&session<=0)event("decline")
        if(session>0){
            event(if(manual)"leave" else "exit")
            cooldownUntil=SystemClock.elapsedRealtime()+(active?.optInt("cooldown")?:0)*60000L
        }
        passID=""
        session=0
        emergency=false
        refresh(false)
    }
    fun tick(pkg:String,panel:Boolean,focus:Boolean,continuous:Long):Boolean{
        val now=SystemClock.elapsedRealtime()
        val wall=System.currentTimeMillis()
        val delta=now-previous
        val clockJump=kotlin.math.abs(wall-lastWall-delta)>10000L
        previous=now
        lastWall=wall
        if(clockJump){if(session>0)leave();lastSuccess=-60000;for(i in 0 until groups.length())groups.getJSONObject(i).put("offline",0);refresh()}
        val g=if(pkg !in approved)null else (0 until groups.length()).asSequence().map{groups.getJSONObject(it)}.firstOrNull{v->
            val targets=v.getJSONArray("targets")
            (0 until targets.length()).any{targets.getString(it)==pkg}
        }
        if(g==null || g.optBoolean("needsDaily")){
            if(now-lastHere>8000&&session>0)leave()
            if(now-lastSync>30000&&(queue.isNotEmpty()||now-lastSync>180000))refresh(false)
            if(now-lastHere>8000)previousPackage=""
            return false
        }
        if(chosen!=g.getString("id")){
            if(session>0)leave()
            chosen=g.getString("id")
            cooldownUntil=0L
            session=0
            refresh()
        }
        active=g
        lastHere=now
        if(now-lastSync>=30000)refresh()
        val same=pkg==previousPackage && !clockJump
        previousPackage=pkg
        val rule=schedule(g,wall)
        val tighten=focus&&g.optBoolean("focus")
        if(rule=="Allowed"&&!tighten){if(session>0)leave();return false}
        val automatic=DailyStore.prefs(c).contains("upload")
        val online=automatic&&now-lastSuccess<45000L
        var pending=0L
        val start=Instant.ofEpochMilli(wall).atZone(ZoneId.of(g.getString("zone"))).let { it.toLocalDate().atStartOfDay(it.zone).toInstant().toEpochMilli() }
        // A previous exit can release the lease even if the next app belongs
        // to this same group. Do not strand a new entry for a whole sync period.
        val needsSlice=g.optLong("remaining")>0 && g.optString("blocked").isEmpty() &&
            (g.optLong("offline")<=0||g.optLong("leaseUntil")<=wall)
        if(!sending&&(wall>=g.optLong("reset")||needsSlice)&&now-lastSync>=5000)refresh()
        for(v in queue)if(v.optString("group")==chosen&&v.optString("event").isEmpty())pending+=maxOf(0L,v.optLong("end")-maxOf(start,v.optLong("start")))
        val outstanding=if(automatic&&wall<g.optLong("leaseUntil")&&wall<g.optLong("reset"))minOf(g.optLong("remaining"),g.optLong("offline")) else 0L
        val reserved=maxOf(0L,outstanding-pending)
        remaining=if(online&&reserved>0)maxOf(0L,g.optLong("remaining")-pending) else reserved
        blocked=when{
            tighten->"Focus is active"
            rule=="Blocked"->"Scheduled block"
            now<cooldownUntil->"Cooling down"
            g.optString("intervention")=="Strict"->"Strict restriction"
            reserved<=0L->if(g.optLong("remaining")>pending)"Reconnect to renew this device’s allowance" else "Allowance reached"
            session<=0&&g.optInt("opensLeft",-1)==0->"Open limit reached"
            g.optString("blocked").startsWith("Cooling")->g.optString("blocked")
            else->""
        }
        if(blocked.isNotEmpty()&&!emergency&&session>0)leave()
        val observed=DailyLimitRules.charge(delta,continuous,same,panel)
        if(session>0&&observed>0L){
            val spent=minOf(observed,session,if(emergency)session else reserved)
            if(spent>0L&&!emergency)event("",spent)
            session-=spent
            if(!emergency) remaining=maxOf(0L,remaining-spent)
            if(!emergency&&spent>=reserved)session=0L
            if(!warned&&session in 1..60000){warned=true;warn()}
            if(session<=0){session=1;leave()}
        }
        return session<=0
    }
}
