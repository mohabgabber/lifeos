part of 'music.dart';

extension _ControlMusic on _MusicState {
  bool playerShortcut(KeyEvent event) {
    if (event.logicalKey == LogicalKeyboardKey.keyD &&
        event is KeyUpEvent &&
        heldSpeed != null &&
        active) {
      unawaited(run(restoreSpeed));
      return true;
    }
    if (!active ||
        !widget.visible ||
        !workspaceActive(context) ||
        busy && !downloading ||
        loadingAudio ||
        ModalRoute.of(context)?.isCurrent != true ||
        event is KeyUpEvent) {
      return false;
    }
    final keyboard = HardwareKeyboard.instance;
    if (keyboard.isControlPressed ||
        keyboard.isMetaPressed ||
        keyboard.isAltPressed) {
      return false;
    }
    final target = FocusManager.instance.primaryFocus?.context;
    if (target != null &&
        (target.widget is EditableText ||
            target.findAncestorWidgetOfExactType<EditableText>() != null ||
            target.findAncestorWidgetOfExactType<TextField>() != null)) {
      return false;
    }
    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.keyQ) {
      if (event is KeyDownEvent) {
        unawaited(showQueue());
      }
      return true;
    }
    if (current == null) {
      return false;
    }
    if (key == LogicalKeyboardKey.space || key == LogicalKeyboardKey.keyK) {
      if (event is KeyDownEvent) {
        unawaited(run(toggle));
      }
      return true;
    }
    if (current?['kind'] == 'station' || !canControl('seek')) {
      return false;
    }
    if (key == LogicalKeyboardKey.keyD) {
      if (event is KeyDownEvent) {
        unawaited(run(holdSpeed));
      }
      return true;
    }
    if (key == LogicalKeyboardKey.keyB) {
      if (event is KeyDownEvent) {
        unawaited(run(() => quickMoment(current!)));
      }
      return true;
    }
    final dir =
        key == LogicalKeyboardKey.arrowLeft || key == LogicalKeyboardKey.keyJ
        ? -1
        : key == LogicalKeyboardKey.arrowRight || key == LogicalKeyboardKey.keyL
        ? 1
        : 0;
    if (dir == 0) {
      return false;
    }
    if (keyboard.isShiftPressed) {
      if (event is KeyDownEvent) {
        unawaited(run(() => skip(dir)));
      }
    } else {
      final distance =
          key == LogicalKeyboardKey.keyJ || key == LogicalKeyboardKey.keyL
          ? 10
          : 5;
      unawaited(run(() => seek(position + distance * dir)));
    }
    return true;
  }

  bool canControl(String action) =>
      !connect.remote ||
      (!connect.reconnecting && !connect.moving && connect.supports(action));
  Widget transport({bool small = false}) => Row(
    mainAxisSize: MainAxisSize.min,
    mainAxisAlignment: MainAxisAlignment.center,
    children: [
      IconButton(
        tooltip: 'Previous',
        icon: const Icon(Icons.skip_previous_rounded),
        onPressed: canControl('previous') ? () => run(() => skip(-1)) : null,
      ),
      IconButton.filled(
        tooltip: playing ? 'Pause' : 'Play',
        iconSize: small ? 23 : 34,
        icon: loadingAudio
            ? const SizedBox.square(
                dimension: 21,
                child: CircularProgressIndicator(strokeWidth: 2),
              )
            : Icon(playing ? Icons.pause_rounded : Icons.play_arrow_rounded),
        onPressed: loadingAudio || !canControl(playing ? 'pause' : 'resume')
            ? null
            : () => run(toggle),
        style: IconButton.styleFrom(
          backgroundColor: mint,
          foregroundColor: surface,
        ),
      ),
      IconButton(
        tooltip: 'Next',
        icon: const Icon(Icons.skip_next_rounded),
        onPressed: canControl('next') ? () => run(() => skip(1)) : null,
      ),
      if (!small)
        IconButton(
          tooltip: 'Stop',
          icon: const Icon(Icons.stop_rounded),
          onPressed: () => run(stopAudio),
        ),
    ],
  );
  Widget shuffleButton() => IconButton(
    tooltip: 'Shuffle',
    icon: const Icon(Icons.shuffle),
    color: queue['shuffle'] == true ? mint : null,
    onPressed: () {
      queue['shuffle'] = queue['shuffle'] != true;
      redraw();
      unawaited(run(saveQueue));
    },
  );
  Widget repeatButton() => IconButton(
    tooltip: "Repeat ${queue['repeat']}",
    icon: Icon(queue['repeat'] == 'one' ? Icons.repeat_one : Icons.repeat),
    color: queue['repeat'] != 'off' ? mint : null,
    onPressed: () {
      queue['repeat'] = switch (queue['repeat']) {
        'off' => 'all',
        'all' => 'one',
        _ => 'off',
      };
      redraw();
      unawaited(run(saveQueue));
    },
  );

  Widget loudness() {
    if (!canControl('volume')) return const SizedBox.shrink();
    final volume = connect.remote
        ? number(connect.state?['volume'])
        : this.volume;
    void change(double level) {
      if (connect.remote) {
        unawaited(connect.command('volume', value: level));
        return;
      }
      if (level > 0) {
        restoreVolume = level;
      }
      this.volume = level;
      unawaited(audio.setVolume(outputLevel));
      updates.value++;
    }

    return Row(
      children: [
        IconButton(
          tooltip: volume > 0 ? 'Mute' : 'Unmute',
          icon: Icon(
            volume > 0 ? Icons.volume_up_outlined : Icons.volume_off_outlined,
          ),
          onPressed: () => change(volume > 0 ? 0 : restoreVolume),
        ),
        Expanded(
          child: Slider(
            padding: const EdgeInsets.symmetric(horizontal: 8),
            activeColor: mint,
            value: volume,
            onChanged: change,
            semanticFormatterCallback: (v) =>
                'Volume ${(100 * v).round()} percent',
          ),
        ),
      ],
    );
  }

  Widget scrub(Json t, {bool waveform = false}) => !canControl('seek')
      ? const SizedBox.shrink()
      : _MusicSeek(
          loadWave: waveform && online && t['files']?['original'] != null
              ? () => waveformFor(t)
              : null,
          markers: rows(pos(t)['bookmarks'])
              .map((n) => number(n['at']))
              .toList(),
          key: ValueKey(t['id']),
          point: position,
          total: duration,
          jump: (v) {
            if (active && current?['id'] == t['id']) {
              unawaited(run(() => seek(v)));
            }
          },
        );

  Widget mini() {
    final t = current!;
    final live = t['kind'] == 'station';
    final idle = MediaQuery.disableAnimationsOf(context);
    final animation = Duration(milliseconds: idle ? 0 : 260);
    return LayoutBuilder(
      builder: (_, box) {
        final wide = box.maxWidth >= 780;
        final full = box.maxWidth >= 990;
        final short = box.maxWidth < 380;
        final artwork = wide
            ? 58.0
            : short
            ? 40.0
            : 46.0;
        final metadata = InkWell(
          borderRadius: BorderRadius.circular(12),
          onTap: nowPlaying,
          onSecondaryTap: () => details(t),
          child: Row(
            children: [
              AnimatedSwitcher(duration: animation, child: cover(t, artwork)),
              gapX(11),
              Expanded(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      _title(t),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: labelStyle.copyWith(
                        fontWeight: FontWeight.w700,
                        fontSize: wide ? 16 : 14,
                      ),
                    ),
                    gap(3),
                    Text(
                      recoveringAudio
                          ? 'Reconnecting…'
                          : interrupted
                          ? 'Interrupted'
                          : live && liveSong.isNotEmpty && liveID == t['id']
                          ? liveSong
                          : _artist(t),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: muted,
                    ),
                  ],
                ),
              ),
            ],
          ),
        );
        final controls = live
            ? IconButton.filled(
                tooltip: playing ? 'Stop live radio' : 'Play live radio',
                onPressed:
                    loadingAudio || !canControl(playing ? 'pause' : 'resume')
                    ? null
                    : () => run(toggle),
                icon: Icon(
                  playing ? Icons.stop_rounded : Icons.play_arrow_rounded,
                ),
              )
            : transport(small: true);
        final queueAction = IconButton(
          tooltip: 'Queue',
          icon: const Icon(Icons.queue_music_rounded),
          onPressed: showQueue,
        );
        return AnimatedContainer(
          duration: animation,
          margin: wide
              ? const EdgeInsets.fromLTRB(19, 10, 19, 15)
              : const EdgeInsets.fromLTRB(10, 6, 10, 6),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(wide ? 22 : 17),
            gradient: LinearGradient(
              colors: [
                Color.lerp(surface, playerTone(t), .50)!,
                Color.lerp(surface, playerTone(t), .19)!,
                Color.lerp(surface, base, .61)!,
              ],
            ),
            border: Border.all(color: fg.withValues(alpha: .10)),
            boxShadow: const [
              BoxShadow(
                color: Colors.black26,
                blurRadius: 24,
                offset: Offset(0, 8),
              ),
            ],
          ),
          clipBehavior: Clip.antiAlias,
          child: Material(
            color: Colors.transparent,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (connect.remote) destination(),
                Padding(
                  padding: wide
                      ? const EdgeInsets.symmetric(horizontal: 17, vertical: 10)
                      : const EdgeInsets.fromLTRB(10, 9, 6, 9),
                  child: Row(
                    children: [
                      Expanded(flex: 3, child: metadata),
                      if (wide) ...[
                        if (full) favorite(t),
                        gapX(),
                        Expanded(
                          flex: 5,
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Row(
                                mainAxisAlignment: MainAxisAlignment.center,
                                children: [
                                  if (!live) shuffleButton(),
                                  controls,
                                  if (!live) repeatButton(),
                                ],
                              ),
                              if (live)
                                Text(
                                  '●   LIVE RADIO',
                                  style: muted.copyWith(
                                    letterSpacing: 1.5,
                                    fontSize: 10,
                                  ),
                                )
                              else
                                ValueListenableBuilder<int>(
                                  valueListenable: updates,
                                  builder: (_, _, _) => scrub(t),
                                ),
                            ],
                          ),
                        ),
                        gapX(),
                        Expanded(
                          flex: 3,
                          child: Row(
                            mainAxisAlignment: MainAxisAlignment.end,
                            children: [
                              Expanded(
                                child: ValueListenableBuilder<int>(
                                  valueListenable: updates,
                                  builder: (_, _, _) => loudness(),
                                ),
                              ),
                              if (full)
                                IconButton(
                                  tooltip: 'Devices',
                                  icon: const Icon(Icons.speaker_outlined),
                                  onPressed: () => run(handoff),
                                ),
                              queueAction,
                            ],
                          ),
                        ),
                      ] else ...[
                        if (box.maxWidth >= 500) favorite(t),
                        controls,
                        if (box.maxWidth > 420) queueAction,
                      ],
                    ],
                  ),
                ),
                if (!wide && !live)
                  ValueListenableBuilder<int>(
                    valueListenable: updates,
                    builder: (_, _, _) => LinearProgressIndicator(
                      value: duration > 0
                          ? (position / duration).clamp(0, 1)
                          : 0,
                      backgroundColor: fg.withValues(alpha: .14),
                      color: mint,
                      minHeight: 3,
                    ),
                  ),
              ],
            ),
          ),
        );
      },
    );
  }

  Future<void> showQueue() async {
    int previous = 40;
    await showAppSheet<void>(
      context: context,
      builder: (ctx) => ValueListenableBuilder<int>(
        valueListenable: updates,
        builder: (ctx, _, child) {
          if (!active) {
            return const SizedBox.shrink();
          }
          final list = ids,
              at = index,
              original = queue['ids'],
              keys = occurrences;
          final upcoming = at + 1;
          final songs = list
              .where(
                (id) =>
                    const {'track', 'episode'}.contains(trackOf(id)?['kind']),
              )
              .toList();
          final remaining = list
              .skip(at)
              .where(
                (id) =>
                    const {'track', 'episode'}.contains(trackOf(id)?['kind']),
              )
              .toList();
          final unique = list.skip(at).toSet().toList();
          bool valid() =>
              active &&
              !loadingAudio &&
              identical(original, queue['ids']) &&
              at == index;
          Widget row(int i) {
            final t = trackOf(list[i]);
            if (t == null) {
              return const SizedBox.shrink();
            }
            final selected = i == at;
            final resume = t['kind'] == 'episode'
                ? number(pos(t)['position'])
                : 0.0;
            final to = i < at ? at : upcoming;
            return Row(
              children: [
                if (i > at)
                  ReorderableDragStartListener(
                    index: i - upcoming,
                    enabled: !loadingAudio,
                    child: Tooltip(
                      message: windowsClient
                          ? 'Drag or use Alt + ↑ / ↓'
                          : 'Drag to reorder',
                      child: const Padding(
                        padding: EdgeInsets.fromLTRB(0, 12, 8, 12),
                        child: Icon(Icons.drag_indicator, size: 20),
                      ),
                    ),
                  ),
                Expanded(
                  child: ListTile(
                    selected: selected,
                    leading: selected
                        ? Icon(
                            t['kind'] == 'station' && playing
                                ? Icons.stop_rounded
                                : playing
                                ? Icons.pause_rounded
                                : Icons.play_arrow_rounded,
                          )
                        : null,
                    contentPadding: EdgeInsets.zero,
                    title: Text(
                      _title(t),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    subtitle: episodeSubtitle(
                      t,
                      selected,
                      Text(
                        [
                          if (selected) playing ? 'Playing' : 'Paused',
                          _artist(t),
                        ].join(' · '),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    onTap: loadingAudio
                        ? null
                        : () {
                            if (valid()) {
                              unawaited(
                                run(
                                  selected
                                      ? toggle
                                      : () => playAt(list, i, resume),
                                ),
                              );
                            }
                          },
                  ),
                ),
                PopupMenuButton<int>(
                  tooltip: 'Queue options',
                  enabled: !loadingAudio,
                  onSelected: (j) {
                    if (valid()) {
                      unawaited(run(() => reorder(i, j)));
                    }
                  },
                  itemBuilder: (_) => [
                    if (!selected && i != to)
                      PopupMenuItem(
                        value: to,
                        child: Text(
                          queue['shuffle'] == true || queue['repeat'] == 'one'
                              ? 'Move after current'
                              : 'Play next',
                        ),
                      ),
                    if (i > 0 && (selected || i - 1 != to))
                      PopupMenuItem(value: i - 1, child: const Text('Move up')),
                    if (i + 1 < list.length && (selected || i + 1 != to))
                      PopupMenuItem(
                        value: i + 1,
                        child: const Text('Move down'),
                      ),
                    const PopupMenuItem(value: -1, child: Text('Remove')),
                  ],
                ),
              ],
            );
          }

          final count = math.max(0, list.length - upcoming);
          return SizedBox(
            height: MediaQuery.sizeOf(ctx).height * .72,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 18),
              child: Column(
                children: [
                  Row(
                    children: [
                      Expanded(child: Text('Queue', style: headline)),
                      if (list.isNotEmpty && online)
                        IconButton(
                          tooltip: 'Move queue to another device',
                          icon: const Icon(Icons.devices_outlined),
                          onPressed: !playing || loadingAudio
                              ? null
                              : () {
                                  Navigator.pop(ctx);
                                  unawaited(run(handoff));
                                },
                        ),
                      if (list.isNotEmpty)
                        PopupMenuButton<String>(
                          tooltip: 'Queue actions',
                          enabled: !loadingAudio,
                          itemBuilder: (_) => [
                            if (songs.isNotEmpty)
                              const PopupMenuItem(
                                value: 'save',
                                child: Text('Save playlist'),
                              ),
                            if (remaining.isNotEmpty && at > 0)
                              const PopupMenuItem(
                                value: 'remaining',
                                child: Text('Save remaining'),
                              ),
                            if (at > 0)
                              const PopupMenuItem(
                                value: 'previous',
                                child: Text('Remove earlier'),
                              ),
                            if (unique.length < list.length - at)
                              const PopupMenuItem(
                                value: 'unique',
                                child: Text('Remove upcoming repeats'),
                              ),
                            const PopupMenuItem(
                              value: 'clear',
                              child: Text('Clear queue'),
                            ),
                          ],
                          onSelected: (op) {
                            if (!valid()) {
                              return;
                            }
                            if (op == 'save' || op == 'remaining') {
                              Navigator.pop(ctx);
                              unawaited(
                                run(
                                  () => playlist(
                                    selected: op == 'save' ? songs : remaining,
                                  ),
                                ),
                              );
                            } else if (op == 'previous') {
                              unawaited(
                                run(
                                  () => changeQueue(list.skip(at).toList(), 0),
                                ),
                              );
                            } else if (op == 'unique') {
                              unawaited(
                                run(
                                  () => changeQueue([
                                    ...list.take(at),
                                    ...unique,
                                  ], at),
                                ),
                              );
                            } else if (op == 'clear') {
                              unawaited(run(() => changeQueue([], 0)));
                            }
                          },
                        ),
                      IconButton(
                        tooltip: 'Close',
                        icon: const Icon(Icons.close),
                        onPressed: () => Navigator.pop(ctx),
                      ),
                    ],
                  ),
                  if (list.isEmpty)
                    Expanded(child: Center(child: empty('The queue is empty.')))
                  else
                    Expanded(
                      child: ReorderableListView.builder(
                        buildDefaultDragHandles: false,
                        padding: const EdgeInsets.only(bottom: 20),
                        header: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            Container(
                              padding: const EdgeInsets.only(left: 12),
                              decoration: BoxDecoration(
                                gradient: LinearGradient(
                                  colors: [
                                    mint.withValues(alpha: .16),
                                    mint.withValues(alpha: .025),
                                  ],
                                ),
                                borderRadius: BorderRadius.circular(16),
                              ),
                              child: row(at),
                            ),
                            if (at > 0)
                              ExpansionTile(
                                tilePadding: EdgeInsets.zero,
                                key: const PageStorageKey(
                                  'music-earlier-queue',
                                ),
                                title: Text('Earlier · $at'),
                                children: [
                                  StatefulBuilder(
                                    builder: (ctx, refresh) => Column(
                                      children: [
                                        if (previous < at)
                                          TextButton(
                                            onPressed: () =>
                                                refresh(() => previous += 40),
                                            child: const Text('Show earlier'),
                                          ),
                                        for (
                                          int i = math.max(0, at - previous);
                                          i < at;
                                          i++
                                        )
                                          row(i),
                                      ],
                                    ),
                                  ),
                                ],
                              ),
                            Row(
                              children: [
                                Expanded(
                                  child: Text(
                                    'Up next · $count',
                                    style: heading,
                                  ),
                                ),
                                if (count > 0)
                                  TextButton(
                                    onPressed: loadingAudio
                                        ? null
                                        : () => run(
                                            () => changeQueue(
                                              list.take(upcoming).toList(),
                                              at,
                                            ),
                                          ),
                                    child: const Text('Clear upcoming'),
                                  ),
                              ],
                            ),
                            if (queue['shuffle'] == true ||
                                queue['repeat'] == 'one')
                              Text(
                                queue['repeat'] == 'one'
                                    ? 'Repeating this track'
                                    : 'Shuffle is on',
                                style: muted,
                              ),
                          ],
                        ),
                        itemCount: count,
                        itemBuilder: (_, offset) {
                          final i = upcoming + offset;
                          void change(int target) {
                            if (valid()) {
                              unawaited(run(() => reorder(i, target)));
                            }
                          }

                          return CallbackShortcuts(
                            key: ValueKey(keys[i]),
                            bindings: {
                              if (i > upcoming)
                                const SingleActivator(
                                  LogicalKeyboardKey.arrowUp,
                                  alt: true,
                                ): () =>
                                    change(i - 1),
                              if (i + 1 < list.length)
                                const SingleActivator(
                                  LogicalKeyboardKey.arrowDown,
                                  alt: true,
                                ): () =>
                                    change(i + 1),
                              const SingleActivator(
                                LogicalKeyboardKey.delete,
                              ): () =>
                                  change(-1),
                            },
                            child: row(i),
                          );
                        },
                        onReorderItem: (from, to) {
                          if (from != to && valid()) {
                            unawaited(
                              run(
                                () => reorder(upcoming + from, upcoming + to),
                              ),
                            );
                          }
                        },
                      ),
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }

  Future<void> reorder(int i, int j) async {
    final list = ids;
    if (i < 0 || i >= list.length || j >= list.length || loadingAudio) {
      return;
    }
    final keys = occurrences;
    final key = keys.removeAt(i);
    if (j >= 0) {
      keys.insert(j, key);
    }
    final id = list.removeAt(i);
    if (j >= 0) {
      list.insert(j, id);
    }
    int cursor = index;
    if (i == index) {
      cursor = j < 0 ? math.min(i, list.length - 1) : j;
    } else if (i < index && (j < 0 || j >= index)) {
      cursor--;
    } else if (i > index && j >= 0 && j <= index) {
      cursor++;
    }
    await changeQueue(list, math.max(cursor, 0), entries: keys);
  }

  Future<void> equalizer() async {
    await eq.setEnabled(true);
    final parameters = await eq.parameters.timeout(const Duration(seconds: 3));
    if (!active) {
      return;
    }
    await sheet(
      'Equalizer',
      (ctx) => [
        for (final band in parameters.bands) ...[
          Text(
            "${band.centerFrequency.round()} Hz · ${band.gain.toStringAsFixed(1)} dB",
            style: muted,
          ),
          Slider(
            min: parameters.minDecibels,
            max: parameters.maxDecibels,
            value: band.gain.clamp(
              parameters.minDecibels,
              parameters.maxDecibels,
            ),
            onChanged: (v) => run(() async {
              await band.setGain(v);
              redraw();
            }),
          ),
        ],
        TextButton(
          onPressed: () => run(() async {
            for (final band in parameters.bands) {
              await band.setGain(0);
            }
            redraw();
          }),
          child: const Text('Flat'),
        ),
      ],
    );
  }

  Future<void> handoff() async {
    await connect.poll();
    if (!connect.remote) {
      await checkDevices();
    }
    if (!active) {
      return;
    }
    await sheet(
      'Listening devices',
      (ctx) => [
        if (connect.view['owner'] != '' && connect.state != null)
          for (final d in connect.devices)
            ListTile(
              leading: const Icon(Icons.devices),
              title: Text(d['label']),
              subtitle: Text(
                d['device'] == connect.view['owner']
                    ? 'Active player'
                    : d['available'] == true
                    ? 'Move playback here'
                    : 'Reopen Music on this device',
              ),
              onTap:
                  d['device'] == connect.view['owner'] || d['available'] != true
                  ? null
                  : () {
                      Navigator.pop(ctx);
                      unawaited(connect.command('move', target: d['device']));
                    },
            ),
        if (current == null)
          const Text('Choose something to play first.')
        else if (connect.devices.length < 2 &&
            !devices.any((d) => d['device'] != grant['device']))
          const Text('Open Music on your other device to receive playback.'),
        if (sending.isNotEmpty) const LinearProgressIndicator(),
        for (final d in devices.where(
          (d) => !connect.devices.any((peer) => peer['device'] == d['device']),
        )) ...[
          tile(
            Icons.speaker_outlined,
            d['label'],
            d['device'] == grant['device']
                ? 'This device'
                : d['current'] != ''
                ? (trackOf(d['current'])?['data']?['title'] ?? 'Remote player')
                : playing
                ? 'Transfer queue and position'
                : 'Continue from here',
            current == null ||
                    loadingAudio ||
                    sending.isNotEmpty ||
                    d['device'] == grant['device'] ||
                    d['current'] != ''
                ? null
                : () {
                    Navigator.pop(ctx);
                    unawaited(
                      run(() async {
                        final rev = playRevision, item = current;
                        if (item == null || loadingAudio) {
                          return;
                        }
                        if (playing) {
                          await progressEvent('position');
                        }
                        if (!active ||
                            rev != playRevision ||
                            current?['id'] != item['id']) {
                          return;
                        }
                        final point = position;
                        final transfer = await call('handoff', {
                          'relay': true,
                          'id': item['id'],
                          'device': d['device'],
                          'queue': {...queue, 'position': point},
                          'progress': {'position': point},
                          'confirm': true,
                        });
                        if (!active || rev != playRevision) {
                          return;
                        }
                        sending = transfer['offer'] ?? '';
                        show("Connecting to ${d['label']}…");
                        redraw();
                      }),
                    );
                  },
          ),
          if (d['device'] != grant['device'] &&
              d['relay'] == true &&
              d['current'] != '')
            Wrap(
              alignment: WrapAlignment.center,
              children: [
                for (final action in const [
                  ('previous', Icons.skip_previous_rounded, 'Previous'),
                  ('back15', Icons.replay_rounded, 'Back 15 seconds'),
                  ('pause', Icons.pause_rounded, 'Pause'),
                  ('resume', Icons.play_arrow_rounded, 'Resume'),
                  ('forward15', Icons.forward_rounded, 'Forward 15 seconds'),
                  ('next', Icons.skip_next_rounded, 'Next'),
                ])
                  IconButton(
                    icon: Icon(action.$2),
                    tooltip: action.$3,
                    onPressed: () => run(() async {
                      await call('remote', {
                        'id': d['current'],
                        'event': action.$1,
                        'device': d['device'],
                      });
                      show('Sent to ${d["label"]}');
                    }),
                  ),
              ],
            ),
        ],
      ],
    );
  }

  Future<void> nowPlaying() async {
    final reduced = MediaQuery.disableAnimationsOf(context);
    await showGeneralDialog<void>(
      context: context,
      barrierLabel: 'Close player',
      barrierDismissible: true,
      transitionDuration: Duration(milliseconds: reduced ? 0 : 290),
      transitionBuilder: (_, animation, _, child) {
        final curve = animation.drive(CurveTween(curve: Curves.easeOutCubic));
        return FadeTransition(
          opacity: curve,
          child: SlideTransition(
            position: Tween(
              begin: const Offset(0, .055),
              end: Offset.zero,
            ).animate(curve),
            child: child,
          ),
        );
      },
      pageBuilder: (ctx, _, _) => ValueListenableBuilder<int>(
        valueListenable: updates,
        builder: (ctx, _, _) {
          final t = current;
          if (!active || t == null) {
            return Material(
              color: base,
              child: Center(
                child: TextButton(
                  onPressed: () => Navigator.pop(ctx),
                  child: const Text('Close player'),
                ),
              ),
            );
          }
          final live = t['kind'] == 'station';
          final glow = playerTone(t);
          final accent = Color.lerp(
            glow,
            Theme.of(ctx).brightness == Brightness.light
                ? Colors.black
                : Colors.white,
            .74,
          )!;
          final notes = _timestamps(t['data']['lyrics'] ?? '');
          final line = notes.where((n) => n['at'] <= position).lastOrNull;
          final next =
              index + 1 < ids.length &&
                  queue['shuffle'] != true &&
                  queue['repeat'] != 'one'
              ? trackOf(ids[index + 1])
              : null;
          final waiting =
              recoveringAudio ||
              loadingAudio ||
              (playing &&
                  audio.processingState == ja.ProcessingState.buffering);
          final status = interrupted
              ? 'Interrupted'
              : recoveringAudio
              ? 'Reconnecting'
              : waiting
              ? 'Buffering'
              : live
              ? 'Live radio'
              : playbackLease?.uri != null
              ? 'On device'
              : quality == ''
              ? 'Music'
              : quality == 'original'
              ? 'Original audio'
              : '$quality kbps';
          final fade = Duration(
            milliseconds: reduced || MediaQuery.disableAnimationsOf(ctx)
                ? 0
                : 380,
          );
          return Focus(
            autofocus: true,
            onKeyEvent: (_, event) {
              if (live ||
                  !active ||
                  !widget.visible ||
                  ModalRoute.isCurrentOf(ctx) != true ||
                  HardwareKeyboard.instance.isControlPressed ||
                  HardwareKeyboard.instance.isAltPressed ||
                  HardwareKeyboard.instance.isMetaPressed) {
                return KeyEventResult.ignored;
              }
              if (event.logicalKey == LogicalKeyboardKey.keyD) {
                if (event is KeyDownEvent) {
                  unawaited(run(holdSpeed));
                }
                if (event is KeyUpEvent) {
                  unawaited(run(restoreSpeed));
                }
                return KeyEventResult.handled;
              }
              if (event is! KeyDownEvent) {
                return KeyEventResult.ignored;
              }
              if (event.logicalKey == LogicalKeyboardKey.keyB) {
                unawaited(run(() => quickMoment(t)));
                return KeyEventResult.handled;
              }
              if (event.logicalKey == LogicalKeyboardKey.keyJ ||
                  event.logicalKey == LogicalKeyboardKey.keyL) {
                jumpBy(
                  event.logicalKey == LogicalKeyboardKey.keyJ
                      ? -number(prefs['back']).round()
                      : number(prefs['forward']).round(),
                );
                return KeyEventResult.handled;
              }
              return KeyEventResult.ignored;
            },
            child: Material(
              color: base,
              child: AnimatedContainer(
                duration: fade,
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: const Alignment(-.54, -.62),
                    radius: 1.42,
                    colors: [
                      Color.lerp(base, glow, .60)!,
                      Color.lerp(base, glow, .21)!,
                      base,
                    ],
                  ),
                ),
                child: SafeArea(
                  child: LayoutBuilder(
                    builder: (context, box) {
                      final wide =
                          NativeLayout.of(
                            context,
                            (box.maxWidth - 80).clamp(0.0, 1110.0),
                          ).panes >
                          1;
                      final compact = box.maxHeight < 680;
                      final side = wide
                          ? math.min(
                              448.0,
                              math.min(box.maxWidth * .40, box.maxHeight * .69),
                            )
                          : math.max(
                              96.0,
                              math.min(
                                384.0,
                                math.min(
                                  box.maxWidth * .77,
                                  box.maxHeight * (compact ? .34 : .39),
                                ),
                              ),
                            );
                      final plainArt = Center(
                        child: AnimatedSwitcher(
                          duration: fade,
                          child: Container(
                            key: ValueKey(t['id']),
                            width: side,
                            height: side,
                            decoration: BoxDecoration(
                              borderRadius: BorderRadius.circular(22),
                              boxShadow: [
                                BoxShadow(
                                  color: glow.withValues(alpha: .30),
                                  blurRadius: 56,
                                  spreadRadius: 2,
                                ),
                                const BoxShadow(
                                  color: Colors.black45,
                                  blurRadius: 31,
                                  offset: Offset(0, 18),
                                ),
                              ],
                            ),
                            child: ClipRRect(
                              borderRadius: BorderRadius.circular(21),
                              child: cover(t, side),
                            ),
                          ),
                        ),
                      );
                      final art = live ? plainArt : artGestures(plainArt);
                      final controls = Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Row(
                            children: [
                              if (waiting)
                                const SizedBox.square(
                                  dimension: 12,
                                  child: CircularProgressIndicator(
                                    strokeWidth: 1.6,
                                  ),
                                )
                              else
                                Icon(
                                  live
                                      ? Icons.graphic_eq_rounded
                                      : playbackLease?.uri != null
                                      ? Icons.offline_pin_rounded
                                      : Icons.multitrack_audio_rounded,
                                  size: 16,
                                  color: accent,
                                ),
                              gapX(7),
                              Expanded(
                                child: Text(
                                  status.toUpperCase(),
                                  style: TextStyle(
                                    color: accent,
                                    letterSpacing: 1.4,
                                    fontSize: 11,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                              ),
                              if (!live)
                                Text(
                                  '${index + 1}  /  ${ids.length}',
                                  style: muted,
                                ),
                            ],
                          ),
                          gap(10),
                          Row(
                            children: [
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      _title(t),
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: headline.copyWith(
                                        fontSize: wide ? 34 : 26,
                                        fontWeight: FontWeight.w800,
                                        letterSpacing: -.85,
                                        height: 1.12,
                                      ),
                                    ),
                                    gap(6),
                                    Text(
                                      live &&
                                              liveSong.isNotEmpty &&
                                              liveID == t['id']
                                          ? liveSong
                                          : [
                                                  _artist(t),
                                                  if (_album(t).isNotEmpty)
                                                    _album(t),
                                                ]
                                                .where((s) => s.isNotEmpty)
                                                .join(' · '),
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: muted.copyWith(fontSize: 15),
                                    ),
                                  ],
                                ),
                              ),
                              favorite(t),
                            ],
                          ),
                          if (connect.remote) destination(),
                          if (resumePoint != null &&
                              resumeItem == t['id'] &&
                              position < resumePoint!)
                            TextButton(
                              onPressed: () => seek(resumePoint!),
                              child: Text('Return to ${_time(resumePoint!)}'),
                            ),
                          if (line != null) ...[
                            gap(16),
                            Text(
                              line['text'],
                              textAlign: TextAlign.center,
                              style: heading.copyWith(color: accent),
                              maxLines: 2,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ],
                          if (!live) ...[
                            gap(17),
                            SliderTheme(
                              data: SliderTheme.of(context).copyWith(
                                activeTrackColor: accent,
                                thumbColor: Colors.white,
                              ),
                              child: scrub(t, waveform: true),
                            ),
                          ],
                          gap(12),
                          Center(
                            child: FittedBox(
                              fit: BoxFit.scaleDown,
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  if (!live) ...[
                                    if (t['kind'] == 'episode')
                                      IconButton(
                                        tooltip: 'Skip backward',
                                        icon: const Icon(Icons.replay_10),
                                        onPressed: () => jumpBy(
                                          -number(prefs['back']).round(),
                                        ),
                                      )
                                    else
                                      shuffleButton(),
                                    gapX(7),
                                    IconButton(
                                      tooltip: 'Previous',
                                      icon: const Icon(
                                        Icons.skip_previous_rounded,
                                        size: 34,
                                      ),
                                      onPressed: canControl('previous')
                                          ? () => run(() => skip(-1))
                                          : null,
                                    ),
                                    gapX(12),
                                  ],
                                  IconButton.filled(
                                    style: IconButton.styleFrom(
                                      backgroundColor: Colors.white,
                                      foregroundColor: const Color(0xff111321),
                                      fixedSize: const Size.square(68),
                                    ),
                                    tooltip: playing || interrupted
                                        ? (live ? 'Stop' : 'Pause')
                                        : 'Play',
                                    onPressed: loadingAudio
                                        ? () => run(
                                            () => stopAudio(
                                              preservePosition: true,
                                            ),
                                          )
                                        : () => run(toggle),
                                    icon: Icon(
                                      loadingAudio || live && playing
                                          ? Icons.stop_rounded
                                          : playing || interrupted
                                          ? Icons.pause_rounded
                                          : Icons.play_arrow_rounded,
                                      size: 39,
                                    ),
                                  ),
                                  if (!live) ...[
                                    gapX(12),
                                    IconButton(
                                      tooltip: 'Next',
                                      icon: const Icon(
                                        Icons.skip_next_rounded,
                                        size: 34,
                                      ),
                                      onPressed: canControl('next')
                                          ? () => run(() => skip(1))
                                          : null,
                                    ),
                                    gapX(7),
                                    if (t['kind'] == 'episode')
                                      IconButton(
                                        tooltip: 'Skip forward',
                                        icon: const Icon(Icons.forward_30),
                                        onPressed: () => jumpBy(
                                          number(prefs['forward']).round(),
                                        ),
                                      )
                                    else
                                      repeatButton(),
                                  ],
                                ],
                              ),
                            ),
                          ),
                          gap(13),
                          Wrap(
                            alignment: WrapAlignment.spaceEvenly,
                            children: [
                              IconButton(
                                tooltip: 'Devices',
                                onPressed: () => run(handoff),
                                icon: const Icon(Icons.speaker_outlined),
                              ),
                              if (!live)
                                IconButton(
                                  tooltip: 'Save moment',
                                  icon: const Icon(Icons.bookmark_add_outlined),
                                  onPressed: () => run(() => quickMoment(t)),
                                ),
                              IconButton(
                                tooltip: 'Playback options',
                                onPressed: playerOptions,
                                icon: const Icon(Icons.tune_rounded),
                              ),
                              if (!live)
                                IconButton(
                                  tooltip: 'Queue',
                                  onPressed: showQueue,
                                  icon: const Icon(Icons.queue_music_rounded),
                                ),
                              if (!live)
                                IconButton(
                                  tooltip: 'Stop',
                                  onPressed: () => run(() async {
                                    await stopAudio(preservePosition: true);
                                    if (ctx.mounted) {
                                      Navigator.pop(ctx);
                                    }
                                  }),
                                  icon: const Icon(Icons.stop_circle_outlined),
                                ),
                            ],
                          ),
                          if (wide) loudness(),
                          if (error.isNotEmpty)
                            Text(
                              error,
                              style: TextStyle(color: coral),
                              textAlign: TextAlign.center,
                            ),
                          if (!live && next != null && (!compact || wide)) ...[
                            gap(14),
                            Material(
                              color: Colors.white.withValues(alpha: .065),
                              borderRadius: BorderRadius.circular(18),
                              clipBehavior: Clip.antiAlias,
                              child: ListTile(
                                leading: cover(next, 42),
                                onTap: showQueue,
                                title: Text(
                                  'Up next',
                                  style: muted.copyWith(fontSize: 12),
                                ),
                                subtitle: Text(
                                  _title(next),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: labelStyle,
                                ),
                                trailing: const Icon(
                                  Icons.chevron_right_rounded,
                                ),
                              ),
                            ),
                          ],
                        ],
                      );
                      return Column(
                        children: [
                          Padding(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 5,
                            ),
                            child: Row(
                              children: [
                                IconButton(
                                  tooltip: 'Minimize player',
                                  onPressed: () => Navigator.pop(ctx),
                                  icon: const Icon(
                                    Icons.keyboard_arrow_down_rounded,
                                    size: 29,
                                  ),
                                ),
                                Expanded(
                                  child: Text(
                                    fromDaily
                                        ? 'Daily  ·  Focus'
                                        : 'Now playing',
                                    textAlign: TextAlign.center,
                                    style: labelStyle,
                                  ),
                                ),
                                IconButton(
                                  tooltip: 'Details',
                                  onPressed: () => details(t),
                                  icon: const Icon(Icons.more_horiz_rounded),
                                ),
                              ],
                            ),
                          ),
                          Expanded(
                            child: Center(
                              child: SingleChildScrollView(
                                padding: EdgeInsets.fromLTRB(
                                  wide ? 40 : 22,
                                  12,
                                  wide ? 40 : 22,
                                  24,
                                ),
                                child: ConstrainedBox(
                                  constraints: BoxConstraints(
                                    maxWidth: wide ? 1110 : 505,
                                  ),
                                  child: NativePaneGroup(
                                    storageKey: cacheID('player.panes'),
                                    first: art,
                                    second: controls,
                                    middle: true,
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ],
                      );
                    },
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
    if (active) {
      await restoreSpeed();
    }
  }

  Future<void> playerOptions() => sheet('Playback', (ctx) {
    final t = current;
    if (t == null) {
      return [empty('The queue is empty.')];
    }
    final notes = _timestamps(t['data']['lyrics'] ?? '');
    return [
      ListTile(
        leading: const Icon(Icons.graphic_eq),
        title: Text(
          playbackLease?.uri != null
              ? 'Encrypted download'
              : t['kind'] == 'station'
              ? 'Live broadcast'
              : 'Server stream',
        ),
        subtitle: Text(
          soundIssue.isEmpty
              ? '${audio.processingState.name} · ${quality.isEmpty ? 'Default' : quality} · ${(audio.volume * 100).round()}% volume'
              : soundIssue,
        ),
      ),
      if (saved[t['id']] != null && online && !loadingAudio && !downloading)
        ListTile(
          leading: const Icon(Icons.build_outlined),
          title: const Text('Repair download'),
          subtitle: const Text(
            'Replace only this device copy and verify the new file.',
          ),
          onTap: () {
            Navigator.pop(ctx);
            unawaited(
              run(() async {
                if (!await confirm(
                      context,
                      'Replace this download?',
                      'Your library copy and listening history stay intact.',
                      proceed: 'Repair',
                    ) ||
                    !active ||
                    loadingAudio ||
                    downloading) {
                  return;
                }
                if (current?['id'] == t['id'] && playbackLease?.uri != null) {
                  await stopAudio(preservePosition: true);
                }
                if (!active) {
                  return;
                }
                await removeLocal(t);
                if (active) {
                  await download([t]);
                }
              }),
            );
          },
        ),
      if ((playing || (windowsClient && t['kind'] == 'episode' && online)) &&
          t['kind'] != 'station')
        ListTile(
          leading: const Icon(Icons.volume_up_rounded),
          title: const Text('Restore sound'),
          onTap: () {
            Navigator.pop(ctx);
            if (windowsClient && online && t['kind'] == 'episode') {
              unawaited(
                run(() => playAt(ids, index, position, freshEpisode: true)),
              );
            } else {
              unawaited(run(() => restartOutput(position)));
            }
          },
        ),
      if (saved[t['id']] != null)
        ListTile(
          leading: const Icon(Icons.download_done),
          title: const Text('Remove download'),
          onTap: downloading || loadingAudio
              ? null
              : () {
                  Navigator.pop(ctx);
                  unawaited(run(() => removeDownload(t)));
                },
        ),
      _fold('Playback options', Icons.tune, [
        Wrap(
          alignment: WrapAlignment.center,
          children: [
            IconButton(
              tooltip: 'Devices',
              icon: const Icon(Icons.speaker_outlined),
              onPressed: () => run(handoff),
            ),
          ],
        ),
        loudness(),
        Wrap(
          alignment: WrapAlignment.spaceAround,
          children: [
            if (t['kind'] != 'station' && canControl('speed'))
              PopupMenuButton<double>(
                tooltip: t['kind'] == 'episode'
                    ? 'Speed for this show'
                    : 'Speed',
                onSelected: (v) {
                  if (connect.remote) {
                    unawaited(connect.command('speed', value: v));
                    return;
                  }
                  speed = v;
                  final parent = t['parent'];
                  if (t['kind'] == 'episode' &&
                      parent is String &&
                      parent.isNotEmpty) {
                    prefs['showSpeeds'] = {
                      ...?prefs['showSpeeds'] as Json?,
                      parent: v,
                    };
                    if (online) {
                      unawaited(
                        run(() async {
                          await call('settings', {'options': prefs});
                        }),
                      );
                    }
                  }
                  unawaited(audio.setSpeed(v));
                  redraw();
                },
                itemBuilder: (_) => [
                  for (final v in <double>[
                    .5,
                    .75,
                    1,
                    1.25,
                    1.5,
                    1.75,
                    2,
                    2.5,
                    3,
                  ])
                    PopupMenuItem(value: v, child: Text('$v×')),
                ],
                child: Padding(
                  padding: const EdgeInsets.all(12),
                  child: Text('$speed×'),
                ),
              ),
            TextButton.icon(
              onPressed: sleepMenu,
              icon: const Icon(Icons.bedtime_outlined),
              label: Text(timerText),
            ),
            if (podcastKey.isNotEmpty && !connect.remote)
              TextButton.icon(
                onPressed: () => run(podcastOptions),
                icon: const Icon(Icons.tune),
                label: const Text('This show'),
              ),
            if (!windowsClient)
              TextButton(
                onPressed: () => run(equalizer),
                child: const Text('Equalizer'),
              ),
          ],
        ),
      ]),
      _fold('Skip, loop & bookmarks', Icons.bookmark_outline, [
        Wrap(
          alignment: WrapAlignment.center,
          children: [
            TextButton(
              onPressed: () => seek(position - number(prefs['back'])),
              child: Text("−${prefs['back']}s"),
            ),
            TextButton(
              onPressed: () => seek(position + number(prefs['forward'])),
              child: Text("+${prefs['forward']}s"),
            ),
            TextButton(
              onPressed: () {
                if (loopB != null) {
                  loopA = loopB = null;
                } else if (loopA != null && position > loopA!) {
                  loopB = position;
                } else {
                  loopA = position;
                }
                redraw();
              },
              child: Text(
                loopB != null
                    ? 'Clear loop'
                    : loopA != null
                    ? 'Set B'
                    : 'Set A',
              ),
            ),
            TextButton(
              onPressed: () => run(() => bookmark(t)),
              child: const Text('Bookmark'),
            ),
          ],
        ),

        ...timestamps(t, 'Bookmarks', rows(pos(t)['bookmarks'])),
      ]),
      if (rows(t['data']['chapters']).isNotEmpty)
        _fold(
          'Chapters',
          Icons.list,
          timestamps(
            t,
            'Chapters',
            rows(t['data']['chapters']),
          ).skip(1).toList(),
        ),
      if (notes.isNotEmpty || t['data']['lyrics'] != null)
        _fold('Lyrics', Icons.lyrics_outlined, [
          if (notes.isNotEmpty)
            ...timestamps(t, 'Lyrics', notes).skip(1)
          else
            Text(t['data']['lyrics']),
        ]),
    ];
  });
  List<Widget> timestamps(Json t, String name, List<Json> notes) => [
    if (notes.isNotEmpty) Text(name, style: heading),
    for (final n in notes)
      ListTile(
        contentPadding: EdgeInsets.zero,
        leading: Text(_time(n['at']), style: TextStyle(color: mint)),
        title: Text(n['text']),
        onTap: () => run(() async {
          if (current?['id'] == t['id'] && playing) {
            await seek(number(n['at']));
          } else {
            await playTracks([t], 0, from: number(n['at']));
          }
        }),
        trailing: name == 'Bookmarks'
            ? PopupMenuButton<String>(
                tooltip: 'Bookmark options',
                onSelected: (op) => run(() => editMoment(t, n, op)),
                itemBuilder: (_) => const [
                  PopupMenuItem(
                    value: 'rename-bookmark',
                    child: Text('Rename'),
                  ),
                  PopupMenuItem(
                    value: 'delete-bookmark',
                    child: Text('Delete'),
                  ),
                ],
              )
            : null,
      ),
  ];
}

// Keep dragging local to the thumb. Committing once avoids starting a new
// decoder request on every mouse or touch move, including during streaming.
class _MusicSeek extends StatefulWidget {
  const _MusicSeek({
    super.key,
    required this.point,
    required this.total,
    required this.jump,
    this.loadWave,
    this.markers = const [],
  });
  final Future<Json> Function()? loadWave;
  final double point, total;
  final List<double> markers;
  final ValueChanged<double> jump;
  @override
  State<_MusicSeek> createState() => _MusicSeekState();
}

class _MusicSeekState extends State<_MusicSeek> {
  double? preview, prior;
  bool cancelled = false;
  Duration? last;
  void cancelPreview() {
    cancelled = true;
    prior = null;
    last = null;
    if (mounted) {
      setState(() => preview = null);
    }
  }

  List<double> peaks = [];
  @override
  void initState() {
    super.initState();
    final load = widget.loadWave;
    if (load != null) {
      unawaited(_load(load));
    }
  }

  Future<void> _load(Future<Json> Function() load) async {
    try {
      final wave = await load();
      if (mounted && wave['peaks'] is List) {
        setState(
          () => peaks = (wave['peaks'] as List)
              .map((v) => (v as num).toDouble())
              .toList(),
        );
      }
    } catch (_) {
      /* Seeking is independent of waveform availability. */
    }
  }

  @override
  Widget build(BuildContext context) {
    final total = widget.total.isFinite ? math.max(widget.total, 0.0) : 0.0;
    final point = (preview ?? widget.point).clamp(0.0, total).toDouble();
    final style = muted.copyWith(
      fontSize: 12,
      fontFeatures: const [paint.FontFeature.tabularFigures()],
    );
    return Row(
      children: [
        Text(_time(point), style: style),
        gapX(7),
        Expanded(
          child: Stack(
            alignment: Alignment.center,
            children: [
              if (peaks.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 6),
                  child: Row(
                    children: [
                      for (final (i, v) in peaks.indexed)
                        Expanded(
                          child: Container(
                            height: 3 + v * 29,
                            margin: const EdgeInsets.symmetric(horizontal: .35),
                            decoration: BoxDecoration(
                              borderRadius: BorderRadius.circular(2),
                              color: i * total < point * peaks.length
                                  ? mint
                                  : fg.withValues(alpha: .3),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              if (total > 0)
                for (final at in widget.markers)
                  IgnorePointer(
                    child: Align(
                      alignment: Alignment(
                        (at / total * 2 - 1).clamp(-1.0, 1.0),
                        0,
                      ),
                      child: const SizedBox(
                        width: 2,
                        height: 18,
                        child: ColoredBox(color: Colors.amber),
                      ),
                    ),
                  ),
              SliderTheme(
                data: SliderTheme.of(context).copyWith(
                  trackHeight: peaks.isEmpty ? 4 : 0,
                  thumbShape: const RoundSliderThumbShape(
                    enabledThumbRadius: 6,
                  ),
                  overlayShape: const RoundSliderOverlayShape(
                    overlayRadius: 13,
                  ),
                ),
                child: CallbackShortcuts(
                  bindings: {
                    const SingleActivator(LogicalKeyboardKey.escape):
                        cancelPreview,
                  },
                  child: Listener(
                    onPointerDown: (_) {
                      cancelled = false;
                      prior = null;
                      last = null;
                    },
                    onPointerCancel: (_) => cancelPreview(),
                    child: Slider(
                      value: point,
                      max: math.max(1.0, total),
                      padding: const EdgeInsets.symmetric(horizontal: 6),
                      inactiveColor: peaks.isEmpty
                          ? fg.withValues(alpha: .16)
                          : Colors.transparent,
                      activeColor: peaks.isEmpty ? mint : Colors.transparent,
                      thumbColor: fg,
                      semanticFormatterCallback: (v) => 'Seek to ${_time(v)}',
                      onChangeStart: (_) {
                        cancelled = false;
                        prior = null;
                        last = null;
                      },
                      onChanged: total <= 0
                          ? null
                          : (v) {
                              if (cancelled) {
                                return;
                              }
                              final now = Duration(
                                microseconds:
                                    DateTime.now().microsecondsSinceEpoch,
                              );
                              final delta = v - (prior ?? v);
                              final seconds = math.max(
                                .008,
                                (now - (last ?? now)).inMicroseconds / 1000000,
                              );
                              final fine =
                                  prior != null &&
                                  delta.abs() / seconds / total < .12;
                              setState(
                                () => preview = fine
                                    ? ((preview ?? point) + delta * .25).clamp(
                                        0.0,
                                        total,
                                      )
                                    : v,
                              );
                              prior = v;
                              last = now;
                            },
                      onChangeEnd: (v) {
                        if (cancelled) {
                          return;
                        }
                        final target = preview ?? v;
                        setState(() => preview = prior = null);
                        widget.jump(target);
                      },
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        gapX(7),
        Text('−${_time(total - point)}', style: style),
      ],
    );
  }
}
