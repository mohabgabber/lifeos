import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/music.dart';
import 'package:lifeos/windows_music.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:just_audio/just_audio.dart' as ja;

const _part = 1048576;
String _key(String id) =>
    sha256.convert(utf8.encode('music/phone/$id')).toString();

class _Downloads extends LedgerApi {
  final starts = <(String, int)>[];
  final first = Completer<Uint8List>();
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/music/access') {
      return {
        'member': 'demo',
        'device': 'phone',
        'restricted': true,
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/music/library') {
      return {
        'items': [
          {
            'kind': 'settings',
            'data': {'wifiOnly': false},
          },
          {
            'kind': 'progress',
            'parent': 'a',
            'data': {'played': true},
          },
          for (final id in ['a', 'b', 'c'])
            {
              'id': id,
              'kind': 'track',
              'created': '2026-01-02',
              'data': {
                'title': 'Song $id',
                'artist': 'River',
                'album': 'Clouds',
              },
              'files': {
                'original': {'id': 'file-$id', 'size': 2 * _part},
              },
            },
        ],
        'used': 0,
      };
    }
    if (path == 'v1/music/stream') {
      return {
        'file': "file-${body['id']}",
        'size': 2 * _part,
        'path': body['id'],
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(minutes: 15))
            .toIso8601String(),
      };
    }
    return {};
  }

  @override
  Future<Uint8List> musicBytes(
    String path, {
    int? start,
    int? end,
    int? expected,
  }) async {
    starts.add((path, start!));
    if (starts.length == 1) return first.future;
    return Uint8List(end! - start + 1);
  }
}

