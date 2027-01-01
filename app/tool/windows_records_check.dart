import 'dart:convert';
import 'dart:io';

import 'package:lifeos/windows_store.dart';

void check(bool ok) {
  if (!ok) throw StateError('Windows storage regression');
}

Future<void> main() async {
  if (!Platform.isWindows) return;
  final dir = Directory.systemTemp.createTempSync('lifeos-private-test');
  try {
    final values = {
      'connection': 'fixture',
      'deviceLockMinutes': '5',
      'tiny': '🌿',
      for (int i = 0; i < 32; i++) 'page/$i': 'abcd' * 67890,
    };
    seedWindowsFixture(dir, values);
    stdout.writeln('Fixture bytes: ${utf8.encode(jsonEncode(values)).length}');
    final store = WindowsRecords(dir.path);
    Future<void> sample(String title, Future<String?> Function() get) async {
      final times = <int>[];
      for (int i = 0; i < 31; i++) {
        final timer = Stopwatch()..start();
        check(await get() == '🌿');
        times.add(timer.elapsedMicroseconds);
      }
      times.sort();
      stdout.writeln('$title microseconds p50=${times[15]} p95=${times[29]}');
    }

    await sample('single-map', () async => legacyFixtureRead(dir, 'tiny'));
    final timer = Stopwatch()..start();
    check(await store.read(key: 'tiny') == '🌿');
    stdout.writeln('verified import ms=${timer.elapsedMilliseconds}');
    await sample('record', () => store.read(key: 'tiny'));
    final all = await store.readAll();
    check(
      values.length == all.length &&
          values.entries.every((e) => all[e.key] == e.value),
    );
    check(legacyFixtureRead(dir, 'connection') == 'fixture');
    check(legacyFixtureRead(dir, 'deviceLockMinutes') == '5');
    final other = WindowsRecords(dir.path);
    await Future.wait([
      for (int i = 0; i < 16; i++)
        (i.isEven ? other : store).write(key: 'test$i', value: '$i'),
    ]);
    for (int i = 0; i < 16; i++) {
      check(await other.read(key: 'test$i') == '$i');
    }
    await store.delete(key: 'tiny');
    check(await other.read(key: 'tiny') == null);
    await store.delete(key: 'connection');
    check(legacyFixtureRead(dir, 'connection') == null);
    final file = File('${dir.path}/flutter_secure_storage.dat');
    file.writeAsStringSync('fixture-corruption');
    var failed = false;
    try {
      await WindowsRecords(dir.path).write(key: 'test1', value: 'wrong');
    } on FileSystemException {
      failed = true;
    }
    check(failed && file.readAsStringSync() == 'fixture-corruption');
    check(await store.read(key: 'test1') == '1');
    stdout.writeln('Storage tests passed');
  } finally {
    if (dir.absolute.path.startsWith(Directory.systemTemp.absolute.path) &&
        dir.path.contains('lifeos-private-test')) {
      dir.deleteSync(recursive: true);
    }
  }
}
