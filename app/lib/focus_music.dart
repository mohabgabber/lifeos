part of 'music.dart';

// Mind receives only a display label and a selection reference. The Music
// session resolves it again at playback, including any smart-playlist rules.
final _musicHosts = Expando<_MusicState>();

Future<_MusicState> _focusHost(LedgerApi api) async {
  await api.prepareMusic?.call();
  final h = _musicHosts[api];
  if (h == null) throw const ApiFailure('Open Music first.');
  await h.ready.future.timeout(const Duration(seconds: 18));
  if (h.mounted && h.view == 'locked') await h.unlock();
  if (!h.active) {
    throw const ApiFailure('Unlock Music to choose focus music.');
  }
  return h;
}

// Keep this representation in sync with focusAlbumId in musicDomain.ts.
String _focusArtist(Json t) {
  final String artist = t['data']['albumArtist'] ?? '';
  if (artist.isNotEmpty) return artist;
  final songArtist = _artist(t);
  return songArtist.isEmpty ? 'Unknown artist' : songArtist;
}

String _focusAlbumId(Json t) {
  final String name = t['data']['album'] ?? '';
  if (t['kind'] != 'track' || name.trim().isEmpty) return '';
  return 'album:${jsonEncode([_focusArtist(t), name])}';
}

List<Json> focusAlbums(List<Json> songs) {
  final albums = <String, Json>{};
  for (final t in songs) {
    final id = _focusAlbumId(t);
    if (id.isEmpty) continue;
    final album = albums.putIfAbsent(
      id,
      () => {'id': id, 'name': '${_album(t)} · ${_focusArtist(t)}', 'count': 0},
    );
    album['count']++;
  }
  return albums.values.toList()
    ..sort((a, b) => (a['name'] as String).compareTo(b['name']));
}

List<Json> focusTracks(List<Json> songs, String id) {
  if (id.isEmpty) return [];
  if (!id.startsWith('album:')) {
    return songs
        .where((t) => ['track', 'station'].contains(t['kind']) && t['id'] == id)
        .toList();
  }
  return songs.where((t) => _focusAlbumId(t) == id).toList()..sort((a, b) {
    final int disc = a['data']['disc'] ?? 1, otherDisc = b['data']['disc'] ?? 1;
    if (disc != otherDisc) return disc.compareTo(otherDisc);
    final int track = a['data']['track'] ?? 0,
        otherTrack = b['data']['track'] ?? 0;
    if (track != otherTrack) return track.compareTo(otherTrack);
    final String name = a['data']['sort'] ?? _title(a);
    return name.compareTo(b['data']['sort'] ?? _title(b));
  });
}

Future<Json?> chooseFocusMusic(BuildContext context, LedgerApi api) async {
  final h = await _focusHost(api);
  if (!context.mounted) return null;
  var query = '';
  final songs = [...h.songs, ...h.stations];
  final albums = focusAlbums(songs);
  return showAppSheet<Json>(
    context: context,
    builder: (c) => StatefulBuilder(
      builder: (c, draw) {
        bool match(String text) => text.toLowerCase().contains(query);
        final entries = [
          for (final m in h.mixes)
            if (match(m['data']['name']))
              <String, dynamic>{
                'id': m['id'],
                'name': m['data']['name'],
                'playlist': true,
              },
          for (final album in albums)
            if (match(album['name'])) album,
          for (final t in songs)
            if (match(
              '${_title(t)} ${_artist(t)} ${_album(t)} ${_focusArtist(t)}',
            ))
              <String, dynamic>{
                'id': t['id'],
                'name': _title(t),
                'artist': _artist(t),
              },
        ];
        return ValueListenableBuilder<int>(
          valueListenable: h.updates,
          builder: (c, _, child) {
            if (!h.active) {
              return const ListTile(title: Text('Music is locked.'));
            }
            return child!;
          },
          child: Padding(
            padding: const EdgeInsets.fromLTRB(18, 0, 18, 12),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text('Focus music', style: headline),
                gap(),
                TextField(
                  onChanged: (s) => draw(() => query = s.toLowerCase().trim()),
                  decoration: const InputDecoration(
                    hintText: 'Find albums, playlists or songs',
                    prefixIcon: Icon(Icons.search),
                  ),
                ),
                ListTile(
                  leading: const Icon(Icons.music_off),
                  title: const Text('No focus music'),
                  onTap: () => Navigator.pop(c, <String, dynamic>{}),
                ),
                if (entries.isEmpty)
                  const ListTile(title: Text('No matching music.')),
                Flexible(
                  child: ListView.builder(
                    shrinkWrap: true,
                    itemCount: entries.length,
                    itemBuilder: (c, i) {
                      final row = entries[i];
                      final int? count = row['count'];
                      return ListTile(
                        leading: Icon(
                          count != null
                              ? Icons.album_outlined
                              : row['playlist'] == true
                              ? Icons.queue_music
                              : Icons.music_note,
                        ),
                        title: Text(
                          row['name'],
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        subtitle: Text(
                          count == null
                              ? (row['artist'] ?? 'Playlist')
                              : 'Album · $count ${count == 1 ? 'song' : 'songs'}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        onTap: () => Navigator.pop(c, row),
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
        );
      },
    ),
  );
}

Future<void> startFocusMusic(LedgerApi api, Json choice) async {
  final h = await _focusHost(api);
  final String id = choice['id'] ?? '';
  final mix = h.mixes.where((m) => m['id'] == id).firstOrNull;
  final list = mix == null
      ? focusTracks([...h.songs, ...h.stations], id)
      : h.mixItems(mix);
  if (list.isEmpty) {
    throw const ApiFailure('This selection has no playable tracks.');
  }
  await h.playTracks(list, 0, daily: true);
}

class FocusMusicVolume extends StatelessWidget {
  const FocusMusicVolume(this.api, {super.key});

  final LedgerApi api;

  @override
  Widget build(BuildContext context) {
    final h = _musicHosts[api];
    if (h == null || !h.mounted) return const SizedBox.shrink();
    return ValueListenableBuilder<int>(
      valueListenable: h.updates,
      builder: (context, _, child) {
        if (!h.active || h.current == null || h.playbackLease == null) {
          return const SizedBox.shrink();
        }
        return Column(
          children: [
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                _title(h.current!),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(_artist(h.current!)),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  IconButton(
                    tooltip: h.playing ? 'Pause' : 'Play',
                    onPressed: () => h.run(h.toggle),
                    icon: Icon(h.playing ? Icons.pause : Icons.play_arrow),
                  ),
                  IconButton(
                    tooltip: 'Next',
                    onPressed: () => h.run(() => h.skip(1)),
                    icon: const Icon(Icons.skip_next),
                  ),
                ],
              ),
            ),
            Row(
              children: [
                const Icon(Icons.volume_up_outlined),
                gapX(8),
                const Text('Music'),
                Expanded(
                  child: Slider(
                    value: h.volume,
                    label: '${(h.volume * 100).round()}%',
                    semanticFormatterCallback: (v) =>
                        'Music volume ${(v * 100).round()} percent',
                    onChanged: (v) {
                      if (!h.active || h._audio == null) return;
                      h.volume = v;
                      h.redraw();
                      unawaited(h.audio.setVolume(v));
                    },
                  ),
                ),
                Text('${(h.volume * 100).round()}%'),
              ],
            ),
          ],
        );
      },
    );
  }
}
