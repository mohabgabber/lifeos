part of 'music.dart';

typedef _Source = ({
  ja.AudioSource source,
  MusicPlaybackLease lease,
  String slot,
});

/// Keeps the decoder's existing URI while the same authorized file is open.
class MusicPlaybackLease {
  MusicPlaybackLease(this._until, {this.uri, this.file});
  int _until;
  final String? uri, file;
  int get until => _until;

  Future<void> renew(Json grant, {required int now}) async {
    final next = grant['until'];
    if (uri == null ||
        file == null ||
        file != grant['id'] ||
        grant['app'] != 'music' ||
        next is! int ||
        now >= _until ||
        next <= _until ||
        next > now + 1805000) {
      return;
    }
    if (windowsClient && uri == 'offline-music') {
      _until = next;
      return;
    }
    final ok = await _bridge.invokeMethod<bool>('renewMusic', {
      ...grant,
      'uri': uri,
    });
    if (ok == true && next > _until) {
      _until = next;
    }
  }
}

typedef MusicDownload = ({String item, String file, String slot, int size});

Iterable<MusicDownload> _audioFiles(Iterable<Json> tracks) sync* {
  for (final t in tracks) {
    if (t['files']?['original'] == null) {
      continue;
    }
    for (final slot in const ['original', '64', '128', '256', '320']) {
      final f = t['files'][slot];
      if (f?['id'] is String && f['size'] is int && f['size'] > 0) {
        yield (
          item: t['id'] as String,
          file: f['id'] as String,
          slot: slot,
          size: f['size'] as int,
        );
      }
    }
  }
}

// Queue storage contains file IDs only. A new encode or a loss of access
// must not silently substitute a different recording on resume.
Map<String, MusicDownload> musicDownloadPlan(
  Iterable<Json> tracks,
  Iterable<String> order,
  Map<String, Json> saved,
) {
  final choices = {for (final job in _audioFiles(tracks)) job.file: job};
  final plan = <String, MusicDownload>{};
  final feedItems = {
    for (final t in tracks)
      if (t['kind'] == 'episode') t['id'] as String,
  };
  for (final id in order) {
    // The import placeholder binds to an episode. Once a file exists the
    // exact revision replaces this entry before any local bytes are written.
    if (id.startsWith('episode/')) {
      final item = id.substring(8);
      if (feedItems.contains(item)) {
        plan.putIfAbsent(
          item,
          () => (item: item, file: id, slot: 'pending', size: 0),
        );
      }
      continue;
    }
    final job = choices[id];
    if (job == null || plan.containsKey(job.item)) {
      continue;
    }
    final copy = saved[job.item];
    if (copy?['file'] == id && copy?['complete'] == true) {
      continue;
    }
    plan[job.item] = job;
  }
  return plan;
}

Future<Map<String, int>> _musicCopies(Map<String, int> sizes) async =>
    windowsClient
    ? (await windowsMusicStore()).copies(sizes)
    : await _bridge.invokeMapMethod<String, int>('musicDownloads', {
            'tracks': sizes,
          }) ??
          {};

const _part = 1048576;
Future<bool> _wifi() async {
  final networks = await Connectivity().checkConnectivity();
  return networks.contains(ConnectivityResult.wifi) ||
      networks.contains(ConnectivityResult.ethernet);
}

String _quality(Json t, String requested, bool wifi) {
  final target = requested == 'auto' ? (wifi ? 'original' : '128') : requested;
  final rate = int.tryParse(target);
  if (rate == null ||
      t['data']['lossless'] != true && number(t['data']['bitrate']) <= rate) {
    return 'original';
  }
  return ['320', '256', '128', '64']
          .where((k) => int.parse(k) <= rate && t['files']?[k] != null)
          .firstOrNull ??
      'original';
}

Stream<Uint8List> _parts(PlatformFile file) => appFileParts(file);
Stream<Uint8List> appFileParts(PlatformFile file) async* {
  var data = BytesBuilder(copy: false);
  await for (final piece in file.readAsByteStream()) {
    int at = 0;
    while (at < piece.length) {
      final end = math.min(piece.length, at + _part - data.length);
      data.add(Uint8List.sublistView(piece, at, end));
      at = end;
      if (data.length == _part) {
        yield data.takeBytes();
        data = BytesBuilder(copy: false);
      }
    }
  }
  if (data.length > 0) {
    yield data.takeBytes();
  }
}

