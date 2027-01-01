part of 'main.dart';

bool _posted(Json record) =>
    record['id'].toString().startsWith('journal_') ||
    _funded(record) ||
    _equity(record);

String _categoryPath(Json row) => [
  row['category'],
  row['subcategory'],
].whereType<String>().where((v) => v.isNotEmpty).join(' / ');

List<String> _tags(String raw) => raw
    .split(RegExp(r'[,،]'))
    .map((s) => s.trim())
    .where((s) => s.isNotEmpty)
    .toList();

String? _tagsError(String raw) {
  final tags = _tags(raw);
  if (tags.length > 12) {
    return 'Use at most 12 tags';
  }
  if (tags.any((tag) => tag.runes.length > 40)) {
    return 'Use at most 40 characters per tag';
  }
  if (tags.map((s) => s.toLowerCase()).toSet().length != tags.length) {
    return 'Remove repeated tags';
  }
  return null;
}

String? _categoryError(String text) =>
    text.trim().runes.length > 100 ? 'Use at most 100 characters' : null;

_Amount _remainder(Json form) => rows(form['splits']).fold(
  _amount(form['amount']),
  (amount, line) => amount - _amount(line['amount']),
);

// The editor may have recycled the first text fields while a long split was
// being entered. Validate the whole payload immediately before posting.
Json _journalPayload(Json form, String currency) {
  final data = Json.of(form)..removeWhere((_, value) => value == '');
  final tags = data.remove('tags') as String? ?? '';
  final tagError = _tagsError(tags);
  if (tagError != null) {
    throw ApiFailure(tagError);
  }
  if (_tags(tags).isNotEmpty) {
    data['tags'] = _tags(tags);
  }
  final error = _amountError(data['amount'] ?? '', currency);
  if (error != null) {
    throw ApiFailure(error);
  }
  if (data['kind'] != 'adjustment') {
    data.remove('direction');
  }
  if (!const {'income', 'expense'}.contains(data['kind'])) {
    data.remove('splits');
  }
  if (data['kind'] == 'transfer' || data.containsKey('splits')) {
    data.remove('category');
    data.remove('subcategory');
  }
  if (data.containsKey('splits')) {
    final parts = rows(data['splits']);
    if (parts.length < 2 || parts.length > 20) {
      throw const ApiFailure('Use between 2 and 20 categories.');
    }
    final splits = <Json>[];
    for (final (index, part) in parts.indexed) {
      final label = part['category'] as String? ?? '';
      final sub = part['subcategory'] as String? ?? '';
      if (label.isEmpty ||
          _categoryError(label) != null ||
          _categoryError(sub) != null) {
        throw ApiFailure('Check the category on line ${index + 1}.');
      }
      final problem = _amountError(part['amount'] ?? '', currency);
      if (problem != null) {
        throw ApiFailure('Line ${index + 1} · $problem');
      }
      splits.add(Json.of(part)..removeWhere((_, value) => value == ''));
    }
    if (!_remainder(data).isZero) {
      throw const ApiFailure('Split amounts must add up to the full amount.');
    }
    data['splits'] = splits;
  }
  return data;
}

Widget _splitEditor(Json form, String currency, VoidCallback rebuild) {
  final parts = rows(form['splits']);
  final difference = _remainder(form);
  return section(_t('Split by category'), [
    for (final (index, part) in parts.indexed)
      Column(
        key: ObjectKey(part),
        children: [
          Row(
            children: [
              Expanded(child: Text('Line ${index + 1}', style: labelStyle)),
              if (parts.length > 2)
                IconButton(
                  onPressed: () {
                    parts.removeAt(index);
                    rebuild();
                  },
                  tooltip: 'Remove line ${index + 1}',
                  icon: const Icon(Icons.close, size: 20),
                ),
            ],
          ),
          gap(10),
          input(part, 'category', 'Category', check: _categoryError),
          input(
            part,
            'subcategory',
            'Subcategory (optional)',
            check: _categoryError,
            optional: true,
          ),
          input(
            part,
            'amount',
            'Line amount ($currency)',
            numeric: true,
            check: (text) => _amountError(text, currency),
            changed: (_) => rebuild(),
          ),
        ],
      ),
    if (parts.length < 20)
      OutlinedButton.icon(
        onPressed: () {
          parts.add(<String, dynamic>{});
          rebuild();
        },
        icon: const Icon(Icons.add),
        label: Text(_t('Add category')),
      ),
    pair(
      difference.negative ? 'Over by' : 'Unassigned',
      money(difference.abs(), currency),
      color: difference.isZero ? mint : amber,
    ),
  ]);
}

