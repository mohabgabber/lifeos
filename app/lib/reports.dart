part of 'main.dart';

extension _ReportViews on _DashboardState {
  bool inFocus(Json r) {
    if (overviewFocus.isEmpty) return true;
    if (r['kind'] == 'account') return overviewFocus.contains(r['id']);
    return overviewFocus.contains(r['accountId']) ||
        (const {'transfer', 'certificate', 'stock'}.contains(r['kind']) &&
            overviewFocus.contains(r['toId']));
  }

  int transferSign(Json r, Set<String> focus) {
    if (focus.isEmpty || r['kind'] != 'transfer') return 0;
    return (focus.contains(r['toId']) ? 1 : 0) -
        (focus.contains(r['accountId']) ? 1 : 0);
  }

  _Amount transferCash(Iterable<Json> list, Set<String> focus) => list.fold(
    _Amount.zero,
    (total, r) =>
        total + _amount(transferSign(r, focus)) * _amount(baseValue(r)),
  );

  Future<void> chooseFocus() async {
    final current = scopeGuard();
    final ids = Set<String>.of(overviewFocus);
    final selected = await showAppSheet<Set<String>>(
      context: context,
      builder: (sheet) => StatefulBuilder(
        builder: (sheet, rebuild) => SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 18),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(_t('Overview accounts'), style: heading),
                Text(
                  'Select one or more accounts. Clear the selection to include all holdings.',
                  style: muted,
                ),
                ListTile(
                  title: Text(_t('All accounts')),
                  trailing: ids.isEmpty ? Icon(Icons.check, color: mint) : null,
                  onTap: () => rebuild(ids.clear),
                ),
                Flexible(
                  child: ListView(
                    shrinkWrap: true,
                    children: [
                      for (final account in allAccounts)
                        CheckboxListTile(
                          value: ids.contains(account['id']),
                          title: Text(account['name']),
                          subtitle: Text(
                            "${account['currency']} · ${account['archived'] == true ? 'Archived' : audience(account)}",
                          ),
                          onChanged: (selected) => rebuild(() {
                            if (selected == true) {
                              ids.add(account['id']);
                            } else {
                              ids.remove(account['id']);
                            }
                          }),
                        ),
                    ],
                  ),
                ),
                gap(),
                FilledButton(
                  onPressed: () => Navigator.pop(sheet, ids),
                  child: Text(_t('Apply selection')),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (current() && selected != null) {
      updateView(
        () => overviewFocus
          ..clear()
          ..addAll(selected),
      );
    }
  }

  DateTimeRange get reportRange {
    if (customReport != null) return customReport!;
    final now = DateTime.now();
    final end = DateTime(period.year, period.month + 1, 0);
    return DateTimeRange(
      start: DateTime(period.year, period.month),
      end: end.isAfter(now) ? now : end,
    );
  }

  Future<void> chooseDates() async {
    final current = scopeGuard();
    final dates = await showDateRangePicker(
      context: context,
      firstDate: DateTime(1900),
      lastDate: DateTime.now(),
      initialDateRange: reportRange,
      helpText: 'Report dates',
    );
    if (current() && dates != null) updateView(() => customReport = dates);
  }

  List<Widget> reports() {
    final range = reportRange;
    final from = day(range.start), to = day(range.end);
    final focus = {if (reportAccount != '') reportAccount};
    final list = history.where((r) {
      final String date = r['date'];
      return date.compareTo(from) >= 0 &&
          date.compareTo(to) <= 0 &&
          (reportAccount == '' ||
              r['accountId'] == reportAccount ||
              (r['kind'] == 'transfer' && r['toId'] == reportAccount));
    }).toList();
    final income = sum(list, 'income'),
        expenses = sum(list, 'expense'),
        adjusted = adjustments(list);
    final transfers = list.where((r) => r['kind'] == 'transfer').toList();
    final netTransfer = transferCash(transfers, focus);
    final partial = list.any((r) => baseValue(r) == null);
    final recurring = list
        .where(
          (r) =>
              r['recurringOrigin'] == true ||
              record(r['sourceId'])?['kind'] == 'recurring',
        )
        .toList();
    final categories = <String, _Amount>{}, merchants = <String, _Amount>{};
    final labels = <String, String>{};
    void add(Map<String, _Amount> map, String label, _Amount value) {
      final key = label.trim().toLowerCase();
      labels.putIfAbsent(key, () => label);
      map[key] = (map[key] ?? _Amount.zero) + value;
    }

    for (final r in list.where(_spending)) {
      if (baseValue(r) == null) continue;
      add(categories, r['category'] ?? 'Other', spending(r));
      add(
        merchants,
        (r['shop'] ?? '').trim() != '' ? r['shop'] : r['name'],
        spending(r),
      );
    }
    final summary = <String, String>{
      'Income': money(income, currency),
      'Expenses': money(expenses, currency),
      'Saved': money(income - expenses, currency),
      if (income.positive)
        'Savings rate':
            '${((income - expenses) * _amount(100) / income).decimal(1)}%',
      if (list.any((r) => _flowKind(r) == 'refund'))
        'Refunds in expenses': money(sum(list, 'refund'), currency),
      if (list.any((r) => _flowKind(r) == 'fee'))
        'Fees in expenses': money(sum(list, 'fee'), currency),
      if (list.any((r) => _flowKind(r) == 'adjustment'))
        'Adjustments': money(adjusted, currency),
      if (transfers.isNotEmpty)
        'Transfer volume': money(total(transfers), currency),
      if (transfers.isNotEmpty && focus.isNotEmpty)
        'Net transfers': money(netTransfer, currency),
      'Net cash movement': money(
        income - expenses + adjusted + netTransfer,
        currency,
      ),
    };
    Map<String, String> breakdown(Map<String, _Amount> map) => {
      for (final item in map.entries)
        labels[item.key]!: money(item.value, currency),
    };
    final scheduled = <String, String>{
      'Recurring income': money(sum(recurring, 'income'), currency),
      'Recurring expenses': money(sum(recurring, 'expense'), currency),
    };
    final sections = <String, Map<String, String>>{
      'Cash flow': summary,
      'By category': breakdown(categories),
      'By merchant': breakdown(merchants),
      'Recurring activity': scheduled,
    };
    final account = accountOptions[reportAccount] ?? 'All accounts';
    return [
      section('', [
        if (customReport == null)
          Row(
            children: [
              IconButton(
                tooltip: 'Previous month',
                icon: const Icon(Icons.chevron_left),
                onPressed: period.year <= 1900 && period.month == 1
                    ? null
                    : () => updateView(
                        () => period = DateTime(period.year, period.month - 1),
                      ),
              ),
              Expanded(
                child: Text(
                  DateFormat.yMMMM().format(period),
                  style: heading,
                  textAlign: TextAlign.center,
                ),
              ),
              IconButton(
                tooltip: 'Next month',
                icon: const Icon(Icons.chevron_right),
                onPressed: month(period) == month(DateTime.now())
                    ? null
                    : () => updateView(
                        () => period = DateTime(period.year, period.month + 1),
                      ),
              ),
            ],
          )
        else ...[
          Text('${humanDay(from)} – ${humanDay(to)}', style: heading),
          TextButton(
            onPressed: () => updateView(() => customReport = null),
            child: Text(_t('Monthly view')),
          ),
        ],
        Row(
          children: [
            Expanded(
              child: DropdownButton<String>(
                isExpanded: true,
                value: reportAccount,
                items: [
                  for (final a in accountOptions.entries)
                    DropdownMenuItem(
                      value: a.key,
                      child: Text(a.value, overflow: TextOverflow.ellipsis),
                    ),
                ],
                onChanged: (value) =>
                    updateView(() => reportAccount = value ?? ''),
              ),
            ),
            IconButton(
              tooltip: _t('Custom dates'),
              icon: const Icon(Icons.date_range),
              onPressed: chooseDates,
            ),
          ],
        ),
        Text(
          data['historicalValues'] == null
              ? 'Current exchange rates'
              : 'Transaction-date exchange rates',
          style: muted,
        ),
        if (partial)
          Text('Unpriced entries excluded.', style: TextStyle(color: amber)),
        for (final stat in summary.entries)
          pair(
            stat.key,
            stat.value,
            color: stat.key == 'Income'
                ? mint
                : stat.key == 'Expenses'
                ? amber
                : fg,
          ),
      ]),
      section(_t('By category'), [
        if (categories.isEmpty) empty('No priced expenses in this period.'),
        for (final entry in categories.entries) ...[
          pair(
            labels[entry.key]!,
            money(entry.value, currency),
            color: entry.value.negative ? mint : fg,
          ),
          LinearProgressIndicator(value: entry.value.progress(expenses)),
          gap(8),
        ],
      ]),
      section(_t('By merchant'), [
        if (merchants.isEmpty) empty('No merchant spending in this period.'),
        for (final item in merchants.entries)
          pair(labels[item.key]!, money(item.value, currency)),
      ]),
      section(_t('Recurring activity'), [
        for (final item in scheduled.entries) pair(item.key, item.value),
        Text(
          '${recurring.length} scheduled entries in this period.',
          style: muted,
        ),
      ]),
      actionButton(
        customReport == null ? 'Export month' : 'Export dates',
        Icons.download,
        exportCsv,
      ),
      gap(),
      _Performance(
        key: ValueKey((scope, reportAccount, from, to, financeRevision)),
        home: this,
        from: from,
        to: to,
        account: reportAccount,
        current: scopeGuard(),
        lines: [
          [shared ? 'Household' : 'My view', account],
          ['Dates', '$from — $to'],
          [
            'Exchange rates',
            data['historicalValues'] == null ? 'Current' : 'Transaction date',
          ],
          if (partial) ['Partial cash flow', 'Unpriced entries excluded'],
          for (final part in sections.entries) ...[
            [part.key],
            for (final item in part.value.entries) [item.key, item.value],
          ],
        ],
      ),
    ];
  }
}

class _Performance extends StatefulWidget {
  const _Performance({
    super.key,
    required this.home,
    required this.from,
    required this.to,
    required this.account,
    required this.current,
    required this.lines,
  });
  final _DashboardState home;
  final String from, to, account;
  final bool Function() current;
  final List<List<String>> lines;
  @override
  State<_Performance> createState() => _PerformanceState();
}

class _PerformanceState extends _FinancePage<_Performance> {
  _DashboardState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted && widget.current() && !home.masked && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _finance('performance', {
    'from': widget.from,
    'to': widget.to,
    'scope': home.scope,
    if (widget.account != '') 'accountId': widget.account,
  });

  List<List<String>> comparison() {
    final String code = result['currency'];
    final Json? start = result['opening'], end = result['closing'];
    final lines = <List<String>>[
      ['Portfolio comparison'],
      if (result['historyStart'] != null)
        ['History starts', humanDay(result['historyStart'])],
      if (result['partial'] == true || start == null || end == null)
        ['Incomplete history', 'Only known balances and prices included'],
    ];
    for (final (label, item) in [('Opening', start), ('Closing', end)]) {
      if (item == null) {
        lines.add([label, 'Unavailable']);
        continue;
      }
      lines.add([
        '$label · ${humanDay(item['day'])}',
        money(item['netWorth'], code),
      ]);
      for (final id in (item['excluded'] as List? ?? [])) {
        lines.add([
          'Excluded',
          home.record(id)?['name'] ?? 'Unavailable holding',
        ]);
      }
    }
    if (start?['netWorth'] != null && end?['netWorth'] != null) {
      lines.add([
        'Change',
        money(_amount(end!['netWorth']) - _amount(start!['netWorth']), code),
      ]);
    }
    final allocations = <String>{}, accounts = <String>{};
    for (final point in [start, end]) {
      allocations.addAll(
        (point?['allocation'] as Json? ?? {}).keys.cast<String>(),
      );
      accounts.addAll((point?['balances'] as Json? ?? {}).keys.cast<String>());
    }
    String values(String group, String key, String unit) {
      String value(Json? item) =>
          item?[group]?[key] == null ? '—' : money(item![group][key], unit);
      return '${value(start)} → ${value(end)}';
    }

    if (allocations.isNotEmpty) lines.add(['Allocation · opening to closing']);
    for (final kind in allocations) {
      lines.add([
        kinds[kind]?.$1 ?? titleCase(kind),
        values('allocation', kind, code),
      ]);
    }
    if (accounts.isNotEmpty) {
      lines.add(['Account balances · opening to closing']);
    }
    for (final id in accounts) {
      final account = home.record(id);
      if (account == null) continue;
      lines.add([account['name'], values('balances', id, account['currency'])]);
    }
    lines.add(['Funded positions']);
    final holdings = rows(result['performance']);
    if (holdings.isEmpty) lines.add(['No funded positions', '']);
    for (final asset in holdings) {
      lines.add([asset['name']]);
      if (asset['partial'] == true) {
        lines.add(['Partial result', 'Incomplete history']);
      }
      for (final field in const {
        'opening': 'Opening',
        'closing': 'Closing',
        'contributions': 'Net purchases',
        'distributions': 'Distributions',
        'priceChange': 'Price change',
        'fxChange': 'Exchange rate effect',
        'result': 'Result',
      }.entries) {
        if (asset[field.key] != null) {
          lines.add([field.value, money(asset[field.key], code)]);
        }
      }
    }
    return lines;
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final available =
        result['from'] == widget.from &&
        result['to'] == widget.to &&
        result['currency'] is String;
    final lines = available ? comparison() : <List<String>>[];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        progress,
        if (available) ...[
          Text(
            'Corrected history includes later price corrections and backdated entries. Performance covers funded stocks, metals and certificates only.',
            style: muted,
          ),
          gap(),
          for (final line in lines)
            if (line.length == 1)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(line.first, style: heading),
              )
            else
              pair(line.first, line.last),
        ] else if (!fetching && error == null)
          Text('Portfolio comparison is unavailable.', style: muted),
        gap(),
        OutlinedButton.icon(
          onPressed: fetching
              ? null
              : () => home.run(() async {
                  if (!sessionActive) return;
                  await device.invokeMethod<bool>('report', {
                    'name': 'Finance-${widget.from}-${widget.to}.pdf',
                    'lines': [
                      ...widget.lines,
                      if (available)
                        ...lines
                      else
                        ['Portfolio comparison', 'Unavailable'],
                    ],
                  });
                }),
          icon: const Icon(Icons.picture_as_pdf_outlined),
          label: Text(_t('Save report PDF')),
        ),
      ],
    );
  }
}
