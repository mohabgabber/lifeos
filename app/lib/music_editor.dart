part of 'music.dart';

Widget _switch(Json f, String key, String label, VoidCallback rebuild) =>
    SwitchListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(label),
      value: f[key] == true,
      onChanged: (v) {
        f[key] = v;
        rebuild();
      },
    );
Widget _integer(Json f, String key, String label) => input(
  f,
  key,
  label,
  keyboard: TextInputType.number,
  check: (s) => int.tryParse(s) == null ? 'Enter a whole number' : null,
);

extension _MusicEditing on _MusicState {
  Future<void> unlock() async {
    final f = await fields(
      'Unlock Music',
      {},
      (f, _) => [input(f, 'pin', 'PIN', secret: true)],
      button: 'Unlock',
    );
    if (f == null || !mounted) {
      return;
    }
    await call('unlock', f);
    error = '';
    await load();
  }

  Future<void> pin() async {
    final choice = OptionalPinFields();
    final f = await fields(
      'Music PIN',
      {},
      (f, draw) => [
        ...choice.fields(f, draw, enabled: grant['pinEnabled'] == true),
        input(f, 'currentPassword', 'Account password', secret: true),
        input(
          f,
          'code',
          'Authenticator or recovery code, if enabled',
          secret: true,
          optional: true,
        ),
      ],
    );
    if (f == null || !mounted) {
      return;
    }
    await call('pin', choice.payload(f));
    if (active) {
      grant = await call('access');
      redraw();
      _remote?.sync();
    } else {
      await load();
    }
  }

  Future<void> settings() async {
    final f = await fields(
      'Music settings',
      Json.of(prefs),
      (f, set) => [
        Text(
          "${_size(used)} of ${grant['quotaMB']} MB on the server",
          style: muted,
        ),
        gap(),
        _fold('Audio quality & downloads', Icons.download_outlined, [
          for (final entry in {
            'wifi': 'Wi-Fi',
            'mobile': 'Mobile data',
            'download': 'Offline copies',
          }.entries)
            pick(f, entry.key, entry.value, options(_qualities), (_) => set()),
          Text(
            'Uses a prepared copy at or below the selected bitrate when available, otherwise the original.',
            style: muted,
          ),
          gap(),
          _switch(f, 'wifiOnly', 'Wi-Fi only downloads', set),
          _integer(f, 'offlineMB', 'Offline limit in MB'),
        ], keep: true),
        _fold('Playback', Icons.tune, [
          Wrap(
            spacing: 8,
            children: [
              for (final preset in const [
                ('Gapless', 0),
                ('Soft', 3),
                ('Blend', 6),
                ('Long mix', 10),
              ])
                ChoiceChip(
                  label: Text(preset.$1),
                  selected: f['crossfade'].toString() == preset.$2.toString(),
                  onSelected: (_) {
                    f['crossfade'] = preset.$2;
                    set();
                  },
                ),
            ],
          ),
          KeyedSubtree(
            key: ValueKey(f['crossfade']),
            child: _integer(
              f,
              'crossfade',
              'Crossfade seconds · 0 for gapless albums',
            ),
          ),
          Row(
            children: [
              Expanded(child: _integer(f, 'back', 'Back (seconds)')),
              gapX(),
              Expanded(child: _integer(f, 'forward', 'Forward (seconds)')),
            ],
          ),
          _switch(f, 'skipSilence', 'Skip podcast silence', set),
          _switch(
            f,
            'enhance',
            windowsClient ? 'Level dialogue' : 'Enhance speech',
            set,
          ),
          _switch(f, 'normalize', 'Normalize loudness', set),
          _switch(f, 'noRewind', 'Resume podcasts without context rewind', set),
        ], keep: true),
        _fold('Privacy & access', Icons.lock_outline, [
          _switch(f, 'history', 'Save private listening history', set),
          _switch(
            f,
            'lockScreen',
            'Show playback details and controls when unlocked',
            set,
          ),
        ]),
      ],
    );
    if (f == null || !active) {
      return;
    }
    for (final k in ['offlineMB', 'crossfade', 'forward', 'back']) {
      f[k] = int.parse(f[k].toString());
    }
    await call('settings', {'options': f});
    prefs = f;
    if (current != null && audio.processingState != ja.ProcessingState.idle) {
      await adjust();
    }
    _remote?.sync();
    redraw();
  }

