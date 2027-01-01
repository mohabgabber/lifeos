part of 'main.dart';

// A night window belongs to the weekday on which it began, even after
// midnight. Subtract a day on the civil calendar, not a duration across DST.
bool dailyLimitApplies(Json plan, DateTime local) {
  final from = plan['from'] as int? ?? 0;
  final to = plan['to'] as int? ?? 0;
  if (from != to &&
      (from < to
          ? local.hour < from || local.hour >= to
          : local.hour >= to && local.hour < from)) {
    return false;
  }
  if (plan['repeat'] != true) {
    return plan['date'] == DateFormat('yyyy-MM-dd').format(local);
  }
  final startDay = from > to && local.hour < to
      ? (local.weekday + 5) % 7 + 1
      : local.weekday;
  return (plan['days'] as List? ?? []).contains(startDay);
}

// Duration samples only. The channel has no access to browser history,
// input content, window captions or screenshots.
class _PcUsage {
  _PcUsage(this.api) : token = api.token;
  final LedgerApi api;
  final String token;
  static const bridge = MethodChannel('lifeos/pc-usage');
  String get slot =>
      'pc-session-${sha256.convert(utf8.encode('${api.origin}/$token'))}';
  bool disposed = false, sampling = false, sending = false;
  bool get active => !disposed && token.isNotEmpty && api.token == token;
  Timer? timer;
  String stamp = '', app = '', problem = '';
  int previous = 0, continuous = 0, lastSave = 0, lastSent = 0;
  Json config = {}, days = {};
  String get store => 'pc-usage-${config['owner']}';
  bool get enabled => timer != null;
  late tz.Location location;
  Json? currentLimit;
  static _PcUsage? activePass;
  int trayAt = -60000;
  void updatePass(bool on) {
    if (!on && activePass != this) {
      return;
    }
    if (on &&
        activePass == this &&
        limitClock.elapsedMilliseconds - trayAt < 8000) {
      return;
    }
    activePass = on ? this : null;
    trayAt = limitClock.elapsedMilliseconds;
    unawaited(_trayChannel.invokeMethod<void>('pass', on).catchError((_) {}));
  }

  void endPass({bool manual = true}) {
    if (!active ||
        !enabled ||
        limitQuota <= 0 ||
        currentLimit == null ||
        limitProgram.isEmpty) {
      return;
    }
    final ms = DateTime.now().millisecondsSinceEpoch;
    limitEvent(currentLimit!, limitProgram, ms, manual ? 'leave' : 'exit');
    limitQuota = 0;
    limitEmergency = false;
    updatePass(false);
    unawaited(syncLimits('', ms));
  }

  String observedLimit = '', mathOwner = '';
  ({String prompt, int answer})? mathPrompt;
  int mathStart = 0;
  final limitClock = Stopwatch()..start();
  int limitTick = 0,
      limitQuota = 0,
      limitLast = 0,
      limitSyncAt = 0,
      limitSuccessAt = 0,
      limitSince = 0;
  bool limitSync = false, limitEmergency = false, limitWarned = false;
  String limitGroup = '', limitProgram = '';
  String reviewId = '', reviewKey = '', reviewGroup = '';
  List<Json> limitQueue = [];
  bool limitResync = false;
  Future<void> queueWrite = Future.value();
  String mutableLimitId = '';
  Future<void> saveLimitQueue() {
    final key = '$store/limits';
    final snapshot = jsonEncode(limitQueue);
    final result = queueWrite.then((_) async {
      if (active && enabled && key == '$store/limits') {
        await LedgerApi.storage.write(key: key, value: snapshot);
      }
    });
    queueWrite = result.catchError((Object e) {
      if (active) {
        problem = 'Could not save pending app usage.';
      }
    });
    return result;
  }

