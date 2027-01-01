part of 'main.dart';

const _moodNames = ['Very low', 'Low', 'Neutral', 'Good', 'Great'];
const _journalKinds = [
  'Journal',
  'Gratitude',
  'Reflection',
  'Worry',
  'Morning intention',
  'Evening reflection',
  'Achievement',
];

extension _MindRecords on _FocusAndWellbeingState {
  Widget deleteButton(Json row, {bool nested = false}) => IconButton(
    tooltip: 'Delete entry',
    onPressed: () => run(() => removeRecord(row, nested: nested)),
    icon: const Icon(Icons.delete_outline),
  );
  Future<void> setPin(bool nested) async {
    final choice = OptionalPinFields();
    final name = nested ? 'Journal' : 'Focus and wellbeing', d = <String, dynamic>{};
    bool done = false;
    await privateSheet(
      context,
      '$name PIN',
      (draw) => [
        ...choice.fields(
          d,
          draw,
          enabled: (nested ? subGrant : grant)['pinEnabled'] == true,
        ),
        input(d, 'currentPassword', 'Current password', secret: true),
        input(d, 'code', 'Authenticator or recovery code', optional: true),
      ],
      () async {
        await call('pin', choice.payload(d), nested);
        done = true;
      },
    );
    if (!done || !mounted) return;
    if (nested) {
      if (tab == 'Journal') await openJournal();
    } else {
      if (active) {
        closeJournal();
        timerState = {};
        plan = {};
        history = [];
        records = [];
        timerVersion = 0;
        expanded = false;
        began = 0;
        tab = widget.wellbeing ? 'Mood' : 'Focus';
      }
      await start();
    }
  }

  Future<void> savePrompt([Json? row]) async {
    final stamp = journalRev;
    final d = <String, dynamic>{
      'name': '',
      'text': '',
      if (row != null) ...row['data'] as Json,
    };
    await privateSheet(
      context,
      row == null ? 'New writing prompt' : 'Edit prompt',
      (_) => [
        input(
          d,
          'name',
          'Name',
          optional: true,
          check: (s) => s.length > 60 ? 'Use up to 60 characters.' : null,
        ),
        input(
          d,
          'text',
          'Writing prompt',
          lines: 4,
          check: (s) => s.length > 500 ? 'Use up to 500 characters.' : null,
        ),
        Text(
          'Choose a prompt to write a new entry. Existing entries keep their original question.',
          style: muted,
        ),
        gap(),
      ],
      () async {
        if (!writing || journalRev != stamp) {
          return;
        }
        await saveRecord(
          {...d, 'kind': 'Prompt', 'at': d['at'] ?? nowMs},
          row: row,
          nested: true,
        );
      },
    );
  }

  Iterable<Json> get journalEntries =>
      journal.where((x) => x['kind'] != 'Prompt');
  Iterable<Json> get prompts => journal.where((x) => x['kind'] == 'Prompt');

