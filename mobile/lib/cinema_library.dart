part of 'main.dart';

Future<bool> confirmCinemaRemoval(
  BuildContext context,
  String action,
) => switch (action) {
  'delete' => confirm(
    context,
    'Delete this video?',
    'The original video and watch progress will be deleted from your server immediately. This cannot be undone.',
    proceed: 'Delete',
  ),
  'erase' => confirm(
    context,
    'Erase original?',
    'Permanently erase these bytes and any watch progress.',
    proceed: 'Erase',
  ),
  'remove' => confirm(
    context,
    'Remove from library?',
    'Keep the original on your server. You can restore it or erase it later.',
  ),
  _ => Future.value(false),
};

Future<Uint8List?> chooseCinemaCover() async {
  const limit = 10 * 1024 * 1024;
  final file = await pickFile(maxBytes: limit);
  if (file == null) {
    return null;
  }
  final data = file.bytes;
  final jpeg =
      data.length > 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff;
  const magic = [137, 80, 78, 71, 13, 10, 26, 10];
  final png =
      data.length > magic.length &&
      magic.asMap().entries.every((e) => data[e.key] == e.value);
  if (data.length > limit || !(jpeg || png)) {
    throw const ApiFailure('Choose a JPG or PNG up to 10 MiB.');
  }
  return data;
}

String _title(Json x) => x['metadata']['title'] as String;
String _meta(Json x, Json? group) {
  final m = x['metadata'] as Json;
  final slot = group?['slots']?[x['id']];
  final serial = group?['type'] == null
      ? m['episode'] != null
      : _showType(group!);
  final season = slot?['season'] ?? m['season'] ?? 1;
  final episode = slot?['episode'] ?? m['episode'];
  return [
    if (serial && episode != null)
      season == 0 ? 'Special E$episode' : 'S$season E$episode',
    if (serial && group == null) m['series'],
    if (_filmType(group) && group?['type'] == 'Movie franchise')
      'Movie · Part ${slot?['part'] ?? 1}'
    else
      group?['type'] ?? (serial ? 'Episode' : m['kind']),
    m['year'],
    m['genre'],
    m['edition'],
    "${m['age']}+",
    if (m['rating'] != null) "★ ${m['rating']}",
  ].where((v) => v != null && v != '').join(' · ');
}

extension _CinemaLibrary on _CinemaState {
  Future<void> mark(Json movie, Json changes) async {
    final revision = generation;
    final p = {...Json.of(movie['progress']), ...changes};
    await call('progress', {'id': movie['id'], 'progress': p});
    if (valid(revision)) {
      redraw(() => movie['progress'] = p);
    }
  }

  Future<void> setWatched(Json movie, bool watched) async {
    final rev = generation;
    final progress = {
      ...Json.of(movie['progress']),
      'position': 0,
      'watched': watched,
      'playedAt': DateTime.now().toUtc().toIso8601String(),
    };
    await call('progress', {
      'id': movie['id'],
      'progress': progress,
      'playing': true,
    });
    if (valid(rev)) {
      redraw(() => movie['progress'] = progress);
    }
  }

  void showDetails(Json x, [List<Json>? playlist]) => redraw(() {
    selected = x['id'];
    sourcePlaylist = [
      if (playlist != null)
        for (final item in playlist) item['id'] as String,
    ];
  });

  Future<void> remove(Json x, String action) async {
    final revision = generation;
    if (action != 'restore') {
      final approved = await confirmCinemaRemoval(context, action);
      if (!approved || !valid(revision)) {
        return;
      }
    }
    await call(action, {
      'id': x['id'],
      'confirm': true,
      'version': x['version'],
    });
    if (!valid(revision)) {
      return;
    }
    if (saved.contains(x['id']) || partialDownloads.containsKey(x['id'])) {
      await _media.invokeMethod('delete', {
        'id': _localID(cinemaDevice, x['id']),
      });
    }
    if (valid(revision)) {
      redraw(() => selected = '');
      await reload();
    }
  }

  Future<void> editMovie(Json x) async {
    final revision = generation;
    final m = Json.of(x['metadata']);
    m['shared'] = x['shared'];
    m['markers'] = rows(m['chapters'])
        .map((c) => "${c['seconds']} ${c['name']}")
        .join('\n');
    const numbers = {
      'year': 'Year',
      'age': 'Minimum age',
      'rating': 'Rating out of 10',
    };
    const strings = {
      'title': 'Title',
      'alternate': 'Alternate title',
      'description': 'Description',
      'genre': 'Genre',
      'cast': 'Cast',
      'country': 'Country',
      'language': 'Language',
      'tags': 'Tags',
      'folder': 'Folder',
      'edition': 'Edition or cut',
      'markers': 'Chapters · seconds then name, one per line',
    };
    final values = await fields(
      'Edit title',
      m,
      (f, rebuild) => [
        for (final item in strings.entries)
          input(
            f,
            item.key,
            item.value,
            optional: item.key != 'title',
            lines: ['description', 'markers'].contains(item.key) ? 3 : 1,
          ),
        for (final item in numbers.entries)
          input(
            f,
            item.key,
            item.value,
            optional: item.key != 'age',
            numeric: true,
          ),
      ],
    );
    if (!valid(revision) || values == null) {
      return;
    }
    final shared = values.remove('shared') == true;
    final markers = values
        .remove('markers')
        .toString()
        .split('\n')
        .where((s) => s.trim().isNotEmpty);
    values['chapters'] = [
      for (final line in markers)
        {
          'seconds': num.tryParse(line.split(' ').first) ?? -1,
          'name': line.split(' ').skip(1).join(' '),
        },
    ];
    for (final k in numbers.keys) {
      final raw = values[k]?.toString() ?? '';
      if (raw.isEmpty) {
        values.remove(k);
      } else {
        values[k] = num.tryParse(raw) ?? -1;
      }
    }

    await call('metadata', {
      'id': x['id'],
      'metadata': values,
      'shared': shared,
      'confirm': shared,
      'version': x['version'],
    });
    if (valid(revision)) {
      await reload();
    }
  }

  Future<void> playlist(Json x) async {
    final p = x['progress'];
    final revision = generation;
    final f = await fields(
      'My preferences',
      {
        'names': (p['playlists'] as List? ?? []).join(', '),
        'rating': "${p['rating'] ?? 0}",
      },
      (f, rebuild) => [
        input(f, 'names', 'Playlists · comma separated', optional: true),
        pick(f, 'rating', 'My rating', {
          '0': 'Unrated',
          for (int i = 1; i <= 5; i++) '$i': '$i / 5',
        }, (_) => rebuild()),
      ],
    );
    if (!valid(revision) || f == null) {
      return;
    }
    await mark(x, {
      'playlists': (f['names'] as String)
          .split(',')
          .map((s) => s.trim())
          .where((s) => s.isNotEmpty)
          .toSet()
          .toList(),
      'rating': int.parse(f['rating']),
    });
  }

  Future<Uint8List> artwork(Json x, String asset) async {
    final revision = generation;
    final t = await call('stream', {'id': x['id'], 'asset': asset});
    if (!valid(revision)) {
      throw const ApiFailure('Access expired.');
    }
    return api.cinemaBytes(t['path']);
  }

  Future<Uint8List> collectionArtwork(String id) async {
    final stamp = generation;
    final data = await call('cover', {
      'collection': {'id': id},
    });
    if (!valid(stamp)) {
      throw const ApiFailure('Access expired.');
    }
    return base64Decode(data['image']);
  }

  bool canMatch(Json x) =>
      allowed &&
      !private &&
      x['state'] == 'ready' &&
      x['purpose'] == 'video' &&
      cinemaTypes[x['id']] != 'Personal videos' &&
      x['metadata']['tags']?.toString().trim().toLowerCase() != 'youtube' &&
      const [
        'Film',
        'Series',
        'Episode',
        'Documentary',
      ].contains(x['metadata']['kind']);

  String matchKey(Json x, Json? group) => [
    x['id'],
    x['version'],
    group?['type'],
    group?['slots']?[x['id']]?['season'],
    group?['slots']?[x['id']]?['episode'],
  ].join('/');

  Future<Json> catalog(Json x, Json? group, [String artwork = '']) {
    if (!canMatch(x)) {
      return Future.value(<String, dynamic>{});
    }
    final key = matchKey(x, group) + artwork;
    final cached = catalogMatches[key];
    if (cached != null) {
      return cached;
    }
    if (catalogMatches.length >= 64) {
      catalogMatches.remove(catalogMatches.keys.first);
    }
    final rev = generation;
    return catalogMatches[key] = () async {
      try {
        final response = jsonDecode(
          utf8.decode(
            await ArtDisk.read(api, 'catalog/$key', () async {
              final value = await call('catalog', {
                'id': x['id'],
                'artwork': artwork,
                if (artwork == 'episode')
                  'shelf': {
                    'slots': {x['id']: group?['slots']?[x['id']]},
                  },
                if (group != null &&
                    group['type'] == null &&
                    (group['revision'] ?? 0) > 0)
                  'collection': {'id': group['id']},
              });
              return Uint8List.fromList(utf8.encode(jsonEncode(value)));
            }),
          ),
        ) as Json;
        if (valid(rev)) {
          return response;
        }
      } catch (_) {
        if (valid(rev)) {
          catalogMatches.remove(key);
        }
      }
      return <String, dynamic>{};
    }();
  }

  Widget synopsis(Json x, {Json? group, bool preview = false}) {
    final meta = x['metadata'];
    final manual =
        (group == null ||
            group['items'].length == 1 ||
            meta['kind'] == 'Series')
        ? (meta['description'] ?? '').toString().trim()
        : '';
    Widget paragraph(String text) => text.isEmpty
        ? const SizedBox.shrink()
        : Padding(
            padding: const EdgeInsets.only(top: 9),
            child: Text(
              text,
              style: preview
                  ? muted.copyWith(color: Colors.white, height: 1.35)
                  : labelStyle.copyWith(height: 1.45),
              maxLines: preview ? 3 : null,
              overflow: preview ? TextOverflow.ellipsis : null,
            ),
          );
    if (manual.isNotEmpty || !canMatch(x)) {
      return paragraph(manual);
    }
    return FutureBuilder<Json>(
      key: ValueKey('description/${matchKey(x, group)}'),
      future: catalog(x, group),
      builder: (_, snap) => paragraph(snap.data?['description'] ?? ''),
    );
  }

  Future<Uint8List> privateFrame(String id) {
    final rev = generation;
    final cached = frameCache.remove(id);
    if (cached != null) {
      return frameCache[id] = cached;
    }
    if (frameCache.length >= 48) {
      frameCache.remove(frameCache.keys.first);
    }
    return frameCache[id] = () async {
      try {
        final data = await call('thumbnail', {'id': id});
        if (!valid(rev) || !private || !privateFrames.contains(id)) {
          throw const ApiFailure('Access expired.');
        }
        return base64Decode(data['image']);
      } catch (_) {
        if (valid(rev)) {
          frameCache.remove(id);
        }
        rethrow;
      }
    }();
  }

