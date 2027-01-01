part of 'main.dart';

final _companion = _CompanionController();
const _windowTools = {
  'daily': ('Focus timer', Icons.timelapse, 'daily'),
  'music': ('Music', Icons.graphic_eq, 'music'),
  'calculator': ('Calculate & convert', Icons.calculate_outlined, 'toolbox'),
  'markets': ('Market ticker', Icons.candlestick_chart_outlined, 'markets'),
  'projects': ('Current task', Icons.checklist, 'projects'),
  'learning': ('Flashcards', Icons.style_outlined, 'learning'),
  'agenda': ('Calendar agenda', Icons.calendar_today_outlined, 'daily'),
};

class _CompanionController with WidgetsBindingObserver {
  static const channel = MethodChannel('lifeos/companion');
  _SessionState? host;
  Timer? pulse;
  DateTime? lastSync;
  final requested = <String>{};
  final summaries = <String, Json>{};
  final pending = <String>{};
  String session = '';
  Json? reading;
  DateTime? readingUntil;
  bool busy = false;
  int sequence = 0;
  String shieldStatus = '';
  DateTime? shieldAt;
  bool clockNotice = false;
  DateTime? dailyGrant, mindGrant;
  final previewGrants = <String, DateTime>{};
  Json? undoTask;
  Json? stagedStage;
  bool stageSending = false;
  Json? lastWater;
  DateTime? waterUntil;
  Timer? waterExpiry;

  bool get canUndoWater =>
      lastWater != null && waterUntil?.isAfter(DateTime.now()) == true;

  // Only a running, authorized engine may act without opening the app.
  // Return 'open' only before submission. A timeout must never replay a tap.
  Future<String> quickWater(bool undo) async {
    final h = host, start = session;
    if (!ready ||
        h == null ||
        h.api.obscured.value ||
        _focusLimits(h.api).blocks('health', _wallClock())) {
      return 'open';
    }
    final api = h.api;
    bool allowed() =>
        ready && session == start && host == h && !api.obscured.value;
    if (_waterTileBusy[api] == true) return 'busy';
    if (!undo && canUndoWater) return 'busy';
    if (undo && !canUndoWater) return 'expired';
    _waterTileBusy[api] = true;
    try {
      final health = await api.post('v1/health/access', {});
      if (!allowed() ||
          health['locked'] != false ||
          health['pinEnabled'] != false ||
          health['restricted'] == true) {
        return 'open';
      }
      if (undo) {
        if (!canUndoWater) return 'expired';
        await api.post('v1/health/erase', {
          'id': lastWater!['id'],
          'version': lastWater!['version'],
          'confirm': true,
        });
        if (!allowed()) return 'expired';
        lastWater = null;
        waterExpiry?.cancel();
        unawaited(refresh());
        return 'undone';
      }
      final gate = await api.post('v1/daily/access', {});
      if (!allowed() ||
          gate['locked'] != false ||
          gate['pinEnabled'] != false ||
          gate['restricted'] == true) {
        return 'open';
      }
      final zone = await _healthPlatform.invokeMethod<String>('zone') ?? 'UTC';
      final board = await api.post('v1/daily/board', {
        'day': _healthDate(DateTime.now()),
        'zone': zone,
        'days': 1,
        'separate': true,
      });
      final prefs = rows(board['items'])
          .where((v) => v['kind'] == 'preferences' && v['owned'] == true)
          .firstOrNull;
      final amount = number(
        prefs?['data']?['values']?['waterQuick'] ??
            board['body']?['targets']?['waterQuick'],
      ).toInt();
      if (!allowed()) return 'expired';
      final row = await _writeServing(api, zone, amount > 0 ? amount : 250);
      if (!allowed()) return 'expired';
      lastWater = row;
      waterUntil = DateTime.now().add(const Duration(seconds: 15));
      waterExpiry?.cancel();
      waterExpiry = Timer(const Duration(seconds: 15), () {
        if (session != start || lastWater != row) return;
        lastWater = null;
        unawaited(refresh());
      });
      unawaited(_wellbeing.logged('water'));
      unawaited(refresh());
      return 'saved';
    } catch (_) {
      return 'unconfirmed';
    } finally {
      _waterTileBusy[api] = false;
    }
  }

  String taskKey(String token) =>
      'projects.widget/${sha256.convert(utf8.encode(token))}';
  Future<bool> sendQueued(_SessionState h, String start) async {
    if (stageSending) {
      return false;
    }
    stageSending = true;
    final key = taskKey(start);
    bool valid() =>
        ready &&
        host == h &&
        session == start &&
        !h.api.obscured.value &&
        previewGrants['projects']?.isAfter(DateTime.now()) == true;
    try {
      final raw = await LedgerApi.storage.read(key: key);
      if (!valid()) {
        return false;
      }
      if (raw == null) {
        return true;
      }
      final op = jsonDecode(raw) as Json;
      stagedStage = op;
      try {
        final result = await h.api.post('v1/projects/workspace', op['request']);
        if (!valid()) {
          return false;
        }
        await LedgerApi.storage.delete(key: key);
        if (!valid()) {
          return false;
        }
        stagedStage = null;
        if (op['label'] == 'Done') {
          _offerUndo(op['request'], result, start, op['stage']);
        }
        return true;
      } on ApiFailure catch (e) {
        if (!valid()) {
          return false;
        }
        if ([401, 403, 423].contains(e.code)) {
          rethrow;
        }
        _pendingTask(conflict: !e.network);
        return false;
      }
    } finally {
      stageSending = false;
    }
  }

  void _pendingTask({bool conflict = false}) {
    publish(host!.api, 'projects', {
      'title': conflict ? 'Task changed' : 'Update pending',
      'detail': conflict
          ? 'Check Projects or cancel this update'
          : 'Will retry when connected',
      'left': 'Cancel',
      'right': 'Open',
    }, limit);
  }

