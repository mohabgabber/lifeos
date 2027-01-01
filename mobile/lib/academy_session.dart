part of 'learning.dart';

String academyRank(int level) => switch (level) {
  >= 100 => 'Polymath',
  >= 50 => 'Expert',
  >= 25 => 'Specialist',
  >= 10 => 'Scholar',
  _ => 'Apprentice',
};
List<String> academySequence(Json c, int minutes) {
  final urgent =
      (c['deadline'] ?? -1) >= 0 && c['deadline'] <= 7 && c['questions'] > 0;
  final goals = <String>[
    if (urgent) 'Check',
    if ((c['reviews'] ?? 0) > 0) 'Recall',
    if (!urgent && (c['misses'] ?? 0) > 0 && c['questions'] > 0) 'Check',
    if (c['total'] > 0) 'Read',
    if (c['total'] > 0) 'Apply',
    if (!urgent && c['questions'] > 0 && (c['misses'] ?? 0) == 0) 'Check',
    if (c['cards'] > 0 && (c['reviews'] ?? 0) == 0) 'Recall',
  ];
  final count = minutes < 5
      ? 1
      : minutes < 10
      ? 2
      : minutes < 20
      ? 3
      : 4;
  return goals.take(count).toList();
}

// Checkpoints are private UI state, never evidence of completion or mastery.
// Ignore malformed legacy or remote records instead of breaking the shelf.
bool validAcademySession(Json data) {
  final s = data['session'], drafts = data['drafts'];
  if (s is! Json ||
      drafts is! Json ||
      drafts.length > 20 ||
      data['pace'] is! num ||
      !(data['pace'] as num).isFinite ||
      data['pace'] < 50 ||
      data['pace'] > 600) {
    return false;
  }
  for (final d in drafts.values) {
    if (d == true) {
      continue;
    }
    if (d is! Json ||
        [
          'prediction',
          'answer',
          'explanation',
        ].any((k) => d[k] != null && d[k] is! String) ||
        [
          'hint',
          'solution',
          'reveal',
          'checked',
        ].any((k) => d[k] != null && d[k] is! bool) ||
        [
          'value',
          'trial',
        ].any((k) => d[k] != null && (d[k] is! int || d[k] < 0 || d[k] > 30))) {
      return false;
    }
  }
  return s.isEmpty ||
      (s['course'] is String &&
          s['lesson'] is String &&
          s['minutes'] is int &&
          s['minutes'] > 0 &&
          s['steps'] is List &&
          s['steps'].length <= 4 &&
          (s['steps'] as List).every(
            const {'Read', 'Check', 'Apply', 'Recall'}.contains,
          ) &&
          s['index'] is int &&
          s['index'] >= 0 &&
          s['index'] < s['steps'].length);
}

