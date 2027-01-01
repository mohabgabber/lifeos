part of 'api.dart';

/// Probe only the start already requested by the decoder. A non-faststart
/// MP4 commonly stores its index immediately after the media-data box.
/// An ID3v2 header can similarly span the entire first audio block. Never
/// speculate beyond the known file or trust a malformed box length.
int? playbackMetadataBlock(Uint8List prefix, int total) {
  const block = 1048576;
  if (prefix.length < 10 || total <= block) {
    return null;
  }
  bool atom(int at, String name) {
    if (at < 0 || at + name.length > prefix.length) {
      return false;
    }
    for (var i = 0; i < name.length; i++) {
      if (prefix[at + i] != name.codeUnitAt(i)) {
        return false;
      }
    }
    return true;
  }

  if (atom(0, 'ID3') && prefix[3] >= 2 && prefix[3] <= 4) {
    var size = 0;
    for (var i = 6; i < 10; i++) {
      if (prefix[i] >= 128) {
        return null;
      }
      size = size * 128 + prefix[i];
    }
    final start = size + 10;
    if (start >= block && start < total) {
      return start ~/ block * block;
    }
    return null;
  }
  if (!atom(4, 'ftyp')) {
    return null;
  }
  int word(int at) =>
      (prefix[at] << 24) |
      (prefix[at + 1] << 16) |
      (prefix[at + 2] << 8) |
      prefix[at + 3];
  var at = 0;
  for (var boxes = 0; boxes < 64 && at + 8 <= prefix.length; boxes++) {
    var length = word(at);
    if (length == 1) {
      if (at + 16 > prefix.length || word(at + 8) > total ~/ 4294967296) {
        return null;
      }
      length = word(at + 8) * 4294967296 + word(at + 12);
      if (length < 16) {
        return null;
      }
    }
    if (length < 8 || length > total - at || atom(at + 4, 'moov')) {
      return null;
    }
    final end = at + length;
    if (atom(at + 4, 'mdat') && end >= block && end <= total - 8) {
      return end ~/ block * block;
    }
    at = end;
  }
  return null;
}

class DeviceTransfer {
  DeviceTransfer(
    this.center,
    this.app,
    this.flow,
    this.label,
    this.total,
    this.segmented, {
    this.valid,
    this.resource = '',
    this.revision = '',
    this.group = '',
    this.onCancel,
    this.resumeDetails,
  });
  final Json? resumeDetails;
  final TransferQueue center;
  final String app, flow, label;
  final bool segmented;
  final String resource, revision, group;
  final VoidCallback? onCancel;
  final samples = <int>[];
  int due = 0;
  late final String key = resource.isEmpty
      ? ''
      : _transferKey([app, flow, resource, revision]);
  int get order => center.local.indexOf(this);
  Json record(int rank) => {
    'app': app,
    'flow': flow,
    'revision': revision,
    'resource': resource,
    'size': total,
    'verified': [
      [0, bytes],
      for (final start in _sparse)
        if (start >= bytes) [start, start + 1048576],
    ],
    'order': rank,
    'paused': paused,
    'ownerPaused': center._pausedOwners.contains(app),
    if (resumeDetails != null) 'resumeDetails': resumeDetails,
    'sessionDigest': center.sessionDigest,
    'first': urgent,
    'due': due,
  };

  final bool Function()? valid;
  int total, bytes = 0, rate = 0, prior = 0;
  int last = DateTime.now().millisecondsSinceEpoch;
  String state = 'queued', waitingFor = '';
  bool paused = false, urgent = false;
  final parts = <double>[];
  VoidCallback? retry;
  bool get live => ['running', 'queued', 'waiting', 'paused'].contains(state);
  List<String> get actions => !live
      ? [if (retry != null && valid?.call() != false) 'retry', 'dismiss']
      : state == 'running' && !segmented
      ? []
      : [
          paused ? 'resume' : 'pause',
          if (segmented && order > 0) 'first',
          'cancel',
        ];
  void action(String op) {
    switch (op) {
      case 'first':
        center.move(this, 0, first: true);
      case 'cancel':
        onCancel?.call();
        center.forget(this);
        finish('cancelled');
      case 'pause':
        paused = true;
      case 'resume':
        paused = false;
      case 'retry':
      case 'dismiss':
        center.local.remove(this);
        if (op == 'retry') {
          retry?.call();
        }
    }
    center.changed(force: true);
  }

  void report(int done) {
    if (!live) {
      return;
    }
    final now = DateTime.now().millisecondsSinceEpoch;
    if (now - last >= 400) {
      final sample = max(0, ((done - prior) * 1000 / (now - last)).round());
      rate = samples.isEmpty ? sample : (rate * .72 + sample * .28).round();
      samples.add(rate);
      if (samples.length > 24) {
        samples.removeAt(0);
      }
      prior = done;
      last = now;
    }
    bytes = done;
    center.changed();
  }

  final _activeBlocks = <int, Future<Uint8List>>{};
  final _recent = <int, Uint8List>{};
  Future<Uint8List> Function(int index)? readStored;
  Future<void> Function(int index, Uint8List data)? writeStored;
  final _sparse = <int>{};

  void restoreRanges(Json? record) {
    const part = 1048576;
    if (record == null ||
        record['size'] != total ||
        record['revision'] != revision) {
      return;
    }
    final blocks = record['verified'];
    if (blocks is! List) {
      return;
    }
    for (final range in blocks.skip(1).take(256)) {
      if (range is! List || range.length != 2 || range.first is! int) {
        continue;
      }
      final start = range.first as int;
      if (start > 0 &&
          start % part == 0 &&
          range.last == start + part &&
          start + part < total) {
        _sparse.add(start);
      }
    }
  }

  void resetRanges() => _sparse.clear();
  void storedThrough(int end) => _sparse.removeWhere((start) => start < end);
  Future<void> storeVerified(int start, Uint8List data) async {
    if (!_sparse.contains(start)) {
      await writeStored!(start ~/ 1048576, data);
    }
    storedThrough(start + data.length);
  }

