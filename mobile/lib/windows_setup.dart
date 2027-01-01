import 'dart:async';
import 'dart:io';
import 'dart:isolate';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:http/http.dart' as http;

import 'windows_blocks.dart';
import 'windows_delta.dart';
import 'windows_hash.dart';
import 'windows_space.dart';

export 'windows_blocks.dart' show windowsReleaseKey, verifiedSetupMap;

Future<bool> windowsOnWifiOrEthernet() async {
  final networks = await Connectivity().checkConnectivity().timeout(
    const Duration(seconds: 4),
  );
  return networks.contains(ConnectivityResult.wifi) ||
      networks.contains(ConnectivityResult.ethernet);
}

// Keep CPU-intensive verification of the full installer away from Flutter's
// event queue. Only the path crosses the isolate boundary, never credentials.
Future<String> windowsSetupDigest(String path) => Isolate.run(
  () => setupFileHash(File(path)),
  debugName: 'LifeOS installer verification',
);

Future<void> _trimSetups(String path) => Isolate.run(() => trimOldSetups(path));

// The caller verifies the signed manifest. Only promote matching complete files.
Future<File> downloadWindowsSetup({
  required Uri uri,
  required Directory directory,
  required String token,
  required String digest,
  required int size,
  required bool Function() current,
  required void Function(String state, int received, int rate, String detail)
  report,
  List<SetupBlock>? blocks,
  void Function(int bytes, bool incremental)? onPlan,
  http.Client Function()? createClient,
  Duration backoff = const Duration(seconds: 2),
}) async {
  if (uri.scheme != 'https' ||
      uri.userInfo.isNotEmpty ||
      token.isEmpty ||
      !RegExp(r'^[0-9a-f]{64}$').hasMatch(digest) ||
      size <= 0) {
    throw const FormatException('Invalid installer request');
  }
  void check() {
    if (!current()) {
      throw StateError('Update session changed');
    }
  }

  check();
  await directory.create(recursive: true);
  final file = File('${directory.path}/LifeOS-$digest.exe');
  final part = File('${file.path}.part');
  Future<bool> verified(File candidate) async =>
      await candidate.exists() &&
      await candidate.length() == size &&
      await windowsSetupDigest(candidate.path) == digest;
  final staged = await file.exists() && await file.length() == size;
  Future<void> requireSpace(int bytes) async {
    if (!await hasWindowsSpace(directory.path, bytes)) {
      throw const FileSystemException('Insufficient update storage');
    }
    check();
  }

  report(
    'running',
    staged ? size : 0,
    0,
    staged ? 'Verifying update' : 'Checking installer',
  );
  Future<File> finish(File ready) async {
    await rememberSetupBlocks(ready, blocks);
    check();
    return ready;
  }

  // Keep room for extraction alongside the active installation, including
  // when an existing staged executable has just been reverified.
  if (Platform.isWindows) {
    final program = File(Platform.resolvedExecutable).parent;
    if (!await hasWindowsSpace(program.path, size * 2)) {
      throw const FileSystemException('Insufficient installation storage');
    }
    final resumed = await part.exists() ? await part.length() : 0;
    await requireSpace(staged ? 0 : size - resumed.clamp(0, size));
  }
  if (await verified(file)) {
    check();
    report('complete', size, 0, 'Ready to install');
    return finish(file);
  }
  if (staged) {
    await requireSpace(size);
  }
  if (blocks != null && !await part.exists()) {
    try {
      final ready = await downloadSetupBlocks(
        uri: uri,
        token: token,
        file: file,
        blocks: blocks,
        size: size,
        digest: digest,
        check: check,
        report: report,
        onPlan: onPlan,
        backoff: backoff,
        createClient: createClient,
      );
      if (ready != null) {
        await _trimSetups(file.path);
        return await finish(ready);
      }
    } on FileSystemException {
      // A missing cache or locked source must not strand the update.
    }
    check();
    onPlan?.call(size, false);
    final partial = File('${file.path}.delta.part');
    if (await partial.exists()) {
      await partial.delete();
    }
  }
  for (int attempt = 0; attempt < 4; attempt++) {
    check();
    var received = await part.exists() ? await part.length() : 0;
    if (received >= size) {
      if (await verified(part)) {
        check();
        final result = await part.rename(file.path);
        await _trimSetups(file.path);
        report('complete', size, 0, 'Ready to install');
        return finish(result);
      }
      await part.delete();
      received = 0;
    }
    final client = createClient?.call() ?? http.Client();
    try {
      check();
      report(
        'running',
        received,
        0,
        received > 0 ? 'Resuming download' : 'Connecting',
      );
      final req = http.Request('GET', uri)
        ..followRedirects = false
        ..headers.addAll({
          'Authorization': 'Bearer $token',
          'X-Client': 'windows',
          'X-Ledger': '1',
          'Accept-Encoding': 'identity',
          if (received > 0) 'Range': 'bytes=$received-',
        });
      final res = await client.send(req).timeout(const Duration(seconds: 40));
      check();
      if (res.statusCode == 200) {
        // Some proxies ignore Range. Truncate instead of appending twice.
        received = 0;
      } else if (res.statusCode == 206) {
        if (res.headers['content-range'] !=
            'bytes $received-${size - 1}/$size') {
          throw const FormatException('Unexpected resume range');
        }
      } else if (res.statusCode == 408 || res.statusCode >= 500) {
        throw const HttpException('Server interrupted the update');
      } else {
        throw const FormatException('Update unavailable');
      }
      if (res.contentLength != null && res.contentLength != size - received) {
        throw const FormatException('Installer changed');
      }
      final sink = await part.open(
        mode: received == 0 ? FileMode.write : FileMode.append,
      );
      final watch = Stopwatch()..start();
      final offset = received;
      var last = -350;
      try {
        await for (final chunk in res.stream.timeout(
          const Duration(seconds: 45),
        )) {
          check();
          if (received + chunk.length > size) {
            throw const FormatException('Installer too large');
          }
          await sink.writeFrom(chunk);
          received += chunk.length;
          final ms = watch.elapsedMilliseconds;
          if (ms - last >= 350) {
            report(
              'running',
              received,
              ms < 300 ? 0 : (received - offset) * 1000 ~/ ms,
              'Downloading',
            );
            last = ms;
          }
        }
      } finally {
        await sink.close();
      }
      if (received != size) {
        throw const HttpException('Download interrupted');
      }
      check();
      report('running', size, 0, 'Verifying installer');
      if (!await verified(part)) {
        await part.delete();
        throw const FormatException('Installer verification failed');
      }
      check();
      final result = await part.rename(file.path);
      await _trimSetups(file.path);
      report('complete', size, 0, 'Ready to install');
      return await finish(result);
    } catch (e) {
      check();
      if (attempt >= 3 ||
          !(e is http.ClientException ||
              e is TimeoutException ||
              e is SocketException ||
              e is HttpException)) {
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
  throw StateError('Update interrupted');
}
