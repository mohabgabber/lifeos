import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';

import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/media_connect.dart';
import 'package:lifeos/media_room.dart';
import 'package:lifeos/music.dart' show musicPlaybackLevel, speechLevel;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

class _RecoveryApi extends LedgerApi {
  bool appLocked = false;
  String app = 'music';
  int grants = 0;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    expect(path, 'v1/$app/access');
    grants++;
    return {'member': 'fixture', 'pinEnabled': appLocked, 'locked': appLocked};
  }
}

void main() {
  test('music loudness respects album gain, peak, and envelope headroom', () {
    double output(Json tags, {bool album = false, List? wave}) =>
        musicPlaybackLevel(
          volume: .5,
          metadata: tags,
          continuousAlbum: album,
          envelope: wave,
        );
    final tags = <String, dynamic>{
      'gain': 9,
      'peak': .8,
      'albumGain': -4,
      'albumPeak': 1,
    };
    expect(output(tags), closeTo(.557, .001));
    expect(output(tags, album: true), closeTo(.281, .001));
    expect(output({'gain': 12}), lessThan(.5));
    expect(output({}, wave: List.filled(120, .99)), lessThan(output({})));
    expect(output({}, wave: List.filled(120, 0)), output({}));
  });

  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  test('Repeated recording keeps the playing occurrence during reorder', () {
    final ids = queueOccurrences(
      ['a', 'a', 'b'],
      ['a', 'b', 'a'],
      ['first', 'other', 'second'],
      currentIndex: 2,
      newIndex: 0,
    );
    expect(ids, ['second', 'first', 'other']);
    final extra = queueOccurrences(['a', 'a', 'a', 'b'], ['a', 'a', 'b'], ids);
    expect(extra.toSet(), hasLength(4));
    expect(extra.last, 'other');
  });
  test('Rewind is graduated and bounded by the original checkpoint', () {
    expect(contextRewind(125, const Duration(seconds: 25)), 0);
    expect(contextRewind(125, const Duration(minutes: 5)), 3);
    expect(contextRewind(125, const Duration(days: 3)), closeTo(20, 0.0001));
    expect(contextRewind(8, const Duration(days: 12)), 8);
    expect(
      contextRewind(125, const Duration(hours: 12)),
      inExclusiveRange(3, 20),
    );
  });
  test(
    'Host requires no code and a temporary failure retains the room',
    () async {
      final calls = <Json>[];
      var offline = false;
      final room = MediaRoom(
        'Listen',
        (body) async {
          calls.add(body);
          if (offline) throw const ApiFailure('Disconnected', 0, true);
          return {
            'host': true,
            'code': 'fixture',
            'item': 'a',
            'people': [],
            'reactions': [],
          };
        },
        () => {'item': 'a', 'ready': true},
        (_) async {},
      );
      addTearDown(room.dispose);
      await room.command('join', code: '  ');
      expect(calls, isEmpty);
      await Future.wait([room.command('start'), room.command('start')]);
      expect(calls, hasLength(1));
      expect(calls.single['code'], '');
      offline = true;
      await room.command('publish');
      expect(room.joined, isTrue);
      expect(room.error, contains('Reconnecting'));
      offline = false;
      await room.command('publish');
      expect(room.error, isEmpty);
      await room.command('leave');
      expect(room.joined, isFalse);
    },
  );
  test('Windows speech leveling leaves noise alone and bounds gain', () {
    expect(speechLevel(1, 0, .8), 1);
    expect(speechLevel(1, .01, .8), 1);
    expect(speechLevel(1, .15, .8), greaterThan(1));
    expect(speechLevel(1, .98, .8), lessThan(1));
    var gain = 1.0;
    for (var i = 0; i < 120; i++) {
      gain = speechLevel(gain, .05, .7);
    }
    expect(gain, lessThanOrEqualTo(1.32));
  });
  test('Only valid media headers promote an unbuffered metadata range', () {
    const block = 1048576;
    final mp4 = Uint8List.fromList([
      0,
      0,
      0,
      8,
      ...ascii.encode('ftyp'),
      0,
      32,
      0,
      0,
      ...ascii.encode('mdat'),
    ]);
    expect(playbackMetadataBlock(mp4, 4 * block), 2 * block);
    expect(playbackMetadataBlock(mp4, 2 * block), isNull);
    mp4.setRange(12, 16, ascii.encode('moov'));
    expect(playbackMetadataBlock(mp4, 4 * block), isNull);
    final tagged = Uint8List.fromList([
      ...ascii.encode('ID3'),
      4,
      0,
      0,
      1,
      0,
      0,
      0,
    ]);
    expect(playbackMetadataBlock(tagged, 4 * block), 2 * block);
    tagged[9] = 255;
    expect(playbackMetadataBlock(tagged, 4 * block), isNull);
  });
  test('Transfer speed resets after a restart or a network gap', () {
    final meter = TransferReadings();
    Json row(int bytes, int time) => meter.update({
      'app': 'music',
      'kind': 'rss',
      'state': 'running',
      'bytes': bytes,
    }, time);
    expect(row(0, 1000)['rate'], 0);
    expect(row(4000, 2000)['rate'], 4000);
    expect(row(6000, 3000)['rate'], 3440);
    expect(row(8000, 4000)['samples'], hasLength(3));
    expect(row(9000, 30000)['samples'], isEmpty);
    expect(row(10, 31000)['rate'], 0);
    final waiting = meter.update({
      'app': 'music',
      'kind': 'rss',
      'state': 'queued',
    }, 32000);
    expect(waiting['waitingFor'], contains('feed refresh'));
  });
  test('Receiver adopts once when the acceptance reply is lost', () async {
    final snapshot = <String, dynamic>{
      'queue': {
        'ids': ['one'],
        'index': 0,
        'position': 4.0,
      },
      'duration': 10,
      'speed': 1,
      'playing': true,
    };
    String stage = 'prepare';
    var commits = 0;
    final controller = MediaConnect(
      label: 'Android',
      enabled: () => true,
      sample: () => commits == 0
          ? null
          : {
              ...snapshot,
              'queue': {
                'ids': ['one'],
                'index': 0,
                'position': 4.4,
              },
            },
      send: (body) async {
        switch (body['action']) {
          case 'ready':
            stage = 'commit';
          case 'accepted':
            stage = 'verify';
            throw TimeoutException('reply lost');
          case 'confirmed':
            stage = 'done';
        }
        return {
          'device': 'phone',
          'owner': stage == 'verify' || stage == 'done' ? 'phone' : 'pc',
          'session': stage == 'verify' || stage == 'done' ? 'new' : 'old',
          'state': snapshot,
          'devices': [],
          if (stage != 'done')
            'transfer': {
              'nonce': 'n',
              'to': 'phone',
              'stage': stage,
              'state': snapshot,
            },
        };
      },
      apply: (_) async {},
      changed: () {},
      prepare: (_) async {},
      release: () async {},
      resume: () async {},
      commit: (_) async {
        commits++;
      },
      discard: () async {},
      message: (_) {},
    );
    addTearDown(controller.clear);
    for (var i = 0; i < 4; i++) {
      await controller.poll();
    }
    expect(stage, 'done');
    expect(commits, 1);
    expect(controller.moving, isFalse);
  });
  test('Remote discovery does not load the local decoder and paused time does not advance', () async {
    final calls = <Json>[];
    int prepared = 0;
    final controller = MediaConnect(
      label: 'Phone',
      enabled: () => true,
      sample: () => null,
      send: (body) async {
        calls.add(body);
        return {
          'session': 's',
          'device': 'phone',
          'owner': 'pc',
          'item': 'a',
          'occurrence': 'key',
          'devices': [],
          'state': {
            'queue': {'position': 120},
            'duration': 200,
            'playing': false,
            'speed': 1,
          },
        };
      },
      apply: (_) async {},
      changed: () {},
      prepare: (_) async {
        prepared++;
      },
      release: () async {},
      resume: () async {},
      commit: (_) async {},
      discard: () async {},
      message: (_) {},
    );
    addTearDown(controller.clear);
    await controller.poll();
    expect(controller.remote, isTrue);
    expect(controller.position, 120);
    expect(prepared, 0);
    await controller.command('pause');
    final pause = calls.firstWhere((e) => e['action'] == 'pause');
    expect(pause['session'], 's');
    expect(pause['occurrence'], 'key');
  });
  test('Overlapping device snapshots retain direct files and preserve removed source members', () {
    final selection = OfflineSelections();
    selection.select('', ['a']);
    selection.select('mix1', ['a', 'b', 'c']);
    selection.select('mix2', ['b', 'd'], keep: true);
    selection.select('mix2', ['b', 'e'], keep: true);
    expect(selection.remove('mix1'), {'c'});
    expect(selection.claimed('a'), isTrue);
    expect(selection.claimed('d'), isTrue);
    expect(selection.exclude('b'), isTrue);
    selection.select('mix2', ['b'], keep: true);
    expect(selection.claimed('b'), isFalse);
    expect(selection.remove('mix2'), {'d', 'e'});
  });
  test('Verify offsets, total size and open-ended or malformed ranges', () {
    expect(validTransferRange('bytes 3-6/8', 3, 6, 8), isTrue);
    for (final h in [
      'bytes 2-5/8',
      'bytes 3-6/7',
      'bytes 3-6/*',
      'bytes 3-6/6',
      '',
    ]) {
      expect(validTransferRange(h, 3, 6, 8), isFalse);
    }
  });
  test('Ignored range is consumed sequentially from one response', () async {
    int requests = 0;
    final api =
        LedgerApi(
            client: MockClient((r) async {
              requests++;
              return http.Response.bytes([1, 2, 3, 4, 5, 6], 200);
            }),
          )
          ..origin = 'https://fixture.test'
          ..token = 'test';
    final path = '/api/v1/music/file/${'a' * 43}';
    expect(await api.musicBytes(path, start: 0, end: 2, expected: 6), [
      1,
      2,
      3,
    ]);
    expect(await api.musicBytes(path, start: 3, end: 5, expected: 6), [
      4,
      5,
      6,
    ]);
    expect(requests, 1);
    api.transfers.clear();
  });
  test('Playback shares a pending block, verifies one fetch, then cancellation stops the job', () async {
    final q = LedgerApi().transfers;
    addTearDown(q.clear);
    final job = q.startJob(
      'music',
      'download',
      'Private title',
      total: 4,
      chunks: true,
      resource: 'item',
      revision: 'file',
    );
    expect(job.row['label'], isNot(contains('Private title')));
    final barrier = Completer<Uint8List>();
    int requests = 0;
    Future<Uint8List> get(int a, int b) {
      requests++;
      return barrier.future;
    }

    final save = job.block(0, 4, get);
    final play = job.play(1, 3, get, () => true).first;
    barrier.complete(Uint8List.fromList([1, 2, 3, 4]));
    expect(await save, [1, 2, 3, 4]);
    expect(await play, [2, 3]);
    expect(requests, 1);
    job.action('cancel');
    await expectLater(job.checkpoint(), throwsA(isA<ApiFailure>()));
  });
  test(
    'Duplicate queue requests coalesce within an account and version',
    () async {
      final api = LedgerApi()..token = 'account1';
      final queue = api.transfers;
      addTearDown(queue.clear);
      int started = 0;
      Future<int> run() => queue.run(
        'learning',
        'download',
        'Offline course',
        (job) async {
          started++;
          job.report(12);
          return 12;
        },
        resource: 'course',
        revision: 'edition',
        total: 12,
        chunks: true,
      );
      expect(await Future.wait([run(), run()]), [12, 12]);
      expect(started, 1);
      api.token = 'account2';
      expect(queue.local, isEmpty);
      expect(await run(), 12);
      expect(started, 2);
    },
  );
  test('A metered or slow transfer yields capacity and memory pressure suppresses prefetch', () {
    final q = LedgerApi().transfers;
    addTearDown(q.clear);
    q.observeRange(1048576, const Duration(seconds: 7));
    expect(q.capacity, 1);
    for (int i = 0; i < 20; i++) {
      q.observeRange(1048576, const Duration(milliseconds: 200));
    }
    expect(q.capacity, 3);
    q.lowMemory();
    expect(q.capacity, 1);
  });
  test('A second app gets a slot during an album download. Play promotes the selected episode', () {
    final q = LedgerApi().transfers..parallel = 2;
    addTearDown(q.clear);
    final jobs = [
      for (int i = 0; i < 100; i++)
        q.startJob(
          'music',
          'download',
          'Protected',
          resource: 'episode-$i',
          chunks: true,
        ),
    ];
    final course = q.startJob(
      'learning',
      'download',
      'Course',
      resource: 'course',
      chunks: true,
    );
    expect(q.admit(jobs.first), isTrue);
    expect(q.admit(course), isTrue);
    expect(q.admit(jobs[72]), isFalse);
    q.promote('music', 'episode-72');
    expect(q.admit(jobs[72]), isTrue);
    expect(q.admit(course), isTrue);
    jobs[72].action('pause');
    expect(q.admit(jobs[72]), isFalse);
  });
  test('Academy resumes only with a fresh unlocked account grant', () async {
    final source = _RecoveryApi()..token = 'academy';
    await source.transfers.ready();
    source.transfers.startJob(
      'learning',
      'download',
      'Private title',
      resource: 'course',
      revision: 'rev1',
      chunks: true,
      total: 30,
    );
    await source.exclusiveStorage(() async {});
    for (final locked in [true, false]) {
      final target = _RecoveryApi()
        ..token = 'academy'
        ..app = 'learning'
        ..appLocked = locked;
      final queue = target.transfers;
      await queue.ready();
      expect(queue.pendingResources('learning'), {'course'});
      await queue.recover((_) => true, () {});
      expect(queue.recovering.contains('learning'), !locked);
      queue.finishRecovery('learning');
      queue.clear();
    }
    source.transfers.clear();
  });
  test('A restarted device rechecks the correct account and ignores paused and protected jobs', () async {
    final initial = _RecoveryApi()..token = 'member';
    final q = initial.transfers;
    await q.ready();
    final job = q.startJob(
      'music',
      'download',
      'Private title',
      resource: 'abc',
      revision: 'file1',
      chunks: true,
      total: 10,
    );
    job.action('pause');
    await initial.exclusiveStorage(() async {});
    final paused = _RecoveryApi()..token = 'member';
    await paused.transfers.ready();
    expect(paused.transfers.dormant.single['state'], 'paused');
    await paused.transfers.recover((_) => true, () {});
    expect(paused.grants, 0);
    job.action('resume');
    await initial.exclusiveStorage(() async {});
    final blocked = _RecoveryApi()
      ..token = 'member'
      ..appLocked = true;
    await blocked.transfers.ready();
    await blocked.transfers.recover((_) => true, () {});
    expect(blocked.grants, 1);
    expect(blocked.transfers.recovering, isEmpty);
    final allowed = _RecoveryApi()..token = 'member';
    await allowed.transfers.ready();
    await allowed.transfers.recover((_) => true, () {});
    expect(allowed.transfers.recovering, {'music'});
    final stranger = _RecoveryApi()..token = 'other';
    await stranger.transfers.ready();
    expect(stranger.transfers.dormant, isEmpty);
    for (final a in [initial, paused, blocked, allowed, stranger]) {
      a.transfers.clear();
    }
  });
  test('A corrupt partial cannot be published as a complete file', () {
    const digest =
        'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad';
    final valid = TransferDigest(digest)
      ..accept(Uint8List.fromList([97, 98]))
      ..accept(Uint8List.fromList([99]));
    expect(valid.verify(), isTrue);
    final wrong = TransferDigest(digest)
      ..accept(Uint8List.fromList([97, 98, 100]));
    expect(wrong.verify(), isFalse);
  });

  test('A changed range identity is rejected before combining bytes', () async {
    var count = 0;
    final api =
        LedgerApi(
            client: MockClient((r) async {
              final first = count++ == 0;
              if (!first) expect(r.headers['If-Match'], '"one"');
              return http.Response.bytes(
                [1, 2],
                206,
                headers: {
                  'content-range': first ? 'bytes 0-1/4' : 'bytes 2-3/4',
                  'etag': first ? '"one"' : '"two"',
                },
              );
            }),
          )
          ..origin = 'https://fixture.test'
          ..token = 'test';
    addTearDown(api.transfers.clear);
    final path = '/api/v1/music/file/${'b' * 43}';
    await api.musicBytes(path, start: 0, end: 1, expected: 4);
    await expectLater(
      api.musicBytes(path, start: 2, end: 3, expected: 4),
      throwsA(isA<ApiFailure>().having((e) => e.code, 'status', 412)),
    );
  });
  test('An authorized seek range survives a restart and the last block stays uncommitted', () async {
    final q = LedgerApi().transfers;
    addTearDown(q.clear);
    const part = 1048576;
    final store = <int, Uint8List>{};
    DeviceTransfer create() =>
        q.startJob(
            'music',
            'download',
            'Audio',
            resource: 'recording',
            revision: 'edition',
            chunks: true,
            total: part * 8,
          )
          ..bytes = part
          ..writeStored = (i, b) async {
            store[i] = b;
          }
          ..readStored = (i) async => store[i]!;
    var requests = 0;
    Future<Uint8List> fetch(int a, int b) async {
      requests++;
      return Uint8List(b - a + 1);
    }

    final first = create();
    await first.play(4 * part, 4 * part + 1, fetch, () => true).first;
    await first.play(7 * part, 7 * part + 1, fetch, () => true).first;
    expect(store.keys, [4]);
    final saved = first.record(0);
    first.action('cancel');
    final second = create()..restoreRanges(saved);
    await second.play(4 * part, 4 * part + 1, fetch, () => true).first;
    expect(requests, 2);
  });
  test('Shared verification is bound to a specific session grant', () {
    final bytes = Uint8List.fromList([5, 3, 1]);
    final fingerprint = sha256.convert(bytes);
    final scoped = sha256
        .convert(utf8.encode('offline-file/first/$fingerprint'))
        .toString();
    TransferDigest create(String key) =>
        TransferDigest(null, grant: {'verification': scoped, 'key': key})
          ..accept(bytes);
    expect(create('first').verify(), isTrue);
    expect(create('second').verify(), isFalse);
  });
}
