part of 'main.dart';

String _activityKey(LedgerApi api, String member) =>
    sha256.convert(utf8.encode('health/${api.origin}/$member')).toString();

Future<Json> _sensor(String action, String owner) async {
  try {
    return await _healthPlatform.invokeMapMethod<String, dynamic>(action, {
          'owner': owner,
        }) ??
        {};
  } on Object {
    return {'state': 'unavailable'};
  }
}

// Use the same day/source identity for Today and Body. Sensor callbacks cross
// the platform channel as nested Map<Object?, Object?> values.
final _readingCounters = <String>{};
Future<({bool changed, String mode})> syncStepTotals({
  required LedgerApi api,
  required String owner,
  required String mode,
  required List<Json> entries,
  required bool Function() valid,
}) async {
  final unchanged = (changed: false, mode: mode);
  if (!['phone', 'connect'].contains(mode) ||
      !valid() ||
      !_readingCounters.add(owner)) {
    return unchanged;
  }
  try {
    final days = <Json>[];
    final source = mode == 'phone' ? 'Phone sensor' : 'Health Connect';
    if (mode == 'phone') {
      final sensor = await _sensor('sensor', owner);
      if (!valid()) {
        return unchanged;
      }
      if (sensor['state'] != 'granted') {
        if (['off', 'denied', 'unsupported'].contains(sensor['state'])) {
          await LedgerApi.storage.write(key: 'steps/$owner', value: 'off');
          return (changed: false, mode: 'off');
        }
        return unchanged;
      }
      for (final raw in (sensor['days'] as List? ?? const [])) {
        if (raw is Map) {
          days.add(Json.from(raw));
        }
      }
    } else {
      final today = DateTime.now();
      for (var i = 0; i < 2; i++) {
        final day = _healthDate(
          DateTime(today.year, today.month, today.day - i),
        );
        final result = await _healthPlatform.invokeMapMethod<String, dynamic>(
          'read',
          {'day': day},
        );
        if (!valid() || result?['state'] != 'granted') {
          return unchanged;
        }
        if (result?['steps'] != null) {
          days.add(result!);
        }
      }
    }
    if (days.isEmpty || !valid()) {
      return unchanged;
    }
    final previous = <String, Json>{
      for (final entry in entries)
        if (entry['entry']['source'] == source &&
            entry['entry']['external'] is String)
          entry['entry']['external']: entry,
    };
    var changed = false;
    final seen = <String>{};
    for (final d in days) {
      if (!valid()) {
        break;
      }
      final external = d['external'], steps = d['steps'];
      if (external is! String ||
          !seen.add(external) ||
          steps is! int ||
          steps < 0) {
        continue;
      }
      final prior = previous[external];
      if (prior?['entry']?['value'] == steps || (steps == 0 && prior == null)) {
        continue;
      }
      final body = <String, dynamic>{
        if (prior != null) 'id': prior['id'],
        'version': prior?['version'] ?? 0,
        'confirm': true,
        'entry': {
          'type': 'steps',
          'name': 'Steps',
          'mode': 'sensor',
          'source': source,
          'external': external,
          'value': steps,
          'at': d['at'],
          'end': d['end'],
          'zone': d['zone'],
        },
      };
      try {
        await api.post('v1/health/save', body);
      } on ApiFailure catch (e) {
        // A newer version won. Reload the board before any later attempt.
        if (e.code != 409) {
          rethrow;
        }
      }
      changed = true;
    }
    return (changed: changed, mode: mode);
  } finally {
    _readingCounters.remove(owner);
  }
}

Future<String> _chooseCounter(String owner, String mode) async {
  String accepted = 'off';
  if (mode == 'phone') {
    final report = await _sensor('startSensor', owner);
    if (report['state'] == 'granted') {
      accepted = 'phone';
    }
  } else if (mode == 'connect') {
    try {
      final v = await _healthPlatform.invokeMapMethod<String, dynamic>(
        'authorize',
      );
      if (v?['state'] == 'granted') {
        accepted = 'connect';
      }
    } on Object {
      /* The provider may be unavailable. */
    }
  }
  if (accepted != 'phone') {
    await _sensor('stopSensor', owner);
  }
  await LedgerApi.storage.write(key: 'steps/$owner', value: accepted);
  return accepted;
}

