import 'episode_status.dart';
import 'deleted_items.dart';
import 'art_disk.dart';
import 'podcast_art.dart';
import 'workspace_drop.dart';
import 'companion_feed.dart';

import 'dart:async';
import 'dart:isolate' show Isolate;

import 'dart:ui' as paint;

import 'package:pdfrx/pdfrx.dart' as pdfx;

import 'dart:typed_data' show BytesBuilder;
import 'dart:convert';
import 'dart:math' as math;

import 'app_material.dart';

import 'package:flutter_svg/flutter_svg.dart';
import 'package:flutter/services.dart';
import 'package:audio_service/audio_service.dart' as media;
import 'package:audio_session/audio_session.dart';
import 'package:just_audio/just_audio.dart' as ja;
import 'package:file_picker/file_picker.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:crypto/crypto.dart';

import 'api.dart';
import 'windows_music.dart';
import 'media_room.dart';
import 'media_connect.dart';
import 'native_controls.dart' show NativeLayout, NativePaneGroup, WorkspaceArt;
import 'menu_insets.dart';
import 'youtube.dart';
import 'main.dart'
    show
        OptionalPinFields,
        appDock,
        workspacePage,
        workspaceActive,
        alongsideFinance,
        appUpdate,
        appActions,
        appIcon,
        input,
        pick,
        heading,
        headline,
        muted,
        labelStyle,
        mint,
        lilac,
        dim,
        fg,
        surface,
        coral,
        gap,
        gapX,
        tile,
        section,
        empty,
        actionButton,
        options,
        confirm,
        notice,
        rows,
        number,
        reason;

part 'document_widgets.dart';
part 'music_audio.dart';
part 'music_connect.dart';
part 'music_listening.dart';
part 'music_radio.dart';
part 'focus_music.dart';
part 'mind_audio.dart';
part 'music_storage.dart';
part 'music_library.dart';
part 'music_controls.dart';
part 'music_menu.dart';
part 'music_discovery.dart';
part 'music_editor.dart';

const _bridge = MethodChannel('lifeos/cinema');
const _qualities = ['auto', '64', '128', '256', '320', 'lossless', 'original'];
const _defaults = <String, dynamic>{
  'wifi': 'original',
  'mobile': 'auto',
  'download': 'original',
  'wifiOnly': true,
  'offlineMB': 256,
  'history': true,
  'lockScreen': false,
  'normalize': false,
  'crossfade': 0,
  'back': 15,
  'forward': 30,
  'skipSilence': false,
  'enhance': false,
};
String _size(num n) => n >= 1048576
    ? '${(n / 1048576).toStringAsFixed(1)} MB'
    : '${(n / 1024).ceil()} KB';
String _time(num n) {
  final d = Duration(seconds: n.floor());
  return d.toString().split('.').first.replaceFirst(RegExp(r'^0:'), '');
}

String _title(Json t) => t['data']['title'] ?? 'Untitled';
String _artist(Json t) => t['data']['artist'] ?? 'Unknown artist';
String _album(Json t) => t['data']['album'] ?? '';
String _record(Json t) =>
    "${t['data']['albumArtist'] ?? _artist(t)} · ${_album(t)}";
String _sort(Json t) =>
    "${t['data']['sortArtist'] ?? t['data']['albumArtist'] ?? _artist(t)} ${t['data']['sortAlbum'] ?? _album(t)} ${(t['data']['disc'] ?? 1).toString().padLeft(3, '0')} ${(t['data']['track'] ?? 0).toString().padLeft(6, '0')} ${t['data']['sort'] ?? _title(t)}";
List<String> _ids(dynamic values) =>
    (values as List? ?? []).cast<String>().toList();
List<Json> _timestamps(String text) {
  final out = <Json>[];
  for (final line in const LineSplitter().convert(text)) {
    final match = RegExp(r'^\[?(?:(\d+):)?(\d+):(\d\d(?:\.\d+)?)\]?\s*(.+)$')
        .firstMatch(line);
    if (match != null) {
      out.add({
        'at':
            number(match[1]) * 3600 + number(match[2]) * 60 + number(match[3]),
        'text': match[4],
      });
    }
  }
  out.sort((a, b) => number(a['at']).compareTo(number(b['at'])));
  return out;
}

String _timed(dynamic notes) =>
    rows(notes).map((n) => "[${_time(n['at'])}] ${n['text']}").join('\n');

class MusicScreen extends StatefulWidget {
  final bool visible;
  final int tabId;
  const MusicScreen({
    this.tabId = -1,
    this.visible = true,
    super.key,
    required this.api,
    required this.exit,
    required this.logout,
    required this.clear,
  });
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  State<MusicScreen> createState() => _MusicState();
}