  Widget coverArt(
    Json x, {
    bool wide = false,
    Json? group,
    bool episode = false,
  }) {
    final meta = x['metadata'];
    final own = !episode && group?['hasCover'] == true;
    final String? ref = own
        ? "collection/${group!['coverId'] ?? group['id']}/${group['coverStamp'] ?? group['revision']}"
        : wide
        ? meta['backdrop'] ?? meta['poster']
        : meta['poster'] ?? meta['backdrop'];
    final fallback = Container(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            const [
              Color(0xff904534),
              Color(0xff295467),
              Color(0xff614873),
              Color(0xff7c5437),
              Color(0xff25665a),
            ][x['id'].toString().hashCode % 5],
            const Color(0xff171620),
          ],
        ),
      ),
      child: Center(
        child: Icon(
          Icons.local_movies_outlined,
          size: wide ? 78 : 45,
          color: Colors.white54,
        ),
      ),
    );
    if (ref == null || ref.isEmpty) {
      if (private && privateFrames.contains(x['id'])) {
        return FutureBuilder<Uint8List>(
          key: ValueKey(('frame', generation, x['id'])),
          future: privateFrame(x['id']),
          builder: (_, snapshot) => snapshot.hasData
              ? Image.memory(
                  snapshot.data!,
                  fit: BoxFit.cover,
                  cacheWidth: wide ? 640 : 320,
                  errorBuilder: (_, _, _) => fallback,
                )
              : fallback,
        );
      }
      if (!canMatch(x)) {
        return fallback;
      }
      return FutureBuilder<Json>(
        key: ValueKey('poster/${matchKey(x, group)}'),
        future: catalog(
          x,
          group,
          episode
              ? 'episode'
              : wide
              ? 'wide'
              : '',
        ),
        builder: (_, snap) {
          final data = snap.data;
          if (data == null || data['image'] == null) {
            return fallback;
          }
          final poster = data['posterBytes'] ??= base64Decode(data['image']);
          return Image.memory(
            poster,
            fit: BoxFit.cover,
            cacheWidth: wide ? 960 : 384,
            errorBuilder: (_, e, stack) => fallback,
          );
        },
      );
    }
    return ArtView(
      api: api,
      id: 'cinema/$private/$ref',
      fetch: () => own
          ? collectionArtwork(group!['coverId'] ?? group['id'])
          : artwork(x, ref),
      builder: (_, snap) => snap.hasData
          ? Image.memory(
              snap.data!,
              fit: BoxFit.cover,
              cacheWidth: wide ? 1080 : 384,
              errorBuilder: (ctx, e, stack) => fallback,
            )
          : fallback,
    );
  }

  List<Json> groupMovies(Json group) {
    final byId = {for (final x in movies) x['id']: x};
    return [
      for (final id in group['items'])
        if (byId[id] != null) byId[id]!,
    ];
  }

  Json? groupFor(String id) => privateCollections
      .where((x) => (x['items'] as List).contains(id))
      .firstOrNull;
  Future<void> editCollection(Json group) async {
    final revision = generation;
    final items = groupMovies(group);
    final typed = group['type'] != null;
    final sections = Json.of(group['sections'] ?? <String, dynamic>{});
    final chosen = <String>{};
    final slots = <String, dynamic>{
      if (typed)
        for (final x in items)
          x['id'] as String: Json.of(group['slots'][x['id']]),
    };
    void assign(int n, VoidCallback rebuild, Json form) {
      int next = 0;
      for (final item in items) {
        final slot = slots[item['id']];
        if (slot['season'] == n && !chosen.contains(item['id'])) {
          next = math.max(next, (slot['through'] ?? slot['episode']) as int);
        }
      }
      for (final item in items) {
        if (chosen.contains(item['id'])) {
          final s = slots[item['id']];
          final span = math
              .max(
                0,
                number(s['through']).toInt() - number(s['episode']).toInt(),
              )
              .clamp(0, 30);
          s['season'] = n;
          s['episode'] = ++next;
          if (span > 0) {
            next += span;
            s['through'] = next;
          } else {
            s.remove('through');
          }
          s.remove('estimate');
        }
      }
      chosen.clear();
      form['order'] = 'episodes';
      rebuild();
    }

    final result = await fields(
      group['id'] == '' ? 'New collection' : 'Edit collection',
      {
        'name': group['name'],
        'type': group['type'],
        'order': group['order'],
        'seasonArt': '',
      },
      (f, rebuild) => [
        input(f, 'name', 'Collection name'),
        if (typed) ...groupControls(f, group, slots, items, rebuild),
        if (typed && _showType(f)) ...[
          Wrap(
            spacing: 6,
            children: [
              for (final n in (<int>{
                ...sections.keys.map(int.parse),
                for (final item in items) slots[item['id']]['season'] as int,
              }.toList()..sort()))
                DragTarget<String>(
                  onAcceptWithDetails: (d) {
                    if (!chosen.contains(d.data)) {
                      chosen
                        ..clear()
                        ..add(d.data);
                    }
                    assign(n, rebuild, f);
                  },
                  builder: (_, pending, _) => ActionChip(
                    backgroundColor: pending.isEmpty ? null : mint,
                    label: Text(
                      sections['$n'] ?? (n == 0 ? 'Specials' : 'Season $n'),
                    ),
                    onPressed: () async {
                      if (chosen.isNotEmpty) {
                        assign(n, rebuild, f);
                        return;
                      }
                      final r = await fields('Rename section', {
                        'name': sections['$n'] ?? 'Season $n',
                      }, (v, _) => [input(v, 'name', 'Name')]);
                      if (r != null && valid(revision)) {
                        sections['$n'] = r['name'];
                        rebuild();
                      }
                    },
                  ),
                ),
              ActionChip(
                label: const Text('+ Season'),
                onPressed: () async {
                  final n =
                      1 +
                      [
                        0,
                        ...sections.keys.map(int.parse),
                        for (final item in items)
                          slots[item['id']]['season'] as int,
                      ].reduce(math.max);
                  final r = await fields('New section', {
                    'name': 'Season $n',
                  }, (v, _) => [input(v, 'name', 'Name')]);
                  if (r != null && valid(revision)) {
                    final key =
                        int.tryParse(
                          RegExp(
                                r'^Season (\d+)$',
                                caseSensitive: false,
                              ).firstMatch(r['name'])?.group(1) ??
                              '',
                        ) ??
                        n;
                    sections['$key'] = r['name'];
                    assign(key, rebuild, f);
                  }
                },
              ),
            ],
          ),
          Text(
            chosen.isEmpty
                ? 'Hold an episode and drop on a season, or select several.'
                : 'Select a season for ${chosen.length} episodes',
            style: muted,
          ),
        ],
        Builder(
          builder: (ctx) {
            final data = f['coverPhoto'] as Uint8List?;
            final key = group['seasons']?[f['seasonArt']];
            final has =
                data?.isNotEmpty ??
                (f['seasonArt'] == ''
                    ? group['hasCover'] == true
                    : key != null && key != '');
            return Row(
              children: [
                if (has)
                  ClipRRect(
                    borderRadius: BorderRadius.circular(9),
                    child: SizedBox(
                      width: 60,
                      height: 90,
                      child: data == null
                          ? coverArt(
                              items.first,
                              group: key == null
                                  ? group
                                  : {
                                      ...group,
                                      'coverId': key,
                                      'coverStamp': null,
                                      'hasCover': true,
                                    },
                            )
                          : Image.memory(
                              data,
                              fit: BoxFit.cover,
                              cacheWidth: 200,
                              errorBuilder: (_, e, s) =>
                                  const Icon(Icons.broken_image_outlined),
                            ),
                    ),
                  ),
                Expanded(
                  child: TextButton.icon(
                    icon: const Icon(Icons.add_photo_alternate_outlined),
                    label: Text(has ? 'Change cover' : 'Add cover'),
                    onPressed: () async {
                      try {
                        final bytes = await chooseCinemaCover();
                        if (bytes == null || !ctx.mounted || !valid(revision)) {
                          return;
                        }
                        f['coverPhoto'] = bytes;
                        rebuild();
                      } on ApiFailure catch (e) {
                        if (ctx.mounted && valid(revision)) {
                          notice(ctx, e.reason);
                        }
                      } catch (_) {
                        if (ctx.mounted && valid(revision)) {
                          notice(
                            ctx,
                            'Could not read the cover. Choose a JPG or PNG saved on this device.',
                          );
                        }
                      }
                    },
                  ),
                ),
                if (has)
                  IconButton(
                    tooltip: 'Remove cover',
                    icon: const Icon(Icons.delete_outline),
                    onPressed: () {
                      f['coverPhoto'] = Uint8List(0);
                      rebuild();
                    },
                  ),
                if (data != null)
                  IconButton(
                    tooltip: 'Undo cover change',
                    icon: const Icon(Icons.undo),
                    onPressed: () {
                      f.remove('coverPhoto');
                      rebuild();
                    },
                  ),
              ],
            );
          },
        ),
        gap(),
        Row(
          children: [
            const Icon(Icons.lock_outline, size: 16),
            gapX(6),
            Text(
              group['household'] == true
                  ? 'Household · Play order'
                  : 'Private · Play order',
              style: muted,
            ),
          ],
        ),
        gap(),
        SizedBox(
          height: math.min(
            380.0,
            math.min(
              MediaQuery.sizeOf(context).height * .43,
              items.length * 64.0,
            ),
          ),
          child: ReorderableListView.builder(
            itemCount: items.length,
            buildDefaultDragHandles: false,
            onReorderItem: (from, to) {
              final item = items.removeAt(from);
              items.insert(to, item);
              f['order'] = 'manual';
              rebuild();
            },
            itemBuilder: (ctx, i) => ListTile(
              key: ValueKey(items[i]['id']),
              onTap:
                  typed &&
                      (_showType(f) ||
                          f['type'] == 'Movie franchise' ||
                          f['type'] == 'Documentary')
                  ? () => editSlot(slots[items[i]['id']], f, rebuild)
                  : null,
              subtitle:
                  typed &&
                      (_showType(f) ||
                          f['type'] == 'Movie franchise' ||
                          f['type'] == 'Documentary')
                  ? Text(
                      _showType(f)
                          ? "S${slots[items[i]['id']]['season']} E${slots[items[i]['id']]['episode']} · Edit"
                          : "Part ${slots[items[i]['id']]['part']} · Edit",
                    )
                  : null,
              contentPadding: EdgeInsets.zero,
              leading: typed && _showType(f)
                  ? Checkbox(
                      value: chosen.contains(items[i]['id']),
                      onChanged: (v) {
                        if (v == true) {
                          chosen.add(items[i]['id']);
                        } else {
                          chosen.remove(items[i]['id']);
                        }
                        rebuild();
                      },
                    )
                  : Text('${i + 1}', style: muted),
              minLeadingWidth: 24,
              title: typed && _showType(f)
                  ? LongPressDraggable<String>(
                      data: items[i]['id'],
                      feedback: Material(
                        child: Padding(
                          padding: const EdgeInsets.all(12),
                          child: Text(_title(items[i])),
                        ),
                      ),
                      child: Text(
                        _title(items[i]),
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                      ),
                    )
                  : Text(
                      _title(items[i]),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
              trailing: ReorderableDragStartListener(
                index: i,
                child: const SizedBox(
                  width: 48,
                  height: 48,
                  child: Icon(Icons.drag_handle),
                ),
              ),
            ),
          ),
        ),
      ],
      button: 'Save collection',
    );
    if (!valid(revision) || result == null) {
      return;
    }
    try {
      if (items.isEmpty) {
        throw const ApiFailure('Choose at least one video.');
      }
      if (group['household'] == true &&
          items.any((x) => !(group['items'] as List).contains(x['id']))) {
        if (!mounted ||
            !await confirm(
              context,
              'Share new additions?',
              'These videos will be shared with the household.',
              proceed: 'Share',
            ) ||
            !valid(revision)) {
          return;
        }
      }
      final resultId = await call(
        typed ? 'layout' : 'collection',
        typed
            ? {
                'version': group['revision'],
                'operation': group['id'] == '' ? 'create' : 'edit',
                'confirm': group['household'] == true,
                'seasonArt': result['seasonArt'],
                'collection': {
                  if (result.containsKey('coverPhoto'))
                    'coverPhoto': base64Encode(result['coverPhoto']),
                },
                'shelf': {
                  ...group,
                  'name': result['name'],
                  'type': result['type'],
                  'order': result['order'],
                  'slots': slots,
                  'sections': sections,
                  'items': [for (final x in items) x['id']],
                },
              }
            : {
                'collection': {
                  'id': group['revision'] == 0 ? '' : group['id'],
                  'revision': group['revision'],
                  'name': result['name'],
                  if (result.containsKey('coverPhoto'))
                    'coverPhoto': base64Encode(result['coverPhoto']),
                  'items': [for (final x in items) x['id']],
                },
              },
      );
      if (valid(revision) && resultId['id'] != null) {
        folderId = resultId['id'];
      }
    } on ApiFailure catch (e) {
      if (e.code == 409 && valid(revision)) {
        await reload();
      }
      rethrow;
    }
    if (valid(revision)) {
      await reload();
    }
  }

  Future<void> play(
    Json x, {
    bool offline = false,
    bool implicitSeries = false,
    List<Json>? playlist,
  }) async {
    if (!private && connect.remote) {
      await pickOutput();
      return;
    }
    final revision = generation;
    final available = movies
        .where((m) => !offline || saved.contains(m['id']))
        .toList();
    if (!mounted) {
      return;
    }
    final current = available.where((v) => v['id'] == x['id']).firstOrNull;
    if (current == null) {
      notice(
        context,
        'Video unavailable. Refresh the library or check downloads.',
      );
      return;
    }
    x = current;
    if (!private) {
      api.transfers.promote('cinema', x['id']);
    }
    final group = groupFor(x['id']);
    final ids = playlist != null
        ? [for (final item in playlist) item['id'] as String]
        : queue.contains(x['id'])
        ? queue
        : selected == x['id'] && sourcePlaylist.contains(x['id'])
        ? sourcePlaylist
        : group != null
        ? [
            for (final m in cinemaSequence(groupMovies(group), group, x))
              m['id'] as String,
          ]
        : <String>[];
    final byId = {for (final m in available) m['id']: m};
    final episodes = ids.isEmpty ? cinemaEpisodeLine(available, x) : <Json>[];
    final list = ids.isNotEmpty
        ? <Json>[
            for (final id in ids)
              if (byId[id] != null) byId[id]!,
          ]
        : episodes.isNotEmpty
        ? episodes
        : available;
    // Explicit playback lists keep their order, even on a rewatch.
    final autoSeries =
        (playlist == null || implicitSeries) &&
        !queue.contains(x['id']) &&
        !(selected == x['id'] && sourcePlaylist.contains(x['id'])) &&
        _numbered(x);
    final selectedIndex = list.indexWhere((m) => m['id'] == x['id']);
    final sequence = autoSeries && selectedIndex >= 0
        ? [
            ...list.take(selectedIndex + 1),
            ...list
                .skip(selectedIndex + 1)
                .where((m) => m['progress']?['watched'] != true),
          ]
        : list;
    redraw(
      () => screen = _CinemaPlayer(
        home: this,
        items: sequence.contains(x) ? List<Json>.of(sequence) : [x],
        initial: x,
        offline: offline,
        revision: revision,
      ),
    );
    if (valid(revision)) {
      redraw(() {});
    }
  }

  List<Widget> folders() {
    final known = {for (final x in movies) x['id']: x};
    return [
      for (final g in privateCollections)
        if (page == 2 || !_soloFilm(g))
          Card(
            clipBehavior: Clip.antiAlias,
            margin: const EdgeInsets.only(bottom: 10),
            child: ListTile(
              contentPadding: const EdgeInsets.symmetric(
                horizontal: 16,
                vertical: 6,
              ),
              leading:
                  g['hasCover'] == true ||
                      canMatch(
                        known[(g['items'] as List).firstWhere(
                          known.containsKey,
                        )]!,
                      )
                  ? ClipRRect(
                      borderRadius: BorderRadius.circular(6),
                      child: SizedBox(
                        width: 38,
                        height: 56,
                        child: coverArt(
                          known[(g['items'] as List).firstWhere(
                            known.containsKey,
                          )]!,
                          group: g,
                        ),
                      ),
                    )
                  : Icon(Icons.folder_outlined, color: amber),
              title: Text(
                g['name'],
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(
                "${g['items'].length} ${g['items'].length == 1 ? 'video' : 'videos'}",
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => redraw(() => folderId = g['id']),
            ),
          ),
    ];
  }

  Widget folderPage(Json group) {
    final items = groupMovies(group);
    if (items.isEmpty) {
      return empty('No videos available.');
    }
    final pick = CinemaPick(cinemaSequence(items, group), group);
    final seasons =
        (_showType(group)
              ? items
                    .map((x) => group['slots'][x['id']]['season'] as int)
                    .toSet()
                    .toList()
              : <int>[])
          ..sort();
    final prior = selectedSeasons[group['id']];
    final season = seasons.contains(prior)
        ? prior
        : group['slots']?[pick.target['id']]?['season'];
    final artId = group['seasons']?[season.toString()];
    final section = seasons.isEmpty
        ? items
        : items
              .where((x) => group['slots'][x['id']]['season'] == season)
              .toList();
    final sets = cinemaEditions(section, group);
    final known = <int>{};
    if (seasons.isNotEmpty) {
      for (final x in section) {
        final slot = group['slots'][x['id']];
        if (slot['estimate'] == true) {
          continue;
        }
        final first = slot['episode'] as int;
        final last = (slot['through'] as int? ?? first).clamp(
          first,
          first + 30,
        );
        for (int n = first; n <= last; n++) {
          known.add(n);
        }
      }
    }
    final estimated = [
      for (final x in section)
        if (group['slots']?[x['id']]?['estimate'] == true) x,
    ];
    final gaps = [
      for (int n = 1; n < math.min(1000, known.fold<int>(0, math.max)); n++)
        if (!known.contains(n)) 'E$n',
    ].take(8);
    final start = pick.target;
    final canEdit =
        !restricted &&
        (!private || group['type'] != null) &&
        (access['age'] ?? 18) >= 18 &&
        items.every((x) => x['owned'] == true);
    return ListView.builder(
      key: ValueKey(group['id']),
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 32),
      itemCount: sets.length + 1,
      itemBuilder: (context, index) {
        if (index == 0) {
          return Container(
            margin: const EdgeInsets.only(bottom: 14),
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: const Color(0xff161924),
              borderRadius: BorderRadius.circular(22),
              border: Border.all(color: Colors.white10),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                LayoutBuilder(
                  builder: (context, bounds) {
                    final large = bounds.maxWidth > 680;
                    return ConstrainedBox(
                      constraints: BoxConstraints(minHeight: large ? 300 : 232),
                      child: Stack(
                        alignment: Alignment.bottomLeft,
                        children: [
                          Positioned.fill(
                            child: AnimatedSwitcher(
                              duration: MediaQuery.disableAnimationsOf(context)
                                  ? Duration.zero
                                  : const Duration(milliseconds: 320),
                              layoutBuilder: (current, prior) => Stack(
                                fit: StackFit.expand,
                                children: [...prior, ?current],
                              ),
                              child: KeyedSubtree(
                                key: ValueKey((group['id'], artId)),
                                child: coverArt(
                                  pick.art,
                                  wide: true,
                                  group: artId != null && artId != ''
                                      ? {
                                          ...group,
                                          'hasCover': true,
                                          'coverId': artId,
                                          'coverStamp': null,
                                        }
                                      : group,
                                ),
                              ),
                            ),
                          ),
                          const Positioned.fill(
                            child: DecoratedBox(
                              decoration: BoxDecoration(
                                gradient: LinearGradient(
                                  begin: Alignment.topCenter,
                                  end: Alignment.bottomCenter,
                                  colors: [
                                    Colors.transparent,
                                    Color(0x77080b10),
                                    Color(0xff161924),
                                  ],
                                  stops: [0, .48, 1],
                                ),
                              ),
                            ),
                          ),
                          Padding(
                            padding: EdgeInsets.fromLTRB(
                              20,
                              large ? 150 : 104,
                              20,
                              6,
                            ),
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                if (pick.slotLabel.isNotEmpty) ...[
                                  Text(
                                    '${pick.continuing ? 'UP NEXT' : 'START WITH'}   ·   ${pick.slotLabel}',
                                    style: const TextStyle(
                                      color: Color(0xffffc18d),
                                      fontSize: 12,
                                      letterSpacing: 1.5,
                                      fontWeight: FontWeight.bold,
                                    ),
                                  ),
                                  gap(8),
                                ],
                                Text(
                                  group['name'],
                                  style: TextStyle(
                                    color: Colors.white,
                                    fontWeight: FontWeight.w800,
                                    fontSize: large ? 46 : 30,
                                    letterSpacing: -1,
                                    height: 1.07,
                                  ),
                                ),
                                gap(8),
                                Text(
                                  [
                                    group['type'],
                                    if (seasons.isNotEmpty)
                                      '${seasons.length} ${seasons.length == 1 ? 'season' : 'seasons'}',
                                    '${items.length} ${items.length == 1 ? 'video' : 'videos'}',
                                  ].whereType<String>().join('   ·   '),
                                  style: muted.copyWith(color: Colors.white70),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    );
                  },
                ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(18, 0, 18, 18),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      synopsis(pick.art, group: group),
                      if (!private &&
                          selections.members.containsKey(group['id']))
                        Text(
                          selections.status(group['id'], saved.contains),
                          style: muted,
                        ),
                      gap(14),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          FilledButton.icon(
                            style: FilledButton.styleFrom(
                              backgroundColor: amber,
                              foregroundColor: Colors.black,
                            ),
                            onPressed: () => play(
                              start,
                              playlist: pick.items,
                              implicitSeries: true,
                            ),
                            icon: const Icon(Icons.play_arrow),
                            label: Text(
                              start['progress']['position'] > 0 &&
                                      start['progress']['watched'] != true
                                  ? 'Resume'
                                  : 'Play',
                            ),
                          ),
                          if (!private)
                            PopupMenuButton<String>(
                              tooltip: 'Collection downloads',
                              icon: Icon(
                                selections.members.containsKey(group['id'])
                                    ? Icons.offline_pin
                                    : Icons.download_outlined,
                              ),
                              enabled: !busy,
                              onSelected: (value) =>
                                  run(() => manageDownloads(group, value)),
                              itemBuilder: (_) => [
                                const PopupMenuItem(
                                  value: 'download',
                                  child: Text('Download'),
                                ),
                                if (selections.automatic.contains(group['id']))
                                  const PopupMenuItem(
                                    value: 'stop',
                                    child: Text('Stop automatic downloads'),
                                  )
                                else
                                  const PopupMenuItem(
                                    value: 'keep',
                                    child: Text('Keep offline'),
                                  ),
                                if (selections.members.containsKey(group['id']))
                                  const PopupMenuItem(
                                    value: 'remove',
                                    child: Text('Remove download'),
                                  ),
                              ],
                            ),
                          if (canEdit && !private && group['type'] != null)
                            IconButton(
                              tooltip: items.any((x) => x['shared'] == true)
                                  ? 'Stop sharing'
                                  : 'Share collection',
                              icon: Icon(
                                items.any((x) => x['shared'] == true)
                                    ? Icons.group
                                    : Icons.group_add_outlined,
                              ),
                              onPressed: busy
                                  ? null
                                  : () => run(() async {
                                      final rev = generation;
                                      final enable = !items.any(
                                        (x) => x['shared'] == true,
                                      );
                                      if (!await confirm(
                                            context,
                                            enable
                                                ? 'Share the entire collection?'
                                                : 'Stop sharing?',
                                            enable
                                                ? 'Eligible household members will see all titles and future additions.'
                                                : 'Household access to the whole collection will end.',
                                            proceed: enable
                                                ? 'Share'
                                                : 'Stop sharing',
                                          ) ||
                                          !valid(rev)) {
                                        return;
                                      }
                                      await call('layout', {
                                        'operation': 'share',
                                        'version': layoutVersion,
                                        'shelf': {
                                          'id': group['id'],
                                          'items': group['items'],
                                        },
                                        'shared': enable,
                                        'confirm': true,
                                      });
                                      if (valid(rev)) {
                                        await reload();
                                      }
                                    }),
                            ),
                          if (canEdit)
                            IconButton(
                              tooltip: 'Edit collection',
                              onPressed: busy
                                  ? null
                                  : () => run(() => editCollection(group)),
                              icon: const Icon(
                                Icons.edit_outlined,
                                color: Colors.white,
                              ),
                            ),
                        ],
                      ),
                      if (canEdit &&
                          group['custom'] == true &&
                          group['household'] != true)
                        TextButton(
                          onPressed: busy
                              ? null
                              : () => run(() async {
                                  final rev = generation;
                                  if (await confirm(
                                        context,
                                        'Restore automatic grouping?',
                                        'Your files and watch history will stay intact.',
                                        proceed: 'Restore',
                                      ) &&
                                      valid(rev)) {
                                    await call('layout', {
                                      'operation': 'reset',
                                      'confirm': true,
                                      'version': group['revision'],
                                      'shelf': {'id': group['id']},
                                    });
                                    if (valid(rev)) {
                                      await reload();
                                    }
                                  }
                                }),
                          child: const Text('Restore automatic grouping'),
                        ),
                      if (seasons.isNotEmpty)
                        SingleChildScrollView(
                          scrollDirection: Axis.horizontal,
                          child: Row(
                            children: [
                              for (final n in seasons)
                                Padding(
                                  padding: const EdgeInsets.only(right: 8),
                                  child: ChoiceChip(
                                    label: Text(
                                      group['sections']?['$n'] ??
                                          (n == 0 ? 'Specials' : 'Season $n'),
                                    ),
                                    selected: season == n,
                                    onSelected: (_) => redraw(
                                      () => selectedSeasons[group['id']] = n,
                                    ),
                                  ),
                                ),
                            ],
                          ),
                        ),
                      if (canEdit && estimated.isNotEmpty)
                        ListTile(
                          leading: const Icon(Icons.rule_outlined),
                          title: Text(
                            '${estimated.length} estimated episode assignments',
                          ),
                          subtitle: Text(
                            estimated.take(3).map(_title).join(' · '),
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                          ),
                          trailing: const Icon(Icons.edit_outlined),
                          onTap: busy
                              ? null
                              : () => run(() => editCollection(group)),
                        ),
                      if (gaps.isNotEmpty && season != 0)
                        Text(
                          'Missing from this season · ${gaps.join(', ')}',
                          style: muted,
                        ),
                      ...status(),
                    ],
                  ),
                ),
              ],
            ),
          );
        }
        final cuts = sets[index - 1],
            x = cinemaSequence(cuts, group).first,
            p = x['progress'];
        final slot = group['slots']?[x['id']];
        final line = cinemaSequence(items, group, x);
        final info = [
          if (_showType(group))
            "E${slot['episode']}${slot['through'] != null ? '–${slot['through']}' : ''}${slot['estimate'] == true ? ' · Estimated' : ''}"
          else if (group['type'] == 'Movie franchise')
            "Part ${slot['part']}"
          else if (_episode(x) > 0)
            'S${_season(x)} E${_episode(x)}',
          if (p['watched'] == true)
            'Watched'
          else if (p['position'] > 0)
            'Resume at ${_mediaTime(Duration(seconds: (p['position'] as num).toInt()))}',
          if (p['duration'] > 0)
            _mediaTime(Duration(seconds: (p['duration'] as num).toInt())),
        ].join(' · ');
        final current = x['id'] == start['id'] && pick.continuing;
        final large = MediaQuery.sizeOf(context).width >= 740;
        final num elapsed = p['position'] ?? 0, duration = p['duration'] ?? 0;
        final tile = Padding(
          padding: const EdgeInsets.only(bottom: 8),
          child: Material(
            color: current ? const Color(0x23ffbd80) : const Color(0x0affffff),
            borderRadius: BorderRadius.circular(15),
            clipBehavior: Clip.antiAlias,
            child: InkWell(
              onTap: () => play(x, playlist: line),
              onSecondaryTap: () => showDetails(x, line),
              onLongPress: () => showDetails(x, line),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(9, 9, 1, 9),
                child: Row(
                  children: [
                    ClipRRect(
                      borderRadius: BorderRadius.circular(10),
                      child: SizedBox(
                        width: large ? 148 : 82,
                        height: large ? 84 : 57,
                        child: Stack(
                          fit: StackFit.expand,
                          children: [
                            coverArt(
                              x,
                              wide: true,
                              group: group,
                              episode:
                                  _showType(group) && slot?['estimate'] != true,
                            ),
                            Center(
                              child: CircleAvatar(
                                radius: 15,
                                backgroundColor: Colors.black45,
                                child: Icon(
                                  p['watched'] == true
                                      ? Icons.check
                                      : Icons.play_arrow_rounded,
                                  color: Colors.white,
                                  size: 18,
                                ),
                              ),
                            ),
                            if (elapsed > 0 &&
                                duration > 0 &&
                                p['watched'] != true)
                              Positioned(
                                bottom: 0,
                                left: 0,
                                right: 0,
                                child: LinearProgressIndicator(
                                  value: (elapsed / duration).clamp(0.0, 1.0),
                                  color: const Color(0xffffbf83),
                                  backgroundColor: Colors.white12,
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                    gapX(large ? 20 : 11),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            _title(x),
                            style: labelStyle.copyWith(
                              color: current ? amber : null,
                            ),
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                          ),
                          if (info.isNotEmpty) ...[
                            gap(5),
                            Text(
                              info,
                              style: muted,
                              maxLines: 2,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ],
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: 'More options',
                      icon: const Icon(Icons.more_horiz),
                      onPressed: () => showDetails(x, line),
                    ),
                  ],
                ),
              ),
            ),
          ),
        );
        if (cuts.length == 1) {
          return tile;
        }
        return Column(
          children: [
            tile,
            ExpansionTile(
              title: Text('${cuts.length} editions'),
              children: [
                for (final v in cuts)
                  ListTile(
                    title: Text(v['metadata']['edition'] ?? _title(v)),
                    leading: const Icon(Icons.play_arrow),
                    trailing: IconButton(
                      icon: const Icon(Icons.more_horiz),
                      onPressed: () => showDetails(v),
                    ),
                    onTap: () =>
                        play(v, playlist: cinemaSequence(items, group, v)),
                  ),
              ],
            ),
          ],
        );
      },
    );
  }

  Widget shelf(String title, List<Json> items, {bool playlist = false}) {
    if (items.isEmpty) {
      return const SizedBox.shrink();
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.only(top: 18, bottom: 10),
          child: Text(title, style: heading),
        ),
        SizedBox(
          height: 255,
          child: ListView.separated(
            scrollDirection: Axis.horizontal,
            itemCount: items.length,
            separatorBuilder: (_, i) => gapX(12),
            itemBuilder: (_, i) {
              final x = items[i], p = x['progress'];
              return SizedBox(
                width: 136,
                child: InkWell(
                  onTap: () => play(x, playlist: playlist ? items : null),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      ClipRRect(
                        borderRadius: BorderRadius.circular(14),
                        child: AspectRatio(
                          aspectRatio: .72,
                          child: Stack(
                            fit: StackFit.expand,
                            children: [
                              coverArt(x),
                              if ((p['duration'] ?? 0) > 0)
                                Align(
                                  alignment: Alignment.bottomCenter,
                                  child: LinearProgressIndicator(
                                    value: p['watched'] == true
                                        ? 1.0
                                        : p['position'] / p['duration'],
                                    color: amber,
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ),
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              _title(x),
                              style: labelStyle,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                          IconButton(
                            tooltip: 'More options',
                            icon: const Icon(Icons.more_horiz, size: 19),
                            padding: EdgeInsets.zero,
                            constraints: const BoxConstraints(
                              minWidth: 40,
                              minHeight: 40,
                            ),
                            onPressed: () =>
                                showDetails(x, playlist ? items : null),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ],
    );
  }

  Widget discoveryRow(
    String title,
    List<CinemaPick> list, {
    bool wide = false,
    bool grid = false,
    String? identity,
  }) {
    if (list.isEmpty) {
      return const SizedBox.shrink();
    }
    final row = sha256
        .convert(
          utf8.encode(
            jsonEncode([cinemaDevice, private, identity ?? title, grid]),
          ),
        )
        .toString();
    return _CinemaReel(
      key: ValueKey(row),
      row: row,
      members: [
        for (final p in list) jsonEncode([p.group?['id'], p.target['id']]),
      ],
      title: title,
      count: list.length,
      wide: wide,
      grid: grid,
      card: (context, i, focus) {
        final pick = list[i],
            g = pick.group,
            x = pick.target,
            p = x['progress'];
        final num pos = p['position'] ?? 0, duration = p['duration'] ?? 0;
        final active = pos > 0 && p['watched'] != true;
        final serial = pick.serial;
        final lead = wide
            ? (active ? 'Resume' : 'Play next')
            : g == null
            ? 'Play'
            : 'Open collection';
        void more() {
          if (g != null) {
            redraw(() => folderId = g['id']);
          } else {
            showDetails(x);
          }
        }

        void openPick() {
          if (!wide && g != null) {
            more();
          } else {
            play(x, playlist: pick.items, implicitSeries: true);
          }
        }

        return _CinemaTile(
          focus: focus,
          open: openPick,
          label: '$lead ${pick.title}',
          more: more,
          moreLabel: g == null ? 'More options' : 'Open collection',
          wide: wide,
          title: pick.title,
          detail: wide && pick.slotLabel.isNotEmpty
              ? pick.slotLabel
              : pick.info,
          badge: wide
              ? (active ? pick.runtime : 'Up next')
              : serial
              ? '${pick.items.length} ep.'
              : pick.favorite
              ? 'Favorite'
              : pick.watchlist
              ? 'Saved'
              : '',
          badgeIcon: wide
              ? null
              : serial
              ? Icons.tv_outlined
              : pick.favorite
              ? Icons.favorite_outline
              : Icons.bookmark_outline,
          hasGroup: g != null,
          progress: active && duration > 0
              ? (pos / duration).clamp(0.0, 1.0)
              : null,
          child: coverArt(pick.art, group: g, wide: wide),
        );
      },
    );
  }

  Widget banner(Json x, {CinemaPick? pick, int count = 1}) {
    final p = x['progress'];
    final num pos = p['position'] ?? 0, duration = p['duration'] ?? 0;
    final active = pos > 0 && p['watched'] != true;
    final cycle = pick != null && count > 1;
    void jump(int delta) => redraw(() => feature = (feature + delta) % count);
    return LayoutBuilder(
      builder: (context, bounds) {
        final desktop = bounds.maxWidth >= 680;
        final reduced = MediaQuery.disableAnimationsOf(context);
        final margin = desktop ? 38.0 : 18.0;
        final data = pick == null
            ? _meta(x, groupFor(x['id']))
            : [
                "${x['metadata']['age']}+",
                pick.serial
                    ? 'Series'
                    : pick.group?['type'] ??
                          (pick.group == null ? 'Movie' : 'Collection'),
                (x['metadata']['genre'] as String?)?.split(',').first,
                pick.slotLabel,
                pick.runtime,
              ].where((v) => v != null && v != '').join('   ·   ');
        return CallbackShortcuts(
          bindings: {
            if (cycle) ...{
              const SingleActivator(LogicalKeyboardKey.arrowLeft): () {
                if (workspaceActive(context)) {
                  jump(-1);
                }
              },
              const SingleActivator(LogicalKeyboardKey.arrowRight): () {
                if (workspaceActive(context)) {
                  jump(1);
                }
              },
            },
          },
          child: GestureDetector(
            onHorizontalDragEnd: cycle
                ? (info) {
                    final dx = info.primaryVelocity ?? 0;
                    if (dx.abs() > 100) {
                      jump(dx < 0 ? 1 : -1);
                    }
                  }
                : null,
            child: Container(
              constraints: BoxConstraints(
                minHeight: desktop
                    ? (bounds.maxWidth * .36).clamp(360.0, 530.0)
                    : pick == null
                    ? 220
                    : 365,
              ),
              clipBehavior: Clip.antiAlias,
              decoration: BoxDecoration(
                color: const Color(0xff10121a),
                borderRadius: BorderRadius.circular(desktop ? 28 : 22),
                border: Border.all(color: Colors.white10),
              ),
              child: Stack(
                alignment: Alignment.bottomLeft,
                children: [
                  Positioned.fill(
                    child: TweenAnimationBuilder<double>(
                      key: ValueKey((x['id'], pick?.group?['id'])),
                      duration: reduced
                          ? Duration.zero
                          : const Duration(milliseconds: 420),
                      tween: Tween(begin: 0.15, end: 1.0),
                      curve: Curves.easeOutCubic,
                      builder: (context, opacity, child) =>
                          Opacity(opacity: opacity, child: child),
                      child: coverArt(
                        pick?.art ?? x,
                        group: pick?.group,
                        wide: true,
                      ),
                    ),
                  ),
                  if (desktop)
                    const Positioned.fill(
                      child: DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            colors: [
                              Color(0xf5090b13),
                              Color(0xbf0c0d14),
                              Colors.transparent,
                            ],
                            stops: [0, .34, .88],
                          ),
                        ),
                      ),
                    ),
                  Positioned.fill(
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [
                            Colors.transparent,
                            desktop
                                ? const Color(0x30070911)
                                : const Color(0x99070911),
                            const Color(0xff090b13),
                          ],
                          stops: [.12, .55, 1],
                        ),
                      ),
                    ),
                  ),
                  Padding(
                    padding: EdgeInsets.fromLTRB(
                      margin,
                      desktop
                          ? 78
                          : pick != null
                          ? 154
                          : 125,
                      margin,
                      margin,
                    ),
                    child: ConstrainedBox(
                      constraints: BoxConstraints(
                        maxWidth: desktop
                            ? math.min(630.0, bounds.maxWidth * .66)
                            : double.infinity,
                      ),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          if (pick != null) ...[
                            Row(
                              children: [
                                Container(
                                  height: 2,
                                  width: 24,
                                  color: const Color(0xffffc18d),
                                ),
                                gapX(10),
                                Expanded(
                                  child: Text(
                                    pick.continuing
                                        ? 'CONTINUE WATCHING'
                                        : 'IN THE SPOTLIGHT',
                                    style: const TextStyle(
                                      letterSpacing: 1.6,
                                      color: Color(0xffffc18d),
                                      fontWeight: FontWeight.w700,
                                      fontSize: 11,
                                    ),
                                  ),
                                ),
                              ],
                            ),
                            gap(12),
                          ],
                          Text(
                            pick?.title ?? _title(x),
                            maxLines: 3,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontWeight: FontWeight.w800,
                              color: Colors.white,
                              height: 1.04,
                              letterSpacing: desktop ? -1.7 : -.9,
                              fontSize: desktop
                                  ? (bounds.maxWidth * .046).clamp(40.0, 66.0)
                                  : 32,
                              shadows: const [
                                Shadow(blurRadius: 20, color: Colors.black45),
                              ],
                            ),
                          ),
                          gap(12),
                          Text(
                            data,
                            style: TextStyle(
                              color: Colors.white,
                              fontSize: desktop ? 15 : 13,
                              height: 1.4,
                              fontWeight: FontWeight.w500,
                            ),
                          ),
                          if (pick != null)
                            synopsis(
                              pick.art,
                              group: pick.group,
                              preview: true,
                            ),
                          if (active && duration > 0) ...[
                            gap(15),
                            SizedBox(
                              width: 305,
                              child: LinearProgressIndicator(
                                value: (pos / duration).clamp(0.0, 1.0),
                                color: const Color(0xffffc18d),
                                backgroundColor: Colors.white24,
                                minHeight: 4,
                                borderRadius: BorderRadius.circular(8),
                              ),
                            ),
                          ],
                          gap(19),
                          Wrap(
                            spacing: 8,
                            runSpacing: 8,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              FilledButton.icon(
                                style: FilledButton.styleFrom(
                                  backgroundColor: const Color(0xfffff7ef),
                                  foregroundColor: const Color(0xff111218),
                                  minimumSize: const Size(112, 46),
                                ),
                                onPressed: () => play(
                                  x,
                                  playlist: pick?.items,
                                  implicitSeries: true,
                                ),
                                icon: const Icon(
                                  Icons.play_arrow_rounded,
                                  size: 23,
                                ),
                                label: Text(
                                  active
                                      ? 'Resume'
                                      : pick?.continuing == true
                                      ? 'Play next'
                                      : 'Play',
                                ),
                              ),
                              if (pick != null && pick.group != null)
                                FilledButton.tonalIcon(
                                  style: FilledButton.styleFrom(
                                    backgroundColor: Colors.white12,
                                    foregroundColor: Colors.white,
                                    minimumSize: const Size(100, 46),
                                  ),
                                  onPressed: () => redraw(
                                    () => folderId = pick.group!['id'],
                                  ),
                                  icon: Icon(
                                    pick.serial
                                        ? Icons.playlist_play_rounded
                                        : Icons.folder_outlined,
                                  ),
                                  label: Text(
                                    pick.serial ? 'Episodes' : 'Collection',
                                  ),
                                )
                              else if (pick != null) ...[
                                FilledButton.tonal(
                                  style: FilledButton.styleFrom(
                                    backgroundColor: Colors.white12,
                                    foregroundColor: Colors.white,
                                    minimumSize: const Size(85, 46),
                                  ),
                                  onPressed: () => showDetails(x),
                                  child: const Text('Details'),
                                ),
                                IconButton.filledTonal(
                                  style: IconButton.styleFrom(
                                    backgroundColor: Colors.white12,
                                    foregroundColor: Colors.white,
                                    minimumSize: const Size(46, 46),
                                  ),
                                  tooltip: pick.watchlist
                                      ? 'Remove from watchlist'
                                      : 'Add to watchlist',
                                  onPressed: busy
                                      ? null
                                      : () => run(
                                          () => mark(x, {
                                            'watchlist': p['watchlist'] != true,
                                          }),
                                        ),
                                  icon: Icon(
                                    pick.watchlist
                                        ? Icons.check_rounded
                                        : Icons.add_rounded,
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                  if (cycle)
                    Positioned(
                      right: desktop ? 30 : 12,
                      top: desktop ? null : 12,
                      bottom: desktop ? 34 : null,
                      child: DecoratedBox(
                        decoration: BoxDecoration(
                          color: const Color(0x99070911),
                          borderRadius: BorderRadius.circular(32),
                          border: Border.all(color: Colors.white12),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            IconButton(
                              tooltip: 'Previous title',
                              onPressed: () => jump(-1),
                              icon: const Icon(
                                Icons.chevron_left_rounded,
                                color: Colors.white,
                              ),
                            ),
                            Text(
                              '${(feature % count + 1).toString().padLeft(2, '0')}  /  ${count.toString().padLeft(2, '0')}',
                              textScaler: MediaQuery.textScalerOf(context)
                                  .clamp(maxScaleFactor: 1.4),
                              style: const TextStyle(
                                color: Colors.white,
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                                letterSpacing: .3,
                              ),
                            ),
                            IconButton(
                              tooltip: 'Next title',
                              onPressed: () => jump(1),
                              icon: const Icon(
                                Icons.chevron_right_rounded,
                                color: Colors.white,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget browseControls() {
    final active = availableMinutes > 0;
    return Padding(
      padding: const EdgeInsets.only(top: 22),
      child: Row(
        children: [
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  for (final name in [
                    'For you',
                    'Movies',
                    'Series',
                    'Recently added',
                    'Favorites',
                  ])
                    Padding(
                      padding: const EdgeInsets.only(right: 7),
                      child: ChoiceChip(
                        selected: currentShelf == name,
                        showCheckmark: false,
                        side: BorderSide.none,
                        shape: const StadiumBorder(),
                        selectedColor: const Color(0xffffc18d),
                        label: Text(
                          name,
                          style: TextStyle(
                            fontWeight: FontWeight.w600,
                            color: currentShelf == name
                                ? Colors.black
                                : Colors.white,
                          ),
                        ),
                        backgroundColor: const Color(0xff1c1f29),
                        onSelected: (_) => redraw(() {
                          currentShelf = name;
                          shelfCount = 16;
                        }),
                      ),
                    ),
                ],
              ),
            ),
          ),
          gapX(6),
          PopupMenuButton<int>(
            tooltip: 'Available viewing time',
            initialValue: availableMinutes,
            onSelected: (n) => redraw(() {
              availableMinutes = n;
              shelfCount = 16;
            }),
            itemBuilder: (_) => [
              for (final n in [0, 20, 45, 90, 120])
                PopupMenuItem(
                  value: n,
                  child: Text(n == 0 ? 'Any length' : 'Up to $n min'),
                ),
            ],
            child: Container(
              padding: const EdgeInsets.symmetric(vertical: 11, horizontal: 12),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(28),
                border: Border.all(color: Colors.white24),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(
                    Icons.schedule_rounded,
                    size: 20,
                    color: active ? amber : null,
                  ),
                  if (active) ...[
                    gapX(5),
                    Text(
                      '${availableMinutes}m',
                      style: TextStyle(color: amber),
                    ),
                  ],
                  const Icon(Icons.expand_more_rounded, size: 17),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget downloadCard(Json x) {
    final String id = x['id'];
    return CinemaDownloadRow(
      title: _title(x),
      total: x['size'],
      received: partialDownloads[id] ?? 0,
      active: downloading == id,
      pause: paused
          ? null
          : () {
              api.transfers.pausedByOwner('cinema', true);
              redraw(() => paused = true);
            },
      resume: busy ? null : () => run(() => download(x)),
      remove: busy ? null : () => run(() => removeLocal(x)),
    );
  }

  List<Widget> status() => [
    if (busy) const LinearProgressIndicator(),
    if (transfer.isNotEmpty &&
        (downloading.isEmpty ||
            (selected != downloading &&
                (page != 4 || selected.isNotEmpty || query.isNotEmpty))))
      Row(
        children: [
          Expanded(child: Text(transfer)),
          TextButton(
            onPressed: () {
              api.transfers.pausedByOwner('cinema', true);
              redraw(() => paused = true);
            },
            child: Text(downloading.isEmpty ? 'Stop' : 'Pause download'),
          ),
        ],
      ),
    if (error.isNotEmpty)
      Padding(
        padding: const EdgeInsets.symmetric(vertical: 10),
        child: Text(error, style: TextStyle(color: coral)),
      ),
    if (staged != null && staged!.private == private) stagedPreview(),
  ];
  Widget details(Json x) {
    final p = x['progress'], m = x['metadata'];
    final String id = x['id'];
    final collection = groupFor(id);
    final hasQueue = queue.contains(id);
    final owner = x['owned'] == true && !restricted;
    final copy = saved.contains(id);
    final partial = downloading == id || partialDownloads.containsKey(id);
    final credits = [
      m['cast'],
      m['country'],
      m['language'],
      m['tags'],
      m['collection'],
    ].whereType<String>().where((v) => v.trim().isNotEmpty).join(' · ');
    Widget quick(
      String label,
      IconData icon,
      bool selected,
      VoidCallback tap,
    ) => IconButton(
      tooltip: label,
      isSelected: selected,
      onPressed: busy ? null : tap,
      icon: Icon(icon, color: selected ? amber : null),
      style: IconButton.styleFrom(
        backgroundColor: selected ? amber.withValues(alpha: .11) : null,
      ),
    );
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 40),
      children: [
        banner(x),
        ...status(),
        gap(),
        Wrap(
          alignment: WrapAlignment.spaceBetween,
          runSpacing: 6,
          children: [
            quick(
              p['favorite'] == true ? 'Unfavorite' : 'Favorite',
              p['favorite'] == true ? Icons.favorite : Icons.favorite_border,
              p['favorite'] == true,
              () => run(() => mark(x, {'favorite': p['favorite'] != true})),
            ),
            quick(
              p['watchlist'] == true ? 'Remove from watchlist' : 'Watchlist',
              p['watchlist'] == true ? Icons.bookmark : Icons.bookmark_border,
              p['watchlist'] == true,
              () => run(() => mark(x, {'watchlist': p['watchlist'] != true})),
            ),
            quick(
              p['watched'] == true ? 'Mark unwatched' : 'Mark watched',
              Icons.done,
              p['watched'] == true,
              () => run(() => setWatched(x, p['watched'] != true)),
            ),
            quick(
              hasQueue ? 'Remove from queue' : 'Add to queue',
              hasQueue ? Icons.playlist_add_check : Icons.playlist_add,
              hasQueue,
              () => redraw(() {
                if (hasQueue) {
                  queue.remove(id);
                } else {
                  queue.add(id);
                }
              }),
            ),
            if (!partial || copy)
              quick(
                copy ? 'Remove download' : 'Download original',
                copy ? Icons.download_done : Icons.download_outlined,
                copy,
                () => run(() => copy ? removeLocal(x) : download(x)),
              ),
            if (owner)
              quick(
                'Edit title',
                Icons.edit_outlined,
                false,
                () => run(() => editMovie(x)),
              ),
          ],
        ),
        if (canMatch(x) && !private)
          FutureBuilder<Json>(
            key: ValueKey('credits/${matchKey(x, null)}'),
            future: catalog(x, null),
            builder: (context, snap) {
              final data = snap.data;
              if (data == null || !canMatch(x) || private) {
                return const SizedBox.shrink();
              }
              final link = data['trailer'];
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  if (data['genres'] != null && m['genre'] == null)
                    Text(data['genres'], style: muted),
                  if (data['cast'] != null && m['cast'] == null)
                    Text('Cast · ${data['cast']}', style: muted),
                  if (data['rating'] != null)
                    Text('IMDb · ${data['rating']} / 10', style: muted),
                  if (link is String &&
                      RegExp(r'^[a-zA-Z0-9_-]{11}$').hasMatch(link))
                    TextButton.icon(
                      onPressed: () => run(() async {
                        if (!canMatch(x) ||
                            private ||
                            !movies.any((v) => v['id'] == x['id'])) {
                          return;
                        }
                        if (!await links.launchUrl(
                          Uri.https('www.youtube.com', '/watch', {'v': link}),
                          mode: links.LaunchMode.externalApplication,
                        )) {
                          throw const ApiFailure(
                            'No app is available to open the trailer.',
                          );
                        }
                      }),
                      icon: const Icon(Icons.open_in_new),
                      label: const Text('Watch trailer on YouTube'),
                    ),
                ],
              );
            },
          ),
        if (partial && !copy) downloadCard(x),
        if (copy)
          actionButton(
            'Play offline',
            Icons.offline_pin_outlined,
            () => play(x, offline: true),
          ),
        if (collection != null)
          ListTile(
            leading: const Icon(Icons.lock_outline, size: 18),
            contentPadding: EdgeInsets.zero,
            title: Text(
              collection['name'],
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
            ),
            subtitle: const Text('Open collection'),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => redraw(() {
              selected = '';
              final season = collection['slots']?[id]?['season'];
              if (season is int && _showType(collection)) {
                selectedSeasons[collection['id']] = season;
              }
              sourcePlaylist = [];
              folderId = collection['id'];
              page = 2;
              search.clear();
              query = '';
            }),
          ),
        synopsis(x),
        if (owner && cinemaOptions['auto'] == true && canMatch(x))
          TextButton.icon(
            icon: const Icon(Icons.closed_caption_outlined),
            label: const Text('Find missing subtitles'),
            onPressed: busy
                ? null
                : () => run(() async {
                    await call('captions', {'id': id});
                    if (mounted) {
                      notice(context, 'Subtitle search queued');
                    }
                  }),
          ),
        gap(),
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          leading: const Icon(Icons.more_horiz),
          title: const Text('More options'),
          children: [
            if (p['position'] > 0 && p['watched'] != true)
              ListTile(
                leading: const Icon(Icons.replay),
                title: const Text('Remove from Continue watching'),
                onTap: busy ? null : () => run(() => setWatched(x, false)),
              ),
            ListTile(
              leading: const Icon(Icons.playlist_add),
              title: const Text('Playlists & rating'),
              onTap: busy ? null : () => run(() => playlist(x)),
            ),
            ListTile(
              leading: const Icon(Icons.info_outline),
              title: Text([x['mime'], _fileSize(x['size'])].join(' · ')),
              subtitle: credits.isEmpty ? null : Text(credits),
            ),
            if (owner) ...[
              ExpansionTile(
                leading: const Icon(Icons.attach_file),
                title: const Text('Artwork & tracks'),
                children: [
                  for (final v in ['poster', 'backdrop', 'audio', 'captions'])
                    ListTile(
                      title: Text('Add $v'),
                      leading: Icon(
                        v == 'audio'
                            ? Icons.audiotrack
                            : v == 'captions'
                            ? Icons.closed_caption_outlined
                            : Icons.image_outlined,
                      ),
                      onTap: busy
                          ? null
                          : () => chooseFiles(purpose: v, movie: x),
                    ),
                ],
              ),
              if (renderEnabled)
                ExpansionTile(
                  title: const Text('Playback quality'),
                  subtitle: Text(
                    (x['quality'] as Json? ?? {}).entries
                        .map((e) => '${e.key} · ${e.value}')
                        .join('  '),
                  ),
                  children: [
                    for (final option in const {
                      'copy': 'Remux original',
                      'adaptive': 'Prepare 360p and 720p',
                      'discard': 'Discard prepared versions',
                    }.entries)
                      ListTile(
                        title: Text(option.value),
                        onTap: busy
                            ? null
                            : () => run(() async {
                                final revision = generation;
                                if (option.key == 'discard' &&
                                    !await confirm(
                                      context,
                                      'Discard prepared versions?',
                                      'The original will remain.',
                                    )) {
                                  return;
                                }
                                if (!valid(revision)) {
                                  return;
                                }
                                await call('render', {
                                  'id': x['id'],
                                  'quality': option.key,
                                  'confirm': option.key == 'discard',
                                });
                                if (valid(revision)) {
                                  await reload();
                                }
                              }),
                      ),
                    TextButton(
                      onPressed: busy ? null : () => run(reload),
                      child: const Text('Refresh'),
                    ),
                  ],
                ),
              ListTile(
                leading: Icon(Icons.delete_outline, color: coral),
                title: Text(
                  private ? 'Delete' : 'Remove from library',
                  style: TextStyle(color: coral),
                ),
                onTap: busy
                    ? null
                    : () => run(() => remove(x, private ? 'delete' : 'remove')),
              ),
            ],
          ],
        ),
      ],
    );
  }

  Future<void> packageVideoIDs() async {
    final stamp = generation;
    if (!allowed || private) {
      return;
    }
    final response = await call('library', {'operation': 'package'});
    if (!mounted || !valid(stamp) || private || !allowed) {
      return;
    }
    final available = Set<String>.from(response['ids'] as List);
    final eligible = movies
        .where((m) => m['owned'] == true && available.contains(m['id']))
        .toList();
    final chosen = <String>[];
    String filter = '';
    Future<void> copy(String text) async {
      if (!valid(stamp) || private || !allowed) {
        return;
      }
      try {
        await Clipboard.setData(ClipboardData(text: text));
        if (mounted && valid(stamp)) {
          notice(context, 'Copied video IDs.');
        }
      } catch (_) {
        if (mounted && valid(stamp)) {
          notice(context, 'Clipboard unavailable.');
        }
      }
    }

    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, draw) {
          final matches = eligible
              .where(
                (m) => m['metadata']['title'].toString().toLowerCase().contains(
                  filter,
                ),
              )
              .toList();
          return Padding(
            padding: EdgeInsets.fromLTRB(
              18,
              16,
              18,
              MediaQuery.viewInsetsOf(ctx).bottom + 18,
            ),
            child: SafeArea(
              top: false,
              child: SizedBox(
                height: MediaQuery.sizeOf(ctx).height * .7,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('Collection package', style: headline),
                    const Text(
                      'Choose ungrouped videos in playback order. Only IDs are copied.',
                    ),
                    TextField(
                      decoration: const InputDecoration(
                        hintText: 'Filter videos',
                      ),
                      onChanged: (s) =>
                          draw(() => filter = s.trim().toLowerCase()),
                    ),
                    Expanded(
                      child: matches.isEmpty
                          ? const Center(child: Text('No eligible matches.'))
                          : ListView.builder(
                              itemCount: matches.length,
                              itemBuilder: (context, i) {
                                final m = matches[i];
                                final String id = m['id'];
                                final at = chosen.indexOf(id);
                                return ListTile(
                                  selected: at >= 0,
                                  leading: at < 0
                                      ? const Icon(Icons.add)
                                      : Text((at + 1).toString()),
                                  title: Text(m['metadata']['title']),
                                  onTap: () => draw(() {
                                    if (at < 0) {
                                      chosen.add(id);
                                    } else {
                                      chosen.remove(id);
                                    }
                                  }),
                                  trailing: IconButton(
                                    tooltip: 'Copy video ID',
                                    icon: const Icon(Icons.copy),
                                    onPressed: () => copy(id),
                                  ),
                                );
                              },
                            ),
                    ),
                    if (chosen.isNotEmpty)
                      Wrap(
                        children: [
                          FilledButton(
                            onPressed: () => copy(jsonEncode(chosen)),
                            child: Text('Copy ${chosen.length} as list'),
                          ),
                          TextButton(
                            onPressed: () => draw(chosen.clear),
                            child: const Text('Clear'),
                          ),
                        ],
                      ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  Widget library() {
    final active = privateCollections
        .where((g) => g['id'] == folderId)
        .firstOrNull;
    if (active != null) {
      return folderPage(active);
    }
    final all = movies;
    final grouped = {
      for (final g in privateCollections)
        if (!_soloFilm(g)) ...(g['items'] as List),
    };
    final standalone = all.where((x) => !grouped.contains(x['id'])).toList();
    final matching = all.where((x) {
      final value = (x['metadata'] as Json).values.join(' ').toLowerCase();
      return query
          .toLowerCase()
          .trim()
          .split(RegExp(r'\s+'))
          .every(value.contains);
    }).toList();
    final discovery = cinemaDiscover(
      page == 0 ? all : [],
      page == 0 ? privateCollections : [],
    );
    final picks = discovery.picks;
    final exploring = currentShelf == 'For you' && availableMinutes == 0;
    final fitting =
        (currentShelf == 'Recently added' ? discovery.recent : picks).where((
          item,
        ) {
          if (currentShelf == 'Series' && !item.serial) {
            return false;
          }
          if (currentShelf == 'Movies' && (item.serial || item.group != null)) {
            return false;
          }
          if (currentShelf == 'Favorites' && !item.favorite) {
            return false;
          }
          if (availableMinutes == 0) {
            return true;
          }
          final p = item.target['progress'];
          final seconds =
              number(p['duration']) -
              (p['watched'] == true ? 0 : number(p['position']));
          return seconds > 0 && seconds <= availableMinutes * 60;
        }).toList();

    final recent = discovery.recent;
    final franchises = [
      if (page == 0)
        for (final g in privateCollections)
          if (g['type'] == 'Movie franchise' && groupMovies(g).isNotEmpty)
            CinemaPick(cinemaSequence(groupMovies(g), g), g),
    ];
    final rowsForYou = cinemaShelves(picks, recent, all, franchises, feature);
    final seed = rowsForYou.seed;
    final groups = <(String, String), List<Json>>{};
    if (page == 2) {
      for (final x in all) {
        void add(String category, String? label) {
          if (label != null && label.trim().isNotEmpty) {
            (groups[(category, label)] ??= []).add(x);
          }
        }

        for (final label
            in (x['progress']['playlists'] as List? ?? [])
                .whereType<String>()
                .toSet()) {
          add('Playlist', label);
        }
      }
      for (final group in groups.entries) {
        if (group.key.$1 == 'Playlist') {
          int rank(Json t) =>
              t['progress']['playlistOrder']?[group.key.$2] ?? 999999;
          group.value.sort((a, b) {
            final cmp = rank(a).compareTo(rank(b));
            return cmp != 0
                ? cmp
                : (b['created'] ?? '').toString().compareTo(
                    (a['created'] ?? '').toString(),
                  );
          });
        }
      }
    }
    final stamp = generation;
    final importGrant = grant;
    bool sameLibrary() =>
        valid(stamp) && view == 'library' && allowed && grant == importGrant;
    Future<void> importLink({bool direct = false}) async {
      if (!sameLibrary() || importGrant.isNotEmpty && !direct) {
        return;
      }
      await showYouTube(
        context,
        direct: direct,
        hidden: importGrant.isNotEmpty,
        send: (data) =>
            api.cinema('youtube', grant: importGrant, body: {'youtube': data}),
        music: false,
        valid: sameLibrary,
        refresh: () async {
          if (sameLibrary()) {
            await reload();
          }
        },
      );
    }

    final offline = all.where((m) => saved.contains(m['id'])).toList();
    final unfinished = all
        .where(
          (x) =>
              !saved.contains(x['id']) &&
              (partialDownloads.containsKey(x['id']) || downloading == x['id']),
        )
        .toList();
    final deviceBytes =
        offline.fold<int>(0, (n, x) => n + (x['size'] as int)) +
        unfinished.fold<int>(0, (n, x) => n + (partialDownloads[x['id']] ?? 0));
    return RefreshIndicator(
      onRefresh: () => run(reload),
      child: SectionList(
        section: 'cinema/${private ? "private" : "main"}/$page',
        physics: const AlwaysScrollableScrollPhysics(),
        padding: NativeLayout.pageInsets(context),
        children: [
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: search,
                  autocorrect: false,
                  enableSuggestions: false,
                  enableIMEPersonalizedLearning: false,
                  smartDashesType: SmartDashesType.disabled,
                  smartQuotesType: SmartQuotesType.disabled,
                  keyboardType: TextInputType.visiblePassword,
                  decoration: InputDecoration(
                    hintText: 'Search Cinema',
                    prefixIcon: const Icon(Icons.search),
                    suffixIcon: query.isEmpty
                        ? null
                        : IconButton(
                            icon: const Icon(Icons.clear),
                            onPressed: () {
                              search.clear();
                              searchFor('');
                            },
                          ),
                  ),
                  onChanged: searchFor,
                ),
              ),
              if (cinemaOptions.isNotEmpty &&
                  !restricted &&
                  (access['age'] ?? 18) >= 18)
                IconButton(
                  tooltip: 'Cinema preferences',
                  onPressed: busy ? null : () => run(cinemaPreferences),
                  icon: const Icon(Icons.tune),
                ),
              if (allowed)
                PopupMenuButton<String>(
                  tooltip: 'Add videos',
                  enabled: !busy,
                  icon: Icon(Icons.add_circle_outline, color: amber),
                  onSelected: (choice) {
                    if (choice == 'link' || choice == 'direct') {
                      unawaited(importLink(direct: choice == 'direct'));
                    } else {
                      chooseFiles();
                    }
                  },
                  itemBuilder: (_) => [
                    const PopupMenuItem(
                      value: 'file',
                      child: Text('Choose videos'),
                    ),
                    const PopupMenuItem(
                      value: 'direct',
                      child: Text('Direct URL'),
                    ),
                    if (!private)
                      const PopupMenuItem(
                        value: 'link',
                        child: Text('YouTube link'),
                      ),
                  ],
                )
              else if (!restricted)
                IconButton(
                  tooltip: 'Add videos',
                  onPressed: busy ? null : () => chooseFiles(),
                  icon: Icon(Icons.add_circle_outline, color: amber),
                ),
            ],
          ),
          gap(),
          ...status(),
          if (match.isNotEmpty && match == query && !private)
            actionButton('Enter hidden library', Icons.lock_outline, () {
              FocusManager.instance.primaryFocus?.unfocus();
              redraw(() => view = 'secret');
              if (windowsClient) {
                WidgetsBinding.instance.addPostFrameCallback((_) {
                  if (mounted && view == 'secret' && widget.visible) {
                    pinFocus.requestFocus();
                  }
                });
              }
            }),
          if (query.trim().isNotEmpty) ...[
            if (matching.isEmpty)
              empty('No matching titles.')
            else
              shelf('Search results', matching),
          ] else if (page == 0) ...[
            if (!private &&
                !restricted &&
                access['pinEnabled'] == false &&
                !api.offlineStart)
              _OtherScreen(
                api: api,
                onResume: (id, position) {
                  final match = movies.where((m) => m['id'] == id).firstOrNull;
                  if (match == null) {
                    api.libraryJump = {
                      'app': 'cinema',
                      'kind': 'continue',
                      'id': id,
                    };
                    unawaited(reload());
                    return;
                  }
                  match['progress'] = {
                    ...Json.of(match['progress']),
                    'position': position,
                    'watched': false,
                  };
                  unawaited(play(match));
                },
              ),
            if (all.isEmpty)
              section('Your personal cinema', [
                Icon(Icons.movie_outlined, color: amber, size: 64),
                gap(),
                Text(
                  restricted ? 'Shared titles will appear here.' : 'Choose films or home videos. New uploads are visible only to you.',
                  style: muted,
                ),
                gap(),
                if (!restricted)
                  actionButton(
                    'Choose videos',
                    Icons.upload_file,
                    () => chooseFiles(),
                  ),
              ])
            else if (picks.isNotEmpty)
              banner(
                picks[feature % picks.length].target,
                pick: picks[feature % picks.length],
                count: picks.length,
              )
            else
              actionButton(
                'Browse videos',
                Icons.video_library_outlined,
                () => redraw(() => page = 1),
              ),

            discoveryRow(
              'Continue watching',
              picks.where((p) => p.continuing).toList(),
              wide: true,
            ),
            if (picks.isNotEmpty) browseControls(),
            if (!exploring) ...[
              if (fitting.isEmpty)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 20),
                  child: Column(
                    children: [
                      Text(
                        availableMinutes > 0
                            ? 'No titles in this section fit the selected time.'
                            : 'No titles here yet.',
                        style: muted,
                      ),
                      TextButton(
                        onPressed: () => redraw(() {
                          availableMinutes = 0;
                          currentShelf = 'For you';
                        }),
                        child: const Text('Show all'),
                      ),
                    ],
                  ),
                ),
              discoveryRow(
                currentShelf == 'For you' ? 'Fits your time' : currentShelf,
                fitting.take(shelfCount).toList(),
                grid: true,
              ),
              if (shelfCount < fitting.length)
                TextButton(
                  onPressed: () => redraw(() => shelfCount += 16),
                  child: const Text('More titles'),
                ),
            ] else ...[
              discoveryRow('Next in the franchise', rowsForYou.next),
              if (seed != null)
                discoveryRow(
                  'Because you watched ${seed.title}',
                  rowsForYou.related,
                  identity: 'related',
                ),
              discoveryRow(
                rowsForYou.personal
                    ? 'Based on genres you watch'
                    : 'New to your library',
                rowsForYou.suggested,
                identity: 'suggestions',
              ),
              discoveryRow('Movie collections', franchises),
              discoveryRow('Recently added films', rowsForYou.films),
              discoveryRow('Recently added episodes', rowsForYou.episodes),
              discoveryRow(
                'Favorites',
                recent.where((p) => p.favorite).toList(),
              ),
              discoveryRow(
                'Watch next',
                recent.where((p) => p.watchlist).toList(),
              ),
            ],
          ] else if (page == 1) ...[
            if (!restricted)
              tile(
                Icons.cloud_download_outlined,
                'Import from source',
                'Mounted folders and approved HTTPS files',
                busy ? null : () => run(sourceImport),
              ),
            if (allowed) ...[
              tile(
                Icons.cloud_download_outlined,
                'Direct URL',
                private
                    ? 'Import a video into the hidden library'
                    : 'Import a public video file to Cinema',
                busy ? null : () => importLink(direct: true),
              ),
              if (!private)
                tile(
                  Icons.link,
                  'YouTube link',
                  'Import a video or playlist',
                  busy ? null : importLink,
                ),
            ],
            if (transfersEnabled) ...[
              tile(
                Icons.download,
                'Torrent downloads',
                'Queue, magnets and daily limits',
                busy ? null : () => run(manageTransfers),
              ),
              tile(
                Icons.file_open,
                'Choose torrent file',
                'Start a download from a torrent file',
                busy ? null : () => chooseFiles(purpose: 'torrent'),
              ),
            ],
            Text(
              "${_fileSize(used)} used here${(access['quotaMB'] ?? 0) > 0 ? ' · ${access["quotaMB"]} MB member allowance' : ''}",
              style: muted,
            ),
            if (undoGrouping && allowed && !api.offlineStart)
              TextButton.icon(
                icon: const Icon(Icons.undo_rounded),
                label: const Text('Undo last regrouping'),
                onPressed: busy
                    ? null
                    : () => run(() async {
                        final version = layoutVersion, rev = generation;
                        if (!await confirm(
                              context,
                              'Restore previous grouping?',
                              'Restore collections and episode order. Files, access settings and viewing progress will stay unchanged.',
                              proceed: 'Undo',
                            ) ||
                            !valid(rev) ||
                            version != layoutVersion) {
                          return;
                        }
                        await call('layout', {
                          'operation': 'undo',
                          'confirm': true,
                          'version': version,
                        });
                        if (valid(rev)) {
                          await reload();
                        }
                      }),
              ),
            ...folders(),
            for (final kind
                in standalone
                    .map((x) => x['metadata']['kind'] as String)
                    .toSet())
              shelf(
                kind,
                standalone.where((x) => x['metadata']['kind'] == kind).toList(),
              ),
            for (final x in entries.where(
              (x) => x['state'] != 'ready' || x['purpose'] != 'video',
            ))
              section(_title(x), [
                Text(
                  x['state'] == 'ready'
                      ? "Unused ${x['purpose']} · ${_fileSize(x['size'])}"
                      : "${x['state']} · ${_fileSize(x['received'])} / ${_fileSize(x['size'])}",
                  style: muted,
                ),
                Wrap(
                  children: [
                    if (x['state'] == 'removed')
                      TextButton(
                        onPressed: busy
                            ? null
                            : () => run(() => remove(x, 'restore')),
                        child: const Text('Restore'),
                      )
                    else if (x['state'] == 'pending')
                      TextButton(
                        onPressed: busy
                            ? null
                            : () => chooseFiles(purpose: x['purpose']),
                        child: const Text('Resume'),
                      ),
                    TextButton(
                      onPressed: busy
                          ? null
                          : () => run(() => remove(x, 'erase')),
                      child: Text(
                        private ? 'Delete' : 'Erase',
                        style: TextStyle(color: coral),
                      ),
                    ),
                  ],
                ),
              ]),
            if (all.isNotEmpty)
              TextButton(
                onPressed: busy
                    ? null
                    : () => run(() async {
                        final revision = generation;
                        if (!await confirm(
                              context,
                              'Clear history?',
                              'Remove watch progress for this library only.',
                              proceed: 'Clear',
                            ) ||
                            !valid(revision)) {
                          return;
                        }
                        await call('clear', {'confirm': true});
                        if (valid(revision)) {
                          await reload();
                        }
                      }),
                child: const Text('Clear watch history'),
              ),
          ] else if (page == 2) ...[
            if (allowed && cinemaOptions['original'] != true)
              TextButton.icon(
                icon: const Icon(Icons.create_new_folder_outlined),
                label: const Text('New collection'),
                onPressed: busy
                    ? null
                    : () => run(
                        () => editCollection({
                          'id': '',
                          'name': '',
                          'type': 'Series',
                          'order': 'episodes',
                          'revision': layoutVersion,
                          'items': [],
                          'slots': {},
                        }),
                      ),
              ),
            if (allowed && !private)
              TextButton.icon(
                onPressed: busy ? null : () => run(packageVideoIDs),
                icon: const Icon(Icons.copy_all_outlined),
                label: const Text('Copy video IDs'),
              ),
            ...folders(),
            if (groups.isEmpty && privateCollections.isEmpty)
              empty('Create a collection or add videos to a playlist.'),
            for (final group in groups.entries)
              shelf(
                '${group.key.$1} · ${group.key.$2}',
                group.value,
                playlist: group.key.$1 == 'Playlist',
              ),
          ] else if (page == 3) ...[
            shelf('Queue', [
              for (final id in queue) ...all.where((x) => x['id'] == id),
            ]),
            shelf(
              'Watchlist',
              all.where((x) => x['progress']['watchlist'] == true).toList(),
            ),
            if (all.every((x) => x['progress']['watchlist'] != true))
              empty('Use Watchlist to keep a title here.'),
          ] else ...[
            Text('${_fileSize(deviceBytes)} on this device', style: heading),
            gap(),
            Text(
              'Video and subtitles are encrypted. Keep Cinema open. Start within 15 minutes of connecting for up to six hours of offline playback. Locks and restricted accounts can shorten this time.',
              style: muted,
            ),
            if (unfinished.isNotEmpty) ...[
              Text('In progress', style: labelStyle),
              for (final x in unfinished) downloadCard(x),
            ],
            if (offline.isNotEmpty) Text('Ready to play', style: labelStyle),
            for (final x in offline)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: const Icon(
                  Icons.phone_android_outlined,
                  semanticLabel: 'Saved on this device',
                ),
                title: Text(_title(x)),
                subtitle: Text(_fileSize(x['size'])),
                onTap: () => play(x, offline: true),
                trailing: IconButton(
                  tooltip: 'Remove download',
                  icon: const Icon(Icons.delete_outline),
                  onPressed: busy ? null : () => run(() => removeLocal(x)),
                ),
              ),
            if (offline.isEmpty && unfinished.isEmpty)
              empty(
                'Choose Download original on a title to save an encrypted copy.',
              ),
            if (transfersEnabled) ...[
              tile(
                Icons.cloud_download_outlined,
                'Torrent downloads',
                'Magnet links, queue and speed',
                busy ? null : () => run(manageTransfers),
              ),
              tile(
                Icons.file_open,
                'Choose torrent file',
                'Download into a private collection',
                busy ? null : () => chooseFiles(purpose: 'torrent'),
              ),
              gap(),
            ],
          ],
        ],
      ),
    );
  }
}

int _season(Json x) {
  final int n = x['metadata']['season'] ?? 1;
  return n > 0 ? n : 1;
}

int _episode(Json x) => x['metadata']['episode'] ?? 0;
bool _numbered(Json x) =>
    _episode(x) > 0 &&
    (x['metadata']['series'] as String? ?? '').trim().isNotEmpty;
int _byEpisode(Json a, Json b) {
  final seasons = _season(a).compareTo(_season(b));
  return seasons != 0 ? seasons : _episode(a).compareTo(_episode(b));
}

List<Json> cinemaEpisodeLine(List<Json> items, Json selected) {
  if (!_numbered(selected)) {
    return [];
  }
  final slots = <(int, int), Json>{};
  final meta = selected['metadata'];
  for (final item in items) {
    final m = item['metadata'];
    if (!_numbered(item) || m['series'] != meta['series']) {
      continue;
    }
    final key = (_season(item), _episode(item));
    final prior = slots[key];
    if (prior == null ||
        item['id'] == selected['id'] ||
        (prior['id'] != selected['id'] &&
            m['edition'] == meta['edition'] &&
            prior['metadata']['edition'] != meta['edition'])) {
      slots[key] = item;
    }
  }
  return slots.values.toList()..sort(_byEpisode);
}

List<Json> cinemaNextEpisodes(List<Json> items) {
  final series = <String, List<Json>>{};
  for (final m in items.where(_numbered)) {
    (series[m['metadata']['series']] ??= []).add(m);
  }
  final choices = <(Json, String)>[];
  String time(Json m) => m['progress']['playedAt'] ?? '';
  for (final parts in series.values) {
    Json? last;
    final seen = <(int, int)>{};
    for (final m in parts) {
      if (m['progress']['watched'] != true) {
        continue;
      }
      seen.add((_season(m), _episode(m)));
      if (last == null ||
          time(m).compareTo(time(last)) > 0 ||
          time(m) == time(last) && _byEpisode(m, last) > 0) {
        last = m;
      }
    }
    if (last == null ||
        parts.any(
          (m) =>
              m['progress']['position'] > 0 && m['progress']['watched'] != true,
        )) {
      continue;
    }
    final latest = last;
    final next = cinemaEpisodeLine(parts, latest)
        .where(
          (m) =>
              _byEpisode(m, latest) > 0 &&
              !seen.contains((_season(m), _episode(m))),
        )
        .firstOrNull;
    if (next != null) {
      choices.add((next, time(latest)));
    }
  }
  choices.sort((a, b) => b.$2.compareTo(a.$2));
  return choices.map((e) => e.$1).toList();
}

List<Json> cinemaFolders(List<Json> movies, List<Json> saved) {
  final known = {for (final x in movies) x['id']};
  final assigned = {for (final g in saved) ...(g['items'] as List)};
  final groups = [
    for (final g in saved)
      if ((g['items'] as List).any(known.contains)) g,
  ];
  final labels = <String, List<Json>>{};
  final names = <String, String>{};
  final explicit = <String>{};
  final seriesPattern = RegExp(
    r'^(.+?)[ ._-]+(?:s\d{1,4}[ ._-]*e\d+|\d{1,4}x\d+)(?:\D|$)',
    caseSensitive: false,
  );
  for (final x in movies) {
    if (assigned.contains(x['id'])) {
      continue;
    }
    final v = x['metadata'];
    final tag = [v['collection'], v['series']]
        .whereType<String>()
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .firstOrNull;
    final folder = (v['folder'] as String? ?? '')
        .split('/')
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .firstOrNull;
    final name =
        (tag ?? seriesPattern.firstMatch(_title(x))?.group(1) ?? folder ?? '')
            .trim()
            .replaceAll(RegExp(r'\s+'), ' ');
    if (name.isEmpty) {
      continue;
    }
    final k = name.toLowerCase();
    names.putIfAbsent(k, () => name);
    (labels[k] ??= []).add(x);
    if (tag != null || seriesPattern.hasMatch(_title(x))) {
      explicit.add(k);
    }
  }
  final numbers = RegExp(r'\d+');
  String sortTitle(Json x) =>
      _title(x)
          .toLowerCase()
          .replaceAllMapped(numbers, (m) => m[0]!.padLeft(12, '0'));
  for (final e in labels.entries) {
    final items = e.value;
    if (items.length < 2 && !explicit.contains(e.key)) {
      continue;
    }
    items.sort((a, b) {
      final order = _byEpisode(a, b);
      return order == 0 ? sortTitle(a).compareTo(sortTitle(b)) : order;
    });
    groups.add({
      'name': names[e.key],
      'id': "manual/${items.first['id']}",
      'revision': 0,
      'items': [for (final x in items) x['id']],
    });
  }
  return groups;
}

class CinemaPick {
  CinemaPick(this.items, [this.group]) {
    bool watched(Json m) => m['progress']['watched'] == true;
    int time(Json m) =>
        DateTime.tryParse(m['progress']['playedAt'] ?? '')
            ?.millisecondsSinceEpoch ??
        0;
    final played =
        items
            .where((m) => watched(m) || (m['progress']['position'] ?? 0) > 0)
            .toList()
          ..sort((a, b) => time(b).compareTo(time(a)));
    final latest = played.firstOrNull;
    activity = latest == null ? 0 : time(latest);
    (String, int, int) slot(Json m) =>
        (m['metadata']['series'] as String, _season(m), _episode(m));
    final seen = {
      for (final m in items)
        if (_numbered(m) && watched(m)) slot(m),
    };
    bool available(Json m) =>
        !watched(m) &&
        (group?['type'] != null || !_numbered(m) || !seen.contains(slot(m)));
    final partial = played.where((m) => !watched(m)).firstOrNull;
    final next = latest != null && watched(latest)
        ? items.skip(items.indexOf(latest) + 1).where(available).firstOrNull
        : null;
    continuing = next != null || partial != null;
    target =
        next ?? partial ?? items.where(available).firstOrNull ?? items.first;
    art =
        items.where((m) => m['metadata']['poster'] != null).firstOrNull ??
        items.where((m) => m['metadata']['backdrop'] != null).firstOrNull ??
        items.first;
    favorite = items.any((m) => m['progress']['favorite'] == true);
    watchlist = items.any(
      (m) => m['progress']['watchlist'] == true && !watched(m),
    );
    score = continuing
        ? 4
        : favorite || watchlist
        ? 3
        : items.any((m) => !watched(m))
        ? 2
        : 1;
  }
  final Json? group;
  final List<Json> items;
  late final Json art, target;
  late final bool favorite, watchlist, continuing;
  late final int score, activity;
  bool get serial =>
      group != null &&
      (_showType(group!) ||
          (group?['type'] == null &&
              items.any(
                (m) => _episode(m) > 0 || m['metadata']['kind'] == 'Episode',
              )));
  String get slotLabel {
    if (!serial) {
      return '';
    }
    final s = group?['slots']?[target['id']];
    final n = s?['season'] ?? _season(target),
        e = s?['episode'] ?? _episode(target);
    if (e == 0) {
      return '';
    }
    final end = s?['through'];
    return (n == 0 ? 'Special E$e' : 'S$n E$e') + (end == null ? '' : '–$end');
  }

  String get runtime {
    final p = target['progress'];
    final num elapsed = p['watched'] == true ? 0 : p['position'] ?? 0;
    final minutes = (((p['duration'] ?? 0) - elapsed) / 60).ceil() as int;
    if (minutes <= 0) {
      return elapsed > 0
          ? 'Resume at ${_mediaTime(Duration(seconds: elapsed.toInt()))}'
          : '';
    }
    final duration = minutes < 60
        ? '$minutes min'
        : '${minutes ~/ 60}h${minutes % 60 == 0 ? '' : ' ${minutes % 60}m'}';
    return elapsed > 0 ? '$duration left' : duration;
  }

  String get title => group?['name'] ?? _title(target);
  String get info {
    final m = target['metadata'];
    return [
      if (m['age'] != null) "${m['age']}+",
      m['year'],
      serial
          ? 'Series'
          : group == null
          ? m['kind']
          : "${items.length} ${items.length == 1 ? 'video' : 'videos'}",
      m['genre'],
    ].where((x) => x != null && x != '').join(' · ');
  }
}

({List<CinemaPick> recent, List<CinemaPick> picks}) cinemaDiscover(
  List<Json> all,
  List<Json> groups,
) {
  final byId = {for (final x in all) x['id']: x};
  final grouped = {
    for (final g in groups)
      for (final id in g['items']) id: g,
  };
  final added = <String>{};
  final recent = <CinemaPick>[];
  for (final x in all) {
    final g = grouped[x['id']];
    if (g != null) {
      if (!added.add(g['id'])) {
        continue;
      }
      if (g['type'] == 'Personal videos') {
        continue;
      }
      final set = [
        for (final id in g['items'])
          if (byId[id] != null) byId[id]!,
      ];
      if (set.isEmpty) {
        continue;
      }
      final line = cinemaSequence(set, g);
      if (_filmType(g)) {
        for (final v in line) {
          recent.add(CinemaPick([v]));
        }
      } else {
        recent.add(CinemaPick(line, g));
      }
    } else if (x['metadata']['kind'] != 'Home video') {
      recent.add(CinemaPick([x]));
    }
  }
  final rank = {for (final (i, p) in recent.indexed) p: i};
  final affinity = <String, int>{};
  Iterable<String> genres(Json x) => (x['metadata']['genre'] as String? ?? '')
      .toLowerCase()
      .split(RegExp('[,/]'))
      .map((g) => g.trim())
      .where((g) => g.isNotEmpty);
  for (final p in recent) {
    for (final x in p.items) {
      final progress = x['progress'];
      if (progress['watched'] != true && number(progress['position']) <= 0) {
        continue;
      }
      for (final genre in genres(x)) {
        affinity[genre] = (affinity[genre] ?? 0) + 1;
      }
    }
  }
  final matches = {
    for (final p in recent)
      p: genres(p.target).fold<int>(0, (sum, g) => sum + (affinity[g] ?? 0)),
  };
  // Standalone episodes belong in Recently added episodes. Promote a whole
  // series, or an episode the member explicitly saved or started watching.
  final picks =
      recent
          .where(
            (p) =>
                p.group != null ||
                p.target['metadata']['kind'] != 'Episode' ||
                p.continuing ||
                p.favorite ||
                p.watchlist,
          )
          .toList()
        ..sort((a, b) {
          final order = b.score.compareTo(a.score);
          if (order != 0) {
            return order;
          }
          if (a.continuing && b.activity != a.activity) {
            return b.activity.compareTo(a.activity);
          }
          final fit = matches[b]!.compareTo(matches[a]!);
          return fit != 0 ? fit : rank[a]!.compareTo(rank[b]!);
        });
  return (recent: recent, picks: picks);
}

// Keep explicit user shelves complete. Algorithmic rows share one set of
// authorized media IDs, so even an alternate cut can be recommended without
// accidentally showing the same file in every section.
({
  CinemaPick? seed,
  bool personal,
  List<CinemaPick> related,
  List<CinemaPick> suggested,
  List<CinemaPick> films,
  List<CinemaPick> episodes,
  List<CinemaPick> next,
})
cinemaShelves(
  List<CinemaPick> picks,
  List<CinemaPick> recent,
  List<Json> all,
  List<CinemaPick> franchises,
  int feature,
) {
  final allowed = {
    for (final p in recent)
      for (final x in p.items) x['id'],
  };
  final used = {
    if (picks.isNotEmpty) picks[feature % picks.length].target['id'],
    for (final p in picks)
      if (p.continuing || p.favorite || p.watchlist) p.target['id'],
  };
  List<CinemaPick> choose(Iterable<CinemaPick> options, int limit) => options
      .where(
        (p) => allowed.contains(p.target['id']) && used.add(p.target['id']),
      )
      .take(limit)
      .toList();
  Set<String> genres(CinemaPick p) =>
      (p.target['metadata']['genre'] as String? ?? '')
          .toLowerCase()
          .split(RegExp('[,/]'))
          .map((v) => v.trim())
          .where((v) => v.isNotEmpty)
          .toSet();
  final watched =
      picks.where((x) => x.activity > 0 && genres(x).isNotEmpty).toList()
        ..sort((a, b) => b.activity.compareTo(a.activity));
  final seed = watched.firstOrNull;
  final preferred = watched.expand(genres).toSet();
  final fresh = picks
      .where(
        (p) =>
            !p.continuing &&
            p.activity == 0 &&
            p.target['progress']['watched'] != true,
      )
      .toList();
  final next = choose(
    franchises
        .where(
          (p) => p.continuing && number(p.target['progress']['position']) == 0,
        )
        .map((p) => CinemaPick([p.target])),
    12,
  );
  final seedGenres = seed == null ? <String>{} : genres(seed);
  final quota = math.min(12, math.max(1, (fresh.length / 3).ceil()));
  final related = choose(
    fresh.where((p) => genres(p).any(seedGenres.contains)),
    quota,
  );
  final suggested = choose(
    fresh.where((p) => genres(p).any(preferred.contains)),
    quota,
  );
  final personal = suggested.isNotEmpty;
  if (!personal) {
    suggested.addAll(choose(fresh, quota));
  }
  final recentById = {
    for (final p in recent)
      if (!p.serial && p.target['metadata']['kind'] != 'Episode')
        p.target['id']: p,
  };
  final films = choose(
    all
        .where((x) => recentById.containsKey(x['id']))
        .map((x) => recentById[x['id']]!),
    12,
  );
  final episodes = choose(
    all
        .where(
          (x) =>
              allowed.contains(x['id']) && x['metadata']['kind'] == 'Episode',
        )
        .map((x) => CinemaPick([x])),
    12,
  );
  return (
    seed: seed,
    personal: personal,
    related: related,
    suggested: suggested,
    films: films,
    episodes: episodes,
    next: next,
  );
}

/// A shelf uses a native scroll position so trackpads and touch keep momentum.
/// Desktop arrows and arrow keys page by whole cards.
class _CinemaReel extends StatefulWidget {
  const _CinemaReel({
    super.key,
    required this.title,
    required this.count,
    required this.row,
    required this.members,
    required this.wide,
    required this.grid,
    required this.card,
  });
  final String title;
  final int count;
  final bool wide, grid;
  final String row;
  final List<String> members;
  final Widget Function(BuildContext, int, FocusNode) card;
  @override
  State<_CinemaReel> createState() => _CinemaReelState();
}

class _CinemaReelState extends State<_CinemaReel> {
  final scroll = ScrollController();
  final nodes = <String, FocusNode>{};
  int moving = 0;
  @override
  void didUpdateWidget(_CinemaReel oldWidget) {
    super.didUpdateWidget(oldWidget);
    final keep = widget.members.toSet();
    for (final id in nodes.keys.where((id) => !keep.contains(id)).toList()) {
      nodes.remove(id)?.dispose();
    }
  }

  @override
  void dispose() {
    moving++;
    for (final n in nodes.values) {
      n.dispose();
    }
    scroll.dispose();
    super.dispose();
  }

  Widget card(BuildContext context, int index) => widget.card(
    context,
    index,
    nodes.putIfAbsent(widget.members[index], () => FocusNode()),
  );

  void focusCard(int stepBy, double stride, {int? at}) {
    if (!workspaceActive(context) || !scroll.hasClients || widget.count == 0) {
      return;
    }
    final focus = widget.members.indexWhere(
      (id) => nodes[id]?.hasFocus == true,
    );
    final start = focus < 0 ? (scroll.offset / stride).round() : focus;
    final next = (at ?? start + stepBy).clamp(0, widget.count - 1);
    final id = widget.members[next], token = ++moving;
    final before = scroll.position;
    final lo = next * stride, hi = lo + stride;
    final target =
        (lo < scroll.offset
                ? lo
                : math.max(scroll.offset, hi - before.viewportDimension))
            .clamp(0.0, before.maxScrollExtent);
    if (target != scroll.offset) {
      scroll.jumpTo(target);
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted &&
          moving == token &&
          workspaceActive(context) &&
          widget.members.contains(id)) {
        nodes[id]?.requestFocus();
      }
    });
    WidgetsBinding.instance.scheduleFrame();
  }

  void step(int sign, double stride) {
    if (!scroll.hasClients) {
      return;
    }
    final viewport = scroll.position;
    final amount =
        stride *
        math.max(1, (viewport.viewportDimension / stride).floor()) *
        sign;
    final target = (scroll.offset + amount).clamp(
      0.0,
      viewport.maxScrollExtent,
    );
    if (MediaQuery.disableAnimationsOf(context)) {
      scroll.jumpTo(target);
    } else {
      unawaited(
        scroll.animateTo(
          target,
          duration: const Duration(milliseconds: 320),
          curve: Curves.easeOutCubic,
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, bounds) {
      final space = bounds.maxWidth;
      final desktop = NativeLayout.of(context, space).effectiveWidth >= 680;
      final gapSize = desktop ? 17.0 : 12.0;
      final width = math
          .min(
            space,
            widget.wide
                ? (desktop
                      ? (space * .31).clamp(270.0, 390.0)
                      : (space * .78).clamp(235.0, 320.0))
                : desktop
                ? (space * .176).clamp(158.0, 230.0)
                : (space * .416).clamp(136.0, 175.0),
          )
          .toDouble();
      final height = widget.wide ? width * 9 / 16 : width * 1.5;
      final stride = width + gapSize;
      final columns = math.max(1, ((space + gapSize) / stride).floor());
      final arrows =
          !widget.grid &&
          widget.count * stride - gapSize > space &&
          (desktop || Platform.isWindows);
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: EdgeInsets.only(
              top: desktop ? 24 : 20,
              bottom: desktop ? 9 : 12,
            ),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    widget.title,
                    style: TextStyle(
                      fontWeight: FontWeight.w700,
                      letterSpacing: -.55,
                      height: 1.2,
                      fontSize: desktop ? 24 : 20,
                    ),
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                if (arrows) ...[
                  IconButton(
                    tooltip: 'Previous · ${widget.title}',
                    onPressed: () => step(-1, stride),
                    icon: const Icon(Icons.chevron_left_rounded),
                  ),
                  IconButton(
                    tooltip: 'Next · ${widget.title}',
                    onPressed: () => step(1, stride),
                    icon: const Icon(Icons.chevron_right_rounded),
                  ),
                ],
              ],
            ),
          ),
          if (widget.grid)
            Wrap(
              spacing: gapSize,
              runSpacing: gapSize,
              children: [
                for (int i = 0; i < widget.count; i++)
                  SizedBox(
                    width: (space - (columns - 1) * gapSize) / columns,
                    child: AspectRatio(
                      aspectRatio: 2 / 3,
                      child: card(context, i),
                    ),
                  ),
              ],
            )
          else
            SizedBox(
              height: height,
              child: CallbackShortcuts(
                bindings: {
                  const SingleActivator(LogicalKeyboardKey.arrowLeft): () {
                    focusCard(
                      Directionality.of(context) == ui.TextDirection.rtl
                          ? 1
                          : -1,
                      stride,
                    );
                  },
                  const SingleActivator(LogicalKeyboardKey.arrowRight): () {
                    focusCard(
                      Directionality.of(context) == ui.TextDirection.rtl
                          ? -1
                          : 1,
                      stride,
                    );
                  },
                  const SingleActivator(LogicalKeyboardKey.home): () =>
                      focusCard(0, stride, at: 0),
                  const SingleActivator(LogicalKeyboardKey.end): () =>
                      focusCard(0, stride, at: widget.count - 1),
                  const SingleActivator(LogicalKeyboardKey.pageUp): () =>
                      focusCard(-columns, stride),
                  const SingleActivator(LogicalKeyboardKey.pageDown): () =>
                      focusCard(columns, stride),
                },
                child: ListView.separated(
                  key: PageStorageKey('cinema/${widget.row}'),
                  controller: scroll,
                  itemCount: widget.count,
                  scrollDirection: Axis.horizontal,
                  itemBuilder: (context, i) =>
                      SizedBox(width: width, child: card(context, i)),
                  separatorBuilder: (_, i) => SizedBox(width: gapSize),
                ),
              ),
            ),
        ],
      );
    },
  );
}

class _CinemaTile extends StatefulWidget {
  const _CinemaTile({
    required this.focus,
    required this.title,
    required this.detail,
    required this.label,
    required this.moreLabel,
    required this.open,
    required this.more,
    required this.hasGroup,
    required this.wide,
    required this.badge,
    required this.badgeIcon,
    required this.progress,
    required this.child,
  });
  final FocusNode focus;
  final String title, detail, label, moreLabel, badge;
  final IconData? badgeIcon;
  final bool wide, hasGroup;
  final double? progress;
  final VoidCallback open, more;
  final Widget child;
  @override
  State<_CinemaTile> createState() => _CinemaTileState();
}

class _CinemaTileState extends State<_CinemaTile> {
  bool hover = false, focused = false;
  @override
  Widget build(BuildContext context) {
    final wide = widget.wide;
    final lit = hover || focused;
    final duration = MediaQuery.disableAnimationsOf(context)
        ? Duration.zero
        : const Duration(milliseconds: 190);
    final border = BorderRadius.circular(16);
    final scale = MediaQuery.textScalerOf(context).scale(12) / 12;
    return Material(
      color: const Color(0xff171925),
      clipBehavior: Clip.antiAlias,
      borderRadius: border,
      child: Stack(
        fit: StackFit.expand,
        children: [
          AnimatedScale(
            scale: lit ? 1.048 : 1,
            duration: duration,
            curve: Curves.easeOut,
            child: widget.child,
          ),
          DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: const [
                  Color(0x33000000),
                  Colors.transparent,
                  Color(0x40070b10),
                  Color(0xfb04060b),
                ],
                stops: wide ? const [0, .17, .44, 1] : const [0, .2, .5, 1],
              ),
            ),
          ),
          if (widget.badge.isNotEmpty)
            Positioned(
              left: 10,
              top: 10,
              right: wide ? 52 : 10,
              child: Align(
                alignment: Alignment.centerLeft,
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 9,
                    vertical: 5,
                  ),
                  decoration: BoxDecoration(
                    color: const Color(0xb6070910),
                    borderRadius: BorderRadius.circular(30),
                    border: Border.all(color: Colors.white12),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (widget.badgeIcon != null) ...[
                        Icon(widget.badgeIcon, size: 14, color: Colors.white),
                        gapX(5),
                      ],
                      Flexible(
                        child: Text(
                          widget.badge,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: Colors.white,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          Positioned(
            left: wide ? 15 : 12,
            right: wide ? 60 : 12,
            bottom: wide ? 16 : 14,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  widget.title,
                  maxLines: wide ? 1 : 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontWeight: FontWeight.w700,
                    fontSize: wide ? 19 : 18,
                    height: 1.14,
                    letterSpacing: -.4,
                    color: Colors.white,
                  ),
                ),
                if (scale < 1.7 && widget.detail.isNotEmpty) ...[
                  gap(5),
                  Text(
                    widget.detail,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12,
                      color: Color(0xffdcdee7),
                      height: 1.2,
                    ),
                  ),
                ],
              ],
            ),
          ),
          if (wide || lit)
            Positioned(
              right: wide ? 14 : 0,
              left: wide ? null : 0,
              top: wide ? null : 0,
              bottom: wide ? 16 : 0,
              child: Center(
                child: CircleAvatar(
                  radius: 18,
                  backgroundColor: const Color(0xfffff7ec),
                  foregroundColor: const Color(0xff14151c),
                  child: Icon(
                    !wide && widget.hasGroup
                        ? Icons.folder_outlined
                        : Icons.play_arrow_rounded,
                    size: 22,
                  ),
                ),
              ),
            ),
          if (widget.progress != null)
            Positioned(
              left: 0,
              right: 0,
              bottom: 0,
              child: LinearProgressIndicator(
                value: widget.progress,
                color: const Color(0xffffc18d),
                backgroundColor: Colors.white24,
                minHeight: 4,
              ),
            ),
          AnimatedContainer(
            duration: duration,
            decoration: BoxDecoration(
              borderRadius: border,
              border: Border.all(
                color: lit ? const Color(0xffffd6b3) : Colors.white12,
                width: lit ? 2 : 1,
              ),
            ),
          ),
          Semantics(
            label: widget.label,
            button: true,
            child: Material(
              type: MaterialType.transparency,
              child: CallbackShortcuts(
                bindings: {
                  const SingleActivator(LogicalKeyboardKey.contextMenu):
                      widget.more,
                  const SingleActivator(LogicalKeyboardKey.f10, shift: true):
                      widget.more,
                },
                child: InkWell(
                  focusNode: widget.focus,
                  onHover: (v) => setState(() => hover = v),
                  onFocusChange: (v) => setState(() => focused = v),
                  onTap: widget.open,
                  onLongPress: widget.more,
                  onSecondaryTap: widget.more,
                ),
              ),
            ),
          ),
          if (wide)
            Positioned(
              right: 7,
              top: 6,
              child: IconButton.filledTonal(
                style: IconButton.styleFrom(
                  backgroundColor: Colors.black54,
                  foregroundColor: Colors.white,
                ),
                tooltip: widget.moreLabel,
                onPressed: widget.more,
                icon: Icon(
                  widget.hasGroup ? Icons.folder_outlined : Icons.more_horiz,
                  size: 19,
                ),
              ),
            ),
        ],
      ),
    );
  }
}
