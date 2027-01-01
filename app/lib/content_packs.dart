import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart' show ValueNotifier;
import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:path_provider/path_provider.dart';

import 'api.dart';

// Fixed first-party, non-personal data only. Never load scripts, layouts,
// WebView assets or URLs from a catalog. A session uses a stable game snapshot.
class ContentPacks {
  ContentPacks(this.api, {this.cacheRoot, AssetBundle? bundle})
    : origin = api.origin,
      bundle = bundle ?? rootBundle;
  final LedgerApi api;
  final String origin;
  final Directory? cacheRoot;
  final AssetBundle bundle;
  static final _stores = Expando<ContentPacks>();
  static ContentPacks of(LedgerApi api) {
    final old = _stores[api];
    if (old != null && old.origin == api.origin) return old;
    return _stores[api] = ContentPacks(api);
  }

  static const paths = {
    'games': 'assets/hobbies/data.json',
    'notes': 'assets/updates/notes.json',
    'history': 'assets/updates/history.json',
  };
  static final _icon = RegExp(r'^icon-[a-z]{1,30}$');
  static final _hash = RegExp(r'^[0-9a-f]{64}$');
  final icons = ValueNotifier<Map<String, Uint8List>>({});
  final _bundledHashes = <String, String>{};
  Map<String, Uint8List> _files = {};
  late final Future<void> _loaded = _load();
  Future<void>? _checking;
  DateTime? _last;
  static String _digest(List<int> data) => sha256.convert(data).toString();

  Future<File> _cache() async {
    final dir = cacheRoot ?? await getApplicationCacheDirectory();
    return File(
      '${dir.path}/lifeos-packs-v1-${_digest(utf8.encode(origin))}.json',
    );
  }

  void _accept(Map<String, Uint8List> data) {
    _files = data;
    icons.value = {
      for (final e in data.entries)
        if (_icon.hasMatch(e.key)) e.key.substring(5): e.value,
    };
  }

  Future<void> _load() async {
    try {
      final f = await _cache();
      if (!await f.exists() || await f.length() > 6000000) return;
      final raw = jsonDecode(await f.readAsString()) as Json;
      final valid = <String, Uint8List>{};
      for (final e in raw.entries) {
        if (!paths.containsKey(e.key) && !_icon.hasMatch(e.key)) continue;
        final bytes = base64Decode(e.value['data']);
        // After a native upgrade, the new bundled asset supersedes overrides
        // saved against the previous one until the new catalog is checked.
        final path = paths[e.key] ?? 'assets/icons/${e.key.substring(5)}.png';
        final base = _digest(Uint8List.sublistView(await bundle.load(path)));
        if (base == e.value['base'] &&
            _digest(bytes) == e.value['sha256'] &&
            _valid(e.key, bytes)) {
          valid[e.key] = bytes;
          _bundledHashes[e.key] = base;
        }
      }
      _accept(valid);
    } catch (_) {
      /* An interrupted or cleared cache falls back to the app. */
    }
  }

  // Foreground refreshes do not block sign-in. A failed generation can
  // always be retried, and cannot replace the last complete one.
  Future<void> refresh() =>
      _checking ??= _refresh().whenComplete(() => _checking = null);
  Future<void> _refresh() async {
    await _loaded;
    final session = api.token;
    if (origin != api.origin ||
        session.isEmpty ||
        api.offlineStart ||
        (_last != null &&
            DateTime.now().difference(_last!) < const Duration(minutes: 30))) {
      return;
    }
    try {
      final catalog = jsonDecode(
        utf8.decode(await _fetch('catalog', session, 65536)),
      );
      if (catalog['schema'] != 1) return;
      final entries = catalog['packs'] as Json;
      if (!paths.keys.every(entries.containsKey) || entries.length > 64) return;
      final next = <String, Uint8List>{};
      var total = 0;
      for (final entry in entries.entries) {
        final id = entry.key;
        final path =
            paths[id] ??
            (_icon.hasMatch(id) ? 'assets/icons/${id.substring(5)}.png' : null);
        if (path == null) continue;
        final info = entry.value as Json;
        final digest = info['sha256'] as String;
        final size = info['bytes'] as int;
        if (!_hash.hasMatch(digest) || size < 1 || size > 1024 * 1024) return;
        if (!_bundledHashes.containsKey(id)) {
          try {
            _bundledHashes[id] = _digest(
              Uint8List.sublistView(await bundle.load(path)),
            );
          } catch (_) {
            continue;
          } // A newer server can know more icons.
        }
        if (info['source'] == _bundledHashes[id]) continue;
        total += size;
        if (total > 4000000) return;
        final cached = _files[id];
        if (cached != null && _digest(cached) == digest) {
          next[id] = cached;
          continue;
        }
        final b = await _fetch('$id?v=$digest', session, size);
        if (b.length != size || _digest(b) != digest || !_valid(id, b)) return;
        next[id] = b;
      }
      if (api.token != session || api.origin != origin) return;
      if (_files.length != next.length ||
          next.keys.any((k) => _files[k] != next[k])) {
        final f = await _cache();
        final tmp = File(
          '${f.path}.${DateTime.now().microsecondsSinceEpoch}.tmp',
        );
        try {
          await tmp.writeAsString(
            jsonEncode({
              for (final e in next.entries)
                e.key: {
                  'base': _bundledHashes[e.key],
                  'sha256': _digest(e.value),
                  'data': base64Encode(e.value),
                },
            }),
            flush: true,
          );
          await tmp.rename(f.path);
        } finally {
          if (await tmp.exists()) await tmp.delete();
        }
        _accept(next);
      }
      _last = DateTime.now();
    } catch (_) {
      /* Background refresh is optional. */
    }
  }

