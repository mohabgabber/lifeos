import 'dart:async';
import 'dart:io';
import 'dart:isolate';

import 'package:http/http.dart' as http;

import 'windows_blocks.dart';
import 'windows_hash.dart';

// Only inspect our own digest-named setup files. Neither a supplied path nor
// a redirect can change which files get read or where credentials are sent.
final _setupName = RegExp(r'^LifeOS-[0-9a-f]{64}\.exe$');

List<File> _priorSetups(String path) {
  final file = File(path);
  final entries = file.parent
      .listSync(followLinks: false)
      .whereType<File>()
      .where(
        (entry) =>
            entry.uri.pathSegments.last != file.uri.pathSegments.last &&
            _setupName.hasMatch(entry.uri.pathSegments.last),
      )
      .toList();
  entries.sort((a, b) => b.lastModifiedSync().compareTo(a.lastModifiedSync()));
  return entries;
}

// Preserve the previous setup for recovery but avoid adding 300+ MB forever.
void trimOldSetups(String path) {
  try {
    final marker = File('${File(path).parent.path}/last-ready.txt');
    final pinned = marker.existsSync() && marker.lengthSync() <= 96
        ? marker.readAsStringSync().trim()
        : '';
    for (final entry in _priorSetups(path).skip(1)) {
      if (entry.uri.pathSegments.last == pinned) continue;
      entry.deleteSync();
      final cache = File('${entry.path}.blocks');
      if (cache.existsSync()) cache.deleteSync();
    }
  } on FileSystemException {
    // A concurrent installer may hold a previous setup file.
  }
}

// This index is only a hint. A rebuilt installer must still pass the signed
// manifest's whole-file digest, even if the local index is stale or damaged.
Future<void> rememberSetupBlocks(File file, List<SetupBlock>? blocks) async {
  if (blocks == null || blocks.isEmpty) return;
  final cache = File('${file.path}.blocks');
  final temp = File(
    '${cache.path}.${DateTime.now().microsecondsSinceEpoch}.tmp',
  );
  try {
    await temp.create(exclusive: true);
    try {
      await temp.writeAsString(encodeSetupMap(blocks));
      await temp.rename(cache.path);
    } finally {
      if (await temp.exists()) await temp.delete();
    }
  } on FileSystemException {
    // A locked or read-only cache cannot block installation.
  }
}

Future<List<SetupBlock>> _priorIndex(File file) async {
  final cache = File('${file.path}.blocks');
  try {
    if (await FileSystemEntity.type(cache.path, followLinks: false) ==
            FileSystemEntityType.file &&
        await cache.length() <= 54 * 1024) {
      return decodeSetupMap(await cache.readAsString(), await file.length());
    }
  } on FileSystemException {
    // The previous release may have been cleaned during startup.
  } on FormatException {
    // Regenerate a broken index from the existing installer.
  }
  final blocks = await indexSetup(file);
  await rememberSetupBlocks(file, blocks);
  return blocks;
}

Future<(String, Map<String, int>)?> _sourceBlocks(String path) async {
  try {
    final files = _priorSetups(path);
    if (files.isEmpty) return null;
    final old = files.first;
    final blocks = await _priorIndex(old);
    return (old.path, {for (final b in blocks) b.hash: b.start});
  } on FileSystemException {
    return null;
  } on FormatException {
    return null;
  }
}

// An interrupted range can leave a partial or corrupt block. Restart from
// the last verified boundary, preserving earlier local and downloaded blocks.
int _resume(String path, List<SetupBlock> blocks) {
  final partial = File(path);
  if (!partial.existsSync()) return 0;
  final input = partial.openSync();
  try {
    final length = input.lengthSync();
    for (var i = 0; i < blocks.length; i++) {
      final b = blocks[i];
      if (b.end > length ||
          setupBlockHash(input.readSync(b.length)) != b.hash) {
        return i;
      }
    }
    return blocks.length;
  } finally {
    input.closeSync();
  }
}

