part of 'main.dart';

final _widgetLimitGroup = Expando<String>();
final _limitRepair = Expando<bool>();
const _limitPalette = ['#74d5bc', '#91adff', '#df9aef', '#f0b571', '#ff938b'];
const _limitFields = [
  'id',
  'name',
  'targets',
  'color',
  'icon',
  'once',
  'activeDay',
  'notifyOnly',
  'message',
  'intervention',
  'zone',
  'daily',
  'needsDaily',
  'opens',
  'session',
  'cooldown',
  'delay',
  'progressive',
  'hold',
  'rotation',
  'focus',
  'ranges',
  'baseline',
  'baselineAt',
];
Json _limitRule(Json g) => {
  for (final k in _limitFields)
    if (g[k] != null)
      k: switch (k) {
        'intervention' => g['base'] ?? g[k],
        'delay' => g['delayCap'] ?? g[k],
        _ => g[k],
      },
};
const _groupGlyphs = <String, IconData>{
  'Social': Icons.forum_outlined,
  'Games': Icons.sports_esports_outlined,
  'Video': Icons.ondemand_video,
  'Reading': Icons.menu_book,
  'Focus': Icons.adjust,
  'Apps': Icons.apps,
};
String limitSuggestedIcon(String text) {
  final key = text.toLowerCase();
  if (RegExp('social|instagram|tiktok|reddit|twitter|facebook').hasMatch(key)) {
    return 'Social';
  }
  if (RegExp('game|steam|xbox|play').hasMatch(key)) {
    return 'Games';
  }
  if (RegExp('video|youtube|netflix|movie').hasMatch(key)) {
    return 'Video';
  }
  if (RegExp('reading|book|news|article').hasMatch(key)) {
    return 'Reading';
  }
  if (RegExp('work|study|focus').hasMatch(key)) {
    return 'Focus';
  }
  return 'Apps';
}

Color _limitColor(Json g) => Color(
  0xff000000 |
      (int.tryParse('${g['color']}'.replaceAll('#', ''), radix: 16) ??
          0x74d5bc),
);
String _minuteLabel(int m) =>
    "${(m ~/ 60).toString().padLeft(2, '0')}:${(m % 60).toString().padLeft(2, '0')}";
String _limitDescription(Json g) => [
  '${g['daily']} min/day',
  if (number(g['opens']) > 0) '${g['opens']} opens',
  if (number(g['session']) > 0) '${g['session']} min/session',
  if (number(g['cooldown']) > 0) '${g['cooldown']} min cooldown',
  g['intervention'] == 'Arithmetic'
      ? 'Arithmetic'
      : '${g['delay']}s ${g['intervention']}',
].join(' · ');

extension _DailyLimits on _DailyState {
  List<Json> get limitGroups => rows(limitSnapshot?['groups']).toList();
  Future<Map<String, String>> limitApps() async {
    if (windowsClient) {
      return _header(context)?.pc?.knownApps() ?? {};
    }
    return Map<String, String>.from(
      (await native('boundaryApps'))['apps'] ?? {},
    );
  }

  Json makeGroup(String name, List<String> targets, int minutes) => {
    'id': requestKey(),
    'name': name,
    'daily': minutes,
    'color': _limitPalette.first,
    'targets': targets,
    'delay': 5,
    'zone': zone,
    'intervention': 'Pause',
    'ranges': <Json>[],
  };
  Future<void> historyLimits({bool cancel = false}) async {
    final result = await room.call('limits', {
      'insights': true,
      if (cancel) ...{
        'revision': limitSnapshot?['revision'],
        'cancelChange': true,
      },
    });
    if (active) {
      limitSnapshot = result;
      draw();
    }
  }

  Widget limitHistory(Json g) {
    final info = g['insights'];
    if (info == null) {
      return TextButton.icon(
        onPressed: () => run(historyLimits),
        icon: const Icon(Icons.insights),
        label: const Text('Usage trends'),
      );
    }
    final days = (info['days'] as List).cast<int>(),
        hours = (info['hours'] as List).cast<int>();
    int total(Iterable<int> rows) =>
        rows.fold<int>(0, (a, b) => a + b) ~/ 60000;
    final peak = math.max(1, days.reduce(math.max));
    final maxHour = math.max(1, hours.reduce(math.max));
    final first = DateTime.parse(info['first']);
    final attempts = (info['attempts'] as Map),
        grants = (info['grants'] as Map);
    return Padding(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Last seven days · ${total(days.skip(7))} min   Previous seven · ${total(days.take(7))} min',
          ),
          const Text('Recorded usage only. Today is incomplete.'),
          SizedBox(
            height: 76,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                for (final (i, n) in days.indexed)
                  Expanded(
                    child: Tooltip(
                      message:
                          '${_healthDate(_dyDay(first, i))} · ${n ~/ 60000} min',
                      child: Container(
                        margin: const EdgeInsets.symmetric(horizontal: 2),
                        height: 2 + 68 * n / peak,
                        decoration: BoxDecoration(
                          color: _limitColor(g)
                              .withValues(alpha: i < 7 ? .4 : 1),
                          borderRadius: BorderRadius.circular(3),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          Text('Usage by hour · ${g['zone']}'),
          Row(
            children: [
              for (final (h, n) in hours.indexed)
                Expanded(
                  child: Tooltip(
                    message: '$h:00 · ${n ~/ 60000} min',
                    child: Container(
                      height: 24,
                      margin: const EdgeInsets.all(1),
                      color: _limitColor(g)
                          .withValues(alpha: .08 + .92 * n / maxHour),
                    ),
                  ),
                ),
            ],
          ),
          const Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text('00'),
              Text('06'),
              Text('12'),
              Text('18'),
              Text('24'),
            ],
          ),
          if (number(info['observed']) > 0)
            Text(
              '${info['within']} of ${info['observed']} completed days with recorded use were within the current daily budget.',
            ),
          Text(
            'Longest uninterrupted use · ${number(info['longest']) ~/ 60000} min   Emergency extensions · ${info['emergency'] ?? 0}',
          ),
          for (final k in {
            ...attempts.keys,
            ...grants.keys,
            ...(info['exits'] as Map? ?? {}).keys,
            ...(info['declined'] as Map? ?? {}).keys,
          })
            Text(
              '$k · ${attempts[k] ?? 0} attempts · ${grants[k] ?? 0} opens · ${info["declined"]?[k] ?? 0} declined · ${info["exits"]?[k] ?? 0} ended early · ${number(info["following"]?[k]) ~/ 60000} min after opening',
            ),
          if (attempts.isNotEmpty)
            const Text(
              'Usage after opening is per device. Shared totals count simultaneous use once. Missing samples cannot show whether a pause saved time.',
            ),
        ],
      ),
    );
  }

