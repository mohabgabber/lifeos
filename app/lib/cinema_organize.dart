part of 'main.dart';

const _screenTypes = [
  'Movie',
  'Movie franchise',
  'Series',
  'Miniseries',
  'Documentary',
  'Documentary series',
  'Anime',
  'Personal videos',
];
const _captionLanguages = {
  'eng': 'English',
  'ara': 'Arabic',
  'fra': 'French',
  'deu': 'German',
  'spa': 'Spanish',
  'ita': 'Italian',
  'jpn': 'Japanese',
  'kor': 'Korean',
  'tur': 'Turkish',
  'por': 'Portuguese',
  'rus': 'Russian',
  'hin': 'Hindi',
  'zho': 'Chinese',
  'nld': 'Dutch',
};
bool _showType(Json g) => const [
  'Series',
  'Miniseries',
  'Documentary series',
  'Anime',
].contains(g['type']);
bool _filmType(Json? g) =>
    const ['Movie', 'Movie franchise', 'Documentary'].contains(g?['type']);
bool _soloFilm(Json g) => _filmType(g) && g['items'].length == 1;
List<List<Json>> cinemaEditions(List<Json> items, Json g) {
  final sets = <String, List<Json>>{};
  for (final m in items) {
    final id = m['id'] as String;
    final s = g['slots']?[id];
    final key = s != null && _showType(g) && s['episode'] > 0
        ? "${s['season']}/${s['episode']}"
        : s != null && _filmType(g) && s['part'] > 0
        ? "part${s['part']}"
        : id;
    (sets[key] ??= []).add(m);
  }
  return sets.values.toList();
}

List<Json> cinemaSequence(List<Json> items, Json g, [Json? selected]) {
  if (g['slots'] == null) {
    return items;
  }
  final line = <Json>[];
  for (final cuts in cinemaEditions(items, g)) {
    cuts.sort((a, b) {
      final cmp = (b['progress']['playedAt'] as String? ?? '').compareTo(
        a['progress']['playedAt'] ?? '',
      );
      return cmp != 0
          ? cmp
          : (b['progress']['watched'] == true ? 1 : 0) -
                (a['progress']['watched'] == true ? 1 : 0);
    });
    line.add(
      cuts.where((x) => x['id'] == selected?['id']).firstOrNull ?? cuts.first,
    );
  }
  if (_showType(g) && g['order'] != 'manual') {
    final specials =
        selected != null && g['slots'][selected['id']]?['season'] == 0;
    final part = line
        .where((x) => (g['slots'][x['id']]?['season'] == 0) == specials)
        .toList();
    if (part.isNotEmpty) {
      return part;
    }
  }
  return line;
}

