import 'package:flutter/material.dart';

import 'launch_art.dart';

class ReleaseDialog extends StatelessWidget {
  const ReleaseDialog({
    super.key,
    required this.version,
    required this.highlights,
    required this.onDismiss,
    required this.onLater,
    required this.saving,
    required this.failed,
  });
  final String version;
  final List<Map<String, dynamic>> highlights;
  final VoidCallback onDismiss, onLater;
  final bool saving, failed;

  static const mint = Color(0xff80f5cc);
  static const ink = Color(0xff061a29);

  Widget banner(double width, bool compact) {
    final artWidth = width * .49;
    return DecoratedBox(
      decoration: const BoxDecoration(
        gradient: RadialGradient(
          center: Alignment(.54, .7),
          radius: 1.8,
          colors: [Color(0xff0a996b), Color(0xff02504d), Color(0xff071030)],
        ),
        border: Border(bottom: BorderSide(color: Color(0xff39526b))),
      ),
      child: Row(
        children: [
          Expanded(
            child: Padding(
              padding: EdgeInsets.fromLTRB(compact ? 16 : 28, 14, 0, 14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  if (!compact)
                    const Padding(
                      padding: EdgeInsets.only(bottom: 7),
                      child: Icon(
                        Icons.auto_awesome_rounded,
                        size: 20,
                        color: mint,
                      ),
                    ),
                  Text(
                    'LifeOS $version',
                    style: TextStyle(
                      fontSize: compact ? 14 : 16,
                      color: mint,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  const SizedBox(height: 6),
                  Semantics(
                    header: true,
                    child: Text(
                      'What’s new',
                      style: TextStyle(
                        fontSize: (width * .067).clamp(18.0, 32.0).toDouble(),
                        height: 1.12,
                        fontWeight: FontWeight.w800,
                        letterSpacing: -.7,
                        color: Colors.white,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          SizedBox(
            width: artWidth,
            height: artWidth * 2 / 3 + 5,
            child: const CustomPaint(painter: ReleaseKitten()),
          ),
        ],
      ),
    );
  }

  Widget highlight(Map<String, dynamic> item, bool compact) {
    final (icon, color) = switch (item['icon']) {
      'notifications' => (
        Icons.notifications_none_rounded,
        const Color(0xffff99cc),
      ),
      'offline' => (Icons.wifi_off_rounded, const Color(0xff7acaff)),
      'passkey' => (Icons.key_rounded, const Color(0xffceb1ff)),
      'screens' => (Icons.ondemand_video_rounded, const Color(0xff7acaff)),
      'cinema' => (Icons.movie_outlined, const Color(0xffffad52)),
      'wallet' => (
        Icons.account_balance_wallet_outlined,
        const Color(0xff79edc8),
      ),
      _ => (Icons.auto_awesome_outlined, mint),
    };
    return Padding(
      padding: EdgeInsets.symmetric(vertical: compact ? 10 : 13),
      child: Row(
        children: [
          Container(
            padding: EdgeInsets.all(compact ? 8 : 11),
            decoration: BoxDecoration(
              color: color.withValues(alpha: .15),
              border: Border.all(color: color.withValues(alpha: .21)),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Icon(icon, size: compact ? 22 : 26, color: color),
          ),
          SizedBox(width: compact ? 12 : 18),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  item['title'],
                  style: TextStyle(
                    color: const Color(0xfff6f8ff),
                    fontSize: compact ? 16 : 17,
                    height: 1.24,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  item['text'],
                  style: TextStyle(
                    color: const Color(0xffb4c2dc),
                    fontSize: compact ? 14 : 15,
                    height: 1.35,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      minimum: const EdgeInsets.symmetric(horizontal: 14, vertical: 16),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 464),
          child: Material(
            color: const Color(0xff0b1120),
            clipBehavior: Clip.antiAlias,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(24),
              side: const BorderSide(color: Color(0xff3d506e)),
            ),
            child: LayoutBuilder(
              builder: (context, box) {
                final compact = box.maxWidth < 420 || box.maxHeight < 640;
                final inset = compact ? 16.0 : 24.0;
                return Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Flexible(
                      child: SingleChildScrollView(
                        child: Column(
                          children: [
                            banner(box.maxWidth, compact),
                            Padding(
                              padding: EdgeInsets.fromLTRB(
                                inset,
                                compact ? 6 : 12,
                                inset,
                                0,
                              ),
                              child: Column(
                                children: [
                                  for (final (i, item)
                                      in highlights.indexed) ...[
                                    if (i > 0)
                                      const Divider(
                                        height: 1,
                                        color: Color(0xff263249),
                                      ),
                                    highlight(item, compact),
                                  ],
                                  if (failed) ...[
                                    const Text(
                                      'Couldn’t save your choice. Try again when connected.',
                                      style: TextStyle(
                                        color: Color(0xffffcb9c),
                                      ),
                                    ),
                                    TextButton(
                                      onPressed: onLater,
                                      child: const Text(
                                        'Remind me next time',
                                        style: TextStyle(
                                          color: Color(0xffc3d2ed),
                                        ),
                                      ),
                                    ),
                                  ],
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                    Padding(
                      padding: EdgeInsets.fromLTRB(inset, 9, inset, inset),
                      child: FilledButton.icon(
                        style: FilledButton.styleFrom(
                          backgroundColor: mint,
                          foregroundColor: ink,
                          minimumSize: Size(double.infinity, compact ? 48 : 52),
                          textStyle: const TextStyle(
                            fontSize: 17,
                            fontWeight: FontWeight.w800,
                          ),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(16),
                          ),
                        ),
                        onPressed: saving ? null : onDismiss,
                        icon: saving
                            ? null
                            : const Icon(Icons.check_rounded, size: 22),
                        label: Text(saving ? 'Saving…' : 'Got it'),
                      ),
                    ),
                  ],
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}
