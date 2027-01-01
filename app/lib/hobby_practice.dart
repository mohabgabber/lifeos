part of 'hobbies.dart';

typedef _Tone = ({int hz, int start, int ms});
Uint8List _samples(List<_Tone> tones, int volume) {
  final length = tones.last.start + tones.last.ms;
  final bytes = ByteData(math.min(30000, length) * 32);
  for (final tone in tones) {
    final n = tone.ms * 16;
    for (int i = 0; i < n; i++) {
      final offset = tone.start * 32 + i * 2;
      if (offset >= bytes.lengthInBytes) break;
      final fade = math.min(64, math.min(i, n - i)) / 64;
      bytes.setInt16(
        offset,
        (math.sin(2 * math.pi * tone.hz * i / 16000) * fade * volume * 120)
            .round(),
        Endian.little,
      );
    }
  }
  return bytes.buffer.asUint8List();
}

class _Exercises extends StatefulWidget {
  const _Exercises({required this.room, required this.morse});
  final _HobbiesState room;
  final bool morse;
  @override
  State<_Exercises> createState() => _ExerciseState();
}

const _examples = [
  'Recall the digits in order. For 4 1 8 enter 418.',
  'Remember the lit squares and tap them in any order.',
  'Wait for green and tap. Early presses count as misses.',
  'Find the next number. For 4, 7, 10 enter 13.',
  'Calculate the result. Multiply before adding.',
  'Decide whether the clues support the statement.',
  'Estimate the number of dots within 15%.',
  'Read the sentence once, then answer a question.',
  'Low = 1, middle = 2, high = 3. Enter the tone sequence.',
  'Count the stars and add the numbers. Separate the answers with a space.',
  'Picture each object in a room, then recall it.',
  'Hold the digits in mind, then enter them backwards. For 4 1 8 enter 814.',
];

class MorseCourse {
  MorseCourse(List<Json> log, String order, DateTime now, [List<Json>? saved]) {
    final seen = <String>{};
    final quiz = <Json>[];
    maxLevel = order.length - 1;
    for (final entry in log) {
      if (entry['topic'] != 'Morse' || entry['signal'] == null) continue;
      final String signal = entry['signal'], drill = entry['drill'];
      final send = drill.startsWith('Send');
      if (seen.add('$send/$signal') && entry['correct'] == 0) {
        missed.add((signal: signal, send: send));
      }
      final int atLevel = entry['level'];
      if (drill == 'Koch quiz' &&
          atLevel <= maxLevel &&
          order.substring(0, atLevel + 1).contains(signal)) {
        if (saved == null) quiz.add(entry);
        if (DateUtils.isSameDay(
          DateTime.fromMillisecondsSinceEpoch(entry['at']),
          now,
        )) {
          today++;
        }
      }
    }
    if (saved != null) quiz.addAll(saved);
    for (final q in quiz) {
      level = math.max(level, q['level'] as int);
    }
    final recent = quiz.where((e) => e['level'] == level).take(10).toList();
    correct = recent.where((e) => e['correct'] == 1).length;
    if (recent.length == 10 &&
        correct >= 9 &&
        recent.any((e) => e['signal'] == order[level] && e['correct'] == 1)) {
      if (level < maxLevel) {
        level++;
        recent.clear();
        correct = 0;
      } else {
        complete = true;
      }
    }
    total = recent.length;
    outcomes = [
      for (final r in recent.reversed) r['correct'] == 1,
      ...List<bool?>.filled(10 - total, null),
    ];
    symbols = order.substring(0, level + 1);
    pool = [...symbols.split(''), order[level]];
    for (final m in missed) {
      if (!m.send && m.signal.length == 1 && symbols.contains(m.signal)) {
        pool.addAll([m.signal, m.signal]);
      }
    }
    if (total >= 3 && !recent.take(3).any((e) => e['signal'] == order[level])) {
      pool = [order[level]];
    }
  }
  int level = 1, maxLevel = 1, today = 0, total = 0, correct = 0;
  bool complete = false;
  late List<bool?> outcomes;
  late String symbols;
  late List<String> pool;
  final missed = <({String signal, bool send})>[];
}

