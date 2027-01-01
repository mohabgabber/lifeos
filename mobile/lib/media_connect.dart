import 'dart:async';
import 'dart:io' show WebSocket;
import 'dart:math' as math;

import 'package:flutter/foundation.dart' show listEquals;

import 'api.dart';

String playbackNonce() {
  final rng = math.Random.secure();
  return List.generate(
    4,
    (_) => rng.nextInt(1 << 30).toRadixString(36),
  ).join('-');
}

List<String> queueOccurrences(
  List<String> ids,
  List<String> prior,
  List<String> keys, {
  int? currentIndex,
  int? newIndex,
}) {
  final available = <String, List<String>>{};
  final keep =
      currentIndex != null &&
      newIndex != null &&
      currentIndex >= 0 &&
      newIndex >= 0 &&
      currentIndex < keys.length &&
      currentIndex < prior.length &&
      newIndex < ids.length &&
      ids[newIndex] == prior[currentIndex];
  for (var i = prior.length - 1; i >= 0; i--) {
    if ((keep && currentIndex == i) || i >= keys.length) {
      continue;
    }
    (available[prior[i]] ??= []).add(keys[i]);
  }
  return [
    for (final (i, id) in ids.indexed)
      if (keep && newIndex == i)
        keys[currentIndex]
      else if (available[id]?.isNotEmpty == true)
        available[id]!.removeLast()
      else
        playbackNonce(),
  ];
}

double contextRewind(double at, Duration paused) {
  final seconds = paused.inSeconds;
  if (seconds < 60 || at <= 0) {
    return 0;
  }
  final rewind = seconds <= 300
      ? 3 * (seconds - 60) / 240
      : 3 + 17 * math.log(seconds / 300) / math.log(864);
  return math.min(at, rewind.clamp(0.0, 20.0).toDouble());
}

class MediaConnect {
  MediaConnect({
    required this.label,
    required this.send,
    required this.enabled,
    required this.sample,
    required this.apply,
    required this.changed,
    required this.prepare,
    required this.release,
    this.align,
    this.stopAfterFailure,
    this.offerRetry,
    this.events,
    this.app,
    required this.resume,
    required this.commit,
    required this.discard,
    required this.message,
  });
  final String label;
  final LedgerApi? events;
  final String? app;
  WebSocket? wire;
  bool opening = false, refreshPending = false;
  Timer? _handshakeTimer;
  Completer<WebSocket?>? _handshake;
  int nextTry = 0;
  final Stopwatch running = Stopwatch()..start();

  void detach() {
    _handshakeTimer?.cancel();
    final attempt = _handshake;
    if (attempt != null && !attempt.isCompleted) {
      attempt.complete(null);
    }
    final previous = wire;
    wire = null;
    if (previous != null) {
      unawaited(previous.close().then<void>((_) {}).catchError((Object _) {}));
    }
  }

  Future<void> subscribe() async {
    final api = events;
    if (api == null ||
        app == null ||
        opening ||
        wire != null ||
        !enabled() ||
        running.elapsedMilliseconds < nextTry ||
        !api.origin.startsWith('https://') ||
        api.token.isEmpty) {
      return;
    }
    final stamp = generation, key = api.token;
    opening = true;
    nextTry = running.elapsedMilliseconds + 20000;
    final uri = Uri.parse(api.origin)
        .replace(scheme: 'wss', path: '/api/v1/$app/events');
    // Unlike Future.timeout this timer can be cancelled synchronously when
    // the player is disposed, access changes or room playback takes over.
    final attempt = _handshake = Completer<WebSocket?>();
    _handshakeTimer = Timer(const Duration(seconds: 6), () {
      if (!attempt.isCompleted) {
        attempt.complete(null);
      }
    });
    try {
      unawaited(
        WebSocket.connect(
          uri.toString(),
          headers: {'Authorization': 'Bearer $key'},
        ).then<void>(
          (socket) {
            if (attempt.isCompleted) {
              unawaited(
                socket.close().then<void>((_) {}).catchError((Object _) {}),
              );
            } else {
              attempt.complete(socket);
            }
          },
          onError: (Object _) {
            if (!attempt.isCompleted) {
              attempt.complete(null);
            }
          },
        ),
      );
      final socket = await attempt.future;
      if (socket == null) {
        return;
      }
      bool current() => generation == stamp && enabled() && api.token == key;
      if (!current()) {
        await socket.close();
        return;
      }
      wire = socket;
      socket.pingInterval = const Duration(seconds: 20);
      void ended() {
        if (wire == socket) {
          nextTry = running.elapsedMilliseconds + 5000;
          detach();
        }
      }

      socket.listen(
        (event) {
          if (wire != socket) {
            return;
          }
          if (!current()) {
            ended();
            return;
          }
          if (event == 'changed') {
            if (busy) {
              refreshPending = true;
            } else {
              unawaited(poll());
            }
          }
        },
        onDone: ended,
        onError: (Object _) => ended(),
        cancelOnError: true,
      );
    } catch (_) {
      // Older services and networks without websocket support keep polling.
    } finally {
      _handshakeTimer?.cancel();
      _handshakeTimer = null;
      _handshake = null;
      opening = false;
    }
  }

