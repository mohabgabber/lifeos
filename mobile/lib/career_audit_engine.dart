import 'dart:math' as math;

import 'api.dart';

/// Arithmetic only. No functions, host calls, external links or hidden ranges.
/// The parser is shared by the preview, submitted model and perturbation checks.
class AuditWorkbook {
  AuditWorkbook(this.cells);
  final Map<String, String> cells;
  static final reference = RegExp(r'(?:[A-Z][A-Z0-9]*!)?[A-Z]+[1-9][0-9]*');
  static final _token = RegExp(
    r'(?:[A-Z][A-Z0-9]*!)?[A-Z]+[1-9][0-9]*|[0-9]+(?:\.[0-9]+)?|\.[0-9]+|[()+*/-]',
  );
  final _cache = <String, double>{};
  final _stack = <String>{};
  String qualify(String owner, String ref) =>
      ref.contains('!') ? ref : '${owner.split('!').first}!$ref';
  List<String> precedents(String key) => reference
      .allMatches((cells[key] ?? '').toUpperCase())
      .map((m) => qualify(key, m[0]!))
      .toSet()
      .toList();
  List<String> dependents(String key) =>
      cells.keys.where((v) => precedents(v).contains(key)).toList();
  String pattern(String key) {
    final row = int.tryParse(RegExp(r'[0-9]+$').firstMatch(key)?[0] ?? '') ?? 0;
    return (cells[key] ?? '').toUpperCase().replaceAllMapped(reference, (m) {
      final ref = m[0]!;
      if (ref.contains('!')) {
        return ref;
      }
      final n = RegExp(r'[0-9]+$').firstMatch(ref)!;
      return '${ref.substring(0, n.start)}[${int.parse(n[0]!) - row}]';
    });
  }

  List<({String cell, String expression, double result})> calculation(
    String cell,
  ) {
    final steps = <({String cell, String expression, double result})>[];
    final copy = AuditWorkbook(cells);
    copy._explain = (key, expr, result) =>
        steps.add((cell: key, expression: expr, result: result));
    copy.value(cell);
    return steps;
  }

  void Function(String, String, double)? _explain;
  String? evidence(String cell, int revision) => switch (cell) {
    'FINANCE!B2' => 'Loan confirmation',
    'FINANCE!B3' => 'Cash statement',
    'FINANCE!B4' => 'Share register',
    'FINANCE!B5' => revision >= 1 ? 'Legal update' : null,
    'FORECAST!B2' => revision >= 2 ? 'Forecast update' : 'Operating plan',
    'FORECAST!B3' || 'RATES!B4' => 'Operating plan',
    'RATES!B2' || 'RATES!B3' => 'Valuation policy',
    _ => null,
  };
  List<(String, String)> trace(String key, Iterable<String> trail) {
    final edges = <(String, String)>{};
    for (final cell in [key, ...trail]) {
      for (final id in precedents(cell)) {
        edges.add((id, cell));
      }
      for (final id in dependents(cell)) {
        edges.add((cell, id));
      }
    }
    return edges.toList();
  }

