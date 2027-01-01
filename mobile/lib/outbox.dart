part of 'main.dart';

String get _pendingNotice => _t('Saved locally. Posting needs confirmation.');
String? _syncLease(Json data, String scope) {
  final Json? sync = data['sync'];
  if (sync == null ||
      sync['memberId'] != data['me']?['id'] ||
      sync['scope'] != scope ||
      (sync['deviceId'] ?? '') == '' ||
      (sync['cursor'] ?? '') == '') {
    return null;
  }
  return sync['leaseUntil'];
}

Json journalReceipt(Json? doc, String member) {
  if (doc == null ||
      doc['owner'] != member ||
      doc['revision'] is! int ||
      doc['revision'] < 1 ||
      !RegExp(r'^[a-f0-9]{64}$').hasMatch(doc['sha256'] ?? '')) {
    throw ApiFailure(
      _t('Refresh your documents before attaching this receipt.'),
    );
  }
  return {
    'documentId': doc['id'],
    'documentRevision': doc['revision'],
    'documentSha256': doc['sha256'],
  };
}

bool receiptMatches(Json body, List<Json> docs, String member) {
  final id = body['documentId'];
  if (id == null || id == '') {
    return body['documentRevision'] == null && body['documentSha256'] == null;
  }
  return body['documentRevision'] != null &&
      body['documentSha256'] != null &&
      docs.any(
        (d) =>
            d['id'] == id &&
            d['owner'] == member &&
            d['revision'] == body['documentRevision'] &&
            d['sha256'] == body['documentSha256'],
      );
}

bool _isPlan(Json body) =>
    body['kind'] == 'account' ||
    body['kind'] == 'budget' ||
    body['kind'] == 'goal' ||
    body['kind'] == 'recurring';
String _paymentAction(Json body) => _t(
  const {
        "amount": "Change once",
        "future": "Change from this date",
        "skip": "Skip this payment",
        "reset": "Reset this payment",
        "resetFuture": "Cancel scheduled amount change",
      }[body['action']] ??
      'Recurring',
);

Json privatePlanBody(Json input) {
  if (input['kind'] == 'recurring' ||
      !_isPlan(input) ||
      input['visibility'] != 'private') {
    throw const ApiFailure('Choose a private plan.');
  }
  return {
    for (final field in [
      'id',
      'version',
      'kind',
      'name',
      'visibility',
      'amount',
      'currency',
      'note',
      if (input['kind'] == 'account') ...[
        'subtype',
        'provider',
        'date',
        'rail',
        'displayOrder',
        if (input['subtype'] == 'liability') 'creditLimit',
      ] else if (input['kind'] == 'budget') ...[
        'category',
        'startMonth',
        'rollover',
        'threshold',
      ] else ...[
        'endDate',
        'saved',
        'goalArt',
      ],
    ])
      if (input[field] != null) field: input[field],
    if (input['kind'] == 'goal' && (input['saved'] ?? '') == '') 'saved': '0',
  };
}

String _queueEndpoint(Json body) => _isPlan(body) ? 'plans' : 'transactions';

extension _OfflineJournal on _DashboardState {
  int get offlineBytes =>
      (api.preferences.value['offlineMB'] as int? ?? 0) * 1024 * 1024;
  bool get validLease =>
      sessionActive &&
      (lease?.isAfter(DateTime.now()) ?? false) &&
      _syncLease(data, scope) != null &&
      api.syncDevice == data['sync']['deviceId'];
  bool get canQueue =>
      validLease &&
      !shared &&
      !masked &&
      offlineBytes > 0 &&
      !outboxUnavailable;

  void bindLease() {
    pendingTimer?.cancel();
    leaseTimer?.cancel();
    renewTimer?.cancel();
    lease = null;
    pending = [];
    localReceipts = [];
    outboxIssue = '';
    outboxUnavailable = false;
    if (data['sync'] == null) return;
    final deadline = DateTime.tryParse(_syncLease(data, scope) ?? '');
    final now = DateTime.now();
    final limit = now.add(const Duration(minutes: 15));
    final pin = DateTime.tryParse(data['financeLock']?['expiresAt'] ?? '');
    if (deadline == null || !deadline.isAfter(now)) {
      scheduleMicrotask(() {
        if (sessionActive && !validLease) api.leaseExpired?.call();
      });
      return;
    }
    lease = deadline.isBefore(limit) ? deadline : limit;
    if (pin != null && pin.isBefore(lease!)) lease = pin;
    api.syncDevice = data['sync']['deviceId'];
    final duration = lease!.difference(now);
    leaseTimer = Timer(duration, () {
      if (sessionActive) api.leaseExpired?.call();
    });
    if (duration > const Duration(minutes: 1)) {
      renewTimer = Timer(duration - const Duration(seconds: 45), () {
        if (sessionActive && resumed && !api.obscured.value && !loading) {
          unawaited(reload());
        }
      });
    }
    unawaited(readOutbox());
  }

