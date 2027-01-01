import 'dart:async';

import 'api.dart' show LedgerApi;

import 'dart:math' as math;
import 'dart:ui' show PointerDeviceKind, lerpDouble;

import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:local_auth/local_auth.dart';

export 'workspace_art.dart';

enum DeviceGate { unavailable, screenLock, biometric, hello }

bool nativeSupports(NativeService service) =>
    ClientPlatform.of(defaultTargetPlatform).supports(service);

enum NativeService {
  camera,
  stepSensor,
  homeWidget,
  deviceLocation,
  appUsage,
  publicDownloads,
  immersiveGame,
  nativeDrop,
  localWebView,
  tray,
  startup,
  folderPicker,
  windowsHello,
  androidLock,
  foregroundSync,
  androidStorage,
}

sealed class ClientPlatform {
  const ClientPlatform();
  static ClientPlatform of(TargetPlatform type) => switch (type) {
    TargetPlatform.windows => const WindowsClient(),
    TargetPlatform.android => const AndroidClient(),
    _ => const UnsupportedClient(),
  };
  bool supports(NativeService service);
  Future<DeviceGate> deviceGate();
}

final class WindowsClient extends ClientPlatform {
  const WindowsClient();
  @override
  bool supports(NativeService service) => const {
    NativeService.nativeDrop,
    NativeService.localWebView,
    NativeService.tray,
    NativeService.startup,
    NativeService.folderPicker,
    NativeService.windowsHello,
  }.contains(service);
  @override
  Future<DeviceGate> deviceGate() async {
    try {
      final auth = LocalAuthentication();
      if (await auth.isDeviceSupported() &&
          (await auth.getAvailableBiometrics()).isNotEmpty) {
        return DeviceGate.hello;
      }
    } catch (_) {
      /* No authentication provider in this context. */
    }
    return DeviceGate.unavailable;
  }
}

final class AndroidClient extends ClientPlatform {
  const AndroidClient();
  @override
  bool supports(NativeService service) => const {
    NativeService.camera,
    NativeService.stepSensor,
    NativeService.homeWidget,
    NativeService.deviceLocation,
    NativeService.appUsage,
    NativeService.publicDownloads,
    NativeService.immersiveGame,
    NativeService.localWebView,
    NativeService.androidLock,
    NativeService.androidStorage,
    NativeService.foregroundSync,
  }.contains(service);
  @override
  Future<DeviceGate> deviceGate() async {
    try {
      final kind = await const MethodChannel('ledger/auth')
          .invokeMethod<String>('available');
      if (kind == 'biometric') {
        return DeviceGate.biometric;
      }
      if (kind == 'credential') {
        return DeviceGate.screenLock;
      }
    } catch (_) {
      /* The system can deny biometric access by policy. */
    }
    return DeviceGate.unavailable;
  }
}

final class UnsupportedClient extends ClientPlatform {
  const UnsupportedClient();
  @override
  bool supports(NativeService service) => false;
  @override
  Future<DeviceGate> deviceGate() async => DeviceGate.unavailable;
}

/// A card or inspector can be much narrower than its route. Propagate its
/// measured width without replacing MediaQuery, which still describes the
/// complete view, insets, keyboard and accessible text scale.
class NativePaneWidth extends InheritedWidget {
  const NativePaneWidth({super.key, required this.width, required super.child});
  final double width;
  static double bounded(BuildContext context, double fallback) {
    final pane = context.dependOnInheritedWidgetOfExactType<NativePaneWidth>();
    return pane == null ? fallback : math.min(pane.width, fallback);
  }

  @override
  bool updateShouldNotify(NativePaneWidth oldWidget) =>
      oldWidget.width != width;
}

@immutable
class NativeLayout {
  const NativeLayout(this.platform, this.width, this.scale, {this.pointer});
  factory NativeLayout.of(
    BuildContext context,
    double width, {
    PointerDeviceKind? pointer,
  }) => NativeLayout(
    ClientPlatform.of(Theme.of(context).platform),
    NativePaneWidth.bounded(context, width),
    MediaQuery.textScalerOf(context).scale(16) / 16,
    pointer: pointer,
  );
  final ClientPlatform platform;
  final PointerDeviceKind? pointer;
  final double width, scale;
  bool get desktop => platform is WindowsClient;
  bool get pointerActions =>
      desktop ||
      pointer == PointerDeviceKind.mouse ||
      pointer == PointerDeviceKind.trackpad;
  double get effectiveWidth => width / math.max(1.0, scale);
  int get panes => effectiveWidth >= 1200
      ? 3
      : effectiveWidth >= 720
      ? 2
      : 1;
  double get target => desktop ? 36 : 48;
  double get gutter => effectiveWidth < 330
      ? 12
      : desktop && panes > 1
      ? (panes > 2 ? 32 : 24)
      : 16;

