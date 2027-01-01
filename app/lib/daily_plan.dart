part of 'main.dart';

// Split at evidence boundaries. A manual correction outranks a timer, and a
// timer outranks an estimate. Unknown gaps and plans never become actual time.
List<Json> dailyTimeline(List<Json> evidence, int start, int end) {
  final rows =
      evidence
          .where(
            (e) =>
                number(e['end']) > start &&
                number(e['start']) < end &&
                number(e['start']) < number(e['end']),
          )
          .toList()
        ..sort((a, b) => number(a['start']).compareTo(number(b['start'])));
  final points = {
    start,
    end,
    for (final e in rows) ...[
      (e['start'] as int).clamp(start, end),
      (e['end'] as int).clamp(start, end),
    ],
  }.toList()..sort();
  final out = <Json>[], active = <Json>[];
  int i = 0;
  for (int j = 0; j < points.length - 1; j++) {
    final a = points[j], b = points[j + 1];
    active.removeWhere((e) => e['end'] <= a);
    while (i < rows.length && rows[i]['start'] <= a) {
      active.add(rows[i++]);
    }
    if (active.isEmpty) {
      continue;
    }
    final best = active.reduce(
      (a, b) => number(a['rank']) > number(b['rank']) ? a : b,
    );
    if (out.isNotEmpty &&
        out.last['id'] == best['id'] &&
        out.last['activity'] == best['activity'] &&
        out.last['end'] == a) {
      out.last['end'] = b;
    } else {
      out.add({...best, 'start': a, 'end': b});
    }
  }
  return out;
}

int? dailyGap(List<Json> blocks, int start, int end, int duration) {
  var cursor = start;
  final busy = [...blocks]
    ..sort((a, b) => number(a['start']).compareTo(number(b['start'])));
  for (final row in busy) {
    if (row['end'] <= cursor) {
      continue;
    }
    if (cursor + duration <= row['start']) {
      break;
    }
    cursor = math.max(cursor, row['end'] as int);
  }
  return cursor + duration <= end ? cursor : null;
}

int dailyTaskOrder(Json a, Json b) {
  int due(Json r) {
    if (number(r['deadline']) > 0) {
      return number(r['deadline']).toInt();
    }
    final day = DateTime.tryParse(r['due'] ?? '');
    return day == null
        ? 8640000000000000
        : _dyDay(day, 1).millisecondsSinceEpoch - 1;
  }

  const priorities = {'Low': 0, 'Normal': 1, 'High': 2, 'Urgent': 3};
  final cmp = due(a).compareTo(due(b));
  if (cmp != 0) {
    return cmp;
  }
  final rank = (priorities[b['priority']] ?? 1).compareTo(
    priorities[a['priority']] ?? 1,
  );
  return rank != 0 ? rank : '${a['title']}'.compareTo('${b['title']}');
}

// Sessions that started but were paused or trimmed keep their original
// block. A follow-up suggestion only covers the remaining active minutes.
int dailyRemainder(Json block, Iterable<Json> segments) {
  final budget = number(block['end']).toInt() - number(block['start']).toInt();
  final evidence = segments
      .where((v) => v['block'] == block['id'] && v['break'] != true)
      .toList();
  if (evidence.isEmpty) {
    return -1;
  }
  evidence.sort((a, b) => number(a['start']).compareTo(number(b['start'])));
  var spent = 0, last = 0;
  for (final v in evidence) {
    final stop = number(v['end']).toInt();
    spent += math.max(0, stop - math.max(last, number(v['start']).toInt()));
    last = math.max(last, stop);
  }
  return math.max(0, (budget - spent + 59999) ~/ 60000);
}

// One geometry for hour rules, items, drag feedback and both resize handles.
// Zoom the whole day for short planned appointments, never inflate individual
// events. Recorded second-by-second activity does not change the zoom.
class DailyPlanScale {
  DailyPlanScale(this.start, this.end, List<Json> planned, double labelHeight) {
    var shortest = 15.0;
    for (final v in planned) {
      final minutes = (number(v['end']) - number(v['start'])) / 60000;
      if (minutes > 0) shortest = math.min(shortest, math.max(5.0, minutes));
    }
    pixels = math.max(1.85, (labelHeight * 1.4 + 6) / shortest);
  }
  final int start, end;
  late final double pixels;
  static const inset = 14.0;
  double y(int at) => inset + (at - start) / 60000 * pixels;
  int minute(double y, {bool allowEnd = false}) =>
      (((y - inset) / (5 * pixels)).round() * 5).clamp(
        0,
        (end - start) ~/ 60000 - (allowEnd ? 0 : 5),
      );
}

typedef DailyPlanSlot = ({
  Json row,
  int lane,
  int count,
  int before,
  int after,
});

// Keep each overlapping cluster parallel. Touch targets can grow in empty
// space, but meet at the midpoint between neighbouring appointments.
List<DailyPlanSlot> dailyPlanSlots(List<Json> rows, int start, int end) {
  final sorted =
      rows
          .where(
            (r) =>
                number(r['start']) < end &&
                number(r['end']) > start &&
                number(r['end']) > number(r['start']),
          )
          .toList()
        ..sort((a, b) => number(a['start']).compareTo(number(b['start'])));
  final result = <DailyPlanSlot>[];
  var i = 0;
  var previous = start;
  while (i < sorted.length) {
    final lanes = <List<Json>>[];
    final clusterStart = sorted[i]['start'] as int;
    var until = sorted[i]['end'] as int;
    while (i < sorted.length && sorted[i]['start'] < until) {
      final item = sorted[i++];
      until = math.max(until, item['end'] as int);
      final free = lanes.indexWhere((l) => l.last['end'] <= item['start']);
      if (free < 0) {
        lanes.add([item]);
      } else {
        lanes[free].add(item);
      }
    }
    final next = i == sorted.length ? end : sorted[i]['start'] as int;
    for (final (lane, items) in lanes.indexed) {
      for (final (j, row) in items.indexed) {
        final a = row['start'] as int;
        final b = row['end'] as int;
        final previousEnd = j > 0 ? items[j - 1]['end'] as int : previous;
        final followingStart = j + 1 < items.length
            ? items[j + 1]['start'] as int
            : next;
        result.add((
          row: row,
          lane: lane,
          count: lanes.length,
          before: math.max(
            start,
            (previousEnd + (j > 0 ? a : clusterStart)) ~/ 2,
          ),
          after: math.min(
            end,
            (followingStart + (j + 1 < items.length ? b : until)) ~/ 2,
          ),
        ));
      }
    }
    previous = until;
  }
  return result;
}

List<(int, int)> dailyPlanGaps(List<Json> planned, int start, int end) {
  final gaps = <(int, int)>[];
  var cursor = start;
  final ranges = [
    for (final r in planned)
      (
        ((r['start'] as int) - number(r['data']?['before']).toInt() * 60000)
            .clamp(start, end),
        ((r['end'] as int) + number(r['data']?['after']).toInt() * 60000).clamp(
          start,
          end,
        ),
      ),
  ]..sort((a, b) => a.$1.compareTo(b.$1));
  for (final (a, b) in ranges) {
    if (a > cursor) gaps.add((cursor, a));
    cursor = math.max(cursor, b);
  }
  if (cursor < end) gaps.add((cursor, end));
  return gaps;
}

String _planDue(String value, DateTime day) {
  final parsed = DateTime.tryParse(value);
  if (parsed == null) return 'Due $value';
  final format = parsed.year == day.year
      ? DateFormat.MMMd()
      : DateFormat.yMMMd();
  return 'Due ${format.format(parsed)}';
}

extension _VisualDailyPlan on _DailyState {
  List<Json> get clockSegments =>
      rows(data['focus']?['timer']?['segments']).toList();
  List<Json> recorded(int start, int end) {
    final key = (
      revision,
      number(data['focus']?['version']).toInt(),
      start,
      math.min(now, end) ~/ 15000,
    );
    if (historyCache.containsKey(key)) {
      return historyCache[key]!;
    }
    if (historyCache.length >= 6) {
      historyCache.clear();
    }
    final evidence = <Json>[];
    for (final v in clockSegments) {
      final stop = v['end'] == 0
          ? math.min(now, number(data['focus']?['timer']?['end']).toInt())
          : v['end'];
      if (stop > v['start']) {
        evidence.add({...v, 'rank': 3, 'source': v['mode'], 'end': stop});
      }
    }
    for (final row in items) {
      if (row['owned'] != true) {
        continue;
      }
      final Json v = row['data'];
      if ([
        'timeline',
        'work',
        'sleep',
        'activity',
        'place',
        'meditation',
      ].contains(v['kind'])) {
        evidence.add({
          'id': row['id'],
          'start': v['start'],
          'end': v['end'],
          'source': v['source'],
          'activity': v['kind'] == 'sleep'
              ? 'Sleep'
              : v['kind'] == 'work'
              ? 'Work'
              : v['title'],
          'rank': v['kind'] == 'timeline' ? 4 : 2,
        });
      }
      if (v['kind'] == 'browser' && v['end'] > start && v['start'] < end) {
        for (final sample in rows(v['browser']?['ranges'])) {
          evidence.add({
            'id': row['id'],
            'start': sample['at'],
            'end': sample['end'],
            'source': 'Browser · active',
            'activity': switch (sample['category']) {
              'Social' => 'Social media',
              'Leisure' => 'Entertainment',
              'Learning' => 'Learning',
              'Work' => 'Work',
              _ => 'Browsing',
            },
            'rank': 2,
          });
        }
      }
      if (v['kind'] == 'usage' && v['end'] > start && v['start'] < end) {
        for (final field in (v['values'] as Map? ?? {}).entries) {
          if (!field.key.toString().startsWith('slot:')) {
            continue;
          }
          final base = int.tryParse(field.key.toString().substring(5));
          if (base == null) {
            continue;
          }
          for (var bit = 0; bit < 36; bit++) {
            if ((number(field.value).toInt() & (1 << bit)) == 0) {
              continue;
            }
            final at = (v['start'] as int) + (base * 36 + bit) * 15000;
            evidence.add({
              'id': row['id'],
              'start': at,
              'end': at + 15000,
              'activity': 'Screen time',
              'source': '${v["source"]} · estimate',
              'rank': 1,
            });
          }
        }
      }
    }
    for (final r in rows(data['body']?['entries'])) {
      final entry = r['entry'];
      if (entry == null || !['sleep', 'workout'].contains(entry['type'])) {
        continue;
      }
      final from = DateTime.tryParse(entry['at'] ?? '')?.millisecondsSinceEpoch;
      final until = DateTime.tryParse(entry['end'] ?? '')
          ?.millisecondsSinceEpoch;
      if (from == null || until == null || until <= from) {
        continue;
      }
      evidence.add({
        'id': r['id'],
        'start': from,
        'end': until,
        'source': 'Health · ${entry['source']}',
        'activity': entry['type'] == 'sleep' ? 'Sleep' : 'Exercise',
        'rank': 2,
      });
    }
    return historyCache[key] = dailyTimeline(evidence, start, end);
  }

