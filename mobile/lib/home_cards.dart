part of 'main.dart';

class _HomeCards extends StatefulWidget {
  const _HomeCards(this.api, this.open, {super.key});
  final LedgerApi api;
  final void Function(String) open;
  @override
  State<_HomeCards> createState() => _HomeCardState();
}

class _HomeCardState extends State<_HomeCards> with WidgetsBindingObserver {
  static final cache =
      Expando<({int revision, DateTime at, Json list, List<Json> data})>();
  bool retry = false;
  bool foreground = false;
  int? shownRevision;
  List<Json>? additions;
  void display(Json list, List<Json> data) {
    shownRevision = widget.api.sessionRevision;
    order = (list['widgets'] as List)
        .whereType<String>()
        .where(names.containsKey)
        .toList();
    momentsAvailable = list['momentsAvailable'] == true;
    highlights = rows(list['context'] ?? []);
    offers = rows(list['items'] ?? [])
        .where((x) => _appLabels.containsKey(x['app']))
        .toList();
    daily = data[0];
    health = data[1];
    docs = rows(data[2]['hits'] ?? []).where(visibleStudyItem).toList();
    events = rows(data[3]['items'] ?? []);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final show = TickerMode.valuesOf(context).enabled;
    if (show && !foreground) {
      unawaited(load());
    }
    foreground = show;
  }

