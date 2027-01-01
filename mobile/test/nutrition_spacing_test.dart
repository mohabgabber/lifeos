import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  for (final width in [320.0, 390.0, 960.0]) {
    testWidgets('Nutrition summary separates totals and actions at $width', (
      tester,
    ) async {
      tester.view.physicalSize = Size(width, 1200);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final added = <String>[];
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              padding: const EdgeInsets.all(16),
              child: NutritionSummary(const {
                'kcal': 2000,
                'protein': 90,
                'fat': 35,
              }, added.add),
            ),
          ),
        ),
      );
      expect(tester.takeException(), isNull);
      final meal = tester.getRect(find.widgetWithText(FilledButton, 'Meal'));
      final recipe = tester.getRect(
        find.widgetWithText(OutlinedButton, 'Recipe'),
      );
      expect(
        meal.top - tester.getBottomLeft(find.text('35 g')).dy,
        greaterThanOrEqualTo(18),
      );
      expect(recipe.left - meal.right, greaterThanOrEqualTo(11));
      for (final label in ['Meal', 'Recipe', 'Water', 'Coffee']) {
        await tester.tap(find.text(label));
        await tester.pump();
      }
      expect(added, ['meal', 'recipe', 'water', 'coffee']);
    });
  }
}
