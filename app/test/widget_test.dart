import 'dart:convert';
import 'dart:io' show HandshakeException;

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

class FakeApi extends LedgerApi {
  FakeApi({this.fresh = false, this.loggedIn = false});
  final bool fresh, loggedIn;
  final writes = <Json>[];
  final actions = <String>[];
  final stateRequests = <String>[];
  Json stateOverrides = {};
  bool disabled = false;
  final items = <Json>[
    {
      'id': 'a',
      'owner': 'u',
      'kind': 'account',
      'subtype': 'bank',
      'name': 'Household account',
      'amount': '10',
      'currency': 'EGP',
      'visibility': 'household',
      'version': 1,
    },
    {
      'id': 'b',
      'owner': 'u',
      'kind': 'account',
      'subtype': 'cash',
      'name': 'Wallet',
      'amount': '5',
      'currency': 'USD',
      'visibility': 'private',
      'version': 1,
    },
  ];
  @override
  Future<void> restore() async {
    origin = 'https://ledger.example';
    if (loggedIn) token = 'ok';
  }

  @override
  Future<void> persist(String newToken) async {
    token = newToken;
  }

  Json cinemaRule = {
    'app': 'cinema',
    'locked': false,
    'enabled': true,
    'quotaMB': 256,
    'age': 12,
    'version': 2,
  };
  int build = 108;
  Json? published;
  int releaseRequests = 0;
  final activePins = <String>['music', 'learning'];
  @override
  Future<int> installedBuild() async => build;
  @override
  Future<Json?> publishedRelease({String channel = 'stable'}) async {
    releaseRequests++;
    return published;
  }

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'status') {
      return {
        'fresh': fresh,
        'setupKeyRequired': true,
        'currencies': ['EGP', 'USD'],
      };
    }
    if (path == 'v1/household') {
      return {
        'members': [
          {
            'id': 'v',
            'role': 'member',
            'financeEnabled': true,
            'version': 0,
            'quotaMB': 0,
          },
        ],
      };
    }
    if (path == 'v1/settings/household/members/v/apps') {
      return {
        'member': 'v',
        'apps': [
          {'app': 'music', 'locked': true},
          cinemaRule,
        ],
      };
    }
    if (path == 'v1/cinema/policy') {
      expect(body, {
        'member': 'v',
        'enabled': true,
        'quotaMB': 512,
        'version': 2,
        'age': 10,
      });
      cinemaRule = {...cinemaRule, ...?body, 'version': 3};
      actions.add('$method $path');
      return {'ok': true};
    }
    if (path == 'v1/settings') {
      return {
        'me': {
          'id': 'u',
          'name': 'Owner',
          'role': 'owner',
          'email': 'owner@example.com',
        },
        'pins': activePins.toList(),
        'pinTargets': ['learning', 'music', 'hobbies'],
        'household': 'Family',
      };
    }
    if (path == 'v1/hobbies/pin') {
      final next = activePins.contains('hobbies') ? '728194' : '942581';
      expect(body, {
        'pin': next,
        'confirmation': next,
        'currentPassword': 'fixture-password',
      });
      if (!activePins.contains('hobbies')) activePins.add('hobbies');
      actions.add('$method $path');
      return {'ok': true};
    }
    if (path == 'v1/music/pin') {
      expect(body, {
        'pin': '',
        'confirmation': '',
        'currentPassword': 'fixture-password',
      });
      activePins.remove('music');
      return {'ok': true};
    }
    if (path.startsWith('state') || path == 'v1/settings/household') {
      if (path.startsWith('state')) stateRequests.add(path);
      return {
        'me': {
          'id': 'u',
          'name': 'Owner',
          'email': 'owner@example.com',
          'role': 'owner',
        },
        'household': 'Family household with an unusually long name',
        'currency': 'EGP',
        'members': [
          {
            'id': 'v',
            'name': 'Sara',
            'email': 'sara@example.com',
            'role': 'member',
            'disabled': disabled,
          },
          {
            'id': 'u',
            'name': 'Owner',
            'email': 'owner@example.com',
            'role': 'owner',
          },
        ],
        'netWorth': '260.00',
        'balances': {'a': '10', 'b': '5'},
        'values': {'a': '10', 'b': '250'},
        'records': items,
        'rates': {'EGP': '1', 'USD': '50'},
        'documents': [],
        'invites': [],
        ...stateOverrides,
      };
    }
    actions.add('$method $path');
    if (path == 'members/v/reset') {
      expect(body?['currentPassword'], 'owner-password-test');
      expect(body?['password'], 'member-password-test');
      expect(body?['confirmation'], 'member-password-test');
      return {'ok': true};
    }
    if (path == 'members/v' && method == 'DELETE') disabled = true;
    if (path == 'invites') {
      writes.add(body!);
      return {'sent': true, 'ok': true, 'link': ''};
    }
    if (path == 'records' || path.startsWith('records/') && method == 'PUT') {
      writes.add(body!);
    }
    return {'ok': true, 'token': 'ok'};
  }
}

