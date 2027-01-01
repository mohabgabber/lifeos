package co.gabber.expenseledger

import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.HttpURLConnection

/** Byte ranges allow JobScheduler to resume after a connection change or a stopped job.
 * A completed file stays private until the caller verifies its digest and signer. */
internal object ReleaseTransfer {
    class Unavailable(message: String): IOException(message)
    const val BLOCK = 4L * 1024 * 1024

    fun fetch(partial: File, size: Long, open: () -> HttpURLConnection, current: () -> Boolean) {
        require(size > 0)
        if (partial.length() > size && !partial.delete()) throw IOException("Invalid local release")
        val buffer = ByteArray(65536)
        while (partial.length() < size) {
            if (!current()) throw InterruptedException()
            val offset = partial.length()
            val last = minOf(size, offset + BLOCK) - 1
            val connection = open()
            try {
                connection.setRequestProperty("Range", "bytes=$offset-$last")
                val ranged = when (connection.responseCode) {
                    HttpURLConnection.HTTP_PARTIAL -> true
                    HttpURLConnection.HTTP_OK -> false
                    in 400..499 -> throw Unavailable("Release unavailable")
                    else -> throw IOException("Release unavailable")
                }
                if (ranged && connection.getHeaderField("Content-Range") != "bytes $offset-$last/$size") {
                    throw Unavailable("Release changed during transfer")
                }
                val length = if (ranged) last - offset + 1 else size
                if (connection.contentLengthLong >= 0 && connection.contentLengthLong != length) {
                    throw Unavailable("Unexpected release length")
                }
                connection.inputStream.use { input ->
                    // A full response replaces the partial file when a proxy ignores Range.
                    FileOutputStream(partial, ranged).use { output ->
                        var remaining = length
                        while (remaining > 0) {
                            if (!current()) throw InterruptedException()
                            val count = input.read(buffer, 0, minOf(remaining, buffer.size.toLong()).toInt())
                            if (count <= 0) throw IOException("Incomplete release")
                            output.write(buffer, 0, count)
                            remaining -= count
                        }
                        output.fd.sync()
                    }
                }
            } finally {
                connection.disconnect()
            }
        }
    }
}
