part of 'learning.dart';

class _Journey extends StatefulWidget {
  const _Journey(this.host);
  final _LearningState host;
  @override
  State<_Journey> createState() => _JourneyState();
}

class _JourneyState extends State<_Journey> {
  Json? profile;
  bool failed = false, expanded = false, badges = false;
  int generation = 0;
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  Future<void> load([Json? options]) async {
    final id = ++generation;
    try {
      final value = await widget.host.call('academy', {
        'action': 'journey',
        'options': ?options,
      });
      if (mounted && id == generation) {
        setState(() {
          profile = value;
          failed = false;
        });
      }
    } catch (_) {
      if (mounted && id == generation) setState(() => failed = true);
    }
  }

  Future<void> settings(Json prefs) async {
    final values = {...prefs};
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, redraw) => AlertDialog(
          title: const Text('Study preferences'),
          content: SingleChildScrollView(
            child: SizedBox(
              width: 380,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text("Daily goal · ${values['goal']} XP"),
                  Slider(
                    min: 10,
                    max: 200,
                    divisions: 19,
                    value: (values['goal'] as int).toDouble(),
                    onChanged: (v) => redraw(() => values['goal'] = v.round()),
                  ),
                  Text("Weekly goal · ${values['weekly'] ?? 200} XP"),
                  Slider(
                    min: 10,
                    max: 1400,
                    divisions: 139,
                    value: (values['weekly'] as int? ?? 200).toDouble(),
                    onChanged: (v) =>
                        redraw(() => values['weekly'] = v.round()),
                  ),
                  for (final (key, label) in const [
                    ('challenge', 'Monthly challenge · study on 12 days'),
                    ('sound', 'Reward sounds'),
                    ('haptics', 'Haptics on supported devices'),
                    ('motion', 'Level animations and confetti'),
                  ])
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: values[key] == true,
                      title: Text(label),
                      onChanged: (v) => redraw(() => values[key] = v),
                    ),
                  Text(
                    'XP starts with your next saved activity. Each lesson, card or course quiz counts once per day. Reading and listening earn one point per minute, up to 60 each.',
                    style: muted,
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
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (saved == true && mounted) await load(values);
  }

  IconData icon(String id) => switch (id) {
    'reading' => Icons.menu_book_rounded,
    'listening' => Icons.headphones_rounded,
    'note' => Icons.edit_note_rounded,
    'quiz' => Icons.quiz_rounded,
    'review' => Icons.style_rounded,
    _ => Icons.school_rounded,
  };
  void visit(String area) {
    final host = widget.host;
    goAcademy(host.room.api, 'Overview', area, (v) {
      host.area = v;
      host.query = '';
      host.draw();
    });
  }

  @override
  Widget build(BuildContext context) {
    final j = profile;
    if (failed) {
      return TextButton.icon(
        icon: const Icon(Icons.refresh),
        onPressed: load,
        label: const Text('Refresh learning progress'),
      );
    }
    if (j == null) return const LinearProgressIndicator();
    final Json prefs = j['options'];
    final int xp = j['xp'], today = j['today'], goal = prefs['goal'];
    final week = List<int>.from(j['week']);
    final motion =
        prefs['motion'] == true && !MediaQuery.disableAnimationsOf(context);
    final missions = rows(j['missions'])
            .where(
              (m) =>
                  !const {'Research', 'Paths', 'Practice'}.contains(m['area']),
            )
            .toList(),
        medals = rows(j['badges']);
    final unlocked = medals.where((m) => m['count'] >= m['target']).length;
    const warm = Color(0xffffd17e), ice = Color(0xff9cf5df);
    final level = TweenAnimationBuilder<double>(
      duration: Duration(milliseconds: motion ? 800 : 0),
      curve: Curves.easeOutCubic,
      tween: Tween<double>(begin: 0, end: (xp % 200) / 200),
      builder: (_, v, child) => SizedBox.square(
        dimension: 94,
        child: Stack(
          alignment: Alignment.center,
          children: [
            Positioned.fill(
              child: CircularProgressIndicator(
                value: v,
                strokeCap: StrokeCap.round,
                strokeWidth: 7,
                color: ice,
                backgroundColor: Colors.white12,
              ),
            ),
            Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Icon(Icons.school_rounded, color: ice, size: 23),
                Text(
                  "${j['level']}",
                  style: const TextStyle(
                    fontSize: 27,
                    fontWeight: FontWeight.bold,
                    color: Colors.white,
                  ),
                ),
                const Text(
                  'LEVEL',
                  style: TextStyle(
                    fontWeight: FontWeight.w700,
                    fontSize: 10,
                    letterSpacing: 1.4,
                    color: ice,
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          padding: const EdgeInsets.all(20),
          decoration: BoxDecoration(
            gradient: const LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [Color(0xff125653), Color(0xff193452), Color(0xff372863)],
            ),
            borderRadius: BorderRadius.circular(25),
            border: Border.all(color: Colors.white12),
          ),
          child: Column(
            children: [
              Row(
                children: [
                  const Icon(Icons.bolt_rounded, color: warm),
                  Text(
                    '$xp XP',
                    style: const TextStyle(
                      color: warm,
                      fontWeight: FontWeight.bold,
                    ),
                  ),
                  const SizedBox(width: 14),
                  const Icon(
                    Icons.local_fire_department_rounded,
                    color: Color(0xffffa670),
                    size: 20,
                  ),
                  Expanded(
                    child: Text(
                      " ${j['streak']} day streak",
                      style: const TextStyle(color: Colors.white),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Study preferences',
                    onPressed: () => settings(prefs),
                    icon: const Icon(Icons.tune, color: Colors.white),
                  ),
                ],
              ),
              gap(12),
              Row(
                children: [
                  level,
                  const SizedBox(width: 22),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          today >= goal
                              ? 'Goal reached'
                              : '$today / $goal XP today',
                          style: const TextStyle(
                            fontSize: 20,
                            fontWeight: FontWeight.bold,
                            color: Colors.white,
                          ),
                        ),
                        gap(10),
                        _meter(today, goal, ice),
                        gap(8),
                        Text(
                          '${200 - xp % 200} XP to level ${j['level'] + 1}',
                          style: const TextStyle(
                            color: Colors.white70,
                            fontSize: 13,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              gap(16),
              if (j['welcome'] == true)
                const Text(
                  'Welcome back. A five-minute session is a good place to start.',
                  style: TextStyle(color: Colors.white),
                ),
              Text(
                "Last seven days · ${week.fold<int>(0, (a, b) => a + b)} / ${prefs['weekly'] ?? 200} XP",
                style: const TextStyle(color: Colors.white),
              ),
              if (prefs['challenge'] == true)
                Text(
                  "Monthly challenge · ${j['activeDays']} / 12 days",
                  style: const TextStyle(color: Colors.white),
                ),
              gap(12),
              Row(
                children: [
                  for (final (i, n) in week.indexed)
                    Expanded(
                      child: Tooltip(
                        message: '$n XP',
                        child: Column(
                          children: [
                            AnimatedContainer(
                              duration: Duration(
                                milliseconds: motion ? 320 : 0,
                              ),
                              height: 7,
                              margin: const EdgeInsets.symmetric(horizontal: 3),
                              decoration: BoxDecoration(
                                borderRadius: BorderRadius.circular(10),
                                color: n >= goal
                                    ? warm
                                    : n > 0
                                    ? ice
                                    : Colors.white12,
                              ),
                            ),
                            gap(6),
                            Text(
                              i == 6
                                  ? 'Today'
                                  : const [
                                      'M',
                                      'T',
                                      'W',
                                      'T',
                                      'F',
                                      'S',
                                      'S',
                                    ][(DateTime.now().weekday + i) % 7],
                              style: TextStyle(
                                fontSize: 12,
                                color: i == 6 ? ice : Colors.white70,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
        gap(18),
        Text('Academy Passport · ${academyRank(j['level'])}', style: heading),
        Text(
          '${week.fold<int>(0, (a, b) => a + b)} XP this week · ${week.where((v) => v > 0).length} active days',
        ),
        Wrap(
          spacing: 12,
          runSpacing: 6,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            Text('Daily missions', style: heading),
            TextButton.icon(
              icon: const Icon(Icons.emoji_events_outlined, size: 19),
              label: Text('$unlocked / ${medals.length} badges'),
              onPressed: () => setState(() => badges = !badges),
            ),
            TextButton(
              onPressed: () => setState(() => expanded = !expanded),
              child: Text(expanded ? 'Show fewer' : 'All missions'),
            ),
          ],
        ),
        if (badges) ...[
          gap(8),
          Text("Best streak · ${j['best']} days", style: muted),
          gap(10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final m in medals)
                Chip(
                  avatar: Icon(
                    m['count'] >= m['target']
                        ? Icons.emoji_events_rounded
                        : Icons.lock_outline,
                    color: m['count'] >= m['target'] ? amber : null,
                    size: 18,
                  ),
                  label: Text(
                    "${m['title']} · ${math.min(m['target'] as int, m['count'] as int)}/${m['target']}",
                  ),
                ),
            ],
          ),
          gap(),
        ],
        gap(10),
        LayoutBuilder(
          builder: (context, b) {
            final n = b.maxWidth > 780
                ? 3
                : b.maxWidth > 525
                ? 2
                : 1;
            return Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                for (final (i, m)
                    in missions.take(expanded ? missions.length : 3).indexed)
                  SizedBox(
                    width: (b.maxWidth - 12 * (n - 1)) / n,
                    child: Builder(
                      builder: (context) {
                        final done = m['count'] >= m['target'],
                            color = [_aqua, _iris, _sky][i % 3];
                        return Material(
                          borderRadius: BorderRadius.circular(17),
                          clipBehavior: Clip.antiAlias,
                          color: color.withValues(alpha: .09),
                          child: InkWell(
                            onTap: () => visit(m['area']),
                            child: Padding(
                              padding: const EdgeInsets.all(16),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: [
                                  Row(
                                    children: [
                                      Icon(
                                        done
                                            ? Icons.check_circle_rounded
                                            : icon(m['key']),
                                        color: color,
                                        size: 22,
                                      ),
                                      const Spacer(),
                                      Text(
                                        done ? 'Complete' : "+${m['xp']} XP",
                                        style: TextStyle(
                                          color: color,
                                          fontSize: 13,
                                          fontWeight: FontWeight.w700,
                                        ),
                                      ),
                                    ],
                                  ),
                                  gap(12),
                                  Text(
                                    m['title'],
                                    style: const TextStyle(
                                      fontWeight: FontWeight.w600,
                                      fontSize: 16,
                                    ),
                                  ),
                                  gap(12),
                                  _meter(m['count'], m['target'], color),
                                ],
                              ),
                            ),
                          ),
                        );
                      },
                    ),
                  ),
              ],
            );
          },
        ),
        gap(22),
      ],
    );
  }
}
