import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi, openPhone, tapLabel;

class _HistoryApi extends FakeApi {
  _HistoryApi() : super(loggedIn: true);
  final modes = <String>[];
  final delayed = Completer<Json>();
  bool hold = false;
  Json get market => {
    'name': 'Example',
    'id': 'US-EX',
    'ticker': 'EX',
    'venue': 'US',
    'unit': 'share',
    'currency': 'USD',
    'price': '4.60',
    'kind': 'stock',
    'zone': 'America/New_York',
    'watched': false,
    'status': 'stale',
    'source': 'Fixture',
  };
  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    final uri = Uri.parse(path);
    if (uri.path == 'v1/finance/valuation') {
      final mode = uri.queryParameters['mode']!;
      modes.add(mode);
      if (hold && mode == 'corrected') return delayed.future;
      return {
        'mode': mode,
        'currency': 'EGP',
        'asOf': '2026-01-31',
        'netWorth': mode == 'corrected' ? '50.50' : '49.00',
        'snapshotRevision': mode == 'corrected' ? 2 : 1,
      };
    }
    if (uri.path == 'v1/finance/instruments') {
      return {
        'items': [market],
      };
    }
    if (uri.path == 'v1/finance/instruments/US-EX/history') {
      final converted = uri.queryParameters['currency'] == 'EGP';
      return {
        'instrument': market,
        'currency': converted ? 'EGP' : 'USD',
        'nativeCurrency': 'USD',
        'missingFxDates': [if (converted) '2026-01-02'],
        'items': [
          for (final d in ['01', '03'])
            {
              'date': '2026-01-$d',
              'at': '2026-01-${d}T21:00:00Z',
              'close': converted
                  ? d == '01'
                        ? '225.00'
                        : '201.00'
                  : '4.50',
              'revision': 1,
              'source': 'Test',
              if (converted) ...{
                'nativeClose': '4.50',
                'fxRate': '50',
                'fxDate': '2026-01-01',
                'fxSource': 'Fixture',
                'fxVersion': 7,
              } else ...{
                'high': '6',
                'low': '3',
                'open': '4',
              },
            },
        ],
      };
    }
    return super.request(
      path,
      method: method,
      body: body,
      key: key,
      authenticated: authenticated,
    );
  }
}

class _ReceiptApi extends FakeApi {
  _ReceiptApi() : super(loggedIn: true);
  Completer<void>? scanning, reviewing, posting;
  bool interrupted = false;
  int attempts = 0;
  Map<String, String>? uploadFields;
  final document = <String, dynamic>{
    'id': 'doc1',
    'name': 'receipt.png',
    'size': 90,
    'owner': 'u',
    'created': '2026-01-01',
    'sha256': 'previous',
    'revision': 1,
  };
  @override
  Future<Json> upload(
    String path,
    Upload file,
    Map<String, String> fields,
  ) async {
    uploadFields = fields;
    attempts++;
    if (interrupted) throw const ApiFailure('Interrupted', 0, true);
    document['sha256'] = sha256.convert(file.bytes).toString();
    await scanning?.future;
    stateOverrides = {
      'documents': [document],
    };
    return {
      'document': document,
      'duplicate': true,
      'receipt': {
        'merchant': 'Shop',
        'date': '2026-01-01',
        'currency': 'EGP',
        'total': '12.50',
        'subtotal': '13.00',
        'discount': '1.00',
        'tip': '0.50',
        'confidence': 'medium',
        'items': [
          {'name': 'Cookies', 'amount': '13.00'},
        ],
      },
    };
  }

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'login') return {'token': 'next-member'};
    if (path == 'documents/doc1/review') {
      expect(method, 'PUT');
      expect(body!['sha256'], document['sha256']);
      writes.add(body);
      await reviewing?.future;
      document['review'] = body;
      return {'ok': true, 'review': body, 'revision': 2};
    }
    if (path == 'v1/finance/transactions') {
      writes.add(body!);
      await posting?.future;
      return {'ok': true};
    }
    return super.request(
      path,
      method: method,
      body: body,
      key: key,
      authenticated: authenticated,
    );
  }
}

class _Finance extends FakeApi {
  _Finance() : super(loggedIn: true);
  final journal = <Json>[];
  bool offlinePlan = false;
  String expectedPlanKind = 'budget', planStatus = 'unposted';
  final planKeys = <String>[];
  final uploads = <Map<String, String>>[];
  bool damagedFile = false;
  String? downloaded;
  @override
  Future<bool> download(String path, String name) async {
    downloaded = path;
    return true;
  }

  @override
  Future<Json> upload(
    String path,
    Upload upload,
    Map<String, String> fields,
  ) async {
    expect(path, 'import');
    final checksum = sha256.convert(upload.bytes).toString();
    expect(fields['sha256'], checksum);
    uploads.add(fields);
    return {
      'sha256': damagedFile ? 'mismatch' : checksum,
      'headers': ['Value', 'Date', 'Title', 'Vendor', 'Department'],
      if (fields['inspect'] != '1') ...{
        'previewHash': 'preview-verified',
        'rows': [
          {
            'name': 'Fruit',
            'date': '2026-01-01',
            'amount': '20.00',
            'category': 'Food',
            'status': 'valid',
          },
          {
            'name': 'Bakery',
            'date': '2026-01-02',
            'amount': '12.00',
            'category': 'Food',
            'status': 'duplicate',
            'error': 'Already in this account',
          },
        ],
      },
      'imported': fields['confirm'] == '1' ? 1 : 0,
    };
  }

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/finance/plans/status') {
      return {'status': planStatus};
    }
    if (path == 'v1/finance/plans') {
      planKeys.add(key!);
      expect(body!['kind'], expectedPlanKind);
      if (offlinePlan) throw const ApiFailure('Interrupted', 0, true);
      writes.add(body);
      return {'ok': true, 'id': 'plan'};
    }
    if (path.startsWith('v1/finance/budgets?')) {
      final q = Uri.parse(path).queryParameters;
      expect(q['scope'], 'mine');
      expect(q['month'], '2026-11');
      return {
        'month': '2026-11',
        'budgetProgress': {
          'food': {
            'status': 'partial',
            'month': '2026-11',
            'carried': '20.00',
            'available': '120.00',
            'monthlyLimit': '100.00',
            'spent': '120.00',
            'remaining': '0.00',
            'threshold': 75,
            'missing': 2,
          },
        },
      };
    }
    if (path == 'v1/finance/accounts/a/archive') {
      expect(method, 'PUT');
      writes.add(body!);
      items[0] = {
        ...items.first,
        'version': items.first['version'] + 1,
        'archived': body['archived'],
      };
      return {'ok': true};
    }
    if (path.startsWith('v1/finance/transactions')) {
      if (method == 'GET') return {'transactions': journal};
      expect(key, isNotEmpty);
      journal.add({...body!, 'id': 'txn', 'currency': 'EGP'});
      return {'ok': true};
    }
    if (path == 'v1/finance/schedules/dues/next') {
      writes.add(body!);
      return {'ok': true};
    }
    return super.request(
      path,
      method: method,
      body: body,
      key: key,
      authenticated: authenticated,
    );
  }
}

