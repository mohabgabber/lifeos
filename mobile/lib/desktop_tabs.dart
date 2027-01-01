part of 'main.dart';

// Tabs own navigation only. Access grants and unsaved work belong to the
// session's existing keyed app panes, never to a saved tab or a tab label.
String _restoredApp(String route) => switch (route) {
  'markets' || 'forecasts' => 'careers',
  'atlas' => 'hobbies',
  'mesh' || 'mesh/chat' => 'shield',
  'research' => 'learning',
  'mind' || 'daily/focus' => 'daily',
  _ => route,
};

const _retainedTabs = {
  'learning',
  'diary',
  'careers',
  'settings',
  'projects',
  'daily',
  'health',
  'toolbox',
  'shield',
  'cinema',
  'hobbies',
};

typedef DesktopAppTab = ({int id, String app});

class DesktopTabs {
  // Work surfaces get independent element trees. Devices, security gates and
  // transports continue to have one owner per signed-in session.
  static const independent = {
    'learning',
    'projects',
    'diary',
    'careers',
    'toolbox',
    'health',
    'daily',
    'settings',
    'shield',
    'music',
    'cinema',
    'finance',
    'hobbies',
  };
  // Browsing is per-tab. A session owns exactly one decoder, queue and PIN
  // state. Finance always goes back through its own authorization gate.
  static const singleton = {'music', 'cinema', 'finance'};
  final Map<String, int> _last = {};
  final Map<int, String> financePages = {};
  final focusHistory = <int, WeakReference<FocusNode>>{};
  int viewFor(String app) {
    if (selected.app == app) _last[app] = selected.id;
    return _last[app] ?? items.where((e) => e.app == app).firstOrNull?.id ?? -1;
  }

  final _secondary = <int>{};
  final dormant = <int>{};
  final restoreScroll = <String, double>{};
  String slot(DesktopAppTab item) =>
      _secondary.contains(item.id) ? '${item.app}@${item.id}' : item.app;
  int _next = 0;
  int current = 0;
  final items = <DesktopAppTab>[(id: 0, app: 'launcher')];
  DesktopAppTab get selected => items[current];

  void reset() {
    _last.clear();
    financePages.clear();
    focusHistory.clear();
    dormant.clear();
    restoreScroll.clear();
    _secondary.clear();
    items
      ..clear()
      ..add((id: ++_next, app: 'launcher'));
    current = 0;
  }

  void newHome() {
    items.add((id: ++_next, app: 'launcher'));
    current = items.length - 1;
  }

  void follow(String app) {
    dormant.remove(selected.id);
    if (selected.app == app) {
      return;
    }
    final existing = items.indexWhere((item) => item.app == app);
    if (existing >= 0 && app != 'launcher' && !independent.contains(app)) {
      if (selected.app == 'launcher') {
        items.removeAt(current);
        current = existing > current ? existing - 1 : existing;
      } else {
        current = existing;
      }
      return;
    }
    _secondary.remove(selected.id);
    if (!singleton.contains(app) &&
        independent.contains(app) &&
        items.any((e) => slot(e) == app)) {
      _secondary.add(selected.id);
    }
    items[current] = (id: selected.id, app: app);
  }

  int neighbor(int delta) => (current + delta) % items.length;

  // Keep one tab alive while native quit is pending or if the OS rejects it.
  bool close(int index) {
    if (index < 0 || index >= items.length) {
      return false;
    }
    if (items.length == 1) {
      return true;
    }
    financePages.remove(items[index].id);
    focusHistory.remove(items[index].id);
    _last.removeWhere((_, id) => id == items[index].id);
    restoreScroll.remove(slot(items[index]));
    _secondary.remove(items[index].id);
    dormant.remove(items[index].id);
    items.removeAt(index);
    if (index < current || current == items.length) {
      current--;
    }
    return false;
  }
}

