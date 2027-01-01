part of 'main.dart';

String _finance(String resource, [Map<String, String> parameters = const {}]) =>
    Uri(
      path: 'v1/finance/$resource',
      queryParameters: parameters.isEmpty ? null : parameters,
    ).toString();

// A cursor belongs to a single filter and member. Never merge an earlier
// response into a changed query, or keep data from an expired session.
abstract class _FinancePage<T extends StatefulWidget> extends _SessionPage<T> {}

abstract class _SessionPage<T extends StatefulWidget> extends State<T> {
  LedgerApi get api;
  Future<void> logout();
  String endpoint(String cursor);
  Json result = {};
  int _generation = 0;
  late final (String, String) _session;
  late final int _accessRevision;
  bool get sessionActive =>
      mounted &&
      _accessRevision == api.accessRevision &&
      _session == (api.origin, api.token);
  bool fetching = false;
  bool offlineFailure = false;
  String? error;
  List<String> cursors = [''];
  String? get next => result['nextCursor'];
  bool get hasNext => next != null && next!.isNotEmpty;
  bool get hasPrevious => cursors.length > 1;

  @override
  void initState() {
    super.initState();
    _session = (api.origin, api.token);
    _accessRevision = api.accessRevision;
    unawaited(load());
  }

  Future<void> fail(Object e) async {
    if (!sessionActive) return;
    if (api.locked(e)) return;
    if (e is ApiFailure && e.code == 401) {
      await logout();
    } else if (mounted) {
      notice(context, reason(e));
    }
  }

  Future<void> load({List<String> pages = const ['']}) async {
    if (!sessionActive) return;
    final generation = ++_generation;
    setState(() {
      fetching = true;
      offlineFailure = false;
      cursors = pages;
      result = {};
      error = null;
    });
    try {
      final data = await api.request(endpoint(pages.last));
      if (sessionActive && generation == _generation) {
        setState(() => result = data);
      }
    } catch (e) {
      if (!sessionActive || generation != _generation) return;
      if (api.locked(e)) return;
      if (e is ApiFailure && e.code == 401) {
        await logout();
      } else {
        setState(() {
          offlineFailure = e is ApiFailure && e.network;
          error = reason(e);
        });
      }
    } finally {
      if (sessionActive && generation == _generation) {
        setState(() => fetching = false);
      }
    }
  }

  Widget get progress => fetching
      ? const LinearProgressIndicator()
      : error != null
      ? section(_t('Unable to load'), [
          Text(error!, style: muted),
          TextButton(
            onPressed: () => load(pages: cursors),
            child: Text(_t('Retry')),
          ),
        ])
      : const SizedBox.shrink();

  Widget paging({bool history = false}) => Wrap(
    alignment: WrapAlignment.spaceBetween,
    crossAxisAlignment: WrapCrossAlignment.center,
    children: [
      if (hasPrevious)
        TextButton(
          onPressed: fetching
              ? null
              : () => load(pages: cursors.sublist(0, cursors.length - 1)),
          child: Text(history ? 'Newer' : 'Previous'),
        ),
      if (hasPrevious || hasNext) Text('Page ${cursors.length}', style: muted),
      if (hasNext)
        TextButton(
          onPressed: () => load(pages: [...cursors, next!]),
          child: Text(history ? 'Older' : 'Next'),
        ),
    ],
  );
}

class _Markets extends StatefulWidget {
  const _Markets({
    required this.home,
    required this.baseCurrency,
    required this.owner,
    required this.shared,
    required this.api,
    required this.onLogout,
    required this.query,
    required this.venue,
    required this.revision,
  });
  final bool owner, shared;
  final _DashboardState home;
  final String baseCurrency;
  final LedgerApi api;
  final Future<void> Function() onLogout;
  final String query, venue;
  final int revision;
  @override
  State<_Markets> createState() => _MarketsState();
}

class _MarketsState extends _FinancePage<_Markets> {
  @override
  LedgerApi get api => widget.api;
  @override
  Future<void> logout() => widget.onLogout();
  late final search = TextEditingController(text: widget.query);
  late String venue = widget.venue, query = widget.query;
  final changing = <String>{};
  Timer? timer;

