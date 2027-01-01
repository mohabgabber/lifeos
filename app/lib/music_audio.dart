part of 'music.dart';

_Remote? _remote;
const _audioChannel = 'co.gabber.expenseledger.audio';
const _foreground = MethodChannel('lifeos/audio-service');

Future<void> initializeAudio() async {
  _remote = await media.AudioService.init<_Remote>(
    builder: _Remote.new,
    config: const media.AudioServiceConfig(
      androidNotificationChannelId: _audioChannel,
      androidNotificationChannelName: 'Playback',
      androidNotificationIcon: 'drawable/lifeos_monochrome',
      androidNotificationOngoing: true,
      androidStopForegroundOnPause: true,
    ),
  );
  // audio_service reports failures publishing playback state on a separate
  // stream. The decoder can still be playing even if Android rejected it.
  media.AudioService.asyncError.listen((_) {
    final host = _remote?.host;
    if (host != null && host.active && host.playing) {
      host.verifyPlayback();
    }
  });
  final session = await AudioSession.instance;
  await session.configure(const AudioSessionConfiguration.music());
  // A disconnected headset or lost focus during a decoder reset must
  // cancel the pending restart, even while just_audio reports stopped.
  void cancelRestart() {
    final h = _remote?.host;
    if (h != null && h.active && h.restartingOutput != null) {
      unawaited(h.run(() => h.stopAudio(preservePosition: true)));
    }
  }

  session.becomingNoisyEventStream.listen((_) {
    if (_remote?.bookLoading == true) {
      _remote?.story?.pause();
    }
    cancelRestart();
  });
  // Register before just_audio, so its transient pause never tears down
  // the service that Android granted while the activity was visible.
  session.interruptionEventStream.listen((event) {
    if (event.begin &&
        event.type != AudioInterruptionType.duck &&
        _remote?.bookLoading == true) {
      _remote?.story?.pause();
    }
    final h = _remote?.host;
    if (h == null || !h.active || event.type == AudioInterruptionType.duck) {
      return;
    }
    if (event.begin && h.restartingOutput != null) {
      cancelRestart();
      return;
    }
    if (event.begin && event.type == AudioInterruptionType.pause && h.playing) {
      h.interrupted = true;
      h.interruptionLimit ??= Timer(const Duration(minutes: 9), () {
        if (h.active && h.interrupted) {
          unawaited(h.run(() => h.stopAudio(preservePosition: true)));
        }
      });
    } else if (h.interrupted) {
      if (event.begin) {
        unawaited(h.run(() => h.stopAudio(preservePosition: true)));
      } else {
        // just_audio handles focus gain. Only its real playing event
        // clears the hold, so a delayed restart cannot demote the service.
        if (h.playing) {
          h.endInterruption();
        }
      }
    }
  });
}

Future<void> claimStoryAudio(
  ja.AudioPlayer player, {
  required bool Function() valid,
  required VoidCallback pause,
  required VoidCallback resume,
  required VoidCallback stop,
}) async {
  final r = _remote;
  if (r == null) {
    return;
  }
  if (r.host?._audio?.playing == true ||
      r.host?.startingPlayback != null ||
      r.host?.interrupted == true ||
      r.mind != null) {
    await r.pause();
  }
  if (!valid()) {
    return;
  }
  r.story = (pause: pause, resume: resume, stop: stop);
  r.bookState(player, loading: true);
}

void updateStoryAudio(
  ja.AudioPlayer player, {
  bool finished = false,
  bool loading = false,
}) {
  if (_remote?.book == player) {
    _remote?.bookState(finished ? null : player, loading: loading);
  }
}

class _Remote extends media.BaseAudioHandler {
  _MusicState? host;
  MindPlayer? mind;

  @override
  Future<void> onTaskRemoved() async {
    // Dismissing the activity should leave the ongoing foreground service
    // and the queue intact. Release a paused session when its task is gone.
    if (host?._audio?.playing == true ||
        host?.startingPlayback != null ||
        host?.interrupted == true ||
        bookLoading ||
        book?.playing == true ||
        mind != null) {
      return;
    }
    await stop();
  }

  void mixState(MindPlayer? source) {
    mind = source;
    if (book != null || host?._audio?.playing == true) {
      return;
    }
    if (source == null && host?.active == true) {
      sync();
      return;
    }
    mediaItem.add(
      source == null ? null : const media.MediaItem(id: 'mix', title: 'Audio'),
    );
    playbackState.add(
      source == null
          ? media.PlaybackState()
          : media.PlaybackState(
              playing: true,
              processingState: media.AudioProcessingState.ready,
              controls: const [media.MediaControl.stop],
            ),
    );
  }

  ja.AudioPlayer? book;
  ({VoidCallback pause, VoidCallback resume, VoidCallback stop})? story;
  bool bookLoading = false;
  void bookState(ja.AudioPlayer? source, {bool loading = false}) {
    book = source;
    bookLoading = loading;
    if (source == null) {
      story = null;
    }
    if (host?._audio?.playing == true) {
      return;
    }
    if (source == null && host?.active == true) {
      sync();
      return;
    }
    if (source == null) {
      mediaItem.add(null);
      playbackState.add(media.PlaybackState());
      return;
    }
    // Keep one Android foreground session over the decoder's internal
    // pause/load transitions. Only a real pause or stop releases it.
    final playing = source.playing || loading;
    if (mediaItem.value?.id != 'reader') {
      mediaItem.add(const media.MediaItem(id: 'reader', title: 'Narration'));
    }
    playbackState.add(
      media.PlaybackState(
        playing: playing,
        processingState: loading
            ? media.AudioProcessingState.loading
            : media.AudioProcessingState.ready,
        controls: [
          playing ? media.MediaControl.pause : media.MediaControl.play,
          media.MediaControl.stop,
        ],
        systemActions: {if (!loading) media.MediaAction.seek},
        updatePosition: loading ? Duration.zero : source.position,
        speed: loading ? 0 : source.speed,
      ),
    );
  }

  bool get allowed =>
      host?.active == true &&
      host?.protected == false &&
      host?.prefs['lockScreen'] == true;
  void detach(_MusicState state) {
    if (host != state) {
      return;
    }
    host = null;
    if (book != null) {
      return;
    }
    mediaItem.add(null);
    playbackState.add(media.PlaybackState());
  }

  // audio_service promotes on a false -> true edge only. A second identical
  // playing event cannot repair a failed promotion. Never stop the decoder
  // or touch system volume when repairing the Android session.
  void recover() {
    final h = host;
    if (h == null || !h.active || !h.playing) {
      return;
    }
    playbackState.add(playbackState.value.copyWith(playing: false));
    sync();
  }

  void sync() {
    final h = host;
    if (h == null || !h.active) {
      return;
    }
    final audio = h.audio;
    if (h.startingPlayback != null || h.interrupted) {
      // A generic item keeps private metadata out of the launch notification.
      if (mediaItem.value == null) {
        mediaItem.add(const media.MediaItem(id: 'playback', title: 'Audio'));
      }
      playbackState.add(
        media.PlaybackState(
          playing: true,
          processingState: media.AudioProcessingState.loading,
          controls: const [media.MediaControl.pause, media.MediaControl.stop],
          updatePosition: audio.position,
          speed: 0,
        ),
      );
      return;
    }
    if (!audio.playing && mind != null) {
      mixState(mind);
      return;
    }
    if (!audio.playing && book != null) {
      return;
    }
    final track = h.current;
    if (track == null || audio.processingState == ja.ProcessingState.idle) {
      mediaItem.add(null);
      playbackState.add(media.PlaybackState());
      return;
    }
    final playing = audio.playing;
    mediaItem.add(
      media.MediaItem(
        id: allowed ? track['id'] : 'playback',
        title: allowed ? _title(track) : 'Audio',
        artist: allowed ? _artist(track) : null,
        duration: allowed ? audio.duration : null,
      ),
    );
    playbackState.add(
      media.PlaybackState(
        playing: playing,
        processingState: switch (audio.processingState) {
          ja.ProcessingState.idle => media.AudioProcessingState.idle,
          ja.ProcessingState.loading => media.AudioProcessingState.loading,
          ja.ProcessingState.buffering => media.AudioProcessingState.buffering,
          ja.ProcessingState.ready => media.AudioProcessingState.ready,
          ja.ProcessingState.completed => media.AudioProcessingState.completed,
        },
        controls: [
          if (allowed) media.MediaControl.skipToPrevious,
          if (playing)
            media.MediaControl.pause
          else if (allowed)
            media.MediaControl.play,
          if (allowed) media.MediaControl.skipToNext,
          media.MediaControl.stop,
        ],
        systemActions: {if (allowed) media.MediaAction.seek},
        updatePosition: audio.position,
        bufferedPosition: audio.bufferedPosition,
        speed: audio.speed,
      ),
    );
  }

