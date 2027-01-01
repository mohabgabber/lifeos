import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:crypto/crypto.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'main.dart' show input, rows, number, reason, muted, mint, coral;
import 'private_module.dart';
import 'music.dart' show privateSheet;

part 'atlas_map.dart';
part 'atlas_data.dart';

class AtlasScreen extends StatelessWidget {
  const AtlasScreen({
    super.key,
    required this.api,
    required this.exit,
    required this.logout,
    required this.clear,
  });
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  Widget build(BuildContext context) => PrivateModule(
    api: api,
    name: 'atlas',
    title: 'Historical maps',
    embedded: true,
    exit: exit,
    logout: logout,
    clear: clear,
    builder: (s) => _Atlas(s),
  );
}

class _Atlas extends StatefulWidget {
  const _Atlas(this.s);
  final ModuleSession s;
  @override
  State<_Atlas> createState() => _AtlasState();
}

class _AtlasState extends State<_Atlas> {
  ModuleSession get s => widget.s;
  bool get active => mounted && s.active;
  _Chart? chart;
  final store = _MapStore();
  Set<String> layers = _layers.where((e) => e != 'Grid').toSet(), offline = {};
  List<Json> packs = [], marks = [];
  int year = 100, other = 0, tab = 0, stop = 0;
  _Camera camera = (center: const Offset(200, 58), span: 94.0);
  Json? tour;
  Object? focus;
  bool busy = false;
  String error = '';
  Timer? player;
  final query = TextEditingController();
  final sheet = DraggableScrollableController();
  Json get region => chart!.data['region'];
  @override
  void initState() {
    super.initState();
    unawaited(
      run(() async {
        await load();
        if (active && s.grant['pinEnabled'] != true) {
          tab = s.api.lastSection('atlas', tab);
        }
      }),
    );
  }

  @override
  void dispose() {
    player?.cancel();
    query.dispose();
    sheet.dispose();
    super.dispose();
  }

  void draw() {
    if (active) setState(() {});
  }

  Future<void> run(Future<void> Function() fn) async {
    if (busy || !active) return;
    busy = true;
    error = '';
    draw();
    try {
      await fn();
    } catch (e) {
      if (active) error = reason(e);
    } finally {
      busy = false;
      draw();
    }
  }

  void catalog(Json response) {
    packs = rows(response['packs']);
    marks = rows(response['marks']);
  }

  Future<void> load() async {
    final result = await s.call('catalog');
    if (!active) return;
    catalog(result);
    if (!packs.any((m) => m['id'] == 'world')) {
      throw const ApiFailure(
        'No world map available. Try refreshing the catalog.',
      );
    }
    offline = await store.installed(packs);
    if (!active) return;
    await regionPack('world');
    camera = (center: const Offset(200, 58), span: 94.0);
  }

  Future<void> regionPack(String id, {bool download = false}) async {
    final meta = packs.firstWhere((m) => m['id'] == id);
    final data = download
        ? await s.api.transfers.run(
            'atlas',
            'download',
            'Offline map',
            (job) async {
              final result = await store.fetch(s, meta, download: true);
              job.report((meta['size'] as num?)?.toInt() ?? 0);
              return result;
            },
            total: (meta['size'] as num?)?.toInt() ?? 0,
            valid: () => active,
          )
        : await store.fetch(s, meta);
    if (!active) return;
    if (download) {
      offline.add(id);
      return;
    }
    chart = _Chart(data);
    camera = _frame(meta);
    focus = tour = null;
    if (tab == 3) tab = 0;
  }

  void pause() {
    player?.cancel();
    player = null;
  }

  void timeline() {
    if (player != null) {
      pause();
      draw();
      return;
    }
    if (year == 2000) year = -3000;
    final reduced = MediaQuery.disableAnimationsOf(context);
    player = Timer.periodic(Duration(milliseconds: reduced ? 2700 : 1400), (_) {
      if (!active ||
          WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
        pause();
        draw();
        return;
      }
      next(1);
      if (year == 2000) {
        pause();
        draw();
      }
    });
    draw();
  }

  void setYear(int value, {bool secondary = false}) {
    if (!secondary) {
      year = value;
    } else {
      other = value;
    }
    tour = null;
    if (other != 0 && focus is Json) {
      pickedYear = year;
    } else {
      focus = null;
    }
    draw();
  }

