import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';

import 'package:flutter/material.dart';

import 'launch_art.dart';

import 'package:intl/intl.dart';
import 'package:timezone/data/latest.dart' as zones;
import 'package:timezone/timezone.dart' as tz;
import 'package:url_launcher/url_launcher.dart' as links;

import 'api.dart';

bool _ready = false;
DateTime skyTime(DateTime instant, String? zone) {
  if (zone == null || zone.isEmpty) {
    return instant.toLocal();
  }
  if (!_ready) {
    zones.initializeTimeZones();
    _ready = true;
  }
  try {
    return tz.TZDateTime.from(instant, tz.getLocation(zone));
  } catch (_) {
    return instant.toUtc();
  }
}

String skyGreeting(int hour) => switch (hour) {
  < 5 || >= 22 => 'Good night',
  < 12 => 'Good morning',
  < 18 => 'Good afternoon',
  _ => 'Good evening',
};
(String, IconData) skyCondition(int code, bool day) => switch (code) {
  0 => ('Clear', day ? Icons.wb_sunny_outlined : Icons.nightlight_outlined),
  1 => (
    'Mostly clear',
    day ? Icons.wb_sunny_outlined : Icons.nightlight_outlined,
  ),
  2 => ('Partly cloudy', Icons.wb_cloudy_outlined),
  3 => ('Overcast', Icons.cloud_outlined),
  45 || 48 => ('Fog', Icons.foggy),
  >= 51 && <= 57 => ('Drizzle', Icons.grain_outlined),
  >= 61 && <= 67 => ('Rain', Icons.water_drop_outlined),
  >= 71 && <= 77 || 85 || 86 => ('Snow', Icons.ac_unit),
  >= 80 && <= 82 => ('Showers', Icons.water_drop_outlined),
  >= 95 && <= 99 => ('Thunderstorms', Icons.thunderstorm_outlined),
  _ => ('Current weather', Icons.cloud_outlined),
};

class HomeSky extends StatefulWidget {
  const HomeSky({super.key, required this.api, required this.preferences});
  final LedgerApi api;
  final Json preferences;
  @override
  State<HomeSky> createState() => _HomeSkyState();
}

