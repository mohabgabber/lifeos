package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.*
import android.content.pm.ShortcutInfo
import android.content.pm.ShortcutManager
import android.graphics.drawable.Icon
import android.appwidget.*
import android.content.*
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.service.quicksettings.TileService
import android.widget.RemoteViews

// Only an immutable launcher PendingIntent reaches DailyLaunch. The exported
// main activity ignores extras. Shortcuts never bypass a device or app PIN.
internal object DailyLinks{
    val names=listOf("Today","Water","Meal","Focus","Steps","Sleep","Planner","Usage","Weight","Meditation","Routine","Quiet","Capture","Limits","Timer","Expense","Shield","Log water","Task","Review")
    private val routes=names+WellbeingNotice.labels.map{"pause/$it"}
    private val reminderId=Regex("[A-Za-z0-9_-]{43}")
    private val shortcuts=mapOf(
        "capture" to "Capture","task" to "Task","expense" to "Expense","focus" to "Focus",
        "timer" to "Timer","daily" to "Today","agenda" to "Planner","shield" to "Shield",
        "water" to "Water","meal" to "Meal","limits" to "Limits")
    fun configure(c:Context,keys:List<String>):Boolean {
        val manager=c.getSystemService(ShortcutManager::class.java)
        val items=keys.distinct().take(manager.maxShortcutCountPerActivity).mapIndexed { rank,key ->
            val label=shortcuts.getValue(key)
            ShortcutInfo.Builder(c,"lifeos.$key")
                .setShortLabel(label)
                .setIcon(Icon.createWithResource(c,R.drawable.lifeos_monochrome))
                .setRank(rank)
                .setActivity(ComponentName(c,MainActivity::class.java))
                .setIntent(Intent(c,DailyLaunch::class.java).setAction(label))
                .build()
        }
        return manager.setDynamicShortcuts(items)
    }
    private var next=""
    private var until=0L
    fun link(c:Context,key:String,claim:String?=null):PendingIntent {
        val intent=Intent(c,DailyLaunch::class.java).setAction(key).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if(claim!=null) intent.putExtra("reminderId",claim)
        return PendingIntent.getActivity(c,5200+routes.indexOf(key),intent,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }
    fun open(key:String,claim:String?=null){
        if(key !in routes && !Glances.valid(key))return
        // An occurrence survives a process restart in the immutable PendingIntent.
        // Only a private notification route can carry it to the signed-in session.
        next=if(key.startsWith("pause/")&&claim!=null&&reminderId.matches(claim)) "$key/$claim" else key
        until=SystemClock.elapsedRealtime()+60000
    }
    fun take(c:Context):String{
        if(c.getSystemService(KeyguardManager::class.java).isKeyguardLocked||SystemClock.elapsedRealtime()>until)return ""
        return next.also{next=""}
    }
}
class DailyLaunch:Activity(){
    override fun onCreate(b:Bundle?){
        super.onCreate(b)
        if(b==null)DailyLinks.open(intent.action.orEmpty(),intent.getStringExtra("reminderId"))
        startActivity(Intent(this,MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP))
        finish()
    }
}
class DailyTile:DailyActionTile("Focus")
class CaptureTile:TileService(){
    @Suppress("DEPRECATION")
    override fun onClick(){
        super.onClick()
        unlockAndRun{
            if(Build.VERSION.SDK_INT>=34)startActivityAndCollapse(DailyLinks.link(this,"Capture"))
            else startActivityAndCollapse(Intent(this,DailyLaunch::class.java).setAction("Capture").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }
}
class DailyWidget:AppWidgetProvider(){
    override fun onUpdate(c:Context,m:AppWidgetManager,ids:IntArray){
        val p=c.getSharedPreferences("daily.widgets",Context.MODE_PRIVATE)
        for(id in ids){
            val name=DailyLinks.names[p.getInt("item$id",0)%DailyLinks.names.size]
            val views=RemoteViews(c.packageName,R.layout.daily_widget)
            views.setTextViewText(R.id.daily_action,name)
            views.setOnClickPendingIntent(R.id.daily_action,DailyLinks.link(c,name))
            views.setOnClickPendingIntent(R.id.daily_water,DailyLinks.link(c,"Water"))
            views.setOnClickPendingIntent(R.id.daily_next,PendingIntent.getBroadcast(c,id,
                Intent(c,DailyWidget::class.java).setAction("cycle").putExtra("id",id),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            m.updateAppWidget(id,views)
        }
    }
    override fun onReceive(c:Context,i:Intent){
        if(i.action!="cycle"){super.onReceive(c,i);return}
        val p=c.getSharedPreferences("daily.widgets",Context.MODE_PRIVATE)
        val id=i.getIntExtra("id",-1)
        if(id<0)return
        p.edit().putInt("item$id",(p.getInt("item$id",0)+1)%DailyLinks.names.size).apply()
        onUpdate(c,AppWidgetManager.getInstance(c),intArrayOf(id))
    }
    override fun onDeleted(c:Context,ids:IntArray){
        val editor=c.getSharedPreferences("daily.widgets",Context.MODE_PRIVATE).edit()
        ids.forEach{editor.remove("item$it")};editor.apply()
    }
}

abstract class DailyActionTile(private val actionName:String):TileService(){
    private var busy=false
    private var undo=false
    override fun onStartListening(){
        super.onStartListening()
        busy=false
        qsTile?.let{tile->
            if(actionName=="Log water"){
                undo=Glances.hasUndo(this)
                tile.label=if(undo)"Undo water" else actionName
            }
            tile.state=if(Glances.tileActive(this,actionName.lowercase()))android.service.quicksettings.Tile.STATE_ACTIVE else android.service.quicksettings.Tile.STATE_INACTIVE
            tile.updateTile()
        }
    }
    @Suppress("DEPRECATION")
    override fun onClick(){
        super.onClick()
        if(busy)return
        busy=true
        unlockAndRun{
            fun open(){
                if(Build.VERSION.SDK_INT>=34)startActivityAndCollapse(DailyLinks.link(this,actionName))
                else startActivityAndCollapse(Intent(this,DailyLaunch::class.java).setAction(actionName).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            if(actionName!="Log water"){open();return@unlockAndRun}
            Glances.water(this,undo){state->
                if(state=="open"&&!undo){open();return@water}
                busy=false
                undo=Glances.hasUndo(this)
                qsTile?.let{
                    it.label=if(undo)"Undo water" else actionName
                    it.updateTile()
                }
            }
        }
    }
}
class ActivityTimerTile:DailyActionTile("Timer")
class ShieldTile:DailyActionTile("Shield")
class WaterTile:DailyActionTile("Log water")
class ExpenseTile:DailyActionTile("Expense")
