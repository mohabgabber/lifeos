part of 'main.dart';

Json _dailyStep(
  String name, [
  String action = 'check',
  int seconds = 0,
  bool optional = false,
]) => {
  'name': name,
  'action': action,
  'seconds': '$seconds',
  'optional': optional,
};

List<Json> _draftSteps(Json record) {
  final steps = (record['steps'] as List? ?? []).cast<String>();
  final config = rows(record['flow']);
  return [
    for (var i = 0; i < steps.length; i++)
      if (i < config.length)
        {
          ..._dailyStep(
            steps[i],
            config[i]['action'],
            config[i]['seconds'],
            config[i]['optional'] == true,
          ),
          if (config[i]['advance'] == true) 'advance': true,
          if (config[i]['profile'] != null)
            'profileChoice': "${config[i]['profile']}:${config[i]['revision']}",
        }
      else
        _dailyStep(steps[i]),
  ];
}

extension _RoutineControls on _DailyState {
  Map<String, String> get actionsForSteps => {
    'check': t('Check off', 'تأكيد'),
    'timer': t('Timed interval', 'مدة مؤقتة'),
    'water': t('Log water', 'تسجيل الماء'),
    'planner': t('View schedule', 'عرض الجدول'),
    'focus': t('Start focus', 'بدء التركيز'),
    'music': t('Choose Music', 'اختر الموسيقى'),
  };

