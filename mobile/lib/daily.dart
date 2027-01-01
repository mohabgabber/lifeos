part of 'main.dart';

const _dailyNative = MethodChannel('lifeos/daily');
final _dailyIntent = ValueNotifier('');
const _dailyTabs = {
  'Today': Icons.home_outlined,
  'Planner': Icons.calendar_month,
  'Mind': Icons.timer_outlined,
  'Limits': Icons.hourglass_bottom_rounded,
  'Insights': Icons.bar_chart,
  'Places': Icons.map_outlined,
  'Moments': Icons.auto_awesome_motion_outlined,
};
const _dailyCards = {
  'Body': Icons.monitor_heart_outlined,
  'Up next': Icons.calendar_month,
  'Work & focus': Icons.laptop,
  'Screen time': Icons.phone_android,
  'Mind & routines': Icons.spa_outlined,
  'Goals': Icons.track_changes,
  'Recommendations': Icons.lightbulb_outline,
};
const _dailyAR = {
  'Today': 'اليوم',
  'Body': 'الجسم',
  'Planner': 'المخطط',
  'Mind': 'التركيز',
  'Insights': 'التقارير',
  'Places': 'الأماكن',
  'Moments': 'اللحظات',
  'Up next': 'القادم',
  'Work & focus': 'العمل والتركيز',
  'Screen time': 'وقت الشاشة',
  'Mind & routines': 'الذهن والروتين',
  'Goals': 'الأهداف',
  'Recommendations': 'اقتراحات',
  'Steps': 'خطوات',
  'Water': 'ماء',
  'Nutrition': 'التغذية',
  'Sleep': 'النوم',
  'Meal': 'وجبة',
  'Coffee': 'قهوة',
  'Focus': 'تركيز',
  'Customize': 'تخصيص',
  'Quick log': 'تسجيل سريع',
  'Start focus': 'ابدأ التركيز',
  'Work': 'عمل',
  'Meditation': 'التأمل',
  'Weight': 'الوزن',
  'Routine': 'روتين',
  'Usage': 'الاستخدام',
};
// Mind remains the serialized Daily tab identifier in existing preferences.
String _dy(String label) => _arabic
    ? _dailyAR[label] ?? _t(label)
    : label == 'Mind'
    ? 'Focus'
    : label;
DateTime _dyDate(dynamic v) =>
    DateTime.fromMillisecondsSinceEpoch(number(v).toInt());
String _dyClock(dynamic v) => DateFormat.Hm().format(_dyDate(v));
List<String> _dyLayout(String? raw, Iterable<String> keys, {bool all = false}) {
  final k = raw == null
      ? keys.toList()
      : raw.split('|').where(keys.contains).toSet().toList();
  return all ? {...k, ...keys}.toList() : k;
}

class _Daily extends StatelessWidget {
  const _Daily({
    required this.api,
    required this.exit,
    required this.logout,
    required this.clear,
    required this.initial,
  });
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  final String initial;
  @override
  Widget build(BuildContext context) =>
      initial == 'Body' || initial == 'Workout'
      ? _Health(
          api: api,
          exit: exit,
          logout: logout,
          clear: clear,
          initial: initial == 'Workout' ? 'Activity' : 'Overview',
        )
      : PrivateModule(
          api: api,
          name: 'daily',
          title: _t('Daily'),
          exit: exit,
          logout: logout,
          clear: clear,
          builder: (s) => _DailyHome(room: s, initial: initial),
        );
}

class _DailyHome extends StatefulWidget {
  const _DailyHome({required this.room, required this.initial});
  final ModuleSession room;
  final String initial;
  @override
  State<_DailyHome> createState() => _DailyState();
}

final _plannerMemory = Expando<Json>();

