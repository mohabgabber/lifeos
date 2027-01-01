part of 'music.dart';

enum _RadioBand { directory, saved, favorites }

extension _RadioMusic on _MusicState {
  Future<Json> broadcast(String action, [Json body = const {}]) =>
      call('radio', {
        'radio': {'action': action, ...body},
      });
  List<Json> get stations =>
      tracks.where((t) => t['kind'] == 'station').toList()..sort((x, y) {
        final a = pos(x), b = pos(y);
        if ((a['favorite'] == true) != (b['favorite'] == true)) {
          return a['favorite'] == true ? -1 : 1;
        }
        return (b['playedAt'] ?? '').toString().compareTo(
          (a['playedAt'] ?? '').toString(),
        );
      });
  Future<void> radioTick() async {
    if (!active || restricted || stations.isEmpty || radioSyncing) return;
    radioSyncing = true;
    try {
      final id = current?['kind'] == 'station' ? current!['id'] : null;
      if (id != null && playing) {
        final result = await broadcast('now', {'id': id});
        if (active && current?['id'] == id) {
          liveSong = result['song'] ?? '';
          liveID = id;
        }
      }
      final j = await broadcast('jobs');
      if (!active) return;
      airJobs = rows(j['jobs']);
      for (final job in airJobs) {
        if (job['kind'] == 'alarm' &&
            job['state'] == 'ringing' &&
            (DateTime.now().millisecondsSinceEpoch - number(job['at'])).abs() <
                90000 &&
            heardAlarms.add(job['id']) &&
            !playing &&
            !loadingAudio) {
          final target = trackOf(job['station']);
          if (target != null) await playTracks([target], 0);
        }
      }
      redraw();
    } finally {
      radioSyncing = false;
    }
  }

  void reconnectStation() {
    final t = current;
    if (!active ||
        stoppedByTimer ||
        timerExpired ||
        t?['kind'] != 'station' ||
        airTries >= 6 ||
        reconnecting) {
      return;
    }
    final rev = playRevision;
    reconnecting = true;
    Future.delayed(Duration(seconds: 1 << airTries++), () {
      reconnecting = false;
      if (active &&
          playRevision == rev &&
          !loadingAudio &&
          current?['id'] == t?['id']) {
        unawaited(run(() => playAt(ids, index, 0)));
      }
    });
  }

  Future<void> radioDirectory(String mode, [String term = '']) async {
    final epoch = ++airSearch;
    looking = true;
    radioBand = _RadioBand.directory;
    radioFilter = mode;
    redraw();
    try {
      final request = <String, dynamic>{if (term.isNotEmpty) mode: term};
      final answer = await broadcast('search', request);
      if (active && epoch == airSearch) airList = rows(answer['stations']);
    } finally {
      if (active && epoch == airSearch) {
        looking = false;
        redraw();
      }
    }
  }

  Future<void> openStation(Json row) async {
    final turn = ++stationRequest;
    final x = await broadcast('save', {
      'url': row['url_resolved'],
      'name': row['name'],
      'country': row['country'] ?? '',
      'language': row['language'] ?? '',
      'genre': row['tags'] ?? '',
    });
    if (!active || turn != stationRequest) return;
    await reload();
    if (!active || turn != stationRequest) return;
    final t = trackOf(x['id']);
    if (t != null) await playTracks([t], 0);
  }

