part of 'main.dart';

const _openExercises = 'https://github.com/laurentwu/open-exercises-dataset';
const _openVersion = '02e4fd1a676455a4a7624d8d2d96cb8e2fd59e70';

class GymCatalog {
  static Future<GymCatalog>? _loaded;
  static Future<GymCatalog> load() => _loaded ??= _read();
  static Future<GymCatalog> _read() async {
    try {
      final sources = await Future.wait([
        rootBundle.loadString('assets/daily/exercises.json'),
        rootBundle.loadString('assets/daily/gym_catalog.json'),
      ]);
      return await compute(GymCatalog.parse, sources);
    } catch (_) {
      _loaded = null;
      rethrow;
    }
  }

  final List<Json> movements = [];
  final Map<String, Json> byId = {}, byName = {};
  late final List<String> muscles, gear;
  int paced = 0;
  List<Json> resolve(List ids) => [for (final id in ids) ?byId[id]];

  static final split = RegExp('[^a-z0-9]+');
  static bool matches(Json e, String q) =>
      q.toLowerCase().split(split).every((e['search'] as String).contains);

  factory GymCatalog.parse(List<String> sources) {
    final old = rows(jsonDecode(sources.first));
    final extension = jsonDecode(sources.last) as Json;
    final catalog = GymCatalog._();
    final muscles = <String>{}, gear = <String>{};
    for (final item in [...old, ...rows(extension['new'])]) {
      final String id = item['id'];
      final patch = extension['patches'][id];
      if (patch is Json) item.addAll(patch);
      catalog.byId[id] = item;
      catalog.byName[item['name']] = item;

      final targets = List<String>.from(item['primaryMuscles']);
      muscles.addAll(targets);
      final kit = List<String>.from(item['requires'] ?? [item['equipment']]);
      if (kit.isEmpty) kit.add('body only');
      item['requires'] = kit;
      gear.addAll(kit);
      item['search'] = <String>[
        item['name'],
        ...List<String>.from(item['aliases'] ?? []),
        ...kit,
        ...targets,
        ...List<String>.from(item['secondaryMuscles']),
        item['category'],
        if (item['tempo'] != null) 'tempo paced',
        if (targets.contains('quadriceps')) 'quads legs',
        if (targets.contains('abdominals')) 'abs core',
        if (targets.contains('shoulders')) 'delts',
        if (targets.contains('lats')) 'back',
        if (kit.contains('body only')) 'bodyweight',
      ].join(' ').toLowerCase().replaceAll(split, ' ');
      if (item.containsKey('duplicateOf')) continue;
      catalog.movements.add(item);
      final mode = item['tempo'];
      if (mode == null) continue;
      // Store the variant's ID only. Its image and instructions remain shared.
      final variant = <String, dynamic>{
        ...item,
        'id': 'pace/$id',
        'name': '${item["name"]} (tempo)',
        'paced': true,
      };
      catalog.byId[variant['id']] = variant;
      catalog.byName[variant['name']] = variant;
      catalog.paced++;
    }
    catalog.muscles = muscles.toList()..sort();
    catalog.gear = gear.toList()..sort();
    return catalog;
  }
  GymCatalog._();
}

class GymHistory {
  final days = <String>{};
  final volumes = List<double>.filled(4, 0);
  final sessions = List<int>.filled(4, 0);
  final groups = <String, int>{};
  final latest = <String, DateTime>{};
  final loads = <String, List<double>>{};
  final records = <String, double>{};
  final lastWeek = <String, double>{};

  GymHistory(List<Json> rowsFromHealth, GymCatalog catalog, DateTime now) {
    final today = DateTime.utc(now.year, now.month, now.day);
    for (final r in rowsFromHealth) {
      final e = r['entry'] as Json;
      if (e['type'] != 'workout') continue;
      final date = DateTime.tryParse(e['at'] ?? '')?.toLocal();
      if (date == null || date.isAfter(now)) continue;
      final age = today
          .difference(DateTime.utc(date.year, date.month, date.day))
          .inDays;
      if (age < 0 || age >= 28) continue;
      final week = 3 - age ~/ 7;
      if (days.add(_healthDate(date))) sessions[week]++;
      for (final s in rows(e['sets'])) {
        if (s['warmup'] == true) continue;
        final name = s['exercise'] as String;
        final base = name.replaceFirst(
          RegExp(r' (?:· |\((?:assisted|per hand)\)).*$'),
          '',
        );
        for (final m in catalog.byName[base]?['primaryMuscles'] ?? []) {
          if (week == 3) groups[m] = (groups[m] ?? 0) + 1;
          if (!latest.containsKey(m) || latest[m]!.isBefore(date)) {
            latest[m] = date;
          }
        }
        if (s['timed'] == true || name.endsWith(' (assisted)')) continue;
        final kg = number(s['load']);
        if (kg <= 0) continue;
        volumes[week] +=
            kg * number(s['reps']) * (name.endsWith(' (per hand)') ? 2 : 1);
        final series = loads.putIfAbsent(name, () => List<double>.filled(4, 0));
        series[week] = math.max(series[week], kg);
        records[name] = math.max(records[name] ?? 0, kg);
        if (week == 3) lastWeek[name] = math.max(lastWeek[name] ?? 0, kg);
      }
    }
  }
}

