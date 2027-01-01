package co.gabber.expenseledger

import android.content.Context
import android.content.pm.PackageManager
import android.hardware.*
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock

// This listener is intentionally short-lived and foreground-only. It does
// not treat an old Health Connect record as a live measurement.
internal class WorkoutPulse(private val c:Context):SensorEventListener {
    private val manager=c.getSystemService(SensorManager::class.java)
    private val sensor get()=manager.getDefaultSensor(Sensor.TYPE_HEART_RATE)
    private val expiry=Handler(Looper.getMainLooper())
    private var active=false
    private var bpm=0
    private var stamp=0L
    val permission get()=if(Build.VERSION.SDK_INT>=36)"android.permission.health.READ_HEART_RATE" else "android.permission.BODY_SENSORS"
    fun supported()=sensor!=null
    fun granted()=c.checkSelfPermission(permission)==PackageManager.PERMISSION_GRANTED
    fun stop(){
        expiry.removeCallbacksAndMessages(null)
        if(active)manager.unregisterListener(this)
        active=false
        bpm=0
        stamp=0L
    }
    fun read():Map<String,Any>{
        val reader=sensor?:return mapOf("sensor" to false)
        if(!granted()){stop();return mapOf("sensor" to true,"granted" to false)}
        if(!active)active=manager.registerListener(this,reader,SensorManager.SENSOR_DELAY_NORMAL)
        expiry.removeCallbacksAndMessages(null)
        expiry.postDelayed({stop()},8000)
        val current=SystemClock.elapsedRealtime()-stamp in 0L..12000L
        return mapOf("sensor" to true,"granted" to true,"active" to active,"bpm" to if(current)bpm else 0)
    }
    override fun onSensorChanged(event:SensorEvent){
        val rate=event.values.firstOrNull()?.toInt()?:0
        bpm=if(active&&rate in 1..300&&event.accuracy>SensorManager.SENSOR_STATUS_UNRELIABLE)rate else 0
        stamp=event.timestamp/1000000L
    }
    override fun onAccuracyChanged(sensor:Sensor?,accuracy:Int){
        if(accuracy<=SensorManager.SENSOR_STATUS_UNRELIABLE)bpm=0
    }
}
