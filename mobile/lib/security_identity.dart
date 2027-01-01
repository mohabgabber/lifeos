part of 'main.dart';

class _SecurityPage extends StatefulWidget {
  const _SecurityPage({
    required this.home,
    required this.item,
    required this.current,
  });
  final _DashboardState home;
  final Json item;
  final bool Function() current;
  @override
  State<_SecurityPage> createState() => _SecurityState();
}

class _SecurityState extends _FinancePage<_SecurityPage> {
  _DashboardState get home => widget.home;
  Json get item => widget.item;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) =>
      _finance("instruments/${item['id']}/identity");

  Future<void> mapping([Json? existing]) async {
    if (!sessionActive || !home.owner) return;
    final keys = <String, String>{};
    final original = rows(existing?['periods']);
    final fields = {
      'name': ('Security name', 170),
      'source': ('Source', 500),
      'reason': ('Reason for change', 1000),
    };
    ApiFailure? conflict;
    final saved = await home.edit(
      existing == null ? 'Map security' : 'Revise security',
      {
        if (existing != null) 'securityId': existing['securityId'],
        'version': existing?['version'] ?? 0,
        'name': existing?['name'] ?? item['name'],
        'source': existing?['source'] ?? '',
        'periods': <Json>[
          if (original.isEmpty) {'ticker': item['ticker']},
          for (final period in original)
            {
              'ticker': period['ticker'],
              'from': period['from'],
              if ((period['until'] ?? '') != '') 'until': period['until'],
            },
        ],
      },
      (context, f, rebuild) {
        final periods = rows(f['periods']);
        return [
          section("${item['venue']} · ${item['ticker']}", [
            for (final field in fields.entries)
              input(
                f,
                field.key,
                field.value.$1,
                check: (text) => text.trim().runes.length > field.value.$2
                    ? 'Use up to ${field.value.$2} characters'
                    : null,
              ),
            Text(
              'List every ticker in chronological order. The last day is exclusive. Leave it blank for the current listing.',
              style: muted,
            ),
          ]),
          for (final (i, p) in periods.indexed)
            KeyedSubtree(
              key: ObjectKey(p),
              child: section(
                'Listing ${i + 1}',
                [
                  input(p, 'ticker', 'Ticker'),
                  dateInput(context, p, 'from', 'First day', rebuild),
                  dateInput(
                    context,
                    p,
                    'until',
                    'Until (exclusive)',
                    rebuild,
                    optional: i == periods.length - 1,
                  ),
                ],
                right: periods.length <= 1
                    ? null
                    : IconButton(
                        tooltip: 'Remove listing',
                        icon: const Icon(Icons.remove_circle_outline),
                        onPressed: () {
                          periods.removeAt(i);
                          rebuild();
                        },
                      ),
              ),
            ),
          if (periods.length < 50)
            OutlinedButton.icon(
              icon: const Icon(Icons.add),
              label: const Text('Add listing period'),
              onPressed: () {
                periods.add(<String, dynamic>{});
                rebuild();
              },
            ),
          gap(),
        ];
      },
      (f) async {
        if (!sessionActive || !home.owner) return;
        for (final field in fields.entries) {
          final String text = f[field.key] ?? '';
          if (text.isEmpty ||
              text.runes.length > field.value.$2 ||
              text.contains(RegExp(r'[\r\n]'))) {
            throw ApiFailure(
              'Enter ${field.value.$1.toLowerCase()} on one line, up to ${field.value.$2} characters.',
            );
          }
        }
        final periods = rows(f['periods']);
        String last = '1900-01-01';
        final clean = <Json>[];
        for (final (i, p) in periods.indexed) {
          final t = <String, dynamic>{
            'ticker': p['ticker'],
            'market': item['venue'],
          };
          final error = _tickerError(t);
          if (error != null) throw ApiFailure(error);
          final String from = p['from'] ?? '', until = p['until'] ?? '';
          if (from.compareTo(last) < 0 ||
              from.compareTo(day()) > 0 ||
              (until.isEmpty && i != periods.length - 1) ||
              (until.isNotEmpty &&
                  (from.compareTo(until) >= 0 || until.compareTo(day()) > 0))) {
            throw ApiFailure(
              'Check listing ${i + 1}. Periods cannot overlap or include future dates.',
            );
          }
          last = until;
          clean.add({
            'ticker': stockSymbol(t),
            'from': from,
            if (until != '') 'until': until,
          });
        }
        if (!clean.any((p) => p['ticker'] == item['ticker'])) {
          throw ApiFailure("Include ${item['ticker']} in the listing history.");
        }
        f['periods'] = clean;
        final ok = await confirm(
          context,
          'Save security history?',
          'This updates which listing supplies prices for holdings on these dates. The previous revision stays in history.',
          proceed: 'Save history',
        );
        if (!sessionActive || !home.owner) return;
        if (!ok) throw const _KeepDraft();
        try {
          await api.post(
            endpoint(''),
            f,
            key: keys.putIfAbsent(jsonEncode(f), requestKey),
          );
        } on ApiFailure catch (e) {
          if (e.code != 409) rethrow;
          conflict = e;
        }
      },
      button: 'Review mapping',
    );
    if (!saved || !sessionActive) return;
    await load();
    if (conflict != null && sessionActive) await fail(conflict!);
  }

  Widget revision(Json security, {bool historic = false}) {
    final author = home.members
        .where((m) => m['id'] == security['author'])
        .firstOrNull;
    return section(security['name'], [
      pair('Revision', "${security['version']}"),
      if (security['recordedAt'] != null)
        pair('Recorded', _overrideStamp(security['recordedAt'])),
      if (author != null) pair('Recorded by', author['name']),
      for (final period in rows(security['periods']))
        pair(
          period['ticker'],
          "${period['from']} → ${(period['until'] ?? '') == '' ? 'Current' : period['until']}",
        ),
      pair(_t('Source'), security['source'] ?? ''),
      pair(_t('Reason'), security['reason'] ?? ''),
      if (home.owner && !historic)
        TextButton(
          onPressed: () => mapping(security),
          child: const Text('Revise mapping'),
        ),
    ]);
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final active = rows(result['securities']),
        history = rows(result['history']);
    return Scaffold(
      appBar: AppBar(title: Text(_t('Security identity'))),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                Text("${item['venue']} · ${item['ticker']}", style: heading),
                Text(
                  'Listing dates identify the security behind a symbol, including ticker changes and reuse.',
                  style: muted,
                ),
                gap(),
                progress,
                if (!fetching && error == null) ...[
                  if (active.isEmpty)
                    empty('No listing history has been mapped.'),
                  for (final security in active) revision(security),
                  if (home.owner)
                    actionButton('Map security', Icons.link, () => mapping()),
                  if (history.isNotEmpty) ...[
                    gap(),
                    Text('Prior revisions', style: heading),
                    gap(),
                    for (final security in history)
                      revision(security, historic: true),
                  ],
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
