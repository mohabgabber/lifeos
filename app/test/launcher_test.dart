import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show LifeOSApp, CinemaApp;
import 'package:lifeos/music.dart' show MusicScreen;
import 'package:lifeos/private_module.dart' show PrivateModule;
import 'package:lifeos/youtube.dart';
import 'package:flutter/gestures.dart'
    show PointerDeviceKind, kDoubleTapTimeout;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _HomeApi extends FakeApi {
  @override
  Future<Json> cinema(
    String action, {
    Json body = const {},
    String grant = '',
    Uint8List? chunk,
    String? upload,
    int? offset,
  }) => request('v1/cinema/$action', method: 'POST', body: body);
  _HomeApi({this.withQueue = false, this.withContinue = false})
    : super(loggedIn: true);
  final bool withQueue, withContinue;
  final stars = <String>{};
  Json? capture;
  int stopped = 0, preferenceReads = 0;
  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    if (path == 'v1/profile' && withQueue) {
      return {'id': 'test', 'name': 'Test listener'};
    }
    if (path == 'v1/handoff' && withContinue) {
      return {
        'widgets': ['continue'],
        'items': [
          for (final id in [
            'markets',
            'books',
            'newsroom',
            'notes',
            'learning',
            'music',
          ])
            {
              'app': id,
              'device': 'Android',
              'data': {'kind': 'book'},
              'changed': 1,
            },
        ],
      };
    }
    if (path == 'v1/preferences') preferenceReads++;
    if (path == 'v1/careers/access') {
      return {'locked': true, 'pinEnabled': true};
    }
    if (path == 'v1/projects/access' || path == 'v1/forecasts/access') {
      return {
        'member': 'test',
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/projects/workspace' || path == 'v1/forecasts/workspace') {
      if (body?['op'] == 'quickTask') capture = body;
      return {
        'tab': body?['tab'],
        'id': '',
        'layout': '',
        'view': '',
        'title': 'Work',
        'sub': '',
        'actions': [],
        'stats': [
          {'title': '0', 'detail': 'Active'},
        ],
        'empty': 'No items',
        'groups': [],
      };
    }
    if (path == 'v1/cinema/access') return {'locked': true, 'pinEnabled': true};
    if (path == 'v1/music/stop') stopped++;
    if (path == 'v1/learning/access') {
      return {'locked': true, 'pinEnabled': true};
    }
    if (path == 'v1/mesh/access') return {'locked': true, 'pinEnabled': true};
    if (path == 'v1/music/access') {
      return {
        'member': 'test',
        'restricted': true,
        'device': 'mobile',
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/music/library') {
      return {
        'items': [
          {
            'id': 'test-track',
            'kind': 'track',
            'created': '2026-01-02',
            'data': {
              'title': 'Evening Lights',
              'artist': 'River',
              'album': 'Clouds',
              if (withQueue) 'duration': 210,
            },
          },
        ],
        if (withQueue)
          'queue': {
            'ids': ['test-track'],
            'index': 0,
            'position': 18.0,
            'shuffle': false,
            'repeat': 'off',
          },
        'used': 0,
      };
    }
    if (path.startsWith('v1/music/')) return {};
    if (path == 'v1/preferences/favorite' || path == 'v1/preferences') {
      if (path.endsWith('/favorite')) {
        if (body!['favorite'] == true) {
          stars.add(body['app']);
        } else {
          stars.remove(body['app']);
        }
      }
      return {
        'locale': 'en',
        'defaultApp': 'home',
        'favorites': stars.toList(),
        'appOrder': ['music', 'learning'],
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

// Home lays out the grid only once its sliver enters the cache. The
// optional briefing, cards and account sections can push it below the fold.
Future<void> _revealHome(
  WidgetTester tester,
  Finder item, {
  bool above = false,
}) async {
  final scroll = find
      .descendant(
        of: find.byType(CustomScrollView).first,
        matching: find.byType(Scrollable),
      )
      .first;
  await tester.scrollUntilVisible(item, above ? -260 : 260, scrollable: scroll);
  await tester.pumpAndSettle();
}

Future<void> _expectAcademyGate(WidgetTester tester) async {
  // The selected app checks the live grant after the switcher has closed.
  final target = find.text('Academy PIN');
  for (var i = 0; i < 15 && target.evaluate().isEmpty; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
  expect(target, findsOneWidget);
}

void main() {
  testWidgets('Continue strip has room above shortcut chips at both widths', (
    tester,
  ) async {
    addTearDown(() => tester.binding.setSurfaceSize(null));
    FlutterSecureStorage.setMockInitialValues({});
    await tester.binding.setSurfaceSize(const Size(1200, 900));
    await tester.pumpWidget(LifeOSApp(api: _HomeApi(withContinue: true)));
    await tester.pumpAndSettle();
    for (final width in [1200.0, 360.0]) {
      await tester.binding.setSurfaceSize(Size(width, 900));
      await tester.pumpAndSettle();
      expect(find.text('Continue · Markets'), findsNothing);
      expect(find.text('Continue · Books'), findsNothing);
      expect(find.text('Continue · Newsroom'), findsNothing);
      final card = find
          .ancestor(
            of: find.text('Continue · Academy'),
            matching: find.byType(Card),
          )
          .first;
      final chip = find.widgetWithText(ChoiceChip, 'Saved');
      expect(
        tester.getTopLeft(chip).dy - tester.getBottomLeft(card).dy,
        greaterThanOrEqualTo(16),
      );
    }
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpAndSettle();
  });

  testWidgets('Projects and legacy Forecasts open inside the desktop shell', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(1260, 840);
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    final api = _HomeApi();
    await tester.pumpWidget(LifeOSApp(api: api));
    await tester.pumpAndSettle();
    for (final app in ['projects', 'forecasts']) {
      api.launchApp!(app);
      await tester.pumpAndSettle();
      expect(find.text('Switch apps'), findsOneWidget);
      expect(find.byType(NavigationBar), findsNothing);
      if (app == 'forecasts') {
        expect(
          find.byWidgetPredicate(
            (w) => w is PrivateModule && w.name == 'careers',
          ),
          findsOneWidget,
        );
        expect(
          find.byWidgetPredicate(
            (w) => w is PrivateModule && w.name == 'forecasts',
          ),
          findsNothing,
        );
        expect(find.text('Work Lab PIN'), findsOneWidget);
      }
      if (app == 'projects') {
        expect(find.text('LifeOS Home'), findsNothing);
        expect(find.text('Shortcuts'), findsNothing);
        expect(find.text('Mini apps'), findsNothing);
        expect(find.text('Find in this view  ·  Ctrl+F'), findsNothing);
        expect(find.text('Add a task'), findsNothing);
        await tester.tap(find.byTooltip('Add task'));
        await tester.pumpAndSettle();
        final input = find.widgetWithText(TextField, 'Add a task');
        final today = DateTime.now();
        final tomorrow = DateTime(today.year, today.month, today.day + 1);
        // Submit without a frame between the edit and Enter.
        await tester.enterText(input, 'Call tomorrow');
        await tester.testTextInput.receiveAction(TextInputAction.done);
        await tester.pumpAndSettle();
        expect(api.capture?['values']?['title'], 'Call');
        expect(
          api.capture?['values']?['due'],
          tomorrow.toIso8601String().split('T').first,
        );
        expect(api.capture?['key'], 'dashboard');
        api.capture = null;
        await tester.enterText(input, r'\Call tomorrow');
        await tester.testTextInput.receiveAction(TextInputAction.send);
        await tester.pumpAndSettle();
        expect(api.capture?['values']?['title'], 'Call tomorrow');
        expect(api.capture?['values']?['due'], isNull);
        expect(api.capture?['key'], 'dashboard');
      }
    }
    await tester.pumpWidget(const SizedBox.shrink());
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));
  testWidgets(
    'Windows keeps one Music session while arranging two to four apps',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(2240, 1440);
      addTearDown(tester.view.reset);
      FlutterSecureStorage.setMockInitialValues({});
      final api = _HomeApi(withQueue: true);
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();

      Future<void> tap(Finder target) async {
        await tester.ensureVisible(target);
        await tester.pumpAndSettle();
        await tester.tap(target);
        await tester.pumpAndSettle();
      }

      Future<void> picker() async {
        await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
        await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
        await tester.sendKeyEvent(LogicalKeyboardKey.keyW);
        await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
        await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
        await tester.pumpAndSettle();
        expect(find.text('Choose 2 to 4 apps'), findsOneWidget);
      }

      Finder choice(String id) => find.byKey(ValueKey('workspace-$id'));
      Finder module(String id) => find.byWidgetPredicate(
        (w) => w is PrivateModule && w.name == id,
        skipOffstage: false,
      );
      final save = find.text('Save and open');
      final music = find.byType(MusicScreen, skipOffstage: false);
      final cinema = find.byType(CinemaApp, skipOffstage: false);
      await _revealHome(tester, find.text('Music'));
      await tap(find.text('Music'));
      // A new host could restore the queue, but it would lose the open album.
      await tap(find.text('Clouds'));
      await tap(find.byTooltip('Repeat off'));
      await tap(find.byTooltip('Repeat all'));
      final host = tester.state(music);
      void checkMusic({bool visible = true}) {
        expect(music, findsOneWidget);
        expect(tester.state(music), same(host));
        expect(tester.widget<MusicScreen>(music).visible, visible);
        expect(api.stopped, 0);
        if (visible) {
          expect(find.byTooltip('Collection options'), findsOneWidget);
          expect(find.text('River · Clouds'), findsOneWidget);
          expect(find.byTooltip('Repeat one'), findsOneWidget);
        }
      }

      checkMusic();
      await picker();
      expect(tester.widget<FilterChip>(choice('music')).selected, isTrue);
      await tap(choice('learning'));
      final saveButton = find.ancestor(
        of: save,
        matching: find.byWidgetPredicate((w) => w is FilledButton),
      );
      expect(tester.widget<FilledButton>(saveButton).onPressed, isNull);

      expect(choice('markets'), findsNothing);
      expect(choice('forecasts'), findsNothing);
      expect(choice('mind'), findsNothing);
      const additions = ['cinema', 'projects', 'careers'];
      for (final (index, id) in additions.indexed) {
        if (index != 0) await tap(find.byTooltip('Edit workspace'));
        await tap(choice(id));
        expect(find.text('${index + 2} / 4'), findsOneWidget);
        if (index == 2) {
          expect(
            tester.widget<FilterChip>(choice('learning')).onSelected,
            isNull,
          );
        }
        await tap(save);
        expect(find.byTooltip('Close split'), findsOneWidget);
        expect(cinema, findsOneWidget);
        expect(find.text('Cinema PIN'), findsOneWidget);
        expect(module('projects'), index >= 1 ? findsOneWidget : findsNothing);
        expect(module('careers'), index == 2 ? findsOneWidget : findsNothing);
        checkMusic();
      }

      final movie = tester.state(cinema);
      final projects = find.byTooltip('Move Projects');
      final lab = find.byTooltip('Move Work Lab');
      final from = tester.getCenter(projects);
      final to = tester.getCenter(lab);
      final projectsRect = tester.getRect(module('projects'));
      final labRect = tester.getRect(module('careers'));
      await tester.drag(projects, to - from, kind: PointerDeviceKind.mouse);
      await tester.pumpAndSettle();
      expect(tester.getCenter(projects), to);
      expect(tester.getCenter(lab), from);
      expect(tester.getRect(module('projects')), labRect);
      expect(tester.getRect(module('careers')), projectsRect);
      checkMusic();

      await tap(find.byTooltip('Switch pane · F6'));
      await tap(find.byTooltip('Minimize Music'));
      checkMusic(visible: false);
      expect(find.byTooltip('Minimize Music'), findsNothing);
      await tester.tap(find.byTooltip('Show Music'));
      // The same tab also handles double-click to expand.
      await tester.pump(kDoubleTapTimeout);
      await tester.pumpAndSettle();
      checkMusic();

      final size = tester.getSize(find.byType(CinemaApp));
      await tap(find.byTooltip('Expand Cinema'));
      expect(
        tester.getSize(find.byType(CinemaApp)).width,
        greaterThan(size.width),
      );
      expect(tester.state(cinema), same(movie));
      checkMusic(visible: false);
      await tap(find.byTooltip('Restore Cinema'));
      expect(tester.getSize(find.byType(CinemaApp)), size);
      expect(tester.state(cinema), same(movie));
      expect(module('projects'), findsOneWidget);
      expect(module('careers'), findsOneWidget);
      checkMusic();

      await tap(find.byTooltip('Close split'));
      expect(find.byTooltip('Close split'), findsNothing);
      expect(find.text('Cinema PIN'), findsNothing);
      expect(module('projects'), findsNothing);
      expect(module('careers'), findsNothing);
      checkMusic();
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
  testWidgets(
    'Windows keeps one sidebar and live Cinema controls through Finance recheck',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(1630, 960);
      addTearDown(tester.view.reset);
      FlutterSecureStorage.setMockInitialValues({});
      final api = _HomeApi();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      api.launchApp!('cinema');
      await tester.pumpAndSettle();
      final host = tester.state(find.byType(CinemaApp));
      var toggles = 0;
      api.cinemaStrip.value = (
        title: 'Private test film',
        playing: true,
        preview: const SizedBox(width: 80),
        toggle: () {
          if (host.mounted) toggles++;
        },
        close: () {
          if (host.mounted) api.cinemaStrip.value = null;
        },
      );
      api.launchApp!('finance');
      await tester.pump();
      await tester.pumpAndSettle();
      expect(host.mounted, isTrue);
      expect(find.byType(NavigationRail), findsNothing);
      expect(find.text('Switch apps'), findsOneWidget);
      expect(find.text('Activity'), findsOneWidget);
      expect(find.byTooltip('Pause Cinema'), findsOneWidget);
      final grip = find.byTooltip('Drag to move · Double-click to reset');
      final initial = tester.getCenter(grip);
      await tester.drag(grip, const Offset(-260, -210));
      await tester.pumpAndSettle();
      expect(tester.getCenter(grip).dy, lessThan(initial.dy - 120));
      await tester.tap(find.byTooltip('Minimize'));
      await tester.pumpAndSettle();
      expect(find.text('Private test film'), findsNothing);
      await tester.tap(find.byTooltip('Pause Cinema'));
      await tester.tap(find.byTooltip('Expand'));
      await tester.pumpAndSettle();
      expect(find.text('Private test film'), findsOneWidget);
      expect(toggles, 1);
      await tester.tap(find.text('Activity'));
      await tester.pumpAndSettle();
      expect(find.text('Activity'), findsWidgets);
      await tester.tap(find.byTooltip('Collapse sidebar'));
      await tester.pump(const Duration(milliseconds: 120));
      await tester.pumpAndSettle();
      expect(find.text('Switch apps'), findsNothing);
      await tester.tap(find.text('Private test film'));
      await tester.pumpAndSettle();
      expect(tester.state(find.byType(CinemaApp)), same(host));
      api.launchApp!('finance');
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Close Cinema'));
      await tester.pumpAndSettle();
      expect(find.byTooltip('Close Cinema'), findsNothing);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );

  testWidgets(
    'Windows keeps the Shield sidebar and restores screen capture after leaving Mesh',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(1280, 820));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      FlutterSecureStorage.setMockInitialValues({});
      const bridge = MethodChannel('lifeos/mesh-privacy');
      final actions = <String>[];
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(bridge, (
        call,
      ) async {
        actions.add(call.method);
        return true;
      });
      addTearDown(
        () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          bridge,
          null,
        ),
      );
      await tester.pumpWidget(LifeOSApp(api: _HomeApi()));
      await tester.pumpAndSettle();
      expect(find.byTooltip('Toggle sidebar · Ctrl+B'), findsNothing);
      expect(actions, isEmpty);
      await tester.enterText(find.byType(TextField), 'mesh');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      // The native guard must resolve before PrivateModule can request access.
      for (var i = 0; i < 12 && find.text('Mesh PIN').evaluate().isEmpty; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(actions, ['protect']);
      expect(find.text('Mesh PIN'), findsOneWidget);
      expect(find.text('Switch apps'), findsOneWidget);
      expect(find.byTooltip('Books · Ctrl+2'), findsNothing);
      await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      await tester.pumpAndSettle();
      expect(
        find.descendant(
          of: find.byType(Dialog),
          matching: find.text('Switch apps'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: find.byType(Dialog),
          matching: find.byTooltip('Mini apps'),
        ),
        findsOneWidget,
      );
      final search = find.descendant(
        of: find.byType(Dialog),
        matching: find.byType(TextField),
      );
      expect(search, findsOneWidget);
      await tester.enterText(search, 'academy');
      await tester.pump();
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await tester.pumpAndSettle();
      await _expectAcademyGate(tester);
      expect(actions, ['protect', 'release']);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );
  testWidgets(
    'Home searches with one preference read and launches a single match',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(320, 740));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      FlutterSecureStorage.setMockInitialValues({});
      final api = _HomeApi();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      expect(await tester.binding.handlePopRoute(), isTrue);
      await tester.pumpAndSettle();
      expect(find.byType(TextField), findsOneWidget);
      expect(api.preferenceReads, 1);
      await tester.enterText(find.byType(TextField), 'not-an-app');
      await tester.pumpAndSettle();
      expect(find.text('No matching apps.'), findsOneWidget);
      await tester.tap(find.byIcon(Icons.clear));
      await tester.pumpAndSettle();
      await _revealHome(tester, find.text('Music'));
      expect(find.text('Music'), findsOneWidget);
      await _revealHome(tester, find.byType(TextField), above: true);
      await tester.enterText(find.byType(TextField), 'academy');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await tester.pumpAndSettle();
      await _expectAcademyGate(tester);
      expect(api.stateRequests, isEmpty);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Music ignores Android Back and keeps its session when switching apps',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(360, 780));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      const bridge = MethodChannel('lifeos/cinema');
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        bridge,
        (_) async => null,
      );
      addTearDown(
        () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          bridge,
          null,
        ),
      );
      FlutterSecureStorage.setMockInitialValues({});
      final api = _HomeApi();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      await _revealHome(tester, find.text('Music'));
      await tester.tap(find.text('Music'));
      await tester.pumpAndSettle();
      expect(find.text('Evening Lights'), findsOneWidget);
      final grid = find.byTooltip('App library');
      expect(tester.getCenter(grid).dx, greaterThan(300));
      expect(tester.getCenter(grid).dy, greaterThan(680));
      await tester.tap(find.text('Clouds'));
      await tester.pumpAndSettle();
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(find.byTooltip('Collection options'), findsOneWidget);
      expect(find.text('Home'), findsNothing);
      for (final phase in [
        AppLifecycleState.inactive,
        AppLifecycleState.hidden,
        AppLifecycleState.paused,
        AppLifecycleState.hidden,
        AppLifecycleState.inactive,
        AppLifecycleState.resumed,
      ]) {
        tester.binding.handleAppLifecycleStateChanged(phase);
        await tester.pump(const Duration(seconds: 3));
        expect(api.stopped, 0);
      }
      await tester.pumpAndSettle();
      expect(find.byTooltip('Collection options'), findsOneWidget);
      await tester.tap(grid);
      await tester.pumpAndSettle();
      expect(find.byTooltip('Favorite Music'), findsOneWidget);
      await tester.enterText(find.byType(TextField).last, 'academy');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await tester.pumpAndSettle();
      await _expectAcademyGate(tester);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(find.text('Academy PIN'), findsOneWidget);
      await tester.tap(grid);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Music'));
      await tester.pumpAndSettle();
      expect(find.byTooltip('Collection options'), findsOneWidget);
      expect(api.stateRequests, isEmpty);
      expect(api.stopped, 0);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Home favorites persist across a focus change without opening Finance',
    (tester) async {
      FlutterSecureStorage.setMockInitialValues({});
      final api = _HomeApi();
      await tester.pumpWidget(LifeOSApp(api: api));
      await tester.pumpAndSettle();
      await _revealHome(tester, find.byTooltip('Favorite Music'));
      await tester.tap(find.byTooltip('Favorite Music'));
      await tester.pumpAndSettle();
      await _revealHome(tester, find.text('Favorites'), above: true);
      expect(find.text('Favorites'), findsOneWidget);
      expect(api.stars, contains('music'));
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await tester.pump();
      expect(api.obscured.value, false);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      await _revealHome(tester, find.byTooltip('Unfavorite Music'));
      await tester.tap(find.byTooltip('Unfavorite Music'));
      await tester.pumpAndSettle();
      expect(api.stars, isEmpty);
      expect(api.stateRequests, isEmpty);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  testWidgets('Music accepts one link and refreshes after import', (
    tester,
  ) async {
    bool added = false, refreshed = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () => showYouTube(
                context,
                music: true,
                valid: () => true,
                refresh: () async {
                  refreshed = true;
                },
                send: (body) async {
                  if (body['op'] == 'add') {
                    added = body['url'] == 'https://youtu.be/example0001';
                    return {};
                  }
                  return {
                    'enabled': true,
                    'jobs': [
                      if (added)
                        {
                          'title': 'Recording',
                          'id': 'abc',
                          'total': 1,
                          'done': 1,
                          'skipped': 0,
                          'failed': 0,
                          'status': 'complete',
                          'error': '',
                        },
                    ],
                  };
                },
              ),
              child: const Text('Link'),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('Link'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byType(TextField),
      'https://youtu.be/example0001',
    );
    await tester.tap(find.text('Import MP3'));
    await tester.pumpAndSettle();
    expect(added && refreshed, true);
    expect(find.text('Recording'), findsOneWidget);
  });
}
