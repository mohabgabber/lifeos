part of 'main.dart';

const _dyKinds = {
  'sleep': ['Sleep', 'نوم'],
  'activity': ['Activity', 'نشاط'],
  'measurement': ['Measurement', 'قياس'],
  'appointment': ['Appointment', 'موعد'],
  'medication': ['Medication', 'دواء'],
  'training': ['Training plan', 'خطة التمرين'],
  'recipe': ['Recipe notes', 'ملاحظات وصفة'],
  'plan': ['Meal plan', 'خطة الوجبات'],
  'grocery': ['Groceries', 'المشتريات'],
  'coffee': ['Coffee', 'قهوة'],
  'task': ['Task', 'مهمة'],
  'event': ['Event', 'حدث'],
  'shift': ['Work shift', 'وردية'],
  'block': ['Time block', 'فترة زمنية'],
  'work': ['Work log', 'سجل عمل'],
  'timeline': ['Timeline', 'سجل الوقت'],
  'routine': ['Routine', 'روتين'],
  'thought': ['Distraction inbox', 'أفكار عابرة'],
  'reflection': ['Mood & energy', 'المزاج والطاقة'],
  'profile': ['Focus profile', 'نمط التركيز'],
  'rule': ['Focus rule', 'قاعدة تركيز'],
  'budget': ['App allowance', 'حد الاستخدام'],
  'classification': ['App category', 'تصنيف التطبيق'],
  'meditation': ['Meditation', 'التأمل'],
  'completion': ['Completion', 'الإنجاز'],
};
String _dyKind(String k) => _dyKinds[k]?[_arabic ? 1 : 0] ?? k;

class DailyStartConditions extends StatelessWidget {
  const DailyStartConditions({
    super.key,
    required this.routines,
    required this.settings,
    required this.arabic,
    required this.onChange,
  });
  final List<Json> routines;
  final Json settings;
  final bool arabic;
  final ValueChanged<Json> onChange;
  static bool requiresRoutine(Json values) =>
      values['focusWhen'] == 'Completion' ||
      (values['routineStatus'] ?? '') != '';
  static bool matches(Json row, Json values) =>
      row['id'] == values['focusRoutine'] &&
      row['version'].toString() == values['routineVersion'];
  @override
  Widget build(BuildContext context) {
    String t(String en, String ar) => arabic ? ar : en;
    final completion = settings['focusWhen'] == 'Completion';
    final need = requiresRoutine(settings);
    final selected = routines
        .where((row) => matches(row, settings))
        .firstOrNull;
    void patch(Json fields) => onChange({...fields, 'autoFocus': 'no'});
    return ExpansionTile(
      key: ValueKey("focus-condition-${settings['focusWhen']}"),
      initiallyExpanded: need || (settings['shiftWindow'] ?? '') != '',
      tilePadding: EdgeInsets.zero,
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      title: Text(t('Start conditions', 'شروط البدء')),
      children: [
        gap(),
        pick(
          {'shiftWindow': settings['shiftWindow'] ?? ''},
          'shiftWindow',
          t('Shift hours', 'ساعات العمل'),
          {
            '': t('Any time', 'أي وقت'),
            'during': t('Only during a shift', 'أثناء الوردية فقط'),
            'outside': t('Only outside shifts', 'خارج الورديات فقط'),
          },
          (v) => patch({'shiftWindow': v}),
          optional: true,
        ),
        if (!completion)
          pick(
            {'routineStatus': settings['routineStatus'] ?? ''},
            'routineStatus',
            t('Routine today', 'روتين اليوم'),
            {
              '': t('No requirement', 'بدون شرط'),
              'pending': t('Only if unfinished', 'فقط إذا لم يكتمل'),
              'done': t('Only if completed', 'فقط إذا اكتمل'),
            },
            (v) => patch({
              'routineStatus': v,
              'focusRoutine': '',
              'routineVersion': '',
            }),
            optional: true,
          ),
        if (need) ...[
          pick(
            {'focusRoutine': selected?['id'] ?? ''},
            'focusRoutine',
            t('Saved routine', 'روتين محفوظ'),
            {
              '': t('Choose a routine', 'اختر روتيناً'),
              for (final r in routines)
                r['id'] as String: r['data']['title'] as String,
            },
            (v) {
              final item = routines.where((r) => r['id'] == v).firstOrNull;
              patch({
                'focusRoutine': v,
                'routineVersion': item == null
                    ? ''
                    : item['version'].toString(),
              });
            },
            optional: true,
          ),
          if (routines.isEmpty)
            Text(
              t(
                'Save a routine with steps in Daily first.',
                'احفظ روتيناً بخطوات في يومي أولاً.',
              ),
            )
          else if (selected == null && (settings['focusRoutine'] ?? '') != '')
            Text(
              t(
                'Routine changed. Select it again to approve the new version.',
                'تغير الروتين. اختره مرة أخرى للموافقة على النسخة الجديدة.',
              ),
            ),
          Text(
            t(
              'Only completed runs of the selected version count. Manual notes and cancelled runs are ignored.',
              'تُحتسب مرات إكمال النسخة المحددة فقط. لا تُحتسب الملاحظات اليدوية أو المرات الملغاة.',
            ),
            style: muted,
          ),
        ],
        Text(
          t(
            'Checked at the trigger time. Changing a condition requires approval again.',
            'تُراجع الشروط وقت التشغيل. يتطلب تغيير أي شرط الموافقة مرة أخرى.',
          ),
          style: muted,
        ),
        gap(),
      ],
    );
  }
}

