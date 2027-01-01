import 'package:lifeos/api.dart';
import 'package:lifeos/music.dart';
import 'package:lifeos/youtube.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

class _Locked extends LedgerApi {
  final paths = <String>[];
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    paths.add(path);
    return path == 'v1/music/access'
        ? {'locked': true, 'pinEnabled': true}
        : {};
  }
}

class _DesktopLibrary extends LedgerApi {
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/music/access') {
      return {
        'member': 'demo',
        'device': 'desktop',
        'restricted': false,
        'expiresAt': DateTime.now()
            .toUtc()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/music/library') {
      return {
        'items': [
          for (int i = 0; i < 12; i++)
            <String, dynamic>{
              'id': 'track$i',
              'kind': 'track',
              'created': '2026-06-12T10:10:00Z',
              'data': <String, dynamic>{
                'title': 'Recording $i',
                'artist': 'River $i',
                'album': 'Blue $i',
                'duration': 200,
              },
              'files': {
                'original': {
                  'id': 'file$i',
                  'checksum': i < 2 ? 'same' : 'copy$i',
                  'size': 1250000,
                },
              },
            },
        ],
        'queue': {
          'ids': ['track0', 'track1'],
          'index': 0,
          'position': 35.0,
          'shuffle': false,
          'repeat': 'off',
        },
        'used': 0,
      };
    }
    return {};
  }
}

class _FavoritesLibrary extends _DesktopLibrary {
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/music/progress' && body['event'] == 'favorite') {
      return {'data': body['progress']};
    }
    if (path == 'v1/music/radio') return {'stations': [], 'jobs': []};
    final response = await super.post(path, body, key: key);
    if (path == 'v1/music/library') {
      response['items'] = [
        ...response['items'] as List,
        for (final kind in ['episode', 'station'])
          for (final i in [1, 2])
            <String, dynamic>{
              'kind': kind,
              'id': '$kind$i',
              'created': '2026-06-10T10:10:00Z',
              'data': <String, dynamic>{'title': '$kind $i'},
            },
        for (final id in ['track2', 'episode1', 'station1'])
          <String, dynamic>{
            'kind': 'progress',
            'parent': id,
            'data': <String, dynamic>{'favorite': true},
          },
      ];
    }
    return response;
  }
}

class _PodcastLibrary extends _DesktopLibrary {
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    final data=await super.post(path,body,key:key);
    if(path=='v1/music/library'){
      final items=data['items'] as List;
      for(var i=0;i<400;i++){
        items.add(<String,dynamic>{'id':'show$i','version':1,'kind':'feed','created':'2026-06-12T10:10:00Z','data':<String,dynamic>{'title':'Show $i'}});
      }
    }
    return data;
  }
}

