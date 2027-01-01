// Use the same experimental registry as detached Windows panes.
// ignore_for_file: implementation_imports, invalid_use_of_internal_member
import 'package:lifeos/app_material.dart';
import 'package:lifeos/menu_insets.dart';
import 'package:flutter/src/foundation/_features.dart' as features;
import 'package:flutter/src/widgets/_window.dart' show WindowRegistry;
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'workspace windowing keeps prompts and pickers inside this view',
    (t) async {
      final initial = features.isWindowingEnabled;
      features.isWindowingEnabled = true;
      addTearDown(() => features.isWindowingEnabled = initial);
      await t.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.windows),
          home: const Scaffold(body: Text('Workspace')),
        ),
      );
      final context = t.element(find.text('Workspace'));
      expect(WindowRegistry.maybeOf(context), isNotNull);
      final navigator = Navigator.of(context);
      final result = showDialog<bool>(
        context: context,
        barrierDismissible: false,
        builder: (ctx) => AlertDialog(
          title: const Text('Confirm'),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Done'),
            ),
          ],
        ),
      );
      await t.pumpAndSettle();
      expect(
        ModalRoute.of(t.element(find.text('Confirm'))),
        isA<DialogRoute<bool>>(),
      );
      await t.tapAt(const Offset(8, 8));
      await t.pumpAndSettle();
      await t.tap(find.text('Done'));
      await t.pumpAndSettle();
      expect(await result, isTrue);

      Future<void> check(Future<Object?> pending, Finder target) async {
        await t.pumpAndSettle();
        expect(target, findsOneWidget);
        final route = ModalRoute.of(t.element(target));
        expect(route, isA<RawDialogRoute>());
        expect(route!.navigator, same(navigator));
        navigator.pop();
        await t.pumpAndSettle();
        expect(await pending, isNull);
        expect(find.text('Workspace'), findsOneWidget);
      }

      await check(
        showAppSheet<bool>(
          context: context,
          builder: (_) => const Text('Panel'),
        ),
        find.text('Panel'),
      );
      await check(
        showGeneralDialog<bool>(
          context: context,
          pageBuilder: (_, _, _) => const Text('Overlay'),
        ),
        find.text('Overlay'),
      );
      final now = DateTime.now();
      final first = DateTime(now.year - 1);
      final last = DateTime(now.year + 1);
      await check(
        showDatePicker(
          context: context,
          firstDate: first,
          lastDate: last,
          initialDate: now,
        ),
        find.byType(DatePickerDialog),
      );
      await check(
        showDateRangePicker(context: context, firstDate: first, lastDate: last),
        find.byType(DateRangePickerDialog),
      );
      await check(
        showTimePicker(context: context, initialTime: TimeOfDay.now()),
        find.byType(TimePickerDialog),
      );
      expect(features.isWindowingEnabled, isTrue);
    },
  );
}
