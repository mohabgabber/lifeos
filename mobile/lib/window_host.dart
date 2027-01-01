// The Windows desktop lane is pinned to Flutter 3.47.5. Keep experimental
// engine calls in this adapter. There is no second session or playback engine.
// ignore_for_file: invalid_use_of_internal_member, implementation_imports
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter/src/foundation/_features.dart' as features;
import 'package:flutter/src/widgets/_window.dart' as engine;
import 'package:flutter/src/widgets/_window_win32.dart' as win;

class PaneWindow with engine.RegularWindowControllerDelegate {
  PaneWindow(
    this.id,
    String title,
    this.dock, {
    Size size = const Size(1040, 740),
    BoxConstraints constraints = const BoxConstraints(
      minWidth: 420,
      minHeight: 350,
    ),
    bool pinned = false,
  }) {
    if (!features.isWindowingEnabled) {
      features.isWindowingEnabled = true;
      try {
        WidgetsBinding.instance.windowingOwner = engine
            .createDefaultWindowingOwner();
      } catch (_) {
        features.isWindowingEnabled = false;
        rethrow;
      }
    }
    controller = engine.RegularWindowController(
      size: size,
      constraints: constraints,
      title: 'LifeOS · $title',
      delegate: this,
    );
    unawaited(place('restore'));
    if (pinned) unawaited(place('pin'));
    timer = Timer.periodic(
      const Duration(seconds: 4),
      (_) => unawaited(place('save')),
    );
  }
  final String id;
  final VoidCallback dock;
  late final engine.RegularWindowController controller;
  Timer? timer;
  bool closing = false;
  static const channel = MethodChannel('lifeos/window');
  Future<void> place(String op) async {
    if (closing) return;
    try {
      final handle =
          (controller as win.RegularWindowControllerWin32).windowHandle.address;
      await channel.invokeMethod<void>('pane', [handle, id, op]);
    } on PlatformException {
      return;
    } on MissingPluginException {
      return;
    }
  }

  bool get activated => !closing && controller.isActivated;
  void activate() {
    if (!closing) {
      controller.setMinimized(false);
      controller.activate();
    }
  }

  @override
  void onWindowCloseRequested(engine.RegularWindowController controller) {
    if (!closing) dock();
  }

  @override
  void onWindowDestroyed() {
    timer?.cancel();
    if (!closing) {
      closing = true;
      dock();
    }
  }

  void dispose() {
    if (closing) return;
    unawaited(place('save'));
    timer?.cancel();
    closing = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      controller.destroy();
    });
  }

  // ViewAnchor isolates each native view with a LookupBoundary. Sliders use
  // an OverlayPortal even when they have no label. An Overlay in the main
  // window cannot receive a slider indicator or tooltip from a second view.
  static Widget viewContent(Widget child) => Overlay.wrap(child: child);

  Widget build(Widget child) =>
      engine.RegularWindow(controller: controller, child: viewContent(child));
}
