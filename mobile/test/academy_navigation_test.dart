import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show appDock;
import 'package:lifeos/private_module.dart'
    show academyTabs, academyTarget, visibleStudyItem;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('Academy uses one phone dock for sections and the app library', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(340, 760);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = LedgerApi();
    var selected = 'Overview', opened = '';
    api.launchApp = (v) => opened = v;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            bottomNavigationBar: appDock(
              () => opened = 'library',
              academyTabs(context, api, selected, (v) => selected = v),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(NavigationBar), findsOneWidget);
    expect(tester.getBottomLeft(find.byType(NavigationBar)).dy, 760);
    expect(find.byIcon(Icons.library_books_outlined), findsNothing);
    expect(find.text('Library'), findsNothing);
    await tester.tap(find.byIcon(Icons.insights_outlined));
    expect(selected, 'Insights');
    expect(find.byIcon(Icons.language_outlined), findsNothing);
    await tester.tap(find.byIcon(Icons.style_outlined));
    await tester.pumpAndSettle();
    expect(selected, 'Flashcards');
    expect(find.byIcon(Icons.more_horiz_rounded), findsNothing);
    expect(find.byIcon(Icons.psychology_alt_outlined), findsNothing);
    await tester.tap(find.byIcon(Icons.grid_view_rounded));
    expect(opened, 'library');
    expect(tester.takeException(), isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));
  testWidgets(
    'Windows keeps all Academy destinations available for sidebar extraction',
    (tester) async {
      final api = LedgerApi();
      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) {
              final tabs = academyTabs(context, api, 'Insights', (_) {});
              expect(
                tabs.destinations.whereType<NavigationDestination>().map(
                  (d) => d.label,
                ),
                ['Home', 'Courses', 'Flashcards', 'Insights'],
              );
              expect(tabs.selectedIndex, 3);
              return const SizedBox();
            },
          ),
        ),
      );
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
  test('Stale Academy items do not reopen retired destinations', () {
    final api = LedgerApi();
    expect(academyTarget(api, 'Wikipedia'), 'Overview');
    expect(visibleStudyItem({'app': 'learning', 'kind': 'wiki'}), isFalse);
    expect(academyTarget(api, 'Books'), 'Overview');
    expect(academyTarget(api, 'Audiobooks'), 'Overview');
    expect(academyTarget(api, 'Paths'), 'Overview');
    expect(academyTarget(api, 'Practice'), 'Courses');
    expect(academyTarget(api, 'Research'), 'Overview');
    expect(visibleStudyItem({'app': 'research', 'kind': 'Paper'}), isFalse);
    expect(visibleStudyItem({'app': 'learning', 'kind': 'path'}), isFalse);
    expect(visibleStudyItem({'app': 'learning', 'kind': 'flashcards'}), isTrue);
    expect(visibleStudyItem({'app': 'learning', 'kind': 'quiz'}), isTrue);
  });
}