extension _Setup on _PhoneHeaderState {
  Future<void> setup({bool again = false}) async {
    if (!current || person['id'] is! String) {
      return;
    }
    final owner = _activityKey(api, person['id']);
    try {
      final prior = await LedgerApi.storage.read(key: 'steps/$owner');
      if (!mounted || !current) {
        return;
      }
      if (!again && await LedgerApi.storage.read(key: 'setup/$owner') == '1') {
        if (prior == 'phone' &&
            (await _sensor('sensor', owner))['state'] == 'granted' &&
            current) {
          await _sensor('startSensor', owner);
        }
        return;
      }
      final sensor = await _sensor('sensor', owner);
      if (!mounted || !current) {
        return;
      }
      final hasCounter = ![
        'unsupported',
        'unavailable',
      ].contains(sensor['state']);
      final choices = {
        'off': 'Off',
        if (hasCounter) 'phone': 'Phone sensor',
        'connect': 'Health Connect',
      };
      final form = <String, dynamic>{
        'notifications': true,
        'microphone': false,
        'steps': choices.containsKey(prior)
            ? prior
            : hasCounter
            ? 'phone'
            : 'connect',
      };
      final allow = await showAppSheet<bool>(
        context: context,
        builder: (c) => StatefulBuilder(
          builder: (c, set) => ListView(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
            shrinkWrap: true,
            children: [
              Text('Device permissions', style: headline),
              gap(),
              Text(
                'Choose what to enable on this phone. You can change this later under Account.',
                style: muted,
              ),
              gap(),
              _toggle(
                form,
                'notifications',
                'Notifications and timer reminders',
                () => set(() {}),
              ),
              _toggle(
                form,
                'microphone',
                'Microphone for voice journal entries',
                () => set(() {}),
              ),
              pick(
                form,
                'steps',
                'Automatic steps',
                choices,
                (_) => set(() {}),
              ),
              if (form['steps'] != 'off')
                Text(
                  form['steps'] == 'phone'
                      ? 'Count in the background with an ongoing notification. Daily totals sync to your private server when you open Health.'
                      : 'Sync combined daily totals to your private server while Health is open.',
                  style: muted,
                ),
              gap(18),
              Text('Files, photos, music and camera', style: labelStyle),
              gap(6),
              Text(
                'Android shares only the files or photos you select. Device unlock uses the system prompt. Voice recording starts only when you tap Record.',
                style: muted,
              ),
              gap(18),
              actionButton(
                'Continue',
                Icons.check,
                () => Navigator.pop(c, true),
              ),
              TextButton(
                onPressed: () => Navigator.pop(c, false),
                child: const Text('Skip for now'),
              ),
            ],
          ),
        ),
      );
      if (!mounted || !current) {
        return;
      }
      if (allow == true) {
        if (form['notifications'] == true) {
          try {
            await const MethodChannel('lifeos/mind').invokeMethod('authorize');
          } on Object {
            /* optional */
          }
        }
        if (!mounted || !current) {
          return;
        }
        if (form['microphone'] == true) {
          try {
            await const MethodChannel('lifeos/mind')
                .invokeMethod('voicePermission');
          } on Object {
            /* optional */
          }
        }
        if (!mounted || !current) {
          return;
        }
        final chosen = await _chooseCounter(owner, form['steps']);
        if (mounted && current && chosen != form['steps']) {
          notice(
            context,
            'Step access is off. You can enable it later in Health.',
          );
        }
      }
      if (current && allow != null) {
        await LedgerApi.storage.write(key: 'setup/$owner', value: '1');
      }
    } on Object {
      if (mounted && again && current) {
        notice(context, 'Device permissions are unavailable.');
      }
    }
  }
}

class _SettingsHub extends StatefulWidget {
  const _SettingsHub(
    this.api,
    this.picker,
    this.logout, {
    super.key,
    this.directory = false,
  });
  final bool directory;
  final LedgerApi api;
  final VoidCallback picker;
  final Future<void> Function() logout;
  @override
  State<_SettingsHub> createState() => _SettingsHubState();
}

class _SettingsHubState extends _SessionPage<_SettingsHub> {
  final detailKey = GlobalKey<NavigatorState>();
  NavigatorState get detailNavigator =>
      detailKey.currentState ?? Navigator.of(context);
  @override
  LedgerApi get api => widget.api;
  @override
  Future<void> logout() => widget.logout();
  @override
  String endpoint(String cursor) =>
      widget.directory ? 'v1/settings/household' : 'v1/settings';
  Json get me => result['me'] ?? {};
  bool get owner => me['role'] == 'owner';
  Future<void> signOut() => logout();
  bool Function() scopeGuard() =>
      () => sessionActive;
  void refreshProfileHeader() {
    if (sessionActive) {
      unawaited(_header(context)?.refresh());
    }
  }

  Future<void> reload() async {
    await load();
    refreshProfileHeader();
  }

  void updateView(VoidCallback action) {
    if (sessionActive) {
      setState(action);
    }
  }

  Future<void> run(Future<void> Function() work) async {
    try {
      await work();
    } catch (e) {
      await fail(e);
    }
  }

