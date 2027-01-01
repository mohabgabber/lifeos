part of 'main.dart';

// Local to this desktop. Do not push a workspace's notification choice
// or theme into the member's other clients.
Json? _environmentAppearance;
const _environmentDefaults =
    <String, (IconData, List<String>, List<String>, String)>{
      'Work': (
        Icons.work_outline,
        ['projects', 'daily'],
        ['agenda', 'daily'],
        'graphite',
      ),
      'Study': (
        Icons.school_outlined,
        ['learning', 'music', 'daily'],
        ['daily'],
        'nordic',
      ),
      'Trading': (
        Icons.candlestick_chart_outlined,
        ['careers', 'finance'],
        ['markets'],
        'obsidian',
      ),
      'Relax': (Icons.weekend_outlined, ['cinema', 'music'], ['music'], 'dark'),
      'Morning': (
        Icons.wb_sunny_outlined,
        ['health', 'careers', 'daily'],
        ['agenda'],
        'system',
      ),
      'Travel': (
        Icons.flight_takeoff,
        ['daily', 'careers', 'finance'],
        ['calculator'],
        'system',
      ),
    };

const _pairApps = <String>[
  'finance',
  'learning',
  'diary',
  'careers',
  'projects',
  'music',
  'cinema',
  'toolbox',
  'daily',
  'health',
];
String _spaceName(String id) => switch (id) {
  'home' => 'finance',
  _ => _restoredApp(id),
};

class _PairControl {
  _PairControl(this.host);
  final _SessionState host;
  LedgerApi get api => host.api;

  // The session must host Finance so its PIN and expiry stay authoritative.
  // Pane positions are independent and can be rearranged without relaunching.
  List<String> _apps = const [];
  List<String> get apps => _apps;
  String get left => apps.firstOrNull ?? '';
  List<String> order = [];
  final minimized = <String>{};
  String? expanded;
  String? focusRequest;
  double ratio = .54, verticalRatio = .5;
  String _key = '', _activeLayout = '';
  final detached = <String, PaneWindow>{};
  final pinned = <String>{};
  final surfaces = <String, GlobalKey>{};
  final popAfterRestore = <String>{};
  String get lastKey => 'workspace.${host._resumeKey}';
  Future<void> rememberWorkspace() async {
    if (!windowsClient || api.token.isEmpty) {
      return;
    }
    final key = lastKey;
    final saved = jsonEncode({
      'apps': apps,
      'order': order,
      'floating': detached.keys.toList(),
      'ratio': ratio,
      'vertical': verticalRatio,
      'layout': _activeLayout,
    });
    try {
      await LedgerApi.storage.write(key: key, value: saved);
    } catch (_) {}
  }

  Future<void> restoreWorkspace(String landing) async {
    if (!windowsClient || api.token.isEmpty) {
      return;
    }
    final key = lastKey;
    try {
      final Json data = jsonDecode(
        await LedgerApi.storage.read(key: key) ?? '{}',
      );
      if (!host.mounted || key != lastKey || !_unlocked) {
        return;
      }
      final names =
          (data['apps'] as List?)
              ?.whereType<String>()
              .map(_restoredApp)
              .toSet()
              .toList() ??
          [];
      if (_valid(names) && names.first == landing && !names.any(_blocked)) {
        _apps = names;
        order = (data['order'] as List)
            .cast<String>()
            .map(_restoredApp)
            .toSet()
            .where(names.contains)
            .toList();
        _activeLayout = data['layout'];
        ratio = (data['ratio'] as num).toDouble();
        verticalRatio = (data['vertical'] as num).toDouble();
        popAfterRestore.addAll(
          (data['floating'] as List)
              .whereType<String>()
              .map(_restoredApp)
              .where(names.contains),
        );
      }
    } catch (_) {}
  }

  void dock(String id) {
    final w = detached.remove(id);
    if (w == null) {
      return;
    }
    pinned.remove(id);
    w.dispose();
    if (!host.mounted) {
      return;
    }
    minimized.remove(id);
    expanded = null;
    if (enabled && apps.contains(id)) {
      focusRequest = id;
      redraw();
    } else if (_unlocked && _spaceName(host.route) != id) {
      host.launch(id);
    } else {
      redraw();
    }
    unawaited(rememberWorkspace());
  }

  void detach(String id) {
    if (!_unlocked || !_pairApps.contains(id) || _blocked(id)) {
      return;
    }
    if (detached.containsKey(id)) {
      detached[id]!.activate();
      return;
    }
    if (enabled && visibleApps.length <= 1 && visibleApps.contains(id)) {
      final other = apps
          .where((v) => v != id && !detached.containsKey(v))
          .firstOrNull;
      if (other == null) {
        return;
      }
      expanded = null;
      minimized.remove(other);
    }
    try {
      final pane = PaneWindow(id, _appLabels[id] ?? id, () => dock(id));
      detached[id] = pane;
      if (id == 'music') {
        host.musicStarted = true;
      }
      if (enabled) {
        expanded = null;
        minimized.remove(id);
      }
      redraw();
      unawaited(rememberWorkspace());
    } catch (_) {
      notice(
        host.context,
        'Windows could not open a separate pane. Your workspace is still here.',
      );
    }
  }

  void dockAll() {
    for (final w in detached.values) {
      w.dispose();
    }
    detached.clear();
    pinned.clear();
    popAfterRestore.clear();
  }

  final _environments = <String, Json>{};
  void _clearEnvironment() {
    if (_environmentAppearance == null) {
      return;
    }
    _environmentAppearance = null;
    api.preferences.value = Json.of(api.preferences.value);
  }

  final _layouts =
      <String, ({double horizontal, double vertical, List<String> order})>{};
  Future<void> _writes = Future<void>.value();

  bool _blocked(String name) => _focusLimits(api).blocks(name, _wallClock());

  bool get _unlocked => windowsClient && _sessionOpen;
  bool get _sessionOpen =>
      host.mounted &&
      api.token.isNotEmpty &&
      (api.deviceTimeout < 0 || host.access.deviceVerified) &&
      !const {
        'unlock',
        'device',
        'disabled',
        'login',
        'loading',
        'recheck',
        'connect',
        'setup',
        'passkeyCode',
      }.contains(host.route) &&
      !(host.route == 'home' && host.access.pinRequired);

