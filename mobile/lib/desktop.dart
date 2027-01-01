part of 'main.dart';

class _DesktopShell extends StatefulWidget {
  const _DesktopShell({
    required this.api,
    required this.route,
    required this.launch,
    required this.child,
  });
  final LedgerApi api;
  final String route;
  final ValueChanged<String> launch;
  final Widget child;
  @override
  State<_DesktopShell> createState() => _DesktopState();
}

// Use the same canonical registry as the launcher. A newly added app must
// never fall back to mobile navigation because a second allowlist is stale.
final _desktopSections = <String>{'home', ..._apps(const {})};

class _DesktopState extends State<_DesktopShell> with WidgetsBindingObserver {
  final _mouse = DesktopMouseGestures();
  void miniApps() => unawaited(_companion.showPicker(context));
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      _mouse.cancel();
      _ShortcutHintState.dismiss();
    }
  }

  void _pointer(PointerEvent e) {
    _mouse.handle(e);
    if (e is PointerDownEvent || e is PointerSignalEvent) {
      _ShortcutHintState.keyboardFocus = false;
      _ShortcutHintState.dismiss();
    }
  }

  final _sizes = <String, ValueNotifier<double>>{};
  final _focused = <String, ValueNotifier<bool>>{};
  ValueNotifier<bool> focusFor(String route) =>
      _focused.putIfAbsent(route, () => ValueNotifier(false));
  final _widthTimers = <String, Timer>{};
  ValueNotifier<double> sizeFor(String route) => _sizes.putIfAbsent(route, () {
    final key = 'pane.rail.${widget.api.transfers.scope}.$route';
    final width = ValueNotifier<double>(0);
    bool loading = true;
    unawaited(
      LedgerApi.storage
          .read(key: key)
          .then((value) {
            final stored = double.tryParse(value ?? '');
            if (mounted &&
                loading &&
                stored != null &&
                stored.isFinite &&
                stored >= 208 &&
                stored <= 360) {
              width.value = stored;
            }
          })
          .catchError((_) {})
          .whenComplete(() {
            loading = false;
          }),
    );
    width.addListener(() {
      if (loading && width.value == 0) {
        return;
      }
      loading = false;
      _widthTimers.remove(route)?.cancel();
      _widthTimers[route] = Timer(const Duration(milliseconds: 350), () {
        _widthTimers.remove(route);
        unawaited(
          (width.value == 0
                  ? LedgerApi.storage.delete(key: key)
                  : LedgerApi.storage.write(
                      key: key,
                      value: width.value.toString(),
                    ))
              .catchError((_) {}),
        );
      });
    });
    return width;
  });
  void toggleFocus(String route) {
    final state = focusFor(route);
    state.value = !state.value;
  }

  final _rails = <String, ValueNotifier<bool>>{};
  ValueNotifier<bool> railFor(String route) => _rails.putIfAbsent(
    route,
    () => ValueNotifier(_railPreference == 'compact'),
  );
  bool roomy(Size size) =>
      size.height >= 480 &&
      size.width >= (_display['railMode'] == 'expanded' ? 850 : 990);
  String? _railPreference;
  void _layout() {
    final mode =
        (_environmentAppearance?['railMode'] ??
                widget.api.preferences.value['railMode'])
            as String?;
    if (mode != _railPreference) {
      _railPreference = mode;
      for (final rail in _rails.values) {
        rail.value = mode == 'compact';
      }
    }
  }

  static const drop = MethodChannel('lifeos/drop');
  bool dropping = false;
  String? _activePane;
  String get activeRoute => _activePane ?? widget.route;
  _DeskSurfaceState? get surface => _DeskSurfaceState.active
      .where(
        (s) =>
            s.mounted &&
            s.context.findAncestorStateOfType<_DesktopState>() == this &&
            workspaceActive(s.context) &&
            ModalRoute.of(s.context)?.isCurrent == true &&
            TickerMode.valuesOf(s.context).enabled,
      )
      .lastOrNull;

  bool get available =>
      !_cinemaCompact.value &&
      mounted &&
      widget.api.token.isNotEmpty &&
      !const {
        'recheck',
        'disabled',
        'device',
        'unlock',
      }.contains(widget.route) &&
      ModalRoute.of(context)?.isCurrent == true;
  Future<void> onDrop(MethodCall call) async {
    if (!available || dropping || call.method != 'files') {
      return;
    }
    final raw = call.arguments;
    final paths = (raw is Map ? raw['files'] as List : raw as List)
        .cast<String>();
    final point = raw is Map && raw['x'] is int && raw['y'] is int
        ? Offset((raw['x'] as int).toDouble(), (raw['y'] as int).toDouble())
        : null;
    if (paths.isEmpty ||
        paths.length > 300 ||
        paths.any(
          (p) =>
              !RegExp(r'^[A-Za-z]:[\\/]').hasMatch(p) ||
              p.substring(2).contains(':'),
        )) {
      notice(context, 'Drop up to 300 local files.');
      return;
    }
    final files = paths
        .map<PlatformFile>((p) => WindowsPlatformFile.fromPath(p))
        .toList();
    if (files.every(
      (x) => RegExp(
        r'\.lifeos(?:-course|-research)?$',
        caseSensitive: false,
      ).hasMatch(x.name),
    )) {
      await openLifePackages(context, widget.api, dropped: files);
      return;
    }
    // WM_DROPFILES carries a client-space point. Select the visible pane under
    // the pointer even if another pane still has keyboard focus.
    if (point != null) {
      final scale = View.of(context).devicePixelRatio;
      for (final entry in _DeskSurfaceState.active.toList().reversed) {
        if (!entry.mounted ||
            entry.context.findAncestorStateOfType<_DesktopState>() != this ||
            !TickerMode.valuesOf(entry.context).enabled) {
          continue;
        }
        final pane = entry.context.getInheritedWidgetOfExactType<_WorkPane>();
        final box = entry.context.findRenderObject();
        if (pane == null ||
            !pane.visible ||
            box is! RenderBox ||
            !box.hasSize ||
            !box.attached) {
          continue;
        }
        if (box.size.contains(box.globalToLocal(point / scale))) {
          _activePane = pane.route;
          entry.context.findAncestorStateOfType<_PairDeskState>()?.focus(
            _spaceName(pane.route),
          );
          break;
        }
      }
    }
    if (activeRoute == 'health' &&
        files.length == 1 &&
        const {
          'jpg',
          'jpeg',
          'png',
          'webp',
        }.contains(files.first.extension?.toLowerCase())) {
      workspaceMeal.value = {'path': paths.single};
      if (workspaceMeal.value != null) {
        workspaceMeal.value = null;
        notice(context, 'Open Health and unlock your food log first.');
      }
      return;
    }
    final view = surface;
    if (view == null || view.widget.receive == null) {
      notice(context, 'Open an unlocked library or Toolbox to add files.');
      return;
    }
    final destination = view.widget.target;
    final session = widget.api.token, route = widget.route;
    dropping = true;
    try {
      final selected = await showDialog<List<PlatformFile>>(
        context: context,
        builder: (_) => _ReviewDesktopFiles(
          files: files,
          destination: destination,
          allowed: view.widget.extensions,
          permitted: () =>
              mounted &&
              view.mounted &&
              session == widget.api.token &&
              widget.route == route &&
              !widget.api.obscured.value &&
              view.widget.receive != null &&
              view.widget.target == destination,
        ),
      );
      if (selected == null || selected.isEmpty || !mounted) {
        return;
      }
      if (!available ||
          !view.mounted ||
          surface != view ||
          route != widget.route ||
          session != widget.api.token ||
          view.widget.target != destination ||
          view.widget.receive == null) {
        return;
      }
      if (view.widget.extensions != null &&
          selected.any(
            (f) =>
                !view.widget.extensions!.contains(f.extension?.toLowerCase()),
          )) {
        notice(context, 'Choose files supported by $destination.');
        return;
      }
      await view.widget.receive!(selected);
    } catch (e) {
      if (mounted) {
        notice(context, reason(e));
      }
    } finally {
      dropping = false;
    }
  }

  void packages() {
    if (available && !dropping) {
      unawaited(openLifePackages(context, widget.api));
    }
  }

  Future<void> addFiles() async {
    if (!available || dropping) {
      return;
    }
    final view = surface, route = widget.route, session = widget.api.token;
    if (view?.widget.receive == null) {
      packages();
      return;
    }
    final exts = view!.widget.extensions;
    final target = view.widget.target;
    dropping = true;
    try {
      final files = await FilePicker.pickFiles(
        type: exts == null ? FileType.any : FileType.custom,
        allowedExtensions: exts?.toList(),
      );
      if (!available ||
          route != widget.route ||
          session != widget.api.token ||
          !view.mounted ||
          surface != view ||
          target != view.widget.target ||
          files.isEmpty) {
        return;
      }
      await view.widget.receive?.call(files);
    } catch (e) {
      if (mounted) {
        notice(context, reason(e));
      }
    } finally {
      dropping = false;
    }
  }

  Future<void> commands() async {
    if (!available || dropping) {
      return;
    }
    final token = widget.api.token, route = widget.route;
    final source = surface, pane = activeRoute;
    final prefs = widget.api.preferences.value;
    final tabs = source?.widget.tabs;
    final actions =
        <({String title, String detail, Widget icon, VoidCallback run})>[
          (
            title: 'Mini apps',
            detail: 'Ctrl+M',
            icon: const Icon(Icons.picture_in_picture_alt_outlined),
            run: miniApps,
          ),
          (
            title: 'Personal environments',
            detail: 'Save or switch layouts',
            icon: const Icon(Icons.space_dashboard_outlined),
            run: () => context
                .findAncestorStateOfType<_SessionState>()
                ?.pair
                .choose(context),
          ),
          (
            title: 'Quick capture',
            detail: 'Ctrl+Shift+Space',
            icon: const Icon(Icons.add_circle_outline),
            run: () => unawaited(_quickCapture(context, widget.api)),
          ),
          (
            title: 'Open in a separate window',
            detail: 'Ctrl+Shift+D',
            icon: const Icon(Icons.open_in_new),
            run: () => context
                .findAncestorStateOfType<_SessionState>()
                ?.pair
                .detach(_spaceName(activeRoute)),
          ),
          (
            title: 'Workspaces',
            detail: 'Ctrl+Shift+W',
            icon: const Icon(Icons.vertical_split_outlined),
            run: () => context
                .findAncestorStateOfType<_SessionState>()
                ?.pair
                .choose(context),
          ),
          if (tabs != null)
            for (final (i, tab) in tabs.destinations.indexed)
              if (tab is NavigationDestination && tab.enabled)
                (
                  title: tab.label,
                  detail: i == tabs.selectedIndex
                      ? 'Current section'
                      : 'This app',
                  icon: tab.icon,
                  run: () {
                    if (surface == source) {
                      tabs.onDestinationSelected?.call(i);
                    }
                  },
                ),
          if (source?.widget.receive != null)
            (
              title: 'Add files to ${source!.widget.target}',
              detail: 'Ctrl+O',
              icon: const Icon(Icons.file_open_outlined),
              run: addFiles,
            ),
          if (_apps(prefs).contains('shield'))
            (
              title: 'Mesh chat',
              detail: 'Shield',
              icon: const Icon(Icons.forum_outlined),
              run: () => widget.launch('mesh/chat'),
            ),
          for (final fav in [true, false])
            for (final app in _visibleApps(prefs, '', fav))
              (
                title: _appLabels[app]!,
                detail: fav ? 'Favorite' : 'Open app',
                icon: appIcon(app),
                run: () => widget.launch(app),
              ),
          (
            title: 'Import LifeOS package',
            detail: 'Ctrl+I',
            icon: const Icon(Icons.archive_outlined),
            run: packages,
          ),
          (
            title: 'LifeOS Home',
            detail: 'Ctrl+Home',
            icon: const Icon(Icons.home_outlined),
            run: () => widget.launch('launcher'),
          ),
          (
            title: 'Settings',
            detail: 'Ctrl+,',
            icon: const Icon(Icons.settings_outlined),
            run: () => widget.launch('settings'),
          ),
          (
            title: 'Keyboard shortcuts',
            detail: 'Ctrl+/',
            icon: const Icon(Icons.keyboard_outlined),
            run: shortcuts,
          ),
        ];
    final action = await showDialog<VoidCallback>(
      context: context,
      builder: (_) => _DeskCommands(
        actions,
        (q) => _suggestCommand(context, widget.api, q),
      ),
    );
    if (action != null &&
        available &&
        widget.api.token == token &&
        widget.route == route &&
        pane == activeRoute) {
      action();
    }
  }

  void shortcuts() {
    if (!available) {
      return;
    }
    final view = surface;
    showShortcuts(
      context,
      view?.widget.receive == null ? null : view!.widget.target,
    );
  }

  static void showShortcuts(BuildContext context, [String? dropTarget]) {
    final items = {
      'Ctrl+M': 'Mini apps',
      if (_display['desktopShortcut'] != 'off')
        (_display['desktopShortcut'] == 'shift' ? 'Ctrl+Shift+K' : 'Ctrl+K'):
            'Search LifeOS and switch apps',
      'Ctrl+Shift+H': 'Hide the screen for a presentation',
      'Ctrl+Shift+W': 'Manage workspaces',
      'Ctrl+Shift+D': 'Detach or dock the active app',
      'F6': 'Focus the next app in this workspace',
      'Ctrl+P': 'Find commands and sections',
      'Ctrl+B': 'Toggle sidebar',
      'Ctrl+Shift+B': 'Focus the active app or restore navigation',
      'Ctrl+Page Up / Down': 'Previous or next section',
      'Ctrl+Home': 'LifeOS Home',
      'Ctrl+,': 'Settings',
      'Ctrl+T': 'Open a new tab on Home',
      'Ctrl+W': 'Close tab or quit on the last tab',
      'Ctrl+Tab / Ctrl+Shift+Tab': 'Next or previous tab',
      'Ctrl+1–9': 'Go to a section',
      'Ctrl+O': dropTarget == null
          ? 'Open package importer'
          : 'Choose files for $dropTarget',
      'Ctrl+I': 'Import LifeOS packages',
      'Ctrl+/': 'Keyboard shortcuts',
    };
    showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Keyboard shortcuts'),
        content: SizedBox(
          width: 410,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (final i in items.entries)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 6),
                    child: Row(
                      children: [
                        Expanded(child: Text(i.value)),
                        const SizedBox(width: 12),
                        DecoratedBox(
                          decoration: BoxDecoration(
                            color: Theme.of(ctx)
                                .colorScheme
                                .surfaceContainerHighest,
                            borderRadius: BorderRadius.circular(8),
                          ),
                          child: Padding(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 5,
                            ),
                            child: Text(
                              i.key,
                              style: const TextStyle(
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                if (dropTarget != null)
                  const Padding(
                    padding: EdgeInsets.only(top: 14),
                    child: Text(
                      'You can also drop files here from Explorer. Review the selection before adding them.',
                    ),
                  ),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(),
            child: const Text('Done'),
          ),
        ],
      ),
    );
  }

  @override
  void initState() {
    super.initState();
    _layout();
    widget.api.preferences.addListener(_layout);
    drop.setMethodCallHandler(onDrop);
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.pointerRouter.addGlobalRoute(_pointer);
    FocusManager.instance.addEarlyKeyEventHandler(shortcut);
  }

  @override
  void didUpdateWidget(_DesktopShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.route != widget.route) {
      _ShortcutHintState.dismiss();
      _activePane = null;
    }
  }

  // The focus node can still belong to a previously active pane after
  // resizing, minimizing or closing a dialog. Resolve sections at key time.
  bool sectionShortcut(LogicalKeyboardKey key, bool shift) {
    const digits = [
      LogicalKeyboardKey.digit1,
      LogicalKeyboardKey.digit2,
      LogicalKeyboardKey.digit3,
      LogicalKeyboardKey.digit4,
      LogicalKeyboardKey.digit5,
      LogicalKeyboardKey.digit6,
      LogicalKeyboardKey.digit7,
      LogicalKeyboardKey.digit8,
      LogicalKeyboardKey.digit9,
    ];
    final digit = digits.indexOf(key);
    if (key != LogicalKeyboardKey.tab && (digit < 0 || shift)) {
      return false;
    }
    final tabs = surface?.widget.tabs;
    if (tabs == null || !_desktopSections.contains(activeRoute)) {
      return false;
    }
    final count = tabs.destinations.length;
    for (var step = 1; step < count; step++) {
      final index = digit >= 0
          ? digit
          : (tabs.selectedIndex + (shift ? -step : step)) % count;
      if (index >= count) {
        return false;
      }
      final destination = tabs.destinations[index];
      if (destination is NavigationDestination && destination.enabled) {
        tabs.onDestinationSelected?.call(index);
        return true;
      }
      if (digit >= 0) {
        return false;
      }
    }
    return false;
  }

  // Closing a search field or replacing a PIN screen can leave focus on
  // the route above the shell. Keep app shortcuts available on that route.
  KeyEventResult shortcut(KeyEvent event) {
    if (event is KeyDownEvent) {
      _ShortcutHintState.keyboardFocus =
          event.logicalKey == LogicalKeyboardKey.tab;
      final dismissed = _ShortcutHintState.dismiss();
      if (dismissed && event.logicalKey == LogicalKeyboardKey.escape) {
        return KeyEventResult.handled;
      }
    }
    final keys = HardwareKeyboard.instance;
    if (available &&
        event is KeyDownEvent &&
        keys.isControlPressed &&
        !keys.isAltPressed &&
        !keys.isMetaPressed) {
      final session = context.findAncestorStateOfType<_SessionState>();
      if (session != null && session.canUseTabs) {
        if (!keys.isShiftPressed &&
            event.logicalKey == LogicalKeyboardKey.keyT) {
          session.openTab();
          return KeyEventResult.handled;
        }
        if (!keys.isShiftPressed &&
            event.logicalKey == LogicalKeyboardKey.keyW) {
          session.closeTab(session.tabs.current);
          return KeyEventResult.handled;
        }
        if (event.logicalKey == LogicalKeyboardKey.tab &&
            session.tabs.items.length > 1) {
          session.activateTab(
            session.tabs.neighbor(keys.isShiftPressed ? -1 : 1),
          );
          return KeyEventResult.handled;
        }
      }
    }
    if (available &&
        event is KeyDownEvent &&
        keys.isControlPressed &&
        keys.isShiftPressed) {
      if (event.logicalKey == LogicalKeyboardKey.keyD) {
        final pair = context.findAncestorStateOfType<_SessionState>()?.pair;
        if (pair != null) {
          final id =
              pair.detached.entries
                  .where((e) => e.value.activated)
                  .firstOrNull
                  ?.key ??
              _spaceName(activeRoute);
          if (pair.detached.containsKey(id)) {
            pair.dock(id);
          } else {
            pair.detach(id);
          }
        }
        return KeyEventResult.handled;
      }
      if (event.logicalKey == LogicalKeyboardKey.keyB &&
          _desktopSections.contains(activeRoute) &&
          surface?.widget.tabs != null) {
        toggleFocus(activeRoute);
        return KeyEventResult.handled;
      }
      if (event.logicalKey == LogicalKeyboardKey.space) {
        unawaited(_quickCapture(context, widget.api));
        return KeyEventResult.handled;
      }
      if (event.logicalKey == LogicalKeyboardKey.keyW) {
        context.findAncestorStateOfType<_SessionState>()?.pair.choose(context);
        return KeyEventResult.handled;
      }
    }
    if (available &&
        event is KeyDownEvent &&
        keys.isControlPressed &&
        keys.isShiftPressed &&
        event.logicalKey == LogicalKeyboardKey.keyH) {
      context.findAncestorStateOfType<_SessionState>()?.pair.dockAll();
      unawaited(_companion.veil(true));
      unawaited(
        showGeneralDialog<void>(
          context: context,
          barrierDismissible: false,
          barrierColor: const Color(0xff101722),
          transitionDuration: Duration.zero,
          pageBuilder: (c, _, _) => Scaffold(
            backgroundColor: const Color(0xff101722),
            body: Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.visibility_off_outlined, size: 42, color: mint),
                  gap(),
                  Text('Presentation mode', style: headline),
                  gap(),
                  TextButton(
                    onPressed: () => Navigator.pop(c),
                    child: const Text('Show LifeOS'),
                  ),
                ],
              ),
            ),
          ),
        ).whenComplete(() => _companion.veil(false)),
      );
      return KeyEventResult.handled;
    }
    if (!mounted ||
        _cinemaCompact.value ||
        const {
          'recheck',
          'disabled',
          'device',
          'unlock',
        }.contains(widget.route) ||
        event is! KeyDownEvent ||
        !keys.isControlPressed ||
        (keys.isShiftPressed &&
            event.logicalKey != LogicalKeyboardKey.tab &&
            !(event.logicalKey == LogicalKeyboardKey.keyK &&
                widget.api.preferences.value['desktopShortcut'] == 'shift')) ||
        keys.isAltPressed ||
        keys.isMetaPressed ||
        FocusManager.instance.primaryFocus?.context
                ?.findAncestorWidgetOfExactType<EditableText>() !=
            null ||
        ModalRoute.of(context)?.isCurrent != true) {
      return KeyEventResult.ignored;
    }
    if ((event.logicalKey == LogicalKeyboardKey.pageUp ||
            event.logicalKey == LogicalKeyboardKey.pageDown) &&
        sectionShortcut(
          LogicalKeyboardKey.tab,
          event.logicalKey == LogicalKeyboardKey.pageUp,
        )) {
      return KeyEventResult.handled;
    }
    if (sectionShortcut(event.logicalKey, keys.isShiftPressed)) {
      return KeyEventResult.handled;
    }
    switch (event.logicalKey) {
      case LogicalKeyboardKey.keyM:
        miniApps();
      case LogicalKeyboardKey.slash:
        shortcuts();
      case LogicalKeyboardKey.keyO:
        unawaited(addFiles());
      case LogicalKeyboardKey.keyI:
        packages();
      case LogicalKeyboardKey.keyP:
        unawaited(commands());
      case LogicalKeyboardKey.keyK:
        final choice = widget.api.preferences.value['desktopShortcut'];
        if (choice == 'off' || (choice == 'shift') != keys.isShiftPressed) {
          return KeyEventResult.ignored;
        }
        widget.api.openLibrary?.call();
      case LogicalKeyboardKey.keyB:
        if (focusFor(activeRoute).value) {
          toggleFocus(activeRoute);
          return KeyEventResult.handled;
        }
        final rail = railFor(activeRoute);
        rail.value = !rail.value;
      case LogicalKeyboardKey.comma:
        widget.launch('settings');
      case LogicalKeyboardKey.home:
        widget.launch('launcher');
      default:
        return KeyEventResult.ignored;
    }
    return KeyEventResult.handled;
  }

  @override
  void dispose() {
    FocusManager.instance.removeEarlyKeyEventHandler(shortcut);
    _ShortcutHintState.dismiss();
    WidgetsBinding.instance.removeObserver(this);
    WidgetsBinding.instance.pointerRouter.removeGlobalRoute(_pointer);
    _mouse.cancel();
    drop.setMethodCallHandler(null);
    widget.api.preferences.removeListener(_layout);
    for (final timer in _widthTimers.values) {
      timer.cancel();
    }
    for (final value in [..._sizes.values, ..._focused.values]) {
      value.dispose();
    }
    for (final rail in _rails.values) {
      rail.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final session = context.findAncestorStateOfType<_SessionState>();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (session != null)
          ValueListenableBuilder<bool>(
            valueListenable: _cinemaCompact,
            builder: (_, compact, _) => compact || !session.canUseTabs
                ? const SizedBox.shrink()
                : DesktopTabStrip(
                    tabs: session.tabs,
                    onNew: session.openTab,
                    onSelect: session.activateTab,
                    onClose: session.closeTab,
                  ),
          ),
        Expanded(child: widget.child),
      ],
    );
  }
}

