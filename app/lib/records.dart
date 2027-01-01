part of 'main.dart';

bool trackedStock(Json r) =>
    r['kind'] == 'stock' &&
    (r['market'] == 'EGX' || r['market'] == 'US' || r['market'] == 'CRYPTO');

bool trackedMetal(Json r) =>
    (r['kind'] == 'gold' || r['kind'] == 'silver') && r['market'] == 'METALS';

bool trackedAsset(Json r) => trackedStock(r) || trackedMetal(r);

bool _hasNextChange(Json r) =>
    r['kind'] == 'recurring' &&
    (r['nextDate'] ?? '') != '' &&
    r['exceptionDate'] == r['nextDate'];

bool _skipsNext(Json r) =>
    _hasNextChange(r) && (r['exceptionAmount'] ?? '') == '';

String _nextAmount(Json r) => _skipsNext(r)
    ? 'Skipped'
    : "${r['currency']} ${_hasNextChange(r) ? r['exceptionAmount'] : r['amount']}";

String stockSymbol(Json form) {
  final symbol = (form['ticker'] ?? '').toString().trim().toUpperCase();
  return form['market'] == 'EGX'
      ? symbol.replaceFirst(RegExp(r'\.(CA|EGX)$'), '')
      : symbol.replaceAll('-', '.');
}

String quoteDate(String raw) {
  final date = DateTime.tryParse(raw)?.toUtc();
  if (date == null) {
    return '';
  }
  if (date.hour == 0 && date.minute == 0 && date.second == 0) {
    return DateFormat('d MMM yyyy').format(date);
  }
  return DateFormat('d MMM yyyy, HH:mm').format(date.toLocal());
}

extension _Records on _DashboardState {
  Json? marketQuote(Json r) => data['stockQuotes']?[r['id']];
  bool missingPrice(Json r) {
    if (_isMetal(r) && metalValue(r) != null) {
      return metalValue(r)?[_basis(r)] == null;
    }
    return trackedAsset(r) &&
        !_closedPosition(r) &&
        marketQuote(r)?['price'] == null &&
        !_amount(r['price']).positive;
  }

  List<Widget> marketInfo(Json r, {bool detailed = false}) {
    final metal = trackedMetal(r);
    final q = marketQuote(r);
    final price = q?['price'];
    final label = switch (q?['status']) {
      'manual' => 'Manual override',
      'quoted' => 'Latest',
      'cached' => r['market'] == 'CRYPTO' ? 'Last daily close' : 'Cached',
      'pending' => 'Awaiting quote',
      'unavailable'
          when (metal || r['market'] == 'EGX') &&
              data['egxConfigured'] == false =>
        'EGX key needed',
      _ => 'Quote unavailable',
    };
    final unit = r['currency'];
    final stamp = quoteDate(q?['asOf'] ?? '');
    final basis = metal
        ? 'gram'
        : r['market'] == 'CRYPTO'
        ? 'unit'
        : 'share';
    final details = [
      if (q?['source'] != null) q!['source'],
      if (stamp.isNotEmpty) stamp,
    ];
    return [
      Text(
        q?['status'] == 'manual' && price != null
            ? '$label · $unit $price per $basis'
            : price != null
            ? metal
                  ? '$label · Dealer buys at $unit $price per gram'
                  : '$label · $unit $price per $basis'
            : missingPrice(r)
            ? label
            : '$label · Fallback $unit ${r['price']} per $basis',
        style: muted.copyWith(color: q?['status'] == 'quoted' ? mint : amber),
      ),
      if (metal && detailed && price != null && q?['sellPrice'] != null)
        Text('Dealer sells at $unit ${q!['sellPrice']} per gram', style: muted),
      if (details.isNotEmpty) Text(details.join(' · '), style: muted),
      if (!metal &&
          q?['identityStatus'] != null &&
          q?['identityStatus'] != 'unmapped')
        Text(
          [
            titleCase(q!['identityStatus']),
            if ((q['listing'] ?? '') != '') q['listing'],
            if ((q['listingFrom'] ?? '') != '') humanDay(q['listingFrom']),
          ].join(' · '),
          style: muted.copyWith(
            color: q['identityStatus'] == 'listed' ? dim : amber,
          ),
        ),
      if (metal &&
          detailed &&
          price != null &&
          q?['status'] != 'manual' &&
          _basis(r) == 'liquidation') ...[
        gap(6),
        Text(
          'Net worth uses the dealer’s buy price. Quotes may be delayed and exclude workmanship and fees.',
          style: muted,
        ),
      ],
    ];
  }

