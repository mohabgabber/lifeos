part of 'api.dart';

class DiscoverySync {
  DiscoverySync(this.api);
  final LedgerApi api;
  static const apps = {
    'music',
    'cinema',
    'projects',
    'learning',
    'daily',
    'finance',
  };
  final _worker = DiscoveryWorker();
  final _ready = <String, int>{}, _retry = <String, int>{};
  final _pending = <String>{};
  final changes = ValueNotifier<int>(0);
  Timer? _next;
  Timer? _probeTimeout;
  Completer<bool>? _probe;
  void _endProbe([bool allowed = false]) {
    _probeTimeout?.cancel();
    _probeTimeout = null;
    final waiting = _probe;
    _probe = null;
    if (waiting != null && !waiting.isCompleted) waiting.complete(allowed);
  }

  bool _busy = false, _visible = true, _started = false;
  int _epoch = 0;
  int get now => DateTime.now().millisecondsSinceEpoch;
  String get _prefix =>
      'catalog.1.${sha256.convert(utf8.encode('${api.origin}/${api.token}'))}';
  bool get _active => _visible && api.token.isNotEmpty && !api.obscured.value;
  bool get _idle =>
      _active &&
      api._pendingReads.isEmpty &&
      api.musicStrip.value?.playing != true &&
      api.cinemaStrip.value?.playing != true &&
      api.audioStrip.value?.playing != true &&
      api.transfers._limitedUntil < now &&
      !api.transfers.local.any((j) => j.live && j.state != 'paused');

  void visit(String route) {
    if (api.token.isEmpty) return;
    _started = true;
    final app = route == 'home' ? 'finance' : route;
    if (apps.contains(app)) _retry.remove(app);
    if (_ready.isEmpty && _restoring == null && _active) {
      unawaited((_restoring = _warm()).catchError((_) {}));
    }
    _schedule();
  }

  void suspend(bool value) {
    _visible = !value;
    if (value) {
      _endProbe();
      _next?.cancel();
      _next = null;
      _ahead = null;
    } else {
      _schedule();
    }
  }

  void clear({bool erase = false}) {
    _epoch++;
    _started = false;
    _endProbe();
    _ahead = null;
    _reads.clear();
    _worker.close();
    _next?.cancel();
    _next = null;
    _ready.clear();
    _retry.clear();
    _pending.clear();
    _restoring = null;
    if (erase && api.token.isNotEmpty) {
      for (final app in apps) {
        unawaited(_erase('$_prefix.$app'));
      }
    }
  }

  Future<void> _erase(String key) => api.exclusiveSessionStore(() async {
    try {
      final raw = await LedgerApi.storage.read(key: key);
      await LedgerApi.storage.delete(key: key);
      if (raw != null) {
        for (final h in (jsonDecode(raw)['pages'] as Map).values) {
          await LedgerApi.storage.delete(key: '$key.$h');
        }
      }
    } catch (_) {
      /* A locked store cannot serve an index. */
    }
  });
  void invalidate(String app, {bool revoke = false}) {
    _ahead = null;
    if (!apps.contains(app) || api.token.isEmpty) return;
    _epoch++;
    _ready.remove(app);
    _retry.remove(app);
    _reads.removeWhere((path, _) => path.startsWith('v1/$app/'));
    _pending.add(app);
    final key = '$_prefix.$app';
    if (revoke) {
      unawaited(_erase(key));
    } else {
      unawaited(
        api
            .exclusiveSessionStore(() async {
              final raw = await LedgerApi.storage.read(key: key);
              if (raw == null) return;
              final manifest = jsonDecode(raw) as Json;
              manifest['until'] = 0;
              await LedgerApi.storage.write(
                key: key,
                value: jsonEncode(manifest),
              );
            })
            .catchError((_) {}),
      );
    }
    scheduleMicrotask(() {
      changes.value++;
    });
    _schedule();
  }

  void _schedule([int ms = 2800]) {
    if (!Platform.isAndroid && !Platform.isWindows) return;
    if (!_started || !_active || _next != null || _busy) return;
    _next = Timer(Duration(milliseconds: ms), () {
      _next = null;
      unawaited(_cycle());
    });
  }

