import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

const _part = 1048576;
const _member = 'fixture-member';

// Small mono PCM fixtures. One impulse identifies each episode.
Uint8List _episode(int number) {
  final bytes = Uint8List(44 + 1600);
  final words = ByteData.sublistView(bytes);
  void label(int at, String s) => bytes.setAll(at, ascii.encode(s));
  void short(int at, int n) => words.setUint16(at, n, Endian.little);
  void word(int at, int n) => words.setUint32(at, n, Endian.little);
  label(0, 'RIFF');
  word(4, bytes.length - 8);
  label(8, 'WAVEfmt ');
  word(16, 16);
  short(20, 1);
  short(22, 1);
  word(24, 8000);
  word(28, 16000);
  short(32, 2);
  short(34, 16);
  label(36, 'data');
  word(40, 1600);
  short(44, number * 100);
  return bytes;
}

// Blocking the first response lets the saver and player overlap without a
// timing assumption. All requests go through the production API range path.
class _Origin {
  final files = <String, Uint8List>{};
  final starts = <int>[];
  final requested = <String>[];
  final seen = <String>{};
  Completer<void>? hold;
  int transferred = 0;

  LedgerApi connect({String member = _member}) {
    final api =
        LedgerApi(
            client: MockClient((r) async {
              expect(r.url.origin, 'https://fixture.test');
              expect(r.headers['Authorization'], 'Bearer $_member');
              expect(r.method, 'GET');
              final path = r.url.path;
              final source = files[path]!;
              if (!seen.add(path)) expect(r.headers['If-Match'], '"edition"');
              final m = RegExp(r'^bytes=(\d+)-(\d+)$')
                  .firstMatch(r.headers['Range']!)!;
              final a = int.parse(m[1]!), b = int.parse(m[2]!);
              requested.add(path);
              starts.add(a);
              if (hold != null) await hold!.future;
              transferred += b - a + 1;
              return http.Response.bytes(
                Uint8List.sublistView(source, a, b + 1),
                206,
                headers: {
                  'etag': '"edition"',
                  'content-range': 'bytes $a-$b/${source.length}',
                },
              );
            }),
          )
          ..origin = 'https://fixture.test'
          ..token = member;
    api.transfers.parallel = 1;
    addTearDown(api.transfers.clear);
    return api;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));

  test('100 episodes promote 73, share first PCM with saving, then drain the other 99 once', () async {
    final origin = _Origin()..hold = Completer<void>();
    final api = origin.connect();
    final queue = api.transfers;
    await queue.ready();
    String path(int episode) =>
        '/api/v1/music/file/${episode.toString().padLeft(43, '0')}';
    final jobs = <DeviceTransfer>[];
    for (int i = 1; i <= 100; i++) {
      final data = _episode(i);
      origin.files[path(i)] = data;
      jobs.add(
        queue.startJob(
          'music',
          'download',
          'Private episode $i',
          resource: 'episode-$i',
          revision: 'audio-$i',
          total: data.length,
          chunks: true,
          valid: () => api.token == _member,
        ),
      );
    }
    expect(queue.admit(jobs.first), isTrue);
    final target = jobs[72];
    expect(queue.admit(target), isFalse);
    expect(target.order, 72);
    final clock = Stopwatch()..start();
    queue.promote('music', 'episode-73');
    expect(queue.admit(target), isTrue);
    expect(queue.admit(jobs.first), isFalse);
    final priority = clock.elapsedMicroseconds;
    Future<Uint8List> read(int n, int a, int b) =>
        api.musicBytes(path(n), start: a, end: b, expected: jobs[n - 1].total);
    Future<Uint8List> requested(int a, int b) => read(73, a, b);
    final first = target
        .play(0, 46, requested, () => api.token == _member)
        .first;
    final download = target.block(0, target.total, requested);
    await Future<void>.delayed(Duration.zero);
    final pending = origin.requested.toList();
    origin.hold!.complete();
    expect(pending, [path(73)]);
    final header = await first.timeout(const Duration(seconds: 5));
    final firstPcm = clock.elapsedMicroseconds;
    expect(ascii.decode(header.sublist(8, 12)), 'WAVE');
    expect(ByteData.sublistView(header).getInt16(44, Endian.little), 7300);
    expect(await download, origin.files[path(73)]);
    target.report(target.total);
    target.finish('complete');
    expect(queue.admit(jobs.first), isTrue);
    for (final (i, job) in jobs.indexed) {
      if (identical(job, target)) continue;
      expect(queue.admit(job), isTrue);
      final chunk = await job.block(0, job.total, (a, b) => read(i + 1, a, b));
      expect(
        ByteData.sublistView(chunk).getInt16(44, Endian.little),
        (i + 1) * 100,
      );
      job.report(chunk.length);
      job.finish('complete');
    }
    expect(origin.requested.length, 100);
    expect(origin.requested.toSet(), origin.files.keys.toSet());
    expect(origin.transferred, 100 * target.total);
    expect(jobs.every((e) => e.state == 'complete'), isTrue);
    debugPrint(
      'Synthetic queue with 100 episodes, priority $priority µs, first PCM $firstPcm µs, ${origin.transferred} bytes',
    );
  });

  for (final damaged in ['none', 'missing', 'corrupt']) {
    test(
      'Cinema seek across blocks, restart paused, recover $damaged sparse block and verify whole cut',
      () async {
        const size = 12 * _part + 391;
        final source = Uint8List(size);
        for (var i = 0; i < size; i++) {
          source[i] = ((i >> 20) * 31 + (i >> 8) * 17 + i) & 255;
        }
        final expected = sha256.convert(source).toString();
        final origin = _Origin();
        final oldPath = '/api/v1/cinema/play/${'a' * 43}';
        final freshPath = '/api/v1/cinema/play/${'b' * 43}';
        origin.files[oldPath] = origin.files[freshPath] = source;
        final blocks = <int, Uint8List>{};
        DeviceTransfer create(LedgerApi owner) =>
            owner.transfers.startJob(
                'cinema',
                'download',
                'Private movie',
                resource: 'fixture-film',
                revision: 'cut-1',
                chunks: true,
                total: size,
                valid: () => owner.token == _member,
              )
              ..writeStored = (i, bytes) async {
                blocks[i] = Uint8List.fromList(bytes);
              }
              ..readStored = (i) async => blocks[i]!;
        final initial = origin.connect();
        await initial.transfers.ready();
        final first = create(initial);
        Future<Uint8List> fetch(int a, int b) =>
            initial.cinemaBytes(oldPath, start: a, end: b, expected: size);
        await first.storeVerified(0, await first.block(0, size, fetch));
        first.report(_part);
        const start = 9 * _part - 13, end = 9 * _part + 29;
        final view = BytesBuilder(copy: false);
        await for (final chunk in first.play(
          start,
          end,
          fetch,
          () => initial.token == _member,
        )) {
          view.add(chunk);
        }
        expect(view.takeBytes(), source.sublist(start, end));
        expect(origin.starts, [0, 8 * _part, 9 * _part]);
        expect(blocks.keys, orderedEquals([0, 8, 9]));
        expect(blocks.containsKey(12), isFalse);
        first.action('pause');
        await initial.exclusiveStorage(() async {});
        initial.transfers.clear();

        final stranger = origin.connect(member: 'other');
        await stranger.transfers.ready();
        expect(stranger.transfers.dormant, isEmpty);
        final restarted = origin.connect();
        await restarted.transfers.ready();
        expect(restarted.transfers.dormant.single['state'], 'paused');
        final job = create(restarted)..bytes = blocks[0]!.length;
        restarted.transfers.promote('cinema', 'fixture-film');
        expect(job.paused, isTrue);
        expect(restarted.transfers.admit(job), isFalse);
        expect(origin.transferred, 3 * _part);
        if (damaged == 'missing') blocks.remove(8);
        if (damaged == 'corrupt') blocks[8]![12] ^= 1;
        job.action('resume');
        expect(restarted.transfers.admit(job), isTrue);
        Future<Uint8List> renewed(int a, int b) =>
            restarted.cinemaBytes(freshPath, start: a, end: b, expected: size);
        final digest = TransferDigest(expected)..accept(blocks[0]!);
        var published = false;
        for (int start = _part; start < size; start += _part) {
          final data = await job.block(start, size, renewed);
          digest.accept(data);
          final last = start + data.length == size;
          if (last && !digest.verify()) break;
          await job.storeVerified(start, data);
          job.report(start + data.length);
          if (last) published = true;
        }
        expect(published, damaged != 'corrupt');
        expect(blocks.containsKey(12), published);
        expect(origin.requested.skip(3), everyElement(freshPath));
        expect(
          origin.starts.where((b) => b == 8 * _part).length,
          damaged == 'missing' ? 2 : 1,
        );
        expect(origin.starts.where((b) => b == 9 * _part).length, 1);
        expect(origin.transferred, size + (damaged == 'missing' ? _part : 0));
        if (!published) {
          expect(job.bytes, lessThan(size));
          job.finish('failed');
          return;
        }
        expect(job.bytes, size);
        final file = BytesBuilder(copy: false);
        for (int i = 0; i < blocks.length; i++) {
          expect(blocks[i]!.length, min(size - i * _part, _part));
          file.add(blocks[i]!);
        }
        expect(sha256.convert(file.takeBytes()).toString(), expected);
        job.finish('complete');
        await restarted.exclusiveStorage(() async {});
        final done = origin.connect();
        await done.transfers.ready();
        expect(done.transfers.dormant, isEmpty);
      },
    );
  }
}
