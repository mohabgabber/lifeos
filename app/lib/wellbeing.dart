part of 'main.dart';

const healthPages = {
  'Overview': Icons.favorite_border,
  'Activity': Icons.fitness_center,
  'Meals': Icons.restaurant_menu,
  'Wellbeing': Icons.spa_outlined,
  'Trends': Icons.insights_rounded,
};

class LifeCoach extends StatefulWidget {
  const LifeCoach(
    this.api,
    this.days, {
    super.key,
    required this.health,
    this.healthState,
    required this.details,
  });
  final ({
    Json Function() profile,
    dynamic Function() version,
    bool Function() active,
    Future<void> Function(Json) submit,
    bool Function() synced,
  })?
  healthState;
  final LedgerApi api;
  final List<Json> days;
  final bool health;
  final List<String> details;
  @override
  State<LifeCoach> createState() => _LifeCoachState();
}

class _LifeCoachState extends State<LifeCoach>
    with AutomaticKeepAliveClientMixin {
  Json reply = {};
  final question = TextEditingController();
  String error = '';
  final resultKey = GlobalKey();
  String pending = '',
      operation = '',
      submitted = '',
      answer = '',
      source = '',
      note = '';
  bool prompted = false;
  bool get busy => pending.isNotEmpty;
  @override
  bool get wantKeepAlive => true;
  int revision = 0;
  Json get profile =>
      widget.healthState?.profile() ?? reply['profile'] as Json? ?? {};
  bool get health => widget.health;
  Json get contextData {
    final now = DateTime.now();
    return {
      'days': widget.days.reversed
          .take(90)
          .toList()
          .reversed
          .map((d) => {'day': d['day'], 'values': d['values']})
          .toList(),
      'period':
          "${widget.days.lastOrNull?['day'] ?? _healthDate(now)} ${now.hour < 12 ? 'AM' : 'PM'}",
      'context': widget.details
          .map((s) => String.fromCharCodes(s.runes.take(80)))
          .toList(),
    };
  }

  @override
  void initState() {
    super.initState();
    unawaited(request('read'));
  }

  @override
  void didUpdateWidget(LifeCoach oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.days.lastOrNull?['day'] != widget.days.lastOrNull?['day'] ||
        oldWidget.api != widget.api ||
        oldWidget.health != health) {
      // An in-flight result belongs to the previous account or day.
      reply = {};
      pending = '';
      question.clear();
      clearResult();
      unawaited(request('read'));
    }
  }

  @override
  void dispose() {
    question.dispose();
    super.dispose();
  }

  void clearResult() {
    operation = submitted = answer = source = note = '';
  }

  void reveal(int seq) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted ||
          seq != revision ||
          ModalRoute.of(context)?.isCurrent == false) {
        return;
      }
      final anchor = resultKey.currentContext;
      if (anchor == null) {
        return;
      }
      unawaited(
        Scrollable.ensureVisible(
          anchor,
          alignment: .15,
          duration: MediaQuery.disableAnimationsOf(context)
              ? Duration.zero
              : const Duration(milliseconds: 220),
          curve: Curves.easeOut,
        ),
      );
    });
  }

  Future<void> request(String op, {Json? settings}) async {
    if (busy) {
      return;
    }
    final explicit = op == 'ask' || op == 'brief';
    final text = op == 'ask' ? question.text.trim() : '';
    if (op == 'ask' && text.isEmpty) {
      return;
    }
    final seq = ++revision;
    if (explicit) {
      FocusScope.of(context).unfocus();
    }
    setState(() {
      pending = op;
      error = '';
      if (explicit) {
        clearResult();
        operation = op;
        submitted = text;
      }
    });
    if (explicit) {
      reveal(seq);
    }
    try {
      final res = await widget.api.post(
        'v1/${health ? 'health' : 'daily'}/coach',
        {
          ...contextData,
          'op': op,
          'version': reply['version'] ?? 0,
          'profile': ?settings,
          if (op == 'ask') 'question': text,
        },
      );
      if (!mounted || seq != revision) {
        return;
      }
      final value = (res['answer'] as String? ?? '').trim();
      final why = (res['reason'] as String? ?? '').trim();
      if (res.isEmpty) {
        throw const ApiFailure('The server returned an empty response.');
      }
      reply = {...reply, ...res};
      if (explicit || op == 'read') {
        answer = value;
        note = why;
        source = switch (res['mode']) {
          'cache' => 'Saved response',
          'local' => 'Local analysis',
          'cloud' => 'Cloud analysis',
          _ => '',
        };
        if (explicit && answer.isEmpty && note.isEmpty) {
          note = op == 'ask'
              ? 'No answer came back. Your question is still here.'
              : 'No briefing came back. Try again in a moment.';
        }
        if (op == 'ask' && answer.isNotEmpty) {
          question.clear();
        }
      } else if (settings?['cloud'] != 'yes' && source != 'Local analysis') {
        clearResult();
      }
      if (op == 'read' && health && !prompted && res['version'] == 0) {
        prompted = true;
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted &&
              seq == revision &&
              ModalRoute.of(context)?.isCurrent == true) {
            unawaited(preferences());
          }
        });
      }
    } catch (e) {
      if (!mounted || seq != revision) {
        return;
      }
      if (op == 'save' && ModalRoute.of(context)?.isCurrent != true) {
        rethrow;
      }
      if (explicit) {
        note = reason(e);
      } else {
        error = reason(e);
      }
    } finally {
      if (mounted && seq == revision) {
        setState(() => pending = '');
        if (explicit || error.isNotEmpty) {
          reveal(seq);
        }
      }
    }
  }

  Future<void> preferences() async {
    final owner = widget.healthState;
    final baseline = Json.of(profile);
    final version = owner?.version() ?? reply['version'] ?? 0;
    final draft = <String, dynamic>{'mode': 'Normal', ...profile};
    final labels = {
      'goal': health ? 'Your main goal' : 'Your priority',
      if (health) ...{
        'gender': 'Gender',
        'height': 'Height · cm',
        'weight': 'Weight · kg',
        'sleep': 'Sleep goal · h',
        'wellbeing': 'What helps you recharge?',
        'devices': 'Watch or tracking devices',
        'training': 'Weekly workout sessions',
        'time': 'Available workout minutes',
        'experience': 'Training experience',
        'equipment': 'Equipment',
        'diet': 'Diet and allergies',
        'routine': 'Lifestyle and availability',
      } else ...{
        'routine': 'Typical work hours',
        'focus': 'Focus goal · minutes',
        'screen': 'Screen time target · minutes',
        'limits': 'Distractions to avoid',
      },
      'experiment': 'Habit you are testing',
      'feedback': 'What has worked or needs to change?',
    };
    draft['outcome'] ??= health ? 'sleep' : 'focus';
    draft['duration'] ??= '14';
    draft['weekend'] ??= 'sat-sun';
    await privateSheet(
      context,
      health ? 'Personalize Health' : 'Personalize Daily',
      (refresh) {
        Widget toggle(String key, String title, {bool disabled = false}) =>
            SwitchListTile.adaptive(
              contentPadding: EdgeInsets.zero,
              title: Text(title),
              value: draft[key] == 'yes',
              onChanged: disabled
                  ? null
                  : (enabled) {
                      draft[key] = enabled ? 'yes' : 'no';
                      refresh();
                    },
            );
        return [
          Text(
            'All fields are optional. Edit your preferences at any time.',
            style: muted,
          ),
          gap(14),
          for (final k in ['goal', health ? 'sleep' : 'focus'])
            input(draft, k, labels[k]!, optional: true),
          if (health)
            ExpansionTile(
              title: const Text('About you'),
              children: [
                for (final k in [
                  'gender',
                  'height',
                  'weight',
                  'diet',
                  'wellbeing',
                  'devices',
                ])
                  input(draft, k, labels[k]!, optional: true),
              ],
            ),
          ExpansionTile(
            title: Text(
              health ? 'Training and schedule' : 'Schedule and limits',
            ),
            children: [
              for (final k
                  in health
                      ? [
                          'time',
                          'training',
                          'experience',
                          'equipment',
                          'routine',
                        ]
                      : ['routine', 'screen', 'limits'])
                input(draft, k, labels[k]!, optional: true),
              pick(draft, 'weekend', 'Weekend', const {
                'sat-sun': 'Saturday and Sunday',
                'fri-sat': 'Friday and Saturday',
              }, (_) => refresh()),
              pick(draft, 'mode', 'Routine', {
                for (final x in [
                  'Normal',
                  'Travel',
                  'Vacation',
                  'Exams',
                  'Intensive work',
                  'Ramadan',
                  'Recovery',
                  'Custom',
                ])
                  x: x,
              }, (_) => refresh()),
            ],
          ),
          ExpansionTile(
            title: const Text('Experiment and feedback'),
            children: [
              if (!health)
                input(
                  draft,
                  'screen',
                  'Screen target · minutes',
                  numeric: true,
                  optional: true,
                ),
              input(draft, 'experiment', labels['experiment']!, optional: true),
              TextButton.icon(
                icon: const Icon(Icons.calendar_month),
                label: Text('Start · ${draft['start'] ?? 'Choose date'}'),
                onPressed: () async {
                  final d = await showDatePicker(
                    context: context,
                    firstDate: DateTime(2000),
                    lastDate: DateTime.now(),
                    initialDate: DateTime.now(),
                  );
                  if (d != null && mounted) {
                    draft['start'] = _healthDate(d);
                    refresh();
                  }
                },
              ),
              input(
                draft,
                'duration',
                'Duration · 3–30 days',
                numeric: true,
                optional: true,
              ),
              pick(draft, 'outcome', 'Outcome', {
                for (final key
                    in health
                        ? ['sleep', 'exercise', 'steps', 'protein', 'water']
                        : ['focus', 'work', 'screen', 'planned'])
                  key: _healthLabel(key),
              }, (_) => refresh()),
              const Text(
                'Compares matched weekdays with the preceding period. Clear the habit name to end the experiment.',
              ),
              input(draft, 'feedback', labels['feedback']!, optional: true),
              input(
                draft,
                'hide',
                'Mute words in advice · comma separated',
                optional: true,
              ),
              SwitchListTile.adaptive(
                title: const Text('Pause advice for a day'),
                value:
                    DateTime.tryParse(draft['resumeTips'] ?? '')
                        ?.isAfter(DateTime.now()) ==
                    true,
                onChanged: (v) {
                  draft['resumeTips'] = v
                      ? DateTime.now()
                            .toUtc()
                            .add(const Duration(days: 1))
                            .toIso8601String()
                      : '';
                  refresh();
                },
              ),
            ],
          ),
          ExpansionTile(
            title: const Text('Privacy and cloud analysis'),
            children: [
              toggle(
                'share',
                'Include available Daily and Health metrics in this briefing',
              ),
              gap(12),
              Text('Cloud analysis', style: heading),
              const Text(
                'When enabled, LifeOS sends your relevant profile, activity details (including named places, calendar titles, apps and website domains in Daily), measurements and questions to Cloudflare Workers AI. Enable this separately for each app.',
              ),
              if (reply['configured'] != true)
                Text(
                  'Cloud analysis is unavailable on this server. Local insights still work.',
                  style: muted,
                ),
              toggle(
                'cloud',
                'Use Cloudflare for briefings and questions',
                disabled:
                    reply['configured'] != true && draft['cloud'] != 'yes',
              ),
              if (draft['cloud'] == 'yes')
                toggle(
                  'events',
                  health
                      ? 'Brief me when sleep or workout data changes'
                      : 'Brief me after significant focus time',
                ),
              if (!health && draft['cloud'] == 'yes')
                toggle(
                  'routes',
                  'For travel questions, include up to ten precise locations with timestamps from the last day',
                ),
              if (health && draft['cloud'] == 'yes')
                toggle(
                  'photo',
                  'Send a resized copy of each meal photo to Cloudflare for food and portion estimates',
                ),
            ],
          ),
        ];
      },
      () async {
        if (!mounted || busy) {
          throw const ApiFailure('Reopen your preferences to continue.');
        }
        if (owner != null) {
          if (!owner.active()) {
            throw const ApiFailure('Unlock Health to continue.');
          }
          await owner.submit({
            'action': 'coach',
            'op': 'save',
            'version': version,
            'profile': draft,
            '_base': baseline,
          });
          if (mounted && owner.active() && owner.synced()) {
            await request('read');
          }
        } else {
          await request('save', settings: draft);
        }
      },
    );
  }

  Future<void> respond(String topic, String choice) => request(
    'save',
    settings: {
      ...profile,
      'response/$topic': choice.isEmpty
          ? ''
          : '$choice · ${_healthDate(DateTime.now())}',
    },
  );

  Widget recommendation(String line, String? topic) {
    final saved = (profile['response/$topic'] as String? ?? '')
        .split(' · ')
        .first;
    return Padding(
      padding: const EdgeInsets.only(top: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(line, style: const TextStyle(height: 1.5)),
          if (topic != null)
            Wrap(
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                Text(saved.isEmpty ? 'Was this helpful?' : saved, style: muted),
                gapX(4),
                for (final (label, icon) in [
                  ('Helped', Icons.thumb_up_alt_outlined),
                  ('Unhelpful', Icons.thumb_down_alt_outlined),
                ])
                  IconButton(
                    tooltip: saved == label ? 'Undo $label' : label,
                    iconSize: 18,
                    isSelected: saved == label,
                    icon: Icon(icon),
                    selectedIcon: Icon(
                      label == 'Helped' ? Icons.thumb_up : Icons.thumb_down,
                      color: mint,
                    ),
                    onPressed: busy
                        ? null
                        : () => respond(topic, saved == label ? '' : label),
                  ),
                PopupMenuButton<String>(
                  enabled: !busy,
                  tooltip: 'More feedback for $topic',
                  icon: const Icon(Icons.more_horiz, size: 20),
                  onSelected: (v) => respond(topic, v),
                  itemBuilder: (_) => [
                    for (final (id, label) in [
                      ('Accepted', 'Accept suggestion'),
                      ('Tried', 'Tried it'),
                      ('Kept', 'Kept it up'),
                      ('Defer', 'Remind me later'),
                      ('Dismiss', 'Hide this topic'),
                      if (saved.isNotEmpty) ('', 'Reset feedback'),
                    ])
                      PopupMenuItem(value: id, child: Text(label)),
                  ],
                ),
              ],
            ),
        ],
      ),
    );
  }

  Widget result(Color tint, bool cloud) {
    final loading = pending == 'ask' || pending == 'brief';
    final failed = !loading && answer.isEmpty;
    final asking = operation == 'ask';
    final title = loading
        ? (asking ? 'Finding your answer…' : 'Preparing your briefing…')
        : failed
        ? (asking ? 'Couldn’t answer this question' : 'Briefing unavailable')
        : (asking ? 'Your answer' : 'Your briefing');
    return Semantics(
      liveRegion: true,
      child: Container(
        padding: const EdgeInsetsDirectional.fromSTEB(14, 6, 10, 14),
        decoration: BoxDecoration(
          color: surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(
            color: (failed ? amber : tint).withValues(alpha: .4),
          ),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Icon(
                  failed
                      ? Icons.info_outline
                      : asking
                      ? Icons.chat_bubble_outline
                      : Icons.auto_awesome_outlined,
                  color: failed ? amber : tint,
                  size: 18,
                ),
                gapX(8),
                Expanded(child: Text(title, style: labelStyle)),
                if (!loading)
                  IconButton(
                    onPressed: () => setState(clearResult),
                    tooltip: 'Dismiss response',
                    icon: const Icon(Icons.close, size: 18),
                  ),
              ],
            ),
            if (submitted.isNotEmpty) ...[
              gap(4),
              Text(submitted, style: muted),
              gap(8),
            ],
            if (loading) ...[
              gap(12),
              const LinearProgressIndicator(minHeight: 2),
            ],
            if (answer.isNotEmpty)
              SelectableText(
                answer,
                style: TextStyle(color: fg, height: 1.5, fontSize: 15),
              ),
            if (source.isNotEmpty && answer.isNotEmpty) ...[
              gap(8),
              Text(source, style: muted),
            ],
            if (note.isNotEmpty) ...[
              gap(6),
              Text(note, style: failed ? null : muted),
            ],
            if (failed && operation.isNotEmpty && (!asking || cloud))
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  onPressed: busy
                      ? null
                      : () {
                          if (asking && question.text.trim() != submitted) {
                            return;
                          }
                          unawaited(request(operation));
                        },
                  icon: const Icon(Icons.refresh, size: 18),
                  label: const Text('Try again'),
                ),
              ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    super.build(context);
    final advice = (reply['advice'] as List? ?? []).cast<String>();
    final topics = (reply['topics'] as List? ?? []).cast<String>();
    final reactions = (reply['reactions'] as List? ?? []).cast<String>();
    final patterns = (reply['patterns'] as List? ?? []).cast<String>();
    final tint = health ? mint : blue;
    final cloud = reply['configured'] == true && profile['cloud'] == 'yes';
    final weekly = <String, Json>{
      for (final entry in (reply['stats'] as Json? ?? {}).entries)
        if (entry.value is Json && entry.value['weeklyMean'] is num)
          entry.key: entry.value,
    };
    return Container(
      margin: EdgeInsets.symmetric(vertical: 10, horizontal: health ? 0 : 12),
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 6),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(22),
        border: Border.all(color: tint.withValues(alpha: .24)),
        gradient: LinearGradient(
          colors: [
            Color.alphaBlend(tint.withValues(alpha: .12), surface),
            surface,
          ],
          end: Alignment.bottomRight,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Icon(
                health ? Icons.favorite_border : Icons.wb_sunny_outlined,
                color: tint,
                size: 22,
              ),
              gapX(9),
              Expanded(
                child: Text(
                  health ? 'Health briefing' : 'Daily briefing',
                  style: heading,
                ),
              ),
              IconButton(
                tooltip: health
                    ? 'Health profile and intelligence'
                    : 'Daily intelligence preferences',
                onPressed: busy ? null : preferences,
                icon: const Icon(Icons.tune),
              ),
            ],
          ),
          if (pending == 'read' || pending == 'save')
            const LinearProgressIndicator(minHeight: 2),
          if (reply.isNotEmpty) ...[
            LayoutBuilder(
              builder: (context, box) {
                final button = FilledButton.icon(
                  onPressed: busy ? null : () => request('brief'),
                  icon: const Icon(Icons.auto_awesome_outlined, size: 18),
                  label: const Text('Get a briefing'),
                  style: FilledButton.styleFrom(
                    backgroundColor: tint,
                    foregroundColor: _light
                        ? Colors.white
                        : const Color(0xff0d1a29),
                  ),
                );
                final field = TextField(
                  controller: question,
                  enabled: !busy,
                  onChanged: (_) {
                    if (operation == 'ask' && answer.isEmpty) {
                      setState(clearResult);
                    }
                  },
                  textInputAction: TextInputAction.send,
                  onSubmitted: (_) => request('ask'),
                  maxLength: 180,
                  decoration: InputDecoration(
                    hintText: health
                        ? 'Ask about your health'
                        : 'Ask about your day',
                    counterText: '',
                    suffixIcon: ValueListenableBuilder<TextEditingValue>(
                      valueListenable: question,
                      builder: (_, value, _) => IconButton(
                        tooltip: 'Ask',
                        onPressed: busy || value.text.trim().isEmpty
                            ? null
                            : () => request('ask'),
                        icon: const Icon(Icons.arrow_circle_up, size: 28),
                        color: tint,
                      ),
                    ),
                  ),
                );
                if (cloud &&
                    box.maxWidth >= 480 &&
                    MediaQuery.textScalerOf(context).scale(14) <= 20) {
                  return Row(
                    children: [
                      button,
                      gapX(12),
                      Expanded(child: field),
                    ],
                  );
                }
                return Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    button,
                    if (cloud) ...[gap(10), field],
                  ],
                );
              },
            ),
            if (!cloud)
              TextButton(
                onPressed: busy ? null : preferences,
                child: Text(
                  reply['configured'] == true
                      ? 'Personalize or enable cloud questions'
                      : 'Personalize local insights',
                ),
              )
            else if (health) ...[
              gap(8),
              Text(
                'For information only. Check important advice with your clinician.',
                style: muted,
              ),
            ],
          ],
          Column(
            key: resultKey,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (error.isNotEmpty) ...[
                Text(error, style: TextStyle(color: coral)),
                if (reply.isEmpty)
                  TextButton(
                    onPressed: busy ? null : () => request('read'),
                    child: const Text('Try again'),
                  ),
              ],
              if (operation.isNotEmpty ||
                  answer.isNotEmpty ||
                  note.isNotEmpty) ...[
                gap(12),
                result(tint, cloud),
              ],
            ],
          ),
          if (advice.isNotEmpty && answer.isEmpty)
            recommendation(advice.first, topics.firstOrNull)
          else if (reply.isNotEmpty && answer.isEmpty && !busy && note.isEmpty)
            Text(
              profile['goal'] ?? 'Insights appear as you build a history.',
              style: muted,
            ),
          if (weekly.isNotEmpty ||
              advice.length > (answer.isEmpty ? 1 : 0) ||
              patterns.isNotEmpty ||
              reactions.isNotEmpty ||
              reply['goal'] != null)
            ExpansionTile(
              tilePadding: EdgeInsets.zero,
              shape: const Border(),
              title: Text('Trends and recommendations', style: labelStyle),
              expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (weekly.isNotEmpty) ...[
                  Text('Weekly averages', style: labelStyle),
                  Text('Recorded days only', style: muted),
                  gap(10),
                  _CoachMetricTiles(weekly),
                  gap(12),
                ],
                for (var i = answer.isEmpty ? 1 : 0; i < advice.length; i++)
                  recommendation(advice[i], topics.elementAtOrNull(i)),
                for (final line in patterns)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 10),
                    child: Text(line),
                  ),
                if (reply['goal'] != null) ...[
                  Text(reply['goal']['text']),
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => request(
                            'save',
                            settings: {
                              ...profile,
                              reply['goal']['key']: reply['goal']['value'],
                            },
                          ),
                    child: const Text('Accept target'),
                  ),
                ],
                if (reactions.isNotEmpty) ...[
                  Text('Saved feedback', style: labelStyle),
                  for (final line in reactions)
                    Row(
                      children: [
                        Expanded(child: Text(titleCase(line), style: muted)),
                        IconButton(
                          tooltip:
                              'Reset feedback for ${line.split(" · ").first}',
                          onPressed: busy
                              ? null
                              : () => respond(line.split(" · ").first, ''),
                          icon: const Icon(Icons.undo, size: 18),
                        ),
                      ],
                    ),
                ],
              ],
            ),
          _Recaps(widget.api, health),
        ],
      ),
    );
  }
}