class DailyFocusExceptions extends StatelessWidget {
  const DailyFocusExceptions({
    super.key,
    required this.settings,
    required this.zone,
    required this.onChange,
    required this.arabic,
  });
  final Json settings;
  final bool arabic;
  final String zone;
  final ValueChanged<Json> onChange;
  @override
  Widget build(BuildContext context) {
    String t(String en, String ar) => arabic ? ar : en;
    final labels = arabic
        ? [
            'الإثنين',
            'الثلاثاء',
            'الأربعاء',
            'الخميس',
            'الجمعة',
            'السبت',
            'الأحد',
          ]
        : ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
    final String stored = settings['focusDays'] ?? '';
    final days = stored.isEmpty ? '1234567' : stored;
    final String pause = settings['pauseThrough'] ?? '';
    final skip = settings['skipBusy'] == 'yes';
    final custom = skip || pause.isNotEmpty || days.length < 7;
    return ExpansionTile(
      key: const PageStorageKey('focus-exceptions'),
      tilePadding: EdgeInsets.zero,
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      title: Text(t('Schedule exceptions', 'استثناءات الجدول')),
      subtitle: custom ? Text(t('Custom', 'مخصص')) : null,
      children: [
        Text(
          '${t("Allow automatic starts on these days only. Your repeat setting still applies.", "السماح بالتشغيل التلقائي في الأيام المحددة فقط مع مراعاة إعداد التكرار.")} · $zone',
        ),
        Wrap(
          spacing: 6,
          children: [
            for (final (i, label) in labels.indexed)
              Builder(
                builder: (_) {
                  final key = '${i + 1}', chosen = days.contains(key);
                  return FilterChip(
                    showCheckmark: false,
                    label: Text(label),
                    selected: chosen,
                    onSelected: chosen && days.length == 1
                        ? null
                        : (v) {
                            final updated = v
                                ? ((days + key).split('')..sort()).join()
                                : days.replaceAll(key, '');
                            onChange({'focusDays': updated});
                          },
                  );
                },
              ),
          ],
        ),
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          value: skip,
          title: Text(
            t(
              'Skip if my event or appointment overlaps',
              'التخطي عند التعارض مع حدث أو موعد لي',
            ),
          ),
          onChanged: (v) => onChange({'skipBusy': v == true ? 'yes' : 'no'}),
        ),
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            t(
              'Pause automatic starts through',
              'إيقاف التشغيل التلقائي حتى نهاية يوم',
            ),
          ),
          subtitle: Text(pause.isEmpty ? t('No pause', 'دون إيقاف') : pause),
          trailing: pause.isEmpty
              ? const Icon(Icons.event_outlined)
              : IconButton(
                  tooltip: t('Clear date', 'مسح التاريخ'),
                  onPressed: () => onChange({'pauseThrough': ''}),
                  icon: const Icon(Icons.close),
                ),
          onTap: () async {
            final initial = DateTime.tryParse(pause);
            final date = await showDatePicker(
              context: context,
              firstDate: DateTime(1900),
              lastDate: DateTime(2199, 12, 31),
              initialDate:
                  initial != null &&
                      initial.year >= 1900 &&
                      initial.year <= 2199
                  ? initial
                  : DateTime.now(),
            );
            if (context.mounted && date != null) {
              onChange({'pauseThrough': _healthDate(date)});
            }
          },
        ),
        if (custom)
          TextButton(
            onPressed: () => onChange({
              'focusDays': '',
              'skipBusy': 'no',
              'pauseThrough': '',
            }),
            child: Text(t('Clear exceptions', 'مسح الاستثناءات')),
          ),
        Text(
          t(
            'Manual starts stay available. Skipped starts appear in Timer history.',
            'يمكنك التشغيل يدوياً. تظهر مرات التخطي في سجل المؤقت.',
          ),
        ),
        const SizedBox(height: 10),
      ],
    );
  }
}