  Json accountTerms(Json account) => {
    for (final field in const [
      'id',
      'version',
      'owner',
      'currency',
      'subtype',
      'date',
      'visibility',
      'memberId',
      'creditLimit',
      'archived',
    ])
      field: account[field],
  };
  List<Json>? termsFor(Json body) {
    if (body['kind'] == 'account') {
      if (data['sync']?['accountWrites'] != true ||
          data['sync']?['planWrites'] != true ||
          body['visibility'] != 'private' ||
          (body['currency'] ?? '') == '' ||
          (body['subtype'] ?? '') == '') {
        return null;
      }
      if ((body['id'] ?? '') == '') {
        if ((body['version'] ?? 0) != 0) return null;
        return [
          <String, dynamic>{'kind': 'account', 'currency': body['currency']},
        ];
      }
      final a = record(body['id']);
      if (a == null ||
          !owns(a) ||
          a['kind'] != 'account' ||
          a['archived'] == true ||
          a['visibility'] != 'private' ||
          a['version'] is! int ||
          a['version'] != body['version']) {
        return null;
      }
      return [accountTerms(a)];
    }
    if (body['kind'] == 'recurring') {
      final rule = record(body['id']);
      final account = record(body['accountId']);
      if (data['sync']?['scheduleWrites'] != true ||
          data['sync']?['planWrites'] != true ||
          body['visibility'] != 'private' ||
          rule == null ||
          account == null ||
          !owns(rule) ||
          !owns(account) ||
          rule['kind'] != 'recurring' ||
          rule['visibility'] != 'private' ||
          rule['version'] != body['version'] ||
          rule['blocked'] == true ||
          rule['nextDate'] != body['nextDate'] ||
          rule['currency'] != body['currency'] ||
          rule['accountId'] != account['id'] ||
          account['kind'] != 'account' ||
          account['archived'] == true ||
          account['version'] != body['accountVersion'] ||
          account['currency'] != body['currency']) {
        return null;
      }
      return [
        <String, dynamic>{
          'id': rule['id'],
          'version': rule['version'],
          'nextDate': rule['nextDate'],
        },
        accountTerms(account),
      ];
    }
    if (_isPlan(body)) {
      if (data['sync']?['planWrites'] != true ||
          body['visibility'] != 'private' ||
          body['currency'] != currency) {
        return null;
      }
      final String? id = body['id'];
      if (id != null && id.isNotEmpty) {
        final plan = record(id);
        if (plan == null ||
            !owns(plan) ||
            plan['archived'] == true ||
            plan['kind'] != body['kind'] ||
            plan['visibility'] != 'private' ||
            plan['version'] != body['version'] ||
            plan['currency'] != currency) {
          return null;
        }
      }
      return [
        <String, dynamic>{
          'id': id,
          'version': body['version'],
          'kind': body['kind'],
          'currency': currency,
        },
      ];
    }
    final terms = <Json>[];
    for (final id in [body['accountId'], body['toId']].whereType<String>()) {
      if (id.isEmpty) continue;
      final account = record(id);
      if (account == null || account['kind'] != 'account' || !owns(account)) {
        return null;
      }
      terms.add(accountTerms(account));
    }
    return terms.isEmpty ? null : terms;
  }

  Json? newerPlan(Json op) {
    final Json body = op['body'];
    final version = body['version'];
    if (!canQueue ||
        op['scope'] != 'mine' ||
        !_isPlan(body) ||
        body['kind'] == 'recurring' ||
        version is! int ||
        version < 1 ||
        body['id'] == null) {
      return null;
    }
    final latest = record(body['id']);
    final currentVersion = latest?['version'];
    if (currentVersion is! int ||
        currentVersion <= version ||
        termsFor({...body, 'version': currentVersion}) == null) {
      return null;
    }
    return latest;
  }

  String accountDescription(Json item) {
    final label = const {
      'bank': 'Bank account',
      'savings': 'Savings account',
      'cash': 'Cash on hand',
      'wallet': 'Mobile wallet',
      'asset': 'Manual asset',
      'liability': 'Liability',
    }[item['subtype']];
    return [
      if (label != null) _t(label),
      item['provider'],
      if ((item['date'] ?? '') != '') humanDay(item['date']),
      item['rail'],
      if ((item['creditLimit'] ?? '') != '')
        "${_t('Credit limit')} · ${money(item['creditLimit'], item['currency'])}",
      "${_t('Display order')} · ${item['displayOrder'] ?? 0}",
    ].whereType<String>().where((s) => s.isNotEmpty).join(' · ');
  }

