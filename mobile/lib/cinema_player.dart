part of 'main.dart';

// Stored seconds shift the cue. video_player shifts its lookup clock instead.
Duration cinemaCaptionClock(double seconds) =>
    Duration(milliseconds: -(seconds * 1000).round());
final _cinemaCompact = ValueNotifier<bool>(false);
// A native PiP player is independent from the compact mode of the main window.
final _cinemaFloating = ValueNotifier<PaneWindow?>(null);
const _pipChannel = MethodChannel('lifeos/pip');
const _playbackControls = MethodChannel('lifeos/playback');

// Only a visible movie may hold the Android window awake. This path is
// independent of media controls and PiP, which private films never advertise.
class CinemaDisplayLease {
  static int _count = 0;
  bool _held = false;
  void update(
    VideoPlayerValue? video, {
    required bool visible,
    required AppLifecycleState? phase,
    bool pip = false,
  }) {
    final watching =
        visible &&
        (phase == AppLifecycleState.resumed ||
            (pip && phase == AppLifecycleState.inactive)) &&
        video != null &&
        video.isInitialized &&
        video.isPlaying &&
        !video.isCompleted &&
        !video.hasError;
    _change(watching);
  }

  void release() => _change(false);
  void _change(bool value) {
    if (value == _held) return;
    _held = value;
    _count += value ? 1 : -1;
    if (_count == (value ? 1 : 0)) {
      unawaited(
        _pipChannel
            .invokeMethod<bool>('keepScreenOn', value)
            .catchError((_) => false),
      );
    }
  }
}

String _mediaTime(Duration duration) {
  String two(int n) => n.toString().padLeft(2, '0');
  return [
    if (duration.inHours > 0) duration.inHours.toString(),
    two(duration.inMinutes % 60),
    two(duration.inSeconds % 60),
  ].join(':');
}

class _CinemaPlayer extends StatefulWidget {
  const _CinemaPlayer({
    required this.home,
    required this.items,
    required this.initial,
    required this.offline,
    required this.revision,
  });
  final _CinemaState home;
  final List<Json> items;
  final Json initial;
  final bool offline;
  final int revision;
  @override
  State<_CinemaPlayer> createState() => _PlayerState();
}

class _PlayerState extends State<_CinemaPlayer> with WidgetsBindingObserver {
  late final _CinemaState home = widget.home;
  late final bool isPrivate = home.private;
  bool get offlinePlayback => widget.offline;
  List<Json> get playlistItems => widget.items;
  late final MediaRoom together = MediaRoom(
    'Watch together',
    (v) async {
      if (!active || isPrivate || widget.offline) {
        throw StateError('Cinema closed');
      }
      return home.call('room', {'room': v});
    },
    () => {
      'ready':
          !loading &&
          player?.value.isInitialized == true &&
          player?.value.isBuffering == false,
      'speed': speed,
      'item': item['id'],
      'position': (player?.value.position.inMilliseconds ?? 0) / 1000,
      'playing': player?.value.isPlaying ?? false,
    },
    (state) async {
      if (!active || loading) {
        return;
      }
      if (item['id'] != state['item']) {
        await roomItem(state['item'], paused: true);
      }
      final value = player?.value;
      if (!active || loading || value == null || !value.isInitialized) {
        return;
      }
      final pos = Duration(
        milliseconds: ((state['position'] as num) * 1000).round(),
      );
      if (state['speed'] is num && speed != state['speed']) {
        speed = (state['speed'] as num).toDouble();
        await player?.setPlaybackSpeed(speed);
        await dub?.setPlaybackSpeed(speed);
      }
      if ((value.position - pos).abs().inMilliseconds > 900) {
        await seek(pos);
      }
      if (player?.value.isPlaying != state['playing']) {
        await playPause();
      }
    },
    onEntered: () => home.connect.suspendForRoom(),
    onRevoked: () async {
      cancelAdvance();
      await player?.pause();
      await dub?.pause();
      if (mounted && active) {
        notice(context, 'Shared playback paused. Check access and sharing.');
      }
    },
  );
  Future<void> roomItem(String id, {bool paused = false}) async {
    if (!active || isPrivate || widget.offline) {
      return;
    }
    var target = widget.items.indexWhere(
      (x) => x['id'] == id && x['shared'] == true,
    );
    if (target < 0) {
      final result = await home.call('room', {
        'room': {'action': 'resolve', 'item': id},
      });
      if (!active ||
          isPrivate ||
          result['media']?['shared'] != true ||
          result['media']['id'] != id) {
        return;
      }
      target = widget.items.length;
      widget.items.add(result['media']);
    }
    await move(target, keepPaused: paused);
  }