  int _boostUntil = 0;
  bool get boosted => DateTime.now().millisecondsSinceEpoch < _boostUntil;
  void boost() {
    if (!live || paused) {
      return;
    }
    _boostUntil = DateTime.now().millisecondsSinceEpoch + 6000;
    center._orderUntil = 0;
    center.changed();
  }

  Future<Uint8List> block(
    int start,
    int size,
    Future<Uint8List> Function(int, int) fetch, {
    bool playback = false,
  }) async {
    const part = 1048576;
    Future<Uint8List> load(int offset) async {
      final hit = _recent[offset];
      if (hit != null) {
        return hit;
      }
      final joined = _activeBlocks[offset];
      if (joined != null) {
        return joined;
      }
      final end = min(size, offset + part) - 1;
      Future<Uint8List> get() async {
        if ((playback && offset < bytes || _sparse.contains(offset)) &&
            readStored != null) {
          try {
            final data = await readStored!(offset ~/ part);
            if (data.length == end - offset + 1) {
              return data;
            }
          } catch (_) {
            /* A lease can expire during a seek. Use the authorized stream. */
          }
          _sparse.remove(offset);
        }
        final watch = Stopwatch()..start();
        final data = await fetch(offset, end);
        center.observeRange(data.length, watch.elapsed);
        if (data.length != end - offset + 1) {
          throw const ApiFailure('Incomplete file.');
        }
        if (live && valid?.call() != false) {
          // A final block is the commit marker on both platforms.
          // Never publish it outside the ordered whole-file verification.
          if (playback &&
              !paused &&
              writeStored != null &&
              bytes > 0 &&
              offset > bytes &&
              end + 1 < size &&
              _sparse.length < 256 &&
              center.speed == 0 &&
              !center._metered) {
            try {
              await writeStored!(offset ~/ part, data);
              if (live && valid?.call() != false) {
                _sparse.add(offset);
                center.changed();
              }
            } catch (_) {
              /* Playback can continue if optional persistence failed. */
            }
          }
          _recent[offset] = data;
          while (_recent.length > (boosted ? 6 : 3)) {
            _recent.remove(_recent.keys.first);
          }
        }
        return data;
      }

      final future = get();
      _activeBlocks[offset] = future;
      try {
        return await future;
      } finally {
        _activeBlocks.remove(offset);
      }
    }

    final data = await load(start);
    if (!playback &&
        live &&
        !paused &&
        valid?.call() != false &&
        center.capacity > 1 &&
        center.speed == 0 &&
        center.api._streams.isEmpty &&
        start + part < size &&
        size > 4 * part &&
        center.api._parts.length < center.parallel + 1 &&
        (samples.isEmpty || rate > 256 * 1024)) {
      unawaited(load(start + part).then<void>((_) {}, onError: (Object _) {}));
    }
    return data;
  }

  Stream<Uint8List> play(
    int start,
    int end,
    Future<Uint8List> Function(int, int) fetch,
    bool Function() current,
  ) async* {
    const part = 1048576;
    if (start < 0 || end > total || end < start) {
      throw const ApiFailure('Invalid playback range.');
    }
    if (start > bytes) {
      boost();
    }
    for (int base = start ~/ part * part; base < end; base += part) {
      if (!current()) {
        throw const ApiFailure('Playback ended.');
      }
      final data = await block(base, total, fetch, playback: true);
      if (!current()) {
        throw const ApiFailure('Playback ended.');
      }
      if (live &&
          !paused &&
          !center._metered &&
          center.speed == 0 &&
          center.capacity > 1 &&
          center.api._streams.isEmpty &&
          _activeBlocks.isEmpty &&
          center.api._parts.length < center.parallel + 1 &&
          (base == 0 || start ~/ part * part == base)) {
        final metadata = base == 0 ? playbackMetadataBlock(data, total) : null;
        final offset = metadata ?? base + part;
        if (offset < total && (metadata != null || end > offset) && current()) {
          unawaited(
            block(
              offset,
              total,
              fetch,
              playback: true,
            ).then<void>((_) {}, onError: (Object _) {}),
          );
        }
      }
      yield Uint8List.sublistView(
        data,
        max(0, start - base),
        min(data.length, end - base),
      );
    }
  }

  Future<void> checkpoint([int? done]) async {
    final delta = (done ?? bytes) - bytes;
    if (done != null) {
      report(done);
    }
    if (delta > 0 && center.speed > 0) {
      final until =
          max(DateTime.now().millisecondsSinceEpoch, center.next) +
          (delta * 1000 / (1024 * center.speed)).ceil();
      center.next = until;
      while (live &&
          center.speed > 0 &&
          until > DateTime.now().millisecondsSinceEpoch &&
          valid?.call() != false) {
        await Future<void>.delayed(const Duration(milliseconds: 150));
      }
    }
    while (live && valid?.call() != false) {
      final remaining = due - DateTime.now().millisecondsSinceEpoch;
      final reason = remaining > 0
          ? 'Server busy · Retry in ${(remaining / 1000).ceil()} s'
          : await center.waitReason();
      final allowed = reason.isEmpty;
      if (!live || valid?.call() == false) {
        break;
      }
      final next = paused
          ? 'paused'
          : !allowed
          ? 'waiting'
          : segmented && !center.admit(this)
          ? 'queued'
          : 'running';
      if (state != next || next != 'queued' && waitingFor != reason) {
        waitingFor = next == 'queued'
            ? 'Other files are active · Move to front to start sooner'
            : reason;
        if (next != 'running') {
          rate = 0;
        } else {
          last = DateTime.now().millisecondsSinceEpoch;
          prior = bytes;
        }
        state = next;
        center.changed();
      }
      if (next == 'running') {
        return;
      }
      await Future<void>.delayed(Duration(milliseconds: allowed ? 300 : 1800));
    }
    finish('cancelled');
    throw const ApiFailure('Transfer cancelled.');
  }

  void finish(String result) {
    if (!live) {
      return;
    }
    _recent.clear();
    state = result;
    rate = 0;
    if (result == 'complete') {
      center.forget(this);
      bytes = total;
      parts.fillRange(0, parts.length, 1);
    }
    center._orderUntil = 0;
    center.changed(force: !center.local.any((t) => t.live));
  }

