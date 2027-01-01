part of 'main.dart';

class _MarketPanel extends StatefulWidget {
  const _MarketPanel(this.room);
  final ModuleSession room;
  @override
  State<_MarketPanel> createState() => _MarketPanelState();
}

class _MarketPanelState extends State<_MarketPanel> {
  final note = TextEditingController(),
      floorInput = TextEditingController(text: '0'),
      capInput = TextEditingController(text: '70');
  String strategy = 'Trend', csv = '', portfolioCurrency = '';
  final assets = <String>[];
  int chartBars = 90;
  Json? sources;
  final slip = TextEditingController(text: '0'),
      stop = TextEditingController(text: '0'),
      delay = TextEditingController(text: '1'),
      from = TextEditingController(),
      to = TextEditingController(),
      symbol = TextEditingController(),
      unit = TextEditingController(text: 'USD');
  Future<void> sourceStatus() async {
    try {
      final result = await room.call('sources', {});
      if (mounted) setState(() => sources = result);
    } catch (_) {
      /* Catalog and saved experiments remain independent. */
    }
  }

  Map<String, String> get exchanges => {
    ...?(sources?['venues'] as Map?)?.cast<String, String>(),
    'XETR': 'Germany',
    'XPAR': 'France',
    'XAMS': 'Netherlands',
    'XMAD': 'Spain',
    'XMIL': 'Italy',
    'XSWX': 'Switzerland',
    'XSTO': 'Sweden',
    'XLON': 'United Kingdom',
    'XTSE': 'Canada',
    'BVMF': 'Brazil',
    'XMEX': 'Mexico',
    'XTKS': 'Japan',
    'XHKG': 'Hong Kong',
    'XSHG': 'Shanghai',
    'XSHE': 'Shenzhen',
    'XTAI': 'Taiwan',
    'XKRX': 'South Korea',
    'XNSE': 'India',
    'XSES': 'Singapore',
    'XASX': 'Australia',
    'XSAU': 'Saudi Arabia',
    'XDFM': 'Dubai',
    'XIST': 'Türkiye',
  };
  static const models = {
    'Bands': 'Buy two deviations below the slow average. Exit at its mean.',
    'RSI': 'Enter below 30 and exit at 70 using simple relative strength.',
    'Dual trend':
        'Price must beat the fast average and both must beat the slow.',
    'Trend': 'Invest when the fast average is above the slow average.',
    'Momentum': 'Invest above both lookback prices.',
    'Breakout': 'Enter above the prior high and exit below the shorter low.',
    'Reversion': 'Invest when the fast average is below the slow average.',
  };
  void clearResearch() {
    slip.text = '0';
    stop.text = '0';
    delay.text = '1';
    from.clear();
    to.clear();
    chartBars = 90;
    assets.clear();
    portfolioCurrency = '';
    note.clear();
    csv = '';
    basis = 'raw';
    period = 'day';
    strategy = 'Trend';
  }

  Future<void> selectData() async {
    final stamp = ticket;
    try {
      final file = await pickFile(csv: true);
      if (file == null || !mounted || stamp != ticket) return;
      if (file.bytes.length > 512 * 1024) {
        throw const ApiFailure('Select a CSV up to 512 KB.');
      }
      final text = utf8.decode(file.bytes);
      if (text.trim().isEmpty) throw const ApiFailure('Select a nonempty CSV.');
      setState(() {
        csv = text;
        period = 'day';
        error = '';
      });
    } catch (e) {
      if (mounted && stamp == ticket) setState(() => error = reason(e));
    }
  }

  Widget researchInputs() => ExpansionTile(
    title: const Text('Dates, data & notes'),
    initiallyExpanded: csv.isNotEmpty || note.text.isNotEmpty,
    children: [
      Wrap(
        spacing: 10,
        runSpacing: 12,
        children: [
          for (final (title, c) in [('From', from), ('Through', to)])
            SizedBox(
              width: 144,
              child: TextField(
                controller: c,
                decoration: InputDecoration(
                  labelText: title,
                  hintText: 'YYYY-MM-DD',
                ),
              ),
            ),
        ],
      ),
      gap(12),
      TextField(
        controller: note,
        minLines: 1,
        maxLines: 4,
        maxLength: 550,
        decoration: const InputDecoration(labelText: 'What are you testing?'),
      ),
      Text(
        'Optional daily CSV · 5,000 rows / 512 KB. Use $basis closes and ISO dates. Only this experiment uses these prices.',
        style: muted,
      ),
      SelectableText("date,${assets.isEmpty ? 'close' : assets.join(',')}"),
      Wrap(
        children: [
          TextButton.icon(
            onPressed: busy ? null : selectData,
            icon: const Icon(Icons.upload_file),
            label: Text(csv.isEmpty ? 'Attach CSV' : 'Replace CSV'),
          ),
          if (csv.isNotEmpty)
            IconButton(
              tooltip: 'Remove CSV',
              onPressed: () => setState(() => csv = ''),
              icon: const Icon(Icons.close),
            ),
        ],
      ),
    ],
  );
  void runPortfolio(bool save) {
    final lo = double.tryParse(floorInput.text),
        hi = double.tryParse(capInput.text),
        cost = double.tryParse(fee.text);
    if (lo == null ||
        hi == null ||
        cost == null ||
        !lo.isFinite ||
        !hi.isFinite ||
        !cost.isFinite ||
        cost < 0 ||
        cost > 1000) {
      setState(() => error = 'Check percentage limits and cost (0–1000 bps).');
      return;
    }
    unawaited(
      fetch('study', {
        'assets': assets.toList(),
        'basis': basis,
        'interval': 'day',
        'floor': lo,
        'cap': hi,
        'cost': cost,
        'save': save,
        'csv': csv,
        'note': note.text,
        'from': from.text.trim(),
        'to': to.text.trim(),
      }, showStudy),
    );
  }

