part of 'main.dart';

String _visitTime(Json row) {
  final from = _dyDate(row['from']);
  final to = _dyDate(row['to']);
  return '${DateFormat.MMMd().format(from)} · ${DateFormat.Hm().format(from)} – ${DateFormat.Hm().format(to)} · ${to.difference(from).inMinutes} min';
}

bool _routeUpgradeBusy = false;
// Upgrades restore only an already authorized recording. This path cannot
// start capture, request any permission, or switch the recorder's owner.
Future<void> _resumeDailyRoute(LedgerApi api) async {
  if (!nativeSupports(NativeService.deviceLocation) || _routeUpgradeBusy) return;
  final session = api.token;
  _routeUpgradeBusy = true;
  try {
    if (session.isEmpty ||
        await _dailyNative.invokeMethod<bool>('routeUpgrade') != true ||
        api.token != session) {
      return;
    }
    final grant = await api.post('v1/daily/access', {});
    if (grant['member'] == null ||
        grant['locked'] == true ||
        session != api.token) {
      return;
    }
    final owner = sha256
        .convert(utf8.encode('daily/${api.origin}/${grant['member']}'))
        .toString();
    final pref = await LedgerApi.storage.read(key: 'daily.route/$owner');
    if (pref == 'no' || session != api.token) {
      return;
    }
    final state = await _dailyNative.invokeMapMethod<String, dynamic>(
      'routeStatus',
      {'owner': owner},
    );
    if (state?['enabled'] != true || session != api.token) return;
    final upload = await api.post('v1/daily/journey', {'op': 'grant'});
    if (session != api.token ||
        await LedgerApi.storage.read(key: 'daily.route/$owner') == 'no' ||
        session != api.token) {
      return;
    }
    if (upload['paused'] == true) {
      await LedgerApi.storage.write(key: 'daily.route/$owner', value: 'no');
      await _dailyNative.invokeMethod<void>('routeConfig', {'owner': owner});
      return;
    }
    await _dailyNative.invokeMethod<dynamic>('routeConfig', {
      'owner': owner,
      'origin': api.origin,
      'ticket': upload['ticket'],
    });
  } on Object {
    /* Offline or locked Daily. Retry on resume. */
  } finally {
    _routeUpgradeBusy = false;
  }
}

extension _DailyPlaces on _DailyState {
  Future<bool> wantsTrail() async {
    final choice = await LedgerApi.storage.read(key: 'daily.route/$owner');
    return choice != 'no';
  }

  Future<void> ensureTrail({bool force = false}) async {
    if ((!force && _routeUpgradeBusy) ||
        !_placesAllowed ||
        _grantingRoute ||
        !await wantsTrail() ||
        !active) {
      return;
    }
    _grantingRoute = true;
    try {
      final state = await native('routeStatus');
      if (state['bound'] != true ||
          !active ||
          (!force && state['enabled'] != true)) {
        return;
      }
      if (!force && state['configured'] == true && state['retry'] != true) {
        return;
      }
      final grant = await room.call('journey', {
        'op': 'grant',
        'resume': force,
      });
      if (grant['paused'] == true && active) {
        await LedgerApi.storage.write(key: 'daily.route/$owner', value: 'no');
        if (active) await native('routeConfig');
        return;
      }
      if (active && await wantsTrail() && active) {
        await native('routeConfig', {
          'origin': api.origin,
          'ticket': grant['ticket'],
        });
      }
    } finally {
      _grantingRoute = false;
    }
  }

  Future<void> _startPlacesIfNeeded() async {
    try {
      final result = await native('setupPlaces', {
        'householdOwner': room.grant['owner'] == true,
      });
      if (!active) return;
      deviceStatus['locationRunning'] = result['running'] == true;
      await ensureTrail();
      if (!active) return;
      _placesSnapshot = null;
      draw();
    } on Object {
      // Declining either Android prompt is an opt-out. Opening Daily again
      // must not trigger a new prompt or block the rest of the report.
    }
  }

