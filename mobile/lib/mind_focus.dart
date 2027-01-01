part of 'main.dart';

String _mindClock(int seconds, {bool compact = false}) {
  final hours = seconds ~/ 3600;
  final minutes = (seconds ~/ 60 % 60).toString().padLeft(
    compact && hours == 0 ? 1 : 2,
    '0',
  );
  final rest = (seconds % 60).toString().padLeft(2, '0');
  return '${hours == 0 ? '' : '$hours:'}$minutes:$rest';
}

String _mindDate(int stamp) =>
    DateFormat('d MMM y · HH:mm')
        .format(DateTime.fromMillisecondsSinceEpoch(stamp));
// A scheduled timer can only use the exact private profile revision that
// created it. No library or stream data is read until the user joins.
Json? _scheduledProfile(Json timer, List<Json> items) {
  final session = timer['session'];
  if (timer['awaitingJoin'] != true || session is! String || session.isEmpty) {
    return null;
  }
  final log = items
      .where(
        (x) =>
            x['kind'] == 'focus-log' &&
            x['owned'] == true &&
            x['data']['options']?['session'] == session,
      )
      .firstOrNull;
  final options = log?['data']?['options'];
  if (options == null) return null;
  final p = items
      .where(
        (x) =>
            x['owned'] == true &&
            x['id'] == options['profile'] &&
            "${x['version']}" == options['revision'] &&
            ['rule', 'profile'].contains(x['kind']),
      )
      .firstOrNull;
  if (p == null || p['data']['done'] == true) return null;
  final settings = p['data']['options'];
  if (settings == null ||
      settings['autoFocus'] != 'yes' ||
      (p['kind'] == 'rule' && settings['approved'] != 'yes')) {
    return null;
  }
  return p['data'];
}

Json? scheduledFocusSong(Json timer, List<Json> items) {
  final settings = _scheduledProfile(timer, items)?['options'];
  if (settings == null || settings['joinMusic'] != 'yes') return null;
  final id = settings['musicId'];
  if (id is! String || id.isEmpty) return null;
  return {'id': id, 'name': settings['music'] ?? 'Music'};
}

extension _MindFocus on _FocusAndWellbeingState {
  bool get timerRunning =>
      ['focus', 'break', 'long break'].contains(timerState['phase']);
  Future<void> timerCommand(String command, [Json? options]) async {
    if (!active) return;
    if (posting) {
      if (command != '') throw const ApiFailure('Timer is syncing. Try again.');
      return;
    }
    final joining = timerState['session'];
    final profile = command == 'join'
        ? _scheduledProfile(timerState, widget.profiles)
        : null;
    final rev = generation, then = nowMs;
    posting = true;
    last = then;
    if (command != '') redraw();
    try {
      final params = <String, dynamic>{
        if (command == 'start') ...{
          'mode': clockMode,
          'activity': clockActivity,
          'link': clockLink,
          'block': clockBlock,
        },
        if (['link', 'extend'].contains(command)) ...?options,
        'version': timerVersion,
        'command': command,
        'listen': notify,
        'confirm': command == 'clear',
        if (command == 'start' || command == 'plan') 'plan': ?options,
      };
      final data = await clockRequest(params);
      if (!active || rev != generation) return;
      offset = (data['now'] as int) - (then + nowMs) ~/ 2;
      final updated = timerState.isEmpty || timerVersion != data['version'];
      if (!updated &&
          data['timer']?['segments'] == null &&
          timerState['segments'] != null) {
        data['timer']['segments'] = timerState['segments'];
      }
      timerState = data['timer'];
      if (timerRunning || timerState['phase'] == 'elapsed') {
        clockMode = timerState['mode'] ?? 'Focus';
        clockActivity = timerState['activity'] ?? 'Work';
        clockLink = timerState['link'] ?? '';
        clockBlock = timerState['block'] ?? '';
      } else if (command == 'finish' ||
          command == 'undo' ||
          command == 'reset') {
        clockLink = '';
        clockBlock = '';
        clockTask = '';
      }
      timerVersion = data['version'];
      if (updated) {
        widget.focusChanged?.call(data);
      }
      plan = timerState['plan'];
      if (timerState['history'] != null) {
        history = rows(timerState['history']).reversed.toList();
      }
      if (data['notify'] == true && notify) {
        await _mindPlatform.invokeMethod<bool>('notify', {
          'phase': timerState['phase'],
        });
      }
      if (data['stale'] == true) {
        throw const ApiFailure(
          'The timer changed. Check its state before trying again.',
        );
      }
      _focusLimits(api).update(
        data,
        _wallClock(),
        profile: timerState['session'] == joining ? profile : null,
      );
    } finally {
      posting = false;
      redraw();
    }
  }