class _CoachMetricTiles extends StatelessWidget {
  const _CoachMetricTiles(this.entries, {this.period});
  final int? period;
  final Map<String, Json> entries;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (_, box) {
        const gutter = 8.0;
        final target = MediaQuery.textScalerOf(context).scale(14) * 8.5;
        final count = ((box.maxWidth + gutter) / (target + gutter))
            .floor()
            .clamp(1, 6);
        final width = (box.maxWidth - (count - 1) * gutter) / count;
        return Wrap(
          spacing: gutter,
          runSpacing: gutter,
          children: [
            for (final (index, entry) in entries.entries.indexed)
              SizedBox(
                width: width,
                child: tile(
                  entry.key,
                  entry.value,
                  [blue, mint, lilac, amber, coral][index % 5],
                ),
              ),
          ],
        );
      },
    );
  }

  Widget tile(String key, Json data, Color tint) {
    final unit = switch (key) {
      'work' ||
      'planned' ||
      'screen' ||
      'focus' ||
      'night' ||
      'social' ||
      'overtime' ||
      'meditation' => 'min',
      'heart' || 'resting heart' => 'bpm',
      'HRV' => 'ms',
      'oxygen' => '%',
      'breathing' => 'breaths/min',
      'steps' || 'kcal' || 'active kcal' => '',
      _ => _healthMetrics[key] ?? '',
    };
    final days = data['observed'];
    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(16),
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [tint.withValues(alpha: .19), tint.withValues(alpha: .045)],
        ),
        border: Border.all(color: tint.withValues(alpha: .22)),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(switch (key) {
              'night' => 'Late screen time',
              'social' => 'Social apps',
              _ => _healthLabel(key),
            }, style: labelStyle),
            gap(4),
            Text(
              '${_healthValue(data["weeklyMean"])} $unit'.trim(),
              style: heading.copyWith(
                color: tint,
                fontSize: 21,
                fontWeight: FontWeight.w700,
              ),
            ),
            gap(4),
            Text(
              period == null
                  ? '$days ${days == 1 ? "day" : "days"}'
                  : '$days/$period days',
              style: muted,
            ),
            if (data['total'] != null) ...[
              Text('${_healthValue(data["total"])} total', style: muted),
              Text('High · ${_healthValue(data["best"])}', style: muted),
            ],
            if (data['baseline'] != null)
              Text('Earlier · ${_healthValue(data["baseline"])}', style: muted),
          ],
        ),
      ),
    );
  }
}