  double value(String key) {
    if (_cache.containsKey(key)) {
      return _cache[key]!;
    }
    if (!_stack.add(key)) {
      throw FormatException('Cycle at $key');
    }
    try {
      final raw = cells[key];
      if (raw == null) {
        throw FormatException('Unresolved reference · $key');
      }
      final expr = raw
          .toUpperCase()
          .replaceFirst(RegExp(r'^='), '')
          .replaceAll(RegExp(r'\s+'), '');
      final tokens = _token.allMatches(expr).map((v) => v[0]!).toList();
      if (tokens.isEmpty || tokens.length > 80 || tokens.join() != expr) {
        throw const FormatException(
          'Use numbers, cell references, parentheses and + − * / only.',
        );
      }
      int at = 0;
      bool take(String t) {
        if (tokens.elementAtOrNull(at) != t) {
          return false;
        }
        at++;
        return true;
      }

      late double Function() sum;
      double atom() {
        if (take('-')) {
          return -atom();
        }
        if (take('(')) {
          final n = sum();
          if (!take(')')) {
            throw const FormatException('Close the parentheses.');
          }
          return n;
        }
        if (at >= tokens.length) {
          throw const FormatException('Missing input.');
        }
        final token = tokens[at++];
        final n = double.tryParse(token);
        if (n != null) {
          return n;
        }
        if (reference.hasMatch(token)) {
          return value(qualify(key, token));
        }
        throw const FormatException('Expected a number or reference.');
      }

      double combine(double lhs, String op, double rhs) {
        final result = switch (op) {
          '*' => lhs * rhs,
          '/' => lhs / rhs,
          '+' => lhs + rhs,
          _ => lhs - rhs,
        };
        _explain?.call(
          key,
          '${lhs.toStringAsFixed(3)} $op ${rhs.toStringAsFixed(3)}',
          result,
        );
        return result;
      }

      double product() {
        var n = atom();
        while (true) {
          if (take('*')) {
            n = combine(n, '*', atom());
          } else if (take('/')) {
            n = combine(n, '/', atom());
          } else {
            return n;
          }
        }
      }

      sum = () {
        var n = product();
        while (true) {
          if (take('+')) {
            n = combine(n, '+', product());
          } else if (take('-')) {
            n = combine(n, '-', product());
          } else {
            return n;
          }
        }
      };
      final result = sum();
      if (at != tokens.length || !result.isFinite) {
        throw const FormatException('Invalid calculation or division by zero.');
      }
      _explain?.call(key, raw, result);
      return _cache[key] = result;
    } finally {
      _stack.remove(key);
    }
  }

  String display(String key) {
    try {
      return value(key).toStringAsFixed(2);
    } on FormatException catch (e) {
      return e.message;
    }
  }
}

const auditDeals = [
  'Harbour Transit',
  'Cedar Motors',
  'Cobalt Freight',
  'Lighthouse Media',
  'Nile Packaging',
  'Ridge Textiles',
  'Delta Foods',
  'Marina Systems',
  'Birch Telecom',
];
const auditLabels = {
  'SUMMARY!B2': 'Enterprise value · m',
  'SUMMARY!B3': 'Equity value · m',
  'SUMMARY!B4': 'Diluted shares · m',
  'SUMMARY!B5': 'Implied price / share',
  'FINANCE!B2': 'Interest-bearing debt · m',
  'FINANCE!B3': 'Excess cash · m',
  'FINANCE!B4': 'Diluted shares · m',
  'FINANCE!B5': 'Claim provision · m',
  'FORECAST!B2': 'Operating cash flow · m',
  'FORECAST!B3': 'Maintenance capex · m',
  'FORECAST!B4': 'Recurring free cash flow · m',
  'FORECAST!B5': 'Forecast year 1 · m',
  'FORECAST!B6': 'Forecast year 2 · m',
  'FORECAST!B7': 'Forecast year 3 · m',
  'RATES!B2': 'Nominal cost of capital',
  'RATES!B3': 'Real discount rate',
  'RATES!B4': 'Growth through year 3',
};
const dealSources = {
  'Loan confirmation': '30 June · Senior debt 120m at face value. No prepayment penalty. No liabilities beyond the signed schedule and any subsequent legal notice.',
  'Cash statement': '30 June · Cash of 24m includes a 4m minimum operating balance. Only excess cash is distributable.',
  'Share register': '30 June · 38m ordinary shares plus 2m dilutive awards. Use 40m diluted shares.',
  'Operating plan': '30 June · Annual nominal operating cash flow 70m. Recurring investment 20m. Free cash flow is after that investment. A temporary expansion programme grows cash flow by 5% each year for three years.',
  'Valuation policy': 'Standalone enterprise value is recurring annual nominal free cash flow as a level perpetuity. Exclude temporary growth from this valuation. Nominal cost of capital 10%, real rate 8%. Deduct non-operating obligations once.',
};

