part of 'main.dart';

final _media = CinemaStorage();
String _fileSize(int n) => n >= 1073741824
    ? '${(n / 1073741824).toStringAsFixed(2)} GB'
    : n > 1048576
    ? '${(n / 1048576).toStringAsFixed(1)} MB'
    : '${(n / 1024).ceil()} KB';
String _localID(String device, String id) =>
    sha256.convert(utf8.encode('$device/$id')).toString();

Future<({Set<String> ready, Map<String, int> partial})> cinemaDownloadInventory(
  String device,
  List<Json> movies,
  bool Function() current,
) async {
  final ready = <String>{}, partial = <String, int>{};
  for (int first = 0; first < movies.length; first += 128) {
    if (!current()) {
      break;
    }
    final lookup = {
      for (final m in movies.getRange(
        first,
        math.min(first + 128, movies.length),
      ))
        _localID(device, m['id']): m,
    };
    final bytes = await _media.invokeMapMethod<String, int>('cinemaDownloads', {
      'videos': {for (final e in lookup.entries) e.key: e.value['size']},
    });
    if (!current()) {
      return (ready: <String>{}, partial: <String, int>{});
    }
    for (final row in (bytes ?? <String, int>{}).entries) {
      final m = lookup[row.key];
      if (m == null) {
        continue;
      }
      final String id = m['id'];
      final int size = m['size'];
      if (size > 0 && row.value == size) {
        ready.add(id);
      } else if (row.value >= 0 &&
          row.value < size &&
          row.value % 1048576 == 0) {
        partial[id] = row.value;
      }
    }
  }
  return (ready: ready, partial: partial);
}

extension _CinemaStorage on _CinemaState {
  Future<void> sourceImport() async {
    final revision = generation;
    final sources = rows((await call('sources'))['sources']);
    if (!valid(revision)) {
      return;
    }
    if (sources.isEmpty) {
      throw const ApiFailure(
        'There are no assigned import sources for this account.',
      );
    }
    final config = await fields(
      'Import privately',
      {'source': sources.first['name']},
      (f, rebuild) {
        final host = sources.firstWhere(
          (s) => s['name'] == f['source'],
        )['host'];
        return [
          pick(f, 'source', 'Approved source', {
            for (final s in sources) s['name'] as String: s['name'] as String,
          }, (_) => rebuild()),
          input(
            f,
            'path',
            host == '' ? 'Folder under this source' : 'HTTPS file on $host',
            optional: host == '',
            secret: host != '',
          ),
          input(f, 'collection', 'Collection', optional: true),
        ];
      },
      button: 'Preview',
    );
    if (config == null || !valid(revision)) {
      return;
    }
    final source = config['source'];
    final files = rows(
      (await call('preview', {
        'source': source,
        'path': config['path'] ?? '',
      }))['items'],
    );
    if (!valid(revision)) {
      return;
    }
    if (files.isEmpty) {
      throw const ApiFailure('No compatible videos found.');
    }
    final choices = await fields(
      'Select videos',
      {for (final f in files) f['path'] as String: f['existing'] != true},
      (f, rebuild) => [
        for (final x in files)
          if (x['existing'] == true)
            Text("${x['title']} · Already imported", style: muted)
          else
            _toggle(
              f,
              x['path'],
              x['title'],
              rebuild,
              caption: _fileSize(x['size']),
            ),
      ],
      button: 'Import privately',
    );
    if (!valid(revision) || choices == null) {
      return;
    }
    for (final x in files) {
      if (!valid(revision) || paused) {
        return;
      }
      if (choices[x['path']] != true || x['existing'] == true) {
        continue;
      }
      final body = {
        'source': source,
        'path': x['path'],
        'fingerprint': x['fingerprint'],
        'size': x['size'],
        'metadata': {'collection': config['collection'] ?? ''},
      };
      final current = await call('pull', body);
      final id = current['id'];
      int received = current['received'];
      while (received < x['size']) {
        if (!valid(revision) || paused) {
          return;
        }
        redraw(
          () => transfer =
              "${x['title']} · ${_fileSize(received)} / ${_fileSize(x['size'])}",
        );
        received = (await call('pull', {...body, 'id': id}))['received'];
      }
      if (!valid(revision)) {
        return;
      }
      final result = await call('finish', {'id': id});
      if (!valid(revision)) {
        return;
      }
      if (result['duplicate'] != null) {
        if (!mounted) {
          return;
        }
        final copy = await confirm(
          context,
          'Identical file',
          'Keep a separate copy?',
          proceed: 'Keep copy',
        );
        if (!valid(revision)) {
          return;
        }
        if (copy) {
          await call('finish', {
            'id': id,
            'confirm': true,
            'checksum': result['checksum'],
          });
        } else {
          await call('erase', {'id': id, 'version': 1, 'confirm': true});
        }
      }
      if (valid(revision)) {
        await reload();
      }
    }
  }

