part of 'learning.dart';

Color get _iris => lilac;
Color get _aqua => blue.computeLuminance() < .33
    ? const Color(0xff09665d)
    : const Color(0xff85e2ce);
Color get _sky => blue;
Color _ink(Color background) =>
    ThemeData.estimateBrightnessForColor(background) == Brightness.light
    ? const Color(0xff112438)
    : Colors.white;

Widget _meter(int count, int total, Color accent) => LinearProgressIndicator(
  value: total <= 0 ? 0 : (count / total).clamp(0.0, 1.0),
  color: accent,
  backgroundColor: accent.withValues(alpha: .13),
  minHeight: 5,
  borderRadius: BorderRadius.circular(8),
);

Widget _studyList(
  List<Widget> children, {
  double width = 768,
  Key? key,
  ScrollController? controller,
}) =>
    LayoutBuilder(
      builder: (context, box) => ListView(
        key: key,
        controller: controller,
        primary: false,
        padding: EdgeInsets.symmetric(
          horizontal: math.max(
            box.maxWidth < 540 ? 12.0 : 24.0,
            (box.maxWidth - width) / 2,
          ),
          vertical: box.maxWidth < 540 ? 10 : 24,
        ),
        children: children,
      ),
    );

Widget _paper(Color accent, List<Widget> children, {Key? key}) => LayoutBuilder(
  key: key,
  builder: (context, box) {
    final base = Theme.of(context).colorScheme.surface;
    return Container(
      padding: EdgeInsets.all(box.maxWidth > 540 ? 30 : 16),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Color.alphaBlend(accent.withValues(alpha: .115), base),
            Color.alphaBlend(accent.withValues(alpha: .045), base),
          ],
        ),
        borderRadius: BorderRadius.circular(22),
        border: Border.all(color: accent.withValues(alpha: .18)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: children,
      ),
    );
  },
);

Widget _caption(IconData icon, String value, Color color) => Row(
  children: [
    Icon(icon, color: color, size: 18),
    const SizedBox(width: 9),
    Expanded(
      child: Text(
        value,
        style: TextStyle(
          color: color,
          fontSize: 13,
          fontWeight: FontWeight.w700,
          letterSpacing: .3,
        ),
      ),
    ),
  ],
);

class _Outline extends StatefulWidget {
  const _Outline(this.host, this.current, {required this.compact});
  final _LearningState host;
  final String current;
  final bool compact;
  @override
  State<_Outline> createState() => _OutlineState();
}

