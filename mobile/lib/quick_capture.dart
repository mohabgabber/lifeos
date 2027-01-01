part of 'main.dart';

Future<void> _quickCapture(
  BuildContext context,
  LedgerApi api, {
  String? initialKind,
  String? initialTitle,
  String? initialQuantity,
  DateTime? initialDate,
}) async {
  if (api.token.isEmpty || _cinemaCompact.value) return;
  final session = context.findAncestorStateOfType<_SessionState>();
  if (session != null &&
      (!session.access.allowDevice() ||
          const [
            'recheck',
            'disabled',
            'device',
            'unlock',
          ].contains(session.route))) {
    return;
  }
  await showDialog<void>(
    context: context,
    barrierDismissible: false,
    builder: (_) => _QuickEntry(
      api,
      initialKind: initialKind,
      initialTitle: initialTitle,
      initialQuantity: initialQuantity,
      initialDate: initialDate,
    ),
  );
}

class _QuickEntry extends StatefulWidget {
  const _QuickEntry(
    this.api, {
    this.initialKind,
    this.initialTitle,
    this.initialQuantity,
    this.initialDate,
  });
  final LedgerApi api;
  final String? initialKind, initialTitle, initialQuantity;
  final DateTime? initialDate;
  @override
  State<_QuickEntry> createState() => _QuickEntryState();
}

class _QuickEntryState extends State<_QuickEntry> {
  static const types = {
    'Task': Icons.task_alt,
    'Event': Icons.calendar_month_outlined,
    'Expense': Icons.wallet_outlined,
    'Weight': Icons.monitor_weight_outlined,
    'Water': Icons.water_drop_outlined,
    'Meal': Icons.restaurant,
    'Mood': Icons.mood,
  };
  LedgerApi get api => widget.api;
  late final session = api.token;
  late final revision = api.accessRevision;
  bool get active =>
      mounted &&
      session.isNotEmpty &&
      api.token == session &&
      api.accessRevision == revision;
  final title = TextEditingController(),
      quantity = TextEditingController(),
      grams = TextEditingController(),
      duration = TextEditingController(text: '30');
  String key = requestKey(), kind = 'Task', error = '';
  bool busy = false;
  DateTime eventTime = DateTime.now();
  List<Json> accounts = [];
  int? mood, stress;
  String? account;
  @override
  void initState() {
    super.initState();
    title.text = widget.initialTitle ?? '';
    eventTime = widget.initialDate ?? DateTime.now();
    if (widget.initialKind != null) {
      unawaited(change(widget.initialKind!));
      if (widget.initialQuantity != null) {
        quantity.text = widget.initialQuantity!;
      }
    }
  }

  @override
  void dispose() {
    for (final f in [title, quantity, grams, duration]) {
      f.dispose();
    }
    super.dispose();
  }