  Future<void> refreshDownloads(int revision, {bool localOnly = false}) async {
    final scan = ++downloadRevision;
    bool current() => valid(revision) && scan == downloadRevision;
    final inventory = await cinemaDownloadInventory(
      cinemaDevice,
      movies,
      current,
    );
    if (current()) {
      redraw(() {
        saved = inventory.ready;
        partialDownloads = inventory.partial;
      });
      if (!private) {
        await selections.restore(
          _localID(cinemaDevice, 'video.selections'),
          saved,
        );
        if (!current()) {
          return;
        }
        redraw(() {});
      }
      if (localOnly) {
        return;
      }
      for (final x in movies.where((x) => saved.contains(x['id']))) {
        if (!current()) {
          return;
        }
        try {
          final access = await permission(x);
          if (current()) {
            await saveCaptions(x, access, current);
          }
        } on ApiFailure catch (e) {
          if ([401, 423].contains(e.code)) {
            if (current()) {
              lock();
            }
            return;
          }
          if (e.network) {
            return;
          }
        }
      }
      if (current()) {
        await rememberVideos();
        if (current() && !private) {
          for (final group in privateCollections) {
            final id = group['id'] as String;
            if (!selections.automatic.contains(id)) {
              continue;
            }
            final ids = groupMovies(group).map((m) => m['id'] as String);
            selections.select(id, ids, keep: true);
            selections.pending.addAll(
              ids.where(
                (v) => !saved.contains(v) && !selections.excluded.contains(v),
              ),
            );
          }
          selections.pending.removeAll(saved);
          api.transfers.reconcileSaved('cinema', selections.pending);
          await selections.save(api);
          if (!current()) {
            return;
          }
          final missing = movies
              .where((x) => selections.pending.contains(x['id']))
              .toList();
          if (missing.isNotEmpty &&
              !busy &&
              !api.transfers.ownerPaused('cinema')) {
            unawaited(run(() => saveMovies(missing)));
          }
        }
      }
    }
  }

  Future<Uint8List> subtitleBytes(
    Json movie,
    String track, {
    Json? access,
  }) async {
    final revision = generation;
    final captions = movie['metadata']['captions'] as List? ?? const [];
    if (!captions.contains(track)) {
      throw const ApiFailure('Unknown subtitle track.');
    }
    final local = access == null
        ? null
        : {...access, 'track': _localID(access['id'], track)};
    if (local != null) {
      final savedTrack = await _media.invokeMethod<Uint8List>(
        'readCaption',
        local,
      );
      if (!valid(revision)) {
        throw const ApiFailure('Access ended.');
      }
      if (savedTrack != null) {
        return savedTrack;
      }
    }
    final t = await call('stream', {'id': movie['id'], 'asset': track});
    if (!valid(revision) ||
        t['mime'] != 'text/vtt' ||
        t['size'] < 1 ||
        t['size'] > 2097152) {
      throw const ApiFailure('Invalid subtitle track.');
    }
    final bytes = private
        ? await api.cinemaBytes(t['path'])
        : await api.transfers.run(
            'cinema',
            'download',
            'Subtitle',
            (_) => api.cinemaBytes(t['path']),
            valid: () => mounted,
          );
    if (!valid(revision) || bytes.length != t['size']) {
      throw const ApiFailure('Incomplete subtitles.');
    }
    if (local != null && saved.contains(movie['id'])) {
      await _media.invokeMethod<bool>('storeCaption', {
        ...local,
        'bytes': bytes,
      });
    }
    return bytes;
  }

  Future<void> saveCaptions(
    Json movie,
    Json access,
    bool Function() current,
  ) async {
    if (cinemaOptions['offline'] == false) {
      return;
    }
    for (final id in movie['metadata']['captions'] as List? ?? const []) {
      if (!current() || !saved.contains(movie['id'])) {
        return;
      }
      try {
        await subtitleBytes(movie, id, access: access);
      } on ApiFailure catch (e) {
        if ([401, 423].contains(e.code)) {
          if (current()) {
            lock();
          }
          return;
        }
        if (e.network) {
          return;
        }
      } on PlatformException {
        // Missing or damaged sidecars can be fetched again on selection.
      }
    }
  }

