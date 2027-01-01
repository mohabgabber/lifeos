import 'dart:io';
import 'dart:ffi' as ffi;
import 'dart:isolate';
import 'dart:math';
import 'dart:typed_data';

import 'windows_space.dart';

import 'package:just_audio/just_audio.dart' as ja;
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'windows_offline_block.dart';

enum WindowsOutput { unknown, missing, active, muted }

WindowsOutput _readWindowsOutput() {
  final query = ffi.DynamicLibrary.executable()
      .lookupFunction<ffi.Int32 Function(), int Function()>(
        'LifeOSAudioOutput',
      );
  return switch (query()) {
    0 => WindowsOutput.missing,
    1 => WindowsOutput.active,
    2 => WindowsOutput.muted,
    _ => WindowsOutput.unknown,
  };
}

Future<WindowsOutput> windowsOutput() async {
  if (!Platform.isWindows) {
    return WindowsOutput.unknown;
  }
  try {
    return await Isolate.run(_readWindowsOutput);
  } catch (_) {
    // A missing plugin or inaccessible endpoint is not evidence of lost output.
    return WindowsOutput.unknown;
  }
}

// The optional pause trimmer samples only this process's render meter on
// a worker. Missing support must never interrupt ordinary playback.
int _readPodcastGap() => ffi.DynamicLibrary.executable()
    .lookupFunction<ffi.Int32 Function(), int Function()>('LifeOSPodcastGap')();
Future<int> windowsPodcastGap() async {
  if (!Platform.isWindows) {
    return -1;
  }
  try {
    return await Isolate.run(_readPodcastGap);
  } catch (_) {
    return -1;
  }
}

int _readPodcastLevel() => ffi.DynamicLibrary.executable()
    .lookupFunction<ffi.Int32 Function(), int Function()>(
      'LifeOSPodcastLevel',
    )();
Future<(int, double)> windowsPodcastLevel() async {
  if (!Platform.isWindows) {
    return (-1, 0.0);
  }
  try {
    final value = await Isolate.run(_readPodcastLevel);
    if (value >= 4 && value <= 65539) {
      return (1, (value - 4) / 65535);
    }
    return (value, 0.0);
  } catch (_) {
    return (await windowsPodcastGap(), 0.0);
  }
}

const _chunk = 1048576;
const _overhead = offlineBlockOverhead;

Future<WindowsMusicStore> windowsMusicStore() async => WindowsMusicStore(
  Directory('${(await getApplicationSupportDirectory()).path}/MusicOffline'),
);

class WindowsMusicStore {
  WindowsMusicStore(this.root, {this.scope = 'music'});
  final String scope;
  final Directory root;
  Directory _directory(String id) {
    if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(id)) {
      throw const ApiFailure('Invalid Music cache ID.');
    }
    return Directory('${root.path}/$id');
  }

  Future<Map<String, int>> copies(Map<String, int> sizes) async {
    final found = <String, int>{};
    if (!await root.exists()) {
      return found;
    }
    for (final e in sizes.entries) {
      final dir = _directory(e.key);
      if (!await dir.exists()) {
        continue;
      }
      int offset = 0;
      while (offset < e.value) {
        final file = File('${dir.path}/${offset ~/ _chunk}');
        final count = min(_chunk, e.value - offset);
        if (!await file.exists() || await file.length() != count + _overhead) {
          break;
        }
        offset += count;
      }
      if (offset > 0) {
        found[e.key] = offset;
      }
    }
    return found;
  }

  Future<void> prepare(int expected) async {
    if (!Platform.isWindows) {
      return;
    }
    await root.create(recursive: true);
    if (!await hasWindowsSpace(root.path, expected)) {
      throw const ApiFailure('Check available storage before downloading.');
    }
  }

  Future<void> remove(String id) async {
    final dir = _directory(id);
    if (await dir.exists()) {
      await dir.delete(recursive: true);
    }
  }

  Future<void> put(Json grant, int index, Uint8List data) async {
    final id = grant['id'] as String, size = grant['size'] as int;
    if (grant['app'] != scope ||
        index < 0 ||
        data.isEmpty ||
        data.length != min(_chunk, size - index * _chunk) ||
        grant['until'] <= DateTime.now().millisecondsSinceEpoch) {
      throw const ApiFailure('Audio download interrupted. Resume to retry.');
    }
    final encrypted = await windowsOfflineBlock(
      grant['key'],
      '$scope/$id/$size/$index',
      data,
      true,
    );
    try {
      final dir = await _directory(id).create(recursive: true);
      final path = '${dir.path}/$index';
      final file = await File('$path.tmp').writeAsBytes(encrypted, flush: true);
      await file.rename(path);
    } on FileSystemException {
      throw const ApiFailure(
        'Unable to save offline music. Check free disk space and folder permissions, then resume.',
      );
    }
  }

  Stream<Uint8List> read(
    Json grant,
    int start,
    int end,
    bool Function() valid,
  ) async* {
    final id = grant['id'] as String, size = grant['size'] as int;
    final dir = _directory(id);
    for (int index = start ~/ _chunk; index * _chunk < end; index++) {
      if (!valid()) {
        throw const ApiFailure('Offline access expired.');
      }
      final Uint8List data;
      try {
        final file = File('${dir.path}/$index');
        if (await file.length() !=
            min(_chunk, size - index * _chunk) + _overhead) {
          throw const FormatException();
        }
        final bytes = await file.readAsBytes();
        data = await windowsOfflineBlock(
          grant['key'],
          '$scope/$id/$size/$index',
          bytes,
          false,
        );
      } catch (_) {
        throw const ApiFailure(
          'Offline copy damaged. Remove it and download again.',
        );
      }
      if (!valid()) {
        throw const ApiFailure('Offline access expired.');
      }
      final base = index * _chunk;
      yield Uint8List.sublistView(
        data,
        max(start - base, 0),
        min(end - base, data.length),
      );
    }
  }
}

// just_audio uses its loopback proxy for range requests on Windows.
// ignore: experimental_member_use
class WindowsMusicSource extends ja.StreamAudioSource {
  WindowsMusicSource(this.store, this.grant, this.valid, {super.tag});
  final WindowsMusicStore store;
  final Json grant;
  final bool Function() valid;
  @override
  // ignore: experimental_member_use
  Future<ja.StreamAudioResponse> request([int? start, int? end]) async {
    final size = grant['size'] as int, from = start ?? 0;
    final until = min(end ?? size, size);
    if (!valid() || from < 0 || from > until) {
      throw const ApiFailure('Offline audio unavailable.');
    }
    // ignore: experimental_member_use
    return ja.StreamAudioResponse(
      sourceLength: size,
      contentLength: until - from,
      offset: start,
      stream: store.read(grant, from, until, valid),
      contentType: grant['mime'] as String,
    );
  }
}
