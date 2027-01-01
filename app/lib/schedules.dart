part of 'main.dart';

List<Widget> _reminderInputs(Json form, VoidCallback rebuild) => [
  input(
    form,
    'timeZone',
    'Time zone (optional)',
    hint: 'Africa/Cairo',
    optional: true,
  ),
  Text(
    'Use an IANA time zone or leave blank for household time.',
    style: muted,
  ),
  Material(
    type: MaterialType.transparency,
    child: SwitchListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(_t('In-app reminder')),
      subtitle: Text('Shown in My view while you are signed in.', style: muted),
      value: form['reminderEnabled'] == true,
      onChanged: (enabled) {
        form['reminderEnabled'] = enabled;
        form['reminderDays'] ??= '0';
        rebuild();
      },
    ),
  ),
  if (form['reminderEnabled'] == true)
    input(
      form,
      'reminderDays',
      'Days before payment',
      keyboard: TextInputType.number,
      check: _leadTime,
    ),
];

String? _leadTime(String raw) {
  final days = int.tryParse(raw);
  return days == null || days < 0 || days > 31 ? 'Use 0 to 31 days' : null;
}

void _reminderPayload(Json form) {
  final raw = '${form['reminderDays'] ?? 0}';
  if (form['reminderEnabled'] == true && _leadTime(raw) != null) {
    throw const ApiFailure('Choose a reminder from 0 to 31 days in advance.');
  }
  form['reminderDays'] = form['reminderEnabled'] == true ? int.parse(raw) : 0;
}

extension _ScheduleReminders on _DashboardState {
  Future<bool> savePaymentChange(
    Json rule,
    int version,
    String date,
    String action,
    String? amount,
    String key,
  ) async {
    final Json change = {
      'version': version,
      'date': date,
      'action': action,
      'amount': ?amount,
    };
    final account = record(rule['accountId']);
    if (!canQueue ||
        rule['visibility'] != 'private' ||
        rule['blocked'] == true ||
        data['sync']?['scheduleWrites'] != true ||
        data['sync']?['planWrites'] != true ||
        account == null ||
        !owns(account) ||
        account['version'] == null ||
        account['archived'] == true) {
      await api.request(
        _finance("schedules/${rule['id']}/next"),
        method: 'PUT',
        body: change,
      );
      return false;
    }
    if (pending.any(
      (op) =>
          op['body']['kind'] == 'recurring' && op['body']['id'] == rule['id'],
    )) {
      throw ApiFailure(
        _t('Check the pending change for this schedule in Journal first.'),
      );
    }
    final Json body = {
      ...change,
      'kind': 'recurring',
      'id': rule['id'],
      'name': rule['name'],
      'nextDate': rule['nextDate'],
      'visibility': 'private',
      'currency': rule['currency'],
      'accountId': account['id'],
      'accountVersion': account['version'],
    };
    if (termsFor(body) == null) {
      throw ApiFailure(
        _t('The schedule or account changed. Review the payment calendar.'),
      );
    }
    return postOrQueue(body, key);
  }

  List<Widget> reminders({bool focused = false}) {
    if (!sessionActive || masked || shared) return [];
    final tiles = <Widget>[];
    for (final item in rows(data['reminders'])) {
      final entry = record(item['id']);
      if (entry == null ||
          !owns(entry) ||
          entry['paused'] == true ||
          archived(entry) ||
          (focused && !inFocus(entry))) {
        continue;
      }
      final int days = item['daysUntil'];
      final label = days < 0
          ? 'Overdue'
          : days == 0
          ? 'Due today'
          : days == 1
          ? 'Due tomorrow'
          : 'In $days days';
      tiles.add(
        tile(
          Icons.notifications_active_outlined,
          entry['name'],
          "$label · ${humanDay(item['date'])}",
          () => details(entry),
          tint: days <= 0 ? amber : blue,
        ),
      );
    }
    return [if (tiles.isNotEmpty) section(_t('Payment reminders'), tiles)];
  }

  Future<void> scheduleCalendar(Json record) async {
    if (!sessionActive || masked || !owns(record) || archived(record)) return;
    final current = scopeGuard();
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) =>
            _CalendarPage(home: this, id: record['id'], current: current),
      ),
    );
  }
}

class _CalendarPage extends StatefulWidget {
  const _CalendarPage({
    required this.home,
    required this.id,
    required this.current,
  });
  final _DashboardState home;
  final String id;
  final bool Function() current;
  @override
  State<_CalendarPage> createState() => _CalendarState();
}

