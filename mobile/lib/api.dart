import 'dart:async';
import 'dart:typed_data' show BytesBuilder;

import 'package:path_provider/path_provider.dart'
    show getApplicationSupportDirectory, getTemporaryDirectory;

import 'windows_store.dart';
import 'meal_image.dart';
import 'discovery.dart';
import 'narration_pack.dart' show clearVoiceCache, clearRetiredAudio, lowPower;

import 'package:flutter/foundation.dart'
    show defaultTargetPlatform, TargetPlatform, compute;

import 'package:local_auth/local_auth.dart';
import 'package:file_picker/file_picker.dart' show FilePicker, FileType;

import 'dart:convert';
import 'dart:io'
    show
        Platform,
        TlsException,
        SocketException,
        HttpDate,
        Directory,
        File,
        FileSystemException,
        FileMode;
import 'dart:math';

import 'package:crypto/crypto.dart' show sha256, Digest;
import 'package:flutter/widgets.dart' show Widget, ValueNotifier, VoidCallback;
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;

import 'package:connectivity_plus/connectivity_plus.dart';
part 'transfer_queue.dart';
part 'offline_shelf.dart';
part 'discovery_sync.dart';
part 'preference_device.dart';

bool get windowsClient => defaultTargetPlatform == TargetPlatform.windows;

typedef Json = Map<String, dynamic>;
typedef Upload = ({String name, Uint8List bytes});

String requestKey() {
  final random = Random.secure();
  return base64Url.encode(List.generate(24, (_) => random.nextInt(256)));
}

class ApiFailure implements Exception {
  final String reason;
  final int code;
  final bool network;
  const ApiFailure(this.reason, [this.code = 0, this.network = false]);
  @override
  String toString() => reason;
}

String parseServer(String text) {
  final uri = Uri.tryParse(text.trim());
  if (uri != null &&
      uri.scheme == 'https' &&
      uri.path.isNotEmpty &&
      uri.path != '/') {
    throw const ApiFailure(
      'Enter the server address without a path. Use a dedicated hostname for LifeOS.',
    );
  }
  if (uri == null ||
      uri.scheme != 'https' ||
      uri.host.isEmpty ||
      uri.userInfo.isNotEmpty ||
      uri.hasQuery ||
      uri.hasFragment ||
      (uri.path.isNotEmpty && uri.path != '/')) {
    throw const ApiFailure('Enter a valid HTTPS address.');
  }
  return uri.origin;
}

String readToken(String raw, String action, String origin) {
  final text = raw.trim();
  final link = Uri.tryParse(text);
  if (link != null && link.hasScheme) {
    if (link.scheme != 'https' ||
        link.origin != origin ||
        link.userInfo.isNotEmpty) {
      throw const ApiFailure('This link belongs to another server.');
    }
    return Uri.splitQueryString(link.fragment)[action] ?? '';
  }
  return text;
}

const morseAlerts = MethodChannel('lifeos/morse');
const device = MethodChannel('ledger/device');

typedef SessionStrip = ({
  String title,
  bool playing,
  VoidCallback toggle,
  VoidCallback close,
  Widget? preview,
});

dynamic _parseReply(List<int> bytes) => jsonDecode(utf8.decode(bytes));

class _PrivateStorage {
  const _PrivateStorage();
  static const _plugin = FlutterSecureStorage();
  static WindowsRecords? _windows;
  static Future<void> prepare() async {
    if (Platform.isWindows) {
      _windows = WindowsRecords((await getApplicationSupportDirectory()).path);
    }
  }

  Future<String?> read({required String key}) =>
      _windows?.read(key: key) ?? _plugin.read(key: key);
  Future<void> write({required String key, required String? value}) =>
      _windows?.write(key: key, value: value) ??
      _plugin.write(key: key, value: value);
  Future<void> delete({required String key}) =>
      _windows?.delete(key: key) ?? _plugin.delete(key: key);
  Future<Map<String, String>> readAll() =>
      _windows?.readAll() ?? _plugin.readAll();
}

class LedgerApi {
  static Future<void> prepareStorage() => _PrivateStorage.prepare();
  late final discovery = DiscoverySync(this);
  final _pendingReads = <String, Future<http.Response>>{};
  final briefChanges = ValueNotifier<int>(0);
  final _samples = <Json>[];
  final _sampler = Random();
  int _seenSamples = 0;
  Timer? _report;
  Future<void> Function()? beforeUpdate;
  bool recordPerformance = false;
  int? firstFrameMs;
  int _generation = 0;
  int get searchGeneration => _generation;
  void observe(
    String area,
    String phase,
    int milliseconds, {
    String outcome = 'ok',
  }) {
    if (!recordPerformance ||
        token.isEmpty ||
        offlineStart ||
        obscured.value ||
        !const {
          'shell',
          'shield',
          'projects',
          'health',
          'daily',
          'cinema',
          'music',
          'learning',
          'careers',
          'listen',
          'library-desk',
          'preferences',
          'handoff',
          'updates',
        }.contains(area)) {
      return;
    }
    // Uniform reservoir for normal observations, with eight dedicated
    // slots for failures. Retaining maxima would bias latency percentiles.
    final failure = outcome == 'failed';
    final index = failure ? -1 : _sampler.nextInt(++_seenSamples);
    if (index >= 16) {
      return;
    }
    final sample = <String, dynamic>{
      'area': area,
      'phase': phase,
      'ms': milliseconds.clamp(0, 120000),
      'outcome': outcome,
      'platform': windowsClient ? 'windows' : 'android',
      'build': 20700,
    };
    if (failure) {
      if (_samples.any(
            (e) =>
                e['outcome'] == 'failed' &&
                e['area'] == area &&
                e['phase'] == phase,
          ) ||
          _samples.where((e) => e['outcome'] == 'failed').length >= 8) {
        return;
      }
      _samples.add(sample);
    } else if (_seenSamples <= 16) {
      _samples.insert(0, sample);
    } else {
      _samples[index] = sample;
    }
    final lease = sessionRevision;
    _report ??= Timer(const Duration(minutes: 2), () async {
      _report = null;
      final batch = _samples.toList();
      _samples.clear();
      _seenSamples = 0;
      if (lease != sessionRevision ||
          offlineStart ||
          token.isEmpty ||
          obscured.value ||
          batch.isEmpty) {
        return;
      }
      try {
        await post('v1/client-timings', {'items': batch});
      } catch (_) {}
    });
  }

  late final transfers = TransferQueue(this);

