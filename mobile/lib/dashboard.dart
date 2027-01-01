part of 'main.dart';

class Dashboard extends StatefulWidget {
  const Dashboard({
    super.key,
    required this.api,
    required this.initial,
    required this.currencies,
    required this.onLogout,
    this.initialPage,
    this.onPage,
  });
  final LedgerApi api;
  final Json initial;
  final String? initialPage;
  final ValueChanged<String>? onPage;
  final List<String> currencies;
  final Future<void> Function() onLogout;
  @override
  State<Dashboard> createState() => _DashboardState();
}

const transactions = {'expense', 'income', 'transfer'};
String _flowKind(Json r) => r['journalKind'] ?? r['kind'];
bool _spending(Json r) =>
    const {'expense', 'refund', 'fee'}.contains(_flowKind(r));
const holdings = {'gold', 'silver', 'stock', 'certificate'};
Map<String, (String, IconData, Color)> get kinds => {
  'expense': ('Expense', Icons.north_east, amber),
  'income': ('Income', Icons.south_west, mint),
  'transfer': ('Transfer', Icons.swap_horiz, blue),
  'refund': ('Refund', Icons.reply_outlined, mint),
  'fee': ('Fee', Icons.receipt_outlined, amber),
  'adjustment': ('Adjustment', Icons.balance_outlined, lilac),
  'account': ('Account', Icons.account_balance_wallet_outlined, blue),
  'gold': ('Gold', Icons.layers_outlined, amber),
  'silver': ('Silver', Icons.layers_outlined, dim),
  'stock': ('Stock', Icons.show_chart, lilac),
  'certificate': ('Certificate', Icons.receipt_long_outlined, mint),
  'recurring': ('Schedule', Icons.event_repeat_outlined, blue),
  'budget': ('Budget', Icons.pie_chart_outline, amber),
  'goal': ('Savings goal', Icons.flag_outlined, mint),
};

class _DashboardState extends State<Dashboard> with WidgetsBindingObserver {
  LedgerApi get api => widget.api;
  late Json data = widget.initial;
  Json get me => data['me'];
  bool get owner => me['role'] == 'owner';
  bool get restricted => me['restricted'] == true || me['role'] == 'restricted';
  String get currency => data['currency'];
  String get scope => shared ? 'household' : 'mine';
  List<Json> get members =>
      rows(data['members']).where((m) => m['disabled'] != true).toList();
  List<Json> get records => rows(data['records']);
  List<Json> get documents => rows(data['documents']);
  List<Json> get allAccounts {
    final ordered = ofKind('account').indexed.toList()
      ..sort((a, b) {
        final order = (a.$2['displayOrder'] as int? ?? 0).compareTo(
          b.$2['displayOrder'] as int? ?? 0,
        );
        return order == 0 ? a.$1.compareTo(b.$1) : order;
      });
    return ordered.map((entry) => entry.$2).toList();
  }

  List<Json> get accounts =>
      allAccounts.where((a) => a['archived'] != true).toList();
  List<Json> get mine => accounts.where(owns).toList();
  bool archived(Json r) =>
      r['archived'] == true ||
      [
        r['accountId'],
        r['toId'],
      ].whereType<String>().any((id) => record(id)?['archived'] == true);
  bool hasActivity(Json account) => records.any(
    (r) => r['accountId'] == account['id'] || r['toId'] == account['id'],
  );
  String accountFilter = '';
  final Set<String> overviewFocus = {};
  String reportAccount = '';
  DateTimeRange? customReport;
  Map<String, String> get accountOptions => {
    '': 'All accounts',
    for (final a in allAccounts)
      a['id']:
          "${a['name']} · ${a['currency']}${a['archived'] == true ? ' · Archived' : ''}",
  };
  List<Json> get portfolio =>
      records.where((r) => holdings.contains(r['kind'])).toList();
  List<Json> get history =>
      records.where((r) => transactions.contains(r['kind'])).toList()
        ..sort((a, b) => b['date'].compareTo(a['date']));
  List<Json> ofKind(String kind) =>
      records.where((r) => r['kind'] == kind).toList();
  bool owns(Json r) =>
      r['owner'] == me['id'] &&
      (!restricted || (r['visibility'] ?? 'private') == 'private');
  Object? _indexedRecords;
  int _indexedLength = -1;
  final _positions = <String, int>{};
  Json? record(dynamic id) {
    final list = data['records'];
    if (id is! String || id.isEmpty || list is! List) {
      return null;
    }
    // Cache positions only. A refreshed plan may replace a row in place
    // while a conflict dialog is open. Always read the current revision.
    if (identical(list, _indexedRecords) && list.length == _indexedLength) {
      final pos = _positions[id];
      if (pos != null) {
        final current = list[pos];
        if (current is Json && current['id'] == id) {
          return current;
        }
      }
    }
    _positions.clear();
    _indexedRecords = list;
    _indexedLength = list.length;
    for (int i = 0; i < list.length; i++) {
      final entry = list[i];
      if (entry is Json && entry['id'] is String) {
        _positions[entry['id'] as String] = i;
      }
    }
    final pos = _positions[id];
    return pos == null ? null : list[pos] as Json;
  }

  dynamic baseValue(Json r) {
    if (_closedPosition(r)) {
      return '0';
    }
    // Older installations only supply current valuations. When historical
    // data is present an absent key means there was no rate on that date.
    final dated = data['historicalValues'];
    if (dated != null && transactions.contains(r['kind'])) {
      return dated[r['id']];
    }
    return data['values']?[r['id']];
  }

  bool incompleteFlow(Json r) =>
      r['kind'] != 'transfer' && baseValue(r) == null;
  String valueText(Json r) {
    if (masked) {
      return '••••';
    }
    if ((r['kind'] == 'stock' || _isMetal(r)) && baseValue(r) == null) {
      return missingPrice(r) ? 'Needs price' : 'Needs FX';
    }
    return money(baseValue(r), currency);
  }

  bool missingRate(Json r) => baseValue(r) == null && !missingPrice(r);
  String get worth => money(data['netWorth'], currency);
  String name(dynamic id) => record(id)?['name'] ?? 'Account';
  String audience(Json r) => switch (r['visibility']) {
    'household' => 'Household',
    'member' =>
      members.where((m) => m['id'] == r['memberId']).firstOrNull?['name'] ??
          'Selected member',
    _ => 'Only me',
  };
  String page = 'Overview', query = '', filter = 'All', warning = '';
  DateTime period = DateTime.now();
  bool loading = false, shared = false;
  bool get masked => api.financeHidden(me['id']);
  void showFinanceMask(bool hidden) {
    if (!sessionActive) {
      return;
    }
    setState(() => api.setFinanceHidden(me['id'], hidden));
    if (hidden) {
      _companion.publish(api, 'finance', {}, DateTime.now());
    }
  }

  int generation = 0, limit = 60;
  late final (String, String, String) _session;
  late final int _accessRevision;
  int _scopeRevision = 0, _uploadRevision = 0;
  bool _signingOut = false;
  bool get _sameMember =>
      mounted &&
      _accessRevision == api.accessRevision &&
      _session == (api.origin, api.token, me['id']);
  bool get sessionActive => !_signingOut && _sameMember;

  // A new view invalidates pending work, including a round trip from
  // My view to Household and back. Ordinary background refreshes do not.
  bool Function() scopeGuard() {
    final revision = _scopeRevision;
    final household = shared;
    return () =>
        sessionActive && revision == _scopeRevision && shared == household;
  }

  Future<void> signOut({bool remote = false}) async {
    if (!sessionActive) {
      return;
    }
    if (remote && (pending.isNotEmpty || localReceipts.isNotEmpty)) {
      final agreed = await confirm(
        context,
        'Sign out?',
        pending.any((op) => op['scope'] == 'draft')
            ? _t(
                'Signing out removes saved drafts and pending Finance changes from this device.',
              )
            : 'Signing out removes pending Finance changes from this device. Cancel to sync first.',
        proceed: 'Sign out',
      );
      if (!agreed || !sessionActive) {
        return;
      }
    }
    _signingOut = true;
    pendingTimer?.cancel();
    marketTimer?.cancel();
    try {
      if (remote) {
        await api.post('logout', {});
      }
    } finally {
      if (_sameMember) {
        await widget.onLogout();
      }
    }
  }

