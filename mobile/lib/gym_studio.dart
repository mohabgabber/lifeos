part of 'main.dart';

class _GymStudio extends StatefulWidget {
  const _GymStudio(this.health, {required this.dailyLog});
  final Widget dailyLog;
  final _HealthState health;
  @override
  State<_GymStudio> createState() => _GymStudioState();
}

class _GymStudioState extends State<_GymStudio> {
  final reps = TextEditingController(text: '10'),
      weight = TextEditingController();
  bool assisted = false;
  String program = 'Single muscle', recovery = 'Ready';
  Set<String> excluded = {};
  Json schedule = {}, machines = {};
  int completed = 0, expected = 0;
  String get suffix => assisted
      ? ' (assisted)'
      : each
      ? ' (per hand)'
      : '';
  Json locations = {}, setup = {};
  Json increments = {};
  String location = 'My gym';
  int effort = 0;
  bool timed = false, warmup = false;
  String machineKey(Json e) =>
      location == 'My gym' ? e['id'] : '$location/${e["id"]}';
  String station(Json e) => machines[machineKey(e)] ?? '';
  String label(Json e) =>
      e['name'] +
      (location == 'My gym' ? '' : ' · $location') +
      (station(e).isEmpty ? '' : ' · ${station(e)}') +
      suffix;
  String get currentKey =>
      live && index < plan.length ? '${label(plan[index])}/$timed/$warmup' : '';
  void _navigate(int value) => setState(() => pane = value);
  void _useDefaultMode() {
    final metrics = plan[index]['metrics'] as List? ?? [];
    timed = metrics.contains('duration');
    if (metrics.isNotEmpty && !metrics.contains('weight')) {
      weight.text = '0';
    }
  }

  void prefill() {
    weight.clear();
    reps.text = plannedReps.toString();
    effort = 0;
    if (!live || index >= plan.length) {
      return;
    }
    final e = plan[index];
    final fields = e['metrics'] as List? ?? [];
    if (timed) reps.text = '30';
    if (e['equipment'] == 'body only' ||
        (fields.isNotEmpty && !fields.contains('weight'))) {
      weight.text = '0';
    }
    if (['machine', 'cable'].contains(e['equipment']) && station(e).isEmpty) {
      return;
    }
    final target = label(e);
    final sorted =
        widget.health.entries
            .where((r) => r['entry']['type'] == 'workout')
            .toList()
          ..sort(
            (a, b) => '${b["entry"]["at"]}'.compareTo('${a["entry"]["at"]}'),
          );
    for (final item in [
      ...sets.reversed,
      for (final r in sorted) ...rows(r['entry']['sets']).toList().reversed,
    ]) {
      if (item['exercise'] != target ||
          (item['timed'] == true) != timed ||
          (item['warmup'] == true) != warmup) {
        continue;
      }
      weight.text = (number(item['load']) * (pounds ? 2.20462262 : 1))
          .toStringAsFixed(2);
      reps.text = item['reps'].toString();
      return;
    }
  }

  Future<void> chooseGym(String name) async {
    if (name == '+') {
      final input = await _describeHealth(
        context,
        'Add gym',
        'Give this gym a name',
      );
      if (input == null || !available) {
        return;
      }
      name = input.trim();
      if (name == '+' ||
          name.isEmpty ||
          utf8.encode(name).length > 48 ||
          locations.length >= 20) {
        setState(() => note = 'Choose a short name for up to 20 gyms.');
        return;
      }
    }
    if (!available || live) {
      return;
    }
    change(() {
      locations[location] = equipment.toList();
      location = name;
      equipment = Set<String>.from(locations[name] ?? []);
      plan = [];
      index = 0;
    });
  }

  Future<void> requestWorkout(List<String> names) async {
    final text = (await _describeHealth(
      context,
      'Plan a session',
      'Chest today, 30 minutes',
    ))?.toLowerCase();
    if (text == null || !available || live) {
      return;
    }
    final match =
        names.where((m) => text.contains(m)).firstOrNull ??
        {
          'legs': 'quadriceps',
          'back': 'lats',
          'abs': 'abdominals',
          'صدر': 'chest',
          'ظهر': 'lats',
          'كتف': 'shoulders',
          'رجل': 'quadriceps',
        }.entries.where((e) => text.contains(e.key)).firstOrNull?.value;
    if (match == null || !names.contains(match)) {
      setState(() => note = 'Choose a muscle on the map to continue.');
      return;
    }
    final duration = int.tryParse(
      RegExp(r'\b(15|30|45|60)\b').firstMatch(text)?.group(0) ?? '',
    );
    change(() {
      program = 'Single muscle';
      muscle = match;
      minutes = duration ?? minutes;
    });
    generate();
  }

  static const programs = [
    'Single muscle',
    'Push',
    'Pull',
    'Legs',
    'Upper',
    'Lower',
    'Full body',
    'Strength',
    'Hypertrophy',
    'Home',
    'Custom',
  ];
  List<Json> library = [], plan = [], sets = [];
  Set<String> equipment = {};
  String muscle = 'chest', query = '', note = '';
  int minutes = 30, index = 0;
  bool live = false, busy = false, pounds = false, each = false;
  DateTime? started, rest;
  bool bell = false, quiet = false;
  Json routines = {};
  int pane = 0;
  final _now = ValueNotifier<DateTime>(DateTime.now());
  late GymCatalog catalog;
  DateTime? lastLogged;
  late final String key;
  Timer? timer;
  Future<void> writes = Future.value();
  bool get available =>
      mounted && widget.health.active && key == 'gym-v1/${widget.health.key}';
  @override
  void initState() {
    super.initState();
    key = 'gym-v1/${widget.health.key}';
    unawaited(load());
  }

  Future<void> load() async {
    try {
      final items = await GymCatalog.load();
      final stored =
          jsonDecode(await LedgerApi.storage.read(key: key) ?? '{}') as Json;
      if (!available) {
        return;
      }
      catalog = items;
      library = items.movements;
      version = (stored['version'] ?? 0) as int;
      restore(stored['state'] as Json? ?? stored);
      if (stored['pending'] == true && stored['state'] is Json) {
        // Replay the persisted revision so an interrupted successful write
        // can be acknowledged by the server without creating a conflict.
        pending = stored['state'];
        unawaited(syncGym());
      } else if (stored.isNotEmpty && !stored.containsKey('state')) {
        persist();
      } else {
        unawaited(syncGym());
      }
      poll = Timer.periodic(const Duration(seconds: 20), (_) {
        if (mounted &&
            available &&
            !busy &&
            TickerMode.valuesOf(context).enabled) {
          unawaited(syncGym());
        }
      });
    } catch (_) {
      if (mounted) {
        setState(
          () => note =
              'Could not restore your session. Reopen Activity to retry.',
        );
      }
    }
  }

  int version = 0, plannedSets = 3, plannedReps = 10, restSeconds = 75;
  bool sending = false;
  Json? pending, other;
  Timer? poll;
  String syncMessage = '';
  void restore(Json stored) {
    if (!available) {
      return;
    }
    setState(() {
      equipment = Set<String>.from(stored['equipment'] ?? []);
      final name = stored['muscle'];
      if (name is String &&
          library.any((e) => (e['primaryMuscles'] as List).contains(name))) {
        muscle = name;
      }
      minutes = stored['minutes'] ?? 30;
      plannedSets = stored['plannedSets'] ?? 3;
      plannedReps = stored['plannedReps'] ?? 10;
      restSeconds = stored['restSeconds'] ?? 75;
      plan = catalog.resolve(stored['plan'] ?? []);
      routines = Json.of(stored['routines'] ?? {});
      quiet = stored['quiet'] == true;
      bell = stored['bell'] == true;
      sets = rows(stored['sets'] ?? []).toList();
      started = DateTime.tryParse(stored['started'] ?? '')?.toLocal();
      rest = DateTime.tryParse(stored['rest'] ?? '')?.toLocal();
      index = plan.isEmpty
          ? 0
          : ((stored['index'] ?? 0) as int).clamp(0, plan.length - 1);
      live = started != null && plan.isNotEmpty;
      pounds = stored['pounds'] == true;
      each = stored['each'] == true;
      assisted = stored['assisted'] == true;
      program = programs.contains(stored['program'])
          ? stored['program']
          : programs.first;
      recovery = stored['recovery'] == 'Easy' ? 'Easy' : 'Ready';
      machines = Json.of(stored['machines'] ?? {});
      location = stored['location']?.toString().isNotEmpty == true
          ? stored['location']
          : 'My gym';
      locations = Json.of(stored['locations'] ?? {});
      setup = Json.of(stored['setup'] ?? {});
      increments = Json.of(stored['increments'] ?? {});
      timed = stored['timed'] == true;
      warmup = stored['warmup'] == true;
      effort = stored['effort'] ?? 0;
      schedule = Json.of(stored['schedule'] ?? {});
      excluded = Set<String>.from(stored['excluded'] ?? []);
      weight.text = stored['loadDraft'] ?? '';
      reps.text = stored['repsDraft'] ?? plannedReps.toString();
    });
    if (live) {
      tick();
    }
  }