// Animate the live subtree in place so a route change never clones a player
// or leaves a snapshot of private content behind.
class _WorkspaceArrival extends StatefulWidget {
  const _WorkspaceArrival({required this.identity, required this.child});
  final Object identity;
  final Widget child;
  @override
  State<_WorkspaceArrival> createState() => _ArrivalState();
}

class _ArrivalState extends State<_WorkspaceArrival>
    with SingleTickerProviderStateMixin {
  late final controller = AnimationController(
    vsync: this,
    duration: _prefMotion(200),
  );
  late final curve = controller.drive(CurveTween(curve: Curves.easeOutCubic));
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    controller.duration = _prefMotion(windowsClient ? 155 : 180);
    final reduced = LifeSurfaces.motion(context) == Duration.zero;
    if (reduced && controller.isAnimating) {
      controller.value = 1;
    }
  }

  @override
  void initState() {
    super.initState();
    controller.value = 1;
  }

  double direction = 1;

  @override
  void didUpdateWidget(_WorkspaceArrival old) {
    super.didUpdateWidget(old);
    if (old.identity != widget.identity) {
      direction =
          old.identity is int &&
              widget.identity is int &&
              (old.identity as int) > (widget.identity as int)
          ? -1
          : 1;
      if (LifeSurfaces.motion(context).inMilliseconds == 0) {
        controller.value = 1;
      } else {
        controller.forward(from: 0);
      }
    }
  }

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // Never replace the live child when reduced motion changes. Moving
    // the layer avoids an offscreen opacity pass on an entire desktop pane.
    return AnimatedBuilder(
      animation: curve,
      child: widget.child,
      builder: (_, child) => Transform.translate(
        offset: Offset(
          direction * (windowsClient ? 7 : 12) * (1 - curve.value),
          0,
        ),
        child: child,
      ),
    );
  }
}

