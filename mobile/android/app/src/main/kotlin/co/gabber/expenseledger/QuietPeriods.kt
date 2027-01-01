package co.gabber.expenseledger

// Only start and end instants are needed by Android. Bound each individual
// period and combine overlaps so cancelling one never reactivates its neighbor.
internal object QuietPeriods {
    const val HOUR = 3600000L
    data class Window(val start: Long, val end: Long)

    fun merge(input: List<Window>, now: Long): List<Window> {
        val result = mutableListOf<Window>()
        for (item in input.filter {
            it.start > 0 && it.start <= now + 7*HOUR*24 &&
                it.end > now && it.end-it.start in 1..12*HOUR
        }.sortedBy { it.start }) {
            val last = result.lastOrNull()
            if (last != null && item.start <= last.end) {
                result[result.lastIndex] = Window(last.start, maxOf(last.end,item.end))
            } else {
                result.add(item)
            }
        }
        return result
    }

    fun next(items: List<Window>, now: Long, snooze: Long): Pair<Boolean,Long> {
        for (item in merge(items,now)) {
            val start = maxOf(item.start,snooze)
            if (item.end <= start) continue
            return if (start <= now) true to item.end else false to start
        }
        return false to 0L
    }
}
