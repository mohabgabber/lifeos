import 'package:lifeos/main.dart' show GuidedBreak;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

Future<void> openBreak(
  WidgetTester tester,
  String label,
  ValueChanged<bool?> onClosed, {
  bool reducedMotion = false,
  double textScale = 1,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      home: Scaffold(
        body: Builder(
          builder: (context) => TextButton(
            onPressed: () async {
              final result = await Navigator.of(context).push<bool>(
                MaterialPageRoute<bool>(
                  fullscreenDialog: true,
                  builder: (context) => MediaQuery(
                    data: MediaQuery.of(context).copyWith(
                      disableAnimations: reducedMotion,
                      textScaler: TextScaler.linear(textScale),
                    ),
                    child: GuidedBreak(label: label),
                  ),
                ),
              );
              onClosed(result);
            },
            child: const Text('Start break'),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('Start break'));
  await tester.pump();
  // The cat animates continuously while the countdown is running.
  await tester.pump(const Duration(milliseconds: 400));
}

Future<void> pressAction(WidgetTester tester, String label) async {
  final button = find.text(label);
  await tester.ensureVisible(button);
  await tester.pump();
  await tester.tap(button);
  await tester.pumpAndSettle();
  expect(find.byType(GuidedBreak), findsNothing);
  expect(find.text('Start break'), findsOneWidget);
}

void main() {
  const cases = [
    ('Look away', 20, 'Rest your eyes on something in the distance.'),
    ('Stretch', 25, 'Let your shoulders drop. Reach gently and relax.'),
    ('Stand up', 30, 'Stand if you can and take a few easy steps.'),
    ('Drink water', 15, 'Take a quiet moment for a sip of water.'),
    ('Breathe', 30, 'Follow the little cat. Breathe at a comfortable pace.'),
  ];
  for (final (label, seconds, guide) in cases) {
    testWidgets('$label counts down and waits to confirm completion', (
      tester,
    ) async {
      final results = <bool?>[];
      await openBreak(tester, label, results.add);
      expect(find.text(label), findsOneWidget);
      expect(find.text(guide), findsOneWidget);
      expect(find.text('${seconds}s'), findsOneWidget);
      expect(
        find.byWidgetPredicate(
          (w) =>
              w is CustomPaint &&
              w.size == const Size(282, 204) &&
              w.painter != null,
        ),
        findsOneWidget,
      );
      final progress = find.byType(LinearProgressIndicator);
      expect(tester.widget<LinearProgressIndicator>(progress).value, 0);
      await tester.pump(Duration(seconds: seconds - 1));
      expect(find.text('1s'), findsOneWidget);
      expect(find.text('Skip'), findsOneWidget);
      expect(find.text('Done'), findsNothing);
      expect(
        tester.widget<LinearProgressIndicator>(progress).value,
        closeTo(1 - 1 / seconds, 0.001),
      );
      await tester.pump(const Duration(seconds: 1));
      expect(find.text('Nicely done'), findsOneWidget);
      expect(find.text('Skip'), findsNothing);
      expect(progress, findsNothing);
      expect(results, isEmpty);
      await pressAction(tester, 'Done');
      expect(results, [true]);
    });
  }

  testWidgets('skip remains reachable on a small phone with large text', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(320, 480);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    final results = <bool?>[];
    await openBreak(tester, 'Breathe', results.add, textScale: 1.5);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 3));
    await pressAction(tester, 'Skip');
    await tester.pump(const Duration(seconds: 40));
    expect(results, [false]);
    expect(tester.takeException(), isNull);
  });

  testWidgets('reduced motion preserves the countdown', (tester) async {
    final results = <bool?>[];
    await openBreak(tester, 'Drink water', results.add, reducedMotion: true);
    await tester.pumpAndSettle(
      const Duration(milliseconds: 100),
      EnginePhase.sendSemanticsUpdate,
      const Duration(seconds: 2),
    );
    await tester.pump(const Duration(seconds: 15));
    await pressAction(tester, 'Done');
    expect(results, [true]);
  });

  testWidgets('back dismisses a break without reporting completion', (
    tester,
  ) async {
    final results = <bool?>[];
    await openBreak(tester, 'Stretch', results.add);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 30));
    expect(find.byType(GuidedBreak), findsNothing);
    expect(results, [null]);
    expect(tester.takeException(), isNull);
  });
}
