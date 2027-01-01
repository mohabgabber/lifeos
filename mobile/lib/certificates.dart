part of 'main.dart';

bool _funded(Json r) =>
    r['id'].toString().startsWith('funded_') ||
    (r['kind'] == 'certificate' && r['subtype'] == 'funded');

const _dayCounts = {
  'periodic': 'Equal periods',
  'actual365': 'Actual / 365',
  'actual360': 'Actual / 360',
  '30E360': '30E / 360',
};

String _anniversary() {
  final now = DateTime.now();
  final end = DateTime(now.year + 1, now.month + 1, 0);
  return day(DateTime(end.year, end.month, math.min(now.day, end.day)));
}

String? _rateError(String value) =>
    _Amount.parse(value) != null &&
        RegExp(r'^\d+(?:\.\d{1,8})?$').hasMatch(value.trim())
    ? null
    : 'Use zero or more with up to 8 decimal places';

String? _chargeError(String text, String currency) => _amount(text).negative
    ? 'Use zero or more'
    : _amountError(text, currency, signed: true);

// Keep the purchase and tracking drafts separate. Switching to a legacy
// certificate must never submit a funding instruction or move principal.
class _Purchase {
  _Purchase(this.home) : current = home.scopeGuard();
  final _DashboardState home;
  final bool Function() current;
  final keys = <String, String>{};
  String? id;
  List<Json> get sources =>
      home.mine.where((a) => a['subtype'] != 'liability').toList();
  late final form = <String, dynamic>{
    'visibility': 'private',
    'fundingId': sources.firstOrNull?['id'],
    'accountId': sources.firstOrNull?['id'],
    'date': day(),
    'endDate': _anniversary(),
    'basis': 'annual',
    'frequency': 'monthly',
    'dayCount': 'periodic',
    'renew': false,
    'reinvest': false,
    'steps': <Json>[],
  };
  Widget mode(Json draft, VoidCallback rebuild) => section('', [
    pick(draft, 'certificateMode', 'How to record it', {
      'funded': 'Open from account',
      'tracked': 'Track existing certificate',
    }, (_) => rebuild()),
    Text(
      draft['certificateMode'] == 'funded'
          ? 'Opening a certificate moves principal from your account. Its terms and payments become permanent records.'
          : 'For a certificate you already hold. No principal moves. Only scheduled interest is posted to your account.',
      style: muted,
    ),
  ]);

