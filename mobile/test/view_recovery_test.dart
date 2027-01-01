import 'package:lifeos/view_recovery.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('scroll positions and tile booleans survive independently', (
    tester,
  ) async {
    final visible = ValueNotifier(true);
    addTearDown(visible.dispose);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: LifePageStorage(
            child: ValueListenableBuilder<bool>(
              valueListenable: visible,
              builder: (_, show, _) => show
                  ? SingleChildScrollView(
                      key: const PageStorageKey('section'),
                      child: const Column(
                        children: [
                          ExpansionTile(
                            title: Text('Plain'),
                            children: [Text('Plain body')],
                          ),
                          ExpansionTile(
                            key: PageStorageKey('tile'),
                            title: Text('Tagged'),
                            children: [Text('Tagged body')],
                          ),
                          SizedBox(height: 1500),
                        ],
                      ),
                    )
                  : const SizedBox(),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('Tagged'));
    await tester.pumpAndSettle();
    await tester.drag(
      find.byType(SingleChildScrollView),
      const Offset(0, -120),
    );
    await tester.pumpAndSettle();
    final before = tester
        .state<ScrollableState>(find.byType(Scrollable))
        .position
        .pixels;
    expect(before, greaterThan(0));
    visible.value = false;
    await tester.pumpAndSettle();
    visible.value = true;
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(
      tester.state<ScrollableState>(find.byType(Scrollable)).position.pixels,
      before,
    );
    expect(find.text('Tagged body'), findsOneWidget);
    expect(find.text('Plain body'), findsNothing);
    await tester.drag(find.byType(SingleChildScrollView), const Offset(0, 240));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Plain'));
    await tester.pumpAndSettle();
    visible.value = false;
    await tester.pumpAndSettle();
    visible.value = true;
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('a private build failure is retryable in place', (tester) async {
    final previous = ErrorWidget.builder;
    try {
      ErrorWidget.builder = lifeViewFailure;
      int attempts = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Builder(
              builder: (context) {
                if (++attempts == 1) throw StateError('private detail');
                return const Text('Restored');
              },
            ),
          ),
        ),
      );
      expect(tester.takeException(), isA<StateError>());
      expect(
        find.textContaining('private detail', findRichText: true),
        findsNothing,
      );
      expect(find.byType(ErrorWidget), findsNothing);
      await tester.tap(
        find.bySemanticsLabel('Unable to display this view. Try again'),
      );
      await tester.pumpAndSettle();
      expect(find.text('Restored'), findsOneWidget);
      expect(attempts, 2);
    } finally {
      ErrorWidget.builder = previous;
    }
  });

  testWidgets('a failed lazy item can retry inside a narrow view', (
    tester,
  ) async {
    final previous = ErrorWidget.builder;
    try {
      ErrorWidget.builder = lifeViewFailure;
      var fail = true;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SizedBox(
              width: 140,
              child: ListView.builder(
                itemCount: 1,
                itemBuilder: (_, i) {
                  if (fail) throw StateError('private detail');
                  return const Text('Restored');
                },
              ),
            ),
          ),
        ),
      );
      expect(tester.takeException(), isA<StateError>());
      fail = false;
      await tester.tap(
        find.bySemanticsLabel('Unable to display this view. Try again'),
      );
      await tester.pumpAndSettle();
      expect(find.text('Restored'), findsOneWidget);
    } finally {
      ErrorWidget.builder = previous;
    }
  });
}
