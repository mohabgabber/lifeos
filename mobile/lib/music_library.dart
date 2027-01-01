part of 'music.dart';

enum _FavoriteShelf {
  songs('track', 'Favorite songs', 'song', Icons.music_note_rounded),
  episodes('episode', 'Favorite podcasts', 'episode', Icons.podcasts),
  stations('station', 'Favorite stations', 'station', Icons.radio_rounded);

  const _FavoriteShelf(this.kind, this.title, this.unit, this.icon);
  final String kind, title, unit;
  final IconData icon;
}

extension _MusicLibrary on _MusicState {
  // Favorites are private progress flags. Resolve on every read so a change
  // from a player, a row, or a refreshed catalog is visible immediately.
  List<Json> favoritesFor(_FavoriteShelf shelf) {
    final source = switch (shelf) {
      _FavoriteShelf.songs => songs,
      _FavoriteShelf.episodes => episodes,
      _FavoriteShelf.stations => stations,
    };
    return source.where((t) => pos(t)['favorite'] == true).toList();
  }

  Widget favoriteTile(_FavoriteShelf shelf) {
    final count = tracks
        .where((t) => t['kind'] == shelf.kind && pos(t)['favorite'] == true)
        .length;
    return ListTile(
      contentPadding: EdgeInsets.zero,
      leading: CircleAvatar(
        backgroundColor: mint.withValues(alpha: .12),
        child: Icon(shelf.icon, color: mint),
      ),
      title: Text(shelf.title, style: labelStyle),
      subtitle: Text('$count ${shelf.unit}${count == 1 ? '' : 's'}'),
      trailing: const Icon(Icons.chevron_right_rounded),
      onTap: () {
        if (shelf == _FavoriteShelf.stations) {
          radioBand = _RadioBand.favorites;
          pickPage('Radio');
          return;
        }
        openList(shelf.title, const [], '', shelf);
      },
    );
  }

  Future<void> playFavorite(List<Json> list, int i) async {
    if (current?['id'] != list[i]['id']) return playTracks(list, i);
    // A playing item may have been selected from a mixed search result.
    // Rebase its queue without restarting the song or losing episode progress.
    final id = list[i]['id'];
    await changeQueue(list.map<String>((t) => t['id']).toList(), i);
    if (active && current?['id'] == id) await toggle();
  }

  List<Json> get songs => tracks.where((t) => t['kind'] == 'track').toList();
  List<Json> get episodes =>
      tracks.where((t) => t['kind'] == 'episode').toList()
        ..sort(_publishedOrder);
  int _publishedOrder(Json a, Json b) =>
      (b['data']['published'] ?? b['created']).compareTo(
        a['data']['published'] ?? a['created'],
      );
  List<Json> get mixes => items.where((x) => x['kind'] == 'playlist').toList();
  void pickPage(String name) {
    showRequest++;
    FocusScope.of(context).unfocus();
    collection = '';
    favoriteShelf = null;
    filter = '';
    query.clear();
    page = name;
    if (grant['pinEnabled'] != true) api.rememberSection('music', name);
    redraw();
    if (name == 'History') unawaited(run(history));
  }

  void openList(
    String name,
    List<Json> recordings, [
    String sync = '',
    _FavoriteShelf? shelf,
  ]) {
    FocusScope.of(context).unfocus();
    activeShow = "";
    browseRevision++;
    browsingEpisodes = false;
    episodeFilter = 'All';
    oldestFirst = false;
    syncName = sync;
    favoriteShelf = shelf;
    collection = name;
    filter = '';
    query.clear();
    subset = recordings.map<String>((t) => t['id']).toList();
    redraw();
  }

  List<Json> order(List<String> list) =>
      list.map(trackOf).whereType<Json>().toList();
  List<Json> mixItems(Json m) {
    final data = m['data'];
    if ((data['rule'] ?? '') == '') return order(_ids(data['ids']));
    final n = number(data['match']);
    return tracks.where((t) {
      final p = pos(t);
      final last = DateTime.tryParse(p['playedAt'] ?? '');
      final b = data['conditions'];
      return switch (data['rule']) {
        'blend' =>
          t['kind'] == 'track' &&
              b != null &&
              ((b['genre'] ?? '') == '' ||
                  t['data']['genre']?.toLowerCase() ==
                      b['genre'].toLowerCase()) &&
              number(p['rating']) >= number(b['rating']) &&
              (number(b['year']) == 0 ||
                  (t['data']['date'] ?? '').toString().startsWith(
                    b['year'].toString(),
                  )) &&
              (last == null ||
                  DateTime.now().difference(last).inDays >= number(b['days'])),
        'genre' =>
          t['data']['genre']?.toLowerCase() == data['match']?.toLowerCase(),
        'favorite' => t['kind'] == 'track' && p['favorite'] == true,
        'added' =>
          DateTime.now().difference(DateTime.parse(t['created'])).inDays < n,
        'plays' => number(p['count']) >= n,
        'rating' => number(p['rating']) >= n,
        'last' => last == null || DateTime.now().difference(last).inDays >= n,
        _ => false,
      };
    }).toList();
  }

  String showArtKey(Json t) =>
      "feed/v2/${t['id']}/${t['data']['artStamp'] ?? 'original'}";

  Future<Uint8List> picture(Json t) async {
    final ticket = await call('stream', {'id': t['id'], 'slot': 'art'});
    return api.musicBytes(ticket['path']);
  }

