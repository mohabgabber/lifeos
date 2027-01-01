part of 'main.dart';

// Keep a bounded, short-lived working set for refinements in this search
// window. Never put private queries, content snippets or artwork on disk.
List<Json> _localTitles(List<Json?> snapshots) {
  final music = snapshots[0]?['library']?['items'];
  final page = snapshots[1]?['library']?['page'];
  return [
    if (page is Json &&
        page['cacheable'] == true &&
        page['title'] is String &&
        page['id'] is String)
      {
        'app': 'projects',
        'kind': 'project',
        'id': page['id'],
        'title': page['title'],
      },
    if (music is List)
      for (final item
          in music
              .whereType<Json>()
              .where((x) => const {'track', 'episode'}.contains(x['kind']))
              .take(400))
        if (item['data'] is Json &&
            item['data']['title'] is String &&
            item['id'] is String)
          {
            'app': 'music',
            'kind': item['kind'],
            'title': item['data']['title'],
            'id': item['id'],
            if (item['parent'] is String) 'feed': item['parent'],
          },
  ];
}

class _ResultIndex {
  Future<List<Json>>? seeding;
  (int, int)? seedScope;
  Future<List<Json>> seed(LedgerApi api) async {
    try {
      final rows = await Future.wait([
        api.readShelf('music'),
        api.readShelf('projects'),
      ]);
      for (final snapshot in rows) {
        if (snapshot == null) {
          continue;
        }
        final auth = snapshot['access'];
        final end = DateTime.tryParse(
          auth['sessionUntil'] ?? auth['expiresAt'] ?? '',
        );
        if (end == null || end.difference(DateTime.now()).inSeconds < 50) {
          return [];
        }
      }
      return await compute(_localTitles, rows);
    } catch (_) {
      return [];
    }
  }

  final Map<String, ({String words, Json hit})> _rows = {};
  final Map<String, Set<String>> _prefix = {};
  final Map<String, int> _visits = {};
  int revision = -1, generation = -1;
  DateTime until = DateTime(0);
  String key(Json x) => [x['app'], x['id'], x['kind'], x['archive']].join('/');
  void clear() {
    _rows.clear();
    _prefix.clear();
    _visits.clear();
    revision = -1;
  }

  String normalize(String s) => s
      .toLowerCase()
      .replaceAll(RegExp('[أإآ]'), 'ا')
      .replaceAll('ى', 'ي')
      .replaceAll('ة', 'ه')
      .replaceAll(RegExp(r'[ً-ٟـ]'), '');
  String currentApp = '';
  bool allowed(LedgerApi a) =>
      a.accessRevision == revision &&
      a.searchGeneration == generation &&
      a.token.isNotEmpty &&
      !a.obscured.value &&
      DateTime.now().isBefore(until);
  void feed(LedgerApi a, List<Json> live, String query) {
    if (!allowed(a)) {
      clear();
    }
    if (a.token.isEmpty || a.obscured.value) {
      return;
    }
    if (_rows.isEmpty) {
      until = DateTime.now().add(const Duration(seconds: 45));
    }
    currentApp = a.appearanceRoute;
    revision = a.accessRevision;
    generation = a.searchGeneration;
    // A fresh response replaces matching stale entries, including deletions.
    final term = normalize(query.trim());
    final seen = live.map(key).toSet();
    final removed = _rows.keys
        .where((id) => _rows[id]!.words.contains(term) || seen.contains(id))
        .toSet();
    for (final id in removed) {
      _rows.remove(id);
    }
    for (final values in _prefix.values) {
      values.removeAll(removed);
    }
    _prefix.removeWhere((_, values) => values.isEmpty);
    for (final x in live) {
      if (!const {
            'music',
            'cinema',
            'finance',
            'learning',
            'projects',
            'daily',
          }.contains(x['app']) ||
          _rows.length >= 480) {
        continue;
      }
      final id = key(x), words = normalize(x['title'] ?? '');
      if (words.length > 600) {
        continue;
      }
      final row = <String, dynamic>{
        for (final k in [
          'app',
          'title',
          'id',
          'archive',
          'kind',
          'version',
          'ref',
          'feed',
          'stage',
          'due',
          'position',
          'updated',
          'unfinished',
          'learned',
          'lessonCount',
        ])
          if (x.containsKey(k)) k: x[k],
      };
      _rows[id] = (words: words, hit: row);
      for (var i = 0; i + 1 < words.length; i++) {
        (_prefix[words.substring(i, i + 2)] ??= <String>{}).add(id);
      }
    }
  }

  List<Json> lookup(LedgerApi a, String query) {
    if (!allowed(a)) {
      clear();
      return [];
    }
    final q = normalize(query.trim());
    if (q.length < 2) {
      return [];
    }
    final values = [
      for (final id in _prefix[q.substring(0, 2)] ?? const <String>{})
        if (_rows[id]!.words.contains(q)) _rows[id]!.hit,
    ];
    rank(values, q);
    return values.take(80).toList();
  }

