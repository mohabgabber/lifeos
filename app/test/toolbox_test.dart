import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lifeos/api.dart';

import 'widget_test.dart' show FakeApi;

import 'package:lifeos/toolbox.dart';

class _Bench extends FakeApi {
  _Bench() {
    token = 'fixture';
  }
  final calls = <String>[];
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    calls.add(path);
    if (path == 'v1/toolbox/access') {
      return {
        'locked': false,
        'pinEnabled': false,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/toolbox/catalog') {
      return {
        'items': [],
        'tools': [
          <String, dynamic>{
            'key': 'document',
            'group': 'Documents',
            'accept': 'docx',
            'ext': 'pdf',
            'label': 'Document to PDF',
            'combine': false,
          },
          <String, dynamic>{
            'key': 'merge',
            'group': 'PDFs',
            'accept': 'pdf',
            'ext': 'pdf',
            'label': 'Merge PDFs',
            'combine': true,
          },
        ],
        'used': 0,
        'next': '',
      };
    }
    if (path.endsWith('/lock')) {
      return {};
    }
    throw StateError(path);
  }
}

void main() {
  test(
    'Preview boxes normalize drags, clip at page edges and round outwards',
    () {
      const size = Size(500, 800);
      final box = ToolboxMask.draw(
        2,
        const Offset(330, 648),
        const Offset(100, 160),
        size,
      )!;
      expect(box.encode(), '2,20,20,46,61');
      expect(ToolboxMask.parse(box.encode(), 2).single.box, box.box);
      expect(
        ToolboxMask.draw(
          1,
          const Offset(500, 800),
          const Offset(-5, -7),
          size,
        )!.encode(),
        '1,0,0,100,100',
      );
      expect(ToolboxMask.draw(1, Offset.zero, Offset.zero, size), isNull);
      expect(() => ToolboxMask.parse(box.encode(), 1), throwsFormatException);
      expect(() => ToolboxMask.parse('1,90,20,20,1', 2), throwsFormatException);
    },
  );
  test('Scan numbers sort naturally and ties keep selection order', () {
    final ids = ['c', 'b', 'a'];
    expect(
      sortOriginals(ids, {
        'a': 'scan 02.pdf',
        'b': 'Scan 2.pdf',
        'c': 'Scan 10.pdf',
      }),
      ['b', 'a', 'c'],
    );
    expect(ids, ['c', 'b', 'a']);
  });
  test('Resume checks the matching saved chunk before adding a tail', () {
    final transfer = <String, dynamic>{
      'received': 1048580,
      'savedParts': ['first', 'last'],
    };
    expect(toolboxSavedPart(transfer, 0, 1048576, 'first'), isTrue);
    expect(toolboxSavedPart(transfer, 1048576, 4, 'changed'), isFalse);
    expect(toolboxSavedPart(transfer, 1048576, 4, 'last'), isTrue);
    expect(toolboxSavedPart(transfer, 1048576, 5, 'last'), isFalse);
    expect(toolboxSavedPart({}, 0, 1, 'first'), isFalse);
  });
  testWidgets(
    'Protect uses local picker and asks for matching passphrases without uploads',
    (t) async {
      final api = _Bench();
      const bridge = MethodChannel('lifeos/local-files');
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      String saved = '';
      int transformed = 0;
      messenger.setMockMethodCallHandler(device, (call) async {
        if (call.method == 'pick') {
          return {
            'name': 'book.zip',
            'bytes': Uint8List.fromList([1, 2]),
          };
        }
        if (call.method == 'save') {
          saved = call.arguments['name'];
          return true;
        }
        return null;
      });
      messenger.setMockMethodCallHandler(bridge, (call) async {
        expect(call.method, 'protect');
        expect(call.arguments['passphrase'], 'a sample phrase');
        transformed++;
        return Uint8List.fromList([9, 8]);
      });
      addTearDown(() {
        messenger.setMockMethodCallHandler(device, null);
        messenger.setMockMethodCallHandler(bridge, null);
      });
      await t.pumpWidget(
        MaterialApp(
          home: ToolboxScreen(
            api: api,
            exit: () async {},
            logout: () async {},
            clear: null,
          ),
        ),
      );
      await t.pumpAndSettle();
      expect(find.text('Documents'), findsOneWidget);
      expect(find.text('Merge PDFs'), findsNothing);
      Future<void> tapVisible(String label) async {
        final target = find.text(label);
        if (label == 'PDFs' && target.evaluate().isEmpty) {
          await t.scrollUntilVisible(
            target,
            220,
            scrollable: find.ancestor(
              of: find.text('Documents'),
              matching: find.byType(Scrollable),
            ).first,
          );
        }
        await t.ensureVisible(target);
        // Lay out the scrolled list before tapping, away from the bottom dock.
        await t.pumpAndSettle();
        expect(target.hitTestable(), findsOneWidget, reason: label);
        await t.tap(target);
      }

      await tapVisible('PDFs');
      await t.pumpAndSettle();
      expect(find.text('Merge PDFs'), findsOneWidget);
      await tapVisible('PDFs');
      await t.pumpAndSettle();
      final search = find.byType(TextFormField).first;
      await t.ensureVisible(search);
      await t.pumpAndSettle();
      await t.enterText(search, 'merge');
      await t.pumpAndSettle();
      expect(find.text('Merge PDFs'), findsOneWidget);
      expect(find.text('Document to PDF'), findsNothing);
      await tapVisible('Studio');
      await t.pumpAndSettle();
      for (final label in ['Local files', 'Protect a copy']) {
        await tapVisible(label);
        // The in-progress indicator continues animating beneath the file sheet.
        await t.pump();
        await t.pump(const Duration(milliseconds: 500));
      }
      // Studio also has recipe fields underneath this non-opaque sheet.
      final passphrases = find.byWidgetPredicate(
        (widget) => widget is TextField && widget.obscureText,
      );
      expect(passphrases, findsNWidgets(2));
      await t.enterText(passphrases.first, 'a sample phrase');
      await t.enterText(passphrases.last, 'wrong');
      await t.ensureVisible(find.text('Save'));
      await t.pump(const Duration(milliseconds: 300));
      expect(find.text('Save').hitTestable(), findsOneWidget);
      await t.tap(find.text('Save'));
      await t.pump(const Duration(milliseconds: 300));
      expect(find.text('Passphrases do not match.'), findsOneWidget);
      expect(transformed, 0);
      await t.enterText(passphrases.last, 'a sample phrase');
      await t.ensureVisible(find.text('Save'));
      await t.pump(const Duration(milliseconds: 300));
      expect(find.text('Save').hitTestable(), findsOneWidget);
      await t.tap(find.text('Save'));
      await t.pumpAndSettle();
      expect(transformed, 1);
      expect(saved, 'book.zip.los');
      expect(api.calls, [
        'v1/security/lock',
        'v1/toolbox/access',
        'v1/toolbox/catalog',
      ]);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  test(
    'Protected copies retain the original suffix and never suggest paths',
    () {
      expect(localCopyName('paper.pdf', false), 'paper.pdf.los');
      expect(localCopyName('notes.zip.LOS', true), 'notes.zip');
      expect(localCopyName('folder/readme.txt.los', true), 'folder_readme.txt');
      expect(localCopyName('.los', true), 'opened-file');
      expect(localCopyName('unverified.pdf', true), 'opened-file');
    },
  );
  test('Toolbox handles unit precision, bases and leap days', () {
    expect(
      toolboxResult({
        'kind': 'Length',
        'a': '1',
        'from': 'mi',
        'to': 'm',
        'places': '3',
      }),
      '1609.344 m',
    );
    expect(
      toolboxResult({
        'kind': 'Number base',
        'a': 'ffffffffffffffff',
        'from': '16',
        'to': '10',
      }),
      '18446744073709551615',
    );
    expect(
      toolboxResult({'kind': 'Number base', 'a': '9', 'from': '2', 'to': '10'}),
      'Check values',
    );
    expect(
      toolboxResult({
        'kind': 'Days between',
        'a': '2024-02-28',
        'b': '2024-03-01',
      }),
      '2 days',
    );
    expect(
      toolboxResult({'kind': 'Temperature', 'a': '-1', 'from': 'K', 'to': 'C'}),
      'Check values',
    );
  });
}
