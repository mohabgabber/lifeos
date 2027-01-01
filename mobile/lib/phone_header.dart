part of 'main.dart';

// One signed-in subscription for the entire phone. The finance notification
// centre stays behind its own access gate.
class _PhoneHeader extends StatefulWidget {
  const _PhoneHeader({
    required this.api,
    required this.logout,
    required this.child,
    required this.route,
  });
  final LedgerApi api;
  final Future<void> Function() logout;
  final Widget child;
  final String route;
  @override
  State<_PhoneHeader> createState() => _PhoneHeaderState();
}

class _PhoneScope extends InheritedWidget {
  const _PhoneScope(this.header, this.revision, {required super.child});
  final _PhoneHeaderState header;
  final int revision;
  @override
  bool updateShouldNotify(_PhoneScope old) => old.revision != revision;
}

_PhoneHeaderState? _header(BuildContext context) =>
    context.dependOnInheritedWidgetOfExactType<_PhoneScope>()?.header;

PreferredSizeWidget? appUpdate(BuildContext context) {
  final h = _header(context);
  if (h == null || !h.newer || h.inQuietView) return null;
  return PreferredSize(
    preferredSize: const Size.fromHeight(48),
    child: !windowsClient
        ? _updateStrip(h.version, h.install)
        : ValueListenableBuilder<int>(
            valueListenable: h.api.transfers,
            builder: (context, _, _) {
              final x = h.api.transfers.release;
              final busy = h.api.transfers.active(x);
              final waiting = x['wifiDeferred'] == true;
              final failed = x['state'] == 'failed';
              final progress = number(x['progress']).clamp(0, 1);
              final switching = h.installing && !busy && !failed;
              return _updateStrip(
                h.version,
                waiting
                    ? () => h.refresh(force: true)
                    : busy
                    ? () => _showTransfers(context, h.api, h)
                    : failed
                    ? () => h.refresh(force: true)
                    : h.install,
                status: switching
                    ? 'Restarting LifeOS…'
                    : waiting
                    ? 'Waiting for Wi-Fi'
                    : busy
                    ? (progress <= 0 || progress >= 1
                          ? x['waitingFor'] as String? ?? 'Preparing update'
                          : "${x['waitingFor'] ?? 'Preparing'} · ${(progress * 100).floor()}%")
                    : failed
                    ? 'Update interrupted'
                    : 'Ready to install',
                action: switching
                    ? 'Please wait'
                    : waiting
                    ? 'Check again'
                    : busy
                    ? 'Transfers'
                    : failed
                    ? 'Retry'
                    : 'Restart to update',
              );
            },
          ),
  );
}

Widget _updateStrip(
  String version,
  VoidCallback install, {
  String? status,
  String? action,
}) => Material(
  color: mint.withValues(alpha: .12),
  child: InkWell(
    onTap: install,
    child: SizedBox(
      height: 48,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Row(
          children: [
            Icon(Icons.system_update_rounded, size: 21, color: mint),
            gapX(10),
            Expanded(
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    status ?? _t('Update available'),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: labelStyle,
                  ),
                  Text(
                    version,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: muted.copyWith(fontSize: 11),
                  ),
                ],
              ),
            ),
            Text(
              action ?? _t('Update'),
              style: labelStyle.copyWith(color: mint),
            ),
            gapX(4),
            Icon(Icons.chevron_right, color: mint, size: 20),
          ],
        ),
      ),
    ),
  ),
);