  @override
  Future<void> play() async {
    if (book != null && host?._audio?.playing != true) {
      story?.resume();
      return;
    }
    if (allowed && !host!.audio.playing) {
      await host!.run(host!.toggle);
    }
  }

  @override
  Future<void> pause() async {
    final owner = host;
    if (owner != null &&
        (owner.interrupted || owner.startingPlayback != null)) {
      await owner.run(() => owner.stopAudio(preservePosition: true));
      return;
    }
    if (host?._audio?.playing == true) {
      await host!.run(host!.toggle);
      return;
    }
    if (mind != null) {
      await mind!.stop();
      return;
    }
    if (book != null) {
      story?.pause();
      return;
    }
    final h = host;
    if (h != null && h.audio.playing) {
      await h.run(h.toggle);
    }
  }

  @override
  Future<void> stop() async {
    if (story != null) {
      story!.stop();
      return;
    }
    await mind?.stop();
    final h = host;
    if (h != null) {
      await h.run(h.stopAudio);
    }
    await super.stop();
  }

  @override
  Future<void> skipToNext() async {
    if (allowed) {
      await host!.run(() => host!.skip(1));
    }
  }

  @override
  Future<void> skipToPrevious() async {
    if (allowed) {
      await host!.run(() => host!.skip(-1));
    }
  }

  @override
  Future<void> seek(Duration position) async {
    if (book != null) {
      if (!bookLoading) {
        await book!.seek(position);
      }
      return;
    }
    if (allowed) {
      await host!.audio.seek(position);
    }
  }
}

// just_audio activates every effect in the pipeline even when disabled.
// The Windows backend has no Android equalizer or foreground audio service.
ja.AudioPlayer createMusicPlayer(
  ja.AndroidEqualizer eq,
  ja.AndroidLoudnessEnhancer boost,
) => ja.AudioPlayer(
  useProxyForRequestHeaders: false,
  handleAudioSessionActivation: !windowsClient,
  handleInterruptions: !windowsClient,
  audioPipeline: windowsClient
      ? null
      : ja.AudioPipeline(androidAudioEffects: [eq, boost]),
);

// The Flutter playhead extrapolates from wall time. Only arm this check
// after confirmed Android output, or a Windows start with an explicit seek.
class MusicOutputWatch {
  double? _lastGood;
  int _misses = 0;
  void reset({double? start}) {
    _lastGood = start;
    _misses = 0;
  }

  double? windowsSample(double at, WindowsOutput state) {
    if (state == WindowsOutput.muted || state == WindowsOutput.unknown) {
      reset();
      return null;
    }
    return sample(at, output: state == WindowsOutput.active);
  }

  double? sample(double at, {required bool output}) {
    if (output) {
      _lastGood = at;
      _misses = 0;
    } else if (_lastGood != null && ++_misses >= 3) {
      final resume = _lastGood;
      reset();
      return resume;
    }
    return null;
  }
}

// Sample the LifeOS render session only. Speech pauses and short gaps must
// never trigger a reload, nor should we loop on a silent passage in a file.
class PodcastOutputWatch {
  int _empty = 0;
  double? _audible;
  double? _tried;
  void reset({double? start, bool clear = false}) {
    _audible = start;
    _empty = 0;
    if (clear) {
      _tried = null;
    }
  }

  double? read(double at, int state) {
    if (state == 1) {
      reset(start: at);
      return null;
    }
    if (state != 3 || _audible == null || at < _audible!) {
      reset();
      return null;
    }
    if (++_empty < 6 || at - _audible! < 5) {
      return null;
    }
    final from = _audible!;
    reset();
    if (_tried != null && from < _tried! + 60) {
      return null;
    }
    _tried = from;
    return from;
  }
}

// A Windows media error may be delivered again while the decoder is
// recovering. Charge the retry budget only after verifying the failure.
enum PodcastRepair { ignore, reopen, pause }

class WindowsPodcastRecovery {
  final _attempts = <DateTime>[];
  bool armed = false;
  bool needsFreshSource = false;

  void start() {
    _attempts.clear();
    armed = true;
    needsFreshSource = false;
  }

  PodcastRepair check(
    DateTime now, {
    required ja.ProcessingState state,
    required bool playing,
    required int stalledSeconds,
    required bool outputMissing,
    bool reopenFailed = false,
  }) {
    final failed =
        reopenFailed ||
        state == ja.ProcessingState.idle ||
        (playing &&
            ((state == ja.ProcessingState.buffering && stalledSeconds >= 18) ||
                (state == ja.ProcessingState.ready && outputMissing)));
    if (!armed || !failed) {
      return PodcastRepair.ignore;
    }
    _attempts.removeWhere(
      (t) => now.difference(t) >= const Duration(seconds: 45),
    );
    if (_attempts.length >= 3) {
      armed = false;
      needsFreshSource = true;
      return PodcastRepair.pause;
    }
    _attempts.add(now);
    return PodcastRepair.reopen;
  }
}

extension _MusicPlayback on _MusicState {
  Future<void> probeOutput() async {
    if (probingOutput || (!windowsClient && _remote?.host != this)) {
      return;
    }
    final rev = playRevision;
    final track = current?['id'];
    bool eligible() =>
        active &&
        rev == playRevision &&
        current?['id'] == track &&
        current?['kind'] != 'station' &&
        playing &&
        !loadingAudio &&
        !interrupted &&
        !recoveringAudio &&
        volume > 0 &&
        audio.volume > 0 &&
        playbackLease != null &&
        audio.processingState == ja.ProcessingState.ready;
    if (!eligible()) {
      outputWatch.reset();
      return;
    }
    probingOutput = true;
    try {
      if (windowsClient) {
        final state = await windowsOutput();
        if (!eligible()) {
          return;
        }
        if (current?['kind'] == 'episode' && state == WindowsOutput.active) {
          final before = position;
          final reading = preference('enhance')
              ? await windowsPodcastLevel()
              : (await windowsPodcastGap(), 0.0);
          final peak = reading.$1;
          if (!eligible()) {
            return;
          }
          final pauses = waveCache[_waveKey(current!)]?['pauses'] as List?;
          final recordedPause = speechPauseEnd(pauses, before) != null;
          if (recordedPause) podcastWatch.reset();
          final lost = recordedPause ? null : podcastWatch.read(before, peak);
          if (lost != null &&
              online &&
              (lastRepair == null ||
                  DateTime.now().difference(lastRepair!) >
                      const Duration(seconds: 60)) &&
              (duration == 0 || duration - position > 3)) {
            await run(
              () => repairAudio(lostOutputAt: lost, silentEpisode: true),
            );
            return;
          }
          if (peak == 1) {
            audibleEpisode = true;
            if (reading.$2 > 0) {
              try {
                await levelDialogue(reading.$2);
              } catch (_) {
                /* optional */
              }
            }
          }
          // At most one brief compression per pause. Never skip a mute, missed
          // output, new seek, prolonged outage, or a quiet introduction.
          if (preference('skipSilence') &&
              pauses == null &&
              peak == 3 &&
              audibleEpisode &&
              position - before > 0.35 &&
              position - before < 2.3 &&
              position + 1 < duration) {
            audibleEpisode = false;
            try {
              await shortenPause();
            } catch (_) {
              /* optional */
            }
          }
        }
        final resume = outputWatch.windowsSample(position, state);
        if (resume != null && eligible()) {
          soundIssue = "Audio output disconnected. Restoring playback from the last working position.";
          await run(() => repairAudio(lostOutputAt: resume));
        }
        return;
      }
      final android = AndroidAudioManager();
      final output = await android.isMusicActive();
      if (!output &&
          (await android.getMode() != AndroidAudioHardwareMode.normal ||
              await android.getStreamVolume(AndroidStreamType.music) == 0 ||
              await android.isStreamMute(AndroidStreamType.music))) {
        outputWatch.reset();
        return;
      }
      if (!eligible()) {
        return;
      }
      final resume = outputWatch.sample(position, output: output);
      if (resume != null && !await android.isMusicActive() && eligible()) {
        await run(() => repairAudio(lostOutputAt: resume));
      }
    } on PlatformException {
      outputWatch.reset();
    } on MissingPluginException {
      outputWatch.reset();
    } finally {
      probingOutput = false;
    }
  }

