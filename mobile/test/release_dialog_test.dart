import 'dart:convert';

import 'package:lifeos/release_dialog.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('All five highlights are reachable and Got it stays on screen', (
    tester,
  ) async {
    final notes = jsonDecode(
      await rootBundle.loadString('assets/updates/notes.json'),
    ) as Map<String, dynamic>;
    final highlights = (notes['highlights'] as List)
        .cast<Map<String, dynamic>>();
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    tester.view.devicePixelRatio = 1;
    var dismissed = 0;
    for (final size in const [Size(390, 844), Size(320, 568), Size(720, 320)]) {
      tester.view.physicalSize = size;
      await tester.pumpWidget(
        MaterialApp(
          home: MediaQuery(
            data: MediaQueryData(
              size: size,
              textScaler: TextScaler.linear(size.width == 320 ? 1.6 : 1),
            ),
            child: Material(
              child: ReleaseDialog(
                key: ValueKey(size),
                version: notes['version'],
                highlights: highlights,
                saving: false,
                failed: false,
                onDismiss: () => dismissed++,
                onLater: () {},
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('What’s new'), findsOneWidget);
      final action = find.text('Got it');
      final location = tester.getCenter(action);
      expect(location.dy, lessThan(size.height));
      final last = find.text(highlights.last['title']);
      await tester.ensureVisible(last);
      await tester.pumpAndSettle();
      expect(tester.getCenter(last).dy, lessThan(location.dy));
      expect(tester.getCenter(action), location);
      await tester.tap(action);
      expect(tester.takeException(), isNull);
    }
    expect(dismissed, 3);
  });
}