  Future<void> bookmark(Json t) async {
    final f = await fields(
      'Add bookmark',
      {
        'at': current?['id'] == t['id']
            ? position.floor()
            : number(pos(t)['position']).floor(),
      },
      (f, _) => [
        input(f, 'at', 'Seconds', numeric: true),
        input(f, 'text', 'Note', lines: 3),
      ],
    );
    if (f == null || !active) {
      return;
    }
    f['at'] = number(f['at']);
    if (number(f['at']) < 0 || number(f['at']) > 864000) {
      throw const ApiFailure('Choose a valid bookmark time.');
    }
    if ((f['text'] ?? '').toString().trim().isEmpty) {
      f['text'] = _time(number(f['at']));
    }
    await editMoment(t, {...f, 'id': playbackNonce()}, 'add-bookmark');
  }

  Future<void> details(Json original) => sheet('Recording', (ctx) {
    final t = trackOf(original['id']);
    if (t == null) {
      return [empty('This recording has been removed.')];
    }
    final p = pos(t),
        d = t['data'],
        id = t['id'],
        master = t['files']?['original'];
    final episode = t['kind'] == 'episode';
    VoidCallback action(Future<void> Function() fn) => () {
      Navigator.pop(ctx);
      unawaited(run(fn));
    };
    return [
      Row(
        children: [
          cover(t, 76),
          gapX(),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(_title(t), style: heading),
                Text(_artist(t), style: muted),
                Text(
                  [
                    t['audience'],
                    if (master != null) _size(master['size']),
                    if (d['lossless'] == true) 'Lossless',
                  ].join(' · '),
                  style: muted,
                ),
              ],
            ),
          ),
          favorite(t),
        ],
      ),
      gap(),
      Wrap(
        spacing: 6,
        children: [
          actionButton(
            'Play',
            Icons.play_arrow,
            action(() => playTracks([t], 0)),
          ),
          if (saved[id] != null)
            TextButton.icon(
              onPressed: downloading || loadingAudio
                  ? null
                  : action(() => removeDownload(t)),
              icon: const Icon(Icons.download_done),
              label: const Text('Remove download'),
            ),
          TextButton(
            onPressed: action(() => queueRecordings([t], next: true)),
            child: const Text('Play next'),
          ),
          TextButton(
            onPressed: action(() => queueRecordings([t])),
            child: const Text('Add to queue'),
          ),
        ],
      ),
      _fold('Add to playlist', Icons.playlist_add, [
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: const Icon(Icons.add),
          title: const Text('New playlist'),
          onTap: action(() => playlist(selected: [id])),
        ),
        for (final m in mixes.where(
          (m) =>
              (m['data']['rule'] ?? '') == '' &&
              (m['owned'] == true || m['audience'] == 'collaborative') &&
              (m['audience'] == 'private' || t['audience'] == 'household'),
        ))
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: const Icon(Icons.queue_music),
            title: Text(m['data']['name']),
            onTap: action(
              () =>
                  playlist(list: m, selected: [..._ids(m['data']['ids']), id]),
            ),
          ),
      ]),
      _fold('Bookmarks & rating', Icons.star_outline, [
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: const Icon(Icons.bookmark_add_outlined),
          title: const Text('Add bookmark'),
          onTap: action(() => bookmark(t)),
        ),
        ...timestamps(t, 'Bookmarks', rows(p['bookmarks'])),
        Row(
          children: [
            const Text('My rating'),
            gapX(),
            for (int i = 1; i <= 5; i++)
              Expanded(
                child: IconButton(
                  onPressed: () => run(
                    () => update(t, 'rating', {
                      'rating': p['rating'] == i ? 0 : i,
                    }),
                  ),
                  icon: Icon(
                    number(p['rating']) >= i ? Icons.star : Icons.star_border,
                    color: lilac,
                  ),
                ),
              ),
          ],
        ),
      ]),
      if (episode)
        _fold('Episode', Icons.podcasts, [
          for (final field in {
            'played': 'Played',
            'archived': 'Archived',
            'retain': 'Keep episode',
          }.entries)
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(field.value),
              value: p[field.key] == true,
              onChanged: (v) => run(
                () => update(t, 'episode', {
                  for (final k in ['played', 'archived', 'retain'])
                    k: k == field.key ? v : p[k] == true,
                }),
              ),
            ),
          if (master == null)
            TextButton(
              onPressed: action(() async {
                await fetchEpisode(t);
                await reload();
              }),
              child: const Text('Save audio to cloud'),
            )
          else if (p['retain'] != true)
            TextButton(
              onPressed: action(() async {
                if (!await confirm(
                  context,
                  'Remove episode audio?',
                  'Keep episode details and progress.',
                )) {
                  return;
                }
                await call('discard', {'id': id});
                await removeLocal(t);
                await reload();
              }),
              child: const Text('Remove audio'),
            ),
          if (d['summary'] != null) Text(d['summary']),
          if (d['description'] != null) Text(d['description'], style: muted),
          ...timestamps(t, 'Chapters', rows(d['chapters'])),
          ...timestamps(t, 'Transcript', rows(d['transcript'])),
        ]),
      if (master != null || t['owned'] == true)
        _fold('Files & details', Icons.folder_outlined, [
          if (master != null && saved[id]?['complete'] != true)
            TextButton(
              onPressed: action(() => download([t])),
              child: const Text('Download'),
            ),
          if (t['owned'] == true) ...[
            if (t['kind'] == 'track')
              TextButton(
                onPressed: action(() async {
                  await call('identify', {
                    'ids': [id],
                  });
                  if (mounted) {
                    notice(context, 'Queued artwork and tags lookup.');
                  }
                }),
                child: const Text('Find missing artwork'),
              ),
            TextButton(
              onPressed: action(() => editTrack(t)),
              child: const Text('Edit details'),
            ),
            TextButton(
              onPressed: action(() => upload(artwork: id)),
              child: const Text('Set artwork'),
            ),
          ],

          if (t['owned'] == true && encoder && master != null)
            for (final rate in ['64', '128', '256', '320'])
              if (d['lossless'] == true ||
                  number(d['bitrate']) > int.parse(rate))
                tile(
                  Icons.audiotrack,
                  '$rate kbps',
                  t['files'][rate] != null
                      ? _size(t['files'][rate]['size'])
                      : conversions[id]?[rate] ??
                            "Prepare · about ${_size(number(d['duration']) * int.parse(rate) * 125)}",
                  t['files'][rate] != null
                      ? null
                      : () => run(() async {
                          await call('render', {'id': id, 'slot': rate});
                          await reload();
                        }),
                ),
          if (t['owned'] == true)
            TextButton(
              onPressed: action(() => erase(t)),
              child: Text('Delete recording', style: TextStyle(color: coral)),
            ),
        ]),
    ];
  });
  Future<void> erase(Json t) async {
    if (!await confirm(
      context,
      t['kind'] == 'playlist'
          ? 'Delete playlist?'
          : 'Permanently delete this item?',
      t['kind'] == 'playlist'
          ? 'Your tracks stay in Music. If recovery is enabled, find the playlist in Recently deleted.'
          : 'Any playback copies of this item will also be removed.',
    )) {
      return;
    }
    if (current?['id'] == t['id']) {
      await stopAudio();
    }
    await call('erase', {
      'id': t['id'],
      'version': t['version'],
      'confirm': true,
    });
    await removeLocal(t);
    await reload();
  }

  Future<bool> share(String scope, Json? t) async {
    if (scope == 'private' || scope == t?['audience']) {
      return true;
    }
    return confirm(
      context,
      'Share with everyone?',
      'This item and its details will be visible to the household.',
      proceed: 'Share',
    );
  }

  Future<void> editTrack(Json t) async {
    final episode = t['kind'] == 'episode';
    final f = await fields(
      'Edit recording',
      {
        ...t['data'] as Json,
        'audience': t['audience'],
        if (episode) ...{
          'transcript': _timed(t['data']['transcript']),
          'chapters': _timed(t['data']['chapters']),
        },
      },
      (f, set) => [
        if (!episode && !restricted)
          pick(
            f,
            'audience',
            'Visibility',
            options(['private', 'household']),
            (_) => set(),
          ),
        for (final entry in {
          'title': 'Title',
          'artist': 'Track artist',
          'album': 'Album',
          'albumArtist': 'Album artist',
          'genre': 'Genre',
          'composer': 'Composer',
          'date': 'Date',
          'sort': 'Sort title',
          'sortAlbum': 'Sort album',
          'sortArtist': 'Sort artist',
        }.entries)
          input(f, entry.key, entry.value, optional: entry.key != 'title'),
        Row(
          children: [
            Expanded(
              child: input(
                f,
                'disc',
                'Disc',
                optional: true,
                keyboard: TextInputType.number,
              ),
            ),
            gapX(),
            Expanded(
              child: input(
                f,
                'track',
                'Track',
                optional: true,
                keyboard: TextInputType.number,
              ),
            ),
          ],
        ),
        if (episode) ...[
          input(f, 'summary', 'Summary', optional: true, lines: 4),
          input(
            f,
            'chapters',
            'Chapters · mm:ss text',
            optional: true,
            lines: 5,
          ),
          input(
            f,
            'transcript',
            'Transcript · mm:ss text',
            optional: true,
            lines: 8,
          ),
          TextButton(
            onPressed: () => run(() async {
              final file = (await FilePicker.pickFiles()).firstOrNull;
              if (file == null ||
                  (await file.length() ?? 0) > 1048576 ||
                  !active) {
                return;
              }
              final raw = utf8.decode(await file.readAsBytes());
              try {
                final data = jsonDecode(raw) as Json;
                for (final key in ['transcript', 'chapters']) {
                  if (data[key] != null) {
                    f[key] = _timed(data[key]);
                  }
                }
                if (data['summary'] != null) {
                  f['summary'] = data['summary'];
                }
              } catch (_) {
                f['transcript'] = raw;
              }
              set();
            }),
            child: const Text('Import timestamped text or JSON'),
          ),
        ] else
          input(f, 'lyrics', 'Lyrics or timed LRC', optional: true, lines: 8),
      ],
    );
    if (f == null || !active) {
      return;
    }
    final audience = f.remove('audience');
    if (!await share(audience, t)) {
      return;
    }
    for (final k in ['track', 'disc']) {
      f[k] = number(f[k]).toInt();
    }
    if (episode) {
      for (final k in ['transcript', 'chapters']) {
        f[k] = _timestamps(f[k] ?? '');
      }
    }
    await call('edit', {
      'id': t['id'],
      'version': t['version'],
      'audience': audience,
      'confirm': true,
      'metadata': f,
    });
    await reload();
  }

  Future<void> playlist({Json? list, List<String>? selected}) async {
    if (list == null && selected != null && selected.isNotEmpty) {
      final byKind = <String, List<String>>{};
      for (final id in selected) {
        final kind = trackOf(id)?['kind'];
        if (kind == 'track' || kind == 'episode') {
          (byKind[kind] ??= []).add(id);
        }
      }
      if (byKind.length > 1) {
        final kind = await showDialog<String>(
          context: context,
          builder: (ctx) => SimpleDialog(
            title: const Text('Save a playlist'),
            children: [
              for (final entry in byKind.entries)
                SimpleDialogOption(
                  onPressed: () => Navigator.pop(ctx, entry.key),
                  child: Text(
                    '${entry.value.length} ${entry.key == 'track' ? 'songs' : 'episodes'}',
                  ),
                ),
            ],
          ),
        );
        if (kind == null || !active) {
          return;
        }
        selected = byKind[kind];
      }
    }
    final owner = list == null || list['owned'] == true;
    final editable =
        owner || list['audience'] == 'collaborative' && !restricted;
    final songs = List<String>.of(selected ?? _ids(list?['data']['ids']));
    final initial = <String, dynamic>{
      'audience': list?['audience'] ?? 'private',
      'rule': '',
      ...?list?['data'] as Json?,
      for (final key in ['genre', 'year', 'rating', 'days'])
        'filter$key': list?['data']?['conditions']?[key]?.toString() ?? '',
    };
    Future<void> export() async {
      final text = StringBuffer('#EXTM3U\n');
      for (final t in mixItems(list!)) {
        final name = '${_artist(t)} - ${_title(t)}'.replaceAll(
          RegExp(r'[\r\n]'),
          ' ',
        );
        text.writeln('#EXTINF:${number(t['data']['duration']).floor()},$name');
        text.writeln('lifeos://music/${t['id']}');
      }
      await FilePicker.saveFile(
        fileName: 'playlist.m3u',
        bytes: utf8.encode(text.toString()),
      );
    }

    Future<void> Function()? other;
    final f = await fields('Playlist', initial, (f, set) {
      VoidCallback action(Future<void> Function() fn) => () {
        other = fn;
        Navigator.pop(context);
      };
      return [
        if (editable) ...[
          input(f, 'name', 'Name'),
          if (owner && !restricted)
            pick(
              f,
              'audience',
              'Visibility',
              options(['private', 'household', 'collaborative']),
              (_) {
                f['rule'] = '';
                set();
              },
            ),
          if (f['audience'] == 'private')
            pick(
              f,
              'rule',
              'Include',
              const {
                '': 'Selected recordings',
                'blend': 'Combine filters',
                'favorite': 'Favorite songs',
                'genre': 'Genre',
                'added': 'Added in the last N days',
                'rating': 'Minimum rating',
                'plays': 'Minimum play count',
                'last': 'Unplayed for N days',
              },
              (_) => set(),
              optional: true,
            ),
          if (f['rule'] == '') ...[
            MusicPlaylistSelection(
              songs: songs,
              tracks: tracks,
              shared: f['audience'] != 'private',
            ),
          ] else if (f['rule'] == 'blend') ...[
            input(f, 'filtergenre', 'Genre', optional: true),
            for (final e in const {
              'rating': ('Minimum rating', 5),
              'days': ('Not played for days', 36500),
              'year': ('Release year', 9999),
            }.entries)
              input(
                f,
                'filter${e.key}',
                e.value.$1,
                optional: true,
                keyboard: TextInputType.number,
                check: (v) =>
                    v.isEmpty ||
                        ((int.tryParse(v) ?? 0) > 0 &&
                            (int.tryParse(v) ?? 0) <= e.value.$2)
                    ? null
                    : 'Check this number',
              ),
          ] else if (f['rule'] != 'favorite')
            f['rule'] == 'genre'
                ? input(f, 'match', 'Genre')
                : _integer(f, 'match', 'Value'),
        ] else
          Text(f['name'], style: heading),
        if (list != null) ...[
          TextButton(
            onPressed: action(export),
            child: const Text('Export M3U'),
          ),
          if (owner) ...[
            TextButton(
              onPressed: action(() => upload(artwork: list['id'])),
              child: const Text('Change artwork'),
            ),
            TextButton(
              onPressed: action(() => erase(list)),
              child: Text('Delete playlist', style: TextStyle(color: coral)),
            ),
          ],
        ],
      ];
    }, button: editable ? 'Save' : 'Done');
    if (!active) {
      return;
    }
    if (other != null) {
      await other!();
      return;
    }
    if (!editable || f == null || !await share(f['audience'], list)) {
      return;
    }
    final draft = <String, dynamic>{
      'name': f['name'],
      'ids': f['rule'] == '' ? songs : <String>[],
      'rule': f['rule'],
      'match': f['match']?.toString() ?? '',
      if (f['rule'] == 'blend')
        'conditions': {
          'genre': f['filtergenre'] ?? '',
          for (final k in ['year', 'rating', 'days'])
            k: int.tryParse(f['filter$k'] ?? '') ?? 0,
        },
    };
    final stamp = generation;
    final String audience = f['audience'];
    Json request = {
      'id': ?list?['id'],
      'version': ?list?['version'],
      'mix': draft,
      'audience': audience,
      'confirm': true,
    };
    while (active && generation == stamp) {
      try {
        await call('playlist', request);
        break;
      } on ApiFailure catch (error) {
        if (error.code != 409 || list == null || !request.containsKey('id')) {
          rethrow;
        }
        if (!active || stamp != generation) {
          return;
        }
        await reload();
        if (!mounted || !active || !widget.visible || stamp != generation) {
          return;
        }
        final latest = mixes.where((m) => m['id'] == list['id']).firstOrNull;
        final extra = musicPlaylistAdditions(
          list,
          draft,
          audience,
          latest,
          _tracksById,
          restricted,
        );
        final available = _ids(draft['ids']).every(_tracksById.containsKey);
        final choice = await showAppSheet<String>(
          context: context,
          builder: (ctx) => SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text('Playlist changed on another device', style: headline),
                gap(),
                if (latest != null)
                  Text(
                    "Latest version · ${latest['data']['name']} · ${mixItems(latest).length} recordings",
                    style: muted,
                  ),
                Text(
                  "Your edit · ${draft['name']} · ${mixItems({'data': draft}).length} recordings",
                ),
                if (extra.isNotEmpty) ...[
                  gap(),
                  const Text(
                    'Keep the latest order and add these recordings at the end.',
                  ),
                  ConstrainedBox(
                    constraints: const BoxConstraints(maxHeight: 180),
                    child: ListView.builder(
                      shrinkWrap: true,
                      itemCount: extra.length,
                      itemBuilder: (_, i) {
                        final song = trackOf(extra[i]);
                        return Text(
                          song == null ? 'Unavailable' : _title(song),
                          style: muted,
                        );
                      },
                    ),
                  ),
                  FilledButton(
                    onPressed: () => Navigator.pop(ctx, 'append'),
                    child: Text('Append ${extra.length} to latest'),
                  ),
                ],
                gap(),
                if (available) ...[
                  const Text(
                    'A private copy keeps your edits in a new playlist. Artwork stays with the original.',
                  ),
                  OutlinedButton(
                    onPressed: () => Navigator.pop(ctx, 'copy'),
                    child: const Text('Save private copy'),
                  ),
                ] else
                  const Text('Some recordings are no longer available.'),
                TextButton(
                  onPressed: () => Navigator.pop(ctx),
                  child: const Text('Keep latest and discard my edit'),
                ),
              ],
            ),
          ),
        );
        if (choice == null || !active || stamp != generation) {
          return;
        }
        if (choice == 'append' && latest != null && extra.isNotEmpty) {
          request = {
            'id': latest['id'],
            'version': latest['version'],
            'audience': audience,
            'mix': {
              ...latest['data'] as Json,
              'ids': [..._ids(latest['data']['ids']), ...extra],
            },
          };
        } else if (choice == 'copy' && available) {
          request = {'audience': 'private', 'mix': draft};
        } else {
          return;
        }
      }
    }
    if (active && stamp == generation) {
      await reload();
    }
  }

  Future<void> subscription([Json? feed]) async {
    String op = 'subscribe';
    final f = await fields(
      feed == null ? 'Add podcast' : 'Edit podcast',
      {'private': true, 'notify': false, ...?feed?['data'] as Json?},
      (f, set) => [
        if (feed == null)
          input(
            f,
            'url',
            'RSS links · one per line',
            lines: 6,
            keyboard: TextInputType.multiline,
          )
        else ...[
          input(f, 'title', 'Name', optional: true),
          _switch(f, 'private', 'Private · exclude from OPML', set),

          _switch(
            f,
            'auto',
            'Download new episodes to the library and this device',
            set,
          ),
          const Text(
            'Future releases only. Device downloads respect your offline budget and Wi-Fi setting.',
          ),
          Row(
            children: [
              Expanded(
                child: input(
                  f,
                  'quietFrom',
                  'Quiet from · HH:mm',
                  optional: true,
                ),
              ),
              gapX(),
              Expanded(
                child: input(f, 'quietTo', 'Until · HH:mm', optional: true),
              ),
            ],
          ),
          TextButton(
            onPressed: () {
              op = 'refresh';
              Navigator.pop(context, f);
            },
            child: const Text('Refresh episodes'),
          ),
          TextButton(
            onPressed: () {
              op = 'unsubscribe';
              Navigator.pop(context, f);
            },
            child: Text('Remove feed', style: TextStyle(color: coral)),
          ),
        ],
      ],
    );
    if (f == null || !active) {
      return;
    }
    if (!mounted) {
      return;
    }
    if (op == 'unsubscribe' &&
        !await confirm(
          context,
          'Remove feed?',
          'Imported episodes will stay in your library.',
        )) {
      return;
    }
    if (feed == null) {
      final links = const LineSplitter()
          .convert(f['url'] ?? '')
          .map((s) => s.trim())
          .where((s) => s.isNotEmpty)
          .toSet();
      final failures = <int>[];
      var line = 0;
      for (final link in links) {
        if (!active) {
          return;
        }
        line++;
        try {
          await call('subscribe', {
            'feed': {'url': link, 'private': true, 'notify': false},
          });
        } catch (_) {
          failures.add(line);
        }
      }
      await reload();
      if (failures.isNotEmpty) {
        show('Check RSS links ${failures.join(", ")}');
      }
      return;
    }
    await call(op, {
      'id': feed['id'],
      'version': feed['version'],
      if (op == 'subscribe') 'feed': f,
      'confirm': true,
    });
    await reload();
  }

  Future<void> importFeeds() async {
    final file = (await FilePicker.pickFiles()).firstOrNull;
    if (file == null || !active) {
      return;
    }
    final data = await call('opml', {
      'xml': utf8.decode(await file.readAsBytes()),
    });
    final feeds = rows(data['feeds']);
    if (feeds.isEmpty) {
      show('No valid feeds found.');
      return;
    }
    if (!active ||
        !mounted ||
        !await confirm(
          context,
          'Import ${feeds.length} private feeds?',
          'The server will contact these feeds now.',
        )) {
      return;
    }
    var failed = 0;
    for (final f in feeds) {
      if (!active) {
        return;
      }
      try {
        await call('subscribe', {'feed': f});
      } on ApiFailure catch (e) {
        if (e.code == 401 || e.code == 423) {
          rethrow;
        }
        failed++;
      }
    }
    await reload();
    if (failed > 0) {
      show('Could not import $failed feeds.');
    }
  }

  Future<void> exportFeeds() async {
    final data = await call('export');
    if (active) {
      await FilePicker.saveFile(
        fileName: 'podcasts.opml',
        bytes: utf8.encode(data['xml']),
      );
    }
  }
}

