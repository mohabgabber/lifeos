package co.gabber.expenseledger

/** Intersect screen-on time with opted-in Planner periods. Input is local to
 * the device. Only aggregate minutes and opaque item identifiers survive. */
internal object ScheduleUsage {
    data class Window(val id:String, val start:Long, val end:Long, val work:Boolean)
    private val key = Regex("[a-zA-Z0-9_-]{8,150}")
    fun parse(items: List<Map<String,Any>>):List<Window> =
        items.take(512).mapNotNull { item ->
            val id=item["id"] as? String ?:return@mapNotNull null
            val start=(item["start"] as? Number)?.toLong() ?:return@mapNotNull null
            val end=(item["end"] as? Number)?.toLong() ?:return@mapNotNull null
            if(!key.matches(id)||start<=0||end<=start)return@mapNotNull null
            Window(id,start,end,item["work"]==true)
        }

    private fun merge(input:List<Pair<Long,Long>>):List<Pair<Long,Long>> {
        val result = mutableListOf<Pair<Long,Long>>()
        for ((a,b) in input.sortedBy { it.first }) {
            if (a>=b) continue
            val prev=result.lastOrNull()
            if (prev==null||prev.second<a) result.add(a to b)
            else if (b>prev.second) result[result.lastIndex]=prev.first to b
        }
        return result
    }

    fun minutes(windows:List<Window>, screen:List<Pair<Long,Long>>, lo:Long, hi:Long):Map<String,Double> {
        if(lo>=hi)return emptyMap()
        val selected = windows.filter { it.start<hi && it.end>lo }
        if(selected.isEmpty()) return emptyMap()
        val active = merge(screen)
        fun duration(group:List<Window>):Double {
            var total=0L
            val times=merge(group.map { maxOf(it.start,lo) to minOf(it.end,hi) })
            var n=0
            for((a,b) in times) {
                while(n<active.size && active[n].second<=a)n++
                var i=n
                while(i<active.size && active[i].first<b) {
                    val (s,e)=active[i++]
                    total+=maxOf(0L,minOf(e,b)-maxOf(s,a))
                }
            }
            return kotlin.math.round(total / 600.0) / 100
        }
        val result = mutableMapOf<String,Double>()
        for ((work,items) in selected.groupBy{it.work}) {
            result[if(work)"workScreen" else "meetingScreen"]=duration(items)
        }
        for ((id,items) in selected.groupBy{it.id}.entries.take(45)) {
            result["during:$id"]=duration(items)
        }
        return result
    }
}
