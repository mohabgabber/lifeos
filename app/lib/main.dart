import 'view_recovery.dart';
import 'download_recovery.dart' show resumeDeviceDownloads;
import 'window_host.dart';
import 'desktop_paste.dart';
import 'desktop_mouse.dart';
import 'pane_cards.dart';
import 'art_disk.dart';
import 'content_packs.dart';

import 'dart:async';

import 'package:windows_file_picker/windows_file_picker.dart'
    show WindowsPlatformFile;

import 'dart:typed_data' show ByteData, BytesBuilder, Endian, Uint8List;

import 'package:url_launcher/url_launcher.dart' as links;

import 'dart:io'
    show
        SocketException,
        FileSystemException,
        FileMode,
        NetworkInterface,
        InternetAddress,
        RawDatagramSocket,
        RawSocketEvent,
        InternetAddressType,
        Process,
        ProcessStartMode,
        Platform,
        File,
        Directory;

import 'package:pinenacl/x25519.dart' as nacl;
import 'package:pinenacl/ed25519.dart' as ed;

import 'mesh_channel.dart';
import 'media_room.dart';
import 'media_connect.dart';
import 'windows_cinema.dart';

import 'package:http/http.dart' as pc_http;

import 'package:video_player_media_kit/video_player_media_kit.dart';
import 'package:just_audio_media_kit/just_audio_media_kit.dart';

import 'dart:convert';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:crypto/crypto.dart' show sha256;

import 'app_material.dart';

import 'package:flutter/foundation.dart' show compute;

import 'package:flutter/gestures.dart'
    show PointerSignalEvent, PointerEvent, PointerDownEvent;
import 'package:flutter/rendering.dart'
    show RenderSliverToBoxAdapter, SliverGeometry;
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:video_player/video_player.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:timezone/data/latest.dart' as zones;
import 'package:timezone/timezone.dart' as tz;
import 'package:intl/intl.dart';

import 'home_weather.dart';
import 'windows_courses.dart' show WindowsCourses;
import 'deleted_items.dart';

import 'api.dart';
import 'meal_image.dart' show prepareMealPhoto, cropGymLabel;
import 'companion_feed.dart';
import 'workspace_drop.dart';
import 'windows_setup.dart';

import 'package:path_provider/path_provider.dart' as paths;

import 'section_list.dart';
import 'private_module.dart';

import 'package:flutter_svg/flutter_svg.dart';

import 'app_icons.dart';
import 'release_dialog.dart';
import 'finance_statement.dart' show stageStatement, SheetChoice;
import 'menu_insets.dart';
import 'hobbies.dart';
import 'narration.dart' show Listen, NarrationSettings;
import 'toolbox.dart';
import 'learning.dart';
import 'careers.dart';
import 'diary_audio.dart';
import 'youtube.dart';
import 'music.dart'
    show
        appFileParts,
        MusicScreen,
        initializeAudio,
        privateSheet,
        MindPlayer,
        FocusMusicVolume,
        chooseFocusMusic,
        startFocusMusic;

import 'package:file_picker/file_picker.dart'
    show FilePicker, FileType, PlatformFile;

part 'home_cards.dart';
part 'home_brief.dart';
part 'controls.dart';
part 'control_center.dart';
part 'app_downloads.dart';
part 'packages.dart';
part 'desktop.dart';
part 'life_progress.dart';
part 'personal_experiments.dart';
part 'trial_queue.dart';
part 'companions.dart';
part 'environment_presets.dart';
part 'experience.dart';
part 'quick_capture.dart';
part 'work_pair.dart';
part 'desktop_tabs.dart';
part 'desktop_services.dart';
part 'pc_usage.dart';
part 'mesh.dart';
part 'whats_new.dart';
part 'money.dart';
part 'budgets.dart';
part 'certificates.dart';
part 'positions.dart';
part 'metals.dart';
part 'price_overrides.dart';
part 'reports.dart';
part 'security_identity.dart';
part 'schedules.dart';
part 'alerts.dart';
part 'backfills.dart';
part 'security.dart';
part 'passkeys.dart';
part 'access.dart';
part 'preferences.dart';
part 'outbox.dart';
part 'offline_receipts.dart';
part 'profile.dart';
part 'receipts.dart';
part 'records.dart';
part 'dashboard.dart';
part 'finance_guide.dart';
part 'household.dart';
part 'markets.dart';
part 'markets_studio.dart';
part 'market_studio.dart';
part 'market_bridge.dart';
part 'projects.dart';
part 'forecasts.dart';
part 'wellbeing.dart';
part 'quant_lab.dart';
part 'market_chart.dart';
part 'journal.dart';
part 'switcher.dart';
part 'spotlight.dart';
part 'cash_path.dart';
part 'launcher.dart';
part 'phone_header.dart';
part 'session_strip.dart';
part 'shield.dart';
part 'transfer_panel.dart';
part 'phone_setup.dart';
part 'privacy_center.dart';
part 'server_status.dart';
part 'diary.dart';
part 'diary_references.dart';
part 'daily.dart';
part 'daily_time.dart';
part 'daily_limits.dart';
part 'daily_plan.dart';
part 'daily_surfaces.dart';
part 'guided_break.dart';
part 'browser_install.dart';
part 'daily_settings.dart';
part 'daily_widget.dart';
part 'daily_guides.dart';
part 'daily_tools.dart';
part 'daily_routines.dart';
part 'daily_quiet.dart';
part 'daily_views.dart';
part 'daily_places.dart';
part 'daily_app_time.dart';
part 'mind.dart';
part 'mind_focus.dart';
part 'focus_pause.dart';
part 'mind_records.dart';
part 'journal_voice.dart';
part 'mind_review.dart';
part 'recipe_costs.dart';
part 'mind_mix.dart';
part 'health.dart';
part 'gym_studio.dart';
part 'gym_views.dart';
part 'gym_inputs.dart';
part 'health_edit.dart';
part 'health_meal.dart';
part 'health_kitchen.dart';
part 'health_barcode.dart';
part 'cinema.dart';
part 'cinema_library.dart';
part 'cinema_organize.dart';
part 'cinema_files.dart';
part 'cinema_player.dart';
part 'cinema_connect.dart';
part 'cinema_transfers.dart';

@pragma('vm:entry-point')
Future<void> recoverDeviceDownloads() => resumeDeviceDownloads();

