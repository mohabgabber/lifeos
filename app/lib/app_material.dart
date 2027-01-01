// Import this facade in libraries that open dialogs. Flutter's showDialog also
// opens a native window for ordinary prompts once a workspace is detached.
// Keep these on the originating view's Navigator. Flutter's showGeneralDialog
// already pushes a RawDialogRoute, so it needs no special handling.
import 'dart:async' show unawaited;
import 'dart:ui' show PointerDeviceKind, SemanticsRole;

import 'package:flutter/material.dart' as material;
import 'package:flutter/services.dart'
    show HardwareKeyboard, KeyDownEvent, LogicalKeyboardKey;

export 'package:flutter/material.dart'
    hide
        PopupMenuButton,
        showDialog,
        showDatePicker,
        showDateRangePicker,
        showTimePicker;

bool _inWindow(material.BuildContext context) =>
    material.Theme.of(context).platform == material.TargetPlatform.windows;

Future<T?> showDialog<T>({
  required material.BuildContext context,
  required material.WidgetBuilder builder,
  bool barrierDismissible = true,
  bool useSafeArea = true,
  material.AnimationStyle? animationStyle,
}) {
  if (!_inWindow(context)) {
    return material.showDialog<T>(
      context: context,
      builder: builder,
      barrierDismissible: barrierDismissible,
      useSafeArea: useSafeArea,
      animationStyle: animationStyle,
    );
  }
  // A detached window has its own Navigator. Its close controls also use
  // the nearest Navigator. A root barrier would block the other window.
  final navigator = material.Navigator.of(context);
  final route = material.DialogRoute<T>(
    context: context,
    builder: builder,
    themes: material.InheritedTheme.capture(
      from: context,
      to: navigator.context,
    ),
    barrierColor:
        material.DialogTheme.of(context).barrierColor ??
        material.Theme.of(context).dialogTheme.barrierColor ??
        material.Colors.black54,
    barrierDismissible: barrierDismissible,
    useSafeArea: useSafeArea,
    traversalEdgeBehavior: material.TraversalEdgeBehavior.closedLoop,
    animationStyle: animationStyle,
  );
  navigator.push<T>(route);
  // Allow the outgoing barrier to leave the overlay before the caller
  // switches workspace, disposes field controllers or opens another sheet.
  return route.completed;
}

// The Material picker helpers call the SDK's showDialog internally.
Future<DateTime?> showDatePicker({
  required material.BuildContext context,
  required DateTime firstDate,
  required DateTime lastDate,
  DateTime? initialDate,
  String? helpText,
}) {
  if (!_inWindow(context)) {
    return material.showDatePicker(
      context: context,
      firstDate: firstDate,
      lastDate: lastDate,
      initialDate: initialDate,
      helpText: helpText,
    );
  }
  final locale = material.DatePickerTheme.of(context).locale;
  final picker = material.DatePickerDialog(
    firstDate: firstDate,
    lastDate: lastDate,
    initialDate: initialDate,
    helpText: helpText,
  );
  return showDialog<DateTime>(
    context: context,
    builder: (_) => locale == null
        ? picker
        : material.Localizations.override(
            context: context,
            locale: locale,
            child: picker,
          ),
  );
}

Future<material.DateTimeRange?> showDateRangePicker({
  required material.BuildContext context,
  required DateTime firstDate,
  required DateTime lastDate,
  material.DateTimeRange? initialDateRange,
  String? helpText,
}) {
  if (!_inWindow(context)) {
    return material.showDateRangePicker(
      context: context,
      firstDate: firstDate,
      lastDate: lastDate,
      initialDateRange: initialDateRange,
      helpText: helpText,
    );
  }
  return showDialog<material.DateTimeRange>(
    context: context,
    builder: (_) => material.DateRangePickerDialog(
      firstDate: material.DateUtils.dateOnly(firstDate),
      lastDate: material.DateUtils.dateOnly(lastDate),
      initialDateRange: initialDateRange == null
          ? null
          : material.DateUtils.datesOnly(initialDateRange),
      helpText: helpText,
    ),
  );
}

Future<material.TimeOfDay?> showTimePicker({
  required material.BuildContext context,
  required material.TimeOfDay initialTime,
  String? helpText,
}) {
  if (!_inWindow(context)) {
    return material.showTimePicker(
      context: context,
      initialTime: initialTime,
      helpText: helpText,
    );
  }
  return showDialog<material.TimeOfDay>(
    context: context,
    builder: (_) =>
        material.TimePickerDialog(initialTime: initialTime, helpText: helpText),
  );
}

