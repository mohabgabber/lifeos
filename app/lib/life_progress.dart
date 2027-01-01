part of 'main.dart';

/// The app gate owns this element. No private timelines or GPS coordinates are
/// written to the startup cache, recents or the app switcher's preview store.
class LifeProgress extends StatefulWidget {
  const LifeProgress(
    this.api, {
    super.key,
    required this.health,
    required this.unsent,
    required this.sync,
    this.permission = '',
    required this.zone,
    this.revision = '',
    this.archive = false,
    this.initialDay = '',
  });
  final LedgerApi api;
  final bool health, archive;
  final String initialDay;
  final int unsent;
  final String permission;
  final VoidCallback sync;
  final String zone, revision;
  @override
  State<LifeProgress> createState() => _LifeProgressState();
}

class _LifeProgressState extends State<LifeProgress>
    with WidgetsBindingObserver {
  Json summary = {}, view = {};
  String section = '', day = '', error = '';
  bool busy = false, major = false;
  int seq = 0, gain = 0;
  Timer? refreshTimer, glowTimer;
  final notices = GlobalKey();
  String get mode => (widget.api.preferences.value['experience'] ?? 'Balanced')
      .toString()
      .toLowerCase();
  bool get motion =>
      mode != 'minimal' && !MediaQuery.disableAnimationsOf(context);
  Color get accent => switch (summary['theme']) {
    'Aurora' => const Color(0xff80f4cb),
    'Ocean' => const Color(0xff8ecbff),
    'Sunset' => const Color(0xffffc28b),
    _ => widget.health ? const Color(0xffa8e5b1) : const Color(0xff84dfd7),
  };
  static const metrics = [
    'focus',
    'screen',
    'steps',
    'exercise',
    'sleep',
    'mood',
    'work',
    'meditation',
    'energy',
    'completed',
    'protein',
    'water',
    'switches',
    'night',
    'social',
    'morning exercise',
    'afternoon focus',
    'session length',
  ];
  @override
  void initState() {
    super.initState();
    if (widget.archive) {
      WidgetsBinding.instance.addObserver(this);
      day = widget.initialDay;
      section = 'moments';
      unawaited(load(section));
    } else {
      schedule();
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!widget.archive) return;
    if (state == AppLifecycleState.hidden ||
        state == AppLifecycleState.paused) {
      setState(() {
        seq++;
        view = {};
        busy = false;
      });
    }
    if (state == AppLifecycleState.resumed && view.isEmpty && !busy) {
      unawaited(load(section));
    }
  }

  void schedule() {
    refreshTimer?.cancel();
    refreshTimer = Timer(const Duration(milliseconds: 340), () {
      if (mounted && !busy) unawaited(load(section));
    });
  }

  @override
  void didUpdateWidget(LifeProgress old) {
    super.didUpdateWidget(old);
    if (old.api != widget.api || old.health != widget.health) {
      seq++;
      busy = false;
      summary = {};
      view = {};
      day = '';
      section = widget.archive ? 'moments' : '';
      error = '';
      schedule();
    } else if (old.revision != widget.revision || old.zone != widget.zone) {
      schedule();
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    seq++;
    refreshTimer?.cancel();
    glowTimer?.cancel();
    super.dispose();
  }

  Future<void> load(String tab, {Json args = const {}, String? date}) async {
    final id = ++seq;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final reply = await widget.api.post(
        widget.health ? 'v1/health/life-progress' : 'v1/daily/life-progress',
        {'zone': widget.zone, 'tab': tab, 'day': date ?? day, ...args},
      );
      if (!mounted || seq != id) return;
      if (reply['missions'] is List) {
        final old = summary['xp'] as int?;
        final xp = reply['xp'] as int;
        gain = old == null ? 0 : math.max(0, xp - old);
        major = old != null && old ~/ 500 < xp ~/ 500;
        summary = reply;
        if (!motion ||
            reply['quiet'] == true ||
            WidgetsBinding.instance.lifecycleState !=
                AppLifecycleState.resumed) {
          gain = 0;
        }
        if (gain > 0) {
          if (!windowsClient &&
              (widget.api.preferences.value['haptics'] ?? 'off') != 'off') {
            unawaited(
              major
                  ? HapticFeedback.heavyImpact()
                  : HapticFeedback.selectionClick(),
            );
          }
          if (mode == 'immersive' &&
              widget.api.preferences.value['sounds'] == true &&
              widget.api.musicStrip.value == null &&
              widget.api.cinemaStrip.value == null &&
              widget.api.focusStrip.value == null) {
            unawaited(SystemSound.play(SystemSoundType.click));
          }
          glowTimer?.cancel();
          glowTimer = Timer(const Duration(milliseconds: 3400), () {
            if (mounted) {
              setState(() {
                gain = 0;
                major = false;
              });
            }
          });
        }
      }
      setState(() {
        if (tab != section) activePanel = 0;
        section = tab;
        view = reply;
        day = reply['day'] ?? day;
      });
    } catch (e) {
      if (mounted && seq == id) {
        setState(() {
          error = reason(e);
          if (widget.archive &&
              (args['action'] == 'hide' ||
                  e is ApiFailure && [401, 403, 423].contains(e.code))) {
            view = {};
          }
        });
      }
    } finally {
      if (mounted && seq == id) setState(() => busy = false);
    }
  }

  Future<void> open(Json line) async {
    if (busy) return;
    final String op = line['op'] ?? '', value = line['value'] ?? '';
    if (op == 'goals') {
      await load('progress');
      return;
    }
    if (op == 'sources') {
      if (widget.health) {
        final h = context.findAncestorStateOfType<_HealthState>();
        if (h != null && h.active) {
          h.tab = 'Activity';
          h.redraw();
          if (!windowsClient) await h.checkPermission();
        }
      } else {
        await context.findAncestorStateOfType<_DailyState>()?.sources();
      }
      return;
    }
    if (op == 'date') {
      if (widget.archive) {
        await load('moments', date: value);
      } else if (!widget.health) {
        final parent = context.findAncestorStateOfType<_DailyState>();
        parent?.momentsDay = value;
        parent?.select('Moments');
      }
      return;
    }
    if (op.isEmpty) {
      final String? app = line['app'];
      if (app == null) return;
      if ((line['id'] != null || app == 'health') &&
          [
            'cinema',
            'music',
            'projects',
            'learning',
            'hobbies',
            'finance',
            'health',
          ].contains(app)) {
        widget.api.libraryJump = {
          'app': app,
          'kind': line['kind'] ?? 'continue',
          'archive': app == 'health'
              ? day
              : app == 'projects' && line['kind'] == 'task'
              ? line['title']
              : line['archive'],
          if (line['taskId'] != null) 'taskId': line['taskId'],
          if (line['position'] != null) 'position': line['position'],
          'id': line['id'] ?? '',
          'title': line['title'],
        };
      }
      if (app == 'daily' && !widget.health) {
        if (line['source'] == 'routes' ||
            (line['title'] as String).startsWith('Route')) {
          await load('map', date: day);
          return;
        }
        final d = context.findAncestorStateOfType<_DailyState>();
        if (line['kind'] == 'focus') {
          d?.select('Mind');
          return;
        }
        if (d != null && widget.archive) {
          d.date = DateTime.tryParse(day) ?? d.date;
        }
        final row = d?.items
            .where(
              (x) =>
                  x['id'] == line['id'] &&
                  x['owned'] == true &&
                  [
                    'task',
                    'appointment',
                    'event',
                    'work',
                    'block',
                  ].contains(x['kind']),
            )
            .firstOrNull;
        if (d != null && row != null) {
          await d.editor(row['kind'], row: row);
          return;
        }
        context.findAncestorStateOfType<_DailyState>()?.select(
          (line['title'] as String).startsWith('Route') ? 'Places' : 'Planner',
        );
      } else if (app == 'health' && widget.health) {
        await load('');
      } else {
        context.findAncestorStateOfType<_SessionState>()?.launch(app);
      }
      return;
    }
    if (op == 'goal' ||
        op == 'design' ||
        op == 'memory' ||
        (op == 'challenge' && value.isNotEmpty)) {
      final args = await edit(line);
      if (mounted && args != null) await load(section, args: args);
    } else {
      await load(section, args: {'action': op, 'value': value});
    }
  }

  Future<Json?> edit(Json line) async {
    final String op = line['op'], value = line['value'] ?? '';
    final Json mem = view['memory'] ?? {};
    final args = <String, dynamic>{
      'action': op == 'design' ? 'experiment' : op,
      'goal': line['goal'] ?? summary['goal'] ?? 3,
      'metric': value,
      'threshold': line['threshold'] ?? (widget.health ? 1000 : 15),
      'days': op == 'design' ? 14 : 7,
    };
    if (op == 'design') {
      args['metric'] = line['metric'] ?? (widget.health ? 'steps' : 'focus');
      args['outcome'] = line['outcome'] ?? (widget.health ? 'sleep' : 'screen');
      args['text'] = line['text'] ?? '';
    }
    if (op == 'memory') {
      for (final k in ['Place', 'Country', 'Text', 'Photo']) {
        args[k.toLowerCase()] = mem[k] ?? '';
      }
    }
    Widget entry(
      String key,
      String label, {
      bool numeric = false,
      int lines = 1,
    }) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: TextFormField(
        initialValue: args[key]?.toString() ?? '',
        maxLines: lines,
        decoration: InputDecoration(labelText: label),
        keyboardType: numeric
            ? const TextInputType.numberWithOptions(decimal: true)
            : null,
        onChanged: (v) =>
            args[key] = numeric ? (num.tryParse(v) ?? 0) : v.trim(),
      ),
    );
    Widget menu(String key, String label) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: DropdownButtonFormField<String>(
        initialValue: args[key] as String?,
        decoration: InputDecoration(labelText: label),
        items: [
          for (final m in metrics) DropdownMenuItem(value: m, child: Text(m)),
        ],
        onChanged: (v) => args[key] = v,
      ),
    );
    final originalPhoto = op == 'memory' ? view['photoData'] as String? : null;
    final hadPhoto =
        mem['Attached'] == true || (originalPhoto?.isNotEmpty ?? false);
    String? preview = originalPhoto;
    String issue = '';
    bool preparing = false;
    return showDialog<Json>(
      context: context,
      builder: (dialog) => StatefulBuilder(
        builder: (ctx, draw) {
          Future<void> choosePhoto(bool camera) async {
            if (preparing) return;
            draw(() {
              preparing = true;
              issue = '';
            });
            try {
              final file = await pickFile(camera: camera);
              if (file == null || !mounted || !ctx.mounted) return;
              final jpeg = await prepareMealPhoto(file.bytes, maxSide: 960);
              if (!mounted || !ctx.mounted) return;
              if (jpeg.length > 1125000) {
                draw(
                  () => issue = 'Choose a smaller photo. This one is still too large after resizing.',
                );
                return;
              }
              draw(() {
                preview = base64Encode(jpeg);
                args['attachment'] = preview;
                args.remove('removeAttachment');
              });
            } catch (_) {
              if (ctx.mounted) {
                draw(
                  () => issue = 'Could not open this photo. Choose a JPEG or PNG and try again.',
                );
              }
            } finally {
              if (ctx.mounted) draw(() => preparing = false);
            }
          }

          final attached =
              (preview?.isNotEmpty ?? false) ||
              hadPhoto && args['removeAttachment'] != true;
          return AlertDialog(
            scrollable: true,
            title: Text(line['title']),
            content: SizedBox(
              width: 420,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (op == 'memory') ...[
                    entry('place', 'City or place'),
                    entry('country', 'Country'),
                    entry('text', 'Memory', lines: 3),
                    if (preview != null && preview!.isNotEmpty) ...[
                      gap(8),
                      _MemoryPhoto(preview!),
                    ],
                    if (preparing) ...[
                      gap(8),
                      const LinearProgressIndicator(),
                      gap(8),
                    ],
                    if (issue.isNotEmpty)
                      Text(
                        issue,
                        style: TextStyle(
                          color: Theme.of(ctx).colorScheme.error,
                        ),
                      ),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        FilledButton.tonalIcon(
                          onPressed: preparing
                              ? null
                              : () => choosePhoto(false),
                          icon: const Icon(Icons.add_photo_alternate_outlined),
                          label: Text(
                            attached ? 'Replace photo' : 'Attach photo',
                          ),
                        ),
                        if (nativeSupports(NativeService.camera))
                          IconButton(
                            tooltip: 'Take a photo',
                            onPressed: preparing
                                ? null
                                : () => choosePhoto(true),
                            icon: const Icon(Icons.photo_camera_outlined),
                          ),
                        if (attached)
                          IconButton(
                            tooltip: 'Remove attached photo',
                            onPressed: preparing
                                ? null
                                : () => draw(() {
                                    preview = null;
                                    args.remove('attachment');
                                    if (hadPhoto) {
                                      args['removeAttachment'] = true;
                                    }
                                    issue = '';
                                  }),
                            icon: const Icon(Icons.delete_outline_rounded),
                          ),
                        if (args['removeAttachment'] == true)
                          TextButton(
                            onPressed: preparing
                                ? null
                                : () => draw(() {
                                    args.remove('removeAttachment');
                                    preview = originalPhoto;
                                  }),
                            child: const Text('Undo removal'),
                          ),
                      ],
                    ),
                    gap(6),
                    Text(
                      args['removeAttachment'] == true
                          ? 'The photo will be removed when you save.'
                          : 'One private photo per day. Camera metadata is removed.',
                      style: Theme.of(ctx).textTheme.bodySmall,
                    ),
                    gap(8),
                    entry('photo', 'HTTPS photo link (optional)'),
                  ] else if (op == 'goal')
                    entry('goal', 'Active days per week', numeric: true)
                  else ...[
                    if (op == 'design') ...[
                      entry('text', 'Your question'),
                      menu('metric', 'Compare days by'),
                      menu('outcome', 'Measure'),
                    ],
                    entry('threshold', 'Threshold', numeric: true),
                    entry('days', 'Duration in days (7–42)', numeric: true),
                    if (op == 'challenge')
                      entry('goal', 'Target days (1–7)', numeric: true),
                  ],
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: preparing ? null : () => Navigator.pop(ctx, args),
                child: const Text('Save'),
              ),
            ],
          );
        },
      ),
    );
  }

  Widget bars(List series) {
    final high = series.fold<double>(1, (a, b) => math.max(a, number(b)));
    return Padding(
      padding: const EdgeInsets.only(top: 9),
      child: SizedBox(
        height: 40,
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            for (final n in series)
              Expanded(
                child: Tooltip(
                  message: number(n) < 0 ? 'No reading' : '$n',
                  child: TweenAnimationBuilder<double>(
                    tween: Tween(
                      begin: 0,
                      end: number(n) < 0
                          ? 2
                          : math.max(4, number(n) * 40 / high),
                    ),
                    duration: Duration(milliseconds: motion ? 380 : 0),
                    builder: (_, h, _) => Container(
                      margin: const EdgeInsets.symmetric(horizontal: 1.2),
                      height: h,
                      decoration: BoxDecoration(
                        color: number(n) < 0 ? Colors.white24 : accent,
                        borderRadius: BorderRadius.circular(5),
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget lineView(Json r, {ValueChanged<Json>? activate}) {
    final action = r['op'] != null || r['app'] != null;
    final tierColor = switch (r['tier']) {
      'Rare' => const Color(0xff9ad5ff),
      'Epic' => const Color(0xffc7a4ff),
      'Legendary' => const Color(0xffffcf7a),
      _ => accent,
    };
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: action && !busy
            ? () {
                if (activate != null) {
                  activate(r);
                } else {
                  unawaited(open(r));
                }
              }
            : null,
        borderRadius: BorderRadius.circular(16),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 6),
          child: Row(
            children: [
              if (r['tier'] != null || r['app'] != null) ...[
                DecoratedBox(
                  decoration: BoxDecoration(
                    color: tierColor.withValues(alpha: .1),
                    shape: BoxShape.circle,
                  ),
                  child: Padding(
                    padding: const EdgeInsets.all(9),
                    child: Icon(
                      r['tier'] != null
                          ? Icons.workspace_premium_rounded
                          : switch (r['app']) {
                              'music' => Icons.headphones,
                              'health' => Icons.favorite_outline_rounded,
                              'learning' => Icons.school_outlined,
                              'cinema' => Icons.movie_outlined,
                              'projects' => Icons.task_alt_rounded,
                              'finance' => Icons.receipt_outlined,
                              'hobbies' => Icons.sports_esports_outlined,
                              _ => Icons.timeline,
                            },
                      size: 19,
                      color: tierColor,
                    ),
                  ),
                ),
                const SizedBox(width: 10),
              ],
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      r['title'] ?? '',
                      style: const TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                        color: Colors.white,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Text(
                      r['text'] ?? '',
                      style: const TextStyle(
                        color: Color(0xffb6c7d9),
                        fontSize: 12.5,
                        height: 1.35,
                      ),
                    ),
                    if (r['record'] == true)
                      Text(
                        'Personal best today',
                        style: TextStyle(color: accent),
                      ),
                    if (r['progress'] != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 9),
                        child: LinearProgressIndicator(
                          value: number(r['progress']),
                          borderRadius: BorderRadius.circular(9),
                          color: tierColor,
                          backgroundColor: Colors.white10,
                        ),
                      ),
                    if ((r['bars'] as List?)?.isNotEmpty == true)
                      bars(r['bars']),
                  ],
                ),
              ),
              if (action) Icon(Icons.chevron_right, size: 18, color: accent),
            ],
          ),
        ),
      ),
    );
  }

  Widget group(Json panel, bool expanded, {ValueChanged<Json>? activate}) {
    final key = (panel['title'] ?? '').toString();
    return Container(
      margin: const EdgeInsets.only(top: 10),
      decoration: BoxDecoration(
        color: Colors.black.withValues(alpha: .17),
        borderRadius: BorderRadius.circular(16),
      ),
      child: ExpansionTile(
        key: ValueKey(section + day + key),
        initiallyExpanded: expanded,
        shape: const Border(),
        collapsedShape: const Border(),
        iconColor: accent,
        collapsedIconColor: accent,
        tilePadding: const EdgeInsets.symmetric(horizontal: 14),
        childrenPadding: const EdgeInsets.fromLTRB(12, 0, 12, 14),
        expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
        title: Text(
          key,
          style: const TextStyle(
            fontSize: 15,
            fontWeight: FontWeight.w700,
            color: Colors.white,
          ),
        ),
        children: [
          if (panel['note'] != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: Text(
                panel['note'],
                style: const TextStyle(color: Color(0xffb8cbd9), fontSize: 13),
              ),
            ),
          for (final r in rows(panel['rows'])) lineView(r, activate: activate),
        ],
      ),
    );
  }

  Color inkFor(String label) {
    final name = label.toLowerCase();
    if (name.contains('sleep') ||
        name.contains('recovery') ||
        name.contains('badge')) {
      return const Color(0xffc7b1ff);
    }
    if (name.contains('water') ||
        name.contains('hydration') ||
        name.contains('focus') ||
        name.contains('experiment')) {
      return const Color(0xff8ed7ff);
    }
    if (name.contains('xp') ||
        name.contains('record') ||
        name.contains('streak') ||
        name.contains('challenge')) {
      return const Color(0xffffcb85);
    }
    return accent;
  }

  IconData symbol(String s) {
    final name = s.toLowerCase();
    if (name.contains('record')) return Icons.leaderboard_rounded;
    if (name.contains('challenge')) return Icons.flag_rounded;
    if (name.contains('skill')) return Icons.insights_rounded;
    if (name.contains('experiment')) return Icons.science_outlined;
    if (name.contains('season')) return Icons.auto_awesome_rounded;
    if (name.contains('together')) return Icons.groups_rounded;
    if (name.contains('expedition')) return Icons.explore_outlined;
    if (name.contains('badge')) return Icons.workspace_premium_outlined;
    if (name.contains('pace')) return Icons.tune_rounded;
    if (name.contains('profile')) return Icons.person_rounded;
    if (name.contains('review')) return Icons.calendar_view_week_rounded;
    return Icons.stacked_line_chart_rounded;
  }

  int activePanel = 0;
  Widget deck(List<Json> panels) {
    if (panels.isEmpty) return const SizedBox.shrink();
    final i = activePanel >= panels.length ? 0 : activePanel;
    final panel = panels[i];
    final String name = panel['title'] ?? 'Your progress';
    final ink = inkFor(name);
    final lines = rows(panel['rows']);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        gap(15),
        if (panels.length > 1)
          DropdownButtonFormField<int>(
            key: ValueKey((section, i, name)),
            initialValue: i,
            isExpanded: true,
            decoration: InputDecoration(
              filled: true,
              fillColor: Colors.black12,
              enabledBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(16),
                borderSide: BorderSide(color: ink.withValues(alpha: .24)),
              ),
              contentPadding: const EdgeInsets.symmetric(
                vertical: 10,
                horizontal: 13,
              ),
            ),
            dropdownColor: const Color(0xff142434),
            iconEnabledColor: ink,
            items: [
              for (final (j, p) in panels.indexed)
                DropdownMenuItem(
                  value: j,
                  child: Row(
                    children: [
                      Icon(
                        symbol(p['title']),
                        size: 19,
                        color: inkFor(p['title']),
                      ),
                      gapX(11),
                      Expanded(
                        child: Text(
                          p['title'],
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            color: Colors.white,
                            fontWeight: FontWeight.bold,
                            fontSize: 15,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
            ],
            onChanged: busy
                ? null
                : (j) => setState(() => activePanel = j ?? 0),
          )
        else
          Row(
            children: [
              Icon(symbol(name), color: ink),
              gapX(10),
              Expanded(
                child: Text(
                  name,
                  style: TextStyle(
                    color: ink,
                    fontSize: 17,
                    fontWeight: FontWeight.bold,
                  ),
                ),
              ),
            ],
          ),
        if ((panel['note'] ?? '').toString().isNotEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 12),
            child: Text(
              panel['note'],
              style: const TextStyle(
                color: Color(0xffb8cbd9),
                fontSize: 13,
                height: 1.4,
              ),
            ),
          ),
        if (section == 'lab' && !lines.any((v) => v['op'] == 'experiment')) ...[
          const Text(
            'Start with a question',
            style: TextStyle(color: Colors.white, fontWeight: FontWeight.bold),
          ),
          gap(8),
          for (final (label, metric, outcome, threshold)
              in widget.health
                  ? [
                      ('Do walks change my sleep?', 'steps', 'sleep', 5000),
                      (
                        'How do I feel after meditation?',
                        'meditation',
                        'mood',
                        5,
                      ),
                    ]
                  : [
                      (
                        'Do focus blocks reduce screen time?',
                        'focus',
                        'screen',
                        30,
                      ),
                      (
                        'Does less switching help me finish tasks?',
                        'switches',
                        'completed',
                        20,
                      ),
                    ])
            Padding(
              padding: const EdgeInsets.only(bottom: 7),
              child: OutlinedButton.icon(
                style: OutlinedButton.styleFrom(
                  foregroundColor: ink,
                  alignment: Alignment.centerLeft,
                ),
                icon: const Icon(Icons.add, size: 18),
                label: Text(label),
                onPressed: busy
                    ? null
                    : () => open({
                        'op': 'design',
                        'title': 'Plan experiment',
                        'text': label,
                        'metric': metric,
                        'outcome': outcome,
                        'threshold': threshold,
                      }),
              ),
            ),
          gap(8),
        ],
        AnimatedSwitcher(
          duration: Duration(milliseconds: motion ? 210 : 0),
          child: PaneCards(
            key: ValueKey((section, i)),
            minimum: 240,
            limit: 3,
            children: [
              for (final r in lines)
                Container(
                  margin: const EdgeInsets.only(bottom: 7),
                  padding: const EdgeInsets.symmetric(horizontal: 8),
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      colors: [
                        (r['record'] == true
                                ? const Color(0xffffbd6c)
                                : inkFor(r['title']))
                            .withValues(alpha: .10),
                        Colors.black.withValues(alpha: .14),
                      ],
                    ),
                    borderRadius: BorderRadius.circular(16),
                    border: Border.all(
                      color: Colors.white.withValues(alpha: .045),
                    ),
                  ),
                  child: lineView(r),
                ),
            ],
          ),
        ),
      ],
    );
  }

  Future<void> openExperiments() async {
    final h = context.findAncestorStateOfType<_HealthState>();
    final d = context.findAncestorStateOfType<_DailyState>();
    Json? grant() => widget.health
        ? (h != null && h.active ? h.grant : null)
        : (d != null && d.active ? d.room.grant : null);
    final member = grant()?['member'];
    if (member is! String || member.isEmpty) return;
    bool unlocked() {
      if (!mounted) return false;
      final g = grant();
      return g != null &&
          g['member'] == member &&
          g['locked'] != true &&
          (DateTime.tryParse(g['expiresAt'] ?? '')?.isAfter(DateTime.now()) ??
              false);
    }

    await Navigator.of(context).push<void>(
      MaterialPageRoute(
        builder: (_) => _TrialStudio(
          widget.api,
          widget.zone,
          widget.health,
          member,
          unlocked,
        ),
      ),
    );
    if (mounted) await load('');
  }

  Widget progressMenu(List<Json> panels) {
    void choose(String target, {String? title}) {
      if (target == 'lab') {
        unawaited(openExperiments());
        return;
      }
      final index = panels.indexWhere((p) => p['title'] == title);
      if (section == target && index >= 0) {
        setState(() => activePanel = index);
        return;
      }
      unawaited(
        load(target).then((_) {
          if (mounted && section == target && title != null) {
            final next = rows(view['panels'])
                .indexWhere((p) => p['title'] == title);
            if (next >= 0) setState(() => activePanel = next);
          }
        }),
      );
    }

    final items = [
      ('Goals', 'progress', Icons.track_changes_rounded, null),
      ('Weekly', 'recap', Icons.calendar_view_week_rounded, null),
      ('Records', 'recap', Icons.emoji_events_outlined, 'Personal records'),
      ('Experiments', 'lab', Icons.science_outlined, null),
      ('Profile', 'profile', Icons.badge_outlined, null),
      ('Data quality', 'quality', Icons.fact_check_outlined, null),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (section.isEmpty) ...[
          Row(
            children: [
              for (final (title, value, icon) in [
                ('Today', "+${summary['earned'] ?? 0}", Icons.bolt_rounded),
                (
                  'Month',
                  "${summary['month'] ?? 0}",
                  Icons.calendar_month_rounded,
                ),
                (
                  'To level up',
                  "${500 - number(summary['xp']).toInt() % 500}",
                  Icons.rocket_launch_rounded,
                ),
              ])
                Expanded(
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 9,
                      vertical: 12,
                    ),
                    margin: const EdgeInsetsDirectional.only(end: 5),
                    decoration: BoxDecoration(
                      color: Colors.white.withValues(alpha: .055),
                      borderRadius: BorderRadius.circular(13),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(icon, size: 18, color: accent),
                        gap(7),
                        Text(
                          '$value XP',
                          style: const TextStyle(
                            color: Colors.white,
                            fontWeight: FontWeight.bold,
                            fontSize: 14,
                          ),
                        ),
                        Text(
                          title,
                          style: const TextStyle(
                            color: Colors.white60,
                            fontSize: 11,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
            ],
          ),
          gap(12),
          if (rows(summary['missions']).any((m) => m['earned'] != true))
            habit(
              rows(summary['missions']).firstWhere((m) => m['earned'] != true),
            ),
          gap(8),
        ],
        LayoutBuilder(
          builder: (_, c) {
            final n = c.maxWidth > 590
                ? 3
                : c.maxWidth > 226
                ? 2
                : 1;
            return Wrap(
              spacing: 8,
              runSpacing: 7,
              children: [
                for (final (name, tab, icon, panel) in items)
                  SizedBox(
                    width: (c.maxWidth - 8 * (n - 1)) / n,
                    child: Builder(
                      builder: (_) {
                        final record =
                            panels.elementAtOrNull(activePanel)?['title'] ==
                            'Personal records';
                        final chosen =
                            tab == section &&
                            (tab != 'recap' || (panel != null) == record);
                        return TextButton(
                          style: TextButton.styleFrom(
                            alignment: AlignmentDirectional.centerStart,
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 13,
                            ),
                            foregroundColor: chosen
                                ? const Color(0xff102132)
                                : Colors.white,
                            disabledForegroundColor: Colors.white60,
                            backgroundColor: chosen
                                ? accent
                                : Colors.white.withValues(alpha: .055),
                            shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(13),
                            ),
                          ),
                          onPressed: busy
                              ? null
                              : () {
                                  if (chosen) {
                                    unawaited(load(''));
                                  } else {
                                    choose(tab, title: panel);
                                  }
                                },
                          child: Row(
                            children: [
                              Icon(icon, size: 17),
                              gapX(8),
                              Expanded(
                                child: Text(
                                  name,
                                  style: const TextStyle(
                                    fontSize: 13,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        );
                      },
                    ),
                  ),
              ],
            );
          },
        ),
      ],
    );
  }

  Widget habit(Json m) {
    final earned = m['earned'] == true;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        children: [
          AnimatedSwitcher(
            duration: Duration(milliseconds: motion ? 240 : 0),
            child: Icon(
              earned ? Icons.check_circle_rounded : Icons.circle_outlined,
              key: ValueKey(earned),
              color: earned ? accent : Colors.white38,
              size: 18,
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              m['title'],
              style: const TextStyle(color: Colors.white, fontSize: 13),
            ),
          ),
          Text(
            '+${m['xp']} XP',
            style: TextStyle(
              color: earned ? accent : Colors.white54,
              fontSize: 12,
            ),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    if (widget.archive) return _MomentStudio(this);
    if (summary.isEmpty) {
      return error.isEmpty
          ? const SizedBox.shrink()
          : TextButton(
              onPressed: () => load(''),
              child: const Text('Retry progress'),
            );
    }
    final int xp = summary['xp'];
    final panels = (view['panels'] as List? ?? const []).cast<Json>();
    final int minutes = summary['minutes'] ?? 0;

    return Container(
      key: notices,
      margin: const EdgeInsets.symmetric(vertical: 8),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(24),
        border: Border.all(color: accent.withValues(alpha: .24)),
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Color.alphaBlend(
              accent.withValues(alpha: .20),
              const Color(0xff112031),
            ),
            const Color(0xff142436),
            const Color(0xff171e31),
          ],
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              SizedBox.square(
                dimension: 60,
                child: Stack(
                  alignment: Alignment.center,
                  children: [
                    Positioned.fill(
                      child: TweenAnimationBuilder<double>(
                        tween: Tween(begin: 0, end: xp % 500 / 500),
                        duration: Duration(milliseconds: motion ? 540 : 0),
                        curve: Curves.easeOutCubic,
                        builder: (_, v, _) => CircularProgressIndicator(
                          value: v,
                          color: accent,
                          backgroundColor: Colors.white12,
                          strokeWidth: 4,
                          strokeCap: StrokeCap.round,
                        ),
                      ),
                    ),
                    Text(
                      '${xp ~/ 500 + 1}',
                      style: TextStyle(
                        fontSize: 20,
                        fontWeight: FontWeight.w800,
                        color: accent,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      widget.health
                          ? 'HEALTH  ·  LEVEL ${xp ~/ 500 + 1}'
                          : 'DAILY  ·  LEVEL ${xp ~/ 500 + 1}',
                      style: TextStyle(
                        letterSpacing: 1.2,
                        fontSize: 11,
                        fontWeight: FontWeight.bold,
                        color: accent,
                      ),
                    ),
                    TweenAnimationBuilder<double>(
                      tween: Tween(begin: xp.toDouble(), end: xp.toDouble()),
                      duration: Duration(milliseconds: motion ? 440 : 0),
                      builder: (_, v, _) => Text(
                        '${NumberFormat.decimalPattern().format(v.round())} XP',
                        style: const TextStyle(
                          fontSize: 21,
                          color: Colors.white,
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ),
                    Text(
                      '${summary['active']}/${summary['goal']} days · ${summary['streak']} week streak',
                      style: const TextStyle(
                        fontSize: 12,
                        color: Colors.white70,
                      ),
                    ),
                  ],
                ),
              ),
              IconButton(
                tooltip: section.isEmpty
                    ? 'Show progress'
                    : 'Collapse progress',
                onPressed: busy
                    ? null
                    : () => load(section.isEmpty ? 'progress' : ''),
                icon: Icon(
                  section.isEmpty
                      ? Icons.emoji_events_outlined
                      : Icons.close_rounded,
                  color: accent,
                ),
              ),
            ],
          ),
          if (gain > 0 && major)
            TweenAnimationBuilder<double>(
              key: ValueKey(xp),
              tween: Tween(begin: 0, end: 1),
              duration: const Duration(milliseconds: 1600),
              builder: (ctx, v, child) => CustomPaint(
                foregroundPainter: _LifeCelebration(v, accent),
                child: child,
              ),
              child: Container(
                padding: const EdgeInsets.all(14),
                margin: const EdgeInsets.only(top: 10),
                decoration: BoxDecoration(
                  color: const Color(0xff0b141e),
                  borderRadius: BorderRadius.circular(20),
                  border: Border.all(color: accent.withValues(alpha: .42)),
                ),
                child: Row(
                  children: [
                    Icon(
                      Icons.workspace_premium_rounded,
                      size: 44,
                      color: accent,
                    ),
                    const SizedBox(width: 14),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            "Level ${xp ~/ 500 + 1} unlocked · +$gain XP",
                            style: TextStyle(
                              color: accent,
                              fontWeight: FontWeight.bold,
                            ),
                          ),
                          Text(
                            summary['reward'] != null
                                ? "${summary['reward']} frame available in Goals"
                                : summary['hint'],
                            style: const TextStyle(color: Colors.white70),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            )
          else if (gain > 0)
            TweenAnimationBuilder<double>(
              tween: Tween(begin: .88, end: 1),
              duration: const Duration(milliseconds: 400),
              curve: Curves.easeOutBack,
              builder: (_, v, child) => Transform.scale(scale: v, child: child),
              child: Container(
                margin: const EdgeInsets.only(top: 10),
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: accent.withValues(alpha: .15),
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Text(
                  'Well done · +$gain XP',
                  style: TextStyle(color: accent, fontWeight: FontWeight.bold),
                ),
              ),
            ),
          const SizedBox(height: 13),
          if (summary['run'] is Map ||
              (summary['goalsToday'] as Map?)?.isNotEmpty == true)
            _TrialSummary(summary: summary, open: openExperiments),
          progressMenu(panels),
          if (busy)
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: LinearProgressIndicator(color: accent, minHeight: 2),
            ),
          if (error.isNotEmpty)
            Text(error, style: const TextStyle(color: Color(0xffffadab))),
          if (section == 'quality' && widget.unsent > 0)
            TextButton.icon(
              icon: const Icon(Icons.sync),
              onPressed: widget.sync,
              label: Text('Sync ${widget.unsent} pending changes'),
            ),
          if (section == 'quality' && widget.permission == 'denied')
            TextButton.icon(
              icon: const Icon(Icons.health_and_safety_outlined),
              onPressed: () => open({'op': 'sources'}),
              label: const Text('Step access is off · Review permissions'),
            ),
          if (section == 'progress') ...[
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 12),
              child: Text(
                summary['hint'],
                style: TextStyle(color: accent, fontSize: 13),
              ),
            ),
            PaneCards(
              minimum: 265,
              children: [
                for (final m in (summary['missions'] as List).cast<Json>())
                  habit(m),
              ],
            ),
            if (!widget.health && minutes >= 5) ...[
              const SizedBox(height: 12),
              Text(
                '$minutes min free${(summary['next'] ?? '') != '' ? ' before ${summary['next']}' : ''}',
                style: TextStyle(color: accent),
              ),
              Wrap(
                children: [
                  for (final item in rows(summary['picks']))
                    TextButton(
                      onPressed: () => open(item),
                      child: Text("${item['title']} · ${item['text']}"),
                    ),
                  for (final link in {
                    'learning': 'Review cards · 5 min',
                    'health': 'Walk · 5 min',
                    if (minutes >= 20) 'dailyFocus': 'Focus · 20 min',
                  }.entries)
                    TextButton(
                      onPressed: () {
                        if (link.key == 'dailyFocus') {
                          context
                              .findAncestorStateOfType<_DailyState>()
                              ?.select('Mind');
                        } else {
                          context
                              .findAncestorStateOfType<_SessionState>()
                              ?.launch(link.key);
                        }
                      },
                      child: Text(link.value, style: TextStyle(color: accent)),
                    ),
                ],
              ),
            ],
          ],
          if (section.isNotEmpty) deck(panels),
        ],
      ),
    );
  }
}

class _MomentMap extends StatefulWidget {
  const _MomentMap(this.points, {super.key, this.height = 215});
  final double height;
  final List<Json> points;
  @override
  State<_MomentMap> createState() => _MomentMapState();
}

class _MomentMapState extends State<_MomentMap> {
  Timer? timer;
  late int cursor = widget.points.length - 1;
  bool streets = false;
  @override
  void initState() {
    super.initState();
    _streetPreference();
  }

  Future<void> _streetPreference() async {
    final owner = context.findAncestorStateOfType<_DailyState>()?.owner;
    if (owner == null) return;
    try {
      final saved = await LedgerApi.storage.read(key: 'daily.streets/$owner');
      if (mounted) setState(() => streets = saved == 'on');
    } catch (_) {
      return;
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  void toggle() {
    if (timer != null) {
      timer?.cancel();
      setState(() => timer = null);
      return;
    }
    setState(() => cursor = 0);
    timer = Timer.periodic(const Duration(milliseconds: 110), (t) {
      if (!mounted) {
        t.cancel();
        return;
      }
      setState(() {
        cursor = math.min(
          widget.points.length - 1,
          cursor + math.max(1, widget.points.length ~/ 160),
        );
        if (cursor == widget.points.length - 1) {
          t.cancel();
          timer = null;
        }
      });
    });
  }

  @override
  Widget build(BuildContext context) {
    final max = widget.points.length - 1;
    return Column(
      children: [
        ClipRRect(
          borderRadius: BorderRadius.circular(14),
          child: SizedBox(
            height: widget.height,
            child: InteractiveViewer(
              maxScale: 10,
              child: _TrailMap(
                points: widget.points,
                index: cursor,
                heat: false,
                streets: streets,
              ),
            ),
          ),
        ),
        if (streets)
          const Text(
            '© OpenStreetMap contributors',
            style: TextStyle(color: Colors.white70, fontSize: 11),
          ),
        Row(
          children: [
            IconButton(
              tooltip: streets ? 'Hide streets' : 'Show streets',
              icon: Icon(
                streets ? Icons.map : Icons.map_outlined,
                color: Colors.white,
              ),
              onPressed: () async {
                if (!streets &&
                    !await confirm(
                      context,
                      'Show streets?',
                      'Loading map tiles shares the approximate area with OpenStreetMap. Your route stays in LifeOS.',
                      proceed: 'Show streets',
                    )) {
                  return;
                }
                if (mounted) setState(() => streets = !streets);
              },
            ),
            IconButton(
              tooltip: timer == null ? 'Replay route' : 'Pause',
              onPressed: max > 0 ? toggle : null,
              icon: Icon(
                timer == null ? Icons.play_arrow_rounded : Icons.pause,
                color: Colors.white,
              ),
            ),
            Expanded(
              child: Slider(
                value: cursor.toDouble(),
                max: math.max(1, max).toDouble(),
                onChanged: max == 0
                    ? null
                    : (v) => setState(() => cursor = v.round()),
              ),
            ),
            Text(
              _dyClock(widget.points[cursor]['at']),
              style: const TextStyle(color: Colors.white),
            ),
          ],
        ),
      ],
    );
  }
}

class _LifeCelebration extends CustomPainter {
  const _LifeCelebration(this.phase, this.tint);
  final double phase;
  final Color tint;
  @override
  void paint(Canvas canvas, Size size) {
    if (phase >= 1) return;
    final brush = Paint();
    canvas.save();
    canvas.clipRect(Offset.zero & size);
    for (int i = 0; i < 20; i++) {
      final t = ((phase - i % 4 * .04) / .8).clamp(0.0, 1.0);
      if (t <= 0 || t >= 1) continue;
      final angle = math.pi * 2 * i / 20;
      final center =
          Offset(36, size.height / 2 + 5) +
          Offset.fromDirection(angle, 21 + Curves.easeOut.transform(t) * 37);
      brush.color = (i.isEven ? tint : const Color(0xffffcc71)).withValues(
        alpha: 1 - t,
      );
      canvas.drawCircle(center, 1.6 + (i % 3) / 2, brush);
    }
    canvas.restore();
  }

  @override
  bool shouldRepaint(_LifeCelebration old) =>
      old.phase != phase || old.tint != tint;
}

// Private journal. Only the selected view is kept, inside the Daily PIN gate.
// No article titles, route points or timeline rows go in section preferences.
class _MomentStudio extends StatefulWidget {
  const _MomentStudio(this.host);
  final _LifeProgressState host;
  @override
  State<_MomentStudio> createState() => _MomentStudioState();
}

class _MomentStudioState extends State<_MomentStudio> {
  _LifeProgressState get h => widget.host;
  Json get data => h.view;
  DateTime get today =>
      DateTime.tryParse(data['today'] ?? '') ?? DateTime.now();
  DateTime get date => DateTime.tryParse(h.day) ?? today;
  String mode = 'Day', part = 'All', selectedMetric = '';
  bool filters = false;
  final list = ScrollController(), side = ScrollController();
  static const aqua = Color(0xff84e6d5),
      white = Colors.white,
      mutedInk = Color(0xffacbfce);
  static const modes = {
    'Day': Icons.view_timeline_outlined,
    'Map': Icons.route_outlined,
    'Month': Icons.calendar_month_outlined,
    'Wrapped': Icons.auto_awesome_outlined,
  };
  static const inks = {
    'music': Color(0xffdda8ff),
    'health': Color(0xffb3efa1),
    'learning': Color(0xff9bceff),
    'hobbies': Color(0xffffd294),
    'finance': Color(0xff78d8bb),
    'cinema': Color(0xffffad9f),
    'projects': Color(0xffbcb4fe),
    'routes': Color(0xff78dded),
  };
  Color get tone => switch (mode) {
    'Wrapped' => const Color(0xffffcc95),
    'Month' => const Color(0xffadbeff),
    'Map' => const Color(0xff89d6ff),
    _ => aqua,
  };
  String get endpoint => switch (mode) {
    'Wrapped' || 'Month' => 'wrapped',
    'Map' => 'map',
    _ => 'moments',
  };
  String source(Json row) => row['source'] ?? row['app'] ?? 'daily';
  String title(String id) =>
      id == 'routes' ? 'Places' : _appLabels[id] ?? 'Daily';
  Color tint(String key) => inks[key] ?? aqua;
  TextStyle type(
    double size, {
    Color ink = white,
    FontWeight weight = FontWeight.w600,
    double spacing = 0,
  }) => TextStyle(
    color: ink,
    fontSize: size,
    fontWeight: weight,
    letterSpacing: spacing,
    height: 1.3,
  );
  Widget caption(String s) => Text(
    s,
    style: type(12.5, ink: mutedInk, weight: FontWeight.w400),
  );
  Widget eyebrow(String s) => Text(
    s.toUpperCase(),
    style: type(10.5, ink: tone, spacing: 1.6, weight: FontWeight.w800),
  );
  Widget box(Widget child, {Color? color, double pad = 17}) => Container(
    decoration: BoxDecoration(
      color: color ?? const Color(0xff142330),
      border: Border.all(color: Colors.white.withValues(alpha: .065)),
      borderRadius: BorderRadius.circular(22),
    ),
    padding: EdgeInsets.all(pad),
    child: Material(type: MaterialType.transparency, child: child),
  );
  Widget label(String name, {Widget? action}) => Row(
    children: [
      Expanded(
        child: Text(name, style: type(18, weight: FontWeight.w700)),
      ),
      ?action,
    ],
  );
  Widget tap(
    String name,
    IconData icon,
    VoidCallback? press, {
    bool active = false,
  }) => TextButton.icon(
    onPressed: h.busy ? null : press,
    style: TextButton.styleFrom(
      foregroundColor: active ? const Color(0xff102333) : white,
      disabledForegroundColor: Colors.white38,
      backgroundColor: active ? tone : Colors.white.withValues(alpha: .06),
      padding: const EdgeInsets.symmetric(horizontal: 15, vertical: 12),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(15)),
    ),
    icon: Icon(icon, size: 17),
    label: Text(name),
  );
  void resetScroll() {
    if (list.hasClients) list.jumpTo(0);
    if (side.hasClients) side.jumpTo(0);
  }

  Future<void> visit(String name, [DateTime? target]) async {
    if (h.busy) return;
    final at = target ?? date;
    final safe = at.isAfter(today) ? today : at;
    if (safe.year < 1900) return;
    if (h.motion &&
        !windowsClient &&
        (h.widget.api.preferences.value['haptics'] ?? 'off') != 'off') {
      unawaited(HapticFeedback.selectionClick());
    }
    final before = mode;
    final old = h.day;
    setState(() {
      mode = name;
      part = 'All';
      selectedMetric = '';
    });
    resetScroll();
    final key = _healthDate(safe);
    if (h.section == endpoint &&
        key == h.day &&
        data.isNotEmpty &&
        h.error.isEmpty) {
      return;
    }
    await h.load(endpoint, date: key);
    if (mounted && h.error.isNotEmpty && h.day == old) {
      setState(() => mode = before);
    }
  }

  void shift(int step) {
    final next = switch (mode) {
      'Month' => DateTime(date.year, date.month + step, 1),
      'Wrapped' => DateTime(date.year + step, 1, 1),
      _ => DateTime(date.year, date.month, date.day + step),
    };
    if (next.year >= 1900 && !next.isAfter(today)) unawaited(visit(mode, next));
  }

  bool get last => switch (mode) {
    'Month' => date.year == today.year && date.month == today.month,
    'Wrapped' => date.year == today.year,
    _ => _healthDate(date) == _healthDate(today),
  };
  String get range => switch (mode) {
    'Wrapped' => "${date.year} Wrapped",
    'Month' => DateFormat.yMMMM().format(date),
    _ => DateFormat.yMMMMd().format(date),
  };
  Future<void> selectDate() async {
    final picked = await showDatePicker(
      context: context,
      firstDate: DateTime(1900),
      initialDate: date,
      lastDate: today,
      helpText: 'Revisit a day',
    );
    if (mounted && picked != null) await visit('Day', picked);
  }

  @override
  void dispose() {
    list.dispose();
    side.dispose();
    super.dispose();
  }

  bool preparing = false;
  Widget storyPicker() => box(
    Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        eyebrow('Watch your story'),
        gap(10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final period in ['Day', 'Week', 'Month', 'Past 365 days'])
              tap(
                period,
                Icons.play_arrow_rounded,
                preparing ? null : () => showStory(period),
              ),
          ],
        ),
        if (preparing) ...[gap(10), const LinearProgressIndicator()],
      ],
    ),
  );

  Future<void> showStory(String period) async {
    if (preparing || h.busy) return;
    final finish = period == 'Past 365 days'
        ? today
        : await showDatePicker(
            context: context,
            initialDate: date,
            firstDate: DateTime(1900),
            lastDate: today,
            helpText: period == 'Day'
                ? 'Choose a day'
                : 'Choose a day in the ${period.toLowerCase()}',
          );
    if (finish == null || !mounted) return;
    final start = switch (period) {
      'Past 365 days' => _dyDay(finish, -364),
      'Week' => _dyDay(finish, 1 - finish.weekday),
      'Month' => DateTime(finish.year, finish.month),
      _ => finish,
    };
    final last = switch (period) {
      'Week' => _dyDay(start, 6),
      'Month' => DateTime(start.year, start.month + 1, 0),
      _ => finish,
    };
    final end = last.isAfter(today) ? today : last;
    final count =
        DateTime.utc(
          end.year,
          end.month,
          end.day,
        ).difference(DateTime.utc(start.year, start.month, start.day)).inDays +
        1;
    setState(() => preparing = true);
    try {
      final payload = await h.widget.api.post('v1/daily/life-progress', {
        'zone': h.widget.zone,
        'day': _healthDate(end),
        'tab': 'wrapped',
        'value': 'story',
        'days': count,
      });
      if (!mounted ||
          !h.mounted ||
          data.isEmpty ||
          WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
        return;
      }
      final slides = rows(payload['slides']);
      if (slides.isEmpty) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('No moments recorded for that period.')),
        );
        return;
      }
      final title = count == 1
          ? DateFormat.yMMMd().format(start)
          : '${DateFormat.yMMMd().format(start)} – ${DateFormat.yMMMd().format(end)}';
      await showDialog<void>(
        context: context,
        builder: (ctx) => Dialog.fullscreen(
          child: _StoryPlayer(
            api: h.widget.api,
            slides: slides,
            title: title,
            active: () => mounted && h.mounted && data.isNotEmpty,
          ),
        ),
      );
    } on Object catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(reason(e))));
      }
    } finally {
      if (mounted) setState(() => preparing = false);
    }
  }

  Widget header() => ClipRRect(
    borderRadius: BorderRadius.circular(26),
    child: DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Color.alphaBlend(
              tone.withValues(alpha: .18),
              const Color(0xff102333),
            ),
            const Color(0xff112332),
            const Color(0xff1a243d),
          ],
        ),
      ),
      child: CustomPaint(
        painter: _MomentLight(tone, date.day),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 17, 20, 20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Icon(Icons.lock_outline, size: 14, color: tone),
                  gapX(7),
                  Expanded(child: eyebrow('Private · Moments')),
                  if (mode == 'Day')
                    IconButton(
                      tooltip: 'Write memory',
                      icon: const Icon(Icons.edit_note_rounded, color: white),
                      onPressed: h.busy
                          ? null
                          : () => h.open({
                              'op': 'memory',
                              'title': 'Save a memory',
                            }),
                    ),
                  IconButton(
                    tooltip: 'Included sources',
                    onPressed: () => setState(() => filters = !filters),
                    icon: Icon(
                      Icons.tune_rounded,
                      color: filters ? tone : white,
                    ),
                  ),
                  IconButton(
                    tooltip: 'Refresh moments',
                    onPressed: h.busy ? null : () => h.load(endpoint),
                    icon: const Icon(Icons.refresh, color: white),
                  ),
                ],
              ),
              const SizedBox(height: 6),
              Row(
                children: [
                  Expanded(
                    child: Semantics(
                      button: true,
                      label: 'Choose a date',
                      child: InkWell(
                        onTap: h.busy ? null : selectDate,
                        borderRadius: BorderRadius.circular(12),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(vertical: 7),
                          child: Text(
                            range,
                            style: type(
                              MediaQuery.sizeOf(context).width > 600 ? 30 : 23,
                              weight: FontWeight.w800,
                              spacing: -.7,
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip:
                        'Previous ${mode == 'Wrapped'
                            ? 'year'
                            : mode == 'Month'
                            ? 'month'
                            : 'day'}',
                    onPressed: h.busy ? null : () => shift(-1),
                    icon: const Icon(Icons.chevron_left_rounded, color: white),
                  ),
                  IconButton(
                    tooltip:
                        'Next ${mode == 'Wrapped'
                            ? 'year'
                            : mode == 'Month'
                            ? 'month'
                            : 'day'}',
                    onPressed: h.busy || last ? null : () => shift(1),
                    icon: Icon(
                      Icons.chevron_right_rounded,
                      color: last ? Colors.white24 : white,
                    ),
                  ),
                ],
              ),
              Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                spacing: 12,
                children: [
                  TextButton.icon(
                    style: TextButton.styleFrom(
                      foregroundColor: tone,
                      padding: EdgeInsets.zero,
                    ),
                    onPressed: h.busy ? null : selectDate,
                    icon: const Icon(Icons.calendar_today_outlined, size: 16),
                    label: const Text('Choose date'),
                  ),
                  if (!last || mode != 'Day')
                    TextButton(
                      onPressed: h.busy ? null : () => visit('Day', today),
                      child: Text('Today', style: type(13)),
                    ),
                ],
              ),
              const SizedBox(height: 6),
              Wrap(
                spacing: 6,
                runSpacing: 8,
                children: [
                  for (final k in modes.entries)
                    tap(
                      k.key,
                      k.value,
                      () => visit(k.key),
                      active: mode == k.key,
                    ),
                ],
              ),
            ],
          ),
        ),
      ),
    ),
  );
  List<Json> get sourceRows => rows(data['sources']).isNotEmpty
      ? rows(data['sources'])
      : rows(
          rows(data['panels'])
              .where((p) => p['title'] == 'Included sources')
              .firstOrNull?['rows'],
        );
  Widget sourcePanel() => box(
    Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        label(
          'Included sources',
          action: IconButton(
            tooltip: 'Close filters',
            icon: const Icon(Icons.close, color: white),
            onPressed: () => setState(() => filters = false),
          ),
        ),
        caption(
          'Choose what appears in your memories. Protected sources and hidden libraries stay private.',
        ),
        gap(12),
        Wrap(
          spacing: 7,
          runSpacing: 7,
          children: [
            for (final row in sourceRows)
              FilterChip(
                label: Text(row['title']),
                selected: row['included'] ?? row['text'] != 'Hidden',
                onSelected: h.busy ? null : (_) => h.open(row),
              ),
          ],
        ),
      ],
    ),
  );
  List<Json> get events => data['events'] is List
      ? rows(data['events'])
      : rows(rows(data['panels']).firstOrNull?['rows'])
            .where((r) => r['at'] != null)
            .toList();
  String clock(dynamic at) {
    final ms = number(at).toInt();
    try {
      return DateFormat.Hm().format(
        tz.TZDateTime.fromMillisecondsSinceEpoch(
          tz.getLocation(h.widget.zone),
          ms,
        ),
      );
    } catch (_) {
      return _dyClock(ms);
    }
  }

  String period(Json row) {
    if (row['allDay'] == true) return 'All day';
    final hour =
        int.tryParse(clock(row['at'] ?? row['start']).split(':').first) ?? 0;
    return hour < 12
        ? 'Morning'
        : hour < 18
        ? 'Afternoon'
        : 'Evening';
  }

  Future<void> follow(Json row) async {
    if (h.busy) return;
    if (source(row) == 'routes') {
      await visit('Map');
      return;
    }
    await h.open(row);
  }

  Widget entry(Json r) {
    if (r['start'] != null && r['at'] == null) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Row(
          children: [
            const SizedBox(width: 18),
            const Expanded(child: Divider(color: Colors.white12)),
            gapX(8),
            Flexible(
              flex: 4,
              child: caption(
                '${clock(r['start'])} – ${clock(r['end'])}  ·  No records',
              ),
            ),
            gapX(8),
            const Expanded(child: Divider(color: Colors.white12)),
          ],
        ),
      );
    }
    final id = source(r), color = tint(source(r));
    final when = r['allDay'] == true
        ? 'All day'
        : clock(r['at']) +
              (number(r['end']) > number(r['at'])
                  ? ' – ${clock(r['end'])}'
                  : '');
    final detail = (r['detail'] ?? r['text'] ?? '').toString().replaceFirst(
      RegExp(r'^\d\d:\d\d\s*·\s*'),
      '',
    );
    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(18),
        onTap: r['app'] == null ? null : () => follow(r),
        child: Container(
          padding: const EdgeInsets.fromLTRB(12, 12, 10, 12),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(18),
            gradient: LinearGradient(
              colors: [
                color.withValues(alpha: .12),
                color.withValues(alpha: .037),
              ],
            ),
          ),
          child: Row(
            children: [
              DecoratedBox(
                decoration: BoxDecoration(
                  color: color.withValues(alpha: .14),
                  borderRadius: BorderRadius.circular(15),
                ),
                child: Padding(
                  padding: const EdgeInsets.all(7),
                  child: id == 'routes'
                      ? Icon(Icons.route_rounded, color: color)
                      : appIcon(id, size: 30),
                ),
              ),
              gapX(12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('$when · ${title(id)}', style: type(12, ink: color)),
                    gap(4),
                    Text(
                      r['title'] ?? title(id),
                      style: type(15, weight: FontWeight.w700),
                    ),
                    if (detail.isNotEmpty) ...[gap(3), caption(detail)],
                  ],
                ),
              ),
              if (r['app'] != null)
                Icon(Icons.arrow_outward_rounded, size: 17, color: color),
            ],
          ),
        ),
      ),
    );
  }

  Widget week() => box(
    Row(
      children: [
        for (int i = 0; i < 7; i++)
          Expanded(
            child: Builder(
              builder: (_) {
                final d = DateTime(
                  date.year,
                  date.month,
                  date.day - date.weekday + 1 + i,
                );
                final selected = d.day == date.day && d.month == date.month;
                final has = (data['monthDays'] as List? ?? []).contains(
                  _healthDate(d),
                );
                return Semantics(
                  button: true,
                  selected: selected,
                  label: DateFormat.yMMMMd().format(d),
                  child: InkWell(
                    onTap: h.busy || d.isAfter(today)
                        ? null
                        : () => visit('Day', d),
                    borderRadius: BorderRadius.circular(13),
                    child: AnimatedContainer(
                      duration: Duration(milliseconds: h.motion ? 180 : 0),
                      padding: const EdgeInsets.symmetric(vertical: 9),
                      decoration: BoxDecoration(
                        color: selected ? tone : null,
                        borderRadius: BorderRadius.circular(13),
                      ),
                      child: Column(
                        children: [
                          Text(
                            DateFormat.E().format(d).substring(0, 1),
                            style: type(
                              11,
                              ink: selected ? Colors.black87 : mutedInk,
                            ),
                          ),
                          gap(4),
                          Text(
                            '${d.day}',
                            style: type(
                              16,
                              ink: selected
                                  ? Colors.black87
                                  : d.isAfter(today)
                                  ? Colors.white24
                                  : white,
                            ),
                          ),
                          gap(5),
                          CircleAvatar(
                            radius: 2.3,
                            backgroundColor: has
                                ? selected
                                      ? Colors.black87
                                      : tone
                                : Colors.transparent,
                          ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
      ],
    ),
    pad: 8,
  );
  Widget memory() {
    final Json m = data['memory'] ?? {};
    final place = [
      m['Place'],
      m['Country'],
    ].whereType<String>().where((x) => x != '').join(' · ');
    final text = m['Text'] ?? '';
    final url = Uri.tryParse(m['Photo'] ?? '');
    final photo = data['photoData'] as String? ?? '';
    final present =
        place != '' ||
        text != '' ||
        url?.scheme == 'https' ||
        photo.isNotEmpty ||
        m['Attached'] == true;
    return box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.bookmark_border_rounded, color: tone),
              gapX(8),
              Expanded(child: eyebrow('Personal memory')),
            ],
          ),
          gap(12),
          if (photo.isNotEmpty) ...[
            _MemoryPhoto(photo),
            gap(12),
          ] else if (m['Attached'] == true) ...[
            caption('Photo unavailable. Refresh to try again.'),
            gap(12),
          ],
          if (place != '') Text(place, style: type(18)),
          if (text != '') Text(text, style: type(15, weight: FontWeight.w400)),
          if (!present)
            caption(
              'Add a private photo, a place or a few words from this day.',
            ),
          if (url != null && url.scheme == 'https')
            TextButton.icon(
              onPressed: () => links.launchUrl(
                url,
                mode: links.LaunchMode.externalApplication,
              ),
              label: const Text('Open photo'),
              icon: const Icon(Icons.open_in_new_rounded),
            ),
          gap(12),
          tap(
            present ? 'Edit memory' : 'Add memory',
            Icons.edit_note_rounded,
            () => h.open({'op': 'memory', 'title': 'Save a memory'}),
          ),
        ],
      ),
    );
  }

  Widget revisit() {
    final items = rows(data['onThisDay']);
    return box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          eyebrow('On this day'),
          gap(10),
          if (items.isEmpty) ...[
            caption(
              'No saved anniversaries yet. You can still visit a previous year.',
            ),
            if (date.year > 1900 && (date.month != 2 || date.day != 29))
              TextButton(
                onPressed: () =>
                    visit('Day', DateTime(date.year - 1, date.month, date.day)),
                child: Text('See ${date.year - 1}', style: type(14, ink: tone)),
              ),
          ],
          for (final row in items)
            ListTile(
              contentPadding: EdgeInsets.zero,
              onTap: () => visit('Day', DateTime.parse(row['day'])),
              title: Text(row['title'] ?? row['day'], style: type(14)),
              subtitle: caption(row['detail'] ?? row['day']),
              trailing: Icon(Icons.chevron_right, color: tone),
            ),
        ],
      ),
    );
  }

  Widget stat(
    String heading,
    String value, {
    Color? tintColor,
    IconData? icon,
    VoidCallback? open,
    String? note,
  }) {
    final color = tintColor ?? tone;
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: h.busy ? null : open,
        borderRadius: BorderRadius.circular(21),
        child: box(
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  if (icon != null) ...[
                    Icon(icon, size: 18, color: color),
                    gapX(7),
                  ],
                  Expanded(
                    child: Text(heading, style: type(13, ink: color)),
                  ),
                  if (open != null)
                    Icon(Icons.north_east_rounded, size: 16, color: color),
                ],
              ),
              gap(8),
              Text(value, style: type(22, weight: FontWeight.w800)),
              if (note != null) ...[gap(6), caption(note)],
            ],
          ),
          color: Color.alphaBlend(
            color.withValues(alpha: .10),
            const Color(0xff101d29),
          ),
          pad: 15,
        ),
      ),
    );
  }

  String fmt(dynamic v) => NumberFormat('#,##0.##').format(number(v));
  Widget routePanel(List<Json> points, {required bool full}) {
    return box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          label(
            'Route',
            action: full
                ? null
                : IconButton(
                    tooltip: 'Explore routes',
                    onPressed: () => visit('Map'),
                    icon: Icon(Icons.open_in_full_rounded, color: tone),
                  ),
          ),
          if (points.isNotEmpty) ...[
            gap(10),
            _MomentMap(
              points,
              key: ValueKey((
                h.day,
                points.length,
                points.first['at'],
                points.last['at'],
                full,
              )),
              height: full ? 370 : 214,
            ),
            caption('A break in the trail means GPS readings are missing.'),
          ] else ...[
            gap(9),
            caption(
              'There are no visible GPS readings for this date. Check your sources or choose a recorded trip.',
            ),
          ],
        ],
      ),
    );
  }

  List<Widget> timeline(bool wide) {
    final all = events;
    final parts = <String>{'All', for (final r in all) period(r)};
    final active = parts.contains(part) ? part : 'All';
    final lines = [...all, ...rows(data['gaps'])]
      ..sort(
        (a, b) =>
            number(a['at'] ?? a['start'])
                .compareTo(number(b['at'] ?? b['start'])),
      );
    final count = all.map(source).toSet().length;
    return [
      week(),
      if (!wide && rows(data['points']).isNotEmpty)
        routePanel(rows(data['points']), full: false),
      Row(
        children: [
          Expanded(child: label('Timeline')),
          caption('${all.length} entries · $count sources'),
        ],
      ),
      if (all.isEmpty)
        box(
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.bubble_chart_outlined, size: 46, color: tone),
              gap(14),
              Text('No visible records for this day', style: type(17)),
              gap(6),
              caption(
                'Try another date or add a memory. Hidden and protected activities stay private.',
              ),
              gap(12),
              tap('Choose sources', Icons.tune_rounded, () {
                resetScroll();
                setState(() => filters = true);
              }),
            ],
          ),
        )
      else ...[
        if (parts.length > 2)
          Wrap(
            spacing: 7,
            runSpacing: 6,
            children: [
              for (final name in parts)
                ChoiceChip(
                  label: Text(name),
                  showCheckmark: false,
                  selected: name == active,
                  onSelected: (_) => setState(() => part = name),
                ),
            ],
          ),
        for (final r in lines)
          if (active == 'All' || r['at'] != null && period(r) == active)
            entry(r),
      ],
    ];
  }

  Widget monthCalendar(Json m) {
    final marked = Set<String>.from(m['dates'] ?? []);
    final count = DateTime(date.year, date.month + 1, 0).day;
    final offset = DateTime(date.year, date.month, 1).weekday - 1;
    return box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          label('Days to revisit'),
          gap(6),
          caption(
            'Select a date to open its timeline. Highlighted days have recorded activities.',
          ),
          gap(15),
          Row(
            children: [
              for (final d in ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'])
                Expanded(child: Center(child: caption(d))),
            ],
          ),
          gap(4),
          for (var i = 0; i < offset + count; i += 7)
            Row(
              children: [
                for (var j = 0; j < 7; j++)
                  Expanded(
                    child: Builder(
                      builder: (_) {
                        final n = i + j - offset + 1;
                        if (n < 1 || n > count) return const SizedBox.shrink();
                        final d = DateTime(date.year, date.month, n);
                        final has = marked.contains(_healthDate(d));
                        final best = m['bestDay'] == _healthDate(d);
                        return Padding(
                          padding: const EdgeInsets.all(2),
                          child: Semantics(
                            label:
                                DateFormat.yMMMMd().format(d) +
                                (has ? ' · recorded' : ''),
                            button: true,
                            child: Material(
                              color: best
                                  ? tone
                                  : has
                                  ? tone.withValues(alpha: .16)
                                  : Colors.transparent,
                              borderRadius: BorderRadius.circular(12),
                              child: InkWell(
                                onTap: h.busy || d.isAfter(today)
                                    ? null
                                    : () => visit('Day', d),
                                borderRadius: BorderRadius.circular(12),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    vertical: 12,
                                  ),
                                  child: Center(
                                    child: Text(
                                      '$n',
                                      style: type(
                                        14,
                                        ink: best
                                            ? Colors.black87
                                            : d.isAfter(today)
                                            ? Colors.white24
                                            : has
                                            ? tone
                                            : mutedInk,
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          ),
                        );
                      },
                    ),
                  ),
              ],
            ),
        ],
      ),
    );
  }

  String measure(Json r, {bool peak = false}) {
    final v = number(peak ? r['bestValue'] : r['value']);
    final unit = r['unit'] ?? '';
    if (unit == 'min' && v >= 60) return '${v ~/ 60} h ${(v % 60).floor()} min';
    return '${fmt(v)} $unit'.trim();
  }

  Widget chart(List<Json> months, List<Json> metrics) {
    final choice = metrics.where((r) => r['key'] == selectedMetric).firstOrNull;
    final values = <double>[];
    final names = <String>[];
    for (int i = 1; i <= 12; i++) {
      final month = DateTime(date.year, i);
      names.add(DateFormat.MMMM().format(month));
      final m = months
          .where((m) => m['month'] == _healthDate(month).substring(0, 7))
          .firstOrNull;
      values.add(
        choice == null
            ? number(m?['days'])
            : number(
                rows(m?['metrics'])
                    .where((r) => r['key'] == selectedMetric)
                    .firstOrNull?['value'],
              ),
      );
    }
    final max = values.fold<double>(1, (a, b) => math.max(a, b));
    return box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          label('Your year in months'),
          gap(6),
          caption(
            'Choose a metric, then select a month to revisit its highlights.',
          ),
          gap(12),
          DropdownButtonFormField<String>(
            key: ValueKey((choice?['key'], date.year)),
            initialValue: choice?['key'] ?? '',
            isExpanded: true,
            dropdownColor: const Color(0xff13232f),
            style: type(14),
            items: [
              const DropdownMenuItem(value: '', child: Text('Recorded days')),
              for (final m in metrics)
                DropdownMenuItem(
                  value: m['key'] as String,
                  child: Text(m['label'], overflow: TextOverflow.ellipsis),
                ),
            ],
            onChanged: (key) => setState(() => selectedMetric = key ?? ''),
          ),
          gap(18),
          SizedBox(
            height: 149,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                for (final (i, v) in values.indexed)
                  Expanded(
                    child: Tooltip(
                      message:
                          '${names[i]} · ${v > 0 ? fmt(v) : "No records"} ${choice?["unit"] ?? ""}',
                      child: InkWell(
                        onTap:
                            DateTime(date.year, i + 1).isAfter(today) || h.busy
                            ? null
                            : () => visit('Month', DateTime(date.year, i + 1)),
                        child: Column(
                          mainAxisAlignment: MainAxisAlignment.end,
                          children: [
                            if (v == max)
                              Icon(Icons.star_rounded, color: tone, size: 15),
                            AnimatedContainer(
                              duration: Duration(
                                milliseconds: h.motion ? 300 : 0,
                              ),
                              curve: Curves.easeOutCubic,
                              height: v == 0 ? 3 : math.max(6.0, 100 * v / max),
                              margin: const EdgeInsets.symmetric(
                                horizontal: 3,
                                vertical: 5,
                              ),
                              decoration: BoxDecoration(
                                borderRadius: BorderRadius.circular(9),
                                gradient: LinearGradient(
                                  begin: Alignment.topCenter,
                                  end: Alignment.bottomCenter,
                                  colors: v > 0
                                      ? [tone, tone.withValues(alpha: .2)]
                                      : [Colors.white12, Colors.white12],
                                ),
                              ),
                            ),
                            Text(
                              names[i][0],
                              style: type(11, ink: v > 0 ? white : mutedInk),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> highlights(Json period, {required bool wide}) {
    final metrics = rows(period['metrics']);
    final best = DateTime.tryParse(period['bestDay'] ?? '');
    return [
      box(
        Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            eyebrow(mode == 'Month' ? 'Monthly memories' : 'LifeOS Wrapped'),
            gap(10),
            Text(
              '${period['days'] ?? 0} recorded days',
              style: type(
                wide ? 31 : 25,
                weight: FontWeight.w800,
                spacing: -.5,
              ),
            ),
            gap(7),
            caption(
              metrics.isEmpty
                  ? 'Try another period or check your included sources.'
                  : '${metrics.map(source).toSet().length} sources · Totals cover available records only.',
            ),
            if (best != null) ...[
              gap(12),
              tap(
                'Revisit ${DateFormat.MMMd().format(best)}',
                Icons.history_rounded,
                () => visit('Day', best),
              ),
            ],
          ],
        ),
        color: Color.alphaBlend(
          tone.withValues(alpha: .12),
          const Color(0xff142330),
        ),
      ),
      if (mode == 'Month')
        monthCalendar(period)
      else if (metrics.isNotEmpty)
        chart(rows(data['months']), metrics),
      if (metrics.isNotEmpty) ...[
        label('Highlights'),
        caption(
          'Open a highlight to see its highest recorded day. Clock activities, Focus and listening can overlap. Comparisons cover available days only.',
        ),
        for (final m in metrics.where((x) => x['previousPeriod'] != null))
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(m['label']),
            subtitle: Text(
              '${m['days']} tracked days · ${m['previousPeriod']} ${m['previousValue'] == null ? 'no tracking' : '${m['previousValue']} min on ${m['previousDays']} days'}',
            ),
            trailing: Text(measure(m)),
          ),
        PaneCards(
          minimum: 185,
          limit: 3,
          children: [
            for (final metric in metrics)
              stat(
                metric['label'],
                measure(metric),
                tintColor: tint(source(metric)),
                open: () => visit('Day', DateTime.parse(metric['bestDay'])),
                note:
                    '${DateFormat.MMMd().format(DateTime.parse(metric['bestDay']))} · ${measure(metric, peak: true)}',
              ),
          ],
        ),
      ],
    ];
  }

  List<Widget> yearSide() => [
    label('Monthly memories'),
    for (final m in rows(data['months']).reversed)
      box(
        ListTile(
          contentPadding: const EdgeInsets.symmetric(horizontal: 10),
          leading: CircleAvatar(
            backgroundColor: tone.withValues(alpha: .12),
            child: Text(
              m['month'].toString().substring(5),
              style: type(14, ink: tone),
            ),
          ),
          title: Text(
            DateFormat.MMMM().format(DateTime.parse("${m['month']}-01")),
            style: type(16),
          ),
          subtitle: caption("${m['days']} recorded days"),
          trailing: Icon(Icons.chevron_right_rounded, color: tone),
          onTap: () => visit('Month', DateTime.parse("${m['month']}-01")),
        ),
        pad: 4,
      ),
  ];
  List<Widget> map() {
    final travel = data['travel'] ?? {};
    final trips = rows(data['trips']);
    final selected = trips.where((t) => t['day'] == h.day).firstOrNull;
    return [
      routePanel(rows(data['points']), full: true),
      if (selected != null)
        caption(
          "${fmt(selected['km'])} km · ${selected['minutes']} min · ${selected['gaps']} gaps on this date",
        ),
      label('Your travel history'),
      caption(
        'Location totals use recorded GPS points and named places. Gaps are excluded from estimates.',
      ),
      PaneCards(
        minimum: 155,
        limit: 3,
        children: [
          stat(
            'Travelled',
            '${fmt(travel['km'])} km',
            icon: Icons.route_rounded,
          ),
          if (travel['walkingKm'] != null)
            stat(
              'Walking',
              '${fmt(travel['walkingKm'])} km',
              icon: Icons.directions_walk,
              note: travel['walkingEstimated'] == true
                  ? 'Includes estimates'
                  : 'Recorded walks',
            ),
          stat(
            'Recorded days',
            fmt(travel['days']),
            icon: Icons.event_available_outlined,
          ),
          stat(
            'Named places',
            fmt(travel['places']),
            icon: Icons.place_outlined,
            note: "${fmt(travel['countries'])} countries",
          ),
        ],
      ),
      for (final p in rows(data['panels']))
        h.group(
          p,
          p['title'] == 'Location milestones',
          activate: (row) {
            if (row['op'] == 'date') {
              visit('Day', DateTime.parse(row['value']));
            }
          },
        ),
    ];
  }

  List<Widget> mapSide() => [
    memory(),
    label('Recorded trips'),
    if (rows(data['trips']).isEmpty)
      caption('Recorded journeys appear here when route history is available.'),
    for (final t in rows(data['trips']))
      Material(
        color: t['day'] == h.day
            ? tone.withValues(alpha: .16)
            : Colors.white.withValues(alpha: .035),
        borderRadius: BorderRadius.circular(17),
        child: ListTile(
          leading: Icon(Icons.route_rounded, color: tone),
          title: Text(
            [t['place'], t['country']]
                    .whereType<String>()
                    .where((s) => s.isNotEmpty)
                    .join(' · ')
                    .isEmpty
                ? DateFormat.yMMMd().format(DateTime.parse(t['day']))
                : [
                    t['place'],
                    t['country'],
                  ].whereType<String>().where((s) => s.isNotEmpty).join(' · '),
            style: type(14),
          ),
          subtitle: caption(
            "${t['day']} · ${fmt(t['km'])} km · ${t['minutes']} min",
          ),
          trailing: const Icon(Icons.chevron_right, color: mutedInk),
          onTap: h.busy ? null : () => visit('Map', DateTime.parse(t['day'])),
        ),
      ),
  ];
  Widget stream(List<Widget> children, ScrollController controller) {
    return Scrollbar(
      controller: controller,
      child: ListView.separated(
        controller: controller,
        primary: false,
        padding: const EdgeInsetsDirectional.fromSTEB(6, 4, 10, 48),
        itemCount: children.length,
        itemBuilder: (_, i) => children[i],
        separatorBuilder: (_, _) => gap(13),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final month = rows(data['months'])
        .where((m) => m['month'] == _healthDate(date).substring(0, 7))
        .firstOrNull;
    final dark = ThemeData(
      colorScheme: ColorScheme.fromSeed(
        seedColor: tone,
        brightness: Brightness.dark,
      ),
      useMaterial3: true,
      visualDensity: VisualDensity.compact,
    );
    final render = data.isNotEmpty && h.section == endpoint;
    return Theme(
      data: dark,
      child: ColoredBox(
        color: const Color(0xff0c1721),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 1430),
            child: LayoutBuilder(
              builder: (ctx, bounds) {
                final wide =
                    bounds.maxWidth >= 920 &&
                    MediaQuery.textScalerOf(ctx).scale(15) <= 21;
                final primary = <Widget>[
                  if (render) storyPicker(),
                  header(),
                  if (h.busy)
                    LinearProgressIndicator(color: tone, minHeight: 2),
                  if (h.error.isNotEmpty)
                    box(
                      Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          caption(h.error),
                          TextButton(
                            onPressed: () => h.load(endpoint),
                            child: const Text('Retry'),
                          ),
                        ],
                      ),
                    ),
                  if (render) ...[
                    if (filters) sourcePanel(),
                    if (mode == 'Day')
                      ...timeline(wide)
                    else if (mode == 'Map')
                      ...map()
                    else
                      ...highlights(
                        mode == 'Month' ? month ?? {} : data,
                        wide: wide,
                      ),
                  ],
                ];
                final secondary = <Widget>[
                  if (render) ...[
                    if (mode == 'Day') ...[
                      if (wide && rows(data['points']).isNotEmpty)
                        routePanel(rows(data['points']), full: false),
                      memory(),
                      revisit(),
                    ] else if (mode == 'Map')
                      ...mapSide()
                    else
                      ...yearSide(),
                  ],
                ];
                return Padding(
                  padding: EdgeInsets.fromLTRB(
                    wide ? 22 : 5,
                    wide ? 16 : 6,
                    wide ? 16 : 1,
                    0,
                  ),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        flex: 7,
                        child: stream([
                          ...primary,
                          if (!wide) ...secondary,
                        ], list),
                      ),
                      if (wide)
                        Expanded(flex: 4, child: stream(secondary, side)),
                    ],
                  ),
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}

class _MemoryPhoto extends StatefulWidget {
  const _MemoryPhoto(this.encoded);
  final String encoded;
  @override
  State<_MemoryPhoto> createState() => _MemoryPhotoState();
}

class _MemoryPhotoState extends State<_MemoryPhoto> {
  bool zoom = false;
  MemoryImage? image;

  @override
  void initState() {
    super.initState();
    decode();
  }

  void decode() {
    zoom = false;
    final old = image;
    image = null;
    if (old != null) unawaited(old.evict());
    try {
      image = MemoryImage(base64Decode(widget.encoded));
    } on FormatException {
      return;
    }
  }

  @override
  void didUpdateWidget(_MemoryPhoto oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.encoded != widget.encoded) decode();
  }

  @override
  void dispose() {
    final old = image;
    if (old != null) unawaited(old.evict());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    const fallback = Center(
      child: Text('Photo unavailable', style: TextStyle(color: Colors.white70)),
    );
    final photo = image == null
        ? fallback
        : Image(
            image: image!,
            semanticLabel: 'Private memory photo',
            fit: zoom ? BoxFit.contain : BoxFit.cover,
            errorBuilder: (context, error, stack) => fallback,
          );
    return SizedBox(
      width: double.infinity,
      height: zoom
          ? MediaQuery.sizeOf(context).height.clamp(360, 900).toDouble() * .46
          : 185,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(17),
        child: ColoredBox(
          color: const Color(0xff09121c),
          child: Stack(
            fit: StackFit.expand,
            children: [
              if (zoom)
                InteractiveViewer(maxScale: 6, child: photo)
              else
                GestureDetector(
                  onTap: () => setState(() => zoom = true),
                  child: photo,
                ),
              Positioned(
                top: 9,
                right: 9,
                child: IconButton.filled(
                  style: IconButton.styleFrom(
                    backgroundColor: Colors.black54,
                    foregroundColor: Colors.white,
                  ),
                  tooltip: zoom ? 'Close zoom' : 'Zoom photo',
                  onPressed: () => setState(() => zoom = !zoom),
                  icon: Icon(zoom ? Icons.close : Icons.zoom_in_rounded),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MomentLight extends CustomPainter {
  const _MomentLight(this.tint, this.day);
  final Color tint;
  final int day;
  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width * .85, size.height * .39);
    final r = math.min(size.width * .28, 142.0);
    canvas.drawCircle(
      center,
      r,
      Paint()
        ..shader = RadialGradient(
          colors: [tint.withValues(alpha: .18), tint.withValues(alpha: 0)],
        ).createShader(Rect.fromCircle(center: center, radius: r)),
    );
    for (var i = 0; i < 5; i++) {
      final rect = Rect.fromCircle(center: center, radius: r * (.35 + i * .13));
      canvas.drawArc(
        rect,
        day * .21 + .4 * i,
        math.pi * 1.41,
        false,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.4
          ..color = tint.withValues(alpha: .13),
      );
    }
    for (int n = 0; n < 16; n++) {
      final angle = n * 2.4 + day;
      final d = r * (.27 + .66 * n / 16);
      canvas.drawCircle(
        center + Offset(math.cos(angle), math.sin(angle)) * d,
        n % 5 == 0 ? 2.6 : 1.1,
        Paint()..color = tint.withValues(alpha: .32),
      );
    }
  }

  @override
  bool shouldRepaint(_MomentLight old) => old.day != day || old.tint != tint;
}

class _StoryPlayer extends StatefulWidget {
  const _StoryPlayer({
    required this.api,
    required this.slides,
    required this.title,
    required this.active,
  });
  final LedgerApi api;
  final List<Json> slides;
  final String title;
  final bool Function() active;
  @override
  State<_StoryPlayer> createState() => _StoryPlayerState();
}

class _StoryPlayerState extends State<_StoryPlayer>
    with WidgetsBindingObserver {
  late final MindPlayer soundtrack = MindPlayer(() {})
    ..levels = [0, 0, 0, 0, 0, 48, 0];
  bool playing = true, muted = false;
  int step = 0;
  Timer? pulse;
  DateTime since = DateTime.now();
  Duration elapsed = Duration.zero;
  bool get overlap =>
      widget.api.musicStrip.value != null ||
      widget.api.cinemaStrip.value != null;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    muted = overlap || widget.api.preferences.value['sounds'] == false;
    pulse = Timer.periodic(const Duration(milliseconds: 160), (_) {
      if (!widget.active()) {
        close();
        return;
      }
      if (overlap && !muted) {
        setState(() => muted = true);
        unawaited(soundtrack.stop());
      }
      if (!playing) return;
      final now = DateTime.now();
      elapsed += now.difference(since);
      since = now;
      if (elapsed.inSeconds >= 7) {
        move(1, automatic: true);
      } else {
        setState(() {});
      }
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(mix());
    });
  }

  Future<void> mix() async {
    if (muted || !playing || overlap) {
      if (soundtrack.playing) await soundtrack.stop();
      return;
    }
    if (!soundtrack.playing) {
      try {
        await soundtrack.play();
      } on Object {
        if (mounted) setState(() => muted = true);
      }
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.hidden ||
        state == AppLifecycleState.paused) {
      close();
    }
  }

  void close() {
    pulse?.cancel();
    playing = false;
    if (mounted && ModalRoute.of(context)?.isCurrent == true) {
      Navigator.of(context).pop();
    }
  }

  void move(int delta, {bool automatic = false}) {
    if (step + delta >= widget.slides.length) {
      if (automatic) {
        playing = false;
        unawaited(mix());
        setState(() {});
      } else {
        close();
      }
      return;
    }
    setState(() {
      step = math.max(0, step + delta);
      since = DateTime.now();
      elapsed = Duration.zero;
    });
  }

  void toggle() {
    setState(() {
      if (!playing && elapsed.inSeconds >= 7) {
        step = 0;
        elapsed = Duration.zero;
      }
      playing = !playing;
      since = DateTime.now();
    });
    unawaited(mix());
  }

  void sound() {
    setState(() => muted = !muted);
    unawaited(mix());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    pulse?.cancel();
    unawaited(soundtrack.stop());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final slide = widget.slides[step],
        source = slide['source'] as String? ?? 'daily';
    final accent = _MomentStudioState.inks[source] ?? _MomentStudioState.aqua;
    final motion = !MediaQuery.disableAnimationsOf(context);
    final duration = Duration(milliseconds: motion ? 380 : 0);
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.space): toggle,
        const SingleActivator(LogicalKeyboardKey.arrowRight): () => move(1),
        const SingleActivator(LogicalKeyboardKey.arrowLeft): () => move(-1),
        const SingleActivator(LogicalKeyboardKey.keyM): sound,
        const SingleActivator(LogicalKeyboardKey.escape): close,
      },
      child: Focus(
        autofocus: true,
        child: AnimatedContainer(
          duration: duration,
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [
                Color.alphaBlend(
                  accent.withValues(alpha: .31),
                  const Color(0xff102134),
                ),
                const Color(0xff101529),
              ],
            ),
          ),
          child: CustomPaint(
            painter: _MomentLight(accent, step),
            child: SafeArea(
              child: Padding(
                padding: const EdgeInsets.symmetric(
                  horizontal: 18,
                  vertical: 14,
                ),
                child: Column(
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            widget.title,
                            style: const TextStyle(
                              color: Colors.white,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        IconButton(
                          tooltip: 'Close',
                          color: Colors.white,
                          onPressed: close,
                          icon: const Icon(Icons.close),
                        ),
                      ],
                    ),
                    LinearProgressIndicator(
                      value:
                          ((step + elapsed.inMilliseconds / 7000) /
                                  widget.slides.length)
                              .clamp(0.0, 1.0),
                      color: accent,
                      backgroundColor: Colors.white12,
                    ),
                    Expanded(
                      child: GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onHorizontalDragEnd: (d) {
                          if ((d.primaryVelocity ?? 0).abs() > 180) {
                            move(d.primaryVelocity! < 0 ? 1 : -1);
                          }
                        },
                        child: Center(
                          child: SingleChildScrollView(
                            child: ConstrainedBox(
                              constraints: const BoxConstraints(maxWidth: 720),
                              child: AnimatedSwitcher(
                                duration: duration,
                                transitionBuilder: (child, anim) =>
                                    FadeTransition(
                                      opacity: anim,
                                      child: SlideTransition(
                                        position: Tween<Offset>(
                                          begin: const Offset(0, .08),
                                          end: Offset.zero,
                                        ).animate(anim),
                                        child: child,
                                      ),
                                    ),
                                child: Column(
                                  key: ValueKey(step),
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    Icon(
                                      Icons.auto_awesome_rounded,
                                      color: accent,
                                      size: 38,
                                    ),
                                    gap(18),
                                    Text(
                                      (source == 'learning'
                                              ? 'Academy'
                                              : source == 'hobbies'
                                              ? 'Games'
                                              : source)
                                          .toUpperCase(),
                                      style: TextStyle(
                                        color: accent,
                                        letterSpacing: 3,
                                        fontWeight: FontWeight.bold,
                                      ),
                                    ),
                                    gap(24),
                                    Text(
                                      slide['title'] ?? '',
                                      textAlign: TextAlign.center,
                                      style: TextStyle(
                                        color: Colors.white,
                                        fontSize:
                                            '${slide['title']}'.length < 16
                                            ? 48
                                            : 29,
                                        fontWeight: FontWeight.w800,
                                      ),
                                    ),
                                    gap(14),
                                    Text(
                                      slide['detail'] ?? '',
                                      textAlign: TextAlign.center,
                                      style: const TextStyle(
                                        color: Colors.white70,
                                        fontSize: 19,
                                        height: 1.5,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                    Wrap(
                      alignment: WrapAlignment.center,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      spacing: 8,
                      children: [
                        IconButton(
                          tooltip: 'Previous',
                          color: Colors.white,
                          onPressed: step == 0 ? null : () => move(-1),
                          icon: const Icon(Icons.skip_previous),
                        ),
                        FilledButton.tonalIcon(
                          onPressed: toggle,
                          icon: Icon(playing ? Icons.pause : Icons.play_arrow),
                          label: Text(playing ? 'Pause' : 'Play'),
                        ),
                        IconButton(
                          tooltip: 'Next',
                          color: Colors.white,
                          onPressed: () => move(1),
                          icon: const Icon(Icons.skip_next),
                        ),
                        IconButton(
                          tooltip: muted ? 'Unmute' : 'Mute',
                          color: Colors.white,
                          onPressed: overlap ? null : sound,
                          icon: Icon(
                            muted ? Icons.volume_off : Icons.volume_up,
                          ),
                        ),
                        Text(
                          '${step + 1} / ${widget.slides.length}',
                          style: const TextStyle(color: Colors.white70),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