  Json snapshot() => {
    'revision': requestKey(),
    'plan': plan.map((e) => e['id']).toList(),
    'equipment': equipment.toList(),
    'muscle': muscle,
    'minutes': minutes,
    'plannedSets': plannedSets,
    'plannedReps': plannedReps,
    'restSeconds': restSeconds,
    'sets': [
      for (final item in sets) {...item, 'load': number(item['load'])},
    ],
    'index': plan.isEmpty ? 0 : index.clamp(0, plan.length - 1),
    'started': started?.toUtc().toIso8601String(),
    'rest': rest?.toUtc().toIso8601String(),
    'pounds': pounds,
    'each': each,
    'repsDraft': reps.text,
    'loadDraft': weight.text,
    'assisted': assisted,
    'program': program,
    'recovery': recovery,
    'excluded': excluded.toList(),
    'schedule': schedule,
    'routines': Json.of(routines),
    'quiet': quiet,
    'bell': bell,
    'machines': machines,
    'location': location,
    'locations': {...locations, location: equipment.toList()},
    'setup': setup,
    'increments': increments,
    'timed': timed,
    'warmup': warmup,
    'effort': effort,
  };
  Future<void> saveHere(Json data, bool unsent) {
    final raw = jsonEncode({
      'state': data,
      'pending': unsent,
      'version': version,
    });
    final client = widget.health.api;
    return writes = writes
        .then(
          (_) => client.exclusiveStorage(
            () => LedgerApi.storage.write(key: key, value: raw),
          ),
        )
        .catchError((Object e) {
          if (available) {
            setState(
              () => syncMessage =
                  'Device storage unavailable. Keep this screen open.',
            );
          }
        });
  }

  void persist() {
    if (!available) {
      return;
    }
    final next = snapshot();
    pending = next;
    unawaited(
      saveHere(next, true).then((_) {
        if (available && identical(pending, next)) {
          unawaited(syncGym());
        }
      }),
    );
  }

  Future<void> syncGym() async {
    if (sending || other != null || !available) {
      return;
    }
    final outgoing = pending;
    sending = true;
    bool again = false;
    try {
      final data = await widget.health.call(
        'gym',
        outgoing == null ? {} : {'state': outgoing, 'version': version},
      );
      if (!available) {
        return;
      }
      if (outgoing == null && pending != null) {
        again = true;
        return;
      }
      final revision = data['version'] as int? ?? 0;
      if (outgoing == null && revision <= version) {
        return;
      }
      if (outgoing == null && data['data'] is! Json) {
        return;
      }
      version = revision;
      if (outgoing == null) {
        restore(data['data']);
      }
      if (identical(pending, outgoing)) {
        pending = null;
      }
      again = pending != null;
      setState(() => syncMessage = '');
      await saveHere(pending ?? outgoing ?? data['data'], again);
    } catch (e) {
      if (!available) {
        return;
      }
      if (e is ApiFailure && e.code == 409) {
        try {
          final result = await widget.health.call('gym', {});
          if (available && result['data'] is Json) {
            setState(() => other = result);
          }
        } catch (_) {}
      }
      if (available && pending != null) {
        setState(() => syncMessage = 'Workout waiting to sync');
      }
    } finally {
      sending = false;
      if (again && available) {
        unawaited(syncGym());
      }
    }
  }

  Future<void> resolve(bool keepMine) async {
    final theirs = other;
    if (!available || theirs == null) {
      return;
    }
    if (!await confirm(
          context,
          'Continue this version?',
          keepMine
              ? 'Replace the other active workout with this one?'
              : 'Replace this active workout with the other device’s version?',
          proceed: 'Continue',
        ) ||
        !available) {
      return;
    }
    version = theirs['version'];
    setState(() {
      other = null;
      syncMessage = '';
    });
    if (keepMine) {
      persist();
    } else {
      pending = null;
      restore(theirs['data']);
      await saveHere(theirs['data'], false);
    }
  }

  @override
  void dispose() {
    poll?.cancel();
    timer?.cancel();
    _now.dispose();
    reps.dispose();
    weight.dispose();
    super.dispose();
  }

  void tick() {
    timer?.cancel();
    timer = Timer.periodic(const Duration(seconds: 1), (t) {
      if (!available || !live) {
        t.cancel();
        return;
      }
      if (rest != null && !rest!.isAfter(DateTime.now())) {
        setState(() => rest = null);
        if (TickerMode.valuesOf(context).enabled) {
          if (!quiet) HapticFeedback.selectionClick();
          if (bell &&
              widget.health.api.musicStrip.value?.playing != true &&
              widget.health.api.audioStrip.value?.playing != true) {
            unawaited(SystemSound.play(SystemSoundType.click));
          }
        }
        persist();
      }
      if (mounted && TickerMode.valuesOf(context).enabled) {
        _now.value = DateTime.now();
      }
    });
  }

  void change(VoidCallback action) {
    final previous = currentKey;
    final movement = live && index < plan.length ? plan[index]['id'] : null;
    setState(() {
      action();
      if (live && index < plan.length && plan[index]['id'] != movement) {
        _useDefaultMode();
      }
      if (currentKey != previous && live) {
        prefill();
      }
    });
    persist();
  }

  bool compatible(Json item) =>
      (equipment.isEmpty ||
          (item['requires'] as List).every(
            (v) => v == 'body only' || equipment.contains(v),
          )) &&
      !excluded.any(
        (m) =>
            (item['primaryMuscles'] as List).contains(m) ||
            (item['secondaryMuscles'] as List).contains(m),
      );
  List<Json> alternatives(int i) => library
      .where(
        (v) =>
            compatible(v) &&
            v != plan[i] &&
            (v['primaryMuscles'] as List).any(
              (m) => (plan[i]['primaryMuscles'] as List).contains(m),
            ),
      )
      .toList();
  void generate() {
    if (program == 'Custom') {
      unawaited(browse(library.where(compatible).toList()));
      return;
    }
    final groups = switch (program) {
      'Single muscle' => [muscle],
      'Push' => ['chest', 'shoulders', 'triceps'],
      'Pull' => ['lats', 'middle back', 'biceps'],
      'Legs' || 'Lower' => ['quadriceps', 'hamstrings', 'glutes', 'calves'],
      'Upper' => ['chest', 'lats', 'shoulders', 'biceps', 'triceps'],
      _ => [
        'quadriceps',
        'chest',
        'middle back',
        'hamstrings',
        'shoulders',
        'abdominals',
      ],
    };
    final profile = widget.health.currentProfile;
    final experienced = RegExp(
      r'^(intermediate|advanced|experienced)',
      caseSensitive: false,
    ).hasMatch('${profile["experience"]}');
    final recent = widget.health.entries
        .where((r) => r['entry']['type'] == 'workout')
        .take(2)
        .expand((r) => rows(r['entry']['sets']))
        .map((s) => s['exercise'])
        .toSet();
    int rank(Json e) =>
        (e['mechanic'] == 'compound' ? 0 : 3) +
        (e['level'] == 'beginner' ? 0 : 1) +
        (recent.contains(e['name']) ? 2 : 0) +
        (station(e).isEmpty ? 1 : 0);
    final items =
        library
            .where(
              (e) =>
                  compatible(e) &&
                  e['category'] == 'strength' &&
                  !(e['metrics'] as List? ?? []).contains('duration') &&
                  !(e['metrics'] as List? ?? []).contains('distance') &&
                  (experienced
                      ? e['level'] != 'expert'
                      : e['level'] == 'beginner') &&
                  (program != 'Home' ||
                      [
                        'body only',
                        'bands',
                        'dumbbell',
                      ].contains(e['equipment'])),
            )
            .toList()
          ..sort((a, b) => rank(a).compareTo(rank(b)));
    final selected = <Json>[];
    final count = recovery == 'Easy' ? 2 : 3;
    final seconds = program == 'Strength' ? 120 : 75;
    final limit = ((minutes - 5) * 60 ~/ ((45 + seconds) * count + 30)).clamp(
      1,
      8,
    );
    for (int round = 0; round < limit; round++) {
      for (final group in groups) {
        final matches = items.where(
          (e) =>
              (e['primaryMuscles'] as List).contains(group) &&
              !selected.contains(e),
        );
        final choice =
            matches
                .where(
                  (e) => !selected.any(
                    (a) =>
                        a['equipment'] == e['equipment'] &&
                        a['mechanic'] == e['mechanic'] &&
                        (a['primaryMuscles'] as List).contains(group),
                  ),
                )
                .firstOrNull ??
            matches.firstOrNull;
        if (choice != null && selected.length < limit) {
          selected.add(choice);
        }
      }
    }
    change(() {
      plannedSets = count;
      plannedReps = program == 'Strength'
          ? 6
          : program == 'Hypertrophy'
          ? 12
          : 10;
      restSeconds = seconds;
      plan = selected;
      pane = 0;
      index = 0;
      weight.clear();
      reps.text = '$plannedReps';
      note = plan.isEmpty
          ? 'No matching movement. Check your equipment or use the exercise library.'
          : '';
    });
    unawaited(prepare());
  }

