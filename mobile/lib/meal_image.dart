import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart' show compute;
import 'package:image/image.dart' as img;

Future<Uint8List> cropGymLabel(
  Uint8List jpeg,
  double x,
  double y,
  double right,
  double bottom,
) => compute(_cropGymLabel, (jpeg, x, y, right, bottom));
Uint8List _cropGymLabel((Uint8List, double, double, double, double) input) {
  final image = img.decodeJpg(input.$1);
  if (image == null) throw const FormatException('Choose a different image.');
  final x = (image.width * input.$2).floor(),
      y = (image.height * input.$3).floor();
  return img.encodeJpg(
    img.copyCrop(
      image,
      x: x,
      y: y,
      width: (image.width * input.$4).ceil() - x,
      height: (image.height * input.$5).ceil() - y,
    ),
    quality: 90,
  );
}

Uint8List _compress(({Uint8List bytes, int width, int height}) pixels) {
  final image = img.Image.fromBytes(
    width: pixels.width,
    height: pixels.height,
    bytes: pixels.bytes.buffer,
    bytesOffset: pixels.bytes.offsetInBytes,
    numChannels: 4,
    order: img.ChannelOrder.rgba,
  );
  return img.encodeJpg(image, quality: 85);
}

// Re-encode only the visible pixels. Keep the original available to the
// editor for a retry, without sending camera metadata or full-size photos.
Future<Uint8List> prepareMealPhoto(
  Uint8List bytes, {
  int maxSide = 1440,
}) async {
  final buffer = await ui.ImmutableBuffer.fromUint8List(bytes);
  ui.ImageDescriptor? descriptor;
  ui.Codec? codec;
  ui.Image? frame;
  try {
    descriptor = await ui.ImageDescriptor.encoded(buffer);
    final w = descriptor.width, h = descriptor.height;
    if (w * h > 64000000) {
      throw const FormatException('Choose a smaller photo.');
    }
    codec = await descriptor.instantiateCodec(
      targetWidth: w >= h && w > maxSide ? maxSide : null,
      targetHeight: h > w && h > maxSide ? maxSide : null,
    );
    frame = (await codec.getNextFrame()).image;
    final pixels = await frame.toByteData(format: ui.ImageByteFormat.rawRgba);
    if (pixels == null) throw const FormatException('Choose a JPEG or PNG.');
    return await compute(_compress, (
      bytes: pixels.buffer.asUint8List(
        pixels.offsetInBytes,
        pixels.lengthInBytes,
      ),
      width: frame.width,
      height: frame.height,
    ));
  } finally {
    frame?.dispose();
    codec?.dispose();
    descriptor?.dispose();
    buffer.dispose();
  }
}
