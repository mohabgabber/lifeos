// Render the public tour with synthetic data and no production connection.
// From mobile, run flutter test --no-pub tool/preview.dart
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart'
    show debugDefaultTargetPlatformOverride;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:lifeos/app_icons.dart' show appArtwork;
import 'package:lifeos/main.dart';

import '../test/diary_test.dart' show DiaryFixtureApi;
import '../test/mind_test.dart' show DailyClockFixture;

Future<void> _loadTypography() async {
  // Widget tests normally use Ahem. Register the real system and SDK faces
  // when available, without redistributing any Windows font files.
  const fallback = String.fromEnvironment('LIFEOS_PREVIEW_FONT');
  final root = Platform.environment['FLUTTER_ROOT'];
  final material = Directory('$root/bin/cache/artifacts/material_fonts');
  final roboto = <File>[
    if (material.existsSync())
      for (final file in material.listSync().whereType<File>())
        if (RegExp(
          r'^roboto-(regular|medium|bold|black)\.ttf$',
          caseSensitive: false,
        ).hasMatch(file.uri.pathSegments.last))
          file,
  ];
  final windows = Platform.environment['WINDIR'];
  List<File> system(List<String> faces) => [
    for (final face in faces)
      if (File('$windows/Fonts/$face.ttf').existsSync())
        File('$windows/Fonts/$face.ttf'),
  ];
  final segoe = system(['segoeui', 'seguisb', 'segoeuib', 'seguibl']);
  final georgia = system(['georgia', 'georgiab', 'georgiai']);
  final substitute = [
    if (fallback.isNotEmpty)
      File(fallback)
    else if (roboto.isNotEmpty)
      ...roboto
    else
      ...segoe,
  ];
  if (substitute.isEmpty) {
    throw StateError(
      'Set FLUTTER_ROOT or pass --dart-define=LIFEOS_PREVIEW_FONT=/path/to/font.ttf',
    );
  }
  Future<void> register(String name, List<File> files) async {
    final loader = FontLoader(name);
    for (final file in files.isEmpty ? substitute : files) {
      loader.addFont(
        file.readAsBytes().then((data) => ByteData.sublistView(data)),
      );
    }
    await loader.load();
  }

  await register('Roboto', roboto);
  await register('Segoe UI', segoe);
  await register('Georgia', georgia);
  await register('sans-serif', roboto);
  await register('serif', georgia);
  final icons = FontLoader('MaterialIcons')
    ..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'));
  await icons.load();
}

Future<void> _prepareIcons(WidgetTester tester) async {
  // Start the asset lookup and codec in real time. Pumping fake time does
  // not wait for the engine to decode the tab, sidebar and launcher icons.
  await tester.pumpWidget(const SizedBox.shrink());
  final context = tester.element(find.byType(SizedBox));
  await tester.runAsync(() async {
    await Future.wait([
      for (final id in appArtwork.keys)
        precacheImage(AssetImage('assets/icons/$id.png'), context),
    ]).timeout(const Duration(seconds: 15));
  });
}

Future<void> _applyPlatformFont(WidgetTester tester, String family) async {
  // A standalone DefaultTextStyle (e.g. the timer) bypasses the theme.
  // Supply the missing platform default just for this captured frame.
  for (final paragraph in tester.renderObjectList<RenderParagraph>(
    find.byType(RichText),
  )) {
    final span = paragraph.text;
    if (span is TextSpan && span.style?.fontFamily == null) {
      paragraph.text = TextSpan(
        style: TextStyle(fontFamily: family),
        children: [span],
      );
    }
  }
  await tester.pump();
}

