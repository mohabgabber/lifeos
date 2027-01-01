part of 'main.dart';

const _practiceNames = [
  'Guided',
  'Morning',
  'Evening',
  'Sleep',
  'Mindfulness',
  'Letting go',
  'Silent',
  'Even breathing',
  'Box breathing',
];

extension _WellbeingPractice on _FocusAndWellbeingState {
  int get elapsedPractice =>
      began > 0 ? math.max(0, (nowMs - began) ~/ 1000) : 0;
  int get cueIndex => switch (practice) {
    'Silent' => 0,
    'Morning' ||
    'Evening' ||
    'Sleep' ||
    'Mindfulness' ||
    'Letting go' => math.min(2, elapsedPractice * 3 ~/ (60 * practiceMinutes)),
    'Guided' => math.min(4, elapsedPractice * 5 ~/ (60 * practiceMinutes)),
    'Box breathing' => elapsedPractice ~/ 4 % 4,
    _ => elapsedPractice ~/ 4 % 2,
  };
  String get cue => switch (practice) {
    'Silent' => 'Silent',
    'Morning' ||
    'Evening' ||
    'Sleep' ||
    'Mindfulness' ||
    'Letting go' => _dailyGuides.firstWhere(
      (e) => e.first == practice,
    )[(_arabic ? 5 : 2) + cueIndex],
    'Guided' => [
      'Settle into a comfortable position.',
      'Notice the movement of your breath.',
      'Let your shoulders soften.',
      'When your attention wanders, gently return.',
      'Notice the room around you.',
    ][cueIndex],
    'Box breathing' => [
      'Breathe in',
      'Hold gently',
      'Breathe out',
      'Rest',
    ][cueIndex],
    _ => ['Breathe in', 'Breathe out'][cueIndex],
  };
  void practiceTick() {
    if (elapsedPractice >= practiceMinutes * 60) {
      final stamp = began;
      began = 0;
      notice(context, 'Practice complete');
      unawaited(
        run(
          () => saveRecord({
            'kind': 'Meditation',
            'at': stamp,
            'minutes': practiceMinutes,
            'name': practice,
          }),
        ),
      );
    } else if (prevCue != cueIndex) {
      prevCue = cueIndex;
      if (vibrate && practice != 'Silent') {
        unawaited(HapticFeedback.lightImpact());
      }
    }
  }

  List<Widget> meditationView() {
    final live = began > 0;
    final sessions = records.where((r) => r['kind'] == 'Meditation');
    final moving =
        live &&
        !reduce &&
        !MediaQuery.disableAnimationsOf(context) &&
        practice.contains('breathing');
    return [
      section('Meditation', [
        Center(
          child: SizedBox(
            height: 235,
            child: Center(
              child: AnimatedContainer(
                duration: moving ? const Duration(seconds: 4) : Duration.zero,
                curve: Curves.easeInOut,
                width: moving && (cue == 'Breathe in' || cue == 'Hold gently')
                    ? 205
                    : 156,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: blue.withValues(alpha: .14),
                  border: Border.all(color: blue, width: 2),
                ),
                child: Center(
                  child: Text(
                    _mindClock(
                      math.max(0, practiceMinutes * 60 - elapsedPractice),
                    ),
                    style: TextStyle(
                      color: blue,
                      fontSize: 34,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
        Center(
          child: Text(
            live ? cue : practice,
            style: heading,
            textAlign: TextAlign.center,
          ),
        ),
        gap(),
        if (!live) ...[
          DropdownButtonFormField<String>(
            initialValue: practice,
            decoration: const InputDecoration(labelText: 'Style'),
            items: [
              for (final v in _practiceNames)
                DropdownMenuItem(value: v, child: Text(v)),
            ],
            onChanged: (v) {
              practice = v ?? practice;
              redraw();
            },
          ),
          gap(10),
          Row(
            children: [
              Expanded(
                child: Slider(
                  min: 1,
                  max: 120,
                  divisions: 119,
                  value: practiceMinutes.toDouble(),
                  onChanged: (n) {
                    practiceMinutes = n.round();
                    redraw();
                  },
                ),
              ),
              Text('$practiceMinutes min'),
            ],
          ),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Reduce motion'),
            value: reduce,
            onChanged: (v) {
              reduce = v;
              redraw();
            },
          ),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('Haptics'),
            value: vibrate,
            onChanged: (v) {
              vibrate = v;
              redraw();
            },
          ),
        ],
        actionButton(
          live ? 'End early' : 'Begin',
          live ? Icons.stop : Icons.play_arrow,
          () {
            began = live ? 0 : nowMs;
            prevCue = -1;
            redraw();
          },
        ),
        gap(8),
        Text('Switch sections to end early.', style: muted),
      ]),
      section('Recent practice', [
        if (sessions.isEmpty) empty('No completed sessions yet.'),
        for (final r in sessions.take(12))
          ListTile(
            title: Text("${r['data']['name']} · ${r['data']['minutes']} min"),
            subtitle: Text(_mindDate(r['data']['at'])),
            trailing: deleteButton(r),
          ),
      ]),
    ];
  }
}
