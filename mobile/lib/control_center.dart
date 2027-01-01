part of 'main.dart';

const _centers = {
  'Storage & offline': Icons.storage_rounded,
  'Notifications': Icons.notifications_none_rounded,
};
String _controlParent(String app) => switch (app) {
  'research' => 'learning',
  'atlas' => 'hobbies',
  'mesh' => 'shield',
  'mind' || 'mind-journal' => 'health',
  _ => app,
};
String _spaceMB(num value) => '${(value / 1048576).toStringAsFixed(1)} MB';

(LedgerApi, String, DateTime)? _integrationAction;

class _ControlCenter extends StatefulWidget {
  const _ControlCenter(this.page, this.api, this.targets, {super.key});
  final String page;
  final LedgerApi api;
  final List<String> targets;
  @override
  State<_ControlCenter> createState() => _ControlCenterState();
}

class _ControlCenterState extends State<_ControlCenter> {
  Json? snapshot;
  int? artBytes;
  Future<void> loadArtwork({bool clear = false}) async {
    try {
      if (clear) await ArtDisk.cacheSpace(clear: true);
      artBytes = await ArtDisk.cacheSpace();
      if (mounted) setState(() {});
    } catch (_) {
      if (mounted) setState(() => issue = 'Image cache unavailable.');
    }
  }

  String issue = '';
  bool busy = false;
  final shelves = <String, Json>{};
  String get page => widget.page;
  LedgerApi get api => widget.api;
  @override
  void initState() {
    super.initState();
    unawaited(update());
  }