class MusicPlaylistSelection extends StatefulWidget {
  const MusicPlaylistSelection({
    super.key,
    required this.songs,
    required this.tracks,
    required this.shared,
  });
  final List<String> songs;
  final List<Json> tracks;
  final bool shared;
  @override
  State<MusicPlaylistSelection> createState() => _MusicPlaylistSelectionState();
}

class _MusicPlaylistSelectionState extends State<MusicPlaylistSelection> {
  static const pageSize = 30;
  String query = '';
  int page = 0;
  late Map<String, Json> index;
  @override
  void initState() {
    super.initState();
    index = byID();
  }

  Map<String, Json> byID() => {
    for (final t in widget.tracks) t['id'] as String: t,
  };
  @override
  void didUpdateWidget(MusicPlaylistSelection oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.tracks != widget.tracks) {
      index = byID();
    }
  }

  bool allowed(String id) =>
      index.containsKey(id) &&
      (!widget.shared || index[id]?['audience'] == 'household');
  @override
  Widget build(BuildContext context) {
    final songs = widget.songs;
    final offset = math.min(
      page * pageSize,
      math.max(0, (songs.length - 1) ~/ pageSize) * pageSize,
    );
    final end = math.min(offset + pageSize, songs.length);
    final invalid = songs.where((v) => !allowed(v)).length;
    final chosen = songs.toSet();
    final matches = widget.tracks
        .where(
          (t) =>
              allowed(t['id']) &&
              !chosen.contains(t['id']) &&
              (query.isEmpty ||
                  '${_title(t)} ${_artist(t)} ${_album(t)}'
                      .toLowerCase()
                      .contains(query)),
        )
        .take(8);
    return FormField<bool>(
      validator: (_) => songs.any((id) => !allowed(id))
          ? 'Remove unavailable or private recordings first.'
          : null,
      builder: (field) => Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (invalid > 0)
            TextButton(
              onPressed: () => setState(() {
                songs.removeWhere((id) => !allowed(id));
                field.didChange(true);
              }),
              child: Text('Remove $invalid private or unavailable recordings'),
            ),
          if (field.hasError && invalid > 0)
            Text(field.errorText!, style: TextStyle(color: coral)),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            maintainState: true,
            initiallyExpanded: songs.isEmpty,
            key: const PageStorageKey('music-add-recordings'),
            title: const Text('Add recordings'),
            children: [
              TextField(
                key: const PageStorageKey('music-add-recordings-search'),
                onChanged: (v) =>
                    setState(() => query = v.trim().toLowerCase()),
                decoration: const InputDecoration(
                  labelText: 'Search songs, artists and albums',
                  prefixIcon: Icon(Icons.search),
                ),
              ),
              if (matches.isEmpty)
                const Padding(
                  padding: EdgeInsets.all(12),
                  child: Text('No other recordings found.'),
                ),
              for (final t in matches)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(
                    _title(t),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: Text(
                    _artist(t),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  trailing: const Icon(Icons.add_circle_outline),
                  onTap: () => setState(() {
                    page = songs.length ~/ pageSize;
                    songs.add(t['id']);
                  }),
                ),
            ],
          ),
          if (songs.length > pageSize)
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                IconButton(
                  tooltip: 'Previous page',
                  onPressed: offset == 0
                      ? null
                      : () => setState(() => page = offset ~/ pageSize - 1),
                  icon: const Icon(Icons.chevron_left),
                ),
                Text('${offset + 1}–$end / ${songs.length}'),
                IconButton(
                  tooltip: 'Next page',
                  onPressed: end >= songs.length
                      ? null
                      : () => setState(() => page = offset ~/ pageSize + 1),
                  icon: const Icon(Icons.chevron_right),
                ),
              ],
            ),
          if (end > offset)
            ReorderableListView.builder(
              buildDefaultDragHandles: false,
              physics: const NeverScrollableScrollPhysics(),
              shrinkWrap: true,
              itemCount: end - offset,
              onReorderItem: (from, to) {
                if (from != to) {
                  setState(() {
                    songs.insert(offset + to, songs.removeAt(offset + from));
                  });
                }
              },
              itemBuilder: (_, n) {
                final i = n + offset;
                return ListTile(
                  key: ValueKey((i, songs[i])),
                  leading: ReorderableDragStartListener(
                    index: n,
                    child: const Tooltip(
                      message: 'Drag to reorder',
                      child: Icon(Icons.drag_handle),
                    ),
                  ),
                  contentPadding: EdgeInsets.zero,
                  title: Text(
                    "${i + 1}. ${index[songs[i]] == null ? 'Unavailable' : _title(index[songs[i]]!)}",
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: !allowed(songs[i])
                      ? const Text('Private or unavailable')
                      : null,
                  trailing: PopupMenuButton<int>(
                    tooltip: 'Track options',
                    onSelected: (delta) => setState(() {
                      final id = songs.removeAt(i);
                      if (delta != 0) {
                        songs.insert(i + delta, id);
                        page = (i + delta) ~/ pageSize;
                      }
                    }),
                    itemBuilder: (_) => [
                      if (i > 0)
                        const PopupMenuItem(value: -1, child: Text('Move up')),
                      if (i + 1 < songs.length)
                        const PopupMenuItem(value: 1, child: Text('Move down')),
                      if (i > 1)
                        PopupMenuItem(
                          value: -i,
                          child: const Text('Move to start'),
                        ),
                      if (i + 2 < songs.length)
                        PopupMenuItem(
                          value: songs.length - 1 - i,
                          child: const Text('Move to end'),
                        ),
                      const PopupMenuItem(value: 0, child: Text('Remove')),
                    ],
                  ),
                );
              },
            ),
        ],
      ),
    );
  }
}

