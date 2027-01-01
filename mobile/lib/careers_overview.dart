part of 'careers.dart';

const _jobs = {
  'quant': [
    'Foundations',
    'Recruitment',
    'Research intern',
    'Junior researcher',
    'Quant researcher',
    'Senior researcher',
    'Portfolio manager',
  ],
  'deals': [
    'Foundations',
    'Recruitment',
    'Banking intern',
    'Junior analyst',
    'Analyst',
    'Associate',
    'Managing director',
  ],
};
const _employers = {
  'Aster Peak': (
    'quant',
    85000,
    'Systematic hedge fund',
    'Validate signals independently and defend drawdown limits.',
  ),
  'Delta Arc': (
    'quant',
    90000,
    'Proprietary trading firm',
    'Investigate execution costs and explain performance to the desk.',
  ),
  'Cairo Gate': (
    'deals',
    75000,
    'Investment bank',
    'Reconcile a valuation and defend an offer to a client.',
  ),
  'Vale Partners': (
    'deals',
    80000,
    'Private equity firm',
    'Challenge operating claims and negotiate downside protection.',
  ),
};
String _role(String track, int stage) => _jobs[track]![stage];
String _tool(Json m) => switch (m['tool']) {
  _ when const {'d16', 'd17', 'd18'}.contains(m['id']) => 'Committee',
  _ when CaseBook.names.containsKey(m['id']) => 'Worksheets',
  'notebook' => 'Notebook',
  'research' => 'Backtest',
  'model' when m['id'] == 'q12' => 'FX stress test',
  'model' when m['track'] == 'quant' => 'Backtest',
  'model' => 'Acquisition model',
  _ => m['track'] == 'quant' ? 'Backtest' : 'Deal room',
};