  Future<void> refreshIcons() async {
    // Resolve only selected targets, entirely on this device. Icons are
    // memory-only and never enter rule snapshots or analytics.
    final snapshot = limitSnapshot;
    try {
      final apps = await limitApps();
      if (!mounted || !active || snapshot != limitSnapshot) {
        return;
      }
      final names = limitGroups
          .expand((g) => (g['targets'] as List).cast<String>())
          .where(apps.containsKey)
          .toSet()
          .take(40)
          .toList();
      final pc = _header(context)?.pc;
      final status = windowsClient ? null : await native('status');
      final pcLimits = pc?.config['limits'];
      final on = windowsClient
          ? pcLimits is Map && pcLimits['groups'] is List && pc?.enabled == true
          : status?['limitsActive'] == true;
      final repair = windowsClient
          ? pc?.enabled != true
          : status?['usage'] != true ||
                status?['automatic'] != true ||
                status?['overlay'] != true;
      final icons = names.isEmpty
          ? <String, Uint8List>{}
          : await (windowsClient ? _PcUsage.bridge : _dailyNative)
                .invokeMapMethod<String, Uint8List>(
                  'limitIcons',
                  windowsClient ? names : {'owner': owner, 'targets': names},
                );
      if (active && snapshot == limitSnapshot) {
        mappedNames = apps;
        activeHere = on;
        _limitRepair[this] = repair;
        limitIcons = icons ?? {};
        draw();
      }
    } catch (_) {
      if (active && snapshot == limitSnapshot) {
        mappedNames = null;
        activeHere = null;
        _limitRepair[this] = true;
        limitIcons = {};
        draw();
      }
    }
  }

  Widget limitGlyph(String app, Json g) {
    final icon = limitIcons[app];
    final fallback = Icon(
      app.startsWith('site:')
          ? Icons.language
          : _groupGlyphs[g['icon'] ?? limitSuggestedIcon(g['name'])] ??
                Icons.apps,
      color: _limitColor(g),
      size: 20,
    );
    return Tooltip(
      message: mappedNames?[app] ?? app,
      child: CircleAvatar(
        radius: 15,
        backgroundColor: Theme.of(context).colorScheme.surfaceContainerHighest,
        child: icon == null
            ? fallback
            : ClipOval(
                child: Image.memory(
                  icon,
                  width: 27,
                  height: 27,
                  errorBuilder: (_, _, _) => fallback,
                ),
              ),
      ),
    );
  }

  Widget stackedTargets(Json g) {
    final apps = (g['targets'] as List).cast<String>();
    final show = [
      ...apps.where(limitIcons.containsKey),
      ...apps.where((a) => !limitIcons.containsKey(a)),
    ].take(3).toList();
    return SizedBox(
      width: 30.0 + math.max(0, show.length - 1) * 20,
      height: 31,
      child: Stack(
        children: [
          for (final (i, k) in show.indexed)
            Positioned(left: i * 20.0, child: limitGlyph(k, g)),
        ],
      ),
    );
  }

  Future<void> refreshLimits() async {
    if (!_zonesLoaded) {
      zones.initializeTimeZones();
      _zonesLoaded = true;
    }
    final boot = await LedgerApi.storage.read(key: 'daily.limit-boot/$owner');
    if (!active) {
      return;
    }
    restartLimits = boot != 'no';
    final fresh = await room.call('limits', {});
    if (!active) {
      return;
    }
    limitSnapshot = fresh;
    unawaited(refreshIcons());
    final marker = 'daily.limit-migration/$owner';
    if (await LedgerApi.storage.read(key: marker) == null) {
      final Json old = jsonDecode(
        await LedgerApi.storage.read(key: 'daily.limits/$owner') ?? '{}',
      );
      if (boot == null && old['reboot'] is bool) {
        restartLimits = old['reboot'] == true;
        await LedgerApi.storage.write(
          key: 'daily.limit-boot/$owner',
          value: restartLimits ? 'yes' : 'no',
        );
      }
      final report = rows(data['report']?['appTime']?['apps']).toList();
      final candidates = <String, int>{
        for (final a in report)
          if (number(a['limit']) > 0) a['package']: number(a['limit']).round(),
        ...Map<String, int>.from(old['limits'] ?? {}),
      };
      final all = limitGroups;
      final before = all.length;
      for (final c in candidates.entries) {
        if (all.any((g) => (g['targets'] as List).contains(c.key))) {
          continue;
        }
        final prior = report.where((a) => a['package'] == c.key).firstOrNull;
        final g = makeGroup(c.key, [c.key], c.value);
        g['id'] = sha256.convert(utf8.encode('$owner/${c.key}')).toString();
        g['message'] = old['reminder'] ?? '';
        g['baseline'] = (number(prior?['today']) * 60000).round();
        if (old['limits']?[c.key] != null) {
          g['once'] = old['repeat'] != true;
          if (old['puzzle'] == true) {
            g['intervention'] = 'Arithmetic';
          }
          if (windowsClient && old['card'] != true) {
            g['notifyOnly'] = true;
          }
          final days = (old['days'] as List? ?? [1, 2, 3, 4, 5, 6, 7])
              .cast<int>();
          g['ranges'] = [
            {
              'days': [1, 2, 3, 4, 5, 6, 7],
              'from': 0,
              'to': 0,
              'rule': 'Allowed',
            },
            {
              'days': days,
              'from': (old['from'] ?? 0) * 60,
              'to': (old['to'] ?? 0) * 60,
              'rule': 'Restricted',
            },
          ];
        }
        all.add(g);
      }
      if (all.length != before && active) {
        await saveLimits(all);
      }
      if (active) {
        await LedgerApi.storage.write(key: marker, value: '1');
      }
    }
    if (!active) {
      return;
    }
    draw();
    if (limitTarget.isNotEmpty) {
      final target = limitTarget;
      limitTarget = '';
      await editLimit(
        limitGroups
            .where((g) => (g['targets'] as List).contains(target))
            .firstOrNull,
        seed: target,
      );
    }
  }

  Future<void> saveLimits(List<Json> groups) async {
    final result = await room.call('limits', {
      'revision': limitSnapshot?['revision'] ?? 0,
      'rules': groups.map(_limitRule).toList(),
    });
    if (!active) {
      return;
    }
    limitSnapshot = result;
    unawaited(refreshIcons());
    draw();
    if (await LedgerApi.storage.read(key: 'daily.limit-active/$owner') ==
            'yes' &&
        active) {
      await activateLimits();
    }
  }

