part of 'learning.dart';

// Match interval-1 for the unsynced portion only. Never mutate the server deck.
Json? projectGrades(Json base, List<Json> pending, int revision) {
  final cards = Map<String, dynamic>.from(base['cards']),
      days = Map<String, dynamic>.from(base['days']);
  int version = base['version'] ?? 0;
  String last = base['last'] ?? '';
  for (final e in pending) {
    if (e['courseRevision'] != revision || e['version'] != version) {
      return null;
    }
    final old = cards[e['card']];
    int interval = old?['interval'] ?? 0,
        strength = old?['strength'] ?? 250,
        lapses = old?['lapses'] ?? 0;
    switch (e['grade']) {
      case 'Again':
        interval = 0;
        strength = math.max(130, strength - 20);
        lapses++;
      case 'Hard':
        interval = math.max(1, (interval * 12 + 5) ~/ 10);
        strength = math.max(130, strength - 15);
      case 'Good':
        interval = math.max(1, (interval * strength + 50) ~/ 100);
      case 'Easy':
        interval = math.max(4, (interval * (strength + 30) + 50) ~/ 100);
        strength = math.min(320, strength + 15);
      default:
        return null;
    }
    interval = old?['next']?[e['grade']] ?? math.min(3650, interval);
    final due = DateTime.parse("${e['day']}T00:00:00Z")
        .add(Duration(days: interval))
        .toIso8601String()
        .substring(0, 10);
    cards[e['card']] = {
      'strength': strength,
      'interval': interval,
      'lapses': lapses,
      'due': due,
      'suspended': lapses >= 8,
    };
    days[e['day']] = (days[e['day']] ?? 0) + 1;
    last = e['event'];
    version++;
  }
  return {
    'hidden': ?base['hidden'],
    'cards': cards,
    'days': days,
    'last': last,
    'version': version,
  };
}

String practiceFeedback(String guess, String key) {
  String normalized(String x) =>
      x.trim().toLowerCase().replaceAll(RegExp(r'\s+'), ' ');
  if (normalized(guess) == normalized(key)) {
    return 'Exact match';
  }
  final parts = key.split('\n').first.split(' · ');
  if (parts.length < 2) {
    return 'Your answer';
  }
  final supplied = guess.split(RegExp(r'[·,;]')).map(normalized).toList();
  final matched = parts.indexed
      .where((e) => normalized(e.$2) == supplied.elementAtOrNull(e.$1))
      .length;
  return '$matched / ${parts.length} parts matched';
}

Json? _reviewLesson(_LearningState h, String? id) {
  if (id == null || id.isEmpty) {
    return null;
  }
  final lessons = {for (final l in rows(h.course['lessons'])) l['id']: l};
  final visited = <String>{};
  String? next = id;
  while (next != null && visited.add(next)) {
    final lesson = lessons[next];
    if (lesson == null) {
      return null;
    }
    next = _strings(lesson['requires'])
        .where((key) => h.progress['done'][key] != true)
        .firstOrNull;
    if (next == null) {
      return lesson;
    }
  }
  return null;
}

Widget _reviewLessonButton(_LearningState h, Json lesson, String title) =>
    TextButton.icon(
      icon: const Icon(Icons.menu_book_rounded, size: 18),
      label: Text(
        "$title · ${lesson['title']}",
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
      ),
      onPressed: h.busy
          ? null
          : () {
              h.sectionName = 'Lessons';
              h.openLesson(lesson);
            },
    );