class _SignalScope extends CustomPainter {
  _SignalScope(this.signal, this.tint, this.still) : super(repaint: signal);
  final ValueNotifier<int> signal;
  final Color tint;
  final bool still;
  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()..color = Colors.white.withValues(alpha: .055);
    for (int i = 0; i < 16; i++) {
      final x = i * size.width / 16;
      canvas.drawLine(Offset(x, 0), Offset(x, size.height), paint);
    }
    for (int i = 0; i <= 4; i++) {
      final y = i * size.height / 4;
      canvas.drawLine(Offset(0, y), Offset(size.width, y), paint);
    }
    paint
      ..color = tint
      ..strokeWidth = math.max(1.5, size.width / 56 - 2)
      ..strokeCap = StrokeCap.round;
    for (int i = 0; i < 56; i++) {
      final x = (i + .5) * size.width / 56;
      final phase = still ? i : i + signal.value;
      final amp = signal.value < 0
          ? .5
          : 1.5 +
                size.height *
                    .38 *
                    (math.sin(phase * .63) * math.sin(phase * .13)).abs();
      canvas.drawLine(
        Offset(x, size.height / 2 - amp),
        Offset(x, size.height / 2 + amp),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_SignalScope old) =>
      old.signal != signal || old.tint != tint || old.still != still;
}

class _ExerciseState extends State<_Exercises> {
  final rng = math.Random(),
      answer = TextEditingController(),
      clock = Stopwatch()..start();
  final focus = FocusNode();
  bool cool = false;
  final pulses = <Timer>[];
  final light = ValueNotifier<int>(-1);
  Color get lamp => cool ? const Color(0xff74e4d8) : const Color(0xffffc778);
  Color get caseColor =>
      cool ? const Color(0xff0a252a) : const Color(0xff211b17);
  void quiet() {
    for (final timer in pulses) {
      timer.cancel();
    }
    pulses.clear();
    light.value = -1;
  }

  void broadcast(List<_Tone> notes) {
    quiet();
    for (final entry in notes.indexed) {
      final t = entry.$2;
      pulses.add(
        Timer(Duration(milliseconds: t.start), () => light.value = entry.$1),
      );
      pulses.add(
        Timer(Duration(milliseconds: t.start + t.ms), () => light.value = -1),
      );
    }
    unawaited(sound(notes));
  }

  static const audio = MethodChannel('lifeos/tones');
  _HobbiesState get room => widget.room;
  String target = 'K',
      mode = 'Listen',
      group = 'Koch',
      note = '',
      prompt = '',
      show = '';
  int level = 1,
      wpm = 16,
      gapSpeed = 10,
      hz = 580,
      volume = 30,
      down = -1,
      up = -1,
      start = 0;
  int idx = 0, delay = 0, prior = 1;
  bool vibration = false,
      timed = false,
      live = false,
      paused = false,
      view = false;
  Timer? pulse;
  List<int> mistakes = [], lit = [];
  List<_Tone> tones = [];
  List<String> get drills => List<String>.from(room.data['drills']);
  String get drill => drills[idx];
  Json get alphabet => room.data['morse'];
  String get dots => target.split('').map((s) => alphabet[s]).join(' ');
  int get ms => clock.elapsedMilliseconds;
  bool get send => mode == 'Send';
  double get dot => 1200 / wpm;
  void draw() {
    if (mounted) setState(() {});
  }

  T random<T>(List<T> values) => values[rng.nextInt(values.length)];
  @override
  void dispose() {
    pulse?.cancel();
    quiet();
    light.dispose();
    unawaited(sound([]));
    focus.dispose();
    answer.dispose();
    super.dispose();
  }

  Future<void> sound(List<_Tone> notes) async {
    try {
      await audio.invokeMethod<void>(
        notes.isEmpty ? 'stop' : 'play',
        notes.isEmpty ? null : _samples(notes, volume),
      );
    } catch (_) {
      if (mounted && notes.isNotEmpty) notice(context, 'Audio unavailable');
    }
  }

  void play() {
    final notes = <_Tone>[];
    final space = math.max(
      dot,
      (60000 / math.min(wpm, gapSpeed) - 31 * dot) / 19,
    );
    double t = 0;
    for (final symbol in dots.split('')) {
      if (symbol == ' ') {
        t += 3 * space - dot;
        continue;
      }
      final d = dot * (symbol == '-' ? 3 : 1);
      notes.add((start: t.round(), ms: d.round(), hz: hz));
      t += d + dot;
    }
    if (down < 0) {
      broadcast(notes);
    }
  }

  String get letters => switch (group) {
    'Digits' => '0123456789',
    'Punctuation' =>
      alphabet.keys.where((s) => RegExp('[^A-Z0-9]').hasMatch(s)).join(),
    'Koch' => (room.data['sequence'] as String).substring(
      0,
      math.min(
        (practiceLevel ?? progress.level) + 1,
        (room.data['sequence'] as String).length,
      ),
    ),
    _ => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ',
  };
  bool get quiz => mode == 'Quiz';
  bool retrying = false;
  int quizLevel = 1;
  int? practiceLevel;
  MorseCourse get progress => MorseCourse(
    room.log,
    room.data['sequence'],
    DateTime.now(),
    room.courseHistory,
  );
  void retryMissed() {
    final list = progress.missed;
    if (list.isEmpty) return;
    final m = random(list);
    mode = m.send ? 'Send' : 'Receive';
    signal(m.signal, true);
  }

  void nextSignal() {
    if (retrying && progress.missed.isNotEmpty) {
      retryMissed();
    } else {
      signal();
    }
  }