  // Navigation and the pending transaction are in memory only for this login.
  Json? libraryJump, returnLesson;
  void rememberActivity(String app, String id, Json state) {
    if (id.isEmpty || token.isEmpty || offlineStart) {
      return;
    }
    unawaited(
      post('v1/handoff', {
        'op': 'save',
        'app': app,
        'id': id,
        'device': defaultTargetPlatform == TargetPlatform.windows
            ? 'Windows'
            : 'Android',
        'state': state,
      }).then<void>((_) {}, onError: (Object _) {}),
    );
  }

  final _noticeHandlers = <String, void Function(Json)>{};
  Json? _destination;
  int _destinationUntil = 0;
  void visitNotice(Json item) {
    _destination = item;
    _destinationUntil = DateTime.now().millisecondsSinceEpoch + 60000;
    deliverNotice(item['app']);
  }

  void deliverNotice(String app) {
    final handler = _noticeHandlers[app], item = _destination;
    if (handler != null && item != null && item['app'] == app) {
      _destination = null;
      if (_destinationUntil > DateTime.now().millisecondsSinceEpoch) {
        handler(item);
      }
    }
  }

  void Function() listenNotices(String app, void Function(Json) handle) {
    _noticeHandlers[app] = handle;
    scheduleMicrotask(() => deliverNotice(app));
    return () {
      if (identical(_noticeHandlers[app], handle)) {
        _noticeHandlers.remove(app);
      }
    };
  }

  final _sections = <String, Object>{};
  bool offlineStart = false;
  Json? suspendedRecord;
  final Set<String> _disabledShelves = {};
  T lastSection<T extends Object>(String app, T fallback) {
    final value = _sections[app];
    return value is T ? value : fallback;
  }

  void rememberSection(String app, Object section) {
    if (token.isNotEmpty) {
      _sections[app] = section;
    }
  }

  final iconLights = ValueNotifier<Json>({});
  final movieRatio = ValueNotifier<double>(0);
  final audioStrip = ValueNotifier<SessionStrip?>(null);
  final musicStrip = ValueNotifier<SessionStrip?>(null),
      cinemaStrip = ValueNotifier<SessionStrip?>(null);
  final focusStrip = ValueNotifier<Json?>(null);
  Timer? _focusBell;
  int _rangAt = 0;
  void focusUpdate(Json? data) {
    _focusBell?.cancel();
    final t = data?['timer'];
    if (t is! Json ||
        !['focus', 'break', 'long break'].contains(t['phase']) ||
        t['awaitingJoin'] == true) {
      focusStrip.value = null;
      return;
    }
    final end = t['end'] as int? ?? 0;
    final left =
        end - (data?['now'] as int? ?? DateTime.now().millisecondsSinceEpoch);
    if (left > 0 && (t['pausedAt'] ?? 0) == 0 && _rangAt != end) {
      _focusBell = Timer(Duration(milliseconds: left), () {
        if (focusStrip.value?['end'] != end || _rangAt == end) {
          return;
        }
        _rangAt = end;
        unawaited(
          const MethodChannel('lifeos/daily')
              .invokeMethod<void>('bell')
              .catchError((_) {}),
        );
      });
    }
    focusStrip.value = {
      'session': t['session'],
      'mode': t['mode'] ?? 'Focus',
      'activity': t['activity'] ?? 'Work',
      'start': t['start'],
      'version': data!['version'],
      'phase': t['phase'],
      'end': t['end'],
      'pausedAt': t['pausedAt'],
      'offset':
          (data['now'] ?? DateTime.now().millisecondsSinceEpoch) -
          DateTime.now().millisecondsSinceEpoch,
    };
  }

  static const storage = _PrivateStorage();
  static const driveGrantKey = 'notes.device.v1';
  final http.Client client;
  String origin = '';
  final wireOpen = ValueNotifier<String>('');
  final wireUnread = ValueNotifier<int>(0);
  Future<Json> morseOptions(String action) async {
    try {
      final session = token;
      final info =
          await morseAlerts.invokeMapMethod<String, dynamic>('status') ?? {};
      if (action == 'status') {
        return info;
      }
      if (action == 'bind' &&
          (info['enabled'] != true ||
              info['allowed'] != true ||
              info['running'] == true)) {
        return info;
      }
      final data = <String, dynamic>{};
      if (action == 'bind' || action == 'enable') {
        final reply = await post('v1/hobbies/alert-key', {});
        if (token != session || session.isEmpty) {
          return {};
        }
        data.addAll({'key': reply['key'], 'origin': origin});
      }
      return await morseAlerts.invokeMapMethod<String, dynamic>(action, data) ??
          {};
    } on MissingPluginException {
      return {};
    }
  }

  String _token = '';
  String get token => _token;
  set token(String value) {
    if (value != _token) {
      discovery.clear(erase: true);
      _sessionRevision++;
      _pendingReads.clear();
      _report?.cancel();
      _report = null;
      _samples.clear();
      _seenSamples = 0;
      audioStrip.value?.close();
      _sections.clear();
      _destination = null;
      _noticeHandlers.clear();
      suspendedRecord = null;
      offlineStart = false;
      if (_token.isNotEmpty) {
        final draftScope = privateDraftsKey;
        unawaited(
          exclusiveSessionStore(() => storage.delete(key: draftScope))
              .catchError((_) {}),
        );
        unawaited(clearVoiceCache(this));
        unawaited(clearShelves());
      }
      _disabledShelves.clear();
      libraryJump = null;
      returnLesson = null;
      if (_token.isNotEmpty) {
        unawaited(morseAlerts.invokeMethod<void>('forget').catchError((_) {}));
      }
      wireOpen.value = '';
      wireUnread.value = 0;
      transfers.clear();
      _hiddenFinance = null;
      iconLights.value = {};
      movieRatio.value = 0;
      audioStrip.value = null;
      musicStrip.value = null;
      cinemaStrip.value = null;
      _focusBell?.cancel();
      _rangAt = 0;
      focusStrip.value = null;
    }
    if (_token != value) {
      _profileKey = '';
      phoneEnvironments = {};
    }
    _token = value;
  }

  // The dashboard is disposed on every app switch. Keep this display choice
  // in the active session, without retaining any balances or access grants.
  (String, String)? _hiddenFinance;
  bool financeHidden(String member) => _hiddenFinance == (origin, member);
  void setFinanceHidden(String member, bool hidden) {
    _hiddenFinance = hidden ? (origin, member) : null;
  }

