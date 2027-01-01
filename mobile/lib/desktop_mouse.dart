import 'package:flutter/gestures.dart';

export 'native_controls.dart';

/// Mouse-up may be delivered to another native window if focus moves while
/// the button is held. Retire the incomplete gesture, never synthesize a tap.
class DesktopMouseGestures {
  final _pressed = <int, int>{};

  void handle(PointerEvent event) {
    if (event.kind != PointerDeviceKind.mouse) return;
    final device = event.device;
    if (event is PointerDownEvent) {
      _pressed[device] = event.pointer;
    } else if (event is PointerUpEvent || event is PointerCancelEvent) {
      if (_pressed[device] == event.pointer) _pressed.remove(device);
    } else if (event is PointerRemovedEvent ||
        (event is PointerHoverEvent && event.buttons == 0)) {
      final pointer = _pressed.remove(device);
      if (pointer != null) GestureBinding.instance.cancelPointer(pointer);
    }
  }

  void cancel() {
    for (final pointer in _pressed.values) {
      GestureBinding.instance.cancelPointer(pointer);
    }
    _pressed.clear();
  }
}