  final Map<String, int> notified = {};
  final Set<String> exceeded = {};
  final Map<String, int> lastCard = {};
  Map<String, String> knownApps() {
    final labels =
        <String>{
              for (final entry in days.values)
                for (final key in (entry['values'] as Map).keys.cast<String>())
                  if (key.startsWith('app:PC · ')) key.substring(4),
            }
            .where(
              (label) => !const {
                'system',
                'explorer',
                'lockapp',
                'logonui',
                'taskmgr',
                'other',
                'lifeos',
                'expenseledger',
                'expense_ledger',
                'credentialuibroker',
                'securityhealthsystray',
                'sechealthui',
                'lsass',
                'winlogon',
                'osk',
                'tabtip',
                'narrator',
                'magnify',
                'utilman',
                'bitwarden',
                'keepass',
                '1password',
                'authenticator',
                'consent',
                'systemsettings',
              }.contains(label.substring(5).toLowerCase()),
            )
            .toList()
          ..sort();
    return {for (final label in labels) label: label.substring(5)};
  }

  Future<void> boundaries(Json? plan) async {
    if (!active || !enabled) {
      throw const ApiFailure('Enable Windows app usage first.');
    }
    final next = {...config}..remove('limits');
    if (plan != null) {
      next['limits'] = {
        ...plan,
        'date': DateFormat('yyyy-MM-dd').format(tz.TZDateTime.now(location)),
      };
    }
    await LedgerApi.storage.write(key: slot, value: jsonEncode(next));
    if (!active || !enabled) {
      return;
    }
    config = next;
    updatePass(false);
    limitGroup = '';
    limitQuota = 0;
    currentLimit = null;
    lastCard.clear();
    await bridge.invokeMethod<void>('clearCard');
    notified.clear();
    exceeded.clear();
  }

  Future<void> remind(String label, num minutes, DateTime local) async {
    final plan = config['limits'];
    final maximum = plan?['limits']?[label];
    if (plan is! Json || maximum is! int || !dailyLimitApplies(plan, local)) {
      return;
    }
    final ms = local.millisecondsSinceEpoch;
    final over = minutes >= maximum;
    final card = plan['card'] == true;
    if (card) {
      if (!shouldPause(label, ms, over)) {
        return;
      }
    } else if (over && exceeded.contains(label)) {
      return;
    }
    if (!card && !over && ms - (notified[label] ?? 0) < 15 * 60000) {
      return;
    }
    if (over) {
      exceeded.add(label);
    }
    notified[label] = ms;
    final quote = (plan['reminder'] as String? ?? '').trim();
    final text = over
        ? 'Daily allowance reached · $maximum min.'
        : '${(maximum - minutes).ceil()} min remaining.';
    final focus = _focusLimits(api);
    final cue = focus.session.isNotEmpty && !focus.paused && focus.until > ms
        ? 'Your focus session is running.'
        : quote.isEmpty
        ? 'Take a breath before continuing.'
        : quote;
    try {
      if (card) {
        final puzzle = plan['puzzle'] == true && !over
            ? dailySum(math.Random())
            : null;
        final shown = await bridge.invokeMethod<bool>('pauseCard', <String>[
          label.substring(5),
          over ? 'over' : 'entry',
          text,
          cue,
          puzzle?.prompt ?? 'Switch apps to leave this pause.',
          '',
          '',
          '',
          '-1',
          puzzle == null ? '5' : '0',
          '5',
          puzzle?.answer.toString() ?? '',
          puzzle == null ? 'Pause' : 'Arithmetic',
        ]);
        if (shown == true) {
          lastCard[label] = ms + (over ? 120000 : 300000);
          return;
        }
        lastCard[label] = ms + 60000;
      }
      await bridge.invokeMethod<bool>('remind', '$text $cue');
    } catch (_) {
      // Notification availability must not interrupt usage sync.
    }
  }

  bool shouldPause(String label, int ms, bool over) =>
      (over && !exceeded.contains(label)) || ms >= (lastCard[label] ?? 0);

  Future<void> restore() async {
    try {
      final raw = await LedgerApi.storage.read(key: slot);
      if (raw == null || !active || enabled) {
        return;
      }
      await start(jsonDecode(raw) as Json);
    } catch (_) {
      problem = 'Open PC app usage to enable collection again.';
    }
  }

