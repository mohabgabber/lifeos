part of 'main.dart';

final _waterTileBusy = Expando<bool>();
Future<bool> _dailySurfaceAction(
  BuildContext context,
  LedgerApi api,
  String intent,
  void Function(String) launch,
) async {
  if (intent.startsWith('pause/')) {
    final route = intent.split('/');
    await _wellbeing.open(
      context,
      route[1],
      claim: route.length == 3 ? route[2] : null,
    );
    return true;
  }
  if (intent == 'Review') {
    await _dueCardPause(context, api);
    return true;
  }
  if (intent == 'Shield') {
    launch('shield');
    return true;
  }
  if (intent == 'Task') {
    await _quickCapture(context, api, initialKind: 'Task');
    return true;
  }
  if (intent == 'Expense') {
    await _quickCapture(context, api, initialKind: 'Expense');
    return true;
  }
  if (intent != 'Log water') {
    return false;
  }
  if (_waterTileBusy[api] == true) {
    return true;
  }
  final session = api.token;
  _waterTileBusy[api] = true;
  try {
    final gate = await api.post('v1/health/access', {});
    if (!context.mounted || session != api.token) {
      return true;
    }
    if (gate['locked'] != false || gate['pinEnabled'] != false) {
      await _quickCapture(context, api, initialKind: 'Water');
      return true;
    }
    final zone = await _healthPlatform.invokeMethod<String>('zone') ?? 'UTC';
    final board = await api.post('v1/daily/board', {
      'zone': zone,
      'day': _healthDate(DateTime.now()),
      'days': 1,
      'separate': true,
    });
    final prefs = rows(board['items'])
        .where((v) => v['kind'] == 'preferences' && v['owned'] == true)
        .firstOrNull;
    final serving = number(
      prefs?['data']?['values']?['waterQuick'] ??
          board['body']?['targets']?['waterQuick'],
    ).toInt();
    if (!context.mounted || session != api.token) {
      return true;
    }
    await _logServing(context, api, zone, serving > 0 ? serving : 250);
  } catch (e) {
    if (context.mounted && session == api.token) {
      notice(context, reason(e));
    }
  } finally {
    _waterTileBusy[api] = false;
  }
  return true;
}

Future<void> _logServing(
  BuildContext context,
  LedgerApi api,
  String zone,
  int amount,
) async {
  final session = api.token;
  final row = await _writeServing(api, zone, amount);
  if (!context.mounted || session != api.token) {
    return;
  }
  unawaited(_wellbeing.logged('water'));
  unawaited(_companion.refresh());
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text('$amount ml logged'),
        action: SnackBarAction(
          label: 'Undo',
          onPressed: () async {
            if (!context.mounted || session != api.token) {
              return;
            }
            try {
              await api.post('v1/health/erase', {
                'id': row['id'],
                'version': row['version'],
                'confirm': true,
              });
              unawaited(_companion.refresh());
            } catch (e) {
              if (context.mounted && session == api.token) {
                notice(context, reason(e));
              }
            }
          },
        ),
      ),
    );
}

Future<Json> _writeServing(LedgerApi api, String zone, int amount) async {
  final at = DateTime.now().toUtc().toIso8601String();
  return api.post('v1/health/save', {
    'version': 0,
    'review': true,
    'entry': {
      'type': 'water',
      'name': 'Water',
      'unit': 'ml',
      'external': requestKey(),
      'source': 'manual',
      'zone': zone,
      'value': amount,
      'mode': 'override',
      'at': at,
      'end': at,
    },
  });
}