  final obscured = ValueNotifier<bool>(false);
  final preferences = ValueNotifier<Json>({});
  String _profileKey = '', appearanceRoute = '';
  Json phoneEnvironments = {};
  void Function()? accessDisabled;
  void Function()? leaseExpired;
  String syncDevice = '';
  String get privateDraftsKey =>
      'entrydrafts.${sha256.convert(utf8.encode('$origin/$token'))}';
  static const pendingKey = 'lifeos.encryptedJournal.v1';
  static const investmentDraftsKey = 'lifeos.investmentDrafts.v1';
  // Search pages and private editor recovery have session-specific keys.
  // They must not block the durable journal or another account's writes.
  Future<void>? _sessionWrites;
  Future<void> exclusiveSessionStore(Future<void> Function() action) {
    final result = (_sessionWrites ?? Future<void>.value()).then(
      (_) => action(),
    );
    late final Future<void> tail;
    tail = result.catchError((Object _) {}).whenComplete(() {
      if (identical(_sessionWrites, tail)) _sessionWrites = null;
    });
    _sessionWrites = tail;
    return result;
  }

  static Future<void>? _serial;
  Future<void> exclusiveStorage(Future<void> Function() action) {
    // All sessions share one keystore. An idle queue must not retain the
    // previous caller's zone or clear a newer write that has joined it.
    final result = (_serial ?? Future<void>.value()).then((_) => action());
    late final Future<void> tail;
    tail = result.catchError((Object _) {}).whenComplete(() {
      if (identical(_serial, tail)) {
        _serial = null;
      }
    });
    _serial = tail;
    return result;
  }

  // Sweep abandoned blocks once on an Android cold start. Queue reads on
  // other platforms never have to wait for a file channel.
  bool scanCleanupPending = Platform.isAndroid;
  static const scanChannel = MethodChannel('lifeos/cinema');
  static Future<void> retainScans(Iterable<Json> items) async {
    try {
      await scanChannel.invokeMethod('retainScans', {
        'ids': [for (final item in items) item['id']],
      });
    } on MissingPluginException {
      // The native file bridge is available only on Android.
    } on PlatformException {
      // Without its per-file key an abandoned file cannot be read.
      // An unlocked Finance session retries cleanup.
    }
  }

  Future<void> purgePending() => exclusiveStorage(() async {
    try {
      bool hasFiles = Platform.isAndroid;
      if (!hasFiles) {
        final raw = await storage.read(key: pendingKey);
        hasFiles = raw?.contains('"receipts"') ?? false;
      }
      await storage.delete(key: pendingKey);
      await storage.delete(key: investmentDraftsKey);
      if (hasFiles) {
        await retainScans([]);
      }
    } catch (_) {
      // A locked keystore cannot be read or replayed. Identity is checked on every open.
    }
  });
  int _accessRevision = 0, _sessionRevision = 0, deviceTimeout = -1;
  int get accessRevision => _accessRevision;
  int get sessionRevision => _sessionRevision;
  String? narrationApp;
  bool narrationMayContinue = false;

  // A workspace change invalidates screen requests. Only active, unrestricted
  // narration may outlive that screen. Locks invalidate both lifetimes.
  void changeAccess({bool switching = false}) {
    if (switching) {
      _accessRevision++;
      if (!narrationMayContinue) {
        audioStrip.value?.close();
      }
    } else {
      accessRevision++;
    }
  }

  set accessRevision(int value) {
    _accessRevision = value;
    discovery.clear(erase: true);
    _sessionRevision++;
    audioStrip.value?.close();
  }

  bool authenticating = false;
  void Function()? lockRequired;
  void Function(Json)? financeStatus;
  Future<void> Function()? manualLock;
  bool favoriteBusy = false;
  Future<void> Function()? prepareMusic;
  void Function(String)? launchApp;
  VoidCallback? openLibrary;
  VoidCallback? openCinema;
  VoidCallback? openMusic,
      openHealth,
      openDailyFocus,
      openHobbies,
      openLearning,
      openToolbox,
      openAtlas;

  bool locked(Object error) {
    if (error is ApiFailure &&
        error.code == 403 &&
        error.reason == 'Finance access is disabled') {
      accessDisabled?.call();
      return true;
    }
    if (error is! ApiFailure || error.code != 423) {
      return false;
    }
    lockRequired?.call();
    return true;
  }

  Future<void> authenticateDevice() async {
    if (authenticating) {
      throw const ApiFailure('Complete the current device prompt.');
    }
    authenticating = true;
    try {
      final verified = windowsClient
          ? await LocalAuthentication().authenticate(
              localizedReason: 'Unlock LifeOS',
            )
          : await const MethodChannel('ledger/auth')
                .invokeMethod<bool>('authenticate');
      if (verified != true) {
        throw const ApiFailure('Device authentication is required.');
      }
    } finally {
      authenticating = false;
    }
  }

  Future<void> setDeviceTimeout(int minutes) async {
    await authenticateDevice();
    await storage.write(key: 'deviceLockMinutes', value: '$minutes');
    deviceTimeout = minutes;
    if (minutes >= 0) {
      await _hideDailyWidget();
    }
  }

  Future<void> _hideDailyWidget() async {
    try {
      await const MethodChannel('lifeos/daily')
          .invokeMethod<void>('hideDashboard');
    } on MissingPluginException {
      // Other platforms have no home screen widget.
    } on PlatformException {
      // Always continue locking the private module.
    }
  }

  LedgerApi({http.Client? client}) : client = client ?? http.Client();

  Future<void> restore() async {
    deviceTimeout =
        int.tryParse(await storage.read(key: 'deviceLockMinutes') ?? '') ?? -1;
    final data = await storage.read(key: 'connection');
    if (data != null) {
      final saved = jsonDecode(data) as Json;
      origin = parseServer(saved['origin']);
      token = saved['token'] ?? '';
      if (token.isNotEmpty) {
        unawaited(_purgeRetiredShelves());
      }
    } else {
      const server = String.fromEnvironment('LEDGER_URL');
      if (server.isNotEmpty) {
        origin = parseServer(server);
      }
    }
  }

  Future<void> persist(String newToken) async {
    final replaced = newToken != token && token.isNotEmpty;
    token = newToken;
    if (replaced) {
      await _hideDailyWidget();
    }
    await storage.write(
      key: 'connection',
      value: jsonEncode({'origin': origin, 'token': newToken}),
    );
  }

  Future<void> forget() async {
    token = '';
    await _hideDailyWidget();
    origin = '';
    syncDevice = '';
    await purgePending();
    await storage.delete(key: 'connection');
    await storage.delete(key: driveGrantKey);
  }

  Future<Uint8List> profileAvatar() async => (await _send(
    http.Request('GET', Uri.parse('$origin/api/v1/profile/avatar')),
  )).bodyBytes;

