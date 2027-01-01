part of 'learning.dart';

class _AcademyTools extends StatefulWidget {
  const _AcademyTools({super.key, required this.host});
  final _LearningState host;
  @override
  State<_AcademyTools> createState() => _AcademyToolsState();
}

class _AcademyToolsState extends State<_AcademyTools> {
  _LearningState get host => widget.host;
  List<Json> data = [];
  String query = '', error = '';
  bool busy = false;
  List<MapEntry<String, int>>? careerSkills;
  bool get active => mounted && host.active;
  @override
  void initState() {
    super.initState();
    unawaited(run(load));
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy || !active) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      await task();
    } catch (e) {
      error = reason(e);
    } finally {
      if (active) setState(() => busy = false);
    }
  }

  Future<void> overview(String text) async {
    final q = text.trim();
    final response = await host.room.api.post('v1/library-desk', {
      'scope': 'academy',
      'mode': q.isEmpty ? 'recent' : 'search',
      'query': q,
    });
    if (active) {
      data = rows(response['hits']).where(visibleStudyItem).toList();
      query = q;
    }
  }

  List<Widget> welcome() => [
    if (query.isEmpty) ...[_StudyPlan(host), host.courseShelf()],
    TextField(
      textInputAction: TextInputAction.search,
      onSubmitted: (v) => run(() => overview(v)),
      decoration: const InputDecoration(
        prefixIcon: Icon(Icons.search),
        hintText: 'Search your Academy',
      ),
    ),
    const SizedBox(height: 24),
    Text(query.isEmpty ? 'Recent activity' : 'Search results', style: headline),
    const SizedBox(height: 12),
    if (data.isEmpty && !busy)
      const Text('No results here. Open locked sections to browse privately.'),
    for (final x in data)
      ListTile(
        contentPadding: const EdgeInsets.symmetric(vertical: 6, horizontal: 8),
        leading: Icon(switch (x['kind']) {
          'flashcards' => Icons.style_outlined,
          _ => Icons.school_outlined,
        }),
        title: Text(x['title'], maxLines: 2, overflow: TextOverflow.ellipsis),
        subtitle: Text(x['kind']),
        trailing: const Icon(Icons.arrow_outward),
        onTap: () {
          if (x['app'] == 'learning') {
            unawaited(
              host.run(
                () => host.enter(
                  x['id'],
                  mode: switch (x['kind']) {
                    'flashcards' => 'Flashcards',
                    'quiz' => 'Assessment',
                    _ => 'Courses',
                  },
                  requested: x['kind'] == 'lesson' ? x['archive'] : null,
                ),
              ),
            );
          }
        },
      ),
  ];
  // Work Lab enforces its own PIN and the member's sharing preference. Keep the
  // summary in this view only, and let Academy work independently while offline.
  Future<void> loadCareerSkills() async {
    try {
      final result = await host.room.api.post('v1/careers/summary', {});
      if (!active || host.area != 'Insights' || result['enabled'] != true) {
        return;
      }
      final values = result['skills'];
      if (values is! Map) return;
      final entries =
          <MapEntry<String, int>>[
            for (final row in values.entries)
              if (row.key is String && row.value is int && row.value > 0)
                MapEntry(row.key as String, row.value as int),
          ]..sort((a, b) {
            final byCount = b.value.compareTo(a.value);
            return byCount != 0 ? byCount : a.key.compareTo(b.key);
          });
      setState(() => careerSkills = entries);
    } catch (_) {
      // No public fallback for a protected or unavailable Work Lab workspace.
    }
  }

  Widget careerSummary(List<MapEntry<String, int>> skills) {
    final colors = Theme.of(context).colorScheme;
    final total = skills.fold<int>(0, (sum, row) => sum + row.value);
    return Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [colors.primaryContainer, colors.surfaceContainerHigh],
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
        ),
        borderRadius: BorderRadius.circular(20),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                Icons.work_outline_rounded,
                color: colors.onPrimaryContainer,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  'Work Lab · independent practice',
                  style: Theme.of(context).textTheme.titleMedium?.copyWith(
                    color: colors.onPrimaryContainer,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          gap(12),
          Text(
            total == 0
                ? 'Complete a Work Lab assignment independently to see the skills you practiced here.'
                : '$total ${total == 1 ? 'assignment' : 'assignments'} completed without hints or outstanding corrections.',
            style: TextStyle(color: colors.onPrimaryContainer),
          ),
          if (skills.isNotEmpty) ...[
            gap(14),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final skill in skills)
                  Chip(
                    label: Text('${skill.key} · ${skill.value}'),
                    backgroundColor: colors.surface,
                    side: BorderSide.none,
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Future<void> load() async {
    if (host.area == 'Insights') {
      unawaited(loadCareerSkills());
      return;
    }
    if (host.area == 'Overview') {
      await overview(query);
      return;
    }
  }

  @override
  Widget build(BuildContext context) => Align(
    alignment: Alignment.topCenter,
    child: ConstrainedBox(
      constraints: BoxConstraints(
        maxWidth: host.area == 'Overview' ? 1090 : 880,
      ),
      child: SectionList(
        section: 'academy/${host.area}',
        padding: NativeLayout.pageInsets(context),
        children: [
          if (busy) const LinearProgressIndicator(),
          if (error != '')
            ListTile(
              title: Text(error, style: TextStyle(color: coral)),
              trailing: IconButton(
                tooltip: 'Reload',
                icon: const Icon(Icons.refresh),
                onPressed: () => run(load),
              ),
            ),
          if (host.area == 'Insights') ...[
            Text('Study insights', style: headline),
            gap(16),
            _StudyPlan(host),
            _Journey(host),
            host.evidenceLibrary(),
            if (careerSkills case final skills?) ...[
              gap(18),
              careerSummary(skills),
            ],
          ] else
            ...welcome(),
        ],
      ),
    ),
  );
}
