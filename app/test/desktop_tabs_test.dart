import 'package:lifeos/main.dart' show DesktopTabs, DesktopTabStrip;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'Windows controls share the tab row and leave space to drag a full strip',
    (tester) async {
      const window = MethodChannel('lifeos/window');
      final calls = <String>[];
      var maximized = false;
      final messenger = tester.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(window, (call) async {
        if (call.method == 'tabCaption') {
          calls.add('caption ${call.arguments}');
          return maximized;
        }
        if (call.method == 'isMaximized') return maximized;
        calls.add(call.method);
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(window, null));
      tester.view.physicalSize = const Size(780, 560);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final tabs = DesktopTabs();
      for (var i = 0; i < 10; i++) {
        tabs.newHome();
      }
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: DesktopTabStrip(
              tabs: tabs,
              onNew: () {},
              onSelect: (_) {},
              onClose: (_) => fail('Caption controls must not close tabs'),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(calls, ['caption true']);
      expect(tester.getSize(find.byType(DesktopTabStrip)).height, 44);
      final add = tester.getRect(find.byTooltip('New tab · Ctrl+T'));
      final minimize = tester.getRect(find.byTooltip('Minimize'));
      expect(minimize.left - add.right, greaterThanOrEqualTo(36));
      expect(minimize.center.dy, add.center.dy);
      final gap = Offset((minimize.left + add.right) / 2, add.center.dy);
      await tester.dragFrom(gap, const Offset(0, 50));
      await tester.pumpAndSettle();
      expect(calls.last, 'dragWindow');
      await tester.tapAt(gap);
      await tester.pump(const Duration(milliseconds: 90));
      await tester.tapAt(gap);
      await tester.pumpAndSettle();
      expect(calls.last, 'toggleMaximize');
      maximized = true;
      tester.view.physicalSize = const Size(1280, 800);
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Restore'));
      await tester.tap(find.byTooltip('Minimize'));
      final close = find.byTooltip('Close window');
      expect(tester.getRect(close).topRight, const Offset(1280, 0));
      await tester.tap(close);
      final navigator = tester.state<NavigatorState>(find.byType(Navigator));
      navigator.push(MaterialPageRoute<void>(builder: (_) => const Scaffold()));
      await tester.pumpAndSettle();
      expect(calls.last, 'caption false');
      navigator.pop();
      await tester.pumpAndSettle();
      expect(calls.last, 'caption true');
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
      expect(calls, [
        'caption true',
        'dragWindow',
        'toggleMaximize',
        'toggleMaximize',
        'minimize',
        'closeWindow',
        'caption false',
        'caption true',
        'caption false',
      ]);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );

  test(
    'New tabs open Home and retain distinct app panes and active identity',
    () {
      final tabs = DesktopTabs();
      expect(tabs.selected.app, 'launcher');
      tabs.follow('learning');
      final original = tabs.selected;
      tabs.newHome();
      expect(tabs.selected.app, 'launcher');
      expect(tabs.selected.id, isNot(original.id));
      tabs.follow('music');
      final player = tabs.selected;
      tabs.newHome();
      tabs.follow('learning');
      expect(tabs.items, hasLength(3));
      expect(tabs.selected.app, 'learning');
      expect(tabs.slot(tabs.selected), isNot(tabs.slot(original)));
      expect(tabs.close(2), isFalse);
      tabs.current = 0;
      expect(tabs.items, [original, player]);
      expect(tabs.neighbor(-1), 1);
      tabs.current = tabs.neighbor(1);
      expect(tabs.selected, player);
      expect(tabs.close(0), isFalse);
      expect(tabs.selected, player);
      expect(tabs.close(0), isTrue);
      expect(tabs.items, hasLength(1));
      tabs.reset();
      expect(tabs.selected.app, 'launcher');
      expect(tabs.items, hasLength(1));
    },
  );

  testWidgets(
    'Desktop strip selects tabs, scrolls, closes and requests quit only on last tab',
    (tester) async {
      tester.view.physicalSize = const Size(780, 560);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final tabs = DesktopTabs()..follow('music');
      var quit = false;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: StatefulBuilder(
              builder: (context, redraw) => DesktopTabStrip(
                tabs: tabs,
                onNew: () => redraw(tabs.newHome),
                onSelect: (index) => redraw(() => tabs.current = index),
                onClose: (index) => redraw(() => quit = tabs.close(index)),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.byTooltip('New tab · Ctrl+T'));
      await tester.pumpAndSettle();
      expect(tabs.selected.app, 'launcher');
      await tester.tap(find.text('Music'));
      await tester.pumpAndSettle();
      expect(tabs.current, 0);
      await tester.tap(find.byTooltip('Close Music tab'));
      await tester.pumpAndSettle();
      expect(tabs.selected.app, 'launcher');
      expect(quit, isFalse);
      await tester.tap(find.byTooltip('Close LifeOS'));
      await tester.pumpAndSettle();
      expect(quit, isTrue);
      for (var i = 0; i < 8; i++) {
        await tester.tap(find.byTooltip('New tab · Ctrl+T'));
        await tester.pumpAndSettle();
      }
      expect(find.byTooltip('Earlier tabs'), findsOneWidget);
      await tester.tap(find.byTooltip('Earlier tabs'));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
}
