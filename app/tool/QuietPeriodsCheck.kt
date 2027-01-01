package co.gabber.expenseledger

import co.gabber.expenseledger.QuietPeriods.HOUR
import co.gabber.expenseledger.QuietPeriods.Window

fun main() {
    val now = 100L * 24 * HOUR
    fun interval(a: Int, b: Int) = Window(now + a*HOUR, now + b*HOUR)
    val upcoming = listOf(interval(6,7), interval(-1,1), interval(0,2), interval(2,4), interval(8,9))
    check(QuietPeriods.merge(upcoming, now) == listOf(interval(-1,4), interval(6,7), interval(8,9)))
    check(QuietPeriods.next(upcoming, now, 0) == true to (now + 4*HOUR))
    check(QuietPeriods.next(upcoming, now, now + 4*HOUR) == false to (now + 6*HOUR))
    check(QuietPeriods.next(upcoming, now + 4*HOUR, 0) == false to (now + 6*HOUR))
    check(QuietPeriods.next(upcoming, now + 6*HOUR, 0) == true to (now + 7*HOUR))
    check(QuietPeriods.next(upcoming, now + 9*HOUR, 0) == false to 0L)
    check(QuietPeriods.next(emptyList(), now, 0) == false to 0L)
    val bad = listOf(interval(-1,0), interval(1,1), interval(1,-1), interval(2,15), interval(169,170), Window(-1,now+1))
    check(QuietPeriods.merge(bad,now).isEmpty())
    check(QuietPeriods.merge(listOf(interval(168,180)),now).size == 1)
    check(QuietPeriods.next(listOf(interval(0,2)), now, now + HOUR) == false to (now + HOUR))
    println("Quiet period boundaries, merging, snoozing, limits and expiry passed")
}
