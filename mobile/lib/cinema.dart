part of 'main.dart';

// A suspended tab retains only its in-memory authorization. The library
// is fetched again with the original grant, so revoked access fails closed.
class CinemaTabLease {
  int? _owner, _session;
  String _proof = '';
  DateTime? _until;
  void issue(int tab, int session, String proof, DateTime? until) {
    _owner = tab;
    _session = session;
    _proof = proof;
    _until = until;
  }

  Json? forTab(int tab, int session, DateTime now) {
    final until = _until;
    if (session != _session ||
        until == null ||
        !until.isAfter(now) ||
        _proof.isEmpty) {
      revoke();
      return null;
    }
    if (_owner != tab) return null;
    return {'grant': _proof, 'expiresAt': until.toUtc().toIso8601String()};
  }

  void revoke() {
    _owner = _session = null;
    _proof = '';
    _until = null;
  }
}

class CinemaApp extends StatefulWidget {
  final int tabId;
  const CinemaApp({
    this.tabId = -1,
    super.key,
    required this.api,
    this.visible = true,
    required this.exit,
    required this.logout,
    required this.clear,
  });
  final LedgerApi api;
  final bool visible;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  State<CinemaApp> createState() => _CinemaState();
}

class _CinemaState extends State<CinemaApp> with WidgetsBindingObserver {
  LedgerApi get api => widget.api;
  _CinemaPlayer? screen;
  _PlayerState? output;
  late final MediaConnect connect = createCinemaConnect();
  VideoPlayerController? stagedController;
  WeakReference<VideoPlayerController>? receivedPlayer, releasedPlayer;
  Json? stagedCinema, stagedRequest;
  bool restartCinema = false;
  final connectedCinema = ValueNotifier<int>(0);
  bool remoteDetails = false;
  final _tabViews = <int, VoidCallback>{};
  final _privateLease = CinemaTabLease();
  bool _switchingScope = false;

