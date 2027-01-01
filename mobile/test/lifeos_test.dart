import 'dart:convert';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi, openPhone, tapLabel;

class _Api extends FakeApi {
  _Api() : super(loggedIn: true);
  final requests = <String>[];
  final keys = <String>[];
  final journal = <Json>[];
  final checks = <String>[];
  bool disconnected = false, lostReply = false;
  bool watched = false, closeOnly = false, expired = false, owner = true;
  void addRule({String ownerId = 'u', bool paused = false, bool skip = false}) {
    items.add({
      'id': 'rent',
      'name': 'Flat rent',
      'owner': ownerId,
      'kind': 'recurring',
      'subtype': 'expense',
      'currency': 'KWD',
      'amount': '352.715',
      'date': '2026-10-31',
      'nextDate': '2027-01-31',
      'frequency': 'monthly',
      'paused': paused,
      'version': 6,
      'accountId': 'a',
      'visibility': 'household',
      if (skip) 'exceptionDate': '2027-01-31',
    });
  }

  Json get symbol => {
    'id': 'EGX-COMI',
    'ticker': 'COMI',
    'name': 'CIB',
    'venue': 'EGX',
    'currency': 'EGP',
    'unit': 'share',
    'kind': 'stock',
    'zone': 'Africa/Cairo',
    'status': 'stale',
    'price': '104.125',
    'asOf': '2026-12-15T11:00:00Z',
    'source': 'Fixture',
    'watched': watched,
  };

  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (!path.startsWith('v1/finance/')) {
      final data = await super.request(
        path,
        method: method,
        body: body,
        key: key,
        authenticated: authenticated,
      );
      if (!owner && data['me'] != null) data['me']['role'] = 'member';
      return data;
    }
    if (expired) throw const ApiFailure('Expired', 401);
    requests.add('$method $path');
    final uri = Uri.parse(path);
    switch (uri.path) {
      case 'v1/finance/schedules/rent/next':
        writes.add(body!);
        final rule = items.singleWhere((r) => r['id'] == 'rent');
        final next = Json.of(rule)
          ..remove('exceptionDate')
          ..remove('exceptionAmount');
        next['version']++;
        if (body['action'] != 'reset') next['exceptionDate'] = body['date'];
        if (body['action'] == 'amount') {
          next['exceptionAmount'] = body['amount'];
        }
        items[items.indexOf(rule)] = next;
        return {'ok': true};
      case 'v1/finance/valuation':
        return {
          'netWorth': '172.048',
          'currency': 'KWD',
          'partial': true,
          'excluded': ['b'],
          'asOf': '2026-12-15T12:00:00Z',
          'values': {'a': '172.048'},
        };
      case 'v1/finance/instruments':
        return {
          'items': [symbol],
        };
      case 'v1/finance/alerts':
        return {'items': []};
      case 'v1/finance/watchlists':
        return {
          'items': [if (watched) symbol],
        };
      case 'v1/finance/watchlists/EGX-COMI':
        watched = method == 'PUT';
        return {'ok': true};
      case 'v1/finance/instruments/EGX-COMI/history':
        return {
          'instrument': symbol,
          'earliest': '2026-12-06',
          'latest': '2026-12-07',
          'items': [
            for (final d in ['06', '07'])
              {
                'date': '2026-12-$d',
                'at': '2026-12-${d}T11:00:00Z',
                if (!closeOnly) ...{
                  'open': '100',
                  'high': '110',
                  'low': '99',
                  'volume': '42',
                },
                'close': d == '06' ? '101.59' : '103.625',
                'revision': 1,
                'partial': false,
                'source': 'Fixture',
              },
          ],
        };
      case 'v1/finance/transactions/status':
        checks.add(key!);
        return {
          'status': journal.isEmpty
              ? 'unposted'
              : (journal.single['amount'] == body!['amount']
                    ? 'posted'
                    : 'different'),
        };
      case 'v1/finance/transactions':
        if (method == 'GET') return {'transactions': journal};
        keys.add(key!);
        if (disconnected) throw const ApiFailure('Offline', 0, true);
        journal.add({
          ...body!,
          'id': 't',
          'currency': 'EGP',
          'canReverse': true,
        });
        if (lostReply) {
          throw const ApiFailure('Connection interrupted', 0, true);
        }
        return {'id': 't', 'ok': true};
      case 'v1/finance/transactions/t/reverse':
        keys.add(key!);
        journal.single['canReverse'] = false;
        journal.single['reversedBy'] = 'reverse-t';
        return {'id': 'reverse-t', 'ok': true};
      default:
        throw StateError(path);
    }
  }
}

