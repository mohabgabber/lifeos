import 'dart:convert';
import 'dart:io';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final raw = [
    for (final name in ['exercises', 'gym_catalog'])
      File('assets/daily/$name.json').readAsStringSync(),
  ];
  final library = GymCatalog.parse(raw);

  test(
    'Gym catalog retains every saved id and supports distinct tempo routines',
    () {
      final legacy = (jsonDecode(raw.first) as List).cast<Json>();
      expect(
        library.resolve(legacy.map((e) => e['id']).toList()),
        hasLength(legacy.length),
      );
      expect(
        library.movements.map((e) => e['id']).toSet().length,
        library.movements.length,
      );
      final illustrated = library.movements.where(
        (e) => (e['images'] as List).isNotEmpty || e['webp'] != null,
      );
      expect(illustrated.length + library.paced, greaterThanOrEqualTo(2000));
      for (final e in library.movements) {
        expect(e['instructions'], isNotEmpty, reason: e['name']);
        expect(e['requires'], isNotEmpty);
        if (e['webp'] != null) {
          expect(e['webp'], matches(RegExp(r'^media/[a-z0-9-]+\.webp$')));
        }
        if (e['tempo'] == null) continue;
        final paced = library.byId['pace/${e["id"]}']!;
        expect(paced['paced'], isTrue);
        expect(paced['name'], isNot(e['name']));
        expect(
          paced['tempo'],
          isIn(['press', 'pull', 'flex', 'raise', 'squat']),
        );
        expect(paced['level'], isNot('expert'));
        expect(paced['category'], 'strength');
        expect(
          (paced['images'] as List).isNotEmpty || paced['webp'] != null,
          isTrue,
        );
      }
    },
  );

  test('aliases, equipment and movement names support word-order-independent queries', () {
    final aliased = library.movements.firstWhere(
      (e) => (e['aliases'] as List? ?? []).isNotEmpty,
    );
    expect(GymCatalog.matches(aliased, aliased['aliases'][0]), isTrue);
    expect(
      library.movements.where(
        (e) => GymCatalog.matches(e, 'press chest machine'),
      ),
      isNotEmpty,
    );
    expect(
      library.movements.where((e) => GymCatalog.matches(e, 'no_such_exercise')),
      isEmpty,
    );
    final restored = library.resolve([
      'Leg_Press',
      'missing',
      'pace/Leg_Press',
    ]);
    expect(restored.map((e) => e['id']), ['Leg_Press', 'pace/Leg_Press']);
  });

  test('progress is time-bounded and distinguishes timed, assisted and per-hand sets', () {
    final now = DateTime(2026, 12, 29, 12);
    Json entry(int days, List<Json> sets) => <String, dynamic>{
      'entry': <String, dynamic>{
        'type': 'workout',
        'at': now.subtract(Duration(days: days)).toIso8601String(),
        'sets': sets,
      },
    };
    final press = library.byId['Leg_Press']!['name'];
    final stats = GymHistory(
      [
        entry(0, [
          {'exercise': press, 'load': 40, 'reps': 6},
          {'exercise': press, 'load': 88, 'reps': 2, 'warmup': true},
          {'exercise': press, 'load': 120, 'reps': 20, 'timed': true},
          {'exercise': 'Hold (assisted)', 'load': 5, 'reps': 20},
        ]),
        entry(0, [
          {'exercise': 'Curl (per hand)', 'load': 4, 'reps': 10},
        ]),
        entry(7, [
          {'exercise': press, 'load': 30, 'reps': 6},
        ]),
        entry(33, [
          {'exercise': press, 'load': 100, 'reps': 6},
        ]),
      ],
      library,
      now,
    );
    expect(stats.volumes, [0, 0, 180, 320]);
    expect(stats.sessions, [0, 0, 1, 1]);
    expect(stats.records[press], 40);
    expect(stats.groups['quadriceps'], 2);
  });
}