  Future<void> planRadio(Json t) async {
    final f = await fields(
      t['data']['title'],
      {
        'mode': 'alarm',
        'minutes': 30,
        'permitted': false,
        'start': DateTime.now().add(const Duration(minutes: 1)),
      },
      (d, draw) => [
        DropdownButton<String>(
          isExpanded: true,
          value: d['mode'],
          items: const [
            DropdownMenuItem(value: 'alarm', child: Text('Radio alarm')),
            DropdownMenuItem(value: 'record', child: Text('Record to Music')),
            DropdownMenuItem(value: 'remove', child: Text('Remove station')),
          ],
          onChanged: (v) {
            d['mode'] = v;
            draw();
          },
        ),
        if (d['mode'] != 'remove')
          ListTile(
            leading: const Icon(Icons.schedule),
            title: Text((d['start'] as DateTime).toString().substring(0, 16)),
            onTap: () async {
              final now = DateTime.now();
              final day = await showDatePicker(
                context: context,
                firstDate: now,
                lastDate: now.add(const Duration(days: 365)),
                initialDate: d['start'],
              );
              if (day == null || !mounted) return;
              final at = await showTimePicker(
                context: context,
                initialTime: TimeOfDay.fromDateTime(d['start']),
              );
              if (at != null) {
                d['start'] = DateTime(
                  day.year,
                  day.month,
                  day.day,
                  at.hour,
                  at.minute,
                );
                draw();
              }
            },
          ),
        if (d['mode'] == 'record') ...[
          DropdownButton<int>(
            value: d['minutes'],
            items: [
              for (final n in [5, 15, 30, 60, 90, 120, 180, 360])
                DropdownMenuItem(value: n, child: Text('$n minutes')),
            ],
            onChanged: (v) {
              d['minutes'] = v;
              draw();
            },
          ),
          CheckboxListTile(
            title: const Text('Recording is permitted'),
            value: d['permitted'],
            onChanged: (v) {
              d['permitted'] = v;
              draw();
            },
          ),
        ],
        if (d['mode'] == 'alarm')
          const Text(
            'An alert appears on your notification wall. Automatic playback requires Music to be running, unlocked and idle.',
          ),
      ],
    );
    if (f == null) return;
    await broadcast(f['mode'], {
      'id': t['id'],
      'start': (f['start'] as DateTime).millisecondsSinceEpoch,
      'minutes': f['minutes'],
      'permitted': f['permitted'],
    });
    if (f['mode'] == 'remove') {
      if (current?['id'] == t['id']) await stopAudio();
      await reload();
    }
    await radioTick();
  }

