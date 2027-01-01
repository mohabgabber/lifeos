part of 'main.dart';

Future<({Uint8List bytes, bool vision})?> _gymPhoto(
  BuildContext context,
  Uint8List original,
) async {
  final jpeg = await prepareMealPhoto(original);
  if (!context.mounted) {
    return null;
  }
  var x = const RangeValues(0, 1), y = x, vision = false;
  final accept = await showDialog<bool>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, update) => AlertDialog(
        title: const Text('Keep only the machine'),
        content: SizedBox(
          width: 460,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  'Crop out people and personal details. Your server reads the label and discards the picture.',
                ),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxHeight: 230),
                  child: Stack(
                    children: [
                      Image.memory(jpeg, fit: BoxFit.contain),
                      Positioned.fill(
                        child: CustomPaint(painter: _CropMask(x, y)),
                      ),
                    ],
                  ),
                ),
                for (final horizontal in [true, false])
                  Row(
                    children: [
                      Icon(horizontal ? Icons.swap_horiz : Icons.swap_vert),
                      Expanded(
                        child: RangeSlider(
                          values: horizontal ? x : y,
                          onChanged: (r) {
                            if (r.end - r.start > .06) {
                              update(() {
                                if (horizontal) {
                                  x = r;
                                } else {
                                  y = r;
                                }
                              });
                            }
                          },
                        ),
                      ),
                    ],
                  ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Also match the shape'),
                  subtitle: const Text(
                    'Uses Cloudflare only with Health photo analysis enabled.',
                  ),
                  value: vision,
                  onChanged: (v) => update(() => vision = v == true),
                ),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Identify'),
          ),
        ],
      ),
    ),
  );
  if (accept != true || !context.mounted) {
    return null;
  }
  return (
    bytes: await cropGymLabel(jpeg, x.start, y.start, x.end, y.end),
    vision: vision,
  );
}

class _CropMask extends CustomPainter {
  const _CropMask(this.x, this.y);
  final RangeValues x, y;
  @override
  void paint(Canvas c, Size size) {
    final area = Rect.fromLTRB(
      size.width * x.start,
      size.height * y.start,
      size.width * x.end,
      size.height * y.end,
    );
    final path = Path()
      ..fillType = PathFillType.evenOdd
      ..addRect(Offset.zero & size)
      ..addRect(area);
    c.drawPath(path, Paint()..color = Colors.black87);
    c.drawRect(
      area,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2
        ..color = mint,
    );
  }

  @override
  bool shouldRepaint(_CropMask old) => old.x != x || old.y != y;
}

class _MusclePicker extends StatelessWidget {
  const _MusclePicker(this.selected, this.onChanged, this.counts);
  final String selected;
  final ValueChanged<String> onChanged;
  final Map<String, int> counts;
  @override
  Widget build(BuildContext context) => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    title: const Text('Choose a muscle'),
    subtitle: const Text('Shading shows working sets in the last seven days.'),
    children: [
      Wrap(
        spacing: 14,
        runSpacing: 12,
        alignment: WrapAlignment.center,
        children: [
          for (final back in [false, true])
            Column(
              children: [
                Text(back ? 'Back' : 'Front'),
                SizedBox(
                  width: 142,
                  height: 260,
                  child: Stack(
                    children: [
                      const Positioned.fill(
                        child: CustomPaint(painter: _BodySketch()),
                      ),
                      for (final zone
                          in (back
                              ? [
                                  ('traps', 55, 40, 32, 25),
                                  ('lats', 46, 66, 50, 27),
                                  ('middle back', 49, 94, 44, 24),
                                  ('triceps', 19, 66, 23, 40),
                                  ('triceps', 100, 66, 23, 40),
                                  ('glutes', 43, 128, 56, 25),
                                  ('hamstrings', 40, 154, 27, 40),
                                  ('hamstrings', 75, 154, 27, 40),
                                  ('calves', 37, 204, 25, 36),
                                  ('calves', 80, 204, 25, 36),
                                ]
                              : [
                                  ('shoulders', 24, 44, 23, 24),
                                  ('shoulders', 95, 44, 23, 24),
                                  ('chest', 48, 53, 46, 27),
                                  ('biceps', 20, 69, 24, 32),
                                  ('biceps', 98, 69, 24, 32),
                                  ('forearms', 12, 103, 23, 39),
                                  ('forearms', 107, 103, 23, 39),
                                  ('abdominals', 51, 82, 40, 43),
                                  ('quadriceps', 40, 143, 28, 52),
                                  ('quadriceps', 74, 143, 28, 52),
                                ]))
                        Positioned(
                          left: zone.$2.toDouble(),
                          top: zone.$3.toDouble(),
                          width: zone.$4.toDouble(),
                          height: zone.$5.toDouble(),
                          child: Tooltip(
                            message:
                                '${zone.$1} · ${counts[zone.$1] ?? 0} sets',
                            child: Semantics(
                              button: true,
                              label: zone.$1,
                              child: GestureDetector(
                                onTap: () => onChanged(zone.$1),
                                child: AnimatedContainer(
                                  duration:
                                      MediaQuery.disableAnimationsOf(context)
                                      ? Duration.zero
                                      : const Duration(milliseconds: 180),
                                  decoration: BoxDecoration(
                                    color: zone.$1 == selected
                                        ? mint
                                        : Colors.lightBlueAccent.withValues(
                                            alpha:
                                                .16 +
                                                .06 *
                                                    math.min(
                                                      10,
                                                      counts[zone.$1] ?? 0,
                                                    ),
                                          ),
                                    borderRadius: BorderRadius.circular(14),
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ),
        ],
      ),
    ],
  );
}

class _BodySketch extends CustomPainter {
  const _BodySketch();
  @override
  void paint(Canvas c, Size size) {
    final p = Paint()
      ..color = Colors.blueGrey.withValues(alpha: .35)
      ..strokeCap = StrokeCap.round;
    c.drawCircle(const Offset(71, 20), 16, p);
    c.drawRRect(
      RRect.fromRectAndRadius(
        const Rect.fromLTWH(39, 40, 64, 111),
        const Radius.circular(24),
      ),
      p,
    );
    for (final side in [-1.0, 1.0]) {
      p.strokeWidth = 21;
      c.drawLine(Offset(71 + side * 33, 55), Offset(71 + side * 51, 148), p);
      p.strokeWidth = 27;
      c.drawLine(Offset(71 + side * 14, 145), Offset(71 + side * 23, 244), p);
    }
  }

  @override
  bool shouldRepaint(_BodySketch old) => false;
}