List<Widget> appActions(BuildContext context) {
  if (_WorkPane.of(context)?.secondary == true) return [];
  final h = _header(context);
  if (h == null) return [];
  final route = h.widget.route;
  final canFocus = const {
    'learning',
    'diary',
    'careers',
    'projects',
    'research',
  }.contains(route);
  final desk = context.findAncestorStateOfType<_DesktopState>();
  final focus = IconButton(
    tooltip: h.inQuietView ? 'Exit focus view' : 'Focus view',
    icon: Icon(h.inQuietView ? Icons.fullscreen_exit : Icons.fullscreen),
    onPressed: () {
      if (windowsClient && desk != null) {
        desk.toggleFocus(route);
        return;
      }
      h.quiet();
    },
  );
  if (h.inQuietView) return [focus];
  return [
    if (canFocus) focus,
    if (windowsClient &&
        h.widget.route != 'launcher' &&
        !_desktopSections.contains(h.widget.route))
      IconButton(
        tooltip: 'Switch apps · Ctrl+K',
        onPressed: h.api.openLibrary,
        icon: const Icon(Icons.apps_rounded),
      ),
    _TransferIcon(h.api),
    IconButton(
      tooltip: _t('Notifications'),
      onPressed: h.notifications,
      icon: Badge(
        isLabelVisible: h.unread,
        child: const Icon(Icons.notifications_outlined),
      ),
    ),
    h.accountButton(
      h.person['name'] == null
          ? const Icon(Icons.account_circle_outlined)
          : _HeaderPhoto(
              key: ValueKey((h.person['id'], h.person['avatarVersion'])),
              api: h.api,
              person: h.person,
            ),
    ),
  ];
}

