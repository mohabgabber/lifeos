part of 'music.dart';

typedef _Entry = (String, IconData, VoidCallback);

class _MusicMenu extends StatelessWidget {
  const _MusicMenu({
    required this.label,
    required this.icon,
    required this.entries,
    this.labeled = false,
    this.enabled = true,
  });
  final List<_Entry> entries;
  final String label;
  final IconData icon;
  final bool labeled, enabled;
  @override
  Widget build(BuildContext context) {
    return PopupMenuButton<int>(
      tooltip: label,
      enabled: enabled,
      position: PopupMenuPosition.under,
      icon: labeled ? null : Icon(icon),
      onSelected: (i) => entries[i].$3(),
      itemBuilder: (_) => [
        for (final (i, entry) in entries.indexed)
          PopupMenuItem(
            value: i,
            child: Row(
              children: [
                Icon(entry.$2, size: 20, color: dim),
                gapX(12),
                Flexible(child: Text(entry.$1)),
              ],
            ),
          ),
      ],
      child: !labeled
          ? null
          : Container(
              constraints: const BoxConstraints(minHeight: 48),
              padding: const EdgeInsets.symmetric(horizontal: 12),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(32),
                color: mint,
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(icon, color: surface, size: 20),
                  gapX(8),
                  Flexible(
                    child: Text(
                      label,
                      style: labelStyle.copyWith(color: surface),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
    );
  }
}

Widget _fold(
  String label,
  IconData icon,
  List<Widget> children, {
  bool keep = false,
}) => ExpansionTile(
  key: PageStorageKey(("music-panel", label)),
  maintainState: keep,
  tilePadding: EdgeInsets.zero,
  childrenPadding: const EdgeInsets.only(bottom: 10),
  shape: const Border(),
  collapsedShape: const Border(),
  leading: Icon(icon, size: 21, color: mint),
  title: Text(label, style: labelStyle),
  expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
  children: children,
);