  void next(int d) {
    final dates = chart!.years;
    final to = d > 0
        ? dates.where((y) => y > year).firstOrNull
        : dates.where((y) => y < year).lastOrNull;
    if (to != null) setYear(to);
  }

  Future<void> editYear({bool secondary = false}) async {
    pause();
    draw();
    final v = <String, dynamic>{'y': dateLabel(secondary ? other : year)};
    await privateSheet(
      context,
      secondary ? 'Compare with' : 'Go to year',
      (_) => [
        input(
          v,
          'y',
          'Year',
          check: (s) => parseAtlasYear(s) == null
              ? 'Use 3000 BCE to 2000 CE, skipping zero'
              : null,
        ),
        const Text('Examples include 500 BCE, 800 CE and 1492.'),
      ],
      () async {
        if (active) setYear(parseAtlasYear(v['y'])!, secondary: secondary);
      },
    );
  }

  Future<void> saveView() async {
    pause();
    draw();
    final v = <String, dynamic>{
      'title': '${region["name"]} · ${dateLabel(year)}',
    };
    await privateSheet(
      context,
      'Bookmark view',
      (_) => [
        input(
          v,
          'title',
          'Name',
          check: (s) => s.trim().isEmpty || s.runes.length > 100
              ? 'Use 1–100 characters'
              : null,
        ),
      ],
      () async {
        catalog(
          await s.call('save', {
            'mark': {
              'title': v['title'],
              'region': region['id'],
              'x': camera.center.dx,
              'y': camera.center.dy,
              'span': camera.span,
              'year': year,
              'other': other,
            },
          }),
        );
        draw();
      },
    );
  }

