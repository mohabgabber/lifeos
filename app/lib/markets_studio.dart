part of 'main.dart';

class _Scenarios extends StatefulWidget {
  const _Scenarios(this.api, this.base, this.unit);
  final LedgerApi api;
  final double base;
  final String unit;
  @override
  State<_Scenarios> createState() => _ScenarioState();
}

class _ScenarioState extends State<_Scenarios> {
  List<Json> fields = [];
  final values = <String, String>{};
  Json? result;
  bool busy = false;
  String error = '';
  @override
  void initState() {
    super.initState();
    unawaited(compare());
  }

  Future<void> compare() async {
    if (busy) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final r = await widget.api.post(
        _finance('scenarios'),
        fields.isEmpty ? {} : {'start': widget.base, 'values': values},
      );
      if (!mounted) return;
      setState(() {
        if (fields.isEmpty) {
          fields = rows(r['fields']);
        } else {
          result = r;
        }
      });
    } catch (e) {
      if (mounted) setState(() => error = reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final groups = fields.map((f) => f['group'] as String).toSet();
    final fmt = NumberFormat('#,##0.##', 'en');
    String pretty(dynamic s) =>
        num.tryParse('$s') == null ? '$s' : fmt.format(num.parse('$s'));
    Widget row(String title, String a, String b) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: Row(
        children: [
          Expanded(flex: 4, child: Text(title)),
          Expanded(flex: 3, child: Text(pretty(a), textAlign: TextAlign.right)),
          Expanded(
            flex: 3,
            child: Text(
              pretty(b),
              textAlign: TextAlign.right,
              style: TextStyle(color: mint),
            ),
          ),
        ],
      ),
    );
    final r = result;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Financial scenarios', style: headline),
        gap(10),
        Text(
          'Compare two paths from ${pretty(widget.base)} ${widget.unit}. This does not change your accounts.',
          style: muted,
        ),
        for (final (i, g) in groups.indexed)
          ExpansionTile(
            title: Text(g),
            initiallyExpanded: i < 2,
            maintainState: true,
            childrenPadding: const EdgeInsets.symmetric(vertical: 12),
            children: [
              Wrap(
                spacing: 12,
                runSpacing: 12,
                children: [
                  for (final f in fields.where((v) => v['group'] == g))
                    SizedBox(
                      width: 260,
                      child: TextFormField(
                        enabled: !busy,
                        initialValue: f['preset'] ?? '',
                        keyboardType: const TextInputType.numberWithOptions(
                          decimal: true,
                          signed: true,
                        ),
                        decoration: InputDecoration(
                          labelText: f['title'],
                          hintText: '0',
                        ),
                        onChanged: (v) => setState(() {
                          values[f['key']] = v;
                          result = null;
                        }),
                      ),
                    ),
                ],
              ),
            ],
          ),
        if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
        FilledButton(
          onPressed: busy ? null : compare,
          child: Text(
            busy
                ? 'Loading…'
                : fields.isEmpty
                ? 'Retry'
                : 'Compare with baseline',
          ),
        ),
        if (r != null) ...[
          gap(16),
          Text("After ${r['years']} years · ${widget.unit}", style: heading),
          row('Metric', 'Baseline', 'Scenario'),
          for (final item in rows(r['rows']))
            row(item['label'], item['baseline'], item['scenario']),
          ExpansionTile(
            title: const Text('Annual net worth'),
            children: [
              for (final (i, v) in (r['scenario'] as List).indexed)
                row('Year $i', pretty(r['baseline'][i]), pretty(v)),
            ],
          ),
        ],
        gap(12),
        Text(
          'Enter cash, investments and debt already included in net worth. Spending rises with inflation. Cash earns no interest. Returns apply to opening assets only. Currency effects include investment gains. Targets show the first month reached. Independence uses cash and investments less debt against years of spending. Prices stay unavailable until entered. Other blank inputs mean zero unless specified.',
          style: muted,
        ),
        gap(24),
      ],
    );
  }
}

class _Replay extends StatefulWidget {
  const _Replay(this.data);
  final Json data;
  @override
  State<_Replay> createState() => _ReplayState();
}