  bool get enabled =>
      _unlocked &&
      apps.length >= 2 &&
      _spaceName(host.route) == left &&
      !apps.any(_blocked);

  void _clearSelection() {
    _apps = const [];
    order = [];
    _activeLayout = '';
    minimized.clear();
    expanded = null;
    focusRequest = null;
    ratio = .54;
    verticalRatio = .5;
  }

  void reset() {
    dockAll();
    _environments.clear();
    _clearEnvironment();
    _clearSelection();
    _key = '';
    _layouts.clear();
  }

  void closeSplit() {
    dockAll();
    _clearEnvironment();
    _clearSelection();
    unawaited(rememberWorkspace());
    redraw();
  }

  void redraw() {
    if (host.mounted) {
      host.redraw(() {});
    }
  }

  bool retarget(String id) {
    if (!enabled ||
        _spaceName(id) != 'learning' ||
        !apps.contains('learning') ||
        left == 'learning') {
      return false;
    }
    focusRequest = 'learning';
    minimized.remove('learning');
    if (expanded != 'learning') {
      expanded = null;
    }
    redraw();
    return true;
  }

  bool _valid(List<String> names) =>
      names.length >= 2 &&
      names.length <= 4 &&
      names.toSet().length == names.length &&
      names.every(_pairApps.contains);

  void _restore(Json data) {
    _layouts.clear();
    _environments.clear();
    for (final name in _environmentDefaults.keys) {
      final saved = data['env/$name'];
      if (saved is! Json || saved['apps'] is! List || saved['tools'] is! List) {
        continue;
      }
      final apps = (saved['apps'] as List)
          .whereType<String>()
          .map(_restoredApp)
          .toSet()
          .toList();
      if (!_valid(apps) ||
          !(saved['apps'] as List).every((id) => id is String) ||
          !(saved['tools'] as List).every(_windowTools.containsKey) ||
          !_prefThemes.containsKey(saved['theme']) ||
          !const {'auto', 'expanded', 'compact'}.contains(saved['railMode']) ||
          saved['quiet'] is! bool) {
        continue;
      }
      _environments[name] = {...saved, 'apps': apps};
    }
    double fraction(dynamic value, double fallback) =>
        value is num && value.isFinite
        ? value.clamp(.2, .8).toDouble()
        : fallback;
    for (final entry in data.entries) {
      final names = entry.key.split('+').map(_spaceName).toSet().toList();
      if (!_valid(names)) {
        continue;
      }
      final value = entry.value;
      // Older pair presets stored just the divider position.
      if (value is num && names.length == 2) {
        _layouts[names.join('+')] = (
          horizontal: fraction(value, .54),
          vertical: .5,
          order: names,
        );
        continue;
      }
      if (value is! Json) {
        continue;
      }
      final saved = value['order'];
      final visual = saved is List && saved.every((id) => id is String)
          ? saved.cast<String>().map(_spaceName).toSet().toList()
          : names;
      _layouts[names.join('+')] = (
        horizontal: fraction(value['horizontal'], .54),
        vertical: fraction(value['vertical'], .5),
        order:
            _valid(visual) &&
                visual.length == names.length &&
                visual.every(names.contains)
            ? visual
            : names,
      );
    }
  }

  Future<void> persist() {
    unawaited(rememberWorkspace());
    final key = _key;
    if (key.isEmpty) {
      return Future<void>.value();
    }
    if (_activeLayout.isNotEmpty &&
        _valid(order) &&
        order.length == apps.length &&
        order.every(apps.contains)) {
      _layouts[_activeLayout] = (
        horizontal: ratio,
        vertical: verticalRatio,
        order: List.of(order),
      );
    }
    final encoded = jsonEncode({
      for (final env in _environments.entries) 'env/${env.key}': env.value,
      for (final e in _layouts.entries)
        e.key: {
          'horizontal': e.value.horizontal,
          'vertical': e.value.vertical,
          'order': e.value.order,
        },
    });
    // Rapid divider drags may finish storage writes in a different order.
    return _writes = _writes.then((_) async {
      try {
        await LedgerApi.storage.write(key: key, value: encoded);
      } catch (_) {
        if (host.mounted && _key == key) {
          notice(
            host.context,
            'Could not store this workspace on this device.',
          );
        }
      }
    });
  }

