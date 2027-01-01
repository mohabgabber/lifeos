import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/learning.dart';
import 'package:lifeos/hobbies.dart';
import 'package:lifeos/toolbox.dart';
import 'package:lifeos/career_audit_engine.dart';
import 'package:lifeos/careers.dart' show careerChartValues;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Chart retargeting starts on the last visible sample and settles immediately for different axes', () {
    final halfway = careerChartValues([0, 4], [10, 0], .5);
    expect(halfway, [5, 2]);
    expect(careerChartValues(halfway, [3, 4], 0), halfway);
    expect(careerChartValues(halfway, [3, 4], 1), [3, 4]);
    expect(careerChartValues(halfway, [7], .1), [7]);
  });
  test('Reader reflow selects the nearest remaining paragraph with a stable tie break', () {
    expect(nearestReadingParagraph([4, 7, 6], 6), 6);
    expect(nearestReadingParagraph([4, 7, 6], 5), 4);
    expect(nearestReadingParagraph([4, 7, 6], 15), 7);
    expect(nearestReadingParagraph([], 3), isNull);
  });
  test(
    'Image groups read pixel headers only and scan review includes edge gaps',
    () {
      final head = [0xff, 0xd8, 0xff, 0xc0, 0, 8, 8, 1, 5, 2, 3, 1];
      expect(toolboxPixelSize(head), (width: 515, height: 261));
      expect(toolboxPixelSize(head.sublist(0, 10)), isNull);
      final warnings = toolboxScanWarnings([
        'page3.png',
        'page2.png',
        'page2.png',
      ], expected: 4).join(' ');
      expect(warnings, contains('1, 4'));
      expect(warnings, contains('Repeated'));
      expect(warnings, contains('out of order'));
    },
  );
  test(
    'Guessed answers offer another numerical problem or authored practice',
    () {
      final card = {
        'source': {'id': 'a', 'front': 'X', 'lesson': 's'},
        'front': 'X',
        'back': 'Y',
      };
      final lesson = {'id': 's', 'title': 'Sampling'};
      final first = academyRecheck(card, lesson, [], 1);
      expect(first.number, isNotNull);
      expect(first.number, isNot(academyRecheck(card, lesson, [], 2).number));
      final other = academyRecheck(
        card,
        {'id': 's', 'title': 'Definitions'},
        [
          {
            'id': 'b',
            'front': 'Use {{value}}',
            'back': 'because',
            'lesson': 's',
          },
        ],
        0,
      );
      expect(other.question, 'Use […]');
      expect(other.answer, 'value · because');
      expect(
        academyRecheck(card, null, [], 0).question,
        isNot(academyRecheck(card, null, [], 1).question),
      );
    },
  );
  test(
    'Work Lab credits each diagnosed cause and isolates unrelated faults',
    () {
      const deal = AcquisitionAudit(7, 0);
      final edits = {'FINANCE!B2': '120'};
      expect(deal.repairedInIsolation(edits, 'FINANCE!B2'), isTrue);
      expect(deal.repairedInIsolation(edits, 'FINANCE!B3'), isFalse);
      final award = auditRootCredit({
        for (final key in deal.causes.keys)
          key: (
            diagnosed: true,
            cited: true,
            repaired: deal.repairedInIsolation(edits, key),
          ),
      });
      expect(award['earned'], 5);
      expect(award['possible'], 6);
      expect(deal.repaired(edits, 'SUMMARY!B5'), isFalse);
    },
  );
  TestWidgetsFlutterBinding.ensureInitialized();
  test('Materiality checks distinguish signed gaps, count days and respect missing evidence', () {
    bool gap(String s) =>
        auditMateriality(s, 1.125, quant: false, missing: false);
    expect(gap('1.13'), isTrue);
    expect(gap('-1.13'), isFalse);
    expect(gap('NaN'), isFalse);
    expect(auditMateriality('2.001', 2, quant: true, missing: false), isFalse);
    expect(auditMateriality('N/A', null, quant: false, missing: true), isTrue);
  });
  test('Generated diagrams use the same calculations as guided practice', () {
    expect(academyModel('Simple linear regression'), 'regression');
    expect(
      const AcademyExperiment('regression', 8).slope,
      closeTo(1.6, .00001),
    );
    expect(const AcademyExperiment('sampling', 8).result, 4);
    for (final n in [0, 8, 15, 30]) {
      final experiment = AcademyExperiment('binomial', n);
      expect(
        experiment.points.fold<double>(0, (s, p) => s + p.y),
        closeTo(100, .0001),
      );
    }
  });
  test(
    'Expanded review traces preserve direct links and evaluate in order',
    () {
      final model = AuditWorkbook(const AcquisitionAudit(0, 0).benchmark);
      final steps = model.calculation('SUMMARY!B5');
      expect(steps.last.result, 10);
      expect(steps.where((row) => row.cell == 'SUMMARY!B3').last.result, 400);
      expect(
        model.trace('SUMMARY!B5', []),
        isNot(contains(('FINANCE!B2', 'SUMMARY!B3'))),
      );
      expect(
        model.trace('SUMMARY!B5', ['SUMMARY!B3']),
        contains(('FINANCE!B2', 'SUMMARY!B3')),
      );
      expect(
        () => AuditWorkbook({'S!A1': '=A1'}).calculation('S!A1'),
        throwsFormatException,
      );
    },
  );
  test(
    'Local Toolbox copies preserve the original and handle collisions',
    () async {
      final folder = await Directory.systemTemp.createTemp('toolbox-copy-');
      addTearDown(() => folder.delete(recursive: true));
      final first = await toolboxWriteCopy(
        folder,
        'scan.pdf',
        Uint8List.fromList([1, 2, 3]),
      );
      final second = await toolboxWriteCopy(
        folder,
        'scan.pdf',
        Uint8List.fromList([4, 5]),
      );
      expect(first.path, isNot(second.path));
      expect(await first.readAsBytes(), [1, 2, 3]);
      expect(await second.readAsBytes(), [4, 5]);
    },
  );
  test('Toolbox validates before upload and keeps scan order', () {
    expect(toolboxProbe('jpg', [255, 216, 255]), isEmpty);
    expect(toolboxProbe('pdf', [255, 216, 255]), isNotEmpty);
    expect(
      toolboxMissingScans(['image-1.jpeg', 'image-3.jpeg', 'image-4.jpeg']),
      [2],
    );
    expect(toolboxMissingScans(['a1.jpg', 'a2000000000.jpg']), hasLength(10));
    final recipe = toolboxScanRecipe();
    final steps = recipe['steps'] as List<Json>;
    expect(steps.map((s) => s['op']), [
      'orient',
      'clean',
      'ocr',
      'merge',
      'size_limit',
    ]);
    expect(steps[2]['args']['lang'], 'eng+ara');
    expect(steps[4]['args']['unit'], 'MB');
  });
  test(
    'Optional puzzle archive validates every graph and rejects changed bytes',
    () async {
      final bytes = await File('../backend/campaigns/field-notes-v1.json')
          .readAsBytes();
      final extended = decodeFieldNotes(bytes);
      for (final p in originalCampaigns) {
        expect(extended[p.id]!.valid, isTrue);
        expect(extended[p.id]!.scenes.length, p.scenes.length + 1);
      }
      bytes[0] ^= 1;
      expect(() => decodeFieldNotes(bytes), throwsA(isA<ApiFailure>()));
    },
  );
  test('All five campaigns have reachable choices, two endings and reversible retries', () {
    expect(originalCampaigns.map((p) => p.id).toSet(), hasLength(5));
    for (final p in originalCampaigns) {
      expect(p.valid, isTrue);
      for (final branch in [0, 1]) {
        final trail = p.chapterList(branch, true);
        expect(trail.length, p.scenes.length + 5);
        final spent = p.resources(trail.map((s) => s.id));
        if (p.id == 'gallery') {
          expect(spent['Stage seconds'], 0);
        }
        if (p.id == 'orbit') {
          expect(spent['Oxygen hours'], branch == 0 ? 2 : 18);
        }
        final journal = <Json>[];
        for (final s in trail) {
          final isCommon = p.chapterList(null, true).contains(s);
          final state = <String, dynamic>{
            'scene': s.id,
            'expanded': true,
            'journal': journal,
            if (!isCommon) 'route': branch,
            'answers': s.key,
          };
          expect(p.canResume(state), isTrue);
          expect(
            p.canResume({
              ...state,
              'answers': [s.tiles.length],
            }),
            isFalse,
          );
          expect(s.solve(s.key), isTrue);
          journal.add({
            'id': s.id,
            'attempts': 1,
            'reason': s.reason,
            'source': s.story,
            'clue': s.clue,
          });
        }
        expect(
          p.canResume({
            'scene': 'end',
            'expanded': true,
            'route': branch,
            'journal': journal,
          }),
          isTrue,
        );
        expect(
          p.canResume({
            'scene': 'end',
            'expanded': true,
            'route': 42,
            'journal': journal,
          }),
          isFalse,
        );
      }
      final solved = <String>[];
      for (final s in p.scenes) {
        expect(s.solve([]), isFalse);
        expect(s.solve(s.key), isTrue);
        solved.add(s.id);
      }
      for (final (i, r) in p.routes.indexed) {
        expect(r.solve(r.key), isTrue);
        expect(p.ends[i], isNotEmpty);
        expect(solved, hasLength(p.scenes.length));
      }
    }
  });
  test('Session length adapts without creating unavailable steps', () {
    final c = <String, dynamic>{
      'total': 4,
      'cards': 2,
      'questions': 1,
      'reviews': 2,
    };
    expect(academySequence(c, 5), ['Recall', 'Read']);
    expect(academySequence({...c, 'deadline': 4}, 5), ['Check', 'Recall']);
    expect(academySequence(c, 30), ['Recall', 'Read', 'Apply', 'Check']);
    expect(
      academySequence({...c, 'reviews': 0, 'total': 0, 'questions': 0}, 45),
      ['Recall'],
    );
  });
  test(
    'Retirement only clears exact dedicated account keys across launches',
    () async {
      final old = "academy-wiki-${'a'.padLeft(64, 'a')}";
      FlutterSecureStorage.setMockInitialValues({
        old: '[{}]',
        'academy-wiki-example': 'safe',
        'shelf.saved': 'safe',
        'academy.offline.course': 'safe',
      });
      await clearRetiredAcademyArticles();
      await clearRetiredAcademyArticles();
      final remaining = await LedgerApi.storage.readAll();
      expect(remaining.containsKey(old), isFalse);
      for (final key in [
        'academy-wiki-example',
        'shelf.saved',
        'academy.offline.course',
      ]) {
        expect(remaining[key], 'safe');
      }
    },
  );
  test(
    'Acquisition bridge accepts alternative repairs and rejects hardcoding',
    () {
      const fixture = AcquisitionAudit(0, 0);
      expect(AuditWorkbook(fixture.original).value('SUMMARY!B5'), 13);
      expect(AuditWorkbook(fixture.benchmark).value('SUMMARY!B5'), 10);
      const alternate = {
        'SUMMARY!B3': '=FINANCE!B3+B2-(FINANCE!B5+FINANCE!B2)',
      };
      expect(fixture.repaired(alternate, 'SUMMARY!B5'), isTrue);
      expect(fixture.repaired({'SUMMARY!B3': '400'}, 'SUMMARY!B5'), isFalse);
      expect(
        AuditWorkbook(const AcquisitionAudit(0, 1).benchmark)
            .value('SUMMARY!B5'),
        9.6,
      );
      expect(
        AuditWorkbook(const AcquisitionAudit(0, 2).benchmark)
            .value('SUMMARY!B5'),
        8.6,
      );
      expect(
        AuditWorkbook(const AcquisitionAudit(7, 0).original)
            .value('SUMMARY!B5'),
        10,
      );
      expect(const AcquisitionAudit(7, 0).causes, hasLength(2));
      expect(const AcquisitionAudit(2, 0).clean, isTrue);
      expect(const AcquisitionAudit(3, 0).missing, isTrue);
    },
  );
  test('A cited temporary growth view has bounds and does not excuse formula errors', () {
    const deal = AcquisitionAudit(2, 0);
    const edits = {'RATES!B4': '.07'};
    expect(
      deal.validGrowth(
        edits,
        'Higher replenishment volumes support temporary faster growth',
        true,
      ),
      isTrue,
    );
    expect(
      deal.validGrowth(
        {'RATES!B4': '.11'},
        'Higher replenishment volumes support temporary faster growth',
        true,
      ),
      isFalse,
    );
    expect(deal.repaired(edits, 'FORECAST!B7', alternative: true), isTrue);
    expect(
      AuditWorkbook({'S!A1': '=.07 + .03'}).value('S!A1'),
      closeTo(.10, 1e-9),
    );
    expect(
      () => AuditWorkbook({'S!A1': '=.07.03'}).value('S!A1'),
      throwsFormatException,
    );
    expect(
      deal.repaired(
        {...edits, 'FORECAST!B7': '=B6*1.07'},
        'FORECAST!B7',
        alternative: true,
      ),
      isFalse,
    );
    expect(auditRange('FORECAST!B6', 'FORECAST!B4'), [
      'FORECAST!B4',
      'FORECAST!B5',
      'FORECAST!B6',
    ]);
    expect(auditRange('FORECAST!B6', 'SUMMARY!B2'), ['FORECAST!B6']);
  });
  test('Cross-sheet tracing, relative patterns and unsupported operations', () {
    final model = AuditWorkbook(const AcquisitionAudit(0, 0).benchmark);
    expect(model.dependents('FINANCE!B2'), contains('SUMMARY!B3'));
    expect(model.pattern('FORECAST!B6'), model.pattern('FORECAST!B7'));
    for (final formula in ['=B2', '=RATES!B99', '=EXEC(1)', '=(2+3)/0']) {
      expect(
        () => AuditWorkbook({'SHEET!B2': formula}).value('SHEET!B2'),
        throwsFormatException,
      );
    }
  });
  test('Historical backtests are repeatable, time-bounded and allow isolated fixes', () {
    final sample = (jsonDecode(
      File('../backend/careers_data/ecb.json').readAsStringSync(),
    ) as List).cast<Json>();
    final q = QuantAudit(sample, 4, 0);
    final locked = approvedAllocations({
      'revision': 1,
      'history': [
        {'pass': true, 'revision': 0, 'allocation': .55},
        {'pass': false, 'revision': 0, 'allocation': .9},
      ],
    });
    final run = QuantAudit(
      sample,
      4,
      2,
    ).run(quantFaults.toSet(), allocation: .42, committed: locked);
    expect(portfolioReview(run).map((r) => r['month']), [
      '2024-01',
      '2024-02',
      '2024-03',
    ]);
    final january = q.run(quantFaults.toSet(), allocation: .55);
    expect(run.take(january.length), january);
    final baseline = q.run({});
    final corrected = q.run(quantFaults.toSet());
    expect(baseline.last['date'], '2024-01-31');
    expect(q.run({}), baseline);
    expect(corrected.last['costs'], greaterThan(0));
    expect(baseline.last['costs'], 0);
    expect(q.run({'Execution'}).last['costs'], greaterThan(0));
    expect(
      QuantAudit(sample, 4, 2).run(quantFaults.toSet()).take(corrected.length),
      corrected,
    );
  });
}
