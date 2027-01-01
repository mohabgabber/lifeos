part of 'learning.dart';

extension _LessonEvidence on _LearningState {
  Widget evidenceLibrary() => ExpansionTile(
    title: const Text('Knowledge map and mistakes'),
    initiallyExpanded: true,
    children: [
      for (final item in library.where((c) => c['kind'] == 'course'))
        ListTile(
          leading: courseIcon(item['data']['title']),
          title: Text(item['data']['title']),
          onTap: () => run(() async {
            await enter(item['id']);
            if (active) {
              await evidenceSheet();
            }
          }),
        ),
    ],
  );
  Future<void> evidenceSheet() async {
    final owner = state;
    final result = await call('evidence', {'id': owner['id']});
    if (!mounted || !active || !identical(owner, state)) {
      return;
    }
    final lessons = rows(course['lessons']), initial = rows(result['mistakes']);
    var mistakes = initial;
    int offset = 0, total = result['count'];
    var fetching = false;
    String? pageError;
    Future<void> move(BuildContext ctx, StateSetter redraw, int index) async {
      redraw(() {
        fetching = true;
        pageError = null;
      });
      try {
        final page = await call('evidence', {
          'id': owner['id'],
          'offset': index,
        });
        if (!ctx.mounted || !active || !identical(owner, state)) {
          return;
        }
        mistakes = rows(page['mistakes']);
        total = page['count'];
        offset = page['offset'];
      } catch (e) {
        pageError = reason(e);
      } finally {
        if (ctx.mounted) {
          redraw(() {
            fetching = false;
          });
        }
      }
    }

    final entries = {for (final l in lessons) l['id']: l};
    final byModule = <String, List<Json>>{}, subjects = <String, List<Json>>{};
    String status(Json l) {
      final Json f = result['lessons'][l['id']];
      if (f['lapses'] >= 2 && f['lapses'] >= f['recalled']) {
        return 'Frequently forgotten';
      }
      if (f['graded'] > 0 && f['correct'] * 2 < f['graded']) {
        return 'Needs reinforcement';
      }
      if (['Retained', 'Mastered'].contains(f['stage'])) {
        return 'Strong';
      }
      if (f['graded'] == 0 &&
          f['delayed'] == 0 &&
          progress['done'][l['id']] != true) {
        return 'Unseen';
      }
      return 'Learning';
    }

    String aggregate(List<Json> group) {
      final strong = group.where((l) => status(l) == 'Strong').length;
      final done = group.where((l) => progress['done'][l['id']] == true).length;
      final mastered = group
          .where((l) => result['lessons'][l['id']]['stage'] == 'Mastered')
          .length;
      return '$done / ${group.length} complete · $strong strong · $mastered mastered';
    }

    for (final l in lessons) {
      if ((l['subject'] ?? '') != '') {
        subjects.putIfAbsent(l['subject'], () => []).add(l);
      }
      byModule.putIfAbsent(l['section'] ?? '', () => []).add(l);
    }
    Json? focus = entries[lesson] ?? lessons.firstOrNull;
    final retained = lessons
        .where(
          (l) => [
            'Mastered',
            'Retained',
          ].contains(result['lessons'][l['id']]['stage']),
        )
        .length;
    void jump(BuildContext ctx, Json l) {
      Navigator.pop(ctx);
      sectionName = 'Lessons';
      openLesson(l);
    }

    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      showDragHandle: true,
      builder: (ctx) => FractionallySizedBox(
        heightFactor: .85,
        child: ListView(
          padding: const EdgeInsets.all(20),
          children: [
            Text('Knowledge map', style: headline),
            Text(
              '$retained / ${lessons.length} lessons with retained evidence. Reading alone earns no mastery. Quiz evidence includes all compatible attempts for this revision.',
            ),
            Text(aggregate(lessons)),
            Text(
              retained == 0
                  ? 'Readiness uncertain. Add delayed recall and independent application.'
                  : 'Try a timed mock to check readiness. These results cannot predict a pass.',
            ),
            if (!localReading && rows(course['questions']).isNotEmpty)
              TextButton.icon(
                icon: const Icon(Icons.timer_outlined),
                label: const Text('Start a 20-minute mock'),
                onPressed: () {
                  Navigator.pop(ctx);
                  run(() => beginAssessment(minutes: 20));
                },
              ),
            if (lessons.isNotEmpty &&
                lessons.every((l) => progress['done'][l['id']] == true))
              Card(
                child: ListTile(
                  leading: const Icon(Icons.workspace_premium, size: 36),
                  title: const Text('Personal completion certificate'),
                  subtitle: SelectableText(
                    "${course['title']} · ${lessons.length} lessons completed · revision ${course['revision']}\nPersonal study record. No academic accreditation or mastery implied.",
                  ),
                ),
              ),
            if (rows(result['retention']).isNotEmpty)
              ExpansionTile(
                title: const Text('Retention history'),
                subtitle: const Text(
                  'Successful delayed recalls · last 12 active months',
                ),
                children: [
                  for (final m in rows(result['retention']))
                    ListTile(
                      title: Text(m['month']),
                      subtitle: LinearProgressIndicator(
                        value: m['correct'] / m['total'],
                      ),
                      trailing: Text("${m['correct']} / ${m['total']}"),
                    ),
                ],
              ),
            ExpansionTile(
              title: const Text('Course achievements'),
              subtitle: const Text('Current evidence · no additional XP'),
              children: [
                for (final b in rows(result['badges']))
                  ListTile(
                    leading: Icon(
                      b['count'] >= b['target']
                          ? Icons.emoji_events
                          : Icons.emoji_events_outlined,
                    ),
                    title: Text(b['title']),
                    subtitle: Text(b['criterion']),
                    trailing: Text("${b['count']} / ${b['target']}"),
                  ),
              ],
            ),
            if (focus != null)
              ExpansionTile(
                title: const Text('Explore prerequisites'),
                children: [
                  StatefulBuilder(
                    builder: (ctx, refresh) {
                      final center = focus!;
                      final parents = _strings(center['requires'])
                          .map((id) => entries[id])
                          .whereType<Json>()
                          .toList();
                      final children = lessons
                          .where(
                            (l) =>
                                _strings(l['requires']).contains(center['id']),
                          )
                          .toList();
                      Widget branch(List<Json> group) => Wrap(
                        alignment: WrapAlignment.center,
                        spacing: 8,
                        runSpacing: 6,
                        children: [
                          for (final node in group)
                            ActionChip(
                              avatar: Icon(
                                status(node) == 'Strong'
                                    ? Icons.check_circle_outline
                                    : Icons.hub_outlined,
                              ),
                              label: Text("${node['title']} · ${status(node)}"),
                              onPressed: () => refresh(() => focus = node),
                            ),
                        ],
                      );
                      return Column(
                        children: [
                          if (parents.isNotEmpty) ...[
                            const Text('Builds on'),
                            branch(parents),
                            const Icon(Icons.arrow_downward),
                          ] else
                            const Text('No prerequisite lessons'),
                          FilledButton.tonalIcon(
                            icon: const Icon(Icons.menu_book),
                            onPressed: () => jump(ctx, center),
                            label: Text(
                              "${center['title']} · ${status(center)}",
                            ),
                          ),
                          if (children.isNotEmpty) ...[
                            const Icon(Icons.arrow_downward),
                            const Text('Leads to'),
                            branch(children),
                          ] else
                            const Text('No dependent lessons'),
                          if (parents.isEmpty && children.isEmpty)
                            const Text(
                              'The author has not linked this lesson.',
                            ),
                          TextButton(
                            onPressed: () => refresh(
                              () => focus =
                                  lessons[(lessons.indexOf(center) + 1) %
                                      lessons.length],
                            ),
                            child: const Text('Next lesson on map'),
                          ),
                        ],
                      );
                    },
                  ),
                ],
              ),
            for (final e in subjects.entries)
              ExpansionTile(
                title: Text(e.key),
                subtitle: Text(aggregate(e.value)),
                children: [
                  for (final group in byModule.entries.where(
                    (g) => g.value.first['subject'] == e.key,
                  ))
                    ListTile(
                      title: Text(group.value.first['module'] ?? group.key),
                      subtitle: Text(aggregate(group.value)),
                      onTap: () => jump(ctx, group.value.first),
                    ),
                ],
              ),
            gap(12),
            StatefulBuilder(
              builder: (pageCtx, redraw) => ExpansionTile(
                title: Text("Mistake bank · $total"),
                subtitle: Text(
                  total == 0
                      ? 'No mistakes yet'
                      : '${offset + 1}–${offset + mistakes.length} · including corrected answers',
                ),
                initiallyExpanded: mistakes.isNotEmpty,
                children: [
                  if (pageError != null) Text(pageError!),
                  if (total > 100 || offset > 0)
                    Wrap(
                      children: [
                        TextButton(
                          onPressed: fetching || offset == 0
                              ? null
                              : () => move(pageCtx, redraw, offset - 100),
                          child: const Text('Newer mistakes'),
                        ),
                        TextButton(
                          onPressed:
                              fetching || offset + mistakes.length >= total
                              ? null
                              : () => move(pageCtx, redraw, offset + 100),
                          child: const Text('Older mistakes'),
                        ),
                        if (fetching) const LinearProgressIndicator(),
                      ],
                    ),
                  for (final m in mistakes)
                    ExpansionTile(
                      key: ValueKey("${m['source']}/${m['id']}"),
                      title: Text(m['prompt']),
                      subtitle: Text(
                        "${m['topic']} · ${m['errors']} misses · ${m['later']} later successes",
                      ),
                      children: [
                        if (m['answer'] != '')
                          Text("Your response · ${m['answer']}"),
                        SelectableText(m['explanation']),
                        Wrap(
                          children: [
                            if (entries[m['lesson']] case final l?)
                              TextButton(
                                onPressed: () => jump(ctx, l),
                                child: Text(l['title']),
                              ),
                            if (m['source'] == 'exam')
                              TextButton(
                                onPressed: () {
                                  Navigator.pop(ctx);
                                  unawaited(
                                    beginAssessment(
                                      key: m['id'],
                                      limit: 1,
                                    ).catchError((Object e) {
                                      error = reason(e);
                                      draw();
                                    }),
                                  );
                                },
                                child: const Text('Retry'),
                              ),
                            if (m['source'] == 'card')
                              TextButton(
                                onPressed: () {
                                  Navigator.pop(ctx);
                                  state['requestedItem'] = m['id'];
                                  sectionName = 'Cards';
                                  draw();
                                },
                                child: const Text('Open due cards'),
                              ),
                          ],
                        ),
                      ],
                    ),
                ],
              ),
            ),
            for (final entry in byModule.entries)
              ExpansionTile(
                title: Text(entry.key.isEmpty ? 'Lessons' : entry.key),
                subtitle: Text(aggregate(entry.value)),
                children: [
                  for (final l in entry.value)
                    Builder(
                      builder: (_) {
                        final f = result['lessons'][l['id']];
                        final requires = _strings(l['requires']);
                        final repeated = initial.any(
                          (m) => m['lesson'] == l['id'] && m['errors'] > 1,
                        );
                        return ExpansionTile(
                          title: Text(l['title']),
                          subtitle: Text(
                            "${status(l)} · ${f['stage']} · ${progress['done'][l['id']] == true ? 'Complete' : 'Incomplete'}",
                          ),
                          children: [
                            Text(
                              "${f['correct']} / ${f['graded']} independent successes · ${f['advanced'] ?? 0} advanced questions · ${f['hints'] ?? 0} guided responses · ${f['applied']} distinct applications · ${f['recalled']} / ${f['delayed']} delayed recalls · ${f['lapses']} lapses",
                            ),
                            if (f['graded'] == 0 || f['delayed'] == 0)
                              const Text(
                                'More evidence needed. Try an applied question and return for a spaced review.',
                              ),
                            if (repeated && requires.isNotEmpty)
                              StatefulBuilder(
                                builder: (ctx, refresh) {
                                  final key = jsonEncode([
                                    'dismiss',
                                    owner['id'],
                                    course['revision'],
                                    l['id'],
                                  ]);
                                  if (studyDrafts[key] == true) {
                                    return const SizedBox.shrink();
                                  }
                                  return ListTile(
                                    title: const Text(
                                      'Repeated misses suggest checking the prerequisites.',
                                    ),
                                    trailing: IconButton(
                                      tooltip: 'Dismiss',
                                      icon: const Icon(Icons.close),
                                      onPressed: () {
                                        studyDrafts[key] = true;
                                        while (studyDrafts.length > 20) {
                                          studyDrafts.remove(
                                            studyDrafts.keys.first,
                                          );
                                        }
                                        unawaited(persistSession());
                                        refresh(() {});
                                      },
                                    ),
                                  );
                                },
                              ),
                            for (final r in requires)
                              if (entries[r] != null)
                                TextButton(
                                  onPressed: () => jump(ctx, entries[r]!),
                                  child: Text(
                                    "Requires · ${entries[r]!['title']}",
                                  ),
                                ),
                            if (rows(course['questions'])
                                .any((q) => q['lesson'] == l['id']))
                              TextButton(
                                onPressed: () {
                                  Navigator.pop(ctx);
                                  run(
                                    () => beginAssessment(
                                      section: l['id'],
                                      limit: 3,
                                    ),
                                  );
                                },
                                child: const Text('Try an exercise'),
                              ),
                            if (rows(course['cards'])
                                .any((c) => c['lesson'] == l['id']))
                              TextButton(
                                onPressed: () {
                                  Navigator.pop(ctx);
                                  sectionName = 'Cards';
                                  state['requestedItem'] = rows(course['cards'])
                                      .firstWhere(
                                        (c) => c['lesson'] == l['id'],
                                      )['id'];
                                  draw();
                                },
                                child: const Text('Review linked cards'),
                              ),
                            TextButton(
                              onPressed: () => jump(ctx, l),
                              child: const Text('Open lesson'),
                            ),
                          ],
                        );
                      },
                    ),
                ],
              ),
          ],
        ),
      ),
    );
  }

  Future<void> beginAssessment({
    String? section,
    String? key,
    int limit = 10,
    int minutes = 0,
  }) async {
    final owner = state;
    final exam = owner['exam'];
    if (exam == null || localReading) {
      throw const ApiFailure('Reconnect to start a graded activity.');
    }
    if (exam['data']['submitted'] == 0 && exam['data']['order'] != null) {
      sectionName = 'Quizzes';
      draw();
      return;
    }
    final next = await call('exam', {
      'action': 'start',
      'id': owner['id'],
      'lesson': ?section,
      'key': ?key,
      'version': exam['version'],
      'seed': math.Random.secure().nextInt(1 << 30),
      'minutes': minutes,
      'limit': limit,
    });
    if (!active || !identical(state, owner)) {
      return;
    }
    next['offset'] = next['now'] - room.now;
    state['exam'] = next;
    sectionName = 'Quizzes';
    draw();
  }

  Future<void> enhancement() async {
    if (localReading) {
      throw const ApiFailure('Reconnect to preview a course upgrade.');
    }
    final owner = state;
    Future<Json> edit(String action, [List<String>? ids]) => call('enhance', {
      'id': owner['id'],
      'version': owner['version'],
      'action': action,
      'sources': ?ids,
    });
    final response = await edit('preview');
    if (!active || !identical(owner, state) || !mounted) {
      return;
    }
    final all = rows(course['lessons']);
    final docs = {for (final l in all) l['id']: l};
    final linked = {for (final q in rows(course['questions'])) q['lesson']};
    final cards = {for (final c in rows(course['cards'])) c['lesson']};
    final drafts = rows(response['drafts']);
    final selected = <String>{};
    String subject = '';
    final result = await showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, draw) {
          final filtered = drafts.where(
            (l) => subject == '' || docs[l['lesson']]?['subject'] == subject,
          );
          final examCount = drafts
              .where((d) => selected.contains(d['lesson']))
              .fold<int>(0, (a, d) => a + (d['case'] == true ? 2 : 1));
          final room = 500 - rows(course['questions']).length;
          return AlertDialog(
            title: const Text('Enhancement preview'),
            content: SizedBox(
              width: 650,
              height: 510,
              child: ListView(
                children: [
                  Text(
                    '${all.length} lessons · ${drafts.length} guided opportunities · ${all.where((l) => !cards.contains(l['id'])).length} without cards · ${all.where((l) => !linked.contains(l['id'])).length} without questions.',
                  ),
                  const Text(
                    'Proposals use local templates on your server. Check each example for relevance. Only selected lessons change. The textbook, IDs, notes and prior submissions stay intact.',
                  ),
                  gap(12),
                  if (all.any((l) => (l['subject'] ?? '') != ''))
                    Wrap(
                      spacing: 7,
                      children: [
                        for (final s in {
                          '',
                          for (final l in all) l['subject'] as String? ?? '',
                        })
                          ChoiceChip(
                            label: Text(s.isEmpty ? 'All subjects' : s),
                            selected: s == subject,
                            onSelected: (_) => draw(() => subject = s),
                          ),
                      ],
                    ),
                  Wrap(
                    children: [
                      TextButton(
                        onPressed: () => draw(
                          () => selected.addAll(
                            filtered.map((l) => l['lesson'] as String),
                          ),
                        ),
                        child: const Text('Select visible'),
                      ),
                      TextButton(
                        onPressed: () => draw(selected.clear),
                        child: const Text('Clear'),
                      ),
                    ],
                  ),
                  Text(
                    '${selected.length} selected · $examCount new questions · $room spaces available',
                    style: TextStyle(color: examCount > room ? coral : null),
                  ),
                  for (final d in filtered)
                    ExpansionTile(
                      key: ValueKey(d['lesson']),
                      leading: Checkbox(
                        value: selected.contains(d['lesson']),
                        onChanged: (v) => draw(() {
                          if (v == true) {
                            selected.add(d['lesson']);
                          } else {
                            selected.remove(d['lesson']);
                          }
                        }),
                      ),
                      title: Text(d['title']),
                      subtitle: Text(
                        [
                          if (d['section'] != '') d['section'],
                          if (d['activity']['model'] != '')
                            d['activity']['model'],
                          if (d['review'] == true) 'Recall card',
                          if (d['capstone'] == true)
                            'Capstone'
                          else if (d['case'] == true)
                            'Chapter challenge',
                        ].join(' · '),
                      ),
                      children: [
                        for (final k in [
                          'objective',
                          'anchor',
                          'prediction',
                          'worked',
                          'hint',
                          'retry',
                          'solution',
                        ])
                          ListTile(
                            title: Text(k.toUpperCase()),
                            subtitle: Text(d['activity'][k]),
                          ),
                        ListTile(
                          title: const Text('Practice'),
                          subtitle: Text(d['question']),
                        ),
                        if (d['case'] == true)
                          for (final (label, k) in [
                            ('Decision', 'casePrompt'),
                            ('Self-review', 'rubric'),
                            ('Next steps', 'caseFeedback'),
                          ])
                            ListTile(
                              title: Text(label),
                              subtitle: Text(d[k] ?? ''),
                            ),
                      ],
                    ),
                  ExpansionTile(
                    title: const Text('Manual review and prerequisites'),
                    children: [
                      for (final l in all)
                        ListTile(
                          title: Text(l['title']),
                          subtitle: Text(
                            [
                              if ((l['text'] ?? '').trim().isEmpty)
                                'Needs written text',
                              if (!cards.contains(l['id'])) 'No cards',
                              if (!linked.contains(l['id'])) 'No assessment',
                              if (_strings(l['requires']).isEmpty)
                                'Check prerequisite links',
                              if (l['activity'] != null)
                                'Existing activity preserved',
                            ].join(' · '),
                          ),
                          onTap: () => Navigator.pop(ctx, 'lesson/${l['id']}'),
                        ),
                    ],
                  ),
                ],
              ),
            ),
            actions: [
              if (response['reversible'] == true)
                TextButton(
                  onPressed: () => Navigator.pop(ctx, 'revert'),
                  child: const Text('Reverse last upgrade'),
                ),
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Close'),
              ),
              FilledButton(
                onPressed: selected.isEmpty || examCount > room
                    ? null
                    : () => Navigator.pop(ctx, 'apply'),
                child: const Text('Create revision'),
              ),
            ],
          );
        },
      ),
    );
    if (result == null || !active || !mounted || !identical(owner, state)) {
      return;
    }
    if (result.startsWith('lesson/')) {
      return editLesson(docs[result.substring(7)]);
    }
    if (result == 'revert' &&
        !await confirm(
          context,
          'Restore prior course content?',
          'This creates a new revision. Added practice will leave the current edition. Your prior submissions and reviews remain in history.',
          proceed: 'Restore',
        )) {
      return;
    }
    if (!active || !identical(owner, state)) {
      return;
    }
    final at = lesson;
    await saveCursor();
    await edit(result, selected.toList());
    if (!active) {
      return;
    }
    await load();
    if (active) {
      await enter(owner['id'], requested: at, keep: true);
    }
  }

  Future<void> passageHelp(Json l, String quote) async {
    final owner = state;
    final parts = (l['text'] as String).split(RegExp(r'\n[ \t\r\n]*\n'));
    final at = parts.indexWhere((s) => s.contains(quote));
    String mode = 'simple', response = '', question = '';
    bool pending = false, extra = false;
    const modes = {
      'simple': 'Explain simply',
      'deeper': 'Go deeper',
      'example': 'Give an example',
      'steps': 'Explain the mathematics',
      'oral': 'Test me',
      'why': 'Why it matters',
    };
    final card = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, change) => AlertDialog(
          title: Text(at < 0 ? l['title'] : "${l['title']} · ¶${at + 1}"),
          scrollable: true,
          content: SizedBox(
            width: 520,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                SelectableText(quote),
                gap(),
                Wrap(
                  spacing: 6,
                  children: [
                    for (final m in modes.entries)
                      ChoiceChip(
                        label: Text(m.value),
                        selected: mode == m.key,
                        onSelected: pending
                            ? null
                            : (_) => change(() {
                                mode = m.key;
                                response = '';
                              }),
                      ),
                  ],
                ),
                gap(),
                Text(switch (mode) {
                  'steps' => 'Which quantities are known? Write their units before substitution.',
                  'example' =>
                    'Choose simple inputs and work through one case by hand.',
                  'why' =>
                    'Which decision would change if this assumption failed?',
                  'oral' => 'Without looking back, explain the claim and one exception.',
                  'deeper' =>
                    'Which assumptions are necessary? Try removing one. ',
                  _ => 'Restate the passage in one sentence without specialist vocabulary.',
                }),
                if (at >= 0)
                  ExpansionTile(
                    title: const Text('Show lesson context'),
                    children: [SelectableText(parts[at])],
                  ),
                if (l['activity'] case final Json a)
                  ExpansionTile(
                    title: const Text('Lesson practice · available offline'),
                    children: [
                      Text(a['prediction']),
                      ExpansionTile(
                        title: const Text('Hint'),
                        children: [
                          Text(a['hint']),
                          ExpansionTile(
                            title: const Text('Worked example'),
                            children: [SelectableText(a['worked'])],
                          ),
                        ],
                      ),
                      Text('Source · ${a['anchor']}'),
                    ],
                  ),
                if (response.isNotEmpty) SelectableText(response),
                if (at >= 0 && !localReading) ...[
                  TextField(
                    maxLength: 600,
                    onChanged: (v) => question = v,
                    decoration: const InputDecoration(
                      labelText: 'Optional follow-up',
                    ),
                  ),
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    value: extra,
                    onChanged: pending
                        ? null
                        : (v) => change(() => extra = v == true),
                    title: const Text(
                      'Include adjacent paragraph and lesson performance',
                    ),
                    subtitle: const Text(
                      'Shares mastery stage, error counts and delayed successes. No prior answers or private drafts.',
                    ),
                  ),
                  const Text(
                    'Share this lesson paragraph and question with Cloudflare AI for this request.',
                  ),
                  TextButton(
                    onPressed: pending
                        ? null
                        : () async {
                            change(() => pending = true);
                            try {
                              if (!active || !identical(owner, state)) {
                                return;
                              }
                              final out = await call('tutor', {
                                'cloud': true,
                                'context': extra,
                                'courseRevision': course['revision'],
                                'id': state['id'],
                                'lesson': l['id'],
                                'mode': mode,
                                'passages': [
                                  {'lesson': l['id'], 'index': at},
                                ],
                                'question': question,
                              });
                              if (active && identical(owner, state)) {
                                response = (out['answer'] ?? '') == ''
                                    ? 'AI unavailable. Use the source and practice prompt above.'
                                    : "Generated help · Verify against [1] ¶${at + 1}${extra && parts.length > 1 ? ' and [2] ¶${at > 0 ? at : 2}' : ''}\n${out['answer']}";
                              }
                            } catch (_) {
                              response = 'Generated help unavailable. Use the source and practice prompt above.';
                            } finally {
                              if (ctx.mounted) {
                                change(() => pending = false);
                              }
                            }
                          },
                    child: Text(pending ? 'Asking…' : 'Ask AI once'),
                  ),
                ],
              ],
            ),
          ),
          actions: [
            if (!localReading)
              TextButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('Create flashcard'),
              ),
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Close'),
            ),
          ],
        ),
      ),
    );
    if (card == true && active && identical(state, owner)) {
      await run(() => editCard(null, answer: quote, lessonId: l['id']));
    }
  }
}

