part of 'main.dart';

String _breakKey(String name) => 'every${name.replaceAll(' ', '')}';
const _breaks = {
  'Look away': (
    minutes: 20,
    seconds: 20,
    icon: Icons.landscape_rounded,
    guide: 'Rest your eyes on something in the distance.',
  ),
  'Stretch': (
    minutes: 45,
    seconds: 25,
    icon: Icons.accessibility_new_rounded,
    guide: 'Let your shoulders drop. Reach gently and relax.',
  ),
  'Stand up': (
    minutes: 60,
    seconds: 30,
    icon: Icons.directions_walk_rounded,
    guide: 'Stand if you can and take a few easy steps.',
  ),
  'Drink water': (
    minutes: 60,
    seconds: 15,
    icon: Icons.water_drop_rounded,
    guide: 'Take a quiet moment for a sip of water.',
  ),
  'Breathe': (
    minutes: 90,
    seconds: 30,
    icon: Icons.air_rounded,
    guide: 'Follow the little cat. Breathe at a comfortable pace.',
  ),
};

class GuidedBreak extends StatefulWidget {
  const GuidedBreak({super.key, required this.label});
  final String label;
  @override
  State<GuidedBreak> createState() => _GuidedBreakState();
}

class _GuidedBreakState extends State<GuidedBreak>
    with SingleTickerProviderStateMixin {
  late final spec = _breaks[widget.label]!;
  late final motion = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 6),
  );
  late int left = spec.seconds;
  Timer? tick;
  @override
  void initState() {
    super.initState();
    tick = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (!mounted) {
        return;
      }
      // tick counts elapsed periods even when the UI missed a callback.
      setState(() => left = math.max(0, spec.seconds - timer.tick));
      if (left == 0) {
        timer.cancel();
        motion.stop();
        if (!windowsClient && _display['haptics'] != false) {
          unawaited(HapticFeedback.lightImpact());
        }
      }
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context) ||
        _display['motion'] == 'reduced' ||
        left == 0) {
      motion.stop();
    } else if (!motion.isAnimating) {
      motion.repeat();
    }
  }

  @override
  void dispose() {
    tick?.cancel();
    motion.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final done = left == 0;
    return Scaffold(
      body: DecoratedBox(
        decoration: const BoxDecoration(
          gradient: RadialGradient(
            center: Alignment(0, -.35),
            radius: 1.15,
            colors: [Color(0xff21454c), Color(0xff101928), Color(0xff0b121b)],
          ),
        ),
        child: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 420),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const Text(
                      'LIFEOS   /   WELLBEING',
                      style: TextStyle(
                        color: Color(0xff94e4cf),
                        letterSpacing: 2,
                        fontWeight: FontWeight.bold,
                        fontSize: 12,
                      ),
                    ),
                    const SizedBox(height: 24),
                    RepaintBoundary(
                      child: CustomPaint(
                        size: const Size(282, 204),
                        painter: _BreakCat(widget.label, motion),
                      ),
                    ),
                    const SizedBox(height: 16),
                    Text(
                      done ? 'Nicely done' : widget.label,
                      textAlign: TextAlign.center,
                      style: const TextStyle(
                        color: Colors.white,
                        fontSize: 34,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    const SizedBox(height: 12),
                    Text(
                      done ? 'Take your time getting back.' : spec.guide,
                      textAlign: TextAlign.center,
                      style: const TextStyle(
                        color: Color(0xffc4d5e2),
                        fontSize: 18,
                        height: 1.5,
                      ),
                    ),
                    const SizedBox(height: 28),
                    if (!done) ...[
                      LinearProgressIndicator(
                        value: 1 - left / spec.seconds,
                        borderRadius: BorderRadius.circular(6),
                        minHeight: 6,
                        color: const Color(0xff92e7cb),
                        backgroundColor: Colors.white12,
                      ),
                      const SizedBox(height: 16),
                      Text(
                        '${left}s',
                        style: const TextStyle(
                          color: Colors.white,
                          fontSize: 22,
                        ),
                      ),
                    ],
                    const SizedBox(height: 12),
                    if (done)
                      FilledButton.icon(
                        onPressed: () => Navigator.pop(context, true),
                        icon: const Icon(Icons.check),
                        label: const Text('Done'),
                      )
                    else
                      TextButton(
                        onPressed: () => Navigator.pop(context, false),
                        child: const Text(
                          'Skip',
                          style: TextStyle(color: Colors.white70),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _BreakCat extends CustomPainter {
  _BreakCat(this.label, this.animation) : super(repaint: animation);
  final String label;
  final Animation<double> animation;
  @override
  bool shouldRepaint(_BreakCat old) =>
      label != old.label || animation != old.animation;
  @override
  void paint(Canvas canvas, Size size) {
    final c = canvas;
    final scale = math.min(size.width / 282, size.height / 204);
    c.translate((size.width - 282 * scale) / 2, 0);
    c.scale(scale);
    final t = animation.value * math.pi * 2;
    final ease = (1 - math.cos(t)) * .5;
    final walk = label == 'Stand up',
        sip = label == 'Drink water',
        stretch = label == 'Stretch',
        window = label == 'Look away';
    const fur = Color(0xffffbf78),
        white = Color(0xffffefd4),
        stripe = Color(0xffcb6d40),
        ink = Color(0xff422d38),
        pink = Color(0xffff918b);
    void oval(double x, double y, double w, double h, Color color) =>
        c.drawOval(
          Rect.fromCenter(center: Offset(x, y), width: w, height: h),
          Paint()..color = color,
        );
    void stroke(Path path, Color color, double width) => c.drawPath(
      path,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = width
        ..strokeCap = StrokeCap.round
        ..color = color,
    );
    void line(double x, double y, double x2, double y2, Color col, double w) =>
        stroke(
          Path()
            ..moveTo(x, y)
            ..lineTo(x2, y2),
          col,
          w,
        );
    oval(141, 178, 216, 16, Colors.black26);
    if (window) {
      final frame = RRect.fromRectAndRadius(
        const Rect.fromLTWH(143, 4, 124, 122),
        const Radius.circular(22),
      );
      c.drawRRect(frame, Paint()..color = const Color(0xff609ca9));
      oval(226, 32, 28, 28, white);
      line(205, 5, 205, 125, white, 4);
      line(144, 65, 267, 65, white, 4);
      line(136, 126, 274, 126, white, 8);
    } else {
      oval(141, 100, 176 + ease * 20, 176 + ease * 20, const Color(0x1822e0c0));
    }
    c.save();
    if (walk) {
      c.translate(-18 + 36 * ease, 0);
    }
    final hip = stretch ? 110.0 - 21 * ease : 133.0;
    final headX = stretch
        ? 174 + 22 * ease
        : sip
        ? 183.0
        : window
        ? 163.0
        : walk
        ? 174.0
        : 141.0;
    final headY = stretch
        ? 106 + 21 * ease
        : sip
        ? 109 + 13 * ease
        : walk
        ? 85 + 4 * math.sin(4 * t)
        : 78 - 4 * ease;
    stroke(
      Path()
        ..moveTo(99, hip + 8)
        ..cubicTo(33, hip + 27, 29, hip - 62, 58 + 10 * ease, hip - 73),
      fur,
      17,
    );
    oval(58 + 10 * ease, hip - 73, 18, 18, white);
    for (final side in [-1, 1]) {
      final foot = walk ? side * 15 * math.sin(3 * t) : 0.0;
      final lift = walk ? math.max(0.0, side * 9 * math.cos(3 * t)) : 0.0;
      line(103, hip, 96 + foot, 165 - lift, side < 0 ? stripe : fur, 19);
      oval(100 + foot, 169 - lift, 25, 14, white);
      final reach = stretch ? 37 * ease : 0.0;
      line(
        headX - 18,
        headY + 25,
        headX - 16 + reach - foot,
        166 - lift,
        side < 0 ? stripe : fur,
        19,
      );
      oval(headX - 13 + reach - foot, 170 - lift, 27, 14, white);
    }
    stroke(
      Path()
        ..moveTo(99, hip)
        ..quadraticBezierTo(132, hip - 13, headX - 14, headY + 39),
      fur,
      62 + 6 * ease,
    );
    oval(101, hip, 65, 65, fur);
    if (!stretch && !walk && !sip) {
      oval(142, 133, 55, 70 + 6 * ease, white);
    }
    c.save();
    c.translate(headX, headY);
    if (sip) {
      c.rotate(.24);
    }
    for (final side in [-1.0, 1.0]) {
      c.drawPath(
        Path()
          ..moveTo(42 * side, -7)
          ..lineTo(39 * side, -48)
          ..lineTo(9 * side, -25)
          ..close(),
        Paint()..color = fur,
      );
      c.drawPath(
        Path()
          ..moveTo(35 * side, -14)
          ..lineTo(35 * side, -37)
          ..lineTo(19 * side, -24)
          ..close(),
        Paint()..color = pink,
      );
    }
    oval(0, 0, 94, 75, fur);
    oval(0, 16, 66, 38, white);
    for (final x in [-11.0, 0.0, 11.0]) {
      line(x, -33, x * .8, -24, stripe, 5);
    }
    final gaze = window ? 12.0 + ease * 3 : 0.0;
    for (final side in [-1.0, 1.0]) {
      final x = side * 18 + gaze;
      if (window || walk) {
        oval(x, 1, 7, 11, ink);
        oval(x + 1, -2, 2.5, 3, white);
      } else {
        stroke(
          Path()
            ..moveTo(x - 6, 0)
            ..quadraticBezierTo(x, 6, x + 6, 0),
          ink,
          3,
        );
      }
      oval(x, 10, 12, 6, pink);
      stroke(
        Path()
          ..moveTo(gaze, 14)
          ..quadraticBezierTo(gaze + 4 * side, 21, gaze + 9 * side, 16),
        ink,
        2,
      );
      line(34 * side, 9, 51 * side, 6, white, 1.6);
      line(34 * side, 13, 50 * side, 17, white, 1.6);
    }
    oval(gaze, 12, 8, 6, ink);
    c.restore();
    if (sip) {
      oval(197, 163, 77, 34, const Color(0xff65bcca));
      oval(197, 155, 78, 14, const Color(0xffbcf8ef));
      oval(197, 155, 59, 8, const Color(0xff399eac));
    }
    c.restore();
  }
}