extension _DailyNudges on _DailyState {
  Future<void> nudgeSettings() async {
    final chosen = '${opts['nudges'] ?? ''}'
        .split('|')
        .where((v) => v.isNotEmpty)
        .toSet();
    final periods = <String, int>{
      for (final entry in _breaks.entries)
        entry.key:
            (int.tryParse(
                      opts[_breakKey(entry.key)] ?? opts['cadence'] ?? '',
                    ) ??
                    entry.value.minutes)
                .clamp(10, 180),
    };
    final save = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) => AlertDialog(
          title: const Text('Wellbeing reminders'),
          content: SizedBox(
            width: 420,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    'Only active minutes count. We’ll pause when you step away and respect quiet hours.',
                  ),
                  for (final label in _breaks.keys) ...[
                    const SizedBox(height: 10),
                    SwitchListTile.adaptive(
                      contentPadding: EdgeInsets.zero,
                      secondary: Icon(_breaks[label]!.icon, color: mint),
                      title: Text(label),
                      subtitle: chosen.contains(label)
                          ? Text('Every ${periods[label]} active minutes')
                          : null,
                      value: chosen.contains(label),
                      onChanged: (on) => update(() {
                        if (on) {
                          chosen.add(label);
                        } else {
                          chosen.remove(label);
                        }
                      }),
                    ),
                    if (chosen.contains(label))
                      Slider(
                        min: 10,
                        max: 180,
                        divisions: 34,
                        value: periods[label]!.toDouble(),
                        label: '${periods[label]} min',
                        onChanged: (v) =>
                            update(() => periods[label] = v.round()),
                      ),
                  ],
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (save == true && active) {
      if (!windowsClient && chosen.isNotEmpty) {
        try {
          await _dailyNative.invokeMethod<void>('wellbeingPermission');
        } catch (_) {}
      }
      if (!active) return;
      final options = Json.of(opts)
        ..remove('nudgeFrom')
        ..remove('nudgeTo')
        ..remove('cadence');
      await run(
        () => saveSettings({
          ...config,
          'options': {
            ...options,
            'nudges': chosen.join('|'),
            for (final e in periods.entries) _breakKey(e.key): '${e.value}',
          },
        }),
      );
      _wellbeing.next = 0;
    }
  }
}

// Keep one foreground activity reporter per signed-in app. It observes only
// interaction times, even where the operating system supplies a coarse age.
final _wellbeing = _WellbeingRouter();

class _WellbeingRouter {
  int next = 0;
  int epoch = 0;
  bool busy = false;
  String? lastID;
  String? lastLabel;
  Timer? heartbeat;
  Future<void> pulse() async {
    final host = _companion.host;
    if (host == null ||
        !_companion.ready ||
        busy ||
        DateTime.now().millisecondsSinceEpoch < next) {
      return;
    }
    try {
      if (windowsClient) {
        final age =
            await _PcUsage.bridge.invokeMethod<int>('interactionAge') ?? 60000;
        if (age < 0 || age > 30000) return;
        lastAt = DateTime.now().millisecondsSinceEpoch - age;
      } else {
        if (await _dailyNative.invokeMethod<bool>('wellbeingActive') != true) {
          return;
        }
        lastAt = DateTime.now().millisecondsSinceEpoch;
      }
      if (host == _companion.host) await check(background: true);
    } catch (_) {}
  }

  bool showing = false;
  Future<void> open(BuildContext context, String label, {String? claim}) async {
    if (showing || !_breaks.containsKey(label) || !context.mounted) return;
    // Recover a tapped Android notification after a cold launch. Never
    // replace a newer occurrence. The API also checks the issuing session.
    if (claim != null) {
      if (lastID != null && lastID != claim) return;
      lastID = claim;
      lastLabel = label;
    }
    final id = lastID;
    showing = true;
    try {
      final done = await Navigator.of(context, rootNavigator: true).push<bool>(
        MaterialPageRoute(
          fullscreenDialog: true,
          builder: (_) => GuidedBreak(label: label),
        ),
      );
      if (id != null && lastID == id && lastLabel == label) {
        await tray(done == true ? 'done' : 'skip');
      }
    } catch (_) {
    } finally {
      showing = false;
    }
  }

  int lastAt = 0;
  bool get foreground =>
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  void pointer(PointerEvent event) {
    if (event is PointerDownEvent || event is PointerSignalEvent) {
      interaction();
    }
  }

  bool key(KeyEvent event) {
    if (event is KeyDownEvent) {
      interaction();
    }
    return false;
  }

  void attach() {
    WidgetsBinding.instance.pointerRouter.addGlobalRoute(pointer);
    HardwareKeyboard.instance.addHandler(key);
    heartbeat?.cancel();
    heartbeat = Timer.periodic(
      const Duration(seconds: 30),
      (_) => unawaited(pulse()),
    );
  }

