import 'dart:convert';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show LifeOSApp;
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  LedgerApi client() =>
      LedgerApi(
          client: MockClient(
            (request) async => throw http.ClientException('offline'),
          ),
        )
        ..origin = 'https://ledger.example'
        ..token = 'one';
  Json permission(int minutes) => {
    'member': 'one',
    'pinEnabled': false,
    'locked': false,
    'restricted': false,
    'expiresAt': DateTime.now()
        .toUtc()
        .add(Duration(minutes: minutes))
        .toIso8601String(),
  };
  test('offline downloads require an unexpired matching session and an unlocked library', () async {
    final first = client();
    await first.saveShelf('music', permission(10), {
      'items': ['local'],
    });
    final second = client();
    final item = await second.enterLibrary(
      'music',
      () async => throw StateError('network'),
    );
    expect(item['localIndex']['items'], ['local']);
    expect(
      await (client()..origin = 'https://other.example').readShelf('music'),
      isNull,
    );
    expect(
      await (LedgerApi()
            ..origin = first.origin
            ..token = 'two')
          .readShelf('music'),
      isNull,
    );
    await first.saveShelf('learning', permission(-1), {});
    expect(await first.readShelf('learning'), isNull);
    await first.saveShelf('cinema', {
      ...permission(10),
      'pinEnabled': true,
    }, {});
    expect(await first.readShelf('cinema'), isNull);
    await first.forgetShelf('music');
    expect(await client().readShelf('music'), isNull);
  });
  test('server denial never falls back to downloaded titles', () async {
    final api =
        LedgerApi(client: MockClient((_) async => http.Response('{}', 401)))
          ..origin = 'https://ledger.example'
          ..token = 'one';
    await api.saveShelf('learning', permission(20), {});
    await expectLater(
      api.enterLibrary('learning', () async => {}),
      throwsA(isA<ApiFailure>().having((e) => e.code, 'status', 401)),
    );
    expect(await api.readShelf('learning'), isNull);
  });
  testWidgets('network failure at cold start keeps the session on Home', (
    tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues({
      'connection': jsonEncode({
        'origin': 'https://ledger.example',
        'token': 'one',
      }),
    });
    final api = client();
    await tester.pumpWidget(LifeOSApp(api: api));
    await tester.pumpAndSettle();
    expect(api.token, 'one');
    expect(find.text('Offline'), findsOneWidget);
    expect(find.byIcon(Icons.cloud_off_outlined), findsOneWidget);
    expect(find.text('Sign in'), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
