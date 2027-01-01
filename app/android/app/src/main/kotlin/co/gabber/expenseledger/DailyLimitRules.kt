package co.gabber.expenseledger

import java.time.LocalDateTime
import kotlin.random.Random

internal object DailyLimitRules {
    fun applies(at: LocalDateTime, from: Int, to: Int, weekdays: IntArray?): Boolean {
        val start = if (from > to && at.hour < to) at.minusDays(1) else at
        if (weekdays != null && start.dayOfWeek.value !in weekdays) return false
        return when {
            from == to -> true
            from < to -> at.hour in from until to
            else -> at.hour >= from || at.hour < to
        }
    }

    data class Puzzle(val prompt: String, val answer: String)

    fun sum(level: Int, random: Random = Random.Default): Puzzle {
        val limit = 5 + level.coerceIn(0, 6) / 2
        val a = limit + 1 + random.nextInt(4)
        val b = random.nextInt(2, limit + 1)
        val pick = random.nextInt(1, limit)
        val c = if (pick >= b) pick + 1 else pick
        return if (random.nextBoolean()) Puzzle("$a + $b − $c", (a + b - c).toString())
            else Puzzle("$a − $b + $c", (a - b + c).toString())
    }

    fun nextLevel(level: Int, firstTry: Boolean, elapsed: Long): Int =
        (level + when {
            !firstTry || elapsed > 30000 -> -1
            elapsed < 15000 -> 1
            else -> 0
        }).coerceIn(0, 6)

    // A session is permission to spend time, never evidence of foreground use.
    fun charge(elapsed: Long, continuous: Long, same: Boolean, covered: Boolean): Long =
        if (!same || covered || elapsed !in 1L..5000L) 0L
        else minOf(elapsed, continuous.coerceAtLeast(0L))
}
