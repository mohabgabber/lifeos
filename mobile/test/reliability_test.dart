import 'package:lifeos/api.dart';
import 'package:lifeos/section_list.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:lifeos/main.dart' show LifeOSApp;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'widget_test.dart' show FakeApi;

class _Gateway extends FakeApi {
  _Gateway() : super(loggedIn: true);
  int calls = 0;
  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/preferences') {
      return {
        'locale': 'en',
        'defaultApp': 'home',
        'favorites': <String>[],
        'appOrder': ['shield'],
      };
    }
    if (path == 'v1/shield/access') {
      return {
        'member': 'one',
        'locked': false,
        'pinEnabled': false,
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/shield/status') {
      if (calls++ == 0) throw const ApiFailure('Gateway unavailable');
      if (calls > 2) {
        return {
          'online': true,
          'configured': true,
          'devices': [],
          'report': {'TorListener': true, 'Resolver': true, 'Filter': true},
        };
      }
      return {
        'online': false,
        'configured': false,
        'devices': [],
        'report': {'TorListener': false},
      };
    }
    if (path.startsWith('v1/shield/')) return {};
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
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('Panel expansion and section offsets remain independent', (
    tester,
  ) async {
    Widget screen(String name) => MaterialApp(
      home: Scaffold(
        body: SectionList(
          section: name,
          children: [
            const ExpansionTile(
              title: Text('Details'),
              children: [Text('Summary')],
            ),
            for (int i = 0; i < 25; i++)
              SizedBox(height: 90, child: Text('Row $i')),
          ],
        ),
      ),
    );
    double offset() => tester
        .state<ScrollableState>(find.byType(Scrollable).first)
        .position
        .pixels;
    await tester.pumpWidget(screen('first'));
    await tester.tap(find.text('Details'));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(ListView), const Offset(0, -390));
    await tester.pumpAndSettle();
    final before = offset();
    expect(before, greaterThan(100));
    await tester.pumpWidget(screen('second'));
    await tester.pumpAndSettle();
    expect(offset(), 0);
    await tester.pumpWidget(screen('first'));
    await tester.pumpAndSettle();
    expect(offset(), closeTo(before, 1));
    expect(tester.takeException(), isNull);
  });
  test('Only the active login remembers sections', () {
    final api = LedgerApi()..token = 'alpha';
    api.rememberSection('books', 'Shelf');
    api.rememberSection('atlas', 3);
    expect(api.lastSection('books', 'Reading'), 'Shelf');
    expect(api.lastSection('atlas', 0), 3);
    api.token = 'beta';
    expect(api.lastSection('books', 'Reading'), 'Reading');
    expect(api.lastSection('atlas', 0), 0);
  });
  testWidgets('Prioritizing never skips a scheduled window', (tester) async {
    // Open the schedule against a known network. Waiting for a physical
    // adapter from a fake-clock widget test can suspend the entire suite.
    const network = MethodChannel('dev.fluttercommunity.plus/connectivity');
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      network,
      (call) async => <String>['wifi'],
    );
    addTearDown(() => messenger.setMockMethodCallHandler(network, null));
    final center = LedgerApi().transfers;
    addTearDown(center.clear);
    final hour = DateTime.now().hour;
    center.start = (hour + 3) % 24;
    center.end = (hour + 4) % 24;
    final task = DeviceTransfer(
      center,
      'cinema',
      'download',
      'Movie',
      4096,
      true,
    );
    center.local.add(task);
    task.action('first');
    task.rate = 350;
    final pending = task.checkpoint();
    await tester.pump();
    expect(task.state, 'waiting');
    expect(task.waitingFor, startsWith('Scheduled for'));
    expect(task.rate, 0);
    center.end = center.start;
    await tester.pump(const Duration(seconds: 2));
    // A stalled admission must produce a useful assertion before awaiting
    // a future that otherwise needs more simulated time to make progress.
    expect(task.state, 'running', reason: task.waitingFor);
    await pending;
    expect(task.waitingFor, isEmpty);
    center.clear();
    expect(task.state, 'cancelled');
  });
  testWidgets(
    'Shield shows failed checks and lets the user retry without a real tunnel',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(360, 760));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      FlutterSecureStorage.setMockInitialValues({});
      const channel = MethodChannel('lifeos/shield');
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        channel,
        (call) async => <String, dynamic>{'up': false},
      );
      addTearDown(
        () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          channel,
          null,
        ),
      );
      final api = _Gateway();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'shield');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await tester.pumpAndSettle();
      expect(find.text('Retry'), findsOneWidget);
      expect(find.text('Protected'), findsNothing);
      await tester.tap(find.text('Retry'));
      await tester.pumpAndSettle();
      expect(api.calls, 2);
      expect(find.text('Retry'), findsNothing);
      expect(find.text('Gateway not configured'), findsOneWidget);
      expect(find.text('Tor unavailable'), findsOneWidget);
      expect(find.text('Network report'), findsNothing);
      expect(find.text('Filters and domain rules'), findsNothing);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pumpAndSettle();
      expect(api.calls, 3);
      final tor = find.text('Tor routing');
      expect(tor, findsOneWidget);
      final choice = find.byType(Checkbox).first;
      expect(tester.widget<Checkbox>(choice).value, isFalse);
      await tester.ensureVisible(tor);
      await tester.tap(tor);
      await tester.pumpAndSettle();
      expect(tester.widget<Checkbox>(choice).value, isTrue);
      await tester.tap(tor);
      await tester.pumpAndSettle();
      expect(tester.widget<Checkbox>(choice).value, isFalse);
      expect(api.calls, 3);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
}