  final Future<Json> Function(Json) send;
  final bool Function() enabled;
  final Json? Function() sample;
  final Future<void> Function(Json) apply, prepare, commit;
  final Future<void> Function(Json)? align;
  final Future<bool> Function(Json)? stopAfterFailure;
  String _committed = '', _stopped = '';
  int _moveUntil = 0;
  Json? _releasedSnapshot;

  final Future<void> Function() release, resume, discard;
  final void Function(String, void Function())? offerRetry;
  final void Function(String) message;
  String _target = '', _targetItem = '', _targetEntry = '';
  void _retryMove(String reason) {
    final item = _targetItem,
        entry = _targetEntry,
        target = _target,
        stamp = generation;
    if (offerRetry == null || target.isEmpty) {
      message(reason);
      return;
    }
    offerRetry!(reason, () async {
      if (!enabled() || generation != stamp) {
        return;
      }
      await poll();
      if (!enabled() || generation != stamp) {
        return;
      }
      if (view['item'] != item ||
          view['occurrence'] != entry ||
          view['owner'] == target ||
          !devices.any(
            (d) => d['device'] == target && d['available'] == true,
          )) {
        message('Playback changed. Reopen the device picker.');
        return;
      }
      await command('move', target: target);
    });
  }

  final void Function() changed;
  Json view = {};
  String ack = '', preparing = '', released = '', offered = '', watching = '';
  bool needSnapshot = false;
  bool failed = false, busy = false, reconnecting = false;
  final Stopwatch age = Stopwatch()..start();
  Timer? clock;
  int generation = 0;
  bool get remote =>
      released.isEmpty &&
      view['owner'] != null &&
      view['owner'] != '' &&
      view['owner'] != view['device'] &&
      view['state'] != null;
  bool get moving => preparing.isNotEmpty || released.isNotEmpty;
  Json? get state => view['state'] as Json?;
  List<Json> get devices => (view['devices'] as List? ?? []).cast<Json>();
  double get position {
    final data = state;
    if (data == null || data['live'] == true) {
      return 0;
    }
    final p = (data['queue']['position'] as num).toDouble();
    final delta = (age.elapsedMilliseconds + (view['ageMs'] as int? ?? 0))
        .clamp(0, 8000);
    final value =
        p +
        (data['playing'] == true ? delta * (data['speed'] as num) / 1000 : 0);
    final duration = (data['duration'] as num).toDouble();
    return duration > 0 ? math.min(value, duration) : value;
  }

  void start() {
    clock?.cancel();
    clock = Timer.periodic(const Duration(milliseconds: 250), (t) {
      if (!enabled()) {
        detach();
        return;
      }
      if (wire == null) {
        unawaited(subscribe());
      }
      if (busy) {
        return;
      }
      final cadence = wire != null
          ? (devices.length > 1 ? 5 : 12)
          : (devices.length > 1 ? 1 : 4);
      if (moving ||
          watching.isNotEmpty ||
          ack.isNotEmpty ||
          t.tick % cadence == 0) {
        unawaited(poll());
      } else if (remote && state?['playing'] == true && !reconnecting) {
        changed();
      }
    });
    unawaited(poll());
  }

  Future<Json> request(Json body) =>
      send({'name': label, ...body}).timeout(const Duration(seconds: 5));

  bool supports(String action) =>
      (view['capabilities'] as List?)?.contains(action) ?? true;

  Future<Json> sendOnce(Json payload) async {
    final stamp = generation;
    try {
      return await request(payload).timeout(const Duration(seconds: 2));
    } catch (error) {
      if (error is ApiFailure && !error.network ||
          !enabled() ||
          generation != stamp ||
          payload['session'] != view['session']) {
        rethrow;
      }
      // A lost response is ambiguous. Resend with the same nonce so an
      // already delivered command gets its receipt instead of playing twice.
      return request(payload);
    }
  }

