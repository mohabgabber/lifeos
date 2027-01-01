part of 'main.dart';

String _localStamp(DateTime date) => _digitsForDisplay(
  DateFormat(
    'd MMM yyyy, HH:mm',
    _arabic ? 'ar' : 'en_US',
  ).format(_localTime(date)),
);
String _overrideStamp(dynamic value) {
  final parsed = DateTime.tryParse(value?.toString() ?? '');
  return parsed == null ? 'Unknown' : _localStamp(parsed);
}

extension _PriceControls on _DashboardState {
  Json? activeOverride(Json r) => data['priceOverrides']?[r['id']];
  List<Widget> overrideSummary(Json r, {bool detailed = false}) {
    final active = activeOverride(r);
    if (active == null || masked) return [];
    return [
      Text(
        "Manual override until ${_overrideStamp(active['expiresAt'])}",
        style: muted.copyWith(color: amber),
      ),
      if (detailed) ...[
        pair(
          _isMetal(r) ? 'Per gram' : 'Per share',
          "${r['currency']} ${active['price']}",
        ),
        pair('Effective', _overrideStamp(active['effectiveAt'])),
        if ((active['author'] ?? '') != '') pair('Author', active['author']),
        if (owns(r) && (active['reason'] ?? '') != '')
          pair(_t('Reason'), active['reason']),
      ],
    ];
  }

  Future<void> priceHistory(Json r) async {
    if (!sessionActive || masked || !owns(r) || _closedPosition(r)) return;
    final current = scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _PriceHistory(home: this, holding: r, current: current),
      ),
    );
  }
}

class _PriceHistory extends StatefulWidget {
  const _PriceHistory({
    required this.home,
    required this.holding,
    required this.current,
  });
  final _DashboardState home;
  final Json holding;
  final bool Function() current;
  @override
  State<_PriceHistory> createState() => _PriceHistoryState();
}