  late int index = math.max(
    0,
    widget.items.indexWhere((v) => v['id'] == widget.initial['id']),
  );
  Json get item => widget.items[index];
  String quality = 'original';
  int qualityGeneration = 0;
  String preparing = '';
  int sourceHeight = 0;
  bool get canRender =>
      !widget.offline &&
      home.renderEnabled &&
      !home.restricted &&
      item['owned'] == true &&
      item['size'] <= 1536 * 1024 * 1024;
  List<String> get options => [
    for (final q in ['360p', '480p', '720p', '1080p'])
      if (renditions.contains(q) ||
          canRender &&
              (sourceHeight == 0 ||
                  int.parse(q.substring(0, q.length - 1)) <= sourceHeight))
        q,
  ];
  Future<void> pickQuality(String q) async {
    if (!active || loading || widget.offline) {
      return;
    }
    final stamp = ++qualityGeneration;
    final episode = item;
    bool current() =>
        active && stamp == qualityGeneration && identical(episode, item);
    setState(() => preparing = '');
    if (q == quality && error.isEmpty) {
      return;
    }
    if (q != 'compatible' &&
        q != 'original' &&
        q != 'auto' &&
        !renditions.contains(q)) {
      if (!canRender) {
        return;
      }
      setState(() => preparing = q);
      try {
        await home.call('render', {'id': episode['id'], 'quality': q});
        while (current()) {
          final data = await home.call('render', {
            'id': episode['id'],
            'quality': 'status',
          });
          if (!current()) {
            return;
          }
          final Json profiles = data['quality'] ?? <String, dynamic>{};
          setState(() => episode['quality'] = profiles);
          if (profiles[q] == 'ready') {
            break;
          }
          if (!['working', 'queued'].contains(profiles[q])) {
            throw const ApiFailure(
              'Unable to prepare this quality. Try the original.',
            );
          }
          await Future<void>.delayed(const Duration(seconds: 5));
        }
      } catch (e) {
        if (mounted && current()) {
          setState(() => preparing = '');
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(
              content: Text(
                'Could not prepare this quality. The original is still available.',
              ),
            ),
          );
        }
        return;
      }
    }
    if (!current()) {
      return;
    }
    final v = player?.value;
    final pause =
        v != null &&
        v.isInitialized &&
        !v.isPlaying &&
        !v.isCompleted &&
        !v.hasError;
    quality = q;
    await move(index, keepPaused: pause);
  }

  Widget qualityMenu() => PopupMenuButton<String>(
    tooltip: 'Playback quality',
    initialValue: preparing.isNotEmpty ? preparing : quality,
    onSelected: (q) => unawaited(pickQuality(q)),
    itemBuilder: (_) => [
      PopupMenuItem(
        value: 'original',
        child: Text(
          sourceHeight == 0 ? 'Original' : 'Original · ${sourceHeight}p',
        ),
      ),
      if (!widget.offline)
        const PopupMenuItem(
          value: 'compatible',
          child: Text('Compatible · up to 720p'),
        ),
      if (!widget.offline && renditions.any((v) => v != 'copy'))
        const PopupMenuItem(value: 'auto', child: Text('Auto')),
      if (!widget.offline)
        for (final q in options)
          PopupMenuItem(
            value: q,
            child: Text(
              q == preparing
                  ? 'Preparing $q'
                  : renditions.contains(q)
                  ? q
                  : '$q · Prepare',
            ),
          ),
      if (!widget.offline && renditions.contains('copy'))
        const PopupMenuItem(value: 'copy', child: Text('Remux')),
    ],
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (preparing.isNotEmpty) ...[
            const SizedBox.square(
              dimension: 14,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
            gapX(6),
          ],
          Text(
            preparing.isNotEmpty
                ? preparing
                : quality == 'original'
                ? sourceHeight > 0
                      ? '${sourceHeight}p'
                      : 'Original'
                : quality == 'auto'
                ? 'Auto'
                : quality == 'copy'
                ? 'Remux'
                : quality == 'compatible'
                ? 'Compatible'
                : quality,
            style: const TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.bold,
              fontSize: 14,
            ),
          ),
          const Icon(Icons.expand_more, size: 18),
        ],
      ),
    ),
  );

  List<String> get renditions => (item['quality'] as Json? ?? {}).entries
      .where((entry) => entry.value == 'ready')
      .map((entry) => entry.key)
      .toList();
  CinemaStorage? progressive;
  VideoPlayerController? player, dub;
  final idleVideo = ValueNotifier<VideoPlayerValue?>(null);
  List<VideoAudioTrack> tracks = [];
  bool captionsOff = false;
  String error = '', caption = '', voice = '';
  int serial = 0;
  bool stretch = false,
      fullscreen = false,
      loading = false,
      ended = false,
      wasPlaying = false;
  bool get active => mounted && home.valid(widget.revision);
  double offset = 0, speed = 1;
  late double level = isPrivate ? 0.0 : 1.0;
  bool pip = false, pipAvailable = false;

  PaneWindow? floating;
  bool switchingCompact = false;
  Future<void> changeCompact(bool enable, {bool close = false}) async {
    if (!windowsClient || switchingCompact || !mounted) {
      return;
    }
    if (enable &&
        (floating != null ||
            !active ||
            isPrivate ||
            !home.widget.visible ||
            player?.value.isInitialized != true)) {
      return;
    }
    switchingCompact = true;
    try {
      if (enable) {
        if (fullscreen) {
          await _window.invokeMethod<void>('restore');
          if (!active || !home.widget.visible) {
            return;
          }
          fullscreen = false;
        }
        final ratio = player!.value.aspectRatio.clamp(1.0, 2.2);
        final pane = PaneWindow(
          'cinemapip',
          'Cinema',
          () => unawaited(changeCompact(false, close: true)),
          size: Size(460, 460 / ratio),
          constraints: const BoxConstraints(minWidth: 320, minHeight: 180),
          pinned: true,
        );
        setState(() {
          floating = pane;
          pip = true;
        });
        _cinemaFloating.value = pane;
        return;
      }
      final pane = floating;
      if (pane == null) {
        return;
      }
      if (!close) {
        unawaited(pane.place('present'));
      }
      setState(() {
        floating = null;
        pip = false;
      });
      if (_cinemaFloating.value == pane) {
        _cinemaFloating.value = null;
      }
      pane.dispose();
      if (!active) {
        return;
      }
      if (close) {
        save();
        unawaited(player?.pause());
        unawaited(dub?.pause());
        home.dismissPlayer();
      } else if (!home.widget.visible) {
        home.api.launchApp?.call('cinema');
      }
    } on Object {
      if (mounted) {
        notice(context, 'The mini player is unavailable.');
      }
    } finally {
      switchingCompact = false;
    }
  }

  Future<void> attachPrepared(Json snapshot) async {
    final c = home.stagedController!;
    final ticket = home.stagedCinema!;
    home.stagedController = null;
    home.stagedCinema = null;
    player = c;
    localPlayback = ticket['grant'] as Json?;
    guardPlayback(
      ++serial,
      DateTime.parse(ticket['expiresAt']),
      ticket['path'],
    );
    loading = true;
    speed = number(snapshot['speed']);
    timings = Json.of(item['progress']?['timing'] ?? <String, dynamic>{});
    if (snapshot['cancelled'] == true) {
      stopAfter = index;
    }
    try {
      // The prepared controller was aligned to the release checkpoint
      // before ownership changed. Reuse the decoded frame and selected rate.
      await c.setVolume(level);
      if (!active || c != player) {
        return;
      }
      c.addListener(changed);
      _updateDisplay();
      if (c.isAudioTrackSupportAvailable()) {
        try {
          tracks = await c.getAudioTracks();
        } catch (_) {}
      }
      if (!active || c != player) {
        return;
      }
      final captions = snapshot['caption'] as String;
      if (captions.isNotEmpty &&
          item['metadata']['captions']?.contains(captions) == true) {
        await subtitles(captions);
      } else {
        captionsOff = true;
      }
      final audio = snapshot['audio'] as String;
      if (audio.isNotEmpty &&
          (audio.startsWith('native:') ||
              item['metadata']['audio']?.contains(audio) == true)) {
        await sound(audio);
      }
      if (!active || c != player) {
        return;
      }
      if (snapshot['playing'] == true) {
        await c.play();
      }
      heartbeat = Timer.periodic(const Duration(seconds: 10), (_) {
        save();
        pushControls();
      });
    } catch (_) {
      error = 'Could not resume this title. Try the original.';
    } finally {
      if (active) {
        setState(() => loading = false);
      }
    }
  }

  Future<void> updatePip() async {
    if (windowsClient) {
      return;
    }
    final v = player?.value;
    if (isPrivate || !active || v == null || !v.isInitialized) {
      return;
    }
    try {
      final supported =
          await _pipChannel.invokeMethod<bool>('state', {
            'playing': v.isPlaying && !v.isCompleted,
            'ratio': v.aspectRatio,
          }) ==
          true;
      if (mounted && supported != pipAvailable) {
        setState(() => pipAvailable = supported);
      }
    } on Object {
      /* Playback still works without PiP. */
    }
  }

  Future<void> enterPip() async {
    if (windowsClient) {
      await changeCompact(true);
      return;
    }
    if (isPrivate || !active) {
      return;
    }
    try {
      await updatePip();
      if (active && await _pipChannel.invokeMethod<bool>('enter') == true) {
        return;
      }
    } on Object {
      /* Some devices disable PiP per application. */
    }
    if (mounted && active) {
      notice(
        context,
        'Allow picture-in-picture in Android settings to use the mini player.',
      );
    }
  }

  Timer? heartbeat, expires;
  Timer? renewal, upNext;
  int countdown = 0;
  int? stopAfter;
  bool browsingQueue = false;
  bool advanceWhenClosed = false, explicitPause = false;
  void stopAdvance() {
    advanceWhenClosed = false;
    stopAfter = index;
    cancelAdvance();
  }

  bool get canAdvance {
    if (!active ||
        movedAway ||
        explicitPause ||
        stopAfter == index ||
        index + 1 >= widget.items.length ||
        home.screen == null ||
        !isPrivate && home.connect.moving) {
      return false;
    }
    final id = widget.items[index + 1]['id'];
    return (!widget.offline || home.saved.contains(id)) &&
        home.movies.any((m) => m['id'] == id);
  }

  Future<void> pauseByUser() async {
    explicitPause = true;
    advanceWhenClosed = false;
    cancelAdvance();
    await player?.pause();
    await dub?.pause();
  }

  void cancelAdvance() {
    upNext?.cancel();
    if (countdown > 0 && mounted) {
      setState(() => countdown = 0);
    }
  }

  void scheduleNext() {
    upNext?.cancel();
    if (!canAdvance) {
      return;
    }
    if (browsingQueue) {
      advanceWhenClosed = true;
      return;
    }
    setState(() => countdown = 5);
    final token = serial;
    upNext = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (!canAdvance || serial != token || player?.value.isCompleted != true) {
        timer.cancel();
        if (mounted) {
          cancelAdvance();
        }
        return;
      }
      if (countdown <= 1) {
        timer.cancel();
        unawaited(move(index + 1));
        return;
      }
      setState(() => countdown--);
    });
  }

  final started = DateTime.now().millisecondsSinceEpoch;
  Json? localPlayback;
  String? audioPath;
  int captionRevision = 0;
  String rawCaptions = '', skipMode = 'ask';
  double drift = 0;
  Json timings = {};
  double? skipped;
  ({double time, double offset})? anchor;
  bool previewing = false;
  List<Json> chapterList(Json metadata) {
    final duration = player?.value.duration ?? Duration.zero;
    final saved = rows(metadata['chapters']);
    final own = cinemaValidChapters(saved, duration) ? saved : <Json>[];
    if (own.any((x) => isSkip(x['name']))) {
      return own;
    }
    final generated = rows(item['findings']?['skips']);
    return generated.length >= 2 && cinemaValidChapters(generated, duration)
        ? generated
        : own;
  }

  bool isSkip(String name) => RegExp(
    r'^(intro|opening|recap|opening credits|credits)$',
    caseSensitive: false,
  ).hasMatch(name.trim());
  String captionText(String raw, double slope) {
    if (slope == 0) {
      return raw;
    }
    String pad(int n, int count) => n.toString().padLeft(count, '0');
    return raw
        .split('\n')
        .map((line) {
          if (!line.contains('-->')) {
            return line;
          }
          return line.replaceAllMapped(
            RegExp(r'(?:(\d+):)?(\d\d):(\d\d)\.(\d\d\d)'),
            (match) {
              final ms =
                  int.parse(match[1] ?? '0') * 3600000 +
                  int.parse(match[2]!) * 60000 +
                  int.parse(match[3]!) * 1000 +
                  int.parse(match[4]!);
              final value = (ms * (1 + slope)).round();
              return '${pad(value ~/ 3600000, 2)}:${pad(value ~/ 60000 % 60, 2)}:${pad(value ~/ 1000 % 60, 2)}.${pad(value % 1000, 3)}';
            },
          );
        })
        .join('\n');
  }

  Future<void> retime(
    double seconds,
    double slope, {
    bool persist = false,
  }) async {
    final c = player;
    if (!active || c == null || caption.isEmpty) {
      return;
    }
    if (!seconds.isFinite ||
        seconds.abs() > 60 ||
        !slope.isFinite ||
        slope.abs() > .05) {
      notice(context, 'Check both points. This adjustment is too large.');
      return;
    }
    final revision = captionRevision;
    if (slope != drift && rawCaptions.isNotEmpty) {
      await c.setClosedCaptionFile(
        Future.value(WebVTTCaptionFile(captionText(rawCaptions, slope))),
      );
    }
    if (revision != captionRevision || !active || c != player) {
      return;
    }
    c.setCaptionOffset(cinemaCaptionClock(seconds));
    setState(() {
      offset = seconds;
      drift = slope;
      previewing = !persist;
      if (persist) {
        timings[caption] = {'offset': seconds, 'rate': slope};
        anchor = null;
      }
    });
    if (persist) {
      item['progress']['timing'] = Json.of(timings);
      if (caption.isNotEmpty) {
        unawaited(home.storeCaptionEdit(item, caption, timing: true));
      }
      save();
    }
  }

  void timingAction(double value) {
    final pos = (player?.value.position.inMilliseconds ?? 0) / 1000 - offset;
    final guess = item['findings']?['suggestions']?[caption];
    if (value == 100) {
      setState(() => anchor = (time: pos, offset: offset));
      notice(
        context,
        'Seek at least 30 seconds ahead, adjust the timing, then preview both points.',
      );
      return;
    }
    if (value == 101) {
      final a = anchor;
      if (a == null || (pos - a.time).abs() < 30) {
        notice(context, 'Choose points at least 30 seconds apart.');
        return;
      }
      final slope = (offset - a.offset) / (pos - a.time);
      unawaited(retime(a.offset - slope * a.time, slope));
      return;
    }
    if (value == 102 && guess != null) {
      unawaited(
        retime(
          (guess['offset'] as num).toDouble(),
          (guess['rate'] as num).toDouble(),
        ),
      );
      return;
    }
    if (value == 103) {
      unawaited(retime(offset, drift, persist: true));
      return;
    }
    if (value == 104) {
      final saved = timings[caption];
      unawaited(
        retime(
          (saved?['offset'] as num?)?.toDouble() ?? 0,
          (saved?['rate'] as num?)?.toDouble() ?? 0,
          persist: true,
        ),
      );
      return;
    }
    unawaited(retime(value, 0, persist: anchor == null && !previewing));
  }

  void guardPlayback(int version, DateTime until, String path) {
    bool current() => active && serial == version;
    if (!current()) {
      return;
    }
    expires?.cancel();
    renewal?.cancel();
    final left = until.difference(DateTime.now());
    expires = Timer(left, () {
      if (current()) {
        home.lock();
      }
    });
    if (left.inSeconds <= 30) {
      return;
    }
    Future<void> refresh() async {
      if (!current()) {
        return;
      }
      try {
        late DateTime next;
        if (localPlayback != null) {
          final access = await home.permission(item, renew: true);
          if (!current()) {
            return;
          }
          next = DateTime.fromMillisecondsSinceEpoch(access['playUntil']);
          if (next.isAfter(until)) {
            final live = {...access, 'until': access['playUntil']};
            final extended = await _media.invokeMethod<bool>('renewCinema', {
              ...live,
              'uri': path,
            });
            if (!current()) {
              return;
            }
            if (extended != true) {
              home.lock();
              return;
            }
            localPlayback = live;
          }
        } else {
          final result = await home.call('stream', {
            'id': item['id'],
            'path': path,
          });
          if (!current()) {
            return;
          }
          next = DateTime.parse(result['expiresAt']);
          final audio = audioPath;
          if (audio != null && voice.isNotEmpty) {
            await home.call('stream', {
              'id': item['id'],
              'asset': voice,
              'path': audio,
            });
          }
        }
        if (current() &&
            until.isAfter(DateTime.now()) &&
            next.difference(until).inMilliseconds.abs() > 1000) {
          guardPlayback(version, next, path);
        }
      } catch (e) {
        if (!current()) {
          return;
        }
        if (e is ApiFailure && [401, 403, 404, 423].contains(e.code)) {
          home.lock();
          return;
        }
        if (until.difference(DateTime.now()).inSeconds > 20) {
          renewal = Timer(const Duration(seconds: 15), refresh);
        }
      }
    }

    renewal = Timer(
      Duration(
        seconds: math.min(
          localPlayback != null ? 600 : 10800,
          math.max(15, left.inSeconds - 120),
        ),
      ),
      refresh,
    );
  }

  final _display = CinemaDisplayLease();

  void _updateDisplay() {
    if (!Platform.isAndroid) return;
    _display.update(
      player?.value,
      visible:
          active && (home.widget.visible || pip) && !home.api.obscured.value,
      phase: WidgetsBinding.instance.lifecycleState,
      pip: pip,
    );
  }

  @override
  void didUpdateWidget(_CinemaPlayer oldWidget) {
    super.didUpdateWidget(oldWidget);
    _updateDisplay();
  }

  Future<void> sync = Future.value();
  @override
  void initState() {
    super.initState();
    if (!isPrivate && !widget.offline) {
      home.output = this;
    }
    final invitation = home.roomInvite;
    home.roomInvite = null;
    if (invitation != null && !widget.offline && !isPrivate) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active) {
          unawaited(together.command('join', code: invitation));
        }
      });
    }
    if (!windowsClient) {
      unawaited(
        SystemChrome.setPreferredOrientations(const [
          DeviceOrientation.landscapeLeft,
          DeviceOrientation.landscapeRight,
        ]),
      );
    }
    WidgetsBinding.instance.addObserver(this);
    if (Platform.isAndroid) home.api.obscured.addListener(_updateDisplay);
    if (!isPrivate) {
      _pipChannel.setMethodCallHandler((call) async {
        if (call.method != 'mode' || !active) {
          return;
        }
        setState(() => pip = call.arguments == true);
        if (pip) {
          home.api.obscured.value = false;
        }
        _updateDisplay();
        if (!pip &&
            WidgetsBinding.instance.lifecycleState ==
                AppLifecycleState.paused) {
          await player?.pause();
        }
      });
      _playbackControls.setMethodCallHandler((call) async {
        if (!active) {
          return;
        }
        switch (call.method) {
          case 'play':
            if (player?.value.isPlaying != true) {
              await playPause();
            }
            break;
          case 'pause':
            await pauseByUser();
            break;
          case 'seek':
            await seek(Duration(milliseconds: call.arguments as int));
            break;
          case 'next':
            await move(index + 1);
            break;
          case 'previous':
            await move(index - 1);
            break;
        }
      });
    }
    if (!isPrivate &&
        home.stagedRequest != null &&
        home.stagedController != null) {
      final data = home.stagedRequest!;
      home.stagedRequest = null;
      unawaited(attachPrepared(data));
    } else {
      unawaited(move(index, keepPaused: invitation != null));
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState phase) {
    _updateDisplay();
    if (phase == AppLifecycleState.resumed) {
      pushControls();
      unawaited(updatePip());
    }
    if (pip && active && !isPrivate && phase != AppLifecycleState.detached) {
      home.api.obscured.value = false;
    }
  }

  static const _window = MethodChannel('lifeos/window');
  void changeFullscreen() {
    setState(() => fullscreen = !fullscreen);
    if (windowsClient) {
      unawaited(
        _window.invokeMethod<void>(fullscreen ? 'fullscreen' : 'restore'),
      );
    } else {
      unawaited(
        SystemChrome.setEnabledSystemUIMode(
          fullscreen ? SystemUiMode.immersiveSticky : SystemUiMode.edgeToEdge,
        ),
      );
    }
  }

  Future<void> playPause() async {
    if (!isPrivate && home.connect.moving) {
      return;
    }
    final c = player;
    if (!active || loading || c == null || !c.value.isInitialized) {
      return;
    }
    if (c.value.isPlaying) {
      await pauseByUser();
      return;
    }
    explicitPause = false;
    if (c.value.isCompleted) {
      await seek(Duration.zero);
    }
    if (active && c == player) {
      await c.play();
    }
  }

  void pushControls() {
    if (windowsClient) {
      return;
    }
    final v = player?.value;
    if (!active ||
        isPrivate ||
        v == null ||
        !v.isInitialized ||
        WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    unawaited(
      _playbackControls
          .invokeMethod<void>('state', {
            'name': _title(item),
            'duration': v.duration.inMilliseconds,
            'position': v.position.inMilliseconds,
            'playing': v.isPlaying,
            'speed': speed,
          })
          .catchError((_) {}),
    );
  }

  bool claiming = true, movedAway = false;
  // Only elapsed, unbuffered playback. Seeking and sleep never create history.
  int? playingFrom;
  final observed = <List<int>>[];
  void observePlayback(bool playing) {
    final at = DateTime.now().millisecondsSinceEpoch;
    final from = playingFrom;
    final allowed =
        !isPrivate &&
        !widget.offline &&
        !home.restricted &&
        home.access['pinEnabled'] != true;
    playingFrom = playing && allowed ? at : null;
    if (!allowed) {
      observed.clear();
      return;
    }
    if (from == null || at <= from || at - from > 15000) return;
    if (observed.isNotEmpty &&
        observed.last.last == from &&
        at - observed.last.first <= 30000) {
      observed.last[1] = at;
    } else {
      if (observed.length >= 40) observed.removeAt(0);
      observed.add([from, at]);
    }
  }

  void save() {
    if (movedAway) {
      return;
    }
    final controller = player;
    final v = controller?.value;
    if (!active ||
        v == null ||
        !v.isInitialized ||
        v.duration.inMilliseconds <= 0 ||
        v.position == Duration.zero && !v.isCompleted) {
      return;
    }
    final current = item;
    observePlayback(v.isPlaying && !v.isCompleted && !v.isBuffering);
    final viewed = observed.toList();
    observed.clear();
    final progress = {
      ...Json.of(current['progress']),
      'caption': captionsOff ? 'off' : caption,
      'captionOffset': timings.isEmpty
          ? (current['progress']?['captionOffset'] ?? 0)
          : 0,
      'timing': Json.of(timings),
      'skipMode': skipMode,
      'position': v.isCompleted
          ? 0
          : math.min(v.position.inMilliseconds, v.duration.inMilliseconds) /
                1000,
      'duration': v.duration.inMilliseconds / 1000,
      'watched': v.isCompleted,
      'playedAt': DateTime.now().toUtc().toIso8601String(),
    };
    current['progress'] = progress;
    final revision = widget.revision;
    final operation =
        isPrivate ||
            home.access['pinEnabled'] == true ||
            home.restricted ||
            widget.offline
        ? ''
        : v.isPlaying && !v.isCompleted
        ? claiming
              ? 'start'
              : 'watch'
        : 'pause';
    if (operation == 'start') {
      claiming = false;
    }
    sync = sync
        .then((_) async {
          if (home.valid(revision)) {
            final reply = await home.call('progress', {
              'operation': operation,
              'id': current['id'],
              'playing': true,
              if (viewed.isNotEmpty) 'viewed': viewed,
              'progress': progress,
            });
            if (reply['moved'] == true && active && player == controller) {
              movedAway = true;
              cancelAdvance();
              await controller?.pause();
              await dub?.pause();
            }
          }
        })
        .catchError((Object e) {
          if (active && e is ApiFailure && [401, 423].contains(e.code)) {
            home.lock();
          }
        });
  }

  void changed() {
    _updateDisplay();
    final v = player?.value;
    observePlayback(
      active &&
          !movedAway &&
          v != null &&
          v.isPlaying &&
          !v.isCompleted &&
          !v.isBuffering,
    );
    if (active &&
        !widget.offline &&
        v?.hasError == true &&
        quality == 'original' &&
        !loading) {
      quality = 'compatible';
      scheduleMicrotask(() {
        if (active && !loading) {
          unawaited(move(index));
        }
      });
      return;
    }
    if (!active || home.screen == null || v == null || !v.isInitialized) {
      return;
    }
    if (skipMode == 'auto' && v.isPlaying) {
      final elapsed = v.position.inMilliseconds / 1000;
      final chapters = chapterList(item['metadata']);
      final idx = chapters.lastIndexWhere((x) => x['seconds'] <= elapsed);
      if (idx >= 0 &&
          idx + 1 < chapters.length &&
          isSkip(chapters[idx]['name'])) {
        final target = (chapters[idx + 1]['seconds'] as num).toDouble();
        if (skipped != target) {
          skipped = target;
          unawaited(seek(Duration(milliseconds: (1000 * target).round())));
        }
      }
    }
    // The playing event can arrive at position zero, before save accepts progress.
    if (claiming &&
        !movedAway &&
        v.isPlaying &&
        v.position > Duration.zero &&
        v.duration > Duration.zero &&
        !widget.offline &&
        !isPrivate &&
        home.access['pinEnabled'] != true &&
        !home.restricted) {
      save();
    }
    if (!isPrivate && home.access['pinEnabled'] != true && !home.restricted) {
      if (v.duration.inSeconds > 0) {
        home.api.movieRatio.value =
            (100 * v.position.inSeconds / v.duration.inSeconds).round().clamp(
              0,
              100,
            ) /
            100;
      }
      final was = home.api.cinemaStrip.value;
      if (was?.playing != v.isPlaying ||
          was?.title != _title(item) ||
          was?.preview?.key != ObjectKey(player)) {
        home.api.cinemaStrip.value = (
          title: _title(item),
          playing: v.isPlaying,
          preview: SizedBox(
            key: ObjectKey(player),
            width: windowsClient ? 104 : 84,
            height: windowsClient ? 58 : 48,
            child: Center(
              child: AspectRatio(
                aspectRatio: v.aspectRatio,
                child: VideoPlayer(player!),
              ),
            ),
          ),
          toggle: () => unawaited(playPause()),
          close: () {
            if (active) {
              save();
              home.dismissPlayer();
            }
          },
        );
      }
    }
    if (wasPlaying != v.isPlaying) {
      wasPlaying = v.isPlaying;
      if (v.isPlaying) {
        explicitPause = false;
      }
      unawaited(updatePip());
      if (!v.isPlaying) {
        save();
        unawaited(dub?.pause());
      } else {
        if (movedAway) {
          movedAway = false;
          claiming = true;
        }
        if (claiming) {
          save();
        }
        unawaited(dub?.play());
      }
      pushControls();
    }
    if (v.isCompleted && !ended) {
      ended = true;
      save();
      if (index + 1 < widget.items.length) {
        scheduleNext();
      }
    }
  }

  Future<void> move(int next, {bool keepPaused = false}) async {
    if (!isPrivate && home.connect.moving) {
      return;
    }
    if (!active || loading || next < 0 || next >= widget.items.length) {
      return;
    }
    cancelAdvance();
    save();
    playingFrom = null;
    observed.clear();
    explicitPause = keepPaused;
    claiming = true;
    movedAway = false;
    final version = ++serial;
    qualityGeneration++;
    preparing = '';
    if (index != next) {
      sourceHeight = 0;
    }
    if (stopAfter != null && next > stopAfter!) {
      stopAfter = null;
    }
    wasPlaying = false;
    if (!isPrivate && !windowsClient) {
      unawaited(
        _pipChannel
            .invokeMethod<bool>('state', {'playing': false})
            .catchError((_) => false),
      );
    }
    heartbeat?.cancel();
    renewal?.cancel();
    if (windowsClient && localPlayback != null) {
      unawaited(_media.invokeMethod<void>('lock'));
    }
    localPlayback = null;
    audioPath = null;
    captionRevision++;
    expires?.cancel();
    final keepTrack = caption.isEmpty
        ? null
        : item['tracks']?[caption] ?? 'Track';
    final prev = player, secondary = dub;
    prev?.removeListener(changed);
    _display.release();
    setState(() {
      if (index != next) {
        quality = 'original';
        if (isPrivate) {
          level = 0;
        }
      }
      index = next;
      loading = true;
      player = dub = null;
      ended = wasPlaying = false;
      error = caption = voice = '';
      anchor = null;
      previewing = false;
      drift = 0;
      rawCaptions = '';
      skipped = null;
      captionsOff = item['progress']?['caption'] == 'off';
      timings = Json.of(item['progress']?['timing'] ?? <String, dynamic>{});
      skipMode = item['progress']?['skipMode'] ?? 'ask';
      offset = (item['progress']?['captionOffset'] as num?)?.toDouble() ?? 0;
      tracks = [];
    });
    await progressive?.close();
    progressive = null;
    await prev?.dispose();
    await secondary?.dispose();
    if (!active || version != serial) {
      return;
    }
    try {
      late VideoPlayerController c;
      late DateTime until;
      late String path;
      if (widget.offline) {
        final access = await home.permission(item, started: started);
        if (!active) {
          return;
        }
        localPlayback = {...access, 'until': access['playUntil']};
        final uri = await _media.invokeMethod<String>('open', localPlayback);
        if (!active || uri == null) {
          return;
        }
        c = windowsClient
            ? VideoPlayerController.networkUrl(
                Uri.parse(uri),
                videoPlayerOptions: VideoPlayerOptions(
                  allowBackgroundPlayback: true,
                ),
              )
            : VideoPlayerController.contentUri(
                Uri.parse(uri),
                videoPlayerOptions: VideoPlayerOptions(
                  allowBackgroundPlayback: true,
                ),
              );
        path = uri;
        until = DateTime.fromMillisecondsSinceEpoch(access['playUntil']);
      } else {
        final t = await home.call('stream', {'id': item['id']});
        if (!active) {
          return;
        }
        final task = quality == 'original' && !isPrivate
            ? home.api.transfers.activeFile('cinema', item['id'])
            : null;
        Uri? endpoint;
        if (task != null &&
            task.total == t['size'] &&
            task.live &&
            !task.paused) {
          task.boost();
          final local = progressive = CinemaStorage();
          endpoint = Uri.parse(
            await local.serve(
              item,
              task,
              (a, b) => home.api.cinemaBytes(
                t['path'],
                start: a,
                end: b,
                expected: task.total,
              ),
              () => active && version == serial,
            ),
          );
          if (!active || version != serial) {
            await local.close();
            return;
          }
        }
        c = VideoPlayerController.networkUrl(
          quality == 'original'
              ? endpoint ?? home.api.cinemaUri(t['path'])
              : home.api
                    .cinemaUri(t['path'])
                    .replace(
                      path: "${t['path']}/$quality.m3u8",
                      queryParameters:
                          quality == 'compatible' &&
                              item['progress']?['watched'] != true
                          ? {
                              'start':
                                  (item['progress']?['position'] as num? ?? 0)
                                      .floor()
                                      .toString(),
                            }
                          : null,
                    ),
          formatHint: quality == 'original' ? null : VideoFormat.hls,
          httpHeaders: endpoint != null
              ? const {}
              : {'Authorization': 'Bearer ${home.api.token}'},
          videoPlayerOptions: VideoPlayerOptions(
            mixWithOthers: true,
            allowBackgroundPlayback: true,
          ),
        );
        path = t['path'];
        until = DateTime.parse(t['expiresAt']);
      }
      player = c;
      guardPlayback(version, until, path);
      await c.initialize();
      if (!active || version != serial) {
        return;
      }
      if (quality == 'original') {
        sourceHeight = c.value.size.height.round();
      }
      final p = item['progress'];
      if (p['watched'] != true && p['position'] > 0) {
        await c.seekTo(Duration(milliseconds: (p['position'] * 1000).round()));
      }
      if (!active) {
        return;
      }
      if (c.isAudioTrackSupportAvailable()) {
        try {
          tracks = await c.getAudioTracks();
        } catch (_) {
          tracks = [];
        }
      }
      if (!active) {
        return;
      }
      await c.setPlaybackSpeed(speed);
      await c.setVolume(level);
      if (!active) {
        return;
      }
      c.addListener(changed);
      if (!keepPaused) {
        await c.play();
      }
      if (!active) {
        return;
      }
      final preferred = item['progress']?['caption'];
      if (!captionsOff &&
          preferred != null &&
          item['metadata']['captions']?.contains(preferred) == true) {
        unawaited(subtitles(preferred));
      } else if (!captionsOff &&
          (keepTrack != null || home.cinemaOptions['auto'] == true)) {
        final nextTrack = cinemaPreferredCaption(
          item,
          home.cinemaOptions,
          keepTrack,
        );
        if (nextTrack != null) {
          unawaited(subtitles(nextTrack));
        }
      }
      heartbeat = Timer.periodic(const Duration(seconds: 10), (_) {
        save();
        pushControls();
      });
    } catch (e) {
      if (active &&
          version == serial &&
          !widget.offline &&
          quality == 'original' &&
          e is! ApiFailure) {
        quality = 'compatible';
        scheduleMicrotask(() {
          if (active && version == serial) {
            unawaited(move(index, keepPaused: keepPaused));
          }
        });
        return;
      }
      if (active) {
        error = home.api.transfers.activeFile('cinema', item['id']) != null
            ? 'This edition may need the complete file. Let the download finish, then retry.'
            : 'This video could not play. Check access or try another edition.';
      }
    } finally {
      if (active && version == serial) {
        setState(() => loading = false);
      }
    }
  }

  Future<void> seek(Duration time) async {
    if (!isPrivate && home.connect.moving) {
      return;
    }
    cancelAdvance();
    final c = player;
    if (c == null) {
      return;
    }
    final position = time.isNegative
        ? Duration.zero
        : time > c.value.duration
        ? c.value.duration
        : time;
    ended = false;
    await c.seekTo(position);
    await dub?.seekTo(position);
    pushControls();
  }

  Future<void> subtitles(String id, {bool explicit = false}) async {
    final c = player;
    if (c == null) {
      return;
    }
    final request = ++captionRevision;
    bool current() =>
        active && request == captionRevision && identical(c, player);
    try {
      if (id.isEmpty) {
        await c.setClosedCaptionFile(null);
      } else {
        final data = await home.subtitleBytes(item, id, access: localPlayback);
        if (!current()) {
          return;
        }
        anchor = null;
        previewing = false;
        rawCaptions = utf8.decode(data);
        final saved = timings[id];
        offset =
            (saved?['offset'] as num?)?.toDouble() ??
            (timings.isEmpty && item['progress']?['caption'] == id
                ? number(item['progress']?['captionOffset'])
                : 0);
        drift = (saved?['rate'] as num?)?.toDouble() ?? 0;
        await c.setClosedCaptionFile(
          Future.value(WebVTTCaptionFile(captionText(rawCaptions, drift))),
        );
      }
      if (current()) {
        c.setCaptionOffset(cinemaCaptionClock(offset));
        setState(() => caption = id);
        if (id.isNotEmpty || captionsOff) {
          item['progress']['caption'] = id.isEmpty ? 'off' : id;
          if (explicit) {
            unawaited(home.storeCaptionEdit(item, id.isEmpty ? 'off' : id));
          }
          save();
        }
      }
    } catch (_) {
      if (mounted && current()) {
        notice(
          context,
          widget.offline
              ? 'Connect once to save this subtitle track.'
              : 'Could not load this subtitle track.',
        );
      }
    }
  }

  Future<void> sound(String id) async {
    final c = player;
    if (c == null) {
      return;
    }
    audioPath = null;
    await dub?.dispose();
    dub = null;
    try {
      await c.setVolume(level);
      if (id.startsWith('native:')) {
        await c.selectAudioTrack(id.substring(7));
      } else if (id.isNotEmpty) {
        final t = await home.call('stream', {'id': item['id'], 'asset': id});
        if (!active || c != player) {
          return;
        }
        final secondary = VideoPlayerController.networkUrl(
          home.api.cinemaUri(t['path']),
          httpHeaders: {'Authorization': 'Bearer ${home.api.token}'},
          videoPlayerOptions: VideoPlayerOptions(
            mixWithOthers: true,
            allowBackgroundPlayback: true,
          ),
        );
        audioPath = t['path'];
        dub = secondary;
        await secondary.initialize();
        if (!active || secondary != dub) {
          return;
        }
        await secondary.setPlaybackSpeed(speed);
        await secondary.setVolume(level);
        await c.setVolume(0);
        await secondary.seekTo(c.value.position);
        if (c.value.isPlaying) {
          await secondary.play();
        }
      }
      if (active) {
        setState(() => voice = id);
      }
    } catch (_) {
      await dub?.dispose();
      dub = null;
      if (active) {
        await c.setVolume(level);
      }
      if (mounted) {
        notice(context, 'This audio track is unavailable.');
      }
    }
  }

  @override
  void dispose() {
    if (Platform.isAndroid) home.api.obscured.removeListener(_updateDisplay);
    _display.release();
    unawaited(progressive?.close());
    if (home.output == this) {
      home.output = null;
    }
    together.dispose();
    upNext?.cancel();
    idleVideo.dispose();
    serial++;
    qualityGeneration++;
    if (!windowsClient) {
      unawaited(SystemChrome.setPreferredOrientations(const []));
    }
    heartbeat?.cancel();
    renewal?.cancel();
    if (windowsClient && localPlayback != null) {
      unawaited(_media.invokeMethod<void>('lock'));
    }
    localPlayback = null;
    audioPath = null;
    captionRevision++;
    expires?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    player?.removeListener(changed);
    final dock = home.api.cinemaStrip;
    final preview = dock.value;
    if (preview != null && preview.preview?.key == ObjectKey(player)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (identical(dock.value, preview)) {
          dock.value = null;
        }
      });
    }
    if (!isPrivate) {
      _pipChannel.setMethodCallHandler(null);
      unawaited(
        _pipChannel
            .invokeMethod<bool>('state', {'playing': false})
            .catchError((_) => false),
      );
      _playbackControls.setMethodCallHandler(null);
      unawaited(
        _playbackControls.invokeMethod<void>('close').catchError((_) {}),
      );
    }
    unawaited(player?.dispose());
    unawaited(dub?.dispose());
    final pane = floating;
    if (pane != null) {
      pane.dispose();
      floating = null;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (_cinemaFloating.value == pane) {
          _cinemaFloating.value = null;
        }
      });
    }
    if (fullscreen) {
      if (windowsClient) {
        unawaited(_window.invokeMethod<void>('restore'));
      } else {
        unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge));
      }
    }
    super.dispose();
  }

  Future<void> queueMenu() async {
    if (browsingQueue || !active) {
      return;
    }
    final sections = <String, List<int>>{};
    final labels = <String, String>{};
    final titles = <int, String>{};
    String pad(int n) => n.toString().padLeft(2, '0');
    for (final (i, x) in widget.items.indexed) {
      final g = home.groupFor(x['id']);
      final m = x['metadata'] as Json;
      final slot = g?['slots']?[x['id']];
      final int season = slot?['season'] ?? m['season'] ?? 1;
      final int episode = slot?['episode'] ?? m['episode'] ?? 0;
      final String series = g?['name'] ?? m['series'] ?? '';
      final serial =
          (g?['type'] != null ? _showType(g!) : m['series'] != null) &&
          series.isNotEmpty &&
          episode > 0;
      final key = serial ? "${g?['id'] ?? series}/$season" : "single/$i";
      (sections[key] ??= []).add(i);
      if (serial) {
        labels[key] = season == 0 ? 'Specials' : 'Season $season';
      }
      titles[i] = serial
          ? '$series - S${pad(season)}E${pad(episode)}'
          : _title(x);
    }
    final section = sections.entries.firstWhere((x) => x.value.contains(index));
    final season = labels[section.key];
    int seasonEnd = index;
    for (final i in section.value) {
      if (i <= index) {
        continue;
      }
      if (i != seasonEnd + 1) {
        break;
      }
      seasonEnd = i;
    }
    browsingQueue = true;
    advanceWhenClosed = countdown > 0;
    cancelAdvance();
    int? selected;
    try {
      selected = await showAppSheet<int>(
        context: context,
        builder: (ctx) => StatefulBuilder(
          builder: (ctx, refresh) {
            void setEnd(int? value) {
              if (!active) {
                return;
              }
              setState(() {
                stopAfter = value;
                advanceWhenClosed = value != index;
              });
              refresh(() {});
            }

            Widget row(int i) {
              final current = i == index;
              final p = widget.items[i]['progress'];
              final elapsed = current && player != null
                  ? player!.value.position.inSeconds.toDouble()
                  : (p?['position'] as num? ?? 0).toDouble();
              final total = current && player != null
                  ? player!.value.duration.inSeconds.toDouble()
                  : (p?['duration'] as num? ?? 0).toDouble();
              final watched = !current && p?['watched'] == true;
              final left = math.max(0, ((total - elapsed) / 60).ceil());
              final detail = [
                if (current)
                  'Now playing'
                else if (watched)
                  'Watched'
                else if (i == index + 1)
                  'Up next',
                if (!watched && left > 0)
                  '$left min${elapsed > 0 ? ' left' : ''}',
              ].join(' · ');
              return ListTile(
                selected: current,
                title: Text(titles[i]!),
                subtitle: detail.isEmpty
                    ? null
                    : Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(detail),
                          if (!watched && elapsed > 0 && total > 0) ...[
                            const SizedBox(height: 4),
                            LinearProgressIndicator(
                              value: (elapsed / total)
                                  .clamp(0.0, 1.0)
                                  .toDouble(),
                              minHeight: 3,
                            ),
                          ],
                        ],
                      ),
                trailing: i >= index && i < widget.items.length - 1
                    ? IconButton(
                        tooltip: stopAfter == i
                            ? 'Remove stopping point'
                            : 'Stop after ${titles[i]}',
                        icon: Icon(
                          stopAfter == i
                              ? Icons.bedtime
                              : Icons.bedtime_outlined,
                        ),
                        color: stopAfter == i
                            ? Theme.of(ctx).colorScheme.primary
                            : null,
                        onPressed: () => setEnd(stopAfter == i ? null : i),
                      )
                    : null,
                onTap: () => Navigator.pop(ctx, i),
              );
            }

            return SafeArea(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: Row(
                      children: [
                        const Icon(Icons.bedtime_outlined, size: 18),
                        const SizedBox(width: 8),
                        const Text('Stop after'),
                        const SizedBox(width: 10),
                        Expanded(
                          child: DropdownButton<int>(
                            value: stopAfter ?? -1,
                            isExpanded: true,
                            items: [
                              const DropdownMenuItem(
                                value: -1,
                                child: Text('Entire queue'),
                              ),
                              DropdownMenuItem(
                                value: index,
                                child: const Text('Current title'),
                              ),
                              if (season != null && seasonEnd > index)
                                DropdownMenuItem(
                                  value: seasonEnd,
                                  child: Text(season),
                                ),
                              if (stopAfter != null &&
                                  stopAfter != index &&
                                  (season == null || stopAfter != seasonEnd))
                                DropdownMenuItem(
                                  value: stopAfter,
                                  child: Text('Item ${stopAfter! + 1}'),
                                ),
                            ],
                            onChanged: (v) =>
                                setEnd(v == null || v < 0 ? null : v),
                          ),
                        ),
                        IconButton(
                          tooltip: 'Close queue',
                          icon: const Icon(Icons.close),
                          onPressed: () => Navigator.pop(ctx),
                        ),
                      ],
                    ),
                  ),
                  if (stopAfter != null)
                    Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 16,
                        vertical: 4,
                      ),
                      child: Text(
                        'This session · ${titles[stopAfter]}',
                        style: muted,
                      ),
                    ),
                  Flexible(
                    child: ListView(
                      shrinkWrap: true,
                      padding: const EdgeInsets.fromLTRB(12, 0, 12, 18),
                      children: [
                        for (final entry in sections.entries)
                          if (labels.containsKey(entry.key))
                            ExpansionTile(
                              key: ValueKey(entry.key),
                              title: Text(labels[entry.key]!),
                              initiallyExpanded: entry.value.contains(index),
                              children: entry.value.map(row).toList(),
                            )
                          else
                            row(entry.value.first),
                      ],
                    ),
                  ),
                ],
              ),
            );
          },
        ),
      );
    } finally {
      browsingQueue = false;
    }
    if (!active) {
      return;
    }
    if (selected != null && selected != index) {
      await move(selected);
    } else if (advanceWhenClosed && player?.value.isCompleted == true) {
      scheduleNext();
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = player;
    final m = item['metadata'];
    final pane = floating;
    if (windowsClient && pane != null && active && !isPrivate) {
      return ViewAnchor(
        view: pane.build(
          ValueListenableBuilder<VideoPlayerValue?>(
            valueListenable: c ?? idleVideo,
            builder: (context, v, _) {
              final ready =
                  c != null &&
                  v != null &&
                  v.isInitialized &&
                  !loading &&
                  !v.hasError &&
                  error.isEmpty;
              return CinemaMiniPlayer(
                key: ObjectKey(c),
                restore: () => unawaited(changeCompact(false)),
                close: () => unawaited(changeCompact(false, close: true)),
                move: () => unawaited(pane.place('drag')),
                play: ready ? () => unawaited(playPause()) : null,
                seek: ready ? (to) => unawaited(seek(to)) : null,
                value: ready ? v : null,
                failure: error.isNotEmpty || v?.hasError == true,
                countdown: countdown,
                cancel: stopAdvance,
                picture: ready
                    ? AspectRatio(
                        aspectRatio: v.aspectRatio,
                        child: VideoPlayer(c),
                      )
                    : null,
                captions: ready && v.caption.text.isNotEmpty
                    ? _captionLabel(
                        v.caption.text,
                        home.cinemaOptions,
                        MediaQuery.sizeOf(context).height,
                      )
                    : null,
              );
            },
          ),
        ),
        child: !home.widget.visible
            ? const SizedBox.shrink()
            : Material(
                child: Center(
                  child: SingleChildScrollView(
                    child: Wrap(
                      alignment: WrapAlignment.center,
                      spacing: 12,
                      children: [
                        FilledButton.icon(
                          icon: const Icon(Icons.picture_in_picture_alt),
                          onPressed: () => unawaited(changeCompact(false)),
                          label: const Text('Return video to Cinema'),
                        ),
                        TextButton(
                          onPressed: pane.activate,
                          child: const Text('Show floating player'),
                        ),
                        TextButton(
                          onPressed: () =>
                              unawaited(changeCompact(false, close: true)),
                          child: const Text('Stop watching'),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
      );
    }
    if (!home.widget.visible) {
      return const SizedBox.shrink();
    }
    if (!windowsClient &&
        (pip ||
            MediaQuery.sizeOf(context).shortestSide < 225 &&
                !isPrivate &&
                WidgetsBinding.instance.lifecycleState !=
                    AppLifecycleState.resumed)) {
      return ColoredBox(
        color: Colors.black,
        child: c == null
            ? const SizedBox.expand()
            : Center(
                child: AspectRatio(
                  aspectRatio: c.value.aspectRatio,
                  child: VideoPlayer(c),
                ),
              ),
      );
    }

    final toolbar = AppBar(
      primary: false,
      backgroundColor: Colors.transparent,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      foregroundColor: Colors.white,
      leading: BackButton(
        onPressed: () {
          save();
          home.dismissPlayer();
        },
      ),
      title: Text(
        _title(item),
        style: const TextStyle(color: Colors.white, fontSize: 16),
      ),
      actions: [
        if (!isPrivate && home.api.cinemaStrip.value != null)
          IconButton(
            tooltip: 'App library',
            icon: const Icon(Icons.grid_view_rounded),
            onPressed: home.widget.exit,
          ),
        if (!loading &&
            !isPrivate &&
            !widget.offline &&
            home.canConnectCinema &&
            !together.joined)
          IconButton(
            tooltip: 'Playback devices',
            icon: const Icon(Icons.devices),
            onPressed: home.pickOutput,
          ),
        if (!loading) qualityMenu(),
        if (!isPrivate &&
            (windowsClient
                ? !loading && c?.value.isInitialized == true
                : pipAvailable))
          IconButton(
            tooltip: 'Picture in picture',
            onPressed: enterPip,
            icon: const Icon(Icons.picture_in_picture_alt_outlined),
          ),
        IconButton(
          tooltip: stopAfter == null ? 'Queue' : 'Queue · Stopping point set',
          icon: Icon(stopAfter == null ? Icons.queue_play_next : Icons.bedtime),
          onPressed: queueMenu,
        ),
      ],
    );
    Widget buildScreen(VideoPlayerValue? v) {
      final chapters = chapterList(m);
      final elapsed = (v?.position.inMilliseconds ?? 0) / 1000;
      final chapter = chapters.where((x) => x['seconds'] <= elapsed).lastOrNull;
      final following = chapters
          .where((x) => x['seconds'] > elapsed)
          .firstOrNull;
      final ready =
          c != null &&
          !loading &&
          v != null &&
          v.isInitialized &&
          !v.hasError &&
          error.isEmpty;
      final issue = error.isNotEmpty
          ? error
          : v?.hasError == true
          ? 'Playback interrupted.'
          : '';
      return CinemaViewport(
        playing: ready && v.isPlaying,
        onPlay: ready ? playPause : null,
        onQueue: queueMenu,
        onFraction: (value) {
          if (ready) {
            unawaited(
              seek(
                Duration(
                  milliseconds: (c.value.duration.inMilliseconds * value)
                      .round(),
                ),
              ),
            );
          }
        },
        onAdjustment: (key) async {
          if (!ready) {
            return;
          }
          if (key == LogicalKeyboardKey.keyC) {
            final available = (m['captions'] as List? ?? [])
                .whereType<String>();
            if (available.isEmpty) {
              return;
            }
            captionsOff = caption.isNotEmpty;
            await subtitles(captionsOff ? '' : available.first, explicit: true);
          } else if (key == LogicalKeyboardKey.period ||
              key == LogicalKeyboardKey.comma) {
            final value =
                (speed + (key == LogicalKeyboardKey.period ? 0.25 : -.25))
                    .clamp(.5, 2.0);
            await c.setPlaybackSpeed(value);
            await dub?.setPlaybackSpeed(value);
            if (active) {
              setState(() => speed = value);
            }
          } else {
            setState(
              () => level = key == LogicalKeyboardKey.keyM
                  ? (level == 0 ? 1 : 0)
                  : (level + (key == LogicalKeyboardKey.arrowUp ? 0.05 : -.05))
                        .clamp(0.0, 1.0),
            );
            await (dub ?? c).setVolume(level);
          }
        },
        onFullscreen: changeFullscreen,
        onExit: () {
          if (fullscreen) {
            changeFullscreen();
          } else {
            save();
            home.dismissPlayer();
          }
        },
        onSkip: (seconds) {
          if (ready) {
            unawaited(seek(c.value.position + Duration(seconds: seconds)));
          }
        },
        toolbar: toolbar,
        picture: issue.isNotEmpty
            ? Center(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(issue, style: const TextStyle(color: Colors.white)),
                    if (!loading)
                      Wrap(
                        children: [
                          TextButton(
                            onPressed: () => pickQuality('original'),
                            child: const Text('Retry original'),
                          ),
                          if (canRender)
                            TextButton(
                              onPressed: preparing.isEmpty
                                  ? () => pickQuality('480p')
                                  : null,
                              child: Text(
                                preparing.isEmpty
                                    ? 'Try compatible playback'
                                    : 'Preparing…',
                              ),
                            ),
                        ],
                      ),
                  ],
                ),
              )
            : !ready
            ? const Center(child: CircularProgressIndicator())
            : Stack(
                fit: StackFit.expand,
                children: [
                  ClipRect(
                    child: FittedBox(
                      fit: stretch ? BoxFit.cover : BoxFit.contain,
                      child: SizedBox(
                        width: v.size.width,
                        height: v.size.height,
                        child: VideoPlayer(c),
                      ),
                    ),
                  ),
                  if (countdown > 0)
                    Align(
                      alignment: Alignment.center,
                      child: ColoredBox(
                        color: Colors.black87,
                        child: Row(
                          children: [
                            Expanded(
                              child: Text(
                                'Up next in ${countdown}s · ${_title(widget.items[index + 1])}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                            TextButton(
                              onPressed: () => move(index + 1),
                              child: const Text('Play now'),
                            ),
                            TextButton(
                              onPressed: stopAdvance,
                              child: const Text('Cancel'),
                            ),
                          ],
                        ),
                      ),
                    ),
                  if (skipMode == 'ask' &&
                      chapter != null &&
                      following != null &&
                      RegExp(
                        r'^(intro|opening|recap|opening credits|credits)$',
                        caseSensitive: false,
                      ).hasMatch(chapter['name'].toString().trim()))
                    Align(
                      alignment: Alignment.centerRight,
                      child: TextButton(
                        onPressed: () => seek(
                          Duration(
                            milliseconds: (following['seconds'] * 1000).round(),
                          ),
                        ),
                        child: Text("Skip ${chapter['name']}"),
                      ),
                    ),
                  if (v.isBuffering)
                    const Center(child: CircularProgressIndicator()),
                ],
              ),
        captions: ready && v.caption.text.isNotEmpty
            ? _captionLabel(
                v.caption.text,
                home.cinemaOptions,
                MediaQuery.sizeOf(context).height,
              )
            : null,
        controls: !ready
            ? null
            : Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Row(
                    children: [
                      gapX(),
                      Text(_mediaTime(v.position)),
                      Expanded(
                        child: _CinemaSlider(
                          key: ValueKey((item['id'], item['version'])),
                          frame: widget.offline || isPrivate
                              ? null
                              : (seconds) async {
                                  final stamp = serial;
                                  final response = await home.call(
                                    'thumbnail',
                                    {
                                      'operation': 'preview',
                                      'id': item['id'],
                                      'version': item['version'],
                                      'progress': {'position': seconds},
                                    },
                                  );
                                  if (!active ||
                                      serial != stamp ||
                                      response['frame'] == null) {
                                    return null;
                                  }
                                  return base64Decode(response['frame']);
                                },
                          value: v.position.inMilliseconds / 1000,
                          max: v.duration.inMilliseconds / 1000,
                          commit: (value) => seek(
                            Duration(milliseconds: (value * 1000).round()),
                          ),
                        ),
                      ),
                      Text(_mediaTime(v.duration)),
                      gapX(),
                    ],
                  ),
                  SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: Row(
                      children: [
                        IconButton(
                          tooltip: 'Previous',
                          onPressed: index > 0 ? () => move(index - 1) : null,
                          icon: const Icon(Icons.skip_previous),
                        ),
                        IconButton(
                          tooltip: 'Back ten seconds',
                          onPressed: () =>
                              seek(v.position - const Duration(seconds: 10)),
                          icon: const Icon(Icons.replay_10),
                        ),
                        IconButton(
                          tooltip: v.isPlaying ? 'Pause' : 'Play',
                          onPressed: playPause,
                          icon: Icon(
                            v.isPlaying ? Icons.pause : Icons.play_arrow,
                          ),
                        ),
                        IconButton(
                          tooltip: 'Forward ten seconds',
                          onPressed: () =>
                              seek(v.position + const Duration(seconds: 10)),
                          icon: const Icon(Icons.forward_10),
                        ),
                        IconButton(
                          tooltip: 'Next',
                          onPressed: index + 1 < widget.items.length
                              ? () => move(index + 1)
                              : null,
                          icon: const Icon(Icons.skip_next),
                        ),
                        if (!isPrivate && !widget.offline)
                          together.button(
                            context,
                            tracks: {
                              for (final x in home.movies)
                                if (x['shared'] == true) x['id']: _title(x),
                            },
                            play: roomItem,
                          ),
                        if (!isPrivate &&
                            !widget.offline &&
                            !home.restricted &&
                            home.access['pinEnabled'] != true &&
                            item['owned'] == true)
                          IconButton(
                            icon: const Icon(Icons.bookmark_add_outlined),
                            tooltip: 'Save this moment',
                            onPressed: () async {
                              final at = c.value.position;
                              try {
                                await home.api.post('v1/library-desk', {
                                  'mode': 'bookmark',
                                  'id': "${item['id']}#${at.inSeconds}",
                                  'app': 'cinema',
                                  'tags': '',
                                });
                                if (context.mounted) {
                                  notice(context, 'Saved · ${_mediaTime(at)}');
                                }
                              } catch (_) {
                                if (context.mounted) {
                                  notice(
                                    context,
                                    'Could not save this moment.',
                                  );
                                }
                              }
                            },
                          ),
                        PopupMenuButton<double>(
                          tooltip: 'Speed',
                          onSelected: (s) async {
                            await c.setPlaybackSpeed(s);
                            await dub?.setPlaybackSpeed(s);
                            if (mounted) {
                              setState(() => speed = s);
                            }
                          },
                          itemBuilder: (_) => [
                            for (final r in [
                              .5,
                              .75,
                              1.0,
                              1.25,
                              1.5,
                              1.75,
                              2.0,
                            ])
                              PopupMenuItem(value: r, child: Text('$r×')),
                          ],
                          child: Padding(
                            padding: const EdgeInsets.all(10),
                            child: Text('$speed×'),
                          ),
                        ),
                        IconButton(
                          tooltip: level > 0 ? 'Mute' : 'Unmute',
                          onPressed: () {
                            setState(() => level = level > 0 ? 0 : 1);
                            unawaited((dub ?? c).setVolume(level));
                          },
                          icon: Icon(
                            level > 0 ? Icons.volume_up : Icons.volume_off,
                          ),
                        ),
                        if (chapters.any((x) => isSkip(x['name'])))
                          PopupMenuButton<String>(
                            tooltip: 'Skip repeated segments',
                            icon: const Icon(Icons.fast_forward_outlined),
                            initialValue: skipMode,
                            onSelected: (s) {
                              setState(() => skipMode = s);
                              save();
                            },
                            itemBuilder: (_) => const [
                              PopupMenuItem(
                                value: 'ask',
                                child: Text('Offer skip'),
                              ),
                              PopupMenuItem(
                                value: 'auto',
                                child: Text('Auto-skip'),
                              ),
                              PopupMenuItem(
                                value: 'off',
                                child: Text('Never skip'),
                              ),
                            ],
                          ),
                        if (rows(m['chapters']).isNotEmpty)
                          PopupMenuButton<num>(
                            tooltip: 'Chapters',
                            icon: const Icon(Icons.list),
                            onSelected: (s) => seek(
                              Duration(milliseconds: (s * 1000).round()),
                            ),
                            itemBuilder: (_) => [
                              for (final x in rows(m['chapters']))
                                PopupMenuItem(
                                  value: x['seconds'] as num,
                                  child: Text(x['name']),
                                ),
                            ],
                          ),
                        if (!widget.offline &&
                            (m['captions'] as List?)?.isNotEmpty == true)
                          IconButton(
                            tooltip: 'Subtitle appearance',
                            icon: const Icon(Icons.text_format),
                            onPressed: () => home.run(
                              () => home.cinemaPreferences(preview: c),
                            ),
                          ),
                        if ((m['captions'] as List?)?.isNotEmpty == true)
                          PopupMenuButton<String>(
                            tooltip: 'Subtitles',
                            initialValue: caption,
                            icon: const Icon(Icons.closed_caption_outlined),
                            onSelected: (id) {
                              captionsOff = id.isEmpty;
                              unawaited(subtitles(id, explicit: true));
                            },
                            itemBuilder: (_) => [
                              const PopupMenuItem(
                                value: '',
                                child: Text('Off'),
                              ),
                              for (final id in m['captions'])
                                PopupMenuItem(
                                  value: id as String,
                                  child: Text(item['tracks']?[id] ?? 'Track'),
                                ),
                            ],
                          ),
                        if (caption.isNotEmpty)
                          PopupMenuButton<double>(
                            tooltip: 'Subtitle timing',
                            onSelected: (s) {
                              if (!active || !identical(c, player)) {
                                return;
                              }
                              timingAction(s);
                            },
                            itemBuilder: (_) => [
                              PopupMenuItem<double>(
                                enabled: false,
                                child: Text(
                                  offset == 0
                                      ? 'Original timing'
                                      : '${offset.abs().toStringAsFixed(2)} s ${offset < 0 ? "earlier" : "later"}',
                                ),
                              ),
                              if (anchor == null)
                                const PopupMenuItem(
                                  value: 100.0,
                                  child: Text('Mark first line'),
                                )
                              else
                                const PopupMenuItem(
                                  value: 101.0,
                                  child: Text('Preview two-point correction'),
                                ),
                              if (item['findings']?['suggestions']?[caption] !=
                                  null)
                                const PopupMenuItem(
                                  value: 102.0,
                                  child: Text('Preview automatic timing'),
                                ),
                              if (previewing)
                                PopupMenuItem(
                                  value: 103.0,
                                  child: Text(
                                    'Save timing · ${(drift * 3600).toStringAsFixed(2)}s/hour',
                                  ),
                                ),
                              if (previewing || anchor != null)
                                const PopupMenuItem(
                                  value: 104.0,
                                  child: Text('Discard preview'),
                                ),
                              for (final step in [
                                -1.0,
                                -0.25,
                                -0.05,
                                0.05,
                                0.25,
                                1.0,
                              ])
                                PopupMenuItem<double>(
                                  value: (offset + step)
                                      .clamp(-60.0, 60.0)
                                      .toDouble(),
                                  child: Text(
                                    '${step < 0 ? "Earlier" : "Later"} · ${step.abs()} s',
                                  ),
                                ),
                              const PopupMenuItem<double>(
                                value: 0,
                                child: Text('Reset timing'),
                              ),
                            ],
                            icon: const Icon(Icons.timer_outlined),
                          ),
                        if (tracks.length > 1 ||
                            !widget.offline && m['audio'] != null)
                          PopupMenuButton<String>(
                            tooltip: 'Audio',
                            initialValue: voice,
                            icon: const Icon(Icons.audiotrack),
                            onSelected: sound,
                            itemBuilder: (_) => [
                              const PopupMenuItem(
                                value: '',
                                child: Text('Original audio'),
                              ),
                              for (final t in tracks)
                                PopupMenuItem(
                                  value: 'native:${t.id}',
                                  child: Text(t.label ?? t.language ?? t.id),
                                ),
                              if (!widget.offline)
                                for (final id in m['audio'] ?? [])
                                  PopupMenuItem(
                                    value: id as String,
                                    child: Text(item['tracks']?[id] ?? 'Audio'),
                                  ),
                            ],
                          ),
                        IconButton(
                          tooltip: 'Fit or fill',
                          onPressed: () => setState(() => stretch = !stretch),
                          icon: Icon(
                            stretch ? Icons.fit_screen : Icons.aspect_ratio,
                          ),
                        ),
                        IconButton(
                          tooltip: 'Fullscreen',
                          onPressed: changeFullscreen,
                          icon: Icon(
                            fullscreen
                                ? Icons.fullscreen_exit
                                : Icons.fullscreen,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
      );
    }

    final screen = Scaffold(
      backgroundColor: Colors.black,
      body: ValueListenableBuilder<VideoPlayerValue?>(
        valueListenable: c ?? idleVideo,
        builder: (context, v, _) => buildScreen(v),
      ),
    );
    final media = MediaQuery.of(context);
    // Large Android displays may keep the application window in portrait.
    if (!windowsClient && media.orientation == Orientation.portrait) {
      return ColoredBox(
        color: Colors.black,
        child: SafeArea(
          child: RotatedBox(
            quarterTurns: 1,
            child: Builder(
              builder: (inner) => MediaQuery(
                data: MediaQuery.of(inner).copyWith(size: media.size.flipped),
                child: screen,
              ),
            ),
          ),
        ),
      );
    }
    return screen;
  }
}

// Control chrome never participates in the picture's layout. The same
// full-size surface is retained across buffering and queue transitions.
class CinemaViewport extends StatefulWidget {
  const CinemaViewport({
    super.key,
    required this.picture,
    required this.toolbar,
    this.controls,
    this.captions,
    this.playing = false,
    this.onPlay,
    this.onQueue,
    this.onFraction,
    this.onSkip,
    this.onExit,
    this.onFullscreen,
    this.onAdjustment,
  });
  final VoidCallback? onPlay, onExit, onFullscreen, onQueue;
  final ValueChanged<LogicalKeyboardKey>? onAdjustment;
  final ValueChanged<double>? onFraction;
  final ValueChanged<int>? onSkip;
  final Widget picture, toolbar;
  final Widget? controls, captions;
  final bool playing;
  @override
  State<CinemaViewport> createState() => _CinemaViewportState();
}

class _CinemaViewportState extends State<CinemaViewport> {
  bool locked = false, shown = true;
  Timer? timeout;
  final held = <int>{};
  bool accessible = false;
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    accessible = MediaQuery.accessibleNavigationOf(context);
    schedule();
  }

  @override
  void didUpdateWidget(CinemaViewport old) {
    super.didUpdateWidget(old);
    if (old.playing != widget.playing ||
        old.controls == null && widget.controls != null) {
      if (!widget.playing && !locked) {
        shown = true;
      }
      schedule();
    }
  }

  void schedule() {
    timeout?.cancel();
    if (!shown ||
        held.isNotEmpty ||
        !locked && (!widget.playing || accessible)) {
      return;
    }
    timeout = Timer(const Duration(seconds: 3), () {
      if (mounted && held.isEmpty) {
        setState(() => shown = false);
      }
    });
  }

  void toggle() {
    setState(() => shown = !shown);
    schedule();
  }

  void setLock(bool value) {
    setState(() {
      locked = value;
      shown = true;
    });
    HapticFeedback.selectionClick();
    schedule();
  }

  @override
  void dispose() {
    timeout?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    const fade = [Color(0xe6000000), Color(0x00000000)];
    final surface = Listener(
      onPointerDown: (e) {
        held.add(e.pointer);
        timeout?.cancel();
      },
      onPointerUp: (e) {
        held.remove(e.pointer);
        schedule();
      },
      onPointerCancel: (e) {
        held.remove(e.pointer);
        schedule();
      },
      child: Stack(
        fit: StackFit.expand,
        children: [
          GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: windowsClient && !locked && widget.onPlay != null
                ? widget.onPlay
                : toggle,
            onDoubleTapDown: windowsClient || locked || widget.onSkip == null
                ? null
                : (d) {
                    widget.onSkip?.call(
                      d.localPosition.dx < context.size!.width / 2 ? -10 : 10,
                    );
                  },
            onDoubleTap: locked
                ? null
                : windowsClient
                ? widget.onFullscreen
                : widget.onSkip == null
                ? null
                : () {},
            child: IgnorePointer(ignoring: locked, child: widget.picture),
          ),
          if (widget.captions != null)
            Positioned(
              left: 8,
              right: 8,
              bottom: shown && !locked ? 114 : 14,
              child: IgnorePointer(
                child: SafeArea(top: false, child: widget.captions!),
              ),
            ),
          if (shown && !locked) ...[
            Positioned(
              top: 0,
              left: 0,
              right: 0,
              child: DecoratedBox(
                decoration: const BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: fade,
                  ),
                ),
                child: SafeArea(
                  bottom: false,
                  child: SizedBox(
                    height: kToolbarHeight,
                    child: widget.toolbar,
                  ),
                ),
              ),
            ),
            if (widget.controls != null)
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                child: DecoratedBox(
                  decoration: const BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.bottomCenter,
                      end: Alignment.topCenter,
                      colors: fade,
                    ),
                  ),
                  child: SafeArea(
                    top: false,
                    child: Theme(
                      data: ThemeData.dark(),
                      child: Row(
                        children: [
                          IconButton(
                            tooltip: 'Lock controls',
                            icon: const Icon(Icons.lock_open_rounded),
                            onPressed: () => setLock(true),
                          ),
                          Expanded(child: widget.controls!),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
          ],
          if (locked && shown)
            Positioned(
              right: 16,
              top: 0,
              bottom: 0,
              child: SafeArea(
                child: Center(
                  child: Semantics(
                    button: true,
                    label: 'Hold to unlock controls',
                    onLongPress: () => setLock(false),
                    child: Material(
                      color: const Color(0xdd131820),
                      borderRadius: BorderRadius.circular(24),
                      child: InkWell(
                        borderRadius: BorderRadius.circular(24),
                        onLongPress: () => setLock(false),
                        excludeFromSemantics: true,
                        child: const Padding(
                          padding: EdgeInsets.symmetric(
                            horizontal: 18,
                            vertical: 14,
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Icon(Icons.lock_rounded, color: Colors.white),
                              SizedBox(width: 9),
                              Text(
                                'Hold to unlock',
                                style: TextStyle(
                                  color: Colors.white,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
    if (!windowsClient) {
      return surface;
    }
    void reveal() {
      if (!shown) {
        setState(() => shown = true);
      }
      schedule();
    }

    return Focus(
      autofocus: workspaceActive(context),
      onKeyEvent: (node, event) {
        if (locked ||
            !workspaceActive(context) ||
            HardwareKeyboard.instance.isControlPressed ||
            HardwareKeyboard.instance.isMetaPressed ||
            HardwareKeyboard.instance.isAltPressed ||
            ModalRoute.of(context)?.isCurrent != true) {
          return KeyEventResult.ignored;
        }
        final k = event.logicalKey;
        if (event is KeyUpEvent) {
          return KeyEventResult.ignored;
        }
        if (k == LogicalKeyboardKey.space ||
            k == LogicalKeyboardKey.keyK ||
            k == LogicalKeyboardKey.mediaPlayPause) {
          if (event is KeyDownEvent) {
            widget.onPlay?.call();
          }
        } else if (k == LogicalKeyboardKey.arrowLeft ||
            k == LogicalKeyboardKey.keyJ ||
            k == LogicalKeyboardKey.arrowRight ||
            k == LogicalKeyboardKey.keyL) {
          final step = HardwareKeyboard.instance.isShiftPressed ? 30 : 10;
          widget.onSkip?.call(
            k == LogicalKeyboardKey.arrowLeft || k == LogicalKeyboardKey.keyJ
                ? -step
                : step,
          );
        } else if (widget.onAdjustment != null &&
            [
              LogicalKeyboardKey.arrowUp,
              LogicalKeyboardKey.arrowDown,
              LogicalKeyboardKey.keyM,
              LogicalKeyboardKey.keyC,
              LogicalKeyboardKey.period,
              LogicalKeyboardKey.comma,
            ].contains(k)) {
          if (event is KeyDownEvent ||
              k == LogicalKeyboardKey.arrowUp ||
              k == LogicalKeyboardKey.arrowDown) {
            widget.onAdjustment!(k);
          }
        } else if (k == LogicalKeyboardKey.keyQ) {
          if (event is KeyDownEvent) {
            widget.onQueue?.call();
          }
        } else if (k.keyId >= LogicalKeyboardKey.digit0.keyId &&
            k.keyId <= LogicalKeyboardKey.digit9.keyId) {
          if (event is KeyDownEvent) {
            widget.onFraction?.call(
              (k.keyId - LogicalKeyboardKey.digit0.keyId) / 10,
            );
          }
        } else if (k == LogicalKeyboardKey.escape) {
          if (event is KeyDownEvent) {
            widget.onExit?.call();
          }
        } else if (k == LogicalKeyboardKey.keyF ||
            k == LogicalKeyboardKey.f11) {
          if (event is KeyDownEvent) {
            widget.onFullscreen?.call();
          }
        } else {
          return KeyEventResult.ignored;
        }
        reveal();
        return KeyEventResult.handled;
      },
      child: MouseRegion(
        onHover: (_) => reveal(),
        cursor: shown ? SystemMouseCursors.basic : SystemMouseCursors.none,
        child: surface,
      ),
    );
  }
}

/// The native window owns z-order and placement. This surface keeps the
/// original player, queue, caption timing, audio and progress heartbeat.
class CinemaMiniPlayer extends StatefulWidget {
  const CinemaMiniPlayer({
    super.key,
    required this.restore,
    required this.close,
    required this.move,
    required this.play,
    required this.seek,
    required this.value,
    required this.failure,
    required this.countdown,
    required this.cancel,
    required this.picture,
    required this.captions,
  });
  final VoidCallback restore, close, move, cancel;
  final VoidCallback? play;
  final ValueChanged<Duration>? seek;
  final VideoPlayerValue? value;
  final bool failure;
  final int countdown;
  final Widget? picture, captions;
  @override
  State<CinemaMiniPlayer> createState() => _CompactCinemaState();
}

class _CompactCinemaState extends State<CinemaMiniPlayer> {
  Timer? timer;
  bool visible = true;
  double? scrub;
  void reveal() {
    if (!visible) {
      setState(() => visible = true);
    }
    timer?.cancel();
    timer = Timer(const Duration(seconds: 2), () {
      if (mounted && scrub == null) {
        setState(() => visible = false);
      }
    });
  }

  @override
  void initState() {
    super.initState();
    reveal();
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final v = widget.value;
    final playing = v?.isPlaying == true;
    final show =
        visible ||
        !playing ||
        widget.failure ||
        widget.countdown > 0 ||
        MediaQuery.accessibleNavigationOf(context);
    final total = v?.duration.inMilliseconds ?? 0;
    final seekable = total > 0 && widget.seek != null;

    void skip(int seconds) {
      if (v != null && seekable) {
        final ms = v.position.inMilliseconds + seconds * 1000;
        widget.seek!(Duration(milliseconds: ms.clamp(0, total)));
      }
      reveal();
    }

    return Material(
      color: Colors.black,
      child: Focus(
        autofocus: true,
        onKeyEvent: (node, event) {
          if (event is! KeyDownEvent) {
            return KeyEventResult.ignored;
          }
          final key = event.logicalKey;
          if (key == LogicalKeyboardKey.escape) {
            widget.restore();
            return KeyEventResult.handled;
          } else if (key == LogicalKeyboardKey.space ||
              key == LogicalKeyboardKey.mediaPlayPause) {
            widget.play?.call();
          } else if (key == LogicalKeyboardKey.arrowLeft) {
            skip(-10);
          } else if (key == LogicalKeyboardKey.arrowRight) {
            skip(10);
          } else {
            return KeyEventResult.ignored;
          }
          reveal();
          return KeyEventResult.handled;
        },
        child: MouseRegion(
          onHover: (_) => reveal(),
          onEnter: (_) => reveal(),
          child: LayoutBuilder(
            builder: (context, bounds) {
              // The OS can report a zero-sized client area while minimized.
              // Use the secondary view's logical pixels, never the main
              // window's metrics or the saved physical window placement.
              final width = bounds.maxWidth, height = bounds.maxHeight;
              if (width < 1 || height < 1) {
                return const SizedBox.shrink();
              }
              final controls = show && width >= 84 && height >= 76;
              final side = math.min(
                42.0,
                math.min((width - 14) / 3, (height - 12) / 2),
              );
              final jumps = seekable && width >= side * 3 + 112;
              final canFitSeek = seekable && width >= side + 80;
              final inset = controls ? side + 8 : 6.0;
              Widget action(
                IconData icon,
                String label,
                VoidCallback? callback,
              ) => SizedBox.square(
                dimension: side,
                child: IconButton(
                  tooltip: label,
                  padding: EdgeInsets.zero,
                  onPressed: callback,
                  style: IconButton.styleFrom(
                    minimumSize: Size.zero,
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    backgroundColor: Colors.black54,
                    foregroundColor: Colors.white,
                    disabledForegroundColor: Colors.white38,
                  ),
                  icon: Icon(icon, size: math.min(21.0, side * .7)),
                ),
              );
              return Stack(
                fit: StackFit.expand,
                children: [
                  // Keep the retry button outside the video's double-tap
                  // recognizer so a single click returns to Cinema immediately.
                  if (widget.failure)
                    Center(
                      child: FittedBox(
                        fit: BoxFit.scaleDown,
                        child: TextButton(
                          onPressed: widget.restore,
                          child: const Text('Return to Cinema to retry'),
                        ),
                      ),
                    )
                  else
                    GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onPanStart: (_) => widget.move(),
                      onDoubleTap: widget.restore,
                      onTap: () {
                        reveal();
                        widget.play?.call();
                      },
                      child: Center(
                        child:
                            widget.picture ?? const CircularProgressIndicator(),
                      ),
                    ),
                  if (v?.isBuffering == true)
                    const IgnorePointer(
                      child: Center(child: CircularProgressIndicator()),
                    ),
                  if (widget.captions != null &&
                      height > inset * 2 &&
                      width > 12)
                    Positioned.fill(
                      top: inset,
                      bottom: inset,
                      right: 6,
                      left: 6,
                      child: IgnorePointer(
                        child: FittedBox(
                          alignment: Alignment.bottomCenter,
                          fit: BoxFit.scaleDown,
                          child: SizedBox(
                            width: width - 12,
                            child: widget.captions,
                          ),
                        ),
                      ),
                    ),
                  if (controls)
                    Positioned(
                      top: 4,
                      right: 6,
                      left: 6,
                      child: Row(
                        children: [
                          action(
                            Icons.open_in_full_rounded,
                            'Restore Cinema (Esc)',
                            widget.restore,
                          ),
                          if (widget.countdown > 0)
                            Expanded(
                              child: Center(
                                child: width < 252
                                    ? action(
                                        Icons.cancel_outlined,
                                        'Cancel next video',
                                        widget.cancel,
                                      )
                                    : SizedBox(
                                        height: side,
                                        child: TextButton(
                                          onPressed: widget.cancel,
                                          child: FittedBox(
                                            fit: BoxFit.scaleDown,
                                            child: Text(
                                              'Next in ${widget.countdown}s · Cancel',
                                            ),
                                          ),
                                        ),
                                      ),
                              ),
                            )
                          else
                            const Spacer(),
                          action(
                            Icons.close_rounded,
                            'Close player',
                            widget.close,
                          ),
                        ],
                      ),
                    ),
                  if (controls && v != null)
                    Positioned(
                      left: 4,
                      right: 4,
                      bottom: 3,
                      child: SizedBox(
                        height: side,
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            if (jumps)
                              action(
                                Icons.replay_10_rounded,
                                'Back 10 seconds',
                                () => skip(-10),
                              ),
                            action(
                              playing
                                  ? Icons.pause_rounded
                                  : Icons.play_arrow_rounded,
                              playing ? 'Pause' : 'Play',
                              widget.play,
                            ),
                            if (jumps)
                              action(
                                Icons.forward_10_rounded,
                                'Forward 10 seconds',
                                () => skip(10),
                              ),
                            if (canFitSeek)
                              Expanded(
                                child: Slider(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 13,
                                  ),
                                  activeColor: const Color(0xffffbf83),
                                  inactiveColor: Colors.white38,
                                  value:
                                      scrub ??
                                      (v.position.inMilliseconds / total).clamp(
                                        0.0,
                                        1.0,
                                      ),
                                  onChangeStart: (_) => timer?.cancel(),
                                  onChanged: (s) => setState(() => scrub = s),
                                  onChangeEnd: (s) {
                                    setState(() => scrub = null);
                                    widget.seek?.call(
                                      Duration(
                                        milliseconds: (total * s).round(),
                                      ),
                                    );
                                    reveal();
                                  },
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}

bool cinemaValidChapters(List<Json> rows, Duration duration) {
  if (duration <= Duration.zero || rows.isEmpty) {
    return false;
  }
  var previous = -1.0;
  for (final c in rows) {
    final seconds = c['seconds'];
    if (c['name'] is! String ||
        seconds is! num ||
        !seconds.isFinite ||
        seconds < 0 ||
        seconds <= previous ||
        seconds * 1000 > duration.inMilliseconds) {
      return false;
    }
    previous = seconds.toDouble();
  }
  return true;
}

String? cinemaPreferredCaption(Json movie, Json options, String? previous) {
  final tracks = (movie['metadata']['captions'] as List? ?? const [])
      .whereType<String>();
  for (final track in tracks) {
    if (previous != null && movie['tracks']?[track] == previous) {
      return track;
    }
  }
  if (options['auto'] != true) {
    return null;
  }
  for (final lang in [options['primary'] ?? 'eng', options['secondary']]) {
    final label = _captionLanguages[lang];
    if (label == null || label.isEmpty) {
      continue;
    }
    for (final track in tracks) {
      final name = (movie['tracks']?[track] ?? '')
          .toString()
          .trim()
          .toLowerCase();
      if (name.startsWith(label.toLowerCase()) || name == lang) {
        return track;
      }
    }
  }
  return null;
}
