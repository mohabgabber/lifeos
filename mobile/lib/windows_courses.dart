import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'windows_offline_block.dart';

const courseBlockSize = 1 << 20;
const _encryptedSize = courseBlockSize + offlineBlockOverhead;
const _damaged = ApiFailure(
  'This saved file needs repair. Reconnect and retry the download.',
);
const _disk = ApiFailure(
  'Cannot save Academy files. Check free disk space and folder permissions, then resume.',
);

String _hash(String value) =>
    sha256.convert(utf8.encode(value)).toString().substring(0, 32);
int _size(Json file) => file['size'] as int;
int _storedSize(Json file) =>
    _size(file) +
    ((_size(file) + courseBlockSize - 1) ~/ courseBlockSize) *
        offlineBlockOverhead;
List<Json> _files(Json manifest) =>
    List<Json>.from(manifest['assets'] ?? const []);
bool _selected(Json manifest, Json file) => manifest['selected'] == null
    ? manifest['excluded']?.contains(file['slot']) != true
    : manifest['selected'].contains(file['slot']);

class _Checksum implements Sink<Digest> {
  String value = '';
  @override
  void add(Digest digest) => value = digest.toString();
  @override
  void close() {}
}

// Access to this store is granted by PrivateModule. Transfer tickets and
// credentials are deliberately absent from the saved, member-specific files.
class WindowsCourses {
  // At most one block of encrypted read-ahead. It is never written back or
  // decrypted without rechecking this reader's grant.
  static bool powered = false, _pendingRead = false;
  static int _pressure = 0;
  static DateTime _resume = DateTime(0);
  static void memoryPressure() {
    _pressure++;
    _resume = DateTime.now().add(const Duration(minutes: 2));
  }

  bool Function()? allowReadAhead;
  void Function(String, int)? recordRead;
  int _sequence = 0;
  WindowsCourses._(this.root, this._key);
  final Directory root;
  final String _key;

  // Serialize key creation when two workspaces open Academy at once.
  static final _opening = <String, Future<WindowsCourses>>{};
  static Future<WindowsCourses> open(
    String origin,
    String member, {
    Directory? support,
  }) async {
    if (origin.isEmpty || member.isEmpty) {
      throw const ApiFailure('Reconnect to identify your Academy account.');
    }
    final scope = _hash(jsonEncode([origin, member]));
    final dir = Directory(
      '${(support ?? await getApplicationSupportDirectory()).path}/Academy/$scope',
    );
    return _opening.putIfAbsent(dir.path, () async {
      try {
        final name = 'academy.offline.$scope';
        var key = await LedgerApi.storage.read(key: name);
        if (key == null) {
          if (await dir.exists() && !await dir.list().isEmpty) {
            throw const ApiFailure(
              'Cannot unlock these downloads. Check your device account.',
            );
          }
          key = requestKey();
          await LedgerApi.storage.write(key: name, value: key);
          if (await LedgerApi.storage.read(key: name) != key) {
            throw _disk;
          }
        }
        return WindowsCourses._(dir, key);
      } on ApiFailure {
        rethrow;
      } catch (_) {
        throw const ApiFailure(
          'Cannot access protected Academy storage on this device.',
        );
      } finally {
        _opening.remove(dir.path);
      }
    });
  }

  File _entry(String id, String kind) =>
      File('${root.path}/${_hash(id)}.$kind');
  File _blob(Json file, {bool partial = false}) {
    final sum = file['checksum'];
    if (sum is! String ||
        !RegExp(r'^[a-f0-9]{64}$').hasMatch(sum) ||
        _size(file) <= 0) {
      throw const ApiFailure(
        'Incomplete course file details. Reopen the latest revision.',
      );
    }
    return File('${root.path}/$sum.${partial ? "part" : "media"}');
  }

  Future<Json?> _read(File file) async {
    if (!await file.exists()) {
      return null;
    }
    try {
      final bytes = await windowsOfflineBlock(
        _key,
        'academy/${file.uri.pathSegments.last}',
        await file.readAsBytes(),
        false,
      );
      return await Isolate.run(() => jsonDecode(utf8.decode(bytes)) as Json);
    } catch (_) {
      throw _damaged;
    }
  }

  Future<void> _write(File file, Json value) async {
    final bytes = await Isolate.run(() => utf8.encode(jsonEncode(value)));
    final data = await windowsOfflineBlock(
      _key,
      'academy/${file.uri.pathSegments.last}',
      bytes,
      true,
    );
    final temp = File('${file.path}.${requestKey()}.tmp');
    try {
      await root.create(recursive: true);
      await temp.writeAsBytes(data, flush: true);
      await temp.rename(file.path);
    } on FileSystemException {
      if (await temp.exists()) {
        await temp.delete();
      }
      throw _disk;
    }
  }