  Json get row => {
    'app': app,
    'flow': flow,
    // Public activity and OS notifications never need the source label.
    'label': switch (flow) {
      'upload' => 'File upload',
      'export' => 'File export',
      'import' => 'Server import',
      _ => label == 'Subtitle' ? 'Subtitle' : 'Offline file',
    },
    'samples': samples,
    'group': group,
    'bytes': bytes,
    'total': total,
    'progress': state == 'complete'
        ? 1
        : total > 0
        ? bytes / total
        : 0,
    'rate': rate,
    'parts': parts,
    'state': state,
    if (['waiting', 'failed', 'queued'].contains(state))
      'waitingFor': waitingFor.isNotEmpty
          ? waitingFor
          : state == 'queued'
          ? 'Preparing transfer · Check the app if this persists'
          : state == 'failed'
          ? 'Open the app to retry'
          : 'Checking device and network access',
    'actions': actions,
    'job': this,
  };
}

// The server exposes counts and generic task kinds. Samples are held only
// in memory for the active account. Network gaps, state changes and byte
// rewinds start a fresh series so an old speed never becomes a new ETA.
class TransferReadings {
  final samples = <int>[];
  int _bytes = 0, _last = 0, _rate = 0;
  Json update(Json job, int now) {
    final state = job['state'], app = job['app'], kind = job['kind'];
    final bytes = (job['bytes'] as num?)?.toInt() ?? 0;
    final supplied = (job['rate'] as num?)?.toInt() ?? 0;
    final elapsed = now - _last;
    if (state != 'running' ||
        elapsed > 20000 ||
        elapsed < 0 ||
        bytes < _bytes) {
      samples.clear();
      _rate = 0;
      _last = 0;
    }
    if (state == 'running' && (elapsed >= 500 || _last == 0)) {
      final speed = supplied > 0
          ? supplied
          : _last == 0
          ? 0
          : ((bytes - _bytes) * 1000 / elapsed).round();
      _rate = speed == 0
          ? 0
          : _rate == 0
          ? speed
          : (_rate * .72 + speed * .28).round();
      if (_rate > 0 || samples.isNotEmpty) {
        samples.add(_rate);
      }
      if (samples.length > 24) {
        samples.removeAt(0);
      }
      _bytes = bytes;
      _last = now;
    }
    final detail = switch (state) {
      'queued' => switch (kind) {
        'radio' => 'Scheduled recording · Open Music for start time',
        'rss' => 'Waiting for feed refresh · Open Music to review',
        'conversion' =>
          'Waiting for a conversion slot · Open Toolbox for details',
        _ => 'Waiting for a server worker · Open $app to review',
      },
      'waiting' => 'Waiting for the source · Open $app to review',
      'failed' =>
        kind == 'torrent' &&
                (job['label'] as String? ?? '').toLowerCase().contains(
                  'storage',
                )
            ? 'Free server storage and retry'
            : 'Server task failed · Open $app to retry',
      _ => null,
    };
    return {
      ...job,
      'waitingFor': ?detail,
      'rate': _rate,
      'samples': List<int>.of(samples),
    };
  }
}

class TransferQueue extends ValueNotifier<int> {
  TransferQueue(this.api) : super(0);
  final LedgerApi api;
  final _pending = <String, Json>{};
  final recovering = <String>{};
  final _attempted = <String>{};
  final _recoveryTimers = <String, Timer>{};
  final _pausedOwners = <String>{};
  bool _restoring = false;
  bool? _scheduled;
  bool _headless = false;
  String get sessionDigest =>
      _transferKey([api.origin, api.token, 'background']);
  List<Json> get recoveryRows =>
      _pending.values.where(_recoverable).toList()
        ..sort((a, b) => (a['order'] as int).compareTo(b['order'] as int));
  DateTime? _lastRecovery;
  bool get needsRecovery =>
      _pending.isNotEmpty && !_restoring && !api.offlineStart;
  List<Json> get dormant {
    final visible = local.map((e) => e.key).toSet();
    final byApp = <String, List<Json>>{};
    for (final e in _pending.entries) {
      if (visible.contains(e.key) || !_recoverable(e.value)) {
        continue;
      }
      final name = e.value['app'] as String?;
      if (!['music', 'cinema', 'learning'].contains(name)) {
        continue;
      }
      (byApp[name!] ??= []).add(e.value);
    }
    return [
      for (final entry in byApp.entries)
        {
          'app': entry.key,
          'flow': 'download',
          'label': 'Offline files · ${entry.value.length}',
          'state':
              entry.value.every(
                (j) => j['paused'] == true || j['ownerPaused'] == true,
              )
              ? 'paused'
              : 'waiting',
          'waitingFor': recovering.contains(entry.key)
              ? 'Checking access and saved files…'
              : entry.value.every(
                  (j) => j['paused'] == true || j['ownerPaused'] == true,
                )
              ? 'Paused · Open the app to resume'
              : 'Open the app to check access and continue',
          'progress': 0,
          'dormant': true,
          'actions': [
            if (entry.value.every(
              (r) => r['paused'] == true || r['ownerPaused'] == true,
            ))
              'resume'
            else
              'pause',
          ],
        },
    ];
  }

  Future<void> recover(
    bool Function(String) allowed,
    VoidCallback redraw,
  ) async {
    if (!needsRecovery || api.token.isEmpty) {
      return;
    }
    if (_lastRecovery != null &&
        DateTime.now().difference(_lastRecovery!).inSeconds < 20) {
      return;
    }
    _lastRecovery = DateTime.now();
    _restoring = true;
    final account = scope, epoch = _epoch;
    try {
      final candidates = dormant
          .where((x) => x['state'] != 'paused')
          .map((x) => x['app'] as String)
          .toSet();
      for (final app in candidates.intersection({
        'music',
        'cinema',
        'learning',
      })) {
        bool valid() =>
            epoch == _epoch &&
            scope == account &&
            allowed(app) &&
            !api.obscured.value;
        if (!valid() ||
            _attempted.contains(app) ||
            _pausedOwners.contains(app)) {
          continue;
        }
        try {
          final grant = app == 'cinema'
              ? await api.cinema('access')
              : await api.post('v1/$app/access', {});
          if (!valid()) {
            return;
          }
          _attempted.add(app);
          if (grant['locked'] == true ||
              grant['pinEnabled'] == true ||
              grant['member'] == null ||
              grant['localIndex'] != null) {
            continue;
          }
          if (local.any((j) => j.app == app && j.live)) {
            continue;
          }
          recovering.add(app);
          _recoveryTimers[app] = Timer(const Duration(minutes: 2), () {
            if (_epoch != epoch) {
              return;
            }
            if (recovering.remove(app) && allowed(app)) {
              redraw();
            }
          });
          redraw();
        } on ApiFailure catch (e) {
          if (!e.network) {
            _attempted.add(app);
          }
        }
      }
    } finally {
      _restoring = false;
    }
  }