class _MusicState extends State<MusicScreen> with WidgetsBindingObserver {
  late final bool Function(KeyEvent) handleMusicKey = playerShortcut;
  final ready = Completer<void>();
  LedgerApi get api => widget.api;
  Json grant = {},
      prefs = {..._defaults},
      queue = {
        'ids': <String>[],
        'index': 0,
        'position': 0,
        'repeat': 'off',
        'shuffle': false,
      },
      conversions = {};
  late final MediaRoom listening = MediaRoom(
    'Listening room',
    (v) async {
      if (!active) {
        throw StateError('Music locked');
      }
      if ((v['action'] == 'start' || v['action'] == 'join') &&
          (connect.remote || connect.moving)) {
        show('Choose Play here before entering a shared room.');
        throw const ApiFailure('Play here first.', 412);
      }
      return call('room', v);
    },
    () => {
      'ready':
          !loadingAudio &&
          current != null &&
          audio.processingState == ja.ProcessingState.ready,
      'speed': speed,
      'item': current?['id'] ?? '',
      'position': position,
      'playing': playing,
    },
    (state) async {
      if (!active || loadingAudio) {
        return;
      }
      final id = state['item'] as String,
          seconds = number(state['position']).toDouble();
      if (current?['id'] != id) {
        final stamp = generation;
        final Json t =
            trackOf(id) ??
            (await call('room', {'action': 'resolve', 'item': id}))['media'];
        if (!active ||
            generation != stamp ||
            t['id'] != id ||
            t['audience'] != 'household') {
          return;
        }
        _tracksById[id] = t;
        await playAt([id], 0, seconds, keepPaused: state['playing'] != true);
      }
      if (!active || loadingAudio || current?['id'] != id) {
        return;
      }
      if (state['speed'] is num && speed != state['speed']) {
        speed = number(state['speed']);
        await audio.setSpeed(speed);
      }
      if ((seconds - position).abs() > .9) {
        await seek(seconds);
      }
      if (playing != state['playing']) {
        await toggle();
      }
    },
    onEntered: () => connect.suspendForRoom(),
    onRevoked: () async {
      if (active) {
        await audio.pause();
        show('Shared playback paused. Check access and sharing.');
      }
    },
  );
  List<Json> items = [], tracks = [], devices = [], listens = [];
  final _tracksById = <String, Json>{}, _feedsById = <String, Json>{};
  final _albumArt = <String, Json>{};
  double restoreVolume = .85;
  int mixMinutes = 30;
  String mixCurve = 'normal', mixReport = '';
  int catalogCount = 0, catalogVersion = 0;
  bool expandingLibrary = false;
  MusicYear? yearSummary;
  int historyRevision = 0;
  bool historyFailed = false;
  Map<String, Json> progress = {}, saved = {}, leases = {};
  final query = TextEditingController();
  OfflineSelections selections = OfflineSelections();
  final following = <String>{}, excludedDownloads = <String>{};
  String syncName = '';
  String error = '',
      page = 'Listen',
      filter = '',
      transfer = '',
      view = 'loading',
      collection = '',
      quality = '';
  List<String> subset = [];
  Map<String, MusicDownload> downloadQueue = {};
  bool downloading = false, pauseRequested = false, restoringDownloads = false;
  bool busy = false,
      online = true,
      encoder = false,
      loadingAudio = false,
      seen = false,
      networkBusy = false;
  int generation = 0,
      used = 0,
      year = DateTime.now().toUtc().year,
      playRevision = 0;
  bool fromDaily = false;
  String sending = '';
  MusicPlaybackLease? playbackLease;
  bool renewingFiles = false;
  DateTime? sleep, pausedAt;
  int sleepEpisodes = 0;
  double? resumePoint;
  String? resumeItem, exactResumeItem;
  final episodeCheckpoints = <String, Json>{};
  bool stoppedByTimer = false;
  int? completedRevision;
  bool timerFading = false, timerStopping = false, syncingMoments = false;
  int fadeGeneration = 0;
  double speechGain = 1;
  String? speechTrack;
  double fadeScale = 1;
  final List<Json> momentEdits = [];
  String episodeFilter = 'All';
  int browseRevision = 0;
  bool browsingEpisodes = false;
  bool oldestFirst = false;
  final musicJump = ValueNotifier<int>(0);
  Timer? jumpReset, holdLimit, holdPulse;
  double? jumpTarget;
  String? jumpItem;
  double? heldSpeed;
  String heldItem = '';
  Json? parkedQueue, beforeAccepted;
  String parkedRevision = '';
  late final MediaConnect connect = createMusicConnect();
  _Source? stagedSource;
  ja.AudioPlayer? stagedAudio;
  int acceptedRevision = -1, releasedRevision = -1;
  ja.AndroidEqualizer? stagedEq;
  ja.AndroidLoudnessEnhancer? stagedBoost;
  bool restartOnFailure = false;
  double localSpeed = 1;
  final artworkTones = <String, Color>{};
  final sampleArt = <String>{};
  final artRevisions = <String, String>{};
  final waveCache = <String, Json>{};
  final pendingWaves = <String, Future<Json>>{};
  String? adjustingWave;
  bool trimmingPause = false;
  int airSearch = 0, airTries = 0;
  int stationRequest = 0;
  _RadioBand radioBand = _RadioBand.directory;
  _FavoriteShelf? favoriteShelf;
  bool reconnecting = false, looking = false, radioSyncing = false;
  List<Json> airJobs = [], airList = [];
  String searchRadioBy = 'query',
      radioFilter = 'Popular',
      liveSong = '',
      liveID = '';
  Set<String> heardAlarms = {};
  double? loopA, loopB;
  double elapsed = 0, speed = 1, volume = .85;
  Timer? timer, serviceCheck, feedCheck, interruptionLimit;
  bool interrupted = false;
  int? startingPlayback;
  bool recoveringAudio = false;
  int stalledSeconds = 0;
  final outputWatch = MusicOutputWatch();
  final podcastWatch = PodcastOutputWatch();
  final podcastRecovery = WindowsPodcastRecovery();
  String soundIssue = '';
  bool audibleEpisode = false;
  bool probingOutput = false;
  int? restartingOutput;
  double stablePosition = 0;
  DateTime? lastRepair;
  Json feedStates = {}, podcastCounts = {}, podcastFollowing = {};
  final episodeCursors = <String, String>{};
  final openedEpisodes = <String>{};
  late final podcastArt = PodcastArtCache(api);
  final firstPages =
      <
        String,
        ({
          int? version,
          Object? count,
          DateTime until,
          List<String> ids,
          String next,
        })
      >{};
  int showRequest = 0;
  List<Json> showRows = [];
  final savedGroups = <String, List<Json>>{};
  void indexShows() {
    showRows = _feedsById.values.toList(growable: false);
    savedGroups.clear();
    for (final t in tracks) {
      if (t['kind'] == 'episode' &&
          (!online || !_feedsById.containsKey(t['parent']))) {
        (savedGroups[t['parent'] ?? ''] ??= []).add(t);
      }
    }
    for (final list in savedGroups.values) {
      list.sort(_publishedOrder);
    }
    firstPages.removeWhere((key, _) => !_feedsById.containsKey(key));
    if (active && online) {
      warmShows();
    }
  }

