part of 'atlas.dart';

const _colors = [
  0xff917e59,
  0xff4c7770,
  0xff9f694e,
  0xff725e77,
  0xff506883,
  0xff846551,
  0xff736e48,
  0xff5e7990,
  0xff527061,
  0xff885658,
  0xff967f56,
  0xff536980,
];
const _sand = Color(0xffffdb91), _ivory = Color(0xfffff8e4);
Color _country(String name) {
  var n = 0;
  for (final c in name.runes) {
    n = (n * 31 + c) & 0xffffffff;
  }
  return Color(_colors[n % _colors.length]);
}

typedef _Camera = ({Offset center, double span});
_Camera _limit(Offset c, num span) => (
  center: Offset(c.dx.clamp(0, 360).toDouble(), c.dy.clamp(0, 180).toDouble()),
  span: span.clamp(5, 360).toDouble(),
);
Offset _point(Json item) => Offset(number(item['x']), number(item['y']));
_Camera _frame(Json item) => _limit(_point(item), number(item['span']));

Path _shape(String data) {
  final path = Path()..fillType = PathFillType.evenOdd;
  for (final ring in data.split('Z')) {
    final value = ring.trim();
    if (value.isEmpty) continue;
    final points = <Offset>[];
    for (final item in value.substring(1).trim().split(' ')) {
      if (item.isEmpty) continue;
      final pair = item.split(',');
      points.add(Offset(double.parse(pair.first), double.parse(pair.last)));
    }
    path.addPolygon(points, true);
  }
  return path;
}

class _StateShape {
  _StateShape(List row) : name = row[0], group = row[1], _data = row[2];
  final String name, group;
  final String _data;
  late final Path path = _shape(_data);
  late final bounds = path.getBounds();
}

class _Chart {
  _Chart(this.data);
  final Json data;
  late final land = _shape(data['land']);
  late final years = (data['years'] as List).cast<int>();
  late final guide = data['guide'] as Json;
  late final places = rows(guide['places']);
  late final routes = rows(guide['routes']);
  late final index = AtlasRegionIndex(years, data['maps']);
  final loaded = <int, List<_StateShape>>{};
  int source(int year) => nearestYear(years, year);
  List<_StateShape> countries(int year) {
    final key = source(year);
    final present = loaded.remove(key);
    if (loaded.length >= 3) loaded.remove(loaded.keys.first);
    return loaded[key] =
        present ?? [for (final row in data['maps']['$key']) _StateShape(row)];
  }

  _Camera regionFrame(_StateShape state, int year, int other) {
    var area = state.bounds;
    for (final d in {year, if (other != 0) other}) {
      for (final item in countries(d)) {
        if (item.name == state.name) area = area.expandToInclude(item.bounds);
      }
    }
    return _limit(
      area.center,
      math.max(15, math.max(area.width * 1.35, area.height * 2.1)),
    );
  }
}

class _MapPane extends StatefulWidget {
  const _MapPane(
    this.chart,
    this.camera,
    this.year,
    this.layers,
    this.focus,
    this.move,
    this.pick,
  );
  final _Chart chart;
  final _Camera camera;
  final int year;
  final Set<String> layers;
  final Object? focus;
  final ValueChanged<_Camera> move;
  final void Function(Object, int) pick;
  @override
  State<_MapPane> createState() => _PaneState();
}

class _PaneState extends State<_MapPane> {
  late _Camera start;
  late Offset anchor;
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, b) {
      final size = b.biggest, center = size.center(Offset.zero);
      final view = widget.camera;
      final scale = view.span / size.width;
      Offset world(Offset local) => view.center + (local - center) * scale;
      final model = _Painter(widget);
      return ClipRect(
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onScaleStart: (d) {
            start = view;
            anchor = world(d.localFocalPoint);
          },
          onScaleUpdate: (d) {
            final span = (start.span / d.scale).clamp(5, 360).toDouble();
            widget.move(
              _limit(
                anchor - (d.localFocalPoint - center) * (span / size.width),
                span,
              ),
            );
          },
          onDoubleTapDown: (d) =>
              widget.move(_limit(world(d.localPosition), view.span / 2)),
          onTapUp: (d) {
            final point = world(d.localPosition);
            Json? nearest;
            var distance = 24 * scale;
            for (final place in model.places) {
              final diff = (_point(place) - point).distance;
              if (diff < distance) {
                distance = diff;
                nearest = place;
              }
            }
            if (nearest != null) {
              widget.pick(nearest, widget.year);
              return;
            }
            for (final item in model.regions.reversed) {
              if (item.bounds.contains(point) && item.path.contains(point)) {
                widget.pick(item, widget.year);
                return;
              }
            }
          },
          child: Semantics(
            label:
                'Map for ${dateLabel(widget.year)}. Pinch to zoom or drag to pan.',
            child: CustomPaint(size: size, painter: model),
          ),
        ),
      );
    },
  );
}