  String planSummary(Json plan) {
    final budget = plan['kind'] == 'budget';
    return [
      plan['name'],
      money(plan['amount'], plan['currency']),
      if (plan['kind'] == 'account')
        accountDescription(plan)
      else if (budget) ...[
        plan['category'],
        "${_t('Rollover')} · ${plan['rollover'] ?? 'none'} ${plan['startMonth'] ?? ''}",
        "${_t('Alert at')} · ${plan['threshold'] ?? 80}%",
      ] else ...[
        "${_t('Saved')} · ${money(plan['saved'] ?? '0', plan['currency'])}",
        plan['endDate'],
      ],
      plan['note'],
    ].whereType<String>().where((v) => v.isNotEmpty).join('\n');
  }

  bool accountChanged(Json operation) =>
      jsonEncode(operation['accounts']) !=
      jsonEncode(termsFor(operation['body']));

  Future<void> readOutbox({
    Json? add,
    Json? scan,
    Uint8List? bytes,
    String? removeScan,
    String? discard,
    String? replace,
    bool hold = false,
    int? reviewedVersion,
  }) async {
    if (!validLease) return;
    final view = scopeGuard();
    final deviceId = api.syncDevice;
    final member = me['id'];
    bool allowed() => view() && validLease && deviceId == api.syncDevice;
    try {
      await api.exclusiveStorage(() async {
        if (!allowed()) return;
        final raw = await LedgerApi.storage.read(key: LedgerApi.pendingKey);
        if (!allowed()) return;
        final Json stored = raw == null ? {} : jsonDecode(raw);
        final matches =
            stored['origin'] == api.origin &&
            stored['memberId'] == member &&
            stored['deviceId'] == deviceId;
        if (raw != null &&
            (!matches ||
                (api.preferences.value.containsKey('offlineMB') &&
                    offlineBytes == 0))) {
          await LedgerApi.storage.delete(key: LedgerApi.pendingKey);
          if (api.scanCleanupPending || rows(stored['receipts']).isNotEmpty) {
            await LedgerApi.retainScans([]);
            api.scanCleanupPending = false;
          }
        }
        if (!allowed() || shared || offlineBytes <= 0) return;
        final scans = <Json>[
          if (matches)
            ...rows(stored['receipts']).where((r) => r['id'] != removeScan),
        ];
        if (scan != null) {
          if (!canQueue ||
              bytes == null ||
              scan['fields']?['scanDevice'] != deviceId ||
              scans.any((e) => e['id'] == scan['id'])) {
            throw ApiFailure(
              _t(
                'Receipt storage is unavailable. Reopen Finance to try again.',
              ),
            );
          }
          scans.add(scan);
        }
        final list = <Json>[
          if (matches)
            ...rows(stored['items']).where((op) => op['scope'] == 'mine'),
          if (matches)
            ...rows(stored['drafts']).where((op) => op['scope'] == 'draft'),
        ];
        if (replace != null) {
          final previous = list
              .where(
                (op) =>
                    op['scope'] ==
                        (hold || reviewedVersion != null ? 'mine' : 'draft') &&
                    op['key'] == replace,
              )
              .firstOrNull;
          if (add == null ||
              previous == null ||
              !canQueue ||
              list.any((op) => op['key'] == add['key']) ||
              (reviewedVersion == null
                  ? accountChanged(previous)
                  : hold ||
                        add['scope'] != 'mine' ||
                        newerPlan(previous)?['version'] != reviewedVersion ||
                        jsonEncode(add['body']) !=
                            jsonEncode({
                              ...previous['body'] as Json,
                              'version': reviewedVersion,
                            })) ||
              !receiptMatches(previous['body'], documents, member) ||
              (hold &&
                  (add['scope'] != 'draft' ||
                      jsonEncode(add['body']) !=
                          jsonEncode(previous['body'])))) {
            throw ApiFailure(
              _t('This draft changed. Reopen it before saving.'),
            );
          }
          // Rotate the local version, preserving the server identity even if
          // the first response was lost before the user moved it to drafts.
          if (reviewedVersion == null &&
              (hold || previous['postKey'] != null)) {
            add['postKey'] = previous['postKey'] ?? previous['key'];
          }
          list.remove(previous);
        }
        final size = list.length;
        list.removeWhere(
          (op) =>
              !const {'mine', 'draft'}.contains(op['scope']) ||
              op['key'] == discard ||
              (_isPlan(op['body'])
                  ? op['scope'] != 'mine'
                  : termsFor(op['body']) == null),
        );
        if (add != null &&
            (add['body']['kind'] == 'recurring' ||
                add['body']['kind'] == 'account' &&
                    (add['body']['id'] ?? '') != '') &&
            list.any(
              (op) =>
                  op['key'] != add['key'] &&
                  op['body']['kind'] == add['body']['kind'] &&
                  op['body']['id'] == add['body']['id'],
            )) {
          throw ApiFailure(
            _t(
              add['body']['kind'] == 'account'
                  ? 'Check the pending change for this account in Journal first.'
                  : 'Check the pending change for this schedule in Journal first.',
            ),
          );
        }
        if (add != null && !list.any((op) => op['key'] == add['key'])) {
          list.add(add);
        }
        if (scan != null ||
            removeScan != null ||
            add != null ||
            size != list.length) {
          final value = jsonEncode({
            'origin': api.origin,
            'memberId': member,
            'deviceId': deviceId,
            'items': list.where((op) => op['scope'] == 'mine').toList(),
            'drafts': list.where((op) => op['scope'] == 'draft').toList(),
            if (scans.isNotEmpty) 'receipts': scans,
          });
          final taken = scans.fold<int>(
            0,
            (n, r) => n + (r['size'] as int) + 1024,
          );
          if ((add != null || scan != null) &&
              (utf8.encode(value).length + taken > offlineBytes ||
                  scans.length + list.length > 256)) {
            throw const ApiFailure(
              'Offline storage is full. Sync or discard pending entries first.',
            );
          }
          if (scan != null) {
            await writeReceiptBlocks(
              scan,
              bytes!,
              lease!,
              () => allowed() && canQueue,
            );
            if (!allowed() || !canQueue) {
              await LedgerApi.retainScans(
                scans.where((r) => r['id'] != scan['id']),
              );
              return;
            }
          }
          if (list.isEmpty && scans.isEmpty) {
            await LedgerApi.storage.delete(key: LedgerApi.pendingKey);
          } else {
            await LedgerApi.storage.write(
              key: LedgerApi.pendingKey,
              value: value,
            );
          }
        }
        if (allowed() && (removeScan != null || api.scanCleanupPending)) {
          await LedgerApi.retainScans(scans);
          api.scanCleanupPending = false;
        }
        if (allowed()) {
          updateView(() {
            localReceipts = scans;
            pending = list;
            outboxUnavailable = false;
          });
          schedulePending();
        }
      });
    } catch (e) {
      if (!allowed()) return;
      if (e is ApiFailure) rethrow;
      updateView(() {
        pending = [];
        localReceipts = [];
        outboxUnavailable = true;
        outboxIssue =
            'Secure storage unavailable. Offline submissions are disabled.';
      });
      if (add != null ||
          discard != null ||
          scan != null ||
          removeScan != null) {
        throw ApiFailure(outboxIssue);
      }
    }
  }

