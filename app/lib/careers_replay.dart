part of 'careers.dart';

/// Only marks through the last simulated fill are exposed to the chart.
/// Never rebalance against a price visible when the decision was submitted.
class CareerReplay {
  CareerReplay(List<Json> series, Json config, List<Json> orders) {
    final start = series.indexWhere(
      (p) => (p['date'] as String).compareTo(config['start']) >= 0,
    );
    final end = series.lastIndexWhere(
      (p) => (p['date'] as String).compareTo(config['end']) <= 0,
    );
    final stop = math.min(end, start + 60);
    final today = start + orders.length;
    if (start < 2 || stop - start < 3 || today >= stop) {
      throw const ApiFailure(
        'Use a period with two earlier observations and at least four within the range.',
      );
    }
    final field = config['symbol'] == 'USD' ? 'value' : config['symbol'];
    double at(int i) => (series[i][field] as num).toDouble();
    final bps = (config['cost'] as num) / 10000;
    if (!bps.isFinite || bps < 0 || bps > .05) {
      throw const ApiFailure('Use costs between 0 and 500 basis points.');
    }
    var cash = 10000.0, qty = 0.0;
    for (final (i, order) in orders.indexed) {
      final idx = start + i + 1, price = at(idx);
      final w = (order['weight'] as num) / 100;
      if (!w.isFinite || w < 0 || w > 1 || price <= 0) {
        throw const ApiFailure(
          'This replay contains an invalid weight or price.',
        );
      }
      final position = qty * price, equity = cash + position;
      // Solve for the notional that hits the requested weight AFTER fees.
      final gap = w * equity - position;
      final change = gap / (1 + gap.sign * w * bps), fee = change.abs() * bps;
      fees += fee;
      cash -= change + fee;
      qty += change / price;
      ledger.add({
        'signal': series[idx - 1]['date'],
        'date': series[idx]['date'],
        'fix': price,
        'fee': fee,
        'delta': change,
        'units': qty,
        'cash': cash,
        'total': cash + qty * price,
        'thesis': order['thesis'],
      });
    }
    left = stop - today - 1;
    final ix = left == 0 ? stop : today;
    if (left == 0) {
      exitFee = qty * at(ix) * bps;
      passive = at(ix) / at(start + 1) - 1;
    }
    wealth = cash + qty * at(ix) - exitFee;
    units = left == 0 ? 0.0 : qty;
    for (int i = math.max(0, start - 70); i <= ix; i++) {
      marks.add(at(i));
      dates.add(series[i]['date']);
    }
  }
  final ledger = <Json>[];
  final dates = <String>[];
  final marks = <double>[];
  double fees = 0.0, exitFee = 0.0;
  late final double wealth, units;
  double? passive;
  late final int left;
}

extension _HistoricalReplay on _CareersState {
  Future<void> postReplay(List<Json> updated, int index) => guard(() async {
    final result = await room.call('document', {
      'key': 'replay',
      'version': versions['replay'],
      'content': jsonEncode(updated),
    });
    if (!active) return;
    redraw(() {
      versions['replay'] = result['version'];
      runs = updated;
      runIndex = index;
      thesis = '';
      orderVersion++;
    });
  });
  void createReplay([int? branch]) {
    if (runs.length >= 50) return;
    final origin = branch == null ? null : runs[runIndex];
    final params = origin?['config'] ?? Json.of(spec);
    final orders = branch == null
        ? <Json>[]
        : rows(origin!['orders']).take(branch).toList();
    try {
      CareerReplay(series, params, orders);
    } on ApiFailure catch (e) {
      message(reason(e));
      return;
    }
    final fork = origin == null
        ? ''
        : ' · fork of ${origin['label'].split(' ·').first}';
    final next = <String, dynamic>{
      'config': params,
      'orders': orders,
      'label': 'Run ${runs.length + 1}$fork',
    };
    unawaited(postReplay([next, ...runs], 0));
  }

  void trade() {
    if (busy || thesis.trim().length < 10) return;
    final updated = List<Json>.of(runs);
    updated[runIndex] = {
      ...runs[runIndex],
      'orders': [
        ...rows(runs[runIndex]['orders']),
        {'weight': weight, 'thesis': thesis.trim()},
      ],
    };
    unawaited(postReplay(updated, runIndex));
  }

