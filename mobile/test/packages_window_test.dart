import 'dart:convert';
import 'dart:typed_data';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show openLifePackages;
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'widget_test.dart' show FakeApi;

final class _Package extends PlatformFile {
  _Package(this.name, String module) {
    final manifest = utf8.encode(
      jsonEncode({
        'format': 'lifeos',
        'format_version': '2.0',
        'revision': 1,
        'destination': {'app': 'academy', 'module': module},
        'schema': 'lifeos.$module/1',
      }),
    );
    bytes = Uint8List(43 + manifest.length);
    ByteData.sublistView(bytes)
      ..setUint32(0, 0x04034b50, Endian.little)
      ..setUint32(18, manifest.length, Endian.little)
      ..setUint32(22, manifest.length, Endian.little)
      ..setUint16(26, 13, Endian.little);
    bytes.setAll(30, utf8.encode('manifest.json'));
    bytes.setAll(43, manifest);
  }
  late final Uint8List bytes;
  @override
  final String name;
  @override
  Uri get uri => Uri.file(name);
  @override
  Never get xFile => throw UnsupportedError('Only streamed reads');
  @override
  Future<int> length() async => bytes.length;
  @override
  int lengthSync() => bytes.length;
  @override
  Future<Uint8List> readAsBytes() async => bytes;
  @override
  Stream<Uint8List> readAsByteStream() => Stream.value(bytes);
}

class _PackageApi extends FakeApi {
  final calls = <String>[];
  @override
  Future<Json> request(
    String path, {
    String method = 'GET',
    Json? body,
    String? key,
    bool authenticated = true,
  }) async {
    calls.add(path);
    if (path == 'v1/packages/history') {
      return {
        'items': [
          {'app': 'research', 'status': 'Staged', 'changed': '2026-09-04'},
          {'app': 'learning', 'status': 'Ready', 'changed': '2026-09-05'},
        ],
      };
    }
    if (path == 'v1/learning/access') return {'locked': true};
    throw StateError(path);
  }
}

void main() {
  Future<_PackageApi> open(WidgetTester t, _Package package) async {
    final api = _PackageApi()..token = 'session';
    await t.binding.setSurfaceSize(const Size(1350, 880));
    addTearDown(() => t.binding.setSurfaceSize(null));
    await t.pumpWidget(
      MaterialApp(
        theme: ThemeData(platform: TargetPlatform.windows),
        home: Scaffold(
          body: Builder(
            builder: (context) => TextButton(
              onPressed: () =>
                  openLifePackages(context, api, dropped: [package]),
              child: const Text('Workspace'),
            ),
          ),
        ),
      ),
    );
    await t.tap(find.text('Workspace'));
    await t.pumpAndSettle();
    expect(find.text('Workspace'), findsOneWidget);
    expect(find.byType(Dialog), findsOneWidget);
    expect(t.getSize(find.byType(Scaffold).last).width, lessThanOrEqualTo(660));
    return api;
  }

  for (final name in ['archive.lifeos-research', 'archive.lifeos']) {
    testWidgets('Retired package $name stays local', (t) async {
      final api = await open(t, _Package(name, 'research'));
      expect(find.textContaining('no longer supported'), findsOneWidget);
      expect(api.calls, isEmpty);
      await t.tap(find.byTooltip('Close packages'));
      await t.pumpAndSettle();
      expect(find.byType(Dialog), findsNothing);
    });
  }
  for (final name in ['lesson.lifeos-course', 'lesson.academy.lifeos']) {
    testWidgets('Course $name preserves PIN, history and Escape', (t) async {
      final api = await open(t, _Package(name, 'course'));
      expect(api.calls, ['v1/learning/access']);
      expect(find.text('Destination PIN'), findsOneWidget);
      await t.tap(find.text('Import history'));
      await t.pumpAndSettle();
      expect(find.text('Academy · Courses · Ready'), findsOneWidget);
      expect(find.textContaining('Staged'), findsNothing);
      await t.sendKeyEvent(LogicalKeyboardKey.escape);
      await t.pumpAndSettle();
      expect(find.byType(Dialog), findsNothing);
      expect(find.text('Workspace'), findsOneWidget);
    });
  }
}