  Future<bool> postOrQueue(Json body, String key) async {
    final current = scopeGuard();
    final before = termsFor(body);
    final initial = data['sync'];
    try {
      await api.post(_finance(_queueEndpoint(body)), body, key: key);
      return false;
    } on ApiFailure catch (e) {
      if (!e.network ||
          !current() ||
          !canQueue ||
          initial == null ||
          before == null ||
          initial['deviceId'] != api.syncDevice ||
          jsonEncode(termsFor(body)) != jsonEncode(before)) {
        rethrow;
      }
      if ((body['visibility'] ?? 'private') != 'private' ||
          !receiptMatches(body, documents, me['id'])) {
        throw const ApiFailure(
          'Only private entries with current receipt references can be saved offline.',
        );
      }
      await readOutbox(
        add: {
          'key': key,
          'body': body,
          'accounts': before,
          'scope': scope,
          'cursor': initial['cursor'],
          'createdAt': DateTime.now().toUtc().toIso8601String(),
        },
      );
      if (!current() || !pending.any((op) => op['key'] == key)) {
        throw const ApiFailure('The entry could not be saved on this device.');
      }
      return true;
    }
  }

  Future<void> saveDraft(Json body, Json? old) async {
    if (!canQueue ||
        !receiptMatches(body, documents, me['id']) ||
        body['visibility'] != 'private' ||
        termsFor(body) == null ||
        old != null &&
            (accountChanged(old) ||
                !receiptMatches(old['body'], documents, me['id']))) {
      throw ApiFailure(_t('This draft changed. Reopen it before saving.'));
    }
    final key = requestKey();
    await readOutbox(
      add: {
        'scope': 'draft',
        'key': key,
        'accounts': termsFor(body),
        'body': body,
        'cursor': data['sync']['cursor'],
        'createdAt': DateTime.now().toUtc().toIso8601String(),
      },
      replace: old?['key'],
    );
    if (!canQueue || !pending.any((op) => op['key'] == key)) {
      throw const ApiFailure('The entry could not be saved on this device.');
    }
  }

