import 'dart:convert';
import 'dart:ffi';
import 'dart:io';
import 'dart:isolate';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:ffi/ffi.dart';

// Same current-user Windows DPAPI protection and UTF-8 JSON payload as
// flutter_secure_storage_windows. No plaintext file or long-lived decoded cache.
final class _Blob extends Struct {
  @Uint32()
  external int length;
  external Pointer<Uint8> data;
}

typedef _Native = Int32 Function(
  Pointer<_Blob>,
  Pointer<Void>,
  Pointer<Void>,
  Pointer<Void>,
  Pointer<Void>,
  Uint32,
  Pointer<_Blob>,
);
typedef _Call = int Function(
  Pointer<_Blob>,
  Pointer<Void>,
  Pointer<Void>,
  Pointer<Void>,
  Pointer<Void>,
  int,
  Pointer<_Blob>,
);
final _crypt = DynamicLibrary.open('crypt32.dll');
final _seal = _crypt.lookupFunction<_Native, _Call>('CryptProtectData');
final _open = _crypt.lookupFunction<_Native, _Call>('CryptUnprotectData');
final _kernel = DynamicLibrary.open('kernel32.dll');
final _free = _kernel
    .lookupFunction<
      Pointer<Void> Function(Pointer<Void>),
      Pointer<Void> Function(Pointer<Void>)
    >('LocalFree');
final _move = _kernel
    .lookupFunction<
      Int32 Function(Pointer<Utf16>, Pointer<Utf16>, Uint32),
      int Function(Pointer<Utf16>, Pointer<Utf16>, int)
    >('MoveFileExW');

Uint8List _transform(Uint8List input, _Call fn) => using((arena) {
  final src = arena<_Blob>();
  final dest = arena<_Blob>();
  src.ref.length = input.length;
  src.ref.data = arena<Uint8>(input.length);
  src.ref.data.asTypedList(input.length).setAll(0, input);
  try {
    if (fn(src, nullptr, nullptr, nullptr, nullptr, 1, dest) == 0 ||
        dest.ref.data == nullptr) {
      throw const FileSystemException(
        'Windows could not open the private store.',
      );
    }
    final bytes = dest.ref.data.asTypedList(dest.ref.length);
    final copy = Uint8List.fromList(bytes);
    bytes.fillRange(0, bytes.length, 0);
    return copy;
  } finally {
    src.ref.data.asTypedList(input.length).fillRange(0, input.length, 0);
    if (dest.ref.data != nullptr) _free(dest.ref.data.cast());
  }
});

Map<String, String> _load(File file) {
  if (!file.existsSync()) return {};
  final bytes = _transform(file.readAsBytesSync(), _open);
  try {
    return Map<String, String>.from(jsonDecode(utf8.decode(bytes)) as Map);
  } finally {
    bytes.fillRange(0, bytes.length, 0);
  }
}

void _replace(File target, Map<String, String> entries) {
  final temp = File('${target.path}.tmp');
  final data = utf8.encode(jsonEncode(entries));
  try {
    temp.writeAsBytesSync(_transform(data, _seal), flush: true);
    using((arena) {
      // MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH, same volume.
      if (_move(
            temp.path.toNativeUtf16(allocator: arena),
            target.path.toNativeUtf16(allocator: arena),
            9,
          ) ==
          0) {
        throw const FileSystemException(
          'Windows could not commit the private store.',
        );
      }
    });
  } finally {
    data.fillRange(0, data.length, 0);
    if (temp.existsSync()) temp.deleteSync();
  }
}

// Keep sign-in and device lock readable by a rolled-back installer. Each
// other record is independently replaceable, including large index pages.
bool _shared(String key) => key == 'connection' || key == 'deviceLockMinutes';
File _record(String root, String key) =>
    File('$root/${sha256.convert(utf8.encode(key))}.dat');

Object? _access(String path, String op, String key, String? value) {
  final shared = File('$path/flutter_secure_storage.dat');
  final dir = Directory('$path/records-v1')..createSync(recursive: true);
  final root = dir.path;
  final lock = File('$root/write.lock').openSync(mode: FileMode.append);
  try {
    lock.lockSync(FileLock.blockingExclusive);
    if (op == 'upgrade') {
      final all = _load(shared);
      final preserved = <String, String>{};
      for (final e in all.entries) {
        if (_shared(e.key)) {
          preserved[e.key] = e.value;
          continue;
        }
        final file = _record(root, e.key);
        _replace(file, {e.key: e.value});
        if (_load(file)[e.key] != e.value) {
          throw const FileSystemException(
            'Could not verify the private store.',
          );
        }
      }
      // A crash before this last atomic rename simply repeats import.
      if (all.length != preserved.length) _replace(shared, preserved);
      return null;
    }
    if (op == 'all') {
      final all = _load(shared);
      for (final file in dir.listSync(followLinks: false).whereType<File>()) {
        if (file.path.endsWith('.dat')) all.addAll(_load(file));
      }
      return all;
    }
    final file = _shared(key) ? shared : _record(root, key);
    final entries = _load(file);
    if (op == 'read') return entries[key];
    if (entries[key] == value) return null;
    if (value == null) {
      entries.remove(key);
    } else {
      entries[key] = value;
    }
    if (entries.isEmpty) {
      file.deleteSync();
    } else {
      _replace(file, entries);
    }
    return null;
  } finally {
    lock.closeSync();
  }
}

Future<Object?> _worker(String path, String op, String key, String? value) =>
    Isolate.run(
      () => _access(path, op, key, value),
      debugName: 'LifeOS private storage',
    );

class WindowsRecords {
  WindowsRecords(this.directory);
  final String directory;
  Future<void> _tail = Future.value();
  bool _ready = false;
  Future<Object?> _run(String op, String key, String? value) {
    final result = _tail.then((_) async {
      if (!_ready) {
        await _worker(directory, 'upgrade', '', null);
        _ready = true;
      }
      return _worker(directory, op, key, value);
    });
    _tail = result.then<void>((_) {}, onError: (Object _) {});
    return result;
  }

  Future<String?> read({required String key}) async =>
      await _run('read', key, null) as String?;
  Future<void> write({required String key, required String? value}) async {
    await _run('write', key, value);
  }

  Future<void> delete({required String key}) => write(key: key, value: null);
  Future<Map<String, String>> readAll() async =>
      await _run('all', '', null) as Map<String, String>;
}

// A standalone fixture for comparing the old single-map work with isolated
// records. The caller supplies only synthetic data in a temporary directory.
void seedWindowsFixture(Directory dir, Map<String, String> values) {
  if (!dir.path.startsWith(Directory.systemTemp.path) ||
      dir.listSync().isNotEmpty) {
    throw StateError('Expected empty fixture');
  }
  _replace(File('${dir.path}/flutter_secure_storage.dat'), values);
}

String? legacyFixtureRead(Directory dir, String key) =>
    _load(File('${dir.path}/flutter_secure_storage.dat'))[key];
