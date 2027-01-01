import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _HealthFake extends FakeApi {
  _HealthFake() : super(loggedIn: true);
  final sent = <Json>[];
  List<String> plan = [];
  int photosOpened = 0;
  bool offline = false;
  // Each widget test has its own fake clock and secure storage.
  @override
  Future<void> exclusiveStorage(Future<void> Function() action) => action();

  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/health/gym') {
      return {
        'version': 1,
        'data': <String, dynamic>{'plan': plan},
      };
    }
    if (path == 'v1/health/photos') {
      photosOpened++;
      return {'photos': <Json>[]};
    }
    if (path == 'v1/daily/board') {
      return {
        'day': body['day'],
        'grants': <String, dynamic>{},
        'items': <Json>[],
        'report': <String, dynamic>{
          'days': <Json>[
            {
              'day': body['day'],
              'values': <String, dynamic>{},
              'categories': <String, dynamic>{},
              'sources': <String, dynamic>{},
            },
          ],
          'timeline': <Json>[],
          'suggestions': <Json>[],
        },
      };
    }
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
        'entries': <Json>[],
        'days': [
          {'ids': [], 'day': body['day'], 'values': <String, dynamic>{}},
        ],
        'targets': <String, dynamic>{},
        'records': <String, dynamic>{},
        'version': 0,
      };
    }
    if (path == 'v1/health/save') {
      sent.add(body);
      if (offline) throw const ApiFailure('Offline', 0, true);
    }
    return {'ok': true};
  }
}