  Widget placeReport(String day) => FutureBuilder<Json>(
    key: ValueKey((owner, _placesAllowed)),
    future: _placesAllowed ? (_placesSnapshot ??= native('places')) : null,
    builder: (ctx, snapshot) {
      final history = snapshot.data;
      final issue = history == null
          ? null
          : history['services'] == false
          ? 'Turn on phone location services'
          : history['granted'] == false
          ? 'Allow location access'
          : history['notifications'] == false
          ? 'Enable the location notification'
          : history['running'] != true
          ? 'Resume location recording'
          : history['routeOn'] != true
          ? 'Reconnect private sync'
          : null;
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (issue != null)
            ListTile(
              title: Text(issue),
              leading: const Icon(Icons.location_off_outlined),
              onTap: () => run(localPlaces),
            ),
          _Journey(
            room: room,
            owner: owner,
            revision: _routeRevision,
            history: history,
          ),
        ],
      );
    },
  );
  Future<void> manageVisits() async {
    final records = items
        .where((x) => x['owned'] == true && x['kind'] == 'place')
        .toList();
    await privateSheet(
      context,
      'Synced visits',
      (redraw) => [
        Text(
          'Remove an entry from your private Daily report. Local history remains on this phone.',
          style: muted,
        ),
        for (final record in records)
          ListTile(
            title: Text(record['data']['title']),
            subtitle: Text(
              _visitTime({
                'from': record['data']['start'],
                'to': record['data']['end'],
              }),
            ),
            trailing: IconButton(
              icon: const Icon(Icons.delete_outline),
              tooltip: 'Remove visit',
              onPressed: () async {
                if (!await confirm(
                  context,
                  'Remove visit?',
                  'Only the synced copy will be removed.',
                )) {
                  return;
                }
                if (!active) {
                  return;
                }
                await run(() async {
                  await write([
                    {
                      'token': requestKey(),
                      'id': record['id'],
                      'version': record['version'],
                      'remove': true,
                    },
                  ]);
                  records.remove(record);
                  redraw();
                });
              },
            ),
          ),
      ],
      null,
    );
  }

  Future<void> localPlaces() async {
    if (!_placesAllowed) return;
    await native('startPlaces');
    if (!active) return;
    await LedgerApi.storage.write(key: 'daily.route/$owner', value: 'yes');
    await ensureTrail(force: true);
    if (!active) return;
    _placesSnapshot = null;
    _routeRevision++;
    draw();
  }
}

class _Journey extends StatefulWidget {
  const _Journey({
    required this.room,
    required this.owner,
    required this.revision,
    required this.history,
  });
  final ModuleSession room;
  final String owner;
  final int revision;
  final Json? history;
  @override
  State<_Journey> createState() => _JourneyState();
}

double _longitudeDiff(double from, double to) => (to - from + 540) % 360 - 180;
double _travelDistance(Json a, Json b) {
  const rad = math.pi / 180;
  final lat = (number(b['lat']) - number(a['lat'])) * rad / 2;
  final lon = _longitudeDiff(number(a['lon']), number(b['lon'])) * rad / 2;
  final d =
      math.sin(lat) * math.sin(lat) +
      math.cos(number(a['lat']) * rad) *
          math.cos(number(b['lat']) * rad) *
          math.sin(lon) *
          math.sin(lon);
  return 12742 * math.asin(math.min(1, math.sqrt(d)));
}

class _JourneyState extends State<_Journey> {
  final repaint = ValueNotifier<int>(0);
  final zoom = TransformationController();
  int index = 0, generation = 0, revision = 0;
  bool heat = false, loading = true, failed = false;
  bool? streets;
  Timer? playback, poll;
  Map<int, Json> remote = {};
  List<Json> points = [], places = [];
  List<int> stops = [];
  Uint8List? avatar;

  String get mapKey => 'daily.streets/${widget.owner}';
  bool get active => mounted && widget.room.active;

  @override
  void initState() {
    super.initState();
    merge();
    unawaited(loadMapPreference());
    unawaited(fetch());
    unawaited(loadAvatar());
    poll = Timer.periodic(const Duration(seconds: 45), (_) {
      if (active &&
          !loading &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(fetch());
      }
    });
  }

  Future<void> loadAvatar() async {
    try {
      final bytes = await widget.room.api.profileAvatar();
      if (active) change(() => avatar = bytes);
    } on Object {
      /* Account without a profile image. */
    }
  }