  List<Widget> portfolioControls() => [
    if (study == null) ...[
      Text(
        'Pick 2–8 assets in one currency. The first is the factor for beta.',
        style: muted,
      ),
      Wrap(
        spacing: 8,
        children: [
          for (final l in items)
            FilterChip(
              label: Text("${l['id']} · ${l['currency']}"),
              selected: assets.contains(l['id']),
              onSelected:
                  busy ||
                      csv.isNotEmpty ||
                      (!assets.contains(l['id']) &&
                          (assets.length >= 8 ||
                              assets.isNotEmpty &&
                                  portfolioCurrency != l['currency']))
                  ? null
                  : (chosen) => setState(() {
                      if (chosen) {
                        portfolioCurrency = l['currency'];
                        assets.add(l['id']);
                      } else {
                        assets.remove(l['id']);
                      }
                    }),
            ),
        ],
      ),
    ],
    if (assets.length >= 2) ...[
      gap(12),
      Text(assets.join(' · '), style: muted),
      gap(12),
      Wrap(
        spacing: 10,
        runSpacing: 12,
        children: [
          for (final (title, c) in [
            ('Minimum %', floorInput),
            ('Maximum %', capInput),
            ('Cost (bps)', fee),
          ])
            SizedBox(
              width: 112,
              child: TextField(
                controller: c,
                keyboardType: const TextInputType.numberWithOptions(
                  decimal: true,
                ),
                decoration: InputDecoration(labelText: title),
              ),
            ),
          if (csv.isEmpty)
            select('Prices', basis, [
              'raw',
              'adjusted',
            ], (v) => setState(() => basis = v)),
        ],
      ),
      researchInputs(),
      Wrap(
        spacing: 8,
        children: [
          FilledButton(
            onPressed: busy ? null : () => runPortfolio(false),
            child: const Text('Analyze'),
          ),
          OutlinedButton(
            onPressed: busy ? null : () => runPortfolio(true),
            child: const Text('Run and save'),
          ),
        ],
      ),
    ],
  ];
  List<Widget> portfolioReport(Json s) {
    final Json r = s['result'], p = s['spec'];
    final w = (r['weights'] as List).cast<Json>();
    final matrix = r['correlation'] as List;
    String pct(dynamic x) => x == null ? '—' : '${number(x)}%';
    return [
      TextButton.icon(
        onPressed: backToList,
        icon: const Icon(Icons.arrow_back),
        label: const Text('Back to markets'),
      ),
      Text("Minimum variance · ${s['currency']}", style: headline),
      ExpansionTile(
        title: const Text('Research inputs'),
        children: portfolioControls(),
      ),
      if (s['saved'] != null) const Text('Private snapshot saved.'),
      gap(18),
      Text("Holdout · ${r['start']} – ${r['end']}", style: heading),
      Text(
        "${p['floor']}–${p['cap']}% each · ${p['cost']} bps · ${p['basis']}",
        style: muted,
      ),
      SizedBox(
        height: 116,
        width: double.infinity,
        child: CustomPaint(
          painter: Trend([
            0.0,
            for (final n in r['equity']) (n as num).toDouble() - 100,
          ]),
        ),
      ),
      for (final (title, key) in [
        ('Portfolio', 'strategy'),
        ('Equal weights', 'benchmark'),
        ('Drawdown', 'drawdown'),
        ('Downside deviation', 'downside'),
        ('5th percentile', 'var05'),
        ('Mean of worst 5%', 'tailMean'),
        ('Worst period', 'worst'),
        ('Gross turnover', 'turnover'),
      ])
        ListTile(title: Text(title), trailing: Text(pct(r[key]))),
      Text(
        "${r['observations']} returns · ${r['underwater']} periods below peak at longest · ${r['tailCount']} in tail. Small tails are uncertain.",
        style: muted,
      ),
      gap(16),
      Text(
        "Calibration · ${r['trainStart']} – ${r['trainEnd']}",
        style: heading,
      ),
      Text(
        "Period volatility ${pct(r['modelVol'])} · Beta vs ${assets.first}",
        style: muted,
      ),
      if (r['fees'] != null)
        Text(
          "Holdout contribution before fees · modeled fees ${number(r['fees'])} percentage points",
          style: muted,
        ),
      for (final x in w)
        ListTile(
          title: Text(x['id']),
          trailing: Text(pct(x['weight']), style: heading),
          subtitle: Text(
            "Volatility ${pct(x['vol'])} · Risk share ${pct(x['riskShare'])} · Contribution ${x['contribution'] == null ? '—' : number(x['contribution'])} pp · Beta ${x['beta'] == null ? '—' : number(x['beta'])}",
          ),
        ),
      ExpansionTile(
        title: const Text('Correlation matrix'),
        children: [
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: DataTable(
              columnSpacing: 16,
              columns: [
                const DataColumn(label: Text('ρ')),
                for (final a in assets) DataColumn(label: Text(a)),
              ],
              rows: [
                for (var i = 0; i < assets.length; i++)
                  DataRow(
                    cells: [
                      DataCell(Text(assets[i])),
                      for (final v in matrix[i])
                        DataCell(Text(v == null ? '—' : number(v))),
                    ],
                  ),
              ],
            ),
          ),
        ],
      ),
      Text(
        'Simulated long-only weights. Fit on the first 70% of aligned returns and enter one close later. Both models rebalance at each shared close with costs on purchases and sales. Raw prices omit corporate actions. Close times may differ.',
        style: muted,
      ),
      Text(
        "${r['excluded']} dates lost from the longest series · ${(s['sources'] as List).join(' · ')}",
        style: muted,
      ),
    ];
  }

  ModuleSession get room => widget.room;
  final search = TextEditingController();
  final fast = TextEditingController(text: '10'),
      slow = TextEditingController(text: '30'),
      fee = TextEditingController(text: '10');
  Timer? debounce;
  int page = 0, ticket = 0;
  int? studioTab;
  int studioRev = 0;
  bool busy = false, candles = true;
  String error = '', venue = '', next = '', period = 'day', basis = 'raw';
  List<Json> items = [];
  Json? study;
  @override
  void initState() {
    super.initState();
    unawaited(sourceStatus());
    unawaited(load());
  }

  void showInstrument(Json event) {
    if (mounted &&
        (event['event'] == 'market-signal' ||
            event['event'] == 'market-event')) {
      go(0);
      setState(() {
        studioTab = event['event'] == 'market-event' ? 4 : 3;
        studioRev++;
      });
      return;
    }
    final id = event['instrument'];
    if (!mounted || id is! String || id.startsWith('CSV-')) return;
    debounce?.cancel();
    candles = event['candles'] != false;
    unawaited(
      fetch('study', {
        'id': id,
        'interval': event['interval'] ?? 'day',
        'basis': event['basis'] ?? 'raw',
        'from': event['from'] ?? '',
        'to': event['to'] ?? '',
        'fast': 10,
        'slow': 30,
        'cost': 10,
        'delay': 1,
      }, showStudy),
    );
  }

  @override
  void dispose() {
    ticket++;
    debounce?.cancel();
    for (final c in [
      search,
      fast,
      slow,
      fee,
      note,
      floorInput,
      capInput,
      slip,
      stop,
      delay,
      from,
      to,
      symbol,
      unit,
    ]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> fetch(String op, Json data, void Function(Json) apply) async {
    final stamp = ++ticket;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final response = await room.call(op, data);
      if (mounted && stamp == ticket) setState(() => apply(response));
    } catch (e) {
      if (mounted && stamp == ticket) setState(() => error = reason(e));
    } finally {
      if (mounted && stamp == ticket) setState(() => busy = false);
    }
  }

  Future<void> load([bool more = false]) {
    debounce?.cancel();
    if (!more) {
      items = [];
      next = '';
    }
    return fetch(
      page == 2 ? 'experiments' : 'catalog',
      page == 2
          ? {'cursor': more ? next : ''}
          : {
              'query': search.text,
              'venue': venue,
              'watch': page == 1,
              'cursor': more ? next : '',
            },
      (data) {
        items = [...items, ...(data['items'] as List).cast<Json>()];
        next = data['nextCursor'] ?? '';
      },
    );
  }

  String catalogSort = 'All';
  void go(int i) {
    studioTab = null;
    catalogSort = 'All';
    page = i;
    clearResearch();
    study = null;
    search.clear();
    venue = '';
    unawaited(load());
  }

  void rememberChart(Json data) {
    final Json p = data['spec'];
    final String? id = data['instrument']?['id'];
    if (id == null ||
        id.startsWith('CSV-') ||
        (p['csv'] ?? '') != '' ||
        (p['assets'] as List?)?.isNotEmpty == true) {
      return;
    }
    widget.room.api.rememberActivity('markets', id, {
      for (final k in ['interval', 'basis', 'from', 'to']) k: p[k],
      'candles': candles,
    });
  }

  void showStudy(Json data) {
    rememberChart(data);
    study = data;
    final Json p = data['spec'];
    slip.text = (p['slippage'] ?? 0).toString();
    stop.text = (p['stop'] ?? 0).toString();
    delay.text = (p['delay'] ?? 1).toString();
    from.text = p['from'] ?? '';
    to.text = p['to'] ?? '';
    unit.text = p['privateUnit'] ?? 'USD';
    note.text = p['note'] ?? '';
    csv = p['csv'] ?? '';
    assets
      ..clear()
      ..addAll((p['assets'] as List? ?? []).cast<String>());
    floorInput.text = (p['floor'] ?? 0).toString();
    capInput.text = (p['cap'] ?? 70).toString();
    strategy = p['strategy'] ?? 'Trend';
    fast.text = ((p['fast'] ?? 0) == 0 ? 10 : p['fast']).toString();
    slow.text = ((p['slow'] ?? 0) == 0 ? 30 : p['slow']).toString();
    fee.text = p['cost'].toString();
    period = p['interval'];
    basis = p['basis'];
  }

  void runStudy(String id, [bool save = false]) {
    if (study == null && !id.startsWith('CSV-')) clearResearch();
    final sl = double.tryParse(slip.text),
        st = double.tryParse(stop.text),
        lag = int.tryParse(delay.text);
    if (sl == null ||
        !sl.isFinite ||
        st == null ||
        !st.isFinite ||
        lag == null ||
        lag < 1 ||
        lag > 10) {
      setState(() => error = 'Check slippage, stop and delay (1–10 periods).');
      return;
    }
    final cost = double.tryParse(fee.text);
    if (cost == null || !cost.isFinite || cost < 0 || cost > 1000) {
      setState(() => error = 'Enter a cost from 0 to 1000 basis points.');
      return;
    }
    unawaited(
      fetch('study', {
        'id': id,
        'csv': csv,
        'note': note.text,
        'from': from.text.trim(),
        'to': to.text.trim(),
        'strategy': strategy,
        'slippage': sl,
        'stop': st,
        'delay': lag,
        if (id.startsWith('CSV-'))
          'privateUnit': unit.text.trim().toUpperCase(),
        'interval': period,
        'basis': basis,
        'fast': int.tryParse(fast.text) ?? 0,
        'slow': int.tryParse(slow.text) ?? 0,
        'cost': cost,
        'save': save,
      }, showStudy),
    );
  }

  void watch(Json l) {
    unawaited(
      fetch('watch', {'id': l['id'], 'watch': l['watched'] != true}, (result) {
        l['watched'] = (result['watched'] as List).contains(l['id']);
        if (page == 1 && l['watched'] == false) {
          items.remove(l);
          if (assets.contains(l['id'])) clearResearch();
        }
      }),
    );
  }

  String number(num n) => n.toStringAsFixed(2);
  Widget select(
    String label,
    String value,
    List<String> options,
    ValueChanged<String> change,
  ) => DropdownButton<String>(
    value: value,
    isExpanded: label == 'All',
    underline: const SizedBox.shrink(),
    items: [
      for (final v in options)
        DropdownMenuItem(
          value: v,
          child: Text(
            v.isEmpty ? label : (exchanges[v] ?? v),
            overflow: TextOverflow.ellipsis,
          ),
        ),
    ],
    onChanged: busy
        ? null
        : (v) {
            if (v != null) change(v);
          },
  );
  List<Widget> chart(Json s) {
    if ((s['spec']['assets'] as List?)?.isNotEmpty == true) {
      return portfolioReport(s);
    }
    final all = (s['items'] as List).cast<Json>();
    final pts = chartBars > 0 && all.length > chartBars
        ? all.sublist(all.length - chartBars)
        : all;
    final Json l = s['instrument'], spec = s['spec'];
    final Json? r = s['result'];
    final bars = pts.isNotEmpty && pts.every(_isBar);
    return [
      TextButton.icon(
        onPressed: backToList,
        icon: const Icon(Icons.arrow_back),
        label: const Text('Back to markets'),
      ),
      Text(l['ticker'], style: headline),
      Text(
        [l['name'], l['venue'], l['currency'], _marketStatus(l)].join(' · '),
        style: muted,
      ),
      if (pts.isNotEmpty || l['price'] != null)
        Text(
          "${pts.isNotEmpty ? pts.last['close'] : l['price']} ${l['currency']}",
          style: heading,
        ),
      if (pts.isEmpty)
        const Text('No historical prices available for this series.')
      else ...[
        if (all.length > 1)
          Wrap(
            spacing: 6,
            children: [
              for (final n in [30, 90, 250, 0])
                ChoiceChip(
                  label: Text(n == 0 ? 'All' : '$n bars'),
                  showCheckmark: false,
                  selected: chartBars == n,
                  onSelected: (_) => setState(() => chartBars = n),
                ),
            ],
          ),
        if (bars)
          SwitchListTile(
            value: candles,
            onChanged: (v) {
              setState(() => candles = v);
              rememberChart(s);
            },
            title: const Text('Candlesticks'),
          ),
        _MarketChart(
          key: ValueKey((s, chartBars)),
          points: pts,
          candles: bars && candles,
          interval: spec['interval'],
          currency: s['currency'],
          nativeCurrency: s['nativeCurrency'],
        ),
        Text(
          [
            pts.length,
            'most recent observations',
            pts.last['source'],
            pts.last['date'],
          ].join(' · '),
          style: muted,
        ),
      ],
      if (all.length > 1)
        TextButton.icon(
          onPressed: () => Navigator.of(context).push<void>(
            MaterialPageRoute<void>(
              fullscreenDialog: true,
              builder: (ctx) => Scaffold(
                appBar: AppBar(title: const Text('Historical replay')),
                body: SafeArea(
                  child: SingleChildScrollView(
                    padding: const EdgeInsets.all(18),
                    child: Center(
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 900),
                        child: _Replay(s),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
          icon: const Icon(Icons.history),
          label: const Text('Replay history'),
        ),
      if ((spec['csv'] ?? '') == '' && !l['id'].toString().startsWith('CSV-'))
        _DecisionBook(room, l['id'], key: ValueKey(l['id'])),
      if (pts.length >= 2) _marketStats(pts),
      if ((spec['csv'] ?? '') == '' && !l['id'].toString().startsWith('CSV-'))
        _PortfolioContext(room, l, key: ValueKey("positions-${l['id']}")),
      if (s['historyNotice'] case final String msg) Text(msg, style: muted),
      if (s['viewOnly'] == true)
        Text(
          'Display feed · use your own CSV to save this experiment.',
          style: muted,
        ),
      if (s['feedStatus'] != null)
        Text("History feed · ${s['feedStatus']}", style: muted),
      Wrap(
        spacing: 8,
        children: [
          if (sources?['enabled'] == true &&
              sources?['owner'] == true &&
              sources?['paused'] != true &&
              exchanges.containsKey(l['venue']))
            TextButton(
              onPressed: busy
                  ? null
                  : () => fetch('history-request', {
                      'id': l['id'],
                      'basis': basis,
                    }, (data) => s['feedStatus'] = data['status']),
              child: const Text('Request daily prices'),
            ),
          TextButton.icon(
            onPressed: busy ? null : () => runStudy(l['id']),
            icon: const Icon(Icons.refresh),
            label: const Text('Refresh chart'),
          ),
          if (pts.length < 2)
            TextButton.icon(
              onPressed: busy
                  ? null
                  : () async {
                      final last = csv;
                      await selectData();
                      if (mounted && csv != last && csv.isNotEmpty) {
                        runStudy(l['id']);
                      }
                    },
              icon: const Icon(Icons.file_open),
              label: const Text('Load CSV'),
            ),
          if (l['kind'] == 'stock' && l['venue'] != 'CSV')
            TextButton.icon(
              onPressed: () => links.launchUrl(
                Uri.https('www.tradingview.com', '/chart/', {
                  'symbol': l['venue'] == 'EGX'
                      ? "EGX:${l['ticker']}"
                      : l['ticker'].toString(),
                }),
                mode: links.LaunchMode.externalApplication,
              ),
              icon: const Icon(Icons.open_in_new),
              label: const Text('TradingView'),
            ),
        ],
      ),
      gap(20),
      Text('Quant Lab', style: headline),
      select(
        'Strategy',
        strategy,
        models.keys.toList(),
        (v) => setState(() => strategy = v),
      ),
      Text(models[strategy]!, style: muted),
      gap(14),
      Wrap(
        spacing: 10,
        runSpacing: 10,
        children: [
          for (final (name, c) in [
            ('Fast', fast),
            ('Slow', slow),
            ('Delay', delay),
            ('Slip (bps)', slip),
            ('Stop %', stop),
            ('Cost (bps)', fee),
          ])
            SizedBox(
              width: 108,
              child: TextField(
                controller: c,
                keyboardType: const TextInputType.numberWithOptions(
                  decimal: true,
                ),
                decoration: InputDecoration(labelText: name),
              ),
            ),
          if (csv.isEmpty)
            select('Period', period, [
              'day',
              'week',
              'month',
            ], (v) => setState(() => period = v)),
          if (csv.isEmpty && l['kind'] == 'stock')
            select('Prices', basis, [
              'raw',
              'adjusted',
            ], (v) => setState(() => basis = v)),
        ],
      ),
      researchInputs(),
      Wrap(
        spacing: 10,
        children: [
          FilledButton(
            onPressed: busy ? null : () => runStudy(l['id']),
            child: const Text('Run'),
          ),
          OutlinedButton(
            onPressed: busy || (s['viewOnly'] == true && csv.isEmpty)
                ? null
                : () => runStudy(l['id'], true),
            child: const Text('Run and save'),
          ),
        ],
      ),
      if (s['saved'] != null) const Text('Experiment saved.'),
      if (r == null)
        const Text('Use a shorter slow window or a longer price history.')
      else ...[
        Text(
          "${spec['strategy'] ?? 'Trend'} ${spec['fast']} / ${spec['slow']} · ${spec['cost']} bps · ${r['start']} – ${r['end']}",
          style: muted,
        ),
        for (final (label, k) in [
          ('Strategy', 'strategy'),
          ('Buy and hold', 'benchmark'),
          ('Worst drawdown', 'drawdown'),
        ])
          ListTile(title: Text(label), trailing: Text('${number(r[k])}%')),
        if (s['comparisons'] case final List compare)
          ExpansionTile(
            title: const Text('Compare strategies'),
            children: [
              for (final x in compare)
                ListTile(
                  title: Text(x['name']),
                  trailing: Text("${number(x['return'])}%"),
                  subtitle: Text(
                    "Drawdown ${number(x['drawdown'])}% · ${x['trades']} trades",
                  ),
                ),
            ],
          ),
        if (s['validation'] case final Map v)
          ExpansionTile(
            title: const Text('Walk-forward validation'),
            children: [
              const Text(
                'Each fold picks the leading strategy from earlier data. The next window tests it on unseen prices.',
              ),
              for (final (title, key) in [
                ('Rolling model', 'adaptive'),
                ('Fixed model', 'fixed'),
                ('Buy and hold', 'benchmark'),
                ('Worst drawdown', 'drawdown'),
                ("Slippage ${v['impact']} bps", 'stressed'),
              ])
                ListTile(
                  title: Text(title),
                  trailing: Text("${number(v[key])}%"),
                ),
              for (final f in v['folds'])
                ListTile(
                  title: Text(f['model']),
                  subtitle: Text("${f['from']} – ${f['to']}"),
                  trailing: Text("${number(f['return'])}%"),
                ),
            ],
          ),
        if (r['fills'] case final List fills)
          ExpansionTile(
            title: Text("Recent trades · ${fills.length} total"),
            children: [
              for (final f in fills.reversed.take(15))
                ListTile(
                  title: Text("${f['side']} · ${f['price']}"),
                  subtitle: Text("${f['signal']} → ${f['fill']}"),
                  trailing: Text("${number(f['fee'])}%"),
                ),
            ],
          ),
        if (r['risk'] case final Map risk)
          ExpansionTile(
            initiallyExpanded: true,
            title: Text("Risk · per ${spec['interval']}"),
            children: [
              const Text('Strategy return · starting value 100'),
              SizedBox(
                height: 116,
                width: double.infinity,
                child: CustomPaint(
                  painter: Trend([
                    0.0,
                    for (final n in r['equity']) (n as num).toDouble() - 100,
                  ]),
                ),
              ),
              for (final (label, k) in [
                ('Volatility', 'volatility'),
                ('Time invested', 'timeInMarket'),
                if (risk['var05'] != null) ('5th percentile', 'var05'),
                ('Worst period', 'worst'),
                ('Best period', 'best'),
                ('Average of worst 5%', 'tailMean'),
              ])
                ListTile(
                  title: Text(label),
                  trailing: Text("${(risk[k] as num).toStringAsFixed(2)}%"),
                ),
              if (risk['tailCount'] < 5)
                const Text(
                  'Very few observations in this tail. Use a longer sample to interpret losses.',
                ),
            ],
          ),
        Text(
          "Simulated value of 100 after 20 periods · 1,000 resampled paths",
          style: heading,
        ),
        Text(
          "5th ${number(r['p05'])}    Median ${number(r['median'])}    95th ${number(r['p95'])}",
        ),
        Text(
          'Historical simulation only. Delay counts closes after each signal. Zero disables the trailing stop. Cash earns no interest. Benchmark excludes fees. Raw prices omit dividend and split adjustments. Resampling assumes independent returns.',
          style: muted,
        ),
      ],
    ];
  }

  @override
  Widget build(BuildContext context) {
    const filters = {
      'Explore': Icons.explore_outlined,
      'Watchlist': Icons.star_outline,
      'Experiments': Icons.science_outlined,
    };
    return WorkLabPanel(
      room: room,
      filters: filters,
      onNotice: showInstrument,
      selected: filters.keys.elementAt(page),
      onSelected: (name) => go(filters.keys.toList().indexOf(name)),
      onBack: () {
        if (study == null) return false;
        backToList();
        return true;
      },
      child: marketWindow(
        Center(
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: windowsClient ? 1460 : 1000),
            child: RefreshIndicator(
              onRefresh: () async {
                if (study == null) await load();
              },
              child: ListView(
                key: ValueKey(
                  study == null ? page : study?['instrument']?['id'] ?? -1,
                ),
                padding: const EdgeInsets.fromLTRB(18, 18, 18, 100),
                children: [
                  if (busy) const LinearProgressIndicator(),
                  if (error.isNotEmpty)
                    Text(error, style: TextStyle(color: coral)),
                  if (study == null && page != 2 ||
                      study?['instrument'] != null &&
                          (study?['spec']?['csv'] ?? '') == '')
                    _MarketsBench(
                      key: ValueKey(studioRev),
                      initialTab: study == null ? studioTab : null,
                      room: room,
                      list: page == 2 ? const [] : items,
                      symbol: study?['instrument']?['id'],
                      open: (id) => runStudy(id),
                    ),
                  if (study != null)
                    ...chart(study!)
                  else ...[
                    if (page == 0)
                      Row(
                        children: [
                          Expanded(
                            child: TextField(
                              controller: search,
                              decoration: const InputDecoration(
                                hintText: 'Symbol or company',
                                prefixIcon: Icon(Icons.search),
                              ),
                              onChanged: (_) {
                                debounce?.cancel();
                                ticket++;
                                setState(() {
                                  busy = true;
                                  items = [];
                                  next = '';
                                });
                                debounce = Timer(
                                  const Duration(milliseconds: 270),
                                  () => load(),
                                );
                              },
                            ),
                          ),
                          const SizedBox(width: 10),
                          SizedBox(
                            width: 112,
                            child: select(
                              'All',
                              venue,
                              [
                                '',
                                'EGX',
                                'US',
                                'METALS',
                                'FX',
                                'CRYPTO',
                                ...exchanges.keys,
                              ],
                              (v) {
                                venue = v;
                                unawaited(load());
                              },
                            ),
                          ),
                        ],
                      ),
                    if (page == 0 && sources != null)
                      ExpansionTile(
                        title: const Text('Market data'),
                        subtitle: Text(
                          "${sources!['count']} exchange listings · daily directory",
                        ),
                        children: [
                          Text(
                            sources!['enabled'] == true
                                ? "Twelve Data · ${sources!['paused'] == true
                                      ? 'Paused'
                                      : sources!['backoff'] == true
                                      ? 'Waiting to retry'
                                      : 'Enabled'}"
                                : "Twelve Data not configured. Use Quant Lab to load a private CSV.",
                          ),
                          if (sources!['refreshed'] != null)
                            Text("Last refresh · ${sources!['refreshed']}"),
                          Text(
                            sources!['crypto'] == true
                                ? 'Kraken daily prices enabled'
                                : 'Kraken daily prices off',
                          ),
                          if (sources!['owner'] == true &&
                              sources!['enabled'] == true)
                            SwitchListTile(
                              value: sources!['paused'] != true,
                              title: const Text(
                                'Refresh directory and daily prices',
                              ),
                              onChanged: busy
                                  ? null
                                  : (v) => fetch('sources', {
                                      'pause': !v,
                                    }, (r) => sources = r),
                            ),
                        ],
                      ),
                    if (page == 1 && items.length >= 2)
                      ExpansionTile(
                        title: const Text('Portfolio lab'),
                        subtitle: const Text('Risk & allocation'),
                        children: portfolioControls(),
                      ),
                    if (page == 2) ...[
                      ExpansionTile(
                        title: const Text('Chart a private symbol'),
                        subtitle: const Text('Daily CSV from any exchange'),
                        children: [
                          TextField(
                            controller: symbol,
                            decoration: const InputDecoration(
                              labelText: 'Symbol',
                            ),
                          ),
                          gap(8),
                          TextField(
                            controller: unit,
                            decoration: const InputDecoration(
                              labelText: 'Currency',
                            ),
                          ),
                          researchInputs(),
                          FilledButton(
                            onPressed: busy || csv.isEmpty
                                ? null
                                : () => runStudy(
                                    'CSV-${symbol.text.trim().toUpperCase()}',
                                  ),
                            child: const Text('Open chart'),
                          ),
                        ],
                      ),
                      Text('Saved experiments', style: headline),
                      const Text(
                        'Compare seven strategies in Explore or build a portfolio from Watchlist.',
                      ),
                    ],
                    if (!busy && error.isEmpty && items.isEmpty && page != 2)
                      Text(
                        page == 1
                            ? 'Star an instrument to follow it here.'
                            : 'No matching instruments.',
                      ),
                    if (page != 2 && items.isNotEmpty)
                      _marketPulse(
                        items,
                        catalogSort,
                        (name) => setState(() => catalogSort = name),
                      ),
                    for (final l
                        in (page == 2
                            ? items
                            : _sortedMarket(items, catalogSort)))
                      if (page == 2)
                        ListTile(
                          title: Text(l['spec']['id']),
                          subtitle: Text(
                            "${l['spec']['strategy'] ?? 'Trend'} · ${l['spec']['basis']} · ${number(l['result']['strategy'])}%\n${l['spec']['note'] ?? ''}"
                                .trim(),
                          ),
                          trailing: const Icon(Icons.chevron_right),
                          onTap: () =>
                              fetch('experiment', {'id': l['id']}, showStudy),
                        )
                      else
                        instrument(l),
                    if (next.isNotEmpty)
                      TextButton(
                        onPressed: busy ? null : () => load(true),
                        child: Text(
                          page == 2 ? 'Older experiments' : 'More instruments',
                        ),
                      ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget marketWindow(Widget child) {
    if (!windowsClient) return child;
    return LayoutBuilder(
      builder: (ctx, b) {
        if (b.maxWidth < 1060 ||
            page == 2 ||
            study == null ||
            items.isEmpty ||
            study?['instrument'] == null) {
          return child;
        }
        final listed = _sortedMarket(items, catalogSort);
        return Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SizedBox(
              width: (b.maxWidth * .25).clamp(265.0, 368.0),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(12, 24, 8, 12),
                    child: Text(
                      page == 1 ? 'Watchlist' : 'Instruments',
                      style: heading,
                    ),
                  ),
                  Expanded(
                    child: ListView.builder(
                      primary: false,
                      key: PageStorageKey('market-list/$page/$venue'),
                      itemCount: listed.length,
                      itemBuilder: (ctx, i) {
                        final item = listed[i],
                            active = study?['instrument']?['id'] == item['id'];
                        return Padding(
                          padding: const EdgeInsets.only(bottom: 5, right: 12),
                          child: Material(
                            color: active
                                ? blue.withValues(alpha: .14)
                                : Colors.transparent,
                            clipBehavior: Clip.antiAlias,
                            borderRadius: BorderRadius.circular(13),
                            child: ListTile(
                              title: WorkspaceSource(
                                kind: 'stock',
                                data: item,
                                child: Text(
                                  item['ticker'],
                                  style: const TextStyle(
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                              ),
                              subtitle: Text(
                                item['name'] ?? '',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                              trailing: item['price'] == null
                                  ? null
                                  : Text(
                                      "${item['price']} ${item['currency']}",
                                      style: labelStyle,
                                    ),
                              selected: active,
                              onTap: busy || active
                                  ? null
                                  : () {
                                      clearResearch();
                                      runStudy(item['id']);
                                    },
                            ),
                          ),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
            const VerticalDivider(width: 18),
            Expanded(child: child),
          ],
        );
      },
    );
  }

  Widget instrument(Json l) =>
      WorkspaceSource(kind: 'stock', data: l, child: _symbolRow(l));
  Widget _symbolRow(Json l) {
    return LayoutBuilder(
      builder: (context, b) {
        if (windowsClient && b.maxWidth >= 820) {
          return Material(
            color: Colors.transparent,
            child: InkWell(
              onTap: busy ? null : () => runStudy(l['id']),
              borderRadius: BorderRadius.circular(12),
              child: Padding(
                padding: const EdgeInsets.symmetric(
                  horizontal: 16,
                  vertical: 5,
                ),
                child: Row(
                  children: [
                    Expanded(
                      flex: 2,
                      child: Text(l['ticker'], style: labelStyle),
                    ),
                    Expanded(
                      flex: 5,
                      child: Text(
                        l['name'] ?? '',
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    Expanded(
                      flex: 2,
                      child: Text(l['venue'] ?? '', style: muted),
                    ),
                    Expanded(
                      flex: 3,
                      child: Text(
                        l['price'] == null
                            ? 'No quote'
                            : "${l['price']} ${l['currency']}",
                        textAlign: TextAlign.right,
                      ),
                    ),
                    Expanded(
                      flex: 2,
                      child: Align(
                        alignment: Alignment.centerRight,
                        child: l['changePct'] != null
                            ? _changeChip(l)
                            : Text('—', style: muted),
                      ),
                    ),
                    Expanded(
                      flex: 3,
                      child: Tooltip(
                        message: _marketStatus(l),
                        child: Text(
                          l['sessionDate'] ?? _marketStatus(l),
                          style: muted,
                          textAlign: TextAlign.center,
                        ),
                      ),
                    ),
                    IconButton(
                      tooltip: l['watched'] == true ? 'Unfollow' : 'Follow',
                      onPressed: busy ? null : () => watch(l),
                      icon: Icon(
                        l['watched'] == true ? Icons.star : Icons.star_outline,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          );
        }
        return ListTile(
          key: ValueKey(l['id']),
          contentPadding: const EdgeInsets.symmetric(
            horizontal: 8,
            vertical: 5,
          ),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(18),
          ),
          title: Wrap(
            spacing: 10,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              Text(
                l['ticker'],
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
              if (l['price'] != null) Text("${l['price']} ${l['currency']}"),
              if (l['changePct'] != null) _changeChip(l),
            ],
          ),
          subtitle: Text(
            [
              l['name'],
              exchanges[l['venue']],
              _marketStatus(l),
              l['sessionDate'],
            ].whereType<String>().join(' · '),
          ),
          trailing: IconButton(
            tooltip: l['watched'] == true ? 'Unfollow' : 'Follow',
            onPressed: busy ? null : () => watch(l),
            icon: Icon(l['watched'] == true ? Icons.star : Icons.star_outline),
          ),
          onTap: busy ? null : () => runStudy(l['id']),
        );
      },
    );
  }

  void backToList() {
    ticket++;
    final changed = study?['saved'] != null;
    setState(() {
      busy = false;
      study = null;
      clearResearch();
      error = '';
    });
    if (changed && page == 2 || items.isEmpty) unawaited(load());
  }
}
