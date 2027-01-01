part of 'main.dart';

extension _CinemaConnect on _CinemaState {
  bool get canConnectCinema =>
      !private &&
      !restricted &&
      access['pinEnabled'] != true &&
      view == 'library' &&
      api.token.isNotEmpty &&
      allowed;

  MediaConnect createCinemaConnect() => MediaConnect(
    app: 'cinema',
    events: api,
    label: windowsClient ? 'Windows PC' : 'Android phone',
    send: (body) => api.cinema('library', body: {'connect': body}),
    enabled: () =>
        mounted && canConnectCinema && output?.together.joined != true,
    sample: () {
      final p = output;
      final value = p?.player?.value;
      if (p == null ||
          value == null ||
          p.isPrivate ||
          p.offlinePlayback ||
          !p.active ||
          p.loading ||
          !value.isInitialized ||
          p.movedAway ||
          p.together.joined) {
        return null;
      }
      return {
        'queue': {
          'ids': [for (final t in p.playlistItems) t['id']],
          'index': p.index,
          'position': value.position.inMilliseconds / 1000,
          'repeat': 'off',
          'shuffle': false,
        },
        'duration': value.duration.inMilliseconds / 1000,
        'speed': p.speed,
        'volume': p.level,
        'playing': value.isPlaying,
        'caption': p.caption,
        'audio': p.voice,
        'cancelled': p.stopAfter == p.index || p.ended && p.countdown == 0,
      };
    },
    changed: () {
      if (!mounted || !canConnectCinema) {
        return;
      }
      if (connect.remote && output != null && !connect.moving) {
        final p = output!;
        p.movedAway = true;
        unawaited(p.player?.pause());
        unawaited(p.dub?.pause());
        dismissPlayer();
      }
      if (!connect.remote) remoteDetails = false;
      connectedCinema.value++;
    },
    apply: (cmd) async {
      final p = output;
      if (p == null || !p.active || p.isPrivate || p.loading) {
        throw StateError('Unavailable');
      }
      final value = number(cmd['value']);
      switch (cmd['action']) {
        case 'pause':
          await p.pauseByUser();
        case 'resume':
          if (p.player?.value.isPlaying != true) {
            await p.playPause();
          }
        case 'previous':
          await p.move(p.index - 1);
        case 'next':
          await p.move(p.index + 1);
        case 'seek':
          await p.seek(Duration(milliseconds: (value * 1000).round()));
        case 'volume':
          p.level = value.clamp(0.0, 1.0);
          await (p.dub ?? p.player)?.setVolume(p.level);
        case 'speed':
          p.speed = value.clamp(.5, 2.0);
          await p.player?.setPlaybackSpeed(p.speed);
          await p.dub?.setPlaybackSpeed(p.speed);
        default:
          throw StateError('Unsupported action');
      }
    },
    prepare: (snapshot) async {
      if (screen != null || !canConnectCinema) {
        throw StateError('Player busy');
      }
      final revision = generation;
      final id = snapshot['queue']['ids'][snapshot['queue']['index']];
      final known = movies.map((m) => m['id']).toSet();
      if (!(snapshot['queue']['ids'] as List).every(known.contains)) {
        await reload();
      }
      if (!valid(revision) ||
          !canConnectCinema ||
          !movies.any((x) => x['id'] == id)) {
        throw StateError('Video missing');
      }
      final queue = (snapshot['queue']['ids'] as List).cast<String>();
      final entitled = movies.map((m) => m['id']).toSet();
      if (!queue.every(entitled.contains)) {
        throw StateError('Queue changed');
      }
      final options = VideoPlayerOptions(
        mixWithOthers: true,
        allowBackgroundPlayback: true,
      );
      Json? cached;
      if (saved.contains(id)) {
        final access = await permission(
          movies.firstWhere((x) => x['id'] == id),
          renew: true,
        );
        if (!valid(revision) || !canConnectCinema || screen != null) {
          throw StateError('Player busy');
        }
        final local = {...access, 'until': access['playUntil']};
        final path = await _media.invokeMethod<String>('open', local);
        if (path != null) {
          cached = {
            'path': path,
            'grant': local,
            'expiresAt': DateTime.fromMillisecondsSinceEpoch(
              access['playUntil'],
            ).toIso8601String(),
          };
        }
      }
      final ticket = cached ?? await call('stream', {'id': id});
      if (!valid(revision) || !canConnectCinema || screen != null) {
        if (cached != null && windowsClient) {
          await _media.invokeMethod<void>('lock');
        }
        throw StateError('Player busy');
      }
      final player = cached == null
          ? VideoPlayerController.networkUrl(
              api.cinemaUri(ticket['path']),
              httpHeaders: {'Authorization': 'Bearer ${api.token}'},
              videoPlayerOptions: options,
            )
          : windowsClient
          ? VideoPlayerController.networkUrl(
              Uri.parse(ticket['path']),
              videoPlayerOptions: options,
            )
          : VideoPlayerController.contentUri(
              Uri.parse(ticket['path']),
              videoPlayerOptions: options,
            );
      stagedCinema = ticket;
      stagedController = player;
      await player.initialize();
      await player.setVolume(0);
      await player.seekTo(
        Duration(
          milliseconds: (number(snapshot['queue']['position']) * 1000).round(),
        ),
      );
      if (snapshot['playing'] == true) {
        final anchor = player.value.position;
        await player.play();
        for (var n = 0; n < 40 && player.value.position <= anchor; n++) {
          await Future<void>.delayed(const Duration(milliseconds: 100));
          if (!valid(revision) || stagedController != player) {
            throw StateError('Player closed');
          }
        }
        await player.pause();
        if (player.value.position <= anchor) {
          throw StateError('Playback stalled');
        }
      }
      if (!valid(revision) || stagedController != player || screen != null) {
        throw StateError('Player changed');
      }
    },
    align: (snapshot) async {
      final player = stagedController;
      if (!canConnectCinema || player == null || screen != null) {
        throw StateError('Player closed');
      }
      final ids = (snapshot['queue']['ids'] as List).cast<String>();
      if (!ids.every(movies.map((m) => m['id']).toSet().contains)) {
        throw StateError('Queue changed');
      }
      await player.seekTo(
        Duration(
          milliseconds: (number(snapshot['queue']['position']) * 1000).round(),
        ),
      );
      await player.setPlaybackSpeed(number(snapshot['speed']));
      if (!canConnectCinema ||
          stagedController != player ||
          player.value.hasError ||
          !player.value.isInitialized) {
        throw StateError('Player changed');
      }
    },
    release: () async {
      final p = output!;
      releasedPlayer = WeakReference(p.player!);
      restartCinema = p.player?.value.isPlaying == true;
      await p.player?.pause();
      await p.dub?.pause();
      p.save();
      await p.sync;
    },
    resume: () async {
      if (restartCinema &&
          output?.active == true &&
          releasedPlayer?.target == output?.player &&
          output?.player != null &&
          output?.loading == false &&
          !output!.player!.value.hasError) {
        await output!.player?.play();
        await output?.dub?.play();
      }
      restartCinema = false;
    },
    commit: (snapshot) async {
      if (stagedController == null || !canConnectCinema || screen != null) {
        throw StateError('Player changed');
      }
      final byID = {for (final x in movies) x['id']: x};
      final Json q = snapshot['queue'];
      final line = [
        for (final id in q['ids'])
          if (byID.containsKey(id)) byID[id]!,
      ];
      if (line.length != q['ids'].length) {
        throw StateError('Queue changed');
      }
      receivedPlayer = WeakReference(stagedController!);
      stagedRequest = snapshot;
      redraw(
        () => screen = _CinemaPlayer(
          home: this,
          items: line,
          initial: line[q['index']],
          offline: false,
          revision: generation,
        ),
      );
      if (!widget.visible) {
        api.launchApp?.call('cinema');
      }
    },
    offerRetry: (reason, retry) {
      if (mounted && widget.visible && connect.enabled()) {
        notice(context, reason, retry: retry);
      }
    },
    stopAfterFailure: (snapshot) async {
      final player = receivedPlayer?.target, p = output;
      final Json q = snapshot['queue'];
      if (player == null || p == null) {
        return false;
      }
      bool currentOutput() =>
          p.active &&
          p == output &&
          p.player == player &&
          !p.loading &&
          !p.movedAway &&
          p.item['id'] == q['ids'][q['index']];
      if (!currentOutput()) {
        return false;
      }
      await player.pause();
      await p.dub?.pause();
      return currentOutput() &&
          !player.value.isPlaying &&
          p.dub?.value.isPlaying != true;
    },
    discard: () async {
      final old = stagedController;
      final closeReader = windowsClient && stagedCinema?['grant'] != null;
      stagedController = null;
      stagedCinema = stagedRequest = null;
      if (closeReader) {
        await _media.invokeMethod<void>('lock');
      }
      await old?.dispose();
    },
    message: (text) {
      if (mounted && widget.visible) {
        notice(context, text);
      }
    },
  );