class _PaceGuide extends StatefulWidget {
  const _PaceGuide(this.mode, {super.key});
  final String mode;
  @override
  State<_PaceGuide> createState() => _PaceGuideState();
}

class _PaceGuideState extends State<_PaceGuide> {
  Timer? pulse;
  int beat = 0;
  @override
  void dispose() {
    pulse?.cancel();
    super.dispose();
  }

  void toggle() {
    if (pulse != null) {
      pulse!.cancel();
      setState(() => pulse = null);
      return;
    }
    setState(() {
      beat = 0;
      pulse = Timer.periodic(const Duration(seconds: 1), (_) {
        if (mounted && TickerMode.valuesOf(context).enabled) {
          setState(() => beat++);
        }
      });
    });
  }

  @override
  Widget build(BuildContext context) {
    final phases = switch (widget.mode) {
      'pull' => ('Pull', 'Pause', 'Release'),
      'raise' => ('Lift', 'Hold', 'Lower'),
      'flex' => ('Contract', 'Pause', 'Return'),
      'squat' => ('Descend', 'Pause', 'Rise'),
      _ => ('Lower', 'Pause', 'Press'),
    };
    final slowFirst = ['squat', 'press'].contains(widget.mode);
    final ticks = [
      for (var i = 0; i < (slowFirst ? 3 : 1); i++) phases.$1,
      phases.$2,
      for (var i = 0; i < (slowFirst ? 1 : 3); i++) phases.$3,
    ];
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(
        pulse == null
            ? 'Tempo · ${slowFirst ? "3–1–1" : "1–1–3"} seconds'
            : '${ticks[beat % 5]} · rep ${beat ~/ 5 + 1}',
        style: heading,
      ),
      subtitle: Text(
        '${phases.$1} • ${phases.$2} • ${phases.$3}\nFollow the timer for pacing. The demo shows the base movement.',
      ),
      trailing: IconButton.filled(
        tooltip: pulse == null ? 'Start tempo' : 'Stop tempo',
        icon: Icon(pulse == null ? Icons.timer_outlined : Icons.stop_rounded),
        onPressed: toggle,
      ),
    );
  }
}

class _GymThumbnail extends StatefulWidget {
  const _GymThumbnail(this.item);
  final Json item;
  @override
  State<_GymThumbnail> createState() => _GymThumbnailState();
}

// Decode only a small poster. Playing several full-size animated illustrations
// at once in the grid can starve the UI thread, especially on Windows.
class _GymThumbnailState extends State<_GymThumbnail> {
  ui.Image? poster;
  @override
  void initState() {
    super.initState();
    unawaited(render());
  }

  @override
  void didUpdateWidget(_GymThumbnail old) {
    super.didUpdateWidget(old);
    if (old.item != widget.item) {
      poster?.dispose();
      poster = null;
      unawaited(render());
    }
  }

  @override
  void dispose() {
    poster?.dispose();
    super.dispose();
  }

  Future<void> render() async {
    final item = widget.item;
    final path = (item['images'] as List).firstOrNull ?? item['webp'];
    if (path == null) return;
    try {
      final file = await _ExerciseDemoState._photo(path);
      if (!mounted || widget.item != item) return;
      final codec = await ui.instantiateImageCodec(
        await file.readAsBytes(),
        targetWidth: 176,
      );
      try {
        final frame = await codec.getNextFrame();
        if (!mounted || widget.item != item) {
          frame.image.dispose();
          return;
        }
        setState(() => poster = frame.image);
      } finally {
        codec.dispose();
      }
    } catch (_) {
      /* The movement guide is bundled with the app. */
    }
  }

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: BoxDecoration(
      color: mint.withValues(alpha: .09),
      borderRadius: BorderRadius.circular(14),
    ),
    child: ClipRRect(
      borderRadius: BorderRadius.circular(14),
      child: poster != null
          ? RawImage(image: poster, fit: BoxFit.contain)
          : Icon(switch (widget.item['category']) {
              'cardio' => Icons.directions_run,
              'stretching' || 'mobility' => Icons.self_improvement,
              _ => Icons.fitness_center,
            }, color: mint),
    ),
  );
}

