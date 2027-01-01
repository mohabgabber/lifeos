part of 'main.dart';

Widget _readSlider(
  Json f,
  String key,
  String label,
  int min,
  int max,
  int normal,
  VoidCallback draw,
) {
  final n = (f[key] as num? ?? normal).clamp(min, max);
  return Row(
    children: [
      SizedBox(width: 120, child: Text('$label · $n')),
      Expanded(
        child: Slider(
          value: n.toDouble(),
          min: min.toDouble(),
          max: max.toDouble(),
          onChanged: (v) {
            f[key] = v.round();
            draw();
          },
        ),
      ),
    ],
  );
}

Future<bool> _editSaved(BuildContext context, LedgerApi api, Json x) async {
  String tags = x['tags'] ?? '';
  final action = await showDialog<String>(
    context: context,
    builder: (c) => AlertDialog(
      title: Text(x['title'], maxLines: 2, overflow: TextOverflow.ellipsis),
      content: TextFormField(
        initialValue: tags,
        maxLength: 80,
        decoration: const InputDecoration(
          labelText: 'Tags, separated by commas',
        ),
        onChanged: (v) => tags = v,
      ),
      actions: [
        if (x['saved'] == true)
          TextButton(
            onPressed: () => Navigator.pop(c, 'unbookmark'),
            child: const Text('Remove'),
          ),
        TextButton(
          onPressed: () => Navigator.pop(c),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(c, 'bookmark'),
          child: const Text('Save'),
        ),
      ],
    ),
  );
  if (action == null || !context.mounted) return false;
  final mark =
      x['app'] == 'cinema' && x['saved'] != true && number(x['position']) > 0;
  final key =
      x['ref'] ??
      (mark ? "${x['id']}#${number(x['position']).floor()}" : x['id']);
  await api.post('v1/library-desk', {
    'mode': action,
    'id': key,
    'app': x['app'],
    'tags': tags,
  });
  return true;
}

({String title, String detail, Widget icon, VoidCallback run})? _suggestCommand(
  BuildContext context,
  LedgerApi api,
  String raw,
) {
  final m = RegExp(
    r'^(expense|task|event|water|weight|focus|play|stock)\s+(.+)$',
    caseSensitive: false,
  ).firstMatch(raw);
  final symbol = RegExp(r'^[A-Z]{2,6}$').hasMatch(raw);
  if (m == null && !symbol) return null;
  final op = m?[1]?.toLowerCase() ?? 'stock', value = m?[2]?.trim() ?? raw;
  final amount = double.tryParse(value.split(' ').first);
  if (['water', 'weight', 'expense'].contains(op) &&
      (amount == null || !amount.isFinite || amount <= 0)) {
    return null;
  }
  if (op == 'focus' &&
      (int.tryParse(value) == null ||
          int.parse(value) < 1 ||
          int.parse(value) > 180)) {
    return null;
  }
  if (op == 'play' && value.toLowerCase() != 'favorites') return null;
  final title = op[0].toUpperCase() + op.substring(1);
  Future<void> run() async {
    try {
      if (op == 'focus') {
        final old = await api.post('v1/mind/timer', {});
        if (!context.mounted) return;
        final result = await api.post('v1/mind/timer', {
          'command': 'start',
          'listen': true,
          'version': old['version'],
          'plan': {
            ...old['timer']['plan'] as Json,
            'work': int.parse(value),
            'rounds': 1,
          },
        });
        if (result['stale'] == true) {
          throw const ApiFailure('Timer changed. Check your current session.');
        }
        api.focusUpdate(result);
        api.launchApp?.call('daily');
        return;
      }
      if (op == 'play' || op == 'stock') {
        final app = op == 'stock'
            ? 'markets'
            : op == 'play'
            ? 'music'
            : 'hobbies';
        api.libraryJump = {
          'app': app,
          'id': op == 'play' ? 'favorites' : value,
          'kind': op == 'play' ? 'favorites' : op,
          'title': op == 'play' ? 'Favorites' : value,
        };
        api.launchApp?.call(app);
        return;
      }
      final tomorrow =
          op == 'task' && value.toLowerCase().endsWith(' tomorrow');
      final text = op == 'expense'
          ? value.split(' ').skip(1).join(' ')
          : tomorrow
          ? value.substring(0, value.length - 9)
          : value;
      final now = DateTime.now();
      await _quickCapture(
        context,
        api,
      initialKind: title,
        initialTitle: op == 'water' || op == 'weight' ? '' : text,
        initialQuantity: amount?.toString(),
        initialDate: tomorrow
            ? DateTime(now.year, now.month, now.day + 1, now.hour, now.minute)
            : null,
      );
    } catch (e) {
      if (context.mounted) notice(context, reason(e));
    }
  }

  return (
    title: '$title · $value',
    detail: op == 'focus' ? 'Start one focus round' : 'Open in LifeOS',
    icon: const Icon(Icons.bolt_rounded),
    run: () => unawaited(run()),
  );
}

