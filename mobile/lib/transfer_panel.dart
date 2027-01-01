part of 'main.dart';

extension _Finished on _PhoneHeaderState {
  void finished() {
    final all = api.transfers.all;
    if (current && api.transfers.needsRecovery) {
      final shell = context.findAncestorStateOfType<_SessionState>();
      if (shell != null && shell.pair._sessionOpen && !api.obscured.value) {
        unawaited(
          api.transfers
              .recover(
                (app) =>
                    current &&
                    shell.mounted &&
                    shell.pair._sessionOpen &&
                    !shell.pair._blocked(app) &&
                    !api.obscured.value,
                () {
                  if (current && shell.mounted) {
                    shell.redraw(() {});
                  }
                },
              )
              .catchError((_) {}),
        );
      }
    }
    final completed = all
        .where(
          (x) =>
              x['state'] == 'complete' &&
              watching.contains(x['job'] ?? x['id']),
        )
        .toList();
    watching = all
        .where(api.transfers.active)
        .map((x) => x['job'] ?? x['id'])
        .toSet();
    if (current &&
        completed.isNotEmpty &&
        !api.transfers.open &&
        completed.first['label'] != 'Subtitle') {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (current) {
          notice(context, "${completed.first['app']} · Transfer complete");
        }
      });
    }
  }
}

class _TransferIcon extends StatelessWidget {
  const _TransferIcon(this.api);
  final LedgerApi api;
  @override
  Widget build(BuildContext context) {
    final center = api.transfers;
    return ValueListenableBuilder<int>(
      valueListenable: center,
      builder: (context, _, _) {
        final list = [
          ...center.all.where(center.active),
          if (windowsClient &&
              center.release['versionCode'] != null &&
              center.active(center.release))
            center.release,
        ];
        return IconButton(
          tooltip: 'Activity & transfers',
          icon: Badge.count(
            count: list.length,
            maxCount: 99,
            padding: const EdgeInsets.symmetric(horizontal: 5),
            largeSize: 19,
            textStyle: const TextStyle(
              fontWeight: FontWeight.w700,
              fontSize: 11,
              height: 1.0,
            ),
            isLabelVisible: list.isNotEmpty,
            child: Stack(
              alignment: Alignment.center,
              children: [
                if (list.isNotEmpty)
                  SizedBox.square(
                    dimension: 28,
                    child: CircularProgressIndicator(
                      strokeWidth: 1.5,
                      value:
                          list.fold<double>(
                            0,
                            (sum, j) => sum + number(j['progress']),
                          ) /
                          list.length,
                    ),
                  ),
                const Icon(Icons.swap_vert_rounded),
              ],
            ),
          ),
          onPressed: () => _showTransfers(context, api, _header(context)),
        );
      },
    );
  }
}

Future<void> showLifeActivity(BuildContext context, LedgerApi api) =>
    _showTransfers(context, api, _header(context));

Future<void> _showTransfers(
  BuildContext context,
  LedgerApi api,
  _PhoneHeaderState? header,
) async {
  final center = api.transfers;
  center.open = true;
  unawaited(center.poll());
  final app = await showAppSheet<String>(
    context: context,
    paneWidth: 1320,
    builder: (_) => _TransferPanel(api, header),
  );
  center.open = false;
  if (!context.mounted || api.token.isEmpty || app == null) {
    return;
  }
  if (app == 'retryUpdate') {
    await header?.refresh(force: true);
    return;
  }
  if (app == 'update') {
    await header?.install();
    return;
  }
  api.launchApp?.call(app);
}

class _TransferPanel extends StatefulWidget {
  const _TransferPanel(this.api, this.header);
  final LedgerApi api;
  final _PhoneHeaderState? header;
  @override
  State<_TransferPanel> createState() => _TransferPanelState();
}

class _TransferPanelState extends State<_TransferPanel> {
  TransferQueue get q => widget.api.transfers;
  List<Json> tasks = [];
  bool toggling = false;
  @override
  void initState() {
    super.initState();
    refreshActivities();
  }

  Future<void> refreshActivities() async {
    final a = widget.api;
    final rev = a.accessRevision;
    try {
      final data = await a.post('v1/handoff', {'op': 'activity'});
      if (mounted && a.accessRevision == rev) {
        setState(() => tasks = rows(data['items']));
      }
    } catch (_) {
      if (mounted) {
        setState(() => tasks = []);
      }
    }
  }

