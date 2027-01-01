part of 'music.dart';

class MindPlayer {
  MindPlayer(this.draw);
  final VoidCallback draw;
  static const names = ['white', 'brown', 'pink', 'rain', 'ocean', 'piano'];
  List<int> levels = [0, 12, 0, 18, 0, 8, 0];
  int minutes = 30, fade = 3;
  String? path, fileName;
  bool busy = false, muted = false;
  final _players = <int, ja.AudioPlayer>{};
  StreamSubscription<dynamic>? _interruption, _noisy;
  Timer? _pulse;
  int _generation = 0;
  DateTime _at = DateTime.now();
  AudioSession? _session;
  bool get playing => _session != null || busy;
  double get _volume {
    if (muted) return 0;
    final seconds = DateTime.now().difference(_at).inMilliseconds / 1000;
    final remaining = minutes * 60 - seconds;
    if (minutes > 0 && remaining <= 0) return 0;
    double envelope = fade == 0
        ? 1
        : (seconds / fade).clamp(0.0, 1.0).toDouble();
    if (minutes > 0 && fade > 0) {
      envelope = math.min(envelope, remaining / fade);
    }
    return .28 * envelope;
  }

  String error = '';

  List<int> get audible => [
    for (var i = 0; i < levels.length; i++)
      if (levels[i] > 0 && (i < names.length || path != null)) i,
  ];

  void gain(int i, int n) {
    levels[i] = n;
    if (!busy && playing) {
      final player = _players[i];
      if (player == null && n > 0) {
        error = '';
        unawaited(_add(i, _generation));
      } else if (player != null && n == 0) {
        _players.remove(i);
        unawaited(player.dispose());
      } else if (player != null) {
        unawaited(player.setVolume(_volume * n / 100));
      }
    }
    draw();
  }

  Future<void> _add(int i, int rev) async {
    final player = ja.AudioPlayer(
      handleInterruptions: false,
      handleAudioSessionActivation: false,
    );
    _players[i] = player;
    bool current() => rev == _generation && identical(_players[i], player);
    try {
      await player.setVolume(0);
      if (!current()) return;
      if (i == names.length) {
        await player.setAudioSource(ja.AudioSource.uri(Uri.parse(path!)));
      } else {
        await player.setAsset('assets/mind/${names[i]}.mp3');
      }
      if (!current()) return;
      await player.setLoopMode(ja.LoopMode.one);
      if (!current() || busy) return;
      await player.setVolume(_volume * levels[i] / 100);
      if (current()) _start(i, player, rev);
    } catch (_) {
      if (!current()) return;
      if (busy) rethrow;
      _players.remove(i);
      levels[i] = 0;
      error = 'Could not add this sound. Check the audio file.';
      draw();
      await player.dispose();
    }
  }

  void _start(int i, ja.AudioPlayer player, int rev) {
    unawaited(
      player.play().catchError((Object _) {
        if (rev == _generation && identical(_players[i], player)) {
          unawaited(stop());
        }
      }),
    );
  }

  void volume() {
    if (busy) return;
    final gain = _volume;
    for (final entry in _players.entries) {
      final v = gain * levels[entry.key] / 100;
      if ((entry.value.volume - v).abs() > .0001) {
        unawaited(entry.value.setVolume(v));
      }
    }
  }

  // No periodic wake-ups while the level is steady.
  void _envelope(int rev) {
    if (rev != _generation) return;
    final elapsed = DateTime.now().difference(_at).inMilliseconds;
    final left = minutes * 60000 - elapsed;
    if (minutes > 0 && left <= 0) {
      unawaited(stop());
      return;
    }
    volume();
    final ramp = fade * 1000;
    if (minutes == 0 && elapsed >= ramp) return;
    final wait = elapsed < ramp || left <= ramp ? 200 : left - ramp;
    _pulse = Timer(Duration(milliseconds: wait), () => _envelope(rev));
  }

  void mute() {
    muted = !muted;
    volume();
    draw();
  }

  Future<void> play() async {
    if (playing) return;
    error = '';
    final chosen = audible;
    if (chosen.isEmpty) {
      throw const ApiFailure('Turn up a sound first.');
    }
    final rev = ++_generation;
    busy = true;
    muted = false;
    draw();
    try {
      final session = await AudioSession.instance;
      if (rev != _generation) return;
      _session = session;
      if (!await session.setActive(true)) {
        throw const ApiFailure('Audio focus is unavailable.');
      }
      if (rev != _generation) return;
      _interruption = session.interruptionEventStream.listen((e) {
        if (e.begin) unawaited(stop());
      });
      _noisy = session.becomingNoisyEventStream.listen((_) {
        unawaited(stop());
      });
      await Future.wait(chosen.map((i) => _add(i, rev)));
      if (rev != _generation) return;
      _at = DateTime.now();
      busy = false;
      _envelope(rev);
      for (final entry in _players.entries) {
        _start(entry.key, entry.value, rev);
      }
      _remote?.mixState(this);
      draw();
    } catch (_) {
      if (rev != _generation) return;
      await stop();
      throw const ApiFailure(
        'Could not start the mix. Check your audio file and device.',
      );
    }
  }

  Future<void> stop() async {
    final rev = ++_generation;
    _pulse?.cancel();
    final players = _players.values.toList();
    error = '';
    _players.clear();
    final session = _session;
    _session = null;
    busy = false;
    muted = false;
    if (_remote?.mind == this) _remote?.mixState(null);
    final interruption = _interruption, noisy = _noisy;
    _interruption = null;
    _noisy = null;
    draw();
    await interruption?.cancel();
    await noisy?.cancel();
    await Future.wait(players.map((p) => p.dispose()));
    if (_generation == rev &&
        session != null &&
        _remote?.host?._audio?.playing != true &&
        _remote?.book?.playing != true) {
      await session.setActive(false);
    }
  }
}
