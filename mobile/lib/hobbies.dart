import 'dart:async';
import 'dart:io' show File, Platform, WebSocket;

import 'package:path_provider/path_provider.dart';
import 'package:http/http.dart' as http;
import 'package:crypto/crypto.dart' show sha256;
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_windows/webview_flutter_windows.dart' as edge;

import 'dart:typed_data' show Endian;
import 'dart:convert';
import 'dart:math' as math;

import 'app_material.dart';
import 'native_controls.dart';

import 'package:flutter/foundation.dart' show Factory;
import 'package:flutter/gestures.dart'
    show EagerGestureRecognizer, OneSequenceGestureRecognizer;
import 'package:flutter/services.dart';

import 'api.dart';
import 'experience_book.dart';
import 'content_packs.dart';
import 'atlas.dart' show AtlasScreen;
import 'main.dart'
    show
        OptionalPinFields,
        appDock,
        workspacePage,
        appUpdate,
        appActions,
        appIcon,
        reason,
        section,
        heading,
        headline,
        labelStyle,
        muted,
        mint,
        amber,
        coral,
        notice,
        day,
        gap,
        actionButton,
        input,
        rows,
        pick,
        options;
import 'music.dart' show privateSheet;
part 'hobby_arena.dart';
part 'hobby_practice.dart';
part 'campaigns.dart';
part 'campaign_archive.dart';
part 'campaign_packs.dart';
part 'campaign_chapters.dart';

// Old offline packs are outside the regular content cache. Remove just this file.
Future<void> removeRetiredGamePack() async {
  try {
    final root = await getApplicationSupportDirectory();
    final file = File('${root.path}/cc0-chess-pack.json');
    if (await file.exists()) await file.delete();
  } catch (_) {
    // Cleanup must not block launch. A locked file can be retried next time.
  }
}

class HobbiesScreen extends StatefulWidget {
  const HobbiesScreen({
    super.key,
    required this.api,
    required this.exit,
    required this.logout,
    this.visible = true,
    this.clear,
  });
  final bool visible;
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  State<HobbiesScreen> createState() => _HobbiesState();
}

const _tabs = ['Home', 'Explore', 'Challenges', 'Stats'];
const _historicalMaps = 'Historical maps';
const _rooms = [
  'Morse',
  'Cognitive lab',
  'Practice log',
  _historicalMaps,
  'Campaigns',
];

class _HobbiesState extends State<HobbiesScreen> with WidgetsBindingObserver {
  String view = 'Loading', error = '', tab = _tabs.first;
  Json grant = {}, auth = {}, data = {};
  bool checking = false, sending = false;
  int epoch = 0, checked = 0;
  var practice = GlobalKey<_PracticeState>();
  String parentTab = _tabs.first;

  void redrawPractice() =>
      setState(() => practice = GlobalKey<_PracticeState>());
  bool immersive = false;
  void setImmersive(bool value) {
    if (mounted && value != immersive) setState(() => immersive = value);
  }

  static const appId = 'hobbies';
  static const appName = 'Games';

  void showRoom(String name) {
    immersive = false;
    if (_tabs.contains(tab)) parentTab = tab;
    if (_tabs.contains(name) && grant['pinEnabled'] != true) {
      widget.api.rememberSection(appId, name);
    }
    setState(() => tab = name);
  }

  void returnToPractice() {
    if (!widget.visible || !active) return;
    if (_rooms.contains(tab)) {
      showRoom(parentTab);
    } else {
      practice.currentState?.back();
    }
  }

  Json progress = {};
  List<Json> log = [], pending = [];
  List<Json>? courseHistory;
  Timer? timer;
  int get now => DateTime.now().millisecondsSinceEpoch;
  bool get active => mounted && view == 'Open' && widget.api.token.isNotEmpty;
  Future<Json> call(String op, [Json? data]) =>
      widget.api.post('v1/$appId/$op', data ?? {});
  void draw() {
    if (mounted) setState(() {});
  }

