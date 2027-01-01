part of 'main.dart';

// The inner horizontal recognizers on sliders, lists and page views enter
// the gesture arena before the shell. A winning swipe uses the same handler
// as tapping the adjacent navigation item.
class SwipeTabs extends StatefulWidget {
  const SwipeTabs({
    super.key,
    required this.selected,
    required this.length,
    required this.select,
    required this.child,
  });
  final int selected, length;
  final ValueChanged<int>? select;
  final Widget child;
  @override
  State<SwipeTabs> createState() => _SwipeTabsState();
}

class _SwipeTabsState extends State<SwipeTabs> {
  _PhoneHeaderState? host;
  @override
  Widget build(BuildContext context) {
    host = _header(context);
    host?.tabs = this;
    return widget.child;
  }

  void move(int by) {
    if (!mounted ||
        ModalRoute.of(context)?.isCurrent != true ||
        widget.selected < 0 ||
        FocusManager.instance.primaryFocus?.context
                ?.findAncestorWidgetOfExactType<EditableText>() !=
            null) {
      return;
    }
    final next = widget.selected + by;
    if (next >= 0 && next < widget.length) widget.select?.call(next);
  }

  @override
  void dispose() {
    if (host?.tabs == this) host?.tabs = null;
    super.dispose();
  }
}

// Retain only display preferences for the lifetime of the active clock.
// A privacy curtain, tab change or another playing session can unmount the
// entire dock. Listen to the clock itself so a finish while hidden still resets.
class _StripPlacement {
  bool compact = false;
  Offset? fraction;
}

final _clockPlacements = Expando<_StripPlacement>();
_StripPlacement _clockPlacement(LedgerApi api) {
  final clock = api.focusStrip;
  final active = _clockPlacements[clock];
  if (active != null) return active;
  var session = clock.value?['session'];
  clock.addListener(() {
    final next = clock.value?['session'];
    if (clock.value == null || next != session) {
      _clockPlacements[clock] = _StripPlacement();
    }
    session = next;
  });
  return _clockPlacements[clock] = _StripPlacement();
}

class _SessionDock extends StatefulWidget {
  const _SessionDock({
    required this.api,
    required this.route,
    this.keyboard = false,
  });
  final bool keyboard;
  final LedgerApi api;
  final String route;
  @override
  State<_SessionDock> createState() => _SessionDockState();
}

class _SessionDockState extends State<_SessionDock> {
  LedgerApi get api => widget.api;
  Timer? pulse;
  bool busy = false;
  bool reconnecting = false;
  Timer? retry;
  @override
  void initState() {
    super.initState();
    api.focusStrip.addListener(sync);
    sync();
  }

