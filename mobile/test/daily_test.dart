import 'dart:convert';
import 'dart:math' as math;

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart' show debugDefaultTargetPlatformOverride;
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _DailyFake extends FakeApi {
  _DailyFake() : super(loggedIn: true);
  Json? savedConfiguration;
  final enrollments = <Json>[];
  bool showMeetings = false;
  final start = DateTime.now()
      .add(const Duration(hours: 1))
      .millisecondsSinceEpoch;
  List<Json> get meetings => [
    for (final index in [0, 1, 2, 3, 4, 5])
      {
        'id': 'test$index',
        'version': 1,
        'kind': index == 3 ? 'shift' : 'appointment',
        'owned': index != 2,
        'data': <String, dynamic>{
          'title': 'Test $index',
          'start': start + index * 60000,
          'end': start + (index == 5 ? 900 : 30) * 60000,
          'kind': index == 3 ? 'shift' : 'appointment',
          'shared': index == 1,
          'done': index == 4,
          'zone': 'UTC',
          'repeat': 'none',
          'priority': '',
          'category': '',
          'note': '',
          'source': 'manual',
          'color': '#998877',
          'reminder': 0,
        },
      },
  ];
  bool offline = true;
  bool showRoutine = false, paused = false, follow = false;
  final commands = <String>[];
  List<Json> get routineRows {
    final common = <String, dynamic>{
      'title': 'Wind down',
      'start': DateTime.now().millisecondsSinceEpoch,
      'end': DateTime.now()
          .add(const Duration(minutes: 15))
          .millisecondsSinceEpoch,
      'steps': ['Breathe'],
      'flow': [
        if (follow)
          {
            'action': 'focus',
            'seconds': 0,
            'optional': false,
            'profile': 'study',
            'revision': 1,
            'advance': true,
          }
        else
          {'action': 'check', 'seconds': 0, 'optional': false},
      ],
      'zone': 'UTC',
      'repeat': 'none',
      'done': false,
      'note': '',
      'source': 'manual',
      'category': '',
      'priority': '',
      'reminder': 0,
      'color': '#998877',
    };
    return [
      {
        'id': 'evening',
        'version': 2,
        'kind': 'routine',
        'owned': true,
        'data': <String, dynamic>{...common, 'kind': 'routine'},
      },
      {
        'id': 'progress',
        'version': commands.length + 1,
        'kind': 'routine-run',
        'owned': true,
        'data': <String, dynamic>{
          ...common,
          'kind': 'routine-run',
          'options': <String, dynamic>{'routine': 'evening'},
          'run': <String, dynamic>{
            'index': 0,
            'due': follow && commands.isEmpty
                ? DateTime.now()
                      .add(const Duration(minutes: 12))
                      .millisecondsSinceEpoch
                : 0,
            'left': 0,
            'paused': paused,
          },
        },
      },
    ];
  }

  final changes = <String>[];
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/daily/sync') {
      for (final change in body['changes'] as List) {
        if (change['entry']?['kind'] == 'preferences') {
          savedConfiguration = change['entry']['options'] as Json;
        }
      }
    }
    if (path == 'v1/daily/widget') {
      enrollments.add(body);
      return {'ticket': 'widget-only'};
    }
    if (path == 'v1/daily/access') {
      return {
        'member': 'patient-test',
        'device': 'test',
        'locked': false,
        'pinEnabled': false,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/daily/routine') {
      expect(body['id'], 'evening');
      expect(body['version'], commands.length + 1);
      commands.add(body['command']);
      paused = body['command'] == 'pause';
      return {'ok': true};
    }
    if (path == 'v1/daily/board') {
      return {
        'day': body['day'],
        'body': <String, dynamic>{
          'entries': <Json>[],
          'targets': <String, dynamic>{},
        },
        'grants': <String, dynamic>{},
        'items': showRoutine
            ? routineRows
            : showMeetings
            ? meetings
            : <Json>[],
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
    if (path == 'v1/health/save') {
      changes.add(body['entry']['external']);
      if (offline) throw const ApiFailure('Offline', 0, true);
    }
    return {'ok': true};
  }
}

class _CounterDaily extends _DailyFake {
  final records = <Json>[];
  int boardReads = 0;
  bool blocked = false;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/health/save') {
      records.add(body);
      return {'ok': true};
    }
    final data = await super.post(path, body, key: key);
    if (path == 'v1/daily/board') {
      boardReads++;
      data['grants']['health'] = <String, dynamic>{
        'allowed': true,
        'locked': blocked,
        'widgetAllowed': !blocked,
        'expires': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
      if (blocked) {
        data.remove('body');
      } else if (records.isNotEmpty) {
        data['body']['entries'] = <Json>[
          {
            'entry': records.last['entry'],
            'id': 'count',
            'version': records.length,
          },
        ];
        data['report']['days'].last['values']['steps'] =
            records.last['entry']['value'];
      }
    }
    return data;
  }
}

