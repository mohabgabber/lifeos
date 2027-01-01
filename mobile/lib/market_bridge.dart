part of 'main.dart';

String _marketStatus(Json l) => switch (l['status']) {
  'unavailable' => 'Quote missing',
  'stale' => 'Stale',
  'daily' => 'Daily close',
  'imported' => 'Imported',
  'observed' => 'Observed · may be delayed',
  _ => l['status']?.toString() ?? 'No quote',
};

Widget _marketStats(List<Json> points) {
  final closes = points
      .map((p) => double.parse(p['close'].toString()))
      .toList();
  final change = (100 * (closes.last / closes.first - 1)).toStringAsFixed(2);
  final vols = points
      .map((p) => double.tryParse(p['volume'].toString()))
      .whereType<double>()
      .toList();
  return Wrap(
    spacing: 10,
    runSpacing: 10,
    children: [
      for (final item in [
        ('Period return', '$change%'),
        (
          'Closing range',
          '${closes.reduce(math.min)} – ${closes.reduce(math.max)}',
        ),
        (
          'Volume',
          vols.length == points.length
              ? NumberFormat.compact().format(vols.reduce((a, b) => a + b))
              : 'Incomplete',
        ),
      ])
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
          decoration: BoxDecoration(
            color: mint.withValues(alpha: 0.07),
            borderRadius: BorderRadius.circular(18),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(item.$1, style: muted),
              Text(
                item.$2,
                style: TextStyle(color: mint, fontWeight: FontWeight.bold),
              ),
            ],
          ),
        ),
    ],
  );
}

class _PortfolioContext extends StatefulWidget {
  const _PortfolioContext(this.room, this.instrument, {super.key});
  final ModuleSession room;
  final Json instrument;
  @override
  State<_PortfolioContext> createState() => _PortfolioContextState();
}