  Future<void> scan() async {
    if (busy) {
      return;
    }
    if (!await confirm(
          context,
          'Read a machine label?',
          'Use a close-up without bystanders. LifeOS will read the label on your server and show possible exercises.',
          proceed: 'Choose photo',
        ) ||
        !available) {
      return;
    }
    setState(() => busy = true);
    try {
      final file = await pickFile(camera: nativeSupports(NativeService.camera));
      if (file == null || !available || !mounted) {
        return;
      }
      final selection = await _gymPhoto(context, file.bytes);
      if (selection == null || !available) {
        return;
      }
      final result = await widget.health.api.analyzeMeal(
        selection.bytes,
        machine: true,
        optionalCloud: selection.vision,
      );
      if (!available) {
        return;
      }
      final words = Set<String>.from(result['terms'])
        ..removeWhere((s) => s.length < 3);
      int score(Json e) => words
          .where(
            (s) => (e['search'] as String).split(' ').contains(s.toLowerCase()),
          )
          .length;
      final matches = library.where((e) => score(e) > 0).toList()
        ..sort((a, b) => score(b).compareTo(score(a)));
      if (matches.isEmpty) {
        setState(
          () => note =
              'No confident match. Try a closer label or search by name.',
        );
        return;
      }
      await browse(
        matches.take(10).toList(),
        replace: live ? index : null,
        title: 'Confirm a possible match',
        scanned: result['label'] ?? '',
      );
    } catch (_) {
      if (available) {
        setState(
          () => note = 'Label unavailable. Search manually or try again.',
        );
      }
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> browse(
    List<Json> items, {
    int? replace,
    String title = 'Exercise library',
    String? scanned,
  }) async {
    var filter = '';
    final atOpen = plan.toList();
    final result = await showDialog<Json>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, paint) {
          final found = items
              .where((e) => GymCatalog.matches(e, filter))
              .toList();
          return AlertDialog(
            title: Text(title),
            content: SizedBox(
              width: 540,
              height: 470,
              child: Column(
                children: [
                  if (scanned != null)
                    Text(
                      'Possible family only. Check the placard or ask staff before setup. ${scanned.isEmpty ? "" : scanned}',
                      maxLines: 3,
                      overflow: TextOverflow.ellipsis,
                    ),
                  TextField(
                    autofocus: windowsClient,
                    onChanged: (v) =>
                        paint(() => filter = v.toLowerCase().trim()),
                    decoration: const InputDecoration(
                      hintText: 'Exercise, muscle or equipment',
                      prefixIcon: Icon(Icons.search),
                    ),
                  ),
                  Expanded(
                    child: ListView.builder(
                      itemCount: found.length,
                      itemBuilder: (_, i) {
                        final item = found[i];
                        return ListTile(
                          leading:
                              scanned == null ||
                                  (item['images'] as List).isEmpty
                              ? null
                              : FutureBuilder<File>(
                                  future: _ExerciseDemoState._photo(
                                    item['images'][0],
                                  ),
                                  builder: (_, s) => s.hasData
                                      ? Image.file(
                                          s.data!,
                                          width: 52,
                                          height: 52,
                                          fit: BoxFit.cover,
                                          errorBuilder: (_, _, _) =>
                                              const Icon(Icons.fitness_center),
                                        )
                                      : const Icon(Icons.fitness_center),
                                ),
                          title: Text(item['name']),
                          subtitle: Text(
                            '${item['equipment']} · ${item['level']} · ${(item['primaryMuscles'] as List).join(', ')}',
                          ),
                          trailing: Icon(
                            replace == null ? Icons.add : Icons.swap_horiz,
                          ),
                          onTap: () => Navigator.pop(ctx, item),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Close'),
              ),
            ],
          );
        },
      ),
    );
    if (result == null || !mounted || !available) {
      return;
    }
    if (replace == null && plan.length >= 100) {
      notice(context, 'Your workout already has 100 movements.');
      return;
    }
    if (replace != null &&
        (replace >= plan.length ||
            replace >= atOpen.length ||
            plan[replace] != atOpen[replace])) {
      setState(() => note = 'Your workout changed. Choose a movement again.');
      return;
    }
    if (scanned != null &&
        result['equipment'] is String &&
        !excluded.any(
          (m) =>
              (result['primaryMuscles'] as List).contains(m) ||
              (result['secondaryMuscles'] as List).contains(m),
        )) {
      equipment.addAll(List<String>.from(result['requires']));
    }
    if (!compatible(result)) {
      change(
        () => note = 'Excluded by your movement or equipment preferences.',
      );
      return;
    }
    change(() {
      if (replace != null) {
        plan[replace] = result;
      } else {
        if (plan.isEmpty) {
          index = 0;
        }
        plan.add(result);
      }
      if (result['equipment'] is String && equipment.isNotEmpty) {
        equipment.add(result['equipment']);
      }
      note = '';
      pane = 0;
      unawaited(prepare());
    });
  }

  void _adjustSet(bool load, int direction) {
    final control = load ? weight : reps;
    final prior = number(control.text.replaceAll(',', '.'));
    final configured = number(increments[machineKey(plan[index])]);
    final step = !load
        ? (timed ? 5.0 : 1.0)
        : configured > 0
        ? configured * (pounds ? 2.20462262 : 1.0)
        : pounds
        ? 5.0
        : 2.5;
    final next = (prior + direction * step).clamp(load ? 0 : 1, 1000);
    control.text = next == next.round()
        ? next.toStringAsFixed(0)
        : next.toStringAsFixed(2);
    persist();
  }

  void record() {
    if (utf8.encode(label(plan[index])).length > 160) {
      setState(
        () => note = 'Please shorten the station name for this exercise.',
      );
      return;
    }
    final now = DateTime.now();
    if (lastLogged != null &&
        now.difference(lastLogged!).inMilliseconds < 450) {
      return;
    }
    if (sets.length >= 250) {
      setState(() => note = 'Finish this workout before adding more sets.');
      return;
    }
    final n = int.tryParse(reps.text) ?? 0,
        amount = double.tryParse(weight.text.replaceAll(',', '.')) ?? -1;
    if (n < 1 || n > 1000 || !amount.isFinite || amount < 0 || amount > 1000) {
      setState(() => note = 'Check the load and repetitions.');
      return;
    }
    lastLogged = now;
    final current = plan[index];
    final weightKg = amount * (pounds ? .45359237 : 1);
    final comparable =
        [
              ...sets,
              ...widget.health.entries
                  .where((r) => r['entry']['type'] == 'workout')
                  .expand((r) => rows(r['entry']['sets'])),
            ]
            .where(
              (e) =>
                  e['exercise'] == label(current) &&
                  e['timed'] != true &&
                  e['warmup'] != true &&
                  number(e['reps']) >= n,
            )
            .map((e) => number(e['load']));
    final record =
        !assisted &&
        !warmup &&
        !timed &&
        amount > 0 &&
        comparable.isNotEmpty &&
        comparable.every((v) => v < weightKg - .01) &&
        (!['machine', 'cable'].contains(current['equipment']) ||
            station(current).isNotEmpty);
    change(() {
      sets.add({
        'exercise': label(plan[index]),
        'unit': pounds ? 'lb' : 'kg',
        'timed': timed,
        'warmup': warmup,
        'effort': effort,
        'load': (amount * (pounds ? .45359237 : 1)).toStringAsFixed(3),
        'reps': n,
      });
      rest = restSeconds == 0
          ? null
          : DateTime.now().add(Duration(seconds: restSeconds));
      note = record ? 'New personal best for $n reps · ${current["name"]}' : '';
    });
    if (quiet) return;
    if (record) {
      HapticFeedback.mediumImpact();
    } else {
      HapticFeedback.lightImpact();
    }
  }

  Future<void> finish() async {
    if (!available || sets.isEmpty || busy || other != null) {
      return;
    }
    setState(() => busy = true);
    final h = widget.health;
    try {
      final now = DateTime.now();
      final session = started!;
      await h.submit({
        'action': 'save',
        'version': 0,
        'entry': {
          'type': 'workout',
          'source': 'manual',
          'external': 'gym-${session.microsecondsSinceEpoch}',
          'name': 'Gym · ${program == 'Single muscle' ? muscle : program}',
          'notes': '${plan.length * plannedSets} sets planned · $recovery',
          'zone': h.zone,
          'mode': 'override',
          'at': session.toUtc().toIso8601String(),
          'end': now.toUtc().toIso8601String(),
          'sets': [
            for (final item in sets) {...item, 'load': number(item['load'])},
          ],
        },
      });
      if (available) {
        change(() {
          completed = sets.where((s) => s['warmup'] != true).length;
          expected = plan.length * plannedSets;
          if (!quiet) HapticFeedback.mediumImpact();
          live = false;
          started = null;
          rest = null;
          note =
              '${sets.length} sets recorded${h.edits.isEmpty ? "" : " · sync pending"}';
          sets = [];
          index = 0;
        });
      }
    } catch (e) {
      if (available) {
        setState(() => note = reason(e));
      }
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  Widget previousSets(String name) {
    if (['machine', 'cable'].contains(plan[index]['equipment']) &&
        station(plan[index]).isEmpty) {
      return const Text('Name the station to compare sets on the same stack.');
    }
    final key = label(plan[index]);
    final history = <({DateTime date, Json set})>[];
    for (final row in widget.health.entries) {
      final entry = row['entry'] as Json;
      if (entry['type'] != 'workout') {
        continue;
      }
      final date = DateTime.tryParse(entry['at'] ?? '');
      if (date == null || date.isAfter(started ?? DateTime.now())) {
        continue;
      }
      for (final item in rows(entry['sets'])) {
        if (item['exercise'] == key &&
            (item['timed'] == true) == timed &&
            (item['warmup'] == true) == warmup) {
          history.add((date: date, set: item));
        }
      }
    }
    if (history.isEmpty) {
      return const SizedBox.shrink();
    }
    history.sort((a, b) => b.date.compareTo(a.date));
    final last = history.first;
    final unit = pounds ? 'lb' : 'kg';
    String display(Json s) =>
        _healthValue(number(s['load']) * (pounds ? 2.20462262 : 1));
    final best = history.reduce(
      (a, b) =>
          (number(a.set["load"]) - number(b.set["load"])) *
                  (assisted ? -1 : 1) >=
              0
          ? a
          : b,
    );
    final estimates = history.where(
      (h) =>
          !timed &&
          !warmup &&
          !assisted &&
          !each &&
          plan[index]['equipment'] == 'barbell' &&
          name.toLowerCase().contains('bench press') &&
          number(h.set['effort']) == 10 &&
          number(h.set['reps']) >= 2 &&
          number(h.set['reps']) <= 10 &&
          number(h.set['load']) > 0,
    );
    final strength = estimates.isEmpty ? null : estimates.first;
    final seen = <DateTime>{};
    final trend = history
        .where((e) => seen.add(e.date))
        .take(5)
        .toList()
        .reversed
        .map((e) => '${display(e.set)}×${e.set["reps"]}')
        .join(' → ');
    final highEffort = number(last.set['effort']) >= 9;
    final compare = history.where((x) => x.date != last.date).firstOrNull;
    final now = DateTime.now();
    final recent = widget.health.entries.map((r) => r['entry'] as Json).where((
      e,
    ) {
      final date = DateTime.tryParse(e['at'] ?? '');
      return date != null &&
          !date.isAfter(now) &&
          now.difference(date) < const Duration(hours: 24);
    });
    final sleep = recent
        .where((e) => e['type'] == 'sleep')
        .fold<double>(0, (s, e) => math.max(s, number(e['value']).toDouble()));
    final belowGoal =
        sleep > 0 && number(widget.health.currentTargets['sleep']) > sleep;
    final mealLogged = recent.any((e) => e['type'] == 'meal');
    final increment = number(increments[machineKey(plan[index])]);
    final lastLoad = number(last.set['load']);
    bool target(Json set) =>
        number(set['effort']) > 0 &&
        number(set['effort']) < 9 &&
        number(set['reps']) >= plannedReps &&
        number(set['load']) == lastLoad;
    final showOption =
        !timed &&
        !warmup &&
        !assisted &&
        recovery == 'Ready' &&
        !belowGoal &&
        sleep > 0 &&
        mealLogged &&
        lastLoad > 0 &&
        increment > 0 &&
        compare != null &&
        target(last.set) &&
        target(compare.set);
    final proposed = _healthValue(
      (lastLoad + increment) * (pounds ? 2.20462262 : 1),
    );
    final evidence = compare == null
        ? 'One recorded session. Repeat before changing the load.'
        : belowGoal
        ? 'Sleep was below your saved goal. Keep your previous load or choose a lighter one.'
        : highEffort || recovery == 'Easy'
        ? 'Keep it light today. Last effort or today’s check-in suggests an easier session.'
        : number(last.set['reps']) >= plannedReps &&
              number(compare.set['reps']) >= plannedReps
        ? 'You reached the target twice. Repeat with steady form before increasing.'
        : 'Repeat a comfortable load. Focus on controlled repetitions.';
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(
        'Last time · ${display(last.set)} $unit × ${last.set["reps"]}${timed ? " sec" : ""}',
      ),
      subtitle: Text(
        [
          '${assisted ? "Least assistance" : "Heaviest set"} · ${display(best.set)} $unit × ${best.set["reps"]}${timed ? " sec" : ""}',
          if (seen.length >= 2) 'Recent sessions · $unit · $trend',
          if (strength != null)
            'Estimated one-rep max · ${_healthValue(number(strength.set["load"]) * 36 / (37 - number(strength.set["reps"])) * (pounds ? 2.20462262 : 1))} $unit · Brzycki estimate only',
          if (!showOption) evidence,
          if (!mealLogged || sleep <= 0) 'Recent sleep or meal logs are incomplete. Check how you feel before changing the load.',
          if (showOption)
            'You met the rep target twice at the same load. If comfortable, tap to preview $proposed $unit.',
        ].join('\n'),
      ),
      // A suggestion only fills the editor. Completing the set is separate.
      isThreeLine: true,
      titleAlignment: ListTileTitleAlignment.top,
      onTap: showOption
          ? () async {
              final key = currentKey;
              if (await confirm(
                    context,
                    'Try $proposed $unit?',
                    'One available increment for the next set. This only fills the weight field.',
                    proceed: 'Use weight',
                  ) &&
                  mounted &&
                  currentKey == key) {
                change(() => weight.text = proposed);
              }
            }
          : null,
      trailing: TextButton(
        onPressed: () => change(() {
          weight.text = (number(last.set['load']) * (pounds ? 2.20462262 : 1))
              .toStringAsFixed(2);
          reps.text = last.set['reps'].toString();
        }),
        child: const Text('Use last'),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final current = plan.isEmpty ? null : plan[index.clamp(0, plan.length - 1)];
    final names = library.isEmpty ? <String>[] : catalog.muscles;
    final gear = library.isEmpty ? <String>[] : catalog.gear;
    final history = library.isEmpty || live
        ? null
        : GymHistory(widget.health.entries, catalog, DateTime.now());
    final contents = <Widget>[
      if (!live && history != null) ...[_tabs(), gap(14)],
      if (note.isNotEmpty && (pane == 0 || live))
        Semantics(
          liveRegion: true,
          child: AnimatedSwitcher(
            duration: MediaQuery.disableAnimationsOf(context)
                ? Duration.zero
                : const Duration(milliseconds: 280),
            child: ListTile(
              key: ValueKey(note),
              contentPadding: EdgeInsets.zero,
              leading: Icon(
                note.startsWith('New personal best')
                    ? Icons.emoji_events
                    : Icons.info_outline,
                color: mint,
              ),
              title: Text(note),
            ),
          ),
        ),
      if (other != null)
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('Workout on another device', style: heading),
                Text(
                  'Here · ${sets.length} sets   /   There · ${rows(other!["data"]["sets"]).length} sets',
                ),
                Wrap(
                  spacing: 12,
                  children: [
                    TextButton(
                      onPressed: () => resolve(true),
                      child: const Text('Keep this workout'),
                    ),
                    TextButton(
                      onPressed: () => resolve(false),
                      child: const Text('Continue other workout'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        )
      else if (syncMessage.isNotEmpty)
        TextButton.icon(
          onPressed: syncGym,
          icon: const Icon(Icons.sync),
          label: Text(syncMessage),
        ),
      if (library.isEmpty && note.isEmpty) const LinearProgressIndicator(),
      if (history != null && pane == 1)
        _MovementShelf(catalog, history, _preview, _append, busy ? null : scan),
      if (history != null && pane == 2) _routines(),
      if (history != null && pane == 3) _progress(history),
      if (history != null && pane == 0) ...[
        if (plan.isEmpty) _hero(history) else _plannedWorkout(),
        gap(12),
        ExpansionTile(
          key: ValueKey(plan.isEmpty),
          tilePadding: const EdgeInsets.symmetric(horizontal: 12),
          shape: const RoundedRectangleBorder(),
          leading: const Icon(Icons.tune_rounded),
          title: Text(plan.isEmpty ? 'Workout settings' : 'Adjust plan'),
          subtitle: Text('$location · $program · $minutes min', style: muted),
          children: [
            _strategy(names, history),
            Wrap(
              spacing: 12,
              runSpacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                DropdownButton<String>(
                  value: location,
                  items: [
                    for (final place in {
                      'My gym',
                      'Home',
                      ...locations.keys,
                      location,
                      '+',
                    })
                      DropdownMenuItem(
                        value: place,
                        child: Text(place == '+' ? 'Add gym…' : place),
                      ),
                  ],
                  onChanged: (v) {
                    if (v != null) {
                      chooseGym(v);
                    }
                  },
                ),
                IconButton(
                  tooltip: 'Describe your workout',
                  icon: const Icon(Icons.record_voice_over_outlined),
                  onPressed: () => requestWorkout(names),
                ),
                if (plan.isNotEmpty ||
                    (schedule['${DateTime.now().weekday}'] as List? ?? [])
                        .isNotEmpty) ...[
                  DropdownButton<String>(
                    value: muscle,
                    items: [
                      for (final name in names)
                        DropdownMenuItem(value: name, child: Text(name)),
                    ],
                    onChanged: (v) => change(() {
                      muscle = v!;
                      program = 'Single muscle';
                      plan = [];
                    }),
                  ),
                  DropdownButton<int>(
                    value: minutes,
                    items: [
                      for (final n in [15, 30, 45, 60])
                        DropdownMenuItem(value: n, child: Text('$n min')),
                    ],
                    onChanged: (v) => change(() {
                      minutes = v!;
                      plan = [];
                    }),
                  ),
                ],
                if (plan.isNotEmpty ||
                    (schedule['${DateTime.now().weekday}'] as List? ?? [])
                        .isNotEmpty)
                  FilledButton.icon(
                    onPressed: generate,
                    icon: const Icon(Icons.auto_awesome),
                    label: const Text('Generate a new plan'),
                  ),
                if (plan.isNotEmpty)
                  OutlinedButton.icon(
                    onPressed: busy ? null : scan,
                    icon: const Icon(Icons.document_scanner_outlined),
                    label: Text(busy ? 'Reading label…' : 'Identify a machine'),
                  ),
              ],
            ),
            ExpansionTile(
              title: Text(
                equipment.isEmpty
                    ? 'Any equipment'
                    : 'My gym · ${equipment.length} selected',
              ),
              children: [
                Wrap(
                  spacing: 8,
                  children: [
                    for (final e in gear)
                      FilterChip(
                        label: Text(e),
                        selected: equipment.contains(e),
                        onSelected: (v) => change(() {
                          v ? equipment.add(e) : equipment.remove(e);
                          plan = [];
                        }),
                      ),
                  ],
                ),
              ],
            ),
          ],
        ),
      ],
      if (current != null && live) ...[
        ValueListenableBuilder<DateTime>(
          valueListenable: _now,
          builder: (ctx, time, _) => Text(
            'Movement ${index + 1} of ${plan.length} · ${time.difference(started!).inMinutes.clamp(0, 99999)} min · ${sets.length} sets',
            style: muted,
          ),
        ),
        gap(6),
        Text(current['name'], style: heading.copyWith(fontSize: 24)),
        gap(12),
        if (current['paced'] == true)
          _PaceGuide(current['tempo'], key: ValueKey(current['id'])),
        _setProgress(current),
        if (rest != null)
          ValueListenableBuilder<DateTime>(
            valueListenable: _now,
            builder: (_, time, child) => ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Icon(Icons.hourglass_top, color: mint),
              title: Text(
                'Rest · ${rest!.difference(time).inSeconds.clamp(0, 9999)}s',
                style: heading,
              ),
              trailing: TextButton(
                onPressed: () => change(() => rest = null),
                child: const Text('Skip rest'),
              ),
            ),
          ),
        if ((setup[machineKey(current)] ?? '').toString().trim().isNotEmpty)
          Text(setup[machineKey(current)], style: muted),
        ...[
          if (index + 1 < plan.length)
            Text(
              'Next · ${plan[index + 1]["name"]} · about ${((plan.length - index - 1) * (plannedSets * (45 + restSeconds) + 30) / 60).ceil()} min after this',
              style: muted,
            ),
          gap(14),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: weight,
                  maxLength: 10,
                  onChanged: (_) => persist(),
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: pounds ? 'Load · lb' : 'Load · kg',
                    counterText: '',
                  ),
                ),
              ),
              gapX(12),
              Expanded(
                child: TextField(
                  controller: reps,
                  maxLength: 4,
                  onChanged: (_) => persist(),
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(
                    labelText: timed ? 'Seconds' : 'Reps',
                    counterText: '',
                  ),
                ),
              ),
            ],
          ),
          Row(
            children: [
              for (final load in [true, false])
                Expanded(
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.spaceEvenly,
                    children: [
                      for (final direction in [-1, 1])
                        IconButton(
                          tooltip:
                              '${direction < 0 ? "Decrease" : "Increase"} ${load
                                  ? "load"
                                  : timed
                                  ? "seconds"
                                  : "reps"}',
                          onPressed: busy
                              ? null
                              : () => _adjustSet(load, direction),
                          icon: Icon(direction < 0 ? Icons.remove : Icons.add),
                        ),
                    ],
                  ),
                ),
            ],
          ),
          gap(8),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            children: [
              FilledButton.icon(
                onPressed: busy ? null : record,
                icon: const Icon(Icons.check_circle_outline),
                label: const Text('Complete set'),
              ),
              if (index > 0)
                IconButton(
                  tooltip: 'Previous movement',
                  onPressed: () => change(() => index--),
                  icon: const Icon(Icons.chevron_left),
                ),
              if (index < plan.length - 1)
                OutlinedButton.icon(
                  onPressed: () => change(() => index++),
                  icon: const Icon(Icons.chevron_right),
                  label: const Text('Next'),
                ),
              IconButton(
                tooltip: 'Swap exercise',
                onPressed: () => browse(alternatives(index), replace: index),
                icon: const Icon(Icons.swap_horiz),
              ),
            ],
          ),
          gap(10),
          previousSets(current['name']),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Set options and station'),
            children: [
              _during(current),
              Wrap(
                spacing: 8,
                children: [
                  FilterChip(
                    label: const Text('Haptics'),
                    selected: !quiet,
                    onSelected: (v) => change(() => quiet = !v),
                  ),
                  FilterChip(
                    label: const Text('Warm-up'),
                    selected: warmup,
                    onSelected: (v) => change(() => warmup = v),
                  ),
                  FilterChip(
                    label: const Text('Timed'),
                    selected: timed,
                    onSelected: (v) => change(() => timed = v),
                  ),
                  DropdownButton<int>(
                    value: effort,
                    items: [
                      for (int n = 0; n <= 10; n++)
                        DropdownMenuItem(
                          value: n,
                          child: Text(
                            n == 0 ? 'Effort (optional)' : 'Effort $n/10',
                          ),
                        ),
                    ],
                    onChanged: (v) => change(() => effort = v ?? 0),
                  ),
                  FilterChip(
                    label: const Text('Pounds'),
                    selected: pounds,
                    onSelected: (v) => change(() {
                      if (weight.text.trim().isNotEmpty) {
                        weight.text =
                            ((double.tryParse(
                                          weight.text.replaceAll(',', '.'),
                                        ) ??
                                        0) *
                                    (v ? 2.20462262 : .45359237))
                                .toStringAsFixed(2);
                      }
                      pounds = v;
                    }),
                  ),
                  FilterChip(
                    label: const Text('Per hand'),
                    selected: each,
                    onSelected: (v) => change(() {
                      each = v;
                      if (v) {
                        assisted = false;
                      }
                    }),
                  ),
                  FilterChip(
                    label: const Text('Assisted'),
                    selected: assisted,
                    onSelected: (v) => change(() {
                      assisted = v;
                      if (v) {
                        each = false;
                      }
                    }),
                  ),
                ],
              ),
            ],
          ),
          if (sets.isNotEmpty) _history(),
          if (sets.isNotEmpty)
            ListTile(
              title: Text(sets.last['exercise']),
              subtitle: Text(
                '${_healthValue(number(sets.last["load"]) * (sets.last["unit"] == "lb" ? 2.20462262 : 1))} ${sets.last["unit"] ?? "kg"} × ${sets.last["reps"]}${sets.last["timed"] == true ? " s" : ""}',
              ),
              trailing: IconButton(
                tooltip: 'Undo last set',
                onPressed: () => change(() {
                  sets.removeLast();
                  rest = null;
                }),
                icon: const Icon(Icons.undo),
              ),
            ),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              TextButton(
                onPressed: () async {
                  final other = alternatives(index)
                      .where((e) => e['equipment'] != current['equipment'])
                      .toList();
                  if (other.isEmpty) {
                    change(
                      () => note = 'No other equipment fits this movement. Skip or choose a different muscle.',
                    );
                    return;
                  }
                  await browse(
                    other,
                    replace: index,
                    title: 'Same muscle, different equipment',
                  );
                },
                child: const Text("Don’t have this"),
              ),
              OutlinedButton(
                onPressed: busy || other != null
                    ? null
                    : sets.isEmpty
                    ? () => change(() {
                        live = false;
                        started = null;
                      })
                    : finish,
                child: Text(sets.isEmpty ? 'Cancel workout' : 'Finish & save'),
              ),
            ],
          ),
          _ExerciseDemo(key: ValueKey(current['id']), item: current),
        ],
      ],
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (live) section('Workout in progress', contents) else ...contents,
        Visibility(
          visible: !live && pane == 0,
          maintainState: true,
          child: widget.dailyLog,
        ),
      ],
    );
  }
}