Future<void> _openDailySetting(WidgetTester t, String label) async {
  await t.tap(find.byTooltip('Daily settings'));
  await t.pumpAndSettle();
  final target = find.descendant(
    of: find.byType(BottomSheet),
    matching: find.text(label),
  );
  // On small screens the settings ListView builds later entries lazily.
  await t.scrollUntilVisible(
    target,
    180,
    scrollable: find
        .descendant(
          of: find.byType(BottomSheet),
          matching: find.byType(Scrollable),
        )
        .first,
  );
  await t.pumpAndSettle();
  await t.tap(target);
  await t.pumpAndSettle();
}

class _DailyLayout extends _DailyFake {
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    final data = await super.post(path, body, key: key);
    if (path != 'v1/daily/board') return data;
    final today = DateTime.now();
    int at(int h, int m) => DateTime(
      today.year,
      today.month,
      today.day,
      h,
      m,
    ).millisecondsSinceEpoch;
    final rows = meetings;
    Json appointment(int i, int h, int m, int minutes) {
      final row = rows[i];
      row['data']['start'] = at(h, m);
      row['data']['end'] = at(h, m + minutes);
      return row;
    }

    data['items'] = <Json>[
      appointment(0, 11, 0, 15),
      appointment(1, 19, 0, 60),
    ];
    final days = data['report']['days'] as List<Json>;
    days.first['values'] = <String, dynamic>{'screen': 125, 'work': 45};
    days.insert(0, <String, dynamic>{
      ...days.first,
      'day': DateTime.parse(body['day'])
          .subtract(const Duration(days: 1))
          .toIso8601String()
          .split('T')
          .first,
      'values': <String, dynamic>{'screen': 9, 'work': 3},
    });
    return data;
  }
}