  Future<void> run(Future<void> Function() task) async {
    final version = epoch;
    try {
      error = '';
      await task();
    } catch (e) {
      if (!mounted || (version != epoch && view != 'Loading')) return;
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && [403, 423].contains(e.code) && active) {
        await lock();
        return;
      }
      error = reason(e);
      draw();
    }
  }

  VoidCallback? stopNotices;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(run(start));
    timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!active) return;
      if (expired) {
        unawaited(lock());
        return;
      }
      if (!checking &&
          now - checked > 15000 &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(run(check));
      }
    });
  }

  @override
  void didUpdateWidget(HobbiesScreen old) {
    super.didUpdateWidget(old);
    if (old.visible &&
        !widget.visible &&
        grant['pinEnabled'] == true &&
        active) {
      unawaited(lock());
    }
    if (!old.visible && widget.visible && active) {
      unawaited(run(check));
    }
  }

  bool get expired =>
      DateTime.tryParse(grant['expiresAt'] ?? '')?.isBefore(DateTime.now()) ??
      true;
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (active && state == AppLifecycleState.resumed) {
      unawaited(run(expired ? lock : check));
    }
  }

  Future<void> start() async {
    ++epoch;
    final version = epoch;
    view = 'Loading';
    auth = {};
    log = [];
    pending = [];
    courseHistory = null;
    immersive = false;
    tab = parentTab = _tabs.first;
    practice = GlobalKey<_PracticeState>();
    draw();
    data = await ContentPacks.of(widget.api).games();
    final fresh = await widget.api.enterLibrary(
      'hobbies',
      () => call('access'),
    );
    if (!mounted || version != epoch) return;
    checked = now;
    grant = fresh;
    if (fresh['pinEnabled'] != true) {
      final prior = widget.api.lastSection('hobbies', _tabs.first);
      if (_tabs.contains(prior)) {
        tab = parentTab = prior;
      }
    }
    view = fresh['locked'] == true ? 'Locked' : 'Open';
    draw();
    stopNotices?.call();
    stopNotices = widget.api.listenNotices(appId, (n) {
      if (active && n['event'] == 'games-turn') {
        showRoom('Home');
        widget.api.libraryJump = {
          'app': 'hobbies',
          'kind': 'game',
          'id': 'Household table',
        };
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (active) practice.currentState?.openActivity();
        });
      }
      if (active && n['event'] == 'historical-maps') showRoom(_historicalMaps);
      if (active && n['event'] == 'practice-due') {
        showRoom('Challenges');
      }
    });
    if (active && fresh['localIndex'] == null) {
      unawaited(
        widget.api.saveShelf('hobbies', fresh, {'available': 'Campaigns'}),
      );
      await sync();
    } else if (active) {
      showRoom('Campaigns');
    }
  }

  Future<void> check() async {
    if (!active || checking) return;
    checking = true;
    checked = now;
    final stamp = epoch;
    try {
      final info = await call('access');
      if (!active || stamp != epoch) return;
      if (info['locked'] == true ||
          info['pinEnabled'] != grant['pinEnabled'] ||
          info['member'] != grant['member'] ||
          info['restricted'] != grant['restricted']) {
        await widget.api.forgetShelf('hobbies');
        await lock();
        return;
      }
      grant = info;
      if (pending.isNotEmpty) await sync();
    } on ApiFailure catch (e) {
      if (!e.network) rethrow;
    } finally {
      checking = false;
    }
  }

  Future<void> lock() async {
    if (!active) return;
    epoch++;
    if (widget.visible) {
      widget.clear?.call();
    }
    unawaited(widget.api.forgetShelf('hobbies'));
    view = 'Locked';
    auth = {};
    log = [];
    pending = [];
    courseHistory = null;
    error = '';
    draw();
    try {
      await call('lock');
    } catch (_) {}
    if (mounted && grant['pinEnabled'] != true) await run(start);
  }

  @override
  void dispose() {
    stopNotices?.call();
    timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    if (grant['pinEnabled'] == true) {
      unawaited(call('lock').then<void>((_) {}).catchError((_) {}));
    }
    super.dispose();
  }

  Future<void> pin() async {
    final choice = OptionalPinFields();
    final d = <String, dynamic>{};
    bool changed = false;
    await privateSheet(
      context,
      'Games PIN',
      (draw) => [
        ...choice.fields(d, draw, enabled: grant['pinEnabled'] == true),
        input(d, 'currentPassword', 'Current password', secret: true),
        input(d, 'code', 'Authenticator or recovery code', optional: true),
      ],
      () async {
        await call('pin', choice.payload(d));
        changed = true;
      },
    );
    if (mounted && changed) await start();
  }

  Widget gameMenu() => PopupMenuButton<String>(
    tooltip: 'Game options',
    onSelected: (value) {
      if (value == 'lock') {
        unawaited(run(lock));
      } else if (value == 'campaigns') {
        showRoom('Campaigns');
      } else if (value == 'history') {
        showRoom('Practice log');
      }
    },
    itemBuilder: (_) => [
      if (tab != 'Campaigns')
        const PopupMenuItem(value: 'campaigns', child: Text('Campaigns')),
      if (tab != 'Practice log')
        const PopupMenuItem(
          value: 'history',
          child: ListTile(
            contentPadding: EdgeInsets.zero,
            leading: Icon(Icons.history_rounded),
            title: Text('Practice log'),
          ),
        ),
      if (grant['pinEnabled'] == true)
        const PopupMenuItem(
          value: 'lock',
          child: ListTile(
            contentPadding: EdgeInsets.zero,
            leading: Icon(Icons.lock_outline),
            title: Text('Lock Games'),
          ),
        ),
    ],
  );

  Widget roomTitle(BuildContext context) {
    final room = active && _rooms.contains(tab);
    final name = tab == _historicalMaps
        ? 'Geography'
        : room
        ? tab
        : appName;
    return Row(
      children: [
        if (!room && MediaQuery.sizeOf(context).width >= 375) ...[
          appIcon(appId, size: 32),
          const SizedBox(width: 10),
        ],
        Flexible(
          child: Text(
            name,
            style: const TextStyle(
              fontSize: 20,
              fontWeight: FontWeight.w700,
              letterSpacing: -.55,
            ),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ],
    );
  }

  void record(
    String topic,
    String drill,
    int correct,
    int total,
    int level,
    int millis,
    String review, {
    String? input,
    String? signal,
    bool timed = false,
  }) {
    if (!active) return;
    final entry = <String, dynamic>{
      'topic': topic,
      'drill': drill,
      'id': requestKey(),
      'at': now,
      'correct': correct,
      'total': total,
      'level': level,
      'millis': millis.clamp(0, 86400000),
      'review': review,
      'signal': ?signal,
      if (timed) 'timed': true,
      if (input != null) ...{'input': input, 'sameSession': true},
    };
    pending.add(entry);
    if (drill == 'Koch quiz') courseHistory?.insert(0, entry);
    log = [entry, ...log];
    draw();
    unawaited(run(sync));
  }

  Future<void> sync() async {
    if (sending || !active) return;
    sending = true;
    final stamp = epoch;
    try {
      do {
        final item = pending.firstOrNull;
        final fresh = await call(
          'practice',
          item == null ? {} : {'action': 'record', 'attempt': item},
        );
        if (stamp != epoch || !active) return;
        if (item != null) pending.remove(item);
        if (fresh['course'] != null) {
          courseHistory = [
            ...pending.reversed.where((e) => e['drill'] == 'Koch quiz'),
            ...rows(fresh['course']),
          ];
        }
        progress = fresh['progress'] ?? {};
        log = [...pending.reversed, ...rows(fresh['attempts'])];
        draw();
      } while (pending.isNotEmpty);
    } finally {
      sending = false;
    }
  }

  Widget history() {
    final days = log
        .map((e) => day(DateTime.fromMillisecondsSinceEpoch(e['at'])))
        .toSet();
    int streak = 0;
    var date = DateTime.now();
    if (!days.contains(day(date))) {
      date = date.subtract(const Duration(days: 1));
    }
    while (days.contains(day(date))) {
      streak++;
      date = date.subtract(const Duration(days: 1));
    }
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        section('Practice log', [
          Text('$streak day streak', style: headline),
          const SizedBox(height: 8),
          if (log.isEmpty)
            const Text('Complete a lesson or exercise to see your history.')
          else
            Text(
              '${log.length} sessions on ${days.length} ${days.length == 1 ? 'day' : 'days'}',
              style: muted,
            ),
        ], artwork: 'hobbies'),
        for (final name in log.map((e) => e['drill'] as String).toSet())
          Builder(
            builder: (_) {
              final list = log.where((e) => e['drill'] == name).toList();
              int percent(Json a) => (100 * a['correct'] / a['total']).round();
              return ExpansionTile(
                title: Text(name),
                subtitle: Text(
                  'Best ${list.map(percent).reduce(math.max)}%  ·  Latest ${list.take(5).map((v) => "${percent(v)}%").join("  ")}',
                ),
                children: [
                  for (final a in list.take(30))
                    ListTile(
                      title: Text(
                        "${day(DateTime.fromMillisecondsSinceEpoch(a['at']))}  ·  ${a['correct']}/${a['total']}  ·  ${a['millis']} ms",
                      ),
                      subtitle: Text(
                        'Level ${a['level']}  ${a['review']}${a["input"] == null ? "" : " · ${a["input"]} · ${a["timed"] == true ? "timed" : "untimed"}"}',
                      ),
                    ),
                ],
              );
            },
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !widget.visible,
    onPopInvokedWithResult: (didPop, _) {
      if (!didPop) returnToPractice();
    },
    child: workspacePage(
      workspace: 'hobbies',
      reading: immersive,
      desktopTitle: active && _rooms.contains(tab)
          ? (tab == _historicalMaps ? 'Geography' : tab)
          : null,
      hideRail: immersive && active,
      appBar: immersive && active
          ? null
          : AppBar(
              bottom: appUpdate(context),
              automaticallyImplyLeading: false,
              leading: active && _rooms.contains(tab)
                  ? BackButton(onPressed: returnToPractice)
                  : null,
              titleSpacing: active && _rooms.contains(tab) ? 0 : 12,
              title: roomTitle(context),
              actions: [
                if (active)
                  ValueListenableBuilder<int>(
                    valueListenable: widget.api.wireUnread,
                    builder: (_, count, child) => IconButton(
                      tooltip: 'Morse chat',
                      onPressed: () {
                        widget.api.wireOpen.value = 'chat';
                      },
                      icon: Badge(
                        isLabelVisible: count > 0,
                        label: Text('$count'),
                        child: const Icon(Icons.forum_outlined),
                      ),
                    ),
                  ),
                if (active) gameMenu(),
                ...appActions(context),
              ],
            ),
      body: SafeArea(
        child: Column(
          children: [
            if (error.isNotEmpty)
              ListTile(
                title: Text(error, style: TextStyle(color: coral)),
                trailing: TextButton(
                  onPressed: () {
                    error = '';
                    draw();
                    if (!active) {
                      unawaited(run(start));
                    } else {
                      unawaited(run(sync));
                    }
                  },
                  child: const Text('Retry'),
                ),
              ),
            if (active)
              Expanded(
                child: IndexedStack(
                  index: _rooms.indexOf(tab) + 1,
                  children: [
                    TickerMode(
                      enabled: widget.visible && !_rooms.contains(tab),
                      child: _Practice(
                        key: practice,
                        room: this,
                        visible: widget.visible && !_rooms.contains(tab),
                        page: _rooms.contains(tab) ? parentTab : tab,
                        log: log,
                        progress: progress,
                      ),
                    ),
                    if (tab == _rooms[0])
                      _Exercises(room: this, morse: true)
                    else
                      const SizedBox.shrink(),
                    if (tab == _rooms[1])
                      _Exercises(room: this, morse: false)
                    else
                      const SizedBox.shrink(),
                    if (tab == _rooms[2])
                      Center(
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 865),
                          child: history(),
                        ),
                      )
                    else
                      const SizedBox.shrink(),
                    if (tab == _historicalMaps)
                      AtlasScreen(
                        api: widget.api,
                        exit: () async => returnToPractice(),
                        logout: widget.logout,
                        clear: widget.clear,
                      )
                    else
                      const SizedBox.shrink(),
                    if (tab == 'Campaigns')
                      _Campaigns(this)
                    else
                      const SizedBox.shrink(),
                  ],
                ),
              )
            else if (view == 'Locked')
              Expanded(
                child: ListView(
                  padding: const EdgeInsets.all(22),
                  children: [
                    input(
                      auth,
                      'pin',
                      '$appName PIN',
                      keyboard: TextInputType.number,
                      secret: true,
                    ),
                    actionButton(
                      'Unlock $appName',
                      Icons.lock_open,
                      () => run(() async {
                        await call('unlock', auth);
                        if (mounted) await start();
                      }),
                    ),
                    TextButton(
                      onPressed: () => run(pin),
                      child: const Text('Change PIN'),
                    ),
                  ],
                ),
              )
            else if (error.isEmpty)
              const Expanded(child: Center(child: CircularProgressIndicator())),
          ],
        ),
      ),
      bottomNavigationBar:
          !widget.visible || (!Platform.isWindows && immersive && active)
          ? null
          : appDock(
              widget.exit,
              active
                  ? NavigationBar(
                      height: 66,
                      selectedIndex: _tabs.indexOf(
                        _tabs.contains(tab) ? tab : parentTab,
                      ),
                      labelBehavior:
                          NavigationDestinationLabelBehavior.onlyShowSelected,
                      onDestinationSelected: (i) {
                        if (tab == _tabs[i]) {
                          practice.currentState?.go();
                        } else {
                          showRoom(_tabs[i]);
                        }
                      },
                      destinations: const [
                        NavigationDestination(
                          icon: Icon(Icons.home_outlined),
                          selectedIcon: Icon(Icons.home_rounded),
                          label: 'Home',
                        ),
                        NavigationDestination(
                          icon: Icon(Icons.explore_outlined),
                          selectedIcon: Icon(Icons.explore_rounded),
                          label: 'Explore',
                        ),
                        NavigationDestination(
                          icon: Icon(Icons.emoji_events_outlined),
                          selectedIcon: Icon(Icons.emoji_events_rounded),
                          label: 'Challenges',
                        ),
                        NavigationDestination(
                          icon: Icon(Icons.insights),
                          label: 'Stats',
                        ),
                      ],
                    )
                  : null,
            ),
    ),
  );
}
