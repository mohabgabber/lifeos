import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:lifeos/api.dart';
import 'package:lifeos/atlas.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

class _Closed extends FakeApi {
  _Closed() {
    token = 'probe';
  }
  final paths = <String>[];
  @override
  Future<Json> post(String path, Json body, {String? key}) async {
    paths.add(path);
    return {'locked': true, 'pinEnabled': true};
  }
}

void main() {
  test('Region search uses map labels without reading any polygons', () {
    final index = AtlasRegionIndex(
      [-1, 1, 500],
      {
        '-1': [
          ['Éxample', 'Old'],
          ['Éxample', 'Old'],
        ],
        '1': [
          ['Example territory', 'New'],
        ],
        '500': [
          ['Éxample', 'New'],
        ],
      },
    );
    expect(index.search(' ', 1), isEmpty);
    final matches = index.search('example', 1);
    expect(matches.first.name, 'Éxample');
    expect(matches.first.date, -1);
    expect(matches.first.index, 0);
    expect(matches.first.count, 2);
    expect(index.dates('Éxample'), [-1, 500]);
    expect(index.search('new', -1).first.date, 1);
    expect(index.search('new', -1).last.date, 500);
    expect(index.search('Old', 500).single.count, 1);
    expect(index.search('example', 300).first.date, 500);
  });
  test('Names from a downloaded guide include both endpoints', () {
    final place = <String, dynamic>{
      'name': 'Today',
      'from': 1300,
      'to': 2000,
      'names': <Json>[
        {'from': 1325, 'to': 1521, 'name': 'Earlier'},
      ],
    };
    for (final year in [1324, 1325, 1521, 1522]) {
      expect(
        atlasAtDate(place, year, {'Places'}).name,
        year >= 1325 && year <= 1521 ? 'Earlier' : 'Today',
      );
    }
  });
  test(
    'Compare uses historical dates and filters events by layer and date',
    () {
      expect(atlasYearDistance(-1, 1), 1);
      final place = <String, dynamic>{
        'id': 'istanbul',
        'name': 'Istanbul',
        'from': -600,
        'to': 2000,
        'events': <Json>[
          {'layer': 'Rule', 'from': 330, 'to': 1453, 'title': 'Example'},
          {'layer': 'Culture', 'from': 200, 'to': 1000, 'title': 'Hidden'},
        ],
      };
      expect(atlasAtDate(place, 100, {'Rule'}).name, 'Byzantium');
      final later = atlasAtDate(place, 1000, {'Rule'});
      expect(later.name, 'Constantinople');
      expect(later.events.single['title'], 'Example');
      expect(atlasAtDate(place, -1000, {'Rule'}).name, '');
    },
  );
  test('Atlas year conversion and integrity checks', () {
    expect(parseAtlasYear('3000 BCE'), -3000);
    expect(parseAtlasYear('1 ad'), 1);
    for (final invalid in ['0', '-30 CE', '3001 BCE', '2001']) {
      expect(parseAtlasYear(invalid), isNull);
    }
    expect(nearestYear([-100, 100], 1), 100);
    final pack = jsonEncode({
      'region': {'id': 'world'},
      'version': '2',
    });
    final bytes = utf8.encode(pack);
    final meta = {
      'hash': sha256.convert(bytes).toString(),
      'size': bytes.length,
      'version': '2',
      'id': 'world',
    };
    expect(checkedAtlasPack(pack, meta)['version'], '2');
    expect(
      () => checkedAtlasPack(pack.replaceFirst('2', '3'), meta),
      throwsA(isA<ApiFailure>()),
    );
  });
  testWidgets('A locked Atlas never requests bookmarks or maps', (
    tester,
  ) async {
    final api = _Closed();
    await tester.pumpWidget(
      MaterialApp(
        home: AtlasScreen(
          api: api,
          exit: () async {},
          logout: () async {},
          clear: null,
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(api.paths, ['v1/security/lock', 'v1/atlas/access']);
    expect(find.byTooltip('Map layers'), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
