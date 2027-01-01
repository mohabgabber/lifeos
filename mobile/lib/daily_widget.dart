part of 'main.dart';

const _summaryCards = [
  'Steps',
  'Water',
  'Sleep',
  'Planner',
  'Focus',
  'Usage',
  'Routine',
];
const _widgetActions = [
  'Water',
  'Meal',
  'Focus',
  'Weight',
  'Meditation',
  'Planner',
  'Steps',
  'Sleep',
  'Usage',
  'Routine',
  'Today',
];
String _widgetName(String key) => switch (key) {
  'Planner' => _arabic ? 'الموعد التالي' : 'Next appointment',
  'Usage' => _dy('Screen time'),
  _ => _dy(key),
};

// Build only selected aggregate fields. Never pass the board, labels from
// user records, calendar titles, package names or the sign-in grant to Android.
Json dailyWidgetSummary(
  Json board,
  Json access,
  List<String> selected,
  DateTime now,
) {
  final stamp = now.millisecondsSinceEpoch;
  final startOfTomorrow = _dyDay(now, 1).millisecondsSinceEpoch;
  int expiry(Json g, String key) =>
      DateTime.tryParse(g[key] ?? '')?.millisecondsSinceEpoch ?? 0;
  var until = math.min(
    stamp + 1800000,
    math.min(startOfTomorrow, expiry(access, 'expiresAt')),
  );
  if (board['day'] != _healthDate(now) ||
      access['pinEnabled'] != false ||
      access['locked'] != false ||
      until <= stamp) {
    return {};
  }
  bool permitted(String name) {
    final Json? g = board['grants']?[name];
    if (g == null ||
        g['widgetAllowed'] != true ||
        g['locked'] != false ||
        g['allowed'] != true) {
      return false;
    }
    final end = expiry(g, 'expires');
    if (end <= stamp) {
      return false;
    }
    until = math.min(until, end);
    return true;
  }

  final today = rows(board['report']?['days'])
      .where((x) => x['day'] == board['day'])
      .lastOrNull;
  final Json values = today?['values'] ?? {};
  final items = rows(board['items'])
      .where((x) => x['owned'] == true && x['data']?['shared'] != true)
      .toList();
  final cards = <Json>[];
  for (final key in selected.where(_summaryCards.contains).toSet().take(3)) {
    String? text;
    int? timer;
    switch (key) {
      case 'Sleep':
      case 'Water':
      case 'Steps':
        if (board['body'] == null || !permitted('health')) {
          continue;
        }
        final num? amount = values[key.toLowerCase()];
        if (amount != null) {
          text = switch (key) {
            'Water' => '${amount.round()} mL',
            'Sleep' => '${NumberFormat('0.#').format(amount)} h',
            _ => NumberFormat.decimalPattern().format(amount.round()),
          };
        }
      case 'Focus':
        if (board['focus'] == null || !permitted('mind')) {
          continue;
        }
        final Json clock = board['focus']['timer'] ?? {};
        final end = number(clock['end']).toInt();
        if (clock['phase'] == 'focus' &&
            number(clock['pausedAt']) == 0 &&
            end > stamp) {
          if (clock['mode'] == 'Timer') {
            text = '${(stamp - number(clock['start'])) ~/ 60000} min';
          } else {
            timer = end;
            text = _dyClock(end);
          }
        } else if (number(clock['pausedAt']) > 0) {
          text = _arabic ? 'متوقف' : 'Paused';
        } else if (values['focus'] is num) {
          text = '${number(values["focus"]).round()} min';
        }
      case 'Planner':
        for (final d in [now, _dyDay(now, 1)]) {
          final upcoming = _dyAgenda(items, d)
              .where(
                (x) =>
                    x['kind'] == 'appointment' &&
                    x['data']['done'] != true &&
                    x['start'] >= stamp,
              )
              .firstOrNull;
          if (upcoming != null) {
            text = '${d == now ? "" : "+1 · "}${_dyClock(upcoming["start"])}';
            break;
          }
        }
      case 'Usage':
        if (values['screen'] is num) {
          text = '${number(values["screen"]).round()} min';
        }
      case 'Routine':
        final active = items
            .where(
              (x) => x['kind'] == 'routine-run' && x['data']['run'] != null,
            )
            .firstOrNull;
        if (active != null) {
          final data = active['data'];
          text =
              '${number(data["run"]["index"]).toInt() + 1} / ${(data["steps"] as List?)?.length ?? 0}';
        }
    }
    cards.add({'key': key, 'value': text ?? '—', 'end': ?timer});
  }
  if (cards.isEmpty) {
    return {};
  }
  return {'until': until, 'cards': cards};
}

