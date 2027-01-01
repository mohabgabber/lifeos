// Disposable emulator only. The default fixture is a local WireGuard peer.
// A test harness can supply a temporary, revocable HTTPS test grant over loopback.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

const _channel = MethodChannel('lifeos/shield');
final _scope = 'a' * 64;

Future<T?> _call<T>(String name, [Map<String, Object>? args]) =>
    _channel.invokeMethod<T>(name, {'scope': _scope, ...?args});

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(
    const MaterialApp(
      home: Scaffold(body: Center(child: Text('Shield emulator check'))),
    ),
  );
  WidgetsBinding.instance.addPostFrameCallback((_) => _probe());
}

Future<void> _probe() async {
  var step = 'init';
  try {
    if (!const bool.fromEnvironment('SHIELD_EMULATOR')) return;
    if ((await _call<Map>('status'))?['enrolled'] == true) return;
    final key = await _call<String>('key', {'new': true});
    step = 'local fixture';
    final conn = await Socket.connect(
      InternetAddress.loopbackIPv4,
      38931,
      timeout: const Duration(seconds: 12),
    );
    conn.writeln(key);
    await conn.flush();
    final reply =
        (await conn
                .cast<List<int>>()
                .transform(utf8.decoder)
                .transform(const LineSplitter())
                .first
                .timeout(const Duration(seconds: 10)))
            .trim();
    await conn.close();
    final parts = reply.split(' ');
    final pub = parts.first;
    final withLink = parts.length == 3;
    if (base64Decode(pub).length != 32) throw StateError(step);
    step = 'profile';
    await _call('save', {
      if (withLink) ...{'linkToken': parts[1], 'linkUrl': parts[2]},
      'profile':
          '[Interface]\nPrivateKey = LOCAL_KEY\nAddress = 10.73.0.2/32, fd73:4c69:6665::2/128\nDNS = 10.73.0.1\nMTU = 1380\n\n[Peer]\nPublicKey = $pub\nEndpoint = 127.0.0.1:59763\nAllowedIPs = 0.0.0.0/0, ::/0\nPersistentKeepalive = 25\n',
    });
    if (await _call<String>('key') != key) throw StateError(step);
    step = 'permission';
    debugPrint('ShieldProbe permission');
    await _call('connect');
    step = 'tunnel';
    final status = await _call<Map>('status');
    if (status?['up'] != true) throw StateError(step);
    if (withLink) {
      step = 'automatic fallback';
      for (int n = 0; n < 30; n++) {
        await Future<void>.delayed(const Duration(seconds: 1));
        final state = await _call<Map>('status');
        if (state?['linkReady'] == true) break;
      }
      if ((await _call<Map>('status'))?['linkReady'] != true) {
        throw StateError(step);
      }
      debugPrint('ShieldProbe HTTPS ready');
      await Future<void>.delayed(const Duration(seconds: 2));
    }
    final check = await _call<Map>('check');
    debugPrint('ShieldProbe diagnostics $check');
    for (final k in ['vpn', 'ipv4', 'ipv6', 'dns', 'resolver', 'block']) {
      if (check?[k] != true) throw StateError(k);
    }
    if (withLink) {
      await _call('forget');
      debugPrint('ShieldProbe HTTPS passed');
      return;
    }
    step = 'automation';
    for (final policy in ['Public', 'All', 'Off']) {
      await _call('wifi', {'policy': policy});
      if ((await _call<Map>('status'))?['wifi'] != policy) {
        throw StateError(step);
      }
    }
    step = 'disconnect';
    await _call('disconnect');
    if ((await _call<Map>('status'))?['up'] == true) throw StateError(step);
    step = 'dns only';
    await _call('options', {'mode': 'DNS only', 'mtu': 1340, 'exclude': ''});
    await _call('connect');
    final dns = await _call<Map>('check');
    debugPrint('ShieldProbe split $dns');
    if (dns?['resolver'] != true ||
        dns?['block'] != true ||
        dns?['ipv4'] == true ||
        dns?['ipv6'] == true) {
      throw StateError(step);
    }
    await _call('disconnect');
    step = 'local network';
    await _call('options', {
      'mode': 'Custom',
      'mtu': 1320,
      'exclude': '',
      'lan': true,
    });
    await _call('boost', {'value': true});
    await _call('connect');
    final state = await _call<Map>('status');
    final local = await _call<Map>('check');
    debugPrint('ShieldProbe custom $local');
    if (state?['mode'] != 'Custom' ||
        state?['lan'] != true ||
        state?['boost'] != true ||
        local?['resolver'] != true ||
        local?['block'] != true ||
        local?['ipv4'] == true ||
        local?['ipv6'] != true) {
      throw StateError(step);
    }
    await _call('disconnect');
    step = 'forget';
    await _call('forget');
    if ((await _call<Map>('status'))?['enrolled'] == true) {
      throw StateError(step);
    }
    debugPrint('ShieldProbe passed');
  } catch (e) {
    debugPrint('ShieldProbe failed $step ${e.runtimeType}');
    if (step != 'init') await _call('forget');
  }
}