  Future<void> pickOutput() async {
    await connect.poll();
    if (!mounted || !canConnectCinema) {
      return;
    }
    final peers = connect.devices.where(
      (d) => d['device'] != connect.view['owner'],
    );
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Playback devices'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (peers.isEmpty)
              const Text('Open Cinema on your other device and try again.'),
            for (final d in peers)
              ListTile(
                leading: const Icon(Icons.devices),
                title: Text(d['label']),
                subtitle: Text(
                  d['available'] == true
                      ? 'Move playback here'
                      : 'Reopen Cinema on this device',
                ),
                onTap: d['available'] != true
                    ? null
                    : () {
                        Navigator.pop(ctx);
                        unawaited(connect.command('move', target: d['device']));
                      },
              ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
        ],
      ),
    );
  }

  Widget remoteCinema() => ValueListenableBuilder<int>(
    valueListenable: connectedCinema,
    builder: (ctx, _, _) {
      final s = connect.state;
      if (!mounted || !connect.remote || !canConnectCinema || s == null) {
        return const SizedBox.shrink();
      }
      final title = movies
          .where((x) => x['id'] == connect.view['item'])
          .firstOrNull;
      if (title == null) {
        return const SizedBox.shrink();
      }
      final current = number(s['queue']['index']).toInt();
      final total = number(s['duration']);
      final expanded = remoteDetails;
      bool can(String action) =>
          !connect.reconnecting && !connect.moving && connect.supports(action);
      return Material(
        color: Theme.of(ctx).colorScheme.surfaceContainer,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: SizedBox.square(
                dimension: 44,
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(8),
                  child: coverArt(title, wide: true),
                ),
              ),
              title: Text(
                _title(title),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(
                connect.reconnecting
                    ? 'Reconnecting…'
                    : "${s['playing'] == true ? 'Playing' : 'Paused'} on ${connect.view['label']}",
              ),
              onTap: () {
                remoteDetails = !expanded;
                connectedCinema.value++;
              },
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (can('move'))
                    TextButton(
                      onPressed: () => connect.command(
                        'move',
                        target: connect.view['device'],
                      ),
                      child: const Text('Play here'),
                    ),
                  IconButton(
                    tooltip: expanded
                        ? 'Hide playback options'
                        : 'Show playback options',
                    onPressed: () {
                      remoteDetails = !expanded;
                      connectedCinema.value++;
                    },
                    icon: Icon(
                      expanded ? Icons.expand_less : Icons.expand_more,
                    ),
                  ),
                ],
              ),
            ),
            if (expanded)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: Wrap(
                  spacing: 12,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Text('Item ${current + 1} of ${s['queue']['ids'].length}'),
                    Text(
                      '${Duration(seconds: connect.position.floor()).toString().split('.').first} / ${Duration(seconds: total.floor()).toString().split('.').first}',
                    ),
                    if (can('speed'))
                      PopupMenuButton<double>(
                        tooltip: 'Playback speed',
                        onSelected: (v) => connect.command('speed', value: v),
                        itemBuilder: (_) => [
                          for (final v in [.5, .75, 1.0, 1.25, 1.5, 1.75, 2.0])
                            PopupMenuItem(value: v, child: Text('$v×')),
                        ],
                        child: Padding(
                          padding: const EdgeInsets.all(14),
                          child: Text('${s['speed']}× speed'),
                        ),
                      ),
                    TextButton.icon(
                      icon: const Icon(Icons.speaker_group_outlined),
                      label: const Text('Change output'),
                      onPressed: pickOutput,
                    ),
                  ],
                ),
              ),
            Row(
              children: [
                IconButton(
                  tooltip: 'Previous',
                  onPressed: current == 0 || !can('previous')
                      ? null
                      : () => connect.command('previous'),
                  icon: const Icon(Icons.skip_previous),
                ),
                IconButton(
                  tooltip: s['playing'] == true ? 'Pause' : 'Play',
                  onPressed: !can(s['playing'] == true ? 'pause' : 'resume')
                      ? null
                      : () => connect.command(
                          s['playing'] == true ? 'pause' : 'resume',
                        ),
                  icon: Icon(
                    s['playing'] == true ? Icons.pause : Icons.play_arrow,
                  ),
                ),
                IconButton(
                  tooltip: 'Next',
                  onPressed:
                      !can('next') || current + 1 >= s['queue']['ids'].length
                      ? null
                      : () => connect.command('next'),
                  icon: const Icon(Icons.skip_next),
                ),
                if (can('seek') && total > 0)
                  Expanded(
                    child: _CinemaSlider(
                      value: connect.position,
                      max: total,
                      commit: (v) => connect.command('seek', value: v),
                    ),
                  ),
                if (can('volume'))
                  PopupMenuButton<double>(
                    tooltip: 'Player volume',
                    icon: const Icon(Icons.volume_up),
                    itemBuilder: (_) => [
                      for (final v in [0, .1, .25, .5, .75, 1])
                        PopupMenuItem(
                          value: v.toDouble(),
                          child: Text('${(100 * v).round()}%'),
                        ),
                    ],
                    onSelected: (v) => connect.command('volume', value: v),
                  ),
              ],
            ),
          ],
        ),
      );
    },
  );
}

