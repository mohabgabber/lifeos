// Copyright 2027 Mohab Gabber. Original vector illustrations for LifeOS.
import 'dart:math' as math;

import 'package:flutter/material.dart';

class HorizonArt extends CustomPainter {
  const HorizonArt(this.day);
  final bool day;
  @override
  void paint(Canvas c, Size s) {
    final w = s.width, h = s.height;
    if (w <= 0 || h <= 0) return;
    final sky = day
        ? const [Color(0xff2876af), Color(0xff91d5e6), Color(0xffffca98)]
        : const [Color(0xff111c4d), Color(0xff5a539f), Color(0xffdf95ab)];
    c.drawRect(
      Offset.zero & s,
      Paint()
        ..shader = LinearGradient(
          begin: Alignment.topCenter,
          end: const Alignment(0, .46),
          colors: sky,
        ).createShader(Offset.zero & s),
    );
    final rand = math.Random(728);
    final sun = Offset(w * .73, h * .38);
    final r = math.min(h * .155, w * .10);
    if (!day) {
      for (var i = 0; i < 86; i++) {
        final p = Offset(rand.nextDouble() * w, rand.nextDouble() * h * .55);
        if ((p - sun).distance > r * 1.28) {
          c.drawCircle(
            p,
            .3 + rand.nextDouble(),
            Paint()..color = const Color(0xbdeeffff),
          );
        }
      }
    }
    final glow = day ? const Color(0xffffe8aa) : const Color(0xffc6e6ff);
    c.drawCircle(
      sun,
      r * 3,
      Paint()
        ..shader = RadialGradient(
          colors: [glow.withValues(alpha: .7), glow.withValues(alpha: 0)],
        ).createShader(Rect.fromCircle(center: sun, radius: r * 3)),
    );
    c.drawCircle(
      sun,
      r,
      Paint()..color = day ? const Color(0xfffffad9) : const Color(0xffeffdff),
    );
    for (var i = 0; i < 9; i++) {
      final start = rand.nextDouble() * w;
      final top = (.14 + rand.nextDouble() * .36) * h;
      c.drawOval(
        Rect.fromCenter(
          center: Offset(start, top),
          width: (.035 + rand.nextDouble() * .13) * w,
          height: 1 + rand.nextDouble() * 4,
        ),
        Paint()..color = Color(day ? 0x49fff9ed : 0x27d5cbff),
      );
    }
    final ridges = day
        ? const [0xff80abbf, 0xff527f9b, 0xff295773, 0xff143752]
        : const [0xff676699, 0xff45487a, 0xff283861, 0xff10243f];
    for (int band = 0; band < 4; band++) {
      final path = Path()..moveTo(0, h);
      for (int i = 0; i <= 72; i++) {
        final t = i / 72;
        final y =
            h *
            (.51 +
                band * .116 +
                math.sin(t * 13.5 + band * .87) * .086 +
                math.cos(t * 34 + band * 5) * .025 +
                rand.nextDouble() * .027);
        path.lineTo(w * t, y);
      }
      path.lineTo(w, h);
      c.drawPath(path..close(), Paint()..color = Color(ridges[band]));
    }
    for (int i = 0; i < 48; i++) {
      final x = rand.nextDouble() * w;
      final height =
          h *
          (.08 + .35 * math.pow((x / w - .65).abs(), .7) * rand.nextDouble());
      final tree = Path()..moveTo(x, h - height);
      for (final side in [1, -1]) {
        tree.moveTo(x, h - height);
        for (int j = 1; j <= 4; j++) {
          tree.lineTo(x + side * height * .046 * j, h - height * (1 - .25 * j));
          tree.lineTo(
            x + side * height * .018 * j,
            h - height * (1.135 - .25 * j),
          );
        }
        tree.lineTo(x, h);
        tree.close();
      }
      c.drawPath(tree, Paint()..color = const Color(0xff0b2337));
    }
  }

  @override
  bool shouldRepaint(HorizonArt old) => day != old.day;
}

