package co.gabber.expenseledger

import java.text.NumberFormat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToLong

// Render only known numeric fields. Never copy a server string to the launcher.
internal object DailyReading {
    val keys = setOf("Steps","Water","Sleep","Planner","Routine","Focus","Usage")
    fun live(sample: Long, until: Long, now: Long) =
        sample in (now-120000)..(now+120000) && until > now &&
            until > sample && until <= sample + 1800000L

    fun cell(name: String, value: Double?, total: Int, at: Long, end: Long,
        paused: Boolean, now: Long, arabic: Boolean, zone: ZoneId): Map<String,Any> {
        require(name in keys)
        val locale = if (arabic) Locale.forLanguageTag("ar") else Locale.ENGLISH
        val num = NumberFormat.getNumberInstance(locale)
        num.maximumFractionDigits = 1
        val amount = value?.takeIf { it.isFinite() && it >= 0 && it < 1e10 }
        val count = amount?.let { num.format(it.roundToLong()) }
        val minutes = count?.let { it + if (arabic) " د" else " min" }
        val running = name=="Focus" && !paused && end in (now+1)..(now+86400000)
        val text = when (name) {
            "Planner" -> if (at>now && at-now<176400000L) {
                val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
                val time = Instant.ofEpochMilli(at).atZone(zone)
                val prefix = when (time.toLocalDate()) {
                    today -> ""
                    today.plusDays(1) -> "+1 · "
                    else -> return mapOf("key" to name,"value" to "—")
                }
                prefix + time.format(DateTimeFormatter.ofPattern("HH:mm",locale))
            } else null
            "Focus" -> when {
                paused -> if (arabic) "متوقف" else "Paused"
                running -> null
                else -> minutes
            }
            "Usage" -> minutes
            "Steps" -> count
            "Sleep" -> amount?.let { num.format(it) + if (arabic) " س" else " h" }
            "Water" -> count?.let { it + if (arabic) " مل" else " mL" }
            "Routine" -> if (count != null && amount in 1.0..total.toDouble()) "$count / ${num.format(total)}" else null
            else -> null
        }
        return mapOf("key" to name,"value" to (text ?: "—"),"end" to if(running) end else 0L)
    }
}