bool auditMateriality(
  String value,
  double? expected, {
  required bool missing,
  required bool quant,
}) {
  final input = value.trim().toLowerCase();
  if (missing) {
    return {'n/a', 'unknown', 'insufficient data'}.contains(input);
  }
  if (expected == null || !expected.isFinite) {
    return false;
  }
  final n = double.tryParse(input);
  if (n == null || !n.isFinite) {
    return false;
  }
  return quant ? n == expected : (n - expected).abs() <= .00500001;
}

// One assessment per disputed location. Repeated symptoms and findings do
// not add or remove credit. Technical completion still requires the whole
// model to work and a defensible decision.
Map<String, dynamic> auditRootCredit(
  Map<String, ({bool diagnosed, bool cited, bool repaired})> roots,
) {
  final details = <Map<String, dynamic>>[
    for (final r in roots.entries)
      {
        'location': r.key,
        'Diagnosis': r.value.diagnosed,
        'Source evidence': r.value.cited,
        'Repair': r.value.repaired,
      },
  ];
  const fields = ['Diagnosis', 'Source evidence', 'Repair'];
  final earned = details.fold<int>(
    0,
    (total, r) => total + fields.where((key) => r[key] == true).length,
  );
  return {
    'earned': earned,
    'possible': details.length * fields.length,
    'details': details,
  };
}

class AcquisitionAudit {
  const AcquisitionAudit(this.index, this.revision);
  final int index, revision;
  bool get missing => index == 3;
  bool get clean => index == 2;
  String get title => auditDeals[index];
  double get bid => revision > 0 ? 10.75 : 11;
  Map<String, String> get sources => {
    ...dealSources,
    if (missing) 'Loan confirmation': 'The debt schedule is marked provisional. The signed balance and security release are missing.',
    if (revision > 0) 'Legal update': '1 July · A previously undisclosed 16m claim must be deducted from equity. The seller now asks 10.75 per share. This supersedes yesterday’s no-claims statement.',
    if (revision > 1) 'Forecast update': '2 July · The client reduced sustainable operating cash flow to 66m. Keep capex unchanged. The client asks whether a higher price is still defensible.',
  };
  Map<String, String> get benchmark => {
    'SUMMARY!B2': '=FORECAST!B4/RATES!B2',
    'SUMMARY!B3': '=B2-FINANCE!B2+FINANCE!B3-FINANCE!B5',
    'SUMMARY!B4': '=FINANCE!B4',
    'SUMMARY!B5': '=B3/B4',
    'FINANCE!B2': '120',
    'FINANCE!B3': '20',
    'FINANCE!B4': '40',
    'FINANCE!B5': revision > 0 ? '16' : '0',
    'FORECAST!B2': revision > 1 ? '66' : '70',
    'FORECAST!B3': '20',
    'FORECAST!B4': '=B2-B3',
    'FORECAST!B5': '=B4*(1+RATES!B4)',
    'FORECAST!B6': '=B5*(1+RATES!B4)',
    'FORECAST!B7': '=B6*(1+RATES!B4)',
    'RATES!B2': '0.10',
    'RATES!B3': '0.08',
    'RATES!B4': '0.05',
  };
  Map<String, (String, String)> get causes => switch (index) {
    0 => {
      'SUMMARY!B3': (
        'Loan confirmation',
        'Enterprise value includes debt claims. Subtract interest-bearing debt to reach equity.',
      ),
    },
    1 => {
      'FORECAST!B6': (
        'Operating plan',
        'Roll the second forecast forward from the preceding year.',
      ),
      'SUMMARY!B2': (
        'Valuation policy',
        'Nominal flows require the nominal rate.',
      ),
    },
    2 || 3 => {},
    4 => {
      'SUMMARY!B4': (
        'Share register',
        'Use the share count from the register. The referenced cell is absent.',
      ),
    },
    5 => {
      'FORECAST!B4': (
        'Operating plan',
        'Maintenance investment is deducted once. Avoid double counting.',
      ),
    },
    6 => {
      'FINANCE!B3': (
        'Cash statement',
        'Exclude the operating balance from excess cash.',
      ),
    },
    7 => {
      'FINANCE!B2': ('Loan confirmation', 'Reconcile the debt principal.'),
      'FINANCE!B3': (
        'Cash statement',
        'Reserve minimum operating cash. The offsetting debt error hides the variance.',
      ),
    },
    _ => {
      'SUMMARY!B2': (
        'Valuation policy',
        'A temporary expansion is not a perpetual cash flow.',
      ),
      'FORECAST!B7': ('Operating plan', 'Roll year three from year two.'),
      'SUMMARY!B4': ('Share register', 'Use the diluted share count.'),
    },
  };
  Map<String, String> get original => {
    ...benchmark,
    ...switch (index) {
      0 => {'SUMMARY!B3': '=B2+FINANCE!B3-FINANCE!B5'},
      1 => {
        'FORECAST!B6': '=B4*(1+RATES!B4)',
        'SUMMARY!B2': '=FORECAST!B4/RATES!B3',
      },
      4 => {'SUMMARY!B4': '=FINANCE!B9'},
      5 => {'FORECAST!B4': '=B2-B3-B3'},
      6 => {'FINANCE!B3': '24'},
      7 => {'FINANCE!B2': '124', 'FINANCE!B3': '24'},
      8 => {
        'SUMMARY!B2': '=FORECAST!B7/RATES!B2',
        'FORECAST!B7': '=B5*(1+RATES!B4)',
        'SUMMARY!B4': '38',
      },
      _ => <String, String>{},
    },
  };
  bool validGrowth(Map<String, String> edits, String defense, bool cited) {
    if (!edits.containsKey('RATES!B4')) {
      return true;
    }
    final rate = double.tryParse(edits['RATES!B4']!);
    return rate != null &&
        rate >= 0 &&
        rate <= .10 &&
        cited &&
        defense.trim().split(RegExp(r'\s+')).length >= 6;
  }

