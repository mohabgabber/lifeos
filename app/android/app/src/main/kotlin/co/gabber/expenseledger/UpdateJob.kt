package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.Manifest
import android.app.*
import android.app.job.*
import android.content.*
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.widget.Toast
import androidx.core.content.FileProvider
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.net.URL
import java.security.MessageDigest
import java.util.concurrent.Executors
import java.util.concurrent.Future
import javax.net.ssl.HttpsURLConnection

// Jobs use the public release endpoints. No account or session token is retained.
internal object Updates {
    private const val WATCH = 12841
    private const val FETCH = 12842
    private const val NOTICE = 12843
    private const val CHANNEL = "signed_updates"
    private const val LIMIT = 200L * 1024 * 1024
    val io = Executors.newSingleThreadExecutor()
    private fun prefs(c: Context) = c.getSharedPreferences("app-releases",Context.MODE_PRIVATE)
    private fun dir(c: Context) = File(c.cacheDir,"outgoing/releases").apply { mkdirs() }
    private fun installed(c: Context) = c.packageManager.getPackageInfo(c.packageName,0).longVersionCode
    private fun apk(c: Context, code: Long) = File(dir(c),"release-$code.apk")
    private fun notificationManager(c: Context) = c.getSystemService(NotificationManager::class.java)
    private fun origin(c: Context) = prefs(c).getString("origin","").orEmpty()

    private fun wifiOnly(c: Context) = prefs(c).getBoolean("wifiOnly",false)