class ReleaseKitten extends CustomPainter {
  const ReleaseKitten();
  @override
  void paint(Canvas c, Size size) {
    final k = math.min(size.width / 240, size.height / 160);
    c.save();
    c.translate((size.width - 240 * k) / 2, size.height - 160 * k);
    c.scale(k);
    const cream = Color(0xfffff0d4),
        ink = Color(0xff35283a),
        apricot = Color(0xffff9e54),
        pink = Color(0xfffa817b);
    final p = Paint();
    void oval(double x, double y, double w, double h, Color color) =>
        c.drawOval(
          Rect.fromCenter(center: Offset(x, y), width: w, height: h),
          p..color = color,
        );
    void line(Path path, Color color, double width) => c.drawPath(
      path,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = width
        ..strokeCap = StrokeCap.round,
    );
    void star(double x, double y, double radius) {
      final path = Path()
        ..moveTo(x - radius, y)
        ..quadraticBezierTo(x, y, x, y - radius * 1.45)
        ..quadraticBezierTo(x, y, x + radius, y)
        ..quadraticBezierTo(x, y, x, y + radius * 1.45)
        ..quadraticBezierTo(x, y, x - radius, y);
      c.drawPath(path, p..color = const Color(0xffacffdb));
    }

    star(31, 77, 8);
    star(198, 24, 7);
    star(215, 69, 4);
    star(64, 15, 4);
    line(
      Path()
        ..moveTo(159, 150)
        ..cubicTo(231, 145, 225, 94, 207, 103),
      apricot,
      18,
    );
    line(
      Path()
        ..moveTo(213, 104)
        ..quadraticBezierTo(211, 101, 207, 103),
      cream,
      18,
    );
    oval(120, 155, 105, 94, apricot);
    oval(120, 159, 66, 72, cream);
    for (final dir in [1.0, -1.0]) {
      c.save();
      c.translate(120, 0);
      c.scale(dir, 1);
      c.drawPath(
        Path()
          ..moveTo(20, 48)
          ..quadraticBezierTo(54, 6, 59, 20)
          ..quadraticBezierTo(68, 47, 64, 80)
          ..close(),
        p..color = apricot,
      );
      c.drawPath(
        Path()
          ..moveTo(32, 50)
          ..quadraticBezierTo(52, 26, 54, 32)
          ..lineTo(59, 62)
          ..close(),
        p..color = pink,
      );
      c.restore();
    }
    final head = Rect.fromLTRB(51, 38, 189, 138);
    c.drawRRect(
      RRect.fromRectAndRadius(head, const Radius.circular(50)),
      Paint()
        ..shader = const LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [Color(0xffffba64), apricot],
        ).createShader(head),
    );
    oval(120, 117, 82, 43, cream);
    for (final x in [-13, 0, 13]) {
      line(
        Path()
          ..moveTo(120.0 + x, 41)
          ..lineTo(120.0 + x * .9, x == 0 ? 58 : 51),
        const Color(0xffda7034),
        6,
      );
    }
    for (final dir in [1.0, -1.0]) {
      c.save();
      c.translate(120, 0);
      c.scale(dir, 1);
      oval(28, 84, 17, 23, ink);
      oval(25, 80, 6, 6, Colors.white);
      oval(46, 102, 15, 7, pink);
      line(
        Path()
          ..moveTo(0, 107)
          ..quadraticBezierTo(5, 117, 13, 110),
        ink,
        3,
      );
      for (int j = 0; j < 3; j++) {
        line(
          Path()
            ..moveTo(50, 107.0 + j * 4)
            ..lineTo(78, 100.0 + j * 10),
          cream,
          1.6,
        );
      }
      oval(44, 149, 39, 20, cream);
      for (final x in [40.0, 48.0]) {
        line(
          Path()
            ..moveTo(x, 153)
            ..lineTo(x, 157),
          const Color(0xffdcab82),
          2,
        );
      }
      c.restore();
    }
    oval(120, 104, 12, 8, ink);
    c.restore();
  }

  @override
  bool shouldRepaint(ReleaseKitten old) => false;
}