  Future<void> start(Json state) async {
    zones.initializeTimeZones();
    location = tz.getLocation(state['zone']);
    config = state;
    final raw = await LedgerApi.storage.read(key: store);
    if (!active) {
      return;
    }
    limitQueue = rows(
      jsonDecode(await LedgerApi.storage.read(key: '$store/limits') ?? '[]'),
    ).toList();
    days = raw == null ? {} : jsonDecode(raw) as Json;
    if (await bridge.invokeMethod<bool>('start') != true) {
      throw const ApiFailure('Could not start the Daily tray icon.');
    }
    if (!active) {
      return;
    }
    timer?.cancel();
    previous = 0;
    timer = Timer.periodic(
      const Duration(seconds: 2),
      (_) => unawaited(sample()),
    );
    unawaited(sample());
  }

  Future<void> stop() async {
    timer?.cancel();
    timer = null;
    previous = 0;
    app = '';
    notified.clear();
    exceeded.clear();
    lastCard.clear();
    continuous = 0;
    await bridge.invokeMethod<bool>('stop');
    await queueWrite;
    await LedgerApi.storage.delete(key: slot);
    await LedgerApi.storage.delete(key: store);
    await LedgerApi.storage.delete(key: '$store/limits');
    limitQueue = [];
    days = {};
    config = {};
  }

  void dispose() {
    updatePass(false);
    disposed = true;
    timer?.cancel();
    timer = null;
    unawaited(bridge.invokeMethod<bool>('stop').catchError((_) => false));
  }

  Future<void> sample() async {
    if (!active || sampling || !enabled) {
      return;
    }
    sampling = true;
    try {
      final name = await bridge.invokeMethod<String>('sample') ?? '';
      if (!active || !enabled) {
        return;
      }
      unawaited(_wellbeing.pcActive(api, name));
      final now = tz.TZDateTime.now(location);
      final ms = now.millisecondsSinceEpoch;
      final day = tz.TZDateTime(location, now.year, now.month, now.day);
      final date = DateFormat('yyyy-MM-dd').format(day);
      final delta = ms - previous;
      final grouped = config['limits']?['groups'] != null;
      final inPause =
          grouped && await limitSample(name.isEmpty ? '' : 'PC · $name', ms);
      if (!active || !enabled) {
        return;
      }
      previous = ms;
      if (name.isEmpty || delta < 0 || delta > 13000 || stamp != date) {
        app = '';
        continuous = 0;
      }
      if (stamp != date) {
        notified.clear();
        exceeded.clear();
      }
      stamp = date;
      if (!inPause && name.isNotEmpty && delta > 0 && delta <= 13000) {
        final start = day.millisecondsSinceEpoch;
        final elapsed = math.min(delta, ms - start);
        final key = 'pc/${config["device"]}/$date';
        final entry = days.putIfAbsent(
          key,
          () => <String, dynamic>{
            'kind': 'usage',
            'source': 'Windows',
            'title': 'PC app usage',
            'start': start,
            'zone': location.name,
            'value': 0.0,
            'unit': 'min',
            'values': <String, dynamic>{},
          },
        ) as Json;
        entry['end'] = ms;
        final v = entry['values'] as Json;
        void add(String k, [num amount = 1]) =>
            v[k] = (v[k] as num? ?? 0) + amount;
        final minutes = elapsed / 60000;
        entry['value'] = number(entry['value']) + minutes;
        final label = 'PC · $name';
        final entered = app != label;
        if (entered) {
          if (app.isNotEmpty) {
            add('switches');
          } else {
            add('activations');
          }
          add('launches');
          add('launch:$label');
          app = label;
        }
        continuous += elapsed;
        v['longest'] = math.max(number(v['longest']), continuous / 60000);
        add('app:$label', minutes);
        final spent = number(v['app:$label']);
        final allowance = config['limits']?['limits']?[label];
        if (!grouped &&
            (entered ||
                config['limits']?['card'] == true &&
                    allowance is int &&
                    shouldPause(label, ms, spent >= allowance) ||
                allowance is int &&
                    spent >= allowance &&
                    !exceeded.contains(label))) {
          unawaited(remind(label, spent, now));
        }
        add('h${now.hour}', minutes);
        if (now.hour < 6 || now.hour >= 22) {
          add('night', minutes);
        }
        final tick = (ms - start) ~/ 15000;
        final bit = 'slot:${tick ~/ 36}';
        v[bit] = ((v[bit] as int?) ?? 0) | (1 << (tick % 36));
        if (v.length > 710) {
          final low =
              v.keys
                  .where((k) => k.startsWith('launch:') || k.startsWith('app:'))
                  .toList()
                ..sort((a, b) => number(v[a]).compareTo(number(v[b])));
          for (final k in low.take(24)) {
            v.remove(k);
          }
        }
      }
      if (ms - lastSave >= 30000 && days.isNotEmpty) {
        lastSave = ms;
        days.removeWhere((k, v) => ms - v['start'] > 10 * 86400000);
        await LedgerApi.storage.write(key: store, value: jsonEncode(days));
        if (ms - lastSent >= 180000) {
          unawaited(sync());
        }
      }
    } catch (_) {
      problem = 'Could not record this sample.';
    } finally {
      sampling = false;
    }
  }