  @override
  String endpoint(String cursor) =>
      _finance(venue == 'Watchlist' ? 'watchlists' : 'instruments', {
        if (widget.shared) 'scope': 'household',
        if (venue != '' && venue != 'Watchlist') 'venue': venue,
        if (query.isNotEmpty && venue != 'Watchlist') 'q': query,
        if (cursor.isNotEmpty) 'cursor': cursor,
      });

  @override
  void didUpdateWidget(_Markets oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.revision != widget.revision) unawaited(load());
  }

  @override
  void dispose() {
    timer?.cancel();
    search.dispose();
    super.dispose();
  }

  void filter(String filter) {
    timer?.cancel();
    venue = filter;
    if (venue == 'Watchlist') search.clear();
    query = search.text.trim();
    unawaited(load());
  }

  Future<void> toggle(Json item) async {
    final String id = item['id'];
    if (!changing.add(id)) return;
    setState(() {});
    try {
      await _setWatch(api, item);
      if (mounted) await load(pages: venue == 'Watchlist' ? [''] : cursors);
    } catch (e) {
      await fail(e);
    } finally {
      if (mounted) setState(() => changing.remove(id));
    }
  }

  Future<void> open(Json item) async {
    FocusScope.of(context).unfocus();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _Instrument(market: widget, item: item),
      ),
    );
    if (mounted) await load(pages: cursors);
  }

  @override
  Widget build(BuildContext context) {
    final items = rows(result['items']);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: search,
          autocorrect: false,
          enableSuggestions: false,
          textInputAction: TextInputAction.search,
          onSubmitted: (_) => filter(venue == 'Watchlist' ? '' : venue),
          onChanged: (_) {
            timer?.cancel();
            timer = Timer(
              const Duration(milliseconds: 300),
              () => filter(venue == 'Watchlist' ? '' : venue),
            );
          },
          decoration: InputDecoration(
            prefixIcon: const Icon(Icons.search),
            hintText: 'Ticker, company or metal',
            suffixIcon: IconButton(
              tooltip: 'Clear search',
              onPressed: () {
                search.clear();
                filter('');
              },
              icon: const Icon(Icons.close),
            ),
          ),
        ),
        gap(8),
        Wrap(
          spacing: 6,
          children: [
            for (final v in [
              '',
              if (!widget.shared) 'Watchlist',
              'EGX',
              'US',
              'METALS',
              'FX',
            ])
              ChoiceChip(
                label: Text(
                  v == ''
                      ? 'All'
                      : v == 'METALS'
                      ? 'Metals'
                      : v,
                ),
                selected: venue == v,
                showCheckmark: false,
                onSelected: (_) => filter(v),
              ),
          ],
        ),
        gap(10),
        progress,
        if (!fetching && error == null)
          section(venue == 'Watchlist' ? 'My watchlist' : 'Instruments', [
            if (items.isEmpty)
              empty(
                venue == 'Watchlist'
                    ? 'Star an instrument to follow its price here.'
                    : 'No results. Try a different symbol or venue.',
              ),
            for (final item in items) ...[
              Row(
                children: [
                  Expanded(
                    child: InkWell(
                      onTap: changing.contains(item['id'])
                          ? null
                          : () => open(item),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 10),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              "${item['ticker']} · ${item['venue']}",
                              style: labelStyle,
                            ),
                            Text(item['name'], style: muted),
                            gap(5),
                            Text(
                              _quoteValue(item),
                              style: labelStyle.copyWith(color: mint),
                            ),
                            Text(_quoteStatus(item), style: muted),
                          ],
                        ),
                      ),
                    ),
                  ),
                  if (!widget.shared)
                    _watchButton(
                      item,
                      changing.contains(item['id']) ? null : () => toggle(item),
                    ),
                ],
              ),
              if (item != items.last) const Divider(),
            ],
            paging(),
          ]),
        if (venue == 'Watchlist' && !widget.shared && !widget.home.masked)
          _MarketAlerts(
            key: ValueKey(_generation),
            home: widget.home,
            current: widget.home.scopeGuard(),
          ),
      ],
    );
  }
}

