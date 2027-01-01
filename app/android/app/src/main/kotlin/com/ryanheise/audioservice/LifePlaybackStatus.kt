package com.ryanheise.audioservice

import android.content.pm.ServiceInfo

// audio_service keeps the bound instance package-private. Query the service
// itself, even when the user has hidden the notification. No reflection,
// notification access permission, duplicate service or second media session.
object LifePlaybackStatus {
    fun foreground(): Boolean {
        val service = AudioService.instance ?: return false
        return (service.foregroundServiceType and ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK) != 0
    }
}
