import 'package:lifeos/youtube.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'Hidden bulk import preserves signed URLs and leaves rejected links for retry',
    (tester) async {
      const first = 'https://media.example/1?key=foo%20%2B&x=1';
      const second = 'https://media.example/2';
      final sent = <Map<String, dynamic>>[];
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Builder(
              builder: (context) => TextButton(
                onPressed: () => showYouTube(
                  context,
                  music: false,
                  direct: true,
                  hidden: true,
                  valid: () => true,
                  refresh: () async {},
                  send: (body) async {
                    sent.add(body);
                    return body['op'] == 'list'
                        ? {'enabled': false, 'jobs': []}
                        : {
                            'accepted': 2,
                            'rejected': [1],
                            'full': false,
                          };
                  },
                ),
                child: const Text('Import'),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('Import'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byType(TextField).first,
        '$first\r\nbad\n$second\n$first',
      );
      await tester.pumpAndSettle();
      final button = find.text('Import 3 links to hidden library');
      await tester.ensureVisible(button);
      await tester.tap(button);
      await tester.pumpAndSettle();
      expect(sent, [
        {'op': 'list'},
        {
          'op': 'direct',
          'urls': [first, 'bad', second],
        },
        {'op': 'list'},
      ]);
      expect(
        tester.widget<TextField>(find.byType(TextField).first).controller!.text,
        'bad',
      );
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );
}