String _quoteValue(Json i) => i['price'] == null
    ? 'No quote'
    : "${i['currency']} ${i['price']} / ${i['unit']}";
bool _sessionOnly(Json item) {
  final source = item['source']?.toString() ?? '';
  return source.startsWith('Import · ') ||
      source == 'StocksScores · Daily snapshot';
}

String _quoteStatus(Json i) => [
  titleCase(i['status'] ?? 'unavailable'),
  if (i['sessionState'] != null)
    i['sessionState'] == 'unconfirmed'
        ? 'Session unconfirmed'
        : titleCase(i['sessionState']),
  if (i['sessionOpen'] != null && i['sessionClose'] != null)
    "${i['sessionOpen']}–${i['sessionClose']} ${i['zone'] ?? ''}",
  if (i['changePct'] != null) "${i['changePct']}%",
  if (_sessionOnly(i))
    i['sessionDate'] ?? 'Daily'
  else if (i['asOf'] != null)
    i['asOf'],
  if (i['source'] != null) i['source'],
].join(' · ');

Future<void> _setWatch(LedgerApi api, Json i) async {
  final watch = i['watched'] != true;
  await api.request(
    _finance("watchlists/${i['id']}"),
    method: watch ? 'PUT' : 'DELETE',
  );
}

Widget _watchButton(Json item, VoidCallback? onPressed) => IconButton(
  tooltip: item['watched'] == true
      ? 'Remove from watchlist'
      : 'Add to watchlist',
  onPressed: onPressed,
  icon: Icon(
    item['watched'] == true ? Icons.star : Icons.star_border,
    color: amber,
  ),
);

// Clamp to month-end (March 31 minus one month becomes February 28 or 29).
String? marketStart(String preset, DateTime today) {
  final end = DateTime.utc(today.year, today.month, today.day);
  if (preset == 'All') return null;
  if (preset == 'YTD') return day(DateTime.utc(end.year));
  if (preset == '1D') return day(end);
  if (preset == '1W') return day(end.subtract(const Duration(days: 6)));
  final months = const {'1M': 1, '3M': 3, '6M': 6, '1Y': 12, '5Y': 60}[preset]!;
  final month = end.month - months;
  final last = DateTime.utc(end.year, month + 1, 0).day;
  return day(DateTime.utc(end.year, month, math.min(end.day, last)));
}

class _Instrument extends StatefulWidget {
  const _Instrument({required this.market, required this.item});
  final _Markets market;
  final Json item;
  @override
  State<_Instrument> createState() => _InstrumentState();
}

