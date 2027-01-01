import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:lifeos/api.dart' show LedgerApi;
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'package:flutter/material.dart';
import 'package:lifeos/section_list.dart';
import 'package:lifeos/discovery.dart';
import 'package:lifeos/main.dart' show DesktopTabs;
import 'package:lifeos/native_controls.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('Session teardown cancels a pending network cost probe', (
    tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    const channel = MethodChannel('lifeos/window');
    final messenger = tester.binding.defaultBinaryMessenger;
    final pending = Completer<bool>();
    var called = false;
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'allowSpeculation') {
        called = true;
        return pending.future;
      }
      return false;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final api = LedgerApi()..token = 'test-session';
    addTearDown(api.client.close);
    api.discovery.visit('music');
    await tester.pump(const Duration(seconds: 3));
    expect(called, Platform.isWindows);
    api.discovery.suspend(true);
    api.discovery.clear();
    await tester.pump();
    expect(tester.binding.hasScheduledFrame, isFalse);
    pending.complete(true);
    await tester.pump();
  });
  testWidgets(
    'A refresh defers new rows above the reader without retaining deleted items',
    (tester) async {
      Widget feed(int start, {bool deleted = false}) => MaterialApp(
        home: Scaffold(
          body: SectionList(
            section: 'shelf',
            holdInserts: true,
            children: [
              for (var i = start; i < 40; i++)
                if (!deleted || i != 4)
                  SizedBox(
                    key: ValueKey(i),
                    height: 90,
                    child: Text('Item $i'),
                  ),
            ],
          ),
        ),
      );
      await tester.pumpWidget(feed(0));
      await tester.drag(find.byType(ListView), const Offset(0, -270));
      await tester.pumpAndSettle();
      final before = tester.getTopLeft(find.text('Item 5'));
      await tester.pumpWidget(feed(-2));
      expect(tester.getTopLeft(find.text('Item 5')), before);
      await tester.pumpWidget(feed(-2, deleted: true));
      expect(find.text('Item 4'), findsNothing);
      await tester.tap(find.text('New items · 2'));
      await tester.pumpAndSettle();
      expect(find.text('Item -2'), findsOneWidget);
    },
  );
  test(
    'Sibling tabs retain their own identity with one shared playback host',
    () {
      for (final id in DesktopTabs.independent) {
        final tabs = DesktopTabs()..follow(id);
        final first = tabs.selected;
        tabs.newHome();
        tabs.follow(id);
        expect(tabs.items.length, 2, reason: id);
        expect(tabs.selected.id, isNot(first.id));
        expect(
          tabs.slot(first) == tabs.slot(tabs.selected),
          DesktopTabs.singleton.contains(id),
        );
        expect(tabs.viewFor(id), tabs.selected.id);
        tabs.close(1);
        expect(tabs.viewFor(id), first.id);
      }
    },
  );
  test('Sensor, launcher, downloads and tray commands require their native service', () {
    for (final svc in [
      NativeService.homeWidget,
      NativeService.stepSensor,
      NativeService.deviceLocation,
      NativeService.publicDownloads,
    ]) {
      expect(const WindowsClient().supports(svc), isFalse);
      expect(const AndroidClient().supports(svc), isTrue);
    }
    expect(const AndroidClient().supports(NativeService.nativeDrop), isFalse);
    expect(const AndroidClient().supports(NativeService.startup), isFalse);
  });
  test('Search replaces changed pages, preserves lesson offsets and excludes hidden media', () {
    final data = DiscoveryIndex();
    data.put(
      'learning/0',
      jsonEncode([
        {
          'id': 'c',
          'title': 'الحِسَابات ١٢',
          'paragraphs': ['One', 'Two', 'Effective yield'],
        },
        {'id': 'h', 'title': 'secret label', 'concealed': true},
      ]),
    );
    expect(data.find('الحسابات 12', ['learning']).single['id'], 'c');
    expect(data.find('effective', ['learning']).single['position'], 2);
    expect(data.find('secret', ['learning']), isEmpty);
    expect(data.find('effective', ['music']), isEmpty);
    data.put('learning/0', '[]');
    expect(data.find('effective', ['learning']), isEmpty);
  });
  test('Ten thousand titles searched on the worker without returning raw text', () async {
    final worker = DiscoveryWorker();
    addTearDown(worker.close);
    final list = [
      for (var i = 0; i < 10500; i++)
        {'id': '$i', 'title': 'Listening session number $i', 'terms': 'author'},
    ];
    list.add({'title': 'Formula', 'id': 'x'});
    expect(await worker.run(['put', 'music/0', jsonEncode(list)]), true);
    final match = await worker.run([
      'find',
      'Formlua',
      ['music'],
    ]) as List;
    expect(match.single['id'], 'x');
    final times = <int>[];
    for (var i = 0; i < 50; i++) {
      final watch = Stopwatch()..start();
      final r = await worker.run([
        'find',
        'session number ${10000 + i}',
        ['music'],
      ]) as List;
      times.add(watch.elapsedMicroseconds);
      expect(r.single['id'], '${10000 + i}');
      expect(r.single['terms'], isNull);
    }
    times.sort();
    // ignore: avoid_print
    print(
      'Spotlight warm 10501 · n=50 · median ${times[24]} µs · p95 ${times[47]} µs',
    );
    await worker.run(['forget', 'music']);
    expect(
      await worker.run([
        'find',
        'session',
        ['music'],
      ]),
      isEmpty,
    );
  });
}