class _Painter extends CustomPainter {
  _Painter(this.pane);
  final _MapPane pane;
  bool show(String name) => pane.layers.contains(name);
  late final places = show('Places')
      ? pane.chart.places.where((p) => _in(p, pane.year)).toList()
      : <Json>[];
  late final regions = show('Borders')
      ? pane.chart.countries(pane.year)
      : <_StateShape>[];
  @override
  bool shouldRepaint(_Painter old) =>
      old.pane.camera != pane.camera ||
      old.pane.year != pane.year ||
      old.pane.focus != pane.focus ||
      old.pane.layers != pane.layers ||
      old.pane.chart != pane.chart;
  @override
  void paint(Canvas c, Size size) {
    final v = pane.camera,
        k = size.width / v.span,
        center = size.center(Offset.zero);
    final screen = Offset.zero & size;
    Offset map(Offset p) => center + (p - v.center) * k;
    final viewport = Rect.fromCenter(
      center: v.center,
      width: v.span,
      height: size.height / k,
    );
    final brush = Paint(),
        edge = Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = .8 / k;
    c.drawRect(screen, brush..color = const Color(0xff122f36));
    c.save();
    c.translate(center.dx, center.dy);
    c.scale(k);
    c.translate(-v.center.dx, -v.center.dy);
    c.drawPath(pane.chart.land, brush..color = const Color(0xff364841));
    final visible = regions.where((s) => s.bounds.overlaps(viewport)).toList();
    for (final state in visible) {
      c.drawPath(
        state.path,
        brush
          ..color =
              pane.focus is _StateShape &&
                  state.name == (pane.focus as _StateShape).name
              ? const Color(0xffc08f4f)
              : _country(state.group),
      );
      c.drawPath(state.path, edge..color = const Color(0xff132e31));
    }
    if (show('Coasts')) {
      c.drawPath(pane.chart.land, edge..color = const Color(0xaaede4bf));
    }
    if (show('Grid')) {
      edge.color = const Color(0x28e2efee);
      for (double n = 0; n <= 360; n += 10) {
        c.drawLine(Offset(n, 0), Offset(n, 180), edge);
        if (n <= 180) c.drawLine(Offset(0, n), Offset(360, n), edge);
      }
    }
    if (show('Exchange') || show('Movement')) {
      edge
        ..color = _sand
        ..strokeWidth = 2 / k;
      for (final route in pane.chart.routes.where(
        (r) => show(r['layer'] ?? 'Exchange') && _in(r, pane.year),
      )) {
        edge.color = route['layer'] == 'Movement'
            ? const Color(0xff92dcee)
            : _sand;
        final path = Path()
          ..addPolygon([
            for (final a in route['points']) Offset(number(a[0]), number(a[1])),
          ], false);
        for (final m in path.computeMetrics()) {
          for (double n = 0; n < m.length; n += 10 / k) {
            c.drawPath(m.extractPath(n, n + 6 / k), edge);
          }
        }
      }
    }
    c.restore();
    final taken = <Rect>[];
    void title(String text, Offset p, Color color, {bool bold = false}) {
      if (!screen.inflate(20).contains(p)) return;
      final label = TextPainter(
        text: TextSpan(
          text: text,
          style: TextStyle(
            fontSize: bold ? 13 : 12,
            fontWeight: bold ? FontWeight.w700 : FontWeight.w500,
            color: color,
            shadows: const [Shadow(color: Colors.black, blurRadius: 5)],
          ),
        ),
        textDirection: TextDirection.ltr,
        maxLines: 1,
        ellipsis: '…',
      )..layout(maxWidth: math.min(size.width * .8, 158));
      final area = Rect.fromCenter(
        center: Offset(
          p.dx.clamp(label.width / 2, size.width - label.width / 2).toDouble(),
          p.dy,
        ),
        width: label.width,
        height: label.height,
      );
      if (!taken.any((r) => r.overlaps(area))) {
        label.paint(c, area.topLeft);
        taken.add(area.inflate(5));
      }
      label.dispose();
    }

    for (final city in [
      if (places.contains(pane.focus)) pane.focus as Json,
      ...places.where((f) => f != pane.focus),
    ]) {
      final p = map(_point(city)), active = city == pane.focus;
      final hot = rows(city['events'])
          .any((e) => show(e['layer']) && _in(e, pane.year));
      if (active) {
        c.drawCircle(
          p,
          10,
          Paint()
            ..style = PaintingStyle.stroke
            ..strokeWidth = 1.6
            ..color = _sand,
        );
      }
      c.drawCircle(p, 5, brush..color = const Color(0xff162a31));
      c.drawCircle(p, 3.4, brush..color = active || hot ? _sand : _ivory);
      title(
        _city(city, pane.year),
        p - const Offset(0, 17),
        active ? _sand : _ivory,
        bold: true,
      );
    }
    for (final shape in visible) {
      if (shape.bounds.width * k > 100 && shape.name.length < 30) {
        title(shape.name, map(shape.bounds.center), _ivory);
      }
    }
  }
}