Widget _signals(Json snapshot, Json values) {
  final readings = rows(snapshot['readings']);
  final pulse = rows(snapshot['heartSamples']);
  final stages = [
    'Deep',
    'Light',
    'REM',
    'Awake',
  ].where((k) => number(values[k]) > 0).toList();
  if (snapshot['sourcesLocked'] == true) {
    return Text(
      'Unlock Daily to include wearable data synced through Daily.',
      style: muted,
    );
  }
  if (readings.isEmpty &&
      pulse.isEmpty &&
      stages.isEmpty &&
      rows(snapshot["sessions"]).isEmpty) {
    return const SizedBox.shrink();
  }
  final peak = pulse.fold<double>(1, (a, x) => math.max(a, number(x['bpm'])));
  return Card(
    child: ExpansionTile(
      title: const Text('Recovery & device readings'),
      leading: Icon(Icons.monitor_heart_outlined, color: mint),
      childrenPadding: const EdgeInsets.all(15),
      children: [
        if (stages.isNotEmpty) ...[
          Text('Sleep stages', style: heading),
          gap(10),
          ClipRRect(
            borderRadius: BorderRadius.circular(8),
            child: Row(
              children: [
                for (final (i, key) in stages.indexed)
                  Expanded(
                    flex: math.max(1, number(values[key]).round()),
                    child: Container(
                      height: 14,
                      color: [mint, blue, amber, coral][i],
                    ),
                  ),
              ],
            ),
          ),
          gap(6),
          Wrap(
            spacing: 12,
            children: [
              for (final k in stages)
                Text('$k · ${number(values[k]).round()} min'),
            ],
          ),
        ],
        for (final session in rows(snapshot["sessions"])) ...[
          gap(14),
          Text(
            '${session["name"]} · ${DateFormat.Hm().format(_dyDate(session["at"]))} – ${DateFormat.Hm().format(_dyDate(session["end"]))}',
            style: heading,
          ),
          if (number(session['sets']) > 0)
            Text(
              '${session["sets"]} logged sets · Overlapping activity counted once',
              style: muted,
            ),
          Wrap(
            spacing: 10,
            children: [
              for (final m in session['metrics'] as List? ?? []) Text('$m'),
            ],
          ),
        ],
        if (pulse.isNotEmpty) ...[
          gap(16),
          Text('Heart rate · hourly mean', style: heading),
          SizedBox(
            height: 114,
            child: ListView(
              scrollDirection: Axis.horizontal,
              children: [
                for (final p in pulse)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 4),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        Text('${number(p['bpm']).round()}', style: muted),
                        Container(
                          width: 18,
                          height: 68 * number(p['bpm']) / peak,
                          decoration: BoxDecoration(
                            color: coral,
                            borderRadius: BorderRadius.circular(8),
                          ),
                        ),
                        Text(
                          DateFormat.Hm().format(_dyDate(p['at'])),
                          style: muted,
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          ),
        ],
        for (final x in readings)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(x['name']),
            subtitle: Text(
              "${x['source']} · ${DateFormat.MMMd().format(_dyDate(x['at']))}",
            ),
            trailing: Text(x['value']),
          ),
      ],
    ),
  );
}

class _HealthPlan extends StatefulWidget {
  const _HealthPlan(this.health, {required this.meals, super.key});
  final _HealthState health;
  final bool meals;
  @override
  State<_HealthPlan> createState() => _HealthPlanState();
}

class _HealthPlanState extends State<_HealthPlan> {
  _HealthState get health => widget.health;
  Json state = {},
      form = {
        'name': 'Strength',
        'seconds': '90',
        'reps': '8',
        'load': '0',
        'distance': '0',
      };
  Json get plan => state['plan'] as Json? ?? {};
  Json? get session => plan['workout'] as Json?;
  int offset = 0;
  Timer? ticker;
  bool busy = false;
  String error = '';
  String date = _healthDate(DateTime.now());
  @override
  void initState() {
    super.initState();
    unawaited(send('read'));
  }

  @override
  void dispose() {
    ticker?.cancel();
    super.dispose();
  }

  Future<void> send(String op, [Json? values]) async {
    if (busy || !health.active) {
      return;
    }
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final result = await health.call('planner', {
        'op': op,
        'version': state['version'] ?? 0,
        ...?values,
      });
      if (!mounted || !health.active) {
        return;
      }
      state = result;
      offset =
          number(state['now']).toInt() - DateTime.now().millisecondsSinceEpoch;
      ticker?.cancel();
      if (session != null && !widget.meals) {
        ticker = Timer.periodic(const Duration(seconds: 1), (_) {
          if (mounted) {
            setState(() {});
          }
        });
      }
      if (op == 'finish') {
        form['distance'] = '0';
        await health.run(health.load);
      }
    } catch (e) {
      error = reason(e);
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  String elapsed(int millis) {
    final d = Duration(milliseconds: math.max(0, millis));
    return "${d.inMinutes.toString().padLeft(2, '0')}:${(d.inSeconds % 60).toString().padLeft(2, '0')}";
  }

  Widget button(String label, IconData icon, VoidCallback tap) =>
      TextButton.icon(
        onPressed: busy || state.isEmpty ? null : tap,
        icon: Icon(icon, size: 18),
        label: Text(label),
      );
  String muscle(String exercise) {
    final s = exercise.toLowerCase();
    if (RegExp('squat|leg|lunge|calf|deadlift|hip').hasMatch(s)) {
      return 'Lower body';
    }
    if (RegExp('row|pull|chin|lat |back').hasMatch(s)) {
      return 'Back';
    }
    if (RegExp('bench|chest|push|pec').hasMatch(s)) {
      return 'Chest';
    }
    if (RegExp('shoulder|raise|overhead').hasMatch(s)) {
      return 'Shoulders';
    }
    if (RegExp('curl|tricep|bicep').hasMatch(s)) {
      return 'Arms';
    }
    if (RegExp('plank|crunch|abs|core').hasMatch(s)) {
      return 'Core';
    }
    return 'Other';
  }

  List<Widget> workout() {
    final now = DateTime.now().millisecondsSinceEpoch + offset;
    final w = session;
    final sets = rows(w?['sets']);
    final groups = <String, int>{};
    final last = <String, Json>{};
    for (final x in health.entries) {
      final row = x['entry'];
      if (row['type'] != 'workout') {
        continue;
      }
      for (final s in rows(row['sets'])) {
        last.putIfAbsent(s['exercise'], () => s);
        final group = muscle(s['exercise']);
        groups[group] = math.max(
          groups[group] ?? 0,
          DateTime.parse(row['end']).millisecondsSinceEpoch,
        );
      }
    }
    final previous = last[form['exercise']];
    const routines = {
      'Lower body': ['Squat', 'Lunge', 'Leg press'],
      'Back': ['Row', 'Pull-up', 'Lat pulldown'],
      'Chest': ['Bench press', 'Push-up', 'Chest press'],
      'Shoulders': ['Shoulder press', 'Lateral raise'],
      'Arms': ['Biceps curl', 'Triceps extension'],
      'Core': ['Plank', 'Crunch'],
    };
    final rest = number(w?['rest']).toInt() - now;
    final volume = sets.fold<double>(
      0,
      (a, x) => a + number(x['load']) * number(x['reps']),
    );
    return [
      if (w == null)
        ExpansionTile(
          tilePadding: EdgeInsets.zero,
          shape: const RoundedRectangleBorder(),
          leading: Icon(Icons.timer_outlined, color: mint),
          title: const Text('Freestyle workout'),
          subtitle: Text('Log sets without a plan', style: muted),
          expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            input(form, 'name', 'Session name'),
            FilledButton.icon(
              onPressed: busy || state.isEmpty
                  ? null
                  : () => send('start', {'name': form['name'], 'zone': health.zone}),
              icon: const Icon(Icons.play_arrow),
              label: const Text('Start session'),
            ),
          ],
        )
      else ...[
        Row(
          children: [
            Icon(Icons.fitness_center, color: mint),
            gapX(10),
            Expanded(child: Text(w['name'] ?? 'Live workout', style: heading)),
            Text(elapsed(now - number(w['started']).toInt()), style: heading),
          ],
        ),
        gap(14),
        Text('${sets.length} sets · ${volume.round()} kg lifted', style: muted),
        ExpansionTile(
          title: const Text('Workout music'),
          children: [
            ListTile(
              leading: const Icon(Icons.music_note_outlined),
              title: const Text('Choose from Music'),
              onTap: () async {
                try {
                  final choice = await chooseFocusMusic(context, health.api);
                  if (choice != null && choice.isNotEmpty && mounted) {
                    await startFocusMusic(health.api, choice);
                  }
                } catch (e) {
                  if (mounted) {
                    setState(() => error = reason(e));
                  }
                }
              },
            ),
            FocusMusicVolume(health.api),
          ],
        ),
        if (nativeSupports(NativeService.stepSensor)) _WorkoutPulse(key: ValueKey(w['id'])),
        if (rest > 0)
          button(
            'Rest ${elapsed(rest)} · Skip',
            Icons.timer_outlined,
            () => send('skip', {'id': w['id']}),
          ),
        gap(12),
        if (last.isNotEmpty)
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                for (final e in last.entries.take(10))
                  Padding(
                    padding: const EdgeInsets.only(right: 8),
                    child: ActionChip(
                      label: Text(
                        "${e.key} · ${e.value['reps']} × ${e.value['load']} kg",
                      ),
                      onPressed: () => setState(() {
                        form = {
                          ...form,
                          'exercise': e.key,
                          'reps': e.value['reps'],
                          'load': e.value['load'],
                        };
                      }),
                    ),
                  ),
              ],
            ),
          ),
        gap(8),
        ExpansionTile(
          title: const Text('Choose or swap exercise'),
          children: [
            for (final group in routines.entries)
              ListTile(
                title: Text(group.key),
                subtitle: Wrap(
                  spacing: 6,
                  children: [
                    for (final ex in group.value)
                      ActionChip(
                        label: Text(ex),
                        onPressed: () => setState(
                          () => form = {
                            ...form,
                            'exercise': ex,
                            'load': last[ex]?['load'] ?? '0',
                            'reps': last[ex]?['reps'] ?? '8',
                          },
                        ),
                      ),
                  ],
                ),
              ),
          ],
        ),
        if (previous != null)
          TextButton.icon(
            icon: const Icon(Icons.trending_up),
            label: Text(
              'Try one more rep · ${previous['reps'] + 1} × ${previous['load']} kg',
            ),
            onPressed: () => setState(
              () => form = {
                ...form,
                'reps': previous['reps'] + 1,
                'load': previous['load'],
              },
            ),
          ),
        KeyedSubtree(
          key: ObjectKey(form),
          child: Column(
            children: [
              input(
                form,
                'exercise',
                'Exercise',
                hint: 'Squat, bench press, row',
              ),
              Row(
                children: [
                  Expanded(child: input(form, 'reps', 'Reps', numeric: true)),
                  gapX(12),
                  Expanded(
                    child: input(form, 'load', 'Load · kg', numeric: true),
                  ),
                ],
              ),
              Row(
                children: [
                  Expanded(
                    child: input(form, 'seconds', 'Rest · sec', numeric: true),
                  ),
                  gapX(12),
                  Expanded(
                    child: input(
                      form,
                      'distance',
                      'Cardio · km',
                      numeric: true,
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        FilledButton.icon(
          onPressed: busy
              ? null
              : () => send('set', {
                  'id': w['id'],
                  'set': {
                    'exercise': form['exercise'] ?? '',
                    'reps': number(form['reps']).round(),
                    'load': number(form['load']),
                  },
                  'seconds': number(form['seconds']).round(),
                }),
          icon: const Icon(Icons.add),
          label: const Text('Log set'),
        ),
        Wrap(
          spacing: 7,
          children: [
            if (sets.isNotEmpty)
              button('Undo', Icons.undo, () => send('undo', {'id': w['id']})),
            button(
              'Finish & save',
              Icons.check_circle_outline,
              () => send('finish', {
                'id': w['id'],
                'distance': number(form['distance']),
              }),
            ),
            button('Discard', Icons.delete_outline, () async {
              if (await confirm(
                    context,
                    'Discard workout?',
                    'This removes the active session and its sets.',
                    proceed: 'Discard',
                  ) &&
                  mounted) {
                await send('discard', {'id': w['id']});
              }
            }),
          ],
        ),
        if (sets.isNotEmpty)
          ExpansionTile(
            title: const Text('Completed sets'),
            children: [
              for (final (i, set) in sets.indexed)
                ListTile(
                  title: Text("${i + 1} · ${set['exercise']}"),
                  trailing: Text("${set['reps']} × ${set['load']} kg"),
                ),
            ],
          ),
      ],
      if (groups.isNotEmpty)
        ExpansionTile(
          title: const Text('Time since training'),
          children: [
            CustomPaint(
              size: const Size(260, 160),
              painter: _MuscleMap(groups, now),
            ),
            Text(
              'Coral · under 24 h     Amber · 24–48 h     Mint · over 48 h     Slate · no sets',
              style: muted,
            ),
            for (final group in groups.entries)
              ListTile(
                title: Text(group.key),
                trailing: Text(
                  '${math.max(0, (now - group.value) ~/ 3600000)} h',
                ),
              ),
            Text(
              'Estimated from exercise names. Elapsed time alone cannot establish recovery.',
              style: muted,
            ),
          ],
        ),
    ];
  }

  List<Widget> meals() {
    final choices = <String, Json>{
      for (final x in health.entries)
        if (['meal', 'recipe'].contains(x['entry']['type']))
          x['id']: x['entry'],
    };
    final groceries = <String, double>{};
    final today = _healthDate(DateTime.now());
    final slots = rows(plan['meals']);
    for (final slot in slots) {
      final food = choices[slot['recipe']];
      if (food == null || (slot['day'] as String).compareTo(today) < 0) {
        continue;
      }
      for (final item in rows(food['meal'])) {
        final String key = item['name'];
        groceries[key] =
            (groceries[key] ?? 0) +
            number(item['grams']) / math.max(1, number(food['servings']));
      }
    }
    return [
      ExpansionTile(
        tilePadding: EdgeInsets.zero,
        childrenPadding: const EdgeInsets.symmetric(vertical: 10),
        title: const Text('Meal plan & shopping list'),
        leading: Icon(Icons.shopping_basket_outlined, color: mint),
        children: [
          if (choices.isEmpty)
            const Text('Save a meal or recipe to start planning.')
          else ...[
            ListTile(
              leading: const Icon(Icons.calendar_month),
              title: Text(date),
              onTap: () async {
                final chosen = await showDatePicker(
                  context: context,
                  initialDate: DateTime.parse(date),
                  firstDate: DateTime(2000),
                  lastDate: DateTime(2200),
                );
                if (chosen != null && mounted) {
                  setState(() => date = _healthDate(chosen));
                }
              },
            ),
            gap(12),
            pick(form, 'recipe', 'Choose a saved meal', {
              for (final x in choices.entries) x.key: x.value['name'],
            }, (_) => setState(() {})),
            gap(14),
            button(
              'Add serving',
              Icons.add,
              () => send('plan', {'day': date, 'recipe': form['recipe'] ?? ''}),
            ),
          ],
          for (final slot in slots)
            ListTile(
              title: Text(slot['label']),
              subtitle: Text(slot['day']),
              trailing: IconButton(
                tooltip: 'Remove planned meal',
                icon: const Icon(Icons.close),
                onPressed: busy
                    ? null
                    : () => send('remove', {'id': slot['id']}),
              ),
            ),
          if (groceries.isNotEmpty) ...[
            gap(18),
            Text('Upcoming ingredients', style: heading),
            gap(8),
          ],
          for (final x in groceries.entries)
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              title: Text('${x.key} · ${x.value.round()} g'),
              value: (plan['checked'] as List? ?? []).contains(x.key),
              onChanged: busy ? null : (_) => send('check', {'name': x.key}),
            ),
        ],
      ),
    ];
  }

  @override
  Widget build(BuildContext context) => Card(
    margin: widget.meals ? EdgeInsets.zero : null,
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (busy) const LinearProgressIndicator(minHeight: 2),
          if (error.isNotEmpty)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(error),
              trailing: IconButton(
                icon: const Icon(Icons.refresh),
                tooltip: 'Refresh',
                onPressed: busy ? null : () => send('read'),
              ),
            ),
          if (widget.meals) ...meals() else ...workout(),
        ],
      ),
    ),
  );
}