  List<Widget> radioPage() {
    if (restricted) {
      return [const Text('Radio is unavailable for this profile.')];
    }
    final directory = radioBand == _RadioBand.directory;
    final favorites = radioBand == _RadioBand.favorites;
    if (directory && airSearch == 0) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active && airSearch == 0 && radioBand == _RadioBand.directory) {
          unawaited(run(() => radioDirectory('Popular')));
        }
      });
    }
    final station = current?['kind'] == 'station' ? current : null;
    final presets = favorites
        ? favoritesFor(_FavoriteShelf.stations)
        : stations;
    final names = directory
        ? airList.map((t) => t['name'] as String).toList()
        : presets.map(_title).toList();
    void tunePreset(int i) {
      stationRequest++;
      unawaited(run(() => playTracks(presets, i)));
    }

    return [
      Wrap(
        spacing: 8,
        children: [
          ChoiceChip(
            label: const Text('Popular'),
            selected: directory && radioFilter == 'Popular',
            onSelected: (_) => run(() => radioDirectory('Popular')),
          ),
          ChoiceChip(
            label: const Text('Saved'),
            selected: radioBand == _RadioBand.saved,
            onSelected: (_) {
              radioBand = _RadioBand.saved;
              redraw();
            },
          ),
          ChoiceChip(
            label: const Text('Favorite stations'),
            selected: favorites,
            onSelected: (_) {
              radioBand = _RadioBand.favorites;
              redraw();
            },
          ),
        ],
      ),
      Row(
        children: [
          DropdownButton<String>(
            value: searchRadioBy,
            items: [
              for (final v in ['query', 'country', 'language', 'genre'])
                DropdownMenuItem(
                  value: v,
                  child: Text(v == 'query' ? 'Name' : v),
                ),
            ],
            onChanged: (v) {
              searchRadioBy = v!;
              redraw();
            },
          ),
          gapX(),
          Expanded(
            child: TextField(
              decoration: const InputDecoration(hintText: 'Search radio'),
              textInputAction: TextInputAction.search,
              onSubmitted: (v) =>
                  run(() => radioDirectory(searchRadioBy, v.trim())),
            ),
          ),
        ],
      ),

      gap(),
      if (looking && directory)
        const LinearProgressIndicator()
      else
        _Receiver(
          key: ValueKey((radioFilter, radioBand, names.firstOrNull)),
          names: names,
          band: directory
              ? radioFilter
              : favorites
              ? 'Favorites'
              : 'Saved',
          live: playing && station != null ? station['data']['title'] : '',
          stop: () {
            stationRequest++;
            unawaited(run(stopAudio));
          },
          onTune: directory
              ? (i) => unawaited(run(() => openStation(airList[i])))
              : tunePreset,
        ),
      gap(),
      if (station != null)
        Container(
          padding: const EdgeInsets.all(18),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(24),
            color: surface,
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                playing ? '●  LIVE RADIO' : 'RADIO',
                style: TextStyle(color: mint, fontSize: 12, letterSpacing: 2),
              ),
              gap(),
              Text(station['data']['title'], style: headline),
              if (liveID == station['id'] && liveSong.isNotEmpty)
                Text(liveSong),
              Row(
                children: [
                  IconButton.filled(
                    tooltip: playing ? 'Stop' : 'Play',
                    onPressed: () => run(toggle),
                    icon: Icon(playing ? Icons.stop : Icons.play_arrow),
                  ),
                  favorite(station),
                  const Spacer(),
                  PopupMenuButton<int>(
                    tooltip: 'Sleep timer',
                    icon: const Icon(Icons.bedtime_outlined),
                    itemBuilder: (ctx) => [
                      for (final i in [0, 15, 30, 45, 60, 90])
                        PopupMenuItem(
                          value: i,
                          child: Text(i == 0 ? 'Timer off' : '$i minutes'),
                        ),
                    ],
                    onSelected: (n) {
                      sleep = n == 0
                          ? null
                          : DateTime.now().add(Duration(minutes: n));
                      redraw();
                    },
                  ),
                ],
              ),
            ],
          ),
        ),
      if (!directory && presets.isEmpty)
        empty(
          favorites
              ? 'Tap the heart on a station to save it here.'
              : 'Tune in to a station to save it here.',
        ),
      if (presets.isNotEmpty)
        ExpansionTile(
          key: PageStorageKey(('music-saved-stations', radioBand)),
          initiallyExpanded: !directory,
          title: Text(
            favorites
                ? 'Favorite stations · ${presets.length}'
                : 'Saved and recent',
          ),
          children: [
            for (final (i, t) in presets.indexed)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: favorite(t),
                title: Text(
                  t['data']['title'],
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                onTap: () => tunePreset(i),
                trailing: IconButton(
                  tooltip: 'Schedule or remove',
                  icon: const Icon(Icons.more_horiz),
                  onPressed: () => run(() => planRadio(t)),
                ),
              ),
          ],
        ),
      if (airJobs.isNotEmpty)
        ExpansionTile(
          key: const PageStorageKey('music-radio-jobs'),
          title: const Text('Recordings and alarms'),
          children: [
            for (final j in airJobs)
              ListTile(
                title: Text(
                  trackOf(j['station'])?['data']['title'] ?? 'Station',
                ),
                subtitle: Text(
                  "${j['kind']} · ${j['state']} · ${DateTime.fromMillisecondsSinceEpoch(j['at']).toString().substring(0, 16)}",
                ),
                trailing: ['scheduled', 'recording'].contains(j['state'])
                    ? IconButton(
                        tooltip: 'Cancel',
                        icon: const Icon(Icons.close),
                        onPressed: () => run(() async {
                          await broadcast('cancel', {'id': j['id']});
                          await radioTick();
                        }),
                      )
                    : null,
              ),
          ],
        ),
      Row(
        children: [
          Expanded(
            child: Text(
              directory ? 'Worldwide' : 'Custom stations',
              style: heading,
            ),
          ),
          IconButton(
            tooltip: 'Add station',
            icon: const Icon(Icons.add_link),
            onPressed: () => run(() async {
              final f = await fields(
                'Add station',
                {},
                (d, _) => [
                  TextFormField(
                    decoration: const InputDecoration(labelText: 'Name'),
                    onChanged: (v) => d['name'] = v,
                  ),
                  TextFormField(
                    decoration: const InputDecoration(
                      labelText: 'Direct HTTPS audio URL',
                    ),
                    keyboardType: TextInputType.url,
                    onChanged: (v) => d['url_resolved'] = v,
                  ),
                ],
              );
              if (f != null) await openStation(f);
            }),
          ),
        ],
      ),
      if (directory && !looking)
        if (airList.isEmpty)
          const Text('No matching HTTPS stations. Try another filter.')
        else
          for (final row in airList)
            ListTile(
              leading: Icon(Icons.play_circle_outline, color: mint),
              title: Text(
                row['name'],
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text("${row['country']} · ${row['codec']}"),
              onTap: () => run(() => openStation(row)),
            ),
      Text('Station directory by Radio Browser', style: muted),
    ];
  }
}

class _Receiver extends StatefulWidget {
  const _Receiver({
    super.key,
    required this.names,
    required this.band,
    required this.live,
    required this.onTune,
    required this.stop,
  });
  final List<String> names;
  final String band, live;
  final ValueChanged<int> onTune;
  final VoidCallback stop;
  @override
  State<_Receiver> createState() => _ReceiverState();
}