    private fun wifiAvailable(c: Context): Boolean {
        val cm = c.getSystemService(ConnectivityManager::class.java)
        val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) &&
            !caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)
    }

    private fun schedule(c: Context, periodic: Boolean) {
        val jobs = c.getSystemService(JobScheduler::class.java)
        val id = if(periodic) WATCH else FETCH
        if(jobs.getPendingJob(id)!=null) return
        val info = JobInfo.Builder(id, ComponentName(c, UpdateJob::class.java))
            .setPersisted(true).setRequiresStorageNotLow(true)
        if (wifiOnly(c)) {
            info.setRequiredNetwork(NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
                .build())
        } else info.setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
        if(periodic) info.setPeriodic(60*60_000L,15*60_000L)
        else info.setBackoffCriteria(3*60_000L,JobInfo.BACKOFF_POLICY_EXPONENTIAL)
        check(jobs.schedule(info.build())==JobScheduler.RESULT_SUCCESS)
    }

    fun progress(c: Context, code: Long): Map<String, Any> {
        val store = prefs(c)
        val ready = store.getLong("code",0) == code && apk(c,code).isFile
        val known = store.getLong("transferCode",0) == code
        val delta = known && store.getBoolean("delta",false)
        val total = if (known) store.getLong("transferSize",0) else apk(c,code).length()
        val received = if (ready) total else dir(c).listFiles()?.firstOrNull {
            it.name.startsWith("pending-$code-") && it.extension == (if (delta) "delta" else "apk")
        }?.length() ?: 0L
        val message = when {
            ready -> ""
            checking && received == 0L -> "Preparing download"
            checking && received >= total && total > 0L -> "Verifying update"
            else -> store.getString("problem", "").orEmpty()
        }
        return mapOf("message" to message, "received" to received, "ready" to ready, "total" to total,
            "delta" to delta, "waitingWifi" to (!ready && wifiOnly(c) && !wifiAvailable(c)))
    }

    @Volatile private var checking = false

    fun runScheduled(c: Context): Boolean {
        val store = prefs(c)
        checking = true
        store.edit().remove("problem").apply()
        try {
            download(c)
            return false
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            return true
        } catch (_: IOException) {
            store.edit().putString("problem", "Download interrupted · Retrying automatically").apply()
            return true
        } catch (_: IllegalArgumentException) {
            store.edit().putString("problem", "Incompatible update · Check for updates in Settings").apply()
            return false
        } catch (_: Exception) {
            store.edit().putString("problem", "Could not prepare update · Retry in Settings").apply()
            return false
        } finally {
            checking = false
        }
    }

    private fun track(c: Context, code: Long, size: Long, delta: Boolean) {
        prefs(c).edit().putLong("transferCode",code).putLong("transferSize",size)
            .putBoolean("delta",delta).apply()
    }

    private fun channel(c: Context) = prefs(c).getString("channel","stable") ?: "stable"

    fun configure(c: Context, base: String, available: Long, wifiOnly: Boolean?, selected: String = "stable") {
        require(selected=="stable" || selected=="beta")
        val uri=Uri.parse(base)
        require(uri.scheme=="https" && !uri.host.isNullOrBlank() && uri.userInfo==null &&
                uri.path.isNullOrEmpty() && uri.query==null && uri.fragment==null)
        val store=prefs(c)
        val previousWifi = Updates.wifiOnly(c)
        if(origin(c)!=base || channel(c)!=selected){
            store.edit().clear().putString("origin",base).putString("channel",selected).apply()
            notificationManager(c).cancel(NOTICE)
            c.getSystemService(JobScheduler::class.java).cancel(FETCH)
        }
        val nextWifi = wifiOnly ?: previousWifi
        store.edit().putBoolean("wifiOnly",nextWifi).apply()
        if (previousWifi != nextWifi) {
            val jobs = c.getSystemService(JobScheduler::class.java)
            jobs.cancel(WATCH)
            jobs.cancel(FETCH)
        }
        schedule(c,true)
        val live=installed(c)
        if(store.getLong("code",0) in 1..live) clean(c)
        if(available>live){
            if (store.getLong("requested", 0) != available) {
                store.edit().putLong("requested", available).remove("problem").apply()
            }
            if(store.getLong("code",0)==available && apk(c,available).exists()){
                notifyReady(c,available)
            } else schedule(c,false)
        }
    }
    fun clean(c: Context){
        val live=installed(c)
        if(prefs(c).getLong("code",0)<=live){
            prefs(c).edit().remove("code").remove("notified").remove("sha").remove("name").apply()
            notificationManager(c).cancel(NOTICE)
        }
        dir(c).listFiles()?.filter { it.name.startsWith("release-") && it.name.endsWith(".apk") &&
            (it.nameWithoutExtension.substringAfter('-').toLongOrNull() ?: Long.MAX_VALUE)<=live
        }?.forEach { it.delete() }
    }

    private fun connect(c: Context, url: String): HttpsURLConnection {
        // Never route around the active VPN or silently fall back to mobile data.
        val cm = c.getSystemService(ConnectivityManager::class.java)
        val network = cm.activeNetwork ?: throw IOException("Waiting for a connection")
        if (wifiOnly(c) && (!wifiAvailable(c) || cm.activeNetwork != network)) throw IOException("Waiting for Wi-Fi")
        return (network.openConnection(URL(url)) as HttpsURLConnection).apply {
            instanceFollowRedirects = false
            useCaches = false
            connectTimeout = 15_000
            readTimeout = 40_000
            setRequestProperty("Accept-Encoding","identity")
        }
    }

    private fun read(c: Context, url:String, consume:(HttpsURLConnection)->Unit){
        val connection=connect(c,url)
        try{
            if(connection.responseCode!=200)throw IOException("Release unavailable")
            consume(connection)
        }finally{connection.disconnect()}
    }

    fun download(c: Context){
        val base=origin(c)
        if(base.isEmpty())return
        var meta=JSONObject()
        val selected = channel(c)
        val query = if(selected=="beta") "?channel=beta" else ""
        read(c,"$base/api/release$query"){response->
            require(response.contentLengthLong<=65536)
            val text=response.inputStream.bufferedReader(Charsets.UTF_8).use { reader->
                val buffer=CharArray(65537)
                var at=0
                while(at<buffer.size){
                    val count=reader.read(buffer,at,buffer.size-at)
                    if(count<0)break
                    at+=count
                }
                require(at<buffer.size)
                String(buffer,0,at)
            }
            meta=JSONObject(text)
        }
        if (origin(c)!=base || channel(c)!=selected) return
        require(meta.optString("channel","stable")==selected)
        val code=meta.getLong("versionCode")
        if(code<=installed(c)) {clean(c);return}
        // The APK signature authenticates the version code. A custom origin
        // cannot relabel a public Beta package as a Stable update.
        if (code >= 10_000_000L) {
            val slot = code % 1000L
            require(slot != 0L && (selected == "stable") == (slot == 999L))
        }
        val hash=meta.getString("sha256").lowercase()
        val name=meta.getString("versionName")
        val size=meta.getLong("sizeBytes")
        val path=meta.getString("url")
        require(path=="/api/app.apk"||path=="$base/api/app.apk")
        require(code<=Int.MAX_VALUE && hash.matches(Regex("[0-9a-f]{64}")) && size in 1..LIMIT &&
            name.length in 1..64 && name.none { it.isISOControl() } && meta.optInt("minSdk",30)<=Build.VERSION.SDK_INT)
        val file=apk(c,code)
        if(file.length()!=size || prefs(c).getString("sha","")!=hash || prefs(c).getLong("code",0)!=code){
            val temp=File(dir(c),"pending-$code-$hash.apk")
            val prefix = "pending-$code-$hash"
            dir(c).listFiles()?.filter { it.name.startsWith("pending-") && !it.name.startsWith(prefix) }
                ?.forEach { it.delete() }
            val current = { !Thread.currentThread().isInterrupted && origin(c) == base && channel(c) == selected }
            // Continue a full download if one is already in flight. Otherwise try
            // the smaller transfer first, even when several versions were skipped.
            val patched = !temp.exists() && tryDelta(c,base,code,hash,size,prefix,file,current,selected)
            if (!patched) {
                if (!current() || installed(c) >= code) return
                track(c,code,size,false)
                ReleaseTransfer.fetch(temp, size, { connect(c,"$base/api/app.apk$query") }, current)
                if (!current() || installed(c) >= code) return
                if (!verified(c,code,hash,temp)) {
                    temp.delete()
                    throw IOException("Release verification failed")
                }
                if (!temp.renameTo(file)) throw IOException("Could not stage verified update")
            }
            dir(c).listFiles()?.filter { it.name.startsWith(prefix) }?.forEach { it.delete() }
        }
        if(origin(c)!=base || channel(c)!=selected || installed(c)>=code)return
        check(prefs(c).edit().putLong("code",code).putString("sha",hash).putString("name",name).commit())
        dir(c).listFiles()?.filter { it!=file && it.name.matches(Regex("release-[0-9]+[.]apk")) }?.forEach {it.delete()}
        notifyReady(c,code)
    }
    private fun tryDelta(
        c: Context, base: String, code: Long, hash: String, size: Long,
        prefix: String, target: File, current: () -> Boolean, selected: String
    ): Boolean {
        val url = "$base/api/app.apk?blocks=$hash" + (if(selected=="beta") "&channel=beta" else "")
        val candidate = File(dir(c),"$prefix.assembling")
        val plan = try {
            val response = connect(c,url)
            try {
                // Older servers ignore the query and start sending the whole APK.
                if (response.responseCode != 200 || response.contentLengthLong !in 44..500000L ||
                    response.contentType?.substringBefore(';') != "application/octet-stream") return false
                response.inputStream.use {
                    ApkBlocks.plan(File(c.applicationInfo.sourceDir),it,hash,size)
                } ?: return false
            } finally { response.disconnect() }
        } catch (e: InterruptedException) { throw e }
          catch (_: Exception) { return false }
        if (!current()) throw InterruptedException()
        val patch = File(dir(c),"$prefix-${plan.key}.delta")
        if (dir(c).usableSpace < size + plan.missing - patch.length() + 8L * 1024 * 1024) return false
        track(c,code,plan.missing,true)
        if (plan.missing == 0L) patch.createNewFile()
        else {
            try {
                ReleaseTransfer.fetch(patch,plan.missing,{ connect(c,"$url&need=${plan.bitmap}") },current)
            } catch (_: ReleaseTransfer.Unavailable) {
                patch.delete()
                return false
            }
            // Interrupted requests retain their verified-plan-specific partial
            // file. JobScheduler can resume them on the next available network.
        }
        try {
            plan.assemble(patch,candidate)
            if (!current()) throw InterruptedException()
            if (!verified(c,code,hash,candidate)) return false
            return candidate.renameTo(target)
        } catch (e: InterruptedException) { throw e }
          catch (_: Exception) { return false }
        finally {
            candidate.delete()
            patch.delete()
        }
    }

    private fun verified(c:Context, code:Long, hash:String, file:File):Boolean {
        if(!file.isFile||file.length() !in 1..LIMIT)return false
        val digest=MessageDigest.getInstance("SHA-256")
        file.inputStream().use {input->
            val buf=ByteArray(65536)
            while(true){
                val n=input.read(buf)
                if(n<0)break
                digest.update(buf,0,n)
            }
        }
        if(hash!=digest.digest().joinToString(""){"%02x".format(it)})return false
        val pm=c.packageManager
        val flags=PackageManager.GET_SIGNING_CERTIFICATES
        val current=pm.getPackageInfo(c.packageName,flags)
        val candidate=pm.getPackageArchiveInfo(file.path,flags)?:return false
        val signers=current.signingInfo?.apkContentsSigners ?:return false
        return candidate.packageName==c.packageName && candidate.longVersionCode==code &&
            code>current.longVersionCode && signers.isNotEmpty() &&
            signers.contentEquals(candidate.signingInfo?.apkContentsSigners)
    }
    private fun intent(c:Context,code:Long)=Intent(c,InstallUpdate::class.java).putExtra("build",code)
    fun open(c: Activity,code:Long):Boolean{
        if(code!=prefs(c).getLong("code",0)||!apk(c,code).exists()){
            if(origin(c).isNotEmpty())schedule(c,false)
            return false
        }
        c.startActivity(intent(c,code))
        return true
    }
    fun ready(c:Context,code:Long):Uri?{
        val store=prefs(c)
        if(store.getLong("code",0)!=code || code<=installed(c))return null
        val file=apk(c,code)
        if(!verified(c,code,store.getString("sha","").orEmpty(),file)){
            file.delete()
            store.edit().remove("notified").remove("code").apply()
            notificationManager(c).cancel(NOTICE)
            schedule(c,false)
            return null
        }
        return FileProvider.getUriForFile(c,c.packageName+".files",file)
    }
    private fun notifyReady(c:Context,code:Long){
        val store=prefs(c)
        if(store.getLong("notified",0)==code || store.getLong("code",0)!=code || code<=installed(c))return
        val manager=notificationManager(c)
        if(!manager.areNotificationsEnabled() || (Build.VERSION.SDK_INT>=33 &&
             c.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED))return
        manager.createNotificationChannel(NotificationChannel(CHANNEL,"App updates",NotificationManager.IMPORTANCE_HIGH))
        if(manager.getNotificationChannel(CHANNEL)?.importance==NotificationManager.IMPORTANCE_NONE)return
        val tap=PendingIntent.getActivity(c,NOTICE,intent(c,code),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val arabic=c.resources.configuration.locales[0].language=="ar"
        val title=if(arabic)"إصدار جديد متاح" else "New version available"
        val detail=if(arabic)"اضغط للتثبيت" else "Tap to install"
        val message=Notification.Builder(c,CHANNEL).setSmallIcon(R.drawable.lifeos_monochrome)
            .setContentTitle(title).setContentText(store.getString("name","")+" · "+detail)
            .setContentIntent(tap).setOnlyAlertOnce(true).setAutoCancel(true).build()
        manager.notify(NOTICE,message)
        store.edit().putLong("notified",code).apply()
    }
}