  // Hold other disputed inputs at their reference values when awarding
  // credit for this one. Final acceptance uses the entire working model.
  bool repairedInIsolation(
    Map<String, String> edits,
    String cell, {
    bool alternative = false,
  }) {
    if (!causes.containsKey(cell)) {
      return false;
    }
    return repaired(
      {
        for (final location in causes.keys)
          if (location != cell) location: benchmark[location]!,
        if (alternative && edits['RATES!B4'] != null)
          'RATES!B4': edits['RATES!B4']!,
        if (edits[cell] != null) cell: edits[cell]!,
      },
      cell,
      alternative: alternative,
    );
  }

  bool repaired(
    Map<String, String> edits,
    String cell, {
    bool alternative = false,
  }) {
    final targetInputs = {
      ...benchmark,
      if (alternative && edits.containsKey('RATES!B4'))
        'RATES!B4': edits['RATES!B4']!,
    };

    final test = {...original, ...edits};
    if (!benchmark[cell]!.startsWith('=')) {
      final value = double.tryParse(test[cell] ?? '');
      return value != null &&
          (value - double.parse(targetInputs[cell]!)).abs() < 1e-9;
    }
    for (final perturbation in <Map<String, String>>[
      {},
      for (final k in benchmark.keys.where(
        (k) => !benchmark[k]!.startsWith('='),
      ))
        {k: '${double.parse(benchmark[k]!) * 1.2 + .03}'},
    ]) {
      try {
        final actual = AuditWorkbook({...test, ...perturbation}).value(cell);
        final target = AuditWorkbook({...targetInputs, ...perturbation})
            .value(cell);
        if ((target - actual).abs() > 1e-7) {
          return false;
        }
      } on FormatException {
        return false;
      }
    }
    return true;
  }
}