extension _GymViews on _GymStudioState {
  void _showPane(int to) {
    if (!available || live) return;
    _navigate(to);
  }

  void _append(Json item) {
    if (!available || live) return;
    if (plan.length >= 100 || !compatible(item)) {
      notice(
        context,
        plan.length >= 100
            ? 'Your workout has 100 movements.'
            : 'Review your equipment and excluded muscles in Today.',
      );
      return;
    }
    change(() {
      if (plan.isEmpty) index = 0;
      plan.add(item);
      note = '';
    });
    notice(context, 'Added ${item["name"]} to Today');
  }

  Future<void> _preview(Json item) async {
    final action = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
        title: Text(item['name']),
        content: SizedBox(
          width: 540,
          child: SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  '${(item["requires"] as List).join(" + ")}  ·  ${item["level"]}',
                  style: muted,
                ),
                gap(12),
                _ExerciseDemo(item: item, key: ValueKey(item['id'])),
                if (item['tempo'] != null && item['paced'] != true)
                  _PaceGuide(item['tempo']),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
          if (item['tempo'] != null && item['paced'] != true)
            TextButton.icon(
              onPressed: () => Navigator.pop(ctx, 'pace/${item["id"]}'),
              icon: const Icon(Icons.timer_outlined),
              label: const Text('Add tempo version'),
            ),
          FilledButton.icon(
            onPressed: () => Navigator.pop(ctx, item['id']),
            icon: const Icon(Icons.add),
            label: const Text('Add to today'),
          ),
        ],
      ),
    );
    if (action != null && available) _append(catalog.byId[action]!);
  }

  Widget _tabs() => LayoutBuilder(
    builder: (ctx, bounds) {
      const names = ['Today', 'Exercises', 'Routines', 'Progress'];
      const icons = [
        Icons.bolt_rounded,
        Icons.grid_view_rounded,
        Icons.bookmark_outline,
        Icons.insights_rounded,
      ];
      final scale = MediaQuery.textScalerOf(ctx).scale(12) / 12;
      final wide = bounds.maxWidth >= 540 * scale;
      final columns = bounds.maxWidth < 280 * scale ? 2 : 4;
      Widget tab(int i) {
        final active = pane == i;
        final tint = active ? mint : dim;
        final label = Text(
          names[i],
          textAlign: TextAlign.center,
          style: TextStyle(
            fontSize: wide ? 14 : 12,
            fontWeight: FontWeight.w700,
            color: tint,
          ),
        );
        final icon = Icon(icons[i], size: 19, color: tint);
        return Expanded(
          child: Semantics(
            selected: active,
            button: true,
            child: InkWell(
              onTap: () => _showPane(i),
              borderRadius: BorderRadius.circular(12),
              child: AnimatedContainer(
                alignment: Alignment.center,
                duration: MediaQuery.disableAnimationsOf(ctx)
                    ? Duration.zero
                    : const Duration(milliseconds: 160),
                constraints: const BoxConstraints(minHeight: 48),
                padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 2),
                decoration: BoxDecoration(
                  color: active
                      ? mint.withValues(alpha: .15)
                      : Colors.transparent,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: wide
                    ? Row(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          icon,
                          gapX(8),
                          Flexible(child: label),
                        ],
                      )
                    : Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [icon, gap(4), label],
                      ),
              ),
            ),
          ),
        );
      }

      return Material(
        color: LifeSurfaces.of(ctx).canvas,
        borderRadius: BorderRadius.circular(16),
        child: Padding(
          padding: const EdgeInsets.all(4),
          child: Column(
            children: [
              for (int start = 0; start < names.length; start += columns)
                Row(
                  children: [
                    for (int i = start; i < start + columns; i++) tab(i),
                  ],
                ),
            ],
          ),
        ),
      );
    },
  );

  Widget _plannedWorkout() {
    final targets = {
      for (final item in plan)
        ...(item['primaryMuscles'] as List).cast<String>(),
    };
    final title = targets.length == 1
        ? '${toBeginningOfSentenceCase(targets.single)} workout'
        : 'Strength workout';
    final total = plannedSets * plan.length;
    final estimate =
        5 +
        ((plan.length * (plannedSets * (restSeconds + 45) + 30)) / 60).ceil();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 16),
          decoration: BoxDecoration(
            color: LifeSurfaces.of(context).canvas,
            gradient: LinearGradient(
              colors: [
                mint.withValues(alpha: .16),
                lilac.withValues(alpha: .06),
              ],
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
            ),
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: mint.withValues(alpha: .16)),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      title,
                      style: const TextStyle(
                        fontSize: 22,
                        fontWeight: FontWeight.w800,
                        letterSpacing: -.45,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Save routine',
                    onPressed: _saveRoutine,
                    icon: Icon(Icons.bookmark_add_outlined, color: mint),
                  ),
                ],
              ),
              Text(
                '$total ${total == 1 ? 'set' : 'sets'} · ~$estimate min with 5 min warm-up',
                style: muted,
              ),
              gap(16),
              FilledButton.icon(
                style: FilledButton.styleFrom(minimumSize: const Size(0, 48)),
                onPressed: () => change(() {
                  live = true;
                  started = DateTime.now();
                  index = 0;
                  _now.value = started!;
                  tick();
                }),
                icon: const Icon(Icons.play_arrow_rounded),
                label: const Text('Start workout'),
              ),
            ],
          ),
        ),
        gap(12),
        Row(
          children: [
            _planValue('Sets', plannedSets, [
              1,
              2,
              3,
              4,
              5,
              6,
            ], (v) => plannedSets = v),
            gapX(8),
            _planValue('Reps', plannedReps, [5, 6, 8, 10, 12, 15, 20], (v) {
              plannedReps = v;
              reps.text = '$v';
            }),
            gapX(8),
            _planValue(
              'Rest',
              restSeconds,
              [0, 30, 45, 60, 75, 90, 120, 180],
              (v) => restSeconds = v,
              unit: ' s',
            ),
          ],
        ),
        gap(12),
        _exerciseHeading(),
        gap(4),
        for (final (i, item) in plan.indexed) ...[
          if (i > 0) gap(8),
          _exerciseRow(i, item),
        ],
      ],
    );
  }

  Widget _exerciseHeading() => Row(
    children: [
      Expanded(child: Text('Exercises · ${plan.length}', style: heading)),
      TextButton.icon(
        onPressed: () => _showPane(1),
        icon: const Icon(Icons.add, size: 19),
        label: const Text('Add'),
      ),
    ],
  );

  Widget _planValue(
    String label,
    int value,
    List<int> options,
    ValueChanged<int> assign, {
    String unit = '',
  }) => Expanded(
    child: PopupMenuButton<int>(
      tooltip: 'Change ${label.toLowerCase()}',
      initialValue: value,
      onSelected: (v) => change(() => assign(v)),
      itemBuilder: (_) => [
        for (final n in {...options, value})
          PopupMenuItem(
            value: n,
            child: Text(unit.isEmpty ? '$n ${label.toLowerCase()}' : '$n$unit'),
          ),
      ],
      child: Ink(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
        decoration: BoxDecoration(
          color: LifeSurfaces.of(context).canvas,
          borderRadius: BorderRadius.circular(14),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(child: Text(label, style: muted)),
                Icon(Icons.expand_more_rounded, size: 16, color: dim),
              ],
            ),
            gap(3),
            Text(
              '$value$unit',
              style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 20),
            ),
          ],
        ),
      ),
    ),
  );

  Widget _exerciseRow(int i, Json item) {
    final name = item['name'] as String;
    final detail = [
      if (item['equipment'] != 'other')
        toBeginningOfSentenceCase(item['equipment'] as String),
      (item['primaryMuscles'] as List).join(', '),
    ].join(' · ');
    PopupMenuItem<String> action(String id, IconData icon, String title) =>
        PopupMenuItem(
          value: id,
          child: Row(
            children: [
              Icon(icon, size: 19),
              gapX(12),
              Flexible(child: Text(title)),
            ],
          ),
        );
    return Material(
      color: LifeSurfaces.of(context).canvas,
      borderRadius: BorderRadius.circular(16),
      clipBehavior: Clip.antiAlias,
      child: Row(
        children: [
          Expanded(
            child: InkWell(
              onTap: () => _preview(item),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 14, 0, 14),
                child: Row(
                  children: [
                    Container(
                      alignment: Alignment.center,
                      width: 32,
                      height: 32,
                      decoration: BoxDecoration(
                        color: mint.withValues(alpha: .1),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: FittedBox(
                        child: Text(
                          '${i + 1}',
                          style: TextStyle(
                            color: mint,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ),
                    ),
                    gapX(12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            name,
                            style: const TextStyle(
                              fontSize: 15,
                              height: 1.32,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          gap(4),
                          Text(detail, style: muted),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          PopupMenuButton<String>(
            tooltip: 'Options for $name',
            icon: const Icon(Icons.more_horiz_rounded),
            itemBuilder: (_) => [
              action('swap', Icons.swap_horiz_rounded, 'Swap exercise'),
              if (i > 0) action('up', Icons.arrow_upward, 'Move up'),
              if (i + 1 < plan.length)
                action('down', Icons.arrow_downward, 'Move down'),
              action('remove', Icons.remove_circle_outline, 'Remove exercise'),
            ],
            onSelected: (v) {
              if (!available || live || i >= plan.length || plan[i] != item) {
                return;
              }
              if (v == 'swap') {
                browse(alternatives(i), replace: i);
                return;
              }
              change(() {
                if (v == 'remove') {
                  plan.removeAt(i);
                  index = 0;
                } else {
                  final j = i + (v == 'up' ? -1 : 1);
                  if (j < 0 || j >= plan.length) return;
                  plan.insert(j, plan.removeAt(i));
                  index = j;
                }
              });
            },
          ),
        ],
      ),
    );
  }

  Widget _hero(GymHistory history) {
    final today = DateTime.now();
    final scheduled = schedule['${today.weekday}'] as List? ?? [];
    final suggested = scheduled.isNotEmpty;
    final last = history.latest[muscle];
    final alternative =
        ['chest', 'lats', 'quadriceps', 'hamstrings', 'abdominals', 'shoulders']
            .where(
              (group) =>
                  group != muscle &&
                  !excluded.contains(group) &&
                  (history.groups[group] ?? 0) < (history.groups[muscle] ?? 0),
            )
            .firstOrNull;
    final lastDays = last == null ? null : today.difference(last).inDays;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [mint.withValues(alpha: .18), lilac.withValues(alpha: .1)],
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
        ),
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: mint.withValues(alpha: .12)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            suggested ? 'ON YOUR SCHEDULE' : 'TODAY’S SUGGESTION',
            style: TextStyle(
              color: mint,
              fontWeight: FontWeight.w800,
              fontSize: 11,
              letterSpacing: 1.3,
            ),
          ),
          gap(8),
          Text(
            suggested
                ? '${scheduled.length} planned movements'
                : '${program == "Single muscle" ? toBeginningOfSentenceCase(muscle) : program} · $minutes min',
            style: const TextStyle(
              fontSize: 24,
              fontWeight: FontWeight.w800,
              letterSpacing: -.5,
            ),
          ),
          gap(8),
          Text(
            suggested
                ? 'Load the routine you saved for today.'
                : lastDays == null
                ? 'No recent $muscle training recorded.'
                : '${history.groups[muscle] ?? 0} sets for $muscle this week · last trained ${lastDays == 0 ? "within 24 hours" : "$lastDays days ago"}.',
          ),
          if (lastDays != null &&
              lastDays < 2 &&
              !suggested &&
              program == 'Single muscle' &&
              alternative != null)
            TextButton.icon(
              onPressed: () => change(() => muscle = alternative),
              icon: const Icon(Icons.swap_horiz_rounded),
              label: Text('Less recent work · switch to $alternative'),
            ),
          if (!suggested && plan.isEmpty)
            Wrap(
              spacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                DropdownButton<String>(
                  value: muscle,
                  items: [
                    for (final name in catalog.muscles)
                      DropdownMenuItem(value: name, child: Text(name)),
                  ],
                  onChanged: (v) => change(() {
                    program = 'Single muscle';
                    muscle = v!;
                  }),
                ),
                DropdownButton<int>(
                  value: minutes,
                  items: [
                    for (final n in [15, 30, 45, 60])
                      DropdownMenuItem(value: n, child: Text('$n min')),
                  ],
                  onChanged: (v) => change(() => minutes = v!),
                ),
              ],
            ),
          gap(12),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              if (suggested)
                FilledButton.icon(
                  onPressed: () => _useRoutine(scheduled),
                  icon: const Icon(Icons.calendar_today_outlined),
                  label: const Text('Load today’s routine'),
                )
              else
                FilledButton.icon(
                  onPressed: generate,
                  icon: const Icon(Icons.auto_awesome),
                  label: const Text('Plan workout'),
                ),
              OutlinedButton.icon(
                onPressed: () => _showPane(1),
                icon: const Icon(Icons.add),
                label: const Text('Add exercises'),
              ),
              OutlinedButton.icon(
                onPressed: busy ? null : scan,
                icon: const Icon(Icons.document_scanner_outlined),
                label: Text(busy ? 'Reading label…' : 'Identify a machine'),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Future<void> _saveRoutine() async {
    final origin = context;
    final value = await _describeHealth(
      origin,
      'Save routine',
      'Name this workout',
    );
    final name = value?.trim() ?? '';
    if (!origin.mounted || !available || name.isEmpty || plan.isEmpty || live) {
      return;
    }
    if (utf8.encode(name).length > 64 ||
        (!routines.containsKey(name) && routines.length >= 40)) {
      notice(origin, 'Choose a short name for up to 40 routines.');
      return;
    }
    if (routines.containsKey(name) &&
        !await confirm(
          origin,
          'Replace $name?',
          'Replace this saved routine with your current plan?',
          proceed: 'Replace',
        )) {
      return;
    }
    if (!available || live) return;
    change(() {
      routines[name] = <String, dynamic>{
        'plan': plan.map((v) => v['id']).toList(),
        'sets': plannedSets,
        'reps': plannedReps,
        'rest': restSeconds,
      };
      note = 'Saved $name in My routines';
    });
  }

  void _useRoutine(List ids, [Json? routine]) {
    if (!available || live) return;
    final moves = catalog.resolve(ids).where(compatible).toList();
    if (moves.isEmpty) {
      notice(context, 'Check your equipment or excluded muscles.');
      return;
    }
    change(() {
      plan = moves;
      if (routine != null) {
        plannedSets = routine['sets'];
        plannedReps = routine['reps'];
        restSeconds = routine['rest'];
      }
      pane = 0;
      index = 0;
      note = plan.length == ids.length
          ? ''
          : 'Some movements were excluded by your preferences.';
    });
    unawaited(prepare());
  }

  Widget _routines() => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      if (routines.isEmpty) ...[
        Text('Build your first routine', style: heading),
        gap(6),
        const Text(
          'Choose exercises or generate a workout, then save it for another day.',
        ),
        gap(10),
        FilledButton.tonalIcon(
          onPressed: () => _showPane(1),
          icon: const Icon(Icons.add),
          label: const Text('Choose exercises'),
        ),
      ],
      for (final r in routines.entries)
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: Icon(Icons.bookmark_rounded, color: mint),
          title: Text(r.key),
          subtitle: Text(
            '${(r.value["plan"] as List).length} movements · ${r.value["sets"]} sets · ${r.value["rest"]}s rest',
          ),
          onTap: () => _useRoutine(r.value['plan'], r.value),
          trailing: IconButton(
            tooltip: 'Delete routine',
            icon: const Icon(Icons.delete_outline),
            onPressed: () async {
              if (await confirm(
                    context,
                    'Delete ${r.key}?',
                    'Completed workouts stay in your history.',
                    proceed: 'Delete',
                  ) &&
                  available) {
                change(() => routines.remove(r.key));
              }
            },
          ),
        ),
      gap(12),
      _weekly(),
    ],
  );

  Widget _progress(GymHistory history) {
    final unit = pounds ? 'lb' : 'kg';
    final factor = pounds ? 2.20462262 : 1;
    final strength = history.loads.keys.toList()..sort();
    final best = history.records.entries.toList()
      ..sort((a, b) => b.value.compareTo(a.value));
    final achievements = [
      if (history.days.isNotEmpty)
        '${history.days.length} active training days',
      for (final m in history.groups.entries)
        if (m.value >= 5)
          '${m.key} · ${m.value >= 10 ? 10 : 5} working sets this week',
      for (final e in best)
        if (e.value == history.lastWeek[e.key] &&
            history.loads[e.key]!.take(3).any((v) => v > 0) &&
            history.loads[e.key]!.take(3).every((v) => v < e.value))
          '${e.key} · new four-week best',
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (history.days.isEmpty)
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 32),
            decoration: BoxDecoration(
              gradient: LinearGradient(
                colors: [
                  mint.withValues(alpha: .12),
                  lilac.withValues(alpha: .08),
                ],
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
              ),
              borderRadius: BorderRadius.circular(20),
            ),
            child: Column(
              children: [
                CircleAvatar(
                  radius: 29,
                  backgroundColor: mint.withValues(alpha: .12),
                  child: Icon(Icons.insights_rounded, size: 32, color: mint),
                ),
                gap(16),
                Text(
                  'Your training progress',
                  style: heading,
                  textAlign: TextAlign.center,
                ),
                gap(8),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 330),
                  child: Text(
                    'Finish a workout to track training days, volume and personal bests here.',
                    style: muted,
                    textAlign: TextAlign.center,
                  ),
                ),
                gap(20),
                FilledButton.icon(
                  onPressed: () => _showPane(0),
                  icon: const Icon(Icons.fitness_center_rounded, size: 18),
                  label: const Text('Plan a workout'),
                ),
              ],
            ),
          )
        else ...[
          Text('Last four weeks', style: heading),
          gap(16),
          _trend('Training days', history.sessions, 'days', mint),
          _trend(
            'Volume lifted',
            history.volumes.map((v) => v * factor).toList(),
            unit,
            lilac,
          ),
          Text(
            'Weekly volume excludes warm-ups and assisted sets.',
            style: muted,
          ),
          gap(12),
          if (strength.isNotEmpty)
            _StrengthTrend(strength, history.loads, unit, factor.toDouble()),
          gap(16),
          Text('Milestones', style: heading),
          for (final a in achievements)
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Icon(Icons.emoji_events_outlined, color: mint),
              title: Text(a),
            ),
          if (best.isNotEmpty)
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: const Text('Heaviest sets by movement'),
              children: [
                for (final item in best)
                  ListTile(
                    title: Text(item.key),
                    trailing: Text(
                      '${_healthValue(item.value * factor)} $unit',
                    ),
                  ),
              ],
            ),
        ],
      ],
    );
  }
}

