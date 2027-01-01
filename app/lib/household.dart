part of 'main.dart';

const _csvFields = {
  'amount': 'Amount',
  'date': 'Date',
  'description': 'Description',
  'shop': 'Shop',
  'category': 'Category',
  'subcategory': 'Subcategory',
  'note': 'Note',
  'rail': 'Payment method',
};
const _requiredCsvFields = {'amount', 'date', 'description'};

String _guessHeader(String field, List<String> headers) {
  final choices = switch (field) {
    'amount' => [
      'amount',
      'amounts',
      'value',
      'debit',
      'debit amount',
      'withdrawal',
    ],
    'date' => ['date', 'transaction date', 'posting date', 'booking date'],
    'description' => [
      'description',
      'title',
      'name',
      'details',
      'narrative',
      'transaction description',
      'merchant',
    ],
    'shop' => ['shop', 'merchant', 'vendor'],
    'rail' => ['rail', 'payment method'],
    _ => [field],
  };
  for (final key in choices) {
    final match = headers.where((h) => h.toLowerCase() == key).firstOrNull;
    if (match != null) {
      return match;
    }
  }
  return '';
}

extension _Household on _DashboardState {
  List<Widget> rates() {
    final rates = data['rates'] as Json? ?? {};
    final codes = {
      for (final item in [...accounts, ...portfolio])
        item['currency'] as String,
      currency,
      'USD',
      'EGP',
      'KWD',
      'AED',
      'EUR',
      'GBP',
      ...rates.keys,
    };
    final manual = data['manual'] as Json? ?? {};
    final time = DateTime.tryParse(data['ratesAt'] ?? '')?.toLocal();
    return [
      section('Quote schedule', [
        pair('Base currency', currency),
        pair(_t('Refresh'), 'Every 6 hours'),
        if (time != null && time.year > 2000) ...[
          pair('Last update', DateFormat('d MMM, HH:mm').format(time)),
          pair(
            'Next check',
            DateFormat('d MMM, HH:mm')
                .format(time.add(const Duration(hours: 6))),
          ),
          if (DateTime.now().difference(time) > const Duration(hours: 6))
            Text(
              'Last saved rates are in use.',
              style: TextStyle(color: amber),
            ),
        ] else
          Text('Awaiting the first currency update.', style: muted),
        gap(),
        actionButton(
          'Convert an amount',
          Icons.currency_exchange,
          () => convert('USD'),
        ),
      ]),
      section('One unit in $currency', [
        for (final c in codes.where((s) => s != currency))
          tile(
            Icons.payments_outlined,
            c,
            manual.containsKey(c)
                ? 'Manual override'
                : rates[c] == null
                ? 'Not valued'
                : 'Cached quote',
            () => convert(c),
            trailing: rates[c]?.toString() ?? 'Missing',
            tint: rates[c] == null ? amber : mint,
          ),
      ]),
    ];
  }

  Future<void> convert(String code) async {
    final manual = data['manual'] as Json? ?? {};
    await edit(
      'Exchange rates',
      {'currency': code, 'amount': '1', 'rate': manual[code] ?? ''},
      (context, f, rebuild) {
        final rate = _amount(f['rate']).positive
            ? _amount(f['rate'])
            : _amount(data['rates']?[f['currency']]);
        return [
          section('Convert to $currency', [
            pick(
              f,
              'currency',
              'From',
              options(widget.currencies.where((c) => c != currency)),
              (v) {
                f['rate'] = manual[v] ?? '';
                rebuild();
              },
            ),
            input(
              f,
              'amount',
              'Amount',
              numeric: true,
              changed: (_) => rebuild(),
            ),
            amountLabel(
              rate.positive
                  ? money(_amount(f['amount']) * rate, currency)
                  : 'Missing quote',
            ),
          ]),
          if (owner)
            section('Manual quote', [
              KeyedSubtree(
                key: ValueKey(f['currency']),
                child: input(
                  f,
                  'rate',
                  '$currency for 1 ${f['currency']}',
                  numeric: true,
                  optional: true,
                  changed: (_) => rebuild(),
                ),
              ),
              Text(
                'Leave blank to restore the cached rate. Changes affect the whole household.',
                style: muted,
              ),
            ]),
        ];
      },
      (f) async {
        if (owner) {
          await api.post('rates', {
            'currency': f['currency'],
            'rate': f['rate'] ?? '',
          });
        }
      },
      button: owner ? 'Save quote' : 'Done',
    );
  }