class _ReceiverState extends State<_Receiver> {
  int value = 0;
  double? drag;
  int get last => widget.names.length - 1;
  void align() {
    final i = widget.names.indexOf(widget.live);
    if (i >= 0) {
      value = i;
    } else {
      value = value.clamp(0, math.max(0, last));
    }
  }

  @override
  void initState() {
    super.initState();
    align();
  }

  @override
  void didUpdateWidget(_Receiver old) {
    super.didUpdateWidget(old);
    if (old.live != widget.live && drag == null) {
      align();
    }
    value = value.clamp(0, math.max(0, last));
  }

  void preview(int n) {
    if (n < 0 || n > last || n == value) {
      return;
    }
    HapticFeedback.selectionClick();
    setState(() => value = n);
  }

  void tune(int n) {
    if (n < 0 || n > last) {
      return;
    }
    preview(n);
    widget.onTune(n);
  }

  @override
  Widget build(BuildContext context) {
    const ink = Color(0xff431e11), gold = Color(0xfff1cb98);
    const stamp = TextStyle(
      fontFamily: 'monospace',
      fontSize: 11,
      color: gold,
      letterSpacing: 1.2,
      fontWeight: FontWeight.bold,
    );
    final name = last < 0 ? 'No presets' : widget.names[value];
    final live = last >= 0 && widget.live == name;
    final ratio = value / math.max(1, last);
    final amount = math.min(7, last + 1);
    final grille = Expanded(
      child: SizedBox(height: 82, child: CustomPaint(painter: _Grille())),
    );
    Widget key(IconData icon, String title, VoidCallback? click) =>
        IconButton.filled(
          tooltip: title,
          onPressed: click,
          style: IconButton.styleFrom(
            backgroundColor: gold,
            foregroundColor: ink,
            disabledForegroundColor: gold.withValues(alpha: .3),
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(7),
            ),
          ),
          icon: Icon(icon),
        );
    return Container(
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(24),
        gradient: const LinearGradient(
          colors: [
            Color(0xff723d25),
            Color(0xffc18052),
            Color(0xff673422),
            Color(0xffa36439),
          ],
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
        ),
        boxShadow: const [
          BoxShadow(
            blurRadius: 16,
            color: Colors.black38,
            offset: Offset(0, 6),
          ),
        ],
      ),
      child: Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          border: Border.all(color: gold),
          borderRadius: BorderRadius.circular(15),
          gradient: const LinearGradient(
            colors: [Color(0xff33302a), Color(0xff191617)],
          ),
        ),
        child: Column(
          children: [
            Row(
              children: [
                const Text('● S T E R E O', style: stamp),
                const Spacer(),
                Text('${widget.band} · ${last + 1}', style: stamp),
              ],
            ),
            gap(12),
            Container(
              decoration: BoxDecoration(
                border: Border.all(width: 3, color: Colors.black87),
                gradient: const LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [
                    Color(0xffc58440),
                    Color(0xffffdb91),
                    Color(0xffdf9d51),
                  ],
                ),
                borderRadius: BorderRadius.circular(10),
              ),
              padding: const EdgeInsets.fromLTRB(12, 10, 12, 6),
              child: Column(
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: stamp.copyWith(
                            fontSize: 18,
                            color: ink,
                            letterSpacing: 0,
                          ),
                        ),
                      ),
                      gapX(),
                      Text(
                        (value + 1).toString().padLeft(2, '0'),
                        style: stamp.copyWith(fontSize: 19, color: ink),
                      ),
                    ],
                  ),
                  LayoutBuilder(
                    builder: (_, box) {
                      int station(Offset p) =>
                          (p.dx / box.maxWidth * math.max(last, 0))
                              .round()
                              .clamp(0, math.max(last, 0));
                      return GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onTapUp: (d) => tune(station(d.localPosition)),
                        onHorizontalDragUpdate: (d) =>
                            preview(station(d.localPosition)),
                        onHorizontalDragEnd: (_) => tune(value),
                        child: SizedBox(
                          height: 43,
                          child: Stack(
                            children: [
                              Row(
                                mainAxisAlignment:
                                    MainAxisAlignment.spaceBetween,
                                crossAxisAlignment: CrossAxisAlignment.end,
                                children: [
                                  for (int i = 0; i <= 50; i++)
                                    Container(
                                      color: ink,
                                      width: i % 5 == 0 ? 1.5 : 1,
                                      height: i % 5 == 0 ? 34 : 18,
                                    ),
                                ],
                              ),
                              Positioned(
                                left: (box.maxWidth - 3) * ratio,
                                child: Container(
                                  height: 40,
                                  width: 3,
                                  color: const Color(0xffbe2411),
                                ),
                              ),
                            ],
                          ),
                        ),
                      );
                    },
                  ),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      for (int i = 0; i < amount; i++)
                        Text(
                          (1 + (i * last / math.max(1, amount - 1)).round())
                              .toString()
                              .padLeft(2, '0'),
                          style: stamp.copyWith(color: ink),
                        ),
                    ],
                  ),
                ],
              ),
            ),
            gap(15),
            Row(
              children: [
                grille,
                key(
                  Icons.skip_previous,
                  'Previous station',
                  value > 0 ? () => tune(value - 1) : null,
                ),
                gapX(6),
                Semantics(
                  slider: true,
                  label: 'Tuning knob',
                  value: name.isEmpty ? 'Preset ${value + 1}' : name,
                  increasedValue: value < last
                      ? (widget.names[value + 1].isEmpty
                            ? 'Preset ${value + 2}'
                            : widget.names[value + 1])
                      : null,
                  decreasedValue: value > 0
                      ? (widget.names[value - 1].isEmpty
                            ? 'Preset $value'
                            : widget.names[value - 1])
                      : null,
                  onIncrease: value < last ? () => tune(value + 1) : null,
                  onDecrease: value > 0 ? () => tune(value - 1) : null,
                  child: GestureDetector(
                    onTap: () => tune(value),
                    onHorizontalDragStart: (_) => drag = value * 16.0,
                    onHorizontalDragUpdate: (d) {
                      drag = ((drag ?? 0) + d.delta.dx).clamp(
                        0,
                        math.max(0, last) * 16.0,
                      );
                      preview((drag! / 16).round());
                    },
                    onHorizontalDragEnd: (_) {
                      drag = null;
                      tune(value);
                    },
                    onHorizontalDragCancel: () => drag = null,
                    child: Transform.rotate(
                      angle: (ratio - .5) * 5.1,
                      child: Container(
                        width: 82,
                        height: 82,
                        alignment: Alignment.topCenter,
                        padding: const EdgeInsets.all(4),
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          border: Border.all(
                            width: 4,
                            color: const Color(0xff986738),
                          ),
                          boxShadow: const [
                            BoxShadow(
                              color: Colors.black87,
                              blurRadius: 8,
                              spreadRadius: 3,
                            ),
                          ],
                          gradient: const SweepGradient(
                            colors: [
                              gold,
                              Color(0xffa17d4a),
                              Color(0xfffff0ca),
                              Color(0xff9e794b),
                              gold,
                              Color(0xffffedc3),
                              gold,
                            ],
                          ),
                        ),
                        child: Container(width: 4, height: 18, color: ink),
                      ),
                    ),
                  ),
                ),
                gapX(6),
                key(
                  Icons.skip_next,
                  'Next station',
                  value < last ? () => tune(value + 1) : null,
                ),
                grille,
              ],
            ),
            gap(10),
            Row(
              children: [
                const Expanded(child: Text('DRAG TO TUNE', style: stamp)),
                FilledButton.icon(
                  onPressed: last < 0
                      ? null
                      : live
                      ? widget.stop
                      : () => tune(value),
                  style: FilledButton.styleFrom(
                    backgroundColor: gold,
                    foregroundColor: ink,
                  ),
                  icon: Icon(live ? Icons.stop : Icons.play_arrow),
                  label: Text(live ? 'Stop' : 'Listen'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _Grille extends CustomPainter {
  @override
  void paint(Canvas canvas, Size size) {
    canvas.clipRRect(
      RRect.fromRectAndRadius(Offset.zero & size, const Radius.circular(9)),
    );
    final p = Paint()..color = const Color(0xff695442);
    canvas.drawRect(Offset.zero & size, p);
    p.color = const Color(0xff17120d);
    for (double x = 2; x < size.width; x += 5) {
      for (double y = 2; y < size.height; y += 5) {
        canvas.drawCircle(Offset(x, y), 1.5, p);
      }
    }
  }

  @override
  bool shouldRepaint(_Grille oldDelegate) => false;
}