const _financeGroups = {
  'Workspace': {
    'Overview': Icons.space_dashboard_outlined,
    'Accounts': Icons.account_balance_wallet_outlined,
    'Activity': Icons.swap_horiz_rounded,
    'Journal': Icons.menu_book_outlined,
  },
  'Planning': {
    'Budgets': Icons.pie_chart_outline,
    'Savings goals': Icons.flag_outlined,
    'Recurring': Icons.calendar_month_outlined,
    'Reports': Icons.insert_chart_outlined_rounded,
  },
  'Portfolio': {
    'Investments': Icons.trending_up_rounded,
    'Markets': Icons.candlestick_chart_outlined,
    'Exchange rates': Icons.currency_exchange,
  },
  'Manage': {
    'Documents': Icons.folder_outlined,
    'More': Icons.more_horiz_rounded,
  },
};

NavigationBar _financeNavigation(String page, ValueChanged<String> open) {
  final items = {for (final group in _financeGroups.values) ...group};
  final names = items.keys.toList();
  return NavigationBar(
    selectedIndex: names.indexOf(items.containsKey(page) ? page : 'More'),
    onDestinationSelected: (i) => open(names[i]),
    destinations: [
      for (final item in items.entries)
        NavigationDestination(label: item.key, icon: Icon(item.value)),
    ],
  );
}