  void warmShows() {
    podcastArt.warm({
      for (final t in showRows)
        if (t['data']['artwork'] == true && t['files']?['art'] == null)
          showArtKey(t): () => picture(t),
    });
  }

  String activeShow = '', episodeSearch = '', episodeSearchCursor = '';
  Map<String, int> get showVersions => {
    for (final x in _feedsById.values) x['id'] as String: x['version'] as int,
  };
  List<Json> applyShows(Json manifest) {
    final feeds = {
      ..._feedsById,
      for (final x in rows(manifest['items'])) x['id'] as String: x,
    };
    podcastCounts = manifest['counts'];
    podcastFollowing = manifest['following'];
    feedStates = manifest['states'];
    return [
      for (final id in podcastCounts.keys)
        if (feeds[id] != null) feeds[id]!,
    ];
  }

  void scheduleShows() {
    feedCheck?.cancel();
    if (feedStates.values.any((s) => s == 'queued' || s == 'running')) {
      final stamp = generation;
      feedCheck = Timer(const Duration(seconds: 6), () async {
        if (!active || stamp != generation) {
          return;
        }
        try {
          await updateShows();
        } catch (_) {
          if (active && stamp == generation) {
            scheduleShows();
          }
        }
      });
    }
  }

  Future<void> updateShows([String? id]) async {
    final stamp = generation;
    final manifest = await call(id == null ? 'shows' : 'follow', {
      'known': showVersions,
      if (id != null) ...{'id': id, 'confirm': podcastFollowing[id] != true},
    });
    if (!active || stamp != generation) {
      return;
    }
    final feeds = applyShows(manifest);
    items = [...items.where((x) => x['kind'] != 'feed'), ...feeds];
    _feedsById
      ..clear()
      ..addEntries(feeds.map((x) => MapEntry(x['id'] as String, x)));
    indexShows();
    scheduleShows();
    redraw();
  }

  Future<void> includeEpisodePages() async {
    final stamp = generation, show = activeShow, request = ++browseRevision;
    final title = collection;
    bool valid() =>
        active &&
        stamp == generation &&
        request == browseRevision &&
        show == activeShow &&
        title == collection;
    browsingEpisodes = false;
    if (show.isEmpty || !online || !oldestFirst && episodeFilter == 'All') {
      return;
    }
    final seen = <String>{};
    try {
      browsingEpisodes = true;
      redraw();
      while (valid()) {
        final cursor = episodeCursors[show] ?? '';
        if (cursor.isEmpty || !seen.add(cursor)) {
          break;
        }
        await readEpisodes(show, title, more: true);
      }
    } finally {
      if (active && request == browseRevision) {
        browsingEpisodes = false;
        redraw();
      }
    }
  }

  Future<void> readEpisodes(
    String id,
    String title, {
    bool more = false,
  }) async {
    final stamp = generation;
    final term = filter;
    final ticket = ++showRequest;
    final version = _feedsById[id]?['version'] as int?;
    final count = podcastCounts[id];
    final cached = firstPages[id];
    if (!more &&
        id.isNotEmpty &&
        cached != null &&
        version == cached.version &&
        count == cached.count &&
        DateTime.now().isBefore(cached.until) &&
        cached.ids.every(_tracksById.containsKey)) {
      openList(title, order(cached.ids));
      activeShow = id;
      episodeCursors[id] = cached.next;
      return;
    }
    final data = await call('episodes', {
      'id': id,
      if (id.isEmpty) 'name': term,
      'cursor': id.isEmpty
          ? (episodeSearch == term ? episodeSearchCursor : '')
          : more
          ? episodeCursors[id] ?? ''
          : '',
    });
    if (!active ||
        stamp != generation ||
        term != filter ||
        ticket != showRequest) {
      return;
    }
    final results = rows(data['items']).toList();
    if (data['progress'] is Map) {
      progress.addAll((data['progress'] as Map).cast<String, Json>());
    }
    for (final x in results) {
      final key = x['id'] as String;
      openedEpisodes.add(key);
      if (!_tracksById.containsKey(key)) {
        tracks.add(x);
        items.add(x);
      }
      _tracksById[key] = x;
    }
    if (id.isEmpty) {
      episodeSearch = term;
      episodeSearchCursor = data['nextCursor'];
    } else {
      episodeCursors[id] = data['nextCursor'] ?? '';
      if (more) {
        if (activeShow == id) {
          subset = {
            ...subset,
            ...results.map((x) => x['id'] as String),
          }.toList();
        }
      } else {
        firstPages[id] = (
          version: version,
          count: count,
          until: DateTime.now().add(const Duration(minutes: 5)),
          ids: results.map((x) => x['id'] as String).toList(),
          next: data['nextCursor'] ?? '',
        );
        openList(title, results);
        activeShow = id;
      }
    }
    redraw();
  }