  Future<void> change(String type) async {
    if (busy || kind == type) return;
    setState(() {
      kind = type;
      error = '';
      key = requestKey();
      quantity.text = type == 'Water' ? '250' : '';
    });
    if (type != 'Expense') return;
    setState(() => busy = true);
    try {
      final s = await api.request('state');
      if (!active) return;
      if (s['records'] == null) {
        throw const ApiFailure('Unlock Finance to add an expense.');
      }
      accounts = rows(s['records'])
          .where(
            (x) =>
                x['kind'] == 'account' &&
                x['archived'] != true &&
                x['owner'] == s['me']?['id'] &&
                (s['me']?['restricted'] != true ||
                    (x['visibility'] ?? 'private') == 'private'),
          )
          .toList();
      account = accounts.firstOrNull?['id'];
      if (accounts.isEmpty) {
        throw const ApiFailure('Add your first account in Finance.');
      }
    } catch (e) {
      error = reason(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> save() async {
    if (!active || busy) return;
    final target = switch (kind) {
      'Task' || 'Event' => 'daily',
      'Expense' => 'finance',
      'Weight' || 'Water' || 'Meal' || 'Mood' => 'health',
      _ => throw StateError('Unknown capture type'),
    };
    if (_focusLimits(api).blocks(target, _wallClock())) {
      setState(() => error = 'Unavailable during this focus session.');
      return;
    }
    setState(() {
      error = '';
      busy = true;
    });
    try {
      final name = title.text.trim(),
          q = double.tryParse(quantity.text.trim()),
          now = DateTime.now();
      var zone = (api.preferences.value['timeZone'] ?? '').toString();
      if (!windowsClient &&
          const ['Meal', 'Water', 'Task', 'Event'].contains(kind)) {
        try {
          zone =
              await _healthPlatform
                  .invokeMethod<String>('zone')
                  .timeout(const Duration(seconds: 2)) ??
              zone;
        } on Object {
          /* use saved zone */
        }
      }
      if (!active) return;
      if (zone.isEmpty || zone.startsWith('GMT+') || zone.startsWith('GMT-')) {
        zone = 'UTC';
      }
      if (!['Water', 'Weight', 'Mood'].contains(kind) && name.isEmpty) {
        throw const ApiFailure('Enter a title.');
      }
      if (['Expense', 'Weight', 'Meal', 'Water'].contains(kind) &&
          (q == null || q <= 0 || !q.isFinite)) {
        throw const ApiFailure('Enter a positive amount.');
      }
      switch (kind) {
        case 'Task':
        case 'Event':
          final start = kind == 'Event' || kind == 'Task' ? eventTime : now;
          final span = kind == 'Task' ? 0 : int.tryParse(duration.text);
          if (span == null || kind == 'Event' && (span < 1 || span > 1440)) {
            throw const ApiFailure('Choose 1 to 1,440 minutes.');
          }
          await api.post('v1/daily/sync', {
            'day': day(start),
            'zone': zone,
            'days': 1,
            'separate': true,
            'changes': [
              {
                'token': key,
                'entry': {
                  'kind': kind.toLowerCase(),
                  'source': 'manual',
                  'title': name,
                  'start': start.millisecondsSinceEpoch,
                  'end': start
                      .add(Duration(minutes: span))
                      .millisecondsSinceEpoch,
                  'zone': zone,
                },
              },
            ],
          });
        case 'Expense':
          final selected = accounts
              .where((a) => a['id'] == account)
              .firstOrNull;
          if (selected == null) throw const ApiFailure('Select an account.');
          await api.post('records', {
            'accountId': account,
            'kind': 'expense',
            'date': day(),
            'visibility': 'private',
            'name': name,
            'currency': selected['currency'],
            'amount': quantity.text.trim(),
          }, key: key);
        case 'Weight':
        case 'Water':
        case 'Meal':
          final g = double.tryParse(grams.text);
          if (kind == 'Meal' &&
              (g == null || !g.isFinite || g <= 0 || q! > 20 * g)) {
            throw const ApiFailure('Check serving weight and calories.');
          }
          await api.post('v1/health/save', {
            'review': true,
            'entry': {
              'type': kind.toLowerCase(),
              'name': name,
              'source': 'manual',
              'external': key,
              'at': now.toUtc().toIso8601String(),
              'zone': zone,
              if (kind == 'Water' || kind == 'Weight') 'value': q,
              if (kind == 'Meal') ...{
                'servings': 1,
                'meal': [
                  {
                    'name': name,
                    'grams': g,
                    'source': 'manual',
                    'kcal': q! * 100 / g!,
                  },
                ],
              },
            },
          });
        case 'Mood':
          if (mood == null || stress == null) {
            throw const ApiFailure('Choose mood and stress levels.');
          }
          final access = await api.post('v1/health/access', {});
          if (access['locked'] == true || !active) {
            throw const ApiFailure('Unlock Health first.');
          }
          await api.post('v1/mind/save', {
            'entry': {
              'kind': 'Mood',
              'at': now.millisecondsSinceEpoch,
              'mood': mood,
              'stress': stress,
            },
          });
      }
      if (mounted && active) {
        Navigator.of(context).pop();
      }
    } catch (e) {
      if (mounted) setState(() => error = reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget field(
    TextEditingController c,
    String label, {
    bool numeric = false,
    int lines = 1,
  }) => Padding(
    padding: const EdgeInsets.only(top: 10),
    child: TextField(
      controller: c,
      decoration: InputDecoration(labelText: label),
      keyboardType: numeric
          ? const TextInputType.numberWithOptions(decimal: true)
          : null,
      maxLines: lines,
    ),
  );
  @override
  Widget build(BuildContext context) => AlertDialog(
    title: const Text('Quick capture'),
    content: SizedBox(
      width: 480,
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            Wrap(
              spacing: 6,
              runSpacing: 4,
              children: [
                for (final e in types.entries)
                  ChoiceChip(
                    avatar: Icon(e.value, size: 16),
                    label: Text(e.key),
                    selected: kind == e.key,
                    showCheckmark: false,
                    onSelected: busy ? null : (_) => change(e.key),
                  ),
              ],
            ),
            if (busy) const LinearProgressIndicator(),
            if (!['Water', 'Weight', 'Mood'].contains(kind))
              field(title, 'Title'),
            if (kind == 'Task')
              Text(
                'Scheduled for ${DateFormat.yMMMd().format(eventTime)}',
                style: muted,
              ),
            if (kind == 'Event') ...[
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(DateFormat.yMMMd().add_jm().format(eventTime)),
                trailing: const Icon(Icons.schedule),
                onTap: () async {
                  final d = await showDatePicker(
                    context: context,
                    initialDate: eventTime,
                    firstDate: DateTime(2000),
                    lastDate: DateTime(2100),
                  );
                  if (!context.mounted || d == null) return;
                  final t = await showTimePicker(
                    context: context,
                    initialTime: TimeOfDay.fromDateTime(eventTime),
                  );
                  if (t != null && mounted) {
                    setState(
                      () => eventTime = DateTime(
                        d.year,
                        d.month,
                        d.day,
                        t.hour,
                        t.minute,
                      ),
                    );
                  }
                },
              ),
              field(duration, 'Duration in minutes', numeric: true),
            ],
            if (kind == 'Expense')
              DropdownButton<String>(
                value: account,
                isExpanded: true,
                hint: const Text('Account'),
                items: [
                  for (final a in accounts)
                    DropdownMenuItem(
                      value: a['id'] as String,
                      child: Text("${a['name']} · ${a['currency']}"),
                    ),
                ],
                onChanged: (x) => setState(() => account = x),
              ),
            if (kind == 'Meal')
              field(grams, 'Serving weight (g)', numeric: true),
            if (['Expense', 'Weight', 'Water', 'Meal'].contains(kind))
              field(
                quantity,
                kind == 'Expense'
                    ? 'Amount'
                    : kind == 'Meal'
                    ? 'Calories in serving (kcal)'
                    : kind == 'Weight'
                    ? 'Weight (kg)'
                    : 'Water (ml)',
                numeric: true,
              ),
            if (kind == 'Mood')
              for (final name in ['Mood', 'Stress'])
                DropdownButton<int>(
                  isExpanded: true,
                  value: name == 'Mood' ? mood : stress,
                  hint: Text('$name · 1 low to 5 high'),
                  items: [
                    for (var i = 1; i <= 5; i++)
                      DropdownMenuItem(value: i, child: Text('$name · $i')),
                  ],
                  onChanged: (x) => setState(() {
                    if (name == 'Mood') {
                      mood = x;
                    } else {
                      stress = x;
                    }
                  }),
                ),
            if (error != '') Text(error, style: TextStyle(color: coral)),
          ],
        ),
      ),
    ),
    actions: [
      TextButton(
        onPressed: busy ? null : () => Navigator.pop(context),
        child: const Text('Cancel'),
      ),
      FilledButton(
        onPressed: busy ? null : save,
        child: Text(kind == 'Expense' ? 'Post private expense' : 'Save'),
      ),
    ],
  );
}
