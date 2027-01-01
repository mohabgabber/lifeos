import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'native_controls.dart';

/// Fit the current workspace pane rather than the entire monitor. Keep rows in
/// reading and keyboard order, with room for longer labels and larger type.
class PaneCards extends StatelessWidget {
  const PaneCards({
    super.key,
    required this.children,
    this.minimum = 340,
    this.limit = 3,
  });
  final List<Widget> children;
  final double minimum;
  final int limit;

  @override
  Widget build(BuildContext context) {
    if (children.isEmpty) {
      return const SizedBox.shrink();
    }
    return LayoutBuilder(
      builder: (context, bounds) {
        const gutter = 16.0;
        final width = bounds.maxWidth;
        final need =
            minimum *
            math.max(1.0, MediaQuery.textScalerOf(context).scale(15) / 15);
        final count = bounds.hasBoundedWidth
            ? ((width + gutter) / (need + gutter)).floor().clamp(
                1,
                math.min(
                  math.min(limit, children.length),
                  NativeLayout.of(context, width).panes,
                ),
              )
            : 1;
        if (!bounds.hasBoundedWidth) {
          return Column(mainAxisSize: MainAxisSize.min, children: children);
        }
        final cellWidth = (width - (count - 1) * gutter) / count;
        return Wrap(
          spacing: gutter,
          runSpacing: 8,
          children: [
            for (final child in children)
              SizedBox(
                width: cellWidth,
                child: NativePaneWidth(width: cellWidth, child: child),
              ),
          ],
        );
      },
    );
  }
}
