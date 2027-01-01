part of 'main.dart';

Json _display = {};
bool _light = false;
bool get _arabic => false;
String _t(String text) => text;
bool get _arabicDigits =>
    _display['numberFormat'] == 'arabic' ||
    (_arabic && _display['numberFormat'] != 'latin');
String _digitsForDisplay(String text) => !_arabicDigits
    ? text
    : text.replaceAllMapped(
        RegExp('[0-9]'),
        (m) => '٠١٢٣٤٥٦٧٨٩'[int.parse(m[0]!)],
      );
String _plainDigits(String text) => text
    .replaceAllMapped(RegExp('[٠-٩]'), (m) => '${m[0]!.codeUnitAt(0) - 0x660}')
    .replaceAll('٫', '.');

bool _zonesLoaded = false;
DateTime _localTime(DateTime instant) {
  final String name = _display['timeZone'] ?? '';
  if (name.isEmpty) {
    return instant.toLocal();
  }
  if (!_zonesLoaded) {
    zones.initializeTimeZones();
    _zonesLoaded = true;
  }
  try {
    return tz.TZDateTime.from(instant, tz.getLocation(name));
  } catch (_) {
    return instant.toLocal();
  }
}

String _readableDay(DateTime date) {
  final pattern = switch (_display['dateFormat']) {
    'iso' => 'yyyy-MM-dd',
    'dmy' => 'dd/MM/yyyy',
    'mdy' => 'MM/dd/yyyy',
    _ => 'd MMM yyyy',
  };
  return _digitsForDisplay(
    DateFormat(pattern, _arabic ? 'ar' : 'en_US').format(date),
  );
}

bool get _notifyNow {
  if (_display['notifications'] == false) {
    return false;
  }
  final String a = _display['quietFrom'] ?? '', b = _display['quietTo'] ?? '';
  if (a.isEmpty || b.isEmpty || a == b) {
    return true;
  }
  final now = DateFormat('HH:mm', 'en_US').format(_localTime(DateTime.now()));
  final after = now.compareTo(a) >= 0, before = now.compareTo(b) < 0;
  return a.compareTo(b) < 0 ? !(after && before) : !(after || before);
}

const _appLabels = {
  'finance': 'Finance',
  'cinema': 'Cinema',
  'music': 'Music',
  'daily': 'Daily',
  'diary': 'Journal',
  'health': 'Health',
  'projects': 'Projects',
  'forecasts': 'Forecasts',
  'hobbies': 'Games',
  'markets': 'Markets',
  'atlas': 'Atlas',
  'toolbox': 'Toolbox',
  'research': 'Research',
  'learning': 'Academy',
  'careers': 'Work Lab',
  'shield': 'Shield',
  'mesh': 'Mesh',
  'settings': 'LifeOS settings',
};
const _defaults = <String, dynamic>{
  'locale': 'en',
  'timeZone': '',
  'region': '',
  'theme': 'dark',
  'motion': 'system',
  'density': 'standard',
  'fontScale': 100,
  'railMode': 'auto',
  'railWidth': 252,
  'desktopShortcut': 'standard',
  'haptics': 'off',
  'dateFormat': 'auto',
  'numberFormat': 'auto',
  'notifications': true,
  'offlineMB': 0,
  'favorites': <String>[],
  'appOrder': <String>[],
  'defaultApp': 'home',
};

List<String> _apps(Json prefs) {
  final list = (prefs['appOrder'] as List? ?? []).cast<String>();
  return {...list.map(_restoredApp), ..._appLabels.keys}
      .where(
        (id) =>
            _appLabels.containsKey(id) &&
            !const {
              'atlas',
              'research',
              'mesh',
              'markets',
              'forecasts',
              'settings',
            }.contains(id),
      )
      .toList();
}

String? _clockError(String time) =>
    RegExp(r'^(?:[01]\d|2[0-3]):[0-5]\d$').hasMatch(time) ? null : 'Use HH:mm';
String? _prefInteger(String text, int min, int max) {
  final n = int.tryParse(text);
  return n != null && n >= min && n <= max ? null : 'Use $min to $max';
}

extension _UserPreferences on _SettingsHubState {
  Future<void> updatePreferences(Json body) async {
    final current = scopeGuard();
    final saved = await api.request(
      'v1/preferences',
      method: 'PUT',
      body: body,
    );
    if (!current()) {
      return;
    }
    api.preferences.value = saved['locale'] != null ? saved : body;
    updateView(() {});
  }

