part of 'main.dart';

const _mindPlatform = MethodChannel('lifeos/mind');

class _FocusAndWellbeing extends StatefulWidget {
  const _FocusAndWellbeing({
    super.key,
    required this.api,
    required this.logout,
    required this.clear,
    this.wellbeing = false,
    this.focusChanged,
    this.focusTools,
    this.profiles = const [],
    this.reflections = const [],
  });
  final bool wellbeing;
  final ValueChanged<Json>? focusChanged;
  final Widget Function(String)? focusTools;
  final List<Json> reflections, profiles;
  final LedgerApi api;
  final Future<void> Function() logout;
  final VoidCallback? clear;
  @override
  State<_FocusAndWellbeing> createState() => _FocusAndWellbeingState();
}

class _FocusAndWellbeingState extends State<_FocusAndWellbeing>
    with WidgetsBindingObserver {
  String skipScheduledMusic = '';
  String journalSearch = '';
  _VoiceDraft? voiceDraft;
  String clockMode = 'Focus',
      clockActivity = 'Work',
      clockLink = '',
      clockBlock = '',
      clockTask = '';
  int? clockMinutes;
  Json? localClock;
  Json clockChoices = {};
  Json grant = {}, subGrant = {}, authForm = {}, timerState = {}, plan = {};
  List<Json> records = [], journal = [], history = [];
  String view = 'loading',
      tab = 'Focus',
      error = '',
      practice = 'Guided',
      metric = 'Mood';
  bool expanded = false,
      notify = false,
      stopped = false,
      reduce = false,
      vibrate = false,
      posting = false,
      checking = false;
  int generation = 0,
      journalRev = 0,
      timerVersion = 0,
      offset = 0,
      practiceMinutes = 5,
      began = 0,
      prevCue = -1,
      last = 0;
  Timer? pulse;
  LedgerApi get api => widget.api;
  int get nowMs => DateTime.now().millisecondsSinceEpoch;
  bool get active =>
      mounted && !stopped && view == 'open' && api.token.isNotEmpty;
  bool get writing => active && tab == 'Journal' && subGrant['locked'] == false;
  void redraw() {
    if (mounted && !stopped) setState(() {});
  }

  Future<Json> call(String op, [Json? data, bool nested = false]) =>
      api.post('v1/${nested ? 'mind-journal' : 'mind'}/$op', data ?? {});
  Future<void> run(Future<void> Function() task) async {
    final rev = generation;
    try {
      error = '';
      await task();
    } catch (e) {
      if (!mounted || rev != generation) return;
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && [403, 423].contains(e.code) && active) {
        await shutdown();
        return;
      }
      error = reason(e);
      redraw();
    }
  }

  @override
  void initState() {
    super.initState();
    if (widget.wellbeing) tab = "Mood";
    WidgetsBinding.instance.addObserver(this);
    unawaited(run(start));
    pulse = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!active) return;
      if (expired(grant)) {
        unawaited(shutdown());
        return;
      }
      if (writing && expired(subGrant)) {
        closeJournal();
        redraw();
      }
      if (began > 0) practiceTick();
      if (tab == 'Focus' || began > 0) redraw();
      final due =
          timerState.isNotEmpty &&
          timerRunning &&
          timerState['pausedAt'] == 0 &&
          timerState['end'] <= nowMs + offset;
      if (!checking && !posting && nowMs - last >= (due ? 1500 : 12000)) {
        unawaited(run(check));
      }
    });
  }

  bool expired(Json g) =>
      DateTime.tryParse(g['expiresAt'] ?? '')?.isBefore(DateTime.now()) ?? true;
  Future<void> start() async {
    final rev = ++generation;
    view = 'loading';
    authForm = {};
    error = '';
    redraw();
    if (!alongsideFinance(context)) await api.post('v1/security/lock', {});
    final data = await call('access');
    if (!mounted || rev != generation) return;
    grant = data;
    if (data['locked'] == true) {
      view = 'locked';
      redraw();
      return;
    }
    view = 'open';
    try {
      notify = await _mindPlatform.invokeMethod<bool>('status') ?? false;
    } on PlatformException {
      notify = false;
    } on MissingPluginException {
      notify = false;
    }
    if (!mounted || !active || rev != generation) return;
    reduce = MediaQuery.disableAnimationsOf(context);
    await restoreClock();
    if (!active) return;
    await Future.wait([timerCommand(''), loadRecords()]);
    redraw();
  }

  Future<void> check() async {
    if (!active || checking || posting) return;
    last = nowMs;
    checking = true;
    final rev = generation;
    try {
      final next = await call('access');
      if (!active || rev != generation) return;
      if (next['member'] != grant['member'] ||
          next['device'] != grant['device'] ||
          next['locked'] == true ||
          next['pinEnabled'] != grant['pinEnabled']) {
        await shutdown();
        return;
      }
      grant = next;
      if (writing) {
        final current = journalRev;
        final fresh = await call('access', {}, true);
        if (!active || rev != generation) return;
        if (current == journalRev &&
            (fresh['locked'] == true ||
                fresh['pinEnabled'] != subGrant['pinEnabled'])) {
          closeJournal();
        }
      }
      await timerCommand('');
    } on ApiFailure catch (e) {
      if (!e.network) rethrow;
    } finally {
      checking = false;
    }
  }

  void hideSheets() {
    if (widget.clear != null) {
      widget.clear!();
    } else {
      Navigator.of(context).popUntil((r) => r.isFirst);
    }
  }

  void closeJournal({bool hide = true}) {
    journalRev++;
    journalSearch = '';
    voiceDraft?.interrupt(close: true);
    if (subGrant['pinEnabled'] == true) {
      unawaited(call('lock', {}, true).then<void>((_) {}).catchError((_) {}));
    }
    subGrant = {};
    journal = [];
    authForm = {};
    if (tab == 'Journal') tab = widget.wellbeing ? 'Mood' : 'Focus';
    if (hide) hideSheets();
  }

  Future<void> shutdown() async {
    if (!active) return;
    generation++;
    closeJournal();
    view = 'locked';
    timerState = {};
    plan = {};
    history = [];
    records = [];
    timerVersion = 0;
    began = 0;
    expanded = false;
    tab = widget.wellbeing ? 'Mood' : 'Focus';
    error = '';
    redraw();
    try {
      await call('lock');
    } on Object {
      /* The screen remains locked when disconnected. */
    }
    if (mounted && grant['pinEnabled'] != true) await run(start);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!active) return;
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden ||
        state == AppLifecycleState.detached) {
      voiceDraft?.interrupt();
    }
    if (state == AppLifecycleState.resumed) {
      unawaited(run(check));
    }
  }

  @override
  void dispose() {
    voiceDraft?.interrupt(close: true);
    stopped = true;
    generation++;
    pulse?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    if (grant['pinEnabled'] == true || subGrant['pinEnabled'] == true) {
      unawaited(call('lock').then<void>((_) {}).catchError((_) {}));
    }
    super.dispose();
  }

  Future<void> selectTab(String next) async {
    if (!active || tab == next) return;
    if (tab == 'Journal') closeJournal(hide: false);
    tab = next;
    expanded = false;
    began = 0;
    error = '';
    redraw();
    if (next == 'Journal') await openJournal();
  }

  Future<void> openJournal() async {
    final stamp = ++journalRev;
    journalSearch = '';
    voiceDraft?.interrupt(close: true);
    journal = [];
    subGrant = {};
    authForm = {};
    redraw();
    final data = await call('access', {}, true);
    if (!active || stamp != journalRev || tab != 'Journal') return;
    subGrant = data;
    redraw();
    if (writing) await loadRecords(true);
  }

  Future<void> loadRecords([bool nested = false]) async {
    final rev = generation, stamp = journalRev;
    final all = <Json>[];
    String cursor = '';
    do {
      final data = await call('list', {'cursor': cursor}, nested);
      if (!active ||
          rev != generation ||
          nested && (stamp != journalRev || !writing)) {
        return;
      }
      all.addAll(rows(data['items']));
      cursor = data['nextCursor'] ?? '';
    } while (cursor.isNotEmpty);
    all.sort((a, b) => (b['data']['at'] as int).compareTo(a['data']['at']));
    if (nested) {
      journal = all;
    } else {
      records = all;
    }
    redraw();
  }

  Future<void> saveRecord(
    Json data, {
    Json? row,
    bool nested = false,
    String? voice,
    bool removeVoice = false,
  }) async {
    if (!active || nested && !writing) return;
    final rev = generation, stamp = journalRev;
    final added = await call('save', {
      'entry': data,
      if (nested && voice != null) 'voice': voice,
      if (nested && removeVoice) 'removeVoice': true,
      'version': row?['version'] ?? 0,
      'id': ?row?['id'],
    }, nested);
    if (!active ||
        rev != generation ||
        nested && (stamp != journalRev || !writing)) {
      return;
    }
    final list = nested ? journal : records;
    list.removeWhere((r) => r['id'] == added['id']);
    list.insert(0, added);
    list.sort((a, b) => (b['data']['at'] as int).compareTo(a['data']['at']));
    redraw();
  }

  Future<void> removeRecord(Json row, {bool nested = false}) async {
    if (!await confirm(
          context,
          'Delete this entry?',
          'This cannot be undone.',
        ) ||
        !active ||
        nested && !writing) {
      return;
    }
    await call('erase', {
      'id': row['id'],
      'version': row['version'],
      'confirm': true,
    }, nested);
    (nested ? journal : records).removeWhere((r) => r['id'] == row['id']);
    redraw();
  }

  List<Widget> unlock(bool nested) {
    final name = nested ? 'Journal' : 'Focus and wellbeing';
    return [
      input(
        authForm,
        'pin',
        '$name PIN',
        keyboard: TextInputType.number,
        secret: true,
      ),
      actionButton(
        'Unlock $name',
        Icons.lock_open,
        () => run(() async {
          await call('unlock', authForm, nested);
          authForm = {};
          if (nested) {
            await openJournal();
          } else {
            await start();
          }
        }),
      ),
      TextButton(
        onPressed: () => run(() => setPin(nested)),
        child: Text('Change $name PIN'),
      ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final content = <Widget>[
      if (error.isNotEmpty)
        ListTile(
          title: Text(error, style: TextStyle(color: coral)),
          trailing: IconButton(
            onPressed: () {
              error = '';
              redraw();
            },
            icon: const Icon(Icons.close),
          ),
        ),
      if (!active) ...[
        if (view == 'locked')
          ...unlock(false)
        else if (error.isEmpty)
          const Center(child: CircularProgressIndicator())
        else
          actionButton('Try again', Icons.refresh, () => run(start)),
      ] else if (tab == 'Focus')
        ...focusView()
      else if (tab == 'Meditation')
        ...meditationView()
      else if (tab == 'Mood')
        ...moodView()
      else if (writing)
        ...journalView()
      else if (subGrant['locked'] == true)
        ...unlock(true)
      else if (error.isEmpty)
        const Center(child: CircularProgressIndicator())
      else
        actionButton('Reopen', Icons.refresh, () => run(openJournal)),
    ];
    // The parent Daily or Health workspace owns navigation, back, and insets.
    // This panel only owns its content and its optional protected-data lock.
    return Column(
      children: [
        if (!expanded &&
            active &&
            (widget.wellbeing || grant['pinEnabled'] == true))
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 6, 12, 0),
            child: Row(
              children: [
                if (widget.wellbeing)
                  Expanded(
                    child: SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: [
                          for (final name in const [
                            'Mood',
                            'Meditation',
                            'Journal',
                          ])
                            Padding(
                              padding: const EdgeInsetsDirectional.only(end: 8),
                              child: ChoiceChip(
                                label: Text(_t(name)),
                                selected: tab == name,
                                onSelected: (_) => run(() => selectTab(name)),
                              ),
                            ),
                        ],
                      ),
                    ),
                  )
                else
                  const Spacer(),
                if (grant['pinEnabled'] == true)
                  IconButton(
                    tooltip: widget.wellbeing ? 'Lock Wellbeing' : 'Lock Focus',
                    onPressed: shutdown,
                    icon: const Icon(Icons.lock_outline),
                  ),
              ],
            ),
          ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: () => run(() async {
              if (!active) return;
              await check();
              if (active) await loadRecords(writing);
            }),
            child: ListView(
              key: ValueKey(tab),
              physics: const AlwaysScrollableScrollPhysics(),
              padding: EdgeInsets.fromLTRB(
                windowsClient ? 24 : 16,
                16,
                windowsClient ? 24 : 16,
                48 + MediaQuery.paddingOf(context).bottom,
              ),
              children: tab != 'Focus'
                  ? content
                  : [
                      Center(
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 820),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: content,
                          ),
                        ),
                      ),
                    ],
            ),
          ),
        ),
      ],
    );
  }
}
