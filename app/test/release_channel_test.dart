import 'dart:convert';

import 'package:lifeos/api.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test(
    'Opt in to Beta per device and origin, and leave manual exports stable',
    () async {
      FlutterSecureStorage.setMockInitialValues({});
      final urls = <Uri>[];
      final client = MockClient((request) async {
        urls.add(request.url);
        return http.Response(
          jsonEncode({
            'channel': request.url.queryParameters['channel'] ?? 'stable',
            'versionName': '2.8.0',
            'versionCode': 400,
            'sha256': 'a' * 64,
            'url': '/api/app.apk',
          }),
          200,
        );
      });
      final api = LedgerApi(client: client)..origin = 'https://one.example.org';
      expect((await api.checkPublished())!['channel'], 'stable');
      await api.chooseUpdateChannel('beta');
      expect((await api.checkPublished())!['channel'], 'beta');
      expect(urls.last.query, 'channel=beta');
      expect((await api.publishedRelease())!['channel'], 'stable');
      expect(urls.last.query, isEmpty);
      final restored = LedgerApi(client: client)..origin = api.origin;
      await restored.readUpdateChannel();
      expect(restored.updateChannel, 'beta');
      restored.origin = 'https://two.example.org';
      await restored.readUpdateChannel();
      expect(restored.updateChannel, 'stable');
      await api.chooseUpdateChannel('stable');
      expect((await api.checkPublished())!['channel'], 'stable');
      await expectLater(
        api.chooseUpdateChannel('nightly'),
        throwsA(isA<ApiFailure>()),
      );
    },
  );

  test(
    'A legacy server cannot silently substitute Stable when Beta is requested',
    () async {
      final api = LedgerApi(
        client: MockClient(
          (_) async => http.Response(
            jsonEncode({
              'versionName': '2.8.0',
              'versionCode': 400,
              'sha256': 'a' * 64,
              'url': '/api/app.apk',
            }),
            200,
          ),
        ),
      )..origin = 'https://one.example.org';
      await expectLater(
        api.publishedRelease(channel: 'beta'),
        throwsA(isA<ApiFailure>()),
      );
    },
  );
}