const stock = {
  'kind': 'stock',
  'id': 's',
  'owner': 'u',
  'visibility': 'private',
  'name': 'CIB',
  'market': 'EGX',
  'ticker': 'COMI',
  'currency': 'EGP',
  'quantity': '2',
  'version': 1,
};

Future<void> openPhone(WidgetTester tester, FakeApi api) async {
  tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
  tester.view.physicalSize = const Size(320, 740);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(LifeOSApp(api: api));
  await tester.pumpAndSettle();
}

Future<void> tapLabel(WidgetTester tester, String label) async {
  expect(find.text(label), findsWidgets);
  final text = find.text(label).last;
  // An icon-only navigation destination keeps an offstage label for semantics.
  // Tap the real hit target, just as a person using the bottom bar would.
  final destination = find.ancestor(
    of: text,
    matching: find.byType(NavigationDestination),
  );
  final target = destination.evaluate().isEmpty ? text : destination.last;
  await tester.ensureVisible(target);
  await tester.pumpAndSettle();
  await tester.tap(target);
  await tester.pumpAndSettle();
}

String fieldValue(WidgetTester tester, String id) => tester
    .widget<EditableText>(
      find.descendant(
        of: find.byKey(ValueKey(id)),
        matching: find.byType(EditableText),
      ),
    )
    .controller
    .text;

Future<void> saveHolding(WidgetTester tester) async {
  await tester.scrollUntilVisible(
    find.text('Save'),
    220,
    scrollable: find.byType(Scrollable).first,
  );
  await tapLabel(tester, 'Save');
}

const bullion = {
  'kind': 'gold',
  'id': 'g',
  'owner': 'u',
  'visibility': 'private',
  'name': 'Wedding band',
  'market': 'METALS',
  'purity': '21K',
  'currency': 'EGP',
  'quantity': '2.5',
  'version': 1,
};

