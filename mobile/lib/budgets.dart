part of 'main.dart';

const _rollovers = {
  'none': 'Reset each month',
  'surplus': 'Carry unused funds',
  'balance': 'Carry surplus or debt',
};

DateTime _monthDate(String value) => DateTime.parse('$value-01');
String _monthName(String value) => DateFormat.yMMMM().format(_monthDate(value));

Future<String?> _pickMonth(BuildContext context, String selected) {
  var year = _monthDate(selected).year;
  return showDialog<String>(
    context: context,
    builder: (c) => StatefulBuilder(
      builder: (c, update) => AlertDialog(
        title: Row(
          children: [
            IconButton(
              tooltip: 'Previous year',
              onPressed: year <= 1900 ? null : () => update(() => year--),
              icon: const Icon(Icons.chevron_left),
            ),
            Expanded(
              child: Text('$year', style: heading, textAlign: TextAlign.center),
            ),
            IconButton(
              tooltip: 'Next year',
              onPressed: year >= 2200 ? null : () => update(() => year++),
              icon: const Icon(Icons.chevron_right),
            ),
          ],
        ),
        content: SingleChildScrollView(
          child: Wrap(
            alignment: WrapAlignment.center,
            children: [
              for (var i = 1; i <= 12; i++)
                TextButton(
                  onPressed: () => Navigator.pop(c, month(DateTime(year, i))),
                  style: TextButton.styleFrom(
                    backgroundColor: month(DateTime(year, i)) == selected
                        ? edge
                        : null,
                  ),
                  child: Text(DateFormat.MMM().format(DateTime(year, i))),
                ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: Text(_t('Cancel')),
          ),
        ],
      ),
    ),
  );
}

extension _Budgets on _DashboardState {
  String get budgetMonth => data['budgetMonth'] ?? month();

  List<Widget> budgetInputs(
    BuildContext context,
    Json f,
    VoidCallback refresh,
  ) {
    final start = f['startMonth'] as String?;
    final rollover = f['rollover'] != 'none';
    return [
      pick(f, 'rollover', 'Rollover', _rollovers, (policy) {
        if (policy != 'none' && (start ?? '').isEmpty) {
          f['startMonth'] = budgetMonth;
        }
        refresh();
      }),
      if (rollover)
        Text(
          f['rollover'] == 'balance'
              ? 'Overspending reduces the next allowance. Unused funds increase it.'
              : 'Unused funds increase the next allowance. Overspending resets.',
          style: muted,
        ),
      Row(
        children: [
          Expanded(
            child: TextButton.icon(
              onPressed: () async {
                final chosen = await _pickMonth(
                  context,
                  (start ?? '').isEmpty ? budgetMonth : start!,
                );
                if (chosen != null && context.mounted) {
                  f['startMonth'] = chosen;
                  refresh();
                }
              },
              icon: const Icon(Icons.calendar_month),
              label: Text(
                (start ?? '').isEmpty
                    ? 'First month (optional)'
                    : 'Start · ${_monthName(start!)}',
              ),
            ),
          ),
          if (!rollover && (start ?? '').isNotEmpty)
            IconButton(
              tooltip: 'Clear first month',
              onPressed: () {
                f.remove('startMonth');
                refresh();
              },
              icon: const Icon(Icons.close),
            ),
        ],
      ),
      gap(8),
      input(
        f,
        'threshold',
        'Warn at (%)',
        keyboard: TextInputType.number,
        check: (s) {
          final value = int.tryParse(s.trim());
          return value != null && value >= 1 && value <= 100
              ? null
              : 'Use 1 to 100';
        },
      ),
    ];
  }

  Json budgetFor(Json r) {
    final provided = data['budgetProgress']?[r['id']] as Json?;
    if (provided != null) return provided;
    // Existing servers send current expense values only. Never extrapolate a
    // rollover balance from a single month of legacy data.
    if (data['budgetProgress'] != null || (r['rollover'] ?? 'none') != 'none') {
      return {'month': budgetMonth, 'status': 'partial'};
    }
    final items = entriesFor(_monthDate(budgetMonth)).where(
      (entry) =>
          _spending(entry) &&
          (r['owner'] == null || r['owner'] == entry['owner']) &&
          entry['category']?.toLowerCase() == r['category']?.toLowerCase(),
    );
    final spending = sum(items, 'expense');
    final limit = _amount(r['amount']);
    final missing = items.where((e) => baseValue(e) == null).length;
    final remaining = limit - spending;
    final threshold = r['threshold'] ?? 80;
    return {
      'month': budgetMonth,
      'monthlyLimit': limit,
      'carried': '0',
      'spent': spending,
      'available': limit,
      'remaining': remaining,
      'threshold': threshold,
      'missing': missing,
      'status': missing > 0
          ? 'partial'
          : remaining.negative
          ? 'exceeded'
          : (limit * _amount(threshold) - spending * _amount(100)).positive
          ? 'active'
          : 'warning',
    };
  }

  List<Widget> budgetDetails(Json r, Json progress, {bool compact = false}) {
    final remaining = _amount(progress['remaining']);
    final available = _amount(progress['available']);
    final spent = _amount(progress['spent']);
    final missing = progress['missing'] as int? ?? 0;
    final incomplete = missing > 0 || progress['status'] == 'partial';
    final future = progress['status'] == 'upcoming';
    final threshold = progress['threshold'] ?? r['threshold'] ?? 80;
    final color = incomplete
        ? amber
        : switch (progress['status']) {
            'exceeded' => coral,
            'warning' => amber,
            'upcoming' => dim,
            _ => mint,
          };
    return [
      Text(
        "${r['category']} · ${_monthName(progress['month'] ?? budgetMonth)}",
        style: muted,
      ),
      gap(8),
      if (masked)
        Text('••••', style: labelStyle)
      else if (future)
        Text(
          r['startMonth'] != null
              ? "Starts ${_monthName(r['startMonth'])}"
              : 'Upcoming',
          style: muted,
        )
      else ...[
        if (incomplete)
          Text(
            missing == 0
                ? 'Incomplete budget data'
                : 'Incomplete totals and rollover. Missing historical exchange rates for $missing entries.',
            style: TextStyle(color: amber),
          ),
        if (!incomplete) ...[
          if (progress['status'] == 'warning')
            Text(
              'Warning threshold reached · $threshold%',
              style: TextStyle(color: amber),
            ),
          gap(6),
          LinearProgressIndicator(
            value: available.positive
                ? spent.progress(available)
                : remaining.negative
                ? 1
                : 0,
            color: color,
            minHeight: 8,
            borderRadius: BorderRadius.circular(8),
          ),
        ],
        if (!compact) ...[
          pair(
            'Monthly limit',
            money(progress['monthlyLimit'] ?? r['amount'], currency),
          ),
          if ((r['rollover'] ?? 'none') != 'none') ...[
            pair(
              incomplete ? 'Partial rollover' : 'Carried forward',
              money(progress['carried'], currency),
            ),
            pair(
              incomplete ? 'Partial allowance' : 'Available',
              money(progress['available'], currency),
            ),
          ],
          pair(
            incomplete ? 'Known spending' : 'Spent',
            money(progress['spent'], currency),
          ),
        ],
        if (!incomplete)
          pair(
            remaining.negative ? 'Over budget' : 'Remaining',
            money(remaining.abs(), currency),
            color: color,
          ),
      ],
      if (!compact && !masked)
        Text(
          "${_rollovers[r['rollover'] ?? 'none']} · Warn at $threshold%",
          style: muted,
        ),
    ];
  }

  Widget budgetCard(Json r, Json progress) => section(
    r['name'],
    budgetDetails(r, progress),
    right: IconButton(
      tooltip: 'Details',
      icon: const Icon(Icons.chevron_right),
      onPressed: () => details(r, progress: progress),
    ),
  );

  Widget budgetOverview() {
    final active = ofKind('budget')
        .where((r) => budgetFor(r)['status'] != 'upcoming')
        .toList();
    if (active.isEmpty) return const SizedBox.shrink();
    return section(
      _t('Monthly budgets'),
      [
        for (final r in active.take(3))
          InkWell(
            onTap: () => details(r),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(r['name'], style: labelStyle),
                ...budgetDetails(r, budgetFor(r), compact: true),
                gap(8),
              ],
            ),
          ),
      ],
      right: TextButton(
        onPressed: () => navigate('Budgets'),
        child: Text(_t('See all')),
      ),
    );
  }
}

