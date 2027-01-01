import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/content_packs.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test(
    'Only changed packs download and unknown fields cannot replace game code',
    () async {
      final root = await Directory.systemTemp.createTemp('lifeos-packs-');
      addTearDown(() => root.delete(recursive: true));
      final requests = <String>[];
      final games = jsonDecode(
        await rootBundle.loadString('assets/hobbies/data.json'),
      ) as Json;
      final update = utf8.encode(
        jsonEncode({
          ...games,
          'morse': 'unexpected',
          'words': ['TEST'],
        }),
      );
      final sha = sha256.convert(update).toString();
      final catalog = {
        'schema': 1,
        'packs': {
          'games': {'sha256': sha, 'source': sha, 'bytes': update.length},
          for (final id in ['notes', 'history'])
            id: await descriptor(ContentPacks.paths[id]!),
          'logic.js': {},
        },
      };
      var wrong = false;
      final api =
          LedgerApi(
              client: MockClient((request) async {
                requests.add(request.url.pathSegments.last);
                expect(request.headers['Authorization'], 'Bearer test');
                expect(request.followRedirects, isFalse);
                if (request.url.path.endsWith('/catalog')) {
                  return http.Response(jsonEncode(catalog), 200);
                }
                expect(request.url.queryParameters['v'], sha);
                return http.Response.bytes(
                  wrong ? List.filled(update.length, 0) : update,
                  200,
                );
              }),
            )
            ..origin = 'https://lifeos.example'
            ..token = 'test';
      final packs = ContentPacks(api, cacheRoot: root);
      await packs.refresh();
      expect(requests, ['catalog', 'games']);
      final data = await packs.games();
      expect(data['words'], ['TEST']);
      expect(data['morse'], games['morse']);
      final cached = ContentPacks(api, cacheRoot: root);
      await cached.refresh();
      expect(requests, ['catalog', 'games', 'catalog']);
      api.offlineStart = true;
      final offline = ContentPacks(api, cacheRoot: root);
      expect((await offline.games())['words'], ['TEST']);
      expect(requests.length, 3);
      api.offlineStart = false;
      wrong = true;
      final corrupt = await Directory.systemTemp.createTemp(
        'lifeos-packs-bad-',
      );
      addTearDown(() => corrupt.delete(recursive: true));
      final invalid = ContentPacks(api, cacheRoot: corrupt);
      await invalid.refresh();
      api.offlineStart = true;
      expect((await invalid.games())['words'], games['words']);
      expect((await corrupt.list().toList()), isEmpty);
      api.origin = 'https://another.example';
      expect(
        (await ContentPacks(api, cacheRoot: root).games())['words'],
        games['words'],
      );
    },
  );
  test('A newer catalog cannot masquerade as the installed release', () async {
    final root = await Directory.systemTemp.createTemp('lifeos-notes-');
    addTearDown(() => root.delete(recursive: true));
    final installed = jsonDecode(
      await rootBundle.loadString(ContentPacks.paths['notes']!),
    );
    final future = {...installed, 'version': '999.9.9'};
    final previous = {...installed, 'version': '0.0.1'};
    final bodies = {
      'notes': utf8.encode(jsonEncode(future)),
      'history': utf8.encode(jsonEncode([installed, previous])),
    };
    final catalog = {
      'schema': 1,
      'packs': {
        'games': await descriptor(ContentPacks.paths['games']!),
        for (final e in bodies.entries)
          e.key: {
            'bytes': e.value.length,
            'source': sha256.convert(e.value).toString(),
            'sha256': sha256.convert(e.value).toString(),
          },
      },
    };
    final api =
        LedgerApi(
            client: MockClient((request) async {
              final id = request.url.pathSegments.last;
              if (id == 'catalog') {
                return http.Response(jsonEncode(catalog), 200);
              }
              return http.Response.bytes(bodies[id]!, 200);
            }),
          )
          ..origin = 'https://lifeos.example'
          ..token = 'test';
    final packs = ContentPacks(api, cacheRoot: root);
    await packs.refresh();
    expect(await packs.installed(), installed);
    expect(await packs.history(), [installed, previous]);
  });
}

Future<Json> descriptor(String asset) async {
  final b = Uint8List.sublistView(await rootBundle.load(asset));
  final digest = sha256.convert(b).toString();
  return {'sha256': digest, 'source': digest, 'bytes': b.length};
}