  Set<String> pendingResources(String app) => {
    for (final r in _pending.values)
      if (r['app'] == app &&
          _recoverable(r) &&
          r['paused'] != true &&
          r['ownerPaused'] != true &&
          r['resource'] is String)
        r['resource'] as String,
  };
  void finishRecovery(String app) {
    _recoveryTimers.remove(app)?.cancel();
    if (recovering.remove(app)) {
      changed(force: true);
    }
  }

  bool _recoverable(Json r) =>
      r['flow'] == 'download' ||
      r['app'] == 'music' &&
          r['flow'] == 'import' &&
          r['revision'] == 'episode';

  Future<void> setDormantPaused(String app, bool pause) async {
    final epoch = _epoch;
    await ready();
    if (_epoch != epoch || api.token.isEmpty || api.obscured.value) {
      return;
    }
    final present = local.map((t) => t.key).toSet();
    final stale = _pending.entries.where(
      (e) =>
          e.value['app'] == app &&
          _recoverable(e.value) &&
          !present.contains(e.key),
    );
    if (stale.isEmpty) {
      return;
    }
    for (final row in stale) {
      row.value['paused'] = pause;
      if (!pause) {
        row.value['ownerPaused'] = false;
      }
    }
    if (!pause) {
      _pausedOwners.remove(app);
      _attempted.remove(app);
      _lastRecovery = null;
    }
    changed(force: true);
  }

  void forgetResource(String app, String resource) {
    final before = _pending.length;
    _pending.removeWhere(
      (_, r) => r['app'] == app && r['resource'] == resource,
    );
    if (before != _pending.length) {
      _dirty = true;
      changed(force: true);
    }
  }

  void reconcileSaved(String app, Set<String> wanted) {
    final visible = local.where((t) => t.live).map((t) => t.key).toSet();
    final before = _pending.length;
    _pending.removeWhere(
      (k, r) =>
          r['app'] == app &&
          _recoverable(r) &&
          !visible.contains(k) &&
          !wanted.contains(r['resource']),
    );
    if (before != _pending.length) {
      _dirty = true;
      changed(force: true);
    }
  }

  bool ownerPaused(String app) => _pausedOwners.contains(app);
  void pausedByOwner(String app, bool paused) {
    if (paused) {
      _pausedOwners.add(app);
    } else {
      _pausedOwners.remove(app);
    }
    for (final r in _pending.values.where((r) => r['app'] == app)) {
      r['ownerPaused'] = paused;
    }
    changed(force: true);
  }

  void _scheduleRecovery() {
    if (_headless || !Platform.isAndroid) {
      return;
    }
    final enabled = _pending.values.any(
      (r) => r['paused'] != true && r['ownerPaused'] != true && _recoverable(r),
    );
    if (enabled == _scheduled) {
      return;
    }
    _scheduled = enabled;
    unawaited(
      _activity
          .invokeMethod<void>('transferRecovery', {
            'enabled': enabled,
            'wifi': wifi,
          })
          .catchError((_) {
            _scheduled = null;
          }),
    );
  }

  final _inflight = <String, Future<dynamic>>{};
  final _activity = const MethodChannel('lifeos/cinema');
  Timer? _flush, _draw;
  int _epoch = 0, _limitedUntil = 0, _noticeAt = 0;
  bool _showing = false;
  String get scope => _transferKey([
    api.origin,
    api._profileKey.isEmpty ? api.token : api._profileKey,
  ]);
  String get _manifest => 'downloads.2.$scope';
  Future<void>? _reading;
  int _observedLimit = 3, _networkExpires = 0;
  double _latency = 0, _throughput = 0;
  bool _metered = false;
  Future<List<ConnectivityResult>>? _network;
  Future<List<ConnectivityResult>> _networks() {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (_network != null && now < _networkExpires) {
      return _network!;
    }
    _networkExpires = now + 2400;
    return _network = Connectivity()
        .checkConnectivity()
        .timeout(const Duration(seconds: 3))
        .then((c) {
          _metered =
              c.contains(ConnectivityResult.mobile) &&
              !c.contains(ConnectivityResult.wifi);
          return c;
        });
  }

  int get capacity => DateTime.now().millisecondsSinceEpoch < _limitedUntil
      ? 1
      : min(parallel, _metered ? min(2, _observedLimit) : _observedLimit);
  void observeRange(int bytes, Duration elapsed) {
    if (bytes < 65536 || elapsed.inMilliseconds <= 0) {
      return;
    }
    final ms = elapsed.inMilliseconds.toDouble();
    _latency = _latency == 0 ? ms : _latency * .8 + ms * .2;
    final rate = bytes * 1000 / ms;
    _throughput = _throughput == 0 ? rate : _throughput * .8 + rate * .2;
    if (_latency > 4200 || _throughput < 128 * 1024) {
      _observedLimit = 1;
    } else if (_latency < 1000 && _throughput > 700 * 1024) {
      _observedLimit = min(5, _observedLimit + 1);
    } else {
      _observedLimit = _metered ? 1 : 2;
    }
  }

  void lowMemory() {
    slowDown(60000);
    for (final j in local) {
      j._recent.clear();
    }
  }

  void slowDown(int milliseconds) {
    _limitedUntil =
        DateTime.now().millisecondsSinceEpoch + max(12000, milliseconds);
    _orderUntil = 0;
    if (milliseconds > 0) {
      for (final job in local) {
        if (job.live && job.segmented && job.flow == 'download') {
          job.due = DateTime.now().millisecondsSinceEpoch + milliseconds;
        }
      }
      changed(force: true);
    }
  }

