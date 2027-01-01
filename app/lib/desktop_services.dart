part of 'main.dart';

// Only retry read-only status calls during a route change. Enrollment,
// revocation and other writes must never be replayed.
Future<Json> readTunnelStatus(
  Future<Json> Function() read, {
  required bool Function() active,
}) async {
  const delays = [400, 600, 1200, 2200];
  for (var i = 0; i < delays.length; i++) {
    await Future<void>.delayed(Duration(milliseconds: delays[i]));
    if (!active()) {
      throw const ApiFailure('The screen has closed.');
    }
    try {
      return await read();
    } on ApiFailure catch (e) {
      if (!e.network || i == delays.length - 1) {
        rethrow;
      }
    }
  }
  throw StateError('Missing status attempt');
}

Future<Json> _afterTunnelChange(ModuleSession room, [Json? data]) {
  final epoch = room.epoch;
  return readTunnelStatus(
    () => room.call('status', data),
    active: () => room.active && room.epoch == epoch,
  );
}

Future<T?> _network<T>(String scope, String action, [Json? data]) async {
  if (!windowsClient) {
    return _shieldChannel.invokeMethod<T>(action, {'scope': scope, ...?data});
  }
  return (await _WinVpn.call(scope, action, data ?? {})) as T?;
}

String _networkScope(ModuleSession room, bool mesh) => sha256
    .convert(
      utf8.encode(
        '${room.api.origin}/${room.grant["member"]}${mesh ? "/mesh" : ""}',
      ),
    )
    .toString();
Future<bool> _switchNetwork(
  BuildContext context,
  ModuleSession room, {
  required bool mesh,
}) async {
  final scope = _networkScope(room, !mesh);
  final state = await _network<Map>(scope, 'status');
  if (state?['up'] != true) {
    return true;
  }
  if (!context.mounted || !room.active) {
    return false;
  }
  if (!await confirm(
    context,
    mesh
        ? 'Disconnect Shield and join Mesh?'
        : 'Disconnect Mesh and start Shield?',
    mesh
        ? 'Mesh connects this device to the household. Internet traffic will use your normal connection.'
        : 'Your household network and active Mesh chats will disconnect.',
    proceed: mesh ? 'Switch to Mesh' : 'Switch to Shield',
  )) {
    return false;
  }
  if (!room.active) {
    return false;
  }
  await _network(scope, 'disconnect');
  await _afterTunnelChange(room);
  return true;
}

class _WinVpn {
  static int sequence = 0;
  static bool linked = false, responded = false;
  static ({String key, bool https, DateTime at})? lastRoute;
  static Future<String> networkKey(String scope) async {
    final routes = await NetworkInterface.list(type: InternetAddressType.IPv4);
    final names = [
      for (final net in routes)
        for (final addr in net.addresses)
          if (!addr.address.startsWith('10.73.0.'))
            '${net.index}/${addr.address}',
    ]..sort();
    return sha256.convert(utf8.encode('$scope/${names.join(",")}')).toString();
  }

  // Confirm a response from the gateway using the new adapter. Starting the
  // service alone doesn't tell us whether the selected route works.
  static Future<bool> gatewayProbe(String ip) async {
    RawDatagramSocket? socket;
    try {
      if (!ip.startsWith('10.73.0.')) {
        return false;
      }
      final s = await RawDatagramSocket.bind(InternetAddress(ip), 0);
      socket = s;
      final nonce = math.Random.secure().nextInt(65536);
      final q = [
        nonce >> 8,
        nonce & 255,
        1,
        0,
        0,
        1,
        0,
        0,
        0,
        0,
        0,
        0,
        9,
        ...ascii.encode('localhost'),
        0,
        0,
        1,
        0,
        1,
      ];
      s.send(q, InternetAddress('10.73.0.1'), 53);
      await s
          .firstWhere((e) {
            if (e != RawSocketEvent.read) {
              return false;
            }
            final packet = s.receive();
            if (packet == null ||
                packet.port != 53 ||
                packet.address.address != '10.73.0.1') {
              return false;
            }
            final b = packet.data;
            return b.length >= 12 &&
                b[0] == q[0] &&
                b[1] == q[1] &&
                (b[2] & 128) != 0 &&
                (b[3] & 15) != 2;
          })
          .timeout(const Duration(milliseconds: 650));
      return true;
    } catch (_) {
      return false;
    } finally {
      socket?.close();
    }
  }

