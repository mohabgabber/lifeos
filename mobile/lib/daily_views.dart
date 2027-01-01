part of 'main.dart';

Json? dailySuggestedSchedule(Json p, Json? routine, String zone, String title) {
  final kind = p['kind'];
  if (!const ['routine', 'profile', 'shift'].contains(kind)) return null;
  if (kind == 'routine' &&
      (routine == null ||
          routine['owned'] != true ||
          routine['kind'] != 'routine' ||
          routine['id'] != p['routine'] ||
          routine['version'] != p['revision'] ||
          routine['data']['done'] == true)) {
    return null;
  }
  final int start = p['start'];
  final int minutes = p['minutes'];
  return {
    'title': title,
    'zone': zone,
    'start': start,
    'end': start + minutes * 60000,
    'repeat': p['repeat'],
    'options': <String, dynamic>{
      if (kind == 'routine') ...{
        ...?routine?['data']?['options'] as Json?,
        'trigger': 'Scheduled',
        'autoStart': 'no',
      },
      if (kind == 'profile') ...{'focusWhen': 'Scheduled', 'autoFocus': 'no'},
    },
  };
}

const _dailyPlans = [
  'task',
  'event',
  'appointment',
  'shift',
  'block',
  'medication',
  'plan',
  'routine',
];
DateTime _dyDay(DateTime d, int offset) =>
    DateTime(d.year, d.month, d.day + offset);
List<Json> _dyAgenda(List<Json> items, DateTime d) {
  final lo = _dyDay(d, 0).millisecondsSinceEpoch,
      hi = _dyDay(d, 1).millisecondsSinceEpoch;
  final list = <Json>[];
  for (final row in items) {
    if (!_dailyPlans.contains(row['kind'])) continue;
    final Json v = row['data'];
    final at = _dyDate(v['start']);
    final delta = (v['end'] as int) - (v['start'] as int);
    final repeat = v['repeat'] ?? '';
    var a = at;
    if (repeat != '' && repeat != 'none') {
      final weekend = v['options']?['weekend'] == 'fri-sat' ? [5, 6] : [6, 7];
      if (repeat == 'weekdays' && weekend.contains(d.weekday) ||
          repeat == 'weekends' && !weekend.contains(d.weekday) ||
          repeat == 'weekly' && at.weekday != d.weekday ||
          repeat == 'monthly' && at.day != d.day ||
          repeat == 'yearly' && (at.day != d.day || at.month != d.month)) {
        continue;
      }
      a = DateTime(
        d.year,
        d.month,
        d.day,
        at.hour,
        at.minute,
        at.second,
        at.millisecond,
      );
      if (a.isBefore(at)) continue;
    }
    final start = a.millisecondsSinceEpoch;
    if (start < hi && start + math.max(1, delta) > lo) {
      list.add({...row, 'start': start, 'end': start + delta});
    }
  }
  list.sort((a, b) => a['start'].compareTo(b['start']));
  return list;
}

