part of 'main.dart';

typedef _CashEvent = ({String name, _Amount change, String status});
DateTime _cashMonth(DateTime base, int month, int anchor) {
  final first = DateTime.utc(base.year, base.month + month);
  return DateTime.utc(
    first.year,
    first.month,
    math.min(anchor, DateTime.utc(first.year, first.month + 1, 0).day),
  );
}

({
  List<_Amount> balances,
  Map<int, List<_CashEvent>> events,
  Set<String> missing,
  int low,
  int breach,
})
_cashPath({
  required _Amount cash,
  required int days,
  required DateTime today,
  required List<Json> obligations,
  required Json rates,
  required String currency,
  required bool includeIncome,
  required _Amount reserve,
  required _Amount purchase,
  required int onDay,
  required int payments,
  required _Amount fees,
}) {
  final start = DateTime.utc(today.year, today.month, today.day);
  DateTime date(String raw) {
    final d = DateTime.parse(raw);
    return DateTime.utc(d.year, d.month, d.day);
  }

  final events = <int, List<_CashEvent>>{}, missing = <String>{};
  void add(int i, String name, _Amount change, [String status = 'Scenario']) {
    if (i >= 0 && i <= days) {
      (events[i] ??= []).add((name: name, change: change, status: status));
    }
  }

  final seen = <String>{};
  for (final r in obligations) {
    if (r['kind'] == 'preview') {
      final offset = date(r['date']).difference(start).inDays;
      final amount = _amount(r['amount']);
      if (r['type'] == 'Internal transfer') {
        continue;
      }
      add(
        offset,
        r['name'],
        r['type'] == 'Incoming transfer' ? amount : -amount,
      );
      continue;
    }
    if (r['paused'] == true ||
        r['settled'] == true ||
        r['kind'] != 'recurring' ||
        DateTime.tryParse(r['nextDate'] ?? '') == null) {
      continue;
    }
    if (r['id'] != null && !seen.add(r['id'].toString())) {
      continue;
    }
    final income = r['subtype'] == 'income';
    if (income && !includeIncome) {
      continue;
    }
    final code = r['currency'] as String? ?? currency;
    final rate = code == currency ? _amount(1) : _amount(rates[code]);
    final due = date(r['nextDate']);
    final anchor = DateTime.tryParse(r['date'] ?? '')?.day ?? due.day;
    for (int n = 0; n < 1200; n++) {
      final d = switch (r['frequency']) {
        'weekly' => due.add(Duration(days: n * 7)),
        'monthly' => _cashMonth(due, n, anchor),
        _ => _cashMonth(due, n * 12, anchor),
      };
      final offset = d.difference(start).inDays;
      if (offset > days ||
          ((r['endDate'] ?? '') != '' && day(d).compareTo(r['endDate']) > 0)) {
        break;
      }
      if (n == 0 && _skipsNext(r)) {
        continue;
      }
      if (!rate.positive) {
        missing.add(code);
        break;
      }
      final amount =
          _amount(
            n == 0 && _hasNextChange(r) ? r['exceptionAmount'] : r['amount'],
          ) *
          rate;
      add(
        math.max(0, offset),
        '${offset < 0 ? 'Overdue · ' : ''}${r['name']}',
        income ? amount : -amount,
        income
            ? 'Expected'
            : r['confirmed'] == true
            ? 'Confirmed'
            : 'Scheduled',
      );
    }
  }
  if (purchase.positive) {
    final when = start.add(Duration(days: onDay));
    for (int n = 0; n < payments; n++) {
      final d = _cashMonth(when, n, when.day);
      add(
        d.difference(start).inDays,
        payments == 1
            ? 'Planned purchase'
            : 'Installment ${n + 1} of $payments',
        -(purchase + fees) / _amount(payments),
      );
    }
  }
  int low = 0, breach = -1;
  var available = cash - reserve;
  final balances = <_Amount>[];
  for (int i = 0; i <= days; i++) {
    for (final e in events[i] ?? const <_CashEvent>[]) {
      available = available + e.change;
    }
    balances.add(available);
    if ((available - balances[low]).negative) {
      low = i;
    }
    if (available.negative && breach < 0) {
      breach = i;
    }
  }
  return (
    balances: balances,
    events: events,
    missing: missing,
    low: low,
    breach: breach,
  );
}