  // Serialize manifest changes and garbage collection across open windows.
  static final _writers = <String, Future<void>>{};
  Future<void> _mutate(Future<void> Function() action) async {
    final previous = _writers[root.path];
    final done = Completer<void>();
    _writers[root.path] = done.future;
    try {
      await previous;
      await action();
    } on FileSystemException {
      throw _disk;
    } finally {
      done.complete();
      if (_writers[root.path] == done.future) {
        _writers.remove(root.path);
      }
    }
  }

  Future<List<Json>> catalog() async {
    final records = <String, Json>{};
    if (!await root.exists()) {
      return [];
    }
    await for (final file in root.list(followLinks: false)) {
      if (file is! File ||
          !(file.path.endsWith('.course') || file.path.endsWith('.pending'))) {
        continue;
      }
      final item = await _read(file);
      if (item == null) {
        continue;
      }
      final id = item['id'] as String;
      final row = records.putIfAbsent(id, () => {'id': id});
      final pending = file.path.endsWith('.pending');
      if (pending || !row.containsKey('keepOffline')) {
        row['keepOffline'] = item['keepOffline'] == true;
        row['manual'] = item['manual'] == true;
        row['checkedAt'] = item['checkedAt'];
        row['selectedCount'] = _files(item)
            .where((asset) => _selected(item, asset))
            .length;
      }
      if (pending) {
        row['pending'] = true;
      }
      if (!pending || !row.containsKey('title')) {
        row['title'] = item['course']['title'];
        row['snapshot'] = item['header']['snapshot'];
        row['revision'] = item['course']['revision'];
        row['count'] = _files(item).length;
        row['whole'] = item['selected'] == null;
      }
    }
    return records.values.toList()
      ..sort((a, b) => (a['title'] as String).compareTo(b['title']));
  }

  Future<Json?> saved(
    String id, {
    String? snapshot,
    bool preferPending = false,
  }) async {
    for (final kind
        in preferPending ? ['pending', 'course'] : ['course', 'pending']) {
      final data = await _read(_entry(id, kind));
      if (data != null &&
          data['id'] == id &&
          (snapshot == null || data['header']['snapshot'] == snapshot)) {
        return data;
      }
    }
    return null;
  }

  Future<Json> study(String id) async => await _read(_entry(id, 'study')) ?? {};
  Future<void> changeStudy(String id, Json changes) => _mutate(() async {
    if (await _entry(id, 'course').exists() ||
        await _entry(id, 'pending').exists()) {
      await _write(_entry(id, 'study'), {...await study(id), ...changes});
    }
  });

  Future<void> stopDownload(String id) => _mutate(() async {
    final f = _entry(id, 'pending');
    final item = await _read(f);
    if (item != null) {
      await _write(f, {...item, 'manual': true, 'keepOffline': false});
    }
  });

  Future<void> remove(
    String id, {
    bool keepStudy = false,
    bool preserveDirect = false,
  }) => _mutate(() async {
    var kept = false;
    if (preserveDirect) {
      final f = _entry(id, 'course');
      final saved = await _read(f);
      if (saved != null && saved['selected'] == null) {
        final slots = _files(saved).map((f) => f['slot']).toSet();
        final direct = List<String>.from(saved['direct'] ?? [])
            .where(slots.contains)
            .toList();
        if (direct.isNotEmpty) {
          await _write(f, {
            ...saved,
            'selected': direct,
            'keepOffline': false,
            'excluded': [],
          });
          kept = true;
        }
      }
    }
    for (final kind in [
      if (!kept) 'course',
      'pending',
      if (!keepStudy) 'study',
    ]) {
      final file = _entry(id, kind);
      if (await file.exists()) {
        await file.delete();
      }
    }
    await _collect();
  });

  // Only release content after the last reference (including staged revisions)
  // has gone. An unreadable manifest aborts cleanup rather than losing a copy.
  Future<void> _collect() async {
    if (!await root.exists()) {
      return;
    }
    final retained = <String>{};
    final candidates = <File>[];
    await for (final file in root.list(followLinks: false)) {
      if (file is! File) {
        continue;
      }
      if (file.path.endsWith('.course') || file.path.endsWith('.pending')) {
        final data = await _read(file);
        if (data == null) {
          return;
        }
        for (final asset in _files(data).where((a) => _selected(data, a))) {
          retained.add(_blob(asset).path.replaceAll('\\', '/'));
          retained.add(_blob(asset, partial: true).path.replaceAll('\\', '/'));
        }
      } else if (file.path.endsWith('.media') || file.path.endsWith('.part')) {
        candidates.add(file);
      }
    }
    for (final file in candidates) {
      if (!retained.contains(file.path.replaceAll('\\', '/'))) {
        await file.delete();
      }
    }
  }