  bool serviceWarning = false, serviceRetried = false;
  int seconds = 0;
  bool preparing = false;
  (int, String)? failedPreload;
  _Source? prepared;
  var eq = ja.AndroidEqualizer();
  var boost = ja.AndroidLoudnessEnhancer();
  ja.AudioPlayer? _audio;
  ja.AudioPlayer get audio => _audio ??= createMusicPlayer(eq, boost);
  final listeners = <StreamSubscription<dynamic>>[];
  final updates = ValueNotifier(0);
  Future<void> queueWrite = Future<void>.value();
  List<String> get ids => _ids(queue['ids']);
  int get index => queue['index'] ?? 0;
  Json? trackOf(String id) => _tracksById[id];
  Json? get current {
    final list = queue['ids'] as List?;
    final at = index;
    if (list == null || at < 0 || at >= list.length) {
      return null;
    }
    return trackOf(list[at]);
  }

  Json pos(Json x) {
    final id = x['id'], base = progress[x['id']] ?? <String, dynamic>{};
    if (x['kind'] != 'episode' || !episodeCheckpoints.containsKey(id)) {
      return base;
    }
    return musicResumeOverlay(base, episodeCheckpoints[id]!);
  }

  bool get restricted => grant['restricted'] == true;
  bool get protected => grant['pinEnabled'] == true;
  bool get active => mounted && view == 'library' && api.token.isNotEmpty;
  Future<Json> call(String path, [Json? body]) =>
      api.post('v1/music/$path', body ?? {});
  void redraw() {
    if (!mounted) {
      return;
    }
    setState(() {});
    updates.value++;
    final song = current;
    if (!active ||
        protected ||
        playbackLease == null && !connect.remote ||
        song == null) {
      api.musicStrip.value = null;
      CompanionFeed.advance = null;
      return;
    }
    final was = api.musicStrip.value;
    final title = connect.remote
        ? '${_title(song)} · ${connect.view['label']}'
        : _title(song);
    if (was?.title == title && was?.playing == playing) {
      return;
    }
    api.musicStrip.value = (
      title: title,
      playing: playing,
      preview: null,
      toggle: () {
        if (active) {
          unawaited(run(toggle));
        }
      },
      close: () {
        if (active) {
          unawaited(
            run(
              () => connect.remote
                  ? connect.command('stop')
                  : stopAudio(preservePosition: true),
            ),
          );
        }
      },
    );
    final outputLabel = connect.remote
        ? connect.view['label'] as String?
        : connect.label;
    final remoteSession = connect.remote ? connect.view['session'] : null;
    var art = song;
    if (song['kind'] == 'episode' && song['files']?['art'] == null) {
      art = _feedsById[song['parent']] ?? song;
    } else if (song['kind'] == 'track' &&
        song['files']?['art'] == null &&
        _album(song).isNotEmpty) {
      art = _albumArt[_record(song)] ?? song;
    }
    final file = art['files']?['art'];
    final key = file != null
        ? "music/${file['id']}"
        : art['kind'] == 'feed' && art['data']['artwork'] == true
        ? showArtKey(art)
        : '';
    final expiry = DateTime.tryParse(grant['expiresAt'] ?? '');
    if (expiry != null && !restricted) {
      CompanionFeed.song(
        api,
        _title(song),
        _artist(song),
        playing,
        expiry,
        key.isEmpty
            ? null
            : () => art['kind'] == 'feed'
                  ? podcastArt.load(key, () => picture(art))
                  : ArtDisk.read(api, key, () => picture(art)),
        () {
          if (active &&
              !protected &&
              !restricted &&
              current?['id'] == song['id'] &&
              (connect.remote ? connect.view['session'] : null) ==
                  remoteSession) {
            unawaited(run(() => skip(1)));
          }
        },
        outputLabel: outputLabel,
      );
    }
  }

  void show(String msg) {
    if (mounted && widget.visible) {
      notice(context, msg);
    }
  }