  /// Use the current workspace, including its split or detached size.
  static EdgeInsets pageInsets(BuildContext context, {double bottom = 36}) {
    final layout = NativeLayout.of(context, MediaQuery.sizeOf(context).width);
    final inset = layout.gutter;
    return EdgeInsets.fromLTRB(
      inset,
      layout.desktop && layout.panes > 1 ? 22 : 14,
      inset,
      bottom,
    );
  }
}

@immutable
class LifeSurfaces extends ThemeExtension<LifeSurfaces> {
  const LifeSurfaces({
    required this.accent,
    required this.focus,
    required this.warning,
    required this.error,
    required this.success,
    required this.canvas,
    required this.controlHeight,
    required this.title,
    required this.radius,
    required this.elevation,
  });
  factory LifeSurfaces.from(ColorScheme scheme, {required bool desktop}) {
    final dark = scheme.brightness == Brightness.dark;
    return LifeSurfaces(
      accent: scheme.primary,
      focus: dark ? const Color(0xffa7daff) : const Color(0xff004c91),
      warning: dark ? const Color(0xffffc478) : const Color(0xff824400),
      error: scheme.error,
      success: dark ? const Color(0xff7de6c4) : const Color(0xff026349),
      canvas: scheme.surface,
      controlHeight: desktop ? 36 : 48,
      title: TextStyle(
        fontWeight: FontWeight.w600,
        fontSize: desktop ? 17 : 18,
        height: 1.32,
        color: scheme.onSurface,
      ),
      radius: desktop ? 14 : 16,
      elevation: desktop ? 4 : 2,
    );
  }
  static LifeSurfaces of(BuildContext context) {
    final theme = Theme.of(context);
    return theme.extension<LifeSurfaces>() ??
        LifeSurfaces.from(
          theme.colorScheme,
          desktop: theme.platform == TargetPlatform.windows,
        );
  }

  final Color accent, focus, warning, error, success, canvas;
  final double controlHeight, radius, elevation;
  final TextStyle title;
  static const related = 8.0, inset = 16.0, section = 24.0;
  static Duration motion(BuildContext context, {int milliseconds = 120}) =>
      MediaQuery.disableAnimationsOf(context) ||
          !TickerMode.valuesOf(context).enabled
      ? Duration.zero
      : Duration(milliseconds: milliseconds);
  @override
  LifeSurfaces copyWith({
    Color? accent,
    Color? focus,
    Color? warning,
    Color? error,
    Color? success,
    Color? canvas,
    double? controlHeight,
    TextStyle? title,
    double? radius,
    double? elevation,
  }) => LifeSurfaces(
    accent: accent ?? this.accent,
    focus: focus ?? this.focus,
    warning: warning ?? this.warning,
    error: error ?? this.error,
    success: success ?? this.success,
    canvas: canvas ?? this.canvas,
    controlHeight: controlHeight ?? this.controlHeight,
    title: title ?? this.title,
    radius: radius ?? this.radius,
    elevation: elevation ?? this.elevation,
  );
  @override
  LifeSurfaces lerp(covariant LifeSurfaces? other, double t) {
    if (other == null) {
      return this;
    }
    return LifeSurfaces(
      accent: Color.lerp(accent, other.accent, t)!,
      focus: Color.lerp(focus, other.focus, t)!,
      warning: Color.lerp(warning, other.warning, t)!,
      error: Color.lerp(error, other.error, t)!,
      success: Color.lerp(success, other.success, t)!,
      canvas: Color.lerp(canvas, other.canvas, t)!,
      controlHeight: lerpDouble(controlHeight, other.controlHeight, t)!,
      title: TextStyle.lerp(title, other.title, t)!,
      radius: lerpDouble(radius, other.radius, t)!,
      elevation: lerpDouble(elevation, other.elevation, t)!,
    );
  }
}

@immutable
class NativeAction {
  const NativeAction(
    this.label,
    this.icon,
    this.run, {
    required this.allowed,
    this.available,
    this.service,
    this.shortcut,
    this.hint,
  });
  final String label;
  final String? hint;
  final IconData icon;
  final VoidCallback run;
  final bool Function() allowed;
  final bool Function()? available;
  final NativeService? service;
  final SingleActivator? shortcut;
  bool shown(ClientPlatform platform) =>
      (service == null || platform.supports(service!)) && allowed();
  bool enabled(ClientPlatform platform) =>
      shown(platform) && available?.call() != false;
  void invoke(ClientPlatform platform) {
    if (enabled(platform)) {
      run();
    }
  }
}

