// Text sent to speech engines only. Display text and source citations stay intact.
const _small = [
  'zero',
  'one',
  'two',
  'three',
  'four',
  'five',
  'six',
  'seven',
  'eight',
  'nine',
  'ten',
  'eleven',
  'twelve',
  'thirteen',
  'fourteen',
  'fifteen',
  'sixteen',
  'seventeen',
  'eighteen',
  'nineteen',
];
const _tens = [
  '',
  '',
  'twenty',
  'thirty',
  'forty',
  'fifty',
  'sixty',
  'seventy',
  'eighty',
  'ninety',
];
const _ordinal = [
  '',
  'first',
  'second',
  'third',
  'fourth',
  'fifth',
  'sixth',
  'seventh',
  'eighth',
  'ninth',
  'tenth',
  'eleventh',
  'twelfth',
  'thirteenth',
  'fourteenth',
  'fifteenth',
  'sixteenth',
  'seventeenth',
  'eighteenth',
  'nineteenth',
  'twentieth',
  'twenty-first',
  'twenty-second',
  'twenty-third',
  'twenty-fourth',
  'twenty-fifth',
  'twenty-sixth',
  'twenty-seventh',
  'twenty-eighth',
  'twenty-ninth',
  'thirtieth',
  'thirty-first',
];
const _months = [
  '',
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
];
String _count(int n) {
  if (n < 20) {
    return _small[n];
  }
  if (n < 100) {
    return _tens[n ~/ 10] + (n % 10 == 0 ? '' : '-${_small[n % 10]}');
  }
  for (final e in const {
    1000000000000: 'trillion',
    1000000000: 'billion',
    1000000: 'million',
    1000: 'thousand',
    100: 'hundred',
  }.entries) {
    if (n >= e.key) {
      final rest = n % e.key;
      final prefix = '${_count(n ~/ e.key)} ${e.value}';
      if (rest == 0) return prefix;
      return '$prefix${rest < 100 ? " and " : " "}${_count(rest)}';
    }
  }
  return '$n';
}

String _year(int y) =>
    y >= 2010 && y < 2100 ? 'twenty ${_count(y % 100)}' : _count(y);
String _decimal(String input) {
  final parts = input.replaceAll(',', '').split('.');
  final n = int.tryParse(parts.first);
  if (n == null || n < 0 || n > 999999999999999) {
    return input;
  }
  return _count(n) +
      (parts.length == 1
          ? ''
          : ' point ${parts.last.split('').map((x) => _small[int.parse(x)]).join(' ')}');
}

String _units(int n, String unit) => '${_count(n)} $unit${n == 1 ? '' : 's'}';
String prepareSpeech(
  String input, {
  bool playback = false,
  bool monthFirst = false,
}) {
  var s = input;
  void sub(String p, String Function(Match) replace) {
    s = s.replaceAllMapped(RegExp(p), replace);
  }

  int num(Match m, int i) => int.parse(m[i]!);
  sub(r'\b(\d{1,2})/(\d{1,2})/(\d{4})\b', (m) {
    final d = num(m, monthFirst ? 2 : 1),
        mo = num(m, monthFirst ? 1 : 2),
        y = num(m, 3);
    if (d < 1 || mo < 1 || mo > 12 || DateTime.utc(y, mo, d).month != mo) {
      return m[0]!;
    }
    return 'the ${_ordinal[d]} of ${_months[mo]} ${_year(y)}';
  });
  sub(
    r'\bQ([1-4])\s+(\d{4})\b',
    (m) => 'the ${_ordinal[num(m, 1)]} quarter of ${_year(num(m, 2))}',
  );
  sub(r'\b(\d{1,2}):([0-5]\d)(?::([0-5]\d))?(?:\s*([AaPp][Mm])\b)?\b', (m) {
    var h = num(m, 1);
    final t = num(m, 2);
    if (playback || m[3] != null) {
      final parts = [
        if (m[3] != null && h > 0) _units(h, 'hour'),
        if ((m[3] == null ? h : t) > 0) _units(m[3] == null ? h : t, 'minute'),
        if ((m[3] == null ? t : num(m, 3)) > 0)
          _units(m[3] == null ? t : num(m, 3), 'second'),
      ];
      return parts.isEmpty ? 'the beginning' : parts.join(' and ');
    }
    if (m[4] != null && h >= 1 && h <= 12) {
      h = h % 12 + (m[4]!.toLowerCase() == 'pm' ? 12 : 0);
    }
    if (h > 23) {
      return m[0]!;
    }
    if (t == 0 && (h == 0 || h == 12)) {
      return h == 0 ? 'midnight' : 'noon';
    }
    final period = h < 5
        ? 'at night'
        : h < 12
        ? 'in the morning'
        : h < 18
        ? 'in the afternoon'
        : h < 22
        ? 'in the evening'
        : 'at night';
    final minute = t == 0
        ? "o'clock"
        : t < 10
        ? 'oh ${_count(t)}'
        : _count(t);
    return '${_count(h % 12 == 0 ? 12 : h % 12)} $minute $period';
  });
  sub(
    r'\b(\d{1,5})h\s*(\d{1,2})m\b',
    (m) => "${_units(num(m, 1), 'hour')} and ${_units(num(m, 2), 'minute')}",
  );
  sub(r'\$([0-9][\d,]*\d|[0-9])(?:\.(\d\d?))?(?![\d.]\d)', (m) {
    final n = int.tryParse(m[1]!.replaceAll(',', ''));
    if (n == null) {
      return m[0]!;
    }
    final c = int.parse((m[2] ?? '').padRight(2, '0'));
    return _units(n, 'dollar') + (c > 0 ? ' and ${_units(c, 'cent')}' : '');
  });
  sub(
    r'\b(\d+)[–-](\d+)(?=\s+(?:minutes|seconds|days|hours|weeks|months|years|steps)\b)',
    (m) => '${_decimal(m[1]!)} to ${_decimal(m[2]!)}',
  );
  sub(
    r'\b(\d+(?:,\d{3})*(?:\.\d+)?)\s*(%|bps\b|kg\b|km\b|ml\b|kcal\b|steps\b)',
    (m) {
      final unit = const {
        '%': 'percent',
        'bps': 'basis points',
        'kg': 'kilograms',
        'km': 'kilometers',
        'ml': 'milliliters',
        'kcal': 'kilocalories',
        'steps': 'steps',
      }[m[2]];
      return '${_decimal(m[1]!)} $unit';
    },
  );
  sub(r'\b(\d+(?:,\d{3})+(?:\.\d+)?|\d+\.\d+)\b', (m) => _decimal(m[0]!));
  return s
      .replaceAll('²', ' squared')
      .replaceAll('³', ' cubed')
      .replaceAll(' + ', ' plus ')
      .replaceAll(' = ', ' equals ')
      .replaceAll(' × ', ' times ');
}