  Future<Json> permission(
    Json title, {
    bool renew = false,
    int? started,
  }) async {
    final id = title['id'] as String;
    final old = keys[id];
    final now = DateTime.now().millisecondsSinceEpoch;
    if (!renew &&
        old != null &&
        started != null &&
        old['until'] > started &&
        old['playUntil'] > now) {
      return old;
    }
    if (!renew && old != null && (old['until'] as int) > now + 3000) {
      return old;
    }
    final revision = generation;
    final res = await call('lease', {'id': id});
    if (!valid(revision)) {
      throw const ApiFailure('Access ended.');
    }
    return keys[id] = {
      'id': _localID(cinemaDevice, id),
      'size': title['size'],
      'mime': title['mime'],
      'key': res['key'],
      if (res['verification'] != null) 'verification': res['verification'],
      'until': DateTime.parse(res['expiresAt']).millisecondsSinceEpoch,
      'playUntil': DateTime.parse(res['playUntil'] ?? res['expiresAt'])
          .millisecondsSinceEpoch,
    };
  }

  Future<void> saveMovies(List<Json> entries) async {
    final revision = generation;
    final group = requestKey();
    final files = entries
        .where(
          (m) =>
              !saved.contains(m['id']) &&
              !selections.excluded.contains(m['id']),
        )
        .toList();
    selections.pending.addAll(files.map((x) => x['id'] as String));
    await selections.save(api);
    if (!valid(revision)) {
      return;
    }
    await Future.wait(files.map((m) => download(m, group: group)));
  }

  Future<void> manageDownloads(Json group, String action) async {
    final revision = generation;
    if (private) {
      return;
    }
    final key = group['id'] as String;
    await selections.restore(_localID(cinemaDevice, 'video.selections'), saved);
    if (!mounted || !valid(revision)) {
      return;
    }
    if (action == 'remove') {
      if (!await confirm(
            context,
            'Remove download?',
            'Other saved selections, the server originals and viewing progress stay intact.',
            proceed: 'Remove',
          ) ||
          !valid(revision)) {
        return;
      }
      final count = selections.members[key]?.length ?? 0;
      final unused = selections.remove(key);
      await selections.save(api);
      for (final id in unused) {
        if (!valid(revision)) {
          return;
        }
        await eraseVideo(id);
      }
      if (!valid(revision)) {
        return;
      }
      await rememberVideos();
      if (count > unused.length && valid(revision) && mounted) {
        notice(
          context,
          '${count - unused.length} kept for another collection or individual download.',
        );
      }
      return;
    }
    if (action == 'stop') {
      selections.automatic.remove(key);
      await selections.save(api);
      return;
    }
    final files = groupMovies(group);
    selections.select(
      key,
      files.map((x) => x['id'] as String),
      keep: action == 'keep',
    );
    await saveMovies(files);
  }

  Future<void> eraseVideo(String id) async {
    final revision = generation;
    downloadRevision++;
    await _media.invokeMethod('delete', {'id': _localID(cinemaDevice, id)});
    if (valid(revision)) {
      redraw(() {
        saved.remove(id);
        partialDownloads.remove(id);
        keys.remove(id);
      });
    }
  }

  Future<void> removeLocal(Json x) async {
    final revision = generation;
    final String id = x['id'];
    if (!await confirm(
          context,
          saved.contains(id) ? 'Remove download?' : 'Remove partial copy?',
          'The original will stay in Cinema.',
          proceed: 'Remove',
        ) ||
        !valid(revision)) {
      return;
    }
    if (!private) {
      final remove = selections.exclude(id);
      await selections.save(api);
      if (!valid(revision)) {
        return;
      }
      if (!remove) {
        if (mounted) {
          notice(context, 'Kept for another saved collection.');
        }
        return;
      }
    }
    await eraseVideo(id);
    if (valid(revision)) {
      await rememberVideos();
    }
  }