  static const names = {
    'moments': 'Moments',
    'context': 'My day',
    'continue': 'Continue here',
    'focus': 'Focus',
    'workout': 'Workout',
    'schedule': 'Today',
    'documents': 'Recent documents',
    'reviews': 'Study reminders',
    'transfers': 'Transfers',
  };
  List<String>? order;
  final strip = ScrollController();
  bool momentsAvailable = false;
  List<Json> offers = [], docs = [], events = [];
  Json daily = {}, health = {};
  List<Json> highlights = [];
  final hidden = <String>{};
  int serial = 0;
  Timer? refreshTimer;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    final entry = cache[widget.api];
    if (entry != null &&
        entry.revision == widget.api.sessionRevision &&
        !widget.api.obscured.value &&
        DateTime.now().difference(entry.at).inSeconds < 60) {
      display(entry.list, entry.data);
    }
    refreshTimer = Timer.periodic(const Duration(minutes: 1), (_) {
      if (foreground &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(load());
      }
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (foreground && state == AppLifecycleState.resumed) {
      unawaited(load());
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    lightTimeout?.cancel();
    strip.dispose();
    refreshTimer?.cancel();
    super.dispose();
  }

  Timer? lightTimeout;
  Future<void> load() async {
    final api = widget.api, rev = ++serial, token = widget.api.token;
    final epoch = api.sessionRevision;
    if (api.obscured.value || token.isEmpty) {
      return;
    }
    bool allowed() =>
        mounted &&
        rev == serial &&
        token == api.token &&
        epoch == api.sessionRevision &&
        !api.obscured.value;
    bool interrupted = false;
    Future<Json> safe(String route, Json args) async {
      try {
        return await api.post('v1/$route', args);
      } on ApiFailure catch (e) {
        interrupted = interrupted || e.network || e.code >= 500;
        return {};
      } catch (_) {
        return {};
      }
    }

    final env = _phonePreset(api);
    final v = await safe('handoff', {
      'op': 'list',
      if (env != null) 'widgets': env['widgets'],
    });
    if (!allowed()) {
      return;
    }
    if (v['widgets'] is! List) {
      setState(() {
        retry = true;
        if (!interrupted || shownRevision != epoch) {
          order = null;
          cache[api] = null;
        }
      });
      return;
    }
    final layout = (v['widgets'] as List)
        .whereType<String>()
        .where(names.containsKey)
        .toList();
    final zone = {'zone': api.preferences.value['timeZone'] ?? 'UTC'};
    final res = await Future.wait<Json>([
      if (layout.contains('focus') || layout.contains('schedule'))
        safe('daily/continuation', zone)
      else
        Future.value({}),
      if (layout.contains('workout'))
        safe('health/continuation', zone)
      else
        Future.value({}),
      if (layout.contains('documents'))
        safe('library-desk', {'scope': 'academy', 'mode': 'recent'})
      else
        Future.value({}),
      if (layout.contains('reviews'))
        safe('inbox', {'action': 'list', 'compact': true})
      else
        Future.value({}),
    ]);
    if (!allowed()) {
      return;
    }
    setState(() {
      final previous = offers;
      final offStart = strip.hasClients && strip.offset > 1;
      display(v, res);
      retry = interrupted;
      cache[api] = (revision: epoch, at: DateTime.now(), list: v, data: res);
      String id(Json x) => jsonEncode([x['app'], x['kind'], x['id']]);
      final latest = {for (final row in offers) id(row): row};
      // Only defer additions. Lost access and deletions take effect now.
      additions = null;
      if (offStart &&
          previous.isNotEmpty &&
          previous.every((x) => latest.containsKey(id(x))) &&
          offers.length > previous.length) {
        additions = offers;
        offers = [for (final x in previous) latest[id(x)]!];
      }
      final Json lights = v['lights'] ?? <String, dynamic>{};
      api.iconLights.value = lights;
      lightTimeout?.cancel();
      if (lights.isNotEmpty) {
        lightTimeout = Timer(const Duration(seconds: 95), () {
          if (identical(api.iconLights.value, lights)) {
            api.iconLights.value = {};
          }
        });
      }
    });
  }

  Future<void> resumeItem(Json x) async {
    final String app = x['app'], id = x['id'];
    final Json data = x['data'] ?? {};
    if (app == 'music' &&
        (!await confirm(
              context,
              'Continue here?',
              'Playback on your other device will pause.',
              proceed: 'Continue',
            ) ||
            !mounted)) {
      return;
    }
    if (app == 'finance' || app == 'toolbox') {
      widget.api.libraryJump = {
        'app': app,
        'id': id,
        'kind': data['kind'],
        'archive': jsonEncode(data),
      };
    } else if (['learning', 'hobbies', 'projects'].contains(app)) {
      widget.api.libraryJump = {
        'app': app,
        'kind': data['kind'] ?? 'cursor',
        'id': id,
        'title': '',
        'archive': data['archive'],
        'anchor': data['anchor'],
        'position': data['cursor'],
      };
    } else if (app == 'markets') {
      widget.api.visitNotice({...data, 'app': app, 'instrument': id});
    } else {
      widget.api.visitNotice({'app': app, 'event': 'resume', 'target': id});
    }
    widget.open(app);
  }

  Future<void> customize() async {
    final next = order!.toList();
    final preset = _phonePresetName(widget.api);
    final session = widget.api.token;
    final go = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, rebuild) => AlertDialog(
          title: Text(preset.isEmpty ? 'Customize Home' : '$preset widgets'),
          content: SizedBox(
            width: 420,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (final id in [
                    ...next,
                    ...names.keys.where((id) => !next.contains(id)),
                  ])
                    Row(
                      children: [
                        Checkbox(
                          value: next.contains(id),
                          onChanged: (v) => rebuild(() {
                            if (v == true) {
                              next.add(id);
                            } else {
                              next.remove(id);
                            }
                          }),
                        ),
                        Expanded(child: Text(names[id]!)),
                        if (next.contains(id))
                          for (final d in [-1, 1])
                            IconButton(
                              tooltip: d < 0 ? 'Move up' : 'Move down',
                              icon: Icon(
                                d < 0
                                    ? Icons.arrow_upward
                                    : Icons.arrow_downward,
                              ),
                              onPressed:
                                  next.indexOf(id) + d < 0 ||
                                      next.indexOf(id) + d >= next.length
                                  ? null
                                  : () => rebuild(() {
                                      final i = next.indexOf(id);
                                      next.removeAt(i);
                                      next.insert(i + d, id);
                                    }),
                            ),
                      ],
                    ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Save layout'),
            ),
          ],
        ),
      ),
    );
    if (go != true ||
        !mounted ||
        session != widget.api.token ||
        preset != _phonePresetName(widget.api)) {
      return;
    }
    try {
      final env = _phonePreset(widget.api);
      if (env != null) {
        await widget.api.savePhoneEnvironment({
          ...widget.api.phoneEnvironments,
          preset: {...env, 'widgets': next},
        });
      } else {
        await widget.api.post('v1/handoff', {'op': 'layout', 'widgets': next});
      }
      if (mounted) {
        await load();
      }
    } catch (_) {
      if (mounted) {
        notice(
          context,
          'Layout was not saved. Check your connection and retry.',
        );
      }
    }
  }

  String clock(int ms) =>
      TimeOfDay.fromDateTime(DateTime.fromMillisecondsSinceEpoch(ms))
          .format(context);
  @override
  Widget build(BuildContext context) {
    if (order == null) {
      return SizedBox(
        height: 80,
        child: retry
            ? Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  onPressed: load,
                  icon: const Icon(Icons.refresh),
                  label: const Text('Refresh activity'),
                ),
              )
            : null,
      );
    }
    if (shownRevision != widget.api.sessionRevision ||
        widget.api.obscured.value) {
      return const SizedBox.shrink();
    }
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = (constraints.maxWidth - 62).clamp(232.0, 318.0);
        final cards = <Widget>[];
        void add(
          String app,
          String title,
          String detail,
          VoidCallback open, [
          String? key,
        ]) {
          if (key != null && hidden.contains(key)) {
            return;
          }
          cards.add(
            SizedBox(
              width: width,
              child: Card(
                margin: EdgeInsets.zero,
                color: title == 'Moments' && app == 'daily'
                    ? const Color(0xff164044)
                    : null,
                clipBehavior: Clip.antiAlias,
                child: Ink(
                  decoration: title == 'Moments' && app == 'daily'
                      ? const BoxDecoration(
                          gradient: LinearGradient(
                            colors: [Color(0xff17534f), Color(0xff182b43)],
                          ),
                        )
                      : null,
                  child: ListTile(
                    textColor: title == 'Moments' && app == 'daily'
                        ? Colors.white
                        : null,
                    iconColor: title == 'Moments' && app == 'daily'
                        ? const Color(0xff93f0d4)
                        : null,
                    leading: title == 'Moments' && app == 'daily'
                        ? const Icon(
                            Icons.auto_awesome_motion_rounded,
                            color: Color(0xff93f0d4),
                            size: 31,
                          )
                        : appIcon(app, size: 33),
                    title: Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    subtitle: Text(
                      detail,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    onTap: open,
                    trailing: key == null
                        ? const Icon(Icons.chevron_right)
                        : IconButton(
                            tooltip: 'Dismiss',
                            icon: const Icon(Icons.close, size: 17),
                            onPressed: () => setState(() => hidden.add(key)),
                          ),
                  ),
                ),
              ),
            ),
          );
        }

        for (final k in order!) {
          if (k == 'moments' && momentsAvailable) {
            add('daily', 'Moments', 'Explore your timeline', () {
              widget.api.libraryJump = {
                'app': 'daily',
                'kind': 'moments',
                'id': 'today',
                'title': 'Moments',
              };
              widget.open('daily');
            });
          } else if (k == 'context') {
            for (final x in highlights) {
              add(
                x['app'],
                x['title'],
                x['detail'],
                () => widget.open(x['app']),
                x['key'],
              );
            }
          } else if (k == 'continue') {
            for (final x in offers) {
              final app = x['app'];
              if (!_appLabels.containsKey(app) ||
                  const {
                    'markets',
                    'forecasts',
                    'research',
                    'settings',
                  }.contains(app)) {
                continue;
              }
              final data = x['data'] ?? {};
              add(
                app,
                'Continue · ${_appLabels[app]}',
                [
                  x['device'],
                  data['progress'] ?? data['kind'],
                ].whereType<String>().join(' · '),
                () => resumeItem(x),
                '$app-${x['changed']}',
              );
            }
          } else if (k == 'focus' && daily['focus'] != null) {
            final f = daily['focus'];
            add(
              'daily',
              f['label'] ?? 'Focus',
              [
                f['device'],
                f['phase'],
                if ((f['end'] ?? 0) > 0) clock(f['end']),
              ].whereType<String>().join(' · '),
              () => widget.open('daily/focus'),
            );
          } else if (k == 'workout' && health['workout'] != null) {
            final w = health['workout'];
            add(
              'health',
              w['exercise'] ?? w['name'] ?? 'Workout',
              '${w['device']} · ${w['sets']} sets${(w['rest'] ?? 0) > DateTime.now().millisecondsSinceEpoch ? ' · Rest until ${clock(w['rest'])}' : ''}',
              () => widget.open('health/workout'),
            );
          } else if (k == 'schedule') {
            for (final t in rows(daily['today'] ?? []).take(4)) {
              add(
                'daily',
                t['title'],
                'Today · ${clock(t['start'])} – ${clock(t['end'])}',
                () => widget.open('daily'),
              );
            }
          } else if (k == 'documents') {
            for (final x in docs.take(3)) {
              add('learning', x['title'], 'Academy · ${x['kind']}', () {
                widget.api.libraryJump = x;
                widget.open(x['app']);
              });
            }
          } else if (k == 'reviews') {
            for (final n in events.where(
              (n) => n['seen'] != true && n['event'] == 'study-reminder',
            )) {
              add('learning', 'Time to study', 'Open Academy', () {
                widget.api.visitNotice(n);
                widget.open(n['app']);
              });
            }
          } else if (k == 'transfers') {
            final t = widget.api.transfers;
            cards.add(
              ActionChip(
                avatar: const Icon(Icons.swap_vert),
                label: Text(
                  'Transfers · ${t.all.where(t.active).length} active',
                ),
                onPressed: () =>
                    _showTransfers(context, widget.api, _header(context)),
              ),
            );
          }
        }
        Widget move(int step) => IconButton(
          tooltip: step < 0 ? 'Previous widgets' : 'Next widgets',
          icon: Icon(step < 0 ? Icons.chevron_left : Icons.chevron_right),
          onPressed: () {
            if (!strip.hasClients) {
              return;
            }
            final pos = strip.position;
            final target = (pos.pixels + (width + 12) * step)
                .clamp(0.0, pos.maxScrollExtent)
                .toDouble();
            if (MediaQuery.disableAnimationsOf(context)) {
              strip.jumpTo(target);
            } else {
              strip.animateTo(
                target,
                duration: const Duration(milliseconds: 240),
                curve: Curves.easeOutCubic,
              );
            }
          },
        );
        final box = constraints;
        final arrows =
            windowsClient &&
            box.maxWidth >= 560 &&
            cards.length * 330 > box.maxWidth - 60;
        return Padding(
          padding: const EdgeInsets.only(bottom: 16),
          child: Row(
            children: [
              Expanded(
                child: SingleChildScrollView(
                  controller: strip,
                  scrollDirection: Axis.horizontal,
                  child: Row(spacing: 12, children: cards),
                ),
              ),
              if (arrows) ...[move(-1), move(1)],
              if (additions != null)
                IconButton(
                  tooltip: 'New items',
                  icon: const Icon(Icons.new_releases_outlined),
                  onPressed: () {
                    setState(() {
                      offers = additions!;
                      additions = null;
                    });
                    if (strip.hasClients) {
                      strip.jumpTo(0);
                    }
                  },
                ),
              if (retry)
                IconButton(
                  tooltip: 'Retry activity',
                  onPressed: load,
                  icon: const Icon(Icons.refresh),
                ),
              const SizedBox(width: 8),
              IconButton(
                tooltip: 'Customize Home',
                icon: const Icon(Icons.tune_rounded),
                onPressed: customize,
              ),
            ],
          ),
        );
      },
    );
  }
}