  Future<bool> _canWork() async {
    if (!_started || !_idle) return false;
    final epoch = _epoch;
    final probe = _probe = Completer<bool>();
    // The owner can close while an OS network or battery query is pending.
    // Release that wait on suspend and ignore late replies from old views.
    bool current() =>
        _started && identical(probe, _probe) && _idle && _epoch == epoch;
    _probeTimeout = Timer(const Duration(seconds: 2), _endProbe);
    unawaited(() async {
      try {
        if (await lowPower() || !current()) return;
        final channel = Platform.isWindows
            ? const MethodChannel('lifeos/window')
            : device;
        if (await channel.invokeMethod<bool>('allowSpeculation') != true ||
            !current()) {
          return;
        }
        final networks = await api.transfers._networks();
        if (current()) {
          _endProbe(
            !api.transfers._metered &&
                networks.any(
                  (n) =>
                      n == ConnectivityResult.wifi ||
                      n == ConnectivityResult.ethernet,
                ),
          );
        }
      } catch (_) {
        // A missing native provider cannot authorize speculative downloads.
      } finally {
        if (identical(probe, _probe)) _endProbe();
      }
    }());
    return await probe.future && _started && _idle && epoch == _epoch;
  }

  // Replay at most one previously successful public list shape. Never replay
  // mutations, free text, personal record lookups or private library requests.
  final _reads = <String, String>{};
  (String, String, int, Uint8List?)? _ahead;
  int _attempt = 0;
  void remember(String path, Json? body) {
    if (body == null ||
        !const {
          'v1/music/library',
          'v1/projects/list',
          'v1/learning/list',
          'v1/daily/snapshot',
          'v1/health/snapshot',
        }.contains(path)) {
      return;
    }
    if (body.keys.any(
          (k) => !const {
            'day',
            'zone',
            'days',
            'cursor',
            'quick',
            'catalog',
            'known',
            'ids',
          }.contains(k),
        ) ||
        (body['cursor'] ?? '') != '' ||
        jsonEncode(body).length > 2048) {
      return;
    }
    _reads.remove(path);
    _reads[path] = jsonEncode(body);
  }

  Future<void> _speculate() async {
    if (now < _attempt || _reads.isEmpty) return;
    final paths = _reads.keys.where(
      (p) => (_ready[p.split('/')[1]] ?? 0) > now + 15000,
    );
    if (paths.isEmpty) return;
    final path = paths.last, body = _reads[path]!;
    _attempt = now + 90000;
    final stamp = _epoch, revision = api.accessRevision;
    if (api._sampler.nextInt(4) == 0) {
      api.observe('shell', 'baseline', 0);
      _ahead = (path, body, now, null);
      return;
    }
    api.observe('shell', 'speculate', 0);
    final req = http.Request('POST', Uri.parse('${api.origin}/api/$path'));
    req.headers['Content-Type'] = 'application/json';
    req.headers['X-LifeOS-Client'] = windowsClient ? 'Windows' : 'Android';
    req.bodyBytes = utf8.encode(body);
    final reply = await api._send(req, timeout: const Duration(seconds: 6));
    if (stamp == _epoch &&
        revision == api.accessRevision &&
        _idle &&
        reply.bodyBytes.length <= 1048576) {
      _ahead = (path, body, now, reply.bodyBytes);
    }
  }

  Uint8List? take(String path, Json? body) {
    final data = _ahead;
    if (data == null || data.$1 != path) return null;
    _ahead = null;
    if (!_active ||
        data.$2 != jsonEncode(body) ||
        now - data.$3 >= 12000 ||
        (_ready[path.split('/')[1]] ?? 0) <= now) {
      return null;
    }
    api.observe('shell', data.$4 == null ? 'baselineUse' : 'reuse', 0);
    return data.$4;
  }

  Future<void> _cycle() async {
    if (_busy || !_active) return;
    _busy = true;
    var delay = 8000;
    try {
      final app = [..._pending, ...apps]
          .where(
            (a) =>
                (_retry[a] ?? 0) < now &&
                (_pending.contains(a) || (_ready[a] ?? 0) < now + 300000),
          )
          .firstOrNull;
      final speculate =
          now >= _attempt &&
          _reads.keys.any(
            (path) => (_ready[path.split('/')[1]] ?? 0) > now + 15000,
          );
      if (app == null && !speculate) {
        delay = 45000;
        return;
      }
      if (!await _canWork()) return;
      if (speculate) await _speculate();
      if (app == null || !_idle) {
        delay = app == null ? 45000 : 8000;
        return;
      }
      _retry[app] = now + 30000;
      await _sync(app);
      delay = 1500;
    } catch (_) {
      delay = 10000;
    } finally {
      _busy = false;
      _schedule(delay);
    }
  }