  Future<void> choose(BuildContext context) async {
    final token = api.token;
    if (!windowsClient ||
        token.isEmpty ||
        !host.access.allowDevice() ||
        !_unlocked) {
      return;
    }
    final revision = api.accessRevision;
    bool current() =>
        context.mounted &&
        _unlocked &&
        api.token == token &&
        api.accessRevision == revision;
    try {
      final id =
          _header(context)?.person['id'] ?? (await api.request(_profile))['id'];
      if (!context.mounted || !current() || id is! String || id.isEmpty) {
        return;
      }
      final k = 'pairs/${_activityKey(api, id)}';
      if (_key != k) {
        await _writes;
        final data = jsonDecode(await LedgerApi.storage.read(key: k) ?? '{}');
        if (!context.mounted || !current()) {
          return;
        }
        _restore(data is Json ? data : {});
        _key = k;
      }
    } catch (_) {
      if (context.mounted && current()) {
        notice(context, 'Could not load saved workspaces.');
      }
      return;
    }
    if (!context.mounted || !current()) {
      return;
    }

    final initial = _spaceName(host.route);
    final first = _pairApps.contains(initial) ? initial : 'learning';
    final selected = enabled
        ? List<String>.of(order)
        : [
            first,
            switch (first) {
              'learning' => 'daily',
              'finance' => 'careers',
              _ => 'learning',
            },
          ];
    final defaults = {
      'learning+daily',
      'finance+careers',
      'projects+daily',
      'projects+daily+music',
      'learning+music+cinema+daily',
    };
    String label(String app) => _appLabels[app] ?? app;

    final choice = await showDialog<String>(
      context: context,
      builder: (d) => StatefulBuilder(
        builder: (ctx, update) {
          final valid = _valid(selected) && !selected.any(_blocked);
          final palette = Theme.of(ctx).colorScheme;

          Widget selector(String id) {
            final index = selected.indexOf(id);
            final paused = _blocked(id);
            final canAdd = !paused && selected.length < 4;
            return FilterChip(
              key: ValueKey('workspace-$id'),
              showCheckmark: false,
              avatar: appIcon(id, size: 20),
              selected: index >= 0,
              tooltip: paused
                  ? 'Paused for focus'
                  : index >= 0
                  ? 'Remove ${label(id)}'
                  : canAdd
                  ? 'Add ${label(id)}'
                  : 'Remove an app first',
              label: Text(index < 0 ? label(id) : '${index + 1}  ${label(id)}'),
              onSelected: index < 0 && !canAdd
                  ? null
                  : (add) {
                      update(() {
                        if (add) {
                          if (selected.length < 4 && !selected.contains(id)) {
                            selected.add(id);
                          }
                        } else {
                          selected.remove(id);
                        }
                      });
                    },
            );
          }

          Widget environment(String name) {
            final defaults = _environmentDefaults[name]!;
            final saved = _environments[name];
            final names =
                (saved?['apps'] as List?)?.cast<String>() ?? defaults.$2;
            final blocked = names.any(_blocked);
            Future<void> customize() async {
              final picks = List<String>.of(names);
              final minis = Set<String>.from(
                (saved?['tools'] as List?)?.cast<String>() ?? defaults.$3,
              );
              var theme = saved?['theme'] as String? ?? defaults.$4;
              var rail = saved?['railMode'] as String? ?? 'compact';
              var quiet = saved?['quiet'] as bool? ?? false;
              final result = await showDialog<bool>(
                context: ctx,
                builder: (e) => StatefulBuilder(
                  builder: (c, revise) => AlertDialog(
                    title: Text('Customize $name'),
                    content: SizedBox(
                      width: 480,
                      child: SingleChildScrollView(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              'Workspace · select two to four apps',
                              style: Theme.of(c).textTheme.titleSmall,
                            ),
                            gap(8),
                            Wrap(
                              spacing: 6,
                              runSpacing: 6,
                              children: [
                                for (final app in _pairApps)
                                  FilterChip(
                                    label: Text(label(app)),
                                    selected: picks.contains(app),
                                    onSelected:
                                        !picks.contains(app) &&
                                            picks.length >= 4
                                        ? null
                                        : (on) => revise(() {
                                            if (on) {
                                              picks.add(app);
                                            } else {
                                              picks.remove(app);
                                            }
                                          }),
                                  ),
                              ],
                            ),
                            gap(14),
                            Text(
                              'Mini windows',
                              style: Theme.of(c).textTheme.titleSmall,
                            ),
                            gap(8),
                            Wrap(
                              spacing: 6,
                              runSpacing: 6,
                              children: [
                                for (final item in _windowTools.entries)
                                  FilterChip(
                                    label: Text(item.value.$1),
                                    selected: minis.contains(item.key),
                                    onSelected: (on) => revise(() {
                                      if (on) {
                                        minis.add(item.key);
                                      } else {
                                        minis.remove(item.key);
                                      }
                                    }),
                                  ),
                              ],
                            ),
                            gap(12),
                            DropdownButtonFormField<String>(
                              initialValue: theme,
                              decoration: const InputDecoration(
                                labelText: 'Appearance',
                              ),
                              items: [
                                for (final item in _prefThemes.entries)
                                  DropdownMenuItem(
                                    value: item.key,
                                    child: Text(item.value),
                                  ),
                              ],
                              onChanged: (v) =>
                                  revise(() => theme = v ?? theme),
                            ),
                            gap(12),
                            DropdownButtonFormField<String>(
                              initialValue: rail,
                              decoration: const InputDecoration(
                                labelText: 'Sidebar',
                              ),
                              items: [
                                for (final item in const {
                                  'compact': 'Compact',
                                  'expanded': 'Expanded',
                                  'auto': 'Automatic',
                                }.entries)
                                  DropdownMenuItem(
                                    value: item.key,
                                    child: Text(item.value),
                                  ),
                              ],
                              onChanged: (v) => revise(() => rail = v ?? rail),
                            ),
                            SwitchListTile.adaptive(
                              contentPadding: EdgeInsets.zero,
                              title: const Text(
                                'Mute routine alerts on this desktop',
                              ),
                              value: quiet,
                              onChanged: (on) => revise(() => quiet = on),
                            ),
                          ],
                        ),
                      ),
                    ),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.pop(e),
                        child: const Text('Cancel'),
                      ),
                      FilledButton(
                        onPressed: !_valid(picks)
                            ? null
                            : () => Navigator.pop(e, true),
                        child: const Text('Save'),
                      ),
                    ],
                  ),
                ),
              );
              if (result != true || !ctx.mounted || !current()) {
                return;
              }
              update(() {
                _environments[name] = {
                  'apps': picks,
                  'tools': minis.toList(),
                  'theme': theme,
                  'railMode': rail,
                  'quiet': quiet,
                };
              });
              await persist();
            }

            return ListTile(
              dense: true,
              visualDensity: VisualDensity.compact,
              contentPadding: EdgeInsets.zero,
              leading: Icon(defaults.$1, color: palette.primary),
              title: Text(name),
              subtitle: Text(
                blocked ? 'Paused for focus' : names.map(label).join('  ·  '),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              trailing: IconButton(
                tooltip: 'Customize $name',
                icon: const Icon(Icons.tune, size: 18),
                onPressed: customize,
              ),
              onTap: blocked ? null : () => Navigator.pop(d, 'env/$name'),
            );
          }