  Widget replayDesk() {
    final run = runs.isEmpty ? null : runs[runIndex];
    final c = run?['config'] ?? spec;
    final orders = rows(run?['orders']);
    CareerReplay? r;
    try {
      r = CareerReplay(series, c, orders);
    } on ApiFailure {
      r = null;
    }
    final replay = r;
    return scroll([
      pageTitle(
        'Trade the next fixing',
        'EUR / ${c['symbol']}   ·   ${c['cost']} bp per side   ·   Up to 60 sessions',
      ),
      label(
        'Start with 10,000 ${c['symbol']}. Choose the EUR allocation today. The order fills at the next published rate. The final fixing closes the position. No interest, leverage or carry.',
      ),
      _space,
      if (run != null)
        DropdownButton<int>(
          isExpanded: true,
          value: runIndex,
          items: [
            for (final (i, x) in runs.indexed)
              DropdownMenuItem(
                value: i,
                child: Text(
                  "${x['label']}   ·   ${x['config']['symbol']}   ·   ${x['config']['start']}",
                  overflow: TextOverflow.ellipsis,
                ),
              ),
          ],
          onChanged: busy
              ? null
              : (i) => redraw(() {
                  runIndex = i!;
                  thesis = '';
                  orderVersion++;
                }),
        ),
      _space,
      row([
        primary(
          "Start from ${spec['start']}",
          busy || runs.length >= 50 ? null : () => createReplay(),
        ),
        TextButton(
          onPressed: () => go('Backtest'),
          child: const Text('Edit test window'),
        ),
        if (run != null && replay != null)
          TextButton.icon(
            icon: const Icon(Icons.file_download_outlined),
            onPressed: () => export(
              'replay.json',
              utf8.encode(
                jsonEncode({
                  'run': run,
                  'ledger': replay.ledger,
                  'exitFee': replay.exitFee,
                  'wealth': replay.wealth,
                }),
              ),
            ),
            label: const Text('Audit file'),
          ),
        IconButton(
          tooltip: 'Reload replay runs',
          icon: const Icon(Icons.sync),
          onPressed: busy ? null : () => guard(() => readDocument('replay')),
        ),
      ]),
      _section,
      if (replay == null)
        label(
          'Select a period with two earlier observations and four in range.',
          color: warm,
        )
      else ...[
        label(
          'Through ${replay.dates.last}   /   ${c['symbol']} per EUR',
          color: accent,
        ),
        _space,
        _SeriesChart(
          values: replay.marks,
          labels: replay.dates,
          tint: accent,
          decimals: 4,
        ),
        if (run != null) ...[
          _space,
          stats([
            metric('Equity', _number(replay.wealth, 2)),
            metric('Return', _pct(replay.wealth / 10000 - 1)),
            metric('Fees', _number(replay.fees + replay.exitFee, 2)),
            metric('EUR held', _number(replay.units, 2)),
          ]),
          _section,
          if (replay.left > 0)
            box([
              title('Target ${weight.round()}% EUR', size: 18),
              _space,
              label(
                '${replay.left} decisions left   ·   Last allocation ${orders.lastOrNull?['weight'] ?? 0}%',
              ),
              Slider(
                min: 0,
                max: 100,
                divisions: 20,
                value: weight,
                onChanged: busy ? null : (v) => redraw(() => weight = v),
              ),
              TextFormField(
                key: ValueKey('thesis/$orderVersion'),
                initialValue: thesis,
                enabled: !busy,
                minLines: 2,
                maxLines: 4,
                maxLength: 300,
                decoration: const InputDecoration(
                  labelText: 'Trading thesis',
                  hintText: 'Explain the risk or what would change your decision in at least 10 characters.',
                ),
                onChanged: (v) => redraw(() => thesis = v),
              ),
              _space,
              Align(
                alignment: Alignment.centerLeft,
                child: primary(
                  'Submit and reveal',
                  busy || thesis.trim().length < 10 ? null : trade,
                ),
              ),
            ], color: accent)
          else
            box([
              title('Replay complete', size: 21),
              _space,
              Text(
                'Exit at ${_number(replay.marks.last, 4)}. Holding EUR passively from the first fill before fees returned ${_pct(replay.passive!)}. Inspect your original rationale before attributing the difference to skill.',
              ),
            ]),
          _section,
          title('Decision log'),
          _space,
          for (final (j, row) in replay.ledger.indexed.toList().reversed)
            ExpansionTile(
              key: PageStorageKey('replay/${run['label']}/$j'),
              tilePadding: EdgeInsets.zero,
              title: Text('${row['signal']} → ${row['date']}'),
              subtitle: label(
                '${_signed(row['delta'], 2)} ${c['symbol']} traded   ·   ${_number(row['fix'], 4)}',
              ),
              children: [
                box([
                  Text(row['thesis']),
                  _space,
                  label(
                    'Fee ${_number(row['fee'], 2)}. Cash ${_number(row['cash'], 2)} + ${_number(row['units'], 4)} EUR × ${_number(row['fix'], 4)} = ${_number(row['total'], 2)} ${c['symbol']}',
                  ),
                  _space,
                  TextButton(
                    onPressed: busy || runs.length >= 50
                        ? null
                        : () => createReplay(j),
                    child: const Text('Branch before this order'),
                  ),
                ]),
              ],
            ),
        ],
      ],
      _space,
      label(
        'ECB historical reference rates may include revisions. This replay hides later observations. Actual transaction prices can differ.',
      ),
    ]);
  }
}