class _PortfolioContextState extends State<_PortfolioContext>
    with WidgetsBindingObserver {
  Json? holdings, reading;
  Timer? timer;
  String error = '';
  int ticket = 0;
  bool busy = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) hide();
  }

  @override
  void dispose() {
    ticket++;
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    super.dispose();
  }

  void hide() {
    ticket++;
    timer?.cancel();
    if (mounted) {
      setState(() {
        holdings = reading = null;
        error = '';
        busy = false;
      });
    }
  }

  Future<void> load(String section) async {
    if (busy) return;
    if (section == 'reading' ? reading != null : holdings != null) {
      hide();
      return;
    }
    final stamp = ++ticket;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final data = await widget.room.call('position', {
        'instrument': widget.instrument['id'],
        'section': section,
      });
      if (!mounted || stamp != ticket) return;
      timer?.cancel();
      timer = Timer(const Duration(minutes: 1), hide);
      setState(() {
        if (section == 'reading') {
          reading = data;
        } else {
          holdings = data;
        }
      });
    } catch (e) {
      if (mounted && stamp == ticket) setState(() => error = reason(e));
    } finally {
      if (mounted && stamp == ticket) setState(() => busy = false);
    }
  }

  void finance([Json? row]) {
    final api = widget.room.api;
    api.visitNotice({
      'app': 'finance',
      'instrument': widget.instrument['id'],
      'holding': row?['id'],
    });
    api.launchApp?.call('finance');
  }

  @override
  Widget build(BuildContext context) {
    final portfolio = holdings, related = reading;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 8,
          children: [
            OutlinedButton(
              onPressed: busy ? null : () => load('positions'),
              child: Text(portfolio == null ? 'My holdings' : 'Hide holdings'),
            ),
            OutlinedButton(
              onPressed: busy ? null : () => load('reading'),
              child: Text(related == null ? 'Related reading' : 'Hide reading'),
            ),
            if (['US', 'EGX'].contains(widget.instrument['venue']))
              TextButton.icon(
                icon: const Icon(Icons.add_card_outlined),
                label: const Text('Prepare purchase in Finance'),
                onPressed: () => finance(),
              ),
          ],
        ),
        if (busy) const LinearProgressIndicator(),
        if (error != '') Text(error, style: TextStyle(color: coral)),
        if (portfolio != null) ...[
          Text(
            "Visible equities and metals · ${portfolio['value']} of ${portfolio['total']} ${portfolio['base']}",
            style: heading,
          ),
          Text(
            portfolio['percent'] == null
                ? 'Exposure unavailable'
                : "${portfolio['percent']}% exposure",
          ),
          if (portfolio['gaps'] > 0)
            Text(
              "${portfolio['gaps']} unpriced positions excluded",
              style: muted,
            ),
          if (rows(portfolio['items']).isEmpty)
            const Text('No visible holdings in this instrument.'),
          for (final p in rows(portfolio['items']))
            ExpansionTile(
              title: Text("${p['name']} · ${p['quantity']} units"),
              subtitle: Text(
                "${p['baseValue'] == '' ? 'Unpriced' : p['baseValue']} ${portfolio['base']} · ${p['status']}",
              ),
              children: [
                if (p['average'] != null)
                  Text("Average ${p['average']} ${p['currency']}"),
                if (p['realized'] != null)
                  Text(
                    "Realized ${p['realized']} · Dividends ${p['dividends']} ${p['currency']}",
                  ),
                if (p['trades'] != null && rows(p['trades']).isNotEmpty)
                  _tradeMarkers(rows(p['trades'])),
                if (p['trades'] != null)
                  for (final trade in rows(p['trades']).reversed)
                    ListTile(
                      leading: Icon(
                        trade['side'] == 'buy'
                            ? Icons.arrow_upward
                            : Icons.arrow_downward,
                        color: trade['side'] == 'buy' ? mint : amber,
                      ),
                      title: Text("${trade['date']} · ${trade['side']}"),
                      subtitle: Text(
                        "${trade['quantity']} × ${trade['price']}",
                      ),
                    ),
                TextButton(
                  onPressed: () => finance(p),
                  child: Text(
                    p['tradable'] == true
                        ? 'Review a trade in Finance'
                        : 'View in Finance',
                  ),
                ),
              ],
            ),
        ],
        if (related != null) ...[
          Text('Matching titles from your research.', style: muted),
          if ((related['unavailable'] as List).isNotEmpty)
            Text(
              "Unavailable or locked · ${(related['unavailable'] as List).join(', ')}",
            ),
          if (rows(related['items']).isEmpty) const Text('No title matches.'),
          for (final v in rows(related['items']))
            ListTile(
              title: Text(v['title']),
              subtitle: Text(v['source']),
              trailing: v['url'] == null ? null : const Icon(Icons.open_in_new),
              onTap: v['url'] == null
                  ? null
                  : () async {
                      try {
                        await links.launchUrl(
                          Uri.parse(v['url']),
                          mode: links.LaunchMode.externalApplication,
                        );
                      } catch (_) {
                        if (mounted) {
                          setState(
                            () => error = 'Could not open the original.',
                          );
                        }
                      }
                    },
            ),
        ],
      ],
    );
  }
}