  void signal([String? value, bool retry = false]) {
    retrying = retry;
    final course = progress;
    quizLevel = course.level;
    level = quiz ? quizLevel : practiceLevel ?? course.level;
    if (quiz) value = random(course.pool);
    String char() => random(letters.split(''));
    target =
        value ??
        switch (group) {
          'Words' => random(List<String>.from(room.data['words'])),
          'Callsigns' =>
            '${char()}${char()}${rng.nextInt(9) + 1}${char()}${char()}',
          _ => List.generate(
            mode == 'Listen' ? 1 : math.min(6, 1 + level ~/ 4),
            (_) => char(),
          ).join(),
        };
    note = '';
    down = up = -1;
    mistakes = [];
    answer.clear();
    start = ms;
    draw();
    if (send) {
      quiet();
      unawaited(sound([]));
      focus.requestFocus();
    } else {
      play();
    }
  }

  void press() {
    if (!send || note != '' || down >= 0) return;
    quiet();
    down = ms;
    light.value = 0;
    if (up >= 0 && down - up > dot * 2 && !answer.text.endsWith(' ')) {
      answer.text += ' ';
    }
    if (vibration) unawaited(HapticFeedback.lightImpact());
    unawaited(sound([(start: 0, hz: hz, ms: 2000)]));
    draw();
  }

  void lift() {
    if (down < 0) return;
    light.value = -1;
    up = ms;
    final len = up - down;
    down = -1;
    final dash = len >= dot * 2;
    mistakes.add((len - dot * (dash ? 3 : 1)).abs().round());
    answer.text += dash ? '-' : '.';
    unawaited(sound([]));
    draw();
  }

  void evaluate() {
    if (note.isNotEmpty) return;
    lift();
    if (answer.text.trim().isEmpty) return;
    final goal = send ? dots : target;
    final text = answer.text.trim().toUpperCase();
    final yes = text == goal;
    note = yes ? 'Correct' : '$text → $goal';
    if (mistakes.isNotEmpty) {
      note +=
          ' · Timing off by ${mistakes.reduce((a, b) => a + b) ~/ mistakes.length} ms on average';
    }
    room.record(
      'Morse',
      quiz ? 'Koch quiz' : '$mode · ${retrying ? "Review" : group}',
      yes ? 1 : 0,
      1,
      quiz ? quizLevel : level,
      ms - start,
      note,
      signal: target,
    );
    draw();
  }

