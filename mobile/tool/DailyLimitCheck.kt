package co.gabber.expenseledger

import java.time.LocalDateTime
import kotlin.random.Random

fun main() {
    val places = listOf(DailyPlaceRules.Zone("Cafe", 30.001, 31.0, 250),
        DailyPlaceRules.Zone("Library", 30.0, 31.0, 250))
    fun point(minute: Int, accuracy: Int = 20) =
        DailyPlaceRules.Reading(minute * 60000L, 30.0001, 31.0, accuracy)
    check(DailyPlaceRules.visits(listOf(point(1)), places).isEmpty())
    check(DailyPlaceRules.visits(listOf(point(1), point(5, 300), point(10)), places).isEmpty())
    check(DailyPlaceRules.visits(listOf(point(1), point(30)), places).isEmpty())
    val stops = DailyPlaceRules.visits(listOf(point(1), point(5), point(10), point(60), point(70)), places)
    check(stops.size == 2 && stops.all { it.name == "Library" })
    check(stops.first().end - stops.first().start == 9 * 60000L)

    val monday = LocalDateTime.parse("2026-04-06T23:00")
    val days = intArrayOf(1)
    check(DailyLimitRules.applies(monday, 22, 2, days))
    check(DailyLimitRules.applies(monday.plusHours(2), 22, 2, days))
    check(!DailyLimitRules.applies(monday.plusHours(3), 22, 2, days))
    check(!DailyLimitRules.applies(monday.plusDays(1), 22, 2, days))
    check(DailyLimitRules.applies(monday, 0, 0, null))
    for (level in 0..6) repeat(50) {
        val p = DailyLimitRules.sum(level, Random(it))
        val parts = p.prompt.split(" ")
        check(parts.size == 5)
        val a = parts[0].toInt()
        val b = parts[2].toInt()
        val c = parts[4].toInt()
        check(b != c && b in 1..8 && c in 1..8)
        val result = when (parts[1] to parts[3]) {
            "+" to "−" -> a + b - c
            "−" to "+" -> a - b + c
            else -> error(p.prompt)
        }
        check(result in 1..20 && result.toString() == p.answer)
    }
    check(DailyLimitRules.nextLevel(2,true,10000)==3)
    check(DailyLimitRules.nextLevel(2,true,22000)==2)
    check(DailyLimitRules.nextLevel(2,false,12000)==1)
    check(DailyLimitRules.charge(1800,0,true,false)==0L)
    check(DailyLimitRules.charge(1800,100,true,false)==100L)
    check(DailyLimitRules.charge(1800,1800,true,true)==0L)
    check(DailyLimitRules.charge(1800,1800,false,false)==0L)
    check(DailyLimitRules.charge(8000,8000,true,false)==0L)
}
