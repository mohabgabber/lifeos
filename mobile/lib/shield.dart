part of 'main.dart';

const _shieldChannel = MethodChannel('lifeos/shield');

/// Rolling week grouped by local calendar day. Sum per-device active
/// intervals rather than assuming the whole hour was spent connected.
(List<DateTime>, List<List<int>>) shieldWeek(
  DateTime now,
  List<dynamic> series,
) {
  final days = List.generate(
    7,
    (i) => DateTime(now.year, now.month, now.day - 6 + i),
  );
  final values = List.generate(7, (_) => List.filled(10, 0));
  for (final v in series) {
    final d = DateTime.fromMillisecondsSinceEpoch(v[0] * 1000);
    final i = days.indexWhere((x) => DateUtils.isSameDay(x, d));
    if (i < 0) {
      continue;
    }
    for (int k = 1; k <= 9 && k < v.length; k++) {
      values[i][k] += v[k] as int;
    }
    values[i][0] = values[i][1] + values[i][2];
    // Basic and extended lists are counted as disjoint gateway categories.
    if (v.length > 6) {
      values[i][7] += v[6] as int;
    }
  }

  return (days, values);
}

// The two permission domains keep separate grants, PIN gates and expiration
// checks. Mount each only on first visit, inside a single navigation surface.
class _ShieldWorkspace extends StatefulWidget {
  const _ShieldWorkspace(this.host, this.initial);
  final _SessionState host;
  final int initial;

  @override
  State<_ShieldWorkspace> createState() => _ShieldWorkspaceState();
}

class _ShieldWorkspaceState extends State<_ShieldWorkspace> {
  late int page = widget.initial;
  late int? vpnPage = onMesh ? null : page;
  late bool meshVisited = onMesh;
  bool get onMesh => page == 1 || page == 2;
  late final VoidCallback stopNotices;

  @override
  void initState() {
    super.initState();
    stopNotices = widget.host.api.listenNotices('shield', (notice) {
      if (!mounted) {
        return;
      }
      select(switch (notice['event']) {
        'mesh' => 1,
        'mesh/chat' => 2,
        'shield-settings' => 4,
        'shield-overview' ||
        'shield-stale' ||
        'shield-outage' ||
        'shield-summary' ||
        'shield-threats' => 0,
        _ => 3,
      });
    });
  }

  @override
  void dispose() {
    stopNotices();
    super.dispose();
  }

  void select(int next) {
    final host = widget.host;
    if (next == page || !host.access.allowDevice() || host.api.token.isEmpty) {
      return;
    }
    final mesh = next == 1 || next == 2;
    final app = mesh ? 'mesh' : 'shield';
    if (mesh != onMesh && _focusLimits(host.api).blocks(app, _wallClock())) {
      unawaited(host._askFocus(next == 2 ? 'mesh/chat' : app, app));
      return;
    }
    FocusScope.of(context).unfocus();
    setState(() {
      page = next;
      if (mesh) {
        meshVisited = true;
      } else {
        vpnPage = page;
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final host = widget.host;
    Widget module(bool mesh) => PrivateModule(
      api: host.api,
      name: mesh ? 'mesh' : 'shield',
      title: mesh ? 'Mesh' : 'Shield',
      embedded: true,
      exit: host.openLibrary,
      logout: host.logout,
      clear: host.widget.dropRoutes,
      builder: (room) => mesh
          ? _Mesh(room, page, select)
          : _Shield(room, vpnPage!, !onMesh, select),
    );
    return PopScope(
      canPop: false,
      child: workspacePage(
        workspace: 'shield',
        reading: onMesh,
        backgroundColor: bg,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          title: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (windowsClient == false &&
                  MediaQuery.sizeOf(context).width >= 380) ...[
                appIcon('shield', size: 30),
                const SizedBox(width: 10),
              ],
              const Flexible(child: Text('Shield')),
            ],
          ),
          actions: [...appActions(context)],
          bottom: appUpdate(context),
        ),
        bottomNavigationBar: appDock(
          host.openLibrary,
          _shieldNavigation(page, select),
        ),
        body: IndexedStack(
          index: onMesh ? 1 : 0,
          children: [
            TickerMode(
              enabled: !onMesh,
              child: vpnPage == null ? const SizedBox.shrink() : module(false),
            ),
            TickerMode(
              enabled: onMesh,
              child: !meshVisited
                  ? const SizedBox.shrink()
                  : _CaptureGuard(child: module(true)),
            ),
          ],
        ),
      ),
    );
  }
}

class _Shield extends StatefulWidget {
  const _Shield(this.room, this.page, this.visible, this.select);
  final ModuleSession room;
  final int page;
  final bool visible;
  final ValueChanged<int> select;
  @override
  State<_Shield> createState() => _ShieldState();
}

class _ShieldState extends State<_Shield> with WidgetsBindingObserver {
  int get page => widget.page;
  ModuleSession get room => widget.room;
  LedgerApi get api => room.api;
  int mtu = 1380, window = 1;
  int trend = 9;
  DateTime? selectedDay;
  DateTimeRange? custom;
  String filterId = '', excluded = '';
  bool? routeChoice;
  bool get tor => routeChoice ?? (mine?['torTCP'] == true);
  bool get torManaged => mine?['managed'] == true && snapshot?['owner'] != true;
  Json checks = {};
  String mode = 'Full protection', error = '', localKey = '', loadError = '';
  Json? snapshot;
  Json deviceState = {};
  bool busy = false, loading = false, localLan = false;
  Timer? timer;
  String get scope => sha256
      .convert(utf8.encode('${api.origin}/${room.grant["member"]}'))
      .toString();
  List<Json> get peers => rows(snapshot?['devices']);
  Json? get mine => peers.where((p) => p['key'] == localKey).firstOrNull;
  bool get up => deviceState['up'] == true;
  Json get report => snapshot?['report'] ?? {};
  bool get ready =>
      snapshot?['online'] == true &&
      report['Resolver'] == true &&
      report['Filter'] == true;
  String time(dynamic sec) => number(sec) <= 0
      ? 'Unknown'
      : DateFormat('MMM d · HH:mm').format(
          DateTime.fromMillisecondsSinceEpoch(number(sec).toInt() * 1000),
        );
  Future<T?> native<T>(String action, [Json? data]) =>
      _network<T>(scope, action, data);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(load());
    timer = Timer.periodic(const Duration(seconds: 10), (_) {
      if (widget.visible &&
          !busy &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(load());
      }
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (widget.visible && state == AppLifecycleState.resumed && !busy) {
      unawaited(load());
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  int loadEpoch = 0;
  Stopwatch? _connection;
  num _priorReceived = 0;
  bool _verified = true;
  String _attemptMode = 'direct';
  void _recordConnection() {
    final timer = _connection;
    if (timer == null || !up) {
      return;
    }
    final traffic = mine?['traffic'];
    if ((deviceState['rxVerified'] == true ||
            number(deviceState['rx']) > 0 ||
            traffic != null &&
                number(traffic['Received']) > _priorReceived &&
                number(traffic['Handshake']) > 0) &&
        mine?['routeApplied'] != false) {
      _verified = true;
      api.observe('shield', _attemptMode, timer.elapsedMilliseconds);
      _connection = null;
    } else if (timer.isRunning && timer.elapsed.inSeconds >= 30) {
      api.observe(
        'shield',
        _attemptMode,
        timer.elapsedMilliseconds,
        outcome: 'failed',
      );
      timer.stop();
    }
  }

  bool routeChanged = false;
  bool justDisconnected = false;
  bool changingTunnel = false;
  Future<void> load() async {
    if (loading || !mounted || !room.active) {
      return;
    }
    final epoch = ++loadEpoch;
    loading = true;
    try {
      final status = await native<Map>('status');
      if (!mounted || epoch != loadEpoch) {
        return;
      }
      deviceState = Json.from(status ?? {});
      _companion.shield(api, deviceState, room.grant);
      if (!up) {
        checks = {};
      }
      if (deviceState['enrolled'] == true) {
        final key = await native<String>('key') ?? '';
        if (!mounted || epoch != loadEpoch) {
          return;
        }
        localKey = key;
        mode = deviceState['mode'];
        mtu = deviceState['mtu'];
        excluded = deviceState['exclude'];
        localLan = deviceState['lan'] == true;
      }
      final requested = filterId;
      final handover = routeChanged;
      routeChanged = false;
      final data = handover
          ? await _afterTunnelChange(room, {'id': requested})
          : await room.call('status', {'id': requested});
      if (!mounted || epoch != loadEpoch) {
        return;
      }
      if (requested != filterId) {
        data['series'] = [];
        data['events'] = [];
      }
      snapshot = data;
      _recordConnection();
      loadError = '';
      if (filterId.isNotEmpty &&
          !peers.any((p) => p['id'] == filterId && p['mine'] == true)) {
        filterId = '';
        selectedDay = null;
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) {
            unawaited(load());
          }
        });
      }
      if (mounted && deviceState['enrolled'] == true && mine == null) {
        await native('forget');
        deviceState = {};
        localKey = '';
      }
    } catch (e) {
      if (epoch != loadEpoch) {
        return;
      }
      snapshot = null;
      loadError = reason(e);
    } finally {
      if (epoch == loadEpoch) {
        loading = false;
        if (mounted) {
          setState(() {});
        }
      }
    }
  }

