part of 'hobbies.dart';

final _practiceGestures = <Factory<OneSequenceGestureRecognizer>>{
  Factory<EagerGestureRecognizer>(EagerGestureRecognizer.new),
};

class _Practice extends StatefulWidget {
  const _Practice({
    super.key,
    required this.room,
    required this.visible,
    required this.page,
    required this.log,
    required this.progress,
  });
  final _HobbiesState room;
  final bool visible;
  final String page;
  final List<Json> log;
  final Json progress;
  @override
  State<_Practice> createState() => _PracticeState();
}

class _PracticeState extends State<_Practice> {
  late final WebViewController web;
  edge.WebviewController? desktop;
  static Future<void>? environment;
  Timer? watchdog;
  bool initialized = false;
  Future<void> script(String source) async {
    if (!live) return;
    if (!windowsClient) {
      await web.runJavaScript(source);
      return;
    }
    final view = desktop;
    if (view != null) await view.executeScript(source);
  }

  Future<void> setupWindows() async {
    try {
      final root = await getApplicationSupportDirectory();
      await (environment ??= edge.WebviewController.initializeEnvironment(
        userDataPath: '${root.path}/PracticeWebView',
      ));
      if (!live) return;
      final view = desktop = edge.WebviewController();
      await view.initialize();
      if (!live) return;
      await view.setDevToolsEnabled(false);
      await view.setPopupWindowPolicy(edge.WebviewPopupWindowPolicy.deny);
      await view.setDefaultContextMenusEnabled(false);
      await view.setBackgroundColor(const Color(0xff0c141d));
      final assets = await Future.wait([
        for (final file in ['arena.css', 'morse.js', 'arena.js'])
          rootBundle.loadString('assets/hobbies/$file'),
      ]);
      if (!live) return;
      // Only this inline, CSP-constrained document can address the private practice bridge.
      final nonce = base64Url.encode(
        List.generate(24, (_) => math.Random.secure().nextInt(256)),
      );
      view.webMessage.listen((message) {
        if (live &&
            message is Map &&
            message['nonce'] == nonce &&
            message['body'] is String) {
          unawaited(receive(message['body']));
        }
      });
      setState(() => initialized = true);
      await view.loadStringContent(
        '''<!doctype html><html lang="en"><head><meta charset="utf-8">
      <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-$nonce'; style-src 'unsafe-inline'; img-src data:; media-src blob:; base-uri 'none'; form-action 'none'">
      <style>${assets[0]}
      body{background:#0c141d;color:#eff6ef;margin:0 auto;max-width:1260px;padding:clamp(14px,2.5vw,32px);font-family:'Segoe UI',sans-serif; color-scheme:dark}
      body:has(#practice.morse-chat){padding:0} button{cursor:pointer}
      </style></head><body><div id="practice"></div>
      <script nonce="$nonce">window.LifePractice={postMessage:body=>window.chrome.webview.postMessage({nonce:'$nonce',body})};</script>
      ${assets.skip(1).map((s) => '<script nonce="$nonce">$s</script>').join()}
      </body></html>''',
      );
      watchdog = Timer(const Duration(seconds: 15), () {
        if (live && !ready) setState(() => failed = true);
      });
    } catch (_) {
      if (mounted) setState(() => failed = true);
    }
  }

  bool ready = false, failed = false;
  WebSocket? wire;
  int generation = 0;
  void openChat() {
    final target = room.widget.api.wireOpen;
    if (!ready || !live || !widget.visible || target.value.isEmpty) {
      return;
    }
    final key = target.value;
    target.value = '';
    unawaited(script('window.arena.wire.launch(${jsonEncode(key)})'));
  }

  void closeWire() {
    generation++;
    final previous = wire;
    wire = null;
    if (previous != null) {
      unawaited(previous.close().then<void>((_) {}).catchError((_) {}));
    }
  }

  Future<void> wireEvent(int stamp, Json x) async {
    if (!live || !ready || !widget.visible || stamp != generation) {
      return;
    }
    try {
      await script('window.arena.wire.receive(${jsonEncode(x)})');
    } catch (_) {}
  }