  static Process? process;
  static String current = '', address = '';
  static bool started = false;
  static DateTime since = DateTime.now();
  static final pending = <String, nacl.PrivateKey>{};
  static Future<void> stop({bool retry = false}) async {
    if (!retry) {
      sequence++;
    }
    responded = false;
    final child = process;
    if (child == null) {
      return;
    }
    final old = address;
    process = null;
    current = '';
    started = false;
    await child.stdin.close().catchError((_) {});
    await child.exitCode.timeout(
      const Duration(seconds: 4),
      onTimeout: () {
        child.kill();
        return -1;
      },
    );
    for (int i = 0; i < 30; i++) {
      final interfaces = await NetworkInterface.list(
        type: InternetAddressType.IPv4,
      );
      if (!interfaces.any(
        (dev) => dev.addresses.any((a) => a.address == old),
      )) {
        break;
      }
      await Future<void>.delayed(const Duration(milliseconds: 150));
    }
  }

  static Future<dynamic> call(String scope, String action, Json data) async {
    final name = 'windows-vpn-$scope';
    final raw = await LedgerApi.storage.read(key: name);
    final info = raw == null ? <String, dynamic>{} : jsonDecode(raw) as Json;
    final own = current == scope;
    switch (action) {
      case 'status':
        return {
          'up': own && started,
          'enrolled': raw != null,
          'mode': info['Mesh'] == true ? 'Household' : 'Full protection',
          'mtu': 1280,
          'exclude': '',
          'seconds': own ? DateTime.now().difference(since).inSeconds : 0,
          'linked': own && linked,
          'rxVerified': own && responded,
          'supportsLink': info['Linked'] == true && info['Mesh'] != true,
          'method': info['Method'] ?? 'Automatic',
          'linkReady': started && responded,
        };
      case 'method':
        if (own ||
            info['Linked'] != true ||
            !const ['Direct', 'HTTPS', 'Automatic'].contains(data['method'])) {
          throw const ApiFailure(
            'Disconnect before changing the connection method.',
          );
        }
        info['Method'] = data['method'];
        lastRoute = null;
        await LedgerApi.storage.write(key: name, value: jsonEncode(info));
        return true;
      case 'key':
        if (data['new'] != true && raw != null) {
          return info['local'];
        }
        final key = nacl.PrivateKey.generate();
        pending[scope] = key;
        return base64Encode(key.publicKey);
      case 'save':
        final key = pending.remove(scope)!;
        final p = data['peer'] as Json;
        await LedgerApi.storage.write(
          key: name,
          value: jsonEncode({
            'IP': p['ip'],
            'IPv6': p['ipv6'],
            'Public': p['gateway'],
            'Endpoint': p['endpoint'],
            'Secret': base64Encode(key),
            'local': base64Encode(key.publicKey),
            'Mesh': data['mesh'] == true,
            'Exit': data['exit'] ?? '',
            'Token': p['linkToken'] ?? '',
            'Linked': p['linkToken'] != null && (data['exit'] ?? '') != '',
          }),
        );
        return true;
      case 'forget':
      case 'disconnect':
        if (own || process == null) {
          sequence++;
        }
        if (own) {
          await stop();
        }
        if (action == 'forget') {
          pending.remove(scope);
          await LedgerApi.storage.delete(key: name);
        }
        return true;
      case 'connect':
        if (process != null || raw == null) {
          throw const ApiFailure('Close the current connection first.');
        }
        final executable =
            '${Platform.environment['ProgramW6432'] ?? Platform.environment['ProgramFiles']}/LifeOS Network/ShieldVPN.exe';
        if (!await File(executable).exists()) {
          throw const ApiFailure(
            'Run the latest LifeOS Setup to install the network service.',
          );
        }
        final id = ++sequence;
        final keyNow = await networkKey(scope);
        if (id != sequence || process != null) {
          throw const ApiFailure('Connection cancelled.');
        }
        final automatic =
            info['Mesh'] != true &&
            (info['Method'] ?? 'Automatic') == 'Automatic';
        final prior = lastRoute;
        final recent =
            prior != null &&
            prior.key == keyNow &&
            DateTime.now().difference(prior.at).inSeconds.abs() < 600 &&
            prior.https;
        final canLink = info['Linked'] == true;
        final first = info['Mesh'] == true
            ? canLink
            : canLink && (info['Method'] == 'HTTPS' || automatic && recent);
        final methods = [first, if (automatic && canLink) !first];
        for (final method in methods) {
          if (sequence != id) {
            throw const ApiFailure('Connection cancelled.');
          }
          linked = method;
          responded = false;
          final child = await Process.start(executable, ['--connect']);
          if (sequence != id) {
            child.kill();
            throw const ApiFailure('Connection cancelled.');
          }
          process = child;
          current = scope;
          address = info['IP'];
          unawaited(child.stderr.drain<void>());
          unawaited(
            child.exitCode.then((_) {
              if (process == child) {
                process = null;
                current = '';
                started = false;
              }
            }),
          );
          try {
            child.stdin.writeln(
              jsonEncode({...info, 'Linked': method}..remove('Method')),
            );
            final result = await child.stdout
                .transform(utf8.decoder)
                .transform(const LineSplitter())
                .firstWhere(
                  (s) => [
                    'connected',
                    'service',
                    'profile',
                    'setup',
                    'driver',
                    'adapter',
                    'missing',
                    'failed',
                    'conflict',
                  ].contains(s),
                  orElse: () => 'failed',
                )
                .timeout(const Duration(seconds: 30));
            if (result != 'connected' || process != child) {
              throw ApiFailure(switch (result) {
                'service' =>
                  'LifeOS Network is unavailable. Repair it with LifeOS Setup.',
                'profile' => 'This network profile is outdated. Register this device again.',
                'setup' => 'The network service could not prepare WireGuard. Run LifeOS Setup again.',
                'driver' => 'WireGuard could not start its driver. Restart Windows or repair WireGuard.',
                'adapter' =>
                  'Windows did not finish creating the network adapter.',
                'missing' => 'Run LifeOS Setup with WireGuard selected.',
                'conflict' => 'Disconnect the old WireGuard profile first.',
                _ => 'The network service stopped before the tunnel was ready.',
              });
            }
            since = DateTime.now();
            responded = info['Mesh'] == true;
            for (var attempt = 0; !responded && attempt < 4; attempt++) {
              final ok = await gatewayProbe(info['IP']);
              if (sequence != id || process != child) {
                throw const ApiFailure('Connection interrupted.');
              }
              responded = ok;
              if (!ok) {
                await Future<void>.delayed(const Duration(milliseconds: 110));
              }
            }
            if (sequence != id || process != child) {
              throw const ApiFailure('Connection cancelled.');
            }
            if (!responded) {
              if (method != methods.last) {
                await stop(retry: true);
                continue;
              }
              throw const ApiFailure(
                'The gateway did not respond through the tunnel. Check the network and retry.',
              );
            }
            if (automatic) {
              lastRoute = (key: keyNow, https: method, at: DateTime.now());
            }
            started = true;
            return true;
          } catch (_) {
            if (process == child) {
              await stop();
            }
            rethrow;
          }
        }
        throw const ApiFailure('No connection method available.');
      default:
        throw const ApiFailure('Unsupported network setting.');
    }
  }
}