  // Dispose the native decoder and output track. Reuse a valid encrypted
  // download URI directly so recovery never waits on a server or codec job.
  Future<void> restartOutput(double at) async {
    if (!active ||
        !playing ||
        loadingAudio ||
        interrupted ||
        playbackLease == null) {
      return;
    }
    final lease = playbackLease!;
    final id = current?['id'];
    if (id == null || lease.until <= DateTime.now().millisecondsSinceEpoch) {
      return;
    }
    final rev = ++playRevision;
    final owner = audio;
    bool valid() =>
        active &&
        rev == playRevision &&
        !interrupted &&
        owner == _audio &&
        id == current?['id'] &&
        playbackLease == lease &&
        lease.until > DateTime.now().millisecondsSinceEpoch;
    startingPlayback = restartingOutput = rev;
    loadingAudio = true;
    outputWatch.reset();
    _remote?.sync();
    try {
      final uri = lease.uri;
      final source = uri != null && uri.startsWith('content://')
          ? ja.AudioSource.uri(Uri.parse(uri), tag: id)
          : owner.sequence.elementAtOrNull(owner.currentIndex ?? 0);
      if (source == null) {
        return;
      }
      prepared = null;
      queue['position'] = at;
      await owner.stop();
      if (!valid()) {
        return;
      }
      await owner
          .setAudioSource(
            source,
            initialPosition: Duration(milliseconds: (at * 1000).round()),
          )
          .timeout(const Duration(seconds: 15));
      if (!valid()) {
        return;
      }
      await adjust();
      if (!valid()) {
        return;
      }
      if (timerExpired) {
        await stopForSleep();
        return;
      }
      if (windowsClient) {
        outputWatch.reset(start: at);
      }
      stablePosition = at;
      stalledSeconds = 0;
      unawaited(
        owner.play().catchError((Object _) {
          if (valid()) {
            show('Press Play to resume your song.');
          }
        }),
      );
    } finally {
      if (rev == playRevision) {
        loadingAudio = false;
        startingPlayback = restartingOutput = null;
        if (active) {
          _remote?.sync();
          redraw();
        }
      }
    }
  }

  void endInterruption() {
    interruptionLimit?.cancel();
    interruptionLimit = null;
    interrupted = false;
  }

  void verifyPlayback({bool immediate = false}) {
    if (windowsClient) {
      return;
    }
    serviceCheck?.cancel();
    if (!playing) {
      serviceWarning = false;
      serviceRetried = false;
      return;
    }
    final rev = playRevision;
    serviceCheck = Timer(
      immediate ? Duration.zero : const Duration(seconds: 2),
      () async {
        if (!active || !playing || rev != playRevision) {
          return;
        }
        bool? foreground;
        try {
          foreground = await _foreground.invokeMethod<bool>(
            'foreground',
            _audioChannel,
          );
        } on PlatformException {
          return;
        } on MissingPluginException {
          return;
        }
        if (!active || !playing || rev != playRevision || foreground == null) {
          return;
        }
        if (!foreground && _remote != null && !serviceRetried) {
          // One retry while the app is visible. Never resume paused audio.
          final phase = WidgetsBinding.instance.lifecycleState;
          if (phase == AppLifecycleState.resumed ||
              phase == AppLifecycleState.inactive) {
            serviceRetried = true;
            _remote?.recover();
            verifyPlayback();
            return;
          }
        }
        if (foreground) {
          serviceRetried = false;
        }
        serviceWarning = !foreground;
        redraw();
      },
    );
  }

