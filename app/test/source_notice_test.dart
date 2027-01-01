import 'dart:io';

import 'package:lifeos/main.dart' show LifeOSCredits;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('bundled terms match the original public files', () {
    String read(String file) =>
        File(file).readAsStringSync().replaceAll('\r\n', '\n');
    expect(read('assets/legal/LICENSE'), read('../LICENSE'));
    expect(
      read('../README.md'),
      endsWith('\n## Copyright notice\n\n${read('assets/legal/NOTICE')}'),
    );
  });
  testWidgets('exact source links only, with offline license and contact', (
    tester,
  ) async {
    Future<void> credits(String source) => tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: LifeOSCredits(source: source)),
      ),
    );
    for (final source in [
      '',
      'http://example.org/org/lifeos/tree/main',
      'https://example.org/org/lifeos/tree/main',
      'https://private@example.org/org/lifeos/tree/${'1' * 40}',
    ]) {
      await credits(source);
      expect(find.text('Source for this version'), findsNothing);
    }
    await credits('https://github.com/example/lifeos/tree/${'f' * 40}');
    expect(find.text('Source for this version'), findsOneWidget);
    expect(find.textContaining('mohab.gabber@aktyvus.org'), findsOneWidget);
    await tester.tap(find.text('LifeOS license'));
    await tester.pumpAndSettle();
    expect(find.textContaining('7. Warranty'), findsOneWidget);
    await tester.tap(find.text('Close'));
    await tester.pumpAndSettle();
    expect(find.textContaining('7. Warranty'), findsNothing);
    expect(tester.takeException(), isNull);
  });
}
