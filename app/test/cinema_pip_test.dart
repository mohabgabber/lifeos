import 'package:lifeos/main.dart' show CinemaMiniPlayer;
import 'package:lifeos/window_host.dart' show PaneWindow;
import 'package:flutter/gestures.dart' show kDoubleTapMinTime;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:video_player/video_player.dart';

class _Player {
  int plays = 0, restored = 0, closed = 0, moved = 0, cancelled = 0;
  Duration? sought;
  bool playing = false;
  bool failed = false;
  int countdown = 0;
  Duration duration = const Duration(seconds: 60);
  Duration position = const Duration(seconds: 4);

  // Deliberately no MaterialApp or Navigator. A Win32 RegularWindow has
  // a View and a lookup boundary, not access to the primary Overlay.
  Widget window(WidgetTester tester, {double textScale = 1}) => LookupBoundary(
    child: View(
      view: tester.view,
      child: Localizations(
        locale: const Locale('en'),
        delegates: const [
          DefaultMaterialLocalizations.delegate,
          DefaultWidgetsLocalizations.delegate,
        ],
        child: Theme(
          data: ThemeData.dark().copyWith(platform: TargetPlatform.windows),
          child: MediaQuery(
            data: MediaQueryData.fromView(tester.view)
                .copyWith(textScaler: TextScaler.linear(textScale)),
            child: PaneWindow.viewContent(
              CinemaMiniPlayer(
                restore: () => restored++,
                close: () => closed++,
                play: () => plays++,
                move: () => moved++,
                cancel: () => cancelled++,
                seek: (to) => sought = to,
                value: failed
                    ? null
                    : VideoPlayerValue(
                        duration: duration,
                        position: position,
                        isPlaying: playing,
                        isInitialized: true,
                      ),
                failure: failed,
                countdown: countdown,
                picture: const ColoredBox(color: Colors.black),
                captions: failed
                    ? null
                    : const Text(
                        'An intentionally long caption that should never cover the seek bar or the close button.',
                      ),
              ),
            ),
          ),
        ),
      ),
    ),
  );
}

void main() {
  testWidgets(
    'the native PiP view owns its slider overlay at different monitor scales',
    (tester) async {
      final p = _Player();
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      for (final scale in [1.0, 1.25, 1.5, 2.0, 2.5]) {
        tester.view.devicePixelRatio = scale;
        tester.view.physicalSize = const Size(436, 200);
        await tester.pumpWidget(
          p.window(tester, textScale: 2.0),
          wrapWithView: false,
        );
        await tester.pump();
        expect(tester.takeException(), isNull);
        expect(find.byType(Overlay), findsOneWidget);
        expect(find.byType(Slider), findsOneWidget);
        expect(
          tester
              .getRect(find.byType(Slider))
              .overlaps(tester.getRect(find.byTooltip('Close player'))),
          isFalse,
        );
        p.sought = null;
        await tester.tap(find.byType(Slider));
        await tester.pump();
        expect(p.sought?.inSeconds, inInclusiveRange(28, 32));
        expect(tester.takeException(), isNull);
      }
      await tester.pumpWidget(
        const ViewCollection(views: []),
        wrapWithView: false,
      );
    },
  );

  testWidgets('PiP play, skip, move, restore, Escape and close are distinct', (
    tester,
  ) async {
    final p = _Player();
    tester.view.physicalSize = const Size(320, 180);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(p.window(tester), wrapWithView: false);
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    expect(p.restored, 1);
    await tester.tap(find.byTooltip('Play'));
    expect(p.plays, 1);
    await tester.tap(find.byTooltip('Back 10 seconds'));
    expect(p.sought, Duration.zero);
    p.position = const Duration(seconds: 58);
    await tester.pumpWidget(p.window(tester), wrapWithView: false);
    await tester.tap(find.byTooltip('Forward 10 seconds'));
    expect(p.sought, p.duration);
    await tester.dragFrom(const Offset(160, 90), const Offset(55, 0));
    expect(p.moved, 1);
    // Advance the gesture recognizer's minimum interval after dragging.
    await tester.pump(kDoubleTapMinTime);
    await tester.tapAt(const Offset(160, 90));
    await tester.pump(kDoubleTapMinTime);
    await tester.tapAt(const Offset(160, 90));
    await tester.pump(kDoubleTapMinTime);
    expect(p.restored, 2);
    expect(p.plays, 1);
    await tester.tap(find.byTooltip('Restore Cinema (Esc)'));
    expect(p.restored, 3);
    expect(p.closed, 0);
    await tester.tap(find.byTooltip('Close player'));
    expect(p.closed, 1);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(
      const ViewCollection(views: []),
      wrapWithView: false,
    );
  });

  testWidgets(
    'PiP hides idle controls and keeps cancel, retry and dismissal usable',
    (tester) async {
      final p = _Player()..playing = true;
      await tester.pumpWidget(p.window(tester), wrapWithView: false);
      await tester.pump(const Duration(seconds: 3));
      expect(find.byType(Slider), findsNothing);
      p.countdown = 3;
      await tester.pumpWidget(p.window(tester), wrapWithView: false);
      await tester.tap(find.textContaining('Cancel'));
      expect(p.cancelled, 1);
      p.countdown = 0;
      p.failed = true;
      await tester.pumpWidget(p.window(tester), wrapWithView: false);
      expect(find.byType(Slider), findsNothing);
      await tester.tap(find.text('Return to Cinema to retry'));
      expect(p.restored, 1);
      await tester.tap(find.byTooltip('Close player'));
      expect(p.closed, 1);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(
        const ViewCollection(views: []),
        wrapWithView: false,
      );
    },
  );
}