extension _PathChart on _CashPreviewState {
  Future<void> planChange() async {
    String type = 'Subscription', amount = '', name = '';
    final earliest = DateUtils.dateOnly(DateTime.now());
    var date = earliest.add(Duration(days: cursor));
    final result = await showDialog<Json>(
      context: context,
      builder: (dialog) => StatefulBuilder(
        builder: (ctx, change) => AlertDialog(
          title: const Text('Add a possible change'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  'Only add amounts outside existing bills and reserves. This preview ends when you leave.',
                ),
                gap(),
                DropdownButton<String>(
                  isExpanded: true,
                  value: type,
                  items: [
                    for (final v in [
                      'Subscription',
                      'Debt payment',
                      'Savings allocation',
                      'Planned purchase',
                      'Outgoing transfer',
                      'Incoming transfer',
                      'Internal transfer',
                    ])
                      DropdownMenuItem(value: v, child: Text(v)),
                  ],
                  onChanged: (v) => change(() => type = v!),
                ),
                if (type == 'Internal transfer')
                  const Text(
                    'Moving cash between the selected accounts has no net effect.',
                  ),
                TextField(
                  decoration: const InputDecoration(labelText: 'Description'),
                  onChanged: (v) => name = v.trim(),
                ),
                gap(),
                TextField(
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                  ),
                  decoration: InputDecoration(
                    labelText: 'Amount',
                    suffixText: widget.currency,
                  ),
                  onChanged: (v) => change(() => amount = v.trim()),
                ),
                TextButton.icon(
                  icon: const Icon(Icons.event),
                  label: Text(humanDay(day(date))),
                  onPressed: () async {
                    final chosen = await showDatePicker(
                      context: ctx,
                      initialDate: date,
                      firstDate: earliest,
                      lastDate: DateTime(
                        earliest.year,
                        earliest.month,
                        earliest.day + 90,
                      ),
                    );
                    if (chosen != null && ctx.mounted) {
                      change(() => date = chosen);
                    }
                  },
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: _amount(amount).positive
                  ? () => Navigator.pop(ctx, <String, dynamic>{
                      'kind': 'preview',
                      'date': day(date),
                      'name': name.isEmpty ? type : '$type · $name',
                      'type': type,
                      'amount': amount,
                    })
                  : null,
              child: const Text('Preview'),
            ),
          ],
        ),
      ),
    );
    if (result != null && mounted) {
      extraPlans.add(result);
      final offset = DateTime.utc(date.year, date.month, date.day)
          .difference(DateTime.utc(earliest.year, earliest.month, earliest.day))
          .inDays;
      changePath(index: offset, days: offset > horizon ? 90 : horizon);
    }
  }

  Widget pathChart(
    Widget Function(String, String, ValueChanged<String>) amount,
  ) {
    if (parts > 1 &&
        fees.isNotEmpty &&
        !RegExp(r'^\d{1,20}(\.\d{1,8})?$').hasMatch(fees)) {
      return Column(
        children: [
          if (parts > 1)
            amount('Total fees', fees, (v) => changePath(extra: v)),
          const Text(
            'Use non-negative amounts for the purchase, reserve and fees.',
          ),
        ],
      );
    }
    final now = DateTime.now();
    String label(int i) =>
        DateFormat.MMMd().format(DateTime(now.year, now.month, now.day + i));
    scenario(int start, int payments) => _cashPath(
      cash: widget.cash!,
      days: horizon,
      today: now,
      obligations: [...widget.obligations, ...extraPlans],
      rates: widget.rates,
      currency: widget.currency,
      includeIncome: incomes,
      reserve: widget.goals + _amount(reserve),
      purchase: _amount(purchase),
      onDay: start,
      payments: payments,
      fees: payments == 1 ? _Amount.zero : _amount(fees),
    );
    final path = scenario(when, parts);
    final immediate = scenario(0, 1);
    final short = immediate.balances.lastIndexWhere((v) => v.negative);
    final safeDay = short + 1;
    final baseline = scenario(horizon + 1, 1);
    final possible =
        safeDay <= horizon && baseline.breach < 0 && path.missing.isEmpty;
    String fmt(_Amount x) => money(x, widget.currency);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: [
            for (final d in [30, 60, 90])
              ChoiceChip(
                label: Text('$d days'),
                selected: horizon == d,
                onSelected: (_) => changePath(days: d),
              ),
          ],
        ),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Include expected income'),
          value: incomes,
          onChanged: (v) => changePath(incoming: v),
        ),
        for (final plan in extraPlans)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(plan['name']),
            subtitle: Text(
              "${humanDay(plan['date'])} · ${fmt(_amount(plan['amount']))}",
            ),
            trailing: IconButton(
              tooltip: 'Remove scenario',
              icon: const Icon(Icons.close),
              onPressed: () {
                extraPlans.remove(plan);
                changePath();
              },
            ),
          ),
        Align(
          alignment: Alignment.centerLeft,
          child: TextButton.icon(
            onPressed: planChange,
            icon: const Icon(Icons.add),
            label: const Text('Add a bill, transfer or goal'),
          ),
        ),
        pair('Projected after commitments', fmt(baseline.balances.last)),
        if (_amount(purchase).positive) ...[
          pair('Low if bought today', fmt(immediate.balances[immediate.low])),
          if (possible && safeDay > 0)
            TextButton(
              onPressed: () => changePath(buy: safeDay, count: 1),
              child: Text('Save first · buy on ${label(safeDay)}'),
            )
          else if (!possible)
            Text(
              'No confirmed date within this window keeps the full purchase above reserve.',
              style: muted,
            ),
          Text('Buy on ${label(when)}'),
          Slider(
            value: when.toDouble(),
            max: horizon.toDouble(),
            divisions: horizon,
            onChanged: (v) => changePath(buy: v.round()),
          ),
          Wrap(
            spacing: 6,
            children: [
              for (final n in [1, 2, 3, 6])
                ChoiceChip(
                  label: Text(n == 1 ? 'In full' : '$n payments'),
                  selected: parts == n,
                  onSelected: (_) => changePath(count: n),
                ),
            ],
          ),
          if (parts > 1) ...[
            gap(),
            amount('Total installment fees', fees, (v) => changePath(extra: v)),
            gap(),
            Text(
              'Monthly · ${fmt((_amount(purchase) + _amount(fees)) / _amount(parts))} per payment. Only dates in view are counted.',
              style: muted,
            ),
          ],
        ],
        gap(),
        Text(
          'Lowest · ${fmt(path.balances[path.low])} on ${label(path.low)}',
          style: heading,
        ),
        if (path.breach >= 0)
          Text(
            'First shortfall on ${label(path.breach)}',
            style: TextStyle(color: coral),
          ),
        if (path.missing.isNotEmpty)
          Text(
            'Missing rates · ${path.missing.join(', ')} excluded',
            style: TextStyle(color: amber),
          ),
        gap(),
        SizedBox(
          height: 94,
          child: CustomPaint(
            painter: Trend(path.balances.map((a) => a.chartValue).toList()),
          ),
        ),
        Slider(
          value: cursor.toDouble(),
          max: horizon.toDouble(),
          divisions: horizon,
          label: label(cursor),
          onChanged: (v) => changePath(index: v.round()),
        ),
        Text(
          '${label(cursor)} · ${fmt(path.balances[cursor])} after reserve',
          style: heading,
        ),
        for (final event in path.events[cursor] ?? const <_CashEvent>[])
          pair(
            '${event.status} · ${event.name}',
            fmt(event.change),
            color: switch (event.status) {
              'Expected' => mint,
              'Scenario' => amber,
              _ => fg,
            },
          ),
        if (path.events[cursor] == null)
          Text('No scheduled changes', style: muted),
        gap(),
        Text(
          'Preview only. Includes unpaid recurring entries for these cash accounts at current rates. Add only reserves outside those entries.',
          style: muted,
        ),
      ],
    );
  }
}
