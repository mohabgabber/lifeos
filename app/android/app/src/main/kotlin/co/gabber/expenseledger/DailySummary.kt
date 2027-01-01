package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.AlarmManager
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.text.format.DateFormat
import android.view.View
import android.widget.RemoteViews
import io.flutter.plugin.common.MethodCall
import java.util.Date

// No account tokens, storage, sensor reads or network access in the launcher.
// Only the bounded set of opted-in values lives in this process.
class DailySummary : AppWidgetProvider() {
    private data class Cell(val key: String, val value: String, val end: Long)
    private data class Panel(val arabic: Boolean, val left: String, val right: String,
                             val cells: List<Cell>, val sample: Long, val until: Long,
                             val deadline: Long, val counter: LiveStepCount?) {
        fun live(now: Long, elapsed: Long): Boolean =
            now >= sample && now < until && elapsed < deadline
    }
    companion object {
        private val labels = mapOf(
            "Today" to "اليوم", "Water" to "الماء", "Meal" to "وجبة", "Focus" to "تركيز",
            "Steps" to "خطوات", "Sleep" to "نوم", "Planner" to "الموعد", "Usage" to "الشاشة",
            "Weight" to "الوزن", "Meditation" to "تأمل", "Routine" to "روتين"
        )
        private val groups = intArrayOf(R.id.ds_first, R.id.ds_second, R.id.ds_third)
        private val headings = intArrayOf(R.id.ds_name0, R.id.ds_name1, R.id.ds_name2)
        private val readings = intArrayOf(R.id.ds_reading0, R.id.ds_reading1, R.id.ds_reading2)
        private val clocks = intArrayOf(R.id.ds_clock0, R.id.ds_clock1, R.id.ds_clock2)
        private var current: Panel? = null
        private val handler = android.os.Handler(android.os.Looper.getMainLooper())
        private var pendingSteps: Runnable? = null

        // The step service already runs on the main looper. Coalesce sensor
        // bursts and redraw only the latest authorized panel, never an old one.
        fun steps(c: Context, owner: String, date: String, count: Long) {
            val panel = current ?: return
            val counter = panel.counter ?: return
            if (!counter.accepts(owner, date, count)) return
            if (!panel.live(System.currentTimeMillis(), SystemClock.elapsedRealtime())) {
                refresh(c)
                return
            }
            val locale = if (panel.arabic) java.util.Locale.forLanguageTag("ar") else java.util.Locale.ENGLISH
            val number = java.text.NumberFormat.getIntegerInstance(locale).format(count)
            val cells = panel.cells.map { if (it.key == "Steps") it.copy(value = number) else it }
            current = panel.copy(cells = cells, counter = counter.copy(value = count))
            if (pendingSteps != null) return
            val app = c.applicationContext
            val task = Runnable {
                pendingSteps = null
                runCatching { refresh(app) }
            }
            pendingSteps = task
            handler.postDelayed(task, 20000)
        }

        fun stopSteps(c: Context) {
            val panel = current ?: return
            if (panel.counter == null) return
            current = panel.copy(cells = panel.cells.filterNot { it.key == "Steps" }, counter = null)
            refresh(c)
        }
        private fun alarm(c: Context) = PendingIntent.getBroadcast(c, 5806,
            Intent(c, DailySummary::class.java).setAction("daily.refresh"), PendingIntent.FLAG_IMMUTABLE)

        fun update(c: Context, call: MethodCall) {
            val now = System.currentTimeMillis()
            fun action(k: String, fallback: String) = call.argument<String>(k)?.takeIf { it in labels } ?: fallback
            val until = (call.argument<Number>("until")?.toLong() ?: 0L).coerceAtMost(now + 1800000)
            val cells = call.argument<List<Map<String,Any>>>("cards").orEmpty().take(3).mapNotNull {
                val key = it["key"] as? String ?: return@mapNotNull null
                if (key !in labels) return@mapNotNull null
                val text = (it["value"] as? String)?.take(24) ?: return@mapNotNull null
                Cell(key, text, (it["end"] as? Number)?.toLong() ?: 0L)
            }
            val counter = if (until > now && cells.any { it.key == "Steps" })
                LiveStepCount.bind(call.argument<String>("counterOwner"), call.argument<String>("counterDay"),
                    call.argument<Number>("counterBase")?.toLong())
            else null
            current = Panel(call.argument<Boolean>("arabic") == true, action("left","Water"), action("right","Meal"),
                if (until > now) cells else emptyList(), now, until, SystemClock.elapsedRealtime() + (until - now), counter)
            refresh(c)
        }
        fun clear(c: Context) {
            current = null
            refresh(c)
        }
        fun refresh(c: Context) {
            pendingSteps?.let { handler.removeCallbacks(it) }
            pendingSteps = null
            val m = AppWidgetManager.getInstance(c)
            val ids = m.getAppWidgetIds(ComponentName(c, DailySummary::class.java))
            val now = System.currentTimeMillis()
            val elapsed = SystemClock.elapsedRealtime()
            var panel = current
            if (panel != null && !panel.live(now, elapsed)) {
                panel = panel.copy(cells = emptyList(), counter = null)
                current = panel
            } else if (panel?.counter != null && !StepCounterService.permitted(c)) {
                panel = panel.copy(cells = panel.cells.filterNot { it.key == "Steps" }, counter = null)
                current = panel
            }
            val a = c.getSystemService(AlarmManager::class.java)
            val pending = alarm(c)
            a.cancel(pending)
            if (ids.isEmpty()) return
            val unlocked=!c.getSystemService(android.app.KeyguardManager::class.java).isKeyguardLocked
            val all=if(unlocked)panel?.cells.orEmpty() else emptyList()
            var next = panel?.until ?: 0
            for(widgetId in ids){
            val options=m.getAppWidgetOptions(widgetId)
            val width=options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH,250)
            val scale=c.resources.configuration.fontScale.coerceAtLeast(1f)
            val count=when{width<210*scale->1;width<275*scale->2;else->3}
            val cells=all.take(count)
            val ar = panel?.arabic == true
            val v = RemoteViews(c.packageName, R.layout.daily_summary)
            fun show(id: Int, visible: Boolean) = v.setViewVisibility(id, if (visible) View.VISIBLE else View.GONE)
            fun label(k: String) = if (ar) labels[k] ?: k else when(k) {
                "Planner" -> "Next appt."
                "Usage" -> "Screen"
                else -> k
            }
            fun link(id: Int, key: String) = v.setOnClickPendingIntent(id, DailyLinks.link(c, key))
            link(R.id.ds_header,"Today")
            v.setTextViewText(R.id.ds_title, if (ar) "ملخص اليوم" else "Daily summary")
            v.setTextViewText(R.id.ds_stamp, if(cells.isEmpty()) "" else DateFormat.getTimeFormat(c).format(Date(panel!!.sample)))
            show(R.id.ds_empty, cells.isEmpty())
            show(R.id.ds_cards, cells.isNotEmpty())
            v.setTextViewText(R.id.ds_empty, if(ar) "افتح يومي لتحديث الملخص" else "Open Daily to refresh or choose figures")
            link(R.id.ds_empty, "Today")
            show(R.id.ds_stamp,width>=220*scale)
            for (i in groups.indices) {
                val cell = cells.getOrNull(i)
                show(groups[i], cell != null)
                if(cell == null) continue
                v.setTextViewText(headings[i], label(cell.key))
                v.setTextViewText(readings[i], if (cell.end in 1..now) "—" else cell.value)
                val timing = cell.key == "Focus" && cell.end > now
                show(readings[i], !timing)
                show(clocks[i], timing)
                if (timing) {
                    v.setChronometerCountDown(clocks[i], true)
                    v.setChronometer(clocks[i], elapsed + cell.end - now, null, true)
                    next = minOf(next,cell.end)
                }
                link(groups[i], if (cell.key == "Water" || cell.key == "Focus") "Today" else cell.key)
            }
            for ((id,key) in listOf(R.id.ds_left to (panel?.left ?: "Water"),R.id.ds_right to (panel?.right ?: "Meal"))) {
                val text = when(key) {
                    "Water" -> "+ " + label(key)
                    "Focus" -> if(ar) "ابدأ التركيز" else "Start focus"
                    "Planner" -> if(ar) "المخطط" else "Planner"
                    else -> label(key)
                }
                v.setTextViewText(id,text)
                link(id,key)
            }
            val style=c.getSharedPreferences("lifeos.widget.keys",Context.MODE_PRIVATE).getInt("style.$widgetId",0)
            val color=android.graphics.Color.parseColor(if(style==1)"#123E4B" else "#F4FAFF")
            v.setInt(R.id.ds_root,"setBackgroundResource",when(style){
                1->R.drawable.lifeos_glance_light
                2->R.drawable.lifeos_glance_transparent
                else->R.drawable.daily_summary_panel
            })
            for(id in headings+readings+clocks+intArrayOf(R.id.ds_empty,R.id.ds_title,R.id.ds_stamp))v.setTextColor(id,color)
            if(!unlocked)v.setTextViewText(R.id.ds_empty,if(ar)"افتح القفل" else "Unlock to view")
            val styleIntent=Intent(c,DailySummary::class.java).setAction("daily.style").putExtra("widget",widgetId)
            v.setContentDescription(R.id.ds_stamp,if(ar)"تغيير الخلفية" else "Change widget background")
            v.setOnClickPendingIntent(R.id.ds_stamp,PendingIntent.getBroadcast(c,widgetId,styleIntent,PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            if(cells.isEmpty())v.setTextViewText(R.id.ds_stamp,"◐")
            m.updateAppWidget(widgetId,v)
            }
            if (all.isNotEmpty() && next > now) {
                a.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME, elapsed + next - now, pending)
            }
        }
    }
    override fun onAppWidgetOptionsChanged(c:Context,m:AppWidgetManager,id:Int,b:android.os.Bundle)=refresh(c)
    override fun onUpdate(c: Context, m: AppWidgetManager, ids: IntArray) = refresh(c)
    override fun onEnabled(c: Context) { runCatching { DailyWidgetSync.schedule(c) } }
    override fun onDisabled(c: Context) {
        DailyWidgetSync.invalidate()
        clear(c)
        runCatching { DailyWidgetSync.schedule(c) }
    }
    override fun onReceive(c: Context, i: Intent) {
        when(i.action) {
            "daily.style"->{
                val id=i.getIntExtra("widget",-1)
                if(id !in AppWidgetManager.getInstance(c).getAppWidgetIds(ComponentName(c, DailySummary::class.java)))return
                val prefs=c.getSharedPreferences("lifeos.widget.keys",Context.MODE_PRIVATE)
                prefs.edit().putInt("style.$id",(prefs.getInt("style.$id",0)+1)%3).apply()
                refresh(c)
            }
            "daily.refresh", Intent.ACTION_TIME_CHANGED, Intent.ACTION_TIMEZONE_CHANGED, Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> clearOrRefresh(c, i.action)
            else -> super.onReceive(c,i)
        }
    }
    private fun clearOrRefresh(c: Context, action: String?) {
        if (action == "daily.refresh") refresh(c) else {
            DailyWidgetSync.invalidate()
            clear(c)
            runCatching { DailyWidgetSync.schedule(c) }
        }
    }
}