  void choose(Object value, int at, {bool visit = false}) {
    pause();
    focus = value;
    pickedYear = at;
    if (!visit) tour = null;
    select(0);
    if (visit) {
      year = at;
      camera = value is Json
          ? _frame(value)
          : chart!.regionFrame(value as _StateShape, at, other);
    }
    draw();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active && sheet.isAttached) {
        sheet.animateTo(
          .48,
          duration: const Duration(milliseconds: 220),
          curve: Curves.easeOut,
        );
      }
    });
  }

  int pickedYear = 0;
  void visit(Json p) {
    tour = null;
    choose(p, other == 0 ? p['year'] : year, visit: true);
  }

  void tourStop(Json journey, int n) {
    tour = journey;
    stop = n;
    final p = chart!.places.firstWhere((v) => v['id'] == journey['stops'][n]);
    choose(p, p['year'], visit: true);
  }

  void select(int n) {
    pause();
    FocusManager.instance.primaryFocus?.unfocus();
    tab = n;
    if (s.grant['pinEnabled'] != true) s.api.rememberSection('atlas', tab);
    draw();
  }

  Widget row(
    IconData icon,
    String title,
    String sub,
    VoidCallback tap, {
    Widget? trailing,
  }) => ListTile(
    leading: Icon(icon, color: mint),
    title: Text(title),
    subtitle: sub.isEmpty ? null : Text(sub),
    onTap: tap,
    trailing: trailing,
  );
  Widget dataPage() {
    final c = chart!;
    return ListView(
      padding: const EdgeInsets.fromLTRB(8, 12, 8, 32),
      children: [
        const ListTile(
          title: Text('Region packs'),
          subtitle: Text(
            'Keep a verified copy for use while playing Historical maps. Account access still requires a connection.',
          ),
        ),
        for (final m in packs)
          row(
            offline.contains(m['id'])
                ? Icons.offline_pin_outlined
                : Icons.map_outlined,
            m['name'],
            "v${m['version']} · ${(number(m['size']) / 1048576).toStringAsFixed(2)} MB${offline.contains(m['id']) ? ' · On device' : ''}",
            () => run(() async {
              await regionPack(m['id']);
              if (active) select(0);
            }),
            trailing: IconButton(
              tooltip: offline.contains(m['id'])
                  ? 'Remove copy'
                  : 'Download region',
              onPressed: () => run(() async {
                if (offline.contains(m['id'])) {
                  await store.delete(m);
                  offline.remove(m['id']);
                } else {
                  await regionPack(m['id'], download: true);
                }
              }),
              icon: Icon(
                offline.contains(m['id'])
                    ? Icons.delete_outline
                    : Icons.download,
              ),
            ),
          ),
        const Divider(),
        ListTile(
          title: const Text('Map sources'),
          subtitle: Text(c.data['credit']),
        ),
        const ListTile(
          title: Text('Reading the map'),
          subtitle: Text(
            'Outlines are simplified estimates, sometimes overlapping. A blank area means no boundary in the source. Coasts are modern. Gold lines show exchange and blue lines show movement. Both connect places schematically. Dates marked c. are approximate.',
          ),
        ),
        ExpansionTile(
          title: const Text('Sources and license'),
          children: [
            for (final id in (c.guide['sources'] as Json).keys) source(id),
            Padding(
              padding: const EdgeInsets.all(14),
              child: SelectableText(c.data['license'], style: muted),
            ),
          ],
        ),
      ],
    );
  }

  Widget source(String id) {
    final link = chart!.guide['sources'][id] as String;
    return ListTile(
      title: Text(chart!.guide['sourceNames']?[id] ?? id),
      subtitle: SelectableText(link),
      trailing: IconButton(
        tooltip: 'Copy source',
        icon: const Icon(Icons.copy_outlined),
        onPressed: () => Clipboard.setData(ClipboardData(text: link)),
      ),
    );
  }

  Widget savedPage() => ListView(
    children: [
      ListTile(
        title: const Text('My bookmarks'),
        trailing: IconButton(
          tooltip: 'Bookmark view',
          icon: const Icon(Icons.bookmark_add_outlined),
          onPressed: saveView,
        ),
      ),
      if (marks.isEmpty)
        const Padding(
          padding: EdgeInsets.all(18),
          child: Text(
            'Save the map position and both dates to return here later.',
          ),
        ),
      for (final m in marks)
        row(
          Icons.bookmark_outline,
          m['title'],
          "${dateLabel(m['year'])}${m['other'] == 0 ? '' : '  /  ${dateLabel(m["other"])}'}",
          () => run(() async {
            await regionPack(m['region']);
            if (!active) return;
            year = m['year'];
            other = m['other'];
            camera = _frame(m);
            select(0);
          }),
          trailing: IconButton(
            tooltip: 'Remove bookmark',
            onPressed: () => run(
              () async => catalog(await s.call('remove', {'id': m['id']})),
            ),
            icon: const Icon(Icons.delete_outline),
          ),
        ),
    ],
  );

  int regionLimit = 50;
  Widget explore() {
    final c = chart!, q = _normalized(query.text);
    final places = c.places.where(
      (p) =>
          layers.contains('Places') &&
          _normalized(
            "${p['name']} ${p['aliases']} ${rows(p['names']).map((n) => n['name']).join(' ')} ${rows(p['events']).map((e) => "${e['title']} ${e['detail']}").join(' ')}",
          ).contains(q),
    );
    final names = layers.contains('Borders')
        ? c.index.search(q, year)
        : <AtlasRegionHit>[];
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        TextField(
          controller: query,
          onChanged: (_) {
            regionLimit = 50;
            draw();
          },
          decoration: InputDecoration(
            hintText: 'Places, historic names and states',
            prefixIcon: const Icon(Icons.search),
            suffixIcon: q.isEmpty
                ? null
                : IconButton(
                    icon: const Icon(Icons.clear),
                    onPressed: () {
                      query.clear();
                      regionLimit = 50;
                      draw();
                    },
                  ),
          ),
        ),
        if (q.isEmpty) ...[
          const ListTile(title: Text('Guided journeys')),
          for (final trip in rows(c.guide['journeys']))
            row(
              Icons.route_outlined,
              trip['name'],
              "${trip['stops'].length} stops",
              () => tourStop(trip, 0),
            ),
        ],
        if (places.isNotEmpty) const ListTile(title: Text('Places')),
        for (final p in places)
          row(
            Icons.place_outlined,
            p['name'],
            p['aliases'] ?? '',
            () => visit(p),
          ),
        if (names.isNotEmpty)
          ListTile(title: Text('Regions across all maps · ${names.length}')),
        for (final hit in names.take(regionLimit))
          row(
            Icons.public,
            hit.name,
            '${dateLabel(hit.date)} · ${hit.count == 1 ? "One map" : "${hit.count} maps"}',
            () {
              tour = null;
              if (other == hit.date) other = 0;
              choose(c.countries(hit.date)[hit.index], hit.date, visit: true);
            },
          ),
        if (names.length > regionLimit)
          TextButton(
            onPressed: () {
              regionLimit += 50;
              draw();
            },
            child: const Text('Show more regions'),
          ),
        if (q.isNotEmpty && names.isEmpty && places.isEmpty)
          const ListTile(title: Text('No matches in the visible layers')),
      ],
    );
  }

  Future<void> optionsSheet() async {
    pause();
    draw();
    final enabled = Set.of(layers);
    await privateSheet(
      context,
      'Map layers',
      (refresh) => [
        for (final name in _layers)
          CheckboxListTile(
            value: enabled.contains(name),
            title: Text(name),
            subtitle: switch (name) {
              'Borders' => const Text('Simplified historical coverage'),
              'Coasts' => const Text('Present-day shorelines'),
              'Exchange' => const Text('Gold links and trade history'),
              'Movement' => const Text('Blue links, migration and exile'),
              _ => null,
            },
            onChanged: (v) {
              if (v == true) {
                enabled.add(name);
              } else {
                enabled.remove(name);
              }
              refresh();
            },
          ),
      ],
      () async {
        layers = enabled;
        focus = tour = null;
        draw();
      },
    );
  }

  Widget regionDates(_StateShape state, int date) {
    final c = chart!, dates = c.index.dates(state.name);
    final first = c.source(date);
    final second = other == 0 ? null : c.source(date == other ? year : other);
    if (dates.length < 2) return const SizedBox.shrink();
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Maps with this name',
              style: TextStyle(fontWeight: FontWeight.w600),
            ),
            const SizedBox(height: 5),
            Text(
              'Choose another date to compare outlines. Matching labels can refer to different states.',
              style: muted,
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final d in dates)
                  ChoiceChip(
                    label: Text(dateLabel(d)),
                    selected: d == first || d == second,
                    avatar: d == first
                        ? null
                        : const Icon(Icons.compare, size: 16),
                    showCheckmark: false,
                    onSelected: d == first
                        ? null
                        : (_) {
                            pause();
                            year = date;
                            other = d;
                            camera = c.regionFrame(state, date, other);
                            draw();
                          },
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget comparisonInfo(Json? place) {
    final region = focus is _StateShape ? focus as _StateShape : null;
    final c = chart!;
    final distance = atlasYearDistance(year, other);
    final same = c.source(year) == c.source(other);
    Widget side(int date) {
      final entry = place == null ? null : atlasAtDate(place, date, layers);
      return Padding(
        padding: const EdgeInsets.only(top: 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              [
                dateLabel(date),
                if (entry != null && entry.name != '') entry.name,
              ].join(' · '),
              style: const TextStyle(color: _sand, fontWeight: FontWeight.w600),
            ),
            if (!same && layers.contains('Borders'))
              Text('Borders · ${dateLabel(c.source(date))}', style: muted),
            if (region != null && layers.contains('Borders'))
              Text(
                c.index.dates(region.name).contains(c.source(date))
                    ? region.name
                    : 'No matching label on this map',
                style: muted,
              ),
            if (entry != null && entry.events.isEmpty)
              Text(
                entry.name == ''
                    ? 'Outside the guide’s date range'
                    : 'No dated events in visible layers',
                style: muted,
              ),
            if (entry != null)
              for (final e in entry.events) ...[
                const SizedBox(height: 6),
                Text(e['title']),
                Text('${_period(e)} · ${e['layer']}', style: muted),
              ],
          ],
        ),
      );
    }

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              distance == 1 ? '1 year apart' : '$distance years apart',
              style: const TextStyle(fontWeight: FontWeight.w600),
            ),
            if (same && layers.contains('Borders'))
              Text(
                'Same boundary snapshot · ${dateLabel(c.source(year))}',
                style: muted,
              ),
            side(year),
            side(other),
            if (place == null && region == null)
              const Padding(
                padding: EdgeInsets.only(top: 10),
                child: Text('Choose a place to compare names and events.'),
              ),
          ],
        ),
      ),
    );
  }

  List<Widget> information() {
    final c = chart!, value = focus;
    final date = value == null ? year : pickedYear;
    final sourceYear = c.source(date);
    final trip = tour;
    final sources = <String>{};
    final matching = value is _StateShape
        ? c.countries(date).where((r) => r.name == value.name).toList()
        : <_StateShape>[];
    return [
      if (trip != null)
        ListTile(
          title: Text(trip['name']),
          subtitle: Text('Stop ${stop + 1} of ${trip["stops"].length}'),
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              IconButton(
                tooltip: 'Previous stop',
                onPressed: stop == 0 ? null : () => tourStop(trip, stop - 1),
                icon: const Icon(Icons.chevron_left),
              ),
              IconButton(
                tooltip: 'Next stop',
                onPressed: stop + 1 >= trip['stops'].length
                    ? null
                    : () => tourStop(trip, stop + 1),
                icon: const Icon(Icons.chevron_right),
              ),
            ],
          ),
        ),
      ListTile(
        title: Text(
          value is Json
              ? _city(value, date)
              : value is _StateShape
              ? value.name
              : region['name'],
          style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600),
        ),
        subtitle: Text(
          "${dateLabel(date)}${layers.contains('Borders') ? ' · Borders ${dateLabel(sourceYear)}' : ''}",
        ),
        trailing: value != null
            ? IconButton(
                tooltip: 'Clear selection',
                onPressed: () {
                  focus = tour = null;
                  draw();
                },
                icon: const Icon(Icons.close),
              )
            : IconButton(
                tooltip: 'Layers',
                icon: const Icon(Icons.layers_outlined),
                onPressed: optionsSheet,
              ),
      ),
      if (other != 0) comparisonInfo(value is Json ? value : null),
      if (value is Json)
        ...placeInfo(value, date, sources)
      else if (value is _StateShape) ...[
        regionDates(value, date),
        ListTile(
          title: Text(value.group),
          subtitle: Text(
            'From the ${dateLabel(sourceYear)} snapshot. The outline may overlap other claims and does not imply continuous control.',
          ),
        ),
        for (final p in c.places.where(
          (p) =>
              _in(p, date) && matching.any((r) => r.path.contains(_point(p))),
        ))
          row(
            Icons.place_outlined,
            _city(p, date),
            'View chronology',
            () => choose(p, date),
          ),
        ListTile(subtitle: Text(c.data['credit'])),
      ] else ...[
        const ListTile(
          title: Text('Tap a place or territory'),
          subtitle: Text(
            'Pinch to zoom or drag to pan. Pull up here for the legend.',
          ),
        ),
        ListTile(
          title: const Text('Showing'),
          subtitle: Text(layers.isEmpty ? 'Land only' : layers.join(' · ')),
        ),
        if (layers.contains('Borders'))
          const ListTile(
            title: Text('Border colors'),
            subtitle: Text(
              'Each color distinguishes nearby territories. Blank areas lack mapped coverage.',
            ),
          ),
        if (layers.contains('Places'))
          const ListTile(
            leading: Icon(Icons.circle, color: _sand, size: 12),
            title: Text('Place with an event in a visible layer'),
          ),
      ],
      for (final r in c.routes.where(
        (r) => layers.contains(r['layer'] ?? 'Exchange') && _in(r, date),
      )) ...[
        ListTile(
          leading: Icon(
            Icons.route,
            color: r['layer'] == 'Movement' ? const Color(0xff92dcee) : _sand,
          ),
          title: Text(r['name']),
          subtitle: Text('Illustrated route · ${_period(r)}'),
        ),
        if (sources.add(r['source'])) source(r['source']),
      ],
      if (layers.contains('Coasts'))
        const ListTile(subtitle: Text('Modern coastline · Natural Earth')),
    ];
  }

  String _joinAtlasEvent(Json e) => [
    "${_period(e)} · ${e['layer']}",
    e['detail'],
    if (e['source'] != null)
      chart!.guide['sourceNames']?[e['source']] ?? e['source'],
  ].join('\n');
  List<Widget> placeInfo(Json p, int date, Set<String> sources) {
    final events =
        rows(p['events']).where((e) => layers.contains(e['layer'])).toList()
          ..sort((a, b) => (a['from'] as int).compareTo(b['from']));
    final related = <String>{
      for (final trip in rows(chart!.guide['journeys']))
        if (trip['stops'].contains(p['id']))
          ...(trip['stops'] as List).cast<String>(),
    }..remove(p['id']);
    return [
      ListTile(title: Text(p['aliases'] ?? ''), subtitle: Text(p['about'])),
      for (final n in rows(p['names']))
        ListTile(
          selected: _in(n, date),
          title: Text(n['name']),
          subtitle: Text(
            "Historical name · ${_period(n)}\n${chart!.guide['sourceNames']?[n['source']] ?? n['source']}",
          ),
          onTap: () {
            year = n['from'];
            pickedYear = year;
            draw();
          },
        ),
      if (events.isNotEmpty) const ListTile(title: Text('Chronology')),
      for (final e in events)
        ListTile(
          selected: _in(e, date),
          title: Text(e['title']),
          subtitle: Text(_joinAtlasEvent(e)),
          onTap: () {
            year = e['from'];
            pickedYear = year;
            draw();
          },
        ),
      for (final q in chart!.places.where((q) => related.contains(q['id'])))
        row(Icons.near_me_outlined, q['name'], 'Related place', () => visit(q)),
      const ListTile(title: Text('Sources')),
      for (final id in p['sources'])
        if (sources.add(id)) source(id),
    ];
  }

  Widget pane(int y) {
    final c = chart!;
    return Expanded(
      child: Stack(
        fit: StackFit.expand,
        children: [
          _MapPane(c, camera, y, layers, focus, (v) {
            camera = v;
            draw();
          }, (item, at) => choose(item, at)),
          Positioned(
            left: 8,
            top: 8,
            child: IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  color: const Color(0xdb0b2024),
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 10,
                    vertical: 7,
                  ),
                  child: Text(
                    "${dateLabel(y)}${layers.contains('Borders') && c.source(y) != y ? '\nBorders ${dateLabel(c.source(y))}' : ''}",
                    style: const TextStyle(fontSize: 12, color: _ivory),
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget mapPage() {
    return Column(
      children: [
        Expanded(
          child: LayoutBuilder(
            builder: (ctx, limits) {
              final min = (85 / limits.maxHeight).clamp(.14, .44).toDouble();
              return Stack(
                fit: StackFit.expand,
                children: [
                  Padding(
                    padding: EdgeInsets.only(
                      bottom: min * limits.maxHeight - 2,
                    ),
                    child: Flex(
                      direction: limits.maxWidth > 650
                          ? Axis.horizontal
                          : Axis.vertical,
                      children: [
                        pane(year),
                        if (other != 0) ...[
                          const SizedBox(width: 2, height: 2),
                          pane(other),
                        ],
                      ],
                    ),
                  ),
                  Positioned(
                    top: 8,
                    right: 8,
                    child: Material(
                      borderRadius: BorderRadius.circular(16),
                      color: const Color(0xdc102327),
                      child: Column(
                        children: [
                          for (final action in [
                            ('Zoom in', Icons.add, .65),
                            ('Zoom out', Icons.remove, 1.5),
                            ('Reset map', Icons.my_location, 0.0),
                          ])
                            IconButton(
                              icon: Icon(action.$2),
                              color: _ivory,
                              tooltip: action.$1,
                              onPressed: () {
                                camera = action.$3 == 0
                                    ? _frame(region)
                                    : _limit(
                                        camera.center,
                                        camera.span * action.$3,
                                      );
                                draw();
                              },
                            ),
                        ],
                      ),
                    ),
                  ),
                  DraggableScrollableSheet(
                    controller: sheet,
                    minChildSize: min,
                    initialChildSize: min,
                    maxChildSize: .95,
                    snap: true,
                    snapSizes: const [.48],
                    builder: (ctx, controller) => Material(
                      shape: const RoundedRectangleBorder(
                        borderRadius: BorderRadius.vertical(
                          top: Radius.circular(20),
                        ),
                      ),
                      clipBehavior: Clip.antiAlias,
                      child: ListView(
                        controller: controller,
                        padding: const EdgeInsets.only(bottom: 22),
                        children: [
                          Center(
                            child: Container(
                              width: 42,
                              height: 4,
                              margin: const EdgeInsets.only(top: 9),
                              decoration: BoxDecoration(
                                color: Theme.of(ctx).dividerColor,
                                borderRadius: BorderRadius.circular(4),
                              ),
                            ),
                          ),
                          ...information(),
                        ],
                      ),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
        if (other != 0)
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              TextButton.icon(
                icon: const Icon(Icons.compare),
                onPressed: () => editYear(secondary: true),
                label: Text('Compare with ${dateLabel(other)}'),
              ),
              IconButton(
                tooltip: 'Close comparison',
                icon: const Icon(Icons.close),
                onPressed: () {
                  other = 0;
                  if (focus is Json) {
                    pickedYear = year;
                  } else {
                    focus = null;
                  }
                  draw();
                },
              ),
            ],
          ),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceEvenly,
          children: [
            IconButton(
              tooltip: 'Earlier snapshot',
              onPressed: year == -3000
                  ? null
                  : () {
                      pause();
                      next(-1);
                    },
              icon: const Icon(Icons.skip_previous),
            ),
            IconButton(
              tooltip: player == null ? 'Play timeline' : 'Pause timeline',
              onPressed: timeline,
              icon: Icon(player == null ? Icons.play_arrow : Icons.pause),
            ),
            IconButton(
              tooltip: 'Later snapshot',
              onPressed: year == 2000
                  ? null
                  : () {
                      pause();
                      next(1);
                    },
              icon: const Icon(Icons.skip_next),
            ),
            Flexible(
              child: TextButton(
                onPressed: editYear,
                child: Text(dateLabel(year)),
              ),
            ),
            IconButton(
              tooltip: 'Compare years',
              onPressed: () {
                pause();
                other = other == 0 ? (year == 1000 ? 100 : 1000) : 0;
                if (focus is Json) {
                  pickedYear = year;
                } else {
                  focus = null;
                }
                draw();
              },
              icon: Icon(Icons.compare, color: other == 0 ? null : mint),
            ),
          ],
        ),
        Slider(
          value: _index(year).toDouble(),
          min: -2999,
          max: 2000,
          semanticFormatterCallback: (v) => dateLabel(_year(v.round())),
          onChanged: (v) {
            pause();
            setYear(_year(v.round()));
          },
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final content = Column(
      children: [
        if (busy) const LinearProgressIndicator(),
        if (error != '')
          ListTile(
            title: Text(error, style: TextStyle(color: coral)),
            trailing: chart == null
                ? TextButton(
                    onPressed: () => run(load),
                    child: const Text('Retry'),
                  )
                : IconButton(
                    icon: const Icon(Icons.close),
                    onPressed: () {
                      error = '';
                      draw();
                    },
                  ),
          ),
        if (chart != null)
          Expanded(
            child: switch (tab) {
              1 => explore(),
              2 => savedPage(),
              3 => dataPage(),
              _ => mapPage(),
            },
          ),
      ],
    );
    final tools = [
      if (tab == 0 && chart != null) ...[
        IconButton(
          tooltip: 'Bookmark view',
          onPressed: saveView,
          icon: const Icon(Icons.bookmark_add_outlined),
        ),
        IconButton(
          tooltip: 'Map layers',
          onPressed: optionsSheet,
          icon: const Icon(Icons.layers_outlined),
        ),
      ],
      if (s.grant['pinEnabled'] == true)
        IconButton(
          tooltip: 'Lock geography',
          icon: const Icon(Icons.lock_outline),
          onPressed: s.lock,
        ),
    ];
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 8, 10, 10),
          child: Row(
            children: [
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    spacing: 8,
                    children: [
                      for (final t in const [
                        'Map',
                        'Explore',
                        'Saved',
                        'Packs',
                      ].indexed)
                        ChoiceChip(
                          label: Text(t.$2),
                          selected: tab == t.$1,
                          showCheckmark: false,
                          onSelected: (_) => select(t.$1),
                        ),
                    ],
                  ),
                ),
              ),
              ...tools,
            ],
          ),
        ),
        Expanded(child: content),
      ],
    );
  }
}
