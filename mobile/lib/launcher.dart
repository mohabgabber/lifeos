part of 'main.dart';

Widget appDock(VoidCallback open, [Widget? navigation]) =>
    _Dock(open, navigation);

class _Dock extends StatelessWidget {
  const _Dock(this.open, this.navigation);
  final VoidCallback open;
  final Widget? navigation;
  @override
  Widget build(BuildContext context) {
    final navigation = this.navigation;
    final scheme = Theme.of(context).colorScheme;
    final header = _header(context);
    if (header?.inQuietView == true) {
      return const SizedBox.shrink();
    }
    final accent = scheme.primary;
    final background = scheme.surface;
    final showPicker =
        context.findAncestorWidgetOfExactType<_DesktopShell>() == null;
    Widget destinations = navigation ?? const SizedBox.shrink();
    if (navigation is NavigationBar) {
      destinations = SwipeTabs(
        selected: navigation.selectedIndex,
        length: navigation.destinations.length,
        select: navigation.onDestinationSelected,
        child: windowsClient
            ? navigation
            : NavigationBarTheme(
                data: NavigationBarThemeData(
                  iconTheme: WidgetStateProperty.resolveWith((states) {
                    final selected = states.contains(WidgetState.selected);
                    return IconThemeData(
                      size: 23,
                      color: selected ? accent : scheme.onSurfaceVariant,
                    );
                  }),
                ),
                child: NavigationBar(
                  height: 60,
                  elevation: 0,
                  backgroundColor: Colors.transparent,
                  surfaceTintColor: Colors.transparent,
                  indicatorColor: accent.withValues(alpha: .16),
                  indicatorShape: const StadiumBorder(),
                  animationDuration:
                      LifeSurfaces.motion(context) == Duration.zero
                      ? Duration.zero
                      : _prefMotion(190),
                  labelBehavior: NavigationDestinationLabelBehavior.alwaysHide,
                  selectedIndex: navigation.selectedIndex,
                  onDestinationSelected: navigation.onDestinationSelected,
                  destinations: navigation.destinations,
                ),
              ),
      );
    }
    return Material(
      color: background,
      child: DecoratedBox(
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [
              accent.withValues(alpha: .055),
              accent.withValues(alpha: 0),
            ],
          ),
          border: Border(
            top: BorderSide(
              color: scheme.outlineVariant.withValues(alpha: .32),
              width: .7,
            ),
          ),
        ),
        child: SafeArea(
          top: false,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (!windowsClient &&
                  header != null &&
                  header.permitted &&
                  header.widget.route != 'launcher')
                _SessionDock(
                  api: header.api,
                  route: header.widget.route,
                  keyboard: header.keyboard,
                ),
              if (!windowsClient || navigation != null)
                Row(
                  textDirection: ui.TextDirection.ltr,
                  children: [
                    Expanded(child: destinations),
                    if (showPicker)
                      SizedBox(
                        width: MediaQuery.sizeOf(context).width < 365 ? 50 : 60,
                        height: 60,
                        child: IconButton(
                          tooltip: _t('App library'),
                          onPressed: open,
                          color: scheme.onSurfaceVariant,
                          icon: const Icon(Icons.grid_view_rounded, size: 23),
                        ),
                      ),
                  ],
                ),
            ],
          ),
        ),
      ),
    );
  }
}

const _appInfo = appArtwork;
Color _appColor(String id) => Color(_appInfo[id]!.$1);
Widget appIcon(String id, {double size = 32}) => _GlassAppIcon(id, size);

// Share the tile's pointer and keyboard state with its artwork. These
// listeners never join the gesture arena, so tapping a star, dragging or
// scrolling still belongs to the original controls.
class _IconSurface extends StatefulWidget {
  const _IconSurface({super.key, required this.child, this.selected = false});
  final Widget child;
  final bool selected;
  @override
  State<_IconSurface> createState() => _IconSurfaceState();
}

class _IconSurfaceState extends State<_IconSurface> {
  bool hover = false, focus = false;
  int? finger;
  void clear(int pointer) {
    if (finger == pointer) {
      setState(() => finger = null);
    }
  }

  @override
  Widget build(BuildContext context) => Focus(
    canRequestFocus: false,
    skipTraversal: true,
    includeSemantics: false,
    onFocusChange: (value) => setState(() => focus = value),
    child: MouseRegion(
      opaque: false,
      onEnter: (_) => setState(() => hover = true),
      onExit: (_) => setState(() {
        hover = false;
        finger = null;
      }),
      child: Listener(
        behavior: HitTestBehavior.translucent,
        onPointerDown: (e) {
          if (finger == null && e.buttons == 1) {
            setState(() => finger = e.pointer);
          }
        },
        onPointerUp: (e) => clear(e.pointer),
        onPointerCancel: (e) => clear(e.pointer),
        child: _IconState(
          focused: hover || focus,
          down: finger != null,
          selected: widget.selected,
          child: widget.child,
        ),
      ),
    ),
  );
}

class _IconState extends InheritedWidget {
  const _IconState({
    required this.focused,
    required this.down,
    required this.selected,
    required super.child,
  });
  final bool focused, down, selected;
  @override
  bool updateShouldNotify(_IconState previous) =>
      focused != previous.focused ||
      down != previous.down ||
      selected != previous.selected;
}

