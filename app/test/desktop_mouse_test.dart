import 'package:lifeos/desktop_mouse.dart';
import 'package:lifeos/menu_insets.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'closing settings in a second window releases its barrier before switching',
    (t) async {
      var clicks = 0;
      bool? closed;
      final inner = GlobalKey<NavigatorState>();
      await t.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.windows),
          home: Scaffold(
            body: Row(
              children: [
                TextButton(
                  onPressed: () => clicks++,
                  child: const Text('Home'),
                ),
                Expanded(
                  child: Navigator(
                    key: inner,
                    onGenerateRoute: (_) => MaterialPageRoute<void>(
                      builder: (context) => Center(
                        child: TextButton(
                          onPressed: () async {
                            await showAppSheet<void>(
                              context: context,
                              builder: (_) => TextButton(
                                onPressed: () => Navigator.of(context).pop(),
                                child: const Text('Close'),
                              ),
                            );
                            closed = find.text('Close').evaluate().isEmpty;
                          },
                          child: const Text('Settings'),
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
      for (var i = 1; i <= 3; i++) {
        await t.tap(find.text('Settings'), kind: PointerDeviceKind.mouse);
        await t.pumpAndSettle();
        expect(inner.currentState!.canPop(), isTrue);
        await t.tap(find.text('Close'), kind: PointerDeviceKind.mouse);
        await t.pumpAndSettle();
        expect(closed, isTrue);
        expect(inner.currentState!.canPop(), isFalse);
        await t.tap(find.text('Home'), kind: PointerDeviceKind.mouse);
        await t.pump();
        expect(clicks, i);
      }
    },
  );

  testWidgets(
    'mouse capture loss cancels a stale press without activating it',
    (t) async {
      final guard = DesktopMouseGestures();
      final router = t.binding.pointerRouter;
      router.addGlobalRoute(guard.handle);
      addTearDown(() => router.removeGlobalRoute(guard.handle));
      var clicks = 0, cancellations = 0;
      late int device;
      await t.pumpWidget(
        MaterialApp(
          home: Listener(
            onPointerDown: (e) => device = e.device,
            onPointerCancel: (_) => cancellations++,
            child: TextButton(
              onPressed: () => clicks++,
              child: const Text('Select'),
            ),
          ),
        ),
      );
      final point = t.getCenter(find.text('Select'));
      await t.startGesture(point, kind: PointerDeviceKind.mouse);
      guard.handle(
        PointerHoverEvent(
          kind: PointerDeviceKind.mouse,
          device: device,
          position: point,
        ),
      );
      await t.pump();
      expect(cancellations, 1);
      expect(clicks, 0);
      await t.tapAt(point, kind: PointerDeviceKind.mouse);
      await t.pump();
      expect(clicks, 1);
    },
  );
}