  Future<void> preferences() async {
    final current = scopeGuard();
    if (!current()) {
      return;
    }
    await run(() async {
      Json remote;
      try {
        remote = await api.request('v1/preferences');
      } on ApiFailure catch (e) {
        if (e.code != 404) {
          rethrow;
        }
        remote = {};
      }
      if (!current()) {
        return;
      }
      final supported = remote['locale'] != null;
      final settings = <String, dynamic>{
        ..._defaults,
        ...api.preferences.value,
        ...remote,
        'locale': 'en',
      };
      settings['favorites'] = List<String>.from(settings['favorites'] ?? []);
      settings['appOrder'] = _apps(settings);
      settings['appAccents'] = Json.of(settings['appAccents'] ?? {});
      settings['appThemes'] = Json.of(settings['appThemes'] ?? {});
      settings['experience'] ??= 'balanced';
      settings['reader'] ??= 'auto';
      settings['readerFont'] ??= 'system';
      settings['accent'] ??= '';
      settings['haptics'] ??= 'off';
      String query = 'appearance', target = 'all';
      bool matches(String terms) => terms.startsWith('$query ');
      try {
        await edit(
          'Preferences',
          settings,
          (context, f, rebuild) {
            final order = f['appOrder'] as List<String>;
            final favorites = f['favorites'] as List<String>;
            final themes = f['appThemes'] as Json;
            final colors = f['appAccents'] as Json;
            final selected = target == 'all'
                ? f['accent']
                : colors[target] ?? '';
            void chooseColor(String hex) {
              if (target == 'all') {
                f['accent'] = hex;
              } else if (hex.isEmpty) {
                colors.remove(target);
              } else {
                colors[target] = hex;
              }
            }

            final scope = <String, dynamic>{'scope': target};
            final theme = <String, dynamic>{
              'theme': target == 'all' ? f['theme'] : themes[target] ?? 'auto',
            };
            void preview([String? _]) {
              _appearancePreview = {
                'theme': target == 'all'
                    ? f['theme']
                    : themes[target] ?? f['theme'],
                'motion': f['motion'],
                'density': f['density'],
                'haptics': f['haptics'],
                'sounds': f['sounds'],
                'accent': target == 'all'
                    ? f['accent']
                    : colors[target] ?? f['accent'],
                'fontScale': (int.tryParse('${f['fontScale']}') ?? 100).clamp(
                  85,
                  160,
                ),
              };
              api.preferences.value = Json.of(api.preferences.value);
              rebuild();
            }

            return [
              if (!supported)
                Text(
                  'Your server does not support synced preferences. Changes apply to this session.',
                  style: muted,
                ),
              DropdownButtonFormField<String>(
                initialValue: query,
                decoration: const InputDecoration(labelText: 'Category'),
                items: [
                  for (final item in const {
                    'appearance': 'Appearance',
                    'desktop': 'Desktop',
                    'region': 'Profile & region',
                    'offline': 'Offline storage',
                    'app': 'App switcher',
                  }.entries)
                    if (windowsClient || item.key != 'desktop')
                      DropdownMenuItem(
                        value: item.key,
                        child: Text(item.value),
                      ),
                ],
                onChanged: (value) {
                  if (value == null) {
                    return;
                  }
                  query = value;
                  rebuild();
                },
              ),
              gap(),
              if (matches(
                'appearance theme color accent font size density motion animation app light oled dark sounds haptics feedback sync',
              ))
                section('Appearance', [
                  pick(f, 'experience', 'Experience', const {
                    'minimal': 'Minimal',
                    'balanced': 'Balanced',
                    'immersive': 'Immersive',
                  }, (v) => preview()),
                  _toggle(f, 'staticIcons', 'Keep app icons still', rebuild),
                  ExpansionTile(
                    title: const Text('Reading defaults'),
                    children: [
                      pick(f, 'reader', 'Page', const {
                        'auto': 'App theme',
                        'dark': 'Dark',
                        'paper': 'Paper',
                        'sepia': 'Sepia',
                        'oled': 'OLED',
                      }, (v) => rebuild()),
                      pick(f, 'readerFont', 'Typeface', const {
                        'system': 'System',
                        'serif': 'Serif',
                        'sans': 'Sans serif',
                        'mono': 'Monospace',
                      }, (v) => rebuild()),
                      for (final (id, label, min, max, normal) in [
                        ('readingScale', 'Text %', 80, 200, 100),
                        ('readingWidth', 'Page width', 400, 1200, 740),
                        ('readingLeading', 'Line height %', 110, 240, 165),
                        ('readingGap', 'Paragraph gap', 2, 60, 14),
                      ])
                        _readSlider(f, id, label, min, max, normal, rebuild),
                      _toggle(f, 'readingRuler', 'Reading ruler', rebuild),
                    ],
                  ),
                  pick(
                    scope,
                    'scope',
                    'Theme for',
                    {
                      'all': 'LifeOS',
                      for (final id in order) id: _appLabels[id]!,
                    },
                    (v) {
                      target = v;
                      preview();
                    },
                  ),
                  pick(
                    theme,
                    'theme',
                    'Theme',
                    {if (target != 'all') 'auto': 'Use LifeOS', ..._prefThemes},
                    (v) {
                      if (target == 'all') {
                        f['theme'] = v;
                      } else if (v == 'auto') {
                        themes.remove(target);
                      } else {
                        themes[target] = v;
                      }
                      preview();
                    },
                  ),
                  Wrap(
                    spacing: 10,
                    runSpacing: 8,
                    children: [
                      for (final hex in [
                        '',
                        '#72e3c4',
                        '#7eb6ff',
                        '#d5a6ff',
                        '#ff8088',
                        '#ffca76',
                        '#d5df76',
                      ])
                        IconButton.filledTonal(
                          tooltip: hex.isEmpty ? 'Use theme accent' : hex,
                          onPressed: () {
                            chooseColor(hex);
                            f['accentPreset'] = hex;
                            preview();
                          },
                          style: IconButton.styleFrom(
                            backgroundColor: _choiceAccent(hex) ?? surface,
                          ),
                          icon: Icon(
                            hex.isEmpty
                                ? Icons.refresh
                                : selected == hex
                                ? Icons.check
                                : Icons.circle_outlined,
                            color: hex.isEmpty
                                ? fg
                                : _light
                                ? Colors.white
                                : Colors.black87,
                          ),
                        ),
                    ],
                  ),
                  gap(),
                  KeyedSubtree(
                    key: ValueKey("$target/${f['accentPreset'] ?? ''}"),
                    child: input(
                      {'accent': selected},
                      'accent',
                      'Custom accent',
                      hint: '#72e3c4',
                      optional: true,
                      check: (v) =>
                          _choiceAccent(v) == null ? 'Use #RRGGBB' : null,
                      changed: (v) {
                        chooseColor(v);
                        preview();
                      },
                    ),
                  ),
                  pick(f, 'density', 'Density', const {
                    'standard': 'Standard',
                    'comfortable': 'Comfortable',
                    'compact': 'Compact',
                    'spacious': 'Spacious',
                  }, preview),
                  pick(f, 'motion', 'Motion', const {
                    'system': 'Follow device',
                    'reduced': 'Reduced',
                    'subtle': 'Subtle',
                    'expressive': 'Expressive',
                  }, preview),
                  input(
                    f,
                    'fontScale',
                    'Text size (%)',
                    keyboard: TextInputType.number,
                    check: (v) => _prefInteger(v, 85, 160),
                    changed: preview,
                  ),
                  if (!windowsClient)
                    pick(
                      f,
                      'haptics',
                      'Touch feedback',
                      const {
                        'light': 'Light',
                        'medium': 'Medium',
                        'strong': 'Strong',
                        'off': 'Off',
                      },
                      (v) {
                        preview();
                        _interfaceFeedback(f);
                      },
                    ),
                  _toggle(f, 'sounds', 'Interface sounds', () => preview()),
                ]),
              if (windowsClient &&
                  matches('desktop keyboard shortcut sidebar width rail'))
                section('Desktop', [
                  _scopeHint(false),
                  pick(f, 'railMode', 'Sidebar', const {
                    'auto': 'Automatic',
                    'compact': 'Icons only',
                    'expanded': 'Expanded',
                  }, (_) => rebuild()),
                  Text('Sidebar width · ${f['railWidth']} px'),
                  Slider(
                    value: (f['railWidth'] as num).toDouble(),
                    min: 198,
                    max: 326,
                    divisions: 32,
                    onChanged: (v) {
                      f['railWidth'] = v.round();
                      rebuild();
                    },
                  ),
                  pick(f, 'desktopShortcut', 'Open search', const {
                    'standard': 'Ctrl + K',
                    'shift': 'Ctrl + Shift + K',
                    'off': 'Off',
                  }, (_) => rebuild()),
                ]),
              if (matches(
                'region time date format numbers zone bio about me profile',
              ))
                section('Profile & region', [
                  input(f, 'bio', 'About me', lines: 3, optional: true),
                  input(f, 'region', 'Region', optional: true, hint: 'EG'),
                  input(
                    f,
                    'timeZone',
                    'Time zone',
                    optional: true,
                    hint: 'Africa/Cairo',
                  ),
                  pick(f, 'dateFormat', 'Date format', const {
                    'auto': 'Automatic',
                    'iso': 'YYYY-MM-DD',
                    'dmy': 'DD/MM/YYYY',
                    'mdy': 'MM/DD/YYYY',
                  }, (_) => rebuild()),
                  pick(f, 'numberFormat', 'Numbers', const {
                    'auto': 'Automatic',
                    'latin': '123',
                    'arabic': '١٢٣',
                  }, (_) => rebuild()),
                ]),
              if (matches(
                'offline pending finance allowance downloads storage',
              ))
                section('Offline storage', [
                  _scopeHint(false),
                  input(
                    f,
                    'offlineMB',
                    'Offline allowance (MB)',
                    keyboard: TextInputType.number,
                    check: (v) => _prefInteger(v, 0, 4096),
                  ),
                  Text(
                    'Allow secure storage for private, pending Finance changes. Set to 0 to turn it off and remove pending entries. Sign in online again after the access window expires.',
                    style: muted,
                  ),
                ]),
              if (matches(
                'app switcher order favorites start launcher ${_appLabels.values.join(' ')}',
              ))
                section(_t('App switcher'), [
                  pick(f, 'defaultApp', 'Start in', {
                    'home': _t('Home'),
                    for (final id in order) id: _t(_appLabels[id]!),
                    if (f['defaultApp'] != 'home' &&
                        !_appLabels.containsKey(f['defaultApp']))
                      f['defaultApp']: f['defaultApp'],
                  }, (_) => rebuild()),
                  for (final (index, id) in order.indexed)
                    Row(
                      children: [
                        Expanded(child: Text(_t(_appLabels[id] ?? id))),
                        IconButton(
                          tooltip: _t('Move up'),
                          icon: const Icon(Icons.arrow_upward),
                          onPressed: index == 0
                              ? null
                              : () {
                                  order.insert(
                                    index - 1,
                                    order.removeAt(index),
                                  );
                                  rebuild();
                                },
                        ),
                        IconButton(
                          tooltip: _t('Move down'),
                          icon: const Icon(Icons.arrow_downward),
                          onPressed: index + 1 >= order.length
                              ? null
                              : () {
                                  order.insert(
                                    index + 1,
                                    order.removeAt(index),
                                  );
                                  rebuild();
                                },
                        ),
                        IconButton(
                          tooltip: _t('Favorite'),
                          icon: Icon(
                            favorites.contains(id)
                                ? Icons.star
                                : Icons.star_outline,
                          ),
                          onPressed: () {
                            if (!favorites.remove(id)) {
                              favorites.add(id);
                            }
                            rebuild();
                          },
                        ),
                      ],
                    ),
                ]),
            ];
          },
          (f) async {
            f.remove('accentPreset');
            if (f['accent'] != '' && _choiceAccent(f['accent']) == null) {
              throw const ApiFailure('Use a color like #72e3c4.');
            }
            for (final (key, min, max) in [
              ('fontScale', 85, 160),
              ('offlineMB', 0, 4096),
            ]) {
              final text = '${f[key]}';
              if (_prefInteger(text, min, max) != null) {
                throw ApiFailure('Check $key. Use $min to $max.');
              }
              f[key] = int.parse(text);
            }
            final String a = f['quietFrom'] ?? '', b = f['quietTo'] ?? '';
            if (a.isEmpty != b.isEmpty ||
                a.isNotEmpty &&
                    (_clockError(a) != null || _clockError(b) != null)) {
              throw const ApiFailure(
                'Set both quiet times in HH:mm or clear both.',
              );
            }
            if (a.isEmpty) {
              f.remove('quietFrom');
              f.remove('quietTo');
            }
            if (!current()) {
              return;
            }
            final disable =
                (settings['offlineMB'] ?? 0) > 0 && f['offlineMB'] == 0;
            if (disable) {
              final yes = await confirm(
                context,
                'Turn off offline storage?',
                _t(
                  'This removes saved drafts and pending Finance changes from this device. Continue?',
                ),
                proceed: 'Turn off',
              );
              if (!current()) {
                return;
              }
              if (!yes) {
                throw const ApiFailure(
                  'Offline settings kept. Sync pending entries before turning storage off.',
                );
              }
            }
            if (supported) {
              await updatePreferences(f);
            } else {
              api.preferences.value = f;
              updateView(() {});
            }
            if (!current()) {
              return;
            }
            if (disable) {
              await api.purgePending();
            }
          },
          reloadOnSave: false,
        );
      } finally {
        _appearancePreview = null;
        if (current()) {
          api.preferences.value = Json.of(api.preferences.value);
        }
      }
    });
  }
}

