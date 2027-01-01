package co.gabber.expenseledger

import android.content.ContentProvider
import android.content.ContentValues
import android.content.res.AssetFileDescriptor
import android.content.Context
import android.database.Cursor
import android.net.Uri
import android.os.Handler
import android.os.HandlerThread
import android.os.ParcelFileDescriptor
import android.os.ProxyFileDescriptorCallback
import android.os.SystemClock
import android.os.storage.StorageManager
import android.system.ErrnoException
import android.system.OsConstants
import android.util.Base64
import io.flutter.plugin.common.MethodCall
import java.io.File
import java.io.FileNotFoundException
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

// A read-only, non-exported, seekable descriptor. The decoder never gets a
// plaintext file, and even previously opened descriptors recheck their lease.
class CinemaProvider : ContentProvider() {
    private val thread by lazy { HandlerThread("Playback").apply { start() } }
    private data class Window(val expires: Long, val deadline: Long)
    private class Lease(
        val path: File,
        val bytes: Long,
        val mime: String,
        val key: ByteArray,
        @Volatile var window: Window
    ) {
        fun active(): Boolean {
            val at = window
            return at.expires > System.currentTimeMillis() && at.deadline > SystemClock.elapsedRealtime()
        }
    }
    companion object {
        private val grants = ConcurrentHashMap<String, Lease>()
        private const val part = 1048576
        @Synchronized
        fun lock(app: String) {
            revoke { it.path.parentFile?.name == app }
        }

        private fun revoke(match: (Lease) -> Boolean) {
            for ((token, lease) in grants.entries) {
                if (match(lease) && grants.remove(token, lease)) lease.key.fill(0)
            }
        }

        private fun erase(directory: File) {
            directory.listFiles()?.forEach {
                require(it.isFile && (it.name.matches(Regex("[0-9]+")) || it.name == "ready" || it.name.matches(Regex("sub-[a-f0-9]{64}([.](new|bak))?"))))
                require(it.delete())
            }
            if (directory.exists()) require(directory.delete())
        }

        @Synchronized
        internal fun clearCourseFiles(context: Context) {
            lock("learning")
            File(context.cacheDir, "learning").listFiles()?.forEach {
                if (it.isDirectory && it.name.matches(Regex("[a-f0-9]{64}"))) runCatching { erase(it) }
            }
        }

        // Only examine device IDs supplied by the selected unlocked library.
        // A partial block from a killed process is never a resume point.
        private fun downloads(context: Context, call: MethodCall, app: String): Map<String, Long> {
            val items = requireNotNull(call.argument<Map<String, Number>>(if (app == "music") "tracks" else "videos"))
            require(items.size <= 128)
            val root = File(context.noBackupFilesDir, app)
            val result = mutableMapOf<String, Long>()
            val validID = Regex("[a-f0-9]{64}")
            for ((id, value) in items) {
                val size = value.toLong()
                require(validID.matches(id) && size > 0)
                val dir = File(root, id)
                if (!dir.isDirectory) continue
                val ready = File(dir, "ready")
                if (ready.isFile && ready.length() <= 24L && ready.readText() == size.toString()) {
                    result[id] = size
                    continue
                }
                var bytes = 0L
                // Android's AES-GCM block has a 12-byte IV and a 16-byte tag.
                // Without a ready marker always rewrite the final block.
                while (bytes + part < size) {
                    val file = File(dir, (bytes / part).toString())
                    if (!file.isFile || file.length() != part + 28L) break
                    bytes += part
                }
                result[id] = bytes
            }
            return result
        }

        @Synchronized
        internal fun offline(context: Context, call: MethodCall): Any? {
            if (call.method == "retainScans") {
                val keep = requireNotNull(call.argument<List<String>>("ids")).toSet()
                File(context.noBackupFilesDir, "receipts").listFiles()?.forEach {
                    if (it.name.matches(Regex("[a-f0-9]{64}")) && it.name !in keep) erase(it)
                }
                return true
            }
            if (call.method == "cinemaDownloads") return downloads(context, call, "cinema")
            if (call.method == "musicDownloads") return downloads(context, call, "music")
            val id = requireNotNull(call.argument<String>("id"))
            require(id.matches(Regex("[a-f0-9]{64}")))
            val app = when (call.argument<String>("app")) {
                "music" -> "music"
                "learning" -> "learning"
                "receipts" -> {
                    // Receipt bytes can only return to the unlocked Finance editor.
                    require(call.method in setOf("prepare", "store", "bookBlock", "delete"))
                    "receipts"
                }
                else -> "cinema"
            }
            val base = if (app == "learning") context.cacheDir else context.noBackupFilesDir
            val dir = File(File(base, app), id)
            val ready = File(dir, "ready")
            when (call.method) {
                "exists" -> return ready.isFile
                "resume" -> {
                    var offset = 0
                    while (File(dir, offset.toString()).isFile) offset++
                    return offset
                }
                "delete", "prepare" -> {
                    if (call.method == "prepare") {
                        val requested = requireNotNull(call.argument<Number>("size")).toLong()
                        require(requested in 1..(context.noBackupFilesDir.usableSpace - 134217728L))
                    }
                    revoke { it.path == dir }
                    erase(dir)
                    if (call.method == "prepare") {
                        require(dir.mkdirs())
                    }
                    return true
                }
            }
            val key = Base64.decode(requireNotNull(call.argument<String>("key")), Base64.DEFAULT)
            val size = requireNotNull(call.argument<Number>("size")).toLong()
            val until = requireNotNull(call.argument<Number>("until")).toLong()
            val remaining = until - System.currentTimeMillis()
            val maxLease = when {
            app=="cinema" && call.method in setOf("open","renewCinema","readCaption","storeCaption") -> 21605000L
            app=="cinema" || app=="receipts" -> 905000L
            else -> 1805000L
        }
            require(remaining in 1L..maxLease && size > 0 && key.size == 32)
            // Only a fresh grant for the same session-bound download may
            // update the live descriptor. Never reopen a locked or expired URI.
            if (call.method == "renewMusic" || call.method=="renewCinema") {
                try {
                    require(app == if(call.method=="renewMusic") "music" else "cinema")
                    val uri = Uri.parse(requireNotNull(call.argument<String>("uri")))
                    val token = uri.lastPathSegment ?: return false
                    if (uri.toString() != "content://" + context.packageName + ".cinema/" + token) return false
                    val lease = grants[token] ?: return false
                    if (lease.path != dir || lease.bytes != size || lease.mime != call.argument<String>("mime") ||
                        !MessageDigest.isEqual(lease.key, key) || ready.readText() != size.toString()) return false
                    val deadline = SystemClock.elapsedRealtime() + remaining
                    if (!lease.active() || until <= lease.window.expires || deadline <= lease.window.deadline) return false
                    lease.window = Window(until, deadline)
                    return true
                } finally {
                    key.fill(0)
                }
            }
            if (call.method=="storeCaption"||call.method=="readCaption") {
            try {
                require(app=="cinema" && ready.readText()==size.toString())
                val track=requireNotNull(call.argument<String>("track"))
                require(track.matches(Regex("[a-f0-9]{64}")))
                val file=android.util.AtomicFile(File(dir,"sub-"+track))
                val cipher=Cipher.getInstance("AES/GCM/NoPadding")
                val aad=(id+"/sub/"+track).toByteArray()
                if(call.method=="storeCaption"){
                    val bytes=requireNotNull(call.argument<ByteArray>("bytes"))
                    require(bytes.size in 1..2097152)
                    cipher.init(Cipher.ENCRYPT_MODE,SecretKeySpec(key,"AES"))
                    cipher.updateAAD(aad)
                    val encoded=cipher.iv+cipher.doFinal(bytes)
                    val out=file.startWrite()
                    try {out.write(encoded);file.finishWrite(out)}
                    catch(e:Exception){file.failWrite(out);throw e}
                    return true
                }
                if(!file.baseFile.isFile || file.baseFile.length() !in 29L..2097180L)return null
                val bytes=file.readFully()
                cipher.init(Cipher.DECRYPT_MODE,SecretKeySpec(key,"AES"),GCMParameterSpec(128,bytes,0,12))
                cipher.updateAAD(aad)
                return try{cipher.doFinal(bytes,12,bytes.size-12)}catch(_:javax.crypto.AEADBadTagException){null}
            } finally {key.fill(0)}
        }
        if (call.method == "store") {
                val index = requireNotNull(call.argument<Int>("part"))
                val data = requireNotNull(call.argument<ByteArray>("bytes"))
                require(index >= 0 && data.size.toLong() == minOf(part.toLong(), size - index.toLong() * part))
                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"))
                cipher.updateAAD((id + "/" + index).toByteArray())
                fun commit(path: File, data: ByteArray) {
                    val file = android.util.AtomicFile(path)
                    val output = file.startWrite()
                    try {
                        output.write(data)
                        file.finishWrite(output)
                    } catch (e: Exception) {
                        file.failWrite(output)
                        throw e
                    }
                }
                try { commit(File(dir, index.toString()), cipher.iv + cipher.doFinal(data)) }
                finally { key.fill(0) }
                if ((index + 1L) * part >= size) {
                    require((0..index).all { File(dir, it.toString()).isFile })
                    commit(ready, size.toString().toByteArray())
                }
                return true
            }
            if (((app == "learning" || app == "receipts") && call.method == "bookBlock") ||
                ((app == "cinema" || app == "music") && call.method == "mediaBlock")) {
                if (call.method == "bookBlock") require(ready.readText() == size.toString())
                val index = requireNotNull(call.argument<Int>("part"))
                require(index >= 0 && index.toLong() * part < size)
                try {
                    val data = File(dir, index.toString()).readBytes()
                    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                    cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, data, 0, 12))
                    cipher.updateAAD((id + "/" + index).toByteArray())
                    return cipher.doFinal(data, 12, data.size - 12)
                } finally { key.fill(0) }
            }
            require(call.method == "open" && ready.readText() == size.toString())
            val token = UUID.randomUUID().toString()
            val mime = requireNotNull(call.argument<String>("mime"))
            revoke { !it.active() || it.path == dir }
            grants[token] = Lease(dir, size, mime, key, Window(until, SystemClock.elapsedRealtime() + remaining))
            return "content://" + context.packageName + ".cinema/" + token
        }
    }

    override fun onCreate() = true
    override fun getType(uri: Uri): String? = grants[uri.lastPathSegment ?: ""]?.takeIf { it.active() }?.mime
    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, args: Array<out String>?, order: String?): Cursor? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, args: Array<out String>?) = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<out String>?) = 0
    override fun openAssetFile(uri: Uri, mode: String): AssetFileDescriptor {
        val lease = grants[uri.lastPathSegment ?: ""] ?: throw FileNotFoundException()
        return AssetFileDescriptor(openFile(uri, mode), 0, lease.bytes)
    }

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        val token = uri.lastPathSegment ?: throw FileNotFoundException()
        val lease = grants[token]?.takeIf { mode == "r" && it.active() } ?: throw FileNotFoundException()
        val service = requireNotNull(context?.getSystemService(StorageManager::class.java))
        return service.openProxyFileDescriptor(ParcelFileDescriptor.MODE_READ_ONLY, object : ProxyFileDescriptorCallback() {
            private val reader = OfflineMediaReader(lease.path, lease.bytes, part, lease.key)
            override fun onGetSize() = lease.bytes
            override fun onRead(offset: Long, size: Int, data: ByteArray): Int {
                fun checkAccess() {
                    if (grants[token] !== lease || !lease.active()) {
                        reader.close()
                        data.fill(0)
                        throw ErrnoException("read", OsConstants.EACCES)
                    }
                }
                checkAccess()
                val count = try {
                    reader.read(offset, size, data)
                } catch (_: Exception) {
                    reader.close()
                    data.fill(0)
                    throw ErrnoException("read", OsConstants.EIO)
                }
                checkAccess()
                return count
            }
            override fun onRelease() = reader.close()
        }, Handler(thread.looper))
    }
}