Widget workspacePage({
  String? workspace,
  bool reading = false,
  bool hideRail = false,
  String? desktopTitle,
  required PreferredSizeWidget? appBar,
  required Widget body,
  required Widget? bottomNavigationBar,
  Future<void> Function(List<PlatformFile>)? onDrop,
  String dropTarget = 'library',
  Set<String>? dropExtensions,
  Color? backgroundColor,
}) {
  final dock = bottomNavigationBar;
  final nav = dock is _Dock ? dock.navigation : null;
  final tabs = nav is NavigationBar ? nav : null;
  final destinations =
      tabs?.destinations.whereType<NavigationDestination>().toList() ?? [];
  final useRail =
      windowsClient &&
      tabs != null &&
      destinations.length == tabs.destinations.length;
  final backdrop = workspace == null
      ? body
      : WorkspaceArt(app: workspace, quiet: reading, child: body);
  final content = windowsClient
      ? _DeskSurface(
          tabs: tabs,
          target: dropTarget,
          extensions: dropExtensions,
          receive: onDrop,
          child: backdrop,
        )
      : backdrop;
  final page = Scaffold(
    backgroundColor: backgroundColor,
    appBar: appBar,
    bottomNavigationBar: useRail ? null : dock,
    body: tabs == null
        ? content
        : _WorkspaceArrival(identity: tabs.selectedIndex, child: content),
  );
  PreferredSizeWidget? paneBar(String id) {
    final bar = appBar;
    if (bar is! AppBar) {
      return bar;
    }
    final label = _appLabels[id] ?? id;
    final original = bar.title;
    final repeated =
        original is Text &&
            [label, _t(label), 'Academy'].contains(original.data) ||
        original is Row &&
            const {'daily', 'health', 'shield', 'hobbies'}.contains(id);
    if (!repeated &&
        desktopTitle == null &&
        !(id == 'cinema' && original is LayoutBuilder)) {
      return bar;
    }
    final destination = tabs == null
        ? ''
        : destinations.elementAtOrNull(tabs.selectedIndex)?.label ?? '';
    final name = desktopTitle ?? destination;
    return AppBar(
      key: bar.key,
      leading: bar.leading,
      automaticallyImplyLeading: bar.automaticallyImplyLeading,
      title: name.isEmpty || name == label || name == _t(label)
          ? null
          : Text(name, maxLines: 1, overflow: TextOverflow.ellipsis),
      actions: bar.actions,
      flexibleSpace: bar.flexibleSpace,
      bottom: bar.bottom,
      backgroundColor: bar.backgroundColor,
      foregroundColor: bar.foregroundColor,
      elevation: bar.elevation,
      scrolledUnderElevation: bar.scrolledUnderElevation,
      surfaceTintColor: bar.surfaceTintColor,
      shadowColor: bar.shadowColor,
      iconTheme: bar.iconTheme,
      actionsIconTheme: bar.actionsIconTheme,
      centerTitle: bar.centerTitle,
      titleSpacing: bar.titleSpacing,
      toolbarHeight: bar.toolbarHeight,
      titleTextStyle: bar.titleTextStyle,
      leadingWidth: bar.leadingWidth,
      systemOverlayStyle: bar.systemOverlayStyle,
    );
  }

  if (!useRail && (!windowsClient || dock == null || hideRail)) {
    return page;
  }
  return Builder(
    builder: (context) {
      final desktop = context.findAncestorStateOfType<_DesktopState>();
      final route = _restoredApp(
        _WorkPane.of(context)?.route ?? desktop?.widget.route ?? '',
      );
      if (desktop == null || !_desktopSections.contains(route) && !useRail) {
        return Scaffold(
          appBar: appBar,
          body: content,
          backgroundColor: backgroundColor,
          bottomNavigationBar: dock,
        );
      }
      final id = _spaceName(route);
      final accent = _appInfo.containsKey(id) && !_light ? _appColor(id) : mint;
      final tint = _light ? const Color(0xfff9fbfd) : const Color(0xff10151e);
      final rail = desktop.railFor(id == 'shield' ? id : route);
      final width = desktop.sizeFor(id == 'shield' ? id : route),
          focus = desktop.focusFor(route);
      return ListenableBuilder(
        listenable: Listenable.merge([rail, width, focus]),
        builder: (context, _) {
          final child = focus.value || hideRail
              ? page
              : Scaffold(
                  appBar: paneBar(id),
                  backgroundColor: backgroundColor,
                  body: useRail
                      ? _WorkspaceArrival(
                          identity: tabs.selectedIndex,
                          child: content,
                        )
                      : content,
                );
          final small = rail.value;
          final custom = width.value > 0;
          final actual = custom
              ? width.value
              : ((_display['railWidth'] as num?)?.toDouble() ?? 252).clamp(
                  208.0,
                  360.0,
                );
          final size = MediaQuery.sizeOf(context);
          final motion = LifeSurfaces.motion(context) != Duration.zero;
          final layout = NativeLayout.of(context, size.width);
          final roomy = desktop.roomy(Size(layout.effectiveWidth, size.height));
          final expanded = !small && roomy;
          final narrow = layout.effectiveWidth < 560;
          final duration = motion && roomy ? _prefMotion(230) : Duration.zero;
          return Row(
            children: [
              if (hideRail || focus.value)
                const SizedBox.shrink()
              else
                AnimatedContainer(
                  duration: custom ? Duration.zero : duration,
                  curve: Curves.easeOutCubic,
                  width: expanded
                      ? actual
                      : narrow
                      ? 58
                      : 76,
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      stops: const [0, .36, 1],
                      colors: [
                        Color.alphaBlend(
                          accent.withValues(alpha: _light ? .11 : .14),
                          tint,
                        ),
                        tint,
                        Color.alphaBlend(blue.withValues(alpha: .055), tint),
                      ],
                    ),
                    border: Border(
                      right: BorderSide(color: edge.withValues(alpha: .75)),
                    ),
                  ),
                  child: Material(
                    type: MaterialType.transparency,
                    child: SafeArea(
                      child: LayoutBuilder(
                        builder: (context, box) {
                          final wide = box.maxWidth >= 205 && expanded;
                          Widget entry(
                            String title,
                            Widget icon,
                            VoidCallback? action, {
                            bool selected = false,
                            String? shortcut,
                          }) => _DesktopLink(
                            title: title,
                            icon: icon,
                            action: action,
                            selected: selected,
                            wide: wide,
                            accent: accent,
                            shortcut: shortcut,
                          );
                          Widget group(String title) => wide
                              ? Padding(
                                  padding: const EdgeInsets.fromLTRB(
                                    14,
                                    22,
                                    10,
                                    9,
                                  ),
                                  child: Text(
                                    title.toUpperCase(),
                                    style: TextStyle(
                                      fontFamily: 'Segoe UI',
                                      color: dim,
                                      letterSpacing: 1.65,
                                      fontSize: 10,
                                      fontWeight: FontWeight.w700,
                                    ),
                                  ),
                                )
                              : Divider(
                                  height: 22,
                                  indent: 12,
                                  endIndent: 12,
                                  color: edge,
                                );
                          final switcher = entry(
                            'Switch apps',
                            const Icon(Icons.grid_view_rounded),
                            desktop.widget.api.openLibrary,
                            shortcut: 'Ctrl+K',
                          );
                          final heading = Padding(
                            padding: EdgeInsets.symmetric(
                              vertical: wide ? 18 : 10,
                              horizontal: wide ? 6 : 0,
                            ),
                            child: Row(
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: [
                                Semantics(
                                  label: wide ? null : _t(_appLabels[id] ?? id),
                                  image: true,
                                  child: appIcon(
                                    id,
                                    size: wide
                                        ? 41
                                        : narrow
                                        ? 30
                                        : 34,
                                  ),
                                ),
                                if (wide) ...[
                                  gapX(12),
                                  Expanded(
                                    child: Text(
                                      _t(_appLabels[id] ?? id),
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontWeight: FontWeight.w800,
                                        fontSize: 18,
                                        letterSpacing: -.4,
                                      ),
                                    ),
                                  ),
                                  IconButton(
                                    constraints: const BoxConstraints.tightFor(
                                      width: 32,
                                      height: 36,
                                    ),
                                    padding: EdgeInsets.zero,
                                    tooltip: 'Collapse sidebar',
                                    onPressed: () => rail.value = true,
                                    icon: Icon(
                                      Icons.menu_open_rounded,
                                      size: 20,
                                      color: dim,
                                    ),
                                  ),
                                ],
                              ],
                            ),
                          );
                          final top = <Widget>[
                            heading,
                            if (roomy && !wide)
                              IconButton(
                                tooltip: 'Expand sidebar',
                                onPressed: () => rail.value = false,
                                icon: Icon(
                                  Icons.menu_rounded,
                                  size: 21,
                                  color: dim,
                                ),
                              ),
                            switcher,
                            entry(
                              'Quick actions',
                              const Icon(Icons.manage_search_rounded),
                              desktop.commands,
                              shortcut: 'Ctrl+P',
                            ),
                          ];
                          final sections = <Widget>[
                            for (final (i, d) in destinations.indexed) ...[
                              if (id == 'finance') ...[
                                for (final item in _financeGroups.entries)
                                  if (item.value.keys.first == d.label)
                                    group(item.key),
                              ] else if (i == 0)
                                group('Browse'),
                              entry(
                                d.label,
                                tabs?.selectedIndex == i
                                    ? d.selectedIcon ?? d.icon
                                    : d.icon,
                                d.enabled
                                    ? () => tabs?.onDestinationSelected?.call(i)
                                    : null,
                                selected: tabs?.selectedIndex == i,
                                shortcut: i < 9 ? 'Ctrl+${i + 1}' : null,
                              ),
                            ],
                          ];
                          return Padding(
                            padding: EdgeInsets.symmetric(
                              horizontal: wide
                                  ? 14
                                  : narrow
                                  ? 6
                                  : 10,
                            ),
                            child: box.maxHeight < 615
                                ? ListView(
                                    primary: false,
                                    children: [...top, ...sections],
                                  )
                                : Column(
                                    children: [
                                      ...top,
                                      Expanded(
                                        child: ListView(
                                          primary: false,
                                          padding: const EdgeInsets.only(
                                            bottom: 16,
                                          ),
                                          children: sections,
                                        ),
                                      ),
                                    ],
                                  ),
                          );
                        },
                      ),
                    ),
                  ),
                ),
              if (!hideRail && !focus.value && roomy)
                _RailGrip(
                  size: width,
                  rail: rail,
                  current: expanded ? actual : 76,
                  color: accent,
                ),
              if (focus.value && !hideRail)
                SizedBox(
                  width: 26,
                  child: Align(
                    alignment: Alignment.topCenter,
                    child: IconButton(
                      padding: EdgeInsets.zero,
                      tooltip: 'Restore navigation · Ctrl+Shift+B',
                      onPressed: () => desktop.toggleFocus(route),
                      icon: const Icon(Icons.last_page_rounded, size: 18),
                    ),
                  ),
                ),
              Expanded(
                child: LayoutBuilder(
                  builder: (context, box) => MediaQuery(
                    data: MediaQuery.of(context).copyWith(size: box.biggest),
                    child: child,
                  ),
                ),
              ),
            ],
          );
        },
      );
    },
  );
}

