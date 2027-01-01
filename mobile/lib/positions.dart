part of 'main.dart';

bool _equity(Json r) =>
    r['id'].toString().startsWith('equity_') ||
    ((r['kind'] == 'stock' || _isMetal(r)) && r['subtype'] == 'brokerage');
bool _closedPosition(Json r) =>
    _equity(r) &&
    (r['kind'] == 'stock' || _isMetal(r)) &&
    _amount(r['quantity']).isZero;

const _tradeNames = {
  'buy': 'Buy shares',
  'sell': 'Sell shares',
  'dividend': 'Record dividend',
  'split': 'Stock split',
  'reverse': 'Reverse last event',
};

String? _shareError(String raw) {
  if (!RegExp(r'^\d+(?:\.\d{1,8})?$').hasMatch(raw.trim()) ||
      !_amount(raw).positive) {
    return 'Enter a positive value with up to 8 decimal places';
  }
  return null;
}

String? _ratioError(String raw) =>
    RegExp(r'^\d+$').hasMatch(raw.trim()) && _amount(raw).positive
    ? null
    : 'Enter a positive whole number';

String? _tickerError(Json form) {
  final symbol = stockSymbol(form);
  if (form['market'] == 'EGX') {
    return RegExp(r'^[A-Z0-9]{1,12}$').hasMatch(symbol)
        ? null
        : 'Use an EGX ticker such as COMI';
  }
  return RegExp(r'^[A-Z]{1,6}(\.[A-Z])?$').hasMatch(symbol)
      ? null
      : 'Use a US ticker such as AAPL or BRK.B';
}

// The broker settles trades in the account currency. Keep fractional shares
// and unit prices exact through multiplication and round only the gross cash.
_Amount _tradeCash(String kind, Json f, String code, {Json? original}) {
  final gross = _amount(
    (_amount(f['quantity']) * _amount(f['price'])).decimal(_digits(code)),
  );
  final fee = _amount(f['commission']);
  return switch (kind) {
    'buy' =>
      f['existing'] == true
          ? _Amount.zero
          : -gross - fee - _amount(f['workmanship']),
    'sell' => gross - fee,
    'dividend' => _amount(f['amount']) - fee,
    'split' => _amount(f['amount']),
    _ => -_amount(original?['cash']),
  };
}