  Widget cover(Json t, double side) {
    final item = t['id'] as String?;
    if (t['kind'] == 'episode' && t['files']?['art'] == null) {
      t = _feedsById[t['parent']] ?? t;
    }
    if (t['kind'] == 'track' &&
        t['files']?['art'] == null &&
        _album(t).isNotEmpty &&
        (t['data']['albumArtist'] ?? t['data']['artist'] ?? '') != '') {
      t = _albumArt[_record(t)] ?? t;
    }
    final file =
        t['files']?['art'] ??
        (t['kind'] == 'feed' && t['data']['artwork'] == true
            ? {'id': t['id']}
            : null);
    Widget fallback() => _artwork(_palette(t), side);
    final artKey = file == null
        ? ''
        : t['kind'] == 'feed' && t['files']?['art'] == null
        ? showArtKey(t)
        : "music/${file['id']}";
    Widget image(Uint8List? bytes) {
      if (bytes == null) return fallback();
      if (item != null) sampleTone(item, artKey, bytes);
      return Image.memory(
        bytes,
        width: side,
        height: side,
        fit: BoxFit.cover,
        cacheWidth: (side * 2).ceil(),
        errorBuilder: (_, _, _) => fallback(),
      );
    }

    if (file != null && t['kind'] == 'feed') {
      final bytes = podcastArt.peek(artKey);
      return ClipRRect(
        key: ValueKey(artKey),
        borderRadius: BorderRadius.circular(side >= 100 ? 14 : 9),
        child: bytes != null
            ? image(bytes)
            : FutureBuilder<Uint8List>(
                future: podcastArt.load(artKey, () => picture(t)),
                builder: (_, snapshot) => image(snapshot.data),
              ),
      );
    }
    final disc = fallback();
    return ClipRRect(
      key: ValueKey(file?['id'] ?? t['id']),
      borderRadius: BorderRadius.circular(side >= 100 ? 14 : 9),
      child: file == null
          ? disc
          : ArtView(
              api: api,
              id: artKey,
              fetch: () => picture(t),
              builder: (_, snap) => image(snap.data),
            ),
    );
  }

  Widget favorite(Json t) {
    final yes = pos(t)['favorite'] == true;
    return IconButton(
      tooltip: yes ? 'Remove favorite' : 'Favorite',
      onPressed: () => run(() => update(t, 'favorite', {'favorite': !yes})),
      icon: Icon(
        yes ? Icons.favorite : Icons.favorite_border,
        color: yes ? mint : dim,
        size: 20,
      ),
    );
  }

