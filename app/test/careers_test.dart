import 'dart:convert';
import 'dart:io';

import 'package:lifeos/api.dart';
import 'package:lifeos/careers.dart';
import 'package:lifeos/main.dart' show LifeOSApp, DesktopTabStrip;
import 'package:lifeos/careers_cases.dart';
import 'package:lifeos/careers_workbook.dart';
import 'package:lifeos/careers_analysis.dart';
import 'package:lifeos/private_module.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

List<Json> fixture(String file) =>
    (jsonDecode(File('../backend/careers_data/$file.json').readAsStringSync()) as List)
        .cast<Json>();
const defaults = {
  'start': '2015-01-01',
  'end': '2025-12-31',
  'symbol': 'USD',
  'cost': 2,
  'lookback': 50,
  'mode': 'trend',
};

class Desk extends FakeApi {
  Desk() : super(loggedIn: true) {
    token = 'fixture';
  }
  bool gated = false;
  final storage = <String, Json>{};
  final List<String> visits = [];
  final profile = <String, dynamic>{
    for (final k in [
      'done',
      'notes',
      'wrong',
      'salary',
      'mistakes',
      'assisted',
      'employer',
      'dates',
    ])
      k: <String, dynamic>{},
    'settings': <String, dynamic>{
      'sound': false,
      'motion': false,
      'haptics': false,
    },
    'version': 1,
  };
  final missions = fixture('missions');
  final history = fixture('ecb');
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    visits.add(path);
    if (path == 'v1/forecasts/access' || path == 'v1/markets/access') {
      return {'locked': true, 'pinEnabled': true};
    }
    if (path == 'v1/careers/document') {
      final file = body['key'] as String;
      final prior = storage[file] ?? {'version': 0, 'content': ''};
      if (body.containsKey('content')) {
        expect(body['version'], prior['version']);
        return storage[file] = {
          'version': prior['version'] + 1,
          'content': body['content'],
        };
      }
      return prior;
    }
    return switch (path) {
      'v1/careers/access' => {
        'locked': gated,
        'pinEnabled': gated,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      },
      'v1/careers/workspace' => {
        'missions': missions,
        'series': history,
        'source': 'ECB',
        'profile': profile,
      },
      'v1/careers/lock' || 'v1/security/lock' => {},
      _ => super.post(path, body, key: key),
    };
  }
}

Future<void> launch(WidgetTester t, Desk api, Size size) async {
  FlutterSecureStorage.setMockInitialValues({});
  addTearDown(() => t.binding.setSurfaceSize(null));
  await t.binding.setSurfaceSize(size);
  await t.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark(),
      home: PrivateModule(
        api: api,
        name: 'careers',
        title: 'Work Lab',
        exit: () async {},
        logout: () async {},
        clear: null,
        builder: (r) => CareersWorkspace(room: r),
      ),
    ),
  );
  await t.pumpAndSettle();
}

Future<void> tap(WidgetTester t, String label) async {
  final f = find.text(label);
  if (f.evaluate().isEmpty) {
    final list = find
        .descendant(
          of: find.byType(ListView).first,
          matching: find.byType(Scrollable),
        )
        .first;
    // Returning from a working file restores the overview scroll offset.
    // The next destination may be above the currently built list items.
    final position = t.state<ScrollableState>(list).position;
    if (position.extentBefore > 0) {
      position.jumpTo(position.minScrollExtent);
      await t.pumpAndSettle();
    }
    // Keep the lazy finder empty until Flutter builds its target. A .first
    // finder throws before scrollUntilVisible can perform the first drag.
    await t.scrollUntilVisible(f, 360, scrollable: list);
  }
  await t.ensureVisible(f.first);
  await t.pumpAndSettle();
  expect(f.first.hitTestable(), findsOneWidget, reason: label);
  await t.tap(f.first);
  await t.pumpAndSettle();
  expect(t.takeException(), isNull, reason: label);
}