  Future<void> download(Json x, {String group = ''}) async {
    final revision = generation;
    if (private) {
      return fetchMovie(x, null);
    }
    if (group.isEmpty) {
      api.transfers.pausedByOwner('cinema', false);
    }
    final id = x['id'] as String;
    if (group.isEmpty) {
      await selections.restore(
        _localID(cinemaDevice, 'video.selections'),
        saved,
      );
      if (!valid(revision)) {
        return;
      }
      selections.excluded.remove(id);
      selections.select('', [id]);
      selections.pending.add(id);
      await selections.save(api);
      if (!valid(revision)) {
        return;
      }
    }
    return api.transfers.run(
      'cinema',
      'download',
      'Offline video',
      (job) async {
        await fetchMovie(x, job);
        if (valid(revision) && saved.contains(id)) {
          selections.pending.remove(id);
          await selections.save(api);
        }
      },
      resource: id,
      revision: '$id/${x['size']}',
      resumeDetails: {
        'target': _localID(cinemaDevice, id),
        'mime': x['mime'],
        'digest': x['checksum'],
      },
      group: group,
      onCancel: () {
        if (valid(revision)) {
          selections.pending.remove(id);
          unawaited(selections.save(api));
        }
      },
      total: x['size'],
      valid: () => valid(revision) && !paused,
      chunks: true,
      retry: true,
    );
  }

  Future<void> fetchMovie(Json x, DeviceTransfer? job) async {
    final revision = generation;
    final String id = x['id'];
    downloadRevision++;
    final inventory = await cinemaDownloadInventory(cinemaDevice, [
      x,
    ], () => valid(revision));
    if (!valid(revision)) {
      return;
    }
    if (inventory.ready.contains(id)) {
      job?.report(x["size"]);
      redraw(() {
        saved.add(id);
        partialDownloads.remove(id);
      });
      return;
    }
    var resume = inventory.partial[id] ?? 0;
    final size = x['size'] as int;
    const part = 1048576;
    redraw(() {
      downloading = id;
      transfer = 'Preparing download';
    });
    var access = await permission(x);
    if (!valid(revision) || paused) {
      return;
    }
    var ticket = await call('stream', {'id': id});
    if (!valid(revision) || paused) {
      return;
    }
    if (ticket['size'] != size) {
      throw const ApiFailure('Refresh the title before downloading.');
    }
    if (resume == 0) {
      await _media.invokeMethod('prepare', access);
    }
    if (!valid(revision)) {
      return;
    }
    redraw(() => partialDownloads[id] = resume);
    Future<Uint8List> readStored(int index) async {
      if (!valid(revision)) {
        throw const ApiFailure('Access ended.');
      }
      return (await _media.invokeMethod<Uint8List>('mediaBlock', {
        ...access,
        'part': index,
      }))!;
    }

    Future<void> store(int index, Uint8List bytes) async {
      if (!valid(revision) || paused || job?.live == false) {
        throw const ApiFailure('Download paused.');
      }
      await _media.invokeMethod('store', {
        ...access,
        'part': index,
        'bytes': bytes,
      });
    }

    job?.readStored = readStored;
    job?.writeStored = store;
    if (resume == 0) {
      job?.resetRanges();
    }
    job?.storedThrough(resume);
    var check = TransferDigest(x['checksum'], grant: access);
    if (check.required && resume > 0) {
      try {
        for (int off = 0; off < resume; off += part) {
          if (!valid(revision) || paused || job?.live == false) {
            return;
          }
          check.accept(await readStored(off ~/ part));
        }
      } catch (_) {
        if (!valid(revision) || paused || job?.live == false) {
          return;
        }
        check = TransferDigest(x['checksum'], grant: access);
        resume = 0;
        job?.resetRanges();
        await _media.invokeMethod('prepare', access);
      }
    }
    for (int offset = resume; offset < size; offset += part) {
      await job?.checkpoint(offset);
      if (!valid(revision) || paused) {
        return;
      }
      if ((access['until'] as int) <
          DateTime.now().millisecondsSinceEpoch + 45000) {
        keys.remove(id);
        access = await permission(x);
        if (!valid(revision) || paused) {
          return;
        }
        ticket = await call('stream', {'id': id});
        if (ticket['size'] != size) {
          throw const ApiFailure('Refresh the title before downloading.');
        }
      }
      if (!valid(revision) || paused) {
        return;
      }
      final end = math.min(offset + part, size) - 1;
      Future<Uint8List> fetch(int start, int end) => api.cinemaBytes(
        ticket['path'],
        start: start,
        end: end,
        expected: size,
      );
      late Uint8List bytes;
      try {
        bytes = await (job?.block(offset, size, fetch) ?? fetch(offset, end));
      } on ApiFailure catch (e) {
        if (e.code == 412 && valid(revision) && job?.live != false) {
          job?.resetRanges();
          keys.remove(id);
          await eraseVideo(id);
        }
        rethrow;
      }
      if (!valid(revision) || paused || job?.live == false) {
        return;
      }
      check.accept(bytes);
      if (end + 1 == size && !check.verify()) {
        await eraseVideo(id);
        throw const ApiFailure(
          'Video verification failed. Retry the download.',
        );
      }
      if (job == null) {
        await store(offset ~/ part, bytes);
      } else {
        await job.storeVerified(offset, bytes);
      }
      if (!valid(revision)) {
        return;
      }
      redraw(() {
        if (end + 1 == size) {
          job?.report(size);
          saved.add(id);
          partialDownloads.remove(id);
        } else {
          partialDownloads[id] = end + 1;
        }
        transfer = 'Downloading · ${_fileSize(end + 1)} / ${_fileSize(size)}';
      });
    }
    if (valid(revision) && !paused) {
      await saveCaptions(x, access, () => valid(revision) && !paused);
      if (valid(revision)) {
        await rememberVideos();
      }
    }
  }