  Future<http.Response> _send(
    http.BaseRequest request, {
    bool authenticated = true,
    Duration timeout = const Duration(seconds: 35),
    Future<http.Response> Function(http.StreamedResponse)? consume,
  }) async {
    if (request.url.scheme != 'https' || request.url.origin != origin) {
      throw const ApiFailure('Invalid server address.');
    }
    request.followRedirects = false;
    request.headers['X-Client'] = windowsClient ? 'windows' : 'android';
    request.headers['X-Ledger'] = '1';
    if (authenticated && token.isNotEmpty) {
      request.headers['Authorization'] = 'Bearer $token';
      if (syncDevice.isNotEmpty &&
          (request.url.path == '/api/v1/finance/transactions' ||
              request.url.path == '/api/v1/finance/transactions/status' ||
              request.url.path == '/api/v1/finance/plans' ||
              request.url.path == '/api/v1/finance/plans/status') &&
          request.method == 'POST') {
        request.headers['X-LifeOS-Device'] = syncDevice;
      }
    }
    if (request.url.path.startsWith('/api/v1/preferences') ||
        request.url.path == '/api/v1/inbox') {
      request.headers['X-LifeOS-Daily'] = '2';
      request.headers['X-LifeOS-Shell'] = '2';
    }
    final revision = accessRevision;
    final session = token;
    final lease = sessionRevision;
    try {
      final streamed = await client.send(request).timeout(timeout);
      final response =
          await (consume != null &&
                      streamed.statusCode >= 200 &&
                      streamed.statusCode < 300
                  ? consume(streamed)
                  : http.Response.fromStream(streamed))
              .timeout(timeout);
      if (authenticated &&
          (session != token ||
              revision != accessRevision &&
                  !request.url.path.startsWith('/api/v1/music/') &&
                  !(consume != null && lease == sessionRevision) &&
                  !(lease == sessionRevision &&
                      const {
                        '/api/v1/listen',
                        '/api/v1/listen-position',
                      }.contains(request.url.path)))) {
        throw const ApiFailure('The session changed. Reopen this screen.');
      }
      if (authenticated &&
          response.statusCode == 423 &&
          !request.url.path.startsWith('/api/v1/cinema/') &&
          !request.url.path.startsWith('/api/v1/music/') &&
          !request.url.path.startsWith('/api/v1/daily/') &&
          !request.url.path.startsWith('/api/v1/health/') &&
          !request.url.path.startsWith('/api/v1/hobbies/') &&
          !request.url.path.startsWith('/api/v1/atlas/') &&
          !request.url.path.startsWith('/api/v1/toolbox/') &&
          !request.url.path.startsWith('/api/v1/research/') &&
          !request.url.path.startsWith('/api/v1/learning/') &&
          !request.url.path.startsWith('/api/v1/mind/') &&
          !request.url.path.startsWith('/api/v1/mind-journal/') &&
          !const [
            'markets',
            'diary',
            'careers',
            'shield',
            'projects',
            'forecasts',
            'mesh',
          ].any((app) => request.url.path.startsWith('/api/v1/$app/'))) {
        lockRequired?.call();
      }
      if (response.statusCode < 200 || response.statusCode >= 300) {
        String message = 'Request failed (${response.statusCode}).';
        try {
          final payload = jsonDecode(utf8.decode(response.bodyBytes));
          final error = payload is Json ? payload['error'] : null;
          if (error is String && error.length < 400) {
            message = error;
          }
        } on FormatException {
          /* Non-JSON gateway response. */
        }
        if (consume != null && [429, 503].contains(response.statusCode)) {
          final retry = transferRetryDelay(response.headers['retry-after']);
          transfers.slowDown(retry * 1000);
          if (retry > 0) {
            throw _TransferDelay(retry, response.statusCode);
          }
        }
        final failure = ApiFailure(message, response.statusCode);
        if (authenticated && response.statusCode == 403) {
          locked(failure);
        }
        if (authenticated &&
            session == token &&
            [401, 403, 423].contains(failure.code)) {
          final route = request.url.pathSegments;
          if (failure.code == 401) {
            suspendedRecord = null;
            discovery.clear(erase: true);
            unawaited(clearShelves());
          } else if (route.length >= 3 && route[1] == 'v1') {
            discovery.invalidate(route[2], revoke: true);
            unawaited(forgetShelf(route[2]));
          }
        }
        throw failure;
      }
      return response;
    } on TimeoutException {
      throw const ApiFailure(
        'The server took too long. Refresh before retrying.',
        0,
        true,
      );
    } on TlsException {
      throw const ApiFailure(
        'Cannot verify the secure connection. Check the server address, certificate and device time.',
      );
    } on SocketException {
      throw const ApiFailure('No network connection.', 0, true);
    } on http.ClientException {
      throw const ApiFailure(
        'Unable to reach this HTTPS server. Check the address and connection.',
        0,
        true,
      );
    }
  }

  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    final req = http.Request(method, Uri.parse('$origin/api/$path'));
    req.headers['X-LifeOS-Client'] =
        defaultTargetPlatform == TargetPlatform.windows ? 'Windows' : 'Android';
    if (method != 'GET') {
      req.headers['Content-Type'] = 'application/json';
      final outgoing =
          path == 'v1/preferences' && method == 'PUT' && body != null
          ? _accountSettings(body, req)
          : body;
      req.bodyBytes = utf8.encode(jsonEncode(outgoing ?? {}));
    }
    if (key != null) {
      req.headers['Idempotency-Key'] = key;
    }
    if (method == 'POST' &&
        const {
          'v1/daily/pin',
          'v1/health/pin',
          'v1/mind/pin',
          'v1/daily/lock',
          'v1/health/lock',
          'v1/mind/lock',
          'v1/daily/purge',
        }.contains(path)) {
      await _hideDailyWidget();
    }
    return transfers.post(path, body, () async {
      final revision = accessRevision, lease = sessionRevision;
      final parts = path.split('/');
      final area = parts.length >= 2 ? parts[1].split('?').first : 'shell';
      final shared =
          authenticated &&
          token.isNotEmpty &&
          key == null &&
          (method == 'POST' &&
                  const {
                    'v1/learning/open',
                    'v1/learning/list',
                    'v1/music/library',
                    'v1/projects/list',
                    'v1/daily/snapshot',
                    'v1/health/snapshot',
                    'v1/health/period',
                  }.contains(path) ||
              path == 'v1/library-desk' &&
                  const {'search', 'index'}.contains(body?['mode']));
      if (!shared && method != 'GET' && path != 'v1/client-timings') {
        _generation++;
      }
      final timer = Stopwatch()..start();
      Future<http.Response> send() => _send(req, authenticated: authenticated);
      late final http.Response response;
      try {
        if (shared) {
          final id =
              '$origin/$lease/$revision/$_generation/$path/${sha256.convert(req.bodyBytes)}';
          final prepared = discovery.take(path, body);
          response = prepared != null
              ? http.Response.bytes(prepared, 200)
              : await _pendingReads.putIfAbsent(
                  id,
                  () => send().whenComplete(() {
                    _pendingReads.remove(id);
                  }),
                );
        } else {
          response = await send();
        }
      } catch (_) {
        if (lease == sessionRevision) {
          observe(
            area,
            'request',
            timer.elapsedMilliseconds,
            outcome: 'failed',
          );
        }
        rethrow;
      }
      if (path != 'v1/client-timings') {
        observe(
          area,
          'request',
          timer.elapsedMilliseconds,
          outcome: timer.elapsedMilliseconds >= 1200 ? 'slow' : 'ok',
        );
      }
      if (response.bodyBytes.isEmpty) {
        return {};
      }
      timer.reset();
      final result = response.bodyBytes.length < 98304
          ? _parseReply(response.bodyBytes)
          : await compute(_parseReply, response.bodyBytes);
      if (authenticated &&
          (lease != sessionRevision ||
              (revision != accessRevision &&
                  !path.startsWith('v1/music/') &&
                  !path.startsWith('v1/listen')))) {
        throw const ApiFailure('The session changed. Reopen this screen.');
      }
      if (path != 'v1/client-timings') {
        observe(
          area,
          'decode',
          timer.elapsedMilliseconds,
          outcome: timer.elapsedMilliseconds >= 40 ? 'slow' : 'ok',
        );
      }
      if (result is! Json) {
        throw const ApiFailure('Unexpected response from this server.');
      }
      if (shared) discovery.remember(path, body);
      if (authenticated &&
          method != 'GET' &&
          !shared &&
          (RegExp(
                r'/(save|create|import|edit|move|delete|remove|erase|purge|complete|pin|lock|unlock|update|rename|replace|schedule|archive|restore|finish|transactions)$',
              ).hasMatch(path) ||
              method == 'DELETE')) {
        discovery.invalidate(
          area,
          revoke: path.endsWith('/pin') || path.endsWith('/lock'),
        );
      }
      if (method == 'POST' && path.endsWith('/pin')) {
        await forgetShelf(path.split('/')[1]);
      }
      if (authenticated &&
          method != 'GET' &&
          RegExp(
            r'^v1/(daily|mind|health|projects|preferences)/(save|erase|targets|complete|finish|weather|move|edit|schedule|accept|unlock|pin|lock)$',
          ).hasMatch(path)) {
        briefChanges.value++;
      }
      if (authenticated && path == 'v1/preferences') {
        offlineStart = false;
      }
      if (authenticated &&
          (path == 'v1/preferences' ||
              path == 'v1/preferences/favorite' ||
              path == 'v1/preferences/weather') &&
          result['locale'] != null) {
        return localDisplay(
          result,
          response.headers['x-lifeos-profile'],
          method == 'PUT' ? body : null,
        );
      }
      return result;
    });
  }

  Future<Json> post(String path, Json body, {String? key}) =>
      request(path, method: 'POST', body: body, key: key);

  Future<Json> addProgressPhoto(
    Uint8List image,
    String day,
    String angle,
  ) async {
    final req = http.Request(
      'POST',
      Uri.parse('$origin/api/v1/health/photo-add'),
    );
    req.headers.addAll({
      'Content-Type': 'application/octet-stream',
      'X-Photo-Day': day,
      'X-Photo-Angle': angle,
    });
    req.bodyBytes = image;
    return jsonDecode(
      utf8.decode(
        (await _send(req, timeout: const Duration(minutes: 2))).bodyBytes,
      ),
    ) as Json;
  }

  Future<Uint8List> progressPhotoBytes(String path) async {
    if (!RegExp(r'^/api/v1/health/file/[a-zA-Z0-9_-]{43}$').hasMatch(path)) {
      throw const ApiFailure('Invalid photo link.');
    }
    return (await _send(http.Request('GET', Uri.parse(origin + path))))
        .bodyBytes;
  }

  Future<Uint8List> labelImage(String code, String picture) async {
    if (!RegExp(r'^off-[0-9]{8,14}$').hasMatch(code) ||
        !RegExp(r'^[a-f0-9]{64}$').hasMatch(picture)) {
      throw const FormatException();
    }
    return (await _send(
      http.Request(
        'GET',
        Uri.parse('$origin/api/v1/catalog/label/$code/$picture'),
      ),
    )).bodyBytes;
  }

  Future<Json> analyzeMeal(
    Uint8List image, {
    bool optionalCloud = false,
    bool machine = false,
    bool panel = false,
  }) async {
    final req = http.Request(
      'POST',
      Uri.parse(
        '$origin/api/v1/health/${machine
            ? (optionalCloud ? "machine?vision=yes" : "machine")
            : panel
            ? "recognize?panel=yes"
            : optionalCloud
            ? "scan"
            : "recognize"}',
      ),
    );
    req.headers['Content-Type'] = 'application/octet-stream';
    final owner = token, revision = accessRevision;
    req.bodyBytes = await prepareMealPhoto(image);
    if (owner != token || owner.isEmpty || accessRevision != revision) {
      throw const ApiFailure('Sign in again to scan.');
    }
    return jsonDecode(
      utf8.decode(
        (await _send(req, timeout: const Duration(seconds: 28))).bodyBytes,
      ),
    ) as Json;
  }

  Future<Json> musicPart(
    String upload,
    int offset,
    Uint8List bytes, {
    bool learning = false,
    bool research = false,
    bool toolbox = false,
  }) async {
    final req = http.Request(
      'POST',
      Uri.parse(
        origin +
            (toolbox
                ? '/api/v1/toolbox/chunk'
                : research
                ? '/api/v1/research/chunk'
                : learning
                ? '/api/v1/learning/chunk'
                : '/api/v1/music/chunk'),
      ),
    );
    req.headers.addAll({
      'X-Upload': upload,
      'X-Offset': '$offset',
      'Content-Type': 'application/octet-stream',
    });
    req.bodyBytes = bytes;
    return transfers.post(
      req.url.path.substring(5),
      {'id': upload},
      () async => jsonDecode(utf8.decode((await _send(req)).bodyBytes)) as Json,
    );
  }

  Future<Uint8List> toolboxBytes(String path) async {
    if (!RegExp(r'^/api/v1/toolbox/(file|archive)/[a-zA-Z0-9_-]{43}$')
        .hasMatch(path)) {
      throw const ApiFailure('Invalid Toolbox file.');
    }
    return transfers.run(
      'toolbox',
      'download',
      'Toolbox file',
      (_) async =>
          (await _send(http.Request('GET', Uri.parse(origin + path))))
              .bodyBytes,
    );
  }

  Future<Uint8List> researchBytes(String path) async {
    if (!RegExp(r'^/api/v1/research/file/[a-zA-Z0-9_-]{43}$').hasMatch(path)) {
      throw const ApiFailure('Invalid research archive.');
    }
    return transfers.run(
      'research',
      'download',
      'Research file',
      (_) async =>
          (await _send(http.Request('GET', Uri.parse(origin + path))))
              .bodyBytes,
    );
  }

  Uri learningUri(String path) {
    if (!RegExp(r'^/api/v1/learning/file/[a-zA-Z0-9_-]{43}$').hasMatch(path)) {
      throw const ApiFailure('Invalid course attachment.');
    }
    return Uri.parse(origin + path);
  }

  final _streams = <Uri, _SequentialTransfer>{};
  final _rangeTags = <Uri, String>{};
  final _parts = <String, Future<Uint8List>>{};
  void _clearRanges() {
    for (final transfer in _streams.values.toList()) {
      transfer.close();
    }
    _rangeTags.clear();
    _parts.clear();
  }

  Future<Uint8List> _resource(
    Uri url,
    int? start,
    int? end,
    int? expected,
  ) async {
    if (start == null) {
      return (await _send(http.Request('GET', url))).bodyBytes;
    }
    if (start < 0 ||
        end == null ||
        end < start ||
        expected != null && end >= expected) {
      throw const ApiFailure('Invalid byte range.');
    }
    final session = sessionRevision, epoch = accessRevision;
    final key = '$session/$epoch/$url/$start/$end/$expected';
    final existing = _parts[key];
    if (existing != null) {
      return existing;
    }
    bool current() => session == sessionRevision;
    Future<Uint8List> pull() async {
      final count = end - start + 1;
      for (int attempt = 0; ; attempt++) {
        if (!current()) {
          throw const ApiFailure('Access changed. Unlock the app.');
        }
        try {
          final previous = _streams[url];
          if (previous != null &&
              previous.position == start &&
              previous.current() &&
              !previous.busy) {
            final bytes = await previous.read(start, count);
            if (!current()) {
              throw const ApiFailure('Access expired.');
            }
            return bytes;
          }
          if (previous != null &&
              previous.current() &&
              previous.position != start) {
            throw const ApiFailure(
              'This source needs the complete file. Finish downloading before seeking.',
            );
          }
          final req = http.Request('GET', url)
            ..headers['Range'] = 'bytes=$start-$end';
          final tag = _rangeTags[url];
          if (tag != null) {
            req.headers['If-Match'] = tag;
          }
          final result = await _send(
            req,
            consume: (response) async {
              if (!current()) {
                await response.stream.listen(null).cancel();
                throw const ApiFailure('Access changed.');
              }
              final prior = _rangeTags[url];
              final identity = response.headers['etag'];
              if (prior != null && identity != prior) {
                await response.stream.listen(null).cancel();
                _streams[url]?.close();
                throw const ApiFailure(
                  'The source changed. Refresh and retry.',
                  412,
                );
              }
              if (identity != null &&
                  identity.startsWith('"') &&
                  identity.endsWith('"') &&
                  identity.length <= 160) {
                _rangeTags[url] = identity;
                if (_rangeTags.length > 128) {
                  _rangeTags.remove(_rangeTags.keys.first);
                }
              }
              if (response.statusCode == 200 &&
                  response.contentLength != null &&
                  response.contentLength! > end &&
                  (expected == null || expected == response.contentLength)) {
                // An origin which ignores Range can be consumed sequentially,
                // retaining only the current block and a paused stream.
                _streams[url]?.close();
                late _SequentialTransfer stream;
                stream = _SequentialTransfer(response, current, () {
                  if (identical(_streams[url], stream)) {
                    _streams.remove(url);
                  }
                });
                _streams[url] = stream;
                return http.Response.bytes(
                  await stream.read(start, count),
                  200,
                );
              }
              if (response.statusCode != 206 ||
                  !validTransferRange(
                    response.headers['content-range'],
                    start,
                    end,
                    expected,
                  ) ||
                  response.contentLength != null &&
                      response.contentLength != count) {
                await response.stream.listen(null).cancel();
                throw const ApiFailure(
                  'The source changed. Refresh and retry.',
                );
              }
              final buffer = BytesBuilder(copy: false);
              await for (final bytes in response.stream) {
                if (!current() || buffer.length + bytes.length > count) {
                  throw const ApiFailure('Invalid file range.');
                }
                buffer.add(bytes);
              }
              if (buffer.length != count) {
                throw const ApiFailure('Incomplete download.', 0, true);
              }
              return http.Response.bytes(buffer.takeBytes(), 206);
            },
          );
          return result.bodyBytes;
        } on ApiFailure catch (e) {
          if (e.code == 412) {
            _rangeTags.remove(url);
            _streams[url]?.close();
            throw const ApiFailure(
              'The source changed. Refresh and retry.',
              412,
            );
          }
          if (attempt >= 3 ||
              !e.network && ![408, 429, 500, 502, 503, 504].contains(e.code)) {
            rethrow;
          }
          final delay = e is _TransferDelay ? e.seconds : 1 << attempt;
          if (delay > 90) {
            rethrow;
          }
          await Future<void>.delayed(Duration(seconds: delay));
        }
      }
    }

    final future = pull();
    _parts[key] = future;
    try {
      return await future;
    } finally {
      if (identical(_parts[key], future)) {
        _parts.remove(key);
      }
    }
  }

  Future<Uint8List> learningBytes(String path, {int? start, int? end}) =>
      _resource(learningUri(path), start, end, null);

  Uri musicUri(String path) {
    if (!RegExp(r'^/api/v1/music/file/[a-zA-Z0-9_-]{43}$').hasMatch(path)) {
      throw const ApiFailure('Invalid Music resource.');
    }
    return Uri.parse('$origin$path');
  }

  Future<Uint8List> musicBytes(
    String path, {
    int? start,
    int? end,
    int? expected,
  }) => _resource(musicUri(path), start, end, expected);

  Future<Json> cinema(
    String action, {
    Json body = const {},
    String grant = '',
    Uint8List? chunk,
    String? upload,
    int? offset,
  }) async {
    final req = http.Request(
      'POST',
      Uri.parse('$origin/api/v1/cinema/$action'),
    );
    req.headers.addAll({
      'X-Cinema-Scope': grant.isEmpty ? 'library' : 'personal',
      if (grant.isNotEmpty) 'X-Cinema-Grant': grant,
      'Content-Type': chunk == null
          ? 'application/json'
          : 'application/octet-stream',
      'X-Upload': ?upload,
      if (offset != null) 'X-Offset': '$offset',
    });
    req.bodyBytes = chunk ?? utf8.encode(jsonEncode(body));
    Future<Json> send() async {
      final response = await _send(
        req,
        timeout: Duration(seconds: action == 'finish' ? 85 : 40),
      );
      return jsonDecode(utf8.decode(response.bodyBytes)) as Json;
    }

    return grant.isNotEmpty
        ? send()
        : transfers.post(
            'v1/cinema/$action',
            upload == null ? body : {'id': upload},
            send,
          );
  }

  Uri cinemaUri(String path) {
    if (!RegExp(r'^/api/v1/cinema/play/[A-Za-z0-9_-]{43}$').hasMatch(path)) {
      throw const ApiFailure('Invalid playback permission.');
    }
    return Uri.parse('$origin$path');
  }

  Future<Uint8List> cinemaBytes(
    String path, {
    int? start,
    int? end,
    int? expected,
  }) => _resource(cinemaUri(path), start, end, expected);

  Future<Json> upload(
    String path,
    Upload upload,
    Map<String, String> fields,
  ) async {
    return transfers.run('finance', 'upload', 'File upload', (_) async {
      final req = http.MultipartRequest('POST', Uri.parse('$origin/api/$path'));
      req.fields.addAll(fields);
      req.files.add(
        http.MultipartFile.fromBytes(
          'file',
          upload.bytes,
          filename: upload.name,
        ),
      );
      final response = await _send(req, timeout: const Duration(seconds: 90));
      return jsonDecode(utf8.decode(response.bodyBytes)) as Json;
    }, total: upload.bytes.length);
  }

  Future<bool> downloadDocument(Json document) async {
    return transfers.run('finance', 'download', 'Document', (_) async {
      final response = await _send(
        http.Request(
          'GET',
          Uri.parse('$origin/api/documents/${document['id']}'),
        ),
      );
      if (document['sha256'] != null &&
          sha256.convert(response.bodyBytes).toString() != document['sha256']) {
        throw const ApiFailure(
          'This file has changed. Refresh before downloading.',
        );
      }
      return _save(response, document['name'], csv: false);
    });
  }

  Future<bool> download(String path, String name) async {
    return transfers.run('finance', 'export', 'Export', (_) async {
      final response = await _send(
        http.Request('GET', Uri.parse('$origin/api/$path')),
      );
      return _save(response, name, csv: path.startsWith('export'));
    });
  }

  Future<bool> _save(
    http.Response response,
    String name, {
    required bool csv,
  }) async {
    final type = csv
        ? 'text/csv'
        : response.headers['content-type']?.split(';').first ??
              'application/octet-stream';
    if (windowsClient) {
      return await FilePicker.saveFile(
            fileName: name,
            bytes: response.bodyBytes,
            mimeType: type,
          ) !=
          null;
    }
    return await device.invokeMethod<bool>('save', {
          'bytes': response.bodyBytes,
          'name': name,
          'type': type,
        }) ??
        false;
  }

  Future<bool> exportPersonal(
    Json body, {
    void Function(int)? onProgress,
  }) async {
    final lease = sessionRevision;
    final endpoint = origin;
    void check() {
      if (lease != sessionRevision || endpoint != origin || obscured.value) {
        throw const ApiFailure('Unlock LifeOS and retry the export.');
      }
    }

    final scope = body['scope'];
    if (scope is! String || !RegExp(r'^[a-z]+$').hasMatch(scope)) {
      throw const ApiFailure('Select a private category.');
    }
    final name = 'lifeos-$scope.zip';
    final destination = windowsClient
        ? await FilePicker.pickDirectory(
            dialogTitle: 'Save a new copy of $name',
          )
        : null;
    if (windowsClient && destination == null) return false;
    check();
    // Keep Android output private until the download is complete and a
    // destination has been chosen. Windows moves the new file on the same disk.
    final folder = destination == null
        ? await getTemporaryDirectory()
        : Directory.fromUri(destination);
    final temp = await folder.createTemp('lifeos-private-');
    final file = File.fromUri(temp.uri.resolve('export.part'));
    var cancelled = false;
    try {
      final req =
          http.Request('POST', Uri.parse('$endpoint/api/v1/privacy/export'))
            ..headers['Content-Type'] = 'application/json'
            ..body = jsonEncode(body);
      check();
      await _send(
        req,
        timeout: const Duration(minutes: 30),
        consume: (response) async {
          if (response.headers['content-type'] != 'application/zip') {
            await response.stream.listen(null).cancel();
            throw const ApiFailure(
              'The server did not return a ZIP. Check your server version.',
            );
          }
          final out = await file.open(mode: FileMode.write);
          var written = 0;
          var next = 0;
          try {
            await for (final chunk in response.stream.timeout(
              const Duration(seconds: 90),
            )) {
              check();
              if (cancelled) {
                throw const ApiFailure('The export was interrupted.');
              }
              await out.writeFrom(chunk);
              written += chunk.length;
              if (written >= next) {
                onProgress?.call(written);
                next = written + 512 * 1024;
              }
            }
          } finally {
            await out.close();
          }
          // The server emits no ZIP comment. A missing final directory means
          // this response was truncated by a proxy or an expired access grant.
          final reader = await file.open();
          try {
            if (written < 22) {
              throw const ApiFailure('Incomplete export. Please retry.');
            }
            await reader.setPosition(written - 22);
            final footer = await reader.read(22);
            if (footer.length != 22 ||
                footer[0] != 80 ||
                footer[1] != 75 ||
                footer[2] != 5 ||
                footer[3] != 6 ||
                footer[20] != 0 ||
                footer[21] != 0) {
              throw const ApiFailure('Incomplete export. Please retry.');
            }
          } finally {
            await reader.close();
          }
          return http.Response('', response.statusCode);
        },
      );
      check();
      if (windowsClient) {
        final target = File.fromUri(
          folder.uri.resolve(
            'lifeos-$scope-${DateTime.now().microsecondsSinceEpoch}.zip',
          ),
        );
        if (await target.exists()) {
          throw const ApiFailure('Choose another export folder.');
        }
        await file.rename(target.path);
        return true;
      }
      return await device.invokeMethod<bool>('savePrivacy', {
            'file': file.path,
            'name': name,
            'type': 'application/zip',
          }) ??
          false;
    } on FileSystemException {
      throw const ApiFailure(
        'Check free space and write access, then retry your export.',
      );
    } finally {
      cancelled = true;
      if (await file.exists()) await file.delete();
      await temp.delete();
    }
  }

  // Update tracks belong to this installation and server. A second device
  // should never enroll in pre-release software through preference sync.
  String updateChannel = 'stable';
  String get _channelKey =>
      'release_channel.${sha256.convert(utf8.encode(origin))}';
  String get updateQuery => updateChannel == 'beta' ? '?channel=beta' : '';

  Future<void> readUpdateChannel() async {
    final key = _channelKey;
    final saved = await storage.read(key: key);
    if (key == _channelKey) updateChannel = saved == 'beta' ? 'beta' : 'stable';
  }

  Future<void> chooseUpdateChannel(String channel) async {
    if (channel != 'stable' && channel != 'beta') {
      throw const ApiFailure('Choose Stable or Beta.');
    }
    final key = _channelKey;
    await storage.write(key: key, value: channel);
    if (key != _channelKey) return;
    updateChannel = channel;
    _lastRelease = null;
    if (!windowsClient && token.isNotEmpty) {
      await _watchUpdates(origin, 0, channel);
    }
  }

  DateTime? _releaseTime;
  String _lastChannel = '';
  String _releaseOrigin = '';
  Future<Json?>? _lastRelease;
  Future<Json?> checkPublished({bool force = false}) {
    if (force ||
        _lastRelease == null ||
        origin != _releaseOrigin ||
        updateChannel != _lastChannel ||
        DateTime.now().difference(_releaseTime!) >=
            const Duration(minutes: 15)) {
      _releaseOrigin = origin;
      _releaseTime = DateTime.now();
      final endpoint = origin;
      final selected = _lastChannel = updateChannel;
      _lastRelease = publishedRelease(channel: selected).then((metadata) {
        if (selected != updateChannel) return null;
        if (metadata != null &&
            origin == endpoint &&
            token.isNotEmpty &&
            endpoint.startsWith('https://')) {
          unawaited(_watchUpdates(endpoint, metadata['versionCode'], selected));
        }
        return metadata;
      });
    }
    return _lastRelease!;
  }

  // Release availability never waits for Android to accept a background job.
  static Future<bool> updateWifiOnly() async =>
      await storage.read(key: 'update_wifi_only') == 'true';

  Future<void> _watchUpdates(String endpoint, int build, String channel) async {
    try {
      final wifi = await updateWifiOnly();
      if (endpoint != origin || channel != updateChannel || token.isEmpty) {
        return;
      }
      await device.invokeMethod<void>('watchUpdates', {
        'channel': channel,
        'origin': endpoint,
        'versionCode': build,
        'wifiOnly': wifi,
      });
    } on MissingPluginException {
      /* No Android scheduler on this platform. */
    } on PlatformException {
      /* Keep manual installation available. */
    }
  }

  Future<int> installedBuild() async {
    final installed = await device.invokeMethod<int>('version');
    if (installed == null || installed <= 0) {
      throw const ApiFailure('Could not read the installed build.');
    }
    return installed;
  }

  // A missing manifest is different from a server publishing our build.
  Future<Json?> publishedRelease({String channel = 'stable'}) async {
    if (channel != 'stable' && channel != 'beta') {
      throw const ApiFailure('Unknown update channel.');
    }
    try {
      final info = await request(
        channel == 'beta' ? 'release?channel=beta' : 'release',
        authenticated: false,
      );
      if ((info['channel'] ?? 'stable') != channel) {
        throw const ApiFailure(
          'This server does not offer that update channel.',
        );
      }
      final code = info['versionCode'];
      final name = info['versionName'];
      final hash = info['sha256'];
      final path = info['url'];
      if (code is! int ||
          code <= 0 ||
          code > 2147483647 ||
          name is! String ||
          name.trim().isEmpty ||
          name.length > 64 ||
          hash is! String ||
          path is! String ||
          path.isEmpty) {
        throw const ApiFailure('Invalid update details.');
      }
      final url = Uri.parse(origin).resolve(path);
      if (url.scheme != 'https' ||
          url.origin != origin ||
          url.userInfo.isNotEmpty ||
          url.path != '/api/app.apk' ||
          url.hasQuery ||
          url.hasFragment ||
          !RegExp(r'^[A-Fa-f0-9]{64}$').hasMatch(hash)) {
        throw const ApiFailure('Invalid update details.');
      }
      return {
        'versionName': name.trim(),
        'versionCode': code,
        'sha256': hash,
        'url': url.toString(),
        for (final field in const [
          'sizeBytes',
          'channel',
          'minSdk',
          'releaseNotes',
          'signingCertSha256',
          'revision',
          'minimumApi',
          'maximumApi',
          'architectures',
        ])
          if (info[field] != null) field: info[field],
      };
    } on ApiFailure catch (e) {
      if (e.code == 404) {
        return null;
      }
      rethrow;
    }
  }
}