extension _LearningSession on _LearningState {
  String get sessionKey =>
      'academy-session-${sha256.convert(utf8.encode('${room.api.origin}/${room.grant['member']}'))}';
  bool get hasSessionOwner =>
      (room.grant['member'] as String?)?.trim().isNotEmpty == true;
  Future<void> restoreSession() async {
    // Legacy or incomplete access grants have no private storage identity.
    // Do not read or write a shared "null" session for those members.
    if (!hasSessionOwner || sessionReady) {
      return;
    }
    sessionReady = true;
    final key = sessionKey;
    try {
      final saved = await LedgerApi.storage
          .read(key: key)
          .timeout(const Duration(seconds: 3));
      if (!active || key != sessionKey) {
        return;
      }
      if (saved != null && !sessionDirty) {
        final Json data = jsonDecode(saved);
        if (validAcademySession(data)) {
          studySession = data['session'];
          studyDrafts = data['drafts'];
          wordsPerMinute = (data['pace'] as num).toDouble();
        }
      }
    } catch (_) {
      /* The online lesson cursor remains independent. */
    }
    if (!active || key != sessionKey) {
      return;
    }
    final book = ExperienceBook(
      room.api,
      'learning',
      room.grant['member'],
      (data) => call('checkpoint', data),
      () => active && !room.expired && key == sessionKey,
    );
    studyBook = book;
    book.onFork = (prior, next) {
      if (prior == studyBranch) {
        studyBranch = next;
      }
    };
    book.addListener(() {
      if (!active || book.closed) {
        return;
      }
      if (sessionDirty && book.initialized) {
        unawaited(persistSession());
        return;
      }
      // Never replace an active editor. Divergent offline edits are kept as
      // independent branches and can be selected explicitly from Overview.
      final latest = book.heads
          .where((x) => x['state'] is Json && validAcademySession(x['state']))
          .firstOrNull;
      if (latest != null &&
          state.isEmpty &&
          latest['head'] != studyHead &&
          (studyHead.isEmpty || latest['id'] == studyBranch)) {
        useStudyBranch(latest);
      }
      scheduleMicrotask(draw);
    });
    unawaited(
      book.open().then((_) {
        if (active &&
            book.initialized &&
            book.heads.isEmpty &&
            (studySession.isNotEmpty || studyDrafts.isNotEmpty)) {
          unawaited(persistSession());
        }
      }),
    );
  }

  void useStudyBranch(Json row) {
    final Json data = row['state'];
    studyBranch = row['id'];
    studyHead = row['head'];
    studySession = Json.of(data['session']);
    studyDrafts = Json.of(data['drafts']);
    wordsPerMinute = (data['pace'] as num).toDouble();
  }

  Future<void> persistSession() {
    if (!hasSessionOwner) {
      return Future<void>.value();
    }
    final snapshot = <String, dynamic>{
      'session': studySession,
      'drafts': studyDrafts,
      'pace': wordsPerMinute,
    };
    final data = jsonEncode(snapshot);
    final book = studyBook;
    if (book != null && book.initialized && !book.closed && active) {
      sessionDirty = false;
      // If another device advanced the cursor during an active lesson,
      // the current editor still refers to its old base. Save separately.
      final changed = book.heads.any(
        (row) => row['id'] == studyBranch && row['head'] != studyHead,
      );
      studyBranch = book.save(changed ? '' : studyBranch, snapshot);
      studyHead = book.heads.firstOrNull?['head'] ?? '';
    } else {
      sessionDirty = true;
    }
    final key = sessionKey;
    return sessionWrites = sessionWrites.then((_) async {
      try {
        await LedgerApi.storage.write(key: key, value: data);
      } catch (_) {
        if (active) {
          error = 'Session could not be saved on this device.';
          draw();
        }
      }
    });
  }

  void observePace(int first, int last) {
    if (first < 0 || last <= first || last - first > 6) {
      return;
    }
    final current = rows(course['lessons'])
        .where((l) => l['id'] == lesson)
        .firstOrNull;
    if (current == null) {
      return;
    }
    final sections = lessonSections(current['text'] ?? '');
    final words = sections
        .skip(first)
        .take(last - first)
        .join(' ')
        .split(RegExp(r'\s+'))
        .length;
    final elapsed = room.now - paceAt;
    if (elapsed < 6000 || elapsed > 150000 || words < 15) {
      return;
    }
    final rate = words * 60000 / elapsed;
    if (rate < 50 || rate > 600) {
      return;
    }
    wordsPerMinute = wordsPerMinute * .8 + rate * .2;
    unawaited(persistSession());
  }

