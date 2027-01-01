import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:pinenacl/x25519.dart' as nacl;

const chatPort = 47932;

String meshCode(String local, String remote) {
  final pair = [local, remote]..sort();
  final hash = sha256
      .convert(utf8.encode('LifeOS Mesh v1/${pair.join(":")}'))
      .toString();
  return [for (int i = 0; i < 32; i += 4) hash.substring(i, i + 4)]
      .join(' ')
      .toUpperCase();
}

// One verified device pair per active conversation. No API message relay.
// Both peers can initiate, including from behind an inbound desktop firewall.
class MeshChannel {
  MeshChannel({
    required this.local,
    required this.remote,
    required nacl.PrivateKey secret,
    required this.peer,
    required this.onChange,
    required this.onText,
    required this.onAck,
  }) : key = base64Encode(secret.publicKey),
       box = nacl.Box(
         myPrivateKey: secret,
         theirPublicKey: nacl.PublicKey(base64Decode(peer)),
       );
  final String local, remote, peer, key;
  final nacl.Box box;
  final void Function() onChange;
  final void Function(String) onText;
  final void Function(int) onAck;
  ServerSocket? _listener;
  Socket? _active;
  final _pending = <Socket>{};
  bool _closed = false, _dialling = false, _binding = false;
  bool get listening => _listener != null;
  bool _paused = false;
  bool get waiting => !connected && !_closed && !_paused;
  void suspend() {
    if (_closed || _paused) return;
    _paused = true;
    _later?.cancel();
    for (final s in _pending.toList()) {
      s.destroy();
    }
    _pending.clear();
    final active = _active;
    _active = null;
    active?.destroy();
    onChange();
  }

  void resume() {
    if (!_paused || _closed) return;
    _paused = false;
    unawaited(retry());
  }

  bool get reconnecting => waiting && _connectedBefore;
  bool _connectedBefore = false;
  int _retryTick = 0;
  Timer? _timer, _later;
  int _rounds = 0, _sent = 0;
  String _ticket = '';
  DateTime _last = DateTime.now();
  bool get connected => _active != null;
  void close() {
    if (_closed) return;
    _closed = true;
    _timer?.cancel();
    _later?.cancel();
    unawaited(_listener?.close());
    _listener = null;
    for (final s in _pending) {
      s.destroy();
    }
    _active?.destroy();
    _active = null;
  }

  Future<void> _listen() async {
    if (_closed || _paused || _listener != null || _binding) return;
    _binding = true;
    try {
      final listener = await ServerSocket.bind(local, chatPort, shared: false);
      if (_closed) {
        await listener.close();
        return;
      }
      _listener = listener;
      void lostListener() {
        if (_closed || _listener != listener) return;
        _listener = null;
        unawaited(listener.close());
        onChange();
      }

      listener.listen(
        (socket) {
          if (_closed ||
              _paused ||
              connected ||
              _pending.length >= 3 ||
              socket.remoteAddress.address != remote) {
            socket.destroy();
            return;
          }
          unawaited(_serve(socket));
        },
        onError: (_) => lostListener(),
        onDone: lostListener,
      );
      onChange();
    } on SocketException {
      /* An outbound connection can still work. */
    } finally {
      _binding = false;
    }
  }

  Future<void> retry() async {
    if (!waiting) return;
    await _listen();
    if (waiting) await _dial();
  }

  Future<void> start() async {
    if (_closed || _timer != null) return;
    await _listen();
    if (_closed || _timer != null) return;
    _timer = Timer.periodic(const Duration(seconds: 3), (_) {
      if (_paused) return;
      if (connected) {
        if (DateTime.now().difference(_last).inSeconds > 14) {
          _active?.destroy();
        } else {
          _send('pulse', 0, '');
        }
      } else {
        if (_listener == null && ++_retryTick % 3 == 0) unawaited(_listen());
        // The same peer leads every negotiation. Stagger the second dial
        // so both sides don't accept different sockets and drop each other.
        if (key.compareTo(peer) < 0) {
          unawaited(_dial());
        } else {
          _later = Timer(
            const Duration(milliseconds: 1450),
            () => unawaited(_dial()),
          );
        }
      }
    });
    if (key.compareTo(peer) < 0) {
      await _dial();
    } else {
      await Future<void>.delayed(const Duration(milliseconds: 1450));
      if (!_closed && !connected) await _dial();
    }
  }