// Guess checks are deliberately ephemeral. Only the original review buttons
// can create a scheduled review, including when a learner asks to retry.
({String question, String answer, double? number}) academyRecheck(
  Json item,
  Json? lesson,
  Iterable<Json> cards,
  int seed,
) {
  final Json raw = item['source'];
  final topic = academyModel(lesson?['title'] ?? '');
  if (topic.isNotEmpty) {
    final trial = AcademyExperiment(topic, 3 + (seed * 7) % 25);
    final question = switch (topic) {
      'conditional' =>
        'Of all flags, 18 are true and ${trial.value} are false. What percentage are true?',
      'regression' =>
        'For x = 1, 2, 3, 4, 5 and y = 2, 4, 6, 8, ${trial.value}, estimate the ordinary least squares slope with an intercept.',
      'sampling' =>
        'Independent observations have population standard deviation 12. What is the standard error of the mean with ${trial.value + 1} observations?',
      'compounding' =>
        'Invest 100 for five years at ${trial.value}% per year, compounded annually. What is the ending balance?',
      'binomial' =>
        'In five independent trials with success probability ${trial.value}/30, how many successes do you expect?',
      _ =>
        'Operations generated 70. Capital spending was ${trial.value}. How much free cash flow remains?',
    };
    return (
      question: question,
      answer: '${trial.formula} → ${trial.result.toStringAsFixed(2)}',
      number: trial.result,
    );
  }
  final options = cards
      .where(
        (c) =>
            c['id'] != raw['id'] &&
            c['front'] != raw['front'] &&
            (c['back'] ?? '') != '' &&
            c['back'] != raw['back'] &&
            ((raw['topic'] ?? '') != '' &&
                    c['topic'] == raw['topic'] &&
                    c['lesson'] == raw['lesson'] ||
                lesson != null && c['lesson'] == lesson['id']),
      )
      .take(50)
      .toList();
  final related = options.where((c) => c['topic'] == raw['topic']).toList();
  final pool = related.isNotEmpty ? related : options;
  if (pool.isNotEmpty) {
    final other = pool[seed % pool.length];
    final blanks = RegExp(r'\{\{([^{}\n]+)\}\}');
    final String front = other['front'];
    final solution = [
      for (final m in blanks.allMatches(front)) m[1]!,
      other['back'],
    ].join(' · ');
    return (
      question: front.replaceAll(blanks, '[…]'),
      answer: solution,
      number: null,
    );
  }
  final String retry = lesson?['activity']?['retry'] ?? '';
  final context = [
    'A colleague says this always holds. Give a counterexample or explain which condition would need to change.',
    'Teach a beginner using an example of your own. Name one common misunderstanding and correct it.',
    'Design a concrete case, change one assumption and explain whether the answer still applies.',
  ][seed % 3];
  return (
    question: '${retry.isEmpty ? item['front'] : retry}\n$context',
    answer:
        'Original explanation · ${item['back']}\nCheck your new example against the original conditions. This is self-review.',
    number: null,
  );
}

class _GuessRecheck extends StatefulWidget {
  const _GuessRecheck(
    this.item,
    this.lesson,
    this.cards,
    this.seed, {
    super.key,
  });
  final Json item;
  final Json? lesson;
  final Iterable<Json> cards;
  final int seed;
  @override
  State<_GuessRecheck> createState() => _GuessRecheckState();
}

class _GuessRecheckState extends State<_GuessRecheck> {
  int retry = 0;
  String response = '';
  bool revealed = false;
  @override
  Widget build(BuildContext context) {
    final test = academyRecheck(
      widget.item,
      widget.lesson,
      widget.cards,
      widget.seed + retry,
    );
    final value = double.tryParse(response.trim());
    final numeric = test.number != null;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('Try a different example · practice only', style: heading),
            gap(8),
            _mathText(test.question),
            if (!revealed)
              TextField(
                key: ValueKey(retry),
                maxLength: 500,
                maxLines: numeric ? 1 : 3,
                decoration: InputDecoration(
                  labelText: numeric
                      ? 'Answer to two decimals'
                      : 'Explain your answer',
                ),
                onChanged: (s) => response = s,
              ),
            if (!revealed)
              TextButton(
                onPressed: () => setState(() => revealed = true),
                child: const Text('Check example'),
              ),
            if (revealed) ...[
              if (response.trim().isNotEmpty) Text('Your answer · $response'),
              if (numeric && value != null)
                Text(
                  (value - test.number!).abs() <= .00500001
                      ? 'Correct to two decimals'
                      : 'Check your calculation',
                ),
              _mathText(test.answer),
              TextButton(
                onPressed: () => setState(() {
                  retry++;
                  response = '';
                  revealed = false;
                }),
                child: const Text('Try again'),
              ),
            ],
            Text(
              'Only grading the original card changes its schedule.',
              style: muted,
            ),
          ],
        ),
      ),
    );
  }
}

class _Cards extends StatefulWidget {
  const _Cards({super.key, required this.host});
  final _LearningState host;
  @override
  State<_Cards> createState() => _CardState();
}

class _CardState extends State<_Cards> {
  _LearningState get h => widget.host;

  String group = '', query = '', rememberedCard = '';
  bool reveal = false, practice = false, includeNew = false;
  int index = 0;
  final reviewScroll = ScrollController(keepScrollOffset: false);
  final scores = <String>[];
  final delays = <String, int>{};
  String guess = '';
  String confidence = '';
  final siblings = <String>[];
  bool hardOnly = false, choice = false, teachBack = false;
  final covered = <String, Set<int>>{};
  void rememberGrade(String id, String grade) {
    if (grade == 'Undo') {
      if (scores.isNotEmpty) {
        scores.removeLast();
      }
      if (siblings.isNotEmpty) {
        siblings.removeLast();
      }
      delays.clear();
    } else if (grade != 'Resume') {
      scores.add(grade);
      siblings.add(id);
      if (grade == 'Again') {
        delays[id] = scores.length + 2;
      } else {
        delays.remove(id);
      }
    }
    // A long answer may have scrolled the status and next prompt off screen.
    if (reviewScroll.hasClients) {
      reviewScroll.jumpTo(0);
    }
    reset();
  }