void main() {
  for (final desktop in [false, true]) {
    for (final section in ['Planner', 'Insights']) {
      testWidgets(
        'Daily $section on ${desktop ? 'resized Windows' : 'small phone'} with enlarged text',
        (t) async {
          debugDefaultTargetPlatformOverride = desktop
              ? TargetPlatform.windows
              : TargetPlatform.android;
          try {
            FlutterSecureStorage.setMockInitialValues({});
            final api = _DailyLayout();
            t.view.devicePixelRatio = 1;
            t.view.physicalSize = desktop
                ? const Size(1680, 1050)
                : const Size(360, 820);
            addTearDown(t.view.resetPhysicalSize);
            addTearDown(t.view.resetDevicePixelRatio);
            await t.pumpWidget(LifeOSApp(api: api));
            await t.pumpAndSettle();
            api.rememberSection('daily', section);
            api.launchApp!('daily');
            await t.pumpAndSettle();
            final planner = section == 'Planner';
            final target = planner
                ? find.textContaining('Free · 11:15')
                : find.widgetWithText(ChoiceChip, '30 days');
            expect(target, findsOneWidget);
            if (desktop && planner) {
              final divider = find.byKey(const ValueKey('daily-resize-pane'));
              final initial = t.getCenter(divider);
              await t.drag(divider, const Offset(70, 0));
              await t.pumpAndSettle();
              expect(t.getCenter(divider).dx, greaterThan(initial.dx));
              await t.tap(find.byTooltip('Hide tasks'));
              await t.pumpAndSettle();
              expect(divider, findsNothing);
            }
            t.view.physicalSize = desktop
                ? const Size(740, 860)
                : const Size(340, 740);
            t.platformDispatcher.textScaleFactorTestValue = 1.35;
            addTearDown(t.platformDispatcher.clearTextScaleFactorTestValue);
            await t.pumpAndSettle();
            expect(target, findsOneWidget);
            if (planner) {
              final show = find.byIcon(Icons.view_sidebar_outlined).last;
              await t.ensureVisible(show);
              await t.pumpAndSettle();
              await t.tap(show);
              await t.pumpAndSettle();
              expect(find.byTooltip('Hide tasks'), findsOneWidget);
              if (desktop) {
                await t.sendKeyEvent(LogicalKeyboardKey.escape);
              } else {
                await t.binding.handlePopRoute();
              }
              await t.pumpAndSettle();
              expect(find.byTooltip('Hide tasks'), findsNothing);
            } else {
              final chart = find.byKey(const ValueKey('daily-trend'));
              await t.ensureVisible(chart);
              await t.pumpAndSettle();
              final rect = t.getRect(chart);
              expect(rect.right, lessThan(t.view.physicalSize.width - 15));
              await t.tapAt(rect.centerLeft + const Offset(1, 0));
              await t.pumpAndSettle();
              expect(find.bySemanticsLabel('Day 1 of 2'), findsOneWidget);
              await t.tapAt(t.getRect(chart).centerRight - const Offset(1, 0));
              await t.pumpAndSettle();
              expect(find.bySemanticsLabel('Day 2 of 2'), findsOneWidget);
            }
            await t.pumpWidget(const SizedBox.shrink());
          } finally {
            debugDefaultTargetPlatformOverride = null;
          }
        },
      );
    }
  }

  test('App limits stay within mental math range at every level', () {
    for (int level = 0; level <= 6; level++) {
      for (int i = 0; i < 100; i++) {
        final puzzle = dailySum(math.Random(i), level);
        final tokens = puzzle.prompt.split(' ');
        expect(tokens, hasLength(5));
        final a = int.parse(tokens[0]);
        final b = int.parse(tokens[2]);
        final c = int.parse(tokens[4]);
        expect(b, inInclusiveRange(1, 8));
        expect(c, inInclusiveRange(1, 8));
        expect(b, isNot(c));
        final expected = switch ((tokens[1], tokens[3])) {
          ('+', '−') => a + b - c,
          ('−', '+') => a - b + c,
          _ => fail(puzzle.prompt),
        };
        expect(puzzle.answer, expected);
        expect(puzzle.answer, inInclusiveRange(1, 20));
      }
    }
    expect(dailyChallengeLevel(3,10,false),4);
    expect(dailyChallengeLevel(3,20,false),3);
    expect(dailyChallengeLevel(3,35,false),2);
    expect(dailyChallengeLevel(3,10,true),2);
  });
  test('Recurring app windows follow the start weekday across midnight', () {
    final plan = <String, dynamic>{
      'repeat': true,
      'days': [1],
      'from': 22,
      'to': 2,
    };
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 6, 22)), isTrue);
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 7, 1, 59)), isTrue);
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 7, 2)), isFalse);
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 7, 22)), isFalse);
    plan.addAll({'repeat': false, 'from': 0, 'to': 0, 'date': '2026-04-06'});
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 6, 8)), isTrue);
    expect(dailyLimitApplies(plan, DateTime(2026, 4, 7)), isFalse);
  });
  testWidgets(
    'Custom automation saves separate choices for a work routine and timer on a small phone',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 760));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = _DailyFake();
      const channel = MethodChannel('lifeos/daily');
      final messenger = t.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(channel, (_) async => null);
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      await _openDailySetting(t, 'Customize');
      final sheet = find.byType(BottomSheet);
      await t.tap(
        find.descendant(of: sheet, matching: find.text('Assisted')).first,
      );
      await t.pumpAndSettle();
      await t.tap(find.text('Custom').last);
      await t.pumpAndSettle();
      final target = find.byKey(const ValueKey('auto/routineWork'));
      await t.ensureVisible(target);
      await t.pumpAndSettle();
      await t.tap(target);
      await t.pumpAndSettle();
      expect(t.widget<SwitchListTile>(target).value, isFalse);
      expect(
        t
            .widget<SwitchListTile>(
              find.byKey(const ValueKey('auto/focusWork')),
            )
            .value,
        isTrue,
      );
      await t.tap(find.descendant(of: sheet, matching: find.text('Save')).last);
      await t.pumpAndSettle();
      final choices = api.savedConfiguration;
      expect(choices?['mode'], 'Custom');
      expect(choices?['auto/routineWork'], 'no');
      expect(choices?['auto/focusWork'], isNot('no'));
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'App time compares measured days and edits the selected allowance on a narrow screen',
    (tester) async {
      final edits = <String>[];
      final apps = <Json>[
        {
          'package': 'org.example.reader',
          'budgetId': 'saved',
          'limit': 30,
          'days': 8,
          'minutes': 440,
          'today': 55,
          'complete': 7,
          'over': 4,
          'launches': 12,
          'recentDays': 4,
          'earlierDays': 3,
          'earlier': 25,
          'recent': 50,
          'category': 'Reading',
        },
        {
          'package': 'org.example.audio',
          'days': 3,
          'minutes': 200,
          'complete': 2,
          'over': 0,
          'launches': 40,
          'recentDays': 2,
          'earlierDays': 0,
        },
      ];
      expect(
        rankedDailyApps(apps, 'over', 'reading').single['package'],
        'org.example.reader',
      );
      expect(
        rankedDailyApps(apps, 'launches', '').first['package'],
        'org.example.audio',
      );
      expect(apps.first['package'], 'org.example.reader');
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: SizedBox(
                width: 305,
                child: DailyAppTime({
                  'window': 7,
                  'apps': apps,
                }, (kind, name) => edits.add('$kind/$name')),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('Allowances · days over'));
      await tester.pumpAndSettle();
      expect(find.text('org.example.audio'), findsNothing);
      await tester.tap(find.text('org.example.reader'));
      await tester.pumpAndSettle();
      expect(find.textContaining('Previous · 25 min'), findsOneWidget);
      expect(find.textContaining('Latest · 50 min'), findsOneWidget);
      await tester.ensureVisible(find.text('Edit allowance'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Edit allowance'));
      expect(edits, ['budget/org.example.reader']);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  test('Daily suggests a schedule without enabling a timer or editing a saved routine', () {
    final Json plan = {
      'kind': 'routine',
      'id': 'plan',
      'owned': true,
      'version': 3,
      'data': <String, dynamic>{
        'options': <String, dynamic>{'trigger': 'Wake', 'saved': 'yes'},
      },
    };
    final Json p = {
      'kind': 'routine',
      'routine': 'plan',
      'revision': 3,
      'start': 900000,
      'minutes': 20,
      'repeat': 'weekdays',
    };
    final proposed = dailySuggestedSchedule(
      p,
      plan,
      'Africa/Cairo',
      'Prepare',
    )!;
    expect(proposed['end'], 2100000);
    expect(proposed['options'], {
      'autoStart': 'no',
      'trigger': 'Scheduled',
      'saved': 'yes',
    });
    expect(plan['data']['options']['trigger'], 'Wake');
    expect(
      dailySuggestedSchedule(p, {...plan, 'version': 4}, 'UTC', 'Prepare'),
      isNull,
    );
    expect(
      dailySuggestedSchedule(p, {...plan, 'owned': false}, 'UTC', 'Prepare'),
      isNull,
    );
    expect(
      dailySuggestedSchedule(
        {...p, 'kind': 'profile'},
        null,
        'UTC',
        'Focus',
      )!['options'],
      {'focusWhen': 'Scheduled', 'autoFocus': 'no'},
    );
    expect(
      dailySuggestedSchedule(
        {...p, 'kind': 'shift'},
        null,
        'UTC',
        'Work',
      )!['repeat'],
      'weekdays',
    );
  });

  testWidgets(
    'Automatic focus conditions require a current plan and clear approval on change',
    (tester) async {
      final settings = <String, dynamic>{
        'focusWhen': 'Completion',
        'focusRoutine': 'plan',
        'routineVersion': '2',
        'autoFocus': 'yes',
      };
      final routine = <String, dynamic>{
        'id': 'plan',
        'version': 3,
        'data': {'title': 'Morning'},
      };
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: StatefulBuilder(
                builder: (context, set) => DailyStartConditions(
                  routines: [routine],
                  settings: settings,
                  arabic: false,
                  onChange: (patch) => set(() => settings.addAll(patch)),
                ),
              ),
            ),
          ),
        ),
      );
      expect(find.textContaining('Routine changed.'), findsOneWidget);
      Future<void> tap(String v) async {
        await tester.tap(find.text(v).last);
        await tester.pumpAndSettle();
      }

      await tap('Choose a routine');
      await tap('Morning');
      expect(settings['routineVersion'], '3');
      expect(settings['autoFocus'], 'no');
      expect(DailyStartConditions.matches(routine, settings), true);
      settings['autoFocus'] = 'yes';
      await tap('Any time');
      await tap('Only outside shifts');
      expect(settings['autoFocus'], 'no');
      expect(settings['shiftWindow'], 'outside');
      expect(settings['focusRoutine'], 'plan');
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Automatic focus exceptions allow selected days, calendar checks and clearing',
    (tester) async {
      final settings = <String, dynamic>{
        'focusDays': '17',
        'pauseThrough': '2026-12-31',
        'autoFocus': 'yes',
      };
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(
              children: [
                StatefulBuilder(
                  builder: (context, set) => DailyFocusExceptions(
                    settings: settings,
                    zone: 'Africa/Cairo',
                    arabic: false,
                    onChange: (patch) => set(() => settings.addAll(patch)),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
      Future<void> tap(String text) async {
        final f = find.text(text);
        await tester.ensureVisible(f);
        await tester.pumpAndSettle();
        await tester.tap(f);
        await tester.pumpAndSettle();
      }

      await tap('Schedule exceptions');
      await tap('Mon');
      expect(settings['focusDays'], '7');
      await tap('Sun');
      expect(settings['focusDays'], '7');
      await tap('Wed');
      expect(settings['focusDays'], '37');
      await tap('Skip if my event or appointment overlaps');
      expect(settings['skipBusy'], 'yes');
      await tap('Clear exceptions');
      expect(settings, {
        'focusDays': '',
        'skipBusy': 'no',
        'pauseThrough': '',
        'autoFocus': 'yes',
      });
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  test(
    'Phone updates leave combined, adjusted and manually set totals untouched',
    () {
      final start = DateTime(2026, 12, 16);
      final end = DateTime(2026, 12, 17);
      Json record(String mode, String source) => {
        'entry': <String, dynamic>{
          'type': 'steps',
          'source': source,
          'mode': mode,
          'at': start.toIso8601String(),
          'end': end.toIso8601String(),
          'external': 'steps/2026-12-16/UTC',
          'value': 431,
        },
      };
      final phone = record('sensor', 'Phone sensor');
      final entries = <Json>[phone];
      final board = <String, dynamic>{
        'day': '2026-12-16',
        'body': {'entries': entries},
        'report': {
          'days': <Json>[
            {
              'day': '2026-12-16',
              'values': {'steps': 431},
            },
          ],
        },
      };
      expect(liveStepBaseline(board, start, 'UTC'), 431);
      expect(liveStepBaseline(board, end, 'UTC'), isNull);
      expect(liveStepBaseline(board, start, 'Africa/Cairo'), isNull);
      for (final mode in ['interval', 'adjustment', 'override', 'sensor']) {
        entries.add(
          record(mode, mode == 'sensor' ? 'Health Connect' : 'manual'),
        );
        expect(liveStepBaseline(board, start, 'UTC'), isNull);
        entries.removeLast();
      }
      entries.clear();
      expect(liveStepBaseline(board, start, 'UTC'), isNull);
    },
  );

  testWidgets(
    'Today syncs nested phone totals without opening Body, skips duplicates and respects locks',
    (t) async {
      final api = _CounterDaily();
      final owner = sha256
          .convert(utf8.encode('health/https://ledger.example/patient-test'))
          .toString();
      final daily = sha256
          .convert(utf8.encode('daily/https://ledger.example/patient-test'))
          .toString();
      FlutterSecureStorage.setMockInitialValues({
        'steps/$owner': 'phone',
        'daily.widget/$daily/test': jsonEncode({
          'cards': ['Steps'],
        }),
      });
      const health = MethodChannel('lifeos/health'),
          native = MethodChannel('lifeos/daily');
      final messenger = t.binding.defaultBinaryMessenger;
      final panels = <Map>[];
      var value = 2150, reads = 0;
      messenger.setMockMethodCallHandler(native, (call) async {
        if (call.method == 'dashboard') panels.add(call.arguments as Map);
        return null;
      });
      messenger.setMockMethodCallHandler(health, (call) async {
        if (call.method == 'zone') return 'UTC';
        if (call.method != 'sensor' || call.arguments['owner'] != owner) {
          return null;
        }
        reads++;
        final now = DateTime.now();
        final day = DateTime(now.year, now.month, now.day);
        final key = day.toIso8601String().split('T').first;
        final reading = <Object?, Object?>{
          'at': day.toUtc().toIso8601String(),
          'end': DateTime(
            now.year,
            now.month,
            now.day + 1,
          ).toUtc().toIso8601String(),
          'steps': value,
          'zone': 'UTC',
          'external': 'steps/$key/UTC',
        };
        return {
          'state': 'granted',
          'days': [reading, reading],
        };
      });
      addTearDown(() {
        messenger.setMockMethodCallHandler(native, null);
        messenger.setMockMethodCallHandler(health, null);
      });
      t.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      expect(api.boardReads, greaterThan(0));
      expect(panels, isNotEmpty);
      expect(panels.last['counterOwner'], owner);
      expect(reads, greaterThan(0));
      expect(api.records, hasLength(1));
      expect(api.records.single['entry']['value'], 2150);
      expect(api.records.single['version'], 0);
      expect(panels.last['counterBase'], 2150);
      final unchanged = await syncStepTotals(
        api: api,
        owner: owner,
        mode: 'phone',
        entries: <Json>[
          {'entry': api.records.single['entry'], 'id': 'count', 'version': 1},
        ],
        valid: () => true,
      );
      expect(unchanged.changed, isFalse);
      expect(api.records, hasLength(1));
      value = 2190;
      Future<void> reopen() async {
        t.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
        await t.pump();
        t.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
        await t.pumpAndSettle();
      }

      await reopen();
      expect(api.records, hasLength(2));
      expect(api.records.last['version'], 1);
      expect(api.records.last['id'], 'count');
      expect(api.records.last['entry']['value'], 2190);
      final previous = reads;
      api.blocked = true;
      await reopen();
      expect(reads, previous);
      expect(panels.last.containsKey('counterOwner'), isFalse);
      expect(panels.last.containsKey('cards'), isFalse);
      await t.pumpWidget(const SizedBox.shrink());
      await t.pumpAndSettle();
    },
  );

  test(
    'Daily home summary is opt-in, limited, and hides protected sources',
    () {
      final now = DateTime(2026, 12, 16, 9, 10);
      final expires = now.add(const Duration(hours: 1)).toIso8601String();
      final grant = <String, dynamic>{
        'pinEnabled': false,
        'locked': false,
        'expiresAt': expires,
      };
      final source = <String, dynamic>{
        'allowed': true,
        'locked': false,
        'widgetAllowed': true,
        'expires': expires,
      };
      final appointment = now
          .add(const Duration(minutes: 20))
          .millisecondsSinceEpoch;
      final board = <String, dynamic>{
        'day': '2026-12-16',
        'grants': <String, dynamic>{'health': source, 'mind': source},
        'body': <String, dynamic>{},
        'focus': <String, dynamic>{
          'timer': {'phase': 'focus', 'end': appointment},
        },
        'items': <Json>[
          {
            'owned': true,
            'kind': 'appointment',
            'data': {
              'start': appointment,
              'end': appointment + 60000,
              'title': 'PRIVATE TITLE',
              'note': 'PRIVATE NOTE',
            },
          },
        ],
        'report': {
          'days': <Json>[
            {
              'day': '2026-12-16',
              'values': {
                'water': 610,
                'steps': 5100,
                'sleep': 7.5,
                'screen': 46,
              },
            },
          ],
        },
      };
      Json summary(List<String> keys) =>
          dailyWidgetSummary(board, grant, keys, now);
      expect(summary([]), isEmpty);
      final selected = summary(['Planner', 'Water', 'Focus', 'Usage']);
      expect(
        selected['until'],
        now.add(const Duration(minutes: 30)).millisecondsSinceEpoch,
      );
      expect(selected['cards'], [
        {'key': 'Planner', 'value': '09:30'},
        {'key': 'Water', 'value': '610 mL'},
        {'key': 'Focus', 'value': '09:30', 'end': appointment},
      ]);
      expect(selected.toString(), isNot(contains('PRIVATE')));
      expect(summary(['Sleep', 'Usage'])['cards'], [
        {'key': 'Sleep', 'value': '7.5 h'},
        {'key': 'Usage', 'value': '46 min'},
      ]);
      source['widgetAllowed'] = false;
      expect(summary(['Steps', 'Water', 'Focus']), isEmpty);
      source['widgetAllowed'] = true;
      source['expires'] = now.toIso8601String();
      expect(summary(['Steps', 'Sleep', 'Focus']), isEmpty);
      grant['pinEnabled'] = true;
      expect(summary(['Planner', 'Usage']), isEmpty);
      grant['pinEnabled'] = false;
      expect(
        dailyWidgetSummary(board, grant, [
          'Planner',
        ], now.add(const Duration(days: 1))),
        isEmpty,
      );
    },
  );
  testWidgets(
    'Daily background enrollment is opt-in, scoped and removed with hidden figures',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      const channel = MethodChannel('lifeos/daily');
      final panels = <Map>[], registrations = <Map>[];
      t.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (
        call,
      ) async {
        if (call.method == 'dashboard') {
          panels.add(call.arguments as Map);
          return {'configured': false};
        }
        if (call.method == 'widgetEnroll') {
          registrations.add(call.arguments as Map);
        }
        return null;
      });
      addTearDown(
        () => t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          channel,
          null,
        ),
      );
      final api = _DailyFake()..showMeetings = true;
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      expect(registrations, isEmpty);
      Future<void> open() async {
        await _openDailySetting(t, 'Home screen widget');
      }

      Future<void> tap(Finder target) async {
        await t.ensureVisible(target);
        await t.pumpAndSettle();
        await t.tap(target);
        await t.pumpAndSettle();
      }

      final save = find
          .descendant(of: find.byType(BottomSheet), matching: find.text('Save'))
          .last;
      await open();
      await tap(find.widgetWithText(FilterChip, 'Next appointment'));
      await tap(find.text('Refresh in background'));
      await tap(save);
      expect(registrations, hasLength(1));
      expect(api.enrollments.single['cards'], ['Planner']);
      expect(registrations.single['ticket'], 'widget-only');
      expect(registrations.single['binding'], panels.last['binding']);
      expect(registrations.single.containsKey('token'), isFalse);
      expect(registrations.single.toString(), isNot(contains('Test 0')));
      expect(panels.last.containsKey('ticket'), isFalse);
      await open();
      expect(find.byType(BottomSheet), findsOneWidget);
      expect(
        find.widgetWithText(FilterChip, 'Next appointment'),
        findsOneWidget,
      );
      expect(
        t
            .widget<FilterChip>(
              find.widgetWithText(FilterChip, 'Next appointment'),
            )
            .selected,
        isTrue,
      );
      await tap(find.text('Hide all figures'));
      await tap(save);
      expect(registrations, hasLength(1));
      expect(api.enrollments.last['cards'], isEmpty);
      expect(panels.last.containsKey('binding'), isFalse);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('Daily widget settings save only selected values and shortcuts', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    await t.binding.setSurfaceSize(const Size(360, 790));
    addTearDown(() => t.binding.setSurfaceSize(null));
    const channel = MethodChannel('lifeos/daily');
    final panels = <Map>[];
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (
      call,
    ) async {
      if (call.method == 'dashboard') panels.add(call.arguments as Map);
      return null;
    });
    addTearDown(
      () => t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        channel,
        null,
      ),
    );
    final api = _DailyFake()..showMeetings = true;
    await t.pumpWidget(LifeOSApp(api: api));
    await t.pumpAndSettle();
    api.launchApp!('daily');
    await t.pumpAndSettle();
    expect(panels.last.containsKey('cards'), isFalse);
    await _openDailySetting(t, 'Home screen widget');
    final chip = find.widgetWithText(FilterChip, 'Next appointment');
    await t.ensureVisible(chip);
    await t.tap(chip);
    await t.pumpAndSettle();
    final save = find
        .descendant(of: find.byType(BottomSheet), matching: find.text('Save'))
        .last;
    await t.ensureVisible(save);
    await t.pumpAndSettle();
    await t.tap(save);
    await t.pumpAndSettle();
    expect(panels.last['cards'].single['key'], 'Planner');
    expect(panels.last['left'], 'Water');
    expect(panels.last['right'], 'Meal');
    expect(panels.last.toString(), isNot(contains('Test 0')));
    await t.pumpWidget(const SizedBox.shrink());
  });
  test(
    'Focus pauses are local, temporary and keep Daily and Settings available',
    () {
      final guard = FocusPause();
      final timer = <String, dynamic>{
        'phase': 'focus',
        'session': 'test',
        'end': 1200000,
        'pausedAt': 0,
      };
      final now = <String, dynamic>{'timer': timer, 'now': 0};
      final opts = <String, dynamic>{
        'modules': 'Books, MUSIC',
        'strength': 'Deep focus',
      };
      final profile = <String, dynamic>{
        'options': opts,
        'values': {'delay': 150},
      };
      guard.update(now, 0, profile: profile);
      expect(guard.blocks('cinema', 0), isFalse);
      opts['appPause'] = 'yes';
      guard.update(now, 0, profile: profile);
      for (final app in [
        'music',
        'books',
        'daily',
        'settings',
        'home',
        'mind',
        'health',
      ]) {
        expect(guard.blocks(app, 1), isFalse, reason: app);
      }
      expect(guard.delay, 120);
      expect(guard.blocks('cinema', 1), isTrue);
      guard.allow('cinema', 1);
      expect(guard.blocks('cinema', 300000), isFalse);
      expect(guard.blocks('finance', 1), isTrue);
      expect(guard.blocks('cinema', 300001), isTrue);
      expect(guard.blocks('cinema', 1200000), isFalse);
      timer['pausedAt'] = 100;
      guard.update(now, 100);
      expect(guard.blocks('cinema', 101), isFalse);
      timer['pausedAt'] = 0;
      guard.update(now, 101);
      expect(guard.blocks('finance', 102), isTrue);
      timer['session'] = 'other';
      guard.update(now, 102);
      expect(guard.blocks('finance', 103), isFalse);
      timer['awaitingJoin'] = true;
      guard.update(now, 103, profile: profile);
      expect(guard.blocks('finance', 104), isFalse);
    },
  );

  test('Music requires a joined schedule, explicit consent and the exact Daily profile version', () {
    final timer = <String, dynamic>{'session': 'round', 'awaitingJoin': true};
    final log = <String, dynamic>{
      'owned': true,
      'kind': 'focus-log',
      'data': {
        'options': {'session': 'round', 'revision': '2', 'profile': 'work'},
      },
    };
    final options = <String, dynamic>{
      'musicId': 'playlist',
      'music': 'Calm',
      'autoFocus': 'yes',
    };
    final profile = <String, dynamic>{
      'owned': true,
      'id': 'work',
      'kind': 'profile',
      'version': 2,
      'data': {'options': options},
    };
    final items = [log, profile];
    expect(scheduledFocusSong(timer, items), isNull);
    options['joinMusic'] = 'yes';
    expect(scheduledFocusSong(timer, items)?['id'], 'playlist');
    expect(
      scheduledFocusSong({...timer, 'awaitingJoin': false}, items),
      isNull,
    );
    expect(scheduledFocusSong({...timer, 'session': 'earlier'}, items), isNull);
    expect(scheduledFocusSong(timer, [log]), isNull);
    expect(
      scheduledFocusSong(timer, [
        log,
        {...profile, 'version': 3},
      ]),
      isNull,
    );
    expect(
      scheduledFocusSong(timer, [
        log,
        {...profile, 'owned': false},
      ]),
      isNull,
    );
  });
  testWidgets(
    'Quiet periods require a phone opt-in and only schedule private selected intervals',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      const channel = MethodChannel('lifeos/daily');
      final messenger = t.binding.defaultBinaryMessenger;
      final saves = <Map>[];
      var granted = false;
      messenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'quietSave') {
          saves.add(call.arguments as Map);
        }
        if (call.method == 'shortcut') {
          return '';
        }
        if (call.method == 'quietSettings') {
          granted = true;
        }
        return {
          'quietAccess': granted,
          'quietAlerts': true,
          'quietEnabled': saves.isNotEmpty,
          'quietMeetings': saves.isNotEmpty,
        };
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      final api = _DailyFake()..showMeetings = true;
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      Future<void> tap(String label) async {
        final target = find.text(label).last;
        await t.ensureVisible(target);
        await t.pumpAndSettle();
        await t.tap(target);
        await t.pumpAndSettle();
      }

      await _openDailySetting(t, 'Data sources');
      await tap('Quiet periods');
      expect(saves, isEmpty);
      expect(
        t
            .widget<SwitchListTile>(
              find.widgetWithText(SwitchListTile, 'Appointments and meetings'),
            )
            .onChanged,
        isNull,
      );
      await tap('Open Do Not Disturb access');
      await tap('Appointments and meetings');
      await t.scrollUntilVisible(
        find.text('Save'),
        180,
        scrollable: find
            .descendant(
              of: find.byType(BottomSheet),
              matching: find.byType(Scrollable),
            )
            .last,
      );
      await tap('Save');
      expect(saves, isEmpty);
      await tap('Enable');
      expect(saves.single['selected'], ['quietMeetings']);
      final slot = (saves.single['times'] as List).single as Map;
      expect(slot.keys, unorderedEquals(['start', 'end', 'kind']));
      expect(slot['kind'], 'quietMeetings');
      expect(slot['start'], api.start);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'A linked focus step shows its server deadline and returns to manual control after a pause',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = _DailyFake()
        ..showRoutine = true
        ..follow = true;
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      await t.tap(find.text('Wind down · 1 / 1'));
      await t.pumpAndSettle();
      expect(
        find.textContaining('Continues after your completed focus round'),
        findsOneWidget,
      );
      expect(
        find.textContaining(RegExp(r'^(12:00|11:5[0-9])$')),
        findsOneWidget,
      );
      await t.tap(find.text('Pause'));
      await t.pumpAndSettle();
      await t.tap(find.text('Resume'));
      await t.pumpAndSettle();
      expect(
        find.textContaining('Automatic continuation stopped'),
        findsOneWidget,
      );
      expect(api.commands, ['pause', 'resume']);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets(
    "A small phone resumes a server routine and sends versioned controls",
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = _DailyFake()..showRoutine = true;
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      await t.tap(find.text('Wind down · 1 / 1'));
      await t.pumpAndSettle();
      expect(find.text('Breathe'), findsOneWidget);
      await t.tap(find.text('Pause'));
      await t.pumpAndSettle();
      await t.tap(find.text('Resume'));
      await t.pumpAndSettle();
      expect(api.commands, ['pause', 'resume']);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets(
    'Daily retries an existing offline water entry and opens a single-day planner',
    (t) async {
      final api = _DailyFake();
      await api.restore();
      final owner = sha256
          .convert(utf8.encode('daily/${api.origin}/patient-test'))
          .toString();
      final key = 'daily.changes/$owner';
      final pending = jsonEncode([
        {
          'health': {
            'type': 'water',
            'external': 'offline-water-id',
            'value': 250,
            'unit': 'ml',
          },
        },
      ]);
      FlutterSecureStorage.setMockInitialValues({
        key: pending,
        'daily.changes/other': pending,
      });
      await t.binding.setSurfaceSize(const Size(360, 790));
      addTearDown(() => t.binding.setSurfaceSize(null));
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('daily');
      await t.pumpAndSettle();
      expect(find.text('Quick log'), findsNothing);
      expect(find.text('Apps'), findsNothing);
      expect(find.byTooltip('App library'), findsOneWidget);
      expect(
        t.widget<NavigationBar>(find.byType(NavigationBar)).labelBehavior,
        NavigationDestinationLabelBehavior.alwaysHide,
      );
      expect(api.changes, ['offline-water-id']);
      expect(await LedgerApi.storage.read(key: key), pending);
      expect(find.textContaining('Saved on this device'), findsOneWidget);
      api.offline = false;
      await t.tap(find.byIcon(Icons.sync).first);
      await t.pumpAndSettle();
      expect(api.changes, hasLength(2));
      expect(api.changes.toSet(), hasLength(1));
      expect(find.textContaining('Saved on this device'), findsNothing);
      await t.tap(find.byIcon(Icons.calendar_month).last);
      await t.pumpAndSettle();
      expect(await LedgerApi.storage.read(key: key), isNull);
      expect(await LedgerApi.storage.read(key: 'daily.changes/other'), pending);
      expect(find.textContaining('Today · '), findsOneWidget);
      await t.tap(find.byTooltip('Previous day'));
      await t.pumpAndSettle();
      expect(find.textContaining('Today · '), findsNothing);
      await t.tap(find.byTooltip('Next day'));
      await t.pumpAndSettle();
      expect(find.textContaining('Today · '), findsOneWidget);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );
}
