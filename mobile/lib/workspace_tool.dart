import 'package:flutter/services.dart';

import 'app_material.dart';
import 'api.dart' show windowsClient;

// On Windows the nearest navigator belongs to this pane. Never cover the
// desktop or replace its navigation to display a short-lived tool.
Future<void> openWorkspaceTool(BuildContext context, Widget child) {
  if (!windowsClient) {
    return Navigator.of(context)
        .push<void>(MaterialPageRoute<void>(builder: (_) => child));
  }
  return showDialog<void>(
    context: context,
    barrierDismissible: false,
    builder: (dialog) => CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.escape): () =>
            Navigator.pop(dialog),
      },
      child: Focus(
        autofocus: true,
        child: Dialog(
          insetPadding: const EdgeInsets.all(24),
          clipBehavior: Clip.antiAlias,
          constraints: const BoxConstraints(maxWidth: 1460),
          child: child,
        ),
      ),
    ),
  );
}