  List<Widget> fields(BuildContext context, VoidCallback rebuild) {
    if (sources.isEmpty) {
      return [
        section('Funding account needed', [
          Text(
            'Choose one of your active accounts. Liability accounts cannot fund a certificate.',
            style: muted,
          ),
          if (home.shared)
            Text('Switch to My view to use a private account.', style: muted),
        ]),
      ];
    }
    final f = form;
    final source = home.record(f['fundingId'])!;
    final String code = source['currency'];
    final balance = home.data['balances']?[source['id']];
    final after = _amount(balance) - _amount(f['amount']);
    final steps = rows(f['steps']);
    final docs = home.documents.where(home.owns);
    Map<String, String> choices(Iterable<Json> list) => {
      for (final a in list) a['id']: '${a['name']} · ${a['currency']}',
    };
    return [
      section(_t('Purchase'), [
        input(
          f,
          'name',
          'Certificate name',
          check: (v) =>
              v.trim().runes.length > 170 ? 'Use up to 170 characters' : null,
        ),
        input(
          f,
          'issuer',
          'Issuer',
          check: (v) =>
              v.trim().runes.length > 120 ? 'Use up to 120 characters' : null,
        ),
        pick(f, 'fundingId', 'Fund from', choices(sources), (value) {
          if (home.record(value)?['currency'] != code) f.remove('amount');
          f['accountId'] = value;
          f['visibility'] = 'private';
          f.remove('memberId');
          rebuild();
        }),
        KeyedSubtree(
          key: ValueKey('principal-$code'),
          child: input(
            f,
            'amount',
            'Principal · $code',
            numeric: true,
            check: (v) => _amountError(v, code),
            changed: (_) => rebuild(),
          ),
        ),
        if (balance != null) ...[
          pair(_t('Current balance'), money(balance, code)),
          if (_amount(f['amount']).positive)
            pair(
              'After purchase',
              money(after, code),
              color: after.negative ? amber : mint,
            ),
          gap(),
        ],
        pick(
          f,
          'accountId',
          'Payout account',
          choices(sources.where((a) => a['currency'] == code)),
          (_) {
            f['visibility'] = 'private';
            f.remove('memberId');
            rebuild();
          },
        ),
        Text(
          'Interest paid in cash and returned principal go to this account.',
          style: muted,
        ),
        gap(),
        dateInput(context, f, 'date', 'Opening date', rebuild),
        dateInput(context, f, 'endDate', 'Maturity date', rebuild),
      ]),
      section(_t('Interest'), [
        input(f, 'rate', 'Initial rate (%)', numeric: true, check: _rateError),
        pick(f, 'basis', 'Rate basis', {
          'annual': 'Annual',
          'monthly': 'Monthly',
        }, (_) => rebuild()),
        pick(f, 'frequency', 'Interest frequency', {
          'monthly': 'Monthly',
          'annual': 'Annual',
        }, (_) => rebuild()),
        pick(f, 'dayCount', 'Day count', _dayCounts, (_) => rebuild()),
        for (final (index, step) in steps.indexed)
          Column(
            key: ObjectKey(step),
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text('Rate change ${index + 1}', style: labelStyle),
                  ),
                  IconButton(
                    tooltip: 'Remove rate change ${index + 1}',
                    icon: const Icon(Icons.close),
                    onPressed: () {
                      steps.removeAt(index);
                      rebuild();
                    },
                  ),
                ],
              ),
              dateInput(context, step, 'date', 'Effective date', rebuild),
              input(
                step,
                'rate',
                'New rate (%)',
                numeric: true,
                check: _rateError,
              ),
            ],
          ),
        if (steps.length < 20)
          OutlinedButton.icon(
            onPressed: () {
              steps.add(<String, dynamic>{});
              rebuild();
            },
            icon: const Icon(Icons.add),
            label: const Text('Add rate change'),
          ),
        if (steps.isNotEmpty)
          Text(
            'Enter changes in order, after opening and before maturity.',
            style: muted,
          ),
        gap(),
        for (final option in [
          (
            'reinvest',
            'Reinvest interest',
            'Add interest to the principal instead of paying it out.',
          ),
          (
            'renew',
            'Renew at maturity',
            'Keep principal invested for another term on the original terms.',
          ),
        ])
          Material(
            type: MaterialType.transparency,
            child: SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(option.$2),
              subtitle: Text(option.$3, style: muted),
              value: f[option.$1],
              onChanged: (v) {
                f[option.$1] = v;
                rebuild();
              },
            ),
          ),
      ]),
      section(_t('Privacy & files'), [
        input(
          f,
          'note',
          'Notes (optional)',
          optional: true,
          lines: 2,
          check: (v) =>
              v.runes.length > 2000 ? 'Use up to 2,000 characters' : null,
        ),
        ...home.access(f, rebuild),
        if (docs.isNotEmpty) ...[
          pick(
            f,
            'documentId',
            'Attachment',
            {'': 'None', for (final file in docs) file['id']: file['name']},
            (_) => rebuild(),
            optional: true,
          ),
          if ((f['documentId'] ?? '') != '')
            Text(
              'People with access to this certificate can read its attachment.',
              style: muted,
            ),
        ],
      ]),
    ];
  }

  Future<void> submit() async {
    if (!current() || home.masked) return;
    final payload = Json.of(form)..removeWhere((_, v) => v == null || v == '');
    Json? account(String key) =>
        sources.where((a) => a['id'] == payload[key]).firstOrNull;
    final source = account('fundingId');
    final payout = account('accountId');
    if (source == null ||
        payout == null ||
        source['currency'] != payout['currency']) {
      throw const ApiFailure('Choose active accounts in the same currency.');
    }
    final String code = source['currency'];
    for (final (key, max) in [('name', 170), ('issuer', 120), ('note', 2000)]) {
      final String value = payload[key] ?? '';
      if ((key != 'note' &&
              (value.isEmpty || value.contains(RegExp(r'[\r\n]')))) ||
          value.runes.length > max) {
        throw ApiFailure('Check $key. Use up to $max characters.');
      }
    }
    final error = _amountError(payload['amount'] ?? '', code);
    if (error != null) throw ApiFailure('Principal · $error');
    final String start = payload['date'] ?? '', end = payload['endDate'] ?? '';
    if (start.isEmpty ||
        start.compareTo(day()) > 0 ||
        [source, payout].any((a) => start.compareTo(a['date'] ?? '') < 0)) {
      throw const ApiFailure(
        'Choose a date on or after both accounts opened, up to today.',
      );
    }
    if (end.compareTo(start) <= 0) {
      throw const ApiFailure('Maturity must follow the opening date.');
    }
    final rateProblem = _rateError(payload['rate'] ?? '');
    if (rateProblem != null) throw ApiFailure('Initial rate · $rateProblem');
    final changes = rows(payload['steps']);
    var previous = start;
    for (final (index, step) in changes.indexed) {
      final String date = step['date'] ?? '';
      if (date.compareTo(previous) <= 0 ||
          date.compareTo(end) >= 0 ||
          _rateError(step['rate'] ?? '') != null) {
        throw ApiFailure(
          'Check rate change ${index + 1}. Dates must increase within the term and rates must be nonnegative.',
        );
      }
      previous = date;
    }
    if (changes.isEmpty) payload.remove('steps');
    if (payload['visibility'] == 'member' && payload['memberId'] == null) {
      throw const ApiFailure('Choose a member to share with.');
    }
    final approved = await confirm(
      home.context,
      'Open certificate?',
      [
        "Move ${money(payload['amount'], code)} from ${source['name']} to ${payload['name']} at ${payload['issuer']}.",
        "${humanDay(start)} – ${humanDay(end)} · ${payload['rate']}% ${payload['basis']}${changes.isEmpty ? '' : ' · ${changes.length} rate changes'}",
        "Payout · ${payout['name']}${payload['reinvest'] == true ? ' · Interest reinvested' : ''}",
        if (payload['renew'] == true) 'Renews automatically at maturity.',
        if (start.compareTo(day()) < 0)
          'Any payments already due will be posted now.',
        'Visible to · ${home.audience(payload)}',
        'You cannot edit the purchase after opening.',
      ].join('\n\n'),
      proceed: 'Open certificate',
    );
    if (!current() || home.masked) return;
    if (!approved) throw const _KeepDraft();
    final result = await home.api.post(
      _finance('certificates'),
      payload,
      key: keys.putIfAbsent(jsonEncode(payload), requestKey),
    );
    if (current()) id = result['id'];
  }
}