  Widget courseIcon(String title, {double size = 46}) {
    final palette = [_aqua, _iris, _sky, amber, coral];
    final n = title.runes.fold<int>(0, (v, r) => (v * 31 + r) % 997);
    final color = palette[n % palette.length];
    final icon = switch (title.toLowerCase()) {
      final s when s.contains('quant') => Icons.scatter_plot_outlined,
      final s when s.contains('finance') => Icons.candlestick_chart_rounded,
      final s when s.contains('corporate') => Icons.domain_outlined,
      final s when s.contains('cfa') => Icons.account_balance_outlined,
      _ => [
        Icons.hub_outlined,
        Icons.biotech,
        Icons.language,
        Icons.auto_stories,
      ][n % 4],
    };
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [
            Color.alphaBlend(
              color.withValues(alpha: .58),
              const Color(0xff172740),
            ),
            const Color(0xff101c35),
          ],
          begin: Alignment.topRight,
          end: Alignment.bottomLeft,
        ),
        borderRadius: BorderRadius.circular(size * .24),
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(size * .24),
        child: CustomPaint(
          painter: _CoverLines(n),
          child: Align(
            alignment: const Alignment(-.32, -.24),
            child: Icon(icon, size: size * .49, color: Colors.white),
          ),
        ),
      ),
    );
  }

  Widget courseShelf() {
    final courses = library.where((v) => v['kind'] == 'course').toList();
    if (courses.isEmpty) {
      return ListTile(
        leading: const Icon(Icons.school_outlined),
        title: const Text('Create or import a course'),
        onTap: () => setStateArea('Courses'),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text('Your courses', style: heading),
        gap(),
        SizedBox(
          height: 148,
          child: ListView(
            scrollDirection: Axis.horizontal,
            children: [
              for (final c in courses)
                SizedBox(
                  width: 162,
                  child: InkWell(
                    onTap: () => run(() => enter(c['id'])),
                    child: Padding(
                      padding: const EdgeInsets.all(8),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          courseIcon(c['data']['title'], size: 60),
                          gap(10),
                          Text(
                            c['data']['title'],
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontWeight: FontWeight.bold),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
        gap(),
      ],
    );
  }

  void setStateArea(String value) {
    area = value;
    draw();
  }

  Future<void> beginSession(
    Json c,
    List<String> steps,
    int minutes, {
    bool listen = false,
    bool resume = false,
  }) async {
    if (!resume) {
      studySession = {
        'course': c['id'],
        'lesson': c['focusID'],
        'minutes': minutes,
        'steps': steps,
        'index': 0,
      };
      await persistSession();
    }
    final seq = _strings(studySession['steps']);
    if (seq.isEmpty || !active) {
      return;
    }
    final first = seq[studySession['index']];
    guided = first == 'Apply';
    startListen = listen;
    final requested = studySession['lesson'];
    await enter(
      c['id'],
      requested: requested == '' ? null : requested,
      mode: first == 'Recall'
          ? 'Flashcards'
          : first == 'Check'
          ? 'Assessment'
          : 'Courses',
    );
  }

  Widget sessionBar() {
    final seq = _strings(studySession['steps']);
    final i = studySession['index'] as int? ?? 0;
    if (seq.isEmpty || i >= seq.length) {
      return const SizedBox.shrink();
    }
    final finalStep = i == seq.length - 1;
    return Material(
      color: _sky.withValues(alpha: .08),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 10),
        child: Row(
          children: [
            Expanded(
              child: Text(
                '${seq[i]} · ${i + 1}/${seq.length} · ~${(studySession['minutes'] / seq.length).ceil()} min',
                maxLines: 2,
              ),
            ),
            TextButton(
              onPressed: busy
                  ? null
                  : () => run(() async {
                      await saveCursor();
                      if (!active) {
                        return;
                      }
                      if (finalStep) {
                        final completed = studySession;
                        studySession = {};
                        await persistSession();
                        if (!mounted || !active || state.isEmpty) {
                          return;
                        }
                        await showDialog<void>(
                          context: context,
                          builder: (ctx) => AlertDialog(
                            title: const Text('Session finished'),
                            content: Text(
                              "${seq.join(' → ')}\n${completed['minutes']} minutes planned · ${rows(course['lessons']).where((l) => progress['done'][l['id']] == true).length} lessons completed in this course. Only submitted answers count toward mastery.",
                            ),
                            actions: [
                              TextButton(
                                onPressed: () => Navigator.pop(ctx),
                                child: const Text('Done'),
                              ),
                            ],
                          ),
                        );
                      } else {
                        studySession['index'] = i + 1;
                        studySession['lesson'] = lesson;
                        guided = seq[i + 1] == 'Apply';
                        sectionName = switch (seq[i + 1]) {
                          'Recall' => 'Cards',
                          'Check' => 'Quizzes',
                          _ => 'Lessons',
                        };
                        pdfSlot = null;
                        await persistSession();
                        if (active) {
                          rememberLesson();
                        }
                      }
                    }),
              child: Text(finalStep ? 'Finish' : 'Next activity'),
            ),
            IconButton(
              tooltip: 'Save and stop',
              onPressed: busy
                  ? null
                  : () {
                      studySession['lesson'] = lesson;
                      unawaited(persistSession());
                      pdfSlot = null;
                      area = 'Overview';
                      back();
                    },
              icon: const Icon(Icons.pause_circle_outline),
            ),
          ],
        ),
      ),
    );
  }

  Widget studyMode(Json l) {
    final remaining = lessonSections(l['text'])
        .skip(lastParagraph ?? 0)
        .join(' ')
        .split(RegExp(r'\s+'))
        .length;
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Wrap(
        spacing: 8,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          for (final option in [false, true])
            ChoiceChip(
              label: Text(option ? 'Guided' : 'Textbook'),
              selected: guided == option,
              onSelected: (_) {
                guided = option;
                draw();
              },
            ),
          Text(
            '~${math.max(1, (remaining / wordsPerMinute).ceil())} min',
            style: muted,
          ),
        ],
      ),
    );
  }

  Widget prerequisiteBanner(Json l) {
    final first = _reviewLesson(this, l['id']);
    return _paper(amber, [
      const Text(
        'Preview · Complete the prerequisites before recording progress.',
      ),
      if (first != null) _reviewLessonButton(this, first, 'Start here'),
    ]);
  }
}

class _SessionPlan extends StatefulWidget {
  const _SessionPlan(this.host, this.course, {super.key});
  final _LearningState host;
  final Json course;
  @override
  State<_SessionPlan> createState() => _SessionPlanState();
}

class _SessionPlanState extends State<_SessionPlan> {
  int minutes = 5;
  late List<String> steps = academySequence(widget.course, minutes);
  @override
  Widget build(BuildContext context) {
    final c = widget.course, h = widget.host;
    final saved = h.studySession['course'] == c['id'];
    final total = c['total'] as int;
    final done = c['completed'] as int;
    final focus = [
      if ((c['subject'] ?? '') != '') c['subject'],
      if ((c['focus'] ?? '') != '') c['focus'] else c['action'],
    ];
    final active = saved ? _strings(h.studySession['steps']) : steps;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            h.courseIcon(c['title'], size: 78),
            const SizedBox(width: 18),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(c['title'], style: headline),
                  gap(),
                  Text(focus.join(' · ')),
                ],
              ),
            ),
          ],
        ),
        gap(18),
        if (total > 0) ...[
          _meter(done, total, _aqua),
          gap(8),
          Text(
            '$done / $total lessons · ~${c['minutes']} min planned work left',
            style: muted,
          ),
        ],
        gap(12),
        if ((h.studyBook?.heads.length ?? 0) > 1)
          ExpansionTile(
            title: const Text('Saved study sessions'),
            subtitle: const Text('Separate edits from your devices'),
            children: [
              for (final row in h.studyBook!.heads)
                if (row['state'] is Json &&
                    validAcademySession(row['state']) &&
                    row['state']['updated'] is int)
                  ListTile(
                    selected: row['id'] == h.studyBranch,
                    title: Text(h.displayTime(row['state']['updated'])),
                    subtitle: Text(
                      '${row['state']['drafts'].length} saved activities',
                    ),
                    onTap: () {
                      h.useStudyBranch(row);
                      h.draw();
                    },
                  ),
            ],
          ),
        if (h.studyBook?.status.isNotEmpty == true)
          Text(h.studyBook!.status, style: muted),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            FilledButton.icon(
              icon: const Icon(Icons.play_arrow_rounded),
              onPressed: steps.isEmpty || h.busy
                  ? null
                  : () => h.run(
                      () => h.beginSession(c, steps, minutes, resume: saved),
                    ),
              label: Text(saved ? 'Resume session' : 'Continue learning'),
            ),
            if (total > 0)
              TextButton.icon(
                icon: const Icon(Icons.headphones),
                onPressed: h.busy
                    ? null
                    : () => h.run(() async {
                        h.startListen = true;
                        await h.enter(
                          c['id'],
                          requested: c['focusID'] == '' ? null : c['focusID'],
                          mode: 'Courses',
                        );
                      }),
                label: const Text('Listen'),
              ),
          ],
        ),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: Text(
            "${saved ? h.studySession['minutes'] : minutes} min · ${active.join(' → ')}",
          ),
          children: [
            if (saved)
              TextButton(
                onPressed: () {
                  h.studySession = {};
                  unawaited(h.persistSession());
                  h.draw();
                },
                child: const Text('Plan a new session'),
              )
            else ...[
              Wrap(
                spacing: 6,
                children: [
                  for (final t in [5, 10, 20, 30, 45, 60])
                    ChoiceChip(
                      label: Text('$t min'),
                      selected: t == minutes,
                      onSelected: (_) => setState(() {
                        minutes = t;
                        steps = academySequence(c, t);
                      }),
                    ),
                ],
              ),
              Slider(
                min: 1,
                max: 120,
                divisions: 119,
                value: minutes.toDouble(),
                label: '$minutes min',
                onChanged: (v) => setState(() {
                  minutes = v.round();
                  steps = academySequence(c, minutes);
                }),
              ),
              for (final s in academySequence(c, 120))
                CheckboxListTile(
                  title: Text(s),
                  value: steps.contains(s),
                  onChanged: (value) => setState(() {
                    if (value == true) {
                      steps.add(s);
                    } else {
                      steps.remove(s);
                    }
                  }),
                ),
            ],
          ],
        ),
      ],
    );
  }
}