List<Widget> _tradeFields(
  BuildContext context,
  Json f,
  VoidCallback rebuild, {
  required String kind,
  required String code,
  required dynamic balance,
  Json? position,
  Json? original,
}) {
  final metal = _isMetal(position ?? f);
  final pieces = metal && f.containsKey('pieces');
  if (pieces) {
    f['quantity'] = (_amount(f['pieces']) * _amount(f['gramsPerPiece']))
        .decimal(8);
  }
  final trade = kind == 'buy' || kind == 'sell';
  final reversal = kind == 'reverse';
  final split = kind == 'split';
  final cash = _tradeCash(kind, f, code, original: original);
  final after = _amount(balance) + cash;
  return [
    if (reversal) ...[
      pair(
        'Event to reverse',
        "${titleCase(original!['kind'])} · ${humanDay(original['date'])}",
      ),
      Text(
        'A new event dated today restores the previous lots and offsets the cash movement. The original remains visible.',
        style: muted,
      ),
      gap(),
    ] else
      dateInput(
        context,
        f,
        'date',
        trade ? 'Trade date' : 'Effective date',
        rebuild,
      ),
    if (trade) ...[
      if (kind == 'sell') ...[
        pair(metal ? 'Grams held' : 'Shares held', "${position!['quantity']}"),
        Text(
          'The oldest lots are sold first. Their cost includes purchase fees.',
          style: muted,
        ),
        gap(),
      ],
      if (metal)
        SwitchListTile.adaptive(
          contentPadding: EdgeInsets.zero,
          title: const Text('Count by piece'),
          value: pieces,
          onChanged: (v) {
            f.remove('quantity');
            f.remove('gramsPerPiece');
            f.remove('pieces');
            if (v) {
              f['pieces'] = '1';
            }
            rebuild();
          },
        ),
      if (pieces) ...[
        input(
          f,
          'pieces',
          'Number of pieces',
          keyboard: TextInputType.number,
          check: _ratioError,
          changed: (_) => rebuild(),
        ),
        input(
          f,
          'gramsPerPiece',
          'Grams per piece',
          numeric: true,
          check: _shareError,
          changed: (_) => rebuild(),
        ),
        pair('Total grams', f['quantity']),
      ] else
        KeyedSubtree(
          key: ValueKey('trade-quantity-$kind'),
          child: input(
            f,
            'quantity',
            metal ? 'Grams' : 'Shares',
            numeric: true,
            check: _shareError,
            changed: (_) => rebuild(),
          ),
        ),
      input(
        f,
        'price',
        metal
            ? 'Price per gram for this grade · $code'
            : 'Trade price per share · $code',
        numeric: true,
        check: _shareError,
        changed: (_) => rebuild(),
      ),
    ],
    if (split) ...[
      input(
        f,
        'numerator',
        'New shares',
        keyboard: TextInputType.number,
        check: _ratioError,
      ),
      input(
        f,
        'denominator',
        'Old shares',
        keyboard: TextInputType.number,
        check: _ratioError,
      ),
      Text(
        'For a 2-for-1 split enter 2 new shares and 1 old share. The remaining cost stays the same.',
        style: muted,
      ),
      gap(),
    ],
    if (split || kind == 'dividend')
      input(
        f,
        'amount',
        split ? 'Cash component · $code (optional)' : 'Gross dividend · $code',
        numeric: true,
        optional: split,
        check: (v) => split ? _chargeError(v, code) : _amountError(v, code),
        changed: (_) => rebuild(),
      ),
    if (metal && kind == 'buy')
      input(
        f,
        'workmanship',
        'Total workmanship or premium · $code (optional)',
        numeric: true,
        optional: true,
        check: (v) => _chargeError(v, code),
        changed: (_) => rebuild(),
      ),
    if (trade || kind == 'dividend')
      input(
        f,
        'commission',
        kind == 'dividend'
            ? 'Tax and fees · $code (optional)'
            : metal
            ? 'Fees · $code (optional)'
            : 'Commission · $code (optional)',
        numeric: true,
        optional: true,
        check: (v) => _chargeError(v, code),
        changed: (_) => rebuild(),
      ),
    if (trade) ...[
      pair(
        metal ? 'Grams after' : 'Shares after',
        (_amount(position?['quantity']) +
                (kind == 'buy'
                    ? _amount(f['quantity'])
                    : -_amount(f['quantity'])))
            .decimal(8),
      ),
      if (kind == 'buy')
        pair(
          'Total cost after',
          money(
            _amount(position?['cost']) -
                _tradeCash('buy', {...f, 'existing': false}, code),
            code,
          ),
        ),
    ],
    if (balance != null) pair('Cash balance', money(balance, code)),
    pair(
      'Cash movement',
      money(cash, code),
      color: cash.negative ? amber : mint,
    ),
    if (balance != null)
      pair(
        'Balance after',
        money(after, code),
        color: after.negative ? coral : fg,
      ),
    gap(),
    input(
      f,
      'note',
      reversal ? 'Reason for reversal' : 'Notes (optional)',
      optional: !reversal,
      lines: 2,
    ),
  ];
}

void _validateTrade(
  String kind,
  Json form,
  Json account,
  dynamic balance, {
  Json? position,
  Json? original,
  String? lastDate,
}) {
  final String date = form['date'] ?? '';
  final String code = account['currency'];
  if (date.isEmpty ||
      date.compareTo(day()) > 0 ||
      date.compareTo(account['date'] ?? '') < 0 ||
      date.compareTo(lastDate ?? '') < 0) {
    throw const ApiFailure(
      'Choose a date through today and on or after the account opening and latest event.',
    );
  }
  if (kind == 'reverse' &&
      ((form['note'] ?? '').trim().isEmpty || original == null)) {
    throw const ApiFailure('Explain why the last event needs a reversal.');
  }
  if (kind == 'buy' || kind == 'sell') {
    for (final field in ['quantity', 'price']) {
      final error = _shareError(form[field] ?? '');
      if (error != null) {
        throw ApiFailure('${titleCase(field)} · $error');
      }
    }
    if (kind == 'sell' &&
        (_amount(form['quantity']) - _amount(position?['quantity'])).positive) {
      throw const ApiFailure('You cannot sell more than you hold.');
    }
  }
  if (kind == 'split' &&
      (_ratioError(form['numerator'] ?? '') != null ||
          _ratioError(form['denominator'] ?? '') != null)) {
    throw const ApiFailure(
      'Enter the number of new and old shares as positive whole numbers.',
    );
  }
  if (kind == 'dividend' && _amountError(form['amount'] ?? '', code) != null) {
    throw ApiFailure('Enter a positive gross dividend in $code.');
  }
  for (final field in ['commission', 'workmanship', 'amount']) {
    final text = form[field] ?? '';
    if (text != '' && _chargeError(text, code) != null) {
      throw ApiFailure('Check ${field.toLowerCase()} in $code.');
    }
  }
  final cash = _tradeCash(kind, form, code, original: original);
  if ((kind == 'sell' || kind == 'dividend') && cash.negative) {
    throw const ApiFailure('Fees cannot exceed gross proceeds.');
  }
  if (cash.negative && balance != null && (_amount(balance) + cash).negative) {
    throw const ApiFailure('This movement would overdraw the cash account.');
  }
}

