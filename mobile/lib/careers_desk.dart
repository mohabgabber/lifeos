part of 'careers.dart';

/// Drafts sync separately from scored submissions. A tab change can flush a
/// draft, but a late acknowledgement can never erase newer typing or a pass.
extension _Workday on _CareersState {
  void restoreDrafts(Json remote) {
    savedDrafts = Json.of(remote);
    for (final entry in remote.entries) {
      final id = entry.key, raw = entry.value;
      final record = missions.where((m) => m['id'] == id).firstOrNull;
      if (record == null ||
          raw is! Json ||
          editedDrafts.contains(id) ||
          done.containsKey(id) ||
          !isOpen(record)) {
        continue;
      }
      final q = rows(record['questions']);
      final a = _Attempt()
        ..note = (raw['note'] is String ? raw['note'] : '')
        ..assisted = raw['assisted'] == true;
      final values = raw['answers'];
      if (values is List) {
        for (final (i, v) in values.take(q.length).indexed) {
          if (v is int && v >= 0 && v < (q[i]['options'] as List).length) {
            a.answers[i] = v;
          }
        }
      }
      if (a.started) {
        drafts[id] = a;
        latestDraft = id;
      }
    }
    if (editedDrafts.isNotEmpty) queueDraftSave();
  }

  void updateDraft(String id, VoidCallback change) {
    redraw(() {
      change();
      latestDraft = id;
      editedDrafts.add(id);
    });
    queueDraftSave();
  }

  void queueDraftSave() {
    draftDelay?.cancel();
    draftDelay = Timer(
      const Duration(milliseconds: 850),
      () => unawaited(flushDrafts()),
    );
  }

  Future<void> flushDrafts() async {
    if (!active ||
        !versions.containsKey('desk') ||
        savingDraft ||
        editedDrafts.isEmpty) {
      return;
    }
    final ids = Set.of(editedDrafts);
    final snapshot = Json.of(savedDrafts);
    editedDrafts.clear();
    for (final id in ids) {
      final a = drafts[id];
      snapshot.remove(id);
      if (a == null || !a.started || done.containsKey(id)) continue;
      final record = missions.firstWhere((m) => m['id'] == id);
      snapshot[id] = a.data(rows(record['questions']).length);
    }
    redraw(() => savingDraft = true);
    try {
      final r = await room.call('document', {
        'key': 'desk',
        'version': versions['desk'],
        'content': jsonEncode(snapshot),
      });
      if (!active) return;
      versions['desk'] = r['version'];
      savedDrafts = snapshot;
      documentErrors.remove('desk');
      if (editedDrafts.isNotEmpty) queueDraftSave();
    } catch (e) {
      if (!active) return;
      editedDrafts.addAll(ids);
      documentErrors['desk'] = reason(e);
    } finally {
      redraw(() => savingDraft = false);
    }
  }

  Widget draftStatus(String id) {
    if (documentErrors.containsKey('desk')) {
      return box([
        label('Draft not synced · ${documentErrors['desk']}', color: warm),
        row([
          TextButton(
            onPressed: () async {
              await Clipboard.setData(ClipboardData(text: drafts[id]!.note));
              message('Memo copied');
            },
            child: const Text('Copy memo'),
          ),
          TextButton(
            onPressed: () {
              if (!versions.containsKey('desk')) {
                unawaited(readDocument('desk'));
              } else {
                unawaited(flushDrafts());
              }
            },
            child: const Text('Retry'),
          ),
        ]),
      ], color: warm);
    }
    return row([
      if (savingDraft || editedDrafts.contains(id))
        label('Saving draft…')
      else if (savedDrafts.containsKey(id))
        label('Draft synced', color: accent),
      if (editedDrafts.contains(id))
        TextButton(
          onPressed: savingDraft ? null : flushDrafts,
          child: const Text('Save now'),
        ),
    ]);
  }