  Widget control(
    String label,
    int value,
    int min,
    int max,
    ValueChanged<int> update,
  ) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text('$label  $value'),
      Slider(
        min: min.toDouble(),
        max: max.toDouble(),
        value: value.toDouble(),
        divisions: max - min,
        onChanged: (v) => setState(() => update(v.round())),
      ),
    ],
  );
  Widget station() {
    final secret = (mode == 'Receive' || quiz) && note.isEmpty;
    final transmit = send && note.isEmpty;
    final trace = transmit
        ? answer.text
        : secret
        ? ''
        : dots;
    final inverse = {for (final item in alphabet.entries) item.value: item.key};
    final decoded = answer.text
        .trim()
        .split(' ')
        .map((c) => inverse[c] ?? '·')
        .join();
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 6, 12, 14),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: lamp.withValues(alpha: .26)),
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [caseColor, const Color(0xff0b1015)],
        ),
      ),
      child: Column(
        children: [
          Row(
            children: [
              ValueListenableBuilder<int>(
                valueListenable: light,
                builder: (_, value, _) => Container(
                  height: 9,
                  width: 9,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: value >= 0 ? lamp : Colors.white24,
                    boxShadow: [
                      if (value >= 0) BoxShadow(color: lamp, blurRadius: 9),
                    ],
                  ),
                ),
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  "${send ? 'TX' : 'RX'} · $hz Hz · $wpm WPM",
                  style: TextStyle(
                    color: lamp,
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              IconButton(
                visualDensity: VisualDensity.compact,
                iconSize: 18,
                tooltip: 'Signal theme',
                icon: Icon(Icons.palette_outlined, color: lamp),
                onPressed: () => setState(() => cool = !cool),
              ),
              IconButton(
                visualDensity: VisualDensity.compact,
                tooltip: room.immersive ? 'Exit focus view' : 'Focus view',
                icon: Icon(
                  room.immersive ? Icons.fullscreen_exit : Icons.fullscreen,
                  color: lamp,
                ),
                onPressed: () => room.setImmersive(!room.immersive),
              ),
            ],
          ),
          SizedBox(
            height: 44,
            width: double.infinity,
            child: CustomPaint(
              painter: _SignalScope(
                light,
                lamp,
                MediaQuery.disableAnimationsOf(context),
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            secret ? 'Listen' : target,
            textAlign: TextAlign.center,
            style: heading.copyWith(
              color: const Color(0xfffff8e9),
              fontSize: 34,
              letterSpacing: 1.8,
            ),
          ),
          Text(
            trace.isNotEmpty
                ? trace
                : transmit
                ? 'Hold the key'
                : 'Copy by ear',
            textAlign: TextAlign.center,
            style: TextStyle(
              color: lamp,
              fontSize: trace.isEmpty ? 14 : 23,
              letterSpacing: trace.isEmpty ? 1 : 3,
              fontWeight: FontWeight.w700,
            ),
          ),
          if (transmit && answer.text.trim().isNotEmpty)
            Text(
              "Decoded · $decoded${mistakes.isEmpty ? '' : ' · Last deviation ${mistakes.last} ms'}",
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 13, color: Colors.white70),
            ),
        ],
      ),
    );
  }

  Widget morse() {
    final course = progress;
    final wrong = <String, int>{};
    for (final l in room.log.where(
      (e) => e['topic'] == 'Morse' && e['correct'] == 0,
    )) {
      final mistake = (l['review'] as String).split(' · ').first;
      wrong[mistake] = (wrong[mistake] ?? 0) + 1;
    }
    final common = wrong.keys.toList()
      ..sort((a, b) => wrong[b]!.compareTo(wrong[a]!));
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        SegmentedButton<String>(
          showSelectedIcon: false,
          style: SegmentedButton.styleFrom(
            padding: const EdgeInsets.symmetric(horizontal: 6),
          ),
          segments: [
            for (final m in ['Listen', 'Send', 'Receive', 'Quiz'])
              ButtonSegment(
                value: m,
                label: FittedBox(fit: BoxFit.scaleDown, child: Text(m)),
              ),
          ],
          selected: {mode},
          onSelectionChanged: (s) {
            mode = s.first;
            signal();
          },
        ),
        gap(),
        ExpansionTile(
          title: const Text('Morse keyboard'),
          leading: const Icon(Icons.keyboard_outlined),
          children: [
            Wrap(
              alignment: WrapAlignment.center,
              spacing: 5,
              runSpacing: 5,
              children: [
                for (final c in 'QWERTYUIOPASDFGHJKLZXCVBNM1234567890'.split(
                  '',
                ))
                  if (alphabet[c] != null)
                    Container(
                      width: 45,
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      decoration: BoxDecoration(
                        color: amber.withValues(alpha: .09),
                        borderRadius: BorderRadius.circular(8),
                      ),
                      child: Column(
                        children: [
                          Text(
                            c,
                            style: const TextStyle(fontWeight: FontWeight.bold),
                          ),
                          Text(
                            alphabet[c],
                            style: TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                              color: amber,
                            ),
                          ),
                        ],
                      ),
                    ),
              ],
            ),
            gap(),
          ],
        ),
        section(
          quiz
              ? 'Koch quiz · Level $quizLevel'
              : retrying
              ? 'Review · $mode'
              : group,
          [
            station(),
            Wrap(
              alignment: WrapAlignment.center,
              children: [
                TextButton.icon(
                  icon: const Icon(Icons.volume_up),
                  label: const Text('Replay'),
                  onPressed: play,
                ),
                if (!quiz)
                  TextButton(
                    onPressed: () => signal(),
                    child: const Text('New signal'),
                  ),
              ],
            ),
            if (send) ...[
              Focus(
                focusNode: focus,
                onKeyEvent: (_, e) {
                  if (e.logicalKey != LogicalKeyboardKey.space) {
                    return KeyEventResult.ignored;
                  }
                  if (e is KeyDownEvent) press();
                  if (e is KeyUpEvent) lift();
                  return KeyEventResult.handled;
                },
                onFocusChange: (v) {
                  if (!v) lift();
                },
                child: Listener(
                  onPointerDown: (_) {
                    focus.requestFocus();
                    press();
                  },
                  onPointerUp: (_) => lift(),
                  onPointerCancel: (_) => lift(),
                  child: AnimatedContainer(
                    duration: MediaQuery.disableAnimationsOf(context)
                        ? Duration.zero
                        : const Duration(milliseconds: 55),
                    height: 92,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        colors: [caseColor, const Color(0xff11181e)],
                      ),
                      borderRadius: BorderRadius.circular(18),
                      border: Border(
                        bottom: BorderSide(
                          color: down < 0 ? Colors.black54 : lamp,
                          width: down < 0 ? 6 : 1,
                        ),
                      ),
                    ),
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Container(
                          width: 42,
                          height: 42,
                          decoration: BoxDecoration(
                            gradient: down >= 0
                                ? null
                                : const RadialGradient(
                                    center: Alignment(-.28, -.5),
                                    radius: .8,
                                    colors: [
                                      Color(0xff656465),
                                      Color(0xff2e3232),
                                      Color(0xff14191a),
                                    ],
                                  ),
                            color: down >= 0 ? lamp : null,
                            shape: BoxShape.circle,
                            border: Border.all(color: Colors.white38, width: 2),
                            boxShadow: [
                              BoxShadow(
                                color: lamp,
                                offset: Offset(0, down < 0 ? 4 : 0),
                                blurRadius: down < 0 ? 0 : 12,
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(width: 14),
                        Flexible(
                          child: Text(
                            windowsClient
                                ? 'Hold to key · Space'
                                : 'Hold to key',
                            style: labelStyle.copyWith(color: lamp),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              Wrap(
                children: [
                  for (final s in ['.', '-', ' '])
                    TextButton(
                      onPressed: note == ''
                          ? () {
                              up = -1;
                              if (down >= 0) {
                                return;
                              }
                              answer.text += s;
                              if (s != ' ') {
                                broadcast([
                                  (
                                    start: 0,
                                    hz: hz,
                                    ms: (dot * (s == '-' ? 3 : 1)).round(),
                                  ),
                                ]);
                              }
                              draw();
                            }
                          : null,
                      child: Text(
                        s == '.'
                            ? 'Dot'
                            : s == '-'
                            ? 'Dash'
                            : 'Gap',
                      ),
                    ),
                  TextButton(
                    onPressed: () {
                      answer.clear();
                      up = -1;
                      mistakes = [];
                      draw();
                    },
                    child: const Text('Clear'),
                  ),
                ],
              ),
            ],
            if (mode != 'Listen') ...[
              TextField(
                controller: answer,
                maxLength: quiz ? 1 : 90,
                readOnly: send,
                enabled: note == '',
                autocorrect: false,
                decoration: InputDecoration(
                  labelText: send ? 'Dots and dashes' : 'Received text',
                ),
                onSubmitted: (_) => evaluate(),
              ),
              if (note != '') Text(note),
              actionButton(
                note == '' ? 'Check' : 'Next',
                Icons.arrow_forward,
                note == '' ? evaluate : nextSignal,
              ),
            ],
          ],
        ),
        section('Koch course · ${course.level} / ${course.maxLevel}', [
          Wrap(
            alignment: WrapAlignment.spaceBetween,
            spacing: 12,
            children: [
              Text(
                course.complete
                    ? 'Final level passed'
                    : '${course.correct} / ${course.total} correct',
                style: heading,
              ),
              Text('${course.today} today', style: muted),
            ],
          ),
          gap(10),
          Row(
            children: [
              for (final result in course.outcomes)
                Expanded(
                  child: Container(
                    margin: const EdgeInsets.symmetric(horizontal: 2),
                    height: 6,
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(6),
                      color: result == null
                          ? mint.withValues(alpha: .13)
                          : result
                          ? mint
                          : coral,
                    ),
                  ),
                ),
            ],
          ),
          gap(),
          Text(
            'Get 9 of your latest 10 right, including the newest symbol, to advance. Free practice keeps your quiz score.',
            style: muted,
          ),
          if (!quiz || course.missed.isNotEmpty)
            Wrap(
              spacing: 8,
              children: [
                if (!quiz)
                  TextButton.icon(
                    icon: const Icon(Icons.play_arrow),
                    onPressed: () {
                      mode = 'Quiz';
                      signal();
                    },
                    label: Text(
                      course.total == 0 ? 'Start quiz' : 'Continue quiz',
                    ),
                  ),
                if (course.missed.isNotEmpty)
                  TextButton.icon(
                    icon: const Icon(Icons.replay),
                    onPressed: retryMissed,
                    label: Text('Practice misses (${course.missed.length})'),
                  ),
              ],
            ),
        ]),
        ExpansionTile(
          title: const Text('Signal settings'),
          children: [
            if (!quiz)
              pick(
                {'group': group},
                'group',
                'Set',
                options([
                  'Koch',
                  'Letters',
                  'Digits',
                  'Punctuation',
                  'Words',
                  'Callsigns',
                ]),
                (v) {
                  group = v;
                  signal();
                },
              ),
            if (!quiz)
              control(
                'Practice level',
                practiceLevel ?? course.level,
                1,
                course.maxLevel,
                (v) {
                  practiceLevel = v;
                  level = v;
                },
              ),
            control('Character speed · WPM', wpm, 6, 40, (v) {
              wpm = v;
              gapSpeed = math.min(gapSpeed, v);
            }),
            control(
              'Effective speed · WPM',
              gapSpeed,
              5,
              wpm,
              (v) => gapSpeed = v,
            ),
            control('Pitch · Hz', hz, 330, 900, (v) => hz = v),
            control('Volume', volume, 0, 100, (v) => volume = v),
            SwitchListTile(
              value: vibration,
              title: const Text('Key vibration'),
              onChanged: (v) => setState(() => vibration = v),
            ),
          ],
        ),
        ExpansionTile(
          title: const Text('Reference'),
          children: [
            Wrap(
              spacing: 5,
              children: [
                for (final s in (quiz ? course.symbols : letters).split(''))
                  ActionChip(
                    onPressed: quiz ? null : () => signal(s),
                    label: Text('$s  ${alphabet[s]}'),
                  ),
              ],
            ),
          ],
        ),
        if (common.isNotEmpty)
          ExpansionTile(
            title: const Text('Common confusions'),
            children: [
              for (final m in common.take(6))
                ListTile(title: Text('$m · ${wrong[m]}')),
            ],
          ),
      ],
    );
  }

  void trial() {
    final places = [
      'Gate',
      'Hall',
      'Desk',
      'Tower',
      'Pier',
      'Station',
      'Garden',
      'Kitchen',
      'Lounge',
      'Park',
      'Studio',
      'Street',
    ]..shuffle(rng);
    final items = [
      'leaf',
      'lamp',
      'cap',
      'vase',
      'kite',
      'bell',
      'pear',
      'cake',
      'wheel',
      'boat',
      'ring',
      'ball',
    ]..shuffle(rng);
    final n = 2 + level,
        a = 2 + rng.nextInt(level * 10),
        b = 2 + rng.nextInt(level * 5),
        c = 2 + rng.nextInt(5);
    prior = level;
    show = '';
    delay = 0;
    tones = [];
    switch (idx) {
      case 11:
        final sequence = List.generate(n, (_) => rng.nextInt(10));
        target = reverseDigits(sequence);
        show = sequence.join('   ');
        delay = 510 * n;
        prompt = 'Enter the digits backwards';
      case 0:
        final digits = List.generate(n, (_) => rng.nextInt(10));
        target = digits.join();
        show = digits.join('   ');
        delay = 470 * n;
        prompt = 'Repeat the digits';
      case 1:
        final list = (List.generate(
          16,
          (i) => i + 1,
        )..shuffle(rng)).take(n).toList()..sort();
        show = target = list.join(' ');
        delay = 1000 + n * 255;
        prompt = 'Select the lit squares';
      case 2:
        show = 'Wait for green';
        target = 'go';
        prompt = 'Tap now';
      case 3:
        final sequence = List.generate(
          math.min(level, 4) + 4,
          (i) => a + i * c + (level > 3 ? i * i : 0),
        );
        target = sequence.removeLast().toString();
        prompt = '${sequence.join(" · ")} · ?';
      case 4:
        target = ((level > 2 ? a * c : a) + b).toString();
        prompt = level > 2 ? '$a × $c + $b' : '$a + $b';
      case 5:
        final clues = List.generate(
          math.min(n, 6) - 1,
          (i) => '${places[i]} before ${places[i + 1]}',
        );
        final yes = rng.nextBool();
        target = yes ? 'yes' : 'no';
        prompt =
            '${(level > 2 ? clues.reversed : clues).join(" · ")}. Is ${places[yes ? 0 : 2]} before ${places[yes ? 2 : 0]}?';
      case 6:
        final count = 8 + rng.nextInt(math.min(120, 20 + level * 12));
        target = count.toString();
        show = '•' * count;
        delay = 2000 - level * 100;
        prompt = 'How many dots?';
      case 7:
        final name = random(['Maya', 'Lina', 'Ali', 'Yara']),
            i = rng.nextInt(3);
        target = [name, items.first, places.first][i];
        prompt = [
          'Who arrived?',
          'What did they carry?',
          'Where did they wait?',
        ][i];
        show =
            '$name arrived with a ${items.first} at sunset and waited near the ${places.first.toLowerCase()} for a friend.';
        delay = 17 * 60000 ~/ (140 + level * 30);
      case 8:
        final notes = List.generate(n, (_) => rng.nextInt(3) + 1);
        tones = [
          for (final e in notes.indexed)
            (hz: [0, 330, 495, 740][e.$2], start: e.$1 * 580, ms: 340),
        ];
        target = notes.join();
        show = 'Listen';
        delay = n * 580 + 300;
        prompt = 'Enter the tone sequence';
      case 9:
        final count = rng.nextInt(n) + 1;
        final stars = List.generate(n + 3, (i) => i < count ? '★' : '●')
          ..shuffle(rng);
        show = '$a   ${stars.join(" ")}   $b';
        prompt = 'Stars and sum';
        target = '$count ${a + b}';
        delay = 4000 - level * 200;
      default:
        final i = rng.nextInt(n);
        show = List.generate(n, (i) => '${places[i]} · ${items[i]}').join('\n');
        target = items[i];
        prompt = 'What was in the ${places[i]}?';
        delay = n * 1500;
    }
    begin();
  }

  void begin() {
    if (idx == 2) {
      delay = 1300 + rng.nextInt(2500);
    }
    level = prior;
    answer.clear();
    lit = [];
    note = '';
    live = true;
    paused = false;
    view = delay > 0;
    start = ms;
    if (tones.isNotEmpty) unawaited(sound(tones));
    pulse?.cancel();
    if (view || timed) {
      pulse = Timer.periodic(const Duration(milliseconds: 32), (_) {
        if (!live || paused) return;
        final elapsed = ms - start;
        if (view && elapsed >= delay) {
          start = ms;
          view = false;
          if (!timed) {
            pulse?.cancel();
          }
          if (idx == 2) {
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (mounted && live && !view && !paused) {
                start = ms;
              }
            });
          }
          draw();
        } else if (!view && timed && elapsed >= 12000) {
          finish(timeout: true);
        } else if (!view && timed && elapsed % 1000 < 32) {
          draw();
        }
      });
    }
    draw();
  }

  void end() {
    live = false;
    paused = false;
    clock.start();
    pulse?.cancel();
    unawaited(sound([]));
    draw();
  }

  void finish({bool timeout = false, String? input}) {
    if (!live || paused) return;
    final elapsed = ms - start;
    if (!view && timed && elapsed >= 12000) {
      timeout = true;
    }
    final text = idx == 1
        ? lit.join(' ')
        : idx == 2
        ? 'go'
        : answer.text.toLowerCase().trim().replaceAll(RegExp(r'\s+'), ' ');
    final good =
        !view &&
        !timeout &&
        (idx == 6
            ? ((int.tryParse(text) ?? 0) - int.parse(target)).abs() <=
                  int.parse(target) * .15
            : text == target.toLowerCase());
    note = view
        ? 'Too early'
        : timeout
        ? 'Time expired · $target'
        : good
        ? 'Correct · $elapsed ms'
        : 'Answer · $target';
    end();
    room.record(
      'Lab',
      drill,
      good ? 1 : 0,
      1,
      level,
      elapsed,
      good ? '' : note,
      input: idx == 2 ? input : null,
      timed: timed,
    );
    level = (level + (good ? 1 : -1)).clamp(1, 10);
  }

  void pause() {
    if (!paused) {
      clock.stop();
      paused = true;
      unawaited(sound([]));
    } else {
      clock.start();
      paused = false;
      if (view || idx == 2) begin();
    }
    draw();
  }

  Widget spatial() => GridView.count(
    crossAxisCount: 4,
    shrinkWrap: true,
    physics: const NeverScrollableScrollPhysics(),
    mainAxisSpacing: 5,
    crossAxisSpacing: 5,
    children: [
      for (int i = 1; i <= 16; i++)
        Material(
          color: (view ? target.split(' ').contains('$i') : lit.contains(i))
              ? mint
              : Colors.grey.withValues(alpha: .15),
          child: InkWell(
            onTap: view
                ? null
                : () {
                    if (!lit.remove(i)) lit.add(i);
                    lit.sort();
                    draw();
                  },
            child: Center(child: Text('$i')),
          ),
        ),
    ],
  );
  Widget lab() {
    final history = room.log.where(
      (e) => e['topic'] == 'Lab' && e['drill'] == drill,
    );
    final latest = history.take(10).toList();
    final recent = latest.take(5).where((a) => a['correct'] == 1).length;
    final previous = latest.skip(5).where((a) => a['correct'] == 1).length;
    final groups = idx == 2
        ? reactionGroups(history, timed)
        : <ReactionGroup>[];
    final times = history
        .where(
          (e) =>
              e['correct'] == 1 &&
              (e['timed'] == true) == timed &&
              e['millis'] > 0,
        )
        .map((e) => e['millis'] as int);
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        if (!live)
          pick({'drill': drill}, 'drill', 'Exercise', options(drills), (s) {
            idx = drills.indexOf(s);
            note = '';
            final prev = room.log
                .where((e) => e['drill'] == s && e['topic'] == 'Lab')
                .firstOrNull;
            level = prev == null
                ? 1
                : ((prev['level'] as int) + (prev['correct'] == 1 ? 1 : -1))
                      .clamp(1, 10);
            draw();
          }),
        section('$drill · Level $level', [
          Text(_examples[idx], style: muted),
          gap(),
          if (!live) ...[
            SwitchListTile(
              value: timed,
              onChanged: (v) => setState(() => timed = v),
              title: const Text('12-second answer window'),
            ),
            if (note != '') Text(note, style: heading),
            gap(),
            actionButton('Start round', Icons.play_arrow, trial),
            if (note != '')
              TextButton(onPressed: begin, child: const Text('Try again')),
          ] else ...[
            if (paused)
              const Text('Paused')
            else if (idx == 2)
              Listener(
                onPointerDown: (e) {
                  if (e.buttons != 1) {
                    return;
                  }
                  finish(
                    input: switch (e.kind.name) {
                      'touch' => 'touch',
                      'mouse' => 'mouse',
                      'stylus' || 'invertedStylus' => 'pen',
                      _ => 'other',
                    },
                  );
                },
                child: SizedBox(
                  height: 145,
                  width: double.infinity,
                  child: TextButton(
                    style: TextButton.styleFrom(
                      backgroundColor: view ? Colors.grey : mint,
                      foregroundColor: Colors.black,
                    ),
                    onPressed: () => finish(input: 'keyboard'),
                    child: Text(
                      view ? show : prompt,
                      style: heading.copyWith(color: Colors.black),
                    ),
                  ),
                ),
              )
            else ...[
              if (idx == 1)
                spatial()
              else
                Text(view ? show : prompt, style: heading),
              if (!view) ...[
                if (timed)
                  Text('${12 - (ms - start) ~/ 1000} seconds', style: muted),
                if (idx == 5)
                  Wrap(
                    children: [
                      for (final s in ['yes', 'no'])
                        TextButton(
                          onPressed: () {
                            answer.text = s;
                            finish();
                          },
                          child: Text(s),
                        ),
                    ],
                  )
                else ...[
                  if (idx != 1)
                    TextField(
                      controller: answer,
                      autofocus: true,
                      autocorrect: false,
                      decoration: const InputDecoration(labelText: 'Answer'),
                      onSubmitted: (_) => finish(),
                    ),
                  gap(),
                  actionButton('Check', Icons.check, finish),
                ],
              ],
            ],
            Wrap(
              children: [
                TextButton(
                  onPressed: pause,
                  child: Text(paused ? 'Resume' : 'Pause'),
                ),
                TextButton(onPressed: end, child: const Text('End')),
              ],
            ),
          ],
        ]),
        section('Your practice', [
          Text(
            "${history.length} rounds · ${history.where((e) => e['correct'] == 1).length} correct",
          ),
          if (latest.isNotEmpty) ...[
            gap(),
            ExcludeSemantics(
              child: Row(
                children: [
                  for (final row in latest.reversed)
                    Expanded(
                      child: Container(
                        margin: const EdgeInsets.symmetric(horizontal: 1.5),
                        padding: const EdgeInsets.symmetric(vertical: 6),
                        decoration: BoxDecoration(
                          color:
                              (row['correct'] == 1
                                      ? mint
                                      : muted.color ?? Colors.grey)
                                  .withValues(alpha: .13),
                          borderRadius: BorderRadius.circular(6),
                        ),
                        child: Icon(
                          row['correct'] == 1 ? Icons.check : Icons.close,
                          size: 15,
                          color: row['correct'] == 1 ? mint : muted.color,
                        ),
                      ),
                    ),
                ],
              ),
            ),
            gap(),
            Text(
              'Last ${math.min(5, latest.length)} · $recent correct${latest.length == 10 ? " · Previous 5 · $previous correct" : ""}',
              style: muted,
            ),
          ],
          if (idx == 2) ...[
            gap(),
            Text(
              'Reaction times · ${timed ? "Timed" : "Untimed"}',
              style: labelStyle,
            ),
            if (groups.isEmpty)
              const Text('No correct responses in this sign-in yet.'),
            for (final g in groups) ...[
              gap(),
              Text(
                '${g.input == 'keyboard' ? 'Keyboard or accessibility' : g.input[0].toUpperCase() + g.input.substring(1)} · ${g.count} correct',
              ),
              Text('Best · ${g.best} ms'),
              if (g.recent != null)
                Text(
                  "Median of last 5 · ${g.recent} ms${g.before != null ? ' · Previous 5 · ${g.before} ms' : ''}",
                )
              else
                Text(
                  '${5 - g.count} more correct to show a median',
                  style: muted,
                ),
            ],
            gap(),
            Text(
              'Times include display and input delay. Only correct attempts using the same input and timer setting in this sign-in are compared.',
              style: muted,
            ),
          ] else if (times.isNotEmpty)
            Text(
              'Best correct time · ${times.reduce(math.min)} ms · ${timed ? "Timed" : "Untimed"}',
            ),
          for (final v in history.where((e) => e['correct'] == 0).take(5))
            Text("${v['review']} · Level ${v['level']}"),
        ]),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => Center(
    child: ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 820),
      child: widget.morse ? morse() : lab(),
    ),
  );
}

String reverseDigits(List<int> values) => values.reversed.join();

typedef ReactionGroup = ({
  String input,
  int count,
  int best,
  int? recent,
  int? before,
});
List<ReactionGroup> reactionGroups(Iterable<Json> history, bool timed) {
  final groups = <String, List<int>>{};
  for (final v in history) {
    if (v['topic'] != 'Lab' ||
        v['drill'] != 'Reaction' ||
        v['sameSession'] != true ||
        v['input'] == null ||
        (v['timed'] == true) != timed ||
        v['correct'] != 1 ||
        v['millis'] <= 0) {
      continue;
    }
    groups.putIfAbsent(v['input'], () => []).add(v['millis']);
  }
  int? median(List<int> values, int start) => values.length < start + 5
      ? null
      : (values.sublist(start, start + 5)..sort())[2];
  return [
    for (final item in groups.entries)
      (
        input: item.key,
        count: item.value.length,
        best: item.value.reduce(math.min),
        recent: median(item.value, 0),
        before: median(item.value, 5),
      ),
  ];
}
