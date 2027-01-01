import 'dart:io';
import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/art_disk.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test("disk artwork survives restart, recovers from corruption and isolates sessions", () async {
    FlutterSecureStorage.setMockInitialValues({});
    final root = await Directory.systemTemp.createTemp('lifeos-art-test');
    addTearDown(() async {
      ArtDisk.resetForTest(null);
      await root.delete(recursive: true);
    });
    ArtDisk.resetForTest(root);
    final api = LedgerApi()..token = 'sample';
    int n = 0;
    Future<Uint8List> fetch() async => Uint8List.fromList([++n, 42, 43]);
    Future<Uint8List> read() => ArtDisk.read(api, 'photo/1', fetch);
    await Future.wait([read(), read()]);
    expect(n, 1);
    ArtDisk.resetForTest(root);
    expect((await read()).first, 1);
    final file = root.listSync().single as File;
    expect(await file.length(), greaterThan(3));
    await file.writeAsBytes([0]);
    expect((await read()).first, 2);
    expect((await ArtDisk.read(api, 'photo/2', fetch)).first, 3);
    final other = LedgerApi()..token = 'other';
    expect((await ArtDisk.read(other, 'photo/1', fetch)).first, 4);
  });
}