  Future<void> sync() async {
    if (sending || !active || !enabled || days.isEmpty) {
      return;
    }
    sending = true;
    try {
      final request =
          pc_http.Request(
              'POST',
              Uri.parse('${api.origin}/api/v1/daily/device-import'),
            )
            ..followRedirects = false
            ..headers.addAll({
              'X-Ledger': '1',
              'Content-Type': 'application/json',
              'Authorization': 'Device ${config["ticket"]}',
            })
            ..body = jsonEncode({
              'samples': [
                for (final x in days.entries)
                  {'external': x.key, 'entry': x.value},
              ],
            });
      final response = await api.client
          .send(request)
          .timeout(const Duration(seconds: 22));
      await response.stream.drain<void>();
      if (!active || !enabled) {
        return;
      }
      if ([401, 403, 423].contains(response.statusCode)) {
        await stop();
        problem = 'Permission expired. Enable PC usage again in Daily.';
        return;
      }
      if (response.statusCode != 200) {
        throw const ApiFailure('Sync failed');
      }
      lastSent = DateTime.now().millisecondsSinceEpoch;
      problem = '';
      days.removeWhere((_, v) => lastSent - v['end'] > 36 * 3600000);
    } catch (_) {
      problem = 'Offline · waiting to sync.';
    } finally {
      sending = false;
    }
  }

  Future<void> settings(
    BuildContext context,
    ModuleSession room,
    String owner,
    String zone,
  ) async {
    if (enabled) {
      await sync();
    }
    if (!context.mounted || !room.active) {
      return;
    }
    final choice = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('PC app usage'),
        content: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(enabled ? 'On · ${location.name}' : 'Off', style: heading),
            gap(12),
            const Text(
              'Daily counts time, opens and switches for the foreground app. Locking Windows or leaving it idle for two minutes pauses tracking.',
            ),
            gap(12),
            const Text(
              'Close the window to keep tracking in the tray. Quit from the tray to stop. Tracking resumes when LifeOS starts again.',
            ),
            gap(12),
            const Text(
              'Your private Daily report syncs app names, totals and screen activity intervals. No window titles, typed content or browsing history.',
            ),
            if (problem.isNotEmpty) Text(problem),
            if (lastSent != 0)
              Text(
                'Last sync · ${DateFormat.Hm().format(DateTime.fromMillisecondsSinceEpoch(lastSent))}',
              ),
            if (enabled)
              const Text('Turning off clears any unsynced samples on this PC.'),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, !enabled),
            child: Text(enabled ? 'Turn off' : 'Enable on this PC'),
          ),
        ],
      ),
    );
    if (!active || !room.active || choice == null) {
      return;
    }
    await room.run(() async {
      if (!choice) {
        await stop();
        await room.call('device', {'sources': []});
        return;
      }
      final auth = await room.call('device', {
        'sources': ['usage'],
      });
      if (!active || !room.active) {
        return;
      }
      final id =
          await LedgerApi.storage.read(key: 'pc-install-$owner') ??
          requestKey();
      await LedgerApi.storage.write(key: 'pc-install-$owner', value: id);
      final state = {
        'ticket': auth['ticket'],
        'owner': owner,
        'device': id,
        'zone': zone,
      };
      if (!active) {
        return;
      }
      await start(state);
      if (enabled && active) {
        await LedgerApi.storage.write(key: slot, value: jsonEncode(state));
      }
    });
  }
}