Future<_Api> _openJournal(WidgetTester tester) async {
  FlutterSecureStorage.setMockInitialValues({});
  final api = _Api();
  api.stateOverrides = {
    'preferences': {'offlineMB': 32},
    'sync': {
      'deviceId': 'fixture',
      'memberId': 'u',
      'cursor': '1',
      'scope': 'mine',
      'leaseUntil': DateTime.now()
          .toUtc()
          .add(const Duration(minutes: 12))
          .toIso8601String(),
    },
  };
  await openPhone(tester, api);
  await tapLabel(tester, 'More');
  await tapLabel(tester, 'Journal');
  return api;
}

void main() {
  testWidgets(
    'Hidden amounts survive switching apps, Finance shortcuts and scope changes',
    (tester) async {
      final api = FakeApi(loggedIn: true);
      await openPhone(tester, api);
      await tester.tap(find.byTooltip('Toggle amounts'));
      await tester.pumpAndSettle();
      expect(find.text('••••••'), findsOneWidget);
      api.launchApp!('settings');
      await tester.pumpAndSettle();
      expect(find.byTooltip('Toggle amounts'), findsNothing);
      api.launchApp!('page/Accounts');
      await tester.pumpAndSettle();
      expect(find.text('Amounts hidden'), findsOneWidget);
      expect(find.text('Household account'), findsNothing);
      await tester.tap(find.byIcon(Icons.house_outlined));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Household');
      expect(find.text('Amounts hidden'), findsOneWidget);
      api.launchApp!('page/Markets');
      await tester.pumpAndSettle();
      expect(find.text('Amounts hidden'), findsOneWidget);
      expect(api.actions.where((r) => r.contains('instruments?')), isEmpty);
      api.launchApp!('finance');
      await tester.pumpAndSettle();
      expect(find.text('••••••'), findsOneWidget);
      await tapLabel(tester, 'Accounts');
      await tapLabel(tester, 'Show amounts');
      expect(find.text('Household account'), findsWidgets);
      api.launchApp!('finance');
      await tester.pumpAndSettle();
      expect(find.text('••••••'), findsNothing);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  test('Finance privacy is scoped to this member, server and login', () {
    final api = FakeApi(loggedIn: true)
      ..origin = 'https://one.example'
      ..token = 'test';
    api.setFinanceHidden('u', true);
    expect(api.financeHidden('u'), isTrue);
    expect(api.financeHidden('v'), isFalse);
    api.origin = 'https://two.example';
    expect(api.financeHidden('u'), isFalse);
    api.origin = 'https://one.example';
    api.token = 'test';
    expect(api.financeHidden('u'), isTrue);
    api.token = '';
    api.token = 'test';
    expect(api.financeHidden('u'), isFalse);
  });

  for (final accepted in [true, false]) {
    testWidgets(
      accepted
          ? 'Lost response can be checked without sending a second payment'
          : 'Offline edits keep the original key and require reapproval before reconnect',
      (tester) async {
        final api = await _openJournal(tester);
        api.disconnected = !accepted;
        api.lostReply = accepted;
        Future<Json> stored() async => jsonDecode(
          (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
        );
        Future<void> save(String amount) async {
          await tester.enterText(find.byKey(const ValueKey('amount')), amount);
          await tester.scrollUntilVisible(
            find.text('Save draft'),
            180,
            scrollable: find.byType(Scrollable).first,
          );
          await tapLabel(tester, 'Save draft');
        }

        Future<void> approve() async {
          await tapLabel(tester, 'Post');
          await tapLabel(tester, 'Post');
        }

        await tapLabel(tester, 'New private draft');
        await tester.enterText(
          find.byKey(const ValueKey('name')),
          'Bus ticket',
        );
        await save('4.10');
        await approve();
        final original = api.keys.single;
        expect((await stored())['items'].single['key'], original);
        await tapLabel(tester, 'Move to drafts');
        await tapLabel(tester, 'Move to drafts');
        final held = await stored();
        expect(held['items'], isEmpty);
        expect(held['drafts'].single['postKey'], original);
        expect(held['drafts'].single['key'], isNot(original));
        await tapLabel(tester, 'Edit draft');
        await save('4.60');
        expect((await stored())['drafts'].single['postKey'], original);
        await tester.pump(const Duration(seconds: 35));
        await tester.pumpAndSettle();
        expect(api.keys, [original]);
        await tapLabel(tester, 'Check posting');
        expect(api.checks, [original]);
        if (accepted) {
          expect(find.text('Already posted'), findsOneWidget);
          expect(
            find.textContaining('An earlier version posted'),
            findsOneWidget,
          );
          await tapLabel(tester, 'Cancel');
          expect((await stored())['drafts'].single['body']['amount'], '4.60');
          await tapLabel(tester, 'Check posting');
          await tapLabel(tester, 'Discard');
          expect(api.keys, [original]);
          expect(api.journal.single['amount'], '4.10');
        } else {
          await approve();
          expect(api.keys, [original, original]);
          expect((await stored())['items'].single['postKey'], original);
          api.disconnected = false;
          await tester.pump(const Duration(seconds: 35));
          await tester.pumpAndSettle();
          expect(api.keys, [original, original, original]);
          expect(api.journal.single['amount'], '4.60');
        }
        expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }
  testWidgets(
    'Private journal drafts replace safely and post only after confirmation',
    (tester) async {
      final api = await _openJournal(tester);
      await tapLabel(tester, 'New private draft');
      await tester.enterText(find.byKey(const ValueKey('name')), 'Breakfast');
      Future<void> save(String amount) async {
        await tester.enterText(find.byKey(const ValueKey('amount')), amount);
        await tester.scrollUntilVisible(
          find.text('Save draft'),
          180,
          scrollable: find.byType(Scrollable).first,
        );
        await tapLabel(tester, 'Save draft');
      }

      Future<Json> stored() async => jsonDecode(
        (await LedgerApi.storage.read(key: LedgerApi.pendingKey))!,
      );
      await save('12.50');
      final first = await stored();
      expect(first['items'], isEmpty);
      expect(first['drafts'], hasLength(1));
      await tapLabel(tester, 'Edit draft');
      await save('17.50');
      final updated = await stored();
      expect(updated['items'], isEmpty);
      expect(
        updated['drafts'].single['key'],
        isNot(first['drafts'].single['key']),
      );
      expect(updated['drafts'].single['body']['amount'], '17.50');
      expect(api.journal, isEmpty);
      await tapLabel(tester, 'Post');
      expect(find.text('Post draft?'), findsOneWidget);
      await tapLabel(tester, 'Cancel');
      expect(api.journal, isEmpty);
      await tapLabel(tester, 'Post');
      await tapLabel(tester, 'Post');
      expect(api.keys, hasLength(1));
      expect(api.journal.single['amount'], '17.50');
      expect(api.journal.single['visibility'], 'private');
      expect(await LedgerApi.storage.read(key: LedgerApi.pendingKey), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets('Change one amount, skip and restore the intended payment', (
    tester,
  ) async {
    final api = _Api()..addRule();
    await openPhone(tester, api);
    await tapLabel(tester, 'Flat rent');
    expect(find.text('Edit entire schedule'), findsOneWidget);
    await tapLabel(tester, 'Change next amount');
    expect(find.text('31 Jan 2027'), findsOneWidget);
    expect(find.text('KWD 352.715'), findsOneWidget);
    await tester.enterText(find.byKey(const ValueKey('amount')), '0.000');
    await tapLabel(tester, 'Save amount');
    expect(find.text('Enter a positive amount'), findsOneWidget);
    expect(api.writes, isEmpty);
    await tester.enterText(find.byKey(const ValueKey('amount')), '378.123');
    await tapLabel(tester, 'Save amount');
    expect(api.requests.last, 'PUT v1/finance/schedules/rent/next');
    expect(api.writes.single, {
      'date': '2027-01-31',
      'version': 6,
      'action': 'amount',
      'amount': '378.123',
    });
    expect(find.text('KWD 378.123'), findsOneWidget);
    await tapLabel(tester, 'Flat rent');
    await tapLabel(tester, 'Skip once');
    await tapLabel(tester, 'Skip');
    expect(api.writes.last, {
      'date': '2027-01-31',
      'version': 7,
      'action': 'skip',
    });
    expect(find.text('Flat rent'), findsNothing);
    await tapLabel(tester, 'More');
    await tapLabel(tester, 'Recurring');
    expect(find.text('Skipped'), findsOneWidget);
    await tapLabel(tester, 'Flat rent');
    await tapLabel(tester, 'Reset one-time change');
    await tapLabel(tester, 'Restore');
    expect(api.writes.last, {
      'date': '2027-01-31',
      'version': 8,
      'action': 'reset',
    });
    expect(find.text('KWD 352.715'), findsOneWidget);
    expect(find.text('Skipped'), findsNothing);
    expect(api.stateRequests, hasLength(4));
  });
  testWidgets(
    'Masked upcoming payments hide both amounts and editing controls',
    (tester) async {
      final api = _Api()..addRule();
      api.items.last.addAll({
        'exceptionDate': '2027-01-31',
        'exceptionAmount': '999.345',
      });
      api.stateOverrides = {
        'values': {'rent': '900.77', 'a': '10', 'b': '250'},
      };
      await openPhone(tester, api);
      await tester.tap(find.byTooltip('Toggle amounts'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Flat rent');
      for (final amount in ['999.345', '352.715', '900.77']) {
        expect(find.textContaining(amount), findsNothing);
      }
      expect(find.text('Change next amount'), findsNothing);
      expect(find.text('Reset one-time change'), findsNothing);
      expect(find.text('Edit entire schedule'), findsNothing);
    },
  );
  testWidgets('Only the schedule owner can change a shared occurrence', (
    tester,
  ) async {
    final api = _Api()..addRule(ownerId: 'v');
    await openPhone(tester, api);
    await tapLabel(tester, 'Flat rent');
    expect(find.text('Change next amount'), findsNothing);
    expect(find.text('Skip once'), findsNothing);
    expect(find.text('Edit entire schedule'), findsNothing);
    expect(api.writes, isEmpty);
  });
  testWidgets('A paused schedule allows resetting a pending skip only', (
    tester,
  ) async {
    final api = _Api()..addRule(paused: true, skip: true);
    await openPhone(tester, api);
    await tapLabel(tester, 'More');
    await tapLabel(tester, 'Recurring');
    await tapLabel(tester, 'Flat rent');
    expect(find.text('Change next amount'), findsNothing);
    expect(find.text('Skip once'), findsNothing);
    await tapLabel(tester, 'Reset one-time change');
    await tapLabel(tester, 'Restore');
    expect(api.writes.single['action'], 'reset');
    expect(find.textContaining('Paused'), findsOneWidget);
  });
  testWidgets(
    'Shared Markets uses household scope and hides personal watchlists',
    (tester) async {
      final api = _Api()..watched = true;
      await openPhone(tester, api);
      await tester.tap(find.byIcon(Icons.house_outlined));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Household');
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Markets');
      expect(api.requests.last, contains('instruments?scope=household'));
      expect(find.text('Watchlist'), findsNothing);
      expect(find.byTooltip('Remove from watchlist'), findsNothing);
      await tapLabel(tester, 'COMI · EGX');
      expect(api.requests.last, contains('history?scope=household'));
      expect(find.byTooltip('Remove from watchlist'), findsNothing);
    },
  );
  testWidgets(
    'Value on a date shows incomplete holdings and respects privacy masking on tablet',
    (tester) async {
      final api = _Api();
      await openPhone(tester, api);
      tester.view.physicalSize = const Size(900, 1000);
      await tester.pumpAndSettle();
      expect(find.byType(NavigationRail), findsOneWidget);
      await tapLabel(tester, 'Value on a date');
      await tapLabel(tester, 'OK');
      expect(api.requests.last, contains('GET v1/finance/valuation?as_of='));
      expect(api.requests.last, contains('scope=mine'));
      expect(find.text('Incomplete valuation'), findsOneWidget);
      expect(find.text('KWD 172.048'), findsWidgets);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.byTooltip('Toggle amounts'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Toggle amounts'));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Value on a date');
      await tapLabel(tester, 'OK');
      expect(find.text('Incomplete valuation'), findsOneWidget);
      expect(find.text('KWD 172.048'), findsNothing);
    },
  );
  testWidgets(
    'Posted legacy rows do not expose editing, removal or sharing controls',
    (tester) async {
      final api = _Api();
      api.items.add({
        'id': 'journal_original',
        'owner': 'u',
        'kind': 'expense',
        'date': day(),
        'amount': '5',
        'category': 'Food',
        'currency': 'EGP',
        'name': 'Journal food',
        'visibility': 'private',
        'accountId': 'a',
        'version': 1,
      });
      await openPhone(tester, api);
      await tapLabel(tester, 'Activity');
      await tapLabel(tester, 'Journal food');
      expect(find.text('Edit'), findsNothing);
      expect(find.text('Remove'), findsNothing);
      expect(find.text('Open journal'), findsOneWidget);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Sharing');
      expect(find.text('Journal food'), findsNothing);
    },
  );
  test(
    'Calendar windows clamp to month end and chart gaps stay disconnected',
    () {
      expect(marketStart('1M', DateTime(2024, 3, 31)), '2024-02-29');
      expect(marketStart('1Y', DateTime(2024, 2, 29)), '2023-02-28');
      expect(marketStart('1W', DateTime(2026, 1, 2)), '2025-12-27');
      expect(marketStart('All', DateTime.now()), isNull);
      expect(
        consecutiveMarketDates('2026-12-11', '2026-12-14', 'day'),
        isFalse,
      );
      expect(consecutiveMarketDates('2026-12-31', '2027-01-01', 'day'), isTrue);
      expect(
        consecutiveMarketDates('2026-12-01', '2027-01-01', 'month'),
        isTrue,
      );
    },
  );
  test('Exact percentage rounds once and CSV quotes data without allowing formulas', () {
    expect(marketReturn('0.01', '0.0100005'), '+0.01%');
    expect(marketReturn('1', '0.99995'), '−0.01%');
    expect(
      marketReturn('100000000000000001.02', '200000000000000002.04'),
      '+100.00%',
    );
    final csv = marketCsv(
      {'ticker': '=cmd()'},
      [
        {'source': '  +x,"z"', 'close': '100.30001'},
      ],
      'raw',
      'day',
    );
    expect(csv, contains("'=cmd()"));
    expect(csv, contains("'  +x,"));
    expect(csv, contains('100.30001'));
  });

  testWidgets(
    'Apps opens Finance search and Watchlist can add and remove without a holding',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = _Api();
      await openPhone(tester, api);
      await tester.tap(find.byTooltip('App library').last);
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'markets');
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Markets');
      await tester.enterText(find.byType(TextField), 'COMI');
      await tester.pumpAndSettle(const Duration(milliseconds: 350));
      expect(api.requests.last, 'GET v1/finance/instruments?q=COMI');
      await tester.tap(find.byTooltip('Add to watchlist'));
      await tester.pumpAndSettle();
      expect(api.watched, isTrue);
      await tapLabel(tester, 'Watchlist');
      expect(find.text('COMI · EGX'), findsOneWidget);
      await tester.tap(find.byTooltip('Remove from watchlist'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Star an instrument'), findsOneWidget);
      expect(api.watched, isFalse);
    },
  );

  testWidgets(
    'Historical prices preserve range and exact CSV, including close-only history',
    (tester) async {
      final api = _Api()..owner = false;
      final channel = tester.binding.defaultBinaryMessenger;
      String? csv;
      channel.setMockMethodCallHandler(device, (call) async {
        expect(call.method, 'save');
        csv = utf8.decode(call.arguments['bytes']);
        return true;
      });
      addTearDown(() => channel.setMockMethodCallHandler(device, null));
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Markets');
      await tapLabel(tester, 'COMI · EGX');
      await tapLabel(tester, 'All');
      expect(
        api.requests.last,
        'GET v1/finance/instruments/EGX-COMI/history?interval=day&basis=raw',
      );
      await tapLabel(tester, 'Candles');
      expect(find.textContaining('O 100'), findsOneWidget);
      final back = find.byTooltip('Previous observation');
      await tester.ensureVisible(back);
      await tester.pumpAndSettle();
      await tester.tap(back);
      await tester.pumpAndSettle();
      expect(find.textContaining('Close 101.59'), findsOneWidget);
      await tapLabel(tester, 'Export CSV');
      expect(csv, contains('103.625'));
      expect(find.text('Import history'), findsNothing);
      api.closeOnly = true;
      await tapLabel(tester, '1M');
      expect(find.textContaining('Candles need'), findsOneWidget);
      expect(
        tester
            .widget<ChoiceChip>(find.widgetWithText(ChoiceChip, 'Candles'))
            .onSelected,
        isNull,
      );
    },
  );
  testWidgets(
    'Journal posting and linked reversal refresh balances and use distinct idempotency keys',
    (tester) async {
      final api = _Api();
      await openPhone(tester, api);
      await tapLabel(tester, 'More');
      await tapLabel(tester, 'Journal');
      await tapLabel(tester, 'New entry');
      await tester.enterText(find.byKey(const ValueKey('name')), 'Breakfast');
      await tester.enterText(find.byKey(const ValueKey('amount')), '12.50');
      await tester.scrollUntilVisible(
        find.text('Post'),
        180,
        scrollable: find.byType(Scrollable).first,
      );
      await tapLabel(tester, 'Post');
      expect(api.journal.single['amount'], '12.50');
      expect(api.journal.single['accountId'], 'a');
      await tapLabel(tester, 'Breakfast');
      await tapLabel(tester, 'Reverse entry');
      expect(api.keys, hasLength(1));
      await tapLabel(tester, 'Reverse');
      expect(api.keys.toSet(), hasLength(2));
      expect(api.stateRequests, hasLength(3));
      expect(find.text('Reverse entry'), findsNothing);
      expect(api.journal.single['reversedBy'], 'reverse-t');
    },
  );
  testWidgets('Expired market session purges protected routes', (tester) async {
    final api = _Api()..expired = true;
    await openPhone(tester, api);
    await tapLabel(tester, 'More');
    await tapLabel(tester, 'Markets');
    expect(find.text('Sign in'), findsOneWidget);
    expect(api.token, isEmpty);
  });
}
