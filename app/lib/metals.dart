part of 'main.dart';

const _weightUnits = {'g': 'Grams', 'kg': 'Kilograms', 'ozt': 'Troy ounces'};
const _metalCosts = {
  'acquisitionFees': 'Acquisition fees',
  'workmanship': 'Workmanship',
  'resaleDeduction': 'Fixed resale deduction',
};

bool _isMetal(Json r) => r['kind'] == 'gold' || r['kind'] == 'silver';
String _basis(Json r) =>
    r['metalBasis'] == 'reference' ? 'reference' : 'liquidation';
String _metalType(Json r) => switch (r['metalPriceType']) {
  'spot' => 'Pure spot',
  'dealer' => 'Dealer',
  _ => trackedMetal(r) ? 'Dealer' : 'Manual price',
};

class _MetalDrafts {
  final prices = <(String, String), Json>{};
  final costs = <String, Json>{};

  void change(
    Json form,
    String currency,
    String grade,
    String next,
    String newGrade,
  ) {
    if (currency == next && grade == newGrade) return;
    prices[(currency, grade)] = {
      for (final k in ['referencePrice', 'quoteDate']) k: form.remove(k) ?? '',
    };
    form.addAll(prices[(next, newGrade)] ?? {});
    if (currency != next) {
      costs[currency] = {
        for (final k in ['spotPrice', ..._metalCosts.keys])
          k: form.remove(k) ?? '',
      };
      form.addAll(costs[next] ?? {});
    }
  }
}

_Amount _grams(Json form) =>
    _amount(form['quantity']) *
    _amount(switch (form['weightUnit']) {
      'kg' => '1000',
      'ozt' => '31.1034768',
      _ => '1',
    });

_Amount? _spotPerGram(Json f, String grade) {
  final spot = _Amount.parse(f['spotPrice']);
  final gold = f['kind'] == 'gold';
  final purity = _amount(gold ? grade.replaceFirst(RegExp(r'K$'), '') : grade);
  final denominator = _amount(gold ? 24 : 1000);
  if (spot == null || !purity.positive || (denominator - purity).negative) {
    return null;
  }
  return spot * purity / denominator / _amount('31.1034768');
}

List<Widget> _metalInputs(
  BuildContext context,
  Json f,
  VoidCallback rebuild,
  Json? quote,
  String grade,
) {
  final String code = f['currency'];
  final spot = f['market'] == 'SPOT';
  final grams = _grams(f);
  final reference = _basis(f) == 'reference';
  final typed = spot ? _spotPerGram(f, grade) : _Amount.parse(f['price']);
  final buy = _Amount.parse(quote?['price']) ?? typed;
  final sell = quote?['status'] == 'manual'
      ? buy
      : _Amount.parse(f['referencePrice']) ??
            _Amount.parse(quote?['sellPrice']) ??
            (spot ? typed : null);
  final price = reference ? sell : buy;
  final estimate = price == null
      ? null
      : grams * price -
            (reference ? _Amount.zero : _amount(f['resaleDeduction']));
  final cost =
      _amount(f['cost']) +
      _amount(f['acquisitionFees']) +
      _amount(f['workmanship']);
  return [
    if (f['weightUnit'] != 'g') pair('Weight in grams', grams.decimal(8)),
    if (spot && typed != null)
      pair('Per gram at $grade', "$code ${typed.decimal(8)}"),
    pick(f, 'metalBasis', 'Net worth uses', {
      'liquidation': 'Liquidation value',
      'reference': 'Reference value',
    }, (_) => rebuild()),
    if (estimate != null)
      pair(
        'Estimated ${_basis(f)}',
        money(estimate.negative ? _Amount.zero : estimate, code),
        color: mint,
      )
    else
      Text(
        reference
            ? 'A reference price is needed for this valuation.'
            : 'The holding counts toward net worth once a price is available.',
        style: muted,
      ),
    Text(
      'Liquidation subtracts the fixed resale deduction once. Reference uses your reference price, a dealer selling price or the value at spot.',
      style: muted,
    ),
    gap(),
    KeyedSubtree(
      key: ValueKey('reference-$code-$grade'),
      child: input(
        f,
        'referencePrice',
        'Reference per gram · $code (optional)',
        numeric: true,
        optional: true,
        check: _shareError,
        changed: (_) => rebuild(),
      ),
    ),
    dateInput(
      context,
      f,
      'quoteDate',
      'Price date (optional)',
      rebuild,
      optional: true,
    ),
    input(
      f,
      'provider',
      'Dealer or provider (optional)',
      optional: true,
      check: (v) => v.runes.length > 120 ? 'Use up to 120 characters' : null,
    ),
    for (final entry in _metalCosts.entries)
      KeyedSubtree(
        key: ValueKey('${entry.key}-$code'),
        child: input(
          f,
          entry.key,
          '${entry.value} · $code (optional)',
          numeric: true,
          optional: true,
          check: (v) => _chargeError(v, code),
          changed: (_) => rebuild(),
        ),
      ),
    if ((f['cost'] ?? '') != '') pair(_t('All-in cost'), money(cost, code)),
  ];
}