class _WearablePanel extends StatefulWidget {
  const _WearablePanel(this.page);
  final _HealthState page;
  @override
  State<_WearablePanel> createState() => _WearablePanelState();
}

class _WearablePanelState extends State<_WearablePanel> {
  Json status = {};
  String message = '';
  bool busy = false;
  _HealthState get page => widget.page;
  Future<void> update({String? source, bool? value, bool read = false}) async {
    if (busy || !mounted || !page.active) {
      return;
    }
    setState(() {
      busy = true;
      message = '';
    });
    final owner = sha256
        .convert(
          utf8.encode('daily/${page.api.origin}/${page.grant['member']}'),
        )
        .toString();
    Future<Json> invoke(String action, Json extra) async {
      final v = await _dailyNative.invokeMethod<dynamic>(action, {
        'owner': owner,
        ...extra,
      });
      return jsonDecode(jsonEncode(v ?? {})) as Json;
    }

    try {
      status = await invoke(
        source == null ? 'status' : 'toggle',
        ifSource(source, value),
      );
      if (!mounted || !page.active) {
        return;
      }
      if (source != null && value == true && status[source] != true) {
        message = 'Permission unavailable. Check Health Connect on this phone.';
        return;
      }
      if (!read && source == null) {
        return;
      }
      if (page.snapshot['sourcesLocked'] == true) {
        message = 'Unlock Daily to import sensor readings.';
        return;
      }
      final batch = await invoke('collect', {'body': true});
      if (!mounted || !page.active) {
        return;
      }
      final changes = <Json>[];
      for (final row in rows(batch['items'])) {
        final entry = row['entry'];
        if (!['activity', 'measurement', 'sleep'].contains(entry?['kind']) ||
            entry?['source'] == null) {
          continue;
        }
        changes.add({
          ...row,
          'token': sha256.convert(utf8.encode(jsonEncode(row))).toString(),
        });
      }
      for (int i = 0; i < changes.length && mounted && page.active; i += 50) {
        await page.api.post('v1/daily/sync', {
          'day': _healthDate(DateTime.now()),
          'days': 30,
          'zone': page.zone,
          'changes': changes.skip(i).take(50).toList(),
        });
      }
      if (mounted && page.active) {
        message = changes.isEmpty
            ? 'No recent readings from Health Connect.'
            : 'Health Connect synced.';
        if (changes.isNotEmpty) {
          await page.load();
        }
      }
    } catch (e) {
      message = reason(e);
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  Json ifSource(String? source, bool? value) =>
      source == null ? {} : {'source': source, 'on': value};
  @override
  Widget build(BuildContext context) => ExpansionTile(
    leading: const Icon(Icons.watch_outlined),
    title: const Text('Watches and sensors'),
    subtitle: const Text('Health Connect · sleep, heart rate and activity'),
    onExpansionChanged: (open) {
      if (open) {
        unawaited(update());
      }
    },
    children: [
      if (busy) const LinearProgressIndicator(),
      if (status['healthAvailable'] == false)
        const Text('Connect your watch in Health Connect first.'),
      if (status['automatic'] == true)
        const Text(
          'Changing a sensor pauses background imports. Re-enable them in Daily settings.',
        ),
      for (final source in const {
        'rest': 'Sleep and stages',
        'training': 'Steps and workouts',
        'vitals': 'Heart, oxygen and body',
        'recovery': 'Resting heart rate, breathing and HRV',
        'sleep': 'Estimated sleep · phone activity',
        'movement': 'Walking, running and cycling detection',
        'fallback': 'Sleep estimate from phone usage',
      }.entries)
        SwitchListTile.adaptive(
          title: Text(source.value),
          value: status[source.key] == true,
          onChanged:
              busy ||
                  ([
                        'rest',
                        'training',
                        'vitals',
                        'recovery',
                      ].contains(source.key) &&
                      status['healthAvailable'] == false) ||
                  (source.key == 'fallback' && status['usage'] != true)
              ? null
              : (v) => update(source: source.key, value: v),
        ),
      if (message.isNotEmpty) Text(message),
      TextButton.icon(
        onPressed: busy ? null : () => update(read: true),
        icon: const Icon(Icons.sync),
        label: const Text('Sync now'),
      ),
    ],
  );
}

// Direct Android sensor samples stay ephemeral. Only recent reliable
// foreground observations are presented as a live pulse.
class _WorkoutPulse extends StatefulWidget {
  const _WorkoutPulse({super.key});
  @override
  State<_WorkoutPulse> createState() => _WorkoutPulseState();
}

class _WorkoutPulseState extends State<_WorkoutPulse>
    with WidgetsBindingObserver {
  Timer? poll;
  bool active = false, inFlight = false, visible = true;
  String status = '';
  int bpm = 0, peak = 0;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    stop();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    visible = state == AppLifecycleState.resumed;
    if (!visible) {
      stop();
      if (mounted) {
        setState(() {
          bpm = 0;
        });
      }
    } else if (active) {
      begin();
    }
  }

  void stop() {
    poll?.cancel();
    poll = null;
    unawaited(_dailyNative.invokeMethod<void>('stopPulse').catchError((_) {}));
  }

  void begin() {
    if (!active || !visible || !mounted) {
      return;
    }
    poll?.cancel();
    poll = Timer.periodic(const Duration(seconds: 2), (_) => unawaited(read()));
  }

  Future<void> read({bool request = false}) async {
    if (inFlight || !mounted || !visible) {
      return;
    }
    inFlight = true;
    try {
      final p =
          await _dailyNative.invokeMapMethod<String, dynamic>('pulse', {
            'ask': request,
          }) ??
          {};
      if (!mounted || !visible || !active) {
        return;
      }
      bpm = number(p['bpm']).round();
      if (bpm > 0) {
        peak = math.max(peak, bpm);
      }
      if (p['sensor'] != true) {
        status = 'A direct heart sensor is unavailable. Watch readings appear after Health Connect sync.';
        active = false;
      } else if (p['granted'] != true) {
        status = 'Allow heart sensor access to see a live pulse.';
        active = false;
      } else if (p['active'] == false) {
        status = 'The sensor is unavailable.';
        active = false;
      } else {
        status = bpm > 0
            ? '$bpm bpm · Peak $peak'
            : 'Waiting for a fresh reading';
      }
    } on Object {
      status = 'Heart sensor unavailable';
      active = false;
    } finally {
      inFlight = false;
      if (mounted) {
        if (!active) {
          stop();
        }
        setState(() {});
      }
    }
  }

  @override
  Widget build(BuildContext context) => ListTile(
    contentPadding: EdgeInsets.zero,
    leading: Icon(Icons.favorite, color: bpm > 0 ? coral : mint),
    title: Text(active ? 'Live heart rate' : 'Heart sensor'),
    subtitle: status.isEmpty ? null : Text(status),
    trailing: Switch.adaptive(
      value: active,
      onChanged: (enabled) {
        setState(() {
          active = enabled;
          status = '';
          bpm = 0;
        });
        if (enabled) {
          unawaited(read(request: true));
          begin();
        } else {
          stop();
        }
      },
    ),
  );
}

class _MuscleMap extends CustomPainter {
  const _MuscleMap(this.groups, this.now);
  final Map<String, int> groups;
  final int now;
  Color color(String group) {
    final last = groups[group];
    if (last == null) {
      return const Color(0xff314453);
    }
    final hours = (now - last) ~/ 3600000;
    if (hours < 24) {
      return coral;
    }
    if (hours < 48) {
      return const Color(0xffffcb83);
    }
    return mint;
  }

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 260, size.height / 160);
    final pen = Paint();
    void block(String key, double x, double y, double w, double h) =>
        canvas.drawRRect(
          RRect.fromRectAndRadius(
            Rect.fromLTWH(x, y, w, h),
            const Radius.circular(5),
          ),
          pen..color = color(key),
        );
    for (final back in [false, true]) {
      canvas.save();
      canvas.translate(back ? 185 : 75, 4);
      canvas.drawCircle(
        const Offset(0, 12),
        11,
        pen..color = const Color(0xff698297),
      );
      block(back ? 'Back' : 'Chest', -18, 32, 36, 23);
      block(back ? 'Back' : 'Core', -15, 57, 30, 28);
      for (final side in [-1.0, 1.0]) {
        canvas.save();
        canvas.scale(side, 1);
        canvas.drawPath(
          Path()
            ..moveTo(2, 26)
            ..quadraticBezierTo(26, 23, 30, 40)
            ..lineTo(21, 42)
            ..quadraticBezierTo(20, 30, 2, 30)
            ..close(),
          pen..color = color('Shoulders'),
        );
        block('Arms', 21, 44, 9, 43);
        canvas.drawPath(
          Path()
            ..moveTo(1, 88)
            ..lineTo(16, 88)
            ..lineTo(12, 148)
            ..lineTo(4, 148)
            ..close(),
          pen..color = color('Lower body'),
        );
        canvas.restore();
      }
      canvas.restore();
    }
  }

  @override
  bool shouldRepaint(_MuscleMap old) =>
      old.groups != groups || old.now ~/ 3600000 != now ~/ 3600000;
}

