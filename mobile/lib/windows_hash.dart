import 'dart:ffi';
import 'dart:io';

import 'package:crypto/crypto.dart' show Digest, sha256;
import 'package:ffi/ffi.dart' show malloc;

// Windows 10+ supplies the SHA-256 pseudo-handle via bcrypt.h. Use the
// streaming Windows provider so validating a 300+ MB update at restart is
// measured in seconds. The build host and tests can also run on Linux.
final _bcrypt = DynamicLibrary.open('bcrypt.dll');
final _create = _bcrypt
    .lookupFunction<
      Int32 Function(
        Pointer<Void>,
        Pointer<Pointer<Void>>,
        Pointer<Uint8>,
        Uint32,
        Pointer<Uint8>,
        Uint32,
        Uint32,
      ),
      int Function(
        Pointer<Void>,
        Pointer<Pointer<Void>>,
        Pointer<Uint8>,
        int,
        Pointer<Uint8>,
        int,
        int,
      )
    >('BCryptCreateHash');
typedef _NativeHash = Int32 Function(
  Pointer<Void>,
  Pointer<Uint8>,
  Uint32,
  Uint32,
);
typedef _Hash = int Function(Pointer<Void>, Pointer<Uint8>, int, int);
final _feed = _bcrypt.lookupFunction<_NativeHash, _Hash>('BCryptHashData');
final _finish = _bcrypt.lookupFunction<_NativeHash, _Hash>('BCryptFinishHash');
final _destroy = _bcrypt
    .lookupFunction<Int32 Function(Pointer<Void>), int Function(Pointer<Void>)>(
      'BCryptDestroyHash',
    );

String _windowsSha256(
  void Function(void Function(List<int> bytes)) read,
  int capacity,
) {
  final handle = malloc<Pointer<Void>>();
  final data = malloc<Uint8>(capacity + 32);
  void verify(int result) {
    if (result != 0) {
      throw StateError('Windows could not verify the installer.');
    }
  }

  try {
    verify(
      _create(
        Pointer<Void>.fromAddress(0x41),
        handle,
        nullptr,
        0,
        nullptr,
        0,
        0,
      ),
    );
    try {
      final buffer = data.asTypedList(capacity);
      read((bytes) {
        buffer.setRange(0, bytes.length, bytes);
        verify(_feed(handle.value, data, bytes.length, 0));
      });
      verify(_finish(handle.value, data, 32, 0));
      return Digest(data.asTypedList(32)).toString();
    } finally {
      _destroy(handle.value);
    }
  } finally {
    malloc.free(data);
    malloc.free(handle);
  }
}

String setupBlockHash(List<int> bytes) => Platform.isWindows
    ? _windowsSha256((add) => add(bytes), bytes.length)
    : sha256.convert(bytes).toString();

Future<String> setupFileHash(File file) async {
  if (!Platform.isWindows) {
    return (await sha256.bind(file.openRead()).first).toString();
  }
  const bufferSize = 1024 * 1024;
  final source = file.openSync();
  try {
    return _windowsSha256((add) {
      while (true) {
        final bytes = source.readSync(bufferSize);
        if (bytes.isEmpty) break;
        add(bytes);
      }
    }, bufferSize);
  } finally {
    source.closeSync();
  }
}
