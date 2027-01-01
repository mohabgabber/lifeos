import 'package:lifeos/api.dart' show ApiFailure;
import 'package:lifeos/main.dart' show CinemaViewport, readTunnelStatus;
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('VPN route changes retry transient status failures only', (
    tester,
  ) async {
    var calls = 0;
    final pending = readTunnelStatus(() async {
      if (++calls < 3) throw const ApiFailure('No connection', 0, true);
      return {'online': true};
    }, active: () => true);
    expect(calls, 0);
    for (final ms in [400, 600, 1200]) {
      await tester.pump(Duration(milliseconds: ms));
    }
    expect((await pending)['online'], isTrue);
    expect(calls, 3);
    for (final active in [true, false]) {
      calls = 0;
      final failed = expectLater(
        readTunnelStatus(() async {
          calls++;
          throw const ApiFailure('Certificate validation failed');
        }, active: () => active),
        throwsA(isA<ApiFailure>()),
      );
      await tester.pump(const Duration(milliseconds: 400));
      await failed;
      expect(calls, active ? 1 : 0);
    }
  });

  testWidgets(
    'Windows Cinema accepts clicks, shortcuts and respects the player lock',
    (tester) async {
      var plays = 0, skips = 0, toggles = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: CinemaViewport(
              picture: const ColoredBox(color: Colors.black),
              toolbar: const SizedBox(height: 40),
              controls: const SizedBox(height: 48),
              onPlay: () => plays++,
              onSkip: (value) => skips += value,
              onFullscreen: () => toggles++,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tapAt(const Offset(300, 300), kind: PointerDeviceKind.mouse);
      await tester.pump(const Duration(milliseconds: 450));
      expect(plays, 1);
      await tester.sendKeyEvent(LogicalKeyboardKey.space);
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
      await tester.sendKeyEvent(LogicalKeyboardKey.f11);
      expect([plays, skips, toggles], [2, 10, 1]);
      await tester.tap(find.byTooltip('Lock controls'));
      await tester.pump();
      await tester.sendKeyEvent(LogicalKeyboardKey.space);
      await tester.tapAt(const Offset(300, 300), kind: PointerDeviceKind.mouse);
      await tester.pump(const Duration(milliseconds: 450));
      expect(plays, 2);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
}