class _RailGrip extends StatefulWidget {
  const _RailGrip({
    required this.size,
    required this.rail,
    required this.color,
    required this.current,
  });
  final ValueNotifier<double> size;
  final ValueNotifier<bool> rail;
  final Color color;
  final double current;
  @override
  State<_RailGrip> createState() => _RailGripState();
}

class _RailGripState extends State<_RailGrip> {
  @override
  Widget build(BuildContext context) => PaneDivider(
    value: widget.current,
    minimum: 76,
    maximum: 360,
    label: 'Resize sidebar',
    changed: (v) {
      widget.size.value = v.clamp(208.0, 360.0);
      widget.rail.value = widget.current == 76 ? v <= 76 : v < 160;
    },
    finished: () {},
    reset: () {
      widget.size.value = 0;
      widget.rail.value = false;
    },
  );
}

// One shared overlay owns every sidebar hint. Clear pending timers too, so
// Escape cannot be followed by a previously scheduled tooltip reappearing.
class DesktopShortcutHint extends StatefulWidget {
  static bool dismiss() => _ShortcutHintState.dismiss();
  const DesktopShortcutHint({
    super.key,
    required this.message,
    required this.child,
  });
  final String message;
  final Widget child;
  @override
  State<DesktopShortcutHint> createState() => _ShortcutHintState();
}

