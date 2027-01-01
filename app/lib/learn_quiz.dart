part of 'learning.dart';

const _manualKinds = {
  'free',
  'case',
  'reasoning',
  'chart',
  'spreadsheet',
  'python',
};

Widget _questionChart(Json q) {
  final values = _strings(q['options'])
      .map((v) => double.tryParse(v) ?? 0.0)
      .toList();
  final labels = _strings(q['left']);
  final scale = values.fold<double>(0, (limit, v) => math.max(limit, v.abs()));
  return Column(
    children: [
      for (final (i, v) in values.indexed)
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Row(
            children: [
              Expanded(flex: 2, child: Text(labels.elementAtOrNull(i) ?? '')),
              Expanded(
                flex: 3,
                child: Row(
                  children: [
                    for (final negative in [true, false])
                      Expanded(
                        child: Align(
                          alignment: negative
                              ? Alignment.centerRight
                              : Alignment.centerLeft,
                          child: FractionallySizedBox(
                            widthFactor: (negative == (v < 0) && scale > 0)
                                ? v.abs() / scale
                                : 0,
                            child: Container(
                              height: 12,
                              decoration: BoxDecoration(
                                color: negative
                                    ? Colors.deepOrangeAccent
                                    : _aqua,
                                borderRadius: BorderRadius.circular(4),
                              ),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              Expanded(child: Text(v.toString(), textAlign: TextAlign.end)),
            ],
          ),
        ),
    ],
  );
}

class LearningPerformance extends StatelessWidget {
  const LearningPerformance({
    super.key,
    required this.report,
    required this.practice,
  });
  final Json report;
  final VoidCallback? practice;

  String percent(Json s) =>
      s['graded'] == 0 ? '—' : '${(100 * s['points'] / s['graded']).round()}%';
  @override
  Widget build(BuildContext context) {
    final sessions = rows(report['sessions']);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const Divider(),
        Text('${percent(report)} overall', style: heading),
        Text(
          "${sessions.length} ${sessions.length == 1 ? 'attempt' : 'attempts'} · ${report['unique']} distinct ${report['unique'] == 1 ? 'question' : 'questions'}",
        ),
        gap(8),
        Text(
          'Up to 20 recent attempts in this revision. Scores include partial credit and exclude unmarked responses.',
          style: muted,
        ),
        for (final t in rows(report['topics'])) ...[
          gap(16),
          Row(
            children: [
              Expanded(child: Text(t['name'], style: labelStyle)),
              Text("${percent(t)} · ${t['graded']} graded"),
            ],
          ),
          gap(6),
          LinearProgressIndicator(
            value: t['points'] / t['graded'],
            minHeight: 6,
            borderRadius: BorderRadius.circular(6),
            color: mint,
          ),
        ],
        gap(16),
        if (report['missed'] > 0) ...[
          FilledButton(
            onPressed: practice,
            child: Text(
              "Practice recent misses · ${math.min(100, report['missed'] as int)}",
            ),
          ),
          Text(
            'Practice includes up to 100 questions whose latest marked answer earned less than full credit.',
            style: muted,
          ),
        ] else
          Text(
            report['graded'] > 0
                ? 'All latest graded answers earned full marks.'
                : 'Mark a response to see your progress.',
          ),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: const Text('Attempt history'),
          children: [
            for (final row in sessions)
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(
                  "${DateTime.fromMillisecondsSinceEpoch(row['submitted']).toString().substring(0, 16)} · ${row['timed'] ? 'Timed' : 'Practice'}",
                ),
                subtitle: Text(
                  "${row['graded']} graded${row['pending'] == 0 ? '' : ' · ${row['pending']} unmarked'}",
                ),
                trailing: Text(percent(row), style: labelStyle),
              ),
          ],
        ),
      ],
    );
  }
}

class _Quiz extends StatefulWidget {
  const _Quiz({super.key, required this.host});
  final _LearningState host;
  @override
  State<_Quiz> createState() => _QuizState();
}

class _QuizState extends State<_Quiz> with WidgetsBindingObserver {
  _LearningState get h => widget.host;
  late final Json state = h.state;
  Json get exam => state['exam']['data'];
  late Json draft;
  Json? report;

  Future<void> toggleReport() async {
    if (report != null) {
      setState(() => report = null);
      return;
    }
    final version = state['exam']['version'];
    final data = await h.room.call('exam', {
      'id': state['id'],
      'version': version,
      'action': 'performance',
      'courseRevision': h.course['revision'],
    });
    if (mounted &&
        h.active &&
        !running &&
        state['exam']['version'] == version) {
      setState(() => report = data);
    }
  }

  final form = <String, dynamic>{
    'difficulty': 'adaptive',
    'topic': '',
    'seed': 42,
    'minutes': 0,
    'limit': 20,
  };
  String rememberedQuestion = '';
  int at = 0, offset = 0;
  bool dirty = false, submitting = false;
  Timer? timer, debounce;
  Future<void> chain = Future.value();
  bool get running => exam['order'] != null && exam['submitted'] == 0;
  int get remaining => math.max(
    0,
    ((exam['deadline'] - h.room.now - offset) / 1000).ceil() as int,
  );
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    draft = {...?exam['answers'] as Json?};
    offset = state['exam']['offset'] ?? 0;
    timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!mounted || !running || exam['deadline'] == 0) return;
      setState(() {});
      if (remaining == 0 && !submitting) unawaited(submit());
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState s) {
    if (s == AppLifecycleState.inactive) flush();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    debounce?.cancel();
    flush();
    super.dispose();
  }

  Future<void> command(String action, [Json? data]) {
    final room = h.room;
    final task = chain.then((_) async {
      if (!room.active) return;
      final result = await room.call('exam', {
        'id': state['id'],
        'version': state['exam']['version'],
        'action': action,
        ...?data,
      });
      if (!room.active) return;
      state['exam'] = result;
      offset = result['now'] - room.now;
      result['offset'] = offset;
      report = null;
      if (action == 'start' ||
          action == 'retry' ||
          action == 'practiceMisses') {
        at = 0;
        draft = {};
      }
      if (mounted) setState(() {});
    });
    chain = task.catchError((Object e) {
      if (h.active) {
        h.error = reason(e);
        h.draw();
      }
    });
    return task;
  }

  void flush() {
    if (!dirty || !running) return;
    dirty = false;
    unawaited(
      command('answer', {
        'answers': {...draft},
      }).catchError((Object _) {
        dirty = true;
      }),
    );
  }

  void answer(String id, List<String> values) {
    draft[id] = values;
    dirty = true;
    debounce?.cancel();
    debounce = Timer(const Duration(milliseconds: 400), flush);
    setState(() {});
  }

  Future<void> submit() async {
    if (submitting) return;
    submitting = true;
    dirty = false;
    try {
      await command('submit', {
        'answers': {...draft},
      });
    } catch (_) {
      timer?.cancel();
    } finally {
      submitting = false;
    }
  }

  Widget response(Json q) {
    final id = q['id'] as String,
        values = _strings(draft[id]),
        ordering = q['kind'] == 'ordering',
        left = ordering
            ? List.generate(
                _strings(q['options']).length,
                (i) => 'Position ${i + 1}',
              )
            : _strings(q['left']);
    if (q['kind'] == 'matching' || ordering) {
      final choices = _strings(q['options']);
      void assign(int pos, String v) => answer(
        id,
        List.generate(
          left.length,
          (i) => i == pos
              ? v
              : ordering && v == values.elementAtOrNull(i)
              ? ''
              : values.elementAtOrNull(i) ?? '',
        ),
      );
      return Column(
        children: [
          const Text('Drag an answer to a row or choose from its menu.'),
          Wrap(
            spacing: 8,
            children: [
              for (final choice in choices)
                Draggable<String>(
                  data: choice,
                  feedback: Material(
                    color: Colors.transparent,
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 220),
                      child: Chip(label: Text(choice)),
                    ),
                  ),
                  child: Chip(label: Text(choice)),
                ),
            ],
          ),
          if (q['diagram'] == 'flow')
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 16),
              child: Wrap(
                spacing: 7,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  for (final e in left.indexed) ...[
                    if (e.$1 != 0) const Icon(Icons.arrow_forward),
                    DragTarget<String>(
                      onWillAcceptWithDetails: (v) => choices.contains(v.data),
                      onAcceptWithDetails: (v) => assign(e.$1, v.data),
                      builder: (_, incoming, discarded) => Container(
                        constraints: const BoxConstraints(maxWidth: 175),
                        padding: const EdgeInsets.all(12),
                        decoration: BoxDecoration(
                          color: _sky.withValues(
                            alpha: incoming.isEmpty ? .07 : .24,
                          ),
                          border: Border.all(color: _sky),
                          borderRadius: BorderRadius.circular(14),
                        ),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text('${e.$1 + 1} · ${e.$2}'),
                            Text(
                              (values.elementAtOrNull(e.$1) ?? '').isEmpty
                                  ? 'Drop label here'
                                  : values[e.$1],
                              style: const TextStyle(
                                fontWeight: FontWeight.bold,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          for (final e in left.indexed)
            DragTarget<String>(
              onWillAcceptWithDetails: (v) => choices.contains(v.data),
              onAcceptWithDetails: (v) => assign(e.$1, v.data),
              builder: (_, incoming, discarded) => ColoredBox(
                color: incoming.isEmpty
                    ? Colors.transparent
                    : _sky.withValues(alpha: .18),
                child: pick(
                  {'choice': values.elementAtOrNull(e.$1)},
                  'choice',
                  e.$2,
                  options(choices),
                  (v) => assign(e.$1, v),
                ),
              ),
            ),
        ],
      );
    }
    if (['single', 'multiple', 'truefalse'].contains(q['kind'])) {
      return Column(
        children: [
          for (final (i, choice) in _strings(q['options']).indexed)
            Padding(
              padding: const EdgeInsets.only(bottom: 9),
              child: Material(
                color: _sky.withValues(
                  alpha: values.contains(choice) ? .14 : .035,
                ),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(14),
                  side: BorderSide(
                    color: _sky.withValues(
                      alpha: values.contains(choice) ? .8 : .16,
                    ),
                  ),
                ),
                clipBehavior: Clip.antiAlias,
                child: Semantics(
                  checked: values.contains(choice),
                  inMutuallyExclusiveGroup: q['kind'] != 'multiple',
                  child: InkWell(
                    onTap: () {
                      if (q['kind'] == 'multiple') {
                        answer(
                          id,
                          values.contains(choice)
                              ? values.where((v) => v != choice).toList()
                              : [...values, choice],
                        );
                      } else {
                        answer(id, [choice]);
                      }
                    },
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 14,
                        vertical: 15,
                      ),
                      child: Row(
                        children: [
                          Icon(
                            q['kind'] == 'multiple'
                                ? (values.contains(choice)
                                      ? Icons.check_box
                                      : Icons.check_box_outline_blank)
                                : (values.contains(choice)
                                      ? Icons.radio_button_checked
                                      : Icons.radio_button_unchecked),
                            size: 20,
                            color: values.contains(choice) ? _sky : null,
                          ),
                          const SizedBox(width: 12),
                          Text(
                            i < 26 ? String.fromCharCode(65 + i) : '${i + 1}',
                            style: muted,
                          ),
                          const SizedBox(width: 12),
                          Expanded(
                            child: Text(
                              choice,
                              style: const TextStyle(
                                fontWeight: FontWeight.w500,
                                fontSize: 16,
                                height: 1.35,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      );
    }
    return TextFormField(
      key: ValueKey(id),
      initialValue: values.firstOrNull,
      decoration: InputDecoration(
        labelText: switch (q['kind']) {
          'chart' => 'Interpret the chart',
          'case' => 'Case analysis',
          'python' => 'Python solution · self-review',
          'spreadsheet' => 'Paste cells or formulas · self-review',
          'reasoning' => 'Show your reasoning',
          _ => 'Answer',
        },
      ),
      style: ['python', 'spreadsheet'].contains(q['kind'])
          ? const TextStyle(fontFamily: 'monospace')
          : null,
      maxLines: _manualKinds.contains(q['kind']) ? 7 : 2,
      maxLength: 3000,
      onChanged: (v) => answer(id, [v]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final bank = {
      for (final q in rows(h.course['questions']))
        q['id']: <String, dynamic>{
          ...q,
          'prompt': [
            exam['prompts']?[q['id']] ?? q['prompt'],
            if (q['unit'] != null) "Enter a number in ${q['unit']}.",
            if (q['after'] != null) 'Use the preceding linked result.',
          ].join('\n'),
        },
    };
    Widget? source(String key) {
      final lesson = _reviewLesson(h, bank[key]?['lesson']);
      return lesson == null ? null : _reviewLessonButton(h, lesson, 'Revisit');
    }

    if (bank.isEmpty) {
      return Center(
        child: TextButton(
          onPressed: () => h.run(h.question),
          child: const Text('Add a question'),
        ),
      );
    }
    final order = _strings(exam['order']);
    if (running) {
      if (state['requestedItem'] != null) {
        final point = state.remove('requestedItem');
        final requested = order.indexOf(point);
        if (requested >= 0) at = requested;
      }
      if (order[at] != rememberedQuestion) {
        rememberedQuestion = order[at];
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && h.active && h.widget.visible && running) {
            h.room.api.rememberActivity('learning', state['id'], {
              'kind': 'quiz',
              'archive': rememberedQuestion,
            });
          }
        });
      }
      final q = bank[order[at]]!;
      final guided = exam['hints']?[q['id']] == true;
      final lesson = rows(h.course['lessons'])
          .where((l) => l['id'] == q['lesson'])
          .firstOrNull;
      final hint =
          (q['id'].toString().startsWith('application-')
              ? lesson?['activity']?['hint']
              : null) ??
          switch (q['kind']) {
            'numeric' => 'Write the units of the requested result. Identify the given quantities, substitute and round only at the end.',
            'ordering' => 'Identify what must come first and last. Check each adjacent pair before filling the middle.',
            'matching' => 'Try one unambiguous match and explain the relationship before continuing.',
            'chart' =>
              'Identify the axes and scale before comparing two points.',
            'case' => 'State your decision, cite your evidence and name one assumption that could reverse it.',
            _ => 'Recall a concrete example. Remove one assumption and check how your answer changes.',
          };
      final multiple = q['kind'] == 'multiple';
      bool answered(String key) {
        final values = _strings(draft[key]);
        return values.isNotEmpty &&
            values.every((v) => v.trim().isNotEmpty) &&
            (bank[key]!['kind'] != 'ordering' ||
                values.length == _strings(bank[key]!['options']).length) &&
            (bank[key]!['kind'] != 'matching' ||
                values.length == _strings(bank[key]!['left']).length);
      }

      final count = order.where(answered).length;
      void go(int index) {
        if (index == at || submitting) return;
        FocusScope.of(context).unfocus();
        flush();
        setState(() => at = index);
      }

      final clock = exam['deadline'] == 0
          ? 'Untimed'
          : '${remaining ~/ 60}:${(remaining % 60).toString().padLeft(2, '0')} left';
      final overview = Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _caption(
            Icons.grid_view_rounded,
            '$count of ${order.length} answered',
            _aqua,
          ),
          gap(14),
          _meter(count, order.length, _aqua),
          gap(20),
          Wrap(
            spacing: 7,
            runSpacing: 7,
            children: [
              for (final (i, id) in order.indexed)
                Tooltip(
                  message:
                      'Question ${i + 1} · ${answered(id) ? "Answered" : "Unanswered"}',
                  child: OutlinedButton(
                    style: OutlinedButton.styleFrom(
                      padding: EdgeInsets.zero,
                      minimumSize: const Size(42, 42),
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(12),
                      ),
                      backgroundColor: at == i
                          ? _sky
                          : answered(id)
                          ? _aqua.withValues(alpha: .14)
                          : Colors.transparent,
                      foregroundColor: at == i
                          ? _ink(_sky)
                          : answered(id)
                          ? _aqua
                          : null,
                      side: BorderSide(
                        color: at == i
                            ? _sky
                            : answered(id)
                            ? _aqua.withValues(alpha: .45)
                            : Theme.of(context).dividerColor,
                      ),
                    ),
                    onPressed: () => go(i),
                    child: Text('${i + 1}'),
                  ),
                ),
            ],
          ),
          if (count < order.length) ...[
            gap(14),
            TextButton.icon(
              onPressed: () => go(order.indexWhere((k) => !answered(k))),
              icon: const Icon(Icons.arrow_forward, size: 17),
              label: const Text('First unanswered'),
            ),
          ],
        ],
      );
      final send = FilledButton.tonalIcon(
        icon: const Icon(Icons.done_all, size: 18),
        label: const Text('Submit answers'),
        onPressed: submitting
            ? null
            : () async {
                if (await confirm(
                      context,
                      'Submit exam?',
                      count < order.length
                          ? '${order.length - count} unanswered. Submit anyway?'
                          : 'Review your results after submitting.',
                      proceed: 'Submit',
                    ) &&
                    mounted &&
                    running) {
                  await submit();
                }
              },
      );
      return LayoutBuilder(
        builder: (context, box) {
          final wide = box.maxWidth >= 925;
          final question = _studyList(
            [
              if (!wide)
                ExpansionTile(
                  key: ValueKey(at),
                  tilePadding: EdgeInsets.zero,
                  title: Text('$count of ${order.length} answered'),
                  children: [overview, gap()],
                ),
              _paper(_sky, [
                Wrap(
                  alignment: WrapAlignment.spaceBetween,
                  spacing: 12,
                  runSpacing: 6,
                  children: [
                    Text(
                      'Question ${at + 1} of ${order.length}',
                      style: TextStyle(
                        color: _sky,
                        fontWeight: FontWeight.bold,
                      ),
                    ),
                    Text(clock, style: muted),
                  ],
                ),
                gap(20),
                DefaultTextStyle.merge(
                  style: TextStyle(
                    fontSize: wide ? 21 : 18,
                    fontWeight: FontWeight.w600,
                    height: 1.48,
                  ),
                  child: _mathText(q['prompt']),
                ),
                gap(20),
                if ([
                  'single',
                  'multiple',
                  'truefalse',
                ].contains(q['kind'])) ...[
                  Text(
                    multiple ? 'Select all that apply' : 'Choose one answer',
                    style: muted,
                  ),
                  gap(10),
                ],
                if (q['kind'] == 'chart') ...[_questionChart(q), gap(16)],
                response(q),
                if (exam['deadline'] == 0) ...[
                  if (guided)
                    Text('Guided practice · $hint')
                  else
                    TextButton.icon(
                      icon: const Icon(Icons.lightbulb_outline),
                      label: const Text(
                        'Hint · excludes this answer from independent mastery',
                      ),
                      onPressed: submitting || h.busy
                          ? null
                          : () =>
                                h.run(() => command('hint', {'key': q['id']})),
                    ),
                ],
                gap(18),
                Wrap(
                  alignment: WrapAlignment.end,
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    TextButton.icon(
                      onPressed: at == 0 ? null : () => go(at - 1),
                      icon: const Icon(Icons.chevron_left),
                      label: const Text('Previous'),
                    ),
                    TextButton(onPressed: flush, child: const Text('Save')),
                    if (at < order.length - 1)
                      FilledButton.icon(
                        onPressed: () => go(at + 1),
                        icon: const Icon(Icons.arrow_forward, size: 17),
                        label: const Text('Next'),
                      )
                    else if (!wide)
                      send,
                  ],
                ),
              ]),
              if (!wide && at < order.length - 1) ...[
                gap(14),
                Center(child: send),
              ],
            ],
            width: 790,
            key: ValueKey(q['id']),
          );
          if (!wide) return question;
          return Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1160),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(child: question),
                  SizedBox(
                    width: 298,
                    child: ListView(
                      primary: false,
                      padding: const EdgeInsets.fromLTRB(0, 24, 20, 20),
                      children: [
                        _paper(_aqua, [overview, gap(18), send]),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      );
    }
    final results = exam['results'] as Json? ?? {};
    final topics = <String, List<double>>{};
    for (final k in order) {
      if (results[k]['self'] == true) continue;
      (topics[bank[k]!['topic'] == '' ? 'General' : bank[k]!['topic']] ??= [])
          .add((results[k]['score'] as num).toDouble());
    }
    return _studyList([
      if (order.isNotEmpty)
        _paper(_aqua, [
          _caption(Icons.insights, 'Results', _aqua),
          gap(),
          for (final t in topics.entries)
            Text(
              '${t.key} · ${t.value.reduce((a, b) => a + b).toStringAsFixed(2)} / ${t.value.length}',
            ),
          if (results.values.any((r) => r['self'] == true))
            Text(
              'Mark the free responses below before starting another attempt. Unmarked responses are excluded from scoring.',
              style: muted,
            ),
          if (results.values.any((r) => r['self'] != true && r['score'] < 1))
            TextButton(
              onPressed: () => h.run(
                () => command('retry', {
                  'seed': math.Random.secure().nextInt(1 << 30),
                }),
              ),
              child: const Text('Retry missed questions'),
            ),
          TextButton.icon(
            icon: const Icon(Icons.insights),
            onPressed: h.busy ? null : () => h.run(toggleReport),
            label: Text(report == null ? 'Progress by topic' : 'Hide progress'),
          ),
          if (report != null)
            LearningPerformance(
              report: report!,
              practice: h.busy
                  ? null
                  : () => h.run(
                      () => command('practiceMisses', {
                        'seed': exam['seed'],
                        'courseRevision': h.course['revision'],
                      }),
                    ),
            ),
        ]),
      gap(),
      if (!h.localReading)
        Wrap(
          spacing: 8,
          children: [
            TextButton(
              onPressed: h.busy
                  ? null
                  : () => h.run(() => h.beginAssessment(limit: 5)),
              child: const Text('Placement check'),
            ),
            TextButton(
              onPressed: h.busy
                  ? null
                  : () =>
                        h.run(() => h.beginAssessment(limit: 30, minutes: 45)),
              child: const Text('Course capstone'),
            ),
            TextButton(
              onPressed: h.busy ? null : () => h.run(h.evidenceSheet),
              child: const Text('Mistake bank'),
            ),
          ],
        ),
      _paper(_sky, [
        _caption(
          Icons.quiz_outlined,
          '${bank.length} questions available',
          _sky,
        ),
        gap(),
        TextButton.icon(
          icon: const Icon(Icons.timer_outlined),
          label: Text(
            'Mock exam · 30 min · ${math.min(30, bank.length)} questions',
          ),
          onPressed: h.busy
              ? null
              : () => h.run(
                  () => command('start', {
                    'minutes': 30,
                    'limit': math.min(30, bank.length),
                    'seed': math.Random().nextInt(2147483647),
                  }),
                ),
        ),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          initiallyExpanded: order.isEmpty,
          title: const Text('New attempt'),
          children: [
            pick(
              form,
              'topic',
              'Topic',
              {
                '': 'All topics',
                for (final q in bank.values)
                  if (q['topic'] != '') q['topic']: q['topic'],
              },
              (_) => setState(() {}),
              optional: true,
            ),
            pick(
              form,
              'difficulty',
              'Difficulty',
              {
                'adaptive': 'Adaptive · start with weak topics',
                '': 'Mixed difficulty',
                'recall': 'Recall · single choice',
                'applied': 'Applied · multiple choice and fill',
                'advanced': 'Advanced · numeric, matching and free responses',
              },
              (_) => setState(() {}),
              optional: true,
            ),
            input(form, 'limit', 'Questions · up to 100', numeric: true),
            input(form, 'minutes', 'Minutes · 0 for practice', numeric: true),
            ExpansionTile(
              title: const Text('Advanced'),
              children: [input(form, 'seed', 'Shuffle seed', numeric: true)],
            ),
            gap(16),
            actionButton(
              'Start',
              Icons.play_arrow,
              () => h.run(
                () => command('start', {
                  'topic': form['topic'],
                  'difficulty': form['difficulty'],
                  for (final k in ['limit', 'minutes', 'seed'])
                    k: int.tryParse('${form[k]}') ?? -1,
                }),
              ),
            ),
          ],
        ),
      ]),
      gap(),
      for (final k in order)
        section(bank[k]!['kind'], [
          _mathText(bank[k]!['prompt']),
          if (bank[k]!['kind'] == 'chart') _questionChart(bank[k]!),
          if (['matching', 'ordering'].contains(bank[k]!['kind']))
            for (final (i, v) in _strings(results[k]['key']).indexed)
              Text(
                "${bank[k]!['kind'] == 'matching' ? _strings(bank[k]!['left'])[i] : i + 1} · ${_strings(exam['answers'][k]).elementAtOrNull(i) == v ? 'Correct' : 'Expected'} · $v",
              ),
          gap(),
          Text("Your answer · ${_strings(exam['answers'][k]).join(', ')}"),
          Text(
            "${results[k]['self'] ? 'Mark your answer' : '${(results[k]['score'] * 100).round()}%'} · ${_strings(results[k]['key']).join(', ')}",
            style: labelStyle,
          ),
          _mathText(results[k]['explanation']),
          if (results[k]['self'] == true || results[k]['score'] < 1) ?source(k),
          if (results[k]['self'] && bank[k]!['kind'] == 'case')
            _MemoReview(
              key: ValueKey((exam['start'], k)),
              enabled: _strings(exam['answers'][k]).join().trim().isNotEmpty,
              busy: h.busy,
              mark: (score) =>
                  h.run(() => command('mark', {'key': k, 'limit': score})),
            )
          else if (results[k]['self'])
            Wrap(
              children: [
                for (final score in [0, 25, 50, 75, 100])
                  TextButton(
                    onPressed: () => h.run(
                      () => command('mark', {'key': k, 'limit': score}),
                    ),
                    child: Text('$score%'),
                  ),
              ],
            ),
        ]),
    ]);
  }
}

class _MemoReview extends StatefulWidget {
  const _MemoReview({
    super.key,
    required this.enabled,
    required this.busy,
    required this.mark,
  });
  final bool enabled, busy;
  final ValueChanged<int> mark;
  @override
  State<_MemoReview> createState() => _MemoReviewState();
}

class _MemoReviewState extends State<_MemoReview> {
  final selected = <int>{};
  static const criteria = [
    ('Decision', 'Make the recommendation explicit.'),
    (
      'Evidence',
      'Show the calculation or observation supporting the decision.',
    ),
    ('Reasoning', 'Explain how the evidence leads to the conclusion.'),
    ('Uncertainty', 'State which assumption could change the result.'),
  ];
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      const Text('Self-review · compare your memo with the model answer'),
      if (!widget.enabled) const Text('Blank responses receive no credit.'),
      for (final (i, pair) in criteria.indexed)
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(pair.$1),
          subtitle: selected.contains(i) ? null : Text(pair.$2),
          value: selected.contains(i),
          onChanged: !widget.enabled || widget.busy
              ? null
              : (v) => setState(() {
                  if (v == true) {
                    selected.add(i);
                  } else {
                    selected.remove(i);
                  }
                }),
        ),
      FilledButton.tonal(
        onPressed: widget.busy
            ? null
            : () => widget.mark(widget.enabled ? selected.length * 25 : 0),
        child: Text(
          'Save self-review · ${widget.enabled ? selected.length * 25 : 0}%',
        ),
      ),
    ],
  );
}