const _prefThemes = {
  'dark': 'Midnight',
  'light': 'Ivory',
  'system': 'Follow device',
  'obsidian': 'OLED black',
  'nordic': 'Nordic',
  'graphite': 'Graphite',
};
Json? _appearancePreview;
Json _activeAppearance(Json prefs, String route) {
  if (_appearancePreview != null && route == 'settings') {
    return {...prefs, ..._appearancePreview!};
  }
  final app = _spaceName(route);
  if (windowsClient && _environmentAppearance != null && route != 'settings') {
    return {...prefs, ..._environmentAppearance!};
  }
  final theme = prefs['appThemes']?[app];
  final accent = prefs['appAccents']?[app] ?? prefs['accent'];
  const identity = {
    "diary": "#ffbba0",
    "settings": "#a3c8ed",
    "finance": "#66d6af",
    "music": "#cf96ff",
    "cinema": "#ffb463",
    "learning": "#a8a1ff",
    "careers": "#74e2bf",
    "hobbies": "#94dc8e",
    "markets": "#55caff",
    "daily": "#68cfbf",
    "health": "#8adb91",
    "projects": "#ffb983",
    "shield": "#20d6c2",
    "toolbox": "#ffb964",
    "forecasts": "#93bcff",
  };
  return {
    ...prefs,
    'theme': ?theme,
    'accent': accent != null && accent != '' ? accent : identity[app] ?? '',
  };
}