const auditNotebooks = [
  'Northstar FX',
  'Daily basket',
  'Signal lab',
  'Execution review',
  'Committee portfolio',
  'Control portfolio',
  'Archive transfer',
];
const quantFaults = ['Signal time', 'Universe', 'Training window', 'Execution'];
const quantEvidence = {
  'Signal time': 'N1 · ECB reference observations are available after the fixing. For this exercise a signal formed on day t can first earn a full return from t+1 to t+2.',
  'Universe': 'N2 · Fictional membership ledger. USD is eligible throughout. GBP enters on 15 January. CHF exits on 9 February. Use the basket known at the last decision date.',
  'Training window': 'N3 · The direction parameter must be frozen on 29 December 2023. No evaluation observations may enter selection.',
  'Execution': 'N4 · Simulated dealing terms. One-way cost 5 bp per unit traded, maximum position change 40 percentage points per currency per observation. Decisions use reference rates as proxies, with no guarantee of an executable fill.',
};
Set<String> quantErrors(int index) => switch (index) {
  4 => quantFaults.toSet(),
  5 || 6 => <String>{},
  _ => {quantFaults[index]},
};

class QuantAudit {
  QuantAudit(
    this.series,
    this.index,
    this.revision, {
    this.year = 2024,
    this.basket = 0,
  });
  final List<Json> series;
  final int index, revision, year, basket;
  static const baskets = [
    ['value', 'GBP', 'CHF'],
    ['value', 'JPY', 'AUD'],
    ['value', 'CAD', 'SEK'],
  ];
  // This transparent working copy goes only to the existing isolated Python
  // runner. The assessor always recomputes from the original Dart fixture.
  List<String> pythonCells(
    Set<String> changes,
    double allocated,
    Map<int, double> committed,
  ) {
    final defects = quantErrors(index).difference(changes);
    final limits = {
      for (final m in [1, 2, 3]) m: committed[m] ?? allocated,
    };
    return [
      '''# N1 · change lag and training period, then replay available history
year = $year
symbols = ${symbols.map((s) => "'$s'").join(', ')}
first, last = f"{year - 1}-12-01", "$until"
lag = ${defects.contains("Signal time") ? 0 : 2}
book = [r for r in rates if first <= r["date"] <= last]
def change(i,s):
    return book[i][s] / book[i-1][s] - 1
def sign(x):
    return (x > 0) - (x < 0)
print(len(book), "fixings", book[0]["date"], book[-1]["date"])''',
      '''# N2 · eligibility, with a fictional membership file
def eligible(i):
    known = ${defects.contains("Universe") ? 'last' : 'book[i-2]["date"]'}
    basket = [symbols[0]]
    if known >= f"{year}-01-15": basket.append(symbols[1])
    if known < f"{year}-02-09": basket.append(symbols[2])
    return basket''',
      '''# N3 · calibration cutoff
fit_through = ${defects.contains("Training window") ? 'last' : '"$trainingEnd"'}
direction = {}
for s in symbols:
    score = sum(change(i,s)*sign(change(i-2,s)) for i in range(3,len(book))
                if book[i]["date"] <= fit_through)
    direction[s] = 1 if score >= 0 else -1
print("Calibration through", fit_through, direction)''',
      '''# N4 · simulated execution and performance
allocations = $limits
cost_bps, cap = ${defects.contains('Execution') ? '0, 2.0' : '5, .4'}
positions = dict.fromkeys(symbols, 0.0)
wealth = peak = benchmark = 1.0
fees = turnover = worst = 0.0
trades = []
for i in range(3,len(book)):
    day = book[i]["date"]
    if day < f"{year}-01-01": continue
    group = eligible(i)
    fee = cost_bps * (2 if day >= f"{year}-02-01" else 1) / 10000
    net = 0
    for s in symbols:
        signal = sign(change(i-lag,s)) * direction[s]
        target = allocations.get(int(day[5:7]), 1) * signal / len(group) if s in group else 0
        fill = max(-cap,min(cap,target - positions[s]))
        positions[s] += fill
        if abs(fill) > 1e-7: trades.append((day,s,fill,book[i-1][s]))
        net += positions[s] * change(i,s) - abs(fill)*fee
        fees += abs(fill)*fee
        turnover += abs(fill)
    wealth *= 1 + net
    benchmark *= 1 + change(i,"value")
    peak = max(peak,wealth)
    worst = min(worst,wealth/peak-1)
print(f"Net {wealth-1:.4%} · Passive {benchmark-1:.4%} · Drawdown {worst:.4%}")
print(f"Fees {fees:.4%} · Turnover {turnover:.3f} · {len(trades)} fills")
print(trades[-3:])''',
    ];
  }

