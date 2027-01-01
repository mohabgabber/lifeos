part of 'main.dart';

const _healthPlatform = MethodChannel('lifeos/health');
const _healthMetrics = {
  'steps': 'steps',
  'water': 'ml',
  'kcal': 'kcal',
  'exercise': 'min',
  'distance': 'km',
  'active kcal': 'kcal',
  'sleep': 'h',
  'heart': 'bpm',
  'weight': 'kg',
  'body fat': '%',
  'protein': 'g',
  'carbs': 'g',
  'fat': 'g',
};
const _healthTypes = [
  'steps',
  'water',
  'meal',
  'workout',
  'sleep',
  'weight',
  'measurement',
  'body fat',
  'custom',
  'routine',
  'recipe',
];
String _healthLabel(String s) =>
    s.isEmpty ? '' : s[0].toUpperCase() + s.substring(1);
String _healthValue(dynamic value) => value == null
    ? '—'
    : number(value).toStringAsFixed(1).replaceFirst(RegExp(r'\.0$'), '');
String _healthDate(DateTime d) => d.toIso8601String().substring(0, 10);
Json _mealInfo(Json e) {
  final out = <String, dynamic>{
    'kcal': 0.0,
    'carbs': 0.0,
    'protein': 0.0,
    'fat': 0.0,
    'grams': 0.0,
    'ml': 0.0,
  };
  for (final f in rows(e['meal'])) {
    final unit = number(f['ml']) > 0 ? 'ml' : 'grams';
    final g = number(f[unit]) * number(e['servings']);
    out[unit] += g;
    for (final key in ['kcal', 'carbs', 'protein', 'fat']) {
      out[key] += g * number(f[key]) / 100;
    }
  }
  return out;
}

class NutritionSummary extends StatelessWidget {
  const NutritionSummary(
    this.values,
    this.onAdd, {
    this.targets = const {},
    super.key,
  });
  final Map<String, dynamic> values, targets;
  final ValueChanged<String> onAdd;

  @override
  Widget build(BuildContext context) => section('Meals and recipes', [
    gap(4),
    LayoutBuilder(
      builder: (context, bounds) {
        final scale = MediaQuery.textScalerOf(context).scale(14) / 14;
        final count = bounds.maxWidth >= 580 * scale
            ? 4
            : bounds.maxWidth >= 244 * scale
            ? 2
            : 1;
        final width = (bounds.maxWidth - 12 * (count - 1)) / count;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                for (final metric in [
                  ('kcal', 'Energy', amber),
                  ('protein', 'Protein', mint),
                  ('carbs', 'Carbs', blue),
                  ('fat', 'Fat', const Color(0xffc3a1ff)),
                ])
                  Container(
                    width: width,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 12,
                    ),
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(14),
                      gradient: LinearGradient(
                        colors: [
                          metric.$3.withValues(alpha: .14),
                          metric.$3.withValues(alpha: .045),
                        ],
                      ),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(metric.$2, style: muted),
                        gap(6),
                        Text(
                          '${_healthValue(values[metric.$1])} ${_healthMetrics[metric.$1]}',
                          style: Theme.of(context).textTheme.titleMedium
                              ?.copyWith(
                                fontWeight: FontWeight.w700,
                                color: metric.$3,
                              ),
                        ),
                        if (number(targets[metric.$1]) > 0) ...[
                          gap(10),
                          if (metric.$1 != 'kcal')
                            LinearProgressIndicator(
                              value:
                                  (number(values[metric.$1]) /
                                          number(targets[metric.$1]))
                                      .clamp(0.0, 1.0),
                              color: metric.$3,
                              borderRadius: BorderRadius.circular(6),
                            )
                          else
                            CircularProgressIndicator(
                              value:
                                  (number(values[metric.$1]) /
                                          number(targets[metric.$1]))
                                      .clamp(0.0, 1.0),
                              color: metric.$3,
                              backgroundColor: edge,
                            ),
                          gap(6),
                          Text(
                            '${_healthValue((number(targets[metric.$1]) - number(values[metric.$1])).abs())} ${_healthMetrics[metric.$1]} ${number(values[metric.$1]) > number(targets[metric.$1]) ? "over" : "left"}',
                            style: muted,
                          ),
                        ],
                      ],
                    ),
                  ),
              ],
            ),
            gap(18),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                for (final action in [
                  ('meal', Icons.add),
                  ('recipe', Icons.menu_book_outlined),
                  ('water', Icons.water_drop_outlined),
                  ('coffee', Icons.coffee_outlined),
                ])
                  SizedBox(
                    width: width,
                    child: action.$1 == 'meal'
                        ? actionButton(
                            'Meal',
                            action.$2,
                            () => onAdd(action.$1),
                          )
                        : OutlinedButton.icon(
                            onPressed: () => onAdd(action.$1),
                            icon: Icon(action.$2, size: 18),
                            label: Text(_t(_healthLabel(action.$1))),
                          ),
                  ),
              ],
            ),
          ],
        );
      },
    ),
  ]);
}

class _Health extends StatefulWidget {
  const _Health({
    this.initial = 'Overview',
    required this.api,
    required this.exit,
    required this.logout,
    required this.clear,
  });
  final String initial;
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  State<_Health> createState() => _HealthState();
}

class _HealthState extends State<_Health> with WidgetsBindingObserver {
  LedgerApi get api => widget.api;
  String selectedDay = _healthDate(DateTime.now()),
      zone = 'UTC',
      tab = 'Overview',
      metric = 'steps',
      view = 'loading',
      error = '',
      permission = 'unknown',
      query = '';
  Json grant = {}, snapshot = {}, form = {};
  List<Json> edits = [];
  int range = 30, generation = 0, snapshotRevision = 0;
  Timer? pulse;
  bool syncing = false, checking = false, readingSteps = false;
  bool scanningProduct = false;
  int? _offlineRevision;
  String autoMode = 'off';
  Future<void> automaticSteps() async {
    if (!active ||
        readingSteps ||
        syncing ||
        edits.isNotEmpty ||
        WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    readingSteps = true;
    final stamp = generation;
    bool valid() => active && generation == stamp;
    try {
      autoMode = await LedgerApi.storage.read(key: 'steps/$key') ?? 'off';
      if (autoMode == 'off' || !valid()) {
        return;
      }
      final result = await syncStepTotals(
        api: api,
        owner: key,
        mode: autoMode,
        entries: entries,
        valid: () =>
            valid() &&
            edits.isEmpty &&
            WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed,
      );
      if (!valid()) {
        return;
      }
      autoMode = result.mode;
      if (result.changed) {
        await load();
      }
    } on ApiFailure catch (e) {
      if ([401, 403, 423].contains(e.code)) {
        rethrow;
      }
    } on PlatformException {
      /* Retry when the phone provider is available. */
    } finally {
      readingSteps = false;
      if (valid()) {
        redraw();
      }
    }
  }

  Future<void> configureSteps() async {
    final f = <String, dynamic>{'source': autoMode};
    await privateSheet(
      context,
      'Automatic steps',
      (draw) => [
        pick(f, 'source', 'Step source', const {
          'off': 'Off',
          'phone': 'Phone sensor',
          'connect': 'Health Connect',
        }, (_) => draw()),
        Text(
          'The phone counts in the background from the time you enable it. Health Connect reads your combined daily total. Opening Health syncs totals to your private server. Choose one source to avoid double counting.',
          style: muted,
        ),
      ],
      () async {
        if (!active) {
          return;
        }
        final accepted = await _chooseCounter(key, f['source']);
        autoMode = accepted;
        if (accepted != f['source']) {
          throw const ApiFailure(
            'Permission or sensor unavailable. Try another source.',
          );
        }
      },
    );
    if (active) {
      await automaticSteps();
      redraw();
    }
  }

  bool get active => mounted && view == 'log' && api.token.isNotEmpty;
  List<Json> get entries => rows(snapshot['entries']);
  Json get currentProfile =>
      edits.where((t) => t['action'] == 'coach').lastOrNull?['profile']
          as Json? ??
      snapshot['profile'] as Json? ??
      {};
  Json get currentTargets =>
      edits.where((t) => t['action'] == 'targets').lastOrNull?['goals']
          as Json? ??
      snapshot['targets'] as Json? ??
      {};
  String get key => _activityKey(api, grant['member']);
  void redraw() {
    if (mounted) {
      setState(() {});
    }
  }

  Future<Json> call(String path, [Json? body]) =>
      api.post('v1/health/$path', body ?? {});
  Future<void> run(Future<void> Function() job) async {
    final rev = generation;
    try {
      await job();
    } catch (e) {
      if (!mounted || generation != rev) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && (e.code == 423 || e.code == 403) && active) {
        await lock();
        return;
      }
      error = reason(e);
      redraw();
    }
  }

