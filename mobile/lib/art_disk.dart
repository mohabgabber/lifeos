import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:cryptography/cryptography.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';

import 'package:flutter/widgets.dart';

/// Bytes are read only after the caller has resolved a visible item in the
/// current account and shelf. No source URLs, titles or credentials on disk.
class ArtDisk {
  static final _cipher = AesGcm.with256bits();
  static final _running = <String, Future<Uint8List>>{};
  static Future<SecretKey>? _secret;
  static Future<Directory>? _root;
  static DateTime? _swept;
  @visibleForTesting
  static void resetForTest(Directory? root) {
    _secret = null;
    _root = root == null ? null : Future.value(root);
    _swept = DateTime.now();
  }

  static Future<SecretKey> _unlock() async {
    const slot = 'lifeos.image-key.v1';
    final stored = await LedgerApi.storage.read(key: slot);
    if (stored != null) return SecretKey(base64Decode(stored));
    final key = await _cipher.newSecretKey();
    await LedgerApi.storage.write(
      key: slot,
      value: base64Encode(await key.extractBytes()),
    );
    return key;
  }

  static Future<Directory> _folder() async {
    final root = await getApplicationCacheDirectory();
    return Directory('${root.path}/lifeos-art-v1').create(recursive: true);
  }

  static Future<void> allocate(int mb) async {
    if (![32, 64, 128, 256, 512, 1024].contains(mb)) return;
    await LedgerApi.storage.write(key: 'art.budget', value: '$mb');
    await _trim(await (_root ??= _folder()));
  }

  static Future<int> cacheSpace({bool clear = false}) async {
    final root = await (_root ??= _folder());
    int total = 0;
    await for (final item in root.list(followLinks: false)) {
      if (item is! File || !item.path.endsWith('.bin')) continue;
      try {
        if (clear) {
          await item.delete();
        } else {
          total += await item.length();
        }
      } on FileSystemException {
        continue;
      }
    }
    return total;
  }

  static Future<void> _trim(Directory root) async {
    try {
      final list = <(File, FileStat)>[];
      int size = 0;
      final mb =
          int.tryParse(await LedgerApi.storage.read(key: 'art.budget') ?? '') ??
          256;
      await for (final item in root.list(followLinks: false)) {
        if (item is! File || !item.path.endsWith('.bin')) continue;
        final stat = await item.stat();
        size += stat.size;
        list.add((item, stat));
      }
      list.sort((a, b) => a.$2.modified.compareTo(b.$2.modified));
      for (final (file, stat) in list) {
        if (size <= mb * 1024 * 1024) break;
        await file.delete();
        size -= stat.size;
      }
    } catch (_) {
      /* Cache directories may be reclaimed by the OS. */
    }
  }

  static Future<Uint8List> read(
    LedgerApi api,
    String id,
    Future<Uint8List> Function() fetch,
  ) {
    final token = api.token;
    if (token.isEmpty) return fetch();
    final key = sha256
        .convert(utf8.encode('${api.origin}/$token/$id'))
        .toString();
    return _running.putIfAbsent(
      key,
      () => _read(key, fetch).whenComplete(() {
        _running.remove(key);
      }),
    );
  }

  static Future<Uint8List> _read(
    String id,
    Future<Uint8List> Function() fetch,
  ) async {
    late final Directory root;
    late final SecretKey key;
    try {
      root = await (_root ??= _folder());
      key = await (_secret ??= _unlock());
    } catch (_) {
      _secret = null;
      _root = null;
      return fetch();
    }
    final file = File('${root.path}/$id.bin');
    final aad = utf8.encode(id);
    try {
      if (await file.exists()) {
        final raw = await file.readAsBytes();
        final box = SecretBox.fromConcatenation(
          raw,
          nonceLength: 12,
          macLength: 16,
        );
        return Uint8List.fromList(
          await _cipher.decrypt(box, secretKey: key, aad: aad),
        );
      }
    } catch (_) {
      /* Corrupt or stale device keys become a normal cache miss. */
    }
    final bytes = await fetch();
    if (bytes.length <= 2 || bytes.length > 8 * 1024 * 1024) return bytes;
    try {
      final box = await _cipher.encrypt(bytes, secretKey: key, aad: aad);
      final part = File('${file.path}.part');
      await part.writeAsBytes(box.concatenation());
      await part.rename(file.path);
      final now = DateTime.now();
      if (_swept == null || now.difference(_swept!).inMinutes >= 5) {
        _swept = now;
        unawaited(_trim(root));
      }
    } catch (_) {
      _root = null;
    }
    return bytes;
  }
}

// Keep a single read alive while a cover is mounted (e.g. player ticks).
class ArtView extends StatefulWidget {
  final LedgerApi api;
  final String id;
  final Future<Uint8List> Function() fetch;
  final AsyncWidgetBuilder<Uint8List> builder;
  const ArtView({
    super.key,
    required this.api,
    required this.id,
    required this.fetch,
    required this.builder,
  });
  @override
  State<ArtView> createState() => _ArtViewState();
}

class _ArtViewState extends State<ArtView> {
  late String scope;
  late Future<Uint8List> bytes;
  void read() {
    scope = widget.api.token;
    bytes = ArtDisk.read(widget.api, widget.id, widget.fetch);
  }

  @override
  void initState() {
    super.initState();
    read();
  }

  @override
  void didUpdateWidget(ArtView old) {
    super.didUpdateWidget(old);
    if (old.api != widget.api ||
        old.id != widget.id ||
        scope != widget.api.token) {
      read();
    }
  }

  @override
  Widget build(BuildContext context) => FutureBuilder<Uint8List>(
    key: ObjectKey(bytes),
    future: bytes,
    builder: widget.builder,
  );
}
