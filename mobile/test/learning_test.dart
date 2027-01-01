import 'dart:convert';

import 'package:lifeos/learning.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:lifeos/api.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import 'dart:io';

import 'package:lifeos/windows_courses.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _School extends FakeApi {
  _School() {
    token = 'fixture';
    rememberSection('academyDestination', 'Courses');
  }
  bool study = false;
  Json draft = {};
  Json quiz() => {
    'now': 0,
    'version': 1,
    'data': {
      'order': ['q1', 'q2'],
      'deadline': 0,
      'submitted': 0,
      'answers': draft,
    },
  };
  bool gated = false, offline = false, reminded = false;
  final List<Json> attempts = [];
  bool queue = false, withAudio = false, corrupt = false;
  bool withPDF = false;
  int pdfRequests = 0;
  @override
  Future<Uint8List> learningBytes(String path, {int? start, int? end}) async {
    expect(start, 0);
    expect(end, 2);
    return Uint8List.fromList([97, 98, corrupt ? 100 : 99]);
  }

  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    if (path == 'v1/security/lock' || path == 'v1/learning/lock') {
      return {};
    }
    if (path == 'v1/learning/access') {
      return {
        'locked': gated,
        'pinEnabled': gated,
        'expiresAt': DateTime.now()
            .add(const Duration(minutes: 15))
            .toIso8601String(),
      };
    }
    if (path == 'v1/learning/academy' && body['action'] == 'studyPlan') {
      return {'courses': [], 'topics': []};
    }
    if (path == 'v1/library-desk') {
      return {'hits': []};
    }
    if (path == 'v1/learning/academy' && body['action'] == 'journey') {
      return {
        'xp': 218,
        'today': 18,
        'level': 2,
        'streak': 4,
        'best': 6,
        'week': [0, 10, 45, 40, 21, 11, 18],
        'options': {'goal': 40, 'sound': true, 'motion': true, 'haptics': true},
        'missions': [
          {
            'key': 'lesson',
            'title': 'Finish a lesson',
            'count': 0,
            'target': 1,
            'area': 'Courses',
            'xp': 20,
          },
        ],
        'badges': [
          {'title': 'First steps', 'count': 218, 'target': 1},
        ],
      };
    }
    if (path == 'v1/learning/catalog') {
      return {
        'quotaMB': 32,
        'used': 9,
        'next': '',
        'items': [
          <String, dynamic>{
            'kind': 'course',
            'id': 'test',
            'data': {
              'title': 'Tiling',
              'summary': '',
              if (reminded) 'reminder': 1,
              'lessons': 1,
              'cards': 1,
              'questions': 0,
            },
          },
        ],
      };
    }
    if (path == 'v1/learning/review') {
      attempts.add(body);
      if (offline) {
        throw const ApiFailure('Network unavailable', 0, true);
      }
      return projectGrades(
        {'cards': {}, 'days': {}, 'last': '', 'version': 0},
        [body],
        1,
      )!;
    }
    if (path == 'v1/learning/stream') {
      if (withPDF) {
        pdfRequests++;
        throw const ApiFailure('Missing PDF');
      }
      expect(body['offline'], true);
      expect(body['version'], 1);
      return {
        'size': 3,
        'file': 'audio-one',
        'mime': 'audio/mpeg',
        'path': 'mock',
        'expiresAt': DateTime.now()
            .add(const Duration(minutes: 20))
            .toIso8601String(),
        'key': 'fixture',
      };
    }
    if (path == 'v1/learning/exam') {
      draft = body['answers'];
      return quiz();
    }
    if (path == 'v1/learning/open') {
      return {
        'id': 'test',
        'version': 1,
        if (queue) 'reviewKey': 'mock-course',
        if (withPDF) ...{
          'header': {
            'snapshot': 'test2',
            'mimes': {'lecture.pdf': 'application/pdf'},
          },
          'assets': <Json>[
            {
              'slot': 'lecture.pdf',
              'id': 'one',
              'mime': 'application/pdf',
              'size': 3,
            },
          ],
        },
        if (withAudio) ...{
          'header': {
            'snapshot': 'test1',
            'mimes': {'clip': 'audio/mpeg'},
          },
          'assets': <Json>[
            {
              'size': 3,
              'id': 'audio-one',
              'slot': 'clip',
              'mime': 'audio/mpeg',
              'checksum': 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
            },
          ],
        },
        if (study) 'exam': quiz(),
        'course': {
          if (study)
            'questions': [
              for (final id in ['q1', 'q2'])
                <String, dynamic>{
                  'id': id,
                  'prompt': 'How many sides does a square have?',
                  'kind': id == 'q1' ? 'single' : 'multiple',
                  'options': ['Two', 'Three', 'Four', 'Five'],
                },
            ],
          'revision': 1,
          'title': 'Tiling',
          'lessons': [
            <String, dynamic>{
              'id': 'step',
              'title': 'A rectangle',
              'section': 'Lesson 1',
              'text': study
                  ? 'Learning goal\nDescribe a plane shape.\n\nTerminology\n\nA rectangle has four right angles.'
                  : 'Three rows',
              'file': withPDF ? 'lecture.pdf' : '',
            },
            if (reminded)
              <String, dynamic>{
                'id': 'due',
                'title': 'Step two',
                'section': 'Lesson 2',
                'text': 'Due material',
                'file': '',
              },
          ],
          'cards': [
            <String, dynamic>{
              'id': 'card',
              'deck': 'Geometry',
              'topic': 'Area',
              'front': 'The unit',
              'back': 'Square metre',
              'reverse': false,
              'image': '',
              'audio': '',
            },
          ],
        },
        'progress': {
          'limit': 10,
          'done': {},
          'notes': [],
          'remind': {if (reminded) 'due': 1},
        },
        'deck': {'cards': {}, 'days': {}, 'last': ''},
      };
    }
    throw StateError(path);
  }
}

