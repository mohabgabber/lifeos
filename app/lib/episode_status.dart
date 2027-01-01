import 'package:flutter/material.dart';

class EpisodeStatus extends StatelessWidget {
  const EpisodeStatus({
    super.key,
    required this.position,
    required this.duration,
    required this.played,
    required this.color,
  });
  final double position, duration;
  final bool played;
  final Color color;
  String clock(int seconds) {
    final h = seconds ~/ 3600;
    final m = ((seconds ~/ 60) % 60).toString().padLeft(h > 0 ? 2 : 1, '0');
    final s = (seconds % 60).toString().padLeft(2, '0');
    return h > 0 ? '$h:$m:$s' : '$m:$s';
  }

  @override
  Widget build(BuildContext context) {
    final known = duration.isFinite && duration > 0;
    final done = played || (known && position >= duration);
    if (!done && (!position.isFinite || position <= 0)) {
      return const SizedBox.shrink();
    }
    final label = done
        ? 'Played'
        : known
        ? '${clock((duration - position).ceil())} left'
        : '${clock(position.floor())} played';
    return Padding(
      padding: const EdgeInsets.only(top: 4),
      child: Row(
        children: [
          if (done)
            Icon(Icons.check_circle_rounded, color: color, size: 15)
          else if (known)
            Flexible(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 88),
                child: LinearProgressIndicator(
                  semanticsLabel: 'Episode progress',
                  value: position / duration,
                  minHeight: 4,
                  color: color,
                  backgroundColor: color.withValues(alpha: 0.2),
                  borderRadius: BorderRadius.circular(4),
                ),
              ),
            ),
          if (done || known) const SizedBox(width: 7),
          Flexible(
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: color,
                fontSize: 12,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
