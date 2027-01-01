import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:just_audio/just_audio.dart';
import 'package:path_provider/path_provider.dart';
import 'package:record/record.dart';

// Keep raw audio in memory. Only the account-scoped secure editor draft can checkpoint it.
const _bytesPerSecond = 16000 * 2;
const _limit = 600 * _bytesPerSecond;

Uint8List diaryWav(Uint8List pcm) {
  if (pcm.length < _bytesPerSecond || pcm.length > _limit || pcm.length.isOdd) {
    throw const FormatException('Record at least one second of audio.');
  }
  final wav = Uint8List(pcm.length + 44);
  final view = ByteData.sublistView(wav);
  void word(int offset, int value) =>
      view.setUint16(offset, value, Endian.little);
  void size(int offset, int value) =>
      view.setUint32(offset, value, Endian.little);
  wav.setAll(0, 'RIFF'.codeUnits);
  size(4, 36 + pcm.length);
  wav.setAll(8, 'WAVEfmt '.codeUnits);
  size(16, 16);
  word(20, 1);
  word(22, 1);
  size(24, 16000);
  size(28, _bytesPerSecond);
  word(32, 2);
  word(34, 16);
  wav.setAll(36, 'data'.codeUnits);
  size(40, pcm.length);
  wav.setAll(44, pcm);
  return wav;
}

class DiaryRecorder {
  final _recorder = AudioRecorder();
  final _data = BytesBuilder(copy: false);
  StreamSubscription<Uint8List>? _subscription;
  bool _aborted = false, _finishing = false, _failed = false;

  final levels = <double>[];
  int get duration => _data.length ~/ _bytesPerSecond;
  Uint8List? checkpoint() {
    if (_aborted || duration < 1) return null;
    final data = _data.toBytes();
    return diaryWav(Uint8List.sublistView(data, 0, data.length & ~1));
  }

  Future<void> setPaused(bool paused) async {
    if (paused) {
      await _recorder.pause();
    } else {
      await _recorder.resume();
    }
  }

  Future<bool> start(VoidCallback onEnd) async {
    if (!await _recorder.hasPermission() || _aborted) return false;
    final stream = await _recorder.startStream(
      const RecordConfig(
        encoder: AudioEncoder.pcm16bits,
        sampleRate: 16000,
        numChannels: 1,
      ),
    );
    if (_aborted) return false;
    _subscription = stream.listen(
      (data) {
        if (_aborted || _data.length >= _limit) return;
        final pcm = ByteData.sublistView(data);
        var peak = 0;
        for (int i = 0; i + 1 < data.length; i += 16) {
          final v = pcm.getInt16(i, Endian.little).abs();
          if (v > peak) peak = v;
        }
        levels.add((peak / 12000).clamp(0.0, 1.0));
        if (levels.length > 18) levels.removeAt(0);
        final left = _limit - _data.length;
        _data.add(
          data.length > left ? Uint8List.sublistView(data, 0, left) : data,
        );
        if (_data.length >= _limit && !_finishing) onEnd();
      },
      onDone: () {
        if (!_finishing && !_aborted) onEnd();
      },
      onError: (Object _) {
        _failed = true;
        if (!_finishing && !_aborted) onEnd();
      },
    );
    return true;
  }

  Future<Uint8List> finish() async {
    _finishing = true;
    try {
      await _recorder.stop();
    } catch (_) {
      _failed = true;
    }
    await _subscription?.cancel();
    final wav = checkpoint();
    if (wav == null) {
      throw FormatException(
        _failed
            ? 'Microphone interrupted before a second of audio was captured.'
            : 'Record at least one second of audio.',
      );
    }
    return wav;
  }

  Future<void> close() async {
    if (_aborted) return;
    _aborted = true;
    await _subscription?.cancel();
    try {
      await _recorder.dispose();
    } finally {
      _data.clear();
    }
  }
}

// One private playback across all visible entries. Do not publish voice clips
// in the music queue, lock-screen metadata, listening history or handoff.
class DiaryPlayback extends StatefulWidget {
  const DiaryPlayback({super.key, required this.load, required this.onPlay});
  final Future<Uint8List> Function() load;
  final VoidCallback onPlay;
  static void stopAll() => _Playback.current?.stop();
  @override
  State<DiaryPlayback> createState() => _Playback();
}