          Widget preset(String id) {
            final saved = _layouts[id];
            final names = saved?.order ?? id.split('+');
            final paused = names.any(_blocked);
            return ListTile(
              dense: true,
              contentPadding: EdgeInsets.zero,
              visualDensity: VisualDensity.compact,
              leading: Icon(
                saved != null
                    ? Icons.bookmark
                    : names.length == 2
                    ? Icons.vertical_split_outlined
                    : Icons.grid_view_rounded,
                size: 20,
              ),
              title: Text(names.map(label).join('  +  ')),
              subtitle: paused ? const Text('Paused for focus') : null,
              onTap: paused ? null : () => Navigator.pop(d, id),
              trailing: saved == null
                  ? null
                  : IconButton(
                      tooltip: 'Forget saved layout',
                      icon: const Icon(Icons.remove_circle_outline, size: 18),
                      onPressed: () {
                        update(() {
                          if (_activeLayout == id) {
                            _activeLayout = '';
                          }
                          _layouts.remove(id);
                        });
                        unawaited(persist());
                      },
                    ),
            );
          }

          void save() {
            if (!valid) {
              return;
            }
            // Re-saving a rearranged workspace updates the same preset.
            final active =
                _activeLayout.isNotEmpty &&
                selected.length == order.length &&
                selected.indexed.every((e) => e.$2 == order[e.$1]);
            final id = active ? _activeLayout : selected.join('+');
            final saved = _layouts[id];
            _layouts[id] = (
              horizontal: active ? ratio : saved?.horizontal ?? .54,
              vertical: active ? verticalRatio : saved?.vertical ?? .5,
              order: List.of(selected),
            );
            Navigator.pop(d, id);
          }

          return AlertDialog(
            title: Row(
              children: [
                const Expanded(child: Text('Workspaces')),
                IconButton(
                  tooltip: 'Open another LifeOS window',
                  icon: const Icon(Icons.open_in_new, size: 19),
                  onPressed: () => Navigator.pop(d, 'new'),
                ),
              ],
            ),
            content: SizedBox(
              width: 550,
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      children: [
                        const Expanded(child: Text('Choose 2 to 4 apps')),
                        Text(
                          '${selected.length} / 4',
                          style: TextStyle(
                            color: palette.primary,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ],
                    ),
                    gap(8),
                    Wrap(
                      spacing: 8,
                      runSpacing: 4,
                      children: _pairApps.map(selector).toList(),
                    ),
                    gap(8),
                    Text(
                      selected.any(_blocked)
                          ? 'Remove apps paused for focus to continue.'
                          : 'Select an app again to remove it. Press F6 to switch panes.',
                      style: muted,
                    ),
                    const Divider(height: 26),
                    Text(
                      'Personal environments',
                      style: Theme.of(ctx).textTheme.titleSmall,
                    ),
                    for (final name in _environmentDefaults.keys)
                      environment(name),
                    const Divider(height: 24),
                    Text('Presets', style: Theme.of(ctx).textTheme.titleSmall),
                    for (final id in {..._layouts.keys, ...defaults})
                      preset(id),
                  ],
                ),
              ),
            ),
            actions: [
              if (apps.isNotEmpty)
                TextButton(
                  onPressed: () => Navigator.pop(d, 'end'),
                  child: const Text('Close workspace'),
                ),
              TextButton(
                onPressed: () => Navigator.pop(d),
                child: const Text('Cancel'),
              ),
              FilledButton.icon(
                onPressed: valid ? save : null,
                icon: const Icon(Icons.bookmark_add_outlined, size: 18),
                label: const Text('Save and open'),
              ),
            ],
          );
        },
      ),
    );
    if (!context.mounted ||
        !current() ||
        choice == null ||
        !host.access.allowDevice()) {
      return;
    }
    if (choice == 'new') {
      try {
        await Process.start(Platform.resolvedExecutable, const [
          '--new-window',
        ], mode: ProcessStartMode.detached);
      } catch (_) {
        if (context.mounted && current()) {
          notice(context, 'Could not open a new window.');
        }
      }
      return;
    }
    if (choice == 'end') {
      closeSplit();
      return;
    }
    final environment = choice.startsWith('env/') ? choice.substring(4) : null;
    final template = _environmentDefaults[environment];
    final prefs = _environments[environment];
    final names = template == null
        ? choice.split('+')
        : (prefs?['apps'] as List?)?.cast<String>() ?? template.$2;
    if (!_valid(names)) {
      return;
    }
    if (names.any(_blocked)) {
      notice(context, 'One of these apps is paused for focus.');
      return;
    }
    final layout = names.join('+');
    final preset = _layouts[layout];
    if (template != null) {
      _environmentAppearance = {
        'theme': prefs?['theme'] ?? template.$4,
        'railMode': prefs?['railMode'] ?? 'compact',
        if (prefs?['quiet'] == true) 'notifications': false,
      };
      api.preferences.value = Json.of(api.preferences.value);
      unawaited(
        _companion.applyEnvironment(
          environment!,
          (prefs?['tools'] as List?)?.cast<String>() ?? template.$3,
        ),
      );
    } else {
      _clearEnvironment();
    }
    _clearSelection();
    dockAll();
    _apps = List.unmodifiable([
      if (names.contains('finance')) 'finance',
      ...names.where((app) => app != 'finance'),
    ]);
    order = List.of(preset?.order ?? names);
    ratio = preset?.horizontal ?? .54;
    verticalRatio = preset?.vertical ?? .5;
    _activeLayout = layout;
    if (apps.contains('music')) {
      host.musicStarted = true;
    }
    unawaited(persist());
    if (_spaceName(host.route) != left) {
      host.launch(left);
    } else {
      redraw();
    }
  }
}

// The Finance grant is normally discarded when switching away. A second
// pane must leave the primary Finance view intact, including its lock timer.
bool alongsideFinance(BuildContext context) {
  final pane = context.getInheritedWidgetOfExactType<_WorkPane>();
  return pane?.secondary == true && pane?.hasFinance == true;
}

class _WorkPane extends InheritedWidget {
  const _WorkPane({
    required this.route,
    required this.secondary,
    required this.visible,
    required this.hasFinance,
    required super.child,
  });
  final String route;
  final bool secondary, visible, hasFinance;
  static _WorkPane? of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<_WorkPane>();
  @override
  bool updateShouldNotify(_WorkPane old) =>
      route != old.route ||
      secondary != old.secondary ||
      visible != old.visible ||
      hasFinance != old.hasFinance;
}