  Future<void> keepPlan() {
    final key = '$outbox/plan';
    final value = planPreview.isEmpty && planUndo.isEmpty
        ? null
        : jsonEncode({
            'day': planDay,
            'fingerprint': planFingerprint,
            'revision': planRevision,
            'preview': planPreview,
            'submission': planSubmission,
            'undo': planUndo,
          });
    final write = savingPlan.then((_) async {
      if (value == null) {
        await LedgerApi.storage.delete(key: key);
      } else {
        await LedgerApi.storage.write(key: key, value: value);
      }
    });
    savingPlan = write.catchError((Object e) {
      if (active) {
        message('Could not store this plan. ${reason(e)}');
      }
    });
    return write;
  }

  Future<void> loadWorkLinks() async {
    final generation = ++linkGeneration;
    final deadline = DateTime.now().add(const Duration(minutes: 5));
    var expires = deadline;
    final source = <Json>[];
    Future<void> projects() async {
      try {
        final result = await room.call('work-links', {});
        final expiry = DateTime.tryParse(result['expires'] ?? '');
        if (expiry != null && expiry.isBefore(expires)) {
          expires = expiry;
        }
        source.addAll(
          rows(result['links']).where((r) => r['assigned'] != false),
        );
      } catch (_) {}
    }

    Future<void> study() async {
      if (!includeAcademy) {
        return;
      }
      try {
        final gate = await api.post('v1/learning/access', {});
        if (gate['locked'] != false ||
            gate['pinEnabled'] != false ||
            !active ||
            generation != linkGeneration) {
          return;
        }
        final expiry = DateTime.tryParse(gate['expiresAt'] ?? '');
        if (expiry == null || !expiry.isAfter(DateTime.now())) {
          return;
        }
        if (expiry.isBefore(expires)) {
          expires = expiry;
        }
        final seen = <String>{};
        var cursor = '';
        while (active &&
            generation == linkGeneration &&
            includeAcademy &&
            seen.add(cursor)) {
          final result = await api.post('v1/learning/academy', {
            'action': 'studyPlan',
            'cursor': cursor,
          });
          if (!active || generation != linkGeneration || !includeAcademy) {
            return;
          }
          for (final entry in rows(result['courses'])) {
            if (number(entry['minutes']) <= 0) {
              continue;
            }
            source.add({
              'study': true,
              'studyVersion': entry['version'],
              'courseVersion': entry['courseVersion'],
              'id': sha256
                  .convert(utf8.encode('study/${entry["id"]}'))
                  .toString(),
              'title': entry['action'],
              'project': entry['title'],
              'activity': 'Learning',
              'due': entry['examDay'],
              'priority': number(entry['priority']) > 0 ? 'High' : 'Normal',
              'minutes': math
                  .min(
                    number(entry['minutes']).toInt(),
                    number(entry['daily']).toInt(),
                  )
                  .clamp(5, 180),
            });
          }
          cursor = result['next'] ?? '';
        }
      } catch (_) {}
    }

    await Future.wait([projects(), study()]);
    if (!active || generation != linkGeneration || tab != 'Planner') {
      return;
    }
    linkExpires?.cancel();
    if (!expires.isAfter(DateTime.now())) {
      source.clear();
    }
    workLinks = source;
    linkExpires = Timer(expires.difference(DateTime.now()), () {
      if (active && generation == linkGeneration) {
        workLinks = [];
        draw();
      }
    });
    draw();
  }

  String dayFingerprint(List<Json> all, DateTime d) => jsonEncode([
    for (final row in _dyAgenda(all, d))
      [row['id'], row['version'], row['start'], row['end']],
  ]);

  List<Json> unscheduled(DateTime d) {
    final busy = [
      ..._dyAgenda(items, d),
      if (planDay == _healthDate(d)) ...planPreview,
    ];
    final used = {
      for (final r in busy) ...[
        r['data']?['options']?['task'],
        r['data']?['options']?['dailyTask'],
      ],
    };
    final list = <Json>[
      for (final link in workLinks)
        if (!used.contains(link['id']) &&
            link['direct'] != true &&
            (link['starts'] ?? '').toString().compareTo(_healthDate(d)) <= 0)
          {
            ...link,
            if (link['study'] != true) 'link': link['id'],
            'activity': link['activity'] ?? 'Work',
          },
      for (final x in items)
        if (x['owned'] == true &&
            ['task', 'training'].contains(x['kind']) &&
            x['data']['done'] != true &&
            !used.contains(x['id']) &&
            (number(x['data']['start']) == 0 ||
                x['kind'] == 'training' &&
                    _healthDate(_dyDate(x['data']['start'])) == _healthDate(d)))
          {
            'id': x['id'],
            'title': x['data']['title'],
            'training': x['kind'] == 'training',
            if (x['kind'] == 'training') 'trainingVersion': x['version'],
            'priority': x['data']['priority'],
            'activity': x['kind'] == 'training' ? 'Exercise' : 'Work',
            'minutes': 0,
          },
    ];
    final history = <String, List<int>>{};
    for (final row in clockSegments) {
      final elapsed = (number(row['end']) - number(row['start'])) ~/ 60000;
      if (elapsed < 5 || elapsed > 240 || row['break'] == true) {
        continue;
      }
      (history[row['activity'] ?? 'Work'] ??= []).add(elapsed);
    }
    for (final durations in history.values) {
      durations.sort();
    }
    for (final entry in list) {
      if (number(entry['minutes']) > 0) {
        continue;
      }
      final hist = history[entry['activity']] ?? [];
      entry['minutes'] = hist.length >= 3 ? hist[hist.length ~/ 2] : 30;
      entry['estimate'] = hist.length >= 3
          ? 'Median of ${hist.length} recorded intervals'
          : 'Default duration';
    }
    list.sort(dailyTaskOrder);
    return list;
  }

  bool canMove(Json row) =>
      row['kind'] == 'block' &&
      row['owned'] == true &&
      row['data']['done'] != true &&
      [null, '', 'none'].contains(row['data']['repeat']) &&
      row['data']['options']?['pin'] != 'yes';
  String scheduleTitle(Json row) {
    final options = row['data']?['options'];
    final id = options?['task'] ?? options?['dailyTask'];
    final match = id == null
        ? null
        : workLinks.where((v) => v['id'] == id).firstOrNull;
    return match?['title'] ??
        row['data']?['title'] ??
        row['activity'] ??
        'Block';
  }

  void stageBlock(
    DateTime d,
    Json task,
    int at,
    int minutes, {
    String? reason,
  }) {
    if (acceptingPlan || planSubmission != null) {
      message('Retry the saved submission before making changes.');
      return;
    }
    if (at < _dyDay(d, 0).millisecondsSinceEpoch ||
        at + minutes * 60000 > _dyDay(d, 1).millisecondsSinceEpoch) {
      message('Choose a block inside the day.');
      return;
    }
    if (planDay != null && planDay != _healthDate(d)) {
      message('Accept or discard the other day’s draft first.');
      return;
    }
    if (planPreview.isEmpty) {
      planFingerprint = dayFingerprint(items, d);
      planRevision = data['calendarRevision'];
      planDay = _healthDate(d);
    }
    final Json? old = task['data'];
    final id = task['id'];
    final v = <String, dynamic>{
      if (old != null)
        ...old
      else ...{
        ...draft(
          'block',
          title: task['study'] == true
              ? 'Study'
              : task['training'] == true
              ? 'Training'
              : task['link'] == null
              ? task['title']
              : 'Project work',
        ),
        'category': task['activity'] ?? 'Work',
        'options': {
          'draftRef': requestKey(),
          if (task['remainderOf'] != null) ...{
            'remainderOf': task['remainderOf'],
            if (task['sourceTask'] != null) 'task': task['sourceTask'],
            if (task['dailyTask'] != null) 'dailyTask': task['dailyTask'],
          } else if (task['link'] != null)
            'task': task['link']
          else
            'dailyTask': id,
        },
      },
      'start': at,
      'end': at + minutes * 60000,
    };
    planPreview.removeWhere((p) => p['id'] == id);
    planPreview.add({
      'id': id,
      'data': v,
      'kind': 'block',
      'start': at,
      'end': v['end'],
      'pending': true,
      for (final field in const [
        'studyVersion',
        'courseVersion',
        'trainingVersion',
      ])
        if (task[field] is int) field: task[field],
      'reason': reason ?? 'Manually placed',
      if (task['version'] != null && task['link'] != null)
        'projectVersion': task['version']
      else if (task['projectVersion'] != null)
        'projectVersion': task['projectVersion'],
      'original': task.containsKey('original')
          ? task['original']
          : (old == null ? null : task),
    });
    unawaited(keepPlan().catchError((_) {}));
    draw();
  }