Future<File?> downloadSetupBlocks({
  required Uri uri,
  required String token,
  required File file,
  required List<SetupBlock> blocks,
  required int size,
  required String digest,
  required void Function() check,
  required void Function(String, int, int, String) report,
  required void Function(int, bool)? onPlan,
  required Duration backoff,
  required http.Client Function()? createClient,
}) async {
  final path = file.path;
  report('running', 0, 0, 'Looking for reusable update files');
  final old = await Isolate.run(() => _sourceBlocks(path));
  check();
  if (old == null) return null;
  final (source, offsets) = old;
  final missing = [for (final b in blocks) !offsets.containsKey(b.hash)];
  var total = 0;
  var requests = 0;
  for (int i = 0; i < blocks.length; i++) {
    if (!missing[i]) continue;
    total += blocks[i].length;
    if (i == 0 || !missing[i - 1]) requests++;
  }
  // Prefer an ordinary transfer if the delta would be too fragmented.
  if (total == 0 || total * 10 >= size * 9 || requests > 64) return null;
  onPlan?.call(total, true);
  final partial = File('$path.delta.part');
  final partialPath = partial.path;
  final input = await File(source).open();
  try {
    for (var attempt = 0; attempt < 4; attempt++) {
      check();
      var index = await Isolate.run(() => _resume(partialPath, blocks));
      check();
      var received = 0;
      for (var i = 0; i < index; i++) {
        if (missing[i]) received += blocks[i].length;
      }
      final start = received;
      report(
        'running',
        received,
        0,
        index > 0 ? 'Resuming update' : 'Reusing unchanged files',
      );
      final client = createClient?.call() ?? http.Client();
      try {
        final output = await partial.open(mode: FileMode.append);
        try {
          final offset = index == 0 ? 0 : blocks[index - 1].end;
          await output.truncate(offset);
          await output.setPosition(offset);
          final timer = Stopwatch()..start();
          var last = -350;
          while (index < blocks.length) {
            check();
            final b = blocks[index];
            if (!missing[index]) {
              await input.setPosition(offsets[b.hash]!);
              final bytes = await input.read(b.length);
              if (bytes.length != b.length) return null;
              await output.writeFrom(bytes);
              index++;
              continue;
            }
            // A single authenticated byte range for each contiguous span.
            var end = b.end;
            while (++index < blocks.length && missing[index]) {
              end = blocks[index].end;
            }
            final req = http.Request('GET', uri)
              ..followRedirects = false
              ..headers.addAll({
                'Authorization': 'Bearer $token',
                'X-Client': 'windows',
                'X-Ledger': '1',
                'Accept-Encoding': 'identity',
                'Range': 'bytes=${b.start}-${end - 1}',
              });
            final res = await client
                .send(req)
                .timeout(const Duration(seconds: 40));
            check();
            if (res.statusCode == 408 || res.statusCode >= 500) {
              throw const HttpException('Update interrupted');
            }
            if (res.statusCode != 206 ||
                res.headers['content-range'] !=
                    'bytes ${b.start}-${end - 1}/$size' ||
                (res.contentLength != null &&
                    res.contentLength != end - b.start)) {
              return null;
            }
            var pos = b.start;
            await for (final bytes in res.stream.timeout(
              const Duration(seconds: 45),
            )) {
              check();
              if (pos + bytes.length > end) return null;
              await output.writeFrom(bytes);
              pos += bytes.length;
              received += bytes.length;
              final ms = timer.elapsedMilliseconds;
              if (ms - last >= 350) {
                report(
                  'running',
                  received,
                  ms < 300 ? 0 : (received - start) * 1000 ~/ ms,
                  'Downloading changes',
                );
                last = ms;
              }
            }
            if (pos != end) {
              throw const HttpException('Incomplete update range');
            }
          }
        } finally {
          await output.close();
        }
        check();
        report('running', total, 0, 'Verifying update');
        if (await partial.length() != size ||
            await Isolate.run(() => setupFileHash(File(partialPath))) !=
                digest) {
          await partial.delete();
          return null;
        }
        check();
        final ready = await partial.rename(path);
        report('complete', total, 0, 'Ready to restart');
        return ready;
      } catch (error) {
        check();
        if (attempt >= 3 ||
            !(error is http.ClientException ||
                error is TimeoutException ||
                error is SocketException ||
                error is HttpException)) {
          rethrow;
        }
        client.close();
        final delay = backoff * (1 << attempt);
        report('waiting', received, 0, 'Reconnecting in ${delay.inSeconds}s');
        await Future<void>.delayed(delay);
      } finally {
        client.close();
      }
    }
  } finally {
    await input.close();
  }
  return null;
}