Widget _trend(String title, List<num> series, String unit, Color tint) {
  final max = series.fold<num>(1, math.max);
  return Padding(
    padding: const EdgeInsets.only(bottom: 16),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text('$title · $unit', style: muted),
        gap(6),
        Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            for (final (i, n) in series.indexed)
              Expanded(
                child: Column(
                  children: [
                    Text(
                      _healthValue(n),
                      style: const TextStyle(fontWeight: FontWeight.w700),
                    ),
                    gap(6),
                    Container(
                      height: 5 + 54 * n / max,
                      margin: const EdgeInsets.symmetric(horizontal: 4),
                      decoration: BoxDecoration(
                        color: tint.withValues(alpha: .5 + i * .15),
                        borderRadius: BorderRadius.circular(8),
                      ),
                    ),
                    gap(4),
                    Text(i == 3 ? 'Latest' : '−${3 - i} wk', style: muted),
                  ],
                ),
              ),
          ],
        ),
      ],
    ),
  );
}

class _StrengthTrend extends StatefulWidget {
  const _StrengthTrend(this.names, this.data, this.unit, this.factor);
  final List<String> names;
  final Map<String, List<double>> data;
  final String unit;
  final double factor;
  @override
  State<_StrengthTrend> createState() => _StrengthTrendState();
}