// Accessible arithmetic prompt. No input outside the intervention is captured.
({String prompt, int answer}) dailySum(math.Random random, [int level = 0]) {
  // A brief mental pause. Even at the highest saved level, stay within 20.
  final limit = 5 + level.clamp(0, 6) ~/ 2;
  final a = limit + 1 + random.nextInt(4);
  final b = 2 + random.nextInt(limit - 1);
  final pick = 1 + random.nextInt(limit - 1);
  final c = pick >= b ? pick + 1 : pick;
  return random.nextBool()
      ? (prompt: '$a + $b − $c', answer: a + b - c)
      : (prompt: '$a − $b + $c', answer: a - b + c);
}

int dailyChallengeLevel(int level, int seconds, bool missed) =>
    (level +
            (missed || seconds > 30
                ? -1
                : seconds < 15
                ? 1
                : 0))
        .clamp(0, 6);

extension _PcLimits on _PcUsage {
  Future<void> syncLimits(String group, int ms) async {
    if (!active) {
      return;
    }
    if (limitSync) {
      limitResync = true;
      return;
    }
    limitSync = true;
    limitSyncAt = ms;
    try {
      limitQueue.removeWhere((r) => number(r['start']) < ms - 7 * 86400000);
      final batch = limitQueue.take(100).toList();
      mutableLimitId = '';
      await saveLimitQueue();
      if (!active || !enabled) {
        return;
      }
      final result = await api.post('v1/daily/limits', {
        'group': group,
        'reserve': group.isNotEmpty,
        'setup': {
          'kind': 'windows',
          'enabled': true,
          'targets': (config['limits']?['limits'] as Map? ?? {}).keys
              .take(500)
              .toList(),
        },
        'intervals': batch,
      });
      if (!active || !enabled || config['limits']?['groups'] == null) {
        return;
      }
      limitSuccessAt = ms;
      limitQueue.removeWhere(batch.contains);
      final mapped = (config['limits']['limits'] as Map).keys.toSet();
      final groups = rows(result['groups'])
          .where((v) => (v['targets'] as List).any(mapped.contains))
          .toList();
      config['limits']['groups'] = groups;
      await saveLimitQueue();
      if (active && enabled) {
        await LedgerApi.storage.write(key: slot, value: jsonEncode(config));
      }
    } on ApiFailure catch (e) {
      if (!e.network && [401, 403, 423].contains(e.code) && active && enabled) {
        await boundaries(null);
      }
      problem = e.network
          ? 'Limited offline time remaining.'
          : 'Reopen Daily to review limits.';
    } finally {
      limitSync = false;
      if (limitResync && active && enabled) {
        limitResync = false;
        unawaited(
          syncLimits(limitGroup, DateTime.now().millisecondsSinceEpoch),
        );
      }
    }
  }

  void limitEvent(
    Json group,
    String label,
    int ms,
    String event, [
    int duration = 0,
  ]) {
    final last = limitQueue.lastOrNull;
    if (!limitSync &&
        event == '' &&
        last != null &&
        last['id'] == mutableLimitId &&
        last['target'] == label &&
        last['event'] == '' &&
        last['group'] == group['id'] &&
        ms - last['end'] <= duration + 20 &&
        ms - last['start'] <= 120000) {
      last['end'] = ms;
    } else {
      limitQueue.add({
        'id': mutableLimitId = requestKey(),
        'start': ms - duration,
        'end': ms,
        'target': label,
        'group': group['id'],
        'event': event,
        'challenge': group['intervention'],
      });
    }
    unawaited(saveLimitQueue().catchError((_) {}));
  }

