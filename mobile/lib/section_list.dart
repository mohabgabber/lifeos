import 'package:flutter/material.dart';

/// Keep offsets within a mounted app. A PageStorageKey on ListView is also
/// inherited by unkeyed expansion tiles, which expect a bool, not an offset.
class SectionList extends StatefulWidget {
  const SectionList({
    super.key,
    required this.section,
    this.holdInserts = false,
    this.padding,
    this.physics,
    required this.children,
  });
  final String section;
  final bool holdInserts;
  final EdgeInsetsGeometry? padding;
  final ScrollPhysics? physics;
  final List<Widget> children;
  @override
  State<SectionList> createState() => _SectionListState();
}

class _SectionListState extends State<SectionList> {
  final offsets = <String, double>{};

  void remember(String section, double offset) {
    offsets.remove(section);
    offsets[section] = offset;
    if (offsets.length > 24) offsets.remove(offsets.keys.first);
  }

  @override
  Widget build(BuildContext context) => _SectionBody(
    key: ValueKey(widget.section),
    list: widget,
    initial: offsets[widget.section] ?? 0,
    remember: remember,
  );
}

class _SectionBody extends StatefulWidget {
  const _SectionBody({
    super.key,
    required this.list,
    required this.initial,
    required this.remember,
  });
  final SectionList list;
  final double initial;
  final void Function(String, double) remember;
  @override
  State<_SectionBody> createState() => _SectionBodyState();
}

class _SectionBodyState extends State<_SectionBody> {
  late final controller = ScrollController(
    initialScrollOffset: widget.initial,
    keepScrollOffset: false,
    onDetach: (position) {
      if (position.hasPixels) {
        widget.remember(widget.list.section, position.pixels);
      }
    },
  );
  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  final held = <Key>{};
  @override
  void didUpdateWidget(_SectionBody oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.list.holdInserts ||
        !oldWidget.list.holdInserts ||
        !controller.hasClients ||
        controller.offset < 80) {
      held.clear();
      return;
    }
    final before = oldWidget.list.children
        .map((e) => e.key)
        .whereType<Key>()
        .toSet();
    final after = widget.list.children
        .map((e) => e.key)
        .whereType<Key>()
        .toList();
    held.retainAll(after);
    final firstExisting = after.indexWhere(
      (k) => before.contains(k) && !held.contains(k),
    );
    // Postpone only a new prefix. Never cache the old widget tree, so
    // revoked items, edits and removals take effect on the same frame.
    if (firstExisting < 0) {
      held.clear();
      return;
    }
    held.addAll(after.take(firstExisting));
  }

  @override
  Widget build(BuildContext context) {
    final list = ListView(
      controller: controller,
      padding: widget.list.padding,
      physics: widget.list.physics,
      children: held.isEmpty
          ? widget.list.children
          : widget.list.children.where((c) => !held.contains(c.key)).toList(),
    );
    if (!widget.list.holdInserts) return list;
    return Stack(
      fit: StackFit.expand,
      children: [
        list,
        if (held.isNotEmpty)
          Align(
            alignment: Alignment.topCenter,
            child: SafeArea(
              child: Padding(
                padding: const EdgeInsets.only(top: 8),
                child: FilledButton.tonalIcon(
                  icon: const Icon(Icons.arrow_upward_rounded),
                  label: Text('New items · ${held.length}'),
                  onPressed: () {
                    setState(held.clear);
                    if (MediaQuery.disableAnimationsOf(context)) {
                      controller.jumpTo(0);
                    } else {
                      controller.animateTo(
                        0,
                        duration: const Duration(milliseconds: 210),
                        curve: Curves.easeOutCubic,
                      );
                    }
                  },
                ),
              ),
            ),
          ),
      ],
    );
  }
}