bool _quietMotion = false;
Duration _prefMotion(int ms) => _quietMotion
    ? Duration.zero
    : Duration(
        milliseconds: switch (_display['motion']) {
          'subtle' => (ms * .62).round(),
          'expressive' => (ms * 1.35).round(),
          'reduced' => 0,
          _ => ms,
        },
      );
Color? _choiceAccent(dynamic value) {
  if (value is! String || value.length != 7 || !value.startsWith('#')) {
    return null;
  }
  final rgb = int.tryParse(value.substring(1), radix: 16);
  if (rgb == null) {
    return null;
  }
  final color = HSLColor.fromColor(Color(0xff000000 | rgb));
  // Keep button surfaces and foreground contrast readable in either theme.
  return color
      .withLightness(
        _light
            ? color.lightness.clamp(.15, .33)
            : color.lightness.clamp(.67, .86),
      )
      .toColor();
}

void _interfaceFeedback(Json p) {
  if (p['sounds'] == true) {
    unawaited(SystemSound.play(SystemSoundType.click).catchError((_) {}));
  }
  if (windowsClient) {
    return;
  }
  final pulse = switch (p['haptics']) {
    'light' => HapticFeedback.lightImpact(),
    'medium' => HapticFeedback.mediumImpact(),
    'strong' => HapticFeedback.heavyImpact(),
    _ => null,
  };
  if (pulse != null) {
    unawaited(pulse.catchError((_) {}));
  }
}