  Widget episodeSubtitle(Json t, bool selected, Widget detail) {
    if (t['kind'] != 'episode') return detail;
    Widget status() {
      final saved = pos(t);
      final live =
          selected &&
          current?['id'] == t['id'] &&
          !loadingAudio &&
          (connect.remote || audio.processingState != ja.ProcessingState.idle);
      final length = number(saved['duration']);
      return EpisodeStatus(
        played: saved['played'] == true && !(live && playing),
        position: live ? position : number(saved['position']),
        duration: live && duration > 0
            ? duration
            : length > 0
            ? length
            : number(t['data']['duration']),
        color: mint,
      );
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        detail,
        if (selected)
          ValueListenableBuilder<int>(
            valueListenable: updates,
            builder: (_, _, _) => status(),
          )
        else
          status(),
      ],
    );
  }

  Future<void> queueRecordings(
    List<Json> recordings, {
    bool next = false,
  }) async {
    if (recordings.isEmpty || loadingAudio) return;
    final list = ids;
    final keys = occurrences;
    final offset = next ? math.min(list.length, index + 1) : list.length;
    final added = [for (final _ in recordings) playbackNonce()];
    keys.insertAll(offset, added);
    list.insertAll(offset, recordings.map<String>((x) => x['id']));
    await changeQueue(list, index, entries: keys);
    if (!active || !mounted || connect.remote) return;
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(next ? 'Playing next' : 'Added to queue'),
        action: SnackBarAction(
          label: 'Undo',
          onPressed: () {
            if (!active) return;
            final now = occurrences;
            final line = ids;
            final selected = now.elementAtOrNull(index);
            for (var i = now.length - 1; i >= 0; i--) {
              if (added.contains(now[i])) {
                now.removeAt(i);
                line.removeAt(i);
              }
            }
            unawaited(
              run(
                () => changeQueue(
                  line,
                  math.max(0, now.indexOf(selected ?? '')),
                  entries: now,
                ),
              ),
            );
          },
        ),
      ),
    );
  }

  Widget row(List<Json> list, int i) {
    final t = list[i], d = t['data'];
    final selected = t['id'] == current?['id'];
    final child = GestureDetector(
      onSecondaryTap: () => details(t),
      child: Material(
        animationDuration: Duration(
          milliseconds: MediaQuery.disableAnimationsOf(context) ? 0 : 200,
        ),
        color: selected ? mint.withValues(alpha: .085) : Colors.transparent,
        borderRadius: BorderRadius.circular(14),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
          child: Row(
            children: [
              Expanded(
                child: ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Stack(
                    alignment: Alignment.center,
                    children: [
                      cover(t, 48),
                      if (selected && playing)
                        Container(
                          width: 48,
                          height: 48,
                          decoration: BoxDecoration(
                            color: Colors.black38,
                            borderRadius: BorderRadius.circular(9),
                          ),
                          child: const Icon(
                            Icons.graphic_eq_rounded,
                            color: Colors.white,
                          ),
                        ),
                    ],
                  ),
                  title: Text(
                    _title(t),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: labelStyle.copyWith(
                      color: t['id'] == current?['id'] ? mint : fg,
                    ),
                  ),
                  subtitle: episodeSubtitle(
                    t,
                    selected,
                    Text(
                      [
                        _artist(t),
                        if (d['lossless'] == true) 'Lossless',
                        if (saved[t['id']]?['complete'] == true) 'Offline',
                      ].join(' · '),
                      style: muted,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                  onLongPress: t['owned'] == true && t['kind'] == 'track'
                      ? () => run(() async {
                          final values = await fields(
                            'Quick edit',
                            Json.of(t['data']),
                            (f, _) => [
                              input(f, 'title', 'Title'),
                              input(f, 'artist', 'Artist', optional: true),
                              input(f, 'album', 'Album', optional: true),
                            ],
                          );
                          if (values == null || !active) return;
                          await call('edit', {
                            'id': t['id'],
                            'version': t['version'],
                            'metadata': values,
                          });
                          await reload();
                        })
                      : null,
                  onTap: () => run(
                    favoriteShelf != null
                        ? () => playFavorite(list, i)
                        : selected
                        ? toggle
                        : () => playTracks(list, i),
                  ),
                ),
              ),
              favorite(t),
              IconButton(
                tooltip: 'Recording details',
                icon: const Icon(Icons.more_horiz),
                onPressed: () => details(t),
              ),
            ],
          ),
        ),
      ),
    );
    if (windowsClient) return child;
    return Dismissible(
      key: ValueKey((t['id'], i)),
      background: const Align(
        alignment: Alignment.centerLeft,
        child: Icon(Icons.playlist_add),
      ),
      secondaryBackground: const Align(
        alignment: Alignment.centerRight,
        child: Icon(Icons.favorite),
      ),
      confirmDismiss: (direction) async {
        if (direction == DismissDirection.startToEnd) {
          await run(() => queueRecordings([t]));
        } else {
          final yes = pos(t)['favorite'] == true;
          await run(() => update(t, 'favorite', {'favorite': !yes}));
          if (mounted && active) {
            ScaffoldMessenger.of(context).showSnackBar(
              SnackBar(
                content: Text(yes ? 'Favorite removed' : 'Added to favorites'),
                action: SnackBarAction(
                  label: 'Undo',
                  onPressed: () =>
                      run(() => update(t, 'favorite', {'favorite': yes})),
                ),
              ),
            );
          }
        }
        return false;
      },
      child: child,
    );
  }

  List<Widget> listRows(List<Json> list, {String? label}) => [
    if (label != null && list.isNotEmpty)
      Padding(
        padding: const EdgeInsets.only(top: 18, bottom: 6),
        child: Text(label, style: heading),
      ),
    for (int i = 0; i < list.length; i++) row(list, i),
    if (label == null && list.isEmpty) empty('No recordings here yet.'),
  ];
  Map<String, List<Json>> group(List<Json> list, String Function(Json) name) {
    final result = <String, List<Json>>{};
    for (final t in list) {
      (result[name(t)] ??= []).add(t);
    }
    return result;
  }

  Widget covers(List<Json> list, {bool artists = false, bool compact = false}) {
    final albums = group(
      artists ? list : list.where((t) => _album(t).trim().isNotEmpty).toList(),
      artists ? _artist : _record,
    ).entries.toList();
    if (albums.isEmpty) {
      return empty('Upload recordings to start your library.');
    }
    Widget item(MapEntry<String, List<Json>> entry, double side) => InkWell(
      onTap: () =>
          openList(entry.key, entry.value, artists ? '' : 'album/${entry.key}'),
      child: SizedBox(
        width: side,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (artists)
              ClipOval(child: cover(entry.value.first, side))
            else
              cover(entry.value.first, side),
            gap(7),
            Text(
              artists ? entry.key : _album(entry.value.first),
              style: labelStyle,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
            Text(
              artists
                  ? '${entry.value.length} songs'
                  : _artist(entry.value.first),
              style: muted,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ],
        ),
      ),
    );
    if (compact) {
      return SizedBox(
        height: 160 + MediaQuery.textScalerOf(context).scale(49),
        child: ListView.separated(
          key: PageStorageKey(
            artists ? 'music-artist-shelf' : 'music-album-shelf',
          ),
          primary: false,
          scrollDirection: Axis.horizontal,
          itemCount: albums.length,
          itemBuilder: (_, i) => item(albums[i], 140),
          separatorBuilder: (_, _) => gapX(14),
        ),
      );
    }
    return LayoutBuilder(
      builder: (_, box) {
        final columns = math.max(2, (box.maxWidth / 156).floor());
        final side = (box.maxWidth - 14 * (columns - 1)) / columns;
        return Wrap(
          spacing: 14,
          runSpacing: 18,
          children: albums.map((e) => item(e, side)).toList(),
        );
      },
    );
  }

  List<Widget> listen() {
    final recent = songs..sort((a, b) => b['created'].compareTo(a['created']));
    final top = recent.where((x) => number(pos(x)['count']) > 0).toList()
      ..sort(
        (a, b) => number(pos(b)['count']).compareTo(number(pos(a)['count'])),
      );
    final earlier = top
        .where(
          (x) =>
              DateTime.now()
                  .difference(
                    DateTime.tryParse(pos(x)['playedAt'] ?? '') ??
                        DateTime.now(),
                  )
                  .inDays >=
              14,
        )
        .toList();
    final likes = recent
        .where(
          (t) => pos(t)['favorite'] == true || number(pos(t)['count']) >= 3,
        )
        .map(_artist)
        .toSet();
    final suggestions = recent
        .where((t) => likes.contains(_artist(t)) && pos(t)['playedAt'] == null)
        .take(8)
        .toList();
    final featured = feature;
    final additions = recent
        .where((track) => track['id'] != featured?['id'])
        .take(12)
        .toList();
    final duplicates = group(
      tracks
          .where((x) => x['files']?['original']?['checksum'] != null)
          .toList(),
      (x) => x['files']['original']['checksum'],
    ).values.where((list) => list.length > 1).expand((x) => x).toList();
    final minutes = mixMinutes;
    final mix = <Json>[];
    num length = 0;
    if (recent.isNotEmpty) {
      final picked = <String>{}, artists = <String>{};
      final pool = [...suggestions, ...earlier, ...top, ...recent];
      for (final strict in [true, false]) {
        for (final t in pool) {
          final key = t['files']?['original']?['checksum'] ?? t['id'];
          final seconds = number(t['data']['duration'] ?? pos(t)['duration']);
          if (seconds <= 0 ||
              seconds + length > minutes * 60 ||
              picked.contains(key) ||
              strict && artists.contains(_artist(t))) {
            continue;
          }
          mix.add(t);
          picked.add(key);
          artists.add(_artist(t));
          length += seconds;
          if (minutes * 60 - length < 1) break;
        }
      }
    }
    return [
      gap(8),
      spotlight(featured, recent),
      gap(16),
      shortcuts(),
      for (final x in items.where((x) => x['kind'] == 'upload'))
        tile(
          Icons.upload_file,
          _title(x),
          'Upload paused · choose the same file to resume',
          () => run(upload),
          trailing: 'Resume',
        ),
      if (additions.isNotEmpty) ...[
        gap(22),
        shelf('Recently added', additions, destination: 'Songs'),
        gap(10),
        Container(
          padding: EdgeInsets.symmetric(
            horizontal: windowsClient ? 22 : 15,
            vertical: 17,
          ),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(22),
            border: Border.all(color: fg.withValues(alpha: .07)),
            gradient: LinearGradient(
              colors: [
                Color.lerp(base, const Color(0xff377489), .36)!,
                Color.lerp(base, const Color(0xff398b72), .19)!,
              ],
            ),
          ),
          child: Wrap(
            alignment: WrapAlignment.spaceBetween,
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: 12,
            runSpacing: 10,
            children: [
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.graphic_eq_rounded, color: mint),
                  gapX(8),
                  Flexible(
                    child: Text(
                      'Quick mix',
                      style: heading.copyWith(
                        fontSize: 20,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ),
                ],
              ),
              Wrap(
                spacing: 5,
                runSpacing: 5,
                children: [
                  for (final n in [15, 30, 45, 60, 90])
                    ChoiceChip(
                      label: Text('$n min'),
                      selected: n == mixMinutes,
                      showCheckmark: false,
                      visualDensity: windowsClient
                          ? VisualDensity.compact
                          : VisualDensity.standard,
                      shape: const StadiumBorder(),
                      labelPadding: const EdgeInsets.symmetric(horizontal: 3),
                      labelStyle: labelStyle.copyWith(fontSize: 13),
                      onSelected: (_) {
                        mixMinutes = n;
                        redraw();
                      },
                    ),
                ],
              ),
              if (online)
                SizedBox(
                  width: 260,
                  child: DropdownButton<String>(
                    isExpanded: true,
                    value: mixCurve,
                    items: [
                      for (final entry in const {
                        'normal': 'Favorite order',
                        'smooth': 'Tempo & energy',
                        'harmonic': 'Harmonic transitions',
                        'workout': 'Workout curve',
                      }.entries)
                        DropdownMenuItem(
                          value: entry.key,
                          child: Text(
                            entry.value,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                    ],
                    onChanged: (v) {
                      if (v != null) {
                        mixCurve = v;
                        mixReport = '';
                        redraw();
                      }
                    },
                  ),
                ),
              if (mixReport != '') Text(mixReport, style: muted),
              if (mix.isNotEmpty)
                FilledButton.icon(
                  onPressed: () => run(() async {
                    if (!online || mixCurve == 'normal') {
                      return playTracks(mix, 0);
                    }
                    final result = await call('flow', {
                      'event': mixCurve,
                      'ids': [for (final t in mix) t['id']],
                    });
                    if (!active) return;
                    mixReport =
                        "${result['measured']} measured · ${result['skipped']} often skipped moved to end";
                    final sorted = (result['ids'] as List)
                        .map((id) => trackOf(id))
                        .whereType<Json>()
                        .toList();
                    if (sorted.isNotEmpty) await playTracks(sorted, 0);
                  }),
                  icon: const Icon(Icons.play_arrow_rounded),
                  label: Text(
                    'Play ${mix.length} · ${(length / 60).ceil()} min',
                  ),
                )
              else
                Text('No songs fit this length yet.', style: muted),
            ],
          ),
        ),
      ],
      if (suggestions.isNotEmpty) ...[
        gap(20),
        shelf('Made for you', suggestions),
      ],
      if (recent.any((t) => _album(t).trim().isNotEmpty)) ...[
        gap(18),
        railTitle('Recently added albums', 'Albums'),
        gap(4),
        covers(recent, compact: true),
      ],
      if (top.isNotEmpty)
        LayoutBuilder(
          builder: (_, box) {
            final split = earlier.isNotEmpty && box.maxWidth >= 900;
            final lists = [
              for (final pair in [
                ('Frequent plays', top),
                ('Rediscover', earlier),
              ])
                if (pair.$2.isNotEmpty)
                  SizedBox(
                    width: split ? (box.maxWidth - 26) / 2 : box.maxWidth,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: listRows(
                        pair.$2.take(6).toList(),
                        label: pair.$1,
                      ),
                    ),
                  ),
            ];
            return Wrap(spacing: 26, children: lists);
          },
        ),
      if (recent.map(_artist).toSet().length > 1) ...[
        gap(18),
        railTitle('Artists', 'Artists'),
        gap(4),
        covers(recent, artists: true, compact: true),
      ],
      if (duplicates.isNotEmpty)
        _fold(
          'Duplicate recordings',
          Icons.copy_outlined,
          listRows(duplicates),
        ),
    ];
  }

  Widget podcastDirectory(int columns) {
    final groups = savedGroups;
    final feeds = showRows;
    final inset = windowsClient
        ? (MediaQuery.sizeOf(context).width * .03).clamp(18, 64).toDouble()
        : 16.0;
    final scale = MediaQuery.textScalerOf(context).scale(16) / 16;
    return RefreshIndicator(
      onRefresh: () => run(() async {
        firstPages.clear();
        await reload();
      }),
      child: CustomScrollView(
        key: PageStorageKey(('music-page', widget.tabId, page, collection)),
        primary: false,
        physics: const AlwaysScrollableScrollPhysics(),
        slivers: [
          SliverPadding(
            padding: EdgeInsets.fromLTRB(inset, 12, inset, 0),
            sliver: SliverToBoxAdapter(
              child: Column(
                children: [
                  WorkspaceArt(
                    app: 'music',
                    feature: true,
                    radius: 18,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        vertical: 6,
                        horizontal: 10,
                      ),
                      child: favoriteTile(_FavoriteShelf.episodes),
                    ),
                  ),
                  gap(12),
                  if (!restricted) ...[
                    Align(
                      alignment: Alignment.centerLeft,
                      child: FilledButton.icon(
                        onPressed: () => run(() => subscription()),
                        icon: const Icon(Icons.add),
                        label: const Text('Add podcast'),
                      ),
                    ),
                    gap(8),
                    _fold('Manage podcasts', Icons.podcasts, [
                      tile(
                        Icons.file_upload_outlined,
                        'Import OPML',
                        'Add feeds from a file',
                        () => run(importFeeds),
                      ),
                      if (feeds.any((f) => f['data']['private'] != true))
                        tile(
                          Icons.file_download_outlined,
                          'Export public feeds',
                          'Save feeds as OPML',
                          () => run(exportFeeds),
                        ),
                    ]),
                  ],
                ],
              ),
            ),
          ),
          SliverPadding(
            padding: EdgeInsets.symmetric(horizontal: inset),
            sliver: SliverFixedExtentList(
              itemExtent:
                  (windowsClient ? 126.0 : 100.0) +
                  math.max(0.0, scale - 1) * 94,
              delegate: SliverChildBuilderDelegate(
                (_, index) {
                  final i = index * columns;
                  if (!windowsClient) return podcastTile(feeds[i], groups);
                  return Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        for (var j = 0; j < columns; j++) ...[
                          if (j > 0) const SizedBox(width: 14),
                          Expanded(
                            child: i + j >= feeds.length
                                ? const SizedBox.shrink()
                                : Card(
                                    margin: EdgeInsets.zero,
                                    clipBehavior: Clip.antiAlias,
                                    child: podcastTile(feeds[i + j], groups),
                                  ),
                          ),
                        ],
                      ],
                    ),
                  );
                },
                childCount: (feeds.length + columns - 1) ~/ columns,
                addAutomaticKeepAlives: false,
              ),
            ),
          ),
          SliverPadding(
            padding: EdgeInsets.fromLTRB(inset, 0, inset, 12),
            sliver: SliverList.list(
              children: [
                for (final group in groups.entries.where(
                  (g) => !_feedsById.containsKey(g.key),
                ))
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: cover(group.value.first, 56),
                    title: Text(
                      group.value.first['data']['album'] ?? 'Saved episodes',
                    ),
                    subtitle: Text('${group.value.length} saved episodes'),
                    onTap: () => openList(
                      group.value.first['data']['album'] ?? 'Saved episodes',
                      group.value,
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget podcastTile(Json feed, Map<String, List<Json>> groups) {
    final list = groups[feed['id']] ?? [];
    final data = feed['data'];
    final state = feedStates[feed['id']];
    final title = (data['title'] ?? '').toString().isEmpty
        ? (state == 'failed' ? 'Unavailable feed' : 'Checking feed…')
        : _title(feed);
    return ListTile(
      contentPadding: windowsClient
          ? const EdgeInsets.symmetric(horizontal: 12, vertical: 8)
          : EdgeInsets.zero,
      leading: cover(feed, 56),
      title: Text(title, maxLines: 2, overflow: TextOverflow.ellipsis),
      subtitle: Text(
        [
          if ((data['creator'] ?? '') != '') data['creator'],
          state == 'failed'
              ? 'Check failed'
              : state != null
              ? 'Updating…'
              : (podcastCounts[feed['id']] ?? list.length) == 1
              ? '1 episode'
              : "${podcastCounts[feed['id']] ?? list.length} episodes",
        ].join(' · '),
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
      ),
      onTap: () => online
          ? run(() => readEpisodes(feed['id'], title))
          : openList(title, list),
      trailing: !online || restricted
          ? null
          : Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextButton(
                  onPressed: () => run(() => updateShows(feed['id'])),
                  child: Text(
                    podcastFollowing[feed['id']] == true
                        ? 'Unfollow'
                        : 'Follow',
                  ),
                ),
                IconButton(
                  tooltip: 'Podcast settings',
                  icon: const Icon(Icons.more_vert),
                  onPressed: () => run(() => subscription(feed)),
                ),
              ],
            ),
    );
  }

  List<Widget> playlists() {
    final library = mixes;
    return [
      favoriteTile(_FavoriteShelf.songs),
      Align(
        alignment: Alignment.centerLeft,
        child: TextButton.icon(
          onPressed: busy ? null : () => run(playlist),
          icon: const Icon(Icons.add_rounded),
          label: const Text('New playlist'),
        ),
      ),
      if (library.isEmpty)
        empty('Create your first playlist or save the queue.'),
      if (library.isNotEmpty)
        LayoutBuilder(
          builder: (context, box) {
            const gap = 16.0;
            final columns = ((box.maxWidth + gap) / (windowsClient ? 196 : 155))
                .floor()
                .clamp(1, 8);
            final size = (box.maxWidth - (columns - 1) * gap) / columns;
            return Wrap(
              spacing: gap,
              runSpacing: 20,
              children: [
                for (final mix in library)
                  Builder(
                    key: ValueKey(mix['id']),
                    builder: (context) {
                      final items = mixItems(mix);
                      final title = mix['data']['name'] as String;
                      final art = mix['files']?['art'] != null || items.isEmpty
                          ? mix
                          : items.first;
                      return SizedBox(
                        width: size,
                        child: Material(
                          color: _glow(mix).withValues(alpha: .12),
                          borderRadius: BorderRadius.circular(16),
                          clipBehavior: Clip.antiAlias,
                          child: InkWell(
                            onTap: () =>
                                openList(title, items, 'mix/${mix['id']}'),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Padding(
                                  padding: const EdgeInsets.all(7),
                                  child: WorkspaceSource(
                                    kind: 'playlist',
                                    data: {'id': mix['id'], 'title': title},
                                    child: cover(art, size - 14),
                                  ),
                                ),
                                Padding(
                                  padding: const EdgeInsets.only(
                                    left: 12,
                                    bottom: 8,
                                  ),
                                  child: Row(
                                    children: [
                                      Expanded(
                                        child: Column(
                                          crossAxisAlignment:
                                              CrossAxisAlignment.start,
                                          children: [
                                            Text(
                                              title,
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: labelStyle,
                                            ),
                                            Text(
                                              '${items.length} tracks',
                                              maxLines: 1,
                                              style: muted,
                                            ),
                                          ],
                                        ),
                                      ),
                                      IconButton(
                                        tooltip: 'Playlist details',
                                        icon: const Icon(Icons.more_horiz),
                                        onPressed: () =>
                                            run(() => playlist(list: mix)),
                                      ),
                                    ],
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
            );
          },
        ),
    ];
  }

  Widget downloadStatus() {
    final job = downloadQueue.values.first;
    final t = trackOf(job.item);
    final row = saved[job.item];
    final received = row?['file'] == job.file ? row!['received'] as int : 0;
    final state = pauseRequested
        ? 'Pausing…'
        : downloading
        ? 'Downloading'
        : 'Paused';
    return Container(
      padding: const EdgeInsetsDirectional.only(
        start: 14,
        end: 4,
        top: 8,
        bottom: 8,
      ),
      margin: const EdgeInsets.fromLTRB(12, 4, 12, 4),
      decoration: BoxDecoration(
        gradient: const LinearGradient(
          colors: [Color(0xff173832), Color(0xff191d25)],
        ),
        borderRadius: BorderRadius.circular(18),
      ),
      child: Row(
        children: [
          Expanded(
            child: InkWell(
              onTap: () => pickPage('Offline'),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '$state · ${downloadQueue.length} left',
                    style: muted.copyWith(color: mint),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  Text(
                    t == null ? 'Audio' : _title(t),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  gap(4),
                  LinearProgressIndicator(
                    value: job.size > 0 ? received / job.size : null,
                    color: mint,
                    semanticsLabel: 'Track download',
                  ),
                  gap(3),
                  Text(
                    job.slot == 'pending'
                        ? 'Preparing podcast audio'
                        : '${_size(received)} / ${_size(job.size)}',
                    style: muted,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ],
              ),
            ),
          ),
          IconButton(
            tooltip: downloading ? 'Pause downloads' : 'Resume downloads',
            icon: Icon(
              downloading ? Icons.pause_rounded : Icons.download_rounded,
            ),
            onPressed: pauseRequested || (!downloading && busy)
                ? null
                : () {
                    if (downloading) {
                      pauseRequested = true;
                      api.transfers.pausedByOwner('music', true);
                      unawaited(saveDownloadQueue());
                      redraw();
                    } else {
                      unawaited(run(resumeDownloads));
                    }
                  },
          ),
          if (!downloading)
            IconButton(
              tooltip: 'Clear download queue',
              icon: const Icon(Icons.close),
              onPressed: busy ? null : () => run(clearDownloadQueue),
            ),
        ],
      ),
    );
  }

  List<Widget> offline() => [
    Text(
      "${_size(offlineUsed)} / ${prefs['offlineMB']} MB · Connect before listening offline to renew encrypted playback permissions.",
      style: muted,
    ),
    for (final item in saved.entries)
      if (trackOf(item.key) case final Json t)
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: cover(t, 44),
          title: Text(_title(t)),
          subtitle: Text(
            item.value['complete']
                ? '${_size(item.value['size'])} · ${item.value['slot']}'
                : "${_size(item.value['received'])} / ${_size(item.value['size'])} · ${downloadQueue.isEmpty ? 'Resume' : 'Partial'}",
          ),
          onTap: item.value['complete'] != true && downloadQueue.isNotEmpty
              ? null
              : () => run(
                  () => item.value['complete']
                      ? playTracks([t], 0)
                      : download([t]),
                ),
          trailing: IconButton(
            tooltip: 'Remove download',
            icon: const Icon(Icons.delete_outline),
            onPressed: downloading || loadingAudio
                ? null
                : () => run(() => removeDownload(t)),
          ),
        ),
  ];
  Future<void> history() async {
    final request = ++historyRevision, stamp = generation, selected = year;
    bool current() =>
        mounted &&
        generation == stamp &&
        request == historyRevision &&
        selected == year;
    yearSummary = null;
    historyFailed = false;
    listens = [];
    redraw();
    try {
      final response = await call('history', {'year': selected});
      if (!current()) return;
      if (response['year'] != selected) {
        throw const ApiFailure('Could not load this year.');
      }
      listens = rows(response['listens']);
      yearSummary = MusicYear(_tracksById, listens);
      redraw();
    } catch (e) {
      if (!current()) return;
      historyFailed = true;
      rethrow;
    }
  }

  Widget yearChart(String title, Map<String, double> values) {
    final top = MusicYear.top(values);
    return section(title, [
      for (final e in top) ...[
        Row(
          children: [
            Expanded(
              child: Text(
                e.key,
                style: labelStyle,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            ),
            gapX(8),
            Text(_time(e.value), style: muted),
          ],
        ),
        gap(6),
        LinearProgressIndicator(
          value: e.value / top.first.value,
          color: mint,
          borderRadius: BorderRadius.circular(5),
        ),
        gap(12),
      ],
    ]);
  }

  List<Widget> recap() {
    final played = tracks.where((t) => pos(t)['playedAt'] != null).toList()
      ..sort((a, b) => pos(b)['playedAt'].compareTo(pos(a)['playedAt']));
    final summary = yearSummary;
    final ranked = summary?.ranked ?? <Json>[];
    return [
      Row(
        children: [
          IconButton(
            tooltip: 'Previous year',
            onPressed: year <= 1900
                ? null
                : () {
                    year--;
                    unawaited(run(history));
                  },
            icon: const Icon(Icons.chevron_left),
          ),
          Expanded(
            child: Text(
              'Your year · $year',
              style: heading,
              textAlign: TextAlign.center,
            ),
          ),
          IconButton(
            tooltip: 'Next year',
            onPressed: year >= DateTime.now().toUtc().year
                ? null
                : () {
                    year++;
                    unawaited(run(history));
                  },
            icon: const Icon(Icons.chevron_right),
          ),
        ],
      ),
      if (historyFailed)
        TextButton(onPressed: () => run(history), child: const Text('Retry'))
      else if (summary == null)
        const LinearProgressIndicator()
      else if (summary.total <= 0)
        empty('No listening history for $year.')
      else ...[
        Container(
          padding: const EdgeInsets.all(18),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(22),
            gradient: const LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [Color(0xff12473f), Color(0xff21234c)],
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      '${(summary.total / 60).round()} min',
                      style: headline.copyWith(color: Colors.white),
                    ),
                  ),
                  if (ranked.isNotEmpty) ...[gapX(8), cover(ranked.first, 60)],
                ],
              ),
              gap(8),
              Text(
                [
                  '${_time(summary.total - summary.podcasts)} of music',
                  if (summary.podcasts > 0)
                    '${_time(summary.podcasts)} of podcasts',
                ].join(' · '),
                style: muted.copyWith(color: Colors.white70),
              ),
              if (ranked.isNotEmpty) ...[
                gap(12),
                Wrap(
                  spacing: 8,
                  runSpacing: 5,
                  children: [
                    FilledButton.icon(
                      onPressed: () => run(() => playTracks(ranked, 0)),
                      icon: const Icon(Icons.play_arrow),
                      label: const Text('Play my year'),
                    ),
                    TextButton(
                      style: TextButton.styleFrom(
                        foregroundColor: Colors.white,
                      ),
                      onPressed: () => run(
                        () => playlist(
                          selected: ranked.map<String>((t) => t['id']).toList(),
                        ),
                      ),
                      child: const Text('Save playlist'),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
        if (ranked.isNotEmpty) ...[
          ...listRows(ranked.take(5).toList(), label: 'Top songs'),
          if (ranked.length > 5)
            TextButton(
              onPressed: () => openList('Top songs · $year', ranked),
              child: Text('View top ${ranked.length}'),
            ),
          yearChart('Top artists', summary.artists),
          if (summary.albums.isNotEmpty)
            yearChart('Top albums', summary.albums),
        ],
      ],
      TextButton(
        onPressed: () => run(() async {
          if (await confirm(
            context,
            'Clear listening history?',
            'Also clear playback positions and saved queues.',
            proceed: 'Clear',
          )) {
            final stamp = generation;
            await call('clear', {'confirm': true});
            if (!active || generation != stamp) return;
            episodeCheckpoints.clear();
            await persistEpisodeCheckpoints();
            if (!active || generation != stamp) return;
            historyRevision++;
            listens = [];
            yearSummary = MusicYear(_tracksById, listens);
            await reload();
            await history();
          }
        }),
        child: const Text('Clear history'),
      ),
      ...listRows(played, label: 'Recently played'),
    ];
  }

  List<Widget> searchResults() {
    final q = filter.toLowerCase();
    final list = tracks
        .where(
          (t) =>
              [
                'title',
                'album',
                'artist',
                'composer',
                'genre',
                'description',
                'summary',
                'lyrics',
              ].any(
                (key) =>
                    (t['data'][key] ?? '').toString().toLowerCase().contains(q),
              ),
        )
        .toList();
    return [
      if (online &&
          filter.trim().length >= 2 &&
          (episodeSearch != filter || episodeSearchCursor != ''))
        TextButton(
          onPressed: () => run(() => readEpisodes('', '')),
          child: Text(
            episodeSearch == filter
                ? 'Search more episodes'
                : 'Search all podcast episodes',
          ),
        ),
      ...listRows(list, label: 'Recordings'),
      for (final t in episodes)
        ...timestamps(
          t,
          _title(t),
          rows(t['data']['transcript'])
              .where((n) => n['text'].toString().toLowerCase().contains(q))
              .take(20)
              .toList(),
        ),
    ];
  }

  Widget library() {
    if (!windowsClient ||
        page != 'Podcasts' ||
        collection.isNotEmpty ||
        filter.isNotEmpty) {
      return libraryPage(1);
    }
    return LayoutBuilder(
      builder: (ctx, box) {
        final width =
            box.maxWidth -
            2 * (MediaQuery.sizeOf(ctx).width * .03).clamp(18, 64);
        return libraryPage(
          width >= 1280
              ? 3
              : width >= 790
              ? 2
              : 1,
        );
      },
    );
  }

  Widget libraryPage(int columns) {
    if (page == 'Podcasts' && collection.isEmpty && filter.isEmpty) {
      return podcastDirectory(columns);
    }
    final favoriteList = favoriteShelf;
    final list = favoriteList == null
        ? collection.isEmpty
              ? <Json>[]
              : order(subset)
        : favoritesFor(favoriteList);
    final podcasts =
        list.isNotEmpty && list.every((t) => t['kind'] == 'episode');
    if (podcasts) {
      list.removeWhere((t) {
        final state = pos(t);
        return switch (episodeFilter) {
          'Completed' => state['played'] != true,
          'Downloaded' => saved[t['id']]?['complete'] != true,
          'In progress' =>
            state['played'] == true || number(state['position']) <= 0,
          'Unplayed' =>
            state['played'] == true || number(state['position']) > 0,
          _ => false,
        };
      });
      if (oldestFirst) list.sort((a, b) => _publishedOrder(b, a));
    }
    return RefreshIndicator(
      onRefresh: () => run(reload),
      child: ListView(
        // Keep the vertical offset separate from each horizontal shelf and
        // ExpansionTile. Flutter casts the former to double and the latter to
        // bool when restoring the page.
        key: PageStorageKey(('music-page', widget.tabId, page, collection)),
        primary: false,
        padding: EdgeInsets.symmetric(
          horizontal: windowsClient
              ? (MediaQuery.sizeOf(context).width * .03)
                    .clamp(18, 64)
                    .toDouble()
              : 16,
          vertical: 12,
        ),
        children: [
          if (page == 'Search' && collection.isEmpty) ...[
            TextField(
              key: const ValueKey('music-search'),
              controller: query,
              autofocus: true,
              textInputAction: TextInputAction.search,
              decoration: InputDecoration(
                prefixIcon: const Icon(Icons.search, size: 21),
                hintText: 'Songs, artists, podcasts',
                border: const OutlineInputBorder(
                  borderRadius: BorderRadius.all(Radius.circular(32)),
                ),
                enabledBorder: const OutlineInputBorder(
                  borderRadius: BorderRadius.all(Radius.circular(32)),
                  borderSide: BorderSide.none,
                ),
                focusedBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(32),
                  borderSide: BorderSide(color: mint),
                ),
                suffixIcon: filter.isEmpty
                    ? null
                    : IconButton(
                        tooltip: 'Clear search',
                        icon: const Icon(Icons.close),
                        onPressed: () {
                          query.clear();
                          filter = '';
                          redraw();
                        },
                      ),
              ),
              onChanged: (v) {
                filter = v;
                redraw();
              },
            ),
            gap(16),
          ],
          if (!online) Text('Offline · Downloads only', style: muted),
          if (filter != '')
            ...searchResults()
          else if (collection != '') ...[
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const Icon(Icons.arrow_back),
              title: Text(collection, style: heading),
              onTap: () => pickPage(page),
            ),
            if (podcasts)
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final choice in [
                    'All',
                    'Unplayed',
                    'In progress',
                    'Downloaded',
                    'Completed',
                  ])
                    ChoiceChip(
                      label: Text(choice),
                      selected: episodeFilter == choice,
                      onSelected: (_) {
                        episodeFilter = choice;
                        redraw();
                        unawaited(run(includeEpisodePages));
                      },
                    ),
                  FilterChip(
                    label: const Text('Oldest first'),
                    selected: oldestFirst,
                    onSelected: (yes) {
                      oldestFirst = yes;
                      redraw();
                      unawaited(run(includeEpisodePages));
                    },
                  ),
                ],
              ),
            Row(
              children: [
                Expanded(
                  child: actionButton(
                    'Play',
                    Icons.play_arrow,
                    list.isEmpty ? null : () => run(() => playTracks(list, 0)),
                  ),
                ),
                gapX(),
                _MusicMenu(
                  label: 'Collection options',
                  icon: Icons.more_vert,
                  enabled: list.isNotEmpty,
                  entries: [
                    (
                      'Play next',
                      Icons.playlist_play,
                      () => run(() => queueRecordings(list, next: true)),
                    ),
                    (
                      'Add to queue',
                      Icons.playlist_add,
                      () => run(() => queueRecordings(list)),
                    ),
                    (
                      'Download',
                      Icons.download_outlined,
                      () => run(() => saveSelection(list)),
                    ),
                    if (favoriteList == null)
                      (
                        'Save playlist',
                        Icons.playlist_add,
                        () => run(() => playlist(selected: subset)),
                      ),
                    if (offlineGroup.isNotEmpty)
                      (
                        following.contains(offlineGroup)
                            ? 'Stop automatic downloads'
                            : 'Keep offline',
                        Icons.sync,
                        () => run(
                          () => following.contains(offlineGroup)
                              ? toggleSync(false)
                              : saveSelection(list, keep: true),
                        ),
                      ),
                    if (selections.members.containsKey(offlineGroup))
                      (
                        'Remove download',
                        Icons.delete_outline,
                        () => run(removeSelection),
                      ),
                  ],
                ),
              ],
            ),
            if (selections.members.containsKey(offlineGroup))
              Text(
                selections.status(
                  offlineGroup,
                  (id) => saved[id]?['complete'] == true,
                ),
                style: muted,
              ),
            if (favoriteList != null && list.isEmpty)
              empty(
                favoriteList == _FavoriteShelf.episodes
                    ? 'Tap the heart on an episode to save it here.'
                    : 'Tap the heart on a song to save it here.',
              )
            else
              ...listRows(list),
            if (browsingEpisodes)
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 12),
                child: LinearProgressIndicator(
                  semanticsLabel: 'Checking the remaining podcast episodes',
                ),
              )
            else if (activeShow != '' &&
                (episodeCursors[activeShow] ?? '') != '')
              TextButton(
                onPressed: () =>
                    run(() => readEpisodes(activeShow, collection, more: true)),
                child: const Text('Load more episodes'),
              ),
          ] else ...[
            ...switch (page) {
              'Search' => [
                for (final e in _libraryPages.entries)
                  ListTile(
                    contentPadding: const EdgeInsets.symmetric(horizontal: 6),
                    leading: Icon(e.value, color: mint),
                    title: Text(
                      e.key,
                      style: labelStyle.copyWith(fontSize: 16),
                    ),
                    trailing: const Icon(Icons.chevron_right_rounded),
                    onTap: () => pickPage(e.key),
                  ),
              ],
              'Songs' => listRows(songs),
              'Albums' => [covers(songs)],
              'Artists' => [covers(songs, artists: true)],
              'Favorites' => [
                for (final shelf in _FavoriteShelf.values)
                  if (!restricted || shelf != _FavoriteShelf.stations)
                    favoriteTile(shelf),
              ],
              'Playlists' => playlists(),
              'Radio' => radioPage(),
              'Offline' => offline(),
              'History' => recap(),
              _ => listen(),
            },
          ],
        ],
      ),
    );
  }
}

class MusicYear {
  final artists = <String, double>{};
  final albums = <String, double>{};
  final ranked = <Json>[];
  double total = 0, podcasts = 0;

  MusicYear(Map<String, Json> library, List<Json> listens) {
    final songs = <(Json, double)>[];
    for (final row in listens) {
      final track = library[row['id']];
      final seconds = number(row['seconds']);
      if (track == null || !seconds.isFinite || seconds <= 0) continue;
      total += seconds;
      if (track['kind'] == 'episode') {
        podcasts += seconds;
        continue;
      }
      songs.add((track, seconds));
      final data = track['data'];
      final raw = (data['artist'] as String? ?? '').trim();
      final String artist = raw.isNotEmpty
          ? raw
          : data['albumArtist'] ?? 'Unknown artist';
      artists[artist] = (artists[artist] ?? 0) + seconds;
      if ((data['album'] as String? ?? '').trim().isNotEmpty) {
        final name = _record(track);
        albums[name] = (albums[name] ?? 0) + seconds;
      }
    }
    songs.sort((a, b) {
      final diff = b.$2.compareTo(a.$2);
      return diff != 0 ? diff : (a.$1['id'] as String).compareTo(b.$1['id']);
    });
    ranked.addAll(songs.take(50).map((song) => song.$1));
  }

  static List<MapEntry<String, double>> top(Map<String, double> values) {
    final entries = values.entries.toList()
      ..sort((a, b) {
        final diff = b.value.compareTo(a.value);
        return diff != 0 ? diff : a.key.compareTo(b.key);
      });
    return entries.take(5).toList();
  }
}
