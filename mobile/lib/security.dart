part of 'main.dart';

const _security = 'v1/security';
const _timeouts = {
  '-1': 'Off',
  '0': 'Immediately',
  '1': 'After 1 minute',
  '5': 'After 5 minutes',
  '15': 'After 15 minutes',
};

class _ProtectedRoutes extends NavigatorObserver {
  final _stack = <Route<dynamic>>[];
  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.add(route);
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.remove(route);
  }

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.remove(route);
  }

  void clear() {
    for (final route in _stack.reversed.toList()) {
      if (route.isActive && !route.isFirst) navigator?.removeRoute(route);
    }
  }
}

String? _checkPin(String value) =>
    RegExp(r'^\d{6,12}$').hasMatch(value) ? null : 'Enter 6 to 12 digits';

// This is the only path back to the financial dashboard. A local device
// challenge never grants a remote PIN session. Every unlock reads fresh state.
class _AccessGate {
  _AccessGate(this.host);
  final _SessionState host;
  LedgerApi get api => host.api;
  Timer? pinTimer, backgroundTimer;
  DateTime? away;
  int transition = 0;
  bool deviceVerified = false,
      pinEnabled = false,
      pinRequired = false,
      passwordRequired = false,
      recovery = false;
  bool supportsSecurity = false;
  bool get current => host.mounted && api.token.isNotEmpty;
  void bind() {
    api.lockRequired = locked;
    api.accessDisabled = disabled;
    api.leaseExpired = expired;
    api.manualLock = manual;
    api.financeStatus = status;
  }

  void dispose() {
    api.audioStrip.value?.close();
    transition++;
    pinTimer?.cancel();
    backgroundTimer?.cancel();
    api.lockRequired = null;
    api.accessDisabled = null;
    api.leaseExpired = null;
    api.manualLock = null;
    api.financeStatus = null;
  }

  void discard({bool switching = false}) {
    api.changeAccess(switching: switching);
    api.iconLights.value = {};
    api.syncDevice = '';
    if (!switching) {
      api.suspendedRecord = null;
      api.preferences.value = {};
    }
    host.state = {};
    host.form = {};
    host.widget.dropRoutes?.call();
    final messenger = ScaffoldMessenger.maybeOf(host.context);
    messenger?.clearSnackBars();
    messenger?.removeCurrentSnackBar();
    FocusManager.instance.primaryFocus?.unfocus();
  }

  void disabled() {
    if (!current || host.route == 'disabled') return;
    unawaited(api.purgePending());
    pinTimer?.cancel();
    backgroundTimer?.cancel();
    pinEnabled = pinRequired = false;
    discard();
    host.change('disabled');
  }

  void expired() {
    if (!current || host.route != 'home') return;
    discard();
    host.change('recheck');
    host.redraw(
      () => host.error = 'The offline access window expired. Reconnect to refresh permissions.',
    );
  }

  void reset() {
    transition++;
    unawaited(api.purgePending());
    pinTimer?.cancel();
    backgroundTimer?.cancel();
    away = null;
    restoreLauncher = false;
    deviceVerified = pinEnabled = pinRequired = passwordRequired = recovery =
        supportsSecurity = false;
    discard();
    api.obscured.value = false;
  }

  bool allowDevice() {
    if (api.deviceTimeout < 0 || deviceVerified) return true;
    deviceBarrier();
    return false;
  }

  bool restoreLauncher = false;
  String resumeApp = "launcher";
  void deviceBarrier() {
    if (!current || host.route == 'device') return;
    resumeApp = host.route;
    restoreLauncher = const {
      'launcher',
      'settings',
      'cinema',
      'music',
      'daily',
      'health',
      'mind',
      'hobbies',
      'atlas',
      'toolbox',
      'research',
      'learning',
      'shield',
    }.contains(host.route);
    deviceVerified = false;
    discard();
    host.change('device');
  }

  void locked() {
    if (!current ||
        pinRequired && (host.route == 'unlock' || host.route == 'device')) {
      return;
    }
    pinTimer?.cancel();
    pinEnabled = pinRequired = supportsSecurity = true;
    passwordRequired = recovery = false;
    discard();
    host.change(
      api.deviceTimeout >= 0 && !deviceVerified ? 'device' : 'unlock',
    );
    unawaited(readRequirements());
  }

