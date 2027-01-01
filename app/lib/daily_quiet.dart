part of 'main.dart';

const _quietKinds = {'quietFocus', 'quietMeetings', 'quietShifts'};

List<Json> _quietTimes(List<Json> items, Json? clock, DateTime wall) {
  final rows = items
      .where(
        (x) =>
            x['owned'] == true &&
            x['data']['shared'] != true &&
            x['data']['done'] != true &&
            ['appointment', 'event', 'shift', 'block'].contains(x['kind']),
      )
      .toList();
  final now = wall.millisecondsSinceEpoch;
  final windows = <String, Json>{};
  if (clock != null &&
      clock['phase'] == 'focus' &&
      number(clock['pausedAt']) == 0 &&
      number(clock['end']) > now) {
    windows['session'] = {
      'kind': 'quietFocus',
      'start': clock['start'],
      'end': clock['end'],
    };
  }
  for (var offset = -1; offset <= 7; offset++) {
    for (final x in _dyAgenda(rows, _dyDay(wall, offset))) {
      final category = (x['data']['category'] ?? '')
          .toString()
          .trim()
          .toLowerCase();
      final shift = x['kind'] == 'shift';
      if (!shift &&
          x['kind'] != 'appointment' &&
          !['meeting', 'اجتماع'].contains(category)) {
        continue;
      }
      if (x['end'] <= x['start'] ||
          x['end'] <= now ||
          x['end'] - x['start'] > 43200000 ||
          x['start'] > now + 604800000) {
        continue;
      }
      final kind = shift ? 'quietShifts' : 'quietMeetings';
      windows["$kind/${x['start']}/${x['end']}"] = {
        'kind': kind,
        'start': x['start'],
        'end': x['end'],
      };
    }
  }
  final list = windows.values.toList()
    ..sort((a, b) => a['start'].compareTo(b['start']));
  return list;
}

extension _QuietControls on _DailyState {
  bool get quietStartsOff =>
      opts['mode'] == 'Passive' ||
      opts['mode'] == 'Custom' && opts['auto/quiet'] == 'no';
  List<Json> get quietTimes => quietStartsOff
      ? <Json>[]
      : _quietTimes(items, data['focus']?['timer'], DateTime.now());

  List<Json> selectedQuietTimes(Set<String> kinds, [Json? current]) {
    if (kinds.isEmpty || quietStartsOff) {
      return [];
    }
    final times = current == null
        ? quietTimes
        : _quietTimes(items, current, DateTime.now());
    return times
        .where((item) => kinds.contains(item['kind']))
        .take(256)
        .toList();
  }

  void quietFocusChange(Json current) {
    if (!active || data.isEmpty || current['timer'] is! Json) {
      return;
    }
    final previous = data['focus'];
    if (previous != null &&
        number(previous['version']) > number(current['version'])) {
      return;
    }
    if (previous != null) {
      data['focus'] = current;
      if (room.grant['pinEnabled'] != true &&
          data['grants']?['mind']?['pinEnabled'] != true) {
        api.focusUpdate(current);
      }
      unawaited(updateHomeWidget());
    }
    if (deviceStatus['quietFocus'] == true) {
      unawaited(syncQuiet(current['timer']));
    }
  }

  Future<void> syncQuiet([Json? current]) async {
    if (!active || deviceStatus['quietEnabled'] != true || data.isEmpty) {
      return;
    }
    final stamp = ++quietRevision;
    try {
      final update = await native('quietSync', {
        'times': selectedQuietTimes({
          for (final k in _quietKinds)
            if (deviceStatus[k] == true) k,
        }, current),
      });
      if (active && stamp == quietRevision) {
        deviceStatus = update;
      }
    } on MissingPluginException {
      return;
    } on PlatformException {
      if (active && stamp == quietRevision) {
        error = t(
          'Quiet periods stopped. Check Do Not Disturb access in Data sources.',
          'توقفت فترات الهدوء. تحقق من إذن عدم الإزعاج.',
        );
        draw();
      }
    }
  }

