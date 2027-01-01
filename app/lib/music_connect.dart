part of 'music.dart';

extension _MusicConnect on _MusicState {
  List<String> get occurrences {
    final saved = _ids(queue['entries']);
    if (saved.length == ids.length && saved.toSet().length == saved.length) {
      return saved;
    }
    final fresh = queueOccurrences(ids, [], []);
    queue['entries'] = fresh;
    return fresh;
  }

  Json stateFor(Json q) => {
    'queue': q,
    'duration': duration,
    'speed': heldSpeed ?? speed,
    'volume': volume,
    'playing': playing,
    'live': current?['kind'] == 'station',
    'deadline': sleep?.millisecondsSinceEpoch ?? 0,
    'episodes': sleepEpisodes,
  };

  MediaConnect createMusicConnect() => MediaConnect(
    app: 'music',
    events: api,
    label: windowsClient ? 'Windows PC' : 'Android phone',
    send: (body) => call('devices', {'connect': body}),
    enabled: () => active && online && !listening.joined,
    sample: () =>
        playbackLease == null || current == null || loadingAudio || interrupted
        ? null
        : stateFor({...queue, 'entries': occurrences, 'position': position}),
    changed: reflectMusic,
    apply: applyMusic,
    prepare: stageMusic,
    release: () async {
      await restoreSpeed();
      releasedRevision = playRevision;
      restartOnFailure = audio.playing;
      await audio.pause();
    },
    resume: () async {
      if (restartOnFailure &&
          active &&
          !timerExpired &&
          !stoppedByTimer &&
          !interrupted &&
          releasedRevision == playRevision &&
          playbackLease != null &&
          playbackLease!.until > DateTime.now().millisecondsSinceEpoch) {
        unawaited(
          audio.play().catchError((Object _) {
            if (active) {
              show(
                'The original output could not resume. Press Play to retry.',
              );
            }
          }),
        );
      }
      restartOnFailure = false;
    },
    align: (snapshot) async {
      final player = stagedAudio;
      if (player == null || stagedSource == null || !active) {
        throw StateError('Player closed');
      }
      if (snapshot['live'] != true) {
        await player.seek(
          Duration(
            milliseconds: (number(snapshot['queue']['position']) * 1000)
                .round(),
          ),
        );
      }
      await player.setSpeed(number(snapshot['speed']));
      if (!active ||
          player != stagedAudio ||
          player.processingState != ja.ProcessingState.ready) {
        throw StateError('Audio unavailable');
      }
    },
    commit: acceptMusic,
    offerRetry: (reason, retry) {
      if (mounted && widget.visible && connect.enabled()) {
        notice(context, reason, retry: retry);
      }
    },
    stopAfterFailure: (snapshot) async {
      final player = _audio;
      final Json q = snapshot['queue'];
      bool currentOutput() =>
          player == _audio &&
          active &&
          !loadingAudio &&
          playRevision == acceptedRevision &&
          current?['id'] == q['ids'][q['index']];
      if (player == null || !currentOutput()) {
        return false;
      }
      await player.stop();
      if (!currentOutput() || player.playing) {
        return false;
      }
      // Invalidate late continuations from the adopted player before the
      // server is allowed to re-authorize the original device.
      acceptedRevision = -1;
      return true;
    },
    discard: discardMusic,
    message: show,
  );

  void clearConnect() {
    connect.clear();
    beforeAccepted = null;
    parkedQueue = null;
    parkedRevision = '';
    waveCache.clear();
    pendingWaves.clear();
    adjustingWave = null;
    artworkTones.clear();
    sampleArt.clear();
    artRevisions.clear();
    jumpReset?.cancel();
    holdLimit?.cancel();
    holdPulse?.cancel();
    jumpTarget = null;
    jumpItem = null;
    momentEdits.clear();
    episodeCheckpoints.clear();
    exactResumeItem = null;
    completedRevision = null;
    stoppedByTimer = false;
    timerStopping = false;
    heldSpeed = null;
    speechTrack = null;
    speechGain = 1;
    fadeGeneration++;
    fadeScale = 1;
    sleep = pausedAt = null;
    sleepEpisodes = 0;
    resumePoint = null;
    resumeItem = null;
    timerFading = false;
  }