extension _DailyTools on _DailyState {
  Future<void> editor(String k, {Json? row, Json? preset, DateTime? at}) async {
    final timed = [
      ..._dailyPlans,
      'work',
      'timeline',
      'activity',
      'sleep',
      'meditation',
      'profile',
      'rule',
    ].contains(k);
    final Json v = {
      ...draft(k, start: at?.millisecondsSinceEpoch, minutes: timed ? 30 : 0),
      ...?row?['data'] as Json?,
      ...?preset,
    };
    final Json fields = {
      ...v,
      ...?v['values'] as Json?,
      'steps': (v['steps'] as List? ?? []).join('\n'),
    };
    final Json settings = {...?v['options'] as Json?};
    if (['profile', 'rule'].contains(k)) {
      settings['focusWhen'] ??= 'Manual';
    }
    List<Json> availableRoutines() => items
        .where(
          (x) =>
              x['kind'] == 'routine' &&
              x['owned'] == true &&
              x['data']['done'] != true &&
              (x['data']['steps'] as List?)?.isNotEmpty == true,
        )
        .toList();
    final lines = _draftSteps(v);
    final numeric = <String>{};
    final schedule = _dailyPlans.contains(k) || k == 'rule' || k == 'profile';
    final canShare = k == 'event' && v['source'] == 'manual';
    Future<void> stamp(String key, VoidCallback refresh) async {
      final base = _dyDate(v[key]);
      final date = await showDatePicker(
        context: context,
        firstDate: DateTime(1900),
        lastDate: DateTime(2199),
        initialDate: base,
      );
      if (date == null || !active || !mounted) return;
      final time = await showTimePicker(
        context: context,
        initialTime: TimeOfDay.fromDateTime(base),
      );
      if (time == null) return;
      final next = DateTime(
        date.year,
        date.month,
        date.day,
        time.hour,
        time.minute,
      ).millisecondsSinceEpoch;
      if (key == 'start') {
        v['end'] = next + v['end'] - v['start'];
        v['zone'] = zone;
      }
      v[key] = next;
      refresh();
    }

    Widget amount(String key, String label) {
      numeric.add(key);
      return input(fields, key, label, numeric: true, optional: true);
    }

    await privateSheet(
      context,
      _dyKind(k),
      (refresh) => [
        input(
          fields,
          'title',
          ['budget', 'classification'].contains(k)
              ? t('Android package name', 'اسم حزمة التطبيق')
              : t('Name', 'الاسم'),
          optional: !['budget', 'classification'].contains(k),
        ),
        for (final n in ['start', if (timed) 'end'])
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              n == 'start' ? t('Start', 'البداية') : t('End', 'النهاية'),
            ),
            subtitle: Text(
              DateFormat('EEE d MMM y · HH:mm').format(_dyDate(v[n])),
            ),
            trailing: const Icon(Icons.edit_calendar),
            onTap: () => stamp(n, refresh),
          ),
        if (k != 'reflection')
          input(fields, 'category', t('Category', 'الفئة'), optional: true),
        if (schedule) ...[
          pick(
            fields,
            'repeat',
            t('Repeat', 'التكرار'),
            {
              for (final n in [
                'none',
                'daily',
                'weekdays',
                'weekends',
                'weekly',
                'monthly',
                'yearly',
              ])
                n: _healthLabel(n),
            },
            (_) => refresh(),
            optional: true,
          ),
          if (v['shared'] != true)
            input(
              settings,
              'calendar',
              t('Calendar', 'التقويم'),
              optional: true,
            ),
          ExpansionTile(
            title: Text(
              t('Timing, color and priority', 'الوقت واللون والأولوية'),
            ),
            children: [
              pick(
                fields,
                'priority',
                t('Priority', 'الأولوية'),
                {
                  for (final n in ['Low', 'Normal', 'High', 'Urgent']) n: n,
                },
                (_) => refresh(),
                optional: true,
              ),
              for (final n in ['reminder', 'before', 'after'])
                input(
                  fields,
                  n,
                  {
                    'reminder': t('Remind before · min', 'التذكير قبل · دقائق'),
                    'before': t('Preparation · min', 'التحضير · دقائق'),
                    'after': t('Travel · min', 'التنقل · دقائق'),
                  }[n]!,
                  numeric: true,
                  optional: true,
                ),
              Wrap(
                children: [
                  for (final n in [
                    '#8ce5c4',
                    '#bda2ff',
                    '#ffae78',
                    '#74baff',
                    '#f7a3be',
                  ])
                    IconButton(
                      onPressed: () {
                        v['color'] = n;
                        refresh();
                      },
                      icon: Icon(
                        v['color'] == n ? Icons.check_circle : Icons.circle,
                        color: Color(
                          0xff000000 | int.parse(n.substring(1), radix: 16),
                        ),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ],
        if (canShare)
          SwitchListTile(
            value: v['shared'] == true,
            onChanged: (on) {
              v['shared'] = on;
              refresh();
            },
            title: Text(
              t(
                'Share this entire event with the household',
                'مشاركة الموعد كاملاً مع الأسرة',
              ),
            ),
          ),
        if (['measurement', 'budget', 'coffee'].contains(k)) ...[
          input(
            fields,
            'value',
            k == 'budget'
                ? t('Daily allowance in minutes', 'الحد اليومي بالدقائق')
                : t('Amount', 'القيمة'),
            numeric: true,
          ),
          if (k == 'measurement')
            input(fields, 'unit', t('Unit', 'الوحدة'), optional: true),
        ],
        if (['work', 'task', 'block'].contains(k)) ...[
          input(settings, 'project', t('Project', 'المشروع'), optional: true),
          input(settings, 'objective', t('Objective', 'الهدف'), optional: true),
          amount('expected', t('Expected minutes', 'دقائق متوقعة')),
          amount('interruptions', t('Interruptions', 'المقاطعات')),
          amount('breaks', t('Break minutes', 'دقائق الراحة')),
        ],
        if (k == 'reflection') ...[
          for (final n in ['mood', 'energy', 'stress', 'motivation'])
            Builder(
              builder: (_) {
                numeric.add(n);
                fields[n] = fields[n]?.toString();
                return pick(
                  fields,
                  n,
                  _healthLabel(n),
                  {for (int i = 1; i <= 5; i++) '$i': '$i'},
                  (_) => refresh(),
                  optional: true,
                );
              },
            ),
          input(
            settings,
            'tags',
            t('Emotional tags', 'المشاعر'),
            optional: true,
          ),
        ],
        if (['rule', 'profile'].contains(k)) ...[
          pick(
            settings,
            'focusWhen',
            t('Start the focus timer', 'بدء مؤقت التركيز'),
            {
              'Manual': t('Only when I start it', 'يدوياً فقط'),
              'Scheduled': t('At the scheduled time', 'في الموعد المحدد'),
              'Work': t('When a shift starts', 'عند بداية الوردية'),
              'Completion': t('When a routine finishes', 'عند اكتمال روتين'),
              'Routine': t('At a linked routine step', 'عند خطوة روتين مرتبطة'),
              'After work': t('When a shift ends', 'عند انتهاء الوردية'),
            },
            (_) {
              settings.addAll({
                'autoFocus': 'no',
                'routineStatus': '',
                'focusRoutine': '',
                'routineVersion': '',
              });
              refresh();
            },
          ),
          if (settings['focusWhen'] != 'Manual') ...[
            DailyStartConditions(
              settings: settings,
              routines: availableRoutines(),
              arabic: _arabic,
              onChange: (patch) {
                settings.addAll(patch);
                refresh();
              },
            ),
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                t(
                  'Approve automatic timer starts',
                  'الموافقة على بدء المؤقت تلقائياً',
                ),
              ),
              value: settings['autoFocus'] == 'yes',
              onChanged: (v) {
                settings['autoFocus'] = v == true ? 'yes' : 'no';
                refresh();
              },
            ),
            DailyFocusExceptions(
              settings: settings,
              zone: v['zone'] ?? zone,
              arabic: _arabic,
              onChange: (patch) {
                settings.addAll({...patch, 'autoFocus': 'no'});
                refresh();
              },
            ),
            Text(
              settings['focusWhen'] == 'Routine'
                  ? t(
                      'Choose this profile in a required focus step. Start and end set its duration. Join in Daily to track time.',
                      'اختر الملف في خطوة تركيز إلزامية. تحدد البداية والنهاية المدة. انضم في الذهن.',
                    )
                  : t(
                      'Start and end set the duration. Repeat sets eligible days. Join to count the remaining minutes. Music and phone restrictions stay manual.',
                      'تحدد البداية والنهاية المدة والتكرار يحدد الأيام. انضم لحساب الدقائق المتبقية. تشغيل الموسيقى وقيود الهاتف يدوي.',
                    ),
              style: muted,
            ),
            if (_startBlocked(opts, 'focus', settings['focusWhen']))
              Text(
                t(
                  'This trigger is paused in Custom automation.',
                  'هذا المشغّل متوقف في إعدادات الأتمتة المخصصة.',
                ),
                style: muted,
              ),
            if (!['Proactive', 'Custom'].contains(opts['mode']))
              Text(
                t(
                  'Paused until you choose Proactive or Custom in Customize Daily.',
                  'متوقف حتى تختار الوضع الاستباقي أو المخصص في إعدادات يومي.',
                ),
                style: muted,
              ),
            gap(),
          ],
          if (row != null)
            for (final log in items.where(
              (x) =>
                  x['kind'] == 'focus-log' &&
                  x['data']['options']?['profile'] == row['id'],
            ))
              ExpansionTile(
                title: Text(t('Timer history', 'سجل المؤقت')),
                children: [
                  for (final step in log['data']['steps'] as List)
                    Padding(
                      padding: const EdgeInsets.all(8),
                      child: Text(step),
                    ),
                ],
              ),
          pick(
            settings,
            'strength',
            t('Strength', 'المستوى'),
            {
              for (final n in ['Gentle', 'Strict', 'Deep focus']) n: n,
            },
            (_) => refresh(),
            optional: true,
          ),
          CheckboxListTile(
            title: Text(_t('Pause before opening other LifeOS apps')),
            value: settings['appPause'] == 'yes',
            onChanged: (value) {
              settings['appPause'] = value == true ? 'yes' : 'no';
              refresh();
            },
          ),
          if (settings['appPause'] == 'yes') ...[
            Text(_t('Allowed LifeOS apps'), style: labelStyle),
            Text(
              _t(
                'Daily and Settings are always available. This applies on the phone where you start or join, until the app closes.',
              ),
              style: muted,
            ),
            Wrap(
              spacing: 8,
              children: [
                for (final id in _apps(const {}).where((id) => id != 'daily'))
                  FilterChip(
                    label: Text(_t(_appLabels[id]!)),
                    selected: _allowedApps(settings).contains(id),
                    onSelected: (value) {
                      final activeApps = _allowedApps(settings);
                      if (value) {
                        activeApps.add(id);
                      } else {
                        activeApps.remove(id);
                      }
                      settings['modules'] = activeApps.join(',');
                      refresh();
                    },
                  ),
              ],
            ),
          ],
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: Text(t('Android app rules', 'قواعد تطبيقات أندرويد')),
            children: [
              for (final n in ['allowed', 'blocked', 'except'])
                input(
                  settings,
                  n,
                  {
                    'allowed': 'Allowed packages',
                    'blocked': 'Restricted packages',
                    'except': 'Exceptions',
                  }[n]!,
                  optional: true,
                ),
            ],
          ),
          input(settings, 'message', t('Reminder', 'تذكير'), optional: true),
          ListTile(
            leading: const Icon(Icons.library_music_outlined),
            title: Text(
              settings['music'] ?? t('Choose music', 'اختر الموسيقى'),
            ),
            onTap: () => run(() async {
              final selected = await chooseFocusMusic(context, api);
              if (selected != null) {
                settings.remove('joinMusic');
                if (selected.isEmpty) {
                  settings.remove('music');
                  settings.remove('musicId');
                } else {
                  settings['music'] = selected['name'];
                  settings['musicId'] = selected['id'];
                }
                refresh();
              }
            }),
            trailing: settings['musicId'] == null
                ? null
                : IconButton(
                    icon: const Icon(Icons.clear),
                    onPressed: () {
                      settings.remove('music');
                      settings.remove('musicId');
                      settings.remove('joinMusic');
                      refresh();
                    },
                  ),
          ),
          if (settings['autoFocus'] == 'yes' && settings['musicId'] != null)
            CheckboxListTile(
              title: Text(_t('Play music when I join')),
              value: settings['joinMusic'] == 'yes',
              onChanged: (value) {
                settings['joinMusic'] = value == true ? 'yes' : 'no';
                refresh();
              },
            ),
          amount(
            'delay',
            t('Delay before continuing · seconds', 'مهلة قبل المتابعة · ثوان'),
          ),
          amount('break', t('Break · minutes', 'استراحة · دقائق')),
          if (k == 'rule')
            CheckboxListTile(
              title: Text(
                t(
                  'Approve this rule. Start device reminders separately.',
                  'أوافق على القاعدة. يبدأ التنبيه يدويا.',
                ),
              ),
              value: settings['approved'] == 'yes',
              onChanged: (on) {
                settings['approved'] = on == true ? 'yes' : 'no';
                refresh();
              },
            ),
        ],
        if (k == 'recipe') ...[
          amount('prep', 'Prep · min'),
          amount('servings', 'Servings'),
          amount('cost', 'Ingredient cost'),
          input(settings, 'collection', 'Collection', optional: true),
          ...recipeControls(fields, settings, refresh),
        ],
        if (k == 'routine')
          pick(
            settings,
            'trigger',
            t('Trigger', 'التشغيل'),
            {
              'Manual': t('Manual', 'يدوي'),
              'Scheduled': t('Scheduled', 'حسب الموعد'),
              'Wake': t('After sleep sync', 'بعد مزامنة النوم'),
              'Work': t('Shift starts', 'بداية الوردية'),
              'After work': t('Shift ends', 'نهاية الوردية'),
              if (['Evening', 'Bedtime'].contains(settings['trigger']))
                settings['trigger'] as String: settings['trigger'] as String,
            },
            (_) {
              settings['autoStart'] = 'no';
              refresh();
            },
            optional: true,
          ),
        if (k == 'routine') ...arrangeSteps(lines, settings, fields, refresh),
        if (['task', 'grocery', 'training', 'recipe'].contains(k))
          input(
            fields,
            'steps',
            t('Steps, one per line', 'خطوة في كل سطر'),
            lines: 4,
            optional: true,
          ),
        if (v['source'] != 'manual') ...[
          Text('${v["source"]} · ${v["confidence"] ?? ""}'),
          for (final e in ((v['values'] ?? {}) as Json).entries)
            Text('${e.key} · ${_healthValue(e.value)}'),
        ],
        input(fields, 'note', t('Notes', 'ملاحظات'), lines: 3, optional: true),
        if (row != null) ...[
          if (['timeline', 'work'].contains(k) &&
              v['end'] - v['start'] > 120000)
            TextButton(
              onPressed: () => run(() async {
                final n = (v['start'] + v['end']) ~/ 2;
                await write([
                  change({...v, 'end': n}, row),
                  change({...v, 'start': n, 'source': 'manual'}),
                ]);
                if (mounted && active) Navigator.pop(context);
              }),
              child: Text(t('Split in half', 'تقسيم إلى نصفين')),
            ),
          TextButton(
            onPressed: () => run(() async {
              if (!await confirm(
                context,
                t('Delete entry?', 'حذف السجل؟'),
                v['title'],
                proceed: _t('Delete'),
              )) {
                return;
              }
              await write([
                {
                  'token': requestKey(),
                  'id': row['id'],
                  'version': row['version'],
                  'remove': true,
                },
              ]);
              if (mounted && active) Navigator.pop(context);
            }),
            child: Text(_t('Delete')),
          ),
        ],
      ],
      () async {
        if (k == 'rule' && settings['approved'] != 'yes') {
          throw ApiFailure(
            t('Approve the rule before saving.', 'وافق على القاعدة أولا.'),
          );
        }
        if (settings['autoFocus'] == 'yes') {
          if (DailyStartConditions.requiresRoutine(settings) &&
              !availableRoutines().any(
                (r) => DailyStartConditions.matches(r, settings),
              )) {
            throw ApiFailure(
              t(
                'Choose a current saved routine first.',
                'اختر روتيناً محفوظاً حديثاً أولاً.',
              ),
            );
          }
          v['start'] = v['start'] ~/ 60000 * 60000;
          v['end'] = v['end'] ~/ 60000 * 60000;
          final duration = v['end'] - v['start'];
          if (duration < 60000 ||
              duration > 180 * 60000 ||
              utf8.encode(fields['title'] ?? '').length > 250 ||
              number(fields['break']) > 90 ||
              number(fields['break']) != number(fields['break']).toInt()) {
            throw const ApiFailure(
              'Use a short title and a duration of 1 to 180 whole minutes.',
            );
          }
        }
        if (timed &&
            (v['end'] < v['start'] ||
                k != 'routine' && v['end'] == v['start'])) {
          throw ApiFailure(t('Check the end time', 'تحقق من وقت النهاية'));
        }
        for (final n in [
          'title',
          'category',
          'note',
          'unit',
          'repeat',
          'priority',
        ]) {
          v[n] = (fields[n] ?? '').toString().trim();
        }
        if (v['title'] == '') v['title'] = fields['presetName'] ?? _dyKind(k);
        if (k == 'measurement' && v['category'] == '') {
          v['category'] = v['title'];
        }
        if (k == 'budget') {
          final n = number(v['value']);
          if (!n.isFinite || n < 1 || n > 1440 || n != n.round()) {
            throw ApiFailure(
              t(
                'Choose one to 1440 whole minutes per day.',
                'اختر عدداً صحيحاً بين ١ و١٤٤٠ دقيقة في اليوم.',
              ),
            );
          }
          v['unit'] = 'min';
        }
        if (k == 'coffee') v['unit'] = 'mg';
        if (v['shared'] != true && schedule && v['repeat'] != '') {
          settings['weekend'] = opts['weekend'] ?? 'sat-sun';
        }
        v['options'] = v['shared'] == true ? {} : settings;
        v['value'] = number(fields['value']);
        v['steps'] = fields['steps']
            .toString()
            .split('\n')
            .where((s) => s.trim().isNotEmpty)
            .toList();
        if (k == 'routine') {
          if (![
            'Scheduled',
            'Wake',
            'Work',
            'After work',
          ].contains(settings['trigger'])) {
            settings['autoStart'] = 'no';
          }
          if (lines.isEmpty && settings['autoStart'] == 'yes') {
            throw ApiFailure(t('Add a step first.', 'أضف خطوة أولاً.'));
          }
          for (final line in lines) {
            final ref = line['profileChoice'];
            if (line['action'] == 'focus' &&
                ref != null &&
                ref != 'manual' &&
                !items.any(
                  (p) =>
                      "${p['id']}:${p['version']}" == ref &&
                      p['data']['options']?['focusWhen'] == 'Routine' &&
                      p['data']['options']?['autoFocus'] == 'yes' &&
                      p['data']['done'] != true,
                )) {
              throw ApiFailure(
                t(
                  "Choose the current profile or switch to manual start.",
                  "اختر الملف الحالي أو التشغيل اليدوي.",
                ),
              );
            }
          }
          v['steps'] = [for (final line in lines) line['name']];
          v['flow'] = [
            for (final line in lines)
              {
                'seconds': int.parse(line['seconds']),
                'action': line['action'],
                'optional': line['optional'],
                if (line['action'] == 'focus' &&
                    line['optional'] != true &&
                    line['profileChoice'] != null &&
                    line['profileChoice'] != 'manual') ...{
                  if (line['advance'] == true) 'advance': true,
                  'profile': (line['profileChoice'] as String).split(':').first,
                  'revision': int.parse(
                    (line['profileChoice'] as String).split(':').last,
                  ),
                },
              },
          ];
        }
        v['values'] = {
          ...?v['values'] as Json?,
          for (final n in numeric)
            if (fields[n] != null) n: number(fields[n]),
        };
        for (final n in ['before', 'after', 'reminder']) {
          v[n] = number(fields[n]).toInt();
        }
        if (!timed) v['end'] = v['start'];
        if (k == 'reflection' &&
            ![
              'energy',
              'mood',
              'stress',
              'motivation',
            ].any((n) => number(v['values'][n]) > 0) &&
            (v['note'] ?? '').toString().trim().isEmpty &&
            (settings['tags'] ?? '').toString().trim().isEmpty) {
          throw ApiFailure(
            t(
              'Choose a value, tag or note.',
              'اختر قيمة أو أضف وسماً أو ملاحظة.',
            ),
          );
        }
        await write([change(v, row)]);
      },
    );
  }

  Future<void> cardMenu(String name) async {
    final cards = _dyLayout(opts['layout'], _dailyCards.keys);
    final i = cards.indexOf(name);
    void update(String k, String n) {
      Navigator.pop(context);
      unawaited(run(() => option(k, n)));
    }

    await privateSheet(
      context,
      _dy(name),
      (_) => [
        for (final n in [-1, 1])
          if (i + n >= 0 && i + n < cards.length)
            ListTile(
              leading: Icon(n < 0 ? Icons.arrow_upward : Icons.arrow_downward),
              title: Text(
                n < 0
                    ? t('Move up', 'تحريك للأعلى')
                    : t('Move down', 'تحريك للأسفل'),
              ),
              onTap: () {
                cards.removeAt(i);
                cards.insert(i + n, name);
                update('layout', cards.join('|'));
              },
            ),
        if (i < 2)
          ListTile(
            title: Text(t('Resize', 'تغيير الحجم')),
            leading: const Icon(Icons.aspect_ratio),
            onTap: () => update(
              'wide/$name',
              opts['wide/$name'] == 'yes' ? 'no' : 'yes',
            ),
          ),
        ListTile(
          title: Text(t('Hide', 'إخفاء')),
          leading: const Icon(Icons.visibility_off_outlined),
          onTap: () {
            cards.remove(name);
            update('layout', cards.join('|'));
          },
        ),
      ],
      null,
    );
  }

  Future<void> customize() async {
    final Json o = {
      'mode': 'Assisted',
      'density': 'comfortable',
      'theme': 'system',
      'weekend': 'sat-sun',
      'retention': 'Keep',
      'patternDays': '5',
      ...opts,
    };
    final Json n = {'waterQuick': 250, ...?config['values'] as Json?};
    final cards = _dyLayout(o['layout'], _dailyCards.keys),
        tabs = _dyLayout(o['tabs'], _dailyTabs.keys, all: true);
    bool restore = false;
    await privateSheet(
      context,
      _dy('Customize'),
      (refresh) => [
        for (final pair in {
          'mode': ['Passive', 'Assisted', 'Proactive', 'Custom'],
          'theme': ['system', 'dark', 'light', 'AMOLED'],
          'density': ['compact', 'comfortable'],
          'weekend': ['sat-sun', 'fri-sat'],
          'retention': ['Keep', '30', '90', '180', '365'],
        }.entries)
          pick(o, pair.key, _dailyLabel(pair.key), {
            for (final s in pair.value) s: _dailyLabel(s),
          }, (_) => refresh()),
        Text(_dailyLabel('help/${o["mode"]}'), style: muted),
        if (o['mode'] == 'Custom')
          ExpansionTile(
            key: const ValueKey('customAutomation'),
            initiallyExpanded: true,
            title: Text(t('Custom automation', 'إعدادات الأتمتة المخصصة')),
            children: [
              for (final group in _dailyAutomations) ...[
                Align(
                  alignment: AlignmentDirectional.centerStart,
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
                    child: Text(t(group.$1, group.$2), style: labelStyle),
                  ),
                ),
                for (final (key, en, ar) in group.$3)
                  SwitchListTile.adaptive(
                    key: ValueKey('auto/$key'),
                    title: Text(t(en, ar)),
                    value: o['auto/$key'] != 'no',
                    onChanged: (v) {
                      o['auto/$key'] = v ? 'yes' : 'no';
                      refresh();
                    },
                  ),
              ],
              Text(
                t(
                  'Quiet periods use the permissions and times you set on this phone.',
                  'تستخدم فترات الهدوء الأذونات والأوقات التي حددتها على هذا الهاتف.',
                ),
                style: muted,
              ),
            ],
          ),

        ExpansionTile(
          title: Text(t('Bottom bar order', 'ترتيب الشريط السفلي')),
          children: [
            for (final key in tabs)
              ListTile(
                title: Text(_dy(key)),
                leading: Icon(_dailyTabs[key]),
                trailing: IconButton(
                  onPressed: tabs.first == key
                      ? null
                      : () {
                          final i = tabs.indexOf(key);
                          tabs.remove(key);
                          tabs.insert(i - 1, key);
                          refresh();
                        },
                  icon: const Icon(Icons.arrow_upward),
                ),
              ),
          ],
        ),
        ExpansionTile(
          title: Text(t('Dashboard', 'لوحة اليوم')),
          children: [
            for (final k in ['Work & focus', 'Screen time', 'Up next', 'Goals'])
              CheckboxListTile(
                value: cards.contains(k),
                title: Text(_dy(k)),
                onChanged: (on) {
                  if (on == true) {
                    cards.add(k);
                  } else {
                    cards.remove(k);
                  }
                  refresh();
                },
              ),
          ],
        ),
        ExpansionTile(
          title: Text(_dy('Goals')),
          children: [
            for (final key in const ["screen", "work", "focus"])
              input(n, key, _dailyLabel(key), numeric: true, optional: true),
          ],
        ),
        ExpansionTile(
          title: Text(t('Schedule suggestions', 'اقتراحات الجدول')),
          children: [
            SwitchListTile(
              title: Text(
                t(
                  'Suggest schedules from recurring activities',
                  'اقتراح مواعيد بناءً على الأنشطة المتكررة',
                ),
              ),
              value: o['suggestSchedules'] != 'no',
              onChanged: (v) {
                o['suggestSchedules'] = v ? 'yes' : 'no';
                refresh();
              },
            ),
            if (o['suggestSchedules'] != 'no')
              pick(
                o,
                'patternDays',
                t('Minimum matching days', 'أقل عدد من الأيام المتشابهة'),
                {
                  for (final n in ['5', '7', '10', '14']) n: n,
                },
                (_) => refresh(),
              ),
            Text(
              t(
                'Up to 28 full days. At least 70% of recorded days must match within 30 minutes of the median. Passive mode hides suggestions.',
                'حتى ٢٨ يوماً كاملاً. يجب أن تكون ٧٠٪ من أوقات البدء ضمن نصف ساعة من الوقت الوسيط. الوضع السلبي يخفي الاقتراحات.',
              ),
            ),
          ],
        ),
        for (final k in ['dailySummary', 'weeklySummary'])
          SwitchListTile(
            value: o[k] == 'yes',
            onChanged: (v) {
              o[k] = v ? 'yes' : 'no';
              refresh();
            },
            title: Text(
              k == 'dailySummary'
                  ? t('Daily summary', 'ملخص يومي')
                  : t('Weekly review', 'مراجعة أسبوعية'),
            ),
          ),
        if ((config['steps'] ?? []).isNotEmpty)
          CheckboxListTile(
            value: restore,
            onChanged: (v) {
              restore = v == true;
              refresh();
            },
            title: Text(
              t('Restore disabled suggestions', 'إعادة الاقتراحات المعطلة'),
            ),
          ),
        ListTile(
          title: Text(t('Export unlocked records', 'تصدير السجلات المفتوحة')),
          leading: const Icon(Icons.save_alt),
          onTap: () => run(() async {
            if (!await confirm(
              context,
              t('Export private data?', 'تصدير البيانات الخاصة؟'),
              t(
                'Anyone with the file can read it.',
                'يمكن لأي شخص لديه الملف قراءته.',
              ),
              proceed: t('Save copy', 'حفظ نسخة'),
            )) {
              return;
            }
            final result = await room.call('export', params);
            if (active) {
              await FilePicker.saveFile(
                fileName: 'daily-private.json',
                bytes: utf8.encode(jsonEncode(result)),
              );
            }
          }),
        ),
        ListTile(
          leading: const Icon(Icons.delete_outline),
          title: Text(t('Erase Daily records', 'حذف بيانات يومي')),
          onTap: pending.isNotEmpty
              ? null
              : () => run(() async {
                  if (!await confirm(
                    context,
                    t(
                      'Permanently delete Daily records?',
                      'حذف سجلات يومي نهائيًا؟',
                    ),
                    t(
                      'Existing health, focus and protected journal history will be retained. Device sources will turn off on this phone.',
                      'ستبقى سجلات الجسم والذهن واليوميات المحمية الأصلية. ستتوقف مصادر البيانات على هذا الهاتف.',
                    ),
                    proceed: t('Erase', 'حذف'),
                  )) {
                    return;
                  }
                  await room.call('purge', {...params, 'confirm': true});
                  await _dailyNative.invokeMethod<void>('reset');
                  if (mounted && active) Navigator.pop(context);
                  await load();
                }),
        ),
      ],
      () async {
        o['layout'] = cards.join('|');
        o['tabs'] = tabs.join('|');
        final values = {
          for (final e in n.entries)
            if (e.value.toString().isNotEmpty) e.key: number(e.value),
        };
        if (values.values.any((x) => x < 0) || number(values['sleep']) > 24) {
          throw ApiFailure(t('Check your goals', 'تحقق من الأهداف'));
        }
        await saveSettings({
          ...config,
          'options': o,
          'values': values,
          if (restore) 'steps': [],
        });
      },
    );
  }