extension _MusicStorage on _MusicState {
  String cacheID(String file) =>
      sha256.convert(utf8.encode("music/${grant['device']}/$file")).toString();
  Future<void> upload({String? artwork, List<PlatformFile>? dropped}) async {
    if (!active || busy) {
      return;
    }
    busy = true;
    redraw();
    final stamp = generation;
    try {
      final files =
          dropped ??
          await FilePicker.pickFiles(
            type: FileType.custom,
            allowedExtensions: artwork == null
                ? ['flac', 'mp3', 'wav', 'ogg', 'opus', 'aac', 'm4a']
                : ['png', 'jpg', 'jpeg', 'webp'],
          );
      if (!active || generation != stamp) {
        return;
      }
      final failed = <String>[];
      final selected = files.take(artwork == null ? files.length : 1);
      for (final (index, file) in selected.indexed) {
        try {
          final size = await file.length();
          if (size == null ||
              size < 1 ||
              size > (artwork == null ? 1 << 30 : 4 << 20)) {
            throw const ApiFailure('Check file size.');
          }
          Json? start;
          int offset = 0;
          await for (final chunk in _parts(file)) {
            if (!active || generation != stamp) {
              return;
            }
            final digest = sha256.convert(chunk).toString();
            start ??= await call('begin', {
              'slot': artwork == null ? 'original' : 'art',
              'id': ?artwork,
              'name': file.name,
              'size': size,
              'fingerprint': sha256
                  .convert(utf8.encode("$digest/${file.name}/$size"))
                  .toString(),
            });
            if (offset >= start['received']) {
              final reply = await api.musicPart(start['id'], offset, chunk);
              if (reply['sha256'] != digest ||
                  reply['received'] != offset + chunk.length) {
                throw const ApiFailure('Upload verification failed.');
              }
            }
            offset += chunk.length;
            transfer =
                "${index + 1}/${selected.length} · ${file.name} · ${_size(offset)} / ${_size(size)}";
            redraw();
          }
          if (!active || generation != stamp || start == null) {
            return;
          }
          final result = await call('finish', {'id': start['id']});
          if (!active) {
            return;
          }
          if (!mounted) {
            return;
          }
          if (result['duplicate'] != null) {
            final keep =
                selected.length == 1 &&
                await confirm(
                  context,
                  'Duplicate recording',
                  'Keep another copy?',
                  proceed: 'Keep copy',
                );
            if (!active) {
              return;
            }
            await call(keep ? 'finish' : 'cancel', {
              'id': start['id'],
              'confirm': true,
            });
          }
        } catch (_) {
          if (selected.length == 1) {
            rethrow;
          }
          failed.add(file.name);
        }
      }
      if (failed.isNotEmpty) {
        throw ApiFailure(
          '${failed.length} uploads need attention · ${failed.take(3).join(", ")}',
        );
      }
    } finally {
      busy = false;
      transfer = '';
      redraw();
      if (active && stamp == generation) {
        await reload();
      }
    }
  }

  Future<Json> permission(Json t, String slot, {int margin = 15000}) async {
    final stamp = generation;
    final file = t['files'][slot]['id'];
    final old = leases[file];
    if (old != null &&
        old['until'] >
            DateTime.now().millisecondsSinceEpoch + (online ? margin : 0)) {
      return old;
    }
    final ticket = await call('stream', {
      'id': t['id'],
      'slot': slot,
      'offline': true,
    });
    if (!active || stamp != generation || ticket['file'] != file) {
      throw const ApiFailure('Download access expired.');
    }
    final until = DateTime.parse(ticket['expiresAt']).millisecondsSinceEpoch;
    final latest = leases[file];
    if (latest != null && latest['until'] >= until) {
      return latest;
    }
    return leases[file] = {
      'id': cacheID(file),
      'app': 'music',
      'key': ticket['key'],
      if (ticket['verification'] != null)
        'verification': ticket['verification'],
      'mime': ticket['mime'],
      'path': ticket['path'],
      'size': ticket['size'],
      'until': until,
    };
  }

  Future<void> rememberAudio() async {
    if (!active || grant['pinEnabled'] == true || !online) {
      return;
    }
    final ids = {
      for (final entry in saved.entries)
        if (entry.value['complete'] == true) entry.key,
    };
    await api.saveShelf('music', grant, {
      'items': [
        for (final x in items)
          if (ids.contains(x['id']) ||
              x['kind'] == 'settings' ||
              x['kind'] == 'progress' && ids.contains(x['parent']))
            x,
      ],
      'used': used,
      'leases': [
        for (final id in ids)
          if (leases[saved[id]?['file']] case final Json lease)
            {...(Json.of(lease)..remove('path')), 'file': saved[id]!['file']},
      ],
    });
  }

