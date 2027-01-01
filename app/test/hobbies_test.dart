import 'dart:convert';
import 'dart:io';

import 'package:lifeos/hobbies.dart'
    show reactionGroups, reverseDigits, MorseCourse;
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Morse remembers quiz progress and isolates retries by direction', () {
    final order =
        jsonDecode(
              File('assets/hobbies/data.json').readAsStringSync(),
            )['sequence']
            as String;
    final now = DateTime(2026, 12, 16, 8);
    Map<String, dynamic> attempt(
      String signal,
      int correct, {
      String drill = 'Koch quiz',
      int level = 1,
    }) => {
      'topic': 'Morse',
      'signal': signal,
      'level': level,
      'drill': drill,
      'correct': correct,
      'at': now.millisecondsSinceEpoch,
    };
    final first = [
      attempt('K', 0),
      for (int i = 0; i < 9; i++) attempt('M', 1),
    ];
    final restored = MorseCourse([], order, now, first);
    expect(restored.level, 2);
    expect(restored.today, 0);
    expect(restored.missed, isEmpty);
    final late = MorseCourse([attempt('K', 0), ...first], order, now, first);
    expect(late.level, 2);
    expect(late.today, 11);
    final next = MorseCourse(first, order, now);
    expect(next.level, 2);
    expect(next.symbols, 'KMU');
    expect(next.today, 10);
    expect(next.total, 0);
    expect(next.missed.single, (signal: 'K', send: false));
    final reviewed = MorseCourse(
      [
        attempt('K', 1, drill: 'Receive · Review'),
        attempt('K', 0, drill: 'Send · Koch'),
        ...first,
      ],
      order,
      now.add(const Duration(days: 1)),
    );
    expect(reviewed.level, 2);
    expect(reviewed.today, 0);
    expect(reviewed.missed.single, (signal: 'K', send: true));
    final onlyOld = MorseCourse(
      [for (var i = 0; i < 10; i++) attempt('K', 1)],
      order,
      now,
    );
    expect(onlyOld.level, 1);
    expect(onlyOld.pool, ['M']);
    final done = MorseCourse(
      [
        attempt('K', 0),
        for (var i = 0; i < 10; i++) attempt('X', 1, level: 40),
      ],
      order,
      now,
    );
    expect(done.level, 40);
    expect(done.symbols, order);
    expect(done.complete, isTrue);
  });

  test('Working memory keeps leading zeros and reaction timing excludes other sessions', () {
    expect(reverseDigits([4, 1, 8, 0]), '0814');
    final base = <String, dynamic>{
      'topic': 'Lab',
      'drill': 'Reaction',
      'correct': 1,
      'input': 'touch',
      'millis': 110,
      'sameSession': true,
    };
    final groups = reactionGroups([
      for (final n in [301, 405, 300, 901, 302, 507, 506, 502, 504, 505])
        {...base, 'millis': n},
      {...base, 'input': 'mouse'},
      {...base, 'sameSession': false},
      {...base, 'timed': true},
      {...base, 'input': null},
      {...base, 'correct': 0},
      {...base, 'millis': 0},
    ], false);
    expect(groups.length, 2);
    expect(groups.first, (
      input: 'touch',
      count: 10,
      best: 300,
      recent: 302,
      before: 505,
    ));
    expect(groups.last.count, 1);
  });
  test(
    'Games bundles maps, the full code alphabet and cognitive exercises',
    () {
      final data = jsonDecode(
        File('assets/hobbies/data.json').readAsStringSync(),
      );
      expect(
        (data as Map).keys,
        unorderedEquals([
          'morse',
          'sequence',
          'drills',
          'words',
          'atlasPractice',
        ]),
      );
      for (final symbol in (data['sequence'] as String).split('')) {
        expect(data['morse'][symbol], matches(RegExp(r'^[.-]+$')));
      }
      expect(data['drills'], containsAll(['Reaction', 'Working memory']));
      final guide = data['atlasPractice'];
      expect(guide['land'], startsWith('M'));
      expect(guide['sites'], hasLength(greaterThanOrEqualTo(25)));
    },
  );
}
