import 'package:flutter_test/flutter_test.dart';
import 'package:lifeos/speech_english.dart';

void main() {
  test('Read times by context and speak course numbers in English', () {
    expect(prepareSpeech('00:00 / 12:00'), 'midnight / noon');
    expect(prepareSpeech('00:00', playback: true), 'the beginning');
    expect(
      prepareSpeech('14:30 / 08:05'),
      'two thirty in the afternoon / eight oh five in the morning',
    );
    expect(
      prepareSpeech('29/12/2026'),
      'the twenty-ninth of December twenty twenty-six',
    );
    expect(
      prepareSpeech(r'$1,250.50'),
      'one thousand two hundred and fifty dollars and fifty cents',
    );
    expect(
      prepareSpeech('7.25% / 1h 35m'),
      'seven point two five percent / one hour and thirty-five minutes',
    );
    expect(
      prepareSpeech('12,450 steps / 10–15 minutes'),
      'twelve thousand four hundred and fifty steps / ten to fifteen minutes',
    );
    expect(
      prepareSpeech('Q3 2026 / 150 bps'),
      'the third quarter of twenty twenty-six / one hundred and fifty basis points',
    );
    expect(prepareSpeech('x² + y²'), 'x squared plus y squared');
  });
}