void main() {
  testWidgets('large podcast libraries mount only the visible rows and scroll to the end', (tester)async{
    await tester.binding.setSurfaceSize(const Size(1600,920));
    addTearDown(()=>tester.binding.setSurfaceSize(null));
    FlutterSecureStorage.setMockInitialValues({});
    final api=_PodcastLibrary()..token='session';
    api.rememberSection('music','Podcasts');
    await tester.pumpWidget(MaterialApp(home:MusicScreen(api:api,exit:()async{},logout:()async{},clear:null)));
    await tester.pumpAndSettle();
    final shows=find.textContaining(RegExp(r'^Show \d+$'));
    expect(shows.evaluate().length,inInclusiveRange(3,65));
    expect(find.text('Show 399'),findsNothing);
    final list=Scrollable.of(tester.element(shows.first));
    for(var i=0;i<4;i++){
      list.position.jumpTo(list.position.maxScrollExtent);
      await tester.pumpAndSettle();
    }
    expect(find.text('Show 399'),findsOneWidget);
    expect(tester.takeException(),isNull);
    await tester.pumpWidget(const SizedBox.shrink());
  }, variant:TargetPlatformVariant.only(TargetPlatform.windows));
  testWidgets('Music keeps saved songs, episodes and stations separate', (
    tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1260, 1040));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    FlutterSecureStorage.setMockInitialValues({});
    final api = _FavoritesLibrary()..token = 'session';
    api.rememberSection('music', 'Playlists');
    await tester.pumpWidget(
      MaterialApp(
        home: MusicScreen(
          api: api,
          exit: () async {},
          logout: () async {},
          clear: null,
        ),
      ),
    );
    await tester.pumpAndSettle();
    Future<void> tap(String label) async {
      await tester.tap(find.text(label).last);
      await tester.pumpAndSettle();
    }

    expect(find.text('Favorite podcasts'), findsNothing);
    await tap('Favorite songs');
    expect(find.text('Recording 2'), findsOneWidget);
    expect(find.text('episode 1'), findsNothing);
    expect(find.text('station 1'), findsNothing);
    await tap('Podcasts');
    await tap('Favorite podcasts');
    expect(find.text('episode 1'), findsOneWidget);
    expect(find.text('episode 2'), findsNothing);
    expect(find.text('Recording 2'), findsNothing);
    await tester.tap(find.byTooltip('Remove favorite').first);
    await tester.pumpAndSettle();
    expect(find.text('episode 1'), findsNothing);
    await tap('Radio');
    await tap('Favorite stations');
    expect(find.text('station 1'), findsWidgets);
    expect(find.text('station 2'), findsNothing);
    expect(find.text('Modern'), findsNothing);
    expect(find.text('Retro'), findsNothing);
    expect(find.byTooltip('Next station'), findsOneWidget);
    expect(find.widgetWithText(TextField, 'Search radio'), findsOneWidget);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpAndSettle();
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('Direct URL imports work independently of YouTube availability', (
    tester,
  ) async {
    Json? submitted;
    bool refreshed = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () => showYouTube(
                context,
                direct: true,
                music: true,
                valid: () => true,
                refresh: () async {
                  refreshed = true;
                },
                send: (body) async {
                  if (body['op'] == 'direct') {
                    submitted = body;
                    return {'id': 'abc'};
                  }
                  return {
                    'enabled': false,
                    'jobs': [
                      if (submitted != null)
                        <String, dynamic>{
                          'title': 'Sample',
                          'id': 'abc',
                          'direct': true,
                          'done': 1,
                          'total': 1,
                          'failed': 0,
                          'skipped': 0,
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
    final fields = find.byType(TextField);
    await tester.enterText(
      fields.first,
      'https://user:pass@example.org/sample.flac',
    );
    await tester.tap(find.text('Import to Music'));
    await tester.pumpAndSettle();
    expect(submitted, isNull);
    const url = 'https://example.org/sample.flac';
    await tester.enterText(fields.first, url);
    await tester.enterText(fields.last, 'Sample');
    await tester.tap(find.text('Import to Music'));
    await tester.pumpAndSettle();
    expect(submitted, {'op': 'direct', 'title': 'Sample', 'url': url});
    expect(refreshed, isTrue);
    expect(find.text('Sample'), findsOneWidget);
  });

  testWidgets(
    'Windows Music restores the library beside the player after expanding a section',
    (tester) async {
      await tester.binding.setSurfaceSize(const Size(1310, 860));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      FlutterSecureStorage.setMockInitialValues({});
      final api = _DesktopLibrary()..token = 'session';
      await tester.pumpWidget(
        MaterialApp(
          home: MusicScreen(
            api: api,
            exit: () async {},
            logout: () async {},
            clear: null,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Recently added'), findsOneWidget);
      expect(find.byTooltip('Next'), findsOneWidget);
      final page = find.byWidgetPredicate(
        (w) => w is ListView && w.scrollDirection == Axis.vertical,
      );
      final scroller = find
          .descendant(of: page, matching: find.byType(Scrollable))
          .first;
      final recordings = find.text('Duplicate recordings');
      await tester.scrollUntilVisible(recordings, 380, scrollable: scroller);
      await tester.pumpAndSettle();
      await tester.tap(recordings);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Playlists').last);
      await tester.pumpAndSettle();
      expect(find.text('New playlist'), findsOneWidget);
      expect(find.text('Library'), findsNothing);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Listen').last);
      await tester.pumpAndSettle();
      expect(find.byType(ErrorWidget), findsNothing);
      expect(find.byTooltip('Next'), findsOneWidget);
      expect(recordings, findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pumpAndSettle();
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );

  test('Offline keeps paused file order and quality, excluding finished or inaccessible files', () {
    final tracks = [
      for (final id in ['a', 'b', 'c', 'd'])
        <String, dynamic>{
          'id': id,
          'files': {
            'original': {'id': '$id-master', 'size': 777},
            '128': {'id': '$id-small', 'size': 33},
            'art': {'id': '$id-cover', 'size': 44},
          },
        },
    ];
    final pending = musicDownloadPlan(
      tracks,
      [
        'gone',
        'b-small',
        'b-small',
        'a-master',
        'd-cover',
        'c-small',
        'a-small',
        'c-master',
      ],
      {
        'a': {'file': 'a-master', 'complete': true},
        'b': {'file': 'b-small', 'complete': false},
      },
    );
    expect(pending.values.toList(), [
      (item: 'b', file: 'b-small', slot: '128', size: 33),
      (item: 'c', file: 'c-small', slot: '128', size: 33),
      (item: 'a', file: 'a-small', slot: '128', size: 33),
    ]);
  });
  test('Playlist recovery preserves removals, avoids duplicates and checks sharing', () {
    final tracks = {
      for (final id in ['a', 'b', 'c', 'd'])
        id: <String, dynamic>{'id': id, 'audience': 'household'},
    };
    final base = <String, dynamic>{
      'id': 'm',
      'version': 1,
      'audience': 'collaborative',
      'owned': false,
      'data': {
        'name': 'Mix',
        'ids': ['a', 'b'],
      },
    };
    final latest = <String, dynamic>{
      ...base,
      'version': 2,
      'data': {
        'name': 'New name',
        'ids': ['c', 'b'],
      },
    };
    final draft = <String, dynamic>{
      'name': 'Mix',
      'ids': ['a', 'b', 'c', 'd'],
    };
    List<String> recover({
      Json? saved,
      Json? change,
      bool restricted = false,
    }) => musicPlaylistAdditions(
      base,
      change ?? draft,
      'collaborative',
      saved ?? latest,
      tracks,
      restricted,
    );
    expect(recover(), ['d']);
    expect(
      recover(
        change: {
          ...draft,
          'ids': ['b', 'a', 'd'],
        },
      ),
      isEmpty,
    );
    expect(
      recover(
        change: {
          ...draft,
          'ids': ['a', 'b', 'd', 'd'],
        },
      ),
      isEmpty,
    );
    expect(recover(change: {...draft, 'name': 'Renamed'}), isEmpty);
    expect(recover(saved: {...latest, 'audience': 'private'}), isEmpty);
    expect(recover(restricted: true), isEmpty);
    tracks['d']!['audience'] = 'private';
    expect(recover(), isEmpty);
  });
  testWidgets(
    'Playlist search and page changes keep large selections bounded',
    (tester) async {
      final tracks = [
        for (int i = 0; i < 5002; i++)
          <String, dynamic>{
            'id': '$i',
            'data': {'title': 'Song $i', 'artist': 'Singer'},
            'audience': i == 5001 ? 'private' : 'household',
          },
      ];
      final songs = [for (int i = 0; i < 4999; i++) '$i'];
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: MusicPlaylistSelection(
                songs: songs,
                tracks: tracks,
                shared: true,
              ),
            ),
          ),
        ),
      );
      expect(find.byTooltip('Track options'), findsNWidgets(30));
      await tester.tap(find.byTooltip('Next page'));
      await tester.pumpAndSettle();
      expect(find.text('31. Song 30'), findsOneWidget);
      await tester.tap(find.text('Add recordings'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'Song 500');
      await tester.pumpAndSettle();
      expect(find.text('Song 5001'), findsNothing);
      await tester.tap(find.text('Song 5000'));
      await tester.pumpAndSettle();
      expect(songs.last, '5000');
      expect(find.text('5000. Song 5000'), findsOneWidget);
    },
  );

  test('Year rankings separate same-title albums, singles, podcasts and unavailable recordings', () {
    final tracks = <String, Json>{
      'a': {
        'id': 'a',
        'kind': 'track',
        'data': {'artist': 'Sage', 'album': 'Blue'},
      },
      'b': {
        'id': 'b',
        'kind': 'track',
        'data': {'artist': 'Reed', 'album': 'Blue'},
      },
      'c': {
        'id': 'c',
        'kind': 'track',
        'data': {'artist': 'Sage'},
      },
      'd': {
        'id': 'd',
        'kind': 'episode',
        'data': {'artist': 'Reed', 'album': 'Blue'},
      },
    };
    final year = MusicYear(tracks, [
      {'id': 'a', 'seconds': 35},
      {'id': 'b', 'seconds': 75},
      {'id': 'c', 'seconds': 55},
      {'id': 'd', 'seconds': 190},
      {'id': 'missing', 'seconds': 600},
    ]);
    expect(year.total, 355);
    expect(year.podcasts, 190);
    expect(year.ranked.map((t) => t['id']), ['b', 'c', 'a']);
    expect(MusicYear.top(year.artists).first.key, 'Sage');
    expect(year.artists, {'Sage': 90, 'Reed': 75});
    expect(year.albums, {'Sage · Blue': 35, 'Reed · Blue': 75});
  });
  test('Focus albums follow disc order and stay separate from singles and podcasts', () {
    Json song(
      String id,
      String artist,
      int disc,
      int track, {
      String album = 'Duets',
      String albumArtist = 'Night',
      String kind = 'track',
    }) => {
      'kind': kind,
      'id': id,
      'data': {
        'artist': artist,
        'album': album,
        'albumArtist': albumArtist,
        'title': id,
        'disc': disc,
        'track': track,
      },
    };
    final songs = [
      song('b', 'B', 2, 1),
      song('a', 'A', 1, 7),
      song('d', 'D', 1, 2),
      song('other', 'C', 1, 1, albumArtist: 'Other'),
      song('single', 'B', 1, 1, album: ''),
      song('podcast', 'A', 1, 2, kind: 'episode'),
    ];
    const id = 'album:["Night","Duets"]';
    final albums = focusAlbums(songs);
    expect(albums, hasLength(2));
    expect(albums.first['id'], id);
    expect(albums.first['count'], 3);
    expect(focusTracks(songs, id).map((t) => t['id']), ['d', 'a', 'b']);
    songs.removeAt(2);
    expect(focusTracks(songs, id).map((t) => t['id']), ['a', 'b']);
    expect(focusTracks(songs, 'single').single['id'], 'single');
    expect(focusTracks(songs, 'podcast'), isEmpty);
    expect(focusTracks(songs, 'album:removed'), isEmpty);
  });

  test(
    'The mixer opens only audible channels and skips a missing local file',
    () async {
      final player = MindPlayer(() {});
      expect(player.audible, [1, 3, 5]);
      player.gain(1, 0);
      player.gain(2, 15);
      player.gain(6, 20);
      expect(player.audible, [2, 3, 5]);
      player.path = 'file:///fixture';
      expect(player.audible, [2, 3, 5, 6]);
      player.levels = List.filled(7, 0);
      await expectLater(player.play(), throwsA(isA<ApiFailure>()));
      expect(player.playing, isFalse);
    },
  );
  testWidgets(
    'Downloaded playback extends only a live matching descriptor confirmed by Android',
    (tester) async {
      const bridge = MethodChannel('lifeos/cinema');
      const path = 'content://co.gabber.expenseledger.cinema/file';
      final calls = <MethodCall>[];
      final messenger = tester.binding.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(bridge, (call) async {
        calls.add(call);
        return calls.length > 1;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(bridge, null));
      final active = MusicPlaybackLease(500, uri: path, file: 'one');
      final ticket = {'app': 'music', 'id': 'one', 'until': 800};
      await active.renew({...ticket, 'id': 'two'}, now: 200);
      await active.renew({...ticket, 'app': 'books'}, now: 200);
      await active.renew({...ticket, 'until': 400}, now: 200);
      await active.renew({...ticket, 'until': 1860000}, now: 200);
      await active.renew(ticket, now: 500);
      await MusicPlaybackLease(500).renew(ticket, now: 200);
      expect(calls, isEmpty);
      await active.renew(ticket, now: 300);
      expect(active.until, 500);
      await active.renew(ticket, now: 400);
      expect(calls, hasLength(2));
      expect(calls.last.method, 'renewMusic');
      expect(calls.last.arguments, {...ticket, 'uri': path});
      expect(active.until, 800);
      await active.renew(ticket, now: 600);
      expect(calls, hasLength(2));
    },
  );
  test('Only Music tickets from the current server can receive playback credentials', () {
    final api = LedgerApi()..origin = 'https://example.test';
    final path = '/api/v1/music/file/${'a' * 43}';
    expect(api.musicUri(path).host, 'example.test');
    for (final invalid in [
      'https://other.example$path',
      '$path?redirect=x',
      '$path/../another',
      path.substring(1),
      '/api/v1/cinema/file/abc',
    ]) {
      expect(() => api.musicUri(invalid), throwsA(isA<ApiFailure>()));
    }
  });
  testWidgets('Locked Music shows no titles and never loads the library', (
    tester,
  ) async {
    const bridge = MethodChannel('lifeos/cinema');
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      bridge,
      (call) async => null,
    );
    final api = _Locked()..token = 'local';
    await tester.pumpWidget(
      MaterialApp(
        home: MusicScreen(
          api: api,
          exit: () async {},
          logout: () async {},
          clear: null,
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Unlock Music'), findsOneWidget);
    expect(find.text('Listen'), findsNothing);
    expect(api.paths, ['v1/security/lock', 'v1/music/access']);
    await tester.tap(find.text('Unlock Music'));
    await tester.pumpAndSettle();
    expect(find.byType(TextFormField), findsOneWidget);
    expect(api.paths, isNot(contains('v1/music/library')));
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpAndSettle();
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      bridge,
      null,
    );
  });
}