String _tradeTitle(String action, Json position) =>
    _isMetal(position) && ['buy', 'sell'].contains(action)
    ? '${titleCase(action)} ${position['kind']}'
    : _tradeNames[action]!;
// Match the server's FIFO rule including cent rounding for the one partial lot.
List<String> _salePreview(Json order, List<Json> lots, String code) {
  var balance = _amount(order['quantity']), basis = _Amount.zero;
  final detail = <String>[];
  if (!balance.positive) {
    return [];
  }
  for (final lot in lots) {
    final available = _amount(lot['quantity']), cost = _amount(lot['cost']);
    if (!available.positive) {
      continue;
    }
    final partial = (available - balance).positive;
    final quantity = partial ? balance : available;
    final allocated = partial
        ? _amount((cost * quantity / available).decimal(_digits(code)))
        : cost;
    basis = basis + allocated;
    balance = balance - quantity;
    if (detail.length < 5) {
      detail.add(
        '${humanDay(lot['date'])} · ${quantity.decimal(6)} · ${money(allocated, code)}',
      );
    }
    if (!balance.positive) {
      break;
    }
  }
  if (balance.positive) {
    return ['Cost unavailable. Refresh the position before selling.'];
  }
  return [
    'FIFO cost · ${money(basis, code)}',
    'Remaining cost · ${money(lots.fold<_Amount>(_Amount.zero, (a, r) => a + _amount(r['cost'])) - basis, code)}',
    'Estimated realized gain · ${money(_tradeCash("sell", order, code) - basis, code)}',
    'Oldest lots first · up to five shown\n${detail.join("\n")}',
  ];
}

Future<bool> _confirmTrade(
  BuildContext context,
  String kind,
  Json form,
  Json account,
  Json position, {
  Json? original,
  List<Json> lots = const [],
}) {
  final String code = account['currency'];
  return confirm(
    context,
    form['existing'] == true
        ? "Record opening lot?"
        : "${_tradeTitle(kind, position)}?",
    [
      if (_isMetal(position))
        "${position['name']} · ${position['form'] ?? position['provider']} · ${position['purity']}"
      else
        "${position['name']} · ${position['ticker']} · ${position['market']}",
      humanDay(form['date']),
      if (kind == 'buy' || kind == 'sell')
        if (_isMetal(position))
          "${form['quantity']} g at $code ${form['price']} per gram"
        else
          "${form['quantity']} shares at $code ${form['price']} each",
      if (kind == 'sell') ..._salePreview(form, lots, code),
      if (kind == 'dividend') 'Gross dividend · ${money(form['amount'], code)}',
      if (kind == 'split')
        "${form['numerator']} new shares for every ${form['denominator']} old shares",
      if (_amount(form['workmanship']).positive)
        'Workmanship · ${money(form['workmanship'], code)}',
      if (_amount(form['commission']).positive)
        'Fees · ${money(form['commission'], code)}',
      if (kind == 'reverse')
        "Undo ${original!['kind']} on ${humanDay(original['date'])}. ${form['note']}",
      "${account['name']} · ${money(_tradeCash(kind, form, code, original: original), code)}",
      'This records a transaction in your ledger. No order is sent to a broker.',
    ].join('\n\n'),
    proceed: kind == 'reverse' ? 'Record reversal' : 'Record transaction',
  );
}