  Future<void> _sync(String app) async {
    final key = '$_prefix.$app', epoch = _epoch;
    bool valid() => epoch == _epoch && _active && key == '$_prefix.$app';
    final raw = await LedgerApi.storage.read(key: key);
    Json old = {};
    if (raw != null) {
      try {
        old = jsonDecode(raw)['pages'] as Json;
      } catch (_) {
        await _erase(key);
      }
    }
    final fresh = <String, String>{};
    var expiry = now + 900000;
    var cursor = '', total = 0;
    while (valid() && _idle && !fresh.containsKey(cursor)) {
      final previous = old[cursor];
      String? encoded = previous == null
          ? null
          : await LedgerApi.storage.read(key: '$key.$previous');
      if (!valid()) return;
      final result = await api.post('v1/library-desk', {
        'mode': 'index',
        'app': app,
        'id': cursor,
        'query': encoded == null ? '' : previous,
      });
      if (!valid()) return;
      if (result['denied'] == true) {
        if (_ready.containsKey(app) || raw != null) {
          invalidate(app, revoke: true);
        }
        _pending.remove(app);
        _retry[app] = now + 300000;
        return;
      }
      expiry = min(expiry, result['expires'] as int);
      if (expiry <= now) return;
      final hash = result['revision'] as String;
      if (result['rows'] != null) {
        encoded = await compute(jsonEncode, result['rows']);
      }
      if (encoded == null || !valid()) return;
      total += encoded.length;
      if (total > 16000000 || fresh.length >= 512) return;
      if (result['rows'] != null) {
        // Journal the new page before writing it. An interrupted refresh is
        // ineligible for offline replay and can be swept on the next commit.
        await api.exclusiveSessionStore(() async {
          if (!valid()) return;
          old['pending.$hash'] = hash;
          await LedgerApi.storage.write(
            key: key,
            value: jsonEncode({'pages': old, 'until': 0}),
          );
          if (valid()) {
            await LedgerApi.storage.write(key: '$key.$hash', value: encoded);
          }
        });
      }
      fresh[cursor] = hash;
      cursor = result['next'] as String;
      if (cursor.isEmpty) break;
      await Future<void>.delayed(const Duration(milliseconds: 120));
    }
    if (!valid() || cursor.isNotEmpty || fresh.isEmpty) return;
    final until = expiry;
    await api.exclusiveSessionStore(() async {
      if (!valid()) return;
      for (final h in old.values.toSet().difference(fresh.values.toSet())) {
        await LedgerApi.storage.delete(key: '$key.$h');
      }
      if (valid()) {
        await LedgerApi.storage.write(
          key: key,
          value: jsonEncode({'pages': fresh, 'until': until}),
        );
      }
    });
    if (!valid()) return;
    _pending.remove(app);
    if (_ready.containsKey(app) && jsonEncode(old) == jsonEncode(fresh)) {
      _ready[app] = until;
    } else {
      _ready.remove(app);
      await _restore(app);
    }
  }

  Future<void> _restore(String app) async {
    final key = '$_prefix.$app', epoch = _epoch;
    bool valid() =>
        epoch == _epoch &&
        _active &&
        key == '$_prefix.$app' &&
        !_pending.contains(app);
    final raw = await LedgerApi.storage.read(key: key);
    if (raw == null || !valid()) return;
    final manifest = jsonDecode(raw);
    final until = manifest['until'] as int;
    if (until <= now || until - now > 900000) return;
    await _worker.run(['forget', app]);
    for (final h in (manifest['pages'] as Map).values) {
      final encoded = await LedgerApi.storage.read(key: '$key.$h');
      if (!valid() ||
          encoded == null ||
          await _worker.run(['put', '$app/$h', encoded]) != true) {
        return;
      }
    }
    if (valid()) _ready[app] = until;
  }

  Future<void>? _restoring;
  Future<void> _warm() async {
    try {
      await Future.wait(
        apps
            .where((a) => !_pending.contains(a) && !_ready.containsKey(a))
            .map(_restore),
      );
    } finally {
      _restoring = null;
    }
  }

  Future<List<Json>> find(String query) async {
    final epoch = _epoch, access = api.accessRevision;
    try {
      if (!_active) return [];
      if (_ready.isEmpty) await (_restoring ??= _warm());
      if (!_active || epoch != _epoch || api.accessRevision != access) {
        return [];
      }
      final allowed = _ready.keys
          .where((a) => _ready[a]! > now + 50000)
          .toList();
      if (allowed.isEmpty) return [];
      final result = await _worker.run(['find', query, allowed]);
      if (!_active || epoch != _epoch || api.accessRevision != access) {
        return [];
      }
      return (result as List)
          .whereType<Json>()
          .where((x) => _ready.containsKey(x['app']))
          .toList();
    } catch (_) {
      return [];
    }
  }
}
