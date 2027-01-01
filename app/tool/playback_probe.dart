// Standalone release-mode smoke test. Only use on a disposable Android emulator.
// flutter build apk --release -t tool/playback_probe.dart --target-platform android-x64
// No real account, media, external files or network requests are used.
import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;
import 'dart:typed_data' show Endian;

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/music.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

// --dart-define=PROBE_RENEWAL=true starts with 24-second offline tickets.
// After playback begins, a matching renewal should carry the first track
// through 48 seconds and into the next encrypted file without a restart.
const _renew = bool.fromEnvironment('PROBE_RENEWAL');
const _seconds = int.fromEnvironment('PROBE_SECONDS', defaultValue: 48);
const _samples = 8000 * _seconds;
const _bytes = _samples * 2 + 44;
const _bridge = MethodChannel('lifeos/cinema');
const _ids = ['one', 'two', 'three'];

Uint8List _tone(int hz) {
  final raw = ByteData(_bytes);
  void tag(int at, String name) {
    raw.buffer.asUint8List().setAll(at, ascii.encode(name));
  }

  void short(int at, int value) => raw.setInt16(at, value, Endian.little);
  void long(int at, int value) => raw.setUint32(at, value, Endian.little);
  tag(0, 'RIFF');
  long(4, _bytes - 8);
  tag(8, 'WAVEfmt ');
  long(16, 16);
  short(20, 1);
  short(22, 1);
  long(24, 8000);
  long(28, 16000);
  short(32, 2);
  short(34, 16);
  tag(36, 'data');
  long(40, _bytes - 44);
  for (int i = 0; i < _samples; i++) {
    short(44 + i * 2, (260 * math.sin(2 * math.pi * i * hz / 8000)).round());
  }
  return raw.buffer.asUint8List();
}

class _Fixture extends LedgerApi {
  final expiry = DateTime.now().toUtc().add(const Duration(minutes: 20));
  final key = base64Encode(
    List.generate(32, (_) => math.Random.secure().nextInt(256)),
  );
  final ready = Completer<void>();
  final opened = <String>{};
  bool started = false;
  int? initialDeadline;
  Future<void> checkDescriptor(Map<String, dynamic> fields) async {
    final first = DateTime.now().millisecondsSinceEpoch + 24000;
    final uri = await _bridge.invokeMethod<String>('open', {
      ...fields,
      'until': first,
    });
    Future<bool> renew(Map<String, dynamic> update) async =>
        await _bridge.invokeMethod<bool>('renewMusic', {
          ...fields,
          'uri': uri,
          ...update,
        }) ==
        true;
    if (uri == null ||
        await renew({'key': base64Encode(List.filled(32, 0))}) ||
        await renew({'until': first}) ||
        await renew({'size': _bytes + 1}) ||
        await renew({'uri': '$uri-invalid'}) ||
        !await renew({})) {
      throw StateError(
        'Descriptor renewal accepted inconsistent metadata or failed for the current file.',
      );
    }
    await _bridge.invokeMethod('lock', {'app': 'music'});
    if (await renew({
      'until': DateTime.now().millisecondsSinceEpoch + 1700000,
    })) {
      throw StateError('Revoked descriptor revived');
    }
    debugPrint('PLAYBACK_PROBE descriptor checks passed');
  }

  Future<void> prepare() async {
    token = 'synthetic';
    for (final id in _ids) {
      final fields = {
        'app': 'music',
        'id': sha256.convert(utf8.encode('music/probe/$id')).toString(),
        'key': key,
        'mime': 'audio/wav',
        'size': _bytes,
        'until': expiry.millisecondsSinceEpoch,
      };
      await _bridge.invokeMethod('prepare', fields);
      await _bridge.invokeMethod('store', {
        ...fields,
        'part': 0,
        'bytes': _tone(200 + _ids.indexOf(id) * 40),
      });
      if (_renew && id == 'one') {
        await checkDescriptor(fields);
      }
    }
  }

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/music/access') {
      return {
        'member': 'probe',
        'device': 'probe',
        'restricted': true,
        'expiresAt': expiry.toIso8601String(),
      };
    }
    if (path == 'v1/music/library') {
      return {
        'used': _bytes * _ids.length,
        'items': [
          for (final id in _ids)
            {
              'id': id,
              'kind': 'track',
              'created': '2026-01-02',
              'data': {
                'title': 'Tone $id',
                'album': 'Probe',
                'artist': 'Probe',
                'duration': _seconds,
              },
              'files': {
                'original': {'id': id, 'size': _bytes},
              },
            },
          {
            'kind': 'playlist',
            'id': 'probe',
            'created': '2026-01-02',
            'data': {'name': 'Probe', 'ids': _ids},
          },
        ],
      };
    }
    if (path == 'v1/music/stream') {
      if (body?['offline'] != true) {
        throw StateError('Must use the encrypted local copy');
      }
      final id = body!['id'] as String;
      final deadline = _renew && !started
          ? DateTime.now().toUtc().add(const Duration(seconds: 24))
          : expiry;
      if (_renew && id == 'one') {
        if (!started) {
          initialDeadline = deadline.millisecondsSinceEpoch;
        }
        debugPrint('PLAYBACK_PROBE offline permission refreshed=$started');
      }
      opened.add(id);
      if (opened.length == 3 && !ready.isCompleted) ready.complete();
      return {
        'file': id,
        'key': this.key,
        'mime': 'audio/wav',
        'size': _bytes,
        'expiresAt': deadline.toIso8601String(),
      };
    }
    if (path == 'v1/music/progress' || path == 'v1/music/stop') {
      if (body?['event'] == 'play') started = true;
      if (_renew &&
          initialDeadline != null &&
          DateTime.now().millisecondsSinceEpoch > initialDeadline!) {
        debugPrint('PLAYBACK_PROBE past initial deadline');
      }
      final status = await const MethodChannel('lifeos/audio-service')
          .invokeMethod<bool>('foreground', 'co.gabber.expenseledger.audio');
      debugPrint('PLAYBACK_PROBE $path $body foreground=$status');
      if (body?['event'] == 'position' && status != true) {
        throw StateError(
          'Playback continued without a media foreground service.',
        );
      }
    }
    return {};
  }
}

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await initializeAudio();
  final api = _Fixture();
  await api.prepare();
  runApp(
    MaterialApp(
      theme: ThemeData.dark(),
      home: MusicScreen(
        api: api,
        exit: () async {},
        logout: () async {},
        clear: null,
      ),
    ),
  );
  await api.ready.future;
  await Future<void>.delayed(const Duration(seconds: 2));
  await startFocusMusic(api, {'id': 'probe'});
}
