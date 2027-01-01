import 'package:lifeos/workspace_tool.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'Desktop tools stay inside their pane and close with Escape or Close',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(1200, 750);
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          home: Row(
            children: [
              const SizedBox(width: 210, child: Text('Other pane')),
              Expanded(
                child: Navigator(
                  onGenerateRoute: (_) => MaterialPageRoute<void>(
                    builder: (context) => Scaffold(
                      body: TextButton(
                        onPressed: () => openWorkspaceTool(
                          context,
                          const Scaffold(body: CloseButton()),
                        ),
                        child: const Text('Open tool'),
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      );
      for (final esc in [true, false]) {
        await tester.tap(find.text('Open tool'));
        await tester.pumpAndSettle();
        expect(find.text('Other pane'), findsOneWidget);
        expect(
          tester.getTopLeft(find.byType(Dialog)).dx,
          greaterThanOrEqualTo(210),
        );
        if (esc) {
          await tester.sendKeyEvent(LogicalKeyboardKey.escape);
        } else {
          await tester.tap(find.byType(CloseButton));
        }
        await tester.pumpAndSettle();
        expect(find.byType(Dialog), findsNothing);
        expect(find.text('Open tool'), findsOneWidget);
      }
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
}
