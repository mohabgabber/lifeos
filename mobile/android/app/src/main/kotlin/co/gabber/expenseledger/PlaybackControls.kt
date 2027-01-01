package co.gabber.expenseledger

import android.content.Context
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import io.flutter.plugin.common.MethodChannel

// Never registered for a protected library. No artwork URI, source, ticket or
// account identifier is passed to the platform session.
internal class PlaybackControls(private val host: Context, private val channel: MethodChannel) {
    private var session: MediaSession? = null

    init {
        channel.setMethodCallHandler { call, reply ->
            when (call.method) {
                "close" -> release()
                "state" -> {
                    val player = session ?: create()
                    val playing = call.argument<Boolean>("playing") == true
                    val state = if (playing) PlaybackState.STATE_PLAYING else PlaybackState.STATE_PAUSED
                    val position = call.argument<Number>("position")?.toLong() ?: 0L
                    val duration = call.argument<Number>("duration")?.toLong() ?: 0L
                    val speed = call.argument<Number>("speed")?.toFloat() ?: 1f
                    player.setMetadata(MediaMetadata.Builder()
                        .putString(MediaMetadata.METADATA_KEY_TITLE, call.argument<String>("name"))
                        .putLong(MediaMetadata.METADATA_KEY_DURATION, duration).build())
                    player.setPlaybackState(PlaybackState.Builder()
                        .setActions(PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or
                            PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_SEEK_TO or
                            PlaybackState.ACTION_SKIP_TO_NEXT or PlaybackState.ACTION_SKIP_TO_PREVIOUS)
                        .setState(state, position, if (playing) speed else 0f).build())
                }
                else -> {
                    reply.notImplemented()
                    return@setMethodCallHandler
                }
            }
            reply.success(null)
        }
    }

    private fun create(): MediaSession {
        val player = MediaSession(host, "LifeOS")
        player.setCallback(object : MediaSession.Callback() {
            override fun onPlay() = channel.invokeMethod("play", null)
            override fun onPause() = channel.invokeMethod("pause", null)
            override fun onSeekTo(pos: Long) = channel.invokeMethod("seek", pos)
            override fun onSkipToNext() = channel.invokeMethod("next", null)
            override fun onSkipToPrevious() = channel.invokeMethod("previous", null)
        })
        player.isActive = true
        session = player
        return player
    }

    fun release() {
        session?.isActive = false
        session?.release()
        session = null
    }
}
