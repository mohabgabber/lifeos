package co.gabber.expenseledger

import com.sun.net.httpserver.HttpServer
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.InetSocketAddress
import java.net.URI
import java.util.concurrent.CopyOnWriteArrayList

// JVM check using a synthetic APK payload and the same downloader as Android.
fun main() {
    val payload = ByteArray((ReleaseTransfer.BLOCK * 2 + 401).toInt()) { (it % 227).toByte() }
    val ranges = CopyOnWriteArrayList<String>()
    val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
    server.createContext("/") { exchange ->
        val range = exchange.requestHeaders.getFirst("Range")
        ranges += range
        val (from, last) = range.removePrefix("bytes=").split('-').map { it.toInt() }
        val full = exchange.requestURI.path == "/full"
        val length = if (full) payload.size else last - from + 1
        val broken = exchange.requestURI.path == "/wrong"
        if (!full) exchange.responseHeaders.add("Content-Range",
            "bytes " + (if (broken) from + 1 else from) + "-$last/" + payload.size)
        exchange.sendResponseHeaders(if (full) 200 else 206, length.toLong())
        try {
            exchange.responseBody.use { out ->
                val sent = if (exchange.requestURI.path == "/stop") 230401 else length
                out.write(payload, if (full) 0 else from, sent)
            }
        } catch (_: IOException) {
            // The first response deliberately ends before the declared length.
        } finally {
            exchange.close()
        }
    }
    server.start()
    val file = File.createTempFile("update-check-", ".apk")
    val url = "http://127.0.0.1:" + server.address.port
    fun fetch(path: String, active: () -> Boolean = {true}) {
        ReleaseTransfer.fetch(file, payload.size.toLong(), {
            (URI.create(url + path).toURL().openConnection() as HttpURLConnection).apply { readTimeout = 3000 }
        }, active)
    }
    try {
        check(runCatching { fetch("/stop") }.exceptionOrNull() is IOException)
        check(file.length() == 230401L)
        check(runCatching { fetch("/wrong") }.exceptionOrNull() is IOException)
        check(file.length() == 230401L)
        fetch("/good")
        val split = ReleaseTransfer.BLOCK + 230401
        check(ranges.drop(2) == listOf("bytes=230401-${split-1}", "bytes=$split-${payload.lastIndex}")) { ranges }
        check(file.readBytes().contentEquals(payload))
        file.writeBytes(payload.copyOf(1024))
        check(runCatching { fetch("/good") { false } }.exceptionOrNull() is InterruptedException)
        check(file.length() == 1024L)
        fetch("/full")
        check(file.readBytes().contentEquals(payload))
        println("Resumed partial ranges, rejected an invalid range, preserved an interrupted download and handled an ignored Range.")
    } finally {
        server.stop(0)
        file.delete()
    }
}
