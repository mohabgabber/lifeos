import 'dart:io';
import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/art_disk.dart';
import 'package:lifeos/podcast_art.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test('Show images reuse bytes, the encrypted disk and only the right account and revision', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final root = await Directory.systemTemp.createTemp('lifeos-show');
    final api = LedgerApi()..token = 'a';
    final cache = PodcastArtCache(api);
    addTearDown(() async {
      cache.clear();
      ArtDisk.resetForTest(null);
      await root.delete(recursive: true);
    });
    ArtDisk.resetForTest(root);
    int n = 0;
    Future<Uint8List> fetch() async => Uint8List.fromList([++n, 12, 43]);
    cache.warm({'a/1': fetch, 'b/1': fetch});
    final both = await Future.wait([
      cache.load('a/1', fetch),
      cache.load('a/1', fetch),
    ]);
    expect(cache.peek('a/1'), same(both.last));
    for (int i = 0; i < 100 && cache.peek('b/1') == null; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }
    expect(cache.peek('b/1'), isNotNull);
    expect(n, 2);
    cache.clear();
    await cache.load('a/1', fetch);
    expect(n, 2);
    await cache.load('a/2', fetch);
    expect(n, 3);
    api.token = 'b';
    expect(cache.peek('a/2'), isNull);
    await cache.load('a/2', fetch);
    expect(n, 4);
  });
}
