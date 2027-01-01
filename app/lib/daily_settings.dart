part of 'main.dart';

const _dailySettings = <String, (String, String)>{
  'Low': ('Low', 'منخفضة'),
  'Normal': ('Normal', 'عادية'),
  'High': ('High', 'عالية'),
  'Urgent': ('Urgent', 'عاجلة'),
  'daily': ('Daily', 'يوميًا'),
  'weekdays': ('Weekdays', 'أيام العمل'),
  'weekends': ('Weekends', 'عطلات نهاية الأسبوع'),
  'weekly': ('Weekly', 'أسبوعيًا'),
  'monthly': ('Monthly', 'شهريًا'),
  'yearly': ('Yearly', 'سنويًا'),
  'Gentle': ('Gentle', 'لطيف'),
  'Strict': ('Strict', 'صارم'),
  'Deep focus': ('Deep focus', 'تركيز عميق'),
  "mode": ("Automation", "الأتمتة"),
  "theme": ("Theme", "المظهر"),
  "density": ("Density", "الكثافة"),
  "weekend": ("Weekends", "عطلة الأسبوع"),
  "retention": ("Activity retention · days", "الاحتفاظ بالنشاط · أيام"),
  "Passive": ("Passive", "سلبي"),
  "Assisted": ("Assisted", "بمساعدة"),
  "Proactive": ("Proactive", "استباقي"),
  "Custom": ("Custom", "مخصص"),
  "system": ("Use device theme", "حسب إعداد الجهاز"),
  "dark": ("Dark", "داكن"),
  "light": ("Light", "فاتح"),
  "AMOLED": ("AMOLED", "أسود AMOLED"),
  "compact": ("Compact", "مضغوط"),
  "comfortable": ("Comfortable", "مريح"),
  "sat-sun": ("Saturday and Sunday", "السبت والأحد"),
  "fri-sat": ("Friday and Saturday", "الجمعة والسبت"),
  "Keep": ("Keep all", "الاحتفاظ بالكل"),
  "waterQuick": ("Water per tap · ml", "الماء لكل ضغطة · مل"),
  "coffeeQuick": (
    "Caffeine per coffee · mg if known",
    "الكافيين لكل قهوة · ملغ إن عُرف",
  ),
  "sleep": ("Sleep · hours", "النوم · ساعات"),
  "steps": ("Steps", "الخطوات"),
  "screen": ("Screen budget · min", "وقت الشاشة المستهدف · دقيقة"),
  "work": ("Work · min", "العمل · دقيقة"),
  "weight": ("Weight · kg", "الوزن · كغ"),
  "height": ("Height · cm", "الطول · سم"),
  "water": ("Water · ml", "الماء · مل"),
  "kcal": ("Food energy · kcal", "الطاقة الغذائية · سعرة حرارية"),
  "focus": ("Focus · min", "التركيز · دقيقة"),
  "bedtime": ("Bedtime", "وقت النوم"),
  "wake": ("Wake-up time", "وقت الاستيقاظ"),
  "weekendBedtime": ("Bedtime on days off", "موعد النوم في العطلات"),
  "weekendWake": ("Wake-up on days off", "الاستيقاظ في العطلات"),
  "shiftBedtime": ("Bedtime on shift days", "موعد النوم في أيام الورديات"),
  "shiftWake": ("Wake-up on shift days", "الاستيقاظ في أيام الورديات"),
  "dailySummary": ("Daily summary", "ملخص يومي"),
  "weeklySummary": ("Weekly review", "مراجعة أسبوعية"),
  "Body": ("Body", "الجسم"),
  "Up next": ("Up next", "القادم"),
  "Work & focus": ("Work & focus", "العمل والتركيز"),
  "Screen time": ("Screen time", "وقت الشاشة"),
  "Mind & routines": ("Mind & routines", "الذهن والروتين"),
  "Goals": ("Goals", "الأهداف"),
  "Recommendations": ("Recommendations", "الاقتراحات"),
  "help/Passive": (
    "Keep tracking and reports. Hide suggestions and pause automatic starts.",
    "استمر في التتبع والتقارير مع إخفاء الاقتراحات وإيقاف التشغيل التلقائي.",
  ),
  "help/Assisted": (
    "Show suggestions. Approved routines and quiet periods can run. Start focus timers yourself.",
    "اعرض الاقتراحات واسمح بتشغيل الروتين وفترات الهدوء المعتمدة. ابدأ مؤقتات التركيز يدويًا.",
  ),
  "help/Proactive": (
    "Include automatic focus timers for profiles you have approved.",
    "اسمح أيضًا ببدء مؤقتات التركيز تلقائيًا للملفات التي وافقت عليها.",
  ),
  "help/Custom": (
    "Choose which approved actions can run. Switches apply only in Custom mode. You can still start manually.",
    "اختر الإجراءات المعتمدة التي يمكن تشغيلها. تسري هذه الخيارات في الوضع المخصص فقط. يظل التشغيل اليدوي متاحًا.",
  ),
};
const _dailyAutomations = <(String, String, List<(String, String, String)>)>[
  (
    "Routines",
    "الروتين",
    [
      ("routineTime", "At a scheduled time", "في وقت محدد"),
      ("routineWake", "After waking up", "بعد الاستيقاظ"),
      ("routineWork", "When work starts", "عند بدء العمل"),
      ("routineAfter", "After work", "بعد العمل"),
    ],
  ),
  (
    "Focus timers",
    "مؤقتات التركيز",
    [
      ("focusTime", "At a scheduled time", "في وقت محدد"),
      ("focusWork", "When work starts", "عند بدء العمل"),
      ("focusAfter", "After work", "بعد العمل"),
      ("focusStep", "During a routine step", "أثناء خطوة في الروتين"),
      ("focusComplete", "When a routine ends", "عند إكمال الروتين"),
    ],
  ),
  (
    "Recommendations",
    "الاقتراحات",
    [
      ("goalReview", "Goal reviews", "مراجعة الأهداف"),
      ("linksReview", "Links between activities", "العلاقات بين الأنشطة"),
      ("appReview", "App time reviews", "مراجعة وقت التطبيقات"),
    ],
  ),
  ("Android", "أندرويد", [("quiet", "Quiet periods", "فترات الهدوء")]),
];
String _dailyLabel(String key) {
  final pair = _dailySettings[key];
  if (pair == null) {
    return key;
  }
  return _arabic ? pair.$2 : pair.$1;
}