  bool _dirty = false;
  void forget(DeviceTransfer j) {
    if (j.key.isNotEmpty && _pending.remove(j.key) != null) {
      _dirty = true;
    }
  }

  void move(DeviceTransfer job, int position, {bool first = false}) {
    if (!job.live || !job.segmented || !local.remove(job)) {
      return;
    }
    final i = position.clamp(0, local.length);
    local.insert(i, job);
    job.urgent =
        first || i == 0 || (i + 1 < local.length && local[i + 1].urgent);
    changed(force: true);
  }

  DeviceTransfer? activeFile(String app, String id) => local
      .where(
        (j) =>
            j.app == app && j.resource == id && j.live && j.flow == 'download',
      )
      .firstOrNull;
  void promote(String app, String id) {
    final j = local
        .where((t) => t.live && !t.paused && t.app == app && t.resource == id)
        .firstOrNull;
    j?.boost();
  }

  Future<void> _load() async {
    final id = _epoch, key = _manifest;
    if (api.token.isEmpty) {
      return;
    }
    try {
      final raw = await LedgerApi.storage.read(key: key);
      if (id != _epoch || raw == null || key != _manifest) {
        return;
      }
      final data = jsonDecode(raw) as Json;
      for (final e in data.entries) {
        if (e.value is! Json) {
          continue;
        }
        _pending[e.key] = e.value;
        if (e.value['ownerPaused'] == true) {
          _pausedOwners.add(e.value['app']);
        }
      }
      _scheduleRecovery();
      update();
    } catch (_) {
      if (id == _epoch) {
        issue = 'Check device storage. Open the app to resume.';
      }
    }
  }

  Future<void> ready() => _reading ??= _load();
  void changed({bool force = false}) {
    if (force) {
      _orderUntil = 0;
    }
    if (force) {
      _flush?.cancel();
      _flush = null;
      _snapshot();
    } else {
      _flush ??= Timer(const Duration(seconds: 1), () {
        _flush = null;
        _snapshot();
      });
    }
    if (force) {
      _draw?.cancel();
      _draw = null;
      update();
    } else {
      _draw ??= Timer(const Duration(milliseconds: 160), () {
        _draw = null;
        update();
      });
    }
    _notify();
  }

  void _snapshot() {
    if (api.token.isEmpty) {
      return;
    }
    bool any = _pending.isNotEmpty;
    for (final (rank, t) in local.indexed) {
      if (t.key.isEmpty) {
        continue;
      }
      any = true;
      if (t.live || t.state == 'failed') {
        _pending[t.key] = t.record(rank);
      }
    }
    _scheduleRecovery();
    if (!any && !_dirty) {
      return;
    }
    _dirty = false;
    final key = _manifest, data = jsonEncode(_pending);
    unawaited(
      api
          .exclusiveStorage(
            () => LedgerApi.storage.write(key: key, value: data),
          )
          .catchError((_) {
            if (key == _manifest) {
              issue = 'Pause state could not be saved. Check device storage.';
            }
          }),
    );
  }

  void _notify() {
    if (_headless || !Platform.isAndroid) {
      return;
    }
    final running = local
        .where(
          (t) =>
              t.live &&
              t.segmented &&
              !t.paused &&
              t.state == 'running' &&
              t.flow == 'download',
        )
        .toList();
    final now = DateTime.now().millisecondsSinceEpoch;
    if (_showing == running.isNotEmpty && (!_showing || now < _noticeAt)) {
      return;
    }
    _showing = running.isNotEmpty;
    _noticeAt = now + 1500;
    final total = running.fold<int>(0, (sum, t) => sum + t.total),
        done = running.fold<int>(0, (sum, t) => sum + t.bytes);
    unawaited(
      _activity
          .invokeMethod<void>('transferActivity', {
            'count': running.length,
            'percent': total == 0 ? -1 : (done * 100 ~/ total).clamp(0, 100),
          })
          .catchError((_) {
            _showing = false;
            issue = 'Android deferred background work. Keep LifeOS open to continue.';
          }),
    );
  }

  int _orderUntil = 0;
  final _runnable = <DeviceTransfer>{};
  bool admit(DeviceTransfer job) {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (now >= _orderUntil) {
      final slots = local.where(
        (t) => t.live && t.segmented && !t.paused && t.due <= now,
      );
      _runnable.clear();
      void offer(Iterable<DeviceTransfer> choices) {
        for (final t in choices) {
          if (_runnable.length >= capacity) {
            return;
          }
          _runnable.add(t);
        }
      }

      offer(slots.where((t) => t.boosted));
      offer(slots.where((t) => t.urgent));
      if (prefer.isNotEmpty) {
        offer(slots.where((t) => t.app == prefer));
      }
      // Reserve one slot per distinct app before filling a large collection.
      final apps = _runnable.map((t) => t.app).toSet();
      offer(slots.where((t) => apps.add(t.app)));
      offer(slots);
      _orderUntil = now + 240;
    }
    return _runnable.contains(job);
  }

  final local = <DeviceTransfer>[];
  final uploads = <String, DeviceTransfer>{};
  List<Json> server = [];
  final _serverReadings = <(String, String, String), TransferReadings>{};
  Json storage = {};
  bool wifi = false;
  String prefer = '';
  int speed = 0, start = 0, end = 0, next = 0, parallel = 3;
  int build = 0, length = 0;
  Json release = {"state": "queued"};
  String issue = '';
  Timer? poller;
  int cycle = 0;
  bool open = false;
  void clear() {
    _flush?.cancel();
    _flush = null;
    _draw?.cancel();
    _draw = null;
    _epoch++;
    _dirty = false;
    _pending.clear();
    recovering.clear();
    _attempted.clear();
    _pausedOwners.clear();
    _lastRecovery = null;
    _restoring = false;
    for (final t in _recoveryTimers.values) {
      t.cancel();
    }
    _recoveryTimers.clear();
    if (api.token.isNotEmpty) {
      _scheduleRecovery();
    }
    _scheduled = null;
    _inflight.clear();
    _reading = null;
    _limitedUntil = _networkExpires = 0;
    _network = null;
    _latency = _throughput = 0;
    _observedLimit = 3;
    _metered = false;
    api._clearRanges();
    cycle++;
    poller?.cancel();
    for (final job in local) {
      job.state = 'cancelled';
      job.retry = null;
    }
    for (final job in local) {
      job._recent.clear();
      job.readStored = null;
    }
    local.clear();
    _runnable.clear();
    _orderUntil = 0;
    _notify();
    release = {"state": "queued"};
    build = 0;
    length = 0;
    next = 0;
    uploads.clear();
    _serverReadings.clear();
    server = [];
    storage = {};
    issue = '';
    update();
  }