  @override
  void didUpdateWidget(_Journey oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.history != oldWidget.history) merge();
    if (widget.revision != oldWidget.revision) unawaited(fetch());
  }

  @override
  void dispose() {
    playback?.cancel();
    poll?.cancel();
    repaint.dispose();
    zoom.dispose();
    super.dispose();
  }

  void change(VoidCallback action) {
    if (!active) return;
    setState(action);
    repaint.value++;
  }

  Future<void> loadMapPreference() async {
    try {
      final enabled = await LedgerApi.storage.read(key: mapKey) != 'off';
      change(() => streets = enabled);
    } on Object {
      change(() => streets = false);
    }
  }

  Future<void> toggleMap() async {
    final value = streets != true;
    change(() => streets = value);
    try {
      await LedgerApi.storage.write(key: mapKey, value: value ? 'on' : 'off');
    } on Object {
      if (mounted && active) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Map preference could not be saved.')),
        );
      }
    }
  }

  void merge() {
    final byTime = {
      ...remote,
      for (final p in rows(widget.history?['samples'])) p['at'] as int: p,
    };
    final prior = index < points.length - 1 ? points[index]['at'] : null;
    final ordered = byTime.values.toList()
      ..sort((a, b) => (a['at'] as int).compareTo(b['at']));
    points = [];
    stops = [];
    Json? place;
    int outside = 0;
    for (final p in ordered) {
      final missing =
          points.isNotEmpty && p['at'] - points.last['at'] > 1800000;
      final accuracy = number(p['accuracy']);
      if (missing) place = null;
      if (place != null) {
        final metres = 1000 * _travelDistance(place, p);
        if (metres <= 20 + math.min(35, accuracy)) {
          outside = 0;
        } else if (++outside >= 2 || metres > math.max(100, 3 * accuracy)) {
          place = null;
        }
      }
      if (place == null && accuracy <= 65) {
        place = places.where((x) => _travelDistance(x, p) <= .020).firstOrNull;
        outside = 0;
      }
      if (stops.isEmpty ||
          missing ||
          place?['name'] != points[stops.last]['name'] ||
          (place == null &&
              _travelDistance(points[stops.last], p) * 1000 >=
                  accuracy.clamp(8, 50)) ||
          identical(p, ordered.last)) {
        stops.add(points.length);
      }
      points.add({...p, 'name': place?['name'], 'gap': missing});
    }
    index = math.max(0, points.length - 1);
    if (prior != null) {
      index = stops.where((i) => points[i]['at'] >= prior).firstOrNull ?? index;
    }
  }

  Future<void> fetch() async {
    final request = ++generation;
    int end = 0;
    final loaded = <int, Json>{};
    int nextRevision = 0;
    try {
      do {
        final page = await widget.room.call('journey', {
          'op': 'history',
          'end': end,
          'revision': revision,
        });
        if (!active || generation != request) return;
        if (page['unchanged'] == true) {
          change(() {
            failed = false;
            loading = false;
          });
          return;
        }
        if (end == 0) {
          nextRevision = page['revision'] as int? ?? 0;
          places = rows(page['places']);
        }
        for (final p in rows(page['points'])) {
          loaded[p['at'] as int] = p;
        }
        final next = page['next'] as int? ?? 0;
        if (next < 0 || end > 0 && next >= end) {
          throw const ApiFailure('Invalid route history cursor');
        }
        // Show the latest month right away, then merge older pages once.
        if ((end == 0 && remote.isEmpty) || next == 0) {
          change(() {
            failed = false;
            if (next == 0) revision = nextRevision;
            remote = loaded;
            loading = next != 0;
            merge();
          });
        }
        end = next;
      } while (end != 0);
    } on Object {
      if (!active || generation != request) return;
      change(() {
        failed = true;
        loading = false;
        if (remote.isEmpty) remote = loaded;
        merge();
      });
    }
  }

  Future<void> edit(Json p, {bool remove = false}) async {
    pause();
    String name = p['name'] ?? '';
    if (remove) {
      if (!await confirm(context, 'Remove $name?', 'The route stays intact.')) {
        return;
      }
    } else {
      final label = await showDialog<String>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('Name this place'),
          content: TextFormField(
            initialValue: name,
            autofocus: true,
            maxLength: 48,
            decoration: const InputDecoration(
              labelText: 'Place name',
              helperText: '20 m radius',
            ),
            onChanged: (v) => name = v,
            onFieldSubmitted: (v) => Navigator.pop(ctx, v),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, name),
              child: const Text('Save'),
            ),
          ],
        ),
      );
      if (label == null || label.trim().isEmpty) return;
      name = label.trim();
    }
    if (!active) return;
    try {
      final result = await widget.room.call('journey', {
        'op': remove ? 'remove-place' : 'save-place',
        'place': {'name': name, 'lat': p['lat'], 'lon': p['lon']},
      });
      if (active) {
        change(() {
          places = rows(result['places']);
          merge();
        });
      }
    } on Object {
      if (active) change(() => failed = true);
    }
  }

  void pause() {
    playback?.cancel();
    playback = null;
    if (active) change(() {});
  }

  void play() {
    if (playback != null) {
      pause();
      return;
    }
    if (stops.length < 2) return;
    if (index == stops.last) index = stops.first;
    playback = Timer.periodic(const Duration(milliseconds: 650), (_) {
      if (!active || stops.isEmpty || index >= stops.last) {
        pause();
        return;
      }
      change(() => index = stops[stops.indexOf(index) + 1]);
    });
    change(() {});
  }

  Future<void> expand() async {
    zoom.value = Matrix4.identity();
    await showDialog<void>(
      context: context,
      useSafeArea: false,
      builder: (ctx) => Dialog.fullscreen(
        child: SafeArea(
          child: ListenableBuilder(
            listenable: repaint,
            builder: (ctx, _) => !active
                ? const SizedBox.shrink()
                : Column(
                    children: [
                      header(ctx, true),
                      Expanded(child: mapView(true)),
                      if (points.isNotEmpty) slider(),
                    ],
                  ),
          ),
        ),
      ),
    );
  }

  Widget header(BuildContext ctx, bool fullscreen) => Row(
    children: [
      if (fullscreen)
        IconButton(
          tooltip: 'Close',
          onPressed: () => Navigator.pop(ctx),
          icon: const Icon(Icons.close),
        ),
      Expanded(child: Text('Places', style: heading)),
      IconButton(
        tooltip: 'Heatmap',
        isSelected: heat,
        icon: const Icon(Icons.local_fire_department_outlined),
        onPressed: () => change(() => heat = !heat),
      ),
      IconButton(
        tooltip: 'Streets',
        isSelected: streets == true,
        icon: const Icon(Icons.layers_outlined),
        onPressed: toggleMap,
      ),
      if (!fullscreen)
        IconButton(
          tooltip: 'Fullscreen',
          icon: const Icon(Icons.fullscreen),
          onPressed: expand,
        ),
      if (fullscreen)
        IconButton(
          tooltip: 'Fit route',
          onPressed: () => zoom.value = Matrix4.identity(),
          icon: const Icon(Icons.fit_screen),
        ),
    ],
  );

  Widget slider() => Row(
    children: [
      IconButton(
        tooltip: playback == null ? 'Play movement' : 'Pause',
        onPressed: stops.length > 1 ? play : null,
        icon: Icon(playback == null ? Icons.play_arrow : Icons.pause),
      ),
      Expanded(
        child: Slider(
          min: 0,
          max: math.max(1, stops.length - 1).toDouble(),
          value: math.max(0, stops.indexOf(index)).toDouble(),
          semanticFormatterCallback: (v) => _mindDate(
            points[stops[v.round().clamp(0, stops.length - 1)]]['at'],
          ),
          onChanged: stops.length < 2
              ? null
              : (v) {
                  pause();
                  change(() => index = stops[v.round()]);
                },
        ),
      ),
      IconButton(
        tooltip: 'Name place',
        onPressed: () => edit(points[index]),
        icon: const Icon(Icons.add_location_alt_outlined),
      ),
    ],
  );

  Widget mapView(bool fullscreen) {
    final drawing = _TrailMap(
      points: points,
      index: index,
      heat: heat,
      streets: streets == true,
      avatar: avatar,
      onName: (p) => edit(p),
    );
    return Stack(
      fit: StackFit.expand,
      children: [
        if (fullscreen)
          InteractiveViewer(
            transformationController: zoom,
            maxScale: 24,
            child: drawing,
          )
        else
          drawing,
        if (loading)
          const Align(
            alignment: Alignment.topCenter,
            child: LinearProgressIndicator(minHeight: 3),
          ),
        if (failed || (!loading && points.isEmpty))
          Center(
            child: Card(
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Text(
                  failed
                      ? 'Sync interrupted. Retrying soon.'
                      : 'No route yet. Check location access on your phone.',
                ),
              ),
            ),
          ),
        if (streets == true)
          Align(
            alignment: Alignment.bottomRight,
            child: TextButton(
              style: TextButton.styleFrom(
                backgroundColor: Colors.black87,
                foregroundColor: Colors.white,
                textStyle: const TextStyle(fontSize: 12),
              ),
              onPressed: () => links.launchUrl(
                Uri.parse('https://www.openstreetmap.org/copyright'),
                mode: links.LaunchMode.externalApplication,
              ),
              child: const Text('© OpenStreetMap contributors'),
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(horizontal: 12),
    child: Column(
      children: [
        header(context, false),
        ClipRRect(
          borderRadius: BorderRadius.circular(20),
          child: SizedBox(
            height: math.max(285.0, MediaQuery.sizeOf(context).height - 325),
            child: mapView(false),
          ),
        ),
        if (points.isNotEmpty) slider(),
        if (places.isNotEmpty)
          ExpansionTile(
            title: const Text('Saved places'),
            children: [
              for (final p in places)
                ListTile(
                  title: Text(p['name']),
                  trailing: IconButton(
                    tooltip: 'Remove',
                    icon: const Icon(Icons.delete_outline),
                    onPressed: () => edit(p, remove: true),
                  ),
                ),
            ],
          ),
      ],
    ),
  );
}

class _TrailMap extends StatefulWidget {
  const _TrailMap({
    required this.points,
    required this.index,
    required this.heat,
    required this.streets,
    this.avatar,
    this.onName,
  });
  final List<Json> points;
  final int index;
  final bool heat, streets;
  final Uint8List? avatar;
  final ValueChanged<Json>? onName;
  @override
  State<_TrailMap> createState() => _TrailMapState();
}

class _TrailMapState extends State<_TrailMap> {
  _TrailProjection? projection;

  @override
  void didUpdateWidget(_TrailMap oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.points != widget.points) projection = null;
  }

  @override
  Widget build(BuildContext context) => RepaintBoundary(
    child: ColoredBox(
      color: const Color(0xff13242f),
      child: LayoutBuilder(
        builder: (context, bounds) {
          if (projection?.size != bounds.biggest) {
            projection = _TrailProjection(widget.points, bounds.biggest);
          }
          final frame = projection!;
          final p = widget.points.isEmpty ? null : widget.points[widget.index];
          final center = p == null ? Offset.zero : frame.pixels[widget.index];
          void label(Offset tap) {
            final scale = (256 << frame.z).toDouble();
            final n = math.pi * (1 - 2 * (tap.dy - frame.oy) / scale);
            final lat =
                math.atan((math.exp(n) - math.exp(-n)) / 2) * 180 / math.pi;
            widget.onName?.call({
              'lat': lat,
              'lon': ((tap.dx - frame.ox) * 360 / scale) % 360 - 180,
            });
          }

          return Stack(
            fit: StackFit.expand,
            children: [
              if (widget.streets)
                for (final t in frame.tiles())
                  Positioned(
                    key: ValueKey((t.url, t.x)),
                    left: t.x,
                    top: t.y,
                    width: 256,
                    height: 256,
                    child: _StreetTile(t.url),
                  ),
              CustomPaint(
                painter: _TrailPainter(
                  widget.points,
                  widget.onName == null
                      ? widget.index
                      : widget.points.length - 1,
                  widget.heat,
                  frame,
                  widget.streets,
                ),
              ),
              if (widget.onName != null)
                GestureDetector(
                  behavior: HitTestBehavior.translucent,
                  onTapUp: (d) => label(d.localPosition),
                  onLongPressStart: (d) => label(d.localPosition),
                ),
              if (widget.onName != null && p != null)
                AnimatedPositioned(
                  duration:
                      p['gap'] == true ||
                          MediaQuery.disableAnimationsOf(context)
                      ? Duration.zero
                      : const Duration(milliseconds: 220),
                  left: center.dx - 21,
                  top: center.dy - 21,
                  width: 42,
                  height: 42,
                  child: IgnorePointer(
                    child: CircleAvatar(
                      backgroundColor: Colors.white,
                      radius: 21,
                      child: CircleAvatar(
                        radius: 19,
                        backgroundImage: widget.avatar == null
                            ? null
                            : MemoryImage(widget.avatar!),
                        child: widget.avatar == null
                            ? const Icon(Icons.person)
                            : null,
                      ),
                    ),
                  ),
                ),
              if (widget.onName != null && p != null)
                AnimatedPositioned(
                  duration:
                      p['gap'] == true ||
                          MediaQuery.disableAnimationsOf(context)
                      ? Duration.zero
                      : const Duration(milliseconds: 220),
                  left: (center.dx - 95).clamp(
                    0.0,
                    math.max(0.0, frame.size.width - 190),
                  ),
                  top: center.dy + 24,
                  width: 190,
                  child: IgnorePointer(
                    child: Center(
                      child: Container(
                        decoration: BoxDecoration(
                          color: const Color(0xf0102337),
                          borderRadius: BorderRadius.circular(12),
                        ),
                        padding: const EdgeInsets.symmetric(
                          vertical: 4,
                          horizontal: 7,
                        ),
                        child: Text(
                          "${p['gap'] == true ? 'Gap · ' : ''}${p['name'] == null ? '' : '${p['name']} · '}${DateFormat.MMMd().add_Hm().format(_dyDate(p['at']))}",
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            color: Colors.white,
                            fontSize: 12,
                          ),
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
  );
}

class _StreetTile extends StatefulWidget {
  const _StreetTile(this.url);
  final String url;
  @override
  State<_StreetTile> createState() => _StreetTileState();
}

class _StreetTileState extends State<_StreetTile> {
  static final pending = <String, Future<Uint8List>>{};
  late final Future<Uint8List> bytes = load();
  Future<Uint8List> load() async {
    // Avoid requesting a tile for every day passed while dragging the slider.
    await Future<void>.delayed(const Duration(milliseconds: 180));
    if (!mounted) return Uint8List(0);
    final url = widget.url;
    return pending.putIfAbsent(
      url,
      () => readTile(url).whenComplete(() {
        pending.remove(url);
      }),
    );
  }

  static Future<Uint8List> readTile(String url) async {
    final dir = await paths.getApplicationCacheDirectory();
    final path = File(
      '${dir.path}/map-${sha256.convert(utf8.encode(url))}.png',
    );
    if (await path.exists() &&
        DateTime.now().difference(await path.lastModified()).inDays < 7) {
      return path.readAsBytes();
    }
    final res = await pc_http
        .get(
          Uri.parse(url),
          headers: {
            'User-Agent': 'LifeOS/2.8.0 (Daily map)',
          },
        )
        .timeout(const Duration(seconds: 15));
    if (res.statusCode != 200 || res.bodyBytes.length > 1000000) {
      throw const ApiFailure('Map unavailable');
    }
    await path.writeAsBytes(res.bodyBytes);
    return res.bodyBytes;
  }

  @override
  Widget build(BuildContext context) => FutureBuilder<Uint8List>(
    future: bytes,
    builder: (context, snapshot) => snapshot.hasData
        ? Opacity(
            opacity: .6,
            child: Image.memory(
              snapshot.data!,
              fit: BoxFit.cover,
              errorBuilder: (_, _, _) => const SizedBox.shrink(),
            ),
          )
        : snapshot.hasError
        ? const Center(
            child: Icon(
              Icons.cloud_off_outlined,
              color: Colors.white54,
              semanticLabel: 'Street tile unavailable',
            ),
          )
        : const SizedBox.shrink(),
  );
}

class _TrailProjection {
  late final int z;
  late final double ox, oy;
  late final List<Offset> pixels;
  final Size size;
  _TrailProjection(List<Json> points, this.size) {
    if (points.isEmpty) {
      z = size.shortestSide >= 500 ? 2 : 1;
      final half = (128 << z).toDouble();
      ox = size.width / 2 - half;
      oy = size.height / 2 - half;
      pixels = const [];
      return;
    }
    final lon = number(points.first['lon']);
    Offset project(Json p) {
      final y = math.tan(
        number(p['lat']).clamp(-85.051, 85.051) * math.pi / 180,
      );
      return Offset(
        (180 + lon + _longitudeDiff(lon, number(p['lon']))) / 360,
        (1 - math.log(y + math.sqrt(1 + y * y)) / math.pi) / 2,
      );
    }

    final pos = points.map(project).toList();
    final xs = pos.map((o) => o.dx), ys = pos.map((o) => o.dy);
    final x0 = xs.reduce(math.min),
        x1 = xs.reduce(math.max),
        y0 = ys.reduce(math.min),
        y1 = ys.reduce(math.max);
    final fit = math.min(
      (size.width - 66) / math.max(1e-7, x1 - x0),
      (size.height - 168) / math.max(1e-7, y1 - y0),
    );
    z = (math.log(math.max(1, fit / 256)) / math.ln2)
        .floor()
        .clamp(0, 16)
        .toInt();
    final scale = (256 << z).toDouble();
    ox = size.width / 2 - (x0 + x1) / 2 * scale;
    oy = size.height / 2 - (y0 + y1) / 2 * scale;
    pixels = pos.map((p) => p * scale + Offset(ox, oy)).toList();
  }
  Iterable<({double x, double y, String url})> tiles() sync* {
    final n = 1 << z;
    for (int x = (-ox / 256).floor(); x * 256 + ox < size.width; x++) {
      for (
        int y = math.max(0, (-oy / 256).floor());
        y * 256 + oy < size.height && y < n;
        y++
      ) {
        yield (
          x: x * 256 + ox,
          y: y * 256 + oy,
          url: 'https://tile.openstreetmap.org/$z/${x % n}/$y.png',
        );
      }
    }
  }
}

Color _routeColor(DateTime day) {
  final serial =
      DateTime.utc(day.year, day.month, day.day).millisecondsSinceEpoch ~/
      Duration.millisecondsPerDay;
  return HSLColor.fromAHSL(1, (serial * 137.508) % 360, .92, .61).toColor();
}

class _TrailPainter extends CustomPainter {
  const _TrailPainter(this.points, this.index, this.heat, this.frame, this.map);
  final _TrailProjection frame;
  final bool map;
  final List<Json> points;
  final int index;
  final bool heat;
  @override
  void paint(Canvas canvas, Size size) {
    final line = Paint()..color = const Color(0xff314551);
    if (!map) {
      for (double x = 0; x < size.width; x += 28) {
        canvas.drawLine(Offset(x, 0), Offset(x, size.height), line);
      }
      for (double y = 0; y < size.height; y += 28) {
        canvas.drawLine(Offset(0, y), Offset(size.width, y), line);
      }
    }
    if (points.isEmpty) return;
    final pixels = frame.pixels;
    if (heat) {
      line.color = const Color(0x38ff916e);
      for (int i = 0; i <= index; i++) {
        canvas.drawCircle(pixels[i], 12, line);
      }
    } else {
      final outline = Paint()
        ..color = const Color(0xb8001420)
        ..strokeWidth = 5
        ..strokeJoin = StrokeJoin.round
        ..strokeCap = StrokeCap.round
        ..style = PaintingStyle.stroke;
      line
        ..strokeWidth = 3
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round
        ..style = PaintingStyle.stroke;
      final marker = Paint();
      int start = 0;
      while (start <= index) {
        final day = _dyDate(points[start]['at']);
        final midnight = _dyDay(day, 1).millisecondsSinceEpoch;
        final path = Path()..moveTo(pixels[start].dx, pixels[start].dy);
        line.color = marker.color = _routeColor(day);
        int end = start + 1;
        while (end <= index &&
            points[end]['at'] < midnight &&
            points[end]['at'] - points[end - 1]['at'] <= 1800000) {
          path.lineTo(pixels[end].dx, pixels[end].dy);
          end++;
        }
        if (end > start + 1) {
          canvas.drawPath(path, outline);
          canvas.drawPath(path, line);
        }
        // Keep isolated readings and stationary segments visible too.
        canvas.drawCircle(pixels[start], 3.5, marker);
        start = end;
      }
    }
    line.style = PaintingStyle.fill;
    canvas.drawCircle(pixels[index], 12, line..color = const Color(0x4d83dffe));
    canvas.drawCircle(pixels[index], 6, line..color = Colors.white);
    canvas.drawCircle(
      pixels[index],
      4,
      line..color = _routeColor(_dyDate(points[index]['at'])),
    );
  }

  @override
  bool shouldRepaint(_TrailPainter old) =>
      old.points != points ||
      old.index != index ||
      old.heat != heat ||
      old.map != map ||
      old.frame.size != frame.size;
}