class _StrengthTrendState extends State<_StrengthTrend> {
  String? movement;
  @override
  Widget build(BuildContext context) {
    final selected = widget.names.contains(movement)
        ? movement!
        : widget.names.first;
    return Column(
      children: [
        DropdownButton<String>(
          value: selected,
          isExpanded: true,
          items: [
            for (final n in widget.names)
              DropdownMenuItem(
                value: n,
                child: Text(n, maxLines: 1, overflow: TextOverflow.ellipsis),
              ),
          ],
          onChanged: (v) => setState(() => movement = v),
        ),
        _trend(
          'Heaviest recorded set',
          widget.data[selected]!.map((n) => n * widget.factor).toList(),
          widget.unit,
          mint,
        ),
      ],
    );
  }
}

class _MovementShelf extends StatefulWidget {
  const _MovementShelf(
    this.catalog,
    this.history,
    this.preview,
    this.add,
    this.scan,
  );
  final GymCatalog catalog;
  final GymHistory history;
  final ValueChanged<Json> preview, add;
  final VoidCallback? scan;
  @override
  State<_MovementShelf> createState() => _MovementShelfState();
}

class _MovementShelfState extends State<_MovementShelf> {
  String query = '', target = '', kit = '', level = '';
  int page = 0;
  static const size = 12;