  Future<Uint8List> _decode(Json file, int i, Uint8List encrypted) async {
    try {
      final bytes = await windowsOfflineBlock(
        _key,
        'academy/${file["checksum"]}/${file["size"]}/$i',
        encrypted,
        false,
      );
      if (bytes.length !=
          min(courseBlockSize, _size(file) - i * courseBlockSize)) {
        throw _damaged;
      }
      return bytes;
    } catch (_) {
      throw _damaged;
    }
  }

  Stream<Uint8List> read(
    Json file,
    int start,
    int end,
    bool Function() valid,
  ) async* {
    if (start < 0 || end < start || end > _size(file)) {
      throw _damaged;
    }
    try {
      final handle = await _blob(file).open();
      Future<Uint8List?>? next;
      try {
        final first = start ~/ courseBlockSize;
        final epoch = _pressure;
        final baseline = ++_sequence % 5 == 0;
        bool permitted() =>
            powered &&
            epoch == _pressure &&
            valid() &&
            DateTime.now().isAfter(_resume) &&
            allowReadAhead?.call() == true;
        for (var i = first; i * courseBlockSize < end; i++) {
          if (!valid()) {
            throw const ApiFailure('Academy locked.');
          }
          final watch = Stopwatch()..start();
          final candidate = await next;
          next = null;
          if (!valid()) {
            throw const ApiFailure('Academy locked.');
          }
          Uint8List encrypted;
          if (candidate != null) {
            encrypted = candidate;
          } else {
            await handle.setPosition(i * _encryptedSize);
            encrypted = await handle.read(_encryptedSize);
          }
          if (i > first) {
            recordRead?.call(
              candidate != null ? 'ahead' : 'disk',
              watch.elapsedMilliseconds,
            );
          }
          final data = await _decode(file, i, encrypted);
          if (!valid()) {
            throw const ApiFailure('Academy locked.');
          }
          final base = i * courseBlockSize;
          if (!baseline &&
              i > first &&
              base + courseBlockSize < end &&
              !_pendingRead &&
              permitted()) {
            _pendingRead = true;
            next = handle
                .read(_encryptedSize)
                .then<Uint8List?>(
                  (v) => permitted() ? v : null,
                  onError: (_) => null,
                )
                .whenComplete(() {
                  _pendingRead = false;
                });
          }
          yield Uint8List.sublistView(
            data,
            max(0, start - base),
            min(data.length, end - base),
          );
        }
      } finally {
        await next;
        await handle.close();
      }
    } on FileSystemException {
      throw _damaged;
    }
  }

  // Verification is scoped to this open Academy session. A changed file on disk
  // must pass both the block authenticators and the server SHA-256 again.
  final _verified = <String, DateTime>{};
  Future<bool> _intact(
    Json file,
    bool Function() valid, {
    bool verify = true,
  }) async {
    final path = _blob(file);
    final stat = await path.stat();
    if (stat.type != FileSystemEntityType.file ||
        stat.size != _storedSize(file)) {
      return false;
    }
    if (!verify || _verified[path.path] == stat.modified) {
      return true;
    }
    try {
      final result = await sha256.bind(read(file, 0, _size(file), valid)).first;
      if (result.toString() != file['checksum']) {
        return false;
      }
      _verified[path.path] = stat.modified;
      return true;
    } on ApiFailure {
      return false;
    }
  }

  Future<Map<String, Json>> available(
    Json data,
    bool Function() valid, {
    bool verify = true,
  }) async {
    final found = <String, Json>{};
    for (final asset in _files(data)) {
      if (!valid()) {
        break;
      }
      if (_selected(data, asset) &&
          await _intact(asset, valid, verify: verify)) {
        found[asset['slot']] = asset;
      }
    }
    return found;
  }

  Future<int> bytesNeeded(Json data) async {
    int size = 0;
    final seen = <String>{};
    for (final file in _files(data)) {
      if (seen.add(file['checksum']) &&
          !await _intact(file, () => true, verify: false)) {
        size += _storedSize(file);
      }
    }
    return size;
  }