class _GuidedLesson extends StatefulWidget {
  const _GuidedLesson(this.host, this.lesson, {super.key});
  final _LearningState host;
  final Json lesson;
  @override
  State<_GuidedLesson> createState() => _GuidedLessonState();
}

class _GuidedLessonState extends State<_GuidedLesson> {
  bool reveal = false, hint = false, solution = false;
  int value = 8, trial = 13;
  String prediction = '', explanation = '', answer = '';
  bool checked = false;
  Timer? saving;
  late final String draftKey;
  @override
  void initState() {
    super.initState();
    draftKey = jsonEncode([
      widget.host.state['id'],
      widget.host.course['revision'],
      widget.lesson['id'],
    ]);
    final Json d = widget.host.studyDrafts[draftKey] ?? {};
    prediction = d['prediction'] ?? '';
    explanation = d['explanation'] ?? '';
    value = d['value'] ?? widget.lesson['guide']?['start'] ?? 8;
    hint = d['hint'] ?? false;
    reveal = d['reveal'] ?? false;
    solution = d['solution'] ?? false;
    trial = d['trial'] ?? 13;
    answer = d['answer'] ?? '';
    checked = d['checked'] ?? false;
  }

  void change(VoidCallback update) {
    setState(update);
    final h = widget.host;
    final drafts = h.studyDrafts;
    drafts.remove(draftKey);
    drafts[draftKey] = {
      'prediction': prediction,
      'explanation': explanation,
      'value': value,
      'hint': hint,
      'solution': solution,
      'reveal': reveal,
      'trial': trial,
      'answer': answer,
      'checked': checked,
    };
    while (drafts.length > 20) {
      drafts.remove(drafts.keys.first);
    }
    saving?.cancel();
    saving = Timer(const Duration(milliseconds: 225), () {
      if (h.active) {
        unawaited(h.persistSession());
      }
    });
  }

