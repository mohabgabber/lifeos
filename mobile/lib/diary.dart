part of 'main.dart';

class _DiaryHome extends StatefulWidget {
  const _DiaryHome({required this.room, required this.api, required this.exit});
  final ModuleSession room;
  final LedgerApi api;
  final VoidCallback exit;
  @override
  State<_DiaryHome> createState() => _DiaryHomeState();
}

// A day is its own stable local-date bucket. Travelling or changing time
// zones must never split one day into several cards.
Map<String, List<Json>> diaryDays(Iterable<Json> items) {
  final unique = {for (final entry in items) entry['id']: entry};
  final sorted = unique.values.toList()
    ..sort((a, b) {
      final order = (b['day'] as String).compareTo(a['day']);
      if (order != 0) return order;
      return (b['at'] as int).compareTo(a['at']);
    });
  final days = <String, List<Json>>{};
  for (final item in sorted) {
    (days[item['day']] ??= []).add(item);
  }
  return days;
}

List<Json> _diaryMedia(Json item) => rows(item['media']).toList();
String _diaryClock(Json item) =>
    DateFormat.jm().format(DateTime.fromMillisecondsSinceEpoch(item['at']));
String _diaryTitle(String day) {
  final date = DateTime.parse(day);
  if (DateUtils.isSameDay(date, DateTime.now())) return 'Today';
  if (DateUtils.isSameDay(date, DateUtils.addDaysToDate(DateTime.now(), -1))) {
    return 'Yesterday';
  }
  return DateFormat('EEEE').format(date);
}

String _diaryPreview(Json entry) {
  for (final text in [entry['title'], entry['text'], entry['transcript']]) {
    if (text is String && text.trim().isNotEmpty) {
      return text.trim().replaceAll(RegExp(r'\s+'), ' ');
    }
  }
  if (_diaryMedia(entry).any(_diaryVoice)) {
    return 'Voice note';
  }
  if (_diaryMedia(entry).isNotEmpty) return 'Photo';
  return rows(entry['refs']).firstOrNull?['title'] ?? 'Linked moment';
}

Json _diaryPayload(Json entry) => {
  if (entry['id'] != null) 'id': entry['id'],
  if (entry['version'] != null) 'version': entry['version'],
  for (final key in ['title', 'document', 'draft'])
    if (entry[key] != null) key: entry[key],
  for (final k in ['day', 'at', 'text', 'transcript', 'refs']) k: entry[k],
  'media': [for (final m in _diaryMedia(entry)) m['id']],
};
bool _diaryVoice(Json media) =>
    const {'audio/wav', 'audio/ogg'}.contains(media['mime']);

Future<Uint8List> _diaryBytes(ModuleSession room, Json media) async {
  final result = await room.call('media', {'id': media['id']});
  if (result['mime'] != media['mime'] &&
      !(_diaryVoice(result) && _diaryVoice(media))) {
    throw const ApiFailure('Attachment changed. Reload Journal.');
  }
  return compute(base64Decode, result['bytes'] as String);
}

// Encoding pending media may outlive a widget. Order commits and reads
// across editor instances for this account. The key never includes plaintext.
String diaryDraftKey(String origin, String member) =>
    'diary.v1.${sha256.convert(utf8.encode(jsonEncode([origin, member])))}';

class _DiaryDraftStore {
  static final _writes = <String, Future<void>>{};
  static Future<String?> read(String key) async {
    await _writes[key];
    return LedgerApi.storage.read(key: key);
  }

  static Future<void> commit(String key, Future<void> Function() task) {
    final previous = _writes[key] ?? Future<void>.value();
    final result = previous.then((_) => task());
    // Keep one failed write from blocking subsequent recovery attempts.
    final queue = result.catchError((Object _) {});
    _writes[key] = queue;
    unawaited(
      queue.whenComplete(() {
        if (identical(_writes[key], queue)) _writes.remove(key);
      }),
    );
    return result;
  }
}

class _DiaryHomeState extends State<_DiaryHome> {
  final _items = <String, Json>{};
  final _pending = <String>{};
  final _failed = <String>{};
  final _editorKey = GlobalKey<_DiaryEditorState>();
  String? day;
  String search = '';
  bool searching = false;
  final folded = <String>{};
  final appearance = Json.from(_diaryDefault);
  late final origin = widget.api.origin;
  late final member = room.grant['member'] as String? ?? '';
  late final token = widget.api.token;
  late final draftKey = diaryDraftKey(origin, member);
  bool hasDraft = false;
  Future<void> detectDraft() async {
    try {
      final stored = await _DiaryDraftStore.read(draftKey);
      if (valid && (stored != null) != hasDraft) {
        setState(() => hasDraft = stored != null);
      }
    } catch (_) {
      // Opening the editor reports a storage failure without overwriting it.
    }
  }

  Future<void> allDays() async {
    while (valid &&
        more.isNotEmpty &&
        !busy &&
        error.isEmpty &&
        draft == null) {
      final prior = more;
      await load(next: true);
      if (prior == more) break;
    }
  }