  Future<void> approveDraft(Json op) async {
    if (!canQueue || syncing || op['scope'] != 'draft') return;
    final before = scopeGuard();
    final body = op['body'];
    final yes = await confirm(
      context,
      _t('Post draft?'),
      [
        body['name'],
        titleCase(body['kind']),
        if (body['direction'] != null) titleCase(body['direction']),
        humanDay(body['date']),
        name(body['accountId']),
        money(body['amount'], op['accounts'].first['currency']),
        if (body['toId'] != null)
          "→ ${name(body['toId'])} · ${money(body['toAmount'] ?? body['amount'], op['accounts'].last['currency'])}",
        if (body['fee'] != null)
          "${_t('Fee')} · ${money(body['fee'], op['accounts'].first['currency'])}",
        if (op['postKey'] != null)
          _t(
            'If the original already posted, these changes cannot replace it.',
          ),
        _t(
          'If you are offline, this entry will be queued for posting when you reconnect.',
        ),
      ].join('\n'),
      proceed: _t('Post'),
    );
    if (!yes || !before() || !canQueue || syncing) return;
    await run(() async {
      if (accountChanged(op) ||
          !receiptMatches(body, documents, me['id']) ||
          body['visibility'] != 'private') {
        throw ApiFailure(_t('This draft changed. Reopen it before saving.'));
      }
      final key = requestKey();
      await readOutbox(
        add: {...op, 'scope': 'mine', 'key': key},
        replace: op['key'],
      );
      if (!before() || !canQueue) return;
      await syncPending(only: key);
      if (mounted && before() && pending.any((x) => x['key'] == key)) {
        notice(context, _pendingNotice);
      }
    });
  }

  // Retry approved requests only while Finance is visible. A declined
  // request needs manual review, and a draft never starts a timer.
  void schedulePending() {
    pendingReview.retainAll(pending.map((item) => item['key'] as String));
    final ready = pending.any(
      (op) => op['scope'] == 'mine' && !pendingReview.contains(op['key']),
    );
    if (!ready || !canQueue || syncing || !resumed) {
      pendingTimer?.cancel();
      if (!ready) pendingAttempt = 0;
      return;
    }
    if (pendingTimer?.isActive ?? false) return;
    const delays = [30, 60, 120, 300];
    pendingTimer = Timer(Duration(seconds: delays[pendingAttempt]), () {
      if (!sessionActive || !canQueue || !resumed) return;
      if (!dashboardVisible || api.obscured.value) {
        schedulePending();
        return;
      }
      if (pendingAttempt < delays.length - 1) pendingAttempt++;
      unawaited(syncPending(automatic: true));
    });
  }

  Future<void> syncPending({String? only, bool automatic = false}) async {
    if (!canQueue || syncing) return;
    pendingTimer?.cancel();
    if (!automatic) pendingAttempt = 0;
    final current = scopeGuard();
    final priorDevice = api.syncDevice;
    updateView(() => syncing = true);
    try {
      final prior = data;
      await reload(automatic: automatic);
      if (!current() ||
          identical(prior, data) ||
          !canQueue ||
          priorDevice != api.syncDevice ||
          warning.isNotEmpty) {
        return;
      }
      await readOutbox();
      if (!current()) return;
      for (final op in List<Json>.of(pending)) {
        if (op['scope'] != 'mine' || only != null && only != op['key']) {
          continue;
        }
        if (automatic && pendingReview.contains(op['key'])) continue;
        if (!current() ||
            !canQueue ||
            priorDevice != api.syncDevice ||
            (automatic && (!dashboardVisible || api.obscured.value))) {
          return;
        }
        if (!receiptMatches(op['body'], documents, me['id'])) {
          pendingReview.add(op['key']);
          updateView(
            () => outboxIssue = _t(
              'The receipt changed or is unavailable. Check Activity before discarding this entry.',
            ),
          );
          break;
        }
        final Json body = op['body'];
        if (_isPlan(body) && accountChanged(op)) {
          try {
            if (data['sync']?['planWrites'] == true &&
                (body['kind'] != 'account' ||
                    data['sync']?['accountWrites'] == true)) {
              final receipt = await api.post(
                _finance('plans/status'),
                body,
                key: op['key'],
              );
              if (!current() || !canQueue || priorDevice != api.syncDevice) {
                return;
              }
              if (receipt['status'] == 'posted') {
                await readOutbox(discard: op['key']);
                continue;
              }
            }
          } catch (e) {
            if (!current() || api.locked(e)) return;
            if (e is ApiFailure && e.code == 401) {
              await signOut();
              return;
            }
            updateView(() => outboxIssue = reason(e));
            break;
          }
          pendingReview.add(op['key']);
          updateView(
            () => outboxIssue = _t(
              body['kind'] == 'account'
                  ? 'Account changed. Check the latest version before saving.'
                  : 'Plan changed. Check the latest version before saving.',
            ),
          );
          continue;
        }
        if (accountChanged(op)) {
          pendingReview.add(op['key']);
          updateView(
            () => outboxIssue = 'An account changed. Check the pending entries before continuing.',
          );
          break;
        }
        try {
          await api.post(
            _finance(_queueEndpoint(body)),
            op['body'],
            key: op['postKey'] ?? op['key'],
          );
          if (!current()) return;
          await readOutbox(discard: op['key']);
        } catch (e) {
          if (!current() || api.locked(e)) return;
          if (e is ApiFailure && e.code == 401) {
            await signOut();
            return;
          }
          if (e is! ApiFailure || !e.network) pendingReview.add(op['key']);
          updateView(() => outboxIssue = reason(e));
          break;
        }
      }
      if (current()) {
        final issue = outboxIssue;
        await reload(automatic: automatic);
        if (current() && issue.isNotEmpty) {
          updateView(() => outboxIssue = issue);
        }
      }
    } finally {
      if (mounted) {
        updateView(() => syncing = false);
        if (current()) schedulePending();
      }
    }
  }

