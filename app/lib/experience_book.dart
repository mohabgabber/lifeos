import 'dart:async';
import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';

import 'api.dart';

// Device storage is scoped to a member, origin and app. The owner opens this
// only behind the app grant. Drafts survive network failures and PIN relocks.
class ExperienceBook extends ChangeNotifier {
  ExperienceBook(
    LedgerApi api,
    String app,
    String member,
    this.call,
    this.active,
  ) : key =
          'experience-${sha256.convert(utf8.encode(jsonEncode([api.origin, app, member])))}' {
    if (member.isEmpty) {
      throw const ApiFailure('Reconnect to identify your account.');
    }
  }
  final String key;
  final Future<Json> Function(Json) call;
  final bool Function() active;
  final List<Json> heads = [];
  bool initialized = false, closed = false, syncing = false;
  Future<void> _writes = Future.value();
  Timer? retry, delay;
  String status = '';
  void draw() {
    if (!closed && active()) {
      notifyListeners();
    }
  }

  Future<void> open() async {
    try {
      final local = await LedgerApi.storage.read(key: key);
      if (closed || !active()) {
        return;
      }
      if (local != null) {
        heads.addAll(List<Json>.from(jsonDecode(local)));
      }
      initialized = true;
      draw();
      retry = Timer.periodic(
        const Duration(seconds: 40),
        (_) => unawaited(refresh()),
      );
      await refresh();
    } catch (_) {
      status = 'Could not read saved work. Reopen to retry.';
      draw();
    }
  }

  Future<void> persist() {
    final content = jsonEncode(heads);
    return _writes = _writes.then((_) async {
      try {
        await LedgerApi.storage.write(key: key, value: content);
      } catch (_) {
        status = 'Device save failed. Check free space and reconnect.';
        draw();
      }
    });
  }

  Json? get(String id) =>
      heads.where((v) => v['id'] == id).firstOrNull?['state'];
  String save(String id, Json state) {
    if (!initialized || closed || !active()) {
      return id;
    }
    if (id.isEmpty) {
      id = requestKey();
    }
    final prior = heads.where((v) => v['id'] == id).firstOrNull;
    final record = <String, dynamic>{
      'id': id,
      'base': prior == null
          ? ''
          : prior['pending'] == true
          ? prior['base']
          : prior['head'],
      'head': requestKey(),
      'pending': true,
      'state': jsonDecode(
        jsonEncode({
          ...state,
          'updated': DateTime.now().millisecondsSinceEpoch,
        }),
      ),
    };
    heads.remove(prior);
    heads.insert(0, record);
    status = 'Saving…';
    unawaited(persist());
    delay?.cancel();
    delay = Timer(
      const Duration(milliseconds: 550),
      () => unawaited(refresh()),
    );
    draw();
    return id;
  }

  Future<void> refresh() async {
    if (syncing || closed || !active() || !initialized) {
      return;
    }
    syncing = true;
    try {
      do {
        final sent = heads.where((x) => x['pending'] == true).firstOrNull;
        final reply = await call({
          if (sent != null) 'save': Json.of(sent)..remove('pending'),
        });
        if (closed || !active()) {
          return;
        }
        final remote = List<Json>.from(reply['heads']);
        if (sent != null) {
          final accepted = remote.firstWhere((x) => x['head'] == sent['head']);
          final latest = heads.where((x) => x['id'] == sent['id']).firstOrNull;
          // Preserve the local ID on divergence by remapping only the visible
          // selection through the saved head. Never overwrite the other branch.
          if (latest != null && latest['head'] != sent['head']) {
            latest['id'] = accepted['id'];
            latest['base'] = sent['head'];
          } else {
            heads.remove(sent);
          }
          if (accepted['id'] != sent['id']) {
            onFork?.call(sent['id'], accepted['id']);
          }
        }
        heads.removeWhere((x) => x['pending'] != true);
        heads.addAll(
          remote.where((x) => !heads.any((h) => h['id'] == x['id'])).toList(),
        );
        heads.sort(
          (a, b) => ((b['state']['updated'] as int?) ?? 0).compareTo(
            (a['state']['updated'] as int?) ?? 0,
          ),
        );
        status = '';
        await persist();
        draw();
      } while (!closed && active() && heads.any((x) => x['pending'] == true));
    } catch (_) {
      status = 'Sync pending · Reconnect to retry';
      draw();
    } finally {
      syncing = false;
    }
  }

  void Function(String, String)? onFork;
  @override
  void dispose() {
    closed = true;
    retry?.cancel();
    delay?.cancel();
    super.dispose();
  }
}