Future<void> _scroll(
  WidgetTester tester,
  Finder finder, {
  double delta = 220,
}) async {
  await tester.scrollUntilVisible(
    finder,
    delta,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.pumpAndSettle();
}

void _expectReportAmount(String label, String amount) {
  expect(
    find.descendant(
      of: find.widgetWithText(Row, label).first,
      matching: find.text(amount),
    ),
    findsOneWidget,
  );
}

Future<void> _tapButton(WidgetTester tester, String label) async {
  await _scroll(tester, find.text(label));
  await tapLabel(tester, label);
}

Future<void> _field(WidgetTester tester, String id, String value) async {
  final finder = find.byKey(ValueKey(id));
  await _scroll(tester, finder);
  await tester.enterText(finder, value);
  await tester.pumpAndSettle();
}

Future<void> _select(WidgetTester tester, String id, String label) async {
  final field = find.byKey(ValueKey(id));
  await _scroll(tester, field);
  await tester.tap(field);
  await tester.pumpAndSettle();
  await tapLabel(tester, label);
}

Future<void> _newEntry(WidgetTester tester) async {
  await tapLabel(tester, 'More');
  await tapLabel(tester, 'Journal');
  await tapLabel(tester, 'New entry');
}

Future<void> _startScan(WidgetTester tester, _ReceiptApi api) async {
  final channel = tester.binding.defaultBinaryMessenger;
  channel.setMockMethodCallHandler(
    device,
    (call) async => {
      'name': 'receipt.pdf',
      'bytes': Uint8List.fromList(ascii.encode('%PDF-1.7')),
    },
  );
  addTearDown(() => channel.setMockMethodCallHandler(device, null));
  await openPhone(tester, api);
  await tester.tap(find.byTooltip('Scan receipt'));
  await tester.pumpAndSettle();
  await tester.tap(find.text('Choose a file'));
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 500));
  expect(api.uploadFields?['scan'], '1');
}