class _ShortcutHintState extends State<DesktopShortcutHint> {
  static _ShortcutHintState? active;
  static bool keyboardFocus = false;
  Timer? delay;
  OverlayEntry? overlay;
  static bool dismiss() {
    final current = active;
    if (current == null) {
      return false;
    }
    active = null;
    current.delay?.cancel();
    final entry = current.overlay;
    current.overlay = null;
    entry?.remove();
    entry?.dispose();
    return entry != null;
  }

  void hide() {
    if (active == this) {
      dismiss();
    }
  }

  void show() {
    dismiss();
    if (widget.message.isEmpty) {
      return;
    }
    active = this;
    delay = Timer(const Duration(milliseconds: 530), () {
      if (!mounted ||
          active != this ||
          ModalRoute.of(context)?.isCurrent != true ||
          !TickerMode.valuesOf(context).enabled) {
        return;
      }
      final target = context.findRenderObject();
      final host = Overlay.maybeOf(context);
      final box = host?.context.findRenderObject();
      if (host == null ||
          box is! RenderBox ||
          target is! RenderBox ||
          !target.attached ||
          !target.hasSize ||
          !box.hasSize) {
        return;
      }
      final edge = target.localToGlobal(
        Offset(target.size.width + 8, 4),
        ancestor: box,
      );
      if (!edge.isFinite) {
        return;
      }
      final message = widget.message;
      final entry = OverlayEntry(
        builder: (ctx) => Positioned(
          left: edge.dx
              .clamp(4.0, math.max(4.0, box.size.width - 224.0))
              .toDouble(),
          top: edge.dy
              .clamp(4.0, math.max(4.0, box.size.height - 60.0))
              .toDouble(),
          child: IgnorePointer(
            child: Material(
              elevation: 5,
              color: const Color(0xff263449),
              borderRadius: BorderRadius.circular(10),
              child: Container(
                constraints: const BoxConstraints(maxWidth: 212),
                padding: const EdgeInsets.symmetric(
                  vertical: 8,
                  horizontal: 12,
                ),
                child: Text(
                  message,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(color: Colors.white, fontSize: 13),
                ),
              ),
            ),
          ),
        ),
      );
      overlay = entry;
      host.insert(entry);
      delay = Timer(const Duration(seconds: 4), hide);
    });
  }

  @override
  void didUpdateWidget(DesktopShortcutHint old) {
    super.didUpdateWidget(old);
    if (widget.message != old.message) {
      hide();
    }
  }

  @override
  void deactivate() {
    hide();
    super.deactivate();
  }

  @override
  Widget build(BuildContext context) => Focus(
    canRequestFocus: false,
    skipTraversal: true,
    onFocusChange: (focused) {
      if (!focused) {
        hide();
      } else if (keyboardFocus &&
          FocusManager.instance.highlightMode ==
              FocusHighlightMode.traditional &&
          !HardwareKeyboard.instance.isControlPressed) {
        show();
      }
    },
    child: MouseRegion(
      onEnter: (_) => show(),
      onExit: (_) => hide(),
      child: widget.child,
    ),
  );
}

class _DesktopLink extends StatefulWidget {
  const _DesktopLink({
    required this.title,
    required this.icon,
    required this.action,
    required this.selected,
    required this.wide,
    required this.accent,
    this.shortcut,
  });
  final String title;
  final Widget icon;
  final VoidCallback? action;
  final bool selected, wide;
  final Color accent;
  final String? shortcut;
  @override
  State<_DesktopLink> createState() => _DesktopLinkState();
}

