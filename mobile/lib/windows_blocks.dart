import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart' show sha256;
import 'package:pinenacl/ed25519.dart' as ed;

import 'windows_hash.dart';

// v1. Content-defined boundaries let a shifted installer reuse the same
// unchanged payloads even when the length of an earlier component changes.
// At 700 MiB the minimum block size keeps the entire map below 54 KiB.
const _minBytes = 640 * 1024;
const _maxBytes = 2 * 1024 * 1024;
const _recordBytes = 4 + 32;
const _maxSize = 700 * 1024 * 1024;
const windowsReleaseKey = 'S1olxPOyCI3bgQ_aX62o4yryu88XpJXTRCWGz2pYRv8=';

class SetupBlock {
  final int start;
  final int length;
  final String hash;
  int get end => start + length;
  const SetupBlock(this.start, this.length, this.hash);
}

final _gear = Uint32List.fromList(
  List.generate(256, (i) {
    var n = i + 1;
    n = ((n ^ (n >> 16)) * 0x45d9f3b) & 0xffffffff;
    n = ((n ^ (n >> 16)) * 0x45d9f3b) & 0xffffffff;
    return n ^ (n >> 16);
  }),
);

// Both publisher and client run this code. Never load an installer into RAM.
Future<List<SetupBlock>> indexSetup(File source) async {
  final blocks = <SetupBlock>[];
  final data = Uint8List(_maxBytes);
  var used = 0;
  var start = 0;
  var gear = 0;
  void finish() {
    final bytes = Uint8List.sublistView(data, 0, used);
    blocks.add(SetupBlock(start, used, setupBlockHash(bytes)));
    start += used;
    used = gear = 0;
  }

  await for (final chunk in source.openRead()) {
    if (start + used + chunk.length > _maxSize) {
      throw const FormatException('Installer too large');
    }
    for (var i = 0; i < chunk.length; i++) {
      final b = chunk[i];
      data[used++] = b;
      if (used < _minBytes - 32) continue;
      gear = ((gear << 1) + _gear[b]) & 0xffffffff;
      if (used >= _minBytes && ((gear & 0x7ffff) == 0 || used == _maxBytes)) {
        finish();
      }
    }
  }
  if (used > 0) finish();
  return blocks;
}

String encodeSetupMap(List<SetupBlock> blocks) {
  final data = ByteData(blocks.length * _recordBytes);
  for (var i = 0; i < blocks.length; i++) {
    final offset = _recordBytes * i;
    final block = blocks[i];
    data.setUint32(offset, block.length);
    for (var j = 0; j < 32; j++) {
      data.setUint8(
        offset + 4 + j,
        int.parse(block.hash.substring(j * 2, j * 2 + 2), radix: 16),
      );
    }
  }
  return base64Encode(data.buffer.asUint8List());
}

List<SetupBlock> decodeSetupMap(String encoded, int size) {
  if (size < 1 || size > _maxSize || encoded.length > 54 * 1024) {
    throw const FormatException('Unexpected installer index size');
  }
  final bytes = base64Decode(encoded);
  if (bytes.length % _recordBytes != 0) {
    throw const FormatException('Truncated installer index');
  }
  final data = ByteData.sublistView(bytes);
  final blocks = <SetupBlock>[];
  var start = 0;
  for (var i = 0; i < bytes.length; i += _recordBytes) {
    final len = data.getUint32(i);
    if (len == 0 ||
        len > _maxBytes ||
        start + len > size ||
        (len < _minBytes && start + len != size)) {
      throw const FormatException('Invalid installer block length');
    }
    final hash = bytes
        .sublist(i + 4, i + _recordBytes)
        .map((b) => b.toRadixString(16).padLeft(2, '0'))
        .join();
    blocks.add(SetupBlock(start, len, hash));
    start += len;
  }
  if (start != size) throw const FormatException('Incomplete installer index');
  return blocks;
}

// An independent signature binds the map to the verified full installer.
// Old releases and malformed optional maps automatically use full setup.
List<SetupBlock>? verifiedSetupMap(Map<String, dynamic> manifest) {
  try {
    final String encoded = manifest['blocksV1'];
    if (encoded.length > 54 * 1024) return null;
    final digest = sha256.convert(utf8.encode(encoded));
    final signed = 'LifeOS-Blocks-v1\n${manifest['sha256']}\n$digest';
    final sig = ed.Signature(base64Decode(manifest['blocksSignature']));
    if (!ed.VerifyKey(base64Url.decode(windowsReleaseKey))
        .verify(signature: sig, message: utf8.encode(signed))) {
      return null;
    }
    return decodeSetupMap(encoded, manifest['sizeBytes']);
  } catch (_) {
    return null;
  }
}