typedef SchoolFixture = _School;

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  testWidgets(
    'Progress counts graded answers and exposes the recent retry on a phone',
    (tester) async {
      var starts = 0;
      await tester.binding.setSurfaceSize(const Size(360, 800));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(
              children: [
                LearningPerformance(
                  report: const {
                    'sessions': [
                      {
                        'submitted': 1726220000000,
                        'timed': false,
                        'pending': 1,
                        'points': 1.5,
                        'graded': 2,
                      },
                      {
                        'submitted': 1726210000000,
                        'timed': true,
                        'pending': 0,
                        'points': 0,
                        'graded': 1,
                      },
                    ],
                    'topics': [
                      {'name': 'Length', 'points': 0.5, 'graded': 2},
                      {'name': 'Area', 'points': 1, 'graded': 1},
                    ],
                    'points': 1.5,
                    'graded': 3,
                    'unique': 2,
                    'missed': 1,
                  },
                  practice: () => starts++,
                ),
              ],
            ),
          ),
        ),
      );
      expect(find.text('50% overall'), findsOneWidget);
      expect(find.text('25% · 2 graded'), findsOneWidget);
      expect(find.text('100% · 1 graded'), findsOneWidget);
      await tester.tap(find.text('Practice recent misses · 1'));
      expect(starts, 1);
      await tester.tap(find.text('Attempt history'));
      await tester.pumpAndSettle();
      expect(find.text('2 graded · 1 unmarked'), findsOneWidget);
      expect(find.text('75%'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );
  Finder courseTab(String title) =>
      find.byKey(ValueKey('academy.courseTab.$title'));
  Widget app(_School a) => MaterialApp(
    home: LearningScreen(
      api: a,
      exit: () async {},
      logout: () async {},
      clear: null,
    ),
  );
  testWidgets(
    'Text is readable without requesting an attached PDF, even when opening it fails',
    (t) async {
      final api = _School()..withPDF = true;
      await t.binding.setSurfaceSize(
        defaultTargetPlatform == TargetPlatform.android
            ? const Size(390, 850)
            : const Size(1420, 900),
      );
      addTearDown(() => t.binding.setSurfaceSize(null));
      await t.pumpWidget(app(api));
      await t.pumpAndSettle();
      await t.tap(find.text('Tiling'));
      await t.pumpAndSettle();
      expect(find.textContaining('Three rows'), findsOneWidget);
      expect(api.pdfRequests, 0);
      await t.tap(find.text('PDF attachment'));
      await t.pumpAndSettle();
      expect(api.pdfRequests, 1);
      await t.tap(find.byType(CloseButton).last);
      await t.pumpAndSettle();
      expect(find.textContaining('Three rows'), findsOneWidget);
      expect(api.pdfRequests, 1);
      expect(t.takeException(), isNull);
    },
    variant: TargetPlatformVariant({
      TargetPlatform.android,
      TargetPlatform.windows,
    }),
  );
  testWidgets('Academy missions and earned badges fit mobile and desktop', (
    t,
  ) async {
    final api = _School()..rememberSection('academyDestination', 'Insights');
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(360, 820);
    await t.pumpWidget(app(api));
    await t.pumpAndSettle();
    expect(find.text('Daily missions'), findsOneWidget);
    expect(t.takeException(), isNull);
    final badges = find.text('1 / 1 badges');
    await t.ensureVisible(badges);
    await t.pumpAndSettle();
    expect(badges.hitTestable(), findsOneWidget);
    await t.tap(badges);
    await t.pumpAndSettle();
    expect(find.textContaining('First steps'), findsOneWidget);
    t.view.physicalSize = const Size(1440, 900);
    await t.pumpAndSettle();
    expect(find.text('Finish a lesson'), findsOneWidget);
    expect(t.takeException(), isNull);
    await t.pumpWidget(const SizedBox());
  });
  test(
    'Course file totals and versioned tickets do not accept substitutions',
    () {
      final file = <String, dynamic>{
        'size': 128,
        'id': 'one',
        'mime': 'audio/mpeg',
        'checksum': 'a' * 64,
      };
      final ticket = <String, dynamic>{
        'size': 128,
        'file': 'one',
        'mime': 'audio/mpeg',
        'key': 'local',
      };
      expect(courseFileTotal([file, file]), 256);
      expect(matchesCourseTicket(file, ticket), isTrue);
      for (final change in [
        {'file': 'other'},
        {'size': 129},
        {'mime': 'text/html'},
        {'key': ''},
      ]) {
        expect(matchesCourseTicket(file, {...ticket, ...change}), isFalse);
      }
    },
  );
  testWidgets(
    'Study now opens the scheduled lesson before the first unfinished one',
    (t) async {
      await t.pumpWidget(app(_School()..reminded = true));
      await t.pumpAndSettle();
      expect(find.text('Study now'), findsOneWidget);
      await t.tap(find.text('Tiling'));
      await t.pumpAndSettle();
      expect(find.text('Due material'), findsOneWidget);
      expect(find.text('Three rows'), findsNothing);
      await t.pumpWidget(const SizedBox());
    },
  );
  test('Keep, remove and reject changed attachments on the shared encrypted course store', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final dir = await Directory.systemTemp.createTemp('academy-attachment-');
    addTearDown(() => dir.delete(recursive: true));
    final disk = await WindowsCourses.open(
      'https://example.test',
      'fixture',
      support: dir,
    );
    final api = _School()..withAudio = true;
    final source = await api.post('v1/learning/open', {});
    Future<void> save() => disk.save(
      source,
      valid: () => true,
      fetch: (file, start, end) =>
          api.learningBytes('mock', start: start, end: end - 1),
      checkpoint: (file, index, bytes) async {},
      onFile: (_) {},
    );
    await save();
    expect(await disk.available(source, () => true), contains('clip'));
    await disk.remove('test');
    expect(await disk.available(source, () => true), isEmpty);
    api.corrupt = true;
    await expectLater(save(), throwsA(isA<ApiFailure>()));
    expect(await disk.available(source, () => true), isEmpty);
  });
  testWidgets(
    'Lessons and flashcards retain the current study during a tab change',
    (t) async {
      final api = _School();
      await t.pumpWidget(app(api));
      await t.pumpAndSettle();
      await t.tap(find.text('Tiling'));
      await t.pumpAndSettle();
      // The tablet can also show the title in its course outline.
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('academy.lessonHeading')),
          matching: find.text('A rectangle'),
        ),
        findsOneWidget,
      );
      await t.tap(courseTab('Cards'));
      await t.pumpAndSettle();
      await t.tap(find.text('Show answer'));
      await t.pumpAndSettle();
      t.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await t.pump();
      t.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await t.pumpAndSettle();
      expect(find.text('Square metre'), findsOneWidget);
      await t.pumpWidget(const SizedBox());
    },
  );
  testWidgets('Review survives leaving the deck and retries with the same ID', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    final api = _School()
      ..queue = true
      ..offline = true;
    await t.pumpWidget(app(api));
    await t.pumpAndSettle();
    for (final action in ['Tiling', 'Cards', 'Show answer', 'Good']) {
      final target = action == 'Cards' ? courseTab('Cards') : find.text(action);
      await t.ensureVisible(target);
      await t.pumpAndSettle();
      expect(target.hitTestable(), findsOneWidget, reason: action);
      await t.tap(target);
      await t.pumpAndSettle();
    }
    expect(api.attempts, hasLength(1));
    final first = api.attempts.first;
    expect(first['grade'], 'Good');
    expect(first['event'], isNotEmpty);
    final stored = await LedgerApi.storage.readAll();
    final queue = stored.keys.singleWhere((key) => key.startsWith('review/'));
    expect(jsonDecode(stored[queue]!), [first]);
    expect(find.text('1 grade saved on this device'), findsOneWidget);
    expect(find.text('No cards due'), findsOneWidget);
    expect(first['version'], 0);
    expect(first.containsKey('front'), isFalse);
    expect(first['at'], isA<int>());
    await t.tap(courseTab('Lessons'));
    await t.pumpAndSettle();
    api.offline = false;
    await t.tap(courseTab('Cards'));
    await t.pumpAndSettle();
    expect(api.attempts.length, 2);
    expect(api.attempts.last, first);
    expect(await LedgerApi.storage.read(key: queue), isNull);
    expect(find.text('1 grade saved on this device'), findsNothing);
    expect(find.text('No cards due'), findsOneWidget);
    await t.pumpWidget(const SizedBox());
  });
  for (final desktop in [true, false]) {
    testWidgets(
      'Reading, self review and question navigation on ${desktop ? "Windows" : "a phone"}',
      (t) async {
        debugDefaultTargetPlatformOverride = desktop
            ? TargetPlatform.windows
            : TargetPlatform.android;
        await t.binding.setSurfaceSize(
          desktop ? const Size(1480, 900) : const Size(360, 780),
        );
        addTearDown(() async {
          debugDefaultTargetPlatformOverride = null;
          await t.binding.setSurfaceSize(null);
        });
        final api = _School()..study = true;
        await t.pumpWidget(app(api));
        await t.pumpAndSettle();
        await t.tap(find.text('Tiling'));
        await t.pumpAndSettle();
        expect(find.text('Learning goal'), findsOneWidget);
        expect(find.text('Terminology'), findsOneWidget);
        expect(
          find.text('Course outline'),
          desktop ? findsOneWidget : findsNothing,
        );
        if (!desktop) {
          await t.tap(find.byTooltip('Show lessons'));
          await t.pumpAndSettle();
          expect(find.text('Course outline'), findsOneWidget);
          await t.tap(find.text('A rectangle').last);
          await t.pumpAndSettle();
        }
        await t.tap(courseTab('Cards'));
        await t.pumpAndSettle();
        await t.tap(find.text('Show answer'));
        await t.pumpAndSettle();
        expect(find.text('Square metre'), findsOneWidget);
        expect(courseTab('Quizzes').hitTestable(), findsOneWidget);
        await t.tap(courseTab('Quizzes'));
        await t.pumpAndSettle();
        expect(find.text('Question 1 of 2'), findsOneWidget);
        await t.tap(find.text('Four'));
        await t.pump();
        expect(find.text('1 of 2 answered'), findsOneWidget);
        if (!desktop) {
          await t.tap(find.text('1 of 2 answered'));
          await t.pumpAndSettle();
        }
        await t.tap(find.byTooltip('Question 2 · Unanswered'));
        await t.pumpAndSettle();
        expect(find.text('Question 2 of 2'), findsOneWidget);
        expect(api.draft['q1'], ['Four']);
        await t.pumpWidget(const SizedBox.shrink());
        debugDefaultTargetPlatformOverride = null;
      },
    );
  }
  testWidgets('Locked study shows no courses', (t) async {
    await t.pumpWidget(app(_School()..gated = true));
    await t.pumpAndSettle();
    expect(find.text('Tiling'), findsNothing);
    expect(find.text('Unlock Academy'), findsOneWidget);
    await t.pumpWidget(const SizedBox());
  });
}