  Future<bool> edit(
    String title,
    Json initial,
    FormBody body,
    Future<void> Function(Json values) save, {
    String button = 'Save',
    bool reloadOnSave = true,
  }) async {
    if (!sessionActive) {
      return false;
    }
    final current = scopeGuard();
    final changed = await detailNavigator.push<bool>(
      MaterialPageRoute(
        builder: (_) => Editor(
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
            } on ApiFailure catch (e) {
              if (e.code == 423) {
                throw const ApiFailure(
                  'Unlock Wellbeing in Health to manage the protected journal PIN.',
                );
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

  Future<void> openHousehold() async {
    if (!sessionActive || !owner) {
      return;
    }
    await detailNavigator.push<void>(
      MaterialPageRoute(
        // Directory notices must stay below confirmations pushed onto
        // the settings navigator, including after a password reset.
        builder: (_) => ScaffoldMessenger(
          child: _SettingsHub(
            widget.api,
            widget.picker,
            widget.logout,
            directory: true,
          ),
        ),
      ),
    );
    if (sessionActive) {
      await reload();
    }
  }

  String pinTitle(String id) => _t(switch (id) {
    'research' => 'Archived papers',
    'learning' => 'Academy · Courses',
    'markets' => 'Work Lab · Markets',
    'forecasts' => 'Work Lab · Forecasts',
    'atlas' => 'Games · Geography',
    'mesh' => 'Shield · Mesh',
    'health' => 'Health',
    'mind' => 'Health · Wellbeing',
    'mind-journal' => 'Health · Wellbeing · Journal',
    _ => _appLabels[id] ?? id,
  });
  Future<void> editPin(String id, {required bool remove}) async {
    if (!sessionActive) {
      return;
    }
    final enabled = (result['pins'] as List).contains(id);
    if (remove && !enabled) {
      return;
    }
    if (!enabled && !(result['pinTargets'] as List? ?? []).contains(id)) {
      return;
    }
    final title = pinTitle(id);
    final button = _t(
      remove
          ? 'Remove PIN'
          : enabled
          ? 'Change PIN'
          : 'Set PIN',
    );
    final path = id == 'finance' ? 'security' : id;
    final fields = OptionalPinFields();
    final saved = await edit(
      '$button · $title',
      {},
      (context, f, rebuild) => [
        if (remove)
          Text(
            _t('This removes only this PIN on all your devices.'),
            style: muted,
          )
        else
          ...fields.fields(f, rebuild, enabled: false),
        input(f, 'currentPassword', _t('Current password'), secret: true),
        if (result['totpEnabled'] == true)
          input(f, 'code', _t('Authenticator or recovery code'), secret: true),
      ],
      (f) async {
        await api.post(
          'v1/$path/pin',
          remove ? {...f, 'pin': '', 'confirmation': ''} : f,
        );
      },
      button: button,
    );
    if (saved && mounted && sessionActive) {
      notice(context, '$title · ${_t(remove ? "PIN removed" : "PIN saved")}');
    }
  }

  Future<void> pins() async {
    final ids = List<String>.from(result['pins'] ?? []);
    final optional = List<String>.from(result['pinTargets'] ?? [])
        .where((id) => id != 'research' && !ids.contains(id))
        .toList();
    void select(String id, {bool remove = false}) {
      Navigator.pop(context);
      unawaited(editPin(id, remove: remove));
    }

    await sheet(_t('App & feature PINs'), [
      Text(
        _t(
          ids.isEmpty
              ? 'No optional PINs are enabled.'
              : 'Each PIN applies to this account on all your devices.',
        ),
        style: muted,
      ),
      for (final id in ids)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          leading: const Icon(Icons.lock_outline),
          title: Text(pinTitle(id)),
          children: [
            ListTile(
              leading: const Icon(Icons.password),
              title: Text(_t('Change PIN')),
              onTap: () => select(id),
            ),
            ListTile(
              leading: Icon(Icons.lock_open_outlined, color: coral),
              title: Text(_t('Remove PIN')),
              onTap: () => select(id, remove: true),
            ),
          ],
        ),
      if (optional.isNotEmpty)
        ExpansionTile(
          initiallyExpanded: ids.isEmpty,
          tilePadding: EdgeInsets.zero,
          title: Text('${_t("Set PIN")} (${optional.length})'),
          leading: const Icon(Icons.add),
          children: [
            for (final id in optional)
              ListTile(
                title: Text(pinTitle(id)),
                trailing: const Icon(Icons.chevron_right),
                onTap: () => select(id),
              ),
          ],
        ),
      if (ids.contains('mind') &&
          !ids.contains('mind-journal') &&
          !optional.contains('mind-journal'))
        Text(
          _t(
            'Manage the protected journal PIN in Health after unlocking Wellbeing.',
          ),
          style: muted,
        ),
    ]);
  }

  Future<void> showRelease(Json item) => showDialog<void>(
    context: context,
    useSafeArea: true,
    builder: (ctx) => Material(
      color: Colors.transparent,
      child: ReleaseDialog(
        version: item['version'],
        highlights: rows(item['highlights']),
        saving: false,
        failed: false,
        onDismiss: () => Navigator.pop(ctx),
        onLater: () => Navigator.pop(ctx),
      ),
    ),
  );
  late final releaseArchive = ContentPacks.of(api).history();
  Widget releaseList(_PhoneHeaderState h) => FutureBuilder<List<Json>>(
    future: releaseArchive,
    builder: (context, snapshot) {
      if (snapshot.hasError) {
        return const Text('Release history is unavailable.');
      }
      if (!snapshot.hasData) {
        return const ListTile(title: Text('Loading release notes…'));
      }
      final history = snapshot.requireData;
      final current = history.first;
      final remote = h.release;
      return Column(
        children: [
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: const Icon(Icons.auto_awesome_outlined),
            title: Text('LifeOS ${current["version"]}'),
            subtitle: const Text('Installed · Release notes'),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => showRelease(current),
          ),
          const LifeOSCredits(),
          if (remote != null && h.newer)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text('LifeOS ${remote["versionName"]}'),
              subtitle: Text(
                remote['releaseNotes'] ??
                    'Release notes will be available after installation.',
              ),
            ),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: const Text('Previous releases'),
            children: [
              for (final item in history.skip(1))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text('LifeOS ${item["version"]}'),
                  subtitle: Text(
                    [
                      if (item['date'] != null) item['date'],
                      if (item['highlights'][0]['title'] ==
                          'Release highlights')
                        'Version summary'
                      else
                        item['highlights'][0]['title'],
                    ].join(' · '),
                  ),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => showRelease(item),
                ),
            ],
          ),
        ],
      );
    },
  );

