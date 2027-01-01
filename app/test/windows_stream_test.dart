import 'dart:async';
import 'dart:io';

import 'package:lifeos/music.dart' show createMusicPlayer;
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:just_audio/just_audio.dart';
import 'package:just_audio_media_kit/just_audio_media_kit.dart';

void main() {
  final clip = Platform.environment['LIFEOS_TEST_MP3'];
  test(
    'Windows streams authenticated audio and pauses the native decoder',
    () async {
      TestWidgetsFlutterBinding.ensureInitialized();
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      addTearDown(() => debugDefaultTargetPlatformOverride = null);
      JustAudioMediaKit.ensureInitialized(
        libmpv: File('build/windows/x64/runner/Release/libmpv-2.dll')
            .absolute
            .path,
      );
      final bytes = await File(clip!).readAsBytes();
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() => server.close(force: true));
      var authenticated = false;
      server.listen((r) async {
        final res = r.response;
        if (r.headers.value('authorization') != 'Bearer synthetic') {
          res.statusCode = 401;
        } else {
          authenticated = true;
          final range = r.headers.value('range');
          final offset = range == null
              ? 0
              : int.parse(range.split('=').last.split('-').first);
          res.headers.set('Content-Type', 'audio/mpeg');
          res.headers.set('Accept-Ranges', 'bytes');
          if (range != null) {
            res.statusCode = 206;
            res.headers.set(
              'Content-Range',
              'bytes $offset-${bytes.length - 1}/${bytes.length}',
            );
          }
          res.contentLength = bytes.length - offset;
          res.add(bytes.sublist(offset));
        }
        await res.close();
      });
      final player = createMusicPlayer(
        AndroidEqualizer(),
        AndroidLoudnessEnhancer(),
      );
      addTearDown(player.dispose);
      await player.setVolume(0);
      await player
          .setAudioSource(
            AudioSource.uri(
              Uri.http(
                '127.0.0.1:${server.port}',
                '/api/v1/music/file/example',
              ),
              headers: const {'Authorization': 'Bearer synthetic'},
            ),
            initialPosition: Duration.zero,
          )
          .timeout(const Duration(seconds: 12));
      expect(authenticated, isTrue);
      unawaited(player.play());
      await player.positionStream
          .firstWhere((v) => v.inMilliseconds > 150)
          .timeout(const Duration(seconds: 8));
      await player.pause();
      expect(player.playing, isFalse);
    },
    skip: !Platform.isWindows || clip == null,
  );
}
