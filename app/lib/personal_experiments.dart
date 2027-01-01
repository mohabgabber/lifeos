part of 'main.dart';

const _trialOptions = {
  'caffeine': (
    'No caffeine after 4 PM',
    Icons.coffee_rounded,
    14,
    'sleep',
    'Confirm caffeine-free evenings. Logged caffeine after the cutoff counts automatically.',
    960,
  ),
  'walking': (
    'Walk 8,000 steps',
    Icons.directions_walk_rounded,
    21,
    'energy',
    'Steps are automatic. Rate your energy from 1 to 5 each morning.',
    8000,
  ),
  'social': (
    'No social media before noon',
    Icons.phone_android,
    14,
    'morning focus',
    'Daily checks your Social media group. Confirm days without recorded use.',
    0,
  ),
  'bedtime': (
    'Keep a consistent bedtime',
    Icons.bedtime_outlined,
    21,
    'morning focus',
    'Aim for a 30-minute window either side of bedtime. Compare focus the next morning.',
    1380,
  ),
  'training': (
    'Morning or afternoon workouts?',
    Icons.fitness_center,
    28,
    'load',
    'Alternate mornings and afternoons with the same exercise and reps. Compare the heaviest working set in kg.',
    8,
  ),
  'screens': (
    'Screen-free hour before bed',
    Icons.nights_stay,
    14,
    'sleep',
    'Check in before bed. Recorded usage in your Daily groups can flag exceptions.',
    0,
  ),
  'custom': (
    'Ask your own question',
    Icons.edit_note_rounded,
    14,
    'focus',
    'Check in each day and choose what to measure.',
    0,
  ),
};
const _trialUnits = {
  'steps': 'steps',
  'focus': 'min',
  'morning focus': 'min',
  'energy': '/5',
  'sleep': 'h',
  'work': 'min',
  'screen': 'min',
  'exercise': 'min',
  'protein': 'g',
  'load': 'kg',
};

