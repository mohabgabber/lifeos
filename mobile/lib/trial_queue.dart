part of 'main.dart';

/// A private, grant-scoped journal. Never cache inferred status, device
/// readings, goals, comparisons or data imported from another app.
class TrialQueue {
  TrialQueue(this.api, this.health, this.zone, this.active, String member)
    : key =
          'trials.v1.${sha256.convert(utf8.encode(jsonEncode([api.origin, health, member])))}',
      lease = api.sessionRevision;
  final LedgerApi api;
  final bool health;
  final String key, zone;
  final int lease;
  final bool Function() active;
  static final _tails = <String, Future<void>>{};

  void guard() {
    if (!active() ||
        api.sessionRevision != lease ||
        api.obscured.value ||
        api.token.isEmpty) {
      throw const ApiFailure('Unlock the app to continue.', 423);
    }
  }

  Future<Json> post(Json command) async {
    guard();
    final result = await api.post(
      'v1/${health ? 'health' : 'daily'}/life-progress',
      {'zone': zone, 'trial': command},
    );
    guard();
    return result;
  }

  Future<Json> request(Json command, Json previous) async {
    guard();
    final before = _tails[key];
    final done = Completer<void>();
    _tails[key] = done.future;
    try {
      if (before != null) await before;
      guard();
      return await _process(command, previous);
    } finally {
      done.complete();
      if (identical(_tails[key], done.future)) _tails.remove(key);
    }
  }

  static String status(Json check) => switch (check['Met']) {
    'yes' => 'yes',
    'no' => 'no',
    _ => 'unknown',
  };

  static Json snapshot(Json result) => {
    for (final field in ['id', 'start', 'status', 'today', 'trial', 'kept'])
      field: result[field],
    'rows': [
      for (final row in rows(result['rows']))
        {
          'Date': row['Date'],
          'Before': row['Before'],
          'Check': row['Check'],
          'Status': status(row['Check']),
        },
    ],
  };

  Future<Json> _process(Json command, Json previous) async {
    final op = command['Op'];
    if (op == 'preview') return post(command);
    final raw = await LedgerApi.storage.read(key: key);
    guard();
    final state = raw == null ? <String, dynamic>{} : jsonDecode(raw) as Json;
    final edits = rows(state['edits']).toList();
    final pages = Json.of(state['pages'] ?? <String, dynamic>{});
    Future<void> persist() async {
      await api.exclusiveStorage(() async {
        guard();
        await LedgerApi.storage.write(
          key: key,
          value: jsonEncode({
            'edits': edits,
            'pages': pages,
            'runs': state['runs'],
          }),
        );
      });
      guard();
    }

    void remember(Json result) {
      state['runs'] = [
        for (final r in rows(result['runs']))
          {
            for (final k in ['id', 'title', 'status', 'start']) k: r[k],
          },
      ];
      if (result['id'] == null) return;
      final id = result['id'] as String;
      pages.remove(id);
      pages[id] = snapshot(result);
      // Keep every page with outstanding edits, even during a long outage.
      while (pages.length > 12) {
        final victim = pages.keys
            .where((k) => k != id && !edits.any((v) => v['ID'] == k))
            .firstOrNull;
        if (victim == null) break;
        pages.remove(victim);
      }
    }

    final id = command['ID'];
    if (op == 'check') {
      final day = command['Date'];
      final row = rows(previous['rows'])
          .where((r) => r['Date'] == day)
          .firstOrNull;
      if (row == null || previous['id'] != id || id == '') {
        throw const ApiFailure('Reopen this experiment before checking in.');
      }
      bool matching(Json e) => e['ID'] == id && e['Date'] == day;
      final saved = edits.where(matching).lastOrNull;
      if (saved != null) {
        if (row['localID'] != saved['localID']) {
          throw const ApiFailure(
            'This check-in was edited elsewhere. Reload it first.',
          );
        }
        if (saved['conflict'] == true) {
          if (previous['offline'] == true || row['PendingCheck'] == null) {
            throw const ApiFailure(
              'Reconnect to review the other check-in first.',
            );
          }
          // The user explicitly reviewed both versions and saved this day.
          edits.removeWhere(matching);
        }
      }
      edits.add({
        ...command,
        'Expected': row['Check'],
        'localID': requestKey(),
      });
      await persist();
    }

    Json? result;
    bool offline = false;
    try {
      final blocked = <(String, String)>{};
      for (final edit in [...edits]) {
        final day = (edit['ID'] as String, edit['Date'] as String);
        if (edit['conflict'] == true) blocked.add(day);
        if (blocked.contains(day)) continue;
        try {
          final reply = await post({
            for (final k in ['Op', 'ID', 'Date', 'Check', 'Expected'])
              k: edit[k],
          });
          remember(reply);
          if (reply['id'] == id) result = reply;
          edits.remove(edit);
        } on ApiFailure catch (e) {
          if (![400, 404, 409, 422].contains(e.code)) rethrow;
          blocked.add(day);
          for (final entry in edits) {
            if (entry['ID'] == day.$1 && entry['Date'] == day.$2) {
              entry['conflict'] = true;
            }
          }
        }
        await persist();
      }
      if (result == null ||
          (op != 'check' && op != 'view') ||
          blocked.isNotEmpty) {
        result = await post(op == 'check' ? {'Op': 'view', 'ID': id} : command);
        remember(result);
        await persist();
      }
    } on ApiFailure catch (e) {
      guard();
      if (!e.network || (op != 'check' && op != 'view')) rethrow;
      final runs = rows(state['runs']);
      final page = pages[id == '' ? (runs.firstOrNull?['id']) : id] as Json?;
      if (page == null) rethrow;
      result = {...page, 'runs': runs};
      offline = true;
    }
    guard();
    final response = result;
    final conflicts = <String>{};
    final pending = edits.where((e) => e['ID'] == response['id']);
    for (final e in pending) {
      final day = e['Date'] as String;
      final row = rows(response['rows'])
          .where((r) => r['Date'] == day)
          .firstOrNull;
      if (e['conflict'] == true) conflicts.add(day);
      if (row == null) continue;
      row['localID'] = e['localID'];
      if (e['conflict'] == true) {
        row['PendingCheck'] = e['Check'];
      } else {
        row['Check'] = e['Check'];
        row['Status'] = status(e['Check']);
      }
    }
    return {
      ...response,
      'offline': offline,
      'pending': edits.length,
      'conflicts': conflicts.toList(),
      'pendingRuns': edits.map((e) => e['ID']).toSet().toList(),
    };
  }
}
