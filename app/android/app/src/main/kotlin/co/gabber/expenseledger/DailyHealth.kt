package co.gabber.expenseledger

import android.content.Context
import android.provider.CalendarContract
import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.HealthConnectFeatures
import androidx.health.connect.client.permission.HealthPermission
import androidx.health.connect.client.records.*
import androidx.health.connect.client.records.metadata.Metadata
import androidx.health.connect.client.request.*
import androidx.health.connect.client.time.TimeRangeFilter
import java.time.*
import kotlin.reflect.KClass

internal object DailyHealth {
    private val groups=mapOf(
        "training" to listOf(StepsRecord::class,ExerciseSessionRecord::class,DistanceRecord::class,ActiveCaloriesBurnedRecord::class,FloorsClimbedRecord::class),
        "rest" to listOf(SleepSessionRecord::class),
        "recovery" to listOf(RestingHeartRateRecord::class,RespiratoryRateRecord::class,HeartRateVariabilityRmssdRecord::class),
        "vitals" to listOf(HeartRateRecord::class,OxygenSaturationRecord::class,WeightRecord::class,HeightRecord::class,BodyFatRecord::class,LeanBodyMassRecord::class))
    const val BACKGROUND="android.permission.health.READ_HEALTH_DATA_IN_BACKGROUND"
    fun supports(c:Context)=runCatching {
        client(c)?.features?.getFeatureStatus(HealthConnectFeatures.FEATURE_READ_HEALTH_DATA_IN_BACKGROUND)==HealthConnectFeatures.FEATURE_STATUS_AVAILABLE
    }.getOrDefault(false)
    fun permissions(group:String)=if(group=="background")setOf(BACKGROUND) else groups[group].orEmpty().map{HealthPermission.getReadPermission(it)}.toSet()
    fun client(c:Context)=if(HealthConnectClient.getSdkStatus(c)==HealthConnectClient.SDK_AVAILABLE)HealthConnectClient.getOrCreate(c) else null
    // Store only window aggregates, never raw pulse samples.
    private class Window(val from:Long, val to:Long, val sleep:Boolean, val values:MutableMap<String,Double>){
        var count=0
        var total=0L
        var atEnd=0L
        var later=0L
        var endGap=15001L
        var laterGap=15001L
        var breaths=0
        var breathSum=0.0
        fun observe(at:Long, rate:Long){
            if(at in from until to){
                count++
                total+=rate
                if(!sleep){
                    val key="BPM "+rate/20*20
                    values[key]=(values[key]?:0.0)+1.0
                    values["Peak bpm"]=maxOf(values["Peak bpm"]?:0.0,rate.toDouble())
                }
            }
            if(sleep)return
            val delta=at-to
            if(kotlin.math.abs(delta)<endGap){endGap=kotlin.math.abs(delta);atEnd=rate}
            if(kotlin.math.abs(delta-60000L)<laterGap){laterGap=kotlin.math.abs(delta-60000L);later=rate}
        }
        fun finish(){
            if(count>0)values[if(sleep)"Overnight bpm" else "Average bpm"]=total.toDouble()/count
            if(atEnd>0 && later>0)values["Recovery bpm"]=(atEnd-later).toDouble()
            if(breaths>0)values["Overnight breaths/min"]=breathSum/breaths
        }
    }
    suspend fun collect(c:Context,h:HealthConnectClient,allowed:Set<String> = groups.keys,days:Long=7):List<DailyData>{
        val grants=h.permissionController.getGrantedPermissions()
        val enabled=groups.keys.filter{it in allowed && DailyStore.on(c,it)}.flatMap{permissions(it)}.toSet().intersect(grants)
        if(enabled.isEmpty())return emptyList()
        fun can(k:KClass<out Record>)=HealthPermission.getReadPermission(k) in enabled
        val out=mutableListOf<DailyData>()
        val zone=ZoneId.systemDefault()
        val today=LocalDate.now(zone)
        val now=Instant.now()
        val period=TimeRangeFilter.between(today.minusDays(days).atStartOfDay(zone).toInstant(),now)
        val src="Health Connect"
        val windows = mutableListOf<Window>()
        fun add(k:String,v:Number?,unit:String,at:Instant,tag:String,values: Map<String,Double> = emptyMap()){
            if(v==null)return
            out+=entry("measurement",k,src,at.toEpochMilli(),at.toEpochMilli(),"connect/$tag/"+k.replace(' ','-'),
                "category" to k,"unit" to unit,"value" to v.toDouble(),"values" to values)
        }
        if(can(SleepSessionRecord::class))for(s in h.readRecords(ReadRecordsRequest(SleepSessionRecord::class,period)).records){
            val a=s.startTime.toEpochMilli();val b=s.endTime.toEpochMilli()
            if(b>now.toEpochMilli()||b-a !in 1L..48*HOUR)continue
            val stages=mutableMapOf<String,Double>()
            for(r in s.stages){
                val name=when(r.stage){
                    SleepSessionRecord.STAGE_TYPE_LIGHT->"Light"
                    SleepSessionRecord.STAGE_TYPE_DEEP->"Deep"
                    SleepSessionRecord.STAGE_TYPE_REM->"REM"
                    SleepSessionRecord.STAGE_TYPE_AWAKE,SleepSessionRecord.STAGE_TYPE_AWAKE_IN_BED,SleepSessionRecord.STAGE_TYPE_OUT_OF_BED->"Awake"
                    else->continue
                }
                if(name=="Awake" && r.startTime>s.startTime && r.endTime<s.endTime)
                    stages["Interruptions"]=(stages["Interruptions"]?:0.0)+1
                stages[name]=(stages[name]?:0.0)+Duration.between(r.startTime,r.endTime).seconds/60.0
            }
            windows+=Window(a,b,true,stages)
            val confidence=if(s.metadata.recordingMethod==Metadata.RECORDING_METHOD_MANUAL_ENTRY)"manual entry" else ""
            out+=entry("sleep","Sleep session",src,a,b,"connect/sleep/$a","values" to stages,"confidence" to confidence)
        }
        if(can(ExerciseSessionRecord::class))for(s in h.readRecords(ReadRecordsRequest(ExerciseSessionRecord::class,period)).records){
            val a=s.startTime.toEpochMilli();val b=s.endTime.toEpochMilli()
            if(b>now.toEpochMilli()||b<=a)continue
            val label=when(s.exerciseType){
                ExerciseSessionRecord.EXERCISE_TYPE_RUNNING->"Running"
                ExerciseSessionRecord.EXERCISE_TYPE_WALKING->"Walking"
                ExerciseSessionRecord.EXERCISE_TYPE_BIKING->"Cycling"
                else->"Exercise"
            }
            val values=mutableMapOf<String,Double>()
            windows+=Window(a,b,false,values)
            if(can(ActiveCaloriesBurnedRecord::class)){
                val energy=ActiveCaloriesBurnedRecord.ACTIVE_CALORIES_TOTAL
                h.aggregate(AggregateRequest(setOf(energy),TimeRangeFilter.between(s.startTime,s.endTime)))[energy]?.let{values["Active kcal"]=it.inKilocalories}
            }
            if(can(DistanceRecord::class)){
                val metric=DistanceRecord.DISTANCE_TOTAL
                h.aggregate(AggregateRequest(setOf(metric),TimeRangeFilter.between(s.startTime,s.endTime)))[metric]?.let{values["km"]=it.inKilometers}
            }
            out+=entry("activity",label,src,a,b,"connect/exercise/$a","category" to "Exercise","values" to values)
        }
        // Keep one mean per observed hour. Never substitute a value for a gap.
        val pulse=mutableMapOf<LocalDate,MutableMap<String,Double>>()
        if(can(HeartRateRecord::class)) {
            val buckets = mutableMapOf<Instant,Pair<Long,Int>>()
            var token:String?=null
            var pages=0
            do {
                val page=h.readRecords(ReadRecordsRequest(HeartRateRecord::class,period,pageSize=500,pageToken=token))
                for(record in page.records) for(sample in record.samples){
                    if(sample.time>now || sample.beatsPerMinute !in 1L..300L)continue
                    for(window in windows)window.observe(sample.time.toEpochMilli(),sample.beatsPerMinute)
                    val at=sample.time.atZone(zone).withMinute(0).withSecond(0).withNano(0).toInstant()
                    val prev=buckets[at] ?: (0L to 0)
                    buckets[at]=(prev.first+sample.beatsPerMinute) to (prev.second+1)
                }
                token=page.pageToken
                pages++
            } while(token!=null && pages<32)
            for((at,total) in buckets){
                pulse.getOrPut(at.atZone(zone).toLocalDate()){mutableMapOf()}["pulse/"+at.toEpochMilli()]=total.first.toDouble()/total.second
            }
        }
        for(i in 0L..days){
            val d=today.minusDays(i)
            val from=d.atStartOfDay(zone).toInstant()
            val end=minOf(now,d.plusDays(1).atStartOfDay(zone).toInstant())
            if(!from.isBefore(end))continue
            val span=TimeRangeFilter.between(from,end)
            val metrics=buildSet<androidx.health.connect.client.aggregate.AggregateMetric<*>>{
                if(can(StepsRecord::class))add(StepsRecord.COUNT_TOTAL)
                if(can(DistanceRecord::class))add(DistanceRecord.DISTANCE_TOTAL)
                if(can(ActiveCaloriesBurnedRecord::class))add(ActiveCaloriesBurnedRecord.ACTIVE_CALORIES_TOTAL)
                if(can(FloorsClimbedRecord::class))add(FloorsClimbedRecord.FLOORS_CLIMBED_TOTAL)
                if(can(HeartRateRecord::class))add(HeartRateRecord.BPM_AVG)
            }
            if(metrics.isNotEmpty()){
                val v=h.aggregate(AggregateRequest(metrics,span))
                val tag=d.toString()+"/"+zone.id
                add("steps",v[StepsRecord.COUNT_TOTAL],"steps",from,tag)
                add("distance",v[DistanceRecord.DISTANCE_TOTAL]?.inKilometers,"km",from,tag)
                add("active kcal",v[ActiveCaloriesBurnedRecord.ACTIVE_CALORIES_TOTAL]?.inKilocalories,"kcal",from,tag)
                add("floors",v[FloorsClimbedRecord.FLOORS_CLIMBED_TOTAL],"floors",from,tag)
                add("heart",v[HeartRateRecord.BPM_AVG],"bpm",from,tag,pulse[d].orEmpty())
            }
        }
        suspend fun <T:Record> recent(type:KClass<T>,name:String,unit:String,data:(T)->Pair<Instant,Double>){
            if(!can(type))return
            val known=mutableSetOf<LocalDate>()
            for(r in h.readRecords(ReadRecordsRequest(type,period,ascendingOrder=false,pageSize=500)).records){
                val (at,n)=data(r)
                val d=at.atZone(zone).toLocalDate()
                if(known.add(d))add(name,n,unit,at,d.toString())
            }
        }
        recent(RestingHeartRateRecord::class,"resting heart","bpm"){it.time to it.beatsPerMinute.toDouble()}
        recent(RespiratoryRateRecord::class,"breathing","breaths/min"){record->
            val at=record.time.toEpochMilli()
            for(window in windows)if(window.sleep && at in window.from until window.to){
                window.breaths++
                window.breathSum+=record.rate
            }
            record.time to record.rate
        }
        for(window in windows)window.finish()
        recent(HeartRateVariabilityRmssdRecord::class,"HRV","ms"){it.time to it.heartRateVariabilityMillis}
        recent(WeightRecord::class,"weight","kg"){it.time to it.weight.inKilograms}
        recent(HeightRecord::class,"height","cm"){it.time to it.height.inMeters*100}
        recent(BodyFatRecord::class,"body fat","%"){it.time to it.percentage.value}
        recent(LeanBodyMassRecord::class,"lean mass","kg"){it.time to it.mass.inKilograms}
        recent(OxygenSaturationRecord::class,"oxygen","%"){it.time to it.percentage.value}
        if(!h.permissionController.getGrantedPermissions().containsAll(enabled))return emptyList()
        return out
    }
    fun calendar(c:Context):List<DailyData>{
        val list=mutableListOf<DailyData>()
        val now=System.currentTimeMillis()
        val fields=arrayOf("event_id","title","begin","end","allDay")
        CalendarContract.Instances.query(c.contentResolver,fields,now-24*HOUR,now+30*24*HOUR)?.use{cursor->
            while(cursor.moveToNext()&&list.size<400){
                val name=cursor.getString(1)?.trim()?.take(90).orEmpty().ifEmpty{"Calendar event"}
                val allDay=cursor.getInt(4)!=0
                fun at(i:Int):Long{
                    val t=cursor.getLong(i)
                    return if(!allDay)t else Instant.ofEpochMilli(t).atZone(ZoneOffset.UTC).toLocalDate().atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli()
                }
                val start=at(2);val end=at(3)
                if(end-start in 1..366*24*HOUR)list+=entry("event",name,"Android calendar",start,end,"calendar/"+cursor.getLong(0)+"/"+start)
            }
        }
        return list
    }
}