  void detach() {
    WidgetsBinding.instance.pointerRouter.removeGlobalRoute(pointer);
    heartbeat?.cancel();
    HardwareKeyboard.instance.removeHandler(key);
    reset();
  }

  void reset() {
    next = 0;
    epoch++;
    lastID = null;
    lastAt = 0;
    lastLabel = null;
  }

  void interaction() {
    if (!foreground || !_companion.ready) {
      return;
    }
    lastAt = DateTime.now().millisecondsSinceEpoch;
    if (lastAt >= next && !busy) {
      unawaited(check());
    }
  }

  Future<void> pcActive(LedgerApi api, String name) async {
    if (name.isEmpty ||
        foreground ||
        api != _companion.host?.api ||
        busy ||
        !_companion.ready ||
        DateTime.now().millisecondsSinceEpoch < next) {
      return;
    }
    try {
      final age =
          await _PcUsage.bridge.invokeMethod<int>('interactionAge') ?? 60000;
      if (age > 30000 || age < 0 || api != _companion.host?.api) {
        return;
      }
      lastAt = DateTime.now().millisecondsSinceEpoch - age;
      await check(background: true);
    } catch (_) {}
  }

  Future<void> logged(String action) async {
    final h = _companion.host;
    if (h == null || !_companion.ready) {
      return;
    }
    try {
      await h.api.post('v1/daily/wellbeing', {
        'action': action,
        'kind': windowsClient ? 'windows' : 'android',
      });
    } catch (_) {}
  }

  Future<void> check({bool background = false}) async {
    final h = _companion.host;
    if (showing || busy || h == null || !_companion.ready || !_notifyNow) {
      return;
    }
    final api = h.api, owner = api.token, revision = epoch;
    bool valid() =>
        h.mounted &&
        h == _companion.host &&
        owner == api.token &&
        epoch == revision &&
        _companion.ready &&
        // The app hides content when paused even on an unlocked device.
        // Only a native activity check can allow a background notification.
        (!api.obscured.value || (background && api.deviceTimeout < 0)) &&
        !api.offlineStart &&
        _notifyNow;
    final now = DateTime.now().millisecondsSinceEpoch;
    if (!valid() || now < next || lastAt == 0) {
      return;
    }
    final f = api.focusStrip.value;
    if (f != null &&
        number(f['pausedAt']) == 0 &&
        f['phase'] == 'focus' &&
        (f['mode'] == 'Focus' || f['activity'] == 'Sleep')) {
      return;
    }
    busy = true;
    next = now + 30000;
    try {
      final zone = windowsClient
          ? (api.preferences.value['timeZone'] ?? 'UTC') as String
          : await _healthPlatform.invokeMethod<String>('zone') ?? 'UTC';
      if (!valid()) {
        return;
      }
      final payload = {
        'zone': zone,
        'kind': windowsClient ? 'windows' : 'android',
      };
      Future<Json> command(String action, [String? id]) =>
          api.post('v1/daily/wellbeing', {
            ...payload,
            'action': action,
            'age': DateTime.now().millisecondsSinceEpoch - lastAt,
            'id': ?id,
          });
      var result = await command('claim');
      if (!valid()) {
        return;
      }
      if (result['enabled'] == false) {
        next = now + 300000;
        return;
      }
      if (number(result['nextIn']) > 0) {
        next = now + number(result['nextIn']).toInt().clamp(5000, 180000);
      }
      if (number(result['wait']) > 0) {
        await Future<void>.delayed(
          Duration(
            milliseconds: number(result['wait']).toInt().clamp(1, 2500) + 40,
          ),
        );
        if (!valid() || !background && !foreground) {
          return;
        }
        result = await command('collect');
      }
      final id = result['id'];
      if (id is! String || !valid()) {
        return;
      }
      Future<void> answer(String action) async {
        if (!valid()) {
          return;
        }
        try {
          await command(action, id);
        } catch (_) {}
      }

      final labels = (result['labels'] as List? ?? [])
          .whereType<String>()
          .toList();
      if (labels.isEmpty ||
          DateTime.now().millisecondsSinceEpoch - lastAt > 30000) {
        await answer('failed');
        return;
      }
      final label = labels.first;
      final channel = windowsClient ? _PcUsage.bridge : _dailyNative;
      final shown =
          await channel.invokeMethod<bool>(
            'wellbeingNotice',
            windowsClient
                ? '$label · Open your guided break'
                : {'label': label, 'id': id},
          ) ??
          false;
      if (shown && valid()) {
        lastID = id;
        lastLabel = label;
        if (windowsClient) {
          unawaited(
            _trayChannel.invokeMethod<void>('nudge').catchError((_) {}),
          );
        }
      }
      await answer(shown ? 'shown' : 'failed');
    } catch (_) {
      /* Do not turn an unconfirmed request into a second prompt. */
    } finally {
      busy = false;
    }
  }

