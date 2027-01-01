part of 'main.dart';

List<Json> rankedDailyApps(List<Json> apps, String order, String query) {
  final term = query.trim().toLowerCase();
  final results = apps
      .where(
        (a) =>
            (order != 'over' || a['budgetId'] != null) &&
            "${a['package']} ${a['category'] ?? ''}".toLowerCase().contains(
              term,
            ),
      )
      .toList();
  results.sort((a, b) {
    final first = number(b[order]).compareTo(number(a[order]));
    if (first != 0) return first;
    final total = number(b['minutes']).compareTo(number(a['minutes']));
    if (total != 0) return total;
    return (a['package'] as String).compareTo(b['package']);
  });
  return results;
}

class DailyAppTime extends StatefulWidget {
  const DailyAppTime(this.report, this.edit, {super.key});
  final Json report;
  final void Function(String kind, String name) edit;
  @override
  State<DailyAppTime> createState() => _DailyAppTimeState();
}

class _DailyAppTimeState extends State<DailyAppTime> {
  String order = 'minutes', query = '';
  int count = 5;
  String t(String en, String ar) => _arabic ? ar : en;
  String mins(num? n) => n == null ? '—' : '${n.round()} ${t("min", "د")}';
  @override
  Widget build(BuildContext context) {
    final all = rows(widget.report['apps']);
    final apps = rankedDailyApps(all, order, query);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 8,
          children: [
            for (final entry in {
              'minutes': t('Most time', 'الأطول استخداماً'),
              'launches': t('Most launches', 'الأكثر فتحاً'),
              'over': t('Allowances · days over', 'الحدود · أيام التجاوز'),
            }.entries)
              ChoiceChip(
                label: Text(entry.value),
                selected: order == entry.key,
                onSelected: (_) => setState(() {
                  order = entry.key;
                  count = 5;
                }),
              ),
          ],
        ),
        if (all.length > 5 || query.isNotEmpty)
          TextField(
            decoration: InputDecoration(
              prefixIcon: const Icon(Icons.search),
              labelText: t('App or category', 'تطبيق أو فئة'),
            ),
            onChanged: (v) => setState(() {
              query = v;
              count = 5;
            }),
          ),
        const SizedBox(height: 10),
        Text(
          t(
            'Totals for the selected period. Expand an app to compare days or change its allowance.',
            'إجمالي الفترة المحددة. افتح تطبيقاً لمقارنة الأيام أو تعديل الحد.',
          ),
        ),
        if (apps.isEmpty)
          Text(t('No matching apps.', 'لا توجد تطبيقات مطابقة.')),
        for (final a in apps.take(count)) appRow(a),
        if (count < apps.length)
          TextButton(
            onPressed: () => setState(() => count += 10),
            child: Text(t('Show more', 'عرض المزيد')),
          ),
      ],
    );
  }

  Widget appRow(Json a) {
    final String name = a['package'];
    final num? limit = a['limit'], today = a['today'];
    final compare = a['earlierDays'] >= 2 && a['recentDays'] >= 2;
    return ExpansionTile(
      key: ValueKey(name),
      tilePadding: EdgeInsets.zero,
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      title: Text(name, textDirection: ui.TextDirection.ltr),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            "${a['days'] == 0 ? '—' : mins(a['minutes'])} · ${a['launches']} ${t('launches', 'مرات فتح')}${a['category'] == null ? '' : ' · ${a['category']}'}",
          ),
          if (limit != null) ...[
            Text("${t('Today', 'اليوم')} ${mins(today)} / ${mins(limit)}"),
            if (a['complete'] > 0)
              Text(
                "${a['over']}/${a['complete']} ${t('days over', 'أيام تجاوز')}",
              ),
            if (today != null && limit > 0)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: LinearProgressIndicator(
                  value: (today / limit).clamp(0.0, 1.0),
                  color: today > limit ? const Color(0xffedaa57) : mint,
                  semanticsLabel: t(
                    'Today’s allowance used',
                    'الاستخدام من حد اليوم',
                  ),
                ),
              ),
          ],
        ],
      ),
      children: [
        if (limit == null) Text("${t('Today', 'اليوم')} · ${mins(today)}"),
        if (compare) ...[
          Text(
            "${t('Average per recorded day', 'متوسط كل يوم مسجل')} · ${widget.report['window']} ${t('days per period', 'يوماً لكل فترة')}",
            style: const TextStyle(fontWeight: FontWeight.bold),
          ),
          Text(
            "${t('Previous', 'الفترة السابقة')} · ${mins(a['earlier'])} (${a['earlierDays']} ${t('days', 'أيام')})",
          ),
          Text(
            "${t('Latest', 'الفترة الأخيرة')} · ${mins(a['recent'])} (${a['recentDays']} ${t('days', 'أيام')})",
          ),
        ] else
          Text(
            t(
              'Comparisons need two recorded days in each period.',
              'تحتاج المقارنة إلى يومين مسجلين في كل فترة.',
            ),
          ),
        Text(
          t(
            'Comparisons and days over your current allowance exclude today and missing readings.',
            'المقارنة وأيام تجاوز الحد الحالي تستبعد اليوم والقراءات المفقودة.',
          ),
          style: Theme.of(context).textTheme.bodySmall,
        ),
        Wrap(
          children: [
            TextButton(
              onPressed: () => widget.edit('budget', name),
              child: Text(
                limit == null
                    ? t('Set allowance', 'تعيين حد')
                    : t('Edit allowance', 'تعديل الحد'),
              ),
            ),
            TextButton(
              onPressed: () => widget.edit('classification', name),
              child: Text(t('Category', 'الفئة')),
            ),
          ],
        ),
      ],
    );
  }
}