  Future<void> holdPending(Json op) async {
    if (!canQueue || syncing || op['scope'] != 'mine') return;
    final current = scopeGuard();
    final yes = await confirm(
      context,
      _t('Move to drafts?'),
      _t(
        'Automatic retries will pause. A request already sent may still post. Check posting when you reconnect.',
      ),
      proceed: _t('Move to drafts'),
    );
    if (!yes || !current() || !canQueue || syncing) return;
    await run(() async {
      final key = requestKey();
      await readOutbox(
        add: {...op, 'scope': 'draft', 'key': key},
        replace: op['key'],
        hold: true,
      );
      if (!mounted ||
          !current() ||
          !canQueue ||
          !pending.any((item) => item['key'] == key)) {
        return;
      }
      updateView(() => outboxIssue = '');
      notice(
        context,
        _t('Moved to saved drafts. Choose Edit draft to make changes.'),
      );
    });
  }

  Future<void> checkPosting(Json op) async {
    final current = scopeGuard();
    final deviceId = api.syncDevice;
    bool available() =>
        current() &&
        canQueue &&
        !syncing &&
        deviceId == api.syncDevice &&
        pending.any((item) => item['key'] == op['key']);
    if (!available() || (op['scope'] == 'draft' && op['postKey'] == null)) {
      return;
    }
    final plan = _isPlan(op['body']);
    String? result;
    await run(() async {
      final response = await api.post(
        _finance('${_queueEndpoint(op['body'])}/status'),
        op['body'],
        key: op['postKey'] ?? op['key'],
      );
      if (!mounted || !available()) return;
      final status = response['status'];
      if (status == 'unposted') {
        if (newerPlan(op) != null) {
          result = 'review';
          return;
        }
        notice(
          context,
          _t(
            op['body']['kind'] == 'account' && accountChanged(op)
                ? 'No save found. Check Accounts before discarding this change.'
                : op['body']['kind'] == 'recurring' && accountChanged(op)
                ? 'No save found. Check the current schedule before discarding this change.'
                : plan
                ? 'Save not confirmed. Retry this change to avoid duplicates.'
                : 'No posting found yet. Retry from this entry to avoid duplicates.',
          ),
        );
        return;
      }
      if (status != 'posted' && status != 'different') {
        throw ApiFailure(
          _t('Check pending entries and Activity before trying again.'),
        );
      }
      result = status;
    });
    if (result == null || !mounted || !available()) return;
    if (result == 'review') {
      final latest = newerPlan(op);
      if (latest == null) {
        return;
      }
      final reviewedVersion = latest['version'] as int;
      final ok = await confirm(
        context,
        _t(
          op['body']['kind'] == 'account'
              ? 'Review account changes'
              : 'Review plan changes',
        ),
        [
          _t(
            op['body']['kind'] == 'account'
                ? 'Replace the saved account with all values from this device?'
                : 'Replace the saved plan with all values from this device?',
          ),
          "${_t('Latest save')}\n${planSummary(latest)}",
          "${_t('This device')}\n${planSummary(op['body'])}",
        ].join('\n\n'),
        proceed: _t('Use my version'),
      );
      if (!ok || !available()) {
        return;
      }
      final key = requestKey();
      await run(() async {
        if (newerPlan(op)?['version'] != reviewedVersion) {
          throw ApiFailure(
            _t(
              op['body']['kind'] == 'account'
                  ? 'Account changed. Check the latest version before saving.'
                  : 'Plan changed. Check the latest version before saving.',
            ),
          );
        }
        final body = <String, dynamic>{
          ...op['body'] as Json,
          'version': reviewedVersion,
        };
        await readOutbox(
          replace: op['key'],
          reviewedVersion: reviewedVersion,
          add: {
            'key': key,
            'body': body,
            'accounts': termsFor(body),
            'scope': 'mine',
            'cursor': data['sync']['cursor'],
            'createdAt': DateTime.now().toUtc().toIso8601String(),
          },
        );
      });
      if (current() &&
          canQueue &&
          deviceId == api.syncDevice &&
          pending.any((p) => p['key'] == key)) {
        pendingReview.remove(op['key']);
        await syncPending(only: key);
      }
      return;
    }
    pendingReview.add(op['key']);
    final remove = await confirm(
      context,
      _t(plan ? 'Save status' : 'Already posted'),
      _t(
        plan
            ? (result == 'posted'
                  ? op['body']['kind'] == 'account'
                        ? 'This account was saved. Remove the local copy?'
                        : 'This plan was saved. Remove the local copy?'
                  : 'A different change was saved. Remove the local copy?')
            : result == 'posted'
            ? 'This entry already posted. Discard the local copy? To correct it, reverse the original in the journal.'
            : 'An earlier version posted. Your edits were not applied. Discard the local copy? To correct it, reverse the original in the journal.',
      ),
      proceed: _t('Discard'),
    );
    if (!remove || !available()) return;
    await run(() async {
      await readOutbox(discard: op['key']);
      if (current()) await reload();
    });
  }