  Future<void> chooseFiles({
    String purpose = 'video',
    Json? movie,
    List<PlatformFile>? dropped,
  }) async {
    if (waiting || busy) {
      return;
    }
    final current = api.token;
    final concealed = grant.isNotEmpty;
    final source = movie?['id'];
    waiting = true;
    try {
      final stamp = generation;
      final selection = windowsClient
          ? [
              for (final f in dropped ?? await FilePicker.pickFiles())
                if (f.path != null)
                  {
                    'name': f.name,
                    'size': await f.length() ?? 0,
                    'handle': f.path,
                  },
            ]
          : await _media.invokeListMethod<dynamic>('pick', {
                  'purpose': purpose,
                }) ??
                [];
      if (!mounted || current != api.token || selection.isEmpty) {
        return;
      }
      if (windowsClient &&
          (!valid(stamp) || view != 'library' || concealed != private)) {
        return;
      }
      final files = selection.map((f) => Json.from(f as Map)).toList();
      // The system picker backgrounds Cinema. Require a new grant before
      // displaying names or starting a transfer to its original destination.
      staged = (
        private: concealed,
        files: files,
        purpose: purpose,
        target: source as String?,
      );
      redraw(() {});
    } catch (e) {
      if (mounted) {
        notice(context, reason(e));
      }
    } finally {
      waiting = false;
    }
  }

  Future<Uint8List> readPart(String handle, int offset, int length) async {
    if (windowsClient) {
      if (staged?.files.any((f) => f['handle'] == handle) != true) {
        throw const ApiFailure('Choose this file again.');
      }
      final input = await File(handle).open();
      try {
        await input.setPosition(offset);
        final chunk = await input.read(length);
        if (chunk.length != length) {
          throw const ApiFailure('The selected file changed. Choose it again.');
        }
        return chunk;
      } finally {
        await input.close();
      }
    }
    final bytes = await _media.invokeMethod<Uint8List>('read', {
      'handle': handle,
      'offset': offset,
      'length': length,
    });
    if (bytes == null || bytes.length != length) {
      throw const ApiFailure('Unable to read this file.');
    }
    return bytes;
  }