  List<Widget> family() => [
    section(data['household'], [
      for (final m in members)
        tile(
          Icons.person_outline,
          m['name'],
          m['restricted'] == true ? 'Restricted member' : titleCase(m['role']),
          null,
        ),
    ]),
    section(_t('Access'), [
      tile(
        Icons.shield_outlined,
        _t('Manage sharing'),
        'Set visibility for accounts and individual items.',
        () => navigate('Sharing'),
      ),
    ]),
  ];
}

extension _OwnerTools on _SettingsHubState {
  List<Json> get members =>
      rows(result['members']).where((m) => m['disabled'] != true).toList();

  VoidCallback closeThen(VoidCallback action) => () {
    Navigator.of(context).pop();
    if (sessionActive) {
      action();
    }
  };

  Future<void> remove(String type, String id, String name) async {
    if (!sessionActive || !owner) {
      return;
    }
    final approved = await confirm(
      context,
      'Remove $name?',
      type == 'members'
          ? 'This ends access and signs the member out on all devices. You can invite them again later.'
          : 'This invitation link will stop working.',
    );
    if (!approved || !sessionActive || !owner) {
      return;
    }
    await run(() async {
      await api.request('$type/$id', method: 'DELETE');
      await reload();
    });
  }

  List<Widget> directoryEntries() {
    final data = result;
    return [
      section(data['household'], [
        for (final m in members)
          tile(
            Icons.person_outline,
            m['name'],
            '${m['email']} · ${m['restricted'] == true ? 'Restricted member' : titleCase(m['role'])}',
            owner && m['id'] != me['id'] ? () => manageMember(m) : null,
            trailing: owner && m['id'] != me['id'] ? 'Manage' : null,
          ),
        if (owner) ...[
          gap(),
          actionButton(_t('Invite member'), Icons.person_add_outlined, invite),
          OutlinedButton.icon(
            icon: const Icon(Icons.admin_panel_settings_outlined),
            label: Text(_t('Household access')),
            onPressed: () => householdAccess(),
          ),
        ],
      ]),
      if (owner && rows(data['members']).any((m) => m['disabled'] == true))
        section('Removed members', [
          for (final m in rows(
            data['members'],
          ).where((m) => m['disabled'] == true))
            tile(
              Icons.person_off_outlined,
              m['name'],
              m['email'],
              () => invite(address: m['email']),
              trailing: 'Reinvite',
              tint: amber,
            ),
        ]),
      if (owner)
        section(_t('Pending invitations'), [
          if (rows(data['invites']).isEmpty) empty('No pending invitations.'),
          for (final r in rows(data['invites']))
            tile(
              Icons.mail_outline,
              r['email'],
              [
                'Expires ${humanDay(r['expires'])}',
                if (r['role'] != null) _roles[r['role']],
                if (r['financeEnabled'] == false) 'Finance disabled',
                r['delivery'],
              ].whereType<String>().join(' · '),
              () => remove('invites', r['id'], r['email']),
              trailing: 'Revoke',
              tint: amber,
            ),
        ]),
    ];
  }

  Future<void> manageMember(Json member) => sheet(member['name'], [
    Text(member['email'], style: muted),
    tile(
      Icons.manage_accounts_outlined,
      _t('Member access'),
      'Role, storage, Finance and ownership',
      closeThen(() => householdAccess(member: member['id'])),
    ),
    tile(
      Icons.key_outlined,
      'Reset password',
      'Set a new password and sign out this member',
      closeThen(() async {
        final changed = await edit(
          'Reset password',
          <String, dynamic>{},
          (context, f, rebuild) => [
            Text(
              "Reset the password for ${member['email']}. Share it privately. They will be signed out on every device.",
              style: muted,
            ),
            gap(),
            input(f, 'currentPassword', 'Your current password', secret: true),
            input(
              f,
              'code',
              'Your authenticator or recovery code, if enabled',
              optional: true,
              secret: true,
            ),
            input(
              f,
              'password',
              'New password',
              secret: true,
              check: (v) => v.length < 12 ? 'At least 12 characters' : null,
            ),
            input(
              f,
              'confirmation',
              'Confirm password',
              secret: true,
              check: (v) => v != f['password'] ? 'Passwords must match' : null,
            ),
          ],
          (f) async {
            await api.post("members/${member['id']}/reset", f);
          },
          button: 'Set password',
        );
        if (changed && mounted) {
          notice(context, 'Password updated.');
        }
      }),
    ),
    tile(
      Icons.person_remove_outlined,
      'Remove member',
      'End access. You can invite them again later.',
      closeThen(() => remove('members', member['id'], member['name'])),
      tint: coral,
    ),
  ]);
  Future<void> invite({String? address}) async {
    Json? result;
    final done = await edit(
      address == null ? 'Invite a member' : 'Reinvite member',
      {'email': ?address, 'role': 'member', 'financeEnabled': true},
      (context, f, rebuild) => [
        section('Email invitation', [
          if (address == null)
            input(
              f,
              'email',
              'Email address',
              keyboard: TextInputType.emailAddress,
            )
          else ...[
            Text(address, style: labelStyle),
            gap(),
          ],
          Text(
            'Your invitation expires in seven days. New members choose their own password and see finances you explicitly share.',
            style: muted,
          ),
          gap(),
          pick(f, 'role', 'Role', _roles, (_) => rebuild()),
          _toggle(f, 'financeEnabled', 'Finance access', rebuild),
        ]),
      ],
      (f) async {
        result = await api.post('invites', f);
      },
      button: 'Create invitation',
    );
    if (!done || !mounted) {
      return;
    }
    final link = result?['link'] as String?;
    await sheet(
      result?['sent'] == true ? 'Invitation emailed' : 'Invitation created',
      [
        if (address == null && link != null && link.isNotEmpty) ...[
          Text(
            'Share this private invitation only with its intended recipient.',
            style: muted,
          ),
          gap(),
          SelectableText(link),
          gap(),
          actionButton('Copy invitation', Icons.copy, () async {
            await Clipboard.setData(ClipboardData(text: link));
            if (mounted) {
              notice(context, 'Invitation copied.');
            }
          }),
        ] else
          Text(
            'The recipient can accept the invitation in their email.',
            style: muted,
          ),
      ],
    );
  }
}