  Future<void> suggestDay(DateTime d) async {
    await loadWorkLinks();
    if (!active) {
      return;
    }
    if (planPreview.isNotEmpty) {
      message('Accept or discard the current draft first.');
      return;
    }
    noFit.clear();
    final agenda = _dyAgenda(items, d);
    final timer = data['focus']?['timer'];
    displaced = [];
    final live = timer?['phase'] == 'focus' || timer?['phase'] == 'break';
    final reservedUntil = live && number(timer?['pausedAt']) == 0
        ? (timer['mode'] == 'Timer'
              ? now + 30 * 60000
              : number(timer['end']).toInt())
        : now;
    final late = <Json>[], remainder = <Json>[];
    final segments = clockSegments;
    final allocated = {
      for (final r in agenda) r['data']['options']?['remainderOf'],
    };
    final fixed = agenda.where((r) => !canMove(r)).toList();
    for (final r in agenda) {
      if (!canMove(r) ||
          r['start'] < d.millisecondsSinceEpoch ||
          live && timer?['block'] == r['id'] ||
          allocated.contains(r['id'])) {
        continue;
      }
      final remaining = dailyRemainder(r, segments);
      if (r['end'] <= now && remaining >= 5) {
        final opts = r['data']['options'];
        remainder.add({
          'id': 'remaining-${r['id']}',
          'title': r['data']['title'],
          'activity': r['data']['category'],
          'minutes': remaining,
          'remainderOf': r['id'],
          'sourceTask': opts?['task'],
          'dailyTask': opts?['dailyTask'],
          'estimate':
              '$remaining min remaining after logged time · original retained',
        });
      }
      if (remaining != -1 || (r['start'] <= now && r['end'] > now)) {
        continue;
      }
      final overlap = fixed.any(
        (v) => v['start'] < r['end'] && v['end'] > r['start'],
      );
      if (r['end'] <= now || r['start'] < reservedUntil || overlap) {
        late.add(r);
      }
    }
    final busy = <Json>[
      for (final r in agenda)
        if (!late.contains(r))
          {
            'start':
                (r['start'] as int) -
                (number(r['data']['before']).toInt() + 5) * 60000,
            'end':
                (r['end'] as int) +
                (number(r['data']['after']).toInt() + 5) * 60000,
          },
      if (reservedUntil > now) {'start': now, 'end': reservedUntil},
    ];
    final from = math.max(
      now,
      DateTime(d.year, d.month, d.day, workFrom).millisecondsSinceEpoch,
    );
    final end = DateTime(d.year, d.month, d.day, workTo).millisecondsSinceEpoch;
    final bands = <String, Map<int, int>>{};
    for (final r in segments) {
      if (r['break'] == true ||
          number(r['end']) - number(r['start']) < 15 * 60000) {
        continue;
      }
      final band = bands[r['activity'] ?? 'Work'] ??= <int, int>{};
      final hour = _dyDate(r['start']).hour;
      band[hour] = (band[hour] ?? 0) + 1;
    }
    for (final task in [...late, ...remainder, ...unscheduled(d)]) {
      final category = task['activity'] ?? task['data']?['category'] ?? 'Work';
      final preferred =
          (bands[category] ?? <int, int>{}).entries
              .where((v) => v.value >= 3 && v.key >= workFrom && v.key < workTo)
              .toList()
            ..sort((a, b) => b.value.compareTo(a.value));
      final delayed = task['data'] != null;
      final minutes = (delayed
          ? ((number(task['end']) - number(task['start'])) ~/ 60000)
          : number(task['minutes']).toInt());
      final deadline = number(task['deadline']).toInt();
      final until = deadline > from ? math.min(end, deadline) : end;
      final earliest = ((from + 299999) ~/ 300000) * 300000;
      final best = dailyGap(busy, earliest, until, minutes * 60000);
      if (best == null || minutes < 1 || planPreview.length >= 250) {
        if (delayed || task['remainderOf'] != null) {
          displaced.add(task);
        }
        noFit[task['id']] = planPreview.length >= 250
            ? 'Review this batch before adding more tasks'
            : 'No free ${minutes}m window before ${_dyClock(until)}';
        continue;
      }
      int? preferredAt;
      if (!delayed && preferred.isNotEmpty && deadline == 0) {
        final slot = DateTime(
          d.year,
          d.month,
          d.day,
          preferred.first.key,
        ).millisecondsSinceEpoch;
        if (slot >= earliest &&
            dailyGap(busy, slot, until, minutes * 60000) == slot) {
          preferredAt = slot;
        }
      }
      final at = preferredAt ?? best;
      stageBlock(
        d,
        task,
        at,
        minutes,
        reason: delayed
            ? task['end'] <= now
                  ? 'No linked session at ${_dyClock(task['start'])}'
                  : 'Time conflict at ${_dyClock(task['start'])}'
            : preferredAt != null
            ? '$category at ${preferred.first.key}:00 · ${preferred.first.value} sessions${task['estimate'] == null ? '' : ' · ${task['estimate']}'}'
            : deadline > 0
            ? 'Deadline ${task['due']} ${task['dueTime']} ${task['zone']}'
            : task['estimate'] ?? 'Earliest opening · $minutes min',
      );
      busy.add({'start': at, 'end': at + (minutes + 5) * 60000});
    }
    draw();
    if (planPreview.isEmpty) {
      message(
        'No open tasks fit the remaining hours. Fixed events are preserved.',
      );
    }
  }

  Future<void> reviewPlan(DateTime d) async {
    if (planDay != _healthDate(d) ||
        planPreview.isEmpty ||
        acceptingPlan ||
        planSubmission != null) {
      return;
    }
    acceptingPlan = true;
    draw();
    try {
      await load();
      if (!active || tab != 'Planner') {
        return;
      }
      await loadWorkLinks();
      if (!mounted || !active || tab != 'Planner' || api.obscured.value) {
        return;
      }
      final slots = _dyAgenda(items, d);
      final revised = <Json>[];
      final conflicts = <String>[];
      for (final row in planPreview) {
        final next = Map<String, dynamic>.from(row);
        final original = row['original'];
        if (original != null) {
          final fresh = slots.where((r) => r['id'] == row['id']).firstOrNull;
          if (fresh == null ||
              !canMove(fresh) ||
              fresh['version'] != original['version']) {
            conflicts.add(
              'A scheduled block was changed or removed. Remove that move to protect newer edits.',
            );
          }
        }
        final options = row['data']['options'];
        final task = options?['task'], id = options?['dailyTask'];
        if (task != null) {
          final link = workLinks
              .where((v) => v['id'] == task && v['assigned'] != false)
              .firstOrNull;
          if (link == null) {
            conflicts.add(
              'A linked task is no longer available. Unlock Projects or remove its block.',
            );
          } else {
            next['projectVersion'] = link['version'];
          }
        }
        if (row['studyVersion'] != null) {
          final study = workLinks
              .where((v) => v['study'] == true && v['id'] == id)
              .firstOrNull;
          if (study == null) {
            conflicts.add(
              'A study commitment is unavailable. Include Academy or remove its block.',
            );
          } else {
            next['studyVersion'] = study['studyVersion'];
            next['courseVersion'] = study['courseVersion'];
          }
        } else if (id != null &&
            original == null &&
            options?['remainderOf'] == null) {
          final source = items
              .where(
                (v) =>
                    v['id'] == id &&
                    v['owned'] == true &&
                    v['data']['done'] != true,
              )
              .firstOrNull;
          if (source == null) {
            conflicts.add(
              'A source task or training plan is unavailable or complete. Remove its block.',
            );
          } else if (row['trainingVersion'] != null) {
            next['trainingVersion'] = source['version'];
          }
        }
        revised.add(next);
      }
      if (conflicts.isNotEmpty) {
        throw ApiFailure(conflicts.toSet().join(' '));
      }
      final fingerprint = dayFingerprint(items, d);
      final revision = data['calendarRevision'];
      if (revision == null) {
        throw const ApiFailure(
          'Refresh the calendar before reviewing this draft.',
        );
      }
      final accepted = await confirm(
        context,
        'Review against the latest calendar?',
        'Keep the ${revised.length} draft times and use the latest eligible task and schedule revisions. Review overlaps and deadlines before accepting. Nothing is scheduled yet.',
        proceed: 'Keep draft times',
      );
      if (!accepted ||
          !active ||
          api.obscured.value ||
          tab != 'Planner' ||
          data['calendarRevision'] != revision) {
        return;
      }
      planPreview = revised;
      planRevision = revision;
      planFingerprint = fingerprint;
      await keepPlan();
    } finally {
      acceptingPlan = false;
      draw();
    }
  }

  Future<void> acceptPlan(DateTime d) async {
    if (planDay != _healthDate(d) || planPreview.isEmpty) {
      return;
    }
    if (acceptingPlan) {
      return;
    }
    acceptingPlan = true;
    draw();
    try {
      if (planSubmission == null) {
        final slots = _dyAgenda(items, d);
        if (dayFingerprint(items, d) != planFingerprint ||
            data['calendarRevision'] == null ||
            (planRevision != null &&
                planRevision != data['calendarRevision'])) {
          throw const ApiFailure(
            'The calendar changed. Use Review changes to keep your draft times.',
          );
        }
        final projects = <String, int>{},
            study = <String, int>{},
            courses = <String, int>{},
            training = <String, int>{};
        for (final row in planPreview) {
          final dailyTask = row['data']['options']?['dailyTask'];
          if (dailyTask is String) {
            if (row['studyVersion'] is int && row['courseVersion'] is int) {
              study[dailyTask] = row['studyVersion'];
              courses[dailyTask] = row['courseVersion'];
            }
            if (row['trainingVersion'] is int) {
              training[dailyTask] = row['trainingVersion'];
            }
          }
          final link = row['data']['options']?['task'];
          if (link is! String) {
            continue;
          }
          final original =
              row['projectVersion'] ??
              workLinks.where((x) => x['id'] == link).firstOrNull?['version'];
          if (original is! int) {
            throw const ApiFailure('Refresh linked tasks before accepting.');
          }
          projects[link] = original;
        }
        final changed = planPreview.map((p) => p['id']).toSet();
        final busy = slots.where((v) => !changed.contains(v['id'])).toList();
        for (final row in planPreview) {
          if (busy.any(
            (v) => v['start'] < row['end'] && v['end'] > row['start'],
          )) {
            throw const ApiFailure('Resolve overlapping blocks before saving.');
          }
          busy.add(row);
        }
        final batch = [
          for (final r in planPreview) change(r['data'], r['original']),
        ];
        planSubmission = {
          'changes': batch,
          'planCheck': {
            'token': requestKey(),
            'projects': projects,
            'courses': courses,
            'study': study,
            'training': training,
            'revision': data['calendarRevision'],
          },
        };
      }
      await keepPlan();
      if (!active) {
        return;
      }
      await room.call('sync', {...params, ...planSubmission!});
      if (!active) {
        return;
      }
      planUndo = [...planPreview];
      displaced = [];
      planPreview = [];
      planDay = null;
      planSubmission = null;
      await keepPlan();
      await load();
    } on ApiFailure catch (e) {
      if (e.code == 409) {
        planSubmission = null;
        await keepPlan();
        if (active) {
          await load();
        }
      }
      if (e.network) {
        message('Saved here. Retry this same plan when online.');
        return;
      }
      rethrow;
    } finally {
      acceptingPlan = false;
      draw();
    }
  }

  Future<void> undoPlan() async {
    final changes = <Json>[];
    for (final r in planUndo) {
      final prior = r['original'];
      final found = items
          .where(
            (v) => prior != null
                ? v['id'] == prior['id']
                : v['data']['options']?['draftRef'] ==
                      r['data']['options']['draftRef'],
          )
          .firstOrNull;
      if (found == null ||
          found['version'] != (prior == null ? 1 : prior['version'] + 1)) {
        throw const ApiFailure('A block changed. Review it before undoing.');
      }
      changes.add(
        prior == null
            ? {
                'token': requestKey(),
                'remove': true,
                'id': found['id'],
                'version': found['version'],
              }
            : change(prior['data'], found),
      );
    }
    await room.call('sync', {...params, 'changes': changes});
    planUndo = [];
    await keepPlan();
    await load();
  }