  Future<void> sendSelected() async {
    final selection = staged;
    if (selection == null || selection.private != grant.isNotEmpty) {
      return;
    }
    final revision = generation;
    final purpose = selection.purpose;
    final target = movies.where((x) => x['id'] == selection.target).firstOrNull;
    if (selection.target != null && target == null) {
      throw const ApiFailure('The selected title is unavailable.');
    }
    for (final file in selection.files) {
      if (!valid(revision) || paused) {
        return;
      }
      if (file['done'] == true) {
        continue;
      }
      final int size = file['size'];
      final String name = file['name'], handle = file['handle'];
      if (purpose == 'torrent') {
        if (size > 1048576 || !transfersEnabled) {
          throw const ApiFailure('Choose a torrent file up to 1 MiB.');
        }
        final raw = await readPart(handle, 0, size);
        if (!valid(revision)) {
          return;
        }
        await call('transfers', {
          'transfer': {
            'action': 'add',
            'confirm': true,
            'metainfo': base64Encode(raw),
          },
        });
        file['done'] = true;
        continue;
      }
      final length = math.min(65536, size);
      final first = await readPart(handle, 0, length);
      final last = await readPart(handle, size - length, length);
      if (!valid(revision)) {
        return;
      }
      final fingerprint = sha256.convert([
        ...first,
        ...last,
        ...utf8.encode(name),
      ]).toString();
      final title = name.replaceFirst(RegExp(r'\.[^.]*$'), '').trim();
      final upload = await call('begin', {
        'purpose': purpose,
        'fingerprint': fingerprint,
        'size': size,
        'metadata': {
          'kind': purpose == 'video'
              ? (selection.files.first['personal'] == true
                    ? 'Home video'
                    : 'Film')
              : 'Extra',
          'title': title.isEmpty ? 'Video' : title,
          'age': access['age'] ?? 18,
        },
      });
      final int block = upload['chunkBytes'];
      int offset = upload['received'];
      while (offset < size) {
        if (!valid(revision) || paused) {
          return;
        }
        final chunk = await readPart(
          handle,
          offset,
          math.min(block, size - offset),
        );
        if (!valid(revision)) {
          return;
        }
        final receipt = await api.cinema(
          'chunk',
          grant: grant,
          chunk: chunk,
          upload: upload['id'],
          offset: offset,
        );
        if (receipt['sha256'] != sha256.convert(chunk).toString() ||
            receipt['received'] != offset + chunk.length) {
          throw const ApiFailure(
            'The uploaded part did not match the original.',
          );
        }
        offset += chunk.length;
        if (valid(revision)) {
          redraw(
            () =>
                transfer = '$name · ${_fileSize(offset)} / ${_fileSize(size)}',
          );
        }
      }
      if (!valid(revision) || paused) {
        return;
      }
      redraw(() => transfer = 'Verifying $name');
      final body = {'id': upload['id']};
      final result = await call('finish', body);
      if (!valid(revision)) {
        return;
      }
      String id = result['id'];
      if (result['duplicate'] != null) {
        if (!mounted) {
          return;
        }
        final duplicate = await confirm(
          context,
          'Identical bytes already exist',
          'Keep another copy of this file? Cancel to use the existing copy.',
          proceed: 'Keep copy',
        );
        if (!valid(revision)) {
          return;
        }
        if (duplicate) {
          await call('finish', {
            ...body,
            'checksum': result['checksum'],
            'confirm': true,
          });
        } else {
          await call('erase', {...body, 'version': 1, 'confirm': true});
          id = result['duplicate'];
        }
      }
      if (!valid(revision)) {
        return;
      }
      if (target != null) {
        final meta = Json.of(target['metadata']);
        if (purpose == 'captions' || purpose == 'audio') {
          meta[purpose] = <String>{
            ...List<String>.from(meta[purpose] ?? []),
            id,
          }.toList();
        } else {
          meta[purpose] = id;
        }
        await call('metadata', {
          'id': target['id'],
          'version': target['version'],
          'shared': target['shared'],
          'metadata': meta,
        });
      }
      file['done'] = true;
    }
    if (!valid(revision)) {
      return;
    }
    staged = null;
    if (!windowsClient) {
      await _media.invokeMethod('forget');
    }
    if (valid(revision)) {
      await reload();
    }
  }

  Widget stagedPreview() {
    final selection = staged!;
    final size = selection.files.fold<int>(
      0,
      (sum, f) => sum + (f['size'] as int),
    );
    return section(
      selection.purpose == 'torrent' ? 'Torrent download' : 'Review import',
      [
        Text(
          '${selection.files.length} files · ${_fileSize(size)}',
          style: muted,
        ),
        for (final f in selection.files)
          Text(f['name'], maxLines: 2, overflow: TextOverflow.ellipsis),
        gap(),
        if (selection.purpose == 'video' && !private)
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Personal videos'),
            subtitle: const Text('Skip online lookups'),
            value: selection.files.first['personal'] == true,
            onChanged: busy
                ? null
                : (v) => redraw(() => selection.files.first['personal'] = v),
          ),
        if (selection.purpose != 'torrent') ...[
          Text(
            selection.target == null
                ? 'New titles are private until you share them.'
                : 'Add to the original title with its current sharing settings.',
            style: muted,
          ),
          gap(),
        ],
        actionButton(
          selection.purpose == 'torrent'
              ? 'Start download'
              : 'Import selected files',
          selection.purpose == 'torrent'
              ? Icons.cloud_download_outlined
              : Icons.upload_file,
          busy ? null : () => run(sendSelected),
        ),
        TextButton(
          onPressed: busy
              ? null
              : () {
                  redraw(() => staged = null);
                  if (!windowsClient) {
                    unawaited(_media.invokeMethod<void>('forget'));
                  }
                },
          child: const Text('Cancel'),
        ),
      ],
    );
  }
}

