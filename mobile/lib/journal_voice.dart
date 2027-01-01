part of 'main.dart';

// One draft per open journal sheet. Recordings are never passed to the background music player.
class _VoiceDraft {
  _VoiceDraft(this.owner, this.row) : stamp = owner.journalRev;
  final _FocusAndWellbeingState owner;
  final Json? row;
  final int stamp;
  Uint8List? recording, original;
  bool remove = false,
      listening = false,
      capturing = false,
      busy = false,
      closed = false,
      saving = false;
  int elapsed = 0, serial = 0;
  String error = '';
  Timer? clock;
  VoidCallback refresh = () {};
  bool get valid => !closed && owner.writing && stamp == owner.journalRev;
  int get originalSeconds => row?['data']['voiceSeconds'] as int? ?? 0;
  bool get attached => recording != null || (!remove && originalSeconds > 0);
  bool get foreground =>
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;

  Future<void> discard() async {
    try {
      await _mindPlatform.invokeMethod<void>('voiceDiscard');
    } on Object {
      /* No native player on other platforms. */
    }
  }

  void interrupt({bool close = false}) {
    if (closed) return;
    serial++;
    closed = close;
    clock?.cancel();
    if (listening || capturing || busy) unawaited(discard());
    if (capturing && !close) error = 'Recording stopped when you left the journal. Tap Record to try again.';
    listening = capturing = busy = false;
    if (close) {
      recording = original = null;
      refresh = () {};
    } else {
      refresh();
    }
  }

  Future<void> run(Future<void> Function(int) action) async {
    if (!valid || busy || saving) return;
    final op = ++serial;
    busy = true;
    error = '';
    refresh();
    try {
      await action(op);
    } catch (e) {
      if (!valid || op != serial) return;
      if (e is ApiFailure && [401, 403, 423].contains(e.code)) {
        await owner.run(() async => throw e);
        return;
      }
      error = e is ApiFailure
          ? e.reason
          : 'Audio unavailable. You can still write a text entry.';
      await discard();
    } finally {
      if (valid && op == serial) {
        busy = false;
        refresh();
      }
    }
  }

  Future<void> start(int op) async {
    final allowed =
        await _mindPlatform.invokeMethod<bool>('voicePermission') ?? false;
    if (!valid || op != serial) return;
    if (!allowed) {
      throw const ApiFailure(
        'Allow microphone access to record a voice entry.',
      );
    }
    if (!foreground) throw const ApiFailure('Tap Record again to start.');
    final ok = await _mindPlatform.invokeMethod<bool>('voiceStart') ?? false;
    if (!valid || op != serial) return;
    if (!ok) {
      throw const ApiFailure(
        'Could not start the microphone. Check permission and tap Record again.',
      );
    }
    capturing = true;
    elapsed = 0;
    clock = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (!valid || !capturing || op != serial) {
        timer.cancel();
        return;
      }
      elapsed = timer.tick;
      if (elapsed >= 180) {
        unawaited(run(finish));
      } else {
        refresh();
      }
    });
  }

  Future<void> finish(int op) async {
    clock?.cancel();
    capturing = false;
    final bytes = await _mindPlatform.invokeMethod<Uint8List>('voiceFinish');
    if (!valid || op != serial) return;
    if (bytes == null || bytes.length < 32000) {
      throw const ApiFailure('Record for at least one second.');
    }
    recording = bytes;
  }

  Future<void> play(int op) async {
    if (recording == null && original == null) {
      final data = await owner.call('voice', {
        'id': row!['id'],
        'version': row!['version'],
      }, true);
      if (!valid || op != serial) return;
      original = base64Decode(data['voice'] as String);
    }
    if (!valid || op != serial || !foreground) return;
    final bytes = recording ?? original!;
    final ok =
        await _mindPlatform.invokeMethod<bool>('voicePlay', bytes) ?? false;
    if (!valid || op != serial) return;
    if (!ok) throw const ApiFailure('Could not play this entry.');
    listening = true;
    clock = Timer(Duration(milliseconds: bytes.length ~/ 32 + 250), () {
      if (valid && op == serial) {
        listening = false;
        refresh();
      }
    });
  }

  List<Widget> controls(VoidCallback draw) {
    refresh = draw;
    final seconds = recording == null
        ? originalSeconds
        : (recording!.length / 32000).ceil();
    return [
      if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
      if (busy)
        const LinearProgressIndicator()
      else if (capturing)
        actionButton('Stop · ${elapsed}s', Icons.stop, () => run(finish))
      else if (listening)
        actionButton('Stop playback', Icons.stop, () => interrupt())
      else if (attached) ...[
        actionButton(
          'Play recording · ${seconds}s',
          Icons.play_arrow,
          saving ? null : () => run(play),
        ),
        TextButton.icon(
          onPressed: saving
              ? null
              : () {
                  recording = null;
                  remove = originalSeconds > 0;
                  error = '';
                  draw();
                },
          icon: const Icon(Icons.delete_outline),
          label: const Text('Remove recording'),
        ),
      ] else ...[
        actionButton(
          'Record voice',
          Icons.mic_none,
          saving ? null : () => run(start),
        ),
        if (remove)
          TextButton(
            onPressed: saving
                ? null
                : () {
                    remove = false;
                    draw();
                  },
            child: const Text('Undo removal'),
          ),
        Text(
          'Up to three minutes. Audio stays on this phone until you save.',
          style: muted,
        ),
      ],
      gap(16),
    ];
  }
}