  Timer? marketTimer;
  late final VoidCallback stopMarketJump;
  Timer? leaseTimer, renewTimer, pendingTimer;
  int pendingAttempt = 0;
  final pendingReview = <String>{};
  DateTime? lease;
  List<Json> pending = [], localReceipts = [];
  bool syncing = false, outboxUnavailable = false;
  String outboxIssue = '';
  bool quickCheckDone = false;
  bool get resumed =>
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  bool get dashboardVisible =>
      mounted && resumed && !loading && ModalRoute.isCurrentOf(context) == true;
  @override
  void initState() {
    super.initState();
    _session = (api.origin, api.token, me['id']);
    stopMarketJump = api.listenNotices('finance', (item) {
      if (item['instrument'] is! String) {
        return;
      }
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !sessionActive) {
          return;
        }
        if (masked || shared) {
          notice(
            context,
            'Return to My view and show amounts to open your holding.',
          );
          return;
        }
        if (item['holding'] != null) {
          final p = record(item['holding']);
          if (p != null && holdings.contains(p['kind'])) {
            unawaited(details(p));
          } else {
            notice(context, 'This holding is unavailable.');
          }
        } else if (RegExp(r'^(US|EGX)-[A-Za-z0-9._-]+$')
            .hasMatch(item['instrument'])) {
          unawaited(
            recordEditor('stock', draft: {'marketListing': item['instrument']}),
          );
        }
      });
    });
    _accessRevision = api.accessRevision;
    page = switch (widget.initialPage ?? api.preferences.value['defaultApp']) {
      'markets' => 'Markets',
      'help' => 'Finance guide',
      String p when p.startsWith('page/') => p.substring(5),
      _ => 'Overview',
    };
    WidgetsBinding.instance.addObserver(this);
    bindLease();
    scheduleMarketRefresh();
    unawaited(syncPrivateDrafts());
    final pending = api.suspendedRecord;
    api.suspendedRecord = null;
    final jump = api.libraryJump;
    if (jump?['app'] == 'markets' && jump?['kind'] == 'stock') {
      page = 'Markets';
      marketQuery = jump!['title'];
      api.libraryJump = null;
    }
    if (jump?['app'] == 'finance') {
      api.libraryJump = null;
      if (jump?['kind'] != 'draft') {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || !sessionActive) {
            return;
          }
          final row = record(jump!['id']);
          if (masked || shared || row == null) {
            notice(
              context,
              'Open My view and show amounts to view an available record.',
            );
          } else {
            unawaited(details(row));
          }
        });
      } else if (canSuspend && pending == null) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && sessionActive && canSuspend) {
            unawaited(restoreDraft(jump!));
          }
        });
      } else if (pending != null) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) {
            notice(context, 'A local draft takes priority. Finish it first.');
          }
        });
      }
    }
    if (pending != null &&
        pending['member'] == me['id'] &&
        canSuspend &&
        widget.initialPage == 'finance') {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !sessionActive || !canSuspend) {
          return;
        }
        final form = pending['form'] as Json;
        unawaited(
          recordEditor(form['kind'], draft: form, draftKey: pending['key']),
        );
      });
    }
  }

  Map<String, dynamic> _privateDrafts = {};
  void redrawDrafts(Json drafts) {
    setState(() => _privateDrafts = drafts);
  }

  bool get canSuspend =>
      !shared &&
      !masked &&
      data['financeLock']?['pinEnabled'] != true &&
      api.launchApp != null;

  @override
  void dispose() {
    stopMarketJump();
    leaseTimer?.cancel();
    renewTimer?.cancel();
    pendingTimer?.cancel();
    marketTimer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    marketTimer?.cancel();
    if (state == AppLifecycleState.resumed) {
      if (dashboardVisible) {
        // A focus refresh is a background read. Retain input while it runs.
        unawaited(reload(automatic: windowsClient));
      } else {
        scheduleMarketRefresh();
      }
    }
  }

  // Only read our scoped state here. The server owns provider quotas and prices.
  void scheduleMarketRefresh() {
    marketTimer?.cancel();
    if (!sessionActive || !resumed) {
      return;
    }
    final tracked = records.where(
      (r) => trackedAsset(r) && !_closedPosition(r),
    );
    final overrides =
        (data['priceOverrides'] as Json?)?.values.whereType<Json>() ??
        const <Json>[];
    if (tracked.isEmpty && overrides.isEmpty) {
      return;
    }
    final pending = tracked.any((r) => marketQuote(r)?['status'] == 'pending');
    var delay = !pending
        ? const Duration(minutes: 5)
        : quickCheckDone
        ? const Duration(minutes: 1)
        : const Duration(seconds: 5);
    for (final price in overrides) {
      final expiry = DateTime.tryParse(price['expiresAt'] ?? '');
      if (expiry == null) {
        continue;
      }
      final remaining =
          expiry.difference(DateTime.now()) + const Duration(seconds: 1);
      if (remaining > Duration.zero && remaining < delay) {
        delay = remaining;
      }
    }
    marketTimer = Timer(delay, () {
      if (!dashboardVisible) {
        scheduleMarketRefresh();
        return;
      }
      quickCheckDone = pending;
      unawaited(reload(automatic: true));
    });
  }

  void updateView(VoidCallback fn) {
    if (mounted) {
      setState(fn);
    }
  }

  String marketQuery = '', marketVenue = '';
  int financeRevision = 0;

  void navigate(String title, {String symbol = '', String venue = ''}) {
    setState(() {
      page = title;
      widget.onPage?.call(title);
      marketQuery = symbol;
      marketVenue = venue;
      query = '';
      accountFilter = '';
      reportAccount = title == 'Reports' && overviewFocus.length == 1
          ? overviewFocus.single
          : '';
      customReport = null;
      filter = 'All';
      period = DateTime.now();
    });
  }

  Future<void> reload({bool? household, bool automatic = false}) async {
    if (!sessionActive) {
      return;
    }
    marketTimer?.cancel();
    if (!automatic) {
      quickCheckDone = false;
    }
    final target = household ?? shared;
    if (target != shared) {
      _scopeRevision++;
    }
    final batch = ++generation;
    bool current() =>
        sessionActive &&
        batch == generation &&
        (!automatic || dashboardVisible);
    await run(
      () async {
        Json next;
        try {
          next = await api.request(
            'state?scope=${target ? 'household' : 'mine'}',
          );
        } catch (_) {
          if (!current()) {
            return;
          }
          rethrow;
        }
        if (!current() || next['me']?['id'] != me['id']) {
          return;
        }
        api.financeStatus?.call(next);
        if (!current()) {
          return;
        }
        setState(() {
          if (shared != target) {
            _scopeRevision++;
          }
          data = next;
          if (shared != target) {
            overviewFocus.clear();
            reportAccount = '';
            customReport = null;
            query = '';
            filter = 'All';
          } else {
            final visible = allAccounts.map((r) => r['id']).toSet();
            overviewFocus.retainWhere(visible.contains);
            if (!visible.contains(reportAccount)) {
              reportAccount = '';
            }
          }
          if (shared != target || record(accountFilter) == null) {
            accountFilter = '';
          }
          if (!automatic) {
            financeRevision++;
          }
          shared = target;
          bindLease();
          warning = '';
        });
      },
      showBanner: true,
      silent: automatic,
    );
    if (batch == generation) {
      scheduleMarketRefresh();
    }
  }

  Future<void> run(
    Future<void> Function() action, {
    bool showBanner = false,
    bool silent = false,
  }) async {
    if (!sessionActive) {
      return;
    }
    final current = scopeGuard();
    if (!silent) {
      setState(() => loading = true);
    }
    try {
      await action();
    } catch (e) {
      if (!mounted || !current()) {
        return;
      }
      if (api.locked(e)) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await signOut();
        return;
      }
      if (showBanner) {
        setState(() => warning = reason(e));
      } else {
        notice(context, reason(e));
      }
    } finally {
      if (mounted && !silent) {
        setState(() => loading = false);
      }
    }
  }

  Future<bool> edit(
    String title,
    Json initial,
    FormBody body,
    Future<void> Function(Json values) save, {
    String button = 'Save',
    bool reloadOnSave = true,
    String? draftKey,
    void Function(Json)? checkpoint,
  }) async {
    if (!sessionActive) {
      return false;
    }
    final current = scopeGuard();
    // Clear the previous page’s floating notice before it can cover Save.
    ScaffoldMessenger.of(context).clearSnackBars();
    final changed = await Navigator.push<bool>(
      context,
      MaterialPageRoute(
        builder: (_) => Editor(
          draftChanged:
              checkpoint ??
              (draftKey == null || !canSuspend
                  ? null
                  : (form) => shareDraft(draftKey, form)),
          switchApps: draftKey == null || !canSuspend
              ? null
              : (screen, form) async {
                  final choice = await showAppSheet<String>(
                    context: screen,
                    builder: (_) => _Switcher(api: api, current: 'home'),
                  );
                  if (!screen.mounted ||
                      !current() ||
                      choice == null ||
                      !canSuspend) {
                    return;
                  }
                  if (choice == '__mini') {
                    await _companion.showPicker(screen);
                    return;
                  }
                  final target = choice == '__home'
                      ? 'launcher'
                      : choice == 'Settings'
                      ? 'settings'
                      : _appLabels.entries
                            .where((e) => e.value == choice)
                            .firstOrNull
                            ?.key;
                  if (target == null || target == 'finance') {
                    return;
                  }
                  shareDraft(draftKey, form);
                  api.suspendedRecord = {
                    'member': me['id'],
                    'form': form,
                    'key': draftKey,
                  };
                  Navigator.pop(screen);
                  api.launchApp!(target);
                },
          title: title,
          initial: initial,
          body: body,
          current: current,
          save: (form) async {
            if (!current()) {
              return;
            }
            try {
              await save(form);
              if (draftKey != null && current()) {
                finishDraft(draftKey);
              }
            } on ApiFailure catch (e) {
              if (current() && api.locked(e)) {
                return;
              }
              if (e.code == 401 && current()) {
                await signOut();
              }
              rethrow;
            }
          },
          button: button,
        ),
      ),
    );
    if (changed != true || !current()) {
      return false;
    }
    if (reloadOnSave) {
      await reload();
    }
    return current();
  }

  Future<void> sheet(String title, List<Widget> children) => showAppSheet<void>(
    context: context,
    builder: (c) => SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 22),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(title, style: heading),
            gap(),
            ...children,
          ],
        ),
      ),
    ),
  );
  VoidCallback closeThen(VoidCallback action) => () {
    Navigator.of(context).pop();
    action();
  };
  Future<void> addMenu({bool asset = false}) =>
      sheet(asset ? 'Add investment' : 'Add transaction', [
        for (final entry in (asset ? holdings : transactions))
          tile(
            kinds[entry]!.$2,
            kinds[entry]!.$1,
            '',
            closeThen(() => recordEditor(entry)),
            tint: kinds[entry]!.$3,
          ),
        if (!asset)
          tile(
            Icons.show_chart,
            'Buy investment',
            'Stocks, metals and certificates',
            closeThen(() => addMenu(asset: true)),
            tint: mint,
          ),
        if (!asset)
          tile(
            Icons.document_scanner_outlined,
            _t('Scan receipt'),
            'Review the extracted amount',
            closeThen(() => upload(scan: true)),
            tint: lilac,
          ),
      ]);
  Future<void> chooseScope() => sheet('Whose finances?', [
    tile(
      Icons.person_outline,
      _t('My view'),
      'Everything visible to you',
      closeThen(() => reload(household: false)),
      trailing: shared ? null : 'Selected',
    ),
    tile(
      Icons.people_outline,
      _t('Household'),
      'Shared with all members',
      closeThen(() => reload(household: true)),
      trailing: shared ? 'Selected' : null,
    ),
    tile(
      Icons.shield_outlined,
      _t('Manage sharing'),
      'Select access per item',
      closeThen(() => navigate('Sharing')),
      tint: lilac,
    ),
  ]);

  int get nav => switch (page) {
    'Overview' => 0,
    'Accounts' => 1,
    'Activity' => 2,
    _ => 3,
  };

  void selectDestination(int index) {
    navigate(_destinations[index].$1);
  }

  Future<void> openSwitcher() async {
    final chosen = await showAppSheet<String>(
      context: context,
      builder: (_) => _Switcher(api: api, current: page),
    );
    if (mounted && chosen == '__mini') {
      await _companion.showPicker(context);
      return;
    }
    if (mounted && (chosen == '__home' || chosen == 'Mesh')) {
      api.launchApp?.call(chosen == 'Mesh' ? 'mesh' : 'launcher');
      return;
    }
    if (mounted && api.launchApp != null && chosen == 'Settings') {
      api.launchApp!('settings');
      return;
    }
    if (mounted && chosen == 'Hobbies') {
      api.openHobbies?.call();
      return;
    }
    if (mounted && chosen == 'Atlas') {
      api.openAtlas?.call();
      return;
    }
    if (mounted && chosen == 'Toolbox') {
      api.openToolbox?.call();
      return;
    }
    if (mounted && chosen == 'Shield') {
      api.launchApp?.call('shield');
      return;
    }
    if (mounted && chosen == 'Learning') {
      api.openLearning?.call();
      return;
    }
    if (mounted && chosen == 'Daily') {
      api.launchApp?.call('daily');
      return;
    }
    if (mounted && chosen == 'Health') {
      api.openHealth?.call();
    } else if (mounted && chosen == 'Music') {
      api.openMusic?.call();
    } else if (mounted && chosen == 'Cinema') {
      api.openCinema?.call();
    } else if (mounted && chosen != null && chosen != page) {
      navigate(chosen);
    }
  }

  @override
  Widget build(BuildContext context) {
    final rail =
        !windowsClient &&
        MediaQuery.sizeOf(context).width >= 760 &&
        MediaQuery.sizeOf(context).height >= 540;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, result) {
        if (didPop) {
          return;
        }
        if (page == 'Overview') {
          return;
        }
        navigate(nav == 3 && page != 'More' ? 'More' : 'Overview');
      },
      child: workspacePage(
        workspace: 'finance',
        appBar: AppBar(
          titleSpacing: 14,
          title: InkWell(
            onTap: chooseScope,
            child: Row(
              children: [
                Icon(Icons.house_outlined, color: mint),
                gapX(6),
                Flexible(
                  child: Text(
                    data['household'],
                    overflow: TextOverflow.ellipsis,
                    style: labelStyle,
                  ),
                ),
                const Icon(Icons.expand_more, size: 18),
              ],
            ),
          ),
          actions: [
            if (api.deviceTimeout >= 0 ||
                data['financeLock']?['pinEnabled'] == true)
              IconButton(
                tooltip: _t('Lock now'),
                icon: const Icon(Icons.lock_outline),
                onPressed: api.manualLock,
              ),
            IconButton(
              tooltip: _t('Scan receipt'),
              icon: const Icon(Icons.document_scanner_outlined),
              onPressed: masked ? null : () => upload(scan: true),
            ),
            _TransferIcon(api),
            IconButton(
              tooltip: _t('Notifications'),
              icon: Badge(
                isLabelVisible:
                    _header(context)?.newer == true ||
                    _header(context)?.unread == true,
                child: const Icon(Icons.notifications_outlined),
              ),
              onPressed: () {
                final h = _header(context);
                if (h == null) {
                  navigate('Notifications');
                } else {
                  unawaited(
                    h.notifications(finance: () => navigate('Notifications')),
                  );
                }
              },
            ),
            if (_header(context) case final header?)
              header.accountButton(
                _HeaderPhoto(
                  key: ValueKey((
                    me['id'],
                    me['avatarVersion'],
                    api.accessRevision,
                  )),
                  api: api,
                  person: me,
                ),
              ),
          ],
          bottom:
              appUpdate(context) ??
              (loading
                  ? const PreferredSize(
                      preferredSize: Size.fromHeight(3),
                      child: LinearProgressIndicator(),
                    )
                  : null),
        ),
        body: SafeArea(
          child: Row(
            children: [
              if (rail)
                NavigationRail(
                  scrollable: true,
                  labelType: NavigationRailLabelType.all,
                  selectedIndex: nav,
                  onDestinationSelected: selectDestination,
                  destinations: [
                    for (final d in _destinations)
                      NavigationRailDestination(
                        icon: Icon(d.$3),
                        label: Text(_t(d.$2)),
                      ),
                  ],
                ),
              Expanded(
                child: Center(
                  child: ConstrainedBox(
                    constraints: BoxConstraints(
                      maxWidth: windowsClient
                          ? (page == 'Overview' ? 1240 : 1010)
                          : 720,
                    ),
                    child: RefreshIndicator(
                      onRefresh: () => reload(),
                      child: ListView(
                        key: PageStorageKey('$page-$scope'),
                        physics: const AlwaysScrollableScrollPhysics(),
                        padding: NativeLayout.pageInsets(context, bottom: 44),
                        children: [
                          Row(
                            children: [
                              if (nav == 3 && page != 'More')
                                IconButton(
                                  tooltip: _t('Back'),
                                  onPressed: () => navigate('More'),
                                  icon: const Icon(Icons.arrow_back),
                                ),
                              Expanded(
                                child: Text(
                                  _t(page),
                                  style: windowsClient
                                      ? headline.copyWith(
                                          fontSize: 30,
                                          letterSpacing: -.8,
                                        )
                                      : headline,
                                ),
                              ),
                              if (!masked &&
                                  (page == 'Overview' || page == 'Activity'))
                                FilledButton.icon(
                                  onPressed: addMenu,
                                  icon: const Icon(Icons.add),
                                  label: Text(_t('Add')),
                                ),
                              if (shared &&
                                  page != 'Overview' &&
                                  page != 'Activity' &&
                                  page != 'Journal')
                                TextButton.icon(
                                  onPressed: chooseScope,
                                  icon: Icon(
                                    shared ? Icons.group : Icons.person_outline,
                                    size: 17,
                                  ),
                                  label: Text(
                                    _t(shared ? 'Shared' : 'My view'),
                                  ),
                                ),
                            ],
                          ),
                          gap(),
                          if (canSuspend &&
                              page == 'Overview' &&
                              _privateDrafts.isNotEmpty)
                            for (final draft in _privateDrafts.entries)
                              ListTile(
                                leading: const Icon(Icons.edit_note_rounded),
                                title: Text(
                                  'Unfinished ${draft.value['kind']}',
                                ),
                                subtitle: const Text('Saved on this device'),
                                onTap: () async {
                                  if (sessionActive && canSuspend) {
                                    await recordEditor(
                                      draft.value['kind'],
                                      draftKey: draft.key,
                                      draft: Json.of(draft.value),
                                    );
                                  }
                                },
                                trailing: IconButton(
                                  icon: const Icon(Icons.delete_outline),
                                  tooltip: 'Discard draft',
                                  onPressed: () async {
                                    final yes = await showDialog<bool>(
                                      context: context,
                                      builder: (c) => AlertDialog(
                                        title: const Text(
                                          'Discard this draft?',
                                        ),
                                        actions: [
                                          TextButton(
                                            onPressed: () =>
                                                Navigator.pop(c, false),
                                            child: const Text('Keep'),
                                          ),
                                          FilledButton(
                                            onPressed: () =>
                                                Navigator.pop(c, true),
                                            child: const Text('Discard'),
                                          ),
                                        ],
                                      ),
                                    );
                                    if (yes == true &&
                                        sessionActive &&
                                        canSuspend) {
                                      finishDraft(draft.key);
                                    }
                                  },
                                ),
                              ),
                          if (warning.isNotEmpty)
                            section(_t('Refresh failed'), [
                              Text(warning, style: muted),
                              TextButton(
                                onPressed: () => reload(),
                                child: Text(_t('Retry')),
                              ),
                            ]),
                          if (masked &&
                              !const {
                                'Overview',
                                'More',
                                'Finance guide',
                              }.contains(page))
                            section(_t('Amounts hidden'), [
                              actionButton(
                                _t('Show amounts'),
                                Icons.visibility_outlined,
                                () => showFinanceMask(false),
                              ),
                            ])
                          else
                            ...switch (page) {
                              'Overview' => [
                                Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: overview(),
                                ),
                              ],
                              'Activity' => activity(),
                              'Accounts' => accountList(),
                              'Finance guide' => helpPage(),
                              'Markets' => [
                                _Markets(
                                  home: this,
                                  baseCurrency: currency,
                                  owner: owner,
                                  shared: shared,
                                  api: api,
                                  onLogout: signOut,
                                  query: marketQuery,
                                  venue: marketVenue,
                                  revision: financeRevision,
                                ),
                              ],
                              'Journal' => [
                                _Journal(
                                  dashboard: this,
                                  revision: financeRevision,
                                ),
                              ],
                              'Investments' => investments(),
                              'Budgets' => [
                                _BudgetList(
                                  home: this,
                                  revision: financeRevision,
                                ),
                              ],
                              'Savings goals' => plan('goal'),
                              'Recurring' => plan('recurring'),
                              'Reports' => reports(),
                              'Exchange rates' => rates(),
                              'Documents' => files(),
                              'Household' => family(),
                              'Sharing' => sharing(),
                              'Notifications' => alerts(),
                              _ => [
                                Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: more(),
                                ),
                              ],
                            },
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        bottomNavigationBar: appDock(
          openSwitcher,
          windowsClient
              ? _financeNavigation(page, (p) => navigate(p))
              : rail
              ? null
              : NavigationBar(
                  height: 66,

                  backgroundColor: surface,
                  indicatorColor: mint.withValues(alpha: .16),
                  selectedIndex: nav,
                  onDestinationSelected: selectDestination,
                  destinations: [
                    for (final d in _destinations)
                      NavigationDestination(icon: Icon(d.$3), label: _t(d.$2)),
                  ],
                ),
        ),
      ),
    );
  }

  List<Widget> more() => [
    ...outbox(),
    for (final group in [
      {
        'Investments': Icons.show_chart,
        'Markets': Icons.candlestick_chart_outlined,
        'Journal': Icons.menu_book_outlined,
        'Exchange rates': Icons.currency_exchange,
        'Recurring': Icons.calendar_month,
      },
      {
        'Budgets': Icons.pie_chart_outline,
        'Savings goals': Icons.flag_outlined,
        'Reports': Icons.bar_chart,
      },
      {
        'Documents': Icons.folder_outlined,
        'Household': Icons.people_outline,
        'Sharing': Icons.shield_outlined,
        'Finance guide': Icons.help_outline,
      },
    ])
      section('', [
        for (final entry in group.entries)
          tile(entry.value, _t(entry.key), '', () => navigate(entry.key)),
      ]),
    section('Ledger files', [
      tile(
        Icons.upload_file,
        _t('Import CSV'),
        'Preview rows and duplicates',
        importCsv,
        tint: blue,
      ),
      tile(
        Icons.download,
        _t('Export CSV'),
        'Select dates and category',
        exportCsv,
        tint: blue,
      ),
    ]),
  ];

  List<Json> entriesFor(DateTime when) => history
      .where((r) => r['date'].toString().startsWith(month(when)))
      .toList();
  _Amount total(Iterable<Json> items) =>
      items.fold(_Amount.zero, (v, r) => v + _amount(baseValue(r)));
  _Amount spending(Json r) {
    final value = _amount(baseValue(r));
    return _flowKind(r) == 'refund' ? -value : value;
  }

  _Amount sum(Iterable<Json> items, String kind) => kind == 'expense'
      ? items.where(_spending).fold(_Amount.zero, (v, r) => v + spending(r))
      : total(items.where((r) => _flowKind(r) == kind));
  _Amount adjustments(Iterable<Json> items) => items
      .where((r) => _flowKind(r) == 'adjustment')
      .fold(
        _Amount.zero,
        (v, r) => r['kind'] == 'income'
            ? v + _amount(baseValue(r))
            : v - _amount(baseValue(r)),
      );
  Widget ledgerRow(Json r) {
    final k = r['kind'], meta = kinds[_flowKind(r)] ?? kinds[k]!;
    final contextName = transactions.contains(k)
        ? {
            if (_flowKind(r) != k) meta.$1,
            r['category'] ?? meta.$1,
            humanDay(r['date']),
          }.join(' · ')
        : k == 'account'
        ? '${titleCase(r['subtype'])} · ${audience(r)}'
        : '${meta.$1} · ${audience(r)}';
    return tile(
      meta.$2,
      r['name'],
      contextName,
      () => details(r),
      tint: meta.$3,
      trailing: masked
          ? '••••'
          : (k == 'expense'
                    ? '− '
                    : k == 'income'
                    ? '+ '
                    : '') +
                valueText(r),
      valueColor: k == 'income' ? mint : fg,
    );
  }

  List<Widget> overview() {
    final now = DateTime.now();
    final focused = overviewFocus.isNotEmpty;
    final visible = history.where(inFocus).toList();
    final current = visible
        .where((r) => r['date'].toString().startsWith(month(now)))
        .toList();
    final holdings = portfolio.where(inFocus).toList();
    final due = upcoming.where(inFocus).toList();
    final income = sum(current, 'income'), spent = sum(current, 'expense');
    final accountsAndAssets = [
      ...(focused ? allAccounts : accounts).where(inFocus),
      ...holdings,
    ];
    final liquid = accountsAndAssets
        .where(
          (r) =>
              r['kind'] == 'account' &&
              r['archived'] != true &&
              ['cash', 'wallet', 'bank', 'savings'].contains(r['subtype']),
        )
        .toList();
    final gaps = accountsAndAssets
        .where(missingRate)
        .map((r) => r['currency'])
        .toSet();
    final cashAccounts = liquid.map((r) => r['id']).toSet();
    final obligations = ofKind('recurring')
        .where((r) => cashAccounts.contains(r['accountId']))
        .toList();
    final savedForGoals = focused
        ? _Amount.zero
        : ofKind('goal')
              .fold(_Amount.zero, (sum, g) => sum + _amount(g['saved']));
    final availableCash = liquid.any((r) => baseValue(r) == null)
        ? null
        : total(liquid);
    final allocation = <String, _Amount>{};
    for (final r in accountsAndAssets) {
      final category = switch (r['kind']) {
        'gold' || 'silver' => 'Gold & silver',
        'account' => switch (r['subtype']) {
          'asset' => 'Other assets',
          'liability' => 'Liabilities',
          _ => 'Cash & bank',
        },
        'stock' => 'Stocks',
        _ => 'Certificates',
      };
      allocation[category] =
          (allocation[category] ?? _Amount.zero) + _amount(baseValue(r));
    }
    var partialFlow = false;
    final series = List.generate(6, (i) {
      final prefix = month(DateTime(now.year, now.month - 5 + i));
      final list = visible
          .where((r) => r['date'].toString().startsWith(prefix))
          .toList();
      if (list.any(
        (r) =>
            incompleteFlow(r) ||
            (transferSign(r, overviewFocus) != 0 && baseValue(r) == null),
      )) {
        partialFlow = true;
      }
      return (sum(list, 'income') -
              sum(list, 'expense') +
              adjustments(list) +
              transferCash(list, overviewFocus))
          .chartValue;
    });
    final filterButton = TextButton.icon(
      onPressed: chooseFocus,
      icon: const Icon(Icons.filter_list),
      label: Text(
        !focused
            ? 'All accounts'
            : overviewFocus.length == 1
            ? name(overviewFocus.single)
            : '${overviewFocus.length} accounts selected',
      ),
    );
    final valuation = TextButton.icon(
      onPressed: valuationHistory,
      icon: const Icon(Icons.history),
      label: Text(_t('Value on a date')),
    );
    final pricingReview = holdings
        .where((r) => missingPrice(r) || marketQuote(r)?['status'] == 'cached')
        .toList();
    final balance = section(
      focused
          ? 'Selected net worth'
          : shared
          ? 'Shared net worth'
          : 'Net worth',
      [
        if (!windowsClient && allAccounts.isNotEmpty) filterButton,
        if (windowsClient) gap(8),
        amountLabel(
          masked
              ? '••••••'
              : focused
              ? money(total(accountsAndAssets), currency)
              : worth,
        ),
        if (windowsClient) ...[
          gap(12),
          Wrap(
            spacing: 12,
            runSpacing: 6,
            children: [
              if (allAccounts.isNotEmpty) filterButton,
              if (!focused) valuation,
            ],
          ),
        ],
        if (focused)
          Text('Selected balances and linked investments only.', style: muted)
        else if (!windowsClient)
          valuation,
        if (!focused)
          tile(
            Icons.trending_up,
            'Investments',
            'Holdings and purchases',
            () => navigate('Investments'),
            tint: mint,
            trailing: masked || portfolio.any((r) => baseValue(r) == null)
                ? null
                : money(total(portfolio), currency),
          ),
        if (!focused && !masked)
          _WorthTrend(
            key: ValueKey((
              scope,
              _scopeRevision,
              currency,
              identityHashCode(data),
            )),
            home: this,
          ),
        if (!masked)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('How your balance adds up'),
            children: [
              if (availableCash != null)
                pair('Accessible accounts', money(availableCash, currency)),
              if (!focused)
                pair('Allocated to goals', money(savedForGoals, currency)),
              if (availableCash != null)
                pair(
                  'Unallocated cash',
                  money(availableCash - savedForGoals, currency),
                ),
              for (final r in accountsAndAssets)
                pair(
                  r['name'],
                  baseValue(r) == null
                      ? 'Price or rate needed'
                      : money(baseValue(r), currency),
                ),
              Text(
                'Net worth includes signed account balances and priced assets. Goal allocations stay in their accounts. Unpriced assets are excluded.',
                style: muted,
              ),
            ],
          ),
        if (!masked && liquid.isNotEmpty)
          _CashPreview(
            rates: data['rates'] ?? {},
            obligations: obligations,
            goals: savedForGoals,
            accounts: liquid.map((r) => r['name'].toString()).toList(),
            key: ValueKey([shared, ...liquid.map((r) => r['id'])].join('/')),
            currency: currency,
            cash: availableCash,
          ),
        if (!masked &&
            pricingReview.length == 1 &&
            _isMetal(pricingReview.first) &&
            missingPrice(pricingReview.first))
          TextButton(
            onPressed: () => navigate('Investments'),
            child: const Text('Metals without prices are excluded'),
          )
        else if (!masked &&
            pricingReview.length == 1 &&
            trackedStock(pricingReview.first) &&
            pricingReview.first['market'] != 'CRYPTO' &&
            missingPrice(pricingReview.first))
          TextButton(
            onPressed: () => navigate('Investments'),
            child: const Text('Stocks without prices are excluded'),
          )
        else if (!masked && pricingReview.isNotEmpty)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            key: const PageStorageKey<String>('finance.quote-review'),
            title: Text('Review pricing · ${pricingReview.length}'),
            children: [
              for (final r in pricingReview)
                ListTile(
                  title: Text(r['name']),
                  subtitle: Text(
                    missingPrice(r)
                        ? 'Excluded · missing price'
                        : [
                            r['market'] == 'CRYPTO'
                                ? 'Last daily close'
                                : 'Cached quote',
                            quoteDate(marketQuote(r)?['asOf'] ?? ''),
                          ].where((x) => x.isNotEmpty).join(' · '),
                  ),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => details(r),
                ),
            ],
          ),
        if (!masked && gaps.isNotEmpty)
          TextButton(
            onPressed: () => navigate('Exchange rates'),
            child: Text('Missing rates for ${gaps.join(', ')}'),
          ),
        if (accountsAndAssets.isEmpty) ...[
          gap(),
          Text(
            shared
                ? 'No shared balances yet.'
                : 'Record your first balance to start tracking your household.',
            style: muted,
          ),
          if (!shared) ...[
            gap(),
            actionButton(
              _t('Add account'),
              Icons.add,
              () => recordEditor('account'),
            ),
          ],
        ],
        if (!masked && visible.isNotEmpty) ...[
          gap(),
          Text(_t('Monthly net cash flow · 6 months'), style: muted),
          if (partialFlow)
            Text(
              'Partial cash flow. Entries without a rate are excluded.',
              style: muted,
            ),
          gap(),
          Semantics(
            label: [
              for (var i = 0; i < series.length; i++)
                '${DateFormat.yMMM().format(DateTime(now.year, now.month - 5 + i))}: ${format(series[i])} $currency',
            ].join(', '),
            child: ExcludeSemantics(
              child: RepaintBoundary(
                child: TweenAnimationBuilder<double>(
                  duration: LifeSurfaces.motion(context, milliseconds: 300),
                  tween: Tween(begin: 0, end: 1),
                  curve: Curves.easeOutCubic,
                  builder: (_, t, _) => SizedBox(
                    height: 106,
                    child: CustomPaint(painter: Trend(series, reveal: t)),
                  ),
                ),
              ),
            ),
          ),
          gap(8),
          Row(
            children: List.generate(
              6,
              (i) => Expanded(
                child: Tooltip(
                  message:
                      '${DateFormat.yMMM().format(DateTime(now.year, now.month - 5 + i))} · ${format(series[i])} $currency',
                  child: Align(
                    alignment: Alignment(-1 + i * .4, 0),
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Text(
                        DateFormat.MMM().format(
                          DateTime(now.year, now.month - 5 + i),
                        ),
                        style: muted,
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
        gap(),
        const Divider(),
        gap(8),
        Text(
          '${DateFormat('MMMM yyyy').format(now)} · $currency',
          style: muted,
        ),
        gap(8),
        if (current.any(incompleteFlow))
          Text('Unpriced entries excluded.', style: muted)
        else if (!masked && income.positive)
          pair(
            'Savings rate',
            '${((income - spent) / income * _amount(100)).decimal(1)}%',
          ),
        if (!focused && !masked && visible.isNotEmpty)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Monthly review'),
            subtitle: const Text(
              'Compare spending, savings and investment returns',
            ),
            children: [
              _MonthlyReview(
                key: ValueKey((scope, _scopeRevision, currency)),
                home: this,
              ),
            ],
          ),
        Row(
          children: [
            for (final stat in [
              ('Income', income, mint),
              ('Expenses', spent, amber),
              ('Saved', income - spent, blue),
            ])
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(_t(stat.$1), style: muted.copyWith(color: stat.$3)),
                    FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Text(
                        masked
                            ? '••••'
                            : money(stat.$2, currency).split(' ').last,
                        style: heading,
                      ),
                    ),
                  ],
                ),
              ),
          ],
        ),
      ],
      artwork: 'finance',
      color: (_light ? const Color(0xffe3f2f0) : const Color(0xff14232a)),
      right: IconButton(
        tooltip: 'Toggle amounts',
        onPressed: () => showFinanceMask(!masked),
        icon: Icon(
          masked ? Icons.visibility_off_outlined : Icons.visibility_outlined,
          size: 19,
        ),
      ),
    );
    final shortcuts = section('', [
      if (!shared && !masked)
        tile(
          Icons.timeline_outlined,
          'Cash outlook',
          'Upcoming payments, spending patterns and runway',
          () => showAppSheet<void>(
            context: context,
            builder: (_) => _FinanceOutlook(api),
          ),
        ),
      if (!shared && !masked && gaps.isEmpty)
        tile(
          Icons.insights_outlined,
          'Financial scenarios',
          'Purchases, income, debt and purchasing power',
          () => showAppSheet<void>(
            context: context,
            builder: (ctx) => SingleChildScrollView(
              padding: const EdgeInsets.all(18),
              child: _Scenarios(
                api,
                double.tryParse(data['netWorth'].toString()) ?? 0.0,
                currency,
              ),
            ),
          ),
        ),
      tile(
        Icons.candlestick_chart_outlined,
        _t('Markets'),
        shared ? 'Prices and history' : 'Prices, history and watchlist',
        () => navigate('Markets'),
      ),
      tile(
        Icons.menu_book_outlined,
        _t('Journal'),
        'Post or reverse an entry',
        () => navigate('Journal'),
        tint: blue,
      ),
    ]);
    final recent = [
      ...outbox(),
      section(
        _t('Recent transactions'),
        [
          if (visible.isEmpty)
            empty('Add income, an expense or a transfer with +.'),
          ...visible.take(5).map(ledgerRow),
        ],
        right: TextButton(
          onPressed: () {
            if (overviewFocus.length > 1) {
              sheet('Selected activity', visible.map(ledgerRow).toList());
            } else {
              navigate('Activity');
              if (focused) {
                updateView(() => accountFilter = overviewFocus.single);
              }
            }
          },
          child: Text(_t('View all')),
        ),
      ),
    ];
    final detail = [
      if (allocation.isNotEmpty)
        section(
          _t('Asset allocation'),
          [
            gap(),
            if (!masked)
              Center(
                child: SizedBox.square(
                  dimension: 154,
                  child: CustomPaint(
                    painter: Allocation(
                      allocation.map((k, v) => MapEntry(k, v.chartValue)),
                    ),
                    child: Center(
                      child: Text(
                        '${accountsAndAssets.length} holdings',
                        style: labelStyle,
                      ),
                    ),
                  ),
                ),
              ),
            gap(),
            for (final entry in allocation.entries)
              pair(
                entry.key,
                masked ? '••••' : money(entry.value, currency),
                color: allocationColors[entry.key]!,
              ),
            if (!focused &&
                !masked &&
                data['metalValues'] != null &&
                portfolio.any(_isMetal))
              ...metalOverview(),
          ],
          right: IconButton(
            tooltip: _t('Investments'),
            onPressed: () => navigate('Investments'),
            icon: const Icon(Icons.north_east),
          ),
        ),
      if (!focused &&
          ofKind('budget').isNotEmpty &&
          data['budgetProgress'] != null)
        budgetOverview(),
      if (due.isNotEmpty)
        section(_t('Upcoming'), due.take(4).map(scheduleRow).toList()),
      if (_notifyNow) ...reminders(focused: true),
    ];
    final compact = [balance, shortcuts, ...recent, ...detail];
    if (!windowsClient) {
      return compact;
    }
    return [
      LayoutBuilder(
        builder: (context, box) {
          if (box.maxWidth < 860 ||
              MediaQuery.textScalerOf(context).scale(16) > 21) {
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: compact,
            );
          }
          return Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                flex: 7,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [balance, ...recent],
                ),
              ),
              const SizedBox(width: 22),
              Expanded(
                flex: 5,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [...detail, shortcuts],
                ),
              ),
            ],
          );
        },
      ),
    ];
  }
}