  Future<void> renewDownloads() async {
    if (renewingFiles || !active || !online) {
      return;
    }
    final stamp = generation;
    renewingFiles = true;
    bool renewed = false;
    try {
      // Playback goes first, even when a large library is being restored.
      final ordered = <String>{
        if (current != null) current!['id'],
        ...saved.keys,
      };
      for (final id in ordered) {
        if (!active || !online || stamp != generation) {
          return;
        }
        final local = saved[id], item = trackOf(id);
        if (item == null ||
            local == null ||
            local['complete'] != true ||
            item['files']?[local['slot']]?['id'] != local['file']) {
          continue;
        }
        final now = DateTime.now().millisecondsSinceEpoch;
        final previous = leases[local['file']];
        final playingFile = id == current?['id'] ? playbackLease : null;
        if ((previous?['until'] ?? 0) > now + 120000 &&
            (playingFile == null ||
                playingFile.file == null ||
                playingFile.until > now + 120000)) {
          continue;
        }
        try {
          final ticket = await permission(item, local['slot'], margin: 120000);
          if (!active || stamp != generation || !identical(local, saved[id])) {
            continue;
          }
          renewed = true;
          await playingFile?.renew(
            ticket,
            now: DateTime.now().millisecondsSinceEpoch,
          );
          await prepared?.lease.renew(
            ticket,
            now: DateTime.now().millisecondsSinceEpoch,
          );
        } on ApiFailure catch (e) {
          if (e.code == 401 || e.code == 403 || e.code == 423) {
            rethrow;
          }
          if (e.network) {
            return;
          }
        } on PlatformException {
          // A discarded decoder cannot be renewed. Its old deadline still applies.
        }
      }
    } finally {
      renewingFiles = false;
      if (renewed && active && stamp == generation) {
        unawaited(rememberAudio());
      }
    }
  }

  Future<void> resolveDownloadedEpisodes(
    Iterable<String> itemsToLoad,
    int stamp,
  ) async {
    final ids = itemsToLoad.toSet().toList();
    for (var offset = 0; offset < ids.length; offset += 200) {
      if (!active || generation != stamp) {
        return;
      }
      final data = await call('library', {
        'event': 'resolve',
        'ids': ids.skip(offset).take(200).toList(),
      });
      if (!active || generation != stamp) {
        return;
      }
      for (final row in rows(data['items'])) {
        final id = row['id'] as String;
        if (row['kind'] != 'episode') {
          continue;
        }
        final prior = _tracksById[id];
        if (prior == null) {
          tracks.add(row);
          items.add(row);
          _tracksById[id] = row;
        } else {
          prior.addAll(row);
        }
        openedEpisodes.add(id);
      }
    }
  }

  Future<void> restoreDownloads(int stamp) async {
    restoringDownloads = true;
    bool valid() => active && stamp == generation;
    try {
      final pending = await LedgerApi.storage.read(key: cacheID('downloads'));
      if (!valid()) {
        return;
      }
      final order = pending == null ? <String>[] : _ids(jsonDecode(pending));
      await selections.restore(
        cacheID('offline.selections'),
        saved.keys.toSet(),
      );
      if (!valid()) {
        return;
      }
      if (online) {
        final wanted = {
          ...selections.direct,
          ...selections.members.values.expand((v) => v),
          for (final file in order)
            if (file.startsWith('episode/')) file.substring(8),
        }..removeWhere(_tracksById.containsKey);
        await resolveDownloadedEpisodes(wanted, stamp);
        if (!valid()) {
          return;
        }
      }
      final batch = <String, MusicDownload>{};
      Future<void> readBatch() async {
        final result = await _musicCopies({
          for (final e in batch.entries) e.key: e.value.size,
        });
        if (!valid()) {
          return;
        }
        for (final e in result.entries) {
          final job = batch[e.key];
          if (job == null ||
              trackOf(job.item)?['files']?[job.slot]?['id'] != job.file) {
            continue;
          }
          saved[job.item] = {
            'file': job.file,
            'slot': job.slot,
            'size': job.size,
            'received': e.value,
            'complete': e.value == job.size,
          };
        }
        batch.clear();
      }

      for (final job in _audioFiles(tracks)) {
        batch[cacheID(job.file)] = job;
        if (batch.length == 128) {
          await readBatch();
          if (!valid()) {
            return;
          }
        }
      }
      if (batch.isNotEmpty) {
        await readBatch();
      }
      if (!valid()) {
        return;
      }
      selections.direct.addAll(
        saved.keys.where((id) => !selections.claimed(id)),
      );
      final data = await LedgerApi.storage.read(key: cacheID('sync'));
      if (!valid()) {
        return;
      }
      if (data != null) {
        following.addAll(_ids(jsonDecode(data)));
      }
      final skips = await LedgerApi.storage.read(key: cacheID('excluded'));
      if (!valid()) {
        return;
      }
      if (skips != null) {
        excludedDownloads.addAll(_ids(jsonDecode(skips)));
      }
      if (pending != null) {
        downloadQueue = musicDownloadPlan(tracks, order, saved);
      }
      if (online && !expandingLibrary) {
        api.transfers.reconcileSaved('music', downloadQueue.keys.toSet());
      }
    } finally {
      if (valid()) {
        restoringDownloads = false;
        redraw();
      }
    }
    if (valid()) {
      unawaited(run(renewDownloads));
      final state = await LedgerApi.storage.read(
        key: cacheID('automatic.resume'),
      );
      if (valid() &&
          downloadQueue.isNotEmpty &&
          online &&
          state == 'active' &&
          !api.transfers.ownerPaused('music')) {
        await resumeDownloads();
      }
      if (valid()) {
        await syncAdditions();
      }
    }
  }