class UpdateJob: JobService(){
    private val running=mutableMapOf<Int,Future<*>>()
    override fun onStartJob(params:JobParameters):Boolean{
        lateinit var task: Future<*>
        task=Updates.io.submit{
            val retry=Updates.runScheduled(applicationContext)
            Handler(Looper.getMainLooper()).post{
                if(running.remove(params.jobId,task))jobFinished(params,retry)
            }
        }
        running[params.jobId]=task
        return true
    }
    override fun onStopJob(params:JobParameters):Boolean{
        running.remove(params.jobId)?.cancel(true)
        return true
    }
}

class ReleaseInstalled:BroadcastReceiver(){
    override fun onReceive(context:Context,intent:Intent){
        if(intent.action==Intent.ACTION_MY_PACKAGE_REPLACED)Updates.clean(context)
    }
}

// A notification opens this unexported activity directly. A foreground tap
// is the only path to Android's package installer.
class InstallUpdate:Activity(){
    private var awaitingSettings=false
    override fun onCreate(state:Bundle?){
        super.onCreate(state)
        awaitingSettings=state?.getBoolean("awaiting")==true
        if(!awaitingSettings)begin(true)
    }
    override fun onSaveInstanceState(outState:Bundle){
        outState.putBoolean("awaiting",awaitingSettings)
        super.onSaveInstanceState(outState)
    }
    private fun begin(ask:Boolean){
        val code=intent.getLongExtra("build",0)
        Updates.io.execute {
            val uri=runCatching{Updates.ready(applicationContext,code)}.getOrNull()
            runOnUiThread {
                if(isFinishing||isDestroyed)return@runOnUiThread
                try{
                    if(uri==null){
                        Toast.makeText(this,"Update unavailable. Check again in Settings.",Toast.LENGTH_LONG).show()
                    }else if(packageManager.canRequestPackageInstalls()){
                        startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri,"application/vnd.android.package-archive")
                            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
                    }else if(ask){
                        awaitingSettings=true
                        startActivityForResult(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:$packageName")),7)
                        return@runOnUiThread
                    }
                }catch(_:Exception){Toast.makeText(this,"Android could not open the installer.",Toast.LENGTH_LONG).show()}
                finish()
            }
        }
    }
    @Deprecated("Android install source permission")
    override fun onActivityResult(requestCode:Int,resultCode:Int,data:Intent?){
        super.onActivityResult(requestCode,resultCode,data)
        if(requestCode==7){awaitingSettings=false;begin(false)}
    }
}
