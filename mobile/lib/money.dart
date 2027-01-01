part of 'main.dart';

// Keep API amounts, user input and rates exact. The only rounding is at the
// currency display boundary. Chart dimensions may use floating point pixels.
class _Amount {
  final BigInt _units, _denominator;
  _Amount._(this._units, this._denominator);
  static final zero = _Amount._(BigInt.zero, BigInt.one);
  static final _plain = RegExp(r'^-?\d+(?:\.\d+)?$');

  static _Amount? parse(dynamic raw) {
    if (raw is _Amount) return raw;
    final s = raw.toString().trim();
    if (s.length > 120 || !_plain.hasMatch(s)) return null;
    final parts = s.split('.');
    final places = parts.length == 1 ? 0 : parts.last.length;
    return _Amount._(BigInt.parse(parts.join()), BigInt.from(10).pow(places));
  }

  bool get negative => _units.isNegative;
  bool get positive => _units > BigInt.zero;
  bool get isZero => _units == BigInt.zero;
  _Amount operator -() => _Amount._(-_units, _denominator);
  _Amount operator +(_Amount other) {
    final scale = _denominator ~/ _denominator.gcd(other._denominator);
    return _Amount._(
      _units * (scale * other._denominator ~/ _denominator) +
          other._units * scale,
      scale * other._denominator,
    );
  }

  _Amount operator -(_Amount other) => this + -other;
  _Amount operator *(_Amount other) =>
      _Amount._(_units * other._units, _denominator * other._denominator);
  _Amount operator /(_Amount other) {
    assert(other.positive);
    return _Amount._(_units * other._denominator, _denominator * other._units);
  }

  _Amount abs() => negative ? -this : this;
  double get chartValue => _units / _denominator;
  double progress(_Amount limit) =>
      !positive || !limit.positive ? 0 : (this / limit).chartValue.clamp(0, 1);

  String decimal(int places, {bool group = false}) {
    final n =
        (_units.abs() * BigInt.from(10).pow(places) + (_denominator >> 1)) ~/
        _denominator;
    final digits = n.toString().padLeft(places + 1, '0');
    final split = digits.length - places;
    final text = StringBuffer(negative && n != BigInt.zero ? '-' : '');
    for (var i = 0; i < split; i++) {
      if (group && i > 0 && (split - i) % 3 == 0) text.write(',');
      text.write(digits[i]);
    }
    if (places > 0) text.write('.${digits.substring(split)}');
    return text.toString();
  }
}

// Empty previews and missing values may be omitted in partial sums.
_Amount _amount(dynamic value) => _Amount.parse(value) ?? _Amount.zero;
int _digits(String currency) =>
    NumberFormat.simpleCurrency(
      locale: 'en_US',
      name: currency,
    ).decimalDigits ??
    2;
String money(dynamic amount, String currency) {
  final exact = _Amount.parse(amount);
  if (exact == null) return 'No quote';
  return '$currency ${_digitsForDisplay(exact.decimal(_digits(currency), group: true))}';
}

String? _amountError(String value, String currency, {bool signed = false}) {
  final exact = _Amount.parse(value);
  if (exact == null) return 'Use a decimal number';
  if (!signed && !exact.positive) return 'Enter a positive amount';
  final places = _digits(currency);
  if (!(_amount(exact.decimal(places)) - exact).isZero) {
    return places == 0
        ? 'Use whole $currency'
        : 'Use up to $places decimal places';
  }
  return null;
}
