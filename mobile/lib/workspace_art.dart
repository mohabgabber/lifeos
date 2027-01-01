// Original line art for the LifeOS workspaces. Paint in logical coordinates
// so the same motif stays crisp on a phone, split pane or scaled display.
import 'dart:math' as math;

import 'package:flutter/material.dart';

/// A static, paint-only background. The child keeps its element, hit area
/// and scroll state when appearance, privacy, size or contrast changes.
class WorkspaceArt extends StatelessWidget {
  const WorkspaceArt({
    super.key,
    required this.app,
    required this.child,
    this.accent,
    this.feature = false,
    this.quiet = false,
    this.radius = 0,
  });
  final String app;
  final Widget child;
  final Color? accent;
  final bool feature, quiet;
  final double radius;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final palette = theme.colorScheme;
    final enabled =
        !quiet &&
        !MediaQuery.highContrastOf(context) &&
        (feature || theme.scaffoldBackgroundColor != Colors.black);
    return Stack(
      fit: StackFit.passthrough,
      children: [
        if (enabled)
          Positioned.fill(
            child: IgnorePointer(
              child: ExcludeSemantics(
                child: Align(
                  alignment: Alignment.topCenter,
                  child: ConstrainedBox(
                    constraints: BoxConstraints(maxHeight: feature ? 144 : 216),
                    child: RepaintBoundary(
                      child: CustomPaint(
                        size: Size.infinite,
                        painter: _Scene(
                          app,
                          accent ?? palette.primary,
                          palette.brightness,
                          Directionality.of(context),
                          feature,
                          radius,
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        // Keep this Material at the same depth even with contrast enabled.
        // Ripples and focus/hover highlights must appear above the artwork.
        Material(type: MaterialType.transparency, child: child),
      ],
    );
  }
}

class _Scene extends CustomPainter {
  const _Scene(
    this.app,
    this.accent,
    this.brightness,
    this.direction,
    this.feature,
    this.radius,
  );
  final String app;
  final Color accent;
  final Brightness brightness;
  final TextDirection direction;
  final bool feature;
  final double radius;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final dark = brightness == Brightness.dark;
    final under = Color(switch (app) {
      'music' || 'learning' || 'daily' => dark ? 0xffa291ff : 0xff563dbc,
      'finance' || 'shield' || 'careers' => dark ? 0xff65c9f8 : 0xff2355ab,
      'cinema' || 'projects' || 'diary' => dark ? 0xffff936d : 0xffb63524,
      'toolbox' || 'hobbies' => dark ? 0xffffcc71 : 0xff975600,
      'health' => dark ? 0xff39e3bb : 0xff046b64,
      _ => dark ? 0xff91caff : 0xff295e8f,
    });
    final bounds = Offset.zero & size;
    canvas.save();
    if (radius == 0) {
      canvas.clipRect(bounds);
    } else {
      canvas.clipRRect(
        RRect.fromRectAndRadius(bounds, Radius.circular(radius)),
      );
    }
    if (direction == TextDirection.rtl) {
      canvas.translate(size.width, 0);
      canvas.scale(-1, 1);
    }
    final start = Offset(size.width * .87, -size.height * .24);
    canvas.drawRect(
      bounds,
      Paint()
        ..shader =
            RadialGradient(
              colors: [
                under.withValues(alpha: feature ? .18 : .085),
                accent.withValues(alpha: 0),
              ],
            ).createShader(
              Rect.fromCircle(center: start, radius: size.height * 1.25),
            ),
    );
    final scale = math.min(size.width * .54 / 210, size.height / 132);
    canvas.translate(size.width - 210 * scale, 0);
    canvas.scale(scale);
    final pen = Paint()
      ..style = PaintingStyle.stroke
      ..strokeJoin = StrokeJoin.round
      ..strokeCap = StrokeCap.round
      ..strokeWidth = 1.7
      ..shader = LinearGradient(
        begin: Alignment.topRight,
        end: Alignment.bottomLeft,
        colors: [
          under.withValues(alpha: feature ? .38 : .14),
          accent.withValues(alpha: feature ? .23 : .075),
          accent.withValues(alpha: 0),
        ],
        stops: const [0, .46, .96],
      ).createShader(const Rect.fromLTWH(0, 0, 210, 124));
    void line(double x, double y, double xx, double yy) =>
        canvas.drawLine(Offset(x, y), Offset(xx, yy), pen);
    void tile(double x, double y, double w, double h, [double r = 5]) =>
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            Rect.fromLTWH(x, y, w, h),
            Radius.circular(r),
          ),
          pen,
        );
    void ring(double x, double y, double r) =>
        canvas.drawCircle(Offset(x, y), r, pen);
    switch (app) {
      case 'finance':
        for (final (x, y, n) in const [
          (66.0, 58.0, 3),
          (108.0, 38.0, 5),
          (150.0, 18.0, 7),
        ]) {
          canvas.drawOval(Rect.fromLTWH(x, y, 38, 13), pen);
          for (var i = 0; i < n; ++i) {
            final bottom = y + 16.5 + i * 10;
            canvas.drawPath(
              Path()
                ..moveTo(x, bottom - 10)
                ..lineTo(x, bottom)
                ..cubicTo(x, bottom + 9, x + 38, bottom + 9, x + 38, bottom)
                ..lineTo(x + 38, bottom - 10),
              pen,
            );
          }
        }
      case 'careers':
        for (var i = 0; i < 9; ++i) {
          final y = i * 5.0;
          canvas.drawPath(
            Path()
              ..moveTo(0, 68 + y)
              ..cubicTo(69, 69 - y, 85, 133 - y, 122, 46 + y * .32)
              ..cubicTo(143, -8 + y * .32, 156, 58 + y, 223, 4 + y),
            pen,
          );
        }
      case 'projects':
        for (final (x, y, w) in const [
          (45.0, 16.0, 64.0),
          (86.0, 45.0, 81.0),
          (70.0, 74.0, 54.0),
        ]) {
          tile(x, y, w, 12, 6);
        }
        line(109, 22, 127, 22);
        line(127, 22, 127, 45);
        line(167, 51, 182, 51);
        line(182, 51, 182, 80);
        line(182, 80, 165, 80);
        line(124, 80, 139, 80);
        canvas.drawPath(
          Path()
            ..moveTo(139, 80)
            ..lineTo(152, 67)
            ..lineTo(165, 80)
            ..lineTo(152, 93)
            ..close(),
          pen,
        );
      case 'music':
        for (final radius in const [
          6.0,
          22.0,
          36.0,
          42.0,
          48.0,
          54.0,
          60.0,
          66.0,
        ]) {
          ring(158, 35, radius);
        }
        line(59, 74, 86, 27);
        line(86, 27, 116, 16);
        ring(59, 74, 7);
      case 'cinema':
        for (var i = 0; i < 3; ++i) {
          final x = 36.0 + 67 * i;
          tile(x, 23, 62, 44);
          for (var j = 0; j < 4; ++j) {
            tile(x + j * 16.0, 10, 9, 6, 1);
            tile(x + j * 16.0, 74, 9, 6, 1);
          }
        }
      case 'health':
        canvas.drawPath(
          Path()
            ..moveTo(22, 58)
            ..lineTo(71, 58)
            ..lineTo(91, 29)
            ..lineTo(114, 94)
            ..lineTo(143, 12)
            ..lineTo(159, 58)
            ..lineTo(213, 58),
          pen,
        );
        ring(143, 48, 55);
        ring(143, 48, 48);
      case 'daily':
        ring(137, 42, 64);
        ring(137, 42, 58);
        for (var i = 0; i < 12; i++) {
          final v = Offset.fromDirection(i * math.pi / 6);
          canvas.drawLine(
            const Offset(137, 42) + v * 48,
            const Offset(137, 42) + v * 52,
            pen,
          );
        }
        line(137, 42, 120, 19);
        line(137, 42, 175, 34);
      case 'learning' || 'diary':
        for (final dx in [-1.0, 1.0]) {
          for (var j = 0; j < 4; j++) {
            final y = 27.0 + 7 * j;
            canvas.drawPath(
              Path()
                ..moveTo(122, y)
                ..quadraticBezierTo(122 + dx * 32, y - 19, 122 + dx * 65, y - 9)
                ..relativeLineTo(0, 50)
                ..quadraticBezierTo(122 + dx * 32, y + 31, 122, y + 50)
                ..close(),
              pen,
            );
          }
        }
      case 'hobbies':
        for (final (x, y) in const [(93.0, 20.0), (142.0, 45.0)]) {
          tile(x, y, 48, 48, 10);
          ring(x + 11, y + 11, 3);
          ring(x + 37, y + 37, 3);
          if (y == 20) {
            ring(x + 37, y + 11, 3);
            ring(x + 11, y + 37, 3);
          }
          ring(x + 24, y + 24, 3);
        }
      case 'shield':
        for (var j = 0; j < 5; ++j) {
          final s = 57.0 - 8 * j;
          canvas.drawPath(
            Path()
              ..moveTo(136, 44 - s)
              ..lineTo(136 + s, 44 - s * .66)
              ..quadraticBezierTo(136 + s, 44 + s * .53, 136, 44 + s)
              ..quadraticBezierTo(136 - s, 44 + s * .53, 136 - s, 44 - s * .66)
              ..close(),
            pen,
          );
        }
      case 'toolbox':
        tile(72, 12, 91, 70, 10);
        tile(124, 38, 64, 51, 10);
        ring(151, 40, 31);
        line(42, 73, 166, 11);
      default:
        for (var i = 0; i < 3; ++i) {
          final y = 21.0 + i * 27;
          final x = const [147.0, 90.0, 165.0][i];
          line(35, y, x - 7, y);
          ring(x, y, 7);
          line(x + 7, y, 197, y);
        }
    }
    canvas.restore();
  }

  @override
  bool shouldRepaint(_Scene oldDelegate) =>
      app != oldDelegate.app ||
      accent != oldDelegate.accent ||
      feature != oldDelegate.feature ||
      brightness != oldDelegate.brightness ||
      direction != oldDelegate.direction ||
      radius != oldDelegate.radius;
}