  void update() => value++;
  Future<void> save() async {
    _scheduled = null;
    _scheduleRecovery();
    update();
    await LedgerApi.storage.write(
      key: 'transfer.settings',
      value: jsonEncode([wifi, speed, start, end, parallel, prefer]),
    );
  }

  Future<void> init({bool headless = false}) async {
    _headless = headless;
    final version = cycle;
    await ready();
    try {
      final options = jsonDecode(
        await LedgerApi.storage.read(key: 'transfer.settings') ?? 'null',
      );
      if (options is List && version == cycle) {
        wifi = options[0];
        speed = options[1];
        start = options[2];
        end = options[3];
        parallel = options[4];
        prefer = options.length > 5 ? options[5] : '';
      }
    } catch (_) {}
    if (version == cycle && !headless) {
      _scheduled = null;
      _scheduleRecovery();
      await poll();
    }
  }

  Future<String> waitReason() async {
    final h = DateTime.now().hour;
    if (start != end &&
        !(start < end ? h >= start && h < end : h >= start || h < end)) {
      return "Scheduled for ${start.toString().padLeft(2, '0')}:00";
    }
    if (!wifi && !Platform.isAndroid && !Platform.isWindows) {
      return '';
    }
    List<ConnectivityResult> c;
    try {
      c = await _networks();
    } catch (_) {
      return wifi ? 'Check Wi-Fi permissions and reconnect' : '';
    }
    if (c.isEmpty || c.contains(ConnectivityResult.none)) {
      return 'No connection · Reconnect to continue';
    }
    if (!wifi) {
      return '';
    }
    return c.contains(ConnectivityResult.wifi) ||
            c.contains(ConnectivityResult.ethernet)
        ? ''
        : 'Waiting for Wi-Fi';
  }

  List<Json> get all => [...local.map((j) => j.row), ...dormant, ...server];
  bool active(Json x) =>
      ['running', 'waiting', 'queued', 'paused'].contains(x['state']);
  Future<void> poll() async {
    final check = ++cycle;
    poller?.cancel();
    if (api.token.isEmpty) {
      return;
    }
    try {
      final result = await api.post('v1/transfers', {
        'action': 'list',
        'details': open,
      });
      if (cycle != check) {
        return;
      }
      if (!Platform.isWindows && build > 0 && open) {
        try {
          final data = await device.invokeMapMethod<String, dynamic>(
            'updateProgress',
            {'code': build},
          );
          if (cycle != check) {
            return;
          }
          final done = data?['ready'] == true;
          final bytes = data?['received'] ?? 0;
          final int expected = data?['total'] ?? 0;
          final total = expected > 0 ? expected : length;
          release = {
            'waitingFor': data?['waitingWifi'] == true
                ? 'Waiting for Wi-Fi'
                : (data?['message'] as String?)?.isNotEmpty == true
                ? data!['message']
                : null,
            'state': done
                ? 'complete'
                : data?['waitingWifi'] == true
                ? 'waiting'
                : bytes == 0
                ? 'queued'
                : 'running',
            'bytes': bytes,
            'total': total,
            'incremental': data?['delta'] == true,
            'progress': done
                ? 1
                : total == 0
                ? 0
                : (bytes / total).clamp(0.0, 1.0),
          };
        } catch (_) {}
      }
      final next = <(String, String, String), TransferReadings>{};
      final now = DateTime.now().millisecondsSinceEpoch;
      server = List<Json>.from(result['jobs']).map((job) {
        final key = (
          job['app'] as String,
          job['kind'] as String,
          job['id'] as String,
        );
        final meter = _serverReadings[key] ?? TransferReadings();
        if (job['state'] == 'running') {
          next[key] = meter;
        }
        return meter.update(job, now);
      }).toList();
      _serverReadings
        ..clear()
        ..addAll(next);
      storage = result['storage'] ?? {};
      issue = result['unavailable'] == true
          ? 'Torrent service unavailable'
          : '';
    } catch (_) {
      if (cycle != check) {
        return;
      }
      _serverReadings.clear();
      server = [];
      storage = {};
      issue = 'Server transfers unavailable';
    }
    update();
    poller = Timer(
      Duration(seconds: open || all.any(active) ? 6 : 45),
      () => unawaited(poll()),
    );
  }

  DeviceTransfer startJob(
    String app,
    String flow,
    String label, {
    int total = 0,
    bool chunks = false,
    String resource = '',
    String revision = '',
    String group = '',
    Json? resumeDetails,
    VoidCallback? onCancel,
    bool Function()? valid,
  }) {
    final job = DeviceTransfer(
      this,
      app,
      flow,
      label,
      total,
      chunks,
      resource: resource,
      revision: revision,
      group: group,
      resumeDetails: resumeDetails,
      onCancel: onCancel,
      valid: valid,
    );
    if (resource.isNotEmpty) {
      if (app != 'learning') {
        _recoveryTimers.remove(app)?.cancel();
        recovering.remove(app);
      }
      _pending.removeWhere(
        (k, r) =>
            r['app'] == app &&
            r['flow'] == flow &&
            r['resource'] == resource &&
            k != job.key,
      );
    }
    final old = _pending[job.key];
    job.restoreRanges(old);
    job.paused = old?['paused'] == true;
    job.urgent = old?['first'] == true;
    job.due = old?['due'] as int? ?? 0;
    local.insert(
      ((old?['order'] as int?) ?? local.length).clamp(0, local.length),
      job,
    );
    _orderUntil = 0;
    int visible = 0;
    local.removeWhere((t) => !t.live && ++visible > 50);
    // A new owner must be discoverable after a kill even if its first network
    // checkpoint hasn't run. Batch later file additions and byte updates.
    if (job.key.isNotEmpty &&
        (app == 'learning' ||
            !_pending.values.any(
              (entry) => entry['app'] == app && _recoverable(entry),
            ))) {
      _snapshot();
    }
    changed();
    return job;
  }

