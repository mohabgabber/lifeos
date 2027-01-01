part of 'music.dart';

// ReplayGain values refer to source samples. Never amplify beyond a
// known peak. For sources without tags, only attenuate loud speech or
// music based on the cached server waveform. Its downsampled mono RMS
// cannot establish a true peak, so it is never used to boost a signal.
double? speechPauseEnd(List? pauses, double position, {bool trim = false}) {
  if (pauses == null || !position.isFinite) return null;
  var lo = 0, hi = pauses.length;
  while (lo < hi) {
    final index = (lo + hi) ~/ 2;
    final range = pauses[index];
    if (range is! List || range.length != 2 || range.any((n) => n is! num)) {
      return null;
    }
    final start = number(range[0]), end = number(range[1]);
    if (position < start) {
      hi = index;
      continue;
    }
    if (position >= end) {
      lo = index + 1;
      continue;
    }
    if (trim && (position < start + .25 || position + .38 >= end)) return null;
    return end;
  }
  return null;
}

double musicPlaybackLevel({
  required double volume,
  required Json metadata,
  required bool continuousAlbum,
  List? envelope,
  Json? analysis,
}) {
  final tag = metadata[continuousAlbum ? 'albumGain' : 'gain'];
  var peak = number(metadata[continuousAlbum ? 'albumPeak' : 'peak']);
  final measured = analysis?['integrated'];
  var db = 0.0;
  if (tag is num && tag.isFinite) {
    db = tag.clamp(-40.0, 20.0).toDouble();
  } else if (!continuousAlbum &&
      measured is num &&
      measured.isFinite &&
      measured > -65 &&
      measured < 15) {
    // EBU R128 integrated loudness plus sample peak. Leave 2 dB additional
    // headroom for intersample peaks and transcoding differences.
    final ceiling = number(analysis?['samplePeak']);
    if (ceiling > 0 && ceiling <= 16) peak = ceiling * 1.26;
    db = (-18.0 - measured).clamp(-35.0, 10.0).toDouble();
  } else if (!continuousAlbum && envelope != null && envelope.length == 120) {
    // Undo the visual square-root compression from waveEnvelope.bins.
    // Use a high percentile of audible windows to ignore long silences.
    final audible = <double>[];
    for (final sample in envelope) {
      if (sample is! num || !sample.isFinite || sample < .08 || sample > 1) {
        continue;
      }
      final x = sample * 255 / 380;
      audible.add(x * x);
    }
    if (audible.length >= 6) {
      audible.sort();
      final rms = audible[(audible.length * .75).floor()];
      db = math.min(0.0, -18 - 20 * math.log(rms) / math.ln10);
    }
  }
  final limit = peak.isFinite && peak > 0 && peak <= 16
      ? -20 * math.log(peak) / math.ln10
      : 0.0;
  return (volume * math.pow(10, (math.min(limit, db) - 1) / 20))
      .clamp(0.0, 1.0)
      .toDouble();
}

/// Mild dialogue leveling. Ignore digital silence and background noise.
/// The active player stays bounded to its own available volume headroom.
double speechLevel(double previous, double peak, double level) {
  if (!peak.isFinite ||
      !level.isFinite ||
      peak <= .018 ||
      peak > 1 ||
      level <= 0) {
    return previous;
  }
  final observed = peak / (level * previous).clamp(.01, 1.0);
  final goal = (.55 / observed).clamp(.8, 1.32);
  final change = goal < previous ? .48 : .18;
  return (previous + (goal - previous) * change).clamp(.8, 1.32).toDouble();
}

// Only supplement an unchanged episode. A newer position from another
// output, a completed episode or a cleared history wins over offline work.
Json musicResumeOverlay(Json base, Json saved) {
  if (saved['previousAt'] != base['playedAt'] ||
      number(saved['previousPosition']) != number(base['position']) ||
      (saved['previousPlayed'] == true) != (base['played'] == true)) {
    return base;
  }
  return {
    ...base,
    'position': saved['position'],
    'played': saved['played'],
    if (saved['duration'] != null) 'duration': saved['duration'],
    if (saved['playedAt'] != null) 'playedAt': saved['playedAt'],
  };
}