Map<String, Color> get allocationColors => {
  'Gold & silver': amber,
  'Cash & bank': blue,
  'Stocks': lilac,
  'Certificates': mint,
  'Other assets': Color(0xff61ccd6),
  'Liabilities': coral,
};

class Allocation extends CustomPainter {
  final Map<String, double> amounts;
  Allocation(this.amounts);
  @override
  void paint(Canvas canvas, Size size) {
    final p = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 18;
    final rect = (Offset.zero & size).deflate(10);
    canvas.drawArc(rect, 0, 2 * math.pi, false, p..color = edge);
    final sum = amounts.values
        .where((v) => v > 0)
        .fold<double>(0, (a, b) => a + b);
    if (sum <= 0) {
      return;
    }
    double angle = -math.pi / 2;
    for (final item in amounts.entries.where((e) => e.value > 0)) {
      final sweep = item.value / sum * 2 * math.pi;
      canvas.drawArc(
        rect,
        angle,
        math.max(0, sweep - .035),
        false,
        p..color = allocationColors[item.key]!,
      );
      angle += sweep;
    }
  }

  @override
  bool shouldRepaint(Allocation old) => true;
}

class Trend extends CustomPainter {
  final List<double> series;
  Trend(this.series, {this.reveal = 1}) : stroke = mint, grid = edge;
  final Color stroke, grid;
  final double reveal;
  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty || series.isEmpty || reveal <= 0) return;
    if (reveal < 1) {
      canvas.save();
      canvas.clipRect(Rect.fromLTWH(0, 0, size.width * reveal, size.height));
    }
    final low = math.min(0.0, series.reduce(math.min)),
        high = math.max(0.0, series.reduce(math.max));
    final scale = math.max(high - low, 1.0);
    final path = Path();
    final paint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1
      ..color = grid;
    for (int n = 0; n <= 3; n++) {
      canvas.drawLine(
        Offset(0, n * size.height / 3),
        Offset(size.width, n * size.height / 3),
        paint,
      );
    }
    for (int k = 0; k < series.length; k++) {
      final x = series.length == 1
              ? size.width / 2
              : size.width * k / (series.length - 1),
          y = 6 + (high - series[k]) / scale * (size.height - 12);
      if (series.length == 1) {
        canvas.drawCircle(Offset(x, y), 3, Paint()..color = stroke);
        if (reveal < 1) canvas.restore();
        return;
      }
      if (k == 0) {
        path.moveTo(x, y);
      } else {
        path.lineTo(x, y);
      }
    }
    canvas.drawPath(
      path,
      paint
        ..color = stroke
        ..strokeWidth = 2.5
        ..strokeJoin = StrokeJoin.round,
    );
    path.lineTo(size.width, size.height);
    path.lineTo(0, size.height);
    path.close();
    canvas.drawPath(
      path,
      Paint()
        ..shader = LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [
            stroke.withValues(alpha: .24),
            stroke.withValues(alpha: .01),
          ],
        ).createShader(Offset.zero & size),
    );
    if (reveal < 1) canvas.restore();
  }

  @override
  bool shouldRepaint(Trend old) {
    if (stroke != old.stroke ||
        grid != old.grid ||
        reveal != old.reveal ||
        series.length != old.series.length) {
      return true;
    }
    for (int i = 0; i < series.length; i++) {
      if (series[i] != old.series[i]) return true;
    }
    return false;
  }
}