extension _DailyViews on _DailyState {
  Widget tile(Widget child, {String? label}) => Padding(
    padding: switch (tab) {
      'Insights' => const EdgeInsets.symmetric(vertical: 10),
      'Planner' => const EdgeInsets.symmetric(vertical: 8),
      _ => const EdgeInsets.fromLTRB(12, 6, 12, 6),
    },
    child: Card(
      margin: EdgeInsets.zero,
      elevation: 0,
      clipBehavior: Clip.antiAlias,
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (label != null)
              Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: Text(
                  label,
                  style: const TextStyle(
                    fontSize: 18,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
            child,
          ],
        ),
      ),
    ),
  );
  Widget chip(IconData icon, String title, VoidCallback action) => ActionChip(
    avatar: Icon(icon, size: 17),
    label: Text(_dy(title)),
    onPressed: action,
  );
  Widget event(Json row, List<Json> all) {
    final Json v = row['data'];
    final own = row['owned'] == true;
    final clash = all.any(
      (x) =>
          x['id'] != row['id'] &&
          x['start'] < row['end'] &&
          x['end'] > row['start'],
    );
    final color = int.tryParse(
      (v['color'] ?? '').toString().replaceFirst('#', ''),
      radix: 16,
    );
    return ListTile(
      contentPadding: EdgeInsets.zero,
      leading: Icon(
        Icons.circle,
        size: 12,
        color: color == null ? mint : Color(0xff000000 | color),
      ),
      title: Text(v['title'], maxLines: 2, overflow: TextOverflow.ellipsis),
      subtitle: Text(
        [
          _dyClock(row['start']),
          if (v['shared'] == true) t('Household', 'الأسرة'),
          if (clash) t('Overlap', 'تداخل'),
          if (v['priority'] != '') v['priority'],
        ].join(' · '),
      ),
      onTap: own ? () => editor(row['kind'], row: row) : null,
      trailing: own
          ? IconButton(
              onPressed: () => run(
                () => write([
                  change({...v, 'done': v['done'] != true}, row),
                ]),
              ),
              icon: Icon(
                v['done'] == true
                    ? Icons.check_circle
                    : Icons.radio_button_unchecked,
              ),
            )
          : null,
    );
  }

  List<Widget> today(BuildContext ctx) {
    final d = DateTime.now(), h = d.hour;
    final greeting = h < 5 || h >= 22
        ? t('Time to unwind', 'ليلة هادئة')
        : h < 12
        ? t('Good morning', 'صباح الخير')
        : h < 17
        ? t('Good afternoon', 'طاب يومك')
        : t('Good evening', 'مساء الخير');
    final cards = _dyLayout(opts['layout'], const [
      'Up next',
      'Work & focus',
      'Screen time',
      'Goals',
    ]);
    final next = _dyAgenda(
      items,
      d,
    ).where((r) => r['end'] >= now && r['data']['done'] != true).toList();
    const accent = Color(0xff97f4d5);

    final lead = <Widget>[
      Container(
        padding: const EdgeInsets.fromLTRB(15, 18, 15, 12),
        decoration: const BoxDecoration(
          image: DecorationImage(
            image: AssetImage('assets/daily/dawn.png'),
            fit: BoxFit.cover,
            alignment: Alignment(.66, 0),
          ),
          gradient: LinearGradient(
            colors: [Color(0xff111d2a), Color(0xff243554)],
          ),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        greeting,
                        style: const TextStyle(
                          color: Colors.white,
                          fontSize: 25,
                          letterSpacing: -.9,
                          fontWeight: FontWeight.w800,
                          shadows: [Shadow(blurRadius: 10)],
                        ),
                      ),
                      Text(
                        DateFormat(
                          'EEE, MMM d',
                          _arabic ? 'ar' : 'en',
                        ).format(d),
                        style: const TextStyle(
                          color: Colors.white,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            gap(32),
            Wrap(
              spacing: 10,
              runSpacing: 6,
              children: [
                FilledButton.icon(
                  style: FilledButton.styleFrom(
                    foregroundColor: const Color(0xff06281d),
                    backgroundColor: accent,
                  ),
                  onPressed: () => run(beginFocus),
                  icon: const Icon(Icons.play_arrow),
                  label: Text(
                    data['focus']?['timer']?['phase'] == 'focus'
                        ? _dy('Focus')
                        : _dy('Start focus'),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
      Card(
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: () => select('Insights'),
          child: Container(
            decoration: const BoxDecoration(
              gradient: LinearGradient(
                colors: [Color(0x207ae8b8), Color(0x105baaff)],
              ),
            ),
            padding: const EdgeInsets.all(16),
            child: LayoutBuilder(
              builder: (_, box) {
                final wide =
                    box.maxWidth >= 480 &&
                    MediaQuery.textScalerOf(ctx).scale(14) < 21;
                return Wrap(
                  runSpacing: 16,
                  children: [
                    for (final (key, label, unit) in [
                      ('planned', 'Planned', 'min'),
                      ('work', 'Work', 'min'),
                      ('screen', 'Screen', 'min'),
                      ('focus', 'Focus', 'min'),
                    ])
                      SizedBox(
                        width: box.maxWidth / (wide ? 4 : 2),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(label, style: muted),
                            Text(
                              values[key] == null
                                  ? '—'
                                  : '${_healthValue(values[key])} $unit',
                              style: heading,
                            ),
                          ],
                        ),
                      ),
                  ],
                );
              },
            ),
          ),
        ),
      ),
    ];
    final coach = <Widget>[
      LifeProgress(
        api,
        health: false,
        zone: zone,
        unsent: pending.length,
        sync: () => run(sync),
        revision: jsonEncode(values),
      ),
      LifeCoach(
        api,
        days,
        health: false,
        details: [
          for (final app
              in (((data['report']?['digital']?[days.lastOrNull?['day']]
                                as Json? ??
                            {})
                        .entries
                        .where(
                          (x) =>
                              RegExp(r'^(site|app):[a-zA-Z0-9. _-]{1,64}$')
                                  .hasMatch(x.key),
                        )
                        .toList())
                    ..sort(
                      (a, b) => number(b.value).compareTo(number(a.value)),
                    ))
                  .take(6))
            '${app.key} ${number(app.value).round()} min',
          ...items
              .where(
                (x) =>
                    x['owned'] == true &&
                    [
                      'event',
                      'appointment',
                      'work',
                      'task',
                      'place',
                    ].contains(x['kind']) &&
                    (number(x['data']['start']) - now).abs() < 86400000,
              )
              .take(8)
              .map(
                (x) =>
                    "${x['kind']} ${_dyClock(x['data']['start'])} ${x['data']['title']}",
              ),
        ],
      ),
    ];
    final panels = <Widget>[
      for (final k in cards) card(ctx, k, next),
      if (cards.isEmpty)
        TextButton(onPressed: customize, child: Text(_dy('Customize'))),
    ];
    if (!windowsClient) return [...lead, ...coach, ...panels];
    return [
      LayoutBuilder(
        builder: (context, box) {
          final wide =
              box.maxWidth >= 1000 &&
              MediaQuery.textScalerOf(context).scale(14) < 20;
          final banner = ClipRRect(
            borderRadius: BorderRadius.circular(24),
            child: lead.first,
          );
          return Padding(
            padding: EdgeInsets.all(wide ? 20 : 10),
            child: wide
                ? _deskWellbeing(
                    [banner, gap(10), lead[1], ...panels],
                    [
                      Padding(
                        padding: const EdgeInsets.fromLTRB(16, 6, 16, 8),
                        child: Text('Your briefing', style: heading),
                      ),
                      ...coach,
                    ],
                  )
                : Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [banner, ...lead.skip(1), ...coach, ...panels],
                  ),
          );
        },
      ),
    ];
  }

  Widget screenBreakdown() {
    final today = number(values['screen']);
    final digital =
        data['report']?['digital']?[days.lastOrNull?['day']] as Json? ?? {};
    final previous = days.reversed
        .skip(1)
        .where((d) => d['values']?['screen'] is num)
        .take(7)
        .toList();
    final avg = previous.isEmpty
        ? 0
        : previous.fold<double>(
                0,
                (a, d) => a + number(d['values']['screen']),
              ) /
              previous.length;
    const colors = [
      Color(0xff58daba),
      Color(0xff7caeff),
      Color(0xffffbd69),
      Color(0xffc6a0ff),
      Color(0xfff48f9f),
    ];
    void details(String metricName) {
      metric = metricName;
      selected = -1;
      select('Insights');
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          values['screen'] == null ? 'No reading yet' : _dyDuration(today),
          style: headline,
        ),
        if (avg > 0 && values['screen'] != null)
          Text(
            '${(100 * (today - avg) / avg).abs().round()}% ${today >= avg ? 'above' : 'below'} your ${_dyDuration(avg)} average',
            style: muted,
          ),
        for (final prefix in ['app:', 'site:'])
          Builder(
            builder: (_) {
              final list =
                  digital.entries
                      .where(
                        (x) => x.key.startsWith(prefix) && number(x.value) > 0,
                      )
                      .toList()
                    ..sort(
                      (a, b) => number(b.value).compareTo(number(a.value)),
                    );
              if (list.isEmpty) return const SizedBox.shrink();
              final full = list.fold<double>(0, (a, b) => a + number(b.value));
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  gap(12),
                  Text(
                    prefix == 'site:' ? 'Websites' : 'Apps',
                    style: labelStyle,
                  ),
                  gap(8),
                  ClipRRect(
                    borderRadius: BorderRadius.circular(9),
                    child: Row(
                      children: [
                        for (final (i, e) in list.take(5).indexed)
                          Expanded(
                            flex: math.max(
                              1,
                              (1000 * number(e.value) / full).round(),
                            ),
                            child: InkWell(
                              onTap: () => details(
                                prefix == 'site:' ? 'browsing' : 'screen',
                              ),
                              child: Ink(height: 16, color: colors[i]),
                            ),
                          ),
                        if (list.length > 5)
                          Spacer(
                            flex: math.max(
                              1,
                              (1000 *
                                      list
                                          .skip(5)
                                          .fold<double>(
                                            0,
                                            (a, b) => a + number(b.value),
                                          ) /
                                      full)
                                  .round(),
                            ),
                          ),
                      ],
                    ),
                  ),
                  for (final (i, e) in list.take(5).indexed)
                    ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: Icon(Icons.circle, size: 12, color: colors[i]),
                      title: Text(e.key.substring(prefix.length)),
                      trailing: Text(_dyDuration(number(e.value))),
                      onTap: () =>
                          details(prefix == 'site:' ? 'browsing' : 'screen'),
                    ),
                ],
              );
            },
          ),
        TextButton.icon(
          onPressed: () => select('Limits'),
          icon: const Icon(Icons.hourglass_bottom),
          label: const Text('Manage limits'),
        ),
        TextButton(
          onPressed: () => details('screen'),
          child: const Text('View screen time'),
        ),
      ],
    );
  }

  Widget card(BuildContext ctx, String name, List<Json> next) {
    final i = _dailyCards.keys.toList().indexOf(name);
    final folded = opts['fold/$name'] == null
        ? i == 5
        : opts['fold/$name'] == 'yes';
    final wide = opts['wide/$name'] == 'yes';
    String amount(String k) => _healthValue(values[k]);
    final colors = Theme.of(ctx).colorScheme;
    final body = <Widget>[
      if (i == 0) ...[
        if (data['body'] == null)
          TextButton(
            onPressed: () => select('Body'),
            child: Text(t('Unlock Health', 'افتح الجسم')),
          )
        else
          Wrap(
            runSpacing: 10,
            children: [
              for (final m in [
                ('steps', 'Steps', Icons.directions_walk),
                ('sleep', 'Sleep', Icons.bed_outlined),
                ('water', 'Water', Icons.water_drop_outlined),
                ('kcal', 'Nutrition', Icons.restaurant),
              ])
                FractionallySizedBox(
                  widthFactor: wide ? 0.5 : 0.25,
                  child: InkWell(
                    onTap: () {
                      metric = m.$1;
                      selected = -1;
                      select('Insights');
                    },
                    child: Column(
                      children: [
                        SizedBox.square(
                          dimension: wide ? 69 : 48,
                          child: Stack(
                            alignment: Alignment.center,
                            fit: StackFit.expand,
                            children: [
                              CircularProgressIndicator(
                                value: number(goals[m.$1]) > 0
                                    ? (number(values[m.$1]) /
                                              number(goals[m.$1]))
                                          .clamp(0, 1)
                                          .toDouble()
                                    : 0,
                                strokeWidth: 2.5,
                                backgroundColor: colors.outlineVariant,
                              ),
                              Icon(m.$3, size: 22),
                            ],
                          ),
                        ),
                        gap(8),
                        Text(
                          _dy(m.$2),
                          style: const TextStyle(fontSize: 12),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        Text(
                          amount(m.$1),
                          style: const TextStyle(fontWeight: FontWeight.bold),
                        ),
                        if (values[m.$1] != null)
                          Text(
                            _healthMetrics[m.$1] ?? '',
                            style: const TextStyle(fontSize: 11),
                          ),
                        if (m.$1 == 'sleep' &&
                            days.last['sources']['sleep'] != null)
                          Text(
                            days.last['sources']['sleep'],
                            textAlign: TextAlign.center,
                            style: const TextStyle(fontSize: 10),
                          ),
                      ],
                    ),
                  ),
                ),
            ],
          ),
        if (wide)
          for (final k in [
            'weight',
            'active kcal',
            'distance',
            'protein',
            'carbs',
            'fat',
            'heart',
            'oxygen',
          ])
            if (values[k] != null)
              Text('$k · ${amount(k)} ${_healthMetrics[k] ?? ""}'),
      ] else if (i == 1) ...[
        if (next.isEmpty)
          Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              children: [
                Icon(
                  Icons.calendar_month_outlined,
                  size: 32,
                  color: colors.outline,
                ),
                gap(8),
                Text(t('No upcoming events', 'لا مواعيد قادمة')),
              ],
            ),
          ),
        for (final x in next.take(wide ? 8 : 3)) event(x, next),
      ] else if (i == 2) ...[
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(18),
            gradient: LinearGradient(
              colors: [
                mint.withValues(alpha: .15),
                blue.withValues(alpha: .06),
              ],
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(_dy('Focus'), style: labelStyle),
              Text(
                '${amount("focus")} min',
                style: headline.copyWith(color: mint),
              ),
              if (number(goals['focus']) > 0) ...[
                gap(8),
                LinearProgressIndicator(
                  borderRadius: BorderRadius.circular(8),
                  value: (number(values['focus']) / number(goals['focus']))
                      .clamp(0.0, 1.0),
                ),
                gap(6),
                Text(
                  '${t("Goal", "الهدف")} · ${_healthValue(goals["focus"])} min',
                  style: muted,
                ),
              ],
              gap(10),
              Wrap(
                spacing: 8,
                runSpacing: 6,
                children: [
                  FilledButton.icon(
                    onPressed: () => run(beginFocus),
                    icon: const Icon(Icons.timer_outlined, size: 18),
                    label: Text(t('Focus timer', 'مؤقت التركيز')),
                  ),
                  TextButton.icon(
                    onPressed: () => select('Planner'),
                    icon: const Icon(Icons.calendar_today_outlined, size: 18),
                    label: Text(_dy('Planner')),
                  ),
                ],
              ),
              gap(8),
              Text(
                '${_dy("Work")} ${amount("work")} min · ${t("Planned", "مخطط")} ${amount("planned")} min',
                style: muted,
              ),
            ],
          ),
        ),
      ] else if (i == 3)
        screenBreakdown()
      else if (i == 4) ...[
        Text(
          '${_dy("Meditation")} ${amount("meditation")} min · ${t("Energy", "الطاقة")} ${amount("energy")}',
        ),
        for (final r in items.where((x) => x['kind'] == 'routine'))
          ListTile(title: Text(r['data']['title']), onTap: () => routine(r)),
        TextButton(
          onPressed: () => run(beginFocus),
          child: Text(t('Focus', 'التركيز')),
        ),
      ] else if (i == 5) ...[
        for (final k in goals.keys.where(
          (k) => ['work', 'focus', 'planned', 'screen'].contains(k),
        ))
          Text('${_dailyLabel(k)}  ·  ${amount(k)} / ${goals[k]}'),
        TextButton(onPressed: customize, child: Text(_dy('Customize'))),
      ] else
        ...advice(),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Card(
        color: Theme.of(ctx).cardColor,
        elevation: 0,
        margin: EdgeInsets.zero,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(16),
          side: BorderSide(color: colors.outlineVariant.withValues(alpha: .5)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            ListTile(
              contentPadding: const EdgeInsetsDirectional.only(
                start: 14,
                end: 6,
              ),
              horizontalTitleGap: 10,
              leading: Icon(_dailyCards[name]),
              title: Text(
                _dy(name),
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (i == 1)
                    IconButton(
                      icon: const Icon(Icons.add),
                      onPressed: () => editor('event'),
                    ),
                  Icon(folded ? Icons.expand_more : Icons.expand_less),
                  IconButton(
                    icon: const Icon(Icons.more_horiz),
                    onPressed: () => cardMenu(name),
                  ),
                ],
              ),
              onTap: () =>
                  run(() => option('fold/$name', folded ? 'no' : 'yes')),
              onLongPress: () => cardMenu(name),
            ),
            if (!folded)
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 4, 12, 15),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: body,
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget patternCard(Json p) {
    final k = p['kind'];
    final String code = p['code'];
    final routine = k == 'routine'
        ? items.where((x) => x['id'] == p['routine']).firstOrNull
        : null;
    final String name =
        routine?['data']?['title'] ??
        (k == 'profile'
            ? t('Focus time', 'وقت التركيز')
            : t('Work shift', 'وردية العمل'));
    final preset = dailySuggestedSchedule(p, routine, zone, name);
    if (preset == null) return const SizedBox.shrink();
    final start = _dyDate(p['start']);
    final clock = DateFormat('HH:mm').format(start);
    final repeat = switch (p['repeat']) {
      'daily' => t('Daily', 'يومياً'),
      'weekends' => t('Weekends', 'أيام العطلة'),
      _ => t('Weekdays', 'أيام العمل'),
    };
    final what = k == 'routine'
        ? t('You started this routine', 'بدأت هذا الروتين')
        : k == 'profile'
        ? t(
            'Your estimated first focus start fell',
            'بدأت أول جولة تركيز تقريباً',
          )
        : t('You started work', 'بدأت العمل');
    final action = k == 'routine'
        ? t('Review routine schedule', 'مراجعة جدول الروتين')
        : k == 'profile'
        ? t('Review focus schedule', 'مراجعة جدول التركيز')
        : t('Review shift', 'مراجعة الوردية');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          '$name · $clock',
          style: const TextStyle(fontWeight: FontWeight.bold),
        ),
        Text(
          t(
            "$what within 30 minutes of $clock on ${p['count']} of ${p['days']} recorded days.",
            "$what بفارق لا يتجاوز ٣٠ دقيقة عن $clock في ${p['count']} من ${p['days']} أيام مسجلة.",
          ),
        ),
        Text(
          "${p['from']} – ${p['to']}",
          style: Theme.of(context).textTheme.bodySmall,
        ),
        Text(
          "$repeat · ${p['minutes']} ${t('min typical duration', 'دقيقة مدة معتادة')} · ${t('Starting', 'بدءاً من')} ${_healthDate(start)}",
        ),
        Text(
          k == 'shift'
              ? t(
                  'Saving a shift can trigger rules you already approved.',
                  'قد يؤدي حفظ الوردية إلى تشغيل قواعد سبق أن وافقت عليها.',
                )
              : t(
                  'Automatic starts stay off until you approve them.',
                  'لن يبدأ التشغيل التلقائي إلا بعد موافقتك.',
                ),
          style: Theme.of(context).textTheme.bodySmall,
        ),
        Wrap(
          children: [
            TextButton(
              onPressed: () => editor(k, row: routine, preset: preset),
              child: Text(action),
            ),
            TextButton(
              onPressed: () => run(() => option('dismiss/$code', data['day'])),
              child: Text(t('Dismiss', 'تجاهل')),
            ),
            TextButton(
              onPressed: () => run(
                () => saveSettings({
                  ...config,
                  'steps': [...?config['steps'] as List?, code],
                }),
              ),
              child: Text(t('Disable similar', 'تعطيل المشابه')),
            ),
          ],
        ),
      ],
    );
  }

  void appSetting(String kind, String pkg) {
    if (kind == 'budget') {
      limitTarget = pkg;
      select('Limits');
      return;
    }
    final rowsForApp = rows(data['report']?['appTime']?['apps'])
        .where((a) => a['package'] == pkg)
        .firstOrNull;
    final id = rowsForApp?[kind == 'budget' ? 'budgetId' : 'categoryId'];
    final saved = items
        .where(
          (x) =>
              x['owned'] == true &&
              x['kind'] == kind &&
              x['data']['done'] != true &&
              x['data']['title'] == pkg &&
              (id == null || id == x['id']),
        )
        .firstOrNull;
    editor(
      kind,
      row: saved,
      preset: saved != null
          ? null
          : {'title': pkg, if (kind == 'budget') 'value': 30},
    );
  }

  Widget allowanceReview(Json a) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          t('Save this app for a planned break', 'راجع حد الاستخدام اليومي'),
          style: const TextStyle(fontWeight: FontWeight.bold),
        ),
        Text(a['package'], textDirection: ui.TextDirection.ltr),
        Text(
          t(
            "Over your current ${a['limit']} min allowance on ${a['over']} of ${a['days']} recorded days.",
            "تجاوزت حدك الحالي البالغ ${a['limit']} دقيقة في ${a['over']} من ${a['days']} أيام مسجلة.",
          ),
        ),
        Text(
          "${a['from']} – ${a['to']}",
          style: Theme.of(context).textTheme.bodySmall,
        ),
        Wrap(
          children: [
            TextButton(
              onPressed: () => appSetting('budget', a['package']),
              child: Text(t('Review allowance', 'مراجعة الحد')),
            ),
            TextButton(
              onPressed: () =>
                  run(() => option('dismiss/appBudget', data['day'])),
              child: Text(t('Dismiss', 'تجاهل')),
            ),
            TextButton(
              onPressed: () => run(
                () => saveSettings({
                  ...config,
                  'steps': [...?config['steps'] as List?, 'appBudget'],
                }),
              ),
              child: Text(t('Disable similar', 'تعطيل المشابه')),
            ),
          ],
        ),
      ],
    );
  }

  List<Widget> advice() {
    final Json? review = data['report']?['appTime']?['review'];
    final hints = rows(data['report']?['suggestions']);
    final patterns = rows(data['report']?['patterns'])
        .where((p) => p['start'] > now);
    if (review == null && hints.isEmpty && patterns.isEmpty) {
      return [
        Text(
          t(
            'Suggestions appear after enough activity has been recorded.',
            'تظهر الاقتراحات بعد جمع بيانات كافية.',
          ),
        ),
      ];
    }
    return [
      if (review != null) allowanceReview(review),
      for (final p in patterns) patternCard(p),
      for (final a in hints)
        Builder(
          builder: (_) {
            final String k = a['code'];
            final name = switch (k) {
              'sleep' => t('Try winding down earlier', 'جرّب الاسترخاء مبكرا'),
              'screen' => t(
                'Try a screen-free lunch break',
                'راجع ميزانية الشاشة',
              ),
              'work' => t('Plan a break after work', 'خطط لاستراحة بعد العمل'),
              'water' => t(
                'Keep a glass of water beside your next meal',
                'اضبط كمية الماء للكوب المعتاد',
              ),
              _ => t(
                'A pattern in your recent days',
                'قارن الأيام المتشابهة. الارتباط لا يثبت السببية.',
              ),
            };
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  a['title'] ?? name,
                  style: const TextStyle(fontWeight: FontWeight.bold),
                ),
                if (a['evidence'] is String) Text(a['evidence']),
                if (a['experiment'] is String) ...[
                  Text("Try this week · ${a['experiment']}"),
                  Text(name, style: muted),
                ],
                Text(
                  "${a['title'] == null ? k : 'Recorded'}  ·  ${a['from']} – ${a['to']}  ·  ${a['count']} ${t('days', 'أيام')}  ·  ${k.contains('/') ? 'r = ' : ''}${a['mean']}${k.contains('/') ? '' : ' / ${a['goal']}'}",
                ),
                Wrap(
                  children: [
                    TextButton(
                      onPressed: () => editor(
                        'routine',
                        preset: {
                          'title': a['experiment'] ?? name,
                          'repeat': 'daily',
                        },
                      ),
                      child: Text(_dy('Routine')),
                    ),
                    TextButton(
                      onPressed: () =>
                          run(() => option('dismiss/$k', data['day'])),
                      child: Text(t('Dismiss', 'تجاهل')),
                    ),
                    TextButton(
                      onPressed: () => run(
                        () => saveSettings({
                          ...config,
                          'steps': [...?config['steps'] as List?, k],
                        }),
                      ),
                      child: Text(t('Disable similar', 'تعطيل المشابه')),
                    ),
                  ],
                ),
              ],
            );
          },
        ),
    ];
  }

  Future<void> addSubscription() async {
    String name = '', link = '';
    final accept = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Subscribe to a calendar'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text(
                'Daily reads one month back and three months ahead, refreshing hourly. The original calendar stays read-only.',
              ),
              gap(),
              TextField(
                decoration: const InputDecoration(labelText: 'Calendar name'),
                onChanged: (t) => name = t,
              ),
              gap(),
              TextField(
                keyboardType: TextInputType.url,
                enableSuggestions: false,
                autocorrect: false,
                decoration: const InputDecoration(
                  labelText: 'Private iCal URL',
                ),
                onChanged: (t) => link = t,
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Subscribe'),
          ),
        ],
      ),
    );
    if (accept != true || !active) return;
    await run(() async {
      await room.call('calendar', {'name': name, 'url': link, 'zone': zone});
      await sync();
    });
  }

  Widget subscriptions(VoidCallback refreshSheet) => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    leading: Icon(Icons.calendar_month_outlined, color: mint),
    title: const Text('Private calendars'),
    children: [
      for (final c in rows(data['calendars']))
        ListTile(
          title: Text(c['name']),
          subtitle: Text(
            "${c['count']} events · ${c['failed'] == true ? 'Refresh failed · saved' : 'Synced'} ${DateTime.fromMillisecondsSinceEpoch(c['checked']).toString().substring(0, 16)}",
          ),
          trailing: IconButton(
            tooltip: 'Unsubscribe',
            icon: const Icon(Icons.link_off),
            onPressed: () => run(() async {
              if (!await confirm(
                    context,
                    'Unsubscribe from this calendar?',
                    'The original calendar stays unchanged.',
                    proceed: 'Unsubscribe',
                  ) ||
                  !active) {
                return;
              }
              await room.call('calendar', {
                'id': c['id'],
                'version': c['version'],
              });
              await sync();
              if (active) refreshSheet();
            }),
          ),
        ),
      ListTile(
        leading: const Icon(Icons.add_link),
        title: const Text('Subscribe with an iCal URL'),
        onTap: () async {
          await addSubscription();
          if (active) refreshSheet();
        },
      ),
    ],
  );

  Future<void> addOnDay(DateTime day, {bool atTime = false}) async {
    final kind = await showAppSheet<String>(
      context: context,
      builder: (sheet) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.fromLTRB(18, 0, 18, 22),
          children: [
            Text(DateFormat.yMMMMEEEEd().format(day), style: heading),
            for (final k in [
              'task',
              'event',
              'appointment',
              'shift',
              'block',
              'plan',
            ])
              ListTile(
                leading: Icon(switch (k) {
                  'task' => Icons.task_alt,
                  'event' => Icons.event_outlined,
                  'medication' => Icons.medication_outlined,
                  _ => Icons.add_circle_outline,
                }),
                title: Text(_dyKind(k)),
                onTap: () => Navigator.of(sheet).pop(k),
              ),
          ],
        ),
      ),
    );
    if (kind == null || !active) return;
    final clock = DateTime.now();
    await editor(
      kind,
      at: atTime
          ? day
          : DateTime(day.year, day.month, day.day, clock.hour, clock.minute),
    );
  }

  List<Widget> planner(BuildContext ctx) {
    final d = _dyDay(date, 0);
    final today = DateUtils.isSameDay(d, DateTime.now());
    void move(DateTime to) {
      date = to;
      draw();
    }

    return [
      Padding(
        padding: const EdgeInsets.only(bottom: 8),
        child: Row(
          children: [
            IconButton(
              tooltip: 'Previous day',
              onPressed: () => move(_dyDay(d, -1)),
              icon: const Icon(Icons.chevron_left),
            ),
            Flexible(
              child: TextButton(
                onPressed: () => move(DateTime.now()),
                child: Text(
                  today
                      ? 'Today · ${DateFormat.MMMd().format(d)}'
                      : DateFormat.yMMMEd().format(d),
                  style: heading,
                  textAlign: TextAlign.center,
                ),
              ),
            ),
            IconButton(
              tooltip: 'Next day',
              onPressed: () => move(_dyDay(d, 1)),
              icon: const Icon(Icons.chevron_right),
            ),
            gapX(8),
            IconButton.filledTonal(
              tooltip: 'Add',
              onPressed: () => addOnDay(d),
              icon: const Icon(Icons.add),
            ),
          ],
        ),
      ),
      if (!today)
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: TextButton(
            onPressed: () => move(DateTime.now()),
            child: const Text('Today'),
          ),
        ),
      ...visualDay(ctx, d),
    ];
  }

  List<Json> usageWindows() {
    final now = DateTime.now();
    final visible = items
        .where(
          (row) =>
              row['owned'] == true &&
              row['data']['shared'] != true &&
              ['shift', 'appointment', 'event', 'block'].contains(row['kind']),
        )
        .toList();
    final result = <String, Json>{};
    for (var offset = 0; offset >= -8; offset--) {
      for (final x in _dyAgenda(visible, _dyDay(now, offset))) {
        final category = (x['data']['category'] ?? '')
            .toString()
            .trim()
            .toLowerCase();
        final work =
            x['kind'] == 'shift' || ['work', 'عمل', 'العمل'].contains(category);
        if (!work &&
            x['kind'] != 'appointment' &&
            !['meeting', 'اجتماع'].contains(category)) {
          continue;
        }
        if (x['end'] <= x['start'] || x['start'] > now.millisecondsSinceEpoch) {
          continue;
        }
        result["${x['id']}/${x['start']}"] = {
          'id': x['id'],
          'start': x['start'],
          'end': x['end'],
          'work': work,
        };
        if (result.length >= 512) {
          return result.values.toList();
        }
      }
    }
    return result.values.toList();
  }

  List<Widget> insights(BuildContext ctx) {
    final history = days;
    if (history.isEmpty) {
      return [tile(const Text('No recordings yet.'))];
    }
    final digital = data['report']?['digital'] as Json? ?? {};
    final series = <String, List<num?>>{};
    void add(int i, String key, num v) {
      (series[key] ??= List<num?>.filled(history.length, null))[i] = v;
    }

    for (final (i, d) in history.indexed) {
      for (final e in (d['values'] as Json).entries) {
        if (e.value is num &&
            [
              'work',
              'focus',
              'planned',
              'screen',
              'meetings',
              'calendar',
              'phone',
              'desktop',
              'browser',
              'overlap',
            ].contains(e.key)) {
          add(i, e.key, e.value);
        }
      }
      final dayStats = digital[d['day']] as Json?;
      if (dayStats != null) {
        final sites = dayStats.entries.where((e) => e.key.startsWith('site:'));
        if (sites.isNotEmpty) {
          add(
            i,
            'browsing',
            sites.fold<double>(0, (a, b) => a + number(b.value)),
          );
        }
      }
    }
    final keys = series.keys.toList();
    final key = keys.contains(metric) ? metric : keys.firstOrNull;
    final index = selected < 0 || selected >= history.length
        ? history.length - 1
        : selected;
    final day = history[index];
    final String stamp = day['day'];
    final Json stats = digital[stamp] ?? {};
    void navigate(int i) {
      selected = i == history.length - 1 ? -1 : i;
      draw();
    }

    final primary = Theme.of(ctx).colorScheme.primary;
    final accent = Theme.of(ctx).brightness == Brightness.light
        ? const Color(0xff734799)
        : const Color(0xffbdadff);
    String label(String k) => switch (k) {
      'screen' => 'Screen time',
      'kcal' => 'Food energy',
      'browsing' => 'Browsing',
      'tracked' => 'Time recorded',
      'resting heart' => 'Resting pulse',
      'HRV' => 'Heart rate variability',
      'breathing' => 'Breathing rate',
      'pcScreen' => 'Computer',
      'phoneScreen' => 'Phone',
      'overlap' => 'Simultaneous use',
      'workScreen' => 'Screen during work',
      'meetingScreen' => 'Screen during meetings',
      'longest' => 'Longest session',
      'night' => 'Late screen time',
      'named places' => 'Named visits',
      _ => _healthLabel(k),
    };
    String format(String k, num? n) {
      if (n == null) return '—';
      if (k == 'sleep') return _dyDuration(n * 60);
      if (const {
        'screen',
        'work',
        'browsing',
        'focus',
        'exercise',
        'meditation',
        'named places',
        'longest',
        'night',
        'workScreen',
        'meetingScreen',
        'tracked',
        'pcScreen',
        'phoneScreen',
        'overlap',
        'overtime',
        'planned',
      }.contains(k)) {
        return _dyDuration(n);
      }
      final unit =
          const {
            'steps': '',
            'HRV': 'ms',
            'resting heart': 'bpm',
            'breathing': 'breaths/min',
            'caffeine': 'mg',
          }[k] ??
          _healthMetrics[k] ??
          '';
      return '${_healthValue(n)} $unit'.trim();
    }

    String shortDay(int i) =>
        DateFormat.MMMd().format(DateTime.parse(history[i]['day']));
    Widget trend(String k) {
      final samples = series[k]!;
      final recorded = samples.whereType<num>().toList();
      final average = recorded.reduce((a, b) => a + b) / recorded.length;
      final peak = recorded.reduce((a, b) => a > b ? a : b);
      final source = day['sources']?[k];
      return tile(
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            DropdownButtonHideUnderline(
              child: DropdownButton<String>(
                value: k,
                isExpanded: true,
                items: [
                  for (final m in keys)
                    DropdownMenuItem(
                      value: m,
                      child: Text(
                        label(m),
                        style: heading,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                ],
                onChanged: (v) {
                  metric = v ?? k;
                  draw();
                },
              ),
            ),
            Wrap(
              crossAxisAlignment: WrapCrossAlignment.center,
              spacing: 12,
              children: [
                Text(
                  format(k, samples[index]),
                  style: TextStyle(
                    fontSize: 30,
                    fontWeight: FontWeight.w700,
                    color: primary,
                  ),
                ),
                Text(
                  samples[index] == null
                      ? 'No reading this day'
                      : source ?? shortDay(index),
                  style: muted,
                ),
              ],
            ),
            gap(12),
            _DailyBars(samples, index, primary, navigate),
            gap(6),
            Wrap(
              alignment: WrapAlignment.spaceBetween,
              spacing: 8,
              children: [
                Text(shortDay(0), style: muted),
                if (history.length > 1)
                  Text(shortDay(history.length - 1), style: muted),
              ],
            ),
            gap(12),
            Wrap(
              spacing: 18,
              runSpacing: 6,
              children: [
                for (final x in [
                  ('Daily average', format(k, average)),
                  ('Highest', format(k, peak)),
                  ('Recorded', '${recorded.length}/${history.length} days'),
                ])
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(x.$1, style: muted),
                      Text(
                        x.$2,
                        style: const TextStyle(fontWeight: FontWeight.w600),
                      ),
                    ],
                  ),
              ],
            ),
          ],
        ),
      );
    }

    Widget ranked(
      String title,
      Json values,
      Color color, {
      String prefix = '',
    }) {
      final sorted =
          values.entries
              .where((e) => e.key.startsWith(prefix) && number(e.value) > 0)
              .toList()
            ..sort((a, b) => number(b.value).compareTo(number(a.value)));
      if (sorted.isEmpty) return const SizedBox.shrink();
      Widget line(MapEntry<String, dynamic> e) {
        final name = e.key.substring(prefix.length);
        final launch = prefix == 'app:' ? stats['launch:$name'] : null;
        return Padding(
          padding: const EdgeInsets.symmetric(vertical: 7),
          child: InkWell(
            onTap: prefix == 'app:'
                ? () => appSetting('classification', name)
                : null,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(name, overflow: TextOverflow.ellipsis),
                    ),
                    gapX(8),
                    Text(
                      _dyDuration(number(e.value)),
                      style: const TextStyle(fontWeight: FontWeight.w600),
                    ),
                  ],
                ),
                if (launch != null) Text('$launch launches', style: muted),
                gap(7),
                LinearProgressIndicator(
                  value: number(e.value) / number(sorted.first.value),
                  color: color,
                  minHeight: 6,
                  borderRadius: BorderRadius.circular(6),
                  backgroundColor: color.withValues(alpha: .11),
                ),
              ],
            ),
          ),
        );
      }

      return tile(
        Column(
          children: [
            for (final e in sorted.take(4)) line(e),
            if (sorted.length > 4)
              ExpansionTile(
                tilePadding: EdgeInsets.zero,
                title: Text('Show ${sorted.length - 4} more'),
                children: [for (final e in sorted.skip(4)) line(e)],
              ),
          ],
        ),
        label: '$title · ${shortDay(index)}',
      );
    }

    final hours = [for (int i = 0; i < 24; i++) stats['h$i'] as num?];
    final linked = items.where(
      (x) =>
          x['owned'] == true &&
          x['data']['shared'] != true &&
          stats.containsKey('during:${x["id"]}'),
    );
    final readings = rows(data['report']?['readings']).where(
      (x) =>
          number(x['at']) > 0 &&
          RegExp(
            'work|screen|calendar|focus|app usage|browser|websit|planned',
            caseSensitive: false,
          ).hasMatch("${x['name']}"),
    );
    return [
      Padding(
        padding: const EdgeInsets.only(top: 6, bottom: 10),
        child: LayoutBuilder(
          builder: (context, box) {
            final controls = Wrap(
              spacing: 8,
              runSpacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                for (final n in [1, 7, 30, 90, 365])
                  ChoiceChip(
                    label: Text(n == 1 ? 'Today' : '$n days'),
                    selected: n == range,
                    onSelected: (_) {
                      if (n == range) return;
                      selected = -1;
                      range = n;
                      unawaited(run(load));
                    },
                  ),
              ],
            );
            final calendar = Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                IconButton(
                  tooltip: 'Previous day',
                  onPressed: index == 0 ? null : () => navigate(index - 1),
                  icon: const Icon(Icons.chevron_left),
                ),
                Flexible(
                  child: Text(
                    DateFormat.yMMMEd().format(DateTime.parse(stamp)),
                    style: heading,
                    textAlign: TextAlign.center,
                  ),
                ),
                IconButton(
                  tooltip: 'Next day',
                  onPressed: index == history.length - 1
                      ? null
                      : () => navigate(index + 1),
                  icon: const Icon(Icons.chevron_right),
                ),
              ],
            );
            if (box.maxWidth >=
                850 * MediaQuery.textScalerOf(context).scale(14) / 14) {
              return Row(
                children: [
                  Expanded(flex: 2, child: controls),
                  gapX(16),
                  Flexible(child: calendar),
                ],
              );
            }
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [controls, gap(12), calendar],
            );
          },
        ),
      ),
      if (key != null)
        trend(key)
      else
        tile(const Text('No metrics recorded in this period.')),
      if (keys.length > 1)
        tile(
          LayoutBuilder(
            builder: (context, box) {
              final target =
                  142 * MediaQuery.textScalerOf(context).scale(14) / 14;
              final width =
                  box.maxWidth / (box.maxWidth / target).floor().clamp(1, 4);
              Widget mini(String k) => SizedBox(
                width: width,
                child: InkWell(
                  onTap: () {
                    metric = k;
                    draw();
                  },
                  borderRadius: BorderRadius.circular(12),
                  child: Padding(
                    padding: const EdgeInsets.all(9),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          label(k),
                          style: muted,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        Text(format(k, series[k]![index]), style: heading),
                        gap(6),
                        _DailyBars(
                          series[k]!,
                          index,
                          k == key ? primary : accent,
                          null,
                        ),
                      ],
                    ),
                  ),
                ),
              );
              return Column(
                children: [
                  Wrap(children: [for (final k in keys.take(6)) mini(k)]),
                  if (keys.length > 6)
                    ExpansionTile(
                      title: Text('All ${keys.length} metrics'),
                      tilePadding: EdgeInsets.zero,
                      children: [
                        Wrap(children: [for (final k in keys.skip(6)) mini(k)]),
                      ],
                    ),
                ],
              );
            },
          ),
          label: 'At a glance',
        ),

      if (hours.any((v) => v != null))
        tile(
          Column(
            children: [
              _DailyBars(hours, -1, accent, null, hourly: true),
              const Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text('00'),
                  Text('06'),
                  Text('12'),
                  Text('18'),
                  Text('24'),
                ],
              ),
              if (day['values']['overlap'] != null)
                Text(
                  'Excludes ${_dyDuration(number(day['values']['overlap']))} of simultaneous use from total screen time.',
                  style: muted,
                ),
            ],
          ),
          label: 'Screen minutes by hour',
        ),
      ranked('Apps', stats, primary, prefix: 'app:'),
      ranked('Websites', stats, accent, prefix: 'site:'),
      ranked('Activities', day['categories'] ?? {}, primary),
      if (linked.isNotEmpty)
        tile(
          ExpansionTile(
            title: const Text('Screen time during plans'),
            children: [
              for (final x in linked)
                ListTile(
                  title: Text(x['data']['title']),
                  trailing: Text(
                    _dyDuration(number(stats['during:${x['id']}'])),
                  ),
                ),
            ],
          ),
        ),
      if (rows(data['report']?['appTime']?['apps']).isNotEmpty)
        tile(
          ExpansionTile(
            title: const Text('App totals and allowances'),
            subtitle: Text('Last $range days'),
            children: [DailyAppTime(data['report']['appTime'], appSetting)],
          ),
        ),
      if (readings.isNotEmpty)
        tile(
          ExpansionTile(
            title: const Text('Latest readings'),
            children: [
              for (final r in readings)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(r['name']),
                  subtitle: Text(
                    "${r['source']} · ${DateFormat.MMMd().add_Hm().format(_dyDate(r['at']))}",
                  ),
                  trailing: Text(r['value']),
                ),
            ],
          ),
        ),
    ];
  }
}

