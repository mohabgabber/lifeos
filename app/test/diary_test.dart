import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/diary_audio.dart';
import 'package:lifeos/main.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'widget_test.dart' show FakeApi;

class DiaryFixtureApi extends FakeApi {
  DiaryFixtureApi() : super(loggedIn: true);
  final notes = <Json>[];
  bool sourceLocked = false;
  bool disconnected = false;
  String member = 'u';
  int loads = 0;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/security/lock') return {'ok': true};
    if (path == 'v1/diary/access') {
      return {
        'member': member,
        'device': 'session',
        'pinEnabled': false,
        'locked': false,
        'expiresAt': DateTime.now()
            .add(const Duration(hours: 1))
            .toIso8601String(),
      };
    }
    if (path == 'v1/music/access') return {'locked': sourceLocked};
    if (path == 'v1/music/library') {
      loads++;
      return {
        'items': [
          {
            'id': 'song1',
            'kind': 'track',
            'data': {'title': 'Sunrise', 'artist': 'Demo'},
          },
        ],
      };
    }
    if (path == 'v1/diary/list') return {'items': notes, 'nextCursor': ''};
    if (path == 'v1/diary/save') {
      if (disconnected) throw const ApiFailure('Offline', 0, true);
      final note = <String, dynamic>{
        ...body,
        'id': 'n${notes.length}',
        'version': 1,
        'media': <Json>[],
      };
      notes.add(note);
      return note;
    }
    return super.post(path, body, key: key);
  }
}