  Future<void> inspectDns(Json peer) async {
    Json trace = {};
    String message = '';
    Timer? end;
    bool working = false;
    Future<void> request(String op, VoidCallback draw) async {
      if (working) {
        return;
      }
      working = true;
      message = '';
      draw();
      try {
        final result = await room.call('trace', {
          'id': peer['id'],
          'trace': op,
        });
        end?.cancel();
        final until = DateTime.fromMillisecondsSinceEpoch(
          number(result['until']).toInt() * 1000,
        );
        if (until.isAfter(DateTime.now())) {
          trace = result;
          end = Timer(until.difference(DateTime.now()), () {
            trace = {};
            draw();
          });
        } else {
          trace = {};
        }
      } catch (e) {
        message = reason(e);
      }
      working = false;
      draw();
    }

    try {
      await privateSheet(
        context,
        'Temporary DNS diagnostics',
        (draw) => [
          const Text(
            'Show up to 50 recent domains on this device for five minutes. Kept in memory only.',
          ),
          if (message.isNotEmpty) Text(message),
          if (trace.isEmpty)
            FilledButton(
              onPressed: working ? null : () => request('start', draw),
              child: const Text('Start 5-minute check'),
            )
          else ...[
            Text('Expires ${time(trace["until"])}'),
            Wrap(
              children: [
                TextButton(
                  onPressed: working ? null : () => request('read', draw),
                  child: const Text('Refresh'),
                ),
                TextButton(
                  onPressed: working ? null : () => request('stop', draw),
                  child: const Text('Stop and clear'),
                ),
              ],
            ),
            for (final x in rows(trace['events']).reversed)
              ListTile(
                title: Text(x['Domain']),
                subtitle: Text("${time(x['At'])} · ${x['Result']}"),
              ),
          ],
        ],
        null,
      );
    } finally {
      end?.cancel();
      if (trace.isNotEmpty && room.active) {
        try {
          await room.call('trace', {'id': peer['id'], 'trace': 'stop'});
        } catch (_) {
          /* Automatic expiry */
        }
      }
    }
  }

  Future<void> editRules() async {
    final targets = [
      for (final p in peers)
        if (p['mine'] == true) p,
      if (snapshot?['owner'] == true) {'name': 'Household', 'id': 'household'},
    ];
    if (targets.isEmpty) {
      return;
    }
    String target = mine?['id'] ?? targets.first['id'],
        domain = '',
        decision = '',
        address = '';
    int hours = 0, delay = 0;
    bool allow = false;
    await privateSheet(
      context,
      'Domain policy',
      (draw) => [
        DropdownButton<String>(
          value: target,
          isExpanded: true,
          items: [
            for (final v in targets)
              DropdownMenuItem(
                value: v['id'],
                child: Text(v['name'], overflow: TextOverflow.ellipsis),
              ),
          ],
          onChanged: (v) {
            target = v!;
            decision = '';
            draw();
          },
        ),
        TextFormField(
          decoration: const InputDecoration(labelText: 'Domain and subdomains'),
          autocorrect: false,
          onChanged: (v) {
            domain = v.trim();
            decision = '';
            draw();
          },
        ),
        if (target != 'household')
          TextButton.icon(
            onPressed: domain.isEmpty
                ? null
                : () async {
                    try {
                      final x = (await room.call('lookup', {
                        'id': target,
                        'domain': domain,
                      }))['decision'];
                      decision = [
                        x['Blocked'] == true ? 'Blocked' : 'Allowed',
                        if (x['Match'] != '') x['Match'],
                        ...?x['Categories'] as List?,
                        ...?x['Sources'] as List?,
                      ].join(' · ');
                    } catch (e) {
                      decision = reason(e);
                    }
                    draw();
                  },
            icon: const Icon(Icons.manage_search),
            label: const Text('Check active rule'),
          ),
        if (decision != '') Text(decision),
        SwitchListTile(
          title: Text(allow ? 'Allow' : 'Block'),
          value: allow,
          onChanged: (v) {
            allow = v;
            draw();
          },
        ),
        if (allow)
          TextFormField(
            decoration: const InputDecoration(
              labelText: 'Custom public DNS address · optional',
            ),
            onChanged: (v) => address = v.trim(),
          ),
        TextFormField(
          decoration: const InputDecoration(
            labelText: 'Start after hours · 0 for now',
          ),
          initialValue: '0',
          keyboardType: TextInputType.number,
          onChanged: (v) => delay = int.tryParse(v) ?? -1,
        ),
        TextFormField(
          decoration: const InputDecoration(
            labelText: 'Duration in hours · 0 for permanent',
          ),
          initialValue: '0',
          keyboardType: TextInputType.number,
          onChanged: (v) => hours = int.tryParse(v) ?? -1,
        ),
      ],
      () async {
        await room.call('rule', {
          'id': target,
          'domain': domain,
          'hours': hours,
          'delay': delay,
          'allow': allow,
          'address': allow ? address : '',
        });
      },
    );
    await load();
  }

  Future<void> rename(Json peer) async {
    String name = peer['name'];
    await privateSheet(
      context,
      'Rename device',
      (_) => [
        TextFormField(
          initialValue: name,
          maxLength: 80,
          onChanged: (v) => name = v,
          decoration: const InputDecoration(labelText: 'Device name'),
        ),
      ],
      () async {
        await room.call('rename', {'id': peer['id'], 'name': name});
      },
    );
    await load();
  }

