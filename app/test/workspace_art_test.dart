import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:lifeos/main.dart' show Trend, workspacePage, appDock;
import 'package:lifeos/native_controls.dart';

void main() {
  test(
    'Frame timing uses the active refresh rate and concurrent pipeline stages',
    () {
      final sample = FrameSample()
        ..frame(hz: 60, buildUs: 10000, rasterUs: 11000)
        ..frame(hz: 120, buildUs: 10000, rasterUs: 11000)
        ..frame(hz: 0, buildUs: 16600, rasterUs: 9000)
        ..feedback(100000)
        ..feedback(100001);
      expect(sample.missed, 1);
      expect(sample.count, 3);
      expect(sample.late, 1);
      expect(sample.inputs, 2);
    },
  );
  testWidgets(
    'Workspace artwork paints in both directions without intercepting input',
    (tester) async {
      var taps = 0;
      for (final app in [
        'finance',
        'music',
        'cinema',
        'hobbies',
        'projects',
        'careers',
        'shield',
        'learning',
        'toolbox',
        'health',
        'daily',
        'diary',
        'settings',
      ]) {
        for (final rtl in [false, true]) {
          await tester.pumpWidget(
            MaterialApp(
              home: Directionality(
                textDirection: rtl ? TextDirection.rtl : TextDirection.ltr,
                child: Center(
                  child: SizedBox(
                    width: rtl ? 190 : 580,
                    height: 128,
                    child: WorkspaceArt(
                      app: app,
                      feature: rtl,
                      radius: 18,
                      child: TextButton(
                        onPressed: () {
                          taps++;
                        },
                        child: const Text('Continue'),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          );
          final before = taps;
          await tester.tap(find.text('Continue'));
          expect(taps, before + 1);
          expect(tester.takeException(), isNull);
        }
      }
    },
  );

  testWidgets(
    'High contrast and reader modes suppress decoration without resetting input',
    (tester) async {
      Widget screen({bool contrast = false, bool quiet = false}) => MaterialApp(
        home: MediaQuery(
          data: MediaQueryData(highContrast: contrast),
          child: Scaffold(
            body: WorkspaceArt(
              app: 'learning',
              quiet: quiet,
              child: const TextField(),
            ),
          ),
        ),
      );
      await tester.pumpWidget(screen());
      final field = find.byType(TextField);
      final art = find.descendant(
        of: find.byType(WorkspaceArt),
        matching: find.byWidgetPredicate(
          (w) => w is CustomPaint && w.size == Size.infinite,
        ),
      );
      final painted = art.evaluate().length;
      expect(painted, greaterThan(0));
      final state = tester.state(field);
      await tester.enterText(field, 'A draft');
      await tester.pumpWidget(screen(contrast: true));
      expect(art.evaluate().length, lessThan(painted));
      expect(tester.state(field), same(state));
      await tester.pumpWidget(screen(quiet: true));
      expect(tester.state(field), same(state));
      expect(find.text('A draft'), findsOneWidget);
    },
  );

  testWidgets('Reduced motion section switch stays in the same live subtree', (
    tester,
  ) async {
    Widget host(int index, bool reduced) => MaterialApp(
      home: MediaQuery(
        data: MediaQueryData(disableAnimations: reduced),
        child: workspacePage(
          workspace: 'daily',
          appBar: null,
          body: const Center(child: TextField()),
          bottomNavigationBar: appDock(
            () {},
            NavigationBar(
              selectedIndex: index,
              onDestinationSelected: (_) {},
              destinations: const [
                NavigationDestination(icon: Icon(Icons.home), label: 'Today'),
                NavigationDestination(icon: Icon(Icons.map), label: 'Places'),
              ],
            ),
          ),
        ),
      ),
    );
    await tester.pumpWidget(host(0, false));
    final field = find.byType(TextField);
    final state = tester.state(field);
    final center = tester.getCenter(field);
    await tester.pumpWidget(host(1, true));
    expect(tester.state(field), same(state));
    expect(tester.getCenter(field), center);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Page gutters follow split panes and enlarged text', (
    tester,
  ) async {
    for (final (width, scale, inset) in [
      (320.0, 1.5, 12.0),
      (640.0, 1.0, 16.0),
      (900.0, 1.0, 24.0),
      (1360.0, 1.0, 32.0),
    ]) {
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.windows),
          home: MediaQuery(
            data: MediaQueryData(
              size: const Size(1500, 850),
              textScaler: TextScaler.linear(scale),
            ),
            child: NativePaneWidth(
              width: width,
              child: Builder(
                builder: (context) {
                  final padding = NativeLayout.pageInsets(context);
                  expect(padding.left, inset);
                  expect(padding.right, inset);
                  return const SizedBox.shrink();
                },
              ),
            ),
          ),
        ),
      );
    }
  });

  testWidgets(
    'Financial charts ignore identical series and render sparse histories',
    (tester) async {
      expect(Trend([1, 2, 3]).shouldRepaint(Trend([1, 2, 3])), isFalse);
      expect(Trend([1, 2, 4]).shouldRepaint(Trend([1, 2, 3])), isTrue);
      expect(Trend([1], reveal: .5).shouldRepaint(Trend([1])), isTrue);
      for (final data in <List<double>>[
        [],
        [-5],
        [0, 0],
        [4, 1, 6],
      ]) {
        await tester.pumpWidget(CustomPaint(painter: Trend(data, reveal: .5)));
        expect(tester.takeException(), isNull);
      }
    },
  );
}