  List<Json> get outstanding => path
      .where((m) => ((profile['wrong']?[m['id']] as List?) ?? []).isNotEmpty)
      .toList();
  List<Json> get workInProgress => path
      .where(
        (m) => drafts[m['id']]?.started == true && !done.containsKey(m['id']),
      )
      .toList();
  List<Json> get evidence =>
      path.where((m) => done.containsKey(m['id'])).toList();
  List<Json> get independent =>
      evidence.where((m) => profile['assisted']?[m['id']] != true).toList();
  List<Json> get resolved => evidence
      .where(
        (m) =>
            missed.containsKey(m['id']) && profile['wrong']?[m['id']] == null,
      )
      .toList();
  String get reputation => switch ((independent.length, resolved.length)) {
    (>= 12, _) => 'Decision maker',
    (>= 7, _) => 'Trusted reviewer',
    (>= 3, _) => 'Independent analyst',
    (_, >= 1) => 'Persistent problem solver',
    _ => evidence.isEmpty ? 'New candidate' : 'Apprentice',
  };
  String get supervisor => switch (profile['employer']?[track]) {
    'Cairo Gate' => 'Nour · Managing director',
    'Vale Partners' => 'Salma · Investment partner',
    'Aster Peak' => 'Lina · Portfolio manager',
    'Delta Arc' => 'Omar · Desk lead',
    _ => track == 'deals' ? 'Nour · Banking mentor' : 'Lina · Quant mentor',
  };
  String get guidance {
    if (outstanding.isNotEmpty) {
      final m = outstanding.last;
      final missedQuestions = profile['wrong'][m['id']] as List;
      return 'Revisit ${m['skill']} before moving on. You have ${missedQuestions.length} unanswered review ${missedQuestions.length == 1 ? 'point' : 'points'} in “${m['title']}”.';
    }
    if (stage == 1) {
      return 'The interview tests your reasoning. State the assumption first, calculate it, then tell me what evidence would change your answer.';
    }
    if (stage >= 2 && profile['employer']?[track] == null) {
      return 'You passed both interviews. Compare mandates and negotiate your compensation before choosing a desk. You can also keep practicing independently.';
    }
    final due = next['skill'];
    if (done.containsKey(next['id'])) {
      return 'The full track is complete. Revisit guided work independently and select your strongest assignments for a simulated CV.';
    }
    if (stage == 0) {
      return track == 'quant'
          ? 'Begin with the direction of the quote. Check which currency you hold and which currency measures profit before calculating a return.'
          : 'Start with an invoice. Follow the timing of the sale, the expense and the actual cash receipt through the statements.';
    }
    return switch (profile['employer']?[track]) {
      'Aster Peak' =>
        'Your next review covers $due. Separate model selection from validation and report the largest loss along with your expected reward.',
      'Delta Arc' =>
        'Your next review covers $due. Explain how much your edge depends on execution, available liquidity and the time of each signal.',
      'Cairo Gate' =>
        'Your next review covers $due. Lead with the client decision, quantify its price impact and cite the document you relied on.',
      'Vale Partners' =>
        'Your next review covers $due. Bring a downside case, an explicit walk-away condition and one protective deal term.',
      _ =>
        'Demonstrate $due independently. Include a calculation, a check and a clear recommendation in your memo.',
    };
  }

  Widget get coaching => box([
    row([
      Icon(Icons.forum_outlined, size: 20, color: cool),
      title(supervisor, size: 18),
    ]),
    _space,
    Text(guidance, style: const TextStyle(height: 1.55)),
    if (outstanding.isNotEmpty ||
        stage >= 2 && profile['employer']?[track] == null) ...[
      _space,
      Align(
        alignment: Alignment.centerLeft,
        child: outstanding.isNotEmpty
            ? primary(
                'Retry missed work',
                () => retryMission(outstanding.last),
                icon: Icons.restart_alt,
              )
            : primary(
                'Compare offers',
                () => go('Recruitment'),
                icon: Icons.work_outline,
              ),
      ),
    ],
  ], color: cool);
  Widget get standing => box([
    label('DESK REPUTATION', color: accent),
    const SizedBox(height: 6),
    title(reputation, size: 22),
    _space,
    stats([
      metric('Independent', '${independent.length}'),
      metric('Guided', '${evidence.length - independent.length}'),
      metric('Corrected', '${resolved.length}', color: accent),
    ]),
    _space,
    label(
      'Your first pass sets the credit. Independent passes earn new titles at 3, 7 and 12 assignments. Corrections improve your record without repeating XP.',
    ),
  ]);

  void retryMission(Json m) {
    final attempt = drafts[m['id']];
    if (attempt != null) {
      attempt.result = null;
      attempt.answers.clear();
    }
    openMission(m);
  }

  void openAssignmentFile(Json mission) {
    if (CaseBook.names.containsKey(mission['id'])) caseId = mission['id'];
    switch (mission['id']) {
      case 'q01':
        changeSpec({
          'start': '2024-01-02',
          'end': '2024-01-05',
          'mode': 'hold',
          'symbol': 'USD',
          'cost': 0,
        });
        plot = 'Spot';
      case 'd08' || 'd09':
        sheet = 2;
      case 'd12':
        sheet = 3;
      default:
        sheet = 0;
    }
    go(_tool(mission));
  }
}
