part of 'main.dart';

// Never persist image bytes, fingerprints, or temporary media locations.
class _ProtectedHealthDraft with WidgetsBindingObserver {
  _ProtectedHealthDraft(this.api, this.storageKey, this.value, this.baseline) {
    WidgetsBinding.instance.addObserver(this);
    timer = Timer.periodic(
      const Duration(milliseconds: 800),
      (_) => unawaited(checkpoint()),
    );
  }
  final LedgerApi api;
  final String storageKey;
  final String Function() value;
  late Timer timer;
  String baseline;
  bool done = false;
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      unawaited(checkpoint());
    }
  }

  Future<void> checkpoint() async {
    if (done) {
      return;
    }
    final raw = value();
    if (baseline == raw) {
      return;
    }
    baseline = raw;
    try {
      await api.exclusiveStorage(
        () => LedgerApi.storage.write(key: storageKey, value: raw),
      );
    } catch (_) {
      baseline = '';
    }
  }

  Future<void> close(bool saved) async {
    timer.cancel();
    WidgetsBinding.instance.removeObserver(this);
    if (!saved) {
      await checkpoint();
    }
    done = true;
    if (saved) {
      try {
        await api.exclusiveStorage(
          () => LedgerApi.storage.delete(key: storageKey),
        );
      } catch (_) {}
    }
  }
}