  List<String> get symbols => baskets[basket];
  String get pair =>
      '${symbols[1]} enters on 15 January and ${symbols[2]} exits on 9 February $year.';
  String get trainingEnd => series.lastWhere(
    (e) => (e['date'] as String).compareTo('$year-01-01') < 0,
    orElse: () => {'date': '${year - 1}-12-31'},
  )['date'];
  Map<String, String> get evidence => {
    ...quantEvidence,
    'Universe':
        'N2 · Fictional membership ledger. USD is always eligible. $pair Use the basket known at the last decision date.',
    'Training window':
        'N3 · Freeze direction on $trainingEnd, the final training observation. Never use evaluation returns for model selection.',
  };
  bool get missing => index == 6;
  String get until {
    if (year == 2024) {
      return ['2024-01-31', '2024-02-29', '2024-03-28'][revision];
    }
    final end = DateTime.utc(
      year,
      revision + 2,
      0,
    ).toIso8601String().substring(0, 10);
    return series.lastWhere(
      (row) => (row['date'] as String).compareTo(end) <= 0,
      orElse: () => {'date': end},
    )['date'];
  }

  late final List<Json> sample = _slice();
  List<Json> _slice() {
    final end = until;
    final start = '${year - 1}-12-01';
    return series
        .where(
          (v) =>
              (v['date'] as String).compareTo(start) >= 0 &&
              v['date'].compareTo(end) <= 0,
        )
        .toList();
  }

  List<Json> run(
    Set<String> corrections, {
    double allocation = 1,
    Map<int, double> committed = const {},
  }) {
    final data = sample;
    if (data.length < 20 ||
        data.any(
          (e) => symbols.any(
            (s) => e[s] is! num || !(e[s] as num).isFinite || e[s] <= 0,
          ),
        )) {
      return [];
    }
    final faults = quantErrors(index).difference(corrections);
    double ret(int i, String s) =>
        (data[i][s] as num) / (data[i - 1][s] as num) - 1;
    final positions = <String, double>{};
    final sign = <String, int>{};
    final out = <Json>[];
    var wealth = 1.0,
        benchmark = 1.0,
        peak = 1.0,
        worst = 0.0,
        turnover = 0.0,
        costs = 0.0;
    for (final s in symbols) {
      double score = 0;
      for (var j = 3; j < data.length; j++) {
        if (!faults.contains('Training window') &&
            data[j]['date'].compareTo('$year-01-01') >= 0) {
          break;
        }
        score += ret(j, s) * ret(j - 2, s).sign;
      }
      sign[s] = score >= 0 ? 1 : -1;
    }
    for (var i = 3; i < data.length; i++) {
      final String date = data[i]['date'];
      if (date.compareTo('$year-01-01') < 0) {
        continue;
      }
      final String known = faults.contains('Universe')
          ? until
          : data[i - 2]['date'];
      final eligible = [
        'value',
        if (known.compareTo('$year-01-15') >= 0) symbols[1],
        if (known.compareTo('$year-02-09') < 0) symbols[2],
      ];
      double net = 0, exposure = 0, fee = 0, traded = 0;
      final fills = <String>[];
      for (final s in symbols) {
        final signal = faults.contains('Signal time')
            ? ret(i, s)
            : ret(i - 2, s);
        final target = eligible.contains(s)
            ? (committed[int.parse(date.substring(5, 7))] ?? allocation) *
                  signal.sign *
                  sign[s]! /
                  eligible.length
            : 0.0;
        final prior = positions[s] ?? 0.0;
        final change = faults.contains('Execution')
            ? target - prior
            : (target - prior).clamp(-.4, .4).toDouble();
        final pos = positions[s] = prior + change;
        final cost =
            change.abs() *
            (faults.contains('Execution')
                ? 0
                : revision >= 1 && date.compareTo('$year-02-01') >= 0
                ? .001
                : .0005);
        fee += cost;
        traded += change.abs();
        net += pos * ret(i, s) - cost;
        exposure += pos.abs();
        if (change.abs() > 1e-7) {
          fills.add(
            '${s == 'value' ? 'USD' : s} · Δ ${(change * 100).toStringAsFixed(1)}% at ${data[i - 1][s]} · ${(cost * 10000).toStringAsFixed(2)} bp',
          );
        }
      }
      costs += fee;
      turnover += traded;
      wealth *= 1 + net;
      benchmark *= 1 + ret(i, 'value');
      peak = math.max(peak, wealth);
      worst = math.min(worst, wealth / peak - 1);
      out.add({
        'date': date,
        'dailyNet': net,
        'dailyBenchmark': ret(i, 'value'),
        'dailyCosts': fee,
        'dailyTurnover': traded,
        'net': wealth - 1,
        'drawdown': worst,
        'turnover': turnover,
        'exposure': exposure,
        'costs': costs,
        'benchmark': benchmark - 1,
        'fills': fills,
        'breach': exposure > 1.000001 || wealth / peak < .95,
      });
    }
    return out;
  }
}