/// Only descendants of the currently focused pane can dispatch an action.
/// Leave native text editing bindings and their undo history to EditableText.
class PaneActions extends StatelessWidget {
  const PaneActions({super.key, required this.actions, required this.child});
  final List<NativeAction> actions;
  final Widget child;
  @override
  Widget build(BuildContext context) {
    final platform = ClientPlatform.of(Theme.of(context).platform);
    return Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: (_, event) {
        if (event is! KeyDownEvent ||
            event.synthesized ||
            !TickerMode.valuesOf(context).enabled ||
            ModalRoute.isCurrentOf(context) == false) {
          return KeyEventResult.ignored;
        }
        final target = FocusManager.instance.primaryFocus?.context;
        final editing =
            target?.findAncestorWidgetOfExactType<EditableText>() != null;
        for (final action in actions) {
          if (editing &&
              !(event.logicalKey == LogicalKeyboardKey.keyS &&
                  HardwareKeyboard.instance.isControlPressed)) {
            continue;
          }
          if (action.shortcut?.accepts(event, HardwareKeyboard.instance) ==
                  true &&
              action.enabled(platform)) {
            action.invoke(platform);
            return KeyEventResult.handled;
          }
        }
        return KeyEventResult.ignored;
      },
      child: child,
    );
  }
}