const _desktopBuild = 20800;
// The public release pipeline allocates increasing Beta and Stable builds.
// Existing local builds retain their previous version-code scheme.
const _installedDesktopBuild = int.fromEnvironment(
  'LIFEOS_BUILD_NUMBER',
  defaultValue: _desktopBuild,
);
const _desktopVersion = '2.8.0';
bool trustedWindowsRelease(Json data) {
  try {
    final int code = data['versionCode'], size = data['sizeBytes'];
    final String version = data['versionName'], digest = data['sha256'];
    // Public builds reserve the last number of each release for Stable.
    // The signed version code prevents relabelling a Beta installer.
    if (code >= 10000000 &&
        (code % 1000 == 0 ||
            (data['channel'] ?? 'stable') !=
                (code % 1000 == 999 ? 'stable' : 'beta'))) {
      return false;
    }
    if (code < 1 ||
        size <= 0 ||
        size > 700 * 1024 * 1024 ||
        !RegExp(r'^[a-f0-9]{64}$').hasMatch(digest) ||
        !RegExp(r'^\d+\.\d+\.\d+$').hasMatch(version)) {
      return false;
    }
    return ed.VerifyKey(base64Url.decode(windowsReleaseKey)).verify(
      signature: ed.Signature(base64Decode(data['signature'])),
      message: utf8.encode('LifeOS-Setup-x64\n$version\n$code\n$digest\n$size'),
    );
  } catch (_) {
    return false;
  }
}