class _InstrumentState extends _FinancePage<_Instrument> {
  @override
  LedgerApi get api => widget.market.api;
  @override
  Future<void> logout() => widget.market.onLogout();
  late Json item = widget.item;
  String interval = 'day', basis = 'raw', range = '1M';
  String? start = marketStart('1M', DateTime.now()), end = day();
  bool candles = false, changing = false, importing = false, descending = true;
  bool converted = false;
  String sort = 'date';
  String get displayCurrency =>
      converted ? widget.market.baseCurrency : item['currency'];
  String get instrument => "instruments/${item['id']}";
  Future<void> downloads() async {
    final home = widget.market.home;
    final current = home.scopeGuard();
    if (!sessionActive || !current()) return;
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _PriceJobs(home: home, item: item, current: current),
      ),
    );
    if (sessionActive && current()) await load();
  }

  Future<void> alert() async {
    final home = widget.market.home;
    if (widget.market.shared || !sessionActive || home.masked || home.shared) {
      return;
    }
    final current = home.scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => Scaffold(
          appBar: AppBar(title: Text(_t('Price alert'))),
          body: SafeArea(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(16),
              child: _MarketAlerts(
                home: home,
                current: current,
                listing: item['id'],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Future<void> identity() async {
    final home = widget.market.home;
    final current = home.scopeGuard();
    if (!sessionActive || !current()) return;
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _SecurityPage(home: home, item: item, current: current),
      ),
    );
    if (sessionActive && current()) await load();
  }

  @override
  String endpoint(String cursor) => _finance('$instrument/history', {
    if (widget.market.shared) 'scope': 'household',
    'from': ?start,
    'to': ?end,
    'interval': interval,
    'basis': basis,
    if (converted) 'currency': displayCurrency,
    if (cursor.isNotEmpty) 'cursor': cursor,
  });

  @override
  Future<void> load({List<String> pages = const ['']}) async {
    await super.load(pages: pages);
    if (mounted &&
        converted &&
        result.isNotEmpty &&
        (result['currency'] != displayCurrency ||
            result['nativeCurrency'] != item['currency'])) {
      setState(() {
        result = {};
        error =
            'Historical conversion is unavailable. Choose the native currency.';
      });
      return;
    }
    if (mounted && result['instrument'] is Json) {
      setState(() => item = result['instrument']);
    }
  }

  Future<void> toggle() async {
    setState(() => changing = true);
    try {
      await _setWatch(api, item);
      if (mounted) {
        setState(() => item = {...item, 'watched': item['watched'] != true});
      }
    } catch (e) {
      await fail(e);
    } finally {
      if (mounted) setState(() => changing = false);
    }
  }

  Future<void> chooseRange(String preset) async {
    if (preset == 'Custom') {
      final dates = await showDateRangePicker(
        context: context,
        firstDate: DateTime(1900),
        lastDate: DateTime.now(),
        initialDateRange: start != null && end != null
            ? DateTimeRange(
                start: DateTime.parse(start!),
                end: DateTime.parse(end!),
              )
            : null,
        helpText: 'Inclusive session dates',
      );
      if (dates == null || !mounted) return;
      start = day(dates.start);
      end = day(dates.end);
    } else {
      start = marketStart(preset, DateTime.now());
      end = preset == 'All' ? null : day();
    }
    range = preset;
    await load();
  }

  Future<void> export(List<Json> points) async {
    try {
      final filename = item['id'].toString().replaceAll(
        RegExp('[^a-zA-Z0-9.-]'),
        '_',
      );
      final saved = await device.invokeMethod<bool>('save', {
        'bytes': utf8.encode(
          marketCsv(
            {
              ...item,
              'currency': displayCurrency,
              'nativeCurrency': item['currency'],
            },
            points,
            basis,
            interval,
          ),
        ),
        'name':
            '$filename-$displayCurrency-$interval-$basis-${cursors.length}.csv',
        'type': 'text/csv',
      });
      if (mounted && saved == true) notice(context, 'History saved.');
    } catch (e) {
      await fail(e);
    }
  }

  Future<void> importHistory() async {
    if (importing) return;
    setState(() => importing = true);
    final selectedBasis = basis;
    try {
      final file = await pickFile(csv: true);
      if (file == null || !mounted) return;
      if (file.bytes.length > 1024 * 1024) {
        throw const ApiFailure('Select a CSV up to 1 MB.');
      }
      final csv = utf8.decode(file.bytes);
      final data = <String, dynamic>{};
      final form = GlobalKey<FormState>();
      final review = await showDialog<bool>(
        context: context,
        builder: (c) => AlertDialog(
          title: const Text('Import daily prices'),
          content: SingleChildScrollView(
            child: Form(
              key: form,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text("${item['venue']} · ${item['ticker']} · $selectedBasis"),
                  gap(),
                  Text(file.name, style: muted),
                  gap(),
                  Text(
                    'Import only data you may retain. Include the source of the observations.',
                    style: muted,
                  ),
                  gap(),
                  input(data, 'source', 'Source'),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c, false),
              child: Text(_t('Cancel')),
            ),
            FilledButton(
              onPressed: () {
                if (form.currentState!.validate()) Navigator.pop(c, true);
              },
              child: const Text('Preview'),
            ),
          ],
        ),
      );
      if (review != true || !mounted) return;
      final body = {
        'csv': csv,
        'source': data['source'],
        'basis': selectedBasis,
      };
      final stats = await api.post(_finance('$instrument/import'), {
        ...body,
        'preview': true,
      });
      if (!mounted ||
          !await confirm(
            context,
            'Import ${stats['rows']} rows?',
            "${item['ticker']} · $selectedBasis\n${stats['corrections']} corrections · ${stats['unchanged']} unchanged",
            proceed: 'Import',
          )) {
        return;
      }
      if (!mounted) return;
      await api.post(_finance('$instrument/import'), {
        ...body,
        'preview': false,
      }, key: requestKey());
      if (mounted) {
        notice(context, 'Import complete.');
        interval = 'day';
        basis = selectedBasis;
        await chooseRange('All');
      }
    } catch (e) {
      await fail(e);
    } finally {
      if (mounted) setState(() => importing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final points = rows(result['items']);
    final missing = (result['missingFxDates'] as List? ?? []).cast<String>();
    final hasBars = !converted && points.any(_isBar);
    final showCandles = candles && hasBars;
    final display = [...points]
      ..sort((a, b) {
        if (a[sort] == null && b[sort] != null) return 1;
        if (a[sort] != null && b[sort] == null) return -1;
        final int order;
        if (sort == 'date') {
          order = a['date'].toString().compareTo(b['date'].toString());
        } else {
          final delta = _amount(a[sort]) - _amount(b[sort]);
          order = delta.negative
              ? -1
              : delta.positive
              ? 1
              : 0;
        }
        if (order == 0) {
          return a['date'].toString().compareTo(b['date'].toString());
        }
        return descending ? -order : order;
      });
    return Scaffold(
      appBar: AppBar(
        title: Text("${item['ticker']} · ${item['venue']}"),
        actions: [
          if (!widget.market.shared && !widget.market.home.masked)
            IconButton(
              tooltip: _t('Price alert'),
              icon: const Icon(Icons.notifications_none),
              onPressed: alert,
            ),
          if (!widget.market.shared)
            _watchButton(item, changing || fetching ? null : toggle),
        ],
      ),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 820),
            child: RefreshIndicator(
              onRefresh: () => load(),
              child: ListView(
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsets.all(16),
                children: [
                  Text(item['name'], style: heading),
                  gap(6),
                  Text(
                    'Latest · ${_quoteValue(item)}',
                    style: heading.copyWith(color: mint),
                  ),
                  if (item['sellPrice'] != null)
                    Text(
                      "Dealer sells at ${item['currency']} ${item['sellPrice']} / ${item['unit']}",
                      style: muted,
                    ),
                  Text(_quoteStatus(item), style: muted),
                  if (item['venue'] == 'EGX' || item['venue'] == 'US')
                    TextButton.icon(
                      icon: const Icon(Icons.link),
                      label: Text(_t('Security identity')),
                      onPressed: identity,
                    ),
                  gap(),
                  section('', [
                    Wrap(
                      spacing: 6,
                      children: [
                        for (final preset in [
                          '1D',
                          '1W',
                          '1M',
                          '3M',
                          '6M',
                          'YTD',
                          '1Y',
                          '5Y',
                          'All',
                          'Custom',
                        ])
                          ChoiceChip(
                            showCheckmark: false,
                            label: Text(preset),
                            selected: range == preset,
                            onSelected: (_) => chooseRange(preset),
                          ),
                      ],
                    ),
                    if (start != null)
                      Text('$start – $end · ${item['zone']}', style: muted),
                    gap(8),
                    if (item['currency'] != widget.market.baseCurrency)
                      Wrap(
                        spacing: 8,
                        children: [
                          for (final choice in [false, true])
                            ChoiceChip(
                              showCheckmark: false,
                              label: Text(
                                choice
                                    ? "${widget.market.baseCurrency} · Historical FX"
                                    : "${item['currency']} · Native",
                              ),
                              selected: choice == converted,
                              onSelected: (_) {
                                if (choice == converted) return;
                                converted = choice;
                                load();
                              },
                            ),
                        ],
                      ),
                    Wrap(
                      spacing: 12,
                      children: [
                        DropdownButton<String>(
                          value: interval,
                          items: [
                            for (final i in ['day', 'week', 'month'])
                              DropdownMenuItem(
                                value: i,
                                child: Text(titleCase(i)),
                              ),
                          ],
                          onChanged: (v) {
                            if (v != null && v != interval) {
                              interval = v;
                              load();
                            }
                          },
                        ),
                        DropdownButton<String>(
                          value: basis,
                          items: [
                            for (final i in ['raw', 'adjusted'])
                              DropdownMenuItem(
                                value: i,
                                child: Text(titleCase(i)),
                              ),
                          ],
                          onChanged: (v) {
                            if (v != null && v != basis) {
                              basis = v;
                              load();
                            }
                          },
                        ),
                      ],
                    ),
                    progress,
                    if (!fetching && error == null) ...[
                      if (item['archiveAllowed'] == false)
                        Text(
                          'Live quotes are cached temporarily. History grows through authorized imports and historical downloads.',
                          style: muted,
                        ),
                      if (item['venue'] == 'FX' || item['kind'] == 'fx')
                        Text(
                          'Historical exchange rates use Frankfurter’s blended rates.',
                          style: muted,
                        ),
                      if (result['earliest'] != null)
                        Text(
                          "Retained · ${result['earliest']} – ${result['latest']}",
                          style: muted,
                        ),
                      if (converted) ...[
                        Text(
                          "Converted closes · $displayCurrency per ${item['unit']}. The latest quote stays in ${item['currency']}.",
                          style: muted,
                        ),
                        if (missing.isNotEmpty)
                          Material(
                            type: MaterialType.transparency,
                            child: ExpansionTile(
                              tilePadding: EdgeInsets.zero,
                              title: Text(
                                "Missing FX · ${missing.length} ${missing.length == 1 ? 'date' : 'dates'} excluded",
                                style: muted.copyWith(color: amber),
                              ),
                              children: [
                                Text(missing.join(' · '), style: muted),
                              ],
                            ),
                          ),
                      ],
                      if (points.isEmpty) ...[
                        empty(
                          missing.isNotEmpty
                              ? 'No converted prices on this page.'
                              : 'No observations in this range or basis.',
                        ),
                        paging(history: true),
                      ] else ...[
                        Wrap(
                          spacing: 8,
                          children: [
                            ChoiceChip(
                              label: const Text('Line'),
                              selected: !showCandles,
                              showCheckmark: false,
                              onSelected: (_) =>
                                  setState(() => candles = false),
                            ),
                            ChoiceChip(
                              label: const Text('Candles'),
                              selected: showCandles,
                              showCheckmark: false,
                              onSelected: hasBars
                                  ? (_) => setState(() => candles = true)
                                  : null,
                            ),
                          ],
                        ),
                        if (converted)
                          Text(
                            'Candles need intraday currency data. Choose native prices to inspect available bars.',
                            style: muted,
                          )
                        else if (!hasBars)
                          Text(
                            'Candles need open, high, low and close. Only prices are available.',
                            style: muted,
                          ),
                        if (hasBars && points.any((p) => !_isBar(p)))
                          Text(
                            'Gaps in candle coverage. Switch to Line for all prices.',
                            style: muted,
                          ),
                        gap(),
                        _MarketChart(
                          key: ValueKey(_generation),
                          currency: displayCurrency,
                          nativeCurrency: item['currency'],
                          points: points,
                          candles: showCandles,
                          interval: interval,
                        ),
                        if (hasNext || hasPrevious)
                          Text(
                            'Chart and export cover the displayed page.',
                            style: muted,
                          ),
                        paging(history: true),
                        TextButton.icon(
                          onPressed: () => export(display),
                          icon: const Icon(Icons.download),
                          label: Text(
                            hasNext || hasPrevious
                                ? 'Export page CSV'
                                : 'Export CSV',
                          ),
                        ),
                      ],
                    ],
                  ]),
                  OutlinedButton.icon(
                    onPressed: downloads,
                    icon: const Icon(Icons.cloud_download_outlined),
                    label: Text(_t('Historical downloads')),
                  ),
                  if (widget.market.owner)
                    section('Import history', [
                      Text(
                        "Use native ${item['currency']} prices.",
                        style: muted,
                      ),
                      Text(
                        'CSV headers\ndate,close\nor date,open,high,low,close,volume',
                        style: muted,
                      ),
                      gap(8),
                      OutlinedButton.icon(
                        onPressed: importing ? null : importHistory,
                        icon: const Icon(Icons.upload_file),
                        label: Text('Import $basis CSV'),
                      ),
                    ]),
                  if (points.isNotEmpty) ...[
                    Wrap(
                      spacing: 12,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(_t('History'), style: heading),
                        DropdownButton<String>(
                          value: sort,
                          items: [
                            for (final field in ['date', 'close', 'volume'])
                              DropdownMenuItem(
                                value: field,
                                child: Text(titleCase(field)),
                              ),
                          ],
                          onChanged: (v) {
                            if (v != null) setState(() => sort = v);
                          },
                        ),
                        TextButton.icon(
                          onPressed: () =>
                              setState(() => descending = !descending),
                          icon: Icon(descending ? Icons.south : Icons.north),
                          label: Text(
                            sort == 'date'
                                ? descending
                                      ? 'Newest'
                                      : 'Oldest'
                                : descending
                                ? 'Highest'
                                : 'Lowest',
                          ),
                        ),
                      ],
                    ),
                    Text(
                      "${points.length} · $displayCurrency / ${item['unit']} · $basis",
                      style: muted,
                    ),
                    _HistoryRows(
                      key: ValueKey((_generation, sort, descending)),
                      points: display,
                      currency: displayCurrency,
                      nativeCurrency: item['currency'],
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
}

class _HistoryRows extends StatefulWidget {
  const _HistoryRows({
    super.key,
    required this.points,
    required this.currency,
    required this.nativeCurrency,
  });
  final List<Json> points;
  final String currency, nativeCurrency;
  @override
  State<_HistoryRows> createState() => _HistoryRowsState();
}

class _HistoryRowsState extends State<_HistoryRows> {
  int limit = 20;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      for (final p in widget.points.take(limit))
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          title: Text(p['date'], style: labelStyle),
          subtitle: Text(
            "Close · ${widget.currency} ${p['close']}",
            style: muted,
          ),
          children: [
            if (p['nativeClose'] != null)
              pair(
                'Native close',
                "${widget.nativeCurrency} ${p['nativeClose']}",
              ),
            if (p['fxRate'] != null)
              pair(
                '${widget.currency} / ${widget.nativeCurrency}',
                p['fxRate'].toString(),
              ),
            if (p['fxDate'] != null) pair('FX date', p['fxDate']),
            if (p['fxSource'] != null) pair('FX source', p['fxSource']),
            if (p['fxVersion'] != null)
              pair('FX version', p['fxVersion'].toString()),
            for (final f in [
              'at',
              'open',
              'high',
              'low',
              'volume',
              'sellPrice',
              'source',
              'revision',
            ])
              if (p[f] != null && !(f == 'at' && _sessionOnly(p)))
                pair(
                  f == 'sellPrice' ? 'Dealer sells' : titleCase(f),
                  p[f].toString(),
                ),
            if (p['partial'] == true) Text('Partial bar', style: muted),
          ],
        ),
      if (widget.points.length > limit)
        TextButton(
          onPressed: () => setState(() => limit += 20),
          child: const Text('Show more'),
        ),
    ],
  );
}

String marketCsv(
  Json instrument,
  List<Json> points,
  String basis,
  String interval,
) {
  String cell(dynamic value) {
    final raw = value?.toString() ?? '';
    final safe = RegExp(r'^[\s\u0000-\u001f]*[=+@\-]|^[\t\r\n]').hasMatch(raw)
        ? "'$raw"
        : raw;
    return '"${safe.replaceAll('"', '""')}"';
  }

  const fields = [
    'date',
    'at',
    'open',
    'high',
    'low',
    'close',
    'volume',
    'sellPrice',
    'source',
    'revision',
    'partial',
    'nativeClose',
    'fxRate',
    'fxDate',
    'fxSource',
    'fxVersion',
  ];
  const identity = [
    'id',
    'ticker',
    'venue',
    'currency',
    'nativeCurrency',
    'unit',
    'zone',
  ];
  return [
    [...identity, 'basis', 'interval', ...fields].join(','),
    for (final p in points)
      [
        for (final i in identity) instrument[i],
        basis,
        interval,
        for (final f in fields) f == 'at' && _sessionOnly(p) ? null : p[f],
      ].map(cell).join(','),
    '',
  ].join('\r\n');
}