  Future<Uint8List> _fetch(String id, String session, int maxSize) async {
    final url = Uri.parse('$origin/api/v1/content/$id');
    if (url.scheme != 'https' ||
        url.origin != origin ||
        api.origin != origin ||
        api.token != session) {
      throw const FormatException();
    }
    final request = http.Request('GET', url)
      ..followRedirects = false
      ..headers.addAll({
        'Authorization': 'Bearer $session',
        'X-Client': windowsClient ? 'windows' : 'android',
        'X-Ledger': '1',
      });
    final result = await api.client
        .send(request)
        .timeout(const Duration(seconds: 8));
    final body = BytesBuilder(copy: false);
    await for (final b in result.stream.timeout(const Duration(seconds: 8))) {
      if (result.statusCode != 200 || body.length + b.length > maxSize) {
        throw const FormatException();
      }
      body.add(b);
    }
    if (result.statusCode != 200) throw const FormatException();
    return body.takeBytes();
  }

  static bool _note(dynamic n) =>
      n is Json &&
      n['version'] is String &&
      n['highlights'] is List &&
      (n['highlights'] as List).isNotEmpty &&
      (n['highlights'] as List).every(
        (v) =>
            v is Json &&
            v['title'] is String &&
            v['text'] is String &&
            v['icon'] is String,
      );

  static bool _valid(String id, Uint8List b) {
    if (_icon.hasMatch(id)) {
      if (b.length < 24 || base64Encode(b.sublist(0, 8)) != 'iVBORw0KGgo=') {
        return false;
      }
      final header = ByteData.sublistView(b);
      return header.getUint32(16) <= 1024 && header.getUint32(20) <= 1024;
    }
    final v = jsonDecode(utf8.decode(b));
    if (id == 'notes') return _note(v);
    if (id == 'history') return v is List && v.isNotEmpty && v.every(_note);
    if (id != 'games' || v is! Json) return false;
    final words = v['words'],
        atlas = v['atlasPractice'];
    return words is List &&
        words.isNotEmpty &&
        words.every((w) => w is String && RegExp(r'^[A-Z]+$').hasMatch(w)) &&
        atlas is Json &&
        atlas['land'] is String &&
        RegExp(r'^[MZ0-9., -]+$').hasMatch(atlas['land']) &&
        atlas['sites'] is List &&
        (atlas['sites'] as List).length >= 4 &&
        (atlas['sites'] as List).every(
          (s) =>
              s is Json &&
              s['name'] is String &&
              s['x'] is num &&
              s['y'] is num &&
              s['events'] is List &&
              (s['events'] as List).isNotEmpty,
        );
  }

  Future<Json> games() async {
    await _loaded;
    unawaited(refresh());
    final base = jsonDecode(await bundle.loadString(paths['games']!)) as Json;
    final b = _files['games'];
    if (b == null) return base;
    final data = jsonDecode(utf8.decode(b));
    return {
      ...base,
      for (final field in ['words', 'atlasPractice'])
        field: data[field],
    };
  }

  Future<Json> installed() async {
    await _loaded;
    final base = jsonDecode(await bundle.loadString(paths['notes']!)) as Json;
    final b = _files['notes'];
    if (b == null) return base;
    final data = jsonDecode(utf8.decode(b)) as Json;
    return data['version'] == base['version'] ? data : base;
  }

  Future<List<Json>> history() async {
    final first = await installed();
    final bytes = _files['history'];
    final list = jsonDecode(
      bytes != null
          ? utf8.decode(bytes)
          : await bundle.loadString(paths['history']!),
    ) as List;
    final ids = {first['version']};
    return [
      first,
      for (final row in list)
        if (ids.add(row['version'])) row as Json,
    ];
  }
}