// Keep the SDK button's semantics, keyboard activation, icon, tooltip and
// typed PopupMenuEntry contract. Adapt the route, never turn entries into
// labels or flatten custom controls. Explicitly positioned menus (including
// the account switcher) retain all of their original placement rules.
class PopupMenuButton<T> extends material.PopupMenuButton<T> {
  const PopupMenuButton({
    super.key,
    required super.itemBuilder,
    super.initialValue,
    super.onOpened,
    super.onSelected,
    super.onCanceled,
    super.tooltip,
    super.elevation,
    super.shadowColor,
    super.surfaceTintColor,
    super.padding,
    super.menuPadding,
    super.child,
    super.borderRadius,
    super.splashRadius,
    super.icon,
    super.iconSize,
    super.offset,
    super.enabled,
    super.shape,
    super.color,
    super.iconColor,
    super.enableFeedback,
    super.constraints,
    super.position,
    super.clipBehavior,
    super.useRootNavigator,
    super.popUpAnimationStyle,
    super.routeSettings,
    super.style,
    super.requestFocus,
  });

  @override
  material.PopupMenuButtonState<T> createState() => _AppMenuState<T>();
}

class _AppMenuState<T> extends material.PopupMenuButtonState<T> {
  bool _pointer = false, _busy = false;
  bool get _current =>
      mounted &&
      widget.enabled &&
      material.TickerMode.valuesOf(context).enabled &&
      material.ModalRoute.isCurrentOf(context) != false;

  @override
  void showButtonMenu() {
    if (_busy || !_current) {
      return;
    }
    final pointer = _pointer;
    _pointer = false;
    if (widget.position != null ||
        widget.constraints != null ||
        widget.offset != material.Offset.zero) {
      super.showButtonMenu();
      return;
    }
    final phone =
        material.Theme.of(context).platform == material.TargetPlatform.android;
    unawaited(_show(sheet: phone && !pointer));
  }