class CinemaDownloadRow extends StatelessWidget {
  const CinemaDownloadRow({
    super.key,
    required this.title,
    required this.total,
    required this.received,
    required this.active,
    required this.pause,
    required this.resume,
    required this.remove,
  });
  final String title;
  final int total, received;
  final bool active;
  final VoidCallback? pause, resume, remove;
  @override
  Widget build(BuildContext context) {
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 6),
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(title, style: const TextStyle(fontWeight: FontWeight.w700)),
            const SizedBox(height: 8),
            Text(
              "${active ? (pause == null ? 'Pausing…' : 'Downloading') : 'Paused'} · ${_fileSize(received)} / ${_fileSize(total)}",
            ),
            const SizedBox(height: 10),
            LinearProgressIndicator(
              semanticsLabel: 'Download progress for $title',
              value: total > 0 ? received / total : null,
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 6,
              children: [
                if (active)
                  TextButton.icon(
                    onPressed: pause,
                    icon: const Icon(Icons.pause),
                    label: const Text('Pause download'),
                  )
                else ...[
                  TextButton.icon(
                    onPressed: resume,
                    icon: const Icon(Icons.download_outlined),
                    label: const Text('Resume download'),
                  ),
                  TextButton(
                    onPressed: remove,
                    child: const Text('Remove partial copy'),
                  ),
                ],
              ],
            ),
          ],
        ),
      ),
    );
  }
}

// The server token is opaque and includes account, library, file identity
// and exact cut. Do not merge a stale track or modify playback progress.
bool cinemaCaptionOverlay(Json video, Json edit) {
  final p = video['progress'] as Json?;
  final cut = edit['captionCut'];
  if (p == null ||
      cut is! String ||
      cut.isEmpty ||
      cut != p['captionCut'] ||
      number(edit['captionEdited']) < number(p['captionEdited'])) {
    return false;
  }
  final tracks = (video['metadata']?['captions'] as List? ?? const []);
  if (edit['caption'] != 'off' && !tracks.contains(edit['caption'])) {
    return false;
  }
  final updates = edit['timing'] as Json? ?? {};
  if (updates.keys.any((k) => !tracks.contains(k))) {
    return false;
  }
  p['caption'] = edit['caption'];
  p['captionEdited'] = edit['captionEdited'];
  p['captionOffset'] = 0;
  p['timing'] = <String, dynamic>{...?p['timing'] as Json?, ...updates};
  return true;
}

const _captionStyles = [
  'typeface',
  'ink',
  'backing',
  'font',
  'opacity',
  'bottom',
  'primary',
  'secondary',
];

extension _SavedCaptions on _CinemaState {
  bool get canQueueCaptions =>
      !private &&
      !restricted &&
      access['pinEnabled'] == false &&
      cinemaDevice.isNotEmpty &&
      captionStore.isNotEmpty;

  Future<bool> restoreCaptionEdits(
    Json data,
    List<Json> items,
    int stamp,
  ) async {
    if (private ||
        restricted ||
        access['pinEnabled'] != false ||
        data['device'] == null) {
      return false;
    }
    final key = 'cinema.caption.1.${_localID(data['device'], api.origin)}';
    if (captionStore != key) {
      try {
        String? raw;
        await api.exclusiveStorage(() async {
          raw = await LedgerApi.storage.read(key: key);
        });
        if (!valid(stamp) || private) {
          return false;
        }
        captionEdits = raw == null
            ? <String, dynamic>{}
            : jsonDecode(raw!) as Json;
        captionStore = key;
      } catch (_) {
        return false;
      }
    }
    var cleaned = false;
    for (final movie in items) {
      final cut = movie['progress']?['captionCut'];
      if (cut == null) {
        continue;
      }
      final edit = captionEdits[cut] as Json?;
      if (edit != null && !cinemaCaptionOverlay(movie, edit)) {
        cleaned = true;
        captionEdits.remove(cut);
      }
    }
    final style = captionEdits['style'] as Json?;
    if (style != null && data['options'] is Json) {
      final Json now = data['options'];
      final Json base = style['base'];
      // Never overwrite a cross-device edit made to the same setting.
      final Json patch = style['patch'];
      final length = patch.length;
      patch.removeWhere((k, v) => now[k] != base[k] && now[k] != v);
      if (patch.isEmpty || patch.length < length) {
        cleaned = true;
      }
      if (patch.isEmpty) {
        captionEdits.remove('style');
      }
      now.addAll(patch);
    }
    return cleaned;
  }

