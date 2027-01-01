import 'package:lifeos/main.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Unknown ingredients never pass a reported allergy restriction', () {
    expect(avoidsSuggestedMeal({'name': 'Rice'}, 'milk allergy'), isTrue);
    final meal = <String, dynamic>{
      'name': 'Crisps',
      'meal': [
        <String, dynamic>{
          'name': 'Seasoning',
          'ingredientsText': 'Corn, salt, whey powder',
          'allergens': 'en:peanuts',
        },
      ],
    };
    expect(avoidsSuggestedMeal(meal, 'avoid milk'), isTrue);
    expect(avoidsSuggestedMeal(meal, 'فول سوداني'), isTrue);
    expect(avoidsSuggestedMeal(meal, 'avoid sesame'), isFalse);
    expect(avoidsSuggestedMeal(meal, ''), isFalse);
  });
  test('One browser snapshot keeps category boundaries and cannot double count a timer', () {
    final slices = dailyTimeline(
      [
        {
          'id': 'chrome',
          'start': 0,
          'end': 100,
          'activity': 'Learning',
          'rank': 2,
        },
        {
          'id': 'chrome',
          'start': 100,
          'end': 150,
          'activity': 'Work',
          'rank': 2,
        },
        {
          'id': 'timer',
          'start': 110,
          'end': 120,
          'activity': 'Focus',
          'rank': 4,
        },
      ],
      0,
      200,
    );
    expect(slices.map((e) => e['activity']), [
      'Learning',
      'Work',
      'Focus',
      'Work',
    ]);
    expect(slices.map((e) => e['end']), [100, 110, 120, 150]);
    expect(dailyGap(slices, 0, 200, 50), 150);
  });
}
