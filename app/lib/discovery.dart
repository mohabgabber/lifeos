import 'dart:async';
import 'dart:convert';
import 'dart:isolate';

typedef Document = Map<String, dynamic>;

final _marks = RegExp(r'[ً-ٟـ]');
final _spaces = RegExp(r'[^\p{L}\p{N}]+', unicode: true);
final _digits = RegExp('[٠-٩]');
String foldTitle(String s) => s
    .toLowerCase()
    .replaceAll(_marks, '')
    .replaceAll(RegExp('[أإآ]'), 'ا')
    .replaceAll('ى', 'ي')
    .replaceAll('ة', 'ه')
    .replaceAllMapped(_digits, (m) => (m[0]!.codeUnitAt(0) - 1632).toString())
    .replaceAll(_spaces, ' ')
    .trim();

bool nearWord(String q, String w) {
  if (q.length < 5 ||
      q.length > 48 ||
      (q.length - w.length).abs() > 1 ||
      RegExp('[0-9]').hasMatch(q)) {
    return false;
  }
  if (q.length > w.length) return nearWord(w, q);
  var i = 0;
  while (i < q.length && q[i] == w[i]) {
    i++;
  }
  if (i == q.length) return true;
  if (q.length < w.length) return q.substring(i) == w.substring(i + 1);
  return q.substring(i + 1) == w.substring(i + 1) ||
      (i + 1 < w.length &&
          q[i + 1] == w[i] &&
          q[i] == w[i + 1] &&
          q.substring(i + 2) == w.substring(i + 2));
}

class _Entry {
  final Document raw;
  final String title, terms;
  final List<String> paragraphs;
  _Entry(this.raw)
    : title = foldTitle(raw['title'] as String),
      terms = foldTitle(raw['terms'] as String? ?? ''),
      paragraphs = (raw['paragraphs'] as List? ?? const [])
          .whereType<String>()
          .map(foldTitle)
          .toList();
}

class DiscoveryIndex {
  final _pages = <String, List<_Entry>>{};
  void put(String key, String data) {
    final list = (jsonDecode(data) as List).whereType<Document>();
    _pages[key] = [
      for (final row in list)
        if (row['title'] is String &&
            row['hidden'] != true &&
            row['concealed'] != true)
          _Entry(row),
    ];
  }

  void forget(String app) =>
      _pages.removeWhere((k, v) => k.startsWith('$app/'));
  List<Document> find(String input, List<String> apps) {
    final query = foldTitle(input);
    if (query.length < 2 || query.length > 300) return [];
    final words = query.split(' ');
    final buckets = List.generate(6, (_) => <Document>[]);
    final similar = <String, bool>{};
    bool approximate(String word) =>
        similar.putIfAbsent(word, () => nearWord(query, word));
    for (final page in _pages.entries) {
      final app = page.key.split('/').first;
      if (!apps.contains(app)) continue;
      for (final item in page.value) {
        final t = item.title;
        var tier = t == query
            ? 0
            : t.startsWith(query)
            ? 1
            : t.contains(query)
            ? 2
            : item.terms.contains(query) ||
                  words.every((w) => t.contains(w) || item.terms.contains(w))
            ? 3
            : 5;
        var paragraph = -1;
        if (item.paragraphs.isNotEmpty) {
          paragraph = item.paragraphs.indexWhere((p) => p.contains(query));
          if (paragraph >= 0 && tier > 4) tier = 4;
        }
        if (buckets[tier].length >= 80) continue;
        if (tier == 5 &&
            (query.length < 5 ||
                words.length > 1 ||
                !t.split(' ').any(approximate))) {
          continue;
        }
        final row = Map<String, dynamic>.of(item.raw)
          ..remove('terms')
          ..remove('paragraphs');
        row['app'] = app;
        if (paragraph >= 0) row['position'] = paragraph;
        buckets[tier].add(row);
      }
    }
    return buckets.expand((e) => e).take(80).toList();
  }
}

// Keep decrypted lesson paragraphs and normalization work off the UI isolate.
// The worker is discarded on lock, account change and memory pressure.
void _worker(SendPort parent) {
  final input = ReceivePort(), data = DiscoveryIndex();
  parent.send(input.sendPort);
  input.listen((dynamic message) {
    final args = message as List;
    final reply = args.first as SendPort;
    try {
      switch (args[1]) {
        case 'put':
          data.put(args[2], args[3]);
          reply.send(true);
        case 'forget':
          data.forget(args[2]);
          reply.send(true);
        case 'find':
          reply.send(data.find(args[2], args[3]));
      }
    } catch (_) {
      reply.send(null);
    }
  });
}

class DiscoveryWorker {
  Isolate? _isolate;
  Future<SendPort>? _ready;
  int _epoch = 0;
  void close() {
    _epoch++;
    _isolate?.kill(priority: Isolate.immediate);
    _isolate = null;
    _ready = null;
  }

  Future<SendPort> _start() async {
    final stamp = _epoch;
    final receive = ReceivePort();
    try {
      final instance = await Isolate.spawn(_worker, receive.sendPort);
      if (stamp != _epoch) {
        instance.kill();
        throw StateError('Search closed');
      }
      _isolate = instance;
      return await receive.first.timeout(const Duration(seconds: 4))
          as SendPort;
    } finally {
      receive.close();
    }
  }

  Future<dynamic> run(List<Object> args) async {
    final receive = ReceivePort();
    try {
      final port = await (_ready ??= _start());
      port.send([receive.sendPort, ...args]);
      return await receive.first.timeout(const Duration(seconds: 5));
    } finally {
      receive.close();
    }
  }
}