  Future<void> blockTime(DateTime d, Json task) async {
    final stamp = _dyDate(task['start'] ?? now);
    final start = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(stamp),
    );
    if (!mounted || !active || start == null) {
      return;
    }
    final minutes = await _chooseFocusDuration(
      context,
      number(
        task['minutes'] ??
            ((number(task['end']) - number(task['start'])) ~/ 60000),
      ).toInt().clamp(5, 180),
      title: task['estimate'] == null
          ? 'Block duration'
          : 'Block duration · ${task['estimate']}',
    );
    if (minutes != null && active) {
      stageBlock(
        d,
        task,
        DateTime(
          d.year,
          d.month,
          d.day,
          start.hour,
          start.minute,
        ).millisecondsSinceEpoch,
        minutes,
      );
    }
  }

  void startBlock(Json row) {
    if ([
      'focus',
      'break',
      'long break',
    ].contains(data['focus']?['timer']?['phase'])) {
      if (data['focus']['timer']['block'] != row['id']) {
        message('Finish or pause the current timer before switching blocks.');
      }
      select('Mind');
      return;
    }
    final v = row['data'];
    final activity = _clockActivities.contains(v['category'])
        ? v['category']
        : 'Work';
    _clockSetup[api] = {
      'block': row['id'],
      'mode': 'Countdown',
      'activity': activity,
      'link': v['options']?['task'] ?? '',
      'minutes': ((number(row['end']) - number(row['start'])) ~/ 60000).clamp(
        1,
        180,
      ),
    };
    select('Mind');
  }

  List<Widget> visualDay(BuildContext ctx, DateTime d) {
    final start = d.millisecondsSinceEpoch,
        end = _dyDay(d, 1).millisecondsSinceEpoch;
    final today = now >= start && now < end;
    final draftHere = planDay == _healthDate(d);
    final tasks = unscheduled(d);
    final blocks = _dyAgenda(
      items,
      d,
    ).where((e) => !planPreview.any((p) => p['id'] == e['id'])).toList();
    if (draftHere) {
      blocks.addAll(planPreview);
    }
    final scheduled = blocks
        .where((v) => canMove(v) && v['pending'] != true)
        .toList();
    final timer = data['focus']?['timer'];
    final live = timer?['phase'] == 'focus' || timer?['phase'] == 'break';
    final linked = clockSegments;
    final retained = {
      for (final v in blocks) v['data']?['options']?['remainderOf'],
    };
    final delayed = today && !draftHere
        ? scheduled.where((v) {
            if (retained.contains(v['id'])) {
              return false;
            }
            if (v['end'] <= now) {
              final rem = dailyRemainder(v, linked);
              return (live && timer?['block'] == v['id']) ||
                  rem < 0 ||
                  rem >= 5;
            }
            return v['start'] > now &&
                blocks.any(
                  (f) =>
                      !canMove(f) &&
                      f['start'] < v['end'] &&
                      f['end'] > v['start'],
                );
          }).toList()
        : <Json>[];
    final alertKey = jsonEncode([
      _healthDate(d),
      data['calendarRevision'],
      for (final v in delayed) v['id'],
    ]);
    final actual = recorded(start, end);
    String previewClock(int minute) {
      final task = draggedTask;
      final at = start + minute * 60000;
      if (task == null) {
        return _dyClock(at);
      }
      final original = task['row'];
      if (task['resize'] == true) {
        final a = task['leading'] == true
            ? math.min(at, (original['end'] as int) - 300000)
            : original['start'] as int;
        final b = task['leading'] == true
            ? original['end'] as int
            : math.max(at, a + 300000);
        return '${_dyClock(a)}–${_dyClock(b)} · ${_dyDuration((b - a) / 60000)}';
      }
      final length = task['start'] == null
          ? (number(task['minutes'] ?? 30).toInt().clamp(5, 480))
          : ((number(task['end']) - number(task['start'])) ~/ 60000).clamp(
              5,
              1440,
            );
      return '${_dyClock(at)}–${_dyClock(at + length * 60000)} · ${_dyDuration(length)}';
    }

    final gaps = dailyPlanGaps(blocks, start, end);
    final scale = DailyPlanScale(
      start,
      end,
      blocks,
      MediaQuery.textScalerOf(ctx).scale(13),
    );
    final top = scale.y;
    final currentDay = _healthDate(d);
    if (gridDay != currentDay || planScale != scale.pixels) {
      if (gridDay == currentDay && planScale > 0) {
        final previous = planScroll.hasClients ? planScroll.offset : gridOffset;
        gridOffset = previous / planScale * scale.pixels;
      } else {
        final first = blocks.fold<int>(
          end,
          (a, r) => math.min(a, r['start'] as int),
        );
        final target = today
            ? now
            : first < end
            ? first
            : start + 3600000 * workFrom;
        gridOffset = math.max(0.0, top(target) - 100.0);
        selectedBlock = null;
      }
      gridDay = currentDay;
      planScale = scale.pixels;
      if (planScroll.hasClients) positionGrid();
    }

    final plannedSlots = dailyPlanSlots(blocks, start, end);
    final recordedSlots = showRecorded
        ? dailyPlanSlots(actual, start, end)
        : const <DailyPlanSlot>[];
    Widget drag(Json row, Widget child) {
      final anchor = row['start'] == null
          ? pointerDragAnchorStrategy
          : childDragAnchorStrategy;
      return windowsClient
          ? Draggable<Json>(
              data: row,
              dragAnchorStrategy: anchor,
              feedback: Material(
                child: Padding(
                  padding: const EdgeInsets.all(10),
                  child: Text(
                    row['resize'] == true
                        ? row['leading'] == true
                              ? 'Resize start'
                              : 'Resize end'
                        : row['data']?['title'] ?? row['title'],
                  ),
                ),
              ),
              child: child,
            )
          : LongPressDraggable<Json>(
              data: row,
              dragAnchorStrategy: anchor,
              feedback: Material(
                child: Text(
                  row['resize'] == true
                      ? row['leading'] == true
                            ? 'Resize start'
                            : 'Resize end'
                      : row['data']?['title'] ?? row['title'],
                ),
              ),
              child: child,
            );
    }

    final groups = <String, List<Json>>{};
    for (final task in tasks.take(visibleTasks)) {
      final project = (task['project'] ?? '').toString().trim();
      (groups[project] ??= []).add(task);
    }
    final scheme = Theme.of(ctx).colorScheme;
    final tray = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (tasks.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 24),
            child: Text('Nothing left to schedule.'),
          ),
        for (final group in groups.entries) ...[
          if (group.key.isNotEmpty || groups.length > 1)
            Padding(
              padding: const EdgeInsets.fromLTRB(6, 16, 6, 8),
              child: Text(
                group.key.isEmpty ? 'Other tasks' : group.key,
                style: TextStyle(
                  color: scheme.primary,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          for (final task in group.value)
            drag(
              task,
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Material(
                  color: scheme.surfaceContainerHighest.withValues(alpha: .5),
                  borderRadius: BorderRadius.circular(14),
                  clipBehavior: Clip.antiAlias,
                  child: InkWell(
                    onTap: () {
                      if (tasksDrawer) {
                        tasksDrawer = false;
                        draw();
                      }
                      unawaited(blockTime(d, task));
                    },
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(8, 12, 12, 12),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Icon(
                            Icons.drag_indicator,
                            size: 19,
                            color: scheme.onSurfaceVariant,
                          ),
                          gapX(8),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  task['title'] ?? 'Task',
                                  style: const TextStyle(
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                                gap(7),
                                Wrap(
                                  spacing: 10,
                                  runSpacing: 5,
                                  children: [
                                    Tooltip(
                                      message:
                                          task['estimate'] ??
                                          'Estimated duration',
                                      child: Text(
                                        _dyDuration(number(task['minutes'])),
                                        style: muted,
                                      ),
                                    ),
                                    if ((task['due'] ?? '') != '')
                                      Tooltip(
                                        message: [
                                          task['due'],
                                          task['dueTime'],
                                          task['zone'],
                                        ].whereType<String>().join(' '),
                                        child: Text(
                                          _planDue(task['due'].toString(), d),
                                          style: muted,
                                        ),
                                      ),
                                  ],
                                ),
                                if (noFit[task['id']] != null)
                                  Text(noFit[task['id']]!, style: muted),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
        if (visibleTasks < tasks.length)
          TextButton(
            onPressed: () {
              visibleTasks += 40;
              draw();
            },
            child: Text('Show more · ${tasks.length - visibleTasks} remaining'),
          ),
      ],
    );
    int minute(Offset position) {
      final box = planClock.currentContext?.findRenderObject() as RenderBox?;
      if (box == null) return 0;
      final task = draggedTask;
      final dy =
          box.globalToLocal(position).dy +
          number(task?['dragInset']).toDouble();
      return scale.minute(
        dy,
        allowEnd: task?['resize'] == true && task?['leading'] != true,
      );
    }

    void stopScrolling() {
      planEdgeTimer?.cancel();
      planEdgeTimer = null;
    }

    void edge(Offset point) {
      final box = planViewport.currentContext?.findRenderObject() as RenderBox?;
      if (box == null) {
        return;
      }
      final y = box.globalToLocal(point).dy;
      final speed = y < 56
          ? -10
          : y > box.size.height - 56
          ? 10
          : 0;
      stopScrolling();
      if (speed == 0) {
        return;
      }
      planEdgeTimer = Timer.periodic(const Duration(milliseconds: 25), (timer) {
        if (!active || !planScroll.hasClients || dragMinute == null) {
          timer.cancel();
          return;
        }
        final pos = planScroll.position;
        final offset = (pos.pixels + speed)
            .clamp(pos.minScrollExtent, pos.maxScrollExtent)
            .toDouble();
        if (offset == pos.pixels) {
          timer.cancel();
          return;
        }
        planScroll.jumpTo(offset);
        dragMinute = minute(point);
        draw();
      });
    }

    final viewportHeight = (MediaQuery.sizeOf(ctx).height - 295).clamp(
      420.0,
      1100.0,
    );
    final grid = SizedBox(
      key: planViewport,
      height: viewportHeight,
      child: SingleChildScrollView(
        key: PageStorageKey('planner/$owner'),
        controller: planScroll,
        child: DragTarget<Json>(
          onMove: (details) {
            draggedTask = details.data;
            edge(details.offset);
            final m = minute(details.offset);
            if (dragMinute != m) {
              dragMinute = m;
              draw();
            }
          },
          onLeave: (_) {
            stopScrolling();
            dragMinute = null;
            draw();
          },
          onAcceptWithDetails: (details) {
            stopScrolling();
            final task = draggedTask = details.data;
            if (task['resize'] == true) {
              dragMinute = null;
              final original = task['row'] as Json;
              final requested = start + minute(details.offset) * 60000;
              final a = task['leading'] == true
                  ? math.min(requested, (original['end'] as int) - 300000)
                  : original['start'] as int;
              final b = task['leading'] == true
                  ? original['end'] as int
                  : math.max(requested, a + 300000);
              stageBlock(d, original, a, ((b - a) ~/ 60000).clamp(5, 1440));
              return;
            }
            final duration = task['start'] == null
                ? number(task['minutes'] ?? 30).toInt().clamp(5, 480)
                : ((number(task['end']) - number(task['start'])) ~/ 60000)
                      .clamp(5, 1440);
            final m = minute(details.offset);
            dragMinute = null;
            if (start + (m + duration) * 60000 > end) {
              message('Choose an earlier time.');
              draw();
              return;
            }
            stageBlock(
              d,
              {...task}..remove('dragInset'),
              start + m * 60000,
              duration,
            );
          },
          builder: (_, _, _) => LayoutBuilder(
            builder: (_, size) {
              final gutter = (MediaQuery.textScalerOf(ctx).scale(12) * 3.6 + 10)
                  .clamp(54.0, 104.0);
              final split = showRecorded && size.maxWidth >= 610;
              final middle = (size.maxWidth + gutter) / 2;
              final shown = [
                if (!showRecorded || split) ...plannedSlots,
                if (showRecorded) ...recordedSlots,
              ];
              return SizedBox(
                key: planClock,
                height: top(end) + DailyPlanScale.inset,
                child: Stack(
                  children: [
                    for (int h = start; h < end; h += 3600000)
                      Positioned(
                        top: top(h) - DailyPlanScale.inset,
                        height: DailyPlanScale.inset * 2,
                        left: 0,
                        right: 0,
                        child: Row(
                          children: [
                            SizedBox(
                              width: gutter,
                              child: Align(
                                alignment: AlignmentDirectional.centerStart,
                                child: FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Text(_dyClock(h), style: muted),
                                ),
                              ),
                            ),
                            const Expanded(child: Divider(height: 1)),
                          ],
                        ),
                      ),
                    if (split)
                      Positioned(
                        left: middle,
                        top: 0,
                        bottom: 0,
                        child: const VerticalDivider(width: 1),
                      ),
                    if (!showRecorded || split)
                      for (final (a, b) in gaps)
                        if (b - a >= 25 * 60000 &&
                            top(b) - top(a) >=
                                MediaQuery.textScalerOf(ctx).scale(14) * 1.6 +
                                    12)
                          Positioned(
                            top: top(a) + 6,
                            left: gutter + 4,
                            right: split ? size.maxWidth - middle + 6 : 6,
                            child: IgnorePointer(
                              child: Text(
                                'Free · ${_dyClock(a)}–${_dyClock(b)} · ${_dyDuration((b - a) / 60000)}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: muted,
                              ),
                            ),
                          ),
                    for (final slot in shown)
                      Builder(
                        builder: (context) {
                          final r = slot.row;
                          final planned = r['data'] != null;
                          final move =
                              planned &&
                              !acceptingPlan &&
                              planSubmission == null &&
                              (r['pending'] == true || canMove(r));
                          final pin =
                              planned &&
                              r['kind'] == 'block' &&
                              r['owned'] == true &&
                              r['data']['options']?['pin'] == 'yes';
                          final a = math.max(start, r['start'] as int),
                              b = math.min(end, r['end'] as int);
                          final height = top(b) - top(a);
                          final padding = math.max(0.0, (48 - height) / 2);
                          final hitTop = math.max(
                            top(slot.before),
                            top(a) - padding,
                          );
                          final hitEnd = math.min(
                            top(slot.after),
                            top(b) + padding,
                          );
                          final paneWidth =
                              (size.maxWidth - gutter) / (split ? 2 : 1);
                          final laneWidth = paneWidth / slot.count;
                          final laneLeft =
                              (split && !planned ? middle : gutter) +
                              laneWidth * slot.lane;
                          final inset = math.min(2.0, laneWidth * .03);
                          final textScale =
                              MediaQuery.textScalerOf(context).scale(13) / 13;
                          final roomy = laneWidth > 330 * textScale;
                          final handles =
                              move && windowsClient && laneWidth >= 205;
                          final time = '${_dyClock(a)}–${_dyClock(b)}';
                          final duration = _dyDuration((b - a) / 60000);
                          final title = scheduleTitle(r);
                          final label = '$time · $title · $duration';
                          final timerAvailable =
                              planned &&
                              r['pending'] != true &&
                              r['data']['done'] != true;
                          final canPin =
                              (pin || move) &&
                              r['pending'] != true &&
                              planPreview.isEmpty;
                          final color = r['pending'] == true
                              ? const Color(0xffe0aa58)
                              : move
                              ? mint
                              : const Color(0xff8caaff);
                          void togglePin() {
                            run(
                              () => write([
                                change({
                                  ...r['data'],
                                  'options': {
                                    ...?r['data']['options'] as Json?,
                                    'pin': pin ? 'no' : 'yes',
                                  },
                                }, r),
                              ]),
                            );
                          }

                          Future<void> details() async {
                            if (planned) {
                              selectedBlock = r['id'];
                              draw();
                            }
                            final action = await showModalBottomSheet<String>(
                              context: context,
                              isScrollControlled: true,
                              useSafeArea: true,
                              showDragHandle: true,
                              builder: (sheet) => SafeArea(
                                child: SingleChildScrollView(
                                  padding: const EdgeInsets.fromLTRB(
                                    20,
                                    4,
                                    20,
                                    22,
                                  ),
                                  child: Column(
                                    mainAxisSize: MainAxisSize.min,
                                    crossAxisAlignment:
                                        CrossAxisAlignment.stretch,
                                    children: [
                                      Text(title, style: heading),
                                      gap(6),
                                      Text('$time · $duration', style: muted),
                                      gap(16),
                                      if (move ||
                                          (planned && r['owned'] == true) ||
                                          !planned)
                                        ListTile(
                                          leading: const Icon(
                                            Icons.edit_calendar_outlined,
                                          ),
                                          title: Text(
                                            move
                                                ? 'Change time or duration'
                                                : planned
                                                ? 'Edit event'
                                                : 'Correct time',
                                          ),
                                          onTap: () =>
                                              Navigator.pop(sheet, 'edit'),
                                        ),
                                      if (timerAvailable)
                                        ListTile(
                                          leading: const Icon(
                                            Icons.play_arrow_rounded,
                                          ),
                                          title: const Text('Set up timer'),
                                          onTap: () =>
                                              Navigator.pop(sheet, 'timer'),
                                        ),
                                      if (canPin)
                                        ListTile(
                                          leading: Icon(
                                            pin
                                                ? Icons.push_pin
                                                : Icons.push_pin_outlined,
                                          ),
                                          title: Text(
                                            pin
                                                ? 'Make flexible'
                                                : 'Pin this block',
                                          ),
                                          onTap: () =>
                                              Navigator.pop(sheet, 'pin'),
                                        ),
                                      TextButton(
                                        onPressed: () => Navigator.pop(sheet),
                                        child: const Text('Close'),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            );
                            if (!active || tab != 'Planner') return;
                            switch (action) {
                              case 'edit':
                                if (!planned) {
                                  await run(() => correctTime(r));
                                } else if (move) {
                                  await blockTime(d, r);
                                } else {
                                  await editor(r['kind'], row: r);
                                }
                              case 'timer':
                                startBlock(r);
                              case 'pin':
                                togglePin();
                            }
                          }

                          Widget handle(bool leading) => drag(
                            {'row': r, 'resize': true, 'leading': leading},
                            Tooltip(
                              message: leading
                                  ? 'Drag to change start time'
                                  : 'Drag to change end time',
                              child: SizedBox(
                                width: 26,
                                child: Icon(
                                  leading
                                      ? Icons.vertical_align_top
                                      : Icons.unfold_more,
                                  size: 17,
                                ),
                              ),
                            ),
                          );
                          final pane = Semantics(
                            label: label,
                            button: true,
                            child: Tooltip(
                              message: label,
                              child: Material(
                                type: MaterialType.transparency,
                                child: InkWell(
                                  onFocusChange: (focused) {
                                    if (focused &&
                                        planned &&
                                        selectedBlock != r['id']) {
                                      selectedBlock = r['id'];
                                      draw();
                                    }
                                  },
                                  onTap: details,
                                  child: Padding(
                                    padding: EdgeInsets.only(
                                      top: top(a) - hitTop,
                                      bottom: hitEnd - top(b),
                                    ),
                                    child: DecoratedBox(
                                      key: ValueKey((
                                        'daily-event',
                                        r['id'],
                                        r['start'],
                                      )),
                                      decoration: BoxDecoration(
                                        color: Color.alphaBlend(
                                          color.withValues(
                                            alpha:
                                                planned &&
                                                    selectedBlock == r['id']
                                                ? .42
                                                : .21,
                                          ),
                                          scheme.surfaceContainer,
                                        ),
                                        borderRadius: BorderRadius.circular(
                                          math.min(9.0, height / 4),
                                        ),
                                        border: Border(
                                          left: BorderSide(
                                            color: color,
                                            width: math.min(
                                              4.0,
                                              laneWidth * .1,
                                            ),
                                          ),
                                        ),
                                      ),
                                      child: ClipRect(
                                        child: Padding(
                                          padding: const EdgeInsets.only(
                                            left: 9,
                                            right: 5,
                                          ),
                                          child: Row(
                                            children: [
                                              if (handles) handle(true),
                                              Expanded(
                                                child: ExcludeSemantics(
                                                  child: Text(
                                                    roomy
                                                        ? '$time   $title · $duration'
                                                        : title,
                                                    maxLines:
                                                        height >= 48 * textScale
                                                        ? 2
                                                        : 1,
                                                    style: const TextStyle(
                                                      fontSize: 13,
                                                      fontWeight:
                                                          FontWeight.w600,
                                                      height: 1.2,
                                                    ),
                                                    overflow:
                                                        TextOverflow.ellipsis,
                                                  ),
                                                ),
                                              ),
                                              if (canPin &&
                                                  roomy &&
                                                  height >= 40)
                                                IconButton(
                                                  tooltip: pin
                                                      ? 'Make flexible'
                                                      : 'Pin this block',
                                                  icon: Icon(
                                                    pin
                                                        ? Icons.push_pin
                                                        : Icons
                                                              .push_pin_outlined,
                                                    size: 17,
                                                  ),
                                                  onPressed: togglePin,
                                                ),
                                              if (handles) handle(false),
                                              if (timerAvailable &&
                                                  roomy &&
                                                  height >= 40)
                                                IconButton(
                                                  tooltip: 'Set up timer',
                                                  padding: EdgeInsets.zero,
                                                  onPressed: () =>
                                                      startBlock(r),
                                                  icon: const Icon(
                                                    Icons.play_arrow_rounded,
                                                    size: 21,
                                                  ),
                                                ),
                                            ],
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          );
                          return Positioned(
                            key: ValueKey((r['id'], r['start'], planned)),
                            left: laneLeft + inset,
                            width: math.max(0.0, laneWidth - 2 * inset),
                            top: hitTop,
                            height: hitEnd - hitTop,
                            child: move
                                ? CallbackShortcuts(
                                    bindings: {
                                      for (final (key, delta) in [
                                        (LogicalKeyboardKey.arrowUp, -5),
                                        (LogicalKeyboardKey.arrowDown, 5),
                                      ])
                                        SingleActivator(key, alt: true): () =>
                                            stageBlock(
                                              d,
                                              r,
                                              a + delta * 60000,
                                              (b - a) ~/ 60000,
                                            ),
                                      for (final (key, delta) in [
                                        (LogicalKeyboardKey.arrowUp, -5),
                                        (LogicalKeyboardKey.arrowDown, 5),
                                      ])
                                        SingleActivator(
                                          key,
                                          alt: true,
                                          shift: true,
                                        ): () => stageBlock(
                                          d,
                                          r,
                                          a,
                                          math.max(5, (b - a) ~/ 60000 + delta),
                                        ),
                                    },
                                    child: drag({
                                      ...r,
                                      'dragInset': top(a) - hitTop,
                                    }, pane),
                                  )
                                : pane,
                          );
                        },
                      ),
                    if (today)
                      Positioned(
                        top: top(now),
                        left: gutter,
                        right: 0,
                        child: IgnorePointer(
                          child: Container(height: 2, color: coral),
                        ),
                      ),
                    if (dragMinute != null)
                      Positioned(
                        top: math.max(
                          0.0,
                          top(start + dragMinute! * 60000) - 38,
                        ),
                        right: 12,
                        child: Chip(label: Text(previewClock(dragMinute!))),
                      ),
                  ],
                ),
              );
            },
          ),
        ),
      ),
    );
    return [
      if (delayed.isNotEmpty && alertKey != dismissedDelay)
        this.tile(
          ListTile(
            title: Text('${delayed.length} time conflicts or delayed blocks'),
            subtitle: Text(
              delayed.first['end'] <= now
                  ? 'About ${math.max(1, (now - (delayed.first['end'] as int)) ~/ 60000)} min past the planned end. Review before moving work.'
                  : 'An appointment overlaps a flexible block. Review before moving work.',
            ),
            trailing: IconButton(
              tooltip: 'Dismiss',
              icon: const Icon(Icons.close),
              onPressed: () {
                dismissedDelay = alertKey;
                rememberGrid();
                draw();
              },
            ),
            onTap: () => run(() => suggestDay(d)),
          ),
        ),
      if (displaced.isNotEmpty && today)
        this.tile(
          Column(
            children: [
              for (final v in displaced)
                ListTile(
                  title: Text(v['title'] ?? scheduleTitle(v)),
                  subtitle: Text(noFit[v['id']] ?? 'Did not fit'),
                  onTap: () => blockTime(d, v),
                ),
            ],
          ),
        ),
      this.tile(
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            FilledButton.icon(
              style: FilledButton.styleFrom(minimumSize: const Size(0, 40)),
              onPressed: planPreview.isEmpty && !acceptingPlan
                  ? () => run(() => suggestDay(d))
                  : null,
              icon: const Icon(Icons.auto_awesome_outlined),
              label: Text(
                today && blocks.any((v) => v['start'] < now)
                    ? 'Replan remaining day'
                    : 'Plan my day',
              ),
            ),
            FilterChip(
              label: const Text('Include Academy'),
              selected: includeAcademy,
              onSelected: (v) {
                includeAcademy = v;
                if (!v) {
                  workLinks.removeWhere((r) => r['study'] == true);
                }
                draw();
                unawaited(loadWorkLinks());
              },
            ),
            FilterChip(
              label: Text(windowsClient ? 'Compare actual time' : 'Actual'),
              selected: showRecorded,
              onSelected: (v) {
                showRecorded = v;
                draw();
              },
            ),
            ActionChip(
              label: Text(
                '${workFrom.toString().padLeft(2, '0')}:00–${workTo.toString().padLeft(2, '0')}:00',
              ),
              onPressed: () async {
                final interval = await _limitRangePicker(context);
                if (interval == null || !active) {
                  return;
                }
                final a = interval['from'] ~/ 60, b = interval['to'] ~/ 60;
                if (a < b) {
                  workFrom = a;
                  workTo = b;
                  draw();
                }
              },
            ),
            if (planUndo.isNotEmpty)
              ActionChip(
                label: const Text('Undo plan'),
                onPressed: () => run(undoPlan),
              ),
          ],
        ),
      ),
      if (planPreview.isNotEmpty)
        this.tile(
          Column(
            children: [
              Text(
                'Draft · $planDay · ${planPreview.length} changes',
                style: heading,
              ),
              const Text(
                'Fixed and pinned entries stay in place. Suggestions include five minutes to switch tasks.',
              ),
              for (final r in planPreview)
                ListTile(
                  title: Text(scheduleTitle(r)),
                  subtitle: Text(
                    '${_dyClock(r['start'])}–${_dyClock(r['end'])} · ${r['reason'] ?? ''}',
                  ),
                  onTap: draftHere ? () => blockTime(d, r) : null,
                  trailing: IconButton(
                    icon: const Icon(Icons.close),
                    onPressed: () {
                      if (acceptingPlan || planSubmission != null) {
                        return;
                      }
                      planPreview.remove(r);
                      unawaited(keepPlan().catchError((_) {}));
                      if (planPreview.isEmpty) {
                        planDay = null;
                      }
                      draw();
                    },
                  ),
                ),
              Wrap(
                children: [
                  FilledButton(
                    onPressed: draftHere && !acceptingPlan
                        ? () => run(() => acceptPlan(d))
                        : null,
                    child: Text(
                      planSubmission == null
                          ? 'Accept changes'
                          : 'Retry submission',
                    ),
                  ),
                  if (planSubmission == null)
                    TextButton(
                      onPressed: draftHere && !acceptingPlan
                          ? () => run(() => reviewPlan(d))
                          : null,
                      child: const Text('Review changes'),
                    ),
                  TextButton(
                    onPressed: () {
                      if (acceptingPlan) {
                        return;
                      }
                      displaced = [];
                      planDay = null;
                      planPreview = [];
                      planSubmission = null;
                      noFit.clear();
                      unawaited(keepPlan().catchError((_) {}));
                      draw();
                    },
                    child: const Text('Discard'),
                  ),
                ],
              ),
            ],
          ),
        ),
      Padding(
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: LayoutBuilder(
          builder: (context, box) {
            final narrow = box.maxWidth < 790;
            final shown = narrow ? tasksDrawer : !tasksCollapsed;
            void toggleTray() {
              if (narrow) {
                tasksDrawer = !tasksDrawer;
              } else {
                tasksCollapsed = !tasksCollapsed;
              }
              draw();
            }

            final maxWidth = math.max(
              290.0,
              math.min(530.0, box.maxWidth - 466),
            );
            final trayWidth = taskPaneWidth.clamp(290.0, maxWidth);
            void resize(double width) {
              taskPaneWidth = width.clamp(290.0, maxWidth);
              draw();
            }

            final panel = Card(
              margin: EdgeInsets.zero,
              clipBehavior: Clip.antiAlias,
              elevation: narrow ? 8 : 0,
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
                child: Column(
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            'Unscheduled · ${tasks.length}',
                            style: heading,
                          ),
                        ),
                        IconButton(
                          tooltip: 'Refresh tasks',
                          onPressed: loadWorkLinks,
                          icon: const Icon(Icons.refresh_rounded, size: 20),
                        ),
                        IconButton(
                          tooltip: 'Hide tasks',
                          onPressed: toggleTray,
                          icon: Icon(
                            narrow ? Icons.close : Icons.first_page_rounded,
                          ),
                        ),
                      ],
                    ),
                    Expanded(
                      child: SingleChildScrollView(primary: false, child: tray),
                    ),
                  ],
                ),
              ),
            );
            final calendar = Card(
              margin: EdgeInsets.zero,
              clipBehavior: Clip.antiAlias,
              elevation: 0,
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 8, 12, 10),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    LayoutBuilder(
                      builder: (context, space) {
                        final split = showRecorded && space.maxWidth >= 610;
                        return Row(
                          children: [
                            if (narrow || !shown)
                              IconButton(
                                tooltip: 'Show tasks · ${tasks.length}',
                                onPressed: toggleTray,
                                icon: const Icon(Icons.view_sidebar_outlined),
                              )
                            else
                              gapX(8),
                            Expanded(
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  vertical: 9,
                                ),
                                child: Text(
                                  split || !showRecorded ? 'Planned' : 'Actual',
                                  style: heading,
                                ),
                              ),
                            ),
                            if (split)
                              Expanded(child: Text('Actual', style: heading)),
                            if (today)
                              TextButton(
                                onPressed: () {
                                  if (!planScroll.hasClients) return;
                                  final target = (top(now) - 100).clamp(
                                    0.0,
                                    planScroll.position.maxScrollExtent,
                                  );
                                  if (MediaQuery.disableAnimationsOf(context)) {
                                    planScroll.jumpTo(target);
                                  } else {
                                    planScroll.animateTo(
                                      target,
                                      duration: const Duration(
                                        milliseconds: 240,
                                      ),
                                      curve: Curves.easeOutCubic,
                                    );
                                  }
                                },
                                child: const Text('Now'),
                              ),
                          ],
                        );
                      },
                    ),
                    grid,
                  ],
                ),
              ),
            );
            final divider = SizedBox(
              width: 22,
              child: PaneDivider(
                key: const ValueKey('daily-resize-pane'),
                label: 'Resize tasks',
                value: trayWidth,
                minimum: 290,
                maximum: maxWidth,
                changed: resize,
                finished: rememberGrid,
                reset: () {
                  resize(348);
                  rememberGrid();
                },
              ),
            );
            return Stack(
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (!narrow && shown) ...[
                      SizedBox(
                        width: trayWidth,
                        height: viewportHeight + 62,
                        child: panel,
                      ),
                      SizedBox(height: viewportHeight + 62, child: divider),
                    ],
                    Expanded(key: const ValueKey('plan-grid'), child: calendar),
                  ],
                ),
                if (narrow && shown) ...[
                  Positioned.fill(
                    child: ModalBarrier(
                      color: Colors.black45,
                      dismissible: true,
                      onDismiss: toggleTray,
                    ),
                  ),
                  PositionedDirectional(
                    start: 0,
                    top: 0,
                    bottom: 0,
                    width: math.min(375, math.max(0, box.maxWidth - 18)),
                    child: CallbackShortcuts(
                      bindings: {
                        const SingleActivator(LogicalKeyboardKey.escape):
                            toggleTray,
                      },
                      child: PopScope(
                        canPop: false,
                        onPopInvokedWithResult: (popped, result) {
                          if (!popped && active && tasksDrawer) toggleTray();
                        },
                        child: Focus(autofocus: true, child: panel),
                      ),
                    ),
                  ),
                ],
              ],
            );
          },
        ),
      ),
      this.tile(
        ExpansionTile(
          title: Text(
            'Planned vs actual · ${actual.isEmpty ? "No tracking" : _dyDuration(actual.fold<int>(0, (n, r) => n + ((r['end'] as int) - (r['start'] as int))) / 60000)}',
          ),
          children: [
            for (final name in {
              for (final b in blocks)
                if (b['data']['category'] != '') b['data']['category'],
              for (final a in actual) a['activity'],
            }.whereType<String>())
              Builder(
                builder: (context) {
                  final intended =
                      blocks
                          .where((b) => b['data']['category'] == name)
                          .fold<int>(
                            0,
                            (n, b) =>
                                n +
                                (math.min(end, b['end'] as int) -
                                    math.max(start, b['start'] as int)),
                          ) ~/
                      60000;
                  final spent =
                      actual
                          .where((a) => a['activity'] == name)
                          .fold<int>(
                            0,
                            (n, a) =>
                                n + (a['end'] as int) - (a['start'] as int),
                          ) ~/
                      60000;
                  return ListTile(
                    title: Text(name),
                    subtitle: Text(
                      '$intended min planned · ${spent == 0 ? 'no tracking' : '$spent min recorded · ${spent - intended} min difference'}',
                    ),
                  );
                },
              ),
            for (final r in blocks)
              ListTile(
                title: Text(scheduleTitle(r)),
                subtitle: Text(
                  '${_dyDuration((r["end"] - r["start"]) / 60000)} planned · ${_actualDuration(actual, r['id'])}',
                ),
                onTap: r['owned'] == true
                    ? () => editor(r['kind'], row: r)
                    : null,
              ),
            for (final r in actual)
              ExpansionTile(
                leading: Icon(switch (r['activity']) {
                  'Exercise' => Icons.fitness_center,
                  'Sleep' => Icons.bedtime_outlined,
                  'Learning' => Icons.school_outlined,
                  'Screen time' => Icons.devices,
                  'Work' => Icons.work_outline,
                  'Travel' => Icons.directions_transit,
                  'Eating' => Icons.restaurant,
                  'Break' => Icons.free_breakfast,
                  _ => Icons.timelapse,
                }),
                title: Text(r['activity'] ?? 'Activity'),
                subtitle: Text(
                  '${_dyClock(r['start'])}–${_dyClock(r['end'])} · ${_dyDuration((r['end'] - r['start']) / 60000)}',
                ),
                children: [
                  ListTile(
                    title: Text(
                      r['source'] == ''
                          ? 'Recorded activity'
                          : r['source'] ?? 'Recorded activity',
                    ),
                    subtitle: Text(
                      r['block'] != null && r['block'] != ''
                          ? 'Linked to a planned block'
                          : 'No linked block',
                    ),
                    trailing: IconButton(
                      tooltip: 'Correct interval',
                      icon: const Icon(Icons.edit_outlined),
                      onPressed: () => run(() => correctTime(r)),
                    ),
                  ),
                ],
              ),
            if (actual.isEmpty) const Text('Unknown gaps stay unclassified.'),
            TextButton.icon(
              onPressed: () => run(() => playbackForDay(d)),
              icon: const Icon(Icons.headphones),
              label: const Text('Show concurrent listening'),
            ),
          ],
        ),
      ),
    ];
  }

  String _actualDuration(List<Json> rows, String id) {
    final linked = rows.where((r) => r['block'] == id);
    if (linked.isEmpty) {
      return 'No linked tracking';
    }
    int duration(bool rest) =>
        linked
            .where((r) => (r['break'] == true) == rest)
            .fold<int>(
              0,
              (n, r) => n + (r['end'] as int) - (r['start'] as int),
            ) ~/
        60000;
    final length =
        (number(linked.last['end']) - number(linked.first['start'])) ~/ 60000;
    final gaps = math.max(0, length - duration(false) - duration(true));
    return '${duration(false)} active · ${duration(true)} break · $gaps unlinked min';
  }

  Future<void> correctTime(Json row) async {
    if (row['session'] == null) {
      await editor(
        'timeline',
        preset: {
          'title': row['activity'],
          'start': row['start'],
          'end': row['end'],
        },
      );
      return;
    }
    final v = clockSegments.firstWhere((s) => s['id'] == row['id']);
    if (v['end'] == 0) {
      message('Finish this session to edit its time.');
      return;
    }
    var start = v['start'] as int,
        end = v['end'] as int,
        activity = v['activity'] as String,
        split = false,
        merge = false;
    final next = clockSegments
        .where(
          (r) =>
              r['start'] == v['end'] &&
              r['end'] > r['start'] &&
              [
                'session',
                'mode',
                'link',
                'block',
                'round',
                'break',
              ].every((k) => v[k] == r[k]),
        )
        .firstOrNull;
    final save = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) => AlertDialog(
          title: const Text('Correct time'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextField(
                  controller: null,
                  decoration: InputDecoration(labelText: activity),
                  onChanged: (s) => activity = s.trim(),
                ),
                for (final first in [true, false])
                  ListTile(
                    title: Text(
                      '${first ? 'Start' : 'End'} · ${_dyClock(first ? start : end)}',
                    ),
                    onTap: () async {
                      final d = _dyDate(first ? start : end);
                      final t = await showTimePicker(
                        context: ctx,
                        initialTime: TimeOfDay.fromDateTime(d),
                      );
                      if (t == null || !ctx.mounted) {
                        return;
                      }
                      final value = DateTime(
                        d.year,
                        d.month,
                        d.day,
                        t.hour,
                        t.minute,
                      ).millisecondsSinceEpoch;
                      update(() {
                        if (first) {
                          start = value;
                        } else {
                          end = value;
                        }
                      });
                    },
                  ),
                CheckboxListTile(
                  title: const Text('Split in half · rename first part'),
                  value: split,
                  onChanged: merge
                      ? null
                      : (v) => update(() => split = v == true),
                ),
                if (next != null)
                  CheckboxListTile(
                    title: Text(
                      'Merge through ${_dyClock(next['end'])} · ${next['activity']}',
                    ),
                    value: merge,
                    onChanged: split
                        ? null
                        : (v) => update(() => merge = v == true),
                  ),
              ],
            ),
          ),
          actions: [
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (save != true || !active) {
      return;
    }
    final response = await api.post('v1/mind/timer', {
      'command': 'edit-segment',
      'version': data['focus']['version'],
      'segment': v['id'],
      'start': start,
      'end': end,
      'activity': activity,
      if (split) 'split': (start + end) ~/ 2,
      if (merge) 'merge': next?['id'],
    });
    await load();
    if (response['stale'] == true) {
      message('The timer changed. Review the latest time and try again.');
    }
  }

  Widget browserWeek(DateTime week) {
    final categories = <String, double>{},
        labels = <String, double>{},
        hours = <String, double>{};
    final days = <String>{};
    var switches = 0;
    double sustained = 0;
    for (final x in items) {
      if (x['owned'] != true) {
        continue;
      }
      final row = x['data'];
      final mix = row?['browser'];
      if (mix == null ||
          number(row['start']) < week.millisecondsSinceEpoch ||
          number(row['start']) > now) {
        continue;
      }
      days.add(_healthDate(_dyDate(row['start'])));
      switches += number(mix['switches']).toInt();
      sustained += number(mix['sustained']);
      void add(String key, Map<String, double> out) {
        for (final e in (mix[key] as Map? ?? {}).entries) {
          out[e.key] = (out[e.key] ?? 0) + number(e.value).toDouble();
        }
      }

      add('categories', categories);
      add('labels', labels);
      add('hours', hours);
    }
    if (days.isEmpty) {
      return const SizedBox.shrink();
    }
    final peaks = hours.entries.where((e) => e.value > 0).toList()
      ..sort((a, b) => b.value.compareTo(a.value));
    final total = categories.values.fold<double>(0, (x, y) => x + y);
    return ExpansionTile(
      leading: const Icon(Icons.language),
      title: Text('Browser · ${total.round()} min over ${days.length} days'),
      subtitle: Text(
        '$switches site changes · ${sustained.round()} min in stretches of 10 min or more',
      ),
      children: [
        for (final e in [...categories.entries, ...labels.entries])
          ListTile(
            title: Text(e.key),
            trailing: Text('${e.value.round()} min'),
            subtitle: LinearProgressIndicator(
              value: (e.value / math.max(1, total)).clamp(0.0, 1.0),
            ),
          ),
        if (peaks.isNotEmpty)
          Text(
            'Most distracting time · ${peaks.first.key.padLeft(2, "0")}:00 local time · ${peaks.first.value.round()} min marked distracting',
          ),
        const Text(
          'A switch means moving directly between sites without an idle gap. Longer stretches stay on the same site. Change site labels in the browser extension. Categories and focus labels describe the same minutes. Browser activity may overlap other device time.',
        ),
      ],
    );
  }

  Future<void> playbackForDay(DateTime date) async {
    final summary = await room.call('media-summary', {
      'day': _healthDate(date),
      'zone': zone,
    });
    if (!mounted || !active || api.obscured.value) {
      return;
    }
    if (summary['enabled'] != true) {
      message('No accessible playback history.');
      return;
    }
    final expiry = DateTime.tryParse(summary['expires'] ?? '');
    if (expiry == null || !expiry.isAfter(DateTime.now())) {
      return;
    }
    final plays = rows(summary['intervals']).toList();
    final events = <Json>[
      ...recorded(
        _dyDay(date, 0).millisecondsSinceEpoch,
        _dyDay(date, 1).millisecondsSinceEpoch,
      ),
      for (final item in plays) {...item, 'playback': true},
    ]..sort((a, b) => number(a['start']).compareTo(number(b['start'])));

    Timer? expire;
    try {
      await showModalBottomSheet<void>(
        context: context,
        showDragHandle: true,
        builder: (ctx) {
          expire ??= Timer(expiry.difference(DateTime.now()), () {
            if (ctx.mounted && ModalRoute.of(ctx)?.isCurrent == true) {
              Navigator.pop(ctx);
            }
          });
          return SafeArea(
            child: ListView.builder(
              itemCount: events.length + 1,
              itemBuilder: (_, i) {
                if (i == 0) {
                  return ListTile(
                    title: Text(
                      plays.isEmpty
                          ? 'No playback records'
                          : '${number(summary['minutes']).round()} min of playback',
                    ),
                    subtitle: const Text(
                      'Playback overlaps other activities. It is shown separately and never added to elapsed time.',
                    ),
                  );
                }
                final row = events[i - 1], podcast = row['kind'] == 'episode';
                if (row['playback'] != true) {
                  return ListTile(
                    leading: const Icon(Icons.timelapse),
                    title: Text(row['activity'] ?? 'Activity'),
                    subtitle: Text(
                      '${_dyClock(row['start'])}–${_dyClock(row['end'])} · ${row['source'] ?? 'Observed'}',
                    ),
                  );
                }
                return ListTile(
                  leading: Icon(
                    row['kind'] == 'video'
                        ? Icons.movie_outlined
                        : podcast
                        ? Icons.podcasts
                        : Icons.music_note,
                  ),
                  title: Text(
                    row['kind'] == 'video'
                        ? 'Cinema'
                        : podcast
                        ? 'Podcast'
                        : 'Music',
                  ),
                  subtitle: Text(
                    '${_dyClock(row['start'])}–${_dyClock(row['end'])} · ${_dyDuration((row['end'] - row['start']) / 60000)}',
                  ),
                );
              },
            ),
          );
        },
      );
    } finally {
      expire?.cancel();
    }
  }

  Widget timeReview() {
    final today = DateTime.now();
    final week = _dyDay(today, 1 - today.weekday);
    final buckets = <String, int>{};
    final hours = List.generate(7, (_) => List<int>.filled(24, 0));
    var longest = 0;
    final current = recorded(week.millisecondsSinceEpoch, now);
    final prior = recorded(
      _dyDay(week, -7).millisecondsSinceEpoch,
      DateTime(
        today.year,
        today.month,
        today.day - 7,
        today.hour,
        today.minute,
      ).millisecondsSinceEpoch,
    );
    final priorBuckets = <String, int>{};
    for (final x in prior) {
      final a = x['activity'] as String;
      priorBuckets[a] =
          (priorBuckets[a] ?? 0) + (x['end'] as int) - (x['start'] as int);
    }
    final lengths = <int>[], interruptions = <int, int>{};
    for (int i = 0; i < current.length; i++) {
      final v = current[i];
      final elapsed = (v['end'] as int) - (v['start'] as int);
      if (elapsed >= 60000) {
        lengths.add(elapsed);
      }
      if (i > 0 &&
          i + 1 < current.length &&
          elapsed <= 120000 &&
          v['break'] != true &&
          current[i - 1]['end'] == v['start'] &&
          current[i + 1]['start'] == v['end'] &&
          current[i - 1]['activity'] == current[i + 1]['activity'] &&
          current[i - 1]['activity'] != v['activity']) {
        final h = _dyDate(v['start']).hour;
        interruptions[h] = (interruptions[h] ?? 0) + 1;
      }
    }
    lengths.sort();
    final rush = interruptions.entries.toList()
      ..sort((a, b) => b.value.compareTo(a.value));
    for (final v in current) {
      final duration = (v['end'] as int) - (v['start'] as int);
      buckets[v['activity']] = (buckets[v['activity']] ?? 0) + duration;
      if (v['mode'] == 'Focus' && v['break'] != true) {
        longest = math.max(longest, duration);
      }
      for (int i = v['start']; i < v['end'];) {
        final d = _dyDate(i);
        final stop = math.min(
          v['end'] as int,
          i + 3600000 - d.minute * 60000 - d.second * 1000 - d.millisecond,
        );
        hours[d.weekday - 1][d.hour] += stop - i;
        i = stop;
      }
    }
    final tracked = buckets.values.fold<int>(0, (a, b) => a + b) ~/ 60000;
    final unknown = math.max(0, today.difference(week).inMinutes - tracked);
    final swaps = interruptions.values.fold<int>(0, (a, b) => a + b);
    final strongest = <int, int>{};
    for (final v in current.where(
      (v) => v['mode'] == 'Focus' && v['break'] != true,
    )) {
      final hour = _dyDate(v['start']).hour;
      strongest[hour] =
          (strongest[hour] ?? 0) + ((v['end'] as int) - (v['start'] as int));
    }
    final best = strongest.entries.toList()
      ..sort((a, b) => b.value.compareTo(a.value));
    final deviceTotals = <String, Map<String, int>>{};
    void evidence(String category, String source, num minutes) {
      if (minutes <= 0) {
        return;
      }
      final group = deviceTotals[category] ??= {};
      group[source] = (group[source] ?? 0) + (minutes * 60000).round();
    }

    for (final day in rows(data['report']?['days'])) {
      if ((day['day'] ?? '').toString().compareTo(_healthDate(week)) < 0 ||
          day['day'].toString().compareTo(_healthDate(today)) > 0) {
        continue;
      }
      final values = day['values'] as Map? ?? {};
      for (final device in const ['PC', 'Phone']) {
        for (final key in const ['Entertainment', 'Social media', 'Social']) {
          evidence(
            key == 'Social' ? 'Social media' : key,
            device,
            number(values['$device · $key']),
          );
        }
      }
      evidence('Social media', 'App usage', number(values['social']));
    }
    for (final item in items) {
      final v = item['data'];
      if (item['owned'] != true ||
          v?['browser'] == null ||
          number(v['start']) < week.millisecondsSinceEpoch ||
          number(v['start']) > now) {
        continue;
      }
      final categories = v['browser']['categories'];
      evidence('Social media', 'Browser', number(categories?['Social']));
      evidence(
        'Entertainment',
        'Browser leisure',
        number(categories?['Leisure']),
      );
    }
    final currentMs = <String, int>{...buckets};
    for (final entry in deviceTotals.entries) {
      currentMs[entry.key] = math.max(
        currentMs[entry.key] ?? 0,
        entry.value.values.reduce((a, b) => math.max(a, b)),
      );
    }
    final changes = [
      for (final entry in buckets.entries)
        if (priorBuckets.containsKey(entry.key))
          (entry.key, (entry.value - priorBuckets[entry.key]!) ~/ 60000),
    ]..sort((a, b) => b.$2.abs().compareTo(a.$2.abs()));
    final goals = [
      for (final key in currentMs.keys)
        if ((int.tryParse(opts['weekly/$key'] ?? '') ?? 0) > 0) key,
    ];
    final summary = [
      'This week so far, $tracked minutes were observed and $unknown minutes have no tracking.',
      if (changes.isNotEmpty && changes.first.$2 != 0)
        '${changes.first.$1} changed by ${changes.first.$2} recorded minutes compared with the same period last week.',
      if (best.isNotEmpty)
        'Focus sessions starting around ${best.first.key}:00 contributed ${best.first.value ~/ 60000} active minutes. Try reserving that hour for the next priority.',
      for (final k in goals.take(2))
        '$k has ${currentMs[k]! ~/ 60000} minutes against a weekly ${opts['budgetType/$k'] == 'maximum' ? 'maximum' : 'target'} of ${opts['weekly/$k']} minutes.',
      if (longest > 0)
        'The longest confirmed focus interval was ${longest ~/ 60000} minutes.',
      if (lengths.isNotEmpty)
        'A typical recorded block was ${lengths[lengths.length ~/ 2] ~/ 60000} minutes.',
      if (swaps > 0)
        'There were $swaps short activity switches. ${rush.first.value} were around ${rush.first.key}:00. Try a quiet interval then.',
      if (longest == 0 && current.isNotEmpty)
        'Start a focus timer to separate deliberate focus from ordinary usage.',
    ].join(' ');
    String progress(String category) {
      final current = currentMs[category];
      final before = deviceTotals.containsKey(category)
          ? null
          : priorBuckets[category];
      final target = int.tryParse(opts['weekly/$category'] ?? '');
      final cap = opts['budgetType/$category'] == 'maximum';
      if (current == null) {
        return 'No tracking';
      }
      final min = current ~/ 60000;
      return [
        '$min min',
        if (deviceTotals.containsKey(category)) ...[
          'Estimated from the largest separate total to avoid adding overlapping sources',
          if (buckets[category] != null)
            'Timeline ${buckets[category]! ~/ 60000} min',
          for (final x in deviceTotals[category]!.entries)
            '${x.key} ${x.value ~/ 60000} min',
        ],
        if (before != null)
          '${min - before ~/ 60000} min vs last week at this time',
        if (target != null)
          cap
              ? (min > target
                    ? '${min - target} min over maximum'
                    : '${target - min} min left')
              : (min >= target
                    ? 'Target met'
                    : '${target - min} min to target'),
      ].join(' · ');
    }

    return this.tile(
      ExpansionTile(
        title: const Text('This week · observed time'),
        subtitle: Text(
          buckets.isEmpty
              ? 'No tracking available'
              : '${_dyDuration(buckets.values.fold<int>(0, (a, b) => a + b) / 60000)} recorded · partial week',
        ),
        children: [
          browserWeek(week),
          if (tracked > 0) ...[
            Text(summary),
            const Text(
              'Short switches return to the same activity within two minutes. People may be interrupted without switching apps.',
            ),
            Listen(
              api: api,
              app: 'daily',
              title: 'Weekly time review',
              text: summary,
              source: '',
              restricted: true,
            ),
          ],
          const Text('Midnight to midnight · darker cells have less evidence'),
          for (final (i, line) in hours.indexed)
            Row(
              children: [
                SizedBox(
                  width: 38,
                  child: Text(
                    ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][i],
                  ),
                ),
                for (final (hour, ms) in line.indexed)
                  Expanded(
                    child: Tooltip(
                      message: '$hour:00 · ${ms ~/ 60000} min',
                      child: AnimatedContainer(
                        duration: _prefMotion(280),
                        margin: const EdgeInsets.all(1),
                        height: 16,
                        color: mint.withValues(
                          alpha: .07 + .9 * (ms / 3600000).clamp(0, 1),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          Text(
            longest > 0
                ? 'Longest confirmed focus · ${longest ~/ 60000} min'
                : 'No confirmed focus intervals',
          ),
          for (final category in {
            ...buckets.keys,
            ...priorBuckets.keys,
            for (final k in opts.keys)
              if (k.startsWith('weekly/')) k.substring(7),
            'Work',
            'Learning',
            'Exercise',
            'Social media',
            'Entertainment',
          })
            ListTile(
              title: Text(category),
              subtitle: Text(progress(category)),
              trailing: const Icon(Icons.track_changes),
              onTap: () async {
                String value = opts['weekly/$category'] ?? '';
                bool cap = opts['budgetType/$category'] == 'maximum';
                final ok = await showDialog<bool>(
                  context: context,
                  builder: (ctx) => StatefulBuilder(
                    builder: (ctx, update) => AlertDialog(
                      title: Text('$category · weekly budget'),
                      content: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          SwitchListTile(
                            title: Text(
                              cap ? 'Weekly maximum' : 'Weekly target',
                            ),
                            value: cap,
                            onChanged: (v) => update(() => cap = v),
                          ),
                          TextFormField(
                            initialValue: value,
                            keyboardType: TextInputType.number,
                            decoration: const InputDecoration(
                              labelText: 'Minutes · clear to remove',
                            ),
                            onChanged: (v) => value = v.trim(),
                          ),
                        ],
                      ),
                      actions: [
                        FilledButton(
                          onPressed: () => Navigator.pop(ctx, true),
                          child: const Text('Save'),
                        ),
                      ],
                    ),
                  ),
                );
                if (!active || ok != true) {
                  return;
                }
                final options = Json.of(opts);
                if (value == '') {
                  options.remove('weekly/$category');
                  options.remove('budgetType/$category');
                } else {
                  final n = int.tryParse(value);
                  if (n == null || n < 1 || n > 10080) {
                    message('Choose 1 to 10,080 minutes.');
                    return;
                  }
                  options['weekly/$category'] = value;
                  options['budgetType/$category'] = cap ? 'maximum' : 'target';
                }
                await run(() => saveSettings({...config, 'options': options}));
              },
            ),
        ],
      ),
    );
  }
}