  Future<void> update() async {
    if (busy) return;
    setState(() {
      busy = true;
      issue = '';
    });
    final token = api.token;
    try {
      const path = 'v1/settings/center';
      if (!mounted || token != api.token) return;
      if (page == 'Storage & offline') {
        shelves.clear();
        unawaited(loadArtwork());
        for (final id in ['cinema', 'music', 'projects', 'learning']) {
          if (!widget.targets.contains(id) &&
              !widget.targets.contains(_controlParent(id))) {
            continue;
          }
          final shelf = await api.readShelf(id);
          if (!mounted || token != api.token) return;
          if (shelf == null) continue;
          final auth = shelf['access'] as Json, lib = shelf['library'] as Json;
          final now = DateTime.now().millisecondsSinceEpoch;
          final copies = id == 'music'
              ? rows(lib['leases'])
              : id == 'cinema'
              ? ((lib['keys'] as Json?) ?? {}).values.cast<Json>().toList()
              : <Json>[];
          final active = copies.where((e) => (e['until'] ?? 0) > now).toList();
          final until = active.map((e) => e['until'] as int).toList()..sort();
          final count = switch (id) {
            'music' =>
              '${active.length} audio files with current keys · ${_spaceMB(active.fold<num>(0, (n, x) => n + ((x['size'] as num?) ?? 0)))}',
            'cinema' =>
              '${active.length} videos with current keys · Check caption files in Cinema',
            'projects' =>
              lib['page'] == null
                  ? 'No private snapshot'
                  : '1 private workspace · Read only',
            _ => 'Academy access · Check saved courses in Academy',
          };
          shelves[id] = {
            'detail': count,
            'badge': switch (id) {
              'music' => '${active.length} audio files',
              'cinema' => '${active.length} videos',
              'projects' =>
                lib['page'] == null ? 'View options' : 'Read-only copy',
              _ => 'Check saved pages',
            },
            'expires': until.firstOrNull,
            'until': auth['sessionUntil'] ?? auth['expiresAt'],
            'next': until.isEmpty
                ? null
                : DateTime.fromMillisecondsSinceEpoch(until.first)
                      .toLocal()
                      .toString()
                      .substring(0, 16),
          };
        }
        if (mounted) setState(() {});
      }
      final result = await api.post(path, {
        'op': page == 'Notifications' ? 'notifications' : 'list',
      });
      if (!mounted || token != api.token) return;
      snapshot = result;
    } catch (e) {
      issue = reason(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  final pending = <String>{};
  Future<void> notifyApp(String id, bool value) async {
    if (pending.contains(id) || snapshot == null) return;
    final rules = (snapshot!['rules'] ??= <String, dynamic>{}) as Json;
    final rule = <String, dynamic>{
      'android': value,
      'windows': value,
      'web': value,
      'priority': 'normal',
      'group': true,
    };
    final old = rules['$id/'];
    setState(() {
      pending.add(id);
      rules['$id/'] = rule;
    });
    try {
      await api.post('v1/settings/center', {
        'op': 'app-notifications',
        'app': id,
        'rule': rule,
      });
    } catch (e) {
      if (mounted) {
        rules['$id/'] = old;
        notice(context, reason(e));
      }
    } finally {
      if (mounted) setState(() => pending.remove(id));
    }
  }

  List<Widget> switches() {
    final ids = <String>{
      for (final name in [..._apps(api.preferences.value), ...widget.targets])
        if (_appLabels.containsKey(_controlParent(name)) &&
            !{'settings', 'markets', 'forecasts', 'home'}.contains(name))
          _controlParent(name),
    }.toList()..sort((a, b) => _appLabels[a]!.compareTo(_appLabels[b]!));
    return [
      for (final id in ids)
        SwitchListTile.adaptive(
          key: ValueKey('notify/$id'),
          contentPadding: const EdgeInsets.symmetric(
            horizontal: 4,
            vertical: 3,
          ),
          secondary: appIcon(id, size: 36),
          title: Text(_appLabels[id]!),
          value:
              snapshot?['rules']?['$id/']?[windowsClient
                  ? 'windows'
                  : 'android'] !=
              false,
          onChanged: pending.contains(id) ? null : (v) => notifyApp(id, v),
        ),
    ];
  }

  List<Widget> storage() {
    final scheme = Theme.of(context).colorScheme;
    final grouped = <String, num>{};
    for (final e in (snapshot?['storage'] as Json? ?? {}).entries) {
      final id = _controlParent(e.key);
      if (!_appLabels.containsKey(id)) continue;
      grouped[id] = (grouped[id] ?? 0) + number(e.value['used']);
    }
    final apps = grouped.keys.where((k) => grouped[k]! > 0).toList()
      ..sort((a, b) => grouped[b]!.compareTo(grouped[a]!));
    final total = grouped.values.fold<num>(0, (s, x) => s + x);
    final q = api.transfers;
    String size(num n) => n >= 1073741824
        ? '${(n / 1073741824).toStringAsFixed(1)} GB'
        : _spaceMB(n);
    final offline = [
      'music',
      'cinema',
      'learning',
      'projects',
      'hobbies',
    ].where(widget.targets.contains).toList();
    return [
      Container(
        padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 20),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(20),
          gradient: LinearGradient(
            colors: [
              scheme.primary.withValues(alpha: .16),
              scheme.tertiary.withValues(alpha: .08),
            ],
          ),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Saved on your server'),
            gap(4),
            Text(
              snapshot == null ? '—' : size(total),
              style: Theme.of(context).textTheme.headlineMedium
                  ?.copyWith(fontWeight: FontWeight.w800),
            ),
            if (total > 0) ...[
              gap(16),
              ClipRRect(
                borderRadius: BorderRadius.circular(8),
                child: Row(
                  children: [
                    for (final id in apps)
                      Expanded(
                        flex: math.max(
                          1,
                          (1000 * grouped[id]! / total).round(),
                        ),
                        child: Container(height: 9, color: _appColor(id)),
                      ),
                  ],
                ),
              ),
              gap(14),
              Wrap(
                spacing: 18,
                runSpacing: 8,
                children: [
                  for (final id in apps.take(4))
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(Icons.circle, size: 9, color: _appColor(id)),
                        gapX(6),
                        Text(_appLabels[id]!),
                        gapX(5),
                        Text(size(grouped[id]!), style: muted),
                      ],
                    ),
                ],
              ),
            ],
          ],
        ),
      ),
      if (apps.isNotEmpty)
        ExpansionTile(
          key: const PageStorageKey('settings/space'),
          tilePadding: EdgeInsets.zero,
          title: const Text('Space by app'),
          children: [
            for (final id in apps)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: appIcon(id, size: 30),
                title: Text(_appLabels[id]!),
                trailing: Text(size(grouped[id]!)),
              ),
          ],
        ),
      gap(18),
      Text('On this device', style: labelStyle),
      gap(8),
      ListTile(
        contentPadding: EdgeInsets.zero,
        leading: const Icon(Icons.image_outlined),
        title: const Text('Cached images'),
        subtitle: Text(artBytes == null ? 'Checking…' : size(artBytes!)),
        trailing: TextButton(
          onPressed: artBytes == null || artBytes == 0
              ? null
              : () async {
                  if (await confirm(
                        context,
                        'Clear cached images?',
                        'Your downloads will stay on this device.',
                        proceed: 'Clear',
                      ) &&
                      mounted) {
                    await loadArtwork(clear: true);
                  }
                },
          child: const Text('Clear'),
        ),
      ),
      if (offline.isNotEmpty)
        ExpansionTile(
          key: const PageStorageKey('settings/downloads'),
          tilePadding: EdgeInsets.zero,
          title: const Text('Offline libraries'),
          children: [
            for (final id in offline)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: appIcon(id, size: 32),
                title: Text(_appLabels[id]!),
                subtitle: Text(shelves[id]?['badge'] ?? 'Manage downloads'),
                trailing: const Icon(Icons.chevron_right_rounded),
                onTap: () => api.launchApp?.call(id),
              ),
          ],
        ),
      ListTile(
        contentPadding: EdgeInsets.zero,
        leading: const Icon(Icons.swap_vert_rounded),
        title: const Text('Transfers'),
        trailing: const Icon(Icons.chevron_right_rounded),
        onTap: () => _showTransfers(context, api, _header(context)),
      ),
      SwitchListTile.adaptive(
        contentPadding: EdgeInsets.zero,
        title: const Text('Download over Wi-Fi or Ethernet only'),
        value: q.wifi,
        onChanged: (v) {
          setState(() => q.wifi = v);
          unawaited(q.save());
        },
      ),
    ];
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      if (busy) const LinearProgressIndicator(),
      if (issue.isNotEmpty)
        ListTile(
          title: Text(issue),
          trailing: TextButton(
            onPressed: busy ? null : () => update(),
            child: const Text('Retry'),
          ),
        ),
      if (page == 'Storage & offline')
        ...storage()
      else if (snapshot != null)
        ...switches(),
    ],
  );
}