Future<void> main([List<String> startupArgs = const []]) async {
  _rememberJumpTask(startupArgs);
  WidgetsFlutterBinding.ensureInitialized();
  if (windowsClient &&
      startupArgs.length == 1 &&
      startupArgs.first == '--verify-update') {
    VideoPlayerMediaKit.ensureInitialized(windows: true);
    JustAudioMediaKit.ensureInitialized();
    runApp(
      const MaterialApp(
        home: Scaffold(body: Center(child: Text('LifeOS'))),
      ),
    );
    return;
  }
  final bootWatch = Stopwatch()..start();
  if (windowsClient) await LedgerApi.prepareStorage();
  unawaited(removeRetiredGamePack());
  unawaited(clearRetiredAcademyArticles());
  if (windowsClient) {
    unawaited(_browserInstall());
  }
  ErrorWidget.builder = lifeViewFailure;
  try {
    if (windowsClient) {
      VideoPlayerMediaKit.ensureInitialized(windows: true);
      JustAudioMediaKit.ensureInitialized();
    } else {
      await initializeAudio();
    }
  } on PlatformException {
    debugPrint('Background audio unavailable.');
  }
  final client = LedgerApi();
  final previousError = FlutterError.onError;
  final dispatcher = WidgetsBinding.instance.platformDispatcher;
  final previousAsync = dispatcher.onError;
  dispatcher.onError = (error, trace) {
    client.observe('shell', 'failure', 0, outcome: 'failed');
    return previousAsync?.call(error, trace) ?? false;
  };
  FlutterError.onError = (details) {
    client.observe('shell', 'failure', 0, outcome: 'failed');
    previousError?.call(details);
  };
  WidgetsBinding.instance.addPostFrameCallback((_) {
    client.firstFrameMs = bootWatch.elapsedMilliseconds;
  });
  var frameNumber = 0;
  WidgetsBinding.instance.addTimingsCallback((frames) {
    for (final frame in frames) {
      if (frame.totalSpan.inMilliseconds >= 500) {
        client.observe(
          'shell',
          'freeze',
          frame.totalSpan.inMilliseconds,
          outcome: 'slow',
        );
      }
      if ((++frameNumber % 30) == 0) {
        client.observe(
          'shell',
          'frame',
          frame.totalSpan.inMilliseconds,
          outcome:
              frame.totalSpan.inMicroseconds >
                  (1000000 /
                      math.max(
                        60.0,
                        dispatcher.displays.firstOrNull?.refreshRate ?? 60.0,
                      ))
              ? 'slow'
              : 'ok',
        );
      }
    }
  });
  runApp(LifeOSApp(api: client));
}

class LifeOSApp extends StatefulWidget {
  const LifeOSApp({super.key, this.api});
  final LedgerApi? api;
  @override
  State<LifeOSApp> createState() => _LedgerRoot();
}

class _LedgerRoot extends State<LifeOSApp> {
  late final api = widget.api ?? LedgerApi();
  final routes = _ProtectedRoutes();
  @override
  Widget build(BuildContext context) => ValueListenableBuilder<Json>(
    valueListenable: api.preferences,
    builder: (context, raw, _) {
      final prefs = _phoneAppearance(
        api,
        _activeAppearance(raw, api.appearanceRoute),
      );
      _display = prefs;
      final brightness = MediaQuery.platformBrightnessOf(context);
      _light =
          prefs['theme'] == 'light' ||
          (prefs['theme'] == 'system' && brightness == Brightness.light);
      final scheme = ColorScheme.fromSeed(
        seedColor: mint,
        brightness: _light ? Brightness.light : Brightness.dark,
        primary: mint,
        onPrimary: _light ? Colors.white : const Color(0xff08271e),
        surface: surface,
        surfaceContainerLow: windowsClient
            ? (_light ? Colors.white : const Color(0xff10151e))
            : null,
        surfaceContainerHigh: windowsClient ? surface : null,
        onSurface: fg,
        error: coral,
        secondary: blue,
      );
      return MaterialApp(
        locale: const Locale('en'),
        supportedLocales: const [Locale('en')],
        localizationsDelegates: GlobalMaterialLocalizations.delegates,
        navigatorObservers: [routes],
        builder: (_, child) => ValueListenableBuilder<bool>(
          valueListenable: api.obscured,
          child: child,
          builder: (context, hidden, child) => MediaQuery(
            data: withMenuClearance(MediaQuery.of(context)).copyWith(
              disableAnimations:
                  MediaQuery.disableAnimationsOf(context) ||
                  prefs['motion'] == 'reduced',
              textScaler: TextScaler.linear(
                MediaQuery.textScalerOf(context).scale(1) *
                    ((prefs['fontScale'] as int? ?? 100) / 100),
              ),
            ),
            child: Stack(
              fit: StackFit.expand,
              children: [
                ExcludeSemantics(
                  excluding: hidden,
                  child: IgnorePointer(
                    ignoring: hidden,
                    child: TickerMode(
                      enabled: !hidden,
                      child: _FeedbackSurface(
                        child: windowsClient && child != null
                            ? DesktopPasteBindings(
                                obscured: hidden,
                                child: child,
                              )
                            : child,
                      ),
                    ),
                  ),
                ),
                if (hidden)
                  ColoredBox(
                    color: bg,
                    child: Center(
                      child: Icon(Icons.lock_outline, color: mint, size: 40),
                    ),
                  ),
              ],
            ),
          ),
        ),
        title: api.token.isEmpty ? 'Sign in' : 'LifeOS',
        debugShowCheckedModeBanner: false,
        themeAnimationDuration:
            MediaQuery.disableAnimationsOf(context) ||
                prefs['motion'] == 'reduced'
            ? Duration.zero
            : _prefMotion(160),
        themeAnimationCurve: Curves.easeOutCubic,
        theme: ThemeData(
          brightness: _light ? Brightness.light : Brightness.dark,
          scaffoldBackgroundColor: bg,
          colorScheme: scheme,
          extensions: [LifeSurfaces.from(scheme, desktop: windowsClient)],
          fontFamily: windowsClient ? 'Segoe UI' : 'Roboto',
          materialTapTargetSize: windowsClient
              ? MaterialTapTargetSize.shrinkWrap
              : MaterialTapTargetSize.padded,
          focusColor: mint.withValues(alpha: .21),
          hoverColor: mint.withValues(alpha: .085),
          textSelectionTheme: TextSelectionThemeData(
            selectionColor: mint.withValues(alpha: .3),
            selectionHandleColor: mint,
            cursorColor: mint,
          ),
          chipTheme: ChipThemeData(
            elevation: 0,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(12),
            ),
            side: WidgetStateBorderSide.resolveWith((states) {
              if (states.contains(WidgetState.focused)) {
                return BorderSide(color: mint, width: 2);
              }
              if (states.contains(WidgetState.selected) ||
                  states.contains(WidgetState.hovered)) {
                return BorderSide(color: mint.withValues(alpha: .48));
              }
              return BorderSide(color: edge);
            }),
            selectedColor: Color.alphaBlend(
              mint.withValues(alpha: _light ? .12 : .18),
              surface,
            ),
            checkmarkColor: mint,
          ),
          progressIndicatorTheme: ProgressIndicatorThemeData(
            color: mint,
            linearTrackColor: mint.withValues(alpha: .12),
            borderRadius: BorderRadius.circular(8),
          ),
          iconButtonTheme: IconButtonThemeData(
            style: IconButton.styleFrom(
              minimumSize: Size.square(windowsClient ? 36 : 48),
              visualDensity: VisualDensity.standard,
              tapTargetSize: windowsClient
                  ? MaterialTapTargetSize.shrinkWrap
                  : MaterialTapTargetSize.padded,
            ),
          ),
          visualDensity: switch (prefs['density']) {
            'compact' when windowsClient => VisualDensity.compact,
            'spacious' => const VisualDensity(horizontal: 2, vertical: 3),
            'comfortable' => const VisualDensity(horizontal: 1, vertical: 1),
            _ => VisualDensity.standard,
          },
          tooltipTheme: TooltipThemeData(
            waitDuration: const Duration(milliseconds: 480),
            showDuration: const Duration(seconds: 2),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            decoration: BoxDecoration(
              color: fg,
              borderRadius: BorderRadius.circular(10),
            ),
            textStyle: TextStyle(
              fontSize: 13,
              fontWeight: FontWeight.w500,
              color: bg,
            ),
          ),
          dialogTheme: DialogThemeData(
            backgroundColor: surface,
            surfaceTintColor: Colors.transparent,
            elevation: 16,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(26),
              side: BorderSide(color: edge),
            ),
          ),
          bottomSheetTheme: BottomSheetThemeData(
            backgroundColor: surface,
            showDragHandle: true,
            shape: const RoundedRectangleBorder(
              borderRadius: BorderRadius.vertical(top: Radius.circular(26)),
            ),
          ),
          listTileTheme: ListTileThemeData(
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(14),
            ),
            selectedColor: mint,
            selectedTileColor: mint.withValues(alpha: .10),
            horizontalTitleGap: 12,
            minLeadingWidth: 24,
            minVerticalPadding: windowsClient ? 8 : 10,
          ),
          popupMenuTheme: PopupMenuThemeData(
            color: surface,
            surfaceTintColor: Colors.transparent,
            elevation: 8,
            menuPadding: const EdgeInsets.symmetric(vertical: 6),
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(17),
              side: BorderSide(color: edge),
            ),
          ),
          menuTheme: MenuThemeData(
            style: MenuStyle(
              backgroundColor: WidgetStatePropertyAll(surface),
              shape: WidgetStatePropertyAll(
                RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
              ),
            ),
          ),
          scrollbarTheme: windowsClient
              ? ScrollbarThemeData(
                  interactive: true,
                  thickness: WidgetStateProperty.resolveWith(
                    (states) => states.contains(WidgetState.hovered) ? 10 : 6,
                  ),
                  radius: const Radius.circular(6),
                )
              : null,
          cardTheme: windowsClient
              ? CardThemeData(
                  color: surface,
                  elevation: 0,
                  margin: const EdgeInsets.only(bottom: 16),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(16),
                    side: BorderSide(color: edge),
                  ),
                )
              : CardThemeData(
                  color: surface,
                  elevation: 0,
                  margin: const EdgeInsets.only(bottom: 12),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(19),
                    side: BorderSide(color: edge.withValues(alpha: .78)),
                  ),
                ),
          appBarTheme: AppBarTheme(
            toolbarHeight: windowsClient ? 56 : null,
            scrolledUnderElevation: windowsClient ? 0 : null,
            backgroundColor: bg,
            foregroundColor: fg,
            surfaceTintColor: bg,
            titleTextStyle: TextStyle(
              fontFamily: windowsClient ? 'Segoe UI' : null,
              fontSize: 17,
              fontWeight: FontWeight.w600,
              color: fg,
            ),
          ),
          inputDecorationTheme: InputDecorationTheme(
            filled: true,
            fillColor: _light
                ? const Color(0xfff4f7fa)
                : const Color(0xff101620),
            labelStyle: muted,
            alignLabelWithHint: true,
            hoverColor: mint.withValues(alpha: .04),
            focusedBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(12),
              borderSide: BorderSide(color: mint, width: 2),
            ),
            border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
            enabledBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(12),
              borderSide: BorderSide(color: edge),
            ),
          ),
          filledButtonTheme: FilledButtonThemeData(
            style: FilledButton.styleFrom(
              minimumSize: const Size(48, 48),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(12),
              ),
            ),
          ),
          snackBarTheme: const SnackBarThemeData(
            behavior: SnackBarBehavior.floating,
          ),
          dividerColor: edge,
          useMaterial3: true,
        ),
        home: LifePageStorage(
          child: Session(api: api, dropRoutes: routes.clear),
        ),
      );
    },
  );
}