  List<Widget> focusView() {
    if (timerState.isEmpty) {
      return [
        actionButton(
          'Load timer',
          Icons.refresh,
          () => run(() => timerCommand('')),
        ),
      ];
    }
    final t = timerState;
    final ready = t['phase'] == 'ready', paused = t['pausedAt'] != 0;
    final elapsed = t['phase'] == 'elapsed';
    final countUp = clockMode == 'Timer';
    final total = timerRunning
        ? (number(t['end']) - number(t['start'])) / 1000
        : number(plan['work']) * 60;
    final left = countUp
        ? timerRunning
              ? math.max(
                  0,
                  ((paused ? number(t['pausedAt']) : nowMs + offset) -
                          number(t['start'])) ~/
                      1000,
                )
              : 0
        : timerRunning
        ? math.max(
            0,
            ((number(t['end']) -
                        (paused ? number(t['pausedAt']) : nowMs + offset)) /
                    1000)
                .ceil(),
          )
        : ready
        ? total.round()
        : 0;
    final currentDay = day();
    final done = history
        .where(
          (h) =>
              day(DateTime.fromMillisecondsSinceEpoch(h['at'])) == currentDay,
        )
        .fold<int>(0, (sum, h) => sum + (h['minutes'] as int));
    void command(String type) {
      if (type != 'start') {
        unawaited(run(() => timerCommand(type)));
        return;
      }
      unawaited(
        run(() async {
          final pick = countUp
              ? number(plan['work']).toInt()
              : await _chooseFocusDuration(
                  context,
                  clockMinutes ?? number(plan['work']).toInt(),
                  title: clockMode == 'Focus'
                      ? 'Set your focus time'
                      : 'Set countdown',
                );
          if (active && pick != null && !timerRunning) {
            await rememberClock(pick);
            await timerCommand('start', {
              ...plan,
              'work': pick,
              'rounds': clockMode == 'Focus' ? plan['rounds'] : 1,
            });
          }
        }),
      );
    }

    final join = t['awaitingJoin'] == true;

    final playing = timerRunning && !paused && !join;
    final phase = paused
        ? 'Paused'
        : elapsed
        ? 'Time is up'
        : !isFocusMode(clockMode)
        ? clockMode
        : ready
        ? 'Deep focus'
        : titleCase(t['phase']);
    final isBreak = timerRunning && t['phase'] != 'focus';
    final accent = paused
        ? const Color(0xffffce88)
        : isBreak
        ? const Color(0xffcabdff)
        : const Color(0xff87f0d1);
    final completed = (done / math.max(1, number(plan['goal']))).clamp(
      0.0,
      1.0,
    );
    final controls = Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (plan['label'] != '') ...[
          Text(
            plan['label'],
            textAlign: TextAlign.center,
            style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600),
          ),
          gap(6),
        ],
        Text(
          elapsed
              ? 'Stopped · waiting time excluded'
              : !isFocusMode(clockMode)
              ? clockActivity
              : timerRunning
              ? 'Round ${t["round"]} of ${plan["rounds"]}'
              : 'Choose your focus time',
          textAlign: TextAlign.center,
          style: const TextStyle(color: Color(0xffc9d9e5)),
        ),
        gap(14),
        Wrap(
          alignment: WrapAlignment.center,
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: 8,
          runSpacing: 8,
          children: [
            if (timerRunning || elapsed)
              OutlinedButton(
                onPressed: posting
                    ? null
                    : () => command(join ? 'reset' : 'finish'),
                child: Text(join ? 'Dismiss' : 'Finish'),
              ),
            if (elapsed) ...[
              TextButton(
                onPressed: posting
                    ? null
                    : () => run(() => timerCommand('extend', {'minutes': 5})),
                child: const Text('+5 min'),
              ),
              FilledButton(
                onPressed: posting ? null : () => command('continue'),
                child: const Text('Continue as timer'),
              ),
            ] else
              FilledButton.icon(
                style: FilledButton.styleFrom(
                  backgroundColor: accent,
                  foregroundColor: const Color(0xff092436),
                  disabledBackgroundColor: Colors.white24,
                  disabledForegroundColor: Colors.white70,
                  padding: const EdgeInsets.symmetric(horizontal: 20),
                ),
                onPressed: posting
                    ? null
                    : () => command(
                        join
                            ? 'join'
                            : !timerRunning
                            ? 'start'
                            : paused
                            ? 'resume'
                            : 'pause',
                      ),
                icon: Icon(
                  playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
                ),
                label: Text(
                  join
                      ? 'Join'
                      : !timerRunning
                      ? 'Start'
                      : paused
                      ? 'Resume'
                      : 'Pause',
                ),
              ),
          ],
        ),
      ],
    );
    return [
      if (!expanded) ...[clockTools(elapsed), gap(22)],
      Container(
        key: const ValueKey('daily-focus-panel'),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(24),
          border: Border.all(color: accent.withValues(alpha: .24)),
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [
              Color.alphaBlend(
                accent.withValues(alpha: .13),
                const Color(0xff0f2236),
              ),
              const Color(0xff0e1c2d),
            ],
          ),
        ),
        padding: const EdgeInsets.fromLTRB(14, 6, 14, 20),
        child: DefaultTextStyle(
          style: const TextStyle(color: Colors.white, fontSize: 14),
          child: Column(
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Flexible(
                    child: TextButton.icon(
                      onPressed: api.openMusic,
                      icon: const Icon(Icons.headphones_rounded),
                      label: const Text(
                        'Open Music',
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: expanded ? 'Exit fullscreen' : 'Fullscreen',
                    onPressed: () {
                      expanded = !expanded;
                      redraw();
                    },
                    icon: Icon(
                      expanded ? Icons.fullscreen_exit : Icons.fullscreen,
                      color: Colors.white,
                    ),
                  ),
                ],
              ),
              LayoutBuilder(
                builder: (context, box) {
                  final horizontal =
                      box.maxWidth >= 570 &&
                      MediaQuery.textScalerOf(context).scale(14) <= 21;
                  final room = horizontal
                      ? box.maxWidth * .4
                      : box.maxWidth - 16;
                  final target = expanded
                      ? 340.0
                      : horizontal
                      ? 208.0
                      : 192.0;
                  final size = math.max(0.0, math.min(room, target));
                  final dial = Container(
                    width: size,
                    height: size,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      gradient: RadialGradient(
                        colors: [
                          accent.withValues(alpha: .12),
                          accent.withValues(alpha: .015),
                        ],
                      ),
                    ),
                    child: Stack(
                      alignment: Alignment.center,
                      children: [
                        Positioned.fill(
                          child: CircularProgressIndicator(
                            value: !countUp && total > 0
                                ? (left / total).clamp(0.0, 1.0)
                                : 0,
                            color: accent,
                            strokeCap: StrokeCap.round,
                            backgroundColor: Colors.white12,
                            strokeWidth: 6,
                          ),
                        ),
                        Padding(
                          padding: EdgeInsets.all(size * .115),
                          child: FittedBox(
                            fit: BoxFit.scaleDown,
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Text(
                                  phase,
                                  style: TextStyle(
                                    color: accent,
                                    fontSize: 16,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                                Text(
                                  _mindClock(left),
                                  style: TextStyle(
                                    color: Colors.white,
                                    fontSize: size * .25,
                                    fontFeatures: const [
                                      ui.FontFeature.tabularFigures(),
                                    ],
                                    fontWeight: FontWeight.w700,
                                    letterSpacing: -1.6,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  );
                  return horizontal
                      ? Row(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            dial,
                            gapX(24),
                            Flexible(
                              child: ConstrainedBox(
                                constraints: const BoxConstraints(
                                  maxWidth: 360,
                                ),
                                child: controls,
                              ),
                            ),
                          ],
                        )
                      : Column(children: [dial, gap(18), controls]);
                },
              ),
              if (!expanded && isFocusMode(clockMode)) ...[
                gap(16),
                Text(
                  completed == 1
                      ? 'Daily goal reached · $done min'
                      : '$done / ${plan["goal"]} min today',
                  textAlign: TextAlign.center,
                  style: const TextStyle(
                    color: Color(0xffc9d9e5),
                    fontWeight: FontWeight.w500,
                  ),
                ),
                gap(8),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 340),
                  child: LinearProgressIndicator(
                    value: completed,
                    borderRadius: BorderRadius.circular(8),
                    backgroundColor: Colors.white12,
                    color: accent,
                    minHeight: 6,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
      if (join)
        Text(
          'Scheduled focus · Join to count the remaining whole minutes, or reset to dismiss.',
          style: muted,
        ),
    ];
  }
}

Future<int?> _chooseFocusDuration(
  BuildContext context,
  int initial, {
  String title = 'Set your focus time',
}) async {
  final start = initial.clamp(1, 180);
  final hours = TextEditingController(text: '${start ~/ 60}');
  final minutes = TextEditingController(text: '${start % 60}');
  try {
    return await showDialog<int>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) {
          final h = int.tryParse(hours.text) ?? (hours.text.isEmpty ? 0 : -1);
          final m =
              int.tryParse(minutes.text) ?? (minutes.text.isEmpty ? 0 : -1);
          final total = h * 60 + m;
          final valid =
              h >= 0 && m >= 0 && m < 60 && total >= 1 && total <= 180;
          Widget field(TextEditingController c, String title) => Expanded(
            child: TextField(
              keyboardType: TextInputType.number,
              controller: c,
              maxLength: 2,
              decoration: InputDecoration(labelText: title, counterText: ''),
              onChanged: (_) => update(() {}),
            ),
          );
          return AlertDialog(
            title: Text(title),
            content: SizedBox(
              width: 340,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final n in [15, 25, 45, 60, 90])
                        ChoiceChip(
                          label: Text('$n min'),
                          selected: valid && total == n,
                          onSelected: (_) => update(() {
                            hours.text = '${n ~/ 60}';
                            minutes.text = '${n % 60}';
                          }),
                        ),
                    ],
                  ),
                  gap(18),
                  Row(
                    children: [
                      field(hours, 'Hours'),
                      gapX(12),
                      field(minutes, 'Minutes'),
                    ],
                  ),
                  if (!valid)
                    const Text('Choose between 1 minute and 3 hours.'),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: valid ? () => Navigator.pop(ctx, total) : null,
                child: const Text('Start'),
              ),
            ],
          );
        },
      ),
    );
  } finally {
    // The dialog may still paint during the reverse transition.
    await Future<void>.delayed(const Duration(milliseconds: 350));
    hours.dispose();
    minutes.dispose();
  }
}