// A phone reading can replace only a phone-only total. Let the server handle
// manual corrections and overlaps with other providers or time zones.
int? liveStepBaseline(Json board, DateTime now, String zone) {
  final day = _healthDate(now);
  if (board['day'] != day || board['body'] == null) return null;
  final start = DateTime(now.year, now.month, now.day);
  final end = DateTime(now.year, now.month, now.day + 1);
  int? baseline;
  for (final row in rows(board['body']['entries'])) {
    final Json entry = row['entry'];
    if (entry['type'] != 'steps') continue;
    final at = DateTime.tryParse(entry['at'] ?? '');
    final until = DateTime.tryParse(entry['end'] ?? '');
    if (at == null) return null;
    if (!at.isBefore(end) ||
        (at.isBefore(start) && (until == null || !until.isAfter(start)))) {
      continue;
    }
    if (baseline != null ||
        entry['source'] != 'Phone sensor' ||
        entry['mode'] != 'sensor' ||
        entry['external'] != 'steps/$day/$zone' ||
        !at.isAtSameMomentAs(start) ||
        until == null ||
        !until.isAtSameMomentAs(end) ||
        entry['value'] is! num) {
      return null;
    }
    baseline = (entry['value'] as num).toInt();
  }
  final summary = rows(board['report']?['days'])
      .where((item) => item['day'] == day)
      .lastOrNull;
  final displayed = summary?['values']?['steps'];
  if (displayed != baseline) return null;
  return baseline ?? 0;
}

extension _DailyWidgetControls on _DailyState {
  String get _widgetKey => 'daily.widget/$owner/${room.grant["device"]}';
  Future<Json> _widgetOptions() async {
    final raw = await LedgerApi.storage.read(key: _widgetKey);
    if (raw == null) {
      return {};
    }
    return jsonDecode(raw) as Json;
  }

  Future<void> updateHomeWidget({Json? options, bool report = false}) async {
    _companion.daily(api, data, room.grant);
    final serial = ++widgetRevision;
    try {
      final settings = options ?? await _widgetOptions();
      if (!active || serial != widgetRevision) {
        return;
      }
      final selected = (settings['cards'] as List? ?? [])
          .whereType<String>()
          .toList();
      final member = room.grant['member'];
      String? counter;
      if (selected.contains('Steps') && member is String && member.isNotEmpty) {
        final key = _activityKey(api, member);
        if (await LedgerApi.storage.read(key: 'steps/$key') == 'phone') {
          counter = key;
        }
        if (!active ||
            serial != widgetRevision ||
            member != room.grant['member']) {
          return;
        }
      }
      final time = DateTime.now();
      final snapshot = dailyWidgetSummary(data, room.grant, selected, time);
      final baseline =
          counter != null &&
              rows(snapshot['cards']).any((cell) => cell['key'] == 'Steps')
          ? liveStepBaseline(data, time, zone)
          : null;
      final exposed = rows(snapshot['cards'])
          .map((cell) => cell['key'] as String)
          .toList();
      final automatic =
          settings['background'] == true &&
          api.deviceTimeout < 0 &&
          exposed.isNotEmpty;
      final shortcuts = <String, dynamic>{
        'arabic': _arabic,
        'left': settings['left'] ?? 'Water',
        'right': settings['right'] ?? 'Meal',
      };
      final scope = <String, dynamic>{
        'cards': exposed,
        'zone': zone,
        if (counter != null && exposed.contains('Steps')) 'ownerKey': counter,
        ...shortcuts,
      };
      final binding = automatic
          ? sha256
                .convert(utf8.encode('$_widgetKey/${jsonEncode(scope)}'))
                .toString()
          : null;
      final status = await native('dashboard', {
        if (baseline != null) ...{
          'counterOwner': counter,
          'counterDay': _healthDate(time),
          'counterBase': baseline,
        },
        'binding': ?binding,
        ...shortcuts,
        ...snapshot,
      });
      if (!active ||
          serial != widgetRevision ||
          member != room.grant['member']) {
        return;
      }
      if (binding != null && status['configured'] != true) {
        final grant = await room.call('widget', {
          'cards': exposed,
          'zone': zone,
        });
        if (!active ||
            serial != widgetRevision ||
            api.deviceTimeout >= 0 ||
            member != room.grant['member']) {
          return;
        }
        await native('widgetEnroll', {
          ...scope,
          'binding': binding,
          'origin': api.origin,
          'ticket': grant['ticket'],
        });
      }
    } catch (_) {
      if (report) {
        rethrow;
      }
    }
  }