  Future<void> persistCaptions() async {
    if (!canQueueCaptions) {
      return;
    }
    final key = captionStore;
    final data = captionEdits.isEmpty ? null : jsonEncode(captionEdits);
    await api.exclusiveStorage(() async {
      if (data == null) {
        await LedgerApi.storage.delete(key: key);
      } else {
        await LedgerApi.storage.write(key: key, value: data);
      }
    });
  }

  Future<void> storeCaptionEdit(
    Json video,
    String choice, {
    bool timing = false,
  }) async {
    final p = video['progress'] as Json;
    final cut = p['captionCut'];
    if (cut is! String || cut.isEmpty) {
      if (mounted && widget.visible) {
        notice(
          context,
          'Reconnect and refresh the library once to save subtitles for this version.',
        );
      }
      return;
    }
    final stamp = generation;
    final prior = captionEdits[cut] as Json?;
    final edit = <String, dynamic>{
      'caption': choice,
      'captionCut': cut,
      'captionEdited': math.max(
        DateTime.now().millisecondsSinceEpoch,
        (p['captionEdited'] as int? ?? 0) + 1,
      ),
      'timing': <String, dynamic>{
        ...?prior?['timing'] as Json?,
        if (timing && p['timing']?[choice] != null) choice: p['timing'][choice],
      },
    };
    if (!cinemaCaptionOverlay(video, edit)) {
      return;
    }
    if (!canQueueCaptions) {
      try {
        await call('progress', {
          'id': video['id'],
          'operation': 'captions',
          'progress': edit,
        });
      } catch (_) {
        if (mounted && valid(stamp) && widget.visible) {
          notice(context, 'Reconnect to save this subtitle choice.');
        }
      }
      return;
    }
    captionEdits[cut] = edit;
    try {
      await persistCaptions();
    } catch (_) {
      if (mounted && valid(stamp) && widget.visible) {
        notice(context, 'Could not save subtitles on this device.');
      }
    }
    if (valid(stamp)) {
      await syncCaptionEdits();
    }
  }

  Future<void> syncCaptionEdits() async {
    if (syncingCaptions ||
        !canQueueCaptions ||
        captionEdits.isEmpty ||
        api.offlineStart ||
        api.obscured.value ||
        view != 'library') {
      return;
    }
    final stamp = generation, store = captionStore;
    bool current() =>
        valid(stamp) &&
        canQueueCaptions &&
        captionStore == store &&
        !api.obscured.value;
    syncingCaptions = true;
    try {
      final byCut = {
        for (final x in movies)
          if (x['progress']?['captionCut'] != null)
            x['progress']['captionCut']: x,
      };
      for (final key in captionEdits.keys.take(20).toList()) {
        if (!current()) {
          return;
        }
        final edit = captionEdits[key] as Json?;
        if (edit == null) {
          continue;
        }
        if (key == 'style') {
          final updated = await call('layout', {
            'version': layoutVersion,
            'operation': 'options',
            'options': cinemaOptions,
          });
          if (!current()) {
            return;
          }
          layoutVersion = updated['revision'];
        } else {
          final video = byCut[key];
          if (video == null) {
            captionEdits.remove(key);
            continue;
          }
          final response = await call('progress', {
            'id': video['id'],
            'operation': 'captions',
            'progress': edit,
          });
          if (!current()) {
            return;
          }
          if (identical(captionEdits[key], edit)) {
            cinemaCaptionOverlay(video, response);
          }
        }
        if (identical(captionEdits[key], edit)) {
          captionEdits.remove(key);
        }
      }
      if (current()) {
        await persistCaptions();
        if (current()) {
          await rememberVideos();
        }
      }
    } on ApiFailure catch (e) {
      if (current() && [401, 403, 423].contains(e.code)) {
        lock();
      }
    } catch (_) {
      // Keep the pending edit encrypted until the next grant check.
    } finally {
      if (valid(stamp)) {
        syncingCaptions = false;
      }
    }
  }
}