extension _TrainingActions on _GymStudioState {
  Future<void> prepare() async {
    final revision = plan.toList();
    for (final exercise in revision) {
      if (!available || !plan.contains(exercise)) {
        return;
      }
      for (final path in [
        ...(exercise['images'] as List).cast<String>(),
        if (exercise['webp'] != null) exercise['webp'] as String,
      ]) {
        try {
          await _ExerciseDemoState._photo(path);
        } catch (_) {
          continue;
        }
      }
    }
  }

  Widget _strategy(List<String> names, GymHistory history) {
    final groups = history.groups;
    final volume = history.volumes.last;
    final visits = history.sessions.last;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (expected > 0) ...[
          Text('$completed of $expected planned sets', style: heading),
          gap(8),
          TweenAnimationBuilder<double>(
            tween: Tween(
              begin: 0.0,
              end: (completed / expected).clamp(0.0, 1.0),
            ),
            duration: MediaQuery.disableAnimationsOf(context)
                ? Duration.zero
                : const Duration(milliseconds: 450),
            builder: (_, v, _) =>
                LinearProgressIndicator(value: v, minHeight: 8, color: mint),
          ),
          gap(14),
        ],
        _MusclePicker(muscle, (name) {
          if (names.contains(name)) {
            change(() {
              program = 'Single muscle';
              muscle = name;
              plan = [];
              index = 0;
            });
          }
        }, groups),
        if (visits > 0)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: Text('Last 7 days · $visits training days'),
            subtitle: Text(
              '${(volume * (pounds ? 2.20462262 : 1)).round()} ${pounds ? "lb" : "kg"} lifted · assisted sets excluded',
            ),
            children: [
              for (final g in groups.entries)
                ListTile(
                  title: Text(
                    '${g.key}${g.value >= 10
                        ? " · 10-set milestone"
                        : g.value >= 5
                        ? " · 5-set milestone"
                        : ""}',
                  ),
                  trailing: Text('${g.value} sets'),
                  subtitle: LinearProgressIndicator(
                    value: g.value / groups.values.reduce(math.max),
                  ),
                ),
            ],
          ),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            DropdownButton<String>(
              value: program,
              items: [
                for (final p in _GymStudioState.programs)
                  DropdownMenuItem(value: p, child: Text(p)),
              ],
              onChanged: (v) => change(() {
                program = v!;
                plan = [];
                index = 0;
              }),
            ),
            FilterChip(
              selected: recovery == 'Easy',
              label: const Text('Lighter session'),
              onSelected: (v) => change(() {
                recovery = v ? 'Easy' : 'Ready';
                plannedSets = v ? 2 : 3;
              }),
            ),
            if (equipment.isEmpty)
              TextButton.icon(
                onPressed: () => browse(library),
                icon: const Icon(Icons.explore_outlined),
                label: const Text('New to this gym'),
              ),
          ],
        ),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: const Text('Muscles to avoid'),
          children: [
            Wrap(
              spacing: 6,
              children: [
                for (final m in names)
                  FilterChip(
                    label: Text(m),
                    selected: excluded.contains(m),
                    onSelected: (v) => change(() {
                      v ? excluded.add(m) : excluded.remove(m);
                      plan.removeWhere((e) => !compatible(e));
                      index = 0;
                    }),
                  ),
              ],
            ),
          ],
        ),
        gap(10),
      ],
    );
  }

  Widget _weekly() => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    initiallyExpanded: true,
    title: const Text('Weekly plan'),
    subtitle: const Text('Save this routine or load a copy for today'),
    children: [
      for (final (i, d) in const [
        'Mon',
        'Tue',
        'Wed',
        'Thu',
        'Fri',
        'Sat',
        'Sun',
      ].indexed)
        Builder(
          builder: (_) {
            final key = '${i + 1}', ids = schedule[key] as List? ?? [];
            return ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '$d  ·  ${ids.isEmpty ? "Rest" : "${ids.length} exercises"}',
              ),
              onTap: ids.isEmpty ? null : () => _useRoutine(ids),
              trailing: Wrap(
                children: [
                  if (ids.isNotEmpty)
                    IconButton(
                      tooltip: 'Set rest day',
                      icon: const Icon(Icons.clear),
                      onPressed: () => change(() => schedule.remove(key)),
                    ),
                  IconButton(
                    tooltip: 'Save this routine for $d',
                    icon: const Icon(Icons.save_outlined),
                    onPressed: plan.isEmpty
                        ? null
                        : () => change(
                            () => schedule[key] = plan
                                .map((v) => v['id'])
                                .toList(),
                          ),
                  ),
                ],
              ),
            );
          },
        ),
    ],
  );

  Widget _during(Json current) => Wrap(
    spacing: 10,
    runSpacing: 6,
    children: [
      TextButton.icon(
        icon: const Icon(Icons.tune),
        label: Text(
          station(current).isEmpty ? 'Machine or stack' : station(current),
        ),
        onPressed: () async {
          final draft = <String, dynamic>{
            'name': station(current),
            'setup': setup[machineKey(current)] ?? '',
            'step': increments[machineKey(current)] == null
                ? ''
                : (number(increments[machineKey(current)]) *
                          (pounds ? 2.20462262 : 1))
                      .toStringAsFixed(3),
          };
          await privateSheet(
            context,
            'Identify this station',
            (_) => [
              input(
                draft,
                'name',
                'Station name or stack setting',
                optional: true,
              ),
              gap(12),
              input(
                draft,
                'setup',
                'Attachment or seat setting',
                optional: true,
              ),
              gap(12),
              input(
                draft,
                'step',
                'Smallest load change · ${pounds ? "lb" : "kg"}',
                optional: true,
              ),
            ],
            () async {
              final name = draft['name'].toString().trim();
              final step = draft['step']?.toString().trim() ?? '';
              final kg =
                  (double.tryParse(step.replaceAll(',', '.')) ?? 0) /
                  (pounds ? 2.20462262 : 1);
              if (step.isNotEmpty && (!kg.isFinite || kg <= 0 || kg > 100)) {
                throw const ApiFailure(
                  'Enter a positive increment up to 100 kg.',
                );
              }
              if (utf8.encode(name).length > 48) {
                throw const ApiFailure('Choose a shorter name.');
              }
              if (utf8.encode(draft['setup'] ?? '').length > 512) {
                throw const ApiFailure('Shorten the setup note.');
              }
              if (available) {
                change(() {
                  machines[machineKey(current)] = name;
                  setup[machineKey(current)] = draft['setup'] ?? '';
                  if (step.isEmpty) {
                    increments.remove(machineKey(current));
                  } else {
                    increments[machineKey(current)] = kg;
                  }
                });
              }
            },
          );
        },
      ),
      IconButton(
        tooltip: 'Scan what’s here',
        onPressed: busy ? null : scan,
        icon: const Icon(Icons.document_scanner_outlined),
      ),
      if (index + 1 < plan.length)
        TextButton(
          onPressed: () => change(() => plan = plan.take(index + 1).toList()),
          child: const Text('Finish after this'),
        ),
    ],
  );

  Widget _choice(
    String unit,
    int selected,
    List<int> values,
    ValueChanged<int> assign,
  ) => DropdownButton<int>(
    value: selected,
    items: [
      for (final n in {...values, selected})
        DropdownMenuItem(value: n, child: Text('$n $unit')),
    ],
    onChanged: (v) {
      if (v != null) {
        change(() => assign(v));
      }
    },
  );

  Widget _setProgress(Json item) {
    final count = sets
        .where((s) => s["warmup"] != true && s['exercise'] == label(item))
        .length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          '$count of $plannedSets sets  ·  $plannedReps planned reps',
          style: muted,
        ),
        gap(8),
        TweenAnimationBuilder<double>(
          tween: Tween(end: (count / plannedSets).clamp(0.0, 1.0)),
          duration: MediaQuery.disableAnimationsOf(context)
              ? Duration.zero
              : const Duration(milliseconds: 240),
          builder: (_, v, _) => LinearProgressIndicator(
            value: v,
            minHeight: 6,
            borderRadius: BorderRadius.circular(8),
          ),
        ),
        Wrap(
          spacing: 8,
          children: [
            _choice('s rest', restSeconds, [
              0,
              30,
              45,
              60,
              75,
              90,
              120,
              180,
            ], (v) => restSeconds = v),
            FilterChip(
              selected: bell,
              label: const Text('Rest sound'),
              onSelected: (v) => change(() => bell = v),
            ),
            if (rest != null)
              TextButton(
                onPressed: () =>
                    change(() => rest = rest!.add(const Duration(seconds: 15))),
                child: const Text('+15 s'),
              ),
            if (index + 1 < plan.length)
              TextButton(
                onPressed: () => change(() => index++),
                child: const Text('Skip'),
              ),
          ],
        ),
      ],
    );
  }

  Widget _history() => ExpansionTile(
    title: Text('Review ${sets.length} sets'),
    children: [
      for (final (i, item) in sets.indexed)
        ListTile(
          title: Text(item['exercise']),
          subtitle: Text(
            '${_healthValue(number(item['load']) * (pounds ? 2.20462262 : 1))} ${pounds ? "lb" : "kg"} × ${item['reps']}${item['timed'] == true ? ' s' : ''}${item['warmup'] == true ? ' · Warm-up' : ''}${number(item['effort']) > 0 ? ' · Effort ${item['effort']}/10' : ''} ${item['notes'] ?? ''}',
          ),
          trailing: PopupMenuButton<String>(
            onSelected: (v) {
              if (!available || busy || !sets.contains(item)) {
                return;
              }
              if (v == 'edit') {
                _editSet(item);
                return;
              }
              change(() {
                final at = sets.indexOf(item);
                if (v == 'copy' && sets.length < 250) {
                  sets.insert(at + 1, Json.of(item));
                }
                if (v == 'remove') {
                  sets.removeAt(at);
                }
                if (v == 'up' && at > 0) {
                  sets.insert(at - 1, sets.removeAt(at));
                }
                if (v == 'down' && at < sets.length - 1) {
                  sets.insert(at + 1, sets.removeAt(at));
                }
              });
            },
            itemBuilder: (_) => [
              const PopupMenuItem(value: 'edit', child: Text('Edit')),
              if (sets.length < 250)
                const PopupMenuItem(value: 'copy', child: Text('Duplicate')),
              if (i > 0)
                const PopupMenuItem(value: 'up', child: Text('Move up')),
              if (i + 1 < sets.length)
                const PopupMenuItem(value: 'down', child: Text('Move down')),
              const PopupMenuItem(value: 'remove', child: Text('Remove')),
            ],
          ),
        ),
    ],
  );

  Future<void> _editSet(Json item) async {
    final factor = pounds ? 2.20462262 : 1.0;
    final draft = <String, dynamic>{
      'load': (number(item['load']) * factor).toStringAsFixed(2),
      'notes': item['notes'] ?? '',
      'reps': item['reps'].toString(),
    };
    await privateSheet(
      context,
      'Edit set',
      (_) => [
        Text(item['exercise']),
        gap(12),
        input(
          draft,
          'load',
          pounds ? 'Weight · lb' : 'Weight · kg',
          numeric: true,
        ),
        gap(12),
        input(
          draft,
          'reps',
          item['timed'] == true ? 'Seconds' : 'Repetitions',
          numeric: true,
        ),
        gap(12),
        input(draft, 'notes', 'Set notes', optional: true),
      ],
      () async {
        if (!available || !sets.contains(item)) {
          throw const ApiFailure('This set changed. Reopen it to continue.');
        }
        if (utf8.encode(draft['notes'] ?? '').length > 512) {
          throw const ApiFailure('Shorten the set note.');
        }
        final n = int.tryParse(draft['reps'].toString()) ?? 0;
        final v = double.tryParse(draft['load'].toString()) ?? -1;
        if (n <= 0 || n > 1000 || !v.isFinite || v < 0 || v > 1000) {
          throw const ApiFailure('Check weight and repetitions.');
        }
        change(() {
          item['reps'] = n;
          item['unit'] = pounds ? 'lb' : 'kg';
          item['notes'] = draft['notes'];
          item['load'] = (v / factor).toStringAsFixed(3);
        });
      },
    );
  }
}

