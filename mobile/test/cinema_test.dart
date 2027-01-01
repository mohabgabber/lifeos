import 'dart:convert';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart'
    show
        CinemaApp,
        confirmCinemaRemoval,
        cinemaCaptionClock,
        cinemaFolders,
        cinemaDiscover,
        cinemaShelves,
        cinemaCaptionOverlay,
        cinemaPreferredCaption,
        cinemaValidChapters,
        cinemaSequence,
        cinemaEpisodeLine,
        cinemaNextEpisodes,
        CinemaTransferQueue,
        cinemaDownloadInventory,
        CinemaDownloadRow;
import 'package:flutter/services.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  test('Only ordered chapters inside the playing duration are actionable', () {
    const duration = Duration(seconds: 60);
    const intro = {'name': 'Intro', 'seconds': 0};
    const main = {'name': 'Main', 'seconds': 30};
    expect(cinemaValidChapters([intro, main], duration), isTrue);
    for (final other in [0, -1, 61, double.nan]) {
      expect(
        cinemaValidChapters([
          intro,
          {'name': 'Main', 'seconds': other},
        ], duration),
        isFalse,
      );
    }
    expect(cinemaValidChapters([main, intro], duration), isFalse);
    expect(cinemaValidChapters([intro], Duration.zero), isFalse);
  });

  test('Subtitle selection falls back to the second language and respects manual control', () {
    final movie = <String, dynamic>{
      'metadata': {
        'captions': ['a', 'b'],
      },
      'tracks': {'a': 'eng', 'b': 'ara'},
    };
    final options = <String, dynamic>{
      'primary': 'deu',
      'secondary': 'ara',
      'auto': true,
    };
    expect(cinemaPreferredCaption(movie, options, null), 'b');
    expect(cinemaPreferredCaption(movie, options, 'eng'), 'a');
    options['auto'] = false;
    expect(cinemaPreferredCaption(movie, options, null), isNull);
  });
  test(
    'Offline subtitle choices are isolated by cut and preserve progress',
    () {
      final progress = <String, dynamic>{
        'captionCut': 'a',
        'captionEdited': 5,
        'position': 300,
        'timing': {
          'x': {'offset': 2},
        },
      };
      final movie = <String, dynamic>{
        'metadata': {
          'captions': ['x', 'y'],
        },
        'progress': progress,
      };
      final edit = <String, dynamic>{
        'captionCut': 'b',
        'captionEdited': 6,
        'caption': 'off',
      };
      expect(cinemaCaptionOverlay(movie, edit), false);
      edit['captionCut'] = 'a';
      edit['captionEdited'] = 4;
      expect(cinemaCaptionOverlay(movie, edit), false);
      edit['captionEdited'] = 7;
      expect(cinemaCaptionOverlay(movie, edit), true);
      expect(progress['caption'], 'off');
      expect(progress['position'], 300);
      edit['timing'] = {
        'missing': {'offset': -1},
      };
      expect(cinemaCaptionOverlay(movie, edit), false);
      expect(progress['timing']['x']['offset'], 2);
    },
  );
  test('Discovery avoids repeating the same file in algorithmic shelves', () {
    final videos = <Json>[
      for (var i = 0; i < 12; i++)
        {
          'id': 'movie-$i',
          'metadata': {'title': 'Title $i', 'kind': 'Film', 'genre': 'Drama'},
          'progress': {
            if (i == 0) 'playedAt': '2026-09-01T00:00:00Z',
            'watched': i == 0,
            'position': 0,
          },
        },
      {
        'id': 'private',
        'metadata': {'title': 'Personal', 'kind': 'Home video'},
        'progress': {},
      },
    ];
    final available = cinemaDiscover(videos, []);
    final rows = cinemaShelves(
      available.picks,
      available.recent,
      videos,
      [],
      0,
    );
    final ids = [
      for (final pick in [
        ...rows.related,
        ...rows.suggested,
        ...rows.films,
        ...rows.episodes,
      ])
        pick.target['id'],
    ];
    expect(ids.toSet().length, ids.length);
    expect(ids, isNot(contains('private')));
    expect(ids, isNot(contains(available.picks.first.target['id'])));
    expect(rows.related, isNotEmpty);
    expect(rows.films, isNotEmpty);
  });
  testWidgets('Deleting a hidden video needs one clear confirmation', (
    tester,
  ) async {
    bool? result;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (ctx) => TextButton(
            onPressed: () async {
              result = await confirmCinemaRemoval(ctx, 'delete');
            },
            child: const Text('Open'),
          ),
        ),
      ),
    );
    for (final approve in [false, true]) {
      await tester.tap(find.text('Open'));
      await tester.pumpAndSettle();
      expect(find.text('Delete this video?'), findsOneWidget);
      expect(find.textContaining('server immediately'), findsOneWidget);
      expect(find.textContaining('share'), findsNothing);
      expect(find.text('Remove'), findsNothing);
      await tester.tap(find.text(approve ? 'Delete' : 'Cancel'));
      await tester.pumpAndSettle();
      expect(result, approve);
      expect(find.byType(AlertDialog), findsNothing);
    }
  });
  test(
    'Android reads the same cue at the delayed presentation time as web',
    () {
      const cue = Duration(seconds: 12);
      for (final ms in [-1250, 0, 250, 1500]) {
        final screenTime = cue + Duration(milliseconds: ms);
        expect(screenTime + cinemaCaptionClock(ms / 1000), cue);
      }
    },
  );
  testWidgets(
    'Episode details keep the dock and let a tab leave search or settings',
    (tester) async {
      tester.view.physicalSize = const Size(360, 780);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final video = <String, dynamic>{
        'id': 'pilot',
        'created': '2026-01-01',
        'state': 'ready',
        'purpose': 'video',
        'owned': true,
        'size': 512,
        'metadata': {'title': 'North S01E01', 'kind': 'Film', 'age': 18},
        'progress': {'watched': false, 'position': 60, 'duration': 1800},
      };
      final group = <String, dynamic>{
        'id': 'north',
        'type': 'Series',
        'name': 'North',
        'items': ['pilot'],
        'revision': 1,
        'slots': {
          'pilot': {'season': 1, 'episode': 1},
        },
      };
      final api =
          LedgerApi(
              client: MockClient((req) async {
                final body = switch (req.url.pathSegments.last) {
                  'access' => {'age': 18, 'quotaMB': 1024, 'members': <Json>[]},
                  'library' => {
                    'device': 'phone',
                    'used': 512,
                    'shelves': [group],
                    'items': [video],
                  },
                  _ => <String, dynamic>{},
                };
                return http.Response(jsonEncode(body), 200);
              }),
            )
            ..origin = 'https://home.example'
            ..token = 'session';
      await tester.pumpWidget(
        MaterialApp(
          home: CinemaApp(
            api: api,
            exit: () async {},
            logout: () async {},
            clear: null,
          ),
        ),
      );
      await tester.pumpAndSettle();
      final bar = find.byType(NavigationBar);
      expect(bar, findsOneWidget);
      final top = tester.getTopLeft(bar).dy;
      final field = find.byType(TextField);
      await tester.enterText(field, 'North');
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More options').first);
      await tester.pumpAndSettle();
      expect(find.textContaining('S1 E1 · Series'), findsOneWidget);
      expect(find.byType(NavigationDestination), findsNWidgets(5));
      expect(find.byTooltip('App library'), findsOneWidget);
      expect(tester.getTopLeft(bar).dy, top);
      await tester.tap(find.byIcon(Icons.folder_outlined).last);
      await tester.pumpAndSettle();
      expect(tester.widget<NavigationBar>(bar).selectedIndex, 2);
      expect(find.text('Search results'), findsNothing);
      expect(find.text('North'), findsOneWidget);
      await tester.tap(find.byTooltip('Cinema settings'));
      await tester.pumpAndSettle();
      expect(find.byType(NavigationDestination), findsNWidgets(5));
      await tester.tap(find.byIcon(Icons.movie_outlined).last);
      await tester.pumpAndSettle();
      expect(tester.widget<NavigationBar>(bar).selectedIndex, 1);
      expect(find.text('Cinema PIN'), findsNothing);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
  );

  test('Movies are promoted separately and editions do not repeat', () {
    final items = <Json>[
      for (final id in ['a', 'b', 'c'])
        {
          'id': id,
          'metadata': {'title': id, 'kind': 'Film'},
          'progress': {'watched': false, 'position': 0},
        },
    ];
    final g = <String, dynamic>{
      'type': 'Movie franchise',
      'name': 'Films',
      'id': 'f',
      'items': ['a', 'b', 'c'],
      'slots': {
        'a': {'part': 1},
        'b': {'part': 1},
        'c': {'part': 2},
      },
    };
    expect(cinemaDiscover(items, [g]).picks.length, 2);
    expect(cinemaSequence(items, g, items[1]).map((x) => x['id']), ['b', 'c']);
  });

  test(
    'Discover promotes each collection once and follows its saved order',
    () {
      Json video(
        String id, {
        bool episode = true,
        int position = 0,
        int day = 1,
      }) => {
        'id': id,
        'metadata': {'title': id, 'kind': episode ? 'Episode' : 'Film'},
        'progress': {
          'playedAt': '2026-09-0${day}T00:00:00Z',
          'position': position,
          'watched': false,
        },
      };
      final all = [
        video('a', position: 45),
        video('b', position: 15, day: 4),
        video('c'),
        video('film', episode: false),
        video('orphan'),
      ];
      final groups = <Json>[
        {
          'id': 'show',
          'name': 'Blue',
          'items': ['a', 'b', 'c'],
          'revision': 2,
          'hasCover': true,
        },
      ];
      final list = cinemaDiscover(all, groups);
      expect(list.picks.map((x) => x.title), ['Blue', 'film']);
      final rows = cinemaShelves(list.picks, list.recent, all, [], 0);
      expect(rows.episodes.map((p) => p.target['id']), contains('orphan'));
      expect(rows.films.map((p) => p.target['id']), isNot(contains('orphan')));
      expect(list.picks.first.target['id'], 'b');
      expect(list.picks.first.group!['hasCover'], true);
      expect(list.picks.first.serial, true);
      expect(list.picks.last.serial, false);
      all[1]['progress']['duration'] = 1365;
      groups.first['slots'] = {
        'b': {'season': 3, 'episode': 8},
      };
      expect(list.picks.first.slotLabel, 'S3 E8');
      expect(list.picks.first.runtime, '23 min left');
      all[1]['progress']['watched'] = true;
      expect(cinemaDiscover(all, groups).picks.first.target['id'], 'c');
      final lone = video('Pilot S01E01');
      expect(cinemaFolders([lone], []).single['name'], 'Pilot');
    },
  );
  test('Cinema lists manual imports once and respects an explicit collection order', () {
    Json episode(String id, String title) => {
      'id': id,
      'metadata': {
        'title': title,
        'series': 'Reels',
        'collection': ' Reels ',
        'folder': 'Reels/Season1',
      },
    };
    final items = [episode('a', 'Reels S01E10'), episode('b', 'Reels S01E02')];
    final manual = cinemaFolders(items, []);
    expect(manual.single['items'], ['b', 'a']);
    final saved = cinemaFolders(items, [
      {
        'id': 'one',
        'revision': 1,
        'name': 'Holiday',
        'items': ['a', 'b'],
      },
    ]);
    expect(saved.single['name'], 'Holiday');
    expect(saved.single['items'], ['a', 'b']);
  });

  test('Cinema restores only authorized, complete blocks and batches large libraries', () async {
    const channel = MethodChannel('lifeos/cinema');
    TestWidgetsFlutterBinding.ensureInitialized();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    int calls = 0;
    const size = 5 * 1048576;
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls++;
      expect(call.method, 'cinemaDownloads');
      final Map sizes = call.arguments['videos'];
      expect(sizes.length, lessThanOrEqualTo(128));
      expect(
        sizes.keys.every((id) => RegExp('^[0-9a-f]{64}\$').hasMatch(id)),
        isTrue,
      );
      if (calls != 1) return {};
      final names = sizes.keys.toList();
      return {
        names[0]: size,
        names[1]: 1048576,
        names[2]: 0,
        names[3]: 1048577,
        names[4]: size + 1,
        'unknown': size,
      };
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final movies = <Json>[
      for (int i = 0; i < 260; i++) {'id': 'film-$i', 'size': size},
    ];
    final found = await cinemaDownloadInventory('scope', movies, () => true);
    expect(calls, 3);
    expect(found.ready, {'film-0'});
    expect(found.partial, {'film-1': 1048576, 'film-2': 0});
    calls = 0;
    final ended = await cinemaDownloadInventory(
      'scope',
      movies,
      () => calls == 0,
    );
    expect(ended.ready, isEmpty);
    expect(ended.partial, isEmpty);
    expect(calls, 1);
  });
  testWidgets(
    'A compact Cinema download can pause, resume or remove the local copy',
    (tester) async {
      final actions = <String>[];
      Future<void> draw(bool active) async {
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: SingleChildScrollView(
                child: SizedBox(
                  width: 292,
                  child: CinemaDownloadRow(
                    title: 'Sample movie',
                    total: 8 * 1048576,
                    received: 2 * 1048576,
                    active: active,
                    pause: () => actions.add('pause'),
                    resume: () => actions.add('resume'),
                    remove: () => actions.add('remove'),
                  ),
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
      }

      await draw(true);
      expect(
        tester
            .widget<LinearProgressIndicator>(
              find.byType(LinearProgressIndicator),
            )
            .value,
        .25,
      );
      await tester.tap(find.text('Pause download'));
      expect(find.text('Remove partial copy'), findsNothing);
      await draw(false);
      await tester.tap(find.text('Resume download'));
      await tester.tap(find.text('Remove partial copy'));
      expect(actions, ['pause', 'resume', 'remove']);
      expect(tester.takeException(), isNull);
    },
  );
  testWidgets('A download becomes a private collection without a review step', (
    tester,
  ) async {
    int calls = 0;
    Json? result;
    final job = <String, dynamic>{
      'name': 'Summer',
      'hashString': 'example',
      'status': 4,
      'percentDone': 0.25,
      'metadataPercentComplete': 1,
      'queuePosition': 0,
      'leftUntilDone': 8888888,
      'rateDownload': 100000,
      'rateUpload': 1200,
      'error': 0,
    };
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () async {
                result = await showModalBottomSheet<Json>(
                  context: context,
                  isScrollControlled: true,
                  builder: (_) => CinemaTransferQueue(
                    initial: [job],
                    valid: () => true,
                    refresh: () async {
                      calls++;
                      return [
                        {
                          ...job,
                          'status': 0,
                          'ready': true,
                          'leftUntilDone': 0,
                          'percentDone': 1,
                          'collection': 'private-id',
                          'phase': calls == 1 ? 'adding' : 'done',
                          'imported': calls == 1 ? 0 : 2,
                        },
                      ];
                    },
                  ),
                );
              },
              child: const Text('Open'),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('Open'));
    await tester.pumpAndSettle();
    expect(find.textContaining('About 2 min'), findsOneWidget);
    expect(find.text('Review videos'), findsNothing);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump(const Duration(seconds: 7));
    expect(calls, 0);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Review videos'), findsNothing);
    expect(find.textContaining('Adding videos'), findsOneWidget);
    await tester.pump(const Duration(seconds: 7));
    expect(calls, 2);
    await tester.tap(find.text('View collection'));
    await tester.pumpAndSettle();
    expect(result, {'collection': 'private-id'});
    await tester.pump(const Duration(seconds: 7));
    expect(calls, 2);
  });
  test('Cinema follows numbered series once per edition slot and prefers unfinished progress', () {
    Json ep(
      String id,
      int season,
      int n, {
      String series = 'Lake',
      String cut = 'A',
      bool watched = false,
    }) => {
      'id': id,
      'metadata': {
        'season': season,
        'episode': n,
        'series': series,
        'edition': cut,
      },
      'progress': <String, dynamic>{
        'watched': watched,
        'position': 0,
        'playedAt': watched ? '2026-12-15T18:00:00Z' : null,
      },
    };
    final a = ep('first', 1, 1, watched: true);
    final b = ep('second', 1, 2);
    final c = ep('new season', 2, 1);
    final other = ep('different cut', 1, 2, cut: 'B');
    final items = [
      other,
      c,
      ep('extra', 1, 0),
      ep('film', 1, 1, series: ''),
      b,
      ep('unrelated', 2, 4, series: 'Forest'),
      a,
    ];
    expect(cinemaEpisodeLine(items, a), [a, b, c]);
    expect(cinemaEpisodeLine(items, other), [a, other, c]);
    expect(cinemaNextEpisodes(items), [b]);
    b['progress']['position'] = 22;
    expect(cinemaNextEpisodes(items), isEmpty);
    b['progress'] = {
      'watched': true,
      'position': 0,
      'playedAt': '2026-12-16T10:00:00Z',
    };
    expect(cinemaNextEpisodes(items), [c]);
    c['progress'] = {'watched': true, 'position': 0};
    expect(cinemaNextEpisodes(items), isEmpty);
  });

  test('Cinema credentials never follow an untrusted playback path', () {
    final api = LedgerApi()..origin = 'https://home.example';
    final path = '/api/v1/cinema/play/${'x' * 43}';
    expect(api.cinemaUri(path).host, 'home.example');
    for (final other in [
      'https://other.example/media',
      '//other.example/clip',
      '$path/..',
      '$path?grant=test',
      '/api/app.apk',
    ]) {
      expect(() => api.cinemaUri(other), throwsA(isA<ApiFailure>()));
    }
  });
  test('Cinema scope is attached to the current request only', () async {
    final headers = <Map<String, String>>[];
    final api =
        LedgerApi(
            client: MockClient((r) async {
              headers.add(r.headers);
              expect(r.url.path, '/api/v1/cinema/library');
              expect(r.url.query, isEmpty);
              return http.Response('{"items":[]}', 200);
            }),
          )
          ..origin = 'https://home.example'
          ..token = 'session';
    await api.cinema('library', grant: 'ephemeral');
    await api.cinema('library');
    expect(headers.first['x-cinema-grant'], 'ephemeral');
    expect(headers.last['x-cinema-grant'], isNull);
    expect(headers.first['x-cinema-scope'], 'personal');
    expect(headers.last['x-cinema-scope'], 'library');
  });
}