  Widget trackedHolding(Json r) => InkWell(
    onTap: () => details(r),
    borderRadius: BorderRadius.circular(12),
    child: Padding(
      padding: const EdgeInsets.symmetric(vertical: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(kinds[r['kind']]!.$2, color: kinds[r['kind']]!.$3, size: 20),
              gapX(8),
              Expanded(child: Text(r['name'], style: labelStyle)),
              Icon(Icons.chevron_right, color: dim, size: 20),
            ],
          ),
          gap(6),
          Text(
            _isMetal(r)
                ? '${kinds[r['kind']]!.$1} · ${r['purity']} · ${r['quantity']} g'
                : r['market'] == 'CRYPTO'
                ? 'Crypto · ${r['quantity']} ${r['ticker']}'
                : '${r['market']} · ${r['ticker']} · ${r['quantity']} shares',
            style: muted,
          ),
          if (_closedPosition(r))
            Text('Closed · View trade history', style: muted)
          else ...[
            Text(valueText(r), style: heading),
            gap(5),
            if (trackedAsset(r) || activeOverride(r) != null) ...marketInfo(r),
            if (_isMetal(r)) ...metalSummary(r),
            if (activeOverride(r) != null) ...overrideSummary(r),
            if (_equity(r))
              Text(
                'Cost basis · ${money(r['cost'], r['currency'])}',
                style: muted,
              ),
          ],
        ],
      ),
    ),
  );
  Map<String, String> get myAccounts => {
    for (final a in mine) a['id']: '${a['name']} · ${a['currency']}',
  };
  List<Widget> access(Json form, VoidCallback refresh) {
    if (restricted) {
      form['visibility'] = 'private';
      form.remove('memberId');
      return [
        Text('Restricted members can save private items only.', style: muted),
      ];
    }
    final sources = [
      for (final id in [form['accountId'], form['toId'], form['fundingId']])
        if (id != null && record(id) != null) record(id)!,
    ];
    final people = members
        .where(
          (m) =>
              m['id'] != me['id'] &&
              sources.every(
                (r) =>
                    r['visibility'] == 'household' || m['id'] == r['memberId'],
              ),
        )
        .toList();
    final scopes = {
      'private': 'Only me',
      if (sources.every((r) => r['visibility'] == 'household'))
        'household': 'Household',
      if (people.isNotEmpty) 'member': 'One member',
    };
    if (!scopes.containsKey(form['visibility'])) {
      form['visibility'] = 'private';
    }
    if (form['visibility'] != 'member' ||
        !people.any((m) => m['id'] == form['memberId'])) {
      form.remove('memberId');
    }
    return [
      pick(form, 'visibility', 'Who can see this?', scopes, (_) => refresh()),
      if (form['visibility'] == 'member')
        pick(form, 'memberId', 'Share with', {
          for (final m in people) m['id']: m['name'],
        }, (_) => refresh()),
      if (sources.isNotEmpty && scopes.length == 1)
        Text('Only you can see this account and its entries.', style: muted),
    ];
  }

  Future<void> recordEditor(
    String kind, {
    Json? existing,
    Json? draft,
    String? draftKey,
  }) async {
    if (existing != null && (_posted(existing) || archived(existing))) {
      return;
    }
    if (masked) {
      notice(context, 'Show amounts on Overview before editing.');
      return;
    }
    final activity = transactions.contains(kind);
    final transfer = kind == 'transfer',
        account = kind == 'account',
        metal = kind == 'gold' || kind == 'silver',
        stock = kind == 'stock',
        cert = kind == 'certificate',
        recurring = kind == 'recurring',
        goal = kind == 'goal',
        budget = kind == 'budget';
    final locked =
        account &&
        existing != null &&
        (existing['hasHistory'] == true || hasActivity(existing));
    if ((activity || cert || recurring) && mine.isEmpty) {
      final current = scopeGuard();
      if (shared) {
        notice(context, 'Switch to My view to use a private account.');
        return;
      }
      final create = await confirm(
        context,
        'Add an account first',
        'Choose an account for this entry.',
        proceed: 'Add account',
      );
      if (create && current()) {
        await recordEditor('account');
        if (current() && mine.isNotEmpty) {
          await recordEditor(kind, existing: existing, draft: draft);
        }
      }
      return;
    }
    if (transfer && mine.length < 2) {
      notice(context, 'Add another account before making a transfer.');
      return;
    }
    final id = existing?['id'], key = draftKey ?? requestKey();
    final privatePlan =
        (budget || goal || account && data['sync']?['accountWrites'] == true) &&
        !shared &&
        data['sync']?['planWrites'] == true &&
        (existing == null ||
            owns(existing) && existing['visibility'] == 'private');
    bool queuedPlan = false;
    // Preserve the manual draft per currency and grade. A 24K fallback
    // must never be used to value a different purity.
    final prices = <(String, String), String>{};
    final costs = <String, String>{};
    final metalDrafts = _MetalDrafts();
    final grades = kind == 'gold'
        ? const ['18K', '21K', '24K']
        : const ['925', '999'];
    String gradeOf(String raw) {
      final value = raw.trim().toUpperCase();
      return kind == 'gold' && RegExp(r'^\d+$').hasMatch(value)
          ? '${value}K'
          : value;
    }

    String? manualUnit;
    String? manualGrade;
    final purchase = cert && existing == null ? _Purchase(this) : null;
    final order = (stock || metal) && existing == null
        ? _StockOrder(this)
        : null;
    if (metal && order != null) {
      order.form.addAll({
        'market': 'METALS',
        'kind': kind,
        'form': 'Bar',
        'name': titleCase(kind),
        'purity': kind == 'gold' ? '21K' : '999',
      });
    }
    if (stock && order != null && draft?['marketListing'] is String) {
      final listing = draft!['marketListing'] as String;
      final dash = listing.indexOf('-');
      if (dash > 0) {
        order.form['market'] = listing.substring(0, dash);
        order.form['ticker'] = listing.substring(dash + 1);
      }
      draft = Json.of(draft)..remove('marketListing');
    }
    final coins = Map<String, String>.from(data['digitalAssets'] ?? const {});
    final symbols = coins.keys.toList()..sort();
    final allowCrypto =
        stock &&
        coins.isNotEmpty &&
        (existing == null ||
            (existing['currency'] == 'USD' &&
                existing['subtype'] != 'brokerage' &&
                ((existing['market'] ?? '') == '' ||
                    existing['market'] == 'CRYPTO')));
    final initial = <String, dynamic>{
      if (purchase != null) 'certificateMode': 'funded',
      if (order != null) 'stockMode': 'buy',
      if (stock || metal) 'market': '',
      'kind': kind,
      'visibility': 'private',
      'currency': currency,
      if (account) 'subtype': 'bank',
      if (holdings.contains(kind) || activity || recurring) 'date': day(),
      if (activity || cert || recurring) 'accountId': mine.first['id'],
      if (transfer) ...{'toId': mine.last['id'], 'name': 'Transfer'},
      if (cert) 'basis': 'annual',
      if (cert || recurring) ...{'frequency': 'monthly', 'paused': false},
      if (recurring) 'subtype': 'expense',
      if (metal) ...{
        'purity': kind == 'gold' ? '21K' : '999',
        'name': titleCase(kind),
        'weightUnit': 'g',
        'metalBasis': 'liquidation',
      },
      if (goal) ...{'saved': '0', 'goalArt': 'none'},
      if (budget) ...{'rollover': 'none', 'threshold': 80},
      ...?draft,
      ...?existing,
      if (metal && existing?['weight'] != null) 'quantity': existing!['weight'],
      if (metal && existing?['metalPriceType'] == 'spot') ...{
        'market': 'SPOT',
        'price': '',
      },
      if (activity && existing?['tags'] is List)
        'tags': (existing!['tags'] as List).join(', '),
    };
    int appliedTemplate = 0;
    if (order != null && draft == null) {
      final prior = await order.draft.resume();
      if (!order.draft.allowed) {
        return;
      }
      if (prior != null) {
        order.form.addAll(prior);
        initial['stockMode'] = prior['existing'] == true ? 'existing' : 'buy';
      }
    }
    final saved = await edit(
      '${existing == null ? 'Add' : 'Edit'} ${kinds[kind]!.$1.toLowerCase()}',
      initial,
      (context, f, rebuild) {
        final mode = purchase?.mode(f, rebuild) ?? order?.mode(f, rebuild);
        if (order != null && ['buy', 'existing'].contains(f['stockMode'])) {
          order.form['existing'] = f['stockMode'] == 'existing';
          return [
            mode!,
            for (final (i, part) in order.fields(context, rebuild).indexed)
              KeyedSubtree(key: ValueKey('order-$i'), child: part),
          ];
        }
        if (purchase != null && f['certificateMode'] == 'funded') {
          return [
            mode!,
            for (final (i, part) in purchase.fields(context, rebuild).indexed)
              KeyedSubtree(key: ValueKey('purchase-$i'), child: part),
          ];
        }
        final source = record(f['accountId']), target = record(f['toId']);
        if (source != null) {
          f['currency'] = source['currency'];
        }
        final unit = f['currency'] as String;
        final track = trackedAsset(f);
        final pricing = f['market'];
        final cryptoPricing = stock && pricing == 'CRYPTO';
        final spot = metal && pricing == 'SPOT';
        final rawGrade = f['purity'] as String? ?? '';
        final grade = gradeOf(rawGrade);
        void changeAsset(String next, String nextGrade) {
          final gradeKey = gradeOf(nextGrade);
          if (metal) {
            metalDrafts.change(f, unit, grade, next, gradeKey);
          }
          if (gradeKey != grade || next != unit) {
            prices[(unit, grade)] = f.remove('price') ?? '';
            f['price'] = prices[(next, gradeKey)] ?? '';
          }
          if (next != unit) {
            costs[unit] = f.remove('cost') ?? '';
            f['cost'] = costs[next] ?? '';
            f['currency'] = next;
          }
          if (metal) {
            f['purity'] = nextGrade;
          }
        }

        final quote =
            track &&
                existing != null &&
                existing['market'] == f['market'] &&
                existing['currency'] == unit &&
                (metal
                    ? existing['purity'] == rawGrade
                    : existing['ticker'] == stockSymbol(f))
            ? marketQuote(f)
            : null;
        final converted =
            transfer && target != null && target['currency'] != unit;
        final liability = account && f['subtype'] == 'liability';
        final native = _amount(f['amount']);
        final srcRate = _amount(data['rates']?[unit]),
            targetRate = _amount(data['rates']?[target?['currency']]);
        final periodic =
            _amount(f['rate']) *
            native *
            _amount(f['basis'] == 'annual' ? 1 : 12) /
            _amount(f['frequency'] == 'monthly' ? 1200 : 100);
        final sourceBalance = _amount(data['balances']?[source?['id']]);
        final after = sourceBalance + (kind == 'income' ? native : -native);
        final visibleDocs = documents.where(owns).toList();
        return [
          ?mode,
          if (draft?['documentId'] != null) ...[
            section('Review your receipt', [
              Text(
                'Confirm the merchant, account, date and amount before saving.',
                style: muted,
              ),
              if (history.any(
                (r) =>
                    r['date'] == f['date'] &&
                    (_amount(r['amount']) - native).isZero &&
                    r['accountId'] == f['accountId'],
              ))
                Text(
                  'Possible duplicate. Check the matching amount and date.',
                  style: TextStyle(color: amber),
                ),
            ]),
          ],
          if (existing == null &&
              draft == null &&
              (kind == 'expense' || kind == 'income'))
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                icon: const Icon(Icons.bookmarks_outlined),
                label: const Text('Transaction templates'),
                onPressed: () async {
                  try {
                    final reply = await api.post('v1/finance/templates', {});
                    if (!context.mounted) {
                      return;
                    }
                    final options = rows(reply['items'])
                        .where((x) => x['data']['kind'] == kind)
                        .toList();
                    if (options.isEmpty) {
                      notice(
                        context,
                        'Import templates for this transaction type in Settings → LifeOS Packages.',
                      );
                      return;
                    }
                    final preset = await showModalBottomSheet<Json>(
                      context: context,
                      useSafeArea: true,
                      builder: (ctx) => SafeArea(
                        child: ListView(
                          shrinkWrap: true,
                          children: [
                            for (final opt in options)
                              ListTile(
                                title: Text(opt['data']['name']),
                                subtitle: Text(
                                  "${opt['data']['amount']} $unit · ${opt['data']['category']}",
                                ),
                                onTap: () => Navigator.pop(ctx, opt['data']),
                                trailing: IconButton(
                                  tooltip: 'Remove template',
                                  icon: const Icon(Icons.delete_outline),
                                  onPressed: () async {
                                    if (!await confirm(
                                      ctx,
                                      'Remove template?',
                                      'Existing transactions stay unchanged.',
                                    )) {
                                      return;
                                    }
                                    try {
                                      await api.post('v1/finance/templates', {
                                        'remove': opt['id'],
                                      });
                                      if (ctx.mounted) {
                                        Navigator.pop(ctx);
                                      }
                                    } catch (_) {
                                      if (ctx.mounted) {
                                        notice(
                                          ctx,
                                          'Could not remove template.',
                                        );
                                      }
                                    }
                                  },
                                ),
                              ),
                          ],
                        ),
                      ),
                    );
                    if (preset != null && context.mounted) {
                      for (final field in ['name', 'amount', 'category']) {
                        f[field] = preset[field];
                      }
                      appliedTemplate++;
                      rebuild();
                    }
                  } catch (_) {
                    if (context.mounted) {
                      notice(
                        context,
                        'Could not load templates. Check your connection and Finance lock.',
                      );
                    }
                  }
                },
              ),
            ),
          KeyedSubtree(
            key: ValueKey(appliedTemplate),
            child: section(kinds[kind]!.$1, [
              if (recurring &&
                  existing != null &&
                  _hasNextChange(existing)) ...[
                Text(
                  "${humanDay(existing['nextDate'])} · ${_nextAmount(existing)}",
                  style: labelStyle,
                ),
                Text(
                  'This one-time change stays in place. Reset it before moving the payment to a different date, account or type.',
                  style: muted,
                ),
                gap(),
              ],
              if (locked && liability)
                pair(_t('Type'), 'Liability')
              else if (account)
                pick(f, 'subtype', 'Type', {
                  'bank': 'Bank account',
                  'savings': 'Savings account',
                  'cash': 'Cash on hand',
                  'wallet': 'Mobile wallet',
                  'asset': 'Manual asset',
                  if (!locked) 'liability': 'Liability',
                }, (_) => rebuild()),
              if (recurring)
                pick(f, 'subtype', 'Type', {
                  'income': 'Income',
                  'expense': 'Expense',
                }, (_) => rebuild()),
              input(
                f,
                'name',
                kind == 'expense'
                    ? 'Merchant'
                    : kind == 'income'
                    ? 'Source'
                    : 'Name',
              ),
              if (account) ...[
                input(
                  f,
                  'provider',
                  'Provider (optional)',
                  optional: true,
                  check: (text) => text.trim().runes.length > 120
                      ? 'Use up to 120 characters'
                      : null,
                ),
                dateInput(
                  context,
                  f,
                  'date',
                  'Opening date (optional)',
                  rebuild,
                  optional: true,
                ),
                input(
                  f,
                  'displayOrder',
                  'Display order (optional)',
                  keyboard: TextInputType.number,
                  optional: true,
                  hint: 'Smaller numbers appear first',
                  check: (v) => RegExp(r'^\d{1,6}$').hasMatch(v.trim())
                      ? null
                      : 'Use a number from 0 to 999999',
                ),
              ],
              if (activity || cert || recurring)
                pick(
                  f,
                  'accountId',
                  cert
                      ? 'Deposit interest into'
                      : kind == 'income' || f['subtype'] == 'income'
                      ? 'Deposit into'
                      : 'Pay from',
                  myAccounts,
                  (_) => rebuild(),
                ),
              if (transfer)
                pick(
                  f,
                  'toId',
                  'Destination',
                  Map.of(myAccounts)..remove(f['accountId']),
                  (_) => rebuild(),
                ),
              if (stock || metal)
                pick(
                  f,
                  'market',
                  'Pricing',
                  {
                    '': 'Manual price',
                    if (metal) 'METALS': 'Egypt · EGP per gram',
                    if (metal) 'SPOT': 'Pure spot per troy ounce',
                    if (stock) ...{'EGX': 'EGX · EGP only', 'US': 'US · USD'},
                    if (allowCrypto) 'CRYPTO': 'Crypto · USD daily close',
                  },
                  (market) {
                    if (market == 'METALS') {
                      manualUnit = unit;
                      manualGrade = rawGrade;
                      changeAsset('EGP', grades.contains(grade) ? grade : '');
                    } else if (metal && pricing == 'METALS') {
                      changeAsset(manualUnit ?? unit, manualGrade ?? rawGrade);
                    } else if (!metal && market.isNotEmpty) {
                      changeAsset(market == 'EGX' ? 'EGP' : 'USD', '');
                    }
                    rebuild();
                  },
                  optional: true,
                ),
              if (account || metal || stock)
                if (track || locked)
                  pair(_t('Currency'), unit)
                else
                  pick(f, 'currency', 'Currency', options(widget.currencies), (
                    next,
                  ) {
                    if (stock || metal) {
                      changeAsset(next, rawGrade);
                    }
                    rebuild();
                  }),
              if (liability) ...[
                Text(
                  'Use a negative opening balance for debt, or zero if nothing is owed.',
                  style: muted,
                ),
                gap(),
                input(
                  f,
                  'creditLimit',
                  'Credit limit · $unit (optional)',
                  numeric: true,
                  optional: true,
                  check: (v) => _amountError(v, unit),
                ),
              ],
              if (locked) ...[
                pair('Opening balance', money(f['amount'], unit)),
                Text(
                  'Use an adjustment in Journal to correct a balance with activity.',
                  style: muted,
                ),
                gap(),
              ] else if (!stock && !metal)
                input(
                  f,
                  'amount',
                  '${account
                      ? 'Opening balance'
                      : cert
                      ? 'Principal'
                      : goal
                      ? 'Target'
                      : budget
                      ? 'Monthly limit'
                      : 'Amount'} · $unit',
                  numeric: true,
                  check: (v) => liability && _amount(v).positive
                      ? 'Enter a debt as a negative amount'
                      : _amountError(v, unit, signed: account),
                  changed: (_) => rebuild(),
                ),
              if (converted) ...[
                if (srcRate.positive && targetRate.positive)
                  pair(
                    'Converted estimate',
                    money(native * srcRate / targetRate, target['currency']),
                  ),
                input(
                  f,
                  'toAmount',
                  'Amount received · ${target['currency']}',
                  numeric: true,
                ),
              ],
              if (activity && existing == null)
                pair('Projected balance', money(after, unit)),
              if (activity || recurring || budget)
                input(f, 'category', 'Category', optional: transfer),
              if (activity) ...[
                if (!transfer)
                  input(
                    f,
                    'subcategory',
                    'Subcategory (optional)',
                    optional: true,
                    check: _categoryError,
                  ),
                input(
                  f,
                  'tags',
                  'Tags (optional)',
                  optional: true,
                  hint: 'Separate with commas',
                  check: _tagsError,
                ),
              ],
              if (budget) ...budgetInputs(context, f, rebuild),
              if (account || activity)
                input(
                  f,
                  'rail',
                  'Payment method (optional)',
                  hint: 'InstaPay, cash, card…',
                  optional: true,
                ),
              if (cryptoPricing)
                pick(
                  f,
                  'ticker',
                  'Crypto asset',
                  {
                    for (final symbol in symbols)
                      symbol: '$symbol · ${coins[symbol]}',
                  },
                  (symbol) {
                    f['price'] = '';
                    rebuild();
                  },
                )
              else if (stock)
                input(
                  f,
                  'ticker',
                  'Stock ticker',
                  hint: f['market'] == 'EGX' ? 'COMI' : 'AAPL',
                  changed: (_) => rebuild(),
                  check: (_) {
                    final symbol = stockSymbol(f);
                    if (f['market'] == 'EGX' &&
                        !RegExp(r'^[A-Z0-9]{1,12}$').hasMatch(symbol)) {
                      return 'Use an EGX ticker such as COMI';
                    }
                    if (f['market'] == 'US' &&
                        !RegExp(r'^[A-Z]{1,6}(\.[A-Z])?$').hasMatch(symbol)) {
                      return 'Use a US ticker such as AAPL or BRK.B';
                    }
                    return null;
                  },
                ),
              if (metal)
                if (track)
                  pick(
                    f,
                    'purity',
                    kind == 'gold' ? 'Gold purity' : 'Silver fineness',
                    options(grades),
                    (next) {
                      changeAsset(unit, next);
                      rebuild();
                    },
                  )
                else
                  input(
                    f,
                    'purity',
                    kind == 'gold' ? 'Purity in karats' : 'Silver fineness',
                    changed: (value) {
                      changeAsset(unit, value.trim());
                      rebuild();
                    },
                  ),
              if (metal || stock) ...[
                if (metal)
                  pick(
                    f,
                    'weightUnit',
                    'Weight unit',
                    _weightUnits,
                    (_) => rebuild(),
                  ),
                input(
                  f,
                  'quantity',
                  cryptoPricing
                      ? 'Units'
                      : stock
                      ? 'Shares'
                      : "Weight · ${f['weightUnit']}",
                  numeric: true,
                  check: metal ? _shareError : null,
                  changed: (_) => rebuild(),
                ),
                if (track) ...[
                  if (metal)
                    Text(
                      data['egxConfigured'] == false
                          ? 'Egyptian metal prices need a free EGX MCP key on the server. Enter a fallback per gram to include this holding in your total.'
                          : 'Dealer prices may be delayed. A fallback per gram is used for liquidation when a quote is missing.',
                      style: data['egxConfigured'] == false
                          ? TextStyle(color: amber)
                          : muted,
                    )
                  else if (cryptoPricing)
                    Text(
                      data['krakenDaily'] == true
                          ? 'Uses the last completed UTC day on Kraken. Your fallback applies when no quote is available.'
                          : 'Daily updates are off. Any saved Kraken close will still apply before your fallback.',
                      style: muted,
                    )
                  else if (f['market'] == 'EGX' &&
                      data['egxConfigured'] == false)
                    Text(
                      'EGX tracking needs a free EGX MCP key on the server. Enter a fallback price to include these shares in your totals until quotes arrive.',
                      style: TextStyle(color: amber),
                    )
                  else
                    Text(
                      'Prices may be delayed. An optional fallback sets the price per share when a quote is unavailable.',
                      style: muted,
                    ),
                  gap(),
                ],
                if (spot)
                  KeyedSubtree(
                    key: ValueKey('spot-$unit'),
                    child: input(
                      f,
                      'spotPrice',
                      'Pure troy ounce · $unit',
                      numeric: true,
                      check: _shareError,
                      changed: (_) => rebuild(),
                    ),
                  )
                else
                  KeyedSubtree(
                    key: ValueKey(
                      cryptoPricing
                          ? 'crypto-price-${f['ticker']}'
                          : 'price-$unit-$grade',
                    ),
                    child: input(
                      f,
                      'price',
                      track
                          ? metal
                                ? 'Fallback per gram · $unit'
                                : 'Fallback price · $unit'
                          : 'Price per ${stock ? 'share' : 'gram at this purity'} · $unit',
                      numeric: true,
                      optional: track,
                      check: metal ? _shareError : null,
                      changed: (_) => rebuild(),
                    ),
                  ),
                KeyedSubtree(
                  key: ValueKey('cost-$unit'),
                  child: input(
                    f,
                    'cost',
                    'Original cost · $unit',
                    numeric: true,
                    optional: true,
                    check: metal ? (v) => _chargeError(v, unit) : null,
                    changed: metal ? (_) => rebuild() : null,
                  ),
                ),
                if (metal)
                  ..._metalInputs(context, f, rebuild, quote, grade)
                else if (!track ||
                    quote?['price'] != null ||
                    _amount(f['price']).positive)
                  pair(
                    track && quote?['price'] == null
                        ? 'Fallback value'
                        : 'Current value',
                    money(
                      _amount(f['quantity']) *
                          _amount(quote?['price'] ?? f['price']),
                      unit,
                    ),
                    color: mint,
                  )
                else
                  Text(
                    'The holding counts toward net worth once a price is available.',
                    style: muted,
                  ),
              ],
              if (goal) ...[
                pick(f, 'goalArt', 'Illustration', {
                  for (final key in _goalArtwork.keys) key: titleCase(key),
                }, (_) => rebuild()),
                input(
                  f,
                  'saved',
                  'Already saved · $unit',
                  numeric: true,
                  changed: (_) => rebuild(),
                ),
                Text(
                  'Changes to this amount are dated allocations. They never transfer money or change net worth.',
                  style: muted,
                ),
                if (existing != null)
                  pair(
                    'Allocation change',
                    money(
                      _amount(f['saved']) - _amount(existing['saved']),
                      unit,
                    ),
                  ),
              ],
              if (cert) ...[
                input(
                  f,
                  'rate',
                  'Interest rate (%)',
                  numeric: true,
                  changed: (_) => rebuild(),
                ),
                pick(f, 'basis', 'Rate basis', {
                  'annual': 'Annual',
                  'monthly': 'Monthly',
                }, (_) => rebuild()),
              ],
              if (cert || recurring)
                pick(f, 'frequency', cert ? 'Interest payout' : 'Repeat', {
                  if (!cert) 'weekly': 'Weekly',
                  'monthly': 'Monthly',
                  'annual': 'Annually',
                }, (_) => rebuild()),
              if (cert)
                pair('Estimated payout', money(periodic, unit), color: mint),
              if (activity || holdings.contains(kind) || recurring)
                dateInput(
                  context,
                  f,
                  'date',
                  cert
                      ? 'Start date'
                      : metal
                      ? 'Purchase date'
                      : recurring
                      ? 'First due'
                      : 'Date',
                  rebuild,
                ),
              if (goal || cert || recurring)
                dateInput(
                  context,
                  f,
                  'endDate',
                  cert
                      ? 'Maturity date'
                      : goal
                      ? 'Target date (optional)'
                      : 'End date (optional)',
                  rebuild,
                  optional: !cert,
                ),
              if (recurring) ..._reminderInputs(f, rebuild),
              if (cert || recurring)
                Material(
                  type: MaterialType.transparency,
                  child: SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    value: f['paused'] == true,
                    onChanged: (v) {
                      f['paused'] = v;
                      rebuild();
                    },
                    title: Text(_t('Paused')),
                    subtitle: const Text(
                      'Active schedules post due entries automatically.',
                    ),
                  ),
                ),
              input(f, 'note', 'Notes (optional)', lines: 2, optional: true),
            ]),
          ),
          section(_t('Privacy & files'), [
            ...access(f, rebuild),
            if ((activity || holdings.contains(kind)) &&
                visibleDocs.isNotEmpty) ...[
              pick(
                f,
                'documentId',
                'Attachment',
                {'': 'None', for (final d in visibleDocs) d['id']: d['name']},
                (_) => rebuild(),
                optional: true,
              ),
              if ((f['documentId'] ?? '') != '')
                Text(
                  'Anyone with access to this entry can read its attachment.',
                  style: muted,
                ),
            ],
          ]),
        ];
      },
      (f) async {
        if (order != null &&
            ['buy', 'existing'].contains(f.remove('stockMode'))) {
          return order.submit();
        }
        if (purchase != null && f.remove('certificateMode') == 'funded') {
          return purchase.submit();
        }
        if (account) {
          f.remove('hasHistory');
          f.remove('archived');
          if ((f['date'] ?? '').toString().compareTo(day()) > 0) {
            throw const ApiFailure('Choose today or an earlier opening date.');
          }
          final order = f['displayOrder']?.toString() ?? '';
          if (order.isEmpty) {
            f.remove('displayOrder');
          } else {
            f['displayOrder'] = int.parse(order);
          }
          if (f['subtype'] != 'liability') {
            f.remove('creditLimit');
          } else if (_amount(f['amount']).positive) {
            throw const ApiFailure(
              'A liability cannot have a positive opening balance.',
            );
          } else if (_amount(f['creditLimit']).positive &&
              (_amount(f['creditLimit']) + _amount(f['amount'])).negative) {
            throw const ApiFailure(
              'The opening debt exceeds the credit limit.',
            );
          }
        }
        if (budget) {
          final threshold = int.tryParse('${f['threshold']}');
          if (threshold == null || threshold < 1 || threshold > 100) {
            throw const ApiFailure(
              'Use a warning percentage between 1 and 100.',
            );
          }
          f['threshold'] = threshold;
          if (f['rollover'] != 'none' && (f['startMonth'] ?? '') == '') {
            throw const ApiFailure('Choose a first month for rollover.');
          }
        }
        if (activity && f['tags'] is String) {
          f['tags'] = _tags(f['tags']);
        }
        if (recurring) {
          _reminderPayload(f);
        }
        if (metal) {
          _metalPayload(f);
        }
        if (trackedStock(f)) {
          f['ticker'] = stockSymbol(f);
        }
        if (transfer && f['accountId'] == f['toId']) {
          throw const ApiFailure('Choose different accounts.');
        }
        if (transfer &&
            record(f['accountId'])?['currency'] ==
                record(f['toId'])?['currency']) {
          f['toAmount'] = f['amount'];
        }
        f.remove('nextDate');
        if (privatePlan && f['visibility'] == 'private') {
          queuedPlan = await postOrQueue(privatePlanBody(f), key);
        } else if (id == null) {
          await api.post('records', f, key: key);
        } else {
          await api.request('records/$id', method: 'PUT', body: f);
        }
      },
      button: purchase == null ? 'Save' : 'Continue',
      checkpoint: order == null
          ? null
          : (values) {
              if (values['stockMode'] != 'tracked') {
                unawaited(order.draft.keep(Json.of(order.form)));
              }
            },
      draftKey: activity && existing == null && initial['documentId'] == null
          ? key
          : null,
    );
    if (saved && mounted && queuedPlan) {
      notice(
        context,
        _t('Saved on this device. Review pending changes in Journal.'),
      );
    }
    if (saved && mounted && order?.id != null && order!.current()) {
      final opened = record(order.id);
      if (opened != null && _equity(opened)) {
        await positionDetails(opened);
      } else {
        notice(context, 'Purchase recorded. Check My view for the position.');
      }
    }
    if (saved && mounted && purchase?.id != null && purchase!.current()) {
      final opened = record(purchase.id);
      if (opened != null && _funded(opened)) {
        await certificateDetails(opened);
      } else {
        notice(context, 'Certificate saved. Check My view for its details.');
      }
    }
  }

  Future<void> changeNext(Json r, String action) async {
    if (!owns(r) ||
        masked ||
        archived(r) ||
        r['kind'] != 'recurring' ||
        (r['nextDate'] ?? '') == '' ||
        (r['paused'] == true && action != 'reset')) {
      return;
    }
    final date = humanDay(r['nextDate']);
    final regular = "${r['currency']} ${r['amount']}";
    final key = requestKey();
    bool queued = false;
    Future<void> finish() async {
      if (!sessionActive) {
        return;
      }
      if (queued) {
        notice(
          context,
          _t(
            'Payment change pending. The original payment can still post. Check Journal.',
          ),
        );
      } else {
        await reload();
      }
    }

    Future<void> save([String? amount]) async {
      try {
        queued = await savePaymentChange(
          r,
          r['version'],
          r['nextDate'],
          action,
          amount,
          key,
        );
      } on ApiFailure catch (e) {
        if (mounted && e.code == 409) {
          await reload();
        }
        rethrow;
      }
    }

    if (action == 'amount') {
      final account = record(r['accountId']);
      final limit = _amount(account?['creditLimit']);
      final room = limit + _amount(data['balances']?[r['accountId']]);
      final limited =
          r['blocked'] == true &&
          r['subtype'] == 'expense' &&
          limit.positive &&
          data['balances']?[r['accountId']] != null;
      final saved = await edit(
        'Change next amount',
        {'amount': r['exceptionAmount'] ?? ''},
        (context, f, rebuild) => [
          section(r['name'], [
            pair('Only on', date),
            pair('Regular amount', regular),
            if (_hasNextChange(r)) pair('Currently', _nextAmount(r)),
            if (limited)
              pair(
                _t('Available credit'),
                money(room, r['currency']),
                color: amber,
              ),
            gap(),
            input(
              f,
              'amount',
              "One-time amount · ${r['currency']}",
              numeric: true,
              check: (v) =>
                  _amountError(v, r['currency']) ??
                  (limited && (_amount(v) - room).positive
                      ? 'Exceeds the current credit limit'
                      : null),
            ),
            Text('Later payments keep the regular amount.', style: muted),
          ]),
        ],
        (f) => save(f['amount']),
        button: 'Save amount',
        reloadOnSave: false,
      );
      if (saved) {
        await finish();
      }
      return;
    }
    final skip = action == 'skip';
    if (!await confirm(
          context,
          skip ? 'Skip $date?' : 'Restore $date?',
          skip
              ? "${r['name']} · ${_nextAmount(r)}\nLater payments keep their schedule."
              : "${r['name']} will use the regular amount of $regular.${r['paused'] == true ? ' The schedule will stay paused.' : ''}",
          proceed: skip ? 'Skip' : 'Restore',
        ) ||
        !mounted) {
      return;
    }
    await run(() async {
      await save();
      await finish();
    });
  }

  List<Widget> nextPayment(Json r) {
    final next = (r['nextDate'] ?? '') != '';
    return [
      pair(
        'Regular amount',
        masked ? '••••' : "${r['currency']} ${r['amount']}",
      ),
      if (r['paused'] == true) pair(_t('Status'), 'Paused'),
      if ((r['timeZone'] ?? '') != '') pair(_t('Time zone'), r['timeZone']),
      if (r['reminderEnabled'] == true && !masked && owns(r))
        pair('Reminder', "${r['reminderDays'] ?? 0} days before"),
      if (!masked && (r['futureDate'] ?? '') != '')
        pair(
          "From ${humanDay(r['futureDate'])}",
          money(r['futureAmount'], r['currency']),
        ),
      if (r['blocked'] == true)
        Text(
          'Credit limit reached. This payment is pending. Reduce the amount, skip it or repay the account.',
          style: TextStyle(color: amber),
        ),
      if (!next) pair(_t('Status'), 'Complete'),
      if (next)
        pair(
          humanDay(r['nextDate']),
          masked ? '••••' : _nextAmount(r),
          color: _hasNextChange(r) ? amber : mint,
        ),
      if (owns(r) && !masked && !archived(r) && next) ...[
        TextButton.icon(
          onPressed: closeThen(() => scheduleCalendar(r)),
          icon: const Icon(Icons.date_range),
          label: Text(_t('Payment calendar')),
        ),
        if (r['paused'] != true) ...[
          gap(8),
          OutlinedButton(
            onPressed: closeThen(() => changeNext(r, 'amount')),
            child: const Text('Change next amount'),
          ),
          if (!_skipsNext(r))
            TextButton(
              onPressed: closeThen(() => changeNext(r, 'skip')),
              child: const Text('Skip once'),
            ),
        ],
        if (_hasNextChange(r))
          TextButton(
            onPressed: closeThen(() => changeNext(r, 'reset')),
            child: const Text('Reset one-time change'),
          ),
      ],
      const Divider(),
    ];
  }

  Future<void> archiveAccount(Json r) async {
    if (r['kind'] != 'account' || !owns(r) || masked) {
      return;
    }
    final restore = r['archived'] == true;
    final verb = restore ? 'Restore' : 'Archive';
    final approved = await confirm(
      context,
      '$verb ${r['name']}?',
      restore ? 'This account will be available for new transactions again.' : 'History stays available. Bring the balance to zero and close any schedules or future transactions before archiving.',
      proceed: verb,
    );
    if (!approved || !mounted) {
      return;
    }
    await run(() async {
      await api.request(
        _finance("accounts/${r['id']}/archive"),
        method: 'PUT',
        body: {'version': r['version'], 'archived': !restore},
      );
      if (mounted) {
        await reload();
      }
    });
  }

  Future<void> details(Json r, {Json? progress}) {
    if (_equity(r) && (r['kind'] == 'stock' || _isMetal(r))) {
      return positionDetails(r);
    }
    if (_funded(r) && r['kind'] == 'certificate') {
      return certificateDetails(r);
    }
    return recordSheet(r, progress: progress);
  }

  Future<void> recordSheet(Json r, {Json? progress}) => sheet(r['name'], [
    if (r['kind'] == 'recurring')
      ...nextPayment(r)
    else if (r['kind'] == 'budget')
      ...budgetDetails(r, progress ?? budgetFor(r))
    else if (baseValue(r) != null || trackedAsset(r))
      amountLabel(valueText(r)),
    if (!masked && _isMetal(r)) ...metalSummary(r, detailed: true),
    if (!masked && (_isMetal(r) || r['kind'] == 'stock')) ...[
      ...overrideSummary(r, detailed: true),
      if (owns(r))
        TextButton.icon(
          onPressed: closeThen(() => priceHistory(r)),
          icon: const Icon(Icons.price_change_outlined),
          label: Text(_t('Price overrides')),
        ),
    ],
    if (!masked && trackedAsset(r)) ...[
      gap(8),
      ...marketInfo(r, detailed: true),
      if (r['market'] != 'CRYPTO')
        TextButton.icon(
          onPressed: closeThen(
            () => navigate(
              'Markets',
              symbol: trackedMetal(r) ? r['purity'] : r['ticker'],
              venue: r['market'],
            ),
          ),
          icon: const Icon(Icons.candlestick_chart_outlined),
          label: Text(_t('Price history')),
        ),
      gap(8),
      if (trackedStock(r))
        pair(r['market'] == 'CRYPTO' ? 'Market' : 'Exchange', r['market']),
    ],
    if (r['kind'] == 'account') ...[
      if (r['archived'] == true) pair(_t('Status'), 'Archived', color: amber),
      pair(
        _t('Balance'),
        masked ? '••••' : money(data['balances']?[r['id']], r['currency']),
      ),
      if (!masked && r['creditLimit'] != null) ...[
        pair(_t('Credit limit'), money(r['creditLimit'], r['currency'])),
        pair(
          _t('Available credit'),
          money(
            _amount(r['creditLimit']) + _amount(data['balances']?[r['id']]),
            r['currency'],
          ),
        ),
      ],
    ],
    for (final field in const {
      'kind': 'Type',
      'subtype': 'Account or flow',
      'category': 'Category',
      'subcategory': 'Subcategory',
      'provider': 'Provider',
      'displayOrder': 'Display order',
      'date': 'Date',
      'endDate': 'End date',
      'nextDate': 'Next posting',
      'amount': 'Amount',
      'toAmount': 'Received',
      'saved': 'Saved',
      'currency': 'Currency',
      'rail': 'Payment method',
      'purity': 'Purity',
      'ticker': 'Symbol',
      'quantity': 'Quantity',
      'price': 'Unit price',
      'cost': 'Original cost',
      'rate': 'Interest (%)',
      'basis': 'Rate basis',
      'frequency': 'Frequency',
      'note': 'Notes',
    }.entries)
      if ((r[field.key] ?? '') != '' &&
          !(masked &&
              const {
                'amount',
                'toAmount',
                'saved',
                'quantity',
                'price',
                'cost',
                'rate',
                'note',
              }.contains(field.key)) &&
          !(r['kind'] == 'recurring' &&
              {'amount', 'nextDate'}.contains(field.key)))
        pair(
          _isMetal(r) && field.key == 'date'
              ? 'Purchase date'
              : _isMetal(r) && field.key == 'quantity'
              ? 'Weight (g)'
              : r['kind'] == 'account' && field.key == 'amount'
              ? 'Opening balance'
              : r['kind'] == 'account' && field.key == 'date'
              ? 'Opening date'
              : trackedAsset(r) && field.key == 'price'
              ? trackedMetal(r)
                    ? 'Fallback per gram'
                    : 'Fallback price'
              : r['market'] == 'CRYPTO' && field.key == 'quantity'
              ? 'Units'
              : trackedMetal(r) && field.key == 'quantity'
              ? 'Weight (g)'
              : field.value,
          field.key == 'kind'
              ? titleCase(_flowKind(r))
              : r[field.key].toString(),
        ),
    if (r['tags'] != null) pair('Tags', (r['tags'] as List).join(', ')),
    if ((r['accountId'] ?? '') != '') pair(_t('Account'), name(r['accountId'])),
    if ((r['toId'] ?? '') != '' && !_funded(r))
      pair(_t('Destination'), name(r['toId'])),
    pair(_t('Sharing'), audience(r)),
    if (!masked)
      for (final doc in documents.where((d) => d['id'] == r['documentId']))
        tile(
          Icons.download,
          doc['name'],
          'Save attachment',
          closeThen(() => saveDocument(doc)),
        ),
    if (_equity(r)) ...[
      gap(),
      Text(
        'This movement belongs to a stock position. Corrections are recorded through its trade history.',
        style: muted,
      ),
      if (!masked && record(r['sourceId'])?['kind'] == 'stock')
        TextButton(
          onPressed: closeThen(() => details(record(r['sourceId'])!)),
          child: const Text('View position'),
        ),
    ] else if (_funded(r)) ...[
      gap(),
      Text('This payment belongs to a funded certificate.', style: muted),
      if (!masked && record(r['sourceId'])?['kind'] == 'certificate')
        TextButton(
          onPressed: closeThen(() => details(record(r['sourceId'])!)),
          child: const Text('View certificate'),
        ),
    ] else if (_posted(r)) ...[
      gap(),
      Text(
        'This entry is posted. A reversal preserves the original transaction.',
        style: muted,
      ),
      if (owns(r))
        TextButton(
          onPressed: closeThen(() => navigate('Journal')),
          child: Text(_t('Open journal')),
        ),
    ] else if (owns(r) && masked)
      Text('Show amounts on Overview before editing.', style: muted)
    else if (owns(r) && archived(r)) ...[
      gap(),
      if (r['kind'] == 'account')
        actionButton(
          _t('Restore account'),
          Icons.unarchive_outlined,
          closeThen(() => archiveAccount(r)),
        )
      else
        Text('Restore the archived account to edit this entry.', style: muted),
    ] else if (owns(r)) ...[
      gap(),
      actionButton(
        r['kind'] == 'recurring' ? 'Edit entire schedule' : 'Edit',
        Icons.edit_outlined,
        closeThen(() => recordEditor(r['kind'], existing: r)),
      ),
      if (['recurring', 'certificate'].contains(r['kind']))
        TextButton(
          onPressed: closeThen(
            () => run(() async {
              await api.request(
                'records/${r['id']}',
                method: 'PUT',
                body: {...r, 'paused': r['paused'] != true},
              );
              await reload();
            }),
          ),
          child: Text(r['paused'] == true ? 'Resume' : 'Pause'),
        ),
      if (r['kind'] == 'account')
        OutlinedButton.icon(
          onPressed: closeThen(() => archiveAccount(r)),
          icon: const Icon(Icons.archive_outlined),
          label: Text(_t('Archive account')),
        ),
      if (r['kind'] != 'account' ||
          (r['hasHistory'] != true && !hasActivity(r)))
        TextButton(
          onPressed: closeThen(() => remove('records', r['id'], r['name'])),
          child: Text(_t('Remove'), style: TextStyle(color: coral)),
        ),
    ],
    if (r['kind'] == 'account') ...[
      gap(),
      Text('Recent activity', style: heading),
      for (final t in history.where((t) => _inAccount(t, r['id'])).take(8))
        pair(t['name'], valueText(t)),
      if (!masked)
        TextButton(
          onPressed: closeThen(() {
            navigate('Activity');
            updateView(() => accountFilter = r['id']);
          }),
          child: Text(_t('View account history')),
        ),
    ],
  ]);
  Future<void> remove(String type, String id, String name) async {
    if (type == 'records' && _posted({'id': id})) {
      return;
    }
    if (await confirm(
      context,
      'Remove $name?',
      'This will remove this item from your household.',
    )) {
      await run(() async {
        await api.request('$type/$id', method: 'DELETE');
        await reload();
      });
    }
  }

  bool _inAccount(Json r, String id) =>
      id.isEmpty ||
      r['accountId'] == id ||
      (r['kind'] == 'transfer' && r['toId'] == id);

  bool _matchesActivity(Json r, String search) {
    if (search.isEmpty) {
      return true;
    }
    final words = [
      r['name'],
      r['shop'],
      r['note'],
      r['category'],
      r['subcategory'],
      ...(r['tags'] as List? ?? []),
      r['rail'],
      r['currency'],
      _flowKind(r),
      record(r['accountId'])?['name'],
      if (r['kind'] == 'transfer') record(r['toId'])?['name'],
    ].whereType<String>().where((s) => s.isNotEmpty);
    return words.join(' ').toLowerCase().contains(search);
  }

  List<Widget> activity() {
    final search = query.trim().toLowerCase();
    final items = history
        .where(
          (r) =>
              (filter == 'All' || _flowKind(r) == filter) &&
              _inAccount(r, accountFilter) &&
              _matchesActivity(r, search),
        )
        .toList();
    return [
      TextField(
        onChanged: (v) => updateView(() => query = v),
        decoration: const InputDecoration(
          prefixIcon: Icon(Icons.search),
          hintText: 'Merchant, tag, category, account',
        ),
      ),
      gap(),
      pick(
        {'accountId': accountFilter},
        'accountId',
        'Account',
        accountOptions,
        (v) => updateView(() => accountFilter = v),
        optional: true,
      ),
      Wrap(
        spacing: 6,
        runSpacing: 3,
        children: [
          for (final k in [
            'All',
            ...transactions,
            'refund',
            'fee',
            'adjustment',
          ])
            ChoiceChip(
              showCheckmark: false,
              label: Text(titleCase(k)),
              selected: k == filter,
              onSelected: (_) => updateView(() => filter = k),
            ),
        ],
      ),
      gap(),
      section(
        '${items.length} entries',
        [
          if (items.isEmpty) empty('No matching entries.'),
          for (final r in items.take(limit)) ledgerRow(r),
          if (items.length > limit)
            TextButton(
              onPressed: () => updateView(() => limit += 60),
              child: const Text('Show more'),
            ),
        ],
        right: IconButton(
          tooltip: 'Export',
          onPressed: exportCsv,
          icon: const Icon(Icons.download),
        ),
      ),
    ];
  }

  List<Widget> accountList() => [
    section(_t('Net account balance'), [
      amountLabel(money(total(accounts), currency)),
      if (accounts.any((a) => baseValue(a) == null))
        Text('Some balances need exchange rates.', style: muted),
      gap(),
      actionButton(_t('Add account'), Icons.add, () => recordEditor('account')),
    ]),
    section(_t('Accounts'), [
      if (accounts.isEmpty)
        empty('Add your bank, mobile wallet or cash on hand.'),
      for (final a in accounts)
        tile(
          switch (a['subtype']) {
            'cash' => Icons.payments_outlined,
            'wallet' => Icons.smartphone,
            'savings' => Icons.savings_outlined,
            'asset' => Icons.category_outlined,
            'liability' => Icons.credit_card_outlined,
            _ => Icons.account_balance_outlined,
          },
          a['name'],
          [
            a['provider'] ?? titleCase(a['subtype']),
            audience(a),
            if (a['currency'] != currency)
              money(data['balances']?[a['id']], a['currency']),
          ].join(' · '),
          () => details(a),
          trailing: valueText(a),
          tint: a['subtype'] == 'liability' ? coral : blue,
        ),
    ]),
    if (allAccounts.any((a) => a['archived'] == true))
      section(_t('Archived accounts'), [
        for (final a in allAccounts.where((a) => a['archived'] == true))
          tile(
            Icons.archive_outlined,
            a['name'],
            "${a['currency']} · ${audience(a)}",
            () => details(a),
            tint: dim,
          ),
      ]),
    section(_t('Payments'), [
      tile(
        Icons.swap_horiz,
        _t('Transfer'),
        'Move money between two accounts',
        () => recordEditor('transfer'),
      ),
      tile(
        Icons.link,
        'InstaPay',
        'Add InstaPay as a payment method on your bank account.',
        () => sheet('Link a payment method', [
          if (mine.isEmpty) empty('Add a bank account first.'),
          for (final a in mine.where(
            (r) => const {'bank', 'savings'}.contains(r['subtype']),
          ))
            tile(
              Icons.account_balance_outlined,
              a['name'],
              'Edit payment method',
              closeThen(
                () => recordEditor(
                  'account',
                  existing: {...a, 'rail': 'InstaPay'},
                ),
              ),
            ),
        ]),
      ),
      tile(
        Icons.currency_exchange,
        _t('Exchange rates'),
        currency,
        () => navigate('Exchange rates'),
      ),
    ]),
  ];
  List<Widget> investments() => [
    section(_t('Portfolio value'), [
      amountLabel(money(total(portfolio), currency)),
      gap(),
      if (portfolio.any((r) => baseValue(r) == null)) ...[
        Text(
          'Holdings missing prices or exchange rates are excluded.',
          style: TextStyle(color: amber),
        ),
        gap(),
      ],
      actionButton(_t('Add investment'), Icons.add, () => addMenu(asset: true)),
    ]),
    section(_t('Holdings'), [
      if (portfolio.isEmpty)
        empty('Add gold, silver, shares or a deposit certificate.'),
      for (final r in portfolio)
        if (trackedAsset(r) || _isMetal(r) || activeOverride(r) != null)
          trackedHolding(r)
        else
          tile(
            kinds[r['kind']]!.$2,
            r['name'],
            switch (r['kind']) {
              'certificate' when _funded(r) =>
                "${r['provider']} · ${r['paused'] == true
                    ? 'Paused'
                    : _amount(r['amount']).isZero
                    ? 'Closed'
                    : 'Funded'}",
              'certificate' =>
                'Tracked · ${r['rate']}% ${r['basis']} · ${r['frequency']} payouts',
              'stock' => '${r['quantity']} shares · ${r['ticker']}',
              _ => '${r['quantity']} g · ${r['purity']}',
            },
            () => details(r),
            trailing: valueText(r),
            tint: kinds[r['kind']]!.$3,
          ),
    ]),
    section(_t('Valuation'), [
      Text(
        'Each metal uses its selected liquidation or reference value. Stock and metal prices may be delayed. Totals use your household’s latest exchange rates.',
        style: muted,
      ),
      tile(
        Icons.currency_exchange,
        _t('Exchange rates'),
        currency,
        () => navigate('Exchange rates'),
      ),
    ]),
  ];
  List<Json> get upcoming =>
      records
          .where(
            (r) =>
                ['certificate', 'recurring'].contains(r['kind']) &&
                r['paused'] != true &&
                !_skipsNext(r) &&
                (r['nextDate'] ?? '') != '',
          )
          .toList()
        ..sort((a, b) => a['nextDate'].compareTo(b['nextDate']));
  Widget scheduleRow(Json r) {
    final status = [
      if (r['blocked'] == true) 'Credit limit reached',
      if (r['paused'] == true) 'Paused',
      if ((r['nextDate'] ?? '') == '') 'Complete' else humanDay(r['nextDate']),
      if (_hasNextChange(r) && !_skipsNext(r)) 'One-time amount',
      name(r['accountId']),
    ];
    return tile(
      Icons.event_repeat_outlined,
      r['name'],
      status.join(' · '),
      () => details(r),
      tint: r['subtype'] == 'expense' ? amber : mint,
      trailing: masked
          ? '••••'
          : _funded(r)
          ? money(r['amount'], r['currency'])
          : r['kind'] == 'certificate'
          ? '${r['rate']}%'
          : _nextAmount(r),
    );
  }

  List<Widget> plan(String kind) {
    final items = ofKind(kind);
    return [
      actionButton(
        'Add ${kinds[kind]!.$1.toLowerCase()}',
        Icons.add,
        () => recordEditor(kind),
      ),
      gap(),
      if (items.isEmpty) empty('Your ${page.toLowerCase()} will appear here.'),
      if (kind == 'recurring')
        section('All schedules', [
          ...items.map(scheduleRow),
          ...ofKind('certificate').map(scheduleRow),
        ])
      else
        for (final r in items) goalCard(r),
    ];
  }

  Widget goalCard(Json r) {
    final current = _amount(r['saved']);
    final target = _amount(r['amount']);
    final difference = current - target;
    return section(
      r['name'],
      [
        if (!masked && _goalArtwork[r['goalArt']] != null)
          Align(
            alignment: Alignment.centerLeft,
            child: CircleAvatar(
              backgroundColor: mint.withValues(alpha: .12),
              child: Icon(_goalArtwork[r['goalArt']], color: mint),
            ),
          ),
        Text('Target · ${humanDay(r['endDate'])}', style: muted),
        gap(),
        if (masked)
          Text('••••', style: labelStyle)
        else ...[
          LinearProgressIndicator(
            borderRadius: BorderRadius.circular(8),
            minHeight: 9,
            value: current.progress(target),
            color: mint,
          ),
          pair(_t('Saved'), money(current, currency)),
          ...goalProgress(r, current, target),
          pair('Target', money(target, currency)),
          pair(
            difference.positive ? 'Over target' : 'Remaining',
            money(difference.abs(), currency),
          ),
        ],
      ],
      right: IconButton(
        tooltip: 'Details',
        icon: const Icon(Icons.chevron_right),
        onPressed: () => details(r),
      ),
    );
  }
}