Future<void> showNativeActions(
  BuildContext context,
  List<NativeAction> source, {
  Offset? at,
  String? title,
}) async {
  final caps = NativeLayout.of(
    context,
    MediaQuery.sizeOf(context).width,
    pointer: at == null ? null : PointerDeviceKind.mouse,
  );
  final actions = source.where((a) => a.shown(caps.platform)).toList();
  if (actions.isEmpty) {
    return;
  }
  final focus = FocusManager.instance.primaryFocus;
  NativeAction? chosen;
  if (caps.pointerActions) {
    final overlay = Overlay.of(context).context.findRenderObject() as RenderBox;
    final anchor = context.findRenderObject() as RenderBox;
    final point = overlay.globalToLocal(
      at ?? anchor.localToGlobal(Offset(0, anchor.size.height)),
    );
    chosen = await showMenu<NativeAction>(
      context: context,
      requestFocus: true,
      position: RelativeRect.fromRect(
        point & const Size(1, 1),
        Offset.zero & overlay.size,
      ),
      items: [
        for (final a in actions)
          PopupMenuItem(
            value: a,
            enabled: a.enabled(caps.platform),
            height: 40,
            child: Row(
              children: [
                Icon(a.icon, size: 18),
                const SizedBox(width: 12),
                Expanded(child: Text(a.label)),
                if (a.hint != null)
                  Padding(
                    padding: const EdgeInsetsDirectional.only(start: 8),
                    child: Text(
                      a.hint!,
                      style: Theme.of(context).textTheme.labelSmall,
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  } else {
    chosen = await showModalBottomSheet<NativeAction>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (c) => SafeArea(
        top: false,
        child: ConstrainedBox(
          constraints: BoxConstraints(
            maxHeight: MediaQuery.sizeOf(c).height * .74,
          ),
          child: ListView(
            shrinkWrap: true,
            padding: const EdgeInsets.fromLTRB(8, 0, 8, 12),
            children: [
              if (title != null)
                Padding(
                  padding: const EdgeInsets.all(16),
                  child: Semantics(
                    header: true,
                    child: Text(title, style: LifeSurfaces.of(c).title),
                  ),
                ),
              for (final a in actions)
                ListTile(
                  minTileHeight: 52,
                  leading: Icon(a.icon),
                  title: Text(a.label),
                  enabled: a.enabled(caps.platform),
                  onTap: () => Navigator.pop(c, a),
                ),
            ],
          ),
        ),
      ),
    );
  }
  if (!context.mounted ||
      !TickerMode.valuesOf(context).enabled ||
      ModalRoute.isCurrentOf(context) == false) {
    return;
  }
  if (focus?.context?.mounted == true && focus!.canRequestFocus) {
    focus.requestFocus();
  }
  chosen?.invoke(caps.platform);
}

class PaneDivider extends StatefulWidget {
  const PaneDivider({
    super.key,
    required this.value,
    required this.minimum,
    required this.maximum,
    required this.changed,
    required this.finished,
    required this.label,
    this.reset,
  });
  final double value, minimum, maximum;
  final ValueChanged<double> changed;
  final VoidCallback finished;
  final VoidCallback? reset;
  final String label;
  @override
  State<PaneDivider> createState() => _PaneDividerState();
}

class _PaneDividerState extends State<PaneDivider> {
  bool active = false, hover = false, focused = false;
  double start = 0, origin = 0;
  double get direction =>
      Directionality.of(context) == TextDirection.rtl ? -1 : 1;
  void adjust(double delta) {
    widget.changed(
      (widget.value + delta).clamp(widget.minimum, widget.maximum),
    );
    widget.finished();
  }

  @override
  Widget build(BuildContext context) {
    final p = LifeSurfaces.of(context);
    final highlighted = active || hover || focused;
    return Semantics(
      label: widget.label,
      value: '${widget.value.round()} pixels',
      increasedValue: widget.value < widget.maximum
          ? '${math.min(widget.value + 16, widget.maximum).round()} pixels'
          : null,
      decreasedValue: widget.value > widget.minimum
          ? '${math.max(widget.value - 16, widget.minimum).round()} pixels'
          : null,
      onIncrease: widget.value < widget.maximum ? () => adjust(16) : null,
      onDecrease: widget.value > widget.minimum ? () => adjust(-16) : null,
      child: MouseRegion(
        onEnter: (_) => setState(() => hover = true),
        onExit: (_) => setState(() => hover = false),
        cursor: SystemMouseCursors.resizeLeftRight,
        child: CallbackShortcuts(
          bindings: {
            const SingleActivator(LogicalKeyboardKey.arrowLeft): () =>
                adjust(-16 * direction),
            const SingleActivator(LogicalKeyboardKey.arrowRight): () =>
                adjust(16 * direction),
            if (widget.reset != null)
              const SingleActivator(LogicalKeyboardKey.home): widget.reset!,
          },
          child: Focus(
            onFocusChange: (yes) => setState(() => focused = yes),
            child: Tooltip(
              message: '${widget.label} · Drag or use ← / → · Home resets',
              child: GestureDetector(
                behavior: HitTestBehavior.opaque,
                onDoubleTap: widget.reset,
                onHorizontalDragStart: (d) {
                  start = d.globalPosition.dx;
                  origin = widget.value;
                  setState(() => active = true);
                },
                onHorizontalDragUpdate: (d) => widget.changed(
                  (origin + (d.globalPosition.dx - start) * direction).clamp(
                    widget.minimum,
                    widget.maximum,
                  ),
                ),
                onHorizontalDragEnd: (_) {
                  widget.finished();
                  setState(() => active = false);
                },
                onHorizontalDragCancel: () {
                  widget.changed(origin);
                  setState(() => active = false);
                },
                child: SizedBox(
                  width: Theme.of(context).platform == TargetPlatform.windows
                      ? 12
                      : 48,
                  child: Center(
                    child: AnimatedContainer(
                      duration: LifeSurfaces.motion(context),
                      height: highlighted ? 88 : 48,
                      width: highlighted ? 4 : 2,
                      decoration: BoxDecoration(
                        borderRadius: BorderRadius.circular(3),
                        color: highlighted
                            ? p.focus
                            : Theme.of(context).colorScheme.outlineVariant,
                      ),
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

/// Stable identities keep a range selection valid across sorting and refresh.
class PaneSelection<T extends Object> {
  final selected = <T>{};
  T? anchor;
  void clear() {
    selected.clear();
    anchor = null;
  }

  void select(
    List<T> items,
    T item, {
    bool toggle = false,
    bool range = false,
  }) {
    final last = items.indexOf(item);
    if (last < 0) {
      return;
    }
    final first = anchor == null ? -1 : items.indexOf(anchor as T);
    selected.retainAll(items);
    if (range && first >= 0) {
      if (!toggle) {
        selected.clear();
      }
      selected.addAll(
        items.getRange(math.min(first, last), math.max(first, last) + 1),
      );
      return;
    }
    anchor = item;
    if (toggle && selected.remove(item)) {
      return;
    }
    if (!toggle) {
      selected.clear();
    }
    selected.add(item);
  }
}

/// Place this inside a vertical scroll view. At a smaller breakpoint the
/// inspector moves below the primary panes without disposing its editors.
class NativePaneGroup extends StatefulWidget {
  const NativePaneGroup({
    super.key,
    required this.storageKey,
    required this.first,
    required this.second,
    this.inspector,
    this.middle = false,
  });
  final String storageKey;
  final Widget first, second;
  final Widget? inspector;
  final bool middle;
  @override
  State<NativePaneGroup> createState() => _NativePaneGroupState();
}

class _NativePaneGroupState extends State<NativePaneGroup> {
  final anchors = [GlobalKey(), GlobalKey(), GlobalKey()];
  double? lead, tail;
  int version = 0;
  @override
  void initState() {
    super.initState();
    unawaited(read());
  }

  @override
  void didUpdateWidget(NativePaneGroup oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.storageKey != widget.storageKey) {
      lead = tail = null;
      unawaited(read());
    }
  }

  Future<void> read() async {
    final stamp = ++version;
    try {
      final value = await LedgerApi.storage.read(key: widget.storageKey);
      if (!mounted || value == null || stamp != version) {
        return;
      }
      final parts = value.split('/');
      if (parts.length != 2) {
        return;
      }
      final a = double.tryParse(parts.first), b = double.tryParse(parts.last);
      setState(() {
        lead = a != null && a.isFinite ? a : null;
        tail = b != null && b.isFinite ? b : null;
      });
    } catch (_) {
      /* Use the initial sizes when device storage is locked. */
    }
  }

  void save() {
    version++;
    final key = widget.storageKey;
    final data = '${lead ?? ''}/${tail ?? ''}';
    unawaited(
      LedgerApi.storage.write(key: key, value: data).catchError((Object _) {}),
    );
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (ctx, box) {
      final layout = NativeLayout.of(ctx, box.maxWidth);
      final columns = math.min(widget.inspector == null ? 2 : 3, layout.panes);
      final children = [widget.first, widget.second, ?widget.inspector].indexed
          .map(
            (item) => LayoutBuilder(
              key: anchors[item.$1],
              builder: (_, bounds) =>
                  NativePaneWidth(width: bounds.maxWidth, child: item.$2),
            ),
          )
          .toList();
      if (columns == 1) {
        return Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 16,
          children: children,
        );
      }
      final divider = layout.desktop ? 20.0 : 48.0;
      final width = box.maxWidth - divider * (columns - 1);
      final min = (columns == 3 ? 300.0 : 294.0) * math.max(1.0, layout.scale);
      final right = columns == 3
          ? (tail ?? width * .27).clamp(min, width - 2 * min)
          : 0.0;
      final maximum = width - right - min;
      final left = (lead ?? (width - right) * .48).clamp(min, maximum);
      Widget grip(double value, double upper, bool first) => SizedBox(
        height: widget.middle ? 176 : 104,
        width: divider,
        child: Center(
          child: PaneDivider(
            value: value,
            minimum: min,
            maximum: upper,
            label: first ? 'Resize main pane' : 'Resize inspector',
            changed: (v) => setState(() {
              version++;
              if (first) {
                lead = v;
              } else {
                tail = width - left - v;
              }
            }),
            finished: save,
            reset: () {
              setState(() {
                if (first) {
                  lead = null;
                } else {
                  tail = null;
                }
              });
              save();
            },
          ),
        ),
      );
      final line = Row(
        crossAxisAlignment: widget.middle
            ? CrossAxisAlignment.center
            : CrossAxisAlignment.start,
        children: [
          SizedBox(width: left, child: children[0]),
          grip(left, maximum, true),
          Expanded(child: children[1]),
          if (columns == 3) ...[
            grip(width - left - right, width - left - min, false),
            SizedBox(width: right, child: children[2]),
          ],
        ],
      );
      if (columns == 3 || widget.inspector == null) {
        return line;
      }
      return Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 16,
        children: [line, children[2]],
      );
    },
  );
}

/// Local, aggregate-only samples for opt-in profile builds. Frame stages can
/// overlap across vsyncs. Measure the slower stage against the current display
/// budget instead of adding UI and raster time together.
class FrameSample {
  int count = 0, missed = 0, inputs = 0, late = 0, longestInputUs = 0;
  static double frameBudget(double hz) =>
      1000000 / (hz.isFinite && hz > 0 ? hz : 60);
  void frame({
    required double hz,
    required int buildUs,
    required int rasterUs,
  }) {
    count++;
    if (math.max(buildUs, rasterUs) > frameBudget(hz)) missed++;
  }

  void feedback(int us) {
    inputs++;
    longestInputUs = math.max(longestInputUs, us);
    if (us > 100000) late++;
  }

  String get summary =>
      'LifeOS UI · $missed/$count frames over budget · '
      '$late/$inputs input frames above 100 ms · slowest ${(longestInputUs / 1000).toStringAsFixed(1)} ms';
}