String reason(Object e) {
  if (e is ApiFailure) {
    return e.reason;
  }
  if (e is PlatformException) {
    return e.message ?? 'Device unavailable.';
  }
  if (e is FormatException) {
    return 'The server returned an invalid response.';
  }
  if (e is TimeoutException) {
    return 'The response timed out. Refresh to check whether the change was saved.';
  }
  if (e is SocketException) {
    return 'The connection dropped. Reconnect and refresh before retrying.';
  }
  if (e is FileSystemException) {
    return switch (e.osError?.errorCode) {
      28 || 112 => 'Storage is full. Free space on this device and try again.',
      5 || 13 => 'LifeOS cannot access this file. Choose a readable file or another destination.',
      2 || 3 => 'The file moved or was deleted. Choose it again.',
      _ => 'The device could not read or write the file. Check access and available space.',
    };
  }
  if (e is MissingPluginException) {
    return 'This feature is unavailable on this device. Check for an app update.';
  }
  return 'LifeOS could not confirm this change. Refresh this view before trying again.';
}

class Session extends StatefulWidget {
  const Session({super.key, required this.api, this.dropRoutes});
  final LedgerApi api;
  final VoidCallback? dropRoutes;
  @override
  State<Session> createState() => _SessionState();
}

class _SessionState extends State<Session> with WidgetsBindingObserver {
  LedgerApi get api => widget.api;
  String route = 'loading', error = '';
  Json info = {}, state = {}, form = {};
  bool busy = false;
  bool askCode = false;
  late final access = _AccessGate(this);
  late final pair = _PairControl(this);
  final tabs = DesktopTabs();
  @override
  void didHaveMemoryPressure() {
    WindowsCourses.memoryPressure();
    api.transfers.lowMemory();
    api.discovery.clear();
    api.observe('shell', 'memory', 0);
    PaintingBinding.instance.imageCache.clear();
  }