List<String> musicPlaylistAdditions(
  Json base,
  Json draft,
  String audience,
  Json? latest,
  Map<String, Json> tracks,
  bool restricted,
) {
  if (latest == null ||
      base['id'] != latest['id'] ||
      latest['version'] <= base['version'] ||
      base['audience'] != audience ||
      latest['audience'] != audience ||
      (latest['owned'] != true &&
          (restricted || audience != 'collaborative')) ||
      base['data']['name'] != draft['name'] ||
      [
        base['data'],
        latest['data'],
        draft,
      ].any((m) => (m['rule'] ?? '') != '')) {
    return [];
  }
  final before = _ids(base['data']['ids']),
      proposed = _ids(draft['ids']),
      after = _ids(latest['data']['ids']);
  if (proposed.length <= before.length) {
    return [];
  }
  for (int i = 0; i < before.length; i++) {
    if (proposed[i] != before[i]) {
      return [];
    }
  }
  bool usable(String id) =>
      tracks.containsKey(id) &&
      (audience == 'private' || tracks[id]?['audience'] == 'household');
  if (!after.every(usable)) {
    return [];
  }
  final seen = before.toSet(), current = after.toSet();
  final extra = <String>[];
  for (final id in proposed.skip(before.length)) {
    if (!seen.add(id) || !usable(id)) {
      return [];
    }
    if (!current.contains(id)) {
      extra.add(id);
    }
  }
  return after.length + extra.length <= 5000 ? extra : [];
}
