part of 'atlas.dart';

const _layers = [
  'Borders',
  'Coasts',
  'Places',
  'Rule',
  'Culture',
  'Exchange',
  'Movement',
  'Grid',
];
String dateLabel(int year) => "${year.abs()} ${year < 0 ? 'BCE' : 'CE'}";
int _index(int y) => y < 0 ? y + 1 : y;
int _year(int n) => n <= 0 ? n - 1 : n;
int? parseAtlasYear(String text) {
  final m = RegExp(
    r'^(-?)(\d{1,4})\s*(bce?|ce|ad)?$',
    caseSensitive: false,
  ).firstMatch(text.trim());
  if (m == null || m[1] == '-' && m[3] != null) return null;
  final n =
      int.parse(m[2]!) *
      (m[1] == '-' || m[3]?.toLowerCase().startsWith('b') == true ? -1 : 1);
  return n >= -3000 && n <= 2000 && n != 0 ? n : null;
}

int nearestYear(List<int> list, int y) => list.reduce(
  (a, b) =>
      (_index(y) - _index(b)).abs() < (_index(y) - _index(a)).abs() ? b : a,
);
bool _in(Json item, int y) => y >= item['from'] && y <= item['to'];
int atlasYearDistance(int first, int second) =>
    (_index(first) - _index(second)).abs();
({String name, List<Json> events}) atlasAtDate(
  Json place,
  int year,
  Set<String> layers,
) {
  if (!_in(place, year)) return (name: '', events: <Json>[]);
  return (
    name: _city(place, year),
    events: rows(place['events'])
        .where((e) => layers.contains(e['layer']) && _in(e, year))
        .toList(),
  );
}

String _period(Json item) {
  final end = item['to'] == item['from'] ? '' : ' – ${dateLabel(item['to'])}';
  return '${item["approx"] == true ? "c. " : ""}${dateLabel(item["from"])}$end';
}

String _city(Json p, int y) {
  for (final n in rows(p['names'])) {
    if (_in(n, y)) return n['name'];
  }
  if (p['id'] == 'istanbul') {
    if (y < 330) return 'Byzantium';
    if (y <= 1453) return 'Constantinople';
    if (y < 1930) return 'Constantinople / Istanbul';
  }
  if (p['id'] == 'xian' && y <= 907) return 'Chang’an';
  return p['name'];
}

String _normalized(String name) => name
    .toLowerCase()
    .replaceAll(RegExp("[’'\\s]"), '')
    .replaceAll(RegExp('[áàâä]'), 'a')
    .replaceAll(RegExp('[éèêë]'), 'e')
    .replaceAll(RegExp('[íìîï]'), 'i')
    .replaceAll(RegExp('[óòôö]'), 'o')
    .replaceAll(RegExp('[úùûü]'), 'u')
    .replaceAll('ñ', 'n')
    .replaceAll(RegExp(r'[\u0300-\u036f]'), '');

// Public map data is reusable across sessions. Private bookmarks are only
// available inside an unlocked Atlas session and never written to this cache.
Json checkedAtlasPack(String text, Json meta) {
  final bytes = utf8.encode(text);
  if (bytes.length != meta['size'] ||
      sha256.convert(bytes).toString() != meta['hash']) {
    throw const ApiFailure(
      'Map verification failed. Download this region again.',
    );
  }
  final data = jsonDecode(text) as Json;
  if (data['version'] != meta['version'] ||
      data['region']['id'] != meta['id']) {
    throw const ApiFailure('The map version changed. Refresh the catalog.');
  }
  return data;
}

class _MapStore {
  Future<File> file(Json meta) async {
    final name = meta['id'] as String;
    if (!RegExp(r'^[a-z]{1,20}$').hasMatch(name)) throw const FormatException();
    final dir = await getApplicationSupportDirectory();
    return File('${dir.path}/atlas-$name.json');
  }

  Future<Set<String>> installed(List<Json> packs) async {
    final out = <String>{};
    for (final pack in packs) {
      if (await (await file(pack)).exists()) out.add(pack['id']);
    }
    return out;
  }

  Future<void> delete(Json meta) async {
    final target = await file(meta);
    if (await target.exists()) await target.delete();
  }

  Future<Json> fetch(
    ModuleSession session,
    Json meta, {
    bool download = false,
  }) async {
    final target = await file(meta);
    if (!download && await target.exists()) {
      try {
        return checkedAtlasPack(await target.readAsString(), meta);
      } on ApiFailure {
        await delete(meta);
      } on FormatException {
        await delete(meta);
      }
    }
    final text =
        (await session.call('pack', {'region': meta['id']}))['pack'] as String;
    final result = checkedAtlasPack(text, meta);
    if (download) {
      final staging = File('${target.path}.tmp');
      await staging.writeAsString(text, flush: true);
      await staging.rename(target.path);
    }
    return result;
  }
}

// Keep the row index instead of materializing every polygon on a search.
typedef _Occurrence = ({int date, int index, String group});
typedef AtlasRegionHit = ({
  String name,
  int date,
  int index,
  int count,
  int rank,
  int distance,
});

class AtlasRegionIndex {
  AtlasRegionIndex(List<int> years, Json maps) {
    for (final date in years) {
      final list = maps['$date'] as List;
      for (final (index, row) in list.indexed) {
        final name = row[0] as String;
        final label = _labels.putIfAbsent(
          name,
          () => (key: _normalized(name), entries: <_Occurrence>[]),
        );
        label.entries.add((
          date: date,
          index: index,
          group: _normalized(row[1]),
        ));
      }
    }
  }
  final _labels = <String, ({String key, List<_Occurrence> entries})>{};

  List<int> dates(String name) =>
      _labels[name]?.entries.map((e) => e.date).toSet().toList() ?? [];
  List<AtlasRegionHit> search(String text, int year) {
    final q = _normalized(text);
    if (q.isEmpty) return [];
    final hits = <AtlasRegionHit>[];
    for (final item in _labels.entries) {
      final label = item.value, key = label.key;
      final direct = key.contains(q);
      final matches = direct
          ? label.entries
          : label.entries.where((e) => e.group.contains(q)).toList();
      if (matches.isEmpty) continue;
      int distance(_Occurrence e) => atlasYearDistance(year, e.date);
      final nearest = matches.reduce(
        (a, b) => distance(b) < distance(a) ? b : a,
      );
      hits.add((
        name: item.key,
        date: nearest.date,
        index: nearest.index,
        rank: key == q
            ? 0
            : key.startsWith(q)
            ? 1
            : direct
            ? 2
            : 3,
        distance: distance(nearest),
        count: matches.map((e) => e.date).toSet().length,
      ));
    }
    hits.sort((a, b) {
      if (a.rank != b.rank) return a.rank.compareTo(b.rank);
      if (a.distance != b.distance) return a.distance.compareTo(b.distance);
      return a.name.compareTo(b.name);
    });
    return hits;
  }
}