  void _offerUndo(Json action, Json result, String start, String prior) {
    undoClock?.cancel();
    final updated = rows(result['targets'])
        .where((r) => r['id'] == action['id'])
        .firstOrNull;
    undoTask = {
      ...action,
      'private': action['editToken'] != null,
      'version': updated?['version'] ?? number(action['version']).toInt() + 1,
      'originalStage': prior,
    };
    undoUntil = DateTime.now().add(const Duration(seconds: 15));
    _task();
    undoClock = Timer(const Duration(seconds: 15), () {
      undoTask = null;
      if (ready && session == start) {
        unawaited(refresh());
      }
    });
  }

  Timer? undoClock;
  DateTime? undoUntil;
  void _traySummary() {
    final h = host;
    if (!windowsClient || h == null) {
      return;
    }
    final song = h.api.musicStrip.value, timer = h.api.focusStrip.value;
    final now = DateTime.now();
    final at = agenda.firstOrNull?['time']?.toString();
    final allowed = ready && !h.api.obscured.value;
    final showMusic =
        allowed &&
        song != null &&
        summaries['music'] != null &&
        !expired(summaries['music']!);
    final showTimer =
        allowed && timer != null && mindGrant?.isAfter(now) == true;
    unawaited(
      _trayChannel
          .invokeMethod<void>(
            'summary',
            allowed
                ? {
                    if (showMusic) 'music': song.playing ? 'Pause' : 'Play',
                    if (showTimer)
                      'timer': number(timer['pausedAt']) > 0
                          ? 'Resume'
                          : 'Pause',
                    if (at != null && dailyGrant?.isAfter(now) == true)
                      'agenda': at.replaceAll('·', '-'),
                    if (shieldAt?.isAfter(now) == true) 'shield': shieldStatus,
                  }
                : null,
          )
          .catchError((_) {}),
    );
  }

  void shield(LedgerApi api, Json state, Json grant) {
    if (!ready || host?.api != api) {
      return;
    }
    shieldStatus = state['recovering'] == true
        ? 'Reconnecting'
        : state['up'] == true
        ? 'Connected'
        : 'Disconnected';
    shieldAt = grant['pinEnabled'] == false && grant['locked'] == false
        ? DateTime.tryParse(grant['expiresAt'] ?? '')
        : null;
    if (nativeSupports(NativeService.homeWidget)) {
      unawaited(
        _call('tile', {
          'type': 'shield',
          'active': state['up'] == true,
          'until': shieldAt?.millisecondsSinceEpoch ?? 0,
        }),
      );
    }
    _traySummary();
  }

  void finance(LedgerApi api, Json state) {
    final me = state['me']?['id'];
    if (!ready ||
        host?.api != api ||
        me is! String ||
        !requested.contains('finance')) {
      return;
    }
    if (api.financeHidden(me)) {
      publish(api, 'finance', {}, limit);
      return;
    }
    final dated = state['historicalValues'];
    final monthPrefix = day().substring(0, 7);
    var total = _Amount.zero;
    var count = 0;
    bool partial = false;
    for (final r in rows(state['records'])) {
      if (r['owner'] != me ||
          !_spending(r) ||
          !r['date'].toString().startsWith(monthPrefix) ||
          r['date'].toString().compareTo(day()) > 0) {
        continue;
      }
      final amount = _Amount.parse((dated ?? state['values'])?[r['id']]);
      if (amount == null) {
        partial = true;
        continue;
      }
      total = total + (_flowKind(r) == 'refund' ? -amount : amount);
      count++;
    }
    publish(api, 'finance', {
      'title': partial
          ? 'Some rates missing'
          : count == 0
          ? 'No spending recorded'
          : money(total, state['currency']),
      'detail': 'My spending this month · $count priced entries',
      'left': 'Expense',
      'right': 'Open',
    }, limit);
  }

  int marketIndex = 0;
  int taskIndex = 0;
  int agendaIndex = 0, limitIndex = 0;
  List<Json> limits = [];
  List<Json> markets = [], tasks = [], agenda = [];
  bool get ready {
    final h = host;
    return h != null &&
        h.mounted &&
        h.api.token.isNotEmpty &&
        session == h.api.token &&
        (h.api.deviceTimeout < 0 || windowsClient && h.access.deviceVerified) &&
        !const {
          'loading',
          'login',
          'unlock',
          'disabled',
          'device',
          'recheck',
          'connect',
          'setup',
          'passkeyCode',
          'invite',
        }.contains(h.route);
  }

  Future<dynamic> _call(String method, [Object? value]) async {
    try {
      return await channel.invokeMethod<dynamic>(method, value);
    } on PlatformException {
      return null;
    } on MissingPluginException {
      return null;
    }
  }

  void bind(_SessionState h) {
    if (!windowsClient && !nativeSupports(NativeService.homeWidget)) {
      return;
    }
    host = h;
    _wellbeing.attach();
    WidgetsBinding.instance.addObserver(this);
    CompanionFeed.publish = publish;
    CompanionFeed.wants = requested.contains;
    h.api.musicStrip.addListener(_song);
    h.api.focusStrip.addListener(_focus);
    channel.setMethodCallHandler((call) async {
      if (call.method == 'quickWater') {
        return quickWater(call.arguments == true);
      }
      if (call.method == 'visible') {
        _visible(call.arguments);
      } else if (call.method == 'action') {
        await _action(Map<String, dynamic>.from(call.arguments as Map));
      }
      return null;
    });
  }

  void unbind(_SessionState h) {
    if (host != h) {
      return;
    }
    _clear();
    _wellbeing.detach();
    WidgetsBinding.instance.removeObserver(this);
    h.api.musicStrip.removeListener(_song);
    h.api.focusStrip.removeListener(_focus);
    channel.setMethodCallHandler(null);
    CompanionFeed.publish = null;
    CompanionFeed.wants = null;
    host = null;
  }