  Future<void> quietPeriods() async {
    await run(() async {
      quietRevision++;
      deviceStatus = await native('status');
      if (!active || !mounted) {
        return;
      }
      final selected = {
        for (final k in _quietKinds)
          if (deviceStatus[k] == true) k,
      };
      String issue = '';
      bool working = false;
      bool granted() =>
          deviceStatus['quietAccess'] == true &&
          deviceStatus['quietAlerts'] == true;
      Future<void> command(String op, VoidCallback refresh) async {
        if (working || !active) {
          return;
        }
        quietRevision++;
        working = true;
        issue = '';
        refresh();
        try {
          deviceStatus = await native(
            op,
            op == 'quietSave'
                ? {
                    'selected': selected.toList(),
                    'times': selectedQuietTimes(selected),
                  }
                : null,
          );
          if (op == 'status' && deviceStatus['quietEnabled'] == true) {
            await syncQuiet();
          }
        } catch (e) {
          issue = reason(e);
        } finally {
          working = false;
          if (active) {
            refresh();
          }
        }
      }

      final labels = {
        'quietFocus': t('Focus intervals', 'فترات التركيز'),
        'quietMeetings': t('Appointments and meetings', 'المواعيد والاجتماعات'),
        'quietShifts': t('Work shifts', 'ورديات العمل'),
      };
      await privateSheet(
        context,
        t('Quiet periods', 'فترات الهدوء'),
        (refresh) => [
          Text(
            t(
              'This phone can silence other notifications during the periods you choose. Calls, messages, alarms, reminders and media remain allowed by this rule. Your other Android modes still apply.',
              'يمكن لهذا الهاتف كتم الإشعارات الأخرى في الفترات التي تختارها. تسمح القاعدة بالمكالمات والرسائل والمنبهات والتذكيرات والوسائط. تظل أوضاع أندرويد الأخرى سارية.',
            ),
          ),
          gap(),
          if (quietStartsOff)
            Text(
              t(
                'Automatic quiet periods are paused in Customize.',
                'فترات الهدوء التلقائية متوقفة في إعدادات التخصيص.',
              ),
              style: labelStyle,
            ),
          if (!granted()) ...[
            if (deviceStatus['quietAccess'] != true)
              OutlinedButton(
                onPressed: working
                    ? null
                    : () => command('quietSettings', refresh),
                child: Text(
                  t('Open Do Not Disturb access', 'فتح إذن عدم الإزعاج'),
                ),
              ),
            if (deviceStatus['quietAlerts'] != true)
              OutlinedButton(
                onPressed: working
                    ? null
                    : () => command('quietAlerts', refresh),
                child: Text(t('Allow notifications', 'السماح بالإشعارات')),
              ),
            TextButton.icon(
              onPressed: working ? null : () => command('status', refresh),
              icon: const Icon(Icons.refresh),
              label: Text(t('Check access', 'تحقق من الإذن')),
            ),
          ],
          if (working) const LinearProgressIndicator(),
          if (issue != '') Text(issue, style: TextStyle(color: coral)),
          if (deviceStatus['quietActive'] == true)
            OutlinedButton.icon(
              onPressed: working ? null : () => command('quietSkip', refresh),
              icon: const Icon(Icons.notifications_active_outlined),
              label: Text(
                t('End this period early', 'إنهاء الفترة الحالية الآن'),
              ),
            ),
          for (final item in labels.entries)
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(item.value),
              value: selected.contains(item.key),
              onChanged: working || (!granted() && !selected.contains(item.key))
                  ? null
                  : (on) {
                      if (on) {
                        selected.add(item.key);
                      } else {
                        selected.remove(item.key);
                      }
                      refresh();
                    },
            ),
          if (selected.isNotEmpty)
            Text(
              t(
                'Upcoming periods on this phone',
                'الفترات القادمة على هذا الهاتف',
              ),
              style: labelStyle,
            ),
          for (final v
              in quietTimes.where((x) => selected.contains(x['kind'])).take(4))
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(labels[v['kind']]!),
              subtitle: Text(
                "${_mindDate(v['start'])} – ${_mindDate(v['end'])}",
              ),
            ),
          Text(
            t(
              'Only private Planner items up to 12 hours long qualify. For events or blocks, use the Meeting category. Open Daily to refresh the next seven days. Focus follows the last synced interval. Battery saver can delay changes. Use Android Modes to turn off the rule at any time.',
              'للعناصر الخاصة في المخطط حتى ١٢ ساعة. استخدم فئة اجتماع للأحداث. افتح يومي لتحديث الأيام السبعة المقبلة. يتبع التركيز آخر مزامنة. قد يتأخر التغيير مع توفير الطاقة. يمكن تعطيل القاعدة من أوضاع الهاتف.',
            ),
            style: muted,
          ),
          if (deviceStatus['quietEnabled'] == true)
            TextButton(
              onPressed: working
                  ? null
                  : () async {
                      if (!await confirm(
                            context,
                            t('Remove quiet periods?', 'إزالة فترات الهدوء؟'),
                            t(
                              'Remove only the rule this phone created for Daily.',
                              'إزالة قاعدة يومي فقط.',
                            ),
                          ) ||
                          !active) {
                        return;
                      }
                      selected.clear();
                      await command('quietSave', refresh);
                    },
              child: Text(t('Remove quiet periods', 'إزالة فترات الهدوء')),
            ),
        ],
        () async {
          if (working || !active) {
            throw ApiFailure(t('Wait a moment.', 'انتظر لحظة.'));
          }
          if (selected.isNotEmpty && !granted()) {
            throw ApiFailure(
              t('Allow both Android permissions first.', 'اسمح بالإذنين أولا.'),
            );
          }
          if (selected.isNotEmpty &&
              !await confirm(
                context,
                t('Enable quiet periods?', 'تفعيل فترات الهدوء؟'),
                selected.map((k) => labels[k]!).join(' · '),
                proceed: t('Enable', 'تفعيل'),
              )) {
            throw ApiFailure(t('Settings unchanged.', 'لم تتغير الإعدادات.'));
          }
          if (!active) {
            return;
          }
          quietRevision++;
          deviceStatus = await native('quietSave', {
            'selected': selected.toList(),
            'times': selectedQuietTimes(selected),
          });
        },
      );
    });
  }
}
