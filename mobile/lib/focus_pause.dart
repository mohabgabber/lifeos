part of 'main.dart';

// Local decision aid for LifeOS app launches. It has no effect on Android
// system screens and never grants access through an app's PIN or role checks.
class FocusPause {
  String session = '', mode = 'Gentle';
  int until = 0, delay = 0;
  bool paused = false;
  Set<String> allowed = {};
  final Map<String, int> exceptions = {};

  void reset() {
    session = '';
    allowed.clear();
    exceptions.clear();
    until = 0;
    paused = false;
    delay = 0;
  }

  void update(Json response, int now, {Json? profile}) {
    final timer = response['timer'];
    if (timer is! Json) return;
    if (timer['phase'] != 'focus' ||
        timer['awaitingJoin'] == true ||
        timer['session'] is! String) {
      reset();
      return;
    }
    if (timer['session'] != session) reset();
    if (profile != null) {
      reset();
      final options = profile['options'];
      if (options == null || options['appPause'] != 'yes') return;
      session = timer['session'];
      mode = options['strength'] ?? 'Gentle';
      final seconds = number(profile['values']?['delay']).round();
      delay = mode == 'Deep focus'
          ? (seconds > 0 ? seconds.clamp(1, 120) : 15)
          : 0;
      allowed = _allowedApps(options);
    }
    if (session.isEmpty) return;
    paused = number(timer['pausedAt']) > 0;
    until =
        now + (number(timer['end']) - number(response['now'] ?? now)).round();
  }

  bool blocks(String app, int now) =>
      session.isNotEmpty &&
      !paused &&
      until > now &&
      _appLabels.containsKey(app) &&
      app != 'settings' &&
      app != 'daily' &&
      app != 'health' &&
      !allowed.contains(app) &&
      (exceptions[app] ?? 0) <= now;
  void allow(String app, int now) {
    exceptions[app] = math.min(until, now + 300000);
  }
}

Set<String> _allowedApps(Json settings) => (settings['modules'] ?? '')
    .toString()
    .toLowerCase()
    .split(RegExp(r'[,;\s]+'))
    .where(_appLabels.containsKey)
    .toSet();
final _sessions = Expando<FocusPause>();
FocusPause _focusLimits(LedgerApi api) => _sessions[api] ??= FocusPause();
int _wallClock() => DateTime.now().millisecondsSinceEpoch;

class _FocusPauseDialog extends StatefulWidget {
  const _FocusPauseDialog(this.guard, this.app);
  final FocusPause guard;
  final String app;
  @override
  State<_FocusPauseDialog> createState() => _FocusPauseDialogState();
}

class _FocusPauseDialogState extends State<_FocusPauseDialog> {
  Timer? countdown;
  int? deadline;
  @override
  void initState() {
    super.initState();
    countdown = Timer.periodic(const Duration(milliseconds: 500), (_) {
      if (!mounted) return;
      if (!widget.guard.blocks(widget.app, _wallClock()) &&
          ModalRoute.isCurrentOf(context) == true) {
        Navigator.pop(context, true);
        return;
      }
      setState(() {});
    });
  }

  @override
  void dispose() {
    countdown?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final guard = widget.guard;
    final ask = guard.mode != 'Gentle' && deadline == null;
    final left = math.max(0, ((deadline ?? 0) - _wallClock()) / 1000).ceil();
    final minutes = math.max(1, (guard.until - _wallClock()) / 60000).ceil();
    return AlertDialog(
      icon: const Icon(Icons.timer_outlined),
      title: Text(_t('Focus is active')),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text("${_t(_appLabels[widget.app]!)} · $minutes ${_t('min left')}"),
          gap(),
          Text(
            _t(
              'The exception applies when opening the app. It won’t interrupt work already in progress.',
            ),
            style: muted,
          ),
        ],
      ),
      scrollable: true,
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context, false),
          child: Text(_t('Stay here')),
        ),
        FilledButton(
          onPressed: left > 0
              ? null
              : () {
                  if (ask) {
                    setState(
                      () => deadline = _wallClock() + guard.delay * 1000,
                    );
                    return;
                  }
                  if ((deadline ?? 0) > _wallClock()) return;
                  Navigator.pop(context, true);
                },
          child: Text(
            left > 0
                ? "${_t('Wait')} $left s"
                : _t(ask ? 'Request an exception' : 'Allow for five minutes'),
          ),
        ),
      ],
    );
  }
}