  Future<void> command(
    String action, {
    double value = 0,
    String target = '',
    Json? payload,
  }) async {
    if (moving) {
      message('Waiting for the other device to confirm playback.');
      return;
    }
    if (!enabled() ||
        reconnecting ||
        view['session'] == null ||
        view['session'] == '') {
      message('Open the player on the other device and reconnect.');
      return;
    }
    if (!supports(action)) {
      message('This player does not support that action.');
      return;
    }
    final nonce = playbackNonce();
    final stamp = generation;
    if (action == 'move') {
      _target = target;
      _targetItem = view['item'] ?? '';
      _targetEntry = view['occurrence'] ?? '';
    }
    try {
      await sendOnce({
        'action': action,
        'session': view['session'],
        'item': view['item'],
        'occurrence': view['occurrence'],
        'revision': view['queueRevision'],
        'nonce': nonce,
        'target': target,
        'value': value,
        'state': ?payload,
      });
      if (generation != stamp || !enabled()) {
        return;
      }
      watching = nonce;
      if (action == 'move') {
        offered = nonce;
      }
      unawaited(poll());
    } catch (e) {
      if (generation == stamp && enabled()) {
        final reason = e is ApiFailure
            ? e.reason
            : 'Open the player on the other device.';
        if (action == 'move') {
          _retryMove(reason);
        } else {
          message(reason);
        }
      }
    }
  }

  bool _sameOutput(Json? state, Json snapshot) {
    if (state == null) {
      return false;
    }
    final Json q = state['queue'], expected = snapshot['queue'];
    return q['index'] == expected['index'] &&
        listEquals(q['ids'] as List?, expected['ids'] as List?) &&
        listEquals(q['entries'] as List?, expected['entries'] as List?);
  }

