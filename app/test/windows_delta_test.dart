import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart' show sha256;
import 'package:lifeos/windows_blocks.dart';
import 'package:lifeos/windows_hash.dart';
import 'package:lifeos/windows_setup.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  late Directory root;
  late File old, next;
  late Uint8List original, target;
  late List<SetupBlock> blocks;
  late String digest;
  late List<String> ranges;
  late int total;
  late bool delta, current;
  setUpAll(() async {
    original = Uint8List(2 * 1024 * 1024 + 4096);
    target = Uint8List.fromList(original)..last = 42;
    digest = sha256.convert(target).toString();
  });
  setUp(() async {
    root = await Directory.systemTemp.createTemp('lifeos-blocks-');
    old = await File('${root.path}/LifeOS-${sha256.convert(original)}.exe')
        .writeAsBytes(original);
    next = File('${root.path}/LifeOS-$digest.exe');
    final fixture = await File('${root.path}/fixture').writeAsBytes(target);
    blocks = decodeSetupMap(
      encodeSetupMap(await indexSetup(fixture)),
      target.length,
    );
    ranges = [];
    total = target.length;
    delta = false;
    current = true;
  });
  tearDown(() async => root.delete(recursive: true));

  Future<File> download({
    bool fail = false,
    bool corrupt = false,
    bool cancel = false,
    bool interrupt = false,
  }) => downloadWindowsSetup(
    uri: Uri.parse('https://example.invalid/api/v1/windows'),
    directory: root,
    token: 'test',
    digest: digest,
    size: target.length,
    current: () => current,
    blocks: blocks,
    backoff: Duration.zero,
    onPlan: (n, d) {
      total = n;
      delta = d;
    },
    report: (_, _, _, _) {},
    createClient: () => MockClient.streaming((req, _) async {
      expect(req.followRedirects, false);
      expect(req.headers['Authorization'], 'Bearer test');
      final range = req.headers['Range'];
      ranges.add(range ?? 'full');
      if (cancel) current = false;
      if (range == null || fail) {
        return http.StreamedResponse(Stream.value(target), 200);
      }
      final start = int.parse(range.substring(6).split('-').first);
      final end = int.parse(range.split('-').last);
      final bytes = target.sublist(start, end + 1);
      if (corrupt) bytes[0] ^= 1;
      return http.StreamedResponse(
        Stream.value(
          interrupt && ranges.length == 1 ? bytes.sublist(0, 100) : bytes,
        ),
        206,
        headers: {'content-range': 'bytes $start-$end/${target.length}'},
      );
    }),
  );

  test(
    'Windows provider and reference hash agree on files and buffers',
    () async {
      expect(
        await windowsSetupDigest(old.path),
        sha256.convert(original).toString(),
      );
      expect(setupBlockHash(target), digest);
      expect(setupBlockHash([]), sha256.convert([]).toString());
      expect(blocks.last.end, target.length);
      expect(
        blocks.last.hash,
        sha256.convert(target.sublist(blocks.last.start)).toString(),
      );
    },
  );
  test('Reuses setup and downloads only changed contiguous blocks', () async {
    final ready = await download();
    expect(delta, isTrue);
    expect(total, blocks.last.length);
    expect(ranges, ['bytes=${blocks.last.start}-${target.length - 1}']);
    expect(await windowsSetupDigest(ready.path), digest);
    expect(await old.exists(), isTrue);
    expect(
      await File('${ready.path}.blocks').readAsString(),
      encodeSetupMap(blocks),
    );
    expect(await File('${next.path}.delta.part').exists(), isFalse);
  });
  test('A damaged source index falls back to a scan and is replaced', () async {
    final index = File('${old.path}.blocks');
    await index.writeAsString('invalid');
    final ready = await download();
    expect(delta, isTrue);
    expect(await windowsSetupDigest(ready.path), digest);
    expect(await index.readAsString(), encodeSetupMap(await indexSetup(old)));
  });
  test('Truncated responses resume from the last verified block', () async {
    final ready = await download(interrupt: true);
    expect(delta, isTrue);
    expect(ranges.length, 2);
    expect(ranges.first, ranges.last);
    expect(await windowsSetupDigest(ready.path), digest);
  });
  test('Changed bytes never become an unchecked installer', () async {
    final ready = await download(corrupt: true);
    expect(ranges.last, 'full');
    expect(delta, isFalse);
    expect(await windowsSetupDigest(ready.path), digest);
  });
  test('Range unavailable falls back, empty caches use full setup', () async {
    await download(fail: true);
    expect(ranges.last, 'full');
    expect(delta, isFalse);
    await old.delete();
    await next.delete();
    ranges.clear();
    await download();
    expect(ranges, ['full']);
  });
  test('Session changes stop the update', () async {
    await expectLater(download(cancel: true), throwsStateError);
    expect(await next.exists(), isFalse);
  });
  test('Reject malformed or unsigned block maps', () {
    expect(() => decodeSetupMap('AAAA', target.length), throwsFormatException);
    expect(
      () => decodeSetupMap(encodeSetupMap(blocks), target.length - 1),
      throwsFormatException,
    );
    expect(
      verifiedSetupMap({
        'blocksV1': encodeSetupMap(blocks),
        'sha256': digest,
        'sizeBytes': target.length,
        'blocksSignature': base64Encode(Uint8List(64)),
      }),
      isNull,
    );
  });
}
