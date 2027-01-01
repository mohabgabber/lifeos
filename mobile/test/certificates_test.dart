import 'dart:async';

import 'package:lifeos/api.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi, openPhone, tapLabel;

class _CertificateApi extends FakeApi {
  _CertificateApi() : super(loggedIn: true) {
    items.addAll([
      {
        ...items.first,
        'id': 'c',
        'name': 'Payout savings',
        'visibility': 'private',
      },
      {
        ...items.first,
        'id': 'd',
        'name': 'Card debt',
        'subtype': 'liability',
        'amount': '-1',
      },
      {
        ...items.first,
        'id': 'e',
        'name': 'Old account',
        'archived': true,
        'amount': '0',
      },
    ]);
  }
  static const route = 'v1/finance/certificates';
  final calls = <(String, Json, String)>[];
  final scopes = <String>[];
  Completer<void>? reading;
  bool lost = false;
  String status = 'active';
  Json terms = {
    'name': 'Deposit',
    'amount': '200',
    'rate': '9.50',
    'basis': 'annual',
    'frequency': 'monthly',
    'date': '2026-01-01',
    'endDate': '2027-01-01',
    'dayCount': 'periodic',
    'fundingId': 'a',
    'accountId': 'a',
    'issuer': 'Delta Bank',
    'renew': false,
    'reinvest': false,
    'visibility': 'household',
  };
  void seed({bool paused = false, String owner = 'u'}) {
    items.add({
      'id': 'funded_test',
      'version': 1,
      'kind': 'certificate',
      'subtype': 'funded',
      'name': terms['name'],
      'currency': 'EGP',
      'amount': terms['amount'],
      'rate': terms['rate'],
      'date': terms['date'],
      'endDate': terms['endDate'],
      'accountId': terms['accountId'],
      'toId': terms['fundingId'],
      'provider': terms['issuer'],
      'nextDate': '2026-02-01',
      'visibility': terms['visibility'],
      'owner': owner,
      'paused': paused,
    });
    stateOverrides = {
      'values': {
        'a': '10',
        'b': '250',
        'c': '0',
        'd': '-1',
        'e': '0',
        'funded_test': '200',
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
    final uri = Uri.parse(path);
    if (!uri.path.startsWith(route)) {
      return super.request(
        path,
        method: method,
        body: body,
        key: key,
        authenticated: authenticated,
      );
    }
    if (method == 'GET') {
      scopes.add(uri.queryParameters['scope']!);
      await reading?.future;
    } else {
      expect(method, 'POST');
      expect(key, isNotEmpty);
      calls.add((uri.path, Json.of(body!), key!));
      if (lost) {
        lost = false;
        throw const ApiFailure('Try again.');
      }
      if (uri.path == route) {
        terms = body;
        seed();
      } else {
        expect(body['version'], items.last['version']);
        items.last = {...items.last, 'version': body['version'] + 1};
        switch (uri.path.split('/').last) {
          case 'resume':
            items.last['paused'] = false;
          case 'redeem':
            status = 'redeemed';
            items.last['amount'] = '0';
            items.last.remove('nextDate');
          case 'renewal':
            terms = {...terms, 'renew': body['renew']};
        }
      }
    }
    return {
      'id': 'funded_test',
      'version': items.last['version'],
      'status': status,
      'terms': terms,
      'certificate': Json.of(items.last),
      'flows': [
        {
          'kind': 'funding',
          'date': '2026-01-01',
          'status': 'posted',
          'principal': '200',
          'principalDelta': '200',
          'amount': '-200',
          'interest': '0',
        },
        if (status == 'active' && items.last['paused'] != true)
          {
            'kind': 'coupon',
            'date': '2026-02-01',
            'status': 'projected',
            'principal': '200',
            'principalDelta': '0',
            'amount': '1.58',
            'interest': '1.58',
          }
        else if (status == 'redeemed')
          {
            'kind': 'redemption',
            'date': '2026-01-18',
            'status': 'posted',
            'principal': '0',
            'principalDelta': '-200',
            'amount': '199.50',
            'interest': '0',
            'expectedInterest': '0.86',
            'penalty': '0.50',
          },
      ],
    };
  }
}

Future<void> _show(
  WidgetTester tester,
  Finder finder, {
  double delta = 185,
}) async {
  await tester.scrollUntilVisible(
    finder,
    delta,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.pumpAndSettle();
}

Future<void> _press(
  WidgetTester tester,
  String text, {
  double delta = 185,
}) async {
  await _show(tester, find.text(text), delta: delta);
  await tapLabel(tester, text);
}

Finder _key(String value) => find.byKey(ValueKey(value));

Future<void> _select(WidgetTester tester, String key, String value) async {
  await _show(tester, _key(key));
  await tester.tap(_key(key));
  await tester.pumpAndSettle();
  await tapLabel(tester, value);
}

Future<void> _type(WidgetTester tester, String key, String value) async {
  await _show(tester, _key(key).last);
  await tester.enterText(_key(key).last, value);
  await tester.pumpAndSettle();
}

Future<void> _investments(WidgetTester tester, _CertificateApi api) async {
  await openPhone(tester, api);
  await tapLabel(tester, 'More');
  await tapLabel(tester, 'Investments');
}

Future<void> _new(WidgetTester tester, _CertificateApi api) async {
  await _investments(tester, api);
  await tapLabel(tester, 'Add investment');
  await tapLabel(tester, 'Certificate');
  expect(find.text('Open from account'), findsOneWidget);
}

void main() {
  testWidgets(
    'Narrow purchase preserves terms, account grants and idempotency on retry',
    (tester) async {
      final api = _CertificateApi()..lost = true;
      await _new(tester, api);
      await _type(tester, 'name', 'Deposit');
      await _type(tester, 'issuer', 'Delta Bank');
      await _type(tester, 'amount', '7.25');
      await _select(tester, 'accountId:a', 'Payout savings · EGP');
      await _type(tester, 'rate', '9.12345678');
      await _select(tester, 'dayCount:periodic', 'Actual / 365');
      await _press(tester, 'Add rate change');
      await _show(tester, _key('date:'));
      await tester.tap(_key('date:'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Next month'));
      await tester.pumpAndSettle();
      await tapLabel(tester, '15');
      await tapLabel(tester, 'OK');
      await _type(tester, 'rate', '11');
      await _press(tester, 'Reinvest interest');
      await _press(tester, 'Renew at maturity');
      await _show(tester, _key('visibility:private'));
      expect(find.textContaining('Only you can see'), findsOneWidget);
      await _press(tester, 'Continue');
      expect(api.calls, isEmpty);
      await tapLabel(tester, 'Cancel');
      expect(api.calls, isEmpty);
      for (int i = 0; i < 2; i++) {
        await _press(tester, 'Continue');
        await tapLabel(tester, 'Open certificate');
      }
      expect(api.calls, hasLength(2));
      expect(api.calls.first.$3, api.calls.last.$3);
      final request = api.calls.last.$2;
      expect(request['name'], 'Deposit');
      expect(request['amount'], '7.25');
      expect(request['rate'], '9.12345678');
      expect(request['steps'].single['rate'], '11');
      expect(request['accountId'], 'c');
      expect(request['fundingId'], 'a');
      expect(request['visibility'], 'private');
      expect(request['dayCount'], 'actual365');
      expect(request['reinvest'], true);
      expect(request['renew'], true);
      expect(request['kind'], isNull);
      expect(api.scopes, ['mine']);
      expect(find.text('Outstanding principal'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Tracking an existing certificate keeps the legacy editor and no funding request',
    (tester) async {
      final api = _CertificateApi();
      await _new(tester, api);
      await _select(
        tester,
        'certificateMode:funded',
        'Track existing certificate',
      );
      await _type(tester, 'name', 'Already owned');
      await _type(tester, 'amount', '12');
      await _type(tester, 'rate', '9');
      await _show(tester, _key('endDate:'));
      await tester.tap(_key('endDate:'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Next month'));
      await tester.pumpAndSettle();
      await tapLabel(tester, '15');
      await tapLabel(tester, 'OK');
      await _press(tester, 'Continue');
      expect(api.calls, isEmpty);
      expect(api.writes.single['kind'], 'certificate');
      expect(api.writes.single['fundingId'], isNull);
      expect(api.writes.single['certificateMode'], isNull);
      expect(api.writes.single['paused'], false);
    },
  );

  testWidgets(
    'Paused owner can resume, change renewal and close with explicit zero gross interest',
    (tester) async {
      final api = _CertificateApi()..seed(paused: true);
      await _investments(tester, api);
      await tapLabel(tester, 'Deposit');
      expect(find.text('Redeem early'), findsNothing);
      expect(find.text('Pause'), findsNothing);
      expect(find.text('Edit'), findsNothing);
      expect(find.text('Remove'), findsNothing);
      await _press(tester, 'Resume certificate');
      await tapLabel(tester, 'Resume and settle');
      await _press(tester, 'Turn on renewal');
      await tapLabel(tester, 'Enable renewal');
      expect(find.text('Turn off renewal'), findsOneWidget);
      await _press(tester, 'Redeem early');
      await _type(tester, 'interest', '0');
      await _type(tester, 'penalty', '201');
      await _press(tester, 'Review redemption');
      expect(find.textContaining('penalty exceeds'), findsOneWidget);
      expect(api.calls, hasLength(2));
      await _type(tester, 'penalty', '0.50');
      await _press(tester, 'Review redemption');
      await tapLabel(tester, 'Redeem now');
      expect(api.calls.map((c) => c.$3).toSet(), hasLength(3));
      expect(api.calls[0].$2, {'version': 1});
      expect(api.calls[1].$2, {'version': 2, 'renew': true});
      expect(api.calls[2].$2, {
        'version': 3,
        'interest': '0',
        'penalty': '0.50',
      });
      expect(find.textContaining('Redeemed'), findsOneWidget);
      expect(find.text('Redeem early'), findsNothing);
      await _show(tester, find.textContaining('Redemption ·'));
      await tester.tap(find.textContaining('Redemption ·'));
      await tester.pumpAndSettle();
      await _show(tester, find.text('Expected interest'));
      expect(find.text('EGP 0.86'), findsOneWidget);
      expect(find.text('EGP 0.50'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Other family members get scoped, read-only posted and projected payments',
    (tester) async {
      final api = _CertificateApi()..seed(owner: 'v');
      await _investments(tester, api);
      await tester.tap(find.byIcon(Icons.house_outlined));
      await tester.pumpAndSettle();
      await tapLabel(tester, 'Household');
      await tapLabel(tester, 'Deposit');
      expect(api.scopes, ['household']);
      expect(find.text('Redeem early'), findsNothing);
      expect(find.text('Turn on renewal'), findsNothing);
      await _show(tester, find.text('Cash · EGP 1.58'));
      await tapLabel(tester, 'Posted');
      expect(find.text('Cash · EGP -200.00'), findsOneWidget);
      expect(find.text('Cash · EGP 1.58'), findsNothing);
      expect(api.calls, isEmpty);
    },
  );

  testWidgets('Late payment schedule cannot enter a replacement session', (
    tester,
  ) async {
    final pending = Completer<void>();
    final api = _CertificateApi()
      ..seed()
      ..reading = pending;
    await _investments(tester, api);
    await tester.tap(find.text('Deposit'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    expect(api.scopes, ['mine']);
    api.token = 'other';
    pending.completeError(const ApiFailure('Expired', 401));
    await tester.pump(const Duration(milliseconds: 200));
    expect(api.token, 'other');
    expect(find.text('Outstanding principal'), findsNothing);
    expect(find.text('Redeem early'), findsNothing);
    expect(api.calls, isEmpty);
  });
}
