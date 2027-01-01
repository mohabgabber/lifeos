part of 'main.dart';

// A local overlay, not a workspace. Phone users keep the existing stack,
// cannot mount multiple apps and still enter through the normal app gates.
const _phoneWidgets = <String, List<String>>{
  'Work': ['schedule', 'focus', 'continue'],
  'Study': ['reviews', 'focus', 'documents'],
  'Trading': ['continue', 'context'],
  'Relax': ['continue'],
  'Morning': ['moments', 'context', 'workout', 'schedule'],
  'Travel': ['schedule', 'transfers', 'continue'],
};

String _phonePresetName(LedgerApi api) {
  if (windowsClient || api.token.isEmpty) return '';
  final name = api.phoneEnvironments['active'];
  return name is String && _phoneWidgets.containsKey(name) ? name : '';
}

Json? _phonePreset(LedgerApi api) {
  final name = _phonePresetName(api);
  if (name.isEmpty) return null;
  final template = _environmentDefaults[name]!;
  final raw = api.phoneEnvironments[name];
  final Json saved = raw is Json ? raw : {};
  final apps = saved['apps'] is List
      ? (saved['apps'] as List).whereType<String>()
      : [
          ...template.$2,
          if (name == 'Relax') 'hobbies',
          if (name == 'Travel') 'settings',
        ];
  return {
    'theme': _prefThemes.containsKey(saved['theme'])
        ? saved['theme']
        : template.$4,
    'quiet': saved['quiet'] ?? (name == 'Work' || name == 'Study'),
    'apps': apps
        .map(_restoredApp)
        .where(_appLabels.containsKey)
        .toSet()
        .take(8)
        .toList(),
    'widgets': saved['widgets'] is List
        ? (saved['widgets'] as List)
              .whereType<String>()
              .where(_HomeCardState.names.containsKey)
              .toSet()
              .toList()
        : _phoneWidgets[name],
  };
}

Json _phoneAppearance(LedgerApi api, Json normal) {
  final env = _phonePreset(api);
  if (env == null) return normal;
  return {
    ...normal,
    if (api.appearanceRoute != 'settings') 'theme': env['theme'],
    if (env['quiet'] == true) 'notifications': false,
  };
}

class _PhoneEnvironmentPicker extends StatefulWidget {
  const _PhoneEnvironmentPicker(this.api, this.open);
  final LedgerApi api;
  final ValueChanged<String> open;
  @override
  State<_PhoneEnvironmentPicker> createState() => _PhoneEnvironmentState();
}

class _PhoneEnvironmentState extends State<_PhoneEnvironmentPicker> {
  bool busy = false;
  Future<void> choose(String name, [Json? setup]) async {
    if (busy) return;
    setState(() => busy = true);
    try {
      await widget.api.savePhoneEnvironment({
        ...widget.api.phoneEnvironments,
        'active': name,
        name: ?setup,
      });
    } catch (e) {
      if (mounted) notice(context, reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> edit(String name, Json env) async {
    final session = widget.api.token;
    final picks = (env['apps'] as List).cast<String>().toList();
    String theme = env['theme'];
    bool quiet = env['quiet'] == true;
    final items = _apps(widget.api.preferences.value);
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, draw) => AlertDialog(
          title: Text('$name environment'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Text(
                  'Choose up to eight shortcuts in order. Change the cards using Widgets on Home.',
                ),
                gap(12),
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final id in {...picks, ...items})
                      FilterChip(
                        label: Text(_appLabels[id]!),
                        selected: picks.contains(id),
                        onSelected: picks.length >= 8 && !picks.contains(id)
                            ? null
                            : (v) => draw(() {
                                if (v) {
                                  picks.add(id);
                                } else {
                                  picks.remove(id);
                                }
                              }),
                      ),
                  ],
                ),
                gap(14),
                DropdownButtonFormField<String>(
                  initialValue: theme,
                  decoration: const InputDecoration(labelText: 'Appearance'),
                  items: [
                    for (final t in _prefThemes.entries)
                      DropdownMenuItem(value: t.key, child: Text(t.value)),
                  ],
                  onChanged: (s) => draw(() => theme = s ?? theme),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Mute alerts while active'),
                  value: quiet,
                  onChanged: (v) => draw(() => quiet = v),
                ),
                const Text(
                  'Saved only on this phone. Choose Default to use your regular settings.',
                  style: TextStyle(fontSize: 13),
                ),
              ],
            ),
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
      ),
    );
    if (!mounted ||
        ok != true ||
        session != widget.api.token ||
        name != _phonePresetName(widget.api)) {
      return;
    }
    await choose(name, {...env, 'theme': theme, 'apps': picks, 'quiet': quiet});
  }

  @override
  Widget build(BuildContext context) {
    final name = _phonePresetName(widget.api);
    final env = _phonePreset(widget.api);
    return Padding(
      padding: const EdgeInsets.only(top: 12, bottom: 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    children: [
                      for (final label in ['', ..._phoneWidgets.keys])
                        Padding(
                          padding: const EdgeInsets.only(right: 7),
                          child: ChoiceChip(
                            avatar: Icon(
                              _environmentDefaults[label]?.$1 ??
                                  Icons.auto_awesome_outlined,
                              size: 17,
                            ),
                            label: Text(label.isEmpty ? 'Default' : label),
                            selected: name == label,
                            onSelected: busy ? null : (_) => choose(label),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
              if (env != null)
                IconButton(
                  tooltip: 'Edit $name',
                  onPressed: busy ? null : () => edit(name, env),
                  icon: const Icon(Icons.tune_rounded),
                ),
            ],
          ),
          if (env != null)
            Wrap(
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                if (env['quiet'] == true)
                  const Tooltip(
                    message: 'Alerts muted',
                    child: Icon(Icons.notifications_off_outlined, size: 18),
                  ),
                for (final id in (env['apps'] as List).cast<String>())
                  TextButton(
                    onPressed: () => widget.open(id),
                    child: Text(_appLabels[id]!),
                  ),
              ],
            ),
        ],
      ),
    );
  }
}
