import 'package:lifeos/desktop_paste.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'Ctrl+V uses the focused field and respects layout and formatting',
    (tester) async {
      var reads = 0;
      final messenger = tester.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
        if (call.method == 'Clipboard.getData') {
          reads++;
          return <String, Object>{'text': 'a42b'};
        }
        if (call.method == 'Clipboard.hasStrings') {
          return <String, Object>{'value': true};
        }
        return null;
      });
      addTearDown(
        () => messenger.setMockMethodCallHandler(SystemChannels.platform, null),
      );
      final first = TextEditingController(text: '123');
      final second = TextEditingController();
      String? changed;
      Future<void> build({bool obscured = false}) => tester.pumpWidget(
        MaterialApp(
          builder: (_, child) =>
              DesktopPasteBindings(obscured: obscured, child: child!),
          home: Scaffold(
            body: Column(
              children: [
                TextField(
                  controller: first,
                  inputFormatters: [FilteringTextInputFormatter.digitsOnly],
                  onChanged: (value) => changed = value,
                ),
                TextFormField(controller: second, maxLines: 3),
                const TextField(readOnly: true),
                const TextField(enableInteractiveSelection: false),
              ],
            ),
          ),
        ),
      );
      Future<void> paste({bool remapped = false}) async {
        await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
        await tester.sendKeyEvent(
          remapped ? LogicalKeyboardKey.keyR : LogicalKeyboardKey.keyV,
          physicalKey: PhysicalKeyboardKey.keyV,
        );
        await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
        await tester.pump();
      }

      await build();
      await tester.tap(find.byType(TextField).first);
      await tester.pump();
      first.selection = const TextSelection(baseOffset: 1, extentOffset: 2);
      expect(reads, 0);
      await paste(remapped: true);
      expect(first.text, '1423');
      expect(changed, '1423');
      expect(reads, 1);
      await tester.tap(find.byType(TextFormField));
      await tester.pump();
      await paste();
      expect(first.text, '1423');
      expect(second.text, 'a42b');
      expect(reads, 2);
      await build(obscured: true);
      await paste();
      await build();
      for (final index in [2, 3]) {
        await tester.tap(find.byType(TextField).at(index));
        await tester.pump();
        await paste();
      }
      expect(reads, 2);
      await tester.pumpWidget(const SizedBox());
      first.dispose();
      second.dispose();
    },
  );
}
