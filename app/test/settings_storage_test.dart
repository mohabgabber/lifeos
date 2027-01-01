import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show LifeOSApp;
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _StorageApi extends FakeApi {
  _StorageApi() : super(loggedIn: true);
  Json? lastChange;
  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/settings/center') {
      if (body?['op'] == 'app-notifications') lastChange = body;
      return {
        'checked': '2026-12-01T00:00:00Z',
        'devices': [],
        'services': [],
        'files': [],
      };
    }
    return super.request(
      path,
      method: method,
      body: body,
      key: key,
      authenticated: authenticated,
    );
  }
}

void main() {
  testWidgets('Storage keeps navigation and avoids legacy settings pages', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(1260, 840);
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    final api = _StorageApi();
    await tester.pumpWidget(LifeOSApp(api: api));
    await tester.pumpAndSettle();
    api.launchApp!('settings');
    await tester.pumpAndSettle();
    Future<void> open(String name) async {
      final target = name == 'Appearance'
          ? find.text(name).last
          : find.widgetWithText(ListTile, name).last;
      await tester.ensureVisible(target);
      await tester.pump();
      await tester.tap(target);
      // Pack discovery can have a pending platform operation in a widget
      // test, so advance the panel animation without waiting for disk I/O.
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 450));
      await tester.pump();
    }

    await open('Privacy Center');
    expect(find.text('Manage private records'), findsOneWidget);
    final erase = find.text('Delete all dates');
    await tester.ensureVisible(erase);
    await tester.pumpAndSettle();
    await tester.tap(erase);
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<FilledButton>(
            find.widgetWithText(FilledButton, 'Delete permanently'),
          )
          .onPressed,
      isNull,
    );
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    await open('Storage & offline');
    expect(find.text('Cached images'), findsOneWidget);
    for (final label in [
      'Integrations',
      'Applications',
      'Recovery',
      'This device',
      'Background activity',
      'Connection',
      'Alert delivery',
      'Personal',
      'Apps & data',
    ]) {
      expect(find.text(label), findsNothing);
    }
    await open('Notifications');
    final toggle = find.byType(SwitchListTile).first;
    await tester.tap(toggle);
    await tester.pump();
    expect(api.lastChange?['op'], 'app-notifications');
    expect(api.lastChange?['rule']['windows'], isFalse);
    expect(api.lastChange?['rule']['android'], isFalse);
    await open('Preferences');
    expect(find.text('App updates'), findsOneWidget);
    await open('Appearance');
    expect(find.text('Storage & offline'), findsWidgets);
    await open('Your account');
    expect(find.text('Profile photo'), findsOneWidget);
    await open('Storage & offline');
    expect(find.text('Transfers'), findsWidgets);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));
}