class _DesktopUpdates {
  // Only pin an installer after the target application has reached a usable
  // frame. A marker never grants permission to execute a cached file.
  static Future<void> acknowledgeStart() async {
    final path = Platform.environment['LOCALAPPDATA'];
    if (!windowsClient || path == null) {
      return;
    }
    try {
      final dir = Directory('$path/LifeOS/Updates');
      final pending = File('${dir.path}/pending-start.json');
      if (!await pending.exists() || await pending.length() > 2048) {
        return;
      }
      final update = jsonDecode(await pending.readAsString()) as Json;
      if (!trustedWindowsRelease(update) ||
          update['versionCode'] != _installedDesktopBuild ||
          update['versionName'] != _desktopVersion) {
        return;
      }
      final name = 'LifeOS-${update['sha256']}.exe';
      final installer = File('${dir.path}/$name');
      if (!await installer.exists() ||
          await installer.length() != update['sizeBytes']) {
        return;
      }
      final temp = File('${dir.path}/ready-${requestKey()}.tmp');
      await temp.writeAsString(name, flush: true);
      await temp.rename('${dir.path}/last-ready.txt');
      if (await pending.exists() &&
          await pending.readAsString() == jsonEncode(update)) {
        await pending.delete();
      }
    } catch (_) {
      /* Leave the previous verified recovery installer in place. */
    }
  }

  static bool launching = false;
  static Future<bool> automaticAllowed() async {
    try {
      if (await LedgerApi.storage.read(key: 'update_wifi_only') != 'true') {
        return true;
      }
      return await windowsOnWifiOrEthernet();
    } catch (_) {
      return false;
    }
  }

  static Future<File>? preparing;
  static String hash = '';
  static LedgerApi? owner;
  static String session = '';
  static Future<File> prepare(LedgerApi api, Json update) {
    if (!trustedWindowsRelease(update) ||
        update['versionCode'] <= _installedDesktopBuild) {
      throw const ApiFailure('Invalid Windows release.');
    }
    final token = api.token;
    final digest = update['sha256'] as String;
    final origin = api.origin;
    final channel = api.updateChannel;
    if ((update['channel'] ?? 'stable') != channel) {
      throw const ApiFailure('The update channel changed. Check again.');
    }
    final uri = Uri.parse('$origin/api/v1/windows${api.updateQuery}');
    if (uri.origin != origin || uri.scheme != 'https' || token.isEmpty) {
      throw const ApiFailure('Secure sign-in required.');
    }
    final pending = preparing;
    if (pending != null) {
      if (hash == digest && owner == api && session == token) {
        return pending;
      }
      return pending.then<void>((_) {}, onError: (Object _) {}).then((_) {
        if (token != api.token || origin != api.origin) {
          throw const ApiFailure('Update interrupted.');
        }
        return prepare(api, update);
      });
    }
    hash = digest;
    owner = api;
    session = token;
    final q = api.transfers;
    final size = update['sizeBytes'] as int;
    var transferSize = size;
    var delta = false;
    var phase = 'setup';
    final phaseTime = Stopwatch()..start();
    final tick = Stopwatch()..start();
    var lastMessage = '';
    bool current() =>
        api.token == token &&
        api.origin == origin &&
        channel == api.updateChannel;
    void report(String state, int bytes, int rate, String message) {
      if (!current()) {
        return;
      }
      final next = state == 'complete' || state == 'failed'
          ? 'done'
          : message.startsWith('Verifying')
          ? 'verify'
          : message.contains('reus')
          ? 'reuse'
          : message.startsWith('Downloading')
          ? 'transfer'
          : 'setup';
      if (next == phase &&
          message == lastMessage &&
          next != 'done' &&
          tick.elapsedMilliseconds < 120) {
        return;
      }
      lastMessage = message;
      tick.reset();
      if (next != phase) {
        api.observe(
          'updates',
          phase,
          phaseTime.elapsedMilliseconds,
          outcome: state == 'failed' ? 'failed' : 'ok',
        );
        phase = next;
        phaseTime.reset();
      }
      q.release = {
        'state': state,
        'bytes': bytes,
        'total': transferSize,
        'incremental': delta,
        'rate': rate,
        'progress': transferSize > 0
            ? (bytes / transferSize).clamp(0.0, 1.0)
            : 0.0,
        'waitingFor': message,
        'versionCode': update['versionCode'],
      };
      q.update();
    }

    final path = Platform.environment['LOCALAPPDATA'];
    return preparing =
        downloadWindowsSetup(
              uri: uri,
              token: token,
              size: size,
              digest: digest,
              current: current,
              report: report,
              directory: Directory('$path/LifeOS/Updates'),
              blocks: verifiedSetupMap(update),
              onPlan: (total, incremental) {
                transferSize = total;
                delta = incremental;
              },
            )
            .catchError((Object e) {
              final reason = e is FileSystemException
                  ? 'Check disk space and retry'
                  : e is FormatException
                  ? 'Installer unavailable or changed. Check for updates'
                  : 'Download interrupted. Retry to resume';
              report('failed', q.release['bytes'] as int? ?? 0, 0, reason);
              throw ApiFailure(reason);
            })
            .whenComplete(() {
              owner = null;
              session = '';
              preparing = null;
            });
  }

