package co.gabber.expenseledger

import android.content.Context
import android.content.ContentValues
import android.content.Intent
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.net.Uri
import android.provider.OpenableColumns
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.util.concurrent.Executors

// Retain only temporary URI grants. No provider is contacted before Toolbox
// access has been granted and the user opens the staged-file review.
internal class ToolboxShare(private val context: Context) {
    private val folder get() = File(context.cacheDir, "workshop-inbox")
    private var pending: List<Uri> = emptyList()
    private var channel: MethodChannel? = null
    private val io = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var export: Uri? = null
    private var stream: java.io.OutputStream? = null
    private var written = 0L

    // Never accept a caller-supplied destination path or URI. The platform
    // reserves a new name under Downloads and hides it until readback succeeds.
    @android.annotation.TargetApi(29)
    private fun exportPart(method: String, value: Any?) {
        val resolver = context.contentResolver
        fun abort() {
            runCatching { stream?.close() }
            export?.let { runCatching { resolver.delete(it, null, null) } }
            stream = null
            export = null
            written = 0
        }
        try {
            when (method) {
                "beginCopy" -> {
                    abort()
                    val name = value as String
                    require(name.length in 1..200 && !name.startsWith(".") &&
                        name.none { it == '/' || it == '\\' || it.isISOControl() })
                    val values = ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                        put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/LifeOS")
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    }
                    val uri = checkNotNull(resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values))
                    export = uri
                    stream = checkNotNull(resolver.openOutputStream(uri, "w"))
                }
                "copyChunk" -> {
                    val bytes = value as ByteArray
                    written += bytes.size
                    require(bytes.size <= 262144 && written <= 160L.shl(20))
                    checkNotNull(stream).write(bytes)
                }
                "commitCopy" -> {
                    val uri = checkNotNull(export)
                    checkNotNull(stream).close()
                    stream = null
                    val sha = java.security.MessageDigest.getInstance("SHA-256")
                    val buf = ByteArray(65536)
                    checkNotNull(resolver.openInputStream(uri)).use { input ->
                        while (true) {
                            val n = input.read(buf)
                            if (n < 0) break
                            require(n > 0)
                            sha.update(buf, 0, n)
                        }
                    }
                    require(sha.digest().joinToString("") { "%02x".format(it) } == value)
                    val ready = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
                    require(resolver.update(uri, ready, null, null) == 1)
                    export = null
                    written = 0
                }
                "abortCopy" -> abort()
            }
        } catch (error: Exception) {
            abort()
            throw error
        }
    }

    @Suppress("DEPRECATION")
    fun receive(intent: Intent?) {
        if (intent == null || intent.action !in setOf(Intent.ACTION_SEND,Intent.ACTION_SEND_MULTIPLE)) return
        if (intent.flags and Intent.FLAG_GRANT_READ_URI_PERMISSION == 0) return
        val next = runCatching {
            val clips = intent.clipData
            val files = when {
                clips != null -> (0 until minOf(clips.itemCount,301)).mapNotNull { clips.getItemAt(it).uri }
                intent.action == Intent.ACTION_SEND_MULTIPLE -> intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()
                else -> listOfNotNull(intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM))
            }
            files.take(301).filter {
                it.scheme == "content" && !it.authority.isNullOrBlank() &&
                    it.userInfo == null && context.packageManager.resolveContentProvider(it.authority!!,0)?.packageName != context.packageName
            }.distinct()
        }.getOrDefault(emptyList())
        if (next.isNotEmpty()) {
            pending = next
            channel?.invokeMethod("incoming", null)
        }
    }

    fun attach(messenger: BinaryMessenger) {
        channel = MethodChannel(messenger, "lifeos/toolbox-share").apply {
            setMethodCallHandler { call, result ->
                when(call.method) {
                    "canCopy" -> result.success(Build.VERSION.SDK_INT >= 29)
                    "beginCopy", "copyChunk", "commitCopy", "abortCopy" -> io.execute {
                        val ok = Build.VERSION.SDK_INT >= 29 &&
                            runCatching { exportPart(call.method, call.arguments) }.isSuccess
                        main.post {
                            if (ok) result.success(null)
                            else result.error("copy_failed", "Check Downloads access and free space.", null)
                        }
                    }
                    "pending" -> result.success(pending.isNotEmpty())
                    "discard" -> { pending = emptyList(); result.success(null) }
                    "release" -> {
                        val paths = (call.arguments as? List<*>)?.filterIsInstance<String>().orEmpty()
                        io.execute { paths.map(::File).filter { it.parentFile == folder && it.name.matches(Regex("share[0-9-]+[.]tmp")) }.forEach { it.delete() } }
                        result.success(null)
                    }
                    "open" -> {
                        val files = pending
                        pending = emptyList()
                        io.execute {
                            val staged = ArrayList<Map<String,String>>()
                            var bytes = 0L
                            val ok = runCatching {
                                require(files.size in 1..300)
                                folder.mkdirs()
                                for (uri in files) {
                                    val name = context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME),null,null,null)?.use {
                                        if (it.moveToFirst()) it.getString(0) else null
                                    }?.replace(Regex("[\\\\/\\p{Cntrl}]"),"_")?.take(180) ?: "Shared file"
                                    val path = File.createTempFile("share",".tmp",folder)
                                    staged.add(mapOf("name" to name,"path" to path.absolutePath))
                                    val max = (if (name.endsWith(".aax",true)) 160L else 96L) shl 20
                                    var size = 0L
                                    checkNotNull(context.contentResolver.openInputStream(uri)).use { input ->
                                        path.outputStream().use { out ->
                                            val buf = ByteArray(65536)
                                            while (true) {
                                                val n = input.read(buf)
                                                if (n < 0) break
                                                size += n
                                                bytes += n
                                                require(n > 0 && size <= max && bytes <= (512L shl 20))
                                                out.write(buf,0,n)
                                            }
                                        }
                                    }
                                    require(size>0)
                                }
                            }.isSuccess
                            if(!ok) staged.forEach { File(it.getValue("path")).delete() }
                            main.post {
                                if (ok) result.success(staged)
                                else result.error("share_failed","Check read permission and free space. Share up to 300 files, 96 MiB each (160 MiB for AAX), 512 MiB total.",null)
                            }
                        }
                    }
                    else -> result.notImplemented()
                }
            }
        }
        io.execute { folder.listFiles()?.filter { it.lastModified() < System.currentTimeMillis()-3600000 }?.forEach { it.delete() } }
    }
}
