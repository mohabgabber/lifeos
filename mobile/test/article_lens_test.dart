import 'package:lifeos/article_lens.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Reading guide selects the actual body in publisher order', () {
    const body =
        'Regional shipments recovered after the closure. The shipments arrived by river. Annual output was 76 percent higher.';
    final result = analyzeArticle(body);
    expect(result.terms.single.key, 'shipments');
    expect(
      result.passages.join(' '),
      'Regional shipments recovered after the closure. The shipments arrived by river.',
    );
    expect(result.figures.single, 'Annual output was 76 percent higher.');
    expect(analyzeArticle('').terms, isEmpty);
  });
}
