import 'package:lifeos/api.dart';
import 'package:lifeos/pane_cards.dart';
import 'package:lifeos/companion_feed.dart';
import 'package:lifeos/main.dart'
    show DesktopShortcutHint, miniCalculation;
import 'package:flutter/material.dart';
import 'package:flutter/gestures.dart' show PointerDeviceKind;
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('Card rows follow the workspace width and larger text', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(1600, 900);
    addTearDown(tester.view.reset);
    Future<void> show(double width, double scale) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Align(
              alignment: Alignment.topLeft,
              child: MediaQuery(
                data: MediaQueryData(textScaler: TextScaler.linear(scale)),
                child: SizedBox(
                  width: width,
                  child: const PaneCards(
                    children: [Text('One'), Text('Two'), Text('Three')],
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    }

    Offset card(String name) => tester.getTopLeft(find.text(name));
    await show(1260, 1);
    expect(card('Three').dy, card('One').dy);
    expect(card('Two').dx, greaterThan(400));
    await show(780, 1);
    expect(card('Three').dy, greaterThan(card('One').dy));
    expect(card('Two').dy, card('One').dy);
    await show(780, 1.8);
    expect(card('Two').dy, greaterThan(card('One').dy));
    await show(360, 1);
    expect(card('Two').dx, card('One').dx);
  });
  test('mini keypad accepts arithmetic and conversions only', () {
    expect(miniCalculation('10 / 4'), '2.5');
    expect(miniCalculation('100 C to F'), '212 f');
    expect(miniCalculation('100 km mi'), '62.13711922 mi');
    expect(miniCalculation('1 / 0'), isNull);
    expect(miniCalculation('1 + 2; run()'), isNull);
  });
  test('private study surfaces clear a preview when protected', () {
    final api = LedgerApi(), owner = Object(), items = <Json>[];
    addTearDown(() {
      CompanionFeed.clear();
      CompanionFeed.publish = null;
      api.client.close();
    });
    CompanionFeed.publish = (_, _, data, _) => items.add(data);
    final grant = <String, dynamic>{
      'pinEnabled': false,
      'expiresAt': DateTime.now()
          .add(const Duration(minutes: 2))
          .toIso8601String(),
    };
    void update() => CompanionFeed.card(
      owner,
      api,
      grant,
      {'id': '1', 'front': 'Why?', 'back': 'Private answer'},
      reveal: false,
      onGrade: (_) async {},
    );
    update();
    expect(items.last['title'], 'Why?');
    expect(items.last['detail'], isNot('Private answer'));
    grant['pinEnabled'] = true;
    update();
    expect(items.last, isEmpty);
    expect(CompanionFeed.grade, isNull);
  });
  testWidgets('desktop shortcut hints disappear and do not absorb clicks', (
    tester,
  ) async {
    var tapped = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Stack(
            children: [
              Positioned.fill(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () => tapped = true,
                ),
              ),
              const Positioned(
                top: 32,
                left: 20,
                child: DesktopShortcutHint(
                  message: 'Study · Ctrl+3',
                  child: ColoredBox(
                    color: Colors.teal,
                    child: SizedBox.square(dimension: 48),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
    final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: const Offset(45, 50));
    await tester.pump();
    await mouse.moveTo(const Offset(43, 49));
    await tester.pump(const Duration(milliseconds: 600));
    expect(find.text('Study · Ctrl+3'), findsOneWidget);
    await tester.tapAt(tester.getCenter(find.text('Study · Ctrl+3')));
    expect(tapped, isTrue);
    DesktopShortcutHint.dismiss();
    await tester.pump();
    expect(find.text('Study · Ctrl+3'), findsNothing);
    await mouse.removePointer();
  });
}
