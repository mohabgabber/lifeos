package co.gabber.expenseledger

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

class PracticeAudio {
    private var track: AudioTrack? = null
    fun close() {
        track?.release()
        track = null
    }
    fun handle(call: MethodCall, result: MethodChannel.Result) {
        try {
            close()
            if (call.method == "play") {
                val bytes = call.arguments as ByteArray
                require(bytes.size in 2..960000 && bytes.size % 2 == 0)
                val t = AudioTrack.Builder()
                    .setAudioAttributes(AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_MEDIA)
                        .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                    .setAudioFormat(AudioFormat.Builder()
                        .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                        .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                        .setSampleRate(16000).build())
                    .setBufferSizeInBytes(bytes.size)
                    .setTransferMode(AudioTrack.MODE_STATIC)
                    .build()
                track = t
                check(t.write(bytes, 0, bytes.size) == bytes.size)
                t.play()
            }
            result.success(null)
        } catch (e: Exception) {
            close()
            result.error("audio", "Unable to play the signal.", null)
        }
    }
}