class _TrialSummary extends StatelessWidget {
  const _TrialSummary({required this.summary, required this.open});
  final Json summary;
  final VoidCallback open;
  @override
  Widget build(BuildContext context) {
    final run = summary['run'] as Json?;
    final goals = (summary['goalsToday'] as Json?) ?? {};
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Material(
        color: const Color(0xff233749),
        borderRadius: BorderRadius.circular(16),
        child: InkWell(
          onTap: open,
          borderRadius: BorderRadius.circular(16),
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Icon(
                      Icons.science_outlined,
                      color: Color(0xff90e9d7),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(
                        run?['title'] ?? 'Ongoing goals',
                        style: const TextStyle(
                          color: Colors.white,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    const Icon(Icons.chevron_right, color: Colors.white70),
                  ],
                ),
                if (run != null) ...[
                  const SizedBox(height: 12),
                  TweenAnimationBuilder<double>(
                    duration: MediaQuery.disableAnimationsOf(context)
                        ? Duration.zero
                        : const Duration(milliseconds: 350),
                    tween: Tween(begin: 0, end: run['day'] / run['days']),
                    builder: (_, v, _) => LinearProgressIndicator(
                      value: v,
                      color: const Color(0xff90e9d7),
                      backgroundColor: Colors.white12,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    '${run['status']} · ${run['day']} of ${run['days']} days · ${run['met']} met',
                    style: const TextStyle(color: Colors.white70),
                  ),
                ],
                for (final goal in goals.values)
                  Text(
                    '• ${goal['Title']}',
                    style: const TextStyle(color: Colors.white),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _TrialStudio extends StatefulWidget {
  const _TrialStudio(
    this.api,
    this.zone,
    this.health,
    this.member,
    this.unlocked,
  );
  final String member;
  final bool Function() unlocked;
  final LedgerApi api;
  final String zone;
  final bool health;
  @override
  State<_TrialStudio> createState() => _TrialStudioState();
}

class _TrialStudioState extends State<_TrialStudio> {
  Json view = {};
  late final lease = widget.api.accessRevision;
  bool busy = false, design = false;
  String error = '',
      kind = 'custom',
      outcome = 'focus',
      second = '',
      draft = '',
      exercise = '';
  int days = 14, target = 0, baseline = 0;
  Json? preview;
  String startID = requestKey();
  bool get valid =>
      mounted && lease == widget.api.accessRevision && widget.unlocked();
  late final queue = TrialQueue(
    widget.api,
    widget.health,
    widget.zone,
    () => valid,
    widget.member,
  );
  Timer? retry, lockWatch;
  Route<dynamic>? checkDialog;
  void closeIfLocked() {
    if (!mounted || valid) return;
    lockWatch?.cancel();
    final route = ModalRoute.of(context);
    final dialog = checkDialog;
    if (dialog != null && dialog.isActive) {
      dialog.navigator?.removeRoute(dialog);
    }
    if (route != null && route.isActive) {
      route.navigator?.removeRoute(route);
    }
  }

  @override
  void dispose() {
    retry?.cancel();
    lockWatch?.cancel();
    super.dispose();
  }

  @override
  void initState() {
    super.initState();
    lockWatch = Timer.periodic(
      const Duration(seconds: 1),
      (_) => closeIfLocked(),
    );
    unawaited(send('view'));
  }

  Json get definition => {
    'Kind': kind,
    'Title':
        draft.trim() == _trialOptions[kind]!.$1 &&
            (kind == 'walking' || kind == 'caffeine') &&
            target != _trialOptions[kind]!.$6
        ? description({'Target': target, 'Kind': kind})
        : draft.trim(),
    'Days': days,
    'Target': target,
    'Metric': outcome,
    'Secondary': second,
    'Exercise': exercise.trim(),
    'Baseline': baseline,
  };
  Future<void> send(String op, {String? id, Json? check, String? date}) async {
    if (busy || !valid) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final result = await queue.request({
        'Op': op,
        'ID': id ?? view['id'] ?? '',
        if (op == 'start' || op == 'preview') 'Definition': definition,
        'Check': ?check,
        'Date': ?date,
      }, view);
      if (!valid) return;
      setState(() {
        if (op == 'preview') {
          preview = result;
          return;
        }
        retry?.cancel();
        if (result['offline'] == true) {
          retry = Timer(const Duration(minutes: 1), () {
            if (valid &&
                !busy &&
                !design &&
                ModalRoute.of(context)?.isCurrent == true) {
              unawaited(send('view'));
            }
          });
        }
        view = result;
        design = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          if (e is ApiFailure && const [401, 403, 423].contains(e.code)) {
            view = {};
            preview = null;
          }
          error = reason(e);
        });
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  void configure(String which, [Json? old]) {
    final preset = _trialOptions[which]!;
    setState(() {
      design = true;
      kind = which;
      days = old?['Days'] ?? preset.$3;
      outcome = old?['Metric'] ?? preset.$4;
      second = old?['Secondary'] ?? '';
      target = old?['Target'] ?? preset.$6;
      draft = old?['Title'] ?? (which == 'custom' ? '' : preset.$1);
      exercise = old?['Exercise'] ?? '';
      baseline = 0;
      preview = null;
      startID = requestKey();
    });
  }

  void edit(VoidCallback fn) => setState(() {
    fn();
    preview = null;
  });
  Future<void> checkIn(Json row) async {
    final local = row['PendingCheck'] as Json?;
    final data = Json.of(row['Check'] as Json);
    String describe(Json v) => [
      if (v['Met'] != '') v['Met'],
      if (v['Energy'] != 0) 'Energy ${v['Energy']}',
      if (v['Note'] != '') v['Note'],
    ].join(' · ');
    String met = data['Met'];
    int revision = 0;
    final training = view['trial']['Kind'] == 'training';
    final needsEnergy = [
      view['trial']['Metric'],
      view['trial']['Secondary'],
    ].contains('energy');
    final save = await showDialog<bool>(
      context: context,
      builder: (ctx) {
        checkDialog = ModalRoute.of(ctx);
        return StatefulBuilder(
          builder: (ctx, refresh) => AlertDialog(
            title: Text(row['Date']),
            content: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(view['trial']['Title']),
                  if (local != null) ...[
                    const SizedBox(height: 12),
                    const Text(
                      'This day changed on another device. Review both versions before saving.',
                    ),
                    for (final source in {
                      'On this device': local,
                      'On the server': row['Check'] as Json,
                    }.entries)
                      TextButton(
                        onPressed: () => refresh(() {
                          data.addAll(source.value);
                          met = data['Met'];
                          revision++;
                        }),
                        child: Text(
                          'Use ${source.key.toLowerCase()} · ${describe(source.value)}',
                        ),
                      ),
                  ],
                  const SizedBox(height: 12),
                  if (row['Before'] != true)
                    Wrap(
                      spacing: 8,
                      children: [
                        for (final v in {
                          'yes': training ? 'After noon' : 'Met',
                          'no': training ? 'Morning' : 'Missed',
                          'unknown': 'Unsure',
                          '': 'Use records',
                        }.entries)
                          ChoiceChip(
                            label: Text(v.value),
                            selected: met == v.key,
                            onSelected: (_) => refresh(() => met = v.key),
                          ),
                      ],
                    ),
                  if (needsEnergy) ...[
                    const SizedBox(height: 12),
                    const Text('Morning energy · 1 to 5'),
                    Wrap(
                      spacing: 4,
                      children: [
                        for (int i = 1; i <= 5; i++)
                          ChoiceChip(
                            label: Text('$i'),
                            selected: data['Energy'] == i,
                            onSelected: (v) =>
                                refresh(() => data['Energy'] = v ? i : 0),
                          ),
                      ],
                    ),
                  ],
                  const SizedBox(height: 10),
                  TextFormField(
                    key: ValueKey(revision),
                    initialValue: data['Note'],
                    maxLength: 60,
                    decoration: const InputDecoration(
                      labelText: 'Travel, illness or other changes',
                    ),
                    onChanged: (v) => data['Note'] = v,
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: Text(local == null ? 'Save' : 'Save reviewed version'),
              ),
            ],
          ),
        );
      },
    );
    checkDialog = null;
    if (save == true && valid) {
      await send('check', date: row['Date'], check: {...data, 'Met': met});
    }
  }

  Widget panel(List<Widget> children) => Container(
    padding: const EdgeInsets.all(20),
    margin: const EdgeInsets.only(bottom: 16),
    decoration: BoxDecoration(
      gradient: LinearGradient(
        colors: [
          Color.alphaBlend(
            mint.withValues(alpha: .075),
            Theme.of(context).colorScheme.surface,
          ),
          Theme.of(context).colorScheme.surfaceContainerLow,
        ],
      ),
      borderRadius: BorderRadius.circular(22),
      border: Border.all(color: mint.withValues(alpha: .17)),
    ),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: children,
    ),
  );
  Widget title(String text) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: Text(
      text,
      style: Theme.of(context).textTheme.titleLarge
          ?.copyWith(fontWeight: FontWeight.w700),
    ),
  );
  Widget designer() {
    final vals = rows(preview?['rows'])
        .where((r) => r['Before'] == true && r['Value'] != null)
        .toList();
    final preset = _trialOptions[kind]!;
    final options = {
      for (final m in _trialUnits.keys)
        if (m != 'load' || kind == 'training') m,
    };
    return panel([
      Row(
        children: [
          Icon(preset.$2, color: mint),
          const SizedBox(width: 12),
          Expanded(child: title('Design your experiment')),
          IconButton(
            onPressed: () => setState(() => design = false),
            icon: const Icon(Icons.close),
          ),
        ],
      ),
      Text(preset.$5),
      const SizedBox(height: 18),
      TextFormField(
        key: ValueKey(kind),
        initialValue: draft,
        maxLength: 85,
        decoration: const InputDecoration(labelText: 'Question or habit'),
        onChanged: (v) => edit(() => draft = v),
      ),
      if (kind == 'training')
        TextFormField(
          initialValue: exercise,
          decoration: const InputDecoration(
            labelText: 'Exercise name as logged',
          ),
          onChanged: (v) => edit(() => exercise = v),
        ),
      if (kind == 'training') ...[
        const SizedBox(height: 12),
        TextFormField(
          initialValue: '$target',
          keyboardType: TextInputType.number,
          decoration: const InputDecoration(
            labelText: 'Reps per set',
            helperText: 'Only compare sets at this rep count',
          ),
          onChanged: (v) => edit(() => target = int.tryParse(v) ?? 0),
        ),
      ],
      if (kind == 'walking')
        TextFormField(
          initialValue: '$target',
          keyboardType: TextInputType.number,
          decoration: const InputDecoration(labelText: 'Daily step target'),
          onChanged: (v) => edit(() => target = int.tryParse(v) ?? 0),
        ),
      if (kind == 'bedtime' || kind == 'caffeine')
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(kind == 'bedtime' ? 'Bedtime' : 'Last caffeine cutoff'),
          trailing: Text(
            TimeOfDay(hour: target ~/ 60, minute: target % 60).format(context),
          ),
          onTap: () async {
            final v = await showTimePicker(
              context: context,
              initialTime: TimeOfDay(hour: target ~/ 60, minute: target % 60),
            );
            if (valid && v != null) edit(() => target = v.hour * 60 + v.minute);
          },
        ),
      const SizedBox(height: 14),
      Text('Duration · $days days'),
      Slider(
        value: days.toDouble(),
        min: 3,
        max: 42,
        divisions: 39,
        onChanged: (v) => edit(() => days = v.round()),
      ),
      for (final primary in [true, false])
        Padding(
          padding: const EdgeInsets.only(bottom: 12),
          child: DropdownButtonFormField<String>(
            key: ValueKey((primary, outcome, second)),
            isExpanded: true,
            initialValue: primary ? outcome : second,
            decoration: InputDecoration(
              labelText: primary ? 'Main outcome' : 'Also compare',
            ),
            items: [
              if (!primary)
                const DropdownMenuItem(
                  value: '',
                  child: Text('No second measure'),
                ),
              for (final v in options)
                if (primary || v != outcome && v != 'load')
                  DropdownMenuItem(
                    value: v,
                    child: Text('$v · ${_trialUnits[v]}'),
                  ),
            ],
            onChanged: (v) => edit(() {
              if (primary) {
                outcome = v!;
                if (second == outcome) second = '';
              } else {
                second = v!;
              }
            }),
          ),
        ),
      const Text(
        'Uses available records and check-ins. Cross-app measurements need sharing enabled and unlocked sources.',
      ),
      const SizedBox(height: 14),
      if (preview == null)
        FilledButton(
          onPressed:
              busy ||
                  draft.trim().isEmpty ||
                  kind == 'training' &&
                      (target < 1 || target > 300 || exercise.trim().isEmpty)
              ? null
              : () => send('preview'),
          child: const Text('Check baseline'),
        )
      else ...[
        title('${vals.length} of 14 recent days recorded'),
        if (vals.isNotEmpty)
          Text(
            'Average ${_mean(vals.map((v) => v['Value']).toList()).toStringAsFixed(1)} ${_trialUnits[outcome]}',
          ),
        if (vals.length < 5)
          const Text(
            'There is little data to compare. Collect a baseline first, or start now and fill in missing check-ins.',
          ),
        Wrap(
          spacing: 8,
          children: [
            for (final n in [0, 7, 14])
              ChoiceChip(
                label: Text(n == 0 ? 'Start today' : 'Collect $n days'),
                selected: baseline == n,
                onSelected: (_) => setState(() => baseline = n),
              ),
          ],
        ),
        const SizedBox(height: 14),
        FilledButton.icon(
          onPressed: busy ? null : () => send('start', id: startID),
          icon: const Icon(Icons.play_arrow_rounded),
          label: const Text('Start experiment'),
        ),
      ],
    ]);
  }

  double _mean(List items) => items.isEmpty
      ? 0
      : items.fold<double>(0, (a, b) => a + number(b)) / items.length;
  Widget compare(String key, Json c, bool training) {
    final a = c['before'] as List, b = c['after'] as List;
    final delta = c['delta'] as num?;
    final spread = c['spread'] as num?;
    final unit = _trialUnits[key] ?? '';
    final largest = [_mean(a), _mean(b), .01].reduce((x, y) => x > y ? x : y);
    Widget bar(String label, List data, Color color) => Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Wrap(
            alignment: WrapAlignment.spaceBetween,
            spacing: 12,
            children: [
              Text('$label · ${data.length} days'),
              Text(
                data.isEmpty
                    ? 'No records'
                    : '${_mean(data).toStringAsFixed(1)} $unit',
                style: const TextStyle(fontWeight: FontWeight.bold),
              ),
            ],
          ),
          const SizedBox(height: 8),
          ClipRRect(
            borderRadius: BorderRadius.circular(6),
            child: LinearProgressIndicator(
              minHeight: 10,
              value: _mean(data) / largest,
              color: color,
            ),
          ),
        ],
      ),
    );
    return panel([
      title('${key[0].toUpperCase()}${key.substring(1)}'),
      bar(training ? 'Morning' : 'Baseline', a, const Color(0xff9ea4e3)),
      bar(training ? 'After noon' : 'During', b, mint),
      if (delta == null)
        const Text(
          'Too early to tell. We need at least three recorded days on each side before comparing.',
        )
      else ...[
        Text(
          'Difference  ${delta > 0 ? '+' : ''}${delta.toStringAsFixed(1)} $unit',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        if (spread != null)
          Text(
            'Day-to-day variation in the difference · ${spread.toStringAsFixed(1)} $unit',
          ),
        const SizedBox(height: 8),
        Text(
          delta.abs() < .05 || spread != null && delta.abs() <= spread
              ? 'There’s no clear pattern yet. Repeat with a longer run and similar routines.'
              : 'Try another run before changing your routine. Timing, workload and other changes may explain this difference.',
        ),
      ],
      const Divider(height: 24),
      Text(
        training
            ? 'Uses the heaviest working set each day. Check that the exercises and rep counts were comparable.'
            : 'Each finished day is paired with one earlier day of the same weekday. Missing measurements and today are left out. The comparison includes missed habits too.',
        style: Theme.of(context).textTheme.bodySmall,
      ),
    ]);
  }

  String description(Json t) {
    final v = t['Target'] as int;
    final time = TimeOfDay(
      hour: (v ~/ 60) % 24,
      minute: v % 60,
    ).format(context);
    return switch (t['Kind']) {
      'walking' => 'Walk $v steps a day',
      'caffeine' => 'No caffeine from $time',
      'bedtime' => 'Go to bed within 30 min of $time',
      'training' =>
        'Alternate morning and afternoon · ${t['Exercise']} · $v reps',
      _ => t['Title'] as String,
    };
  }

  Widget report(Json t) {
    final data = rows(view['rows']);
    final active = data.where((d) => d['Before'] == false).toList();
    final yes = active.where((d) => d['Status'] == 'yes').length;
    final unknown = active.where((d) => d['Status'] == 'unknown').length;
    final missing = active.where((d) => d['Value'] == null).length;
    final status = view['status'],
        training = t['Kind'] == 'training',
        kept = view['kept'] == true;
    final complete = status == 'Complete';
    final current = data.where((d) => d['Date'] == view['today']).firstOrNull;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        panel([
          Row(
            children: [
              Icon(_trialOptions[t['Kind']]!.$2, color: mint),
              const SizedBox(width: 10),
              Expanded(child: Text('$status · from ${view['start']}')),
              if (complete) const Text('+100 XP'),
            ],
          ),
          const SizedBox(height: 12),
          title(t['Title']),
          if (description(t) != t['Title']) Text(description(t)),
          const SizedBox(height: 12),
          LinearProgressIndicator(
            value: active.length / t['Days'],
            minHeight: 7,
            borderRadius: BorderRadius.circular(6),
            color: mint,
          ),
          const SizedBox(height: 10),
          Text(
            '${active.length} days tracked · ${t['Days'] - active.length} left',
          ),
          Text(
            training
                ? '$yes after noon · ${active.length - yes - unknown} morning · $unknown unrated'
                : '$yes met · ${active.length - yes - unknown} missed · $unknown unknown',
          ),
          if (view['offline'] != true)
            Text('$missing days without a ${t['Metric']} record'),
          if (current != null &&
              status != 'Paused' &&
              status != 'Stopped' &&
              !(view['offline'] == true &&
                  current['PendingCheck'] != null)) ...[
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: busy ? null : () => checkIn(current),
              icon: const Icon(Icons.edit_rounded),
              label: Text(
                view['offline'] == true
                    ? 'Check in · ${current['Date']}'
                    : 'Check in today',
              ),
            ),
          ],
          const SizedBox(height: 8),
          if (view['offline'] != true)
            Wrap(
              spacing: 12,
              children: [
                if (status == 'Running' || status == 'Paused')
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => send(status == 'Paused' ? 'resume' : 'pause'),
                    child: Text(status == 'Paused' ? 'Resume' : 'Pause'),
                  ),
                if (!complete && status != 'Stopped')
                  TextButton(
                    onPressed: busy
                        ? null
                        : () async {
                            final ok = await showDialog<bool>(
                              context: context,
                              builder: (ctx) => AlertDialog(
                                title: const Text('Stop this experiment?'),
                                content: const Text(
                                  'Your observations will stay in history.',
                                ),
                                actions: [
                                  TextButton(
                                    onPressed: () => Navigator.pop(ctx),
                                    child: const Text('Cancel'),
                                  ),
                                  FilledButton(
                                    onPressed: () => Navigator.pop(ctx, true),
                                    child: const Text('Stop'),
                                  ),
                                ],
                              ),
                            );
                            if (ok == true && valid) await send('stop');
                          },
                    child: const Text('Stop'),
                  ),
                if (complete || status == 'Stopped')
                  OutlinedButton.icon(
                    onPressed: busy ? null : () => configure(t['Kind'], t),
                    icon: const Icon(Icons.replay_rounded),
                    label: const Text('Repeat or adjust'),
                  ),
              ],
            ),
        ]),
        if (complete && view['offline'] != true)
          panel([
            title(kept ? 'Ongoing goal' : 'Keep this as a goal?'),
            Text(description(t)),
            const SizedBox(height: 8),
            const Text(
              'Shown on your overview. Only one goal is kept for the same habit.',
            ),
            const SizedBox(height: 12),
            FilledButton.tonal(
              onPressed: busy ? null : () => send(kept ? 'remove' : 'keep'),
              child: Text(kept ? 'Remove ongoing goal' : 'Keep this goal'),
            ),
          ]),
        if (view['comparison'] != null)
          compare(t['Metric'], view['comparison'], training),
        if (view['secondary'] != null)
          compare(t['Secondary'], view['secondary'], training),
        panel([
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Observations'),
            subtitle: const Text('Tap a day to correct it or add context'),
            children: [
              for (final r in data.reversed)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  onTap:
                      busy ||
                          (view['offline'] == true && r['PendingCheck'] != null)
                      ? null
                      : () => checkIn(r),
                  title: Text(r['Date']),
                  subtitle: Text(
                    [
                      if (r['PendingCheck'] != null)
                        'Review changes'
                      else if (r['localID'] != null)
                        'Pending',
                      if (r['Before'] == true)
                        'Baseline'
                      else if (training && r['Status'] != 'unknown')
                        r['Status'] == 'yes' ? 'Afternoon' : 'Morning'
                      else
                        r['Status'],
                      if (r['Check']['Note'] != '') r['Check']['Note'],
                    ].join(' · '),
                  ),
                  trailing: Text(
                    r['Value'] == null
                        ? '—'
                        : '${number(r['Value']).toStringAsFixed(1)} ${_trialUnits[t['Metric']]}',
                  ),
                ),
            ],
          ),
        ]),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final history = rows(view['runs']);
    final canStart =
        history.isEmpty ||
        ['Complete', 'Stopped'].contains(history.first['status']);
    return Scaffold(
      appBar: AppBar(title: const Text('Personal experiments')),
      body: SafeArea(
        child: Align(
          alignment: Alignment.topCenter,
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 870),
            child: ListView(
              key: ValueKey((design, view['id'])),
              padding: const EdgeInsets.all(16),
              children: [
                if (busy) const LinearProgressIndicator(),
                if (error.isNotEmpty)
                  panel([
                    Text(error),
                    TextButton(
                      onPressed: () => send('view'),
                      child: const Text('Reload'),
                    ),
                  ]),
                if (view['offline'] == true || number(view['pending']) > 0)
                  panel([
                    if (view['offline'] == true)
                      const Text(
                        'Offline · Only your saved check-ins are shown. Measurements will refresh when connected.',
                      ),
                    if (number(view['pending']) > 0)
                      Text("${view['pending']} pending edits"),
                    if ((view['conflicts'] as List?)?.isNotEmpty == true)
                      Text(
                        "Review changes in Observations · ${view['conflicts'].join(', ')}",
                      ),
                    TextButton.icon(
                      onPressed: busy ? null : () => send('view'),
                      icon: const Icon(Icons.sync),
                      label: const Text('Sync now'),
                    ),
                  ]),
                if (design)
                  designer()
                else ...[
                  if (view['finished'] != null && view['finished'] > 0)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 16),
                      child: Row(
                        children: [
                          const Icon(
                            Icons.emoji_events_rounded,
                            color: Colors.amber,
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Text(
                              '${view['finished'] >= 5
                                  ? 'Seasoned researcher'
                                  : view['finished'] >= 3
                                  ? 'Pattern finder'
                                  : 'First discovery'} · ${view['finished']} completed',
                            ),
                          ),
                        ],
                      ),
                    ),
                  if (view['trial'] != null) report(view['trial']),
                  if (canStart &&
                      !busy &&
                      view.isNotEmpty &&
                      view['offline'] != true) ...[
                    title('What would you like to find out?'),
                    if (view['pattern'] != null)
                      panel([
                        title(view['pattern']['title']),
                        Text(view['pattern']['detail']),
                        TextButton(
                          onPressed: () => configure(view['pattern']['kind']),
                          child: const Text('Explore this pattern'),
                        ),
                      ]),
                    LayoutBuilder(
                      builder: (_, box) => Wrap(
                        spacing: 12,
                        runSpacing: 12,
                        children: [
                          for (final p in _trialOptions.entries)
                            SizedBox(
                              width: box.maxWidth >= 610
                                  ? (box.maxWidth - 12) / 2
                                  : box.maxWidth,
                              child: Material(
                                color: Theme.of(context)
                                    .colorScheme
                                    .surfaceContainerHigh,
                                borderRadius: BorderRadius.circular(18),
                                clipBehavior: Clip.antiAlias,
                                child: ListTile(
                                  contentPadding: const EdgeInsets.symmetric(
                                    horizontal: 16,
                                    vertical: 8,
                                  ),
                                  leading: Icon(p.value.$2, color: mint),
                                  title: Text(p.value.$1),
                                  subtitle: Text(
                                    '${p.value.$3} days · ${p.value.$4}',
                                  ),
                                  onTap: () => configure(p.key),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  ],
                  if (history.isNotEmpty) ...[
                    const SizedBox(height: 24),
                    title('History'),
                    for (final h in history)
                      ListTile(
                        selected: view['id'] == h['id'],
                        title: Text(h['title']),
                        subtitle: Text("${h['start']} · ${h['status']}"),
                        trailing: Icon(
                          (view['pendingRuns'] as List?)?.contains(h['id']) ==
                                  true
                              ? Icons.sync_problem
                              : Icons.chevron_right,
                        ),
                        onTap: busy ? null : () => send('view', id: h['id']),
                      ),
                  ],
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