class _Recaps extends StatefulWidget {
  const _Recaps(this.api, this.health);
  final LedgerApi api;
  final bool health;
  @override
  State<_Recaps> createState() => _RecapsState();
}

class _RecapsState extends State<_Recaps> {
  bool busy = false;
  String error = '';
  Json report = {};
  Future<void> review(String period) async {
    setState(() {
      busy = true;
      error = '';
      report = {};
    });
    try {
      final zone =
          context.findAncestorStateOfType<_DailyState>()?.zone ??
          context.findAncestorStateOfType<_HealthState>()?.zone ??
          'UTC';
      report = await widget.api.post(
        'v1/${widget.health ? "health" : "daily"}/recaps',
        {'period': period, 'zone': zone},
      );
    } catch (e) {
      error = reason(e);
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) => ExpansionTile(
    tilePadding: EdgeInsets.zero,
    title: Text('Personal recaps', style: labelStyle),
    expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Wrap(
        spacing: 8,
        children: [
          for (final period in [
            'Week',
            'Month',
            'Last month',
            'Year',
            'Last year',
          ])
            ActionChip(
              label: Text(period),
              onPressed: busy ? null : () => review(period),
            ),
        ],
      ),
      if (error != '') Text(error),
      if (busy) const LinearProgressIndicator(),
      if (report['days'] != null) ...[
        Text(
          '${report["from"]} – ${report["to"]} · Daily averages on recorded days',
          style: muted,
        ),
        if (rows(report['metrics']).isEmpty)
          const Text('No records for this period.'),
        if (rows(report['metrics']).isNotEmpty) ...[
          gap(12),
          _CoachMetricTiles({
            for (final m in rows(report['metrics']))
              m['metric']: {
                'weeklyMean': m['mean'],
                'observed': m['observed'],
                if (const {
                  'steps',
                  'exercise',
                  'work',
                  'focus',
                  'completed',
                  'screen',
                }.contains(m['metric'])) ...{
                  'total': m['total'],
                  'best': m['best'],
                },
              },
          }, period: report['days']),
        ],
      ],
    ],
  );
}