  Widget filter(
    String prompt,
    String active,
    List<String> values,
    ValueChanged<String> select,
  ) => DropdownButton<String>(
    value: active,
    isExpanded: true,
    items: [
      DropdownMenuItem(value: '', child: Text(prompt)),
      for (final v in values)
        DropdownMenuItem(
          value: v,
          child: Text(v, maxLines: 1, overflow: TextOverflow.ellipsis),
        ),
    ],
    onChanged: (v) => setState(() {
      page = 0;
      select(v ?? '');
    }),
  );
  @override
  Widget build(BuildContext context) {
    final c = widget.catalog;
    final found = c.movements
        .where(
          (e) =>
              (target.isEmpty ||
                  (e['primaryMuscles'] as List).contains(target)) &&
              (kit.isEmpty || (e['requires'] as List).contains(kit)) &&
              (level.isEmpty || e['level'] == level) &&
              (query.isEmpty || GymCatalog.matches(e, query)),
        )
        .toList();
    final pages = math.max(1, (found.length / size).ceil());
    Widget controls() => Row(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        IconButton(
          tooltip: 'Previous exercises',
          onPressed: page > 0 ? () => setState(() => page--) : null,
          icon: const Icon(Icons.chevron_left),
        ),
        Flexible(
          child: Text(
            '${found.length} results · ${page + 1}/$pages',
            style: muted,
          ),
        ),
        IconButton(
          tooltip: 'Next exercises',
          onPressed: page < pages - 1 ? () => setState(() => page++) : null,
          icon: const Icon(Icons.chevron_right),
        ),
      ],
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          '${c.movements.length} movements + ${c.paced} tempo variations',
          style: muted,
        ),
        gap(12),
        Row(
          children: [
            Expanded(
              child: TextField(
                decoration: const InputDecoration(
                  prefixIcon: Icon(Icons.search),
                  hintText: 'Exercise or machine',
                ),
                onChanged: (v) => setState(() {
                  query = v.trim();
                  page = 0;
                }),
              ),
            ),
            IconButton(
              tooltip: 'Identify a machine',
              onPressed: widget.scan,
              icon: const Icon(Icons.document_scanner_outlined),
            ),
          ],
        ),
        gap(8),
        LayoutBuilder(
          builder: (context, b) => Wrap(
            spacing: 12,
            children: [
              for (final f in [
                filter('Muscle', target, c.muscles, (v) => target = v),
                filter('Equipment', kit, c.gear, (v) => kit = v),
                filter('Level', level, [
                  'beginner',
                  'intermediate',
                  'expert',
                ], (v) => level = v),
              ])
                SizedBox(
                  width: b.maxWidth > 500
                      ? (b.maxWidth - 24) / 3
                      : (b.maxWidth - 12) / 2,
                  child: f,
                ),
            ],
          ),
        ),
        _MusclePicker(
          target,
          (m) => setState(() {
            target = m == target ? '' : m;
            page = 0;
          }),
          widget.history.groups,
        ),
        if (found.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 20),
            child: Text(
              'No matching movements. Try another muscle or clear a filter.',
            ),
          )
        else ...[
          controls(),
          LayoutBuilder(
            builder: (context, b) {
              final columns = b.maxWidth >= 880
                  ? 3
                  : b.maxWidth >= 550
                  ? 2
                  : 1;
              return Wrap(
                spacing: 12,
                runSpacing: 12,
                children: [
                  for (final item in found.skip(page * size).take(size))
                    SizedBox(
                      width: (b.maxWidth - (columns - 1) * 12) / columns,
                      child: Material(
                        color: dim.withValues(alpha: .075),
                        borderRadius: BorderRadius.circular(18),
                        child: InkWell(
                          borderRadius: BorderRadius.circular(18),
                          onTap: () => widget.preview(item),
                          child: Padding(
                            padding: const EdgeInsets.fromLTRB(10, 12, 2, 12),
                            child: Row(
                              children: [
                                SizedBox(
                                  width: b.maxWidth < 300 ? 42 : 66,
                                  height: 74,
                                  child: _GymThumbnail(item),
                                ),
                                gapX(10),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        item['name'],
                                        style: const TextStyle(
                                          fontSize: 14,
                                          fontWeight: FontWeight.w700,
                                        ),
                                        maxLines: 3,
                                        overflow: TextOverflow.ellipsis,
                                      ),
                                      gap(6),
                                      Text(
                                        '${item["equipment"]} · ${item["level"]}',
                                        style: muted,
                                      ),
                                      if (item['tempo'] != null)
                                        Text(
                                          'Tempo available',
                                          style: muted.copyWith(color: mint),
                                        ),
                                    ],
                                  ),
                                ),
                                IconButton(
                                  tooltip: 'Add to today',
                                  onPressed: () => widget.add(item),
                                  icon: const Icon(Icons.add_circle_outline),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              );
            },
          ),
          if (pages > 1) controls(),
        ],
        const _GymCredits(),
      ],
    );
  }
}

class _GymCredits extends StatelessWidget {
  const _GymCredits();
  @override
  Widget build(BuildContext context) => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    title: Text('Exercise sources', style: muted),
    children: [
      Text(
        'Open Exercises Dataset by Laurent Wu. LifeOS adapted names, equipment, muscle groups, difficulty and tempo cues. The original illustrations are unchanged.',
        style: muted,
      ),
      for (final e in const {
        'Open Exercises Dataset': _openExercises,
        'CC BY 4.0': 'https://creativecommons.org/licenses/by/4.0/',
        'Free Exercise DB · yuhonas':
            'https://github.com/yuhonas/free-exercise-db',
      }.entries)
        TextButton(
          onPressed: () async {
            try {
              if (await links.launchUrl(
                Uri.parse(e.value),
                mode: links.LaunchMode.externalApplication,
              )) {
                return;
              }
            } catch (_) {}
            if (context.mounted) notice(context, e.value);
          },
          child: Text(e.key),
        ),
    ],
  );
}