extension _TabSession on _SessionState {
  // Never serialize widget keys or content. Capture only the first normal
  // reading surface in authorized non-media panes at update hand-off.
  double? tabOffset(DesktopAppTab tab) {
    if (!DesktopTabs.independent.contains(tab.app) ||
        DesktopTabs.singleton.contains(tab.app) ||
        !this.pair._unlocked) {
      return null;
    }
    final root = this.pair.surfaces[tabs.slot(tab)]?.currentContext;
    if (root == null || !root.mounted) {
      return null;
    }
    double? offset;
    void visit(Element e) {
      if (offset != null ||
          e.widget is Offstage && (e.widget as Offstage).offstage) {
        return;
      }
      if (e is StatefulElement && e.state is ScrollableState) {
        final pos = (e.state as ScrollableState).position;
        if (pos.hasPixels &&
            pos.hasContentDimensions &&
            pos.axis == Axis.vertical &&
            pos.pixels > 0 &&
            pos.viewportDimension > 160) {
          offset = pos.pixels;
          return;
        }
      }
      e.visitChildren(visit);
    }

    root.visitChildElements(visit);
    return offset;
  }

  Future<void> saveUpdateTabs() async {
    await this.pair.rememberWorkspace();
    final key = '$_resumeKey.tabs';
    try {
      await LedgerApi.storage.write(
        key: key,
        value: jsonEncode({
          'at': DateTime.now().millisecondsSinceEpoch,
          'current': tabs.current,
          'offsets': [
            for (final tab in tabs.items)
              tabOffset(tab) ?? tabs.restoreScroll[tabs.slot(tab)],
          ],
          'apps': [
            for (final tab in tabs.items)
              _SessionState._restorable.contains(tab.app)
                  ? tab.app
                  : 'launcher',
          ],
        }),
      );
    } catch (_) {
      /* resume hints are optional */
    }
  }

  // Only routes and numeric offsets. Cold tabs enter through launch() on activation
  // so an update cannot silently fetch any of their protected content.
  Future<String?> recoverUpdateTabs(String token) async {
    final key = '$_resumeKey.tabs';
    try {
      final raw = await LedgerApi.storage.read(key: key);
      if (raw == null) {
        return null;
      }
      await LedgerApi.storage.delete(key: key);
      final saved = jsonDecode(raw) as Json;
      final elapsed =
          DateTime.now().millisecondsSinceEpoch - (saved['at'] as int);
      final names = List<String>.from(saved['apps']).map(_restoredApp).toList();
      final current = saved['current'] as int;
      if (elapsed < 0 ||
          elapsed > 3600000 ||
          names.isEmpty ||
          names.length > 100 ||
          current < 0 ||
          current >= names.length ||
          !mounted ||
          api.token != token ||
          route != 'launcher' ||
          !access.allowDevice() ||
          api.libraryJump != null ||
          tabs.items.length != 1) {
        return null;
      }
      tabs.reset();
      for (final (i, name) in names.indexed) {
        if (i > 0) {
          tabs.newHome();
        }
        if (_SessionState._restorable.contains(name) &&
            _appLabels.containsKey(name) &&
            !this.pair._blocked(name)) {
          tabs.follow(name);
          final offsets = saved['offsets'];
          if (offsets is List &&
              offsets.length == names.length &&
              offsets[i] is num &&
              DesktopTabs.independent.contains(name)) {
            final value = (offsets[i] as num).toDouble();
            if (value.isFinite && value > 0) {
              tabs.restoreScroll[tabs.slot(tabs.selected)] = value;
            }
          }
          tabs.dormant.add(tabs.selected.id);
        }
      }
      tabs.current = current.clamp(0, tabs.items.length - 1);
      tabs.dormant.remove(tabs.selected.id);
      this.pair.redraw();
      return tabs.selected.app;
    } catch (_) {
      return null;
    }
  }

  bool get canUseTabs =>
      this.pair._unlocked &&
      !_cinemaCompact.value &&
      !api.obscured.value &&
      !busy;

  void openTab() {
    if (!canUseTabs || !access.allowDevice()) {
      return;
    }
    tabs.newHome();
    _showTab('launcher');
  }

