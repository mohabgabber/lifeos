part of 'main.dart';

class _Projects extends StatelessWidget {
  const _Projects(this.room);
  final ModuleSession room;
  @override
  Widget build(BuildContext context) => _PlanWorkspace(room, const {
    'Home': Icons.dashboard_outlined,
    'Projects': Icons.account_tree_outlined,
    'My tasks': Icons.checklist,
    'Inbox': Icons.inbox_outlined,
    'Insights': Icons.insights,
  }, const Color(0xff5fdbb1));
}

class _PlanWorkspace extends StatefulWidget {
  const _PlanWorkspace(this.room, this.tabs, this.color);
  final ModuleSession room;
  final Map<String, IconData> tabs;
  final Color color;
  @override
  State<_PlanWorkspace> createState() => _PlanWorkspaceState();
}

final _projectDesk = Expando<_PlanWorkspaceState>();

class _PlanWorkspaceState extends State<_PlanWorkspace> {
  Json page = {};
  String error = '', search = '', selectedDay = '';
  bool pending = false;
  bool snapshot = false, tryingQueue = false;
  Timer? reconnect;
  int retryAfter = 0;
  bool get editableCache =>
      room.widget.name == 'projects' &&
      (page['cacheable'] == true ||
          (!snapshot &&
              maps(page['targets']).any(
                (row) => row['id'] == project && row['op'] == 'quickTask',
              ))) &&
      !room.expired &&
      room.grant['pinEnabled'] == false &&
      room.grant['restricted'] == false &&
      project != '';
  bool canStage(Json? action, Json? values) =>
      editableCache &&
      action?['id'] == project &&
      values != null &&
      [
        'rename',
        'inline',
        'stage',
        'quickTask',
        'bulk',
      ].contains(action?['op']);

  Future<void> saveEdit(Json action, Json values, VoidCallback? saved) async {
    final edit = {'action': action, 'values': values};
    if (!unsent.any((q) => q['action']['editToken'] == action['editToken'])) {
      unsent.add(edit);
      try {
        await storePending();
      } catch (_) {
        unsent.remove(edit);
        rethrow;
      }
    }
    if (!live) {
      return;
    }
    setState(() {
      saved?.call();
      error =
          'Saved on this device. Edits will sync after access is refreshed.';
    });
  }

  Future<void> tryReconnect() async {
    if (!live ||
        pending ||
        tryingQueue ||
        room.expired ||
        _editing != null ||
        _composing ||
        unsent.isEmpty ||
        WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed ||
        room.api.obscured.value ||
        DateTime.now().millisecondsSinceEpoch < retryAfter) {
      return;
    }
    retryAfter = DateTime.now().millisecondsSinceEpoch + 60000;
    if (snapshot) {
      await load();
    }
    if (!live || snapshot || !editableCache || unsent.isEmpty) {
      return;
    }
    final pendingAction = unsent.first['action'];
    final fresh = maps(page['targets'])
        .where((r) => r['id'] == project)
        .firstOrNull;
    if (pendingAction['id'] == project &&
        fresh != null &&
        pendingAction['version'] == fresh['version']) {
      await retryPending();
    }
  }

  Timer? snapshotExpiry, dayRollover;
  String projectZone = 'UTC';
  final literalChips = <String>{},
      collapsed = <String>{'Completed today'},
      selectedTasks = <String>{};
  void changeTaskSelection(VoidCallback change) {
    if (live) {
      setState(change);
    }
  }

  bool denseBoard = false;
  int boardStyle = 0;
  final celebrated = <String>{};
  final List<Json> unsent = [];
  String get localKey =>
      'projects/${sha256.convert(utf8.encode('${room.api.origin}/${room.grant['member']}/${room.grant['device']}'))}';
  Future<void> loadLayout() async {
    try {
      final raw = await LedgerApi.storage.read(key: localKey);
      final queued = await LedgerApi.storage.read(key: '$localKey/edits');
      if (!live) {
        return;
      }
      if (queued != null) {
        unsent.addAll(rows(jsonDecode(queued)));
      }
      if (raw != null) {
        final Json settings = jsonDecode(raw);
        denseBoard = settings['dense'] == true;
        if (inspectorWidths.isEmpty) {
          for (final pair
              in (settings['inspectorWidths'] as Map? ?? {}).entries) {
            if (pair.value is num) {
              inspectorWidths[pair.key] = number(pair.value)
                  .toDouble()
                  .clamp(290.0, 680.0);
            }
          }
        }
        if (room.grant['pinEnabled'] != true && inspectorSelection.isEmpty) {
          inspectorSelection.addAll(
            Map<String, String>.from(settings['inspectorSelection'] ?? {}),
          );
        }
        boardStyle = number(settings['boardStyle']).toInt().clamp(0, 2);
        celebrated.addAll(
          (settings['celebrated'] as List? ?? []).cast<String>(),
        );
        collapsed
          ..clear()
          ..addAll((settings['columns'] as List).cast<String>());
      }
      setState(() {});
    } catch (_) {}
  }

  Future<void> persistLayout() => LedgerApi.storage.write(
    key: localKey,
    value: jsonEncode({
      'boardStyle': boardStyle,
      'inspectorWidths': inspectorWidths,
      if (room.grant['pinEnabled'] != true)
        'inspectorSelection': inspectorSelection,
      'celebrated': celebrated
          .toList()
          .reversed
          .take(250)
          .toList()
          .reversed
          .toList(),
      'dense': denseBoard,
      'columns': collapsed.toList(),
    }),
  );
  void toggleLane(String name) {
    setState(() {
      if (!collapsed.remove(name)) {
        collapsed.add(name);
      }
    });
    unawaited(persistLayout());
  }

  Future<void> storePending() async {
    await LedgerApi.storage.write(
      key: '$localKey/edits',
      value: jsonEncode(unsent),
    );
  }

  Future<void> retryPending() async {
    if (unsent.isEmpty ||
        pending ||
        snapshot ||
        tryingQueue ||
        !editableCache) {
      return;
    }
    final write = unsent.first;
    final action = write['action'] as Json;
    if (action['id'] != project) {
      notice(context, 'Open the project that contains this edit.');
      return;
    }
    final target = maps(page['targets'])
        .where((t) => t['id'] == project)
        .firstOrNull;
    if (target == null) {
      return;
    }
    final stale = target['version'] != action['version'];
    if (stale) {
      final row = maps(page['groups'])
          .expand((g) => maps(g['rows']))
          .where((r) => r['rename']?['item'] == action['item'])
          .firstOrNull;
      final current = action['item'] == null
          ? page['title']
          : row == null
          ? 'Task absent from this view'
          : '${row['title']} · ${row['stage']} · ${row['due'] ?? 'No due date'}';
      final replace = await confirm(
        context,
        'This project changed',
        'Current · $current\nSaved edit · ${write['values']}\nApply this edit to the latest version? An already accepted edit will not run again.',
        proceed: 'Apply edit',
      );
      if (!replace ||
          !live ||
          snapshot ||
          unsent.isEmpty ||
          unsent.first != write) {
        return;
      }
      action['version'] = target['version'];
      await storePending();
    }
    tryingQueue = true;
    var accepted = false;
    try {
      await load(
        action: write['action'],
        values: write['values'],
        onSaved: () => accepted = true,
      );
      if (accepted && live) {
        unsent.removeAt(0);
        await storePending();
        if (mounted) {
          setState(() {});
        }
      }
    } finally {
      tryingQueue = false;
    }
  }

  void nextDay() {
    final now = DateTime.now();
    dayRollover = Timer(
      DateTime(now.year, now.month, now.day + 1).difference(now),
      () {
        if (!mounted) {
          return;
        }
        if (live && !pending && !snapshot && _editing == null && !_composing) {
          unawaited(load());
        }
        nextDay();
      },
    );
  }

  String saved = '';

  Future<void> saveSnapshot(Json data) async {
    if (room.widget.name != 'projects' ||
        room.grant['pinEnabled'] != false ||
        room.grant['restricted'] != false ||
        room.expired ||
        data['id'] == '') {
      return;
    }
    final expiry = DateTime.parse(room.grant['expiresAt']);
    final limit = DateTime.now().add(const Duration(hours: 12));
    final cache = <String, dynamic>{};
    if (data['cacheable'] == true && jsonEncode(data).length < 400000) {
      cache['page'] = data;
      cache['saved'] = DateTime.now().toUtc().toIso8601String();
    } else {
      final previous = await room.api.readShelf('projects');
      if (!live || previous?['library']?['page']?['id'] != data['id']) {
        return;
      }
    }
    await room.api.saveShelf('projects', {
      ...room.grant,
      'expiresAt': (expiry.isBefore(limit) ? expiry : limit)
          .toUtc()
          .toIso8601String(),
    }, cache);
  }

  void openSnapshot(Json cached, DateTime expiry) {
    snapshotExpiry?.cancel();
    if (!expiry.isAfter(DateTime.now())) {
      unawaited(room.lock());
      return;
    }
    snapshotExpiry = Timer(expiry.difference(DateTime.now()), () {
      if (live && snapshot) {
        unawaited(room.lock());
      }
    });
    saved =
        DateTime.tryParse(cached['saved'] ?? '')
            ?.toLocal()
            .toString()
            .split('.')
            .first ??
        '';
    final last = cached['page'];
    if (last is! Json || last['cacheable'] != true) {
      setState(
        () => error = 'No private project available offline. Reconnect to refresh access.',
      );
      return;
    }
    setState(() {
      snapshot = true;
      page = last;
      _syncCapture();
      error = '';
    });
  }

  final filter = TextEditingController();
  String get tab => page['tab'] ?? widget.tabs.keys.first;
  String get project => page['id'] ?? '';
  Color get accent => widget.color;
  ModuleSession get room => widget.room;
  bool get live => mounted && room.active;
  @override
  void initState() {
    super.initState();
    if (room.widget.name == 'projects') {
      nextDay();
      reconnect = Timer.periodic(
        const Duration(seconds: 30),
        (_) => unawaited(tryReconnect()),
      );
      unawaited(loadLayout());
      projectZone = room.api.preferences.value['timeZone'] ?? 'UTC';
      if (Platform.isAndroid) {
        unawaited(
          _healthPlatform
              .invokeMethod<String>('zone')
              .then<void>((v) {
                if (mounted && v != null && v.isNotEmpty) {
                  projectZone = v;
                }
              })
              .catchError((_) {}),
        );
      }
    }
    if (windowsClient && room.widget.name == 'projects') {
      _projectDesk[room.api] = this;
    }
    final cached = room.grant['localIndex'];
    if (room.widget.name == 'projects' && cached is Json) {
      openSnapshot(cached, DateTime.parse(room.grant['expiresAt']));
    } else {
      final jump = room.api.libraryJump;
      if (room.widget.name == 'projects' && jump?['app'] == 'projects') {
        room.api.libraryJump = null;
        unawaited(
          load(
            action: {'op': 'open', 'id': jump!['id']},
            destination: 'Projects',
            view: jump['kind'] == 'project' ? jump['archive'] : null,
          ).then((_) {
            if (live && jump['kind'] == 'task' && jump['archive'] is String) {
              setState(() => search = filter.text = jump['archive']);
            }
          }),
        );
      } else {
        unawaited(load());
      }
    }
  }

  @override
  void dispose() {
    if (windowsClient && _projectDesk[room.api] == this) {
      _projectDesk[room.api] = null;
    }
    snapshotExpiry?.cancel();
    dayRollover?.cancel();
    reconnect?.cancel();
    _captureFocus.dispose();
    _capture.dispose();

    _stopBoardEdge();
    for (final scroll in _laneScroll.values) {
      scroll.dispose();
    }
    _boardScroll.dispose();
    filter.dispose();
    super.dispose();
  }