class _GlassAppIcon extends StatelessWidget {
  const _GlassAppIcon(this.id, this.size);
  final String id;
  final double size;
  @override
  Widget build(BuildContext context) {
    final state = context.dependOnInheritedWidgetOfExactType<_IconState>();
    final active = state?.focused == true;
    final selected = state?.selected == true;
    final down = state?.down == true;
    final color = _appInfo.containsKey(id) ? _appColor(id) : mint;
    final api = context.findAncestorStateOfType<_SessionState>()?.api;
    final motion =
        LifeSurfaces.motion(context) != Duration.zero &&
        !_quietMotion &&
        api?.preferences.value['staticIcons'] != true;
    final duration = !motion
        ? Duration.zero
        : Duration(milliseconds: down ? 85 : 220);
    final bundled = Image.asset(
      'assets/icons/$id.png',
      width: size,
      height: size,
      filterQuality: FilterQuality.high,
      excludeFromSemantics: true,
    );
    final raw = api == null
        ? bundled
        : ValueListenableBuilder(
            valueListenable: ContentPacks.of(api).icons,
            child: bundled,
            builder: (context, icons, fallback) {
              final bytes = icons[id];
              if (bytes == null) {
                return fallback!;
              }
              return Image.memory(
                bytes,
                width: size,
                height: size,
                filterQuality: FilterQuality.high,
                excludeFromSemantics: true,
                errorBuilder: (_, _, _) => fallback!,
              );
            },
          );
    final art = api == null || !motion || size < 24
        ? raw
        : _PulseIcon(api, id, size, raw);
    if (state == null && size < 40) {
      return art;
    }

    final brightness = down
        ? .50
        : active
        ? .39
        : selected
        ? .30
        : .10;
    final lift = active && !down && motion ? -size * .035 : 0.0;
    final scale = !motion
        ? 1.0
        : down
        ? .92
        : active
        ? 1.065
        : 1.0;
    return RepaintBoundary(
      child: AnimatedContainer(
        width: size,
        height: size,
        transformAlignment: Alignment.center,
        transform: Matrix4.translationValues(0, lift, 0)
          ..scaleByDouble(scale, scale, 1, 1),
        duration: duration,
        curve: Curves.easeOutCubic,
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(size * .265),
          boxShadow: [
            BoxShadow(
              color: color.withValues(alpha: brightness),
              offset: Offset(0, size * .075),
              blurRadius: size * (active ? .34 : .25),
              spreadRadius: -size * .04,
            ),
          ],
        ),
        child: !motion || (!active && !selected)
            ? art
            : TweenAnimationBuilder<double>(
                key: ValueKey((id, active)),
                tween: Tween(begin: 0.0, end: 1.0),
                duration: Duration(milliseconds: active ? 540 : 820),
                curve: Curves.easeInOutCubic,
                child: art,
                builder: (_, value, child) => CustomPaint(
                  foregroundPainter: _GlassReflection(
                    value,
                    active || selected,
                  ),
                  child: child,
                ),
              ),
      ),
    );
  }
}

class _GlassReflection extends CustomPainter {
  const _GlassReflection(this.phase, this.bright);
  final double phase;
  final bool bright;

  @override
  void paint(Canvas canvas, Size size) {
    if (phase <= 0 || phase >= 1 || size.isEmpty) {
      return;
    }
    final side = size.shortestSide;
    final tile = (Offset.zero & size).deflate(side * .025);
    final center = side * (phase * 2 - .5);
    final band = Rect.fromCenter(
      center: Offset(center, side * .5),
      width: side * .64,
      height: side,
    );
    final highlight = LinearGradient(
      begin: const Alignment(-1, -.22),
      end: const Alignment(1, .22),
      colors: [
        const Color(0x00ffffff),
        Colors.white.withValues(alpha: bright ? .24 : .115),
        const Color(0x00ffffff),
      ],
      stops: const [0, .53, 1],
    );
    canvas.drawRRect(
      RRect.fromRectAndRadius(tile, Radius.circular(side * .235)),
      Paint()..shader = highlight.createShader(band),
    );
  }

  @override
  bool shouldRepaint(_GlassReflection oldDelegate) =>
      phase != oldDelegate.phase || bright != oldDelegate.bright;
}

String _appCaption(String id) => _arabic ? _appInfo[id]!.$3 : _appInfo[id]!.$2;
bool _appMatch(String id, String q) {
  if (id == 'careers' &&
      'markets forecasts quant lab corporate development'.contains(
        q.trim().toLowerCase(),
      )) {
    return true;
  }
  final info = _appInfo[id]!;
  return '$id ${_t(_appLabels[id]!)} ${info.$2} ${info.$3}'
      .toLowerCase()
      .contains(q.trim().toLowerCase());
}

List<String> _visibleApps(Json prefs, String q, bool pinned) {
  final starred = prefs['favorites'] as List? ?? [];
  return _apps(prefs)
      .where(
        (id) =>
            _appInfo.containsKey(id) &&
            starred.contains(id) == pinned &&
            _appMatch(id, q),
      )
      .toList();
}

