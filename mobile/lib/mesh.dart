part of 'main.dart';

class _CaptureGuard extends StatefulWidget {
  const _CaptureGuard({required this.child});
  final Widget child;
  @override
  State<_CaptureGuard> createState() => _CaptureState();
}

class _CaptureState extends State<_CaptureGuard> {
  static const channel = MethodChannel('lifeos/mesh-privacy');
  static int generation = 0;
  late final int ticket;
  bool? ready;
  @override
  void initState() {
    super.initState();
    ticket = ++generation;
    unawaited(start());
  }

  Future<void> start() async {
    bool success = false;
    try {
      success = await channel.invokeMethod<bool>('protect') == true;
    } catch (_) {}
    if (mounted) setState(() => ready = success);
  }

  @override
  void dispose() {
    final last = ticket;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (last == generation) {
        unawaited(
          channel.invokeMethod<bool>('release').catchError((_) => false),
        );
      }
    });
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ready == true
      ? widget.child
      : Center(
          child: ready == null
              ? const CircularProgressIndicator()
              : Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const Text('Screen capture protection is unavailable.'),
                    TextButton(
                      onPressed: () {
                        setState(() => ready = null);
                        unawaited(start());
                      },
                      child: const Text('Retry'),
                    ),
                  ],
                ),
        );
}

class _Mesh extends StatefulWidget {
  const _Mesh(this.room, this.page, this.select);
  final int page;
  final ValueChanged<int> select;
  bool get visible => page == 1 || page == 2;
  final ModuleSession room;
  @override
  State<_Mesh> createState() => _MeshState();
}

class _MeshState extends State<_Mesh> with WidgetsBindingObserver {
  ModuleSession get room => widget.room;
  String get scope => sha256
      .convert(utf8.encode('${room.api.origin}/${room.grant["member"]}/mesh'))
      .toString();
  List<Json> peers = [];
  Json? registered;
  bool running = false;
  String get savedId => 'mesh-device-$scope';
  Set<String> addresses = {};
  Timer? timer;
  String failure = '';
  bool busy = false, loading = false, online = false, hidden = false;
  final input = TextEditingController();
  final messages = <({String body, int? id})>[];
  final delivered = <int>{};
  final uncertain = <int>{};
  Timer? verificationTimeout;
  bool connecting = false;
  bool get verified => online && failure.isEmpty && verificationTimeout == null;
  void interrupt() {
    online = false;
    if (channel == null) return;
    channel?.suspend();
    verificationTimeout ??= Timer(const Duration(seconds: 30), () {
      if (mounted) setState(end);
    });
  }

  MeshChannel? channel;
  bool get inChats => widget.page == 2;

  @override
  void didUpdateWidget(_Mesh old) {
    super.didUpdateWidget(old);
    // Changing tabs closes an ephemeral conversation, just like Back.
    if (!inChats && channel != null) end();
  }

  Json? chatting;

