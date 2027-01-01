import 'package:lifeos/main.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test(
    'replanning keeps the original and deducts only active covered time',
    () {
      final row = <String, dynamic>{'id': 'a', 'start': 0, 'end': 30 * 60000};
      expect(dailyRemainder(row, []), -1);
      expect(
        dailyRemainder(row, [
          {'block': 'a', 'start': 0, 'end': 10 * 60000},
          {'block': 'a', 'start': 8 * 60000, 'end': 15 * 60000},
          {'block': 'a', 'break': true, 'start': 15 * 60000, 'end': 20 * 60000},
          {'block': 'b', 'start': 20 * 60000, 'end': 25 * 60000},
        ]),
        15,
      );
      expect(
        dailyRemainder(row, [
          {'block': 'a', 'start': 0, 'end': 40 * 60000},
        ]),
        0,
      );
    },
  );
  test('Subtract queued spend once and close at reset or lease end', () {
    final g = {
      'id': 'social',
      'remaining': 900000,
      'leaseUntil': 15000,
      'offline': 10000,
      'reset': 14000,
    };
    final rows = [
      {'group': 'social', 'event': '', 'start': 5000, 'end': 8000},
      {'group': 'other', 'event': '', 'start': 1, 'end': 1800},
    ];
    expect(limitSpendable(g, 11000, rows), 7000);
    expect(limitSpendable(g, 14000, rows), 0);
    expect(limitSpendable({...g, 'reset': 18000}, 15000, rows), 0);
  });
  test('Desktop lane scroll only near edges, with a bounded speed', () {
    expect(projectEdgeSpeed(300, 600), 0);
    expect(projectEdgeSpeed(0, 600), -18);
    expect(projectEdgeSpeed(35, 600).abs(), lessThan(18));
    expect(projectEdgeSpeed(605, 600), 18);
    expect(projectEdgeSpeed(35, 600), -projectEdgeSpeed(565, 600));
  });
  test('Typed commitments use the configured phrase or the shared default', () {
    expect(limitCommitment({}), 'I will stop on time');
    expect(
      limitCommitment({'message': '  Return to study  '}),
      'Return to study',
    );
  });
  test('Taskbar commands only open approved actions', () {
    expect(jumpTask(['--quick=1']), 'task');
    expect(jumpTask(['--quick=2']), 'expense');
    for (final args in [
      <String>[],
      ['--quick=9'],
      ['--quick=1', 'argument'],
      ['--startup'],
      ['--quick=00'],
      ['--quick=-1'],
    ]) {
      expect(jumpTask(args), isNull);
    }
  });
  test('A project tag must resolve exactly before scheduling', () {
    final now = DateTime(2028, 2, 28);
    const text = 'Finish valuation model tomorrow at 5pm #WorldQuant !high';
    final target = {'label': 'WorldQuant', 'id': 'example'};
    final result = parseProjectLine(text, now, [target], zone: 'Africa/Cairo');
    expect(result['values'], {
      'title': 'Finish valuation model',
      'due': '2028-02-29',
      'dueTime': '17:00',
      'dueZone': 'Africa/Cairo',
      'priority': 'High',
    });
    expect(result['target'], target);
    expect(parseProjectLine(text, now, [target, target])['problem'], isNotNull);
    expect(parseProjectLine('\\$text', now, [])['values']['title'], text);
    expect(
      parseProjectLine(
        text,
        now,
        [target],
        literal: {'priority'},
      )['values']['title'],
      contains('!high'),
    );
  });
  test(
    'A correction wins and screen evidence fills only the surrounding gap',
    () {
      final result = dailyTimeline(
        [
          {'id': 'desktop', 'rank': 1, 'start': 0, 'end': 9000},
          {'id': 'timer', 'rank': 3, 'start': 1000, 'end': 6000},
          {'id': 'manual', 'rank': 4, 'start': 3000, 'end': 5000},
        ],
        0,
        12000,
      );
      expect(result.map((r) => r['id']), [
        'desktop',
        'timer',
        'manual',
        'timer',
        'desktop',
      ]);
      expect(result.last['end'], 9000);
      expect(dailyGap(result, 0, 11000, 3000), isNull);
      expect(dailyGap(result, 0, 12000, 3000), 9000);
    },
  );
  test('Monthly previews preserve the day after a short month', () {
    expect(
      projectRepeatPreview({
        'repeat': 'Monthly',
        'due': '2028-01-31',
      }, DateTime(2028, 1, 31)),
      ['2028-02-29', '2028-03-31', '2028-04-30'],
    );
  });
  test('Manual selection resolves duplicate authorized names only', () {
    final rows = [
      {'id': 'p1', 'label': 'Project'},
      {'id': 'p2', 'label': 'Project'},
    ];
    final date = DateTime(2026, 2, 1);
    expect(
      parseProjectLine(
        'Task #Project',
        date,
        rows,
        explicitProject: 'p2',
      )['target'],
      rows.last,
    );
    expect(
      parseProjectLine(
        'Task #Project',
        date,
        rows,
        explicitProject: 'unknown',
      )['problem'],
      isNotNull,
    );
  });
  test('Overnight restriction uses the start day and stronger blocks win', () {
    final bands = [
      {
        'days': [7],
        'from': 23 * 60,
        'to': 8 * 60,
        'rule': 'Blocked',
      },
      {
        'days': [1],
        'from': 0,
        'to': 6 * 60,
        'rule': 'Allowed',
      },
    ];
    expect(dailyRuleAt(bands, 1, 3 * 60), 'Blocked');
    expect(dailyRuleAt(bands, 1, 8 * 60), 'Restricted');
    expect(limitSuggestedIcon('social time'), 'Social');
  });
  test('Timed deadlines precede end-of-day deadlines and distant work', () {
    final a = {'due': '2031-06-05', 'priority': 'Urgent'};
    final b = {
      'deadline': DateTime(2031, 6, 5, 12).millisecondsSinceEpoch,
      'priority': 'Normal',
    };
    expect(dailyTaskOrder(b, a), lessThan(0));
    expect(dailyTaskOrder(a, {'priority': 'High'}), lessThan(0));
  });
}
