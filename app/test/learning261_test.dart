import 'dart:convert';
import 'dart:io';

import 'package:lifeos/api.dart';
import 'package:lifeos/career_audit_engine.dart';
import 'package:lifeos/learning.dart';
import 'package:lifeos/lesson_paper.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'session restore rejects stale indexes, invalid input and missing steps',
    () {
      final draft = <String, dynamic>{
        'session': <String, dynamic>{
          'course': 'statistics',
          'lesson': 'l1',
          'index': 1,
          'minutes': 10,
          'steps': ['Read', 'Apply'],
        },
        'drafts': <String, dynamic>{
          'l1': <String, dynamic>{'trial': 13, 'value': 9},
        },
        'pace': 180,
      };
      expect(validAcademySession(draft), isTrue);
      draft['session']['index'] = 2;
      expect(validAcademySession(draft), isFalse);
      draft['session']['index'] = 0;
      draft['drafts']['l1']['value'] = 99;
      expect(validAcademySession(draft), isFalse);
    },
  );
  test('glossary respects authored definitions, code fences and ambiguity', () {
    final glossary = lessonGlossary(
      '**Volume** means the extent of a three-dimensional space.\nMass: quantity of matter.\nMass: an ambiguous phrase.\n~~~\nTest: random text in a code block.\n~~~',
    );
    expect(glossary.keys, ['volume']);
  });
  test(
    '78 historical cases stay bounded, stable across rounds and reproducible',
    () {
      final sample = (jsonDecode(
        File('../backend/careers_data/ecb.json').readAsStringSync(),
      ) as List).cast<Json>();
      for (int year = 2000; year <= 2025; year++) {
        for (int basket = 0; basket < QuantAudit.baskets.length; basket++) {
          final a = QuantAudit(sample, 4, 0, year: year, basket: basket);
          final b = QuantAudit(sample, 4, 2, year: year, basket: basket);
          final before = a.run(quantFaults.toSet());
          final after = b.run(quantFaults.toSet());
          expect(before, isNotEmpty);
          expect(after.take(before.length), before);
          expect(after.last['date'], b.until);
          expect(a.pythonCells({}, 1, {}).first, contains(a.until));
          expect(
            a.pythonCells(quantFaults.toSet(), 1, {}).first,
            contains('lag = 2'),
          );
        }
      }
    },
  );
}