  void reflectMusic() {
    if (!active) {
      return;
    }
    if (beforeAccepted != null && !connect.moving) {
      if (!connect.remote &&
          connect.view['owner'] == connect.view['device'] &&
          acceptedRevision == playRevision &&
          playbackLease != null) {
        beforeAccepted = null;
        unawaited(run(saveQueue));
      }
    }
    if (connect.remote) {
      final data = connect.state!;
      final revision =
          "${connect.view['session']}/${connect.view['queueRevision']}";
      if (parkedRevision != revision || parkedQueue == null) {
        if (parkedQueue == null) {
          if (beforeAccepted == null) {
            localSpeed = speed;
          }
          parkedQueue = beforeAccepted ?? queue;
          beforeAccepted = null;
          if (playbackLease != null) {
            playRevision++;
            playbackLease = null;
            prepared = null;
            loadingAudio = false;
            unawaited(audio.stop());
          }
          sleep = null;
          sleepEpisodes = 0;
        }
        if (parkedRevision.split('/').first != connect.view['session']) {
          holdPulse?.cancel();
          heldSpeed = null;
        }
        parkedRevision = revision;
        queue = Json.of(data['queue']);
        if (current == null) {
          unawaited(run(resolveMusicQueue));
        }
        redraw();
      }
      speed = number(data['speed']);
      sleep = data['deadline'] == 0
          ? null
          : DateTime.fromMillisecondsSinceEpoch(data['deadline']);
      sleepEpisodes = data['episodes'];
      if (api.musicStrip.value?.playing != playing &&
          !this.protected &&
          current != null) {
        redraw();
      } else {
        updates.value++;
      }
    } else if (parkedQueue != null) {
      holdPulse?.cancel();
      heldSpeed = null;
      queue = parkedQueue!;
      speed = localSpeed;
      sleep = null;
      sleepEpisodes = 0;
      parkedQueue = null;
      parkedRevision = '';
      redraw();
    } else {
      updates.value++;
    }
  }

  Future<void> resolveMusicQueue() async {
    final line = ids;
    if (!line.any((id) => trackOf(id) == null)) {
      return;
    }
    final rev = generation;
    final response = await call('library', {'ids': line, 'event': 'resolve'});
    if (!active || generation != rev) {
      return;
    }
    for (final t in rows(response['items'])) {
      _tracksById[t['id']] = t;
    }
    redraw();
  }

  Future<void> applyMusic(Json command) async {
    final value = number(command['value']);
    switch (command['action']) {
      case 'pause':
      case 'resume':
        if (playing != (command['action'] == 'resume')) {
          await toggle();
        }
      case 'stop':
        await stopAudio(preservePosition: true);
      case 'seek':
        await seek(value);
      case 'previous':
        await skip(-1);
      case 'next':
        await skip(1);
      case 'volume':
        volume = value.clamp(0.0, 1.0);
        await adjust();
      case 'hold':
        holdLimit?.cancel();
        if (value == 1) {
          await holdSpeed();
          holdLimit = Timer(const Duration(seconds: 6), () {
            if (active && !connect.remote) {
              unawaited(run(restoreSpeed));
            }
          });
        } else {
          await restoreSpeed();
        }
      case 'speed':
        await restoreSpeed();
        speed = value.clamp(.5, 3.0);
        await audio.setSpeed(speed);
      case 'timer':
        await setSleep(
          value > 0 ? DateTime.fromMillisecondsSinceEpoch(value.round()) : null,
          value < 0 ? -value.round() : 0,
        );
      case 'play':
      case 'queue':
        final Json next = command['state']['queue'];
        final list = _ids(next['ids']);
        final previous = queue;
        queue = Json.of(next);
        try {
          await resolveMusicQueue();
          if (list.any((id) => trackOf(id) == null)) {
            throw StateError('Unavailable recording');
          }
          if (command['action'] == 'play') {
            queue = previous;
            await playAt(
              list,
              next['index'],
              number(next['position']),
              remoteEntries: _ids(next['entries']),
            );
          } else {
            queue = previous;
            queue['repeat'] = next['repeat'];
            queue['shuffle'] = next['shuffle'];
            await changeQueue(
              list,
              next['index'],
              entries: _ids(next['entries']),
            );
          }
        } catch (_) {
          queue = previous;
          rethrow;
        }
    }
    redraw();
  }