class _CinemaSlider extends StatefulWidget {
  const _CinemaSlider({
    super.key,
    required this.value,
    required this.max,
    required this.commit,
    this.frame,
  });
  final Future<Uint8List?> Function(int)? frame;
  final double value, max;
  final ValueChanged<double> commit;
  @override
  State<_CinemaSlider> createState() => _CinemaSliderState();
}

class _CinemaSliderState extends State<_CinemaSlider> {
  double? preview;
  Timer? scheduled;
  int revision = 0;
  int? slot;
  bool requesting = false;
  final frames = <int, Uint8List?>{};
  @override
  void dispose() {
    scheduled?.cancel();
    super.dispose();
  }

  void change(double value) {
    final next = (value / math.max(1.0, widget.max) * 24).floor().clamp(0, 23);
    setState(() {
      preview = value;
      slot = next;
    });
    if (widget.frame == null || frames.containsKey(next)) {
      return;
    }
    scheduled?.cancel();
    final stamp = ++revision;
    scheduled = Timer(const Duration(milliseconds: 180), () async {
      if (requesting || !mounted || stamp != revision || preview == null) {
        return;
      }
      requesting = true;
      try {
        final data = await widget.frame!((next * widget.max / 24).round());
        if (mounted) {
          setState(() => frames[next] = data);
        }
      } catch (_) {
        frames[next] = null;
      } finally {
        requesting = false;
        if (mounted && preview != null && slot != next) {
          change(preview!);
        }
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final total = math.max(1.0, widget.max);
    final at = (preview ?? widget.value).clamp(0.0, total);
    final label = _mediaTime(Duration(milliseconds: (at * 1000).round()));
    final frame = frames[slot];
    return Stack(
      clipBehavior: Clip.none,
      alignment: Alignment.center,
      children: [
        if (preview != null)
          Positioned(
            bottom: 44,
            child: IgnorePointer(
              child: Material(
                color: Colors.black87,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (frame != null)
                      Image.memory(
                        frame,
                        width: 152,
                        height: 86,
                        fit: BoxFit.contain,
                      ),
                    Padding(
                      padding: const EdgeInsets.all(4),
                      child: Text(
                        label,
                        style: const TextStyle(color: Colors.white),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        Slider(
          value: at,
          max: total,
          label: label,
          semanticFormatterCallback: (v) =>
              _mediaTime(Duration(seconds: v.round())),
          onChanged: change,
          onChangeEnd: (v) {
            setState(() => preview = null);
            scheduled?.cancel();
            widget.commit(v);
          },
        ),
      ],
    );
  }
}
