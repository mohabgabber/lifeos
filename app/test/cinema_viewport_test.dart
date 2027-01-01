import 'package:lifeos/main.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'Controls overlay the same picture and only a long press unlocks',
    (tester) async {
      int taps = 0;
      const picture = ValueKey('picture');
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: CinemaViewport(
              picture: const ColoredBox(key: picture, color: Colors.black),
              toolbar: const Text('Movie'),
              controls: TextButton(
                onPressed: () => taps++,
                child: const Text('Seek'),
              ),
              playing: true,
            ),
          ),
        ),
      );
      final video = find.byKey(picture);
      final bounds = tester.getRect(video);
      expect(bounds.size, const Size(800, 600));
      await tester.tap(video);
      await tester.pump();
      expect(find.text('Seek'), findsNothing);
      expect(tester.getRect(video), bounds);
      await tester.tap(video);
      await tester.pump();
      await tester.tap(find.byTooltip('Lock controls'));
      await tester.pump();
      expect(find.text('Movie'), findsNothing);
      expect(find.text('Seek'), findsNothing);
      await tester.tap(find.text('Hold to unlock'));
      await tester.pump();
      expect(find.text('Seek'), findsNothing);
      await tester.pump(const Duration(seconds: 4));
      expect(find.text('Hold to unlock'), findsNothing);
      await tester.tapAt(bounds.center);
      await tester.pump();
      expect(find.text('Hold to unlock'), findsOneWidget);
      await tester.longPress(find.text('Hold to unlock'));
      await tester.pump();
      expect(tester.getRect(video), bounds);
      await tester.tap(find.text('Seek'));
      await tester.pump();
      expect(taps, 1);
      await tester.pumpWidget(const SizedBox());
    },
  );
}
