part of 'careers.dart';

extension _ReviewDesk on _CareersState {
  Widget simulationLetter(
    String heading,
    String detail, {
    IconData emblem = Icons.workspace_premium,
  }) => TweenAnimationBuilder<double>(
    key: ValueKey((heading, detail)),
    tween: Tween(begin: motion ? 0.0 : 1.0, end: 1.0),
    duration: Duration(milliseconds: motion ? 320 : 0),
    builder: (ctx, t, child) => Transform.translate(
      offset: Offset(0, 8 * (1 - t)),
      child: Opacity(opacity: t, child: child),
    ),
    child: Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: accent.withValues(alpha: .07),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: accent.withValues(alpha: .38)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Stack(
                alignment: Alignment.center,
                children: [
                  Icon(
                    Icons.verified,
                    size: 54,
                    color: accent.withValues(alpha: .2),
                  ),
                  Icon(emblem, size: 28, color: accent),
                ],
              ),
              const SizedBox(width: 12),
              Expanded(child: label('WORK LAB  /  SIMULATION', color: accent)),
            ],
          ),
          _space,
          title(heading, size: 19),
          _space,
          Text(detail),
          const Divider(),
          label('Personal training record · fictional employer'),
        ],
      ),
    ),
  );
  List<Json> get auditRows => reviews.heads
      .where((v) => v['state']?['track'] == track && v['state']?['engine'] == 1)
      .toList();
  Json? get draftReview => reviews.get(reviewID);
  void persistReview(Json patch) {
    final d = draftReview;
    if (d == null) {
      return;
    }
    reviewID = reviews.save(reviewID, {...d, ...patch});
  }

  void beginReview(int index) {
    if (!reviews.initialized) {
      return;
    }
    final quant = track == 'quant';
    reviewID = reviews.save('', {
      'track': track,
      'index': index,
      if (quant) 'year': reviewYear,
      if (quant) 'basket': reviewBasket,
      'engine': 1,
      'lead': independent.length >= 7,
      'revision': 0,
      'title': (quant ? auditNotebooks : auditDeals)[index],
      'employer': profile['employer']?[track] ?? 'Training programme',
      'manager': supervisor,
      'caseDate': DateTime.now().toUtc().toIso8601String(),
      'location': quant ? 'N1' : 'SUMMARY!B5',
      'decision': '',
      'memo': '',
      'history': <Json>[],
      'findings': <Json>[],
      'edits': <String, String>{},
      'corrections': <String>[],
      'changes': <Json>[],
      'allocation': 1.0,
      'hints': 0,
    });
    go('Review assignment');
  }

  void resumeReview(Json head) {
    reviewID = head['id'];
    go('Review assignment');
  }

  Widget noteFor(Json d, String key, String prompt, {int lines = 3}) =>
      TextFormField(
        key: ValueKey((reviewID, d['revision'], key)),
        initialValue: d[key] ?? '',
        maxLength: 400,
        maxLines: lines,
        decoration: InputDecoration(labelText: prompt),
        onChanged: (s) => persistReview({key: s}),
      );
  Widget reviewDialogue(Json d, bool quant, bool locked) {
    final rev = d['revision'] as int;
    final history = rows(d['history']);
    final analyst = quant ? 'Samir · Research analyst' : 'Nadia · Associate';
    final stakeholder = quant ? 'Rana · Risk officer' : 'Yara · Client CFO';
    final brief = quant
        ? [
            'Can the result be repeated without information from the future?',
            'Our dealing desk reports higher costs. Does your signal survive?',
            'Why should I accept your allocation under a five percent loss limit?',
          ]
        : [
            'Can we defend the valuation before our meeting?',
            'The seller disputes the claim. What evidence changes the price?',
            'Why would lower operating cash flow affect our offer?',
          ];
    final delegates = quant
        ? ['Samir · validate data timing', 'Rana · assess liquidity']
        : ['Nadia · reconcile cash', 'Yara · confirm the forecast'];
    return ExpansionTile(
      initiallyExpanded: rev == 2 || d['lead'] == true,
      title: Text('Conversation · ${history.length} replies'),
      children: [
        for (final r in history) ...[
          ListTile(
            title: Text('You · ${r['date']} · ${r['decision']}'),
            subtitle: Text(r['memo']),
          ),
          ListTile(
            title: Text(d['manager']),
            subtitle: Text(
              r['pass'] == true
                  ? 'Agreed. Keep your signed decision for the next review.'
                  : 'Before sign-off, revisit ${(r['checks'] as Json).entries.where((e) => e.value == false).map((e) => e.key).join(', ')}.',
            ),
            onTap: () => showModalBottomSheet<void>(
              context: context,
              isScrollControlled: true,
              builder: (ctx) => SafeArea(
                child: FractionallySizedBox(
                  heightFactor: .8,
                  child: SingleChildScrollView(child: reviewReport(r, d)),
                ),
              ),
            ),
          ),
        ],
        ListTile(
          title: Text(rev == 0 ? analyst : stakeholder),
          subtitle: Text(brief[rev]),
        ),
        if (!locked) ...[
          if (rev == 2 || d['lead'] == true) ...[
            const Text('Assign one check before you defend your decision.'),
            for (final v in delegates)
              ChoiceChip(
                label: Text(v),
                selected: d['delegate'] == v,
                onSelected: (_) => persistReview({'delegate': v}),
              ),
            if (d['delegate'] != null)
              Text(
                quant
                    ? (d['delegate'] == delegates.first
                          ? 'Samir · I can check dates, but positive returns alone do not establish a tradable signal.'
                          : 'Rana · Please show how the capped fills affect risk.')
                    : (d['delegate'] == delegates.first
                          ? 'Nadia · I will reconcile the cash schedule. Distinguish required cash from distributable cash.'
                          : 'Yara · The recurring forecast is our base. Explain what a temporary expansion changes.'),
              ),
            noteFor(
              d,
              'objection',
              'Reply to the objection · six words minimum',
            ),
          ],
          for (final v in [
            'What changed?',
            'Who signs off?',
            'What can I assume?',
          ])
            TextButton(
              onPressed: () => persistReview({
                'requests': [
                  ...List<String>.from(d['requests'] ?? [])
                      .where((x) => x != v),
                  v,
                ],
              }),
              child: Text(v),
            ),
          for (final q in d['requests'] ?? [])
            ListTile(
              title: Text(q),
              subtitle: Text(switch (q) {
                'Who signs off?' =>
                  "${d['manager']} · I decide after reviewing your model, citations, risk and reasoning.",
                'What changed?' =>
                  rev == 0
                      ? 'This is the first brief. Preserve the original before making changes.'
                      : quant
                      ? 'The evaluation window expanded. Earlier allocations are locked.'
                      : 'Use the new dated source in the brief. Earlier submissions stay in your history.',
                _ =>
                  quant
                      ? 'Rana · Trading costs and maximum fills are constraints. Choose an allocation up to 100%.'
                      : 'Yara · Stress temporary growth between zero and ten percent. Cite the operating plan and defend it.',
              }),
            ),
        ],
      ],
    );
  }

  Widget reviewInbox() {
    final quant = track == 'quant';
    final options = quant ? auditNotebooks : auditDeals;
    final saves = auditRows;
    final open = saves.where((x) => x['state']['closed'] != true).firstOrNull;
    final solved = {
      for (final x in saves)
        if (x['state']['closed'] == true) x['state']['index'],
    };
    final upcoming =
        options.indexed.where((v) => !solved.contains(v.$1)).firstOrNull?.$1 ??
        0;
    return box([
      row([
        title('Inbox · review assignments', size: 19),
        label('${solved.length} / ${options.length} signed off', color: accent),
      ], apart: true),
      _space,
      Text(
        quant
            ? 'Samir · Research analyst\nThe latest FX run looks unusually strong. Please reproduce the notebook and challenge its assumptions before allocation.'
            : 'Nadia · Associate\nThe implied price looks high ahead of our meeting. Can you trace the valuation back to the supporting documents?',
      ),
      if (reviews.status.isNotEmpty) label(reviews.status, color: warm),
      if (quant)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: const Text('New assignment data'),
          subtitle: Text(
            'Q1 $reviewYear · USD / ${QuantAudit.baskets[reviewBasket].skip(1).join(' / ')}',
          ),
          children: [
            row([
              DropdownButton<int>(
                value: reviewYear,
                items: [
                  for (int i = 2025; i >= 2000; i--)
                    DropdownMenuItem(value: i, child: Text('Q1 $i')),
                ],
                onChanged: (v) {
                  if (v != null) {
                    reviewYear = v;
                    redraw();
                  }
                },
              ),
              DropdownButton<int>(
                value: reviewBasket,
                items: [
                  for (final (i, basket) in QuantAudit.baskets.indexed)
                    DropdownMenuItem(
                      value: i,
                      child: Text('USD / ${basket.skip(1).join(' / ')}'),
                    ),
                ],
                onChanged: (v) {
                  if (v != null) {
                    reviewBasket = v;
                    redraw();
                  }
                },
              ),
            ]),
            label(
              'Historical ECB observations · simulated eligibility and dealing terms. Each saved assignment keeps its original sample.',
            ),
          ],
        ),
      _space,
      if (open != null)
        item(
          'Resume · ${open['state']['title']}',
          '${rows(open['state']['history']).length} submissions · ${open['state']['manager']}',
          Icons.mark_email_unread_outlined,
          () => resumeReview(open),
          color: accent,
        )
      else if (reviews.initialized)
        item(
          'Review ${options[upcoming]}',
          quant
              ? 'Reproduce the baseline first'
              : 'Open the submitted valuation',
          Icons.fact_check_outlined,
          () => beginReview(upcoming),
          color: accent,
        ),
      ExpansionTile(
        tilePadding: EdgeInsets.zero,
        title: const Text('Case files and earlier decisions'),
        children: [
          for (final save in saves)
            item(
              save['state']['title'],
              '${save['state']['closed'] == true ? 'Signed off' : 'In progress'} · ${save['state']['manager']} · ${save['state']['employer']}',
              Icons.history,
              () => resumeReview(save),
            ),
          for (final (i, name) in options.indexed)
            item(
              name,
              solved.contains(i) ? 'New working copy' : 'Unopened copy',
              Icons.copy_outlined,
              reviews.initialized ? () => beginReview(i) : null,
            ),
        ],
      ),
    ]);
  }

  Widget reviewEvidence() {
    final reports = [
      for (final head in auditRows)
        for (final r in rows(head['state']['history'])) (head, r),
    ];
    final unique = {
      for (final head in auditRows)
        if (head['state']['closed'] == true) head['state']['index'],
    };
    return box([
      title('Review evidence · ${unique.length} distinct cases', size: 19),
      label(
        'A pass requires every objective check and a decision memo. Guided work stays labeled. Reviews support your development record. Promotion still requires the assignments above.',
      ),
      for (final axis in const [
        (
          'Technical accuracy',
          'Repair',
          'Check each link against a changed input.',
        ),
        (
          'Commercial judgment',
          'Judgment',
          'State when you would reject the proposal.',
        ),
        (
          'Attention to detail',
          'Source evidence',
          'Cite the dated source alongside each finding.',
        ),
        (
          'Communication',
          'Communication',
          'Name the uncertainty and a check that can resolve it.',
        ),
        (
          'Risk awareness',
          'Materiality',
          'Quantify the effect on valuation or cumulative return.',
        ),
        (
          'Efficiency',
          'First pass',
          'Reconcile the source files before your first submission.',
        ),
      ])
        Builder(
          builder: (_) {
            final attempts = <String, Json>{};
            for (final (head, r) in reports) {
              final k = "${head['state']['index']}-${r['revision']}";
              final first = axis.$2 == 'First pass';
              final met = first
                  ? r['pass'] == true && r['guided'] != true
                  : r['checks'][axis.$2] == true;
              final prior = attempts[k];
              if (prior == null || !first && prior['met'] != true && met) {
                attempts[k] = {
                  'head': head,
                  'report': r,
                  'met': met,
                  'recovered': prior != null,
                };
              }
            }
            final hits = attempts.values.where((v) => v['met'] == true).length;
            return ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text(axis.$1),
              subtitle: Text(
                '$hits / ${attempts.length} distinct rounds · ${axis.$2}',
              ),
              children: [
                Text(axis.$3),
                for (final v in attempts.values)
                  item(
                    v['head']['state']['title'],
                    "Round ${v['report']['revision'] + 1} · ${v['met'] != true
                        ? 'Practice'
                        : v['recovered'] == true
                        ? 'Corrected'
                        : 'Met'} · ${v['report']['guided'] == true ? 'Guided' : 'Independent'}",
                    Icons.find_in_page_outlined,
                    () => resumeReview(v['head']),
                  ),
              ],
            );
          },
        ),
      for (final key in [
        'Diagnosis',
        'Source evidence',
        'Materiality',
        'Repair',
        'Judgment',
        'Communication',
      ])
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: Text(key),
          subtitle: Text(
            '${reports.where((e) => e.$2['checks'][key] == true).length} of ${reports.length} submissions',
          ),
          children: [
            for (final (head, r) in reports)
              item(
                head['state']['title'],
                'Round ${r['revision'] + 1} · ${r['guided'] == true ? 'Guided' : 'Independent'} · ${r['checks'][key] == true ? 'Met' : r['advice'][key]}',
                Icons.description_outlined,
                () => resumeReview(head),
              ),
          ],
        ),
    ]);
  }

  Widget assignmentReview() {
    final d = draftReview;
    if (d == null) {
      return const Center(child: Text('Reopen the case from your inbox.'));
    }
    final quant = d['track'] == 'quant';
    final revision = d['revision'] as int, index = d['index'] as int;
    final acquisition = AcquisitionAudit(index, revision);
    final research = QuantAudit(
      series,
      index,
      revision,
      year: d['year'] ?? 2024,
      basket: d['basket'] ?? 0,
    );
    final history = rows(d['history']);
    final current = history.where((v) => v['revision'] == revision).lastOrNull;
    final locked = d['closed'] == true;
    final sources = quant
        ? {
            ...research.evidence,
            if (research.missing) 'Universe': 'The historical membership ledger is unavailable. The current list alone cannot establish historical eligibility.',
            if (revision > 0) 'Execution': 'A fictional liquidity shock doubles one-way fees from 5 to 10 bp starting 1 February. The 40% fill cap remains in force.',
          }
        : acquisition.sources;
    final gradeReady = !quant || d['reproduced'] == true;
    final hints = d['hints'] as int;
    final contextMessage = quant
        ? [
            'Morning mandate · Reproduce the analyst’s notebook before changing anything. Decide whether the signal is credible. Limit gross exposure to 100% and peak loss to 5%.',
            'February review · Trading costs increased. Propose a simulated allocation and compare risk with the reference benchmark.',
            'Committee · Samir argues the return justifies a larger allocation. Assess the full quarter, explain any breaches and defend the allocation.',
          ][revision]
        : [
            'Nadia · The implied share price looks high ahead of the meeting. Check the workbook and recommend whether to pursue the offer.',
            'Legal counsel · A new claim surfaced overnight. Revisit your previous recommendation using the revised bid.',
            'Committee · Nadia wants to retain the previous offer despite weaker cash flow. Explain what changed, the pricing impact and any uncertainty.',
          ][revision];

    const tabs = ['Brief', 'Inspect', 'Notes'];
    final requested = d['panel'];
    final panel =
        tabs.contains(requested) &&
            (!locked && gradeReady || requested != 'Notes')
        ? requested
        : 'Brief';
    Widget inspect() => quant
        ? researchNotebook(d, research, locked)
        : auditSheet(d, acquisition, locked);
    Widget brief() => box([
      title('Brief', size: 19),
      _space,
      Text(contextMessage),
      reviewDialogue(d, quant, locked),
      if (!quant) Text('Seller ask · ${_number(acquisition.bid, 2)} per share'),
      _space,
      title('Evidence', size: 17),
      for (final e in sources.entries)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: Text(e.key),
          children: [
            Text(e.value),
            if (!locked)
              TextButton(
                onPressed: () => persistReview({'source': e.key}),
                child: const Text('Cite this document'),
              ),
          ],
        ),
      if (!locked && hints < 2)
        TextButton(
          onPressed: () => persistReview({'hints': hints + 1}),
          child: Text(hints == 0 ? 'Request guidance' : 'Next hint'),
        ),
      if (hints > 0)
        Text(
          quant
              ? 'Compare the information date with the first possible trade date.'
              : 'Trace backward from price to equity and enterprise value. Reconcile every adjustment to the evidence.',
        ),
      if (hints > 1)
        Text(
          quant
              ? 'Run one change at a time. Check the historical universe, training dates and cost assumptions.'
              : 'Stress each formula with a new input. Identical output today can hide two offsetting mistakes.',
        ),
    ]);
    Widget pane() {
      if (panel == 'Inspect') {
        return inspect();
      }
      final contents = panel == 'Notes'
          ? reviewForm(d, sources, quant, acquisition, research)
          : brief();
      return wide ? split(inspect(), contents) : contents;
    }

    return scroll([
      label(
        'SIMULATION  /  ${d['employer']}  /  ${d['manager']}  ·  Model v1',
        color: accent,
      ),
      _space,
      row([
        title(d['title'], size: 25),
        label(
          'Round ${revision + 1} / 3 · ${quant ? research.until : ['30 June', '1 July', '2 July'][revision]}',
        ),
      ], apart: true),
      if (reviews.status.isNotEmpty) label(reviews.status, color: warm),
      if (history.isNotEmpty)
        ExpansionTile(
          title: Text('Submission history · ${history.length}'),
          children: [for (final r in history.reversed) reviewReport(r, d)],
        ),
      _space,

      row([
        for (final name in tabs)
          if (name != 'Notes' || !locked && gradeReady)
            ChoiceChip(
              label: Text(
                name == 'Inspect'
                    ? (wide
                          ? 'Hide side pane'
                          : quant
                          ? 'Notebook'
                          : 'Workbook')
                    : name == 'Notes'
                    ? 'Findings & decision'
                    : 'Brief & sources',
              ),
              selected: panel == name,
              onSelected: (_) => persistReview({'panel': name}),
            ),
      ]),
      _space,
      if (!wide)
        label(
          "Selected · ${d['location']}   /   ${d['source'] ?? 'No source cited'}",
        ),
      _space,
      KeyedSubtree(key: ValueKey((reviewID, revision, panel)), child: pane()),
      if (!wide)
        row([
          if (panel != 'Brief')
            TextButton(
              onPressed: () => persistReview({'panel': 'Brief'}),
              child: const Text('Open sources'),
            ),
          if (panel != 'Inspect')
            TextButton(
              onPressed: () => persistReview({'panel': 'Inspect'}),
              child: Text(quant ? 'Open notebook' : 'Inspect workbook'),
            ),
          if (!locked && gradeReady && panel != 'Notes')
            TextButton(
              onPressed: () => persistReview({'panel': 'Notes'}),
              child: const Text('Write finding'),
            ),
        ]),
      _section,
      if (current != null) ...[
        reviewReport(current, d),
        if (current['pass'] == true && !locked)
          primary(
            'Receive the next brief',
            () => persistReview({
              'revision': revision + 1,
              'panel': 'Brief',
              'requests': <String>[],
              'objection': '',
              'delegate': null,
              'uncertainty': '',
              'impact': null,
              'measure': null,
              'observation': null,
              'formula': null,
              'drafts': {},
              'memo': '',
              'decision': '',
              'reproduced': false,
              'baseline': null,
              'python': {},
              'runs': <Json>[],
              'hints': 0,
              'source': null,
            }),
          ),
        if (locked)
          box([
            simulationLetter(
              'Review certificate',
              '${d['employer']} · ${d['title']}\nThree rounds reviewed by ${d['manager']}. No account transactions occurred.',
            ),
            TextButton(
              onPressed: () => go('Skill matrix'),
              child: const Text('Review skill evidence'),
            ),
          ]),
      ],
      if (!locked && !gradeReady)
        label('Run the original notebook before attaching findings.'),
    ]);
  }

  Future<void> reviewCoach(Json result) async {
    final head = reviews.heads.where((h) => h['id'] == reviewID).firstOrNull;
    if (head == null || head['pending'] == true) {
      message(
        'Sync the submission before requesting feedback. The manager review is available offline.',
      );
      return;
    }
    final id = head['id'], version = head['head'];
    final index = rows(head['state']['history'])
        .indexWhere((r) => jsonEncode(r) == jsonEncode(result));
    if (index < 0) {
      message('Reopen this submission to request feedback.');
      return;
    }
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('Discuss this memo with AI?'),
        content: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Share these fields with Cloudflare AI once. Omit private details. Optional writing feedback cannot change the simulation, grade or promotion.',
            ),
            _space,
            for (final field in [
              'decision',
              'memo',
              'baseline',
              'revised',
              'uncertainty',
            ])
              if (result[field] != null) Text("$field · ${result[field]}"),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Ask once'),
          ),
        ],
      ),
    );
    if (ok != true || !active || reviewID != id) {
      return;
    }
    String answer =
        'Generated feedback is unavailable. Use the manager review and check whether your memo names an assumption, cites an observation and explains the remaining risk.';
    try {
      final response = await room.call('review-coach', {
        'cloud': true,
        'id': id,
        'head': version,
        'index': index,
      });
      if ((response['answer'] ?? '') != '') {
        answer = response['answer'];
      }
    } catch (_) {}
    if (!mounted || !active || reviewID != id) {
      return;
    }
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('Writing coach · verify generated suggestions'),
        content: SelectableText(answer),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
        ],
      ),
    );
  }

  Widget reviewReport(Json result, Json state) {
    final Json checks = result['checks'];
    return box([
      title('${state['manager']} · Round ${result['revision'] + 1}', size: 18),
      Text(
        '${result['date']} · ${result['decision']} · ${result['guided'] == true ? 'Guided' : 'Independent'}',
      ),
      Text(result['memo']),
      TextButton.icon(
        icon: const Icon(Icons.auto_awesome_outlined),
        label: const Text('Optional AI feedback on writing'),
        onPressed: busy ? null : () => guard(() => reviewCoach(result)),
      ),
      for (final key in [
        'hypothesis',
        'delegate',
        'objection',
        'uncertainty',
        'defense',
        'impact',
        'measure',
      ])
        if ((result[key] ?? '') != '') Text("$key · ${result[key]}"),
      for (final m in rows(result['months']))
        Text(
          "${m['month']} · ${_pct(m['net'])} vs ${_pct(m['benchmark'])} · ${m['breaches']} breaches",
        ),
      for (final k in result['resolved'] ?? []) Text('Resolved · $k'),
      if (result['pass'] != true)
        TextButton(
          onPressed: () => beginReview(
            state['track'] == 'quant'
                ? (state['index'] == 4 ? 0 : 4)
                : ([1, 8].contains(state['index'])
                      ? 5
                      : state['index'] == 5
                      ? 8
                      : 7),
          ),
          child: const Text('Practice related skills in another case'),
        ),
      _space,
      Text('${result['baseline']} → ${result['revised']}'),
      if (result['rootCredit'] != null)
        ExpansionTile(
          title: Text(
            "Findings · ${result['rootCredit']['earned']} / ${result['rootCredit']['possible']} points",
          ),
          subtitle: const Text(
            'One point per diagnosis, linked source and independent repair. A pass also requires a working model and decision.',
          ),
          children: [
            for (final detail in rows(result['rootCredit']['details']))
              ListTile(
                title: Text(detail['location']),
                subtitle: Text(
                  [
                    for (final k in ['Diagnosis', 'Source evidence', 'Repair'])
                      "$k · ${detail[k] == true ? 'earned' : 'revise'}",
                  ].join('\n'),
                ),
                onTap: () => persistReview({
                  'panel': 'Inspect',
                  'location': detail['location'],
                  'formula': null,
                  'rangeEnd': null,
                }),
              ),
          ],
        ),
      for (final e in checks.entries)
        ListTile(
          dense: true,
          contentPadding: EdgeInsets.zero,
          leading: Icon(
            e.value == true ? Icons.check_circle_outline : Icons.error_outline,
            color: e.value == true ? accent : warm,
          ),
          title: Text(e.key),
          subtitle: e.value == true ? null : Text(result['advice'][e.key]),
        ),
      for (final entry in (result['issues'] as Json).entries)
        item(
          entry.key,
          entry.value,
          Icons.location_searching,
          () => persistReview({
            'location': entry.key,
            'panel': 'Inspect',
            'formula': null,
            'rangeEnd': null,
          }),
        ),
      ExpansionTile(
        title: const Text('Submitted work'),
        children: [
          for (final row in rows(result['findings']))
            ListTile(
              title: Text(
                "${row['range'] ?? row['location']} · ${row['source']}",
              ),
              subtitle: Text(row['text']),
              onTap: () => persistReview({
                'location': row['location'],
                'panel': 'Inspect',
                'observation': row['observation'],
                'formula': null,
                'rangeEnd': null,
              }),
            ),
          for (final entry in (result['edits'] as Json).entries)
            SelectableText('${entry.key}   ${entry.value}'),
          for (final correction in result['corrections']) Text(correction),
        ],
      ),
      label(
        result['pass'] == true ? 'Ready for the next decision.' : 'Revise the findings and resubmit. Your prior version stays here.',
        color: accent,
      ),
    ]);
  }

  Widget reviewForm(
    Json d,
    Map<String, String> sources,
    bool quant,
    AcquisitionAudit deal,
    QuantAudit lab,
  ) {
    final findings = rows(d['findings']);
    final source = d['source'];
    final decisions = quant
        ? ['Accept', 'Revise', 'Reject', 'Request data']
        : ['Sign off', 'Revise', 'Decline', 'Request data'];
    final location = d['location'];
    final ready =
        (d['memo'] as String).trim().length >= 24 &&
        decisions.contains(d['decision']);
    return box([
      title('Review notes', size: 18),
      for (final (i, f) in findings.indexed)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text("${f['range'] ?? f['location']} · ${f['source']}"),
          subtitle: Text(f['text']),
          trailing: IconButton(
            tooltip: 'Remove finding',
            onPressed: () =>
                persistReview({'findings': findings.toList()..removeAt(i)}),
            icon: const Icon(Icons.close),
          ),
        ),
      Text('$location · ${source ?? 'Choose a source above'}'),
      if (!quant) ...[
        const Text('Finding range · select last cell'),
        row([
          for (final end in deal.original.keys.where(
            (k) => k.split('!').first == location.split('!').first,
          ))
            ChoiceChip(
              label: Text(end.split('!').last),
              selected: end == (d['rangeEnd'] ?? location),
              onSelected: (_) => persistReview({'rangeEnd': end}),
            ),
        ]),
        if (d['edits']['RATES!B4'] != null) ...[
          const Text(
            'Temporary growth sensitivity · cite Operating plan at RATES!B4 and defend a rate between 0 and 10%.',
          ),
          noteFor(d, 'defense', 'Growth assumption · six words minimum'),
        ],
      ],
      TextFormField(
        key: ValueKey((reviewID, findings.length)),
        initialValue: d['comment'] ?? '',
        maxLines: 3,
        maxLength: 400,
        decoration: const InputDecoration(
          labelText: 'Finding, impact or evidence gap',
        ),
        onChanged: (v) => persistReview({'comment': v}),
      ),
      TextButton(
        onPressed:
            source == null ||
                (d['comment'] ?? '').trim().length < 8 ||
                findings.length >= 24
            ? null
            : () => persistReview({
                'findings': [
                  ...findings,
                  {
                    'location': location,
                    'cells': auditRange(location, d['rangeEnd']),
                    'range': auditRange(location, d['rangeEnd']).join(' · '),
                    'observation': d['observation'],
                    'source': source,
                    'text': d['comment'],
                  },
                ],
                'comment': '',
              }),
        child: const Text('Attach finding'),
      ),
      _space,
      row([
        for (final v in decisions)
          ChoiceChip(
            selected: d['decision'] == v,
            label: Text(v),
            onSelected: (_) => persistReview({'decision': v}),
          ),
      ]),
      Text(
        quant
            ? 'Effect on net cumulative return vs submitted baseline'
            : 'Effect on implied price vs submitted baseline',
      ),
      row([
        for (final v in [
          'Higher',
          'Lower',
          'Unchanged',
          'Insufficient data',
          'Repaired error',
        ])
          ChoiceChip(
            label: Text(v),
            selected: d['impact'] == v,
            onSelected: (_) => persistReview({'impact': v}),
          ),
      ]),
      Text(
        quant
            ? 'Count the days with a risk breach across the revised sample. Enter N/A when essential data is missing.'
            : 'Subtract your revised implied price from the seller’s ask. Report the signed gap per share to two decimals. Enter N/A if essential data is missing.',
      ),
      noteFor(
        d,
        'measure',
        quant ? 'Breach days' : 'Ask minus implied price',
        lines: 1,
      ),
      noteFor(d, 'uncertainty', 'Remaining uncertainty and next check'),
      TextFormField(
        key: ValueKey((reviewID, d['revision'], 'memo')),
        initialValue: d['memo'],
        maxLength: 900,
        maxLines: 4,
        decoration: const InputDecoration(
          labelText: 'Decision, materiality and uncertainty',
        ),
        onChanged: (v) => persistReview({'memo': v}),
      ),
      label(
        'Write a 24-character memo, name one uncertainty in four words and attach an 18-character finding. Identify the direction of change at full precision. We check calculations and completeness. Self-review the reasoning.',
      ),
      _space,
      primary(
        'Submit for review',
        ready ? () => submitReview(d, quant, deal, lab) : null,
      ),
    ]);
  }

  void submitReview(Json d, bool quant, AcquisitionAudit deal, QuantAudit lab) {
    final findings = rows(d['findings']);
    final edits = Map<String, String>.from(d['edits']);
    final fixes = Set<String>.from(d['corrections']);
    final decision = d['decision'];
    bool cited(String source) => findings.any((f) => f['source'] == source);
    bool flagged(String loc) => findings.any(
      (f) => (f['cells'] as List?)?.contains(loc) ?? f['location'] == loc,
    );
    bool linked(String loc, String src) => findings.any(
      (f) =>
          f['source'] == src &&
          ((f['cells'] as List?)?.contains(loc) ?? f['location'] == loc),
    );
    bool enough(String k, int length) =>
        (d[k] ?? '').toString().trim().split(RegExp(r'\s+')).length >= length;
    final alternative = deal.validGrowth(
      edits,
      d['defense'] ?? '',
      linked('RATES!B4', 'Operating plan'),
    );
    final growth = edits.containsKey('RATES!B4');
    List<Json> months = [];
    double? delta, measure;
    final missing = quant ? lab.missing : deal.missing;
    bool diagnosis, source, repair, judgment;
    String before, after;
    final issues = <String, String>{};
    final roots = <String, ({bool diagnosed, bool cited, bool repaired})>{};
    if (!quant) {
      final original = AuditWorkbook(deal.original);
      final revised = AuditWorkbook({...deal.original, ...edits});
      try {
        final price = revised.value('SUMMARY!B5');
        measure = deal.bid - price;
        delta = price - original.value('SUMMARY!B5');
      } on FormatException {
        delta = null;
      }
      before = 'Submitted ${original.display('SUMMARY!B5')}';
      after = 'Working ${revised.display('SUMMARY!B5')} per share';
      diagnosis = missing
          ? decision == 'Request data'
          : deal.clean
          ? decision == 'Sign off' &&
                (edits.isEmpty || growth && edits.length == 1 && alternative)
          : deal.causes.keys.every(flagged);
      source = missing
          ? cited('Loan confirmation')
          : deal.clean
          ? findings.isNotEmpty
          : deal.causes.entries.every((v) => linked(v.key, v.value.$1));
      repair = {...edits.keys, ...deal.causes.keys}.every(
        (k) =>
            deal.benchmark.containsKey(k) &&
            deal.repaired(edits, k, alternative: alternative),
      );
      if (!missing &&
          !deal.repaired(edits, 'SUMMARY!B5', alternative: alternative)) {
        repair = false;
      }
      judgment = missing
          ? decision == 'Request data'
          : deal.clean
          ? decision == 'Sign off'
          : {'Decline', 'Revise'}.contains(decision);
      for (final e in deal.causes.entries) {
        final award = (
          diagnosed: flagged(e.key),
          cited: linked(e.key, e.value.$1),
          repaired: deal.repairedInIsolation(
            edits,
            e.key,
            alternative: alternative,
          ),
        );
        roots[e.key] = award;
        if (!award.diagnosed || !award.repaired || !award.cited) {
          issues[e.key] = '${e.value.$1} · ${e.value.$2}';
        }
      }
      if (growth && !alternative) {
        repair = false;
        issues['RATES!B4'] = 'Explain a 0–10% temporary sensitivity in six words. Attach Operating plan to RATES!B4.';
      }
      if (missing && !source) {
        issues['FINANCE!B2'] =
            'Request a signed balance before relying on provisional debt.';
      }
    } else {
      final raw = lab.run({}),
          run = lab.run(
            fixes,
            allocation: (d['allocation'] as num).toDouble(),
            committed: approvedAllocations(d),
          );
      if (raw.isEmpty || run.isEmpty) {
        return;
      }
      delta = (run.last['net'] as double) - (raw.last['net'] as double);
      months = portfolioReview(run);
      before = 'Submitted ${_pct(raw.last['net'])}';
      after =
          'Revised ${_pct(run.last['net'])} · drawdown ${_pct(run.last['drawdown'])}';
      final faults = quantErrors(lab.index);
      diagnosis = missing
          ? decision == 'Request data'
          : faults.isEmpty
          ? fixes.isEmpty
          : faults.every((v) => flagged('N${quantFaults.indexOf(v) + 1}'));
      source = missing
          ? cited('Universe')
          : faults.isEmpty
          ? findings.isNotEmpty
          : faults.every((v) => linked('N${quantFaults.indexOf(v) + 1}', v));
      repair = fixes.containsAll(faults) && faults.containsAll(fixes);
      measure = run.where((v) => v['breach'] == true).length.toDouble();
      final breach = measure > 0;
      judgment = missing
          ? decision == 'Request data'
          : faults.isEmpty && !breach
          ? decision == 'Accept'
          : {'Revise', 'Reject'}.contains(decision);
      for (final f in faults) {
        final k = 'N${quantFaults.indexOf(f) + 1}';
        final award = (
          diagnosed: flagged(k),
          cited: linked(k, f),
          repaired: fixes.contains(f),
        );
        roots[k] = award;
        if (!award.diagnosed || !award.repaired || !award.cited) {
          issues[k] = lab.evidence[f]!;
        }
      }
      if (breach && !judgment) {
        issues['N4'] = 'Gross exposure or peak loss exceeded the mandate. Reduce allocation or reject the strategy.';
      }
      if (missing && !source) {
        issues['N2'] = 'Request the missing dated membership file.';
      }
    }
    final expectedImpact = missing
        ? 'Insufficient data'
        : delta == null
        ? 'Repaired error'
        : delta.abs() < 1e-8
        ? 'Unchanged'
        : delta > 0
        ? 'Higher'
        : 'Lower';
    final leadership = d['revision'] == 2 || d['lead'] == true;
    final checks = {
      if (leadership)
        'Leadership': d['delegate'] != null && enough('objection', 6),
      'Diagnosis': diagnosis,
      'Source evidence': source,
      'Materiality':
          d['impact'] == expectedImpact &&
          auditMateriality(
            d['measure'] ?? '',
            measure,
            missing: missing,
            quant: quant,
          ) &&
          findings.any((v) => v['text'].toString().trim().length >= 18),
      'Repair': repair,
      'Judgment': judgment,
      'Communication':
          d['memo'].toString().trim().length >= 24 && enough('uncertainty', 4),
    };
    final passed = checks.values.every((v) => v);
    final history = rows(d['history']);
    final prior = history
        .where((x) => x['revision'] == d['revision'])
        .lastOrNull;
    final result = {
      'months': months,
      'resolved': [
        if (prior != null)
          for (final k in (prior['issues'] as Json).keys)
            if (!issues.containsKey(k)) k,
      ],
      for (final key in [
        'hypothesis',
        'delegate',
        'objection',
        'uncertainty',
        'defense',
        'impact',
        'measure',
      ])
        if (d[key] != null) key: d[key],
      'revision': d['revision'],
      'date': DateTime.now().toUtc().toIso8601String().substring(0, 10),
      'decision': decision,
      'memo': d['memo'],
      'findings': findings,
      'edits': edits,
      'corrections': fixes.toList(),
      'allocation': d['allocation'],
      'checks': checks,
      if (roots.isNotEmpty) 'rootCredit': auditRootCredit(roots),
      'issues': issues,
      'guided': d['hints'] > 0,
      'pass': passed,
      'baseline': before,
      'revised': after,
      'advice': {
        'Diagnosis': 'Identify each root cause at its source or explicitly document a clean submission or data gap.',
        'Source evidence':
            'Attach the relevant supporting record to the finding.',
        'Materiality':
            'Compare the full-precision results · $expectedImpact. Include an 18-character finding. ${missing
                ? "The required source is absent. Enter N/A."
                : quant
                ? "Sum breach days over all reported periods."
                : "Subtract the revised implied price from the seller’s ask, retaining the sign."}',
        'Leadership': 'Assign one check in Conversation and respond to the objection in six words.',
        'Repair': 'Restore the original assumptions where valid. Use linked formulas robust to changes. Correct only unsupported research assumptions.',
        'Judgment': 'Separate a clean submission, a repairable defect and a data gap. A positive return alone does not support allocation.',
        'Communication': 'Include a 24-character memo and describe remaining uncertainty in four words.',
      },
    };
    persistReview({
      'history': [...history, result],
      'closed': passed && d['revision'] == 2,
    });
    message(
      passed
          ? 'Review passed. See the manager response below.'
          : 'Feedback saved. Inspect each outstanding item below.',
    );
  }
}