  Future<void> activateLimits({bool stop = false}) async {
    final apps = stop ? <String, String>{} : await limitApps();
    if (!active) {
      return;
    }
    final limits = <String, int>{
      for (final g in limitGroups)
        for (final app in g['targets'])
          if (apps.containsKey(app) && g['needsDaily'] != true) app: g['daily'],
    };
    final off = stop || limits.isEmpty;
    final plan = <String, dynamic>{
      'groups': [
        for (final group in limitGroups)
          if (group['needsDaily'] != true &&
              (group['targets'] as List).any(limits.containsKey))
            {
              ...group,
              'targets': (group['targets'] as List)
                  .where(limits.containsKey)
                  .toList(),
              'breakdown': null,
              'insights': null,
            },
      ],
      'limits': limits,
      'repeat': true,
      'reboot': restartLimits,
      'days': [1, 2, 3, 4, 5, 6, 7],
      'card': true,
    };
    if (!mounted || !active) {
      return;
    }
    if (windowsClient) {
      final pc = _header(context)?.pc;
      if (pc == null || !pc.enabled) {
        throw const ApiFailure('Enable PC app usage in Daily sources first.');
      }
      await pc.boundaries(off ? null : plan);
    } else {
      if (off) {
        await native('stopBoundaries');
        await room.call('limit-enroll', {'enable': false});
      } else {
        final status = await native('status');
        if (status['automatic'] != true) {
          throw const ApiFailure(
            'Enable automatic sync with app usage in Sources to share this allowance.',
          );
        }
        if (status['usage'] != true || status['overlay'] != true) {
          throw const ApiFailure(
            'Enable app usage, notifications and the optional overlay in Daily sources.',
          );
        }
        final credential = await room.call('limit-enroll', {'enable': true});
        if (active) {
          await native('boundaries', {
            ...plan,
            'groups': jsonEncode(plan['groups']),
            'limitsTicket': credential['limitsTicket'],
          });
        }
      }
    }
    await LedgerApi.storage.write(
      key: 'daily.limit-active/$owner',
      value: off ? 'no' : 'yes',
    );
    if (active) {
      try {
        final snapshot = await room.call('limits', {
          'setup': {
            'kind': windowsClient ? 'windows' : 'android',
            'enabled': !off,
            'targets': off ? <String>[] : limits.keys.take(500).toList(),
          },
        });
        if (!active) {
          return;
        }
        limitSnapshot = snapshot;
      } catch (_) {
        if (!active) {
          return;
        }
      }
      activeHere = !off;
      if (!stop) mappedNames = apps;
      draw();
    }
    if (active) {
      message(
        off
            ? (stop
                  ? 'Device reminders stopped'
                  : 'No mapped apps on this device')
            : 'Device reminders enabled',
      );
    }
  }