  Widget roundProgress() {
    final done = scores.length;
    final good = scores.where((v) => v == 'Good' || v == 'Easy').length;
    final combo =
        done -
        1 -
        math.max(scores.lastIndexOf('Again'), scores.lastIndexOf('Hard'));
    final motion = !MediaQuery.disableAnimationsOf(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [_iris.withValues(alpha: .2), _aqua.withValues(alpha: .09)],
        ),
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: _iris.withValues(alpha: .23)),
      ),
      child: Wrap(
        runSpacing: 10,
        spacing: 18,
        alignment: WrapAlignment.spaceBetween,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                done > 0 && done % 5 == 0
                    ? 'Round complete'
                    : 'Round ${done ~/ 5 + 1}',
                style: TextStyle(fontWeight: FontWeight.w700, color: _iris),
              ),
              Text(
                done == 0
                    ? 'Recall before you reveal'
                    : '$good recalled · ${done - good} to revisit',
                style: const TextStyle(fontSize: 13),
              ),
            ],
          ),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (var i = 0; i < 5; i++)
                Padding(
                  padding: const EdgeInsets.all(5),
                  child: Transform.rotate(
                    angle: math.pi / 4,
                    child: AnimatedContainer(
                      duration: Duration(milliseconds: motion ? 260 : 0),
                      height: 13,
                      width: 13,
                      decoration: BoxDecoration(
                        borderRadius: BorderRadius.circular(4),
                        color: i < (done == 0 ? 0 : (done - 1) % 5 + 1)
                            ? _aqua
                            : _iris.withValues(alpha: .24),
                      ),
                    ),
                  ),
                ),
            ],
          ),
          if (combo >= 2)
            Text(
              '$combo in a row',
              style: TextStyle(fontWeight: FontWeight.bold, color: _aqua),
            ),
        ],
      ),
    );
  }

  String nextReview(Json deck, String id, String grade) {
    if (grade == 'Again') {
      return (deck['cards'][id]?['lapses'] ?? 0) >= 7 ? 'Paused' : 'Retry';
    }
    final state = projectGrades(
      {
        'version': 0,
        'days': <String, dynamic>{},
        'cards': <String, dynamic>{
          if (deck['cards'][id] != null) id: deck['cards'][id],
        },
      },
      [
        {
          'courseRevision': revision,
          'event': 'preview',
          'version': 0,
          'day': day(),
          'card': id,
          'grade': grade,
        },
      ],
      revision,
    );
    final n = state?['cards'][id]?['interval'];
    return n == 1 ? 'Tomorrow' : '$n days';
  }

  void reset() {
    guess = '';
    confidence = '';
    reveal = false;
    index = 0;
    if (mounted) {
      setState(() {});
    }
  }

  List<Json> pending = [];
  Timer? retry;
  String problem = '';
  late final String courseID, storageKey;
  bool ready = false;
  bool get current => mounted && h.active && h.state['id'] == courseID;
  Json get base => h.state['deck'];
  int get revision => h.course['revision'] ?? 1;
  Json? get projection => projectGrades(base, pending, revision);

  @override
  void initState() {
    super.initState();
    courseID = h.state['id'];
    final String secret = h.state['reviewKey'] ?? '';
    storageKey = secret.isEmpty
        ? h.state['reviewQueue'] == null
              ? ''
              : 'review/${h.state["reviewQueue"]}'
        : 'review/${sha256.convert(utf8.encode(secret))}';
    ready = storageKey.isEmpty;
    if (ready) {
      return;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (current) {
        unawaited(h.run(sync));
      }
    });
    retry = Timer.periodic(const Duration(seconds: 30), (_) {
      if (current && problem.isEmpty && (!ready || pending.isNotEmpty)) {
        unawaited(h.run(sync));
      }
    });
  }

  @override
  void dispose() {
    CompanionFeed.release(this);
    retry?.cancel();
    reviewScroll.dispose();
    super.dispose();
  }

  Future<void> storeGrades(List<Json> next) async {
    if (next.isEmpty) {
      await LedgerApi.storage.delete(key: storageKey);
    } else {
      await LedgerApi.storage.write(key: storageKey, value: jsonEncode(next));
    }
    pending = next;
    if (current) {
      setState(() {});
    }
  }

  Future<void> sync() async {
    problem = '';
    try {
      if (!ready) {
        final value = await LedgerApi.storage.read(key: storageKey);
        if (!current) {
          return;
        }
        if (value != null) {
          pending = List<Json>.from(jsonDecode(value));
        }
        ready = true;
        setState(() {});
      }
      while (pending.isNotEmpty && current) {
        final result = await h.call('review', pending.first);
        if (!current) {
          return;
        }
        await storeGrades(pending.sublist(1));
        if (current) {
          h.state['deck'] = result;
          reset();
        }
      }
    } on ApiFailure catch (e) {
      if (!e.network && e.code < 500) {
        problem = e.reason;
      }
    } catch (e) {
      problem =
          'Could not access saved grades. Check device storage and try again.';
    }
    if (current) {
      setState(() {});
    }
  }

  Future<void> discard() async {
    if (!await confirm(
          context,
          'Discard pending grades?',
          'Reload the online deck and remove these unsynced grades from this device.',
        ) ||
        !current) {
      return;
    }
    await h.enter(courseID, keep: true);
    if (current) {
      await storeGrades([]);
      problem = '';
      reset();
    }
  }

  Future<void> grade(String key, String action) async {
    final deck = projection;
    if (deck == null || !ready || problem.isNotEmpty) {
      return;
    }
    final entry = <String, dynamic>{
      'id': courseID,
      'event': requestKey(),
      if (action == 'Again' && guess.trim().isNotEmpty)
        'response': guess.trim(),
      'card': key,
      'day': day(),
      'grade': action,
      'at': DateTime.now().millisecondsSinceEpoch,
      'courseRevision': revision,
      'version': deck['version'],
      'key': deck['last'],
      'action': action == 'Undo' ? 'undo' : 'rate',
    };
    if (storageKey.isEmpty || action == 'Undo' || action == 'Resume') {
      if (pending.isNotEmpty) {
        return;
      }
      final result = await h.call('review', entry);
      if (current) {
        h.state['deck'] = result;
        rememberGrade(key, action);
      }
      return;
    }
    await storeGrades([...pending, entry]);
    if (!current) {
      return;
    }
    rememberGrade(key, action);
    await sync();
  }

  @override
  Widget build(BuildContext context) {
    final all = rows(h.course['cards']);
    final fronts = {
      if (pending.isNotEmpty)
        for (final c in all) c['id']: c['front'],
    };
    final projected = projection, deck = projected ?? base;
    final blocked = h.busy || !ready || projected == null || problem.isNotEmpty;
    final today = day(), count = deck['days'][today] ?? 0;
    final due = <Json>[], later = <Json>[];
    String? waiting;
    final cloze = RegExp(r'\{\{([^{}\n]+)\}\}');
    for (final c in all) {
      if (deck['hidden']?[c['id']] == true) {
        continue;
      }
      if (group != '' && c['deck'] != group) {
        continue;
      }
      if (!"${c['front']} ${c['back']} ${c['topic']} ${c['tags']}"
          .toLowerCase()
          .contains(query)) {
        continue;
      }
      for (final reverse in [false, if (c['reverse'] == true) true]) {
        final id = c['id'] + (reverse ? ':reverse' : '');
        final answers = cloze
            .allMatches(c['front'])
            .map((v) => v.group(1))
            .join(' · ');
        final item = <String, dynamic>{
          'id': id,
          'front': reverse ? c['back'] : c['front'].replaceAll(cloze, '[…]'),
          'back': reverse
              ? c['front']
              : [answers, c['back']].where((v) => v != '').join('\n'),
          'source': c,
        };
        final s = deck['cards'][id];
        if (!practice &&
            siblings.contains(reverse ? c['id'] : '${c['id']}:reverse')) {
          continue;
        }
        final String lesson = c['lesson'] ?? '';
        if (s == null &&
            lesson.isNotEmpty &&
            h.progress['done'][lesson] != true) {
          waiting ??= lesson;
          if (!includeNew) {
            continue;
          }
        }
        if (hardOnly &&
            (s?['lapses'] ?? 0) == 0 &&
            (s?['difficulty'] ?? 0) < 7) {
          continue;
        }
        if (s != null && (s['suspended'] || today.compareTo(s['due']) < 0)) {
          later.add(item);
        } else {
          due.add(item);
        }
      }
    }
    if (!practice) {
      final order = {for (final (i, row) in due.indexed) row['id']: i};
      int rank(String id) => delays.containsKey(id)
          ? (delays[id]! <= scores.length ? 0 : 3)
          : deck['cards'][id] != null
          ? 1
          : 2;
      due.sort((a, b) {
        final String x = a['id'], y = b['id'];
        final priority = rank(x).compareTo(rank(y));
        if (priority != 0) {
          return priority;
        }
        final String left = deck['cards'][x]?['due'] ?? '',
            right = deck['cards'][y]?['due'] ?? '';
        return left == right
            ? order[x]!.compareTo(order[y]!)
            : left.compareTo(right);
      });
    }
    if (h.state['requestedItem'] != null && due.isNotEmpty) {
      final point = h.state.remove('requestedItem');
      final at = due.indexWhere((c) => c['id'] == point);
      if (at >= 0) {
        index = at;
      }
    }
    final item = due.isEmpty ? null : due[index % due.length];
    if (item != null && rememberedCard != item['id']) {
      rememberedCard = item['id'];
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (current && h.widget.visible && rememberedCard == item['id']) {
          h.room.api.rememberActivity('learning', courseID, {
            'kind': 'flashcards',
            'archive': rememberedCard,
          });
        }
      });
    }
    final alternatives = <String>[];
    final double stability =
        (deck['cards'][item?['id']]?['stability'] as num? ?? 0).toDouble();
    if (choice && !teachBack && item != null) {
      final side = item['id'].endsWith(':reverse') ? 'front' : 'back';
      for (final c in all) {
        if (c['deck'] != item['source']['deck'] ||
            c['id'] == item['source']['id']) {
          continue;
        }
        final String text = c[side] ?? '';
        if (text.isNotEmpty &&
            !text.contains('{{') &&
            text != item['back'] &&
            !alternatives.contains(text)) {
          alternatives.add(text);
        }
        if (alternatives.length == 3) {
          break;
        }
      }
      if (alternatives.isNotEmpty) {
        alternatives.insert(
          (item['id'].hashCode + scores.length) % (alternatives.length + 1),
          item['back'],
        );
      }
    }
    final d = <String, dynamic>{
      'limit': h.progress['limit'],
      'retention': h.progress['retention'] ?? 90,
    };
    final source = _reviewLesson(h, item?['source']['lesson']);
    final toStudy = _reviewLesson(h, waiting);
    final Json? memory = deck['cards'][item?['id']];
    final canReview = !blocked && (practice || count < h.progress['limit']);
    CompanionFeed.card(
      this,
      h.room.api,
      h.room.grant,
      canReview ? item : null,
      reveal: reveal,
      onGrade: (action) async {
        if (!current ||
            h.busy ||
            item == null ||
            h.room.expired ||
            CompanionFeed.cardID != item['id']) {
          return;
        }
        if (action == 'Reveal' && !reveal) {
          setState(() => reveal = true);
        } else if (reveal && (action == 'Good' || action == 'Again')) {
          await h.run(() => grade(item['id'], action));
        }
      },
    );
    final filters = Wrap(
      spacing: 8,
      children: [
        FilterChip(
          label: const Text('Difficult cards'),
          selected: hardOnly,
          onSelected: (v) {
            hardOnly = v;
            reset();
          },
        ),
        FilterChip(
          label: const Text('Multiple choice'),
          selected: choice,
          onSelected: (v) {
            choice = v;
            reset();
          },
        ),
      ],
    );
    return LayoutBuilder(
      builder: (context, constraints) {
        // Keep the recall action above the dock in short and landscape windows.
        final layout = NativeLayout.of(context, constraints.maxWidth);
        final compact =
            constraints.maxHeight < 620 || layout.effectiveWidth < 540;
        final pinReveal =
            compact && constraints.maxHeight >= 340 && layout.scale <= 2;
        Widget answerButton() => Center(
          child: FilledButton.icon(
            icon: const Icon(Icons.visibility_outlined, size: 18),
            label: const Text('Show answer'),
            style: FilledButton.styleFrom(
              backgroundColor: _iris,
              foregroundColor: _ink(_iris),
              padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 16),
            ),
            onPressed: () => setState(() => reveal = true),
          ),
        );
        final contents = _studyList([
          if (item == null || (!practice && count >= h.progress['limit'])) ...[
            _paper(_aqua, [
              _caption(
                Icons.task_alt,
                count >= h.progress['limit']
                    ? 'Daily limit reached'
                    : 'No cards due',
                _aqua,
              ),
              if (!includeNew && toStudy != null)
                _reviewLessonButton(h, toStudy, 'Unlock new cards'),
            ]),
            gap(12),
          ],
          if (pending.isNotEmpty || problem.isNotEmpty)
            section('Review sync', [
              if (problem.isNotEmpty)
                Text(problem, style: TextStyle(color: coral)),
              if (problem.isEmpty && projected == null)
                const Text(
                  'This deck changed. Sync to check your saved grades.',
                ),
              if (pending.isNotEmpty) ...[
                Text(
                  "${pending.length} ${pending.length == 1 ? 'grade' : 'grades'} saved on this device",
                ),
                Text(
                  'Sync within 7 days. Reviews stay encrypted until you reconnect in Flashcards.',
                  style: muted,
                ),
                Material(
                  type: MaterialType.transparency,
                  child: ExpansionTile(
                    title: const Text('View pending grades'),
                    children: [
                      for (final e in pending)
                        ListTile(
                          title: Text("${e['day']} · ${e['grade']}"),
                          subtitle: Text(
                            e['courseRevision'] == revision
                                ? fronts[e['card'].split(':').first] ??
                                      e['card']
                                : e['card'],
                          ),
                        ),
                      TextButton(
                        onPressed: h.busy ? null : () => h.run(discard),
                        child: const Text('Discard pending grades'),
                      ),
                    ],
                  ),
                ),
              ],
              TextButton(
                onPressed: h.busy ? null : () => h.run(sync),
                child: const Text('Sync now'),
              ),
            ]),
          ExpansionTile(
            tilePadding: const EdgeInsets.symmetric(horizontal: 4),
            leading: Icon(Icons.tune, size: 21, color: _iris),
            title: Text(group == '' ? 'All decks' : group, style: heading),
            subtitle: Text(
              "${due.length} due · $count / ${h.progress['limit']} reviewed",
            ),
            children: [
              pick(
                {'deck': group},
                'deck',
                'Deck',
                {'': 'All decks', for (final c in all) c['deck']: c['deck']},
                (v) {
                  group = v;
                  reset();
                },
                optional: true,
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Find tag, topic or card',
                ),
                onChanged: (s) {
                  query = s.toLowerCase();
                  reset();
                },
              ),
              if (waiting != null || includeNew)
                SwitchListTile(
                  value: includeNew,
                  title: const Text('Include cards from unfinished lessons'),
                  onChanged: (v) {
                    includeNew = v;
                    reset();
                  },
                ),
              SwitchListTile(
                value: teachBack,
                title: const Text('Explain in my own words'),
                subtitle: const Text(
                  'Describe the idea, give an example and note a limit. Self-review after revealing.',
                ),
                onChanged: (v) {
                  teachBack = v;
                  reset();
                },
              ),
              SwitchListTile(
                value: practice,
                title: const Text('Practice without grading'),
                onChanged: (v) {
                  practice = v;
                  reset();
                },
              ),
              TextButton(
                onPressed: () => h.run(
                  () => privateSheet(
                    context,
                    'Review settings',
                    (_) => [
                      input(d, 'limit', 'Reviews per day', numeric: true),
                      input(
                        d,
                        'retention',
                        'Target recall (%) · 80 to 97',
                        numeric: true,
                      ),
                      const Text(
                        'Higher targets schedule more frequent reviews. Existing due dates stay in place.',
                      ),
                    ],
                    () => h.update({
                      'action': 'limit',
                      'limit': int.tryParse("${d['limit']}") ?? 0,
                      'retention': int.tryParse("${d['retention']}") ?? -1,
                    }),
                  ),
                ),
                child: const Text('Review settings'),
              ),
            ],
          ),
          if (!practice) ...[
            _meter(count, h.progress['limit'], _iris),
            gap(10),
            if (!compact) roundProgress(),
          ],
          gap(16),
          if (!compact) filters,
          if (item != null && (practice || count < h.progress['limit']))
            CallbackShortcuts(
              bindings: {
                if (!reveal)
                  const SingleActivator(LogicalKeyboardKey.enter): () =>
                      setState(() => reveal = true),
                if (reveal && !practice && !blocked)
                  for (final (i, g) in [
                    'Again',
                    'Hard',
                    'Good',
                    'Easy',
                  ].indexed)
                    SingleActivator(
                      [
                        LogicalKeyboardKey.digit1,
                        LogicalKeyboardKey.digit2,
                        LogicalKeyboardKey.digit3,
                        LogicalKeyboardKey.digit4,
                      ][i],
                    ): () =>
                        unawaited(h.run(() => grade(item['id'], g))),
              },
              child: Focus(
                autofocus: true,
                child: GestureDetector(
                  onHorizontalDragEnd: (v) {
                    if (!reveal && v.velocity.pixelsPerSecond.dx.abs() > 260) {
                      setState(() => reveal = true);
                    }
                  },
                  child: _paper(_iris, [
                    Row(
                      children: [
                        Expanded(
                          child: _caption(
                            Icons.style_outlined,
                            item['source']['deck'],
                            _iris,
                          ),
                        ),
                        IconButton(
                          tooltip: 'Edit card',
                          onPressed: () =>
                              h.run(() => h.editCard(item['source'])),
                          icon: const Icon(Icons.edit_outlined, size: 19),
                        ),
                      ],
                    ),
                    if ((item['source']['topic'] ?? '') != '')
                      Text(item['source']['topic'], style: muted),
                    if (reveal && source != null)
                      _reviewLessonButton(
                        h,
                        source,
                        (memory?['lapses'] ?? 0) >= 2 ? 'Revisit' : 'Read',
                      ),
                    if (reveal && (memory?['delayed'] ?? 0) > 0)
                      Text(
                        "${memory?['recalled'] ?? 0} of ${memory?['delayed']} remembered on a later day",
                        style: muted,
                      ),
                    if (stability > 0)
                      ExpansionTile(
                        title: Text(
                          "${stability >= 30
                              ? 'Mastered'
                              : stability >= 7
                              ? 'Strengthening'
                              : 'Learning'} · Estimated recall",
                        ),
                        children: [
                          Wrap(
                            spacing: 14,
                            children: [
                              for (final day in [1, 3, 7, 14, 30, 60])
                                Builder(
                                  builder: (_) {
                                    final p =
                                        1 /
                                        math.sqrt(
                                          1 + 19 / 81 * day / stability,
                                        );
                                    return SizedBox(
                                      height: 104,
                                      child: Column(
                                        mainAxisAlignment:
                                            MainAxisAlignment.end,
                                        children: [
                                          Text('${(100 * p).round()}%'),
                                          Container(
                                            width: 20,
                                            height: p * 40,
                                            color: _iris,
                                          ),
                                          Text('${day}d'),
                                        ],
                                      ),
                                    );
                                  },
                                ),
                            ],
                          ),
                          const Text(
                            'Estimated after your last review, without more practice.',
                          ),
                        ],
                      ),
                    if (!reveal && (item['source']['image'] ?? '') != '')
                      const Text(
                        'Tap image regions to cover them until you reveal the answer.',
                      ),
                    for (final key in ['image', 'audio'])
                      if (item['source'][key] != '')
                        Stack(
                          children: [
                            _Attachment(
                              key: ValueKey((
                                item['source'][key],
                                h.downloads.containsKey(item['source'][key]),
                              )),
                              host: h,
                              slot: item['source'][key],
                            ),
                            if (!reveal && key == 'image')
                              Positioned.fill(
                                child: Column(
                                  children: [
                                    for (int y = 0; y < 6; y++)
                                      Expanded(
                                        child: Row(
                                          children: [
                                            for (int x = 0; x < 6; x++)
                                              Expanded(
                                                child: Builder(
                                                  builder: (_) {
                                                    final set = covered
                                                            .putIfAbsent(
                                                              item['id'],
                                                              () => <int>{},
                                                            ),
                                                        i = y * 6 + x;
                                                    return GestureDetector(
                                                      onTap: () => setState(() {
                                                        if (!set.add(i)) {
                                                          set.remove(i);
                                                        }
                                                      }),
                                                      child: ColoredBox(
                                                        color: set.contains(i)
                                                            ? const Color(
                                                                0xff6053b6,
                                                              )
                                                            : Colors
                                                                  .transparent,
                                                        child:
                                                            const SizedBox.expand(),
                                                      ),
                                                    );
                                                  },
                                                ),
                                              ),
                                          ],
                                        ),
                                      ),
                                  ],
                                ),
                              ),
                          ],
                        ),
                    ConstrainedBox(
                      constraints: BoxConstraints(
                        minHeight: MediaQuery.sizeOf(context).height < 710
                            ? 48
                            : reveal
                            ? 86
                            : 135,
                      ),
                      child: Padding(
                        padding: EdgeInsets.symmetric(
                          vertical: MediaQuery.sizeOf(context).height < 710
                              ? 8
                              : 20,
                        ),
                        child: Center(
                          child: DefaultTextStyle.merge(
                            textAlign: TextAlign.center,
                            style: TextStyle(
                              fontSize: item['front'].length > 100 ? 19 : 25,
                              fontWeight: FontWeight.w700,
                              height: 1.4,
                            ),
                            child: _mathText(item['front']),
                          ),
                        ),
                      ),
                    ),
                    if (!reveal) ...[
                      if (alternatives.isNotEmpty)
                        for (final x in alternatives)
                          Padding(
                            padding: const EdgeInsets.symmetric(vertical: 4),
                            child: OutlinedButton(
                              onPressed: () => setState(() {
                                guess = x;
                                reveal = true;
                              }),
                              child: Text(x),
                            ),
                          )
                      else
                        TextField(
                          key: ValueKey((item['id'], scores.length)),
                          maxLength: 600,
                          maxLines: teachBack ? 4 : 1,
                          autocorrect: false,
                          enableSuggestions: false,
                          decoration: InputDecoration(
                            prefixIcon: const Icon(Icons.psychology_outlined),
                            counterText: '',
                            hintText: teachBack
                                ? 'Teach it in your own words. Include a changed example.'
                                : 'Try from memory (optional)',
                          ),
                          onChanged: (v) => guess = v,
                          onSubmitted: (_) => setState(() => reveal = true),
                        ),
                      gap(14),
                    ] else if (guess.trim().isNotEmpty) ...[
                      _caption(
                        Icons.edit_note_rounded,
                        teachBack
                            ? 'Self-review · compare the claim, example and limit'
                            : practiceFeedback(guess, item['back']),
                        _iris,
                      ),
                      gap(8),
                      Text(guess, style: const TextStyle(height: 1.45)),
                      gap(10),
                    ],
                    if (!reveal)
                      Wrap(
                        spacing: 8,
                        children: [
                          for (final option in ['Guess', 'Unsure', 'Confident'])
                            ChoiceChip(
                              label: Text(option),
                              selected: confidence == option,
                              onSelected: (v) =>
                                  setState(() => confidence = v ? option : ''),
                            ),
                        ],
                      ),
                    if (reveal && confidence == 'Guess')
                      _GuessRecheck(
                        item,
                        source,
                        all.where((c) => deck['hidden']?[c['id']] != true),
                        scores.length + (memory?['lapses'] ?? 0) as int,
                        key: ValueKey(item['id']),
                      ),
                    if (!reveal && !pinReveal) answerButton(),
                    if (reveal) ...[
                      const Divider(),
                      gap(),
                      TweenAnimationBuilder<double>(
                        duration: Duration(
                          milliseconds: MediaQuery.disableAnimationsOf(context)
                              ? 0
                              : 190,
                        ),
                        tween: Tween(begin: 0, end: 1),
                        builder: (_, v, child) =>
                            Opacity(opacity: v, child: child),
                        child: Semantics(
                          liveRegion: true,
                          child: Column(
                            children: [
                              _caption(
                                Icons.lightbulb_outline,
                                'Answer',
                                _aqua,
                              ),
                              gap(),
                              DefaultTextStyle.merge(
                                style: const TextStyle(
                                  fontSize: 18,
                                  height: 1.55,
                                ),
                                child: _mathText(item['back']),
                              ),
                            ],
                          ),
                        ),
                      ),
                      gap(MediaQuery.sizeOf(context).height < 710 ? 8 : 24),
                      if (practice)
                        Center(
                          child: FilledButton.icon(
                            onPressed: () => setState(() {
                              guess = '';
                              index++;
                              reveal = false;
                            }),
                            icon: const Icon(Icons.arrow_forward),
                            label: const Text('Next'),
                          ),
                        )
                      else
                        Wrap(
                          alignment: WrapAlignment.center,
                          spacing: 8,
                          runSpacing: 8,
                          children: [
                            for (final (g, color) in [
                              ('Again', coral),
                              ('Hard', amber),
                              ('Good', _aqua),
                              ('Easy', _sky),
                            ])
                              FilledButton.tonal(
                                style: FilledButton.styleFrom(
                                  backgroundColor: color.withValues(alpha: .13),
                                  foregroundColor: color,
                                  minimumSize: const Size(104, 48),
                                ),
                                onPressed: blocked
                                    ? null
                                    : () => h.run(() => grade(item['id'], g)),
                                child: Column(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    Text(g),
                                    Text(
                                      nextReview(deck, item['id'], g),
                                      style: const TextStyle(
                                        fontSize: 11,
                                        fontWeight: FontWeight.w500,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                          ],
                        ),
                    ],
                  ], key: ValueKey((item['id'], scores.length))),
                ),
              ),
            ),
          if (compact) ...[gap(12), filters, if (!practice) roundProgress()],
          gap(12),
          Wrap(
            alignment: WrapAlignment.center,
            spacing: 10,
            children: [
              TextButton.icon(
                icon: const Icon(Icons.add, size: 18),
                onPressed: () => h.run(() => h.editCard(null)),
                label: const Text('Add card'),
              ),
              if (deck['last'] != '' &&
                  !practice &&
                  pending.isEmpty &&
                  !blocked)
                TextButton.icon(
                  icon: const Icon(Icons.undo, size: 18),
                  onPressed: () => h.run(() => grade('', 'Undo')),
                  label: const Text('Undo last grade'),
                ),
            ],
          ),
          if (later.isNotEmpty)
            ExpansionTile(
              title: const Text('Scheduled and suspended'),
              children: [
                for (final row in later)
                  ListTile(
                    title: Text(row['front']),
                    subtitle: Text(
                      "${deck['cards'][row['id']]['due']} · ${deck['cards'][row['id']]['lapses']} lapses",
                    ),
                    onTap: () => h.run(() => h.editCard(row['source'])),
                    trailing:
                        pending.isEmpty &&
                            !blocked &&
                            deck['cards'][row['id']]['suspended']
                        ? TextButton(
                            onPressed: () =>
                                h.run(() => grade(row['id'], 'Resume')),
                            child: const Text('Resume'),
                          )
                        : null,
                  ),
              ],
            ),
        ], controller: reviewScroll);
        return Column(
          children: [
            Expanded(child: contents),
            if (pinReveal &&
                !reveal &&
                item != null &&
                (practice || count < h.progress['limit']))
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
                child: answerButton(),
              ),
          ],
        );
      },
    );
  }
}