class _Journal extends StatefulWidget {
  const _Journal({required this.dashboard, required this.revision});
  final _DashboardState dashboard;
  final int revision;
  @override
  State<_Journal> createState() => _JournalState();
}

extension _JournalEditor on _DashboardState {
  Future<void> postEntry({
    Json? draft,
    String receiptCurrency = '',
    Set<String> reviewedReceiptMatches = const {},
    Json? held,
    bool savingDraft = false,
  }) async {
    if (!sessionActive || masked || (savingDraft && !canQueue)) {
      return;
    }
    if (held != null &&
        (!savingDraft ||
            held['scope'] != 'draft' ||
            accountChanged(held) ||
            !receiptMatches(held['body'], documents, me['id']))) {
      return;
    }
    final Json initial = held == null
        ? {}
        : jsonDecode(jsonEncode(held['body']));
    if (initial['tags'] is List) {
      initial['tags'] = (initial['tags'] as List).join(', ');
    }
    initial.remove('documentRevision');
    initial.remove('documentSha256');
    final home = this;
    final accounts = home.mine
        .where(
          (a) => receiptCurrency.isEmpty || a['currency'] == receiptCurrency,
        )
        .toList();
    if (accounts.isEmpty) {
      await home.recordEditor('account');
      return;
    }
    final choices = <String, String>{
      for (final a in accounts) a['id']: "${a['name']} · ${a['currency']}",
    };
    final current = home.scopeGuard();
    final keys = <String, String>{};
    bool queued = false;
    final saved = await home.edit(
      savingDraft ? _t('Private draft') : 'Post transaction',
      {
        'date': day(),
        'accountId': accounts.first['id'],
        'kind': 'expense',
        ...?draft,
        ...initial,
        if (savingDraft) 'visibility': 'private',
      },
      (context, f, rebuild) {
        final source = home.record(f['accountId']);
        final target = home.record(f['toId']);
        final transfer = f['kind'] == 'transfer';
        final adjustment = f['kind'] == 'adjustment';
        final canSplit = const {'income', 'expense'}.contains(f['kind']);
        final split = canSplit && f.containsKey('splits');
        if (source == null || !home.owns(source) || home.archived(source)) {
          return [
            Text(
              'This account is no longer available. Reopen the editor.',
              style: muted,
            ),
          ];
        }
        final unit = source['currency'] as String;
        final files = home.documents.where(home.owns);
        final exchange =
            transfer && target != null && unit != target['currency'];
        return [
          pick(
            f,
            'kind',
            'Transaction type',
            {
              'expense': 'Expense',
              'income': 'Income',
              'refund': 'Refund',
              'fee': 'Fee',
              'adjustment': 'Balance adjustment',
              if (accounts.length > 1) 'transfer': 'Transfer',
            },
            (_) {
              f.remove('toAmount');
              f.remove('toId');
              f.remove('fee');
              if (f['kind'] == 'adjustment') {
                f['direction'] = 'increase';
              }
              if (!const {'expense', 'income'}.contains(f['kind'])) {
                f.remove('splits');
              }
              rebuild();
            },
          ),
          if (adjustment) ...[
            pick(f, 'direction', 'Balance change', {
              'increase': 'Increase balance',
              'decrease': 'Decrease balance',
            }, (_) => rebuild()),
            Text(
              'Adjustments correct an account balance and stay out of income and spending totals.',
              style: muted,
            ),
            gap(),
          ],
          input(f, 'name', 'Description'),
          dateInput(context, f, 'date', 'Effective date', rebuild),
          pick(f, 'accountId', transfer ? 'From account' : 'Account', choices, (
            _,
          ) {
            if (f['toId'] == f['accountId']) {
              f.remove('toId');
            }
            f.remove('amount');
            f.remove('toAmount');
            f.remove('fee');
            for (final item in rows(f['splits'])) {
              item.remove('amount');
            }
            rebuild();
          }),
          KeyedSubtree(
            key: ValueKey("amount-${f['accountId']}"),
            child: input(
              f,
              'amount',
              'Amount ($unit)',
              numeric: true,
              check: (text) => _amountError(text, unit),
              changed: (_) => rebuild(),
            ),
          ),
          if (transfer) ...[
            pick(
              f,
              'toId',
              'To account',
              Map.of(choices)..remove(f['accountId']),
              (_) {
                f.remove('toAmount');
                rebuild();
              },
            ),
            if (exchange)
              KeyedSubtree(
                key: ValueKey("receipt-${f['toId']}-${f['accountId']}"),
                child: input(
                  f,
                  'toAmount',
                  "Received (${target['currency']})",
                  numeric: true,
                  check: (text) => _amountError(text, target['currency']),
                ),
              ),
            KeyedSubtree(
              key: ValueKey("fee-${f['accountId']}"),
              child: input(
                f,
                'fee',
                'Fee ($unit)',
                numeric: true,
                optional: true,
                check: (v) =>
                    v.trim().startsWith('-') ? 'Use zero or more' : null,
              ),
            ),
          ],
          if (canSplit)
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(_t('Split by category')),
              value: split,
              onChanged: (enabled) {
                if (enabled) {
                  f['splits'] = <Json>[
                    {
                      if (f['category'] != null) 'category': f['category'],
                      if (f['subcategory'] != null)
                        'subcategory': f['subcategory'],
                    },
                    {},
                  ];
                } else {
                  f.remove('splits');
                }
                rebuild();
              },
            ),
          if (split)
            KeyedSubtree(
              key: ValueKey('splits-${f['accountId']}'),
              child: _splitEditor(f, unit, rebuild),
            )
          else if (!transfer) ...[
            input(
              f,
              'category',
              'Category',
              optional: true,
              check: _categoryError,
            ),
            input(
              f,
              'subcategory',
              'Subcategory (optional)',
              optional: true,
              check: _categoryError,
            ),
          ],
          input(
            f,
            'tags',
            'Tags (optional)',
            optional: true,
            hint: 'Separate with commas',
            check: _tagsError,
          ),
          input(f, 'shop', 'Merchant', optional: true),
          input(f, 'rail', 'Payment method', optional: true),
          input(f, 'note', 'Note', optional: true, lines: 2),
          if (!savingDraft) ...home.access(f, rebuild),
          if (files.isNotEmpty) ...[
            pick(
              f,
              'documentId',
              'Attachment',
              {'': 'None', for (final file in files) file['id']: file['name']},
              (_) => rebuild(),
              optional: true,
            ),
            if ((f['documentId'] ?? '') != '')
              Text(
                'Anyone who can see this entry can read its attachment.',
                style: muted,
              ),
          ],
          Text(
            savingDraft
                ? _t(
                    'Private drafts stay on this device until you choose Post. Signing out removes them.',
                  )
                : 'Posting updates your accounts. Correct a posted entry by reversing it.',
            style: muted,
          ),
          if (home.canQueue && !savingDraft)
            Text(
              'If the connection fails, private entries can keep a link to an uploaded receipt until you sync.',
              style: muted,
            ),
          gap(),
        ];
      },
      (form) async {
        final account = home.record(form['accountId']);
        if (account == null || !home.owns(account) || home.archived(account)) {
          throw const ApiFailure(
            'The selected account is no longer available.',
          );
        }
        final data = _journalPayload(form, account['currency']);
        if (data['documentId'] != null) {
          final doc = home.documents
              .where((d) => d['id'] == data['documentId'])
              .firstOrNull;
          data.addAll(journalReceipt(doc, home.me['id']));
          if (!savingDraft &&
              data['kind'] == 'expense' &&
              doc?['review'] != null) {
            final date = DateTime.tryParse("${data['date']}T00:00:00Z");
            final matches = <Json>[];
            for (final r in home.history) {
              if (!home.owns(r) || r['kind'] != 'expense') {
                continue;
              }
              if (r['documentId'] == data['documentId']) {
                throw const ApiFailure(
                  'This receipt is already attached. Open the existing expense.',
                );
              }
              if (date == null ||
                  r['accountId'] != data['accountId'] ||
                  r['currency'] != account['currency']) {
                continue;
              }
              final day = DateTime.tryParse("${r['date']}T00:00:00Z");
              if (day != null &&
                  day.difference(date).inDays.abs() <= 2 &&
                  (_amount(r['amount']) - _amount(data['amount'])).isZero) {
                matches.add(r);
              }
            }
            if (matches.length > 100) {
              throw const ApiFailure(
                'Review matching expenses in your history before posting.',
              );
            }
            if (matches.isNotEmpty) {
              final known = draft?['documentId'] == data['documentId']
                  ? reviewedReceiptMatches
                  : const <String>{};
              final ids = matches.map((r) => r['id'] as String).toList()
                ..sort();
              if (ids.any((id) => !known.contains(id))) {
                final details = matches
                    .map(
                      (r) =>
                          "${r['date']} · ${r['name']} · ${money(r['amount'], r['currency'])}",
                    )
                    .join('\n');
                if (!current() ||
                    !await confirm(
                      context,
                      'Possible duplicate',
                      'These expenses match this account and amount within two days. Attach the receipt to an existing expense unless this was a separate purchase.\n\n$details',
                      proceed: 'Create separate expense',
                    ) ||
                    !mounted ||
                    !current()) {
                  throw const _KeepDraft();
                }
              }
              data['receiptMatches'] = ids;
            }
          }
        }
        if (savingDraft) {
          data['visibility'] = 'private';
          data.remove('memberId');
          await home.saveDraft(data, held);
          return;
        }
        final key = keys.putIfAbsent(jsonEncode(data), requestKey);
        queued = await home.postOrQueue(data, key);
      },
      button: savingDraft ? _t('Save draft') : 'Post',
      reloadOnSave: false,
    );
    if (!saved || !mounted) {
      return;
    }
    if (savingDraft) {
      return;
    }
    if (queued) {
      notice(context, _pendingNotice);
    } else {
      await home.reload();
    }
  }
}

