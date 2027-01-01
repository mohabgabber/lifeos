import 'dart:typed_data';

import 'package:lifeos/meal_image.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as img;

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test(
    'A portrait photo stays upright, bounded and free of camera metadata',
    () async {
      final original = img.Image(width: 1200, height: 2000);
      original.exif.imageIfd.make = 'Camera metadata';
      final prepared = await prepareMealPhoto(img.encodeJpg(original));
      final decoded = img.decodeJpg(prepared)!;
      expect(decoded.height, 1440);
      expect(decoded.width, 864);
      expect(decoded.exif.imageIfd.make, isNot('Camera metadata'));
      expect(prepared.length, lessThan(1024 * 1024));
    },
  );
  test('Small label images keep their original resolution', () async {
    final prepared = await prepareMealPhoto(
      img.encodePng(img.Image(width: 100, height: 60)),
    );
    expect(img.decodeJpg(prepared)!.width, 100);
    await expectLater(prepareMealPhoto(Uint8List(32)), throwsA(anything));
  });
}
