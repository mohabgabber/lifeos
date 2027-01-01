part of 'main.dart';

const _clockIcons = [
  Icons.category_outlined,
  Icons.star_border,
  Icons.directions_walk,
  Icons.school_outlined,
  Icons.bedtime_outlined,
  Icons.headphones,
  Icons.brush,
  Icons.coffee,
];
const _clockActivities = [
  'Work',
  'Learning',
  'Sleep',
  'Eating',
  'Exercise',
  'Travel',
  'Leisure',
  'Break',
];
bool isFocusMode(String mode) => mode == 'Focus';
final _clockSetup = Expando<Json>();

Future<Json?> _chooseTimeLink(
  BuildContext context,
  LedgerApi api, {
  bool running = false,
}) async {
  final response = await api.post('v1/daily/work-links', {});
  if (!context.mounted) {
    return null;
  }
  final links = rows(response['links']).toList();
  final key = 'timer.recents/${sha256.convert(utf8.encode(api.token))}';
  final recent = (jsonDecode(
    await LedgerApi.storage.read(key: key) ?? '[]',
  ) as List).cast<String>();
  if (!context.mounted) {
    return null;
  }
  int rank(Json row) {
    final i = recent.indexOf(row['id']);
    return i < 0 ? recent.length : i;
  }

  links.sort((a, b) => rank(a).compareTo(rank(b)));
  var filter = '', assign = false;
  final picked = await showModalBottomSheet<Json>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, update) {
        final found = links
            .where(
              (l) => '${l['project']} ${l['title']}'.toLowerCase().contains(
                filter,
              ),
            )
            .toList();
        return Padding(
          padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(ctx).bottom),
          child: SizedBox(
            height: 440,
            child: Column(
              children: [
                Padding(
                  padding: const EdgeInsets.all(12),
                  child: TextField(
                    decoration: const InputDecoration(
                      labelText: 'Find a project or open task',
                      prefixIcon: Icon(Icons.search),
                    ),
                    onChanged: (v) => update(() => filter = v.toLowerCase()),
                  ),
                ),
                if (running)
                  CheckboxListTile(
                    value: assign,
                    onChanged: (v) => update(() => assign = v == true),
                    title: const Text('Include earlier unassigned time'),
                  ),
                Expanded(
                  child: ListView.builder(
                    itemCount: found.length + 1,
                    itemBuilder: (ctx, i) {
                      final Json l = i == 0
                          ? {'id': '', 'title': 'No project'}
                          : found[i - 1];
                      return ListTile(
                        leading: recent.contains(l['id'])
                            ? const Icon(Icons.history)
                            : null,
                        title: Text(l['title'] ?? ''),
                        subtitle: l['project'] == null
                            ? null
                            : Text(l['project']),
                        onTap: () =>
                            Navigator.pop(ctx, {...l, 'assign': assign}),
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
        );
      },
    ),
  );
  if (picked != null && picked['id'] != '') {
    try {
      await LedgerApi.storage.write(
        key: key,
        value: jsonEncode({picked['id'], ...recent}.take(6).toList()),
      );
    } catch (_) {}
  }
  return picked;
}

extension _ActivityClock on _FocusAndWellbeingState {
  String get timeKey =>
      'clock/${sha256.convert(utf8.encode('${api.origin}/${grant['member']}'))}';
  Future<void> restoreClock() async {
    final pending = await LedgerApi.storage.read(key: '$timeKey/pending');
    final saved = await LedgerApi.storage.read(key: timeKey);
    if (!active) {
      return;
    }
    if (pending != null) {
      localClock = jsonDecode(pending) as Json;
      timerVersion = localClock!['version'];
      timerState = localClock!['timer'];
      plan = timerState['plan'];
    }
    clockChoices = jsonDecode(saved ?? '{}') as Json;
    final setup = _clockSetup[api];
    _clockSetup[api] = null;
    clockMode = setup?['mode'] ?? clockChoices['mode'] ?? 'Focus';
    clockActivity = setup?['activity'] ?? clockChoices['activity'] ?? 'Work';
    clockBlock = setup?['block'] ?? '';
    clockLink = setup?['link'] ?? '';
    clockMinutes = setup?['minutes'] ?? clockChoices['minutes'];
  }

  Future<void> rememberClock(int minutes) async {
    clockChoices = {
      ...clockChoices,
      'mode': clockMode,
      'activity': clockActivity,
      'minutes': minutes,
      'recent': {
        minutes,
        ...(clockChoices['recent'] as List? ?? []).cast<int>(),
      }.take(4).toList(),
    };
    await LedgerApi.storage.write(
      key: timeKey,
      value: jsonEncode(clockChoices),
    );
  }

  Future<Json> clockRequest(Json request) async {
    final command = request['command'];
    final pending = localClock;
    final at = nowMs + offset;
    final receipt = requestKey();
    if (pending != null && command == '') {
      final result = await call('timer', {
        'command': 'offline',
        'version': pending['version'],
        'offline': pending['offline'],
      });
      if (result['stale'] == true) {
        pending['conflict'] = true;
        throw const ApiFailure(
          'A second clock changed online. Your local times are saved here for review.',
        );
      }
      await LedgerApi.storage.delete(key: '$timeKey/pending');
      localClock = null;
      return result;
    }
    if (pending == null) {
      try {
        return await call('timer', {
          ...request,
          if (command != '') 'receipt': receipt,
        });
      } on ApiFailure catch (e) {
        if (!e.network || command == '') {
          rethrow;
        }
      }
    }
    if (!active ||
        !['start', 'pause', 'resume', 'finish'].contains(command) ||
        pending?['conflict'] == true) {
      throw const ApiFailure('Reconnect before making this change.');
    }
    final t = <String, dynamic>{...timerState};
    final actions = rows(pending?['offline']).toList();
    if (actions.length >= 100) {
      throw const ApiFailure('Reconnect to save your clock changes.');
    }
    if (command == 'start') {
      t.addAll({
        'phase': 'focus',
        'session': requestKey(),
        'started': at,
        'round': 1,
        'start': at,
        'end':
            at +
            (clockMode == 'Timer'
                ? 604800000
                : request['plan']['work'] * 60000),
        'pausedAt': 0,
        'plan': request['plan'],
        'mode': clockMode,
        'activity': clockActivity,
        'link': clockLink,
        'block': clockBlock,
      });
    } else if (command == 'pause') {
      t['pausedAt'] = at;
    } else if (command == 'resume') {
      final delta = at - (t['pausedAt'] as int);
      t['start'] += delta;
      t['end'] += delta;
      t['pausedAt'] = 0;
    } else {
      t['phase'] = 'finished';
      t['end'] = at;
      t['pausedAt'] = 0;
    }
    actions.add({
      'receipt': receipt,
      'at': at,
      for (final k in ['command', 'plan', 'mode', 'activity', 'link', 'block'])
        if (request[k] != null) k: request[k],
    });
    final next = <String, dynamic>{
      'timer': t,
      'now': at,
      'version': timerVersion,
      'offline': actions,
    };
    await LedgerApi.storage.write(
      key: '$timeKey/pending',
      value: jsonEncode(next),
    );
    localClock = next;
    return next;
  }

  Future<void> chooseActivity() async {
    var name = '', icon = 0, color = 0;
    final custom = Map<String, dynamic>.from(clockChoices['styles'] ?? {});
    final selected = await showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) => AlertDialog(
          title: const Text('What are you timing?'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Wrap(
                  spacing: 6,
                  children: [
                    for (final a in [..._clockActivities, ...custom.keys])
                      ActionChip(
                        avatar: clockIcon(a),
                        label: Text(a),
                        onPressed: () => Navigator.pop(ctx, a),
                      ),
                  ],
                ),
                TextField(
                  maxLength: 36,
                  decoration: const InputDecoration(
                    labelText: 'Custom activity',
                  ),
                  onChanged: (v) => update(() => name = v.trim()),
                ),
                Wrap(
                  children: [
                    for (final (i, v) in _clockIcons.indexed)
                      IconButton(
                        tooltip: 'Choose activity icon ${i + 1}',
                        onPressed: () => update(() => icon = i),
                        icon: Icon(v, color: i == icon ? mint : null),
                      ),
                  ],
                ),
                Wrap(
                  children: [
                    for (final (i, v) in _limitPalette.indexed)
                      IconButton(
                        tooltip: v,
                        onPressed: () => update(() => color = i),
                        icon: Icon(
                          color == i ? Icons.check_circle : Icons.circle,
                          color: _limitColor({'color': v}),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed:
                  name.isEmpty ||
                      _clockActivities.contains(name) ||
                      utf8.encode(name).length > 80
                  ? null
                  : () {
                      custom[name] = {'icon': icon, 'color': color};
                      Navigator.pop(ctx, name);
                    },
              child: const Text('Use custom activity'),
            ),
          ],
        ),
      ),
    );
    if (active && selected != null) {
      clockActivity = selected;
      clockChoices['styles'] = custom;
      redraw();
      await LedgerApi.storage.write(
        key: timeKey,
        value: jsonEncode(clockChoices),
      );
    }
  }

  Icon clockIcon(String label) {
    final style = clockChoices['styles']?[label];
    return Icon(
      _clockIcons.elementAtOrNull(number(style?['icon']).toInt()) ??
          Icons.category_outlined,
      color: style == null
          ? null
          : _limitColor({
              'color':
                  _limitPalette.elementAtOrNull(
                    number(style['color']).toInt(),
                  ) ??
                  _limitPalette.first,
            }),
    );
  }

  Widget clockTools(bool elapsed) {
    final setup = !timerRunning && !elapsed;
    return Column(
      children: [
        if (localClock != null)
          ExpansionTile(
            title: Text(
              localClock!['conflict'] == true
                  ? 'Review clock conflict'
                  : 'Clock saved on this device',
            ),
            children: [
              for (final a in rows(localClock!['offline']))
                ListTile(
                  title: Text(a['command']),
                  trailing: Text(_mindDate(a['at'])),
                ),
              if (localClock!['conflict'] == true)
                TextButton(
                  onPressed: () => run(() async {
                    if (!await confirm(
                      context,
                      'Keep the online session?',
                      'Only discard these local changes after copying any times you need.',
                      proceed: 'Keep online',
                    )) {
                      return;
                    }
                    await LedgerApi.storage.delete(key: '$timeKey/pending');
                    localClock = null;
                    timerVersion = -1;
                    await timerCommand('');
                  }),
                  child: const Text('Use online session'),
                ),
            ],
          ),
        if (setup) ...[
          LayoutBuilder(
            builder: (context, box) {
              const modes = ['Focus', 'Timer', 'Countdown'];
              void choose(String mode) {
                clockMode = mode;
                redraw();
              }

              if (box.maxWidth < MediaQuery.textScalerOf(context).scale(314)) {
                return Wrap(
                  alignment: WrapAlignment.center,
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final mode in modes)
                      ChoiceChip(
                        label: Text(mode),
                        selected: mode == clockMode,
                        showCheckmark: false,
                        onSelected: posting ? null : (_) => choose(mode),
                      ),
                  ],
                );
              }
              return SegmentedButton<String>(
                showSelectedIcon: false,
                segments: [
                  for (final mode in modes)
                    ButtonSegment(value: mode, label: Text(mode)),
                ],
                selected: {clockMode},
                onSelectionChanged: posting ? null : (v) => choose(v.first),
              );
            },
          ),
          gap(16),
        ],
        Wrap(
          spacing: 10,
          runSpacing: 10,
          alignment: WrapAlignment.center,
          children: [
            ActionChip(
              avatar: clockIcon(clockActivity),
              label: Text(clockActivity),
              onPressed: setup && !posting ? chooseActivity : null,
            ),
            if (!elapsed && timerState['awaitingJoin'] != true)
              ActionChip(
                avatar: const Icon(Icons.account_tree_outlined),
                label: Text(clockLink.isEmpty ? 'Link project' : 'Change link'),
                onPressed: posting
                    ? null
                    : () => run(() async {
                        final pick = await _chooseTimeLink(
                          context,
                          api,
                          running: timerRunning,
                        );
                        if (pick == null || !active) {
                          return;
                        }
                        if (timerRunning) {
                          await timerCommand('link', {
                            'link': pick['id'],
                            'assign': pick['assign'],
                          });
                        } else {
                          clockLink = pick['id'];
                          redraw();
                        }
                      }),
              ),
            if (setup && clockMode != 'Timer')
              for (final n in (clockChoices['recent'] as List? ?? [15, 25, 45]))
                ChoiceChip(
                  label: Text('$n min'),
                  selected: n == clockMinutes,
                  onSelected: (_) {
                    clockMinutes = n;
                    redraw();
                  },
                ),
            if (setup && clockMode == 'Focus')
              ActionChip(
                label: Text(
                  '${plan["rounds"]} rounds · ${plan["rest"]} min rest',
                ),
                onPressed: () => run(intervalSetup),
              ),
            if (timerState['phase'] == 'finished' &&
                localClock == null &&
                ['Eating', 'Exercise'].contains(timerState['activity']))
              ActionChip(
                avatar: Icon(
                  timerState['activity'] == 'Eating'
                      ? Icons.restaurant
                      : Icons.fitness_center,
                ),
                label: Text(
                  timerState['activity'] == 'Eating'
                      ? 'Log meal in Health'
                      : 'Review workout in Health',
                ),
                onPressed: posting
                    ? null
                    : () {
                        final h = _companion.host;
                        if (!active ||
                            h == null ||
                            h.api != api ||
                            !h.mounted ||
                            api.obscured.value) {
                          return;
                        }
                        final workout = timerState['activity'] == 'Exercise';
                        final end =
                            rows(timerState['segments'])
                                .where(
                                  (s) =>
                                      s['session'] == timerState['session'] &&
                                      s['break'] != true,
                                )
                                .map((s) => number(s['end']).toInt())
                                .lastOrNull ??
                            number(timerState['end']).toInt();
                        final duration = number(timerState['elapsed']).toInt();
                        if (end <= 0 || end > nowMs + offset + 2000) {
                          return;
                        }
                        api.libraryJump = {
                          'app': 'health',
                          'kind': 'clockEntry',
                          'entryType': workout ? 'workout' : 'meal',
                          if (workout && (timerState['session'] ?? '') != '')
                            'clockSession': sha256
                                .convert(
                                  utf8.encode(
                                    'exercise/${timerState['session']}',
                                  ),
                                )
                                .toString(),
                          'archive': DateTime.fromMillisecondsSinceEpoch(end)
                              .toIso8601String(),
                          'minutes': (duration / 60000).round().clamp(1, 1440),
                          'until': nowMs + 120000,
                        };
                        h.launch('health');
                      },
              ),
            if (timerState['phase'] == 'finished')
              ActionChip(
                avatar: const Icon(Icons.undo),
                label: const Text('Undo session'),
                onPressed: posting
                    ? null
                    : () => run(() async {
                        if (await confirm(
                          context,
                          'Undo this activity?',
                          'Remove its time and linked project credit.',
                          proceed: 'Undo',
                        )) {
                          await timerCommand('undo');
                        }
                      }),
              ),
          ],
        ),
      ],
    );
  }

  Future<void> intervalSetup() async {
    final next = <String, dynamic>{...plan};
    final accepted = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Focus intervals'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final entry in const {
                'rounds': 'Rounds',
                'rest': 'Break minutes',
                'long': 'Long break minutes',
                'every': 'Long break every',
                'goal': 'Daily focus goal',
              }.entries)
                TextFormField(
                  initialValue: '${next[entry.key]}',
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(labelText: entry.value),
                  onChanged: (v) => next[entry.key] = int.tryParse(v) ?? 0,
                ),
            ],
          ),
        ),
        actions: [
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (accepted == true && active) {
      await timerCommand('plan', next);
    }
  }
}