class _CalendarState extends _FinancePage<_CalendarPage> {
  _DashboardState get home => widget.home;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive =>
      mounted && widget.current() && !home.masked && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) => _finance("schedules/${widget.id}/calendar");
  bool changing = false;

  Future<void> select(Json rule, Json item) async {
    if (changing || !sessionActive || !home.owns(rule) || home.archived(rule)) {
      return;
    }
    final String code = rule['currency'];
    final date = humanDay(item['date']);
    final int version = result['version'];
    final future = rule['futureDate'] == item['date'];
    final action = await showAppSheet<String>(
      context: context,
      builder: (sheet) => SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(date, style: heading),
              gap(),
              if (rule['paused'] != true) ...[
                tile(
                  Icons.edit_calendar,
                  'Change this amount',
                  'Only this payment',
                  () => Navigator.pop(sheet, 'amount'),
                ),
                if (item['skipped'] != true)
                  tile(
                    Icons.skip_next,
                    'Skip payment',
                    'Only this payment',
                    () => Navigator.pop(sheet, 'skip'),
                    tint: amber,
                  ),
                tile(
                  Icons.date_range,
                  'Change from this date',
                  'One-time changes stay in place',
                  () => Navigator.pop(sheet, 'future'),
                ),
              ],
              if (item['exception'] == true)
                tile(
                  Icons.undo,
                  'Reset one-time change',
                  'Use the scheduled amount',
                  () => Navigator.pop(sheet, 'reset'),
                ),
              if (future)
                tile(
                  Icons.history,
                  'Clear scheduled change',
                  'Keep one-time changes',
                  () => Navigator.pop(sheet, 'resetFuture'),
                ),
            ],
          ),
        ),
      ),
    );
    if (!sessionActive || action == null) return;
    setState(() => changing = true);
    ApiFailure? conflict;
    final key = requestKey();
    bool queued = false;
    Future<void> send([String? amount]) async {
      if (!sessionActive) return;
      try {
        queued = await home.savePaymentChange(
          rule,
          version,
          item['date'],
          action,
          amount,
          key,
        );
      } on ApiFailure catch (e) {
        if (e.code != 409) rethrow;
        conflict = e;
      }
    }

    try {
      if (action == 'amount' || action == 'future') {
        final permanent = action == 'future';
        final account = home.record(rule['accountId']);
        final room =
            _amount(account?['creditLimit']) +
            _amount(home.data['balances']?[rule['accountId']]);
        final blocked =
            rule['blocked'] == true &&
            rule['nextDate'] == item['date'] &&
            account?['creditLimit'] != null &&
            home.data['balances']?[rule['accountId']] != null &&
            (!permanent || item['exception'] != true);
        final saved = await home.edit(
          permanent ? 'Change future payments' : 'One-time change',
          {'amount': item['amount'] ?? rule['amount']},
          (context, f, rebuild) => [
            section(rule['name'], [
              pair(permanent ? 'Starting' : 'Only on', date),
              if (blocked) pair(_t('Available credit'), money(room, code)),
              gap(),
              input(
                f,
                'amount',
                'New amount · $code',
                numeric: true,
                check: (v) =>
                    _amountError(v, code) ??
                    (blocked && (_amount(v) - room).positive
                        ? 'Exceeds the current credit limit'
                        : null),
              ),
              Text(
                permanent
                    ? 'This replaces any pending permanent change. Existing one-time changes and skips stay in place.'
                    : 'Later payments are unchanged.',
                style: muted,
              ),
            ]),
          ],
          (f) => send(f['amount']),
          button: 'Save amount',
          reloadOnSave: false,
        );
        if (!saved || !sessionActive) return;
      } else {
        final skip = action == 'skip';
        if (!mounted) return;
        final agreed = await confirm(
          context,
          skip
              ? 'Skip $date?'
              : action == 'resetFuture'
              ? 'Clear permanent change?'
              : 'Reset $date?',
          skip
              ? 'This occurrence will not post. Later payments are unchanged.'
              : action == 'resetFuture'
              ? 'Remove the future change on $date and keep all explicit one-time changes.'
              : 'This payment returns to its scheduled amount.',
          proceed: skip ? 'Skip' : 'Reset',
        );
        if (!agreed || !sessionActive) return;
        await send();
      }
      if (!mounted || !sessionActive) return;
      if (queued) {
        notice(
          context,
          _t(
            'Payment change pending. The original payment can still post. Check Journal.',
          ),
        );
        return;
      }
      await home.reload();
      if (!sessionActive) return;
      await load();
      if (conflict != null && sessionActive) await fail(conflict!);
    } catch (e) {
      if (sessionActive) await fail(e);
    } finally {
      if (mounted) setState(() => changing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final rule = home.record(widget.id);
    if (!sessionActive || rule == null || !home.owns(rule)) {
      return const SizedBox.shrink();
    }
    final items = rows(result['items']);
    return Scaffold(
      appBar: AppBar(title: Text(_t('Payment calendar'))),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView.builder(
              padding: const EdgeInsets.all(16),
              itemCount: items.length + 1,
              itemBuilder: (_, index) {
                if (index == 0) {
                  return section(rule['name'], [
                    Text(
                      (rule['timeZone'] ?? '') == ''
                          ? 'Household time'
                          : rule['timeZone'],
                      style: muted,
                    ),
                    Text(
                      'Up to 240 upcoming payments. Select a date to change it.',
                      style: muted,
                    ),
                    if ((rule['futureDate'] ?? '') != '')
                      pair(
                        "From ${humanDay(rule['futureDate'])}",
                        money(rule['futureAmount'], rule['currency']),
                      ),
                    if (items.isEmpty && !fetching && error == null)
                      empty('No upcoming payments.'),
                    progress,
                  ]);
                }
                final item = items[index - 1];
                final future = item['date'] == rule['futureDate'];
                final skipped = item['skipped'] == true;
                return tile(
                  skipped ? Icons.skip_next : Icons.event_outlined,
                  humanDay(item['date']),
                  [
                    if (future) 'New regular amount',
                    if (item['exception'] == true) 'One-time change',
                    if (!future && item['exception'] != true) 'Scheduled',
                  ].join(' · '),
                  changing ||
                          (rule['paused'] == true &&
                              !future &&
                              item['exception'] != true)
                      ? null
                      : () => select(rule, item),
                  trailing: skipped
                      ? 'Skipped'
                      : money(item['amount'], rule['currency']),
                  tint: skipped ? amber : mint,
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}