  Future<void> attachPaper(Json paper) async {
    final choices = [
      for (final group in maps(page['groups']))
        for (final row in maps(group['rows']))
          for (final action in maps(row['actions']))
            if (action['op'] == 'comment')
              (group['name'], row['title'], action),
    ];
    if (choices.isEmpty) {
      throw const ApiFailure('Open a project with a task you can comment on.');
    }
    final citation = [
      paper['title'],
      if ((paper['doi'] ?? '') != '') 'https://doi.org/${paper['doi']}',
      if ((paper['doi'] ?? '') == '' &&
          (paper['url'] ?? '').startsWith('https://'))
        paper['url'],
      'Academy / Research · ${paper['batch']} · ${paper['id']}',
    ].join('\n');
    final selected = await showDialog<Json>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Attach research reference'),
        content: SizedBox(
          width: 480,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(citation, maxLines: 4, overflow: TextOverflow.ellipsis),
              gap(12),
              Text(
                'This adds a comment visible to the project members. The paper itself stays private.',
                style: muted,
              ),
              gap(12),
              Flexible(
                child: ListView(
                  shrinkWrap: true,
                  children: [
                    for (final item in choices)
                      ListTile(
                        title: Text(item.$2),
                        subtitle: Text(item.$1),
                        onTap: () => Navigator.pop(ctx, item.$3),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
        ],
      ),
    );
    if (selected != null && live && !snapshot && !room.expired) {
      await load(action: selected, values: {'note': citation, 'mention': ''});
    }
  }

  Future<Json> projectBin(Json action) => room.call('workspace', {
    'op': 'projectBin',
    'id': action['id'],
    'version': action['version'],
  });

  Future<Json?> showBin(Json bin, Json action) async {
    final items = maps(bin['items']);
    final days = number(bin['days']).toInt();
    return showModalBottomSheet<Json>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (ctx) => FractionallySizedBox(
        heightFactor: .76,
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            Text(
              'Project recycle bin',
              style: Theme.of(ctx).textTheme.titleLarge,
            ),
            Text(
              days == 0
                  ? 'Recovery disabled in Settings.'
                  : 'Kept for $days days. Existing task changes and files are preserved.',
            ),
            if (items.isEmpty)
              const ListTile(
                title: Text('No recoverable tasks or milestones.'),
              ),
            for (final row in items)
              ListTile(
                title: Text(row['title']),
                subtitle: Text(
                  "${row['kind']} · Expires ${DateFormat.yMMMd().add_jm().format(DateTime.parse(row['expires']).toLocal())}",
                ),
                trailing: Wrap(
                  children: [
                    IconButton(
                      tooltip: 'Restore',
                      icon: const Icon(Icons.restore),
                      onPressed: () => Navigator.pop(ctx, {
                        ...action,
                        'op': 'restoreWork',
                        'item': row['id'],
                      }),
                    ),
                    if (bin['owner'] == true)
                      IconButton(
                        tooltip: 'Delete permanently',
                        icon: const Icon(Icons.delete_forever),
                        onPressed: () async {
                          if (await confirm(
                                ctx,
                                'Delete permanently?',
                                "${row['title']} cannot be restored.",
                                proceed: 'Delete permanently',
                              ) &&
                              ctx.mounted) {
                            Navigator.pop(ctx, {
                              ...action,
                              'op': 'purgeWork',
                              'item': row['id'],
                            });
                          }
                        },
                      ),
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }

  Future<void> undoDeletion(Json action) async {
    if (!live || pending || snapshot) {
      return;
    }
    try {
      final expected = {
        ...action,
        'version': number(action['version']).toInt() + 1,
      };
      final bin = await projectBin(expected);
      if (!mounted || !live) {
        return;
      }
      final row = maps(bin['items'])
          .where((v) => v['item'] == action['item'])
          .firstOrNull;
      if (row == null) {
        notice(context, 'This item is no longer available.');
        return;
      }
      await load(
        action: {...expected, 'op': 'restoreWork', 'item': row['id']},
        values: {'confirm': 'restoreWork'},
      );
    } catch (e) {
      if (mounted && live) {
        notice(
          context,
          'Open this project’s recycle bin to review the current version.',
        );
      }
    }
  }

  Future<void> load({
    Json? action,
    Json? values,
    String? destination,
    String? view,
    Json? music,
    VoidCallback? onSaved,
  }) async {
    if (live && !pending && canStage(action, values)) {
      final previous = action!;
      action = {
        ...previous,
        'editToken': previous['editToken'] ?? requestKey(),
      };
      if (snapshot) {
        try {
          await saveEdit(action, values!, onSaved);
        } catch (e) {
          if (live) {
            setState(() => error = reason(e));
          }
        }
        return;
      }
    }
    if (!live ||
        pending ||
        (snapshot && (action != null || destination != null))) {
      return;
    }
    setState(() {
      pending = true;
      error = '';
    });
    final op = action?['op'];
    try {
      if (op == 'deleteItem' && action != null) {
        final state = await projectBin(action);
        if (!mounted || !live) {
          return;
        }
        final days = number(state['days']).toInt();
        final choice = await showDialog<String>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: Text("${action?['label']}?"),
            content: Text(
              'This removes the item for everyone. Subtasks, files, calendar and finance entries stay in place. ${days == 0 ? 'Recovery is off. This cannot be undone.' : 'The bin keeps it for $days days.'}',
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              if (state['owner'] == true || days == 0)
                TextButton(
                  onPressed: () => Navigator.pop(ctx, 'permanent'),
                  child: const Text('Delete permanently'),
                ),
              if (days > 0)
                FilledButton(
                  onPressed: () => Navigator.pop(ctx, 'delete'),
                  child: const Text('Move to bin'),
                ),
            ],
          ),
        );
        if (!mounted || !live || choice == null) {
          return;
        }
        if (choice == 'permanent' &&
            !await confirm(
              context,
              'Permanently delete?',
              'This also removes this task from recoverable project versions. No Undo will be available.',
              proceed: 'Delete permanently',
            )) {
          return;
        }
        if (!live) {
          return;
        }
        values = {'confirm': choice, 'days': '$days'};
        if (project.isEmpty) {
          action = {...action, 'key': 'dashboard'};
        }
        if (days == 0) {
          action = {...action, 'retentionOff': true};
        }
      }
      if (op == 'link') {
        final uri = Uri.parse(action!['key']);
        if (uri.scheme == 'https') {
          await links.launchUrl(
            uri,
            mode: links.LaunchMode.externalApplication,
          );
        }
        return;
      }
      if (op == 'attach') {
        final input = (await FilePicker.pickFiles()).firstOrNull;
        if (input == null || !live) {
          return;
        }
        const maxBytes = 5 * 1024 * 1024;
        final bytes = BytesBuilder(copy: false);
        await for (final part in input.readAsByteStream()) {
          if (!live) {
            return;
          }
          if (bytes.length + part.length > maxBytes) {
            throw const ApiFailure('Choose a file up to 5 MiB.');
          }
          bytes.add(part);
        }
        if (!live) {
          return;
        }
        await room.call('attachment', {
          'id': action!['id'],
          'item': action['item'],
          'version': action['version'],
          'name': input.name,
          'bytes': base64Encode(bytes.takeBytes()),
        });
        if (!mounted || !live) {
          return;
        }
        notice(context, 'File attached');
        pending = false;
        await load();
        return;
      }
      final priorTask = action == null
          ? null
          : rows(page['groups'])
                .expand((g) => rows(g['rows']))
                .where(
                  (r) =>
                      r['rename']?['item'] == action?['item'] &&
                      r['rename']?['id'] == action?['id'],
                )
                .firstOrNull;
      final data = await room.call('workspace', {
        if (room.widget.name == 'projects') 'zone': projectZone,
        'tab': destination ?? tab,
        'view': view ?? (destination == null ? page['view'] ?? '' : ''),
        'id':
            action?['id'] ??
            (destination == null && action == null ? project : ''),
        'op': op == 'open' ? '' : op ?? '',
        if (action?['editToken'] != null) 'editToken': action!['editToken'],
        if (action?['version'] != null) 'version': action!['version'],
        if (action?['item'] != null) 'item': action!['item'],
        if (action?['key'] != null) 'key': action!['key'],
        'values': ?values,
      });
      if (!live) {
        return;
      }
      if (op == 'projectBin' && action != null) {
        final result = await showBin(data, action);
        if (result != null && live) {
          pending = false;
          await load(action: result, values: {'confirm': result['op']});
        }
        return;
      }
      if (data['form'] != null) {
        if (!mounted) {
          return;
        }
        final simple =
            room.widget.name == 'projects' &&
            const ['new', 'edit', 'item', 'idea'].contains(op);
        Json? draft;
        while (live) {
          if (!mounted) {
            return;
          }
          final result = await showDialog<Json>(
            context: context,
            builder: (ctx) => _PlanEditor(
              data,
              focusApi: op == 'focus' ? room.api : null,
              simple: simple,
              draft: draft,
              failure: draft == null ? '' : error,
            ),
          );
          if (!live || result == null) {
            return;
          }
          pending = false;
          final selected = result.remove('_localMusic') as Json?;
          var saved = false;
          await load(
            action: action,
            values: result,
            music: selected,
            onSaved: () => saved = true,
          );
          if (!live || !simple || saved || error.isEmpty) {
            return;
          }
          draft = result;
          setState(() => pending = true);
        }
      } else if (data['copy'] != null) {
        await Clipboard.setData(ClipboardData(text: data['copy']));
        if (mounted) {
          notice(context, 'Implementation brief copied');
        }
      } else if (data['archive'] != null) {
        final bytes = base64Decode(data['archive']);
        if (windowsClient) {
          await FilePicker.saveFile(
            fileName: data['filename'] ?? 'Structure.projects.lifeOS',
            bytes: bytes,
          );
        } else {
          await device.invokeMethod<bool>('save', {
            'bytes': bytes,
            'name': data['filename'] ?? 'Structure.projects.lifeOS',
            'type': data['filename'] != null
                ? 'application/octet-stream'
                : 'application/zip',
          });
        }
      } else {
        setState(() {
          if ((values != null && op != 'rename' && op != 'stage') ||
              page['tab'] != data['tab'] ||
              page['id'] != data['id'] ||
              view != null) {
            search = '';
            selectedDay = '';
            filter.clear();
          }
          if (page['tab'] != data['tab']) {
            _selectedTarget = null;
          }
          if (project != data['id'] ||
              page['tab'] != data['tab'] ||
              op == 'bulk') {
            selectedTasks.clear();
          }
          page = data;
          snapshot = false;
          if (op == 'quickTask' &&
              action?['id'] == null &&
              _captureKey == 'personal') {
            final personal = maps(page['targets'])
                .where((p) => p['label'] == 'Personal tasks')
                .firstOrNull;
            if (personal != null) {
              _captureKey = personal['id'];
              _selectedTarget = _captureKey;
            }
          }
          onSaved?.call();
          _syncCapture();
        });
        if (room.widget.name == 'projects' && project.isNotEmpty) {
          room.api.rememberActivity('projects', project, {
            'kind': 'project',
            'archive': data['view'],
          });
        }
        await saveSnapshot(data);
        if (!mounted || !live) {
          return;
        }
        if (op == 'deleteItem' && action != null) {
          final deleted = action;
          final permanent =
              values?['confirm'] == 'permanent' ||
              deleted['retentionOff'] == true;
          if (unsent.any(
            (v) =>
                v['action']['id'] == deleted['id'] &&
                v['action']['item'] == deleted['item'],
          )) {
            unsent.removeWhere(
              (v) =>
                  v['action']['id'] == deleted['id'] &&
                  v['action']['item'] == deleted['item'],
            );
            await storePending();
          }
          if (!mounted || !live) {
            return;
          }
          ScaffoldMessenger.of(context)
            ..hideCurrentSnackBar()
            ..showSnackBar(
              SnackBar(
                content: Text(
                  permanent
                      ? 'Permanently deleted'
                      : 'Moved to the project recycle bin',
                ),
                action: permanent
                    ? null
                    : SnackBarAction(
                        label: 'Undo',
                        onPressed: () => unawaited(undoDeletion(deleted)),
                      ),
              ),
            );
        } else if ((op == 'stage' && values?['stage'] == 'Done' ||
                op == 'move' && action?['key'] == 'Done') &&
            priorTask?['stage'] != 'Done' &&
            action != null) {
          final special =
              (priorTask?['tag'] ?? '').toString().startsWith('Milestone ·') &&
              celebrated.add('${action['id']}/${action['item']}');
          if (special) {
            unawaited(persistLayout());
          }
          if (!MediaQuery.disableAnimationsOf(context)) {
            unawaited(HapticFeedback.lightImpact());
          }
          final updated = maps(data['targets'])
              .where((v) => v['id'] == action?['id'])
              .firstOrNull;
          final doneAction = {
            ...action,
            'op': 'stage',
            if (op == 'move') 'key': '',
            'version':
                updated?['version'] ?? number(action['version']).toInt() + 1,
          };
          doneAction.remove('editToken');
          final original =
              action['originalStage'] ?? priorTask?['stage'] ?? 'Ready';
          ScaffoldMessenger.of(context)
            ..hideCurrentSnackBar()
            ..showSnackBar(
              SnackBar(
                content: special
                    ? Row(
                        children: [
                          TweenAnimationBuilder<double>(
                            duration: _prefMotion(400),
                            tween: Tween(begin: .5, end: 1),
                            builder: (_, scale, child) =>
                                Transform.scale(scale: scale, child: child),
                            child: const Icon(
                              Icons.emoji_events_outlined,
                              color: Colors.amber,
                            ),
                          ),
                          const SizedBox(width: 8),
                          const Expanded(child: Text('Milestone reached')),
                        ],
                      )
                    : const Text('Task completed'),
                action: SnackBarAction(
                  label: 'Undo',
                  onPressed: () {
                    if (live) {
                      unawaited(
                        _inline(doneAction, {'stage': original}, () {}),
                      );
                    }
                  },
                ),
              ),
            );
        } else if (values != null &&
            !const ['quickTask', 'quickProject', 'rename'].contains(op)) {
          notice(
            context,
            op == 'focus'
                ? 'Timer started in Daily'
                : op == 'schedule'
                ? 'Scheduled in Daily'
                : 'Saved',
          );
          if (op == 'focus' && music != null && music.isNotEmpty && live) {
            await startFocusMusic(room.api, music);
          }
        }
      }
    } catch (e) {
      if (live &&
          room.widget.name == 'projects' &&
          e is ApiFailure &&
          e.network &&
          values != null &&
          action != null &&
          canStage(action, values)) {
        if (!tryingQueue) {
          await saveEdit(action, values, onSaved);
        } else if (live) {
          setState(() => error = 'Still offline. Edit kept on this device.');
        }
        return;
      }
      if (live &&
          room.widget.name == 'projects' &&
          e is ApiFailure &&
          e.network &&
          values == null &&
          (op == null || op == 'open')) {
        final cached = await room.api.readShelf('projects');
        if (!live || room.expired) {
          return;
        }
        if (cached != null &&
            cached['access']['member'] == room.grant['member'] &&
            cached['access']['device'] == room.grant['device'] &&
            (action == null ||
                action['id'] == cached['library']?['page']?['id'])) {
          openSnapshot(
            cached['library'],
            DateTime.parse(cached['access']['expiresAt']),
          );
          return;
        }
      }
      if (mounted) {
        if (snapshot &&
            e is ApiFailure &&
            !e.network &&
            [401, 403, 404, 423].contains(e.code)) {
          unawaited(room.api.forgetShelf('projects'));
          setState(() {
            page = {};
            snapshot = false;
          });
        }
        setState(() => error = e is ApiFailure ? e.toString() : reason(e));
      }
    } finally {
      if (mounted) {
        setState(() => pending = false);
      }
    }
  }

  List<Json> maps(dynamic list) => (list as List? ?? const []).cast<Json>();
  Widget actions(dynamic raw, {bool primary = false}) {
    final all = maps(raw);
    if (snapshot || all.isEmpty) {
      return const SizedBox.shrink();
    }
    final main = all.first;
    if (room.widget.name == 'projects' &&
        !primary &&
        all.any((a) => a['op'] == 'item')) {
      final open = all
          .where((a) => a['op'] == 'open' || a['op'] == 'review')
          .firstOrNull;
      final edit = all.firstWhere((a) => a['op'] == 'item');
      return Wrap(
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          if (open != null)
            IconButton(
              tooltip: open['label'],
              icon: Icon(
                open['op'] == 'review'
                    ? Icons.rate_review_outlined
                    : Icons.open_in_new,
                size: 18,
              ),
              onPressed: pending ? null : () => load(action: open),
            ),
          IconButton(
            tooltip: 'Task details',
            onPressed: pending ? null : () => load(action: edit),
            icon: const Icon(Icons.tune, size: 18),
          ),
          if (all.any((a) => a != open && a != edit))
            PopupMenuButton<Json>(
              enabled: !pending,
              tooltip: 'More actions',
              icon: const Icon(Icons.more_horiz),
              onSelected: (a) => load(action: a),
              itemBuilder: (context) => [
                for (final a in all)
                  if (a != open && a != edit)
                    PopupMenuItem(
                      value: a,
                      child: a['op'] == 'deleteItem'
                          ? Row(
                              children: [
                                Icon(
                                  Icons.delete_outline,
                                  size: 19,
                                  color: Theme.of(context).colorScheme.error,
                                ),
                                gapX(10),
                                Text(
                                  a['label'],
                                  style: TextStyle(
                                    color: Theme.of(context).colorScheme.error,
                                  ),
                                ),
                              ],
                            )
                          : Text(a['label']),
                    ),
              ],
            ),
        ],
      );
    }
    return Wrap(
      crossAxisAlignment: WrapCrossAlignment.center,
      spacing: 4,
      children: [
        if (primary && room.widget.name == 'projects' && _destination != null)
          const SizedBox.shrink()
        else if (primary)
          FilledButton.icon(
            icon: const Icon(Icons.add, size: 19),
            onPressed: pending ? null : () => load(action: main),
            label: Text(
              room.widget.name == 'projects' && main['op'] == 'item'
                  ? 'Add with details'
                  : room.widget.name == 'projects' && main['op'] == 'new'
                  ? 'New project options'
                  : main['label'],
            ),
          )
        else
          TextButton.icon(
            icon: const Icon(Icons.arrow_outward, size: 16),
            onPressed: pending ? null : () => load(action: main),
            label: Text(main['label']),
          ),
        if (all.length > 1 || primary && _destination != null)
          PopupMenuButton<Json>(
            enabled: !pending,
            tooltip: 'More actions',
            icon: const Icon(Icons.more_horiz),
            onSelected: (a) => load(action: a),
            itemBuilder: (context) => [
              for (final a in all.skip(primary && _destination != null ? 0 : 1))
                PopupMenuItem(
                  value: a,
                  child: Text(
                    a['op'] == 'item' ? 'Add with details' : a['label'],
                  ),
                ),
            ],
          ),
      ],
    );
  }

  bool _composing = false;
  void _toggleCapture() {
    setState(() => _composing = !_composing);
    if (_composing) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _composing) {
          _captureFocus.requestFocus();
        }
      });
    } else {
      _captureFocus.unfocus();
    }
  }

  final _captureFocus = FocusNode();
  final _capture = TextEditingController();
  final _titles = <String, String>{};
  final _drafts = <String, String>{};
  String? _editing;
  String? _selectedTarget;
  String _captureKey = '';
  String? _explicitProject;

  Json? get _destination {
    if (snapshot && !editableCache ||
        room.widget.name != 'projects' ||
        page.isEmpty) {
      return null;
    }
    final targets = maps(page['targets']);
    if (project.isNotEmpty) {
      return targets.where((p) => p['id'] == project).firstOrNull;
    }
    if (_selectedTarget == 'new' ||
        _selectedTarget == null && tab == 'Projects') {
      return {'id': 'new', 'label': 'New project'};
    }
    return targets.where((p) => p['id'] == _selectedTarget).firstOrNull ??
        targets.where((p) => p['label'] == 'Personal tasks').firstOrNull ??
        {'label': 'Personal tasks'};
  }

  void _syncCapture() {
    final destination = _destination;
    final key = destination == null
        ? ''
        : destination['id'] as String? ?? 'personal';
    if (_captureKey == key) {
      return;
    }
    if (_captureKey.isNotEmpty) {
      _drafts[_captureKey] = _capture.text;
    }
    _captureKey = key;
    _explicitProject = null;
    literalChips.clear();
    _capture.text = _drafts[key] ?? '';
    _capture.selection = TextSelection.collapsed(offset: _capture.text.length);
  }

  Future<void> _inline(Json action, Json values, VoidCallback saved) => load(
    action: {...action, if (project.isEmpty) 'key': 'dashboard'},
    values: values,
    onSaved: saved,
  );

  Widget _composer(Json target) {
    final targets = maps(page['targets']);
    Json parseCapture() => parseProjectLine(
      _capture.text,
      DateTime.now(),
      targets,
      literal: literalChips,
      explicitProject: _explicitProject,
      zone: projectZone,
    );
    final parsed = parseCapture();
    final newProject = target['id'] == 'new';
    final Json chips = parsed['chips'];
    Future<void> correctChip(String name) async {
      final before = _capture.text;
      final word = parsed['words']?[name] as String?;
      String? next;
      String? id;
      if (name == 'due') {
        final d = await showDatePicker(
          context: context,
          initialDate: DateTime.tryParse(chips[name] ?? '') ?? DateTime.now(),
          firstDate: DateTime(1),
          lastDate: DateTime(9999, 12, 31),
        );
        if (d != null) {
          next = _healthDate(d);
        }
      } else if (name == 'dueTime') {
        final parts = chips[name].toString().split(':');
        final picked = await showTimePicker(
          context: context,
          initialTime: parts.length == 2
              ? TimeOfDay(
                  hour: int.parse(parts[0]),
                  minute: int.parse(parts[1]),
                )
              : TimeOfDay.now(),
        );
        if (picked != null) {
          next = 'at ${_minuteLabel(picked.hour * 60 + picked.minute)}';
        }
      } else {
        final isProject = name == 'project';
        final options = isProject
            ? targets.where((t) => t['id'] != null && t['id'] != 'new').toList()
            : [
                for (final x in ['Low', 'Normal', 'High', 'Urgent'])
                  <String, dynamic>{'label': x},
              ];
        final choice = await showDialog<Json>(
          context: context,
          builder: (ctx) => SimpleDialog(
            title: Text(isProject ? 'Choose project' : 'Choose priority'),
            children: [
              for (final t in options)
                SimpleDialogOption(
                  onPressed: () => Navigator.pop(ctx, t),
                  child: Text(
                    isProject
                        ? '${t['label']} · ${t['id'].toString().characters.take(7)}'
                        : t['label'],
                  ),
                ),
            ],
          ),
        );
        if (choice == null) {
          return;
        }
        if (isProject) {
          id = choice['id'];
          next =
              '#"${choice["label"].toString().replaceFirst(" · Shared", "").replaceAll('"', '')}"';
        } else {
          next = '!${choice["label"].toString().toLowerCase()}';
        }
      }
      if (!live || next == null || _capture.text != before) {
        return;
      }
      final text = word == null
          ? '$before $next'
          : before.replaceFirst(word, next);
      setState(() {
        if (name == 'project') {
          _explicitProject = id;
        }
        _capture.value = TextEditingValue(
          text: text,
          selection: TextSelection.collapsed(offset: text.length),
        );
      });
      _captureFocus.requestFocus();
    }

    void submit() {
      final title = _capture.text.trim();
      if (pending || title.isEmpty) {
        _captureFocus.requestFocus();
        return;
      }
      // Enter can arrive before Flutter has rebuilt the preview chips.
      // Resolve the title and destination from the same live input.
      final current = parseCapture();
      final selected = current['target'] as Json? ?? target;
      final Json parsedValues = current['values'];
      if (!newProject &&
          (current['problem'] != null || parsedValues['title'] == '')) {
        notice(context, current['problem'] ?? 'Add a task title.');
        return;
      }
      final key = _captureKey;
      final action = <String, dynamic>{
        'op': newProject ? 'quickProject' : 'quickTask',
        if (!newProject && selected['id'] != null) 'id': selected['id'],
        if (!newProject && selected['version'] != null)
          'version': selected['version'],
      };
      void saved() {
        _drafts.remove(key);
        literalChips.clear();
        _explicitProject = null;
        if (_capture.text.trim() == title) {
          _capture.clear();
        }
        _captureFocus.requestFocus();
      }

      if (newProject) {
        unawaited(
          load(action: action, values: {'title': title}, onSaved: saved),
        );
      } else {
        unawaited(_inline(action, parsedValues, saved));
      }
    }

    return Padding(
      padding: EdgeInsets.fromLTRB(
        windowsClient ? 20 : 12,
        8,
        windowsClient ? 20 : 12,
        4,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              if (project.isEmpty) ...[
                Flexible(
                  flex: 2,
                  child: PopupMenuButton<String>(
                    tooltip: 'Choose project or create a project',
                    enabled: !pending,
                    initialValue: target['id'] ?? 'personal',
                    onSelected: (id) {
                      setState(() {
                        _selectedTarget = id;
                        _syncCapture();
                      });
                      _captureFocus.requestFocus();
                    },
                    itemBuilder: (_) => [
                      const PopupMenuItem(
                        value: 'new',
                        child: Text('New project'),
                      ),
                      const PopupMenuDivider(),
                      if (!targets.any((p) => p['label'] == 'Personal tasks'))
                        const PopupMenuItem(
                          value: 'personal',
                          child: Text('Personal tasks'),
                        ),
                      for (final p in targets)
                        PopupMenuItem(
                          value: p['id'] as String,
                          child: Text(p['label']),
                        ),
                    ],
                    child: Container(
                      constraints: const BoxConstraints(maxWidth: 220),
                      padding: const EdgeInsets.symmetric(
                        vertical: 13,
                        horizontal: 7,
                      ),
                      decoration: BoxDecoration(
                        color: accent.withValues(alpha: .1),
                        borderRadius: BorderRadius.circular(12),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          if ((target['label'] as String).endsWith(' · Shared'))
                            const Tooltip(
                              message: 'Shared project',
                              child: Icon(Icons.group_outlined, size: 16),
                            ),
                          Flexible(
                            child: Text(
                              target['label'],
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                          const Icon(Icons.expand_more, size: 17),
                        ],
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 8),
              ],
              Expanded(
                flex: 4,
                child: TextField(
                  controller: _capture,
                  focusNode: _captureFocus,
                  textInputAction: TextInputAction.send,
                  textCapitalization: TextCapitalization.sentences,
                  onEditingComplete: () {},
                  onSubmitted: (_) => submit(),
                  onChanged: (v) => setState(() {
                    if (v.isEmpty) {
                      literalChips.clear();
                    }
                    _explicitProject = null;
                  }),
                  decoration: InputDecoration(
                    isDense: true,
                    hintText: newProject ? 'Project name' : 'Add a task',
                    suffixIcon: IconButton(
                      tooltip: newProject
                          ? 'Create project · Enter'
                          : 'Add task · Enter',
                      icon: const Icon(Icons.add_circle_outline),
                      onPressed: pending ? null : submit,
                    ),
                  ),
                ),
              ),
            ],
          ),
          if (!newProject &&
              (chips.isNotEmpty ||
                  literalChips.isNotEmpty ||
                  parsed['problem'] != null))
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                spacing: 6,
                children: [
                  for (final c in chips.entries)
                    InputChip(
                      label: Text(c.value),
                      onPressed: () => correctChip(c.key),
                      onDeleted: () => setState(() => literalChips.add(c.key)),
                    ),
                  if (literalChips.isNotEmpty)
                    TextButton(
                      onPressed: () => setState(literalChips.clear),
                      child: const Text('Parse again'),
                    ),
                  if (parsed['problem'] != null &&
                      parsed['words']?['project'] != null &&
                      chips['project'] == null)
                    TextButton(
                      onPressed: () => correctChip('project'),
                      child: const Text('Choose project'),
                    ),
                  if (parsed['problem'] != null) Text(parsed['problem']),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _editableTitle(Json row, Json rename, String groupName, Widget title) {
    final id = '${rename['id']}/${rename['item'] ?? ''}';
    final key = '$id/$groupName';
    final editing = key == _editing;
    final next = row['nextStage'];
    final action = maps(row['actions'])
        .where((a) => a['op'] == 'stage')
        .firstOrNull;
    final schedule = maps(row['actions'])
        .where((a) => a['op'] == 'schedule')
        .firstOrNull;
    final done = row['stage'] == 'Done';
    final label = next == 'Review'
        ? 'Send for review'
        : done
        ? 'Reopen task'
        : 'Complete task';
    void cancel() => setState(() {
      _titles.remove(id);
      _editing = null;
    });
    void save() {
      final value = (_titles[id] ?? rename['label'] as String).trim();
      if (value.isEmpty || pending) {
        return;
      }
      if (value == rename['label']) {
        cancel();
        return;
      }
      unawaited(
        _inline(rename, {'title': value}, () {
          _titles.remove(id);
          _editing = null;
        }),
      );
    }

    if (editing) {
      return CallbackShortcuts(
        bindings: {const SingleActivator(LogicalKeyboardKey.escape): cancel},
        child: Row(
          children: [
            Expanded(
              child: TextFormField(
                key: ValueKey(key),
                initialValue: _titles[id] ?? rename['label'],
                autofocus: true,
                readOnly: pending,
                textInputAction: TextInputAction.done,
                onChanged: (value) => _titles[id] = value,
                onFieldSubmitted: (_) => save(),
                decoration: const InputDecoration(
                  isDense: true,
                  hintText: 'Title',
                ),
              ),
            ),
            IconButton(
              tooltip: 'Save title',
              onPressed: pending ? null : save,
              icon: const Icon(Icons.check, size: 18),
            ),
            IconButton(
              tooltip: 'Cancel edit',
              onPressed: pending ? null : cancel,
              icon: const Icon(Icons.close, size: 18),
            ),
          ],
        ),
      );
    }
    void start() => setState(() => _editing = key);
    void selectTitle() {
      if (groupName == 'inspector' || _taskIdentity(row) == null) {
        start();
        return;
      }
      unawaited(_inspectTask(row));
    }

    return Row(
      children: [
        if (action != null && next != null)
          IconButton(
            tooltip: label,
            icon: Icon(
              done
                  ? Icons.check_circle
                  : next == 'Review'
                  ? Icons.rate_review_outlined
                  : Icons.radio_button_unchecked,
              size: 21,
            ),
            onPressed: pending
                ? null
                : () => _inline(
                    {...action, 'originalStage': row['stage']},
                    {'stage': next},
                    () {},
                  ),
          ),
        Expanded(
          child: schedule == null || snapshot || pending
              ? InkWell(onTap: pending ? null : selectTitle, child: title)
              : WorkspaceSource(
                  kind: 'task',
                  data: {'schedule': schedule},
                  child: InkWell(onTap: selectTitle, child: title),
                ),
        ),
        IconButton(
          tooltip: _titles.containsKey(id) ? 'Resume rename' : 'Rename',
          onPressed: pending ? null : start,
          icon: Icon(
            _titles.containsKey(id) ? Icons.edit_note : Icons.edit_outlined,
            size: 16,
          ),
        ),
      ],
    );
  }

  final _boardScroll = ScrollController();
  final _boardFrame = GlobalKey();
  final _laneScroll = <String, ScrollController>{};
  final _laneFrame = <String, GlobalKey>{};
  Timer? _edgeTimer;
  Offset? _dragAt;
  void _stopBoardEdge() {
    _edgeTimer?.cancel();
    _edgeTimer = null;
    _dragAt = null;
  }

  void _dragBoard(DragUpdateDetails details) {
    if (!_boardScroll.hasClients) {
      return;
    }
    _dragAt = details.globalPosition;
    _edgeTimer ??= Timer.periodic(const Duration(milliseconds: 20), (_) {
      final at = _dragAt;
      if (!mounted ||
          at == null ||
          !_boardScroll.hasClients ||
          !live ||
          pending ||
          snapshot) {
        _stopBoardEdge();
        return;
      }
      Rect? rect(GlobalKey key) {
        final box = key.currentContext?.findRenderObject();
        if (box is! RenderBox || !box.attached || !box.hasSize) {
          return null;
        }
        return box.localToGlobal(Offset.zero) & box.size;
      }

      void step(ScrollController controller, double amount) {
        if (amount == 0 || controller.positions.length != 1) {
          return;
        }
        final pos = controller.position;
        if (!pos.hasContentDimensions) {
          return;
        }
        final next = (pos.pixels + amount)
            .clamp(pos.minScrollExtent, pos.maxScrollExtent)
            .toDouble();
        if (pos.pixels != next) {
          controller.jumpTo(next);
        }
      }

      final board = rect(_boardFrame);
      if (board == null || !board.inflate(18).contains(at)) {
        return;
      }
      final dx = projectEdgeSpeed(at.dx - board.left, board.width);
      step(
        _boardScroll,
        Directionality.of(context) == ui.TextDirection.rtl ? -dx : dx,
      );
      for (final lane in _laneFrame.entries) {
        final bounds = rect(lane.value);
        if (bounds == null ||
            at.dx < bounds.left ||
            at.dx >= bounds.right ||
            at.dy < bounds.top - 18 ||
            at.dy > bounds.bottom + 18) {
          continue;
        }
        step(
          _laneScroll[lane.key]!,
          projectEdgeSpeed(at.dy - bounds.top, bounds.height),
        );
        break;
      }
    });
  }

  bool _listMode = false;

  void _clearFind() {
    filter.clear();
    setState(() => search = '');
  }

  Widget _desktopHeader(double width) {
    final scheme = Theme.of(context).colorScheme;
    final stats = maps(page['stats']);
    final views = (page['views'] as List? ?? const []).cast<String>();
    final isProject = room.widget.name == 'projects';
    final title = project.isNotEmpty
        ? page['title'] as String
        : isProject && tab == 'Home'
        ? 'Project overview'
        : !isProject && tab == 'Open'
        ? 'Open forecasts'
        : !isProject && tab == 'Calibration'
        ? tab
        : !isProject
        ? '$tab forecasts'
        : page['title'] as String;
    final subtitle = page['sub'] as String;
    final count = math.max(1, math.min(stats.length, (width / 137).floor()));
    final heading = Row(
      children: [
        if (!snapshot && project.isNotEmpty)
          IconButton(
            tooltip: 'Back to $tab',
            icon: const Icon(Icons.arrow_back, size: 20),
            onPressed: pending ? null : () => load(destination: tab),
          ),
        Expanded(
          child: Text(
            title,
            style: const TextStyle(
              fontSize: 23,
              letterSpacing: -.5,
              fontWeight: FontWeight.w700,
            ),
          ),
        ),
        if (project.isEmpty ||
            const ['Team', 'Knowledge'].contains(page['layout']))
          IconButton(
            tooltip: _listMode ? 'Grid view' : 'List view',
            onPressed: () => setState(() => _listMode = !_listMode),
            icon: Icon(
              _listMode ? Icons.grid_view_outlined : Icons.view_list_outlined,
              size: 19,
            ),
          ),
      ],
    );
    final create = actions(page['actions'], primary: true);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 8,
      children: [
        if (width > 620)
          Row(
            children: [
              Expanded(child: heading),
              create,
            ],
          )
        else ...[
          heading,
          if (!snapshot) create,
        ],
        if (subtitle.isNotEmpty)
          if (subtitle.length > 180 || subtitle.split('\n').length > 3)
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              title: Text(
                subtitle,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 13, color: scheme.onSurfaceVariant),
              ),
              children: [SelectableText(subtitle)],
            )
          else
            Text(
              subtitle,
              style: TextStyle(fontSize: 13, color: scheme.onSurfaceVariant),
            ),
        if (stats.isNotEmpty)
          Wrap(
            spacing: 10,
            runSpacing: 8,
            children: [
              for (final stat in stats)
                Container(
                  width: (width - 10 * (count - 1)) / count,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 14,
                    vertical: 10,
                  ),
                  decoration: BoxDecoration(
                    color: Color.alphaBlend(
                      accent.withValues(alpha: .045),
                      scheme.surfaceContainerLow,
                    ),
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(
                      color: scheme.outlineVariant.withValues(alpha: .48),
                    ),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        stat['detail'],
                        style: TextStyle(
                          fontSize: 12,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                      Text(
                        stat['title'],
                        style: TextStyle(
                          fontSize: 20,
                          fontWeight: FontWeight.w700,
                          color:
                              stat['title'] != '0' &&
                                  const [
                                    'Overdue',
                                    'Blocked',
                                    'Due',
                                  ].contains(stat['detail'])
                              ? scheme.error
                              : scheme.onSurface,
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        if (!snapshot && views.isNotEmpty)
          Wrap(
            spacing: 5,
            children: [
              for (final (index, view) in views.indexed)
                ChoiceChip(
                  label: Text(view),
                  selected: page['view'] == view,
                  showCheckmark: false,
                  visualDensity: VisualDensity.compact,
                  selectedColor: accent.withValues(alpha: .18),
                  onSelected: pending
                      ? null
                      : (_) => load(
                          action: {
                            'id': project,
                            'op': index < 7 ? 'view' : 'open',
                          },
                          view: view,
                        ),
                ),
            ],
          ),
      ],
    );
  }

  Widget _sectionTitle(String name, int count) {
    final scheme = Theme.of(context).colorScheme;
    final color = switch (name) {
      'Needs attention' || 'Ready to resolve' => scheme.error,
      'Doing' || 'Suggested next' => Colors.lightBlue,
      'Review' => Colors.amber,
      'Backlog' => scheme.outline,
      _ => accent,
    };
    return Padding(
      padding: const EdgeInsets.only(top: 14, bottom: 10),
      child: Row(
        children: [
          Icon(Icons.circle, size: 8, color: color),
          const SizedBox(width: 8),
          Flexible(
            child: Text(
              name,
              style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 15),
            ),
          ),
          const SizedBox(width: 8),
          DecoratedBox(
            decoration: BoxDecoration(
              color: color.withValues(alpha: .14),
              borderRadius: BorderRadius.circular(8),
            ),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
              child: Text(
                '$count',
                style: const TextStyle(
                  fontWeight: FontWeight.w600,
                  fontSize: 12,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _desktopGroup(Json g, double width, {bool grid = false}) {
    final rows = maps(g['rows']).where(matches).toList();
    if (rows.isEmpty && search.isNotEmpty) {
      return const SizedBox.shrink();
    }
    final columns = grid ? (width / 310).floor().clamp(1, 5) : 1;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        InkWell(
          onTap: () => toggleLane(g['name']),
          child: _sectionTitle(g['name'], rows.length),
        ),
        if (collapsed.contains(g['name']))
          const SizedBox.shrink()
        else if (columns > 1)
          Wrap(
            spacing: 12,
            children: [
              for (final r in rows)
                SizedBox(
                  width: (width - (columns - 1) * 12) / columns,
                  child: record(r, g['name']),
                ),
            ],
          )
        else
          for (final r in rows) record(r, g['name']),
      ],
    );
  }

  Widget _desktopBoard(List<Json> groups, double width, double height) {
    final scheme = Theme.of(context).colorScheme;
    final laneWidth = math.max(
      258.0 * NativeLayout.of(context, width).scale.clamp(1.0, 1.65),
      (width - (groups.length - 1) * 12) / groups.length,
    );
    Widget lane(Json g) {
      final rows = maps(g['rows']).where(matches).toList();
      return DragTarget<Json>(
        onWillAcceptWithDetails: (_) =>
            !snapshot && !pending && g['drop'] != null,
        onAcceptWithDetails: (d) =>
            load(action: {...d.data, 'op': 'move', 'key': g['drop']}),
        builder: (context, candidates, rejected) => Container(
          width: laneWidth,
          padding: const EdgeInsets.symmetric(horizontal: 9),
          decoration: BoxDecoration(
            gradient: boardStyle == 0 || candidates.isNotEmpty
                ? null
                : LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: [
                      Color.alphaBlend(
                        (boardStyle == 1 ? accent : scheme.tertiary).withValues(
                          alpha: .18,
                        ),
                        scheme.surface,
                      ),
                      scheme.surfaceContainerLow,
                    ],
                  ),
            color: candidates.isEmpty
                ? scheme.surfaceContainerLow
                : accent.withValues(alpha: .13),
            borderRadius: BorderRadius.circular(14),
            border: Border.all(
              color: candidates.isEmpty
                  ? scheme.outlineVariant.withValues(alpha: .5)
                  : accent,
            ),
          ),
          child: Column(
            children: [
              InkWell(
                onTap: () => toggleLane(g['name']),
                child: _sectionTitle(g['name'], rows.length),
              ),
              if (!collapsed.contains(g['name']))
                Expanded(
                  child: KeyedSubtree(
                    key: _laneFrame.putIfAbsent(g['name'], () => GlobalKey()),
                    child: ListView.builder(
                      controller: _laneScroll.putIfAbsent(
                        g['name'],
                        () => ScrollController(),
                      ),
                      key: PageStorageKey('board.$project.${g['name']}'),
                      primary: false,
                      itemCount: rows.length,
                      itemBuilder: (context, i) {
                        final anchor = rows[i]['rename']?['item'];
                        if (anchor == null || g['drop'] == null) {
                          return record(rows[i], g['name']);
                        }
                        return DragTarget<Json>(
                          key: ValueKey(anchor),
                          onWillAcceptWithDetails: (d) =>
                              !snapshot && !pending && d.data['item'] != anchor,
                          onAcceptWithDetails: (d) => load(
                            action: {...d.data, 'op': 'move', 'key': g['drop']},
                            values: {'before': anchor},
                          ),
                          builder: (_, incoming, _) => Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: [
                              AnimatedContainer(
                                duration: _prefMotion(120),
                                height: incoming.isEmpty ? 0 : 5,
                                color: accent,
                              ),
                              record(rows[i], g['name']),
                            ],
                          ),
                        );
                      },
                    ),
                  ),
                ),
            ],
          ),
        ),
      );
    }

    return Listener(
      onPointerUp: (_) => _stopBoardEdge(),
      onPointerCancel: (_) => _stopBoardEdge(),
      onPointerMove: (e) {
        if (_edgeTimer != null) {
          _dragAt = e.position;
        }
      },
      child: SizedBox(
        key: _boardFrame,
        height: math.max(380.0, height - 255),
        child: Scrollbar(
          controller: _boardScroll,
          thumbVisibility: true,
          notificationPredicate: (n) => n.metrics.axis == Axis.horizontal,
          child: SingleChildScrollView(
            controller: _boardScroll,
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.only(bottom: 15),
            child: Row(
              spacing: 12,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: groups.map(lane).toList(),
            ),
          ),
        ),
      ),
    );
  }

  final inspectorWidths = <String, double>{};
  final inspectorSelection = <String, String>{};
  final inspectorIndex = <String, int>{};
  String get _inspectionView => '${page['layout']}/$tab';
  String get _selectionView =>
      sha256.convert(utf8.encode('$_inspectionView/$project')).toString();
  String? _taskIdentity(Json row) {
    if (room.widget.name != 'projects') {
      return null;
    }
    if (row['taskKey'] is String) {
      return row['taskKey'];
    }
    final rename = row['rename'];
    if (rename == null || row['priority'] == null || rename['item'] == null) {
      return null;
    }
    return sha256
        .convert(utf8.encode('project-task/${rename['id']}/${rename['item']}'))
        .toString();
  }

  void _closeInspector() {
    setState(() {
      inspectorSelection.remove(_selectionView);
      inspectorIndex.remove(_selectionView);
      if (_editing?.endsWith('/inspector') == true) {
        _editing = null;
      }
    });
    unawaited(persistLayout());
  }

  Future<void> _inspectTask(Json task) async {
    final id = _taskIdentity(task);
    if (id == null || pending || !live) {
      return;
    }
    if (windowsClient) {
      setState(() {
        inspectorSelection[_selectionView] = id;
        if (inspectorSelection.length > 64) {
          inspectorSelection.remove(inspectorSelection.keys.first);
        }
      });
      unawaited(persistLayout());
      return;
    }
    final origin = page;
    final result = await showModalBottomSheet<Json>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (ctx) => ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(ctx).height * .76,
        ),
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
          children: [
            Text(
              task['title'] ?? 'Task',
              style: Theme.of(ctx).textTheme.titleLarge,
            ),
            if ((task['tag'] ?? '') != '') Text(task['tag']),
            if ((task['detail'] ?? '') != '')
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 12),
                child: SelectableText(task['detail']),
              ),
            if (!snapshot)
              for (final action in maps(task['actions']))
                ListTile(
                  title: Text(action['label']),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => Navigator.pop(ctx, action),
                ),
          ],
        ),
      ),
    );
    if (result != null && live && origin == page && !snapshot && !pending) {
      await load(action: result);
    }
  }

  Widget _inspectionPanel(Json task) {
    final rename = snapshot && !editableCache ? null : task['rename'] as Json?;
    final detail = task['detail'] as String? ?? '';
    final title = Text(
      task['title'] ?? 'Task',
      style: Theme.of(context).textTheme.titleLarge,
    );
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.escape): _closeInspector,
        if (rename != null)
          const SingleActivator(LogicalKeyboardKey.f2): () => setState(() {
            _editing = '${rename['id']}/${rename['item']}/inspector';
          }),
      },
      child: Material(
        color: Theme.of(context).colorScheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(16),
        child: Column(
          children: [
            ListTile(
              title: const Text('Task details'),
              trailing: IconButton(
                tooltip: 'Close details',
                onPressed: _closeInspector,
                icon: const Icon(Icons.close),
              ),
            ),
            const Divider(height: 1),
            Expanded(
              child: ListView(
                key: PageStorageKey('task/${_taskIdentity(task)}'),
                padding: const EdgeInsets.all(16),
                children: [
                  if (task['tag'] != null)
                    Text(
                      task['tag'],
                      style: Theme.of(context).textTheme.labelMedium,
                    ),
                  if (rename != null)
                    _editableTitle(task, rename, 'inspector', title)
                  else
                    title,
                  if (detail.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 12),
                      child: SelectableText(detail),
                    ),
                  if (rename != null && task['priority'] != null)
                    taskTools(task, rename),
                  if (!snapshot)
                    for (final action in maps(task['actions']))
                      ListTile(
                        contentPadding: EdgeInsets.zero,
                        title: Text(action['label']),
                        trailing: const Icon(Icons.chevron_right),
                        enabled: !pending,
                        onTap: pending ? null : () => load(action: action),
                      ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _projectWorkspace(List<Json> groups) {
    if (room.widget.name != 'projects') {
      return _desktopWorkspace(groups);
    }
    final view = _selectionView;
    final chosen = inspectorSelection[view];
    final cards = chosen == null
        ? <Json>[]
        : groups
              .expand((g) => maps(g['rows']))
              .where((r) => _taskIdentity(r) != null)
              .toList();
    final index = cards.indexWhere((r) => _taskIdentity(r) == chosen);
    Json? task;
    if (index >= 0) {
      task = cards[index];
      inspectorIndex[view] = index;
    } else if (cards.isNotEmpty &&
        inspectorIndex.containsKey(view) &&
        search.isEmpty) {
      final neighbor = inspectorIndex[view]!.clamp(0, cards.length - 1);
      task = cards[neighbor];
      inspectorSelection[view] = _taskIdentity(task)!;
      inspectorIndex[view] = neighbor;
    }
    final selected = task;
    return LayoutBuilder(
      builder: (ctx, box) {
        final layout = NativeLayout.of(ctx, box.maxWidth);
        final narrow = layout.panes == 1;
        final scale = math.max(1.0, layout.scale);
        final total = box.maxWidth;
        final minBoard = 316.0 * scale, minDetail = 300.0 * scale;
        final split = !narrow && selected != null;
        final right = split
            ? (inspectorWidths[_inspectionView] ?? 360.0 * scale)
                  .clamp(
                    minDetail,
                    math.min(total - 20 - minBoard, 680.0 * scale),
                  )
                  .toDouble()
            : 0.0;
        final left = split ? total - 20 - right : total;
        return CallbackShortcuts(
          bindings: {
            if (selected != null)
              const SingleActivator(LogicalKeyboardKey.escape): _closeInspector,
          },
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(
                width: narrow && selected != null ? 0 : left,
                child: Offstage(
                  offstage: narrow && selected != null,
                  child: OverflowBox(
                    alignment: AlignmentDirectional.topStart,
                    minWidth: left,
                    maxWidth: left,
                    child: NativePaneWidth(
                      width: left,
                      child: _desktopWorkspace(groups),
                    ),
                  ),
                ),
              ),
              if (split)
                SizedBox(
                  width: 20,
                  child: PaneDivider(
                    value: left,
                    minimum: minBoard,
                    maximum: total - 20 - minDetail,
                    label: 'Board and task detail width',
                    changed: (v) => setState(
                      () => inspectorWidths[_inspectionView] = total - 20 - v,
                    ),
                    finished: () => unawaited(persistLayout()),
                    reset: () {
                      setState(() => inspectorWidths.remove(_inspectionView));
                      unawaited(persistLayout());
                    },
                  ),
                ),
              if (selected != null)
                SizedBox(
                  key: const ValueKey('project-inspector'),
                  width: narrow ? total : right,
                  child: NativePaneWidth(
                    width: narrow ? total : right,
                    child: _inspectionPanel(selected),
                  ),
                ),
            ],
          ),
        );
      },
    );
  }

  Widget _desktopWorkspace(List<Json> groups) {
    if (page.isEmpty) {
      return const SizedBox.shrink();
    }
    final board = page['layout'] == 'Board';
    final calendar = page['layout'] == 'Calendar';
    final canGrid =
        project.isEmpty || const ['Team', 'Knowledge'].contains(page['layout']);
    final grid = canGrid && !_listMode;
    final shown = groups
        .where(
          (g) => !calendar || selectedDay.isEmpty || selectedDay == g['name'],
        )
        .toList();
    final emptySearch =
        search.isNotEmpty && !shown.any((g) => maps(g['rows']).any(matches));
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.f5): () => load(),
        const SingleActivator(LogicalKeyboardKey.escape): () {
          if (filter.text.isNotEmpty) {
            _clearFind();
          }
          if (_composing) {
            _toggleCapture();
          }
        },
      },
      child: Focus(
        autofocus: true,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 20),
          child: LayoutBuilder(
            builder: (context, box) {
              final width = box.maxWidth;
              final split = calendar && width > 790;
              final sidebar = math.min(width * .4, 440.0);
              final schedule = _ProjectCalendar(
                groups,
                selectedDay,
                (date) => setState(() => selectedDay = date),
              );
              final results = [
                if (groups.isEmpty || emptySearch)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 32),
                    child: Text(
                      emptySearch ? 'No matches in this view' : page['empty'],
                      textAlign: TextAlign.center,
                    ),
                  ),
                if (board && groups.isNotEmpty)
                  _desktopBoard(groups, width, box.maxHeight)
                else
                  for (final g in shown)
                    _desktopGroup(
                      g,
                      split ? width - sidebar - 16 : width,
                      grid: grid,
                    ),
              ];
              return Column(
                children: [
                  if (room.widget.name != 'projects')
                    TextField(
                      controller: filter,
                      decoration: const InputDecoration(
                        hintText: 'Find in this view',
                        prefixIcon: Icon(Icons.search),
                      ),
                      onChanged: (v) =>
                          setState(() => search = v.toLowerCase()),
                    ),
                  if (search.isNotEmpty && room.widget.name == 'projects')
                    Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: InputChip(
                        label: Text(search),
                        onDeleted: _clearFind,
                      ),
                    ),
                  Expanded(
                    child: ListView(
                      key: PageStorageKey('$tab.$project.${page['view']}'),
                      padding: const EdgeInsets.only(bottom: 28),
                      children: [
                        if (room.widget.name == 'forecasts' &&
                            tab == 'Open' &&
                            project.isEmpty)
                          _CityWeather(room),
                        _desktopHeader(width),
                        const SizedBox(height: 10),
                        if (split)
                          Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              SizedBox(width: sidebar, child: schedule),
                              const SizedBox(width: 16),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: results,
                                ),
                              ),
                            ],
                          )
                        else ...[
                          if (calendar) schedule,
                          ...results,
                        ],
                      ],
                    ),
                  ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }

  Widget hero() {
    final stats = maps(page['stats']);
    final scheme = Theme.of(context).colorScheme;
    return Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Color.alphaBlend(accent.withValues(alpha: .17), scheme.surface),
            scheme.surfaceContainer,
          ],
        ),
        border: Border.all(color: accent.withValues(alpha: .16)),
        borderRadius: BorderRadius.circular(24),
      ),
      child: WorkspaceArt(
        app: 'projects',
        feature: true,
        accent: accent,
        radius: 20,
        child: LayoutBuilder(
          builder: (context, size) {
            final layout = NativeLayout.of(context, size.maxWidth);
            final heading = Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(widget.tabs[tab], color: accent, size: 27),
                const SizedBox(height: 12),
                Text(
                  page['title'],
                  style: Theme.of(context).textTheme.headlineSmall
                      ?.copyWith(fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 6),
                Text(
                  page['sub'],
                  style: TextStyle(color: scheme.onSurfaceVariant),
                ),
                const SizedBox(height: 12),
                actions(page['actions'], primary: true),
              ],
            );
            final summary = LayoutBuilder(
              builder: (context, bounds) => Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final n in stats)
                    Container(
                      width: layout.effectiveWidth < 250
                          ? bounds.maxWidth
                          : (bounds.maxWidth - 8) / 2,
                      padding: const EdgeInsets.all(11),
                      decoration: BoxDecoration(
                        color: scheme.surface.withValues(alpha: .48),
                        borderRadius: BorderRadius.circular(15),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            n['title'],
                            style: const TextStyle(
                              fontSize: 21,
                              fontWeight: FontWeight.bold,
                            ),
                          ),
                          Text(
                            n['detail'],
                            style: Theme.of(context).textTheme.bodySmall,
                          ),
                        ],
                      ),
                    ),
                ],
              ),
            );
            if (layout.effectiveWidth > 730) {
              return Row(
                children: [
                  Expanded(child: heading),
                  const SizedBox(width: 26),
                  SizedBox(width: 330, child: summary),
                ],
              );
            }
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [heading, const SizedBox(height: 18), summary],
            );
          },
        ),
      ),
    );
  }

  bool matches(Json r) => [
    r['title'],
    r['tag'],
    r['detail'],
  ].join(' ').toLowerCase().contains(search);
  Widget record(Json r, String groupName) {
    final rename = snapshot && !editableCache ? null : r['rename'] as Json?;
    final editing =
        rename != null &&
        _editing == '${rename['id']}/${rename['item'] ?? ''}/$groupName';
    final title = Text(
      r['title'],
      style: TextStyle(
        fontSize: windowsClient ? 15 : 17,
        fontWeight: FontWeight.w600,
        decoration: r['stage'] == 'Done' ? TextDecoration.lineThrough : null,
      ),
    );
    final tone = switch (r['tone']) {
      'Sky' => Colors.lightBlueAccent,
      'Gold' => Colors.amberAccent,
      'Rose' => Colors.pinkAccent,
      'Violet' => Colors.deepPurpleAccent,
      _ => accent,
    };
    final description = r['detail'] as String? ?? '';
    final progress = (r['progress'] as num?)?.toDouble();
    final offset = (r['offset'] as num? ?? 0).toDouble();
    final children = <Widget>[
      if (r['tag'] != null)
        Text(
          r['tag'],
          style: TextStyle(
            color: Theme.of(context).brightness == Brightness.dark
                ? tone
                : Color.alphaBlend(Colors.black38, tone),
            fontSize: 12,
            fontWeight: FontWeight.w600,
          ),
        ),
      if (rename != null)
        _editableTitle(r, rename, groupName, title)
      else
        title,
      if (rename != null && r['priority'] != null) taskTools(r, rename),
      if (progress != null)
        LayoutBuilder(
          builder: (ctx, b) => Stack(
            children: [
              Container(
                height: 8,
                decoration: BoxDecoration(
                  color: tone.withValues(alpha: .11),
                  borderRadius: BorderRadius.circular(10),
                ),
              ),
              Padding(
                padding: EdgeInsets.only(left: offset * b.maxWidth),
                child: Container(
                  height: 8,
                  width: progress * b.maxWidth,
                  decoration: BoxDecoration(
                    color: tone,
                    borderRadius: BorderRadius.circular(10),
                  ),
                ),
              ),
            ],
          ),
        ),
      if (description.length > 180)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          childrenPadding: const EdgeInsets.only(bottom: 10),
          title: Text(
            description,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: Theme.of(context).textTheme.bodyMedium,
          ),
          children: [
            Align(
              alignment: AlignmentDirectional.centerStart,
              child: SelectableText(description),
            ),
          ],
        )
      else if (description.isNotEmpty)
        Text(description),
      if (r['actions'] != null) actions(r['actions']),
    ];
    final available = maps(r['actions']);
    final direct =
        windowsClient &&
        !snapshot &&
        !pending &&
        available.isNotEmpty &&
        const [
          'item',
          'open',
          'revise',
          'review',
          'resolve',
        ].contains(available.first['op']);
    final content = Padding(
      padding: denseBoard && page["layout"] == "Board"
          ? const EdgeInsets.all(5)
          : windowsClient
          ? const EdgeInsets.fromLTRB(14, 12, 14, 8)
          : const EdgeInsets.fromLTRB(16, 14, 16, 10),
      child: LayoutBuilder(
        builder: (ctx, b) {
          if (windowsClient && b.maxWidth > 640) {
            final hasActions = !snapshot && available.isNotEmpty;
            final titleCount = r['tag'] == null ? 1 : 2;
            final detailEnd = children.length - (r['actions'] == null ? 0 : 1);
            return Row(
              spacing: 16,
              children: [
                Expanded(
                  flex: 4,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    spacing: 4,
                    children: children.take(titleCount).toList(),
                  ),
                ),
                Expanded(
                  flex: 6,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    spacing: 6,
                    children: children.sublist(titleCount, detailEnd),
                  ),
                ),
                if (hasActions)
                  SizedBox(
                    width: 172,
                    child: Align(
                      alignment: Alignment.centerRight,
                      child: children.last,
                    ),
                  ),
              ],
            );
          }
          if (page['layout'] == 'Table' && b.maxWidth > 730) {
            return Row(
              children: [
                for (final item in children)
                  Expanded(
                    child: Padding(
                      padding: const EdgeInsets.only(right: 9),
                      child: item,
                    ),
                  ),
              ],
            );
          }
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: 6,
            children: children,
          );
        },
      ),
    );
    final inspectable = _taskIdentity(r) != null;
    final inspecting =
        windowsClient &&
        inspectable &&
        inspectorSelection[_selectionView] == _taskIdentity(r);
    final card = Card(
      color: inspecting
          ? Theme.of(context).colorScheme.secondaryContainer
          : null,
      clipBehavior: windowsClient ? Clip.antiAlias : null,
      shape: windowsClient
          ? RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(12),
              side: BorderSide(color: tone.withValues(alpha: .22)),
            )
          : null,
      margin: const EdgeInsets.only(bottom: 9),
      child: direct || inspectable
          ? InkWell(
              hoverColor: tone.withValues(alpha: .07),
              onTap: pending
                  ? null
                  : () => inspectable
                        ? _inspectTask(r)
                        : load(action: available.first),
              child: content,
            )
          : content,
    );
    if (editing || snapshot || available.isEmpty || r['drag'] != true) {
      return card;
    }
    final data = maps(r['actions']).first;
    final feedback = Material(
      borderRadius: BorderRadius.circular(16),
      child: SizedBox(
        width: 220,
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Text(r['title'], maxLines: 2),
        ),
      ),
    );
    if (windowsClient) {
      return MouseRegion(
        cursor: SystemMouseCursors.grab,
        child: Draggable<Json>(
          onDragUpdate: _dragBoard,
          onDragEnd: (_) => _stopBoardEdge(),
          onDraggableCanceled: (_, _) => _stopBoardEdge(),
          onDragCompleted: _stopBoardEdge,
          data: data,
          feedback: feedback,
          childWhenDragging: Opacity(opacity: .4, child: card),
          child: card,
        ),
      );
    }
    return LongPressDraggable<Json>(
      data: data,
      feedback: feedback,
      child: card,
    );
  }

  Widget group(Json group) {
    final rows = maps(group['rows']).where(matches);
    final content = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        InkWell(
          onTap: () => toggleLane(group['name']),
          child: _sectionTitle(group['name'], rows.length),
        ),
        if (!collapsed.contains(group['name']))
          for (final row in rows) record(row, group['name']),
      ],
    );
    if (group['drop'] == null) {
      return content;
    }
    return DragTarget<Json>(
      onAcceptWithDetails: (details) =>
          load(action: {...details.data, 'op': 'move', 'key': group['drop']}),
      builder: (context, candidates, rejected) => Container(
        width: 270,
        margin: const EdgeInsets.only(right: 10),
        constraints: const BoxConstraints(minHeight: 240),
        decoration: BoxDecoration(
          color: candidates.isEmpty
              ? Colors.transparent
              : accent.withValues(alpha: .12),
          borderRadius: BorderRadius.circular(15),
        ),
        child: content,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final target = _destination;
    final tabNames = widget.tabs.keys.toList();
    final groups = maps(page['groups']);
    final views = page['views'] as List? ?? const [];
    final content = SafeArea(
      child: Column(
        children: [
          if (pending) const LinearProgressIndicator(),
          if (unsent.isNotEmpty)
            ListTile(
              title: Text('${unsent.length} pending edits'),
              subtitle: Text(
                editableCache && unsent.first['action']['id'] == project
                    ? unsent.first['values'].toString()
                    : 'Open the original project to review.',
                maxLines: 2,
              ),
              trailing: Wrap(
                children: [
                  TextButton(
                    onPressed: pending || snapshot || !editableCache
                        ? null
                        : retryPending,
                    child: const Text('Retry'),
                  ),
                  IconButton(
                    tooltip: 'Discard this edit',
                    icon: const Icon(Icons.delete_outline),
                    onPressed: () async {
                      if (await confirm(
                            context,
                            'Discard pending edit?',
                            'Remove this unsent change from this device?',
                            proceed: 'Discard',
                          ) &&
                          live) {
                        setState(() => unsent.removeAt(0));
                        await storePending();
                      }
                    },
                  ),
                ],
              ),
            ),
          if (selectedTasks.isNotEmpty) bulkActions(),
          AnimatedSize(
            duration: _prefMotion(160),
            alignment: Alignment.topCenter,
            child: target != null && _composing
                ? _composer(target)
                : const SizedBox(width: double.infinity),
          ),
          if (snapshot)
            ListTile(
              leading: const Icon(Icons.cloud_off),
              title: const Text('Offline · Last saved project view'),
              subtitle: Text(
                'Saved $saved · Private task edits stay on this device until access is refreshed.',
              ),
              trailing: TextButton(
                onPressed: pending ? null : () => load(),
                child: const Text('Reconnect'),
              ),
            ),
          if (error.isNotEmpty)
            ListTile(
              title: Text(
                error,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
              trailing: TextButton(
                onPressed: () => load(),
                child: const Text('Refresh'),
              ),
            ),
          Expanded(
            child: windowsClient
                ? _projectWorkspace(groups)
                : Center(
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 1390),
                      child: RefreshIndicator(
                        onRefresh: () => load(),
                        child: ListView(
                          key: PageStorageKey('$tab.$project.${page['view']}'),
                          physics: const AlwaysScrollableScrollPhysics(),
                          padding: const EdgeInsets.all(16),
                          children: [
                            if (room.widget.name == 'forecasts' &&
                                tab == 'Open' &&
                                project.isEmpty)
                              _CityWeather(room),
                            if (page.isNotEmpty) ...[
                              if (!snapshot && project.isNotEmpty)
                                Align(
                                  alignment: AlignmentDirectional.centerStart,
                                  child: TextButton.icon(
                                    onPressed: () => load(destination: tab),
                                    icon: const Icon(Icons.arrow_back),
                                    label: Text(tab),
                                  ),
                                ),
                              hero(),
                              if (!snapshot && views.isNotEmpty)
                                SingleChildScrollView(
                                  scrollDirection: Axis.horizontal,
                                  padding: const EdgeInsets.symmetric(
                                    vertical: 12,
                                  ),
                                  child: Row(
                                    spacing: 7,
                                    children: [
                                      for (final v in views)
                                        ChoiceChip(
                                          label: Text(v),
                                          showCheckmark: false,
                                          selected: page['view'] == v,
                                          onSelected: (_) => load(
                                            action: {
                                              'id': project,
                                              'op': views.indexOf(v) < 7
                                                  ? 'view'
                                                  : 'open',
                                            },
                                            view: v,
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                              const SizedBox(height: 10),
                              if (room.widget.name != 'projects')
                                Row(
                                  children: [
                                    Expanded(
                                      child: TextField(
                                        controller: filter,
                                        decoration: const InputDecoration(
                                          hintText: 'Find in this view',
                                          prefixIcon: Icon(Icons.search),
                                        ),
                                        onChanged: (v) => setState(
                                          () => search = v.toLowerCase(),
                                        ),
                                      ),
                                    ),
                                    IconButton(
                                      tooltip: 'Refresh',
                                      onPressed: pending ? null : () => load(),
                                      icon: const Icon(Icons.refresh),
                                    ),
                                  ],
                                ),
                              if (groups.isEmpty)
                                Padding(
                                  padding: const EdgeInsets.all(28),
                                  child: Text(
                                    page['empty'],
                                    textAlign: TextAlign.center,
                                  ),
                                ),
                              if (page['layout'] == 'Calendar')
                                _ProjectCalendar(
                                  groups,
                                  selectedDay,
                                  (date) => setState(() => selectedDay = date),
                                ),
                              if (page['layout'] == 'Board')
                                SingleChildScrollView(
                                  scrollDirection: Axis.horizontal,
                                  child: Row(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: groups.map(group).toList(),
                                  ),
                                )
                              else
                                for (final g in groups)
                                  if (selectedDay == '' ||
                                      page['layout'] != 'Calendar' ||
                                      selectedDay == g['name'])
                                    group(g),
                            ],
                          ],
                        ),
                      ),
                    ),
                  ),
          ),
        ],
      ),
    );
    if (room.widget.name == 'forecasts') {
      return WorkLabPanel(
        room: room,
        filters: widget.tabs,
        selected: tab,
        onSelected: (name) => load(destination: name),
        onBack: () {
          if (project.isEmpty) return false;
          unawaited(load(destination: tab));
          return true;
        },
        child: content,
      );
    }
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (popped, result) {
        if (!snapshot && !popped && project.isNotEmpty) {
          unawaited(load(destination: tab));
        }
      },
      child: CallbackShortcuts(
        bindings: {
          if (_composing)
            const SingleActivator(LogicalKeyboardKey.escape): _toggleCapture,
          if (target != null)
            const SingleActivator(LogicalKeyboardKey.keyN, control: true): () {
              if (!_composing) {
                _toggleCapture();
              } else {
                _captureFocus.requestFocus();
              }
            },
        },
        child: workspacePage(
          workspace: 'projects',
          appBar: AppBar(
            automaticallyImplyLeading: false,
            title: Text(room.widget.title),
            bottom: appUpdate(context),
            actions: [
              if (target != null)
                IconButton.filledTonal(
                  tooltip: _composing
                      ? 'Close quick entry'
                      : target['id'] == 'new'
                      ? 'Add project'
                      : 'Add task',
                  onPressed: _toggleCapture,
                  icon: AnimatedRotation(
                    turns: _composing ? .125 : 0,
                    duration: _prefMotion(170),
                    child: const Icon(Icons.add),
                  ),
                ),
              if (room.widget.name == 'projects' && page['layout'] == 'Board')
                PopupMenuButton<int>(
                  tooltip: 'Board background',
                  icon: const Icon(Icons.palette_outlined),
                  initialValue: boardStyle,
                  onSelected: (v) {
                    setState(() => boardStyle = v);
                    unawaited(persistLayout());
                  },
                  itemBuilder: (_) => [
                    for (final (i, x) in [
                      'Plain',
                      'Project tint',
                      'Soft contrast',
                    ].indexed)
                      PopupMenuItem(value: i, child: Text(x)),
                  ],
                ),
              if (room.widget.name == 'projects' && page['layout'] == 'Board')
                IconButton(
                  tooltip: denseBoard ? 'Comfortable board' : 'Compact board',
                  onPressed: () {
                    setState(() => denseBoard = !denseBoard);
                    unawaited(persistLayout());
                  },
                  icon: Icon(
                    denseBoard
                        ? Icons.view_agenda_outlined
                        : Icons.density_small,
                  ),
                ),
              if (room.widget.name == 'projects')
                IconButton(
                  tooltip: 'Refresh',
                  onPressed: pending ? null : () => load(),
                  icon: const Icon(Icons.refresh_rounded, size: 20),
                ),
              ...appActions(context),
            ],
          ),
          bottomNavigationBar: appDock(
            room.widget.exit,
            snapshot && !windowsClient
                ? null
                : NavigationBar(
                    selectedIndex: tabNames.indexOf(tab),
                    onDestinationSelected: (i) =>
                        load(destination: tabNames[i]),
                    destinations: [
                      for (final k in tabNames)
                        NavigationDestination(
                          enabled: !snapshot,
                          icon: Icon(widget.tabs[k]),
                          label: k,
                        ),
                    ],
                  ),
          ),
          body: content,
        ),
      ),
    );
  }
}

class _PlanEditor extends StatefulWidget {
  const _PlanEditor(
    this.data, {
    this.focusApi,
    this.simple = false,
    this.draft,
    this.failure = '',
  });
  final bool simple;
  final Json? draft;
  final String failure;
  final LedgerApi? focusApi;
  final Json data;
  @override
  State<_PlanEditor> createState() => _PlanEditorState();
}

class _PlanEditorState extends State<_PlanEditor> {
  late final controls = (widget.data['form'] as List).cast<Json>();
  late final Json values = {
    for (final f in controls) f['key']: f['value'],
    ...?widget.draft,
  };
  static const _basic = {'title', 'stage', 'due', 'priority'};
  void _save() => Navigator.pop(context, values);
  Widget field(Json f) {
    final key = f['key'], kind = f['kind'];
    final options = (f['options'] as List? ?? const []).cast<String>();
    final decoration = InputDecoration(
      labelText: f['label'],
      alignLabelWithHint: true,
    );
    if (kind == 'hidden') {
      return const SizedBox.shrink();
    }
    if (kind == 'select') {
      return DropdownButtonFormField<String>(
        initialValue: options.contains(values[key]) ? values[key] : null,
        isExpanded: true,
        decoration: decoration,
        items: [
          for (final option in options)
            DropdownMenuItem(
              value: option,
              child: Text(
                option.isEmpty
                    ? f['blank'] ?? 'None'
                    : f['names']?[option] ?? option,
                overflow: TextOverflow.ellipsis,
              ),
            ),
        ],
        onChanged: (v) {
          setState(() => values[key] = v ?? '');
        },
      );
    }
    if (kind == 'date' || kind == 'time') {
      return InkWell(
        onTap: () async {
          if (kind == 'date') {
            final next = await showDatePicker(
              context: context,
              firstDate: DateTime(1900),
              lastDate: DateTime(2200, 12, 31),
              initialDate: DateTime.tryParse(values[key]) ?? DateTime.now(),
            );
            if (mounted && next != null) {
              setState(
                () => values[key] = DateFormat('yyyy-MM-dd', 'en').format(next),
              );
            }
          } else {
            final next = await showTimePicker(
              context: context,
              initialTime: TimeOfDay.now(),
            );
            if (mounted && next != null) {
              setState(
                () => values[key] =
                    '${next.hour.toString().padLeft(2, '0')}:${next.minute.toString().padLeft(2, '0')}',
              );
            }
          }
        },
        child: InputDecorator(
          decoration: decoration.copyWith(
            suffixIcon: IconButton(
              tooltip: 'Clear',
              onPressed: () => setState(() => values[key] = ''),
              icon: const Icon(Icons.close, size: 17),
            ),
          ),
          child: Text(values[key] == '' ? 'Choose' : values[key]),
        ),
      );
    }
    return TextFormField(
      autofocus: widget.simple && key == 'title',
      textInputAction: widget.simple && key == 'title'
          ? TextInputAction.done
          : null,
      onFieldSubmitted: widget.simple && key == 'title' ? (_) => _save() : null,
      initialValue: values[key],
      decoration: decoration,
      onChanged: (v) {
        values[key] = v;
        if (['weekdays', 'workWeek', 'holidays', 'interval'].contains(key)) {
          setState(() {});
        }
      },
      minLines: kind == 'memo' ? 3 : 1,
      maxLines: kind == 'memo' ? 8 : 1,
      keyboardType: kind == 'number' ? TextInputType.number : null,
    );
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: Text(widget.data['title']),
    content: SizedBox(
      width: 490,
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 14,
          children: [
            if (widget.data['note'] != null) Text(widget.data['note']),
            if (widget.failure.isNotEmpty)
              Text(
                widget.failure,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            for (final f in controls)
              if (!widget.simple || _basic.contains(f['key'])) field(f),
            if (widget.simple)
              ExpansionTile(
                title: const Text('More details'),
                tilePadding: EdgeInsets.zero,
                maintainState: true,
                initiallyExpanded: widget.draft != null,
                children: [
                  for (final f in controls)
                    if (!_basic.contains(f['key']))
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 7),
                        child: field(f),
                      ),
                ],
              ),
            if (values['repeat'] != null && values['repeat'] != 'Never')
              Text(
                'Next dates · ${projectRepeatPreview(values, DateTime.now()).join(" · ")}',
              ),
            if (widget.focusApi != null)
              ListTile(
                leading: const Icon(Icons.library_music_outlined),
                title: const Text('Focus music'),
                subtitle: Text(
                  values['_localMusic']?['name'] ??
                      'Choose an album, playlist or song',
                ),
                onTap: () async {
                  try {
                    final v = await chooseFocusMusic(context, widget.focusApi!);
                    if (mounted && v != null) {
                      setState(() => values['_localMusic'] = v);
                    }
                  } catch (e) {
                    if (context.mounted) {
                      notice(context, reason(e));
                    }
                  }
                },
              ),
          ],
        ),
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('Cancel'),
      ),
      FilledButton(
        onPressed: () => Navigator.pop(context, values),
        child: const Text('Save'),
      ),
    ],
  );
}