  Future<void> saveDownloadQueue() async {
    final key = cacheID('downloads');
    final resume = cacheID('automatic.resume');
    final state = pauseRequested || downloadQueue.isEmpty ? 'paused' : 'active';
    final files = downloadQueue.values.map((job) => job.file).toList();
    await api.exclusiveStorage(() async {
      if (files.isEmpty) {
        await LedgerApi.storage.delete(key: key);
      } else {
        await LedgerApi.storage.write(key: key, value: jsonEncode(files));
      }
      await LedgerApi.storage.write(key: resume, value: state);
    });
  }

  Future<void> clearDownloadQueue() async {
    if (busy || !active) {
      return;
    }
    if (!await confirm(
      context,
      'Clear download queue?',
      'Finished tracks and partial copies stay on this device.',
    )) {
      return;
    }
    if (busy || !active) {
      return;
    }
    downloadQueue.clear();
    api.transfers.reconcileSaved('music', <String>{});
    redraw();
    await saveDownloadQueue();
  }

  String get offlineGroup => activeShow.isEmpty ? syncName : 'show/$activeShow';

  Future<List<Json>> _showEpisodes(String show) async {
    final stamp = generation, result = <Json>[], seen = <String>{};
    String cursor = '';
    do {
      if (!seen.add(cursor)) {
        throw const ApiFailure('Refresh the podcast list.');
      }
      final data = await call('episodes', {'id': show, 'cursor': cursor});
      if (!active || stamp != generation) {
        return [];
      }
      if (data['progress'] is Map) {
        progress.addAll((data['progress'] as Map).cast<String, Json>());
      }
      for (final x in rows(data['items'])) {
        final String id = x['id'];
        if (!_tracksById.containsKey(id)) {
          tracks.add(x);
          items.add(x);
        }
        openedEpisodes.add(id);
        _tracksById[id] = x;
        result.add(x);
      }
      cursor = data['nextCursor'] ?? '';
    } while (cursor.isNotEmpty);
    return result;
  }

  Future<void> saveSelection(List<Json> list, {bool keep = false}) async {
    final key = offlineGroup, stamp = generation;
    if (key.isEmpty) {
      return download(list);
    }
    if (restoringDownloads || busy) {
      throw const ApiFailure('Finish the active download first.');
    }
    if (key.startsWith('show/')) {
      list = await _showEpisodes(key.substring(5));
    }
    if (!active || stamp != generation) {
      return;
    }
    selections.select(key, list.map((t) => t['id'] as String), keep: keep);
    if (keep) {
      following.add(key);
      await saveFollowing();
    }
    if (!active || stamp != generation) {
      return;
    }
    await selections.save(api);
    if (!active || stamp != generation) {
      return;
    }
    await download(list, automatic: true);
  }

  Future<void> removeSelection() async {
    final key = offlineGroup, stamp = generation;
    if (key.isEmpty || busy || downloading) {
      return;
    }
    if (!await confirm(
          context,
          'Remove download?',
          'Other saved selections, playback progress and subscriptions stay intact.',
          proceed: 'Remove',
        ) ||
        !active ||
        stamp != generation) {
      return;
    }
    final total = selections.members[key]?.length ?? 0;
    final ids = selections.remove(key);
    following.remove(key);
    await saveFollowing();
    if (!active || stamp != generation) {
      return;
    }
    await selections.save(api);
    for (final id in ids) {
      if (!active || stamp != generation) {
        return;
      }
      if (current?['id'] == id && playbackLease?.file != null) {
        await stopAudio(preservePosition: true);
      }
      if (!active || stamp != generation) {
        return;
      }
      await removeLocal({'id': id}, batch: true);
    }
    if (!active || stamp != generation) {
      return;
    }
    await rememberAudio();
    await saveDownloadQueue();
    if (total > ids.length) {
      show('${total - ids.length} kept for another download.');
    }
    redraw();
  }

  Future<void> saveFollowing() => LedgerApi.storage.write(
    key: cacheID('sync'),
    value: jsonEncode(following.toList()),
  );
  Future<void> toggleSync(bool on) async {
    if (on) {
      following.add(offlineGroup);
    } else {
      following.remove(offlineGroup);
      selections.automatic.remove(offlineGroup);
    }
    await selections.save(api);
    await saveFollowing();
    redraw();
    if (on) {
      await syncAdditions();
    }
  }