// Explicitly linked movement variants only. Never infer an exact machine
// model from visual similarity or forward a member's gym details.
const _gymVideos = <String, (String, String)>{
  'Leverage_Chest_Press': ('Machine chest press', 'chest-press/vid-20084687'),
  'Dumbbell_Bench_Press': ('Dumbbell chest press', 'chest-press/vid-20084677'),
  'Leg_Press': ('Seated press variation', 'leg-press/vid-20084684'),
  'Leg_Extensions': ('Machine knee extension', 'knee-extension/vid-20084686'),
  'Seated_Leg_Curl': (
    'Seated hamstring curl',
    'seated-hamstring-curl/vid-20084685',
  ),
  'Lying_Leg_Curls': (
    'Lying hamstring curl',
    'lying-hamstring-curl/vid-20084689',
  ),
  'Barbell_Curl': ('Barbell curl', 'biceps-curl/vid-20084678'),
  'Dumbbell_Bicep_Curl': ('Dumbbell curl', 'biceps-curl/vid-20084675'),
  'Bodyweight_Squat': ('Squat', 'squat/vid-20084663'),
  'Dumbbell_Squat': ('Dumbbell squat', 'squat/vid-20084682'),
  'Squat_with_Bands': ('Resistance tubing variation', 'squat/vid-20084672'),
  'Pushups': ('Modified pushup variation', 'modified-pushup/vid-20084674'),
  'Crunches': ('Abdominal crunch', 'abdominal-crunch/vid-20084664'),
  'Standing_Dumbbell_Calf_Raise': (
    'Dumbbell calf raise',
    'calf-raise/vid-20084681',
  ),
  'Wide-Grip_Lat_Pulldown': (
    'Machine lat pull-down',
    'lat-pull-down/vid-20084683',
  ),
  'Seated_Cable_Rows': ('Machine row variation', 'seated-row/vid-20084688'),
  'One-Arm_Dumbbell_Row': ('Dumbbell row', 'bent-over-row/vid-20084680'),
  'Bodyweight_Walking_Lunge': (
    'Stationary lunge variation',
    'lunge/vid-20084662',
  ),
  'Standing_Dumbbell_Triceps_Extension': (
    'Dumbbell extension variation',
    'triceps-extension/vid-20084676',
  ),
};