  Widget deviceProtection(BuildContext ctx) {
    final on = activeHere == true;
    final repair = _limitRepair[this] == true;
    final available = limitGroups.any(
      (g) =>
          g['needsDaily'] != true &&
          (g['targets'] as List).any(
            (a) => mappedNames?.containsKey(a) == true,
          ),
    );
    final colors = Theme.of(ctx).colorScheme;
    final tint = on ? const Color(0xff6ce7bd) : colors.primary;
    final device = windowsClient ? 'Windows' : 'Android';
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 16),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(22),
        border: Border.all(color: tint.withValues(alpha: .24)),
        gradient: LinearGradient(
          colors: [tint.withValues(alpha: .15), colors.surfaceContainerLow],
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              CircleAvatar(
                backgroundColor: tint.withValues(alpha: .12),
                child: Icon(
                  on ? Icons.shield : Icons.shield_outlined,
                  color: tint,
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'Protect this device',
                      style: Theme.of(ctx).textTheme.titleMedium,
                    ),
                    const SizedBox(height: 3),
                    Text(
                      repair && limitGroups.isNotEmpty
                          ? 'Permissions needed'
                          : on
                          ? '$device · Active'
                          : limitGroups.isEmpty
                          ? 'Create a group to begin'
                          : !available
                          ? 'Add apps installed here'
                          : '$device · Off',
                      style: muted,
                    ),
                  ],
                ),
              ),
              Switch(
                value: on,
                onChanged: on || (available && !repair)
                    ? (value) => run(() => activateLimits(stop: !value))
                    : null,
              ),
            ],
          ),
          if (repair && limitGroups.isNotEmpty)
            TextButton.icon(
              onPressed: sources,
              icon: const Icon(Icons.settings_outlined, size: 17),
              label: const Text('Check permissions'),
            ),
        ],
      ),
    );
  }

  List<Widget> limitsPage(BuildContext ctx) => [
    deviceProtection(ctx),
    const SizedBox(height: 14),
    Row(
      children: [
        Expanded(
          child: Text(
            'Daily budgets',
            style: Theme.of(ctx).textTheme.titleLarge,
          ),
        ),
        IconButton(
          tooltip: 'Refresh limits',
          icon: const Icon(Icons.refresh),
          onPressed: () => run(refreshLimits),
        ),
        const SizedBox(width: 4),
        FilledButton.icon(
          onPressed: limitSnapshot == null
              ? null
              : () => run(() => editLimit(null)),
          icon: const Icon(Icons.add),
          label: const Text('Group'),
        ),
      ],
    ),
    const SizedBox(height: 8),
    if (limitGroups.any(
      (g) => g['once'] == true && (g['activeDay'] ?? '') == '',
    ))
      ListTile(
        leading: const Icon(Icons.today_outlined),
        title: const Text('Resume one-day limits'),
        subtitle: Text(
          'No start date was saved for ${limitGroups.where((g) => g["once"] == true && (g["activeDay"] ?? "") == "").map((g) => g["name"]).join(", ")}.',
        ),
        trailing: TextButton(
          onPressed: () => run(() async {
            await saveLimits([
              for (final g in limitGroups)
                if (g['once'] == true && (g['activeDay'] ?? '') == '')
                  {
                    ...g,
                    'activeDay': _healthDate(
                      tz.TZDateTime.now(tz.getLocation(g['zone'])),
                    ),
                  }
                else
                  g,
            ]);
          }),
          child: const Text('Start today'),
        ),
      ),
    if (limitSnapshot?['effective'] != null)
      this.tile(
        ListTile(
          title: const Text('Scheduled limit change'),
          subtitle: Text(
            'Takes effect ${_dyDate(limitSnapshot!['effective'])}',
          ),
          trailing: TextButton(
            onPressed: () => run(() => historyLimits(cancel: true)),
            child: const Text('Cancel'),
          ),
        ),
      ),
    if (limitSnapshot == null)
      const LinearProgressIndicator()
    else if (limitGroups.isEmpty)
      this.tile(
        const Text(
          'Choose apps and sites to share one allowance. Enable the rules separately on each device.',
        ),
      ),
    for (final g in [
      ...limitGroups.where((g) => g['id'] == selectedLimitGroup),
      ...limitGroups.where((g) => g['id'] != selectedLimitGroup),
    ])
      this.tile(
        ExpansionTile(
          initiallyExpanded: g['id'] == selectedLimitGroup,
          key: ValueKey((g['id'], selectedLimitGroup)),
          tilePadding: EdgeInsets.zero,
          title: Row(
            children: [
              Expanded(
                child: Text(
                  g['name'],
                  style: Theme.of(ctx).textTheme.titleMedium,
                ),
              ),
              const SizedBox(width: 10),
              stackedTargets(g),
            ],
          ),
          subtitle: g['needsDaily'] == true
              ? TextButton(
                  onPressed: () => run(() => editLimit(g)),
                  child: const Text('Choose daily minutes to resume'),
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const SizedBox(height: 12),
                    LinearProgressIndicator(
                      value:
                          (number(g['used']) /
                                  math.max(1, number(g['daily']) * 60000))
                              .clamp(0.0, 1.0),
                      color: _limitColor(g),
                      backgroundColor: _limitColor(g).withValues(alpha: .15),
                      minHeight: 8,
                      borderRadius: BorderRadius.circular(8),
                    ),
                    const SizedBox(height: 9),
                    Wrap(
                      spacing: 14,
                      runSpacing: 4,
                      children: [
                        Text(
                          '${(number(g['used']) / 60000).floor()} of ${g['daily']} min used',
                        ),
                        Text(
                          '${(number(g['budgetLeft'] ?? g['remaining']) / 60000).ceil()} min left',
                          style: TextStyle(
                            color: _limitColor(g),
                            fontWeight: FontWeight.bold,
                          ),
                        ),
                      ],
                    ),
                    if ((g['blocked'] ?? '') != '' &&
                        g['blocked'] != 'Held by another device')
                      Text(g['blocked'], style: muted),
                  ],
                ),
          children: [
            Text(_limitDescription(g)),
            if (g['once'] == true)
              TextButton.icon(
                icon: const Icon(Icons.today),
                label: Text(
                  'One day only · ${g["activeDay"] ?? "not active"} · Start today',
                ),
                onPressed: () => run(() async {
                  final date = _healthDate(
                    tz.TZDateTime.now(tz.getLocation(g['zone'])),
                  );
                  await saveLimits([
                    for (final item in limitGroups)
                      if (item['id'] == g['id'])
                        {...g, 'activeDay': date}
                      else
                        item,
                  ]);
                }),
              ),
            if (g['resumes'] != null)
              Text(
                'Available again ${DateFormat('EEE d MMM · HH:mm').format(_dyDate(g['resumes']))} local time',
              ),
            limitHistory(g),
            Text('Resets at midnight · ${g['zone']}', style: muted),
            for (final app in g['targets'])
              ListTile(
                leading: limitGlyph(app, g),
                title: Text(mappedNames?[app] ?? app),
                subtitle: Text(
                  app.startsWith('site:')
                      ? 'Requires a paired browser'
                      : mappedNames?.containsKey(app) == true
                      ? 'Available on this device'
                      : app.startsWith('PC · ')
                      ? (windowsClient
                            ? 'Open this app with PC usage enabled to map it'
                            : 'Windows app')
                      : (windowsClient
                            ? 'Android app'
                            : 'Unavailable here. Check installation and permissions.'),
                ),
                trailing: Text(
                  '${(number(g['breakdown']?[app]) / 60000).floor()} min',
                ),
              ),
            for (final e in (g['breakdown'] as Map? ?? {}).entries.where(
              (e) => '${e.key}'.startsWith('device:'),
            ))
              Text(
                'Device ${e.key.toString().substring(7).characters.take(6)} · ${(number(e.value) / 60000).floor()} min',
              ),
            Text(
              '${g['breakdown']?['attempt'] ?? 0} attempts · ${g['breakdown']?['emergency'] ?? 0} emergency extensions',
            ),
            Wrap(
              spacing: 8,
              children: [
                TextButton(
                  onPressed: () => run(() => editLimit(g)),
                  child: const Text('Edit'),
                ),
                TextButton(
                  onPressed: () => previewLimit(g),
                  child: const Text('Test restriction'),
                ),
                if (limitGroups.length > 1)
                  PopupMenuButton<String>(
                    tooltip: 'Merge groups',
                    onSelected: (id) => run(() async {
                      final other = limitGroups.firstWhere(
                        (v) => v['id'] == id,
                      );
                      if (!await confirm(
                        context,
                        'Merge with ${other["name"]}?',
                        'Keep ${g["daily"]} min/day. Up to ${((number(g["used"]) + number(other["used"])) / 60000).ceil()} min used before removing overlaps.',
                        proceed: 'Merge',
                      )) {
                        return;
                      }
                      await saveLimits([
                        for (final v in limitGroups)
                          if (v['id'] != id)
                            if (v['id'] == g['id'])
                              {
                                ...g,
                                'targets': [
                                  ...g['targets'],
                                  ...other['targets'],
                                ],
                              }
                            else
                              v,
                      ]);
                    }),
                    itemBuilder: (_) => [
                      for (final v in limitGroups)
                        if (v['id'] != g['id'])
                          PopupMenuItem(
                            value: v['id'] as String,
                            child: Text('Merge ${v['name']}'),
                          ),
                    ],
                  ),
              ],
            ),
          ],
        ),
      ),
    if (nativeSupports(NativeService.appUsage) && limitGroups.isNotEmpty)
      SwitchListTile(
        title: const Text('Restore limits after restart'),
        subtitle: const Text(
          'Android may require you to unlock and reopen LifeOS first.',
        ),
        value: restartLimits,
        onChanged: (v) => run(() async {
          await LedgerApi.storage.write(
            key: 'daily.limit-boot/$owner',
            value: v ? 'yes' : 'no',
          );
          if (!active) {
            return;
          }
          restartLimits = v;
          if (activeHere == true) {
            await activateLimits();
          }
          draw();
        }),
      ),
    if (limitSnapshot?['devices'] is Map)
      this.tile(
        ExpansionTile(
          title: const Text('Device coverage'),
          subtitle: const Text(
            'Last reported setup · permission changes may take time to appear',
          ),
          children: [
            for (final e in (limitSnapshot!['devices'] as Map).entries)
              ListTile(
                leading: Icon(switch (e.value['kind']) {
                  'android' => Icons.phone_android,
                  'windows' => Icons.desktop_windows,
                  _ => Icons.language,
                }),
                title: Text(
                  '${titleCase(e.value["kind"])} · ${e.key.toString().characters.take(6)}',
                ),
                subtitle: Text(
                  '${e.value["enabled"] != true
                      ? "Stopped"
                      : number(e.value["mapped"]) < number(e.value["expected"])
                      ? "Needs setup"
                      : now - number(e.value["seen"]) > 300000
                      ? "Last known setup"
                      : "Enabled"} · ${e.value["mapped"] ?? 0}/${e.value["expected"] ?? 0} mapped · ${DateFormat.MMMd().add_Hm().format(_dyDate(e.value["seen"]))}',
                ),
              ),
            const Text(
              'Missing a device? Enable limits in Daily on that device or pair its browser with Limits access.',
            ),
          ],
        ),
      ),
  ];
  Future<void> previewLimit(Json g) async {
    await showDialog<void>(
      context: context,
      useSafeArea: false,
      builder: (ctx) => _LimitTrial(g, api),
    );
  }

  Future<void> editLimit(Json? old, {String seed = ''}) async {
    final apps = await limitApps();
    if (!active) {
      return;
    }
    final g = old == null
        ? makeGroup(seed, seed.isEmpty ? [] : [seed], 30)
        : _limitRule(old);
    final targets = (g['targets'] as List).cast<String>().toSet();
    final ranges = rows(g['ranges']).toList();
    final rotate = (g['rotation'] as List? ?? []).cast<String>().toList();
    final taken = {
      for (final other in limitGroups)
        if (other['id'] != g['id']) ...(other['targets'] as List),
    };
    final suggestions = {
      for (final tag in {
        'Social': 'instagram|tiktok|snapchat|reddit|twitter|facebook',
        'Video': 'youtube|netflix|disney|twitch',
        'Games': 'steam|epic games|games|xbox',
      }.entries)
        tag.key: apps.entries
            .where(
              (e) =>
                  !taken.contains(e.key) &&
                  RegExp(tag.value, caseSensitive: false).hasMatch(e.value),
            )
            .map((v) => v.key)
            .toList(),
    };
    var search = '', site = '', problem = '';
    final form = GlobalKey<FormState>();
    if (!mounted || !active) {
      return;
    }
    final result = await showModalBottomSheet<String>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) {
          Widget field(String k, String label, {int? max, int min = 0}) =>
              TextFormField(
                initialValue: k == 'daily' && g[k] == 0 ? '' : '${g[k] ?? ''}',
                decoration: InputDecoration(labelText: label),
                keyboardType: max == null
                    ? TextInputType.text
                    : TextInputType.number,
                validator: (v) {
                  if (k == 'name' && v!.trim().isEmpty) {
                    return 'Name the group';
                  }
                  if (k == 'message' &&
                      g['intervention'] == 'Commitment' &&
                      (v ?? '').trim().runes.length > 96) {
                    return 'Use up to 96 characters';
                  }
                  if (k == 'daily' && (v ?? '').trim().isEmpty) {
                    return 'Set a daily allowance';
                  }
                  if (max != null && v != '') {
                    final n = int.tryParse(v!);
                    if (n == null || n < min || n > max) {
                      return '$min–$max';
                    }
                  }
                  return null;
                },
                onChanged: (v) =>
                    update(() => g[k] = max == null ? v : int.tryParse(v) ?? 0),
              );
          void add(String target) => update(() {
            if (taken.contains(target)) {
              problem = 'This target is already in another group.';
            } else {
              targets.add(target);
              problem = '';
            }
          });
          return FractionallySizedBox(
            heightFactor: .93,
            child: Form(
              key: form,
              child: ListView(
                padding: EdgeInsets.fromLTRB(
                  18,
                  12,
                  18,
                  30 + MediaQuery.viewInsetsOf(ctx).bottom,
                ),
                children: [
                  Text(
                    old == null ? 'New limit group' : 'Edit limit group',
                    style: heading,
                  ),
                  const SizedBox(height: 16),
                  field('name', 'Name'),
                  Wrap(
                    children: [
                      for (final e in _groupGlyphs.entries)
                        IconButton(
                          tooltip: e.key,
                          icon: Icon(e.value),
                          isSelected:
                              (g['icon'] ?? limitSuggestedIcon(g['name'])) ==
                              e.key,
                          selectedIcon: Icon(e.value, color: _limitColor(g)),
                          onPressed: () => update(() => g['icon'] = e.key),
                        ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  field(
                    'daily',
                    'Minutes per day for the whole group',
                    max: 1440,
                    min: 1,
                  ),
                  const SizedBox(height: 8),
                  Text('Resets at midnight · ${g['zone']}', style: muted),

                  SwitchListTile(
                    title: const Text('Today only'),
                    subtitle: const Text('Turn off to repeat every day'),
                    value: g['once'] == true,
                    onChanged: (v) => update(() {
                      g['once'] = v;
                      if (v) {
                        g['activeDay'] = _healthDate(
                          tz.TZDateTime.now(tz.getLocation(g['zone'])),
                        );
                      } else {
                        g.remove('activeDay');
                      }
                    }),
                  ),
                  if (windowsClient && g['notifyOnly'] == true)
                    SwitchListTile(
                      title: const Text('Windows reminders only'),
                      subtitle: const Text('Turn off to use a pause screen'),
                      value: true,
                      onChanged: (v) => update(() => g['notifyOnly'] = v),
                    ),
                  Wrap(
                    spacing: 6,
                    children: [
                      for (final color in _limitPalette)
                        IconButton(
                          tooltip: color,
                          onPressed: () => update(() => g['color'] = color),
                          icon: Icon(
                            g['color'] == color
                                ? Icons.check_circle
                                : Icons.circle,
                            color: _limitColor({'color': color}),
                          ),
                        ),
                    ],
                  ),
                  Wrap(
                    children: [
                      for (final item in suggestions.entries)
                        if (item.value.isNotEmpty)
                          ActionChip(
                            label: Text(
                              'Add ${item.key} · ${item.value.length}',
                            ),
                            onPressed: () =>
                                update(() => targets.addAll(item.value)),
                          ),
                    ],
                  ),
                  DragTarget<String>(
                    onAcceptWithDetails: (d) => add(d.data),
                    builder: (_, _, _) => Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: _limitColor(g).withValues(alpha: .1),
                        borderRadius: BorderRadius.circular(14),
                      ),
                      child: Wrap(
                        spacing: 5,
                        children: [
                          if (targets.isEmpty)
                            const Text('Select apps or drop them here'),
                          for (final k in targets)
                            InputChip(
                              label: Text(apps[k] ?? k),
                              onDeleted: () => update(() => targets.remove(k)),
                            ),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    decoration: const InputDecoration(labelText: 'Search apps'),
                    onChanged: (v) => update(() => search = v.toLowerCase()),
                  ),
                  SizedBox(
                    height: 180,
                    child: ListView(
                      children: [
                        for (final e in apps.entries.where(
                          (e) => '${e.value} ${e.key}'.toLowerCase().contains(
                            search,
                          ),
                        ))
                          CheckboxListTile(
                            value: targets.contains(e.key),
                            title: Text(e.value),
                            secondary: windowsClient
                                ? Draggable<String>(
                                    data: e.key,
                                    feedback: Material(child: Text(e.value)),
                                    child: const Icon(Icons.drag_indicator),
                                  )
                                : null,
                            onChanged: (v) => v == true
                                ? add(e.key)
                                : update(() => targets.remove(e.key)),
                          ),
                      ],
                    ),
                  ),
                  TextField(
                    decoration: InputDecoration(
                      labelText: 'Website domain',
                      hintText: 'example.com',
                      suffixIcon: IconButton(
                        icon: const Icon(Icons.add),
                        onPressed: () {
                          final domain =
                              Uri.tryParse(
                                site.contains('://') ? site : 'https://$site',
                              )?.host.toLowerCase() ??
                              '';
                          if (domain.contains('.')) {
                            add('site:$domain');
                          }
                        },
                      ),
                    ),
                    onChanged: (v) => site = v.trim(),
                  ),
                  const SizedBox(height: 18),
                  const Text('On opening an app'),
                  const SizedBox(height: 6),
                  Wrap(
                    spacing: 6,
                    children: [
                      for (final s in [
                        'Pause',
                        'Breathe',
                        'Arithmetic',
                        'Intention',
                        'Memory',
                        'Commitment',
                        'Academy',
                        'Strict',
                      ])
                        ChoiceChip(
                          label: Text(s),
                          selected: g['intervention'] == s,
                          onSelected: (_) =>
                              update(() => g['intervention'] = s),
                        ),
                    ],
                  ),
                  const SizedBox(height: 14),
                  ExpansionTile(
                    title: const Text('Advanced options'),
                    children: [
                      for (final e in const {
                        'opens': 'Opens per day',
                        'session': 'Session minutes',
                        'cooldown': 'Cooldown minutes',
                        'delay': 'Entry delay in seconds',
                        'hold': 'Minutes to wait before relaxing this rule',
                      }.entries)
                        field(
                          e.key,
                          e.value,
                          max:
                              const {'delay': 120, 'opens': 1000}[e.key] ??
                              1440,
                          min: 0,
                        ),
                      field('zone', 'Shared time zone'),
                      field(
                        'message',
                        g['intervention'] == 'Commitment'
                            ? 'Commitment to type'
                            : 'Personal reminder',
                      ),
                      if (g['intervention'] == 'Commitment')
                        const Text(
                          'Leave blank to use “I will stop on time”. Type the phrase to continue. The typed answer stays on this device.',
                        ),
                      SwitchListTile(
                        value: g['progressive'] == true,
                        title: const Text(
                          'Progressive wait · entry delay is the cap',
                        ),
                        onChanged: (v) => update(() => g['progressive'] = v),
                      ),
                      SwitchListTile(
                        value: g['focus'] == true,
                        title: const Text('Block during focus'),
                        onChanged: (v) => update(() => g['focus'] = v),
                      ),
                      if (g['intervention'] != 'Strict')
                        ExpansionTile(
                          title: const Text('Rotate choices after each open'),
                          children: [
                            const Text(
                              'Each daily reset returns to the first choice. Clear all to use a fixed prompt.',
                            ),
                            Wrap(
                              children: [
                                for (final label in [
                                  'Pause',
                                  'Arithmetic',
                                  'Breathe',
                                  'Intention',
                                  'Memory',
                                  'Commitment',
                                  'Academy',
                                ])
                                  FilterChip(
                                    label: Text(label),
                                    selected: rotate.contains(label),
                                    onSelected: (v) => update(() {
                                      if (v) {
                                        rotate.add(label);
                                      } else {
                                        rotate.remove(label);
                                      }
                                    }),
                                  ),
                              ],
                            ),
                          ],
                        ),
                      if (g['intervention'] == 'Academy' ||
                          rotate.contains('Academy'))
                        const Text(
                          'Review your own due card on the pause screen. If none is available or Academy is locked, the usual pause applies.',
                        ),
                      if (number(g['hold']) > 0)
                        Text(
                          'Schedule and allowance relaxations wait ${g['hold']} min. Cancel a pending edit from Limits.',
                        ),
                      if (g['progressive'] == true)
                        const Text(
                          '3, 5, 8, 12, 20, 30 seconds, up to your cap. Resets with the daily allowance.',
                        ),
                      _LimitWeek(ranges: ranges, changed: () => update(() {})),
                      for (final r in ranges)
                        ListTile(
                          title: Text(
                            '${r['rule']} · ${_minuteLabel(r['from'])}–${_minuteLabel(r['to'])}',
                          ),
                          subtitle: Text('Days ${r['days']}'),
                          trailing: IconButton(
                            icon: const Icon(Icons.delete_outline),
                            onPressed: () => update(() => ranges.remove(r)),
                          ),
                        ),
                      TextButton(
                        onPressed: () async {
                          final range = await _limitRangePicker(ctx);
                          if (range != null && ctx.mounted) {
                            update(() => ranges.add(range));
                          }
                        },
                        child: const Text('Add time range'),
                      ),
                    ],
                  ),
                  Text(_limitDescription(g)),
                  if (problem != '')
                    Text(problem, style: TextStyle(color: coral)),
                  FilledButton(
                    onPressed: () {
                      if (!form.currentState!.validate()) {
                        return;
                      }
                      if (targets.isEmpty) {
                        update(() => problem = 'Select at least one target');
                        return;
                      }
                      Navigator.pop(ctx, 'save');
                    },
                    child: const Text('Save group'),
                  ),
                  if (old != null)
                    TextButton(
                      onPressed: () => Navigator.pop(ctx, 'remove'),
                      child: const Text('Remove group'),
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
    if (!mounted || result == null || !active) {
      return;
    }
    if (result == 'remove' &&
        !await confirm(
          context,
          'Remove this group?',
          'Its targets will no longer be restricted.',
          proceed: 'Remove',
        )) {
      return;
    }
    await saveLimits([
      for (final v in limitGroups)
        if (v['id'] != g['id']) v,
      if (result == 'save')
        {
          ...g,
          'rotation': g['intervention'] == 'Strict' ? [] : rotate,
          'targets': targets.toList(),
          'ranges': ranges,
        },
    ]);
  }
}

Future<Json?> _limitRangePicker(BuildContext context) async {
  final days = {1, 2, 3, 4, 5, 6, 7};
  final minutes = [1380, 480];
  var rule = 'Blocked';
  return showDialog<Json>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, update) => AlertDialog(
        title: const Text('Weekly schedule'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Wrap(
                children: [
                  for (final s in ['Allowed', 'Restricted', 'Blocked'])
                    ChoiceChip(
                      label: Text(s),
                      selected: s == rule,
                      onSelected: (_) => update(() => rule = s),
                    ),
                ],
              ),
              Wrap(
                children: [
                  for (int i = 1; i <= 7; i++)
                    FilterChip(
                      label: Text(
                        ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][i -
                            1],
                      ),
                      selected: days.contains(i),
                      onSelected: (v) => update(() {
                        if (v) {
                          days.add(i);
                        } else {
                          days.remove(i);
                        }
                      }),
                    ),
                ],
              ),
              for (int i = 0; i < 2; i++)
                ListTile(
                  title: Text(
                    '${i == 0 ? 'From' : 'To'} · ${_minuteLabel(minutes[i])}',
                  ),
                  onTap: () async {
                    final time = await showTimePicker(
                      context: ctx,
                      initialTime: TimeOfDay(
                        hour: minutes[i] ~/ 60,
                        minute: minutes[i] % 60,
                      ),
                    );
                    if (time != null && ctx.mounted) {
                      update(() => minutes[i] = time.hour * 60 + time.minute);
                    }
                  },
                ),
              const Text(
                'Equal times mean all day. Overnight ranges belong to the starting day. Blocked wins overlaps.',
              ),
            ],
          ),
        ),
        actions: [
          FilledButton(
            onPressed: days.isEmpty
                ? null
                : () => Navigator.pop(ctx, {
                    'days': days.toList(),
                    'from': minutes[0],
                    'to': minutes[1],
                    'rule': rule,
                  }),
            child: const Text('Add range'),
          ),
        ],
      ),
    ),
  );
}

String limitCommitment(Json group) {
  final message = (group['message'] ?? '').toString().trim();
  return message.isEmpty ? 'I will stop on time' : message;
}

class _LimitTrial extends StatefulWidget {
  const _LimitTrial(this.group, this.api);
  final LedgerApi api;
  final Json group;
  @override
  State<_LimitTrial> createState() => _LimitTrialState();
}

class _LimitTrialState extends State<_LimitTrial> {
  Json? preview;
  bool revealed = false;

  Future<void> _previewCard() async {
    final api = widget.api;
    final token = api.token;
    try {
      final access = await api.post('v1/learning/access', {});
      if (!mounted || token != api.token || access['locked'] != false ||
          access['pinEnabled'] != false || access['allowed'] == false) {
        return;
      }
      final card = await api.post('v1/learning/academy', {'action':'dailyCard'});
      if (mounted && token == api.token && card['front'] is String && card['back'] is String) {
        setState(() => preview = card);
      }
    } catch (_) {
      // Unavailable or locked decks leave the timer intact.
    }
  }

  final elapsed = Stopwatch()..start();
  final puzzle = dailySum(math.Random());
  final sequence = [1, 2, 3]..shuffle();
  int at = 0;
  String feedback = '';
  late final Json g = widget.group;
  late final String kind = g['intervention'] ?? 'Pause';
  late bool solved = ![
    'Intention',
    'Memory',
    'Commitment',
    'Arithmetic',
  ].contains(kind);
  Timer? ticker;
  @override
  void initState() {
    super.initState();
    if (kind == 'Academy') unawaited(_previewCard());
    ticker = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted) {
        setState(() {});
      }
    });
  }

  @override
  void dispose() {
    ticker?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final delay = kind == 'Arithmetic' ? 0 : number(g['delay']).toInt();
    final left = math.max(0, delay - elapsed.elapsed.inSeconds);
    final strict = kind == 'Strict';
    final cap = number(g['session']).toInt();
    final maxMinutes = math.min(
      cap > 0 ? cap : 1440,
      math.max(1, number(g['daily']).toInt()),
    );
    return Dialog.fullscreen(
      backgroundColor: Colors.black,
      child: Theme(
        data: ThemeData.dark(useMaterial3: true),
        child: Stack(
          fit: StackFit.expand,
          children: [
            for (final pair in const [
              (Alignment.topLeft, Color(0x6338a193)),
              (Alignment.bottomRight, Color(0x666c43c2)),
              (Alignment.bottomLeft, Color(0x441e53ac)),
            ])
              DecoratedBox(
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: pair.$1,
                    radius: .7,
                    colors: [pair.$2, Colors.transparent],
                  ),
                ),
              ),
            SafeArea(
              child: Center(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.all(28),
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 380),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Text(
                          'LifeOS  ·  Preview',
                          style: TextStyle(color: Color(0xff8fe8d8)),
                        ),
                        const SizedBox(height: 36),
                        const Text(
                          'Relax.',
                          style: TextStyle(
                            fontWeight: FontWeight.bold,
                            fontSize: 40,
                          ),
                        ),
                        const Text(
                          'Do you really want to be here?',
                          style: TextStyle(fontSize: 21),
                          textAlign: TextAlign.center,
                        ),
                        const SizedBox(height: 12),
                        Text(
                          "${g['name']}  ·  ${g['daily']} min per day",
                          style: TextStyle(color: _limitColor(g)),
                        ),
                        const SizedBox(height: 24),
                        if (strict)
                          const Text('Strict restriction · no normal access')
                        else ...[
                          if (kind == 'Breathe')
                            Text(
                              elapsed.elapsed.inSeconds % 8 < 4
                                  ? 'Breathe in gently'
                                  : 'Breathe out slowly',
                            ),
                          if (kind == 'Academy' && preview != null && elapsed.elapsed.inMinutes < 2) ...[
                            Text(preview![revealed ? 'back' : 'front'], textAlign: TextAlign.center,
                              style: const TextStyle(fontSize: 19, fontWeight: FontWeight.w600)),
                            if (!revealed)
                              TextButton(onPressed: () => setState(() => revealed = true), child: const Text('Reveal answer'))
                            else
                              const Text('Preview only · no grade saved'),
                          ],
                          if (!solved && kind == 'Commitment')
                            TextField(
                              enableSuggestions: false,
                              autocorrect: false,
                              decoration: InputDecoration(
                                labelText: 'Type the commitment',
                                helperText: limitCommitment(g),
                                helperMaxLines: 6,
                              ),
                              onChanged: (v) => setState(() {
                                solved = v.trim() == limitCommitment(g);
                                if (solved) {
                                  feedback = 'Phrase matched';
                                }
                              }),
                            ),
                          if (kind == 'Arithmetic') ...[
                            Text(
                              puzzle.prompt,
                              style: const TextStyle(
                                fontSize: 26,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            const SizedBox(height: 14),
                            SizedBox(
                              width: 190,
                              child: TextField(
                                keyboardType: TextInputType.number,
                                textAlign: TextAlign.center,
                                decoration: const InputDecoration(
                                  hintText: 'Answer',
                                  border: OutlineInputBorder(),
                                ),
                                onChanged: (v) => setState(
                                  () => solved =
                                      v.trim() == puzzle.answer.toString(),
                                ),
                              ),
                            ),
                          ],
                          if (!solved && kind == 'Intention') ...[
                            const Text('Choose why you are opening this app'),
                            Wrap(
                              children: [
                                for (final text in ['Reply', 'Learn', 'Rest'])
                                  TextButton(
                                    onPressed: () => setState(() {
                                      solved = true;
                                      feedback = 'Selected · $text';
                                    }),
                                    child: Text(text),
                                  ),
                              ],
                            ),
                          ],
                          if (!solved && kind == 'Memory') ...[
                            Text(
                              elapsed.elapsed.inSeconds < 3
                                  ? 'Remember ${sequence.join("  ")}'
                                  : 'Repeat the sequence',
                            ),
                            Wrap(
                              children: [
                                for (final n in [1, 2, 3])
                                  TextButton(
                                    onPressed: () => setState(() {
                                      at = sequence[at] == n ? at + 1 : 0;
                                      solved = at == 3;
                                      feedback = solved
                                          ? 'Correct'
                                          : at == 0
                                          ? 'Try again · ${sequence.join("  ")}'
                                          : '$at of 3';
                                    }),
                                    child: Text('$n'),
                                  ),
                              ],
                            ),
                          ],
                          if (feedback.isNotEmpty)
                            Text(feedback, semanticsLabel: feedback),
                          const SizedBox(height: 20),
                          FilledButton(
                            onPressed: solved && left == 0
                                ? () => Navigator.pop(context)
                                : null,
                            child: Text(
                              left > 0
                                  ? 'Continue in $left s'
                                  : 'Continue for $maxMinutes min',
                            ),
                          ),
                        ],
                        TextButton(
                          onPressed: () => Navigator.pop(context),
                          child: const Text('Leave preview'),
                        ),
                        const SizedBox(height: 32),
                        TextButton(
                          onPressed: () => Navigator.pop(context),
                          child: const Text(
                            'Emergency access · 2 min',
                            style: TextStyle(color: Colors.white60),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

// Paint whole hours, with the exact time editor below for smaller intervals.
// All three sources use the same precedence for overlapping restrictions.
String dailyRuleAt(List<Json> ranges, int day, int minute) {
  var current = '';
  for (final r in ranges) {
    final a = r['from'] as int, b = r['to'] as int;
    if (a < b && (minute < a || minute >= b) ||
        a > b && minute >= b && minute < a) {
      continue;
    }
    final weekday = a > b && minute < b ? (day == 1 ? 7 : day - 1) : day;
    if (!(r['days'] as List).contains(weekday)) {
      continue;
    }
    if (r['rule'] == 'Blocked') {
      return 'Blocked';
    }
    if (current == '' || r['rule'] == 'Restricted') {
      current = r['rule'];
    }
  }
  return current == '' ? 'Restricted' : current;
}

class _LimitWeek extends StatefulWidget {
  final List<Json> ranges;
  final VoidCallback changed;
  const _LimitWeek({required this.ranges, required this.changed});
  @override
  State<_LimitWeek> createState() => _LimitWeekState();
}

class _LimitWeekState extends State<_LimitWeek> {
  String brush = 'Blocked';
  int? copy;
  static const names = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  static const palette = {
    'Allowed': Color(0xff58b09b),
    'Restricted': Color(0xffc29d50),
    'Blocked': Color(0xffd56373),
  };
  void paint(int day, int hour) {
    final ranges = widget.ranges;
    final start = hour * 60;
    final end = (hour + 1) * 60 % 1440;
    ranges.removeWhere(
      (r) =>
          (r['days'] as List).length == 1 &&
          r['days'][0] == day &&
          r['from'] == start &&
          r['to'] == end,
    );
    if (brush != 'Erase' && ranges.length < 100) {
      ranges.add({
        'days': [day],
        'from': start,
        'to': end,
        'rule': brush,
      });
    }
    widget.changed();
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    title: const Text('Paint a weekly schedule'),
    children: [
      const Text(
        'Tap an hour to paint it. Tap a day to copy its ranges, then tap the destination. Overnight ranges start on the selected day.',
      ),
      Wrap(
        children: [
          for (final p in [...palette.keys, 'Erase'])
            ChoiceChip(
              label: Text(p),
              avatar: palette[p] == null
                  ? null
                  : CircleAvatar(backgroundColor: palette[p]),
              selected: brush == p,
              onSelected: (_) => setState(() => brush = p),
            ),
        ],
      ),
      Text(switch (brush) {
        'Allowed' => 'No gate or time charge.',
        'Restricted' => 'Uses the shared allowance.',
        'Blocked' => 'Emergency access only.',
        _ => 'Erase a single painted cell. Remove a larger range below.',
      }),
      const Text(
        'Overlaps show the strongest rule. Blocked takes priority over Restricted, then Allowed.',
      ),
      if (copy != null)
        Text('Copying ${names[copy! - 1]} · tap the same day to cancel'),
      SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Column(
          children: [
            for (int i = 1; i <= 7; i++)
              Row(
                children: [
                  TextButton(
                    onPressed: () {
                      if (copy != null && copy != i) {
                        for (final r in widget.ranges) {
                          final days = List<int>.from(r['days']);
                          if (days.contains(copy) && !days.contains(i)) {
                            r['days'] = [...days, i]..sort();
                          }
                        }
                        widget.changed();
                      }
                      setState(() => copy = copy == null ? i : null);
                    },
                    child: Text(names[i - 1]),
                  ),
                  for (int h = 0; h < 24; h++)
                    Builder(
                      builder: (ctx) {
                        final rule = dailyRuleAt(widget.ranges, i, h * 60);
                        return Tooltip(
                          message: '${names[i - 1]} $h:00 · $rule',
                          child: Padding(
                            padding: const EdgeInsets.all(1),
                            child: Material(
                              color: palette[rule],
                              borderRadius: BorderRadius.circular(4),
                              child: InkWell(
                                onTap: () => paint(i, h),
                                child: SizedBox(
                                  width: 38,
                                  height: 42,
                                  child: Center(
                                    child: Text(
                                      '$h',
                                      style: const TextStyle(
                                        color: Colors.black,
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          ),
                        );
                      },
                    ),
                ],
              ),
          ],
        ),
      ),
    ],
  );
}

// The overlay and device tickets never see course data. Review only in an
// unlocked LifeOS foreground session, with an ordinary pause as the fallback.
bool _reviewOpening = false;
Future<void> _dueCardPause(BuildContext context, LedgerApi api) async {
  if (_reviewOpening || api.token.isEmpty || api.obscured.value) {
    return;
  }
  _reviewOpening = true;
  final session = api.token;
  bool valid() =>
      context.mounted &&
      session == api.token &&
      !api.obscured.value &&
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  Future<bool> permitted() async {
    if (!valid() || api.offlineStart) {
      return false;
    }
    final g = await api.post('v1/learning/access', {});
    return valid() &&
        g['locked'] == false &&
        g['pinEnabled'] == false &&
        g['allowed'] != false &&
        (DateTime.tryParse(g['expiresAt'] ?? '')
                ?.isAfter(DateTime.now().add(const Duration(minutes: 2))) ??
            false);
  }

  void fallback() {
    if (valid()) {
      notice(
        context,
        'No accessible card available. You can use the usual pause.',
      );
    }
  }

  try {
    await WidgetsBinding.instance.endOfFrame;
    if (!await permitted()) {
      fallback();
      return;
    }
    final card = await api.post('v1/learning/academy', {'action': 'dailyCard'});
    if (!valid() ||
        card['course'] == null ||
        card['card'] == null ||
        card['front'] is! String ||
        card['back'] is! String ||
        !await permitted()) {
      fallback();
      return;
    }
    final event = requestKey();
    if (!context.mounted) {
      return;
    }
    final answer = await showDialog<String>(
      context: context,
      builder: (_) => _LimitReview(card, valid),
    );
    if (answer == null || !await permitted()) {
      return;
    }
    await api.post('v1/learning/review', {
      'id': card['course'],
      'version': card['version'],
      'event': event,
      'day': card['day'],
      'card': card['card'],
      'courseRevision': card['revision'],
      'grade': answer,
      'action': 'rate',
    });
    studyDropRevision.value++;
    if (context.mounted && valid()) {
      notice(context, 'Review saved in Academy.');
    }
  } catch (_) {
    if (context.mounted && valid()) {
      notice(
        context,
        'Could not confirm the review. The normal pause is available.',
      );
    }
  } finally {
    _reviewOpening = false;
  }
}

class _LimitReview extends StatefulWidget {
  const _LimitReview(this.card, this.valid);
  final Json card;
  final bool Function() valid;
  @override
  State<_LimitReview> createState() => _LimitReviewState();
}

class _LimitReviewState extends State<_LimitReview>
    with WidgetsBindingObserver {
  bool shown = false, expired = false;
  Timer? expiry, watch;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    expiry = Timer(const Duration(seconds: 90), close);
    watch = Timer.periodic(const Duration(milliseconds: 350), (_) {
      if (!widget.valid()) {
        close();
      }
    });
  }

  void close() {
    if (!mounted || expired) {
      return;
    }
    setState(() => expired = true);
    if (ModalRoute.of(context)?.isCurrent == true) {
      Navigator.pop(context);
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      close();
    }
  }

  @override
  void dispose() {
    expiry?.cancel();
    watch?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: const Text('Academy · Due review'),
    content: SingleChildScrollView(
      child: Text(
        expired || !widget.valid()
            ? 'Review closed.'
            : shown
            ? widget.card['back']
            : widget.card['front'],
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('Skip'),
      ),
      if (!expired && !shown)
        FilledButton(
          onPressed: () => setState(() => shown = true),
          child: const Text('Reveal answer'),
        ),
      if (!expired && shown)
        for (final g in ['Again', 'Hard', 'Good', 'Easy'])
          TextButton(
            onPressed: () => Navigator.pop(context, g),
            child: Text(g),
          ),
    ],
  );
}
