part of 'careers.dart';

class _SeriesChart extends StatefulWidget {
  const _SeriesChart({
    required this.values,
    required this.labels,
    required this.tint,
    this.compare = const [],
    this.compareLabel = 'Buy & hold',
    this.percent = false,
    this.decimals = 2,
    this.focus,
  });
  final String compareLabel;
  final List<double> values, compare;
  final List<String> labels;
  final Color tint;
  final bool percent;
  final int decimals;
  final int? focus;
  @override
  State<_SeriesChart> createState() => _SeriesChartState();
}

class _SeriesChartState extends State<_SeriesChart>
    with SingleTickerProviderStateMixin {
  int? index;
  late final AnimationController transition;
  late List<double> previous, previousCompare, latest, latestCompare;
  late List<String> dates;
  bool animate = false;
  @override
  void initState() {
    super.initState();
    transition = AnimationController(
      vsync: this,
      value: 1,
      duration: const Duration(milliseconds: 300),
    );
    previous = latest = List.of(widget.values);
    previousCompare = latestCompare = List.of(widget.compare);
    dates = List.of(widget.labels);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    animate = LifeSurfaces.motion(context) != Duration.zero;
    if (!animate && transition.value != 1) {
      transition.value = 1;
    }
  }

  @override
  void didUpdateWidget(_SeriesChart oldWidget) {
    super.didUpdateWidget(oldWidget);
    final sameAxis =
        oldWidget.percent == widget.percent && listEquals(dates, widget.labels);
    if (sameAxis &&
        listEquals(latest, widget.values) &&
        listEquals(latestCompare, widget.compare)) {
      return;
    }
    final interpolate =
        animate &&
        sameAxis &&
        latest.length == widget.values.length &&
        latestCompare.length == widget.compare.length &&
        latest.length >= 2;
    final fraction = Curves.easeOutCubic.transform(transition.value);
    // Take the visible curve as the next origin when input changes mid-flight.
    previous = interpolate
        ? careerChartValues(previous, latest, fraction)
        : List.of(widget.values);
    previousCompare = interpolate
        ? careerChartValues(previousCompare, latestCompare, fraction)
        : List.of(widget.compare);
    latest = List.of(widget.values);
    latestCompare = List.of(widget.compare);
    dates = List.of(widget.labels);
    if (!sameAxis) {
      index = null;
    }
    if (interpolate) {
      transition.forward(from: 0);
    } else {
      transition.value = 1;
    }
  }

  @override
  void dispose() {
    transition.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final n = widget.values.length;
    if (n < 2) {
      return const Text('No observations for this range.');
    }
    final i = (widget.focus ?? index ?? n - 1).clamp(0, n - 1);
    final scheme = Theme.of(context).colorScheme;
    final comparison = scheme.brightness == Brightness.dark
        ? const Color(0xffb3a4fb)
        : const Color(0xff7752b2);
    String val(double v) =>
        widget.percent ? _pct(v) : _number(v, widget.decimals);
    return LayoutBuilder(
      builder: (ctx, b) {
        void hover(Offset offset) {
          final v =
              (((offset.dx - 61) / math.max(1, b.maxWidth - 77)) * (n - 1))
                  .round()
                  .clamp(0, n - 1);
          if (index != v && widget.focus == null) {
            setState(() => index = v);
          }
        }

        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Wrap(
              spacing: 16,
              runSpacing: 6,
              children: [
                Text(
                  widget.labels[i],
                  style: TextStyle(color: scheme.onSurfaceVariant),
                ),
                Text(
                  val(widget.values[i]),
                  style: TextStyle(
                    color: widget.tint,
                    fontWeight: FontWeight.bold,
                  ),
                ),
                if (widget.compare.isNotEmpty)
                  Text(
                    '${widget.compareLabel}  ${val(widget.compare[i])}',
                    style: TextStyle(color: comparison),
                  ),
              ],
            ),
            const SizedBox(height: 12),
            Semantics(
              label: widget.labels[i],
              value: val(widget.values[i]),
              increasedValue: i < n - 1 ? val(widget.values[i + 1]) : null,
              decreasedValue: i > 0 ? val(widget.values[i - 1]) : null,
              onIncrease: widget.focus != null || i == n - 1
                  ? null
                  : () => setState(() => index = i + 1),
              onDecrease: widget.focus != null || i == 0
                  ? null
                  : () => setState(() => index = i - 1),
              child: Focus(
                canRequestFocus: widget.focus == null,
                onKeyEvent: (_, e) {
                  if (e is KeyUpEvent) {
                    return KeyEventResult.ignored;
                  }
                  final step = e.logicalKey == LogicalKeyboardKey.arrowLeft
                      ? -1
                      : e.logicalKey == LogicalKeyboardKey.arrowRight
                      ? 1
                      : 0;
                  if (step == 0) {
                    return KeyEventResult.ignored;
                  }
                  setState(() => index = (i + step).clamp(0, n - 1));
                  return KeyEventResult.handled;
                },
                child: MouseRegion(
                  onHover: (e) => hover(e.localPosition),
                  child: GestureDetector(
                    onTapDown: (e) => hover(e.localPosition),
                    onHorizontalDragUpdate: (e) => hover(e.localPosition),
                    child: RepaintBoundary(
                      child: AnimatedBuilder(
                        animation: transition,
                        builder: (ctx, _) {
                          final fraction = Curves.easeOutCubic.transform(
                            transition.value,
                          );
                          return CustomPaint(
                            size: Size(
                              b.maxWidth,
                              b.maxWidth > 740 ? 320 : 226,
                            ),
                            painter: _Curve(
                              widget,
                              i,
                              scheme.onSurfaceVariant,
                              comparison,
                              DefaultTextStyle.of(ctx).style.fontFamily,
                              careerChartValues(previous, latest, fraction),
                              careerChartValues(
                                previousCompare,
                                latestCompare,
                                fraction,
                              ),
                            ),
                          );
                        },
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}

List<double> careerChartValues(List<double> from, List<double> to, double t) {
  if (t >= 1 || from.length != to.length) {
    return to;
  }
  if (t <= 0) {
    return from;
  }
  return List<double>.generate(
    to.length,
    (i) => from[i] * (1 - t) + to[i] * t,
    growable: false,
  );
}

class _Curve extends CustomPainter {
  const _Curve(
    this.chart,
    this.focus,
    this.fg,
    this.alt,
    this.fontFamily,
    this.samples,
    this.comparison,
  );
  final List<double> samples, comparison;
  final String? fontFamily;
  final _SeriesChart chart;
  final int focus;
  final Color fg, alt;
  @override
  void paint(Canvas c, Size size) {
    if (size.width < 100) {
      return;
    }
    final all = chart.values.followedBy(chart.compare);
    final lo = all.reduce(math.min), hi = all.reduce(math.max);
    final delta = hi == lo ? 1 : (hi - lo) * .08;
    final area = Rect.fromLTRB(61, 9, size.width - 16, size.height - 30);
    final n = chart.values.length;
    double x(int i) => area.left + area.width * i / (n - 1);
    double y(double v) =>
        area.bottom - (v - lo + delta) * area.height / (hi - lo + 2 * delta);
    final p = Paint()
      ..color = fg.withValues(alpha: .2)
      ..strokeWidth = 1;
    void text(String label, double left, double top, {double fraction = 0}) {
      final t = TextPainter(
        text: TextSpan(
          text: label,
          style: TextStyle(fontSize: 11, color: fg, fontFamily: fontFamily),
        ),
        textDirection: TextDirection.ltr,
      )..layout();
      t.paint(
        c,
        Offset(
          (left - t.width * fraction)
              .clamp(0, math.max(0, size.width - t.width))
              .toDouble(),
          top - t.height / 2,
        ),
      );
    }

    for (var i = 0; i <= 4; i++) {
      final v = lo + (hi - lo) * i / 4;
      if (hi == lo && i != 2) {
        continue;
      }
      text(
        chart.percent
            ? '${_number(v * 100, 1)}%'
            : _number(
                v,
                chart.decimals > 2
                    ? chart.decimals
                    : hi < 10
                    ? 2
                    : 1,
              ),
        area.left - 8,
        y(v),
        fraction: 1,
      );
      for (double k = area.left; k < area.right; k += 8) {
        c.drawLine(Offset(k, y(v)), Offset(k + 5, y(v)), p);
      }
    }
    for (final i in [0, if (size.width > 355 && n > 2) n ~/ 2, n - 1]) {
      text(
        chart.labels[i].split(' · ').last,
        x(i),
        area.bottom + 17,
        fraction: i == 0
            ? 0
            : i == n - 1
            ? 1
            : .5,
      );
    }
    void curve(List<double> series, Color tint, bool fill) {
      final line = Path()..moveTo(x(0), y(series.first));
      for (var i = 1; i < n; i++) {
        line.lineTo(x(i), y(series[i]));
      }
      if (fill) {
        final wash = Path.from(line)
          ..lineTo(area.right, area.bottom)
          ..lineTo(area.left, area.bottom)
          ..close();
        c.drawPath(
          wash,
          Paint()
            ..shader = LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                tint.withValues(alpha: .25),
                tint.withValues(alpha: .01),
              ],
            ).createShader(area),
        );
      }
      c.drawPath(
        line,
        Paint()
          ..color = tint
          ..strokeWidth = fill ? 2 : 1.4
          ..style = PaintingStyle.stroke
          ..strokeJoin = StrokeJoin.round,
      );
      c.drawCircle(
        Offset(x(focus), y(series[focus])),
        4.5,
        Paint()..color = tint,
      );
    }

    c.drawLine(
      Offset(x(focus), area.top),
      Offset(x(focus), area.bottom),
      p..color = fg.withValues(alpha: .52),
    );
    // Use the final data for labels and axes from the first frame onward.
    // Curves can start outside the new range after a large edit.
    c.save();
    c.clipRect(area.inflate(5));
    if (comparison.isNotEmpty) {
      curve(comparison, alt, false);
    }
    curve(samples, chart.tint, true);
    c.restore();
  }

  @override
  bool shouldRepaint(_Curve old) =>
      old.samples != samples ||
      old.comparison != comparison ||
      old.alt != alt ||
      old.chart != chart ||
      old.focus != focus ||
      old.fg != fg ||
      old.fontFamily != fontFamily;
}
