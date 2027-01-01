part of 'toolbox.dart';

const _localFiles = MethodChannel('lifeos/local-files');

String localCopyName(String name, bool open) {
  final clean = name
      .replaceAll(
        RegExp(r'[\x00-\x1F/\\":*?<>|\u202A-\u202E\u2066-\u2069]'),
        '_',
      )
      .trim();
  if (!open) {
    return '${clean.isEmpty ? 'file' : clean}.los';
  }
  if (!clean.toLowerCase().endsWith('.los')) {
    return 'opened-file';
  }
  final raw = clean.substring(0, clean.length - 4).trim();
  return raw.isEmpty || raw == '.' || raw == '..' ? 'opened-file' : raw;
}

extension _LocalTools on _Work {
  Widget localOptions() => ExpansionTile(
    leading: const Icon(Icons.phonelink_lock_outlined),
    title: const Text('Local files'),
    subtitle: const Text('Use this phone without uploading'),
    expandedCrossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text(
        'Choose a file or ZIP up to 10 MiB. Protected copies use the .los format. File names stay visible.',
        style: muted,
      ),
      button(
        'Calculate SHA-256',
        Icons.fingerprint,
        () => localFile('checksum'),
      ),
      button('Protect a copy', Icons.lock_outline, () => localFile('protect')),
      button('Open protected file', Icons.lock_open, () => localFile('open')),
    ],
  );

  Future<void> localFile(String action) async {
    final item = await pickFile(anyFile: true);
    if (item == null) {
      return;
    }
    Uint8List? output;
    try {
      if (!mounted || !active) {
        return;
      }
      if (action == 'checksum') {
        final checksum = await compute(_digest, item.bytes);
        if (!mounted || !active) {
          return;
        }
        await privateSheet(
          context,
          'SHA-256',
          (_) => [
            Text(item.name),
            Text(_size(item.bytes.length), style: muted),
            gap(),
            SelectableText(checksum),
          ],
          null,
        );
        return;
      }
      final open = action == 'open';
      if (!open && item.bytes.length > (10 << 20) - 49) {
        throw const ApiFailure(
          'Allow 49 bytes of space below 10 MiB for the protected copy.',
        );
      }
      final name = localCopyName(item.name, open);
      String passphrase = '';
      await privateSheet(
        context,
        open ? 'Open protected file' : 'Protect a copy',
        (_) => [
          Text(item.name),
          Text(_size(item.bytes.length), style: muted),
          gap(),
          Text(
            open
                ? 'Save a readable copy as $name. Anyone with access to it can read it.'
                : 'Save $name. Keep the passphrase safe. It cannot be recovered.',
            style: muted,
          ),
          gap(),
          TextFormField(
            decoration: const InputDecoration(labelText: 'Passphrase'),
            obscureText: true,
            enableSuggestions: false,
            autocorrect: false,
            onChanged: (v) => passphrase = v,
            validator: (v) =>
                (v ?? '').length < 12 ? 'Use at least 12 characters.' : null,
          ),
          if (!open) ...[
            gap(),
            TextFormField(
              decoration: const InputDecoration(
                labelText: 'Confirm passphrase',
              ),
              obscureText: true,
              enableSuggestions: false,
              autocorrect: false,
              validator: (v) =>
                  v == passphrase ? null : 'Passphrases do not match.',
            ),
          ],
        ],
        () async {
          if (!active) {
            return;
          }
          try {
            output = await _localFiles.invokeMethod<Uint8List>(action, {
              'bytes': item.bytes,
              'passphrase': passphrase,
            });
          } on PlatformException catch (e) {
            throw ApiFailure(e.message ?? 'Could not process this file.');
          }
        },
      );
      passphrase = '';
      if (!active || output == null) {
        return;
      }
      await device.invokeMethod<bool>('save', {
        'name': name,
        'type': 'application/octet-stream',
        'bytes': output,
      });
    } finally {
      item.bytes.fillRange(0, item.bytes.length, 0);
      output?.fillRange(0, output!.length, 0);
    }
  }
}

String _digest(Uint8List bytes) => sha256.convert(bytes).toString();

Uint8List _edgeCutout((Uint8List, int, int) input) {
  final (data, width, tolerance) = input;
  final n = data.length ~/ 4, r = data[0], g = data[1], b = data[2];
  final queue = Uint32List(n), seen = Uint8List(n);
  int head = 0, end = 0;
  void visit(int i) {
    if (i < 0 || i >= n || seen[i] == 1) return;
    seen[i] = 1;
    final k = i * 4;
    if ((data[k] - r).abs() > tolerance ||
        (data[k + 1] - g).abs() > tolerance ||
        (data[k + 2] - b).abs() > tolerance) {
      return;
    }
    queue[end++] = i;
    data[k] = data[k + 1] = data[k + 2] = data[k + 3] = 0;
  }

  for (int x = 0; x < width; x++) {
    visit(x);
    visit(n - width + x);
  }
  for (int i = 0; i < n; i += width) {
    visit(i);
    visit(i + width - 1);
  }
  while (head < end) {
    final i = queue[head++];
    visit(i - width);
    visit(i + width);
    if (i % width > 0) visit(i - 1);
    if ((i + 1) % width > 0) visit(i + 1);
  }
  return data;
}

extension _LocalCutout on _Work {
  Future<void> localCutout() async {
    final item = await pickFile(anyFile: true);
    if (item == null || !active) return;
    if (!RegExp(
          r'\.(jpe?g|png|webp)$',
          caseSensitive: false,
        ).hasMatch(item.name) ||
        item.bytes.length > 24 * 1024 * 1024) {
      throw const ApiFailure('Choose a JPEG, PNG or WebP image up to 24 MiB.');
    }
    final encoded = await ui.ImmutableBuffer.fromUint8List(item.bytes);
    ui.ImageDescriptor? original, cleared;
    ui.ImmutableBuffer? pixels;
    ui.Codec? codec, result;
    ui.Image? image, transparent;
    try {
      original = await ui.ImageDescriptor.encoded(encoded);
      final width = original.width, height = original.height;
      if (width * height > 12000000) {
        throw const ApiFailure(
          'Choose an image under 12 megapixels for on-device processing.',
        );
      }
      codec = await original.instantiateCodec();
      image = (await codec.getNextFrame()).image;
      final raw = await image.toByteData(format: ui.ImageByteFormat.rawRgba);
      if (raw == null || !active) return;
      final bytes = await compute(_edgeCutout, (
        raw.buffer.asUint8List(raw.offsetInBytes, raw.lengthInBytes),
        width,
        localTolerance.round(),
      ));
      pixels = await ui.ImmutableBuffer.fromUint8List(bytes);
      cleared = ui.ImageDescriptor.raw(
        pixels,
        width: width,
        height: height,
        pixelFormat: ui.PixelFormat.rgba8888,
      );
      result = await cleared.instantiateCodec();
      transparent = (await result.getNextFrame()).image;
      final out = await transparent.toByteData(format: ui.ImageByteFormat.png);
      if (out != null && active) {
        await _saveToolbox(
          fileName: 'cutout.png',
          bytes: out.buffer.asUint8List(),
        );
      }
    } finally {
      transparent?.dispose();
      result?.dispose();
      cleared?.dispose();
      pixels?.dispose();
      image?.dispose();
      codec?.dispose();
      original?.dispose();
      encoded.dispose();
    }
  }
}