  Future<void> tray(String name) async {
    final h = _companion.host, id = lastID;
    lastID = null;
    lastLabel = null;
    if (h == null || id == null || !_companion.ready) {
      return;
    }
    await h.api.post('v1/daily/wellbeing', {
      'kind': windowsClient ? 'windows' : 'android',
      'id': id,
      'action': name,
    });
  }
}

// The index is a stable protocol with quick_tasks.h. Only navigation and
// draft creation may be launched from command-line or launcher arguments.
const _trayChannel = MethodChannel('lifeos/tray');
const _jumpLabels = {
  'capture': 'Quick capture',
  'task': 'Add task',
  'expense': 'Add expense',
  'focus': 'Focus',
  'timer': 'Activity timer',
  'daily': 'Daily',
  'agenda': 'Agenda',
  'shield': 'Shield',
  'mini': 'Mini apps',
};
String? jumpTask(List<String> args) {
  if (args.length != 1 || !RegExp(r'^--quick=[0-8]$').hasMatch(args.single)) {
    return null;
  }
  return _jumpLabels.keys.elementAt(int.parse(args.single.substring(8)));
}

String? _startupJump;
void _rememberJumpTask(List<String> args) {
  _startupJump = jumpTask(args);
}

void _dispatchJumpTask(_SessionState host) {
  if (_startupJump == null ||
      host.api.token.isEmpty ||
      !host.access.allowDevice() ||
      !_companion.ready) {
    return;
  }
  final key = _startupJump!;
  _startupJump = null;
  final owner = host.api.token;
  WidgetsBinding.instance.addPostFrameCallback((_) {
    if (host.mounted && host.api.token == owner) {
      unawaited(_trayAction(host, key));
    }
  });
}

bool _trayBusy = false;
Future<void> _trayAction(_SessionState host, String command) async {
  final api = host.api;
  // Windows can deliver a balloon click just before Flutter receives the
  // restored-window lifecycle event. Wait briefly, keeping all lock checks.
  if (command == 'guidedBreak' && api.obscured.value) {
    final session = api.token;
    for (var i = 0; i < 20 && api.obscured.value; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
      if (!host.mounted || api.token != session) return;
    }
  }
  if (_trayBusy ||
      !host.mounted ||
      api.token.isEmpty ||
      api.obscured.value ||
      !host.access.allowDevice() ||
      !_companion.ready) {
    return;
  }
  _trayBusy = true;
  final owner = api.token;
  try {
    switch (command) {
      case 'guidedBreak':
        await _wellbeing.open(host.context, _wellbeing.lastLabel ?? '');
      case 'endPass':
        final tracker = _PcUsage.activePass;
        if (tracker?.api == api) {
          tracker?.endPass();
        }
      case 'done':
      case 'snooze':
      case 'skip':
        await _wellbeing.tray(command);
      case 'task':
      case 'expense':
      case 'capture':
        await _quickCapture(
          host.context,
          api,
          initialKind: command == 'task'
              ? 'Task'
              : command == 'expense'
              ? 'Expense'
              : null,
        );
      case 'mini':
        await _companion.showPicker(host.context);
      case 'shield':
        host.launch('shield');
      case 'focus':
      case 'timer':
      case 'agenda':
      case 'daily':
        _dailyIntent.value =
            const {
              'focus': 'Focus',
              'timer': 'Timer',
              'agenda': 'Planner',
            }[command] ??
            'Today';
        if (host.route != 'daily') {
          host.launch('daily');
        }
      case 'transport':
      case 'next':
        if (api.musicStrip.value == null ||
            _focusLimits(api).blocks('music', _wallClock())) {
          return;
        }
        if (command == 'transport') {
          api.musicStrip.value?.toggle();
        } else {
          CompanionFeed.advance?.call();
        }
      case 'pause':
      case 'finish':
        final f = api.focusStrip.value;
        if (f == null) {
          return;
        }
        final res = await api.post('v1/mind/timer', {
          'command': command == 'finish'
              ? 'finish'
              : number(f['pausedAt']) > 0
              ? 'resume'
              : 'pause',
          'version': f['version'],
        });
        if (_companion.ready &&
            api.token == owner &&
            api.focusStrip.value == f) {
          api.focusUpdate(res);
        }
    }
  } catch (e) {
    if (host.mounted && api.token == owner) {
      notice(host.context, reason(e));
    }
  } finally {
    _trayBusy = false;
  }
}