class _JournalState extends _FinancePage<_Journal> {
  _DashboardState get home => widget.dashboard;
  @override
  LedgerApi get api => home.api;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _finance('transactions', {
    'scope': home.scope,
    'limit': '50',
    if (cursor.isNotEmpty) 'cursor': cursor,
  });
  final reversals = <String, String>{};
  bool reversing = false;

  @override
  void didUpdateWidget(_Journal oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.revision != widget.revision) {
      unawaited(load());
    }
  }

  Future<void> reverse(Json entry) async {
    if (reversing || entry['canReverse'] != true) {
      return;
    }
    final current = home.scopeGuard();
    if (!current()) {
      return;
    }
    final id = entry['id'] as String;
    if (!await confirm(
          context,
          'Reverse this entry?',
          "${entry['name']} · ${entry['currency']} ${entry['amount']}\nThis posts a linked reversal and updates your balances.",
          proceed: 'Reverse',
        ) ||
        !mounted ||
        !current()) {
      return;
    }
    setState(() => reversing = true);
    try {
      await api.post(
        _finance('transactions/$id/reverse'),
        {},
        key: reversals.putIfAbsent(id, requestKey),
      );
      if (!mounted || !current()) {
        return;
      }
      await home.reload();
      if (mounted && current() && home.warning.isNotEmpty) {
        await load();
      }
    } catch (e) {
      if (current()) {
        await fail(e);
      }
    } finally {
      if (mounted) {
        setState(() => reversing = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final entries = rows(result['transactions']);
    String value(dynamic v) => home.masked ? '••••' : v.toString();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (home.shared)
          actionButton(
            'Switch to My view',
            Icons.person_outline,
            () => home.reload(household: false),
          )
        else
          actionButton(
            home.mine.isEmpty ? 'Add account' : 'New entry',
            Icons.add,
            home.loading ||
                    fetching ||
                    reversing ||
                    home.syncing ||
                    (error != null && !(offlineFailure && home.canQueue))
                ? null
                : home.postEntry,
          ),
        gap(),
        if (home.canQueue && home.mine.isNotEmpty) ...[
          OutlinedButton.icon(
            onPressed: home.loading || home.syncing || reversing || fetching
                ? null
                : () => home.postEntry(savingDraft: true),
            icon: const Icon(Icons.edit_note),
            label: Text(_t('New private draft')),
          ),
          gap(),
        ],
        if (reversing) const LinearProgressIndicator(),
        ...home.outbox(detailed: true),
        progress,
        if (!fetching && error == null)
          section(home.shared ? 'Shared entries' : 'Posted entries', [
            if (entries.isEmpty)
              empty('Journal entries and linked reversals will appear here.'),
            for (final e in entries)
              Material(
                type: MaterialType.transparency,
                child: ExpansionTile(
                  key: ValueKey(e['id']),
                  tilePadding: EdgeInsets.zero,
                  title: Text(e['name'], style: labelStyle),
                  subtitle: Text(
                    "${titleCase(e['kind'])} · ${e['date']}\n${e['currency']} ${value(e['amount'])}",
                    style: muted,
                  ),
                  children: [
                    pair(_t('Account'), home.name(e['accountId'])),
                    if (e['direction'] != null)
                      pair('Direction', titleCase(e['direction'])),
                    if (e['tags'] != null)
                      pair('Tags', (e['tags'] as List).join(', ')),
                    for (final part in rows(e['splits']))
                      pair(
                        _categoryPath(part),
                        "${e['currency']} ${value(part['amount'])}",
                      ),
                    for (final doc in home.documents.where(
                      (d) => d['id'] == e['documentId'],
                    ))
                      tile(
                        Icons.download,
                        doc['name'],
                        'Save attachment',
                        () => home.saveDocument(doc),
                      ),
                    if (e['toId'] != null)
                      pair(_t('Destination'), home.name(e['toId'])),
                    if (e['toAmount'] != null)
                      pair(
                        'Received',
                        "${e['toCurrency']} ${value(e['toAmount'])}",
                      ),
                    if (e['fee'] != null)
                      pair(_t('Fee'), "${e['currency']} ${value(e['fee'])}"),
                    if (e['rate'] != null)
                      pair(
                        "Rate · ${e['toCurrency']}/${e['currency']}",
                        value(e['rate']),
                      ),
                    pair('Visible to', home.audience(e)),
                    for (final k in [
                      'category',
                      'subcategory',
                      'shop',
                      'rail',
                      'note',
                      'postedAt',
                    ])
                      if (e[k] != null)
                        pair(switch (k) {
                          'postedAt' => 'Posted',
                          'shop' => 'Merchant',
                          'rail' => 'Payment method',
                          _ => titleCase(k),
                        }, e[k]),
                    pair('Reference', e['id']),
                    if (e['reversalOf'] != null)
                      pair('Reversal of', e['reversalOf']),
                    if (e['reversedBy'] != null)
                      pair('Reversed by', e['reversedBy']),
                    if (e['canReverse'] == true &&
                        !home.shared &&
                        !home.masked &&
                        !home.archived(e))
                      OutlinedButton.icon(
                        onPressed: reversing || home.loading
                            ? null
                            : () => reverse(e),
                        icon: const Icon(Icons.undo),
                        label: Text(_t('Reverse entry')),
                      ),
                    if (e['canReverse'] == true &&
                        !home.shared &&
                        home.archived(e))
                      Text(
                        'Restore the archived account before reversing.',
                        style: muted,
                      ),
                  ],
                ),
              ),
            paging(),
          ]),
      ],
    );
  }
}