  void _switchLibrary() {
    // Invalidate async loads immediately. Clear overlays/controllers after the
    // frame, before requesting the other tab's library.
    final revision = ++generation;
    _switchingScope = true;
    expire?.cancel();
    debounce?.cancel();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!valid(revision)) return;
      clear(tabSwap: true);
      final secret = widget.visible
          ? _privateLease.forTab(
              widget.tabId,
              api.sessionRevision,
              DateTime.now(),
            )
          : null;
      _enteringPrivate = secret != null;
      redraw(() => view = 'checking');
      if (!widget.visible) return;
      unawaited(
        run(() async {
          final scope = generation;
          try {
            await load(secret: secret);
          } on ApiFailure catch (e) {
            if (!valid(scope)) return;
            if (secret == null || !const {403, 404, 423}.contains(e.code)) {
              rethrow;
            }
            _privateLease.revoke();
            _enteringPrivate = false;
            grant = '';
            expire?.cancel();
            await load();
          }
          if (valid(scope) && !private && view == 'library') {
            redraw(() => _tabViews.remove(widget.tabId)?.call());
            search.text = query;
          }
        }),
      );
    });
  }

  @override
  void didUpdateWidget(CinemaApp old) {
    super.didUpdateWidget(old);
    final switching = old.tabId != widget.tabId;
    final desktopChange =
        (old.tabId >= 0 || widget.tabId >= 0) &&
        (switching || old.visible != widget.visible);
    final restoring =
        desktopChange &&
        widget.visible &&
        _privateLease.forTab(
              widget.tabId,
              api.sessionRevision,
              DateTime.now(),
            ) !=
            null;
    if (desktopChange &&
        (_switchingScope ||
            private ||
            view == 'secret' ||
            view == 'checking' && !busy ||
            view == 'checking' && _enteringPrivate)) {
      _switchLibrary();
      return;
    }
    if (switching && !private && view == 'library') {
      final priorPage = page,
          priorFolder = folderId,
          priorSelected = selected,
          priorShelf = currentShelf,
          priorQuery = match.isEmpty ? query : '',
          priorCount = shelfCount,
          priorList = sourcePlaylist,
          priorDetails = remoteDetails;
      if (old.tabId >= 0) {
        _tabViews[old.tabId] = () {
          page = priorPage;
          folderId = priorFolder;
          selected = priorSelected;
          currentShelf = priorShelf;
          query = priorQuery;
          shelfCount = priorCount;
          sourcePlaylist = priorList;
          remoteDetails = priorDetails;
        };
        if (_tabViews.length > 32) _tabViews.remove(_tabViews.keys.first);
      }
      debounce?.cancel();
      page = 0;
      query = selected = match = folderId = '';
      sourcePlaylist = [];
      currentShelf = 'For you';
      shelfCount = 16;
      remoteDetails = false;
      if (!restoring) _tabViews.remove(widget.tabId)?.call();
      search.text = query;
    }
    if (restoring) {
      _switchLibrary();
      return;
    }
    if (widget.visible &&
        !private &&
        view == 'library' &&
        api.libraryJump?['app'] == 'cinema' &&
        !busy) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted &&
            widget.visible &&
            !private &&
            api.libraryJump?['app'] == 'cinema') {
          unawaited(run(reload));
        }
      });
    }
    final s = screen;
    if (old.visible == widget.visible || s == null) {
      return;
    }
    if (!windowsClient) {
      unawaited(
        SystemChrome.setPreferredOrientations(
          widget.visible
              ? const [
                  DeviceOrientation.landscapeLeft,
                  DeviceOrientation.landscapeRight,
                ]
              : const [],
        ),
      );
      if (!widget.visible) {
        unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge));
      }
    }
    screen = _CinemaPlayer(
      home: this,
      items: s.items,
      initial: s.initial,
      offline: s.offline,
      revision: s.revision,
    );
  }

  void dismissPlayer() {
    if (!mounted) {
      return;
    }
    if (!connect.remote) {
      connect.withdraw();
    }
    api.cinemaStrip.value = null;
    setState(() => screen = null);
  }

  int generation = 0, page = 0, feature = 0;
  int availableMinutes = 0;
  String currentShelf = 'For you';
  int shelfCount = 16;
  String grant = '',
      cinemaDevice = '',
      error = '',
      transfer = '',
      match = '',
      query = '',
      selected = '',
      view = 'checking';
  final pinControl = TextEditingController();
  final pinFocus = FocusNode(debugLabel: "Cinema PIN");
  String get userPin => pinControl.text;
  set userPin(String v) {
    pinControl.value = TextEditingValue(
      text: v,
      selection: TextSelection.collapsed(offset: v.length),
    );
  }

  Json access = {};
  List<Json> entries = [], privateCollections = [];
  int collectionRevision = 0, layoutVersion = 0;
  bool undoGrouping = false;
  Json cinemaOptions = {};
  String captionStore = '';
  Json captionEdits = {};
  bool syncingCaptions = false;
  final selectedSeasons = <String, int>{};
  final cinemaTypes = <String, String>{};
  String folderId = '';
  Timer? collectionTimer;
  bool checkingCollection = false;
  final keys = <String, Json>{};
  OfflineSelections selections = OfflineSelections();
  Set<String> saved = {};
  Map<String, int> partialDownloads = {};
  String downloading = '';
  int downloadRevision = 0;
  List<String> queue = [], sourcePlaylist = [];
  final search = TextEditingController();
  Timer? expire, debounce;
  bool busy = false, waiting = false, paused = false;
  int used = 0;
  bool renderEnabled = false, transfersEnabled = false;
  ({bool private, List<Json> files, String purpose, String? target})? staged;
  final Map<String, Future<Json>> catalogMatches = {};
  Set<String> privateFrames = {};
  final frameCache = <String, Future<Uint8List>>{};
  int framePolls = 0;
  void forgetFrames() {
    privateFrames.clear();
    frameCache.clear();
    framePolls = 0;
  }

  bool valid(int revision) => mounted && generation == revision;
  List<Json> get movies => entries
      .where((x) => x['state'] == 'ready' && x['purpose'] == 'video')
      .toList();
  bool get restricted => access['restricted'] == true;
  String? roomInvite;
  bool get private => grant.isNotEmpty;
  bool get allowed => !restricted && access['age'] == 18;
  void redraw(VoidCallback fn) {
    if (mounted) {
      setState(fn);
    }
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    collectionTimer = Timer.periodic(
      const Duration(seconds: 10),
      (_) => unawaited(checkCollections()),
    );
    unawaited(
      run(() async {
        if (mounted && view == 'checking') {
          await load(startup: true);
        }
      }),
    );
  }

  int _lastDownloadCheck = 0, _downloadCursor = 0;
  Future<void> checkCollections() async {
    if (mounted &&
        captionEdits.isNotEmpty &&
        view == 'library' &&
        !private &&
        !api.offlineStart &&
        !api.obscured.value) {
      unawaited(syncCaptionEdits());
    }
    if (!mounted ||
        checkingCollection ||
        (!transfersEnabled && !private && saved.isEmpty) ||
        busy ||
        view != 'library' ||
        waiting ||
        ModalRoute.of(context)?.isCurrent != true ||
        WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    final revision = generation;
    checkingCollection = true;
    try {
      if (private &&
          widget.visible &&
          screen == null &&
          framePolls < 36 &&
          entries.any(
            (x) =>
                x['purpose'] == 'video' &&
                x['state'] == 'ready' &&
                !privateFrames.contains(x['id']) &&
                x['metadata']['poster'] == null &&
                x['metadata']['backdrop'] == null,
          )) {
        framePolls++;
        final frames = await call('thumbnail');
        if (!valid(revision) || !private || view != 'library') {
          return;
        }
        final ready = Set<String>.from(frames['thumbnails'] ?? []);
        if (ready.difference(privateFrames).isNotEmpty) {
          redraw(() {
            privateFrames = ready;
            framePolls = 0;
          });
        }
      }
      if (!private &&
          widget.visible &&
          !api.offlineStart &&
          !api.obscured.value &&
          saved.isNotEmpty &&
          screen == null &&
          valid(revision)) {
        final now = DateTime.now().millisecondsSinceEpoch;
        if (now - _lastDownloadCheck > 60000) {
          _lastDownloadCheck = now;
          final offline = movies.where((e) => saved.contains(e['id'])).toList();
          if (_downloadCursor >= offline.length) _downloadCursor = 0;
          final batch = offline.skip(_downloadCursor).take(128).toList();
          _downloadCursor += batch.length;
          if (batch.isNotEmpty) {
            final reply = await call('library', {
              'operation': 'offline-revisions',
              'offlineIDs': [for (final m in batch) m['id']],
            });
            if (!valid(revision) ||
                private ||
                !widget.visible ||
                screen != null ||
                busy ||
                api.obscured.value) {
              return;
            }
            final versions = reply['versions'];
            if (versions is Json &&
                batch.any((m) => versions[m['id']] != m['version'])) {
              await reload();
              return;
            }
          }
        }
      }
      if (!transfersEnabled || !valid(revision)) {
        return;
      }
      final result = await call('transfers', {
        'transfer': {'action': 'changes'},
      });
      if (valid(revision) &&
          !busy &&
          view == 'library' &&
          result['revision'] != null &&
          result['revision'] != collectionRevision) {
        await reload();
      }
    } on ApiFailure catch (e) {
      if (valid(revision) && [401, 423].contains(e.code)) {
        lock();
      }
    } finally {
      checkingCollection = false;
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState phase) {
    if (phase == AppLifecycleState.detached && mounted) {
      clear();
      redraw(() => view = 'checking');
    }
    if (phase == AppLifecycleState.resumed && view == 'checking' && !busy) {
      unawaited(run(load));
    }
  }

  @override
  void dispose() {
    connect.withdraw();
    connect.clear();
    unawaited(output?.progressive?.close());
    connectedCinema.dispose();
    generation++;
    collectionTimer?.cancel();
    expire?.cancel();
    debounce?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    search.dispose();
    pinFocus.dispose();
    pinControl.dispose();
    keys.clear();
    catalogMatches.clear();
    forgetFrames();
    unawaited(_media.invokeMethod<void>('lock').catchError((_) {}));
    unawaited(_media.invokeMethod<void>('forget').catchError((_) {}));
    unawaited(api.cinema('lock').then<void>((_) {}).catchError((_) {}));
    super.dispose();
  }

  bool _enteringPrivate = false;
  void clear({bool tabSwap = false}) {
    _switchingScope = _enteringPrivate = remoteDetails = false;
    if (!tabSwap) {
      _privateLease.revoke();
      _tabViews.clear();
    }
    connect.withdraw();
    connect.clear();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        connectedCinema.value++;
      }
    });
    stagedRequest = null;
    unawaited(output?.progressive?.close());
    output = null;
    screen = null;
    api.cinemaStrip.value = null;
    generation++;
    if (!waiting) {
      staged = null;
      unawaited(_media.invokeMethod<void>('forget').catchError((_) {}));
    }
    if (private) {
      PaintingBinding.instance.imageCache.clear();
      PaintingBinding.instance.imageCache.clearLiveImages();
    }
    expire?.cancel();
    debounce?.cancel();
    if (widget.visible && !tabSwap) {
      widget.clear?.call();
    }
    search.clear();
    pinControl.clear();
    query = match = selected = grant = userPin = error = transfer = '';
    entries = [];
    privateCollections = [];
    cinemaOptions = {};
    captionStore = '';
    captionEdits = {};
    syncingCaptions = false;
    selectedSeasons.clear();
    cinemaTypes.clear();
    folderId = '';
    collectionRevision = 0;
    undoGrouping = false;
    selections = OfflineSelections();
    saved = {};
    partialDownloads = {};
    downloading = '';
    downloadRevision++;
    keys.clear();
    catalogMatches.clear();
    forgetFrames();
    queue = [];
    sourcePlaylist = [];
    feature = page = used = availableMinutes = 0;
    currentShelf = 'For you';
    shelfCount = 16;
    busy = false;
    paused = true;
    unawaited(_media.invokeMethod<void>('lock').catchError((_) {}));
  }

  void lock() {
    if (!mounted) {
      return;
    }
    clear();
    redraw(() => view = 'checking');
    final revision = generation;
    unawaited(
      run(() async {
        await api.cinema('lock');
        if (valid(revision)) {
          await load();
        }
      }),
    );
  }

  Future<void> leave() async {
    if (private) {
      clear();
      redraw(() => view = 'checking');
      await run(() async {
        await api.cinema('leave');
        if (mounted && view == 'checking') {
          await load();
        }
      });
    } else {
      lock();
      await widget.exit();
    }
  }

  Future<Json> call(String action, [Json body = const {}]) =>
      api.cinema(action, body: body, grant: grant);
  Future<void> run(Future<void> Function() task) async {
    if (busy || !mounted) {
      return;
    }
    final revision = generation;
    redraw(() {
      busy = true;
      paused = false;
      error = '';
    });
    try {
      await task();
    } catch (e) {
      if (!valid(revision)) {
        return;
      }
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && e.code == 423) {
        if (view == 'checking') {
          redraw(() => view = 'pin');
          return;
        }
        lock();
        return;
      }
      redraw(() => error = reason(e));
    } finally {
      if (valid(revision)) {
        redraw(() {
          busy = false;
          transfer = '';
          downloading = '';
        });
      }
    }
  }

  Future<void> rememberVideos() async {
    if (private ||
        access['pinEnabled'] != false ||
        api.offlineStart ||
        view != 'library' ||
        !mounted) {
      return;
    }
    await api.saveShelf('cinema', access, {
      'items': [
        for (final x in movies)
          if (saved.contains(x['id'])) x,
      ],
      'keys': {
        for (final id in saved)
          if (keys[id] != null) id: keys[id],
      },
      'device': cinemaDevice,
      'used': used,
      'options': cinemaOptions,
    });
  }

  Future<void> load({Json? secret, bool startup = false}) async {
    final revision = generation;
    final data = startup
        ? await api.enterLibrary(
            'cinema',
            () => api.cinema('access'),
            keepFinance: !widget.visible || alongsideFinance(context),
          )
        : await api.cinema('access');
    if (!valid(revision)) {
      return;
    }
    access = data;
    final local = data.remove('localIndex') as Json?;
    if (local != null) {
      page = 4;
      expire?.cancel();
      expire = Timer(
        DateTime.parse(data['sessionUntil']).difference(DateTime.now()),
        lock,
      );
      for (final e in (local['keys'] as Json).entries) {
        if (e.value['until'] > DateTime.now().millisecondsSinceEpoch) {
          keys[e.key] = e.value;
        }
      }
      await reload(local: local);
      return;
    }
    if (secret == null &&
        data['pinEnabled'] != true &&
        data['locked'] != true) {
      page = api.lastSection('cinema', 0);
    }
    if (data['locked'] == true) {
      _privateLease.revoke();
      _enteringPrivate = false;
      redraw(() => view = 'pin');
      return;
    }
    final expiry = DateTime.tryParse(
      secret?['expiresAt'] ?? data['expiresAt'] ?? '',
    );
    expire?.cancel();
    if (expiry != null) {
      final duration = expiry.difference(DateTime.now());
      if (duration <= Duration.zero) {
        lock();
        return;
      }
      expire = Timer(duration, lock);
    }
    grant = secret?['grant'] ?? '';
    if (private) {
      _privateLease.issue(widget.tabId, api.sessionRevision, grant, expiry);
    }
    _enteringPrivate = false;
    await reload();
    if (valid(revision) && canConnectCinema) {
      connect.start();
    }
  }

  Future<void> reload({Json? local}) async {
    final revision = generation;
    final all = <Json>[];
    String cursor = '';
    Json data = {};
    do {
      data = local ?? await call('library', {'cursor': cursor});
      if (!valid(revision)) {
        return;
      }
      cursor = data['nextCursor'] ?? '';
      all.addAll(rows(data['items']));
    } while (cursor.isNotEmpty);
    all.sort((a, b) => (b['created'] as String).compareTo(a['created']));
    Json? resume;
    final cleaned = await restoreCaptionEdits(data, all, revision);
    if (!valid(revision)) {
      return;
    }
    redraw(() {
      cinemaDevice = data['device'];
      used = data['used'];
      renderEnabled = data['renderEnabled'] == true;
      transfersEnabled = data['transfersEnabled'] == true;
      entries = all;
      privateFrames = Set<String>.from(data['thumbnails'] ?? []);
      frameCache.removeWhere((id, _) => !privateFrames.contains(id));
      framePolls = 0;
      privateCollections = cinemaFolders(
        movies,
        rows(data['shelves'] ?? data['collections'] ?? []),
      );
      cinemaOptions = data['options'] ?? <String, dynamic>{};
      layoutVersion = data['layoutVersion'] ?? 0;
      undoGrouping = data['undoGrouping'] == true;
      cinemaTypes.clear();
      for (final g in privateCollections) {
        if (g['type'] != null) {
          for (final id in g['items']) {
            if (cinemaTypes[id] != 'Personal videos') {
              cinemaTypes[id] = g['type'];
            }
          }
        }
      }
      final active = privateCollections
          .where(
            (g) =>
                g['id'] == folderId || g['sources']?.contains(folderId) == true,
          )
          .firstOrNull;
      folderId = active?['id'] ?? '';
      if (!private && api.libraryJump?['app'] == 'cinema') {
        final id = api.libraryJump!['id'];
        if (local == null &&
            api.libraryJump?['kind'] == 'continue' &&
            allowed &&
            access['pinEnabled'] == false) {
          resume = movies.where((x) => x['id'] == id).firstOrNull;
          final point = api.libraryJump?['position'];
          if (resume != null && point is num && point >= 0) {
            resume = {
              ...resume!,
              'progress': {
                ...?resume!['progress'] as Json?,
                'position': point,
                'watched': false,
              },
            };
          }
          if (resume != null && api.libraryJump?['room'] is String) {
            roomInvite = api.libraryJump!['room'];
          }
        }
        api.libraryJump = null;
        final folder = privateCollections
            .where((g) => g['id'] == id || (g['items'] as List).contains(id))
            .firstOrNull;
        selected = '';
        if (folder != null) {
          page = 2;
          folderId = folder['id'];
        } else if (id is String) {
          selected = id;
        }
      }
      collectionRevision = data['collectionRevision'] ?? 0;
      view = 'library';
      if (!all.any((x) => x['id'] == selected)) {
        selected = '';
      }
    });
    if (cleaned) {
      unawaited(persistCaptions().catchError((_) {}));
    }
    if (local == null) {
      unawaited(syncCaptionEdits());
    }
    unawaited(
      refreshDownloads(revision, localOnly: local != null).catchError((_) {}),
    );
    if (resume != null && valid(revision)) {
      await play(resume!);
    }
  }

  void searchFor(String value) {
    debounce?.cancel();
    redraw(() {
      query = value;
      match = '';
    });
    if (!allowed || private || value.length < 6) {
      return;
    }
    final revision = generation;
    debounce = Timer(const Duration(milliseconds: 250), () async {
      try {
        final result = await call('challenge', {'sequence': value});
        if (valid(revision) && query == value && result['match'] == true) {
          redraw(() => match = value);
        }
      } catch (_) {
        /* A normal search still works locally. */
      }
    });
  }

  Future<void> unlock() async {
    final hidden = view == 'secret';
    final revision = generation;
    final pin = userPin;
    if (windowsClient) {
      pinFocus.requestFocus();
    }
    redraw(() => userPin = '');
    final next = await call(hidden ? 'enter' : 'unlock', {
      'pin': pin,
      if (hidden) 'sequence': query,
    });
    if (!valid(revision)) {
      return;
    }
    search.clear();
    query = match = selected = '';
    catalogMatches.clear();
    forgetFrames();
    entries = [];
    selections = OfflineSelections();
    saved = {};
    partialDownloads = {};
    downloading = '';
    downloadRevision++;
    queue = [];
    sourcePlaylist = [];
    keys.clear();
    _enteringPrivate = hidden;
    redraw(() => view = 'checking');
    await load(secret: hidden ? next : null);
  }

  Widget keypad() {
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 370),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Icon(Icons.lock_outline, color: amber, size: 35),
              gap(),
              Text(
                view == 'secret' ? 'Enter hidden library' : 'Cinema is locked',
                style: headline,
                textAlign: TextAlign.center,
              ),
              gap(),
              TextField(
                controller: pinControl,
                autofocus: windowsClient,
                focusNode: pinFocus,
                textInputAction: TextInputAction.done,
                obscureText: true,
                autofillHints: const [AutofillHints.password],
                keyboardType: TextInputType.number,
                autocorrect: false,
                enableSuggestions: false,
                enableIMEPersonalizedLearning: false,
                textAlign: TextAlign.center,
                inputFormatters: [
                  FilteringTextInputFormatter.digitsOnly,
                  LengthLimitingTextInputFormatter(12),
                ],
                decoration: const InputDecoration(labelText: 'Cinema PIN'),
                onChanged: (_) => redraw(() {}),
                onSubmitted: (_) {
                  if (!busy && userPin.length >= 6) {
                    unawaited(run(unlock));
                  }
                },
              ),
              if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
              gap(),
              GridView.count(
                crossAxisCount: 3,
                childAspectRatio: 1.7,
                shrinkWrap: true,
                physics: const NeverScrollableScrollPhysics(),
                children: [
                  for (final key in [
                    '1',
                    '2',
                    '3',
                    '4',
                    '5',
                    '6',
                    '7',
                    '8',
                    '9',
                    'Clear',
                    '0',
                    'Delete',
                  ])
                    TextButton(
                      onPressed: busy
                          ? null
                          : () => redraw(() {
                              if (windowsClient) {
                                pinFocus.requestFocus();
                              }
                              if (key == 'Clear') {
                                userPin = '';
                              } else if (key == 'Delete') {
                                if (userPin.isNotEmpty) {
                                  userPin = userPin.substring(
                                    0,
                                    userPin.length - 1,
                                  );
                                }
                              } else if (userPin.length < 12) {
                                userPin += key;
                              }
                            }),
                      child: key == 'Delete'
                          ? const Icon(
                              Icons.backspace_outlined,
                              semanticLabel: 'Delete digit',
                            )
                          : Text(key, style: heading),
                    ),
                ],
              ),
              gap(),
              actionButton(
                'Unlock',
                Icons.lock_open,
                busy || userPin.length < 6 ? null : () => run(unlock),
              ),
              if (view == 'pin')
                TextButton(
                  onPressed: busy ? null : () => securityForm('pin'),
                  child: const Text('Reset Cinema PIN'),
                ),
              if (view == 'secret')
                TextButton(
                  onPressed: busy
                      ? null
                      : () {
                          search.clear();
                          redraw(() {
                            query = match = error = userPin = '';
                            view = 'library';
                          });
                        },
                  child: const Text('Cancel'),
                ),
            ],
          ),
        ),
      ),
    );
  }

  Future<Json?> fields(
    String title,
    Json data,
    List<Widget> Function(Json, VoidCallback) content, {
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
                ...content(data, () => set(() {})),
                gap(),
                actionButton(button, Icons.check, () {
                  if (key.currentState!.validate()) {
                    Navigator.pop(ctx, data);
                  }
                }),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Future<void> securityForm(String mode) async {
    final revision = generation;
    final hidden = mode != 'pin';
    final choice = OptionalPinFields();
    final payload = await fields(
      hidden ? 'Personal access' : 'Cinema PIN',
      {},
      (f, rebuild) => [
        Text(
          hidden
              ? 'Choose a separate PIN and exact search sequence. Store the recovery key safely. No reset is possible without it. An operator with server keys can read this content.'
              : 'A Cinema PIN is separate from the device lock.',
          style: muted,
        ),
        gap(),
        if (hidden) input(f, 'sequence', 'Search sequence', secret: true),
        if (mode == 'recover')
          input(f, 'recovery', 'Recovery key', secret: true),
        ...choice.fields(
          f,
          rebuild,
          enabled: !hidden && access['pinEnabled'] == true,
        ),
        input(f, 'currentPassword', 'Current password', secret: true),
        input(
          f,
          'code',
          'Authenticator or recovery code if enabled',
          secret: true,
          optional: true,
        ),
      ],
    );
    if (payload == null || !valid(revision)) {
      return;
    }
    await run(() async {
      final result = await call(mode, choice.payload(payload));
      if (!valid(revision) || !mounted) {
        return;
      }
      if (result['recovery'] != null) {
        await showDialog<void>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('Save this recovery key'),
            content: SelectableText(result['recovery']),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('I saved it'),
              ),
            ],
          ),
        );
      } else {
        await load();
      }
    });
  }

  Widget libraryHealth() {
    final groups = <String, List<(String, String)>>{};
    void add(String reason, String name, String id) =>
        (groups[reason] ??= []).add((name, id));
    final seen = <String>{};
    for (final x in movies) {
      final String name = x['metadata']['title'], id = x['id'];
      if ((x['metadata']['captions'] as List?)?.isNotEmpty != true) {
        add('No subtitles', name, id);
      }
      if (x['findings']?['issue'] != null) {
        add(x['findings']['issue'], name, id);
      }
      if (x['findings']?['suggestions'] != null) {
        add('Review subtitle timing', name, id);
      }
      final String sum = x['checksum'] ?? '';
      if (sum.isNotEmpty && !seen.add(sum)) {
        add('Duplicate file', name, id);
      }
      if (x['received'] != null && x['received'] < x['size']) {
        add('Incomplete file', name, id);
      }
    }
    for (final group in privateCollections) {
      if (![
        'Series',
        'Miniseries',
        'Anime',
        'Documentary series',
      ].contains(group['type'])) {
        continue;
      }
      final last = <int, int>{};
      for (final id in group['items']) {
        final slot = group['slots']?[id];
        final int season = slot?['season'] ?? 0, ep = slot?['episode'] ?? 0;
        if (ep <= 0 || slot?['estimate'] == true) {
          add('Review episode grouping', group['name'], id);
          continue;
        }
        final n = last[season] ?? 0;
        if (ep <= n) {
          add('Review episode order', "${group['name']} · S$season E$ep", id);
        }
        if (ep > n + 1) {
          add(
            'Possible episode gaps',
            "${group['name']} · S$season before E$ep",
            id,
          );
        }
        last[season] = ep;
      }
    }
    return ExpansionTile(
      leading: const Icon(Icons.monitor_heart_outlined),
      title: const Text('Library health'),
      subtitle: Text(
        '${movies.length} titles · ${movies.where((x) => x["findings"] != null).length} media samples checked',
      ),
      children: [
        if (groups.isEmpty)
          const ListTile(title: Text('No issues found so far.')),
        for (final entry in groups.entries)
          ExpansionTile(
            title: Text('${entry.key} · ${entry.value.length}'),
            children: [
              for (final pair in entry.value)
                ListTile(
                  title: Text(pair.$1),
                  onTap: () => redraw(() {
                    view = 'library';
                    selected = pair.$2;
                    folderId = '';
                  }),
                ),
            ],
          ),
      ],
    );
  }

  Widget settings() => ListView(
    padding: const EdgeInsets.all(16),
    children: [
      libraryHealth(),
      if (!private)
        ListTile(
          leading: const Icon(Icons.delete_outline),
          title: const Text('Recently deleted collections'),
          onTap: () => run(() async {
            final lease = generation;
            if (await deletedItems(context, api, 'cinema') &&
                valid(lease) &&
                !private) {
              await reload();
            }
          }),
        ),
      if (allowed)
        ExpansionTile(
          title: const Text('Personal privacy'),
          children: [
            ListTile(
              title: const Text('Set up access'),
              onTap: () => securityForm('create'),
            ),
            ListTile(
              title: const Text('Use recovery key'),
              onTap: () => securityForm('recover'),
            ),
          ],
        ),
      if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
      actionButton('Done', Icons.check, () => redraw(() => view = 'library')),
    ],
  );
  void selectSection(int index) {
    if (view != 'library' && view != 'settings') {
      return;
    }
    FocusManager.instance.primaryFocus?.unfocus();
    debounce?.cancel();
    search.clear();
    redraw(() {
      page = index;
      view = 'library';
      selected = folderId = query = match = '';
      sourcePlaylist = [];
    });
    if (!private && access['pinEnabled'] != true) {
      api.rememberSection('cinema', index);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_switchingScope) {
      return const Center(child: CircularProgressIndicator());
    }
    if (screen != null) {
      return PopScope(canPop: false, child: screen!);
    }
    if (!widget.visible) {
      return const SizedBox.shrink();
    }
    final item = entries.where((x) => x['id'] == selected).firstOrNull;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop ||
            !mounted ||
            !widget.visible ||
            !workspaceActive(context)) {
          return;
        }
        if (selected.isNotEmpty || view == 'settings') {
          redraw(() {
            selected = '';
            view = 'library';
          });
        } else if (view == 'library' && folderId.isNotEmpty) {
          redraw(() => folderId = '');
        } else if (view == 'library' && query.isNotEmpty) {
          search.clear();
          searchFor('');
        }
      },
      child: workspacePage(
        workspace: 'cinema',
        reading: view != 'library',
        desktopTitle: private
            ? 'Hidden library'
            : view == 'settings'
            ? 'Settings'
            : view == 'library'
            ? null
            : '',
        dropTarget: private ? 'Hidden Cinema' : 'Cinema',
        dropExtensions: const {
          'mp4',
          'm4v',
          'mkv',
          'webm',
          'mov',
          'avi',
          'torrent',
        },
        onDrop:
            view == 'library' && allowed && !waiting && !busy && staged == null
            ? (files) async {
                final torrents = files
                    .where((f) => f.extension?.toLowerCase() == 'torrent')
                    .length;
                if (torrents != 0 && torrents != files.length) {
                  throw const ApiFailure(
                    'Drop videos and torrents separately.',
                  );
                }
                await chooseFiles(
                  purpose: torrents > 0 ? 'torrent' : 'video',
                  dropped: files,
                );
              }
            : null,
        appBar: AppBar(
          bottom: appUpdate(context),
          automaticallyImplyLeading: false,
          leading: selected.isEmpty && folderId.isEmpty && view != 'settings'
              ? null
              : IconButton(
                  icon: const Icon(Icons.arrow_back),
                  tooltip: 'Back',
                  onPressed: () {
                    if (folderId.isNotEmpty &&
                        selected.isEmpty &&
                        view == 'library') {
                      redraw(() => folderId = '');
                    } else if (selected.isNotEmpty || view == 'settings') {
                      redraw(() {
                        selected = '';
                        view = 'library';
                      });
                    } else {
                      unawaited(leave());
                    }
                  },
                ),
          title: LayoutBuilder(
            builder: (context, bounds) => Row(
              children: [
                if (bounds.maxWidth >= 138) ...[
                  appIcon('cinema', size: 31),
                  gapX(10),
                ],
                Expanded(
                  child: Text(
                    private ? 'Hidden library' : _t('Cinema'),
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              ],
            ),
          ),
          actions: [
            if (view == 'library' && !private)
              IconButton(
                icon: const Icon(Icons.settings_outlined),
                tooltip: 'Cinema settings',
                onPressed: () => redraw(() => view = 'settings'),
              ),
            if (view == 'library' && (private || access['pinEnabled'] == true))
              IconButton(
                icon: const Icon(Icons.lock_outline),
                tooltip: private ? 'Exit' : 'Lock Cinema',
                onPressed: private ? leave : lock,
              ),
            ...appActions(context),
          ],
        ),
        body: SafeArea(
          child: switch (view) {
            'pin' || 'secret' => keypad(),
            'settings' => settings(),
            'library' => Column(
              children: [
                if (canConnectCinema)
                  ConstrainedBox(
                    constraints: BoxConstraints(
                      maxHeight: MediaQuery.sizeOf(context).height * .48,
                    ),
                    child: SingleChildScrollView(
                      primary: false,
                      child: remoteCinema(),
                    ),
                  ),
                Expanded(child: item != null ? details(item) : library()),
              ],
            ),
            _ => Center(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (error.isNotEmpty)
                      Text(error, style: TextStyle(color: coral)),
                    if (busy || error.isEmpty)
                      const CircularProgressIndicator()
                    else
                      actionButton('Retry', Icons.refresh, () => run(load)),
                  ],
                ),
              ),
            ),
          },
        ),
        bottomNavigationBar: appDock(
          widget.exit,
          view != 'library' && view != 'settings'
              ? null
              : NavigationBar(
                  height: 66,
                  selectedIndex: page,
                  onDestinationSelected: selectSection,
                  labelBehavior:
                      NavigationDestinationLabelBehavior.onlyShowSelected,
                  destinations: const [
                    NavigationDestination(
                      icon: Icon(Icons.home_outlined),
                      label: 'Discover',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.movie_outlined),
                      label: 'Library',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.folder_outlined),
                      label: 'Collections',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.bookmark_outline),
                      label: 'Watchlist',
                    ),
                    NavigationDestination(
                      icon: Icon(Icons.download_outlined),
                      label: 'Downloads',
                    ),
                  ],
                ),
        ),
      ),
    );
  }
}