class _CityWeather extends StatefulWidget {
  const _CityWeather(this.room);
  final ModuleSession room;
  @override
  State<_CityWeather> createState() => _CityWeatherState();
}

class _CityWeatherState extends State<_CityWeather> {
  Json data = {};
  bool busy = false;
  String error = '';
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  Future<void> load({String city = '', bool clear = false}) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = '';
    });
    final room = widget.room;
    try {
      final result = await room.api.post('v1/forecasts/weather', {
        'city': city,
        'clear': clear,
      });
      if (!mounted || !room.active) return;
      final available = result['temp'] is num && result['place'] is String;
      setState(() => data = available ? result : <String, dynamic>{});
      _companion.weather(
        room.api,
        data.isEmpty ? '' : current,
        data.isEmpty ? '' : outlook,
        protected:
            room.grant['pinEnabled'] != false ||
            room.grant['restricted'] == true,
      );
    } catch (e) {
      if (mounted) setState(() => error = reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  String get current =>
      "${data['place']} · ${(data['temp'] as num).round()}°C · ${data['condition']}";
  String get outlook =>
      data['low'] is! num || data['high'] is! num || data['rain'] is! num
      ? 'Tomorrow’s forecast is unavailable'
      : "Tomorrow  ${(data['low'] as num).round()}–${(data['high'] as num).round()}°C   ·   ${data['rain']}% rain";
  Future<void> choose() async {
    String name = '';
    final value = await showDialog<String>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Local weather'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              'Only your chosen city is sent to Open-Meteo. Your recorded routes stay private.',
            ),
            const SizedBox(height: 14),
            TextField(
              autofocus: true,
              decoration: const InputDecoration(labelText: 'City'),
              onChanged: (v) => name = v,
              onSubmitted: (v) => Navigator.pop(c, v),
            ),
          ],
        ),
        actions: [
          if (data.isNotEmpty)
            TextButton(
              onPressed: () => Navigator.pop(c, ''),
              child: const Text('Remove'),
            ),
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, name),
            child: const Text('Show'),
          ),
        ],
      ),
    );
    if (value != null && mounted) await load(city: value, clear: value == '');
  }

  @override
  Widget build(BuildContext context) {
    final warm = data['day'] == true && data['condition'] == 'Clear';
    return Container(
      margin: const EdgeInsets.only(bottom: 12),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(22),
        gradient: LinearGradient(
          colors: [
            warm ? const Color(0xff844817) : const Color(0xff253961),
            const Color(0xff172036),
          ],
        ),
      ),
      child: ListTile(
        contentPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 6),
        leading: Icon(
          warm ? Icons.wb_sunny_rounded : Icons.cloud_outlined,
          color: Colors.white,
        ),
        title: Text(
          data.isEmpty ? 'Choose a city for weather' : current,
          style: const TextStyle(
            color: Colors.white,
            fontWeight: FontWeight.bold,
          ),
        ),
        subtitle: Text(
          error.isNotEmpty
              ? error
              : data.isEmpty
              ? 'Optional · Open-Meteo'
              : '$outlook\n${data["stale"] == true ? "Last saved · " : ""}Open-Meteo',
          style: const TextStyle(color: Colors.white70),
        ),
        trailing: busy
            ? const SizedBox.square(
                dimension: 16,
                child: CircularProgressIndicator(),
              )
            : const Icon(Icons.chevron_right, color: Colors.white),
        onTap: busy ? null : choose,
      ),
    );
  }
}