  Future<void> _dial() async {
    if (_closed || _paused || connected || _dialling || _pending.isNotEmpty) {
      return;
    }
    _dialling = true;
    try {
      final socket = await Socket.connect(
        remote,
        chatPort,
        sourceAddress: local,
        timeout: const Duration(seconds: 3),
      );
      if (_closed || _paused || connected) {
        socket.destroy();
        return;
      }
      unawaited(_serve(socket));
    } on SocketException {
      /* Retry while both Mesh screens remain open. */
    } finally {
      _dialling = false;
    }
  }

  void _write(Socket socket, List<Object> packet) {
    final encoded = box.encrypt(
      utf8.encode(jsonEncode(['mesh/1', key, peer, ...packet])),
    );
    socket.writeln(base64Encode(encoded));
  }

  bool _send(String kind, int id, String body) {
    if (!connected || _closed) return false;
    try {
      _write(_active!, [_ticket, ++_rounds, kind, id, body]);
      return true;
    } catch (_) {
      _active?.destroy();
      return false;
    }
  }

  int? send(String value) {
    if (!connected ||
        value.trim().isEmpty ||
        utf8.encode(value).length > 4096) {
      return null;
    }
    return _send('text', ++_sent, value) ? _sent : null;
  }

  Future<void> _serve(Socket socket) async {
    _pending.add(socket);
    unawaited(
      socket.done.catchError((Object _) {
        socket.destroy();
      }),
    );
    final rand = Random.secure();
    final challenge = base64Encode(List.generate(24, (_) => rand.nextInt(256)));
    final timeout = Timer(const Duration(seconds: 7), socket.destroy);
    var counterpart = '';
    int received = 0;
    final line = <int>[];
    try {
      _write(socket, ['hello', challenge]);
      await for (final chunk in socket) {
        if (_closed ||
            _paused ||
            (_active != socket && !_pending.contains(socket))) {
          break;
        }
        for (final byte in chunk) {
          if (byte != 10) {
            if (line.length >= 42000 || byte > 127) return;
            line.add(byte);
            continue;
          }
          final data = base64Decode(ascii.decode(line));
          line.clear();
          final clear = box.decrypt(nacl.EncryptedMessage.fromList(data));
          final p = jsonDecode(utf8.decode(clear)) as List;
          if (p[0] != 'mesh/1' || p[1] != peer || p[2] != key) return;
          if (counterpart.isEmpty) {
            if (p.length != 5 ||
                p[3] != 'hello' ||
                (p[4] as String).length != 32) {
              return;
            }
            counterpart = p[4];
            _write(socket, ['ready', counterpart, challenge]);
            continue;
          }
          if (_active != socket) {
            if (connected ||
                p.length != 6 ||
                p[3] != 'ready' ||
                p[4] != challenge ||
                p[5] != counterpart) {
              return;
            }
            timeout.cancel();
            _pending.remove(socket);
            _active = socket;
            _connectedBefore = true;
            _ticket = counterpart;
            _rounds = 0;
            _last = DateTime.now();
            for (final other in _pending) {
              other.destroy();
            }
            onChange();
            continue;
          }
          if (p.length != 8 || p[3] != challenge || p[4] != ++received) return;
          _last = DateTime.now();
          switch (p[5]) {
            case 'pulse':
              break;
            case 'text':
              final value = p[7] as String;
              if (utf8.encode(value).length > 4096) return;
              onText(value);
              _send('ack', p[6] as int, '');
              break;
            case 'ack':
              final id = p[6] as int;
              if (id > 0 && id <= _sent) onAck(id);
              break;
            default:
              return;
          }
        }
      }
    } catch (_) {
      /* Drop malformed, unauthenticated or interrupted streams. */
    } finally {
      timeout.cancel();
      _pending.remove(socket);
      socket.destroy();
      if (_active == socket) {
        _active = null;
        if (!_closed) onChange();
      }
    }
  }
}