extension _CareerPath on _CareersState {
  Widget get tracks => row([
    for (final id in ['deals', 'quant'])
      ChoiceChip(
        showCheckmark: false,
        selected: track == id,
        label: Text(id == 'deals' ? 'Corporate Dev' : 'Quant Lab'),
        avatar: Icon(
          id == 'deals' ? Icons.handshake_outlined : Icons.stacked_line_chart,
          size: 18,
        ),
        onSelected: (_) => redraw(() => track = id),
      ),
  ]);
  Widget get progressLine {
    final finished = path.where((m) => done.containsKey(m['id'])).length;
    final required = path
        .where((m) => m['stage'] == stage && !done.containsKey(m['id']))
        .length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        row([
          title(_role(track, stage), size: 21),
          label(
            '$finished / ${path.length} assignments   ·   $xp XP',
            color: accent,
          ),
        ], apart: true),
        const SizedBox(height: 14),
        Row(
          children: [
            for (var i = 0; i < 7; i++) ...[
              if (i != 0) const SizedBox(width: 6),
              Expanded(
                child: Tooltip(
                  message: _role(track, i),
                  child: AnimatedContainer(
                    duration: Duration(milliseconds: motion ? 270 : 0),
                    height: 6,
                    decoration: BoxDecoration(
                      color: i < stage || finished == path.length
                          ? accent
                          : i == stage
                          ? accent.withValues(alpha: .58)
                          : line,
                      borderRadius: BorderRadius.circular(4),
                    ),
                  ),
                ),
              ),
            ],
          ],
        ),
        const SizedBox(height: 10),
        label(
          required == 0
              ? 'Track complete · review the evidence in your career record.'
              : '$required remaining ${required == 1 ? 'assignment' : 'assignments'} ${stage < 6 ? 'to reach ${_role(track, stage + 1)}' : 'to complete this track'}',
        ),
      ],
    );
  }

  Widget overview() {
    final last = profile['last'];
    final finished = path.every((m) => done.containsKey(m['id']));
    final nextMission =
        workInProgress.where((m) => m['id'] == latestDraft).firstOrNull ??
        workInProgress.lastOrNull ??
        path
            .where((m) => m['id'] == last && !done.containsKey(last))
            .firstOrNull ??
        next;
    final resume =
        drafts[nextMission['id']]?.started == true || last == nextMission['id'];
    final deals = track == 'deals';
    final employer = profile['employer']?[track];
    return scroll([
      tracks,
      _space,
      split(
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            WorkspaceArt(
              app: 'careers',
              accent: accent,
              feature: true,
              radius: 20,
              child: Padding(
                padding: EdgeInsets.all(wide ? 22 : 16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    label(
                      'SIMULATION   /   ${employer ?? (deals ? 'Corporate development' : 'Quantitative research')}',
                      color: accent,
                    ),
                    const SizedBox(height: 8),
                    title(
                      deals ? 'Project Meridian' : 'Currency research',
                      size: wide ? 34 : 26,
                    ),
                    _space,
                    progressLine,
                  ],
                ),
              ),
            ),
            _space,
            box([
              label(
                finished
                    ? 'PORTFOLIO REVIEW'
                    : resume
                    ? 'CONTINUE WORKING'
                    : xp == 0
                    ? 'FIRST ASSIGNMENT'
                    : 'WORKDAY BRIEFING',
                color: accent,
              ),
              const SizedBox(height: 10),
              title(
                finished
                    ? 'Your work is ready for review'
                    : nextMission['title'],
                size: wide ? 27 : 21,
              ),
              const SizedBox(height: 8),
              Text(
                finished
                    ? 'Inspect your submissions, revisit missed questions and export a simulated CV.'
                    : nextMission['brief'] ?? nextMission['assignment'],
                style: const TextStyle(height: 1.55, fontSize: 16),
              ),
              if (missed[nextMission['id']] != null && !finished) ...[
                _space,
                label(
                  'Mentor · Check the reasoning behind your last attempt before resubmitting.',
                  color: warm,
                ),
              ],
              _space,
              row([
                primary(
                  finished
                      ? 'Review record'
                      : resume
                      ? 'Resume assignment'
                      : 'Start assignment',
                  () =>
                      finished ? go('Career record') : openMission(nextMission),
                ),
              ]),
            ], color: accent),
          ],
        ),
        skillChart(),
      ),
      _section,
      reviewInbox(),
      if (workInProgress.length > 1) ...[
        _space,
        ExpansionTile(
          key: const PageStorageKey('other-open'),
          title: Text('Other open assignments · ${workInProgress.length - 1}'),
          children: [
            for (final m in workInProgress.where(
              (m) => m['id'] != nextMission['id'],
            ))
              missionRow(m),
          ],
        ),
      ],
      _section,
      split(
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            title('Working files'),
            _space,
            if (deals) ...[
              actionFile(
                'Acquisition model',
                'FrostBridge Logistics · EGP ${_number(deal.bid)}m for all equity',
                Icons.table_chart_outlined,
              ),
              actionFile(
                'FX stress test',
                'Currency exposure and bridge to equity',
                Icons.stacked_line_chart,
              ),
              actionFile(
                'Deal room',
                'Mandate, evidence and committee memo',
                Icons.description_outlined,
              ),
            ] else ...[
              actionFile(
                'Backtest',
                '${series.length} ECB observations · seven currencies',
                Icons.show_chart,
              ),
              actionFile(
                'Notebook',
                'Python · research and reproduction',
                Icons.code,
              ),
              actionFile(
                'FX stress test',
                'Project Meridian · simulated EGP exposure',
                Icons.trending_down,
              ),
            ],
          ],
        ),
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            title('Development'),
            _space,
            coaching,
            _space,
            item(
              'Career record',
              '${done.length} submissions · export CV',
              Icons.work_history_outlined,
              () => go('Career record'),
              color: warm,
            ),
            item(
              'Mistake library',
              '${outstanding.length} to revisit',
              Icons.restart_alt,
              () => go('Practice review'),
              color: cool,
            ),
            item(
              'Job market',
              'Open roles and offers',
              Icons.work_outline,
              () => go('Recruitment'),
              color: warm,
            ),
          ],
        ),
      ),
    ]);
  }

  Widget actionFile(String name, String desc, IconData icon) =>
      item(name, desc, icon, () => go(name));
  Widget lab() {
    final quant = view == 'Quant Lab';
    return scroll([
      pageTitle(
        quant ? 'Quant Lab' : 'Corporate Development Lab',
        quant
            ? 'Design a signal, trace its trades and audit the result in Python.'
            : 'Analyze a controlling stake in FrostBridge Logistics. The companies and mandate are fictional.',
      ),
      split(
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            title('Independent work', size: 21),
            _space,
            if (quant) ...[
              actionFile(
                'Backtest',
                'ECB exchange rates · 1999–2025',
                Icons.show_chart,
              ),
              actionFile('Notebook', 'Jupyter Python · .ipynb', Icons.code),
              actionFile(
                'Historical replay',
                'Trade one observation at a time',
                Icons.fast_forward_outlined,
              ),
              if (widget.marketsBuilder != null)
                actionFile(
                  'Markets',
                  'Quotes, watchlists and paper portfolios',
                  Icons.candlestick_chart_outlined,
                ),
              if (widget.forecastsBuilder != null)
                actionFile(
                  'Forecasts',
                  'Record predictions and check your calibration',
                  Icons.insights_outlined,
                ),
            ] else ...[
              actionFile(
                'Deal room',
                'Source records and investment memo',
                Icons.source_outlined,
              ),
              actionFile(
                'Acquisition model',
                'Valuation, DCF, debt and synergies',
                Icons.table_chart_outlined,
              ),
              actionFile(
                'Committee',
                'Record a binding scenario and inspect the outcome',
                Icons.groups_outlined,
              ),
            ],
            actionFile(
              'FX stress test',
              'Preview currency risk in the acquisition model',
              Icons.stacked_line_chart,
            ),
            item(
              'Worksheets',
              quant ? 'Option parity and risk budgets' : 'Three statements, free cash flow, coverage and sponsor returns',
              Icons.functions,
              () {
                caseId = quant ? 'q14' : 'd01';
                go('Worksheets');
              },
            ),
          ],
        ),
        box([
          progressLine,
          _space,
          title(next['title'], size: 18),
          _space,
          primary(
            done.containsKey(next['id'])
                ? 'Review assignment'
                : 'Continue training',
            () => openMission(next),
          ),
        ], color: accent),
      ),
      toolShelf(quant ? 1 : 2),
      toolShelf(0),
      _section,
      title('Career path'),
      _space,
      for (final i in path.map((m) => m['stage'] as int).toSet())
        ExpansionTile(
          key: PageStorageKey('stage-$track/$i'),
          initiallyExpanded: i == stage,
          tilePadding: EdgeInsets.zero,
          leading: Icon(
            i < stage
                ? Icons.check_circle
                : i > stage
                ? Icons.lock_outline
                : Icons.radio_button_checked,
            color: i <= stage ? accent : secondary,
          ),
          title: Text(_role(track, i)),
          subtitle: i > stage
              ? label('Complete all earlier assignments to unlock')
              : null,
          children: [
            for (final m in path.where((x) => x['stage'] == i)) missionRow(m),
          ],
        ),
    ]);
  }

  Widget missionRow(Json m) {
    final id = m['id'];
    final solved = done.containsKey(id);
    return item(
      m['title'],
      m['skill'],
      solved
          ? Icons.verified_outlined
          : isOpen(m)
          ? Icons.assignment_outlined
          : Icons.lock_outline,
      isOpen(m) ? () => openMission(m) : null,
      color: solved ? accent : secondary,
      end: solved ? '${done[id]} XP' : null,
    );
  }

  void openMission(Json mission) {
    if (!isOpen(mission)) {
      return;
    }
    selected = mission['id'];
    track = mission['track'];
    drafts.putIfAbsent(selected, () => _Attempt());
    if (drafts[selected]!.started) {
      latestDraft = selected;
    }
    go('Assignment');
  }

  Future<void> submit(Json m, _Attempt attempt) => guard(() async {
    final id = m['id'];
    final wasStage = stage;
    final response = await room.call('submit', {
      'id': id,
      'answers': List.generate(
        rows(m['questions']).length,
        (i) => attempt.answers[i],
      ),
      'assisted': attempt.assisted,
      'note': attempt.note.trim(),
    });
    if (!active || !mounted) {
      return;
    }
    profile = response['profile'];
    attempt.result = response;
    editedDrafts.add(id);
    unawaited(flushDrafts());
    final awarded = response['xp'] as int;
    if (awarded > 0 && view == 'Assignment' && selected == id) {
      final promotion =
          stage != wasStage || path.every((m) => done.containsKey(m['id']));
      academyFeedback(context, {
        'studyAward': {
          ...settings,
          'title': promotion ? 'Stage complete' : 'Assignment passed',
          'major': promotion,
          'xp': awarded,
        },
      }, quiet: api.narrationApp != null);
    } else if (response['passed'] == false && settings['haptics'] == true) {
      unawaited(HapticFeedback.selectionClick().catchError((_) {}));
    }
  });
  Widget assignment() {
    final m = current, id = m['id'];
    final a = drafts.putIfAbsent(id, () => _Attempt());
    final grade = a.result;
    final qs = rows(m['questions']);
    final solved = grade?['passed'] == true;
    final prior = profile['notes']?[id];
    final steps = <({String title, String text, bool code})>[
      for (final (i, p)
          in m['lesson'].toString().split(RegExp(r'\n\s*\n')).indexed)
        if (p.trim() != 'Python check for this specific convention')
          (
            title: _headings[id]?.elementAtOrNull(i) ?? 'Step ${i + 1}',
            text: p,
            code: RegExp(r'^[pr] = \[').hasMatch(p),
          ),
    ];
    final complete =
        a.answers.length == qs.length && a.note.trim().runes.length >= 12;
    return scroll([
      label('${_role(track, m['stage'])}   /   ${m['skill']}', color: accent),
      _space,
      pageTitle(m['title'], m['brief'] ?? ''),
      for (final ref in rows(
        profile['references'],
      ).where((v) => v['assignment'] == id))
        ExpansionTile(
          leading: const Icon(Icons.link),
          title: Text(ref['title']),
          subtitle: const Text('Browser reference'),
          children: [
            SelectableText(ref['url']),
            if ((ref['text'] ?? '') != '') SelectableText(ref['text']),
            if ((ref['id'] ?? '') != '')
              TextButton.icon(
                icon: const Icon(Icons.link_off),
                label: const Text('Remove reference'),
                onPressed: busy
                    ? null
                    : () async {
                        final version = profile['version'];
                        final approved = await showDialog<bool>(
                          context: context,
                          builder: (c) => AlertDialog(
                            title: const Text('Remove reference?'),
                            content: Text(
                              "Remove ${ref['title']} and its saved excerpt from this assignment?",
                            ),
                            actions: [
                              TextButton(
                                onPressed: () => Navigator.pop(c),
                                child: const Text('Cancel'),
                              ),
                              FilledButton(
                                onPressed: () => Navigator.pop(c, true),
                                child: const Text('Remove'),
                              ),
                            ],
                          ),
                        );
                        if (approved == true && active) {
                          await configure({
                            'key': 'remove-reference',
                            'id': ref['id'],
                            'version': version,
                          });
                        }
                      },
              ),
          ],
        ),
      Listen(
        key: ValueKey('career-voice-$id'),
        api: api,
        app: 'careers',
        prepare: true,
        title: m['title'],
        text:
            [
                  m['title'],
                  m['brief'],
                  for (final step in steps)
                    step.code
                        ? 'Follow the Python example on screen.'
                        : '${step.title}. ${step.text}',
                  'Your assignment. ${m['assignment']}',
                ]
                .whereType<String>()
                .join('\n\n')
                .replaceAll('×', ' times ')
                .replaceAll('÷', ' divided by ')
                .replaceAll('−', ' minus ')
                .replaceAll(' = ', ' equals ')
                .replaceAll('≈', ' approximately '),
        member: room.grant['member']?.toString(),
        restricted:
            room.grant['pinEnabled'] == true ||
            room.grant['restricted'] == true,
      ),
      _space,
      box([
        label(
          'READING   ·   ${math.max(1, (m['lesson'].toString().split(RegExp(r'\s+')).length / 200).ceil())} MIN',
          color: cool,
        ),
        _space,
        for (final (i, step) in steps.indexed) ...[
          if (i != 0) _section,
          title(
            '${(i + 1).toString().padLeft(2, '0')}   ${step.title}',
            size: 20,
            color: accent,
          ),
          _space,
          md.MarkdownBody(
            data: step.code ? '~~~python\n${step.text}\n~~~' : step.text,
            selectable: true,
            styleSheet: md.MarkdownStyleSheet(
              p: Theme.of(context).textTheme.bodyLarge
                  ?.copyWith(height: 1.68, fontSize: 17),
              blockSpacing: 20,
              strong: TextStyle(color: accent, fontWeight: FontWeight.w700),
            ),
            imageBuilder: (_, _, _) => const SizedBox.shrink(),
          ),
        ],
        if ((m['source'] ?? '').isNotEmpty) ...[
          _space,
          const Divider(),
          _space,
          Text(
            m['source'],
            style: TextStyle(color: secondary, fontSize: 13, height: 1.5),
          ),
        ],
      ]),
      _space,
      box([
        title('Your assignment', size: 21, color: accent),
        _space,
        SelectableText(
          m['assignment'],
          style: const TextStyle(height: 1.6, fontSize: 17),
        ),
        _space,
        row([
          primary(
            'Open ${_tool(m)}',
            () => openAssignmentFile(m),
            icon: Icons.open_in_new,
          ),
          if (!a.assisted && grade == null)
            TextButton.icon(
              onPressed: () => updateDraft(id, () => a.assisted = true),
              icon: const Icon(Icons.lightbulb_outline),
              label: const Text('Ask mentor · guided credit'),
            ),
        ]),
      ], color: accent),
      if (prior != null) ...[
        _space,
        ExpansionTile(
          key: PageStorageKey('previous/$id'),
          title: const Text('Previous submission'),
          children: [SelectableText(prior)],
        ),
      ],
      if (a.assisted) ...[
        _space,
        label(
          'Guided credit · 75% of the full XP for a first pass. Read each hint before choosing an answer.',
          color: warm,
        ),
      ],
      for (final (i, q) in qs.indexed) ...[
        _section,
        title('${i + 1}. ${q['prompt']}', size: 18),
        if (a.assisted) ...[_space, label(q['hint'], color: warm)],
        _space,
        for (final (j, choice) in (q['options'] as List).indexed) ...[
          Builder(
            builder: (c) {
              final chosen = a.answers[i] == j;
              final correct = grade != null && q['answer'] == j;
              final tint = correct
                  ? accent
                  : chosen
                  ? grade == null
                        ? cool
                        : bad
                  : secondary;
              return Material(
                color: chosen || correct ? tint.withValues(alpha: .1) : panel,
                borderRadius: BorderRadius.circular(12),
                child: InkWell(
                  onTap: grade != null || busy
                      ? null
                      : () => updateDraft(id, () => a.answers[i] = j),
                  borderRadius: BorderRadius.circular(12),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 16,
                      vertical: 14,
                    ),
                    child: Row(
                      children: [
                        Icon(
                          correct
                              ? Icons.check_circle
                              : chosen
                              ? grade == null
                                    ? Icons.radio_button_checked
                                    : Icons.cancel_outlined
                              : Icons.radio_button_unchecked,
                          color: tint,
                          size: 20,
                        ),
                        const SizedBox(width: 14),
                        Expanded(
                          child: Text(
                            choice,
                            style: const TextStyle(height: 1.45),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              );
            },
          ),
          const SizedBox(height: 9),
        ],
        if (grade != null)
          box([
            title(
              a.answers[i] == q['answer'] ? 'Correct' : 'Review this step',
              size: 16,
            ),
            const SizedBox(height: 8),
            Text(q['explanation'], style: const TextStyle(height: 1.5)),
          ], color: a.answers[i] == q['answer'] ? accent : warm),
      ],
      _section,
      TextFormField(
        key: ValueKey(id),
        initialValue: a.note,
        minLines: 3,
        maxLines: 9,
        enabled: grade == null && !busy,
        decoration: const InputDecoration(
          labelText: 'Decision memo',
          hintText:
              'State your conclusion, evidence and an important limitation.',
          helperText: 'Explain your reasoning in at least 12 characters.',
        ),
        onChanged: (v) => updateDraft(id, () => a.note = v),
      ),
      if (!done.containsKey(id)) draftStatus(id),
      _space,
      if (grade == null)
        Align(
          alignment: Alignment.centerLeft,
          child: primary(
            'Submit for review',
            !complete || busy ? null : () => submit(m, a),
            icon: Icons.task_alt,
          ),
        )
      else
        box([
          title(
            '${grade['correct']} / ${qs.length} correct   ·   +${grade['xp']} XP',
            size: 22,
          ),
          _space,
          label(
            solved
                ? 'Answers verified. Your memo is saved as work evidence and is not auto-graded.'
                : 'Read the feedback under each question, then retry.',
          ),
          _space,
          if (solved) ...[
            simulationLetter(
              switch (m['stage']) {
                0 => 'Foundation brief completed',
                1 => 'Interview assignment passed',
                _ => _role(track, m['stage']),
              },
              "${profile['employer']?[track] ?? 'Training desk'} · ${m['title']}\nYour answers passed the ${m['skill']} checks. Keep your memo for the next review.",
              emblem: track == 'quant' ? Icons.insights : Icons.business,
            ),
            _space,
          ],
          row([
            if (!solved)
              primary(
                'Retry assignment',
                () => updateDraft(id, () {
                  a.answers.clear();
                  a.result = null;
                }),
                icon: Icons.refresh,
              )
            else if (stage == 2 &&
                m['stage'] == 1 &&
                profile['employer']?[track] == null)
              primary(
                'Compare offers',
                () => go('Recruitment'),
                icon: Icons.work_outline,
              )
            else if (!done.containsKey(next['id']))
              primary('Next assignment', () => openMission(next))
            else
              primary('View career record', () => go('Career record')),
            TextButton(
              onPressed: () => go('Skill matrix'),
              child: const Text('Skill matrix'),
            ),
          ]),
        ], color: solved ? accent : warm),
    ]);
  }

  Widget skills() => scroll([
    pageTitle(
      'Skill matrix',
      'Open a skill to see the work behind it. Guided answers and independent passes are recorded separately.',
    ),
    tracks,
    _space,
    split(
      skillChart(detail: true),
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [progressLine, _section, standing, _section, coaching],
      ),
    ),
    _section,
    reviewEvidence(),
    for (final axis in skillAxes)
      ExpansionTile(
        key: PageStorageKey('skills/$track/${axis.name}'),
        title: Text(axis.name),
        subtitle: label(
          '${axis.independent} independent · ${axis.completed - axis.independent} guided · ${axis.tasks.length - axis.completed} remaining',
        ),
        children: [for (final m in axis.tasks) missionRow(m)],
      ),
  ]);
  Widget mistakes() => scroll([
    pageTitle(
      'Mistake library',
      'Revisit missed reasoning. An independent retry keeps your original award and clears the open issue.',
    ),
    tracks,
    _space,
    if (outstanding.isNotEmpty) ...[
      primary(
        'Retry latest',
        () => retryMission(
          outstanding.where((m) => m['id'] == profile['last']).firstOrNull ??
              outstanding.last,
        ),
      ),
      _space,
    ],
    if (!path.any((m) => missed.containsKey(m['id'])))
      box([
        title('No missed questions yet', size: 19),
        _space,
        label(
          'A submitted incorrect answer will appear here with its explanation.',
        ),
      ]),
    for (final m in [...outstanding, ...resolved]) ...[
      box([
        title(m['title'], size: 20),
        _space,
        label(
          '${missed[m['id']]} attempts with errors · ${profile['wrong']?[m['id']] == null ? 'Corrected' : 'To revisit'}',
          color: accent,
        ),
        for (final i in (profile['wrong']?[m['id']] ?? []) as List) ...[
          _space,
          Text(m['questions'][i]['prompt']),
          _space,
          label(m['questions'][i]['explanation']),
        ],
        _space,
        Align(
          alignment: Alignment.centerLeft,
          child: primary('Practice', () => retryMission(m)),
        ),
      ]),
      _space,
    ],
  ]);
  Widget portfolio() {
    final submitted = missions.where((m) => done.containsKey(m['id'])).toList();
    return scroll([
      pageTitle(
        'Career record',
        'Your submitted work and reviews in this fictional simulation.',
      ),
      stats([
        metric('Assignments', '${submitted.length}'),
        metric('Experience', '$xp XP', color: accent),
        metric(
          'Independent',
          '${submitted.where((m) => profile['assisted']?[m['id']] != true).length}',
        ),
      ]),
      _section,
      if (submitted.isEmpty)
        label('Complete a first assignment to add it to your record.')
      else ...[
        Align(
          alignment: Alignment.centerLeft,
          child: primary(
            'Export simulated CV',
            () => cv(submitted),
            icon: Icons.file_download_outlined,
          ),
        ),
        _section,
        for (final m in submitted)
          ExpansionTile(
            key: PageStorageKey('evidence/${m['id']}'),
            tilePadding: EdgeInsets.zero,
            title: Text(m['title']),
            subtitle: label(
              '${m['skill']} · ${_role(m['track'], m['stage'])} · ${done[m['id']]} XP',
            ),
            children: [
              box([
                label(
                  '${profile['dates']?[m['id']]?.toString().split('T').first ?? 'Submission'} · ${profile['assisted']?[m['id']] == true ? 'Guided' : 'Independent'}',
                  color: accent,
                ),
                _space,
                SelectableText(profile['notes']?[m['id']] ?? ''),
                _space,
                TextButton(
                  onPressed: () => openMission(m),
                  child: const Text('Review assignment'),
                ),
              ]),
            ],
          ),
      ],
    ]);
  }

  Future<void> cv(List<Json> work) async {
    final chosen = work.map((m) => m['id']).toSet();
    final accepted = await showDialog<bool>(
      context: context,
      builder: (c) => StatefulBuilder(
        builder: (ctx, refresh) => AlertDialog(
          title: const Text('Simulated CV'),
          content: SizedBox(
            width: 520,
            child: ListView(
              shrinkWrap: true,
              children: [
                const Text(
                  'Includes simulated roles, selected assignments and skills. Your private memos are excluded.',
                ),
                for (final m in work)
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    value: chosen.contains(m['id']),
                    title: Text(m['title']),
                    onChanged: (v) => refresh(() {
                      if (v == true) {
                        chosen.add(m['id']);
                      } else {
                        chosen.remove(m['id']);
                      }
                    }),
                  ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c),
              child: const Text('Cancel'),
            ),
            primary(
              'Export',
              chosen.isEmpty ? null : () => Navigator.pop(c, true),
            ),
          ],
        ),
      ),
    );
    if (accepted != true || !active) {
      return;
    }
    final lines = [
      'LifeOS Work Lab · Simulated CV',
      'All roles, companies and outcomes are part of an educational simulation.',
      '',
      for (final m in work.where((m) => chosen.contains(m['id'])))
        '${_role(m['track'], m['stage'])} · ${m['title']} · ${m['skill']} · ${profile['assisted']?[m['id']] == true ? 'Guided' : 'Independent'}',
    ];
    await export(
      'Simulated CV.txt',
      utf8.encode(lines.join('\n')),
      mime: 'text/plain',
    );
  }

  Widget jobs() => scroll([
    pageTitle(
      'Job market',
      'Fictional employers · simulated annual compensation in USD. Pass recruitment in the corresponding track to negotiate an offer.',
    ),
    tracks,
    _section,
    for (final e in _employers.entries.where((e) => e.value.$1 == track)) ...[
      box([
        title(e.key),
        _space,
        label(e.value.$3, color: accent),
        _space,
        Text(e.value.$4),
        _space,
        label('USD ${_number(e.value.$2)} – ${_number(e.value.$2 * 1.1)}'),
        _space,
        if (profile['employer']?[track] == e.key)
          simulationLetter(
            'Appointment confirmed',
            "${e.key} · ${_role(track, stage)}\nSimulated annual salary · USD ${_number(profile['salary'][track])}",
            emblem: Icons.business_center,
          )
        else if (stage < 2)
          TextButton(
            onPressed: () => openMission(next),
            child: Text(
              stage == 0 ? 'Complete foundations' : 'Start interview',
            ),
          )
        else
          Align(
            alignment: Alignment.centerLeft,
            child: primary(
              'Negotiate offer',
              () => negotiate(e.key, e.value.$2),
            ),
          ),
      ]),
      _space,
    ],
  ]);
  Future<void> negotiate(String name, int base) async {
    var pay = base.toDouble();
    final amount = await showDialog<int>(
      context: context,
      builder: (c) => StatefulBuilder(
        builder: (ctx, refresh) => AlertDialog(
          title: Text(name),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text('Simulated annual pay · USD ${_number(pay)}'),
              Slider(
                value: pay,
                min: base.toDouble(),
                max: base * 1.1,
                divisions: 10,
                onChanged: (v) => refresh(() => pay = v),
              ),
              const Text(
                'Accepting replaces this track’s employer. Your skills and submitted work stay with you.',
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c),
              child: const Text('Decline'),
            ),
            primary('Accept offer', () => Navigator.pop(c, pay.round())),
          ],
        ),
      ),
    );
    if (amount != null && active) {
      await configure({'track': track, 'employer': name, 'salary': amount});
    }
  }

  Future<void> configure(Json edit) => guard(() async {
    final result = await room.call('save', edit);
    if (!active) {
      return;
    }
    profile = result['profile'];
    settings = Json.of(profile['settings']);
  });
  Widget preferences() => scroll([
    pageTitle(
      'Work Lab settings',
      'Feedback for both labs. Animations respect your device settings.',
    ),
    for (final entry in {
      'sound': 'Sound effects',
      'haptics': 'Haptic feedback',
      'motion': 'Animations',
    }.entries)
      SwitchListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(entry.value),
        value: settings[entry.key] != false,
        onChanged: busy
            ? null
            : (v) => configure({
                'settings': {...settings, entry.key: v},
              }),
      ),
  ]);
  Widget files() => scroll([
    pageTitle(
      'Files',
      'Save your analysis to use it across devices. Unsaved changes last only for this session.',
    ),
    toolShelf(3),
    if (dirty.isNotEmpty) ...[
      row([
        primary(
          'Save all changes',
          busy
              ? null
              : () async {
                  for (final key in dirty.toList()) {
                    if (!active || !await save(key)) {
                      return;
                    }
                  }
                  if (dirty.isEmpty) {
                    message('Saved all work files');
                  }
                },
          icon: Icons.cloud_upload_outlined,
        ),
        label('${dirty.length} unsaved'),
      ]),
      _section,
    ],
    for (final (name, description, key, icon) in [
      (
        'Acquisition model',
        'FrostBridge Logistics',
        'model',
        Icons.table_chart_outlined,
      ),
      (
        'Deal room',
        'Evidence and committee memo',
        'model',
        Icons.description_outlined,
      ),
      ('Notebook', 'Jupyter Python', 'notebook', Icons.code),
      (
        'Historical replay',
        'Decisions, branches and audit files',
        'replay',
        Icons.fast_forward_outlined,
      ),
      (
        'Committee',
        'Decisions and outcomes',
        'portfolio',
        Icons.groups_outlined,
      ),
      ('Worksheets', 'Six linked case exercises', 'workbook', Icons.functions),
      (
        'Backtest',
        '${experiments.length} saved experiments',
        'experiments',
        Icons.bar_chart,
      ),
    ])
      item(
        name,
        description,
        icon,
        () => go(name),
        end: dirty.contains(key) ? 'Unsaved' : null,
      ),
    _section,
    if (experiments.isNotEmpty) ...[
      title('Saved experiments', size: 21),
      _space,
      for (final e in experiments)
        item(
          e['name']?.toString() ?? 'EUR / ${e['symbol']}',
          'EUR / ${e['symbol']} · ${e['mode']} · ${e['start']} – ${e['end']}',
          Icons.query_stats,
          () {
            changeSpec(e);
            go('Backtest');
          },
        ),
      _section,
    ],
    title('Submitted work', size: 21),
    _space,
    item(
      'Career record',
      'Review your work or select items for your simulated CV.',
      Icons.badge_outlined,
      () => go('Career record'),
    ),
  ]);
}
