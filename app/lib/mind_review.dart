part of 'main.dart';

extension _MindReview on _DailyState {
  List<Json> get waitingThoughts =>
      items
          .where(
            (x) =>
                x['kind'] == 'thought' &&
                x['owned'] == true &&
                x['data']['done'] != true,
          )
          .toList()
        ..sort(
          (a, b) =>
              number(b['data']['start']).compareTo(number(a['data']['start'])),
        );

  Future<void> captureThought() async {
    final form = <String, dynamic>{};
    await privateSheet(
      context,
      t('Capture thought', 'تسجيل فكرة'),
      (_) => [
        input(
          form,
          'title',
          t('Remember for later', 'للتذكير لاحقاً'),
          lines: 2,
          check: (s) => s.length > 90
              ? t('Use up to 90 characters.', 'استخدم ٩٠ حرفاً بحد أقصى.')
              : null,
        ),
      ],
      () async {
        if (!active || tab != 'Mind') {
          return;
        }
        await write([change(draft('thought', title: form['title']))]);
      },
    );
  }

  Future<void> reviewThoughts() async {
    await privateSheet(
      context,
      t('Distraction inbox', 'صندوق الأفكار'),
      (refresh) => [
        if (waitingThoughts.isEmpty)
          empty(
            t(
              'No thoughts waiting for review.',
              'لا توجد أفكار بانتظار المراجعة.',
            ),
          ),
        for (final x in waitingThoughts)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(x['data']['title']),
            subtitle: Text(_mindDate(x['data']['start'])),
            onTap: () {
              Navigator.pop(context);
              unawaited(editor('thought', row: x));
            },
            trailing: IconButton(
              tooltip: t('Mark reviewed', 'تمت المراجعة'),
              icon: const Icon(Icons.done_outlined),
              onPressed: sending
                  ? null
                  : () async {
                      await run(
                        () => write([
                          change({...x['data'] as Json, 'done': true}, x),
                        ]),
                      );
                      refresh();
                    },
            ),
          ),
        TextButton.icon(
          icon: const Icon(Icons.add),
          label: Text(t('Add thought', 'أضف فكرة')),
          onPressed: () {
            Navigator.pop(context);
            unawaited(captureThought());
          },
        ),
      ],
      null,
    );
  }

  Widget focusInbox(String phase) {
    final count = waitingThoughts.length;
    final review = phase != 'focus' && count > 0;
    return Wrap(
      alignment: WrapAlignment.center,
      spacing: 8,
      children: [
        TextButton.icon(
          onPressed: captureThought,
          icon: const Icon(Icons.add),
          label: Text(t('Capture thought', 'تسجيل فكرة')),
        ),
        TextButton.icon(
          onPressed: reviewThoughts,
          icon: Icon(Icons.inbox_outlined, color: review ? mint : null),
          label: Text(
            [
              review
                  ? t('Review thoughts', 'مراجعة الأفكار')
                  : t('Distraction inbox', 'صندوق الأفكار'),
              if (count > 0) '· $count',
            ].join(' '),
          ),
        ),
      ],
    );
  }
}

class _MoodCalendar extends StatefulWidget {
  const _MoodCalendar(this.notes, this.reflections);
  final Iterable<Json> notes, reflections;
  @override
  State<_MoodCalendar> createState() => _MoodCalendarState();
}

class _MoodCalendarState extends State<_MoodCalendar> {
  late DateTime month = DateTime(DateTime.now().year, DateTime.now().month);
  int? selected;
  void move(int n) => setState(() {
    month = DateTime(month.year, month.month + n);
    selected = null;
  });

  @override
  Widget build(BuildContext context) {
    final values = <int, List<double>>{};
    void add(int at, dynamic score) {
      final date = DateTime.fromMillisecondsSinceEpoch(at);
      final n = number(score).toDouble();
      if (n >= 1 &&
          n <= 5 &&
          date.year == month.year &&
          date.month == month.month) {
        (values[date.day] ??= []).add(n);
      }
    }

    for (final x in widget.notes) {
      add(x['data']['at'], x['data']['mood']);
    }
    for (final x in widget.reflections) {
      add(x['data']['start'], x['data']['values']?['mood']);
    }
    final first = month.weekday - 1,
        last = DateTime(month.year, month.month + 1, 0).day;
    final today = DateTime.now();
    final current = month.year == today.year && month.month == today.month;
    final details = values[selected];
    Widget cell(int n) {
      if (n < 1 || n > last) return const SizedBox.shrink();
      final scores = values[n];
      final mean = scores == null
          ? null
          : scores.reduce((a, b) => a + b) / scores.length;
      return Semantics(
        label: DateFormat.yMMMMd().format(DateTime(month.year, month.month, n)),
        selected: selected == n,
        child: Material(
          color: mean == null
              ? Colors.transparent
              : mint.withValues(alpha: selected == n ? .30 : .10),
          borderRadius: BorderRadius.circular(8),
          child: InkWell(
            onTap: mean == null ? null : () => setState(() => selected = n),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 6, horizontal: 1),
              child: Column(
                children: [
                  Text('$n', style: mean == null ? muted : labelStyle),
                  FittedBox(
                    child: Text(mean?.toStringAsFixed(1) ?? '–', style: muted),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
    }

    return section('Mood calendar', [
      Row(
        children: [
          IconButton(
            tooltip: 'Previous month',
            icon: const Icon(Icons.chevron_left),
            onPressed: () => move(-1),
          ),
          Expanded(
            child: Text(
              DateFormat.yMMMM().format(month),
              textAlign: TextAlign.center,
              style: labelStyle,
            ),
          ),
          IconButton(
            tooltip: 'Next month',
            icon: const Icon(Icons.chevron_right),
            onPressed: current ? null : () => move(1),
          ),
        ],
      ),
      Table(
        textDirection: ui.TextDirection.ltr,
        children: [
          TableRow(
            children: [
              for (final name in ['M', 'T', 'W', 'T', 'F', 'S', 'S'])
                Center(child: Text(name, style: muted)),
            ],
          ),
          for (int i = 1 - first; i <= last; i += 7)
            TableRow(
              children: [
                for (int j = 0; j < 7; j++)
                  Padding(padding: const EdgeInsets.all(1), child: cell(i + j)),
              ],
            ),
        ],
      ),
      gap(),
      Text(
        details == null
            ? 'Daily average of Mood and Daily check-ins. A dash means no rating.'
            : '${DateFormat.MMMd().format(DateTime(month.year, month.month, selected!))} · ${details.map((s) => format(s)).join(' / 5, ')} / 5',
        style: muted,
      ),
    ]);
  }
}