class _OutlineState extends State<_Outline> {
  String term = '';
  final folded = <int, bool>{};
  @override
  void didUpdateWidget(_Outline oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.current != widget.current) folded.clear();
  }

  @override
  Widget build(BuildContext context) {
    final host = widget.host,
        list = rows(host.course['lessons']),
        notes = rows(host.progress['notes']);
    final groups = <List<Json>>[];
    for (final x in list) {
      if (groups.isEmpty || x['section'] != groups.last.first['section']) {
        groups.add([]);
      }
      groups.last.add(x);
    }
    bool match(Json x) =>
        term.isEmpty ||
        "${x['section']} ${x['title']} ${x['text']}".toLowerCase().contains(
          term,
        ) ||
        notes.any(
          (n) =>
              n['lesson'] == x['id'] &&
              "${n['text']} ${n['quote']}".toLowerCase().contains(term),
        );
    bool complete(Json x) => host.progress['done'][x['id']] == true;
    final count = list.where(complete).length;
    final children = <Widget>[];
    final milestones = {
      for (final q in rows(host.course['questions']))
        if (q['kind'] == 'case') q['lesson']: q['topic'],
    };
    final branches = <String, int>{};
    for (final lesson in list) {
      for (final id in _strings(lesson['requires'])) {
        branches[id] = (branches[id] ?? 0) + 1;
      }
    }
    String subject = '';
    bool hideSubject = false;
    for (final (i, group) in groups.indexed) {
      final matches = group.where(match).toList();
      if (matches.isEmpty) continue;
      final path = (group.first['section'] as String? ?? '').split(' › ');
      final title = path.length > 1 ? path.skip(1).join(' › ') : path.first;
      final name = path.length > 1 ? path.first : '';
      if (subject != name) {
        subject = name;
        hideSubject = false;
        if (name.isNotEmpty) {
          final entries = list
              .where((x) => (x['section'] ?? '').startsWith('$name › '))
              .toList();
          final open = entries.any((x) => x['id'] == widget.current);
          final key = -i - 1;
          final closed = folded[key] ?? (!open && term.isEmpty);
          hideSubject = closed;
          children.add(
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: MediaQuery.textScalerOf(context).scale(16) <= 20
                  ? _SubjectMark(name, compact: true)
                  : null,
              title: Text(
                name,
                style: const TextStyle(fontWeight: FontWeight.w800),
              ),
              subtitle: Text(
                '${entries.where(complete).length} of ${entries.length} complete',
              ),
              trailing: Icon(closed ? Icons.expand_more : Icons.expand_less),
              onTap: () => setState(() => folded[key] = !closed),
            ),
          );
        }
      }
      if (hideSubject) continue;
      final active = group.any((x) => x['id'] == widget.current);
      final closed =
          folded[i] ?? (!active && term.isEmpty && groups.length > 1);
      if (title.isNotEmpty && (name.isNotEmpty || group.length > 1)) {
        children.add(
          ListTile(
            dense: true,
            contentPadding: EdgeInsets.zero,
            title: Text(
              title,
              style: TextStyle(
                fontWeight: FontWeight.w700,
                fontSize: 13,
                color: active ? _sky : null,
              ),
            ),
            trailing: Icon(
              closed ? Icons.expand_more : Icons.expand_less,
              size: 19,
            ),
            onTap: () => setState(() => folded[i] = !closed),
          ),
        );
        if (closed) continue;
      }
      for (final x in matches) {
        final selected = x['id'] == widget.current, locked = host.locked(x);
        children.add(
          Padding(
            padding: const EdgeInsets.only(bottom: 4),
            child: Material(
              color: selected
                  ? _sky.withValues(alpha: .115)
                  : Colors.transparent,
              borderRadius: BorderRadius.circular(12),
              clipBehavior: Clip.antiAlias,
              child: ListTile(
                selected: selected,
                selectedColor: _sky,
                enabled: true,
                minLeadingWidth: 18,
                horizontalTitleGap: 9,
                contentPadding: const EdgeInsets.symmetric(horizontal: 10),
                leading: Icon(
                  locked
                      ? Icons.lock_outline
                      : complete(x)
                      ? Icons.check_circle_outline
                      : selected
                      ? Icons.play_arrow_rounded
                      : Icons.circle_outlined,
                  color: complete(x) ? _aqua : null,
                  size: 16,
                ),
                title: Tooltip(
                  message: x['title'],
                  child: Text(
                    x['title'],
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      fontSize: 14,
                      height: 1.35,
                      fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                    ),
                  ),
                ),
                subtitle:
                    selected ||
                        milestones.containsKey(x['id']) ||
                        (branches[x['id']] ?? 0) > 1
                    ? Text(
                        [
                          if (milestones.containsKey(x['id']))
                            milestones[x['id']] == 'course capstone'
                                ? 'Course capstone'
                                : 'Chapter challenge',
                          if ((branches[x['id']] ?? 0) > 1)
                            "${branches[x['id']]} paths",
                          if (x['guide'] != null) x['guide']['milestone'],
                          if (selected && (x['text'] ?? '') != '')
                            "~${math.max(1, ((x['text'] as String).split(RegExp(r'\s+')).length / host.wordsPerMinute).ceil())} min",
                        ].join(' · '),
                      )
                    : null,
                onTap: () {
                  if (widget.compact) Navigator.pop(context);
                  host.openLesson(x);
                },
              ),
            ),
          ),
        );
      }
    }
    return ListView(
      primary: false,
      padding: const EdgeInsets.all(14),
      children: [
        Row(
          children: [
            Expanded(child: Text('Course outline', style: heading)),
            Text('$count / ${list.length}', style: muted),
          ],
        ),
        gap(12),
        _meter(count, list.length, _aqua),
        gap(16),
        TextField(
          decoration: const InputDecoration(
            prefixIcon: Icon(Icons.search, size: 20),
            hintText: 'Lessons and notes',
            isDense: true,
          ),
          onChanged: (v) => setState(() {
            term = v.trim().toLowerCase();
            folded.clear();
          }),
        ),
        gap(12),
        if (children.isEmpty) const Text('No matching lessons'),
        ...children,
      ],
    );
  }
}
