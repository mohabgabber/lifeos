part of 'main.dart';

const _roles = {'member': 'Member', 'restricted': 'Restricted member'};

Widget _toggle(
  Json form,
  String key,
  String label,
  VoidCallback rebuild, {
  String? caption,
}) => Material(
  type: MaterialType.transparency,
  child: SwitchListTile(
    contentPadding: EdgeInsets.zero,
    title: Text(_t(label)),
    subtitle: caption == null ? null : Text(_t(caption), style: muted),
    value: form[key] == true,
    onChanged: (v) {
      form[key] = v;
      rebuild();
    },
  ),
);

extension _HouseholdControl on _SettingsHubState {
  VoidCallback get householdPicker => widget.picker;
  Future<void> householdAccess({String? member}) async {
    if (!sessionActive || !owner) return;
    final current = scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) =>
            _HouseholdPage(home: this, member: member, current: current),
      ),
    );
  }
}

class _HouseholdPage extends StatefulWidget {
  const _HouseholdPage({
    required this.home,
    required this.member,
    required this.current,
  });
  final _SettingsHubState home;
  final String? member;
  final bool Function() current;
  @override
  State<_HouseholdPage> createState() => _HouseholdAdmin();
}

class _HouseholdAdmin extends _SessionPage<_HouseholdPage> {
  _SettingsHubState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted && widget.current() && home.owner && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => 'v1/household';

