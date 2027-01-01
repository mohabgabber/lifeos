package co.gabber.expenseledger

import java.time.ZoneId
import java.time.ZonedDateTime

fun main() {
    val zone = ZoneId.of("America/New_York")
    val date = ZonedDateTime.of(2026,11,1,0,30,0,0,zone)
    val t = date.toInstant().toEpochMilli()
    check(DailyReading.live(t, t+1800000,t+2000))
    check(!DailyReading.live(t, t+1800001,t+1))
    check(!DailyReading.live(t, t+30000,t+30000))
    check(!DailyReading.live(t, t+1800000,t+120001))
    val next = date.plusDays(1).toInstant().toEpochMilli()
    fun cell(k: String, value: Double?=null, end: Long=0L, at: Long=0L, paused: Boolean=false,
        total: Int=0, ar: Boolean=false) = DailyReading.cell(k,value,total,at,end,paused,t,ar,zone)
    check(cell("Water",250.0)["value"]=="250 mL")
    check(cell("Sleep",7.5)["value"]=="7.5 h")
    check(cell("Planner",at=next)["value"]=="+1 · 00:30")
    check(cell("Planner",at=t-1)["value"]=="—")
    check(cell("Planner",at=next+86400000)["value"]=="—")
    check(cell("Usage",99.0)["value"]=="99 min")
    check(cell("Focus",end=t+10000)["end"]==t+10000)
    check(cell("Focus",paused=true,ar=true)["value"]=="متوقف")
    check(cell("Routine",2.0,total=4)["value"]=="2 / 4")
    check(cell("Routine",5.0,total=4)["value"]=="—")
    check(cell("Steps",1540.0)["value"]=="1,540")
    check(cell("Steps",Double.NaN)["value"]=="—")
    check(cell("Steps")["value"]=="—")
    check(runCatching{cell("Title")}.isFailure)
    println("Widget expiry, private numeric formatting, fallback day and day boundaries passed.")
}