extension _CertificateNavigation on _DashboardState {
  Future<void> certificateDetails(Json entry) async {
    if (!sessionActive) return;
    if (masked) {
      notice(context, 'Show amounts on Overview to see certificate payments.');
      return;
    }
    final current = scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) =>
            _CertificateDetails(home: this, id: entry['id'], current: current),
      ),
    );
  }
}

class _CertificateDetails extends StatefulWidget {
  const _CertificateDetails({
    required this.home,
    required this.id,
    required this.current,
  });
  final _DashboardState home;
  final String id;
  final bool Function() current;
  @override
  State<_CertificateDetails> createState() => _CertificateState();
}

class _CertificateState extends _FinancePage<_CertificateDetails> {
  _DashboardState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted && widget.current() && !home.masked && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  String get path => 'certificates/${widget.id}';
  @override
  String endpoint(String cursor) => _finance(path, {'scope': home.scope});
  final keys = <String, String>{};
  bool changing = false;
  String? selected;

  bool available(Json data) {
    final entry = data['certificate'];
    return data['id'] == widget.id &&
        data['version'] is int &&
        data['terms'] is Json &&
        entry is Json &&
        entry['id'] == widget.id &&
        _funded(entry) &&
        entry['owner'] == home.record(widget.id)?['owner'] &&
        (!home.shared || entry['visibility'] == 'household');
  }