class _Playback extends State<DiaryPlayback> with WidgetsBindingObserver {
  static _Playback? current;
  int _generation = 0;
  AudioPlayer? _player;
  Directory? _folder;
  bool _loading = false, _failed = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!TickerMode.valuesOf(context).enabled && current == this) stop();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed && current == this) stop();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    stop(draw: false);
    super.dispose();
  }

  void stop({bool draw = true}) {
    _generation++;
    if (current == this) current = null;
    final player = _player, folder = _folder;
    _player = null;
    _folder = null;
    _loading = false;
    unawaited(_clean(player, folder));
    if (draw && mounted) setState(() {});
  }

  Future<void> _clean(AudioPlayer? player, Directory? folder) async {
    try {
      await player?.dispose();
    } on Object {
      /* already closed */
    }
    if (folder == null) return;
    // Native playback can briefly retain a file handle after disposal.
    for (var attempt = 0; attempt < 4; attempt++) {
      try {
        await folder.delete(recursive: true);
        return;
      } on PathNotFoundException {
        return;
      } on FileSystemException {
        await Future<void>.delayed(Duration(milliseconds: 80 << attempt));
      }
    }
  }

  Future<void> _toggle() async {
    if (_loading) {
      stop();
      return;
    }
    final active = _player;
    if (active != null) {
      try {
        if (active.playing) {
          await active.pause();
        } else {
          await active.play();
        }
      } on Object {
        if (mounted && active == _player) {
          _failed = true;
          stop();
        }
      }
      return;
    }
    current?.stop();
    current = this;
    final stamp = ++_generation;
    widget.onPlay();
    setState(() {
      _loading = true;
      _failed = false;
    });
    Directory? scratch;
    try {
      final bytes = await widget.load();
      if (!mounted || stamp != _generation) return;
      final cache = await getTemporaryDirectory();
      scratch = await cache.createTemp('diary-');
      final ogg =
          bytes.length >= 4 &&
          bytes[0] == 79 &&
          bytes[1] == 103 &&
          bytes[2] == 103 &&
          bytes[3] == 83;
      final ext = ogg ? 'ogg' : 'wav';
      final file = await File('${scratch.path}/voice.$ext').writeAsBytes(bytes);
      if (!mounted || stamp != _generation) return;
      _folder = scratch;
      scratch = null;
      final player = _player = AudioPlayer();
      await player.setFilePath(file.path);
      if (!mounted || stamp != _generation) return;
      player.processingStateStream.listen((state) {
        if (state == ProcessingState.completed && stamp == _generation) stop();
      });
      setState(() => _loading = false);
      await player.play();
    } on Object {
      if (mounted && stamp == _generation) {
        _failed = true;
        stop();
      }
    } finally {
      await _clean(null, scratch);
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = _player;
    return StreamBuilder<bool>(
      stream: p?.playingStream,
      builder: (ctx, snap) {
        final playing = p?.playing ?? false;
        return Row(
          children: [
            IconButton.filledTonal(
              tooltip: _loading
                  ? 'Cancel'
                  : playing
                  ? 'Pause recording'
                  : 'Play recording',
              icon: Icon(
                _loading
                    ? Icons.close
                    : playing
                    ? Icons.pause_rounded
                    : Icons.play_arrow_rounded,
              ),
              onPressed: _toggle,
            ),
            const SizedBox(width: 10),
            Expanded(
              child: _loading
                  ? const LinearProgressIndicator()
                  : p == null
                  ? Text(
                      _failed
                          ? 'Could not play recording. Try again.'
                          : 'Voice note',
                    )
                  : StreamBuilder<Duration>(
                      stream: p.positionStream,
                      builder: (_, pos) {
                        final value = pos.data ?? Duration.zero;
                        final max = p.duration?.inMilliseconds ?? 0;
                        return Slider(
                          value: max == 0
                              ? 0
                              : (value.inMilliseconds / max).clamp(0.0, 1.0),
                          onChanged: max <= 0
                              ? null
                              : (v) => p.seek(
                                  Duration(milliseconds: (v * max).round()),
                                ),
                        );
                      },
                    ),
            ),
            if (p != null && !_loading)
              IconButton(
                tooltip: 'Stop recording playback',
                icon: const Icon(Icons.stop_rounded),
                onPressed: stop,
              ),
          ],
        );
      },
    );
  }
}
