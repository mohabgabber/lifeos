import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/windows_course_reader.dart';
import 'package:lifeos/windows_courses.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

Json asset(String slot, List<int> bytes) => {
  'slot': slot,
  'id': 'file-$slot',
  'mime': 'audio/mpeg',
  'size': bytes.length,
  'checksum': sha256.convert(bytes).toString(),
};

Json course(String id, List<Json> files, {int revision = 1}) => {
  'id': id,
  'version': revision,
  'course': {
    'title': 'Sensitive material $id',
    'lessons': [
      {'id': 'first', 'text': 'Example chapter'},
    ],
    'revision': revision,
  },
  'assets': files,
  'header': {
    'snapshot': '$id-$revision',
    'mimes': {for (final f in files) f['slot']: f['mime']},
  },
  'cursor': {'lesson': 'first'},
  'deck': {'cards': {}},
  'progress': {'notes': []},
  'reviewKey': 'secret-from-ticket',
  'exam': {'live': 'skip'},
};

class _Loopback extends HttpOverrides {}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory support;
  late WindowsCourses disk;
  late Map<String, Uint8List> payloads;
  late List<(String, int)> requests;
  late bool valid;
  Future<WindowsCourses> open([String member = 'alice']) =>
      WindowsCourses.open('https://example.test', member, support: support);
  Future<void> save(
    Json data, {
    String? slot,
    int? failAt,
    bool? keep,
    Set<String>? exclude,
  }) => disk.save(
    data,
    slot: slot,
    keepOffline: keep,
    excluded: exclude,
    valid: () => valid,
    fetch: (f, from, to) async {
      requests.add((f['slot'] as String, from));
      if (requests.length == failAt) throw const ApiFailure('Offline', 0, true);
      return Uint8List.sublistView(payloads[f['slot']]!, from, to);
    },
    checkpoint: (file, index, bytes) async {},
    onFile: (_) {},
  );
  setUp(() async {
    FlutterSecureStorage.setMockInitialValues({});
    support = await Directory.systemTemp.createTemp('academy-courses-');
    disk = await open();
    valid = true;
    requests = [];
    payloads = {
      'song': utf8.encode('Confidential recorded lecture'),
      'other': utf8.encode('Private material'),
    };
  });
  tearDown(() async => support.delete(recursive: true));

  test('Course subscriptions keep direct attachments and private study records on removal', () async {
    final courseData = course('items', [
      asset('song', payloads['song']!),
      asset('other', payloads['other']!),
    ]);
    await save(courseData, slot: 'song');
    await save(courseData, keep: true, exclude: {'song', 'other'});
    await disk.changeStudy('items', {
      'cursor': {'page': 42},
    });
    final current = (await disk.saved('items'))!;
    expect(current['keepOffline'], true);
    expect(current['excluded'], ['other']);
    expect((await disk.available(current, () => true)).keys, ['song']);
    await disk.remove('items', keepStudy: true, preserveDirect: true);
    final saved = (await disk.saved('items'))!;
    expect(saved['selected'], ['song']);
    expect(saved['keepOffline'], false);
    await disk.remove('items', keepStudy: true, preserveDirect: true);
    expect(await disk.catalog(), isEmpty);
    expect((await disk.study('items'))['cursor']['page'], 42);
  });
  test('Encrypted course survives restart without a transfer ticket, isolates members and removes only local content', () async {
    final file = asset('song', payloads['song']!);
    final original = course('p1', [file]);
    await save(original);
    await disk.changeStudy('p1', {
      'cursor': {'lesson': 'first', 'page': 14},
    });
    disk = await open();
    final data = (await disk.saved('p1'))!;
    expect(data['course'], original['course']);
    expect(data.containsKey('reviewKey'), false);
    expect(data.containsKey('exam'), false);
    expect((await disk.study('p1'))['cursor']['page'], 14);
    expect((await disk.available(data, () => valid)).length, 1);
    expect(
      await disk.read(file, 0, file['size'], () => valid).single,
      payloads['song'],
    );
    expect((await (await open('other')).catalog()), isEmpty);
    final other = await WindowsCourses.open(
      'https://other.test',
      'alice',
      support: support,
    );
    expect(await other.catalog(), isEmpty);
    await for (final f in disk.root.list()) {
      final text = latin1.decode(await (f as File).readAsBytes());
      expect(text, isNot(contains('Confidential')));
      expect(text, isNot(contains('Sensitive material')));
      expect(text, isNot(contains('secret-from-ticket')));
    }
    await expectLater(
      disk.read(file, 0, 2, () => false).single,
      throwsA(isA<ApiFailure>()),
    );
    await disk.remove('p1');
    expect(await disk.catalog(), isEmpty);
    expect(await disk.root.list().isEmpty, true);
    expect(original['course']['title'], 'Sensitive material p1');
  });

  test('Staged revisions preserve good copy, reuse other course files and resume inside media', () async {
    final song = asset('song', payloads['song']!);
    await save(course('p1', [song]));
    await save(course('p2', [song]));
    expect(requests.length, 1);
    payloads['other'] = Uint8List(courseBlockSize + 33)..[courseBlockSize] = 41;
    final other = asset('other', payloads['other']!);
    final update = course('p1', [song, other], revision: 2);
    await expectLater(save(update, failAt: 3), throwsA(isA<ApiFailure>()));
    disk = await open();
    expect((await disk.saved('p1'))!['version'], 1);
    expect((await disk.catalog()).first['pending'], true);
    await save(update);
    expect(requests, [
      ('song', 0),
      ('other', 0),
      ('other', courseBlockSize),
      ('other', courseBlockSize),
    ]);
    expect((await disk.saved('p1'))!['version'], 2);
    expect(await disk.bytesNeeded(update), 0);
    await disk.remove('p1');
    expect(
      await disk.read(song, 0, song['size'], () => true).single,
      payloads['song'],
    );
    await disk.remove('p2');
    expect(await disk.root.list().isEmpty, true);
  });

  test('Detects altered ciphertext, repairs only broken copy and rejects substitutions', () async {
    final song = asset('song', payloads['song']!);
    final other = asset('other', payloads['other']!);
    final entry = course('p1', [song, other]);
    await save(entry);
    final file = File('${disk.root.path}/${song["checksum"]}.media');
    final content = await file.readAsBytes();
    content.last ^= 3;
    await file.writeAsBytes(content);
    disk = await open();
    expect((await disk.available(entry, () => true)).keys, ['other']);
    await save(entry);
    expect(requests.length, 3);
    expect(requests.last, ('song', 0));
    final invalid = course('p1', [
      {...song, 'checksum': 'f' * 64},
    ], revision: 2);
    await expectLater(save(invalid), throwsA(isA<ApiFailure>()));
    expect((await disk.saved('p1'))!['version'], 1);
    final incomplete = course('bad', [song])..['assets'] = [];
    await expectLater(save(incomplete), throwsA(isA<ApiFailure>()));
  });

  test(
    'A text-only program is available independently of its server',
    () async {
      await save(course('plain', []));
      final copy = (await (await open()).saved('plain'))!;
      expect(copy['course']['lessons'].first['text'], 'Example chapter');
      expect(requests, isEmpty);
    },
  );

  test('PDF range reads and local media playback seek across encrypted blocks and honor a lock', () async {
    final source = payloads['song'] = Uint8List(courseBlockSize + 3)
      ..[courseBlockSize - 1] = 7
      ..[courseBlockSize] = 11
      ..[courseBlockSize + 1] = 42;
    final song = asset('song', source);
    await save(course('p1', [song]));
    final reader = CourseRangeReader(
      source.length,
      (a, b) => disk.read(song, a, b, () => valid).single,
      () => valid,
    );
    final buffer = Uint8List(4);
    expect(await reader.read(buffer, courseBlockSize - 1, 4), 4);
    expect(buffer, [7, 11, 42, 0]);
    final server = await CourseMediaServer.open(disk, song, () => valid);
    final client = HttpOverrides.runWithHttpOverrides(
      () => HttpClient(),
      _Loopback(),
    )..findProxy = (_) => 'DIRECT';
    addTearDown(() async {
      client.close(force: true);
      await server.close();
    });
    Future<HttpClientResponse> get(String range) async {
      final req = await client.getUrl(server.uri);
      req.headers.set(HttpHeaders.rangeHeader, range);
      return req.close();
    }

    final response = await get(
      'bytes=${courseBlockSize - 1}-${courseBlockSize + 1}',
    );
    expect(response.statusCode, 206);
    expect(await response.expand((b) => b).toList(), [7, 11, 42]);
    expect(await (await get('bytes=-2')).expand((b) => b).toList(), [42, 0]);
    expect((await get('bytes=99999999-')).statusCode, 416);
    valid = false;
    expect(await reader.read(buffer, 0, 4), 0);
    expect((await get('bytes=0-')).statusCode, 404);
  });

  test(
    '90 files including a single file over 128 MiB survive closing the store',
    () async {
      const n = 128 * courseBlockSize + 51;
      final chunk = Uint8List(courseBlockSize);
      final digest = await sha256
          .bind(
            Stream<List<int>>.fromIterable([
              for (int i = 0; i < 128; i++) chunk,
              Uint8List(51),
            ]),
          )
          .first;
      final files = <Json>[
        {
          'slot': 'video',
          'size': n,
          'mime': 'video/mp4',
          'id': 'v',
          'checksum': digest.toString(),
        },
        for (int i = 0; i < 89; i++) asset('file-$i', [i]),
      ];
      final item = course('program', files);
      int count = 0;
      await disk.save(
        item,
        valid: () => true,
        fetch: (file, start, end) async {
          if (file['slot'] == 'video') {
            return Uint8List.sublistView(
              chunk,
              0,
              math.min(chunk.length, end - start),
            );
          }
          return Uint8List.fromList([
            int.parse((file['slot'] as String).split('-').last),
          ]);
        },
        checkpoint: (_, _, _) async {},
        onFile: (_) => count++,
      );
      expect(count, 90);
      disk = await open();
      final data = (await disk.saved('program'))!;
      expect((await disk.available(data, () => valid)).length, 90);
      expect(
        (await disk.read(files.first, n - 2, n, () => valid).single).length,
        2,
      );
    },
    timeout: const Timeout(Duration(minutes: 4)),
  );
}