// Keep unposted investment details in the OS vault only. A retry of the
// same reviewed order must use the original idempotency key, even on restart.
class _InvestmentDraft {
  _InvestmentDraft(this.home, String type, this.keys)
    : guard = home.scopeGuard(),
      slot = sha256
          .convert(
            utf8.encode(
              jsonEncode([home.api.origin, home.me['id'], home.scope, type]),
            ),
          )
          .toString();
  final _DashboardState home;
  final String slot;
  final Map<String, String> keys;
  final bool Function() guard;
  bool get allowed => guard() && !home.masked;
  Future<void> _vault(Future<void> Function(Json) fn) async {
    try {
      await home.api.exclusiveStorage(() async {
        const key = LedgerApi.investmentDraftsKey;
        final text = await LedgerApi.storage.read(key: key);
        final Json all = text == null ? {} : jsonDecode(text);
        if (allowed) {
          await fn(all);
        }
      });
    } catch (_) {
      if (allowed && home.mounted) {
        notice(
          home.context,
          'Could not access the secure draft on this device.',
        );
      }
    }
  }

  Future<Json?> resume() async {
    Json? old;
    await _vault((all) async {
      old = all[slot];
    });
    if (!allowed || old == null || !home.mounted) {
      return null;
    }
    if (!await confirm(
      home.context,
      'Resume your investment entry?',
      'Review the saved details and current balance before posting.',
      proceed: 'Resume',
    )) {
      return null;
    }
    if (!allowed) {
      return null;
    }
    keys.addAll(Map<String, String>.from(old!['keys'] ?? {}));
    return Json.of(old!['form']);
  }

  Future<void> keep(Json? form) => _vault((all) async {
    all.remove(slot);
    if (form != null) {
      all[slot] = {'form': form, 'keys': keys};
    }
    await LedgerApi.storage.write(
      key: LedgerApi.investmentDraftsKey,
      value: jsonEncode(all),
    );
  });
}

class _StockOrder {
  _StockOrder(this.home) : current = home.scopeGuard();
  late final _InvestmentDraft draft = _InvestmentDraft(
    home,
    'open-${form["kind"] ?? "stock"}',
    keys,
  );
  final _DashboardState home;
  final bool Function() current;
  final keys = <String, String>{};
  String? id;
  List<Json> eligible(String code) => home.mine
      .where((a) => a['subtype'] != 'liability' && a['currency'] == code)
      .toList();
  late final form = <String, dynamic>{
    'visibility': 'private',
    'market': eligible('EGP').isEmpty && eligible('USD').isNotEmpty
        ? 'US'
        : 'EGX',
    'date': day(),
  };

  Widget mode(Json draft, VoidCallback rebuild) => section('', [
    pick(draft, 'stockMode', 'How to record it', {
      'buy': 'Buy from account',
      'existing': 'Existing lot',
      'tracked': 'Track value only',
    }, (_) => rebuild()),
    Text(
      draft['stockMode'] == 'buy'
          ? 'Record a purchase paid from an account. Future trades will use this account and track lots in purchase order.'
          : draft['stockMode'] == 'existing'
          ? 'Record the opening quantity and original cost. The account is used only for future trades.'
          : 'Track value manually without cash movements or a trade history.',
      style: muted,
    ),
  ]);