const _dailyTriggers = {
  "focus": {
    "Scheduled": "focusTime",
    "Work": "focusWork",
    "After work": "focusAfter",
    "Routine": "focusStep",
    "Completion": "focusComplete",
  },
  "routine": {
    "Scheduled": "routineTime",
    "Work": "routineWork",
    "After work": "routineAfter",
    "Wake": "routineWake",
  },
};
bool _startBlocked(Json options, String kind, String? trigger) {
  final control = _dailyTriggers[kind]?[trigger ?? 'Scheduled'];
  return options['mode'] == 'Custom' && options['auto/$control'] == 'no';
}

extension _DailyPreferencesPanel on _DailyState {
  bool get _placesAllowed =>
      nativeSupports(NativeService.deviceLocation) && room.active && room.grant['member'] is String;

  Future<void> dailySettings() async {
    final chrome = items
        .where((x) => x['owned'] == true && x['kind'] == 'browser')
        .map((x) => number(x['data']['end']).toInt())
        .fold<int>(0, math.max);
    Widget entry(
      IconData icon,
      String title,
      String detail,
      VoidCallback show,
    ) => ListTile(
      contentPadding: EdgeInsets.zero,
      leading: Icon(icon, color: mint),
      title: Text(title),
      subtitle: detail.isEmpty ? null : Text(detail, style: muted),
      trailing: const Icon(Icons.chevron_right_rounded),
      onTap: () {
        Navigator.pop(context);
        if (active) {
          show();
        }
      },
    );
    await privateSheet(
      context,
      'Daily settings',
      (redraw) => [
        if (data.isNotEmpty) ...[
          Text('Connections', style: heading),
          entry(
            Icons.sensors_rounded,
            'Data sources',
            windowsClient
                ? 'Windows activity and exclusions'
                : 'App usage and calendar access',
            sources,
          ),
          entry(
            Icons.map_outlined,
            _dy('Places'),
            'Manage saved places on your map',
            () => select('Places'),
          ),
          if (windowsClient || _placesAllowed)
            entry(
              Icons.route_outlined,
              'Delete synced routes',
              'Remove route points and saved map labels',
              () async {
                if (await confirm(
                      context,
                      'Clear synced routes?',
                      'This permanently deletes all synced routes and labels. This phone’s local route history will also be cleared on Android. Other phones retain their own local histories. Recording can be resumed from Places.',
                      proceed: 'Clear routes',
                    ) &&
                    active) {
                  await run(() async {
                    await room.call('journey', {'op': 'clear'});
                    if (_placesAllowed) {
                      await LedgerApi.storage.write(
                        key: 'daily.route/$owner',
                        value: 'no',
                      );
                      if (active) {
                        await native('forgetPlaces');
                      }
                    }
                    _placesSnapshot = null;
                    _routeRevision++;
                    draw();
                    select('Today');
                  });
                }
              },
            ),
          if (items.any((x) => x['kind'] == 'place' && x['owned'] == true))
            entry(
              Icons.manage_history_outlined,
              'Synced visits',
              'Manage your private report',
              manageVisits,
            ),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            leading: Icon(Icons.extension_outlined, color: mint),
            title: const Text('Chrome sync'),
            subtitle: Text(
              chrome > 0
                  ? 'Last activity · ${DateFormat.MMMd().add_Hm().format(_dyDate(chrome))}'
                  : 'No browsing activity received',
              style: muted,
            ),
            children: [
              const Text(
                'On Windows, open Account → Downloads → Browser extension. Copy the folder path. In chrome://extensions, turn on Developer mode and choose Load unpacked. Select that folder.',
              ),
              gap(),
              const Text(
                'Sign in from the extension to sync time by website. Pause or disconnect there. Website time is separate from total screen time.',
              ),
              TextButton.icon(
                icon: const Icon(Icons.bar_chart),
                label: const Text('View Insights'),
                onPressed: () {
                  Navigator.pop(context);
                  metric = 'browsing';
                  selected = -1;
                  select('Insights');
                  draw();
                },
              ),
            ],
          ),
          subscriptions(redraw),
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            leading: Icon(Icons.history, color: mint),
            title: const Text('Focus history'),
            children: [
              if (rows(data['focus']?['timer']?['history']).isEmpty)
                const ListTile(title: Text('No completed sessions yet.')),
              for (final round in rows(
                data['focus']?['timer']?['history'],
              ).reversed.take(100))
                ListTile(
                  title: Text(
                    '${round['minutes']} min · ${round['label'] ?? ''}',
                  ),
                  subtitle: Text(_mindDate(round['at'])),
                ),
            ],
          ),

          gap(),
          Text('Preferences', style: heading),
          entry(
            Icons.tune_rounded,
            'Customize',
            'Layout, goals and routines',
            customize,
          ),
          entry(
            Icons.self_improvement,
            'Wellbeing reminders',
            'Water, stretch, stand and screen breaks',
            nudgeSettings,
          ),
          if (nativeSupports(NativeService.deviceLocation) || windowsClient)
            entry(
              Icons.push_pin_outlined,
              windowsClient ? 'Taskbar shortcuts' : 'Launcher shortcuts',
              'Choose and order quick actions',
              () => run(() => _configureShortcuts(context)),
            ),
          if (nativeSupports(NativeService.deviceLocation) || windowsClient)
            entry(
              Icons.hourglass_bottom,
              'App limits',
              '',
              () => run(boundaries),
            ),
          if (!windowsClient) ...[
            entry(
              Icons.timer_outlined,
              'Ongoing timer controls',
              opts['timerNotice'] == 'yes'
                  ? 'On · tap to turn off'
                  : 'Off · show Pause and Finish in notifications',
              () => run(() async {
                final enable = opts['timerNotice'] != 'yes';
                if (enable &&
                    await _companion._call('clockPermission') != true) {
                  if (active) {
                    message(
                      'Allow LifeOS notifications in Android settings first.',
                    );
                  }
                  return;
                }
                if (active) {
                  await option('timerNotice', enable ? 'yes' : 'no');
                }
              }),
            ),
            entry(
              Icons.notifications_paused_outlined,
              'Quiet periods',
              '',
              quietPeriods,
            ),
            entry(
              Icons.widgets_outlined,
              'Home screen widget',
              '',
              () => run(configureHomeWidget),
            ),
          ],
        ],
        if (room.grant['pinEnabled'] == true)
          entry(Icons.lock_clock, 'Lock Daily', '', room.lock),
        entry(Icons.sync, 'Refresh', '', () {
          lastImport = 0;
          unawaited(run(sync));
        }),
      ],
      null,
    );
  }
}