void main() {
  for (final scenario in ['retry', 'accepted', 'changed']) {
    testWidgets(
      'Private payment skip checks the intended date and revision on $scenario',
      (tester) async {
        FlutterSecureStorage.setMockInitialValues({});
        final api = _Finance()
          ..offlinePlan = true
          ..expectedPlanKind = 'recurring'
          ..stateOverrides = {
            'preferences': {'offlineMB': 32},
            'sync': {
              'deviceId': 'schedule-test',
              'memberId': 'u',
              'scope': 'mine',
              'cursor': 'schedule-start',
              'planWrites': true,
              'scheduleWrites': true,
              'leaseUntil': DateTime.now()
                  .toUtc()
                  .add(const Duration(minutes: 12))
                  .toIso8601String(),
            },
          };
        api.items.add({
          'id': 'dues',
          'owner': 'u',
          'name': 'Private dues',
          'visibility': 'private',
          'accountId': 'a',
          'kind': 'recurring',
          'subtype': 'expense',
          'currency': 'EGP',
          'amount': '62.54',
          'date': '2026-01-31',
          'nextDate': '2028-01-31',
          'frequency': 'monthly',
          'version': 6,
        });
        await openPhone(tester, api);
        await tapLabel(tester, 'Private dues');
        await tapLabel(tester, 'Skip once');
        await tapLabel(tester, 'Skip');
        final key = api.planKeys.single;
        final Json stored = jsonDecode(
          (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
        );
        final Json op = stored['items'].single;
        expect(op['key'], key);
        expect(op['body']['action'], 'skip');
        expect(op['body']['nextDate'], '2028-01-31');
        expect(op['body']['date'], '2028-01-31');
        expect(op['body']['accountVersion'], 1);
        expect(op['body']['version'], 6);
        api.offlinePlan = false;
        if (scenario != 'retry') {
          api.items.last['version'] = 7;
          api.items.last['nextDate'] = '2028-02-29';
          if (scenario == 'accepted') api.planStatus = 'posted';
        }
        await tapLabel(tester, 'More');
        await tapLabel(tester, 'Sync now');
        expect(api.planKeys, scenario == 'retry' ? [key, key] : [key]);
        expect(api.writes.length, scenario == 'retry' ? 1 : 0);
        if (scenario == 'changed') {
          expect(
            await LedgerApi.storage.read(key: LedgerApi.pendingKey),
            isNotNull,
          );
          await tapLabel(tester, 'Journal');
          expect(find.text('Review plan changes'), findsNothing);
          expect(
            find.text(
              'The schedule or account changed. Review the payment calendar.',
            ),
            findsOneWidget,
          );
          await tapLabel(tester, 'Review schedule');
          expect(find.text('Payment calendar'), findsOneWidget);
        } else {
          expect(
            await LedgerApi.storage.read(key: LedgerApi.pendingKey),
            isNull,
          );
        }
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pumpAndSettle();
        FlutterSecureStorage.setMockInitialValues({});
      },
    );
  }

  testWidgets(
    'Private card saves once after a lost response and keeps metadata',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = _Finance()
        ..expectedPlanKind = 'account'
        ..stateOverrides = {
          'preferences': {'offlineMB': 32},
          'sync': {
            'deviceId': 'account-test',
            'memberId': 'u',
            'scope': 'mine',
            'cursor': 'account-start',
            'planWrites': true,
            'accountWrites': true,
            'leaseUntil': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 12))
                .toIso8601String(),
          },
        };
      api.offlinePlan = true;
      await openPhone(tester, api);
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Add account');
      await _select(tester, 'subtype:bank', 'Liability');
      await _field(tester, 'name', 'Weekend card');
      await _field(tester, 'provider', 'Issuer');
      await _field(tester, 'displayOrder', '12');
      await _field(tester, 'creditLimit', '5000');
      await _field(tester, 'amount', '-23.50');
      await _tapButton(tester, 'Save');
      final key = api.planKeys.single;
      final Json saved = jsonDecode(
        (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
      );
      final Json card = saved['items'].single['body'];
      expect(card['amount'], '-23.50');
      expect(card['creditLimit'], '5000');
      expect(card['displayOrder'], 12);
      expect(card['visibility'], 'private');
      expect(api.writes, isEmpty);
      api.offlinePlan = false;
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Sync now');
      expect(api.planKeys, [key, key]);
      expect(api.writes.single['provider'], 'Issuer');
      expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );

  testWidgets(
    'Changing private account details requires a review of the current revision',
    (tester) async {
      final api = _Finance()
        ..expectedPlanKind = 'account'
        ..stateOverrides = {
          'preferences': {'offlineMB': 32},
          'sync': {
            'deviceId': 'account-test',
            'memberId': 'u',
            'scope': 'mine',
            'cursor': 'account-start',
            'planWrites': true,
            'accountWrites': true,
            'leaseUntil': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 12))
                .toIso8601String(),
          },
        };
      final body = privatePlanBody({
        'id': 'acct-review',
        'name': 'Personal card',
        'version': 1,
        'kind': 'account',
        'subtype': 'liability',
        'amount': '-33.112',
        'currency': 'KWD',
        'visibility': 'private',
        'provider': 'My issuer',
        'creditLimit': '100',
        'rail': 'Card',
        'displayOrder': 3,
        'owner': 'u',
        'archived': false,
        'hasHistory': true,
        'saved': 'old',
      });
      expect(body.keys, isNot(contains('owner')));
      expect(body.keys, isNot(contains('saved')));
      api.items.add({
        ...body,
        'version': 2,
        'provider': 'New issuer',
        'owner': 'u',
      });
      FlutterSecureStorage.setMockInitialValues({
        LedgerApi.pendingKey: jsonEncode({
          'origin': 'https://ledger.example',
          'memberId': 'u',
          'deviceId': 'account-test',
          'items': [
            {
              'key': 'pending',
              'scope': 'mine',
              'body': body,
              'accounts': [
                {'id': 'acct-review', 'version': 1},
              ],
            },
          ],
        }),
      });
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Journal');
      await tapLabel(tester, 'Review account changes');
      expect(find.textContaining('My issuer'), findsWidgets);
      expect(find.textContaining('New issuer'), findsWidgets);
      expect(api.writes, isEmpty);
      await tapLabel(tester, 'Use my version');
      expect(api.writes.single['version'], 2);
      expect(api.writes.single['provider'], 'My issuer');
      expect(api.planKeys.single, isNot('pending'));
      expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );

  test('A private goal only sends plan fields and the original version', () {
    final body = privatePlanBody({
      'id': 'g',
      'version': 3,
      'kind': 'goal',
      'name': 'Later',
      'amount': '500.02',
      'currency': 'EGP',
      'saved': '35.71',
      'visibility': 'private',
      'owner': 'u',
      'accountId': 'a',
      'subtype': 'extra',
    });
    expect(body, {
      'id': 'g',
      'version': 3,
      'kind': 'goal',
      'name': 'Later',
      'amount': '500.02',
      'currency': 'EGP',
      'saved': '35.71',
      'visibility': 'private',
    });
    expect(
      () => privatePlanBody({...body, 'visibility': 'member'}),
      throwsA(isA<ApiFailure>()),
    );
  });

  testWidgets(
    'Private budget survives a lost reply and syncs with its original key',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = _Finance()
        ..offlinePlan = true
        ..stateOverrides = {
          'budgetMonth': '2026-12',
          'budgetProgress': <String, dynamic>{},
          'preferences': {'offlineMB': 32},
          'sync': {
            'deviceId': 'budget-test',
            'memberId': 'u',
            'scope': 'mine',
            'cursor': 'budget-start',
            'planWrites': true,
            'leaseUntil': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 12))
                .toIso8601String(),
          },
        };
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Budgets');
      await tapLabel(tester, 'Add budget');
      await _field(tester, 'name', 'Food');
      await _field(tester, 'amount', '500.12');
      await _field(tester, 'category', 'Groceries');
      await _tapButton(tester, 'Save');
      final first = api.planKeys.single;
      final Json data = jsonDecode(
        (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
      );
      expect(data['items'].single['key'], first);
      expect(data['items'].single['body']['amount'], '500.12');
      expect(data['items'].single['body']['category'], 'Groceries');
      expect(data['items'].single['body']['visibility'], 'private');
      api.offlinePlan = false;
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Sync now');
      expect(api.planKeys, [first, first]);
      expect(api.writes.single['amount'], '500.12');
      expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );
  for (final timing in ['none', 'dialog', 'refresh']) {
    final changedAgain = timing != 'none';
    testWidgets(
      'Private plan approval checks the reviewed revision, intervening edit $timing',
      (tester) async {
        final body = <String, dynamic>{
          'kind': 'budget',
          'id': 'p',
          'name': 'Groceries',
          'category': 'Food',
          'threshold': 80,
          'visibility': 'private',
          'version': 1,
          'amount': '411.22',
          'currency': 'EGP',
        };
        final api = _Finance()
          ..stateOverrides = {
            'budgetMonth': '2026-12',
            'budgetProgress': <String, dynamic>{},
            'preferences': {'offlineMB': 32},
            'sync': {
              'deviceId': 'budget-test',
              'memberId': 'u',
              'scope': 'mine',
              'cursor': 'budget-start',
              'planWrites': true,
              'leaseUntil': DateTime.now()
                  .toUtc()
                  .add(const Duration(minutes: 12))
                  .toIso8601String(),
            },
          };
        api.items.add({
          ...body,
          'owner': 'u',
          'version': 2,
          'amount': '333.44',
        });
        FlutterSecureStorage.setMockInitialValues({
          LedgerApi.pendingKey: jsonEncode({
            'origin': 'https://ledger.example',
            'memberId': 'u',
            'deviceId': 'budget-test',
            'items': [
              {
                'key': 'stale',
                'scope': 'mine',
                'body': body,
                'accounts': [
                  {
                    'id': 'p',
                    'kind': 'budget',
                    'version': 1,
                    'currency': 'EGP',
                  },
                ],
              },
            ],
          }),
        });
        await openPhone(tester, api);
        await tapLabel(tester, 'More');
        await tapLabel(tester, 'Journal');
        await tapLabel(tester, 'Review plan changes');
        expect(find.textContaining('333.44'), findsWidgets);
        expect(find.textContaining('411.22'), findsWidgets);
        expect(api.writes, isEmpty);
        if (changedAgain) {
          // The dialog sees updates to the current snapshot. Use a separate
          // list for a competing write visible only at the next refresh.
          final records = timing == 'dialog' ? api.items : api.items.toList();
          if (timing == 'refresh') {
            api.stateOverrides['records'] = records;
          }
          records.last = {...api.items.last, 'version': 3, 'amount': '222.11'};
        }
        await tapLabel(tester, 'Use my version');
        final raw = await LedgerApi.storage.read(key: LedgerApi.pendingKey);
        if (changedAgain) {
          expect(api.writes, isEmpty);
          final Json queue = jsonDecode(raw!);
          expect(
            queue['items'].single['body']['version'],
            timing == 'dialog' ? 1 : 2,
          );
          expect(queue['items'].single['key'] == 'stale', timing == 'dialog');
          expect(queue['items'].single['body']['amount'], '411.22');
        } else {
          expect(api.planKeys.single, isNot('stale'));
          expect(api.writes.single, {...body, 'version': 2});
          expect(raw, isNull);
        }
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pumpAndSettle();
      },
    );
  }
  test('Queued journal receipts keep the owner, checksum and exact revision without copying files', () {
    final doc = <String, dynamic>{
      'owner': 'one',
      'id': 'saved',
      'revision': 3,
      'sha256': 'a' * 64,
      'data': 'secret',
    };
    final ref = journalReceipt(doc, 'one');
    expect(
      ref.keys,
      unorderedEquals(['documentId', 'documentRevision', 'documentSha256']),
    );
    expect(receiptMatches(ref, [doc], 'one'), isTrue);
    expect(receiptMatches(ref, [doc], 'two'), isFalse);
    expect(
      receiptMatches(ref, [
        {...doc, 'revision': 4},
      ], 'one'),
      isFalse,
    );
    expect(
      receiptMatches(ref, [
        {...doc, 'sha256': 'b' * 64},
      ], 'one'),
      isFalse,
    );
    expect(receiptMatches(ref, [], 'one'), isFalse);
    expect(receiptMatches({}, [], 'one'), isTrue);
    expect(() => journalReceipt(doc, 'two'), throwsA(isA<ApiFailure>()));
  });

  for (final broken in [false, true]) {
    testWidgets(
      'An interrupted receipt keeps its key and requires verification, corrupt=$broken',
      (tester) async {
        FlutterSecureStorage.setMockInitialValues({});
        final channel = tester.binding.defaultBinaryMessenger;
        final pieces = <int, Uint8List>{};
        channel.setMockMethodCallHandler(LedgerApi.scanChannel, (call) async {
          final a = call.arguments as Map;
          if (call.method == 'retainScans') {
            if ((a['ids'] as List).isEmpty) pieces.clear();
            return true;
          }
          expect(a['app'], 'receipts');
          expect(base64.decode(a['key']), hasLength(32));
          if (call.method == 'store') pieces[a['part']] = a['bytes'];
          if (call.method == 'bookBlock') {
            return broken
                ? Uint8List.fromList(ascii.encode('%PDF-7.7'))
                : pieces[a['part']];
          }
          return true;
        });
        addTearDown(
          () => channel.setMockMethodCallHandler(LedgerApi.scanChannel, null),
        );
        final api = _ReceiptApi()
          ..interrupted = true
          ..stateOverrides = {
            'preferences': {'offlineMB': 32},
            'sync': {
              'deviceId': 'receipt-phone',
              'scope': 'mine',
              'memberId': 'u',
              'cursor': '1',
              'scanWrites': true,
              'leaseUntil': DateTime.now()
                  .toUtc()
                  .add(const Duration(minutes: 12))
                  .toIso8601String(),
            },
          };
        await _startScan(tester, api);
        await tester.pumpAndSettle();
        final key = api.uploadFields!['scanKey'];
        expect(key, isNotEmpty);
        expect(api.uploadFields!['scanDevice'], 'receipt-phone');
        final Json saved = jsonDecode(
          (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
        );
        expect(saved['receipts'].single['name'], 'receipt.pdf');
        expect(saved['items'], isEmpty);
        expect(saved['drafts'], isEmpty);
        expect(pieces, hasLength(1));
        api.interrupted = false;
        await tester.tap(find.byTooltip('Scan receipt'));
        await tester.pumpAndSettle();
        await tapLabel(tester, 'Receipts on this device');
        await tapLabel(tester, 'Read receipt');
        expect(api.uploadFields!['scanKey'], key);
        expect(api.writes, isEmpty);
        if (broken) {
          expect(api.attempts, 1);
          expect(find.text('Save review'), findsNothing);
          expect(
            await LedgerApi.storage.read(key: LedgerApi.pendingKey),
            isNotNull,
          );
          await api.purgePending();
        } else {
          expect(api.attempts, 2);
          await _scroll(tester, find.text('Save review'));
          expect(find.text('Save review'), findsOneWidget);
        }
        expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
        expect(pieces, isEmpty);
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pumpAndSettle();
      },
    );
  }

  testWidgets('A slow private scan stays out of the household view', (
    tester,
  ) async {
    final pending = Completer<void>();
    final api = _ReceiptApi()..scanning = pending;
    await _startScan(tester, api);
    await tester.tap(find.byIcon(Icons.house_outlined));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    await tester.tap(find.text('Household').last);
    await tester.pumpAndSettle();
    expect(api.stateRequests.last, 'state?scope=household');
    // Returning to the same scope must not revive a previous scan.
    await tester.tap(find.byIcon(Icons.house_outlined));
    await tester.pumpAndSettle();
    await tapLabel(tester, 'My view');
    final before = api.stateRequests.length;
    pending.complete();
    await tester.pumpAndSettle();
    expect(api.stateRequests, hasLength(before));
    expect(find.text('Review receipt'), findsNothing);
    expect(api.writes, isEmpty);
  });

  testWidgets('Signing out during a scan never refreshes the next member', (
    tester,
  ) async {
    final pending = Completer<void>();
    final api = _ReceiptApi()..scanning = pending;
    await _startScan(tester, api);
    await tester.tap(find.byTooltip('Account'));
    // The deliberately pending scan keeps the progress bar animating.
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    await tester.tap(find.text('Sign out'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    await tester.tap(find.widgetWithText(FilledButton, 'Sign out'));
    await tester.pumpAndSettle();
    expect(api.token, isEmpty);
    api.stateOverrides = {
      'me': {
        'id': 'v',
        'name': 'Sara',
        'email': 'sara@example.com',
        'role': 'member',
      },
    };
    await tester.enterText(
      find.byKey(const ValueKey('email')),
      'sara@example.com',
    );
    await tester.enterText(
      find.byKey(const ValueKey('password')),
      'login fixture',
    );
    await tapLabel(tester, 'Sign in');
    expect(api.token, 'next-member');
    final before = api.stateRequests.length;
    pending.complete();
    await tester.pumpAndSettle();
    expect(api.stateRequests, hasLength(before));
    expect(find.text('Review receipt'), findsNothing);
    expect(api.writes, isEmpty);
  });

  for (final phase in ['review', 'post']) {
    testWidgets(
      'Delayed receipt $phase cannot update or sign out a replacement session',
      (tester) async {
        final pending = Completer<void>();
        final api = _ReceiptApi();
        if (phase == 'review') {
          api.reviewing = pending;
        } else {
          api.posting = pending;
        }
        await _startScan(tester, api);
        await tester.pumpAndSettle();
        await _tapButton(tester, 'Save review');
        if (phase == 'post') {
          await tapLabel(tester, 'Continue');
          await _tapButton(tester, 'Post');
        }
        expect(find.text('Saving…'), findsOneWidget);
        final before = api.stateRequests.length;
        api.token = 'replacement';
        if (phase == 'post') {
          pending.completeError(const ApiFailure('Expired', 401));
        } else {
          pending.complete();
        }
        await tester.pumpAndSettle();
        expect(api.token, 'replacement');
        expect(api.stateRequests, hasLength(before));
        expect(find.text('Create an expense?'), findsNothing);
        expect(find.textContaining('Your view changed'), findsOneWidget);
        expect(find.text('Expired'), findsNothing);
      },
    );
  }

  testWidgets(
    'Past cash flow uses dated rates and never fills missing rates with today’s quote',
    (tester) async {
      final api = _Finance();
      final dated = {
        'income': '90.00',
        'expense': '35.25',
        'refund': '3.00',
        'adjustment': '5.00',
      };
      final spot = {'a': '10', 'b': '250'};
      for (final kind in [...dated.keys, 'fee']) {
        api.items.add({
          'id': kind,
          'owner': 'u',
          'date': day(),
          'accountId': 'b',
          'category': 'Travel',
          'name': 'Foreign $kind',
          'currency': 'USD',
          'amount': '2.00',
          'kind': ['expense', 'fee', 'adjustment'].contains(kind)
              ? 'expense'
              : 'income',
          'journalKind': kind,
        });
        spot[kind] = '100.00';
      }
      api.stateOverrides = {'values': spot, 'historicalValues': dated};
      await openPhone(tester, api);
      expect(find.text('90.00'), findsOneWidget);
      expect(find.text('32.25'), findsOneWidget);
      expect(find.text('57.75'), findsOneWidget);
      expect(find.textContaining('Partial cash flow'), findsOneWidget);
      final painter = tester
          .widgetList<CustomPaint>(find.byType(CustomPaint))
          .map((p) => p.painter)
          .whereType<Trend>()
          .single;
      expect(painter.series.last, 52.75);
      await tapLabel(tester, 'Accounts');
      expect(find.text('EGP 260.00'), findsOneWidget);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Reports');
      _expectReportAmount('Expenses', 'EGP 32.25');
      _expectReportAmount('Net cash movement', 'EGP 52.75');
      expect(find.text('Unpriced entries excluded.'), findsOneWidget);
      await _scroll(tester, find.text('Travel'));
      _expectReportAmount('Travel', 'EGP 32.25');
    },
  );
  testWidgets('Late corrections cannot overwrite a newer recorded valuation', (
    tester,
  ) async {
    final api = _HistoryApi()..hold = true;
    await openPhone(tester, api);
    await tapLabel(tester, 'Value on a date');
    await tapLabel(tester, 'OK');
    expect(find.text('EGP 49.00'), findsOneWidget);
    await tester.tap(find.text('Corrected'));
    await tester.pump();
    await tester.tap(find.text('As recorded'));
    await tester.pumpAndSettle();
    api.delayed.complete({
      'mode': 'corrected',
      'currency': 'EGP',
      'netWorth': '20.00',
    });
    await tester.pumpAndSettle();
    expect(find.text('EGP 49.00'), findsOneWidget);
    expect(find.text('EGP 20.00'), findsNothing);
    api.hold = false;
    await tapLabel(tester, 'Corrected');
    expect(find.text('EGP 50.50'), findsOneWidget);
    expect(find.text('Snapshot revision 2'), findsOneWidget);
    expect(api.modes, ['recorded', 'corrected', 'recorded', 'corrected']);
  });

  testWidgets(
    'Historical conversion preserves native headline, gap and price provenance',
    (tester) async {
      final api = _HistoryApi();
      String? csv;
      final channel = tester.binding.defaultBinaryMessenger;
      channel.setMockMethodCallHandler(device, (call) async {
        expect(call.method, 'save');
        csv = utf8.decode(call.arguments['bytes']);
        return true;
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      await openPhone(tester, api);
      tester.view.physicalSize = const Size(480, 1120);
      await tester.pumpAndSettle();
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Markets');
      await tapLabel(tester, 'EX · US');
      await tapLabel(tester, 'Candles');
      await tapLabel(tester, 'EGP · Historical FX');
      await tester.drag(find.byType(ListView).last, const Offset(0, 640));
      await tester.pumpAndSettle();
      expect(find.textContaining('Latest · USD 4.60'), findsOneWidget);
      expect(find.textContaining('Missing FX'), findsOneWidget);
      expect(find.textContaining('Native close · USD 4.50'), findsOneWidget);
      expect(
        tester
            .widget<ChoiceChip>(find.widgetWithText(ChoiceChip, 'Candles'))
            .onSelected,
        isNull,
      );
      await _tapButton(tester, 'Export CSV');
      expect(csv, contains('fxVersion'));
      expect(csv, contains('"EGP","USD"'));
      expect(csv, contains('"4.50","50","2026-01-01","Fixture","7"'));
      await _tapButton(tester, 'Newest');
      expect(find.text('Oldest'), findsOneWidget);
      expect(
        tester.getTopLeft(find.text('2026-01-01').last).dy,
        lessThan(tester.getTopLeft(find.text('2026-01-03').last).dy),
      );
    },
  );

  testWidgets(
    'Image scan keeps original bytes, flags duplicates and confirms totals before posting',
    (tester) async {
      final api = _ReceiptApi();
      final channel = tester.binding.defaultBinaryMessenger;
      final png = base64Decode(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
      );
      channel.setMockMethodCallHandler(device, (call) async {
        expect(call.method, 'camera');
        return {'name': 'receipt.png', 'bytes': png};
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Documents');
      await tapLabel(tester, 'Scan a receipt');
      await tester.tap(find.text('Take a photo'));
      await tester.pump();
      for (
        int i = 0;
        i < 15 && find.text('Adjust receipt').evaluate().isEmpty;
        i++
      ) {
        await tester.runAsync(
          () => Future<void>.delayed(const Duration(milliseconds: 60)),
        );
        await tester.pump(const Duration(milliseconds: 120));
      }
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Rotate right'));
      await tester.pumpAndSettle();
      await _tapButton(tester, 'Read receipt');
      expect(api.uploadFields!['rotate'], '90');
      expect(api.uploadFields!['scan'], '1');
      expect(api.document['sha256'], sha256.convert(png).toString());
      expect(find.textContaining('matches a saved document'), findsOneWidget);
      expect(api.writes, isEmpty);
      await _field(tester, 'total', '13.50');
      await _tapButton(tester, 'Save review');
      expect(api.writes, isEmpty);
      await tapLabel(tester, 'Keep total');
      expect(api.writes.single['confirmMismatch'], true);
      expect(api.writes.single['items'].first['name'], 'Cookies');
      await tapLabel(tester, 'Continue');
      expect(find.text('Post transaction'), findsOneWidget);
      await _tapButton(tester, 'Post');
      expect(api.writes.last['documentId'], 'doc1');
      expect(api.writes.last['amount'], '13.50');
      expect(api.writes.last['accountId'], 'a');
    },
  );

  testWidgets(
    'Replacing a shared document requires an explicit confirmation and the current hash',
    (tester) async {
      final api = _ReceiptApi();
      api.stateOverrides = {
        'documents': [api.document],
      };
      api.items.add({
        'kind': 'expense',
        'name': 'Cookies',
        'id': 'old',
        'owner': 'u',
        'currency': 'EGP',
        'amount': '10',
        'date': day(),
        'documentId': 'doc1',
        'visibility': 'household',
        'accountId': 'a',
      });
      final channel = tester.binding.defaultBinaryMessenger;
      channel.setMockMethodCallHandler(device, (call) async {
        expect(call.method, 'pick');
        return {
          'name': 'new.pdf',
          'bytes': Uint8List.fromList(ascii.encode('%PDF-1.7')),
        };
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Documents');
      await tapLabel(tester, 'receipt.png');
      await tapLabel(tester, 'Replace document');
      expect(api.uploadFields, isNull);
      expect(find.textContaining('This file is shared'), findsOneWidget);
      await tapLabel(tester, 'Choose file');
      expect(api.uploadFields, {
        'revision': '1',
        'sha256': 'previous',
        'confirmShared': '1',
      });
    },
  );
  testWidgets('Budget displays signed rollover and marks incomplete history', (
    tester,
  ) async {
    final api = _Finance();
    api.items.add({
      'kind': 'budget',
      'name': 'Groceries',
      'category': 'Food',
      'rollover': 'balance',
      'startMonth': '2026-09',
      'threshold': 75,
      'amount': '100',
      'currency': 'EGP',
      'owner': 'u',
      'id': 'food',
    });
    api.stateOverrides = {
      'budgetMonth': '2026-12',
      'budgetProgress': {
        'food': {
          'status': 'warning',
          'month': '2026-12',
          'carried': '-20.00',
          'available': '80.00',
          'monthlyLimit': '100.00',
          'spent': '60.00',
          'remaining': '20.00',
          'threshold': 75,
          'missing': 0,
        },
      },
    };
    await openPhone(tester, api);
    expect(find.text('Monthly budgets'), findsOneWidget);
    await tapLabel(tester, 'More');
    await tapLabel(tester, 'Budgets');
    expect(find.text('Warning threshold reached · 75%'), findsOneWidget);
    expect(find.text('EGP -20.00'), findsOneWidget);
    expect(find.text('EGP 80.00'), findsOneWidget);
    await tester.tap(find.byTooltip('Previous month'));
    await tester.pumpAndSettle();
    expect(find.text('November 2026'), findsOneWidget);
    expect(
      find.textContaining('Missing historical exchange rates'),
      findsOneWidget,
    );
    expect(find.text('Remaining'), findsNothing);
    await tapLabel(tester, 'Current month');
    expect(find.text('EGP -20.00'), findsOneWidget);
  });
  testWidgets(
    'Budget validates threshold and posts the installation month as rollover start',
    (tester) async {
      final api = _Finance()
        ..stateOverrides = {
          'budgetMonth': '2026-12',
          'budgetProgress': <String, dynamic>{},
        };
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Budgets');
      await tapLabel(tester, 'Add budget');
      await _field(tester, 'name', 'Food');
      await _field(tester, 'amount', '250');
      await _field(tester, 'category', 'Groceries');
      await _select(tester, 'rollover:none', 'Carry unused funds');
      await _field(tester, 'threshold', '120');
      await _tapButton(tester, 'Save');
      expect(api.writes, isEmpty);
      await _field(tester, 'threshold', '70');
      await _tapButton(tester, 'Save');
      expect(api.writes.single['rollover'], 'surplus');
      expect(api.writes.single['threshold'], 70);
      expect(api.writes.single['startMonth'], '2026-12');
    },
  );
  testWidgets(
    'Activity export preserves history account, tag and refund filters',
    (tester) async {
      final api = _Finance();
      api.items.first['archived'] = true;
      api.items.add({
        'kind': 'income',
        'journalKind': 'refund',
        'name': 'Rebate',
        'id': 'journal_refund',
        'currency': 'EGP',
        'amount': '1',
        'accountId': 'a',
        'owner': 'u',
        'date': day(),
        'tags': ['family'],
      });
      await openPhone(tester, api);
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Household account');
      await tapLabel(tester, 'View account history');
      await tester.enterText(find.byType(TextField), 'family');
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Refund');
      expect(find.text('Rebate'), findsOneWidget);
      await tester.tap(find.byTooltip('Export'));
      await tester.pumpAndSettle();
      await _tapButton(tester, 'Choose where to save');
      expect(Uri.parse(api.downloaded!).queryParameters, {
        'scope': 'mine',
        'accountId': 'a',
        'kind': 'refund',
        'q': 'family',
      });
    },
  );
  test(
    'Currency formatting keeps large values and rounds half away from zero',
    () {
      expect(
        money('999999999999999.999', 'KWD'),
        'KWD 999,999,999,999,999.999',
      );
      expect(money('100000000000000.005', 'EGP'), 'EGP 100,000,000,000,000.01');
      expect(money('-12.5', 'JPY'), 'JPY -13');
      expect(money(null, 'EGP'), 'No quote');
    },
  );

  testWidgets(
    'Liability form sends a negative opening, credit limit and integer order',
    (tester) async {
      final api = _Finance();
      await openPhone(tester, api);
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Add account');
      await _select(tester, 'subtype:bank', 'Liability');
      await _field(tester, 'name', 'Card');
      await _field(tester, 'provider', 'Issuer');
      await _field(tester, 'displayOrder', '12');
      await _field(tester, 'creditLimit', '5000');
      await _field(tester, 'amount', '-23.50');
      await _tapButton(tester, 'Save');
      final card = api.writes.single;
      expect(card['subtype'], 'liability');
      expect(card['provider'], 'Issuer');
      expect(card['displayOrder'], 12);
      expect(card['amount'], '-23.50');
      expect(card['creditLimit'], '5000');
    },
  );

  testWidgets(
    'Archived accounts retain history and cannot be selected for new transactions',
    (tester) async {
      final api = _Finance();
      api.items.first['hasHistory'] = true;
      api.stateOverrides = {
        'balances': {'a': '0', 'b': '5'},
        'values': {'a': '0', 'b': '250'},
      };
      await openPhone(tester, api);
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Household account');
      expect(find.text('Remove'), findsNothing);
      await tapLabel(tester, 'Archive account');
      await tapLabel(tester, 'Archive');
      expect(api.writes.single, {'version': 1, 'archived': true});
      expect(find.text('Archived accounts'), findsOneWidget);
      await _newEntry(tester);
      expect(find.byKey(const ValueKey('accountId:b')), findsOneWidget);
      expect(find.text('Household account · EGP'), findsNothing);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Household account');
      expect(find.text('Edit'), findsNothing);
      await tapLabel(tester, 'Restore account');
      await tapLabel(tester, 'Restore');
      expect(api.writes.last, {'version': 2, 'archived': false});
      expect(find.text('Archived accounts'), findsNothing);
    },
  );

  testWidgets(
    'Journal validates the exact split sum and sends line-level categories',
    (tester) async {
      final api = _Finance();
      await openPhone(tester, api);
      await _newEntry(tester);
      await _field(tester, 'name', 'Store');
      await _field(tester, 'amount', '0.30');
      await tapLabel(tester, 'Split by category');
      final section = find
          .ancestor(of: find.text('Line 1'), matching: find.byType(Container))
          .first;
      Future<void> part(String id, int line, String value) async {
        final field = find
            .descendant(of: section, matching: find.byKey(ValueKey(id)))
            .at(line);
        await tester.ensureVisible(field);
        await tester.pumpAndSettle();
        await tester.enterText(field, value);
        await tester.pumpAndSettle();
      }

      await part('category', 0, 'Food');
      await part('subcategory', 0, 'Bakery');
      await part('amount', 0, '0.10');
      await part('category', 1, 'Health');
      await part('amount', 1, '0.19');
      await _field(tester, 'tags', 'Family, food');
      await _tapButton(tester, 'Post');
      expect(api.journal, isEmpty);
      expect(
        find.text('Split amounts must add up to the full amount.'),
        findsOneWidget,
      );
      await _scroll(tester, find.text('Line 2'), delta: -200);
      await part('amount', 1, '0.20');
      await _tapButton(tester, 'Post');
      expect(api.journal.single['splits'], [
        {'category': 'Food', 'subcategory': 'Bakery', 'amount': '0.10'},
        {'category': 'Health', 'amount': '0.20'},
      ]);
      expect(api.journal.single.containsKey('category'), isFalse);
      expect(api.journal.single['tags'], ['Family', 'food']);
      await tapLabel(tester, 'Store');
      expect(find.text('Food / Bakery'), findsOneWidget);
    },
  );

  testWidgets(
    'Adjustment direction is explicit and does not create a transfer',
    (tester) async {
      final api = _Finance();
      await openPhone(tester, api);
      await _newEntry(tester);
      await _select(tester, 'kind:expense', 'Balance adjustment');
      await _select(tester, 'direction:increase', 'Decrease balance');
      await _field(tester, 'name', 'Counted cash');
      await _field(tester, 'amount', '7.10');
      await _tapButton(tester, 'Post');
      expect(api.journal.single['kind'], 'adjustment');
      expect(api.journal.single['direction'], 'decrease');
      expect(api.journal.single['toId'], isNull);
      expect(api.journal.single['splits'], isNull);
    },
  );

  testWidgets(
    'Refunds offset categories and adjustments stay out of earned income and spending',
    (tester) async {
      final api = _Finance();
      final values = {'a': '10', 'b': '250'};
      for (final flow in [
        ('income', 'income', '500'),
        ('expense', 'expense', '100.10'),
        ('refund', 'income', '30.11'),
        ('adjustment', 'expense', '50.00'),
        ('fee', 'expense', '0.01'),
      ]) {
        api.items.add({
          'id': 'journal_${flow.$1}',
          'accountId': 'a',
          'owner': 'u',
          'currency': 'EGP',
          'name': 'Payment ${flow.$1}',
          'date': day(),
          'amount': flow.$3,
          'category': 'Food',
          'kind': flow.$2,
          'journalKind': flow.$1,
        });
        values['journal_${flow.$1}'] = flow.$3;
      }
      api.stateOverrides = {'values': values};
      api.items.add({
        'kind': 'budget',
        'name': 'Meals',
        'category': 'food',
        'amount': '200',
        'id': 'limit',
        'currency': 'EGP',
      });
      await openPhone(tester, api);
      expect(find.text('500.00'), findsOneWidget);
      expect(find.text('70.00'), findsOneWidget);
      expect(find.text('430.00'), findsOneWidget);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Reports');
      _expectReportAmount('Expenses', 'EGP 70.00');
      _expectReportAmount('Net cash movement', 'EGP 380.00');
      await _scroll(tester, find.text('Food'));
      _expectReportAmount('Food', 'EGP 70.00');
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Budgets');
      expect(find.text('EGP 70.00'), findsOneWidget);
      expect(find.text('EGP 130.00'), findsOneWidget);
    },
  );

  testWidgets(
    'Credit limit blocks the due payment and allows a deliberate skip',
    (tester) async {
      final api = _Finance();
      api.items.first.addAll({'subtype': 'liability', 'creditLimit': '500'});
      api.stateOverrides = {
        'balances': {'a': '-490', 'b': '5'},
      };
      api.items.add({
        'kind': 'recurring',
        'accountId': 'a',
        'date': day(),
        'nextDate': day(),
        'blocked': true,
        'id': 'dues',
        'name': 'Club dues',
        'amount': '11',
        'subtype': 'expense',
        'version': 4,
        'currency': 'EGP',
        'owner': 'u',
      });
      await openPhone(tester, api);
      await tapLabel(tester, 'Club dues');
      expect(find.textContaining('This payment is pending'), findsOneWidget);
      await tapLabel(tester, 'Change next amount');
      await _field(tester, 'amount', '10.01');
      await _tapButton(tester, 'Save amount');
      expect(find.text('Exceeds the current credit limit'), findsOneWidget);
      expect(api.writes, isEmpty);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Club dues');
      await tapLabel(tester, 'Skip once');
      await tapLabel(tester, 'Skip');
      expect(api.writes.single, {
        'version': 4,
        'action': 'skip',
        'date': day(),
      });
    },
  );

  for (final damaged in [false, true]) {
    testWidgets(
      'CSV verifies bytes, mapping and preview before import, damaged=$damaged',
      (tester) async {
        final api = _Finance()..damagedFile = damaged;
        final channel = tester.binding.defaultBinaryMessenger;
        channel.setMockMethodCallHandler(device, (call) async {
          expect(call.method, 'pick');
          return {
            'bytes': Uint8List.fromList(
              utf8.encode(
                'Value,Date,Title,Vendor,Department\n20,2026-01-01,Fruit,Market,Food',
              ),
            ),
            'name': 'expense.csv',
          };
        });
        addTearDown(() => channel.setMockMethodCallHandler(device, null));
        await openPhone(tester, api);
        await tapLabel(tester, 'More');
        await tapLabel(tester, 'Import CSV');
        expect(api.uploads.single['inspect'], '1');
        if (damaged) {
          expect(
            find.textContaining('File verification failed'),
            findsOneWidget,
          );
          return;
        }
        await _select(tester, 'category:', 'Department');
        await _tapButton(tester, 'Preview rows');
        expect(jsonDecode(api.uploads.last['mapping']!), {
          'amount': 'Value',
          'date': 'Date',
          'description': 'Title',
          'shop': 'Vendor',
          'category': 'Department',
        });
        expect(find.textContaining('Already in this account'), findsOneWidget);
        expect(
          find.textContaining('1 of 1 eligible private expense selected'),
          findsOneWidget,
        );
        await _tapButton(tester, 'Confirm selected rows');
        expect(api.uploads, hasLength(2));
        await tapLabel(tester, 'Import selected');
        expect(jsonDecode(api.uploads.last['selected']!), {'0': ''});
        expect(api.uploads.last['previewHash'], 'preview-verified');
        expect(api.uploads.last['confirm'], '1');
        expect(api.uploads.last['mapping'], api.uploads[1]['mapping']);
      },
    );
  }
}