class _ReplayState extends State<_Replay> {
  int start = 0, at = 0;
  double fraction = 100;
  bool ended = false;
  double cash = 10000, capital = 10000, shares = 0;
  final log = <String>[], note = TextEditingController();
  @override
  void dispose() {
    note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = widget.data, all = rows(s['items']), pt = all[at];
    double close(Json p) => double.parse(p['close'].toString());
    final price = close(pt), equity = cash + price * shares;
    final pts = all.sublist(math.max(0, at - 89), at + 1);
    void trade(bool buy) => setState(() {
      final units = (buy ? cash / price : -shares) * fraction / 100;
      shares = !buy && fraction == 100 ? 0 : math.max(0.0, shares + units);
      cash = buy && fraction == 100 ? 0 : math.max(0.0, cash - units * price);
      log.insert(
        0,
        "${pt['date']} · ${buy ? 'Buy' : 'Sell'} ${units.abs().toStringAsFixed(4)} @ $price · ${note.text}",
      );
      note.clear();
    });
    final interval = s['spec']['interval'];
    void advance(String p) {
      if (p == 'candle') {
        setState(() => at++);
        return;
      }
      final d = DateTime.parse("${pt['date']}T00:00:00Z");
      final limit =
          (p == 'week'
                  ? d.add(const Duration(days: 7))
                  : DateTime.utc(
                      d.year,
                      d.month + 1,
                      math.min(d.day, DateTime.utc(d.year, d.month + 2, 0).day),
                    ))
              .toIso8601String()
              .substring(0, 10);
      final i = all.indexWhere(
        (v) => v['date'].toString().compareTo(limit) >= 0,
        at + 1,
      );
      setState(() => at = i < 0 ? all.length - 1 : i);
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text("${s['instrument']['ticker']} · Replay", style: headline),
        if (!ended && at == start && log.isEmpty) ...[
          TextFormField(
            initialValue: '10000',
            decoration: const InputDecoration(labelText: 'Starting capital'),
            keyboardType: TextInputType.number,
            onChanged: (s) => setState(() {
              final v = double.tryParse(s);
              capital = cash = v != null && v.isFinite && v > 0 && v <= 1e12
                  ? v
                  : 0;
            }),
          ),
          Text('Start on ${pt["date"]}'),
          if (all.length > 2)
            Slider(
              value: start.toDouble(),
              max: (all.length - 2).toDouble(),
              onChanged: (x) => setState(() => start = at = x.round()),
            ),
        ],
        Text("${pt['date']} · $price ${s['currency']}", style: heading),
        _MarketChart(
          key: ValueKey(at),
          points: pts,
          candles: pts.every(_isBar),
          interval: s['spec']['interval'],
          currency: s['currency'],
          nativeCurrency: s['nativeCurrency'],
        ),
        Text(
          'Value ${equity.toStringAsFixed(2)} · Cash ${cash.toStringAsFixed(2)} · Units ${shares.toStringAsFixed(4)}',
        ),
        if (!ended && at < all.length - 1) ...[
          Text("Trade size · ${fraction.round()}% of cash or units"),
          Slider(
            value: fraction,
            min: 1,
            max: 100,
            divisions: 99,
            onChanged: (n) => setState(() => fraction = n),
          ),
          TextField(
            controller: note,
            decoration: const InputDecoration(
              labelText: 'Why make this trade?',
            ),
          ),
          Wrap(
            spacing: 6,
            children: [
              TextButton(
                onPressed: cash > 0 && price > 0 ? () => trade(true) : null,
                child: const Text('Buy with cash'),
              ),
              TextButton(
                onPressed: shares > 0 ? () => trade(false) : null,
                child: const Text('Sell holdings'),
              ),
              for (final p in [
                'candle',
                if (interval == 'day') 'week',
                if (interval != 'month') 'month',
              ])
                FilledButton(
                  onPressed: capital > 0 ? () => advance(p) : null,
                  child: Text(
                    "Next ${p == 'candle' && interval == 'day' ? 'day' : p}",
                  ),
                ),
              TextButton(
                onPressed: capital > 0
                    ? () => setState(() => ended = true)
                    : null,
                child: const Text('Finish and compare'),
              ),
            ],
          ),
        ] else
          Text(
            'Return ${(100 * (equity / capital - 1)).toStringAsFixed(2)}% · Buy and hold ${(100 * (price / close(all[start]) - 1)).toStringAsFixed(2)}%',
          ),
        Text(
          'Simulated closing prices exclude fees and distributions. History can include later corrections or adjustments. Missing sessions are skipped. Jumps land on the first available close on or after the target.',
          style: muted,
        ),
        for (final text in log) Text(text),
      ],
    );
  }
}

class _DecisionBook extends StatefulWidget {
  const _DecisionBook(this.room, this.instrument, {super.key});
  final ModuleSession room;
  final String instrument;
  @override
  State<_DecisionBook> createState() => _DecisionBookState();
}

class _DecisionBookState extends State<_DecisionBook> {
  Json? log;
  bool busy = false;
  String direction = 'Up', error = '';
  double confidence = 60;
  final extra = {
    for (final key in [
      'approach',
      'expected',
      'assumptions',
      'invalidation',
      'research',
      'benchmark',
    ])
      key: TextEditingController(),
  };
  final thesis = TextEditingController(),
      risks = TextEditingController(),
      horizon = TextEditingController(text: '3 months');
  @override
  void initState() {
    super.initState();
    unawaited(update());
  }