  Future<void> readRequirements() async {
    final revision = api.accessRevision;
    try {
      final info = await api.request(_security);
      if (!current || revision != api.accessRevision || !pinRequired) return;
      host.redraw(() => passwordRequired = info['needsPassword'] == true);
    } catch (e) {
      if (current &&
          revision == api.accessRevision &&
          e is ApiFailure &&
          e.code == 401) {
        await host.logout();
      }
    }
  }

  void status(Json state) {
    final settings =
        state['financeLock'] ??
        (state.containsKey('pinEnabled') ? state : null);
    if (settings is! Json || !current) return;
    supportsSecurity = true;
    pinEnabled = settings['pinEnabled'] == true;
    passwordRequired = settings['needsPassword'] == true;
    pinTimer?.cancel();
    if (!pinEnabled) {
      pinRequired = false;
      return;
    }
    final expiry = DateTime.tryParse(settings['expiresAt'] ?? '');
    final duration =
        expiry?.difference(DateTime.now()) ?? const Duration(minutes: 15);
    if (settings['locked'] == true || duration <= Duration.zero) {
      locked();
      return;
    }
    pinTimer = Timer(duration, locked);
  }

  Future<void> manual() async {
    if (!current) return;
    if (api.deviceTimeout >= 0) deviceVerified = false;
    if (pinEnabled) {
      pinTimer?.cancel();
      pinRequired = true;
      discard();
      host.change(api.deviceTimeout >= 0 ? 'device' : 'unlock');
      final revision = api.accessRevision;
      await host.attempt(() async {
        await api.post('$_security/lock', {});
        if (current && revision == api.accessRevision) await readRequirements();
      });
    } else if (api.deviceTimeout >= 0) {
      deviceBarrier();
    }
  }

  void lifecycle(AppLifecycleState phase) {
    final stamp = ++transition;
    if (phase != AppLifecycleState.resumed) {
      if ((phase == AppLifecycleState.hidden ||
              phase == AppLifecycleState.paused) &&
          !api.authenticating &&
          current) {
        api.obscured.value = true;
        away ??= DateTime.now();
        if (api.deviceTimeout >= 0) {
          backgroundTimer?.cancel();
          final remaining =
              Duration(minutes: api.deviceTimeout) -
              DateTime.now().difference(away!);
          if (remaining <= Duration.zero) {
            deviceBarrier();
          } else {
            backgroundTimer = Timer(remaining, deviceBarrier);
          }
        }
      }
      return;
    }
    backgroundTimer?.cancel();
    if (away != null &&
        current &&
        !api.authenticating &&
        api.deviceTimeout >= 0 &&
        DateTime.now().difference(away!) >=
            Duration(minutes: api.deviceTimeout)) {
      deviceBarrier();
    }
    final wasAway = away != null;
    away = null;
    api.obscured.value = false;
    if (wasAway && current && supportsSecurity && host.route == 'home') {
      unawaited(recheck(stamp));
    }
  }