void main() {
  test(
    'Replay hides future marks, targets after fees, closes at the final price',
    () {
      final rates = [
        for (int i = 1; i <= 6; i++)
          <String, dynamic>{'date': '2024-01-0$i', 'value': i},
      ];
      final settings = {...defaults, 'start': '2024-01-03', 'cost': 100};
      const first = <String, dynamic>{
        'weight': 100,
        'thesis': 'Test full allocation',
      };
      final blank = CareerReplay(rates, settings, []);
      expect(blank.marks, [1, 2, 3]);
      expect(blank.left, 2);
      final held = CareerReplay(rates, settings, [first]);
      expect(held.marks, [1, 2, 3, 4]);
      expect(held.units, closeTo(10000 / 1.01 / 4, 1e-8));
      expect(held.ledger.single['cash'], closeTo(0, 1e-8));
      final finalRun = CareerReplay(rates, settings, [first, first]);
      expect(finalRun.units, 0);
      expect(finalRun.left, 0);
      expect(finalRun.wealth, closeTo(10000 / 1.01 * 6 / 4 * .99, 1e-8));
      expect(finalRun.passive, .5);
      expect(finalRun.exitFee, closeTo(10000 / 1.01 * 6 / 4 * .01, 1e-8));
    },
  );
  test('Instructor examples, stress and accounting identities', () {
    const b = CaseBook({});
    expect(b.results('d01')[2].$2, -70);
    expect(b.results('d01').last.$2, 0);
    expect(const CaseBook({'collected': 75}).results('d01').last.$2, 0);
    expect(
      () => const CaseBook({'collected': 121}).results('d01'),
      throwsA(isA<ApiFailure>()),
    );
    expect(b.results('d02').last.$2, closeTo(-6.4, 1e-8));
    expect(b.results('d11')[1].$2, 1.35);
    expect(const CaseBook({'fx': 60}).results('d11')[2].$2, -16);
    expect(b.results('d13')[4].$2, 1.4);
    expect(b.results('q14').last.$2, closeTo(-.2, 1e-8));
    expect(b.results('q16').first.$2, 10);
    expect(b.results('q16').last.$2, closeTo(100 * 3 / 14, 1e-8));
  });
  test('Meridian Excel assumptions survive a native round trip', () {
    final model = MeridianModel({
      'insurance': 24,
      'maintenance': 60,
      'rent': 12,
      'fx': 60,
      'memo': 'confidential',
    });
    final restored = meridianInputs(meridianXlsx(model));
    expect(restored.containsKey('memo'), isFalse);
    for (final k in MeridianModel.fields.keys) {
      expect(restored[k], model[k], reason: k);
    }
    expect(MeridianModel(restored).bid, 3910);
  });
  test('Meridian bridge, recurring costs, one-time costs and FX direction', () {
    final base = MeridianModel({});
    expect(base.netDebt, 890);
    expect(base.bid, 4510);
    expect(base.bidAt(60), 4330);
    expect(base.dcf, closeTo(2096.4372838276104, 1e-7));
    expect(base.synergyPV, 201.25);
    expect(base.fxCost(0), 180);
    expect(base.fxCost(50), 94.5);
    expect(base.fxCost(100), 9);
    final diligence = MeridianModel({
      'insurance': 24,
      'rent': 12,
      'maintenance': 60,
      'fx': 60,
      'stake': 80,
    });
    expect(diligence.ebitda, 504);
    expect(diligence.enterprise, 5040);
    expect(diligence.netDebt, 1070);
    expect(diligence.bid, 3910);
    expect(diligence.price, 3128);
    expect(MeridianModel({'exposure': 0}).netDebt, -10);
  });
  test(
    'SMA at close, fill on the next observation and pay fees on both legs',
    () {
      final data = [
        for (var i = 1; i <= 5; i++)
          <String, dynamic>{'date': '2024-01-0$i', 'value': i},
      ];
      final b = CareerBacktest(data, {...defaults, 'lookback': 2, 'cost': 100});
      expect(b.trades.first.signal, '2024-01-02');
      expect(b.trades.first.date, '2024-01-03');
      expect(b.trades.last.date, '2024-01-05');
      expect(b.equity.first, 10000);
      expect(b.equity.last, closeTo(10000 * .99 * 5 / 3 * .99, 1e-8));
      expect(b.returns.length, 2);
      expect(b.exposed, 2);
      expect(b.gross.last, closeTo(10000 * 5 / 3, 1e-8));
      expect(
        () => CareerBacktest(data, {...defaults, 'lookback': 4}),
        throwsA(isA<ApiFailure>()),
      );
    },
  );
  test('Real ECB data against reference web results, 2015–2025, 2 bp', () {
    final data = fixture('ecb');
    for (final (strategy, growth, sharpe, fills) in [
      ('trend', -.020113381619170867, -.004505612205432757, 236),
      ('revert', -.0940048891862102, -.13013208683826794, 236),
      ('hold', -.024719715187243918, .011231307305483424, 2),
      ('breakout', -.026950041488248755, -.020149345159230458, 36),
    ]) {
      final run = CareerBacktest(data, {...defaults, 'mode': strategy});
      expect(run.growth, closeTo(growth, 1e-8), reason: strategy);
      expect(run.sharpe, closeTo(sharpe, 1e-8), reason: strategy);
      expect(run.trades.length, fills);
      expect(run.equity.length, 2816);
    }
    for (final code in ['USD', 'CHF', 'JPY', 'AUD', 'CAD', 'GBP', 'SEK']) {
      final run = CareerBacktest(data, {...defaults, 'symbol': code});
      expect(run.equity.length, 2816);
      expect(run.volatility.isFinite, isTrue);
    }
  });
  test('Starter notebook uses Jupyter cells', () {
    final book = starterNotebook();
    expect(book['nbformat'], 4);
    expect(book['cells'].where((c) => c['cell_type'] == 'code').length, 3);
    final source = (book['cells'] as List).map((c) => c['source']).join();
    expect(source, contains("for r in rates"));
    expect(source, contains("replay(cost + 5)"));
    expect(source, contains("mode == 'breakout'"));
    expect(source, contains("risk.fill_between"));
  });
  test(
    'Committee isolates FX losses and hedge premium at a fixed signing rate',
    () {
      final model = <String, dynamic>{
        'fx': 60,
        'insurance': 24,
        'rent': 12,
        'maintenance': 60,
      };
      MeridianOutcome outcome(int hedge, String action) => MeridianOutcome({
        'model': model,
        'payment': 4090,
        'decision': action,
        'protectedShare': hedge,
      });
      final covered = outcome(100, 'buy'),
          open = outcome(0, 'buy'),
          half = outcome(50, 'buy');
      expect(open.model.bidAt(50), 4090);
      expect(open.shock, 180);
      expect(covered.shock, 0);
      expect(covered.fee, 9);
      expect(covered.retained - open.retained, closeTo(171, 1e-8));
      expect(half.retained - open.retained, closeTo(85.5, 1e-8));
      expect(
        outcome(50, 'pass').components.values.every((x) => x == 0),
        isTrue,
      );
    },
  );
  testWidgets(
    'Legacy tools open in a single Work Lab tab and retain inner PIN gates',
    (t) async {
      final api = Desk();
      FlutterSecureStorage.setMockInitialValues({});
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(1560, 950);
      addTearDown(t.view.reset);
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      for (final name in ['markets', 'forecasts', 'markets']) {
        api.launchApp!(name);
        await t.pumpAndSettle();
        expect(find.byType(CareersWorkspace), findsOneWidget);
        expect(find.text('Switch apps'), findsOneWidget);
        expect(find.byType(NavigationBar), findsNothing);
        expect(
          find.byWidgetPredicate(
            (w) => w is PrivateModule && w.name == name && w.embedded,
          ),
          findsOneWidget,
        );
        expect(api.visits, contains('v1/$name/access'));
        expect(api.visits, isNot(contains('v1/$name/workspace')));
        expect(t.takeException(), isNull);
      }
      expect(
        api.visits.where((path) => path == 'v1/careers/access'),
        hasLength(1),
      );
      await t.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
  testWidgets('Locked workspace never fetches data', (t) async {
    final api = Desk()..gated = true;
    await launch(t, api, const Size(380, 780));
    expect(api.visits, contains('v1/careers/access'));
    expect(api.visits, isNot(contains('v1/careers/workspace')));
    expect(find.byType(CareersWorkspace), findsNothing);
    await t.pumpWidget(const SizedBox.shrink());
  });
  testWidgets(
    'Windows launches Work Lab in the desktop shell and records a decision',
    (t) async {
      final api = Desk();
      FlutterSecureStorage.setMockInitialValues({});
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(1560, 950);
      addTearDown(t.view.reset);
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('careers');
      await t.pumpAndSettle();
      expect(find.byType(CareersWorkspace), findsOneWidget);
      expect(find.text('Switch apps'), findsOneWidget);
      expect(find.byType(NavigationBar), findsNothing);
      await tap(t, 'Corporate Dev');
      await tap(t, 'Committee');
      await t.enterText(
        find
            .descendant(
              of: find.byType(CareersWorkspace),
              matching: find.byType(TextFormField),
            )
            .first,
        'Decline unless the lender protects the dollar exposure.',
      );
      await t.pumpAndSettle();
      final desk = t.state(find.byType(CareersWorkspace));
      final initialRequests = api.visits
          .where((x) => x == 'v1/careers/access')
          .length;
      final tabs = find.byType(DesktopTabStrip);
      t.widget<DesktopTabStrip>(tabs).onNew();
      await t.pump();
      await t.pump(const Duration(milliseconds: 350));
      final search = find.byType(TextField).first;
      await t.enterText(search, 'Music');
      await t.pump(const Duration(milliseconds: 400));
      final revision = api.accessRevision;
      t.widget<DesktopTabStrip>(tabs).onSelect(0);
      await t.pump();
      expect(t.state(find.byType(CareersWorkspace)), same(desk));
      expect(
        find.text('Decline unless the lender protects the dollar exposure.'),
        findsOneWidget,
      );
      t.widget<DesktopTabStrip>(tabs).onSelect(1);
      await t.pump();
      expect(t.widget<TextField>(search).controller?.text, 'Music');
      t.widget<DesktopTabStrip>(tabs).onSelect(0);
      await t.pumpAndSettle();
      expect(api.accessRevision, revision);
      expect(
        api.visits.where((x) => x == 'v1/careers/access'),
        hasLength(initialRequests),
      );
      await tap(t, 'Walk away');
      await tap(t, 'Commit and reveal outcome');
      final stored = jsonDecode(
        api.storage['portfolio']!['content'],
      )['cases'][0];
      expect(stored['decision'], 'pass');
      expect(stored['model']['fx'], 50);
      expect(stored['model']['stake'], 100);
      expect(stored['payment'], 4510);
      await t.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
  testWidgets('Assisted draft syncs and reopens on the right track', (t) async {
    final api = Desk();
    const desktop = Size(1380, 890);
    await launch(t, api, desktop);
    await tap(t, 'Start assignment');
    await tap(t, 'Ask mentor · guided credit');
    await t.pump(const Duration(seconds: 1));
    await t.pumpAndSettle();
    final saved = jsonDecode(api.storage['desk']!['content'])['d01'];
    expect(saved['assisted'], true);
    expect(saved['answers'], everyElement(-1));
    await t.pumpWidget(const SizedBox.shrink());
    await launch(t, api, desktop);
    await tap(t, 'Resume assignment');
    expect(find.text('Follow an invoice to the bank'), findsOneWidget);
    expect(find.text('Ask mentor · guided credit'), findsNothing);
    await t.pumpWidget(const SizedBox.shrink());
  });
  testWidgets(
    'Development, evidence, settings and historical order navigation',
    (t) async {
      final api = Desk();
      await launch(t, api, const Size(1420, 970));
      for (final (dest, check) in [
        ('Career record', 'Assignments'),
        ('Skill matrix', 'DESK REPUTATION'),
        ('Mistake library', 'No missed questions yet'),
        ('Job market', 'Cairo Gate'),
        ('FX stress test', 'Currency exposure'),
        ('Deal room', 'NileHarvest Industries'),
      ]) {
        await tap(t, dest);
        expect(find.text(check), findsWidgets);
        await t.pageBack();
        await t.pumpAndSettle();
      }
      await t.tap(find.byTooltip('Work Lab settings'));
      await t.pumpAndSettle();
      expect(find.text('Work Lab settings'), findsOneWidget);
      await tap(t, 'Files');
      await tap(t, 'Historical replay');
      await tap(t, 'Start from 2015-01-01');
      await t.enterText(
        find.byType(TextFormField).first,
        'Reduce if the signal falls below the mean.',
      );
      await t.pumpAndSettle();
      await tap(t, 'Submit and reveal');
      final stored = jsonDecode(api.storage['replay']!['content']);
      expect(stored.first['orders'].single['weight'], 50);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
  for (final desktop in [true, false]) {
    testWidgets(
      'Native Work Lab workday and both labs · desktop $desktop',
      (t) async {
        final api = Desk();
        await launch(
          t,
          api,
          desktop ? const Size(1480, 900) : const Size(360, 800),
        );
        expect(find.text('Project Meridian'), findsOneWidget);
        expect(t.takeException(), isNull);
        await tap(t, 'Start assignment');
        expect(find.text('Follow an invoice to the bank'), findsOneWidget);
        await tap(t, 'Open Worksheets');
        await tap(t, 'Fleet forecast');
        await tap(t, 'Acquisition model');
        expect(find.text('FrostBridge Logistics'), findsOneWidget);
        expect(find.text('Spreadsheet drill'), findsOneWidget);
        await tap(t, 'Cash flow');
        expect(find.text('Standalone DCF'), findsOneWidget);
        await tap(t, 'Synergies');
        expect(find.text('Buyer-specific value'), findsOneWidget);
        await tap(t, 'Assumptions');
        await tap(t, 'EGP per USD');
        await tap(t, 'Cancel');
        await t.tap(find.byTooltip('Return to assignment'));
        await t.pumpAndSettle();
        await t.pageBack();
        await t.pumpAndSettle();
        await tap(t, 'Quant Lab');
        await tap(t, 'Backtest');
        expect(find.text('Euro strategy lab'), findsOneWidget);
        await tap(t, 'Trades');
        await t.pageBack();
        await t.pumpAndSettle();
        await tap(t, 'Notebook');
        expect(find.text('Python notebook'), findsOneWidget);
        expect(find.text('Run Python'), findsOneWidget);
        expect(find.text('Run in LifeOS web'), findsNothing);
        await t.pumpWidget(const SizedBox.shrink());
      },
      variant: TargetPlatformVariant.only(
        desktop ? TargetPlatform.windows : TargetPlatform.android,
      ),
    );
  }
}