void _addDays(DiaryFixtureApi api) {
  final now = DateTime.now();
  for (final (offset, hour, text) in const [
    (0, 9, 'A morning by the river'),
    (0, 7, 'Things to bring to the studio'),
    (1, 17, 'I finally finished the last page of my sketchbook.'),
    (2, 11, 'Coffee with a friend I hadn’t seen since spring.'),
    (4, 15, 'New ideas for the garden'),
    (5, 11, 'A weekend in the hills'),
  ]) {
    final at = DateTime(now.year, now.month, now.day - offset, hour);
    api.notes.add({
      'id': 'note-$offset-$hour',
      'day': at.toIso8601String().split('T').first,
      'at': at.millisecondsSinceEpoch,
      'text': text,
      'version': 1,
      'refs': [],
      'media': [],
    });
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(_loadTypography);
  const large = bool.fromEnvironment('LIFEOS_PREVIEW_LARGE_TEXT');
  for (final screen in ['journal', 'journal-phone', 'focus']) {
    testWidgets('Capture synthetic $screen', (tester) async {
      final phone = screen == 'journal-phone';
      debugDefaultTargetPlatformOverride = phone
          ? TargetPlatform.android
          : TargetPlatform.windows;
      DailyClockFixture? clock;
      try {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = phone
            ? const Size(390, 844)
            : const Size(1360, 860);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        // This file is a standalone flutter test, outside test/ so that
        // running the client suite never overwrites the public tour.
        // ignore: invalid_use_of_visible_for_testing_member
        FlutterSecureStorage.setMockInitialValues({});
        final messenger =
            TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
        const health = MethodChannel('lifeos/health');
        messenger.setMockMethodCallHandler(
          health,
          (c) async => c.method == 'zone' ? 'UTC' : null,
        );
        addTearDown(() => messenger.setMockMethodCallHandler(health, null));
        await _prepareIcons(tester);
        final boundary = GlobalKey();
        Future<void> wait() async {
          // An active timer keeps scheduling frames after navigation completes.
          for (int i = 0; i < 16; i++) {
            await tester.pump(const Duration(milliseconds: 100));
          }
        }

        if (screen != 'focus') {
          final api = DiaryFixtureApi();
          if (phone) _addDays(api);
          await tester.pumpWidget(
            RepaintBoundary(
              key: boundary,
              child: LifeOSApp(api: api),
            ),
          );
          await wait();
          api.launchApp!('diary');
          await wait();
          if (phone) {
            expect(find.text('2 entries'), findsOneWidget);
          } else {
            await tester.tap(find.byTooltip('Add to today'));
            await wait();
            await tester.enterText(
              find.byType(TextField).first,
              'A morning by the river',
            );
            await tester.enterText(
              find.byType(TextField).last,
              'I took the long way to the studio. The rowing club was already out, cutting small seams in the water. I stopped on the bridge until the last boat passed.\n\nTomorrow I want to bring my sketchbook.',
            );
            FocusManager.instance.primaryFocus?.unfocus();
            await wait();
            expect(find.text('A morning by the river'), findsOneWidget);
          }
        } else {
          final api = DailyClockFixture();
          clock = api;
          await tester.pumpWidget(
            RepaintBoundary(
              key: boundary,
              child: LifeOSApp(api: api),
            ),
          );
          await wait();
          api.focusUpdate(await api.post('v1/mind/timer', {}));
          await wait();
          await tester.tap(find.text('Daily · Timer').first);
          await wait();
          expect(
            find.byKey(const ValueKey('daily-focus-panel')),
            findsOneWidget,
          );
          expect(find.text('1:02:03'), findsOneWidget);
        }
        if (large) {
          tester.platformDispatcher.textScaleFactorTestValue = 1.4;
          addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
          await wait();
        }
        await _applyPlatformFont(tester, phone ? 'Roboto' : 'Segoe UI');
        for (final image in tester.widgetList<RawImage>(
          find.byType(RawImage),
        )) {
          expect(image.image, isNotNull, reason: 'An icon has not decoded');
        }
        expect(tester.takeException(), isNull);
        final captured = await tester.runAsync(() async {
          final surface =
              boundary.currentContext!.findRenderObject()!
                  as RenderRepaintBoundary;
          final image = await surface.toImage(pixelRatio: phone ? 2 : 1);
          try {
            final data = await image.toByteData(format: ui.ImageByteFormat.png);
            final file = large
                ? File('build/large-text/$screen.png')
                : File('build/preview/$screen.png');
            await file.parent.create(recursive: true);
            await file.writeAsBytes(
              data!.buffer.asUint8List(data.offsetInBytes, data.lengthInBytes),
            );
            return await file.length();
          } finally {
            image.dispose();
          }
        });
        expect(captured, greaterThan(0));
      } finally {
        try {
          await tester.pumpWidget(const SizedBox.shrink());
          clock?.focusUpdate(null);
        } finally {
          debugDefaultTargetPlatformOverride = null;
        }
      }
    });
  }
}
