import 'package:lifeos/menu_insets.dart';
import 'package:lifeos/music.dart' show privateSheet;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('Windows profile opens an anchored list and routes in place', (
    t,
  ) async {
    String? selection;
    await t.pumpWidget(
      MaterialApp(
        theme: ThemeData(platform: TargetPlatform.windows),
        home: Scaffold(
          appBar: AppBar(
            actions: [
              DesktopAccountMenu(
                tooltip: 'Account',
                avatar: const Icon(Icons.person),
                name: 'A user',
                email: 'person@example.org',
                actions: const [
                  ('settings', Icons.settings, 'LifeOS settings'),
                  ('logout', Icons.logout, 'Sign out'),
                ],
                onSelected: (value) => selection = value,
              ),
            ],
          ),
        ),
      ),
    );
    final avatar = find.byIcon(Icons.person);
    final settings = find.text('LifeOS settings');
    await t.tap(avatar);
    await t.pumpAndSettle();
    expect(find.byType(Dialog), findsNothing);
    expect(t.getTopLeft(settings).dy, greaterThan(t.getBottomLeft(avatar).dy));
    await t.tapAt(const Offset(5, 400));
    await t.pumpAndSettle();
    expect(selection, isNull);
    await t.tap(avatar);
    await t.pumpAndSettle();
    await t.tap(settings);
    await t.pumpAndSettle();
    expect(selection, 'settings');
    expect(settings, findsNothing);
  });
  for (final (name, bar, gesture, ime) in [
    ('button navigation', 56.0, 0.0, 0.0),
    ('gesture navigation', 24.0, 44.0, 0.0),
    ('on-screen keyboard', 48.0, 24.0, 281.0),
  ]) {
    testWidgets('Last menu action stays tappable with $name', (t) async {
      const size = Size(360, 660);
      await t.binding.setSurfaceSize(size);
      addTearDown(() => t.binding.setSurfaceSize(null));
      final keyboard = ValueNotifier<double>(0);
      addTearDown(keyboard.dispose);
      var saved = false;
      await t.pumpWidget(
        MaterialApp(
          builder: (context, child) => ValueListenableBuilder<double>(
            valueListenable: keyboard,
            child: child,
            builder: (context, height, navigator) => MediaQuery(
              data: withMenuClearance(
                MediaQuery.of(context).copyWith(
                  padding: EdgeInsets.only(bottom: height > 0 ? 0 : bar),
                  viewPadding: EdgeInsets.only(bottom: bar),
                  systemGestureInsets: EdgeInsets.only(bottom: gesture),
                  viewInsets: EdgeInsets.only(bottom: height),
                ),
              ),
              child: navigator!,
            ),
          ),
          home: Builder(
            builder: (context) => Scaffold(
              body: SafeArea(
                child: Align(
                  alignment: Alignment.bottomCenter,
                  child: FilledButton(
                    onPressed: () => privateSheet(
                      context,
                      'Edit',
                      (_) => [
                        for (var i = 0; i < 16; i++)
                          ListTile(title: Text('Item $i')),
                      ],
                      () async {
                        saved = true;
                      },
                    ),
                    child: const Text('Menu'),
                  ),
                ),
              ),
            ),
          ),
        ),
      );
      final edge = size.height - (bar > gesture ? bar : gesture) - 12;
      expect(
        t.getBottomLeft(find.byType(FilledButton)).dy,
        lessThanOrEqualTo(edge),
      );
      await t.tap(find.text('Menu'));
      await t.pumpAndSettle();
      keyboard.value = ime;
      await t.pumpAndSettle();
      final action = find.text('Save');
      await t.scrollUntilVisible(
        action,
        180,
        scrollable: find.byType(Scrollable).last,
      );
      await t.pumpAndSettle();
      expect(
        t.getCenter(action).dy,
        lessThan(ime > 0 ? size.height - ime - 12 : edge),
      );
      await t.tap(action);
      await t.pumpAndSettle();
      expect(saved, isTrue);
    });
  }
}