class _ProjectCalendar extends StatefulWidget {
  const _ProjectCalendar(this.groups, this.day, this.select);
  final Iterable<Json> groups;
  final String day;
  final ValueChanged<String> select;
  @override
  State<_ProjectCalendar> createState() => _ProjectCalendarState();
}

class _ProjectCalendarState extends State<_ProjectCalendar> {
  String? selected;
  @override
  Widget build(BuildContext context) {
    final totals = <String, int>{
      for (final g in widget.groups)
        if (DateTime.tryParse(g['name']) != null)
          g['name'] as String: (g['rows'] as List).length,
    };
    final current = DateFormat('yyyy-MM', 'en').format(DateTime.now());
    final months = {
      current,
      ...totals.keys.map((date) => date.substring(0, 7)),
    }.toList()..sort();
    final month = months.contains(selected)
        ? selected!
        : months.firstWhere(
            (m) =>
                m.compareTo(current) >= 0 &&
                totals.keys.any((d) => d.startsWith(m)),
            orElse: () => months.first,
          );
    final first = DateTime.parse('$month-01');
    final count = DateTime(first.year, first.month + 1, 0).day;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(10),
        child: Column(
          children: [
            Row(
              children: [
                Expanded(
                  child: DropdownButton<String>(
                    value: month,
                    isExpanded: true,
                    items: [
                      for (final m in months)
                        DropdownMenuItem(
                          value: m,
                          child: Text(
                            DateFormat(
                              'MMMM yyyy',
                              'en',
                            ).format(DateTime.parse('$m-01')),
                          ),
                        ),
                    ],
                    onChanged: (v) {
                      setState(() => selected = v);
                      widget.select('');
                    },
                  ),
                ),
                TextButton(
                  onPressed: widget.day.isEmpty
                      ? null
                      : () => widget.select(''),
                  child: const Text('All dates'),
                ),
              ],
            ),
            Row(
              children: [
                for (final d in [
                  'Mon',
                  'Tue',
                  'Wed',
                  'Thu',
                  'Fri',
                  'Sat',
                  'Sun',
                ])
                  Expanded(
                    child: Center(child: Text(d, style: muted)),
                  ),
              ],
            ),
            const SizedBox(height: 8),
            GridView.builder(
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: 7,
                mainAxisExtent: 48,
                mainAxisSpacing: 3,
                crossAxisSpacing: 3,
              ),
              itemCount: first.weekday - 1 + count,
              itemBuilder: (_, i) {
                final n = i - first.weekday + 2;
                if (n < 1) {
                  return const SizedBox.shrink();
                }
                final day = '$month-${n.toString().padLeft(2, "0")}';
                final has = totals.containsKey(day), active = day == widget.day;
                return Material(
                  borderRadius: BorderRadius.circular(12),
                  color: has
                      ? mint.withValues(alpha: active ? .35 : .10)
                      : Colors.transparent,
                  child: InkWell(
                    borderRadius: BorderRadius.circular(12),
                    onTap: has ? () => widget.select(active ? '' : day) : null,
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Text('$n', style: has ? null : muted),
                          if (has)
                            Text(
                              '${totals[day]}',
                              style: TextStyle(
                                color: mint,
                                fontSize: 12,
                                fontWeight: FontWeight.bold,
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

/// Parse only explicit, unambiguous tokens. The original input stays in the
/// controller, so removing a chip is reversible and does not move the caret.
Json parseProjectLine(
  String raw,
  DateTime local,
  List<Json> targets, {
  Set<String> literal = const {},
  String? explicitProject,
  String zone = 'UTC',
}) {
  final values = <String, dynamic>{};
  final chips = <String, dynamic>{};
  final words = <String, String>{};
  final source = raw.trim();
  if (source.startsWith('\\')) {
    return {
      'values': {'title': source.substring(1)},
      'chips': chips,
    };
  }
  var title = source;
  String? problem;
  void take(String key, RegExp expression, String? Function(RegExpMatch) read) {
    if (literal.contains(key)) {
      return;
    }
    final hits = expression.allMatches(title).toList();
    if (hits.length > 1) {
      problem = 'Choose one $key or use a leading backslash for literal text.';
      return;
    }
    if (hits.isEmpty) {
      return;
    }
    final match = hits.single;
    words[key] = match[0]!;
    final value = read(match);
    if (value == null) {
      return;
    }
    values[key] = value;
    chips[key] = value;
    title = title.replaceRange(match.start, match.end, ' ');
  }

  take(
    'due',
    RegExp(
      r'(?<!\S)(today|tomorrow|\d{4}-\d{2}-\d{2})(?!\S)',
      caseSensitive: false,
    ),
    (m) {
      final word = m[1]!.toLowerCase();
      final day = word == 'today' || word == 'tomorrow'
          ? DateTime(
              local.year,
              local.month,
              local.day + (word == 'today' ? 0 : 1),
            )
          : DateTime.tryParse(word);
      if (day == null || word.contains('-') && _healthDate(day) != word) {
        problem = 'Check the due date.';
        return null;
      }
      return _healthDate(day);
    },
  );
  take(
    'dueTime',
    RegExp(
      r'(?<!\S)at\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?(?!\S)',
      caseSensitive: false,
    ),
    (m) {
      int hour = int.parse(m[1]!), minute = int.parse(m[2] ?? '0');
      final am = m[3]?.toLowerCase();
      if (minute > 59 ||
          hour > 23 ||
          am != null && (hour < 1 || hour > 12) ||
          am == null && m[2] == null) {
        problem = 'Use 5pm or 17:00 for the time.';
        return null;
      }
      if (am != null) {
        hour = hour % 12 + (am == 'pm' ? 12 : 0);
      }
      values['dueZone'] = zone;
      values['due'] ??= _healthDate(local);
      chips['due'] = values['due'];
      return _minuteLabel(hour * 60 + minute);
    },
  );
  take(
    'priority',
    RegExp(r'(?<!\S)!(high|normal|urgent|low)(?!\S)', caseSensitive: false),
    (m) => titleCase(m[1]!.toLowerCase()),
  );
  Json? project;
  take('project', RegExp(r'(?<!\S)#(?:"([^"]+)"|(\S+))'), (m) {
    final name = (m[1] ?? m[2]!).toLowerCase();
    final matches = targets
        .where(
          (p) =>
              p['label']
                  .toString()
                  .replaceFirst(' · Shared', '')
                  .toLowerCase() ==
              name,
        )
        .toList();
    if (explicitProject != null) {
      final chosen = targets
          .where((t) => t['id'] == explicitProject)
          .firstOrNull;
      if (chosen != null) {
        project = chosen;
        return chosen['label'];
      }
    }
    if (matches.length != 1) {
      problem = 'Choose an exact, accessible project. Remove the tag if the name is ambiguous.';
      return null;
    }
    project = matches.single;
    return project!['label'];
  });
  values.remove('project');
  values['title'] = title.replaceAll(RegExp(r'\s+'), ' ').trim();
  return {
    'values': values,
    'chips': chips,
    'words': words,
    'target': ?project,
    'problem': ?problem,
  };
}

List<String> projectRepeatPreview(Json v, DateTime now) {
  final mode = v['repeat'];
  if (mode == null || mode == 'Never') {
    return [];
  }
  final days = v['weekdays'] as String? ?? '';
  final work = v['workWeek'] as String? ?? '';
  final holidays = (v['holidays'] as String? ?? '')
      .split(RegExp(r'[,\s]+'))
      .toSet();
  final interval = int.tryParse(v['interval'] ?? '') ?? 0;
  if (mode == 'Selected weekdays' && days.isEmpty ||
      mode == 'After completion' && interval < 1) {
    return [];
  }
  final today = DateTime(now.year, now.month, now.day);
  var date = DateTime.tryParse(v['due'] ?? '') ?? today;
  final anchor = date.day;
  bool valid(DateTime at, String mask) =>
      mask.contains('${at.weekday}') && !holidays.contains(_healthDate(at));
  final out = <String>[];
  for (int i = 0; i < 3; i++) {
    final after = date.isAfter(today) ? date : today;
    if (mode == 'After completion') {
      final base = i == 0 ? today : date;
      date = DateTime(base.year, base.month, base.day + interval);
    } else if (mode == 'Monthly' || mode == 'Last working day') {
      var found = false;
      for (var m = 0; m < 120; m++) {
        var d = DateTime(after.year, after.month + m + 1, 0);
        if (mode == 'Monthly') {
          d = DateTime(d.year, d.month, math.min(d.day, anchor));
        } else {
          final month = d.month;
          while (d.month == month && !valid(d, work.isEmpty ? '12345' : work)) {
            d = DateTime(d.year, d.month, d.day - 1);
          }
          if (d.month != month) {
            continue;
          }
        }
        if (d.isAfter(after)) {
          date = d;
          found = true;
          break;
        }
      }
      if (!found) {
        return [];
      }
    } else {
      final mask = mode == 'Weekly'
          ? '${date.weekday}'
          : mode == 'Daily'
          ? '1234567'
          : mode == 'Selected weekdays'
          ? days
          : work.isEmpty
          ? '12345'
          : work;
      var found = false;
      for (int n = 1; n <= 3000; n++) {
        final d = DateTime(after.year, after.month, after.day + n);
        if ((mode == 'Daily' || mode == 'Weekly')
            ? mask.contains('${d.weekday}')
            : valid(d, mask)) {
          date = d;
          found = true;
          break;
        }
      }
      if (!found) {
        return [];
      }
    }
    out.add(_healthDate(date));
  }
  return out;
}

extension _ProjectQuickTools on _PlanWorkspaceState {
  Widget taskTools(Json task, Json rename) {
    final action = <String, dynamic>{...rename, 'op': 'inline'};
    final children = rows(task['children']);
    final id = rename['item'];
    final chosen = selectedTasks.contains(id);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(
          spacing: 4,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            if (project.isNotEmpty)
              IconButton(
                visualDensity: VisualDensity.compact,
                tooltip: chosen ? 'Unselect task' : 'Select task',
                icon: Icon(
                  chosen ? Icons.check_box : Icons.check_box_outline_blank,
                  size: 18,
                ),
                onPressed: pending
                    ? null
                    : () => changeTaskSelection(() {
                        if (chosen) {
                          selectedTasks.remove(id);
                        } else {
                          selectedTasks.add(id);
                        }
                      }),
              ),
            ActionChip(
              visualDensity: VisualDensity.compact,
              avatar: const Icon(Icons.event_outlined, size: 15),
              label: Text(
                task['due'] == null
                    ? 'Due'
                    : '${task['due']} ${task['dueTime'] ?? ''}',
              ),
              onPressed: pending
                  ? null
                  : () async {
                      final result = await showDialog<Json>(
                        context: context,
                        builder: (_) => _PlanEditor({
                          'title': 'Deadline',
                          'form': [
                            <String, dynamic>{
                              'key': 'due',
                              'kind': 'date',
                              'label': 'Due date',
                              'value': task['due'] ?? '',
                            },
                            <String, dynamic>{
                              'key': 'dueTime',
                              'kind': 'time',
                              'label': 'Optional time',
                              'value': task['dueTime'] ?? '',
                            },
                            <String, dynamic>{
                              'key': 'dueZone',
                              'kind': 'text',
                              'label': 'Time zone',
                              'value': task['dueZone'] ?? projectZone,
                            },
                          ],
                        }),
                      );
                      if (result != null && live) {
                        await _inline(action, result, () {});
                      }
                    },
            ),
            PopupMenuButton<String>(
              tooltip: 'Set priority',
              onSelected: (v) => _inline(action, {'priority': v}, () {}),
              itemBuilder: (_) => [
                for (final p in ['Low', 'Normal', 'High', 'Urgent'])
                  PopupMenuItem(value: p, child: Text(p)),
              ],
              child: Padding(
                padding: const EdgeInsets.all(8),
                child: Text('${task['priority']} ▾'),
              ),
            ),
            PopupMenuButton<String>(
              tooltip: 'Set stage',
              onSelected: (v) => _inline(
                {...action, 'op': 'stage', 'originalStage': task['stage']},
                {'stage': v},
                () {},
              ),
              itemBuilder: (_) => [
                for (final s in ['Backlog', 'Ready', 'Doing', 'Review', 'Done'])
                  PopupMenuItem(value: s, child: Text(s)),
              ],
              child: Padding(
                padding: const EdgeInsets.all(8),
                child: Text('${task['stage']} ▾'),
              ),
            ),
          ],
        ),
        if (children.isNotEmpty)
          ExpansionTile(
            dense: true,
            tilePadding: EdgeInsets.zero,
            title: Text(
              '${children.where((v) => v['done'] == true).length} / ${children.length} subtasks',
            ),
            children: [
              for (final child in children)
                ListTile(
                  dense: true,
                  title: Text(child['title']),
                  leading: Icon(
                    child['done'] == true
                        ? Icons.check_circle
                        : Icons.radio_button_unchecked,
                  ),
                ),
            ],
          ),
      ],
    );
  }

  Widget bulkActions() {
    final current = maps(page['targets'])
        .where((v) => v['id'] == project)
        .firstOrNull;
    Future<void> change(String key, String value) async {
      if (current == null || selectedTasks.isEmpty) {
        return;
      }
      await _inline(
        {...current, 'op': 'bulk'},
        {'items': selectedTasks.join(','), key: value},
        () {},
      );
    }

    return Wrap(
      spacing: 8,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        Text('${selectedTasks.length} selected'),
        PopupMenuButton<String>(
          enabled: !pending && current != null,
          onSelected: (p) => change('priority', p),
          itemBuilder: (_) => [
            for (final p in ['Low', 'Normal', 'High', 'Urgent'])
              PopupMenuItem(value: p, child: Text(p)),
          ],
          child: const Padding(
            padding: EdgeInsets.all(8),
            child: Text('Priority ▾'),
          ),
        ),
        PopupMenuButton<String>(
          enabled: !pending && current != null,
          onSelected: (s) => change('stage', s),
          itemBuilder: (_) => [
            for (final s in ['Backlog', 'Ready', 'Doing', 'Review', 'Done'])
              PopupMenuItem(value: s, child: Text(s)),
          ],
          child: const Padding(
            padding: EdgeInsets.all(8),
            child: Text('Stage ▾'),
          ),
        ),
        IconButton(
          tooltip: 'Clear selection',
          onPressed: () => changeTaskSelection(selectedTasks.clear),
          icon: const Icon(Icons.close),
        ),
      ],
    );
  }
}

// Per 20 ms tick. Stay still in the centre and accelerate toward either edge.
double projectEdgeSpeed(double pointer, double extent) {
  if (extent <= 0 || !pointer.isFinite || !extent.isFinite) {
    return 0;
  }
  final band = math.min(64.0, extent / 3);
  final proximity = math.min(pointer, extent - pointer);
  if (proximity >= band) {
    return 0;
  }
  final strength = (1 - proximity / band).clamp(0.0, 1.0);
  return (pointer < extent / 2 ? -1 : 1) *
      (2 + 16 * strength * strength).toDouble();
}