  Future<void> options() async {
    var draft = mode, unit = mtu, apps = excluded, lan = localLan;
    await privateSheet(
      context,
      'Tunnel settings',
      (draw) => [
        DropdownButton<String>(
          value: draft,
          isExpanded: true,
          items: [
            for (final v in ['Full protection', 'DNS only', 'Custom'])
              DropdownMenuItem(value: v, child: Text(v)),
          ],
          onChanged: (v) {
            draft = v!;
            draw();
          },
        ),
        if (draft == 'Custom')
          SwitchListTile.adaptive(
            title: const Text('Allow local IPv4 devices'),
            subtitle: const Text(
              'Reach printers and other devices directly on this network. Use only on trusted networks.',
            ),
            value: lan,
            onChanged: (v) {
              lan = v;
              draw();
            },
          ),
        if (draft == 'Custom')
          TextFormField(
            initialValue: apps,
            decoration: const InputDecoration(
              labelText: 'Excluded Android package IDs',
              hintText: 'com.example.app, org.example.other',
            ),
            autocorrect: false,
            onChanged: (v) => apps = v.trim(),
          ),
        if (draft != 'Full protection')
          const Text(
            'Use full protection with Android’s kill switch. Excluded apps may lose connectivity when blocking is enforced.',
          ),
        Text('MTU · $unit'),
        Slider(
          value: unit.toDouble(),
          min: 1280,
          max: 1420,
          divisions: 14,
          onChanged: (v) {
            unit = v.round();
            draw();
          },
        ),
      ],
      () async {
        if (draft == 'Custom' &&
            ((apps.isEmpty && !lan) ||
                apps.isNotEmpty &&
                    apps
                        .split(',')
                        .any(
                          (v) => !RegExp(
                            r'^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$',
                          ).hasMatch(v.trim()),
                        ))) {
          throw const ApiFailure(
            'Enter valid package names or enable local access.',
          );
        }
        if (mine != null) {
          await native('options', {
            'mode': draft,
            'mtu': unit,
            'exclude': apps,
            'lan': lan,
          });
        }
        mode = draft;
        mtu = unit;
        excluded = apps;
        localLan = draft == 'Custom' && lan;
        if (mounted) {
          setState(() {
            checks = {};
          });
        }
      },
    );
  }