// Keep panes keyed by app across resizing, moving and full-window mode.
// The two persistent media hosts are also the panes used in a workspace.
extension _PaneOrder on _PairControl {
  List<String> get visualApps => [
    ...{...order.where(apps.contains), ...apps},
  ];
  List<String> get visibleApps {
    if (!enabled) {
      return [_spaceName(host.route)];
    }
    if (expanded != null &&
        apps.contains(expanded) &&
        !detached.containsKey(expanded)) {
      return [expanded!];
    }
    final available = visualApps
        .where((id) => !detached.containsKey(id))
        .toList();
    final shown = available.where((id) => !minimized.contains(id)).toList();
    return available.isEmpty
        ? [left]
        : shown.isEmpty
        ? available.take(1).toList()
        : shown;
  }
}

bool workspaceActive(BuildContext context) {
  if (!windowsClient) {
    return true;
  }
  final pane = context.getInheritedWidgetOfExactType<_WorkPane>();
  if (pane == null) {
    return true;
  }
  if (_cinemaCompact.value) {
    return pane.route == 'cinema';
  }
  final state = context.findAncestorStateOfType<_DesktopState>();
  return pane.visible &&
      (state == null ||
          (state._activePane ?? state.widget.route) == pane.route);
}

class _PairDesk extends StatefulWidget {
  const _PairDesk({required this.control, required this.primary});
  final _PairControl control;
  final Widget? primary;
  @override
  State<_PairDesk> createState() => _PairDeskState();
}

class _WorkspaceMove {
  const _WorkspaceMove(this.id);
  final String id;
}

class _PairDeskState extends State<_PairDesk> {
  final scopes = <String, FocusScopeNode>{};
  // Reuse hidden pane configurations between unrelated shell updates. A
  // visibility change still rebuilds the pane to release active resources.
  final Map<String, Widget> _sleeping = {};
  (int, int, Json)? _identity;
  String active = '';
  _PairControl get c => widget.control;
  String routeOf(String id) =>
      id == _spaceName(c.host.route) ? c.host.route : id;
  _DesktopState? get desktop =>
      context.findAncestorStateOfType<_DesktopState>();
  FocusScopeNode scope(String id) =>
      scopes.putIfAbsent(id, () => FocusScopeNode(debugLabel: 'Workspace $id'));
  @override
  void dispose() {
    c.dockAll();
    for (final node in scopes.values) {
      node.dispose();
    }
    super.dispose();
  }

  void focus(String id, {bool request = true}) {
    if (!mounted || !c.visibleApps.contains(id)) {
      return;
    }
    desktop?._activePane = routeOf(id);
    if (active != id) {
      setState(() => active = id);
    }
    if (request) {
      scope(id).requestFocus();
    }
  }

  void arrange(String id, {bool minimize = false, bool expand = false}) {
    if (minimize) {
      c.expanded = null;
      c.minimized.add(id);
      if (c.apps.every(c.minimized.contains)) {
        c.minimized.remove(c.apps.firstWhere((a) => a != id));
      }
    } else {
      c.minimized.remove(id);
      c.expanded = expand && c.expanded != id ? id : null;
    }
    final target = minimize ? c.visibleApps.first : id;
    c.focusRequest = target;
    c.redraw();
  }

  void move(String from, String to) {
    if (from == to || !c.apps.contains(from) || !c.apps.contains(to)) {
      return;
    }
    final ids = c.visualApps;
    c.order
      ..clear()
      ..addAll([
        for (final id in ids)
          id == from
              ? to
              : id == to
              ? from
              : id,
      ]);
    c.redraw();
    unawaited(c.persist());
  }

  Widget drop(String id, Widget child) => DragTarget<_WorkspaceMove>(
    onWillAcceptWithDetails: (e) => e.data.id != id,
    onAcceptWithDetails: (e) => move(e.data.id, id),
    builder: (ctx, items, _) => Stack(
      fit: StackFit.expand,
      children: [
        child,
        if (items.isNotEmpty)
          IgnorePointer(
            child: DecoratedBox(
              decoration: BoxDecoration(
                color: mint.withValues(alpha: .15),
                border: Border.all(color: mint, width: 2),
                borderRadius: BorderRadius.circular(10),
              ),
            ),
          ),
      ],
    ),
  );
  Future<void> receive(String id, WorkspaceCopy item) async {
    final spec = workspaceRoutes[item.kind];
    if (!item.valid ||
        spec == null ||
        !c.enabled ||
        !c.visibleApps.contains(id) ||
        !c.visibleApps.contains(_spaceName(spec.$1))) {
      return;
    }
    final api = c.api;
    final session = api.token;
    final epoch = api.accessRevision;
    bool valid() =>
        mounted &&
        c.enabled &&
        session == api.token &&
        epoch == api.accessRevision &&
        item.valid &&
        c.visibleApps.contains(id);
    try {
      // Re-check the source as well as the destination; a drag can outlive
      // an unlock grant, member change or screen lock.
      for (final app in [spec.$1, spec.$2]) {
        final grant = await api.post('v1/$app/access', {});
        if (!valid()) {
          return;
        }
        if (grant['locked'] == true || grant['restricted'] == true) {
          throw const ApiFailure('Unlock both apps before copying.');
        }
      }
      if (!valid() || !mounted) {
        return;
      }
      focus(id);
      switch (item.kind) {
        case 'playlist':
          workspaceFocus.value = item.data;
          workspaceFocus.value = null;
        case 'task':
          final project = _projectDesk[api];
          if (project == null ||
              !project.live ||
              project.pending ||
              project.snapshot) {
            throw const ApiFailure('Reopen Projects to schedule this task.');
          }
          await project.load(action: item.data['schedule']);
        case 'paper':
          final project = _projectDesk[api];
          if (project == null ||
              !project.live ||
              project.pending ||
              project.snapshot) {
            throw const ApiFailure('Open a project to attach this reference.');
          }
          await project.attachPaper(item.data);
      }
    } catch (e) {
      if (mounted) {
        notice(context, reason(e));
      }
    }
  }

  bool hasPlayerWindow(String id) =>
      id == 'cinema' && _cinemaFloating.value != null && c._unlocked;

