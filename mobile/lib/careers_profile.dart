part of 'careers.dart';

// 0 = common tools, 1/2 = the two lab tabs, 3 = files.
const _labTools = {
  'data': ('Historical data', 1, Icons.dataset_outlined),
  'time': ('Time machine', 1, Icons.history),
  'replicate': ('Replication', 1, Icons.copy_all),
  'exchange': ('Exchange', 1, Icons.swap_horiz),
  'registry': ('Research registry', 1, Icons.inventory_2_outlined),
  'builder': ('Strategy builder', 1, Icons.schema_outlined),
  'incubator': ('Incubator', 1, Icons.trending_up),
  'studio': ('Math studio', 1, Icons.functions),
  'inbox': ('Deal inbox', 2, Icons.inbox_outlined),
  'duckhorn': ('Duckhorn transaction', 2, Icons.business),
  'investigate': ('Forensic diligence', 2, Icons.manage_search),
  'documents': ('Deal documents', 2, Icons.description_outlined),
  'records': ('Financial records', 2, Icons.receipt_long_outlined),
  'defense': ('Committee defense', 2, Icons.groups_outlined),
  'funds': ('Private markets', 2, Icons.pie_chart_outline),
  'bankroom': ('Mandates', 2, Icons.account_balance_outlined),
  'fund': ('Manage the buyout', 2, Icons.handshake_outlined),
  'closing': ('Closing accounts', 2, Icons.fact_check_outlined),
  'sheets': ('Formula workbook', 0, Icons.grid_on),
  'practice': ('Practice cases', 0, Icons.assignment_outlined),
  'placement': ('Interviews & rotations', 0, Icons.badge_outlined),
  'economy': ('Simulated economy', 0, Icons.language),
  'negotiation': ('Negotiation', 0, Icons.forum_outlined),
  'hedge': ('Treasury', 0, Icons.savings_outlined),
  'aftermath': ('After closing', 0, Icons.timeline),
  'evidence': ('Work evidence', 3, Icons.fact_check_outlined),
  'trace': ('Audit trail', 3, Icons.route_outlined),
  'versions': ('Model versions', 3, Icons.history),
  'deck': ('Presentations', 3, Icons.slideshow_outlined),
};

const _quantAxes = {
  'Returns': [1, 2, 3],
  'Signals': [4, 7],
  'Data': [5, 6],
  'Execution': [8, 17],
  'Risk': [9, 11, 12, 14, 15, 16],
  'Research': [10, 13, 18],
};
const _dealAxes = {
  'Accounting': [1, 2, 7],
  'Valuation': [3, 5, 8, 9],
  'Diligence': [6, 10, 14],
  'Financing': [11, 13],
  'Deals': [12, 15, 16],
  'Judgment': [4, 17, 18],
};
typedef _AxisResult = ({
  String name,
  List<Json> tasks,
  int completed,
  int independent,
  bool attempted,
});

