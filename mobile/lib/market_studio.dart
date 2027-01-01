part of 'main.dart';

class _FinanceOutlook extends StatefulWidget {
  const _FinanceOutlook(this.api);
  final LedgerApi api;
  @override
  State<_FinanceOutlook> createState() => _FinanceOutlookState();
}

class _FinanceOutlookState extends State<_FinanceOutlook> {
  late final String session = widget.api.token;
  late Future<Json> report = widget.api.request(_finance('outlook'));
  @override
  Widget build(BuildContext context) => FutureBuilder<Json>(
    future: report,
    builder: (ctx, snap) {
      if (session != widget.api.token || session.isEmpty) {
        return const SizedBox.shrink();
      }
      if (snap.hasError) {
        return TextButton(
          onPressed: () =>
              setState(() => report = widget.api.request(_finance('outlook'))),
          child: Text('Retry · ${reason(snap.error!)}'),
        );
      }
      if (!snap.hasData) return const LinearProgressIndicator();
      final groups = rows(snap.data!['panels']);
      return SingleChildScrollView(
        padding: const EdgeInsets.all(16),
        child: LayoutBuilder(
          builder: (ctx, b) => Wrap(
            spacing: 14,
            runSpacing: 14,
            children: [
              for (final g in groups)
                SizedBox(
                  width: b.maxWidth > 980 ? (b.maxWidth - 28) / 3 : b.maxWidth,
                  child: section(g['title'], [
                    Text(g['note'], style: muted),
                    for (final item in rows(g['rows']))
                      ListTile(
                        contentPadding: EdgeInsets.zero,
                        title: Text(item['title']),
                        subtitle: Text(item['text']),
                      ),
                  ]),
                ),
            ],
          ),
        ),
      );
    },
  );
}

class _MarketsBench extends StatefulWidget {
  final int? initialTab;
  const _MarketsBench({
    super.key,
    this.initialTab,
    required this.room,
    required this.list,
    required this.symbol,
    required this.open,
  });
  final ModuleSession room;
  final List<Json> list;
  final String? symbol;
  final ValueChanged<String> open;
  @override
  State<_MarketsBench> createState() => _BenchState();
}

class _BenchState extends State<_MarketsBench> {
  static const modes = [
    'Lists & filters',
    'Charts',
    'Paper trading',
    'Alerts',
    'Calendar',
    'Notebook',
  ];
  int page = 0, request = 0;
  Json data = {};
  String input = '',
      book = '',
      feedback = '',
      error = '',
      cursor = '',
      mark = '',
      unit = '',
      floor = '',
      ceiling = '',
      move = '';
  List<String> comparison = [];
  bool busy = false, expanded = false, drawing = false;
  String get active => input.isNotEmpty
      ? input
      : (widget.symbol ?? widget.list.firstOrNull?['id'] ?? '');
  List<String> get lanes => [
    active,
    ...comparison.where((x) => x != active),
  ].where((x) => x.isNotEmpty).take(4).toList();
  List<Json> get entries => rows(data['entries']);
  Json get lists => data['lists'] ?? {};
  Json get quote => data['quote'] ?? {};
  List<String> get symbols => <String>{
    active,
    for (final l in widget.list) l['id'] as String,
    for (final list in lists.values) ...(list as List).cast<String>(),
    for (final item in entries) item['Symbol'] as String,
  }.where((x) => x.isNotEmpty).toList();
  @override
  void initState() {
    super.initState();
    if (widget.initialTab != null) {
      expanded = true;
      page = widget.initialTab!;
      unawaited(load());
    }
  }

  @override
  void didUpdateWidget(covariant _MarketsBench oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (expanded &&
        (oldWidget.symbol != widget.symbol ||
            (oldWidget.list.isEmpty &&
                widget.list.isNotEmpty &&
                input.isEmpty))) {
      input = '';
      mark = '';
      cursor = '';
      unawaited(load());
    }
  }