  @override
  void dispose() {
    for (final c in [thesis, risks, horizon, ...extra.values]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> resolve(int index, bool hit) async {
    String actual = '', comparison = '', review = '';
    final accepted = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(hit ? 'Correct' : 'Missed'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text(
                'Enter the actual return to determine direction automatically, or leave blank for your manual result.',
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Observed return %',
                ),
                onChanged: (v) => actual = v.trim(),
                keyboardType: const TextInputType.numberWithOptions(
                  signed: true,
                  decimal: true,
                ),
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Benchmark return %',
                ),
                onChanged: (v) => comparison = v.trim(),
                keyboardType: const TextInputType.numberWithOptions(
                  signed: true,
                  decimal: true,
                ),
              ),
              TextField(
                decoration: const InputDecoration(
                  labelText: 'Outcome vs expectations',
                ),
                maxLength: 650,
                onChanged: (v) => review = v,
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Resolve'),
          ),
        ],
      ),
    );
    if (!mounted || accepted != true) return;
    if ([
      actual,
      comparison,
    ].any((s) => s != '' && double.tryParse(s)?.isFinite != true)) {
      setState(() => error = 'Use numeric returns.');
      return;
    }
    await update('resolve', {
      'correct': hit,
      'review': review,
      if (actual != '') 'actual': double.parse(actual),
      if (comparison != '') 'comparison': double.parse(comparison),
    }, index);
  }

  Future<void> update([String action = '', Json? entry, int index = 0]) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final response = await widget.room.call('decisions', {
        'instrument': widget.instrument,
        'action': action,
        'version': log?['version'] ?? 0,
        'index': index,
        'entry': ?entry,
      });
      if (mounted) {
        setState(() {
          log = response;
          if (action == 'record') {
            thesis.clear();
            risks.clear();
            for (final c in extra.values) {
              c.clear();
            }
          }
        });
      }
    } catch (e) {
      if (mounted) setState(() => error = reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final items = rows(log?['items'] ?? []),
        resolved = items.where((e) => e['correct'] != null);
    return ExpansionTile(
      title: const Text('Decision journal'),
      leading: const Icon(Icons.edit_note),
      children: [
        if (resolved.isNotEmpty)
          Text(
            '${resolved.where((e) => e['correct'] == true).length} of ${resolved.length} correct · Mean confidence ${(resolved.fold<num>(0, (a, b) => a + b["confidence"]) / resolved.length).round()}%',
          ),
        if ((log?['summary'] as List?)?.isNotEmpty == true)
          ExpansionTile(
            title: const Text('Calibration and methods'),
            children: [
              for (final line in log!['summary']) ListTile(title: Text(line)),
            ],
          ),
        if (busy) const LinearProgressIndicator(),
        if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
        for (final f in [
          (thesis, 'Investment thesis'),
          (risks, 'Risks'),
          (horizon, 'Time horizon'),
        ])
          TextField(
            controller: f.$1,
            decoration: InputDecoration(labelText: f.$2),
            maxLength: f.$1 == horizon ? 32 : 400,
          ),
        ExpansionTile(
          title: const Text('Method, assumptions and references'),
          children: [
            for (final (k, label) in [
              ('approach', 'Analytical approach'),
              ('expected', 'Expected outcome'),
              ('assumptions', 'Assumptions'),
              ('invalidation', 'What would invalidate this?'),
              ('research', 'Related research or article'),
              ('benchmark', 'Benchmark name'),
            ])
              TextField(
                controller: extra[k],
                decoration: InputDecoration(labelText: label),
                maxLength: k == 'approach' ? 80 : 400,
              ),
          ],
        ),
        SegmentedButton<String>(
          segments: const [
            ButtonSegment(value: 'Up', label: Text('Up')),
            ButtonSegment(value: 'Down', label: Text('Down')),
          ],
          selected: {direction},
          onSelectionChanged: (v) => setState(() => direction = v.first),
        ),
        Text('Confidence ${confidence.round()}%'),
        Slider(
          value: confidence,
          max: 100,
          onChanged: (v) => setState(() => confidence = v),
        ),
        FilledButton(
          onPressed: busy || log == null
              ? null
              : () => update('record', {
                  'thesis': thesis.text,
                  for (final c in extra.entries) c.key: c.value.text,
                  'risks': risks.text,
                  'horizon': horizon.text,
                  'confidence': confidence.round(),
                  'direction': direction,
                }),
          child: const Text('Record decision'),
        ),
        for (final (i, item) in items.indexed)
          ExpansionTile(
            title: Text(
              "${item['direction']} · ${item['confidence']}% · ${item['horizon']}",
            ),
            subtitle: Text(item['thesis']),
            children: [
              Text(item['risks']),
              Text(item['at']),
              for (final k in extra.keys)
                if (item[k] != null) Text('${titleCase(k)} · ${item[k]}'),
              if (item['actual'] != null) Text("Observed ${item['actual']}%"),
              if (item['comparison'] != null && item['actual'] != null)
                Text(
                  "${(item['actual'] - item['comparison']).toStringAsFixed(2)} pp vs benchmark",
                ),
              if (item['correct'] == null)
                Wrap(
                  children: [
                    for (final c in [true, false])
                      TextButton(
                        onPressed: busy ? null : () => resolve(i, c),
                        child: Text(c ? 'Correct' : 'Missed'),
                      ),
                  ],
                )
              else
                Text(
                  "${item['correct'] ? 'Correct' : 'Missed'} · ${item['review'] ?? ''}",
                ),
            ],
          ),
      ],
    );
  }
}
