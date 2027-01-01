package co.gabber.expenseledger

import java.io.BufferedInputStream
import java.io.DataInputStream
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.io.RandomAccessFile
import java.security.MessageDigest
import java.util.Base64

/**
 * Find reusable bytes in the installed base APK, regardless of version.
 * Untrusted hints only select bytes from that APK or the current release.
 * The caller checks the final SHA-256, package, build and signing identity.
 */
internal object ApkBlocks {
    private const val MIN = 16 * 1024
    private const val MAX = 256 * 1024
    private const val LIMIT = 200L * 1024 * 1024
    private val gear = run {
        var seed = 0x67452301
        IntArray(256) {
            seed = seed xor (seed shl 13)
            seed = seed xor (seed ushr 17)
            seed = seed xor (seed shl 5)
            seed
        }
    }
    private fun hex(bytes: ByteArray) = bytes.joinToString("") { "%02x".format(it) }
    private fun id(bytes: ByteArray) = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
    private fun checkRunning() {
        if (Thread.currentThread().isInterrupted) throw InterruptedException()
    }

    // Same rolling boundaries as android_blocks.go. Leave installed bytes
    // on disk. Retain just a digest and offset for each reusable block.
    private fun scan(source: File): Map<String, Long> {
        // Build 254 was larger than the update target limit. It can still
        // supply matching blocks when installed via the standalone APK.
        require(source.length() in 1..(320L * 1024 * 1024))
        val offsets = HashMap<String, Long>()
        val hash = MessageDigest.getInstance("SHA-256")
        source.inputStream().use { input ->
            var at = 0L
            val buf = ByteArray(MAX)
            var used = 0
            while (true) {
                checkRunning()
                while (used < MAX) {
                    val n = input.read(buf, used, MAX - used)
                    if (n < 0) break
                    used += n
                }
                if (used == 0) break
                var n = minOf(used, MIN)
                var rolling = 0
                while (n < used) {
                    rolling = (rolling shl 1) + gear[buf[n++].toInt() and 255]
                    if (rolling and 65535 == 0) break
                }
                hash.update(buf, 0, n)
                offsets[id(hash.digest())] = at
                at += n
                used -= n
                buf.copyInto(buf, 0, n, n + used)
            }
        }
        return offsets
    }

    class Plan(
        private val source: File,
        private val lengths: IntArray,
        private val offsets: LongArray,
        val bitmap: String,
        val missing: Long
    ) {
        // Different local bases may request different patch bytes for the same target.
        val key = hex(MessageDigest.getInstance("SHA-256").digest(bitmap.toByteArray()))
        fun assemble(patch: File, target: File) {
            require(patch.length() == missing)
            val buf = ByteArray(MAX)
            RandomAccessFile(source, "r").use { local ->
                DataInputStream(patch.inputStream()).use { remote ->
                    FileOutputStream(target).use { out ->
                        for (i in lengths.indices) {
                            checkRunning()
                            val size = lengths[i]
                            if (offsets[i] < 0) {
                                remote.readFully(buf, 0, size)
                            } else {
                                local.seek(offsets[i])
                                local.readFully(buf, 0, size)
                            }
                            out.write(buf, 0, size)
                        }
                        out.fd.sync()
                    }
                }
            }
        }
    }

    fun plan(source: File, input: InputStream, sha: String, size: Long): Plan? {
        require(size in 1..LIMIT)
        val data = DataInputStream(BufferedInputStream(input))
        require(data.readLong() == 0x4C41444230303031L) // LADB0001
        val digest = ByteArray(32)
        data.readFully(digest)
        require(hex(digest) == sha)
        val count = data.readInt()
        require(count in 1..((size + MIN - 1) / MIN).toInt())
        val lengths = IntArray(count)
        val offsets = LongArray(count)
        val hashes = Array(count) { "" }
        var total = 0L
        for (i in lengths.indices) {
            val n = data.readInt()
            require(n in (if (i == count - 1) 1 else MIN)..MAX)
            total += n
            lengths[i] = n
            data.readFully(digest)
            hashes[i] = id(digest)
        }
        require(total == size && data.read() == -1)
        val available = scan(source)
        val bits = ByteArray((count + 7) / 8)
        var missing = 0L
        for (i in lengths.indices) {
            offsets[i] = available[hashes[i]] ?: -1L
            if (offsets[i] < 0) {
                bits[i / 8] = (bits[i / 8].toInt() or (1 shl (i % 8))).toByte()
                missing += lengths[i]
            }
        }
        // A full download is cheaper when the installed binary barely matches.
        if (missing * 10 >= size * 9) return null
        return Plan(source, lengths, offsets, id(bits), missing)
    }
}
