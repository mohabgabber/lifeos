part of 'main.dart';

bool _isBar(Json p) =>
    ['open', 'high', 'low', 'close'].every((k) => p[k] != null);

bool consecutiveMarketDates(String from, String to, String interval) {
  final a = DateTime.parse('${from}T00:00:00Z'),
      b = DateTime.parse('${to}T00:00:00Z');
  final days = b.difference(a).inDays;
  if (days <= 0) return false;
  return switch (interval) {
    'month' => (b.year - a.year) * 12 + b.month - a.month == 1,
    'week' => days == 7,
    _ => days == 1,
  };
}

// Prices arrive as exact decimal strings. Keep those intact in the inspector
// and export, and round the percentage only once, to a basis point.
String marketReturn(String first, String last) {
  final a = first.split('.'), b = last.split('.');
  final scale = math.max(a.last.length, b.last.length);
  BigInt scaled(List<String> v) =>
      BigInt.parse(v.first + (v.length > 1 ? v.last : '').padRight(scale, '0'));
  final start = scaled(a);
  if (start <= BigInt.zero) return 'Unavailable';
  final delta = scaled(b) - start;
  final points = (delta.abs() * BigInt.from(10000) + (start >> 1)) ~/ start;
  final text = points.toString().padLeft(3, '0');
  return "${points == BigInt.zero
      ? ''
      : delta.isNegative
      ? '−'
      : '+'}${text.substring(0, text.length - 2)}.${text.substring(text.length - 2)}%";
}

class _MarketChart extends StatefulWidget {
  const _MarketChart({
    super.key,
    required this.points,
    required this.candles,
    required this.interval,
    required this.currency,
    required this.nativeCurrency,
  });
  final List<Json> points;
  final bool candles;
  final String interval;
  final String currency, nativeCurrency;
  @override
  State<_MarketChart> createState() => _MarketChartState();
}

class _MarketChartState extends State<_MarketChart> {
  int offset = 0;
  late int count = widget.points.length, selected = count - 1;
  int beforeCount = 0, beforeOffset = 0;
  double anchor = 0;
  bool expanded = false;

  void select(double x, double width) => setState(() {
    selected = offset + (x / width * count).floor().clamp(0, count - 1);
  });