Map<int, double> approvedAllocations(Json state) {
  final result = <int, double>{};
  for (final r in state['history'] as List) {
    if (r['pass'] == true && r['revision'] < state['revision']) {
      result[(r['revision'] as int) + 1] = (r['allocation'] as num).toDouble();
    }
  }
  return result;
}

List<Json> portfolioReview(List<Json> run) {
  final result = <Json>[];
  String month = '';
  double wealth = 1,
      peak = 1,
      benchmark = 1,
      worst = 0,
      exposure = 0,
      costs = 0,
      traded = 0;
  int breaches = 0;
  for (final d in run) {
    final m = (d['date'] as String).substring(0, 7);
    if (m != month) {
      month = m;
      wealth = 1;
      peak = 1;
      benchmark = 1;
      worst = 0;
      exposure = 0;
      costs = 0;
      traded = 0;
      breaches = 0;
      result.add({});
    }
    wealth *= 1 + (d['dailyNet'] as double);
    benchmark *= 1 + (d['dailyBenchmark'] as double);
    peak = math.max(peak, wealth);
    worst = math.min(worst, wealth / peak - 1);
    exposure = math.max(exposure, d['exposure'] as double);
    costs += d['dailyCosts'] as double;
    traded += d['dailyTurnover'] as double;
    if (d['breach'] == true) {
      breaches++;
    }
    result.last = {
      'month': m,
      'net': wealth - 1,
      'benchmark': benchmark - 1,
      'drawdown': worst,
      'exposure': exposure,
      'costs': costs,
      'turnover': traded,
      'breaches': breaches,
    };
  }
  return result;
}

List<String> auditRange(String start, String? end) {
  if (end == null || end.isEmpty || end == start) {
    return [start];
  }
  final re = RegExp(r'^([A-Z]+!B)([2-7])$');
  final a = re.firstMatch(start), b = re.firstMatch(end);
  if (a == null || b == null || a[1] != b[1]) {
    return [start];
  }
  final first = int.parse(a[2]!), last = int.parse(b[2]!);
  return [
    for (int n = math.min(first, last); n <= math.max(first, last); n++)
      '${a[1]}$n',
  ];
}
