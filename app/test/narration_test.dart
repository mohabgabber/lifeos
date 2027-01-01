import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data' show Endian;

import 'package:lifeos/api.dart';
import 'package:lifeos/narration.dart';
import 'package:lifeos/narration_pack.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter/services.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_test/flutter_test.dart';

class _AudioApi extends LedgerApi {
  _AudioApi([String session = 'demo']) {
    origin = 'https://study.invalid';
    token = session;
  }
  final calls = <Json>[];
  ApiFailure? fail;
  Completer<void>? delay;
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    expect(path, 'v1/listen');
    calls.add(body);
    await delay?.future;
    if (fail != null) throw fail!;
    return {'audio': base64Encode(List.filled(128, 32))};
  }
}

void main() {
  test('Temporary audio fits whenever a Windows cache key fits', () {
    final dir = Directory('C:/${'p' * 96}/${'a' * 64}/learning');
    final tmp = NarrationClips.stagingFile(dir);
    expect(tmp.path, startsWith('${dir.path}/'));
    expect(tmp.path, endsWith('.part'));
    expect(tmp.path.length, lessThan(260));
    expect(tmp.path.length, lessThan(dir.path.length + 64));
    expect(tmp.path, isNot(NarrationClips.stagingFile(dir).path));
  });

  TestWidgetsFlutterBinding.ensureInitialized();
  group('Clip requests complete within a bounded time', () {
    late Directory root;
    late _AudioApi api;
    late NarrationClips clips;
    var access = true;
    const channel = MethodChannel('lifeos/reading');
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    Future<String> get({String id = 'test', bool background = false}) => clips
        .audioFile('Morning reading', background, source: id)
        .timeout(const Duration(seconds: 2));
    setUp(() async {
      FlutterSecureStorage.setMockInitialValues({});
      root = await Directory.systemTemp.createTemp('lifeos-test-voices-');
      api = _AudioApi();
      access = true;
      clips = NarrationClips(
        api,
        'learning',
        () => access,
        () => true,
        directory: root,
      );
    });
    tearDown(() async {
      clips.close();
      messenger.setMockMethodCallHandler(channel, null);
      await root.delete(recursive: true);
    });
    test('A new clip, same-turn callers and disk hits all finish', () async {
      final paths = await Future.wait([get(), get(background: true), get()]);
      expect(paths.toSet(), hasLength(1));
      expect(await File(paths.first).length(), 128);
      expect(await get(), paths.first);
      expect(api.calls.single['voice'], balanced);
      expect(await get(id: 'other'), isNot(paths.first));
      expect(api.calls, hasLength(2));
      access = false;
      await expectLater(get(), throwsA(isA<ApiFailure>()));
    });
    test('Separate playback and download requests share a render, then respect a lock', () async {
      final second = NarrationClips(
        api,
        'learning',
        () => true,
        () => true,
        directory: root,
      );
      final paths = await Future.wait([
        get(),
        second.audioFile('Morning reading', false, source: 'test'),
      ]).timeout(const Duration(seconds: 3));
      expect(paths.first, paths.last);
      expect(api.calls, hasLength(1));
      api.accessRevision++;
      await expectLater(get(), throwsA(isA<ApiFailure>()));
      await expectLater(
        second.audioFile('Morning reading', false, source: 'test'),
        throwsA(isA<ApiFailure>()),
      );
      second.close();
    });
    test('Explicit saves reopen for the same account only, while session caches remain isolated', () async {
      NarrationClips open(
        _AudioApi client,
        String member, {
        String app = 'learning',
      }) => NarrationClips(
        client,
        app,
        () => true,
        () => true,
        directory: root,
        member: member,
      );
      final saved = open(api, 'member-a');
      await NarrationArchive(
        saved,
        'lesson',
      ).prepare(['Original content'], {}, () => true, (_) {});
      final reconnected = _AudioApi('demo-2')
        ..fail = const ApiFailure('No cloud', 503);
      final restored = open(reconnected, 'member-a');
      expect(
        await NarrationArchive(restored, 'lesson').present(),
        hasLength(1),
      );
      expect(
        await NarrationArchive(
          open(reconnected, 'member-b'),
          'lesson',
        ).present(),
        isEmpty,
      );
      expect(
        await NarrationArchive(
          open(reconnected, 'member-a', app: 'books'),
          'lesson',
        ).present(),
        isEmpty,
      );
      final path = await restored
          .audioFile('Original content', false, source: 'lesson')
          .timeout(const Duration(seconds: 3));
      expect(await File(path).length(), 128);
      expect(reconnected.calls, isEmpty);
      expect(path, contains(voiceUser(reconnected)));
      saved.close();
      restored.close();
    });
    test('Instant requests serialize across independent readers', () async {
      var active = 0, max = 0;
      messenger.setMockMethodCallHandler(channel, (c) async {
        active++;
        if (active > max) max = active;
        await Future<void>.delayed(const Duration(milliseconds: 12));
        active--;
        return Uint8List(240);
      });
      clips.voice = instant;
      await Future.wait([get(), get(id: 'other')]);
      expect(api.calls, isEmpty);
      expect(max, 1);
    });
    test('A denied cloud-only request releases the in-flight slot without trying the device', () async {
      await setNarrationMode(NarrationMode.cloud);
      api.fail = const ApiFailure('Locked', 423);
      messenger.setMockMethodCallHandler(
        channel,
        (_) async => fail('denied content'),
      );
      await expectLater(
        get(),
        throwsA(isA<ApiFailure>().having((e) => e.code, 'code', 423)),
      );
      api.fail = null;
      await get();
      expect(api.calls, hasLength(2));
    });
    test(
      'Changing the privacy mode during a render discards its result',
      () async {
        api.delay = Completer<void>();
        final pending = expectLater(get(), throwsA(isA<ApiFailure>()));
        for (var i = 0; i < 50 && api.calls.isEmpty; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }
        expect(api.calls, hasLength(1));
        await setNarrationMode(NarrationMode.device);
        api.delay!.complete();
        await pending;
        expect(root.listSync(recursive: true).whereType<File>(), isEmpty);
      },
    );
    test(
      'Device-only never sends text or silently changes the selected voice',
      () async {
        var calls = 0;
        messenger.setMockMethodCallHandler(channel, (c) async {
          calls++;
          expect(c.method, 'synthesize');
          expect(c.arguments['text'], 'Morning reading');
          return Uint8List(200);
        });
        await setNarrationMode(NarrationMode.device);
        await expectLater(get(), throwsA(isA<ApiFailure>()));
        expect(calls, 0);
        clips.voice = instant;
        final path = await get();
        expect(path, endsWith('.instant.wav'));
        expect(await get(), path);
        expect(calls, 1);
        expect(api.calls, isEmpty);
        clips.voice = balanced;
        await setNarrationMode(NarrationMode.cloud);
        api.fail = const ApiFailure('No server', 503);
        await expectLater(get(), throwsA(isA<ApiFailure>()));
        expect(calls, 1);
        expect(api.calls, hasLength(1));
      },
    );
    test('Automatic uses offline system speech immediately before trying the server', () async {
      var calls = 0;
      messenger.setMockMethodCallHandler(channel, (c) async {
        calls++;
        expect(c.method, 'synthesize');
        expect(c.arguments['language'], 'en');
        return Uint8List(200);
      });
      final path = await get();
      expect(path, endsWith('.instant.wav'));
      expect(await get(), path);
      expect(calls, 1);
      expect(api.calls, isEmpty);
      access = false;
      await expectLater(get(), throwsA(isA<ApiFailure>()));
      expect(calls, 1);
    });
    test(
      'Device-only stays offline when there are no usable local voices',
      () async {
        await setNarrationMode(NarrationMode.device);
        await expectLater(get(), throwsA(isA<ApiFailure>()));
        expect(api.calls, isEmpty);
      },
    );
    final fixture = Platform.environment['LIFEOS_NARRATION_FIXTURE'];
    final dlls = Platform.environment['LIFEOS_NARRATION_DLLS'];
    if (Platform.isWindows && fixture != null && dlls != null) {
      test(
        'Piper native isolate produces non-silent offline WAV and replays it',
        () async {
          await setNarrationMode(NarrationMode.device);
          var systemCalls = 0;
          messenger.setMockMethodCallHandler(channel, (_) async {
            systemCalls++;
            return Uint8List(240);
          });
          final local = NarrationClips(
            api,
            'learning',
            () => access,
            () => true,
            directory: Directory(fixture),
            windowsLibraries: dlls,
          );
          addTearDown(local.close);
          final source = 'test-${DateTime.now().microsecondsSinceEpoch}';
          Future<String> render(String text) async {
            final watch = Stopwatch()..start();
            final path = await local
                .audioFile(text, false, source: source)
                .timeout(const Duration(seconds: 25));
            debugPrint('Native passage in ${watch.elapsedMilliseconds} ms');
            expect(systemCalls, 0);
            expect(path, endsWith('.piper.wav'));
            final bytes = await File(path).readAsBytes();
            expect(ascii.decode(bytes.take(4).toList()), 'RIFF');
            expect(bytes.length, greaterThan(2048));
            final pcm = ByteData.sublistView(bytes);
            expect(
              [
                for (var i = 44; i + 1 < bytes.length; i += 2)
                  pcm.getInt16(i, Endian.little),
              ].any((v) => v.abs() > 64),
              isTrue,
            );
            return path;
          }

          final first = await render(
            'Good afternoon. Let us begin with cash flow.',
          );
          final second = await render('Welcome to the second exercise.');
          expect(
            await render('Good afternoon. Let us begin with cash flow.'),
            first,
          );
          expect(api.calls, isEmpty);
          await File(first).delete();
          await File(second).delete();
        },
      );
    }
    test(
      'Piper requires a dictionary and remains independent of Kokoro',
      () async {
        for (final key in ['model.onnx', 'tokens.txt', 'lexicon-en-us.txt']) {
          expect(await compatiblePack(root.path, balanced, 'High'), isNull);
          final f = File('${root.path}/piper/$key');
          await f.parent.create(recursive: true);
          await f.writeAsBytes([1]);
        }
        expect(await compatiblePack(root.path, balanced, 'High'), piper);
        expect(await compatiblePack(root.path, heart, piper), isNull);
        expect(await deviceVoice(root.path, george, 'High'), (
          pack: piper,
          voice: balanced,
        ));
        expect(await deviceVoice(root.path, instant, piper), isNull);
        expect(chosenVoice({}), balanced);
        expect(chosenVoice({'voice': george}), george);
        expect(chosenVoice({'voice': instant, 'cloudOnly': true}), balanced);
      },
    );
  });
  test('lookahead is bounded, skips current speech and crosses a chapter only if needed', () {
    final a = ['A', 'B', 'C', 'D', 'E', 'F'];
    expect(upcomingPassages(a, 0, next: () => throw StateError('unused')), [
      'B',
      'C',
      'D',
      'E',
    ]);
    expect(upcomingPassages(a, 4, next: () => ['G', 'H', 'I', 'J']), [
      'F',
      'G',
      'H',
      'I',
    ]);
    expect(upcomingPassages(a, 5), isEmpty);
  });
  test(
    'Cloud and device generation choices are exclusive and persist',
    () async {
      FlutterSecureStorage.setMockInitialValues({});
      for (final mode in NarrationMode.values) {
        await setNarrationMode(mode);
        final prefs = await voicePreferences();
        expect(narrationMode(prefs), mode);
        expect(allowsDeviceVoice(prefs), mode != NarrationMode.cloud);
        expect(allowsServerVoice(prefs), mode != NarrationMode.device);
      }
    },
  );
  test(
    'Device-only mode persists across concurrent pack and playback changes',
    () async {
      FlutterSecureStorage.setMockInitialValues({});
      expect(allowsServerVoice(await voicePreferences()), isTrue);
      await Future.wait([
        saveVoicePreferences({'pack': 'High'}),
        saveVoicePreferences({'localOnly': true}),
        saveVoicePreferences({'speed': 1.25}),
      ]);
      final saved = await voicePreferences();
      expect(saved['pack'], 'High');
      expect(saved['speed'], 1.25);
      expect(allowsServerVoice(saved), isFalse);
      await saveVoicePreferences({'pack': null});
      expect(allowsServerVoice(await voicePreferences()), isFalse);
      await saveVoicePreferences({'localOnly': false});
      expect(allowsServerVoice(await voicePreferences()), isTrue);
    },
  );
  test(
    'Recover an unpacked High voice without accepting partial or staging files',
    () async {
      final root = await Directory.systemTemp.createTemp('lifeos-pack-');
      addTearDown(() => root.delete(recursive: true));
      Future<void> make(String name) async {
        for (final key in [
          'model.onnx',
          'voices.bin',
          'tokens.txt',
          'lexicon-gb-en.txt',
          'lexicon-us-en.txt',
          'espeak-ng-data/phontab',
        ]) {
          final file = File('${root.path}/$name/$key');
          await file.parent.create(recursive: true);
          await file.writeAsBytes([123]);
        }
      }

      await make('High.stage');
      expect(await installedVoicePack(root.path, 'High'), isNull);
      await make('High');
      expect(await installedVoicePack(root.path, null), 'High');
      expect(await installedVoicePack(root.path, 'Standard'), 'High');
      FlutterSecureStorage.setMockInitialValues({});
      await rememberVoicePack(root.path, 'High');
      await make('Standard');
      await rememberVoicePack(root.path, 'Standard');
      expect((await voicePreferences())['pack'], 'High');
      expect(
        (await installedVoicePacks(root.path)).keys,
        unorderedEquals(['Standard', 'High']),
      );
      await saveVoicePreferences({'pack': 'Standard'});
      await rememberVoicePack(root.path, 'High');
      expect((await voicePreferences())['pack'], 'Standard');
      expect(await voicePackReady(root.path, 'High'), isTrue);
      expect(await installedVoicePack(root.path, 'Standard'), 'Standard');
      await File('${root.path}/High/voices.bin').writeAsBytes([]);
      expect(await installedVoicePack(root.path, 'High'), 'Standard');
    },
  );
  test(
    'Whole-course narration survives a pause, app restart and cache eviction',
    () async {
      FlutterSecureStorage.setMockInitialValues({});
      final root = await Directory.systemTemp.createTemp('lifeos-archives-');
      addTearDown(() => root.delete(recursive: true));
      final api = _AudioApi();
      final lines = ['Lesson one.', 'Lesson two.', 'Lesson three.'];
      NarrationClips make() => NarrationClips(
        api,
        'learning',
        () => true,
        () => true,
        directory: root,
      );
      final first = make(), a = NarrationArchive(first, 'course');
      var saved = 0;
      await a.prepare(lines, {}, () => saved < 2, (n) => saved = n);
      expect(saved, 2);
      expect(await a.present(), hasLength(2));
      first.close();
      final next = make(), b = NarrationArchive(next, 'course');
      await b.prepare(lines, {}, () => true, (n) => saved = n);
      expect(saved, 3);
      expect(api.calls, hasLength(3));
      next.budget = 0;
      await next.trim(await next.folder(), 'none');
      expect(await b.present(), hasLength(3));
      api.fail = const ApiFailure('No network', 503);
      final path = await next.audioFile(lines.first, false, source: 'course');
      expect(await File(path).length(), 128);
      expect(api.calls, hasLength(3));
      await b.remove();
      expect(await b.present(), isEmpty);
      next.close();
    },
  );
  test(
    'revised lessons recover the correct sentence and drop invalid offsets',
    () {
      final lines = spokenPassages(
        'A newer introduction. Next step. Final point.',
      );
      final anchor = voiceHash('prior') + voiceHash('Next step.');
      expect(resumeSpeech(lines, 0, voiceHash('new'), anchor), (
        at: 1,
        same: true,
      ));
      expect(resumeSpeech(['Updated text.'], 5, voiceHash('latest'), anchor), (
        at: 0,
        same: false,
      ));
      expect(
        spokenPassages('03/04/2026', monthFirst: true).single,
        contains('March'),
      );
    },
  );
  test('First sentence starts without waiting for another sentence', () {
    expect(spokenPassages('Good morning. Ready?'), ['Good morning.', 'Ready?']);
  });
  test('spoken text omits markup, external addresses and whitespace', () {
    expect(
      spokenPassages(
        '<h1>Heading</h1>  **Choice** https://example.com/end\n text',
      ),
      ['Heading Choice text'],
    );
    expect(spokenPassages('  \n '), isEmpty);
  });

  test('passages respect the worker limit without losing Unicode', () {
    final long = List.filled(200, '💡').join();
    final words = List.filled(80, 'A short sentence.').join(' ');
    final pieces = spokenPassages(words);
    expect(pieces.first.length, lessThanOrEqualTo(110));
    expect(pieces.every((p) => p.length <= 208 && p.endsWith('.')), isTrue);
    expect(pieces.join(' '), words);
    final split = spokenPassages('a$long');
    expect(split.every((p) => !p.runes.contains(0xfffd)), isTrue);
    expect(split.join(), 'a$long');
  });
}
