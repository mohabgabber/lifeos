import 'dart:async';
import 'dart:typed_data';

import 'api.dart';
import 'art_disk.dart';

typedef PodcastCoverFetch = Future<Uint8List> Function();

/// Session-local LRU above the encrypted disk cache. Reusing the byte object
/// lets MemoryImage reuse Flutter's decoded image on a second visit.
class PodcastArtCache {
  final LedgerApi api;
  PodcastArtCache(this.api);
  final _hot = <String, Uint8List>{};
  final _pending = <String, Future<Uint8List>>{};
  final _queue = <String, PodcastCoverFetch>{};
  final _visited = <String>{};
  int _bytes = 0, _generation = 0;
  String _token = '', _origin = '';
  bool _warming = false;
  Timer? _timer;

  void clear() {
    _timer?.cancel();
    _warming = false;
    _generation++;
    _hot.clear();
    _pending.clear();
    _queue.clear();
    _visited.clear();
    _bytes = 0;
    _token = '';
    _origin = '';
  }

  Uint8List? peek(String id) {
    if (_token != api.token || _origin != api.origin) {
      clear();
      _token = api.token;
      _origin = api.origin;
    }
    final data = _hot.remove(id);
    if (data != null) _hot[id] = data;
    return data;
  }

  Future<Uint8List> load(String id, PodcastCoverFetch fetch) {
    final hit = peek(id);
    if (hit != null) return Future.value(hit);
    _queue.remove(id);
    final stamp = _generation;
    return _pending.putIfAbsent(
      id,
      () => ArtDisk.read(api, id, fetch)
          .then((bytes) {
            if (stamp != _generation ||
                api.token != _token ||
                api.origin != _origin) {
              throw StateError('Music session ended');
            }
            _visited.add(id);
            _hot[id] = bytes;
            _bytes += bytes.length;
            while (_bytes > 12 * 1024 * 1024 || _hot.length > 300) {
              _bytes -= _hot.remove(_hot.keys.first)!.length;
            }
            return bytes;
          })
          .whenComplete(() {
            if (stamp == _generation) _pending.remove(id);
          }),
    );
  }

  // Visible rows bypass this single, paced background queue.
  void warm(Map<String, PodcastCoverFetch> feeds) {
    peek('');
    _queue.clear();
    _visited.retainAll(feeds.keys);
    feeds.forEach((id, fetch) {
      if (!_visited.contains(id) && !_pending.containsKey(id)) {
        _queue[id] = fetch;
      }
    });
    _schedule();
  }

  void _schedule() {
    if (_warming || _queue.isEmpty || _timer != null) return;
    final stamp = _generation;
    _timer = Timer(const Duration(milliseconds: 90), () async {
      _timer = null;
      if (_queue.isEmpty || _token != api.token || _origin != api.origin) {
        return;
      }
      if (_pending.length >= 3) {
        _schedule();
        return;
      }
      _warming = true;
      final key = _queue.keys.first;
      try {
        await load(key, _queue.remove(key)!);
      } catch (_) {
        // A failed prefetch must never block a foreground retry.
      } finally {
        if (stamp == _generation) {
          _warming = false;
          _schedule();
        }
      }
    });
  }
}
