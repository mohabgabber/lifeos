part of 'toolbox.dart';

const _units = <String, Map<String, num>>{
  'Length': {
    'm': 1,
    'km': 1000,
    'cm': .01,
    'mm': .001,
    'ft': .3048,
    'in': .0254,
    'mi': 1609.344,
  },
  'Mass': {'kg': 1, 'g': .001, 'lb': .45359237, 'oz': .028349523125},
  'Storage': {
    'B': 1,
    'KB': 1000,
    'MB': 1e6,
    'GB': 1e9,
    'KiB': 1024,
    'MiB': 1048576,
    'GiB': 1073741824,
  },
  'Temperature': {'C': 1, 'F': 1, 'K': 1},
  'Speed': {'m/s': 1, 'km/h': 1 / 3.6, 'mph': .44704},
  'Time': {'s': 1, 'min': 60, 'h': 3600, 'days': 86400},
  'Energy': {'J': 1, 'kJ': 1000, 'kcal': 4184, 'Wh': 3600, 'kWh': 3600000},
};
const _doubleInputs = [
  'Percentage',
  'Change (%)',
  'Power',
  'Resistance (V / A)',
  'Power (V × A)',
  'Days between',
];
String toolboxResult(Json v) {
  final String a = v['a'] ?? '',
      b = v['b'] ?? '',
      kind = v['kind'],
      from = v['from'] ?? '',
      to = v['to'] ?? '';
  if (a.isEmpty || b.isEmpty && _doubleInputs.contains(kind)) return '—';
  try {
    if (kind == 'Number base') {
      if (a.length > 128) return 'Check digits';
      return BigInt.parse(
        a,
        radix: int.parse(from),
      ).toRadixString(int.parse(to)).toUpperCase();
    }
    if (kind == 'Time zone') {
      final date = tz.TZDateTime.from(DateTime.parse(a), tz.getLocation(to));
      return '${date.toString().split('.').first} · $to';
    }
    if (kind == 'Days between') {
      DateTime date(String s) {
        final d = DateTime.parse(s);
        if (d.toIso8601String().split('T').first != s) {
          throw const FormatException();
        }
        return DateTime.utc(d.year, d.month, d.day);
      }

      return '${date(b).difference(date(a)).inDays} days';
    }
    final n = double.parse(a), m = double.tryParse(b) ?? double.nan;
    num result;
    String label = '';
    if (kind == 'Temperature') {
      final c = from == 'F'
          ? (n - 32) * 5 / 9
          : from == 'K'
          ? n - 273.15
          : n;
      result = c < -273.15
          ? double.nan
          : to == 'F'
          ? c * 9 / 5 + 32
          : to == 'K'
          ? c + 273.15
          : c;
      label = to;
    } else if (_units.containsKey(kind)) {
      result = n * _units[kind]![from]! / _units[kind]![to]!;
      label = to;
    } else {
      result = switch (kind) {
        'Percentage' => n * m / 100,
        'Change (%)' => 100 * (m - n) / n.abs(),
        'Power' => math.pow(n, m),
        'Square root' => math.sqrt(n),
        'Log base 10' => math.log(n) / math.ln10,
        'Sine (°)' => math.sin(n * math.pi / 180),
        'Cosine (°)' => math.cos(n * math.pi / 180),
        'Resistance (V / A)' => n / m,
        'Power (V × A)' => n * m,
        _ => double.nan,
      };
      label = switch (kind) {
        'Change (%)' => '%',
        'Resistance (V / A)' => 'Ω',
        'Power (V × A)' => 'W',
        _ => '',
      };
    }
    return result.isFinite
        ? '${result.toStringAsFixed(int.parse(v['places'] ?? '4'))} $label'
              .trim()
        : 'Check values';
  } catch (_) {
    return 'Check values';
  }
}

class _Calc extends StatefulWidget {
  const _Calc();
  @override
  State<_Calc> createState() => _CalcState();
}

class _CalcState extends State<_Calc> {
  Json v = {'a': '1', 'kind': 'Length', 'from': 'm', 'to': 'km', 'places': '4'};
  List<String> opts(String kind) {
    if (kind == 'Number base') return ['10', '16', '2', '8'];
    if (kind == 'Time zone') {
      return tz.timeZoneDatabase.locations.keys.toList()..sort();
    }
    return _units[kind]?.keys.toList() ?? [];
  }

  void redraw(String _) => setState(() {});
  @override
  Widget build(BuildContext context) {
    final String k = v['kind'];
    final list = opts(k);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        pick(
          v,
          'kind',
          'Calculator',
          options([
            ..._units.keys,
            ..._doubleInputs,
            'Square root',
            'Log base 10',
            'Sine (°)',
            'Cosine (°)',
            'Number base',
            'Time zone',
          ]),
          (kind) {
            if (kind == 'Time zone') zones.initializeTimeZones();
            final choices = opts(kind);
            setState(() {
              v = {
                'kind': kind,
                'places': '4',
                if (choices.isNotEmpty) ...{
                  'from': choices.first,
                  'to': kind == 'Time zone' ? 'UTC' : choices[1],
                },
              };
            });
          },
        ),
        KeyedSubtree(
          key: ValueKey(k),
          child: Column(
            children: [
              input(
                v,
                'a',
                k == 'Time zone'
                    ? 'Local time · YYYY-MM-DD HH:MM'
                    : k == 'Days between'
                    ? 'Start · YYYY-MM-DD'
                    : k == 'Percentage'
                    ? 'Percent'
                    : k.contains('V ')
                    ? 'Volts'
                    : 'Value',
                changed: redraw,
              ),
              if (_doubleInputs.contains(k))
                input(
                  v,
                  'b',
                  k == 'Days between'
                      ? 'End · YYYY-MM-DD'
                      : k == 'Percentage'
                      ? 'Of'
                      : k == 'Power'
                      ? 'Exponent'
                      : k.contains('V ')
                      ? 'Amps'
                      : 'To',
                  changed: redraw,
                ),
            ],
          ),
        ),
        if (list.isNotEmpty) ...[
          if (k != 'Time zone') pick(v, 'from', 'From', options(list), redraw),
          pick(v, 'to', 'To', options(list), redraw),
        ],
        if (!['Time zone', 'Number base', 'Days between'].contains(k))
          pick(
            v,
            'places',
            'Decimal places',
            options(['0', '2', '4', '6', '8', '10', '12']),
            redraw,
          ),
        SelectableText(
          toolboxResult(v),
          style: TextStyle(fontSize: 24, color: mint),
        ),
      ],
    );
  }
}