  Future<void> discardPending(Json op) async {
    final current = scopeGuard();
    if (!canQueue || syncing) return;
    final agreed = await confirm(
      context,
      op['scope'] == 'draft' ? _t('Discard draft?') : _t('Discard entry?'),
      op['scope'] == 'draft' && op['postKey'] == null
          ? _t('Remove this private draft from this device?')
          : _t(
              'Only the local copy will be removed. A request already sent may still post.',
            ),
      proceed: _t('Discard'),
    );
    if (!agreed || !current()) return;
    await run(() async {
      await readOutbox(discard: op['key']);
      if (current()) updateView(() => outboxIssue = '');
    });
  }

  List<Widget> outbox({bool detailed = false}) {
    if (masked || shared || !validLease || offlineBytes == 0) return [];
    final drafts = pending.where((op) => op['scope'] == 'draft').toList();
    final queue = pending.where((op) => op['scope'] == 'mine').toList();
    final plans = queue.any((op) => _isPlan(op['body']));
    if (!detailed && queue.isEmpty && outboxIssue.isEmpty) return [];
    return [
      if (detailed && drafts.isNotEmpty)
        section(_t('Saved drafts'), [
          Text(
            _t(
              'Private drafts stay on this device until you choose Post. Signing out removes them.',
            ),
            style: muted,
          ),
          for (final op in drafts) ...[
            const Divider(),
            Text(op['body']['name'], style: labelStyle),
            pair(
              humanDay(op['body']['date']),
              money(op['body']['amount'], op['accounts'].first['currency']),
            ),
            Text(name(op['body']['accountId']), style: muted),
            if (op['postKey'] != null)
              Text(
                _t('Previously queued. Check posting before you edit.'),
                style: muted,
              ),
            if (accountChanged(op) ||
                !receiptMatches(op['body'], documents, me['id']))
              Text(
                _t(
                  'Account or receipt changed. Review the original before discarding.',
                ),
                style: TextStyle(color: amber),
              ),
            Wrap(
              children: [
                if (!accountChanged(op) &&
                    receiptMatches(op['body'], documents, me['id'])) ...[
                  TextButton(
                    onPressed: syncing
                        ? null
                        : () => postEntry(held: op, savingDraft: true),
                    child: Text(_t('Edit draft')),
                  ),
                  FilledButton(
                    onPressed: syncing ? null : () => approveDraft(op),
                    child: Text(_t('Post')),
                  ),
                ],
                if (op['postKey'] != null)
                  TextButton(
                    onPressed: syncing || loading
                        ? null
                        : () => checkPosting(op),
                    child: Text(_t('Check posting')),
                  ),
                TextButton(
                  onPressed: syncing ? null : () => discardPending(op),
                  child: Text(_t('Discard')),
                ),
              ],
            ),
          ],
        ]),
      section(_t(plans ? 'Pending changes' : 'Offline journal'), [
        if (outboxIssue.isNotEmpty &&
            !(detailed &&
                {
                  _t('Plan changed. Check the latest version before saving.'),
                  _t(
                    'Account changed. Check the latest version before saving.',
                  ),
                }.contains(outboxIssue) &&
                queue.any((op) => _isPlan(op['body']) && accountChanged(op))))
          Text(outboxIssue, style: TextStyle(color: amber)),
        Text(
          '${queue.length} pending · Access until ${_localStamp(lease!)}',
          style: labelStyle,
        ),
        if (queue.isNotEmpty) ...[
          Text(
            plans
                ? _t('Changes stay on this device until confirmed.')
                : _pendingNotice,
            style: TextStyle(color: amber),
          ),
          if (queue.any((op) => op['body']['kind'] == 'account'))
            Text(
              _t('Opening balances change only after confirmation.'),
              style: muted,
            ),
          if (!detailed && queue.any((op) => op['body']['kind'] == 'recurring'))
            Text(
              _t(
                'Payment change pending. The original payment can still post. Check Journal.',
              ),
              style: TextStyle(color: amber),
            ),
          if (queue.any((op) => !_isPlan(op['body'])))
            Text(
              _t(
                'Access may change while offline. Balances update after posting.',
              ),
              style: muted,
            ),
          if (detailed)
            for (final op in queue) ...[
              const Divider(),
              Text(op['body']['name'], style: labelStyle),
              if (op['body']['kind'] == 'recurring') ...[
                Text(_paymentAction(op['body']), style: labelStyle),
                pair(
                  humanDay(op['body']['date']),
                  (op['body']['amount'] ?? '') == ''
                      ? ''
                      : money(op['body']['amount'], op['body']['currency']),
                ),
                if (!accountChanged(op))
                  Text(
                    _t(
                      'The original payment can still post until this change is confirmed.',
                    ),
                    style: TextStyle(color: amber),
                  ),
              ] else if (op['body']['kind'] == 'account') ...[
                Text(
                  _t(
                    (op['body']['id'] ?? '') == ''
                        ? 'New private account'
                        : 'Private account edit',
                  ),
                  style: labelStyle,
                ),
                pair(
                  _t('Opening balance'),
                  money(op['body']['amount'], op['body']['currency']),
                ),
                Text(accountDescription(op['body']), style: muted),
              ] else if (_isPlan(op['body'])) ...[
                pair(
                  _t(op['body']['kind'] == 'goal' ? 'Savings goal' : 'Budget'),
                  money(op['body']['amount'], op['body']['currency']),
                ),
                Text(
                  [
                    op['body']['category'],
                    op['body']['startMonth'],
                    op['body']['endDate'],
                    if (op['body']['saved'] != null)
                      money(op['body']['saved'], op['body']['currency']),
                  ].whereType<String>().where((s) => s.isNotEmpty).join(' · '),
                  style: muted,
                ),
              ] else
                pair(
                  humanDay(op['body']['date']),
                  money(op['body']['amount'], op['accounts'].first['currency']),
                ),
              if (!receiptMatches(op['body'], documents, me['id']))
                Text(
                  _t(
                    'The receipt changed or is unavailable. Check Activity before discarding this entry.',
                  ),
                  style: TextStyle(color: amber),
                )
              else if (op['body']['documentId'] != null)
                pair(
                  _t('Saved receipt'),
                  documents
                          .where((d) => d['id'] == op['body']['documentId'])
                          .firstOrNull?['name'] ??
                      '',
                ),
              if (newerPlan(op) case final latest?)
                pair(
                  _t('Latest save'),
                  money(latest['amount'], latest['currency']),
                ),
              if (accountChanged(op))
                Text(
                  op['body']['kind'] == 'recurring'
                      ? _t(
                          'The schedule or account changed. Review the payment calendar.',
                        )
                      : op['body']['kind'] == 'account'
                      ? _t(
                          'Account changed. Check the latest version before saving.',
                        )
                      : _isPlan(op['body'])
                      ? _t(
                          'Plan changed. Check the latest version before saving.',
                        )
                      : 'Account terms changed. This request cannot be sent.',
                  style: TextStyle(color: amber),
                ),
              Wrap(
                children: [
                  if (op['body']['kind'] == 'recurring')
                    if (record(op['body']['id']) case final rule?)
                      if (owns(rule) && rule['kind'] == 'recurring')
                        TextButton(
                          onPressed: syncing || loading
                              ? null
                              : () => details(rule),
                          child: Text(_t('Review schedule')),
                        ),
                  if (!_isPlan(op['body']) &&
                      !accountChanged(op) &&
                      receiptMatches(op['body'], documents, me['id']))
                    TextButton(
                      onPressed: syncing || loading
                          ? null
                          : () => holdPending(op),
                      child: Text(_t('Move to drafts')),
                    ),
                  TextButton(
                    onPressed: syncing || loading
                        ? null
                        : () => checkPosting(op),
                    child: Text(
                      _t(
                        newerPlan(op) != null
                            ? op['body']['kind'] == 'account'
                                  ? 'Review account changes'
                                  : 'Review plan changes'
                            : _isPlan(op['body'])
                            ? 'Check save'
                            : 'Check posting',
                      ),
                    ),
                  ),
                  TextButton(
                    onPressed: syncing ? null : () => discardPending(op),
                    child: Text(_t('Discard')),
                  ),
                ],
              ),
            ],
          actionButton(
            syncing
                ? 'Syncing…'
                : outboxIssue.isEmpty
                ? 'Sync now'
                : 'Retry sync',
            Icons.sync,
            syncing || loading ? null : syncPending,
          ),
          if (!detailed)
            TextButton(
              onPressed: () => navigate('Journal'),
              child: const Text('Review pending entries'),
            ),
        ] else if (!outboxUnavailable)
          Text(
            'Private entries can include receipts already uploaded. Offline saving requires a current session. Sync checks the original receipt before posting.',
            style: muted,
          ),
      ]),
    ];
  }
}