  Future<void> updates(_PhoneHeaderState h) async {
    await showAppSheet<void>(
      context: context,
      builder: (ctx) => ValueListenableBuilder<int>(
        valueListenable: h.updateRevision,
        builder: (ctx, _, child) {
          final installedBuild = h.buildNumber,
              release = h.release,
              releaseError = h.releaseError,
              checkingRelease = h.loading,
              newerBuild = h.newer;
          final publishedVersion = release == null ? '' : h.version;
          return SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                section(_t('App updates'), [
                  pair(
                    _t('Installed'),
                    installedBuild == null
                        ? 'Unavailable'
                        : 'Build $installedBuild',
                  ),
                  pair(
                    _t('Latest version'),
                    release != null
                        ? publishedVersion
                        : checkingRelease
                        ? 'Checking…'
                        : 'Unavailable',
                  ),
                  gap(12),
                  const Text('Update channel'),
                  gap(8),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(value: 'stable', label: Text('Stable')),
                      ButtonSegment(value: 'beta', label: Text('Beta')),
                    ],
                    selected: {h.api.updateChannel},
                    onSelectionChanged:
                        checkingRelease || h.installing || h.switchingChannel
                        ? null
                        : (values) => h.selectChannel(values.first),
                  ),
                  gap(8),
                  Text(
                    h.api.updateChannel == 'beta'
                        ? 'Early builds on this device may be unstable. Return to Stable to wait for the next newer stable build.'
                        : 'Recommended for everyday use. Switching channels never downgrades this device.',
                    style: muted,
                  ),
                  SwitchListTile.adaptive(
                    contentPadding: EdgeInsets.zero,
                    secondary: const Icon(Icons.wifi_rounded),
                    title: const Text('Wi-Fi only'),
                    subtitle: Text(
                      windowsClient
                          ? 'Download app updates over Wi-Fi or Ethernet.'
                          : 'Wait for Wi-Fi before downloading updates.',
                    ),
                    value: h.updateWifiOnly,
                    onChanged: h.settingNetwork ? null : h.setUpdateNetwork,
                  ),
                  releaseList(h),
                  if (release != null) ...[
                    Material(
                      type: MaterialType.transparency,
                      child: ExpansionTile(
                        tilePadding: EdgeInsets.zero,
                        title: const Text('Release details'),
                        children: [
                          for (final item in const {
                            'channel': 'Channel',
                            'sizeBytes': 'Full installer (bytes)',
                            'minSdk': 'Minimum Android API',
                            'minimumApi': 'Minimum LifeOS API',
                            'maximumApi': 'Maximum LifeOS API',
                            'revision': 'Revision',
                          }.entries)
                            if ((release[item.key] ?? '') != '')
                              pair(
                                _t(item.value),
                                release[item.key].toString(),
                              ),
                          if ((release['releaseNotes'] ?? '') != '')
                            Text(
                              release['releaseNotes'].toString(),
                              style: muted,
                            ),
                          if ((release['signingCertSha256'] ?? '') != '')
                            ExpansionTile(
                              title: Text(
                                'Signing certificate · SHA-256',
                                style: labelStyle,
                              ),
                              tilePadding: EdgeInsets.zero,
                              children: [
                                SelectableText(
                                  release['signingCertSha256'].toString(),
                                  style: muted,
                                ),
                              ],
                            ),
                        ],
                      ),
                    ),
                  ],
                  if (releaseError != null)
                    Text(releaseError, style: TextStyle(color: amber))
                  else if (!checkingRelease && release == null)
                    Text(
                      windowsClient
                          ? 'No Windows release is published on this server.'
                          : 'No Android release is published on this server.',
                      style: muted,
                    )
                  else if (newerBuild) ...[
                    gap(8),
                    if (windowsClient)
                      appUpdate(context) ?? const SizedBox.shrink()
                    else
                      actionButton(
                        'Install update',
                        Icons.system_update,
                        h.installing || checkingRelease ? null : h.install,
                      ),
                  ] else if (!checkingRelease)
                    Text(
                      release!['versionCode'] == installedBuild
                          ? 'Your app is up to date.'
                          : 'Your installed build is newer than the server release.',
                      style: TextStyle(color: mint),
                    ),
                  gap(8),
                  TextButton.icon(
                    onPressed: checkingRelease || h.installing
                        ? null
                        : () => h.refresh(force: true),
                    icon: const Icon(Icons.refresh),
                    label: Text(
                      checkingRelease
                          ? 'Checking for updates…'
                          : 'Check for updates',
                    ),
                  ),
                ]),
              ],
            ),
          );
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final h = _header(context);
    return PopScope(
      canPop: widget.directory,
      child: Scaffold(
        appBar: AppBar(
          title: Text(_t(widget.directory ? 'Household' : 'LifeOS settings')),
          actions: appActions(context),
          bottom: appUpdate(context),
        ),
        bottomNavigationBar: appDock(widget.picker),
        body: SafeArea(
          child: Column(
            children: [
              progress,
              if (widget.directory)
                Expanded(
                  child: ListView(
                    padding: const EdgeInsets.all(16),
                    children: [if (owner) ...directoryEntries()],
                  ),
                )
              else if (h != null)
                Expanded(
                  child: _SettingsDirectory(
                    api: api,
                    detailKey: detailKey,
                    sections: {
                      if (me.isNotEmpty)
                        'Security': section(_t('Security'), [
                          tile(
                            Icons.pin_outlined,
                            _t('App & feature PINs'),
                            _t('Set, change or remove a PIN'),
                            pins,
                          ),
                          tile(
                            Icons.security_outlined,
                            _t('Security & devices'),
                            _t('Manage sign-ins, passkeys and device locks.'),
                            securitySettings,
                          ),
                        ]),
                      if (me.isNotEmpty) 'Privacy Center': _PrivacyCenter(api),
                      'Narration': section('Narration', [
                        NarrationSettings(api: api),
                      ]),
                      if (result['pinTargets'] is List)
                        for (final c in _centers.entries)
                          c.key: _ControlCenter(
                            c.key,
                            api,
                            (result['pinTargets'] as List).cast<String>(),
                            key: ValueKey(c.key),
                          ),
                      'Preferences': section(_t('Preferences'), [
                        tile(
                          Icons.system_update_outlined,
                          _t('App updates'),
                          h.newer
                              ? 'Update available · ${h.version}'
                              : h.buildNumber == null
                              ? windowsClient
                                    ? 'Windows'
                                    : 'Android'
                              : windowsClient
                              ? 'Windows · $_desktopVersion'
                              : 'Android · Build ${h.buildNumber}',
                          () => updates(h),
                        ),
                        if (h.releaseError != null)
                          ListTile(
                            title: const Text('Update check failed'),
                            subtitle: Text(h.releaseError!),
                            trailing: const Icon(Icons.refresh),
                            onTap: () => h.refresh(force: true),
                          ),
                        tile(
                          Icons.inventory_2_outlined,
                          'LifeOS Packages',
                          'Import, format prompt and history',
                          () => windowsClient
                              ? openLifePackages(context, api)
                              : detailNavigator.push(
                                  MaterialPageRoute<void>(
                                    builder: (_) => _Packages(api),
                                  ),
                                ),
                        ),
                        tile(
                          Icons.tune,
                          'Appearance',
                          'Theme, text, time and app order',
                          preferences,
                        ),
                      ]),
                      if (me.isNotEmpty && owner)
                        'Household': section(_t('Household'), [
                          tile(
                            Icons.people_outline,
                            _t('Members & invitations'),
                            _t('Household access'),
                            openHousehold,
                          ),
                          tile(
                            Icons.dns_outlined,
                            _t('Server'),
                            _t('Server resources and recovery'),
                            () async {
                              if (!sessionActive || !owner) {
                                return;
                              }
                              await detailNavigator.push<void>(
                                MaterialPageRoute(
                                  builder: (_) => _ServerStatus(
                                    widget.api,
                                    widget.picker,
                                    widget.logout,
                                  ),
                                ),
                              );
                              if (sessionActive) {
                                await reload();
                              }
                            },
                          ),
                        ]),
                      if (me.isNotEmpty)
                        'Your account': section(_t('Your account'), [
                          tile(
                            Icons.dns_outlined,
                            'Connected server',
                            api.origin,
                            () => showDialog<void>(
                              context: context,
                              builder: (c) => AlertDialog(
                                title: const Text('Connect another device'),
                                content: SingleChildScrollView(
                                  child: Column(
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      if (api.origin.length < 512)
                                        QrImageView(
                                          data: api.origin,
                                          size: 200,
                                          backgroundColor: Colors.white,
                                        ),
                                      gap(16),
                                      SelectableText(api.origin),
                                      gap(12),
                                      const Text(
                                        'This code contains only the server address. Sign in separately. To switch servers, sync your changes, sign out and choose the address on the sign-in screen.',
                                      ),
                                    ],
                                  ),
                                ),
                                actions: [
                                  TextButton(
                                    onPressed: () => Navigator.pop(c),
                                    child: const Text('Done'),
                                  ),
                                ],
                              ),
                            ),
                          ),
                          tile(
                            Icons.portrait_outlined,
                            'Profile photo',
                            'Choose or remove your photo',
                            profileSettings,
                          ),
                          tile(
                            Icons.alternate_email_rounded,
                            'Email address',
                            me['email'] ?? '',
                            () => profileSettings(email: true),
                          ),
                          tile(
                            Icons.person_outline,
                            'Display name',
                            me['name'] ?? '',
                            () => edit(
                              'Profile',
                              {
                                'name': me['name'],
                                if (owner) 'household': result['household'],
                              },
                              (context, f, rebuild) => [
                                input(f, 'name', 'Full name'),
                                if (owner) input(f, 'household', 'Household'),
                              ],
                              (f) async {
                                await api.post('profile', f);
                              },
                            ),
                          ),
                          tile(
                            Icons.key_outlined,
                            _t('Change password'),
                            'Sign in with your current password',
                            () => edit(
                              'Change password',
                              {'name': me['name']},
                              (context, f, rebuild) => [
                                input(
                                  f,
                                  'currentPassword',
                                  'Current password',
                                  secret: true,
                                ),
                                input(
                                  f,
                                  'password',
                                  'New password',
                                  secret: true,
                                  check: (s) => s.length < 12
                                      ? 'At least 12 characters'
                                      : null,
                                ),
                                input(
                                  f,
                                  'confirm',
                                  'Repeat new password',
                                  secret: true,
                                  check: (s) => s != f['password']
                                      ? 'Passwords must match'
                                      : null,
                                ),
                              ],
                              (f) async {
                                f.remove('confirm');
                                await api.post('profile', f);
                              },
                            ),
                            tint: blue,
                          ),
                        ]),
                    },
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _SettingsDirectory extends StatefulWidget {
  const _SettingsDirectory({
    required this.sections,
    required this.detailKey,
    required this.api,
  });
  final LedgerApi api;
  final GlobalKey<NavigatorState> detailKey;
  final Map<String, Widget> sections;
  @override
  State<_SettingsDirectory> createState() => _SettingsDirectoryState();
}

class _SettingsDirectoryState extends State<_SettingsDirectory> {
  final search = TextEditingController();
  final focus = FocusNode(debugLabel: 'Search settings');
  String? prior;
  bool wideBefore = false;
  String get widthKey => 'settings.width.${widget.api.transfers.scope}';
  double? width;
  @override
  void initState() {
    super.initState();
    final key = widthKey;
    unawaited(
      LedgerApi.storage
          .read(key: key)
          .then((raw) {
            final saved = double.tryParse(raw ?? '');
            if (saved != null &&
                saved.isFinite &&
                mounted &&
                key == widthKey &&
                width == null) {
              setState(() => width = saved);
            }
          })
          .catchError((_) {}),
    );
  }

  void saveWidth() {
    final key = widthKey;
    final value = width;
    unawaited(
      (value == null
              ? LedgerApi.storage.delete(key: key)
              : LedgerApi.storage.write(key: key, value: value.toString()))
          .catchError((_) {}),
    );
  }

  @override
  void dispose() {
    focus.dispose();
    search.dispose();
    super.dispose();
  }

  static const terms = <String, String>{
    'Your account': 'photo profile name email password',
    'Privacy Center': 'data privacy permissions export delete server diagnostics sync phone tracking',
    'Security': 'pin sign in passkey devices lock authenticator verification',
    'Preferences': 'appearance language updates packages theme text size order',
    'Notifications': 'inbox alert reminders',
    'Narration': 'voice listen speech offline',
    'Storage & offline': 'downloads transfer disk cache',
    'Household': 'members invitation server recovery',
  };

  String? selected;
  static const pages = <String, (IconData, Color)>{
    'Your account': (Icons.person_outline_rounded, Color(0xff80c4ff)),
    'Privacy Center': (Icons.shield_outlined, Color(0xff6ddcc8)),
    'Security': (Icons.lock_outline_rounded, Color(0xff60d9c3)),
    'Preferences': (Icons.tune_rounded, Color(0xffb7a0ff)),
    'Notifications': (Icons.notifications_none_rounded, Color(0xffffbc78)),
    'Narration': (Icons.graphic_eq_rounded, Color(0xff73d8e5)),
    'Storage & offline': (Icons.folder_outlined, Color(0xff8db9ff)),
    'Household': (Icons.group_outlined, Color(0xfff79daa)),
  };
  void choose(String? key) {
    FocusManager.instance.primaryFocus?.unfocus();
    widget.detailKey.currentState?.popUntil((r) => r.isFirst);
    setState(() => selected = key);
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final layout = NativeLayout.of(context, box.maxWidth);
      final wide = layout.panes > 1;
      if (!wide && wideBefore && selected == null && prior != null) {
        selected = prior;
      }
      wideBefore = wide;
      final keys = pages.keys.where(widget.sections.containsKey);
      final current = keys.contains(selected)
          ? selected
          : wide
          ? keys.firstOrNull
          : null;
      prior = current;
      final scheme = Theme.of(context).colorScheme;
      final phrase = search.text.trim().toLowerCase();
      final available = keys
          .where(
            (id) => phrase
                .split(' ')
                .every(('${_t(id)} ${terms[id] ?? ''}').toLowerCase().contains),
          )
          .toList();
      final overview = WorkspaceArt(
        app: 'settings',
        child: ListView(
          key: const PageStorageKey('settings-directory'),
          primary: false,
          padding: EdgeInsets.all(wide ? 14 : layout.gutter),
          children: [
            TextField(
              controller: search,
              focusNode: focus,
              textInputAction: TextInputAction.search,
              onChanged: (_) => setState(() {}),
              onSubmitted: (_) {
                if (available.isNotEmpty) {
                  choose(available.first);
                }
              },
              decoration: InputDecoration(
                prefixIcon: const Icon(Icons.search),
                hintText: _t('Search settings'),
                suffixIcon: phrase.isEmpty
                    ? null
                    : IconButton(
                        tooltip: 'Clear search',
                        onPressed: () => setState(search.clear),
                        icon: const Icon(Icons.close),
                      ),
              ),
            ),
            gap(12),
            if (available.isEmpty)
              empty(
                'No settings match this search.',
                action: 'Clear search',
                run: () => setState(search.clear),
                icon: Icons.search_off,
              ),
            for (final id in available)
              Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: ListTile(
                  key: ValueKey('settings-nav/$id'),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                  ),
                  contentPadding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 3,
                  ),
                  selected: current == id,
                  selectedTileColor: scheme.primary.withValues(alpha: .12),
                  leading: Container(
                    width: 36,
                    height: 36,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      color: pages[id]!.$2.withValues(alpha: .15),
                      borderRadius: BorderRadius.circular(11),
                    ),
                    child: Icon(
                      pages[id]!.$1,
                      size: 21,
                      color: scheme.brightness == Brightness.dark
                          ? pages[id]!.$2
                          : Color.lerp(pages[id]!.$2, Colors.black, .48),
                    ),
                  ),
                  title: Text(
                    _t(id),
                    style: const TextStyle(fontWeight: FontWeight.w600),
                  ),
                  trailing: wide
                      ? null
                      : const Icon(Icons.chevron_right_rounded, size: 18),
                  onTap: () => choose(id),
                ),
              ),
          ],
        ),
      );
      if (current == null) {
        return PaneActions(
          actions: [
            NativeAction(
              'Search settings',
              Icons.search,
              focus.requestFocus,
              allowed: () => mounted,
              shortcut: const SingleActivator(
                LogicalKeyboardKey.keyF,
                control: true,
              ),
            ),
          ],
          child: overview,
        );
      }
      final panel = widget.sections[current]!;
      final body = Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (!wide)
            Padding(
              padding: const EdgeInsets.only(left: 12),
              child: TextButton.icon(
                onPressed: () => choose(null),
                icon: const Icon(Icons.arrow_back_rounded, size: 18),
                label: const Text('All settings'),
              ),
            ),
          Expanded(
            child: LifePageStorage(
              child: SingleChildScrollView(
                key: PageStorageKey('settings/$current'),
                primary: false,
                padding: EdgeInsets.all(layout.gutter),
                child: Align(
                  alignment: Alignment.topCenter,
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 820),
                    child: LayoutBuilder(
                      builder: (_, bounds) => NativePaneWidth(
                        width: bounds.maxWidth,
                        child: panel is _ControlCenter
                            ? section(current, [panel])
                            : panel,
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
      );
      final pane = NavigatorPopHandler<Object?>(
        onPopWithResult: (value) => widget.detailKey.currentState?.pop(value),
        child: Navigator(
          key: widget.detailKey,
          pages: [
            MaterialPage<void>(
              key: const ValueKey('settings-panel'),
              child: body,
            ),
          ],
          onDidRemovePage: (_) {},
        ),
      );
      if (wide) {
        final maxWidth = math.min(420.0, box.maxWidth * .43);
        final w = (width ?? (box.maxWidth * .28).clamp(248.0, 308.0)).clamp(
          232.0,
          maxWidth,
        );
        return PaneActions(
          actions: [
            NativeAction(
              'Search settings',
              Icons.search,
              focus.requestFocus,
              allowed: () => mounted,
              shortcut: const SingleActivator(
                LogicalKeyboardKey.keyF,
                control: true,
              ),
            ),
          ],
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(width: w, child: overview),
              PaneDivider(
                value: w,
                minimum: 232,
                maximum: maxWidth,
                label: 'Resize settings navigation',
                changed: (v) => setState(() => width = v),
                finished: saveWidth,
                reset: () {
                  setState(() => width = null);
                  saveWidth();
                },
              ),
              Expanded(child: pane),
            ],
          ),
        );
      }
      return PopScope(
        canPop: false,
        onPopInvokedWithResult: (popped, _) {
          if (!popped && !(widget.detailKey.currentState?.canPop() ?? false)) {
            choose(null);
          }
        },
        child: pane,
      );
    },
  );
}

class LifeOSCredits extends StatelessWidget {
  const LifeOSCredits({
    super.key,
    this.source = const String.fromEnvironment('LIFEOS_SOURCE_URL'),
  });
  final String source;

  static final _revision = RegExp(
    r'^https://[A-Za-z0-9][A-Za-z0-9.-]*/[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*/tree/[a-f0-9]{40}$',
  );

  Future<void> _openSource(BuildContext context) async {
    try {
      if (await links.launchUrl(
        Uri.parse(source),
        mode: links.LaunchMode.externalApplication,
      )) {
        return;
      }
    } catch (_) {
      // A device may have no external browser. Keep a selectable URL available.
    }
    if (!context.mounted) return;
    await showDialog<void>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Source for this version'),
        content: SelectableText(source),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Close'),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SelectableText(
          'Copyright © 2027 Mohab Gabber\nContact · mohab.gabber@aktyvus.org',
        ),
        Wrap(
          spacing: 8,
          children: [
            if (_revision.hasMatch(source))
              TextButton.icon(
                onPressed: () => _openSource(context),
                icon: const Icon(Icons.code),
                label: const Text('Source for this version'),
              ),
            TextButton(
              onPressed: () => showDialog<void>(
                context: context,
                builder: (c) => AlertDialog(
                  title: const Text('LifeOS license'),
                  content: SizedBox(
                    width: 560,
                    child: FutureBuilder<List<String>>(
                      future: Future.wait([
                        for (final name in ['NOTICE', 'LICENSE'])
                          rootBundle.loadString('assets/legal/$name'),
                      ]),
                      builder: (_, snapshot) {
                        if (snapshot.hasError) {
                          return const Text(
                            'License unavailable. Contact mohab.gabber@aktyvus.org.',
                          );
                        }
                        if (!snapshot.hasData) {
                          return const LinearProgressIndicator();
                        }
                        return SingleChildScrollView(
                          child: SelectableText(
                            snapshot.requireData.join('\n'),
                          ),
                        );
                      },
                    ),
                  ),
                  actions: [
                    TextButton(
                      onPressed: () => Navigator.pop(c),
                      child: const Text('Close'),
                    ),
                  ],
                ),
              ),
              child: const Text('LifeOS license'),
            ),
            TextButton(
              onPressed: () =>
                  showLicensePage(context: context, applicationName: 'LifeOS'),
              child: const Text('Third-party notices'),
            ),
          ],
        ),
      ],
    );
  }
}