const _shortcutOrderKey = 'lifeos.local.quickActions';
Future<void> _configureShortcuts(BuildContext context) async {
  final bus = windowsClient ? _trayChannel : _dailyNative;
  final options = <String, String>{..._jumpLabels};
  if (!windowsClient) {
    options.remove('mini');
    options.addAll({'water': 'Water', 'meal': 'Meal', 'limits': 'Limits'});
  }
  final stored = await LedgerApi.storage.read(key: _shortcutOrderKey);
  final limit = windowsClient
      ? options.length
      : (await bus.invokeMethod<int>('shortcutLimit') ?? 4);
  final selected = (stored ?? 'capture,focus,expense,task')
      .split(',')
      .where(options.containsKey)
      .toSet()
      .take(limit)
      .toList();
  if (!context.mounted) {
    return;
  }
  final accepted = await showDialog<bool>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, update) => AlertDialog(
        title: Text(windowsClient ? 'Taskbar shortcuts' : 'Launcher shortcuts'),
        content: SizedBox(
          width: 400,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  'Choose up to $limit actions. This device stores only the action order.',
                ),
                for (final (index, key) in selected.indexed)
                  ListTile(
                    title: Text(options[key]!),
                    leading: IconButton(
                      tooltip: 'Remove',
                      onPressed: () => update(() => selected.remove(key)),
                      icon: const Icon(Icons.remove_circle_outline),
                    ),
                    trailing: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        IconButton(
                          tooltip: 'Move earlier',
                          onPressed: index == 0
                              ? null
                              : () => update(
                                  () => selected.insert(
                                    index - 1,
                                    selected.removeAt(index),
                                  ),
                                ),
                          icon: const Icon(Icons.arrow_upward),
                        ),
                        IconButton(
                          tooltip: 'Move later',
                          onPressed: index + 1 == selected.length
                              ? null
                              : () => update(
                                  () => selected.insert(
                                    index + 1,
                                    selected.removeAt(index),
                                  ),
                                ),
                          icon: const Icon(Icons.arrow_downward),
                        ),
                      ],
                    ),
                  ),
                const Divider(),
                for (final key in options.keys.where(
                  (k) => !selected.contains(k),
                ))
                  ListTile(
                    title: Text(options[key]!),
                    leading: const Icon(Icons.add),
                    enabled: selected.length < limit,
                    onTap: () => update(() => selected.add(key)),
                  ),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Apply'),
          ),
        ],
      ),
    ),
  );
  if (accepted != true || !context.mounted) {
    return;
  }
  final ok = await bus.invokeMethod<bool>(
    windowsClient ? 'configure' : 'configureShortcuts',
    selected,
  );
  if (ok != true) {
    throw const ApiFailure('Shortcuts could not be updated. Try again later.');
  }
  await LedgerApi.storage.write(
    key: _shortcutOrderKey,
    value: selected.join(','),
  );
}