  Future<void> toggleFocus(Json t) async {
    if (toggling) {
      return;
    }
    final a = widget.api;
    toggling = true;
    try {
      final data = await a.post('v1/mind/timer', {
        'version': t['version'],
        'command': number(t['pausedAt']) == 0 ? 'pause' : 'resume',
      });
      if (a.focusStrip.value == t) {
        a.focusUpdate(data);
      }
    } catch (_) {
      if (mounted) {
        setState(() => error = 'Open Daily to check the timer.');
      }
    } finally {
      toggling = false;
    }
  }

  Widget activities() {
    final a = widget.api;
    return ListenableBuilder(
      listenable: Listenable.merge([
        a.musicStrip,
        a.cinemaStrip,
        a.audioStrip,
        a.focusStrip,
        a.obscured,
      ]),
      builder: (context, _) {
        if (a.obscured.value) {
          return const SizedBox.shrink();
        }
        final t = a.focusStrip.value;
        final active = <Widget>[
          for (final (app, label, icon, s) in [
            ('music', 'Music', Icons.graphic_eq, a.musicStrip.value),
            ('cinema', 'Cinema', Icons.theaters_outlined, a.cinemaStrip.value),
            ('narration', 'Narration', Icons.headphones, a.audioStrip.value),
          ])
            if (s != null)
              ListTile(
                leading: Icon(icon),
                title: Text(label),
                subtitle: Text(
                  s.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                onTap: () =>
                    Navigator.pop(context, app == 'narration' ? null : app),
                trailing: IconButton(
                  tooltip: s.playing ? 'Pause' : 'Resume',
                  onPressed: s.toggle,
                  icon: Icon(s.playing ? Icons.pause : Icons.play_arrow),
                ),
              ),
          if (t != null)
            ListTile(
              leading: const Icon(Icons.timer_outlined),
              title: Text("Daily · ${t['phase']}"),
              subtitle: Text(number(t['pausedAt']) == 0 ? 'Running' : 'Paused'),
              onTap: () => Navigator.pop(context, 'daily/focus'),
              trailing: IconButton(
                tooltip: number(t['pausedAt']) == 0
                    ? 'Pause timer'
                    : 'Resume timer',
                icon: Icon(
                  number(t['pausedAt']) == 0 ? Icons.pause : Icons.play_arrow,
                ),
                onPressed: () => toggleFocus(t),
              ),
            ),
          for (final x in tasks)
            if (x['app'] != 'narration' || a.audioStrip.value == null)
              ListTile(
                leading: Icon(switch (x['app']) {
                  'shield' => Icons.shield_outlined,
                  'hobbies' => Icons.extension_outlined,
                  'learning' => Icons.school_outlined,
                  _ => Icons.menu_book,
                }),
                title: Text(
                  "${x['title']}${x['count'] == null ? '' : ' · ${x['count']}'}",
                ),
                trailing: const Icon(Icons.chevron_right),
                onTap: () {
                  final String app = x['app'];
                  if (x['id'] != null) {
                    a.libraryJump = {
                      'app': app,
                      'id': x['id'],
                      'title': '',
                      'kind': x['data']?['kind'] ?? '',
                      'archive': x['data']?['archive'],
                      'position': x['data']?['cursor'],
                    };
                  }
                  Navigator.pop(context, app);
                },
              ),
        ];
        return active.isEmpty
            ? const SizedBox.shrink()
            : Card(
                margin: const EdgeInsets.symmetric(vertical: 12),
                child: Column(mainAxisSize: MainAxisSize.min, children: active),
              );
      },
    );
  }

  bool full = false;
  String filter = 'All', error = '';
  String size(dynamic v) => _fileSize(number(v).toInt());
  Future<void> act(Json x, String op) async {
    if (op == 'cancel' &&
        !await confirm(
          context,
          'Cancel transfer?',
          x['kind'] == 'torrent'
              ? 'This also deletes the staged files.'
              : 'Stop unfinished work? Finished device copies stay available.',
        )) {
      return;
    }
    if (!mounted) {
      return;
    }
    if (x['dormant'] == true && (op == 'pause' || op == 'resume')) {
      await q.setDormantPaused(x['app'], op == 'pause');
      if (mounted && op == 'resume') {
        Navigator.pop(context, x['app']);
      }
      return;
    }
    final job = x['job'];
    if (job is DeviceTransfer) {
      job.action(op);
      return;
    }
    try {
      await widget.api.post('v1/transfers', {
        'action': op,
        'app': x['app'],
        'kind': x['kind'],
        'id': x['id'],
        'confirm': op == 'cancel',
      });
      await q.poll();
      if (mounted) {
        setState(() => error = '');
      }
    } catch (_) {
      if (mounted) {
        setState(() => error = 'Check app access and try again.');
      }
    }
  }

  Widget row(Json x) {
    final flow = x['flow'] ?? 'import';
    final device = flow == 'download' || flow == 'export';
    final icon = Icon(
      device
          ? (windowsClient
                ? Icons.desktop_windows_rounded
                : Icons.phone_android_rounded)
          : Icons.cloud_outlined,
      color: mint,
      semanticLabel: device
          ? 'Destination · This device'
          : 'Destination · Cloud',
    );
    final direction = switch (flow) {
      'download' => 'Cloud → This device',
      'export' => 'Export → This device',
      'upload' => 'Device → Cloud',
      _ => 'Source → Cloud',
    };
    final p = number(x['progress']).clamp(0.0, 1.0);
    final total = number(x['total']),
        rate = number(x['rate']),
        received = number(x['bytes']);
    final parts = x['parts'] as List? ?? [];
    final commands = x['actions'] as List? ?? [];
    final samples = x['samples'] as List<int>? ?? const <int>[];
    final high = samples.fold<int>(1, math.max);
    final eta = samples.length >= 3 && rate > 0
        ? ((total - received) / rate).ceil()
        : 0;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: icon,
          title: Text(x['label']),
          subtitle: Text("${x['app']} · $direction"),
          onTap: x['app'] == 'update' && windowsClient && q.active(x)
              ? null
              : () => Navigator.pop(
                  context,
                  x['app'] == 'update' &&
                          windowsClient &&
                          x['state'] == 'failed'
                      ? 'retryUpdate'
                      : x['app'],
                ),
          trailing: x['app'] == 'update' && windowsClient
              ? q.active(x)
                    ? null
                    : TextButton(
                        onPressed: () => Navigator.pop(
                          context,
                          x['state'] == 'failed' ? 'retryUpdate' : 'update',
                        ),
                        child: Text(
                          x['state'] == 'failed' ? 'Retry' : 'Install',
                        ),
                      )
              : commands.isEmpty
              ? const Icon(Icons.chevron_right)
              : PopupMenuButton<String>(
                  onSelected: (op) => act(x, op),
                  itemBuilder: (_) => [
                    for (final op in commands)
                      PopupMenuItem(
                        value: op,
                        child: Text(op == 'first' ? 'Move to front' : op),
                      ),
                  ],
                ),
        ),
        if (q.active(x))
          LinearProgressIndicator(
            value: p == 0 && total == 0 ? null : p,
            color: mint,
          ),
        Text(
          [
            x['waitingFor'] ?? x['state'],
            if (p > 0) '${(100 * p).round()}%',
            if (total > 0) '${size(received)} / ${size(total)}',
            if (rate > 0) '${size(rate)}/s',
            if (eta > 0) eta < 60 ? '${eta}s' : '${(eta / 60).ceil()} min',
          ].join(' · '),
          style: muted,
        ),
        if (samples.length >= 3 && q.active(x))
          Semantics(
            label: 'Recent transfer speed',
            child: SizedBox(
              height: 22,
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  for (final sample in samples)
                    Flexible(
                      child: Container(
                        height: 2 + 18 * sample / high,
                        width: 5,
                        margin: const EdgeInsets.only(right: 2),
                        decoration: BoxDecoration(
                          color: mint,
                          borderRadius: BorderRadius.circular(2),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        if (parts.length > 1)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: Text(
              '${parts.where((v) => v == 1).length} of ${parts.length} items',
            ),
            children: [
              for (int i = 0; i < parts.length; i++)
                ListTile(
                  leading: icon,
                  title: Text('Item ${i + 1}'),
                  trailing: Text('${(number(parts[i]) * 100).round()}%'),
                ),
            ],
          ),
        const Divider(),
      ],
    );
  }

  Widget entry(Json item) {
    final job = item['job'];
    if (!windowsClient ||
        job is! DeviceTransfer ||
        !job.segmented ||
        !job.live) {
      return row(item);
    }
    return DragTarget<DeviceTransfer>(
      key: ObjectKey(job),
      onWillAcceptWithDetails: (details) => details.data != job,
      onAcceptWithDetails: (details) => q.move(details.data, job.order),
      builder: (context, candidates, _) => ColoredBox(
        color: candidates.isEmpty
            ? Colors.transparent
            : mint.withValues(alpha: .1),
        child: Row(
          children: [
            CallbackShortcuts(
              bindings: {
                const SingleActivator(
                  LogicalKeyboardKey.arrowUp,
                  alt: true,
                ): () =>
                    q.move(job, job.order - 1),
                const SingleActivator(
                  LogicalKeyboardKey.arrowDown,
                  alt: true,
                ): () =>
                    q.move(job, job.order + 1),
              },
              child: Draggable<DeviceTransfer>(
                data: job,
                feedback: const Material(
                  child: Icon(Icons.drag_indicator, size: 32),
                ),
                child: IconButton(
                  tooltip: 'Drag to reorder · Alt + ↑ / ↓ · Move to front',
                  onPressed: () => q.move(job, 0, first: true),
                  icon: const Icon(Icons.drag_indicator),
                ),
              ),
            ),
            Expanded(child: row(item)),
          ],
        ),
      ),
    );
  }

  Widget direction(List<Json> list, bool device) {
    final files = list
        .where((x) => ['download', 'export'].contains(x['flow']) == device)
        .toList();
    if (files.isEmpty) {
      return !full
          ? const SizedBox.shrink()
          : Padding(
              padding: const EdgeInsets.symmetric(vertical: 16),
              child: Text(
                device
                    ? 'No files headed to this device'
                    : 'No files headed to the server',
                style: muted,
              ),
            );
    }
    final total = files.fold<double>(0, (sum, x) => sum + number(x['total']));
    final done = files.fold<double>(0, (sum, x) => sum + number(x['bytes']));
    final complete = files.where((x) => x['state'] == 'complete').length;
    final groups = <String, List<Json>>{};
    for (final x in files) {
      final key = x['group'] as String? ?? '';
      (groups[key.isEmpty ? 'single/${groups.length}' : '${x['app']}/$key'] ??=
              [])
          .add(x);
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        gap(14),
        Text(device ? 'To this device' : 'To server', style: headline),
        Text(
          [
            '$complete of ${files.length} complete',
            if (total > 0) '${size(done)} / ${size(total)}',
          ].join(' · '),
          style: muted,
        ),
        if (total > 0)
          LinearProgressIndicator(value: (done / total).clamp(0.0, 1.0)),
        for (final group in groups.values.take(full ? groups.length : 2))
          if (group.length == 1)
            entry(group.first)
          else
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text('${group.first['app']} · ${group.length} files'),
              subtitle: Text(
                '${group.where((x) => x['state'] == 'complete').length} ready · ${group.where((x) => x['state'] == 'failed').length} failed',
              ),
              children: [
                if (group.any(
                  (x) =>
                      x['state'] == 'failed' &&
                      (x['actions'] as List).contains('retry'),
                ))
                  TextButton(
                    onPressed: () {
                      for (final x in group) {
                        if (x['state'] == 'failed' &&
                            (x['actions'] as List).contains('retry')) {
                          act(x, 'retry');
                        }
                      }
                    },
                    child: const Text('Retry failed files'),
                  ),
                for (final x in group) entry(x),
              ],
            ),
      ],
    );
  }