  List<Widget> arrangeSteps(
    List<Json> steps,
    Json settings,
    Json fields,
    VoidCallback refresh,
  ) {
    final profiles = <String, String>{
      'manual': t('Manual start', 'تشغيل يدوي'),
      for (final p in items)
        if (p['owned'] == true &&
            (p['kind'] == 'profile' ||
                p['kind'] == 'rule' &&
                    p['data']['options']?['approved'] == 'yes') &&
            p['data']['done'] != true &&
            p['data']['options']?['practice'] == null &&
            p['data']['options']?['focusWhen'] == 'Routine' &&
            p['data']['options']?['autoFocus'] == 'yes')
          "${p['id']}:${p['version']}":
              "${p['data']['title']} · ${((p['data']['end'] - p['data']['start']) / 60000).round()} ${t('min', 'د')}",
    };
    for (final line in steps) {
      line['profileChoice'] ??= 'manual';
      if (line['profileChoice'] != 'manual') {
        line['seconds'] = '0';
      } else {
        line.remove('advance');
      }
    }
    void changed() {
      settings['autoStart'] = 'no';
      refresh();
    }

    final presets = <String, List<Json>>{
      t('Morning', 'الصباح'): [
        _dailyStep(t('Water', 'ماء'), 'water'),
        _dailyStep(t('Stretch', 'تمدد'), 'timer', 120, true),
        _dailyStep(t('Today’s plan', 'خطة اليوم'), 'planner'),
      ],
      t('Work', 'العمل'): [
        _dailyStep(t('Choose a task', 'اختر مهمة'), 'planner'),
        _dailyStep(t('Music', 'موسيقى'), 'music', 0, true),
        _dailyStep(t('Deep work', 'تركيز'), 'focus', 1500),
        _dailyStep(t('Break', 'استراحة'), 'timer', 300),
      ],
      t('Exercise', 'تمرين'): [
        _dailyStep(t('Music', 'موسيقى'), 'music', 0, true),
        _dailyStep(t('Warm up', 'إحماء'), 'timer', 180),
        _dailyStep(t('Workout', 'تمرين'), 'check', 1200),
        _dailyStep(t('Water', 'ماء'), 'water'),
      ],
      t('Relaxation', 'استرخاء'): [
        _dailyStep(t('Music', 'موسيقى'), 'music', 0, true),
        _dailyStep(t('Unwind', 'استراحة'), 'timer', 300),
      ],
      t('Bedtime', 'وقت النوم'): [
        _dailyStep(t('Prepare for tomorrow', 'استعد للغد')),
        _dailyStep(t('Quiet time', 'وقت هادئ'), 'timer', 300),
      ],
    };
    return [
      Row(
        children: [
          Expanded(
            child: Text(t('Routine steps', 'خطوات الروتين'), style: labelStyle),
          ),
          PopupMenuButton<String>(
            tooltip: t('Use a preset', 'استخدم قالبًا'),
            icon: const Icon(Icons.auto_awesome_outlined),
            itemBuilder: (_) => [
              for (final name in presets.keys)
                PopupMenuItem(value: name, child: Text(name)),
            ],
            onSelected: (key) async {
              if (steps.isNotEmpty &&
                  !await confirm(
                    context,
                    t('Replace steps?', 'استبدال الخطوات؟'),
                    key,
                  )) {
                return;
              }
              if (!active) return;
              steps
                ..clear()
                ..addAll(presets[key]!);
              fields['presetName'] = key;
              changed();
            },
          ),
        ],
      ),
      for (var i = 0; i < steps.length; i++)
        Card(
          key: ObjectKey(steps[i]),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 8),
            child: Column(
              children: [
                Row(
                  children: [
                    Expanded(child: Text('${i + 1}', style: labelStyle)),
                    if (i > 0)
                      IconButton(
                        tooltip: t('Earlier', 'أعلى'),
                        icon: const Icon(Icons.arrow_upward),
                        onPressed: () {
                          steps.insert(i - 1, steps.removeAt(i));
                          changed();
                        },
                      ),
                    if (i + 1 < steps.length)
                      IconButton(
                        tooltip: t('Later', 'أسفل'),
                        icon: const Icon(Icons.arrow_downward),
                        onPressed: () {
                          steps.insert(i + 1, steps.removeAt(i));
                          changed();
                        },
                      ),
                    IconButton(
                      tooltip: t('Remove step', 'حذف الخطوة'),
                      icon: const Icon(Icons.close),
                      onPressed: () {
                        steps.removeAt(i);
                        changed();
                      },
                    ),
                  ],
                ),
                input(
                  steps[i],
                  'name',
                  t('Step name', 'اسم الخطوة'),
                  check: (v) => v.length > 500
                      ? t('Shorten the name', 'اختصر الاسم')
                      : null,
                  changed: (_) {
                    if (settings['autoStart'] == 'yes') changed();
                  },
                ),
                pick(
                  steps[i],
                  'action',
                  t('Action', 'إجراء'),
                  actionsForSteps,
                  (_) {
                    steps[i]['profileChoice'] = 'manual';
                    changed();
                  },
                ),
                if (steps[i]['profileChoice'] == 'manual')
                  input(
                    steps[i],
                    'seconds',
                    t('Seconds', 'ثوانٍ'),
                    numeric: true,
                    changed: (_) {
                      if (settings['autoStart'] == 'yes') changed();
                    },
                    check: (raw) {
                      final n = int.tryParse(raw);
                      return n == null ||
                              n > 86400 ||
                              n < (steps[i]['action'] == 'timer' ? 1 : 0)
                          ? t('Choose a valid duration', 'اختر مدة صالحة')
                          : null;
                    },
                  ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  value: steps[i]['optional'] == true,
                  title: Text(t('Optional', 'اختياري')),
                  onChanged: (v) {
                    steps[i]['optional'] = v;
                    if (v) {
                      steps[i]['profileChoice'] = 'manual';
                    }
                    changed();
                  },
                ),
                if (steps[i]['action'] == 'focus' &&
                    steps[i]['optional'] != true) ...[
                  pick(
                    steps[i],
                    'profileChoice',
                    t('Automatic focus profile', 'ملف التركيز التلقائي'),
                    {
                      ...profiles,
                      if (!profiles.containsKey(steps[i]['profileChoice']))
                        steps[i]['profileChoice']: t(
                          'Unavailable · choose again',
                          'غير متاح · اختر من جديد',
                        ),
                    },
                    (_) {
                      steps[i].remove('advance');
                      changed();
                    },
                  ),
                  if (steps[i]['profileChoice'] != 'manual')
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: steps[i]['advance'] == true,
                      title: Text(
                        t(
                          'Continue after focus and break',
                          'متابعة بعد التركيز والاستراحة',
                        ),
                      ),
                      onChanged: (on) {
                        steps[i]['advance'] = on;
                        changed();
                      },
                    ),
                  Text(
                    steps[i]['advance'] == true
                        ? t(
                            'Join in Mind and finish the focus round. If you miss it or pause the routine, continue manually.',
                            'انضم في الذهن وأكمل جولة التركيز. إذا فاتتك أو أوقفت الروتين مؤقتًا، تابع يدويًا.',
                          )
                        : t(
                            'Approve a profile for routine steps in Mind. In Proactive or Custom mode the timer starts when this step begins. Join in Mind.',
                            'اعتمد ملفًا لخطوات الروتين في الذهن. يبدأ المؤقت تلقائيًا في الوضع الاستباقي أو المخصص. انضم في الذهن.',
                          ),
                    style: muted,
                  ),
                ],
              ],
            ),
          ),
        ),
      OutlinedButton.icon(
        onPressed: () {
          steps.add(_dailyStep(''));
          changed();
        },
        icon: const Icon(Icons.add),
        label: Text(t('Add step', 'أضف خطوة')),
      ),
      Text(
        t(
          'Only timed intervals advance automatically. Other steps wait for you.',
          'المؤقت يتقدم تلقائيًا. باقي الخطوات تنتظر تأكيدك.',
        ),
        style: muted,
      ),
      if (['Wake', 'Work', 'After work'].contains(settings['trigger']))
        Text(
          [
            if (settings['trigger'] == 'Wake')
              t(
                'Starts after a recent sleep session syncs from Health Connect or a high-confidence Sleep API estimate. Open Daily with Body unlocked to sync.',
                'بعد مزامنة نوم حديث من Health Connect أو تقدير موثوق. افتح يومي والجسم للمزامنة.',
              )
            else
              t(
                'Uses your shifts in Planner.',
                'يعتمد على الورديات في المخطط.',
              ),
            t(
              'Once per matching date. Choose a repeat pattern for future days.',
              'مرة واحدة لكل تاريخ مطابق. اختر التكرار لأيام أخرى.',
            ),
          ].join(' '),
          style: muted,
        ),
      if ([
        'Scheduled',
        'Wake',
        'Work',
        'After work',
      ].contains(settings['trigger']))
        SwitchListTile(
          title: Text(t('Allow automatic starts', 'السماح بالتشغيل التلقائي')),
          subtitle: Text(
            _startBlocked(opts, 'routine', settings['trigger'])
                ? t(
                    'This trigger is paused in Custom automation.',
                    'هذا المشغّل متوقف في إعدادات الأتمتة المخصصة.',
                  )
                : t('Off in Passive mode', 'معطّل في الوضع السلبي'),
          ),
          value: settings['autoStart'] == 'yes',
          onChanged: (on) {
            settings['autoStart'] = on ? 'yes' : 'no';
            refresh();
          },
        ),
      gap(),
    ];
  }

  Json? runFor(String id) => items
      .where(
        (x) =>
            x['kind'] == 'routine-run' &&
            x['data']['options']?['routine'] == id,
      )
      .firstOrNull;

  Widget? runningRoutine() {
    final running = items
        .where((x) => x['kind'] == 'routine-run' && x['data']['run'] != null)
        .toList();
    if (running.isEmpty) return null;
    return SizedBox(
      height: 52,
      child: ListView(
        scrollDirection: Axis.horizontal,
        children: [
          for (final r in running)
            if (items
                    .where((x) => x['id'] == r['data']['options']['routine'])
                    .firstOrNull
                case final Json plan)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                child: OutlinedButton.icon(
                  onPressed: () => routine(plan),
                  icon: const Icon(Icons.play_arrow),
                  label: Text(
                    "${r['data']['title']} · ${r['data']['run']['index'] + 1} / ${r['data']['steps'].length}",
                  ),
                ),
              ),
        ],
      ),
    );
  }

  Future<void> routine(Json plan) async {
    final id = plan['id'] as String;
    bool busy = false, closed = false;
    String failure = '', notice = '';
    VoidCallback? redraw;
    void update() {
      if (!closed && active) redraw?.call();
    }

    Future<void> runAction(Future<void> Function() job) async {
      if (busy || !active || closed) return;
      busy = true;
      failure = '';
      update();
      try {
        await job();
      } catch (e) {
        failure = reason(e);
      } finally {
        busy = false;
        update();
      }
    }

    Future<void> send(String command) => runAction(() async {
      final version = runFor(id)?['version'] ?? 0;
      try {
        await room.call('routine', {
          ...params,
          'id': id,
          'version': version,
          'planVersion': plan['version'],
          'command': command,
        });
        notice = command == 'cancel'
            ? ''
            : t('Routine complete', 'اكتمل الروتين');
      } finally {
        if (active) await load();
      }
    });
    int? renderedVersion;
    routineTicker?.cancel();
    final timer = routineTicker = Timer.periodic(const Duration(seconds: 1), (
      _,
    ) {
      if (closed ||
          !active ||
          busy ||
          WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
        return;
      }
      final v = runFor(id)?['data'];
      final r = v?['run'];
      if (r == null || r['paused'] == true || r['due'] == 0) {
        if (renderedVersion != runFor(id)?['version']) update();
        return;
      }
      if (failure == '' &&
          r['due'] > 0 &&
          r['due'] <= now &&
          (v['flow'][r['index']]['action'] == 'timer' ||
              v['flow'][r['index']]['advance'] == true)) {
        unawaited(send('tick'));
      }
      update();
    });
    try {
      await privateSheet(context, plan['data']['title'], (refresh) {
        redraw = refresh;
        final slot = runFor(id);
        renderedVersion = slot?['version'];
        final Json? r = slot?['data']['run'];
        final Json v = r == null ? plan['data'] : slot!['data'];
        final names = (v['steps'] as List? ?? []).cast<String>();
        final index = (r?['index'] ?? 0) as int;
        final paused = r?['paused'] == true;
        final action = r == null ? '' : v['flow'][index]['action'];
        final left = (paused ? r!['left'] : number(r?['due']) - now) as num;
        final remaining = math.max(0, (left / 1000).ceil());
        return [
          if (failure != '') Text(failure, style: TextStyle(color: coral)),
          if (busy) const LinearProgressIndicator(),
          if (r == null) ...[
            if (notice != '' && !notice.startsWith('water-'))
              Text(notice, style: labelStyle),
            if ((v['note'] ?? '') != '') Text(v['note']),
            for (var i = 0; i < names.length; i++)
              ListTile(title: Text('${i + 1}. ${names[i]}')),
            if (names.isNotEmpty)
              actionButton(
                t('Start routine', 'ابدأ الروتين'),
                Icons.play_arrow,
                busy ? null : () => send('start'),
              ),
            TextButton(
              onPressed: busy
                  ? null
                  : () {
                      Navigator.pop(context);
                      editor('routine', row: plan);
                    },
              child: Text(t('Edit steps', 'تعديل الخطوات')),
            ),
          ] else ...[
            Text('${index + 1} / ${names.length}', style: muted),
            gap(6),
            LinearProgressIndicator(value: index / names.length),
            gap(),
            Text(names[index], style: headline),
            if (v['flow'][index]['advance'] == true && !paused)
              Text(
                r['due'] > 0
                    ? t(
                        'Continues after your completed focus round and break.',
                        'يتابع بعد إتمام جولة التركيز والاستراحة.',
                      )
                    : t(
                        'Automatic continuation stopped. Mark this step done when ready.',
                        'توقفت المتابعة التلقائية. أكمل الخطوة يدويًا عندما تكون مستعدًا.',
                      ),
                style: muted,
              ),
            if (r['due'] > 0 || r['left'] > 0)
              Text(
                "${remaining ~/ 60}:${(remaining % 60).toString().padLeft(2, '0')}",
                style: headline.copyWith(fontSize: 32),
              ),
            gap(),
            if (!busy)
              Wrap(
                spacing: 8,
                runSpacing: 6,
                children: [
                  if (paused)
                    chip(
                      Icons.play_arrow,
                      t('Resume', 'استئناف'),
                      () => send('resume'),
                    )
                  else ...[
                    if (action == 'water' &&
                        data['body'] != null &&
                        notice != 'water-$index')
                      chip(
                        Icons.water_drop,
                        actionsForSteps[action]!,
                        () => runAction(() async {
                          await water();
                          notice = 'water-$index';
                          if (active) {
                            message(t('Water saved', 'تم تسجيل الماء'));
                          }
                        }),
                      ),
                    if (action == 'music')
                      chip(
                        Icons.music_note,
                        actionsForSteps[action]!,
                        () => runAction(() async {
                          final choice = await chooseFocusMusic(context, api);
                          if (active && choice != null && choice.isNotEmpty) {
                            await startFocusMusic(api, choice);
                          }
                        }),
                      ),
                    if (action == 'focus')
                      chip(Icons.adjust, actionsForSteps[action]!, () {
                        Navigator.pop(context);
                        if (v['flow'][index]['profile'] != null) {
                          select('Mind');
                        } else {
                          unawaited(run(beginFocus));
                        }
                      }),
                    if (action == 'planner')
                      chip(Icons.calendar_today, actionsForSteps[action]!, () {
                        Navigator.pop(context);
                        select('Planner');
                      }),
                    if (action != 'timer')
                      chip(Icons.check, t('Done', 'تم'), () => send('next')),
                    if (v['flow'][index]['optional'] == true)
                      chip(
                        Icons.skip_next,
                        t('Skip', 'تخطي'),
                        () => send('skip'),
                      ),
                    chip(
                      Icons.pause,
                      t('Pause', 'إيقاف مؤقت'),
                      () => send('pause'),
                    ),
                  ],
                ],
              ),
            TextButton(
              onPressed: busy
                  ? null
                  : () async {
                      if (await confirm(
                        context,
                        t('End routine?', 'إنهاء الروتين؟'),
                        t(
                          'No completion will be recorded.',
                          'لن يتم تسجيل إكمال.',
                        ),
                      )) {
                        await send('cancel');
                      }
                    },
              child: Text(t('End routine', 'إنهاء الروتين')),
            ),
          ],
        ];
      }, null);
    } finally {
      closed = true;
      timer.cancel();
      if (routineTicker == timer) routineTicker = null;
    }
  }
}
