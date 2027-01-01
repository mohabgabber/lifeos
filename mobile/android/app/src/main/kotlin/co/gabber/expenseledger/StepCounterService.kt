package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.Manifest
import android.app.*
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.hardware.*
import android.os.SystemClock
import android.provider.Settings
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.time.LocalDate
import java.time.ZoneId
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject

// No location, motion samples or session tokens. The sensor reports a
// cumulative count since boot. A new installation starts at the first event.
class StepCounterService : Service(), SensorEventListener {
    private val manager by lazy { getSystemService(SensorManager::class.java) }
    private val store by lazy { prefs(this) }
    private var owner = ""
    private var totals = JSONObject()
    private var last = -1L
    private var lastSaved = 0L
    private var boot = 0
    private val handler = android.os.Handler(android.os.Looper.getMainLooper())
    private val savePending = Runnable { flush() }

    override fun onBind(intent: Intent?) = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val id = store.getString("owner", "").orEmpty()
        if (intent?.action == "stop" || id.isEmpty() || !permitted(this)) {
            disable(this)
            stopSelf()
            return START_NOT_STICKY
        }
        val channel = "step_counter"
        getSystemService(NotificationManager::class.java).createNotificationChannel(
            NotificationChannel(channel, "Step counting", NotificationManager.IMPORTANCE_LOW))
        val stop = PendingIntent.getService(this, 881, Intent(this, javaClass).setAction("stop"),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val notification = Notification.Builder(this, channel)
            .setSmallIcon(R.drawable.lifeos_monochrome).setContentTitle("Counting steps")
            .setContentText("Using the phone step counter").setOngoing(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .addAction(Notification.Action.Builder(null, "Stop", stop).build()).build()
        startForeground(881, notification)
        if (owner == id) return START_STICKY
        handler.removeCallbacks(savePending)
        owner = id
        boot = Settings.Global.getInt(contentResolver, Settings.Global.BOOT_COUNT, -1)
        totals = read(this, owner)
        last = if (boot >= 0 && totals.optInt("boot", -2) == boot) totals.optLong("last",-1) else -1
        manager.unregisterListener(this)
        if (!manager.registerListener(this, manager.getDefaultSensor(Sensor.TYPE_STEP_COUNTER),
                SensorManager.SENSOR_DELAY_NORMAL)) {
            disable(this)
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    override fun onSensorChanged(event: SensorEvent) {
        if (owner != store.getString("owner", "") || !permitted(this)) {
            stopSelf()
            return
        }
        val n = event.values.firstOrNull()?.toLong() ?: return
        val date = LocalDate.now()
        val day = date.toString()
        val delta = if (last < 0 || n < last) 0 else n - last
        totals.put(day, totals.optLong(day) + delta)
        totals.put("last", n).put("boot", boot)
        totals.keys().asSequence().filter { it.length == 10 && it < date.minusDays(7).toString() }
            .toList().forEach { totals.remove(it) }
        val wait = 5000L - (SystemClock.elapsedRealtime() - lastSaved)
        if (last < 0 || wait <= 0) {
            flush()
        } else if (!handler.hasCallbacks(savePending)) {
            // Include the last few steps even if the user stops walking.
            handler.postDelayed(savePending, wait)
        }
        last = n
    }
    private fun flush() {
        handler.removeCallbacks(savePending)
        if (owner.isEmpty() || owner != store.getString("owner","")) return
        runCatching {
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(Cipher.ENCRYPT_MODE, key())
            c.updateAAD(owner.toByteArray())
            val value = c.iv + c.doFinal(totals.toString().toByteArray())
            store.edit().putString("counts", Base64.encodeToString(value, Base64.NO_WRAP)).apply()
            lastSaved = SystemClock.elapsedRealtime()
        }
        runCatching {
            if (!permitted(this)) {
                DailySummary.stopSteps(this)
                return@runCatching
            }
            val day = LocalDate.now().toString()
            if (totals.has(day)) DailySummary.steps(this, owner, day, totals.optLong(day))
        }
    }
    override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) = Unit
    override fun onDestroy() {
        manager.unregisterListener(this)
        flush()
        super.onDestroy()
    }

    companion object {
        private const val alias = "lifeos.steps"
        private fun key(): SecretKey {
            val keys = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            (keys.getKey(alias, null) as? SecretKey)?.let { return it }
            return KeyGenerator.getInstance("AES","AndroidKeyStore").apply {
                init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
            }.generateKey()
        }
        private fun prefs(ctx: Context) = ctx.getSharedPreferences("phone_activity",Context.MODE_PRIVATE)
        private fun read(ctx: Context, owner: String) = runCatching {
            val b = Base64.decode(requireNotNull(prefs(ctx).getString("counts",null)), Base64.NO_WRAP)
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(Cipher.DECRYPT_MODE,key(),GCMParameterSpec(128,b,0,12))
            c.updateAAD(owner.toByteArray())
            JSONObject(String(c.doFinal(b,12,b.size-12)))
        }.getOrElse { JSONObject() }
        fun permitted(ctx: Context) = ctx.checkSelfPermission(Manifest.permission.ACTIVITY_RECOGNITION) == PackageManager.PERMISSION_GRANTED
        fun available(ctx: Context) = ctx.getSystemService(SensorManager::class.java).getDefaultSensor(Sensor.TYPE_STEP_COUNTER) != null
        fun disable(ctx: Context) {
            runCatching { DailySummary.stopSteps(ctx) }
            prefs(ctx).edit().clear().apply()
            ctx.stopService(Intent(ctx,StepCounterService::class.java))
        }
        fun enable(ctx: Context, owner: String) {
            require(owner.matches(Regex("[a-f0-9]{64}")) && available(ctx) && permitted(ctx))
            if (prefs(ctx).getString("owner","") != owner) prefs(ctx).edit().clear().putString("owner",owner).apply()
            ctx.startForegroundService(Intent(ctx,StepCounterService::class.java))
        }
        fun today(ctx: Context, owner: String, day: LocalDate): Long? {
            if (!permitted(ctx) || prefs(ctx).getString("owner","") != owner || day != LocalDate.now()) return null
            val totals = read(ctx,owner)
            return if (totals.has(day.toString())) totals.getLong(day.toString()) else null
        }
        fun report(ctx: Context, owner: String): Map<String,Any> {
            if (!available(ctx)) return mapOf("state" to "unsupported")
            if (!permitted(ctx)) return mapOf("state" to "denied")
            if (prefs(ctx).getString("owner","") != owner || owner.isEmpty()) return mapOf("state" to "off")
            val totals = read(ctx,owner)
            val zone = ZoneId.systemDefault()
            val days = (0L..6L).mapNotNull { daysAgo ->
                val d = LocalDate.now(zone).minusDays(daysAgo)
                if (!totals.has(d.toString())) null else mapOf(
                    "steps" to totals.getLong(d.toString()), "zone" to zone.id,
                    "at" to d.atStartOfDay(zone).toInstant().toString(),
                    "end" to d.plusDays(1).atStartOfDay(zone).toInstant().toString(),
                    "external" to "steps/$d/" + zone.id)
            }
            return mapOf("state" to "granted", "days" to days)
        }
    }
}
