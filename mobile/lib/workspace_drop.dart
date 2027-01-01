import 'dart:async';
import 'dart:io';

import 'app_material.dart';

import 'api.dart';

final workspaceFocus = ValueNotifier<Json?>(null);
final workspaceMeal = ValueNotifier<Json?>(null);

const workspaceRoutes = <String, (String, String, String)>{
  'playlist': ('music', 'daily', 'Use for focus'),
  'task': ('projects', 'daily', 'Schedule in Daily'),
  'paper': ('research', 'projects', 'Attach to a task'),
};

// Per-drag objects are never serialized, retained in history, or placed on the OS clipboard.
class WorkspaceCopy {
  WorkspaceCopy(this.kind, this.data, this.source);
  final String kind;
  final Json data;
  final BuildContext source;
  final started = DateTime.now();
  bool get valid =>
      source.mounted &&
      DateTime.now().difference(started) < const Duration(minutes: 2);
  String get target => workspaceRoutes[kind]!.$2;
  String get label => workspaceRoutes[kind]!.$3;
}

class WorkspaceScope extends InheritedWidget {
  const WorkspaceScope({
    super.key,
    required this.available,
    required super.child,
  });
  final List<String> available;
  @override
  bool updateShouldNotify(WorkspaceScope old) =>
      old.available.join(',') != available.join(',');
}

final _drag = ValueNotifier<WorkspaceCopy?>(null);

class WorkspaceSource extends StatelessWidget {
  const WorkspaceSource({
    super.key,
    required this.kind,
    required this.data,
    required this.child,
  });
  final String kind;
  final Json data;
  final Widget child;
  @override
  Widget build(BuildContext context) {
    final target = workspaceRoutes[kind];
    if (!Platform.isWindows || target == null) return child;
    final allowed = context
        .dependOnInheritedWidgetOfExactType<WorkspaceScope>()
        ?.available;
    if (kind != 'passage' && allowed?.contains(target.$2) != true) return child;
    final payload = WorkspaceCopy(kind, data, context);
    return MouseRegion(
      cursor: SystemMouseCursors.grab,
      child: Draggable<WorkspaceCopy>(
        maxSimultaneousDrags: 1,
        data: payload,
        onDragStarted: () => _drag.value = payload,
        onDragEnd: (_) => _drag.value = null,
        onDraggableCanceled: (_, _) => _drag.value = null,
        onDragCompleted: () => _drag.value = null,
        feedback: Material(
          elevation: 10,
          borderRadius: BorderRadius.circular(16),
          color: const Color(0xff213849),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 17, vertical: 13),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Icon(Icons.copy, size: 17, color: Color(0xff84e6cc)),
                const SizedBox(width: 10),
                Text(
                  payload.label,
                  style: const TextStyle(
                    color: Colors.white,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
            ),
          ),
        ),
        child: child,
      ),
    );
  }
}

class WorkspaceReceiver extends StatelessWidget {
  const WorkspaceReceiver({
    super.key,
    required this.id,
    required this.receive,
    required this.child,
  });
  final String id;
  final Future<void> Function(WorkspaceCopy) receive;
  final Widget child;
  @override
  Widget build(BuildContext context) => DragTarget<WorkspaceCopy>(
    onWillAcceptWithDetails: (e) => e.data.valid && e.data.target == id,
    onAcceptWithDetails: (e) {
      if (e.data.valid) unawaited(receive(e.data));
    },
    builder: (ctx, items, _) => ValueListenableBuilder(
      valueListenable: _drag,
      child: child,
      builder: (ctx, item, content) => Stack(
        fit: StackFit.expand,
        children: [
          content!,
          if (item != null && item.target == id)
            IgnorePointer(
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 140),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(
                    color: const Color(0xff72ddc2),
                    width: items.isEmpty ? 1 : 3,
                  ),
                  color: Color(items.isEmpty ? 0x1432bcb2 : 0x4532bcb2),
                ),
                child: Center(
                  child: Chip(
                    avatar: const Icon(Icons.add),
                    label: Text(item.label),
                  ),
                ),
              ),
            ),
        ],
      ),
    ),
  );
}

final studyDropRevision = ValueNotifier<int>(0);
