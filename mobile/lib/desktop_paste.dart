import 'package:flutter/services.dart';

import 'app_material.dart';

// Windows can report a non-Latin logical key for the physical V key. Dispatch
// the same paste intent as EditableText's default shortcuts before any pane
// shortcuts run. Flutter handles the clipboard, selection, undo and formatters.
class DesktopPasteBindings extends StatefulWidget {
  const DesktopPasteBindings({
    super.key,
    required this.obscured,
    required this.child,
  });

  final bool obscured;
  final Widget child;

  @override
  State<DesktopPasteBindings> createState() => _DesktopPasteBindingsState();
}

class _DesktopPasteBindingsState extends State<DesktopPasteBindings> {
  @override
  void initState() {
    super.initState();
    FocusManager.instance.addEarlyKeyEventHandler(_paste);
  }

  @override
  void dispose() {
    FocusManager.instance.removeEarlyKeyEventHandler(_paste);
    super.dispose();
  }

  KeyEventResult _paste(KeyEvent event) {
    final keys = HardwareKeyboard.instance;
    if (event is KeyUpEvent ||
        event.synthesized ||
        !keys.isControlPressed ||
        keys.isAltPressed ||
        keys.isMetaPressed ||
        (event.logicalKey != LogicalKeyboardKey.keyV &&
            event.physicalKey != PhysicalKeyboardKey.keyV)) {
      return KeyEventResult.ignored;
    }
    final target = FocusManager.instance.primaryFocus?.context;
    if (target == null ||
        target.findAncestorStateOfType<_DesktopPasteBindingsState>() != this) {
      return KeyEventResult.ignored;
    }
    final field = target.findAncestorWidgetOfExactType<EditableText>();
    if (field == null) return KeyEventResult.ignored;
    if (!widget.obscured &&
        event is KeyDownEvent &&
        !field.readOnly &&
        field.selectionEnabled &&
        field.focusNode.hasPrimaryFocus &&
        ModalRoute.of(target)?.isCurrent != false) {
      Actions.maybeInvoke(
        target,
        const PasteTextIntent(SelectionChangedCause.keyboard),
      );
    }
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