  Future<Json> send(String action, Json fields) {
    final body = <String, dynamic>{'version': result['version'], ...fields};
    final key = keys.putIfAbsent('$action/${jsonEncode(body)}', requestKey);
    return api.post(_finance('$path/$action'), body, key: key);
  }

  Future<Json?> redeem(Json entry) async {
    final String code = entry['currency'];
    final principal = _amount(entry['amount']);
    Json? response;
    ApiFailure? conflict;
    final done = await home.edit(
      'Redeem certificate',
      {},
      (context, form, rebuild) {
        final gross = form['interest'] ?? '';
        final penalty = form['penalty'] ?? '';
        final net = principal + _amount(gross) - _amount(penalty);
        return [
          section(entry['name'], [
            pair('Principal', money(principal, code)),
            pair('Pay into', home.name(entry['accountId'])),
            gap(),
            Text(
              'Leave gross interest blank to accrue interest since the last payment. Enter 0 if the issuer pays none.',
              style: muted,
            ),
            gap(),
            input(
              form,
              'interest',
              'Gross interest · $code',
              optional: true,
              numeric: true,
              check: (v) => _chargeError(v, code),
              changed: (_) => rebuild(),
            ),
            input(
              form,
              'penalty',
              'Penalty · $code (optional)',
              optional: true,
              numeric: true,
              check: (v) => _chargeError(v, code),
              changed: (_) => rebuild(),
            ),
            if (gross != '' &&
                _chargeError(gross, code) == null &&
                (penalty == '' || _chargeError(penalty, code) == null))
              pair(
                'Net payout',
                money(net, code),
                color: net.negative ? coral : mint,
              ),
            Text(
              'Redemption closes this certificate today and stops all future payments.',
              style: muted,
            ),
          ]),
        ];
      },
      (form) async {
        if (!sessionActive) return;
        form.removeWhere((_, value) => value == '');
        for (final key in ['interest', 'penalty']) {
          if (!form.containsKey(key)) continue;
          final error = _chargeError(form[key], code);
          if (error != null) throw ApiFailure('${titleCase(key)} · $error');
        }
        final penalty = _amount(form['penalty']);
        final net = principal + _amount(form['interest']) - penalty;
        if (form.containsKey('interest') && net.negative) {
          throw const ApiFailure('The penalty exceeds principal and interest.');
        }
        final proceed = await confirm(
          context,
          'Redeem today?',
          [
            "Return ${money(principal, code)} in principal to ${home.name(entry['accountId'])}.",
            "Gross interest · ${form.containsKey('interest') ? money(form['interest'], code) : 'Accrued through today'}",
            "Penalty · ${money(penalty, code)}",
            if (form.containsKey('interest'))
              'Net payout · ${money(net, code)}',
            'The certificate will close permanently.',
          ].join('\n\n'),
          proceed: 'Redeem now',
        );
        if (!sessionActive) return;
        if (!proceed) throw const _KeepDraft();
        try {
          response = await send('redeem', form);
        } on ApiFailure catch (e) {
          if (e.code != 409) rethrow;
          // Close the stale editor before refreshing the position. A new
          // version must be reviewed before another redemption attempt.
          conflict = e;
        }
      },
      button: 'Review redemption',
      reloadOnSave: false,
    );
    if (done && conflict != null) throw conflict!;
    return done ? response : null;
  }