  Future<T> run<T>(
    String app,
    String flow,
    String label,
    Future<T> Function(DeviceTransfer) work, {
    int total = 0,
    bool chunks = false,
    String resource = '',
    String revision = '',
    String group = '',
    Json? resumeDetails,
    VoidCallback? onCancel,
    bool Function()? valid,
    bool retry = false,
    VoidCallback? retryAction,
    bool stageBeforeWait = false,
  }) async {
    final key = resource.isEmpty
        ? ''
        : _transferKey([app, flow, resource, revision]);
    if (key.isNotEmpty) {
      final epoch = _epoch;
      await ready();
      if (epoch != _epoch || valid?.call() == false) {
        throw const ApiFailure('Access ended.');
      }
      final existing = _inflight[key];
      if (existing != null) {
        return await existing as T;
      }
    }
    Future<T> perform() async {
      final job = startJob(
        app,
        flow,
        label,
        total: total,
        chunks: chunks,
        resource: resource,
        revision: revision,
        group: group,
        resumeDetails: resumeDetails,
        onCancel: onCancel,
        valid: valid,
      );
      try {
        // A course writes its encrypted selection before a network wait.
        // Its own block reader checkpoints before the first fetched byte.
        if (!stageBeforeWait) {
          await job.checkpoint();
        }
        final result = await work(job);
        job.finish(
          result == false ||
                  valid?.call() == false ||
                  chunks && job.bytes < job.total
              ? 'cancelled'
              : 'complete',
        );
        return result;
      } catch (error) {
        job.waitingFor = transferIssue(error);
        if (job.live && retryAction != null) {
          job.retry = retryAction;
        } else if (retry && job.live) {
          job.retry = () {
            unawaited(
              run(
                app,
                flow,
                label,
                work,
                total: total,
                chunks: chunks,
                valid: valid,
                retry: true,
                stageBeforeWait: stageBeforeWait,
                resource: resource,
                revision: revision,
                group: group,
                onCancel: onCancel,
              ).then<void>((_) {}).catchError((_) {}),
            );
          };
        }
        job.finish('failed');
        rethrow;
      }
    }

    if (key.isEmpty) {
      return perform();
    }
    final future = perform();
    _inflight[key] = future;
    try {
      return await future;
    } finally {
      if (identical(_inflight[key], future)) {
        _inflight.remove(key);
      }
    }
  }

  Future<Json> post(
    String path,
    Json? body,
    Future<Json> Function() send,
  ) async {
    final parts = path.split('/');
    if (parts.length != 3 || parts.first != 'v1') {
      return send();
    }
    final app = parts[1], op = parts[2];
    // Interactive map reads do not belong to the offline download queue.
    if (app == 'atlas' && op == 'pack') {
      return send();
    }
    if (['export', 'opml', 'pack', 'import'].contains(op)) {
      return run(
        app,
        op == 'pack'
            ? 'download'
            : op == 'export'
            ? 'export'
            : 'import',
        op == 'pack'
            ? 'Offline map'
            : op == 'export'
            ? 'Export'
            : 'File import',
        (_) => send(),
      );
    }
    if (op == 'begin' && body?['size'] is int) {
      final job = startJob(
        app,
        'upload',
        'File upload',
        total: body!['size'],
        chunks: true,
      );
      try {
        await job.checkpoint();
        final result = await send();
        if (result['id'] != null) {
          uploads[result['id']] = job;
          job.report(result['received'] ?? 0);
        } else {
          job.finish('complete');
        }
        return result;
      } catch (_) {
        job.finish('failed');
        rethrow;
      }
    }
    final job = uploads[body?['id']];
    if (job == null || !['finish', 'chunk', 'abort', 'discard'].contains(op)) {
      return send();
    }
    try {
      await job.checkpoint();
      final data = await send();
      if (op == 'chunk') {
        await job.checkpoint(data['received']);
      } else {
        job.finish(op == 'finish' ? 'complete' : 'cancelled');
        uploads.remove(body?['id']);
      }
      return data;
    } catch (_) {
      job.finish('failed');
      uploads.remove(body?['id']);
      rethrow;
    }
  }
}

String _transferKey(List<String> values) =>
    sha256.convert(utf8.encode(jsonEncode(values))).toString();
String transferIssue(Object e) {
  if (e is ApiFailure) {
    if (e.network) {
      return 'Connection interrupted · Reconnect and retry';
    }
    if ([401, 403, 423].contains(e.code)) {
      return 'Access expired · Unlock the app to resume';
    }
    if (e.code == 412 || e.code == 416) {
      return 'Source changed · Refresh the library and retry';
    }
    if (e.code == 507) {
      return 'Insufficient storage · Free space and retry';
    }
    if (e.code == 429) {
      return 'Server busy · Retry later';
    }
    if (e.code == 404) {
      return 'Source unavailable · Refresh the library';
    }
  }
  final text = e.toString().toLowerCase();
  if (['space', 'disk', 'storage', 'enospc'].any(text.contains)) {
    return 'Insufficient storage · Free space and retry';
  }
  if (text.contains('wi-fi')) {
    return 'Reconnect to Wi-Fi to continue';
  }
  return 'Download interrupted · Open the app and retry';
}

class OfflineSelections {
  final direct = <String>{},
      excluded = <String>{},
      pending = <String>{},
      automatic = <String>{};
  final members = <String, Set<String>>{};
  final checked = <String, int>{};
  String _key = '';
  Future<void> restore(String key, Set<String> existing) async {
    if (_key == key) {
      return;
    }
    final data =
        jsonDecode(await LedgerApi.storage.read(key: key) ?? '{}') as Json;
    _key = key;
    void fill(Set<String> target, String field) {
      target
        ..clear()
        ..addAll(List<String>.from(data[field] ?? []));
    }

    fill(direct, 'direct');
    fill(pending, 'pending');
    fill(automatic, 'auto');
    fill(excluded, 'skip');
    members.clear();
    for (final entry in (data['groups'] as Json? ?? {}).entries) {
      members[entry.key] = Set<String>.from(entry.value);
    }
    checked
      ..clear()
      ..addAll(Map<String, int>.from(data['checked'] ?? {}));
    direct.addAll(existing.where((id) => !claimed(id)));
  }