  Future<void> syncAdditions() async {
    if (!active ||
        busy ||
        restoringDownloads ||
        downloadQueue.isNotEmpty ||
        (following.isEmpty &&
            !_feedsById.values.any((f) => f['data']['auto'] == true)) ||
        !online ||
        prefs['offlineMB'] == 0) {
      return;
    }
    if (prefs['wifiOnly'] == true && !await _wifi()) {
      return;
    }
    final missing = <String, Json>{};
    void add(Json t) {
      final copy = saved[t['id']];
      if (!excludedDownloads.contains(t['id']) &&
          !selections.excluded.contains(t['id']) &&
          (copy?['complete'] != true ||
              t['files']?[copy?['slot']]?['id'] != copy?['file'])) {
        missing[t['id']] = t;
      }
    }

    for (final t in episodes) {
      final feed = _feedsById[t['parent']]?['data'];
      final since = DateTime.tryParse(feed?['autoSince'] ?? '');
      final released = DateTime.tryParse(t['data']['published'] ?? '');
      if (feed?['auto'] == true &&
          since != null &&
          released != null &&
          !released.isBefore(since)) {
        add(t);
      }
    }
    final stamp = generation;
    for (final key in following.toList()) {
      List<Json> list = [];
      if (key.startsWith('album/')) {
        list = songs.where((x) => 'album/${_record(x)}' == key).toList();
      } else if (key.startsWith('mix/')) {
        final mix = mixes.where((x) => 'mix/${x['id']}' == key).firstOrNull;
        if (mix != null) {
          list = mixItems(mix).toList();
        }
      } else if (key.startsWith('show/')) {
        list = await _showEpisodes(key.substring(5));
      }
      if (!active || stamp != generation) {
        return;
      }
      selections.select(key, list.map((x) => x['id'] as String), keep: true);
      for (final t in list) {
        add(t);
      }
    }
    await selections.save(api);
    if (!active || stamp != generation) {
      return;
    }
    if (missing.isNotEmpty) {
      await download(missing.values.toList(), automatic: true);
    }
  }

  Future<void> saveExclusions() => LedgerApi.storage.write(
    key: cacheID('excluded'),
    value: jsonEncode(excludedDownloads.toList()),
  );

  Future<void> removeDownload(Json t) async {
    final stamp = generation;
    final id = t['id'] as String;
    if (downloading || loadingAudio || !active || !saved.containsKey(id)) {
      return;
    }
    if (!await confirm(
          context,
          'Remove offline copy?',
          'The recording stays in Music. Automatic downloads will skip it on this device until you download it again.',
          proceed: 'Remove download',
        ) ||
        !active ||
        generation != stamp ||
        downloading ||
        loadingAudio) {
      return;
    }
    if (current?['id'] == id && playbackLease?.file != null) {
      await stopAudio(preservePosition: true);
    } else if (prepared?.lease.file == cacheID(saved[id]!['file']) &&
        audio.sequence.length > 1) {
      await audio.removeAudioSourceAt(1);
      prepared = null;
    }
    if (!active || generation != stamp || downloading) {
      return;
    }
    final remove = selections.exclude(id);
    await selections.save(api);
    if (!active || stamp != generation) {
      return;
    }
    if (!remove) {
      show('Kept for another saved collection.');
      return;
    }
    excludedDownloads.add(id);
    await saveExclusions();
    if (active && generation == stamp) {
      await removeLocal(t);
    }
  }

  Future<void> removeLocal(
    Json t, {
    bool replace = false,
    bool batch = false,
  }) async {
    final data = saved[t['id']];
    final stamp = generation;
    if (data != null) {
      if (windowsClient) {
        await (await windowsMusicStore()).remove(cacheID(data['file']));
      } else {
        await _bridge.invokeMethod('delete', {
          'app': 'music',
          'id': cacheID(data['file']),
        });
      }
      if (!active || stamp != generation) {
        return;
      }
      leases.remove(data['file']);
      saved.remove(t['id']);
      if (!replace && !batch) {
        await rememberAudio();
      }
    }
    if (!replace && downloadQueue.remove(t['id']) != null && !batch) {
      await saveDownloadQueue();
    }
    redraw();
  }

  int get offlineUsed =>
      saved.values.fold<int>(0, (v, x) => v + (x['received'] as int));

  Future<void> download(List<Json> list, {bool automatic = false}) async {
    if (!active) {
      return;
    }
    if (busy || restoringDownloads) {
      throw const ApiFailure('Wait for the current transfer or library check.');
    }
    if (downloadQueue.isNotEmpty) {
      throw const ApiFailure('Resume or clear your downloads first.');
    }
    final stamp = generation;
    final wifi = await _wifi();
    if (!active || stamp != generation || busy || downloadQueue.isNotEmpty) {
      return;
    }
    if (!wifi && prefs['wifiOnly'] == true) {
      throw const ApiFailure('Downloads are waiting for Wi-Fi.');
    }
    if (!automatic) {
      final ids = list.map((t) => t['id'] as String).toSet();
      excludedDownloads.removeAll(ids);
      selections.excluded.removeAll(ids);
      selections.select('', ids);
      await selections.save(api);
      await saveExclusions();
      if (!active || generation != stamp) {
        return;
      }
    }
    if (automatic) {
      list = list
          .where(
            (t) =>
                !excludedDownloads.contains(t['id']) &&
                !selections.excluded.contains(t['id']),
          )
          .toList();
      if (list.isEmpty) {
        return;
      }
    }
    final order = <String>[];
    for (final t in list) {
      if (t['files']?['original'] == null) {
        if (t['kind'] == 'episode') {
          order.add("episode/${t['id']}");
        }
        continue;
      }
      final slot = _quality(t, prefs['download'], wifi);
      order.add(t['files'][slot]['id'] as String);
    }
    downloadQueue = musicDownloadPlan(list, order, saved);
    if (downloadQueue.isEmpty) {
      show('No new audio to download.');
      return;
    }
    if (!automatic && downloadQueue.keys.any(excludedDownloads.contains)) {
      excludedDownloads.removeAll(downloadQueue.keys);
      await saveExclusions();
      if (!active || stamp != generation) {
        return;
      }
    }
    await resumeDownloads();
  }

