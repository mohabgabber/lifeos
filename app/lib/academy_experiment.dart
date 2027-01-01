part of 'learning.dart';

String academyModel(String title) {
  final text = title.toLowerCase();
  if (RegExp(r'\b(regression|least squares|ols)\b').hasMatch(text)) {
    return 'regression';
  }
  if (RegExp(r'\b(sampling|standard error|central limit)\b').hasMatch(text)) {
    return 'sampling';
  }
  if (RegExp(r'\b(binomial|bernoulli|probability distributions?)\b')
      .hasMatch(text)) {
    return 'binomial';
  }
  if (RegExp(r'probability|bayes|conditional').hasMatch(text)) {
    return 'conditional';
  }
  if (RegExp(r'interest|compound|time value').hasMatch(text)) {
    return 'compounding';
  }
  if (RegExp(r'cash[ -]?flow|financial statements?').hasMatch(text)) {
    return 'cash-flow';
  }
  return '';
}

typedef AcademyDataPoint = ({String label, double y});

class AcademyExperiment {
  const AcademyExperiment(this.model, this.value);
  final String model;
  final int value;
  double get meanY => (20 + value) / 5;
  double get slope => (-2 * 2 - 4 + 8 + 2 * value) / 10;
  double get intercept => meanY - 3 * slope;
  double get p => value / 30;
  double get result => switch (model) {
    'conditional' => 1800 / (18 + value),
    'compounding' => 100 * math.pow(1 + value / 100, 5).toDouble(),
    'regression' => slope,
    'sampling' => 12 / math.sqrt(value + 1),
    'binomial' => 5 * p,
    _ => 70.0 - value,
  };
  String get metric => switch (model) {
    'conditional' => 'True flags (%)',
    'compounding' => 'Ending balance',
    'regression' => 'Fitted slope',
    'sampling' => 'Standard error',
    'binomial' => 'Expected successes',
    _ => 'Free cash flow',
  };
  String get formula => switch (model) {
    'conditional' => '18 ÷ (18 + $value) × 100',
    'compounding' => '100 × (1 + $value / 100)⁵',
    'regression' => 'Cov(x, y) / Var(x) = ${2 * value} / 10',
    'sampling' => '12 ÷ √${value + 1}',
    'binomial' => '5 × ($value / 30)',
    _ => '70 − $value',
  };
  String get input => switch (model) {
    'conditional' => 'False positives',
    'compounding' => 'Annual growth (%)',
    'regression' => 'Fifth observed y',
    'sampling' => 'Sample size',
    'binomial' => 'Chance of success',
    _ => 'Capital expenditure',
  };
  String get inputLabel => switch (model) {
    'sampling' => '${value + 1}',
    'binomial' => '${(p * 100).toStringAsFixed(1)}%',
    _ => '$value',
  };
  List<AcademyDataPoint> get points => switch (model) {
    'conditional' => [
      (label: 'True flags', y: 18.0),
      (label: 'False flags', y: value.toDouble()),
    ],
    'compounding' => [
      for (var i = 0; i < 6; i++)
        (label: 'Year $i', y: 100.0 * math.pow(1 + value / 100, i).toDouble()),
    ],
    'regression' => [
      for (final (i, y) in [2, 4, 6, 8, value].indexed)
        (label: 'x = ${i + 1}', y: y.toDouble()),
    ],
    'sampling' => [
      for (final n in {1, 4, 9, 16, 25, value + 1}.toList()..sort())
        (label: 'n = $n', y: 12 / math.sqrt(n)),
    ],
    'binomial' => [
      for (final (i, c) in [1, 5, 10, 10, 5, 1].indexed)
        (
          label: '$i hits (%)',
          y: (100 * c * math.pow(p, i) * math.pow(1 - p, 5 - i)).toDouble(),
        ),
    ],
    _ => [
      (label: 'Operations', y: 70.0),
      (label: 'Investment', y: value.toDouble()),
      (label: 'Free cash', y: result),
    ],
  };
}

class _ExperimentFigure extends StatelessWidget {
  const _ExperimentFigure(this.data, {super.key});
  final AcademyExperiment data;
  @override
  Widget build(BuildContext context) {
    final points = data.points;
    final peak = points.map((v) => v.y).reduce(math.max);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        gap(12),
        Text(data.formula, style: muted),
        Semantics(
          liveRegion: true,
          child: Text(
            '${data.metric} · ${data.result.toStringAsFixed(2)}',
            style: heading,
          ),
        ),
        gap(14),
        if (data.model == 'regression') ...[
          Semantics(
            label: 'Scatter plot with fitted line. Each point is listed below.',
            child: SizedBox(
              height: 164,
              child: CustomPaint(
                painter: _FitLine(data, Theme.of(context).colorScheme.primary),
              ),
            ),
          ),
          Text(
            'Fitted y = ${data.intercept.toStringAsFixed(2)} + ${data.slope.toStringAsFixed(2)}x',
          ),
        ],
        for (final (i, pt) in points.indexed)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 5),
            child: Row(
              children: [
                Expanded(flex: 3, child: Text(pt.label)),
                Expanded(
                  flex: 4,
                  child: LinearProgressIndicator(
                    value: pt.y / peak,
                    color: _aqua,
                    minHeight: 9,
                    borderRadius: BorderRadius.circular(5),
                  ),
                ),
                Expanded(
                  flex: 3,
                  child: Text(
                    pt.y.toStringAsFixed(2),
                    textAlign: TextAlign.right,
                  ),
                ),
                if (data.model == 'regression')
                  Expanded(
                    flex: 3,
                    child: Text(
                      'Fit ${(data.intercept + (i + 1) * data.slope).toStringAsFixed(1)}',
                      textAlign: TextAlign.right,
                    ),
                  ),
              ],
            ),
          ),
        gap(8),
        const Text(
          'Private practice · does not change a grade or review schedule.',
        ),
      ],
    );
  }
}

class _FitLine extends CustomPainter {
  const _FitLine(this.data, this.ink);
  final AcademyExperiment data;
  final Color ink;
  @override
  void paint(Canvas canvas, Size size) {
    final points = data.points;
    final outline = Paint()
      ..color = ink.withValues(alpha: .3)
      ..strokeWidth = 1;
    final line = Paint()
      ..color = ink
      ..strokeWidth = 2;
    final dots = Paint()..color = _aqua;
    final bottom = math.min(0.0, data.intercept + data.slope);
    final top = math.max(
      points.map((p) => p.y).reduce(math.max),
      data.intercept + data.slope * 5,
    );
    Offset pos(int x, double y) => Offset(
      12 + (size.width - 24) * (x - 1) / 4,
      12 + (size.height - 24) * (top - y) / (top - bottom),
    );
    canvas.drawLine(pos(1, 0), pos(5, 0), outline);
    canvas.drawLine(pos(1, bottom), pos(1, top), outline);
    canvas.drawLine(
      pos(1, data.intercept + data.slope),
      pos(5, data.intercept + 5 * data.slope),
      line,
    );
    for (final (i, p) in points.indexed) {
      final point = pos(i + 1, p.y);
      canvas.drawLine(
        point,
        pos(i + 1, data.intercept + data.slope * (i + 1)),
        outline,
      );
      canvas.drawCircle(point, 5, dots);
    }
  }

  @override
  bool shouldRepaint(_FitLine old) =>
      data.value != old.data.value || ink != old.ink;
}