  Future<void> _show({required bool sheet}) async {
    final entries = widget.itemBuilder(context);
    if (entries.isEmpty) {
      return;
    }
    final focus = material.FocusManager.instance.primaryFocus;
    final platform = material.Theme.of(context).platform;
    final initial = widget.initialValue;
    final animate = !material.MediaQuery.disableAnimationsOf(context);
    setState(() => _busy = true);
    T? value;
    try {
      widget.onOpened?.call();
      if (!_current) {
        return;
      }
      if (sheet) {
        final heading = widget.tooltip, menuPadding = widget.menuPadding;
        value = await material.showModalBottomSheet<T>(
          context: context,
          useRootNavigator: widget.useRootNavigator,
          routeSettings: widget.routeSettings,
          requestFocus: widget.requestFocus,
          useSafeArea: true,
          isScrollControlled: true,
          showDragHandle: true,
          sheetAnimationStyle: animate
              ? widget.popUpAnimationStyle
              : material.AnimationStyle.noAnimation,
          backgroundColor: widget.color,
          elevation: widget.elevation,
          shape: widget.shape,
          clipBehavior: widget.clipBehavior,
          builder: (c) => material.SafeArea(
            top: false,
            child: material.ConstrainedBox(
              constraints: material.BoxConstraints(
                maxHeight: material.MediaQuery.sizeOf(c).height * .72,
              ),
              child: material.Semantics(
                container: true,
                explicitChildNodes: true,
                role: SemanticsRole.menu,
                child: material.ListView(
                  shrinkWrap: true,
                  padding:
                      menuPadding ??
                      const material.EdgeInsets.fromLTRB(8, 0, 8, 12),
                  children: [
                    if (heading != null && heading.trim().isNotEmpty)
                      material.Padding(
                        padding: const material.EdgeInsets.fromLTRB(
                          12,
                          0,
                          12,
                          12,
                        ),
                        child: material.Semantics(
                          header: true,
                          child: material.Text(
                            heading,
                            style: material.Theme.of(c).textTheme.titleMedium,
                          ),
                        ),
                      ),
                    for (final entry in entries)
                      if (entry is material.PopupMenuItem<T>)
                        material.Material(
                          color: initial != null && entry.represents(initial)
                              ? material.Theme.of(c)
                                    .colorScheme
                                    .secondaryContainer
                              : material.Colors.transparent,
                          borderRadius: material.BorderRadius.circular(12),
                          child: material.ConstrainedBox(
                            constraints: const material.BoxConstraints(
                              minHeight: 48,
                            ),
                            child: entry,
                          ),
                        )
                      else
                        entry,
                  ],
                ),
              ),
            ),
          ),
        );
      } else {
        final navigator = material.Navigator.of(
          context,
          rootNavigator: widget.useRootNavigator,
        );
        final overlay =
            navigator.overlay!.context.findRenderObject()!
                as material.RenderBox;
        final anchor = context.findRenderObject()! as material.RenderBox;
        var last = material.RelativeRect.fill;
        value = await material.showMenu<T>(
          context: context,
          items: entries,
          positionBuilder: (_, constraints) {
            if (anchor.attached &&
                overlay.attached &&
                anchor.hasSize &&
                overlay.hasSize) {
              final start = anchor.localToGlobal(
                material.Offset(0, anchor.size.height),
                ancestor: overlay,
              );
              last = material.RelativeRect.fromRect(
                start & material.Size(anchor.size.width, 0),
                material.Offset.zero & overlay.size,
              );
            }
            return last;
          },
          elevation: widget.elevation,
          shadowColor: widget.shadowColor,
          surfaceTintColor: widget.surfaceTintColor,
          initialValue: initial,
          shape: widget.shape,
          menuPadding: widget.menuPadding,
          color: widget.color,
          clipBehavior: widget.clipBehavior,
          useRootNavigator: widget.useRootNavigator,
          popUpAnimationStyle: animate
              ? widget.popUpAnimationStyle
              : material.AnimationStyle.noAnimation,
          routeSettings: widget.routeSettings,
          requestFocus: widget.requestFocus ?? true,
        );
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
    if (!mounted ||
        !_current ||
        material.Theme.of(context).platform != platform) {
      return;
    }
    if (focus?.context?.mounted == true &&
        focus!.canRequestFocus &&
        focus != material.FocusManager.instance.primaryFocus) {
      focus.requestFocus();
    }
    if (!mounted) {
      return;
    }
    final selected = value;
    if (selected == null) {
      widget.onCanceled?.call();
      return;
    }
    // A refresh can change the available actions while a menu is open.
    // Re-evaluate built-in choice entries. Custom entries may return their
    // own result through Navigator and retain their existing behavior.
    final standard = entries.any(
      (e) => e is material.PopupMenuItem<T> && e.represents(selected),
    );
    if (standard &&
        !widget
            .itemBuilder(context)
            .any(
              (e) =>
                  e is material.PopupMenuItem<T> &&
                  e.enabled &&
                  e.represents(selected),
            )) {
      widget.onCanceled?.call();
      return;
    }
    widget.onSelected?.call(selected);
  }

  @override
  material.Widget build(material.BuildContext context) {
    final phone =
        material.Theme.of(context).platform == material.TargetPlatform.android;
    return material.Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: (_, e) {
        if (e is! KeyDownEvent || e.synthesized || !_current) {
          return material.KeyEventResult.ignored;
        }
        if (e.logicalKey == LogicalKeyboardKey.contextMenu ||
            e.logicalKey == LogicalKeyboardKey.f10 &&
                HardwareKeyboard.instance.isShiftPressed) {
          _pointer = true;
          showButtonMenu();
          return material.KeyEventResult.handled;
        }
        _pointer = false;
        return material.KeyEventResult.ignored;
      },
      child: material.Listener(
        onPointerDown: (e) => _pointer =
            e.kind == PointerDeviceKind.mouse ||
            e.kind == PointerDeviceKind.trackpad,
        child: material.GestureDetector(
          behavior: material.HitTestBehavior.translucent,
          excludeFromSemantics: true,
          onSecondaryTap: widget.enabled
              ? () {
                  _pointer = true;
                  showButtonMenu();
                }
              : null,
          onLongPress: phone && widget.enabled ? showButtonMenu : null,
          child: material.ConstrainedBox(
            constraints: phone
                ? const material.BoxConstraints(minHeight: 48, minWidth: 48)
                : const material.BoxConstraints(),
            child: super.build(context),
          ),
        ),
      ),
    );
  }
}