Future<Upload?> pickFile({
  bool camera = false,
  bool csv = false,
  bool anyFile = false,
  int? maxBytes,
}) async {
  if (windowsClient && !camera) {
    final file = (await FilePicker.pickFiles(
      type: anyFile ? FileType.any : FileType.custom,
      allowedExtensions: anyFile
          ? null
          : csv
          ? const ['csv']
          : const ['jpg', 'jpeg', 'png'],
    )).firstOrNull;
    if (file == null) {
      return null;
    }
    final limit = maxBytes ?? 32 * 1024 * 1024;
    final mb = limit ~/ (1024 * 1024);
    final tooLarge = ApiFailure('Choose a file up to $mb MiB.');
    if ((await file.length() ?? 0) > limit) {
      throw tooLarge;
    }
    final bytes = BytesBuilder(copy: false);
    await for (final chunk in file.readAsByteStream()) {
      if (bytes.length + chunk.length > limit) {
        throw tooLarge;
      }
      bytes.add(chunk);
    }
    return (
      name: file.name.replaceAll(RegExp(r'[\x00-\x1F/\\"]'), '_'),
      bytes: bytes.takeBytes(),
    );
  }
  final data = await device.invokeMapMethod<String, dynamic>(
    camera ? 'camera' : 'pick',
    {'csv': csv || anyFile},
  );
  if (data == null) {
    return null;
  }
  return (
    name: data['name'].toString().replaceAll(RegExp(r'[\x00-\x1F/\\"]'), '_'),
    bytes: data['bytes'] as Uint8List,
  );
}