  void acceptMealPhoto() {
    final dropped = workspaceMeal.value;
    if (!active || dropped == null) {
      return;
    }
    workspaceMeal.value = null;
    final file = File(dropped['path']);
    unawaited(
      run(() async {
        if (!await confirm(
              context,
              'Analyze this meal photo?',
              'Your meal photo settings apply, including optional cloud analysis. Review estimates before saving.',
              proceed: 'Analyze',
            ) ||
            !active) {
          return;
        }
        if (await file.length() > 12 * 1024 * 1024) {
          throw const ApiFailure('Choose a photo under 12 MiB.');
        }
        final bytes = await file.readAsBytes();
        if (!active) {
          return;
        }
        await edit('meal', droppedPhoto: bytes);
      }),
    );
  }

  @override
  void initState() {
    super.initState();
    tab = healthPages.containsKey(widget.initial) ? widget.initial : 'Overview';
    workspaceMeal.addListener(acceptMealPhoto);
    WidgetsBinding.instance.addObserver(this);
    unawaited(run(start));
    pulse = Timer.periodic(
      const Duration(seconds: 25),
      (_) => unawaited(run(check)),
    );
  }

  @override
  void didUpdateWidget(_Health oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!active) {
      return;
    }
    final jump = api.libraryJump;
    if (jump?['app'] == 'health' && jump?['kind'] == 'clockEntry') {
      api.libraryJump = null;
      clockEntry(jump!);
      return;
    }
    if (jump?['app'] != 'health' ||
        !['sleep', 'activity'].contains(jump?['kind'])) {
      return;
    }
    api.libraryJump = null;
    tab = jump?['kind'] == 'sleep' ? 'Trends' : 'Activity';
    if (tab == 'Trends') {
      metric = 'sleep';
    }
    query = '';
    final day = DateTime.tryParse(jump?['archive'] ?? '');
    if (day != null &&
        !day.isAfter(DateTime.now()) &&
        selectedDay != _healthDate(day)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active) {
          unawaited(run(() => load(day: _healthDate(day))));
        }
      });
    }
  }

  void clockEntry(Json jump) {
    final stamp = generation;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!active ||
          stamp != generation ||
          api.obscured.value ||
          number(jump['until']) < DateTime.now().millisecondsSinceEpoch) {
        return;
      }
      final end = DateTime.tryParse(jump['archive'] ?? '');
      final type = jump['entryType'];
      if (end == null ||
          end.isAfter(DateTime.now().add(const Duration(minutes: 1))) ||
          !['workout', 'meal'].contains(type)) {
        return;
      }
      unawaited(
        run(() async {
          if (selectedDay != _healthDate(end)) {
            await load(day: _healthDate(end));
          }
          if (!active || stamp != generation) {
            return;
          }
          final String? clock = jump['clockSession'];
          if (type == 'workout' && clock != null) {
            final start = end.subtract(
              Duration(minutes: number(jump['minutes']).round().clamp(1, 1440)),
            );
            final workouts = entries.where(
              (e) =>
                  e['entry']?['type'] == 'workout' &&
                  e['entry']?['source'] == 'manual',
            );
            final existing = workouts
                .where((e) => e['entry']['clockSession'] == clock)
                .firstOrNull;
            if (existing != null) {
              await edit('workout', row: existing);
              return;
            }
            final overlaps = workouts.where((row) {
              final e = row['entry'];
              final a = DateTime.tryParse(e['at'] ?? ''),
                  b = DateTime.tryParse(e['end'] ?? '');
              return e['clockSession'] == null &&
                  a != null &&
                  b != null &&
                  a.isBefore(end) &&
                  b.isAfter(start);
            }).toList();
            if (!mounted) {
              return;
            }
            if (overlaps.isNotEmpty) {
              final choice = await showDialog<int>(
                context: context,
                builder: (ctx) => SimpleDialog(
                  title: const Text('This time overlaps a workout'),
                  children: [
                    const Padding(
                      padding: EdgeInsets.symmetric(horizontal: 24),
                      child: Text(
                        'Choose an existing workout to link without adding minutes. Review and save the entry to confirm.',
                      ),
                    ),
                    for (int i = 0; i < overlaps.length; i++)
                      SimpleDialogOption(
                        onPressed: () => Navigator.pop(ctx, i),
                        child: Text(
                          '${overlaps[i]['entry']['name']} · ${number(overlaps[i]['entry']['value']).round()} min',
                        ),
                      ),
                    SimpleDialogOption(
                      onPressed: () => Navigator.pop(ctx, -1),
                      child: const Text('Log a separate workout'),
                    ),
                    SimpleDialogOption(
                      onPressed: () => Navigator.pop(ctx),
                      child: const Text('Cancel'),
                    ),
                  ],
                ),
              );
              if (!active ||
                  choice == null ||
                  stamp != generation ||
                  api.obscured.value) {
                return;
              }
              if (choice >= 0) {
                await edit(
                  'workout',
                  row: overlaps[choice],
                  clockSession: clock,
                );
                return;
              }
            }
          }
          await edit(
            type,
            clockSession: clock,
            clockEnd: end,
            copy: type == 'workout'
                ? {'value': number(jump['minutes']).round().clamp(1, 1440)}
                : null,
          );
        }),
      );
    });
  }

  Future<void> start() async {
    final rev = generation;
    error = '';
    view = 'loading';
    redraw();
    if (!alongsideFinance(context)) {
      await api.post('v1/security/lock', {});
    }
    final auth = await call('access');
    if (!mounted || rev != generation) {
      return;
    }
    grant = auth;
    if (grant['locked'] == true) {
      view = 'locked';
      redraw();
      return;
    }
    try {
      final id = windowsClient
          ? api.preferences.value['timeZone'] as String?
          : await _healthPlatform
                .invokeMethod<String>('zone')
                .timeout(const Duration(seconds: 2));
      if (id != null &&
          id.isNotEmpty &&
          !id.startsWith('GMT+') &&
          !id.startsWith('GMT-')) {
        zone = id;
      }
    } on Object {
      zone = 'UTC';
    }
    final raw = await LedgerApi.storage.read(key: key);
    if (!mounted || rev != generation) {
      return;
    }
    edits = raw == null ? [] : rows(jsonDecode(raw)).toList();
    final jump = api.libraryJump?['app'] == 'health' ? api.libraryJump : null;
    if (jump != null) {
      api.libraryJump = null;
    }
    final at = DateTime.tryParse(jump?['archive'] ?? '');
    if (at != null && !at.isAfter(DateTime.now())) {
      selectedDay = _healthDate(at);
      if (jump?['kind'] == 'sleep') {
        tab = 'Trends';
        metric = 'sleep';
      } else if (jump?['kind'] == 'activity') {
        tab = 'Activity';
      } else {
        tab = (jump?['title'] ?? '').toString().startsWith('Mood')
            ? 'Wellbeing'
            : 'Overview';
      }
    }
    await load();
    if (!mounted || rev != generation) {
      return;
    }
    view = 'log';
    redraw();
    acceptMealPhoto();
    if (jump?['kind'] == 'clockEntry') {
      clockEntry(jump!);
    } else if (jump != null) {
      final row = entries.where((x) => x['id'] == jump['id']).firstOrNull;
      if (row != null) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && active && rev == generation) {
            unawaited(run(() => edit(row['entry']['type'], row: row)));
          }
        });
      }
    }
    await sync();
    await automaticSteps();
  }

  Future<void> load({String? day}) async {
    final rev = generation, serial = ++snapshotRevision;
    final requested = day ?? selectedDay;
    final cache = 'health.overview.$key';
    Json data;
    try {
      data = await call('snapshot', {
        'day': requested,
        'zone': zone,
        'days': range,
      });
      if (data['targets'] is! Json ||
          data['version'] is! int ||
          data['entries'] is! List) {
        throw const ApiFailure(
          'Your Health data was incomplete. Refresh to try again.',
        );
      }
    } on ApiFailure catch (e) {
      if (!e.network ||
          snapshot.isNotEmpty ||
          !mounted ||
          rev != generation ||
          serial != snapshotRevision) {
        rethrow;
      }
      final raw = await LedgerApi.storage.read(key: cache);
      if (raw == null ||
          DateTime.parse(grant['expiresAt']).isBefore(DateTime.now())) {
        rethrow;
      }
      data = jsonDecode(raw) as Json;
      if (rows(data['days']).isNotEmpty && data['cacheDay'] != requested) {
        data['days'] = [];
      }
      data['savedOnly'] = true;
      error = 'Offline · Showing your last saved profile and targets.';
    }
    if (!mounted || rev != generation || serial != snapshotRevision) {
      return;
    }
    selectedDay = requested;
    data.remove('key');
    rows(
      data['entries'],
    ).sort((a, b) => (b['entry']['at'] as String).compareTo(a['entry']['at']));
    snapshot = data;
    redraw();
    if (data['savedOnly'] != true) {
      final summaryData = <String, dynamic>{
        for (final k in [
          'targets',
          'body',
          'profile',
          'profileVersion',
          'version',
          'goalHistory',
          'days',
          'kitchen',
        ])
          if (data.containsKey(k)) k: data[k],
        'cacheDay': requested,
        'entries': rows(data['entries'])
            .where(
              (r) => const [
                'meal',
                'recipe',
                'water',
              ].contains(r['entry']['type']),
            )
            .toList(),
        'records': {},
      };
      final revision = _kitchenRevision(summaryData);
      if (revision == _offlineRevision) return;
      try {
        final summary =
            rows(summaryData['entries']).length +
                    rows(summaryData['kitchen']).length >
                80
            ? await compute(_encodeKitchen, summaryData)
            : _encodeKitchen(summaryData);
        if (!mounted || rev != generation || serial != snapshotRevision) return;
        await api.exclusiveStorage(
          () => LedgerApi.storage.write(key: cache, value: summary),
        );
        _offlineRevision = revision;
      } catch (_) {}
    }
  }

  Future<void> check() async {
    if (!active || checking) {
      return;
    }
    if (DateTime.parse(grant['expiresAt']).isBefore(DateTime.now())) {
      await lock();
      return;
    }
    checking = true;
    try {
      final g = await call('access');
      if (!active) {
        return;
      }
      if (g['member'] != grant['member'] ||
          g['device'] != grant['device'] ||
          g['locked'] == true ||
          g['pinEnabled'] != grant['pinEnabled']) {
        await lock();
        return;
      }
      await sync();
      if (mounted &&
          active &&
          edits.isEmpty &&
          !syncing &&
          TickerMode.valuesOf(context).enabled &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        await load();
      }
      await automaticSteps();
    } on ApiFailure catch (e) {
      if (!e.network) {
        rethrow;
      }
    } finally {
      checking = false;
    }
  }

  Future<void> lock() async {
    if (!mounted) {
      return;
    }
    generation++;
    view = 'locked';
    snapshot = {};
    edits = [];
    form = {};
    query = '';
    error = '';
    if (widget.clear != null) {
      widget.clear!();
    } else {
      Navigator.of(context).popUntil((r) => r.isFirst);
    }
    redraw();
    try {
      await call('lock');
    } on Object {
      // Keep the local view locked even when the network is unavailable.
    }
    if (mounted && grant['pinEnabled'] != true) {
      await run(start);
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!active) {
      return;
    }
    if (state == AppLifecycleState.resumed) {
      unawaited(run(check));
      unawaited(checkPermission());
    }
  }

  @override
  void dispose() {
    workspaceMeal.removeListener(acceptMealPhoto);
    generation++;
    pulse?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    if (grant['pinEnabled'] == true && active) {
      unawaited(call('lock').then<void>((_) {}).catchError((_) {}));
    }
    super.dispose();
  }

  Future<void> persist() async {
    final id = key, data = jsonEncode(edits);
    await api.exclusiveStorage(
      () => LedgerApi.storage.write(key: id, value: data),
    );
    redraw();
  }

  Future<void> submit(Json task) async {
    if (!active) {
      return;
    }
    edits.add(task);
    try {
      await persist();
    } catch (_) {
      edits.remove(task);
      rethrow;
    }
    await sync();
  }

  Future<void> sync() async {
    if (!active || syncing || edits.isEmpty) {
      return;
    }
    syncing = true;
    final stamp = generation;
    try {
      int retries = 0;
      while (edits.isNotEmpty && active && stamp == generation) {
        final task = edits.first,
            body = Json.of(task)
              ..remove('action')
              ..remove('_base');
        try {
          if (task['action'] == 'undoMeal') {
            await load();
            if (!active || stamp != generation) {
              return;
            }
            final row = entries
                .where((r) => r['entry']['external'] == task['external'])
                .firstOrNull;
            if (row != null && row['version'] == 1) {
              await call('erase', {
                'id': row['id'],
                'version': 1,
                'confirm': true,
              });
            }
          } else {
            await call(task['action'], body);
            if (active &&
                stamp == generation &&
                body['entry']?['type'] == 'water' &&
                body['id'] == null &&
                _companion.host?.api == api) {
              final at = DateTime.tryParse(body['entry']['at'] ?? '');
              if (at != null &&
                  DateTime.now().difference(at).inMinutes.abs() <= 15) {
                unawaited(_wellbeing.logged('water'));
              }
            }
          }
        } on ApiFailure catch (e) {
          if (!active || stamp != generation) {
            return;
          }
          if (e.network) {
            error = 'Saved on this device. Reconnect to sync.';
            redraw();
            return;
          }
          if (e.code == 409) {
            if (++retries > 3) {
              error = 'Your edits are saved here. Sync will retry after the other device finishes.';
              redraw();
              return;
            }
            await load();
            if (!mounted || !active) {
              return;
            }
            if (task['action'] == 'targets' || task['action'] == 'coach') {
              final profile = task['action'] == 'coach';
              final field = profile ? 'profile' : 'goals';
              final local = Json.of(task[field]),
                  server = Json.of(
                    snapshot[profile ? 'profile' : 'targets'] ?? {},
                  );
              final base = task['_base'] as Json?;
              final changed = {
                ...local.keys,
                ...?base?.keys,
              }.where((k) => base == null || local[k] != base[k]);
              final conflicts = changed
                  .where(
                    (k) =>
                        server[k] != local[k] &&
                        (base == null || server[k] != base[k]),
                  )
                  .toList();
              if (conflicts.isNotEmpty &&
                  !await confirm(
                    context,
                    'Review changed goals',
                    conflicts
                        .map(
                          (k) =>
                              '${_healthLabel(k)}  ·  Here ${local[k] ?? "cleared"}  /  Server ${server[k] ?? "cleared"}',
                        )
                        .join('\n'),
                    proceed: 'Use my changes',
                  )) {
                error = 'Your edits are saved here for review.';
                redraw();
                return;
              }
              task['_base'] = Json.of(server);
              for (final k in changed) {
                if (local.containsKey(k)) {
                  server[k] = local[k];
                } else {
                  server.remove(k);
                }
              }
              task[field] = server;
              if (!profile) {
                task['clearGoals'] = (task['_base'] as Json).keys
                    .where((k) => !server.containsKey(k))
                    .toList();
              }
              task['version'] =
                  snapshot[profile ? 'profileVersion' : 'version'] ?? 0;
              await persist();
              continue;
            }
            final remote = entries
                .where((x) => x['id'] == task['id'])
                .firstOrNull;
            if (remote != null &&
                task['entry'] != null &&
                await confirm(
                  context,
                  'Newer entry on server',
                  'Replace ${remote['entry']['name']} with this pending change?',
                  proceed: 'Replace',
                )) {
              task['version'] = remote['version'];
              await persist();
              continue;
            }
            if (!mounted ||
                !await confirm(
                  context,
                  'Keep server entry?',
                  'Discard the pending change on this device?',
                  proceed: 'Discard',
                )) {
              return;
            }
          } else if (e.code == 400 || e.code == 413) {
            edits.remove(task);
            await persist();
            rethrow;
          } else if (e.code != 404 || task['action'] != 'erase') {
            rethrow;
          }
        }
        if (!active || stamp != generation) {
          return;
        }
        retries = 0;
        edits.remove(task);
        await persist();
      }
      if (active && stamp == generation) {
        error = '';
        await load();
      }
    } finally {
      syncing = false;
      redraw();
    }
  }

  Future<Json> checkPermission([String action = 'status']) async {
    Json result;
    try {
      result =
          await _healthPlatform.invokeMapMethod<String, dynamic>(action, {
            'day': selectedDay,
          }) ??
          {};
    } on Object {
      result = {'state': 'unavailable'};
    }
    if (active) {
      permission = result['state'] ?? 'unsupported';
      redraw();
    }
    return result;
  }

  Future<void> readSteps() async {
    var result = await checkPermission();
    if (!active) {
      return;
    }
    if (result['state'] == 'denied') {
      result = await checkPermission('authorize');
    }
    if (!active || result['state'] != 'granted') {
      return;
    }
    final data = await checkPermission('read');
    if (!mounted || !active || data['state'] != 'granted') {
      return;
    }
    if (data['steps'] == null) {
      notice(
        context,
        'No steps available for this day. You can log them manually.',
      );
      return;
    }
    final prior = entries
        .where(
          (x) =>
              x['entry']['external'] == data['external'] &&
              x['entry']['source'] == 'Health Connect',
        )
        .firstOrNull;
    if (!await confirm(
      context,
      'Import ${data['steps']} steps?',
      '$selectedDay · ${data['zone']}. Save the combined daily total to your private server. A newer total replaces any previous import for this date and zone.',
      proceed: 'Import',
    )) {
      return;
    }
    if (!active || (await checkPermission())['state'] != 'granted') {
      return;
    }
    await submit({
      'action': 'save',
      'id': ?prior?['id'],
      'version': prior?['version'] ?? 0,
      'confirm': true,
      'entry': {
        'type': 'steps',
        'name': 'Steps',
        'mode': 'sensor',
        'source': 'Health Connect',
        'external': data['external'],
        'value': data['steps'],
        'at': data['at'],
        'end': data['end'],
        'zone': data['zone'],
      },
    });
  }

  Future<void> selectDay(String next) async {
    if (next == selectedDay ||
        next.compareTo(_healthDate(DateTime.now())) > 0) {
      return;
    }
    await load(day: next);
  }

  Widget daySelector() {
    final day = DateTime.parse(selectedDay), now = DateTime.now();
    final today = DateUtils.isSameDay(now, day);
    final label = today
        ? 'Today'
        : DateUtils.isSameDay(day, _dyDay(now, -1))
        ? 'Yesterday'
        : DateFormat.yMMMd().format(day);
    return Row(
      children: [
        IconButton(
          tooltip: 'Previous day',
          onPressed: () => run(() => selectDay(_healthDate(_dyDay(day, -1)))),
          icon: const Icon(Icons.chevron_left),
        ),
        Expanded(
          child: TextButton.icon(
            icon: const Icon(Icons.calendar_today_outlined, size: 17),
            label: Text(label),
            onPressed: () async {
              final next = await showDatePicker(
                context: context,
                initialDate: day,
                firstDate: DateTime(1900),
                lastDate: DateTime.now(),
              );
              if (next != null && active) {
                await run(() => selectDay(_healthDate(next)));
              }
            },
          ),
        ),
        if (!today)
          IconButton(
            tooltip: 'Return to today',
            icon: const Icon(Icons.today_outlined),
            onPressed: () => run(() => selectDay(_healthDate(now))),
          ),
        IconButton(
          tooltip: 'Next day',
          onPressed: today
              ? null
              : () => run(() => selectDay(_healthDate(_dyDay(day, 1)))),
          icon: const Icon(Icons.chevron_right),
        ),
      ],
    );
  }

  Widget _healthTile(
    String metric,
    String kind,
    IconData icon,
    Color shade,
    Json values,
    Json targets,
  ) {
    final actual = number(values[metric]);
    final target = number(targets[metric]);
    final theme = Theme.of(context);
    final ink = theme.brightness == Brightness.dark
        ? shade
        : Color.lerp(shade, Colors.black, .48)!;
    return Material(
      clipBehavior: Clip.antiAlias,
      borderRadius: BorderRadius.circular(21),
      color: theme.colorScheme.surfaceContainerLow,
      child: Ink(
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topRight,
            end: Alignment.bottomLeft,
            colors: [
              shade.withValues(alpha: .18),
              shade.withValues(alpha: .025),
            ],
          ),
        ),
        child: InkWell(
          onTap: () => setState(() {
            this.metric = metric;
            tab = 'Trends';
            query = '';
          }),
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    SizedBox.square(
                      dimension: 36,
                      child: Stack(
                        alignment: Alignment.center,
                        children: [
                          if (target > 0)
                            Positioned.fill(
                              child: TweenAnimationBuilder<double>(
                                tween: Tween(
                                  begin: 0.0,
                                  end: (actual / target).clamp(0, 1).toDouble(),
                                ),
                                duration:
                                    MediaQuery.disableAnimationsOf(context)
                                    ? Duration.zero
                                    : const Duration(milliseconds: 460),
                                builder: (_, value, child) =>
                                    CircularProgressIndicator(
                                      value: value,
                                      color: ink,
                                      backgroundColor: ink.withValues(
                                        alpha: .15,
                                      ),
                                      strokeWidth: 3,
                                      strokeCap: StrokeCap.round,
                                    ),
                              ),
                            ),
                          Icon(icon, size: 19, color: ink),
                        ],
                      ),
                    ),
                    const Spacer(),
                    Icon(Icons.chevron_right, size: 18, color: ink),
                  ],
                ),
                gap(14),
                Text(
                  _healthLabel(metric),
                  style: theme.textTheme.labelLarge?.copyWith(color: ink),
                ),
                gap(3),
                Text(
                  values[metric] == null
                      ? '—'
                      : '${_healthValue(values[metric])} ${_healthMetrics[metric] ?? ''}',
                  style: theme.textTheme.titleLarge?.copyWith(
                    fontWeight: FontWeight.w800,
                    letterSpacing: -.6,
                  ),
                ),
                gap(5),
                Text(
                  target > 0
                      ? 'Goal ${_healthValue(target)} ${_healthMetrics[metric] ?? ''}'
                      : 'View trend',
                  style: muted,
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget dayChart(List<Json> days, Json values, Json targets) {
    final shown = days.reversed
        .take(tab == 'Trends' ? range : 7)
        .toList()
        .reversed;
    final peak = shown.fold<double>(
      1,
      (n, d) => math.max(n, number(d['values'][metric])),
    );
    final goal = number(targets[metric]);
    return Card(
      elevation: 0,
      margin: const EdgeInsets.symmetric(vertical: 8),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            DropdownButtonHideUnderline(
              child: DropdownButton<String>(
                value: metric,
                isExpanded: true,
                isDense: true,
                items: [
                  for (final k in {
                    metric,
                    ..._healthMetrics.keys,
                    for (final d in days) ...(d['values'] as Json).keys,
                  })
                    DropdownMenuItem(
                      value: k,
                      child: Text(
                        _healthLabel(k),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                ],
                onChanged: (v) {
                  if (v != null) {
                    setState(() => metric = v);
                  }
                },
              ),
            ),
            gap(6),
            Text(
              '${_healthValue(values[metric])} ${_healthMetrics[metric] ?? ""}',
              style: headline,
            ),
            if (tab == 'Trends')
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  icon: const Icon(Icons.track_changes_outlined),
                  onPressed: () => run(() => settings(selectedMetric: metric)),
                  label: Text(goal > 0 ? 'Edit target' : 'Set target'),
                ),
              ),
            if (goal > 0)
              Text(
                'Goal ${_healthValue(goal)} ${_healthMetrics[metric] ?? ""}',
                style: muted,
              ),
            gap(12),
            if (!shown.any((d) => d['values'][metric] != null))
              const Text('No readings in this period.')
            else
              LayoutBuilder(
                builder: (ctx, bounds) {
                  final layout = NativeLayout.of(ctx, bounds.maxWidth);
                  final perDay = layout.target * math.max(1.0, layout.scale);
                  return SingleChildScrollView(
                    key: PageStorageKey(('health-chart', tab, metric)),
                    scrollDirection: Axis.horizontal,
                    reverse: true,
                    child: SizedBox(
                      width: math.max(bounds.maxWidth, shown.length * perDay),
                      child: Row(
                        children: [
                          for (final d in shown)
                            Expanded(
                              child: Semantics(
                                button: true,
                                selected: d['day'] == selectedDay,
                                label:
                                    '${d["day"]} · ${_healthValue(d["values"][metric])} ${_healthMetrics[metric] ?? ""}',
                                child: Tooltip(
                                  excludeFromSemantics: true,
                                  message:
                                      '${d["day"]} · ${_healthValue(d["values"][metric])}',
                                  child: InkWell(
                                    onTap: () => run(() => selectDay(d['day'])),
                                    child: Column(
                                      mainAxisSize: MainAxisSize.min,
                                      children: [
                                        SizedBox(
                                          height: 90,
                                          child: Align(
                                            alignment: Alignment.bottomCenter,
                                            child: AnimatedContainer(
                                              duration:
                                                  MediaQuery.disableAnimationsOf(
                                                    context,
                                                  )
                                                  ? Duration.zero
                                                  : const Duration(
                                                      milliseconds: 200,
                                                    ),
                                              height:
                                                  d['values'][metric] == null
                                                  ? 0
                                                  : math.max(
                                                      2.0,
                                                      90 *
                                                          number(
                                                            d['values'][metric],
                                                          ) /
                                                          peak,
                                                    ),
                                              width: 24,
                                              decoration: BoxDecoration(
                                                borderRadius:
                                                    BorderRadius.circular(9),
                                                gradient: LinearGradient(
                                                  begin: Alignment.topCenter,
                                                  end: Alignment.bottomCenter,
                                                  colors:
                                                      d['day'] == selectedDay
                                                      ? [
                                                          mint,
                                                          const Color(
                                                            0xff21897b,
                                                          ),
                                                        ]
                                                      : [
                                                          blue.withValues(
                                                            alpha: .65,
                                                          ),
                                                          blue.withValues(
                                                            alpha: .2,
                                                          ),
                                                        ],
                                                ),
                                              ),
                                            ),
                                          ),
                                        ),
                                        gap(6),
                                        FittedBox(
                                          child: Text(
                                            DateFormat.E().format(
                                              DateTime.parse(d['day']),
                                            ),
                                            style: muted,
                                          ),
                                        ),
                                      ],
                                    ),
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ),
    );
  }

  final coachKey = GlobalKey<_LifeCoachState>();
  Future<void> healthSettings() async {
    if (nativeSupports(NativeService.stepSensor)) {
      await checkPermission();
    }
    if (!mounted || !active) {
      return;
    }
    await showAppSheet<void>(
      context: context,
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.all(18),
          children: [
            Text('Health settings', style: headline),
            gap(12),
            ListTile(
              title: const Text('Goals and profile'),
              leading: const Icon(Icons.track_changes),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.pop(ctx);
                unawaited(run(settings));
              },
            ),
            if (!windowsClient) ...[
              if (nativeSupports(NativeService.stepSensor) &&
                  grant['member'] is String)
                _WearablePanel(this),
              section('Automatic steps', [
                Material(
                  type: MaterialType.transparency,
                  child: ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: const Icon(Icons.directions_walk),
                    title: Text(switch (autoMode) {
                      'phone' => 'Phone sensor',
                      'connect' => 'Health Connect',
                      _ => 'Off',
                    }),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: () => run(configureSteps),
                  ),
                ),
              ]),
              section('Health Connect', [
                Text('Step access · $permission', style: labelStyle),
                gap(8),
                Text(
                  'Import a daily total once, or use automatic steps above.',
                  style: muted,
                ),
                gap(10),
                Wrap(
                  spacing: 8,
                  children: [
                    if (['granted', 'denied', 'unknown'].contains(permission))
                      actionButton(
                        'Review steps',
                        Icons.directions_walk,
                        () => run(readSteps),
                      ),
                    if (permission == 'granted')
                      TextButton(
                        onPressed: () => checkPermission('revoke'),
                        child: const Text('Revoke access'),
                      ),
                    TextButton(
                      onPressed: () => run(() => edit('steps')),
                      child: const Text('Manual steps'),
                    ),
                  ],
                ),
              ]),
            ],
          ],
        ),
      ),
    );
  }

  Future<void> choose() async {
    await showAppSheet<void>(
      context: context,
      builder: (ctx) => ListView(
        shrinkWrap: true,
        padding: const EdgeInsets.fromLTRB(18, 0, 18, 32),
        children: [
          Text('Quick log', style: headline),
          gap(14),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final choice in [
                ('Water', 'water', Icons.water_drop_outlined),
                ('Coffee', 'coffee', Icons.coffee),
                ('Meal', 'meal', Icons.restaurant_menu),
                (
                  windowsClient ? 'Enter barcode' : 'Scan barcode',
                  'barcode',
                  Icons.qr_code_scanner,
                ),
                ('Mood', 'mood', Icons.mood),
                ('Exercise', 'workout', Icons.fitness_center),
                ('Sleep', 'sleep', Icons.bed_outlined),
              ])
                ActionChip(
                  avatar: Icon(choice.$3, size: 18),
                  label: Text(choice.$1),
                  onPressed: () {
                    Navigator.pop(ctx);
                    if (choice.$2 == 'barcode') {
                      unawaited(run(() => barcode()));
                      return;
                    }
                    if (choice.$2 == 'mood') {
                      setState(() => tab = 'Wellbeing');
                      return;
                    }
                    if (choice.$2 == 'coffee') {
                      unawaited(
                        run(
                          () => edit(
                            'custom',
                            copy: {
                              'name': 'Coffee',
                              'value': 1,
                              'unit': 'cups',
                            },
                          ),
                        ),
                      );
                      return;
                    }
                    unawaited(run(() => edit(choice.$2)));
                  },
                ),
            ],
          ),
          gap(14),
          Text('Other entries', style: labelStyle),
          for (final type in _healthTypes.where(
            (x) => !['water', 'meal', 'workout', 'sleep'].contains(x),
          ))
            tile(Icons.add_circle_outline, _healthLabel(type), '', () {
              Navigator.pop(ctx);
              unawaited(run(() => edit(type)));
            }),
        ],
      ),
    );
  }

  Widget row(Json r) {
    final e = r['entry'] as Json;
    final type = e['type'] as String;
    final meal = type == 'meal' || type == 'recipe',
        routine = type == 'routine';
    final sub = meal
        ? '${_healthValue(_mealInfo(e)['kcal'])} kcal · ${_healthValue(_mealInfo(e)['protein'])} g protein'
        : '${_healthValue(e['value'])} ${e['unit']}';
    final at = DateTime.parse(e['at']).toLocal().toString().substring(0, 16);
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(e['name']),
      subtitle: Text(
        [
          sub,
          if (!routine && type != 'recipe') at,
          e['source'],
          if ((e['notes'] ?? '') != '') e['notes'],
        ].join(' · '),
      ),
      trailing: PopupMenuButton<String>(
        onSelected: (op) => run(() async {
          if (op == 'Use') {
            await edit(routine ? 'workout' : 'meal', copy: e);
          }
          if (op == 'Edit') {
            await edit(type, row: r);
          }
          if (op == 'Delete' &&
              mounted &&
              await confirm(context, 'Delete entry?', e['name']) &&
              active) {
            await submit({
              'action': 'erase',
              'id': r['id'],
              'version': r['version'],
              'confirm': true,
            });
          }
        }),
        itemBuilder: (_) => [
          for (final op in [
            if (routine || meal) 'Use',
            if (e['source'] == 'manual') 'Edit',
            'Delete',
          ])
            PopupMenuItem(value: op, child: Text(op)),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final days = rows(snapshot['days']);
    final today = days.lastOrNull;
    final ids = (today?['ids'] as List? ?? []).toSet();
    final values = today?['values'] as Json? ?? {};
    final targets = currentTargets;
    final records = snapshot['records'] as Json? ?? {};
    final list = entries.where((r) {
      final e = r['entry'];
      final template = ['routine', 'recipe'].contains(e['type']);
      if (tab == 'Overview') {
        return ids.contains(r['id']);
      }
      if (tab != 'Trends' && !template && !ids.contains(r['id'])) {
        return false;
      }
      if (tab == 'Activity' &&
          !['steps', 'workout', 'routine'].contains(e['type'])) {
        return false;
      }
      if (tab == 'Meals' &&
          !['recipe', 'meal', 'water'].contains(e['type']) &&
          e['name'] != 'Coffee') {
        return false;
      }
      return [
        e['name'],
        e['type'],
        e['barcode'],
        e['notes'],
      ].join(' ').toLowerCase().contains(query.toLowerCase());
    }).toList();
    List<Widget> dayEntries() => [
      if (tab != 'Overview' &&
          (tab == 'Trends' || list.length > 6 || query.isNotEmpty))
        TextField(
          key: ValueKey(tab),
          decoration: const InputDecoration(
            hintText: 'Search entries',
            prefixIcon: Icon(Icons.search),
          ),
          onChanged: (v) => setState(() => query = v),
        ),
      if (tab != 'Overview') gap(12),
      if (tab != 'Overview')
        section('Entries for this day', [
          if (!list.any((r) => ids.contains(r['id'])))
            empty('No entries for this day.'),
          for (final x in list.where((r) => ids.contains(r['id']))) row(x),
        ]),
      if (tab != 'Overview' && list.any((r) => !ids.contains(r['id'])))
        ExpansionTile(
          title: Text(tab == 'Trends' ? 'Earlier entries' : 'Saved routines'),
          children: [
            for (final x in list.where((r) => !ids.contains(r['id']))) row(x),
          ],
        ),
    ];
    return PopScope(
      canPop: false,
      child: workspacePage(
        workspace: 'health',
        reading: tab == 'Overview',
        bottomNavigationBar: appDock(
          widget.exit,
          active
              ? NavigationBar(
                  selectedIndex: healthPages.keys.toList().indexOf(tab),
                  onDestinationSelected: (index) {
                    setState(() {
                      tab = healthPages.keys.elementAt(index);
                      query = '';
                    });
                    if (tab == 'Activity') {
                      unawaited(checkPermission());
                    }
                  },
                  labelBehavior: NavigationDestinationLabelBehavior.alwaysHide,
                  destinations: [
                    for (final e in healthPages.entries)
                      NavigationDestination(
                        icon: Icon(e.value),
                        label: e.key == 'Meals'
                            ? 'Nutrition'
                            : e.key == 'Overview'
                            ? 'Today'
                            : e.key,
                      ),
                  ],
                )
              : null,
        ),
        appBar: AppBar(
          bottom: appUpdate(context),
          automaticallyImplyLeading: false,
          title: Row(
            children: [
              appIcon('health', size: 26),
              gapX(7),
              const Flexible(
                child: Text(
                  'Health',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
            ],
          ),
          actions: [
            ...appActions(context),
            if (active) ...[
              if (grant['pinEnabled'] == true)
                IconButton(
                  onPressed: lock,
                  tooltip: 'Lock Health',
                  icon: const Icon(Icons.lock_outline),
                ),
              IconButton(
                onPressed: () => run(healthSettings),
                tooltip: 'Health settings',
                icon: const Icon(Icons.settings_outlined),
              ),
              if (tab != 'Overview')
                IconButton(
                  onPressed: choose,
                  tooltip: 'Quick log',
                  icon: const Icon(Icons.add_circle_outline),
                ),
            ],
          ],
        ),
        body: SafeArea(
          top: false,
          child: !active
              ? Center(
                  child: ListView(
                    shrinkWrap: true,
                    padding: const EdgeInsets.all(20),
                    children: [
                      if (error != '') Text(error),
                      if (view == 'locked') ...[
                        input(
                          form,
                          'pin',
                          'Health PIN',
                          secret: true,
                          keyboard: TextInputType.number,
                        ),
                        actionButton(
                          'Unlock Health',
                          Icons.lock_open,
                          () => run(() async {
                            await call('unlock', form);
                            form = {};
                            await start();
                          }),
                        ),
                        TextButton(
                          onPressed: () => run(pinSettings),
                          child: const Text('Change Health PIN'),
                        ),
                      ] else if (error == '')
                        const Center(child: CircularProgressIndicator())
                      else
                        actionButton(
                          'Try again',
                          Icons.refresh,
                          () => run(start),
                        ),
                    ],
                  ),
                )
              : tab == 'Wellbeing'
              ? Column(
                  children: [
                    ListTile(
                      leading: const Icon(Icons.bed_outlined),
                      title: Text('Sleep · ${_healthValue(values['sleep'])} h'),
                      subtitle: Text(selectedDay),
                      onTap: () => setState(() {
                        tab = 'Trends';
                        metric = 'sleep';
                      }),
                      trailing: IconButton(
                        icon: const Icon(Icons.add),
                        tooltip: 'Log sleep',
                        onPressed: () => run(() => edit('sleep')),
                      ),
                    ),
                    Expanded(
                      child: _FocusAndWellbeing(
                        api: api,
                        logout: widget.logout,
                        clear: widget.clear,
                        wellbeing: true,
                      ),
                    ),
                  ],
                )
              : RefreshIndicator(
                  onRefresh: () => run(() async {
                    await sync();
                    await load();
                  }),
                  child: Align(
                    alignment: Alignment.topCenter,
                    child: ConstrainedBox(
                      constraints: BoxConstraints(
                        maxWidth: windowsClient
                            ? (tab == 'Overview' ? 1380 : 1040)
                            : double.infinity,
                      ),
                      child: ListView(
                        key: PageStorageKey(('health', tab)),
                        padding: NativeLayout.pageInsets(context, bottom: 50),
                        children: [
                          if (error != '')
                            ListTile(
                              title: Text(error),
                              trailing: IconButton(
                                onPressed: () {
                                  error = '';
                                  redraw();
                                },
                                icon: const Icon(Icons.close),
                              ),
                            ),
                          if (edits.isNotEmpty)
                            section('Pending changes', [
                              for (final v in edits)
                                tile(
                                  Icons.sync,
                                  v['entry']?['name'] ?? v['action'],
                                  'Tap to sync',
                                  () => run(sync),
                                ),
                            ]),
                          if (tab != 'Overview')
                            Padding(
                              padding: const EdgeInsets.symmetric(vertical: 10),
                              child: Text(
                                tab == 'Meals' ? 'Nutrition' : tab,
                                style: headline,
                              ),
                            ),
                          if (tab == 'Overview')
                            _HealthDawn(selector: daySelector(), onLog: choose)
                          else if (tab != 'Activity')
                            daySelector(),
                          if (tab == 'Trends') gap(16),
                          if (tab == 'Meals') ...[
                            gap(12),
                            _Kitchen(
                              this,
                              values,
                              list.where((r) => ids.contains(r['id'])).toList(),
                            ),
                          ],
                          if (tab == 'Trends') ...[
                            Wrap(
                              spacing: 8,
                              runSpacing: 8,
                              children: [
                                for (final n in [7, 14, 30, 90])
                                  ChoiceChip(
                                    label: Text('$n days'),
                                    selected: range == n,
                                    onSelected: (_) => run(() async {
                                      final before = range;
                                      range = n;
                                      try {
                                        await load();
                                      } on Object {
                                        range = before;
                                        rethrow;
                                      }
                                    }),
                                  ),
                              ],
                            ),
                            gap(10),
                            dayChart(days, values, targets),
                            gap(10),
                            _signals(snapshot, values),
                          ],
                          if (tab == 'Overview') ...[
                            _bodySummary(),
                            gap(16),
                            LayoutBuilder(
                              builder: (ctx, bounds) {
                                final coach = <Widget>[
                                  LifeProgress(
                                    api,
                                    health: true,
                                    zone: zone,
                                    unsent: edits.length,
                                    permission: permission,
                                    sync: () => run(sync),
                                    revision: jsonEncode(values),
                                  ),
                                  LifeCoach(
                                    api,
                                    key: coachKey,
                                    days,
                                    health: true,
                                    healthState: (
                                      profile: () => currentProfile,
                                      version: () => snapshot['profileVersion'],
                                      active: () => active,
                                      submit: submit,
                                      synced: () => edits.isEmpty,
                                    ),
                                    details: entries
                                        .where(
                                          (x) =>
                                              ids.contains(x['id']) &&
                                              [
                                                'workout',
                                                'meal',
                                              ].contains(x['entry']['type']),
                                        )
                                        .take(8)
                                        .map(
                                          (x) =>
                                              "${x['entry']['type']} ${x['entry']['name']}",
                                        )
                                        .toList(),
                                  ),
                                ];
                                final metrics = <Widget>[
                                  for (final pair in [
                                    [
                                      (
                                        'steps',
                                        'steps',
                                        Icons.directions_walk,
                                        mint,
                                      ),
                                      (
                                        'water',
                                        'water',
                                        Icons.water_drop_outlined,
                                        blue,
                                      ),
                                    ],
                                    [
                                      (
                                        'kcal',
                                        'meal',
                                        Icons.local_fire_department_outlined,
                                        amber,
                                      ),
                                      (
                                        'exercise',
                                        'workout',
                                        Icons.fitness_center_outlined,
                                        lilac,
                                      ),
                                    ],
                                  ])
                                    Padding(
                                      padding: const EdgeInsets.only(
                                        bottom: 10,
                                      ),
                                      child: Row(
                                        crossAxisAlignment:
                                            CrossAxisAlignment.start,
                                        children: [
                                          for (final item in pair) ...[
                                            if (item != pair.first) gapX(10),
                                            Expanded(
                                              child: _healthTile(
                                                item.$1,
                                                item.$2,
                                                item.$3,
                                                item.$4,
                                                values,
                                                targets,
                                              ),
                                            ),
                                          ],
                                        ],
                                      ),
                                    ),
                                  Row(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Expanded(
                                        child: _healthTile(
                                          'sleep',
                                          'sleep',
                                          Icons.bed_outlined,
                                          lilac,
                                          values,
                                          targets,
                                        ),
                                      ),
                                      gapX(10),
                                      Expanded(
                                        child: _healthTile(
                                          values['heart'] != null
                                              ? 'heart'
                                              : 'protein',
                                          'custom',
                                          values['heart'] != null
                                              ? Icons.favorite_outline
                                              : Icons.egg_outlined,
                                          coral,
                                          values,
                                          targets,
                                        ),
                                      ),
                                    ],
                                  ),
                                  dayChart(days, values, targets),
                                  gap(12),
                                ];
                                if (windowsClient &&
                                    bounds.maxWidth >= 1000 &&
                                    MediaQuery.textScalerOf(ctx).scale(14) <
                                        20) {
                                  return _deskWellbeing(metrics, [
                                    Padding(
                                      padding: const EdgeInsets.symmetric(
                                        horizontal: 16,
                                        vertical: 10,
                                      ),
                                      child: Text(
                                        'Health briefing',
                                        style: heading,
                                      ),
                                    ),
                                    ...coach,
                                  ]);
                                }
                                return Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: [...coach, ...metrics],
                                );
                              },
                            ),
                          ],
                          if (tab == 'Activity')
                            _GymStudio(
                              this,
                              dailyLog: Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: [
                                  _HealthPlan(
                                    this,
                                    meals: false,
                                    key: ValueKey(tab),
                                  ),
                                  gap(18),
                                  Text('Activity log', style: heading),
                                  daySelector(),
                                  gap(6),
                                  Row(
                                    children: [
                                      Expanded(
                                        child: _healthTile(
                                          'steps',
                                          'steps',
                                          Icons.directions_walk,
                                          mint,
                                          values,
                                          targets,
                                        ),
                                      ),
                                      gapX(10),
                                      Expanded(
                                        child: _healthTile(
                                          'exercise',
                                          'workout',
                                          Icons.fitness_center_outlined,
                                          lilac,
                                          values,
                                          targets,
                                        ),
                                      ),
                                    ],
                                  ),
                                  gap(10),
                                  if (nativeSupports(
                                        NativeService.stepSensor,
                                      ) &&
                                      permission == 'denied' &&
                                      autoMode == 'connect')
                                    ListTile(
                                      leading: const Icon(Icons.sync_problem),
                                      title: const Text(
                                        'Restore Health Connect access',
                                      ),
                                      onTap: () => run(healthSettings),
                                    ),
                                  Wrap(
                                    spacing: 10,
                                    children: [
                                      for (final type in ['workout', 'routine'])
                                        actionButton(
                                          _healthLabel(type),
                                          Icons.add,
                                          () => run(() => edit(type)),
                                        ),
                                    ],
                                  ),
                                  gap(14),
                                  if (records.isNotEmpty)
                                    section('Personal bests', [
                                      for (final item in records.entries)
                                        tile(
                                          Icons.emoji_events_outlined,
                                          item.key,
                                          _healthValue(item.value),
                                          null,
                                        ),
                                    ]),
                                  ...dayEntries(),
                                ],
                              ),
                            ),
                          if (tab != 'Meals' && tab != 'Activity')
                            ...dayEntries(),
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

class _HealthDawn extends StatelessWidget {
  const _HealthDawn({required this.selector, required this.onLog});
  final Widget selector;
  final VoidCallback onLog;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 12),
    child: ClipRRect(
      borderRadius: BorderRadius.circular(20),
      child: CustomPaint(
        key: const ValueKey('health-dawn'),
        painter: const _LakeAtDawn(),
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 330),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: const Color(0xb3091c30),
                    borderRadius: BorderRadius.circular(28),
                  ),
                  child: IconButtonTheme(
                    data: IconButtonThemeData(
                      style: IconButton.styleFrom(
                        foregroundColor: Colors.white,
                        disabledForegroundColor: Colors.white38,
                      ),
                    ),
                    child: TextButtonTheme(
                      data: TextButtonThemeData(
                        style: TextButton.styleFrom(
                          foregroundColor: Colors.white,
                        ),
                      ),
                      child: selector,
                    ),
                  ),
                ),
              ),
              const SizedBox(height: 36),
              FilledButton.icon(
                onPressed: onLog,
                icon: const Icon(Icons.add),
                label: const Text('Quick log'),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

// Paint in logical pixels so the sun stays round on both phone and desktop.
class _LakeAtDawn extends CustomPainter {
  const _LakeAtDawn();

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width, h = size.height;
    final sky = Offset.zero & size;
    final sun = Offset(w * .78, h * .48);
    final water = h * .62;
    final paint = Paint();
    void gradient(Rect area, List<Color> colors) {
      paint.shader = LinearGradient(
        begin: Alignment.topCenter,
        end: Alignment.bottomCenter,
        colors: colors,
      ).createShader(area);
      canvas.drawRect(area, paint);
      paint.shader = null;
    }

    gradient(sky, const [
      Color(0xff13213f),
      Color(0xff436584),
      Color(0xfff39a89),
      Color(0xfffbd997),
    ]);
    final glow = Rect.fromCircle(
      center: sun,
      radius: math.max(h * .84, w * .34),
    );
    paint.shader = const RadialGradient(
      colors: [Color(0xffffc67b), Color(0xbdfb8e83), Color(0x00bd6c97)],
      stops: [0, .32, 1],
    ).createShader(glow);
    canvas.drawRect(sky, paint);
    paint.shader = null;
    canvas.drawCircle(sun, h * .11, paint..color = const Color(0xffffeab7));

    void ridge(List<(double, double)> points, Color color) {
      final path = Path()..moveTo(0, water);
      for (final (x, y) in points) {
        path.lineTo(x * w, y * h);
      }
      path.lineTo(w, water);
      canvas.drawPath(path..close(), paint..color = color);
    }

    ridge(const [
      (0, .37),
      (.24, .44),
      (.36, .34),
      (.41, .40),
      (.45, .38),
      (.53, .48),
      (.57, .47),
      (.67, .56),
      (.78, .61),
      (.89, .49),
      (.92, .50),
      (1, .38),
    ], const Color(0xff675977));
    ridge(const [
      (0, .43),
      (.26, .38),
      (.38, .45),
      (.44, .44),
      (.59, .58),
      (.7, .62),
      (.83, .62),
      (.91, .54),
      (.94, .55),
      (1, .46),
    ], const Color(0xff385470));
    ridge(const [
      (0, .31),
      (.13, .46),
      (.22, .47),
      (.37, .56),
      (.43, .55),
      (.54, .62),
      (.87, .62),
      (.95, .57),
      (1, .54),
    ], const Color(0xff173e54));

    gradient(Rect.fromLTRB(0, water, w, h), const [
      Color(0xff5c96a3),
      Color(0xff1e596d),
      Color(0xff082538),
    ]);
    final ripple = math.Random(19);
    for (var i = 0; i < 115; i++) {
      final t = ripple.nextDouble();
      final x = sun.dx + (ripple.nextDouble() - .5) * h * (.13 + t * .72);
      final y = water + t * (h - water);
      final width = h * (.02 + ripple.nextDouble() * .17);
      paint.color = const Color(0xffffcf93).withValues(alpha: .82 - t * .74);
      canvas.drawOval(
        Rect.fromCenter(center: Offset(x, y), width: width, height: 1.5),
        paint,
      );
    }
    // Pine silhouettes and the near bank frame the reflection.
    final bank = Path()
      ..moveTo(0, h * .42)
      ..cubicTo(w * .24, h * .66, w * .37, h * .62, w * .66, h)
      ..lineTo(0, h)
      ..close();
    canvas.drawPath(bank, paint..color = const Color(0xff0c293c));
    final coast = Path()
      ..moveTo(w * .80, h)
      ..quadraticBezierTo(w * .91, h * .78, w, h * .74)
      ..lineTo(w, h)
      ..close();
    canvas.drawPath(coast, paint..color = const Color(0xff082135));
    for (var i = 0; i < 24; i++) {
      final t = i / 24;
      final x = w * (1 - t * .12);
      final y = h * (.76 + t * .13);
      final height = h * (.08 + ripple.nextDouble() * .32) * (1 - t * .83);
      for (var j = 0; j < 3; j++) {
        final r = height * (.087 + j * .035);
        final tip = y - height * (1 - j * .23);
        final pine = Path()
          ..moveTo(x, tip)
          ..lineTo(x + r, tip + height * .55)
          ..lineTo(x - r, tip + height * .55)
          ..close();
        canvas.drawPath(pine, paint);
      }
    }
    for (final (x, y, r) in [
      (sun.dx - h * .29, h * .42, 5.0),
      (sun.dx - h * .18, h * .34, 3.8),
      (sun.dx - h * .39, h * .36, 3.0),
    ]) {
      final wings = Path()
        ..moveTo(x - r, y - r * .4)
        ..quadraticBezierTo(x - r * .3, y - r * .38, x, y)
        ..quadraticBezierTo(x + r * .24, y - r * .56, x + r, y - r * .6);
      canvas.drawPath(
        wings,
        paint
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.3,
      );
    }
  }

  @override
  bool shouldRepaint(_LakeAtDawn oldDelegate) => false;
}