extension _ValuationHistory on _DashboardState {
  Future<void> valuationHistory() async {
    final date = await showDatePicker(
      context: context,
      firstDate: DateTime(1900),
      lastDate: DateTime.now(),
      initialDate: DateTime.now(),
      helpText: 'Value on a date',
    );
    if (!mounted || date == null) {
      return;
    }
    await sheet('Net worth · ${day(date)}', [
      _Valuation(home: this, scope: scope, date: day(date)),
    ]);
  }
}

class _Valuation extends StatefulWidget {
  const _Valuation({
    required this.home,
    required this.scope,
    required this.date,
  });
  final _DashboardState home;
  final String scope, date;
  @override
  State<_Valuation> createState() => _ValuationState();
}

class _ValuationState extends _FinancePage<_Valuation> {
  String mode = 'recorded';
  @override
  LedgerApi get api => widget.home.api;
  @override
  Future<void> logout() => widget.home.signOut();
  @override
  String endpoint(String cursor) => _finance('valuation', {
    'as_of': widget.date,
    'scope': widget.scope,
    'mode': mode,
  });

  @override
  Widget build(BuildContext context) {
    final home = widget.home;
    if (home.scope != widget.scope) {
      return const SizedBox.shrink();
    }
    final excludes = (result['excluded'] as List? ?? []).cast<String>();
    final parts = result['values'] as Json? ?? {};
    final base = result['currency'];
    String display(dynamic amount) => home.masked ? '••••' : '$base $amount';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(home.shared ? 'Household' : 'My view', style: muted),
        gap(6),
        Wrap(
          spacing: 8,
          children: [
            for (final choice in ['recorded', 'corrected'])
              ChoiceChip(
                selected: choice == mode,
                showCheckmark: false,
                label: Text(choice == 'recorded' ? 'As recorded' : 'Corrected'),
                onSelected: (_) {
                  if (mode == choice) {
                    return;
                  }
                  mode = choice;
                  load();
                },
              ),
          ],
        ),
        Text(
          mode == 'recorded'
              ? 'Uses entries and prices known at the time.'
              : 'Includes later price corrections and backdated transactions.',
          style: muted,
        ),
        gap(),
        progress,
        if (!fetching && error == null)
          if ((result['mode'] ?? 'recorded') != mode)
            Text('This history view is unavailable.', style: muted)
          else ...[
            amountLabel(display(result['netWorth'])),
            Text("As of ${result['asOf']}", style: muted),
            if (result['snapshotRevision'] != null)
              Text(
                "Snapshot revision ${result['snapshotRevision']}",
                style: muted,
              ),
            if (result['earliest'] != null)
              Text("Available since ${result['earliest']}", style: muted),
            gap(),
            if (result['partial'] == true) ...[
              Text('Incomplete valuation', style: TextStyle(color: amber)),
              for (final id in excludes)
                pair(
                  home.record(id)?['name'] ?? 'Historical holding',
                  'Excluded',
                ),
              gap(),
            ],
            for (final e in parts.entries)
              pair(
                home.record(e.key)?['name'] ?? 'Historical holding',
                display(e.value),
              ),
          ],
      ],
    );
  }
}