extension _ProfileView on _CareersState {
  Widget toolShelf(int group) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      _section,
      title(
        const [
          'Simulation & training',
          'Research tools',
          'Transaction tools',
          'Review & present',
        ][group],
        size: 20,
      ),
      _space,
      LayoutBuilder(
        builder: (_, size) {
          final columns = (size.maxWidth / 210).floor().clamp(1, 4);
          return Wrap(
            spacing: 12,
            runSpacing: 12,
            children: [
              for (final entry in _labTools.entries.where(
                (e) => e.value.$2 == group,
              ))
                SizedBox(
                  width: (size.maxWidth - 12 * (columns - 1)) / columns,
                  child: TextButton.icon(
                    onPressed: busy ? null : () => openTool(entry.key),
                    style: TextButton.styleFrom(
                      alignment: Alignment.centerLeft,
                      backgroundColor: panel,
                      foregroundColor: Theme.of(context).colorScheme.onSurface,
                      padding: const EdgeInsets.all(16),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(15),
                        side: BorderSide(color: line),
                      ),
                    ),
                    icon: Icon(
                      entry.value.$3,
                      size: 20,
                      color: group == 2 ? warm : cool,
                    ),
                    label: Text(entry.value.$1),
                  ),
                ),
            ],
          );
        },
      ),
      _space,
    ],
  );

  List<_AxisResult> get skillAxes =>
      (track == 'quant' ? _quantAxes : _dealAxes).entries.map((entry) {
        final tasks = path
            .where(
              (m) => entry.value.contains(
                int.tryParse(m['id'].toString().substring(1)),
              ),
            )
            .toList();
        final passed = tasks.where((m) => (done[m['id']] ?? 0) > 0);
        final independent = passed
            .where((m) => profile['assisted']?[m['id']] != true)
            .length;
        final attempted =
            passed.isNotEmpty ||
            tasks.any(
              (m) =>
                  missed[m['id']] != null ||
                  profile['wrong']?[m['id']]?.isNotEmpty == true ||
                  rows(profile['evidence']).any((e) => e['ID'] == m['id']),
            );
        return (
          name: entry.key,
          tasks: tasks,
          completed: passed.length,
          independent: independent,
          attempted: attempted,
        );
      }).toList();

  Widget skillChart({bool detail = false}) {
    final axes = skillAxes;
    final independent = axes.fold<int>(0, (v, a) => v + a.independent);
    final guided = axes.fold<int>(0, (v, a) => v + a.completed) - independent;
    final green = dark ? const Color(0xff54e7a1) : const Color(0xff008154);
    return box([
      if (!detail)
        TextButton.icon(
          onPressed: () => go('Skill matrix'),
          style: TextButton.styleFrom(foregroundColor: green),
          icon: const Icon(Icons.radar),
          label: const Text(
            'Skill matrix',
            style: TextStyle(fontSize: 19, fontWeight: FontWeight.w700),
          ),
        )
      else
        title('Assignment coverage', size: 20),
      _space,
      Semantics(
        label: axes
            .map((a) => '${a.name} ${a.completed} of ${a.tasks.length}')
            .join(', '),
        child: SizedBox(
          width: double.infinity,
          height: wide ? 272 : 236,
          child: TweenAnimationBuilder<double>(
            key: ValueKey('$track/$independent/$guided'),
            tween: Tween(begin: 0, end: 1),
            duration: Duration(milliseconds: motion ? 390 : 0),
            curve: Curves.easeOutCubic,
            builder: (_, t, _) =>
                CustomPaint(painter: _SkillRadar(axes, green, secondary, t)),
          ),
        ),
      ),
      _space,
      label(
        independent + guided == 0
            ? 'Complete an assignment to fill in your skills.'
            : '$independent independent   ·   $guided guided',
        color: green,
      ),
      const SizedBox(height: 6),
      label('Share of assignments passed per skill. A dash means unassessed.'),
    ], color: green);
  }
}

class _SkillRadar extends CustomPainter {
  const _SkillRadar(this.axes, this.green, this.ink, this.t);
  final List<_AxisResult> axes;
  final Color green, ink;
  final double t;
  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final r = math.max(
      1.0,
      math.min(center.dy - 39, (center.dx - 42) / .866 - 14),
    );
    Offset point(int i, double length) =>
        center + Offset.fromDirection(math.pi * (i / 3 - .5), length);
    final pen = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1
      ..color = ink.withValues(alpha: .2);
    for (int level = 1; level <= 4; level++) {
      canvas.drawPath(
        Path()..addPolygon([
          for (int i = 0; i < 6; i++) point(i, r * level / 4),
        ], true),
        pen,
      );
    }
    final nodes = <Offset>[];
    for (final (i, a) in axes.indexed) {
      canvas.drawLine(center, point(i, r), pen);
      final ratio = a.tasks.isEmpty ? 0.0 : a.completed / a.tasks.length;
      nodes.add(point(i, r * ratio * t));
      final anchor = point(i, r + 21);
      final caption = TextPainter(
        textAlign: TextAlign.center,
        textDirection: TextDirection.ltr,
        text: TextSpan(
          text: '${a.name}\n',
          style: TextStyle(
            fontSize: 12,
            height: 1.25,
            fontWeight: FontWeight.w500,
            color: ink,
          ),
          children: [
            TextSpan(
              text: a.attempted ? '${(100 * ratio).round()}%' : '—',
              style: TextStyle(fontWeight: FontWeight.w800, color: green),
            ),
          ],
        ),
      )..layout();
      final dx =
          anchor.dx -
          caption.width / 2 +
          (i % 3 == 0 ? 0 : (i < 3 ? 1 : -1) * caption.width * .38);
      caption.paint(
        canvas,
        Offset(
          dx.clamp(0.0, math.max(0.0, size.width - caption.width)),
          anchor.dy - caption.height / 2,
        ),
      );
      caption.dispose();
    }
    final shape = Path()..addPolygon(nodes, true);
    canvas.drawPath(
      shape,
      Paint()
        ..shader = LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [green.withValues(alpha: .64), green.withValues(alpha: .13)],
        ).createShader(Rect.fromCircle(center: center, radius: r)),
    );
    canvas.drawPath(
      shape,
      pen
        ..color = green
        ..strokeWidth = 2.4
        ..strokeJoin = StrokeJoin.round,
    );
    for (final p in nodes.toSet()) {
      canvas.drawCircle(p, 7, Paint()..color = green.withValues(alpha: .14));
      canvas.drawCircle(p, 3.5, Paint()..color = green);
    }
  }

  @override
  bool shouldRepaint(_SkillRadar old) =>
      old.t != t || old.axes != axes || old.green != green || old.ink != ink;
}