class _FeedbackSurface extends StatefulWidget {
  const _FeedbackSurface({required this.child});
  final Widget? child;
  @override
  State<_FeedbackSurface> createState() => _FeedbackSurfaceState();
}

class _FeedbackSurfaceState extends State<_FeedbackSurface>
    with WidgetsBindingObserver {
  int pressure = 0, lastPowerCheck = -90000, until = 0;
  final elapsed = Stopwatch()..start();
  final profile = const bool.fromEnvironment('LIFEOS_PROFILE_UI')
      ? FrameSample()
      : null;
  int lastReport = 0;
  late ui.FlutterView lifecycleView;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    lifecycleView = View.of(context);
  }

  void timeFeedback() {
    if (profile == null || !foreground) return;
    final startUs = elapsed.elapsedMicroseconds;
    // Observe the first framework frame after input without forcing one.
    scheduleMicrotask(() {
      final binding = WidgetsBinding.instance;
      if (!mounted || !foreground || !binding.hasScheduledFrame) return;
      binding.addPostFrameCallback((_) {
        if (!mounted || !foreground) return;
        profile?.feedback(elapsed.elapsedMicroseconds - startUs);
      });
    });
  }

  bool saving = false, foreground = true, pending = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addTimingsCallback(frames);
    unawaited(refreshPower());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeTimingsCallback(frames);
    WidgetsBinding.instance.removeObserver(this);
    _quietMotion = false;
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    foreground = state == AppLifecycleState.resumed;
    if (!foreground) {
      WindowsCourses.powered = false;
    }
    if (foreground) {
      lastPowerCheck = -90000;
      unawaited(refreshPower());
    }
  }

  Future<void> refreshPower() async {
    final now = elapsed.elapsedMilliseconds;
    if (!foreground || pending || now - lastPowerCheck < 60000) {
      return;
    }
    pending = true;
    lastPowerCheck = now;
    try {
      final result = windowsClient
          ? await const MethodChannel('lifeos/window')
                .invokeMethod<bool>('powerSaving')
          : await device.invokeMethod<bool>('voicePowerSaving');
      if (mounted) {
        saving = result ?? false;
      }
      WindowsCourses.powered = mounted && foreground && result == false;
    } catch (_) {
      /* The OS may not expose battery status. */
    } finally {
      pending = false;
    }
    if (mounted) {
      updateMotion();
    }
  }

  void updateMotion() {
    final quiet = saving || elapsed.elapsedMilliseconds < until;
    if (quiet != _quietMotion && mounted) {
      setState(() => _quietMotion = quiet);
    }
  }

  void frames(List<ui.FrameTiming> values) {
    if (!mounted || !foreground) {
      return;
    }
    final hz = lifecycleView.display.refreshRate;
    final slowThresholdUs = FrameSample.frameBudget(hz) * 1.20;
    for (final frame in values) {
      final buildUs = frame.buildDuration.inMicroseconds;
      final rasterUs = frame.rasterDuration.inMicroseconds;
      profile?.frame(hz: hz, buildUs: buildUs, rasterUs: rasterUs);
      final slow = math.max(buildUs, rasterUs) > slowThresholdUs;
      pressure = (pressure + (slow ? 2 : -1)).clamp(0, 16);
      if (pressure >= 12) {
        until = elapsed.elapsedMilliseconds + 30000;
      }
    }
    if (profile != null && elapsed.elapsedMilliseconds - lastReport >= 5000) {
      lastReport = elapsed.elapsedMilliseconds;
      debugPrint(profile!.summary);
    }
    updateMotion();
    if (elapsed.elapsedMilliseconds - lastPowerCheck >= 60000) {
      unawaited(refreshPower());
    }
  }

  Offset? at;
  @override
  Widget build(BuildContext context) => Listener(
    onPointerDown: (e) {
      at = e.position;
      if (profile != null) timeFeedback();
    },
    onPointerCancel: (_) => at = null,
    onPointerUp: (e) {
      final start = at;
      at = null;
      if (start != null &&
          (e.position - start).distance <= 5 &&
          FocusManager.instance.primaryFocus?.context
                  ?.findAncestorWidgetOfExactType<EditableText>() ==
              null) {
        _interfaceFeedback(_display);
      }
    },
    child: MediaQuery(
      data: MediaQuery.of(context).copyWith(
        disableAnimations:
            MediaQuery.disableAnimationsOf(context) || _quietMotion,
      ),
      child: widget.child ?? const SizedBox.shrink(),
    ),
  );
}

Widget _scopeHint(bool shared) => Padding(
  padding: const EdgeInsets.only(bottom: 12),
  child: Row(
    children: [
      Icon(
        shared ? Icons.cloud_outlined : Icons.devices_rounded,
        semanticLabel: shared ? 'Synced' : 'Local',
        color: dim,
        size: 17,
      ),
      const SizedBox(width: 7),
      Expanded(
        child: Text(
          shared ? 'Synced across devices' : 'Only on this device',
          style: muted,
        ),
      ),
    ],
  ),
);