String _dyDuration(num minutes) {
  if (minutes > 0 && minutes < 1) return '<1 min';
  final n = minutes.round();
  return n < 60 ? '$n min' : '${n ~/ 60}h ${n % 60}m';
}

class _DailyBars extends StatelessWidget {
  const _DailyBars(
    this.values,
    this.index,
    this.color,
    this.select, {
    this.hourly = false,
  });
  final List<num?> values;
  final int index;
  final Color color;
  final ValueChanged<int>? select;
  final bool hourly;
  @override
  Widget build(BuildContext context) {
    final chart = SizedBox(
      height: hourly
          ? 78
          : select == null
          ? 32
          : 132,
      width: double.infinity,
      child: RepaintBoundary(
        child: TweenAnimationBuilder<double>(
          key: ValueKey((values.length, hourly)),
          duration:
              MediaQuery.disableAnimationsOf(context) ||
                  !TickerMode.valuesOf(context).enabled
              ? Duration.zero
              : _prefMotion(240),
          curve: Curves.easeOutCubic,
          tween: Tween(begin: 0, end: 1),
          builder: (context, progress, _) => CustomPaint(
            painter: _DailyBarsPainter(
              values,
              index,
              color,
              select != null || hourly,
              progress,
            ),
          ),
        ),
      ),
    );
    if (select == null && !hourly) return chart;
    return LayoutBuilder(
      builder: (c, box) {
        int at(double x) => (values.length * x / box.maxWidth).floor().clamp(
          0,
          values.length - 1,
        );
        if (hourly) {
          return SizedBox(
            height: 78,
            child: Stack(
              children: [
                chart,
                Positioned.fill(
                  child: Row(
                    children: [
                      for (final (i, n) in values.indexed)
                        Expanded(
                          child: Tooltip(
                            message:
                                '$i:00 · ${n == null ? 'No reading' : _dyDuration(n)}',
                            child: const SizedBox.expand(),
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          );
        }
        return Semantics(
          label: 'Day ${index + 1} of ${values.length}',
          onIncrease: index < values.length - 1
              ? () => select!(index + 1)
              : null,
          onDecrease: index > 0 ? () => select!(index - 1) : null,
          child: GestureDetector(
            key: const ValueKey('daily-trend'),
            behavior: HitTestBehavior.opaque,
            onTapDown: (e) => select!(at(e.localPosition.dx)),
            onHorizontalDragUpdate: (e) => select!(at(e.localPosition.dx)),
            child: chart,
          ),
        );
      },
    );
  }
}

class _DailyBarsPainter extends CustomPainter {
  const _DailyBarsPainter(
    this.values,
    this.index,
    this.color,
    this.grid,
    this.progress,
  );
  final double progress;
  final List<num?> values;
  final int index;
  final Color color;
  final bool grid;
  @override
  void paint(Canvas canvas, Size size) {
    if (values.isEmpty || size.isEmpty) return;
    final peak = values.whereType<num>().fold<double>(
      0,
      (a, b) => math.max(a, b.toDouble()),
    );
    final step = size.width / values.length;
    final w = math.min(step * .77, grid ? 32.0 : 10.0);
    final paint = Paint();
    if (grid) {
      paint.color = color.withValues(alpha: .16);
      for (int i = 0; i <= 3; i++) {
        final y = size.height * i / 3;
        canvas.drawLine(Offset(0, y), Offset(size.width, y), paint);
      }
    }
    for (final (i, n) in values.indexed) {
      final x = step * (i + .5);
      if (i == index && grid) {
        canvas.drawRect(
          Rect.fromLTWH(
            x - math.min(step, math.max(w, 4.0)) / 2,
            0,
            math.min(step, math.max(w, 4.0)),
            size.height,
          ),
          paint..color = color.withValues(alpha: .14),
        );
      }
      if (n == null) continue;
      final h = peak > 0
          ? math.max(2.0, n / peak * size.height * progress)
          : 2.0;
      final rect = Rect.fromLTWH(x - w / 2, size.height - h, w, h);
      paint.color = color.withValues(
        alpha: i == index || index == -1 ? 1 : .56,
      );
      canvas.drawRRect(
        RRect.fromRectAndRadius(rect, const Radius.circular(5)),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_DailyBarsPainter oldDelegate) =>
      oldDelegate.progress != progress ||
      oldDelegate.values.length != values.length ||
      values.asMap().entries.any((v) => v.value != oldDelegate.values[v.key]) ||
      oldDelegate.index != index ||
      oldDelegate.color != color ||
      oldDelegate.grid != grid;
}

Widget _deskWellbeing(List<Widget> primary, List<Widget> secondary) {
  Widget column(List<Widget> items) =>
      Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: items);
  return Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Expanded(flex: 57, child: column(primary)),
      const SizedBox(width: 22),
      Expanded(flex: 43, child: column(secondary)),
    ],
  );
}
