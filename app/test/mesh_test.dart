import 'dart:async';

import 'package:lifeos/mesh_channel.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:pinenacl/x25519.dart';

import 'dart:convert';

void main() {
  test('Two devices verify codes and exchange acknowledged messages over real sockets', () async {
    final a = PrivateKey.generate(), b = PrivateKey.generate();
    final ka = base64Encode(a.publicKey), kb = base64Encode(b.publicKey);
    expect(meshCode(ka, kb), meshCode(kb, ka));
    expect(meshCode(ka, kb), isNot(meshCode(ka, ka)));
    final receive = Completer<String>(), ack = Completer<int>();
    final again = Completer<String>(), ackAgain = Completer<int>();
    final received = <String>[];
    final x = MeshChannel(
      local: '127.0.0.1',
      remote: '127.0.0.2',
      secret: a,
      peer: kb,
      onChange: () {},
      onText: (_) {},
      onAck: (i) => (ack.isCompleted ? ackAgain : ack).complete(i),
    );
    final y = MeshChannel(
      local: '127.0.0.2',
      remote: '127.0.0.1',
      secret: b,
      peer: ka,
      onChange: () {},
      onText: (v) {
        received.add(v);
        (receive.isCompleted ? again : receive).complete(v);
      },
      onAck: (_) {},
    );
    addTearDown(x.close);
    addTearDown(y.close);
    await Future.wait([x.start(), y.start()]);
    for (int i = 0; i < 120 && (!x.connected || !y.connected); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    expect(x.connected && y.connected, isTrue);
    expect(x.send('x' * 4097), isNull);
    const msg = 'Across two devices · مرحبا';
    expect(x.send(msg), 1);
    expect(await receive.future.timeout(const Duration(seconds: 2)), msg);
    expect(await ack.future.timeout(const Duration(seconds: 2)), 1);
    x.suspend();
    expect(x.connected, isFalse);
    expect(x.send('blocked'), isNull);
    await x.retry();
    expect(x.connected, isFalse);
    for (int i = 0; i < 40 && y.connected; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    x.resume();
    for (int i = 0; i < 120 && (!x.connected || !y.connected); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    expect(x.connected && y.connected, isTrue);
    expect(x.send('restored'), 2);
    expect(await again.future.timeout(const Duration(seconds: 2)), 'restored');
    expect(await ackAgain.future.timeout(const Duration(seconds: 2)), 2);
    expect(received, [msg, 'restored']);
    x.close();
    x.resume();
    await x.retry();
    expect(x.connected, isFalse);
  });
}