  bool claimed(String id) =>
      direct.contains(id) || members.values.any((g) => g.contains(id));
  void select(String group, Iterable<String> ids, {bool keep = false}) {
    if (keep) {
      automatic.add(group);
    }
    if (group.isNotEmpty) {
      checked[group] = DateTime.now().millisecondsSinceEpoch;
    }
    final target = group.isEmpty
        ? direct
        : members.putIfAbsent(group, () => {});
    target.addAll(ids.where((id) => !excluded.contains(id)));
  }

  Set<String> remove(String group) {
    automatic.remove(group);
    checked.remove(group);
    final orphan = (members.remove(group) ?? {})
        .where((id) => !claimed(id))
        .toSet();
    pending.removeAll(orphan);
    return orphan;
  }

  bool exclude(String id) {
    direct.remove(id);
    if (members.entries.any(
      (e) => !automatic.contains(e.key) && e.value.contains(id),
    )) {
      return false;
    }
    for (final entry in members.entries) {
      entry.value.remove(id);
    }
    excluded.add(id);
    pending.remove(id);
    return true;
  }

  String status(String key, bool Function(String) saved) {
    final group = members[key] ?? <String>{};
    final then = DateTime.fromMillisecondsSinceEpoch(checked[key] ?? 0);
    return '${group.where(saved).length} of ${group.length} ready · Last checked ${then.toLocal().toString().substring(0, 16)}';
  }

  Future<void> save(LedgerApi api) {
    if (_key.isEmpty) {
      return Future.value();
    }
    final key = _key,
        data = jsonEncode({
          'groups': members.map((k, v) => MapEntry(k, v.toList())),
          'auto': automatic.toList(),
          'direct': direct.toList(),
          'skip': excluded.toList(),
          'pending': pending.toList(),
          'checked': checked,
        });
    return api.exclusiveStorage(
      () => LedgerApi.storage.write(key: key, value: data),
    );
  }
}

int transferRetryDelay(String? retryAfter, {DateTime? now}) {
  if (retryAfter == null) {
    return 0;
  }
  final value = retryAfter.trim();
  final seconds = int.tryParse(value);
  if (seconds != null) {
    return seconds.clamp(0, 86400);
  }
  try {
    final instant = HttpDate.parse(value);
    return (instant.difference(now ?? DateTime.now()).inMilliseconds / 1000)
        .ceil()
        .clamp(0, 86400);
  } catch (_) {
    return 0;
  }
}

class _TransferDelay extends ApiFailure {
  _TransferDelay(this.seconds, int code)
    : super('Server busy. Retry later.', code);
  final int seconds;
}

bool validTransferRange(String? header, int start, int end, int? expected) {
  final m = RegExp(r'^bytes (\d+)-(\d+)/(\d+)$').firstMatch(header ?? '');
  if (m == null || start < 0 || start > end) {
    return false;
  }
  final total = int.tryParse(m[3]!);
  return int.tryParse(m[1]!) == start &&
      int.tryParse(m[2]!) == end &&
      total != null &&
      end < total &&
      (expected == null || expected == total);
}

class _SequentialTransfer {
  _SequentialTransfer(http.StreamedResponse response, this.current, this.clear)
    : iterator = StreamIterator(response.stream),
      length = response.contentLength!;
  final StreamIterator<List<int>> iterator;
  final int length;
  final bool Function() current;
  final VoidCallback clear;
  int position = 0, index = 0;
  List<int> chunk = const [];
  Timer? idle;
  bool busy = false;
  void close() {
    clear();
    idle?.cancel();
    unawaited(iterator.cancel().catchError((_) {}));
  }

  Future<Uint8List> read(int start, int count) async {
    busy = true;
    idle?.cancel();
    try {
      final out = Uint8List(count);
      while (position < start + count) {
        if (index == chunk.length) {
          if (!await iterator.moveNext().timeout(const Duration(seconds: 30))) {
            throw const ApiFailure('Incomplete file.', 0, true);
          }
          chunk = iterator.current;
          index = 0;
        }
        if (!current()) {
          throw const ApiFailure('Access expired.');
        }
        final n = min(
          chunk.length - index,
          position < start ? start - position : start + count - position,
        );
        if (position >= start) {
          out.setRange(position - start, position - start + n, chunk, index);
        }
        index += n;
        position += n;
      }
      if (position == length) {
        close();
      } else {
        idle = Timer(const Duration(seconds: 30), close);
      }
      return out;
    } catch (_) {
      close();
      rethrow;
    } finally {
      busy = false;
    }
  }
}

// A shared file's grant binds the expected digest to one device session.
// Never retain or publish a global household content fingerprint.
class TransferDigest implements Sink<Digest> {
  TransferDigest(this.expected, {this.grant});
  final String? expected;
  final Json? grant;
  bool get scoped =>
      grant?['verification'] is String &&
      grant?['key'] is String &&
      RegExp(r'^[a-f0-9]{64}$').hasMatch(grant!['verification']);
  late final _hash = sha256.startChunkedConversion(this);
  String actual = '';
  bool get required =>
      scoped ||
      expected != null && RegExp(r'^[0-9a-fA-F]{64}$').hasMatch(expected!);
  @override
  void add(Digest result) {
    actual = result.toString();
  }

  @override
  void close() {}
  void accept(Uint8List bytes) {
    if (required) {
      _hash.add(bytes);
    }
  }

  bool verify() {
    if (!required) {
      return true;
    }
    _hash.close();
    if (scoped) {
      return sha256
              .convert(utf8.encode("offline-file/${grant!['key']}/$actual"))
              .toString() ==
          grant!['verification'];
    }
    return actual == expected!.toLowerCase();
  }
}
