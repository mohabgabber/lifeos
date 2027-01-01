import 'package:lifeos/main.dart' show spotlightCommand;
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Commands preserve titles, interpret local digits and roll over the year',
    () {
      final now = DateTime(2026, 12, 31, 21);
      expect(spotlightCommand('مهمة دفع الفاتورة غدا', now), {
        'kind': 'Task',
        'title': 'دفع الفاتورة',
        'date': DateTime(2027, 1, 1, 9),
      });
      expect(spotlightCommand('تركيز ٢٥', now), {
        'kind': 'Focus',
        'minutes': 25,
      });
      for (final query in [
        'focus 4.5',
        'timer -3',
        'water NaN',
        'weight Infinity',
        'play',
        'focus 9999',
      ]) {
        expect(spotlightCommand(query, now), isNull);
      }
    },
  );
}