  Future<void> boundaries() async {
    if (active) select('Limits');
  }

  Future<void> sources() async {
    if (windowsClient) {
      final counter = _header(context)?.pc;
      if (counter == null) return;
      await counter.settings(context, room, owner, zone);
      if (active) await run(load);
      return;
    }
    final help = {
      'training': [
        t('Health Connect · activity', 'Health Connect · النشاط'),
        t(
          'Steps, distance, active calories, floors and exercise.',
          'الخطوات والمسافة والسعرات المحروقة أثناء النشاط والطوابق والتمارين.',
        ),
      ],
      'rest': [
        t('Health Connect · sleep', 'Health Connect · النوم'),
        t(
          'Sleep sessions and recorded stages from authorized devices.',
          'فترات النوم ومراحله المسجلة على الأجهزة التي سمحت بها.',
        ),
      ],
      'recovery': [
        'Health Connect · recovery',
        'Resting pulse, breathing rate and heart rate variability. Only when recorded by your device.',
      ],
      'vitals': [
        t('Health Connect · measurements', 'Health Connect · القياسات'),
        t(
          'Heart rate, oxygen, height, weight and body composition where available.',
          'معدل نبض القلب والأكسجين والطول والوزن وتكوين الجسم عند توفرها.',
        ),
      ],
      'sleep': [
        'Google Sleep API',
        t(
          'Uses physical activity permission. Stores estimated sleep intervals.',
          'يستخدم إذن النشاط البدني ويحفظ فترات النوم المقدرة.',
        ),
      ],
      'movement': [
        t('Activity recognition', 'التعرّف على النشاط'),
        t(
          'Walking, cycling, running and stationary intervals. No GPS.',
          'فترات المشي وركوب الدراجات والجري والسكون دون تحديد الموقع.',
        ),
      ],
      'usage': [
        t('Phone usage', 'استخدام الهاتف'),
        t(
          'Android usage access. Uploads hourly screen time and per-app totals, without content.',
          'يحتاج إذن إحصاءات الاستخدام. يرفع وقت الشاشة لكل ساعة وإجمالي وقت كل تطبيق دون المحتوى.',
        ),
      ],
      'during': [
        t('Screen time during plans', 'وقت الشاشة خلال المواعيد'),
        t(
          'Requires Phone usage. Syncs minutes for private appointments, shifts and events categorized as Meeting or Work. Starts now.',
          'يتطلب إحصاءات الاستخدام. مزامنة دقائق الشاشة للمواعيد والورديات والاجتماعات الخاصة من الآن.',
        ),
      ],
      'fallback': [
        t('Sleep fallback', 'تقدير النوم عند غياب السجلات'),
        t(
          'Requires usage access, a charging sample and an alarm near wake-up. Produces low confidence estimates.',
          'يتطلب إذن إحصاءات الاستخدام وقراءة لحالة الشحن ومنبهًا قرب الاستيقاظ. دقة التقدير منخفضة.',
        ),
      ],
      'calendar': [
        t('Android calendar', 'تقويم أندرويد'),
        t(
          'Private copies of event names and times for the next 30 days.',
          'يحفظ نسخًا خاصة من أسماء الأحداث ومواعيدها خلال الثلاثين يومًا المقبلة.',
        ),
      ],
    };
    if (!active) return;
    await run(() async {
      deviceStatus = await native('status');
      if (!active || !mounted) return;
      bool working = false;
      String issue = '';
      final counter = _activityKey(api, room.grant['member']);
      final phone =
          await LedgerApi.storage.read(key: 'steps/$counter') == 'phone';
      if (!active || !mounted) return;
      final canSync =
          data['grants']?['health']?['widgetAllowed'] == true &&
          api.deviceTimeout < 0;
      List<String> chosen() => [
        for (final k in help.keys)
          if (k != 'during' && deviceStatus[k] == true) k,
        if (phone) 'phone',
      ];
      const hc = {'rest', 'training', 'vitals', 'recovery'};
      bool needsConnect() => chosen().any(hc.contains);
      String statusText() {
        if (!canSync) {
          return 'Background sync pauses when Daily, Body or the device lock requires authentication.';
        }
        if (chosen().isEmpty) {
          return 'Choose a source below to start automatic imports.';
        }
        if (deviceStatus['syncState'] == 'access') {
          return 'Access changed. Review your sources and turn sync on again.';
        }
        if (deviceStatus['automatic'] != true) {
          return 'Sync selected sources while LifeOS is closed. Android schedules checks about every 20 minutes. ';
        }
        final last = deviceStatus['lastSync'] as int? ?? 0;
        final detail = switch (deviceStatus['syncState']) {
          'limited' =>
            'Some sources are unavailable. Review Android permissions.',
          'retry' => 'Waiting to retry. Your phone keeps recent readings.',
          'queued' => 'Waiting for Android and a connection.',
          _ => 'Automatic imports are on.',
        };
        if (last == 0) return detail;
        final at = DateTime.fromMillisecondsSinceEpoch(last);
        final format = MaterialLocalizations.of(context);
        return '$detail Last sync ${format.formatShortDate(at)} at ${format.formatTimeOfDay(TimeOfDay.fromDateTime(at))}.';
      }

      Future<void> configure(bool enable, {bool ask = false}) async {
        if (!active) return;
        deviceStatus = await native('automatic', {'on': false});
        if (!active) return;
        if (enable &&
            canSync &&
            needsConnect() &&
            deviceStatus['background'] != true &&
            deviceStatus['connectSupported'] == true &&
            ask) {
          deviceStatus = await native('toggle', {
            'source': 'background',
            'on': true,
          });
        }
        if (!active) return;
        final sources = enable && canSync ? chosen() : <String>[];
        if (deviceStatus['background'] != true ||
            deviceStatus['connectSupported'] != true) {
          if (sources.any(hc.contains)) issue = 'Health Connect will sync when you open Daily. Allow background reads in Android settings for automatic imports.';
          sources.removeWhere(hc.contains);
        }
        final grant = await room.call('device', {'sources': sources});
        if (!active || sources.isEmpty || api.deviceTimeout >= 0) return;
        deviceStatus = await native('automatic', {
          'on': true,
          'sources': sources,
          'ticket': grant['ticket'],
          'origin': api.origin,
          'counter': counter,
        });
      }

      await privateSheet(
        context,
        t('Data sources', 'مصادر البيانات'),
        (refresh) => [
          Text(
            t(
              'Optional. Summaries sync to your private Daily records. Turn off collection here or revoke access in Android settings.',
              'اختياري. تزامن الملخصات إلى سجلاتك الخاصة. يمكنك إيقافها هنا أو سحب الأذونات في أندرويد.',
            ),
          ),
          if (issue != '') Text(issue, style: TextStyle(color: coral)),
          SwitchListTile(
            secondary: const Icon(Icons.cloud_sync_outlined),
            title: const Text('Background sync'),
            subtitle: Text(statusText()),
            value: deviceStatus['automatic'] == true,
            onChanged:
                working ||
                    deviceStatus['automatic'] != true &&
                        (!canSync || chosen().isEmpty)
                ? null
                : (on) async {
                    working = true;
                    issue = '';
                    refresh();
                    try {
                      await configure(on, ask: true);
                    } catch (e) {
                      issue = reason(e);
                    } finally {
                      working = false;
                      refresh();
                    }
                  },
          ),
          if (needsConnect() && deviceStatus['background'] != true)
            ListTile(
              leading: const Icon(Icons.bedtime_outlined),
              title: const Text('Health Connect syncs when Daily opens'),
              subtitle: Text(
                deviceStatus['connectSupported'] == true
                    ? 'Allow background reads to include your health data while LifeOS is closed.'
                    : 'This version of Health Connect only supports foreground reads.',
              ),
              onTap:
                  working ||
                      !canSync ||
                      deviceStatus['connectSupported'] != true
                  ? null
                  : () async {
                      working = true;
                      issue = '';
                      refresh();
                      try {
                        deviceStatus = await native('toggle', {
                          'source': 'background',
                          'on': true,
                        });
                        if (deviceStatus['automatic'] == true) {
                          await configure(true);
                        }
                      } catch (e) {
                        issue = reason(e);
                      } finally {
                        working = false;
                        refresh();
                      }
                    },
            ),
          ListTile(
            leading: const Icon(Icons.notifications_paused_outlined),
            title: Text(t('Quiet periods', 'فترات الهدوء')),
            onTap: working
                ? null
                : () {
                    Navigator.pop(context);
                    unawaited(quietPeriods());
                  },
          ),
          for (final e in help.entries)
            if (['usage', 'during', 'calendar'].contains(e.key))
              SwitchListTile(
                title: Text(e.value.first),
                subtitle: Text(e.value.last),
                value: deviceStatus[e.key] == true,
                onChanged:
                    working ||
                        ['during', 'fallback'].contains(e.key) &&
                            deviceStatus['usage'] != true
                    ? null
                    : (on) async {
                        working = true;
                        issue = '';
                        refresh();
                        try {
                          final automatic = deviceStatus['automatic'] == true;
                          deviceStatus = await native('toggle', {
                            'source': e.key,
                            'on': on,
                          });
                          if (automatic &&
                              active &&
                              deviceStatus['automatic'] != true) {
                            await configure(
                              true,
                              ask: on && hc.contains(e.key),
                            );
                          }
                          if (on && deviceStatus[e.key] != true) {
                            issue = t(
                              'Access is off or unavailable.',
                              'الإذن غير متاح أو معطل.',
                            );
                          } else if (on && active) {
                            lastImport = 0;
                            unawaited(collect());
                          }
                        } catch (e) {
                          issue = reason(e);
                        } finally {
                          working = false;
                          refresh();
                        }
                      },
              ),
          if (working) const LinearProgressIndicator(),
          if (deviceStatus['overlay'] != true)
            ListTile(
              title: Text(t('Optional focus overlay', 'طبقة تنبيه التركيز')),
              subtitle: Text(
                t(
                  'Shows a pause on selected apps during a focus session you start.',
                  'يعرض تنبيها في تطبيقات مختارة أثناء جلسة تبدأها.',
                ),
              ),
              onTap: () => run(() async {
                await native('overlay');
              }),
            ),
          ListTile(
            title: Text(t('End focus reminders', 'إنهاء تنبيهات التركيز')),
            onTap: () => run(() async {
              await native('stopFocus');
              if (mounted && active) Navigator.pop(context);
            }),
          ),
        ],
        null,
      );
    });
  }
}
