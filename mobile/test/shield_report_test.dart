import 'package:lifeos/main.dart' show shieldWeek;
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'Shield aggregates local days, transfer directions and disjoint ad lists',
    () {
      final today = DateTime(2026, 1, 2, 18);
      List<int> sample(int offset) => [
        DateTime(
              today.year,
              today.month,
              today.day + offset,
              2,
            ).millisecondsSinceEpoch ~/
            1000,
        17,
        3,
        10,
        5,
        2,
        1,
        2,
        0,
        367,
        1,
      ];
      final (dates, values) = shieldWeek(today, [
        sample(-7),
        sample(-6),
        sample(-1),
        sample(0),
        sample(0),
        sample(1),
      ]);
      expect(dates, hasLength(7));
      expect(dates.first, DateTime(2025, 12, 27));
      expect(values[1][3], 0);
      expect(values.last[0], 40);
      expect(values.last[3], 20);
      expect(values.last[4], 10);
      expect(values.last[5], 4);
      expect(values.last[7], 6);
      expect(values.fold<int>(0, (total, row) => total + row[9]), 4 * 367);
    },
  );
}