  // One encrypted file per checksum, allowing random access by players and
  // PDFs. A .part is never visible as a downloaded asset. Resume only complete,
  // authenticated blocks and hash all plaintext before publication.
  Future<void> _receive(
    Json file,
    bool Function() valid,
    Future<Uint8List> Function(int start, int end) fetch,
    Future<void> Function(int bytes) checkpoint,
  ) async {
    final size = _size(file);
    final part = _blob(file, partial: true);
    final output = _blob(file);
    final sink = _Checksum();
    final digest = sha256.startChunkedConversion(sink);
    final handle = await part.open(mode: FileMode.append);
    try {
      int offset = 0;
      final previous = await handle.length();
      await handle.setPosition(0);
      while (offset < size &&
          (offset ~/ courseBlockSize + 1) * _encryptedSize <= previous) {
        if (!valid()) {
          throw const ApiFailure('Transfer cancelled.');
        }
        try {
          final block = await _decode(
            file,
            offset ~/ courseBlockSize,
            await handle.read(_encryptedSize),
          );
          digest.add(block);
          offset += block.length;
        } on ApiFailure {
          break;
        }
      }
      final startAt = (offset ~/ courseBlockSize) * _encryptedSize;
      await handle.truncate(startAt);
      await handle.setPosition(startAt);
      while (offset < size) {
        if (!valid()) {
          throw const ApiFailure('Transfer cancelled.');
        }
        await checkpoint(offset);
        final end = min(offset + courseBlockSize, size);
        final data = await fetch(offset, end);
        if (data.length != end - offset) {
          throw const ApiFailure('Incomplete course file. Resume to retry.');
        }
        digest.add(data);
        final protected = await windowsOfflineBlock(
          _key,
          'academy/${file["checksum"]}/$size/${offset ~/ courseBlockSize}',
          data,
          true,
        );
        if (!valid()) {
          throw const ApiFailure('Transfer cancelled.');
        }
        await handle.writeFrom(protected);
        offset = end;
      }
      await handle.flush();
    } finally {
      digest.close();
      await handle.close();
    }
    if (file['checksum'] != sink.value) {
      await part.delete();
      throw const ApiFailure(
        'The downloaded file did not match the course. Try saving it again.',
      );
    }
    if (!valid()) {
      throw const ApiFailure('Transfer cancelled.');
    }
    await part.rename(output.path);
    _verified[output.path] = await output.lastModified();
  }

  Future<void> save(
    Json source, {
    String? slot,
    bool? keepOffline,
    Set<String>? excluded,
    required bool Function() valid,
    required Future<Uint8List> Function(Json file, int start, int end) fetch,
    required Future<void> Function(Json file, int index, int bytes) checkpoint,
    required void Function(Json file) onFile,
  }) => _mutate(() async {
    final id = source['id'] as String;
    final course = _entry(id, 'course');
    final staging = _entry(id, 'pending');
    final files = _files(source);
    final expected = source['header']['mimes'] as Map? ?? {};
    if (files.length != expected.length ||
        files.map((f) => f['slot']).toSet().length != files.length ||
        files.any((f) => expected[f['slot']] != f['mime'])) {
      throw const ApiFailure(
        'The server is missing course files. Reload the course before trying again.',
      );
    }
    final prior = await _read(staging) ?? await _read(course);
    final whole = slot == null || (prior != null && prior['selected'] == null);
    final target = <String>{
      if (!whole) ...List<String>.from(prior?['selected'] ?? []),
      ?slot,
    };
    final direct = <String>{
      ...List<String>.from(prior?['direct'] ?? prior?['selected'] ?? []),
      ?slot,
    };
    final omit = Set<String>.of(
      excluded ?? List<String>.from(prior?['excluded'] ?? []).toSet(),
    )..removeAll(direct);
    final manifest = <String, dynamic>{
      'keepOffline': keepOffline ?? (prior?['keepOffline'] == true),
      'checkedAt': DateTime.now().millisecondsSinceEpoch,
      if (direct.isNotEmpty) 'direct': direct.toList(),
      if (whole && omit.isNotEmpty) 'excluded': omit.toList(),
      for (final k in [
        'id',
        'version',
        'course',
        'header',
        'assets',
        'progress',
        'progressVersion',
        'cursor',
        'deck',
      ])
        k: source[k],
      if (!whole) 'selected': target.toList(),
      // Only the digest used to identify this member's local review queue.
      if (source['reviewKey'] is String)
        'reviewQueue': sha256
            .convert(utf8.encode(source['reviewKey']))
            .toString()
      else if (source['reviewQueue'] is String &&
          RegExp(r'^[a-f0-9]{64}$').hasMatch(source['reviewQueue']))
        'reviewQueue': source['reviewQueue'],
    };
    if (!valid()) {
      return;
    }
    await _write(staging, manifest);
    int count = 0;
    for (final file in files.where((a) => _selected(manifest, a))) {
      if (!valid()) {
        return;
      }
      if (!await _intact(file, valid)) {
        await _receive(
          file,
          valid,
          (start, end) => fetch(file, start, end),
          (done) => checkpoint(file, count, done),
        );
      }
      if (!valid()) {
        return;
      }
      onFile(file);
      count++;
    }
    if (!valid()) {
      return;
    }
    await _write(course, manifest);
    await staging.delete();
    if (prior != null) {
      await _collect();
    }
  });
}