String? _searchChoice(Json prefs, String raw) {
  final query = raw.trim().toLowerCase();
  if (query.isEmpty) {
    return null;
  }
  final result = [
    ..._visibleApps(prefs, query, true),
    ..._visibleApps(prefs, query, false),
  ];
  // Shield is the only launcher tile. Exact searches can still open the
  // protected Mesh mode directly, including its separate PIN challenge.
  if (query == 'mesh' && result.contains('shield')) {
    return 'mesh';
  }
  if ((query == 'markets' || query == 'forecasts') &&
      result.contains('careers')) {
    return query;
  }
  if (result.length == 1) {
    return result.first;
  }
  return result
      .where(
        (id) => [
          id,
          _appLabels[id]!,
          _t(_appLabels[id]!),
        ].any((label) => label.toLowerCase() == query),
      )
      .firstOrNull;
}

class _AppStar extends StatelessWidget {
  const _AppStar(this.api, this.id);
  final LedgerApi api;
  final String id;
  @override
  Widget build(BuildContext context) {
    final picked = (api.preferences.value['favorites'] as List? ?? []).contains(
      id,
    );
    final label = _appLabels[id]!;
    return IconButton(
      tooltip: '${_t(picked ? 'Unfavorite' : 'Favorite')} ${_t(label)}',
      isSelected: picked,
      icon: const Icon(Icons.star_outline),
      selectedIcon: Icon(Icons.star, color: amber),
      onPressed: api.favoriteBusy
          ? null
          : () async {
              if (api.favoriteBusy) {
                return;
              }
              final revision = api.accessRevision;
              api.favoriteBusy = true;
              try {
                final saved = await api.post('v1/preferences/favorite', {
                  'app': id,
                  'favorite': !picked,
                });
                if (revision != api.accessRevision || api.token.isEmpty) {
                  return;
                }
                if (saved['favorites'] is! List) {
                  throw const ApiFailure(
                    'Update the server to save favorites.',
                  );
                }
                api.preferences.value = saved;
              } catch (e) {
                if (context.mounted && revision == api.accessRevision) {
                  notice(context, reason(e));
                }
              } finally {
                api.favoriteBusy = false;
              }
            },
    );
  }
}

class _Launcher extends StatefulWidget {
  const _Launcher({
    super.key,
    required this.api,
    required this.open,
    required this.refresh,
    required this.logout,
    required this.error,
  });
  final LedgerApi api;
  final void Function(String) open;
  final Future<void> Function() refresh, logout;
  final String error;
  @override
  State<_Launcher> createState() => _LauncherState();
}