  Future<void> resumeDownloads() async {
    if (!active || busy || restoringDownloads || downloadQueue.isEmpty) {
      return;
    }
    final stamp = generation;
    bool valid() => active && stamp == generation;
    api.transfers.pausedByOwner('music', false);
    busy = downloading = true;
    pauseRequested = false;
    error = '';
    redraw();
    try {
      await saveDownloadQueue();
      final planned = downloadQueue.values.toList();
      final reserved = planned.fold<int>(
        offlineUsed,
        (n, t) => n + t.size - ((saved[t.item]?['received'] ?? 0) as int),
      );
      if (reserved > prefs['offlineMB'] * _part) {
        throw const ApiFailure('Offline storage limit reached.');
      }
      final group = requestKey();
      Future<void> submit(MusicDownload job) async {
        if (job.slot == 'pending') {
          final episode = trackOf(job.item);
          if (episode == null) {
            throw const ApiFailure('Podcast episode unavailable.');
          }
          if (episode['files']?['original'] == null) {
            await fetchEpisode(episode, group: group, queued: true);
            if (!valid() || pauseRequested || downloadQueue[job.item] != job) {
              return;
            }
            await resolveDownloadedEpisodes([job.item], stamp);
          }
          if (!valid() || pauseRequested || downloadQueue[job.item] != job) {
            return;
          }
          final updated = trackOf(job.item);
          if (updated == null || updated['files']?['original'] == null) {
            throw const ApiFailure(
              'Podcast audio is not ready. Retry this episode.',
            );
          }
          final quality = _quality(updated, prefs['download'], await _wifi());
          if (!valid() || pauseRequested || downloadQueue[job.item] != job) {
            return;
          }
          final file = updated['files'][quality]['id'] as String;
          final actual = musicDownloadPlan([updated], [file], saved)[job.item];
          if (actual == null) {
            downloadQueue.remove(job.item);
            await saveDownloadQueue();
            return;
          }
          downloadQueue[job.item] = actual;
          await saveDownloadQueue();
          if (!valid() || pauseRequested || downloadQueue[job.item] != actual) {
            return;
          }
          return submit(actual);
        }
        return api.transfers.run<void>(
          'music',
          'download',
          'Offline audio',
          (task) async {
            final t = trackOf(job.item);
            if (t == null || t['files']?[job.slot]?['id'] != job.file) {
              downloadQueue.remove(job.item);
              throw const ApiFailure("The recording changed. Refresh Music.");
            }
            bool currentJob() =>
                valid() &&
                task.live &&
                downloadQueue[job.item] == job &&
                trackOf(job.item)?['files']?[job.slot]?['id'] == job.file;
            Future<void> checkWifi() async {
              if (prefs['wifiOnly'] == true && !await _wifi()) {
                throw const ApiFailure('Downloads paused. Reconnect to Wi-Fi.');
              }
            }

            await checkWifi();
            if (!currentJob() || pauseRequested) {
              return;
            }
            final old = saved[job.item];
            if (job.size + offlineUsed - (old?['received'] ?? 0) >
                prefs['offlineMB'] * _part) {
              throw const ApiFailure('Offline storage limit reached.');
            }
            var access = await permission(t, job.slot);
            if (!currentJob() || pauseRequested) {
              return;
            }
            if (access['size'] != job.size) {
              throw const ApiFailure('The recording changed. Refresh Music.');
            }
            if (!currentJob() || pauseRequested) {
              return;
            }
            final key = cacheID(job.file);
            var received = (await _musicCopies({key: job.size}))[key] ?? 0;
            if (!currentJob() || pauseRequested) {
              return;
            }
            if (windowsClient) {
              await (await windowsMusicStore()).prepare(job.size - received);
            }
            if (!windowsClient && received == 0) {
              await _bridge.invokeMethod('prepare', access);
            }
            task.readStored = (index) async {
              if (!valid()) {
                throw const ApiFailure('Access ended.');
              }
              if (windowsClient) {
                return (await windowsMusicStore())
                    .read(
                      access,
                      index * _part,
                      math.min((index + 1) * _part, job.size),
                      valid,
                    )
                    .first;
              }
              return (await _bridge.invokeMethod<Uint8List>('mediaBlock', {
                ...access,
                'part': index,
              }))!;
            };
            task.writeStored = (index, data) async {
              // A user pause takes effect at the next boundary. The current
              // verified block may finish, but cancellation or lost access
              // must still prevent writing any bytes.
              if (!currentJob()) {
                throw const ApiFailure('Download cancelled.');
              }
              if (windowsClient) {
                await (await windowsMusicStore()).put(access, index, data);
              } else {
                await _bridge.invokeMethod('store', {
                  ...access,
                  'part': index,
                  'bytes': data,
                });
              }
            };
            if (received == 0) {
              task.resetRanges();
            }
            task.storedThrough(received);
            final digest = t['files'][job.slot]['checksum'] as String?;
            var check = TransferDigest(digest, grant: access);
            Future<void> resetPartial() async {
              task.resetRanges();
              if (windowsClient) {
                await (await windowsMusicStore()).remove(key);
              } else {
                await _bridge.invokeMethod('prepare', access);
              }
              if (currentJob() && saved[job.item]?['file'] == job.file) {
                saved.remove(job.item);
              }
            }

            if (check.required && received > 0 && received < job.size) {
              try {
                for (int off = 0; off < received; off += _part) {
                  if (!currentJob() || pauseRequested) {
                    return;
                  }
                  check.accept(await task.readStored!(off ~/ _part));
                }
              } catch (_) {
                if (!currentJob() || pauseRequested) {
                  return;
                }
                await resetPartial();
                received = 0;
                check = TransferDigest(digest, grant: access);
              }
            }
            while (received < job.size) {
              await task.checkpoint(received);
              if (!currentJob() || pauseRequested) {
                return;
              }
              if (received > 0) {
                await checkWifi();
              }
              if (!currentJob() || pauseRequested) {
                return;
              }
              if (access['until'] <=
                  DateTime.now().millisecondsSinceEpoch + 15000) {
                access = await permission(t, job.slot);
                if (!currentJob() || pauseRequested) {
                  return;
                }
              }
              final end = math.min(received + _part, job.size) - 1;
              late Uint8List bytes;
              try {
                bytes = await task.block(
                  received,
                  job.size,
                  (start, end) => api.musicBytes(
                    access['path'],
                    start: start,
                    end: end,
                    expected: job.size,
                  ),
                );
              } on ApiFailure catch (e) {
                if (e.code == 412 && currentJob()) {
                  task.resetRanges();
                  await resetPartial();
                  leases.remove(job.file);
                }
                rethrow;
              }
              if (!currentJob()) {
                return;
              }
              check.accept(bytes);
              if (end + 1 == job.size && !check.verify()) {
                await resetPartial();
                throw const ApiFailure(
                  'Audio verification failed. Retry the download.',
                );
              }
              await task.storeVerified(received, bytes);
              if (!currentJob()) {
                return;
              }
              received = end + 1;
              if (old?['complete'] != true || old?['file'] == job.file) {
                saved[job.item] = {
                  'file': job.file,
                  'slot': job.slot,
                  'size': job.size,
                  'received': received,
                  'complete': received == job.size,
                };
              }
              redraw();
              if (pauseRequested && received < job.size) {
                task.report(received);
                return;
              }
            }
            if (!currentJob()) {
              return;
            }
            saved[job.item] = {
              'file': job.file,
              'slot': job.slot,
              'size': job.size,
              'received': job.size,
              'complete': true,
            };
            task.report(job.size);
            downloadQueue.remove(job.item);
            if (old != null &&
                old['file'] != job.file &&
                playbackLease?.file != cacheID(old['file'])) {
              final previous = cacheID(old['file']);
              if (windowsClient) {
                await (await windowsMusicStore()).remove(previous);
              } else {
                await _bridge.invokeMethod('delete', {
                  'app': 'music',
                  'id': previous,
                });
              }
            }
            if (valid()) {
              await saveDownloadQueue();
              redraw();
            }
          },
          total: job.size,
          valid: () => valid() && !pauseRequested,
          chunks: true,
          retry: true,
          group: group,
          resource: job.item,
          revision: job.file,
          resumeDetails: {
            'target': cacheID(job.file),
            'slot': job.slot,
            'digest': trackOf(job.item)?['files']?[job.slot]?['checksum'],
            'wifi': prefs['wifiOnly'] == true,
          },
          onCancel: () {
            if (valid()) {
              downloadQueue.remove(job.item);
              unawaited(saveDownloadQueue());
              redraw();
            }
          },
        );
      }

      await Future.wait(planned.map(submit));
    } on ApiFailure catch (failure) {
      // A paused batch releases outstanding queue waits. Surface genuine
      // storage, verification and permission errors as usual.
      if (!valid() ||
          !pauseRequested ||
          failure.reason != 'Transfer cancelled.') {
        rethrow;
      }
    } finally {
      if (valid()) {
        try {
          await saveDownloadQueue();
          await rememberAudio();
        } finally {
          if (valid()) {
            busy = downloading = pauseRequested = false;
            redraw();
          }
        }
      }
    }
  }