  Future<void> startWire() async {
    closeWire();
    final stamp = generation;
    final api = room.widget.api;
    final key = api.token;
    if (!live ||
        !widget.visible ||
        key.isEmpty ||
        !api.origin.startsWith('https://')) {
      return;
    }
    try {
      final url = Uri.parse(api.origin)
          .replace(scheme: 'wss', path: '/api/v1/hobbies/wire');
      final socket = await WebSocket.connect(
        url.toString(),
        headers: {'Authorization': 'Bearer $key'},
      ).timeout(const Duration(seconds: 15));
      if (!live || !widget.visible || generation != stamp || api.token != key) {
        await socket.close();
        return;
      }
      wire = socket;
      socket.listen(
        (input) {
          if (input is String && api.token == key) {
            final x = jsonDecode(input) as Json;
            if (x['event'] == 'ping') {
              socket.add('{"op":"pong"}');
              return;
            }
            unawaited(wireEvent(stamp, x));
          }
        },
        onError: (_) {
          unawaited(wireEvent(stamp, {'event': 'offline'}));
        },
        onDone: () {
          unawaited(wireEvent(stamp, {'event': 'offline'}));
        },
        cancelOnError: true,
      );
    } catch (_) {
      await wireEvent(stamp, {'event': 'offline'});
    }
  }

  void visibility() {
    if (!ready) {
      return;
    }
    if (!widget.visible) {
      closeWire();
    }
    unawaited(
      morseAlerts
          .invokeMethod<void>(
            'visible',
            widget.visible && _tabs.contains(widget.page),
          )
          .catchError((_) {}),
    );
    unawaited(script('window.arena.wire.focus(${widget.visible})'));
    if (widget.visible) {
      openChat();
    }
  }

  @override
  void dispose() {
    watchdog?.cancel();
    unawaited(desktop?.dispose());
    room.widget.api.wireOpen.removeListener(openChat);
    closeWire();
    unawaited(
      morseAlerts.invokeMethod<void>('visible', false).catchError((_) {}),
    );
    super.dispose();
  }

  _HobbiesState get room => widget.room;
  bool get live => mounted && room.active;
  @override
  void initState() {
    super.initState();
    room.widget.api.wireOpen.addListener(openChat);
    if (windowsClient) {
      unawaited(setupWindows());
      return;
    }
    web = WebViewController();
    unawaited(setup());
  }

  Future<void> setup() async {
    try {
      await web.setBackgroundColor(const Color(0xff0c141d));
      await web.setJavaScriptMode(JavaScriptMode.unrestricted);
      await web.setNavigationDelegate(
        NavigationDelegate(
          onNavigationRequest: (r) => r.isMainFrame && r.url == 'file:///android_asset/flutter_assets/assets/hobbies/arena.html'
              ? NavigationDecision.navigate
              : NavigationDecision.prevent,
        ),
      );
      await web.addJavaScriptChannel(
        'LifePractice',
        onMessageReceived: (msg) => unawaited(receive(msg.message)),
      );
      if (live) {
        await web.loadFlutterAsset('assets/hobbies/arena.html');
      }
    } catch (_) {
      if (mounted) {
        setState(() => failed = true);
      }
    }
  }