  Widget pane(String id, Widget child, bool visible, String slot) {
    final secondary = id != _spaceName(c.host.route), route = routeOf(id);
    return Offstage(
      offstage: !visible,
      child: ExcludeFocus(
        excluding: !visible && !hasPlayerWindow(id),
        child: FocusScope(
          node: scope(slot),
          onFocusChange: (has) {
            if (has && visible && mounted && c.enabled && active != id) {
              WidgetsBinding.instance.addPostFrameCallback((_) {
                if (mounted && scope(slot).hasFocus) {
                  focus(id, request: false);
                }
              });
            }
          },
          child: Listener(
            behavior: HitTestBehavior.translucent,
            onPointerDown: (_) {
              if (c.enabled) {
                focus(id, request: active != id);
              }
            },
            child: LayoutBuilder(
              builder: (ctx, size) => MediaQuery(
                data: MediaQuery.of(ctx).copyWith(size: size.biggest),
                child: _WorkPane(
                  route: route,
                  secondary: secondary,
                  visible: visible,
                  hasFinance: c.enabled && c.apps.contains('finance'),
                  child: WorkspaceScope(
                    available: c.enabled ? c.visibleApps : const [],
                    child: WorkspaceReceiver(
                      id: id,
                      receive: (item) => receive(id, item),
                      child: child,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget button(String label, IconData icon, VoidCallback onTap) => IconButton(
    tooltip: label,
    onPressed: onTap,
    icon: Icon(icon, size: 17),
    padding: EdgeInsets.zero,
    constraints: const BoxConstraints.tightFor(width: 32, height: 32),
    visualDensity: VisualDensity.compact,
  );

  Widget tab(String id, double width) {
    final name = _appLabels[id] ?? id;
    final selected = active == id;
    final visible = c.visibleApps.contains(id);
    final floating = c.detached[id];
    final full = c.expanded == id;
    final theme = Theme.of(context).colorScheme;
    return SizedBox(
      width: width,
      height: 36,
      child: drop(
        id,
        Material(
          color: selected
              ? mint.withValues(alpha: .13)
              : theme.surfaceContainerHigh,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(11),
            side: BorderSide(
              color: selected
                  ? mint.withValues(alpha: .38)
                  : Colors.transparent,
            ),
          ),
          clipBehavior: Clip.antiAlias,
          child: Row(
            children: [
              Tooltip(
                message: 'Move $name',
                child: MouseRegion(
                  cursor: SystemMouseCursors.grab,
                  child: Draggable<_WorkspaceMove>(
                    data: _WorkspaceMove(id),
                    onDragEnd: (details) {
                      final box = context.findRenderObject();
                      if (!details.wasAccepted &&
                          box is RenderBox &&
                          !(Offset.zero & box.size).contains(
                            box.globalToLocal(details.offset),
                          )) {
                        c.detach(id);
                      }
                    },
                    feedback: Material(
                      elevation: 8,
                      borderRadius: BorderRadius.circular(12),
                      child: Padding(
                        padding: const EdgeInsets.all(12),
                        child: Text(name),
                      ),
                    ),
                    child: const SizedBox(
                      width: 24,
                      height: 34,
                      child: Icon(Icons.drag_indicator_rounded, size: 16),
                    ),
                  ),
                ),
              ),
              Expanded(
                child: Tooltip(
                  message: visible ? 'Focus $name' : 'Show $name',
                  child: InkWell(
                    onDoubleTap: () => arrange(id, expand: true),
                    onTap: () => floating != null
                        ? floating.activate()
                        : visible
                        ? focus(id)
                        : arrange(id),
                    child: Row(
                      children: [
                        appIcon(id, size: 21),
                        gapX(6),
                        Expanded(
                          child: Text(
                            name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 12,
                              fontWeight: FontWeight.w600,
                              color: visible
                                  ? theme.onSurface
                                  : theme.onSurfaceVariant,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              button(
                floating == null ? 'Move $name to a window' : 'Dock $name',
                floating == null ? Icons.open_in_new : Icons.call_received,
                () => floating == null ? c.detach(id) : c.dock(id),
              ),
              if (floating == null && visible)
                button(
                  'Minimize $name',
                  Icons.remove_rounded,
                  () => arrange(id, minimize: true),
                )
              else if (floating == null)
                button(
                  'Bring back $name',
                  Icons.visibility_outlined,
                  () => arrange(id),
                ),
              if (floating == null)
                button(
                  full ? 'Restore $name' : 'Expand $name',
                  full
                      ? Icons.fullscreen_exit_rounded
                      : Icons.fullscreen_rounded,
                  () => arrange(id, expand: true),
                ),
              gapX(4),
            ],
          ),
        ),
      ),
    );
  }

  void cycle() {
    final ids = c.visibleApps;
    focus(ids[(ids.indexOf(active) + 1) % ids.length]);
  }

  Widget tools(double width) {
    final ids = c.visualApps;
    final tabWidth = ((width - 132) / ids.length - 6).clamp(215.0, 275.0);
    return Material(
      color: Theme.of(context).colorScheme.surface,
      child: Row(
        children: [
          gapX(8),
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                spacing: 6,
                children: [for (final id in ids) tab(id, tabWidth)],
              ),
            ),
          ),
          button(
            'Edit workspace',
            Icons.dashboard_customize_outlined,
            () => c.choose(context),
          ),
          button('Switch pane · F6', Icons.swap_horiz_rounded, cycle),
          button('Close split', Icons.close_rounded, c.closeSplit),
          gapX(6),
        ],
      ),
    );
  }

  Widget divider(bool vertical, double span, double low) {
    final grip = vertical ? Icons.drag_indicator : Icons.drag_handle;
    void adjust(double amount) {
      setState(() {
        if (vertical) {
          c.ratio = (c.ratio + amount / span).clamp(low, 1 - low);
        } else {
          c.verticalRatio = (c.verticalRatio + amount / span).clamp(
            low,
            1 - low,
          );
        }
      });
    }

    return MouseRegion(
      cursor: vertical
          ? SystemMouseCursors.resizeColumn
          : SystemMouseCursors.resizeRow,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onDoubleTap: () {
          setState(() {
            if (vertical) {
              c.ratio = .5;
            } else {
              c.verticalRatio = .5;
            }
          });
          unawaited(c.persist());
        },
        onPanUpdate: (d) => adjust(vertical ? d.delta.dx : d.delta.dy),
        onPanEnd: (_) => unawaited(c.persist()),
        child: ColoredBox(
          color: Theme.of(context).colorScheme.surface,
          child: Center(child: Icon(grip, size: 14, color: mint)),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([_cinemaCompact, _cinemaFloating]),
    builder: (context, _) => LayoutBuilder(
      builder: (ctx, size) {
        final pip = _cinemaCompact.value;
        final root = _spaceName(c.host.route);
        if (c.enabled && c.popAfterRestore.isNotEmpty) {
          final ids = c.popAfterRestore.toList();
          c.popAfterRestore.clear();
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted && c.enabled) {
              for (final id in ids) {
                c.detach(id);
              }
            }
          });
        }

        final split = c.enabled && !pip;
        final ids = split ? c.visibleApps : [pip ? 'cinema' : root];
        final request = c.focusRequest;
        if (split) {
          c.focusRequest = null;
        }
        if (!ids.contains(active) || request != null) {
          active = ids.contains(request) ? request! : ids.first;
        }
        desktop?._activePane = split || pip ? routeOf(active) : null;
        if (split && request != null) {
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted && c.enabled) {
              focus(active);
            }
          });
        }
        final w = size.maxWidth, h = size.maxHeight, top = split ? 48.0 : 0.0;
        const gap = 14.0;
        final count = ids.length;
        final vertical = count > 2 || count == 2 && w >= 800;
        final horizontal = count > 2 || count == 2 && !vertical;
        final col = math.max(1.0, w - gap);
        final row = math.max(1.0, h - top - gap);
        final minW = math.min(.5, 390 / col);
        final minH = math.min(.5, 300 / row);
        final x = vertical ? col * c.ratio.clamp(minW, 1 - minW) : w;
        final y = horizontal
            ? row * c.verticalRatio.clamp(minH, 1 - minH) + top
            : h;
        final full = Rect.fromLTWH(0, top, w, math.max(0.0, h - top));
        final cells = [
          if (count == 1)
            full
          else ...[
            Rect.fromLTRB(0, top, x, count == 3 ? h : y),
            if (vertical) Rect.fromLTRB(x + gap, top, w, y),
            if (horizontal && count != 3) Rect.fromLTRB(0, y + gap, x, h),
            if (count >= 3) Rect.fromLTRB(x + gap, y + gap, w, h),
          ],
        ];
        final tabs = c.host.tabs;
        final selectedSlot = tabs.selected.app == root
            ? tabs.slot(tabs.selected)
            : root;
        String liveSlot(String id) => id == root ? selectedSlot : id;
        final hosts = <String>{
          if ((widget.primary != null && root != 'launcher') ||
              root == 'hobbies')
            selectedSlot,
          // Reuse the same keyed panes when a tab becomes a workspace pane
          // and vice versa. Finance always re-enters through its access gate.
          if (c._unlocked)
            for (final tab in c.host.tabs.items)
              if (!tabs.dormant.contains(tab.id) &&
                  _retainedTabs.contains(tab.app) &&
                  !c._blocked(tab.app))
                tabs.slot(tab),
          if (c._unlocked)
            ...c.detached.keys.where((id) => !c._blocked(id)).map(liveSlot),
          if (c.enabled) ...c.apps.map(liveSlot),
          if (c.host.holdsTransfer('learning') &&
              !tabs.items.any((t) => t.app == 'learning'))
            'learning',
          if ((c.host.musicStarted || c.host.holdsTransfer('music')) &&
              c.api.token.isNotEmpty)
            'music',
          if (c.host.route == 'cinema' ||
              c.api.cinemaStrip.value != null ||
              hasPlayerWindow('cinema') ||
              pip ||
              c.host.holdsTransfer('cinema'))
            'cinema',
        };
        final identity = (
          c.api.sessionRevision,
          c.api.accessRevision,
          c.api.preferences.value,
        );
        if (_identity != identity || split || pip || !c._unlocked) {
          _sleeping.clear();
        }
        _identity = identity;
        _sleeping.removeWhere((key, _) => !hosts.contains(key));
        Widget tile(String slot) {
          final id = slot.split('@').first;
          final current = slot == liveSlot(id);
          final i = current ? ids.indexOf(id) : -1;
          final pop = current && c._unlocked && !c._blocked(id) && !pip
              ? c.detached[id]
              : null;
          final show = i >= 0 || pop != null;
          final rect = i >= 0 ? cells[i] : full;
          final retain =
              !show &&
              !split &&
              !pip &&
              c._unlocked &&
              !hasPlayerWindow(id) &&
              _retainedTabs.contains(id) &&
              id != 'cinema' &&
              id != 'hobbies';
          if (!retain) _sleeping.remove(slot);
          final child =
              _sleeping[slot] ??
              switch (id) {
                'hobbies' => HobbiesScreen(
                  api: c.api,
                  visible: show,
                  exit: c.host.openLibrary,
                  logout: c.host.logout,
                  clear: c.host.widget.dropRoutes,
                ),
                'music' => MusicScreen(
                  tabId: tabs.viewFor('music'),
                  api: c.api,
                  visible: show,
                  exit: c.host.openLibrary,
                  logout: c.host.logout,
                  clear: c.host.widget.dropRoutes,
                ),
                'cinema' => CinemaApp(
                  tabId: tabs.viewFor('cinema'),
                  api: c.api,
                  visible: show,
                  exit: c.host.openLibrary,
                  logout: c.host.logout,
                  clear: c.host.widget.dropRoutes,
                ),
                _ =>
                  slot == selectedSlot && id == root
                      ? widget.primary!
                      : c.host._screen(ctx, id, slot),
              };
          if (retain) _sleeping[slot] = child;
          final content = KeyedSubtree(
            key: c.surfaces.putIfAbsent(
              slot,
              () => GlobalKey(debugLabel: 'pane/$slot'),
            ),
            child: TickerMode(
              enabled: show || hasPlayerWindow(id),
              child: RepaintBoundary(
                child: Listener(
                  onPointerDown: (_) => tabs.restoreScroll.remove(slot),
                  onPointerSignal: (_) => tabs.restoreScroll.remove(slot),
                  child: NotificationListener<ScrollMetricsNotification>(
                    onNotification: (event) {
                      final offset = tabs.restoreScroll[slot];
                      final metrics = event.metrics;
                      if (!show ||
                          offset == null ||
                          !c._unlocked ||
                          metrics.axis != Axis.vertical ||
                          metrics.maxScrollExtent < offset ||
                          metrics.viewportDimension < 160) {
                        return false;
                      }
                      final pos = Scrollable.maybeOf(event.context)?.position;
                      if (pos == null || !pos.hasPixels || pos.pixels != 0) {
                        return false;
                      }
                      final lease = c.api.accessRevision;
                      WidgetsBinding.instance.addPostFrameCallback((_) {
                        if (!mounted ||
                            !event.context.mounted ||
                            !c._unlocked ||
                            lease != c.api.accessRevision ||
                            tabs.restoreScroll.remove(slot) != offset ||
                            !pos.hasPixels ||
                            pos.pixels != 0 ||
                            !pos.hasContentDimensions) {
                          return;
                        }
                        if (pos.maxScrollExtent >= offset) {
                          pos.jumpTo(offset);
                        }
                      });
                      return false;
                    },
                    child: LifePageStorage(child: pane(id, child, show, slot)),
                  ),
                ),
              ),
            ),
          );
          if (pop != null) {
            final top = c.pinned.contains(id);
            return Positioned.fromRect(
              key: ValueKey('desk/$slot'),
              rect: rect,
              child: ViewAnchor(
                view: pop.build(
                  Material(
                    child: ScaffoldMessenger(
                      child: Column(
                        children: [
                          SizedBox(
                            height: 43,
                            child: Row(
                              children: [
                                gapX(14),
                                appIcon(id, size: 22),
                                gapX(8),
                                Expanded(child: Text(_appLabels[id] ?? id)),
                                button(
                                  'Snap left',
                                  Icons.align_horizontal_left,
                                  () => pop.place('left'),
                                ),
                                button(
                                  'Snap right',
                                  Icons.align_horizontal_right,
                                  () => pop.place('right'),
                                ),
                                button(
                                  top ? 'Unpin' : 'Always on top',
                                  top
                                      ? Icons.push_pin
                                      : Icons.push_pin_outlined,
                                  () {
                                    if (!c.pinned.remove(id)) {
                                      c.pinned.add(id);
                                    }
                                    unawaited(pop.place(top ? 'unpin' : 'pin'));
                                    c.redraw();
                                  },
                                ),
                                button(
                                  'Dock · Ctrl+Shift+D',
                                  Icons.call_received,
                                  () => c.dock(id),
                                ),
                                gapX(8),
                              ],
                            ),
                          ),
                          Expanded(child: _PaneSurface(content: content)),
                        ],
                      ),
                    ),
                  ),
                ),
                child: i >= 0
                    ? Center(
                        child: TextButton.icon(
                          onPressed: () => c.dock(id),
                          icon: const Icon(Icons.call_received),
                          label: Text('Dock ${_appLabels[id]}'),
                        ),
                      )
                    : const SizedBox.shrink(),
              ),
            );
          }
          return Positioned.fromRect(
            key: ValueKey('desk/$slot'),
            rect: rect,
            child: ClipRect(
              child: drop(
                id,
                Stack(
                  fit: StackFit.expand,
                  children: [
                    content,
                    if (split && show && id == active)
                      IgnorePointer(
                        child: DecoratedBox(
                          decoration: BoxDecoration(
                            border: Border.all(
                              color: mint.withValues(alpha: .29),
                              width: 1,
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          );
        }

        return CallbackShortcuts(
          bindings: {
            if (split) const SingleActivator(LogicalKeyboardKey.f6): cycle,
          },
          child: Stack(
            fit: StackFit.expand,
            children: [
              // Each Home has a separate search field, results and scroll state.
              for (final tab in c.host.tabs.items)
                if (tab.app == 'launcher' &&
                    (c._unlocked || root == 'launcher'))
                  _HomeTab(
                    key: ValueKey('home-tab/${tab.id}'),
                    visible:
                        !pip &&
                        root == 'launcher' &&
                        c.host.tabs.selected.id == tab.id,
                    host: c.host,
                    id: tab.id,
                  ),
              for (final id in hosts) tile(id),
              if (split) ...[
                Positioned(
                  left: 0,
                  top: 0,
                  right: 0,
                  height: top,
                  child: tools(w),
                ),
                if (vertical)
                  Positioned(
                    left: x,
                    top: top,
                    bottom: 0,
                    width: gap,
                    child: divider(true, col, minW),
                  ),
                if (horizontal)
                  Positioned(
                    left: count == 3 ? x + gap : 0,
                    top: y,
                    right: 0,
                    height: gap,
                    child: divider(false, row, minH),
                  ),
              ],
            ],
          ),
        );
      },
    ),
  );
}

class _HomeTab extends StatelessWidget {
  const _HomeTab({
    super.key,
    required this.host,
    required this.id,
    required this.visible,
  });
  final _SessionState host;
  final int id;
  final bool visible;

  @override
  Widget build(BuildContext context) => Offstage(
    offstage: !visible,
    child: ExcludeFocus(
      excluding: !visible,
      child: TickerMode(
        enabled: visible,
        child: RepaintBoundary(
          child: _Launcher(
            key: ValueKey(id),
            api: host.api,
            open: host.launch,
            refresh: host.refreshHome,
            logout: host.homeLogout,
            error: visible ? host.error : '',
          ),
        ),
      ),
    ),
  );
}

class _PaneSurface extends StatelessWidget {
  const _PaneSurface({required this.content});
  final Widget content;
  @override
  Widget build(BuildContext context) => Navigator(
    pages: [MaterialPage<void>(child: LifePageStorage(child: content))],
    onDidRemovePage: (_) {},
  );
}