class _DayPreview extends StatefulWidget {
  const _DayPreview(this.page);
  final _DailyState page;
  @override
  State<_DayPreview> createState() => _DayPreviewState();
}

class _DayPreviewState extends State<_DayPreview> {
  final selected = <String>{};
  final params = <String, int>{
    'from': 9,
    'to': 20,
    'minutes': 0,
    'workout': 0,
    'buffer': 10,
  };
  Json data = {};
  String info = '';
  bool busy = false;
  DateTime day = DateTime.now();
  Future<void> run({bool apply = false}) async {
    setState(() {
      busy = true;
      info = '';
      data = {};
    });
    final page = widget.page;
    try {
      final answer = await page.room.call('agenda', {
        ...params,
        'day': _healthDate(day),
        'zone': page.zone,
        'apply': apply ? selected.toList() : <String>[],
      });
      if (!mounted || !page.active) {
        return;
      }
      selected.clear();
      if (apply) {
        info = '${answer["added"]} calendar blocks added.';
        await page.load();
      } else {
        data = answer;
      }
    } catch (e) {
      info = reason(e);
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  String time(int ms) =>
      TimeOfDay.fromDateTime(DateTime.fromMillisecondsSinceEpoch(ms))
          .format(context);
  @override
  Widget build(BuildContext context) => Card(
    child: ExpansionTile(
      leading: const Icon(Icons.event_available_outlined),
      title: const Text('Find time for tasks and training'),
      childrenPadding: const EdgeInsets.all(14),
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          'Preview free windows around your calendar. Only selected blocks will be added.',
          style: muted,
        ),
        TextButton.icon(
          onPressed: busy
              ? null
              : () async {
                  final now = DateTime.now();
                  final date = await showDatePicker(
                    context: context,
                    initialDate: day.isBefore(now) ? now : day,
                    firstDate: now,
                    lastDate: now.add(const Duration(days: 365)),
                  );
                  if (mounted && date != null) {
                    setState(() {
                      day = date;
                      data = {};
                    });
                  }
                },
          icon: const Icon(Icons.calendar_today),
          label: Text(_healthDate(day)),
        ),
        Wrap(
          spacing: 10,
          runSpacing: 8,
          children: [
            for (final option in [
              ('from', 'From · hour'),
              ('to', 'Until · hour'),
              ('buffer', 'Travel · min'),
              ('minutes', 'Task · 0 auto'),
              ('workout', 'Workout · min'),
            ])
              SizedBox(
                width: 138,
                child: TextFormField(
                  initialValue: '${params[option.$1]}',
                  enabled: !busy,
                  keyboardType: TextInputType.number,
                  decoration: InputDecoration(labelText: option.$2),
                  onChanged: (v) => setState(() {
                    params[option.$1] = int.tryParse(v) ?? 0;
                    data = {};
                  }),
                ),
              ),
          ],
        ),
        TextButton(
          onPressed: busy ? null : () => run(),
          child: Text(busy ? 'Working…' : 'Preview day'),
        ),
        for (final message in data['warnings'] as List? ?? [])
          Text('$message', style: muted),
        for (final x in rows(data['choices']))
          CheckboxListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${time(x["start"])} – ${time(x["end"])} · ${x["title"]}',
            ),
            subtitle: Text(x['why']),
            value: selected.contains(x['key']),
            onChanged: (v) => setState(() {
              if (v == true) {
                selected.add(x['key']);
              } else {
                selected.remove(x['key']);
              }
            }),
          ),
        if (rows(data['choices']).isNotEmpty)
          FilledButton(
            onPressed: selected.isEmpty || busy ? null : () => run(apply: true),
            child: const Text('Add selected blocks'),
          ),
        if (info.isNotEmpty) Text(info),
      ],
    ),
  );
}