class _PriceHistoryState extends _FinancePage<_PriceHistory> {
  _DashboardState get home => widget.home;
  Json get holding => widget.holding;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted &&
      widget.current() &&
      !home.masked &&
      home.owns(holding) &&
      super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) =>
      _finance("holdings/${holding['id']}/prices");

  Widget instant(
    BuildContext context,
    Json form,
    String key,
    String title,
    VoidCallback rebuild,
  ) {
    final DateTime? selected = form[key];
    final expiry = key == 'expiresAt';
    return tile(
      Icons.calendar_month_outlined,
      title,
      selected == null ? 'Now · Device time' : _localStamp(selected),
      () async {
        final initial = selected ?? DateTime.now();
        final date = await showDatePicker(
          context: context,
          initialDate: initial,
          firstDate: DateTime(1900),
          lastDate: DateTime(9999, 12, 31),
          helpText: title,
        );
        if (date == null || !context.mounted || !sessionActive) return;
        final time = await showTimePicker(
          context: context,
          initialTime: TimeOfDay.fromDateTime(initial),
        );
        if (time == null || !context.mounted || !sessionActive) return;
        form[key] = DateTime(
          date.year,
          date.month,
          date.day,
          time.hour,
          time.minute,
        );
        rebuild();
      },
      tint: expiry ? amber : blue,
    );
  }

  Future<void> change({bool remove = false}) async {
    if (!sessionActive) return;
    final now = DateTime.now();
    final keys = <String, String>{};
    final items = rows(result['items']);
    final prior = DateTime.tryParse(items.firstOrNull?['effectiveAt'] ?? '');
    final unit = _isMetal(holding) ? 'gram' : 'share';
    final code = holding['currency'];
    final saved = await home.edit(
      remove ? 'End override' : 'Set price override',
      {
        if (!remove)
          'expiresAt': DateTime(
            now.year,
            now.month,
            now.day + 1,
            now.hour,
            now.minute,
          ),
      },
      (context, f, rebuild) => [
        section(holding['name'], [
          if (!remove) ...[
            input(
              f,
              'price',
              'Price per $unit · $code',
              numeric: true,
              check: _shareError,
            ),
            Text(
              'Times use this device’s local time zone. The original quote stays in history.',
              style: muted,
            ),
            instant(context, f, 'effectiveAt', 'Effective from', rebuild),
            if (f['effectiveAt'] != null)
              TextButton(
                onPressed: () {
                  f.remove('effectiveAt');
                  rebuild();
                },
                child: const Text('Use current time'),
              ),
            instant(context, f, 'expiresAt', 'Expires', rebuild),
            if (_isMetal(holding))
              Text(
                'This price applies to both metal values. The resale deduction applies only to liquidation.',
                style: muted,
              ),
            gap(),
          ] else
            Text(
              'The holding will return to its usual valuation immediately.',
              style: muted,
            ),
          input(
            f,
            'reason',
            'Reason',
            lines: 2,
            check: (v) =>
                v.trim().runes.length > 200 ? 'Use up to 200 characters' : null,
          ),
        ]),
      ],
      (f) async {
        if (!sessionActive) return;
        final reason = (f['reason'] ?? '').toString().trim();
        if (reason.isEmpty || reason.runes.length > 200) {
          throw const ApiFailure('Enter a reason up to 200 characters.');
        }
        final body = <String, dynamic>{
          'price': remove ? '' : f['price'],
          'reason': reason,
        };
        final DateTime? start = f['effectiveAt'];
        final DateTime? end = f['expiresAt'];
        if (!remove) {
          final now = DateTime.now();
          if (_shareError(f['price'] ?? '') != null) {
            throw const ApiFailure(
              'Enter a positive price with up to 8 decimal places.',
            );
          }
          if (end == null || !end.isAfter(now) || end.toUtc().year > 9999) {
            throw const ApiFailure('Choose a future expiration time.');
          }
          if (start != null) {
            if (start.isAfter(now) ||
                day(start).compareTo(holding['date'] ?? '') < 0 ||
                (prior != null && !start.isAfter(prior))) {
              throw const ApiFailure(
                'Choose a time after the previous override, on or after purchase and through now.',
              );
            }
            body['effectiveAt'] = start.toUtc().toIso8601String();
          }
          body['expiresAt'] = end.toUtc().toIso8601String();
        }
        final ok = await confirm(
          context,
          remove ? 'End override now?' : 'Apply this price?',
          remove
              ? 'Resume normal pricing and retain this change in history.'
              : "$code ${f['price']} per $unit until ${_localStamp(end!)}. This affects the holding’s value and corrected historical valuations.",
          proceed: remove ? 'End override' : 'Apply price',
        );
        if (!sessionActive) return;
        if (!ok) throw const _KeepDraft();
        await api.post(
          endpoint(''),
          body,
          key: keys.putIfAbsent(jsonEncode(body), requestKey),
        );
      },
      button: 'Review',
    );
    if (saved && sessionActive) await load();
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final items = rows(result['items']);
    final active = home.activeOverride(holding);
    return Scaffold(
      appBar: AppBar(title: Text(_t('Price overrides'))),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView.builder(
              padding: const EdgeInsets.all(16),
              itemCount: 1 + items.length,
              itemBuilder: (_, index) {
                if (index == 0) {
                  return Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      section(holding['name'], [
                        if (active == null)
                          Text('No active override', style: muted)
                        else
                          ...home.overrideSummary(holding, detailed: true),
                        gap(),
                        actionButton(
                          active == null
                              ? 'Set temporary price'
                              : 'Replace override',
                          Icons.price_change_outlined,
                          fetching || error != null ? null : () => change(),
                        ),
                        if (active != null)
                          TextButton(
                            onPressed: fetching
                                ? null
                                : () => change(remove: true),
                            child: const Text('End override'),
                          ),
                      ]),
                      Text(_t('Price history'), style: heading),
                      gap(),
                      progress,
                      if (!fetching && error == null && items.isEmpty)
                        empty('No manual price changes.'),
                    ],
                  );
                }
                final item = items[index - 1];
                final removed = (item['price'] ?? '') == '';
                final expiry = DateTime.tryParse(item['expiresAt'] ?? '');
                final label = removed
                    ? 'Removed'
                    : active?['id'] == item['id']
                    ? 'Active'
                    : expiry != null && !expiry.isAfter(DateTime.now())
                    ? 'Expired'
                    : 'Replaced';
                return section(label, [
                  if (!removed)
                    pair('Price', "${holding['currency']} ${item['price']}"),
                  pair('Effective', _overrideStamp(item['effectiveAt'])),
                  if (!removed)
                    pair('Expires', _overrideStamp(item['expiresAt'])),
                  pair('Author', item['author'] ?? ''),
                  pair(_t('Reason'), item['reason'] ?? ''),
                ]);
              },
            ),
          ),
        ),
      ),
    );
  }
}