  void rank(List<Json> hits, String query) {
    final q = normalize(query);
    final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    int score(Json x) {
      final v = normalize(x['title']);
      return (v == q
              ? 60
              : v.startsWith(q)
              ? 40
              : v.contains(q)
              ? 20
              : 0) +
          (x['app'] == currentApp ? 3 : 0) +
          (x['saved'] == true ? 2 : 0) +
          (x['unfinished'] == true ? 4 : 0) +
          (x['updated'] is int && now - x['updated'] < 604800 ? 2 : 0) +
          math.min(6, _visits[key(x)] ?? 0);
    }

    final indexes = {for (final (i, x) in hits.indexed) key(x): i};
    hits.sort((a, b) {
      final d = score(b) - score(a);
      return d == 0 ? indexes[key(a)]! - indexes[key(b)]! : d;
    });
  }
}

Json? spotlightCommand(String input, DateTime now) {
  final text = input
      .trim()
      .replaceAllMapped(
        RegExp('[٠-٩]'),
        (m) => (m[0]!.codeUnitAt(0) - 1632).toString(),
      )
      .replaceAll('٫', '.');
  final i = text.indexOf(RegExp(r'\s'));
  if (i < 1) {
    return null;
  }
  final verb = const {
    'focus': 'Focus',
    'تركيز': 'Focus',
    'timer': 'Countdown',
    'مؤقت': 'Countdown',
    'water': 'Water',
    'ماء': 'Water',
    'مياه': 'Water',
    'expense': 'Expense',
    'مصروف': 'Expense',
    'weight': 'Weight',
    'وزن': 'Weight',
    'task': 'Task',
    'مهمة': 'Task',
    'play': 'Play',
    'شغل': 'Play',
    'review': 'Review',
    'مراجعة': 'Review',
  }[text.substring(0, i).toLowerCase()];
  if (verb == null) {
    return null;
  }
  var title = text.substring(i).trim();
  if (title.isEmpty) {
    return null;
  }
  if (verb == 'Task') {
    final tomorrow = RegExp(
      r'\s+(tomorrow|غدا|غدًا|بكرة)$',
      caseSensitive: false,
    );
    final due = tomorrow.hasMatch(title);
    return {
      'kind': verb,
      'title': title.replaceFirst(tomorrow, ''),
      if (due) 'date': DateTime(now.year, now.month, now.day + 1, 9),
    };
  }
  if (verb == 'Play' || verb == 'Review') {
    return {'kind': verb, 'title': title};
  }
  final parts = title.split(RegExp(r'\s+'));
  final value = double.tryParse(parts.first);
  if (value == null || !value.isFinite || value <= 0) {
    return null;
  }
  if (verb == 'Focus' || verb == 'Countdown') {
    if (value != value.round() ||
        value > (verb == 'Focus' ? 180 : 240) ||
        parts.length > 1) {
      return null;
    }
    return {'kind': verb, 'minutes': value.toInt()};
  }
  if (verb != 'Expense' && parts.length > 1) {
    return null;
  }
  return {
    'kind': verb,
    'quantity': parts.first,
    'title': parts.skip(1).join(' '),
  };
}

KeyEventResult _spotlightKeys(GlobalKey<_LibraryDeskState> desk, KeyEvent e) {
  if (e is KeyUpEvent) {
    return KeyEventResult.ignored;
  }
  final x = desk.currentState;
  if (x == null || x.mode != 'search' || x.visibleHits.isEmpty) {
    return KeyEventResult.ignored;
  }
  final dir = e.logicalKey == LogicalKeyboardKey.arrowDown
      ? 1
      : e.logicalKey == LogicalKeyboardKey.arrowUp
      ? -1
      : 0;
  if (dir == 0) {
    return KeyEventResult.ignored;
  }
  x.move(dir);
  return KeyEventResult.handled;
}

extension _SearchPanel on _LibraryDeskState {
  Widget commandTile(Json command) {
    final kind = command['kind'];
    final minutes = command['minutes'];
    final unit = kind == 'Water'
        ? 'ml'
        : kind == 'Weight'
        ? 'kg'
        : '';
    final content = [
      if (minutes != null) '$minutes min',
      if (command['quantity'] != null)
        [command['quantity'], unit].join(' ').trim(),
      if (command['title']?.isNotEmpty == true) command['title'],
      if (command['date'] != null) DateFormat.MMMd().format(command['date']),
    ].join(' · ');
    return Card(
      child: ListTile(
        leading: const Icon(Icons.bolt_rounded),
        title: Text('$kind · $content'),
        subtitle: Text(
          minutes != null ? 'Set up time in Daily' : 'Review before saving',
        ),
        trailing: const Icon(Icons.chevron_right),
        onTap: () {
          if (minutes != null) {
            visit({
              'app': 'daily',
              'kind': 'clockSetup',
              'minutes': minutes,
              'mode': kind,
            });
          } else {
            _quickCapture(
              context,
              widget.api,
              initialKind: kind,
              initialTitle: command['title'],
              initialDate: command['date'],
              initialQuantity: command['quantity'],
            );
          }
        },
      ),
    );
  }

