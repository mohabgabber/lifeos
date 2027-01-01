import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/windows_music.dart';

void main() {
  test('Windows playlist resumes completed chunks, seeks, and rejects tampering or revoked access', () async {
    final root = await Directory.systemTemp.createTemp('music-cache-');
    addTearDown(() => root.delete(recursive: true));
    final store = WindowsMusicStore(root);
    final id = 'a' * 64;
    const part = 1048576;
    final grant = <String, dynamic>{
      'app': 'music',
      'id': id,
      'size': part + 4,
      'mime': 'audio/mpeg',
      'key': 'x' * 43,
      'until': DateTime.now().millisecondsSinceEpoch + 60000,
    };
    await store.put(grant, 0, Uint8List(part)..[part - 1] = 7);
    expect(await store.copies({id: part + 4}), {id: part});
    await WindowsMusicStore(root)
        .put(grant, 1, Uint8List.fromList([1, 2, 3, 4]));
    expect(await store.copies({id: part + 4}), {id: part + 4});
    var active = true;
    final source = WindowsMusicSource(store, grant, () => active);
    final response = await source.request(part - 1, part + 2);
    expect(await response.stream.expand((x) => x).toList(), [7, 1, 2]);
    final file = File('${root.path}/$id/1');
    final ciphertext = await file.readAsBytes();
    expect(ciphertext.length, 44);
    ciphertext.last ^= 1;
    await file.writeAsBytes(ciphertext);
    await expectLater(
      store.read(grant, part, part + 4, () => true).toList(),
      throwsA(isA<ApiFailure>()),
    );
    active = false;
    await expectLater(source.request(0, 4), throwsA(isA<ApiFailure>()));
    await store.remove(id);
    expect(await store.copies({id: part + 4}), isEmpty);
  });
}