  bool selectingTab = false;
  final formKey = GlobalKey<FormState>();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    access.bind();
    api.prepareMusic = () async {
      if (!mounted ||
          !const ['daily', 'health', 'projects'].contains(route) ||
          api.token.isEmpty ||
          musicStarted) {
        return;
      }
      setState(() => musicStarted = true);
      await WidgetsBinding.instance.endOfFrame;
    };
    api.launchApp = launch;
    if (windowsClient) {
      api.beforeUpdate = saveUpdateTabs;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          unawaited(_DesktopUpdates.acknowledgeStart());
        }
      });
    }
    api.openLibrary = () => unawaited(openLibrary());
    api.openCinema = () => launch('cinema');
    if (windowsClient) {
      _trayChannel.setMethodCallHandler(
        (call) => _trayAction(this, call.method),
      );
    }
    api.openMusic = () => launch('music');
    api.openHealth = () => enterMusic(health: true);
    api.openHobbies = () => launch('hobbies');
    api.openAtlas = () => launch('atlas');
    api.openToolbox = () => launch('toolbox');
    ToolboxInbox.bind(() {
      if (mounted &&
          api.token.isNotEmpty &&
          route != 'toolbox' &&
          !const {
            'loading',
            'login',
            'device',
            'unlock',
            'recheck',
            'disabled',
            'connect',
            'setup',
          }.contains(route) &&
          access.allowDevice() &&
          ModalRoute.of(context)?.isCurrent == true) {
        launch('toolbox');
      }
    });
    api.openLearning = () => launch('learning');
    api.openDailyFocus = () => launch('daily/focus');
    _companion.bind(this);
    unawaited(
      attempt(() async {
        await api.restore();
        if (api.token.isNotEmpty) {
          _pendingResume = LedgerApi.storage
              .read(key: _resumeKey)
              .catchError((_) => null);
        }
        if (api.origin.isEmpty) {
          change('connect');
          return;
        }
        if (api.token.isNotEmpty && await api.noConnection()) {
          await offlineHome();
          return;
        }
        await connect(api.origin);
      }),
    );
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    access.dispose();
    api.discovery.clear();
    api.prepareMusic = null;
    api.launchApp = null;
    api.openLibrary = null;
    api.openCinema = null;
    api.openMusic = null;
    _companion.unbind(this);
    api.openHealth = null;
    if (windowsClient) {
      const MethodChannel('lifeos/tray').setMethodCallHandler(null);
    }
    api.openHobbies = null;
    api.openAtlas = null;
    api.openToolbox = null;
    api.beforeUpdate = null;
    ToolboxInbox.unbind();
    api.openLearning = null;
    api.openDailyFocus = null;
    api.client.close();
    super.dispose();
  }

  void change(String next) {
    if (!mounted) {
      return;
    }
    if (const {
      'login',
      'loading',
      'device',
      'disabled',
      'unlock',
      'recheck',
      'connect',
      'setup',
      'passkeyCode',
    }.contains(next)) {
      api.discovery.suspend(true);
    } else {
      api.discovery.suspend(false);
      api.discovery.visit(next);
    }
    if (next == 'launcher') {
      WidgetsBinding.instance.addPostFrameCallback((_) => ToolboxInbox.check());
    }
    if (const {
      'login',
      'loading',
      'setup',
      'device',
      'disabled',
      'connect',
    }.contains(next)) {
      pair.reset();
      _labTargets.clear();
      tabs.reset();
    }
    if (windowsClient && api.token.isNotEmpty) {
      final app = _spaceName(next);
      if (_appLabels.containsKey(app) || app == 'launcher') {
        tabs.follow(app);
      }
    }
    final previousAppearance = _activeAppearance(
      api.preferences.value,
      api.appearanceRoute,
    );
    api.appearanceRoute = next;
    final look = _activeAppearance(api.preferences.value, next);
    if (previousAppearance['theme'] != look['theme'] ||
        previousAppearance['accent'] != look['accent']) {
      api.preferences.value = Json.of(api.preferences.value);
    }
    setState(() {
      route = next;
      if (next == 'hobbies') {
        hobbiesStarted = true;
      }
      if (['login', 'setup', 'connect', 'disabled'].contains(next)) {
        hobbiesStarted = false;
      }
      if (next == 'music') {
        musicStarted = true;
      }
      if (['login', 'setup', 'connect'].contains(next)) {
        musicStarted = false;
      }
      error = '';
      form = {};
      askCode = false;
      if (next == 'connect') {
        form['url'] = api.origin;
      }
      if (next == 'setup') {
        form['currency'] = currencies.contains('EGP')
            ? 'EGP'
            : currencies.firstOrNull;
      }
    });
    _companion.routeChanged(this);
    if (windowsClient) {
      _dispatchJumpTask(this);
    }
    if (next != 'launcher' || _pendingResume == null) {
      rememberLanding(next);
    }
  }

  List<String> get currencies =>
      (info['currencies'] as List? ?? []).cast<String>();
  Future<void> attempt(Future<void> Function() fn) async {
    if (busy) {
      return;
    }
    setState(() {
      busy = true;
      error = '';
    });
    try {
      await fn();
    } catch (e) {
      if (!mounted) {
        return;
      }
      if (api.locked(e)) {
        return;
      }
      if (e is ApiFailure &&
          e.network &&
          api.token.isNotEmpty &&
          ['loading', 'recheck'].contains(route)) {
        await offlineHome();
        return;
      }
      if (e is ApiFailure && e.code == 428 && route == 'login') {
        askCode = true;
      }
      if (route == 'loading') {
        change(api.origin.isEmpty ? 'connect' : 'login');
      }
      if (route == 'setup' && e is ApiFailure && e.code == 409) {
        info['fresh'] = false;
        change('login');
      }
      if (route == 'login' || route == 'passkeyCode') {
        setState(
          () => error = switch (e) {
            ApiFailure(code: 429) => 'Too many attempts. Try again later.',
            ApiFailure(code: 401) => 'Email or password is incorrect.',
            ApiFailure(code: 428) =>
              'Enter your authenticator or recovery code.',
            _ => 'Could not sign in. Try again.',
          },
        );
      } else {
        setState(() => error = reason(e));
      }
    } finally {
      if (mounted) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> offlineHome() async {
    if (!mounted || api.token.isEmpty) {
      return;
    }
    api.offlineStart = true;
    if (!access.allowDevice()) {
      return;
    }
    initialApp = false;
    if (api.preferences.value.isEmpty) {
      api.preferences.value = Json.of(_defaults);
    }
    change('launcher');
    await resumeLanding(offline: true);
  }

  Future<void> connect(String server) async {
    final origin = parseServer(server);
    if (origin != api.origin) {
      if (api.token.isNotEmpty) {
        throw const ApiFailure('Sign out before switching servers.');
      }
      if (api.origin.isNotEmpty) {
        final allow = await showDialog<bool>(
          context: context,
          builder: (c) => AlertDialog(
            title: const Text('Switch servers?'),
            content: Text(
              'Connect to $origin instead of ${api.origin}? Unsynced changes may be lost. Return and sync before switching.',
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(c),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(c, true),
                child: const Text('Switch'),
              ),
            ],
          ),
        );
        if (!mounted || allow != true) return;
      }
      await api.forget();
      api.origin = origin;
    }
    info = await api.request('status', authenticated: false);
    if (info['apiVersion'] != null && info['apiVersion'] != 1) {
      throw const ApiFailure(
        'Incompatible server. This client requires LifeOS API v1.',
      );
    }
    if (info['fresh'] is! bool || currencies.isEmpty) {
      throw const ApiFailure('Unable to connect.');
    }
    await api.persist(api.token);
    if (api.token.isNotEmpty) {
      try {
        await open();
        return;
      } on ApiFailure catch (e) {
        if (e.code != 401) {
          rethrow;
        }
        _pendingResume = null;
        await api.purgePending();
        unawaited(_dailyNative.invokeMethod<void>('reset').catchError((_) {}));
        _dailyIntent.value = '';
        await api.persist('');
      }
    }
    change(info['fresh'] == true ? 'setup' : 'login');
  }

  // A route hint only, bound to this established session. Never persist a
  // title, record ID, private content, a PIN or an authorization decision.
  String get _resumeKey =>
      'route.${sha256.convert(utf8.encode('${api.origin}/${api.token}'))}';
  Future<String?>? _pendingResume;
  Future<void> _landingWrites = Future<void>.value();
  static const _restorable = {
    'music',
    'cinema',
    'learning',
    'projects',
    'health',
    'daily',
    'toolbox',
    'hobbies',
    'careers',
    'diary',
    'shield',
    'finance',
  };
  void rememberLanding(String next) {
    if (api.token.isEmpty) {
      return;
    }
    final selected = next == 'home' ? 'finance' : next;
    if (!_restorable.contains(selected) && selected != 'launcher') {
      return;
    }
    if (api.firstFrameMs case final elapsed?) {
      api.firstFrameMs = null;
      api.observe('shell', 'cold', elapsed);
    }
    final key = _resumeKey;
    _landingWrites = _landingWrites.then((_) async {
      if (api.token.isEmpty || _resumeKey != key) {
        return;
      }
      try {
        await LedgerApi.storage.write(key: key, value: selected);
      } catch (_) {
        /* a shortcut is optional */
      }
    });
  }

  Future<void> resumeLanding({bool offline = false}) async {
    final read = _pendingResume;
    _pendingResume = null;
    if (read == null || api.token.isEmpty) {
      return;
    }
    final token = api.token;
    var next = await read;
    if (next != null) next = _restoredApp(next);
    if (windowsClient &&
        !offline &&
        mounted &&
        api.token == token &&
        route == 'launcher' &&
        access.allowDevice() &&
        api.libraryJump == null) {
      next = await recoverUpdateTabs(token) ?? next;
    }
    if (!mounted ||
        next == null ||
        !_restorable.contains(next) ||
        api.token != token ||
        route != 'launcher' ||
        !access.allowDevice() ||
        api.libraryJump != null ||
        ModalRoute.of(context)?.isCurrent != true) {
      return;
    }
    final id = next;
    if (_focusLimits(api).blocks(id, _wallClock())) {
      return;
    }
    if (offline) {
      if (!const {
            'learning',
            'hobbies',
            'toolbox',
            'projects',
            'music',
            'cinema',
          }.contains(next) ||
          await api.readShelf(next) == null) {
        return;
      }
      if (!mounted ||
          api.token != token ||
          route != 'launcher' ||
          !access.allowDevice()) {
        return;
      }
    }
    if (windowsClient && !offline) {
      await pair.restoreWorkspace(id);
    }
    if (!mounted || api.token != token) {
      return;
    }
    if (id == 'finance') {
      // The initial connection runs inside attempt(). Defer the nested
      // Finance authorization check until that operation has completed.
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && !busy && api.token == token && route == 'launcher') {
          launch('finance');
        }
      });
      return;
    }
    launch(next);
  }

  bool initialApp = true, musicStarted = false, hobbiesStarted = false;
  Future<void> openLibrary() async {
    if (!mounted || api.token.isEmpty || !access.allowDevice()) {
      return;
    }
    final origin = route;
    final revision = api.accessRevision;
    final choice = await showAppSheet<String>(
      context: context,
      builder: (_) => _Switcher(api: api, current: origin),
    );
    if (choice == null ||
        !mounted ||
        api.accessRevision != revision ||
        route != origin ||
        api.token.isEmpty) {
      return;
    }
    final item = _appLabels.entries.where((e) => e.value == choice).firstOrNull;
    if (choice == '__mini') {
      await _companion.showPicker(context);
      return;
    }
    final id = choice == '__home'
        ? 'launcher'
        : choice == 'Overview'
        ? 'finance'
        : choice == 'Settings'
        ? 'settings'
        : item?.key ?? 'page/$choice';
    if (api.libraryJump == null &&
        (id == route || (id == 'finance' && route == 'home'))) {
      return;
    }
    launch(id);
  }

  void enterMusic({bool health = false}) {
    if (!mounted || api.token.isEmpty || !access.allowDevice()) {
      return;
    }
    initialApp = false;
    access.pinTimer?.cancel();
    access.discard(switching: true);
    change(health ? 'health' : 'music');
  }

  void enterCinema() {
    if (!mounted || api.token.isEmpty || !access.allowDevice()) {
      return;
    }
    initialApp = false;
    access.pinTimer?.cancel();
    access.discard(switching: true);
    change('cinema');
  }

  String? initialPage;
  Future<void> refreshHome() async {
    final revision = api.accessRevision;
    if (route != 'launcher' || !mounted || !access.allowDevice()) {
      return;
    }
    try {
      final p = await api.request('v1/preferences');
      if (!mounted || revision != api.accessRevision || route != 'launcher') {
        return;
      }
      final next = p['locale'] == null ? Json.of(_defaults) : p;
      if (!windowsClient ||
          jsonEncode(next) != jsonEncode(api.preferences.value)) {
        api.preferences.value = next;
      }
      if (error.isNotEmpty) {
        redraw(() => error = '');
      }
    } catch (e) {
      if (!mounted || revision != api.accessRevision) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await logout();
        return;
      }
      redraw(() => error = reason(e));
    }
  }

  Future<void> returnHome({bool havePreferences = false}) async {
    if (!mounted || api.token.isEmpty || !access.allowDevice()) {
      return;
    }
    initialApp = false;
    initialPage = null;
    access.pinTimer?.cancel();
    access.pinRequired = false;
    access.pinEnabled = false;
    access.discard(switching: true);
    change('launcher');
    final rev = api.accessRevision;
    try {
      await api.post('v1/security/lock', {});
    } on ApiFailure catch (e) {
      if (e.code == 401 && mounted && rev == api.accessRevision) {
        await logout();
        return;
      }
    }
    if (mounted && rev == api.accessRevision) {
      if (!havePreferences) {
        await refreshHome();
      }
      unawaited(dailyLink());
    }
  }

  Future<void> homeLogout() async {
    if (!await confirm(
          context,
          'Sign out?',
          _t(
            'Signing out removes saved drafts and pending Finance changes from this device.',
          ),
          proceed: 'Sign out',
        ) ||
        !mounted) {
      return;
    }
    try {
      await api.post('logout', {});
    } finally {
      await logout();
    }
  }

  bool _askingFocus = false;
  Future<void> _askFocus(String id, String app) async {
    if (_askingFocus) {
      return;
    }
    final guard = _focusLimits(api);
    final session = guard.session, epoch = api.accessRevision;
    final before = route;
    _askingFocus = true;
    try {
      final go = await showDialog<bool>(
        context: context,
        builder: (_) => _FocusPauseDialog(guard, app),
      );
      if (go != true ||
          !mounted ||
          api.accessRevision != epoch ||
          route != before ||
          guard.session != session ||
          !access.allowDevice()) {
        return;
      }
      guard.allow(app, _wallClock());
      launch(id);
    } finally {
      _askingFocus = false;
    }
  }

  final _labTargets = <String, ValueNotifier<String?>>{};
  ValueNotifier<String?> _labIntent([String? slot]) {
    final key =
        slot ??
        (windowsClient && tabs.selected.app == 'careers'
            ? tabs.slot(tabs.selected)
            : 'careers');
    return _labTargets.putIfAbsent(key, () => ValueNotifier<String?>(null));
  }

  int shieldEntry = 0;
  void launch(String id) {
    if (id == 'health/workout') {
      initialPage = 'workout';
      id = 'health';
    } else if (initialPage == 'workout') {
      initialPage = null;
    }
    if (!mounted || api.token.isEmpty || !access.allowDevice()) {
      return;
    }
    // Focus is a destination inside Daily. It must never create an independent
    // shell route, even when opened by an older shortcut or the floating clock.
    final tool = switch (id) {
      'markets' || 'careers/markets' => 'markets',
      'forecasts' || 'careers/forecasts' => 'forecasts',
      _ => null,
    };
    if (tool != null) id = 'careers';
    final focus = id == 'daily/focus' || id == 'mind';
    if (focus) id = 'daily';
    if (id == 'research') {
      api.libraryJump = null;
      id = 'learning';
    }
    final target = id.startsWith('page/')
        ? 'finance'
        : id == 'mesh/chat'
        ? 'mesh'
        : id;
    if (_focusLimits(api).blocks(target, _wallClock())) {
      unawaited(_askFocus(focus ? 'daily/focus' : tool ?? id, target));
      return;
    }
    initialApp = false;
    if (focus || tool != null) {
      if (windowsClient && !pair.enabled && !pair.detached.containsKey(id)) {
        final previous = tabs.viewFor(id);
        final index = tabs.items.indexWhere(
          (tab) => tab.app == id && tab.id == previous,
        );
        if (index >= 0 && index != tabs.current) {
          activateTab(index);
          if (tabs.current != index) return;
        }
      }
      if (route != id || pair.enabled) launch(id);
      if (route == id ||
          pair.enabled && pair.apps.contains(id) ||
          pair.detached.containsKey(id)) {
        if (tool != null) {
          _labIntent().value = tool;
        } else {
          api.visitNotice({'app': id, 'event': 'interval'});
        }
      }
      return;
    }
    // Keep both the primary and split workspace on Academy's route.
    if (id == 'learning') {
      if (route == 'learning') {
        rememberLanding(id);
      }
      if (route == id && !pair.enabled) {
        redraw(() {});
        return;
      }
    }
    if (windowsClient && pair._unlocked && pair.detached.containsKey(id)) {
      pair.detached[id]!.activate();
      return;
    }
    if (!selectingTab && pair.enabled && pair.apps.contains(id)) {
      pair.minimized.remove(id);
      if (pair.expanded != null) {
        pair.expanded = id;
      }
      pair.focusRequest = id;
      redraw(() {});
      return;
    }
    if (!selectingTab && pair.retarget(id)) {
      return;
    }
    if (id == 'mesh/chat' || id == 'mesh' || id == 'shield') {
      shieldEntry = id == 'mesh/chat'
          ? 2
          : id == 'mesh'
          ? 1
          : 0;
      if (route == 'shield') {
        api.visitNotice({
          'app': 'shield',
          'event': shieldEntry == 0 ? 'shield-overview' : id,
        });
        return;
      }
      id = 'shield';
    }
    switch (id) {
      case 'launcher':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change('launcher');
        return;
      case 'settings':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change(id);
        unawaited(
          api
              .post('v1/security/lock', {})
              .then<void>((_) {})
              .catchError((_) {}),
        );
        return;
      case 'cinema':
        enterCinema();
        return;
      case 'daily':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change('daily');
        return;
      case 'health':
        enterMusic(health: true);
        return;
      case 'hobbies':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change(id);
        return;
      case 'atlas':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change('hobbies');
        api.visitNotice({'app': 'hobbies', 'event': 'historical-maps'});
        return;
      case 'toolbox':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change('toolbox');
        return;
      case 'projects':
      case 'diary':
      case 'careers':
      case 'shield':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change(id);
        return;
      case 'learning':
        access.pinTimer?.cancel();
        access.discard(switching: true);
        change('learning');
        return;
      case 'music':
        enterMusic();
        return;
      default:
        access.pinTimer?.cancel();
        access.discard(switching: true);
        initialPage = id;
        change('recheck');
        unawaited(attempt(open));
    }
  }

  Future<void> open() async {
    if (!access.allowDevice()) {
      return;
    }
    final revision = api.accessRevision;
    final token = api.token;
    if (initialApp) {
      try {
        final prefs = await api.request('v1/preferences');
        if (!mounted || revision != api.accessRevision || token != api.token) {
          return;
        }
        if (prefs['locale'] != null) {
          api.preferences.value = prefs;
          await returnHome(havePreferences: true);
          if (mounted) {
            await resumeLanding();
          }
          return;
        }
      } on ApiFailure catch (e) {
        if (e.code != 404) {
          rethrow;
        }
      }
    }
    final response = await api.request('state');
    if (!mounted || revision != api.accessRevision || token != api.token) {
      return;
    }
    access.status(response);
    if (revision != api.accessRevision) {
      return;
    }
    if (response['preferences'] is Json) {
      api.preferences.value = response['preferences'];
    } else if (response['financeLock'] != null) {
      try {
        final prefs = await api.request('v1/preferences');
        if (mounted &&
            revision == api.accessRevision &&
            token == api.token &&
            prefs['locale'] != null) {
          api.preferences.value = prefs;
        }
      } on ApiFailure catch (e) {
        if (e.code == 401 ||
            e.code == 423 ||
            (e.code == 403 && e.reason == 'Finance access is disabled')) {
          rethrow;
        }
      }
    }
    if (!mounted || revision != api.accessRevision || token != api.token) {
      return;
    }
    initialApp = false;
    state = response;
    change('home');
  }

  Future<void> logout() async {
    _focusLimits(api).reset();
    initialApp = true;
    initialPage = null;
    // Hide the prior member's screens before the first asynchronous teardown.
    change('loading');
    access.reset();
    if (windowsClient) {
      await _WinVpn.stop();
    }
    unawaited(
      _healthPlatform.invokeMethod<void>('stopSensor').catchError((_) {}),
    );
    unawaited(_dailyNative.invokeMethod<void>('reset').catchError((_) {}));
    _dailyIntent.value = '';
    await api.persist('');
    state = {};
    if (mounted) {
      Navigator.of(context).popUntil((r) => r.isFirst);
      change('login');
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    access.lifecycle(state);
    api.discovery.suspend(
      state != AppLifecycleState.resumed ||
          const {
            'login',
            'loading',
            'device',
            'disabled',
            'unlock',
            'recheck',
            'connect',
            'setup',
            'passkeyCode',
          }.contains(route),
    );
    if (state == AppLifecycleState.resumed) {
      final timer = Stopwatch()..start();
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          api.observe('shell', 'resume', timer.elapsedMilliseconds);
        }
      });
    }
    if (!windowsClient && state == AppLifecycleState.resumed) {
      unawaited(dailyLink());
    }
  }

  Future<void> dailyLink() async {
    if (!mounted ||
        api.token.isEmpty ||
        ['loading', 'connect', 'login', 'passkeyCode'].contains(route) ||
        !access.allowDevice()) {
      return;
    }
    unawaited(_resumeDailyRoute(api));
    try {
      final intent = await _dailyNative.invokeMethod<String>('shortcut');
      if (intent == null ||
          intent.isEmpty ||
          !mounted ||
          api.token.isEmpty ||
          !access.allowDevice()) {
        return;
      }
      if (intent.startsWith('mini/')) {
        await _companion.shortcut(intent);
        return;
      }
      if (intent == 'Capture') {
        await _quickCapture(context, api);
        return;
      }
      if (await _dailySurfaceAction(
        context,
        api,
        intent,
        (app) => launch(app),
      )) {
        return;
      }
      if (!mounted || !access.allowDevice()) {
        return;
      }
      _dailyIntent.value = intent;
      if (!['daily', 'health'].contains(route)) {
        launch('daily');
      }
    } on PlatformException {
      return;
    } on MissingPluginException {
      return;
    }
  }

  void redraw(VoidCallback change) {
    if (mounted) {
      setState(change);
    }
  }

  Future<void> submit() async {
    if (!formKey.currentState!.validate()) {
      return;
    }
    if (route == 'passkeyCode') {
      final result = await api.request(
        '$_passkeys/login/factor',
        method: 'POST',
        body: Json.of(form),
        authenticated: false,
      );
      if (mounted && route == 'passkeyCode') {
        await signedIn(result);
      }
      return;
    }
    if (route == 'connect') {
      await connect(form['url']);
      return;
    }
    final body = Json.of(form)..remove('confirm');
    for (final k in ['email', 'name', 'household', 'setupKey']) {
      if (body[k] != null) {
        body[k] = body[k].toString().trim();
      }
    }
    if (route == 'setup' && info['fresh'] != true) {
      throw const ApiFailure('Ask the owner for an invitation.');
    }
    final data = await api.request(
      route,
      method: 'POST',
      body: body,
      authenticated: false,
    );
    if (mounted &&
        (route == 'login' || route == 'setup' || route == 'invite')) {
      TextInput.finishAutofillContext(shouldSave: true);
    }
    await signedIn(data);
  }

  @override
  Widget build(BuildContext context) {
    // Keep one playback host for this session, independent of the selected
    // workspace. Its hidden view has no controls, semantics or Back handler.
    final body = Stack(
      fit: StackFit.expand,
      children: [
        if (!windowsClient &&
            (musicStarted || holdsTransfer('music')) &&
            api.token.isNotEmpty)
          MusicScreen(
            key: const ValueKey('music-host'),
            visible: route == 'music',
            api: api,
            exit: openLibrary,
            logout: logout,
            clear: widget.dropRoutes,
          ),
        if (!windowsClient &&
            (route == 'cinema' ||
                api.cinemaStrip.value != null ||
                holdsTransfer('cinema')))
          Offstage(
            key: const ValueKey('cinema-host'),
            offstage: route != 'cinema',
            child: TickerMode(
              enabled: route == 'cinema',
              child: CinemaApp(
                api: api,
                visible: route == 'cinema',
                exit: openLibrary,
                logout: logout,
                clear: widget.dropRoutes,
              ),
            ),
          ),
        if (!windowsClient &&
            (hobbiesStarted || route == 'hobbies') &&
            api.token.isNotEmpty)
          Offstage(
            key: const ValueKey('practice-room'),
            offstage: route != 'hobbies',
            child: TickerMode(
              enabled: route == 'hobbies',
              child: HobbiesScreen(
                api: api,
                exit: openLibrary,
                logout: logout,
                clear: widget.dropRoutes,
                visible: route == 'hobbies',
              ),
            ),
          ),
        if (!windowsClient &&
            (route == 'learning' || holdsTransfer('learning')))
          Offstage(
            key: const ValueKey('study-host'),
            offstage: route != 'learning',
            child: TickerMode(
              enabled: route == 'learning',
              child: _screen(context, 'learning'),
            ),
          ),
        if (windowsClient)
          _PairDesk(
            control: pair,
            primary: const {'music', 'cinema', 'hobbies'}.contains(route)
                ? null
                : _screen(context),
          )
        else if (route != 'music' &&
            route != 'learning' &&
            route != 'cinema' &&
            route != 'hobbies')
          _screen(context),
      ],
    );
    if (api.token.isEmpty ||
        [
          'login',
          'loading',
          'connect',
          'passkeyCode',
          'setup',
        ].contains(route)) {
      return body;
    }
    final shell = _PhoneHeader(
      api: api,
      route: route,
      logout: homeLogout,
      child: windowsClient
          ? _DesktopShell(api: api, route: route, launch: launch, child: body)
          : body,
    );
    // Authenticated workspaces are persistent roots. Routes above this
    // one and the active workspace's own detail handlers still get Back.
    return PopScope<Object?>(
      canPop: false,
      child: ['device', 'disabled', 'unlock'].contains(route)
          ? shell
          : _ReleaseNote(api, shell),
    );
  }

  bool holdsTransfer(String app) =>
      pair._sessionOpen &&
      !pair._blocked(app) &&
      (api.transfers.recovering.contains(app) ||
          api.transfers.local.any(
            (t) =>
                t.live &&
                t.app == app &&
                (t.flow == 'download' || t.flow == 'import'),
          ));

  Widget _screen(BuildContext context, [String? destination, String? slot]) {
    final route = destination ?? this.route;
    if (route == 'launcher') {
      return _Launcher(
        key: windowsClient ? ValueKey(tabs.selected.id) : null,
        api: api,
        open: launch,
        refresh: refreshHome,
        logout: homeLogout,
        error: error,
      );
    }
    if (route == 'settings') {
      return _SettingsHub(
        api,
        openLibrary,
        logout,
        key: ValueKey(api.accessRevision),
      );
    }
    if (route == 'toolbox') {
      return ToolboxScreen(
        api: api,
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
      );
    }
    if (route == 'diary') {
      return PrivateModule(
        key: const ValueKey('diary'),
        api: api,
        name: 'diary',
        title: 'Journal',
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
        builder: (room) => _DiaryHome(room: room, api: api, exit: openLibrary),
      );
    }
    if (route == 'careers') {
      return PrivateModule(
        key: const ValueKey('careers'),
        api: api,
        name: 'careers',
        title: 'Work Lab',
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
        builder: (room) => CareersWorkspace(
          room: room,
          launchIntent: _labIntent(slot),
          marketsBuilder: (session) => _MarketPanel(session),
          forecastsBuilder: (session) => _ForecastPanel(session),
        ),
      );
    }
    if (route == 'projects') {
      return PrivateModule(
        key: ValueKey(route),
        api: api,
        name: route,
        title: _appLabels[route]!,
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
        builder: (room) => _Projects(room),
      );
    }

    if (route == 'shield') {
      return _ShieldWorkspace(this, shieldEntry);
    }
    if (route == 'learning') {
      return LearningScreen(
        api: api,
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
      );
    }
    if (const ['daily', 'health'].contains(route)) {
      return _Daily(
        api: api,
        exit: openLibrary,
        logout: logout,
        clear: widget.dropRoutes,
        initial: route == 'health'
            ? (initialPage == 'workout' ? 'Workout' : 'Body')
            : 'Today',
      );
    }
    if (route == 'unlock' ||
        route == 'device' ||
        route == 'recheck' ||
        route == 'disabled') {
      return access.barrier();
    }
    if (route == 'home') {
      return Dashboard(
        key: ValueKey(api.accessRevision),
        api: api,
        initial: state,
        initialPage:
            windowsClient &&
                tabs.financePages.containsKey(tabs.selected.id) &&
                initialPage == 'finance'
            ? 'page/${tabs.financePages[tabs.selected.id]}'
            : initialPage,
        onPage: windowsClient
            ? ((id) => (String title) {
                tabs.financePages[id] = title;
              })(tabs.selected.id)
            : null,
        currencies: currencies,
        onLogout: logout,
      );
    }
    if (route == 'loading') {
      return const _GenesisLoading();
    }
    final title = {
      'connect': 'Connect to LifeOS',
      'setup': 'Create your household',
      'login': '',
      'passkeyCode': 'Two-step verification',
    }[route]!;
    final label = {
      'connect': 'Connect',
      'setup': 'Create household',
      'login': 'Sign in',
      'passkeyCode': 'Verify code',
    }[route]!;
    final create = route == 'setup';
    return Scaffold(
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(22),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 360),
              child: AutofillGroup(
                onDisposeAction: AutofillContextAction.cancel,
                child: Form(
                  key: formKey,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (title.isNotEmpty) ...[
                        Text(
                          title,
                          style: headline,
                          textAlign: TextAlign.center,
                        ),
                        gap(24),
                      ],
                      KeyedSubtree(
                        key: ValueKey(route),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            if (route == 'connect') ...[
                              const Text(
                                'Enter the HTTPS address of your LifeOS server. Your data will sync with this server.',
                                textAlign: TextAlign.center,
                              ),
                              gap(20),
                              input(
                                form,
                                'url',
                                'Server URL',
                                keyboard: TextInputType.url,
                                hint: 'https://lifeos.example.org',
                              ),
                              if (!windowsClient)
                                TextButton.icon(
                                  icon: const Icon(
                                    Icons.qr_code_scanner_rounded,
                                  ),
                                  label: const Text('Scan a server QR code'),
                                  onPressed: busy
                                      ? null
                                      : () => attempt(() async {
                                          final address = await _healthPlatform
                                              .invokeMethod<String>('serverQR')
                                              .timeout(
                                                const Duration(minutes: 2),
                                              );
                                          if (!mounted ||
                                              route != 'connect' ||
                                              address == null ||
                                              !context.mounted) {
                                            return;
                                          }
                                          final verified = parseServer(address);
                                          final accept = await showDialog<bool>(
                                            context: context,
                                            builder: (c) => AlertDialog(
                                              title: const Text(
                                                'Connect to this server?',
                                              ),
                                              content: SelectableText(verified),
                                              actions: [
                                                TextButton(
                                                  onPressed: () =>
                                                      Navigator.pop(c),
                                                  child: const Text('Cancel'),
                                                ),
                                                FilledButton(
                                                  onPressed: () =>
                                                      Navigator.pop(c, true),
                                                  child: const Text('Connect'),
                                                ),
                                              ],
                                            ),
                                          );
                                          if (accept == true &&
                                              mounted &&
                                              route == 'connect') {
                                            await connect(verified);
                                          }
                                        }),
                                ),
                            ],
                            if (route == 'login' || route == 'setup') ...[
                              TextButton.icon(
                                icon: const Icon(Icons.dns_outlined, size: 18),
                                label: Text(
                                  api.origin,
                                  textAlign: TextAlign.center,
                                ),
                                onPressed: busy || api.token.isNotEmpty
                                    ? null
                                    : () => change('connect'),
                              ),
                              gap(12),
                            ],
                            if (route == 'setup')
                              input(form, 'name', 'Full name'),
                            if (route == 'login' || route == 'setup')
                              input(
                                form,
                                'email',
                                'Email address',
                                keyboard: TextInputType.emailAddress,
                                autofill: create
                                    ? const [
                                        AutofillHints.newUsername,
                                        AutofillHints.email,
                                      ]
                                    : const [
                                        AutofillHints.username,
                                        AutofillHints.email,
                                      ],
                              ),
                            if (create || route == 'login')
                              input(
                                form,
                                'password',
                                'Password',
                                secret: true,
                                autofill: create
                                    ? const [AutofillHints.newPassword]
                                    : const [AutofillHints.password],
                                check: create
                                    ? (v) => v.length < 12
                                          ? 'At least 12 characters'
                                          : null
                                    : null,
                              ),
                            if (create)
                              input(
                                form,
                                'confirm',
                                'Confirm password',
                                secret: true,
                                check: (v) => v != form['password']
                                    ? 'Passwords must match'
                                    : null,
                              ),
                            if (askCode || route == 'passkeyCode')
                              input(
                                form,
                                'code',
                                'Authenticator or recovery code',
                                secret: true,
                              ),
                            if (route == 'setup') ...[
                              input(form, 'household', 'Household name'),

                              input(
                                form,
                                'timeZone',
                                'Time zone (optional)',
                                hint: 'Africa/Cairo',
                                optional: true,
                              ),
                              pick(
                                form,
                                'currency',
                                'Base currency',
                                options(currencies),
                                (_) => setState(() {}),
                              ),
                              if (info['setupKeyRequired'] == true)
                                input(
                                  form,
                                  'setupKey',
                                  'Owner setup key',
                                  secret: true,
                                ),
                            ],
                          ],
                        ),
                      ),
                      if (error.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 14),
                          child: Text(error, style: TextStyle(color: coral)),
                        ),
                      FilledButton(
                        onPressed: busy ? null : () => attempt(submit),
                        child: Text(busy ? 'Please wait…' : label),
                      ),
                      if (route == 'login' && !windowsClient) ...[
                        gap(12),
                        OutlinedButton.icon(
                          style: OutlinedButton.styleFrom(
                            minimumSize: const Size(48, 48),
                            shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(12),
                            ),
                          ),
                          onPressed: busy ? null : () => attempt(passkeyLogin),
                          icon: const Icon(Icons.key_outlined),
                          label: Text(_t('Use a passkey')),
                        ),
                      ],
                      if (!['login', 'setup', 'connect'].contains(route))
                        TextButton(
                          onPressed: busy ? null : () => change('login'),
                          child: const Text('Back to sign in'),
                        ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