  Future<void> discardMusic() async {
    final player = stagedAudio;
    stagedAudio = null;
    stagedEq = null;
    stagedBoost = null;
    stagedSource = null;
    await player?.dispose();
  }

  Future<void> stageMusic(Json state) async {
    if (audio.playing || loadingAudio) {
      throw StateError('Player busy');
    }
    final id = state['queue']['ids'][state['queue']['index']] as String;
    final stamp = generation;
    await discardMusic();
    final revoke = generation;
    final queueIds = (state['queue']['ids'] as List).cast<String>();
    if (queueIds.any((key) => trackOf(key) == null)) {
      final data = await call('library', {'ids': queueIds, 'event': 'resolve'});
      if (!active || revoke != generation) {
        throw StateError('Player closed');
      }
      for (final record in rows(data['items'])) {
        _tracksById[record['id']] = record;
      }
    }
    if (queueIds.any((key) => trackOf(key) == null)) {
      throw StateError('Queue unavailable');
    }
    final t = trackOf(id);
    if (t == null || !active || stamp != generation) {
      throw StateError('Unavailable recording');
    }
    final player = createMusicPlayer(
      stagedEq = ja.AndroidEqualizer(),
      stagedBoost = ja.AndroidLoudnessEnhancer(),
    );
    stagedAudio = player;
    final media = await source(t);
    if (!active || stagedAudio != player || generation != stamp) {
      throw StateError('Player closed');
    }
    stagedSource = media;
    await player.setVolume(0);
    await player.setSpeed(number(state['speed']));
    await player.setAudioSource(
      media.source,
      initialPosition: state['live'] == true
          ? null
          : Duration(
              milliseconds: (number(state['queue']['position']) * 1000).round(),
            ),
    );
    if (!active || stagedAudio != player) {
      throw StateError('Player closed');
    }
    if (state['playing'] == true) {
      final before = player.position;
      unawaited(player.play().catchError((Object _) {}));
      await player.positionStream
          .firstWhere(
            (p) =>
                p > before &&
                player.processingState == ja.ProcessingState.ready,
          )
          .timeout(const Duration(seconds: 5));
      await player.pause();
    }
  }

  Future<void> acceptMusic(Json state) async {
    final player = stagedAudio, media = stagedSource;
    if (!active || player == null || media == null) {
      return;
    }
    final stamp = generation;
    final previous = audio;
    for (final watcher in listeners) {
      await watcher.cancel();
    }
    listeners.clear();
    if (!active || generation != stamp || stagedAudio != player) {
      return;
    }
    acceptedRevision = ++playRevision;
    _audio = player;
    stagedAudio = null;
    eq = stagedEq!;
    boost = stagedBoost!;
    stagedSource = null;
    beforeAccepted = parkedQueue ?? queue;
    parkedQueue = null;
    parkedRevision = '';
    holdPulse?.cancel();
    heldSpeed = null;
    resumeItem = null;
    resumePoint = null;
    queue = Json.of(state['queue']);
    speed = number(state['speed']);
    quality = media.slot;
    playbackLease = media.lease;
    prepared = null;
    stoppedByTimer = false;
    exactResumeItem = null;
    completedRevision = null;
    sleep = state['deadline'] == 0
        ? null
        : DateTime.fromMillisecondsSinceEpoch(state['deadline']);
    sleepEpisodes = state['episodes'];
    await previous.dispose();
    if (!active ||
        stamp != generation ||
        _audio != player ||
        playRevision != acceptedRevision) {
      return;
    }
    bindAudio();
    await adjust();
    if (state['playing'] == true &&
        !timerExpired &&
        active &&
        stamp == generation &&
        player == _audio &&
        playRevision == acceptedRevision) {
      unawaited(
        player.play().catchError((Object _) {
          if (active && !connect.moving) {
            show('Press play to resume here.');
          }
        }),
      );
    }
    redraw();
  }

  Widget destination() => Row(
    children: [
      Expanded(
        child: TextButton.icon(
          icon: const Icon(Icons.devices, size: 18),
          onPressed: () => run(handoff),
          label: Text(
            connect.reconnecting
                ? 'Reconnecting…'
                : "${playing ? 'Playing' : 'Paused'} on ${connect.view['label']}",
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ),
      if (connect.remote)
        TextButton(
          onPressed: () =>
              connect.command('move', target: connect.view['device']),
          child: const Text('Play here'),
        ),
    ],
  );
}