  void activateTab(int index) {
    if (!canUseTabs ||
        index < 0 ||
        index >= tabs.items.length ||
        index == tabs.current ||
        !access.allowDevice()) {
      return;
    }
    final id = tabs.items[index].app;
    if (this.pair._blocked(id)) {
      notice(context, 'This app is paused for focus.');
      return;
    }
    if (this.pair.detached.containsKey(id)) {
      this.pair.detached[id]!.activate();
      return;
    }
    final node = FocusManager.instance.primaryFocus;
    final root = this.pair.surfaces[tabs.slot(tabs.selected)]?.currentContext;
    if (node != null && root != null && node.context?.mounted == true) {
      node.context!.visitAncestorElements((e) {
        if (!identical(e, root)) return true;
        tabs.focusHistory[tabs.selected.id] = WeakReference(node);
        return false;
      });
    }
    tabs.current = index;
    _showTab(id);
  }

  void _showTab(String id) {
    final serial = tabs.selected.id;
    final cold = tabs.dormant.remove(serial);
    final measured = Stopwatch()..start();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && tabs.selected.id == serial && tabs.selected.app == id) {
        final prior = tabs.focusHistory.remove(serial)?.target;
        if (!cold &&
            this.pair._unlocked &&
            !api.obscured.value &&
            prior != null &&
            prior.context?.mounted == true &&
            prior.canRequestFocus) {
          prior.requestFocus();
        }
        api.observe(
          'shell',
          'tab',
          measured.elapsedMilliseconds,
          outcome: measured.elapsedMilliseconds > 50 ? 'slow' : 'ok',
        );
      }
    });
    // Ordinary tab changes select an already authorized pane. A new access
    // epoch would cancel in-flight work and invalidate the retained readers.
    // Leave finance, device locks and focus gates on the regular launch path.
    if (!cold &&
        route != 'home' &&
        id != 'finance' &&
        canUseTabs &&
        !this.pair._blocked(id)) {
      FocusManager.instance.primaryFocus?.unfocus();
      widget.dropRoutes?.call();
      ScaffoldMessenger.maybeOf(context)?.clearSnackBars();
      change(id);
      return;
    }
    selectingTab = true;
    try {
      launch(id);
    } finally {
      selectingTab = false;
    }
    this.pair.redraw();
  }

  void closeTab(int index) {
    if (!canUseTabs || index < 0 || index >= tabs.items.length) {
      return;
    }
    final active = index == tabs.current;
    if (tabs.close(index)) {
      unawaited(_quitTabs());
    } else if (active) {
      final id = tabs.selected.app;
      if (this.pair._blocked(id) || this.pair.detached.containsKey(id)) {
        tabs.newHome();
        _showTab('launcher');
      } else {
        _showTab(id);
      }
    } else {
      this.pair.redraw();
    }
  }

  Future<void> _quitTabs() async {
    try {
      if (await const MethodChannel('lifeos/window')
              .invokeMethod<bool>('quitFromLastTab') ==
          true) {
        return;
      }
    } on PlatformException {
      // Let Flutter request a native exit if the runner is being upgraded.
    } on MissingPluginException {
      // Older runner without the explicit tray-quit handler.
    }
    await ServicesBinding.instance.exitApplication(ui.AppExitType.required);
  }
}

class DesktopTabStrip extends StatefulWidget {
  const DesktopTabStrip({
    super.key,
    required this.tabs,
    required this.onNew,
    required this.onSelect,
    required this.onClose,
  });
  final DesktopTabs tabs;
  final VoidCallback onNew;
  final ValueChanged<int> onSelect, onClose;
  @override
  State<DesktopTabStrip> createState() => _DesktopTabStripState();
}