class _CashPreview extends StatefulWidget {
  final _Amount goals;
  final List<String> accounts;
  final String currency;
  final _Amount? cash;
  final Json rates;
  final List<Json> obligations;
  const _CashPreview({
    super.key,
    required this.currency,
    required this.cash,
    required this.rates,
    required this.obligations,
    required this.goals,
    required this.accounts,
  });
  @override
  State<_CashPreview> createState() => _CashPreviewState();
}

class _CashPreviewState extends State<_CashPreview> {
  final List<Json> extraPlans = [];
  int cursor = 0, horizon = 30, parts = 1, when = 0;
  String fees = '';
  bool incomes = false;
  void changePath({
    int? index,
    int? days,
    int? buy,
    int? count,
    String? extra,
    bool? incoming,
  }) => setState(() {
    horizon = days ?? horizon;
    cursor = math.min(horizon, index ?? buy ?? cursor);
    when = math.min(horizon, buy ?? when);
    parts = count ?? parts;
    fees = extra ?? fees;
    incomes = incoming ?? incomes;
  });
  String reserve = '', purchase = '';
  @override
  Widget build(BuildContext context) {
    final cash = widget.cash;
    final valid = [
      reserve,
      purchase,
    ].every((s) => s.isEmpty || RegExp(r'^\d{1,20}(\.\d{1,8})?$').hasMatch(s));
    Widget amount(String label, String initial, ValueChanged<String> change) =>
        TextFormField(
          initialValue: initial,
          keyboardType: const TextInputType.numberWithOptions(decimal: true),
          decoration: InputDecoration(
            labelText: label,
            suffixText: widget.currency,
            hintText: '0',
          ),
          onChanged: change,
        );
    return ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: const Text('Cash after a purchase'),
      children: [
        if (cash == null)
          const Text('Update missing exchange rates to see your cash balance.')
        else ...[
          Text(
            'Cash, bank, wallet and savings · ${money(cash, widget.currency)}',
          ),
          gap(),
          Text(widget.accounts.join(' · '), style: muted),
          if (widget.goals.positive)
            pair(
              'Already reserved for goals',
              money(widget.goals, widget.currency),
            ),
          amount(
            'Extra reserve excluding goals and scheduled bills',
            reserve,
            (v) => setState(() => reserve = v),
          ),
          gap(),
          amount(
            'Planned purchase',
            purchase,
            (v) => setState(() => purchase = v),
          ),
          gap(),
          if (valid)
            pathChart(amount)
          else
            const Text('Enter positive amounts using a decimal point.'),
        ],
        gap(),
      ],
    );
  }
}