  // Acceptance grants the destination exclusive use. Keep the previous
  // decoder paused until this decoder reports real timeline progress.
  // A lost acknowledgement can retry, but adoption only happens once.
  Future<void> _verifyOutput(
    String id,
    Json snapshot,
    bool Function() valid,
  ) async {
    if (!valid() || preparing != id || view['owner'] != view['device']) {
      return;
    }
    final session = view['session'];
    bool current() => valid() && preparing == id && view['session'] == session;
    if (_committed != id) {
      _committed = id;
      try {
        await commit(snapshot).timeout(const Duration(seconds: 5));
      } on TimeoutException {
        // A timeout cannot prove that a controller stopped. Poll this
        // session again and never grant a second output by assumption.
        return;
      } catch (_) {
        if (!current()) {
          return;
        }
      }
    }
    if (!current()) {
      return;
    }
    final initial = (snapshot['queue']['position'] as num).toDouble();
    final until = running.elapsedMilliseconds + 3800;
    while (current() && _stopped != id) {
      final value = sample();
      if (_sameOutput(value, snapshot) && value != null) {
        final advanced =
            (value['queue']['position'] as num).toDouble() > initial + .05;
        final expired =
            (snapshot['deadline'] ?? 0) > 0 &&
            snapshot['deadline'] <= DateTime.now().millisecondsSinceEpoch;
        if ((value['playing'] == true &&
                (advanced || snapshot['live'] == true)) ||
            (value['playing'] != true &&
                (snapshot['playing'] != true || expired))) {
          final ok = await request({
            'action': 'confirmed',
            'session': session,
            'nonce': id,
            'state': value,
          });
          if (!current()) {
            return;
          }
          view = ok;
          preparing = '';
          changed();
          return;
        }
      }
      if (running.elapsedMilliseconds >= until) {
        break;
      }
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    if (!current()) {
      return;
    }
    if (_stopped != id) {
      if (await stopAfterFailure
                  ?.call(snapshot)
                  .timeout(const Duration(seconds: 2)) !=
              true ||
          !current()) {
        message(
          'Playback could not be confirmed. Check this player before retrying.',
        );
        return;
      }
      _stopped = id;
    }
    await request({'action': 'stopped', 'session': session, 'nonce': id});
    if (current()) {
      message('This output stopped. Checking the original device.');
    }
  }

  Future<void> poll() async {
    if (busy || !enabled()) {
      return;
    }
    busy = true;
    final stamp = generation;
    bool valid() => stamp == generation && enabled();
    try {
      if (moving && running.elapsedMilliseconds > _moveUntil) {
        // No fresh proof of ownership. Leave playback paused and let a
        // new full poll reconcile the currently authorized device.
        if (preparing.isNotEmpty) {
          await discard().timeout(const Duration(seconds: 2));
        }
        if (!valid()) {
          return;
        }
        preparing = released = '';
        _releasedSnapshot = null;
        needSnapshot = true;
        message('Transfer timed out. Reconnect to check the active device.');
      }
      final local = !remote && !moving && !needSnapshot ? sample() : null;
      final pending = watching;
      final previous = view;
      final prior = previous['state']?['queue'] as Json?;
      final known =
          !needSnapshot &&
          prior != null &&
          previous['session'] != null &&
          previous['session'] != '';
      final publish = local?['queue'] as Json?;
      final compact =
          known &&
          publish != null &&
          previous['owner'] == previous['device'] &&
          listEquals(prior['ids'] as List?, publish['ids'] as List?) &&
          listEquals(prior['entries'] as List?, publish['entries'] as List?);
      final result = await request({
        if (known) 'session': previous['session'],
        if (known) 'revision': previous['queueRevision'],
        if (compact) 'compact': true,
        'action': 'poll',
        'ack': ack,
        'failure': failed,
        'nonce': pending,
        if (local != null)
          'state': compact
              ? {
                  ...local,
                  'queue': Json.of(publish)
                    ..remove('ids')
                    ..remove('entries'),
                }
              : local,
      });
      if (!valid()) {
        return;
      }
      if (result['compact'] == true) {
        if (!known ||
            previous['session'] != result['session'] ||
            previous['queueRevision'] != result['queueRevision']) {
          needSnapshot = true;
          return;
        }
        final Json q = result['state']['queue'];
        q['ids'] = prior['ids'];
        if (prior['entries'] != null) {
          q['entries'] = prior['entries'];
        }
      }
      needSnapshot = false;
      ack = '';
      failed = false;
      view = result;
      age.reset();
      final update =
          reconnecting ||
          previous['session'] != result['session'] ||
          previous['queueRevision'] != result['queueRevision'] ||
          previous['state']?['playing'] != state?['playing'] ||
          previous['devices']?.length != devices.length;
      reconnecting = false;
      if (pending.isNotEmpty &&
          pending == watching &&
          result['status'] != 'pending') {
        watching = '';
        if (result['status'] != 'applied' && result['status'] != 'superseded') {
          if (offered == pending) {
            _retryMove('Playback did not move. Check the other device.');
          } else {
            message('Control expired. Reconnect to the player.');
          }
        } else if (offered == pending && result['status'] == 'applied') {
          message('Playback moved to ${result['label']}.');
        }
        if (offered == pending) {
          offered = '';
        }
      }
      final transfer = result['transfer'] as Json?;
      if (transfer != null) {
        final id = transfer['nonce'] as String;
        final Json snapshot = transfer['state'];
        final receiver = transfer['to'] == result['device'];
        var awaitingAcceptance = false;
        try {
          if (receiver && transfer['stage'] == 'prepare' && preparing != id) {
            preparing = id;
            _moveUntil = running.elapsedMilliseconds + 42000;
            await prepare(snapshot).timeout(const Duration(seconds: 15));
            if (!valid()) {
              return;
            }
            await request({'action': 'ready', 'nonce': id});
          } else if (!receiver &&
              transfer['stage'] == 'release' &&
              released != id) {
            final finalState = sample();
            if (finalState == null) {
              throw StateError('Player changed');
            }
            released = id;
            _releasedSnapshot = finalState;
            _moveUntil = running.elapsedMilliseconds + 36000;
            await release();
            if (!valid()) {
              return;
            }
            await request({
              'action': 'released',
              'nonce': id,
              'state': finalState,
            });
          } else if (receiver &&
              transfer['stage'] == 'commit' &&
              preparing == id) {
            // The final position can change during preparation. Check it
            // while muted, before the server retires the original lease.
            await align?.call(snapshot).timeout(const Duration(seconds: 4));
            if (!valid() || preparing != id) {
              return;
            }
            awaitingAcceptance = true;
            final accepted = await request({
              'action': 'accepted',
              'nonce': id,
              'verify': true,
            });
            if (!valid()) {
              return;
            }
            awaitingAcceptance = false;
            view = accepted;
            if (accepted['transfer']?['stage'] == 'verify') {
              await _verifyOutput(id, snapshot, valid);
            } else {
              // Older servers commit immediately.
              preparing = '';
              await commit(snapshot);
              if (valid()) {
                changed();
              }
            }
          } else if (receiver &&
              transfer['stage'] == 'verify' &&
              preparing == id) {
            await _verifyOutput(id, snapshot, valid);
          } else if (!receiver &&
              transfer['stage'] == 'recover' &&
              released == id) {
            final local = sample();
            if (local == null ||
                local['playing'] == true ||
                !_sameOutput(local, snapshot)) {
              return;
            }
            final recovered = await request({
              'action': 'recover',
              'session': view['session'],
              'nonce': id,
              'state': local,
            });
            if (!valid()) {
              return;
            }
            view = recovered;
            if (view['owner'] == view['device'] && released == id) {
              released = '';
              _releasedSnapshot = null;
              if (_sameOutput(sample(), snapshot)) {
                await resume();
              }
              message('Playback returned to this device.');
              changed();
            }
          }
        } catch (error) {
          if (!valid()) {
            return;
          }
          if (awaitingAcceptance &&
                  (error is TimeoutException ||
                      error is ApiFailure && error.network) ||
              transfer['stage'] == 'verify' ||
              transfer['stage'] == 'recover' ||
              _committed == id) {
            needSnapshot = true;
            return;
          }
          if (receiver && transfer['stage'] == 'prepare') {
            await discard();
            preparing = '';
          }
          message('Could not transfer playback. Check access and retry.');
          await request({'action': 'decline', 'nonce': id});
        }
      } else {
        if (preparing.isNotEmpty) {
          preparing = '';
          // A completed confirmation or an expired lease must not
          // re-adopt a decoder, even if its response was lost.
          await discard();
        }
        if (released.isNotEmpty) {
          released = '';
          final prior = _releasedSnapshot;
          _releasedSnapshot = null;
          if (!remote &&
              state != null &&
              prior != null &&
              _sameOutput(sample(), prior) &&
              _sameOutput(state, prior)) {
            await resume();
          }
        }
      }
      if (!valid()) {
        return;
      }
      final cmd = result['command'] as Json?;
      if (cmd != null && !remote && !moving) {
        ack = cmd['nonce'];
        final localNow = sample();
        final q = localNow?['queue'];
        if (q == null ||
            q['ids'][q['index']] != cmd['item'] ||
            (q['entries']?[q['index']] ?? cmd['item']) != cmd['occurrence']) {
          failed = true;
        } else {
          try {
            await apply(cmd);
          } catch (_) {
            failed = true;
          }
        }
      }
      if (valid() && ack.isNotEmpty) {
        // Piggy-back fresh state on the acknowledgement immediately.
        scheduleMicrotask(poll);
      }
      if (valid() && (update || remote || previous['owner'] != view['owner'])) {
        changed();
      }
    } catch (e) {
      if (!valid()) {
        return;
      }
      if (e is ApiFailure && e.code == 409) {
        needSnapshot = true;
      }
      if (e is ApiFailure && [401, 403, 423].contains(e.code)) {
        clear();
        changed();
      } else if (age.elapsed.inSeconds >= 3 && !reconnecting) {
        reconnecting = true;
        changed();
      } else if (age.elapsed.inSeconds >= 12 && remote && !moving) {
        view = {};
        changed();
        message('Player unavailable. Reopen the app on the other device.');
      }
    } finally {
      busy = false;
      if (refreshPending && valid()) {
        refreshPending = false;
        scheduleMicrotask(poll);
      }
    }
  }

  void withdraw() {
    if (view['device'] != null) {
      unawaited(
        request({
          'action': 'withdraw',
          'session': view['session'],
          'ack': ack,
          'failure': failed,
        }).then<void>((_) {}).catchError((Object _) {}),
      );
    }
  }

  void suspendForRoom() {
    withdraw();
    generation++;
    detach();
    refreshPending = false;
    view = {};
    preparing = released = offered = watching = ack = '';
    _committed = _stopped = _target = _targetItem = _targetEntry = '';
    _releasedSnapshot = null;
    needSnapshot = reconnecting = failed = false;
    unawaited(discard().catchError((Object _) {}));
    // The idle timer checks enabled() before doing any work. It reconnects
    // only when the player has left the room and still has a current grant.
  }

  void clear() {
    generation++;
    detach();
    refreshPending = false;
    clock?.cancel();
    view = {};
    preparing = released = offered = watching = ack = '';
    _committed = _stopped = _target = _targetItem = _targetEntry = '';
    _releasedSnapshot = null;
    needSnapshot = reconnecting = failed = false;
    unawaited(discard().catchError((Object _) {}));
  }
}
