import 'dart:async';

import 'package:lifeos/api.dart';
import 'package:lifeos/narration.dart';
import 'package:lifeos/narration_pack.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:just_audio/just_audio.dart';

class _Player extends Fake implements AudioPlayer {
  final events = StreamController<PlayerState>.broadcast();
  final clips = <String>[];
  int starts = 0;
  bool disposed = false;
  @override
  bool playing = false;
  @override
  ProcessingState processingState = ProcessingState.idle;
  @override
  Stream<PlayerState> get playerStateStream => events.stream;
  @override
  Duration get duration => const Duration(seconds: 4);
  @override
  Duration get position => Duration.zero;
  @override
  Stream<Duration> get positionStream =>
      Stream.value(const Duration(milliseconds: 50));

  void publish() => events.add(PlayerState(playing, processingState));
  void finish() {
    processingState = ProcessingState.completed;
    publish();
  }

  @override
  Future<void> dispose() async {
    disposed = true;
    playing = false;
    await events.close();
  }

  @override
  Future<void> setSpeed(double speed) async {}

  @override
  Future<Duration?> setFilePath(
    String filePath, {
    Duration? initialPosition,
    bool preload = true,
    dynamic tag,
  }) async {
    clips.add(filePath);
    processingState = ProcessingState.ready;
    publish();
    return const Duration(seconds: 4);
  }

  @override
  Future<void> pause() async {
    playing = false;
    publish();
  }

  @override
  Future<void> play() async {
    playing = true;
    starts++;
    publish();
  }
}

void main() {
  late LedgerApi api;
  late List<_Player> players;
  setUp(() {
    FlutterSecureStorage.setMockInitialValues({
      'lifeos.listen.settings': '{"saver":true, "voice":"instant"}',
    });
    api = LedgerApi()
      ..origin = 'https://fixture.invalid'
      ..token = 'fixture';
    players = [];
    narrationPlayerFactory = () {
      final player = _Player();
      players.add(player);
      return player;
    };
    narrationClipLoader = (line) async => line;
  });
  tearDown(() {
    api.audioStrip.value?.close();
    narrationPlayerFactory = null;
    narrationClipLoader = null;
  });

  Widget reader({
    String title = 'Example',
    bool restricted = false,
    bool preview = false,
  }) => MaterialApp(
    home: Scaffold(
      body: ListView.builder(
        itemCount: 50,
        itemExtent: 100,
        itemBuilder: (_, i) => i == 0
            ? Listen(
                api: api,
                app: 'learning',
                title: title,
                restricted: restricted,
                preview: preview,
                text: 'The first passage is here. The second passage is here.',
              )
            : Text('Row $i'),
      ),
    ),
  );

  Future<void> open(
    WidgetTester tester, {
    String title = 'Example',
    bool restricted = false,
    bool preview = false,
  }) async {
    await tester.pumpWidget(
      reader(title: title, restricted: restricted, preview: preview),
    );
    await tester.tap(find.text(preview ? 'Preview voice' : 'Listen'));
    await tester.pump();
    await tester.pump();
  }

  testWidgets('Voice, speed and privacy stay visible on a narrow screen', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: 288,
              child: SingleChildScrollView(
                child: NarrationSettings(api: api, voiceInventory: const {}),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('English voice'), findsOneWidget);
    expect(find.text('Preview voice'), findsOneWidget);
    expect(find.text('Where to generate audio'), findsOneWidget);
    expect(find.text('Save battery'), findsNothing);
    await tester.tap(find.text('1.25\u00d7'));
    await tester.pumpAndSettle();
    expect((await voicePreferences())['speed'], 1.25);
    final battery = find.text('Battery and storage');
    await tester.ensureVisible(battery);
    await tester.tap(battery);
    await tester.pumpAndSettle();
    expect(find.text('Save battery'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'Lazy scrolling, new workspace and background keep one player and advance passages',
    (tester) async {
      await open(tester);
      final player = players.single;
      expect(player.playing, isTrue);
      expect(player.clips.single, 'The first passage is here.');
      await tester.drag(find.byType(ListView), const Offset(0, -1800));
      await tester.pumpAndSettle();
      expect(find.byType(Listen, skipOffstage: false), findsNothing);
      expect(player.disposed, isFalse);
      api.changeAccess(switching: true);
      await tester.pumpWidget(const SizedBox());
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      player.finish();
      await tester.pump();
      expect(player.clips.last, 'The second passage is here.');
      expect(player.starts, 2);
      api.audioStrip.value!.toggle();
      await tester.pump();
      expect(player.playing, isFalse);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpWidget(reader());
      expect(find.byTooltip('Resume'), findsOneWidget);
      await tester.tap(find.byTooltip('Resume'));
      await tester.pump();
      expect(players.single, same(player));
      expect(player.starts, 3);
      player.finish();
      await tester.pumpAndSettle();
      expect(player.disposed, isTrue);
      expect(api.audioStrip.value, isNull);
    },
  );

  testWidgets(
    'Pause during preparation survives a late clip, explicit close cannot restart',
    (tester) async {
      final pending = Completer<String>();
      narrationClipLoader = (_) => pending.future;
      await open(tester);
      final strip = api.audioStrip.value!;
      expect(strip.playing, isTrue);
      strip.toggle();
      pending.complete('ready');
      await tester.pump();
      expect(players.single.clips, ['ready']);
      expect(players.single.starts, 0);
      api.audioStrip.value!.toggle();
      await tester.pump();
      expect(players.single.starts, 1);
      strip.close();
      strip.toggle();
      await tester.pumpAndSettle();
      expect(players.single.disposed, isTrue);
      expect(api.audioStrip.value, isNull);
    },
  );

  testWidgets(
    'Switching sources supersedes an in-flight clip, even with stale controls',
    (tester) async {
      final pending = Completer<String>();
      narrationClipLoader = (_) => pending.future;
      await open(tester);
      final first = api.audioStrip.value!;
      narrationClipLoader = (text) async => text;
      await open(tester, title: 'Next');
      first.close();
      first.toggle();
      pending.complete('stale');
      await tester.pump();
      expect(players.first.disposed, isTrue);
      expect(players.first.starts, 0);
      expect(players.last.starts, 1);
      expect(api.audioStrip.value!.title, 'Next');
      api.changeAccess();
      await tester.pumpAndSettle();
      expect(players.last.disposed, isTrue);
      expect(api.audioStrip.value, isNull);
    },
  );

  testWidgets(
    'Restricted content, voice previews and logout never leave stale playback',
    (tester) async {
      await open(tester, restricted: true);
      expect(api.audioStrip.value!.title, 'Private reading');
      api.changeAccess(switching: true);
      await tester.pumpAndSettle();
      expect(players.single.disposed, isTrue);
      await open(tester, preview: true);
      await tester.pumpWidget(const SizedBox());
      expect(players.last.disposed, isTrue);
      await open(tester);
      api.token = '';
      await tester.pumpAndSettle();
      expect(api.audioStrip.value, isNull);
      expect(players.last.disposed, isTrue);
    },
  );
}