const _goalArtwork = <String, IconData?>{
  'none': null,
  'home': Icons.home_outlined,
  'study': Icons.school_outlined,
  'travel': Icons.flight_takeoff,
  'car': Icons.directions_car_outlined,
  'reserve': Icons.shield_outlined,
};

extension _GoalPlan on _DashboardState {
  List<Widget> goalProgress(Json goal, _Amount saved, _Amount target) {
    final entries = rows(goal['goalHistory']);
    final changes = entries.where((r) => r['opening'] != true);
    final start = DateTime.tryParse(entries.firstOrNull?['day'] ?? '');
    final days = start == null
        ? 0
        : DateTime.now().toUtc().difference(start.toUtc()).inDays;
    final net = changes.fold(
      _Amount.zero,
      (before, r) => before + _amount(r['amount']),
    );
    final ratio = saved.progress(target);
    final milestone = [
      100,
      75,
      50,
      25,
    ].where((n) => ratio * 100 >= n).firstOrNull;
    final daily = days > 0 ? net / _amount(days) : _Amount.zero;
    final remaining = daily.positive
        ? ((target - saved) / daily).chartValue
        : 0.0;
    return [
      if (milestone != null)
        Text(
          milestone == 100 ? 'Goal reached' : '$milestone% milestone reached',
          style: labelStyle.copyWith(color: mint),
        ),
      if (ratio < 1 && daily.positive && days >= 7 && changes.length >= 2) ...[
        if (remaining < 36525)
          pair(
            'Projected completion',
            humanDay(day(DateTime.now().add(Duration(days: remaining.ceil())))),
          ),
        Text(
          'At ${money(daily * _amount(30), currency)} per 30 days, based on net changes over $days days. Opening allocations excluded.',
          style: muted,
        ),
      ] else if (ratio < 1)
        Text(
          'A completion estimate needs a week of history and at least two changes with a positive net amount.',
          style: muted,
        ),
      if (owns(goal))
        TextButton.icon(
          onPressed: () => recordEditor('goal', existing: goal),
          icon: const Icon(Icons.savings_outlined),
          label: const Text('Update amount saved'),
        ),
      if (entries.isNotEmpty)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: const Text('Allocation history'),
          subtitle: const Text('UTC dates · No cash is moved'),
          children: [
            for (final e in entries.reversed)
              pair(
                "${e['opening'] == true ? 'Opening · ' : ''}${humanDay(e['day'])}",
                money(e['amount'], currency),
              ),
          ],
        ),
    ];
  }
}