  List<Json> get local => peers
      .where((d) => d['mine'] == true && addresses.contains(d['ip']))
      .toList();
  Json? peer(Object? id) => peers.where((d) => d['id'] == id).firstOrNull;
  String label(Json? d) =>
      d == null ? 'Unavailable' : '${d["name"]} · ${d["ip"]}';
  String keyName(Json d) => '$scope-${d["id"]}';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(refresh());
    timer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (widget.visible && !busy && !hidden) unawaited(refresh());
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (!mounted) return;
    setState(() => hidden = state != AppLifecycleState.resumed);
    if (widget.visible && !hidden) {
      unawaited(refresh());
    } else if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      end();
    }
  }

  void end() {
    verificationTimeout?.cancel();
    verificationTimeout = null;
    channel?.close();
    channel = null;

    chatting = null;
    messages.clear();
    delivered.clear();
    uncertain.clear();
    input.clear();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    end();
    input.dispose();
    super.dispose();
  }

  bool routeChanged = false;
  Future<void> refresh() async {
    if (loading || !room.active || !mounted) return;
    loading = true;
    try {
      final handover = routeChanged;
      routeChanged = false;
      final data = handover
          ? await _afterTunnelChange(room)
          : await room.call('status');
      final id = await LedgerApi.storage.read(key: savedId);
      final state = await _network<Map>(scope, 'status');
      final next = rows(data['devices'])
          .where((x) => x['network'] == true)
          .toList();
      final own = next
          .where((d) => d['id'] == id && d['mine'] == true)
          .firstOrNull;
      if (own == null && state?['enrolled'] == true) {
        await _network(scope, 'forget');
      }
      final interfaces = await NetworkInterface.list(
        type: InternetAddressType.IPv4,
      );
      if (!mounted || !room.active) return;
      addresses = {
        for (final i in interfaces)
          for (final a in i.addresses) a.address,
      };
      peers = next;
      registered = own;
      running = own != null && state?['up'] == true;
      online = data['online'] == true;
      final c = channel;
      if (c != null) {
        final other = peer(chatting?['id']);
        if (!running ||
            own?['key'] != c.key ||
            own?['ip'] != c.local ||
            other?['key'] != c.peer ||
            other?['ip'] != c.remote) {
          end();
        } else if (!online || !addresses.contains(c.local)) {
          interrupt();
        } else {
          verificationTimeout?.cancel();
          verificationTimeout = null;
          chatting = other;
          c.resume();
        }
      }
      failure = '';
    } catch (e) {
      if (mounted) {
        failure = reason(e);
        online = false;
        if (room.active &&
            (e is SocketException ||
                e is TimeoutException ||
                (e is ApiFailure && (e.network || e.code >= 500)))) {
          interrupt();
        } else {
          end();
        }
      }
    } finally {
      loading = false;
      if (mounted) setState(() {});
    }
  }

  Future<void> act(Future<void> Function() fn) async {
    if (busy || !room.active || hidden) return;
    if (loading) {
      notice(context, 'Checking network status. Try again in a moment.');
      return;
    }
    setState(() {
      busy = true;
      failure = '';
    });
    try {
      await fn();
      if (mounted) await refresh();
    } catch (e) {
      if (mounted) failure = reason(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> toggleNetwork() async {
    if (running) {
      await _network(scope, 'disconnect');
      routeChanged = true;
      running = false;
      end();
      return;
    }
    final creating = registered == null;
    if (creating &&
        !await confirm(
          context,
          'Join the household network?',
          'Other joined devices can reach the services allowed by your firewall. Your regular internet connection stays in use.',
          proceed: 'Join',
        )) {
      return;
    }
    if (!mounted ||
        !await _switchNetwork(context, room, mesh: true) ||
        !mounted ||
        !room.active) {
      return;
    }
    final state = await _network<Map>(scope, 'status');
    if (creating || state?['enrolled'] != true) {
      if (!creating) await removeDevice(registered!);
      final chatKey = nacl.PrivateKey.generate();
      final pub = await _network<String>(scope, 'key', {'new': true});
      if (!room.active || pub == null) return;
      final p = await room.call('network', {
        'public': pub,
        'key': base64Encode(chatKey.publicKey),
        'name': windowsClient ? 'Windows PC' : 'Android phone',
      });
      try {
        final config =
            '[Interface]\nPrivateKey = LOCAL_KEY\nAddress = ${p["ip"]}/32, ${p["ipv6"]}/128\nMTU = 1280\n\n[Peer]\nPublicKey = ${p["gateway"]}\nEndpoint = ${p["endpoint"]}\nAllowedIPs = 10.73.0.0/24, fd73:4c69:6665::/64\nPersistentKeepalive = 25\n';
        await _network(scope, 'save', {
          'profile': config,
          'peer': p,
          'mesh': true,
          'exit': p['exit'],
          if (p['linkToken'] != null) ...{
            'linkToken': p['linkToken'],
            'linkUrl': Uri.parse(room.api.origin)
                .replace(scheme: 'wss', path: '/api/shield/tunnel')
                .toString(),
          },
        });
        await LedgerApi.storage.write(
          key: keyName(p),
          value: base64Encode(chatKey),
        );
        await LedgerApi.storage.write(key: savedId, value: p['id']);
        registered = p;
      } catch (_) {
        if (room.active) await room.call('depart', {'peer': p['id']});
        rethrow;
      }
    }
    if (mounted && room.active) {
      await _network(scope, 'connect');
      routeChanged = true;
    }
  }

  Future<void> removeDevice(Json d) async {
    await _network(scope, 'forget');
    end();
    await room.call('depart', {'peer': d['id']});
    await LedgerApi.storage.delete(key: keyName(d));
    await LedgerApi.storage.delete(key: savedId);
    registered = null;
  }

  Future<void> openChat(Json me, Json other) async {
    final raw = await LedgerApi.storage.read(key: keyName(me));
    if (!mounted) return;
    if (raw == null ||
        base64Encode(nacl.PrivateKey(base64Decode(raw)).publicKey) !=
            me['key']) {
      throw const ApiFailure(
        'Device key unavailable. Leave Mesh and join again.',
      );
    }
    final code = meshCode(me['key'], other['key']);
    final pin = '${keyName(me)}-verified-${other["id"]}';
    final known = await LedgerApi.storage.read(key: pin);
    if (!mounted) return;
    if (known != null && known != code) {
      throw const ApiFailure(
        'Identity changed. Revoke this connection before pairing again.',
      );
    }
    if (known == null) {
      final ok = await showDialog<bool>(
        context: context,
        barrierDismissible: false,
        builder: (ctx) => AlertDialog(
          title: const Text('Verify together'),
          scrollable: true,
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                'Compare this code with ${other["name"]} in person or over a trusted call. Only continue if all groups match.',
              ),
              gap(20),
              Text(
                code,
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 21,
                  fontFamily: 'monospace',
                  color: mint,
                ),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Codes match'),
            ),
          ],
        ),
      );
      if (ok != true || !mounted) return;
      await LedgerApi.storage.write(key: pin, value: code);
    }
    if (!mounted || hidden || !room.active || !widget.visible) return;
    await refresh();
    if (!mounted ||
        !room.active ||
        hidden ||
        !widget.visible ||
        !verified ||
        !running ||
        registered?['id'] != me['id'] ||
        registered?['key'] != me['key'] ||
        registered?['ip'] != me['ip'] ||
        !addresses.contains(me['ip']) ||
        peer(other['id'])?['ip'] != other['ip'] ||
        peer(other['id'])?['key'] != other['key']) {
      if (mounted && room.active && !hidden) {
        failure = 'Device details changed. Refresh the network.';
      }
      return;
    }
    end();

    chatting = other;
    late final MeshChannel c;
    c = MeshChannel(
      local: me['ip'],
      remote: other['ip'],
      secret: nacl.PrivateKey(base64Decode(raw)),
      peer: other['key'],
      onChange: () {
        if (!mounted || channel != c) return;
        if (!c.connected) {
          for (final m in messages) {
            final id = m.id;
            if (id != null && !delivered.contains(id)) uncertain.add(id);
          }
        }
        setState(() {});
      },
      onText: (text) {
        if (!mounted || channel != c || !room.active) return;
        setState(() {
          messages.insert(0, (body: text, id: null));
          trim();
        });
      },
      onAck: (i) {
        if (mounted && channel == c && messages.any((m) => m.id == i)) {
          setState(() {
            uncertain.remove(i);
            delivered.add(i);
          });
        }
      },
    );
    widget.select(2);
    setState(() => channel = c);
    unawaited(c.start());
  }

  void trim() {
    while (messages.length > 300) {
      final id = messages.removeLast().id;
      delivered.remove(id);
      uncertain.remove(id);
    }
  }

  void send() {
    if (!verified || !room.active || hidden) return;
    final text = input.text.trim();
    if (text.isEmpty) return;
    final id = channel?.send(text);
    if (id == null) {
      notice(context, 'Check the connection or shorten your message.');
      return;
    }
    setState(() {
      messages.insert(0, (body: text, id: id));
      trim();
      input.clear();
    });
  }

  Future<void> retryChat() async {
    if (connecting || loading || busy) return;
    setState(() => connecting = true);
    try {
      await refresh();
      if (mounted && room.active && verified) await channel?.retry();
    } finally {
      if (mounted) setState(() => connecting = false);
    }
  }

  Widget conversation() {
    final c = channel!;
    final live = verified && c.connected;
    final presence = !verified
        ? 'Checking network access…'
        : live
        ? 'Encrypted · Clears when closed'
        : c.reconnecting
        ? 'Reconnecting securely…'
        : chatting?['connected'] == true
        ? 'Recently connected · Waiting for chat'
        : 'Waiting for the other device';
    final help = !verified
        ? 'Chat is paused. If access cannot be confirmed within 30 seconds, this conversation will clear.'
        : !c.listening
        ? 'Trying an outgoing connection. Ask the other person to open this chat.'
        : c.reconnecting
        ? 'Keep both chats open. Messages with an alert were not confirmed and will not be sent again automatically.'
        : 'Both people must open the same chat in Shield → Mesh. Compare your codes the first time.';
    return Column(
      children: [
        ListTile(
          leading: IconButton(
            tooltip: 'Close and clear chat',
            onPressed: () => setState(end),
            icon: const Icon(Icons.arrow_back),
          ),
          title: Text(chatting!['name']),
          subtitle: Semantics(liveRegion: true, child: Text(presence)),
          trailing: live
              ? Icon(
                  Icons.lock,
                  color: mint,
                  semanticLabel: 'Encrypted connection',
                )
              : IconButton(
                  tooltip: 'Retry chat connection',
                  onPressed: connecting ? null : retryChat,
                  icon: const Icon(Icons.refresh),
                ),
        ),
        if (!live)
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 16),
            color: mint.withValues(alpha: .06),
            child: Text(help, style: muted),
          ),
        Expanded(
          child: !verified
              ? const SizedBox.shrink()
              : messages.isEmpty
              ? SingleChildScrollView(
                  child: Center(
                    child: Padding(
                      padding: const EdgeInsets.all(24),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(
                            live ? Icons.forum_outlined : Icons.hub_outlined,
                            size: 34,
                            color: mint,
                          ),
                          gap(10),
                          Text(
                            live
                                ? 'Start a private conversation'
                                : 'Your messages stay on these devices',
                            textAlign: TextAlign.center,
                            style: heading,
                          ),
                          gap(6),
                          Text(
                            'Closing the chat or hiding the app clears this conversation.',
                            textAlign: TextAlign.center,
                            style: muted,
                          ),
                        ],
                      ),
                    ),
                  ),
                )
              : ListView.builder(
                  reverse: true,
                  padding: const EdgeInsets.all(16),
                  itemCount: messages.length,
                  itemBuilder: (_, i) {
                    final m = messages[i];
                    final mine = m.id != null;
                    return Align(
                      alignment: mine
                          ? Alignment.centerRight
                          : Alignment.centerLeft,
                      child: Container(
                        constraints: const BoxConstraints(maxWidth: 490),
                        margin: const EdgeInsets.only(bottom: 8),
                        padding: const EdgeInsets.symmetric(
                          horizontal: 16,
                          vertical: 12,
                        ),
                        decoration: BoxDecoration(
                          color: mine
                              ? const Color(0xff20517c)
                              : const Color(0xff21303f),
                          borderRadius: BorderRadius.circular(18),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Flexible(
                              child: Text(
                                m.body,
                                style: const TextStyle(color: Colors.white),
                              ),
                            ),
                            if (mine)
                              Padding(
                                padding: const EdgeInsets.only(left: 8),
                                child: Icon(
                                  delivered.contains(m.id)
                                      ? Icons.done_all
                                      : uncertain.contains(m.id)
                                      ? Icons.error_outline
                                      : Icons.schedule,
                                  semanticLabel: delivered.contains(m.id)
                                      ? 'Delivered'
                                      : uncertain.contains(m.id)
                                      ? 'Delivery unconfirmed'
                                      : 'Sending',
                                  size: 16,
                                  color: Colors.white70,
                                ),
                              ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
        ),
        Padding(
          padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              Expanded(
                child: TextField(
                  controller: input,
                  enableSuggestions: false,
                  autocorrect: false,
                  enableIMEPersonalizedLearning: false,
                  enableInteractiveSelection: false,
                  enabled: verified,
                  obscureText: !verified,
                  textInputAction: TextInputAction.send,
                  decoration: InputDecoration(
                    hintText: live
                        ? 'Private message'
                        : 'Waiting for connection…',
                  ),
                  onSubmitted: live ? (_) => send() : null,
                ),
              ),
              IconButton.filled(
                onPressed: live ? send : null,
                tooltip: 'Send',
                icon: const Icon(Icons.send),
              ),
            ],
          ),
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final here = running
        ? local.where((d) => d['id'] == registered?['id']).firstOrNull
        : null;
    final others = peers.where((d) => d['id'] != registered?['id']).toList()
      ..sort((a, b) {
        if ((a['connected'] == true) != (b['connected'] == true)) {
          return a['connected'] == true ? -1 : 1;
        }
        return a['name'].toString().compareTo(b['name'].toString());
      });
    final present = others.where((d) => d['connected'] == true).length;
    return PopScope<Object?>(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && mounted && channel != null) {
          setState(end);
        }
      },
      child: hidden
          ? const SizedBox.expand()
          : Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 880),
                child: channel != null
                    ? conversation()
                    : RefreshIndicator(
                        onRefresh: refresh,
                        child: SectionList(
                          section: inChats ? 'mesh/chat' : 'mesh',
                          padding: const EdgeInsets.all(16),
                          children: [
                            _NetworkHero(
                              icon: inChats
                                  ? Icons.forum_rounded
                                  : Icons.hub_rounded,
                              tint: inChats
                                  ? const Color(0xffb6adff)
                                  : const Color(0xff83caff),
                              label: inChats
                                  ? 'PRIVATE MESSAGES'
                                  : 'HOUSEHOLD NETWORK',
                              title: inChats
                                  ? 'Mesh chat'
                                  : !online
                                  ? (loading
                                        ? 'Checking…'
                                        : 'Network unavailable')
                                  : running
                                  ? 'Connected'
                                  : registered != null
                                  ? 'Ready to connect'
                                  : 'Join your household',
                              detail: inChats
                                  ? (here == null
                                        ? 'Connect to Mesh to start a private chat.'
                                        : 'End-to-end encrypted · Messages stay on the two devices.')
                                  : running
                                  ? '$present of ${others.length} other devices seen recently.'
                                  : 'A private link between household devices. Joining switches off VPN mode.',
                              action: inChats && running
                                  ? OutlinedButton.icon(
                                      onPressed: loading || busy
                                          ? null
                                          : refresh,
                                      icon: const Icon(Icons.refresh),
                                      label: const Text('Refresh devices'),
                                    )
                                  : FilledButton.icon(
                                      onPressed:
                                          busy ||
                                              loading ||
                                              (!online && !running)
                                          ? null
                                          : () => act(toggleNetwork),
                                      icon: Icon(
                                        running
                                            ? Icons.power_settings_new
                                            : Icons.hub_outlined,
                                      ),
                                      label: Text(
                                        busy
                                            ? 'Please wait…'
                                            : running
                                            ? 'Disconnect'
                                            : registered != null
                                            ? 'Connect'
                                            : 'Join Mesh',
                                      ),
                                    ),
                            ),
                            if (failure.isNotEmpty)
                              Padding(
                                padding: const EdgeInsets.only(top: 12),
                                child: Text(
                                  failure,
                                  style: TextStyle(color: coral),
                                ),
                              ),
                            if (here != null && !inChats)
                              ListTile(
                                leading: const Icon(Icons.computer_rounded),
                                title: Text(here['name']),
                                subtitle: Text(here['ip']),
                                trailing: IconButton(
                                  tooltip: 'Copy address',
                                  onPressed: () => Clipboard.setData(
                                    ClipboardData(text: here['ip']),
                                  ),
                                  icon: const Icon(Icons.copy_outlined),
                                ),
                              ),
                            if (inChats || registered != null) ...[
                              gap(18),
                              Row(
                                children: [
                                  Expanded(
                                    child: Text(
                                      inChats
                                          ? 'Start a chat'
                                          : 'Household devices',
                                      style: heading,
                                    ),
                                  ),
                                  IconButton(
                                    onPressed: busy || loading ? null : refresh,
                                    tooltip: 'Refresh',
                                    icon: const Icon(Icons.refresh),
                                  ),
                                ],
                              ),
                              if (others.isEmpty)
                                Card(
                                  child: Padding(
                                    padding: const EdgeInsets.all(22),
                                    child: Column(
                                      children: [
                                        Icon(
                                          Icons.devices_other_outlined,
                                          size: 36,
                                          color: mint,
                                        ),
                                        gap(14),
                                        Text(
                                          registered == null
                                              ? 'Connect this device first'
                                              : 'No other devices yet',
                                          style: heading,
                                        ),
                                        gap(8),
                                        Text(
                                          'On a second phone or PC, open Shield → Mesh and choose Join Mesh. Both people then select Chat and choose each other’s device.',
                                          textAlign: TextAlign.center,
                                          style: muted,
                                        ),
                                      ],
                                    ),
                                  ),
                                ),
                              if (inChats && others.isNotEmpty)
                                Padding(
                                  padding: const EdgeInsets.only(bottom: 12),
                                  child: Text(
                                    'Choose a device. Both people open the same chat and compare the code the first time. Leaving clears the conversation.',
                                    style: muted,
                                  ),
                                ),
                              for (final d in others)
                                Card(
                                  child: ListTile(
                                    leading: CircleAvatar(
                                      backgroundColor: const Color(0xff1c3446),
                                      child: Icon(
                                        inChats
                                            ? Icons.chat_bubble_outline_rounded
                                            : Icons.devices_rounded,
                                        color: online && d['connected'] == true
                                            ? mint
                                            : Colors.blueGrey,
                                      ),
                                    ),
                                    title: Text(
                                      d['name'],
                                      overflow: TextOverflow.ellipsis,
                                    ),
                                    subtitle: !inChats && d['ip'] is String
                                        ? SelectableText(d['ip'])
                                        : Text(
                                            !online
                                                ? 'Unknown'
                                                : d['connected'] == true
                                                ? 'Recently connected'
                                                : 'Awaiting connection',
                                          ),
                                    onTap: here == null || busy || !online
                                        ? null
                                        : () => act(() => openChat(here, d)),
                                    trailing: TextButton(
                                      onPressed: here == null || busy || !online
                                          ? null
                                          : () => act(() => openChat(here, d)),
                                      child: const Text('Chat'),
                                    ),
                                  ),
                                ),
                            ],
                            if (!inChats && registered != null) ...[
                              const Divider(),
                              ListTile(
                                title: const Text('Leave household network'),
                                subtitle: const Text(
                                  'Remove this device and its chat identity',
                                ),
                                leading: const Icon(Icons.logout),
                                onTap: busy
                                    ? null
                                    : () => act(() async {
                                        if (await confirm(
                                          context,
                                          'Leave Mesh?',
                                          'You will need to verify your chat identity again.',
                                          proceed: 'Leave Mesh',
                                        )) {
                                          await removeDevice(registered!);
                                        }
                                      }),
                              ),
                            ],
                          ],
                        ),
                      ),
              ),
            ),
    );
  }
}