  double get position => connect.remote
      ? connect.position
      : audio.processingState == ja.ProcessingState.idle
      ? number(queue['position'])
      : audio.position.inMilliseconds / 1000;
  double get duration => connect.remote
      ? number(connect.state?['duration'])
      : (audio.duration?.inMilliseconds.toDouble() ??
                number(current?['data']?['duration']) * 1000) /
            1000;
  bool get playing => connect.remote
      ? (connect.state?['playing'] == true)
      : audio.playing && audio.processingState != ja.ProcessingState.completed;
  // An idle decoder and a lost Windows output session need a new stream.
  // A transient buffering notification or a restored output needs neither
  // a seek nor a pause. Recheck after a short grace period in both cases.
  Future<void> repairPodcastStream(double? lostAt, bool quiet) async {
    final owner = audio;
    final id = current?['id'];
    final resume = lostAt ?? stablePosition;
    var revision = playRevision;
    bool valid() =>
        active &&
        online &&
        !interrupted &&
        !loadingAudio &&
        recoveringAudio &&
        revision == playRevision &&
        owner == _audio &&
        id == current?['id'] &&
        playbackLease != null &&
        playbackLease!.until > DateTime.now().millisecondsSinceEpoch;
    if (!podcastRecovery.armed) {
      return;
    }
    recoveringAudio = true;
    redraw();
    try {
      await Future<void>.delayed(const Duration(milliseconds: 450));
      if (!valid()) {
        return;
      }
      final missing =
          lostAt != null &&
          (quiet
              ? await windowsPodcastGap() == 3
              : await windowsOutput() == WindowsOutput.missing);
      if (!valid()) {
        return;
      }
      var reopenFailed = false;
      while (valid()) {
        final now = DateTime.now();
        final decision = podcastRecovery.check(
          now,
          state: owner.processingState,
          playing: playing,
          stalledSeconds: stalledSeconds,
          outputMissing: missing && owner.volume > 0 && volume > 0,
          reopenFailed: reopenFailed,
        );
        switch (decision) {
          case PodcastRepair.ignore:
            soundIssue = '';
            return;
          case PodcastRepair.pause:
            await owner.stop();
            if (!valid()) {
              return;
            }
            queue['position'] = resume;
            error = 'The podcast stream keeps dropping. Press Play to reconnect here.';
            return;
          case PodcastRepair.reopen:
            lastRepair = now;
        }
        // Renew the ticket and recreate the output without taking playback
        // away from another device. A user action invalidates this revision.
        revision++;
        try {
          await playAt(
            ids,
            index,
            resume,
            automatic: true,
            repair: true,
            freshEpisode: true,
          );
          if (!valid()) {
            return;
          }
          if (owner.processingState != ja.ProcessingState.idle) {
            soundIssue = '';
            return;
          }
        } catch (e) {
          if (!valid()) {
            return;
          }
          if (!(e is TimeoutException ||
              e is ja.PlayerException ||
              (e is ApiFailure && (e.network || e.code >= 500)))) {
            podcastRecovery.armed = false;
            rethrow;
          }
          // Saving progress can fail after output has already recovered.
          if (playing && owner.processingState == ja.ProcessingState.ready) {
            return;
          }
        }
        reopenFailed = true;
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    } finally {
      if (owner == _audio && active && revision == playRevision) {
        recoveringAudio = false;
        redraw();
      }
    }
  }

  // Repair only a confirmed player failure, never a system interruption,
  // a user pause or a transfer. A slow network must not restart every tick.
  Future<void> repairAudio({
    double? lostOutputAt,
    bool silentEpisode = false,
  }) async {
    final item = current;
    if (!active ||
        item == null ||
        loadingAudio ||
        recoveringAudio ||
        interrupted ||
        item['kind'] == 'station' ||
        playbackLease == null) {
      return;
    }
    if (windowsClient &&
        online &&
        item['kind'] == 'episode' &&
        playbackLease!.uri == null) {
      await repairPodcastStream(lostOutputAt, silentEpisode);
      return;
    }
    final rev = playRevision;
    final owner = audio;
    final tag = item['id'];
    final resume = lostOutputAt ?? stablePosition;
    final now = DateTime.now();
    if (lastRepair != null &&
        now.difference(lastRepair!) < const Duration(seconds: 45)) {
      if (lostOutputAt != null && !windowsClient) {
        return;
      }
      podcastRecovery.armed = false;
      await owner.pause();
      if (windowsClient &&
          active &&
          rev == playRevision &&
          lostOutputAt != null) {
        await owner.seek(Duration(milliseconds: (resume * 1000).round()));
      }
      if (active && rev == playRevision) {
        error =
            'Could not restore audio. Press Play to retry from your position.';
        queue['position'] = resume;
        redraw();
      }
      return;
    }
    lastRepair = now;
    recoveringAudio = true;
    redraw();
    try {
      await Future<void>.delayed(const Duration(milliseconds: 450));
      if (!active ||
          interrupted ||
          !recoveringAudio ||
          owner != _audio ||
          rev != playRevision ||
          tag != current?['id'] ||
          loadingAudio) {
        return;
      }
      if (playbackLease == null ||
          playbackLease!.until <= DateTime.now().millisecondsSinceEpoch) {
        return;
      }
      if (lostOutputAt != null) {
        final missing = silentEpisode
            ? await windowsPodcastGap() == 3
            : windowsClient
            ? await windowsOutput() == WindowsOutput.missing
            : !await AndroidAudioManager().isMusicActive();
        if (missing &&
            playing &&
            !interrupted &&
            !loadingAudio &&
            rev == playRevision &&
            tag == current?['id'] &&
            recoveringAudio &&
            volume > 0 &&
            audio.volume > 0 &&
            audio.processingState == ja.ProcessingState.ready) {
          if (windowsClient && online && item['kind'] == 'episode') {
            await playAt(
              ids,
              index,
              resume,
              automatic: true,
              repair: true,
              freshEpisode: true,
            );
          } else {
            await restartOutput(resume);
          }
        }
        return;
      }
      await playAt(ids, index, resume, automatic: true, repair: true);
    } finally {
      if (active && owner == _audio) {
        recoveringAudio = false;
        redraw();
      }
    }
  }

  void bindAudio() {
    _remote?.host = this;
    listeners.add(
      audio.errorStream.listen((failure) {
        if (!active ||
            loadingAudio ||
            interrupted ||
            stoppedByTimer ||
            timerExpired) {
          return;
        }
        soundIssue = playbackLease?.uri != null
            ? 'Downloaded copy could not be read. Try streaming or repair the download.'
            : failure.code == 1
            ? 'The audio decoder rejected this format. Try another quality.'
            : 'The stream stopped delivering audio. Check your connection and retry.';
        if (current?['kind'] == 'station') {
          reconnectStation();
        } else if (playing ||
            audio.processingState == ja.ProcessingState.idle) {
          unawaited(run(repairAudio));
        }
      }),
    );
    listeners.add(
      audio.playerStateStream.listen((s) {
        if (!active) {
          return;
        }
        if (!s.playing || s.processingState != ja.ProcessingState.ready) {
          outputWatch.reset();
        }
        if (s.playing && audio.playing && interrupted) {
          endInterruption();
        }
        _remote?.sync();
        verifyPlayback();
        redraw();
        if (s.processingState != ja.ProcessingState.completed) {
          completedRevision = null;
        } else if (!loadingAudio &&
            !stoppedByTimer &&
            completedRevision != playRevision) {
          completedRevision = playRevision;
          if (current?['kind'] == 'station') {
            reconnectStation();
          } else {
            unawaited(run(() => skip(1, finished: true)));
          }
        }
      }),
    );
    listeners.add(
      audio.currentIndexStream.listen((i) {
        if (!active ||
            loadingAudio ||
            i == null ||
            i == 0 ||
            i >= audio.sequence.length) {
          return;
        }
        final tag = audio.sequence[i].tag;
        if (tag == null || prepared == null) {
          return;
        }
        unawaited(run(() => gaplessNext(tag.toString())));
      }),
    );
    timer?.cancel();
    timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!active) {
        return;
      }
      seconds++;
      if (DateTime.parse(grant['expiresAt']).isBefore(DateTime.now())) {
        unawaited(lockMusic());
        return;
      }
      if (connect.remote || connect.moving) {
        if (widget.visible) {
          updates.value++;
        }
        return;
      }
      unawaited(run(tickSleep));
      if (timerStopping || timerExpired) {
        return;
      }
      if (seconds % 20 == 1 && momentEdits.isNotEmpty && online) {
        unawaited(run(syncMoments));
      }
      if (seconds % 18 == 1 &&
          active &&
          online &&
          stations.isNotEmpty &&
          !restricted) {
        unawaited(radioTick().catchError((Object _) {}));
      }
      if (playing && current?['kind'] == 'station' && position > 20) {
        airTries = 0;
      }
      if (windowsClient &&
          !trimmingPause &&
          playing &&
          !loadingAudio &&
          current?['kind'] == 'episode' &&
          preference('skipSilence')) {
        final until = speechPauseEnd(
          waveCache[_waveKey(current!)]?['pauses'] as List?,
          position,
          trim: true,
        );
        if (until != null) {
          unawaited(shortenPause(until: until).catchError((_) {}));
        }
      }
      if (seconds.isEven && playing && !loadingAudio) {
        unawaited(probeOutput());
      }
      if (sending.isNotEmpty || seconds % (devices.length > 1 ? 3 : 6) == 0) {
        unawaited(run(checkDevices));
      }
      if (seconds % 90 == 0 && online && following.isNotEmpty && !busy) {
        unawaited(run(syncAdditions));
      }
      if (online &&
          saved.isNotEmpty &&
          (seconds % 90 == 0 ||
              (seconds % 12 == 0 &&
                  playing &&
                  playbackLease?.uri != null &&
                  playbackLease!.until <=
                      DateTime.now().millisecondsSinceEpoch + 120000))) {
        unawaited(run(renewDownloads));
      }
      // A decoder can fail while the initial progress request is being
      // saved. Its error event was ignored while loadingAudio was true.
      if (windowsClient &&
          !loadingAudio &&
          !recoveringAudio &&
          podcastRecovery.armed &&
          online &&
          current?['kind'] == 'episode' &&
          playbackLease != null &&
          playbackLease!.uri == null &&
          playbackLease!.until > DateTime.now().millisecondsSinceEpoch &&
          audio.processingState == ja.ProcessingState.idle) {
        unawaited(run(repairAudio));
      }
      if (!playing || loadingAudio) {
        return;
      }
      if (audio.processingState == ja.ProcessingState.buffering) {
        if (stalledSeconds == 17) {
          soundIssue = playbackLease?.uri != null
              ? "Download stalled. Try repairing this copy."
              : "Stream stalled while waiting for audio.";
        }
        if (++stalledSeconds == 18 &&
            !interrupted &&
            current?['kind'] != 'station') {
          unawaited(run(repairAudio));
        }
      } else {
        stalledSeconds = 0;
        if (audio.processingState == ja.ProcessingState.ready) {
          stablePosition = position;
        }
      }
      elapsed++;
      if (playbackLease != null &&
          DateTime.now().millisecondsSinceEpoch >= playbackLease!.until) {
        unawaited(run(() => stopAudio(preservePosition: true)));
        show('Reconnect to renew playback access.');
        return;
      }
      if (loopA != null && loopB != null && position >= loopB!) {
        unawaited(seek(loopA!));
      }
      if (seconds % 15 == 0 && (online || current?['kind'] == 'episode')) {
        unawaited(
          run(() async {
            await progressEvent('position');
            await saveQueue();
          }),
        );
      }
      final upcoming = index + 1 < ids.length ? trackOf(ids[index + 1]) : null;
      final continuous =
          current?['kind'] == 'track' &&
          upcoming?['kind'] == 'track' &&
          _album(current!).isNotEmpty &&
          _record(current!) == _record(upcoming!);
      if (sleepEpisodes == 0 &&
          current?['kind'] == 'track' &&
          audio.currentIndex == 0 &&
          audio.sequence.length == 1 &&
          duration > 0 &&
          duration - position < 25 &&
          duration - position > 2 &&
          (prefs['crossfade'] == 0 || continuous) &&
          loopA == null &&
          queue['shuffle'] != true &&
          queue['repeat'] != 'one' &&
          index + 1 < ids.length) {
        final next = trackOf(ids[index + 1]);
        if (next != null &&
            next['kind'] == 'track' &&
            next['files']?['original'] != null) {
          unawaited(preload(next));
        }
      }
      if (!continuous &&
          sleepEpisodes == 0 &&
          !timerFading &&
          current?['kind'] == 'track' &&
          prefs['crossfade'] > 0 &&
          duration > 0 &&
          duration - position < prefs['crossfade'] &&
          index + 1 < ids.length &&
          trackOf(ids[index + 1])?['kind'] == 'track' &&
          (queue['shuffle'] != true ||
              ids.every((id) => trackOf(id)?['kind'] == 'track')) &&
          loopA == null &&
          queue['repeat'] != 'one') {
        unawaited(run(() => skip(1, finished: true, fade: true)));
      }
      // Position updates only affect the player surfaces. Avoid rebuilding and
      // sorting the entire library once per second while listening.
      if (widget.visible) {
        updates.value++;
      }
    });
  }

  Future<void> preload(Json t) async {
    if (preparing || failedPreload == (playRevision, t['id'])) {
      return;
    }
    preparing = true;
    final rev = playRevision;
    try {
      if (saved[t['id']]?['complete'] != true && !await _wifi()) {
        return;
      }
      final next = await source(t);
      if (active &&
          rev == playRevision &&
          audio.sequence.length == 1 &&
          sleepEpisodes == 0 &&
          !timerExpired &&
          !stoppedByTimer &&
          index + 1 < ids.length &&
          ids[index + 1] == t['id']) {
        prepared = next;
        await audio.addAudioSource(next.source);
      }
    } catch (_) {
      if (active && rev == playRevision) {
        failedPreload = (rev, t['id'] as String);
      }
      /* Resolve the next source again at the track boundary. */
    } finally {
      preparing = false;
    }
  }

  Future<void> gaplessNext(String id) async {
    if (loadingAudio || stoppedByTimer) {
      return;
    }
    if (timerExpired) {
      await stopForSleep();
      return;
    }
    final revision = playRevision;
    loadingAudio = true;
    error = '';
    try {
      final t = trackOf(id);
      if (t == null) {
        return;
      }
      final i = index + 1;
      if (i >= ids.length || ids[i] != id) {
        await stopAudio();
        return;
      }
      await progressEvent('finish');
      if (!active || revision != playRevision) {
        return;
      }
      await claim(t, 0, automatic: true);
      if (!active || revision != playRevision) {
        return;
      }
      queue['index'] = i;
      queue['position'] = 0;
      playbackLease = prepared?.lease;
      quality = prepared?.slot ?? 'original';
      prepared = null;
      await audio.removeAudioSourceAt(0);
      await adjust();
      await progressEvent('play');
      await saveQueue();
      _remote?.sync();
    } catch (_) {
      podcastRecovery.armed = false;
      await audio.stop();
      rethrow;
    } finally {
      loadingAudio = false;
      redraw();
    }
  }

  Future<void> saveQueue({double? checkpoint}) async {
    if (!active || !online) {
      return;
    }
    queue['entries'] = occurrences;
    if (connect.remote) {
      return connect.command('queue', payload: stateFor(queue));
    }
    queue['position'] = checkpoint ?? savedPosition;
    // Preserve gesture order even when a heartbeat is writing concurrently.
    final stamp = generation;
    final snapshot = Json.of(queue);
    final pending = queueWrite.then((_) async {
      if (active && online && stamp == generation) {
        await call('queue', {'queue': snapshot});
        final list = _ids(snapshot['ids']);
        final int idx = snapshot['index'] ?? 0;
        if (idx >= 0 && idx < list.length && stamp == generation && active) {
          final seconds = (snapshot['position'] as num?)?.floor() ?? 0;
          api.rememberActivity('music', list[idx], {
            'kind': 'Queue',
            'progress':
                '${seconds ~/ 60}:${(seconds % 60).toString().padLeft(2, '0')}',
          });
        }
      }
    });
    queueWrite = pending.catchError((Object _) {});
    await pending;
  }

  Future<void> changeQueue(
    List<String> list,
    int at, {
    List<String>? entries,
  }) async {
    if (!active || loadingAudio) {
      return;
    }
    final stamp = generation;
    final keys = occurrences;
    final nextKeys =
        entries ??
        queueOccurrences(list, ids, keys, currentIndex: index, newIndex: at);
    final changed =
        list.isEmpty ||
        list[at] != current?['id'] ||
        keys.elementAtOrNull(index) != nextKeys.elementAtOrNull(at);
    if (connect.remote) {
      if (list.isEmpty) {
        return connect.command('stop');
      }
      return connect.command(
        changed ? 'play' : 'queue',
        payload: stateFor({
          ...queue,
          'ids': list,
          'entries': nextKeys,
          'index': at,
          'position': changed ? 0 : position,
        }),
      );
    }
    if (changed) {
      await stopAudio();
    }
    if (!active || stamp != generation) {
      return;
    }
    if (audio.sequence.length > 1) {
      await audio.removeAudioSourceAt(1);
      prepared = null;
    }
    if (!active || stamp != generation) {
      return;
    }
    queue = {
      ...queue,
      'ids': list,
      'index': at,
      'position': changed ? 0 : position,
      'entries': nextKeys,
    };
    redraw();
    await saveQueue();
  }

  Future<void> progressEvent(String event, {double? preserve}) async {
    if (connect.remote || !active || current == null) {
      return;
    }
    final checkpoint = preserve ?? savedPosition,
        length = duration,
        episode = current!;
    final stamp = generation;
    if (!online) {
      return saveEpisodeCheckpoint(episode, event, checkpoint, length);
    }
    final amount = elapsed.clamp(0, 120);
    elapsed = 0;
    final id = current!['id'];
    final sentRevision = playRevision;
    try {
      final data = await call('progress', {
        'id': id,
        'event': event,
        'seconds': amount,
        'progress': {
          'position': event == 'finish' ? 0 : checkpoint,
          'duration': length,
        },
      });
      if (active &&
          stamp == generation &&
          sentRevision == playRevision &&
          data['data'] != null) {
        progress[id] = data['data'];
        if (episodeCheckpoints.remove(id) != null) {
          await persistEpisodeCheckpoints();
        }
      }
    } on ApiFailure catch (e) {
      if (e.code == 409) {
        if (!active || sentRevision != playRevision || current?['id'] != id) {
          return;
        }
        // A downloaded track may have started offline with no server claim.
        // Reclaim only a free session. Never take over another device here.
        try {
          await claim(current!, position, automatic: true);
          return;
        } on ApiFailure catch (conflict) {
          if (conflict.code != 409) {
            rethrow;
          }
          if (!active || sentRevision != playRevision || current?['id'] != id) {
            return;
          }
          recoveringAudio = false;
          podcastRecovery.armed = false;
          await audio.pause();
          rethrow;
        }
      }
      if (e.network && stamp == generation && active) {
        online = false;
        if (sentRevision == playRevision) {
          await saveEpisodeCheckpoint(episode, event, checkpoint, length);
        }
        return;
      }
      rethrow;
    }
  }

  Future<void> update(Json t, String event, Json body) async {
    final x = await call('progress', {
      'id': t['id'],
      'event': event,
      'progress': body,
    });
    if (!active) {
      return;
    }
    progress[t['id']] = x['data'];
    if (event == 'episode' && episodeCheckpoints.remove(t['id']) != null) {
      await persistEpisodeCheckpoints();
    }
    redraw();
  }

  Future<void> claim(Json t, double at, {bool automatic = false}) async {
    if (!online) {
      return;
    }
    final body = {
      'id': t['id'],
      'progress': {'position': at},
    };
    try {
      await call('claim', body);
    } on ApiFailure catch (e) {
      if (e.code != 409 || automatic || !active || !mounted) {
        rethrow;
      }
      if (!await confirm(
        context,
        'Take over playback?',
        e.reason,
        proceed: 'Take over',
      )) {
        throw const ApiFailure('Playback stayed on the other device.');
      }
      if (active) {
        await call('claim', {...body, 'confirm': true});
      }
    }
  }

  Future<void> playTracks(
    List<Json> list,
    int at, {
    double? from,
    bool daily = false,
  }) async {
    if (list.isEmpty || at < 0 || at >= list.length || loadingAudio) {
      return;
    }
    if (!playing &&
        from == null &&
        list[at]['kind'] == 'episode' &&
        list[at]['id'] == current?['id'] &&
        playbackLease != null) {
      await toggle();
      return;
    }
    fromDaily = daily;
    final t = list[at];
    await playAt(
      list.map<String>((x) => x['id']).toList(),
      at,
      from ?? (t['kind'] == 'episode' ? number(pos(t)['position']) : 0),
      contextResume: from == null && t['kind'] == 'episode',
    );
  }

  Future<void> playAt(
    List<String> list,
    int at,
    double from, {
    bool automatic = false,
    bool fade = false,
    bool handed = false,
    bool keepPaused = false,
    bool contextResume = false,
    List<String>? remoteEntries,
    String offer = '',
    bool repair = false,
    bool freshEpisode = false,
  }) async {
    if (!active ||
        loadingAudio ||
        connect.moving ||
        at < 0 ||
        at >= list.length) {
      return;
    }
    final t = trackOf(list[at]);
    if (t == null) {
      return;
    }
    final entries =
        remoteEntries ??
        queueOccurrences(
          list,
          ids,
          occurrences,
          currentIndex: index,
          newIndex: at,
        );
    if (connect.remote && !handed && !listening.joined) {
      return connect.command(
        'play',
        payload: stateFor({
          ...queue,
          'ids': list,
          'entries': entries,
          'index': at,
          'position': from,
        }),
      );
    }
    if (timerExpired) {
      await stopForSleep();
      return;
    }
    if (timerStopping || (stoppedByTimer && (automatic || repair))) {
      return;
    }
    final request = playRevision;
    final previousPoint = current?['id'] != t['id'] && resumePoint != null
        ? savedPosition
        : null;
    api.transfers.promote('music', list[at]);
    if (!repair && !contextResume) {
      resumePoint = null;
      resumeItem = null;
    }
    if (contextResume && !handed && !repair) {
      resumePoint = null;
      resumeItem = null;
      from = resumeFrom(t, from);
    }
    await restoreSpeed();
    if (!active || loadingAudio || timerStopping || request != playRevision) {
      return;
    }
    if (timerExpired) {
      await stopForSleep();
      return;
    }
    stoppedByTimer = false;
    exactResumeItem = null;
    pausedAt = null;
    api.audioStrip.value?.close();
    if (t['kind'] == 'station') {
      from = 0;
    }
    audibleEpisode = false;
    if (!repair) {
      soundIssue = '';
      recoveringAudio = false;
      podcastRecovery.armed = false;
      lastRepair = null;
    }
    final rev = ++playRevision;
    outputWatch.reset();
    endInterruption();
    loadingAudio = true;
    if (_remote?.host == this) {
      // Android 17 requires user-initiated foreground playback. Publish
      // immediately, before stream tickets, offline decryption or buffering.
      startingPlayback = rev;
      _remote!.sync();
    }
    error = '';
    redraw();
    try {
      final actual = trackOf(t['id']);
      if (actual == null || !active || rev != playRevision) {
        return;
      }
      final media = await source(actual, freshEpisode: freshEpisode);
      if (!active || rev != playRevision) {
        return;
      }
      if (playing && !automatic && current?['id'] != t['id']) {
        await progressEvent('position', preserve: previousPoint);
      }
      if (!active || rev != playRevision) {
        return;
      }
      if (timerExpired) {
        await stopForSleep();
        return;
      }
      if (keepPaused) {
        await audio.pause();
      }
      if (!active || rev != playRevision) {
        return;
      }
      if (!handed) {
        await claim(actual, from, automatic: automatic);
      }
      if (freshEpisode && active && rev == playRevision) {
        await audio.stop();
      }
      if (!active || rev != playRevision) {
        return;
      }
      if (t['kind'] == 'episode') {
        final desired = prefs['showSpeeds']?[t['parent']];
        speed = desired is num ? desired.toDouble() : 1;
      } else if (current?['kind'] == 'episode') {
        speed = 1;
      }
      bool transitioned = false;
      if (fade && playing) {
        final fadeTime = math.min(
          number(prefs['crossfade']),
          duration - position,
        );
        if (fadeTime > .15) {
          transitioned = await crossfade(
            media,
            fadeTime,
            rev,
            actual,
            list,
            at,
          );
        }
      }
      if (!active || rev != playRevision) {
        return;
      }
      if (timerExpired) {
        await stopForSleep();
        return;
      }
      queue = {
        ...queue,
        'ids': list,
        'entries': entries,
        'index': at,
        'position': from,
      };
      loopA = loopB = null;
      quality = media.slot;
      playbackLease = media.lease;
      prepared = null;
      final seekTo = Duration(milliseconds: (from * 1000).round());
      try {
        if (!transitioned) {
          await audio
              .setAudioSource(
                media.source,
                initialPosition: t['kind'] == 'station' ? null : seekTo,
              )
              .timeout(
                const Duration(seconds: 30),
                onTimeout: () {
                  if (active && rev == playRevision) {
                    unawaited(audio.stop());
                  }
                  throw const ApiFailure(
                    'The audio stream took too long to open. Try playing it again.',
                  );
                },
              );
        }
      } on ja.PlayerException {
        if (!active || rev != playRevision) {
          return;
        }
        if (t['kind'] == 'station') {
          reconnectStation();
          rethrow;
        }
        soundIssue = media.lease.uri != null
            ? 'The downloaded copy failed to decode. Trying the original stream.'
            : 'The decoder rejected this format. Trying another quality.';
        final alt = media.lease.uri != null && online
            ? await source(actual, freshEpisode: true)
            : await source(actual, fallback: true);
        if (!active || rev != playRevision) {
          return;
        }
        await audio.setAudioSource(alt.source, initialPosition: seekTo);
        quality = alt.slot;
        playbackLease = alt.lease;
      }
      if (!active || rev != playRevision) {
        return;
      }
      await adjust();
      if (!active || rev != playRevision) {
        return;
      }
      startingPlayback = null;
      if (windowsClient) {
        outputWatch.reset(start: from);
        if (!repair && t['kind'] == 'episode' && playbackLease?.uri == null) {
          podcastRecovery.start();
        }
      }
      podcastWatch.reset(start: from, clear: !repair);
      stablePosition = from;
      stalledSeconds = 0;
      if (offer.isNotEmpty) {
        await audio.setVolume(0);
        if (!active || rev != playRevision) {
          return;
        }
      }
      if (timerExpired) {
        await stopForSleep();
        return;
      }
      if (!keepPaused) {
        unawaited(
          audio.play().catchError((Object e) {
            if (active && rev == playRevision && !recoveringAudio) {
              soundIssue = api.transfers.activeFile('music', t['id']) != null
                  ? 'This recording may need the complete file. Let the download finish, then retry.'
                  : playbackLease?.uri != null
                  ? 'Cannot read this download. Repair it from Playback.'
                  : 'Audio output could not start. Check the selected sound device.';
              show(soundIssue);
            }
          }),
        );
      }
      if (offer.isNotEmpty) {
        try {
          // A player may accept play() before it has rendered anything.
          // Require real position advancement before the ownership switch.
          final anchor = audio.position;
          await audio.positionStream
              .firstWhere(
                (pos) =>
                    audio.playing &&
                    audio.processingState == ja.ProcessingState.ready &&
                    pos > anchor,
              )
              .timeout(const Duration(seconds: 8));
          if (!active || rev != playRevision || !playing || interrupted) {
            throw const ApiFailure('Transfer interrupted.');
          }
          await call('receive', {
            'id': actual['id'],
            'offer': offer,
            'event': 'playing',
          });
          if (!active || rev != playRevision) {
            return;
          }
          await adjust();
        } catch (_) {
          if (active && rev == playRevision) {
            podcastRecovery.armed = false;
            await audio.stop();
            unawaited(
              call('receive', {
                'offer': offer,
                'event': 'decline',
              }).then<void>((_) {}).catchError((Object _) {}),
            );
            show('Transfer failed. Playback stays on the original device.');
          }
          return;
        }
      }
      await progressEvent(repair ? 'position' : 'play');
      await saveQueue();
      _remote?.sync();
    } finally {
      if (startingPlayback == rev) {
        startingPlayback = null;
        if (active && _remote?.host == this) {
          _remote?.sync();
        }
      }
      if (rev == playRevision) {
        loadingAudio = false;
      }
      redraw();
    }
  }

  Future<bool> crossfade(
    _Source next,
    double seconds,
    int rev,
    Json destination,
    List<String> order,
    int at,
  ) async {
    final equalizer = ja.AndroidEqualizer(),
        enhancer = ja.AndroidLoudnessEnhancer();
    final other = createMusicPlayer(equalizer, enhancer);
    var transferred = false;
    try {
      await other.setVolume(0);
      await other.setSpeed(speed);
      await other.setAudioSource(next.source);
      if (!active || rev != playRevision || timerExpired) {
        return false;
      }
      unawaited(other.play().catchError((Object _) {}));
      final steps = math.max(1, (seconds * 20).round());
      for (int n = 1; n <= steps; n++) {
        if (!active || rev != playRevision || timerExpired) {
          return false;
        }
        await Future.wait([
          audio.setVolume(outputLevel * (1 - n / steps)),
          other.setVolume(_levelFor(destination, order, at) * n / steps),
        ]);
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      if (!active || rev != playRevision) {
        return false;
      }
      timer?.cancel();
      for (final l in listeners) {
        await l.cancel();
      }
      listeners.clear();
      final old = audio;
      _audio = other;
      eq = equalizer;
      boost = enhancer;
      transferred = true;
      bindAudio();
      await old.dispose();
      return true;
    } finally {
      if (!transferred) {
        await other.dispose();
        if (active && rev == playRevision && playing && !timerExpired) {
          await adjust();
        }
      }
    }
  }

  Future<void> adjust() async {
    final episode = current?['kind'] == 'episode';
    await audio.setSpeed(speed);
    await audio.setVolume(outputLevel);
    unawaited(normalizeUntagged());
    if (windowsClient) {
      if (online &&
          !connect.remote &&
          episode &&
          preference('skipSilence') &&
          current?['files']?['original'] != null) {
        unawaited(
          waveformFor(current!).then<void>((_) {}, onError: (Object _) {}),
        );
      }
      return;
    }
    try {
      await audio.setSkipSilenceEnabled(episode && preference('skipSilence'));
    } catch (_) {
      /* Some output paths have no silence detector. */
    }
    try {
      final voice = episode && preference('enhance');
      await boost.setEnabled(voice);
      if (voice) {
        await boost.setTargetGain(3);
      }
    } catch (_) {
      /* Enhancement remains optional. */
    }
  }

  Future<void> seek(double value) async {
    if (connect.moving) {
      return;
    }
    if (connect.remote) {
      return connect.command('seek', value: value);
    }
    if (current?['kind'] == 'station') {
      return;
    }
    pausedAt = null;
    exactResumeItem = playing ? null : current?['id'];
    resumePoint = null;
    resumeItem = null;
    final at = value.clamp(0, math.max(duration, 0)).toDouble();
    if (windowsClient && current?['kind'] == 'episode' && !loadingAudio) {
      recoveringAudio = false;
      stablePosition = at;
    }
    outputWatch.reset(start: at);
    podcastWatch.reset(start: at);
    queue['position'] = at;
    if (audio.processingState != ja.ProcessingState.idle) {
      await audio.seek(Duration(milliseconds: (at * 1000).round()));
    }
    redraw();
  }

  Future<void> toggle() async {
    if (connect.moving) {
      return;
    }
    if (connect.remote) {
      return connect.command(playing ? 'pause' : 'resume');
    }
    if (timerExpired) {
      await stopForSleep();
      return;
    }
    if (timerStopping) {
      return;
    }
    stoppedByTimer = false;
    if (recoveringAudio || interrupted) {
      await stopAudio(preservePosition: true);
      return;
    }
    if (loadingAudio || current == null) {
      return;
    }
    if (current?['kind'] == 'station' && playing) {
      await stopAudio();
      return;
    }
    if (playing) {
      podcastRecovery.armed = false;
      pausedAt = DateTime.now();
      await ramp(false);
      await audio.pause();
      await audio.setVolume(outputLevel);
      await progressEvent('position');
      await saveQueue();
    } else {
      api.audioStrip.value?.close();
      final item = current!, lease = playbackLease, owner = audio;
      final point = savedPosition;
      final at = owner.processingState == ja.ProcessingState.completed
          ? 0.0
          : (resumeItem == item['id'] && resumePoint != null) ||
                exactResumeItem == item['id'] ||
                (pausedAt == null && lease != null)
          ? position
          : resumeFrom(item, point);
      exactResumeItem = null;
      pausedAt = null;
      if (windowsClient &&
          online &&
          item['kind'] == 'episode' &&
          lease != null &&
          lease.uri == null &&
          podcastRecovery.needsFreshSource) {
        await playAt(
          ids,
          index,
          at,
          freshEpisode: true,
          repair: resumePoint != null,
        );
        return;
      }
      if (item['kind'] == 'episode' &&
          lease != null &&
          lease.until > DateTime.now().millisecondsSinceEpoch + 15000 &&
          owner.processingState == ja.ProcessingState.ready &&
          owner.sequence.elementAtOrNull(owner.currentIndex ?? 0)?.tag ==
              item['id']) {
        // Keep decoder, network buffer and server ownership separate. A
        // deliberate transfer still requires taking over before output starts.
        final rev = ++playRevision;
        loadingAudio = true;
        startingPlayback = rev;
        _remote?.sync();
        bool valid() =>
            active &&
            rev == playRevision &&
            !interrupted &&
            owner == _audio &&
            item['id'] == current?['id'] &&
            playbackLease == lease;
        try {
          await claim(item, at);
          if (!valid()) {
            return;
          }
          if (lease.until > DateTime.now().millisecondsSinceEpoch &&
              owner.processingState == ja.ProcessingState.ready) {
            if (windowsClient) {
              lastRepair = null;
              podcastRecovery.start();
            }
            if (at != position && resumePoint != null) {
              await owner.seek(Duration(milliseconds: (at * 1000).round()));
            }
            await owner.setVolume(0);
            if (!valid()) {
              return;
            }
            if (timerExpired) {
              await stopForSleep();
              return;
            }
            stablePosition = at;
            stalledSeconds = 0;
            outputWatch.reset(start: at);
            podcastWatch.reset(start: at);
            startingPlayback = null;
            soundIssue = '';
            unawaited(
              owner.play().catchError((Object e) {
                if (valid() && !loadingAudio) {
                  unawaited(run(repairAudio));
                }
              }),
            );
            loadingAudio = false;
            await ramp(true);
            return;
          }
        } finally {
          if (rev == playRevision) {
            loadingAudio = false;
            startingPlayback = null;
            if (active) {
              _remote?.sync();
              redraw();
            }
          }
        }
      }
      await playAt(ids, index, at, repair: resumePoint != null);
    }
  }

  Future<void> stopAudio({bool preservePosition = false}) async {
    if (connect.remote) {
      return connect.command('stop');
    }
    connect.withdraw();
    fromDaily = false;
    final resumeAt = preservePosition ? position : 0.0;
    podcastRecovery.armed = false;
    playbackLease = null;
    prepared = null;
    playRevision++;
    recoveringAudio = false;
    startingPlayback = restartingOutput = null;
    outputWatch.reset();
    endInterruption();
    loadingAudio = false;
    await audio.stop();
    if (active && _remote?.host == this) {
      _remote?.sync();
    }
    queue['position'] = resumeAt;
    loopA = loopB = null;
    sleep = null;
    sleepEpisodes = 0;
    timerFading = false;
    fadeScale = 1;
    if (online && active) {
      await call('stop');
      await saveQueue();
    }
    _remote?.sync();
    redraw();
  }

  Future<void> skip(
    int direction, {
    bool finished = false,
    bool fade = false,
  }) async {
    if (connect.remote) {
      return connect.command(direction > 0 ? 'next' : 'previous');
    }
    if (loadingAudio ||
        ids.isEmpty ||
        timerStopping ||
        (finished && stoppedByTimer)) {
      return;
    }
    if (timerExpired) {
      await stopForSleep();
      return;
    }
    final revision = playRevision;
    var next = index + direction;
    if (finished && queue['repeat'] == 'one') {
      next = index;
    } else if (queue['shuffle'] == true && direction > 0 && ids.length > 1) {
      final choices = [
        for (var i = 0; i < ids.length; i++)
          if (i != index &&
              (!finished ||
                  trackOf(ids[i])?['kind'] != 'episode' ||
                  progress[ids[i]]?['played'] != true))
            i,
      ]..shuffle();
      if (choices.isNotEmpty) {
        next = choices.first;
      }
    }
    if (finished) {
      await progressEvent('finish');
    }
    if (!active || revision != playRevision || timerStopping) {
      return;
    }
    if (timerExpired ||
        (direction > 0 && sleepEpisodes > 0 && --sleepEpisodes == 0)) {
      await stopForSleep(finished: finished);
      return;
    }
    if (next < 0 || next >= ids.length) {
      if (queue['repeat'] == 'all') {
        next = next % ids.length;
      } else if (direction < 0) {
        await seek(0);
        return;
      } else {
        await stopAudio();
        return;
      }
    }
    if (finished && queue['repeat'] != 'one') {
      var tries = 0;
      while (trackOf(ids[next])?['kind'] == 'episode' &&
          progress[ids[next]]?['played'] == true) {
        next++;
        if (++tries >= ids.length ||
            (next >= ids.length && queue['repeat'] != 'all')) {
          await stopAudio();
          return;
        }
        next %= ids.length;
      }
    }
    final target = trackOf(ids[next]);
    final podcast = target?['kind'] == 'episode';
    final resume = target != null && podcast && index != next
        ? number(pos(target)['position'])
        : 0.0;
    await playAt(
      ids,
      next,
      resume,
      automatic: finished,
      fade: fade && !podcast && current?['kind'] == 'track',
    );
  }

  Future<void> checkDevices() async {
    if (!active ||
        networkBusy ||
        connect.remote ||
        connect.moving ||
        listening.joined) {
      return;
    }
    networkBusy = true;
    try {
      final original = playRevision, ticket = sending;
      final result = await call('devices', {
        'relay': true,
        'offer': ticket,
        if (current != null &&
            !loadingAudio &&
            !interrupted &&
            (playing || audio.processingState == ja.ProcessingState.ready))
          'id': current!['id'],
        'confirm': seen && !playing && !loadingAudio,
        'name': windowsClient ? 'Windows' : 'Android',
      });
      if (!active || connect.remote || connect.moving) {
        return;
      }
      online = true;
      devices = rows(result['devices']);
      if (ticket.isNotEmpty &&
          sending == ticket &&
          result['offerState'] != 'pending') {
        sending = '';
        if (!devices.any(
          (d) => d['device'] != grant['device'] && d['current'] != '',
        )) {
          show('Transfer expired or was cancelled. Your queue is still here.');
        } else if (!playing) {
          show('Playing on your other device.');
        }
      }
      if (result['command'] != null &&
          original == playRevision &&
          !loadingAudio &&
          !interrupted &&
          current != null) {
        final cmd = result['command'];
        if ((cmd == 'pause' && playing) || (cmd == 'resume' && !playing)) {
          await toggle();
        }
        if (cmd == 'previous' || cmd == 'next') {
          await skip(cmd == 'next' ? 1 : -1);
        }
        if (cmd == 'forward15' || cmd == 'back15') {
          await seek(position + (cmd == 'forward15' ? 15 : -15));
        }
        return;
      }
      final here =
          (result['incoming'] as Json?) ??
          devices.where((d) => d['device'] == grant['device']).firstOrNull;
      if (!loadingAudio) {
        if (playing &&
            original == playRevision &&
            devices.any(
              (d) =>
                  d['device'] != grant['device'] &&
                  (d['current'] as String? ?? '').isNotEmpty,
            )) {
          recoveringAudio = false;
          podcastRecovery.armed = false;
          await audio.pause();
          show('Playing on another device.');
        } else if (seen &&
            !playing &&
            here != null &&
            here['current'] != '' &&
            here['handoff'] == true &&
            original == playRevision) {
          final id = here['current'] as String;
          final Json? incoming = here['queue'];
          final line = incoming == null ? [id] : _ids(incoming['ids']);
          if (line.any((v) => trackOf(v) == null)) {
            await reload();
          }
          if (!active || playing || loadingAudio || original != playRevision) {
            return;
          }
          if (trackOf(id) == null) {
            show('Transferred track unavailable.');
            return;
          }
          final before = line
              .take((incoming?['index'] as int?) ?? 0)
              .where((v) => trackOf(v) != null)
              .length;
          final valid = line.where((v) => trackOf(v) != null).toList();
          if (before >= valid.length || valid[before] != id) {
            return;
          }
          queue = {
            ...queue,
            'shuffle': incoming?['shuffle'] ?? false,
            'repeat': incoming?['repeat'] ?? 'off',
          };
          await playAt(
            valid,
            before,
            number(here['position']),
            handed: true,
            offer: here['offer'] ?? '',
          );
        }
        seen = true;
      }
      redraw();
    } on ApiFailure catch (e) {
      if (e.network) {
        online = false;
        redraw();
        return;
      }
      if (e.code == 403) {
        await lockMusic();
        return;
      }
      rethrow;
    } finally {
      networkBusy = false;
    }
  }
}