  Widget searchPanel() {
    final selected = visibleHits[cursor.clamp(0, visibleHits.length - 1)];
    final wide = windowsClient && MediaQuery.sizeOf(context).width > 850;
    String caption(Json x) => [
      _appLabels[x['app']] ?? x['app'],
      x['kind'],
      if (x['tags']?.isNotEmpty == true) x['tags'],
    ].join(' · ');
    Widget artwork(Json x) {
      final api = widget.api, rev = loadedAccess;
      final movie = x['app'] == 'cinema' && x['poster'] != null;
      final music =
          x['app'] == 'music' && (x['art'] != null || x['feed'] != null);
      if (!movie && !music) {
        return appIcon(x['app']);
      }
      final id = movie
          ? 'cinema/false/${x['poster']}'
          : x['art'] != null
          ? 'music/${x['art']}'
          : 'feed/desk/${x['feed']}/${x['version']}';
      bool allowed() =>
          mounted &&
          rev == api.accessRevision &&
          !api.obscured.value &&
          loadedAccess == rev;
      return ClipRRect(
        borderRadius: BorderRadius.circular(12),
        child: ArtView(
          api: api,
          id: id,
          key: ValueKey(id),
          fetch: () async {
            if (!allowed()) {
              throw const ApiFailure('Access expired.');
            }
            final ticket = movie
                ? await api.cinema(
                    'stream',
                    body: {'id': x['id'], 'asset': x['poster']},
                  )
                : await api.post('v1/music/stream', {
                    'id': x['art'] == null ? x['feed'] : x['id'],
                    'slot': 'art',
                  });
            if (!allowed()) {
              throw const ApiFailure('Access expired.');
            }
            return movie
                ? api.cinemaBytes(ticket['path'])
                : api.musicBytes(ticket['path']);
          },
          builder: (_, snap) => snap.hasData && allowed()
              ? Image.memory(
                  snap.data!,
                  width: 84,
                  height: movie ? 122 : 84,
                  fit: BoxFit.cover,
                  cacheWidth: 180,
                  errorBuilder: (_, e, s) => appIcon(x['app']),
                )
              : appIcon(x['app']),
        ),
      );
    }

    Widget preview(Json x, VoidCallback open) => Card(
      margin: const EdgeInsets.only(left: 12),
      child: SingleChildScrollView(
        primary: false,
        padding: const EdgeInsets.all(18),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            artwork(x),
            gap(14),
            Text(x['title'], style: headline),
            gap(6),
            Text(caption(x), style: muted),
            if ((x['snippet'] ?? '').toString().isNotEmpty) ...[
              gap(),
              Text(x['snippet']),
            ],
            if ((x['stage'] ?? '') != '') ...[
              gap(),
              Text(titleCase(x['stage'])),
            ],
            if (DateTime.tryParse(x['due'] ?? '') != null) ...[
              gap(),
              Text('Due ${humanDay(x['due'])}'),
            ],
            if (x['lessonCount'] is int) ...[
              gap(),
              Text(
                "${x['learned'] ?? 0} of ${x['lessonCount']} lessons complete",
              ),
            ],
            if (x['position'] is num &&
                ['music', 'cinema'].contains(x['app'])) ...[
              gap(),
              Text(
                'Resume at ${Duration(seconds: number(x['position']).toInt()).toString().split('.').first}',
              ),
            ],
            gap(16),
            FilledButton.icon(
              onPressed: open,
              icon: const Icon(Icons.arrow_forward_rounded),
              label: Text(
                x['position'] != null
                    ? 'Resume'
                    : x['app'] == 'music'
                    ? 'Play'
                    : 'Open',
              ),
            ),
          ],
        ),
      ),
    );
    return SizedBox(
      height: math.min(380.0, MediaQuery.sizeOf(context).height * .42),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Expanded(
            flex: 3,
            child: ListView.builder(
              controller: results,
              primary: false,
              itemCount:
                  visibleHits.length +
                  (hits.length > visibleHits.length ? 1 : 0),
              itemBuilder: (context, i) {
                if (i == visibleHits.length) {
                  return TextButton(
                    onPressed: showAll,
                    child: const Text('Show more'),
                  );
                }
                final x = visibleHits[i];
                return ListTile(
                  selected: i == cursor,
                  selectedTileColor: Theme.of(context)
                      .colorScheme
                      .primaryContainer
                      .withValues(alpha: .36),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(13),
                  ),
                  leading: appIcon(x['app']),
                  title: Text(
                    x['title'],
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: Text(
                    caption(x),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  onTap: () => visit(x),
                  trailing: IconButton(
                    tooltip: 'Preview',
                    icon: const Icon(Icons.info_outline),
                    onPressed: () {
                      if (wide) {
                        selectHit(i);
                        return;
                      }
                      showModalBottomSheet<bool>(
                        context: context,
                        useSafeArea: true,
                        builder: (c) =>
                            preview(x, () => Navigator.pop(c, true)),
                      ).then((open) {
                        if (open == true && mounted && hits.contains(x)) {
                          visit(x);
                        }
                      });
                    },
                  ),
                );
              },
            ),
          ),
          if (wide)
            Expanded(flex: 2, child: preview(selected, () => visit(selected))),
        ],
      ),
    );
  }
}