  List<Widget> fields(BuildContext context, VoidCallback rebuild) {
    final f = form;
    final metal = _isMetal(f);
    final currencies = {
      'EGP',
      'USD',
      for (final a in home.mine)
        if (a['subtype'] != 'liability') a['currency'] as String,
    };
    if (metal) {
      f['metalCurrency'] ??=
          currencies.where((c) => eligible(c).isNotEmpty).firstOrNull ?? 'EGP';
      currencies.add(f['metalCurrency']);
      f['market'] = f['metalCurrency'] == 'EGP' ? 'METALS' : 'GRADED';
    }
    final String code = metal
        ? f['metalCurrency']
        : f['market'] == 'US'
        ? 'USD'
        : 'EGP';
    final accounts = eligible(code);
    if (!accounts.any((a) => a['id'] == f['accountId'])) {
      f['accountId'] = accounts.firstOrNull?['id'];
      f['visibility'] = 'private';
      f.remove('memberId');
    }
    return [
      section('Position', [
        if (metal) ...[
          input(f, 'name', 'Position name'),
          pick(f, 'metalCurrency', 'Settlement currency', options(currencies), (
            _,
          ) {
            for (final field in [
              'price',
              'workmanship',
              'commission',
              'accountId',
              'memberId',
            ]) {
              f.remove(field);
            }
            f['visibility'] = 'private';
            rebuild();
          }),
          pick(f, 'form', 'Form', {
            for (final v in ['Bar', 'Coin', 'Jewellery', 'Other']) v: v,
          }, (_) => rebuild()),
          pick(f, 'purity', 'Grade', {
            for (final grade
                in f['kind'] == 'gold' ? ['18K', '21K', '24K'] : ['925', '999'])
              grade: grade,
          }, (_) => rebuild()),
          Text(
            code == 'EGP'
                ? 'Dealer prices are per gram of this grade. Estimated resale uses the dealer buy price. Workmanship and fees increase your cost only.'
                : 'Enter $code per gram of this grade. The latest recorded trade estimates value until you supply a new price. Workmanship and fees increase your cost only.',
            style: muted,
          ),
        ] else ...[
          input(f, 'name', 'Company name'),
          pick(
            f,
            'market',
            'Exchange',
            {'EGX': 'EGX · EGP', 'US': 'US · USD'},
            (_) {
              for (final field in [
                'ticker',
                'accountId',
                'memberId',
                'price',
                'quantity',
                'commission',
              ]) {
                f.remove(field);
              }
              f['visibility'] = 'private';
              rebuild();
            },
          ),
          KeyedSubtree(
            key: ValueKey('ticker-$code'),
            child: input(
              f,
              'ticker',
              'Stock ticker',
              hint: code == 'EGP' ? 'COMI' : 'AAPL',
              check: (_) => _tickerError(f),
            ),
          ),
        ],
        if (accounts.isNotEmpty)
          pick(
            f,
            'accountId',
            'Cash account',
            {for (final a in accounts) a['id']: "${a['name']} · $code"},
            (_) {
              f['visibility'] = 'private';
              f.remove('memberId');
              rebuild();
            },
          )
        else ...[
          Text(
            'Use an active $code account you own. Liability accounts cannot fund a trade.',
            style: muted,
          ),
          if (home.shared)
            Text('Switch to My view for private accounts.', style: muted)
          else
            TextButton.icon(
              icon: const Icon(Icons.add),
              label: Text('Add $code account'),
              onPressed: () async {
                await home.recordEditor('account', draft: {'currency': code});
                if (current() && context.mounted) {
                  rebuild();
                }
              },
            ),
        ],
      ]),
      if (accounts.isNotEmpty) ...[
        KeyedSubtree(
          key: ValueKey('buy-$code'),
          child: section(
            f['existing'] == true ? 'Opening lot' : 'First purchase',
            _tradeFields(
              context,
              f,
              rebuild,
              kind: 'buy',
              code: code,
              balance: home.data['balances']?[f['accountId']],
            ),
          ),
        ),
        section(_t('Privacy'), [
          ...home.access(f, rebuild),
          Text(
            'The same sharing applies to this position and all its trades.',
            style: muted,
          ),
        ]),
      ],
    ];
  }

  Future<void> submit() async {
    if (!current() || home.masked) {
      return;
    }
    final body = Json.of(form)..removeWhere((_, v) => v == null || v == '');
    final account = eligible(
      body['metalCurrency'] ?? (body['market'] == 'US' ? 'USD' : 'EGP'),
    ).where((a) => a['id'] == body['accountId']).firstOrNull;
    if (account == null) {
      throw const ApiFailure('Select an active cash account for this market.');
    }
    if (body['name'] == null) {
      throw const ApiFailure('Enter a position name.');
    }
    if (!_isMetal(body)) {
      final tickerError = _tickerError(body);
      if (tickerError != null) {
        throw ApiFailure(tickerError);
      }
      body['ticker'] = stockSymbol(body);
    }
    if (body['visibility'] == 'member' && body['memberId'] == null) {
      throw const ApiFailure('Select an active family member.');
    }
    _validateTrade('buy', body, account, home.data['balances']?[account['id']]);
    final approved = await _confirmTrade(
      home.context,
      'buy',
      body,
      account,
      body,
    );
    if (!current() || home.masked) {
      return;
    }
    if (!approved) {
      throw const _KeepDraft();
    }
    final token = keys.putIfAbsent(jsonEncode(body), requestKey);
    await draft.keep(form);
    if (!draft.allowed) {
      return;
    }
    final result = await home.api.post(_finance('positions'), body, key: token);
    await draft.keep(null);
    if (current()) {
      id = result['id'];
    }
  }
}

extension _Positions on _DashboardState {
  Future<void> positionDetails(Json entry) async {
    if (!sessionActive || masked) {
      return;
    }
    final current = scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) =>
            _PositionPage(home: this, id: entry['id'], current: current),
      ),
    );
  }
}

class _PositionPage extends StatefulWidget {
  const _PositionPage({
    required this.home,
    required this.id,
    required this.current,
  });
  final _DashboardState home;
  final String id;
  final bool Function() current;
  @override
  State<_PositionPage> createState() => _PositionState();
}

