import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:lifeos/windows_setup.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  late Directory root;
  final bytes = [1, 2, 3, 4, 5, 6];
  final digest = sha256.convert(bytes).toString();
  late List<String> states;
  var active = true;
  setUp(() async {
    active = true;
    states = [];
    root = await Directory.systemTemp.createTemp('lifeos-updates-');
  });
  tearDown(() async {
    await root.delete(recursive: true);
  });
  Future<File> run(Future<http.Response> Function(http.BaseRequest) reply) =>
      downloadWindowsSetup(
        directory: root,
        token: 'test',
        uri: Uri.parse('https://example.invalid/api/v1/windows'),
        digest: digest,
        size: 6,
        current: () => active,
        backoff: Duration.zero,
        createClient: () => MockClient.streaming((request, _) async {
          final r = await reply(request);
          return http.StreamedResponse(
            Stream.value(r.bodyBytes),
            r.statusCode,
            headers: r.headers,
          );
        }),
        report: (state, n, rate, msg) => states.add(state),
      );
  test(
    'Interrupted response resumes at the next byte and verifies cached setup',
    () async {
      var calls = 0;
      final file = await run((req) async {
        expect(req.followRedirects, false);
        if (++calls == 1) {
          return http.Response.bytes([1, 2], 200);
        }
        expect(req.headers['Range'], 'bytes=2-');
        return http.Response.bytes(
          [3, 4, 5, 6],
          206,
          headers: {'content-range': 'bytes 2-5/6'},
        );
      });
      expect(await file.readAsBytes(), bytes);
      expect(states, contains('waiting'));
      expect(states.last, 'complete');
      await run((_) async => throw StateError('cache should be used'));
    },
  );
  test(
    'Verification detects a changed cached installer of the same size',
    () async {
      final file = await run((_) async => http.Response.bytes(bytes, 200));
      await file.writeAsBytes(bytes.reversed.toList());
      expect(await windowsSetupDigest(file.path), isNot(digest));
      final restored = await run((_) async => http.Response.bytes(bytes, 200));
      expect(await windowsSetupDigest(restored.path), digest);
    },
  );
  test('Ignored range restarts from zero', () async {
    await File('${root.path}/LifeOS-$digest.exe.part').writeAsBytes([9, 9]);
    final file = await run((req) async => http.Response.bytes(bytes, 200));
    expect(await file.readAsBytes(), bytes);
  });
  test(
    'Invalid content or a different range never becomes an installer',
    () async {
      await expectLater(
        run((_) async => http.Response.bytes([2, 1, 3, 4, 5, 6], 200)),
        throwsFormatException,
      );
      await expectLater(
        run(
          (_) async => http.Response.bytes(
            [2, 3],
            206,
            headers: {'content-range': 'bytes 1-2/6'},
          ),
        ),
        throwsFormatException,
      );
      expect(states, isNot(contains('complete')));
      expect(root.listSync().where((f) => f.path.endsWith('.exe')), isEmpty);
    },
  );
  test('Do not install after session ends', () async {
    await expectLater(
      run((_) async {
        active = false;
        return http.Response.bytes(bytes, 200);
      }),
      throwsStateError,
    );
    expect(root.listSync(), isEmpty);
  });
}