class _LauncherState extends State<_Launcher> with WidgetsBindingObserver {
  String query = '';
  final search = TextEditingController();
  late final searchFocus = FocusNode(
    onKeyEvent: (_, e) => _spotlightKeys(libraryKey, e),
  );
  final libraryKey = GlobalKey<_LibraryDeskState>();
  Timer? _resumeRefresh;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    _resumeRefresh?.cancel();
    search.dispose();
    searchFocus.dispose();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _resumeRefresh?.cancel();
    if (state != AppLifecycleState.resumed || !mounted) {
      return;
    }
    if (!windowsClient) {
      unawaited(widget.refresh());
      return;
    }
    _resumeRefresh = Timer(const Duration(milliseconds: 350), () {
      if (mounted) {
        unawaited(widget.refresh());
      }
    });
  }

  Widget appTile(String id, double width) =>
      _IconSurface(key: ValueKey(id), child: _tileContent(id, width));

  Widget _tileContent(String id, double width) {
    final color = _appColor(id);
    if (windowsClient) {
      return _DesktopAppTile(
        key: ValueKey(id),
        id: id,
        width: width,
        api: widget.api,
        open: () => widget.open(id),
      );
    }
    return SizedBox(
      width: width,
      child: Material(
        color: surface,
        borderRadius: BorderRadius.circular(23),
        clipBehavior: Clip.antiAlias,
        child: Ink(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(23),
            border: Border.all(color: color.withValues(alpha: .16)),
            gradient: RadialGradient(
              center: Alignment.topLeft,
              radius: 1.25,
              colors: [
                color.withValues(alpha: .19),
                color.withValues(alpha: 0),
              ],
            ),
          ),
          child: InkWell(
            onTap: () => widget.open(id),
            child: Padding(
              padding: const EdgeInsets.fromLTRB(14, 14, 6, 12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: Align(
                          alignment: AlignmentDirectional.centerStart,
                          child: appIcon(id, size: 60),
                        ),
                      ),
                      _AppStar(widget.api, id),
                    ],
                  ),
                  gap(14),
                  SizedBox(
                    height: MediaQuery.textScalerOf(context).scale(25),
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      alignment: AlignmentDirectional.centerStart,
                      child: Text(_t(_appLabels[id]!), style: heading),
                    ),
                  ),
                  gap(4),
                  SizedBox(
                    height: MediaQuery.textScalerOf(context).scale(40),
                    child: Text(
                      _appCaption(id),
                      style: muted,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      bottom: appUpdate(context),
      title: Text(windowsClient ? 'LifeOS' : _t('Home')),
      actions: [
        if (windowsClient)
          IconButton(
            tooltip: 'Mini apps',
            icon: const Icon(Icons.picture_in_picture_alt_outlined),
            onPressed: () => _companion.showPicker(context),
          ),
        if (widget.api.deviceTimeout >= 0)
          IconButton(
            tooltip: _t('Lock now'),
            icon: const Icon(Icons.lock_outline),
            onPressed: widget.api.manualLock,
          ),

        ...appActions(context),
      ],
    ),
    body: SafeArea(
      child: RefreshIndicator(
        onRefresh: () async {
          if (!windowsClient && query.isEmpty && !searchFocus.hasFocus) {
            searchFocus.requestFocus();
            return;
          }
          await widget.refresh();
        },
        child: ValueListenableBuilder<Json>(
          valueListenable: widget.api.preferences,
          builder: (context, prefs, _) => _HomeScroll(
            padding: EdgeInsets.fromLTRB(
              windowsClient
                  ? math.max(32, (MediaQuery.sizeOf(context).width - 1100) / 2)
                  : 16,
              windowsClient ? 36 : 12,
              windowsClient
                  ? math.max(32, (MediaQuery.sizeOf(context).width - 1100) / 2)
                  : 16,
              46,
            ),
            children: [
              if (query.isEmpty) ...[
                HomeSky(api: widget.api, preferences: prefs),
                gap(windowsClient ? 22 : 16),
              ],
              TextField(
                controller: search,
                focusNode: searchFocus,
                textInputAction: TextInputAction.go,
                onSubmitted: (v) {
                  final id = _searchChoice(prefs, v);
                  if (id != null) {
                    widget.open(id);
                  } else {
                    libraryKey.currentState?.openFirst();
                  }
                },
                decoration: InputDecoration(
                  suffixIcon: query.isEmpty
                      ? null
                      : IconButton(
                          tooltip: MaterialLocalizations.of(context)
                              .clearButtonTooltip,
                          onPressed: () {
                            search.clear();
                            setState(() => query = '');
                          },
                          icon: const Icon(Icons.clear),
                        ),
                  hintText: _t('Search apps and content'),
                  prefixIcon: IconButton(
                    tooltip: 'Search LifeOS',
                    icon: const Icon(Icons.search),
                    onPressed: searchFocus.requestFocus,
                  ),
                ),
                onChanged: (v) => setState(() => query = v),
              ),
              gap(16),
              if (query.isEmpty && prefs.isNotEmpty)
                _DayBrief(
                  widget.api,
                  widget.open,
                  zone:
                      (prefs['weatherCity']?['timezone'] ?? prefs['timeZone'])
                          as String?,
                ),
              if (widget.api.offlineStart)
                ListTile(
                  leading: const Icon(Icons.cloud_off_outlined),
                  title: const Text('Offline'),
                  subtitle: const Text('Open a library to use your downloads.'),
                  trailing: IconButton(
                    tooltip: 'Reconnect',
                    icon: const Icon(Icons.refresh),
                    onPressed: widget.refresh,
                  ),
                )
              else ...[
                if (!windowsClient && query.isEmpty && prefs.isNotEmpty)
                  _PhoneEnvironmentPicker(widget.api, widget.open),
                if (query.isEmpty && prefs.isNotEmpty)
                  _HomeCards(
                    widget.api,
                    widget.open,
                    key: ValueKey(_phonePresetName(widget.api)),
                  ),
                if (query.isEmpty)
                  _OtherScreen(api: widget.api, open: widget.open),
                _LibraryDesk(
                  key: libraryKey,
                  api: widget.api,
                  choose: widget.open,
                  query: query,
                ),
              ],
              if (widget.error != '')
                ListTile(
                  title: Text(widget.error),
                  trailing: IconButton(
                    tooltip: 'Retry',
                    onPressed: widget.refresh,
                    icon: const Icon(Icons.refresh),
                  ),
                ),
              if (prefs.isEmpty && widget.error == '')
                const Center(child: CircularProgressIndicator())
              else if (prefs.isNotEmpty) ...[
                for (final pinned in [true, false])
                  if (_visibleApps(prefs, query, pinned).isNotEmpty) ...[
                    gap(24),
                    Text(
                      _t(
                        pinned
                            ? 'Favorites'
                            : (prefs['favorites'] as List? ?? []).isEmpty
                            ? 'All apps'
                            : 'Other apps',
                      ),
                      style: labelStyle,
                    ),
                    gap(12),
                    LayoutBuilder(
                      builder: (context, box) {
                        final space = windowsClient ? 18.0 : 12.0;
                        final n = math.max(
                          1,
                          math.min(
                            windowsClient ? 5 : 4,
                            ((box.maxWidth + space) /
                                    (windowsClient
                                        ? MediaQuery.textScalerOf(context)
                                              .scale(207)
                                        : MediaQuery.textScalerOf(context)
                                                  .scale(16) >
                                              19
                                        ? 200
                                        : 148))
                                .floor(),
                          ),
                        );
                        return Wrap(
                          spacing: space,
                          runSpacing: space,
                          children: [
                            for (final id in _visibleApps(prefs, query, pinned))
                              appTile(id, (box.maxWidth - space * (n - 1)) / n),
                          ],
                        );
                      },
                    ),
                  ],
                if (!_appInfo.keys.any((id) => _appMatch(id, query)))
                  empty(_t('No matching apps.')),
              ],
            ],
          ),
        ),
      ),
    ),
  );
}

// Home has a small, fixed set of independently refreshed sections. Keep
// their state alive even when they are far outside the paint cache.
class _HomeScroll extends StatelessWidget {
  const _HomeScroll({required this.children, required this.padding});
  final EdgeInsets padding;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => CustomScrollView(
    physics: const AlwaysScrollableScrollPhysics(),
    slivers: [
      SliverToBoxAdapter(child: SizedBox(height: padding.top)),
      for (final child in children)
        _HomeSection(
          key:
              child is HomeSky ||
                  child is TextField ||
                  child is _LibraryDesk ||
                  child is _DayBrief ||
                  child is _HomeCards ||
                  child is _OtherScreen
              ? ValueKey(child.runtimeType)
              : null,
          child: Padding(
            padding: EdgeInsets.only(left: padding.left, right: padding.right),
            child: child,
          ),
        ),
      SliverToBoxAdapter(child: SizedBox(height: padding.bottom)),
    ],
  );
}

class _HomeSection extends SliverToBoxAdapter {
  const _HomeSection({super.key, required super.child});

  @override
  RenderSliverToBoxAdapter createRenderObject(BuildContext context) =>
      _HomeSectionLayout();
}

class _HomeSectionLayout extends RenderSliverToBoxAdapter {
  double? extent;

  @override
  void performLayout() {
    super.performLayout();
    final previous = extent;
    final current = geometry!.scrollExtent;
    extent = current;
    // A late response can expand a card entirely above the viewport. Correct
    // during layout so that the item under the finger stays put during a drag
    // or a fling. Never jump the controller or shift a visible section.
    if (previous != null &&
        previous != current &&
        constraints.scrollOffset > 0 &&
        constraints.scrollOffset >= previous) {
      geometry = SliverGeometry(scrollOffsetCorrection: current - previous);
    }
  }
}

class _LibraryDesk extends StatefulWidget {
  const _LibraryDesk({
    super.key,
    required this.api,
    required this.choose,
    required this.query,
  });
  final LedgerApi api;
  final ValueChanged<String> choose;
  final String query;
  @override
  State<_LibraryDesk> createState() => _LibraryDeskState();
}

class _LibraryDeskState extends State<_LibraryDesk> {
  final _index = _ResultIndex();
  void _refreshDiscovery() {
    if (!mounted || mode != 'search' || widget.api.obscured.value) return;
    _index.clear();
    load('search');
  }

  void _hidePrivateResults() {
    if (!mounted) {
      return;
    }
    if (widget.api.obscured.value) {
      debounce?.cancel();
      version++;
      _index.clear();
      setState(() {
        hits = [];
        loading = false;
        loadedAccess = -1;
      });
    } else if (widget.query.trim().length >= 2) {
      load('search');
    }
  }

  final results = ScrollController();
  int cursor = 0, loadedAccess = -1;
  bool selectedByUser = false;
  Timer? stalePreview;
  bool expanded = false;
  Json? get command => spotlightCommand(widget.query, DateTime.now());
  void showAll() => setState(() => expanded = true);
  void selectHit(int i) => setState(() {
    cursor = i;
    selectedByUser = true;
  });
  void move(int delta) {
    if (visibleHits.isEmpty) {
      return;
    }
    if (cursor + delta >= visibleHits.length &&
        hits.length > visibleHits.length) {
      showAll();
    }
    selectHit((cursor + delta).clamp(0, visibleHits.length - 1));
    if (results.hasClients) {
      results.jumpTo(
        (cursor * 72.0 - 72).clamp(0.0, results.position.maxScrollExtent),
      );
    }
  }

  Timer? debounce;
  int version = 0;
  String mode = '', error = '', source = '';
  List<Json> get visibleHits {
    if (loadedAccess != widget.api.accessRevision) {
      return [];
    }
    if (mode == 'saved' && source.isNotEmpty) {
      return hits.where((x) => x['app'] == source).toList();
    }
    if (mode != 'search' || expanded) {
      return hits;
    }
    final count = <String, int>{};
    return hits
        .where(
          (x) => count.update(x['app'], (n) => n + 1, ifAbsent: () => 1) <= 3,
        )
        .take(12)
        .toList();
  }

  bool loading = false;
  List<Json> hits = [];
  @override
  void initState() {
    super.initState();
    widget.api.obscured.addListener(_hidePrivateResults);
    widget.api.discovery.changes.addListener(_refreshDiscovery);
    if (widget.query.trim().length >= 2) {
      load('search');
    }
  }

  void openFirst() {
    if ((!loading || mode == 'search' && command == null) &&
        ['search', 'saved'].contains(mode) &&
        visibleHits.isNotEmpty) {
      visit(visibleHits[cursor.clamp(0, visibleHits.length - 1)]);
    }
  }

  void visit(Json x) {
    if (x['kind'] != 'clockSetup' &&
        loadedAccess != widget.api.accessRevision) {
      return;
    }
    final app = x['app'] as String;
    if (mode == 'search' && x['kind'] != 'clockSetup') {
      _index._visits.update(_index.key(x), (v) => v + 1, ifAbsent: () => 1);
    }
    if (mode != 'storage' && mode != 'shared') {
      final api = widget.api;
      if (app == 'markets' && x['kind'] == 'stock') {
        api.visitNotice({'app': 'markets', 'instrument': x['id']});
      } else {
        api.libraryJump = x;
      }
      Timer(const Duration(seconds: 12), () {
        if (identical(api.libraryJump, x)) {
          api.libraryJump = null;
        }
      });
    }
    widget.choose(app);
  }

  @override
  void didUpdateWidget(_LibraryDesk old) {
    super.didUpdateWidget(old);
    if (old.query != widget.query) {
      load(
        mode == 'saved'
            ? 'saved'
            : widget.query.trim().length >= 2
            ? 'search'
            : '',
      );
    }
  }

  @override
  void dispose() {
    debounce?.cancel();
    widget.api.obscured.removeListener(_hidePrivateResults);
    widget.api.discovery.changes.removeListener(_refreshDiscovery);
    stalePreview?.cancel();
    _index.clear();
    results.dispose();
    super.dispose();
  }

  Future<void> _seedLocal(int stamp) async {
    final api = widget.api;
    final scope = (api.accessRevision, api.searchGeneration);
    if (api.obscured.value || api.token.isEmpty) {
      return;
    }
    if (_index.seedScope != scope) {
      _index.seeding = null;
      _index.seedScope = scope;
    }
    final indexed = await api.discovery.find(widget.query);
    if (!mounted ||
        version != stamp ||
        api.obscured.value ||
        scope != (api.accessRevision, api.searchGeneration)) {
      return;
    }
    final future = _index.seeding ??= indexed.isEmpty
        ? _index.seed(api)
        : Future.value(indexed);
    final candidates = await future;
    if (mounted &&
        version == stamp &&
        !loading &&
        candidates.isEmpty &&
        error.startsWith('Offline')) {
      setState(
        () => error = 'No offline matches. Reconnect for a complete search.',
      );
    }
    if (identical(_index.seeding, future)) {
      _index.seeding = null;
    }
    if (!mounted ||
        (!loading && !error.startsWith('Offline')) ||
        version != stamp ||
        selectedByUser ||
        api.obscured.value ||
        scope != (api.accessRevision, api.searchGeneration) ||
        candidates.isEmpty) {
      return;
    }
    _index.feed(api, candidates, '');
    setState(() {
      hits = indexed.isEmpty
          ? _index.lookup(api, widget.query)
          : indexed.where(visibleStudyItem).toList();
      if (!loading && hits.isNotEmpty) {
        error = 'Offline · showing saved matches.';
        stalePreview?.cancel();
        stalePreview = Timer(const Duration(seconds: 45), () {
          if (mounted && stamp == version) {
            setState(() {
              hits = [];
              _index.clear();
            });
          }
        });
      }
    });
  }

  void load(String value) {
    debounce?.cancel();
    final stamp = ++version, access = widget.api.accessRevision;
    setState(() {
      if (value != mode) {
        source = '';
      }
      mode = value;
      cursor = 0;
      selectedByUser = false;
      stalePreview?.cancel();
      expanded = false;
      loadedAccess = access;
      loading = mode.isNotEmpty;
      error = '';
      hits = mode == 'search' && command == null
          ? _index.lookup(widget.api, widget.query)
          : [];
    });
    if (!loading) {
      return;
    }
    if (mode == 'search' && command == null) {
      unawaited(_seedLocal(stamp));
    }
    debounce = Timer(Duration(milliseconds: mode == 'search' ? 160 : 0), () async {
      try {
        final intent = mode == 'search' ? command : null;
        final target = switch (intent?['kind']) {
          'Review' => 'learning',
          'Play' => 'music',
          _ => '',
        };
        final result = await widget.api.post('v1/library-desk', {
          'mode': mode,
          'query': target.isEmpty ? widget.query.trim() : intent!['title'],
        });
        if (mounted &&
            stamp == version &&
            access == widget.api.accessRevision) {
          setState(() {
            loading = false;
            final seen = <String>{};
            final selected = selectedByUser && cursor < visibleHits.length
                ? _index.key(visibleHits[cursor])
                : null;
            hits = rows(result['hits'])
                .where(visibleStudyItem)
                .where(
                  (x) =>
                      mode != 'search' ||
                      seen.add(
                        [x['app'], x['id'], x['archive'], x['kind']].join('/'),
                      ),
                )
                .toList();
            if (target.isNotEmpty) {
              hits = hits
                  .where(
                    (x) =>
                        x['app'] == target &&
                        (target != 'learning' ||
                            const {'course', 'flashcards'}.contains(x['kind'])),
                  )
                  .map(
                    (x) => <String, dynamic>{
                      ...x,
                      if (target == 'learning') 'kind': 'flashcards',
                    },
                  )
                  .toList();
            }
            if (mode == 'search' && target.isEmpty) {
              _index.feed(widget.api, hits, widget.query);
              _index.rank(hits, widget.query.trim());
              if (selected != null) {
                final next = hits.indexWhere((x) => _index.key(x) == selected);
                if (next >= 0) {
                  final shown = visibleHits.indexWhere(
                    (x) => _index.key(x) == selected,
                  );
                  if (shown < 0) {
                    expanded = true;
                  }
                  cursor = shown < 0 ? next : shown;
                } else {
                  cursor = 0;
                  selectedByUser = false;
                }
              }
            }
          });
        }
      } catch (failure) {
        if (mounted && stamp == version) {
          setState(() {
            loading = false;
            if (failure is ApiFailure &&
                failure.network &&
                mode == 'search' &&
                hits.isEmpty) {
              error = 'Offline · no saved matches yet.';
            } else if (failure is ApiFailure &&
                failure.network &&
                mode == 'search' &&
                access == widget.api.accessRevision &&
                hits.isNotEmpty &&
                _index.allowed(widget.api)) {
              error = 'Offline · showing recent matches. Reconnect for all results.';
              stalePreview = Timer(_index.until.difference(DateTime.now()), () {
                if (mounted && stamp == version) {
                  setState(() {
                    hits = [];
                    _index.clear();
                  });
                }
              });
            } else {
              hits = [];
              _index.clear();
              error =
                  'Could not refresh search. Check your connection and retry.';
            }
          });
        }
      }
    });
  }

  Future<void> revoke(Json x) async {
    if (!await confirm(
          context,
          'Stop sharing?',
          x['title'],
          proceed: 'Stop sharing',
        ) ||
        !mounted) {
      return;
    }
    try {
      await widget.api.post('v1/library-desk', {
        'mode': 'revoke',
        'app': x['app'],
        'id': x['id'],
        'version': x['version'],
        'confirm': true,
      });
      if (mounted) {
        load(mode);
      }
    } catch (e) {
      if (mounted) {
        notice(context, reason(e));
      }
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Wrap(
        spacing: windowsClient ? 10 : 6,
        runSpacing: 8,
        children: [
          for (final pair in const {
            'saved': 'Saved',
            'recent': 'Recent',
            'shared': 'Sharing',
            'storage': 'Storage',
          }.entries)
            ChoiceChip(
              shape: windowsClient ? const StadiumBorder() : null,
              avatar: windowsClient
                  ? Icon(switch (pair.key) {
                      'saved' => Icons.bookmarks_outlined,
                      'recent' => Icons.history_rounded,
                      'shared' => Icons.people_outline_rounded,
                      _ => Icons.storage_rounded,
                    }, size: 17)
                  : null,
              label: Text(pair.value),
              selected: mode == pair.key,
              onSelected: (on) => load(on ? pair.key : ''),
            ),
        ],
      ),
      if (loading) const LinearProgressIndicator(minHeight: 2),
      if (mode == 'search' &&
          command != null &&
          !['Play', 'Review'].contains(command!['kind']))
        commandTile(command!),
      if (!loading &&
          mode == 'search' &&
          visibleHits.isEmpty &&
          error.isEmpty &&
          command == null)
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 10),
          child: Text('No matching items in unlocked apps', style: muted),
        ),
      if (error.isNotEmpty) Text(error),
      if (!loading &&
          hits.isEmpty &&
          mode.isNotEmpty &&
          mode != 'search' &&
          error.isEmpty)
        Text('No items in unlocked libraries', style: muted),
      if (mode == 'saved' && (hits.isNotEmpty || source.isNotEmpty))
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 10),
          child: Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final app in <String>{
                '',
                source,
                ...hits.map((x) => x['app'] as String),
              })
                ChoiceChip(
                  label: Text(
                    app.isEmpty ? 'All' : _appLabels[_restoredApp(app)] ?? app,
                  ),
                  selected: source == app,
                  onSelected: (v) => setState(() => source = v ? app : ''),
                ),
            ],
          ),
        ),
      if (mode == 'search' && visibleHits.isNotEmpty)
        searchPanel()
      else if (visibleHits.isNotEmpty)
        ConstrainedBox(
          constraints: BoxConstraints(
            maxHeight: MediaQuery.sizeOf(context).height * .38,
          ),
          child: ListView.builder(
            primary: false,
            shrinkWrap: true,
            itemCount: visibleHits.length,
            itemBuilder: (context, i) {
              final x = visibleHits[i], app = x['app'] as String;
              return ListTile(
                leading: appIcon(_restoredApp(app)),
                contentPadding: EdgeInsets.zero,
                title: Text(
                  x['title'],
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                subtitle: Text(
                  [
                    _appLabels[_restoredApp(app)] ?? app,
                    x['kind'],
                    if (app == 'cinema' && x['position'] is num)
                      Duration(seconds: (x['position'] as num).floor())
                          .toString()
                          .split('.')
                          .first,
                    if ((x['tags'] ?? '') != '') x['tags'],
                    if (x['snippet'] is String) x['snippet'],
                  ].join(' · '),
                  maxLines: 3,
                  overflow: TextOverflow.ellipsis,
                ),
                onTap: () => visit(x),
                trailing: mode == 'shared' && app != 'daily'
                    ? IconButton(
                        onPressed: () => revoke(x),
                        tooltip: 'Stop sharing',
                        icon: const Icon(Icons.group_remove_outlined),
                      )
                    : ['search', 'saved', 'recent'].contains(mode) &&
                          app != 'finance'
                    ? IconButton(
                        tooltip: x['saved'] == true
                            ? 'Edit saved item'
                            : 'Save for later',
                        icon: Icon(
                          x['saved'] == true
                              ? Icons.bookmark
                              : Icons.bookmark_add_outlined,
                        ),
                        onPressed: () async {
                          try {
                            if (await _editSaved(context, widget.api, x) &&
                                mounted) {
                              load(mode);
                            }
                          } catch (e) {
                            if (mounted) {
                              setState(() => error = reason(e));
                            }
                          }
                        },
                      )
                    : null,
              );
            },
          ),
        ),
    ],
  );
}

