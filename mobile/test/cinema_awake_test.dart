import 'package:lifeos/main.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart' show AppLifecycleState;
import 'package:flutter_test/flutter_test.dart';
import 'package:video_player/video_player.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('lifeos/pip');
  const playing = VideoPlayerValue(
    duration: Duration(minutes: 95),
    isInitialized: true,
    isPlaying: true,
  );

  test('Visible playback keeps the phone awake without any PiP or library metadata', () async {
    final calls = <MethodCall>[];
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return true;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final lease = CinemaDisplayLease();
    void show(
      VideoPlayerValue v, {
      bool visible = true,
      AppLifecycleState phase = AppLifecycleState.resumed,
      bool pip = false,
    }) => lease.update(v, visible: visible, phase: phase, pip: pip);
    show(playing.copyWith(isPlaying: false));
    show(playing);
    for (int i = 0; i < 500; i++) {
      show(playing.copyWith(position: Duration(seconds: i)));
    }
    show(playing.copyWith(isBuffering: true));
    expect(calls.length, 1);
    show(playing.copyWith(isPlaying: false));
    show(playing);
    show(playing, visible: false);
    show(playing);
    show(playing, phase: AppLifecycleState.paused);
    show(playing, phase: AppLifecycleState.inactive, pip: true);
    show(playing.copyWith(isCompleted: true));
    show(playing);
    show(playing.copyWith(errorDescription: 'decode failed'));
    show(playing);
    final next = CinemaDisplayLease();
    next.update(playing, visible: true, phase: AppLifecycleState.resumed);
    lease.release();
    expect(calls.last.arguments, true);
    next.release();
    next.release();
    expect(calls.map((c) => c.method).toSet(), {'keepScreenOn'});
    expect(calls.map((c) => c.arguments), [
      for (int i = 0; i < 6; i++) ...[true, false],
    ]);
  });
}