  static Future<void> install(LedgerApi api, Json update) async {
    if (launching) {
      throw const ApiFailure('A restart is already being prepared.');
    }
    launching = true;
    try {
      await _install(api, update);
    } finally {
      launching = false;
    }
  }

  static Future<void> _install(LedgerApi api, Json update) async {
    if (api.transfers.local.any(
      (t) => t.live && !t.paused && ['upload', 'import'].contains(t.flow),
    )) {
      throw const ApiFailure(
        'An import or upload is in progress. Finish it before restarting.',
      );
    }
    final stopwatch = Stopwatch()..start();
    final session = api.token;
    // prepare verifies even an existing installer in a background isolate.
    final origin = api.origin;
    final digest = update['sha256'];
    final file = await prepare(api, update);
    if (api.token != session ||
        session.isEmpty ||
        !trustedWindowsRelease(update) ||
        api.origin != origin ||
        digest != update['sha256'] ||
        file.uri.pathSegments.last != 'LifeOS-$digest.exe') {
      throw const ApiFailure('Update verification failed.');
    }
    await api.beforeUpdate?.call().timeout(
      const Duration(seconds: 2),
      onTimeout: () {},
    );
    if (api.token != session ||
        api.origin != origin ||
        api.transfers.local.any(
          (t) => t.live && !t.paused && ['upload', 'import'].contains(t.flow),
        )) {
      throw const ApiFailure('Finish active work before restarting.');
    }
    final marker = File('${file.parent.path}/pending-start.json');
    await marker.writeAsString(
      jsonEncode({
        for (final key in [
          'versionCode',
          'versionName',
          'channel',
          'sizeBytes',
          'signature',
          'sha256',
        ])
          key: update[key],
      }),
      flush: true,
    );
    if (api.token != session || api.origin != origin) {
      throw const ApiFailure('Update interrupted. Sign in and try again.');
    }
    stopwatch.reset();
    final ok = await const MethodChannel('lifeos/window')
        .invokeMethod<bool>('install', file.path);
    api.observe(
      'updates',
      'setup',
      stopwatch.elapsedMilliseconds,
      outcome: ok == true ? 'ok' : 'failed',
    );
    if (ok != true) {
      if (await marker.exists()) {
        await marker.delete();
      }
      throw const ApiFailure(
        'Setup did not confirm it was ready. LifeOS is still running. Retry in Updates.',
      );
    }
    await _WinVpn.stop();
    await const MethodChannel('lifeos/window')
        .invokeMethod<void>('exitForUpdate');
  }
}
