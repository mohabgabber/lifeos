import 'dart:async';
import 'dart:math' as math;
import 'dart:typed_data' show Endian;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

// Per navigator so simultaneous desktop panes don't queue a row of old toasts.
final _awards = Expando<OverlayEntry>();
Future<void> _signal(bool major, String event) async {
  final start = switch (event) {
    'lesson' => 460,
    'quiz' => 540,
    'chapter' => 595,
    'graduation' => 640,
    'applied' => 680,
    'combo' => 740,
    'correction' => 490,
    _ => 510,
  };
  // One short rising pulse, PCM16 mono. Reuse the native low-latency effects channel.
  try {
    final n = major ? 3200 : 1200, data = ByteData(n * 2);
    for (int i = 0; i < n; i++) {
      final t = i / n;
      data.setInt16(
        i * 2,
        (math.sin(2 * math.pi * (start + (major ? 320 : 190) * t) * i / 16000) *
                math.sin(math.pi * t) *
                2000)
            .round(),
        Endian.little,
      );
    }
    await const MethodChannel('lifeos/tones')
        .invokeMethod<void>('play', data.buffer.asUint8List());
  } catch (_) {
    /* Effects must never interrupt saving study progress. */
  }
}

void academyFeedback(
  BuildContext context,
  dynamic payload, {
  bool quiet = false,
}) {
  if (payload is! Map ||
      payload['studyAward'] is! Map ||
      !context.mounted ||
      !TickerMode.valuesOf(context).enabled) {
    return;
  }
  final reward = payload['studyAward'];
  final major = reward['major'] == true;
  final motion =
      reward['motion'] == true && !MediaQuery.disableAnimationsOf(context);
  if (reward['haptics'] == true) {
    unawaited(
      (major ? HapticFeedback.mediumImpact() : HapticFeedback.selectionClick())
          .catchError((_) {}),
    );
  }
  if (reward['title'] == '') {
    return;
  }
  final String event = reward['event'] ?? '';
  if (!quiet && event != 'submitted' && reward['sound'] == true) {
    unawaited(_signal(major, event));
  }
  final host = Overlay.maybeOf(context);
  if (host == null) {
    return;
  }
  final old = _awards[host];
  if (old != null) {
    old.remove();
    old.dispose();
  }
  final entry = OverlayEntry(
    builder: (ctx) => Positioned(
      left: 8,
      right: 8,
      top: MediaQuery.paddingOf(ctx).top + 12,
      child: IgnorePointer(
        child: Center(
          child: TweenAnimationBuilder<double>(
            duration: Duration(milliseconds: motion ? 1760 : 1),
            tween: Tween<double>(begin: 0, end: 1),
            builder: (context, t, child) {
              final v = motion
                  ? math.min(1.0, math.min(t * 7, (1 - t) * 6))
                  : 1.0;
              return Transform.translate(
                offset: Offset(0, -14 * (1 - v)),
                child: Opacity(
                  opacity: v,
                  child: CustomPaint(
                    painter: major && motion ? _Sparks(t) : null,
                    child: child,
                  ),
                ),
              );
            },
            child: Material(
              color: Colors.transparent,
              child: Semantics(
                liveRegion: true,
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 19,
                    vertical: 14,
                  ),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(30),
                    gradient: LinearGradient(
                      colors: major
                          ? const [Color(0xffffde95), Color(0xffffb496)]
                          : const [Color(0xff81efce), Color(0xff8ecbff)],
                    ),
                    boxShadow: const [
                      BoxShadow(
                        color: Color(0x44000000),
                        blurRadius: 16,
                        offset: Offset(0, 4),
                      ),
                    ],
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        switch (event) {
                          'graduation' => Icons.school,
                          'chapter' => Icons.auto_stories,
                          'correction' => Icons.restore,
                          'submitted' => Icons.bookmark_outline,
                          'applied' => Icons.functions,
                          _ =>
                            major
                                ? Icons.emoji_events_rounded
                                : Icons.bolt_rounded,
                        },
                        color: const Color(0xff101d30),
                        size: 21,
                      ),
                      const SizedBox(width: 8),
                      Flexible(
                        child: Text(
                          "${reward['title']}   +${reward['xp']} XP",
                          style: const TextStyle(
                            color: Color(0xff101d30),
                            fontSize: 15,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    ),
  );
  host.insert(entry);
  _awards[host] = entry;
  Timer(const Duration(milliseconds: 1800), () {
    if (_awards[host] == entry && host.mounted) {
      entry.remove();
      entry.dispose();
      _awards[host] = null;
    }
  });
}

class _Sparks extends CustomPainter {
  const _Sparks(this.t);
  final double t;
  @override
  void paint(Canvas canvas, Size size) {
    for (int i = 0; i < 24; i++) {
      final angle = i * math.pi / 12;
      final r = Curves.easeOut.transform(t);
      final p = Offset(
        size.width / 2 + math.cos(angle) * (size.width * .36 + r * 95),
        size.height * .5 + math.sin(angle) * r * 80 + t * t * 64,
      );
      final color = const [
        Color(0xff8aedce),
        Color(0xffffcc71),
        Color(0xffc3acff),
      ][i % 3];
      canvas.drawLine(
        p,
        p + Offset(math.cos(angle + 8 * t), math.sin(angle + 8 * t)) * 7,
        Paint()
          ..color = color.withValues(alpha: 1 - t)
          ..strokeWidth = 3
          ..strokeCap = StrokeCap.round,
      );
    }
  }

  @override
  bool shouldRepaint(_Sparks old) => t != old.t;
}