class _OtherScreen extends StatefulWidget {
  const _OtherScreen({required this.api, this.open, this.onResume})
    : assert((open == null) != (onResume == null));
  final LedgerApi api;
  final void Function(String)? open;
  final void Function(String, double)? onResume;
  @override
  State<_OtherScreen> createState() => _OtherScreenState();
}

class _OtherScreenState extends State<_OtherScreen>
    with WidgetsBindingObserver {
  Timer? timer;
  Json? item;
  int revision = 0;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    start();
  }

  void start() {
    timer?.cancel();
    timer = Timer.periodic(const Duration(seconds: 10), (_) => poll());
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        unawaited(poll());
      }
    });
  }

  Future<void> poll() async {
    if (!mounted ||
        !TickerMode.valuesOf(context).enabled ||
        widget.api.obscured.value) {
      return;
    }
    final stamp = ++revision, access = widget.api.accessRevision;
    Json? result;
    try {
      final x = await widget.api.post('v1/continue-cinema', {});
      if (x['id'] is String && x['title'] is String && x['position'] is num) {
        result = x;
      }
    } catch (_) {}
    if (mounted && revision == stamp) {
      setState(
        () => item = access == widget.api.accessRevision ? result : null,
      );
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      start();
    } else {
      revision++;
      timer?.cancel();
      if (mounted && item != null) {
        setState(() => item = null);
      }
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final x = item;
    if (x == null) {
      return const SizedBox.shrink();
    }
    final seconds = (x['position'] as num).floor();
    return ListTile(
      leading: const Icon(Icons.ondemand_video),
      title: Text(x['title'], maxLines: 1, overflow: TextOverflow.ellipsis),
      subtitle: Text(
        "Continue here · ${seconds ~/ 60}:${(seconds % 60).toString().padLeft(2, '0')} · ${x['playing'] == true ? 'Playing elsewhere' : 'Recently watched'}",
      ),
      trailing: const Icon(Icons.play_circle_outline),
      onTap: () {
        if (widget.onResume != null) {
          widget.onResume!(x['id'], (x['position'] as num).toDouble());
          return;
        }
        widget.api.libraryJump = {
          'id': x['id'],
          'app': 'cinema',
          'kind': 'continue',
        };
        widget.open!('cinema');
      },
    );
  }
}