  @override
  Widget build(BuildContext context) {
    final data = widget.points.sublist(offset, offset + count);
    final focus = widget.points[selected];
    final gaps = List.generate(
      count,
      (i) =>
          i > 0 &&
          !consecutiveMarketDates(
            data[i - 1]['date'],
            data[i]['date'],
            widget.interval,
          ),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (count > 1)
          Text(
            "Visible change · ${marketReturn(data.first['close'], data.last['close'])}",
            style: labelStyle,
          ),
        gap(8),
        LayoutBuilder(
          builder: (context, box) {
            final width = box.maxWidth;
            return Semantics(
              label: 'Price chart. History is available below.',
              child: GestureDetector(
                behavior: HitTestBehavior.opaque,
                onTapUp: (e) => select(e.localPosition.dx, width),
                onLongPressStart: (e) => select(e.localPosition.dx, width),
                onLongPressMoveUpdate: (e) => select(e.localPosition.dx, width),
                onScaleStart: (e) {
                  anchor = e.localFocalPoint.dx / width;
                  beforeCount = count;
                  beforeOffset = offset;
                },
                onScaleUpdate: (e) {
                  final n = widget.points.length;
                  setState(() {
                    count = (beforeCount / e.scale.clamp(.01, 100))
                        .round()
                        .clamp(math.min(n, 3), n);
                    offset =
                        (beforeOffset +
                                anchor * beforeCount -
                                e.localFocalPoint.dx / width * count)
                            .round()
                            .clamp(0, n - count);
                    selected = selected.clamp(offset, offset + count - 1);
                  });
                },
                child: SizedBox(
                  width: width,
                  height: expanded ? 280 : 162,
                  child: CustomPaint(
                    painter: _HistoryPainter(
                      data,
                      gaps,
                      selected - offset,
                      widget.candles,
                    ),
                  ),
                ),
              ),
            );
          },
        ),
        Wrap(
          alignment: WrapAlignment.spaceBetween,
          children: [
            Text(data.first['date'], style: muted),
            if (count > 1) Text(data.last['date'], style: muted),
          ],
        ),
        if (gaps.contains(true))
          Text(
            'A break marks dates without observations, including market closures.',
            style: muted,
          ),
        Wrap(
          alignment: WrapAlignment.spaceBetween,
          children: [
            IconButton(
              tooltip: 'Previous observation',
              onPressed: selected > 0
                  ? () => setState(() {
                      selected--;
                      if (selected < offset) offset--;
                    })
                  : null,
              icon: const Icon(Icons.chevron_left),
            ),
            IconButton(
              tooltip: 'Reset chart',
              onPressed: () => setState(() {
                offset = 0;
                count = widget.points.length;
                selected = count - 1;
              }),
              icon: const Icon(Icons.restart_alt),
            ),
            IconButton(
              tooltip: expanded ? 'Collapse chart' : 'Expand chart',
              onPressed: () => setState(() => expanded = !expanded),
              icon: Icon(
                expanded ? Icons.close_fullscreen : Icons.open_in_full,
              ),
            ),
            IconButton(
              tooltip: 'Next observation',
              onPressed: selected < widget.points.length - 1
                  ? () => setState(() {
                      selected++;
                      if (selected >= offset + count) offset++;
                    })
                  : null,
              icon: const Icon(Icons.chevron_right),
            ),
          ],
        ),
        Semantics(
          liveRegion: true,
          child: Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: bg,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  "${focus['date']} · ${focus['partial'] == true ? 'Partial' : 'Close'} ${focus['close']} ${widget.currency}",
                  style: labelStyle,
                ),
                if (focus['nativeClose'] != null) ...[
                  Text(
                    "Native close · ${widget.nativeCurrency} ${focus['nativeClose']}",
                    style: muted,
                  ),
                  Text(
                    "${focus['fxRate']} ${widget.currency}/${widget.nativeCurrency} · ${focus['fxDate']} · ${focus['fxSource']}",
                    style: muted,
                  ),
                ],
                if (_isBar(focus))
                  Text(
                    "O ${focus['open']}   H ${focus['high']}   L ${focus['low']}",
                    style: muted,
                  ),
                if (focus['volume'] != null)
                  Text("Volume · ${focus['volume']}", style: muted),
                if (focus['sellPrice'] != null)
                  Text("Dealer sells · ${focus['sellPrice']}", style: muted),
                Text(
                  "${_sessionOnly(focus) ? focus['date'] : focus['at']} · ${focus['source']} · Revision ${focus['revision']}",
                  style: muted,
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

// Binary floating point is confined to canvas coordinates.
class _HistoryPainter extends CustomPainter {
  _HistoryPainter(this.points, this.gaps, this.selected, this.candles);
  final List<Json> points;
  final List<bool> gaps;
  final int selected;
  final bool candles;
  @override
  void paint(Canvas canvas, Size size) {
    final step = size.width / points.length;
    final high = points
        .map((p) => number(candles ? p['high'] ?? p['close'] : p['close']))
        .reduce(math.max);
    final low = points
        .map((p) => number(candles ? p['low'] ?? p['close'] : p['close']))
        .reduce(math.min);
    double y(dynamic v) => high == low
        ? size.height / 2
        : 8 + (high - number(v)) / (high - low) * (size.height - 16);
    double x(int i) => (i + .5) * step;
    final line = Paint()
      ..strokeWidth = 1
      ..color = edge;
    for (int j = 0; j < 5; j++) {
      canvas.drawLine(
        Offset(0, size.height * j / 4),
        Offset(size.width, size.height * j / 4),
        line,
      );
    }
    final marker = x(selected);
    canvas.drawLine(
      Offset(marker, 0),
      Offset(marker, size.height),
      line..color = dim,
    );
    for (int i = 0; i < points.length; i++) {
      final p = points[i];
      final close = y(p['close']);
      if (candles) {
        if (!_isBar(p)) continue;
        final open = y(p['open']);
        line
          ..strokeWidth = 1
          ..color = close > open ? coral : mint;
        canvas.drawLine(
          Offset(x(i), y(p['low'])),
          Offset(x(i), y(p['high'])),
          line,
        );
        canvas.drawRect(
          Rect.fromCenter(
            center: Offset(x(i), (open + close) / 2),
            width: (step * .58).clamp(.6, 16),
            height: math.max(1.5, (open - close).abs()),
          ),
          line,
        );
      } else {
        line
          ..color = mint
          ..strokeWidth = 2;
        if (i > 0 && !gaps[i]) {
          canvas.drawLine(
            Offset(x(i - 1), y(points[i - 1]['close'])),
            Offset(x(i), close),
            line,
          );
        }
        canvas.drawCircle(Offset(x(i), close), i == selected ? 4 : 1.8, line);
      }
    }
  }

  @override
  bool shouldRepaint(_HistoryPainter old) =>
      old.points != points ||
      old.selected != selected ||
      old.candles != candles;
}