void main() {
  test('Interrupted voice recording becomes a single playable draft block', () {
    final draft = <String, dynamic>{
      'media': <Json>[],
      'document': <String, dynamic>{
        'blocks': <Json>[
          {'type': 'paragraph', 'text': 'My day'},
        ],
      },
    };
    final bytes = diaryWav(Uint8List(32000));
    appendDiaryRecovery(draft, 'clip', bytes);
    expect(draft['media'].single['pending'], same(bytes));
    expect(draft['document']['blocks'].first['text'], 'My day');
    expect(draft['document']['blocks'].last['media'], ['clip']);
    expect(draft['document']['blocks'].last['type'], 'voice');
  });
  test('Formatting survives emoji substitution and native undo/redo', () {
    final w = DiaryWriting('A 🌿 today', []);
    w.mark('highlight', const TextSelection(baseOffset: 2, extentOffset: 4));
    w.text = 'A 🌱 today';
    expect(w.marks.single, {'start': 2, 'end': 4, 'style': 'highlight'});
    w.text = 'A  today';
    expect(w.marks, isEmpty);
    w.text = 'A 🌱 today';
    expect(w.marks.single['end'], 4);
    w.text = 'A  today';
    expect(w.marks, isEmpty);
    w.dispose();
  });
  test('Journal draft identity includes both account and server', () {
    final key = diaryDraftKey('https://a.test', 'alice');
    expect(key, isNot(contains('alice')));
    expect(key, isNot(diaryDraftKey('https://b.test', 'alice')));
    expect(key, isNot(diaryDraftKey('https://a.test', 'bob')));
  });
  testWidgets(
    'An interrupted edit is private and recoverable across sessions',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(1050, 840));
      addTearDown(() => t.binding.setSurfaceSize(null));
      Future<void> open(DiaryFixtureApi api) async {
        await t.pumpWidget(LifeOSApp(api: api));
        await t.pumpAndSettle();
        api.launchApp!('diary');
        await t.pumpAndSettle();
      }

      final first = DiaryFixtureApi()..disconnected = true;
      await open(first);
      await t.tap(find.byTooltip('Add to today'));
      await t.pumpAndSettle();
      await t.enterText(
        find.byType(TextField).last,
        'Private interrupted thought',
      );
      await t.pump(const Duration(seconds: 2));
      await t.pumpAndSettle();
      expect(first.notes, isEmpty);
      await t.pumpWidget(const SizedBox.shrink());
      await open(DiaryFixtureApi()..member = 'another');
      expect(find.text('Continue local draft'), findsNothing);
      expect(find.text('Private interrupted thought'), findsNothing);
      await t.pumpWidget(const SizedBox.shrink());
      final resumed = DiaryFixtureApi();
      await open(resumed);
      await t.tap(find.text('Continue local draft'));
      await t.pumpAndSettle();
      await t.tap(find.text('Resume'));
      await t.pumpAndSettle();
      expect(find.text('Private interrupted thought'), findsOneWidget);
      await t.tap(find.text('Save entry'));
      await t.pumpAndSettle();
      expect(resumed.notes.single['text'], 'Private interrupted thought');
      expect(find.text('Continue local draft'), findsNothing);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  test('Journal marks follow edits and retain UTF-16 offsets', () {
    final writing = DiaryWriting('Read 📚', []);
    writing.mark('bold', const TextSelection(baseOffset: 5, extentOffset: 7));
    writing.text = 'I read 📚';
    expect(writing.marks.single, {'start': 7, 'end': 9, 'style': 'bold'});
    writing.text = 'I read ';
    expect(writing.marks, isEmpty);
    writing.dispose();
  });
  testWidgets('Journal commands, autosave and re-opening keep block identity', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    await t.binding.setSurfaceSize(const Size(1040, 800));
    addTearDown(() => t.binding.setSurfaceSize(null));
    final api = DiaryFixtureApi();
    await t.pumpWidget(LifeOSApp(api: api));
    await t.pumpAndSettle();
    api.launchApp!('diary');
    await t.pumpAndSettle();
    await t.tap(find.byTooltip('Add to today'));
    await t.pumpAndSettle();
    await t.enterText(find.byType(TextField).first, 'A morning');
    await t.enterText(find.byType(TextField).last, '/head');
    await t.pumpAndSettle();
    expect(find.text('Heading'), findsOneWidget);
    await t.tap(find.text('Heading'));
    await t.pumpAndSettle();
    await t.enterText(find.byType(TextField).last, 'My plan');
    await t.pump(const Duration(seconds: 2));
    await t.pumpAndSettle();
    expect(api.notes.single['title'], 'A morning');
    expect(api.notes.single['text'], 'My plan');
    expect(api.notes.single['document']['blocks'][0]['type'], 'heading');
    await t.tap(find.text('Save entry'));
    await t.pumpAndSettle();
    expect(api.notes, hasLength(1));
    await t.tap(find.byTooltip('Open editor'));
    await t.pumpAndSettle();
    expect(find.text('My plan'), findsOneWidget);
    await t.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('References recheck source access before attaching a snapshot', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    final api = DiaryFixtureApi()..token = 'ok';
    Json? picked;
    await t.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () async {
                picked = await pickDiaryReference(context, api, '2026-03-02');
              },
              child: const Text('Reference'),
            ),
          ),
        ),
      ),
    );
    for (final relock in [true, false]) {
      api.sourceLocked = false;
      await t.tap(find.text('Reference'));
      await t.pumpAndSettle();
      await t.tap(find.text('Music'));
      await t.pumpAndSettle();
      expect(find.text('Sunrise'), findsOneWidget);
      api.sourceLocked = relock;
      await t.tap(find.text('Sunrise'));
      await t.pumpAndSettle();
      if (relock) {
        expect(picked, isNull);
        await t.tap(find.text('Cancel'));
        await t.pumpAndSettle();
      }
    }
    expect(api.loads, 2);
    expect(picked, {
      'app': 'music',
      'id': 'song1',
      'title': 'Sunrise',
      'detail': 'Demo',
    });
  });
  testWidgets(
    'Adding twice on one day keeps both entries in a single day card',
    (t) async {
      FlutterSecureStorage.setMockInitialValues({});
      await t.binding.setSurfaceSize(const Size(360, 780));
      addTearDown(() => t.binding.setSurfaceSize(null));
      final api = DiaryFixtureApi();
      await t.pumpWidget(LifeOSApp(api: api));
      await t.pumpAndSettle();
      api.launchApp!('diary');
      await t.pumpAndSettle();
      for (final note in ['Morning walk', 'Evening walk']) {
        await t.tap(find.byTooltip('Add to today'));
        await t.pumpAndSettle();
        await t.enterText(find.byType(TextField).first, note);
        await t.tap(find.text('Save entry'));
        await t.pumpAndSettle();
        expect(find.text(note), findsOneWidget);
        await t.tap(find.text('All days'));
        await t.pumpAndSettle();
      }
      expect(api.notes, hasLength(2));
      expect(api.notes.first['day'], api.notes.last['day']);
      expect(find.text('2 entries'), findsOneWidget);
      await t.binding.setSurfaceSize(const Size(1050, 780));
      await t.pumpAndSettle();
      expect(find.text('Morning walk'), findsWidgets);
      expect(find.text('Evening walk'), findsWidgets);
      await t.pumpWidget(const SizedBox.shrink());
    },
  );

  test(
    'Journal has one card per saved date and keeps newest entries first',
    () {
      final days = diaryDays(<Json>[
        {'day': '2026-03-02', 'id': 'a', 'at': 30},
        {'day': '2026-03-01', 'id': 'b', 'at': 40},
        {'day': '2026-03-02', 'id': 'c', 'at': 32},
        {'day': '2026-03-02', 'id': 'a', 'at': 30, 'text': 'edited'},
      ]);
      expect(days.keys, ['2026-03-02', '2026-03-01']);
      expect(days.values.first.map((e) => e['id']), ['c', 'a']);
      expect(days.values.first.last['text'], 'edited');
    },
  );
  test('Recording format is mono little-endian PCM at 16 kHz', () {
    final pcm = Uint8List(32000)..[0] = 42;
    final data = diaryWav(pcm);
    final view = ByteData.sublistView(data);
    expect(String.fromCharCodes(data.take(4)), 'RIFF');
    expect(view.getUint32(4, Endian.little), data.length - 8);
    expect(String.fromCharCodes(data.sublist(8, 16)), 'WAVEfmt ');
    expect(view.getUint16(20, Endian.little), 1);
    expect(view.getUint16(22, Endian.little), 1);
    expect(view.getUint32(24, Endian.little), 16000);
    expect(view.getUint32(28, Endian.little), 32000);
    expect(view.getUint16(34, Endian.little), 16);
    expect(String.fromCharCodes(data.sublist(36, 40)), 'data');
    expect(view.getUint32(40, Endian.little), pcm.length);
    expect(data[44], 42);
    expect(() => diaryWav(Uint8List(120)), throwsFormatException);
    expect(() => diaryWav(Uint8List(32001)), throwsFormatException);
  });
}