  Future<_Source> source(
    Json t, {
    bool fallback = false,
    bool freshEpisode = false,
  }) async {
    final local = saved[t['id']];
    final task = api.transfers.activeFile('music', t['id']);
    final job = downloadQueue[t['id']];
    if (task != null &&
        job != null &&
        job.file == task.revision &&
        !task.paused &&
        !fallback &&
        !freshEpisode) {
      task.boost();
      final stamp = generation;
      final access = await permission(t, job.slot, margin: 60000);
      final lease = MusicPlaybackLease(access['until']);
      bool live() =>
          active &&
          stamp == generation &&
          lease.until > DateTime.now().millisecondsSinceEpoch;
      return (
        source: _ProgressiveAudio(task, access, api, live, tag: t['id']),
        lease: lease,
        slot: job.slot,
      );
    }
    if (local?['complete'] == true && !fallback && !freshEpisode) {
      final key = await permission(t, local!['slot'], margin: 60000);
      if (windowsClient) {
        final stamp = generation;
        final lease = MusicPlaybackLease(
          key['until'],
          uri: 'offline-music',
          file: key['id'],
        );
        return (
          source: WindowsMusicSource(
            await windowsMusicStore(),
            key,
            () =>
                active &&
                stamp == generation &&
                lease.until > DateTime.now().millisecondsSinceEpoch,
            tag: t['id'],
          ),
          lease: lease,
          slot: local['slot'] as String,
        );
      }
      final path = await _bridge.invokeMethod<String>('open', key);
      if (path == null ||
          !path.startsWith('content://co.gabber.expenseledger.cinema/')) {
        throw const ApiFailure('Invalid offline audio.');
      }
      return (
        source: ja.AudioSource.uri(Uri.parse(path), tag: t['id']),
        lease: MusicPlaybackLease(
          key['until'] as int,
          uri: path,
          file: key['id'],
        ),
        slot: local['slot'] as String,
      );
    }
    final wifi = await _wifi();
    var slot = freshEpisode || t['kind'] == 'station'
        ? 'original'
        : _quality(t, prefs[wifi ? 'wifi' : 'mobile'], wifi);
    if (fallback) {
      slot = slot != 'original'
          ? 'original'
          : [
                  '128',
                  '256',
                  '320',
                  '64',
                ].where((s) => t['files']?[s] != null).firstOrNull ??
                '';
      if (slot.isEmpty) {
        throw const ApiFailure(
          'This codec is unavailable. Prepare a compatible audio copy.',
        );
      }
    }
    final ticket = await call('stream', {'id': t['id'], 'slot': slot});
    if (!active) {
      throw const ApiFailure('Playback ended.');
    }
    return (
      source: ja.AudioSource.uri(
        api.musicUri(ticket['path']),
        headers: {'Authorization': 'Bearer ${api.token}'},
        tag: t['id'],
      ),
      lease: MusicPlaybackLease(
        DateTime.parse(ticket['expiresAt']).millisecondsSinceEpoch,
      ),
      slot: slot,
    );
  }