class _WorthTrend extends StatefulWidget {
  const _WorthTrend({super.key, required this.home});
  final _DashboardState home;
  @override
  State<_WorthTrend> createState() => _WorthTrendState();
}

class _WorthTrendState extends State<_WorthTrend> {
  int selected = 30, generation = 0;
  bool busy = false;
  List<(String, _Amount?)> values = [];
  Future<void> load(int days) async {
    final home = widget.home, current = home.scopeGuard();
    final ticket = ++generation;
    bool allowed() =>
        mounted &&
        current() &&
        !home.masked &&
        ticket == generation &&
        home.overviewFocus.isEmpty;
    if (!allowed()) {
      return;
    }
    setState(() {
      selected = days;
      busy = true;
      values = [];
    });
    final now = DateTime.now();
    final points = <(String, _Amount?)>[];
    for (int i = 0; i <= 5; i++) {
      final stamp = day(
        DateTime(now.year, now.month, now.day - (days * (5 - i) / 5).round()),
      );
      try {
        final item = await home.api
            .request(
              _finance('valuation', {
                'as_of': stamp,
                'scope': home.scope,
                'mode': 'corrected',
              }),
            )
            .timeout(const Duration(seconds: 8));
        if (!allowed()) {
          return;
        }
        points.add((
          stamp,
          item['partial'] == true || item['currency'] != home.currency
              ? null
              : _Amount.parse(item['netWorth']),
        ));
      } on ApiFailure catch (e) {
        if (!allowed()) {
          return;
        }
        if (e.code == 401 || e.code == 403) {
          setState(() {
            values = [];
            busy = false;
          });
          return;
        }
        points.add((stamp, null));
      } catch (_) {
        if (!allowed()) {
          return;
        }
        points.add((stamp, null));
        break;
      }
    }
    if (allowed()) {
      setState(() {
        values = points;
        busy = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final home = widget.home;
    if (!home.sessionActive || home.masked || home.overviewFocus.isNotEmpty) {
      return const SizedBox.shrink();
    }
    final missing = values.any((p) => p.$2 == null);
    return ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: const Text('Net worth history'),
      subtitle: const Text('Corrected values · Includes backdated entries'),
      onExpansionChanged: (open) {
        if (open && values.isEmpty && !busy) {
          load(selected);
        }
      },
      children: [
        Wrap(
          spacing: 6,
          children: [
            for (final n in [30, 90, 365])
              ChoiceChip(
                showCheckmark: false,
                label: Text('$n days'),
                selected: selected == n,
                onSelected: busy ? null : (_) => load(n),
              ),
            IconButton(
              onPressed: busy ? null : () => load(selected),
              icon: const Icon(Icons.refresh),
              tooltip: 'Refresh history',
            ),
          ],
        ),
        if (busy) const LinearProgressIndicator(),
        if (values.length >= 2 && !missing) ...[
          pair(
            'Net change',
            money(values.last.$2! - values.first.$2!, home.currency),
          ),
          SizedBox(
            height: 95,
            width: double.infinity,
            child: CustomPaint(
              painter: Trend(values.map((p) => p.$2!.chartValue).toList()),
            ),
          ),
        ] else if (missing)
          Text(
            'Incomplete history. Check the connection, prices and dates. No missing value is counted as zero.',
            style: muted,
          ),
        for (final point in values)
          pair(
            humanDay(point.$1),
            point.$2 == null ? 'Unavailable' : money(point.$2, home.currency),
          ),
      ],
    );
  }
}

class _MonthlyReview extends StatefulWidget {
  const _MonthlyReview({super.key, required this.home});
  final _DashboardState home;
  @override
  State<_MonthlyReview> createState() => _MonthlyReviewState();
}

class _MonthlyReviewState extends State<_MonthlyReview> {
  int offset = 0;
  final cutoffs = <String, int>{};
  @override
  Widget build(BuildContext context) {
    final home = widget.home;
    if (!home.sessionActive || home.masked || home.overviewFocus.isNotEmpty) {
      return const SizedBox.shrink();
    }
    final now = DateTime.now(), code = home.currency;
    final first = DateTime(now.year, now.month - offset);
    final last = offset == 0 ? now : DateTime(first.year, first.month + 1, 0);
    final prior = DateTime(first.year, first.month - 1);
    final priorEnd = DateTime(first.year, first.month, 0);
    final comparable = offset == 0
        ? math.min(last.day, priorEnd.day)
        : last.day;
    final from = day(first), to = day(last);
    final thenEnd = offset == 0
        ? day(DateTime(prior.year, prior.month, comparable))
        : day(priorEnd);
    final nowEnd = day(DateTime(first.year, first.month, comparable));
    List<Json> period(String start, String finish) => home.history
        .where(
          (r) =>
              r['date'].toString().compareTo(start) >= 0 &&
              r['date'].toString().compareTo(finish) <= 0,
        )
        .toList();
    final current = period(from, to), before = period(day(prior), thenEnd);
    final sample = nowEnd == to ? current : period(from, nowEnd);
    final income = home.sum(current, 'income'),
        expenses = home.sum(current, 'expense');
    final incomplete = current.any(home.incompleteFlow);
    final purchases =
        current
            .where(
              (r) => _flowKind(r) == 'expense' && home.baseValue(r) != null,
            )
            .toList()
          ..sort(
            (a, b) =>
                (home.spending(b) - home.spending(a)).chartValue.sign.toInt(),
          );
    final threshold = cutoffs[code] ?? (code == 'EGP' ? 100 : 10);
    final history = <String, List<_Amount>>{};
    for (final r in period(day(prior), day(priorEnd))) {
      if (_flowKind(r) != 'expense' || home.baseValue(r) == null) {
        continue;
      }
      final n = home.spending(r);
      if (n.positive) {
        (history[r['category'] ?? 'Other'] ??= []).add(n);
      }
    }
    final medians = <String, _Amount>{};
    for (final e in history.entries) {
      if (e.value.length < 6) {
        continue;
      }
      final values = e.value..sort((a, b) => (a - b).chartValue.sign.toInt());
      final mid = values.length ~/ 2;
      medians[e.key] = values.length.isEven
          ? (values[mid - 1] + values[mid]) / _amount(2)
          : values[mid];
    }
    final unusual = purchases.where((r) {
      final typical = medians[r['category'] ?? 'Other'];
      return typical != null &&
          (home.spending(r) - typical * _amount(3)).positive;
    }).toList();
    final small = purchases
        .where((r) => (home.spending(r) - _amount(threshold)).negative)
        .toList();
    final recurring = current
        .where(
          (r) =>
              _spending(r) &&
              (r['recurringOrigin'] == true ||
                  home.record(r['sourceId'])?['kind'] == 'recurring'),
        )
        .toList();
    final categories = <String>{
      for (final r in [...sample, ...before])
        if (_spending(r)) r['category'] ?? 'Other',
    };
    final weekdays = <int, List<Json>>{};
    for (final r in purchases) {
      final stamp = DateTime.tryParse(r['date']);
      if (stamp != null) {
        (weekdays[stamp.weekday] ??= []).add(r);
      }
    }
    final summary =
        'From ${humanDay(from)} through ${humanDay(to)}. ${incomplete ? "Some values are missing. Known amounts only." : ""} Income ${money(income, code)}. Spending ${money(expenses, code)}. Net savings ${money(income - expenses, code)}.';
    Widget drill(
      String name,
      List<Json> list, {
      String? subtitle,
    }) => ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: Text(name),
      subtitle: Text(
        subtitle ??
            '${list.length} entries · ${money(home.sum(list, "expense"), code)}',
      ),
      children: list.map(home.ledgerRow).toList(),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 6,
          children: [
            for (int i = 0; i < 3; i++)
              ChoiceChip(
                showCheckmark: false,
                selected: i == offset,
                label: Text(
                  DateFormat.yMMM().format(DateTime(now.year, now.month - i)),
                ),
                onSelected: (_) => setState(() => offset = i),
              ),
          ],
        ),
        Text(summary, style: muted),
        Listen(
          key: ValueKey((home.scope, from, to, summary)),
          api: home.api,
          app: 'finance',
          restricted: true,
          source: '',
          title: 'Monthly review',
          text: summary,
        ),
        if (!incomplete && income.positive)
          pair(
            'Savings rate',
            '${((income - expenses) / income * _amount(100)).decimal(1)}%',
          ),
        if (current.isNotEmpty)
          drill(
            'Income and spending',
            current
                .where((r) => _spending(r) || _flowKind(r) == 'income')
                .toList(),
            subtitle: 'Excludes transfers and investment settlements',
          ),
        if (purchases.isNotEmpty) ...[
          Row(
            children: [
              Expanded(child: Text('Small purchase cutoff · $code')),
              SizedBox(
                width: 104,
                child: TextFormField(
                  key: ValueKey((home.scope, code)),
                  initialValue: '$threshold',
                  keyboardType: TextInputType.number,
                  maxLength: 9,
                  decoration: const InputDecoration(counterText: ''),
                  autovalidateMode: AutovalidateMode.onUserInteraction,
                  validator: (text) => (int.tryParse(text ?? '') ?? 0) > 0
                      ? null
                      : 'Enter 1 or more',
                  onChanged: (text) {
                    final n = int.tryParse(text);
                    if (n != null && n > 0) {
                      setState(() => cutoffs[code] = n);
                    }
                  },
                ),
              ),
            ],
          ),
          drill('Purchases under $code $threshold', small),
          if (unusual.isNotEmpty)
            drill(
              'Unusually large purchases',
              unusual,
              subtitle:
                  '${unusual.length} above 3× the previous month’s category median. Requires six recorded purchases with known rates in that category.',
            ),
        ],
        if (recurring.isNotEmpty)
          drill('Recorded recurring expenses', recurring),
        if (purchases.isNotEmpty)
          drill('Largest purchases', purchases.take(3).toList()),
        if (purchases.length >= 7)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Purchases by weekday'),
            children: [
              for (final dayIndex in weekdays.keys.toList()..sort())
                drill(
                  DateFormat.EEEE().format(DateTime(2024, 1, dayIndex)),
                  weekdays[dayIndex]!,
                ),
            ],
          ),
        Text(
          'Spending · ${humanDay(from)} – ${humanDay(nowEnd)} vs ${humanDay(day(prior))} – ${humanDay(thenEnd)}',
          style: muted,
        ),
        if (incomplete ||
            before.any(home.incompleteFlow) ||
            sample.where(_spending).length < 3 ||
            before.where(_spending).length < 3)
          Text('Too few priced entries for category comparisons.', style: muted)
        else
          for (final category in categories)
            Builder(
              builder: (_) {
                bool same(Json r) =>
                    _spending(r) && (r['category'] ?? 'Other') == category;
                final a = sample.where(same).toList(),
                    b = before.where(same).toList();
                final value = home.sum(a, 'expense'),
                    previous = home.sum(b, 'expense');
                return drill(
                  category,
                  [...a, ...b],
                  subtitle:
                      '${money(value, code)} vs ${money(previous, code)} · Δ ${money(value - previous, code)}',
                );
              },
            ),
        if (offset == 0 && home.upcoming.isNotEmpty)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Upcoming commitments'),
            children: home.upcoming.map(home.scheduleRow).toList(),
          ),
        for (final goal in home.ofKind('goal'))
          Builder(
            builder: (_) {
              final changes = rows(goal['goalHistory']).where(
                (r) =>
                    r['opening'] != true &&
                    r['day'].toString().compareTo(from) >= 0 &&
                    r['day'].toString().compareTo(to) <= 0,
              );
              if (changes.isEmpty) {
                return const SizedBox.shrink();
              }
              return pair(
                'Allocated · ${goal["name"]}',
                money(
                  changes.fold(
                    _Amount.zero,
                    (a, r) => a + _amount(r['amount']),
                  ),
                  code,
                ),
              );
            },
          ),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: const Text('Net worth and investment returns'),
          children: [
            _Performance(
              key: ValueKey((home.scope, from, to)),
              home: home,
              from: from,
              to: to,
              account: '',
              current: home.scopeGuard(),
              lines: [
                ['Monthly review', summary],
              ],
            ),
          ],
        ),
      ],
    );
  }
}
