import 'dart:math' as math;

import 'app_material.dart';

const _gap = 12.0;

// A gesture handle may have a larger hit area than the visible system bar.
// Give navigation bars, popup menus and custom SafeAreas the same boundary.
MediaQueryData withMenuClearance(MediaQueryData media) {
  final raw = math.max(
    media.systemGestureInsets.bottom,
    math.max(media.padding.bottom, media.viewPadding.bottom),
  );
  if (raw == 0) return media;
  final bottom = raw + _gap;
  return media.copyWith(
    viewPadding: media.viewPadding.copyWith(bottom: bottom),
    padding: media.padding.copyWith(
      bottom: math.max(0.0, bottom - media.viewInsets.bottom),
    ),
  );
}

// Flutter's modal useSafeArea covers the top and sides only. Reserve space
// outside the scroll view so its last action can scroll fully above the IME.
Future<T?> showAppSheet<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  double? paneWidth,
}) => Theme.of(context).platform == TargetPlatform.windows
    ? showDialog<T>(
        context: context,
        animationStyle: MediaQuery.disableAnimationsOf(context)
            ? AnimationStyle.noAnimation
            : const AnimationStyle(
                duration: Duration(milliseconds: 245),
                reverseDuration: Duration(milliseconds: 180),
                curve: Curves.easeOutCubic,
                reverseCurve: Curves.easeIn,
              ),
        builder: (ctx) => Dialog(
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(24),
            side: BorderSide(color: Theme.of(ctx).colorScheme.outlineVariant),
          ),
          clipBehavior: Clip.antiAlias,
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxWidth: paneWidth ?? 610,
              maxHeight: MediaQuery.sizeOf(ctx).height * .86,
            ),
            child: Padding(
              padding: const EdgeInsets.fromLTRB(10, 26, 10, 14),
              child: Builder(builder: builder),
            ),
          ),
        ),
      )
    : showModalBottomSheet<T>(
        context: context,
        useSafeArea: true,
        showDragHandle: true,
        constraints: paneWidth == null
            ? null
            : BoxConstraints(maxWidth: paneWidth),
        isScrollControlled: true,
        builder: (context) {
          final media = MediaQuery.of(context);
          final bottom = math.max(
            math.max(media.viewPadding.bottom, media.padding.bottom),
            math.max(
                  media.systemGestureInsets.bottom,
                  media.viewInsets.bottom,
                ) +
                _gap,
          );
          return Padding(
            padding: EdgeInsets.only(bottom: bottom),
            child: MediaQuery(
              data: media.copyWith(
                padding: media.padding.copyWith(bottom: 0),
                viewPadding: media.viewPadding.copyWith(bottom: 0),
                viewInsets: media.viewInsets.copyWith(bottom: 0),
                systemGestureInsets: media.systemGestureInsets.copyWith(
                  bottom: 0,
                ),
              ),
              child: Builder(builder: builder),
            ),
          );
        },
      );

// Keep this on the Navigator overlay even when detached workspaces turn
// Flutter dialogs into separate native windows.
class DesktopAccountMenu extends StatelessWidget {
  const DesktopAccountMenu({
    super.key,
    required this.tooltip,
    required this.avatar,
    required this.name,
    required this.email,
    required this.actions,
    required this.onSelected,
  });
  final String tooltip, name, email;
  final Widget avatar;
  final List<(String, IconData, String)> actions;
  final ValueChanged<String> onSelected;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return PopupMenuButton<String>(
      tooltip: tooltip,
      icon: avatar,
      position: PopupMenuPosition.under,
      offset: const Offset(0, 6),
      constraints: const BoxConstraints.tightFor(width: 264),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(color: theme.colorScheme.outlineVariant),
      ),
      onSelected: onSelected,
      itemBuilder: (_) => [
        PopupMenuItem<String>(
          enabled: false,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                name,
                style: theme.textTheme.titleSmall,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              if (email.isNotEmpty)
                Text(
                  email,
                  style: theme.textTheme.bodySmall,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
            ],
          ),
        ),
        const PopupMenuDivider(),
        for (final (id, icon, title) in actions) ...[
          if (id == 'logout') const PopupMenuDivider(),
          PopupMenuItem<String>(
            value: id,
            height: 42,
            child: Row(
              children: [
                Icon(icon, size: 19, color: theme.colorScheme.onSurfaceVariant),
                const SizedBox(width: 12),
                Expanded(child: Text(title, style: theme.textTheme.bodyMedium)),
              ],
            ),
          ),
        ],
      ],
    );
  }
}
