import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

const _date = '2027-01-03';
const _open = {'Op': 'view', 'ID': 'sample'};
Json _check(String value) => {'Met': value, 'Energy': 0, 'Note': ''};
Json _edit(String value) => {
  'Op': 'check',
  'ID': 'sample',
  'Date': _date,
  'Check': _check(value),
};

class _TrialApi extends LedgerApi {
  bool offline = false, loseReply = false;
  Json check = _check('');
  int applied = 0;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (offline) throw const ApiFailure('offline', 0, true);
    final trial = body['trial'];
    if (trial['Op'] == 'check' && trial['Check']['Met'] != check['Met']) {
      if (trial['Expected']['Met'] != check['Met']) {
        throw const ApiFailure('Conflict', 409);
      }
      check = trial['Check'];
      applied++;
      if (loseReply) throw const ApiFailure('timeout', 0, true);
    }
    return {
      'id': 'sample',
      'runs': [
        {'id': 'sample'},
      ],
      'today': _date,
      'rows': [
        {
          'Date': _date,
          'Check': check,
          'Status': 'yes',
          'Value': 75,
          'Second': 8,
        },
      ],
      'comparison': {
        'before': [100],
      },
    };
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _TrialApi api;
  TrialQueue queue([String account = 'a', bool health = true]) =>
      TrialQueue(api, health, 'UTC', () => true, account);
  setUp(() {
    FlutterSecureStorage.setMockInitialValues({});
    api = _TrialApi()
      ..origin = 'https://example.org'
      ..token = 'session';
  });
  test(
    'Only personal checks survive offline, scoped by app, user and session',
    () async {
      final q = queue();
      final page = await q.request(_open, {});
      api.offline = true;
      final saved = await q.request(_edit('yes'), page);
      expect(saved['pending'], 1);
      final reopened = await queue().request(_open, {});
      expect(reopened['offline'], true);
      expect(reopened['comparison'], isNull);
      expect(reopened['rows'][0]['Value'], isNull);
      expect(reopened['rows'][0]['Second'], isNull);
      expect(reopened['rows'][0]['Check'], _check('yes'));
      await expectLater(
        queue('b').request(_open, {}),
        throwsA(isA<ApiFailure>()),
      );
      await expectLater(
        queue('a', false).request(_open, {}),
        throwsA(isA<ApiFailure>()),
      );
      api.token = 'new session';
      await expectLater(q.request(_open, {}), throwsA(isA<ApiFailure>()));
      api.offline = false;
      expect((await queue().request(_open, {}))['pending'], 0);
      expect(api.applied, 1);
    },
  );
  test('A lost acknowledgement never duplicates an applied edit', () async {
    final page = await queue().request(_open, {});
    api.loseReply = true;
    expect((await queue().request(_edit('yes'), page))['pending'], 1);
    api.loseReply = false;
    expect((await queue().request(_open, {}))['pending'], 0);
    expect(api.applied, 1);
  });
  test(
    'A stale device must review a conflict before overriding another check',
    () async {
      final page = await queue().request(_open, {});
      api.offline = true;
      await queue().request(_edit('yes'), page);
      api.offline = false;
      api.check = _check('no');
      final fresh = await queue().request(_open, {});
      expect(fresh['conflicts'], [_date]);
      expect(fresh['rows'][0]['Check'], _check('no'));
      expect(fresh['rows'][0]['PendingCheck'], _check('yes'));
      await expectLater(
        queue().request(_edit('yes'), page),
        throwsA(isA<ApiFailure>()),
      );
      expect(api.applied, 0);
      expect((await queue().request(_edit('yes'), fresh))['pending'], 0);
      expect(api.applied, 1);
    },
  );
}
