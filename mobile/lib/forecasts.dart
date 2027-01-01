part of 'main.dart';

class _ForecastPanel extends StatelessWidget {
  const _ForecastPanel(this.room);
  final ModuleSession room;
  @override
  Widget build(BuildContext context) => _PlanWorkspace(room, const {
    'Open': Icons.explore_outlined,
    'Resolved': Icons.task_alt,
    'Calibration': Icons.insights,
    'Household': Icons.groups_outlined,
  }, const Color(0xffb69efa));
}