class _DesktopLinkState extends State<_DesktopLink> {
  bool hover = false, focused = false;
  Future<void> contextMenu([TapDownDetails? event]) async {
    final desktop = context.findAncestorStateOfType<_DesktopState>();
    if (desktop == null) {
      return;
    }
    final route =
        context.getInheritedWidgetOfExactType<_WorkPane>()?.route ??
        desktop.widget.route;
    final rail = desktop.railFor(route);
    bool current() =>
        mounted && desktop.mounted && desktop.activeRoute == route;
    await showNativeActions(context, [
      NativeAction(
        widget.title,
        Icons.open_in_new,
        () => widget.action?.call(),
        allowed: () => current() && widget.action != null,
        hint: widget.shortcut,
      ),
      NativeAction(
        rail.value ? 'Expand sidebar' : 'Collapse sidebar',
        Icons.view_sidebar_outlined,
        () => rail.value = !rail.value,
        allowed: () => current() && desktop.roomy(MediaQuery.sizeOf(context)),
      ),
      NativeAction(
        'Focus this app',
        Icons.fullscreen,
        () => desktop.toggleFocus(route),
        allowed: current,
      ),
      NativeAction(
        'Switch apps',
        Icons.apps,
        () => desktop.widget.api.openLibrary?.call(),
        allowed: current,
      ),
    ], at: event?.globalPosition);
  }