  Future<void> change(String action) async {
    if (changing || !sessionActive || !available(result)) return;
    final Json entry = result['certificate'];
    if (result['status'] != 'active' ||
        !home.owns(entry) ||
        home.archived(entry) ||
        (entry['paused'] == true) != (action == 'resume')) {
      return;
    }
    setState(() => changing = true);
    try {
      Json? response;
      if (action == 'redeem') {
        response = await redeem(entry);
      } else {
        final resume = action == 'resume';
        final renew = result['terms']['renew'] != true;
        final approved = await confirm(
          context,
          resume
              ? 'Resume this certificate?'
              : renew
              ? 'Enable renewal?'
              : 'Stop renewal?',
          resume
              ? 'All missed interest payments and maturities through today will be settled under the original terms. This can change your account balance.'
              : renew
              ? 'At maturity, the principal will stay invested for another term using the original rates and schedule.'
              : "At maturity the principal will return to ${home.name(entry['accountId'])}. Interest payments continue until then.",
          proceed: resume
              ? 'Resume and settle'
              : renew
              ? 'Enable renewal'
              : 'Stop renewal',
        );
        if (!approved || !sessionActive) return;
        response = await send(action, {if (!resume) 'renew': renew});
      }
      if (!sessionActive || response == null) return;
      selected = null;
      await home.reload();
      if (!sessionActive) return;
      if (available(response)) {
        setState(() => result = response!);
      } else {
        await load();
      }
    } catch (e) {
      if (!sessionActive) return;
      if (e is ApiFailure && e.code == 409) {
        await home.reload();
        if (!sessionActive) return;
        await load();
      }
      await fail(e);
    } finally {
      if (mounted) setState(() => changing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final valid = available(result);
    final Json entry = valid ? result['certificate'] : {};
    final Json terms = valid ? result['terms'] : {};
    final String status = result['status'] ?? '';
    final String code = entry['currency'] ?? home.currency;
    final paused = entry['paused'] == true && status == 'active';
    final owner = home.owns(entry);
    final hasActions = owner && status == 'active' && !home.archived(entry);
    final posted = rows(result['flows'])
        .where((f) => f['status'] == 'posted')
        .toList()
        .reversed
        .toList();
    final projected = rows(result['flows'])
        .where((f) => f['status'] == 'projected')
        .toList();
    final future =
        (selected ?? (projected.isEmpty ? 'posted' : 'projected')) ==
        'projected';
    final flows = future ? projected : posted;
    final header = <Widget>[
      progress,
      if (!fetching && error == null && !valid)
        Text('This certificate is unavailable in this view.', style: muted),
      if (valid) ...[
        section(entry['name'], [
          Text(
            "${entry['provider'] ?? terms['issuer']} · ${paused ? 'Paused' : titleCase(status)}",
            style: muted,
          ),
          gap(),
          Text('Outstanding principal', style: muted),
          amountLabel(money(entry['amount'], code)),
          if ((entry['nextDate'] ?? '') != '' && !paused)
            pair('Next payment', humanDay(entry['nextDate'])),
          if (status == 'active')
            pair('Maturity', humanDay(entry['endDate'] ?? terms['endDate'])),
          pair('Payout', home.name(entry['accountId'])),
          pair(
            _t('Interest'),
            terms['reinvest'] == true ? 'Reinvest' : 'Pay to account',
          ),
          if (status == 'active')
            pair('Renewal', terms['renew'] == true ? 'Automatic' : 'Off'),
          if (paused)
            Text(
              'Payments are paused. Resuming settles any amounts due through today.',
              style: TextStyle(color: amber),
            ),
          if (hasActions) ...[
            gap(),
            if (paused)
              actionButton(
                'Resume certificate',
                Icons.play_arrow,
                changing ? null : () => change('resume'),
              )
            else ...[
              OutlinedButton(
                onPressed: changing ? null : () => change('renewal'),
                child: Text(
                  terms['renew'] == true
                      ? 'Turn off renewal'
                      : 'Turn on renewal',
                ),
              ),
              TextButton(
                onPressed: changing ? null : () => change('redeem'),
                child: const Text('Redeem early'),
              ),
            ],
          ],
        ], color: (_light ? const Color(0xffe3f2f0) : const Color(0xff14232a))),
        section('Original terms', [
          pair('Principal', money(terms['amount'], code)),
          pair('Funded from', home.name(entry['toId'])),
          pair('Opened', humanDay(terms['date'])),
          pair('First maturity', humanDay(terms['endDate'])),
          pair('Initial rate', "${terms['rate']}% ${terms['basis']}"),
          for (final step in rows(terms['steps']))
            pair(humanDay(step['date']), "${step['rate']}%"),
          pair('Frequency', titleCase(terms['frequency'] ?? '')),
          pair('Day count', _dayCounts[terms['dayCount']] ?? 'Equal periods'),
          pair(_t('Sharing'), home.audience(entry)),
          if ((entry['note'] ?? '') != '') pair(_t('Notes'), entry['note']),
          for (final doc in home.documents.where(
            (d) => d['id'] == entry['documentId'],
          ))
            tile(
              Icons.download,
              doc['name'],
              'Save attachment',
              () => home.saveDocument(doc),
            ),
        ]),
        Text('Payment schedule', style: heading),
        Wrap(
          spacing: 8,
          children: [
            for (final state in ['projected', 'posted'])
              ChoiceChip(
                label: Text(titleCase(state)),
                selected: future == (state == 'projected'),
                showCheckmark: false,
                onSelected: (_) => setState(() => selected = state),
              ),
          ],
        ),
        Text(
          future
              ? 'Estimated payments through the next maturity.'
              : 'Actual payments, newest first.',
          style: muted,
        ),
        gap(),
        if (flows.isEmpty)
          empty(future ? 'No projected payments.' : 'No posted payments.'),
      ],
    ];
    return PopScope(
      canPop: !changing,
      child: Scaffold(
        appBar: AppBar(
          title: Text(_t('Certificate')),
          actions: [
            IconButton(
              tooltip: 'Refresh certificate',
              onPressed: changing || fetching ? null : () => load(),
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
                itemCount: header.length + (valid ? flows.length : 0),
                itemBuilder: (_, i) => i < header.length
                    ? header[i]
                    : _flowTile(flows[i - header.length], code),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _flowTile(Json flow, String code) {
    final cash = _amount(flow['amount']);
    final delta = _amount(flow['principalDelta']);
    final kind = flow['kind'] as String;
    final realized = flow['status'] == 'posted';
    return Material(
      key: ObjectKey(flow),
      color: Colors.transparent,
      child: ExpansionTile(
        tilePadding: EdgeInsets.zero,
        title: Text(
          "${titleCase(kind)} · ${humanDay(flow['date'])}",
          style: labelStyle,
        ),
        subtitle: Text(
          "Cash · ${money(flow['amount'], code)}",
          style: muted.copyWith(
            color: cash.negative
                ? amber
                : cash.positive
                ? mint
                : dim,
          ),
        ),
        children: [
          pair(_t('Status'), realized ? 'Posted' : 'Projected'),
          if (!delta.isZero) pair('Principal change', money(delta, code)),
          pair('Principal after', money(flow['principal'], code)),
          if (kind != 'funding')
            pair('Gross interest', money(flow['interest'], code)),
          if (realized &&
              flow['expectedInterest'] != null &&
              !(_amount(flow['expectedInterest']) - _amount(flow['interest']))
                  .isZero)
            pair('Expected interest', money(flow['expectedInterest'], code)),
          if (_amount(flow['penalty']).positive)
            pair('Penalty', money(flow['penalty'], code), color: amber),
        ],
      ),
    );
  }
}
