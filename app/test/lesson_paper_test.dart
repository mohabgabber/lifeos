import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:lifeos/lesson_paper.dart';
import 'package:lifeos/reader_panel.dart';

void main() {
  test('Academy preserves heading and fenced exercise handoff boundaries', () {
    final parts = lessonSections(
      'Learning goal\nUnderstand risk.\n\nPricing\n\n# Cost\nA bond.\n\n~~~python\nx=1\n\n# comment\n~~~\n\n> [!HINT]\n> Think of **risk**.\n\n\$\$\na\n\nb\n\$\$',
    );
    expect(parts.length, 7);
    expect(lessonHeading(parts[1], false), 'Pricing');
    expect(lessonHeading(parts[2], false), 'Cost');
    expect(parts[4], contains('x=1\n\n# comment'));
  });
  testWidgets(
    'Academy paper renders a lesson and supports contents and bookmarks',
    (tester) async {
      final keys = <int, GlobalKey>{};
      String? marked;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: SizedBox(
                width: 330,
                child: LessonPaper(
                  source: r'''# Pricing
The price is **given** by $x^2$.

1. Cash
   - Interest

> [!HINT]
> Consider risk.

a|b
---|---
1|2

![remote](https://example.com/a.png)

~~~python
x=2
~~~
''',
                  style: const ReadStyle({'reader': 'sepia'}),
                  title: 'Assets',
                  owner: 'user',
                  lesson: 'lesson',
                  paragraph: (index) =>
                      keys.putIfAbsent(index, () => GlobalKey()),
                  annotate: (_) {},
                  bookmark: (quote) => marked = quote,
                  createCard: (_) {},
                ),
              ),
            ),
          ),
        ),
      );
      expect(tester.takeException(), isNull);
      expect(find.text('Pricing'), findsOneWidget);
      expect(find.text('Hint'), findsOneWidget);
      expect(find.text('View image · remote'), findsOneWidget);
      await tester.tap(find.byTooltip('Bookmark lesson'));
      expect(marked, 'Assets');
      await tester.tap(find.text('In this lesson'));
      await tester.pumpAndSettle();
      expect(find.text('Find in lesson'), findsOneWidget);
      expect(find.text('Pricing'), findsNWidgets(2));
    },
  );
}