  @override
  Widget build(BuildContext context) {
    final active = widget.selected;
    final accent = widget.accent;
    final color = active
        ? accent
        : hover || focused
        ? fg
        : dim;
    final outlined = widget.shortcut != null && widget.title == 'Switch apps';
    final dur = MediaQuery.disableAnimationsOf(context)
        ? Duration.zero
        : _prefMotion(120);
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.contextMenu): () =>
            contextMenu(),
        const SingleActivator(LogicalKeyboardKey.f10, shift: true): () =>
            contextMenu(),
      },
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: DesktopShortcutHint(
          message: widget.shortcut != null
              ? '${widget.title} · ${widget.shortcut}'
              : widget.wide
              ? ''
              : widget.title,
          child: Semantics(
            selected: active,
            button: true,
            label: widget.wide ? null : widget.title,
            child: AnimatedContainer(
              duration: dur,
              curve: Curves.easeOut,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(12),
                border: Border.all(
                  color: focused
                      ? LifeSurfaces.of(context).focus
                      : active
                      ? accent.withValues(alpha: .24)
                      : outlined
                      ? edge
                      : Colors.transparent,
                ),
                gradient: LinearGradient(
                  colors: [
                    accent.withValues(
                      alpha: active
                          ? .21
                          : hover
                          ? .105
                          : outlined
                          ? .04
                          : 0,
                    ),
                    accent.withValues(
                      alpha: active
                          ? .065
                          : hover
                          ? .055
                          : 0,
                    ),
                  ],
                ),
              ),
              child: Material(
                type: MaterialType.transparency,
                child: InkWell(
                  onTap: widget.action,
                  onSecondaryTapDown: contextMenu,
                  onHover: (v) => setState(() => hover = v),
                  onFocusChange: (v) => setState(() => focused = v),
                  borderRadius: BorderRadius.circular(12),
                  hoverColor: Colors.transparent,
                  focusColor: accent.withValues(alpha: .14),
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(minHeight: 43),
                    child: Row(
                      mainAxisAlignment: widget.wide
                          ? MainAxisAlignment.start
                          : MainAxisAlignment.center,
                      children: [
                        if (widget.wide)
                          AnimatedContainer(
                            duration: dur,
                            width: 3,
                            height: active ? 18 : 0,
                            margin: const EdgeInsets.only(right: 10),
                            decoration: BoxDecoration(
                              color: accent,
                              borderRadius: BorderRadius.circular(5),
                            ),
                          ),
                        IconTheme(
                          data: IconThemeData(color: color, size: 20),
                          child: widget.icon,
                        ),
                        if (widget.wide) ...[
                          gapX(13),
                          Expanded(
                            child: Text(
                              widget.title,
                              overflow: TextOverflow.ellipsis,
                              maxLines: 1,
                              style: TextStyle(
                                color: outlined ? fg : color,
                                fontSize: 14,
                                fontWeight: active
                                    ? FontWeight.w700
                                    : FontWeight.w500,
                              ),
                            ),
                          ),
                          if (outlined &&
                              MediaQuery.textScalerOf(context).scale(14) <= 17)
                            Container(
                              padding: const EdgeInsets.symmetric(
                                vertical: 3,
                                horizontal: 6,
                              ),
                              decoration: BoxDecoration(
                                border: Border.all(color: edge),
                                borderRadius: BorderRadius.circular(6),
                              ),
                              child: Text(
                                widget.shortcut!,
                                style: TextStyle(color: dim, fontSize: 10),
                              ),
                            ),
                          gapX(11),
                        ],
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _DeskSurface extends StatefulWidget {
  final NavigationBar? tabs;
  const _DeskSurface({
    this.tabs,
    required this.target,
    required this.receive,
    required this.extensions,
    required this.child,
  });
  final String target;
  final Future<void> Function(List<PlatformFile>)? receive;
  final Set<String>? extensions;
  final Widget child;
  @override
  State<_DeskSurface> createState() => _DeskSurfaceState();
}

class _DeskSurfaceState extends State<_DeskSurface> {
  static final active = <_DeskSurfaceState>{};
  @override
  void initState() {
    super.initState();
    active.add(this);
  }

  @override
  void dispose() {
    active.remove(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final route =
        _WorkPane.of(context)?.route ??
        context.findAncestorStateOfType<_DesktopState>()?.widget.route;
    final max = switch (route) {
      'shield' => 1390.0,
      'toolbox' => 1480.0,
      'hobbies' => 1640.0,
      'projects' => 1810.0,
      _ => double.infinity,
    };
    return LayoutBuilder(
      builder: (ctx, box) {
        final layout = NativeLayout.of(ctx, box.maxWidth);
        final gutter = layout.panes > 1 ? layout.gutter - 16 : 0.0;
        final inset =
            const {'shield', 'toolbox', 'hobbies', 'projects'}.contains(route)
            ? gutter
            : 0.0;
        return Center(
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: max),
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: inset),
              child: MediaQuery(
                data: MediaQuery.of(ctx).copyWith(
                  size: Size(
                    (box.maxWidth.clamp(0.0, max) - 2 * inset),
                    box.maxHeight,
                  ),
                ),
                child: widget.child,
              ),
            ),
          ),
        );
      },
    );
  }
}

// Keyboard navigation never scans the widget tree or indexes private titles.
class _DeskCommands extends StatefulWidget {
  const _DeskCommands(this.items, this.suggest);
  final ({String title, String detail, Widget icon, VoidCallback run})?
  Function(String)
  suggest;
  final List<({String title, String detail, Widget icon, VoidCallback run})>
  items;
  @override
  State<_DeskCommands> createState() => _DeskCommandsState();
}

class _DeskCommandsState extends State<_DeskCommands> {
  final scroll = ScrollController();
  int active = 0;
  String query = '';
  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final suggested = widget.suggest(query.trim());
    final rows = widget.items
        .where(
          (e) => query
              .toLowerCase()
              .split(' ')
              .every(('${e.title} ${e.detail}'.toLowerCase()).contains),
        )
        .toList();
    if (suggested != null) {
      rows.insert(0, suggested);
    }
    void move(int delta) {
      if (rows.isEmpty) {
        return;
      }
      setState(() => active = (active + delta) % rows.length);
      if (scroll.hasClients) {
        final top = active * 60.0;
        final low = scroll.offset,
            high = low + scroll.position.viewportDimension;
        if (top < low || top + 60 > high) {
          scroll.jumpTo(
            (top < low ? top : top + 60 - scroll.position.viewportDimension)
                .clamp(0.0, scroll.position.maxScrollExtent)
                .toDouble(),
          );
        }
      }
    }

    void choose(int i) {
      if (i < rows.length) {
        Navigator.pop(context, rows[i].run);
      }
    }

    return Dialog(
      alignment: const Alignment(0, -.42),
      clipBehavior: Clip.antiAlias,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 620, maxHeight: 525),
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Focus(
                onKeyEvent: (_, event) {
                  if (event is KeyUpEvent) {
                    return KeyEventResult.ignored;
                  }
                  if (event.logicalKey == LogicalKeyboardKey.arrowDown ||
                      event.logicalKey == LogicalKeyboardKey.arrowUp) {
                    move(
                      event.logicalKey == LogicalKeyboardKey.arrowDown ? 1 : -1,
                    );
                    return KeyEventResult.handled;
                  }
                  return KeyEventResult.ignored;
                },
                child: TextField(
                  autofocus: true,
                  decoration: InputDecoration(
                    prefixIcon: const Icon(Icons.search_rounded),
                    labelText: 'Switch apps',
                    hintText: 'Find an app, section or action',
                    suffixIcon: IconButton(
                      tooltip: 'Dismiss',
                      icon: const Icon(Icons.close_rounded),
                      onPressed: () => Navigator.pop(context),
                    ),
                  ),
                  onChanged: (v) {
                    setState(() {
                      query = v.trim();
                      active = 0;
                    });
                    if (scroll.hasClients) {
                      scroll.jumpTo(0);
                    }
                  },
                  onSubmitted: (_) => choose(active),
                ),
              ),
              gap(10),
              if (rows.isEmpty)
                const Padding(
                  padding: EdgeInsets.all(24),
                  child: Text('No matching commands'),
                ),
              Flexible(
                child: ListView.builder(
                  controller: scroll,
                  shrinkWrap: true,
                  itemExtent: 60,
                  itemCount: rows.length,
                  itemBuilder: (_, i) {
                    final item = rows[i];
                    return _IconSurface(
                      selected: i == active,
                      child: ListTile(
                        selected: i == active,
                        selectedTileColor: mint.withValues(alpha: .12),
                        leading: item.icon,
                        title: Text(
                          item.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        trailing: Text(item.detail, style: muted),
                        onTap: () => choose(i),
                      ),
                    );
                  },
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ReviewDesktopFiles extends StatefulWidget {
  const _ReviewDesktopFiles({
    required this.files,
    required this.destination,
    required this.permitted,
    this.allowed,
  });
  final List<PlatformFile> files;
  final String destination;
  final Set<String>? allowed;
  final bool Function() permitted;
  @override
  State<_ReviewDesktopFiles> createState() => _ReviewDesktopFilesState();
}

class _ReviewDesktopFilesState extends State<_ReviewDesktopFiles> {
  final selection = PaneSelection<PlatformFile>();
  late final supported = widget.files
      .where(
        (f) => widget.allowed?.contains(f.extension?.toLowerCase()) ?? true,
      )
      .toList();
  @override
  void initState() {
    super.initState();
    selection.selected.addAll(supported);
  }

  void choose(PlatformFile f, {bool toggle = false}) {
    final keys = HardwareKeyboard.instance;
    setState(
      () => selection.select(
        supported,
        f,
        toggle: toggle || keys.isControlPressed,
        range: keys.isShiftPressed,
      ),
    );
  }

  Future<void> reveal(PlatformFile file) async {
    if (!widget.permitted() || !windowsClient) {
      return;
    }
    try {
      final path = file.path;
      if (path == null ||
          !RegExp(r'^[A-Za-z]:[\\/]').hasMatch(path) ||
          path.substring(2).contains(':') ||
          !await File(path).exists()) {
        throw StateError('Missing file');
      }
      if (!mounted || !widget.permitted()) {
        return;
      }
      final folder = File(path).parent.path;
      await Process.start(
        '${Platform.environment["SystemRoot"]}\\explorer.exe',
        [folder],
        mode: ProcessStartMode.detached,
      );
    } catch (_) {
      if (mounted && widget.permitted()) {
        notice(
          context,
          'This folder could not be opened. Check the file location and permissions.',
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final selected = selection.selected;
    void all() => setState(() => selected.addAll(supported));
    void none() => setState(selection.clear);
    void submit() {
      if (!widget.permitted() || selected.isEmpty) {
        return;
      }
      Navigator.pop(context, supported.where(selected.contains).toList());
    }

    return Dialog(
      insetPadding: const EdgeInsets.all(16),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 660, maxHeight: 510),
        child: PaneActions(
          actions: [
            NativeAction(
              'Select all',
              Icons.select_all,
              all,
              allowed: widget.permitted,
              shortcut: const SingleActivator(
                LogicalKeyboardKey.keyA,
                control: true,
              ),
            ),
            NativeAction(
              'Continue',
              Icons.check,
              submit,
              allowed: widget.permitted,
              available: () => selected.isNotEmpty,
              shortcut: const SingleActivator(
                LogicalKeyboardKey.enter,
                control: true,
              ),
            ),
          ],
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Expanded(
                  child: CustomScrollView(
                    slivers: [
                      SliverToBoxAdapter(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Semantics(
                              header: true,
                              child: Text(
                                'Add to ${widget.destination}?',
                                style: LifeSurfaces.of(context).title,
                              ),
                            ),
                            if (widget.files.length > 1)
                              const Padding(
                                padding: EdgeInsets.symmetric(vertical: 8),
                                child: Text(
                                  'Ctrl selects individual files. Shift selects a range.',
                                ),
                              ),
                            if (supported.length < widget.files.length)
                              Text(
                                '${widget.files.length - supported.length} unsupported files will be skipped.',
                              ),
                            Wrap(
                              children: [
                                TextButton(
                                  onPressed: all,
                                  child: Text(
                                    'Select all (${supported.length})',
                                  ),
                                ),
                                TextButton(
                                  onPressed: none,
                                  child: const Text('Clear selection'),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                      SliverList.builder(
                        itemCount: widget.files.length,
                        itemBuilder: (ctx, i) {
                          final file = widget.files[i],
                              enabled = supported.contains(file);
                          return ListTile(
                            contentPadding: EdgeInsets.zero,
                            selected: selected.contains(file),
                            enabled: enabled,
                            leading: Checkbox(
                              value: selected.contains(file),
                              onChanged: enabled
                                  ? (_) => choose(file, toggle: true)
                                  : null,
                            ),
                            title: Text(
                              file.name,
                              maxLines: 2,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: enabled
                                ? null
                                : const Text('Unsupported file type'),
                            trailing: IconButton(
                              tooltip: 'Open containing folder',
                              onPressed: () => reveal(file),
                              icon: const Icon(Icons.folder_open),
                            ),
                            onTap: enabled ? () => choose(file) : null,
                          );
                        },
                      ),
                    ],
                  ),
                ),
                OverflowBar(
                  spacing: 8,
                  alignment: MainAxisAlignment.end,
                  children: [
                    TextButton(
                      onPressed: () => Navigator.pop(context),
                      child: const Text('Cancel'),
                    ),
                    FilledButton(
                      onPressed: selected.isEmpty ? null : submit,
                      child: Text('Continue (${selected.length})'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
