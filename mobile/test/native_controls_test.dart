import 'dart:ui' show PointerDeviceKind;

import 'package:lifeos/native_controls.dart';
import 'package:lifeos/app_material.dart' as app;
import 'package:lifeos/pane_cards.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets(
    'Native card children use their measured width on a wide screen',
    (t) async {
      double measured = 0;
      await t.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: PaneCards(
              children: [
                Builder(
                  builder: (ctx) {
                    measured = NativeLayout.of(
                      ctx,
                      MediaQuery.sizeOf(ctx).width,
                    ).width;
                    return const Text('Detail');
                  },
                ),
                const Text('Actions'),
              ],
            ),
          ),
        ),
      );
      expect(measured, 392);
    },
  );
  for (final platform in [TargetPlatform.android, TargetPlatform.windows]) {
    testWidgets(
      'Typed overflow surfaces and rechecks actions on ${platform.name}',
      (t) async {
        var allowed = true;
        var selected = 0;
        await t.pumpWidget(
          MaterialApp(
            theme: ThemeData(platform: platform),
            home: Scaffold(
              body: Center(
                child: app.PopupMenuButton<int>(
                  tooltip: 'Open actions',
                  onSelected: (value) => selected = value,
                  itemBuilder: (_) => [
                    const PopupMenuItem<int>(value: 3, child: Text('First')),
                    const PopupMenuDivider(),
                    if (allowed)
                      const CheckedPopupMenuItem<int>(
                        value: 4,
                        checked: true,
                        child: Text('Second'),
                      ),
                  ],
                ),
              ),
            ),
          ),
        );
        final button = find.byTooltip('Open actions');
        if (platform == TargetPlatform.android) {
          expect(t.getSize(button).height, greaterThanOrEqualTo(48));
          await t.tap(button);
        } else {
          await t.tap(button, buttons: 2, kind: PointerDeviceKind.mouse);
        }
        await t.pumpAndSettle();
        expect(
          find.byType(BottomSheet),
          platform == TargetPlatform.android ? findsOneWidget : findsNothing,
        );
        expect(find.text('Second'), findsOneWidget);
        allowed = false;
        await t.tap(find.text('Second'));
        await t.pumpAndSettle();
        expect(selected, 0);
        await t.tap(button);
        await t.pumpAndSettle();
        await t.tap(find.text('First'));
        await t.pumpAndSettle();
        expect(selected, 3);
      },
    );
  }
  test('Desktop ranges follow current ordering and discard removed items', () {
    final rows = PaneSelection<String>();
    final line = ['a', 'b', 'c', 'd', 'e'];
    rows.select(line, 'e');
    rows.select(line, 'b', range: true);
    expect(rows.selected, {'b', 'c', 'd', 'e'});
    rows.select(line, 'c', toggle: true);
    expect(rows.selected, {'b', 'd', 'e'});
    rows.select(['b', 'd', 'e'], 'b', toggle: true, range: true);
    expect(rows.selected, {'d', 'e'});
  });
  test('Form factor and input are independent from the native platform', () {
    const phone = NativeLayout(
      AndroidClient(),
      360,
      1,
      pointer: PointerDeviceKind.mouse,
    );
    expect(phone.pointerActions, isTrue);
    expect(phone.target, 48);
    expect(phone.platform.supports(NativeService.tray), isFalse);
    const snapped = NativeLayout(WindowsClient(), 460, 1);
    expect(snapped.panes, 1);
    expect(snapped.platform.supports(NativeService.tray), isTrue);
    expect(snapped.platform.supports(NativeService.androidStorage), isFalse);
    expect(const NativeLayout(AndroidClient(), 720, 1).panes, 2);
    expect(const NativeLayout(WindowsClient(), 1200, 1).panes, 3);
    expect(const NativeLayout(WindowsClient(), 1200, 2).panes, 1);
  });
  test('Authorization is checked again at invocation', () {
    var allowed = true, invocations = 0;
    final action = NativeAction(
      'Start at login',
      Icons.desktop_windows,
      () => invocations++,
      allowed: () => allowed,
      service: NativeService.startup,
    );
    expect(action.shown(const AndroidClient()), isFalse);
    expect(action.shown(const WindowsClient()), isTrue);
    allowed = false;
    action.invoke(const WindowsClient());
    expect(invocations, 0);
  });
  test('Android credentials remain available without biometrics', () async {
    const channel = MethodChannel('ledger/auth');
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    for (final pair in {
      'credential': DeviceGate.screenLock,
      'biometric': DeviceGate.biometric,
      'unavailable': DeviceGate.unavailable,
    }.entries) {
      messenger.setMockMethodCallHandler(channel, (call) async {
        expect(call.method, 'available');
        return pair.key;
      });
      expect(await const AndroidClient().deviceGate(), pair.value);
    }
  });
  testWidgets(
    'Dialog dismissal restores focus and a stale menu cannot grant permission',
    (t) async {
      bool allowed = true;
      int calls = 0;
      final node = FocusNode();
      addTearDown(node.dispose);
      await t.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.windows),
          home: Scaffold(
            body: Builder(
              builder: (c) => TextButton(
                autofocus: true,
                focusNode: node,
                onPressed: () => showNativeActions(c, [
                  NativeAction(
                    'Private command',
                    Icons.launch,
                    () => calls++,
                    allowed: () => allowed,
                  ),
                ]),
                child: const Text('Actions'),
              ),
            ),
          ),
        ),
      );
      await t.pumpAndSettle();
      await t.tap(find.text('Actions'));
      await t.pumpAndSettle();
      await t.sendKeyEvent(LogicalKeyboardKey.escape);
      await t.pumpAndSettle();
      expect(find.text('Private command'), findsNothing);
      expect(node.hasFocus, isTrue);
      await t.tap(find.text('Actions'));
      await t.pumpAndSettle();
      allowed = false;
      await t.tap(find.text('Private command'));
      await t.pumpAndSettle();
      expect(calls, 0);
    },
  );
  testWidgets('A focused text field keeps paste and undo shortcuts', (t) async {
    int actions = 0;
    await t.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: PaneActions(
            actions: [
              for (final key in [
                LogicalKeyboardKey.keyV,
                LogicalKeyboardKey.keyZ,
                LogicalKeyboardKey.keyS,
              ])
                NativeAction(
                  'Test',
                  Icons.edit,
                  () => actions++,
                  allowed: () => true,
                  shortcut: SingleActivator(key, control: true),
                ),
            ],
            child: const TextField(autofocus: true),
          ),
        ),
      ),
    );
    await t.pumpAndSettle();
    await t.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await t.sendKeyEvent(LogicalKeyboardKey.keyV);
    await t.sendKeyEvent(LogicalKeyboardKey.keyZ);
    expect(actions, 0);
    await t.sendKeyEvent(LogicalKeyboardKey.keyS);
    await t.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    expect(actions, 1);
  });
  testWidgets('Pane divider is keyboard accessible and clamps width', (
    t,
  ) async {
    double width = 318;
    await t.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: StatefulBuilder(
            builder: (c, change) => PaneDivider(
              label: 'Navigation width',
              value: width,
              minimum: 208,
              maximum: 320,
              changed: (v) => change(() => width = v),
              finished: () {},
              reset: () => change(() => width = 250),
            ),
          ),
        ),
      ),
    );
    Semantics divider() => t.widget<Semantics>(
      find
          .descendant(
            of: find.byType(PaneDivider),
            matching: find.byType(Semantics),
          )
          .first,
    );
    expect(divider().properties.increasedValue, '320 pixels');
    expect(divider().properties.decreasedValue, '302 pixels');
    await t.sendKeyEvent(LogicalKeyboardKey.tab);
    await t.pump();
    await t.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await t.pump();
    expect(width, 320);
    expect(divider().properties.onIncrease, isNull);
    expect(divider().properties.decreasedValue, '304 pixels');
    await t.sendKeyEvent(LogicalKeyboardKey.home);
    await t.pump();
    expect(width, 250);
  });

  testWidgets(
    'Responsive panes preserve a draft and collapse inspector before the list',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      t.view.devicePixelRatio = 1;
      addTearDown(t.view.resetDevicePixelRatio);
      addTearDown(t.view.resetPhysicalSize);
      t.view.physicalSize = const Size(1300, 820);
      await t.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.windows),
          home: const Scaffold(
            body: SingleChildScrollView(
              child: NativePaneGroup(
                storageKey: 'fixture.sizes',
                first: Text('List'),
                second: TextField(),
                inspector: Text('Inspector'),
              ),
            ),
          ),
        ),
      );
      await t.pumpAndSettle();
      expect(find.byType(PaneDivider), findsNWidgets(2));
      await t.enterText(find.byType(TextField), 'Unsubmitted');
      for (final size in [900.0, 420.0, 1300.0]) {
        t.view.physicalSize = Size(size, 820);
        await t.pumpAndSettle();
        expect(find.text('Unsubmitted'), findsOneWidget);
        expect(
          find.byType(PaneDivider),
          findsNWidgets(
            size >= 1200
                ? 2
                : size >= 720
                ? 1
                : 0,
          ),
        );
        expect(t.takeException(), isNull);
      }
    },
  );
}