  Future<void> run(Future<void> Function() fn) async {
    final stamp = generation;
    try {
      await fn();
    } catch (e) {
      if (!mounted || stamp != generation) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && (e.code == 423 || e.code == 403)) {
        await lockMusic();
        return;
      }
      error = reason(e);
      if (e is ApiFailure && e.code == 409 && active) {
        try {
          await reload();
        } catch (_) {}
      }
      redraw();
    }
  }

  VoidCallback? stopNotices;
  @override
  void initState() {
    super.initState();
    _musicHosts[api] = this;
    if (windowsClient) {
      HardwareKeyboard.instance.addHandler(handleMusicKey);
    }
    WidgetsBinding.instance.addObserver(this);
    unawaited(
      run(() async {
        if (!mounted) {
          return;
        }
        await load(startup: true);
      }).whenComplete(() => ready.complete()),
    );
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!mounted) {
      return;
    }
    if (active && state != AppLifecycleState.resumed && heldSpeed != null) {
      unawaited(restoreSpeed());
    }
    if (active && state == AppLifecycleState.resumed) {
      unawaited(tickSleep());
    }
    if (active &&
        state == AppLifecycleState.inactive &&
        playing &&
        !connect.remote) {
      verifyPlayback(immediate: true);
    }
    if (state == AppLifecycleState.resumed && active) {
      serviceRetried = false;
      verifyPlayback(immediate: true);
      unawaited(run(checkDevices));
    }
  }

  Future<void> load({bool startup = false}) async {
    final stamp = generation;
    final data = startup
        ? await api.enterLibrary(
            'music',
            () => call('access'),
            keepFinance: !widget.visible || alongsideFinance(context),
          )
        : await call('access');
    if (!mounted || stamp != generation) {
      return;
    }
    grant = data;
    if (data['locked'] == true) {
      view = 'locked';
      redraw();
      return;
    }
    final local = grant.remove('localIndex') as Json?;
    if (local != null) {
      online = false;
      leases = rows(local['leases']).fold(<String, Json>{}, (m, x) {
        m[x['file']] = x;
        return m;
      });
    }
    await reload(initial: true, local: local);
    if (!mounted || stamp != generation) {
      return;
    }
    if (!protected) {
      page = local != null ? 'Offline' : api.lastSection('music', page);
      if (page == 'Library') {
        page = 'Playlists';
      }
    }
    await readEpisodeCheckpoints();
    if (!mounted || generation != stamp) {
      return;
    }
    view = 'library';
    if (online) {
      warmShows();
    }
    stopNotices?.call();
    stopNotices = api.listenNotices('music', (n) {
      if (!active) {
        return;
      }
      if (n['event'] == 'room-invite') {
        unawaited(
          listening.command(
            'join',
            code: (n['target'] as String).split('|').first,
          ),
        );
        return;
      }
      if (n['event'] == 'resume') {
        unawaited(
          run(() async {
            final result = await call('resume-queue', {'id': n['target']});
            if (!active) {
              return;
            }
            final Json next = result['queue'];
            final list = _ids(next['ids']);
            if (list.isEmpty || trackOf(n['target']) == null) {
              throw StateError('Refresh the queue');
            }
            final old = queue;
            try {
              queue = {
                ...old,
                'shuffle': next['shuffle'],
                'repeat': next['repeat'],
              };
              await playAt(list, next['index'], number(next['position']));
            } catch (_) {
              queue = old;
              rethrow;
            }
          }),
        );
        return;
      }
      final track = trackOf(n['target'] ?? '');
      if (track != null) {
        openList('Radio recording', [track]);
        return;
      }
      pickPage(
        n['event'] == 'podcast-release'
            ? 'Podcasts'
            : n['event'] == 'radio-recording'
            ? 'Songs'
            : 'Radio',
      );
    });
    bindAudio();
    connect.start();
    unawaited(run(loadListening));
    redraw();
    if (!expandingLibrary) {
      unawaited(run(openMusicJump));
    }
    unawaited(run(checkDevices));
    if (expandingLibrary) {
      unawaited(
        run(() async {
          try {
            await reload();
            if (active && stamp == generation && !expandingLibrary) {
              await restoreDownloads(stamp);
            }
          } finally {
            if (active && stamp == generation) {
              expandingLibrary = false;
              redraw();
              await openMusicJump();
            }
          }
        }),
      );
    } else {
      unawaited(run(() => restoreDownloads(stamp)));
    }
  }

  Future<void> reload({bool initial = false, Json? local}) async {
    final stamp = generation;
    final request = ++catalogVersion;
    if (initial) {
      catalogCount = 0;
    }
    final first =
        local ??
        await call('library', {
          'catalog': true,
          'quick': initial,
          'known': showVersions,
          'ids': openedEpisodes.toList(),
        });
    final all = rows(first['items']).toList();
    String cursor = first['nextCursor'] ?? '';
    final cursors = <String>{};
    while (cursor != '') {
      if (!mounted || stamp != generation || request != catalogVersion) {
        return;
      }
      if (!cursors.add(cursor)) {
        throw const ApiFailure('Music could not finish syncing. Try again.');
      }
      if (initial) {
        catalogCount = all.length;
        redraw();
      }
      final next = await call('library', {'cursor': cursor});
      all.addAll(rows(next['items']));
      cursor = next['nextCursor'] ?? '';
    }
    if (!mounted || stamp != generation || request != catalogVersion) {
      return;
    }
    expandingLibrary = first['partial'] == true;
    if (first['shows'] != null) {
      all.addAll(applyShows(first['shows']));
    }
    items = all;
    _feedsById
      ..clear()
      ..addEntries(
        all
            .where((x) => x['kind'] == 'feed')
            .map((x) => MapEntry(x['id'] as String, x)),
      );
    if (first['shows'] == null) {
      feedStates = first['feedStates'] ?? {};
    }
    scheduleShows();
    tracks =
        all
            .where((x) => ['track', 'episode', 'station'].contains(x['kind']))
            .toList()
          ..sort((a, b) => _sort(a).compareTo(_sort(b)));
    _albumArt.clear();
    for (final t in tracks) {
      if (t['kind'] == 'track' &&
          _album(t).isNotEmpty &&
          t['files']?['art'] != null) {
        _albumArt.putIfAbsent(_record(t), () => t);
      }
    }
    _tracksById
      ..clear()
      ..addEntries(
        tracks.map((track) => MapEntry(track['id'] as String, track)),
      );
    progress = {
      for (final x in all)
        if (x['kind'] == 'progress') x['parent']: x['data'],
    };
    indexShows();
    prefs = {
      ..._defaults,
      ...?all.where((x) => x['kind'] == 'settings').firstOrNull?['data']
          as Json?,
    };
    if (yearSummary != null) {
      yearSummary = MusicYear(_tracksById, listens);
    }
    used = first['used'];
    encoder = first['encoder'] == true;
    conversions = first['conversions'] ?? {};
    if (initial && first['queue'] != null) {
      queue = first['queue'];
    }
    if (ids.any((id) => trackOf(id) == null) && local == null) {
      await resolveMusicQueue();
      if (!mounted || generation != stamp || request != catalogVersion) {
        return;
      }
    }
    final filtered = ids.where((id) => trackOf(id) != null).toList();
    if (filtered.length != ids.length) {
      final selected = current?['id'];
      final keys = occurrences;
      final kept = [
        for (final (i, id) in ids.indexed)
          if (trackOf(id) != null) keys[i],
      ];
      final activeKey = keys.elementAtOrNull(index);
      queue['entries'] = kept;
      queue['ids'] = filtered;
      queue['index'] = math.max(0, kept.indexOf(activeKey ?? ''));
      if (selected == null) {
        queue['position'] = 0;
        podcastRecovery.armed = false;
        await audio.stop();
      }
    }
    redraw();
    if (!initial && active) {
      unawaited(run(syncAdditions));
    }
  }

  final _tabViews = <int, VoidCallback>{};
  void _swapBrowse(int oldId) {
    if (!active || oldId == widget.tabId) return;
    // Retain only view state. No subscriptions, players, or queue ownership.
    final priorPage = page,
        priorFilter = filter,
        priorCollection = collection,
        priorSubset = subset,
        priorSync = syncName,
        priorShow = activeShow,
        priorCursor = episodeCursors[activeShow],
        priorSearch = episodeSearch,
        priorSearchCursor = episodeSearchCursor,
        priorShelf = favoriteShelf,
        priorFilterMode = episodeFilter,
        priorOrder = oldestFirst;
    if (oldId >= 0) {
      _tabViews[oldId] = () {
        page = priorPage;
        filter = priorFilter;
        collection = priorCollection;
        subset = priorSubset.where((id) => trackOf(id) != null).toList();
        syncName = priorSync;
        activeShow = priorShow;
        episodeSearch = priorSearch;
        episodeSearchCursor = priorSearchCursor;
        if (priorShow.isNotEmpty && priorCursor != null) {
          episodeCursors[priorShow] = priorCursor;
        }
        favoriteShelf = priorShelf;
        episodeFilter = priorFilterMode;
        oldestFirst = priorOrder;
      };
      if (_tabViews.length > 32) _tabViews.remove(_tabViews.keys.first);
    }
    browseRevision++;
    showRequest++;
    browsingEpisodes = false;
    page = 'Listen';
    filter = collection = syncName = activeShow = '';
    episodeSearch = episodeSearchCursor = '';
    subset = [];
    favoriteShelf = null;
    episodeFilter = 'All';
    oldestFirst = false;
    _tabViews.remove(widget.tabId)?.call();
    query.text = filter;
  }

  @override
  void didUpdateWidget(covariant MusicScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    _swapBrowse(oldWidget.tabId);
    if (widget.visible && api.libraryJump?['app'] == 'music') {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (active) {
          unawaited(run(openMusicJump));
        }
      });
    }
  }

  Future<void> openMusicJump() async {
    if (!active || expandingLibrary || !widget.visible) {
      return;
    }
    final h = api.libraryJump;
    if (h == null || h['app'] != 'music') {
      return;
    }
    api.libraryJump = null;
    if (h['kind'] == 'favorites' || h['id'] == 'favorites') {
      final songs = favoritesFor(_FavoriteShelf.songs);
      openList('Favorite songs', const [], '', _FavoriteShelf.songs);
      if (songs.isEmpty) {
        throw const ApiFailure('Heart a song to start your favorites.');
      }
      await playTracks(songs, 0);
      return;
    }
    final track = trackOf(h['id'] ?? '');
    if (track != null) {
      openList(track['data']['title'] ?? h['title'], [track]);
      await playTracks(
        [track],
        0,
        from: h['position'] == null ? null : number(h['position']),
      );
      return;
    }
    pickPage('Search');
    filter = query.text = h['title'] ?? '';
    redraw();
  }

  Future<void> lockMusic() async {
    _tabViews.clear();
    connect.withdraw();
    clearConnect();
    listening.reset();
    if (!mounted || view == 'locked') {
      return;
    }
    generation++;
    playRevision++;
    loadingAudio = false;
    if (widget.visible) {
      widget.clear?.call();
    }
    timer?.cancel();
    interruptionLimit?.cancel();
    interrupted = false;
    startingPlayback = restartingOutput = null;
    outputWatch.reset();
    serviceCheck?.cancel();
    feedCheck?.cancel();
    serviceWarning = false;
    serviceRetried = false;
    recoveringAudio = false;
    selections = OfflineSelections();
    following.clear();
    excludedDownloads.clear();
    syncName = '';
    if (widget.visible && widget.clear == null) {
      Navigator.of(context).popUntil((route) => route.isFirst);
    }
    for (final l in listeners) {
      unawaited(l.cancel());
    }
    listeners.clear();
    _remote?.detach(this);
    podcastArt.clear();
    firstPages.clear();
    savedGroups.clear();
    showRows = [];
    _feedsById.clear();
    openedEpisodes.clear();
    episodeCursors.clear();
    activeShow = "";
    browseRevision++;
    browsingEpisodes = false;
    catalogCount = 0;
    items = [];
    tracks = [];
    _tracksById.clear();
    _albumArt.clear();
    downloadQueue = {};
    downloading = false;
    pauseRequested = false;
    restoringDownloads = false;
    busy = false;
    saved = {};
    leases = {};
    playbackLease = null;
    prepared = null;
    progress = {};
    devices = [];
    listens = [];
    airList = [];
    airJobs = [];
    liveSong = '';
    liveID = '';
    heardAlarms.clear();
    airSearch = 0;
    radioBand = _RadioBand.directory;
    favoriteShelf = null;
    historyRevision++;
    yearSummary = null;
    queue = {
      'ids': <String>[],
      'index': 0,
      'position': 0,
      'repeat': 'off',
      'shuffle': false,
    };
    query.clear();
    filter = '';
    collection = '';
    page = 'Listen';
    error = '';
    transfer = '';
    view = 'locked';
    redraw();
    await _audio?.stop();
    try {
      await call('lock');
    } catch (_) {}
    if (!windowsClient) {
      await _bridge.invokeMethod<void>('lock', {'app': 'music'});
    }
  }

  @override
  void dispose() {
    connect.withdraw();
    clearConnect();
    podcastArt.clear();
    if (windowsClient) {
      HardwareKeyboard.instance.removeHandler(handleMusicKey);
    }
    stopNotices?.call();
    feedCheck?.cancel();
    if (_musicHosts[api] == this) {
      _musicHosts[api] = null;
    }
    WidgetsBinding.instance.removeObserver(this);
    generation++;
    playRevision++;
    timer?.cancel();
    interruptionLimit?.cancel();
    interrupted = false;
    startingPlayback = null;
    serviceCheck?.cancel();
    for (final l in listeners) {
      unawaited(l.cancel());
    }
    _remote?.detach(this);
    unawaited(_audio?.dispose());
    query.dispose();
    listening.dispose();
    musicJump.dispose();
    updates.dispose();
    if (!windowsClient) {
      unawaited(_bridge.invokeMethod<void>('lock', {'app': 'music'}));
    }
    if (api.token.isNotEmpty) {
      unawaited(call('stop').then<void>((_) {}).catchError((_) {}));
      if (protected) {
        unawaited(call('lock').then<void>((_) {}).catchError((_) {}));
      }
    }
    super.dispose();
  }

  Future<Json?> fields(
    String title,
    Json f,
    List<Widget> Function(Json, VoidCallback) body, {
    String button = 'Save',
  }) async {
    final key = GlobalKey<FormState>();
    return showAppSheet<Json>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, set) => SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
          child: Form(
            key: key,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(title, style: headline),
                gap(),
                ...body(f, () => set(() {})),
                gap(),
                actionButton(button, Icons.check, () {
                  if (key.currentState!.validate()) {
                    Navigator.pop(ctx, f);
                  }
                }),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Future<void> sheet(
    String title,
    List<Widget> Function(BuildContext) body,
  ) async {
    await showAppSheet<void>(
      context: context,
      builder: (ctx) => ValueListenableBuilder<int>(
        valueListenable: updates,
        builder: (ctx, _, child) => SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(title, style: headline),
              gap(),
              ...body(ctx),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> imports({bool direct = false}) async {
    final stamp = generation;
    await showYouTube(
      context,
      direct: direct,
      send: (data) => call('youtube', {'youtube': data}),
      music: true,
      refresh: () => run(reload),
      valid: () => active && !restricted && generation == stamp,
    );
  }

  Widget addMusic({bool labeled = false}) => _MusicMenu(
    label: 'Add music',
    icon: Icons.add_rounded,
    labeled: labeled,
    enabled: !busy,
    entries: [
      ('Upload audio', Icons.file_upload_outlined, () => run(upload)),
      if (!restricted)
        (
          'Direct URL',
          Icons.cloud_download_outlined,
          () => run(() => imports(direct: true)),
        ),
      if (!restricted) ('YouTube link', Icons.link, () => run(imports)),
      ('New playlist', Icons.playlist_add, () => run(playlist)),
      if (!restricted)
        (
          'Add podcast',
          Icons.podcasts_outlined,
          () => run(() => subscription()),
        ),
    ],
  );
  @override
  Widget build(BuildContext context) => !widget.visible
      ? const SizedBox.shrink()
      : PopScope(
          canPop: false,
          child: workspacePage(
            workspace: 'music',
            reading: active,
            desktopTitle: active ? page : '',
            dropTarget: 'Music',
            dropExtensions: const {
              'flac',
              'mp3',
              'wav',
              'ogg',
              'opus',
              'aac',
              'm4a',
            },
            onDrop: active && !busy ? (f) => upload(dropped: f) : null,
            bottomNavigationBar: appDock(
              widget.exit,
              active
                  ? NavigationBar(
                      selectedIndex: _tabs.keys.toList().indexOf(
                        _tabs.containsKey(page) ? page : 'Search',
                      ),
                      onDestinationSelected: (i) =>
                          pickPage(_tabs.keys.elementAt(i)),
                      destinations: [
                        for (final entry in _tabs.entries)
                          NavigationDestination(
                            icon: Icon(entry.value),
                            label: entry.key,
                          ),
                      ],
                    )
                  : null,
            ),
            backgroundColor: base,
            appBar: AppBar(
              bottom: appUpdate(context),
              backgroundColor: active && page != 'Radio' ? glow : base,
              surfaceTintColor: Colors.transparent,
              titleSpacing: 16,
              centerTitle: false,
              titleTextStyle: headline.copyWith(
                fontSize: 23,
                fontWeight: FontWeight.w800,
              ),
              automaticallyImplyLeading: false,
              title: LayoutBuilder(
                builder: (_, box) => Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (box.maxWidth >= 115) ...[
                      appIcon('music', size: 32),
                      gapX(9),
                    ],
                    Flexible(
                      child: Text(
                        !active || page == 'Listen' ? 'Music' : page,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                  ],
                ),
              ),
              actions: [
                if (active) ...[
                  if (page == 'Listen' || page == 'Playlists')
                    listening.button(
                      context,
                      tracks: {
                        for (final t in tracks)
                          if (t['kind'] == 'track' &&
                              t['audience'] == 'household')
                            t['id']: _title(t),
                      },
                      play: (id) async {
                        if (connect.remote || connect.moving) {
                          show('Choose Play here before starting a room.');
                          return;
                        }
                        final t = trackOf(id);
                        if (t != null) {
                          await playTracks([t], 0);
                        }
                      },
                    ),
                  if (page != 'Podcasts' &&
                      page != 'Radio' &&
                      (tracks.isNotEmpty || page != 'Listen'))
                    addMusic(),
                  _MusicMenu(
                    label: 'More options',
                    icon: Icons.more_horiz,
                    entries: [
                      ('Queue', Icons.queue_music, showQueue),
                      (
                        'Recently deleted playlists',
                        Icons.delete_outline,
                        () => run(() async {
                          if (await deletedItems(context, api, 'music') &&
                              active) {
                            await reload();
                          }
                        }),
                      ),
                      (
                        'Music settings',
                        Icons.settings_outlined,
                        () => run(settings),
                      ),
                      if (protected)
                        ('Lock Music', Icons.lock_outline, lockMusic),
                    ],
                  ),
                ],
                ...appActions(context),
              ],
            ),
            body: SafeArea(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: active && page != 'Radio'
                      ? LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [glow, base],
                          stops: const [0, .56],
                        )
                      : null,
                ),
                child: Material(
                  type: MaterialType.transparency,
                  child: Column(
                    children: [
                      if (active &&
                          fromDaily &&
                          current != null &&
                          playbackLease != null)
                        ListTile(
                          dense: true,
                          leading: Icon(Icons.timer_outlined, color: mint),
                          title: const Text('Daily · Focus music'),
                          subtitle: Text(
                            _title(current!),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          trailing: IconButton(
                            tooltip: 'Stop focus music',
                            icon: const Icon(Icons.stop_circle_outlined),
                            onPressed: () =>
                                run(() => stopAudio(preservePosition: true)),
                          ),
                        ),
                      if (windowsClient && active && loadingAudio)
                        const LinearProgressIndicator(minHeight: 2),
                      if (active && serviceWarning && playing)
                        ListTile(
                          leading: Icon(
                            Icons.headset_off_outlined,
                            color: coral,
                          ),
                          title: const Text('Background playback unavailable'),
                          subtitle: const Text(
                            'Keep Music open until Android starts its playback service.',
                          ),
                        ),
                      if (error != '')
                        ListTile(
                          title: Text(error, style: TextStyle(color: coral)),
                          trailing: IconButton(
                            icon: const Icon(Icons.close),
                            onPressed: () {
                              error = '';
                              redraw();
                            },
                          ),
                        ),
                      if (transfer != '') Text(transfer, style: muted),
                      if (active && downloadQueue.isNotEmpty) downloadStatus(),
                      if (active) ...[
                        if (expandingLibrary)
                          const LinearProgressIndicator(
                            minHeight: 2,
                            semanticsLabel: 'Syncing music library',
                          ),
                        Expanded(child: library()),
                        if (current != null) mini(),
                      ] else if (view == 'locked')
                        Expanded(
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                actionButton(
                                  'Unlock Music',
                                  Icons.lock_outline,
                                  () => run(unlock),
                                ),
                                TextButton(
                                  onPressed: () => run(pin),
                                  child: const Text(
                                    'Change PIN using account password',
                                  ),
                                ),
                              ],
                            ),
                          ),
                        )
                      else if (error.isEmpty)
                        Expanded(
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                const CircularProgressIndicator(),
                                gap(14),
                                Text(
                                  catalogCount > 0
                                      ? '$catalogCount items loaded'
                                      : 'Opening Music',
                                  style: muted,
                                ),
                              ],
                            ),
                          ),
                        )
                      else
                        TextButton(
                          onPressed: () => run(load),
                          child: const Text('Retry'),
                        ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        );
}