void _metalPayload(Json f) {
  final unit = f['weightUnit'];
  final weight = f['quantity'] ?? '';
  if (!_weightUnits.containsKey(unit) || _shareError(weight) != null) {
    throw const ApiFailure(
      'Enter a positive weight with up to 8 decimal places.',
    );
  }
  f['weight'] = weight;
  f['quantity'] = '';
  f['metalPriceType'] = switch (f['market']) {
    'METALS' => 'dealer',
    'SPOT' => 'spot',
    _ => 'manual',
  };
  if (f['metalPriceType'] == 'spot') {
    f['market'] = '';
    f.remove('price');
    if (_shareError(f['spotPrice'] ?? '') != null) {
      throw const ApiFailure('Enter the spot price for a pure troy ounce.');
    }
  } else {
    f.remove('spotPrice');
    if (f['metalPriceType'] == 'manual' && (f['price'] ?? '') == '') {
      throw const ApiFailure('Enter a price per gram.');
    }
  }
  for (final k in ['price', 'referencePrice']) {
    if ((f[k] ?? '') != '' && _shareError(f[k]) != null) {
      throw const ApiFailure(
        'Enter positive prices with up to 8 decimal places.',
      );
    }
  }
  for (final k in ['cost', ..._metalCosts.keys]) {
    if ((f[k] ?? '') != '' && _chargeError(f[k], f['currency']) != null) {
      throw const ApiFailure(
        'Check cost, workmanship, fees and the resale deduction.',
      );
    }
  }
}

extension _MetalInfo on _DashboardState {
  Json? metalValue(Json r) => data['metalValues']?[r['id']];

  List<Widget> metalSummary(Json r, {bool detailed = false}) {
    final info = metalValue(r);
    final code = r['currency'];
    final label = titleCase(info?['basis'] ?? _basis(r));
    final entered = r['weightUnit'];
    String side(String field) =>
        info?[field] == null ? 'Unavailable' : money(info![field], code);
    return [
      gap(6),
      Text('${_metalType(r)} · $label value', style: labelStyle),
      if (entered != null && entered != 'g' && r['weight'] != null)
        Text("Original weight · ${r['weight']} $entered", style: muted),
      if (info != null) ...[
        pair('Liquidation', side('liquidation')),
        pair('Reference', side('reference')),
        if (info['gain'] != null)
          pair(
            'Gain or loss',
            side('gain'),
            color: _amount(info['gain']).negative ? amber : mint,
          ),
        if (detailed) ...[
          if (info['unitPrice'] != null)
            pair('Per gram', "$code ${info['unitPrice']}"),
          if (info['source'] != null)
            pair(_t('Valuation source'), info['source']),
          if ((info['asOf'] ?? '') != '')
            pair('Valued on', quoteDate(info['asOf'])),
          if (info['cost'] != null) pair(_t('All-in cost'), side('cost')),
        ],
      ],
      if (detailed) ...[
        if ((r['spotPrice'] ?? '') != '')
          pair('Pure troy ounce', "$code ${r['spotPrice']}"),
        if ((r['referencePrice'] ?? '') != '')
          pair('Reference per gram', "$code ${r['referencePrice']}"),
        if ((r['quoteDate'] ?? '') != '')
          pair('Price date', humanDay(r['quoteDate'])),
        for (final entry in _metalCosts.entries)
          if ((r[entry.key] ?? '') != '')
            pair(entry.value, money(r[entry.key], code)),
      ],
    ];
  }

  List<Widget> metalOverview() {
    final groups = <String, int>{};
    for (final metal in portfolio.where(_isMetal)) {
      final key =
          "${titleCase(metal['kind'])} · ${_metalType(metal)} · ${titleCase(_basis(metal))}";
      groups[key] = (groups[key] ?? 0) + 1;
    }
    return [
      const Divider(),
      Text(_t('Metal valuations'), style: labelStyle),
      for (final entry in groups.entries)
        Text(
          "${entry.key}${entry.value == 1 ? '' : ' · ×${entry.value}'}",
          style: muted,
        ),
      if (portfolio
          .where(_isMetal)
          .any(
            (r) =>
                metalValue(r)?['liquidation'] == null ||
                metalValue(r)?['reference'] == null,
          ))
        Text(
          'Some metals lack a liquidation or reference quote. Investments shows both values.',
          style: muted,
        ),
    ];
  }
}
