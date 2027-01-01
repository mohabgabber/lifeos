part of 'music.dart';

const _tints = [
  Color(0xff7850c6),
  Color(0xff078781),
  Color(0xffc14c48),
  Color(0xff3671c7),
  Color(0xffc64086),
  Color(0xff468960),
  Color(0xff773edd),
  Color(0xffcc6456),
];
int _palette(Json? item) {
  int n = 0;
  for (final c in ((item?['id'] ?? '') as String).codeUnits) {
    n = (n * 31 + c) & 255;
  }
  return n % _tints.length;
}

Color _glow(Json? item) => _tints[_palette(item)];
Widget _artwork(int i, double size) => SvgPicture.asset(
  'assets/music/$i.svg',
  width: size,
  height: size,
  fit: BoxFit.cover,
  excludeFromSemantics: true,
);
const _libraryPages = {
  'Songs': Icons.music_note_outlined,
  'Albums': Icons.album_outlined,
  'Artists': Icons.person_outline,
  'Favorites': Icons.favorite_border,
  'Playlists': Icons.playlist_play,
  'Podcasts': Icons.podcasts,
  'Radio': Icons.radio_rounded,
  'Offline': Icons.offline_pin_outlined,
  'History': Icons.history,
};
const _tabs = {
  'Listen': Icons.graphic_eq_rounded,
  'Search': Icons.search_rounded,
  'Playlists': Icons.playlist_play_rounded,
  'Podcasts': Icons.podcasts,
  'Radio': Icons.radio_rounded,
};

// Sample a decoded thumbnail only when the existing cover view has bytes.
// The isolate sees 16x16 pixels and no titles, grants or source paths.
Future<int?> _deriveArtTone(Uint8List pixels) => Isolate.run(() {
  double red = 0, green = 0, blue = 0, weight = 0;
  for (int i = 0; i + 3 < pixels.length; i += 4) {
    final r = pixels[i], g = pixels[i + 1], b = pixels[i + 2];
    if (pixels[i + 3] < 200) {
      continue;
    }
    final top = math.max(math.max(r, g), b),
        bottom = math.min(math.min(r, g), b);
    if (top < 32 || bottom > 229) {
      continue;
    }
    final w = .12 + (top - bottom) / 255;
    red += r * w;
    green += g * w;
    blue += b * w;
    weight += w;
  }
  if (weight == 0) {
    return null;
  }
  return 0xff000000 |
      ((red / weight).round() << 16) |
      ((green / weight).round() << 8) |
      (blue / weight).round();
});

extension _DiscoverMusic on _MusicState {
  Color playerTone(Json? t) => artworkTones[artRevisions[t?['id']]] ?? _glow(t);
  void sampleTone(String id, String key, Uint8List bytes) {
    if (!active || bytes.isEmpty || key.isEmpty || current?['id'] != id) {
      return;
    }
    if (artRevisions.length > 96) {
      artRevisions.remove(artRevisions.keys.first);
    }
    artRevisions[id] = key;
    if (artworkTones.containsKey(key) || !sampleArt.add(key)) {
      return;
    }
    final stamp = generation;
    unawaited(() async {
      Color? tone;
      try {
        final codec = await paint.instantiateImageCodec(
          bytes,
          targetHeight: 16,
          targetWidth: 16,
        );
        try {
          final frame = await codec.getNextFrame();
          try {
            final raw = await frame.image.toByteData(
              format: paint.ImageByteFormat.rawRgba,
            );
            if (raw != null) {
              final value = await _deriveArtTone(raw.buffer.asUint8List());
              if (value != null) {
                final hsl = HSLColor.fromColor(Color(value));
                tone = hsl
                    .withLightness(hsl.lightness.clamp(.28, .44))
                    .withSaturation(hsl.saturation.clamp(.16, .68))
                    .toColor();
              }
            }
          } finally {
            frame.image.dispose();
          }
        } finally {
          codec.dispose();
        }
      } catch (_) {
        /* Keep fallback for an unsupported image. */
      }
      if (!active || generation != stamp) {
        return;
      }
      sampleArt.remove(key);
      if (artworkTones.length >= 48) {
        artworkTones.remove(artworkTones.keys.first);
      }
      artworkTones[key] = tone ?? _glow(current);
      if (current?['id'] == id && artRevisions[id] == key) {
        redraw();
      }
    }());
  }