extension _FinanceSharing on _DashboardState {
  List<Widget> sharing() => [
    Text(
      'Each family member controls their own items. Private items are visible only to you.',
      style: muted,
    ),
    gap(),
    if (shared)
      TextButton(
        onPressed: () => reload(household: false),
        child: const Text('Show my private items'),
      ),
    for (final group in ['Accounts', 'Investments', 'Other entries'])
      section(group, [
        for (final r
            in records
                .where(owns)
                .where((r) => !_posted(r) && !archived(r))
                .where(
                  (r) => group == 'Accounts'
                      ? r['kind'] == 'account'
                      : group == 'Investments'
                      ? holdings.contains(r['kind'])
                      : r['kind'] != 'account' && !holdings.contains(r['kind']),
                )
                .take(limit))
          tile(
            Icons.lock_outline,
            r['name'],
            titleCase(r['kind']),
            () => edit(
              'Manage sharing',
              r,
              (context, f, rebuild) => [
                section(r['name'], [
                  ...access(f, rebuild),
                  Text(
                    'Review any linked documents before sharing.',
                    style: muted,
                  ),
                ]),
              ],
              (f) async {
                f.remove('nextDate');
                f.remove('hasHistory');
                await api.request('records/${r['id']}', method: 'PUT', body: f);
              },
            ),
            trailing: audience(r),
            tint: r['visibility'] == 'private' ? lilac : mint,
          ),
      ]),
    if (records.length > limit)
      TextButton(
        onPressed: () => updateView(() => limit += 60),
        child: const Text('Show more'),
      ),
  ];
  List<Widget> alerts() => [
    if (warning.isNotEmpty) Text(warning, style: TextStyle(color: coral)),
    ...reminders(),
    if (!shared && !masked) _MarketAlerts(home: this, current: scopeGuard()),
    section(_t('Upcoming payments'), [
      if (upcoming.isEmpty) empty('No upcoming payments.'),
      ...upcoming.map(scheduleRow),
    ]),
    section(_t('Budgets'), [
      for (final r in ofKind('budget')) budgetCard(r, budgetFor(r)),
      if (ofKind('budget').isEmpty) empty('No monthly limits set.'),
    ]),
    if (portfolio.where(_isMetal).any(missingPrice))
      tile(
        Icons.layers_outlined,
        'Missing metal prices',
        'Unpriced gold and silver are excluded from your total.',
        () => navigate('Investments'),
        tint: amber,
      ),
    if (portfolio.where(trackedStock).any(missingPrice))
      tile(
        Icons.show_chart,
        'Missing stock prices',
        'Unpriced shares are excluded from your total.',
        () => navigate('Investments'),
        tint: amber,
      ),
    if ([...accounts, ...portfolio].any(missingRate))
      tile(
        Icons.warning_amber,
        'Missing currency quotes',
        'Some balances are excluded.',
        () => navigate('Exchange rates'),
        tint: amber,
      ),
  ];
  List<Widget> files() => [
    ...receiptShelf(),
    section(_t('Receipts & statements'), [
      actionButton(
        _t('Scan a receipt'),
        Icons.document_scanner_outlined,
        () => upload(scan: true),
      ),
      gap(),
      OutlinedButton.icon(
        onPressed: () => upload(),
        icon: const Icon(Icons.attach_file),
        label: Text(_t('Upload JPG, PNG or PDF')),
      ),
      if (documents.isEmpty) empty('No documents in this view.'),
      for (final d in documents)
        tile(
          Icons.description_outlined,
          d['name'],
          '${humanDay(d['created'])} · ${format(number(d['size']) / 1024, digits: 0)} KB',
          () => sheet(d['name'], [
            if (d['revision'] != null) pair('Revision', "${d['revision']}"),
            if (d['sha256'] != null) ...[
              Text('SHA-256', style: muted),
              SelectableText(d['sha256'], style: muted),
            ],
            if (d['review'] != null) ...receiptSummary(d['review']),
            tile(
              Icons.download,
              _t('Download'),
              'Choose a folder on this device',
              closeThen(() => saveDocument(d)),
            ),
            if (owns(d) &&
                records.any((r) => _posted(r) && r['documentId'] == d['id']))
              Text(
                'A posted entry preserves this document and its review.',
                style: muted,
              )
            else if (owns(d)) ...[
              if (d['revision'] != null && d['sha256'] != null) ...[
                tile(
                  Icons.fact_check_outlined,
                  _t('Review receipt'),
                  'Items, totals and printed details',
                  closeThen(
                    () => reviewReceipt(d, d['review'] ?? <String, dynamic>{}),
                  ),
                ),
                tile(
                  Icons.find_replace,
                  'Replace document',
                  'Keep the previous revision',
                  closeThen(() => replaceDocument(d)),
                ),
              ],
              tile(
                Icons.receipt_long,
                'Attach to new expense',
                'Review and choose an account',
                closeThen(
                  () => useReceipt(d, d['review'] ?? <String, dynamic>{}),
                ),
              ),
              tile(
                Icons.delete_outline,
                'Remove document',
                '',
                closeThen(() => remove('documents', d['id'], d['name'])),
                tint: coral,
              ),
            ],
          ]),
        ),
    ]),
    section('Statements', [
      tile(
        Icons.upload_file,
        'Import expenses',
        'Review CSV, Excel (.xlsx) or text PDF',
        importCsv,
      ),
      tile(
        Icons.download,
        'Export activity',
        'Filter by date and category',
        exportCsv,
      ),
    ]),
  ];
  Future<void> saveDocument(Json doc) => run(() async {
    if (await api.downloadDocument(doc) && mounted) {
      notice(context, 'Saved on this device.');
    }
  });
  Future<void> upload({bool scan = false}) async {
    if (!sessionActive || masked) {
      return;
    }
    if (shared) {
      notice(context, 'Switch to My view to upload a private document.');
      return;
    }
    final view = scopeGuard();
    final revision = ++_uploadRevision;
    bool current() => view() && !masked && revision == _uploadRevision;
    bool camera = false;
    if (scan) {
      final selected = await showAppSheet<bool>(
        context: context,
        builder: (c) => SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(18),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(_t('Scan a receipt'), style: heading),
                if (canQueue && data['sync']?['scanWrites'] == true)
                  Text(
                    _t(
                      'If the connection drops, this scan will stay on the device until you retry.',
                    ),
                    style: muted,
                  ),
                gap(),
                Text(
                  'Keep all four corners in frame. The selected image will be sent to your household server for text recognition.',
                  style: muted,
                ),
                if (canQueue && localReceipts.isNotEmpty)
                  tile(
                    Icons.receipt_long_outlined,
                    _t('Receipts on this device'),
                    '${localReceipts.length}',
                    () {
                      Navigator.pop(c);
                      if (current()) {
                        navigate('Documents');
                      }
                    },
                  ),
                tile(
                  Icons.camera_alt_outlined,
                  _t('Take a photo'),
                  'Open your camera',
                  () => Navigator.pop(c, true),
                ),
                tile(
                  Icons.photo_outlined,
                  _t('Choose a file'),
                  'Select a saved receipt',
                  () => Navigator.pop(c, false),
                ),
              ],
            ),
          ),
        ),
      );
      if (selected == null || !current()) {
        return;
      }
      camera = selected;
    }
    await run(() async {
      final upload = await pickFile(camera: camera);
      if (upload == null || !current()) {
        return;
      }
      final options = await scanOptions(upload, scan, current);
      if (!current() || options == null) {
        return;
      }
      final local = scan && canQueue && data['sync']?['scanWrites'] == true;
      final fields = <String, String>{
        'scan': scan ? '1' : '0',
        ...options,
        if (local) 'scanKey': requestKey(),
        if (local) 'scanDevice': api.syncDevice,
      };
      Json result;
      try {
        result = await api.upload('documents', upload, fields);
      } on ApiFailure catch (e) {
        if (!e.network || !local || !current() || !canQueue) {
          rethrow;
        }
        await storeReceipt(upload, fields);
        if (current() && mounted) {
          notice(
            context,
            _t(
              'Receipt saved on this device. Open Documents to read it when connected.',
            ),
          );
        }
        return;
      }
      await finishReceipt(upload, result, scan, current);
    });
  }

  Future<void> finishReceipt(
    Upload upload,
    Json result,
    bool scan,
    bool Function() current,
  ) async {
    if (!current()) {
      return;
    }
    final document = result['document'] as Json;
    if (!owns(document)) {
      return;
    }
    verifyDocument(upload, document);
    await reload();
    if (!mounted || !current() || ModalRoute.isCurrentOf(context) != true) {
      return;
    }
    if (!scan) {
      notice(
        context,
        result['duplicate'] == true
            ? 'This file matches an existing document.'
            : 'Document uploaded.',
      );
      return;
    }
    final receipt = result['receipt'] as Json? ?? {};
    if (document['revision'] != null && document['sha256'] != null) {
      await reviewReceipt(
        document,
        receipt,
        duplicate: result['duplicate'] == true,
        openDraft: true,
        file: upload,
      );
    } else {
      await useReceipt(document, receipt);
    }
  }

  Future<void> useReceipt(Json document, Json receipt) async {
    if (!sessionActive || !owns(document) || masked) {
      return;
    }
    final current = scopeGuard();
    if (history.any(
      (r) =>
          owns(r) &&
          r['documentId'] == document['id'] &&
          document['id'] != null,
    )) {
      notice(
        context,
        'This receipt is already attached to a transaction. Open the original entry to review it.',
      );
      return;
    }
    final code = receipt['currency'] as String? ?? '';
    final accounts = mine.where((a) => code.isEmpty || a['currency'] == code);
    final total = receipt['total'] ?? receipt['amount'];
    final draft = <String, dynamic>{
      'documentId': document['id'],
      'name': receipt['merchant'] ?? '',
      if ((receipt['category'] ?? '') != '') 'category': receipt['category'],
      if ((receipt['merchant'] ?? '').toString().trim().isNotEmpty)
        'shop': receipt['merchant'],
      if ((receipt['date'] ?? '') != '') 'date': receipt['date'],
      if (total != null) 'amount': total.toString(),
      if (accounts.isNotEmpty) 'accountId': accounts.first['id'],
    };
    final merchant = (receipt['merchant'] ?? '')
        .toString()
        .toLowerCase()
        .trim();
    if (merchant.isNotEmpty) {
      final prior = history
          .where(
            (r) =>
                owns(r) &&
                _flowKind(r) == 'expense' &&
                [
                  r['shop'],
                  r['name'],
                ].any((v) => v?.toString().toLowerCase().trim() == merchant) &&
                r['category'] != null,
          )
          .firstOrNull;
      if (prior != null) {
        draft['category'] ??= prior['category'];
      }
    }
    final when = DateTime.tryParse("${draft['date']}T00:00:00Z");
    final candidates = history
        .where(
          (r) =>
              owns(r) &&
              !_posted(r) &&
              !archived(r) &&
              r['kind'] == 'expense' &&
              (code.isEmpty || r['currency'] == code) &&
              when != null &&
              (DateTime.tryParse("${r['date']}T00:00:00Z")
                          ?.difference(when)
                          .inDays
                          .abs() ??
                      99) <=
                  2 &&
              (_amount(r['amount']) - _amount(draft['amount'])).isZero &&
              (r['documentId'] ?? '') == '',
        )
        .toList();
    if (candidates.isNotEmpty) {
      final choice = await showAppSheet<Json>(
        context: context,
        builder: (c) => SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('Possible duplicate', style: heading),
                gap(),
                Text(
                  'A recorded expense matches this amount within two days. Select an entry to review and attach the receipt, or create a separate expense.',
                  style: muted,
                ),
                for (final candidate in candidates)
                  tile(
                    Icons.receipt_long,
                    candidate['name'],
                    '${candidate['date']} · ${name(candidate['accountId'])} · ${audience(candidate)}',
                    () => Navigator.pop(c, candidate),
                    trailing: money(candidate['amount'], candidate['currency']),
                  ),
                gap(),
                actionButton(
                  'Create separate expense',
                  Icons.add,
                  () => Navigator.pop(c, <String, dynamic>{}),
                ),
              ],
            ),
          ),
        ),
      );
      if (!mounted || !current() || choice == null) {
        return;
      }
      if (choice.isNotEmpty) {
        await recordEditor(
          'expense',
          existing: {...choice, 'documentId': draft['documentId']},
        );
        return;
      }
    }
    if (receipt['duplicate'] == true &&
        candidates.isEmpty &&
        !await confirm(
          context,
          'Possible duplicate',
          'A transaction within two days has this amount. Check your history first. Create a separate expense?',
          proceed: 'Continue',
        )) {
      return;
    }
    if (!mounted || !current()) {
      return;
    }
    if (accounts.isEmpty && code.isNotEmpty) {
      notice(
        context,
        'Add an active $code account before posting this receipt.',
      );
      return;
    }
    if ((total ?? '') == '') {
      notice(
        context,
        'Review this receipt manually. A total could not be read.',
      );
    }
    if (document['revision'] != null && accounts.isNotEmpty) {
      await postEntry(
        draft: draft,
        receiptCurrency: code,
        reviewedReceiptMatches: {for (final r in candidates) r['id'] as String},
      );
    } else {
      await recordEditor('expense', draft: draft);
    }
  }

  Future<void> exportCsv() async {
    if (masked) {
      notice(context, 'Show amounts on Overview to export activity.');
      return;
    }
    await edit(
      'Export activity',
      {
        if (page != 'Activity') ...{
          'from': page == 'Reports'
              ? day(reportRange.start)
              : day(DateTime(period.year, period.month)),
          'to': page == 'Reports'
              ? day(reportRange.end)
              : day(DateTime(period.year, period.month + 1, 0)),
        },
        'kind': page == 'Activity' && filter != 'All' ? filter : '',
        'accountId': page == 'Activity'
            ? accountFilter
            : page == 'Reports'
            ? reportAccount
            : '',
        'q': page == 'Activity' ? query.trim() : '',
      },
      (context, f, rebuild) => [
        section('CSV filters', [
          dateInput(context, f, 'from', 'Start date', rebuild, optional: true),
          dateInput(context, f, 'to', 'End date', rebuild, optional: true),
          pick(
            f,
            'accountId',
            'Account',
            accountOptions,
            (_) => rebuild(),
            optional: true,
          ),
          pick(
            f,
            'kind',
            'Type',
            {
              '': 'All transactions',
              for (final k in [...transactions, 'fee', 'refund', 'adjustment'])
                k: titleCase(k),
            },
            (_) => rebuild(),
            optional: true,
          ),
          input(f, 'category', 'Category (optional)', optional: true),
          input(f, 'q', 'Search (optional)', optional: true),
          Text(
            shared ? 'Household items only' : 'All activity visible to you',
            style: muted,
          ),
        ]),
      ],
      (f) async {
        final query = Uri(queryParameters: {'scope': scope, ...f}).query;
        if (!await api.download(
          'export?$query',
          'LifeOS-${f['from'] ?? 'activity'}.csv',
        )) {
          throw const ApiFailure('Export cancelled.');
        }
      },
      button: 'Choose where to save',
    );
  }

  Future<void> importCsv() async {
    final current = scopeGuard();
    if (masked) {
      notice(context, 'Show amounts on Overview to import expenses.');
      return;
    }
    if (mine.isEmpty) {
      notice(context, 'Add an account to import expenses.');
      return;
    }
    await run(() async {
      final original = await pickFile(anyFile: true, maxBytes: 8 * 1024 * 1024);
      if (original == null || !current() || masked || mine.isEmpty) {
        return;
      }
      bool scanned = false, cached = false;
      final file = await stageStatement(
        original,
        chooseSheet: (preview) async {
          if (!current() || masked || !mounted) return null;
          SheetChoice? choice;
          final ok = await edit(
            'Choose statement data',
            {'sheet': preview.names.first, 'header': '1', 'cached': false},
            (context, f, rebuild) => [
              pick(
                f,
                'sheet',
                'Worksheet',
                options(preview.names),
                (_) => rebuild(),
              ),
              pick(f, 'header', 'Row containing the column names', {
                for (var n = 1; n <= 100; n++) n.toString(): 'Row $n',
              }, (_) => rebuild()),
              if (preview.formulas)
                SwitchListTile(
                  title: const Text('Allow saved formula results'),
                  subtitle: const Text(
                    'The last values saved by Excel may be stale. No formulas will run. Review every amount before importing.',
                  ),
                  value: f['cached'] == true,
                  onChanged: (value) {
                    f['cached'] = value;
                    rebuild();
                  },
                ),
            ],
            (f) async {
              cached = f['cached'] == true;
              choice = (
                sheet: f['sheet'] as String,
                header: int.parse(f['header']),
                cached: cached,
              );
            },
            button: 'Preview rows',
            reloadOnSave: false,
          );
          return ok ? choice : null;
        },
        approveScan: (pages) async {
          if (!current() || masked || !mounted) return false;
          scanned = await confirm(
            context,
            'Recognize scanned pages?',
            'Send $pages page images to your LifeOS server for text recognition. Images are processed in memory and are not added to your documents. Check amounts against the original before posting.',
          );
          return scanned;
        },
        scanPage: (page) async {
          if (!current() || masked) {
            throw const ApiFailure('Reopen Finance to scan.');
          }
          final response = await api.upload('v1/finance/statement-ocr', page, {
            'statementOCR': '1',
          });
          return response['text'] as String;
        },
      );
      if (file == null || !current() || masked || mine.isEmpty) {
        return;
      }
      final pdfStatement = original.name.toLowerCase().endsWith('.pdf');
      if (file.bytes.length > 512 * 1024) {
        throw const ApiFailure('Use a CSV up to 512 KiB.');
      }
      final checksum = sha256.convert(file.bytes).toString();
      final info = await api.upload('import', file, {
        'accountId': mine.first['id'],
        'inspect': '1',
        'confirm': '0',
        'sha256': checksum,
      });
      if (!current() || masked || mine.isEmpty) {
        return;
      }
      if (info['sha256'] != checksum || info['headers'] is! List) {
        throw const ApiFailure(
          'File verification failed. Choose the CSV again.',
        );
      }
      final headers = (info['headers'] as List)
          .cast<String>()
          .where(
            (h) =>
                !const {'kind', 'currency', 'tags'}.contains(h.toLowerCase()),
          )
          .toList();
      var draft = <String, dynamic>{
        'accountId': mine.first['id'],
        'debitSign': 'positive',
        for (final field in _csvFields.keys)
          field: _guessHeader(field, headers),
      };
      if (draft['shop'] == draft['description']) {
        draft['shop'] = '';
      }
      while (current() && !masked) {
        late Map<String, String> fields;
        late Json preview;
        final selected = await edit(
          'Map statement columns',
          draft,
          (context, f, rebuild) => [
            section(original.name, [
              if (scanned || cached)
                Text(
                  scanned
                      ? 'Scanned pages can contain missing rows or incorrect amounts. Compare with the original.'
                      : 'Saved formula results may be stale. Check them against your statement.',
                ),
              if (pdfStatement)
                Text(
                  'Only rows with an unambiguous date and a negative amount or explicit debit marker are staged. Compare the extracted rows with your statement. Credits and unreadable lines are omitted.',
                  style: muted,
                ),
              pick(f, 'accountId', 'Pay from', myAccounts, (_) => rebuild()),
              if (!pdfStatement)
                pick(f, 'debitSign', 'How are expenses shown?', const {
                  'positive': 'Positive amounts · expense-only or debit column',
                  'negative': 'Negative amounts · skip positive credits',
                }, (_) => rebuild()),
              Text(
                'Choose which columns contain each value. Use an ISO date such as 2026-12-31.',
                style: muted,
              ),
              gap(),
              for (final field in _csvFields.entries)
                pick(
                  f,
                  field.key,
                  field.value,
                  {
                    if (!_requiredCsvFields.contains(field.key))
                      '': 'Ignore column',
                    ...options(headers),
                  },
                  (_) => rebuild(),
                  optional: !_requiredCsvFields.contains(field.key),
                ),
              Text('Staged rows · SHA-256', style: muted),
              SelectableText(checksum, style: muted),
            ]),
          ],
          (f) async {
            draft = f;
            final mapping = {
              for (final field in _csvFields.keys)
                if ((f[field] ?? '') != '') field: f[field] as String,
            };
            if (mapping.values.toSet().length != mapping.length) {
              throw const ApiFailure('Use each CSV column only once.');
            }
            fields = {
              'accountId': f['accountId'],
              'sha256': checksum,
              'mapping': jsonEncode(mapping),
              'debitSign': f['debitSign'] ?? 'positive',
            };
            preview = await api.upload('import', file, {
              ...fields,
              'confirm': '0',
            });
            if (preview['sha256'] != checksum ||
                (preview['previewHash'] ?? '') == '') {
              throw const ApiFailure(
                'Preview verification failed. Choose the CSV again.',
              );
            }
          },
          button: 'Preview rows',
          reloadOnSave: false,
        );
        if (!selected || !current()) {
          return;
        }
        final items = rows(preview['rows']);
        final valid = items.where((t) => t['status'] == 'valid').length;
        final noun = valid == 1 ? 'expense' : 'expenses';
        var imported = 0;
        final eligible = <int>{
          for (final (i, r) in items.indexed)
            if (r['status'] == 'valid') i,
        };
        final chosen = Set<int>.from(eligible);
        int page = 0;
        const pageSize = 20;
        final saved = await edit(
          'Review import',
          {},
          (context, f, rebuild) => [
            section('${items.length} rows', [
              Text(myAccounts[fields['accountId']] ?? '', style: labelStyle),
              Text(
                '${chosen.length} of $valid eligible private $noun selected. Flagged, duplicate and invalid rows are excluded. Check amounts and currency before importing.',
                style: muted,
              ),
              if (valid > 0)
                Wrap(
                  children: [
                    TextButton(
                      onPressed: () {
                        chosen.addAll(eligible);
                        rebuild();
                      },
                      child: const Text('Select eligible'),
                    ),
                    TextButton(
                      onPressed: () {
                        chosen.clear();
                        rebuild();
                      },
                      child: const Text('Clear selection'),
                    ),
                  ],
                ),
              if (items.length > pageSize)
                Row(
                  children: [
                    IconButton(
                      tooltip: 'Previous rows',
                      onPressed: page == 0
                          ? null
                          : () {
                              page--;
                              rebuild();
                            },
                      icon: const Icon(Icons.chevron_left),
                    ),
                    Expanded(
                      child: Text(
                        'Page ${page + 1} of ${(items.length / pageSize).ceil()}',
                        textAlign: TextAlign.center,
                      ),
                    ),
                    IconButton(
                      tooltip: 'Next rows',
                      onPressed: (page + 1) * pageSize >= items.length
                          ? null
                          : () {
                              page++;
                              rebuild();
                            },
                      icon: const Icon(Icons.chevron_right),
                    ),
                  ],
                ),
            ]),
            for (final (index, item)
                in items.indexed.skip(page * pageSize).take(pageSize))
              ExpansionTile(
                key: ValueKey(index),
                tilePadding: EdgeInsets.zero,
                leading: Checkbox(
                  value: chosen.contains(index),
                  onChanged: !eligible.contains(index)
                      ? null
                      : (v) {
                          if (v == true) {
                            chosen.add(index);
                          } else {
                            chosen.remove(index);
                          }
                          rebuild();
                        },
                ),
                title: Text("${index + 1} · ${item['name'] ?? ''}"),
                subtitle: Text(
                  [
                    "${item['date']} · ${item['amount']} ${item['currency'] ?? ''}",
                    if ((item['merchant'] ?? '') != '') item['merchant'],
                    if (item['status'] == 'valid')
                      "${f['category$index'] ?? item['category'] ?? ''}${item['suggested'] == true && !f.containsKey('category$index') ? ' · past merchant match' : ''}"
                    else
                      item['error'] ?? item['status'],
                  ].join('\n'),
                  style: TextStyle(
                    color: eligible.contains(index) ? mint : amber,
                  ),
                ),
                children: [
                  if (eligible.contains(index))
                    Builder(
                      builder: (_) {
                        final key = 'category$index';
                        f.putIfAbsent(key, () => item['category'] ?? '');
                        return input(
                          f,
                          key,
                          'Category',
                          check: _categoryError,
                          changed: (_) => rebuild(),
                        );
                      },
                    )
                  else
                    Text(item['status']),
                ],
              ),
          ],
          (f) async {
            if (valid == 0) {
              return;
            }
            if (!current() || masked) {
              throw const ApiFailure('Reopen the import to confirm safely.');
            }
            if (chosen.isEmpty) {
              throw const ApiFailure('Select at least one eligible expense.');
            }
            final selection = <String, String>{};
            for (final i in chosen) {
              final value = (f['category$i'] ?? items[i]['category'] ?? '')
                  .toString()
                  .trim();
              if (value.isEmpty || _categoryError(value) != null) {
                throw ApiFailure('Check the category in row ${i + 1}.');
              }
              selection['$i'] = value == items[i]['category'] ? '' : value;
            }
            final payload = jsonEncode(selection);
            if (utf8.encode(payload).length > 48 * 1024) {
              throw const ApiFailure('Choose fewer edited rows per import.');
            }
            if (!await confirm(
              context,
              'Import ${chosen.length} private expenses?',
              'Only selected rows will be posted to ${myAccounts[fields['accountId']]}.',
              proceed: 'Import selected',
            )) {
              throw const ApiFailure('Import paused. No expenses were posted.');
            }
            if (!current() || masked) {
              return;
            }
            final result = await api.upload('import', file, {
              ...fields,
              'previewHash': preview['previewHash'],
              'selected': payload,
              'confirm': '1',
            });
            imported = result['imported'] ?? 0;
          },
          button: valid == 0 ? 'Change columns' : 'Confirm selected rows',
          reloadOnSave: valid > 0,
        );
        if (saved && valid > 0 && mounted && current()) {
          notice(
            context,
            'Imported $imported ${imported == 1 ? "expense" : "expenses"}.',
          );
          return;
        }
      }
    });
  }
}