class _PulseIcon extends StatelessWidget {
  const _PulseIcon(this.api, this.id, this.size, this.art);
  final LedgerApi api;
  final String id;
  final double size;
  final Widget art;
  @override
  Widget build(BuildContext context) {
    if (!const {
      'music',
      'daily',
      'cinema',
      'learning',
      'markets',
      'shield',
      'projects',
      'forecasts',
    }.contains(id)) {
      return art;
    }
    return AnimatedBuilder(
      animation: Listenable.merge([
        api.obscured,
        api.iconLights,
        if (id == 'music') api.musicStrip,
        if (id == 'daily') api.focusStrip,
        if (id == 'cinema') ...[api.cinemaStrip, api.movieRatio],
      ]),
      builder: (context, child) {
        if (api.obscured.value || api.token.isEmpty) return art;
        final value = api.iconLights.value[id];
        final f = api.focusStrip.value;
        if (id == 'daily' && f != null) {
          final end = number(f['end']),
              start = number(f['start']),
              paused = number(f['pausedAt']);
          return StreamBuilder<int>(
            stream: Stream<int>.periodic(const Duration(seconds: 15), (n) => n),
            builder: (_, _) {
              final now = paused > 0
                  ? paused
                  : DateTime.now().millisecondsSinceEpoch + number(f['offset']);
              return ring([
                ((now - start) / math.max(end - start, 1)).clamp(0.0, 1.0),
              ]);
            },
          );
        }
        if (id == 'cinema' && api.cinemaStrip.value != null) {
          return ring([api.movieRatio.value]);
        }
        if (id == 'projects' && value is num) return ring([value.toDouble()]);
        final glyph = switch (id) {
          'music' when api.musicStrip.value?.playing == true =>
            Icons.graphic_eq,
          'learning' when value == true => Icons.auto_awesome,
          'shield' when value == true => Icons.check,
          'forecasts' when value != null =>
            value == 'Clear' ? Icons.wb_sunny : Icons.cloud,
          'markets' when value != null =>
            number(value) > 0 ? Icons.trending_up : Icons.trending_down,
          _ => null,
        };
        if (glyph == null) return art;
        return Stack(
          clipBehavior: Clip.none,
          children: [
            art,
            Positioned(
              bottom: 0,
              right: -1,
              child: _LightGlyph(
                glyph,
                size * .38,
                id == 'markets' && number(value) < 0
                    ? const Color(0xffff9583)
                    : mint,
              ),
            ),
          ],
        );
      },
    );
  }

  Widget ring(List<double> parts) => Stack(
    alignment: Alignment.center,
    children: [
      art,
      for (final (i, n) in parts.take(3).indexed)
        SizedBox.square(
          dimension: size * (.97 - i * .13),
          child: CircularProgressIndicator(
            strokeCap: StrokeCap.round,
            value: n,
            color: [mint, const Color(0xff8abaff), const Color(0xffe7bd72)][i],
            backgroundColor: Colors.white12,
            strokeWidth: math.max(1.3, size * .044),
          ),
        ),
    ],
  );
}

class _LightGlyph extends StatefulWidget {
  const _LightGlyph(this.icon, this.size, this.color);
  final IconData icon;
  final double size;
  final Color color;
  @override
  State<_LightGlyph> createState() => _LightState();
}

class _LightState extends State<_LightGlyph>
    with SingleTickerProviderStateMixin {
  late final pulse = AnimationController(
    vsync: this,
    lowerBound: .76,
    upperBound: 1,
    duration: Duration(
      milliseconds: widget.icon == Icons.graphic_eq ? 440 : 1600,
    ),
  );
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context) || !TickerMode.valuesOf(context).enabled) {
      pulse.value = 1;
    } else if (pulse.isDismissed) {
      pulse.forward();
    }
  }
  @override
  void dispose() {
    pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ScaleTransition(
    scale: pulse,
    child: DecoratedBox(
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: const Color(0xff101d2d),
        boxShadow: [
          BoxShadow(color: widget.color.withValues(alpha: .35), blurRadius: 6),
        ],
      ),
      child: Padding(
        padding: const EdgeInsets.all(2),
        child: Icon(widget.icon, size: widget.size, color: widget.color),
      ),
    ),
  );
}