  Widget choice(
    String title,
    int value,
    Iterable<int> list,
    void Function(int) set,
  ) => ListTile(
    title: Text(title),
    trailing: DropdownButton<int>(
      value: value,
      items: [
        for (final n in list)
          DropdownMenuItem(
            value: n,
            child: Text(
              title.endsWith('hour')
                  ? "${n.toString().padLeft(2, '0')}:00"
                  : title.startsWith('Speed') && n == 0
                  ? 'Unlimited'
                  : '$n',
            ),
          ),
      ],
      onChanged: (n) {
        if (n != null) {
          set(n);
          unawaited(q.save());
        }
      },
    ),
  );
  @override
  Widget build(BuildContext context) => ValueListenableBuilder<int>(
    valueListenable: q,
    builder: (context, _, _) {
      final header = widget.header;
      final jobs = [
        if (header?.newer == true)
          {
            'app': 'update',
            'flow': 'download',
            'label': [
              windowsClient ? 'Windows' : 'Android',
              header!.version,
              if (q.release['incremental'] == true) 'Incremental',
            ].join(' · '),
            ...q.release,
          },
        ...q.all,
      ];
      final list = jobs
          .where(
            (x) =>
                filter == 'All' ||
                (filter == 'Active'
                    ? q.active(x)
                    : x['state'] == filter.toLowerCase()),
          )
          .toList();
      final ordered = [
        ...list.where(q.active),
        ...list.where((x) => !q.active(x)),
      ];
      return ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * (full ? 0.84 : 0.6),
        ),
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.symmetric(horizontal: 18),
          children: [
            Row(
              children: [
                Expanded(child: Text('Activity & transfers', style: headline)),
                IconButton(
                  tooltip: 'Refresh',
                  onPressed: () {
                    q.poll();
                    refreshActivities();
                  },
                  icon: const Icon(Icons.refresh),
                ),
                IconButton(
                  tooltip: 'Close',
                  onPressed: () => Navigator.pop(context),
                  icon: const Icon(Icons.close),
                ),
              ],
            ),
            activities(),
            if (full)
              Wrap(
                spacing: 6,
                children: [
                  for (final f in ['All', 'Active', 'Complete', 'Failed'])
                    ChoiceChip(
                      label: Text(f),
                      selected: filter == f,
                      onSelected: (_) => setState(() => filter = f),
                    ),
                ],
              ),
            if (q.issue.isNotEmpty || error.isNotEmpty)
              Text(
                error.isEmpty ? q.issue : error,
                style: TextStyle(color: coral),
              ),
            if (list.isEmpty)
              empty(
                filter == 'All'
                    ? 'No transfers here yet.'
                    : 'No ${filter.toLowerCase()} transfers.',
                action: filter == 'All' ? 'Refresh' : 'Show all',
                run: () {
                  if (filter == 'All') {
                    unawaited(q.poll());
                  } else {
                    setState(() => filter = 'All');
                  }
                },
              ),
            if (!full) ...[
              direction(ordered, true),
              direction(ordered, false),
              TextButton(
                onPressed: () => setState(() => full = true),
                child: const Text('View all transfers'),
              ),
            ] else ...[
              NativePaneGroup(
                storageKey: 'pane.transfers.${q.scope}',
                first: direction(ordered, true),
                second: direction(ordered, false),
                inspector: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    ExpansionTile(
                      title: const Text('Device preferences'),
                      subtitle: Text(
                        [
                          q.start == q.end
                              ? 'All day'
                              : [q.start, q.end]
                                    .map(
                                      (n) =>
                                          "${n.toString().padLeft(2, '0')}:00",
                                    )
                                    .join(' – '),
                          q.speed == 0 ? 'Unlimited speed' : '${q.speed} KiB/s',
                        ].join(' · '),
                      ),
                      children: [
                        SwitchListTile(
                          title: const Text('Wi-Fi only'),
                          value: q.wifi,
                          onChanged: (v) {
                            q.wifi = v;
                            unawaited(q.save());
                          },
                        ),
                        choice(
                          'Start hour',
                          q.start,
                          Iterable.generate(24),
                          (v) => q.start = v,
                        ),
                        choice(
                          'End hour',
                          q.end,
                          Iterable.generate(24),
                          (v) => q.end = v,
                        ),
                        choice('Speed · KiB/s', q.speed, [
                          0,
                          128,
                          512,
                          1024,
                          2048,
                          5120,
                          10240,
                        ], (v) => q.speed = v),
                        choice('Parallel files', q.parallel, [
                          1,
                          2,
                          3,
                          4,
                          5,
                        ], (v) => q.parallel = v),
                        const Text(
                          'Equal hours allow all day. Zero speed is unlimited. Speed and parallel limits apply to chunked files.',
                        ),
                      ],
                    ),
                    ExpansionTile(
                      title: const Text('Cloud storage'),
                      children: [
                        for (final x in q.storage.entries)
                          ListTile(
                            title: Text(x.key),
                            subtitle: Text(
                              x.value["quota"] == 0
                                  ? "${size(x.value['used'])} used"
                                  : "${size(x.value['used'])} / ${size(x.value['quota'])}",
                            ),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ],
        ),
      );
    },
  );
}
