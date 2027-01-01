part of 'learning.dart';

class _StudyPlan extends StatefulWidget {
  const _StudyPlan(this.host);
  final _LearningState host;
  @override
  State<_StudyPlan> createState() => _StudyPlanState();
}

class _StudyPlanState extends State<_StudyPlan> {
  _LearningState get h => widget.host;
  Json plan = {};
  String cursor = '', error = '';
  bool busy = false;
  @override
  void initState() {
    super.initState();
    unawaited(load(''));
  }

  Future<void> load(String at, {Json? goal}) async {
    if (busy || !h.active) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      if (goal != null) await h.call('academy', goal);
      if (!mounted || !h.active) return;
      final result = await h.call('academy', {
        'action': 'studyPlan',
        'cursor': at,
      });
      if (mounted && h.active) {
        plan = result;
        cursor = at;
      }
    } catch (e) {
      error = reason(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> schedule(Json c) async {
    final today = DateTime.parse(plan['today']);
    DateTime? exam = DateTime.tryParse(c['examDay']);
    int minutes = c['daily'];
    final rest = Set<int>.from(c['rest'] ?? []);
    const weekdays = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
    final save = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, update) => AlertDialog(
          title: const Text('Study schedule'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(c['title']),
                const SizedBox(height: 16),
                Text('$minutes minutes per day', style: heading),
                Slider(
                  value: minutes.toDouble(),
                  min: 5,
                  max: 240,
                  divisions: 235,
                  label: '$minutes',
                  onChanged: (v) => update(() => minutes = v.round()),
                ),
                const Text('Rest days'),
                Wrap(
                  spacing: 5,
                  children: [
                    for (int i = 1; i <= 7; i++)
                      FilterChip(
                        label: Text(weekdays[i - 1]),
                        selected: rest.contains(i),
                        onSelected: rest.length == 6 && !rest.contains(i)
                            ? null
                            : (v) => update(() {
                                if (v) {
                                  rest.add(i);
                                } else {
                                  rest.remove(i);
                                }
                              }),
                      ),
                  ],
                ),
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Icons.event_outlined),
                  title: Text(
                    exam == null
                        ? 'Choose exam date'
                        : exam!.toIso8601String().split('T').first,
                  ),
                  subtitle: const Text('Optional'),
                  trailing: exam == null
                      ? null
                      : IconButton(
                          tooltip: 'Clear exam date',
                          onPressed: () => update(() => exam = null),
                          icon: const Icon(Icons.clear),
                        ),
                  onTap: () async {
                    final initial = exam == null || exam!.isBefore(today)
                        ? today
                        : exam!;
                    final picked = await showDatePicker(
                      context: context,
                      firstDate: today,
                      lastDate: DateTime(
                        math.max(today.year + 20, initial.year),
                        12,
                        31,
                      ),
                      initialDate: initial,
                    );
                    if (context.mounted && picked != null) {
                      update(() => exam = picked);
                    }
                  },
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('Save schedule'),
            ),
          ],
        ),
      ),
    );
    if (save != true || !mounted) return;
    await load(
      cursor,
      goal: {
        'action': 'examGoal',
        'id': c['id'],
        'version': c['version'],
        'goal': {
          'daily': minutes,
          'rest': rest.toList()..sort(),
          'examDay': exam?.toIso8601String().split('T').first ?? '',
        },
      },
    );
  }

  Widget path(Json c) {
    final detail = [
      if (c['reviews'] > 0) "${c['reviews']} cards due",
      if (c['misses'] > 0) "${c['misses']} missed questions",
      if (c['dueLessons'] > 0) "${c['dueLessons']} lessons to revise",
      if (c['next'] != '') "Next review ${c['next']}",
      if (c['examDay'] != '') "Exam ${c['examDay']}",
    ];
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(c['title'], style: heading),
          if (detail.isNotEmpty) Text(detail.join(' · ')),
          const SizedBox(height: 6),
          Text(
            c['minutes'] == 0
                ? 'Planned work complete'
                : "~${c['minutes']} min of work · ${c['days']} days at ${c['daily']} min/day",
            style: muted,
          ),
          if (c['resting'] == true)
            const Text('Rest day · your next session can wait.'),
          if (c['phase'] != null) Text(c['phase']),
          if (c['minutes'] > 0 && c['projected'] != null)
            Text(
              "Estimated finish ${c['projected']} · pace and future recall may change this estimate.",
              style: muted,
            ),
          if (c['deadline'] >= 0 &&
              c['studyDays'] != null &&
              c['days'] > c['studyDays'])
            Text(
              c['studyDays'] == 0
                  ? 'No study days left before the exam. Adjust your schedule.'
                  : "This plan needs ~${(c['minutes'] / c['studyDays']).ceil()} min per study day. Adjust your target or choose a later exam.",
            ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
              FilledButton.tonal(
                onPressed: busy
                    ? null
                    : () => h.run(
                        () => h.enter(
                          c['id'],
                          mode: c['mode'],
                          requested: c['mode'] == 'Courses' && c['lesson'] != ''
                              ? c['lesson']
                              : null,
                        ),
                      ),
                child: Text(c['action']),
              ),
              TextButton.icon(
                onPressed: busy ? null : () => schedule(c),
                icon: const Icon(Icons.event_note_outlined),
                label: const Text('Schedule'),
              ),
            ],
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final courses = rows(plan['courses']), topics = rows(plan['topics']);
    final insights = h.area == 'Insights';
    if (h.area == 'Flashcards') {
      final decks = courses.where((c) => c['cards'] > 0 && c['reviews'] > 0);
      return Column(
        children: [
          if (busy) const LinearProgressIndicator(),
          if (error.isNotEmpty) Text(error),
          if (decks.isEmpty && !busy)
            const Text('No reviews due on this page.'),
          for (final deck in decks)
            ListTile(
              leading: const Icon(Icons.play_circle_fill_outlined),
              title: Text(deck['title']),
              subtitle: Text("${deck['reviews']} reviews due"),
              onTap: () => h.run(() => h.enter(deck['id'], mode: 'Flashcards')),
            ),
          if ((plan['next'] ?? '') != '')
            TextButton(
              onPressed: () => load(plan['next']),
              child: const Text('More decks'),
            ),
          if (cursor != '')
            TextButton(
              onPressed: () => load(''),
              child: const Text('First decks'),
            ),
        ],
      );
    }
    if (!insights && courses.isNotEmpty) {
      final saved = courses
          .where((v) => v['id'] == h.studySession['course'])
          .firstOrNull;
      final recent = courses.reduce(
        (a, b) => b['lastRead'] > a['lastRead'] ? b : a,
      );
      final current = saved ?? recent;
      return Padding(
        padding: const EdgeInsets.only(bottom: 20),
        child: _paper(_aqua, [
          _SessionPlan(h, current, key: ValueKey(current['id'])),
        ]),
      );
    }
    int count(String field) =>
        courses.fold<int>(0, (total, c) => total + (c[field] as int? ?? 0));
    if (error == '' &&
        courses.isEmpty &&
        cursor.isEmpty &&
        (plan['next'] ?? '') == '') {
      if (insights) {
        return busy
            ? const LinearProgressIndicator()
            : const Text(
                'Start a lesson or review a card to build your study history.',
              );
      }
      return const SizedBox.shrink();
    }
    return Container(
      margin: const EdgeInsets.only(bottom: 20),
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(22),
        gradient: const LinearGradient(
          colors: [Color(0x2443adad), Color(0x107675d8)],
        ),
        border: Border.all(color: const Color(0x3e73d5ce)),
      ),
      child: Material(
        type: MaterialType.transparency,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    insights ? "Review workload" : "Today's study plan",
                    style: headline,
                  ),
                ),
                IconButton(
                  tooltip: 'Refresh study plan',
                  onPressed: busy ? null : () => load(cursor),
                  icon: const Icon(Icons.refresh),
                ),
              ],
            ),
            if (busy) const LinearProgressIndicator(),
            if (error.isNotEmpty) Text(error),
            if (insights && courses.isNotEmpty) ...[
              Text('Across these ${courses.length} courses', style: muted),
              gap(8),
              Wrap(
                spacing: 10,
                runSpacing: 10,
                children: [
                  for (final item in [
                    ('Cards due', 'reviews', _sky),
                    ('Missed questions', 'misses', _iris),
                    ('Lessons to revisit', 'dueLessons', _aqua),
                  ])
                    Container(
                      padding: const EdgeInsets.all(14),
                      decoration: BoxDecoration(
                        color: item.$3.withValues(alpha: .1),
                        borderRadius: BorderRadius.circular(16),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(item.$1),
                          Text(
                            count(item.$2).toString(),
                            style: TextStyle(
                              fontSize: 24,
                              fontWeight: FontWeight.w800,
                              color: item.$3,
                            ),
                          ),
                        ],
                      ),
                    ),
                ],
              ),
              if (topics.isEmpty)
                const Text(
                  'Complete a graded quiz or review a card to see topic mastery.',
                ),
            ],
            if (courses.isNotEmpty) path(courses.first),
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text('Course planner · ${courses.length} courses'),
              children: [
                PaneCards(
                  children: [
                    for (final c in courses.skip(1))
                      Container(
                        margin: const EdgeInsets.only(bottom: 10),
                        padding: const EdgeInsets.symmetric(
                          horizontal: 14,
                          vertical: 6,
                        ),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: .12),
                          borderRadius: BorderRadius.circular(16),
                        ),
                        child: path(c),
                      ),
                  ],
                ),
                Text(
                  'Estimates allow 12 minutes per remaining lesson, 2 per developing card or question, and 5 per scheduled revision. Actual recall can take longer.',
                  style: muted,
                ),
              ],
            ),
            if (topics.isNotEmpty)
              ExpansionTile(
                tilePadding: EdgeInsets.zero,
                initiallyExpanded: insights,
                title: const Text('Topic mastery · weakest first'),
                children: [
                  Text(
                    'Based on graded quiz answers and card intervals toward 21 days across these courses.',
                    style: muted,
                  ),
                  PaneCards(
                    minimum: 290,
                    children: [
                      for (final t in topics)
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          title: Text(t['name']),
                          subtitle: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              LinearProgressIndicator(
                                value: t['confidence'] / 100,
                              ),
                              Text(
                                "${t['confidence']}% · ${t['count']} results · ${t['courses']} course${t['courses'] == 1 ? '' : 's'}",
                              ),
                            ],
                          ),
                        ),
                    ],
                  ),
                ],
              ),
            Wrap(
              children: [
                if (cursor.isNotEmpty)
                  TextButton(
                    onPressed: busy ? null : () => load(''),
                    child: const Text('First courses'),
                  ),
                if ((plan['next'] ?? '') != '')
                  TextButton(
                    onPressed: busy ? null : () => load(plan['next']),
                    child: const Text('Next courses'),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
