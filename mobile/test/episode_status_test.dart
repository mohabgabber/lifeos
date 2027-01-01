import 'package:lifeos/episode_status.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('Episode progress keeps finished and unplayed states distinct', (
    tester,
  ) async {
    Future<void> show(double at, double total, [bool played = false]) =>
        tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: SizedBox(
                width: 135,
                child: EpisodeStatus(
                  position: at,
                  duration: total,
                  played: played,
                  color: Colors.green,
                ),
              ),
            ),
          ),
        );
    await show(0, 300);
    expect(find.byType(LinearProgressIndicator), findsNothing);
    expect(find.text('Played'), findsNothing);
    await show(75, 300);
    expect(find.text('3:45 left'), findsOneWidget);
    expect(
      tester
          .widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator))
          .value,
      .25,
    );
    await show(75, 0);
    expect(find.text('1:15 played'), findsOneWidget);
    await show(0, 300, true);
    expect(find.text('Played'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsNothing);
    await show(300, 300);
    expect(find.text('Played'), findsOneWidget);
  });
}