class _HomeSkyState extends State<HomeSky>
    with SingleTickerProviderStateMixin, WidgetsBindingObserver {
  late final AnimationController glow;
  late final Timer clock;
  // A reparented Home can still be mounted between deactivate and activate.
  // In that interval inherited widget lookups are not permitted.
  bool attached = true;
  @override
  void deactivate() {
    attached = false;
    super.deactivate();
  }

  @override
  void activate() {
    super.activate();
    attached = true;
  }

  Timer? refresh;
  Json? weather;
  bool failed = false;
  int serial = 0;
  Json? get city => widget.preferences['weatherCity'] as Json?;
  String get _cacheKey {
    final scope = utf8.encode(
      jsonEncode([widget.api.origin, widget.api.token, city]),
    );
    return 'sky.${sha256.convert(scope)}';
  }

  Future<void> _restore(int generation, String key) async {
    try {
      final value =
          jsonDecode(await LedgerApi.storage.read(key: key) ?? '{}') as Json;
      if (!mounted ||
          key != _cacheKey ||
          generation != serial ||
          weather != null) {
        return;
      }
      final age =
          DateTime.now().millisecondsSinceEpoch - (value['at'] as int? ?? 0);
      if (age >= 0 && age < 21600000 && value['sky']?['temperature'] is num) {
        setState(() => weather = value['sky']);
      }
    } catch (_) {}
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    glow = AnimationController(
      vsync: this,
      duration: const Duration(seconds: 8),
    );
    clock = Timer.periodic(const Duration(seconds: 10), (_) {
      if (!mounted || !attached || !TickerMode.valuesOf(context).enabled) {
        return;
      }
      setState(() {});
      _animate();
    });
    _reset();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _animate();
  }

  void _animate() {
    if (!attached ||
        !TickerMode.valuesOf(context).enabled ||
        MediaQuery.disableAnimationsOf(context) ||
        widget.preferences['motion'] == 'reduced') {
      glow.stop();
    } else if (!glow.isAnimating && TickerMode.valuesOf(context).enabled) {
      // Give the compositor a rest between passes, and keep hidden tabs idle.
      glow.animateTo(glow.value < .5 ? 1 : 0, curve: Curves.easeInOut);
    }
  }

  @override
  void didUpdateWidget(HomeSky oldWidget) {
    super.didUpdateWidget(oldWidget);
    final old = oldWidget.preferences['weatherCity'] as Json?;
    if (old?['latitude'] != city?['latitude'] ||
        old?['longitude'] != city?['longitude'] ||
        oldWidget.api != widget.api) {
      _reset();
    }
    if (oldWidget.preferences['motion'] != widget.preferences['motion']) {
      _animate();
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      setState(() {});
      unawaited(_fetch());
    }
  }

  void _reset() {
    serial++;
    weather = null;
    failed = false;
    refresh?.cancel();
    if (city == null) {
      return;
    }
    unawaited(_fetch());
    if (widget.api.token.isNotEmpty) {
      unawaited(_restore(serial, _cacheKey));
    }
    refresh = Timer.periodic(const Duration(minutes: 15), (_) {
      if (mounted &&
          attached &&
          TickerMode.valuesOf(context).enabled &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(_fetch());
      }
    });
  }

  Future<void> _fetch() async {
    final here = city;
    if (here == null) {
      return;
    }
    final request = ++serial;
    final session = widget.api.accessRevision;
    if (failed) {
      setState(() => failed = false);
    }
    try {
      final result = await widget.api.post('v1/home-weather', {'city': here});
      if (mounted &&
          serial == request &&
          session == widget.api.accessRevision) {
        setState(() => weather = result);
        if (widget.api.token.isNotEmpty) {
          unawaited(
            LedgerApi.storage
                .write(
                  key: _cacheKey,
                  value: jsonEncode({
                    'at': DateTime.now().millisecondsSinceEpoch,
                    'sky': result,
                  }),
                )
                .catchError((_) {}),
          );
        }
      }
    } catch (_) {
      if (mounted && serial == request) {
        setState(() {
          failed = true;
        });
      }
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    glow.dispose();
    clock.cancel();
    refresh?.cancel();
    super.dispose();
  }

  Future<void> _pick() async {
    await showDialog<void>(
      context: context,
      builder: (_) => _CityDialog(api: widget.api, hasCity: city != null),
    );
  }

  @override
  Widget build(BuildContext context) {
    final place = city;
    final selected =
        (place?['timezone'] ?? widget.preferences['timeZone']) as String?;
    final now = skyTime(DateTime.now(), selected);
    final day = weather?['day'] as bool? ?? (now.hour >= 6 && now.hour < 18);
    final name = (widget.preferences['homeName'] as String? ?? '').trim();
    final quote = widget.preferences['homeQuote'] as Json?;
    final observation = weather;
    final (condition, icon) = skyCondition(
      (observation?['code'] as num? ?? 0).toInt(),
      day,
    );
    final greetingText = skyGreeting(now.hour);
    final title = name.isEmpty ? greetingText : '$greetingText, $name';
    return LayoutBuilder(
      builder: (context, box) {
        final wide = box.maxWidth >= 830;
        final greeting = Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Semantics(
              header: true,
              child: Text(
                title,
                style: TextStyle(
                  color: Colors.white,
                  fontSize: wide ? 36 : 26,
                  fontWeight: FontWeight.w700,
                  height: 1.16,
                  letterSpacing: -.8,
                ),
              ),
            ),
            if (quote != null) ...[
              SizedBox(height: wide ? 17 : 12),
              Text(
                '“${quote['text']}”',
                style: TextStyle(
                  color: const Color(0xfff4f8ff),
                  fontSize: wide ? 19 : 16,
                  height: 1.42,
                  fontStyle: FontStyle.italic,
                  fontFamily: 'Georgia',
                  fontFamilyFallback: const ['serif'],
                ),
              ),
              const SizedBox(height: 8),
              Tooltip(
                message: quote['source'] as String,
                child: Text(
                  quote['author'] as String,
                  style: const TextStyle(
                    color: Color(0xffa4f1dc),
                    fontWeight: FontWeight.w600,
                    fontSize: 13,
                  ),
                ),
              ),
            ],
          ],
        );
        final info = DecoratedBox(
          decoration: BoxDecoration(
            color: const Color(0xaf071c32),
            borderRadius: BorderRadius.circular(19),
            border: Border.all(color: Colors.white24),
          ),
          child: Padding(
            padding: EdgeInsets.all(wide ? 18 : 12),
            child: Wrap(
              spacing: 18,
              runSpacing: 12,
              crossAxisAlignment: WrapCrossAlignment.center,
              alignment: WrapAlignment.spaceEvenly,
              children: [
                Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Tooltip(
                      message: selected ?? 'Local time',
                      child: Text(
                        DateFormat('HH:mm').format(now),
                        style: TextStyle(
                          fontSize: wide ? 46 : 35,
                          fontWeight: FontWeight.w600,
                          height: 1.08,
                          letterSpacing: -1.6,
                          color: Colors.white,
                        ),
                      ),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      DateFormat('EEE, MMM d').format(now),
                      style: const TextStyle(color: Colors.white, fontSize: 13),
                    ),
                  ],
                ),
                ConstrainedBox(
                  constraints: BoxConstraints(
                    maxWidth: wide
                        ? 224
                        : box.maxWidth > 350
                        ? 164
                        : 210,
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      OutlinedButton(
                        style: OutlinedButton.styleFrom(
                          foregroundColor: Colors.white,
                          backgroundColor: Colors.white10,
                          side: const BorderSide(color: Colors.white24),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 9,
                            vertical: 10,
                          ),
                          minimumSize: const Size(0, 42),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(12),
                          ),
                        ),
                        onPressed: _pick,
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const Icon(Icons.location_on_outlined, size: 16),
                            const SizedBox(width: 5),
                            Flexible(
                              child: Text(
                                place == null
                                    ? 'Choose Location'
                                    : '${place['name']}, ${place['country']}',
                                textAlign: TextAlign.center,
                                style: const TextStyle(fontSize: 13),
                              ),
                            ),
                            const Icon(Icons.expand_more, size: 15),
                          ],
                        ),
                      ),
                      if (place != null) ...[
                        const SizedBox(height: 6),
                        if (observation != null)
                          Wrap(
                            alignment: WrapAlignment.center,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            spacing: 6,
                            children: [
                              Icon(
                                icon,
                                size: 24,
                                color: const Color(0xffffdd9a),
                              ),
                              Text(
                                '${(observation['temperature'] as num).round()}°C',
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontSize: 21,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              Text(
                                failed ? '$condition · saved' : condition,
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontSize: 13,
                                ),
                              ),
                            ],
                          )
                        else if (failed)
                          TextButton.icon(
                            onPressed: _fetch,
                            icon: const Icon(Icons.refresh, size: 16),
                            label: const Text('Retry weather'),
                          )
                        else
                          const Text(
                            'Checking weather…',
                            style: TextStyle(color: Colors.white, fontSize: 13),
                          ),
                        const SizedBox(height: 5),
                        InkWell(
                          onTap: () => links.launchUrl(
                            Uri.parse('https://open-meteo.com/'),
                          ),
                          child: const Padding(
                            padding: EdgeInsets.symmetric(vertical: 4),
                            child: Text(
                              'Weather by Open-Meteo',
                              style: TextStyle(
                                fontSize: 11,
                                color: Color(0xffd3e7fa),
                                decoration: TextDecoration.underline,
                                decorationColor: Colors.white54,
                              ),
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
        );
        return ClipRRect(
          borderRadius: BorderRadius.circular(wide ? 27 : 21),
          child: Stack(
            children: [
              Positioned.fill(
                child: RepaintBoundary(
                  child: CustomPaint(painter: HorizonArt(day)),
                ),
              ),
              Positioned.fill(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: day
                          ? const [Color(0xec061b30), Color(0x68102336)]
                          : const [Color(0xf010172f), Color(0x97131738)],
                    ),
                  ),
                ),
              ),
              Positioned.fill(
                child: RepaintBoundary(
                  child: AnimatedBuilder(
                    animation: glow,
                    builder: (context, _) => DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment(-1.4 + glow.value, -1),
                          end: Alignment(.45 + glow.value, 1),
                          colors: const [
                            Color(0x5731a3b5),
                            Colors.transparent,
                            Color(0x56795ce9),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              ),
              Padding(
                padding: EdgeInsets.all(wide ? 32 : 18),
                child: wide
                    ? Row(
                        children: [
                          Expanded(child: greeting),
                          const SizedBox(width: 25),
                          SizedBox(width: 421, child: info),
                        ],
                      )
                    : Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [greeting, const SizedBox(height: 18), info],
                      ),
              ),
            ],
          ),
        );
      },
    );
  }
}

class _CityDialog extends StatefulWidget {
  const _CityDialog({required this.api, required this.hasCity});
  final LedgerApi api;
  final bool hasCity;
  @override
  State<_CityDialog> createState() => _CityDialogState();
}

class _CityDialogState extends State<_CityDialog> {
  Timer? debounce;
  int version = 0;
  bool busy = false, saving = false, empty = false;
  String error = '';
  List<Json> cities = [];
  void find(String text) {
    final term = text.trim();
    final request = ++version;
    debounce?.cancel();
    setState(() {
      cities = [];
      busy = term.length >= 2;
      error = '';
      empty = false;
    });
    if (!busy) {
      return;
    }
    debounce = Timer(const Duration(milliseconds: 450), () async {
      try {
        final response = await widget.api.post('v1/home-weather', {
          'query': term,
        });
        if (!mounted || version != request) {
          return;
        }
        setState(() {
          cities = (response['cities'] as List).cast<Json>();
          empty = cities.isEmpty;
          busy = false;
        });
      } catch (_) {
        if (mounted && version == request) {
          setState(() {
            busy = false;
            error = 'City search unavailable. Try again shortly.';
          });
        }
      }
    });
  }

  Future<void> save(Json? place) async {
    if (saving) {
      return;
    }
    final api = widget.api;
    final session = api.accessRevision;
    debounce?.cancel();
    version++;
    setState(() {
      saving = true;
      busy = false;
      error = '';
    });
    try {
      final result = await api.post('v1/preferences/weather', {'city': place});
      if (api.accessRevision != session) {
        return;
      }
      api.preferences.value = result;
      if (mounted) {
        Navigator.of(context).pop();
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          saving = false;
          error = 'Could not save the location. Please try again.';
        });
      }
    }
  }

  @override
  void dispose() {
    debounce?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !saving,
    child: AlertDialog(
      scrollable: true,
      title: const Text('Choose Location'),
      content: SizedBox(
        width: 420,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              autofocus: true,
              enabled: !saving,
              onChanged: find,
              decoration: const InputDecoration(
                labelText: 'City and country',
                hintText: 'Cairo, Egypt',
                prefixIcon: Icon(Icons.search),
              ),
            ),
            const SizedBox(height: 12),
            Text(
              'Searches go to Open-Meteo. Your choice sets the Home clock on all your devices.',
              style: Theme.of(context).textTheme.bodySmall,
            ),
            if (busy || saving)
              const Padding(
                padding: EdgeInsets.only(top: 14),
                child: LinearProgressIndicator(),
              ),
            if (error.isNotEmpty || empty)
              Padding(
                padding: const EdgeInsets.only(top: 14),
                child: Text(
                  empty
                      ? 'No matching cities. Try the city name alone.'
                      : error,
                ),
              ),
            for (final city in cities)
              ListTile(
                contentPadding: const EdgeInsets.symmetric(
                  vertical: 4,
                  horizontal: 6,
                ),
                title: Text('${city['name']}, ${city['country']}'),
                subtitle: Text(
                  [
                    city['admin1'],
                    city['timezone'],
                  ].whereType<String>().join(' · '),
                ),
                enabled: !saving,
                onTap: () => save(city),
              ),
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton(
                onPressed: () =>
                    links.launchUrl(Uri.parse('https://www.geonames.org/')),
                child: const Text('Location data by GeoNames'),
              ),
            ),
          ],
        ),
      ),
      actions: [
        if (widget.hasCity)
          TextButton(
            onPressed: saving ? null : () => save(null),
            child: const Text('Clear location'),
          ),
        TextButton(
          onPressed: saving ? null : () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
      ],
    ),
  );
}
