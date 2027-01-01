import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

class _MomentsApi extends LedgerApi {
  final calls = <Json>[];
  bool hidden = false;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    calls.add(body);
    if (body['action'] == 'hide') hidden = !hidden;
    const current = '2026-04-14';
    final day = body['day'] == '' ? current : body['day'] as String;
    final metrics = <Json>[
      {
        'source': 'music',
        'key': 'plays',
        'label': 'Songs played',
        'unit': '',
        'days': 1,
        'value': 5,
        'bestValue': 5,
        'bestDay': current,
      },
    ];
    return {
      'day': day,
      'memory': <String, dynamic>{'Attached': true, 'Text': 'A private note'},
      'today': current,
      'year': 2026,
      'sources': <Json>[
        {
          'key': 'music',
          'title': 'Music',
          'included': !hidden,
          'op': 'hide',
          'value': 'music',
        },
      ],
      'events': <Json>[
        if (!hidden)
          {
            'title': 'A quiet afternoon',
            'detail': '2 minutes',
            'app': 'music',
            'source': 'music',
            'at': DateTime.parse('${day}T14:00:00Z').millisecondsSinceEpoch,
          },
      ],
      'monthDays': [current],
      'days': 1,
      'metrics': metrics,
      'months': <Json>[
        {
          'month': '2026-04',
          'dates': [current],
          'days': 1,
          'bestDay': current,
          'metrics': metrics,
        },
      ],
    };
  }
}

void main() {
  Future<_MomentsApi> mount(WidgetTester tester, Size size) async {
    final api = _MomentsApi();
    addTearDown(api.client.close);
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = size;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: LifeProgress(
            api,
            health: false,
            archive: true,
            zone: 'UTC',
            unsent: 0,
            sync: () {},
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(api.calls.first['tab'], 'moments');
    return api;
  }

  testWidgets(
    'Editing notes retains an existing photo until explicitly removed',
    (tester) async {
      final api = await mount(tester, const Size(1280, 960));
      await tester.tap(find.byTooltip('Write memory'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextFormField).at(2), 'Revised note');
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      expect(api.calls.last['text'], 'Revised note');
      expect(api.calls.last.containsKey('attachment'), isFalse);
      expect(api.calls.last.containsKey('removeAttachment'), isFalse);
      await tester.tap(find.byTooltip('Write memory'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Remove attached photo'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      expect(api.calls.last['removeAttachment'], isTrue);
    },
  );

  testWidgets('Mobile Moments chooses the previous day without future dates', (
    tester,
  ) async {
    final api = await mount(tester, const Size(360, 780));
    expect(
      tester
          .widget<IconButton>(
            find.byWidgetPredicate(
              (w) => w is IconButton && w.tooltip == 'Next day',
            ),
          )
          .onPressed,
      isNull,
    );
    await tester.tap(find.byTooltip('Previous day'));
    await tester.pumpAndSettle();
    expect(api.calls.last['day'], '2026-04-13');
    expect(tester.takeException(), isNull);
  });
  testWidgets('Desktop privacy changes refresh the selected timeline', (
    tester,
  ) async {
    final api = await mount(tester, const Size(1360, 960));
    expect(find.text('A quiet afternoon'), findsOneWidget);
    await tester.tap(find.byTooltip('Included sources'));
    await tester.pumpAndSettle();
    await tester.tap(find.byType(FilterChip).first);
    await tester.pumpAndSettle();
    expect(api.calls.last['action'], 'hide');
    expect(find.text('A quiet afternoon'), findsNothing);
    expect(tester.takeException(), isNull);
  });
  testWidgets('Wrapped uses annual data and offers a monthly drill-down', (
    tester,
  ) async {
    final api = await mount(tester, const Size(1360, 960));
    await tester.tap(find.text('Wrapped'));
    await tester.pumpAndSettle();
    expect(api.calls.last['tab'], 'wrapped');
    await tester.tap(find.byIcon(Icons.calendar_month_outlined));
    await tester.pumpAndSettle();
    expect(find.text('Days to revisit'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