extension _Listening on _MusicState {
  String get episodeStore => cacheID('${api.origin}/episode.checkpoints.v1');

  Future<void> readEpisodeCheckpoints() async {
    final stamp = generation, key = episodeStore;
    try {
      String? raw;
      await api.exclusiveStorage(() async {
        raw = await LedgerApi.storage.read(key: key);
      });
      if (!mounted ||
          stamp != generation ||
          raw == null ||
          key != episodeStore) {
        return;
      }
      final entries = jsonDecode(raw!) as Json;
      for (final e in entries.entries) {
        if (e.value is Json) {
          episodeCheckpoints[e.key] = e.value;
        }
      }
      final item = current;
      if (item != null &&
          episodeCheckpoints.containsKey(item['id']) &&
          item['kind'] == 'episode') {
        final base = progress[item['id']] ?? <String, dynamic>{};
        final local = musicResumeOverlay(base, episodeCheckpoints[item['id']]!);
        if (!identical(local, base)) {
          queue['position'] = local['position'];
        }
      }
    } catch (_) {
      /* The authorized library remains playable if storage is unavailable. */
    }
  }

  Future<void> persistEpisodeCheckpoints() async {
    final key = episodeStore;
    final data = episodeCheckpoints.isEmpty
        ? null
        : jsonEncode(episodeCheckpoints);
    final stamp = generation;
    try {
      await api.exclusiveStorage(() async {
        if (data == null) {
          await LedgerApi.storage.delete(key: key);
        } else {
          await LedgerApi.storage.write(key: key, value: data);
        }
      });
    } catch (_) {
      if (active && generation == stamp) {
        show('Could not save the episode position on this device.');
      }
    }
  }

  Future<void> saveEpisodeCheckpoint(
    Json episode,
    String event,
    double point,
    double length,
  ) async {
    if (!active || episode['kind'] != 'episode' || grant['device'] == null) {
      return;
    }
    final String id = episode['id'];
    final base = progress[id] ?? <String, dynamic>{};
    episodeCheckpoints[id] = {
      'previousAt': base['playedAt'],
      'previousPosition': base['position'],
      'previousPlayed': base['played'],
      'position': event == 'finish' ? 0 : point,
      if (length > 0) 'duration': length,
      'played': event == 'finish',
      if (prefs['history'] == true)
        'playedAt': DateTime.now().toUtc().toIso8601String(),
    };
    await persistEpisodeCheckpoints();
  }

  Future<void> stopForSleep({bool finished = false}) async {
    if (!active || timerStopping || connect.remote) {
      return;
    }
    final stamp = generation, owner = audio;
    timerStopping = true;
    stoppedByTimer = true;
    // Invalidate decoder preparation, reconnect, preload, and fades before
    // waiting for I/O. Only a new explicit playback action can rearm output.
    final revision = ++playRevision;
    loadingAudio = false;
    startingPlayback = restartingOutput = null;
    podcastRecovery.armed = false;
    recoveringAudio = false;
    fadeGeneration++;
    endInterruption();
    bool valid() =>
        active &&
        generation == stamp &&
        owner == _audio &&
        playRevision == revision;
    try {
      await owner.pause();
      if (!valid()) {
        return;
      }
      pausedAt = DateTime.now();
      if (playbackLease != null) {
        if (!finished) {
          await progressEvent('position');
        }
        if (valid()) {
          await saveQueue(checkpoint: finished ? 0.0 : null);
        }
      }
    } finally {
      if (active && stamp == generation) {
        try {
          if (valid()) {
            await setSleep(null, 0);
          }
        } finally {
          timerStopping = false;
        }
      }
    }
  }

  String get podcastKey =>
      current?['kind'] == 'episode' ? (current?['parent'] ?? '') : '';
  bool preference(String key) =>
      (prefs['podcasts']?[podcastKey]?[key] ?? prefs[key]) == true;

  double get savedPosition {
    final point = resumePoint;
    if (point == null || current?['id'] != resumeItem || connect.remote) {
      return position;
    }
    if (position >= point) {
      resumePoint = null;
      resumeItem = null;
      return position;
    }
    return point;
  }