  Future<void> recheck(int stamp) async {
    final revision = api.accessRevision;
    try {
      final security = await api.request(_security);
      if (stamp == transition && current && revision == api.accessRevision) {
        status(security);
      }
    } catch (e) {
      if (stamp != transition || !current || revision != api.accessRevision) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await host.logout();
      } else if (!api.locked(e)) {
        discard();
        host.change('recheck');
        host.redraw(() => host.error = reason(e));
      }
    } finally {
      if (host.mounted && stamp == transition) api.obscured.value = false;
    }
  }

  Future<void> unlock() async {
    try {
      if (host.route == 'device') {
        final revision = api.accessRevision;
        await api.authenticateDevice();
        if (!current || revision != api.accessRevision) return;
        deviceVerified = true;
        if (api.offlineStart &&
            !pinRequired &&
            (!restoreLauncher || resumeApp == 'launcher')) {
          restoreLauncher = false;
          await host.offlineHome();
          return;
        }
        if (restoreLauncher) {
          restoreLauncher = false;
          if (resumeApp == 'launcher') {
            await host.returnHome();
          } else {
            host.launch(resumeApp);
          }
          return;
        }
        if (pinRequired) {
          host.change('unlock');
          await readRequirements();
          return;
        }
      } else if (host.route == 'unlock') {
        if (!host.formKey.currentState!.validate()) return;
        final body = <String, dynamic>{
          if (passwordRequired || recovery)
            'currentPassword': host.form['currentPassword']
          else
            'pin': host.form['pin'],
        };
        final revision = api.accessRevision;
        await api.post('$_security/unlock', body);
        if (!current || revision != api.accessRevision) return;
        host.form = {};
        final security = await api.request(_security);
        if (!current || revision != api.accessRevision) return;
        if (security['locked'] == true) {
          throw const ApiFailure('Finance is still locked.');
        }
        pinRequired = passwordRequired = recovery = false;
        status(security);
      }
      await host.open();
    } on ApiFailure catch (e) {
      if (e.code == 401) {
        await host.logout();
        return;
      }
      if (e.code == 428 && host.route == 'unlock') {
        passwordRequired = true;
        host.form = {};
      }
      if (e.code == 423) locked();
      rethrow;
    }
  }

  Widget barrier() {
    final device = host.route == 'device';
    final disabled = host.route == 'disabled';
    final retry = host.route == 'recheck' || disabled;
    final password = passwordRequired || recovery;
    return PopScope(
      canPop: false,
      child: Scaffold(
        bottomNavigationBar: device || api.openLibrary == null
            ? null
            : appDock(api.openLibrary!),
        body: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 440),
                child: Form(
                  key: host.formKey,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Icon(Icons.lock_outline, size: 44, color: mint),
                      gap(),
                      Text(
                        disabled
                            ? 'Finance access is disabled'
                            : device
                            ? 'LifeOS locked'
                            : retry
                            ? 'Reconnect securely'
                            : 'Finance locked',
                        style: headline,
                        textAlign: TextAlign.center,
                      ),
                      gap(),
                      Text(
                        disabled
                            ? 'Contact the household owner to restore access. You can sign out or check again.'
                            : device
                            ? 'Authenticate using your Android device lock.'
                            : retry
                            ? 'Check your session before reopening Finance.'
                            : passwordRequired
                            ? 'Enter your account password after repeated PIN attempts.'
                            : password
                            ? 'Recover access with your account password.'
                            : 'Enter your Finance PIN to unlock for 15 minutes.',
                        style: muted,
                      ),
                      gap(),
                      if (!device && !retry)
                        if (password)
                          input(
                            host.form,
                            'currentPassword',
                            'Account password',
                            secret: true,
                          )
                        else
                          input(
                            host.form,
                            'pin',
                            'Finance PIN',
                            secret: true,
                            keyboard: TextInputType.number,
                            check: _checkPin,
                          ),
                      if (host.error.isNotEmpty) ...[
                        Text(host.error, style: TextStyle(color: coral)),
                        gap(),
                      ],
                      FilledButton(
                        onPressed: host.busy
                            ? null
                            : () => host.attempt(unlock),
                        child: Text(retry ? 'Retry' : 'Unlock'),
                      ),
                      if (!device && !retry && !passwordRequired)
                        TextButton(
                          onPressed: host.busy
                              ? null
                              : () => host.redraw(() {
                                  recovery = !recovery;
                                  host.form = {};
                                  host.error = '';
                                }),
                          child: Text(
                            recovery
                                ? 'Use Finance PIN'
                                : 'Use password instead',
                          ),
                        ),
                      TextButton(
                        onPressed: host.busy
                            ? null
                            : () => host.attempt(() async {
                                try {
                                  await api.post('logout', {});
                                } finally {
                                  await host.logout();
                                }
                              }),
                        child: Text(_t('Sign out')),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

extension _SecuritySettings on _SettingsHubState {
  Future<void> securitySettings() async {
    if (!sessionActive) return;
    final current = scopeGuard();
    await detailNavigator.push<void>(
      MaterialPageRoute(
        builder: (_) => _AccountSecurityPage(home: this, current: current),
      ),
    );
    if (current()) updateView(() {});
  }
}

class _AccountSecurityPage extends StatefulWidget {
  const _AccountSecurityPage({required this.home, required this.current});
  final _SettingsHubState home;
  final bool Function() current;
  @override
  State<_AccountSecurityPage> createState() => _AccountSecurityPageState();
}

class _AccountSecurityPageState extends _SessionPage<_AccountSecurityPage> {
  _SettingsHubState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _security;
  bool get totp => result['totpEnabled'] == true;

  late Future<DeviceGate> gate = ClientPlatform.of(
    windowsClient ? TargetPlatform.windows : TargetPlatform.android,
  ).deviceGate();
  String gateLabel(DeviceGate type) => switch (type) {
    DeviceGate.hello => 'Windows Hello',
    DeviceGate.screenLock => 'Android screen lock',
    DeviceGate.biometric => 'Android authentication',
    DeviceGate.unavailable => 'Device lock unavailable',
  };
  Future<void> deviceSettings() async {
    final available = await ClientPlatform.of(
      windowsClient ? TargetPlatform.windows : TargetPlatform.android,
    ).deviceGate();
    if (!sessionActive) return;
    if (available == DeviceGate.unavailable) {
      if (mounted) setState(() => gate = Future.value(available));
      return;
    }
    final saved = await home.edit(
      'Device lock',
      {'timeout': '${api.deviceTimeout}'},
      (context, f, rebuild) => [
        section(_t(gateLabel(available)), [
          pick(
            f,
            'timeout',
            'Lock after leaving the app',
            _timeouts,
            (_) => rebuild(),
          ),
          Text(
            'Use ${gateLabel(available)} when LifeOS starts and after the selected time away. Locking clears unsaved drafts. Your Finance PIN stays separate.',
            style: muted,
          ),
        ]),
      ],
      (f) async {
        if (sessionActive) await api.setDeviceTimeout(int.parse(f['timeout']));
      },
      reloadOnSave: false,
    );
    if (saved && sessionActive) setState(() {});
  }

  Future<void> securityAction(
    String action,
    String title, {
    bool remove = false,
    String? target,
    Json? setup,
  }) async {
    if (!sessionActive) return;
    final setting = action == 'pin' && !remove,
        revoking = action == 'revoke',
        confirming = action == 'totp/confirm';
    Json? response;
    final done = await home.edit(
      title,
      {},
      (context, f, rebuild) => [
        section('Verify your account', [
          if (confirming) ...[
            if ((setup!['uri'] as String?)?.startsWith('otpauth://totp/') ==
                true) ...[
              Text(
                'Scan this QR code in your authenticator app, then enter its six-digit code below.',
                style: muted,
              ),
              gap(),
              Center(
                child: QrImageView(
                  data: setup['uri'],
                  size: 224,
                  padding: const EdgeInsets.all(20),
                  backgroundColor: Colors.white,
                  errorCorrectionLevel: QrErrorCorrectLevel.M,
                  semanticsLabel: 'LifeOS authenticator setup QR code',
                  errorStateBuilder: (context, error) => const Text(
                    'Use the manual setup key below.',
                    style: TextStyle(color: Colors.black),
                  ),
                ),
              ),
              ExpansionTile(
                tilePadding: EdgeInsets.zero,
                title: const Text('Can’t scan? Enter the setup key manually'),
                children: [
                  Text(
                    'Choose a time-based key and keep it private.',
                    style: muted,
                  ),
                  SelectableText(setup['secret'], style: heading),
                ],
              ),
            ] else ...[
              Text(
                'Enter this time-based setup key in your authenticator app.',
                style: muted,
              ),
              SelectableText(setup['secret'], style: heading),
            ],
            gap(),
          ],
          if (setting) ...[
            input(
              f,
              'pin',
              'New Finance PIN',
              secret: true,
              keyboard: TextInputType.number,
              check: _checkPin,
            ),
            input(
              f,
              'confirmation',
              'Confirm Finance PIN',
              secret: true,
              keyboard: TextInputType.number,
              check: (v) => v == f['pin'] ? null : 'PINs must match',
            ),
            Text(
              'Use 6 to 12 digits. Other sessions will need to unlock Finance again.',
              style: muted,
            ),
            gap(),
          ],
          if (action == 'totp/disable') ...[
            Text(
              'Future sign-ins will no longer require an authenticator code.',
              style: muted,
            ),
            gap(),
          ],
          if (revoking) ...[
            Text(
              target == 'all'
                  ? 'This signs out every session, including this device.'
                  : 'This signs out the selected session.',
              style: muted,
            ),
            gap(),
          ],
          input(f, 'currentPassword', 'Current password', secret: true),
          if (totp || confirming)
            input(
              f,
              'code',
              confirming
                  ? 'Authenticator code'
                  : 'Authenticator or recovery code',
              secret: true,
              keyboard: confirming ? TextInputType.number : null,
              check: confirming
                  ? (v) => RegExp(r'^\d{6}$').hasMatch(v)
                        ? null
                        : 'Enter a six-digit code'
                  : null,
            ),
        ]),
      ],
      (f) async {
        if (!sessionActive) return;
        if (revoking) f['id'] = target;
        if (action == 'pin' && remove) {
          f.addAll({'pin': '', 'confirmation': ''});
        }
        response = await api.post('$_security/$action', f);
      },
      button: action == 'totp/start' ? 'Get QR code' : title,
      reloadOnSave: false,
    );
    if (!mounted || !done || !sessionActive || response == null) return;
    if (revoking && target == 'all') {
      await home.signOut();
      return;
    }
    if (action == 'totp/start') {
      final pairing = response!;
      if ((pairing['secret'] ?? '') == '') {
        notice(context, 'Authenticator setup was unavailable.');
        return;
      }
      await securityAction(
        'totp/confirm',
        'Enable authenticator',
        setup: pairing,
      );
      if (sessionActive) await load();
      return;
    }
    if (confirming) {
      final codes = (response!['recoveryCodes'] as List? ?? []).cast<String>();
      await home.sheet('Save your recovery codes', [
        Text(
          'Each code works once. Store these codes privately now. They will not be shown again.',
          style: muted,
        ),
        gap(),
        SelectableText(codes.join('\n'), style: heading),
        gap(),
        FilledButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('I saved the codes'),
        ),
      ]);
    }
    if (!sessionActive) return;
    await load();
    if (sessionActive) await home.reload();
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final connected = result['me']?['id'] == home.me['id'];
    final sessions = rows(result['sessions']);
    return Scaffold(
      appBar: AppBar(title: Text(_t('Security & devices'))),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                FutureBuilder<DeviceGate>(
                  future: gate,
                  builder: (context, snapshot) {
                    if (!snapshot.hasData) return const SizedBox.shrink();
                    final type = snapshot.data!;
                    return section(_t('Device lock'), [
                      if (type != DeviceGate.unavailable)
                        tile(
                          type == DeviceGate.screenLock
                              ? Icons.screen_lock_portrait_outlined
                              : Icons.fingerprint,
                          _t(gateLabel(type)),
                          _timeouts['${api.deviceTimeout}'] ?? 'Off',
                          deviceSettings,
                        )
                      else ...[
                        Text(
                          windowsClient
                              ? 'Set up Windows Hello under Accounts → Sign-in options, then check again.'
                              : 'Set up a screen lock in Android settings, then check again.',
                          style: muted,
                        ),
                        TextButton.icon(
                          onPressed: () => setState(
                            () => gate = ClientPlatform.of(
                              windowsClient
                                  ? TargetPlatform.windows
                                  : TargetPlatform.android,
                            ).deviceGate(),
                          ),
                          icon: const Icon(Icons.refresh),
                          label: const Text('Check again'),
                        ),
                      ],
                      if (api.deviceTimeout >= 0)
                        actionButton(
                          _t('Lock now'),
                          Icons.lock_outline,
                          api.manualLock,
                        ),
                    ]);
                  },
                ),
                progress,
                if (connected) ...[
                  section(_t('Two-step verification'), [
                    Text(
                      totp ? 'Authenticator enabled' : 'Require a code from an authenticator when signing in.',
                      style: muted,
                    ),
                    if (totp)
                      pair(
                        'Recovery codes left',
                        "${result['recoveryRemaining']}",
                      ),
                    if (totp)
                      TextButton(
                        onPressed: () => securityAction(
                          'totp/disable',
                          'Disable authenticator',
                        ),
                        child: Text(
                          'Disable authenticator',
                          style: TextStyle(color: coral),
                        ),
                      )
                    else
                      TextButton(
                        onPressed: () => securityAction(
                          'totp/start',
                          'Set up authenticator',
                        ),
                        child: Text(_t('Set up authenticator')),
                      ),
                  ]),
                  if (!windowsClient)
                    section(_t('Passkeys'), [
                      tile(
                        Icons.key_outlined,
                        _t('Manage passkeys'),
                        'Sign in with Android Credential Manager',
                        () async {
                          await Navigator.push<void>(
                            context,
                            MaterialPageRoute(
                              builder: (_) => _Passkeys(
                                home: home,
                                current: widget.current,
                                totp: totp,
                              ),
                            ),
                          );
                          if (sessionActive) await load();
                        },
                      ),
                    ]),
                  section(_t('Sessions'), [
                    for (final session in [
                      ...sessions.where((x) => x['current'] == true),
                      ...sessions.where((x) => x['current'] != true),
                    ])
                      ExpansionTile(
                        leading: Icon(
                          (session['label'] ?? '').toString().contains(
                                'Android',
                              )
                              ? Icons.smartphone
                              : Icons.computer,
                        ),
                        title: Text(session['label'] ?? 'Session'),
                        subtitle: Text(
                          session['current'] == true
                              ? 'This device'
                              : session['createdAt'] != null
                              ? _overrideStamp(session['createdAt'])
                              : 'Details',
                          style: TextStyle(
                            color: session['current'] == true ? mint : null,
                          ),
                        ),
                        children: [
                          if (session['createdAt'] != null)
                            pair(
                              'Signed in',
                              _overrideStamp(session['createdAt']),
                            ),
                          pair('Expires', _overrideStamp(session['expiresAt'])),
                          if (session['platform'] != null)
                            pair('Platform', session['platform']),
                          if (session['lastSeen'] != null)
                            pair(
                              'Last connected',
                              _overrideStamp(session['lastSeen']),
                            ),
                          TextButton.icon(
                            icon: const Icon(Icons.edit_outlined),
                            label: const Text('Rename device'),
                            onPressed: () async {
                              String name = session['label'] ?? '';
                              final ok = await showDialog<bool>(
                                context: context,
                                builder: (ctx) => AlertDialog(
                                  title: const Text('Rename device'),
                                  content: TextFormField(
                                    initialValue: name,
                                    maxLength: 64,
                                    onChanged: (v) => name = v,
                                    autofocus: true,
                                  ),
                                  actions: [
                                    TextButton(
                                      onPressed: () => Navigator.pop(ctx),
                                      child: const Text('Cancel'),
                                    ),
                                    FilledButton(
                                      onPressed: () => Navigator.pop(ctx, true),
                                      child: const Text('Save'),
                                    ),
                                  ],
                                ),
                              );
                              if (ok == true && sessionActive) {
                                try {
                                  await api.post('v1/settings/center', {
                                    'op': 'rename',
                                    'id': session['id'],
                                    'name': name,
                                  });
                                  await load();
                                } catch (e) {
                                  await fail(e);
                                }
                              }
                            },
                          ),
                          if (session['current'] != true)
                            TextButton.icon(
                              onPressed: () => securityAction(
                                'revoke',
                                'Revoke session',
                                target: session['id'],
                              ),
                              icon: const Icon(Icons.logout),
                              label: const Text('Revoke session'),
                            ),
                        ],
                      ),
                    TextButton(
                      onPressed: () => securityAction(
                        'revoke',
                        'Sign out everywhere',
                        target: 'all',
                      ),
                      child: Text(
                        _t('Sign out everywhere'),
                        style: TextStyle(color: coral),
                      ),
                    ),
                  ]),
                  ExpansionTile(
                    title: Text(_t('Sign-ins & security history')),
                    children: [
                      for (final item in rows(result['history']).take(30))
                        tile(
                          Icons.history,
                          titleCase(
                            item['action'].toString().replaceAll('_', ' '),
                          ),
                          _overrideStamp(item['at']),
                          null,
                        ),
                      if (rows(result['history']).isEmpty)
                        empty('No recent events.'),
                    ],
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

// Removal is an explicit choice. A blank new PIN must never silently turn off a lock.
class OptionalPinFields {
  bool remove = false;
  List<Widget> fields(
    Json form,
    VoidCallback draw, {
    required bool enabled,
  }) => [
    if (enabled)
      SwitchListTile.adaptive(
        contentPadding: EdgeInsets.zero,
        title: Text(_t('Remove PIN')),
        value: remove,
        onChanged: (next) {
          remove = next;
          draw();
        },
      ),
    if (remove)
      Text(_t('This removes only this PIN on all your devices.'), style: muted)
    else ...[
      Text(_t('Use 6–12 digits.'), style: muted),
      gap(),
      for (final key in ['pin', 'confirmation'])
        input(
          form,
          key,
          _t(key == 'pin' ? 'New PIN' : 'Confirm PIN'),
          secret: true,
          keyboard: TextInputType.number,
          check: (v) => !RegExp(r'^\d{6,12}$').hasMatch(v)
              ? _t('Use 6–12 digits.')
              : key == 'confirmation' && v != form['pin']
              ? _t('The PINs do not match.')
              : null,
        ),
    ],
  ];
  Json payload(Json form) =>
      remove ? {...form, 'pin': '', 'confirmation': ''} : form;
}