  Future<void> calendar() async {
    await allDays();
    if (!mounted || !valid) return;
    final dates = diaryDays(_items.values).keys.toList();
    if (dates.isEmpty) {
      notice(context, 'Your calendar starts with the first entry.');
      return;
    }
    var cursor = DateTime.parse(day ?? dates.first);
    final pick = await showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (_, draw) {
          final first = DateTime(cursor.year, cursor.month);
          final days = DateUtils.getDaysInMonth(first.year, first.month);
          return AlertDialog(
            insetPadding: const EdgeInsets.symmetric(horizontal: 12),
            contentPadding: const EdgeInsets.all(12),
            content: SizedBox(
              width: 340,
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Row(
                      children: [
                        IconButton(
                          onPressed: () => draw(
                            () =>
                                cursor = DateTime(first.year, first.month - 1),
                          ),
                          tooltip: 'Previous month',
                          icon: const Icon(Icons.chevron_left),
                        ),
                        Expanded(
                          child: Text(
                            DateFormat.yMMMM().format(first),
                            textAlign: TextAlign.center,
                          ),
                        ),
                        IconButton(
                          onPressed: () => draw(
                            () =>
                                cursor = DateTime(first.year, first.month + 1),
                          ),
                          tooltip: 'Next month',
                          icon: const Icon(Icons.chevron_right),
                        ),
                      ],
                    ),
                    Row(
                      children: [
                        for (final name in ['M', 'T', 'W', 'T', 'F', 'S', 'S'])
                          Expanded(
                            child: Center(child: Text(name, style: muted)),
                          ),
                      ],
                    ),
                    gap(8),
                    GridView.builder(
                      shrinkWrap: true,
                      physics: const NeverScrollableScrollPhysics(),
                      itemCount: days + first.weekday - 1,
                      gridDelegate:
                          const SliverGridDelegateWithFixedCrossAxisCount(
                            crossAxisCount: 7,
                            mainAxisExtent: 48,
                          ),
                      itemBuilder: (_, i) {
                        final num = i + 2 - first.weekday;
                        if (num < 1) return const SizedBox.shrink();
                        final key = _healthDate(
                          DateTime(first.year, first.month, num),
                        );
                        final marked = dates.contains(key);
                        return InkWell(
                          onTap: marked ? () => Navigator.pop(ctx, key) : null,
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              Text(
                                '$num',
                                style: TextStyle(
                                  color: marked
                                      ? Theme.of(ctx).colorScheme.primary
                                      : Theme.of(ctx).disabledColor,
                                ),
                              ),
                              gap(3),
                              if (marked)
                                CircleAvatar(
                                  radius: 2.5,
                                  backgroundColor: Theme.of(ctx)
                                      .colorScheme
                                      .primary,
                                ),
                            ],
                          ),
                        );
                      },
                    ),
                  ],
                ),
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Close'),
              ),
            ],
          );
        },
      ),
    );
    if (pick != null && valid) {
      setState(() {
        searching = false;
        search = '';
        day = pick;
      });
    }
  }

  String more = '', error = '';
  Json? draft;
  bool busy = false;
  ModuleSession get room => widget.room;
  bool get valid =>
      mounted &&
      room.active &&
      member.isNotEmpty &&
      room.grant['member'] == member &&
      widget.api.origin == origin &&
      widget.api.token == token;
  @override
  void initState() {
    super.initState();
    if (valid) {
      unawaited(detectDraft());
      unawaited(load());
    }
  }

  Future<void> load({bool next = false}) async {
    if (busy || draft != null) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final result = await room.call('list', {if (next) 'cursor': more});
      if (!valid) return;
      setState(() {
        if (!next) {
          _items.clear();
          if (result['appearance'] is Map) {
            appearance.addAll(result['appearance']);
          }
        }
        for (final entry in rows(result['items'])) {
          _items[entry['id']] = entry;
        }
        more = result['nextCursor'] ?? '';
        if (!next && draft == null) day = null;
      });
    } catch (e) {
      if (valid) setState(() => error = reason(e));
    } finally {
      if (valid) setState(() => busy = false);
    }
  }

  Future<void> _speech(Json item, {bool retry = false}) async {
    final id = item['id'] as String;
    if (!_pending.add(id)) return;
    setState(() => _failed.remove(id));
    bool current() => valid && _items[id]?['version'] == item['version'];
    try {
      final text = <String>[];
      for (final media in _diaryMedia(item).where(_diaryVoice)) {
        for (int i = 0; i < 120; i++) {
          if (!current()) return;
          final result = await room.call('transcribe', {
            'id': media['id'],
            if (retry && i == 0) 'retry': true,
          });
          if (!current()) return;
          if (result['status'] == 'ready' &&
              (result['text'] ?? '').trim().isNotEmpty) {
            text.add(result['text'].trim());
            break;
          }
          if (!['queued', 'working'].contains(result['status']) || i == 119) {
            throw const ApiFailure('Transcript unavailable');
          }
          await Future<void>.delayed(const Duration(seconds: 3));
        }
      }
      if (!current() || text.isEmpty) return;
      if (draft?['id'] == id) {
        // Keep any edits in progress intact. Saving the draft rechecks the job.
        return;
      }
      // The server joins ready transcripts on read. Avoid overwriting newer edits.
      setState(() => _items[id] = {...item, 'transcript': text.join('\n\n')});
    } on Object {
      if (current()) _failed.add(id);
    } finally {
      _pending.remove(id);
      if (valid) setState(() {});
    }
  }

  Future<void> _compose([Json? entry]) async {
    if (!valid || draft != null || busy) return;
    DiaryPlayback.stopAll();
    Json? local;
    try {
      final saved = await _DiaryDraftStore.read(draftKey);
      if (saved != null) local = jsonDecode(saved) as Json;
    } catch (e) {
      if (mounted) notice(context, 'Your local draft could not be read.');
      return;
    }
    if (!mounted || !valid || draft != null) return;
    if (local != null) {
      if (!await confirm(
        context,
        'Continue your draft?',
        'A private draft on this device is waiting to sync. Open it to save or discard your changes.',
        proceed: 'Resume',
      )) {
        return;
      }
      if (!mounted || !valid) return;
      entry = local;
    }
    final now = DateTime.now();
    setState(() {
      search = '';
      searching = false;
      draft =
          (entry == null ? null : jsonDecode(jsonEncode(entry)) as Json) ??
          {
            'day': _healthDate(now),
            'at': now.millisecondsSinceEpoch,
            'text': '',
            'transcript': '',
            'refs': <Json>[],
            'media': <Json>[],
          };
      day = draft!['day'];
    });
  }

  void _closeEditor([Json? saved]) {
    final edited = draft?['id'];
    unawaited(detectDraft());
    setState(() {
      draft = null;
      if (saved != null) _items[saved['id']] = saved;
      if (!_items.values.any((v) => v['day'] == day)) day = null;
    });
    final item = saved ?? _items[edited];
    if (item != null &&
        (item['transcript'] ?? '') == '' &&
        _diaryMedia(item).any(_diaryVoice)) {
      unawaited(_speech(item));
    }
  }

  Future<void> _remove(Json item) async {
    if (!await confirm(
          context,
          'Delete this entry?',
          'Its text, photos and voice recording will also be deleted.',
          proceed: 'Delete',
        ) ||
        !valid) {
      return;
    }
    await room.run(() async {
      await room.call('erase', {'id': item['id'], 'version': item['version']});
      if (valid) {
        setState(() {
          _items.remove(item['id']);
          if (!_items.values.any((v) => v['day'] == day)) day = null;
        });
      }
    });
    if (mounted && valid && room.error.isNotEmpty) notice(context, room.error);
  }

  void back() {
    if (draft != null) {
      _editorKey.currentState?.cancel();
    } else if (day != null) {
      setState(() => day = null);
    } else {
      widget.exit();
    }
  }

  @override
  Widget build(BuildContext context) {
    if (draft != null) {
      return PopScope(
        canPop: false,
        onPopInvokedWithResult: (popped, _) {
          if (!popped) back();
        },
        child: Scaffold(
          body: _DiaryEditor(
            key: _editorKey,
            room: room,
            entry: draft!,
            onClose: _closeEditor,
            appearance: appearance,
            draftKey: draftKey,
          ),
        ),
      );
    }
    final days = diaryDays(
      _items.values.where(
        (e) =>
            search.isEmpty ||
            ['day', 'title', 'text', 'transcript'].any(
              (k) => (e[k] ?? '').toString().toLowerCase().contains(search),
            ),
      ),
    );
    final selected = day ?? days.keys.firstOrNull;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) back();
      },
      child: workspacePage(
        appBar: AppBar(
          automaticallyImplyLeading: false,
          title: const Text(
            'Journal',
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          actions: [
            if (draft == null)
              PopupMenuButton<String>(
                tooltip: 'Journal options',
                onSelected: (v) {
                  if (v == 'lock') unawaited(room.lock());
                  if (v == 'pin') unawaited(room.pin());
                  if (v == 'refresh') unawaited(load());
                },
                itemBuilder: (_) => [
                  const PopupMenuItem(value: 'refresh', child: Text('Refresh')),
                  const PopupMenuItem(value: 'pin', child: Text('Journal PIN')),
                  if (room.grant['pinEnabled'] == true)
                    const PopupMenuItem(
                      value: 'lock',
                      child: Text('Lock Journal'),
                    ),
                ],
              ),
            ...appActions(context),
          ],
        ),
        bottomNavigationBar: appDock(widget.exit),
        body: SafeArea(
          top: false,
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1180),
              child: LayoutBuilder(
                builder: (ctx, bounds) {
                  final split = bounds.maxWidth >= 820;
                  final wall = _wall(days, split ? selected : null, split);
                  final pane = selected != null
                      ? _page(selected, days[selected] ?? [], split)
                      : null;
                  if (!split) return day == null ? wall : pane ?? wall;
                  return Row(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      SizedBox(
                        width: (bounds.maxWidth * .34).clamp(290.0, 390.0),
                        child: wall,
                      ),
                      const VerticalDivider(width: 1),
                      Expanded(
                        child:
                            pane ??
                            (busy || error.isNotEmpty
                                ? const SizedBox.shrink()
                                : _empty()),
                      ),
                    ],
                  );
                },
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _empty() => Center(
    child: Padding(
      padding: const EdgeInsets.all(28),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(
            Icons.auto_stories_outlined,
            color: Theme.of(context).colorScheme.primary,
            size: 50,
          ),
          gap(18),
          Text('Your first day', style: headline, textAlign: TextAlign.center),
          gap(10),
          Text(
            'Start with a sentence, a photo or a voice note.',
            style: muted,
            textAlign: TextAlign.center,
          ),
          gap(20),
          FilledButton.icon(
            onPressed: _compose,
            icon: const Icon(Icons.edit_outlined),
            label: const Text('Write about today'),
          ),
        ],
      ),
    ),
  );
  Widget _wall(Map<String, List<Json>> days, String? selected, bool split) {
    final dates = days.keys.toList();
    final color = Theme.of(context).colorScheme;
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 14),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('My days', style: headline),
                    gap(3),
                    Row(
                      children: [
                        Icon(
                          Icons.lock_outline,
                          size: 14,
                          color: color.primary,
                        ),
                        gapX(5),
                        Text('Only you', style: muted),
                      ],
                    ),
                  ],
                ),
              ),
              IconButton(
                tooltip: 'Search journal',
                icon: Icon(searching ? Icons.close : Icons.search),
                onPressed: () {
                  setState(() {
                    searching = !searching;
                    search = '';
                  });
                  if (searching) unawaited(allDays());
                },
              ),
              IconButton(
                tooltip: 'Calendar',
                onPressed: busy ? null : calendar,
                icon: const Icon(Icons.calendar_month_outlined),
              ),
              IconButton.filled(
                tooltip: 'Add to today',
                onPressed: !busy && draft == null ? _compose : null,
                icon: const Icon(Icons.add_rounded),
                padding: const EdgeInsets.all(12),
              ),
            ],
          ),
        ),
        if (hasDraft)
          ListTile(
            leading: const Icon(Icons.edit_note_rounded),
            title: const Text('Continue local draft'),
            subtitle: const Text('Saved on this device'),
            onTap: busy ? null : _compose,
          ),
        if (searching)
          Padding(
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 14),
            child: TextField(
              autofocus: true,
              autocorrect: false,
              enableIMEPersonalizedLearning: false,
              enableSuggestions: false,
              decoration: const InputDecoration(
                hintText: 'Title, writing or transcript',
                prefixIcon: Icon(Icons.search),
              ),
              onChanged: (s) => setState(() {
                search = s.trim().toLowerCase();
                day = null;
              }),
            ),
          ),
        if (search.isNotEmpty && dates.isEmpty && !busy)
          const Padding(
            padding: EdgeInsets.all(16),
            child: Text('No entries match.'),
          ),
        if (busy) const LinearProgressIndicator(minHeight: 2),
        if (error.isNotEmpty)
          ListTile(
            title: Text(error),
            trailing: TextButton(
              onPressed: () => load(next: more.isNotEmpty),
              child: const Text('Retry'),
            ),
          ),
        if (dates.isEmpty && !busy && error.isEmpty && !split && search.isEmpty)
          Expanded(child: _empty())
        else
          Expanded(
            child: RefreshIndicator(
              onRefresh: () async {
                if (draft == null) await load();
              },
              child: ListView.builder(
                key: const PageStorageKey('diary-days'),
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsets.fromLTRB(14, 2, 14, 80),
                itemCount: dates.length + (more.isNotEmpty ? 1 : 0),
                itemBuilder: (ctx, i) {
                  if (i == dates.length) {
                    return TextButton(
                      onPressed: busy || draft != null
                          ? null
                          : () => load(next: true),
                      child: const Text('Earlier entries'),
                    );
                  }
                  final key = dates[i],
                      date = DateTime.parse(key),
                      items = days[key]!;
                  final chosen = key == selected;
                  final media = items.expand(_diaryMedia);
                  final count = items.length;
                  final thumb = media.where((m) => !_diaryVoice(m)).firstOrNull;
                  return Padding(
                    padding: const EdgeInsets.only(bottom: 10),
                    child: Material(
                      color: chosen
                          ? color.primaryContainer.withValues(alpha: .42)
                          : LifeSurfaces.of(ctx).canvas,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(18),
                        side: BorderSide(
                          color: chosen
                              ? color.primary.withValues(alpha: .6)
                              : color.outlineVariant.withValues(alpha: .32),
                        ),
                      ),
                      clipBehavior: Clip.antiAlias,
                      child: InkWell(
                        onTap: draft != null
                            ? null
                            : () => setState(() => day = key),
                        child: Padding(
                          padding: const EdgeInsets.all(16),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                _diaryTitle(key),
                                style: TextStyle(
                                  color: color.primary,
                                  fontSize: 21,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                              Text(
                                DateFormat.yMMMd().format(date),
                                style: muted,
                              ),
                              if (thumb != null)
                                _DiaryPhoto(
                                  key: ValueKey(thumb['id']),
                                  media: thumb,
                                  room: room,
                                  preview: true,
                                ),
                              gap(10),
                              Text(
                                _diaryPreview(items.first),
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(height: 1.4),
                              ),
                              gap(12),
                              Wrap(
                                spacing: 8,
                                runSpacing: 4,
                                crossAxisAlignment: WrapCrossAlignment.center,
                                children: [
                                  Text(
                                    count == 1 ? '1 entry' : '$count entries',
                                    style: muted,
                                  ),
                                  if (media.any(
                                    (m) => m['mime'].startsWith('image/'),
                                  ))
                                    Icon(
                                      Icons.image_outlined,
                                      size: 17,
                                      color: color.secondary,
                                    ),
                                  if (media.any(_diaryVoice))
                                    Icon(
                                      Icons.graphic_eq,
                                      size: 17,
                                      color: color.secondary,
                                    ),
                                  if (items.any(
                                    (e) => rows(e['refs']).isNotEmpty,
                                  ))
                                    Icon(
                                      Icons.link_rounded,
                                      size: 17,
                                      color: color.secondary,
                                    ),
                                ],
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  );
                },
              ),
            ),
          ),
      ],
    );
  }

  Widget _readBlocks(Json item) {
    final files = {for (final f in _diaryMedia(item)) f['id']: f};
    final items = <Widget>[];
    int count = 0;
    for (final b in rows(item['document']['blocks'])) {
      final kind = b['type'];
      if (kind != 'number') count = 0;
      final text = b['text'] ?? '';
      final marks = rows(b['marks']);
      if (kind == 'reference') {
        items.add(_DiaryLink(ref: rows(item['refs'])[b['reference']]));
      } else if (kind == 'divider') {
        items.add(const Divider(height: 32));
      } else if (b['media'] != null) {
        final content = <Widget>[];
        for (final id in b['media']) {
          final f = files[id];
          if (f == null) {
            content.add(const Text('Attachment unavailable'));
            continue;
          }
          if (_diaryVoice(f)) {
            content.add(
              DiaryPlayback(
                key: ValueKey(id),
                load: () => _diaryBytes(room, f),
                onPlay: () => widget.api.audioStrip.value?.close(),
              ),
            );
          } else {
            content.add(_DiaryPhoto(key: ValueKey(id), room: room, media: f));
          }
        }
        items.add(
          kind == 'gallery'
              ? LayoutBuilder(
                  builder: (_, box) => Wrap(
                    spacing: 8,
                    children: [
                      for (final c in content)
                        SizedBox(width: (box.maxWidth - 8) / 2, child: c),
                    ],
                  ),
                )
              : Column(children: content),
        );
      } else if (text.isNotEmpty) {
        final prefix = switch (kind) {
          'bullet' => '•  ',
          'number' => '${++count}.  ',
          'quote' => '❝  ',
          'check' => b['checked'] == true ? '☑  ' : '☐  ',
          _ => '',
        };
        items.add(
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (prefix.isNotEmpty)
                  Text(prefix, style: const TextStyle(fontSize: 18)),
                Expanded(
                  child: SelectableText.rich(
                    _diaryRich(
                      text,
                      marks,
                      TextStyle(
                        fontSize: kind == 'heading' ? 23 : 17,
                        height: 1.55,
                        fontWeight: kind == 'heading' ? FontWeight.bold : null,
                        fontStyle: kind == 'quote' ? FontStyle.italic : null,
                        decoration: b['checked'] == true
                            ? TextDecoration.lineThrough
                            : null,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
        for (final link in marks.where((m) => m['style'] == 'link')) {
          final url = Uri.tryParse(link['url']);
          if (url != null &&
              url.scheme == 'https' &&
              url.host.isNotEmpty &&
              url.userInfo.isEmpty) {
            items.add(
              TextButton.icon(
                icon: const Icon(Icons.open_in_new),
                label: Text(url.host),
                onPressed: () => links.launchUrl(
                  url,
                  mode: links.LaunchMode.externalApplication,
                ),
              ),
            );
          }
        }
      }
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: items,
    );
  }

  Widget _page(String key, List<Json> entries, bool split) {
    final date = DateTime.parse(key);
    final today = DateUtils.isSameDay(date, DateTime.now());
    final scheme = Theme.of(context).colorScheme;
    return ListView.builder(
      key: ValueKey('day/$key'),
      itemCount: entries.length + 1,
      padding: EdgeInsets.fromLTRB(split ? 28 : 16, 12, split ? 28 : 16, 88),
      itemBuilder: (ctx, i) {
        if (i == 0) {
          return Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (!split)
                  TextButton.icon(
                    onPressed: back,
                    icon: const Icon(Icons.arrow_back_rounded),
                    label: const Text('All days'),
                  ),
                Container(
                  clipBehavior: Clip.antiAlias,
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(22),
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: [
                        scheme.primaryContainer,
                        scheme.tertiaryContainer,
                      ],
                    ),
                  ),
                  child: Stack(
                    children: [
                      Positioned(
                        right: -16,
                        bottom: -26,
                        child: Transform.rotate(
                          angle: -.18,
                          child: Icon(
                            Icons.auto_stories_rounded,
                            size: 154,
                            color: scheme.onPrimaryContainer.withValues(
                              alpha: .07,
                            ),
                          ),
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.all(20),
                        child: Row(
                          children: [
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    _diaryTitle(key),
                                    style: headline.copyWith(
                                      color: scheme.onPrimaryContainer,
                                    ),
                                  ),
                                  gap(6),
                                  Text(
                                    DateFormat.yMMMMd().format(date),
                                    style: TextStyle(
                                      color: scheme.onPrimaryContainer,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            if (!split)
                              IconButton.filled(
                                tooltip: today ? 'New entry' : 'Add to today',
                                icon: const Icon(Icons.add_rounded),
                                onPressed: _compose,
                              ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          );
        }
        final item = entries[i - 1];
        final String id = item['id'],
            body = item['text'] ?? '',
            transcript = item['transcript'] ?? '';
        final photos = _diaryMedia(item)
            .where((m) => m['mime'].startsWith('image/'));
        final clips = _diaryMedia(item).where(_diaryVoice);
        return Container(
          key: ValueKey('$id/${item['version']}'),
          margin: const EdgeInsets.only(bottom: 14),
          padding: const EdgeInsets.fromLTRB(18, 8, 12, 18),
          decoration: BoxDecoration(
            color: LifeSurfaces.of(ctx).canvas,
            borderRadius: BorderRadius.circular(20),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Icon(
                    Icons.schedule_outlined,
                    size: 17,
                    color: scheme.primary,
                  ),
                  gapX(8),
                  Expanded(
                    child: Text(
                      _diaryClock(item),
                      style: TextStyle(
                        color: scheme.primary,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: folded.contains(id)
                        ? 'Expand entry'
                        : 'Collapse entry',
                    onPressed: () => setState(() {
                      if (!folded.add(id)) folded.remove(id);
                    }),
                    icon: Icon(
                      folded.contains(id)
                          ? Icons.expand_more
                          : Icons.expand_less,
                    ),
                  ),
                  IconButton(
                    tooltip: 'Open editor',
                    onPressed: () => _compose(item),
                    icon: const Icon(Icons.edit_outlined),
                  ),
                  PopupMenuButton<String>(
                    tooltip: 'Entry options',
                    onSelected: (v) {
                      if (v == 'edit') {
                        _compose(item);
                      } else {
                        unawaited(_remove(item));
                      }
                    },
                    itemBuilder: (_) => const [
                      PopupMenuItem(value: 'edit', child: Text('Edit entry')),
                      PopupMenuItem(
                        value: 'remove',
                        child: Text('Delete entry'),
                      ),
                    ],
                  ),
                ],
              ),
              if ((item['title'] ?? '').isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 6, bottom: 8),
                  child: Text(item['title'], style: headline),
                ),
              if (!folded.contains(id)) ...[
                if (item['document'] != null)
                  _readBlocks(item)
                else if (body.isNotEmpty)
                  SelectableText(
                    body,
                    style: const TextStyle(fontSize: 17, height: 1.55),
                  ),
                if (body.isNotEmpty) ...[
                  gap(12),
                  Align(
                    alignment: AlignmentDirectional.centerStart,
                    child: Listen(
                      api: widget.api,
                      app: 'diary',
                      source: id,
                      title: 'Journal · ${DateFormat.yMMMd().format(date)}',
                      text: body,
                      compact: true,
                      restricted: true,
                    ),
                  ),
                ],
                if (item["document"] == null)
                  for (final photo in photos)
                    _DiaryPhoto(
                      key: ValueKey(photo['id']),
                      room: room,
                      media: photo,
                    ),
                if (item["document"] == null)
                  for (final clip in clips)
                    DiaryPlayback(
                      key: ValueKey(clip['id']),
                      load: () => _diaryBytes(room, clip),
                      onPlay: () => widget.api.audioStrip.value?.close(),
                    ),
                if (transcript.isNotEmpty)
                  ExpansionTile(
                    tilePadding: EdgeInsets.zero,
                    title: const Text('Read transcript'),
                    childrenPadding: const EdgeInsets.only(bottom: 12),
                    expandedAlignment: AlignmentDirectional.centerStart,
                    children: [
                      SelectableText(
                        transcript,
                        style: const TextStyle(fontSize: 16, height: 1.55),
                      ),
                    ],
                  )
                else if (_pending.contains(id))
                  Padding(
                    padding: const EdgeInsets.only(top: 10),
                    child: Text('Transcribing on your server…', style: muted),
                  )
                else if (clips.isNotEmpty)
                  Align(
                    alignment: AlignmentDirectional.centerStart,
                    child: TextButton.icon(
                      onPressed: () => _speech(item, retry: true),
                      icon: const Icon(Icons.subtitles_outlined),
                      label: Text(
                        _failed.contains(id)
                            ? 'Retry transcript'
                            : 'Transcribe recording',
                      ),
                    ),
                  ),
                if (item['document'] == null)
                  for (final ref in rows(item['refs'])) _DiaryLink(ref: ref),
              ],
            ],
          ),
        );
      },
    );
  }
}

class _DiaryLink extends StatelessWidget {
  const _DiaryLink({required this.ref});
  final Json ref;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context).colorScheme;
    return Container(
      margin: const EdgeInsets.only(top: 10),
      decoration: BoxDecoration(
        color: theme.primary.withValues(alpha: .07),
        borderRadius: BorderRadius.circular(14),
      ),
      padding: const EdgeInsets.all(12),
      child: Row(
        children: [
          Icon(switch (ref['app']) {
            'music' => Icons.music_note_rounded,
            'cinema' => Icons.movie_outlined,
            'health' => Icons.favorite_outline,
            'location' => Icons.place_outlined,
            _ => Icons.wb_sunny_outlined,
          }, color: theme.primary),
          gapX(12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  ref['title'],
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                if ((ref['detail'] ?? '') != '')
                  Text(ref['detail'], style: muted),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _DiaryPhoto extends StatefulWidget {
  final bool preview;
  const _DiaryPhoto({
    this.preview = false,
    super.key,
    required this.media,
    required this.room,
    this.bytes,
  });
  final Json media;
  final ModuleSession room;
  final Uint8List? bytes;
  @override
  State<_DiaryPhoto> createState() => _DiaryPhotoState();
}

class _DiaryPhotoState extends State<_DiaryPhoto> {
  MemoryImage? image;
  bool failed = false, expanded = false;
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  Future<void> load() async {
    setState(() => failed = false);
    try {
      final data = widget.bytes ?? await _diaryBytes(widget.room, widget.media);
      if (mounted && widget.room.active) {
        setState(() => image = MemoryImage(data));
      }
    } on Object {
      if (mounted) setState(() => failed = true);
    }
  }

  @override
  void dispose() {
    image?.evict();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 10),
    child: Stack(
      children: [
        if (failed)
          TextButton.icon(
            onPressed: load,
            icon: const Icon(Icons.refresh),
            label: const Text('Reload photo'),
          )
        else if (image == null)
          const LinearProgressIndicator()
        else
          ClipRRect(
            borderRadius: BorderRadius.circular(16),
            child: InkWell(
              onTap: widget.preview
                  ? null
                  : () => setState(() => expanded = !expanded),
              child: Image(
                image: image!,
                width: double.infinity,
                height: widget.preview
                    ? 92
                    : expanded
                    ? null
                    : 210,
                fit: expanded ? BoxFit.contain : BoxFit.cover,
                errorBuilder: (_, _, _) =>
                    const Text('Could not display this photo.'),
              ),
            ),
          ),
      ],
    ),
  );
}

class _DiaryEditor extends StatefulWidget {
  const _DiaryEditor({
    super.key,
    required this.room,
    required this.entry,
    required this.onClose,
    required this.appearance,
    required this.draftKey,
  });
  final Json appearance;
  final String draftKey;
  final ModuleSession room;
  final Json entry;
  final void Function([Json? entry]) onClose;
  @override
  State<_DiaryEditor> createState() => _DiaryEditorState();
}

const _diaryThemes = <String, (Color, Color, Color)>{
  'Paper': (Color(0xfffaf9f5), Color(0xff282a29), Color(0xff1b6d62)),
  'Sepia': (Color(0xfff1e3cd), Color(0xff402e1e), Color(0xff964521)),
  'Midnight': (Color(0xff111925), Color(0xffe5ecf7), Color(0xffbcb3ff)),
  'Forest': (Color(0xff102722), Color(0xffe9f2e5), Color(0xff8eddaf)),
  'AMOLED': (Colors.black, Color(0xfff5f5f8), Color(0xffbbd7ff)),
};
const _diaryDefault = <String, dynamic>{
  'theme': 'Midnight',
  'font': 'Serif',
  'size': 19.0,
  'height': 1.65,
  'width': 730.0,
  'texture': false,
};
const _diaryCommands = <String, (String, IconData)>{
  'heading': ('Heading', Icons.title),
  'quote': ('Quote', Icons.format_quote),
  'list': ('Bulleted list', Icons.format_list_bulleted),
  'number': ('Numbered list', Icons.format_list_numbered),
  'check': ('Checklist', Icons.check_box_outlined),
  'image': ('Photograph', Icons.image_outlined),
  'gallery': ('Photo gallery', Icons.collections_outlined),
  'voice': ('Voice note', Icons.mic_none),
  'music': ('Music', Icons.music_note),
  'movie': ('Movie', Icons.theaters_outlined),
  'health': ('Health', Icons.favorite_border),
  'daily': ('Daily', Icons.wb_sunny_outlined),
  'location': ('Add a place', Icons.place_outlined),
  'divider': ('Divider', Icons.horizontal_rule),
  'time': ('Current time', Icons.schedule),
};
TextSpan _diaryRich(String text, List<Json> marks, TextStyle? style) {
  final offsets = <int>{0, text.length};
  for (final m in marks) {
    offsets.add(m['start']);
    offsets.add(m['end']);
  }
  final stops = offsets.toList()..sort();
  final pieces = <InlineSpan>[];
  for (int i = 0; i + 1 < stops.length; i++) {
    final at = stops[i];
    final selected = marks
        .where((m) => m['start'] <= at && m['end'] > at)
        .map((m) => m['style'])
        .toSet();
    pieces.add(
      TextSpan(
        text: text.substring(at, stops[i + 1]),
        style: TextStyle(
          fontWeight: selected.contains('bold') ? FontWeight.w800 : null,
          fontStyle: selected.contains('italic') ? FontStyle.italic : null,
          backgroundColor: selected.contains('highlight')
              ? const Color(0x66e4a938)
              : null,
          decoration: selected.contains('link')
              ? TextDecoration.underline
              : null,
        ),
      ),
    );
  }
  return TextSpan(style: style, children: pieces);
}

class DiaryWriting extends TextEditingController {
  DiaryWriting(String initial, this.marks) : super(text: initial);
  List<Json> marks;
  // Native undo/redo restores TextEditingValue without formatting metadata.
  // Remember the last few formatted versions for this editor only.
  final _history = <String, List<Json>>{};
  void _remember() {
    if (text.length > 16000) return;
    _history.remove(text);
    _history[text] = marks;
    if (_history.length > 16) _history.remove(_history.keys.first);
  }

  @override
  set value(TextEditingValue next) {
    final old = text;
    if (old != next.text && (marks.isNotEmpty || _history.isNotEmpty)) {
      _remember();
      final restored = _history[next.text];
      if (restored != null) {
        marks = restored;
        super.value = next;
        return;
      }
      var head = 0, tail = 0;
      final limit = math.min(old.length, next.text.length);
      while (head < limit && old[head] == next.text[head]) {
        head++;
      }
      while (tail < limit - head &&
          old[old.length - tail - 1] ==
              next.text[next.text.length - tail - 1]) {
        tail++;
      }
      // Two emoji can share a high surrogate. Never move a mark boundary
      // between the two halves of a Unicode code point.
      bool low(String s, int i) =>
          i >= 0 &&
          i < s.length &&
          s.codeUnitAt(i) >= 0xdc00 &&
          s.codeUnitAt(i) <= 0xdfff;
      if (head > 0 && (low(old, head) || low(next.text, head))) head--;
      if (tail > 0 &&
          (low(old, old.length - tail) ||
              low(next.text, next.text.length - tail))) {
        tail--;
      }
      final end = old.length - tail, delta = next.text.length - old.length;
      final updated = <Json>[];
      for (final mark in marks) {
        var a = mark['start'] as int, b = mark['end'] as int;
        if (a >= end) {
          a += delta;
          b += delta;
        } else if (b > head) {
          if (a >= head && b <= end) {
            // Replacing the full selected range preserves its emphasis.
            if (a != head || b != end || mark['style'] == 'link') continue;
            b = end + delta;
          } else {
            if (a >= head) a = end + delta;
            b = b > end ? b + delta : head;
          }
        }
        if (b > a) {
          updated.add({...mark, 'start': a, 'end': b});
        }
      }
      marks = updated;
    }
    super.value = next;
  }

  void mark(String style, TextSelection range, [String? url]) {
    if (!range.isValid || range.isCollapsed || range.end > text.length) return;
    _history.clear();
    final same = marks.any(
      (m) =>
          m['style'] == style &&
          m['start'] <= range.start &&
          m['end'] >= range.end,
    );
    final result = <Json>[];
    for (final m in marks) {
      if (m['style'] != style ||
          m['end'] <= range.start ||
          m['start'] >= range.end) {
        result.add(m);
        continue;
      }
      if (m['start'] < range.start) result.add({...m, 'end': range.start});
      if (m['end'] > range.end) result.add({...m, 'start': range.end});
    }
    if (!same || url != null) {
      result.add({
        'style': style,
        'start': range.start,
        'end': range.end,
        'url': ?url,
      });
    }
    marks = result;
    notifyListeners();
  }

  @override
  TextSpan buildTextSpan({
    required BuildContext context,
    TextStyle? style,
    required bool withComposing,
  }) {
    if (marks.isEmpty ||
        (withComposing &&
            value.isComposingRangeValid &&
            !value.composing.isCollapsed)) {
      return super.buildTextSpan(
        context: context,
        style: style,
        withComposing: withComposing,
      );
    }
    return _diaryRich(text, marks, style);
  }
}

class _DiaryBlock {
  _DiaryBlock(
    this.type, {
    String? key,
    String initial = '',
    List<Json>? marks,
    this.checked = false,
    this.link,
    List<Json>? pictures,
  }) : id = key ?? requestKey(),
       writing = DiaryWriting(initial, marks ?? []),
       files = pictures ?? [];
  final String id;
  String type;
  bool checked;
  final DiaryWriting writing;
  final focus = FocusNode();
  final field = GlobalKey();
  final List<Json> files;
  final Json? link;
  bool get editable =>
      !{'photo', 'gallery', 'voice', 'reference', 'divider'}.contains(type);
  Json json(List<Json> refs) => {
    'id': id,
    'type': type,
    if (editable) 'text': writing.text,
    if (writing.marks.isNotEmpty) 'marks': writing.marks,
    if (checked) 'checked': true,
    if (files.isNotEmpty) 'media': [for (final f in files) f['id']],
    if (link != null) 'reference': refs.indexOf(link!),
  };
  void dispose() {
    writing.dispose();
    focus.dispose();
  }
}

void appendDiaryRecovery(Json draft, String mediaId, Uint8List wav) {
  final document = draft['document'] as Json;
  (draft['media'] as List).add(<String, dynamic>{
    'id': mediaId,
    'mime': 'audio/wav',
    'pending': wav,
  });
  (document['blocks'] as List).add(<String, dynamic>{
    'id': requestKey(),
    'type': 'voice',
    'media': [mediaId],
  });
}

String _encodeDiaryDraft(Json draft) {
  for (final m in rows(draft['media'])) {
    if (m['pending'] != null) m['pending'] = base64Encode(m['pending']);
  }
  return jsonEncode(draft);
}

class _DiaryEditorState extends State<_DiaryEditor>
    with WidgetsBindingObserver {
  late final headlineText = TextEditingController(
    text: widget.entry['title'] ?? '',
  );
  late final transcript = TextEditingController(
    text: widget.entry['transcript'],
  );
  late final media = _diaryMedia(widget.entry);
  late final refs = rows(widget.entry['refs']).toList();
  late final originalSession = widget.room.api.token;
  late final originalMember = widget.room.grant['member'];
  late final originalOrigin = widget.room.api.origin;
  late final originalEpoch = widget.room.epoch;
  late final base = Json.from(widget.entry);
  late final paper = Json.from(widget.appearance);
  late String draftId = widget.entry['draft'] ?? requestKey();
  final blocks = <_DiaryBlock>[];
  final retained = <_DiaryBlock>[];
  final scroll = ScrollController(), menuScroll = ScrollController();
  String error = '', status = 'Saved';
  Json? lastSaved;
  _DiaryBlock? active;
  Json? cover;
  Timer? autosave, local, clock;
  DiaryRecorder? recorder;
  int secs = 0, changed = 0, menuIndex = 0;
  bool storageFailed = false,
      paused = false,
      busy = false,
      dirty = false,
      saving = false,
      zen = false,
      conflict = false;
  bool get valid =>
      mounted &&
      widget.room.active &&
      widget.room.api.token == originalSession &&
      widget.room.epoch == originalEpoch &&
      widget.room.grant['member'] == originalMember &&
      widget.room.api.origin == originalOrigin;
  String? filter;
  TextRange? trigger;
  bool get recording => recorder != null;
  List<String> get matches => [
    for (final k in _diaryCommands.keys)
      if (('$k ${_diaryCommands[k]!.$1}').toLowerCase().contains(filter ?? ''))
        k,
  ];
  String get plain =>
      blocks.where((b) => b.editable).map((b) => b.writing.text).join('\n');
  bool get empty =>
      plain.trim().isEmpty &&
      headlineText.text.trim().isEmpty &&
      transcript.text.trim().isEmpty &&
      media.isEmpty &&
      refs.isEmpty;
  (Color, Color, Color) get palette => _diaryThemes[paper['theme']]!;
  double val(String k) => (paper[k] as num).toDouble();
  TextStyle get ink => TextStyle(
    fontSize: val('size'),
    height: val('height'),
    color: palette.$2,
    fontFamily: switch (paper['font']) {
      'Serif' => windowsClient ? 'Georgia' : 'serif',
      'Handwriting' => windowsClient ? 'Segoe Print' : 'cursive',
      _ => null,
    },
  );
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    // Capture the authenticated session before any async operation.
    if (!valid) return;
    for (final file in media) {
      if (file['pending'] is String) {
        file['pending'] = base64Decode(file['pending']);
      }
    }
    final doc = widget.entry['document'];
    if (doc != null) {
      cover = media.where((m) => m['id'] == doc['cover']).firstOrNull;
      for (final b in rows(doc['blocks'])) {
        blocks.add(
          _DiaryBlock(
            b['type'],
            key: b['id'],
            initial: b['text'] ?? '',
            marks: rows(b['marks']).toList(),
            checked: b['checked'] == true,
            pictures: [
              for (final id in b['media'] ?? [])
                media.firstWhere((f) => f['id'] == id),
            ],
            link: b['reference'] == null ? null : refs[b['reference']],
          ),
        );
      }
    } else {
      blocks.add(_DiaryBlock('paragraph', initial: widget.entry['text'] ?? ''));
      for (final f in media) {
        blocks.add(
          _DiaryBlock(_diaryVoice(f) ? 'voice' : 'photo', pictures: [f]),
        );
      }
      for (final r in refs) {
        blocks.add(_DiaryBlock('reference', link: r));
      }
    }
    if (!blocks.any((b) => b.editable)) blocks.add(_DiaryBlock('paragraph'));
    active = blocks.lastWhere((b) => b.editable);
    if (base['draft'] != null) {
      dirty = true;
      status = 'Recovered draft';
    } else if (base['id'] == null) {
      status = 'New entry';
    }
  }

  Json snapshot() => {
    ...base,
    'title': headlineText.text,
    'text': plain,
    'transcript': transcript.text,
    'media': [for (final m in media) Json.from(m)],
    'refs': [...refs],
    'draft': draftId,
    'document': {
      'schema': 1,
      if (cover != null) 'cover': cover!['id'],
      'blocks': [for (final b in blocks) b.json(refs)],
    },
  };
  Future<void> writes = Future.value();
  String recordingId = '';
  int checkpointSecond = 0;
  bool writingCheckpoint = false;
  void cache({bool includeRecording = true}) {
    local?.cancel();
    final key = widget.draftKey;
    // Draft snapshots are isolated from the live blocks. A recovered clip
    // needs a deliberate save before upload, exactly like an unsynced edit.
    final clip = includeRecording ? recorder?.checkpoint() : null;
    final data = (dirty || clip != null) ? snapshot() : null;
    if (clip != null && data != null) {
      appendDiaryRecovery(data, recordingId, clip);
    }
    writes =
        _DiaryDraftStore.commit(key, () async {
          if (data == null) {
            await LedgerApi.storage.delete(key: key);
            storageFailed = false;
            return;
          }
          final encoded = rows(data['media']).any((m) => m['pending'] != null)
              ? await compute(_encodeDiaryDraft, data)
              : jsonEncode(data);
          await LedgerApi.storage.write(key: key, value: encoded);
          storageFailed = false;
        }).catchError((Object e) {
          storageFailed = true;
          if (valid) {
            setState(
              () => error =
                  'Local draft storage is unavailable. Save before leaving.',
            );
          }
        });
  }

  void change() {
    if (!valid) return;
    changed++;
    setState(() {
      dirty = true;
      status = 'Editing';
    });
    local?.cancel();
    local = Timer(const Duration(milliseconds: 320), cache);
    autosave?.cancel();
    if (!conflict) {
      autosave = Timer(
        const Duration(milliseconds: 1400),
        () => unawaited(save(close: false)),
      );
    }
  }

  void suspend() {
    if (dirty || recording) cache();
    if (recording && !busy) unawaited(finish());
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!TickerMode.valuesOf(context).enabled) suspend();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      suspend();
    } else if (valid &&
        dirty &&
        !conflict &&
        !busy &&
        !recording &&
        !saving &&
        !empty &&
        status == 'Offline') {
      unawaited(save(close: false));
    }
  }

  @override
  void dispose() {
    if (dirty || recording) cache();
    WidgetsBinding.instance.removeObserver(this);
    clock?.cancel();
    local?.cancel();
    autosave?.cancel();
    recorder?.close();
    headlineText.dispose();
    transcript.dispose();
    scroll.dispose();
    menuScroll.dispose();
    for (final b in {...blocks, ...retained}) {
      b.dispose();
    }
    super.dispose();
  }

  Future<void> cancel() async {
    if (busy || saving) return;
    if (filter != null) {
      setState(() => filter = null);
      return;
    }
    if (recording) {
      await finish();
      if (!valid || error.isNotEmpty) return;
    }
    if (!dirty) {
      widget.onClose(lastSaved);
      return;
    }
    if (!empty && !conflict && error.isEmpty) {
      await save();
      return;
    }
    autosave?.cancel();
    if (!mounted) return;
    if (!await confirm(
          context,
          'Discard unsaved edits?',
          'Keep the last saved version. Any unsent changes will be discarded.',
          proceed: 'Discard',
        ) ||
        !valid) {
      return;
    }
    dirty = false;
    cache();
    await writes;
    if (valid && !storageFailed) widget.onClose(lastSaved);
  }

  Future<void> run(Future<void> Function() action) async {
    if (!valid || busy || saving) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      await action();
    } catch (e) {
      if (valid) {
        setState(() => error = e is FormatException ? e.message : reason(e));
      }
    } finally {
      if (valid) {
        setState(() => busy = false);
        if (dirty && !recording && !conflict) {
          autosave?.cancel();
          autosave = Timer(
            const Duration(milliseconds: 1400),
            () => unawaited(save(close: false)),
          );
        }
      }
    }
  }

  Future<void> save({bool close = true}) async {
    if (!valid || busy || recording || saving || conflict) return;
    if (!dirty) {
      if (close) widget.onClose(lastSaved);
      return;
    }
    if (empty) {
      if (close) {
        setState(() => error = 'Write an entry or discard the empty draft.');
      }
      return;
    }
    autosave?.cancel();
    final stamp = changed;
    setState(() {
      saving = true;
      error = '';
      status = 'Syncing…';
    });
    try {
      if (utf8.encode(plain).length > 100000 ||
          utf8.encode(transcript.text).length > 100000) {
        throw const ApiFailure('Split this long entry into two parts.');
      }
      for (final file in media) {
        if (file['pending'] == null || file['uploaded'] == true) continue;
        final bytes = await compute(base64Encode, file['pending'] as Uint8List);
        if (!valid) return;
        final item = await widget.room.call('upload', {
          'mime': file['mime'],
          'bytes': bytes,
        });
        if (!valid) return;
        file['id'] = item['id'];
        file['uploaded'] = true;
      }
      final sent = snapshot();
      // Persist upload IDs and revision before sending. Interrupted requests
      // can now retry the same write without creating a second entry.
      cache();
      await writes;
      if (!valid) return;
      final result = await widget.room.call('save', _diaryPayload(sent));
      if (!valid) return;
      base['id'] = result['id'];
      base['version'] = result['version'];
      lastSaved = result;
      for (final file in media) {
        file.remove('pending');
        file.remove('uploaded');
      }
      dirty = changed != stamp;
      status = dirty ? 'Editing' : 'Saved';
      cache();
      if (close && !dirty) {
        await writes;
        if (valid && !dirty) widget.onClose(result);
      }
    } catch (e) {
      if (!valid) return;
      conflict = e is ApiFailure && (e.code == 409 || e.code == 404);
      status = conflict
          ? 'Newer revision'
          : e is ApiFailure && e.network
          ? 'Offline'
          : 'Retry';
      error = conflict
          ? 'Another version exists or the entry was deleted. Your draft is safe. Save the writing as a separate entry or discard your edits.'
          : reason(e);
      cache();
    } finally {
      if (valid) {
        setState(() => saving = false);
        if (changed != stamp && !conflict) {
          autosave?.cancel();
          autosave = Timer(
            const Duration(milliseconds: 1400),
            () => unawaited(save(close: false)),
          );
        }
      }
    }
  }

  void focus(_DiaryBlock b) {
    active = b;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!valid || !blocks.contains(b)) return;
      b.focus.requestFocus();
      final ctx = b.field.currentContext;
      if (ctx != null) {
        Scrollable.ensureVisible(
          ctx,
          alignmentPolicy: ScrollPositionAlignmentPolicy.keepVisibleAtEnd,
        );
      }
    });
  }

  void insert(_DiaryBlock b) {
    final old = active!;
    final i = blocks.indexOf(old);
    final c = old.writing;
    final spot = c.selection.isValid ? c.selection.end : c.text.length;
    final tail = _DiaryBlock(
      'paragraph',
      initial: c.text.substring(spot),
      marks: [
        for (final m in c.marks)
          if (m['end'] > spot)
            {
              ...m,
              'start': math.max(0, (m['start'] as int) - spot),
              'end': m['end'] - spot,
            },
      ],
    );
    if (spot < c.text.length) {
      c.value = TextEditingValue(text: c.text.substring(0, spot));
    }
    final removeOld = old.type == 'paragraph' && old.writing.text.isEmpty;
    if (removeOld) {
      retained.add(blocks.removeAt(i));
    }
    final trailing = !b.editable || tail.writing.text.isNotEmpty;
    blocks.insertAll(removeOld ? i : i + 1, [b, if (trailing) tail]);
    if (!trailing) tail.dispose();
    focus(b.editable ? b : tail);
    change();
  }

  void removeBlock(_DiaryBlock block) {
    if (saving || busy) return;
    for (final f in block.files) {
      if (f == cover) cover = null;
      if (_diaryVoice(f)) transcript.clear();
      media.remove(f);
    }
    refs.remove(block.link);
    retained.add(block);
    blocks.remove(block);
    if (!blocks.any((b) => b.editable)) blocks.add(_DiaryBlock('paragraph'));
    if (active == block) focus(blocks.lastWhere((b) => b.editable));
    change();
  }

  void addPhoto(Uint8List bytes, {bool banner = false, _DiaryBlock? album}) {
    if (media.length >= 12) throw const ApiFailure('Use up to 12 attachments.');
    final m = <String, dynamic>{
      'id': requestKey(),
      'mime': 'image/jpeg',
      'pending': bytes,
    };
    media.add(m);
    if (banner) cover = m;
    if (album != null) {
      album.files.add(m);
      change();
    } else {
      insert(_DiaryBlock('photo', pictures: [m]));
    }
  }

  Future<void> photo({
    bool camera = false,
    bool banner = false,
    _DiaryBlock? album,
    bool gallery = false,
  }) => run(() async {
    final file = await pickFile(camera: camera, maxBytes: 25 << 20);
    if (file == null || !valid) return;
    final data = await prepareMealPhoto(file.bytes, maxSide: 2048);
    if (!valid) return;
    if (gallery) {
      final group = _DiaryBlock('gallery');
      addPhoto(data, album: group);
      insert(group);
    } else {
      addPhoto(data, banner: banner, album: album);
    }
  });
  Future<void> record() => run(() async {
    if (media.length >= 12) throw const ApiFailure('Use up to 12 attachments.');
    DiaryPlayback.stopAll();
    widget.room.api.audioStrip.value?.close();
    final next = DiaryRecorder();
    bool keep = false;
    try {
      if (!await next.start(() => unawaited(finish()))) {
        throw const ApiFailure(
          'Allow microphone access to record a voice note.',
        );
      }
      if (!mounted ||
          !valid ||
          WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed ||
          !TickerMode.valuesOf(context).enabled) {
        return;
      }
      keep = true;
      setState(() {
        recorder = next;
        recordingId = requestKey();
        checkpointSecond = 0;
        secs = 0;
        paused = false;
      });
      clock = Timer.periodic(const Duration(milliseconds: 200), (timer) {
        if (!valid || recorder != next) {
          timer.cancel();
          return;
        }
        if (!paused) setState(() => secs = next.duration);
        if (secs >= 600) {
          unawaited(finish());
        } else if (!writingCheckpoint &&
            secs >= (checkpointSecond == 0 ? 2 : checkpointSecond + 10)) {
          checkpointSecond = secs;
          writingCheckpoint = true;
          cache();
          unawaited(
            writes.whenComplete(() {
              writingCheckpoint = false;
            }),
          );
        }
      });
    } finally {
      if (!keep) await next.close();
    }
  });
  Future<void> finish({bool discard = false}) => run(() async {
    final mic = recorder;
    if (mic == null) return;
    clock?.cancel();
    try {
      if (discard) {
        cache(includeRecording: false);
        await writes;
        return;
      }
      cache();
      final bytes = await mic.finish();
      if (!valid) return;
      final m = <String, dynamic>{
        'id': recordingId,
        'mime': 'audio/wav',
        'pending': bytes,
      };
      media.add(m);
      insert(_DiaryBlock('voice', pictures: [m]));
      cache(includeRecording: false);
    } finally {
      recorder = null;
      await mic.close();
    }
  });
  Future<String?> ask(String label, {String initial = ''}) async {
    var value = initial;
    return showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(label),
        content: TextFormField(
          initialValue: value,
          autofocus: true,
          enableSuggestions: false,
          enableIMEPersonalizedLearning: false,
          maxLength: 125,
          onChanged: (v) => value = v,
          onFieldSubmitted: (v) => Navigator.pop(ctx, v.trim()),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, value.trim()),
            child: const Text('Insert'),
          ),
        ],
      ),
    );
  }

  Future<void> attach(String app) => run(() async {
    Json? ref;
    if (app == 'location') {
      final choice = await showDialog<String>(
        context: context,
        builder: (ctx) => SimpleDialog(
          title: const Text('Add a place'),
          children: [
            ListTile(
              leading: const Icon(Icons.edit_location_alt_outlined),
              title: const Text('Type a place name'),
              onTap: () => Navigator.pop(ctx, 'manual'),
            ),
            ListTile(
              leading: const Icon(Icons.bookmarks_outlined),
              title: const Text('Saved places in Daily'),
              subtitle: const Text('Only the name is attached.'),
              onTap: () => Navigator.pop(ctx, 'saved'),
            ),
          ],
        ),
      );
      if (choice == null || !mounted || !valid) return;
      final place = choice == 'manual'
          ? await ask('Place name')
          : (await pickDiaryReference(
                  context,
                  widget.room.api,
                  widget.entry['day'],
                  source: 'location',
                ))?['title']
                as String?;
      if (!valid || place == null || place.isEmpty) return;
      ref = {
        'app': 'location',
        'id': requestKey(),
        'title': place,
        'detail': 'Place',
      };
    } else {
      ref = await pickDiaryReference(
        context,
        widget.room.api,
        widget.entry['day'],
        source: app,
      );
    }
    if (!valid || ref == null) return;
    if (refs.length >= 24) throw const ApiFailure('Use up to 24 references.');
    refs.add(ref);
    insert(_DiaryBlock('reference', link: ref));
  });
  void typeAtCursor(String text) {
    final w = active!.writing;
    final s = w.selection;
    final at = s.isValid ? s.start : w.text.length;
    w.value = TextEditingValue(
      text: w.text.replaceRange(at, s.isValid ? s.end : at, text),
      selection: TextSelection.collapsed(offset: at + text.length),
    );
    focus(active!);
    change();
  }

  void execute(String k) {
    if (saving || busy || recording) return;
    final c = active!.writing;
    final r = trigger;
    if (r != null &&
        r.end <= c.text.length &&
        r.textInside(c.text) == '/${filter ?? ''}') {
      c.value = TextEditingValue(
        text: c.text.replaceRange(r.start, r.end, ''),
        selection: TextSelection.collapsed(offset: r.start),
      );
      change();
    }
    setState(() {
      filter = null;
      trigger = null;
    });
    switch (k) {
      case 'time':
        typeAtCursor(DateFormat.jm().format(DateTime.now()));
      case 'image':
        unawaited(photo());
      case 'gallery':
        unawaited(photo(gallery: true));
      case 'voice':
        unawaited(record());
      case 'health':
      case 'daily':
      case 'music':
      case 'movie':
      case 'location':
        unawaited(attach(k == 'movie' ? 'cinema' : k));
      default:
        insert(_DiaryBlock(k == 'list' ? 'bullet' : k));
    }
  }

  void input(_DiaryBlock b) {
    active = b;
    final c = b.writing;
    final at = c.selection.end;
    final match = at < 1
        ? null
        : RegExp(r'/([A-Za-z]*)$').firstMatch(c.text.substring(0, at));
    if (match == null || recording) {
      filter = null;
      trigger = null;
    } else {
      filter = match.group(1);
      trigger = TextRange(start: match.start, end: at);
      menuIndex = 0;
      if (matches.isEmpty) filter = null;
    }
    change();
  }

  KeyEventResult keyboard(FocusNode _, KeyEvent e) {
    if (e is KeyUpEvent) return KeyEventResult.ignored;
    final key = e.logicalKey;
    if (key == LogicalKeyboardKey.escape) {
      if (filter != null) {
        setState(() => filter = null);
      } else if (zen) {
        setState(() => zen = false);
      } else {
        unawaited(cancel());
      }
      return KeyEventResult.handled;
    }
    if (filter != null) {
      if (key == LogicalKeyboardKey.enter ||
          key == LogicalKeyboardKey.numpadEnter) {
        execute(matches[menuIndex]);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowUp ||
          key == LogicalKeyboardKey.arrowDown) {
        setState(
          () => menuIndex =
              (menuIndex + (key == LogicalKeyboardKey.arrowUp ? -1 : 1)) %
              matches.length,
        );
        if (menuScroll.hasClients) {
          menuScroll.jumpTo(
            (menuIndex * 44.0 - 44).clamp(
              0.0,
              menuScroll.position.maxScrollExtent,
            ),
          );
        }
        return KeyEventResult.handled;
      }
    }
    if (HardwareKeyboard.instance.isControlPressed && active!.focus.hasFocus) {
      if (key == LogicalKeyboardKey.keyB || key == LogicalKeyboardKey.keyI) {
        unawaited(
          format(active!, key == LogicalKeyboardKey.keyB ? 'bold' : 'italic'),
        );
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.enter) {
        insert(_DiaryBlock('paragraph'));
        return KeyEventResult.handled;
      }
    }
    return KeyEventResult.ignored;
  }

  Future<void> format(_DiaryBlock block, String k) async {
    final c = block.writing;
    final range = c.selection;
    if (!range.isValid || range.isCollapsed) return;
    String? href;
    if (k == 'link') {
      href = await ask('HTTPS link', initial: 'https://');
      if (!valid || href == null) return;
      final parsed = Uri.tryParse(href);
      if (parsed == null ||
          parsed.scheme != 'https' ||
          parsed.host.isEmpty ||
          parsed.userInfo.isNotEmpty) {
        setState(() => error = 'Use a secure HTTPS link.');
        return;
      }
    }
    c.mark(k, range, href);
    focus(block);
    change();
  }

  Widget toolbar(_DiaryBlock b, EditableTextState field) {
    return AdaptiveTextSelectionToolbar.buttonItems(
      anchors: field.contextMenuAnchors,
      buttonItems: [
        if (!b.writing.selection.isCollapsed)
          for (final k in ['bold', 'italic', 'highlight', 'link'])
            ContextMenuButtonItem(
              label: toBeginningOfSentenceCase(k),
              onPressed: () {
                field.hideToolbar();
                unawaited(format(b, k));
              },
            ),
        ...field.contextMenuButtonItems,
      ],
    );
  }

  Future<void> appearance() async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      useSafeArea: true,
      builder: (ctx) => StatefulBuilder(
        builder: (context, paint) {
          void adjust(String key, dynamic value) {
            if (valid) setState(() => paper[key] = value);
            paint(() {});
          }

          Widget scale(
            String label,
            String key,
            double min,
            double max,
            int count,
          ) => Row(
            children: [
              SizedBox(width: 82, child: Text(label)),
              Expanded(
                child: Slider(
                  value: val(key),
                  min: min,
                  max: max,
                  divisions: count,
                  onChanged: (v) => adjust(key, v),
                ),
              ),
              SizedBox(
                width: 46,
                child: Text(val(key).toStringAsFixed(key == 'height' ? 2 : 0)),
              ),
            ],
          );
          return SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(22, 0, 22, 26),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Container(
                  width: double.infinity,
                  padding: const EdgeInsets.all(16),
                  decoration: BoxDecoration(
                    color: palette.$1,
                    borderRadius: BorderRadius.circular(18),
                  ),
                  child: Text(
                    plain.trim().isEmpty ? 'Make space for a thought.' : plain,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: ink,
                  ),
                ),
                gap(14),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    for (final k in _diaryThemes.keys)
                      ChoiceChip(
                        selected: paper['theme'] == k,
                        label: Text(k),
                        onSelected: (_) => adjust('theme', k),
                      ),
                  ],
                ),
                gap(10),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    for (final k in ['Serif', 'Modern', 'Handwriting'])
                      ChoiceChip(
                        selected: paper['font'] == k,
                        label: Text(k),
                        onSelected: (_) => adjust('font', k),
                      ),
                  ],
                ),
                gap(12),
                scale('Type size', 'size', 14, 34, 20),
                scale('Spacing', 'height', 1.1, 2.2, 22),
                scale('Width', 'width', 480, 1100, 62),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Paper texture'),
                  value: paper['texture'],
                  onChanged: (v) => adjust('texture', v),
                ),
                Align(
                  alignment: Alignment.centerRight,
                  child: FilledButton(
                    onPressed: () => Navigator.pop(ctx),
                    child: const Text('Done'),
                  ),
                ),
              ],
            ),
          );
        },
      ),
    );
    if (!valid) return;
    widget.appearance.addAll(paper);
    try {
      await widget.room.call('appearance', {'appearance': paper});
    } catch (e) {
      if (valid) {
        setState(
          () => error =
              'Writing style could not sync. Reopen typography to retry.',
        );
      }
    }
  }

  final canvasKey = GlobalKey();
  Offset? caret;
  void placeMenu() {
    if (filter == null) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!valid || filter == null) return;
      final canvas = canvasKey.currentContext?.findRenderObject() as RenderBox?;
      if (canvas == null || !canvas.hasSize) return;
      EditableTextState? field;
      void find(Element el) {
        if (el is StatefulElement && el.state is EditableTextState) {
          field = el.state as EditableTextState;
          return;
        }
        el.visitChildElements(find);
      }

      active?.field.currentContext?.visitChildElements(find);
      if (field == null) return;
      final render = field!.renderEditable;
      final sel = active!.writing.selection;
      if (!sel.isValid || !render.attached || !render.hasSize) return;
      final pos = render.localToGlobal(
        render.getLocalRectForCaret(sel.extent).bottomLeft,
        ancestor: canvas,
      );
      if (pos.isFinite && pos != caret) setState(() => caret = pos);
    });
  }

  Widget menu(BoxConstraints box) {
    final available = matches;
    final width = math.max(0.0, math.min(284.0, box.maxWidth - 24));
    final height = math.max(
      0.0,
      math.min(available.length * 44.0, math.min(230.0, box.maxHeight - 24)),
    );
    final here =
        caret ?? Offset((box.maxWidth - width) / 2, box.maxHeight - 76);
    final top = here.dy + height + 12 < box.maxHeight
        ? here.dy + 6
        : here.dy - 38 - height;
    return Positioned(
      left: here.dx.clamp(8.0, math.max(8.0, box.maxWidth - width - 8)),
      top: top.clamp(6.0, math.max(6.0, box.maxHeight - height - 6)),
      width: width,
      height: height,
      child: TextFieldTapRegion(
        child: Material(
          elevation: 12,
          borderRadius: BorderRadius.circular(18),
          clipBehavior: Clip.antiAlias,
          color: Color.alphaBlend(
            palette.$2.withValues(alpha: .08),
            palette.$1,
          ),
          child: ListView.builder(
            controller: menuScroll,
            itemCount: available.length,
            itemExtent: 44,
            itemBuilder: (_, i) {
              final k = available[i], info = _diaryCommands[k]!;
              return InkWell(
                onTap: () => execute(k),
                child: ColoredBox(
                  color: i == menuIndex
                      ? palette.$3.withValues(alpha: .15)
                      : Colors.transparent,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 14),
                    child: Row(
                      children: [
                        Icon(info.$2, size: 19, color: palette.$3),
                        gapX(10),
                        Expanded(
                          child: Text(
                            info.$1,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: palette.$2),
                          ),
                        ),
                        Text(
                          '/$k',
                          style: TextStyle(
                            fontSize: 11,
                            color: palette.$2.withValues(alpha: .58),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }

  Widget image(Json file) => _DiaryPhoto(
    key: ValueKey(file),
    media: file,
    bytes: file['pending'],
    room: widget.room,
  );
  Iterable<Widget> _writingBlocks() sync* {
    int number = 0;
    for (int i = 0; i < blocks.length; i++) {
      final b = blocks[i];
      number = b.type == 'number' ? number + 1 : 0;
      yield block(b, i, number);
    }
  }

  Widget block(_DiaryBlock b, int index, int number) {
    final primary = palette.$3;
    final heading = b.type == 'heading',
        quote = b.type == 'quote',
        check = b.type == 'check';
    Widget content;
    if (b.editable) {
      content = Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (check)
            Checkbox(
              value: b.checked,
              onChanged: (v) {
                b.checked = v == true;
                change();
              },
            ),
          if (b.type == 'bullet' || b.type == 'number')
            Padding(
              padding: const EdgeInsets.only(right: 10),
              child: Text(
                b.type == 'bullet' ? '•' : '$number.',
                style: ink.copyWith(color: primary),
              ),
            ),
          if (quote)
            Padding(
              padding: const EdgeInsets.only(right: 8, top: 4),
              child: Icon(Icons.format_quote_rounded, color: primary),
            ),
          Expanded(
            child: TextField(
              key: b.field,
              controller: b.writing,
              focusNode: b.focus,
              minLines: 1,
              maxLines: null,
              enableIMEPersonalizedLearning: false,
              enableSuggestions: false,
              autocorrect: false,
              textCapitalization: TextCapitalization.sentences,
              style: ink.copyWith(
                fontSize: val('size') * (heading ? 1.38 : 1),
                fontWeight: heading ? FontWeight.bold : null,
                fontStyle: quote ? FontStyle.italic : null,
                color: quote ? primary : palette.$2,
                decoration: check && b.checked
                    ? TextDecoration.lineThrough
                    : null,
              ),
              contextMenuBuilder: (_, state) => toolbar(b, state),
              onChanged: (_) {
                input(b);
                placeMenu();
              },
              onTap: () {
                active = b;
                if (filter != null) setState(() => filter = null);
              },
              decoration: InputDecoration.collapsed(
                hintText: index == 0 && blocks.length == 1
                    ? 'Write here or type / for tools…'
                    : heading
                    ? 'Heading'
                    : check
                    ? 'New item'
                    : 'Write…',
                hintStyle: TextStyle(color: palette.$2.withValues(alpha: .42)),
              ),
            ),
          ),
        ],
      );
    } else if (b.type == 'divider') {
      content = Divider(height: 40, color: palette.$2.withValues(alpha: .16));
    } else if (b.link != null) {
      content = _DiaryLink(ref: b.link!);
    } else if (b.type == 'voice') {
      final f = b.files.first;
      content = DiaryPlayback(
        key: ValueKey(f),
        load: () async => f['pending'] ?? await _diaryBytes(widget.room, f),
        onPlay: () => widget.room.api.audioStrip.value?.close(),
      );
    } else if (b.type == 'gallery') {
      content = LayoutBuilder(
        builder: (_, box) => Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final m in b.files)
              SizedBox(
                key: ValueKey(m),
                width: (box.maxWidth - 8) / 2,
                child: Stack(
                  children: [
                    image(m),
                    if (!saving && b.files.length > 1)
                      Positioned(
                        top: 16,
                        right: 6,
                        child: IconButton.filledTonal(
                          tooltip: 'Remove photo',
                          onPressed: () {
                            b.files.remove(m);
                            media.remove(m);
                            if (cover == m) cover = null;
                            change();
                          },
                          icon: const Icon(Icons.close),
                        ),
                      ),
                  ],
                ),
              ),
            if (!zen && media.length < 12)
              TextButton.icon(
                onPressed: saving ? null : () => photo(album: b),
                icon: const Icon(Icons.add_photo_alternate_outlined),
                label: const Text('Add to gallery'),
              ),
          ],
        ),
      );
    } else {
      content = image(b.files.first);
    }
    return Padding(
      key: ValueKey(b.id),
      padding: EdgeInsets.only(top: heading ? 24 : 12, bottom: 6),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(child: content),
          if (!zen && (blocks.length > 1 || b.type != 'paragraph'))
            PopupMenuButton<String>(
              tooltip: 'Block options',
              icon: Icon(
                Icons.more_horiz,
                size: 18,
                color: palette.$2.withValues(alpha: .55),
              ),
              onSelected: (action) async {
                if (!valid || saving || busy) return;
                final i = blocks.indexOf(b);
                if (i < 0) return;
                if (action == 'delete') {
                  if ((!b.editable || b.writing.text.isNotEmpty) &&
                      !await confirm(
                        context,
                        'Remove this block?',
                        'This change will sync to your journal.',
                        proceed: 'Remove',
                      )) {
                    return;
                  }
                  if (valid) removeBlock(b);
                  return;
                }
                if (action == 'cover') cover = b.files.first;
                if (action == 'plain') {
                  b.type = 'paragraph';
                  b.checked = false;
                }
                if (action == 'up' || action == 'down') {
                  blocks.removeAt(i);
                  blocks.insert(i + (action == 'up' ? -1 : 1), b);
                }
                if (action == 'after') {
                  final next = _DiaryBlock('paragraph');
                  blocks.insert(i + 1, next);
                  focus(next);
                }
                change();
              },
              itemBuilder: (_) => [
                const PopupMenuItem(value: 'after', child: Text('Write below')),
                if (b.editable && b.type != 'paragraph')
                  const PopupMenuItem(
                    value: 'plain',
                    child: Text('Plain paragraph'),
                  ),
                if (b.type == 'photo' || b.type == 'gallery')
                  const PopupMenuItem(
                    value: 'cover',
                    child: Text('Use as cover'),
                  ),
                if (index > 0)
                  const PopupMenuItem(value: 'up', child: Text('Move up')),
                if (index + 1 < blocks.length)
                  const PopupMenuItem(value: 'down', child: Text('Move down')),
                const PopupMenuItem(
                  value: 'delete',
                  child: Text('Remove block'),
                ),
              ],
            ),
        ],
      ),
    );
  }

  Widget dock() {
    final mic = recorder;
    return Center(
      heightFactor: 1,
      child: Material(
        elevation: 3,
        borderRadius: BorderRadius.circular(28),
        color: Color.alphaBlend(palette.$2.withValues(alpha: .09), palette.$1),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
          child: mic == null
              ? Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    IconButton(
                      tooltip: 'Insert',
                      onPressed: busy || saving
                          ? null
                          : () {
                              if (filter != null) {
                                setState(() => filter = null);
                                return;
                              }
                              setState(() {
                                filter = '';
                                menuIndex = 0;
                                trigger = null;
                                caret = null;
                              });
                              focus(active!);
                              placeMenu();
                            },
                      icon: const Icon(Icons.add_rounded),
                    ),
                    IconButton(
                      tooltip: 'Typography',
                      onPressed: appearance,
                      icon: const Icon(Icons.text_fields_rounded),
                    ),
                    IconButton(
                      tooltip: windowsClient ? 'Add a photo' : 'Camera',
                      onPressed: busy || saving
                          ? null
                          : () => photo(camera: !windowsClient),
                      icon: Icon(
                        windowsClient
                            ? Icons.photo_outlined
                            : Icons.camera_alt_outlined,
                      ),
                    ),
                    gapX(6),
                    IconButton.filled(
                      tooltip: 'Record voice',
                      onPressed: busy || saving ? null : record,
                      icon: const Icon(Icons.mic_rounded),
                    ),
                  ],
                )
              : Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    IconButton(
                      tooltip: 'Discard recording',
                      onPressed: busy ? null : () => finish(discard: true),
                      icon: const Icon(Icons.delete_outline),
                    ),
                    Flexible(
                      child: SizedBox(
                        width: 76,
                        height: 40,
                        child: CustomPaint(
                          painter: _DiaryWave(
                            List<double>.from(mic.levels),
                            paused ? palette.$3 : const Color(0xffef716a),
                          ),
                        ),
                      ),
                    ),
                    gapX(6),
                    Text(
                      '${secs ~/ 60}:${(secs % 60).toString().padLeft(2, "0")}',
                      style: const TextStyle(fontWeight: FontWeight.bold),
                    ),
                    IconButton(
                      tooltip: paused ? 'Resume recording' : 'Pause recording',
                      onPressed: busy
                          ? null
                          : () => run(() async {
                              await mic.setPaused(!paused);
                              if (valid) setState(() => paused = !paused);
                            }),
                      icon: Icon(paused ? Icons.play_arrow : Icons.pause),
                    ),
                    IconButton.filled(
                      tooltip: 'Finish recording',
                      onPressed: busy ? null : finish,
                      icon: const Icon(Icons.done),
                    ),
                  ],
                ),
        ),
      ),
    );
  }

  Future<void> copyConflict() async {
    if (!valid || saving || busy) return;
    await run(() async {
      final copies = <Json, Uint8List>{};
      for (final m in media) {
        copies[m] = m['pending'] ?? await _diaryBytes(widget.room, m);
        if (!valid) return;
      }
      for (final m in media) {
        m['pending'] = copies[m];
        m['id'] = requestKey();
        m.remove('uploaded');
      }
      base.remove('id');
      base.remove('version');
      draftId = requestKey();
      conflict = false;
      lastSaved = null;
      change();
    });
    if (valid && !conflict) await save();
  }

  @override
  Widget build(BuildContext context) {
    final (bg, fg, accent) = palette;
    final scheme = ColorScheme.fromSeed(
      seedColor: accent,
      brightness: bg.computeLuminance() < .45
          ? Brightness.dark
          : Brightness.light,
      surface: bg,
      onSurface: fg,
      primary: accent,
      onPrimary: bg,
    );
    final style = Theme.of(context).copyWith(
      colorScheme: scheme,
      // Collapsed fields still inherit state-specific outlines from the
      // surrounding app. Keep the writing surface clear even with focus.
      inputDecorationTheme: const InputDecorationThemeData(
        border: InputBorder.none,
        enabledBorder: InputBorder.none,
        focusedBorder: InputBorder.none,
        disabledBorder: InputBorder.none,
        errorBorder: InputBorder.none,
        focusedErrorBorder: InputBorder.none,
        filled: false,
        contentPadding: EdgeInsets.zero,
      ),
      iconTheme: IconThemeData(color: fg),
      textTheme: Theme.of(context).textTheme
          .apply(bodyColor: fg, displayColor: fg),
    );
    final date = DateTime.parse(widget.entry['day']);
    return Theme(
      data: style,
      child: Material(
        color: bg,
        child: SafeArea(
          child: Focus(
            onKeyEvent: keyboard,
            child: LayoutBuilder(
              builder: (ctx, box) {
                final narrow = box.maxWidth < 490;
                return Stack(
                  key: canvasKey,
                  children: [
                    if (paper['texture'] == true)
                      Positioned.fill(
                        child: IgnorePointer(
                          child: RepaintBoundary(
                            child: CustomPaint(painter: _DiaryPaper(fg)),
                          ),
                        ),
                      ),
                    Column(
                      children: [
                        if (!zen)
                          Padding(
                            padding: EdgeInsets.symmetric(
                              horizontal: narrow ? 6 : 20,
                              vertical: 6,
                            ),
                            child: Row(
                              children: [
                                IconButton(
                                  onPressed: cancel,
                                  tooltip: 'Back to journal',
                                  icon: const Icon(Icons.arrow_back_rounded),
                                ),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        narrow
                                            ? DateFormat.MMMd().format(date)
                                            : DateFormat.yMMMMEEEEd().format(
                                                date,
                                              ),
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: fg,
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                      Text(
                                        status,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: accent,
                                          fontSize: 12,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                                TextButton(
                                  onPressed:
                                      busy || saving || recording || conflict
                                      ? null
                                      : save,
                                  child: const Text('Save entry'),
                                ),
                                PopupMenuButton<String>(
                                  tooltip: 'Writing options',
                                  onSelected: (k) {
                                    if (k == 'zen') setState(() => zen = true);
                                    if (k == 'photo') {
                                      unawaited(photo(banner: true));
                                    }
                                    if (k == 'uncover') {
                                      cover = null;
                                      change();
                                    }
                                    if (k == 'type') unawaited(appearance());
                                    if (k == 'draft') unawaited(leaveDraft());
                                  },
                                  itemBuilder: (_) => [
                                    const PopupMenuItem(
                                      value: 'zen',
                                      child: Text('Distraction-free writing'),
                                    ),
                                    const PopupMenuItem(
                                      value: 'type',
                                      child: Text('Typography'),
                                    ),
                                    if (cover == null)
                                      const PopupMenuItem(
                                        value: 'photo',
                                        child: Text('Add cover photo'),
                                      )
                                    else
                                      const PopupMenuItem(
                                        value: 'uncover',
                                        child: Text('Remove cover'),
                                      ),
                                    if (dirty && !recording)
                                      const PopupMenuItem(
                                        value: 'draft',
                                        child: Text(
                                          'Keep draft on this device',
                                        ),
                                      ),
                                  ],
                                ),
                              ],
                            ),
                          )
                        else
                          Align(
                            alignment: Alignment.centerRight,
                            child: IconButton(
                              tooltip: 'Show tools',
                              onPressed: () => setState(() => zen = false),
                              icon: const Icon(Icons.fullscreen_exit),
                            ),
                          ),
                        if (error.isNotEmpty)
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 16),
                            constraints: BoxConstraints(
                              maxHeight: box.maxHeight * .25,
                            ),
                            child: SingleChildScrollView(
                              child: Row(
                                children: [
                                  Expanded(
                                    child: Text(
                                      error,
                                      style: TextStyle(color: scheme.error),
                                    ),
                                  ),
                                  if (conflict)
                                    TextButton(
                                      onPressed: copyConflict,
                                      child: const Text('Save copy'),
                                    )
                                  else
                                    TextButton(
                                      onPressed: () => save(close: false),
                                      child: const Text('Retry'),
                                    ),
                                ],
                              ),
                            ),
                          ),
                        Expanded(
                          child: NotificationListener<ScrollNotification>(
                            onNotification: (e) {
                              if (filter != null) placeMenu();
                              return false;
                            },
                            child: SingleChildScrollView(
                              controller: scroll,
                              padding: EdgeInsets.fromLTRB(
                                narrow ? 20 : 36,
                                zen ? 0 : 12,
                                narrow ? 20 : 36,
                                106,
                              ),
                              child: Center(
                                child: ConstrainedBox(
                                  constraints: BoxConstraints(
                                    maxWidth: val('width'),
                                  ),
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.stretch,
                                    children: [
                                      if (cover != null)
                                        ShaderMask(
                                          blendMode: BlendMode.dstIn,
                                          shaderCallback: (r) =>
                                              const LinearGradient(
                                                begin: Alignment.topCenter,
                                                end: Alignment.bottomCenter,
                                                colors: [
                                                  Colors.white,
                                                  Colors.white,
                                                  Colors.transparent,
                                                ],
                                                stops: [0, .6, 1],
                                              ).createShader(r),
                                          child: image(cover!),
                                        ),
                                      gap(12),
                                      TextField(
                                        controller: headlineText,
                                        maxLines: null,
                                        enableSuggestions: false,
                                        enableIMEPersonalizedLearning: false,
                                        autocorrect: false,
                                        textCapitalization:
                                            TextCapitalization.sentences,
                                        style: ink.copyWith(
                                          fontSize: narrow ? 31 : 40,
                                          height: 1.21,
                                          fontWeight: FontWeight.w700,
                                          letterSpacing: -.7,
                                        ),
                                        decoration: InputDecoration.collapsed(
                                          hintText: 'Untitled',
                                          hintStyle: TextStyle(
                                            color: fg.withValues(alpha: .42),
                                          ),
                                        ),
                                        onChanged: (_) => change(),
                                        onTap: () {
                                          if (filter != null) {
                                            setState(() => filter = null);
                                          }
                                        },
                                      ),
                                      gap(12),
                                      ..._writingBlocks(),
                                      if (transcript.text.isNotEmpty ||
                                          media.any(_diaryVoice))
                                        ExpansionTile(
                                          tilePadding: EdgeInsets.zero,
                                          title: const Text('Transcript'),
                                          children: [
                                            TextField(
                                              controller: transcript,
                                              maxLines: null,
                                              enableSuggestions: false,
                                              enableIMEPersonalizedLearning:
                                                  false,
                                              style: ink,
                                              onChanged: (_) => change(),
                                              decoration:
                                                  const InputDecoration.collapsed(
                                                    hintText: 'Transcription runs after saving.',
                                                  ),
                                            ),
                                            TextButton(
                                              onPressed: transcript.text.isEmpty
                                                  ? null
                                                  : () => typeAtCursor(
                                                      transcript.text,
                                                    ),
                                              child: const Text(
                                                'Insert at cursor',
                                              ),
                                            ),
                                          ],
                                        ),
                                      GestureDetector(
                                        behavior: HitTestBehavior.opaque,
                                        onTap: () => focus(
                                          blocks.lastWhere((b) => b.editable),
                                        ),
                                        child: SizedBox(
                                          height: box.maxHeight * .28,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                    if ((!zen || recording) && box.maxHeight > 155)
                      Positioned(
                        left: 8,
                        right: 8,
                        bottom: 12,
                        child: TextFieldTapRegion(child: dock()),
                      ),
                    if (filter != null) menu(box),
                  ],
                );
              },
            ),
          ),
        ),
      ),
    );
  }

  Future<void> leaveDraft() async {
    if (!valid || saving || busy || recording) return;
    autosave?.cancel();
    cache();
    await writes;
    if (valid && !storageFailed) widget.onClose(lastSaved);
  }
}

class _DiaryPaper extends CustomPainter {
  const _DiaryPaper(this.color);
  final Color color;
  @override
  void paint(Canvas canvas, Size size) {
    final brush = Paint()..color = color.withValues(alpha: .055);
    for (double y = 9; y < size.height; y += 18) {
      for (double x = 9; x < size.width; x += 18) {
        canvas.drawCircle(Offset(x, y), .8, brush);
      }
    }
  }

  @override
  bool shouldRepaint(_DiaryPaper old) => old.color != color;
}

class _DiaryWave extends CustomPainter {
  const _DiaryWave(this.levels, this.color);
  final Color color;
  final List<double> levels;
  @override
  void paint(Canvas canvas, Size size) {
    final pen = Paint()
      ..color = color
      ..strokeCap = StrokeCap.round
      ..strokeWidth = 2;
    for (int i = 0; i < 18; i++) {
      final x = size.width * (i + .5) / 18;
      final half = i < levels.length ? 1 + levels[i] * 16 : 1.0;
      canvas.drawLine(Offset(x, 20 - half), Offset(x, 20 + half), pen);
    }
  }

  @override
  bool shouldRepaint(_DiaryWave old) => true;
}