int? nearestReadingParagraph(Iterable<int> available, int requested) {
  int? best;
  for (final i in available) {
    if (i == requested) {
      return i;
    }
    if (best == null ||
        (i - requested).abs() < (best - requested).abs() ||
        (i - requested).abs() == (best - requested).abs() && i < best) {
      best = i;
    }
  }
  return best;
}

// Static, text-free illustrations. The subject and progress remain legible
// without this decorative layer, even with a large accessibility font.
class _SubjectMark extends StatelessWidget {
  const _SubjectMark(this.subject, {this.compact = false});
  final String subject;
  final bool compact;
  @override
  Widget build(BuildContext context) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    final kind = switch (subject.toLowerCase()) {
      final s
          when RegExp('quant|probability|math|statistics|regression')
              .hasMatch(s) =>
        0,
      final s
          when RegExp('financ|invest|market|portfolio|equity|econom')
              .hasMatch(s) =>
        1,
      final s when RegExp('corporat|acquisition|merger|business').hasMatch(s) =>
        2,
      _ => 3,
    };
    return ExcludeSemantics(
      child: RepaintBoundary(
        child: CustomPaint(
          size: compact ? const Size(42, 32) : const Size(88, 60),
          painter: _SubjectDrawing(kind, dark),
        ),
      ),
    );
  }
}