  Widget promptLibrary() => Material(
    color: Colors.transparent,
    child: ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: Text('Writing prompts (${prompts.length})'),
      children: [
        for (final p in prompts)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              p['data']['name'] == '' ? 'Use prompt' : p['data']['name'],
            ),
            subtitle: Text(p['data']['text']),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                IconButton(
                  tooltip: 'Edit prompt',
                  icon: const Icon(Icons.edit_outlined),
                  onPressed: () => run(() => savePrompt(p)),
                ),
                deleteButton(p, nested: true),
              ],
            ),
            onTap: () => run(() => writeEntry(null, p['data']['text'])),
          ),
        TextButton.icon(
          onPressed: () => run(savePrompt),
          icon: const Icon(Icons.add),
          label: const Text('New prompt'),
        ),
      ],
    ),
  );
  Future<void> writeEntry([Json? row, String? prompt]) async {
    final d = <String, dynamic>{
      'kind': 'Journal',
      'prompt': ?prompt,
      'name': '',
      'text': '',
      if (row != null) ...row['data'] as Json,
    };
    if (!writing || voiceDraft != null) return;
    final audio = _VoiceDraft(this, row);
    voiceDraft = audio;
    try {
      await privateSheet(
        context,
        row == null ? 'Write an entry' : 'Edit entry',
        (draw) => [
          if (row == null)
            pick(d, 'kind', 'Type', {
              for (final k in _journalKinds) k: k,
            }, (_) {}),
          if (d['prompt'] != null) ...[
            Text(d['prompt'], style: labelStyle),
            gap(),
          ],
          input(d, 'name', 'Title', optional: true),
          input(
            d,
            'text',
            'Entry',
            lines: 5,
            optional: audio.attached || audio.capturing,
          ),
          ...audio.controls(draw),
        ],
        () async {
          if (!audio.valid) return;
          if (audio.capturing || audio.busy) {
            throw const ApiFailure('Finish the recording before saving.');
          }
          if (!audio.attached && d['text'].toString().trim().isEmpty) {
            throw const ApiFailure('Write a note or add a recording.');
          }
          audio.saving = true;
          audio.interrupt();
          try {
            await saveRecord(
              {...d, 'at': d['at'] ?? nowMs},
              nested: true,
              row: row,
              voice: audio.recording == null
                  ? null
                  : base64Encode(audio.recording!),
              removeVoice: audio.remove && audio.recording == null,
            );
          } finally {
            audio.saving = false;
          }
        },
      );
    } finally {
      audio.interrupt(close: true);
      voiceDraft = null;
    }
  }

  bool matchesJournal(Json row) => [
    row['kind'],
    row['data']['name'],
    row['data']['text'],
    row['data']['prompt'],
  ].any((v) => v is String && v.toLowerCase().contains(journalSearch));

  List<Widget> journalView() => [
    Row(
      children: [
        Expanded(child: Text('Private journal', style: headline)),
        if (subGrant['pinEnabled'] == true)
          IconButton(
            tooltip: 'Lock journal',
            icon: const Icon(Icons.lock_outline),
            onPressed: () {
              closeJournal();
              redraw();
            },
          ),
      ],
    ),
    gap(),
    actionButton('Write', Icons.edit, () => run(writeEntry)),
    gap(),
    promptLibrary(),
    if (journalEntries.isNotEmpty)
      TextField(
        key: ValueKey('journal-search-$journalRev'),
        autocorrect: false,
        enableSuggestions: false,
        decoration: const InputDecoration(
          labelText: 'Search journal',
          prefixIcon: Icon(Icons.search),
        ),
        onChanged: (v) {
          journalSearch = v.trim().toLowerCase();
          redraw();
        },
      ),
    gap(),
    section('Personal reflections', [
      if (journalEntries.isEmpty) empty('Your first entry will appear here.'),
      if (journalEntries.isNotEmpty && !journalEntries.any(matchesJournal))
        empty('No matching entries.'),
      for (final row in journalEntries.where(matchesJournal))
        Material(
          color: Colors.transparent,
          child: ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              (row['data']['name'] ?? '') == ''
                  ? row['kind']
                  : row['data']['name'],
            ),
            subtitle: Text(
              '${row['kind']} · ${_mindDate(row['data']['at'])}${row['data']['voiceSeconds'] == null ? '' : ' · Voice ${row['data']['voiceSeconds']}s'}',
            ),
            trailing: deleteButton(row, nested: true),
            onTap: () => run(() => writeEntry(row)),
          ),
        ),
    ]),
  ];
  Future<void> logMood([Json? row]) async {
    final data = row?['data'];
    final d = <String, dynamic>{
      'mood': data?['mood']?.toString(),
      'stress': data?['stress']?.toString(),
      'sleep': data?['sleep'],
    };
    await privateSheet(
      context,
      'How do you feel?',
      (refresh) => [
        Row(
          children: [
            for (int i = 0; i < 5; i++)
              Expanded(
                child: IconButton(
                  tooltip: _moodNames[i],
                  isSelected: d['mood'] == '${i + 1}',
                  onPressed: () {
                    d['mood'] = '${i + 1}';
                    refresh();
                  },
                  icon: Icon(
                    const [
                      Icons.sentiment_very_dissatisfied,
                      Icons.sentiment_dissatisfied,
                      Icons.sentiment_neutral,
                      Icons.sentiment_satisfied,
                      Icons.sentiment_very_satisfied,
                    ][i],
                    size: 26,
                    color: d['mood'] == '${i + 1}' ? mint : null,
                  ),
                ),
              ),
          ],
        ),
        Center(
          child: Text(
            d['mood'] == null
                ? 'Choose your mood'
                : _moodNames[int.parse(d['mood']) - 1],
            style: labelStyle,
          ),
        ),
        gap(14),
        pick(d, 'stress', 'Stress', const {
          '1': 'Very low',
          '2': 'Low',
          '3': 'Moderate',
          '4': 'High',
          '5': 'Very high',
        }, (_) {}),
        input(d, 'sleep', 'Sleep in hours', numeric: true, optional: true),
      ],
      () async {
        if (d['mood'] == null || d['stress'] == null) {
          throw const ApiFailure('Select your mood and stress level.');
        }
        await saveRecord({
          'kind': 'Mood',
          'at': data?['at'] ?? nowMs,
          'mood': number(d['mood']).round(),
          'stress': number(d['stress']).round(),
          if ((d['sleep'] ?? '') != '') 'sleep': number(d['sleep']),
        }, row: row);
      },
    );
  }

  List<Widget> moodView() {
    final moods = records.where((r) => r['kind'] == 'Mood');
    final today = DateTime.now();
    final key = metric.toLowerCase();
    final chart = <Widget>[];
    for (int i = 6; i >= 0; i--) {
      final date = DateTime(today.year, today.month, today.day - i);
      final vals = moods
          .map((r) => r['data'])
          .where(
            (e) =>
                e[key] != null &&
                day(DateTime.fromMillisecondsSinceEpoch(e['at'])) == day(date),
          )
          .map((e) => number(e[key]))
          .toList();
      final avg = vals.isEmpty
          ? null
          : vals.reduce((a, b) => a + b) / vals.length;
      chart.add(
        Expanded(
          child: Column(
            mainAxisAlignment: MainAxisAlignment.end,
            children: [
              FittedBox(
                child: Text(avg == null ? '—' : format(avg), style: labelStyle),
              ),
              gap(6),
              Container(
                width: 18,
                height: avg == null
                    ? 3.0
                    : math.max(5.0, avg / (key == 'sleep' ? 24 : 5) * 130),
                decoration: BoxDecoration(
                  color: avg == null ? edge : blue,
                  borderRadius: BorderRadius.circular(5),
                ),
              ),
              gap(8),
              Text(DateFormat('dd').format(date), style: muted),
            ],
          ),
        ),
      );
    }
    return [
      actionButton('Log check-in', Icons.add, () => run(logMood)),
      gap(),
      section('Last seven days', [
        Wrap(
          spacing: 5,
          children: [
            for (final v in ['Mood', 'Stress', 'Sleep'])
              ChoiceChip(
                label: Text(v),
                selected: metric == v,
                onSelected: (_) {
                  metric = v;
                  redraw();
                },
              ),
          ],
        ),
        SizedBox(height: 186, child: Row(children: chart)),
        gap(),
        Text(
          'Daily average ${key == 'sleep' ? 'in hours' : 'on a 1–5 scale'}. A dash means no entry.',
          style: muted,
        ),
      ]),
      _MoodCalendar(moods, widget.reflections),
      ExpansionTile(
        title: const Text('Check-ins'),
        children: [
          if (moods.isEmpty) empty('No check-ins yet.'),
          for (final r in moods)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${_moodNames[r['data']['mood'] - 1]} · Stress ${r['data']['stress']}/5',
              ),
              subtitle: Text(
                '${_mindDate(r['data']['at'])}${r['data']['sleep'] == null ? '' : ' · ${r['data']['sleep']} h sleep'}',
              ),
              trailing: deleteButton(r),
              onTap: () => run(() => logMood(r)),
            ),
        ],
      ),
    ];
  }
}