  Future<void> _showPauseReview(String id, String group) async {
    try {
      final card = await api.post('v1/daily/limits', {
        'group': group, 'review': <String,dynamic>{},
      }).timeout(const Duration(seconds: 4));
      if (!active || !enabled || id != reviewId || limitGroup != group ||
          card['available'] != true) {
        return;
      }
      reviewKey = card['key'];
      await _PcUsage.bridge.invokeMethod<bool>('pauseReview', <String>[
        id, card['front'], card['back'],
      ]);
    } catch (_) {
      // The pause continues even if the deck is offline or unavailable.
    }
  }

  Future<void> _savePauseReview(String group, String key, String grade) async {
    var saved = false;
    try {
      final result = await api.post('v1/daily/limits', {
        'group': group, 'review': {'key': key, 'grade': grade},
      });
      saved = result['saved'] == true;
    } catch (_) {
      // A stale review must not be retried on a different card.
    }
    if (!active) return;
    if (saved) {
      studyDropRevision.value++;
    } else {
      await _PcUsage.bridge.invokeMethod<bool>('remind', 'Could not confirm your Academy review.');
    }
  }

  Future<bool> limitSample(String label, int ms) async {
    final tick = limitClock.elapsedMilliseconds;
    final delta = tick - limitTick;
    limitTick = tick;
    final raw = await _PcUsage.bridge.invokeMethod<String>('limitAction') ?? '';
    final action = raw.split('|').first;
    final same =
        observedLimit == label && delta > 0 && delta <= 5000 && action.isEmpty;
    observedLimit = action.isEmpty ? label : '';
    if (raw.contains('|') &&
        mathPrompt != null &&
        int.tryParse(action) != null) {
      config['mathLevel'] = dailyChallengeLevel(
        number(config['mathLevel']).toInt(),
        (tick - mathStart) ~/ 1000,
        raw.endsWith('|retry'),
      );
      mathPrompt = null;
    }
    if (action == 'grade') {
      final parts = raw.split('|');
      final score = parts.length == 3 ? int.tryParse(parts.last) : null;
      if (score != null && score >= 0 && score < 4 && parts[1] == reviewId &&
          active && enabled && reviewGroup == limitGroup && reviewKey.isNotEmpty) {
        final grade = const ['Again', 'Hard', 'Good', 'Easy'][score];
        unawaited(_savePauseReview(reviewGroup, reviewKey, grade));
        reviewKey = '';
      }
      return true;
    }
    if (action == 'pending') {
      final old = currentLimit;
      // Recheck a blocked card at reset or after an expired lease. Never
      // count a wait on the intervention as foreground application time.
      if (old != null &&
          !limitSync &&
          ms - limitSyncAt >= 5000 &&
          (ms >= number(old['reset']) ||
              (number(old['resumes']) > 0 && ms >= number(old['resumes'])) ||
              (number(old['remaining']) > 0 &&
                  old['blocked'] == '' &&
                  limitSpendable(old, ms, limitQueue) == 0))) {
        await syncLimits(limitGroup, ms);
        if (!active || !enabled) {
          return true;
        }
        final fresh = rows(config['limits']?['groups'])
            .where((v) => v['id'] == limitGroup)
            .firstOrNull;
        if (fresh == null ||
            (fresh['blocked'] == '' && limitSpendable(fresh, ms, limitQueue) > 0)) {
          await _PcUsage.bridge.invokeMethod<void>('clearCard');
        }
      }
      return true;
    }
    final g = rows(config['limits']?['groups'])
        .where((v) => (v['targets'] as List).contains(label))
        .firstOrNull;
    if (currentLimit != null &&
        limitProgram != '' &&
        action != '' &&
        action != 'pending') {
      final normal = int.tryParse(action);
      limitEmergency = action == 'emergency';
      limitQuota = normal != null
          ? math.min(normal * 60000, number(currentLimit!['remaining']).toInt())
          : limitEmergency
          ? 120000
          : 0;
      limitWarned = false;
      limitEvent(
        currentLimit!,
        limitProgram,
        ms,
        normal != null
            ? 'open'
            : action == 'exit'
            ? 'decline'
            : action,
      );
      if (action == 'exit') {
        limitGroup = '';
        limitProgram = '';
        currentLimit = null;
      }
      unawaited(syncLimits(limitGroup, ms));
      if (action == 'exit') {
        return true;
      }
    }
    if (g == null || g['needsDaily'] == true) {
      if (currentLimit != null && tick - limitLast > 10000) {
        if (limitProgram.isNotEmpty) {
          limitEvent(currentLimit!, limitProgram, ms, 'exit');
        }
        limitGroup = '';
        limitQuota = 0;
        updatePass(false);
        currentLimit = null;
        limitProgram = '';
      }
      if (limitQueue.isNotEmpty && ms - limitSyncAt > 10000 ||
          ms - limitSyncAt > 180000) {
        unawaited(syncLimits('', ms));
      }
      return false;
    }
    if (config['limits']?['limits']?[label] == null ||
        !knownApps().containsKey(label)) {
      return false;
    }
    if (limitGroup != g['id']) {
      if (currentLimit != null && limitProgram.isNotEmpty) {
        limitEvent(currentLimit!, limitProgram, ms, 'exit');
      }
      limitGroup = g['id'];
      limitQuota = 0;
      limitEmergency = false;
      limitSince = ms;
      limitWarned = false;
      await syncLimits(limitGroup, ms);
      if (!active || !enabled) {
        return false;
      }
      final fresh = rows(config['limits']?['groups'])
          .where((item) => item['id'] == limitGroup)
          .firstOrNull;
      if (fresh != null && !identical(fresh, g)) {
        g.addAll(fresh);
      }
    }
    currentLimit = g;

    limitLast = tick;
    limitProgram = label;

    if (ms - limitSyncAt >= 30000 ||
        ms >= number(g['reset']) && ms - limitSyncAt >= 5000) {
      unawaited(syncLimits(limitGroup, ms));
    }
    final force =
        g['focus'] == true &&
        api.focusStrip.value?['phase'] == 'focus' &&
        api.focusStrip.value?['mode'] == 'Focus' &&
        api.focusStrip.value?['pausedAt'] == 0;
    final tz.TZDateTime current;
    try {
      current = tz.TZDateTime.fromMillisecondsSinceEpoch(
        tz.getLocation(g['zone']),
        ms,
      );
    } catch (_) {
      return false;
    }
    final localRule =
        (g['once'] == true && g['activeDay'] != _healthDate(current))
        ? 'Allowed'
        : dailyRuleAt(
            rows(g['ranges']),
            current.weekday,
            current.hour * 60 + current.minute,
          );
    if (localRule == 'Allowed' && !force) {
      observedLimit = '';
      return false;
    }
    final offline = ms < limitSuccessAt || ms - limitSuccessAt > 45000;
    final reserve = limitSpendable(g, ms, limitQueue);
    final available = offline
        ? reserve
        : math.max(0, number(g['remaining']).toInt());
    final blocked =
        force ||
        localRule == 'Blocked' ||
        reserve <= 0 ||
        g['blocked'] == 'Strict restriction' ||
        '${g['blocked']}'.startsWith('Cooling');
    if (g['notifyOnly'] == true && !force) {
      if (!limitWarned && blocked) {
        limitWarned = true;
        unawaited(
          _PcUsage.bridge.invokeMethod<bool>(
            'remind',
            '${g["name"]} · ${g["blocked"] == "" ? "Check your allowance" : g["blocked"]}',
          ),
        );
      }
      if (!blocked && same && delta > 0 && delta <= 5000) {
        limitEvent(g, label, ms, '', math.min(delta, reserve));
      }
      return false;
    }
    if (!limitEmergency && blocked && limitQuota > 0) {
      endPass(manual: false);
    }
    updatePass(limitQuota > 0);
    if (limitQuota > 0 && action == '') {
      if (same && delta > 0 && delta <= 5000) {
        final used = math.min(
          delta,
          limitEmergency ? limitQuota : math.min(limitQuota, reserve),
        );
        limitQuota -= used;
        if (used > 0 && !limitEmergency) {
          limitEvent(g, label, ms, '', used);
        }
        if (!limitEmergency && used >= reserve) {
          limitQuota = 0;
        }
      }
      if (limitQuota <= 60000 && !limitWarned) {
        limitWarned = true;
        unawaited(
          _PcUsage.bridge.invokeMethod<bool>(
            'remind',
            'One minute or less left in this session.',
          ),
        );
      }
      if (limitQuota > 0) {
        return false;
      }
      updatePass(false);
      limitEvent(g, label, ms, 'exit');
      unawaited(syncLimits('', ms));
    }
    if (limitQuota > 0) {
      return false;
    }
    final over = blocked || g['blocked'] != '';
    final arithmetic = g['intervention'] == 'Arithmetic' && !over;
    if (arithmetic && (mathOwner != limitGroup || mathPrompt == null)) {
      mathPrompt = dailySum(math.Random(), number(config['mathLevel']).toInt());
      mathStart = tick;
      mathOwner = limitGroup;
    }
    final puzzle = arithmetic ? mathPrompt : null;
    final choices = g['intervention'] == 'Intention'
        ? ['Reply', 'Learn', 'Rest']
        : g['intervention'] == 'Memory'
        ? ['1', '2', '3']
        : null;
    final cap = number(g['session']).toInt();
    final minutes = math.min((available / 60000).ceil(), cap == 0 ? 1440 : cap);
    final review = !over && g['intervention'] == 'Academy' ? requestKey() : '';
    final shown = await _PcUsage.bridge.invokeMethod<bool>('pauseCard', <
      String
    >[
      label.substring(5),
      over ? 'over' : 'entry',
      '${g['name']} · ${(available / 60000).ceil()} min left',
      force
          ? 'Focus is active'
          : reserve <= 0 && number(g['remaining']) > 0
          ? 'Reconnect to renew this device’s allowance.'
          : g['blocked'] != ''
          ? '${g['blocked']}${g['resumes'] == null ? '' : ' · until ${DateFormat('EEE HH:mm').format(_dyDate(g['resumes']))}'}'
          : (g['intervention'] == 'Commitment' ? '' : g['message'] ?? ''),
      puzzle?.prompt ??
          (g['intervention'] == 'Breathe'
              ? 'Breathe slowly. Relax your shoulders.'
              : 'What would you like to do here?'),
      ...(choices ?? ['', '', '']),
      review.isEmpty ? '-1' : review,
      arithmetic ? '0' : '${g['delay']}',
      '$minutes',
      arithmetic
          ? puzzle!.answer.toString()
          : !over && g['intervention'] == 'Commitment'
          ? limitCommitment(g)
          : '',
      over ? '' : g['intervention'],
      g['color'] ?? '#74d5bc',
    ]);
    if (shown == true) {
      observedLimit = '';
      reviewId = review;
      reviewKey = '';
      reviewGroup = limitGroup;
      if (review.isNotEmpty) unawaited(_showPauseReview(review, limitGroup));
      limitEvent(g, label, ms, 'attempt');
    } else if (!limitWarned) {
      limitWarned = true;
      unawaited(
        _PcUsage.bridge.invokeMethod<bool>(
          'remind',
          '${g['name']} · Pause screen unavailable. Enlarge the selected window or review permissions in Daily.',
        ),
      );
    }
    return shown == true;
  }
}

// Include samples generated while the server was responding and never spend
// an expired reservation or an unconfirmed reconnect.
int limitSpendable(Json group, int now, List<Json> pending) {
  if (number(group['leaseUntil']) <= now || number(group['reset']) <= now) {
    return 0;
  }
  var reserve = math
      .min(number(group['remaining']), number(group['offline']))
      .toInt();
  for (final row in pending) {
    if (row['group'] == group['id'] && row['event'] == '') {
      reserve -= math.max(
        0,
        number(row['end']).toInt() - number(row['start']).toInt(),
      );
    }
  }
  return math.max(0, reserve);
}
