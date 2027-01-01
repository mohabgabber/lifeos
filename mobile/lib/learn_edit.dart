part of 'learning.dart';

extension _Editing on _LearningState {
  Future<void> create() async {
    final d = <String, dynamic>{};
    await privateSheet(
      context,
      'Create course',
      (_) => [
        input(d, 'title', 'Course title'),
        input(d, 'section', 'Section', optional: true),
        input(d, 'lesson', 'Lesson title'),
        input(d, 'text', 'Lesson text', lines: 6),
      ],
      () async {
        final x = await call('save', {
          'course': {
            'title': d['title'],
            'lessons': [
              {
                'id': requestKey(),
                'title': d['lesson'],
                'section': d['section'] ?? '',
                'text': d['text'],
              },
            ],
          },
        });
        await load();
        await enter(x['id']);
      },
    );
  }

  Future<void> revise(Json fields) async {
    final x = await call('save', {
      'id': state['id'],
      'version': state['version'],
      'course': {...course, 'questions': [], ...fields},
    });
    await load();
    if (active) await enter(x['id'], keep: true);
  }

  Future<void> menu(String label) async {
    final id = state['id'];
    switch (label) {
      case 'Evidence and mistakes':
        return evidenceSheet();
      case 'Enhancement preview':
        return enhancement();
      case 'Add lesson':
        return editLesson(null);
      case 'Add card':
        return editCard(null);
      case 'Add question':
        return question();
      case 'Course details':
        final d = <String, dynamic>{
          'title': course['title'],
          'summary': course['summary'],
        };
        await privateSheet(
          context,
          label,
          (_) => [
            input(d, 'title', 'Title'),
            input(d, 'summary', 'Summary', optional: true, lines: 4),
          ],
          () => revise(d),
        );
      case 'Delete course':
        if (await confirm(
              context,
              'Delete course?',
              'Remove all revisions, notes, files, reviews and attempts?',
            ) &&
            active) {
          await call('archive', {'id': id, 'version': state['version']});
          state = {};
          clearDownloads();
          await load();
        }
      case 'Revision history':
        final h = await call('history', {'id': id});
        if (mounted) {
          await privateSheet(
            context,
            label,
            (_) => [
              for (final v in rows(h['history']))
                section('Revision ${v['revision']}', [
                  Text(
                    "${v['title']} · ${v['lessons']} lessons · ${v['cards']} cards · ${v['questions']} questions",
                  ),
                  SelectableText(v['checksum'], style: muted),
                ]),
            ],
            null,
          );
        }
      case 'Export review events':
        final data = await call('events', {'id': id});
        if (active) {
          await FilePicker.saveFile(
            fileName: 'reviews.json',
            bytes: utf8.encode(jsonEncode(data)),
          );
        }
      case 'Export text decks':
        final data = {
          'package_id': requestKey(),
          'revision': 1,
          'title': course['title'],
          'cards': [
            for (final c in rows(course['cards']))
              {...c, 'audio': '', 'image': '', 'lesson': ''},
          ],
        };
        await FilePicker.saveFile(
          fileName: 'decks.json',
          bytes: utf8.encode(jsonEncode(data)),
        );
    }
  }

  Map<String, String> lessonOptions(Iterable<Json> list) => {
    '': 'None',
    for (final l in list) l['id']: l['title'],
  };
  Future<void> editLesson(Json? l) async {
    final all = rows(course['lessons']);
    final d = <String, dynamic>{
      'id': requestKey(),
      'section': '',
      'title': '',
      'text': '',
      'file': '',
      ...?l,
    };
    final before = all.takeWhile((v) => v['id'] != d['id']);
    final requiredIds = _strings(d['requires']);
    await privateSheet(
      context,
      'Lesson',
      (refresh) => [
        input(d, 'section', 'Section', optional: true),
        input(d, 'title', 'Title'),
        input(d, 'text', 'Lesson text', lines: 6, optional: d['file'] != ''),
        if (before.isNotEmpty)
          ExpansionTile(
            title: const Text('Prerequisites'),
            children: [
              for (final v in before)
                CheckboxListTile(
                  title: Text(v['title']),
                  value: requiredIds.contains(v['id']),
                  onChanged: (checked) {
                    if (checked == true) {
                      requiredIds.add(v['id']);
                    } else {
                      requiredIds.remove(v['id']);
                    }
                    refresh();
                  },
                ),
            ],
          ),
      ],
      () async {
        d['requires'] = requiredIds;
        await revise({
          'lessons': [
            for (final v in all)
              if (v['id'] == d['id']) d else v,
            if (l == null) d,
          ],
        });
        lesson = d['id'];
      },
    );
  }

