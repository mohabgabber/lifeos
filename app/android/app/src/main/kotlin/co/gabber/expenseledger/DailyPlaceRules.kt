package co.gabber.expenseledger

import kotlin.math.*

internal object DailyPlaceRules {
    const val maxGap=25*60_000L
    data class Reading(val at:Long,val lat:Double,val lon:Double,val accuracy:Int,val light:Double?=null,val pressure:Double?=null)
    data class Zone(val name:String,val lat:Double,val lon:Double,val radius:Int)
    data class Stop(val name:String,val start:Long,var end:Long)

    fun distance(a:Reading,b:Zone):Double{
        fun h(d:Double)=sin(Math.toRadians(d)*.5).pow(2)
        val d=h(a.lat-b.lat)+cos(Math.toRadians(a.lat))*cos(Math.toRadians(b.lat))*h(a.lon-b.lon)
        return 12742000*asin(sqrt(d.coerceIn(0.0,1.0)))
    }
    // Never infer a visit from a single sample or count through an outage.
    fun visits(readings:List<Reading>,places:List<Zone>):List<Stop>{
        val out=mutableListOf<Stop>()
        var last=0L
        var current=""
        for(point in readings){
            val nearest=places.mapNotNull{ zone ->
                if(point.accuracy>zone.radius)null
                else distance(point,zone).takeIf {m->m<=zone.radius}?.let {m->zone.name to m}
            }.minByOrNull{it.second}?.first.orEmpty()
            if(nearest.isNotEmpty() && current==nearest && point.at-last in 1..maxGap){
                val prev=out.lastOrNull()
                if(prev!=null&&prev.name==nearest&&prev.end==last&&point.at-prev.start<=86400000L)prev.end=point.at
                else out.add(Stop(nearest,last,point.at))
            }
            last=point.at
            current=nearest
        }
        return out
    }
}