class _BudgetList extends StatefulWidget {
  const _BudgetList({required this.home, required this.revision});
  final _DashboardState home;
  final int revision;
  @override
  State<_BudgetList> createState() => _BudgetListState();
}

class _BudgetListState extends State<_BudgetList> {
  _DashboardState get home => widget.home;
  late String selected = home.budgetMonth;
  int request = 0;
  Json? previous;
  String? error;
  bool loading = false;

  @override
  void didUpdateWidget(_BudgetList oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.revision != widget.revision && selected != home.budgetMonth) {
      unawaited(show(selected));
    }
  }

  Future<void> show(String value) async {
    final current = home.scopeGuard();
    if (!current()) return;
    final generation = ++request;
    setState(() {
      selected = value;
      error = null;
      previous = null;
      loading = value != home.budgetMonth;
    });
    if (!loading) return;
    try {
      final result = await home.api.request(
        _finance('budgets', {'month': value, 'scope': home.scope}),
      );
      if (!mounted || !current() || generation != request) return;
      if (result['month'] != value || result['budgetProgress'] is! Json) {
        throw const ApiFailure('Budget history unavailable.');
      }
      setState(() => previous = result['budgetProgress']);
    } catch (e) {
      if (!mounted || !current() || generation != request) return;
      if (e is ApiFailure && e.code == 401) {
        await home.signOut();
      } else {
        setState(() => error = reason(e));
      }
    } finally {
      if (mounted && generation == request) setState(() => loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final when = _monthDate(selected);
    final budgets = home.ofKind('budget');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        actionButton(
          _t('Add budget'),
          Icons.add,
          () => home.recordEditor('budget'),
        ),
        gap(),
        if (home.data['budgetProgress'] != null) ...[
          Row(
            children: [
              IconButton(
                tooltip: 'Previous month',
                icon: const Icon(Icons.chevron_left),
                onPressed: selected == '1900-01'
                    ? null
                    : () => show(month(DateTime(when.year, when.month - 1))),
              ),
              Expanded(
                child: TextButton(
                  onPressed: () async {
                    final picked = await _pickMonth(context, selected);
                    if (mounted && picked != null) await show(picked);
                  },
                  child: Text(
                    _monthName(selected),
                    style: heading,
                    textAlign: TextAlign.center,
                  ),
                ),
              ),
              IconButton(
                tooltip: 'Next month',
                icon: const Icon(Icons.chevron_right),
                onPressed: selected == '2200-12'
                    ? null
                    : () => show(month(DateTime(when.year, when.month + 1))),
              ),
            ],
          ),
          if (selected != home.budgetMonth)
            TextButton(
              onPressed: () => show(home.budgetMonth),
              child: Text(_t('Current month')),
            ),
          gap(8),
        ],
        if (loading)
          const LinearProgressIndicator()
        else if (error != null)
          section('Budget history unavailable', [
            Text(error!, style: muted),
            TextButton(
              onPressed: () => show(selected),
              child: Text(_t('Retry')),
            ),
          ])
        else if (budgets.isEmpty)
          empty('Add a category limit to track spending.')
        else
          for (final r in budgets)
            home.budgetCard(
              r,
              selected == home.budgetMonth
                  ? home.budgetFor(r)
                  : previous?[r['id']] ??
                        {'month': selected, 'status': 'partial'},
            ),
      ],
    );
  }
}