  Future<void> editCard(Json? card, {String? answer, String? lessonId}) async {
    final d = <String, dynamic>{
      'id': requestKey(),
      'lesson': lessonId ?? '',
      'back': ?answer,
      'reverse': false,
      'deck': 'Default',
      ...?card,
    };
    d['tags'] = _strings(d['tags']).join(', ');
    await privateSheet(
      context,
      'Flashcard',
      (refresh) => [
        pick(
          d,
          'lesson',
          'Lesson',
          lessonOptions(rows(course['lessons'])),
          (_) => refresh(),
          optional: true,
        ),
        input(d, 'deck', 'Deck'),
        input(
          d,
          'topic',
          'Topic path',
          hint: 'Science / Physics',
          optional: true,
        ),
        input(d, 'tags', 'Tags, comma separated', optional: true),
        input(d, 'front', 'Front', lines: 3),
        input(d, 'back', 'Back', lines: 3, optional: true),
        const Text(
          r'Hide words with {{braces}}. Put equations between $ signs.',
        ),
        SwitchListTile(
          value: d['reverse'],
          title: const Text('Include reverse card'),
          onChanged: (v) {
            d['reverse'] = v;
            refresh();
          },
        ),
      ],
      () async {
        final c = {
          ...d,
          'tags': d['tags']
              .toString()
              .split(',')
              .map((v) => v.trim())
              .where((v) => v != '')
              .toList(),
        };
        await revise({
          'cards': [
            for (final v in rows(course['cards']))
              if (v['id'] == d['id']) c else v,
            if (card == null) c,
          ],
        });
      },
    );
  }

  Future<void> question() async {
    final d = <String, dynamic>{
      'kind': 'single',
      'lesson': '',
      'id': requestKey(),
    };
    List<String> lines(String k) => (d[k] ?? '')
        .toString()
        .split('\n')
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();
    await privateSheet(
      context,
      'Add question',
      (refresh) => [
        pick(
          d,
          'kind',
          'Type',
          options([
            'single',
            'multiple',
            'truefalse',
            'matching',
            'numeric',
            'fill',
            'free',
            'ordering',
            'reasoning',
            'case',
            'chart',
            'python',
            'spreadsheet',
          ]),
          (_) => refresh(),
        ),
        pick(
          d,
          'lesson',
          'Lesson',
          lessonOptions(rows(course['lessons'])),
          (_) => refresh(),
          optional: true,
        ),
        input(d, 'topic', 'Topic', optional: true),
        input(d, 'prompt', 'Question', lines: 3),
        if (['matching', 'chart'].contains(d['kind']))
          input(d, 'left', 'Left column, one per line', lines: 4),
        if ([
          'single',
          'multiple',
          'matching',
          'ordering',
          'chart',
        ].contains(d['kind']))
          input(
            d,
            'options',
            d['kind'] == 'chart'
                ? 'Values, one number per label'
                : 'Options, one per line',
            lines: 4,
          ),
        input(
          d,
          'answers',
          _manualKinds.contains(d['kind'])
              ? 'Marking guide'
              : d['kind'] == 'truefalse'
              ? 'True or False'
              : 'Answers, one per line',
          lines: 3,
        ),
        if (d['kind'] == 'numeric')
          input(d, 'tolerance', 'Tolerance', numeric: true, optional: true),
        input(d, 'explanation', 'Explanation', lines: 3, optional: true),
      ],
      () async {
        final q = {
          ...d,
          'tolerance': double.tryParse("${d['tolerance']}") ?? 0,
          'options': d['kind'] == 'truefalse'
              ? ['True', 'False']
              : lines('options'),
          'left': lines('left'),
          'answers': _manualKinds.contains(d['kind'])
              ? [(d['answers'] ?? '').toString().trim()]
              : lines('answers'),
        };
        await revise({
          'questions': [q],
        });
      },
    );
  }
}
