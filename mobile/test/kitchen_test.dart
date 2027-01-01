import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

final _food = <String, dynamic>{
  'id': 'off-4006381333931',
  'name': 'Sample drink',
  'brand': 'Sample',
  'source': 'Test',
  'portion': '500 ml',
  'net': 500,
  'grams': 0,
  'ml': 500,
  'kcal': 40,
  'protein': 0,
  'carbs': 10,
  'fat': 0,
  'minerals': {'caffeine': 32},
};
final _recipe = <String, dynamic>{
  'type': 'recipe',
  'kitchen': {'minutes': 15, 'cooked': 1400, 'method': 'Stir'},
  'name': 'Bowl',
  'servings': .2,
  'external': 'recipe1',
  'at': '2026-12-30T10:00:00Z',
  'meal': <Json>[
    {
      'name': 'Rice',
      'ingredientsText': 'Rice',
      'source': 'Test',
      'grams': 600,
      'kcal': 100,
    },
  ],
};

class _KitchenFake extends FakeApi {
  _KitchenFake() : super(loggedIn: true);
  final sent = <Json>[];
  @override
  Future<void> exclusiveStorage(Future<void> Function() action) => action();
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/health/access' || path == 'v1/daily/access') {
      return {
        'member': 'u',
        'device': 'session',
        'locked': false,
        'pinEnabled': false,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/health/snapshot') {
      return {
        'entries': <Json>[
          {'id': 'abc', 'entry': _recipe, 'version': 1},
        ],
        'days': [
          {'ids': [], 'day': body['day'], 'values': <String, dynamic>{}},
        ],
        'targets': <String, dynamic>{},
        'records': <String, dynamic>{},
        'version': 0,
      };
    }
    if (path == 'v1/health/product') return {'product': _food};
    if (path == 'v1/health/save') sent.add(body);
    return {'ok': true};
  }
}

void main() {
  test('Cooked weights, stock changes and offline reconciliation', () {
    expect(kitchenFraction(_recipe, 350, weighed: true), .25);
    expect(kitchenFraction({'servings': .2}, 350, weighed: true), 0);
    expect(kitchenFraction(_recipe, .5, weighed: false), .1);
    Json event(String id, String kind, double fraction) => {
      'type': kind == 'portion' ? 'meal' : 'pantry',
      'external': id,
      'servings': fraction,
      'kitchen': {'kind': kind, 'ref': 'batch'},
    };
    final changes = [
      event('a', 'portion', .2),
      event('b', 'share', .1),
      event('c', 'discard', .1),
    ];
    expect(kitchenBalance('batch', changes), closeTo(.6, 1e-9));
    expect(
      kitchenBalance('batch', [...changes, ...changes]),
      closeTo(.6, 1e-9),
    );
    final corrected = kitchenProject(
      [],
      [
        {'entry': changes.first, 'id': 'r'},
      ],
      [
        {'action': 'save', 'entry': changes.first},
        {'action': 'save', 'entry': changes[1]},
        {'action': 'erase', 'id': 'r'},
      ],
    );
    expect(kitchenBalance('batch', corrected), closeTo(.9, 1e-9));
    final conflict = kitchenProject(
      [],
      [
        {'entry': event('one', 'portion', 1), 'id': 'a'},
      ],
      [
        {'action': 'save', 'entry': event('two', 'portion', 1)},
      ],
    );
    expect(conflict, hasLength(2));
    expect(kitchenBalance('batch', conflict), -1);
    expect(
      kitchenBalance('batch', [...conflict, event('reconcile', 'restore', 1)]),
      0,
    );
  });
  test('Exact barcode, offline rescan and account corrections', () {
    expect(kitchenValidCode('4006381333931'), isTrue);
    expect(kitchenValidCode('4006381333932'), isFalse);
    expect(kitchenCanonical('036000291452'), kitchenCanonical('0036000291452'));
    final cached = <String, dynamic>{
      'type': 'meal',
      'barcode': '4006381333931',
      'meal': [_food],
    };
    final corrected = <String, dynamic>{
      ...cached,
      'type': 'pantry',
      'kitchen': {'kind': 'product'},
      'meal': [
        <String, dynamic>{..._food, 'name': 'Correction'},
      ],
    };
    expect(kitchenProduct([cached], '4006381333931')?['net'], 500);
    expect(
      kitchenProduct([cached, corrected], '4006381333931')?['name'],
      'Correction',
    );
    expect(kitchenProduct([cached], '96385074'), isNull);
  });
  test('Meal planning filters unknown prep and restricted ingredients', () {
    final options = <Json>[
      _recipe,
      {..._recipe, 'kitchen': {}},
      {
        ..._recipe,
        'meal': <Json>[
          {'name': 'Milk', 'grams': 30, 'ingredientsText': 'milk'},
        ],
      },
    ];
    expect(kitchenSuggestions(options, {}, {}, 'no milk', {}, 15, false), [
      _recipe,
    ]);
    expect(
      kitchenSuggestions(options, {}, {}, 'no milk', {}, 10, false),
      isEmpty,
    );
  });
  testWidgets('Phone scan then half pack and kitchen navigation', (t) async {
    FlutterSecureStorage.setMockInitialValues({});
    await t.binding.setSurfaceSize(const Size(360, 790));
    addTearDown(() => t.binding.setSurfaceSize(null));
    const channel = MethodChannel('lifeos/health');
    var scans = 0;
    final messenger = t.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      channel,
      (call) async => switch (call.method) {
        'zone' => 'UTC',
        'barcode' => switch (++scans) {
          1 => throw PlatformException(code: 'permission'),
          2 => null,
          _ => '4006381333931',
        },
        _ => 'denied',
      },
    );
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final api = _KitchenFake();
    await t.pumpWidget(LifeOSApp(api: api));
    await t.pumpAndSettle();
    api.openHealth!();
    await t.pumpAndSettle();
    await t.tap(
      find.byWidgetPredicate(
        (w) => w is NavigationDestination && w.label == 'Nutrition',
      ),
    );
    await t.pumpAndSettle();
    expect(find.text('Scan barcode'), findsOneWidget);
    // Let the method channel finish, then advance the product sheet transition.
    Future<void> advanceSheet() async {
      await t.pump();
      await t.pump(const Duration(milliseconds: 550));
    }

    await t.tap(find.text('Scan barcode'));
    await t.pumpAndSettle();
    expect(find.textContaining('Allow camera access'), findsOneWidget);
    expect(find.text('Find product'), findsOneWidget);
    await t.tap(find.text('Cancel'));
    await t.pumpAndSettle();
    await t.tap(find.text('Scan barcode'));
    await t.pumpAndSettle();
    expect(find.text('Product barcode'), findsNothing);
    await t.tap(find.text('Scan barcode'));
    await advanceSheet();
    expect(api.sent, isEmpty);
    expect(find.text('Sample drink'), findsOneWidget);
    await t.tap(find.text('Half pack'));
    await advanceSheet();
    await t.ensureVisible(find.text('Add to today'));
    await advanceSheet();
    await t.tap(find.text('Add to today'));
    await t.pumpAndSettle();
    expect(api.sent.single['entry']['meal'][0]['ml'], 250);
    for (final label in ['Recipes', 'My Foods', 'Insights']) {
      await t.ensureVisible(find.widgetWithText(ChoiceChip, label));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(ChoiceChip, label));
      await t.pumpAndSettle();
      if (label == 'Recipes') expect(find.text('Bowl'), findsOneWidget);
      expect(t.takeException(), isNull);
    }
    await t.pumpWidget(const SizedBox.shrink());
  });
}