  @override
  void dispose() {
    if (saving?.isActive == true) {
      saving?.cancel();
      if (widget.host.active) {
        unawaited(widget.host.persistSession());
      }
    }
    super.dispose();
  }

  Widget retryExercise(String model) {
    final q = AcademyExperiment(model, trial);
    final response = double.tryParse(answer.trim());
    final correct = response != null && (response - q.result).abs() <= .01;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text('Try it without help · ${q.input} = ${q.inputLabel}'),
        TextFormField(
          key: ValueKey(trial),
          initialValue: answer,
          maxLength: 24,
          keyboardType: const TextInputType.numberWithOptions(
            decimal: true,
            signed: true,
          ),
          decoration: InputDecoration(
            labelText: q.metric,
            helperText: 'Within 0.01 · private practice',
          ),
          onChanged: (s) => change(() {
            answer = s;
            checked = false;
          }),
        ),
        Wrap(
          children: [
            TextButton(
              onPressed: response == null || !response.isFinite
                  ? null
                  : () => change(() => checked = true),
              child: const Text('Check my calculation'),
            ),
            TextButton(
              onPressed: () => change(() {
                trial = (trial + 7) % 31;
                checked = false;
                answer = '';
              }),
              child: const Text('New inputs'),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Show setup'),
          children: [SelectableText(q.formula)],
        ),
        if (checked)
          Semantics(
            liveRegion: true,
            child: Text(
              correct
                  ? 'Correct · ${q.formula} gives ${q.result.toStringAsFixed(2)}'
                  : 'Check the units and substitute the new value into ${q.formula}. Try again.',
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final h = widget.host, l = widget.lesson;
    final Json x = l['activity'] ?? {};
    final text = '${l['title']} ${l['section']}'.toLowerCase();
    final String model = x['model'] ?? academyModel(text);
    final experiment = AcademyExperiment(model, value);
    final caseQuestion = rows(h.course['questions'])
        .where((q) => q['kind'] == 'case' && q['lesson'] == l['id'])
        .lastOrNull;
    final prompts = switch (model) {
      'sampling' => 'With independent observations of population standard deviation 12, does doubling the sample halve the standard error of the mean?',
      'binomial' => 'A machine succeeds independently 8 times in 30 on average. In five trials, which count is most likely?',
      'regression' => 'Five observed points have x = 1 through 5 and y = 2, 4, 6, 8, 8. Does the fifth point flatten or steepen the best-fit line?',
      'conditional' => '18 detections are correct. If more false positives arrive, what happens to the true fraction of all flags?',
      'compounding' => 'Start with 100. Will five years at 8% compound growth produce more than 140?',
      'cash-flow' => 'Operations generate 70. What happens to free cash flow when investment rises?',
      _ => 'What decision could change after reading this lesson? State your current assumption.',
    };
    final example = switch (model) {
      'sampling' => 'With nine observations, divide 12 by the square root of 9. The standard error is 4. Halving it requires four times as many observations.',
      'binomial' => 'One success is most likely. There are five possible positions for it. Multiply 5 by 8/30 and by (22/30)⁴. The expected count is 1.33.',
      'regression' => 'With the fifth y at 8, the fitted slope falls from 2 to 1.6. Each residual is the vertical distance from a point to the fitted line.',
      'conditional' => 'With 8 false positives, 18 of 26 flags are true. The denominator includes all flags.',
      'compounding' => 'At 8%, the first year ends at 108. The next year earns 8% of 108. After five years the total is 146.93.',
      'cash-flow' =>
        'Operating cash flow less capital expenditure gives 70 − 8 = 62.',
      _ => 'Compare your prediction with the text below. Identify the sentence that supports or challenges your assumption.',
    };
    return _paper(_iris, [
      _caption(
        Icons.psychology_outlined,
        x['objective'] ?? 'Make a prediction',
        _iris,
      ),
      gap(),
      if (l['guide'] != null) ...[
        Text(l['guide']['milestone']),
        Text(l['guide']['evidence']),
        if (l['guide']['alt'] != null)
          Text("${l['guide']['alt']} · ${l['guide']['rights'] ?? ''}"),
      ],
      Text(x['prediction'] ?? prompts),
      TextFormField(
        initialValue: prediction,
        onChanged: (s) => change(() => prediction = s),
        maxLength: 400,
        decoration: const InputDecoration(
          labelText: 'My prediction · private scratchpad',
        ),
      ),
      TextButton(
        onPressed: () => change(() => reveal = !reveal),
        child: Text(reveal ? 'Hide example' : 'Compare reasoning'),
      ),
      if (reveal) ...[
        Text(x['worked'] ?? example),
        gap(),
        if (model != '') ...[
          Text('${experiment.input} · ${experiment.inputLabel}'),
          Slider(
            min: 0,
            max: 30,
            divisions: 30,
            value: value.toDouble(),
            onChanged: (v) => change(() => value = v.round()),
          ),
          _ExperimentFigure(experiment, key: ValueKey(model)),
          Text(switch (model) {
            'sampling' => 'Additional independent observations shrink the standard error at a decreasing rate.',
            'regression' => 'Changing a point far from the mean of x can move the slope substantially.',
            'binomial' => 'The probabilities sum to 100% before rounding. The expected count can lie between whole numbers.',
            'conditional' =>
              'The numerator stays at 18 while the denominator changes.',
            'compounding' => 'Each year compounds on the previous balance.',
            _ => 'Each extra unit of capital expenditure reduces free cash flow by one.',
          }),
          TextButton(
            onPressed: () => change(() => value = l['guide']?['start'] ?? 8),
            child: const Text('Reset'),
          ),
        ],
        if (model != '') retryExercise(model),
        Text(
          x['retry'] ?? 'Try a different assumption. Explain which conclusion changes and why.',
        ),
        TextFormField(
          initialValue: explanation,
          minLines: 2,
          maxLines: 5,
          maxLength: 600,
          decoration: const InputDecoration(
            labelText: 'Explain the result in your own words',
            helperText: 'Your last 20 activities sync privately when online',
          ),
          onChanged: (s) => change(() => explanation = s),
        ),
        if (explanation.trim().isNotEmpty)
          Text(
            l['guide']?['feedback'] ?? 'Self-check · Did you name the assumption, trace its effect and give one limitation?',
          ),
        if (x.isNotEmpty) ...[
          TextButton(
            onPressed: () => change(() => hint = true),
            child: const Text('Hint'),
          ),
          if (hint) Text(x['hint']),
          if (hint)
            TextButton(
              onPressed: () => change(() => solution = true),
              child: const Text('Show solution'),
            ),
          if (solution) Text(x['solution']),
        ],
        if (!h.localReading &&
            rows(h.course['questions']).any((q) => q['lesson'] == l['id']))
          FilledButton.tonal(
            onPressed: () => h.run(
              () => h.beginAssessment(
                section: l['id'],
                key: caseQuestion?['id'],
                limit: 3,
              ),
            ),
            child: Text(
              caseQuestion?['topic'] == 'course capstone'
                  ? 'Start course capstone'
                  : caseQuestion == null
                  ? 'Try chapter practice'
                  : 'Try a chapter challenge',
            ),
          ),
      ],
    ]);
  }
}