void main() {
  testWidgets(
    'Focus stays above the app menu and leaves exactly one system inset',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      tester.view.padding = FakeViewPadding(bottom: 36);
      tester.view.viewPadding = FakeViewPadding(bottom: 36);
      addTearDown(tester.view.resetPadding);
      addTearDown(tester.view.resetViewPadding);
      await openPhone(tester, api);
      final apps = find.byTooltip('App library').last;
      final y = tester.getCenter(apps).dy;
      final now = DateTime.now().millisecondsSinceEpoch;
      for (final paused in [now, 0]) {
        api.focusUpdate({
          'version': 1,
          'now': now,
          'timer': {'phase': 'focus', 'end': now + 1200000, 'pausedAt': paused},
        });
        await tester.pump();
        expect(tester.getCenter(apps).dy, y);
        final strip = find.byTooltip(
          paused == 0 ? 'Pause Focus' : 'Resume Focus',
        );
        expect(strip, findsOneWidget);
        expect(tester.getCenter(strip).dy, lessThan(y));
        expect(y - tester.getCenter(strip).dy, lessThanOrEqualTo(70));
      }
      api.focusUpdate(null);
      await tester.pump();
      expect(tester.getCenter(apps).dy, y);
      expect(find.text('Daily · Focus'), findsNothing);
    },
  );
  testWidgets(
    'Tracked gold uses dealer buyback, displays both prices and never reuses a quote for another karat',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      api.items.add({...bullion});
      api.stateOverrides = {
        'stockQuotes': {
          'g': {'status': 'pending'},
        },
      };
      await openPhone(tester, api);
      expect(find.text('Missing rates for EGP'), findsNothing);
      expect(find.text('Stocks without prices are excluded'), findsNothing);
      await tapLabel(tester, 'Metals without prices are excluded');
      expect(find.text('Awaiting quote'), findsOneWidget);
      expect(find.text('Needs price'), findsOneWidget);
      api.stateOverrides = {
        'stockQuotes': {
          'g': {
            'status': 'quoted',
            'price': '5800',
            'sellPrice': '5900',
            'source': 'Example bullion provider',
            'asOf': '2026-12-10T00:00:00Z',
          },
        },
        'values': {'g': '14500.00', 'a': '10', 'b': '250'},
        'netWorth': '14760.00',
      };
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
      expect(find.text('Gold · 21K · 2.5 g'), findsOneWidget);
      expect(
        find.text('Latest · Dealer buys at EGP 5800 per gram'),
        findsOneWidget,
      );
      expect(find.text('EGP 14,500.00'), findsNWidgets(2));
      await tapLabel(tester, 'Wedding band');
      expect(find.text('Dealer sells at EGP 5900 per gram'), findsOneWidget);
      expect(
        find.textContaining('Example bullion provider · 10 Dec 2026'),
        findsWidgets,
      );
      expect(
        find.textContaining('exclude workmanship and fees'),
        findsOneWidget,
      );
      await tapLabel(tester, 'Edit');
      expect(fieldValue(tester, 'price'), isEmpty);
      await tester.enterText(find.byKey(const ValueKey('price')), '4000');
      await tester.pumpAndSettle();
      expect(find.text('EGP 14,500.00'), findsOneWidget);
      await tapLabel(tester, '21K');
      await tapLabel(tester, '24K');
      expect(find.text('EGP 14,500.00'), findsNothing);
      expect(fieldValue(tester, 'price'), isEmpty);
      await tapLabel(tester, '24K');
      await tapLabel(tester, '21K');
      expect(fieldValue(tester, 'price'), '4000');
      await tapLabel(tester, '21K');
      await tapLabel(tester, '18K');
      await saveHolding(tester);
      final saved = api.writes.single;
      expect(saved['market'], 'METALS');
      expect(saved['purity'], '18K');
      expect(saved['quantity'], '');
      expect(saved['weight'], '2.5');
      expect(saved['weightUnit'], 'g');
      expect(saved['currency'], 'EGP');
      expect(saved['price'] ?? '', isEmpty);
      expect(saved.containsKey('ticker'), isFalse);
      expect(api.actions, contains('PUT records/g'));
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Manual silver price and cost stay in the entered currency when toggling the Egyptian feed',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = FakeApi(loggedIn: true);
      api.stateOverrides = {'egxConfigured': false};
      await openPhone(tester, api);
      for (final label in [
        'More',
        'Investments',
        'Add investment',
        'Silver',
        'Buy from account',
        'Track value only',
        'EGP',
        'USD',
      ]) {
        await tapLabel(tester, label);
      }
      for (final field in {
        'quantity': '5',
        'price': '12',
        'cost': '60',
      }.entries) {
        await tester.enterText(find.byKey(ValueKey(field.key)), field.value);
        await tester.pump();
      }
      await tapLabel(tester, 'Manual price');
      await tapLabel(tester, 'Egypt · EGP per gram');
      expect(find.textContaining('free EGX MCP key'), findsOneWidget);
      expect(fieldValue(tester, 'price'), isEmpty);
      expect(fieldValue(tester, 'cost'), isEmpty);
      await tapLabel(tester, '999');
      await tapLabel(tester, '925');
      await tester.enterText(find.byKey(const ValueKey('price')), '72.5');
      await tester.pumpAndSettle();
      expect(find.text('EGP 362.50'), findsOneWidget);
      await tapLabel(tester, 'Egypt · EGP per gram');
      await tapLabel(tester, 'Manual price');
      expect(fieldValue(tester, 'price'), '12');
      expect(fieldValue(tester, 'cost'), '60');
      expect(fieldValue(tester, 'purity'), '999');
      await tapLabel(tester, 'Manual price');
      await tapLabel(tester, 'Egypt · EGP per gram');
      await tapLabel(tester, '999');
      await tapLabel(tester, '925');
      expect(fieldValue(tester, 'price'), '72.5');
      await saveHolding(tester);
      final sent = api.writes.single;
      expect(sent['market'], 'METALS');
      expect(sent['kind'], 'silver');
      expect(sent['currency'], 'EGP');
      expect(sent['purity'], '925');
      expect(sent['price'], '72.5');
      expect(sent['cost'] ?? '', isEmpty);
      expect(sent['visibility'], 'private');
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'An unsupported gold grade requires an explicit choice and can stay manual',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      api.items.add({
        ...bullion,
        'market': '',
        'purity': '22K',
        'price': '6000',
      });
      await openPhone(tester, api);
      for (final label in [
        'More',
        'Investments',
        'Wedding band',
        'Edit',
        'Manual price',
        'Egypt · EGP per gram',
      ]) {
        await tapLabel(tester, label);
      }
      expect(fieldValue(tester, 'price'), isEmpty);
      await saveHolding(tester);
      expect(api.writes, isEmpty);
      expect(find.text('Choose Gold purity'), findsOneWidget);
      await tapLabel(tester, 'Egypt · EGP per gram');
      await tapLabel(tester, 'Manual price');
      expect(fieldValue(tester, 'purity'), '22K');
      expect(fieldValue(tester, 'price'), '6000');
      await saveHolding(tester);
      expect(api.writes.single['market'], '');
      expect(api.writes.single['price'], '6000');
    },
  );

  testWidgets(
    'Changing exchanges keeps fallback and cost in their original currency',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = FakeApi(loggedIn: true);
      api.stateOverrides = {'egxConfigured': false};
      await openPhone(tester, api);
      await tester.pump(const Duration(minutes: 6));
      expect(api.stateRequests, hasLength(1));
      for (final label in ['More', 'Investments', 'Add investment', 'Stock']) {
        await tapLabel(tester, label);
      }
      Finder field(String id) => find.byKey(ValueKey(id));
      String entered(String id) => fieldValue(tester, id);
      Future<void> choose(String current, String target) async {
        await tapLabel(tester, current);
        await tapLabel(tester, target);
      }

      await choose('Buy from account', 'Track value only');
      await choose('Manual price', 'EGX · EGP only');
      expect(find.textContaining('free EGX MCP key'), findsOneWidget);
      for (final fieldName in {
        'name': 'Example',
        'ticker': 'comi.ca',
        'quantity': '2',
        'price': '50',
        'cost': '90',
      }.entries) {
        await tester.enterText(field(fieldName.key), fieldName.value);
        await tester.pump();
      }
      expect(find.text('EGP 100.00'), findsOneWidget);
      await choose('EGX · EGP only', 'US · USD');
      expect(find.textContaining('free EGX MCP key'), findsNothing);
      expect(entered('price'), isEmpty);
      expect(entered('cost'), isEmpty);
      await choose('US · USD', 'EGX · EGP only');
      expect(entered('price'), '50');
      expect(entered('cost'), '90');
      await choose('EGX · EGP only', 'US · USD');
      await tester.enterText(field('ticker'), 'brk-b');
      await tester.pumpAndSettle();
      await saveHolding(tester);
      final sent = api.writes.single;
      expect(sent['ticker'], 'BRK.B');
      expect(sent['market'], 'US');
      expect(sent['currency'], 'USD');
      expect(sent['price'] ?? '', isEmpty);
      expect(sent['cost'] ?? '', isEmpty);
      expect(sent['quantity'], '2');
      expect(sent['visibility'], 'private');
    },
  );

  testWidgets(
    'Only visible tracked shares poll. Pending and cached quotes show the actual valuation date',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      api.items.add({...stock});
      api.stateOverrides = {
        'stockQuotes': {
          's': {'status': 'pending'},
        },
      };
      await openPhone(tester, api);
      expect(find.text('Missing rates for EGP'), findsNothing);
      await tapLabel(tester, 'Stocks without prices are excluded');
      expect(find.text('Awaiting quote'), findsOneWidget);
      expect(find.text('Needs price'), findsOneWidget);
      Json priced(String status) => {
        'stockQuotes': {
          's': {
            'status': status,
            'price': '100.25',
            'source': 'Example feed',
            'asOf': '2026-12-10T00:00:00Z',
          },
        },
        'values': {'s': '200.50', 'a': '10', 'b': '250'},
        'netWorth': '460.50',
      };
      api.stateOverrides = priced('quoted');
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
      expect(api.stateRequests, hasLength(2));
      expect(find.text('Latest · EGP 100.25 per share'), findsOneWidget);
      expect(find.text('Example feed · 10 Dec 2026'), findsOneWidget);
      expect(find.text('EGP 200.50'), findsNWidgets(2));
      expect(api.stateRequests.last, 'state?scope=mine');
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      await tester.pump(const Duration(minutes: 7));
      expect(api.stateRequests, hasLength(2));
      api.stateOverrides = priced('cached');
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      expect(find.text('Cached · EGP 100.25 per share'), findsOneWidget);
      api.stateOverrides = {
        'egxConfigured': false,
        'stockQuotes': {
          's': {'status': 'unavailable'},
        },
      };
      await tester.pump(const Duration(minutes: 5));
      await tester.pumpAndSettle();
      expect(find.text('EGX key needed'), findsOneWidget);
      api.stateOverrides = priced('cached');
      await tester.pump(const Duration(minutes: 5));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'CIB');
      await tapLabel(tester, 'Edit');
      await tester.enterText(find.byKey(const ValueKey('price')), '80');
      await tester.pump(const Duration(minutes: 6));
      expect(api.stateRequests, hasLength(5));
      expect(find.text('EGP 200.50'), findsOneWidget);
      await saveHolding(tester);
      expect(api.writes.single['price'], '80');
      expect(api.writes.single['ticker'], 'COMI');
      expect(api.actions, contains('PUT records/s'));
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'An unavailable stock quote with a fallback still needs foreign exchange',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      api.items.add({
        ...stock,
        'name': 'Apple',
        'ticker': 'AAPL',
        'currency': 'USD',
        'market': 'US',
        'price': '50',
      });
      api.stateOverrides = {
        'stockQuotes': {
          's': {'status': 'unavailable'},
        },
        'rates': {'EGP': '1'},
        'values': {'a': '10'},
      };
      await openPhone(tester, api);
      expect(find.text('Missing rates for USD'), findsOneWidget);
      expect(find.text('Stocks without prices are excluded'), findsNothing);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Investments');
      expect(find.text('Needs FX'), findsOneWidget);
      expect(
        find.text('Quote unavailable · Fallback USD 50 per share'),
        findsOneWidget,
      );
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  test(
    'A TLS failure stops setup and identifies the secure connection problem',
    () async {
      final api = LedgerApi(
        client: MockClient((request) async {
          throw HandshakeException('untrusted chain');
        }),
      )..origin = 'https://ledger.example';
      await expectLater(
        api.request('status'),
        throwsA(
          isA<ApiFailure>().having(
            (e) => e.reason,
            'reason',
            contains('secure connection'),
          ),
        ),
      );
    },
  );

  test('A new installation uses the configured household server', () async {
    FlutterSecureStorage.setMockInitialValues({});
    const configured = String.fromEnvironment('LEDGER_URL');
    final api = LedgerApi();
    addTearDown(api.client.close);
    await api.restore();
    expect(api.origin, configured.isEmpty ? '' : Uri.parse(configured).origin);
    expect(api.token, isEmpty);
  });

  test('Upgrades preserve a saved server and its session', () async {
    FlutterSecureStorage.setMockInitialValues({
      'connection': jsonEncode({
        'origin': 'https://saved.example',
        'token': 'existing',
      }),
    });
    addTearDown(() => FlutterSecureStorage.setMockInitialValues({}));
    final api = LedgerApi();
    addTearDown(api.client.close);
    await api.restore();
    expect(api.origin, 'https://saved.example');
    expect(api.token, 'existing');
  });

  testWidgets(
    'Release metadata requires a valid hash and same-origin HTTPS URL',
    (tester) async {
      final channel = tester.binding.defaultBinaryMessenger;
      channel.setMockMethodCallHandler(device, (call) async {
        expect(call.method, 'version');
        return 3;
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      final metadata = <String, dynamic>{
        'versionCode': 4,
        'versionName': '1.0.1',
        'url': '/api/app.apk',
        'sha256': 'a' * 64,
      };
      var status = 200;
      final api =
          LedgerApi(
              client: MockClient((request) async {
                expect(request.headers['Authorization'], isNull);
                return http.Response(jsonEncode(metadata), status);
              }),
            )
            ..origin = 'https://ledger.example'
            ..token = 'private';
      expect(await api.installedBuild(), 3);
      expect(
        (await api.publishedRelease())!['url'],
        'https://ledger.example/api/app.apk',
      );
      api.origin = 'https://life.example.org';
      expect(
        (await api.publishedRelease())!['url'],
        'https://life.example.org/api/app.apk',
      );
      metadata['url'] = '//elsewhere.example/api/app.apk';
      await expectLater(api.publishedRelease(), throwsA(isA<ApiFailure>()));
      metadata['url'] = 'https://elsewhere.example/ledger.apk';
      await expectLater(api.publishedRelease(), throwsA(isA<ApiFailure>()));
      metadata['url'] = '/api/app.apk';
      metadata['sha256'] = 'invalid';
      await expectLater(api.publishedRelease(), throwsA(isA<ApiFailure>()));
      metadata['sha256'] = 'a' * 64;
      metadata['versionCode'] = 3;
      expect((await api.publishedRelease())!['versionCode'], 3);
      status = 404;
      expect(await api.publishedRelease(), isNull);
      status = 503;
      await expectLater(api.publishedRelease(), throwsA(isA<ApiFailure>()));
    },
  );

  testWidgets(
    'Updates schedule automatically and only a tap opens the installer',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      addTearDown(() => FlutterSecureStorage.setMockInitialValues({}));
      final api = FakeApi(loggedIn: true)
        ..build = 107
        ..published = {
          'versionName': '1.1.0',
          'versionCode': 108,
          'sha256': 'a' * 64,
          'url': 'https://ledger.example/api/app.apk',
        };
      final channel = tester.binding.defaultBinaryMessenger;
      final scheduled = <Object?>[];
      final installs = <Object?>[];
      channel.setMockMethodCallHandler(device, (call) async {
        if (call.method == 'watchUpdates') {
          scheduled.add(call.arguments);
          return null;
        }
        expect(call.method, 'update');
        installs.add(call.arguments);
        return true;
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      await openPhone(tester, api);
      expect(find.text('Update available'), findsOneWidget);
      await tapLabel(tester, 'Accounts');
      expect(find.text('1.1.0 · Build 108'), findsOneWidget);
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'LifeOS settings');
      await tapLabel(tester, 'Preferences');
      await tapLabel(tester, 'App updates');
      expect(find.text('Build 107'), findsOneWidget);
      expect(
        find.descendant(
          of: find.byType(BottomSheet),
          matching: find.text('1.1.0 · Build 108'),
        ),
        findsOneWidget,
      );
      expect(api.releaseRequests, 1);
      expect((scheduled.single as Map)['versionCode'], 108);
      expect((scheduled.single as Map)['wifiOnly'], isFalse);
      expect(installs, isEmpty);
      await tapLabel(tester, 'Install update');
      expect(find.text('Download'), findsNothing);
      expect(
        installs.single,
        equals({...api.published!, 'channel': 'stable', 'wifiOnly': false}),
      );
      expect(api.releaseRequests, 1);
      await tapLabel(tester, 'Wi-Fi only');
      expect((scheduled.last as Map)['wifiOnly'], isTrue);
      expect(installs, hasLength(1));
      await tapLabel(tester, 'Wi-Fi only');
      expect((scheduled.last as Map)['wifiOnly'], isFalse);
    },
  );

  testWidgets(
    'Missing Android release is distinct from current and newer installed builds',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      await openPhone(tester, api);
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'LifeOS settings');
      await tapLabel(tester, 'Preferences');
      await tapLabel(tester, 'App updates');
      expect(
        find.text('No Android release is published on this server.'),
        findsOneWidget,
      );
      expect(find.text('Your app is up to date.'), findsNothing);
      expect(find.text('Build 108'), findsOneWidget);
      expect(api.releaseRequests, 1);
      api.published = {'versionName': '1.1.0', 'versionCode': 108};
      await tapLabel(tester, 'Check for updates');
      expect(api.releaseRequests, 2);
      expect(find.text('Your app is up to date.'), findsOneWidget);
      expect(find.text('Install update'), findsNothing);
      api.published = {'versionName': '1.0.0', 'versionCode': 107};
      await tapLabel(tester, 'Check for updates');
      expect(
        find.textContaining('newer than the server release'),
        findsOneWidget,
      );
      expect(find.text('Install update'), findsNothing);
      expect(api.releaseRequests, 3);
    },
  );

  testWidgets(
    'Owner edits a Cinema limit in Settings while Music stays locked',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      await openPhone(tester, api);
      final before = api.stateRequests.length;
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      for (final label in [
        'LifeOS settings',
        'Household',
        'Members & invitations',
        'Manage',
        'Member access',
        'App access',
      ]) {
        await tapLabel(tester, label);
      }
      expect(find.text('App locked'), findsOneWidget);
      await tapLabel(tester, 'Cinema');
      await tester.enterText(find.byKey(const ValueKey('quotaMB')), '512');
      await tester.enterText(find.byKey(const ValueKey('age')), '10');
      await tapLabel(tester, 'Save access');
      expect(api.actions, contains('POST v1/cinema/policy'));
      expect(find.textContaining('512 MB'), findsOneWidget);
      expect(api.stateRequests.length, before);
    },
  );
  testWidgets(
    'Removing one PIN in LifeOS settings keeps the others and needs no ledger refresh',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      await openPhone(tester, api);
      final before = api.stateRequests.length;
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'LifeOS settings');
      await tapLabel(tester, 'Security');
      await tapLabel(tester, 'App & feature PINs');
      await tapLabel(tester, 'Music');
      await tapLabel(tester, 'Remove PIN');
      await tester.enterText(
        find.byKey(const ValueKey('currentPassword')),
        'fixture-password',
      );
      await tapLabel(tester, 'Remove PIN');
      expect(api.activePins, ['learning']);
      expect(api.stateRequests, hasLength(before));
      await tapLabel(tester, 'App & feature PINs');
      expect(find.text('Academy · Courses'), findsOneWidget);
      expect(find.text('Music'), findsNothing);
    },
  );
  testWidgets(
    'Settings sets and changes a PIN without sending blank or mismatched values',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      await openPhone(tester, api);
      final before = api.stateRequests.length;
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'LifeOS settings');
      await tapLabel(tester, 'Security');
      for (final next in ['942581', '728194']) {
        final change = next == '728194';
        await tapLabel(tester, 'App & feature PINs');
        if (!change) await tapLabel(tester, 'Set PIN (1)');
        await tapLabel(tester, 'Games');
        if (change) await tapLabel(tester, 'Change PIN');
        final action = change ? 'Change PIN' : 'Set PIN';
        await tester.enterText(
          find.byKey(const ValueKey('currentPassword')),
          'fixture-password',
        );
        await tapLabel(tester, action);
        await tester.enterText(find.byKey(const ValueKey('pin')), next);
        await tester.enterText(
          find.byKey(const ValueKey('confirmation')),
          '191919',
        );
        await tapLabel(tester, action);
        expect(find.text('The PINs do not match.'), findsOneWidget);
        await tester.enterText(
          find.byKey(const ValueKey('confirmation')),
          next,
        );
        await tapLabel(tester, action);
        expect(api.activePins, ['music', 'learning', 'hobbies']);
      }
      expect(
        api.actions.where((a) => a == 'POST v1/hobbies/pin'),
        hasLength(2),
      );
      expect(api.stateRequests, hasLength(before));
    },
  );
  testWidgets('Compact phone can open all main pages', (tester) async {
    tester.view.physicalSize = const Size(360, 760);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(LifeOSApp(api: FakeApi(loggedIn: true)));
    await tester.pumpAndSettle();
    Future<void> open(String page) async {
      await tapLabel(tester, page);
      expect(find.byKey(PageStorageKey('$page-mine')), findsOneWidget);
      expect(tester.takeException(), isNull, reason: page);
    }

    for (final page in ['Activity', 'Accounts']) {
      await open(page);
    }
    for (final page in [
      'Investments',
      'Exchange rates',
      'Recurring',
      'Budgets',
      'Savings goals',
      'Reports',
      'Documents',
      'Household',
      'Sharing',
      'Finance guide',
    ]) {
      await open('More');
      await open(page);
    }
    expect(find.text('Record money'), findsOneWidget);
    await tester.scrollUntilVisible(
      find.text('Budgets'),
      230,
      scrollable: find
          .descendant(
            of: find.byKey(const PageStorageKey('Finance guide-mine')),
            matching: find.byType(Scrollable),
          )
          .first,
    );
    await open('Budgets');
    await tester.tap(find.byTooltip('Notifications'));
    await tester.pumpAndSettle();
    expect(find.text('Notifications'), findsOneWidget);
  });
  testWidgets(
    'Owner can issue a reset, remove, and reinvite without exposing a reset token',
    (tester) async {
      tester.view.physicalSize = const Size(412, 940);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final api = FakeApi(loggedIn: true);
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      Future<void> tap(String text) async {
        final target = find.text(text).last;
        await tester.ensureVisible(target);
        await tester.pumpAndSettle();
        await tester.tap(target);
        await tester.pumpAndSettle();
      }

      final before = api.stateRequests.length;
      await tester.tap(find.byTooltip('Account'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'LifeOS settings');
      await tapLabel(tester, 'Household');
      await tapLabel(tester, 'Members & invitations');
      expect(api.stateRequests.length, before);
      await tap('Manage');
      await tap('Reset password');
      for (final field in {
        'currentPassword': 'owner-password-test',
        'password': 'member-password-test',
        'confirmation': 'member-password-test',
      }.entries) {
        await tester.enterText(find.byKey(ValueKey(field.key)), field.value);
      }
      await tap('Set password');
      expect(api.actions, contains('POST members/v/reset'));
      expect(find.text('Password updated.'), findsOneWidget);
      await tap('Manage');
      await tap('Remove member');
      expect(find.text('Remove').hitTestable(), findsOneWidget);
      await tap('Remove');
      expect(api.actions, contains('DELETE members/v'));
      expect(find.text('Manage'), findsNothing);
      await tap('Reinvite');
      expect(find.text('sara@example.com'), findsOneWidget);
      await tap('Create invitation');
      expect(api.writes.single['email'], 'sara@example.com');
      expect(api.actions, contains('POST invites'));
      expect(find.text('Copy invitation'), findsNothing);
      expect(find.text('Invitation emailed'), findsOneWidget);
    },
  );
  test('Authorization follows configured HTTPS origin only', () async {
    expect(
      () => parseServer('http://ledger.example'),
      throwsA(isA<ApiFailure>()),
    );
    expect(
      () => parseServer('https://user@ledger.example'),
      throwsA(isA<ApiFailure>()),
    );
    expect(
      () => readToken(
        'https://elsewhere.example/#join=abc',
        'join',
        'https://ledger.example',
      ),
      throwsA(isA<ApiFailure>()),
    );
    expect(
      readToken(
        'https://ledger.example/#join=abc',
        'join',
        'https://ledger.example',
      ),
      'abc',
    );
    final client = MockClient((request) async {
      expect(request.followRedirects, false);
      expect(request.headers['Authorization'], 'Bearer secure');
      expect(request.headers['X-Client'], 'android');
      expect(request.headers['X-Ledger'], '1');
      return http.Response('{"ok":true}', 200);
    });
    final api = LedgerApi(client: client)
      ..origin = 'https://ledger.example'
      ..token = 'secure';
    expect((await api.post('records', {}))['ok'], true);
  });
  for (final fresh in [true, false]) {
    testWidgets('Owner setup visibility fresh=$fresh', (tester) async {
      await tester.pumpWidget(LifeOSApp(api: FakeApi(fresh: fresh)));
      await tester.pumpAndSettle();
      expect(
        find.text('Create household'),
        fresh ? findsOneWidget : findsNothing,
      );
      expect(
        find.text('Owner setup key'),
        fresh ? findsOneWidget : findsNothing,
      );
      if (!fresh) {
        expect(find.text('Sign in'), findsOneWidget);
        expect(find.text('Use a passkey'), findsOneWidget);
        expect(find.byType(TextFormField), findsNWidgets(2));
        // Confirm exactly which server will receive the credentials.
        expect(find.text('https://ledger.example'), findsOneWidget);
        expect(find.textContaining('https://'), findsOneWidget);
        for (final text in [
          'LifeOS',
          'ExpenseLedger',
          'Forgot',
          'invitation',
          'Verify new email',
          'household',
        ]) {
          expect(find.textContaining(text), findsNothing);
        }
      }
    });
  }
  testWidgets(
    'Compact Android editor posts to selected account as private by default',
    (tester) async {
      tester.view.physicalSize = const Size(360, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final api = FakeApi(loggedIn: true);
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      expect(find.text('EGP 260.00'), findsNWidgets(2));
      await tester.tap(find.text('Add'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Expense'));
      await tester.pumpAndSettle();
      for (final field in {
        'name': 'Bakery',
        'category': 'Groceries',
        'amount': '2.25',
      }.entries) {
        await tester.enterText(find.byKey(ValueKey(field.key)), field.value);
      }
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(
        find.text('Save'),
        220,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      expect(api.writes.single['accountId'], 'a');
      expect(api.writes.single['amount'], '2.25');
      expect(api.writes.single['visibility'], 'private');
      expect(
        find.descendant(
          of: find.byType(ListView),
          matching: find.text('Overview'),
        ),
        findsOneWidget,
      );
    },
  );
}