  Future<void> appAccess(Json person) async {
    if (!sessionActive) return;
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _MemberApps(
          home: home,
          person: person,
          current: () => sessionActive,
        ),
      ),
    );
    if (sessionActive) await load();
  }

  Future<void> manage(Json person, Json role, {bool transfer = false}) async {
    if (!sessionActive || person['id'] == home.me['id']) return;
    final id = person['id'];
    final prior = api.accessRevision;
    final saved = await home.edit(
      transfer ? 'Transfer ownership' : 'Member access',
      transfer
          ? {}
          : {
              'role': role['role'],
              'financeEnabled': role['financeEnabled'] == true,
              'quotaMB': "${role['quotaMB'] ?? 0}",
              'version': role['version'],
            },
      (context, f, rebuild) => [
        section(person['name'], [
          if (transfer) ...[
            Text(
              'The recipient becomes the household owner. Your account becomes an adult member and loses owner permissions.',
              style: muted,
            ),
            gap(),
            SelectableText(person['email'], style: labelStyle),
            gap(),
            input(
              f,
              'confirmation',
              'Type the recipient email',
              keyboard: TextInputType.emailAddress,
              check: (v) => v.trim() == person['email']
                  ? null
                  : 'Enter the exact email above',
            ),
            if (api.deviceTimeout >= 0)
              Text(
                'Android will also verify your device lock before transfer.',
                style: muted,
              ),
          ] else ...[
            pick(f, 'role', 'Role', _roles, (_) => rebuild()),
            Text(
              'Restricted members can edit their private records and read shared activity. They cannot publish new shared entries.',
              style: muted,
            ),
            _toggle(
              f,
              'financeEnabled',
              'Finance access',
              rebuild,
              caption: 'Turning this off blocks access to Finance.',
            ),
            gap(),
            input(
              f,
              'quotaMB',
              'Storage quota (MB)',
              keyboard: TextInputType.number,
              check: (v) {
                final amount = int.tryParse(v);
                return amount != null && amount >= 0 && amount <= 1048576
                    ? null
                    : 'Use 0 to 1,048,576 MB';
              },
            ),
            Text('Use 0 for no member-specific limit.', style: muted),
            gap(),
          ],
          input(f, 'currentPassword', 'Current password', secret: true),
          input(
            f,
            'code',
            'Authenticator or recovery code (if enabled)',
            secret: true,
            optional: true,
          ),
        ]),
      ],
      (f) async {
        if (!sessionActive) return;
        if ((f['code'] ?? '') == '') f.remove('code');
        if (transfer) {
          if (f['confirmation'] != person['email']) {
            throw const ApiFailure('Enter the recipient email.');
          }
          final approved = await confirm(
            context,
            'Transfer ownership?',
            "Give ${person['name']} control of this household and become a regular member?",
            proceed: 'Transfer ownership',
          );
          if (!sessionActive) return;
          if (!approved) throw const _KeepDraft();
          if (api.deviceTimeout >= 0) await api.authenticateDevice();
          if (!sessionActive || prior != api.accessRevision) return;
          await api.post('v1/household/transfer', {'id': id, ...f});
        } else {
          final amount = int.tryParse('${f['quotaMB']}');
          if (amount == null || amount < 0 || amount > 1048576) {
            throw const ApiFailure('Check the storage quota.');
          }
          f['quotaMB'] = amount;
          await api.request('v1/household/members/$id', method: 'PUT', body: f);
        }
      },
      button: transfer ? 'Review transfer' : 'Save access',
    );
    if (!mounted || !saved || !widget.current()) return;
    if (transfer || !home.owner) {
      Navigator.pop(context);
    } else {
      await load();
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final roles = rows(result['members']);
    final Json? storage = result['storage'], server = result['server'];
    return Scaffold(
      appBar: AppBar(
        title: Text(_t('Household access')),
        actions: appActions(context),
        bottom: appUpdate(context),
      ),
      bottomNavigationBar: appDock(home.householdPicker),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                progress,
                for (final person in home.members.where(
                  (p) =>
                      p['id'] != home.me['id'] &&
                      (widget.member == null || p['id'] == widget.member),
                ))
                  for (final role in roles.where(
                    (r) => r['id'] == person['id'] && r['role'] != 'owner',
                  ))
                    section(person['name'], [
                      Text(person['email'], style: muted),
                      pair(_t('Role'), _t(_roles[role['role']] ?? 'Member')),
                      pair(
                        _t('Finance'),
                        role['financeEnabled'] == true ? 'Enabled' : 'Disabled',
                      ),
                      pair(
                        'Storage',
                        role['quotaMB'] == 0
                            ? 'No separate limit'
                            : "${role['quotaMB']} MB",
                      ),
                      TextButton(
                        onPressed: () => manage(person, role),
                        child: Text(_t('Edit access')),
                      ),
                      TextButton(
                        onPressed: () => appAccess(person),
                        child: Text(_t('App access')),
                      ),
                      TextButton(
                        onPressed: () => manage(person, role, transfer: true),
                        child: Text(_t('Transfer ownership')),
                      ),
                    ]),
                if (widget.member == null && storage != null)
                  section(_t('Household storage'), [
                    pair(
                      'Used',
                      "${format(number(storage['usedBytes']) / 1048576)} MB",
                    ),
                    pair(
                      'Quota',
                      storage['quotaMB'] == 0
                          ? 'No limit'
                          : "${storage['quotaMB']} MB",
                    ),
                  ]),
                if (widget.member == null && server != null)
                  section(_t('Server health'), [
                    pair('Revision', "${server['revision']}"),
                    pair(
                      'Last backup',
                      server['backupAt'] == null
                          ? 'Unknown'
                          : _overrideStamp(server['backupAt']),
                    ),
                    pair(
                      'Restore test',
                      server['restoreTestAt'] == null
                          ? 'Unknown'
                          : _overrideStamp(server['restoreTestAt']),
                    ),
                    if (server['pendingJobs'] != null)
                      pair('Pending jobs', "${server['pendingJobs']}"),
                    if (server['failedJobs'] != null)
                      pair('Failed jobs', "${server['failedJobs']}"),
                  ]),
                if (widget.member == null && result['audit'] != null)
                  section('Household activity', [
                    for (final event in rows(result['audit']))
                      tile(
                        Icons.history,
                        event['action'],
                        "${_overrideStamp(event['at'])} · ${event['target'] ?? ''}",
                        null,
                      ),
                  ]),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

const _uncappedAcademyApps = {'academy', 'learning', 'research'};

class _MemberApps extends StatefulWidget {
  const _MemberApps({
    required this.home,
    required this.person,
    required this.current,
  });
  final _SettingsHubState home;
  final Json person;
  final bool Function() current;
  @override
  State<_MemberApps> createState() => _MemberAppsState();
}

class _MemberAppsState extends _SessionPage<_MemberApps> {
  @override
  LedgerApi get api => widget.home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => widget.home.signOut();
  @override
  String endpoint(String cursor) =>
      "v1/settings/household/members/${Uri.encodeComponent(widget.person['id'])}/apps";

  Future<void> change(Json rule) async {
    if (!sessionActive || rule['locked'] == true) return;
    final String app = rule['app'];
    final uncapped = _uncappedAcademyApps.contains(app);
    final saved = await widget.home.edit(
      widget.home.pinTitle(app),
      {
        'enabled': rule['enabled'],
        if (!uncapped) 'quotaMB': rule['quotaMB'],
        if (app == 'cinema') 'age': rule['age'],
      },
      (_, f, changed) => [
        Text(widget.person['name'], style: labelStyle),
        gap(),
        _toggle(f, 'enabled', 'Allow access', changed),
        gap(),
        if (!uncapped)
          input(
            f,
            'quotaMB',
            app == 'cinema'
                ? 'Storage allowance in MB (0 for unlimited)'
                : 'Storage allowance in MB',
            keyboard: TextInputType.number,
            check: (s) {
              final n = int.tryParse(_plainDigits(s.trim()));
              final min = app == 'cinema' ? 0 : 1;
              return n == null || n < min || n > 1048576
                  ? '$min – 1048576'
                  : null;
            },
          ),
        if (app == 'cinema')
          input(
            f,
            'age',
            'Maximum age rating',
            keyboard: TextInputType.number,
            check: (s) {
              final n = int.tryParse(_plainDigits(s.trim()));
              return n == null || n < 0 || n > 18 ? '0 – 18' : null;
            },
          ),
        Text(
          _t('Turning off access keeps existing files and records.'),
          style: muted,
        ),
      ],
      (f) async {
        if (!sessionActive) throw const _KeepDraft();
        try {
          await api.post('v1/$app/policy', {
            'member': widget.person['id'],
            'enabled': f['enabled'],
            'version': rule['version'],
            'quotaMB': uncapped ? 0 : int.parse("${f['quotaMB']}"),
            if (app == 'cinema') 'age': int.parse("${f['age']}"),
          });
        } on ApiFailure catch (e) {
          if (e.code == 423) throw ApiFailure(_t('App locked'));
          rethrow;
        }
      },
      button: _t('Save access'),
      reloadOnSave: false,
    );
    if (!mounted || !sessionActive) return;
    if (saved) notice(context, _t('Access saved'));
    await load();
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    return Scaffold(
      appBar: AppBar(
        title: Text(_t('App access')),
        actions: appActions(context),
        bottom: appUpdate(context),
      ),
      bottomNavigationBar: appDock(widget.home.householdPicker),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                progress,
                section(widget.person['name'], [
                  Text(
                    _t(
                      'Use Edit access for Finance and household roles. Unlock a protected app before changing its permissions.',
                    ),
                    style: muted,
                  ),
                  gap(),
                  for (final p in rows(result['apps']))
                    Material(
                      type: MaterialType.transparency,
                      child: ListTile(
                        contentPadding: EdgeInsets.zero,
                        enabled: p['locked'] != true,
                        leading: appIcon(switch (p['app']) {
                          'mind' => 'health',
                          'research' => 'learning',
                          'mesh' => 'shield',
                          'atlas' => 'hobbies',
                          final String app when _appLabels.containsKey(app) =>
                            app,
                          _ => 'settings',
                        }),
                        title: Text(widget.home.pinTitle(p['app'])),
                        subtitle: Text(
                          p['locked'] == true
                              ? _t('App locked')
                              : [
                                  _t(
                                    p['enabled'] == true
                                        ? 'Enabled'
                                        : 'Disabled',
                                  ),
                                  _uncappedAcademyApps.contains(p['app']) ||
                                          p["quotaMB"] == 0
                                      ? "No storage cap"
                                      : "${p['quotaMB']} MB",
                                  if (p['age'] != null)
                                    "${_t('Maximum age rating')} ${p['age']}",
                                ].join(' · '),
                        ),
                        trailing: Icon(
                          p['locked'] == true
                              ? Icons.lock_outline
                              : Icons.chevron_right,
                        ),
                        onTap: p['locked'] == true ? null : () => change(p),
                      ),
                    ),
                ]),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
