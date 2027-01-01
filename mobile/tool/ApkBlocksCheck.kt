package co.gabber.expenseledger

import java.io.File
import java.net.HttpURLConnection
import java.net.URI
import java.security.MessageDigest

// Integration check against GET /api/app.apk?blocks=<target sha256>.
// Arguments are installed APK path, trusted local index URL and expected size.
// Use only disposable fixtures. This check never launches an installer.
fun main(args: Array<String>) {
    val base = File(args[0])
    val url = args[1]
    val targetHash = url.substringAfter("blocks=")
    val size = args[2].toLong()
    val index = URI(url).toURL().readBytes()
    val plan = checkNotNull(ApkBlocks.plan(base,index.inputStream(),targetHash,size))
    check(runCatching { ApkBlocks.plan(base,index.inputStream(),targetHash,size+1) }.isFailure)
    check(runCatching { ApkBlocks.plan(base,index.inputStream(),"0".repeat(64),size) }.isFailure)
    check(runCatching { ApkBlocks.plan(base,index.take(80).toByteArray().inputStream(),targetHash,size) }.isFailure)
    val patch = File.createTempFile("delta", ".part")
    val candidate = File.createTempFile("candidate", ".apk")
    try {
        if (plan.missing > 0) {
            val need = "$url&need=${plan.bitmap}"
            fun resume() = ReleaseTransfer.fetch(patch, plan.missing,
                { URI(need).toURL().openConnection() as HttpURLConnection }, { true })
            resume()
            if (plan.missing > 1000) {
                java.io.RandomAccessFile(patch,"rw").use { it.setLength(777) }
                resume()
            }
        }
        plan.assemble(patch,candidate)
        check(candidate.length()==size)
        val digest = MessageDigest.getInstance("SHA-256")
        candidate.inputStream().use { input ->
            val buf = ByteArray(65536)
            while (true) {
                val n = input.read(buf)
                if (n < 0) break
                digest.update(buf,0,n)
            }
        }
        check(digest.digest().joinToString("") {"%02x".format(it)} == targetHash)
        println("Verified exact APK. Total $size bytes, index ${index.size} bytes, missing ${plan.missing} bytes.")
    } finally {
        patch.delete()
        candidate.delete()
    }
}
