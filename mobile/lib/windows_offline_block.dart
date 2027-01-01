import 'dart:convert';
import 'dart:isolate';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:pinenacl/x25519.dart' as nacl;

const offlineBlockOverhead = 24 + 16; // SecretBox nonce and authenticator.

Future<Uint8List> windowsOfflineBlock(
  String secret,
  String context,
  Uint8List data,
  bool seal,
) => Isolate.run(() {
  final key = Hmac(sha256, utf8.encode(secret)).convert(utf8.encode(context));
  final box = nacl.SecretBox(Uint8List.fromList(key.bytes));
  if (seal) return box.encrypt(data).asTypedList;
  // fromList caps the entire envelope at 1 MiB, including its 40-byte overhead.
  const n = nacl.EncryptedMessage.nonceLength;
  return box.decrypt(
    nacl.EncryptedMessage(
      nonce: Uint8List.sublistView(data, 0, n),
      cipherText: Uint8List.sublistView(data, n),
    ),
  );
});