class _ExerciseDemo extends StatefulWidget {
  const _ExerciseDemo({super.key, required this.item});
  final Json item;
  @override
  State<_ExerciseDemo> createState() => _ExerciseDemoState();
}

class _ExerciseDemoState extends State<_ExerciseDemo> {
  int frame = 0;
  Timer? loop;
  @override
  void dispose() {
    loop?.cancel();
    super.dispose();
  }

  static final _pending = <String, Future<File>>{};
  static Future<File> _photo(String path) => _pending.putIfAbsent(
    path,
    () => _fetch(path).whenComplete(() {
      _pending.remove(path);
    }),
  );
  static Future<File> _fetch(String path) async {
    final folder = await Directory(
      '${(await paths.getApplicationSupportDirectory()).path}/gym',
    ).create(recursive: true);
    final webp = path.endsWith('.webp');
    final image = File(
      '${folder.path}/${sha256.convert(utf8.encode(webp ? '$_openVersion/$path' : path))}.${webp ? "webp" : "jpg"}',
    );
    if (await image.exists()) return image;
    final response = await pc_http
        .get(
          Uri.https(
            'raw.githubusercontent.com',
            webp
                ? '/laurentwu/open-exercises-dataset/$_openVersion/$path'
                : '/yuhonas/free-exercise-db/main/exercises/$path',
          ),
        )
        .timeout(const Duration(seconds: 12));
    if (response.statusCode != 200 ||
        response.bodyBytes.isEmpty ||
        response.bodyBytes.length > 8000000) {
      throw const FormatException();
    }
    final tmp = await File('${image.path}.${requestKey()}')
        .writeAsBytes(response.bodyBytes, flush: true);
    return tmp.rename(image.path);
  }

