import 'package:lifeos/home_weather.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('The selected city determines the greeting and DST-aware clock', () {
    final before = skyTime(DateTime.utc(2025, 3, 9, 6, 59), 'America/New_York');
    final after = skyTime(DateTime.utc(2025, 3, 9, 7), 'America/New_York');
    expect(before.hour, 1);
    expect(after.hour, 3);
    final tokyo = skyTime(DateTime.utc(2025, 3, 9, 22, 12), 'Asia/Tokyo');
    expect(tokyo.day, 10);
    expect(skyGreeting(tokyo.hour), 'Good morning');
    expect(skyGreeting(22), 'Good night');
  });

  test('Weather codes distinguish rain, snow and thunder', () {
    expect(skyCondition(61, true).$1, 'Rain');
    expect(skyCondition(86, false).$1, 'Snow');
    expect(skyCondition(95, false).$1, 'Thunderstorms');
  });
}