  @override
  void didUpdateWidget(_Practice old) {
    super.didUpdateWidget(old);
    if (!ready) {
      return;
    }
    if (widget.visible && room.widget.api.libraryJump != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && widget.visible) unawaited(openActivity());
      });
    }
    if (widget.visible != old.visible || widget.page != old.page) {
      visibility();
    }
    if (widget.page != old.page) {
      unawaited(go());
    }
    if (widget.log != old.log || widget.progress != old.progress) {
      unawaited(update());
    }
  }

  void back() {
    if (ready && live) unawaited(script('window.arena.back()'));
  }

  Future<void> openActivity() async {
    if (!ready || !live) return;
    final jump = room.widget.api.libraryJump;
    if (jump?['app'] == 'hobbies' && jump?['kind'] == 'game') {
      room.widget.api.libraryJump = null;
      await script('window.arena.resume(${jsonEncode(jump?['id'])})');
    }
  }

  Future<void> go() async {
    if (!ready || !live) return;
    await script(
      'window.arena.go(${jsonEncode(_tabs.contains(widget.page) ? widget.page : '')})',
    );
  }

  Future<void> update() => script(
    'window.arena.update(${jsonEncode(widget.log)},${jsonEncode(widget.progress)})',
  );
  Future<void> receive(String source) async {
    if (!live || source.length > 400000) {
      return;
    }
    final msg = jsonDecode(source) as Json;
    final type = msg['type'], id = msg['id'];
    final x = (msg['body'] as Json?) ?? {};
    Json out = {};
    bool error = false;
    try {
      if (type == 'ready') {
        if (ready) {
          return;
        }
        if (Platform.isWindows) {
          await script(await rootBundle.loadString('assets/hobbies/flags.js'));
        }
        await script(
          "window.arena=window.startPractice(document.getElementById('practice'),${jsonEncode(room.data)})",
        );
        if (!live) {
          return;
        }
        watchdog?.cancel();
        ready = true;
        await go();
        await update();
        await openActivity();
        visibility();
        return;
      }
      if (id is! int) {
        return;
      }
      switch (type) {
        case 'wireOpen':
          unawaited(startWire());
        case 'wireSend':
          if (wire == null || !widget.visible) {
            throw StateError('Disconnected');
          }
          wire!.add(jsonEncode(x));
        case 'wireClose':
          closeWire();
        case 'wireUnread':
          room.widget.api.wireUnread.value = x['count'] as int;
        case 'wireOptions':
          final action = x['action'] as String;
          if (![
            'status',
            'settings',
            'indicator',
            'enable',
            'disable',
          ].contains(action)) {
            return;
          }
          out = await room.widget.api.morseOptions(action);
        case 'activity':
          if (x['name'] is String && live && room.active) {
            room.widget.api.rememberActivity('hobbies', x['name'], {
              'kind': 'game',
            });
          }
        case 'arena':
          out = await room.call('arena', x);
        case 'immersive':
          if (widget.visible && _tabs.contains(room.tab)) {
            room.setImmersive(x['active'] == true);
          }
        case 'record':
          room.record(
            x['topic'],
            x['drill'],
            x['correct'],
            x['total'],
            x['level'],
            x['millis'],
            x['review'],
            input: x['input'],
            timed: x['timed'] == true,
            signal: x['signal'],
          );
        case 'open':
          if (_rooms.contains(x['name']) || _tabs.contains(x['name'])) {
            room.showRoom(x['name']);
          }
        case 'atlas':
          if (widget.visible && room.active) room.showRoom(_historicalMaps);
        case 'focus':
        case 'music':
          room.widget.api.launchApp?.call(type == 'focus' ? 'daily/focus' : type);
        case 'buzz':
          await HapticFeedback.selectionClick();
      }
    } catch (_) {
      error = true;
      if (type == 'ready' && mounted) {
        setState(() => failed = true);
      }
    }
    if (live && id is int) {
      try {
        await script('window.practiceReply($id,${jsonEncode(out)},$error)');
      } catch (_) {}
    }
  }

  @override
  Widget build(BuildContext context) => failed
      ? Center(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (windowsClient) ...[
                const Text(
                  'Practice could not start. Check the WebView2 runtime.',
                ),
                TextButton(
                  onPressed: () {
                    room.redrawPractice();
                  },
                  child: const Text('Reload Games'),
                ),
              ],
              TextButton(
                onPressed: () {
                  room.redrawPractice();
                },
                child: const Text('Reload practice'),
              ),
            ],
          ),
        )
      : Column(
          children: [
            Expanded(
              key: const ValueKey('practice-board'),
              child: windowsClient
                  ? initialized
                        ? edge.Webview(desktop!)
                        : const Center(child: CircularProgressIndicator())
                  : WebViewWidget(
                      controller: web,
                      // Forward down immediately, even while the shell is waiting to see
                      // whether a drag will switch tabs. The page owns the whole gesture.
                      gestureRecognizers: _practiceGestures,
                    ),
            ),
          ],
        );
}
