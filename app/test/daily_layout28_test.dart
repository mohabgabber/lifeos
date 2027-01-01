import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

const minute = 60000;
const end = 1440 * minute;
Json appointment(int start, int span) => {
  'start': start * minute,
  'end': (start + span) * minute,
  'data': <String, dynamic>{},
};

void main() {
  test('Time geometry round trips including five-minute drops and end-of-day resize', () {
    for (final length in [5, 10, 15, 60]) {
      final scale = DailyPlanScale(0, end, [appointment(660, length)], 13);
      for (var m = 0; m < 1440; m += 5) {
        expect(scale.minute(scale.y(m * minute)), m);
      }
      expect(scale.minute(scale.y(end)), 1435);
      expect(scale.minute(scale.y(end), allowEnd: true), 1440);
      expect(
        scale.y((660 + length) * minute) - scale.y(660 * minute),
        closeTo(length * scale.pixels, .001),
      );
      expect(
        scale.y((660 + length) * minute) - scale.y(660 * minute),
        greaterThanOrEqualTo(24),
      );
    }
  });
  test('An 11:00–11:15 event leaves 7h 45m until 19:00', () {
    final a = appointment(660, 15), b = appointment(1140, 20);
    final gaps = dailyPlanGaps([b, a], 0, end);
    expect(gaps[1], (675 * minute, 1140 * minute));
    a['data']['after'] = 5;
    b['data']['before'] = 10;
    expect(dailyPlanGaps([a, b], 0, end)[1], (680 * minute, 1130 * minute));
    expect(dailyPlanGaps([], 0, end), [(0, end)]);
  });
  test('Intersecting blocks are parallel and neighbouring touch zones never overlap', () {
    final a = appointment(660, 5),
        b = appointment(665, 10),
        c = appointment(675, 15);
    final single = dailyPlanSlots([c, b, a], 0, end);
    expect(single.map((s) => s.count), [1, 1, 1]);
    expect(single[0].after, single[1].before);
    expect(single[1].after, single[2].before);
    final slots = dailyPlanSlots(
      [appointment(660, 30), a, b, c, appointment(692, 10)],
      0,
      end,
    );
    expect(slots.take(4).every((s) => s.count == 2), isTrue);
    expect(slots.last.count, 1);
    expect(slots.take(4).every((s) => s.after <= slots.last.before), isTrue);
    expect(dailyPlanSlots([], 0, end), isEmpty);
  });
  testWidgets(
    'Windows clock retains compact state and position through privacy restore',
    (tester) async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      try {
        FlutterSecureStorage.setMockInitialValues({});
        final api = FakeApi(loggedIn: true);
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = const Size(1280, 890);
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        await tester.pumpWidget(LifeOSApp(api: api));
        await tester.pumpAndSettle();
        final now = DateTime.now().millisecondsSinceEpoch;
        void update(String session, int pause) => api.focusUpdate({
          'version': 1,
          'now': now,
          'timer': {
            'session': session,
            'mode': 'Timer',
            'phase': 'focus',
            'start': now - 61000,
            'end': now + 1200000,
            'pausedAt': pause,
          },
        });
        update('first', 0);
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('Minimize').last);
        await tester.pumpAndSettle();
        final handle = find.byTooltip('Drag to move · Double-click to reset');
        await tester.drag(handle, const Offset(130, -160));
        await tester.pumpAndSettle();
        final location = tester.getCenter(handle);
        for (final paused in [0, now, 0]) {
          api.obscured.value = true;
          await tester.pump();
          expect(handle, findsNothing);
          update('first', paused);
          api.obscured.value = false;
          await tester.pumpAndSettle();
          expect(find.byTooltip('Expand'), findsOneWidget);
          expect(tester.getCenter(handle), location);
          expect(
            find.byTooltip(
              paused == 0 ? 'Pause Daily · Timer' : 'Resume Daily · Timer',
            ),
            findsOneWidget,
          );
        }
        tester.view.physicalSize = const Size(900, 720);
        await tester.pumpAndSettle();
        expect(tester.getCenter(handle).dy, lessThan(720));
        update('second', now);
        await tester.pumpAndSettle();
        expect(find.text('Daily · Timer'), findsOneWidget);
        api.focusUpdate(null);
        await tester.pump();
        expect(handle, findsNothing);
        await tester.pumpWidget(const SizedBox.shrink());
      } finally {
        debugDefaultTargetPlatformOverride = null;
      }
    },
  );
}