class _SubjectDrawing extends CustomPainter {
  const _SubjectDrawing(this.kind, this.dark);
  final int kind;
  final bool dark;
  @override
  void paint(Canvas c, Size size) {
    c.save();
    c.scale(size.width / 100, size.height / 68);
    final ink = dark ? const Color(0xffebdfc7) : const Color(0xff353247);
    final rust = dark ? const Color(0xfff8b274) : const Color(0xffb45226);
    final pen = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2.4
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round
      ..color = ink;
    c.drawCircle(
      const Offset(53, 34),
      33,
      Paint()..color = rust.withValues(alpha: .12),
    );
    c.drawCircle(
      const Offset(72, 15),
      10,
      Paint()..color = rust.withValues(alpha: .55),
    );
    if (kind == 0) {
      c.drawLine(const Offset(9, 55), const Offset(91, 55), pen);
      c.drawPath(
        Path()
          ..moveTo(8, 53)
          ..cubicTo(32, 53, 33, 10, 50, 10)
          ..cubicTo(67, 10, 68, 53, 92, 53),
        pen,
      );
      for (var x = 30; x <= 65; x += 5) {
        final y = 53 - 41 * math.exp(-math.pow((x - 50) / 17, 2));
        c.drawLine(
          Offset(x.toDouble(), y),
          Offset(x.toDouble(), 52),
          Paint()
            ..strokeWidth = 2
            ..color = rust,
        );
      }
    } else if (kind == 1) {
      for (final (i, y) in [39.0, 32.0, 38.0, 20.0, 13.0].indexed) {
        final x = 16.0 + i * 16;
        c.drawRect(
          Rect.fromLTRB(x, y, x + 9, 55),
          Paint()..color = i.isEven ? rust : ink.withValues(alpha: .72),
        );
      }
      c.drawPath(
        Path()
          ..moveTo(10, 29)
          ..lineTo(33, 20)
          ..lineTo(49, 27)
          ..lineTo(74, 5),
        pen,
      );
    } else if (kind == 2) {
      for (final (i, y) in [26.0, 12.0, 34.0].indexed) {
        final x = 14.0 + i * 24;
        c.drawRect(Rect.fromLTRB(x, y, x + 22, 57), pen);
        for (double k = y + 7; k < 54; k += 8) {
          c.drawLine(Offset(x + 6, k), Offset(x + 16, k), pen..color = rust);
        }
        pen.color = ink;
      }
    } else {
      c.drawPath(
        Path()
          ..moveTo(50, 24)
          ..quadraticBezierTo(34, 14, 11, 17)
          ..lineTo(11, 49)
          ..quadraticBezierTo(33, 45, 50, 56)
          ..quadraticBezierTo(67, 45, 89, 49)
          ..lineTo(89, 17)
          ..quadraticBezierTo(66, 14, 50, 24)
          ..lineTo(50, 56),
        pen,
      );
      for (double y = 25; y < 42; y += 7) {
        c.drawLine(Offset(21, y), Offset(39, y + 3), pen..color = rust);
      }
    }
    c.restore();
  }

  @override
  bool shouldRepaint(_SubjectDrawing old) =>
      kind != old.kind || dark != old.dark;
}

class _CoverLines extends CustomPainter {
  const _CoverLines(this.seed);
  final int seed;
  @override
  void paint(Canvas c, Size size) {
    c.scale(size.width / 100, size.height / 100);
    final pen = Paint()
      ..color = const Color(0x60d7f3ff)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5;
    for (int i = 0; i < 7; i++) {
      final d = i * 6.0;
      if (seed.isEven) {
        c.drawCircle(Offset(96, 96 - seed % 17.0), 12 + d, pen);
      } else {
        c.drawPath(
          Path()
            ..moveTo(0, 108 - d)
            ..quadraticBezierTo(63, 74 + d * .3, 108, 30 - d * .55),
          pen,
        );
      }
    }
    for (int i = 0; i < 8; i++) {
      c.drawCircle(
        Offset((seed + i * 29) % 100.0, 10 + (i * 17 + seed) % 84.0),
        1.15,
        Paint()..color = const Color(0x66ffffff),
      );
    }
  }

  @override
  bool shouldRepaint(_CoverLines old) => old.seed != seed;
}
