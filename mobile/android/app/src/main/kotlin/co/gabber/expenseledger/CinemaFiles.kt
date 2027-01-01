package co.gabber.expenseledger

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.provider.OpenableColumns
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors

// SAF grants are never persisted. Flutter receives temporary identifiers
// rather than arbitrary filesystem paths or provider addresses.
internal class CinemaFiles(private val host: Activity) {
    private val files = ConcurrentHashMap<String, Uri>()
    // The Flutter engine survives task removal while the audio service plays.
    // Keep offline decryption available for subsequent tracks in that queue.
    private companion object {
        val io = Executors.newSingleThreadExecutor()
    }
    private val app = host.applicationContext
    private var pending: MethodChannel.Result? = null
    private val request = 8201

    init {
        // Recover from process death before normal course cleanup.
        io.execute {
            runCatching { CinemaProvider.clearCourseFiles(app) }
            runCatching { java.io.File(app.noBackupFilesDir, "books").deleteRecursively() }
        }
    }

    fun clear() {
        // A retained audio service may still be streaming a downloaded song.
        CinemaProvider.lock("cinema")
        CinemaProvider.lock("learning")
        files.clear()
        pending = null
    }

    fun handle(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "transferRecovery" -> {
                try {
                    DownloadRecovery.schedule(app,
                        call.argument<Boolean>("enabled") == true,
                        call.argument<Boolean>("wifi") == true)
                    result.success(null)
                } catch (_: Exception) {
                    result.error("background", "Open LifeOS to resume downloads.", null)
                }
            }
            "transferActivity" -> {
                try {
                    val count = call.argument<Int>("count") ?: 0
                    val intent = Intent(app, DeviceDownloads::class.java)
                        .putExtra("count", count)
                        .putExtra("percent", call.argument<Int>("percent") ?: -1)
                    if (count == 0) app.stopService(intent)
                    else app.startForegroundService(intent)
                    result.success(null)
                } catch (_: Exception) {
                    result.error("background", "Keep LifeOS open to continue.", null)
                }
            }
            "pick" -> {
                if (pending != null) {
                    result.error("busy", "Finish selecting files first.", null)
                    return
                }
                val type = call.argument<String>("purpose")
                val mime = when (type) {
                    "captions", "torrent" -> "*/*"
                    "poster", "backdrop" -> "image/*"
                    "audio" -> "audio/*"
                    else -> "video/*"
                }
                pending = result
                try {
                    host.startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        setType(mime)
                        putExtra(Intent.EXTRA_ALLOW_MULTIPLE, type == "video")
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }, request)
                } catch (_: Exception) {
                    pending = null
                    result.error("picker", "No document picker available.", null)
                }
            }
            "forget" -> {
                files.clear()
                result.success(null)
            }
            "lock" -> {
                CinemaProvider.lock(call.argument<String>("app") ?: "cinema")
                result.success(null)
            }
            "read" -> run(result) {
                val uri = requireNotNull(files[call.argument<String>("handle") ?: ""])
                val offset = requireNotNull(call.argument<Number>("offset")).toLong()
                val length = requireNotNull(call.argument<Int>("length"))
                require(offset >= 0 && length in 1..1048576)
                requireNotNull(host.contentResolver.openInputStream(uri)).use { input ->
                    var left = offset
                    while (left > 0) {
                        val skipped = input.skip(left)
                        if (skipped <= 0) {
                            require(input.read() != -1)
                            left--
                        } else left -= skipped
                    }
                    val buffer = ByteArray(length)
                    var at = 0
                    while (at < length) {
                        val read = input.read(buffer, at, length - at)
                        require(read > 0)
                        at += read
                    }
                    buffer
                }
            }
            "retainScans", "musicDownloads", "cinemaDownloads", "store", "prepare", "open", "renewMusic", "renewCinema", "storeCaption", "readCaption", "delete", "exists", "resume", "bookBlock", "mediaBlock" ->
                run(result) { CinemaProvider.offline(app, call) }
            else -> result.notImplemented()
        }
    }

    private fun run(reply: MethodChannel.Result, task: () -> Any?) {
        io.execute {
            try {
                val value = task()
                app.mainExecutor.execute { reply.success(value) }
            } catch (_: Exception) {
                app.mainExecutor.execute { reply.error("storage", "Cannot open this media. Check device space and permissions.", null) }
            }
        }
    }

    fun picked(code: Int, status: Int, data: Intent?): Boolean {
        if (code != request) return false
        val reply = pending ?: return true
        pending = null
        if (status != Activity.RESULT_OK || data == null) {
            reply.success(emptyList<Any>())
            return true
        }
        run(reply) {
            val selected = linkedSetOf<Uri>()
            data.data?.let { selected.add(it) }
            data.clipData?.let { list ->
                for (i in 0 until minOf(list.itemCount, 100)) list.getItemAt(i).uri?.let { selected.add(it) }
            }
            selected.map { uri ->
                require(uri.scheme == "content" && uri.authority != host.packageName + ".files" &&
                    uri.authority != host.packageName + ".cinema")
                val id = UUID.randomUUID().toString()
                val cols = arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
                val info = requireNotNull(host.contentResolver.query(uri, cols, null, null, null)).use {
                    require(it.moveToFirst() && !it.isNull(1) && it.getLong(1) > 0)
                    mapOf("handle" to id, "name" to (it.getString(0) ?: "Video"), "size" to it.getLong(1))
                }
                files[id] = uri
                info
            }
        }
        return true
    }
}
