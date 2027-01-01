import 'dart:convert';

import 'package:flutter/foundation.dart'
    show debugDefaultTargetPlatformOverride;
import 'package:flutter/services.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _MindFake extends FakeApi {
  _MindFake() : super(loggedIn: true);
  bool journalLocked = true;
  Json? saved;
  final paths = <String>[];
  String phase = 'ready';
  Json? selectedPlan;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    paths.add(path);
    if (path == 'v1/health/snapshot') {
      return {
        'version': 0,
        'day': body['day'],
        'entries': <Json>[],
        'targets': <String, dynamic>{},
        'records': <String, dynamic>{},
        'days': <Json>[
          {
            'day': body['day'],
            'values': <String, dynamic>{},
            'ids': <String>[],
          },
        ],
      };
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
    if (path.endsWith('/access')) {
      return {
        'member': 'u',
        'device': 'test',
        'locked': journalLocked && path.contains('mind-journal'),
        'pinEnabled': path.contains('mind-journal'),
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/mind-journal/save') {
      saved = body;
      return {
        'id': 'note',
        'version': 1,
        'kind': 'Journal',
        'data': <String, dynamic>{...body['entry'] as Json, 'voiceSeconds': 2},
      };
    }
    if (path.endsWith('/list')) return {'items': <Json>[], 'nextCursor': ''};
    if (path.endsWith('/timer')) {
      final now = DateTime.now().millisecondsSinceEpoch;
      if (body['command'] == 'start') {
        phase = 'focus';
        selectedPlan = body['plan'] as Json;
      }
      return {
        'now': now,
        'version': 1,
        'alerts': 'off',
        'timer': <String, dynamic>{
          'phase': phase,
          'history': <Json>[],
          'round': 1,
          'pausedAt': 0,
          'start': now,
          'end': now + 60000 * (selectedPlan?['work'] ?? 20),
          'plan': <String, dynamic>{
            'work': selectedPlan?['work'] ?? 20,
            'rest': 10,
            'long': 20,
            'every': 4,
            'rounds': 4,
            'goal': 80,
            'label': '',
          },
        },
      };
    }
    return {'ok': true};
  }
}

class DailyClockFixture extends _MindFake {
  final now = DateTime.now().millisecondsSinceEpoch;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    final result = await super.post(path, body, key: key);
    if (path.endsWith('/timer')) {
      result['now'] = now;
      result['timer'].addAll(<String, dynamic>{
        'session': 'steady',
        'mode': 'Timer',
        'phase': 'focus',
        'activity': 'Work',
        'start': now - 3723000,
        'end': now + 3600000,
        'pausedAt': now,
      });
    }
    if (path == 'v1/daily/board') {
      result['focus'] = await post('v1/mind/timer', {});
    }
    return result;
  }
}