class _DailyState extends State<_DailyHome> with WidgetsBindingObserver {
  ModuleSession get room => widget.room;
  LedgerApi get api => room.api;
  String get owner => sha256
      .convert(utf8.encode('daily/${api.origin}/${room.grant['member']}'))
      .toString();
  String get outbox => 'daily.changes/$owner';
  late String tab = widget.initial;
  String momentsDay = '';
  Json? limitSnapshot;
  Map<String, Uint8List> limitIcons = {};
  Map<String, String>? mappedNames;
  bool? activeHere;
  bool restartLimits = true;
  String? selectedLimitGroup;
  String limitTarget = '';
  List<Json> planPreview = [], planUndo = [], workLinks = [];
  String? planDay;
  final planViewport = GlobalKey();
  int linkGeneration = 0;
  Timer? planEdgeTimer, linkExpires;
  Json? planSubmission;
  Future<void> savingPlan = Future.value();
  bool acceptingPlan = false;
  bool includeAcademy = false;
  final Map<String, String> noFit = {};
  String planFingerprint = '';
  final planClock = GlobalKey();
  final Map<(int, int, int, int), List<Json>> historyCache = {};
  late final ScrollController planScroll;
  String? selectedBlock, dismissedDelay;
  int visibleTasks = 40;
  String? planRevision;
  List<Json> displaced = [];
  double gridOffset = 0;
  String? gridDay;
  double planScale = 0;
  double taskPaneWidth = 348;
  bool tasksCollapsed = false;
  bool tasksDrawer = false;
  void positionGrid() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || tab != 'Planner' || !planScroll.hasClients) return;
      final p = planScroll.position;
      if (!p.hasContentDimensions) return;
      final target = gridOffset.clamp(p.minScrollExtent, p.maxScrollExtent);
      if ((p.pixels - target).abs() > .5) planScroll.jumpTo(target);
    });
  }

  void rememberGrid() {
    if (planScroll.hasClients) gridOffset = planScroll.offset;
    if (room.grant['pinEnabled'] == true || !active) return;
    _plannerMemory[api] = {
      'owner': owner,
      'day': _healthDate(DateTime.now()),
      'offset': gridOffset,
      'gridDay': gridDay,
      'scale': planScale,
      'paneWidth': taskPaneWidth,
      'collapsed': tasksCollapsed,
      'selected': selectedBlock,
      'dismissed': dismissedDelay,
      'from': workFrom,
      'to': workTo,
      'date': _healthDate(date),
    };
  }

  int? dragMinute;
  Json? draggedTask;
  bool showRecorded = false;
  int workFrom = 8, workTo = 19;
  int? _suggestedMinutes;
  void takeMomentsJump() {
    final jump = api.libraryJump;
    if (jump?['app'] == 'daily' &&
        jump?['kind'] == 'clockSetup' &&
        active &&
        data.isNotEmpty) {
      api.libraryJump = null;
      _clockSetup[api] = jump;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active) select('Mind');
      });
      return;
    }
    if (jump?['app'] == 'daily' && jump?['kind'] == 'agenda' && active) {
      if (data.isEmpty) return;
      api.libraryJump = null;
      final row = items
          .where(
            (e) => e['id'] == jump?['id'] && _dailyPlans.contains(e['kind']),
          )
          .firstOrNull;
      tab = 'Planner';
      date = DateTime.tryParse(jump?['archive'] ?? '') ?? DateTime.now();
      if (row != null) {
        if (!_dyAgenda(items, date).any((e) => e['id'] == row['id'])) {
          date = _dyDate(row['data']['start']);
        }
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!active || tab != 'Planner') return;
          if (row['owned'] == true) {
            unawaited(editor(row['kind'], row: row));
            return;
          }
          final entry = row['data'];
          unawaited(
            showDialog<void>(
              context: context,
              builder: (ctx) => AlertDialog(
                title: Text(entry['title']),
                content: Text(
                  '${DateFormat.yMMMd().format(date)} · ${_dyClock(entry['start'])} – ${_dyClock(entry['end'])}\n${entry['category'] ?? entry['source'] ?? ''}',
                ),
                actions: [
                  TextButton(
                    onPressed: () => Navigator.pop(ctx),
                    child: const Text('Close'),
                  ),
                ],
              ),
            ),
          );
        });
      }
      return;
    }
    if (jump?['app'] == 'daily' && jump?['kind'] == 'focus' && active) {
      api.libraryJump = null;
      _suggestedMinutes = int.tryParse("${jump?['id']}") ?? 25;
      tab = 'Mind';
      if (data.isNotEmpty) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (active && _suggestedMinutes != null) unawaited(run(beginFocus));
        });
      }
      return;
    }
    if (jump?['app'] != 'daily' || jump?['kind'] != 'moments' || !active) {
      return;
    }
    api.libraryJump = null;
    final id = jump?['id'];
    momentsDay = id is String && DateTime.tryParse(id) != null ? id : '';
    tab = 'Moments';
  }

  @override
  void didUpdateWidget(_DailyHome oldWidget) {
    super.didUpdateWidget(oldWidget);
    takeMomentsJump();
  }

  String zone = 'UTC', error = '', metric = '', period = 'Month';
  int range = 30, selected = -1, revision = 0, lastImport = 0;
  bool sending = false, booted = false, importing = false;
  bool _checkedPlaces = false;
  bool _grantingRoute = false;
  Future<Json>? _placesSnapshot;
  int _routeRevision = 0;

  DateTime date = DateTime.now();
  Timer? deadline, refresh, routineTicker;
  int widgetRevision = 0;
  Json data = {}, deviceStatus = {};
  int quietRevision = 0;
  List<Json> pending = [];
  List<Json> get items => rows(data['items']);
  List<Json> get days => rows(data['report']?['days']);
  Json get values => days.lastOrNull?['values'] ?? {};
  Json? get prefs => items.where((x) => x['kind'] == 'preferences').firstOrNull;
  Json get config =>
      prefs?['data'] ?? draft('preferences', title: 'Daily', start: 0);
  Json get opts => config['options'] ?? {};
  Json get goals => {
    ...?data['body']?['targets'] as Json?,
    ...?config['values'] as Json?,
  };
  bool get active => mounted && room.active;
  String t(String en, String ar) => _arabic ? ar : en;
  int get now => DateTime.now().millisecondsSinceEpoch;
  Json get params => {
    'separate': true,
    'day': _healthDate(DateTime.now()),
    'zone': zone,
    'days': range,
  };
  Json draft(String kind, {String? title, int? start, int minutes = 0}) {
    final at = start ?? now;
    return {
      'kind': kind,
      'title': title ?? '',
      'start': at,
      'end': at + minutes * 60000,
      'zone': zone,
      'source': 'manual',
      'color': '#8ce5c4',
      'options': <String, dynamic>{},
      'values': <String, dynamic>{},
    };
  }

  Json change(Json data, [Json? x, String? external]) => {
    'token': requestKey(),
    'entry': data,
    if (x != null) ...{'id': x['id'], 'version': x['version']},
    'external': ?external,
  };
  void draw() {
    if (mounted) setState(() {});
  }

  void message(String v) {
    if (active) {
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(
          SnackBar(content: Text(v), duration: const Duration(seconds: 2)),
        );
    }
  }

  Future<void> run(Future<void> Function() task) async {
    if (!active) return;
    try {
      error = '';
      await task();
    } catch (e) {
      if (!active) return;
      if (e is ApiFailure && e.code == 401) {
        await room.widget.logout();
        return;
      }
      error = reason(e);
    }
    draw();
  }

  final _focusView = GlobalKey<_FocusAndWellbeingState>();
  void acceptFocusPlaylist() {
    final dropped = workspaceFocus.value;
    if (!active || data.isEmpty || dropped == null) return;
    workspaceFocus.value = null;
    unawaited(run(beginFocus));
  }

  VoidCallback? stopNotices;
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // Retained tabs can host independent Daily pages. Only the visible one
    // should consume jumps from the clock strip or system notifications.
    if (_WorkPane.of(context)?.visible == false) {
      stopNotices?.call();
      stopNotices = null;
      return;
    }
    if (windowsClient) {
      context.findAncestorStateOfType<_SessionState>()?.tabs.viewFor('daily');
    }
    stopNotices ??= room.api.listenNotices(
      'daily',
      (n) => select(switch (n['event']) {
        'interval' => 'Mind',
        'activity' => 'Body',
        'daily-reminder' => 'Planner',
        _ => 'Insights',
      }),
    );
  }

  @override
  void initState() {
    super.initState();
    if (room.grant['pinEnabled'] != true && widget.initial == 'Today') {
      tab = room.api.lastSection('daily', tab);
    }
    if (!_dailyTabs.containsKey(tab)) tab = 'Today';
    final grid = _plannerMemory[api];
    if (room.grant['pinEnabled'] != true &&
        grid != null &&
        grid['owner'] == owner &&
        grid['day'] == _healthDate(DateTime.now())) {
      gridOffset = grid['offset'];
      gridDay = grid['gridDay'];
      planScale = grid['scale'] ?? 0;
      taskPaneWidth = grid['paneWidth'] ?? 348;
      tasksCollapsed = grid['collapsed'] ?? false;
      selectedBlock = grid['selected'];
      dismissedDelay = grid['dismissed'];
      workFrom = grid['from'];
      workTo = grid['to'];
      if (tab == 'Planner') date = DateTime.tryParse(grid['date']) ?? date;
    }
    planScroll = ScrollController(
      keepScrollOffset: false,
      onAttach: (_) => positionGrid(),
      onDetach: (p) {
        if (p.hasPixels) gridOffset = p.pixels;
      },
    );
    takeMomentsJump();
    WidgetsBinding.instance.addObserver(this);
    _dailyIntent.addListener(quickLink);
    workspaceFocus.addListener(acceptFocusPlaylist);
    final integration = _integrationAction;
    _integrationAction = null;
    unawaited(
      run(load).then((_) async {
        if (!mounted ||
            !active ||
            data.isEmpty ||
            integration == null ||
            integration.$1 != room.api ||
            DateTime.now().difference(integration.$3).inMinutes > 0) {
          return;
        }
        if (integration.$2 == 'sources') {
          await sources();
        } else if (integration.$2 == 'places' &&
            nativeSupports(NativeService.deviceLocation)) {
          select('Places');
        } else if (integration.$2 == 'places') {
          select('Places');
        } else {
          await dailySettings();
        }
      }),
    );
    refresh = Timer.periodic(const Duration(minutes: 1), (_) {
      if (!active ||
          WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
        return;
      }
      if (tab == 'Places' && _placesAllowed) {
        _placesSnapshot = null;
        draw();
        unawaited(ensureTrail().catchError((_) {}));
      }
      if (data['day'] != params['day'] || pending.isNotEmpty) {
        unawaited(run(sync));
      } else if (!sending &&
          items.any(
            (x) =>
                x['data']['run'] != null ||
                (x['kind'] == 'routine' &&
                    x['data']['options']?['autoStart'] == 'yes'),
          )) {
        unawaited(run(load));
      } else if (tab == 'Today' || tab == 'Insights') {
        unawaited(_syncTodaySteps());
        draw();
      }
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed && active) {
      takeMomentsJump();
      draw();
    }
    if (state == AppLifecycleState.resumed && active && !sending) {
      _routeRevision++;
      _checkedPlaces = false;
      _lastCounterRead = 0;
      unawaited(run(sync));
    }
  }

  @override
  void dispose() {
    planEdgeTimer?.cancel();
    linkExpires?.cancel();
    rememberGrid();
    planScroll.dispose();
    stopNotices?.call();
    _dailyIntent.removeListener(quickLink);
    workspaceFocus.removeListener(acceptFocusPlaylist);
    WidgetsBinding.instance.removeObserver(this);
    refresh?.cancel();
    routineTicker?.cancel();
    deadline?.cancel();
    revision++;
    super.dispose();
  }

  bool _readingSteps = false;
  int _lastCounterRead = 0;
  Future<void> _syncTodaySteps() async {
    final board = data;
    final member = room.grant['member'];
    bool valid() {
      final grant = board['grants']?['health'];
      return active &&
          identical(board, data) &&
          (tab == 'Today' || tab == 'Insights') &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed &&
          pending.isEmpty &&
          board['body'] != null &&
          grant?['allowed'] == true &&
          grant?['locked'] == false &&
          (DateTime.tryParse(grant?['expires'] ?? '')?.millisecondsSinceEpoch ??
                  0) >
              now;
    }

    if (_readingSteps ||
        member is! String ||
        member.isEmpty ||
        !valid() ||
        (now >= _lastCounterRead && now - _lastCounterRead < 55000)) {
      return;
    }
    _lastCounterRead = now;
    _readingSteps = true;
    try {
      final key = _activityKey(api, member);
      final mode = await LedgerApi.storage.read(key: 'steps/$key') ?? 'off';
      if (!valid() || mode == 'off') return;
      final changes = await LedgerApi.storage.read(key: key);
      if (!valid() || (changes != null && changes != '[]')) return;
      final result = await syncStepTotals(
        api: api,
        owner: key,
        mode: mode,
        entries: rows(board['body']['entries']),
        valid: valid,
      );
      if (valid() && result.changed) await load();
    } on ApiFailure catch (e) {
      if (!active) return;
      if (e.code == 401) {
        await room.widget.logout();
        return;
      }
      if (e.code == 403 || e.code == 423) {
        await run(() async {
          await native('hideDashboard');
          if (active) await load();
        });
      }
    } on PlatformException {
      // Keep the last confirmed totals and retry on the next foreground check.
    } on MissingPluginException {
      // The counter is optional on non-Android devices.
    } finally {
      _readingSteps = false;
    }
  }

  Future<void> load() async {
    final stamp = ++revision;
    try {
      final name = windowsClient
          ? api.preferences.value['timeZone'] as String?
          : await _healthPlatform
                .invokeMethod<String>('zone')
                .timeout(const Duration(seconds: 2));
      if (name != null &&
          name.isNotEmpty &&
          !name.startsWith('GMT+') &&
          !name.startsWith('GMT-')) {
        zone = name;
      }
    } catch (_) {}
    if (!active || stamp != revision) return;
    final v = await room.call('board', params);
    if (!active || stamp != revision) return;
    v.remove('key');
    if (!booted) {
      final raw = await LedgerApi.storage.read(key: outbox);
      if (!active || stamp != revision) return;
      pending = raw == null ? [] : rows(jsonDecode(raw)).toList();
      final rawPlan = await LedgerApi.storage.read(key: '$outbox/plan');
      if (!active || stamp != revision) return;
      if (rawPlan != null) {
        final saved = jsonDecode(rawPlan) as Json;
        planDay = saved['day'];
        planFingerprint = saved['fingerprint'] ?? '';
        planRevision = saved['revision'];
        planPreview = rows(saved['preview']).toList();
        planSubmission = saved['submission'];
        planUndo = rows(saved['undo']).toList();
      }
      booted = true;
    }
    // A focus command may complete while the board is being loaded.
    // Never resurrect a paused session or restore it across a locked gate.
    if (v['focus'] is Json &&
        number(data['focus']?['version']) > number(v['focus']['version'])) {
      v['focus'] = data['focus'];
    }
    data = v;
    acceptFocusPlaylist();
    _placesSnapshot = null;
    if (!_checkedPlaces &&
        nativeSupports(NativeService.deviceLocation) &&
        room.grant['member'] is String &&
        WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
      _checkedPlaces = true;
      unawaited(_startPlacesIfNeeded());
    }
    api.focusUpdate(
      room.grant['pinEnabled'] == true ||
              v['grants']?['mind']?['pinEnabled'] == true
          ? null
          : v['focus'],
    );
    deadline?.cancel();
    final expires = (v['grants'] as Json).values
        .where((g) => g['allowed'] == true && g['locked'] != true)
        .map((g) => DateTime.parse(g['expires']).millisecondsSinceEpoch)
        .fold<int>(room.now + 86400000, math.min);
    deadline = Timer(Duration(milliseconds: math.max(1, expires - now)), () {
      if (!active) return;
      data = {};
      room.widget.clear?.call();
      draw();
      unawaited(run(load));
    });
    draw();
    if (tab == 'Limits') unawaited(run(refreshLimits));
    if (tab == 'Planner' && workLinks.isEmpty) unawaited(loadWorkLinks());
    unawaited(updateHomeWidget());
    quickLink();
    if (pending.isNotEmpty && !sending) {
      await sync();
      return;
    }
    unawaited(_syncTodaySteps());
    if (now - lastImport > 15 * 60000 && !importing) {
      unawaited(collect());
    } else if (deviceStatus['quietEnabled'] == true) {
      unawaited(syncQuiet());
    }
  }

  Future<void> persist() async {
    if (pending.isEmpty) {
      await LedgerApi.storage.delete(key: outbox);
    } else {
      await LedgerApi.storage.write(key: outbox, value: jsonEncode(pending));
    }
  }

  Future<void> add(Json mutation) async {
    if (!active || !booted || sending) {
      throw ApiFailure(
        t(
          'Wait for the current change to finish.',
          'انتظر انتهاء التغيير الحالي.',
        ),
      );
    }
    pending.add(mutation);
    try {
      await persist();
    } catch (_) {
      pending.remove(mutation);
      rethrow;
    }
    if (active) await sync();
  }

  Future<void> write(List<Json> changes) => add({'changes': changes});
  Future<void> sync() async {
    if (sending || !active) return;
    sending = true;
    draw();
    try {
      while (pending.isNotEmpty && active) {
        final x = pending.first;
        if (x['health'] != null) {
          await api.post('v1/health/save', {
            'version': 0,
            'review': true,
            'entry': x['health'],
          });
        } else {
          await room.call('sync', {...params, ...x});
        }
        if (!active) return;
        pending.removeAt(0);
        await persist();
      }
      if (active) await load();
    } on ApiFailure catch (e) {
      if (!e.network || data.isEmpty) rethrow;
    } finally {
      sending = false;
      draw();
    }
  }

  Future<void> saveSettings(Json v) =>
      write([change(v, prefs, prefs == null ? 'daily.preferences' : null)]);
  Future<void> option(String k, String value) => saveSettings({
    ...config,
    'options': {...opts, k: value},
  });
  Future<Json> native(String method, [Json? extra]) async {
    final result = await _dailyNative.invokeMethod<dynamic>(method, {
      'owner': owner,
      ...?extra,
    });
    return jsonDecode(jsonEncode(result ?? {})) as Json;
  }

  Future<void> collect() async {
    if (windowsClient) {
      lastImport = now;
      return;
    }
    if (!active || importing || !booted) return;
    lastImport = now;
    importing = true;
    try {
      final status = await native('status');
      if (!active) return;
      deviceStatus = status;
      if (_placesAllowed) unawaited(ensureTrail().catchError((_) {}));
      if (status['quietEnabled'] == true) {
        await syncQuiet();
      }
      if (!active) {
        return;
      }
      if (!status.entries.any(
        (v) =>
            v.value == true &&
            !v.key.startsWith('quiet') &&
            ![
              'locationRunning',
              'usageAccess',
              'overlay',
              'healthAvailable',
              'background',
              'connectSupported',
              'automatic',
            ].contains(v.key),
      )) {
        return;
      }
      final unlocked =
          data['grants']?['health']?['allowed'] == true &&
          data['grants']?['health']?['locked'] == false;
      final batch = await native('collect', {
        'body': unlocked,
        if (status['during'] == true && status['usage'] == true)
          'windows': usageWindows(),
      });
      if (!active) return;
      final signals = (jsonDecode(batch['signals'] ?? '{}') as Json).values
          .cast<Json>();
      final changes = <Json>[];
      for (final m in [...rows(batch['items']), ...signals]) {
        final Json v = m['entry'];
        if (!unlocked &&
            v['kind'] != 'usage' &&
            v['kind'] != 'event' &&
            v['kind'] != 'place') {
          continue;
        }
        final external = m['external'].toString();
        final proof = sha256.convert(utf8.encode(jsonEncode(m))).toString();
        if (await LedgerApi.storage.read(
              key: 'daily.import/$owner/$external',
            ) ==
            proof) {
          continue;
        }
        changes.add({...m, 'token': proof});
      }
      for (int i = 0; i < changes.length && active; i += 50) {
        final part = changes.skip(i).take(50).toList();
        await room.call('sync', {...params, 'changes': part});
        if (!active) return;
        for (final x in part) {
          await LedgerApi.storage.write(
            key: 'daily.import/$owner/${x['external']}',
            value: x['token'],
          );
        }
      }
      if (active && changes.isNotEmpty) await load();
    } on MissingPluginException {
      return;
    } catch (e) {
      if (active && e is ApiFailure && !e.network) error = reason(e);
    } finally {
      importing = false;
      draw();
    }
  }

  Future<void> water() async {
    final stamp = DateTime.now().toUtc().toIso8601String();
    final amount = number(goals['waterQuick']);
    await add({
      'health': {
        'type': 'water',
        'source': 'manual',
        'at': stamp,
        'end': stamp,
        'zone': zone,
        'value': amount > 0 ? amount : 250,
        'name': 'Water',
        'unit': 'ml',
        'mode': 'override',
        'external': requestKey(),
      },
    });
    unawaited(_wellbeing.logged('water'));
    message(t('Water logged', 'تم تسجيل الماء'));
  }

  Future<void> beginFocus() async {
    if (!active) return;
    if (data.isEmpty) return;
    final minutes = _suggestedMinutes;
    _suggestedMinutes = null;
    final a = data['focus'];
    if (a == null ||
        ['focus', 'break', 'long break'].contains(a['timer']['phase'])) {
      select('Mind');
      return;
    }
    final plan = a['timer']['plan'] as Json;
    final pick = await _chooseFocusDuration(
      context,
      minutes ?? number(plan['work']).toInt(),
    );
    if (pick == null || !active) return;
    final response = await api.post('v1/mind/timer', {
      'command': 'start',
      'plan': {...plan, 'rounds': 1, 'work': pick},
      'version': a['version'],
    });
    if (!active) return;
    if (response['timer'] is Json) {
      data['focus'] = response;
      quietFocusChange(response);
    }
    select('Mind');
    _focusView.currentState?.run(
      () => _focusView.currentState!.timerCommand(''),
    );
  }

  void quickLink() {
    takeMomentsJump();
    if (!active || data.isEmpty) return;
    if (_suggestedMinutes != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active && _suggestedMinutes != null) unawaited(run(beginFocus));
      });
    }
    if (_dailyIntent.value.isEmpty) return;
    final intent = _dailyIntent.value;
    _dailyIntent.value = '';
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!active) return;
      switch (intent) {
        case 'Focus':
        case 'Timer':
          _clockSetup[api] = {'mode': intent};
          select('Mind');
        case 'Limits':
          selectedLimitGroup = _widgetLimitGroup[api];
          _widgetLimitGroup[api] = null;
          if (tab == 'Limits') {
            draw();
            unawaited(run(refreshLimits));
          } else {
            select('Limits');
          }
        case 'Water':
        case 'Meal':
        case 'Meditation':
        case 'Weight':
        case 'Steps':
        case 'Sleep':
        case 'Routine':
          select('Body');
        case 'Quiet':
          unawaited(quietPeriods());
        case 'Usage':
          metric = intent == 'Usage' ? 'screen' : intent.toLowerCase();
          select('Insights');
        case 'Moments':
          select('Moments');
        case 'Planner':
          select('Planner');
        default:
          select('Today');
      }
    });
    draw();
  }

  void select(String name) {
    if (!active || tab == name) return;
    if (name == 'Body') {
      api.openHealth?.call();
      return;
    }
    if (!_dailyTabs.containsKey(name)) return;
    if (name == 'Limits') unawaited(run(refreshLimits));
    if (name == 'Planner') unawaited(loadWorkLinks());
    if (tab == 'Planner') {
      rememberGrid();
      tasksDrawer = false;
      linkGeneration++;
      workLinks = [];
      linkExpires?.cancel();
      planEdgeTimer?.cancel();
    }
    final protect = tab == 'Body' || tab == 'Mind';
    if (protect) {
      data = {};
      deadline?.cancel();
    }
    if (name != 'Moments') momentsDay = '';
    tab = name;
    _placesSnapshot = null;

    if (room.grant['pinEnabled'] != true) {
      room.api.rememberSection('daily', tab);
    }
    draw();
    if (protect || name == 'Insights' || name == 'Today') {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active) unawaited(run(load));
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final tabs = _dyLayout(opts['tabs'], _dailyTabs.keys, all: true);
    final primary = windowsClient
        ? tabs
        : ['Today', 'Planner', 'Mind', 'Limits', 'More'];
    final colors = Theme.of(context).colorScheme;
    final theme = opts['theme'] ?? 'system';
    final light =
        theme == 'light' ||
        theme == 'system' && colors.brightness == Brightness.light;
    final palette =
        ColorScheme.fromSeed(
          seedColor: const Color(0xff919aff),
          brightness: light ? Brightness.light : Brightness.dark,
        ).copyWith(
          surface: light
              ? const Color(0xfff4f7fa)
              : theme == 'AMOLED'
              ? Colors.black
              : const Color(0xff0b1526),
        );
    return Listener(
      onPointerDown: (_) => _wellbeing.interaction(),
      child: Theme(
        data: Theme.of(context).copyWith(
          colorScheme: palette,
          scaffoldBackgroundColor: palette.surface,
          cardColor: light ? Colors.white : const Color(0xff172237),
          visualDensity: opts['density'] == 'compact'
              ? VisualDensity.compact
              : VisualDensity.standard,
        ),
        child: Builder(
          builder: (ctx) => PopScope(
            canPop: false,
            child: workspacePage(
              workspace: 'daily',
              reading: tab == 'Places' || tab == 'Moments' || tab == 'Today',
              appBar: AppBar(
                automaticallyImplyLeading: false,
                titleSpacing: 12,
                title: Row(
                  children: [
                    appIcon('daily', size: 26),
                    gapX(7),
                    Flexible(
                      child: Text(
                        _t('Daily'),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                  ],
                ),
                bottom: appUpdate(ctx),
                actions: [
                  ...appActions(ctx),
                  IconButton(
                    tooltip: 'Daily settings',
                    onPressed: dailySettings,
                    icon: const Icon(Icons.settings_outlined),
                  ),
                ],
              ),
              bottomNavigationBar: appDock(
                room.widget.exit,
                NavigationBar(
                  height: 66,
                  selectedIndex: primary.contains(tab)
                      ? primary.indexOf(tab)
                      : primary.length - 1,
                  onDestinationSelected: (i) async {
                    if (primary[i] != 'More') {
                      select(primary[i]);
                      return;
                    }
                    final next = await showModalBottomSheet<String>(
                      context: ctx,
                      builder: (sheet) => SafeArea(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            for (final k in tabs.where(
                              (k) => !primary.contains(k),
                            ))
                              ListTile(
                                leading: Icon(_dailyTabs[k]),
                                title: Text(_dy(k)),
                                onTap: () => Navigator.pop(sheet, k),
                              ),
                          ],
                        ),
                      ),
                    );
                    if (next != null) select(next);
                  },
                  labelBehavior: MediaQuery.sizeOf(ctx).width < 400
                      ? NavigationDestinationLabelBehavior.onlyShowSelected
                      : NavigationDestinationLabelBehavior.alwaysShow,
                  destinations: [
                    for (final k in primary)
                      NavigationDestination(
                        icon: Icon(_dailyTabs[k] ?? Icons.more_horiz, size: 22),
                        label:
                            const {
                              'Body': 'Health',
                              'Planner': 'Timeline',
                              'Mind': 'Focus',
                            }[k] ??
                            _dy(k),
                      ),
                  ],
                ),
              ),
              body: SafeArea(
                top: false,
                child: Column(
                  children: [
                    if (error.isNotEmpty || pending.isNotEmpty)
                      ListTile(
                        dense: true,
                        title: Text(
                          error.isNotEmpty
                              ? error
                              : '${pending.length}  ·  ${t("Saved on this device", "محفوظ على هذا الجهاز")}',
                          maxLines: 3,
                        ),
                        trailing: IconButton(
                          icon: const Icon(Icons.sync),
                          onPressed: () => run(sync),
                        ),
                        onLongPress: pending.isEmpty || sending
                            ? null
                            : () => run(() async {
                                if (await confirm(
                                  context,
                                  'Discard first pending change?',
                                  'Only discard if you no longer need it.',
                                  proceed: 'Discard',
                                )) {
                                  pending.removeAt(0);
                                  await persist();
                                  await sync();
                                }
                              }),
                      ),
                    if (sending) const LinearProgressIndicator(minHeight: 2),
                    ?runningRoutine(),
                    Expanded(
                      child: data.isEmpty
                          ? Center(
                              child: error.isEmpty
                                  ? const CircularProgressIndicator()
                                  : TextButton(
                                      onPressed: () => run(load),
                                      child: Text(_t('Retry')),
                                    ),
                            )
                          : switch (tab) {
                              'Moments' => LifeProgress(
                                api,
                                key: ValueKey('moment-$momentsDay'),
                                health: false,
                                unsent: pending.length,
                                sync: () => run(sync),
                                zone: zone,
                                archive: true,
                                initialDay: momentsDay,
                              ),
                              'Mind' => _FocusAndWellbeing(
                                key: _focusView,
                                api: api,
                                focusChanged: (current) {
                                  quietFocusChange(current);
                                  if (active &&
                                      (data['focus'] == null ||
                                          current['timer']?['awaitingJoin'] ==
                                              true)) {
                                    unawaited(run(load));
                                  }
                                },
                                focusTools: focusInbox,
                                profiles: data['focus'] == null
                                    ? const []
                                    : items
                                          .where(
                                            (x) => [
                                              'focus-log',
                                              'profile',
                                              'rule',
                                            ].contains(x['kind']),
                                          )
                                          .toList(),
                                reflections: items
                                    .where(
                                      (x) =>
                                          x['kind'] == 'reflection' &&
                                          x['owned'] == true,
                                    )
                                    .toList(),
                                logout: room.widget.logout,
                                clear: room.widget.clear,
                              ),
                              _ => RefreshIndicator(
                                onRefresh: () {
                                  _routeRevision++;
                                  return run(sync);
                                },
                                child: Align(
                                  alignment: Alignment.topCenter,
                                  child: ConstrainedBox(
                                    constraints: BoxConstraints(
                                      maxWidth: windowsClient && tab != 'Places'
                                          ? 1380
                                          : double.infinity,
                                    ),
                                    child: SectionList(
                                      section: 'daily/$tab',
                                      physics:
                                          const AlwaysScrollableScrollPhysics(),
                                      padding:
                                          tab == 'Planner' || tab == 'Insights'
                                          ? EdgeInsets.symmetric(
                                              horizontal: windowsClient
                                                  ? 24
                                                  : 16,
                                              vertical: 14,
                                            )
                                          : const EdgeInsets.only(bottom: 28),
                                      children: tab == 'Limits'
                                          ? limitsPage(ctx)
                                          : tab == 'Planner'
                                          ? planner(ctx)
                                          : tab == 'Insights'
                                          ? [timeReview(), ...insights(ctx)]
                                          : tab == 'Places'
                                          ? [
                                              placeReport(
                                                _healthDate(DateTime.now()),
                                              ),
                                            ]
                                          : today(ctx),
                                    ),
                                  ),
                                ),
                              ),
                            },
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