  Future<void> fetchEpisode(
    Json t, {
    String group = '',
    bool queued = false,
  }) async {
    final stamp = generation;
    bool allowed() =>
        active &&
        generation == stamp &&
        (!queued ||
            !pauseRequested && downloadQueue[t['id']]?.slot == 'pending');
    await api.transfers.run(
      'music',
      'import',
      'Podcast audio',
      (job) async {
        try {
          while (allowed() && job.live) {
            if (queued && prefs['wifiOnly'] == true && !await _wifi()) {
              throw const ApiFailure('Reconnect to Wi-Fi to continue.');
            }
            if (!allowed() || !job.live) {
              return;
            }
            final reply = await call('fetch', {'id': t['id']});
            if (!allowed() || !job.live) {
              return;
            }
            if (reply['ready'] == true) {
              job.report(job.total);
              return;
            }
            job.total = reply['size'];
            await job.checkpoint(reply['received']);
            transfer = "${_title(t)} · ${_size(reply['received'])}";
            redraw();
          }
        } finally {
          transfer = '';
          redraw();
        }
      },
      chunks: true,
      group: group,
      resource: t['id'],
      revision: 'episode',
      onCancel: queued
          ? () {
              if (!allowed()) {
                return;
              }
              downloadQueue.remove(t['id']);
              unawaited(saveDownloadQueue());
              redraw();
            }
          : null,
      valid: allowed,
    );
  }
}

// ignore: experimental_member_use
class _ProgressiveAudio extends ja.StreamAudioSource {
  _ProgressiveAudio(this.task, this.access, this.api, this.live, {super.tag});
  final DeviceTransfer task;
  final Json access;
  final LedgerApi api;
  final bool Function() live;
  @override
  // ignore: experimental_member_use
  Future<ja.StreamAudioResponse> request([int? start, int? end]) async {
    final from = start ?? 0, until = math.min(end ?? task.total, task.total);
    if (!live() || from < 0 || from > until) {
      throw const ApiFailure('Playback ended.');
    }
    // ignore: experimental_member_use
    return ja.StreamAudioResponse(
      sourceLength: task.total,
      contentLength: until - from,
      offset: start,
      stream: task.play(
        from,
        until,
        (a, b) => api.musicBytes(
          access['path'],
          start: a,
          end: b,
          expected: task.total,
        ),
        live,
      ),
      contentType: access['mime'],
    );
  }
}