extension _HealthEdit on _HealthState {
  Future<void> _repeatServing(Json saved) async {
    final id = requestKey(), rev = generation;
    final time = DateTime.now().toIso8601String().substring(11);
    final at = DateTime.parse('${selectedDay}T$time').toUtc().toIso8601String();
    await submit({
      'action': 'save',
      'version': 0,
      'review': true,
      'entry': {
        ...saved,
        'external': id,
        'type': 'meal',
        'source': 'manual',
        'zone': zone,
        'at': at,
        'end': at,
        'notes': '',
      },
    });
    if (!mounted || !active || generation != rev) {
      return;
    }
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(
          edits.isEmpty ? 'Meal logged' : 'Meal saved here · sync pending',
        ),
        action: SnackBarAction(
          label: 'Undo',
          onPressed: () {
            if (active && generation == rev) {
              unawaited(
                run(() => submit({'action': 'undoMeal', 'external': id})),
              );
            }
          },
        ),
      ),
    );
  }

  Widget _familiarMeals(Json values, {Set<String> pins = const {}}) {
    final now = DateTime.now();
    if (selectedDay != _healthDate(now)) {
      return const SizedBox.shrink();
    }
    final byName = <String, Json>{}, score = <String, double>{};
    final kcal = number(currentTargets['kcal']) - number(values['kcal']);
    final protein =
        number(currentTargets['protein']) - number(values['protein']);
    final diet = (currentProfile['diet'] ?? '').toString().trim();
    for (final row in entries) {
      final e = row['entry'] as Json;
      if (!['meal', 'recipe'].contains(e['type']) ||
          rows(e['meal']).isEmpty ||
          avoidsSuggestedMeal(e, diet)) {
        continue;
      }
      final name = (e['name'] ?? '').toString().trim();
      if (name.isEmpty) {
        continue;
      }
      final key = _foodKey(e), info = _mealInfo(e);
      final date = DateTime.tryParse(e['at'] ?? '')?.toLocal();
      if (date == null || date.isAfter(now)) {
        continue;
      }
      final hours = (date.hour - now.hour).abs();
      final fit = kcal > 0 && info['kcal'] <= kcal;
      final rank =
          (pins.contains(key) ? 10000 : 0) +
          1 / (1 + now.difference(date).inDays / 14) +
          (math.min(hours, 24 - hours) <= 2 ? 1.5 : 0) +
          (fit ? 1 : 0) +
          (protein > 0 && info['protein'] >= math.min(protein, 15) ? 1 : 0);
      byName.putIfAbsent(key, () => e);
      score[key] = (score[key] ?? 0) + rank;
    }
    if (byName.isEmpty) {
      return const SizedBox.shrink();
    }
    final keys = score.keys.toList()
      ..sort((a, b) => score[b]!.compareTo(score[a]!));
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 12),
      child: section('From your kitchen', [
        Text(
          'Based on previous meals, time and logged targets. Portions are estimates.',
          style: muted,
        ),
        if (diet.isNotEmpty)
          Text(
            'Filtered using saved ingredient labels and trace warnings. Check the current package for allergens · $diet',
            style: muted,
          ),
        for (final k in keys.take(3))
          Builder(
            builder: (_) {
              final e = byName[k]!, info = _mealInfo(e);
              return ListTile(
                contentPadding: EdgeInsets.zero,
                leading: _packArt(api, rows(e['meal']).first),
                title: Text(e['name']),
                subtitle: Text(
                  '${_healthValue(e["servings"])} serving(s) · ${_healthValue(info["kcal"])} kcal · ${_healthValue(info["protein"])} g protein',
                ),
                onTap: () => run(() => edit('meal', copy: e)),
                trailing: IconButton(
                  tooltip: 'Log this serving',
                  icon: const Icon(Icons.add_circle_outline),
                  onPressed: () =>
                      run(() => _repeatServing(Json.of(e)..remove('kitchen'))),
                ),
              );
            },
          ),
      ]),
    );
  }

  Widget _bodySummary() {
    final body = snapshot['body'] as Json? ?? {};
    final weight = body['weight'],
        height = body['height'],
        goal = currentTargets['weight'];
    final readings = entries
        .map((r) => r['entry'] as Json)
        .where(
          (e) =>
              e['type'] == 'weight' &&
              number(e['value']) > 0 &&
              !(DateTime.tryParse(e['at'] ?? '')?.isAfter(DateTime.now()) ??
                  true),
        )
        .take(30)
        .map((e) => number(e['value']).toDouble())
        .toList()
        .reversed
        .toList();
    return section('Body', [
      Wrap(
        spacing: 28,
        runSpacing: 12,
        children: [
          for (final v in [
            ('Weight', weight, 'kg', 'weight'),
            ('Height', height, 'cm', 'height'),
            if (goal != null) ('Target', goal, 'kg', 'target'),
          ])
            InkWell(
              borderRadius: BorderRadius.circular(12),
              onTap: () => run(
                () => v.$4 == 'target'
                    ? settings()
                    : v.$4 == 'height'
                    ? edit('measurement', copy: {'name': 'Height'})
                    : edit('weight'),
              ),
              child: Padding(
                padding: const EdgeInsets.all(8),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(v.$1, style: muted),
                    gap(6),
                    Text(
                      v.$2 == null
                          ? 'Add ${v.$1.toLowerCase()}'
                          : '${_healthValue(v.$2)} ${v.$3}',
                      style: heading,
                    ),
                    if (body['${v.$4}Source'] != null)
                      Text(body['${v.$4}Source'], style: muted),
                  ],
                ),
              ),
            ),
        ],
      ),
      if (readings.length > 1) ...[
        gap(12),
        SizedBox(
          height: 52,
          width: double.infinity,
          child: CustomPaint(
            painter: Trend([
              for (final n in readings) n - readings.reduce(math.min),
            ]),
          ),
        ),
        Text(
          '${readings.length} readings · ${_healthValue(readings.last - readings.first)} kg change',
          style: muted,
        ),
      ],
    ]);
  }

  Future<void> pinSettings() async {
    final choice = OptionalPinFields();
    final d = <String, dynamic>{};
    var done = false;
    await privateSheet(
      context,
      'Health PIN',
      (draw) => [
        ...choice.fields(d, draw, enabled: grant['pinEnabled'] == true),
        input(d, 'currentPassword', 'Current password', secret: true),
        input(d, 'code', 'Authenticator or recovery code', optional: true),
      ],
      () async {
        await call('pin', choice.payload(d));
        done = true;
      },
    );
    if (done && mounted) {
      generation++;
      await start();
    }
  }

  Future<void> settings({String? selectedMetric}) async {
    final choice = selectedMetric != null
        ? 'Daily targets'
        : await showAppSheet<String>(
            context: context,
            builder: (ctx) => SafeArea(
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.all(20),
                children: [
                  Text('Goals and profile', style: headline),
                  gap(16),
                  for (final row in [
                    (
                      'Profile',
                      'Personal goals, training and food preferences',
                      Icons.person_outline,
                    ),
                    (
                      'Daily targets',
                      'Nutrition, movement and target weight',
                      Icons.track_changes,
                    ),
                    (
                      'Weight',
                      'Log a dated weigh-in',
                      Icons.monitor_weight_outlined,
                    ),
                    ('Height', 'Record current height in cm', Icons.height),
                    if (rows(snapshot['goalHistory']).isNotEmpty)
                      (
                        'Previous targets',
                        'Review or undo a change',
                        Icons.history,
                      ),
                  ])
                    ListTile(
                      leading: Icon(row.$3),
                      title: Text(row.$1),
                      subtitle: Text(row.$2),
                      onTap: () => Navigator.pop(ctx, row.$1),
                    ),
                ],
              ),
            ),
          );
    if (!active || choice == null) {
      return;
    }
    if (choice == 'Weight') {
      return edit('weight');
    }
    if (choice == 'Height') {
      return edit('measurement', copy: {'name': 'Height', 'unit': 'cm'});
    }
    if (choice == 'Profile') {
      if (coachKey.currentState == null) {
        tab = 'Overview';
        redraw();
        await WidgetsBinding.instance.endOfFrame;
      }
      if (active) {
        await coachKey.currentState?.preferences();
      }
      return;
    }
    final previous = Json.of(currentTargets);
    final targets = Json.of(previous);
    if (choice == 'Previous targets') {
      if (!mounted) {
        return;
      }
      final past = await showAppSheet<Json>(
        context: context,
        builder: (ctx) => SafeArea(
          child: ListView(
            shrinkWrap: true,
            padding: const EdgeInsets.all(20),
            children: [
              Text('Previous targets', style: headline),
              for (final entry in rows(snapshot['goalHistory']))
                ListTile(
                  title: Text(
                    _healthDate(DateTime.parse(entry['changed']).toLocal()),
                  ),
                  subtitle: Text(
                    (entry['targets'] as Json).entries
                        .map(
                          (e) =>
                              '${_healthLabel(e.key)} · ${_healthValue(e.value)}',
                        )
                        .join('   '),
                  ),
                  trailing: const Icon(Icons.restore),
                  onTap: () => Navigator.pop(ctx, entry['targets']),
                ),
            ],
          ),
        ),
      );
      if (past == null || !active) {
        return;
      }
      targets
        ..clear()
        ..addAll(past);
    }
    final metrics = {
      ?selectedMetric,
      ..._healthMetrics.keys,
      ...targets.keys,
      for (final d in rows(snapshot['days'])) ...(d['values'] as Json).keys,
    };
    final revision = snapshot['version'];
    if (!mounted) {
      return;
    }
    await privateSheet(
      context,
      'Daily targets',
      (_) => [
        Text(
          'Set your own goals. Clear a field to remove its target.',
          style: muted,
        ),
        gap(16),
        for (final k in metrics)
          input(
            targets,
            k,
            k == 'weight'
                ? 'Target weight · kg'
                : '${_healthLabel(k)} ${_healthMetrics[k] ?? ''}',
            numeric: true,
            optional: true,
          ),
      ],
      () async => submit({
        'action': 'targets',
        '_base': previous,
        ...await _confirmedTargets(previous, targets),
        'version': revision,
      }),
    );
  }

  Future<Json> _confirmedTargets(Json previous, Json targets) async {
    final values = <String, double>{};
    for (final entry in targets.entries) {
      final amount = (entry.value ?? '').toString().trim().replaceAll(',', '.');
      if (amount.isEmpty) {
        continue;
      }
      final value = double.tryParse(amount);
      if (value == null || !value.isFinite || value <= 0 || value > 1e8) {
        throw ApiFailure(
          'Enter a positive number for ${_healthLabel(entry.key)}.',
        );
      }
      values[entry.key] = value;
    }
    final removed = previous.keys.where((k) => !values.containsKey(k)).toList();
    if (removed.isNotEmpty &&
        !await confirm(
          context,
          'Remove these targets?',
          removed.map(_healthLabel).join(', '),
          proceed: 'Remove',
        )) {
      throw const ApiFailure('Your targets have not changed.');
    }
    return {'goals': values, 'clearGoals': removed};
  }

  Future<void> edit(
    String type, {
    Json? row,
    Json? copy,
    Uint8List? droppedPhoto,
    DateTime? clockEnd,
    String? clockSession,
  }) async {
    final initial = row?['entry'] as Json? ?? copy;
    final now = DateTime.now();
    final end =
        clockEnd ??
        DateTime.parse(
          '${selectedDay}T${now.toIso8601String().substring(11, 16)}',
        );
    final start = type == 'workout'
        ? end.subtract(
            Duration(
              minutes: math.max(
                1,
                number(initial?['value']).round() == 0
                    ? 30
                    : number(initial?['value']).round(),
              ),
            ),
          )
        : type == 'sleep'
        ? end.subtract(const Duration(hours: 8))
        : end;
    final d = <String, dynamic>{
      'name': '',
      'value': type == 'water' ? 250 : null,
      'mode': 'override',
      'distance': 0,
      'energy': 0,
      'servings': 1,
      'unit': '',
      'notes': '',
      'barcode': '',
      'zone': zone,
      'sets': <Json>[],
      'meal': <Json>[],
      if (initial != null) ...jsonDecode(jsonEncode(initial)) as Json,
      if (type == 'workout' && clockSession != null)
        'clockSession': clockSession,
      'external': row == null
          ? (type == 'workout' && clockSession != null
                ? 'exercise/$clockSession'
                : requestKey())
          : initial!['external'],
      'type': type,
      'source': 'manual',
      'at': row == null ? start.toUtc().toIso8601String() : initial!['at'],
      'end': row == null ? end.toUtc().toIso8601String() : initial!['end'],
    };
    if (type == 'recipe') d['kitchen'] ??= <String, dynamic>{};
    if (type == 'meal' && row == null) d.remove('kitchen');
    final isMeal = ['meal', 'recipe'].contains(type),
        work = ['workout', 'routine'].contains(type);
    final stamp = generation;
    final cacheKey =
        'health.edit.${sha256.convert(utf8.encode(jsonEncode([key, type, row?["id"], row?["version"], copy?["external"], copy?["name"], ?clockSession])))}';
    String? existing;
    try {
      existing = await LedgerApi.storage.read(key: cacheKey);
    } catch (_) {}
    if (!active || stamp != generation) {
      return;
    }
    if (existing != null) {
      final restored = jsonDecode(existing) as Json;
      final sent =
          row == null &&
              entries.any(
                (e) => e['entry']['external'] == restored['external'],
              ) ||
          edits.any((e) => e['entry']?['external'] == restored['external']);
      if (!sent) {
        if (!mounted) {
          return;
        }
        final resume = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: Text('Continue your $type draft?'),
            content: const Text('An unfinished entry is saved on this device.'),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              TextButton(
                onPressed: () => Navigator.pop(ctx, false),
                child: const Text('Discard'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('Resume'),
              ),
            ],
          ),
        );
        if (!active || stamp != generation || resume == null) {
          return;
        }
        if (resume) {
          d.addAll(restored);
        } else {
          await LedgerApi.storage.delete(key: cacheKey);
        }
      }
    }
    if (!active || stamp != generation) {
      return;
    }
    final sheetContext = context;
    final meal = _MealDraft(this, d);
    var pendingPhoto = droppedPhoto;
    Future<void> time(
      BuildContext ctx,
      String key,
      VoidCallback refresh,
    ) async {
      final old = DateTime.parse(d[key]).toLocal();
      final date = await showDatePicker(
        context: ctx,
        initialDate: old.isAfter(now) ? now : old,
        firstDate: DateTime(1900),
        lastDate: DateTime.now(),
      );
      if (!ctx.mounted || date == null) {
        return;
      }
      final time = await showTimePicker(
        context: ctx,
        initialTime: TimeOfDay.fromDateTime(old),
      );
      if (time != null) {
        d[key] = DateTime(
          date.year,
          date.month,
          date.day,
          time.hour,
          time.minute,
        ).toUtc().toIso8601String();
        d['zone'] = zone;
        refresh();
      }
    }

    final sets = rows(d['sets']).toList();
    if (!sheetContext.mounted) {
      return;
    }
    String capture() => jsonEncode(
      {...d, 'sets': sets, 'meal': meal.parts}..remove('signature'),
    );
    final autosave = _ProtectedHealthDraft(api, cacheKey, capture, capture());
    var saved = false;
    try {
      await privateSheet(
        sheetContext,
        '${row == null ? 'Add' : 'Edit'} $type',
        (refresh) {
          final initial = pendingPhoto;
          if (initial != null && isMeal) {
            pendingPhoto = null;
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (active && meal.live && meal.revision == 0) {
                unawaited(meal.scan(false, refresh, initial));
              }
            });
          }
          return [
            KeyedSubtree(
              key: ValueKey('meal-name-${d['barcode'] ?? ''}'),
              child: input(
                d,
                'name',
                'Name',
                optional:
                    !isMeal &&
                    !work &&
                    !['measurement', 'custom'].contains(type),
                hint: work
                    ? 'Walk, run, cycling, strength'
                    : _healthLabel(type),
              ),
            ),
            if (type == 'workout' && d['clockSession'] != null)
              ListTile(
                leading: const Icon(Icons.timer_outlined),
                title: const Text('Linked Exercise timer'),
                subtitle: const Text(
                  'Only the workout interval counts in Health.',
                ),
                trailing: IconButton(
                  icon: const Icon(Icons.link_off),
                  tooltip: 'Unlink timer',
                  onPressed: () {
                    d.remove('clockSession');
                    refresh();
                  },
                ),
              ),
            if (type == 'steps') ...[
              pick(d, 'mode', 'How to count', {
                'override': 'Replace entire day',
                'interval': 'Replace a time interval',
                'adjustment': 'Add or subtract steps',
              }, (_) => refresh()),
              Text(
                'A full-day value takes priority. For intervals, existing steps are estimated proportionally.',
                style: muted,
              ),
              gap(12),
            ],
            if (!work && !isMeal && type != 'sleep')
              input(
                d,
                'value',
                'Amount · ${_healthMetrics[type] ?? (type == 'measurement' ? 'cm' : 'value')}',
                numeric: true,
              ),
            if (type == 'custom') input(d, 'unit', 'Unit'),
            if (!['recipe', 'routine'].contains(type)) ...[
              for (final k in [
                'at',
                if (type == 'sleep' ||
                    type == 'workout' ||
                    type == 'steps' && d['mode'] == 'interval')
                  'end',
              ])
                tile(
                  Icons.schedule,
                  k == 'at' ? 'Start' : 'End',
                  '${DateTime.parse(d[k]).toLocal().toString().substring(0, 16)} · $zone',
                  () => time(context, k, refresh),
                ),
              gap(12),
            ],
            if (work) ...[
              input(
                d,
                'distance',
                'Distance · km',
                numeric: true,
                optional: true,
              ),
              input(
                d,
                'energy',
                'Active energy · kcal',
                numeric: true,
                optional: true,
              ),
              for (int i = 0; i < sets.length; i++)
                KeyedSubtree(
                  key: ObjectKey(sets[i]),
                  child: Column(
                    children: [
                      input(sets[i], 'exercise', 'Exercise ${i + 1}'),
                      Row(
                        children: [
                          Expanded(
                            child: input(
                              sets[i],
                              'reps',
                              'Reps',
                              numeric: true,
                            ),
                          ),
                          gapX(),
                          Expanded(
                            child: input(
                              sets[i],
                              'load',
                              'Load · kg',
                              numeric: true,
                            ),
                          ),
                        ],
                      ),
                      Row(
                        children: [
                          TextButton(
                            onPressed: () {
                              sets.add(Json.of(sets[i]));
                              refresh();
                            },
                            child: const Text('Repeat set'),
                          ),
                          TextButton(
                            onPressed: () {
                              sets.removeAt(i);
                              refresh();
                            },
                            child: const Text('Remove'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              actionButton('Add set', Icons.add, () {
                sets.add({'exercise': '', 'reps': 10, 'load': 0});
                refresh();
              }),
              gap(14),
            ],
            if (type == 'recipe' &&
                (d['kitchen']['link'] ?? '') != '' &&
                (d['notes'] ?? '') != '')
              _ImportedIngredients(meal, refresh),
            if (isMeal) ...meal.widgets(refresh),
            input(d, 'notes', 'Notes', optional: true, lines: 3),
          ];
        },
        () async {
          if (!active) {
            return;
          }
          final range =
              type == 'sleep' ||
              type == 'workout' ||
              type == 'steps' && d['mode'] == 'interval';
          if (!['routine', 'recipe'].contains(type) &&
              (DateTime.parse(d['at']).isAfter(DateTime.now()) ||
                  range && DateTime.parse(d['end']).isAfter(DateTime.now()))) {
            throw const ApiFailure('Use a time that has already passed.');
          }
          if (range &&
              !DateTime.parse(d['end']).isAfter(DateTime.parse(d['at']))) {
            throw const ApiFailure('The end must be later than the start.');
          }
          if (isMeal && (!meal.reviewed || meal.parts.isEmpty)) {
            throw const ApiFailure(
              'Review the ingredients and portions first.',
            );
          }
          final entry = {
            ...d,
            if (!range) 'end': d['at'],
            for (final k in ['value', 'distance', 'energy', 'servings'])
              k: number(d[k]),
            if (type == 'recipe')
              'kitchen': {
                ...d['kitchen'] as Json,
                for (final k in ['cooked', 'minutes'])
                  k: number(d['kitchen'][k]),
              },
            'meal': meal.cleaned(),
            'sets': [
              for (final set in sets)
                {
                  ...set,
                  'load': number(set['load']),
                  'reps': number(set['reps']).round(),
                },
            ],
          };
          await submit({
            'action': 'save',
            'id': ?row?['id'],
            'version': row?['version'] ?? 0,
            'entry': entry,
            'review': isMeal,
          });
          saved = active && generation == stamp;
        },
      );
    } finally {
      await autosave.close(saved);
      meal.close();
    }
  }
}