class _DesktopAppTile extends StatefulWidget {
  const _DesktopAppTile({
    super.key,
    required this.api,
    required this.id,
    required this.width,
    required this.open,
  });
  final LedgerApi api;
  final String id;
  final double width;
  final VoidCallback open;
  @override
  State<_DesktopAppTile> createState() => _DesktopAppTileState();
}

class _DesktopAppTileState extends State<_DesktopAppTile> {
  bool over = false;
  @override
  Widget build(BuildContext context) {
    final color = _appColor(widget.id);
    final reduced = MediaQuery.disableAnimationsOf(context);
    final duration = reduced
        ? Duration.zero
        : const Duration(milliseconds: 190);
    return MouseRegion(
      onEnter: (_) => setState(() => over = true),
      onExit: (_) => setState(() => over = false),
      child: AnimatedContainer(
        duration: duration,
        curve: Curves.easeOutCubic,
        width: widget.width,
        transform: Matrix4.translationValues(0, over && !reduced ? -4 : 0, 0),
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [
              Color.alphaBlend(
                color.withValues(alpha: over ? .37 : .23),
                surface,
              ),
              surface,
              Color.alphaBlend(color.withValues(alpha: .055), surface),
            ],
          ),
          border: Border.all(color: over ? color.withValues(alpha: .65) : edge),
          boxShadow: [
            BoxShadow(
              blurRadius: 22,
              color: color.withValues(alpha: over ? .10 : 0),
              offset: const Offset(0, 8),
            ),
          ],
          borderRadius: BorderRadius.circular(21),
        ),
        child: Material(
          type: MaterialType.transparency,
          child: InkWell(
            onTap: widget.open,
            borderRadius: BorderRadius.circular(20),
            hoverColor: Colors.transparent,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(17, 15, 12, 18),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      appIcon(widget.id, size: 72),
                      const Spacer(),
                      _AppStar(widget.api, widget.id),
                    ],
                  ),
                  gap(20),
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          _appLabels[widget.id]!,
                          style: heading,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                      AnimatedOpacity(
                        duration: duration,
                        opacity: over ? 1 : 0,
                        child: Icon(Icons.north_east, size: 18, color: color),
                      ),
                    ],
                  ),
                  gap(6),
                  SizedBox(
                    height: MediaQuery.textScalerOf(context).scale(42),
                    child: Text(
                      _appCaption(widget.id),
                      style: muted,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