  double resumeFrom(Json t, double at) {
    if (t['kind'] != 'episode' ||
        at <= 0 ||
        (prefs['podcasts']?[t['parent']]?['noRewind'] ?? prefs['noRewind']) ==
            true) {
      return at;
    }
    final last =
        (current?['id'] == t['id'] ? pausedAt : null) ??
        DateTime.tryParse(pos(t)['playedAt'] ?? '');
    if (last == null) {
      return at;
    }
    final rewind = contextRewind(at, DateTime.now().difference(last));
    if (rewind < .1) {
      return at;
    }
    resumePoint = at;
    resumeItem = t['id'];
    return at - rewind;
  }

  Future<void> loadListening() async {
    final stamp = generation;
    final stored = await LedgerApi.storage.read(key: cacheID('moments'));
    if (!active || generation != stamp) {
      return;
    }
    if (stored != null) {
      final pending = rows(jsonDecode(stored));
      momentEdits.insertAll(0, pending);
      for (final entry in pending) {
        applyMoment(entry);
      }
      redraw();
      await syncMoments();
    }
  }

  void applyMoment(Json edit) {
    final String id = edit['id'];
    final Json note = edit['note'];
    final x = progress.putIfAbsent(id, () => <String, dynamic>{});
    final list = rows(x['bookmarks']).toList();
    final i = list.indexWhere(
      (n) => note['id'] != null
          ? n['id'] == note['id']
          : n['id'] == null && n['at'] == note['at'],
    );
    if (i >= 0 && edit['event'] == 'delete-bookmark') {
      list.removeAt(i);
    }
    if (i >= 0 && edit['event'] == 'rename-bookmark') {
      list[i] = note;
    }
    if (i < 0 &&
        edit['event'] == 'add-bookmark' &&
        (x['deletedBookmarks'] as List?)?.contains(note['id']) != true) {
      list.add(note);
    }
    list.sort((a, b) => number(a['at']).compareTo(number(b['at'])));
    x['bookmarks'] = list;
  }

  Future<void> saveMoments() {
    final key = cacheID('moments'), payload = jsonEncode(momentEdits);
    return api.exclusiveStorage(
      () => LedgerApi.storage.write(key: key, value: payload),
    );
  }

  Future<void> syncMoments() async {
    if (!active || syncingMoments || !online || momentEdits.isEmpty) {
      return;
    }
    final stamp = generation;
    syncingMoments = true;
    try {
      while (momentEdits.isNotEmpty && active && generation == stamp) {
        final edit = momentEdits.first;
        final result = await call('progress', {
          'id': edit['id'],
          'event': edit['event'],
          'progress': {
            'bookmarks': [edit['note']],
          },
        });
        if (!active || generation != stamp) {
          return;
        }
        momentEdits.removeAt(0);
        if (result['data'] != null) {
          progress[edit['id']] = result['data'];
        }
        for (final pending in momentEdits) {
          applyMoment(pending);
        }
        await saveMoments();
        redraw();
      }
    } finally {
      syncingMoments = false;
    }
  }

  Future<void> editMoment(Json t, Json note, String event) async {
    if (!active) {
      return;
    }
    if (event == 'rename-bookmark') {
      final result = await fields(
        'Rename bookmark',
        Json.of(note),
        (f, _) => [input(f, 'text', 'Name')],
      );
      if (!active ||
          result == null ||
          (result['text'] as String? ?? '').trim().isEmpty) {
        return;
      }
      note = {...note, 'text': result['text']};
    }
    if (event != 'delete-bookmark' && utf8.encode(note['text']).length > 8000) {
      throw const ApiFailure('Use a shorter bookmark name.');
    }
    if (event == 'add-bookmark' && rows(pos(t)['bookmarks']).length >= 1000) {
      throw const ApiFailure('Remove an older bookmark to add another.');
    }
    final edit = {'id': t['id'], 'event': event, 'note': note};
    momentEdits.add(edit);
    applyMoment(edit);
    redraw();
    final stamp = generation;
    await saveMoments();
    if (active && stamp == generation) {
      await syncMoments();
    }
  }