void main() {
  testWidgets('Activity separates progress and the workout editor', (
    tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    await tester.binding.setSurfaceSize(const Size(390, 844));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    const channel = MethodChannel('lifeos/health');
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      channel,
      (call) async => call.method == 'zone' ? 'UTC' : 'denied',
    );
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final catalog = (await tester.runAsync(GymCatalog.load))!;
    final api = _HealthFake();
    const first = 'Alternating Floor Press';
    const second = 'Svend Press';
    api.plan = [
      for (final name in [first, second, 'Barbell Bench Press - Medium Grip'])
        catalog.byName[name]!['id'] as String,
    ];
    await tester.pumpWidget(LifeOSApp(api: api));
    await tester.pumpAndSettle();
    api.openHealth!();
    await tester.pumpAndSettle();
    await tester.tap(
      find
          .descendant(
            of: find.byType(NavigationBar),
            matching: find.byIcon(Icons.fitness_center),
          )
          .last,
    );
    await tester.pump();
    // Let the already loaded catalog complete in the real async zone.
    await tester.runAsync(() => Future<void>.delayed(Duration.zero));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Start workout'), findsOneWidget);
    expect(find.text('Session name'), findsNothing);
    for (final width in [320.0, 960.0, 390.0]) {
      await tester.binding.setSurfaceSize(Size(width, 844));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }
    await tester.tap(find.byTooltip('Change sets'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('4 sets'));
    await tester.pumpAndSettle();
    expect(find.textContaining('12 sets ·'), findsOneWidget);
    await tester.tap(find.byTooltip('Options for $first'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move down'));
    await tester.pumpAndSettle();
    expect(
      tester.getTopLeft(find.text(first)).dy,
      greaterThan(tester.getTopLeft(find.text(second)).dy),
    );
    await tester.tap(find.byTooltip('Options for $second'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove exercise'));
    await tester.pumpAndSettle();
    expect(find.text(second), findsNothing);
    await tester.tap(find.text('Progress').first);
    await tester.pumpAndSettle();
    expect(find.text('Your training progress'), findsOneWidget);
    expect(find.text('Freestyle workout'), findsNothing);
    expect(find.text('Activity log'), findsNothing);
    await tester.tap(find.text('Plan a workout'));
    await tester.pumpAndSettle();
    expect(find.textContaining('8 sets ·'), findsOneWidget);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets(
    'Health dates stop at today and keep photo and export controls out',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      await tester.binding.setSurfaceSize(const Size(360, 780));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      const channel = MethodChannel('lifeos/health');
      final messenger = tester.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(
        channel,
        (call) async => call.method == 'zone' ? 'UTC' : 'denied',
      );
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      final api = _HealthFake();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      api.openHealth!();
      await tester.pumpAndSettle();
      final scene = find.byKey(const ValueKey('health-dawn'));
      expect(scene, findsOneWidget);
      expect(tester.getSize(scene).height, greaterThan(100));
      expect(
        find.descendant(of: scene, matching: find.text('Quick log')),
        findsOneWidget,
      );
      expect(api.photosOpened, 0);
      expect(find.text('Progress photos'), findsNothing);
      expect(find.byTooltip('Export'), findsNothing);
      expect(
        find.byWidgetPredicate(
          (w) =>
              w is IconButton && w.tooltip == 'Next day' && w.onPressed == null,
        ),
        findsOneWidget,
      );
      await tester.tap(find.byTooltip('Previous day'));
      await tester.pumpAndSettle();
      expect(find.text('Yesterday'), findsOneWidget);
      await tester.tap(find.byTooltip('Next day'));
      await tester.pumpAndSettle();
      expect(find.text('Yesterday'), findsNothing);
      expect(api.photosOpened, 0);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets(
    'Health Quick log keeps water offline and retries with the original ID',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = _HealthFake()..offline = true;
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.openHealth!();
      await t.pumpAndSettle();
      await t.tap(find.text('Quick log'));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(ActionChip, 'Water'));
      await t.pumpAndSettle();
      await t.ensureVisible(find.text('Save'));
      await t.pumpAndSettle();
      await t.tap(find.text('Save'));
      await t.pumpAndSettle();
      final first = api.sent.single['entry'];
      expect(first['type'], 'water');
      expect(first['value'], 250);
      expect(first['external'], isNotEmpty);
      expect(find.textContaining('Saved on this device'), findsOneWidget);
      api.offline = false;
      await t.tap(find.text('Tap to sync'));
      await t.pumpAndSettle();
      expect(api.sent, hasLength(2));
      expect(api.sent.last['entry']['external'], first['external']);
      expect(find.textContaining('Saved on this device'), findsNothing);
      expect(find.text('Pending changes'), findsNothing);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
  for (final status in ['denied', 'unsupported']) {
    testWidgets(
      'Health permits manual step entry when sensor access is $status',
      (tester) async {
        FlutterSecureStorage.setMockInitialValues({});
        const bridge = MethodChannel('lifeos/health');
        final calls = <String>[];
        tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(bridge, (
          call,
        ) async {
          calls.add(call.method);
          return call.method == 'zone' ? 'Africa/Cairo' : {'state': status};
        });
        addTearDown(
          () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
            bridge,
            null,
          ),
        );
        final api = _HealthFake();
        await tester.pumpWidget(LifeOSApp(api: api));
        await tester.pumpAndSettle();
        api.openHealth!();
        await tester.pumpAndSettle();
        await tester.tap(
          find.widgetWithIcon(NavigationDestination, Icons.fitness_center),
        );
        // Activity also starts the exercise library on a background isolate.
        // Let the platform permission reply arrive independently of that load.
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 300));
        expect(calls, contains('status'));
        expect(find.text('Step access · $status'), findsNothing);
        await tester.tap(
          find.widgetWithIcon(NavigationDestination, Icons.favorite_border),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('Health settings'));
        await tester.pumpAndSettle();
        expect(find.text('Step access · $status'), findsOneWidget);
        if (status == 'denied') {
          await tester.ensureVisible(find.text('Review steps'));
          await tester.pumpAndSettle();
          await tester.tap(find.text('Review steps'));
          await tester.pumpAndSettle();
        }
        expect(calls, isNot(contains('read')));
        expect(api.sent, isEmpty);
        await tester.ensureVisible(find.text('Manual steps'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Manual steps'));
        await tester.pumpAndSettle();
        expect(find.text('Add steps'), findsOneWidget);
        await tester.enterText(find.byKey(const ValueKey('value')), '420');
        await tester.ensureVisible(find.text('Save'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Save'));
        await tester.pumpAndSettle();
        expect(api.sent.single['entry']['value'], 420);
        expect(api.sent.single['entry']['source'], 'manual');
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }
}