  void _clear() {
    waterExpiry?.cancel();
    lastWater = null;
    waterUntil = null;
    pulse?.cancel();
    lastSync = null;
    session = '';
    stagedStage = null;
    _wellbeing.reset();
    requested.clear();
    summaries.clear();
    previewGrants.clear();
    undoClock?.cancel();
    undoTask = null;
    undoUntil = null;
    dailyGrant = null;
    mindGrant = null;
    clockNotice = false;
    shieldAt = null;
    shieldStatus = '';
    _traySummary();
    limits = [];
    limitIndex = 0;
    markets = [];
    tasks = [];
    agenda = [];
    marketIndex = taskIndex = agendaIndex = 0;
    reading = null;
    readingUntil = null;
    CompanionFeed.clear();
    unawaited(_call('close'));
  }

  void routeChanged(_SessionState h) {
    if (host != h) {
      return;
    }
    if (session != h.api.token) {
      _clear();
    }
    session = h.api.token;
    if (!ready) {
      _clear();
      if (nativeSupports(NativeService.homeWidget)) {
        unawaited(_call('status', h.api.token.isEmpty ? 'login' : 'locked'));
      }
      return;
    }
    if (nativeSupports(NativeService.homeWidget)) {
      unawaited(_call('status', h.api.offlineStart ? 'offline' : 'ready'));
    }
    unawaited(_discover());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!ready) {
      return;
    }
    if (state == AppLifecycleState.resumed) {
      unawaited(_discover());
    }
  }

  Future<void> _discover() async {
    final start = session;
    final ids = await _call('visible');
    if (ready && start == session && ids is List) {
      _visible(ids);
    }
  }

  void _visible(dynamic ids) {
    if (!ready || ids is! List) {
      return;
    }
    final next = ids.whereType<String>().toSet();
    if (windowsClient) {
      next.add('agenda');
    }
    final added = next.difference(requested);
    requested
      ..clear()
      ..addAll(next);
    pulse?.cancel();
    for (final id in added) {
      final data = summaries[id];
      if (data != null && !expired(data)) {
        unawaited(_call('update', data));
      }
    }
    if (next.isEmpty) {
      return;
    }
    _focus();
    if (added.isNotEmpty ||
        stagedStage != null ||
        lastSync == null ||
        DateTime.now().difference(lastSync!).inMinutes >= 10 ||
        requested.any(
          (id) => summaries[id] != null && expired(summaries[id]!),
        )) {
      unawaited(refresh());
    }
    _scheduleRefresh();
  }

  // Updates are normally pushed by app actions. Use one expiry alarm to
  // renew the earliest displayed grant or retry a pending operation.
  void _scheduleRefresh() {
    pulse?.cancel();
    if (!ready || requested.isEmpty) {
      return;
    }
    final now = DateTime.now();
    var next = now.add(Duration(minutes: stagedStage != null ? 1 : 15));
    for (final id in requested) {
      final until = number(summaries[id]?['until']).toInt();
      if (until <= now.millisecondsSinceEpoch) {
        continue;
      }
      final renew = DateTime.fromMillisecondsSinceEpoch(until)
          .subtract(const Duration(seconds: 20));
      if (renew.isBefore(next)) {
        next = renew;
      }
    }
    final recent = lastSync?.add(const Duration(seconds: 45));
    if (recent != null && next.isBefore(recent)) {
      next = recent;
    }
    pulse = Timer(next.difference(now), () {
      if (!ready) {
        _clear();
        return;
      }
      if (windowsClient ||
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(refresh());
      }
    });
  }

  bool expired(Json v) =>
      number(v['until']) <= DateTime.now().millisecondsSinceEpoch;
  DateTime get limit => DateTime.now().add(const Duration(minutes: 30));
  void publish(LedgerApi api, String id, Json data, DateTime until) {
    if (!ready || api != host?.api) {
      return;
    }
    if (_focusLimits(api).blocks(_windowTools[id]?.$3 ?? id, _wallClock())) {
      data = {};
    }
    final grant = previewGrants[id];
    if (grant != null && grant.isBefore(until)) {
      until = grant;
    }
    if (id == 'daily' && dailyGrant != null && dailyGrant!.isBefore(until)) {
      until = dailyGrant!;
    }
    if (id == 'daily' && mindGrant != null && mindGrant!.isBefore(until)) {
      until = mindGrant!;
    }
    final value = <String, dynamic>{
      ...data,
      'id': id,
      'until': data.isEmpty || data['state'] != null
          ? 0
          : math.min(
              limit.millisecondsSinceEpoch,
              until.millisecondsSinceEpoch,
            ),
      'stamp': ++sequence,
    };
    summaries[id] = value;
    if (id == 'music' || id == 'daily' || id == 'agenda') {
      _traySummary();
    }
    if (id == 'daily' && nativeSupports(NativeService.homeWidget)) {
      final canShow =
          clockNotice &&
          value['right'] == 'Finish' &&
          mindGrant?.isAfter(DateTime.now()) == true &&
          dailyGrant?.isAfter(DateTime.now()) == true;
      unawaited(_call('clock', canShow ? value : null));
    }
    if (requested.contains(id)) {
      unawaited(_call('update', value));
      _scheduleRefresh();
    }
  }

  void _song() {
    final h = host;
    if (h != null && h.api.musicStrip.value == null) {
      publish(h.api, 'music', {}, DateTime.now());
    }
  }

  void _focus() {
    final h = host;
    if (h == null || !ready) {
      return;
    }
    final f = h.api.focusStrip.value;
    final allow = mindGrant?.isAfter(DateTime.now()) == true;
    if (nativeSupports(NativeService.homeWidget)) {
      unawaited(
        _call('tile', {
          'type': f?['mode'] == 'Timer' ? 'timer' : 'focus',
          'active': f != null && number(f['pausedAt']) == 0,
          'until': allow
              ? math.min(
                  mindGrant!.millisecondsSinceEpoch,
                  (number(f?['end']) - number(f?['offset'])).toInt(),
                )
              : 0,
        }),
      );
    }
    if (!allow && f != null) {
      publish(h.api, 'daily', {}, DateTime.now());
      return;
    }
    final paused = number(f?['pausedAt']) > 0;
    final title = f == null
        ? 'Ready to focus'
        : paused
        ? 'Session paused'
        : '${f['phase'] == 'focus' ? f['activity'] : f['phase']} · ${f['mode'] ?? 'Focus'}';
    final time = f == null
        ? 0
        : (number(f['end']) - number(f['offset'])).toInt();
    final next = agenda.firstOrNull;
    publish(h.api, 'daily', {
      'title': title,
      'detail': next == null
          ? 'Open your timeline'
          : 'Next · ${next['time']} · ${next['title']}',
      'left': f == null
          ? 'Focus'
          : paused
          ? 'Resume'
          : 'Pause',
      'right': f == null ? 'Agenda' : 'Finish',
      if (f?['mode'] == 'Timer' && !paused)
        'countFrom': number(f?['start']).toInt() - number(f?['offset']).toInt(),
      if (!paused && time > 0) 'end': time,
    }, limit);
  }

  void weather(
    LedgerApi api,
    String conditions,
    String upcoming, {
    required bool protected,
  }) {
    publish(
      api,
      'forecasts',
      protected || conditions.isEmpty
          ? {}
          : {
              'title': conditions,
              'detail': upcoming,
              'left': 'Weather',
              'right': 'Open',
            },
      limit,
    );
  }

  void daily(LedgerApi api, Json board, Json grant) {
    if (!ready || api != host?.api) {
      return;
    }
    final now = DateTime.now();
    final available = grant['pinEnabled'] == false && grant['locked'] == false;
    final summary = dailyWidgetSummary(board, grant, const [
      'Steps',
      'Water',
    ], now);
    final cards = rows(summary['cards']);
    final stepCard = cards.where((v) => v['key'] == 'Steps').firstOrNull;
    final waterCard = cards.where((v) => v['key'] == 'Water').firstOrNull;
    dailyGrant = available ? DateTime.tryParse(grant['expiresAt'] ?? '') : null;
    final mind = board['grants']?['mind'];
    clockNotice =
        available &&
        rows(board['items']).any(
          (v) =>
              v['owned'] == true &&
              v['kind'] == 'preferences' &&
              v['data']?['options']?['timerNotice'] == 'yes',
        );
    mindGrant = available && mind?['widgetAllowed'] == true
        ? DateTime.tryParse(mind['expires'] ?? '')
        : null;
    final values = rows(board['report']?['days'])
        .where((d) => d['day'] == board['day'])
        .firstOrNull?['values'];
    final goals = <String, dynamic>{
      ...?board['body']?['targets'] as Json?,
      ...?rows(board['items'])
              .where((r) => r['owned'] == true && r['kind'] == 'preferences')
              .firstOrNull?['data']?['values']
          as Json?,
    };
    final left = <String>[];
    for (final k in ['steps', 'water', 'kcal']) {
      if (values?[k] is num && number(goals[k]) > 0) {
        left.add(
          '${math.max(0, number(goals[k]) - number(values[k])).round()} ${k == 'water' ? 'ml' : k}',
        );
      }
    }
    final calories = values?['kcal'];
    publish(
      api,
      'health',
      cards.isEmpty
          ? {}
          : {
              'title': "${stepCard?['value'] ?? '—'} steps",
              'detail':
                  "${waterCard?['value'] ?? '—'} water${calories is num ? ' · ${calories.round()} kcal' : ''}${left.isEmpty ? '' : ' · Remaining ${left.join(' / ')}'}",
              'left': canUndoWater ? 'Undo' : 'Water',
              'right': 'Meal',
            },
      DateTime.fromMillisecondsSinceEpoch(number(summary['until']).toInt()),
    );
    agenda = [];
    if (available) {
      final items = rows(board['items'])
          .where((x) => x['owned'] == true && x['data']?['shared'] != true)
          .toList();
      agenda = [
        for (final d in [now, _dyDay(now, 1)])
          for (final row in _dyAgenda(items, d))
            if (row['data']['done'] != true &&
                number(row['start']) >= now.millisecondsSinceEpoch)
              {
                'title': row['data']['title'] ?? 'Calendar item',
                'time':
                    "${d == now ? 'Today' : 'Tomorrow'} · ${_dyClock(row['start'])}",
              },
      ];
    }
    agendaIndex = 0;
    _agenda();
    _focus();
  }

  void _agenda() {
    final item = agenda.elementAtOrNull(agendaIndex);
    publish(host!.api, 'agenda', {
      'title': item?['title'] ?? 'No upcoming entries',
      'detail': item?['time'] ?? 'Open Daily for your calendar',
      'left': item == null ? 'Add event' : 'Next',
      'right': 'Open',
    }, limit);
  }

  Future<void> refresh() async {
    final h = host;
    if (!ready || h == null || h.api.offlineStart) {
      return;
    }
    final start = session;
    lastSync = DateTime.now();
    _scheduleRefresh();
    final api = h.api;
    bool valid() => ready && start == session && h == host;
    Future<void> sync(String app, Future<void> Function(Json) load) async {
      if (!pending.add(app)) {
        return;
      }
      try {
        final grant = await api.post('v1/$app/access', {});
        if (!valid()) {
          return;
        }
        if (grant['locked'] != false ||
            grant['pinEnabled'] != false ||
            grant['restricted'] == true) {
          if (app == 'learning') {
            reading = null;
            readingUntil = null;
          }
          if (app == 'daily') {
            dailyGrant = null;
            mindGrant = null;
            agenda = [];
            limits = [];
            publish(api, 'limits', {}, limit);
            publish(api, 'agenda', {}, limit);
            publish(api, 'health', {}, limit);
          }
          previewGrants.remove(app);
          publish(api, app, {'state': 'Locked'}, limit);
          return;
        }
        final until = DateTime.tryParse(grant['expiresAt'] ?? '');
        if (until == null || !until.isAfter(DateTime.now())) {
          publish(api, app, {}, limit);
          return;
        }
        previewGrants[app] = until;
        if (app == 'daily') {
          previewGrants['limits'] = until;
        }
        await load(grant);
      } catch (e) {
        if (valid()) {
          final offline = e is ApiFailure && e.network;
          if (app == 'projects' && offline && stagedStage != null) {
            _pendingTask();
            return;
          }
          if (!offline) {
            previewGrants.remove(app);
          }
          if (app == 'learning') {
            reading = null;
            readingUntil = null;
          }
          publish(api, app, {'state': offline ? 'Offline' : 'Locked'}, limit);
          if (app == 'daily') {
            dailyGrant = null;
            mindGrant = null;
            agenda = [];
            limits = [];
            publish(api, 'limits', {}, limit);
            publish(api, 'agenda', {}, limit);
            publish(api, 'health', {}, limit);
          }
        }
      } finally {
        pending.remove(app);
      }
    }

    if (valid() &&
        requested.contains('learning') &&
        CompanionFeed.owner == null) {
      await sync('learning', (g) async {
        if (reading != null &&
            readingUntil != null &&
            readingUntil!.isAfter(DateTime.now())) {
          return;
        }
        final candidates = <Json>[];
        var cursor = '';
        final seen = <String>{};
        while (seen.add(cursor)) {
          final page = await api.post('v1/learning/study-links', {
            'command': 'list',
            'cursor': cursor,
          });
          if (!valid() || CompanionFeed.owner != null) {
            return;
          }
          candidates.addAll(
            rows(page['items']).where(
              (item) =>
                  item['owned'] == true &&
                  (item['data']?['answer'] ?? '') != '',
            ),
          );
          cursor = page['next'] ?? '';
        }
        if (!valid() || CompanionFeed.owner != null) {
          return;
        }
        final now = DateTime.now();
        final until = DateTime.tryParse(g['expiresAt'] ?? '');
        if (until == null) {
          return;
        }
        var streak = 0;
        try {
          final journey = await api.post('v1/learning/academy', {
            'action': 'journey',
          });
          if (!valid()) {
            return;
          }
          streak = number(journey['streak']).toInt();
        } catch (_) {}
        int? coursesDue;
        try {
          var count = 0;
          cursor = '';
          seen.clear();
          while (seen.add(cursor)) {
            final page = await api.post('v1/learning/academy', {
              'action': 'studyPlan',
              'cursor': cursor,
            });
            if (!valid() || CompanionFeed.owner != null) {
              return;
            }
            for (final course in rows(page['courses'])) {
              count += number(course['dueCount'] ?? course['reviews']).toInt();
            }
            cursor = page['next'] ?? '';
          }
          coursesDue = count;
        } on ApiFailure catch (e) {
          if (!e.network) {
            rethrow;
          }
        }
        if (candidates.isNotEmpty) {
          final due = candidates
              .where(
                (r) => number(r['data']['due']) <= now.millisecondsSinceEpoch,
              )
              .toList();
          final options = due.isEmpty ? candidates : due;
          final day =
              DateTime.utc(
                now.year,
                now.month,
                now.day,
              ).millisecondsSinceEpoch ~/
              86400000;
          final maxExpiry = now.add(const Duration(minutes: 20));
          _readingCard({
            ...options[day % options.length],
            'dueCount': due.length + (coursesDue ?? 0),
            'partial': coursesDue == null,
            'streak': streak,
          }, until.isBefore(maxExpiry) ? until : maxExpiry);
        } else {
          final daily = await api.post('v1/learning/academy', {
            'action': 'dailyCard',
          });
          if (!valid() || CompanionFeed.owner != null) {
            return;
          }
          if (daily['course'] != null) {
            final maxExpiry = now.add(const Duration(minutes: 20));
            _readingCard({
              ...daily,
              'dueCount': coursesDue,
              'streak': streak,
              'data': {
                'question': daily['front'],
                'answer': daily['back'],
                'due': 0,
              },
            }, until.isBefore(maxExpiry) ? until : maxExpiry);
            return;
          }
          publish(api, 'learning', {
            'title': 'Continue learning',
            'detail': '${coursesDue ?? "—"} due · $streak day streak',
            'left': 'Cards',
            'right': 'Open',
          }, until);
        }
      });
    }
    if (valid() && requested.contains('forecasts')) {
      await sync('forecasts', (g) async {
        if (number(summaries['forecasts']?['until']) >
            DateTime.now()
                .add(const Duration(minutes: 5))
                .millisecondsSinceEpoch) {
          return;
        }
        final v = await api.post('v1/forecasts/weather', {
          'city': '',
          'clear': false,
        });
        if (!valid()) {
          return;
        }
        if (v['temp'] is! num) {
          publish(api, 'forecasts', {
            'title': 'Choose a city',
            'detail': 'Open Forecasts to set local weather',
            'left': 'Weather',
            'right': 'Open',
          }, limit);
          return;
        }
        weather(
          api,
          "${v['place']} · ${number(v['temp']).round()}°C · ${v['condition']}",
          "Tomorrow · ${number(v['low']).round()}–${number(v['high']).round()}°C · ${v['rain']}% rain",
          protected: false,
        );
      });
    }
    if (valid() && requested.contains('finance')) {
      await sync('finance', (g) async {
        final state = await api.request('state?scope=mine');
        if (valid() && g['member'] == state['me']?['id']) {
          finance(api, state);
        }
      });
    }
    if (valid() && requested.contains('markets')) {
      await sync('markets', (g) async {
        final data = await api.post('v1/markets/catalog', {
          'watch': true,
          'includePaper': true,
          'venue': '',
          'query': '',
          'cursor': '',
        });
        if (!valid()) {
          return;
        }
        markets = [
          for (final quote in rows(data['items']))
            {...quote, 'paper': data['paper']?[quote['id']] == true},
        ];
        _market();
      });
    }
    if (valid() && requested.contains('projects')) {
      await sync('projects', (g) async {
        if (!await sendQueued(h, start) || !valid()) {
          return;
        }
        final data = await api.post('v1/projects/workspace', {
          'tab': 'My tasks',
        });
        if (!valid()) {
          return;
        }
        tasks = [
          for (final group in rows(data['groups']))
            for (final task in rows(group['rows']))
              if (task['stage'] != 'Done' &&
                  task['due'] is String &&
                  task['due'] != '' &&
                  (task['due'] as String).compareTo(day()) <= 0)
                {...task, 'project': group['name']},
        ];
        _task();
      });
    }
    if (valid() &&
        requested.any(const {'health', 'daily', 'agenda', 'limits'}.contains)) {
      await sync('daily', (g) async {
        final zone = windowsClient
            ? api.preferences.value['timeZone']
            : await _healthPlatform.invokeMethod<String>('zone');
        if (!valid()) {
          return;
        }
        final data = await api.post('v1/daily/board', {
          'separate': true,
          'day': _healthDate(DateTime.now()),
          'zone': zone == null || zone == '' ? 'UTC' : zone,
          'days': 7,
        });
        if (!valid()) {
          return;
        }
        daily(api, data, g);
        if (requested.contains('limits')) {
          final response = await api.post('v1/daily/limits', {});
          if (!valid()) {
            return;
          }
          limits = rows(response['groups']).toList();
          _allowance();
        }
      });
    }
  }

  void _readingCard(Json row, DateTime expires, {bool revealed = false}) {
    final h = host;
    if (!ready || h == null || CompanionFeed.owner != null) {
      return;
    }
    final body = row['data'];
    final due = number(body['due']) <= DateTime.now().millisecondsSinceEpoch;
    reading = row;
    readingUntil = expires;
    publish(h.api, 'learning', {
      'title': body['question'],
      'detail': revealed
          ? body['answer']
          : [
              if (row['dueCount'] != null)
                '${row['dueCount']} due${row["partial"] == true ? " in Reading" : ""}'
              else
                'Card of the day',
              if (row['streak'] != null) '${row['streak']} day streak',
            ].join(' · '),
      'left': !revealed
          ? 'Reveal'
          : due
          ? 'Again'
          : 'Cards',
      'right': revealed && due ? 'Good' : 'Continue',
    }, expires);
  }

  Future<void> _respond(String action) async {
    final row = reading;
    final h = host;
    final until = readingUntil;
    if (h == null ||
        row == null ||
        until == null ||
        !ready ||
        until.isBefore(DateTime.now())) {
      return;
    }
    if (action == 'Reveal') {
      _readingCard(row, until, revealed: true);
      return;
    }
    final start = session;
    if (row['course'] != null) {
      await h.api.post('v1/learning/review', {
        'id': row['course'],
        'version': row['version'],
        'event': requestKey(),
        'day': row['day'],
        'card': row['card'],
        'courseRevision': row['revision'],
        'grade': action,
        'action': 'rate',
      });
    } else {
      await h.api.post('v1/learning/study-links', {
        'command': action == 'Good' ? 'known' : 'again',
        'id': row['id'],
        'version': row['version'],
      });
    }
    if (!ready || start != session) {
      return;
    }
    reading = null;
    publish(h.api, 'learning', {}, limit);
    studyDropRevision.value++;
    await refresh();
  }

  void _market() {
    if (marketIndex >= markets.length) {
      marketIndex = 0;
    }
    final quote = markets.elementAtOrNull(marketIndex);
    publish(host!.api, 'markets', {
      'title': quote == null
          ? 'Your watchlist'
          : "${quote['paper'] == true ? 'Paper · ' : ''}${quote['ticker']}   ${quote['price'] ?? '—'} ${quote['currency'] ?? ''}",
      'detail': quote == null
          ? 'Follow an instrument in Markets'
          : "${quote['changePct'] == null ? 'No change data' : '${quote['changePct']}%'}  ·  ${quote['sessionDate'] ?? quote['status'] ?? 'Delayed'}",
      'left': markets.length > 1 ? 'Next' : 'Watchlist',
      'right': 'Open',
    }, limit);
  }

  void _allowance() {
    if (limitIndex >= limits.length) {
      limitIndex = 0;
    }
    final g = limits.elementAtOrNull(limitIndex);
    publish(host!.api, 'limits', {
      'title': g == null
          ? 'No groups'
          : '${(number(g['remaining']) / 60000).ceil()} min left',
      'detail': g == null ? 'Add an allowance in Daily' : g['name'],
      'left': limits.length > 1 ? 'Next' : 'Limits',
      'right': 'Open',
    }, limit);
  }

  void _task() {
    if (taskIndex >= tasks.length) {
      taskIndex = 0;
    }
    if (undoTask != null && undoUntil?.isAfter(DateTime.now()) == true) {
      publish(host!.api, 'projects', {
        'title': 'Task completed',
        'detail': 'Undo available for 15 seconds',
        'left': 'Undo',
        'right': 'Open',
      }, undoUntil!);
      return;
    }
    final task = tasks.elementAtOrNull(taskIndex);
    final stage = task?['nextStage'];
    publish(host!.api, 'projects', {
      'title': task?['title'] ?? 'Nothing due today',
      'detail': task == null
          ? 'Open Projects'
          : "${task['due'] == day() ? 'Today' : 'Overdue'} ${task['dueTime'] ?? ''} · ${task['project']} · ${task['stage']}",
      'left': stage == 'Done'
          ? 'Done'
          : stage == 'Review'
          ? 'Review'
          : 'My tasks',
      'right': tasks.length > 1 ? 'Next' : 'Open',
    }, limit);
  }

  Future<void> _complete(String label, {required bool foreground}) async {
    final h = host!, start = session, task = tasks.elementAtOrNull(taskIndex);
    final undo = label == 'Undo';
    final action = undo
        ? undoTask
        : rows(task?['actions']).where((v) => v['op'] == 'stage').firstOrNull;
    if (action == null) {
      return;
    }
    if (undo && undoUntil?.isAfter(DateTime.now()) != true) {
      return;
    }
    if (!undo && (task == null || task['nextStage'] != label)) {
      return;
    }
    if (foreground &&
        !await confirm(
          h.context,
          undo
              ? 'Undo completion?'
              : label == 'Done'
              ? 'Complete task?'
              : 'Send for review?',
          undo ? 'Restore prior stage' : task!['title'],
          proceed: label,
        )) {
      return;
    }
    if (!ready ||
        session != start ||
        h.api.offlineStart ||
        h.api.obscured.value) {
      return;
    }
    publish(h.api, 'projects', {
      'title': 'Saving…',
      'detail': 'Waiting for Projects',
      'left': 'Open',
      'right': 'Open',
    }, limit);
    // Only IDs, versions and the selected stage are ever persisted. The
    // server checks the current role again before applying a shared edit.
    final canQueue = previewGrants['projects']?.isAfter(DateTime.now()) == true;
    final request = <String, dynamic>{
      'tab': 'My tasks',
      'op': 'stage',
      'id': action['id'],
      'item': action['item'],
      'key': 'dashboard',
      'version': action['version'],
      'values': {'stage': undo ? action['originalStage'] : label},
      if (canQueue) 'editToken': requestKey(),
    };
    if (canQueue) {
      final key = taskKey(start);
      if (await LedgerApi.storage.read(key: key) != null ||
          !ready ||
          session != start) {
        return;
      }
      stagedStage = {
        'request': request,
        'label': label,
        'stage': task?['stage'] ?? '',
      };
      await LedgerApi.storage.write(key: key, value: jsonEncode(stagedStage));
      if (!ready || session != start) {
        return;
      }
    }
    final grant = await h.api.post('v1/projects/access', {});
    if (!ready ||
        session != start ||
        h.api.obscured.value ||
        grant['locked'] != false ||
        grant['pinEnabled'] != false ||
        grant['restricted'] == true) {
      if (canQueue &&
          session == start &&
          (grant['locked'] != false ||
              grant['pinEnabled'] != false ||
              grant['restricted'] == true)) {
        await LedgerApi.storage.delete(key: taskKey(start));
        stagedStage = null;
      }
      publish(h.api, 'projects', {'state': 'Locked'}, limit);
      return;
    }
    undoClock?.cancel();
    undoTask = null;
    if (canQueue) {
      if (!await sendQueued(h, start)) {
        return;
      }
    } else {
      final result = await h.api.post('v1/projects/workspace', request);
      if (!ready || session != start) {
        return;
      }
      if (label == 'Done') {
        _offerUndo(action, result, start, task!['stage']);
      }
    }
    await refresh();
  }

  Future<void> shortcut(String intent) async {
    final bits = intent.split('/');
    if (bits.length != 3) {
      return;
    }
    final id = bits[1], key = bits[2];
    await _action({'id': id, 'action': key}, foreground: true);
  }

  Future<void> _action(Json event, {bool foreground = false}) async {
    final h = host;
    if (h == null || !h.mounted || h.api.token.isEmpty || busy) {
      return;
    }
    if (!ready && !(foreground && h.access.allowDevice())) {
      return;
    }
    if (const {
      'device',
      'login',
      'unlock',
      'disabled',
      'loading',
      'recheck',
    }.contains(h.route)) {
      return;
    }
    final id = event['id'], op = event['action'], data = summaries[id];
    if (id is! String ||
        !{
          ..._windowTools.keys,
          'health',
          'finance',
          'forecasts',
          'limits',
        }.contains(id)) {
      return;
    }
    final target = id == 'limits' ? 'daily' : _windowTools[id]?.$3 ?? id;
    final api = h.api;
    if (_focusLimits(api).blocks(target, _wallClock())) {
      if (foreground) {
        h.launch(target);
      }
      return;
    }
    if (op == 'refresh') {
      await refresh();
      return;
    }
    if (op == 'open' &&
        id != 'limits' &&
        id != 'learning' &&
        id != 'markets' &&
        id != 'agenda') {
      h.launch(target);
      return;
    }
    if (!foreground &&
        event['stamp'] != null &&
        event['stamp'] != data?['stamp']) {
      return;
    }
    final label =
        data == null ||
            expired(data) ||
            (!requested.contains(id) &&
                !(event['clock'] == true && clockNotice && id == 'daily')) ||
            foreground
        ? null
        : data[op];
    busy = true;
    try {
      switch (id) {
        case 'limits':
          if (label == 'Next') {
            limitIndex++;
            _allowance();
          } else {
            _widgetLimitGroup[api] = limits.elementAtOrNull(limitIndex)?['id'];
            _dailyIntent.value = 'Limits';
            h.launch('daily');
          }
        case 'daily':
          final f = api.focusStrip.value;
          if (op == 'right' && label != 'Finish') {
            _dailyIntent.value = 'Planner';
            h.launch('daily');
          } else if (f != null &&
              (label == 'Pause' || label == 'Resume' || label == 'Finish')) {
            final response = await api.post('v1/mind/timer', {
              'version': f['version'],
              'command': label == 'Finish'
                  ? 'finish'
                  : label == 'Pause'
                  ? 'pause'
                  : 'resume',
            });
            if (ready && api.focusStrip.value == f) {
              api.focusUpdate(response);
            }
          } else {
            if (f == null) {
              _dailyIntent.value = 'Focus';
            }
            h.launch('daily');
          }
        case 'health':
          await _quickCapture(
            h.context,
            api,
            initialKind: op == 'left' ? 'Water' : 'Meal',
          );
        case 'finance':
          if (op == 'left') {
            await _quickCapture(h.context, api, initialKind: 'Expense');
          } else {
            h.launch('finance');
          }
        case 'agenda':
          if (label == 'Next' && agenda.isNotEmpty) {
            agendaIndex = (agendaIndex + 1) % agenda.length;
            _agenda();
          } else if (label == 'Add event') {
            await _quickCapture(h.context, api, initialKind: 'Event');
          } else {
            _dailyIntent.value = 'Planner';
            h.launch('daily');
          }
        case 'music':
          final strip = api.musicStrip.value;
          if (strip != null && (label == 'Play' || label == 'Pause')) {
            strip.toggle();
          } else if (strip != null &&
              label == 'Next' &&
              CompanionFeed.advance != null) {
            CompanionFeed.advance!();
          } else {
            h.launch('music');
          }
        case 'markets':
          if (label == 'Next') {
            marketIndex++;
            _market();
          } else {
            final quote = markets.elementAtOrNull(marketIndex);
            if (quote != null && op == 'right') {
              api.visitNotice({'app': 'markets', 'instrument': quote['id']});
            }
            h.launch('markets');
          }
        case 'projects':
          if (label == 'Cancel' && stagedStage != null && !stageSending) {
            await LedgerApi.storage.delete(key: taskKey(session));
            stagedStage = null;
            await refresh();
          } else if (label == 'Next') {
            taskIndex++;
            _task();
          } else if (label == 'Done' || label == 'Review' || label == 'Undo') {
            await _complete(label, foreground: foreground);
          } else {
            h.launch('projects');
          }
        case 'learning':
          if (CompanionFeed.grade != null &&
              const {'Reveal', 'Good', 'Again'}.contains(label)) {
            await CompanionFeed.grade!(label);
          } else if (reading != null &&
              const {'Reveal', 'Good', 'Again'}.contains(label)) {
            await _respond(label);
          } else {
            api.rememberSection(
              'academyDestination',
              op == 'right' ? 'Courses' : 'Flashcards',
            );
            h.launch('learning');
          }
        case 'calculator':
          final result = miniCalculation(event['text'] ?? '');
          publish(api, 'calculator', {
            'title': result ?? 'Try 42 * 8 or 10 km mi',
            'detail': 'Arithmetic · km mi · kg lb · C F · cm in',
            'left': 'Calculate',
            'right': 'Open',
          }, limit);
        default:
          h.launch(target);
      }
    } catch (e) {
      if (h.mounted && h.api.token.isNotEmpty) {
        notice(h.context, reason(e));
      }
      if (ready) {
        unawaited(refresh());
      }
    } finally {
      busy = false;
    }
  }

  Future<void> showPicker(BuildContext context) async {
    if (!windowsClient || !ready) {
      return;
    }
    final selected = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Mini apps'),
        content: SizedBox(
          width: 435,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Keep tools beside your work. Drag to move, resize from an edge or use Ctrl + P to pin.',
                  style: muted,
                ),
                gap(14),
                for (final e in _windowTools.entries)
                  ListTile(
                    dense: true,
                    leading: Icon(e.value.$2, color: mint),
                    title: Text(e.value.$1),
                    trailing: Icon(
                      requested.contains(e.key)
                          ? Icons.close
                          : Icons.open_in_new,
                      size: 17,
                    ),
                    onTap: () => Navigator.pop(ctx, e.key),
                  ),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
        ],
      ),
    );
    if (!ready || !context.mounted || selected == null) {
      return;
    }
    await toggleWindow(selected);
  }

  Future<void> veil(bool value) async {
    if (windowsClient) {
      await _call('veil', {'hidden': value ? 1 : 0});
    }
  }

  Future<void> applyEnvironment(String name, List<String> ids) async {
    final origin = session;
    final opened = requested.toSet();
    await _call('environment', {'name': name});
    for (final id in {...opened, ...ids}) {
      if (!ready || origin != session) {
        return;
      }
      // Preserve drafts if the user switches layouts while typing.
      if (opened.contains(id) != ids.contains(id)) {
        await toggleWindow(id);
      }
    }
  }

  Future<void> toggleWindow(String id) async {
    if (!windowsClient || !ready || !_windowTools.containsKey(id)) {
      return;
    }
    if (_focusLimits(host!.api).blocks(_windowTools[id]!.$3, _wallClock()) &&
        !requested.contains(id)) {
      return;
    }
    final next = await _call('toggle', {
      'id': id,
      'title': _windowTools[id]!.$1,
    });
    if (ready && next is List) {
      _visible(next);
    }
  }
}