class _PositionState extends _FinancePage<_PositionPage> {
  _DashboardState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted && widget.current() && !home.masked && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) =>
      _finance("positions/${widget.id}", {'scope': home.scope});
  bool editing = false;
  bool showLots = false;
  bool valid(Json data) {
    final r = data['position'];
    return data['id'] == widget.id &&
        data['version'] is int &&
        r is Json &&
        r['id'] == widget.id &&
        (r['kind'] == 'stock' || _isMetal(r)) &&
        _equity(r) &&
        r['owner'] == home.record(widget.id)?['owner'] &&
        (!home.shared || r['visibility'] == 'household');
  }

  List<Json> get events => rows(result['events']);
  Json? get reversible => events.reversed
      .where(
        (e) =>
            e['kind'] != 'reverse' &&
            (e['reverses'] ?? '') == '' &&
            (e['reversedBy'] ?? '') == '',
      )
      .firstOrNull;

  Future<void> refresh() async {
    if (!sessionActive || editing || fetching) {
      return;
    }
    setState(() => editing = true);
    try {
      await home.reload();
      if (sessionActive) {
        await load();
      }
    } finally {
      if (mounted) {
        setState(() => editing = false);
      }
    }
  }

  Future<void> trade(String kind) async {
    if (!sessionActive || editing || !valid(result)) {
      return;
    }
    final Json r = result['position'];
    final account = home.record(r['accountId']);
    if (!home.owns(r) ||
        account == null ||
        !home.owns(account) ||
        home.archived(r)) {
      return;
    }
    final original = reversible;
    if (kind == 'reverse' && original == null) {
      return;
    }
    if (_closedPosition(r) && kind != 'buy' && kind != 'reverse') {
      return;
    }
    final balance = home.data['balances']?[account['id']];
    final version = result['version'];
    final String? latest = events.lastOrNull?['date'];
    final title = _tradeTitle(kind, r);
    final draft = _InvestmentDraft(
      home,
      'event-${widget.id}-$version-$kind',
      <String, String>{},
    );
    Json? response;
    ApiFailure? conflict;
    setState(() => editing = true);
    try {
      final previous = await draft.resume();
      if (!sessionActive || !draft.allowed) {
        return;
      }
      final saved = await home.edit(
        title,
        previous ?? {'date': day()},
        (context, f, rebuild) => [
          section(
            _isMetal(r)
                ? "${r['provider']} · ${r['purity']}"
                : "${r['ticker']} · ${r['market']}",
            [
              pair(_t('Cash account'), account['name']),
              ..._tradeFields(
                context,
                f,
                rebuild,
                kind: kind,
                code: r['currency'],
                balance: balance,
                position: r,
                original: original,
              ),
            ],
          ),
        ],
        (f) async {
          if (!sessionActive) {
            return;
          }
          final body = <String, dynamic>{'version': version, 'kind': kind, ...f}
            ..removeWhere((_, v) => v == null || v == '');
          if (kind == 'reverse') {
            body['date'] = day();
          }
          _validateTrade(
            kind,
            body,
            account,
            balance,
            position: r,
            original: original,
            lastDate: latest,
          );
          final approved = await _confirmTrade(
            context,
            kind,
            body,
            account,
            r,
            original: original,
            lots: rows(result['lots']).toList(),
          );
          if (!sessionActive) {
            return;
          }
          if (!approved) {
            throw const _KeepDraft();
          }
          try {
            final token = draft.keys.putIfAbsent(jsonEncode(body), requestKey);
            await draft.keep(f);
            if (!sessionActive || !draft.allowed) {
              return;
            }
            response = await api.post(
              _finance("positions/${widget.id}/events"),
              body,
              key: token,
            );
            await draft.keep(null);
          } on ApiFailure catch (e) {
            if (e.code != 409) {
              rethrow;
            }
            conflict = e;
          }
        },
        button: 'Review event',
        checkpoint: (form) => unawaited(draft.keep(form)),
        reloadOnSave: false,
      );
      if (!sessionActive || !saved) {
        return;
      }
      await home.reload();
      if (!sessionActive) {
        return;
      }
      showLots = false;
      final reply = response;
      if (reply != null && valid(reply)) {
        setState(() => result = reply);
      } else {
        await load();
      }
      if (conflict != null && sessionActive) {
        await fail(conflict!);
      }
    } finally {
      if (mounted) {
        setState(() => editing = false);
      }
    }
  }

  Future<void> prices(Json r) async {
    if (!sessionActive) {
      return;
    }
    final market = _Markets(
      home: home,
      baseCurrency: home.currency,
      owner: home.owner,
      shared: home.shared,
      api: api,
      onLogout: home.signOut,
      query: r['ticker'],
      venue: r['market'],
      revision: home.financeRevision,
    );
    final instrument = <String, dynamic>{
      ...?home.marketQuote(r),
      'id': result['instrumentId'] ?? "${r['market']}-${r['ticker']}",
      'name': r['name'],
      'ticker': r['ticker'],
      'currency': r['currency'],
      'venue': r['market'],
      'kind': 'stock',
      'unit': 'share',
      'zone': r['market'] == 'EGX' ? 'Africa/Cairo' : 'America/New_York',
    };
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => _Instrument(market: market, item: instrument),
      ),
    );
  }

  List<Widget> summary(Json r) {
    final String code = r['currency'];
    final closed = _closedPosition(r);
    final quote = _Amount.parse(home.marketQuote(r)?['price']);
    final value = quote == null ? null : quote * _amount(r['quantity']);
    final basis = _Amount.parse(r['cost']);
    final gain = value == null || basis == null ? null : value - basis;
    final isOwner = home.owns(r);
    final editable =
        isOwner && !home.archived(r) && home.record(r['accountId']) != null;
    final actions = [
      'buy',
      if (!closed) 'sell',
      if (!closed && !_isMetal(r)) ...['dividend', 'split'],
      if (reversible != null) 'reverse',
    ];
    final snapshot = home.record(widget.id);
    final sameVersion = snapshot?['version'] == result['version'];
    return [
      section(r['name'], [
        Text(
          _isMetal(r)
              ? "${r['provider']} · ${r['purity']} · ${r['quantity']} g"
              : "${r['market']} · ${r['ticker']} · ${closed ? 'Closed' : '${r['quantity']} shares'}",
          style: muted,
        ),
        gap(),
        if (!closed) ...[
          Text(_t('Market value'), style: muted),
          amountLabel(value == null ? 'Needs price' : money(value, code)),
          ...home.marketInfo(r, detailed: true),
          if (_isMetal(r) && sameVersion)
            ...home.metalSummary(r, detailed: true),
          ...home.overrideSummary(r, detailed: true),
          if (isOwner)
            TextButton.icon(
              icon: const Icon(Icons.price_change_outlined),
              label: Text(_t('Price overrides')),
              onPressed: editing
                  ? null
                  : () async {
                      await home.priceHistory(r);
                      if (sessionActive) {
                        await refresh();
                      }
                    },
            ),
          if (home.currency != code && value != null)
            pair(
              "Value in ${home.currency}",
              !sameVersion
                  ? 'Refresh needed'
                  : home.baseValue(r) == null
                  ? 'Needs FX'
                  : home.valueText(r),
            ),
          pair('Remaining cost', money(basis, code)),
          pair(
            'Unrealized gain',
            gain == null ? 'Unavailable' : money(gain, code),
            color: gain == null
                ? dim
                : gain.negative
                ? amber
                : mint,
          ),
        ],
        pair('Realized gain', money(result['realized'], code)),
        if (!_isMetal(r))
          pair('Net dividends', money(result['dividends'], code)),
        _costBasisChart(events, code),
        if (!_isMetal(r) &&
            result['instrumentId'] != null &&
            result['instrumentId'] != '')
          TextButton.icon(
            icon: const Icon(Icons.candlestick_chart_outlined),
            label: const Text('Open in Markets'),
            onPressed: editing
                ? null
                : () {
                    final target = result['instrumentId'], client = api;
                    Navigator.of(context).popUntil((route) => route.isFirst);
                    client.visitNotice({
                      'app': 'markets',
                      'instrument': target,
                    });
                    client.launchApp?.call('markets');
                  },
          ),
        pair('Fees', money(result['commissions'], code)),
        Text(
          'Realized gains exclude dividends. The oldest lots are sold first.',
          style: muted,
        ),
        gap(),
        pair(_t('Cash account'), home.name(r['accountId'])),
        pair(_t('Sharing'), home.audience(r)),
        if ((r['note'] ?? '') != '') pair(_t('Notes'), r['note']),
        TextButton.icon(
          onPressed: editing
              ? null
              : () => _isMetal(r) ? home.priceHistory(r) : prices(r),
          icon: const Icon(Icons.show_chart),
          label: Text(_t('Price history')),
        ),
      ], color: (_light ? const Color(0xffe3f2f0) : const Color(0xff14232a))),
      if (editable)
        section('Record activity', [
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
              for (final action in actions)
                OutlinedButton(
                  onPressed: editing ? null : () => trade(action),
                  child: Text(_tradeTitle(action, r)),
                ),
            ],
          ),
        ])
      else if (isOwner && home.archived(r))
        Text('Restore the cash account to record transactions.', style: muted),
      Wrap(
        spacing: 8,
        children: [
          ChoiceChip(
            showCheckmark: false,
            label: Text(_t('History')),
            selected: !showLots,
            onSelected: (_) => setState(() => showLots = false),
          ),
          ChoiceChip(
            showCheckmark: false,
            label: Text(_t('Open lots')),
            selected: showLots,
            onSelected: (_) => setState(() => showLots = true),
          ),
        ],
      ),
      gap(),
    ];
  }

  Widget line(Json item, String code) {
    final metal = _isMetal(result['position']);
    if (showLots) {
      return section(humanDay(item['date']), [
        pair(metal ? 'Grams' : _t('Shares'), "${item['quantity']}"),
        pair('Remaining cost', money(item['cost'], code)),
      ]);
    }
    final reversed = (item['reversedBy'] ?? '') != '';
    final cash = _amount(item['cash']);
    return Material(
      key: ObjectKey(item),
      type: MaterialType.transparency,
      child: ExpansionTile(
        tilePadding: EdgeInsets.zero,
        title: Text(
          "${titleCase(item['kind'])} · ${humanDay(item['date'])}${reversed ? ' · Reversed' : ''}",
          style: labelStyle,
        ),
        subtitle: Text(
          "Cash · ${money(item['cash'], code)}",
          style: muted.copyWith(
            color: cash.negative
                ? amber
                : cash.positive
                ? mint
                : dim,
          ),
        ),
        children: [
          if (item['kind'] == 'split')
            pair(
              'New / old shares',
              "${item['numerator']} / ${item['denominator']}",
            ),
          if ((item['quantity'] ?? '') != '')
            pair(metal ? 'Grams' : _t('Shares'), "${item['quantity']}"),
          if ((item['price'] ?? '') != '')
            pair('Trade price', "$code ${item['price']}"),
          if ((item['amount'] ?? '') != '')
            pair(
              item['kind'] == 'split' ? 'Cash component' : 'Gross amount',
              money(item['amount'], code),
            ),
          if (item['pieces'] != null)
            pair('Pieces', "${item['pieces']} × ${item['gramsPerPiece']} g"),
          if (_amount(item['workmanship']).positive)
            pair('Workmanship', money(item['workmanship'], code)),
          if (_amount(item['commission']).positive)
            pair('Tax and fees', money(item['commission'], code)),
          pair('Realized gain', money(item['realized'], code)),
          pair(
            metal ? 'Grams after' : 'Shares after',
            "${item['quantityAfter']}",
          ),
          pair('Cost after', money(item['costAfter'], code)),
          if ((item['note'] ?? '') != '') pair(_t('Notes'), item['note']),
          pair('Event', item['id']),
          if (reversed) pair('Reversed by', item['reversedBy']),
          if ((item['reverses'] ?? '') != '')
            pair('Reverses', item['reverses']),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) {
      return const SizedBox.shrink();
    }
    final available = valid(result);
    final Json r = available ? result['position'] : {};
    final lines = available
        ? (showLots ? rows(result['lots']) : events.reversed.toList())
        : <Json>[];
    final header = <Widget>[
      progress,
      if (!fetching && error == null && !available)
        Text('This position is unavailable in this view.', style: muted),
      if (available) ...[
        ...summary(r),
        if (lines.isEmpty)
          empty(showLots ? 'No open lots.' : 'No transactions.'),
      ],
    ];
    return Scaffold(
      appBar: AppBar(
        title: Text(_isMetal(r) ? 'Metal position' : _t('Stock position')),
        actions: [
          IconButton(
            tooltip: 'Refresh position',
            onPressed: editing || fetching ? null : refresh,
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView.builder(
              key: ValueKey(result['version']),
              padding: const EdgeInsets.all(16),
              itemCount: header.length + lines.length,
              itemBuilder: (_, i) => i < header.length
                  ? header[i]
                  : line(lines[i - header.length], r['currency']),
            ),
          ),
        ),
      ),
    );
  }
}