void main() {
  setUp(() {
    const bridge = MethodChannel('lifeos/health');
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      bridge,
      (call) async => call.method == 'zone' ? 'UTC' : null,
    );
    addTearDown(() => messenger.setMockMethodCallHandler(bridge, null));
  });
  testWidgets(
    'Windows floating clock opens Focus inside Daily and reuses its tab',
    (t) async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      try {
        FlutterSecureStorage.setMockInitialValues({});
        t.view.devicePixelRatio = 1;
        t.view.physicalSize = const Size(1920, 1080);
        addTearDown(t.view.resetPhysicalSize);
        addTearDown(t.view.resetDevicePixelRatio);
        final api = DailyClockFixture();
        // A live session can schedule frames indefinitely. Advance through
        // desktop tab and navigation animations without awaiting idle.
        Future<void> renderClock() async {
          for (var frame = 0; frame < 14; frame++) {
            await t.pump(const Duration(milliseconds: 100));
          }
        }

        await t.pumpWidget(LifeOSApp(api: api));
        await renderClock();
        api.focusUpdate(await api.post('v1/mind/timer', {}));
        await renderClock();
        for (var turn = 0; turn < 2; turn++) {
          expect(find.text('Work · 1:02:03'), findsOneWidget);
          await t.tap(find.text('Daily · Timer'));
          await renderClock();
          expect(find.text('Mind'), findsNothing);
          expect(find.text('Daily'), findsWidgets);
          expect(find.byType(NavigationBar), findsNothing);
          expect(find.text('1:02:03'), findsOneWidget);
          expect(find.text('Resume'), findsOneWidget);
          expect(api.focusStrip.value?['session'], 'steady');
          final panel = find.byKey(const ValueKey('daily-focus-panel'));
          final link = find.widgetWithText(ActionChip, 'Link project');
          expect(
            t.getTopLeft(panel).dy - t.getBottomLeft(link).dy,
            greaterThanOrEqualTo(20),
          );
          if (turn == 0) {
            // A retained tab may be showing Timeline, even with a live timer.
            api.visitNotice({'app': 'daily', 'event': 'daily-reminder'});
            await renderClock();
            expect(find.byKey(const ValueKey('plan-grid')), findsOneWidget);
            await t.tap(find.byTooltip('New tab · Ctrl+T'));
            await renderClock();
          }
        }
        expect(find.byTooltip('Close Home tab'), findsOneWidget);
        expect(find.byTooltip('Close Daily tab'), findsOneWidget);
        await t.pumpWidget(const SizedBox.shrink());
        api.focusUpdate(null);
      } finally {
        debugDefaultTargetPlatformOverride = null;
      }
    },
  );
  testWidgets(
    'Phone focus modes wrap at enlarged text without panel collisions',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(360, 820);
      addTearDown(t.view.resetPhysicalSize);
      addTearDown(t.view.resetDevicePixelRatio);
      final api = _MindFake();
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.openDailyFocus!();
      await t.pumpAndSettle();
      t.platformDispatcher.textScaleFactorTestValue = 1.4;
      addTearDown(t.platformDispatcher.clearTextScaleFactorTestValue);
      await t.pumpAndSettle();
      for (final name in ['Timer', 'Countdown', 'Focus']) {
        final mode = find.widgetWithText(ChoiceChip, name);
        await t.tap(mode);
        await t.pumpAndSettle();
        final panel = find.byKey(const ValueKey('daily-focus-panel'));
        final link = find.widgetWithText(ActionChip, 'Link project');
        expect(
          t.getTopLeft(link).dy -
              t.getBottomLeft(find.widgetWithText(ChoiceChip, 'Countdown')).dy,
          greaterThanOrEqualTo(16),
        );
        expect(
          t.getTopLeft(panel).dy - t.getBottomLeft(link).dy,
          greaterThanOrEqualTo(20),
        );
      }
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets(
    'Voice recording is explicit, saves only to Journal and stops on close',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      final api = _MindFake()..journalLocked = false;
      final commands = <String>[];
      const channel = MethodChannel('lifeos/mind');
      final messenger = tester.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(channel, (call) async {
        commands.add(call.method);
        if (call.method == 'voiceFinish') return Uint8List(64000);
        return true;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      tester.view.physicalSize = const Size(1200, 2160);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      api.openHealth!();
      await tester.pumpAndSettle();
      await tester.tap(find.byIcon(Icons.spa_outlined));
      await tester.pumpAndSettle();
      Future<void> press(Finder finder) async {
        await tester.ensureVisible(finder);
        await tester.pumpAndSettle();
        await tester.tap(finder);
        await tester.pumpAndSettle();
      }

      await press(find.text('Journal'));
      expect(find.text('Writing prompts (0)'), findsOneWidget);
      await press(find.text('Write'));
      expect(commands, isNot(contains('voiceStart')));
      await press(find.text('Record voice'));
      expect(commands, containsAllInOrder(['voicePermission', 'voiceStart']));
      await tester.pump(const Duration(seconds: 2));
      await press(find.textContaining('Stop ·'));
      expect(api.saved, isNull);
      await press(find.text('Play recording · 2s'));
      await press(find.text('Stop playback'));
      await press(find.text('Save').last);
      expect(base64Decode(api.saved!['voice'] as String).length, 64000);
      expect((api.saved!['entry'] as Json).containsKey('voice'), false);
      await press(find.text('Write'));
      await press(find.text('Record voice'));
      final prior = commands.where((s) => s == 'voiceDiscard').length;
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(
        commands.where((s) => s == 'voiceDiscard').length,
        greaterThan(prior),
      );
      expect(api.paths.where((s) => s.endsWith('journal/save')).length, 1);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets(
    'Daily Focus starts quietly with a 20 minute timer and keeps journal access separate',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = _MindFake();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      api.openDailyFocus!();
      await tester.pumpAndSettle();
      expect(find.text('20:00'), findsOneWidget);
      expect(find.text('Choose your focus time'), findsOneWidget);
      expect(api.paths.where((s) => s.contains('mind-journal')), isEmpty);
      await tester.ensureVisible(find.text('Start'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Start'));
      await tester.pumpAndSettle();
      expect(find.text('Set your focus time'), findsOneWidget);
      expect(api.selectedPlan, isNull);
      final duration = find.descendant(
        of: find.byType(AlertDialog),
        matching: find.widgetWithText(ChoiceChip, '45 min'),
      );
      expect(duration, findsOneWidget);
      await tester.tap(duration);
      await tester.pumpAndSettle();
      await tester.tap(
        find.descendant(
          of: find.byType(AlertDialog),
          matching: find.text('Start'),
        ),
      );
      await tester.pumpAndSettle();
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();
      expect(api.selectedPlan?['work'], 45);
      // Changing a Focus duration preserves the configured interval plan.
      expect(api.selectedPlan?['rounds'], 4);
      expect(find.text('Pause'), findsOneWidget);
      expect(find.text('Journal'), findsNothing);
      api.openHealth!();
      await tester.pumpAndSettle();
      await tester.tap(find.byIcon(Icons.spa_outlined));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('Journal'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Journal'));
      await tester.pumpAndSettle();
      expect(find.text('Journal PIN'), findsOneWidget);
      expect(find.text('New prompt'), findsNothing);
      expect(api.paths, isNot(contains('v1/mind-journal/list')));
      api.openDailyFocus!();
      await tester.pumpAndSettle();
      expect(find.text('Pause'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
}