class _PhoneHeaderState extends State<_PhoneHeader>
    with WidgetsBindingObserver {
  String? quietRoute;
  bool get inQuietView => quietRoute == widget.route;
  void quiet() => setState(() {
    quietRoute = inQuietView ? null : widget.route;
    revision++;
  });
  LedgerApi get api => widget.api;
  late final String token = api.token;
  _PcUsage? pc;
  Json person = {};
  Json? release;
  String? releaseError;
  int? buildNumber;
  bool loading = false, installing = false;
  final updateRevision = ValueNotifier<int>(0);
  int revision = 0;
  List<Json> wall = [];
  int busyUntil = 0;
  Json digest = {};
  bool get unread => wall.any((e) => e['seen'] != true && e['silent'] != true);
  Set<dynamic> watching = {};
  Timer? polling;
  int feedRequest = 0;
  Timer? _morseUpdate;
  Future<void> _openWire() async {
    try {
      final target = await morseAlerts.invokeMethod<String>('take');
      if (target == null || target.isEmpty || !current) {
        return;
      }
      api.wireOpen.value = target;
      if (widget.route != 'hobbies') {
        api.openHobbies?.call();
      }
    } on PlatformException {
      // A notification launch can expire during device unlock.
    } on MissingPluginException {
      // The native receiver is available on Android only.
    }
  }

  Future<void> _bindWire() async {
    if (windowsClient || !current) {
      return;
    }
    await _openWire();
    try {
      await api.morseOptions('bind');
    } catch (_) {}
  }

  Future<void> fetchWall([
    String action = 'list',
    int id = 0,
    int until = 0,
  ]) async {
    if (!mounted || !current) return;
    final request = ++feedRequest;
    final data = await api.post('v1/inbox', {
      'action': action,
      'id': id,
      'compact': true,
      'smart': true,
      'active':
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed,
      'until': until,
    });
    if (!current || feedRequest != request) return;
    busyUntil = data['busyUntil'] ?? 0;
    digest = data['digest'] ?? {};
    final next = rows(data['items'])
        .where((n) => _appLabels.containsKey(n['app']))
        .toList();
    if (jsonEncode(next) != jsonEncode(wall)) {
      setState(() {
        wall = next;
        revision++;
      });
    }
  }

  Timer? timer;
  bool updateWifiOnly = false;
  bool settingNetwork = false;

  bool switchingChannel = false;
  Future<void> selectChannel(String channel) async {
    if (switchingChannel ||
        loading ||
        installing ||
        !current ||
        channel == api.updateChannel) {
      return;
    }
    switchingChannel = true;
    updateRevision.value++;
    try {
      await api.chooseUpdateChannel(channel);
      if (!current) return;
      release = null;
      releaseError = null;
      api.transfers.release = {'state': 'queued'};
      api.transfers.build = 0;
      api.transfers.length = 0;
      api.transfers.update();
      await refresh(force: true);
    } catch (error) {
      if (mounted && current) notice(context, reason(error));
    } finally {
      switchingChannel = false;
      if (current) updateRevision.value++;
    }
  }

  Future<void> setUpdateNetwork(bool value) async {
    if (settingNetwork || !current) return;
    settingNetwork = true;
    updateRevision.value++;
    try {
      await LedgerApi.storage.write(
        key: 'update_wifi_only',
        value: value.toString(),
      );
      updateWifiOnly = value;
      if (current) await refresh(force: true);
    } catch (error) {
      if (mounted && current) notice(context, reason(error));
    } finally {
      settingNetwork = false;
      if (current) updateRevision.value++;
    }
  }

  bool get current => mounted && token.isNotEmpty && api.token == token;
  bool get newer =>
      release != null &&
      buildNumber != null &&
      release!['versionCode'] > buildNumber;
  String get version =>
      "${release!['versionName']} · Build ${release!['versionCode']}";

  @override
  void initState() {
    super.initState();
    if (windowsClient) {
      pc = _PcUsage(api);
      unawaited(pc!.restore());
    }
    unawaited(
      LedgerApi.updateWifiOnly().then<void>((enabled) {
        if (current && !settingNetwork) {
          updateWifiOnly = enabled;
          updateRevision.value++;
        }
      }, onError: (Object _) {}),
    );
    unawaited(api.transfers.init());
    api.transfers.addListener(finished);
    WidgetsBinding.instance.addObserver(this);
    morseAlerts.setMethodCallHandler((call) async {
      if (!current) {
        return;
      }
      if (call.method == 'launch') {
        await _openWire();
      }
      if (call.method == 'changed') {
        _morseUpdate?.cancel();
        _morseUpdate = Timer(const Duration(milliseconds: 600), () {
          if (current) {
            unawaited(fetchWall().catchError((_) {}));
          }
        });
      }
    });
    unawaited(_bindWire());
    unawaited(
      refresh()
          .then((_) async {
            if (!windowsClient) await setup();
          })
          .then((_) => _bindWire()),
    );
    polling = Timer.periodic(const Duration(seconds: 60), (_) {
      if (WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(fetchWall().catchError((_) {}));
      }
    });
    timer = Timer.periodic(const Duration(minutes: 15), (_) {
      if (WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(refresh());
      }
    });
  }

  Timer? _desktopResume;
  final _sinceRefresh = Stopwatch();
  @override
  void didChangeAppLifecycleState(AppLifecycleState phase) {
    _desktopResume?.cancel();
    if (phase != AppLifecycleState.resumed) return;
    if (windowsClient) {
      // Alt+Tab, native pickers and permission dialogs all regain focus. Keep
      // the first input frames free, and coalesce short focus changes. Access
      // controls run separately and never wait for this timer.
      _desktopResume = Timer(const Duration(milliseconds: 700), () {
        if (current &&
            WidgetsBinding.instance.lifecycleState ==
                AppLifecycleState.resumed &&
            _sinceRefresh.elapsed >= const Duration(minutes: 1)) {
          unawaited(refresh());
        }
      });
      return;
    }
    unawaited(refresh());
    unawaited(_bindWire());
  }

  @override
  void dispose() {
    _desktopResume?.cancel();
    pc?.dispose();
    morseAlerts.setMethodCallHandler(null);
    _morseUpdate?.cancel();
    api.transfers.removeListener(finished);
    api.transfers.clear();
    updateRevision.dispose();
    timer?.cancel();
    polling?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  Future<void> refresh({bool force = false}) async {
    if (!current || loading) return;
    loading = true;
    _sinceRefresh
      ..reset()
      ..start();
    updateRevision.value++;
    await Future.wait([
      fetchWall().catchError((_) {}),
      () async {
        try {
          final info = await api.request(_profile);
          if (current && info['name'] is String) {
            person = info;
          } else if (current && info['email'] is String) {
            person = {...info, 'name': info['email']};
          }
        } on Object {
          /* No cached identity after signing out. */
        }
      }(),
      () async {
        try {
          await api.readUpdateChannel();
          if (!current) return;
          if (windowsClient) {
            buildNumber = _installedDesktopBuild;
            final info = await api.request(
              'v1/windows/release${api.updateQuery}',
            );
            if ((info['channel'] ?? 'stable') != api.updateChannel) {
              throw const ApiFailure(
                'This server does not offer that update channel.',
              );
            }
            if (!current) return;
            if (!trustedWindowsRelease(info)) {
              throw const ApiFailure('Unverified Windows release.');
            }
            final alreadyReady =
                release?['sha256'] == info['sha256'] &&
                api.transfers.release['state'] == 'complete' &&
                api.transfers.release['versionCode'] == info['versionCode'];
            release = info;
            releaseError = null;
            if (newer) {
              // Manual refresh and Install still verify the file on disk.
              if (alreadyReady) return;
              final allowed = await _DesktopUpdates.automaticAllowed();
              if (!current || release?['sha256'] != info['sha256']) return;
              if (!allowed) {
                api.transfers.release = {
                  'versionCode': info['versionCode'],
                  'state': 'waiting',
                  'wifiDeferred': true,
                  'waitingFor': 'Waiting for Wi-Fi',
                };
                api.transfers.update();
                return;
              }
              unawaited(
                _DesktopUpdates.prepare(
                  api,
                  info,
                ).then<void>((_) {}, onError: (Object _) {}),
              );
            } else {
              api.transfers.release = {'state': 'queued'};
              api.transfers.update();
            }
            return;
          }
          buildNumber ??= await api.installedBuild();
          final info = await api.checkPublished(force: force);
          if (current) {
            release = info;
            api.transfers.build = info?['versionCode'] ?? 0;
            api.transfers.length = info?['sizeBytes'] ?? 0;
            releaseError = null;
          }
        } on Object catch (e) {
          if (current) releaseError = reason(e);
          /* A failed refresh should not hide a known update. */
        }
      }(),
    ]);
    loading = false;
    if (current) updateRevision.value++;
    if (current) setState(() => revision++);
  }

  Future<void> install() async {
    if (!current || !newer || installing) return;
    final update = release;
    installing = true;
    try {
      if (windowsClient) {
        await _DesktopUpdates.install(api, update!);
        return;
      }
      final launched = await device.invokeMethod<bool>('update', {
        ...update!,
        'channel': api.updateChannel,
        'wifiOnly': await LedgerApi.updateWifiOnly(),
      });
      if (mounted && current && launched != true) {
        notice(context, 'Preparing the update in the background.');
      }
    } catch (e) {
      if (mounted && current) notice(context, reason(e));
    } finally {
      installing = false;
      if (windowsClient && mounted && current) api.transfers.update();
    }
  }

  Future<void> notifications({VoidCallback? finance}) async {
    if (!mounted || !current) return;
    try {
      await fetchWall('open');
    } on Object {
      /* Show the last synchronized items. */
    }
    if (!mounted || !current) return;
    const labels = {
      'project-activity': 'Project activity',
      'market-signal':
          'A price or indicator rule matched. Review Markets Studio.',
      'market-event': 'An economic event is on your calendar today.',
      'morse-message': 'New Morse messages',
      'notification-test': 'Notifications are working',
      'room-invite': 'Join a household media room',
      'games-turn': 'Household games · Your turn',
      'practice-due': 'Time for your daily practice',
      'radio-alarm': 'Your radio alarm is ready',
      'radio-recording': 'Radio recording ready',
      'podcast-release': 'New podcast episodes are available',
      'shield-summary': 'Your Shield activity summary is ready',
      'shield-outage': 'Shield protection needs attention',
      'shield-threats': 'An unusual number of malicious requests were blocked',
      'shield-rotate': 'Shield device credentials changed',
      'shield-stale': 'Check protection lists',
      'shield-enroll': 'A new device joined Shield',
      'shield-revoke': 'A device was revoked',
      'study-reminder': 'Time to study in Learning',
      'daily-reminder': 'A reminder is due in Daily',
      'daily-summary': 'Your daily summary is ready',
      'weekly-summary': 'Your weekly review is ready',
      'interval': 'Focus interval finished',
      'failed': 'Import failed. Open the app to retry.',
      'partial': 'Some items could not be imported',
      'complete': 'Import complete',
      'job-complete': 'Your files are ready',
      'stories': 'New stories from your subscriptions',
      'edition': 'Your edition is ready',
      'job-partial': 'Some files need attention',
      'job-failed': 'Processing failed. Review the job to retry.',
      'ready': 'Download ready',
      'published': 'New collection published',
    };
    Json? selected;
    String facet = '';
    const categories = {
      'attention': 'Needs attention',
      'household': 'Household',
      'routine': 'Your day',
      'ready': 'Ready',
      'updates': 'Updates',
    };
    final action = await showAppSheet<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, draw) {
          Future<void> change(String event, int id, [int until = 0]) async {
            try {
              await fetchWall(event, id, until);
              if (!digest.containsKey(facet)) facet = '';
              if (ctx.mounted) draw(() {});
            } catch (e) {
              if (ctx.mounted) notice(ctx, reason(e));
            }
          }

          return ListView(
            shrinkWrap: true,
            padding: const EdgeInsets.fromLTRB(18, 0, 18, 16),
            children: [
              Row(
                children: [
                  Expanded(child: Text(_t('Notifications'), style: headline)),
                  IconButton(
                    tooltip: 'Refresh',
                    icon: const Icon(Icons.refresh),
                    onPressed: () => change('open', 0),
                  ),
                ],
              ),
              if (digest.isNotEmpty)
                Container(
                  margin: const EdgeInsets.symmetric(vertical: 10),
                  padding: const EdgeInsets.all(16),
                  decoration: BoxDecoration(
                    color: Theme.of(ctx).colorScheme.primary
                        .withValues(alpha: .08),
                    borderRadius: BorderRadius.circular(20),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Text(
                        'Last 24 hours',
                        style: TextStyle(fontWeight: FontWeight.w700),
                      ),
                      const SizedBox(height: 10),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: [
                          for (final key in digest.keys)
                            FilterChip(
                              label: Text(
                                [
                                  categories[key] ?? key,
                                  digest[key],
                                ].join(' · '),
                              ),
                              selected: facet == key,
                              onSelected: (on) =>
                                  draw(() => facet = on ? key : ''),
                            ),
                        ],
                      ),
                      if (busyUntil > DateTime.now().millisecondsSinceEpoch)
                        Text(
                          'Quiet until ${DateFormat('HH:mm').format(DateTime.fromMillisecondsSinceEpoch(busyUntil))}',
                        ),
                    ],
                  ),
                ),
              if (newer)
                _updateStrip(version, () => Navigator.pop(ctx, 'install')),
              if (person['pending'] != null)
                ListTile(
                  leading: const Icon(Icons.mark_email_unread_outlined),
                  title: const Text('Email verification pending'),
                  onTap: () => Navigator.pop(ctx, 'app/settings'),
                ),
              if (!newer && person['pending'] == null && wall.isEmpty)
                empty('You’re all caught up.'),
              for (final n in wall.where(
                (x) => facet.isEmpty || x['group'] == facet,
              ))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Badge(
                    isLabelVisible: n['seen'] != true,
                    child: appIcon(_restoredApp(n['app'])),
                  ),
                  title: Text(
                    "${_t(_appLabels[_restoredApp(n['app'])] ?? 'LifeOS')}${(n['count'] ?? 0) > 1 ? ' · ${n['count']} updates' : ''}",
                  ),
                  subtitle: Text(
                    [
                      labels[n['event']] ?? 'New activity',
                      if (n['detail'] is String) n['detail'] as String,
                      DateFormat('d MMM · HH:mm')
                          .format(DateTime.parse(n['created']).toLocal()),
                    ].join('\n'),
                  ),
                  trailing: PopupMenuButton<String>(
                    tooltip: (n['count'] ?? 1) > 1
                        ? 'Group actions'
                        : 'Notification actions',
                    itemBuilder: (c) => [
                      const PopupMenuItem(
                        value: 'later',
                        child: Text('Snooze for 15 min'),
                      ),
                      if (busyUntil > DateTime.now().millisecondsSinceEpoch)
                        const PopupMenuItem(
                          value: 'free',
                          child: Text('Snooze until free'),
                        ),
                      const PopupMenuItem(
                        value: 'custom',
                        child: Text('Choose a time…'),
                      ),
                      PopupMenuItem(
                        value: 'dismiss',
                        child: Text(
                          (n['count'] ?? 1) > 1 ? 'Dismiss group' : 'Dismiss',
                        ),
                      ),
                    ],
                    onSelected: (choice) async {
                      final now = DateTime.now();
                      if (choice == 'dismiss') {
                        await change('dismiss', n['id']);
                        return;
                      }
                      int target = choice == 'free'
                          ? busyUntil
                          : now
                                .add(const Duration(minutes: 15))
                                .millisecondsSinceEpoch;
                      if (choice == 'custom') {
                        final when = await showDatePicker(
                          context: ctx,
                          initialDate: now,
                          firstDate: now,
                          lastDate: now.add(const Duration(days: 30)),
                        );
                        if (when == null || !ctx.mounted) return;
                        final at = await showTimePicker(
                          context: ctx,
                          initialTime: TimeOfDay.fromDateTime(
                            now.add(const Duration(hours: 1)),
                          ),
                        );
                        if (at == null || !ctx.mounted) return;
                        target = DateTime(
                          when.year,
                          when.month,
                          when.day,
                          at.hour,
                          at.minute,
                        ).millisecondsSinceEpoch;
                      }
                      await change('snooze', n['id'], target);
                    },
                  ),
                  onTap: () {
                    selected = n;
                    Navigator.pop(ctx, "app/${n['app']}");
                  },
                ),
              if (finance != null)
                ListTile(
                  leading: appIcon('finance'),
                  title: const Text('Finance reminders and alerts'),
                  onTap: () => Navigator.pop(ctx, 'finance'),
                ),
              TextButton.icon(
                onPressed: () => Navigator.pop(ctx, 'refresh'),
                icon: const Icon(Icons.refresh),
                label: const Text('Check for updates'),
              ),
            ],
          );
        },
      ),
    );
    if (!mounted || !current) return;
    if (action == 'install') await install();
    if (action == 'finance') finance?.call();
    if (action?.startsWith('app/') == true) {
      final n = selected;
      final app = action!.substring(4);
      if (n != null) {
        final event = n['event'];
        if (event == 'room-invite' && n['target'] is String) {
          final parts = (n['target'] as String).split('|');
          if (parts.length != 2) return;
          if (app == 'cinema') {
            api.libraryJump = {
              'app': 'cinema',
              'kind': 'continue',
              'id': parts.last,
              'room': parts.first,
            };
          } else {
            api.visitNotice({...n, 'app': app});
          }
        } else if (event == 'morse-message') {
          api.wireOpen.value = 'chat';
        } else if (app == 'cinema' &&
            event == 'complete' &&
            n['target'] != null) {
          api.libraryJump = {
            'app': 'cinema',
            'kind': 'collection',
            'id': n['target'],
          };
        } else if (['complete', 'partial', 'failed'].contains(event)) {
          if (mounted) {
            await _showTransfers(context, api, this);
          }
          return;
        } else {
          api.visitNotice({...n, 'app': app});
        }
      }
      if (widget.route != app || app == 'cinema') {
        api.launchApp?.call(app);
      }
    }
    if (action == 'refresh') await refresh(force: true);
    unawaited(fetchWall().catchError((_) {}));
  }

  Widget accountButton(Widget avatar) {
    if (!windowsClient) {
      return IconButton(
        tooltip: _t('Account'),
        onPressed: account,
        icon: avatar,
      );
    }
    return DesktopAccountMenu(
      tooltip: _t('Account'),
      avatar: avatar,
      name: person['name'] ?? _t('Account'),
      email: person['email'] ?? '',
      actions: [
        if (newer) ('update', Icons.system_update_alt, _t('Update')),
        ...accountActions,
      ],
      onSelected: account,
    );
  }

  List<(String, IconData, String)> get accountActions => [
    ('capture', Icons.add_circle_outline, 'Quick capture'),
    if (windowsClient &&
        context.findAncestorStateOfType<_SessionState>()?.pair != null)
      ('spaces', Icons.vertical_split_outlined, 'Workspaces'),
    if (windowsClient)
      ('shortcuts', Icons.keyboard_outlined, 'Keyboard shortcuts'),
    ('settings', Icons.settings_outlined, _t('LifeOS settings')),
    ('downloads', Icons.download_outlined, 'Downloads'),
    if (!windowsClient)
      ('permissions', Icons.phonelink_lock, 'Device permissions'),
    ('logout', Icons.logout, _t('Sign out')),
  ];

  Future<void> account([String? selected]) async {
    if (!current) return;
    final pair = context.findAncestorStateOfType<_SessionState>()?.pair;
    final actions = accountActions;
    final action =
        selected ??
        await showAppSheet<String>(
          context: context,
          builder: (ctx) => ListView(
            shrinkWrap: true,
            padding: const EdgeInsets.fromLTRB(18, 0, 18, 16),
            children: [
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: person['name'] == null
                    ? const Icon(Icons.account_circle)
                    : _HeaderPhoto(api: api, person: person),
                title: Text(person['name'] ?? _t('Account'), style: heading),
                subtitle: Text(person['email'] ?? ''),
              ),
              if (newer)
                _updateStrip(version, () => Navigator.pop(ctx, 'update')),
              for (final (id, icon, name) in actions)
                ListTile(
                  leading: Icon(icon),
                  title: Text(name),
                  onTap: () => Navigator.pop(ctx, id),
                ),
            ],
          ),
        );
    if (!current || action == null || !mounted) return;
    if (action == 'capture') {
      await _quickCapture(context, api);
      return;
    }
    if (windowsClient && action == 'spaces') {
      await pair?.choose(context);
      return;
    }
    if (action == 'shortcuts' && windowsClient) {
      _DesktopState.showShortcuts(context);
      return;
    }
    if (action == 'downloads') {
      await showAppSheet<void>(
        context: context,
        builder: (ctx) => SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Downloads', style: heading),
              gap(12),
              _AppDownloads(api),
            ],
          ),
        ),
      );
      return;
    }
    if (action == 'settings') {
      api.launchApp?.call('settings');
      return;
    }
    if (action == 'permissions') {
      await setup(again: true);
      return;
    }
    if (action == 'logout') {
      await widget.logout();
      return;
    }
    if (action == 'update') {
      await install();
      return;
    }
  }

  _SwipeTabsState? tabs;
  double distance = 0;
  bool get permitted =>
      !const ['unlock', 'device', 'recheck', 'disabled'].contains(widget.route);
  bool keyboard = false;
  @override
  Widget build(BuildContext context) {
    final route = widget.route;
    if (quietRoute != null && quietRoute != route) {
      quietRoute = null;
      revision++;
    }
    final showingKeyboard = MediaQuery.viewInsetsOf(context).bottom > 0;
    if (keyboard != showingKeyboard) {
      keyboard = showingKeyboard;
      revision++;
    }
    final content = GestureDetector(
      behavior: HitTestBehavior.deferToChild,
      supportedDevices: const {
        ui.PointerDeviceKind.touch,
        ui.PointerDeviceKind.stylus,
      },
      onHorizontalDragStart: (_) => distance = 0,
      onHorizontalDragUpdate: (e) => distance += e.delta.dx,
      onHorizontalDragEnd: (e) {
        final velocity = e.primaryVelocity ?? 0;
        if (!permitted ||
            distance.abs() < 26 ||
            distance.abs() < 70 && velocity.abs() < 410) {
          return;
        }
        tabs?.move(distance < 0 ? 1 : -1);
      },
      child: widget.child,
    );
    return _PhoneScope(
      this,
      revision,
      child: windowsClient
          ? Stack(
              fit: StackFit.expand,
              children: [
                content,
                if (permitted) _SessionDock(api: api, route: route),
              ],
            )
          : Column(
              children: [
                Expanded(child: content),
                if (route == 'launcher') _SessionDock(api: api, route: route),
              ],
            ),
    );
  }
}