void main() {
  test(
    'An offline checkpoint never replaces a different listening history',
    () {
      final note = <String, dynamic>{
        'previousPosition': 120,
        'previousAt': 'Monday',
        'position': 172,
        'playedAt': 'Tuesday',
        'played': false,
      };
      final server = <String, dynamic>{
        'position': 120,
        'playedAt': 'Monday',
        'favorite': true,
      };
      expect(musicResumeOverlay(server, note), {
        ...server,
        'position': 172,
        'playedAt': 'Tuesday',
        'played': false,
      });
      for (final update in [
        {'position': 150},
        {'playedAt': 'Wednesday'},
        {'played': true},
      ]) {
        final changed = {...server, ...update};
        expect(musicResumeOverlay(changed, note), same(changed));
      }
      expect(musicResumeOverlay({}, note), isEmpty);
      expect(server['position'], 120);
    },
  );

  test('Retry delay respects server dates as well as seconds', () {
    expect(transferRetryDelay('13'), 13);
    expect(
      transferRetryDelay(
        'Thu, 01 Jan 2026 00:00:25 GMT',
        now: DateTime.utc(2026),
      ),
      25,
    );
    expect(transferRetryDelay('n/a'), 0);
  });
  test('Episode snapshots queue imports before exact recording revisions', () {
    final episodes = [
      for (var i = 1; i <= 100; i++)
        <String, dynamic>{'kind': 'episode', 'id': '$i'},
    ];
    final order = [for (final t in episodes) "episode/${t['id']}"];
    final queue = musicDownloadPlan(episodes, order, {});
    expect(queue['73']?.slot, 'pending');
    expect(queue.length, 100);
    expect(musicDownloadPlan(episodes.take(10), order, {}).length, 10);
    expect(musicDownloadPlan(episodes, ['stale-file'], {}), isEmpty);
  });
  test('Windows podcast recovery checks output before counting retries', () {
    final policy = WindowsPodcastRecovery()..start();
    final start = DateTime.utc(2026, 1, 1);
    PodcastRepair sample(
      int seconds, {
      ja.ProcessingState state = ja.ProcessingState.ready,
      bool missing = false,
      bool playing = true,
      int stall = 0,
    }) => policy.check(
      start.add(Duration(seconds: seconds)),
      state: state,
      playing: playing,
      stalledSeconds: stall,
      outputMissing: missing,
    );

    // A disappeared endpoint, a recovered signal, then a real decoder failure
    // in the same 45 seconds must not strand the listener in a paused state.
    expect(sample(0, missing: true), PodcastRepair.reopen);
    expect(sample(1), PodcastRepair.ignore);
    expect(sample(2, missing: true, playing: false), PodcastRepair.ignore);
    expect(sample(4, state: ja.ProcessingState.idle), PodcastRepair.reopen);
    expect(
      sample(5, state: ja.ProcessingState.buffering, stall: 17),
      PodcastRepair.ignore,
    );
    expect(
      sample(6, state: ja.ProcessingState.buffering, stall: 18),
      PodcastRepair.reopen,
    );
    expect(sample(9), PodcastRepair.ignore);
    expect(sample(45, missing: true), PodcastRepair.reopen);
    expect(sample(46, missing: true), PodcastRepair.pause);
    expect(policy.needsFreshSource, isTrue);
    expect(sample(100, state: ja.ProcessingState.idle), PodcastRepair.ignore);
    policy.start();
    expect(policy.needsFreshSource, isFalse);
    expect(sample(101, missing: true), PodcastRepair.reopen);
    policy.armed = false;
    expect(sample(102, state: ja.ProcessingState.idle), PodcastRepair.ignore);
  });
  test('Podcast output ignores ordinary gaps and avoids looping on digital silence', () {
    final watch = PodcastOutputWatch()..reset(start: 1700);
    for (int i = 1; i < 6; i++) {
      expect(watch.read(1700 + i * 2, 3), isNull);
    }
    expect(watch.read(1712, 1), isNull);
    for (int i = 1; i < 6; i++) {
      expect(watch.read(1712 + i * 2, 3), isNull);
    }
    expect(watch.read(1724, 3), 1712);
    watch.reset(start: 1712);
    for (int i = 1; i < 9; i++) {
      expect(watch.read(1712 + i * 2, 3), isNull);
    }
    expect(watch.read(1800, 1), isNull);
    expect(watch.read(1801, 2), isNull);
    for (int i = 1; i < 10; i++) {
      expect(watch.read(1801 + i * 2, 3), isNull);
    }
  });
  test('Windows output recovery preserves a podcast start and ignores mute or unknown', () {
    final watch = MusicOutputWatch()..reset(start: 1939);
    expect(watch.windowsSample(1941, WindowsOutput.missing), isNull);
    expect(watch.windowsSample(1943, WindowsOutput.missing), isNull);
    expect(watch.windowsSample(1945, WindowsOutput.missing), 1939);
    for (final state in [WindowsOutput.muted, WindowsOutput.unknown]) {
      watch.windowsSample(1947, WindowsOutput.active);
      watch.windowsSample(1949, WindowsOutput.missing);
      expect(watch.windowsSample(1951, state), isNull);
      for (var i = 0; i < 4; i++) {
        expect(
          watch.windowsSample(1953 + i * 2.0, WindowsOutput.missing),
          isNull,
        );
      }
    }
    watch.windowsSample(1960, WindowsOutput.active);
    watch.windowsSample(1962, WindowsOutput.missing);
    watch.windowsSample(1964, WindowsOutput.missing);
    watch.windowsSample(1966, WindowsOutput.active);
    watch.windowsSample(1968, WindowsOutput.missing);
    watch.windowsSample(1970, WindowsOutput.missing);
    expect(watch.windowsSample(1972, WindowsOutput.missing), 1966);
  });
  test('Android recovers only after confirmed loss of active output', () {
    final watch = MusicOutputWatch();
    for (var i = 0; i < 6; i++) {
      expect(watch.sample(i.toDouble(), output: false), isNull);
    }
    expect(watch.sample(44, output: true), isNull);
    expect(watch.sample(46, output: false), isNull);
    expect(watch.sample(48, output: false), isNull);
    expect(watch.sample(50, output: false), 44);
    expect(watch.sample(52, output: false), isNull);
    watch.sample(54, output: true);
    watch.sample(56, output: false);
    watch.reset();
    for (var i = 0; i < 4; i++) {
      expect(watch.sample(58.0 + i, output: false), isNull);
    }
  });

  testWidgets(
    'Remove a downloaded song from its recording menu without deleting the song',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(420, 900));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final api = _Downloads()..token = 'session';
      api.rememberSection('music', 'Songs');
      FlutterSecureStorage.setMockInitialValues({});
      final messenger = tester.binding.defaultBinaryMessenger;
      const bridge = MethodChannel('lifeos/cinema');
      final deleted = <String>[];
      messenger.setMockMethodCallHandler(bridge, (call) async {
        if (call.method == 'musicDownloads') {
          return {_key('file-a'): 2 * _part};
        }
        if (call.method == 'delete') {
          deleted.add(call.arguments['id'] as String);
        }
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(bridge, null));
      await tester.pumpWidget(
        MaterialApp(
          home: MusicScreen(
            api: api,
            exit: () async {},
            logout: () async {},
            clear: null,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.textContaining('Played'), findsNothing);
      await tester.tap(find.byTooltip('Recording details').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Remove download'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Remove download').last);
      await tester.pumpAndSettle();
      expect(deleted, [_key('file-a')]);
      expect(find.text('Song a'), findsOneWidget);
      expect(
        await LedgerApi.storage.read(key: _key('excluded')),
        jsonEncode(['a']),
      );
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );
  testWidgets(
    'Music pauses after the active block, then restores remaining files on a new screen',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(360, 780));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final api = _Downloads()..token = 'session';
      api.transfers.parallel = 1;
      FlutterSecureStorage.setMockInitialValues({
        _key('downloads'): jsonEncode(['file-a', 'file-b', 'file-c']),
      });
      final bytes = {_key('file-a'): 2 * _part};
      final messenger = tester.binding.defaultBinaryMessenger;
      const network = MethodChannel('dev.fluttercommunity.plus/connectivity');
      messenger.setMockMethodCallHandler(
        network,
        (call) async => <String>['wifi'],
      );
      addTearDown(() => messenger.setMockMethodCallHandler(network, null));
      const bridge = MethodChannel('lifeos/cinema');
      messenger.setMockMethodCallHandler(bridge, (call) async {
        if (call.method == 'musicDownloads') {
          return {
            for (final k in (call.arguments['tracks'] as Map).keys)
              if (bytes.containsKey(k)) k: bytes[k],
          };
        }
        if (call.method == 'store') {
          bytes[call.arguments['id'] as String] =
              ((call.arguments['part'] as int) + 1) * _part;
        }
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(bridge, null));
      Future<void> open() async {
        await tester.pumpWidget(
          MaterialApp(
            home: MusicScreen(
              api: api,
              exit: () async {},
              logout: () async {},
              clear: null,
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(find.text('Paused · 2 left'), findsOneWidget);
        await tester.tap(find.byTooltip('Resume downloads'));
        await tester.pumpAndSettle();
      }

      await open();
      // Wait for actual block admission. A visible pause control alone does
      // not imply that the guarded range request has started.
      for (int i = 0; i < 20 && api.starts.isEmpty; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(api.starts, [('b', 0)]);
      await tester.tap(find.byTooltip('Pause downloads'));
      api.first.complete(Uint8List(_part));
      await tester.pumpAndSettle();
      expect(api.starts, [('b', 0)]);
      expect(find.text('1.0 MB / 2.0 MB'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
      await open();
      for (int i = 0; i < 20 && api.starts.length < 4; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      await tester.pumpAndSettle();
      expect(api.starts, [('b', 0), ('b', _part), ('c', 0), ('c', _part)]);
      expect(find.byTooltip('Resume downloads'), findsNothing);
      expect(await LedgerApi.storage.read(key: _key('downloads')), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );
}