  late final images = (widget.item['images'] as List).cast<String>();
  late final frames = [
    for (final path in images)
      _photo(path).then<File?>((v) => v, onError: (_) => null),
  ];
  bool animated = false;
  late final animationFile = _photo(widget.item['webp'])
      .then<File?>((v) => v, onError: (_) => null);
  void next() {
    if (mounted) {
      setState(() => frame = (frame + 1) % images.length);
    }
  }

  void play(int ms) {
    loop?.cancel();
    setState(
      () => loop = ms == 0
          ? null
          : Timer.periodic(Duration(milliseconds: ms), (_) {
              if (mounted && TickerMode.valuesOf(context).enabled) {
                next();
              }
            }),
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      if (widget.item['webp'] != null && (images.isEmpty || animated)) ...[
        SizedBox(
          height: 214,
          width: double.infinity,
          child: FutureBuilder<File?>(
            future: animationFile,
            builder: (_, s) => s.data == null
                ? Center(
                    child: Text(
                      s.connectionState == ConnectionState.done
                          ? 'See steps below'
                          : 'Loading illustration…',
                    ),
                  )
                : animated
                ? Image.file(
                    s.data!,
                    cacheWidth: 440,
                    fit: BoxFit.contain,
                    gaplessPlayback: true,
                    errorBuilder: (_, _, _) => const Text('See steps below'),
                  )
                : _GymThumbnail(widget.item),
          ),
        ),
        TextButton.icon(
          onPressed: () => setState(() => animated = !animated),
          icon: Icon(animated ? Icons.stop_rounded : Icons.play_arrow_rounded),
          label: Text(animated ? 'Stop demonstration' : 'Play demonstration'),
        ),
      ] else if (images.isNotEmpty) ...[
        SizedBox(
          height: 184,
          child: FutureBuilder<File?>(
            future: frames[frame],
            builder: (_, s) => s.data == null
                ? Center(
                    child: Text(
                      s.connectionState == ConnectionState.done
                          ? 'See steps below'
                          : 'Loading illustration…',
                    ),
                  )
                : Image.file(
                    s.data!,
                    height: 184,
                    fit: BoxFit.contain,
                    gaplessPlayback: true,
                    errorBuilder: (_, _, _) => const Text('See steps below'),
                  ),
          ),
        ),
        Wrap(
          children: [
            IconButton(
              tooltip: loop == null ? 'Play demonstration' : 'Pause',
              onPressed: () => play(loop == null ? 900 : 0),
              icon: Icon(loop == null ? Icons.play_arrow : Icons.pause),
            ),
            TextButton(onPressed: () => play(1700), child: const Text('Slow')),
            if (widget.item['webp'] != null)
              TextButton(
                onPressed: () {
                  play(0);
                  setState(() => animated = true);
                },
                child: const Text('Animation'),
              ),
            TextButton(
              onPressed: () {
                play(0);
                next();
              },
              child: const Text('Next frame'),
            ),
          ],
        ),
      ],
      if (_gymVideos[widget.item['id']] case final video?)
        ListTile(
          leading: const Icon(Icons.ondemand_video_rounded),
          title: Text(video.$1),
          subtitle: const Text('Mayo Clinic · Watch in browser'),
          trailing: const Icon(Icons.open_in_new_rounded, size: 18),
          onTap: () async {
            play(0);
            try {
              final uri = Uri.https(
                'www.mayoclinic.org',
                '/healthy-lifestyle/fitness/multimedia/${video.$2}',
              );
              if (await links.launchUrl(
                uri,
                mode: links.LaunchMode.externalApplication,
              )) {
                return;
              }
            } catch (_) {}
            if (context.mounted) {
              notice(
                context,
                'Unable to open the video. The movement guide is available below.',
              );
            }
          },
        ),
      ExpansionTile(
        title: const Text('Movement guide'),
        initiallyExpanded: images.isEmpty && widget.item['webp'] == null,
        children: [
          ListTile(
            title: Text((widget.item['primaryMuscles'] as List).join(', ')),
            subtitle: Text(
              'Equipment · ${widget.item["equipment"]}\nSupporting muscles · ${(widget.item["secondaryMuscles"] as List).join(", ")}',
            ),
          ),
          if (['machine', 'cable'].contains(widget.item['equipment']))
            const Text(
              'Check the machine placard for adjustments. Ask a staff member if this station differs from the example.',
            ),
          for (final (i, s) in (widget.item['instructions'] as List).indexed)
            ListTile(leading: Text('${i + 1}'), title: Text(s)),
          if (widget.item['laterality'] == 'unilateral')
            const Text('Record repetitions per side.'),
          if (widget.item['laterality'] == 'alternating')
            const Text('Count one repetition for each pair of sides.'),
          if ((widget.item['tips'] as List? ?? []).isNotEmpty) ...[
            Text('Form cues', style: heading),
            for (final tip in widget.item['tips'])
              ListTile(
                leading: const Icon(Icons.check_circle_outline),
                title: Text(tip),
              ),
          ] else if (widget.item['category'] == 'strength') ...[
            Text('Common mistakes', style: heading),
            Text(switch (widget.item['tempo']) {
              'squat' =>
                'Avoid bouncing at the bottom or letting your heels lift.',
              'press' => 'Avoid using momentum or letting the weight drop.',
              'pull' =>
                'Avoid shrugging or swinging your torso to finish the pull.',
              'flex' =>
                'Keep the working joint steady. Avoid swinging the weight.',
              'raise' =>
                'Avoid bouncing or shortening your range to finish the set.',
              _ => 'Use a comfortable range. Avoid rushing the return.',
            }),
          ],
          if (widget.item['webp'] != null)
            Text(
              'Open Exercises Dataset · Laurent Wu · CC BY 4.0',
              style: muted,
            ),
          if (images.isNotEmpty || widget.item['webp'] == null)
            Text('Free Exercise DB · yuhonas', style: muted),
          const _GymCredits(),
        ],
      ),
    ],
  );
}
