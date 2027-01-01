package co.gabber.expenseledger

import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.provider.Settings
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec

// Keep opt-in device-only data out of the signals exported to the server.
// Authenticate the owner and slot so a location blob cannot replace a plan.
internal object DailyPrivate {
    @Synchronized fun get(c:Context,owner:String,slot:String):JSONObject {
        check(owner.isNotEmpty() && DailyStore.owner(c)==owner)
        val raw=DailyStore.prefs(c).getString(slot,null)?:return JSONObject()
        val data=Base64.decode(raw,Base64.NO_WRAP)
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE,DailyStore.key(),GCMParameterSpec(128,data,0,12))
        cipher.updateAAD("daily/$owner/$slot".toByteArray())
        return JSONObject(String(cipher.doFinal(data,12,data.size-12),Charsets.UTF_8))
    }
    @Synchronized fun set(c:Context,owner:String,slot:String,v:JSONObject){
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE,DailyStore.key())
        cipher.updateAAD("daily/$owner/$slot".toByteArray())
        val raw=cipher.iv+cipher.doFinal(v.toString().toByteArray())
        check(owner.isNotEmpty()&&DailyStore.owner(c)==owner)
        check(DailyStore.prefs(c).edit().putString(slot,Base64.encodeToString(raw,Base64.NO_WRAP)).commit())
    }

    const val SCHEDULE="weeklyLimits"
    fun remember(c:Context,id:String,plan:Intent){
        val limits=JSONObject()
        for(pkg in plan.getStringArrayListExtra("blocked").orEmpty()){
            limits.put(pkg,plan.getIntExtra("max/$pkg",0))
        }
        val payload=JSONObject().put("groups",plan.getStringExtra("groups")).put("limits",limits).put("days",JSONArray(plan.getIntArrayExtra("days")!!.toList()))
            .put("from",plan.getIntExtra("from",0)).put("to",plan.getIntExtra("to",0))
            .put("reminder",plan.getStringExtra("reminder")).put("puzzle",plan.getBooleanExtra("puzzle",false))
        set(c,id,SCHEDULE,payload)
    }
    fun resume(c:Context,id:String){
        if(id.isEmpty()||!DailyStore.prefs(c).contains(SCHEDULE)||FocusWindow.running)return
        if(!Settings.canDrawOverlays(c)||!DailyUsage.granted(c)||!DailyStore.on(c,"usage")||
            !c.getSystemService(NotificationManager::class.java).areNotificationsEnabled())return
        val p=get(c,id,SCHEDULE)
        val limits=p.getJSONObject("limits")
        val installed=FocusWindow.installed(c)
        val apps=limits.keys().asSequence().filter{it in installed && limits.optInt(it) in 1..1440}.toList()
        if(apps.isEmpty())return
        val days=p.getJSONArray("days")
        val intent=Intent(c,FocusWindow::class.java).putExtra("owner",id)
            .putExtra("mode","Boundaries").putExtra("groups",p.optString("groups")).putExtra("repeat",true)
            .putExtra("restored",true)
            .putExtra("from",p.getInt("from")).putExtra("to",p.getInt("to"))
            .putExtra("days",IntArray(days.length()){days.getInt(it)})
            .putExtra("reminder",p.optString("reminder")).putExtra("puzzle",p.optBoolean("puzzle"))
            .putStringArrayListExtra("blocked",ArrayList(apps))
        for(pkg in apps)intent.putExtra("max/$pkg",limits.getInt(pkg))
        if(id==DailyStore.owner(c)&&DailyStore.prefs(c).contains(SCHEDULE)&&!FocusWindow.running)c.startForegroundService(intent)
    }
}