  Future<void> load([String action = '', Json values = const {}]) async {
    final id = ++request;
    setState(() {
      busy = true;
      error = '';
      feedback = '';
    });
    try {
      final params = <String, dynamic>{
        'symbol': active,
        'inspect': page == 3,
        'symbols': page == 1 ? lanes : const <String>[],
      };
      var result = await widget.room.call('studio', {
        ...params,
        'action': action,
        'name': action.isEmpty ? book : '',
        'version': data['version'] ?? 0,
        ...values,
      });
      if (!mounted || id != request) return;
      if (action.isNotEmpty && book.isNotEmpty) {
        result = await widget.room.call('studio', {...params, 'name': book});
      }
      if (!mounted || id != request) return;
      setState(() {
        data = result;
        if (!lists.containsKey(book)) book = '';
        if (action.isNotEmpty) {
          feedback = action == 'trade' ? 'Simulated fill recorded' : 'Saved';
          mark = '';
        }
      });
    } catch (e) {
      if (mounted && id == request) setState(() => error = reason(e));
    } finally {
      if (mounted && id == request) setState(() => busy = false);
    }
  }

  Future<void> edit(String action, [Json? item]) async {
    final draft = <String, dynamic>{
      'name':
          item?['Name'] ??
          switch (action) {
            'list' => book,
            'trade' => 'Buy',
            'alert' => 'Above price',
            _ => '',
          },
      'body': item?['Body'] ?? '',
      'date': DateFormat('yyyy-MM-dd').format(DateTime.now()),
      if (item != null) 'id': item['ID'],
      if (action == 'trade') 'price': quote['price'],
    };
    final symbol = active;
    final accepted = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, draw) {
          Widget field(String key, String label, {int lines = 1}) => Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: TextFormField(
              initialValue: draft[key] ?? '',
              maxLines: lines,
              decoration: InputDecoration(labelText: label),
              onChanged: (s) => draft[key] = s.trim(),
            ),
          );
          return AlertDialog(
            title: Text(
              {
                'list': 'Add or remove $symbol',
                'event': 'Economic event',
                'trade': 'Simulate a trade',
                'alert': 'Create an alert',
                'note': 'Research note',
              }[action]!,
            ),
            content: SizedBox(
              width: 410,
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (action == 'trade')
                      Text(
                        [
                          symbol,
                          quote['price'],
                          quote['currency'],
                          quote['sessionDate'],
                        ].join(' · '),
                      ),
                    if (action == 'trade' || action == 'alert')
                      DropdownButtonFormField<String>(
                        initialValue: draft['name'],
                        decoration: InputDecoration(
                          labelText: action == 'trade' ? 'Side' : 'Condition',
                        ),
                        items: [
                          for (final s
                              in action == 'trade'
                                  ? ['Buy', 'Sell']
                                  : [
                                      'Above price',
                                      'Below price',
                                      'Above SMA20',
                                      'Below SMA20',
                                    ])
                            DropdownMenuItem(value: s, child: Text(s)),
                        ],
                        onChanged: (s) => draw(() => draft['name'] = s),
                      )
                    else
                      field(
                        'name',
                        action == 'list' ? 'New or existing list' : 'Title',
                      ),
                    if (action == 'alert' &&
                        draft['name'].toString().contains('price'))
                      field('price', 'Trigger price'),
                    if (action == 'trade') field('quantity', 'Quantity'),
                    if (action == 'event')
                      ListTile(
                        title: Text(draft['date']),
                        leading: const Icon(Icons.calendar_month),
                        onTap: () async {
                          final d = await showDatePicker(
                            context: ctx,
                            firstDate: DateTime(1900),
                            lastDate: DateTime(2300),
                            initialDate: DateTime.now(),
                          );
                          if (d != null && ctx.mounted) {
                            draw(
                              () =>
                                  draft['date'] = DateFormat('yyyy-MM-dd')
                                      .format(d),
                            );
                          }
                        },
                      ),
                    if (['event', 'note'].contains(action))
                      field('body', 'Notes', lines: 5),
                  ],
                ),
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: Text(action == 'trade' ? 'Simulate' : 'Save'),
              ),
            ],
          );
        },
      ),
    );
    if (!mounted || accepted != true || symbol != active) return;
    await load(action, draft);
  }

  Widget symbolMenu({bool extra = false}) {
    final options = symbols.where((s) => !extra || !lanes.contains(s));
    return PopupMenuButton<String>(
      tooltip: extra ? 'Add chart' : 'Choose instrument',
      enabled: options.isNotEmpty,
      itemBuilder: (ctx) => [
        for (final s in options) PopupMenuItem(value: s, child: Text(s)),
      ],
      onSelected: (s) {
        if (extra) {
          comparison = [...lanes.skip(1), s];
        } else {
          input = s;
        }
        mark = '';
        cursor = '';
        unawaited(load());
      },
      child: Chip(
        avatar: Icon(extra ? Icons.add_chart : Icons.arrow_drop_down, size: 17),
        label: Text(
          extra
              ? 'Compare'
              : active.isEmpty
              ? 'Choose symbol'
              : active,
        ),
      ),
    );
  }

  List<Widget> filters() {
    final source = book.isEmpty ? widget.list : rows(data['quotes']);
    final sorted = source
        .where(
          (i) =>
              (floor.isEmpty ||
                  i['price'] != null && number(i['price']) >= number(floor)) &&
              (ceiling.isEmpty ||
                  i['price'] != null &&
                      number(i['price']) <= number(ceiling)) &&
              (move.isEmpty ||
                  i['changePct'] != null &&
                      number(i['changePct']) >= number(move)) &&
              (unit.isEmpty || i['currency'] == unit.toUpperCase()),
        )
        .toList();
    Widget box(String hint, String current, ValueChanged<String> change) =>
        SizedBox(
          width: 135,
          child: TextFormField(
            initialValue: current,
            decoration: InputDecoration(labelText: hint),
            onChanged: (v) => setState(() => change(v.trim())),
          ),
        );
    return [
      Wrap(
        spacing: 7,
        runSpacing: 6,
        children: [
          for (final k in ['', ...lists.keys])
            ChoiceChip(
              label: Text(k.isEmpty ? 'Loaded directory' : k),
              selected: book == k,
              onSelected: (_) {
                book = k;
                unawaited(load());
              },
            ),
          TextButton.icon(
            onPressed: active.isEmpty ? null : () => edit('list'),
            icon: const Icon(Icons.playlist_add),
            label: const Text('Change lists'),
          ),
        ],
      ),
      gap(9),
      Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          box('Currency', unit, (s) => unit = s),
          box('Min price', floor, (s) => floor = s),
          box('Max price', ceiling, (s) => ceiling = s),
          box('Min change %', move, (s) => move = s),
        ],
      ),
      gap(8),
      Text('${sorted.length} of ${source.length} loaded results', style: muted),
      ConstrainedBox(
        constraints: const BoxConstraints(maxHeight: 310),
        child: ListView.builder(
          shrinkWrap: true,
          primary: false,
          itemCount: sorted.length,
          itemBuilder: (ctx, index) {
            final i = sorted[index];
            return ListTile(
              selected: i['id'] == active,
              contentPadding: EdgeInsets.zero,
              title: Text(i['id']),
              subtitle: Text(
                [
                  i['price'] ?? '—',
                  i['currency'],
                  if (i['changePct'] != null) "${i['changePct']}%",
                ].join(' · '),
              ),
              trailing: IconButton(
                icon: const Icon(Icons.arrow_outward),
                tooltip: 'Study',
                onPressed: () => widget.open(i['id']),
              ),
              onTap: () {
                input = i['id'];
                unawaited(load());
              },
            );
          },
        ),
      ),
    ];
  }

  List<Widget> charts() {
    final series = <String, List<Json>>{
      for (final s in lanes) s: rows(data['series']?[s]),
    };
    final dates = {
      for (final values in series.values)
        for (final p in values) p['Date'] as String,
    }.toList()..sort();
    final date = dates.contains(cursor) ? cursor : dates.lastOrNull ?? '';
    final index = math.max(0, dates.indexOf(date));
    void choose(String d) {
      if (!drawing || busy || d.isEmpty) return;
      if (mark.isEmpty) {
        setState(() => mark = d);
        return;
      }
      if (mark != d) unawaited(load('line', {'date': mark, 'end': d}));
    }

    return [
      const Text(
        'Compare raw stored closes by date. Draw by selecting two points on the first chart.',
      ),
      Wrap(
        spacing: 8,
        children: [
          if (lanes.length < 4) symbolMenu(extra: true),
          FilterChip(
            label: Text(mark.isEmpty ? 'Draw trend line' : 'Cancel from $mark'),
            selected: drawing,
            onSelected: (v) => setState(() {
              drawing = v;
              mark = '';
            }),
          ),
        ],
      ),
      LayoutBuilder(
        builder: (ctx, b) {
          final width = b.maxWidth > 670 ? (b.maxWidth - 12) / 2 : b.maxWidth;
          return Wrap(
            spacing: 10,
            runSpacing: 10,
            children: [
              for (final s in lanes)
                Container(
                  width: width,
                  padding: const EdgeInsets.all(14),
                  decoration: BoxDecoration(
                    color: const Color(0xff0d1a2d),
                    borderRadius: BorderRadius.circular(16),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              s,
                              style: const TextStyle(
                                color: Colors.white,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                          if (s != active)
                            IconButton(
                              tooltip: 'Remove panel',
                              onPressed: () {
                                comparison.remove(s);
                                unawaited(load());
                              },
                              icon: const Icon(
                                Icons.close,
                                color: Colors.white,
                              ),
                            ),
                        ],
                      ),
                      if (series[s]!.length < 2)
                        const Text(
                          'No stored series yet. Open Study to review sources.',
                          style: TextStyle(color: Colors.white70),
                        )
                      else ...[
                        Text(
                          "$date · ${series[s]!.where((b) => b['Date'] == date).firstOrNull?['Close'] ?? 'No quote'}",
                          style: const TextStyle(color: Colors.white70),
                        ),
                        LayoutBuilder(
                          builder: (ctx, box) {
                            String nearest(Offset p) {
                              final pos =
                                  ((dates.length - 1) * p.dx / box.maxWidth)
                                      .round();
                              return series[s]!.reduce(
                                (a, b) =>
                                    (dates.indexOf(a['Date']) - pos).abs() <=
                                        (dates.indexOf(b['Date']) - pos).abs()
                                    ? a
                                    : b,
                              )['Date'];
                            }

                            return MouseRegion(
                              onHover: (e) => setState(
                                () => cursor = nearest(e.localPosition),
                              ),
                              child: GestureDetector(
                                onTapUp: (e) {
                                  setState(
                                    () => cursor = nearest(e.localPosition),
                                  );
                                  if (s == active) choose(cursor);
                                },
                                onHorizontalDragUpdate: (e) => setState(
                                  () => cursor = nearest(e.localPosition),
                                ),
                                child: CustomPaint(
                                  size: Size(box.maxWidth, 142),
                                  painter: _StudioLines(
                                    series[s]!,
                                    dates,
                                    index,
                                    entries
                                        .where(
                                          (e) =>
                                              e['Kind'] == 'line' &&
                                              e['Symbol'] == s,
                                        )
                                        .toList(),
                                  ),
                                ),
                              ),
                            );
                          },
                        ),
                      ],
                    ],
                  ),
                ),
            ],
          );
        },
      ),
      if (dates.length > 1)
        Slider(
          value: index.toDouble(),
          max: dates.length - 1.0,
          onChanged: (v) => setState(() => cursor = dates[v.round()]),
        ),
      if (drawing && series[active]?.any((b) => b['Date'] == date) == true)
        TextButton(onPressed: () => choose(date), child: Text('Mark $date')),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final visible = entries
        .where(
          (e) =>
              e['Kind'] ==
                  ['', 'line', 'trade', 'alert', 'event', 'note'][page] &&
              (page != 1 || e['Symbol'] == active),
        )
        .toList()
        .reversed
        .toList();
    if (page == 4) {
      visible.sort(
        (a, b) => a['Date'].toString().compareTo(b['Date'].toString()),
      );
    }
    return Card(
      clipBehavior: Clip.antiAlias,
      child: ExpansionTile(
        initiallyExpanded: expanded,
        title: const Text('Markets Studio'),
        subtitle: const Text('Compare · Paper trading · Alerts'),
        leading: const Icon(Icons.stacked_line_chart),
        childrenPadding: const EdgeInsets.all(16),
        expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
        onExpansionChanged: (v) {
          expanded = v;
          if (v) unawaited(load());
        },
        children: [
          if (busy) const LinearProgressIndicator(),
          if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
          if (feedback.isNotEmpty)
            Text(feedback, style: TextStyle(color: mint)),
          IgnorePointer(
            ignoring: busy,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Wrap(
                  spacing: 9,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    symbolMenu(),
                    IconButton(
                      tooltip: 'Refresh',
                      onPressed: () => load(),
                      icon: const Icon(Icons.refresh),
                    ),
                    if (quote.isNotEmpty)
                      Text(
                        [
                          quote['price'] ?? 'Unpriced',
                          quote['currency'],
                          quote['sessionDate'],
                          quote['status'],
                        ].whereType<String>().join(' · '),
                      ),
                  ],
                ),
                Wrap(
                  spacing: 7,
                  runSpacing: 6,
                  children: [
                    for (final (i, m) in modes.indexed)
                      ChoiceChip(
                        label: Text(m),
                        selected: page == i,
                        onSelected: (_) {
                          page = i;
                          mark = '';
                          unawaited(load());
                        },
                      ),
                  ],
                ),
                gap(12),
                if (data.isNotEmpty) ...[
                  if (page == 0) ...filters(),
                  if (page == 1) ...charts(),
                  if (page == 2) ...[
                    const Text(
                      'Simulation only · 100,000 per currency at the stored price. Prices may be stale. No commissions or real orders.',
                    ),
                    Text(
                      "${data['cash']} ${quote['currency']} available · ${data['units']} units",
                      style: heading,
                    ),
                    Wrap(
                      children: [
                        FilledButton(
                          onPressed: quote['price'] == null
                              ? null
                              : () => edit('trade'),
                          child: const Text('Simulate a trade'),
                        ),
                        TextButton(
                          onPressed: () async {
                            if (await confirm(
                                  context,
                                  'Reset paper trading?',
                                  'Clear all simulated trades in all currencies?',
                                  proceed: 'Reset',
                                ) &&
                                mounted) {
                              await load('reset', {'value': 'RESET'});
                            }
                          },
                          child: const Text('Reset simulation'),
                        ),
                      ],
                    ),
                  ],
                  if (page == 3) ...[
                    const Text(
                      'Checks stored prices every five minutes. One alert per matching observation day. SMA20 uses 20 closes.',
                    ),
                    TextButton.icon(
                      onPressed: () => edit('alert'),
                      icon: const Icon(Icons.notifications_active_outlined),
                      label: const Text('Create alert'),
                    ),
                  ],
                  if (page == 4 || page == 5)
                    TextButton.icon(
                      onPressed: () => edit(page == 4 ? 'event' : 'note'),
                      icon: const Icon(Icons.add),
                      label: Text(
                        page == 4 ? 'Add economic event' : 'New research note',
                      ),
                    ),
                  for (final item in visible)
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text(
                        [
                          item['Symbol'],
                          item['Name'],
                          item['Quantity'],
                          item['Price'],
                          item['Currency'],
                        ].whereType<String>().where((s) => s != '').join(' · '),
                      ),
                      subtitle: Text(
                        [
                          item['Date'],
                          item['End'],
                          item['Source'],
                          data['matches']?[item['ID']],
                          item['Body'],
                        ].whereType<String>().where((s) => s != '').join('\n'),
                      ),
                      onTap: item['Kind'] == 'note' && item['Symbol'] == active
                          ? () => edit('note', item)
                          : null,
                      trailing: item['Kind'] == 'trade'
                          ? null
                          : IconButton(
                              icon: const Icon(Icons.delete_outline),
                              tooltip: 'Remove',
                              onPressed: () async {
                                if (await confirm(
                                      context,
                                      'Remove entry?',
                                      item['Name'],
                                    ) &&
                                    mounted) {
                                  await load('remove', {'id': item['ID']});
                                }
                              },
                            ),
                    ),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _StudioLines extends CustomPainter {
  _StudioLines(this.points, this.dates, this.cursor, this.lines);
  final List<Json> points, lines;
  final List<String> dates;
  final int cursor;
  @override
  void paint(Canvas canvas, Size size) {
    final prices = points.map((e) => number(e['Close'])).toList();
    final low = prices.reduce(math.min), high = prices.reduce(math.max);
    final x = size.width / math.max(1, dates.length - 1);
    final pos = <String, Offset>{};
    for (final (i, p) in points.indexed) {
      pos[p['Date']] = Offset(
        x * dates.indexOf(p['Date']),
        size.height -
            6 -
            (prices[i] - low) *
                (size.height - 12) /
                (high == low ? 1 : high - low),
      );
    }
    final brush = Paint()
      ..color = const Color(0xff87d1ff)
      ..strokeWidth = 2;
    final path = pos.values.toList();
    for (int i = 1; i < path.length; i++) {
      canvas.drawLine(path[i - 1], path[i], brush);
    }
    canvas.drawLine(
      Offset(cursor * x, 0),
      Offset(cursor * x, size.height),
      brush
        ..color = const Color(0xff92ebc7)
        ..strokeWidth = 1,
    );
    for (final line in lines) {
      final a = pos[line['Date']], b = pos[line['End']];
      if (a != null && b != null) {
        canvas.drawLine(
          a,
          b,
          brush
            ..color = const Color(0xffffcf76)
            ..strokeWidth = 2,
        );
      }
    }
  }

  @override
  bool shouldRepaint(_StudioLines old) => true;
}
