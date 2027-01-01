package co.gabber.expenseledger

import android.Manifest
import android.app.Activity
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaRecorder
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors
import kotlin.math.max

// Audio never goes to a file. Only an explicit finish returns the PCM to the editor.
internal class JournalVoice(private val activity: Activity) {
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private var pending: MethodChannel.Result? = null
    private var track: AudioTrack? = null
    private var recording: Capture? = null
    private var resumed = false

    private class Capture {
        @Volatile var stop = false
        val bytes = ByteArray(LIMIT)
        var size = 0
        var failed = false
    }

    private fun granted() = activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    fun returned(requestCode: Int) {
        if (requestCode != PERMISSION) return
        pending?.success(granted())
        pending = null
    }

    fun handle(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "voicePermission" -> {
                if (granted()) result.success(true)
                else if (pending != null) result.success(false)
                else {
                    pending = result
                    try {
                        activity.requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), PERMISSION)
                    } catch (_: RuntimeException) {
                        pending = null
                        result.success(false)
                    }
                }
            }
            "voiceStart" -> {
                if (!resumed || !granted() || recording != null) return result.success(false)
                stopPlayback()
                val capture = Capture()
                recording = capture
                worker.execute { record(capture, result) }
            }
            "voiceFinish" -> {
                val capture = recording ?: return result.success(null)
                capture.stop = true
                // The worker finishes releasing the microphone before it copies the result.
                worker.execute {
                    val bytes = if (capture.failed || capture.size < RATE * 2) null
                        else capture.bytes.copyOf(capture.size)
                    main.post {
                        if (recording !== capture || !resumed) result.success(null)
                        else {
                            recording = null
                            result.success(bytes)
                        }
                    }
                }
            }
            "voicePlay" -> result.success(play(call.arguments as? ByteArray))
            "voiceDiscard" -> {
                discard()
                result.success(null)
            }
            else -> result.notImplemented()
        }
    }

    private fun record(capture: Capture, result: MethodChannel.Result) {
        var input: AudioRecord? = null
        var started = false
        try {
            if (capture.stop || !granted()) return
            val channel = AudioFormat.CHANNEL_IN_MONO
            val format = AudioFormat.ENCODING_PCM_16BIT
            val size = AudioRecord.getMinBufferSize(RATE, channel, format)
            if (size <= 0) return
            input = AudioRecord(MediaRecorder.AudioSource.MIC, RATE, channel, format, max(size * 2, 8192))
            if (capture.stop || input.state != AudioRecord.STATE_INITIALIZED) return
            input.startRecording()
            if (input.recordingState != AudioRecord.RECORDSTATE_RECORDING) return
            started = true
            main.post { result.success(recording === capture && resumed) }
            val end = android.os.SystemClock.elapsedRealtime() + 180000
            while (!capture.stop && capture.size < LIMIT && android.os.SystemClock.elapsedRealtime() < end) {
                val count = input.read(capture.bytes, capture.size, minOf(4096, LIMIT - capture.size), AudioRecord.READ_NON_BLOCKING)
                if (count < 0) {
                    capture.failed = true
                    break
                }
                capture.size += count
                if (count == 0) Thread.sleep(20)
            }
        } catch (_: Exception) {
            capture.failed = true
        } finally {
            runCatching { input?.stop() }
            input?.release()
            if (!started) main.post {
                if (recording === capture) recording = null
                result.success(false)
            }
        }
    }

    private val releaseTrack = Runnable { stopPlayback() }

    private fun stopPlayback() {
        main.removeCallbacks(releaseTrack)
        val old = track
        track = null
        runCatching { old?.stop() }
        old?.release()
    }

    private fun play(data: ByteArray?): Boolean {
        if (!resumed || recording != null || data == null || data.size !in RATE*2..LIMIT || data.size % 2 != 0) return false
        stopPlayback()
        return try {
            val output = AudioTrack.Builder()
                .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
                .setAudioFormat(AudioFormat.Builder().setSampleRate(RATE).setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                    .setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
                .setTransferMode(AudioTrack.MODE_STATIC)
                .setBufferSizeInBytes(data.size).build()
            track = output
            check(output.write(data, 0, data.size) == data.size)
            output.play()
            main.postDelayed(releaseTrack, 250L + data.size * 1000L / (RATE * 2))
            true
        } catch (_: RuntimeException) {
            stopPlayback()
            false
        }
    }

    fun resume() { resumed = true }

    fun pause() {
        resumed = false
        discard()
    }

    private fun discard() {
        recording?.stop = true
        recording = null
        stopPlayback()
    }

    fun close() {
        pause()
        pending?.success(false)
        pending = null
        worker.shutdown()
    }

    private companion object {
        const val PERMISSION = 7828
        const val RATE = 16000
        const val LIMIT = 180 * RATE * 2
    }
}
