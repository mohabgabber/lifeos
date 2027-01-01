package co.gabber.expenseledger

import android.app.job.*
import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import io.flutter.plugin.common.MethodCall
import kotlinx.coroutines.*
import org.json.JSONObject
import java.net.URI
import java.security.KeyStore
import java.time.LocalDate
import java.time.ZoneId
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.net.ssl.HttpsURLConnection

// No account bearer token or readings on disk. The widget ticket only
// authorizes today's selected aggregate figures for this sign-in.
internal object DailyWidgetSync {
    private const val KEY = "lifeos.daily.widget.v1"
    private const val JOB = 91638
    private val hex = Regex("[a-f0-9]{64}")
    private fun prefs(c: Context) = c.getSharedPreferences(KEY, Context.MODE_PRIVATE)
    private fun scheduler(c: Context) = c.getSystemService(JobScheduler::class.java)
    private fun placed(c: Context) = AppWidgetManager.getInstance(c)
        .getAppWidgetIds(ComponentName(c, DailySummary::class.java)).isNotEmpty()

    // Changed only on the main dispatcher. A foreground edit, a lock or a
    // different sign-in takes precedence over any in-flight response.
    private var expected: String? = null
    private var revision = 0L
    fun invalidate() { revision++ }
    fun forget(c: Context) {
        invalidate()
        expected = null
        prefs(c).edit().clear().apply()
        scheduler(c).cancel(JOB)
    }
    fun schedule(c: Context) {
        val jobs = scheduler(c)
        if (!placed(c) || !prefs(c).contains("payload")) {
            jobs.cancel(JOB)
            return
        }
        if (jobs.getPendingJob(JOB) == null) {
            val job = JobInfo.Builder(JOB, ComponentName(c, DailyWidgetJob::class.java))
                .setPersisted(true)
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setRequiresBatteryNotLow(true)
                .setPeriodic(20 * 60000L, 5 * 60000L)
                .build()
            check(jobs.schedule(job) == JobScheduler.RESULT_SUCCESS)
        }
    }
    fun reconcile(c: Context, binding: String?): Boolean {
        invalidate()
        if (binding == null || !hex.matches(binding)) {
            if (expected != null || prefs(c).contains("payload")) forget(c)
            return false
        }
        if (prefs(c).getString("binding", null) != binding) {
            forget(c)
            expected = binding
            return false
        }
        expected = binding
        schedule(c)
        return true
    }
    private fun key(): SecretKey {
        val keys = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (keys.getKey(KEY, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance("AES", "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(KEY, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }
    private fun endpoint(origin: String): URI {
        val uri = URI(origin)
        require(uri.scheme == "https" && !uri.host.isNullOrEmpty() && uri.userInfo == null &&
            uri.path.isNullOrEmpty() && uri.query == null && uri.fragment == null)
        return uri.resolve("/api/v1/daily/widget-refresh")
    }
    suspend fun enable(c: Context, call: MethodCall) {
        val binding = requireNotNull(call.argument<String>("binding"))
        require(binding == expected)
        val stamp = revision
        val payload = withContext(Dispatchers.IO) {
            val data = JSONObject()
            for (k in listOf("ticket","origin","zone","left","right","ownerKey")) {
                data.put(k, call.argument<String>(k).orEmpty())
            }
            data.put("arabic", call.argument<Boolean>("arabic") == true)
            val cards = requireNotNull(call.argument<List<String>>("cards"))
            require(cards.size in 1..3 && cards.all { it in DailyReading.keys })
            data.put("cards", org.json.JSONArray(cards))
            require(data.getString("ticket").matches(Regex("[A-Za-z0-9_-]{43}")))
            endpoint(data.getString("origin"))
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.ENCRYPT_MODE, key())
            cipher.updateAAD(binding.toByteArray())
            Base64.encodeToString(cipher.iv + cipher.doFinal(data.toString().toByteArray()), Base64.NO_WRAP)
        }
        if (binding != expected || stamp != revision) return
        prefs(c).edit().putString("binding",binding).putString("payload",payload).apply()
        schedule(c)
    }

    private fun read(binding: String, payload: String): JSONObject {
        val bytes = Base64.decode(payload, Base64.NO_WRAP)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE,key(),GCMParameterSpec(128,bytes,0,12))
        cipher.updateAAD(binding.toByteArray())
        return JSONObject(String(cipher.doFinal(bytes,12,bytes.size-12), Charsets.UTF_8))
    }

    private fun request(data: JSONObject): JSONObject? {
        val conn = endpoint(data.getString("origin")).toURL().openConnection() as HttpsURLConnection
        try {
            conn.requestMethod = "POST"
            conn.instanceFollowRedirects = false
            conn.useCaches = false
            conn.connectTimeout = 10000
            conn.readTimeout = 12000
            conn.setRequestProperty("X-Ledger","1")
            conn.setRequestProperty("X-Client","android")
            conn.setRequestProperty("Authorization","Widget " + data.getString("ticket"))
            conn.setRequestProperty("Content-Type","application/json")
            conn.doOutput = true
            conn.setFixedLengthStreamingMode(2)
            conn.outputStream.use { it.write("{}".toByteArray()) }
            return when (conn.responseCode) {
                200 -> {
                    val body = ByteArray(8193)
                    var n = 0
                    conn.inputStream.use { input ->
                        while (n < body.size) {
                            val read = input.read(body,n,body.size-n)
                            if (read < 0) break
                            n += read
                        }
                    }
                    require(n < body.size)
                    JSONObject(String(body,0,n,Charsets.UTF_8))
                }
                401, 403, 423 -> null
                else -> throw java.io.IOException("Refresh deferred")
            }
        } finally { conn.disconnect() }
    }

    suspend fun run(c: Context) {
        val stamp = revision
        val config = prefs(c)
        val binding = config.getString("binding",null) ?: return
        val payload = config.getString("payload",null) ?: return
        if (!placed(c)) return
        val result = withContext(Dispatchers.IO) {
            val data = read(binding,payload)
            val zone = ZoneId.systemDefault()
            if (data.getString("zone") != zone.id) return@withContext null
            val reply = request(data) ?: return@withContext null
            val day = LocalDate.now(zone)
            val now = System.currentTimeMillis()
            val sample = reply.getLong("sample")
            val expiry = reply.getLong("until")
            if (reply.getString("day") != day.toString() || zone != ZoneId.systemDefault() ||
                !DailyReading.live(sample,expiry,now)) return@withContext null
            val requested = data.getJSONArray("cards")
            val keys = (0 until requested.length()).map { requested.getString(it) }
            val ar = data.optBoolean("arabic")
            val args = mutableMapOf<String,Any>(
                "arabic" to ar, "left" to data.getString("left"), "right" to data.getString("right"),
                "until" to minOf(expiry, day.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli())
            )
            val incoming = reply.getJSONArray("cards")
            require(incoming.length() <= keys.size)
            var index = -1
            args["cards"] = (0 until incoming.length()).map { i ->
                val x = incoming.getJSONObject(i)
                val name = x.getString("key")
                val pos = keys.indexOf(name)
                require(pos > index)
                index = pos
                var value = (x.opt("value") as? Number)?.toDouble()
                val owner = data.optString("ownerKey")
                if (name=="Steps" && x.optBoolean("phone") && hex.matches(owner) && StepCounterService.permitted(c)) {
                    val count = runCatching { StepCounterService.today(c,owner,day) }.getOrNull()
                    val base = maxOf(value?.toLong() ?: 0,count ?: 0)
                    if (count!=null) value=base.toDouble()
                    args["counterOwner"]=owner
                    args["counterDay"]=day.toString()
                    args["counterBase"]=base
                }
                DailyReading.cell(name, value, x.optInt("total"), x.optLong("at"),
                    x.optLong("end"), x.optBoolean("paused"), now, ar, zone)
            }
            args
        }
        if (revision != stamp || !placed(c)) return
        if (result == null) {
            forget(c)
            DailySummary.clear(c)
        } else DailySummary.update(c,MethodCall("dashboard",result))
    }
}

class DailyWidgetJob : JobService() {
    private var active: Job? = null
    override fun onStartJob(params: JobParameters): Boolean {
        active = CoroutineScope(Dispatchers.Main).launch {
            // A transient failure leaves the original hard display deadline
            // intact. JobScheduler supplies the next opportunity, no busy loop.
            runCatching { DailyWidgetSync.run(this@DailyWidgetJob) }
            if (isActive) jobFinished(params,false)
        }
        return true
    }
    override fun onStopJob(params: JobParameters): Boolean {
        active?.cancel()
        return false
    }
}