Widget _tradeMarkers(List<Json> trades) {
  final sorted = [...trades]
    ..sort((a, b) => a['date'].toString().compareTo(b['date'].toString()));
  final prices = sorted
      .map((e) => double.parse(e['price'].toString()))
      .toList();
  final lo = prices.reduce(math.min), hi = prices.reduce(math.max);
  return Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text('Execution prices in order · ▲ Buy · ▼ Sell', style: muted),
      SizedBox(
        height: 78,
        child: Row(
          children: [
            for (final (i, t) in sorted.indexed)
              Expanded(
                child: Align(
                  alignment: Alignment(
                    0,
                    hi == lo ? 0.0 : 1 - 2 * (prices[i] - lo) / (hi - lo),
                  ),
                  child: Tooltip(
                    message:
                        "${t['date']} · ${t['side']} ${t['quantity']} × ${t['price']}",
                    child: FittedBox(
                      child: Icon(
                        t['side'] == 'buy'
                            ? Icons.arrow_drop_up
                            : Icons.arrow_drop_down,
                        color: t['side'] == 'buy' ? mint : amber,
                        size: 28,
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    ],
  );
}

Widget _costBasisChart(List<Json> events, String currency) {
  final entries = events
      .where((e) => e['reversedBy'] == null && e['reverses'] == null)
      .toList();
  if (entries.length < 2) return const SizedBox.shrink();
  final values = entries
      .map((e) => double.tryParse(e['costAfter'].toString()) ?? 0.0)
      .toList();
  final maxCost = math.max(1.0, values.reduce(math.max));
  return Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text('Remaining cost by transaction · $currency', style: muted),
      gap(),
      SizedBox(
        height: 58,
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            for (final (i, p) in entries.indexed)
              Expanded(
                child: Tooltip(
                  message: "${p['date']} · ${p['costAfter']} $currency",
                  child: Container(
                    margin: const EdgeInsets.symmetric(horizontal: 1),
                    height: 2 + 56 * values[i] / maxCost,
                    decoration: BoxDecoration(
                      color: mint.withValues(alpha: .65),
                      borderRadius: BorderRadius.circular(6),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
      gap(),
    ],
  );
}

const _draftKeys = {
  'kind',
  'accountId',
  'toId',
  'name',
  'currency',
  'date',
  'category',
  'subcategory',
  'amount',
  'toAmount',
  'rail',
  'shop',
  'note',
};

extension _FinanceHandoff on _DashboardState {
  Future<void> syncPrivateDrafts({String? key, Json? form}) async {
    if (!sessionActive || api.token.isEmpty) return;
    final storageKey = api.privateDraftsKey;
    final lease = api.sessionRevision;
    try {
      await api.exclusiveSessionStore(() async {
        if (lease != api.sessionRevision) return;
        final text = await LedgerApi.storage.read(key: storageKey);
        final all = text == null
            ? <String, dynamic>{}
            : jsonDecode(text) as Json;
        if (lease != api.sessionRevision) return;
        if (key != null) {
          if (form == null) {
            all.remove(key);
          } else {
            all[key] = {
              for (final k in {..._draftKeys, 'tags', 'visibility'})
                if (form[k] is String) k: form[k],
            };
          }
          if (all.isEmpty) {
            await LedgerApi.storage.delete(key: storageKey);
          } else {
            await LedgerApi.storage.write(
              key: storageKey,
              value: jsonEncode(all),
            );
          }
        }
        if (sessionActive && lease == api.sessionRevision) {
          redrawDrafts(all);
        }
      });
    } catch (_) {
      if (mounted && sessionActive && key != null) {
        notice(
          context,
          'The draft could not be updated on this device. Check available space.',
        );
      }
    }
  }

  void finishDraft(String key) {
    unawaited(syncPrivateDrafts(key: key));
    unawaited(
      api
          .post('v1/handoff', {'app': 'finance', 'op': 'finish', 'id': key})
          .then<void>((_) {}, onError: (Object _) {}),
    );
  }

  void shareDraft(String key, Json data) {
    if (!canSuspend ||
        !sessionActive ||
        !['income', 'expense', 'transfer'].contains(data['kind'])) {
      return;
    }
    if (data['visibility'] != 'private' || data['documentId'] != null) {
      finishDraft(key);
      return;
    }
    if (![
      'name',
      'amount',
      'note',
    ].any((k) => (data[k] ?? '').toString().isNotEmpty)) {
      return;
    }
    unawaited(syncPrivateDrafts(key: key, form: data));
    api.rememberActivity('finance', key, {
      'kind': 'draft',
      'form': {
        for (final k in _draftKeys)
          if (data[k] is String) k: data[k],
        'visibility': 'private',
        if (data['tags'] is String)
          'tags': (data['tags'] as String)
              .split(',')
              .map((s) => s.trim())
              .where((s) => s.isNotEmpty)
              .toList(),
      },
    });
  }

  Future<void> restoreDraft(Json jump) async {
    try {
      final source = jsonDecode(jump['archive']) as Json;
      final data = source['form'] as Json;
      final id = jump['id'] as String;
      if (!RegExp(r'^[\w-]{32}$').hasMatch(id) ||
          source['kind'] != 'draft' ||
          !['income', 'expense', 'transfer'].contains(data['kind']) ||
          data['visibility'] != 'private') {
        return;
      }
      if (!mine.any((a) => a['id'] == data['accountId']) ||
          data['kind'] == 'transfer' &&
              !mine.any((a) => a['id'] == data['toId'])) {
        notice(
          context,
          'This draft requires a cash account that is no longer available.',
        );
        return;
      }
      await recordEditor(
        data['kind'],
        draftKey: id,
        draft: {
          for (final k in _draftKeys)
            if (data[k] is String) k: data[k],
          'visibility': 'private',
          if (data['tags'] is List)
            'tags': (data['tags'] as List).whereType<String>().join(', '),
        },
      );
    } catch (_) {
      if (mounted && sessionActive) {
        notice(context, 'Unable to restore this draft.');
      }
    }
  }
}

double? _marketMove(Json item) => double.tryParse('${item['changePct']}');
List<Json> _sortedMarket(List<Json> input, String order) {
  if (order == 'All') return input;
  final priced = input.where(
    (i) => i['price'] != null && i['status'] != 'stale',
  );
  if (order == 'Priced') return priced.toList();
  return priced.where((i) => _marketMove(i)?.isFinite == true).toList()
    ..sort((a, b) => _marketMove(b)!.abs().compareTo(_marketMove(a)!.abs()));
}

Widget _changeChip(Json item) {
  final move = _marketMove(item);
  if (move == null || !move.isFinite) return const SizedBox.shrink();
  final color = move < 0
      ? coral
      : move > 0
      ? mint
      : dim;
  return DecoratedBox(
    decoration: BoxDecoration(
      color: color.withValues(alpha: .1),
      borderRadius: BorderRadius.circular(9),
    ),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
      child: Text(
        "${move > 0 ? '+' : ''}${item['changePct']}%",
        style: TextStyle(fontSize: 12, color: color),
      ),
    ),
  );
}

Widget _marketPulse(
  List<Json> items,
  String selected,
  ValueChanged<String> select,
) {
  final priced = _sortedMarket(items, 'Priced').length,
      moves = _sortedMarket(items, 'Biggest moves');
  final rising = moves.where((i) => _marketMove(i)! > 0).length,
      falling = moves.where((i) => _marketMove(i)! < 0).length,
      flat = moves.length - rising - falling;
  return Container(
    decoration: BoxDecoration(
      gradient: LinearGradient(
        colors: [mint.withValues(alpha: .12), const Color(0x122c7eb6)],
      ),
      border: Border.all(color: mint.withValues(alpha: .14)),
      borderRadius: BorderRadius.circular(22),
    ),
    padding: const EdgeInsets.all(16),
    margin: const EdgeInsets.symmetric(vertical: 14),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          '$priced of ${items.length} loaded listings priced',
          style: heading,
        ),
        if (moves.isNotEmpty) ...[
          gap(12),
          ClipRRect(
            borderRadius: BorderRadius.circular(8),
            child: SizedBox(
              height: 5,
              child: Row(
                children: [
                  if (rising > 0)
                    Expanded(
                      flex: rising,
                      child: ColoredBox(
                        color: mint,
                        child: const SizedBox.expand(),
                      ),
                    ),
                  if (flat > 0)
                    Expanded(
                      flex: flat,
                      child: ColoredBox(
                        color: dim,
                        child: const SizedBox.expand(),
                      ),
                    ),
                  if (falling > 0)
                    Expanded(
                      flex: falling,
                      child: ColoredBox(
                        color: coral,
                        child: const SizedBox.expand(),
                      ),
                    ),
                ],
              ),
            ),
          ),
          gap(8),
          Text(
            'Last move · ↑ $rising up · ↓ $falling down · $flat unchanged',
            style: muted,
          ),
        ],
        gap(10),
        Wrap(
          spacing: 6,
          children: [
            for (final name in ['All', 'Priced', 'Biggest moves'])
              ChoiceChip(
                label: Text(name),
                selected: selected == name,
                showCheckmark: false,
                onSelected:
                    (name == 'Priced' && priced == 0 ||
                        name == 'Biggest moves' && moves.isEmpty)
                    ? null
                    : (_) => select(name),
              ),
          ],
        ),
        if (_sortedMarket(items, selected).isEmpty)
          const Text('No matches here. Select All to see every listing.'),
      ],
    ),
  );
}