  Json? get feature {
    if (current != null) {
      return current;
    }
    Json? latest;
    for (final t in tracks) {
      if (t['kind'] == 'track' &&
          (latest == null ||
              (t['created'] as String).compareTo(latest['created']) > 0)) {
        latest = t;
      }
    }
    return latest ?? tracks.firstOrNull;
  }

  Color get base => Theme.of(context).brightness == Brightness.light
      ? const Color(0xfffaf8fc)
      : const Color(0xff0c0c11);
  Color get glow => Color.lerp(
    base,
    playerTone(feature),
    Theme.of(context).brightness == Brightness.light ? .05 : .17,
  )!;
  Widget sleeve(Json? t, double width) {
    final side = width * .82;
    return SizedBox(
      width: width,
      height: side,
      child: Stack(
        alignment: AlignmentDirectional.centerStart,
        children: [
          Align(
            alignment: AlignmentDirectional.centerEnd,
            child: Container(
              width: side * .96,
              height: side * .96,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                border: Border.all(color: Colors.white30, width: .6),
                gradient: const SweepGradient(
                  colors: [
                    Color(0xff100e18),
                    Color(0xff4d495d),
                    Color(0xff100e18),
                    Color(0xff09090e),
                    Color(0xff373644),
                    Color(0xff0c0b14),
                    Color(0xff100e18),
                  ],
                ),
              ),
              child: Stack(
                alignment: Alignment.center,
                children: [
                  for (var i = 0; i < 14; i++)
                    Container(
                      width: side * (.95 - .04 * i),
                      height: side * (.95 - .04 * i),
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        border: Border.all(color: Colors.white12, width: .5),
                      ),
                    ),
                  Container(
                    width: side * .37,
                    height: side * .37,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      gradient: LinearGradient(
                        colors: [_glow(t), const Color(0xffffc898)],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          DecoratedBox(
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(8),
              boxShadow: const [
                BoxShadow(
                  color: Colors.black38,
                  blurRadius: 18,
                  offset: Offset(3, 8),
                ),
              ],
            ),
            child: t == null
                ? ClipRRect(
                    borderRadius: BorderRadius.circular(8),
                    child: _artwork(0, side),
                  )
                : cover(t, side),
          ),
        ],
      ),
    );
  }

  Widget spotlight(Json? t, List<Json> recent) => LayoutBuilder(
    builder: (_, box) {
      final wide = box.maxWidth >= 640;
      final tight = box.maxWidth < 380;
      final paused = current == null || !playing;
      final idle = MediaQuery.disableAnimationsOf(context);
      final duration = Duration(milliseconds: idle ? 0 : 360);
      final tint = _glow(t);
      final side = math.min(332.0, box.maxWidth * (wide ? .32 : .30));
      final station = t?['kind'] == 'station';
      final label = t == null
          ? 'YOUR LIBRARY'
          : current == null
          ? 'NEW IN YOUR LIBRARY'
          : paused
          ? 'CONTINUE LISTENING'
          : station
          ? 'LIVE RADIO'
          : 'NOW PLAYING';
      final play = t == null
          ? addMusic(labeled: true)
          : FilledButton.icon(
              style: FilledButton.styleFrom(
                padding: EdgeInsets.symmetric(horizontal: wide ? 22 : 14),
                minimumSize: Size(54, wide ? 48 : 42),
                backgroundColor: const Color(0xff97f5c6),
                foregroundColor: const Color(0xff0b241b),
                textStyle: labelStyle.copyWith(
                  fontSize: wide ? 16 : 14,
                  fontWeight: FontWeight.w800,
                ),
              ),
              onPressed: loadingAudio
                  ? null
                  : () => run(
                      current == null
                          ? () => playTracks(
                              recent.isEmpty ? [t] : recent.take(200).toList(),
                              0,
                            )
                          : toggle,
                    ),
              icon: Icon(
                paused
                    ? Icons.play_arrow_rounded
                    : station
                    ? Icons.stop_rounded
                    : Icons.pause_rounded,
              ),
              label: Text(
                paused
                    ? "Play"
                    : station
                    ? "Stop"
                    : "Pause",
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            );
      final art = Transform.rotate(
        angle: .068,
        child: AnimatedSwitcher(
          duration: duration,
          switchInCurve: Curves.easeOut,
          child: KeyedSubtree(key: ValueKey(t?['id']), child: sleeve(t, side)),
        ),
      );
      return AnimatedContainer(
        duration: duration,
        clipBehavior: Clip.antiAlias,
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(wide ? 30 : 23),
          border: Border.all(color: Colors.white.withValues(alpha: .09)),
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [
              const Color(0xff151a26),
              Color.lerp(const Color(0xff141828), tint, .46)!,
              tint,
            ],
          ),
          boxShadow: const [
            BoxShadow(
              color: Colors.black12,
              blurRadius: 24,
              offset: Offset(0, 12),
            ),
          ],
        ),
        child: Stack(
          alignment: Alignment.center,
          children: [
            const Positioned.fill(
              child: IgnorePointer(
                child: RepaintBoundary(
                  child: CustomPaint(painter: _SleeveLines()),
                ),
              ),
            ),
            Padding(
              padding: EdgeInsets.symmetric(
                horizontal: wide ? 38 : 17,
                vertical: wide ? 34 : 23,
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            const Icon(
                              Icons.graphic_eq_rounded,
                              color: Color(0xff99f6cb),
                              size: 17,
                            ),
                            gapX(6),
                            Flexible(
                              child: Text(
                                label,
                                style: labelStyle.copyWith(
                                  color: Colors.white,
                                  fontSize: wide ? 12 : 10,
                                  letterSpacing: 1.0,
                                  fontWeight: FontWeight.w700,
                                ),
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                          ],
                        ),
                        gap(wide ? 16 : 8),
                        Text(
                          t == null ? 'Bring your music home' : _title(t),
                          style: headline.copyWith(
                            color: Colors.white,
                            fontSize: (box.maxWidth * .067)
                                .clamp(tight ? 23.0 : 28.0, 62.0)
                                .toDouble(),
                            height: 1.06,
                            letterSpacing: wide ? -1.6 : -.8,
                            fontWeight: FontWeight.w800,
                          ),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                        ),
                        if (t != null || wide) ...[
                          gap(8),
                          Text(
                            t == null
                                ? 'Add an album, a link or a podcast.'
                                : [
                                    _artist(t),
                                    if (!tight && _album(t).isNotEmpty)
                                      _album(t),
                                  ].join(' · '),
                            style: muted.copyWith(
                              color: Colors.white.withValues(alpha: .8),
                              fontSize: wide ? 17 : 14,
                            ),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ],
                        gap(wide ? 23 : 13),
                        Row(
                          children: [
                            Flexible(child: play),
                            if (t != null && box.maxWidth > 285) ...[
                              gapX(wide ? 12 : 3),
                              IconButton.filledTonal(
                                tooltip: pos(t)['favorite'] == true
                                    ? 'Remove favorite'
                                    : 'Favorite',
                                style: IconButton.styleFrom(
                                  backgroundColor: Colors.black26,
                                  foregroundColor: Colors.white,
                                ),
                                onPressed: () => run(
                                  () => update(t, 'favorite', {
                                    'favorite': pos(t)['favorite'] != true,
                                  }),
                                ),
                                icon: Icon(
                                  pos(t)['favorite'] == true
                                      ? Icons.favorite
                                      : Icons.favorite_border,
                                  size: 21,
                                  color: pos(t)['favorite'] == true
                                      ? const Color(0xffffa5bd)
                                      : null,
                                ),
                              ),
                            ],
                            if (wide && t != null) ...[
                              gapX(6),
                              IconButton.filledTonal(
                                tooltip: 'Recording details',
                                onPressed: () => details(t),
                                style: IconButton.styleFrom(
                                  backgroundColor: Colors.black26,
                                  foregroundColor: Colors.white,
                                ),
                                icon: const Icon(Icons.more_horiz),
                              ),
                            ],
                          ],
                        ),
                      ],
                    ),
                  ),
                  gapX(wide ? 24 : 12),
                  if (t == null)
                    art
                  else
                    Tooltip(
                      message: current == null ? 'Play' : 'Open player',
                      child: InkWell(
                        onTap: current == null
                            ? () => run(
                                () => playTracks(
                                  recent.isEmpty
                                      ? [t]
                                      : recent.take(200).toList(),
                                  0,
                                ),
                              )
                            : nowPlaying,
                        child: art,
                      ),
                    ),
                ],
              ),
            ),
          ],
        ),
      );
    },
  );

  Widget shortcuts() => LayoutBuilder(
    builder: (_, constraints) {
      final chips = <Widget>[
        for (final (name, color) in const [
          ('Songs', Color(0xff9edefe)),
          ('Offline', Color(0xff99edbd)),
          ('Favorites', Color(0xffffa1bb)),
          ('Playlists', Color(0xff99edbd)),
          ('Albums', Color(0xffdbb9ff)),
          ('Artists', Color(0xffffcf96)),
          ('Podcasts', Color(0xff91e0ff)),
          ('Radio', Color(0xff99edbd)),
        ])
          if (name != 'Offline' || saved.isNotEmpty)
            Material(
              color: fg.withValues(alpha: .055),
              shape: StadiumBorder(
                side: BorderSide(color: fg.withValues(alpha: .08)),
              ),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                onTap: () => pickPage(name),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 15,
                    vertical: 12,
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        name == 'Favorites'
                            ? Icons.favorite
                            : _libraryPages[name],
                        size: 17,
                        color: Theme.of(context).brightness == Brightness.dark
                            ? color
                            : Color.lerp(color, Colors.black, .48),
                      ),
                      gapX(8),
                      Text(
                        name,
                        style: labelStyle.copyWith(
                          fontSize: 14,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
      ];
      if (windowsClient) {
        return Wrap(spacing: 8, runSpacing: 8, children: chips);
      }
      return SingleChildScrollView(
        key: const PageStorageKey('music-picks'),
        primary: false,
        scrollDirection: Axis.horizontal,
        child: Row(
          children: [
            for (final item in chips) ...[item, gapX(8)],
          ],
        ),
      );
    },
  );
  Widget shelf(String name, List<Json> list, {String? destination}) {
    return _RecordShelf(
      key: ValueKey(name),
      label: name,
      count: list.length,
      seeAll: destination == null ? null : () => pickPage(destination),
      item: (i, side) {
        final song = list[i], selected = song['id'] == current?['id'];
        final on = selected && playing;
        final button = Icon(
          on ? Icons.pause_rounded : Icons.play_arrow_rounded,
          size: 22,
          color: selected ? const Color(0xff0b2117) : Colors.white,
        );
        return SizedBox(
          width: side,
          child: InkWell(
            borderRadius: BorderRadius.circular(16),
            onTap: () => run(selected ? toggle : () => playTracks(list, i)),
            onLongPress: () => details(song),
            onSecondaryTap: () => details(song),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Stack(
                  children: [
                    ClipRRect(
                      borderRadius: BorderRadius.circular(16),
                      child: cover(song, side),
                    ),
                    Positioned(
                      top: 10,
                      left: 10,
                      child: AnimatedContainer(
                        duration: Duration(
                          milliseconds: MediaQuery.disableAnimationsOf(context)
                              ? 0
                              : 220,
                        ),
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          color: selected
                              ? mint
                              : Colors.black.withValues(alpha: .62),
                          border: Border.all(color: Colors.white24),
                        ),
                        padding: const EdgeInsets.all(5),
                        child: button,
                      ),
                    ),
                  ],
                ),
                gap(9),
                Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            _title(song),
                            style: labelStyle.copyWith(
                              color: selected ? mint : fg,
                              fontWeight: FontWeight.w700,
                            ),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          gap(2),
                          Text(
                            _artist(song),
                            style: muted,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: 'Recording details',
                      padding: EdgeInsets.zero,
                      constraints: const BoxConstraints(
                        minWidth: 32,
                        minHeight: 42,
                      ),
                      style: IconButton.styleFrom(
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      onPressed: () => details(song),
                      icon: Icon(Icons.more_horiz, color: dim, size: 20),
                    ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  Widget railTitle(String label, String destination) => Row(
    children: [
      Expanded(
        child: Text(
          label,
          style: heading.copyWith(
            fontSize: 22,
            letterSpacing: -.65,
            fontWeight: FontWeight.w800,
          ),
        ),
      ),
      TextButton(
        onPressed: () => pickPage(destination),
        child: Text('See all', style: muted),
      ),
    ],
  );
}

class _SleeveLines extends CustomPainter {
  const _SleeveLines();
  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width * .815, size.height * .5);
    final shine = Paint()
      ..shader =
          const RadialGradient(colors: [Color(0x55ffdd88), Color(0x00ffdd88)])
              .createShader(
                Rect.fromCircle(
                  center: Offset(size.width * .9, 0),
                  radius: size.width * .42,
                ),
              );
    canvas.drawRect(Offset.zero & size, shine);
    final pen = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = .9;
    final max = size.width * .53;
    for (double i = 15; i < max; i += size.width < 500 ? 10 : 18) {
      pen.color = Colors.white.withValues(alpha: .15 * (1 - i / max));
      canvas.drawCircle(center, i, pen);
    }
  }

  @override
  bool shouldRepaint(_SleeveLines old) => false;
}

class _RecordShelf extends StatefulWidget {
  const _RecordShelf({
    super.key,
    required this.label,
    required this.count,
    required this.item,
    this.seeAll,
  });
  final String label;
  final int count;
  final Widget Function(int, double) item;
  final VoidCallback? seeAll;
  @override
  State<_RecordShelf> createState() => _RecordShelfState();
}

class _RecordShelfState extends State<_RecordShelf> {
  final scroll = ScrollController();
  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  void move(int direction) {
    if (!scroll.hasClients) {
      return;
    }
    final pos = scroll.position;
    final to = (pos.pixels + pos.viewportDimension * .85 * direction)
        .clamp(0.0, pos.maxScrollExtent)
        .toDouble();
    if (MediaQuery.disableAnimationsOf(context)) {
      scroll.jumpTo(to);
      return;
    }
    unawaited(
      scroll.animateTo(
        to,
        duration: const Duration(milliseconds: 320),
        curve: Curves.easeOutCubic,
      ),
    );
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (_, box) {
      const spacing = 16.0;
      final side = box.maxWidth < 600
          ? (box.maxWidth * .42).clamp(132.0, 180.0).toDouble()
          : (box.maxWidth + spacing) /
                    ((box.maxWidth + spacing) / 194).round() -
                spacing;
      final total = widget.count * (side + spacing) - spacing;
      return Column(
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  widget.label,
                  style: heading.copyWith(
                    fontSize: windowsClient ? 25 : 21,
                    letterSpacing: -.65,
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
              if (widget.seeAll != null)
                TextButton(
                  onPressed: widget.seeAll,
                  child: Text('See all', style: muted),
                ),
              if (windowsClient &&
                  total > box.maxWidth &&
                  box.maxWidth > 440) ...[
                IconButton(
                  tooltip: 'Scroll left',
                  icon: const Icon(Icons.chevron_left),
                  onPressed: () => move(-1),
                ),
                IconButton(
                  tooltip: 'Scroll right',
                  icon: const Icon(Icons.chevron_right),
                  onPressed: () => move(1),
                ),
              ],
            ],
          ),
          gap(10),
          SizedBox(
            height: side + 29 + MediaQuery.textScalerOf(context).scale(52),
            child: ListView.separated(
              key: PageStorageKey(('music-shelf', widget.label)),
              primary: false,
              scrollDirection: Axis.horizontal,
              controller: scroll,
              itemCount: widget.count,
              itemBuilder: (_, i) => widget.item(i, side),
              separatorBuilder: (_, _) => gapX(spacing),
            ),
          ),
        ],
      );
    },
  );
}