  Future<void> configureHomeWidget() async {
    final config = await _widgetOptions();
    if (!active || !mounted) {
      return;
    }
    final choice = <String, dynamic>{
      'left': 'Water',
      'right': 'Meal',
      ...config,
    };
    final cards = (choice['cards'] as List? ?? [])
        .whereType<String>()
        .where(_summaryCards.contains)
        .toSet()
        .take(3)
        .toList();
    final enabled = room.grant['pinEnabled'] == false;
    bool allowed(String key) =>
        enabled &&
        switch (key) {
          'Steps' ||
          'Sleep' ||
          'Water' => data['grants']?['health']?['widgetAllowed'] == true,
          'Focus' => data['grants']?['mind']?['widgetAllowed'] == true,
          _ => true,
        };
    await privateSheet(
      context,
      t('Home screen widget', 'أداة الشاشة الرئيسية'),
      (refresh) => [
        Text(
          t(
            'Choose up to three figures for Daily summary. Anyone who sees the home screen can read them. PIN-protected figures stay hidden.',
            'اختر حتى ثلاثة مؤشرات لملخص اليوم. يراها كل من يشاهد الشاشة الرئيسية. تظل البيانات المحمية برمز مخفية.',
          ),
          style: muted,
        ),
        gap(),
        Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Wrap(
              spacing: 8,
              runSpacing: 5,
              children: [
                for (final key in _summaryCards)
                  FilterChip(
                    label: Text(_widgetName(key)),
                    avatar: !allowed(key)
                        ? const Icon(Icons.lock_outline, size: 16)
                        : null,
                    selected: cards.contains(key),
                    onSelected:
                        cards.contains(key) || allowed(key) && cards.length < 3
                        ? (on) {
                            if (on) {
                              cards.add(key);
                            } else {
                              cards.remove(key);
                            }
                            refresh();
                          }
                        : null,
                  ),
              ],
            ),
            if (cards.isNotEmpty)
              TextButton.icon(
                icon: const Icon(Icons.visibility_off_outlined),
                label: Text(t('Hide all figures', 'إخفاء كل المؤشرات')),
                onPressed: () {
                  cards.clear();
                  refresh();
                },
              ),
            if (cards.isNotEmpty && enabled)
              SwitchListTile.adaptive(
                contentPadding: EdgeInsets.zero,
                title: Text(t('Refresh in background', 'تحديث في الخلفية')),
                subtitle: Text(
                  api.deviceTimeout >= 0
                      ? t(
                          'Unavailable while device authentication is required.',
                          'غير متاح أثناء تفعيل مصادقة الجهاز.',
                        )
                      : t(
                          'Refresh about every 20 min when online. Figures expire within 30 min of each check.',
                          'تحديث كل ٢٠ دقيقة تقريبًا عند الاتصال. تختفي المؤشرات خلال ٣٠ دقيقة من كل تحديث.',
                        ),
                ),
                value: api.deviceTimeout < 0 && choice['background'] == true,
                onChanged: api.deviceTimeout >= 0
                    ? null
                    : (v) {
                        choice['background'] = v;
                        refresh();
                      },
              ),
          ],
        ),
        gap(),
        for (final k in ['left', 'right'])
          pick(
            choice,
            k,
            k == 'left'
                ? t('First shortcut', 'الاختصار الأول')
                : t('Second shortcut', 'الاختصار الثاني'),
            {
              for (final key in _widgetActions)
                key: key == 'Focus' ? _dy('Start focus') : _dy(key),
            },
            (_) => refresh(),
          ),
      ],
      () async {
        if (choice['left'] == choice['right']) {
          throw ApiFailure(
            t('Choose different shortcuts.', 'اختر اختصارين مختلفين.'),
          );
        }
        if (!active) {
          return;
        }
        final selected = cards.where(allowed).toList();
        choice['cards'] = selected;
        choice['background'] =
            selected.isNotEmpty &&
            api.deviceTimeout < 0 &&
            choice['background'] == true;
        await LedgerApi.storage.write(
          key: _widgetKey,
          value: jsonEncode(choice),
        );
        if (active) {
          await updateHomeWidget(options: choice, report: true);
          if (active &&
              config['background'] == true &&
              choice['background'] != true) {
            await room.call('widget', {'cards': <String>[]});
          }
        }
      },
    );
  }
}
