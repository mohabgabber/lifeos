import 'dart:async';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

class _CoachApi extends LedgerApi {
  _CoachApi({this.cloud = true});
  final bool cloud;
  final calls = <Json>[];
  Completer<Json> reply = Completer<Json>();

  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    calls.add({...body, 'path': path});
    return {
      'version': 1,
      'configured': cloud,
      'profile':
          body['profile'] ?? <String, dynamic>{'cloud': cloud ? 'yes' : 'no'},
      'advice': ['Keep a consistent schedule.'],
      'topics': ['sleep'],
      'stats': <String, dynamic>{
        'sleep': <String, dynamic>{
          'weeklyMean': 7.4,
          'observed': 6,
          'baseline': 7,
        },
        'focus': <String, dynamic>{'weeklyMean': 32, 'observed': 5},
        'steps': <String, dynamic>{'observed': 0},
      },
      if (body['op'] == 'ask' || body['op'] == 'brief') ...await reply.future,
    };
  }
}

Widget _screen(
  _CoachApi api, {
  bool health = false,
  String day = '2026-12-21',
}) => MaterialApp(
  home: Scaffold(
    body: ListView(
      children: [
        LifeCoach(
          api,
          [
            {'day': day, 'values': <String, dynamic>{}},
          ],
          health: health,
          details: const [],
        ),
        const SizedBox(height: 700),
      ],
    ),
  ),
);

void main() {
  testWidgets(
    'Daily shows pending, preserves an unanswered question and retries it',
    (t) async {
      final api = _CoachApi();
      await t.pumpWidget(_screen(api));
      await t.pumpAndSettle();
      const q = 'What was my focus average?';
      await t.enterText(find.byType(TextField), q);
      await t.testTextInput.receiveAction(TextInputAction.send);
      await t.pump();
      expect(find.text('Finding your answer…'), findsOneWidget);
      expect(api.calls.last['path'], 'v1/daily/coach');
      expect(api.calls.last['question'], q);
      api.reply.complete({'mode': 'local', 'reason': 'Daily limit reached.'});
      await t.pumpAndSettle();
      expect(find.text('Daily limit reached.'), findsOneWidget);
      expect(t.widget<TextField>(find.byType(TextField)).controller!.text, q);
      api.reply = Completer<Json>();
      await t.tap(find.text('Try again'));
      await t.pump();
      expect(api.calls.last['question'], q);
      api.reply.complete({
        'mode': 'cache',
        'answer': 'You averaged 32 minutes.',
      });
      await t.pumpAndSettle();
      expect(find.text('Saved response'), findsOneWidget);
      expect(find.text('You averaged 32 minutes.'), findsOneWidget);
      expect(find.text(q), findsOneWidget);
      expect(
        t.widget<TextField>(find.byType(TextField)).controller!.text,
        isEmpty,
      );
    },
  );

  testWidgets(
    'Health renders a local briefing and places weekly values side by side',
    (t) async {
      await t.binding.setSurfaceSize(const Size(340, 850));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = _CoachApi(cloud: false);
      await t.pumpWidget(_screen(api, health: true));
      await t.pumpAndSettle();
      expect(find.byType(TextField), findsNothing);
      await t.tap(find.text('Get a briefing'));
      await t.pump();
      expect(api.calls.last['path'], 'v1/health/coach');
      expect(api.calls.last['op'], 'brief');
      api.reply.complete({
        'mode': 'local',
        'answer': 'Sleep averaged 7.4 hours.',
      });
      await t.pumpAndSettle();
      expect(find.text('Local analysis'), findsOneWidget);
      expect(find.text('Sleep averaged 7.4 hours.'), findsOneWidget);
      await t.tap(find.text('Trends and recommendations'));
      await t.pumpAndSettle();
      expect(
        t.getTopLeft(find.text('7.4 h')).dy,
        t.getTopLeft(find.text('32 min')).dy,
      );
      expect(find.text('Steps'), findsNothing);
      expect(find.text('Earlier · 7'), findsOneWidget);
      await t.tap(find.byTooltip('Helped'));
      await t.pumpAndSettle();
      expect(api.calls.last['profile']['response/sleep'], startsWith('Helped'));
      expect(find.text('Sleep averaged 7.4 hours.'), findsOneWidget);
    },
  );

  testWidgets(
    'A response from a previous day cannot overwrite the current day',
    (t) async {
      final api = _CoachApi();
      await t.pumpWidget(_screen(api));
      await t.pumpAndSettle();
      await t.tap(find.text('Get a briefing'));
      await t.pump();
      await t.pumpWidget(_screen(api, day: '2026-12-22'));
      api.reply.complete({'answer': 'Previous day'});
      await t.pumpAndSettle();
      expect(api.calls.last['op'], 'read');
      expect(find.text('Previous day'), findsNothing);
      expect(find.text('Preparing your briefing…'), findsNothing);
    },
  );
}