  void sync() {
    pulse?.cancel();
    retry?.cancel();
    reconnecting = false;
    if (api.focusStrip.value != null &&
        number(api.focusStrip.value?['pausedAt']) == 0) {
      pulse = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted) return;
        if (remaining <= 0 && !busy && !reconnecting) {
          unawaited(command(''));
          return;
        }
        if (!api.obscured.value && TickerMode.valuesOf(context).enabled) {
          setState(() {});
        }
      });
    }
  }

  int get remaining {
    final f = api.focusStrip.value;
    if (f == null) return 0;
    final now = number(f['pausedAt']) > 0
        ? number(f['pausedAt'])
        : DateTime.now().millisecondsSinceEpoch + number(f['offset']);
    return ((number(f['end']) - now) / 1000).ceil();
  }

  Future<void> command(String action) async {
    if (busy) return;
    final current = api.focusStrip.value;
    if (current == null) return;
    busy = true;
    try {
      final data = await api.post('v1/mind/timer', {
        'version': current['version'],
        'command': action,
      });
      if (mounted && api.focusStrip.value == current) api.focusUpdate(data);
    } catch (e) {
      if (mounted && api.focusStrip.value == current) {
        if (e is ApiFailure && [401, 403, 423].contains(e.code)) {
          api.focusUpdate(null);
        } else {
          setState(() => reconnecting = true);
          retry?.cancel();
          retry = Timer(const Duration(seconds: 10), () {
            if (mounted && api.focusStrip.value == current) {
              unawaited(command(''));
            }
          });
        }
      }
    } finally {
      busy = false;
    }
  }

  @override
  void dispose() {
    pulse?.cancel();
    retry?.cancel();
    api.focusStrip.removeListener(sync);
    super.dispose();
  }

  bool get multiple =>
      [
        api.audioStrip.value,
        api.musicStrip.value,
        api.cinemaStrip.value,
        api.focusStrip.value,
      ].nonNulls.length >
      1;
  Widget strip(
    String app,
    String label,
    IconData icon,
    SessionStrip s,
    int slot,
  ) {
    void open() {
      if (app == 'narration') {
        showLifeActivity(context, api);
      } else if (app == 'daily/focus') {
        api.openDailyFocus?.call();
      } else {
        api.launchApp?.call(app);
      }
    }

    if (windowsClient) {
      return _FloatingSession(
        key: ValueKey(app),
        placement: app == 'daily/focus' ? _clockPlacement(api) : null,
        slot: slot,
        drawer: multiple ? () => showLifeActivity(context, api) : null,
        name: label,
        icon: icon,
        session: s,
        open: open,
      );
    }
    final name = app == 'daily/focus' ? 'Focus' : label;
    return SizedBox(
      height: 56,
      child: Row(
        children: [
          Expanded(
            child: InkWell(
              onTap: open,
              child: Row(
                children: [
                  gapX(12),
                  if (s.preview != null)
                    ClipRRect(
                      borderRadius: BorderRadius.circular(
                        windowsClient ? 10 : 6,
                      ),
                      child: IgnorePointer(child: s.preview!),
                    )
                  else
                    Icon(icon, color: mint),
                  gapX(10),
                  Expanded(
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          label,
                          style: TextStyle(
                            color: mint,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          s.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontWeight: FontWeight.w600,
                            fontSize: 14,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
          IconButton(
            tooltip: '${s.playing ? "Pause" : "Resume"} $name',
            onPressed: s.toggle,
            icon: Icon(
              s.playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
            ),
          ),
          if (multiple)
            IconButton(
              tooltip: 'All activities',
              icon: const Icon(Icons.queue_music),
              onPressed: () => showLifeActivity(context, api),
            ),
          IconButton(
            tooltip: 'Close $name',
            onPressed: s.close,
            icon: const Icon(Icons.close, size: 20),
          ),
          gapX(4),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([
      _cinemaCompact,
      _cinemaFloating,
      api.obscured,
      api.audioStrip,
      api.musicStrip,
      api.cinemaStrip,
      api.focusStrip,
    ]),
    builder: (context, _) {
      if (_cinemaCompact.value ||
          widget.keyboard ||
          api.obscured.value ||
          MediaQuery.viewInsetsOf(context).bottom > 0) {
        return const SizedBox.shrink();
      }
      final story = api.audioStrip.value,
          music = api.musicStrip.value,
          movie = api.cinemaStrip.value,
          f = api.focusStrip.value;
      final left = math.max(
        0,
        f?['mode'] == 'Timer'
            ? ((number(f?['pausedAt']) > 0
                          ? number(f?['pausedAt'])
                          : DateTime.now().millisecondsSinceEpoch +
                                number(f?['offset'])) -
                      number(f?['start'])) ~/
                  1000
            : remaining,
      );
      var slot = 0;
      final pair = windowsClient
          ? context.findAncestorStateOfType<_SessionState>()?.pair
          : null;
      bool shown(String app) => pair != null && pair.enabled
          ? pair.visibleApps.contains(app)
          : widget.route == app;
      final list = [
        if (story != null)
          strip('narration', 'Narration', Icons.headphones, story, slot++),
        if (movie != null && !shown('cinema') && _cinemaFloating.value == null)
          strip('cinema', 'Cinema', Icons.movie_outlined, movie, slot++),
        if (music != null && !shown('music'))
          strip('music', 'Music', Icons.graphic_eq, music, slot++),
        if (f != null && !['daily', 'health'].any(shown))
          strip(
            'daily/focus',
            "Daily · ${f['mode'] ?? 'Focus'}",
            Icons.timer_outlined,
            (
              title: reconnecting
                  ? 'Syncing timer…'
                  : "${f['phase'] == 'focus' ? f['activity'] : f['phase']} · ${_mindClock(left, compact: true)}",
              playing: f['pausedAt'] == 0,
              preview: null,
              toggle: () =>
                  unawaited(command(f['pausedAt'] == 0 ? 'pause' : 'resume')),
              close: () => unawaited(command('finish')),
            ),
            slot,
          ),
      ];
      if (list.isEmpty) return const SizedBox.shrink();
      if (windowsClient) {
        return Stack(fit: StackFit.expand, children: [list.first]);
      }
      return Material(
        clipBehavior: Clip.antiAlias,
        color: Theme.of(context).colorScheme.surfaceContainerHigh,
        child: SafeArea(
          top: false,
          bottom: widget.route == 'launcher',
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxHeight: MediaQuery.sizeOf(context).height * .31,
            ),
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [list.first],
              ),
            ),
          ),
        ),
      );
    },
  );
}

// Position in the available space so resizing, snapping and display scaling
// keep the controls reachable. No media metadata is saved between sessions.
class _FloatingSession extends StatefulWidget {
  const _FloatingSession({
    this.placement,
    required super.key,
    required this.slot,
    required this.name,
    required this.icon,
    required this.session,
    required this.open,
    this.drawer,
  });
  final _StripPlacement? placement;
  final int slot;
  final String name;
  final IconData icon;
  final SessionStrip session;
  final VoidCallback open;
  final VoidCallback? drawer;

  @override
  State<_FloatingSession> createState() => _FloatingSessionState();
}

class _FloatingSessionState extends State<_FloatingSession> {
  final _local = _StripPlacement();
  _StripPlacement get placement => widget.placement ?? _local;
  Offset? get fraction => placement.fraction;
  set fraction(Offset? value) => placement.fraction = value;
  bool get compact => placement.compact;
  set compact(bool value) => placement.compact = value;
  bool dragging = false;

  @override
  Widget build(BuildContext context) {
    final s = widget.session;
    final scheme = Theme.of(context).colorScheme;
    final accent = scheme.primary;
    final motion = MediaQuery.disableAnimationsOf(context)
        ? Duration.zero
        : _prefMotion(180);
    Widget control(String label, IconData icon, VoidCallback fn) => IconButton(
      tooltip: label,
      constraints: const BoxConstraints.tightFor(width: 36, height: 38),
      padding: EdgeInsets.zero,
      iconSize: 20,
      onPressed: fn,
      icon: Icon(icon),
    );
    return LayoutBuilder(
      builder: (context, box) {
        const h = 58.0;
        final mini = compact || box.maxWidth < 344;
        final width = math.min(
          mini ? 212.0 : 444.0,
          math.max(0.0, box.maxWidth - 24),
        );
        final area = Offset(
          math.max(0.0, box.maxWidth - width - 24),
          math.max(0.0, box.maxHeight - h - 24),
        );
        final base = Offset(
          area.dx / 2,
          math.max(0.0, area.dy - 68 * widget.slot),
        );
        final pos = fraction == null
            ? base
            : Offset(area.dx * fraction!.dx, area.dy * fraction!.dy);
        void shift(Offset delta) {
          final at = fraction;
          final next =
              (at == null ? base : Offset(area.dx * at.dx, area.dy * at.dy)) +
              delta;
          setState(
            () => fraction = Offset(
              (next.dx / math.max(1.0, area.dx)).clamp(0.0, 1.0),
              (next.dy / math.max(1.0, area.dy)).clamp(0.0, 1.0),
            ),
          );
        }

        final edgeColor = accent.withValues(alpha: dragging ? .76 : .25);
        final shape = BorderRadius.circular(19);
        return Stack(
          children: [
            AnimatedPositioned(
              left: pos.dx + 12,
              top: pos.dy + 12,
              duration: dragging ? Duration.zero : motion,
              curve: Curves.easeOutCubic,
              child: Material(
                elevation: dragging ? 12 : 6,
                shadowColor: Colors.black54,
                color: scheme.surfaceContainerHigh,
                borderRadius: shape,
                clipBehavior: Clip.antiAlias,
                child: Container(
                  height: h,
                  width: width,
                  decoration: BoxDecoration(
                    borderRadius: shape,
                    border: Border.all(color: edgeColor),
                    gradient: LinearGradient(
                      colors: [
                        accent.withValues(alpha: s.playing ? .15 : .06),
                        accent.withValues(alpha: .01),
                      ],
                    ),
                  ),
                  padding: const EdgeInsets.symmetric(horizontal: 6),
                  child: Row(
                    children: [
                      Tooltip(
                        message: 'Drag to move · Double-click to reset',
                        child: MouseRegion(
                          cursor: dragging
                              ? SystemMouseCursors.grabbing
                              : SystemMouseCursors.grab,
                          child: GestureDetector(
                            behavior: HitTestBehavior.opaque,
                            onDoubleTap: () => setState(() => fraction = null),
                            onPanStart: (_) => setState(() => dragging = true),
                            onPanUpdate: (event) => shift(event.delta),
                            onPanEnd: (_) => setState(() => dragging = false),
                            onPanCancel: () => setState(() => dragging = false),
                            child: SizedBox(
                              width: 26,
                              height: h,
                              child: Icon(
                                Icons.drag_indicator,
                                size: 17,
                                color: scheme.onSurfaceVariant,
                              ),
                            ),
                          ),
                        ),
                      ),
                      Expanded(
                        child: Tooltip(
                          message: 'Open ${widget.name} · ${s.title}',
                          child: InkWell(
                            borderRadius: BorderRadius.circular(12),
                            onTap: widget.open,
                            child: Row(
                              mainAxisAlignment: mini
                                  ? MainAxisAlignment.center
                                  : MainAxisAlignment.start,
                              children: [
                                if (!mini && s.preview != null)
                                  ClipRRect(
                                    borderRadius: BorderRadius.circular(8),
                                    child: SizedBox(
                                      width: 68,
                                      height: 40,
                                      child: IgnorePointer(child: s.preview!),
                                    ),
                                  )
                                else
                                  Icon(widget.icon, size: 23, color: accent),
                                if (!mini) ...[
                                  gapX(10),
                                  Expanded(
                                    child: Column(
                                      mainAxisAlignment:
                                          MainAxisAlignment.center,
                                      crossAxisAlignment:
                                          CrossAxisAlignment.start,
                                      children: [
                                        Text(
                                          widget.name,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            color: accent,
                                            fontSize: 11,
                                            fontWeight: FontWeight.w600,
                                          ),
                                        ),
                                        Text(
                                          s.title,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: const TextStyle(
                                            fontSize: 13,
                                            fontWeight: FontWeight.w600,
                                          ),
                                        ),
                                      ],
                                    ),
                                  ),
                                ],
                              ],
                            ),
                          ),
                        ),
                      ),
                      control(
                        '${s.playing ? "Pause" : "Resume"} ${widget.name}',
                        s.playing
                            ? Icons.pause_rounded
                            : Icons.play_arrow_rounded,
                        s.toggle,
                      ),
                      if (widget.drawer != null && !mini)
                        control(
                          'All activities',
                          Icons.queue_music,
                          widget.drawer!,
                        ),
                      if (box.maxWidth >= 344)
                        control(
                          mini ? 'Expand' : 'Minimize',
                          mini
                              ? Icons.unfold_more_rounded
                              : Icons.unfold_less_rounded,
                          () => setState(() => compact = !compact),
                        ),
                      control(
                        'Close ${widget.name}',
                        Icons.close_rounded,
                        s.close,
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}