extension _CinemaOrganize on _CinemaState {
  Future<void> cinemaPreferences({VideoPlayerController? preview}) async {
    final rev = generation, version = layoutVersion;
    final result = await fields(
      'Cinema preferences',
      Json.of(cinemaOptions),
      (f, rebuild) => [
        _toggle(f, 'original', 'Show original library organization', rebuild),
        Text(
          'Switch views without changing files or watch history.',
          style: muted,
        ),
        if (!private) ...[
          _toggle(f, 'auto', 'Find subtitles on the server', rebuild),
          if (f['auto'] == true) ...[
            Text(
              'Lookups use the title, episode, file size and fingerprint. Personal videos are excluded.',
              style: muted,
            ),
            gap(),
            pick(f, 'primary', 'Preferred language', _captionLanguages, (v) {
              if (v == f['secondary']) {
                f['secondary'] = '';
              }
              rebuild();
            }),
            pick(
              f,
              'secondary',
              'Also fetch',
              {
                '': 'None',
                for (final e in _captionLanguages.entries)
                  if (e.key != f['primary']) e.key: e.value,
              },
              (_) => rebuild(),
              optional: true,
            ),
            _toggle(f, 'embedded', 'Prefer embedded subtitles', rebuild),
            _toggle(f, 'hearing', 'Prefer closed captions', rebuild),
            _toggle(
              f,
              'retry',
              'Retry missing languages automatically',
              rebuild,
            ),
          ],
        ],
        _toggle(f, 'offline', 'Include subtitles offline', rebuild),
        ExpansionTile(
          initiallyExpanded: preview != null,
          title: const Text('Subtitle appearance'),
          children: [
            Container(
              height: 115,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(12),
                gradient: const LinearGradient(
                  colors: [Color(0xff865141), Color(0xff273347)],
                ),
              ),
              alignment: Alignment.bottomCenter,
              child: Stack(
                fit: StackFit.expand,
                children: [
                  if (preview != null && preview.value.isInitialized)
                    Center(
                      child: AspectRatio(
                        aspectRatio: preview.value.aspectRatio,
                        child: VideoPlayer(preview),
                      ),
                    ),
                  Align(
                    alignment: Alignment.bottomCenter,
                    child: _captionLabel('A new chapter begins.', f, 115),
                  ),
                ],
              ),
            ),
            pick(
              f,
              'typeface',
              'Typeface',
              const {
                'sans': 'Sans serif',
                'serif': 'Serif',
                'mono': 'Monospace',
              },
              (_) => rebuild(),
              optional: true,
            ),
            pick(
              f,
              'ink',
              'Text color',
              const {'white': 'White', 'yellow': 'Yellow', 'mint': 'Mint'},
              (_) => rebuild(),
              optional: true,
            ),
            pick(
              f,
              'backing',
              'Background color',
              const {'black': 'Black', 'navy': 'Navy', 'brown': 'Brown'},
              (_) => rebuild(),
              optional: true,
            ),
            for (final item in [
              ('font', 'Text size', 60, 200),
              ('opacity', 'Background', 0, 100),
              ('bottom', 'Height', 0, 40),
            ]) ...[
              Text('${item.$2} · ${f[item.$1]}%'),
              Slider(
                value: number(f[item.$1]),
                min: item.$3.toDouble(),
                max: item.$4.toDouble(),
                onChanged: (v) {
                  f[item.$1] = v.round();
                  rebuild();
                },
              ),
            ],
          ],
        ),
      ],
    );
    if (result == null || !valid(rev)) {
      return;
    }
    try {
      if (api.offlineStart) {
        throw const ApiFailure('Offline', 0, true);
      }
      await call('layout', {
        'version': version,
        'operation': 'options',
        'options': result,
      });
      if (valid(rev)) {
        captionEdits.remove('style');
        await persistCaptions();
        if (valid(rev)) {
          await reload();
        }
      }
    } on ApiFailure catch (e) {
      if (!e.network || !valid(rev) || !canQueueCaptions) {
        rethrow;
      }
      final old = captionEdits['style'] as Json?;
      final base =
          old?['base'] ?? {for (final k in _captionStyles) k: cinemaOptions[k]};
      final patch = <String, dynamic>{
        for (final k in _captionStyles)
          if (result[k] != base[k]) k: result[k],
      };
      if (patch.isEmpty) {
        captionEdits.remove('style');
      } else {
        captionEdits['style'] = {'base': base, 'patch': patch};
      }
      redraw(() {
        for (final k in _captionStyles) {
          cinemaOptions[k] = result[k];
        }
      });
      await persistCaptions();
      if (mounted && valid(rev)) {
        notice(
          context,
          'Subtitle appearance and language saved locally. Reconnect to change server lookup settings.',
        );
      }
    }
  }

  Future<void> editSlot(Json slot, Json form, VoidCallback rebuild) async {
    final serial = _showType(form);
    final result = await fields(
      serial ? 'Episode order' : 'Installment',
      Json.of(slot),
      (f, _) => [
        for (final key
            in serial
                ? ['season', 'episode', 'through']
                : ['part', 'chronology'])
          input(
            f,
            key,
            {
              'season': 'Season · 0 for specials',
              'episode': 'First episode',
              'through': 'Last episode · Leave blank for one',
              'part': 'Installment',
              'chronology': 'Story order',
            }[key]!,
            keyboard: TextInputType.number,
            optional: key == 'through',
            check: (v) {
              if (key == 'through') {
                if (v.trim().isEmpty) {
                  return null;
                }
                final first = number(f['episode']).round();
                final end = int.tryParse(v);
                if (end == null ||
                    end < first ||
                    end > first + 30 ||
                    end > 99999) {
                  return 'Enter the last episode in this file (up to 31 episodes).';
                }
                return null;
              }
              final n = int.tryParse(v);
              return n == null ||
                      n < (key == 'season' ? 0 : 1) ||
                      n > (key == 'season' ? 9999 : 99999)
                  ? 'Check this number'
                  : null;
            },
          ),
        if (!serial)
          Text(
            'Use the same installment number for alternate cuts.',
            style: muted,
          ),
      ],
    );
    if (result == null || !mounted) {
      return;
    }
    for (final key in ['season', 'episode', 'part', 'chronology']) {
      slot[key] = number(result[key]).round();
    }
    if (serial && number(result['through']) > number(slot['episode'])) {
      slot['through'] = number(result['through']).round();
    } else {
      slot.remove('through');
    }
    slot.remove('estimate');
    rebuild();
  }

  List<Widget> groupControls(
    Json f,
    Json group,
    Json slots,
    List<Json> items,
    VoidCallback rebuild,
  ) {
    final serial = _showType(f);
    final seasons =
        items.map((m) => slots[m['id']]['season'] as int).toSet().toList()
          ..sort();
    return [
      pick(f, 'type', 'Collection type', options(_screenTypes), (v) {
        f['order'] = _filmType(f) ? 'release' : 'episodes';
        f['seasonArt'] = '';
        f.remove('coverPhoto');
        for (final (i, m) in items.indexed) {
          final s = slots[m['id']];
          if (v == 'Movie') {
            s['part'] = 1;
          }
          if (v == 'Movie franchise') {
            s['part'] = i + 1;
            s['chronology'] = i + 1;
          }
          if (_showType(f) && s['episode'] == 0) {
            s['episode'] = i + 1;
            s['season'] = 1;
          }
        }
        rebuild();
      }),
      pick(f, 'order', 'Play order', {
        if (_filmType(f)) ...{
          'release': 'Release date',
          'chronological': 'Story order',
        } else
          'episodes': serial ? 'Season and episode' : 'Title',
        'manual': 'Custom',
      }, (_) => rebuild()),
      if (serial)
        pick(
          f,
          'seasonArt',
          'Artwork for',
          {
            '': 'Whole series',
            for (final n in seasons) '$n': n == 0 ? 'Specials' : 'Season $n',
          },
          (_) {
            f.remove('coverPhoto');
            rebuild();
          },
          optional: true,
        ),
      ExpansionTile(
        initiallyExpanded: group['id'] == '',
        title: const Text('Add from my library'),
        children: [
          for (final x in movies)
            if (x['owned'] == true &&
                !(group['items'] as List).contains(x['id']))
              CheckboxListTile(
                title: Text(_title(x)),
                value: items.contains(x),
                onChanged: (on) {
                  if (on == true) {
                    items.add(x);
                    slots[x['id']] = {
                      'season': x['metadata']['season'] ?? 1,
                      'episode': x['metadata']['episode'] ?? items.length,
                      'part': f['type'] == 'Movie' ? 1 : items.length,
                      'chronology': items.length,
                    };
                  } else {
                    items.remove(x);
                    slots.remove(x['id']);
                  }
                  rebuild();
                },
              ),
        ],
      ),
      gap(),
    ];
  }
}

Widget _captionLabel(String text, Json opts, double height) => Padding(
  padding: EdgeInsets.only(
    bottom: math.max(0.0, height * number(opts['bottom'] ?? 8) / 100 - 14),
  ),
  child: Center(
    heightFactor: 1,
    child: Text(
      text,
      textAlign: TextAlign.center,
      style: TextStyle(
        color: switch (opts['ink']) {
          'yellow' => Colors.yellow,
          'mint' => const Color(0xffb8ffe1),
          _ => Colors.white,
        },
        fontFamily: switch (opts['typeface']) {
          'mono' => 'monospace',
          'serif' => 'serif',
          _ => null,
        },
        fontSize: 18 * number(opts['font'] ?? 100) / 100,
        backgroundColor: (switch (opts['backing']) {
          'navy' => const Color(0xff061930),
          'brown' => const Color(0xff39261e),
          _ => Colors.black,
        }).withValues(alpha: number(opts['opacity'] ?? 60) / 100),
      ),
    ),
  ),
);