// Small keypad amounts and unit pairs only. No expression evaluation runtime.
String? miniCalculation(String expression) {
  if (expression.length > 100) {
    return null;
  }
  final m = RegExp(
    r'^\s*([-+]?\d+(?:\.\d+)?)\s*(?:([+*/-])\s*([-+]?\d+(?:\.\d+)?)|([a-z]+)\s+(?:to\s+)?([a-z]+))\s*$',
  ).firstMatch(expression.toLowerCase());
  if (m == null) {
    return null;
  }
  final a = double.parse(m[1]!);
  final b = double.tryParse(m[3] ?? '') ?? 0;
  final key = m[2] ?? '${m[4]} ${m[5]}';
  final double? value = switch (key) {
    '+' => a + b,
    '-' => a - b,
    '*' => a * b,
    '/' => b == 0 ? null : a / b,
    'km mi' => a / 1.609344,
    'mi km' => a * 1.609344,
    'kg lb' => a / 0.45359237,
    'lb kg' => a * 0.45359237,
    'cm in' => a / 2.54,
    'in cm' => a * 2.54,
    'c f' => a * 1.8 + 32,
    'f c' => (a - 32) / 1.8,
    _ => null,
  };
  if (value == null || !value.isFinite) {
    return null;
  }
  return '${NumberFormat("0.########").format(value)}${m[5] == null ? "" : " ${m[5]}"}';
}