  Future<void> quickMoment(Json t) async {
    if (t['kind'] == 'station') {
      return;
    }
    final at = position;
    final note = {'id': playbackNonce(), 'at': at, 'text': _time(at)};
    final stamp = generation;
    final pending = editMoment(t, note, 'add-bookmark');
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Row(
          children: [
            Expanded(child: Text('Saved ${_time(at)}')),
            TextButton(
              onPressed: () {
                if (active && generation == stamp) {
                  unawaited(run(() => editMoment(t, note, 'rename-bookmark')));
                }
              },
              child: const Text('Rename'),
            ),
          ],
        ),
        action: SnackBarAction(
          label: 'Undo',
          onPressed: () {
            if (active && generation == stamp) {
              unawaited(run(() => editMoment(t, note, 'delete-bookmark')));
            }
          },
        ),
      ),
    );
    await pending;
  }

  bool get timerExpired => sleep != null && !DateTime.now().isBefore(sleep!);
  String get timerText => sleep != null
      ? _time(math.max(0, sleep!.difference(DateTime.now()).inSeconds))
      : sleepEpisodes > 0
      ? (sleepEpisodes == 1 ? 'End of episode' : '$sleepEpisodes episodes')
      : 'Sleep timer';

  Future<void> setSleep(DateTime? until, int count) async {
    if (connect.remote) {
      return connect.command(
        'timer',
        value: until?.millisecondsSinceEpoch.toDouble() ?? -count.toDouble(),
      );
    }
    sleep = until;
    sleepEpisodes = count;
    fadeGeneration++;
    timerFading = false;
    fadeScale = 1;
    if (count > 0 && audio.sequence.length > 1) {
      await audio.removeAudioSourceAt(1);
      prepared = null;
    }
    if (playbackLease != null) {
      await audio.setVolume(outputLevel);
    }
    redraw();
  }

  Future<void> tickSleep() async {
    if (connect.remote ||
        timerStopping ||
        (sleep == null && sleepEpisodes == 0)) {
      return;
    }
    final left = sleep != null
        ? sleep!.difference(DateTime.now()).inMilliseconds / 1000
        : sleepEpisodes == 1 && duration > 0
        ? (duration - position) / math.max(.5, speed)
        : double.infinity;
    if (timerExpired) {
      await stopForSleep();
    } else if (playing && left <= 8) {
      timerFading = true;
      fadeScale = (left / 8).clamp(0.0, 1.0);
      await audio.setVolume(outputLevel);
    } else if (timerFading) {
      timerFading = false;
      fadeScale = 1;
      await audio.setVolume(outputLevel);
    }
  }

  Future<void> sleepMenu() async {
    final now = DateTime.now();
    String clock(DateTime t) =>
        '${TimeOfDay.fromDateTime(t).format(context)}${t.day != now.day ? ' tomorrow' : ''}';
    await sheet(
      'Sleep timer',
      (ctx) => [
        if (sleep != null || sleepEpisodes > 0)
          ListTile(
            title: Text(timerText),
            subtitle: sleep == null ? null : Text('Stops at ${clock(sleep!)}'),
            trailing: TextButton(
              onPressed: () {
                Navigator.pop(ctx);
                unawaited(setSleep(null, 0));
              },
              child: const Text('Cancel'),
            ),
            onTap: () {
              Navigator.pop(ctx);
              unawaited(
                setSleep(
                  sleep?.add(const Duration(minutes: 10)),
                  sleep == null ? math.min(100, sleepEpisodes + 1) : 0,
                ),
              );
            },
            leading: Text(sleep != null ? '+10 min' : '+1 episode'),
          ),
        for (final n in [5, 10, 15, 30, 45, 60, 90])
          ListTile(
            title: Text('$n min'),
            trailing: Text(clock(now.add(Duration(minutes: n)))),
            onTap: () {
              Navigator.pop(ctx);
              unawaited(setSleep(DateTime.now().add(Duration(minutes: n)), 0));
            },
          ),
        ListTile(
          title: const Text('At a clock time'),
          onTap: () async {
            Navigator.pop(ctx);
            final chosen = await showTimePicker(
              context: context,
              initialTime: TimeOfDay.now(),
            );
            if (chosen == null || !active || !mounted) {
              return;
            }
            final date = DateTime.now();
            var at = DateTime(
              date.year,
              date.month,
              date.day,
              chosen.hour,
              chosen.minute,
            );
            if (!at.isAfter(date)) {
              at = DateTime(
                date.year,
                date.month,
                date.day + 1,
                chosen.hour,
                chosen.minute,
              );
            }
            if (await confirm(
              context,
              'Stop at ${clock(at)}?',
              'Playback will fade before stopping.',
              proceed: 'Set timer',
            )) {
              await setSleep(at, 0);
            }
          },
        ),
        if (current?['kind'] == 'episode') ...[
          const Text(
            'The current episode counts as one. Skipping forward counts too.',
          ),
          for (final n in [1, 2, 3, 5])
            ListTile(
              title: Text(n == 1 ? 'End of this episode' : 'After $n episodes'),
              onTap: () {
                Navigator.pop(ctx);
                unawaited(setSleep(null, n));
              },
            ),
        ],
      ],
    );
  }

  String _waveKey(Json song) => "${song['id']}/${song['version']}";

  Future<Json> waveformFor(Json song) {
    final key = _waveKey(song);
    final cached = waveCache[key];
    if (cached != null) {
      return Future.value(cached);
    }
    return pendingWaves.putIfAbsent(key, () {
      final epoch = generation;
      return call('waveform', {'id': song['id']})
          .then((wave) {
            if (!active || epoch != generation) {
              return <String, dynamic>{};
            }
            final peaks = wave['peaks'];
            if (peaks is! List || peaks.length != 120) {
              return <String, dynamic>{};
            }
            if (waveCache.length >= 24) {
              waveCache.remove(waveCache.keys.first);
            }
            waveCache[key] = wave;
            return wave;
          })
          .whenComplete(() {
            if (epoch == generation) {
              pendingWaves.remove(key);
            }
          });
    });
  }

  bool _inAlbum(Json song, List order, int at) {
    if (song['kind'] != 'track' ||
        _album(song).isEmpty ||
        queue['shuffle'] == true) {
      return false;
    }
    for (final neighbor in [at - 1, at + 1]) {
      if (neighbor < 0 || neighbor >= order.length) {
        continue;
      }
      final other = trackOf(order[neighbor]);
      if (other != null &&
          other['kind'] == 'track' &&
          _record(other) == _record(song)) {
        return true;
      }
    }
    return false;
  }

  double _levelFor(Json? song, List order, int at) {
    if (song == null || !preference('normalize') || song['kind'] == 'station') {
      return volume * fadeScale;
    }
    return musicPlaybackLevel(
          volume: volume,
          metadata: song['data'],
          continuousAlbum: _inAlbum(song, order, at),
          envelope: waveCache[_waveKey(song)]?['peaks'],
          analysis: waveCache[_waveKey(song)],
        ) *
        fadeScale;
  }

  double get outputLevel {
    final song = current;
    final base = _levelFor(song, queue['ids'] ?? const [], index);
    if (!windowsClient ||
        song?['kind'] != 'episode' ||
        song?['id'] != speechTrack ||
        !preference('enhance')) {
      return base;
    }
    final ceiling = preference('normalize') ? .89 : 1.0;
    return (base * speechGain).clamp(0.0, ceiling);
  }

  Future<void> levelDialogue(double peak) async {
    if (!active ||
        !windowsClient ||
        current?['kind'] != 'episode' ||
        !preference('enhance') ||
        connect.remote ||
        connect.moving ||
        listening.joined ||
        interrupted ||
        !playing ||
        loadingAudio ||
        fadeScale != 1) {
      return;
    }
    final id = current!['id'] as String;
    if (speechTrack != id) {
      speechTrack = id;
      speechGain = 1;
    }
    final base = _levelFor(current, queue['ids'] ?? const [], index);
    final target = speechLevel(speechGain, peak, base);
    if ((target - speechGain).abs() < .01) {
      return;
    }
    final rev = playRevision, generation = fadeGeneration;
    final player = audio;
    final previous = speechGain;
    for (var step = 1; step <= 5; step++) {
      if (!active ||
          !playing ||
          connect.remote ||
          connect.moving ||
          listening.joined ||
          rev != playRevision ||
          generation != fadeGeneration ||
          _audio != player ||
          interrupted ||
          loadingAudio ||
          fadeScale != 1 ||
          !preference('enhance')) {
        return;
      }
      speechGain = previous + (target - previous) * step / 5;
      await player.setVolume(outputLevel);
      await Future<void>.delayed(const Duration(milliseconds: 30));
    }
  }

  // Only compress an already measured run of silence. A hard timeline
  // skip can erase the first syllable of a returning speaker. Short rate
  // ramps retain every decoded sample and restore the selected rate.
  Future<void> shortenPause({double? until}) async {
    if (trimmingPause) return;
    final player = audio;
    final rev = playRevision;
    final intended = speed;
    if (heldSpeed != null ||
        connect.remote ||
        connect.moving ||
        listening.joined ||
        intended < .5 ||
        intended > 2.5) {
      return;
    }
    trimmingPause = true;
    final initial = position;
    try {
      final ramp = until == null
          ? [1.10, 1.24, 1.35, 1.35, 1.24, 1.10]
          : [1.18, 1.45, 1.7, ...List.filled(26, 2.1), 1.7, 1.45, 1.18];
      for (final factor in ramp) {
        final playhead = position;
        if (until != null &&
            (playhead < initial - .05 ||
                playhead + .23 + intended * .16 >= until)) {
          break;
        }
        if (!active ||
            _audio != player ||
            !player.playing ||
            playRevision != rev ||
            speed != intended ||
            heldSpeed != null ||
            interrupted ||
            loadingAudio ||
            connect.remote ||
            connect.moving ||
            listening.joined) {
          return;
        }
        final rate = until == null
            ? factor
            : math.min(
                factor,
                1.0 + math.max(0.0, (until - playhead - .3) / intended),
              );
        await player.setSpeed(math.min(3.0, intended * rate));
        await Future<void>.delayed(const Duration(milliseconds: 72));
      }
    } finally {
      trimmingPause = false;
      if (active &&
          _audio == player &&
          rev == playRevision &&
          !connect.remote &&
          heldSpeed == null) {
        await player.setSpeed(speed);
      }
    }
  }

  Future<void> normalizeUntagged() async {
    final song = current;
    if (!active ||
        !online ||
        connect.remote ||
        song == null ||
        song['files']?['original'] == null) {
      return;
    }
    final trim =
        windowsClient && song['kind'] == 'episode' && preference('skipSilence');
    final adjust =
        preference('normalize') &&
        song['data']?['gain'] == null &&
        !_inAlbum(song, queue['ids'] ?? const [], index);
    if (!trim && !adjust) {
      return;
    }
    final key = _waveKey(song);
    if (adjustingWave == key || waveCache.containsKey(key)) {
      return;
    }
    final rev = playRevision, epoch = generation, player = _audio;
    if (player == null) {
      return;
    }
    adjustingWave = key;
    try {
      await waveformFor(song);
      if (!adjust || !preference('normalize')) return;
      final fade = fadeGeneration;
      final from = player.volume;
      for (var n = 1; n <= 8; n++) {
        await Future<void>.delayed(const Duration(milliseconds: 30));
        if (!active ||
            epoch != generation ||
            rev != playRevision ||
            player != _audio ||
            current?['id'] != song['id'] ||
            loadingAudio ||
            interrupted ||
            connect.remote ||
            fade != fadeGeneration ||
            !preference('normalize')) {
          return;
        }
        await player.setVolume(from + (outputLevel - from) * n / 8);
      }
    } catch (_) {
      // Optional. The decoder continues at the last safe level.
    } finally {
      if (epoch == generation && adjustingWave == key) {
        adjustingWave = null;
      }
    }
  }

  Future<void> ramp(bool up) async {
    final rev = ++fadeGeneration;
    final player = audio;
    for (var n = 1; n <= 4; n++) {
      if (!active ||
          rev != fadeGeneration ||
          player != _audio ||
          interrupted ||
          loadingAudio) {
        return;
      }
      await player.setVolume(outputLevel * (up ? n / 4 : 1 - n / 4));
      await Future<void>.delayed(const Duration(milliseconds: 12));
    }
  }

  Future<void> podcastOptions() async {
    final id = podcastKey;
    if (id.isEmpty || connect.remote) {
      return;
    }
    final result = await fields(
      'Listening for this show',
      {
        for (final key in ['noRewind', 'skipSilence', 'enhance', 'normalize'])
          key: preference(key),
      },
      (f, set) => [
        _switch(f, 'noRewind', 'Resume without context rewind', set),
        _switch(f, 'skipSilence', 'Trim long pauses', set),
        _switch(
          f,
          'enhance',
          windowsClient ? 'Level dialogue' : 'Enhance speech',
          set,
        ),
        _switch(f, 'normalize', 'Normalize loudness', set),
        _switch(f, 'reset', 'Reset for this show', set),
      ],
    );
    if (result == null || !active || id != podcastKey) {
      return;
    }
    final overrides = Json.of(prefs['podcasts'] ?? <String, dynamic>{});
    if (result.remove('reset') == true) {
      overrides.remove(id);
      (prefs['showSpeeds'] as Map?)?.remove(id);
      speed = 1;
    } else {
      overrides[id] = result;
    }
    prefs['podcasts'] = overrides;
    await adjust();
    await call('settings', {'options': prefs});
    redraw();
  }

  Future<void> holdSpeed() async {
    if (heldSpeed != null ||
        current == null ||
        !playing ||
        current?['kind'] == 'station') {
      return;
    }
    heldItem = current!['id'];
    heldSpeed = speed;
    if (connect.remote) {
      final session = connect.view['session'];
      holdPulse?.cancel();
      holdPulse = Timer.periodic(const Duration(seconds: 3), (timer) {
        if (!active ||
            !connect.remote ||
            heldSpeed == null ||
            session != connect.view['session']) {
          timer.cancel();
          return;
        }
        unawaited(connect.command('hold', value: 1));
      });
      return connect.command('hold', value: 1);
    }
    await audio.setSpeed(2);
  }

  Future<void> restoreSpeed() async {
    final value = heldSpeed;
    holdPulse?.cancel();
    holdLimit?.cancel();
    heldSpeed = null;
    if (value == null || heldItem != current?['id']) {
      return;
    }
    if (connect.remote) {
      return connect.command('hold', value: 0);
    }
    await audio.setSpeed(value);
  }

  void jumpBy(int delta) {
    jumpReset?.cancel();
    final same = jumpItem == current?['id'];
    final total = same ? musicJump.value : 0;
    final at = (same ? jumpTarget : null) ?? position;
    final target = (at + delta).clamp(0.0, duration > 0 ? duration : 864000.0);
    jumpItem = current?['id'];
    jumpTarget = target;
    musicJump.value = total.sign == delta.sign ? total + delta : delta;
    jumpReset = Timer(const Duration(milliseconds: 900), () {
      jumpTarget = null;
      jumpItem = null;
      if (mounted) {
        musicJump.value = 0;
      }
    });
    unawaited(run(() => seek(target)));
  }

  Widget artGestures(Widget art) => Focus(
    onFocusChange: (focused) {
      if (!focused) {
        unawaited(restoreSpeed());
      }
    },
    child: Stack(
      alignment: Alignment.center,
      children: [
        art,
        Positioned.fill(
          child: Row(
            children: [
              for (final delta in [
                -number(prefs['back']).round(),
                number(prefs['forward']).round(),
              ])
                Expanded(
                  child: Semantics(
                    label: 'Skip $delta seconds. Hold for double speed.',
                    button: true,
                    onTap: () => jumpBy(delta),
                    child: GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onDoubleTap: () => jumpBy(delta),
                      onLongPressStart: (_) => unawaited(holdSpeed()),
                      onLongPressEnd: (_) => unawaited(restoreSpeed()),
                      onLongPressCancel: () => unawaited(restoreSpeed()),
                    ),
                  ),
                ),
            ],
          ),
        ),
        IgnorePointer(
          child: ValueListenableBuilder<int>(
            valueListenable: musicJump,
            builder: (_, v, _) => v == 0
                ? const SizedBox.shrink()
                : Chip(label: Text('${v > 0 ? '+' : ''}$v s')),
          ),
        ),
      ],
    ),
  );
}
