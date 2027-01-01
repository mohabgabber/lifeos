part of 'main.dart';

class _MarketAlerts extends StatefulWidget {
  const _MarketAlerts({
    super.key,
    required this.home,
    required this.current,
    this.listing,
  });
  final _DashboardState home;
  final bool Function() current;
  final String? listing;
  @override
  State<_MarketAlerts> createState() => _MarketAlertState();
}

class _MarketAlertState extends _FinancePage<_MarketAlerts> {
  _DashboardState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted &&
      widget.current() &&
      !home.masked &&
      !home.shared &&
      super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _finance('alerts');

  Future<void> edit(String listing, Json? item) async {
    if (!sessionActive) return;
    final saved = await home.edit(
      'Price alert',
      {
        'direction': item?['direction'] ?? 'above',
        'threshold': item?['threshold'] ?? '',
        'enabled': item?['enabled'] ?? true,
      },
      (context, f, rebuild) => [
        section(listing, [
          pick(f, 'direction', 'Alert when price is', {
            'above': 'At or above',
            'below': 'At or below',
          }, (_) => rebuild()),
          input(
            f,
            'threshold',
            'Threshold',
            numeric: true,
            check: (v) =>
                _amount(v).positive ? null : 'Enter a positive threshold',
          ),
          Material(
            type: MaterialType.transparency,
            child: SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Alert enabled'),
              value: f['enabled'],
              onChanged: (v) {
                f['enabled'] = v;
                rebuild();
              },
            ),
          ),
          Text(
            'Checks the last synced market price. Holding overrides do not trigger alerts. Alerts appear only in the app.',
            style: muted,
          ),
        ]),
      ],
      (f) async {
        if (!sessionActive) return;
        await api.request(_finance('alerts/$listing'), method: 'PUT', body: f);
      },
      button: 'Save alert',
      reloadOnSave: false,
    );
    if (saved && sessionActive) await load();
  }

  Future<void> remove(String listing) async {
    if (!sessionActive) return;
    final yes = await confirm(
      context,
      'Remove this alert?',
      'Stop checking $listing. Your watchlist is unchanged.',
    );
    if (!yes || !sessionActive) return;
    try {
      await api.request(_finance('alerts/$listing'), method: 'DELETE');
      if (sessionActive) await load();
    } catch (e) {
      if (sessionActive) await fail(e);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final filtered = widget.listing;
    final alerts =
        rows(result['items'])
            .where((a) => filtered == null || a['listing'] == filtered)
            .toList()
          ..sort(
            (a, b) =>
                (b['triggered'] == true ? 1 : 0) -
                (a['triggered'] == true ? 1 : 0),
          );
    return section(filtered ?? 'My price alerts', [
      Text(
        'Last synced market prices only. No background phone notifications.',
        style: muted,
      ),
      gap(),
      progress,
      if (!fetching && error == null) ...[
        if (alerts.isEmpty)
          if (filtered != null)
            actionButton(
              'Set price alert',
              Icons.notifications_outlined,
              () => edit(filtered, null),
            )
          else
            empty('Open an instrument to set a private price alert.'),
        for (final item in alerts) ...[
          tile(
            item['triggered'] == true
                ? Icons.notifications_active
                : Icons.notifications_none,
            item['listing'],
            "${item['enabled'] != true
                ? 'Disabled'
                : item['triggered'] == true
                ? 'Triggered'
                : 'Watching'} · ${item['direction'] == 'below' ? '≤' : '≥'} ${item['threshold']}",
            () => edit(item['listing'], item),
            tint: item['triggered'] == true ? amber : blue,
          ),
          Text(
            [
              item['price'] == null
                  ? 'Price unavailable'
                  : "Latest · ${item['price']}",
              if (item['asOf'] != null) quoteDate(item['asOf']),
              if (item['source'] != null) item['source'],
            ].join(' · '),
            style: muted,
          ),
          Wrap(
            spacing: 6,
            children: [
              TextButton(
                onPressed: () => edit(item['listing'], item),
                child: const Text('Edit alert'),
              ),
              TextButton(
                onPressed: () => remove(item['listing']),
                child: Text('Remove alert', style: TextStyle(color: coral)),
              ),
            ],
          ),
        ],
      ],
    ]);
  }
}