  Widget metrics() {
    final day = DateUtils.dateOnly(DateTime.now());
    final first = window == -1
        ? custom?.start
        : DateTime(
            day.year,
            day.month,
            day.day - (window == 0 ? 1 : window - 1),
          );
    final end = window == -1
        ? custom == null
              ? null
              : DateUtils.addDaysToDate(custom!.end, 1)
        : window == 0
        ? day
        : null;
    final data = (snapshot?['series'] as List? ?? []).where((v) {
      final t = DateTime.fromMillisecondsSinceEpoch(v[0] * 1000);
      return (first == null || !t.isBefore(first)) &&
          (end == null || t.isBefore(end));
    }).toList();
    int total(int i) =>
        data.fold<int>(0, (sum, x) => sum + (i < x.length ? (x[i] as int) : 0));
    final max = data.fold<int>(1, (m, x) => math.max(m, (x[1] + x[2]) as int));
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(child: Text('My activity', style: heading)),
            DropdownButton<int>(
              value: window,
              items: [
                for (final e in {
                  1: 'Today',
                  0: 'Yesterday',
                  7: '7 days',
                  30: '30 days',
                  -1: 'Custom',
                }.entries)
                  DropdownMenuItem(value: e.key, child: Text(e.value)),
              ],
              onChanged: (v) async {
                if (v == -1) {
                  final range = await showDateRangePicker(
                    context: context,
                    firstDate: day.subtract(const Duration(days: 31)),
                    lastDate: day,
                    initialDateRange: custom,
                  );
                  if (range == null || !mounted) {
                    return;
                  }
                  custom = range;
                }
                setState(() => window = v!);
              },
            ),
          ],
        ),
        if (snapshot != null)
          DropdownButton<String>(
            value: filterId,
            isExpanded: true,
            items: [
              const DropdownMenuItem(value: '', child: Text('All my devices')),
              for (final p in peers)
                if (p['mine'] == true)
                  DropdownMenuItem(value: p['id'], child: Text(p['name'])),
            ],
            onChanged: (v) {
              setState(() {
                filterId = v!;
                snapshot?['series'] = [];
                snapshot?['events'] = [];
                selectedDay = null;
                loadEpoch++;
                loading = false;
              });
              unawaited(load());
            },
          ),
        if (data.isEmpty)
          Text(
            snapshot?['days'] == 0
                ? 'History disabled'
                : 'No activity in this window.',
            style: muted,
          )
        else ...[
          Text(
            '↓ ${_fileSize(total(1))}    ↑ ${_fileSize(total(2))}',
            style: heading,
          ),
          if (total(9) > 0)
            Text(
              'Active device samples · ${_fileSize((total(1) + total(2)) ~/ total(9))}/s average · ${_fileSize(data.fold<int>(0, (p, x) => math.max(p, x[10] as int)))}/s peak',
              style: muted,
            ),
          gap(12),
          SizedBox(
            height: 96,
            child: ListView.builder(
              scrollDirection: Axis.horizontal,
              reverse: true,
              itemCount: data.length,
              itemBuilder: (_, i) {
                final x = data[data.length - i - 1];
                return Tooltip(
                  message:
                      '${time(x[0])} · ↓ ${_fileSize(x[1])} · ↑ ${_fileSize(x[2])}',
                  child: Align(
                    alignment: Alignment.bottomCenter,
                    child: Container(
                      margin: const EdgeInsets.symmetric(horizontal: 1),
                      width: 12,
                      height: math.max(1.0, (x[1] + x[2]) * 94 / max),
                      decoration: BoxDecoration(
                        borderRadius: BorderRadius.circular(3),
                        gradient: LinearGradient(
                          begin: Alignment.bottomCenter,
                          end: Alignment.topCenter,
                          colors: [const Color(0xff316bc0), mint],
                        ),
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
          gap(8),
          Text(
            '${total(3)} DNS requests · ${total(4)} blocked${total(3) > 0 ? " · ${(100 * total(4) / total(3)).toStringAsFixed(1)}%" : ""}',
          ),
          for (final e in {
            5: 'Threats',
            6: 'Ads and trackers',
            7: 'Extended protection',
            8: 'Family',
          }.entries)
            ListTile(
              dense: true,
              contentPadding: EdgeInsets.zero,
              title: Text(e.value),
              trailing: Text('${total(e.key)}'),
            ),
        ],
      ],
    );
  }

  Widget diagnostics() => ExpansionTile(
    title: const Text('Security checkup'),
    children: [
      ListTile(
        title: const Text('Gateway DNS'),
        subtitle: Text(
          ready
              ? '${report["Latency"]} ms · Filtering verified'
              : 'Unavailable',
        ),
      ),
      ListTile(
        title: const Text('Always-on VPN'),
        subtitle: Text(
          !up
              ? 'Unknown'
              : deviceState['always'] == true
              ? 'Enabled'
              : 'Off',
        ),
      ),
      TextButton.icon(
        onPressed: up && !busy
            ? () => run(() async {
                checks = Json.from(await native<Map>('check') ?? {});
              })
            : null,
        icon: const Icon(Icons.health_and_safety_outlined),
        label: const Text('Check this connection'),
      ),
      if (checks.isNotEmpty && up)
        for (final e in {
          'vpn': 'VPN network',
          'ipv4': 'IPv4 default route',
          'ipv6': 'IPv6 default route',
          'dns': 'Shield DNS selected',
          'resolver': 'DNS response',
          'block': 'Blocked test domain',
        }.entries)
          ListTile(
            dense: true,
            title: Text(e.value),
            trailing: Text(
              checks[e.key] == true
                  ? e.key == 'resolver'
                        ? '${checks["ms"]} ms'
                        : 'Verified'
                  : 'Unverified',
            ),
          ),
      const Text(
        'Encrypted DNS inside an app can bypass the system resolver. These tests check Android’s active network only.',
      ),
    ],
  );

  Future<void> run(Future<void> Function() task) async {
    if (busy) {
      return;
    }
    setState(() {
      busy = true;
      error = '';
    });
    try {
      await task();
    } catch (e) {
      if (mounted) {
        error = reason(e);
      }
    }
    if (mounted) {
      await load();
    }
    if (mounted) {
      setState(() {
        busy = false;
        justDisconnected = false;
      });
    }
  }

  Future<void> registerDevice() async {
    if (mine == null) {
      final pub = await native<String>('key', {'new': true});
      if (!mounted || pub == null || !room.active) {
        return;
      }
      final p = await room.call('enroll', {
        'key': pub,
        'torTCP': tor,
        'name': windowsClient ? 'Windows PC' : 'Android device',
      });
      final routes = mode == 'DNS only'
          ? '10.73.0.1/32, fd73:4c69:6665::1/128'
          : '0.0.0.0/0, ::/0';
      final text =
          '[Interface]\nPrivateKey = LOCAL_KEY\nAddress = ${p["ip"]}/32, ${p["ipv6"]}/128\nDNS = 10.73.0.1\nMTU = $mtu\n\n[Peer]\nPublicKey = ${p["gateway"]}\nEndpoint = ${p["endpoint"]}\nAllowedIPs = $routes\nPersistentKeepalive = 25\n';
      try {
        await native('save', {
          'profile': text,
          if (windowsClient) ...{'peer': p, 'exit': report['Exit4']},
          if (p['linkToken'] != null) ...{
            'linkToken': p['linkToken'],
            'linkUrl': Uri.parse(api.origin.toString())
                .replace(scheme: 'wss', path: '/api/shield/tunnel')
                .toString(),
          },
        });
        if (mode == 'Custom') {
          await native('options', {
            'mode': mode,
            'mtu': mtu,
            'exclude': excluded,
            'lan': localLan,
          });
        }
        localKey = pub;
      } catch (_) {
        await room.call('revoke', {'id': p['id']});
        rethrow;
      }
    }
  }

  Future<void> toggle() async {
    changingTunnel = true;
    try {
      await changeTunnel();
    } catch (_) {
      final timer = _connection;
      if (timer != null) {
        api.observe(
          'shield',
          _attemptMode,
          timer.elapsedMilliseconds,
          outcome: 'failed',
        );
      }
      _connection = null;
      rethrow;
    } finally {
      changingTunnel = false;
    }
  }

  Future<void> changeTunnel() async {
    final attempt = ++loadEpoch;
    final session = api.sessionRevision;
    bool current() =>
        mounted &&
        room.active &&
        attempt == loadEpoch &&
        session == api.sessionRevision;
    loading = false;
    if (up) {
      _connection = null;
      _verified = true;
      await native('disconnect');
      if (!mounted) {
        return;
      }
      setState(() {
        routeChanged = true;
        deviceState['up'] = false;
        deviceState['recovering'] = false;
        checks = {};
        loadError = '';
        justDisconnected = true;
      });
      return;
    }
    if (!ready) {
      throw const ApiFailure('Wait for the gateway and filters to be ready.');
    }
    final want = tor;
    if (want && (mode == 'DNS only' || report['TorListener'] != true)) {
      throw const ApiFailure(
        'Tor needs full VPN routing and an available Tor gateway.',
      );
    }
    if (!await _switchNetwork(context, room, mesh: false) ||
        !mounted ||
        !room.active) {
      return;
    }
    final changed = want != (mine?['torTCP'] == true);
    _attemptMode = want
        ? 'tor'
        : changed
        ? 'change'
        : mine == null
        ? 'enroll'
        : 'direct';
    _connection = Stopwatch()..start();
    _verified = false;
    _priorReceived = number(mine?['traffic']?['Received']);
    await registerDevice();
    api.observe('shield', 'register', _connection?.elapsedMilliseconds ?? 0);
    if (!mounted || !room.active || localKey.isEmpty) {
      return;
    }
    if (mine != null && changed) {
      await room.call('profile', {
        'id': mine!['id'],
        'profile': mine!['profile'],
        'torTCP': want,
      });
    }
    int? publishedAt;
    // Confirm a complete apply cycle even if the gateway had already read the old policy.
    var reports = 0;
    final wait = Stopwatch()..start();
    while (current() && wait.elapsed < const Duration(seconds: 25)) {
      if (!mounted || !room.active) {
        return;
      }
      final fresh = await room
          .call('status')
          .timeout(const Duration(seconds: 6));
      if (!current()) return;
      snapshot = fresh;
      if (!mounted || !room.active) {
        return;
      }
      if (mine == null ||
          (mine?['torTCP'] == true) != want ||
          want && mine?['torListener'] != true) {
        throw const ApiFailure(
          'Your routing changed or Tor became unavailable. Check the connection settings.',
        );
      }
      if (mine?['routePublished'] != true || mine?['routeApplied'] == false) {
        publishedAt = null;
        reports = 0;
      } else if (mine?['traffic'] != null && ready) {
        final stamp = number(report['Timestamp']).toInt();
        publishedAt ??= stamp;
        if (stamp > publishedAt) {
          publishedAt = stamp;
          reports++;
        }
        // Allow a complete additional gateway reconciliation after publication.
        if (mine?['routeApplied'] != true &&
            (want || changed || routeChoice != null) &&
            reports < 2) {
          await Future<void>.delayed(const Duration(seconds: 1));
          continue;
        }
        api.observe('shield', 'policy', wait.elapsedMilliseconds);
        _priorReceived = number(mine?['traffic']?['Received']);
        if (!current()) return;
        await native('connect');
        if (mounted) {
          api.observe(
            'shield',
            'tunnel',
            _connection?.elapsedMilliseconds ?? 0,
          );
        }
        routeChoice = null;
        routeChanged = true;
        return;
      }
      await Future<void>.delayed(
        Duration(milliseconds: wait.elapsedMilliseconds < 2000 ? 200 : 1000),
      );
    }
    throw const ApiFailure(
      'The gateway has not applied this device yet. Try connecting again.',
    );
  }

  String get status {
    if (justDisconnected) {
      return 'Disconnected';
    }
    if (busy) {
      return changingTunnel
          ? (up ? 'Disconnecting…' : 'Connecting…')
          : 'Updating…';
    }
    if (deviceState['recovering'] == true ||
        up &&
            deviceState['linked'] == true &&
            deviceState['linkReady'] != true) {
      return 'Reconnecting';
    }
    if (up && deviceState['lockdown'] == true && snapshot == null) {
      return 'VPN required · network unavailable';
    }
    if (snapshot == null) {
      return loading ? 'Checking…' : 'Server unavailable';
    }
    if (snapshot?['configured'] != true) {
      return 'Gateway not configured';
    }
    if (snapshot?['online'] != true) {
      return 'Server unavailable';
    }
    if (report['Resolver'] != true) {
      return 'DNS unavailable';
    }
    if (!ready) {
      return 'Filtering unavailable';
    }

    if (!up) {
      return 'Disconnected';
    }
    if (!_verified) {
      if (_connection?.isRunning != true) {
        return 'Tunnel open · traffic unverified';
      }
      return 'Verifying traffic…';
    }
    final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    if (now - number(mine?['traffic']?['Handshake']) > 180) {
      return 'Waiting for handshake';
    }
    if (rows(report['Sources']).any(
      (s) =>
          s['Disabled'] != true &&
          (now - number(s['Checked']) > number(s['Hours']) * 7200 ||
              now - number(s['Changed']) > 7 * 86400),
    )) {
      return 'Protection lists outdated';
    }
    if (report['IPv4'] != true || report['IPv6'] != true) {
      return 'Partially protected';
    }
    if ((number(mine?['filters']).toInt() & 2) == 0) {
      return 'Threat lists inactive';
    }
    if (mine?['torTCP'] == true && mode != 'DNS only') {
      return mine?['torListener'] == true
          ? 'Connected · Tor routing requested'
          : 'Tor unavailable';
    }
    if (mode == 'DNS only') {
      return 'DNS tunnel connected';
    }
    if (mode == 'Custom') {
      return 'Split tunnel connected';
    }
    if (checks.isNotEmpty &&
        [
          'vpn',
          'ipv4',
          'ipv6',
          'dns',
          'resolver',
          'block',
        ].every((k) => checks[k] == true)) {
      return 'Protected';
    }
    return 'VPN connected';
  }

  Widget reportCards() {
    if (snapshot == null) {
      return const SizedBox.shrink();
    }
    if (snapshot?['days'] == 0) {
      return ListTile(
        leading: const Icon(Icons.history_outlined),
        title: const Text('Activity history is off'),
        onTap: () => widget.select(4),
        subtitle: const Text('Manage privacy in Settings'),
        trailing: const Icon(Icons.chevron_right),
      );
    }
    final now = DateTime.now();
    final (days, values) = shieldWeek(now, snapshot?['series'] ?? []);
    final selected = days.indexWhere(
      (x) => DateUtils.isSameDay(x, selectedDay),
    );
    int sum(int k) => selected < 0
        ? values.fold<int>(0, (a, row) => a + row[k])
        : values[selected][k];
    final peak = values.fold<int>(1, (a, row) => math.max(a, row[trend]));
    final own = peers
        .where((p) => p['mine'] == true && p['id'] == filterId)
        .firstOrNull;
    String format(int n) => switch (trend) {
      0 => _fileSize(n),
      9 => n < 60 ? '${n}s' : '${n ~/ 3600}h ${n % 3600 ~/ 60}m',
      _ => NumberFormat.decimalPattern().format(n),
    };
    Widget metric(String label, int value, Color color) => Expanded(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          FittedBox(
            fit: BoxFit.scaleDown,
            child: Text(
              NumberFormat.compact().format(value),
              style: TextStyle(
                color: color,
                fontSize: 22,
                fontWeight: FontWeight.w700,
              ),
            ),
          ),
          Text(label, style: muted),
        ],
      ),
    );
    return Padding(
      padding: const EdgeInsets.only(top: 14),
      child: Card(
        child: Padding(
          padding: const EdgeInsets.all(18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      selected < 0
                          ? 'Last 7 days'
                          : DateFormat.MMMEd().format(days[selected]),
                      style: heading,
                    ),
                  ),
                  if (selected >= 0)
                    TextButton(
                      onPressed: () => setState(() => selectedDay = null),
                      child: const Text('All week'),
                    ),
                ],
              ),
              Text(format(sum(trend)), style: headline),
              Text(own?['name'] ?? 'All my devices', style: muted),
              DropdownButton<int>(
                isExpanded: true,
                value: trend,
                items: [
                  for (final m in const {
                    9: 'Active VPN time',
                    4: 'Blocked requests',
                    7: 'Ads & tracking',
                    5: 'Threats',
                    0: 'Data transferred',
                  }.entries)
                    DropdownMenuItem(value: m.key, child: Text(m.value)),
                ],
                onChanged: (x) => setState(() => trend = x!),
              ),
              gap(14),
              Row(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  for (final (i, d) in days.indexed)
                    Expanded(
                      child: Semantics(
                        button: true,
                        selected: i == selected,
                        label:
                            '${DateFormat.MMMEd().format(d)} · ${format(values[i][trend])}',
                        child: Tooltip(
                          message:
                              '${DateFormat.MMMd().format(d)} · ${format(values[i][trend])} · ${values[i][4]} blocked',
                          child: InkWell(
                            borderRadius: BorderRadius.circular(10),
                            onTap: () => setState(
                              () => selectedDay = i == selected ? null : d,
                            ),
                            child: Padding(
                              padding: const EdgeInsets.symmetric(
                                vertical: 6,
                                horizontal: 2,
                              ),
                              child: Column(
                                children: [
                                  Container(
                                    height: 86,
                                    width: 26,
                                    alignment: Alignment.bottomCenter,
                                    decoration: BoxDecoration(
                                      color: mint.withValues(
                                        alpha: i == selected ? .23 : .07,
                                      ),
                                      borderRadius: BorderRadius.circular(7),
                                    ),
                                    child: AnimatedContainer(
                                      duration:
                                          MediaQuery.disableAnimationsOf(
                                            context,
                                          )
                                          ? Duration.zero
                                          : const Duration(milliseconds: 280),
                                      height: 86 * values[i][trend] / peak,
                                      decoration: BoxDecoration(
                                        color:
                                            i == (selected < 0 ? 6 : selected)
                                            ? mint
                                            : mint.withValues(alpha: .48),
                                        borderRadius: BorderRadius.circular(7),
                                      ),
                                    ),
                                  ),
                                  gap(7),
                                  FittedBox(
                                    fit: BoxFit.scaleDown,
                                    child: Text(
                                      DateFormat.E().format(d),
                                      style: i == selected ? heading : muted,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
              const Divider(height: 32),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  metric('Blocked', sum(4), mint),
                  metric('Ads & tracking', sum(7), blue),
                  metric('Threats', sum(5), const Color(0xffffc180)),
                ],
              ),
              gap(10),
              Text(
                sum(3) > 0
                    ? '${NumberFormat.decimalPattern().format(sum(3))} DNS requests · ${(sum(4) * 100 / sum(3)).toStringAsFixed(1)}% blocked'
                    : 'No DNS requests recorded.',
                style: muted,
              ),
              if (snapshot?['days'] == 1)
                Text('Only the last day is retained.', style: muted),
            ],
          ),
        ),
      ),
    );
  }

  Widget deviceActions(Json peer) => PopupMenuButton<String>(
    tooltip: 'Device options',
    itemBuilder: (_) => [
      if (peer['mine'] == true && peer['managed'] != true)
        const PopupMenuItem(
          value: 'copy',
          child: ListTile(
            leading: Icon(Icons.copy),
            title: Text('Copy device ID'),
            subtitle: Text('For Shield package imports'),
          ),
        ),
      if (peer['mine'] == true)
        const PopupMenuItem(
          value: 'rename',
          child: ListTile(
            leading: Icon(Icons.edit_outlined),
            title: Text('Rename'),
          ),
        ),
      const PopupMenuItem(
        value: 'revoke',
        child: ListTile(
          leading: Icon(Icons.link_off),
          title: Text('Revoke access'),
        ),
      ),
    ],
    onSelected: (action) async {
      if (busy) {
        return;
      }
      if (action == 'copy') {
        try {
          await Clipboard.setData(ClipboardData(text: peer['id']));
          if (mounted) {
            notice(context, 'Shield device ID copied.');
          }
        } catch (_) {
          if (mounted) {
            notice(context, 'Clipboard unavailable.');
          }
        }
      } else if (action == 'rename') {
        await rename(peer);
      } else if (action == 'revoke') {
        if (!await confirm(
              context,
              'Revoke device?',
              'This device will need to enroll again.',
              proceed: 'Revoke',
            ) ||
            !mounted) {
          return;
        }
        await run(() async {
          await room.call('revoke', {'id': peer['id']});
          if (peer['key'] == localKey) {
            await native('forget');
          }
        });
      }
    },
  );

  Widget quickLists(Json p) {
    final family = p['profile'] == 'Family';
    final locked = p['managed'] == true && snapshot?['owner'] != true;
    final bits = number(p['selectedFilters']).toInt();
    final services = number(p['services']).toInt();
    Widget control(int bit, String name) {
      final chosen = bit == 16
          ? family || p['familyDNS'] == true
          : bit > 16
          ? (services & (bit >> 5)) != 0
          : (bits & bit) != 0;
      return SwitchListTile.adaptive(
        dense: true,
        secondary: Icon(
          const {
            1: Icons.ads_click,
            2: Icons.gpp_bad_outlined,
            4: Icons.fingerprint,
            8: Icons.casino_outlined,
            16: Icons.visibility_off_outlined,
            32: Icons.groups_outlined,
            64: Icons.music_note_outlined,
            128: Icons.sports_esports_outlined,
            256: Icons.movie_outlined,
          }[bit],
          color: chosen ? mint : dim,
          size: 20,
        ),
        title: Text(name),
        subtitle:
            bit < 16 && chosen && (number(p['filters']).toInt() & bit) == 0
            ? const Text('List unavailable')
            : null,
        value: chosen,
        onChanged: busy || locked || family && bit <= 16
            ? null
            : (next) => run(() async {
                await room.call('profile', {
                  'id': p['id'],
                  'profile': bit < 16 ? 'Custom' : p['profile'],
                  if (bit < 16) 'modules': bits ^ bit,
                  if (bit == 16) 'familyDNS': next,
                  if (bit > 16) 'services': services ^ (bit >> 5),
                });
              }),
      );
    }

    return Card(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          ListTile(
            title: Text('Blocklists', style: heading),
            subtitle: Text(
              locked ? 'Managed by the household owner' : p['name'],
            ),
            trailing: Icon(Icons.tune_rounded, color: mint),
          ),
          control(1, 'Ads and trackers'),
          control(2, 'Malicious sites'),
          control(16, 'Adult content'),
          control(32, 'Social networks'),
          ExpansionTile(
            key: const PageStorageKey('more-blocklists'),
            title: const Text('More categories'),
            children: [
              control(4, 'Extended tracking'),
              control(8, 'Gambling'),
              control(64, 'TikTok'),
              control(128, 'Game platforms'),
              control(256, 'Video streaming'),
              Padding(
                padding: const EdgeInsets.all(16),
                child: Text(
                  family ? 'The Family profile fixes core protections.' : 'Changing a core list selects Custom. Adult filtering uses Cloudflare for Families.',
                  style: labelStyle,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget overview() {
    final duration = Duration(seconds: number(deviceState['seconds']).toInt())
        .toString()
        .split('.')
        .first;
    return _NetworkHero(
      icon: up ? Icons.shield_rounded : Icons.shield_outlined,
      label: up ? 'VPN  ·  $duration' : 'PRIVATE VPN',
      tint: up && ready ? const Color(0xff70efce) : const Color(0xff9ebefd),
      title: status,
      detail: mine == null
          ? 'Connect to register this device and choose what to block.'
          : '$mode  ·  ${mine!['profile']}',
      action: Wrap(
        alignment: WrapAlignment.center,
        crossAxisAlignment: WrapCrossAlignment.center,
        spacing: 10,
        runSpacing: 6,
        children: [
          FilledButton.icon(
            onPressed: busy || (!up && !ready) ? null : () => run(toggle),
            icon: busy
                ? const SizedBox.square(
                    dimension: 18,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.power_settings_new_rounded),
            label: Text(
              busy
                  ? 'Please wait…'
                  : up
                  ? 'Disconnect'
                  : 'Connect',
            ),
          ),
          if (!up)
            Builder(
              builder: (context) {
                final available =
                    report['TorListener'] == true && mode != 'DNS only';
                final enabled = !busy && !torManaged && (available || tor);
                void toggleTor() => setState(() => routeChoice = !tor);
                return Tooltip(
                  message: torManaged
                      ? 'Managed by household'
                      : mode == 'DNS only'
                      ? 'Tor needs full VPN routing'
                      : !available
                      ? 'Tor is currently unavailable'
                      : 'Routes VPN TCP through Tor. Shield resolves DNS. UDP is blocked.',
                  child: Material(
                    color: Colors.transparent,
                    child: InkWell(
                      borderRadius: BorderRadius.circular(16),
                      onTap: enabled ? toggleTor : null,
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Checkbox(
                            value: tor,
                            onChanged: enabled ? (_) => toggleTor() : null,
                          ),
                          Text(
                            available ? 'Tor routing' : 'Tor unavailable',
                            style: TextStyle(
                              color: enabled ? Colors.white : Colors.white54,
                            ),
                          ),
                          const SizedBox(width: 9),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return RefreshIndicator(
      onRefresh: load,
      child: SectionList(
        section: 'shield/$page',
        padding: const EdgeInsets.all(16),
        physics: const AlwaysScrollableScrollPhysics(),
        children: [
          if (loadError.isNotEmpty)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(loadError, style: TextStyle(color: coral)),
              trailing: TextButton(
                onPressed: loading ? null : load,
                child: const Text('Retry'),
              ),
            ),
          if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
          if (page == 0) overview(),
          if (page == 0 && tor && !up)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
              child: Text(
                mode == 'DNS only'
                    ? 'Switch to full VPN routing or uncheck Tor to connect.'
                    : report['TorListener'] == true
                    ? 'Tor handles tunneled TCP. Shield resolves DNS. UDP is blocked.'
                    : torManaged
                    ? 'Tor is unavailable. Your household manages this setting.'
                    : 'Tor is unavailable. Uncheck Tor to connect normally.',
                textAlign: TextAlign.center,
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ),
          if (page >= 3)
            Text(page == 3 ? 'Devices' : 'Settings', style: headline),
          if (page == 0) ...[
            LayoutBuilder(
              builder: (context, c) {
                final lists = mine == null
                    ? Card(
                        child: Padding(
                          padding: const EdgeInsets.all(18),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text('Blocklists', style: heading),
                              gap(12),
                              Wrap(
                                spacing: 8,
                                runSpacing: 8,
                                children: [
                                  for (final category in const [
                                    'Ads and trackers',
                                    'Malicious sites',
                                    'Adult content',
                                    'Social networks',
                                    'Gambling',
                                    'TikTok',
                                    'Game platforms',
                                    'Video streaming',
                                  ])
                                    Chip(
                                      label: Text(category),
                                      visualDensity: VisualDensity.compact,
                                    ),
                                ],
                              ),
                              gap(12),
                              Text(
                                'Register this device to choose filters before connecting.',
                                style: muted,
                              ),
                              gap(12),
                              FilledButton.tonalIcon(
                                icon: const Icon(Icons.tune_rounded),
                                label: const Text('Set up filters'),
                                onPressed: busy || !ready
                                    ? null
                                    : () => run(registerDevice),
                              ),
                            ],
                          ),
                        ),
                      )
                    : quickLists(mine!);
                if (c.maxWidth < 780) {
                  return Column(children: [gap(12), lists, reportCards()]);
                }
                return Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      flex: 5,
                      child: Padding(
                        padding: const EdgeInsets.only(top: 14),
                        child: lists,
                      ),
                    ),
                    const SizedBox(width: 16),
                    Expanded(flex: 6, child: reportCards()),
                  ],
                );
              },
            ),
          ],
          if (page == 3) ...[
            if (peers.isEmpty)
              const Text('Connect on Overview to enroll this device.'),
            for (final p in peers)
              ExpansionTile(
                key: ValueKey(p['id']),
                trailing: deviceActions(p),
                controlAffinity: ListTileControlAffinity.leading,
                title: Text(p['name']),
                subtitle: Text("${p['ip']} · ${p['profile']}"),
                children: [
                  ListTile(
                    title: const Text('Last handshake'),
                    subtitle: Text(time(p['traffic']?['Handshake'])),
                  ),
                  if (snapshot?['owner'] == true && p['mine'] != true)
                    SwitchListTile(
                      title: const Text('Owner-managed policy'),
                      value: p['managed'] == true,
                      onChanged: (v) => run(() async {
                        await room.call('profile', {
                          'id': p['id'],
                          'profile': p['profile'],
                          'managed': v,
                        });
                      }),
                    ),
                  if (p['mine'] == true && ready)
                    ListTile(
                      leading: const Icon(Icons.manage_search),
                      title: const Text('Temporary DNS diagnostics'),
                      onTap: () => inspectDns(p),
                    ),
                  if (p['traffic']?['Hardened'] == true)
                    const Text('Extra protection active on this network'),
                  if (p['managed'] != true || snapshot?['owner'] == true) ...[
                    ExpansionTile(
                      title: const Text('Block services'),
                      children: [
                        for (final e in {
                          1: 'Social networks',
                          2: 'TikTok',
                          4: 'Game platforms',
                          8: 'Video streaming',
                        }.entries)
                          SwitchListTile(
                            title: Text(e.value),
                            value: (number(p['services']).toInt() & e.key) != 0,
                            onChanged: (_) => run(() async {
                              await room.call('profile', {
                                'id': p['id'],
                                'profile': p['profile'],
                                'services':
                                    number(p['services']).toInt() ^ e.key,
                              });
                            }),
                          ),
                      ],
                    ),
                    if (p['profile'] == 'Family')
                      const Text(
                        'Cloudflare for Families · Malware, adult content and Safe Search where supported',
                      )
                    else
                      DropdownButton<String>(
                        value: p['upstream'],
                        isExpanded: true,
                        items: [
                          for (final x in [
                            'Automatic',
                            'AdGuard',
                            'Cloudflare',
                          ])
                            DropdownMenuItem(value: x, child: Text('DNS · $x')),
                        ],
                        onChanged: (v) => run(() async {
                          await room.call('profile', {
                            'id': p['id'],
                            'profile': p['profile'],
                            'upstream': v,
                          });
                        }),
                      ),
                    SwitchListTile(
                      title: const Text('Web ports only'),
                      subtitle: const Text(
                        'TCP 80 and 443, UDP 443 and private DNS. Other apps may lose connectivity.',
                      ),
                      value: p['webOnly'] == true,
                      onChanged: (v) => run(() async {
                        await room.call('profile', {
                          'id': p['id'],
                          'profile': p['profile'],
                          'webOnly': v,
                        });
                      }),
                    ),
                    DropdownButton<String>(
                      value: p['profile'],
                      items: [
                        for (final x in [
                          'Balanced',
                          'Performance',
                          'Maximum privacy',
                          'Family',
                          'Custom',
                        ])
                          DropdownMenuItem(value: x, child: Text(x)),
                      ],
                      onChanged: (v) => run(() async {
                        await room.call('profile', {
                          'id': p['id'],
                          'profile': v,
                        });
                      }),
                    ),
                    if (p['profile'] == 'Custom')
                      for (final e in {
                        1: 'Ads and trackers',
                        2: 'Threats',
                        4: 'Extended tracking protection',
                        8: 'Gambling',
                      }.entries)
                        SwitchListTile(
                          title: Text(e.value),
                          value: ((p['modules'] as int) & e.key) != 0,
                          onChanged: (_) => run(() async {
                            await room.call('profile', {
                              'id': p['id'],
                              'profile': 'Custom',
                              'modules': p['modules'] ^ e.key,
                            });
                          }),
                        ),
                  ] else
                    const Text('Policy managed by your household owner.'),
                ],
              ),
          ],
          if (page == 4) ...[
            if (snapshot?['online'] == true && (report['Exit4'] ?? '') != '')
              ExpansionTile(
                title: const Text('Gateway details'),
                leading: const Icon(Icons.dns_outlined),
                children: [
                  ListTile(
                    title: const Text('Gateway exit addresses'),
                    subtitle: Text(
                      "${report['Exit4']}\n${report['Exit6'] ?? ''}",
                    ),
                  ),
                ],
              ),
            if (!windowsClient || deviceState['supportsLink'] == true) ...[
              ExpansionTile(
                leading: const Icon(Icons.shield_outlined),
                title: const Text('Connection'),
                subtitle: Text(mode),
                children: [
                  if (!windowsClient) ...[
                    ListTile(
                      title: const Text('Android VPN settings'),
                      subtitle: Text(
                        deviceState['lockdown'] == true
                            ? 'Block connections without VPN is enforced.'
                            : 'Enable Always-on VPN and Block connections without VPN here. Blocking can interrupt connectivity.',
                      ),
                      onTap: () => native('settings'),
                    ),
                    diagnostics(),
                    ListTile(
                      title: Text(mode),
                      subtitle: Text(
                        up
                            ? 'Disconnect to edit tunnel settings'
                            : 'MTU · $mtu',
                      ),
                      onTap: up ? null : options,
                    ),
                  ],
                  if (mine != null) ...[
                    if (deviceState['supportsLink'] == true) ...[
                      DropdownButton<String>(
                        isExpanded: true,
                        value: deviceState['method'] ?? 'Automatic',
                        items: const [
                          DropdownMenuItem(
                            value: 'Automatic',
                            child: Text('Automatic connection'),
                          ),
                          DropdownMenuItem(
                            value: 'Direct',
                            child: Text('WireGuard · direct UDP'),
                          ),
                          DropdownMenuItem(
                            value: 'HTTPS',
                            child: Text('WireGuard · HTTPS'),
                          ),
                        ],
                        onChanged: busy || up
                            ? null
                            : (v) => run(() async {
                                await native('method', {'method': v});
                              }),
                      ),
                      Text(
                        up
                            ? (deviceState['linked'] == true
                                  ? 'Using the HTTPS link'
                                  : 'Using direct WireGuard')
                            : 'Automatic tries direct UDP, then remembers a working HTTPS connection. HTTPS may be slower.',
                        style: muted,
                      ),
                    ],
                  ],
                ],
              ),
              if (!windowsClient && mine != null)
                ExpansionTile(
                  leading: const Icon(Icons.wifi_outlined),
                  title: const Text('Wi-Fi protection'),
                  subtitle: Text(
                    deviceState['boost'] == true
                        ? 'Extra filtering on public networks'
                        : 'Automatic connection and trusted networks',
                  ),
                  children: [
                    SwitchListTile.adaptive(
                      title: const Text('Extra protection on public Wi-Fi'),
                      subtitle: const Text(
                        'Add strict filters on open or unknown networks. Your usual rules still apply.',
                      ),
                      value: deviceState['boost'] == true,
                      onChanged: busy
                          ? null
                          : (v) => run(() async {
                              await native('boost', {'value': v});
                            }),
                    ),
                    if (deviceState['onWifi'] == true)
                      SwitchListTile.adaptive(
                        title: const Text('Trust this connection'),
                        subtitle: const Text(
                          'Skip Wi-Fi automation until you leave this network. No network name is saved.',
                        ),
                        value: deviceState['trusted'] == true,
                        onChanged: busy
                            ? null
                            : (v) => run(() async {
                                await native('trust', {'value': v});
                              }),
                      ),
                    DropdownButton<String>(
                      isExpanded: true,
                      value: deviceState['wifi'] ?? 'Off',
                      items: const [
                        DropdownMenuItem(
                          value: 'Off',
                          child: Text('Wi-Fi auto-connect off'),
                        ),
                        DropdownMenuItem(
                          value: 'Public',
                          child: Text('On open or unknown Wi-Fi'),
                        ),
                        DropdownMenuItem(
                          value: 'All',
                          child: Text('On every Wi-Fi network'),
                        ),
                      ],
                      onChanged: (v) => run(() async {
                        await native('wifi', {'policy': v});
                      }),
                    ),
                    Text(
                      'Applies when joining a new network while LifeOS is running. Open, WEP, enhanced-open and unknown networks qualify. No network names are saved. Use Android Always-on VPN for startup.',
                      style: muted,
                    ),
                  ],
                ),
            ],
            ExpansionTile(
              initiallyExpanded: windowsClient,
              leading: const Icon(Icons.history_outlined),
              title: const Text('Privacy and summaries'),
              subtitle: Text(
                snapshot == null
                    ? 'Checking history settings'
                    : snapshot?['days'] == 0
                    ? 'History off'
                    : 'Hourly totals · ${snapshot?["days"]} days',
              ),
              children: [
                if (snapshot != null)
                  DropdownButton<int>(
                    isExpanded: true,
                    value: snapshot?['days'],
                    items: [
                      for (final d in [0, 1, 7, 14, 31])
                        DropdownMenuItem(
                          value: d,
                          child: Text(
                            d == 0
                                ? 'History off'
                                : 'Activity history · $d days',
                          ),
                        ),
                    ],
                    onChanged: (v) => run(() async {
                      if (v! >= number(snapshot?['days']) ||
                          await confirm(
                            context,
                            'Shorten history?',
                            'Older activity will be deleted.',
                            proceed: 'Shorten history',
                          )) {
                        await room.call('retention', {'days': v});
                      }
                    }),
                  ),
                if (snapshot != null && snapshot?['days'] != 0)
                  DropdownButton<int>(
                    isExpanded: true,
                    value: snapshot?['summary'] ?? 0,
                    items: const [
                      DropdownMenuItem(
                        value: 0,
                        child: Text('Activity summaries off'),
                      ),
                      DropdownMenuItem(value: 1, child: Text('Daily summary')),
                      DropdownMenuItem(value: 7, child: Text('Weekly summary')),
                    ],
                    onChanged: (v) => run(() async {
                      await room.call('summary', {'days': v});
                    }),
                  ),
                const Text(
                  'Reports use hourly totals. Raw DNS history is off.',
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

NavigationBar _shieldNavigation(int selected, ValueChanged<int> select) =>
    NavigationBar(
      selectedIndex: selected,
      labelBehavior: windowsClient
          ? NavigationDestinationLabelBehavior.alwaysShow
          : NavigationDestinationLabelBehavior.onlyShowSelected,
      onDestinationSelected: select,
      destinations: const [
        NavigationDestination(icon: Icon(Icons.shield_outlined), label: 'VPN'),
        NavigationDestination(icon: Icon(Icons.hub_outlined), label: 'Mesh'),
        NavigationDestination(icon: Icon(Icons.forum_outlined), label: 'Chat'),
        NavigationDestination(
          icon: Icon(Icons.devices_rounded),
          label: 'Devices',
        ),
        NavigationDestination(icon: Icon(Icons.tune), label: 'Settings'),
      ],
    );

class _NetworkHero extends StatelessWidget {
  const _NetworkHero({
    required this.label,
    required this.title,
    required this.detail,
    required this.action,
    required this.tint,
    required this.icon,
  });
  final String label, title, detail;
  final Widget action;
  final Color tint;
  final IconData icon;
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final wide = box.maxWidth > 680;
      final instant = MediaQuery.disableAnimationsOf(context);
      final badge = TweenAnimationBuilder<double>(
        duration: Duration(milliseconds: instant ? 0 : 610),
        curve: Curves.easeOutCubic,
        tween: Tween(begin: .72, end: 1),
        builder: (_, v, child) => Transform.scale(scale: v, child: child),
        child: Container(
          width: wide ? 142 : 80,
          height: wide ? 142 : 80,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            border: Border.all(color: tint.withValues(alpha: .35)),
            gradient: RadialGradient(
              colors: [
                tint.withValues(alpha: .24),
                tint.withValues(alpha: .03),
              ],
            ),
          ),
          child: Icon(icon, size: wide ? 68 : 40, color: tint),
        ),
      );
      final info = Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            label,
            style: TextStyle(
              color: tint,
              fontSize: 11,
              fontWeight: FontWeight.w800,
              letterSpacing: 1.7,
            ),
          ),
          gap(10),
          AnimatedSize(
            duration: Duration(milliseconds: instant ? 0 : 210),
            alignment: Alignment.centerLeft,
            child: Text(
              title,
              style: TextStyle(
                fontSize: wide ? 36 : 25,
                fontWeight: FontWeight.w700,
                height: 1.08,
                letterSpacing: -.7,
                color: Colors.white,
              ),
            ),
          ),
          gap(10),
          Text(
            detail,
            style: const TextStyle(
              height: 1.4,
              fontSize: 14,
              color: Color(0xffcbdae8),
            ),
          ),
        ],
      );
      final controls = SizedBox(
        width: wide ? 350 : double.infinity,
        child: FilledButtonTheme(
          data: FilledButtonThemeData(
            style: FilledButton.styleFrom(
              backgroundColor: tint,
              foregroundColor: const Color(0xff0b2027),
              disabledForegroundColor: Colors.white60,
              disabledBackgroundColor: Colors.white10,
              minimumSize: const Size(0, 50),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(16),
              ),
            ),
          ),
          child: action,
        ),
      );
      return AnimatedContainer(
        duration: Duration(milliseconds: instant ? 0 : 340),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(28),
          border: Border.all(color: tint.withValues(alpha: .21)),
          gradient: RadialGradient(
            center: const Alignment(.93, -.25),
            radius: 1.18,
            colors: [
              Color.alphaBlend(
                tint.withValues(alpha: .34),
                const Color(0xff101e32),
              ),
              const Color(0xff152238),
              const Color(0xff0e1929),
            ],
          ),
        ),
        padding: EdgeInsets.all(wide ? 32 : 22),
        child:
            box.maxWidth >= 930 &&
                MediaQuery.textScalerOf(context).scale(14) <= 18
            ? Row(
                children: [
                  SizedBox.square(dimension: 116, child: badge),
                  const SizedBox(width: 28),
                  Expanded(child: info),
                  const SizedBox(width: 18),
                  controls,
                ],
              )
            : Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(child: info),
                      const SizedBox(width: 12),
                      badge,
                    ],
                  ),
                  gap(wide ? 16 : 22),
                  controls,
                ],
              ),
      );
    },
  );
}