class _DesktopTabStripState extends State<DesktopTabStrip>
    with WidgetsBindingObserver {
  static const _window = OptionalMethodChannel('lifeos/window');
  bool? _maximized;
  bool _caption = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // An opaque route can cover the tab row while leaving it mounted.
    final visible = TickerMode.valuesOf(context).enabled;
    if (visible == _caption) {
      return;
    }
    _caption = visible;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && visible == _caption) {
        unawaited(_readWindowState(attach: true));
      }
    });
  }

  Future<void> _readWindowState({bool attach = false}) async {
    final maximized = attach
        ? await _window.invokeMethod<bool>('tabCaption', _caption)
        : await _window.invokeMethod<bool>('isMaximized');
    if (mounted && _caption && maximized != _maximized) {
      setState(() => _maximized = maximized);
    }
  }

  @override
  void didChangeMetrics() {
    if (_caption) {
      unawaited(_readWindowState());
    }
  }

  void _command(String name) => unawaited(_window.invokeMethod<void>(name));

  Widget _captionButton(String label, IconData icon, String command) {
    final close = command == 'closeWindow';
    return SizedBox(
      width: 44,
      height: 44,
      child: IconButton(
        tooltip: label,
        icon: Icon(icon, size: 16),
        style: ButtonStyle(
          shape: const WidgetStatePropertyAll(RoundedRectangleBorder()),
          overlayColor: close
              ? WidgetStateProperty.resolveWith(
                  (states) => states.contains(WidgetState.hovered)
                      ? const Color(0xffc42b1c)
                      : null,
                )
              : null,
          foregroundColor: close
              ? WidgetStateProperty.resolveWith(
                  (states) => states.contains(WidgetState.hovered)
                      ? Colors.white
                      : null,
                )
              : null,
        ),
        onPressed: () => _command(command),
      ),
    );
  }

  final scroll = ScrollController();
  (int, double, double, int)? lastLayout;
  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    unawaited(_window.invokeMethod<bool>('tabCaption', false));
    scroll.dispose();
    super.dispose();
  }

  void scrollTabs(int direction) {
    if (!scroll.hasClients) {
      return;
    }
    final destination =
        (scroll.offset + direction * scroll.position.viewportDimension * .8)
            .clamp(0.0, scroll.position.maxScrollExtent)
            .toDouble();
    if (MediaQuery.disableAnimationsOf(context)) {
      scroll.jumpTo(destination);
    } else {
      unawaited(
        scroll.animateTo(
          destination,
          duration: const Duration(milliseconds: 180),
          curve: Curves.easeOut,
        ),
      );
    }
  }

  void reveal(double width, double available) {
    final tabs = widget.tabs;
    final layout = (tabs.current, width, available, tabs.items.length);
    if (lastLayout == layout) {
      return;
    }
    lastLayout = layout;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !scroll.hasClients || lastLayout != layout) {
        return;
      }
      final offset = scroll.offset;
      final start = layout.$1 * width;
      final end = start + width;
      final target = start < offset
          ? start
          : end > offset + available
          ? end - available
          : offset;
      if (target != offset) {
        scroll.jumpTo(
          target.clamp(0.0, scroll.position.maxScrollExtent).toDouble(),
        );
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context),
        colors = theme.colorScheme,
        tabs = widget.tabs;
    final reduce = MediaQuery.disableAnimationsOf(context);
    final duration = Duration(milliseconds: reduce ? 0 : 140);
    return Material(
      color: colors.surfaceContainerLow,
      child: SizedBox(
        height: 44,
        child: Padding(
          padding: const EdgeInsets.only(left: 10),
          child: LayoutBuilder(
            builder: (context, bounds) {
              // Leave a drag target even when the tabs are scrolling.
              final room =
                  bounds.maxWidth - (_maximized == null ? 0 : 3 * 44 + 36);
              final overflow =
                  room >= 300 && tabs.items.length * 145.0 > room - 48;
              final available = math.max(1.0, room - (overflow ? 144 : 48));
              final width = (available / tabs.items.length)
                  .clamp(145.0, 218.0)
                  .toDouble();
              reveal(width, available);
              return Row(
                children: [
                  if (overflow)
                    IconButton(
                      constraints: const BoxConstraints.tightFor(width: 48),
                      tooltip: 'Earlier tabs',
                      icon: const Icon(Icons.chevron_left_rounded),
                      onPressed: () => scrollTabs(-1),
                    ),
                  SizedBox(
                    height: 38,
                    width: math.min(available, width * tabs.items.length),
                    child: SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      controller: scroll,
                      child: Row(
                        children: [
                          for (final (index, item) in tabs.items.indexed)
                            Builder(
                              key: ValueKey(item.id),
                              builder: (context) {
                                final home = item.app == 'launcher',
                                    selected = tabs.current == index;
                                final title = home
                                    ? 'Home'
                                    : _appLabels[item.app] ?? item.app;
                                return SizedBox(
                                  width: width,
                                  child: Padding(
                                    padding: const EdgeInsets.only(right: 5),
                                    child: AnimatedContainer(
                                      duration: duration,
                                      decoration: BoxDecoration(
                                        borderRadius: BorderRadius.circular(10),
                                        color: selected
                                            ? Color.alphaBlend(
                                                colors.primary.withValues(
                                                  alpha: .12,
                                                ),
                                                colors.surface,
                                              )
                                            : Colors.transparent,
                                        border: Border.all(
                                          color: selected
                                              ? colors.primary.withValues(
                                                  alpha: .32,
                                                )
                                              : Colors.transparent,
                                        ),
                                      ),
                                      child: Material(
                                        type: MaterialType.transparency,
                                        child: Row(
                                          children: [
                                            Expanded(
                                              child: Semantics(
                                                selected: selected,
                                                button: true,
                                                child: InkWell(
                                                  borderRadius:
                                                      BorderRadius.circular(9),
                                                  onTap: () =>
                                                      widget.onSelect(index),
                                                  child: Padding(
                                                    padding:
                                                        const EdgeInsets.symmetric(
                                                          horizontal: 10,
                                                        ),
                                                    child: Row(
                                                      children: [
                                                        if (home)
                                                          Icon(
                                                            Icons.home_rounded,
                                                            size: 19,
                                                            color: selected
                                                                ? colors.primary
                                                                : colors
                                                                      .onSurfaceVariant,
                                                          )
                                                        else
                                                          appIcon(
                                                            item.app,
                                                            size: 19,
                                                          ),
                                                        const SizedBox(
                                                          width: 9,
                                                        ),
                                                        Expanded(
                                                          child: Text(
                                                            title,
                                                            maxLines: 1,
                                                            overflow:
                                                                TextOverflow
                                                                    .ellipsis,
                                                            style: theme
                                                                .textTheme
                                                                .labelLarge
                                                                ?.copyWith(
                                                                  color:
                                                                      selected
                                                                      ? colors
                                                                            .onSurface
                                                                      : colors
                                                                            .onSurfaceVariant,
                                                                  fontWeight:
                                                                      selected
                                                                      ? FontWeight
                                                                            .w700
                                                                      : FontWeight
                                                                            .w500,
                                                                ),
                                                          ),
                                                        ),
                                                      ],
                                                    ),
                                                  ),
                                                ),
                                              ),
                                            ),
                                            IconButton(
                                              tooltip: tabs.items.length == 1
                                                  ? 'Close LifeOS'
                                                  : 'Close $title tab',
                                              constraints:
                                                  const BoxConstraints.tightFor(
                                                    width: 30,
                                                    height: 30,
                                                  ),
                                              padding: EdgeInsets.zero,
                                              icon: const Icon(
                                                Icons.close_rounded,
                                                size: 16,
                                              ),
                                              onPressed: () =>
                                                  widget.onClose(index),
                                            ),
                                            const SizedBox(width: 3),
                                          ],
                                        ),
                                      ),
                                    ),
                                  ),
                                );
                              },
                            ),
                        ],
                      ),
                    ),
                  ),
                  if (overflow)
                    IconButton(
                      constraints: const BoxConstraints.tightFor(width: 48),
                      tooltip: 'Later tabs',
                      icon: const Icon(Icons.chevron_right_rounded),
                      onPressed: () => scrollTabs(1),
                    ),
                  IconButton(
                    constraints: const BoxConstraints.tightFor(width: 48),
                    tooltip: 'New tab · Ctrl+T',
                    icon: const Icon(Icons.add_rounded, size: 21),
                    onPressed: widget.onNew,
                  ),
                  if (_maximized case final bool maximized) ...[
                    Expanded(
                      child: GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onPanStart: (_) => _command('dragWindow'),
                        onDoubleTap: () => _command('toggleMaximize'),
                        child: const SizedBox.expand(),
                      ),
                    ),
                    _captionButton('Minimize', Icons.remove, 'minimize'),
                    _captionButton(
                      maximized ? 'Restore' : 'Maximize',
                      maximized ? Icons.filter_none : Icons.crop_square,
                      'toggleMaximize',
                    ),
                    _captionButton('Close window', Icons.close, 'closeWindow'),
                  ],
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}
