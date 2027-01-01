import 'dart:ffi' as ffi;
import 'dart:io';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

Future<bool> hasWindowsSpace(String directory, int expected) async {
  if (!Platform.isWindows) return true;
  return Isolate.run(() {
    final query = ffi.DynamicLibrary.open('kernel32.dll')
        .lookupFunction<
          ffi.Int32 Function(
            ffi.Pointer<Utf16>,
            ffi.Pointer<ffi.Uint64>,
            ffi.Pointer<ffi.Uint64>,
            ffi.Pointer<ffi.Uint64>,
          ),
          int Function(
            ffi.Pointer<Utf16>,
            ffi.Pointer<ffi.Uint64>,
            ffi.Pointer<ffi.Uint64>,
            ffi.Pointer<ffi.Uint64>,
          )
        >('GetDiskFreeSpaceExW');
    final path = directory.toNativeUtf16(allocator: calloc);
    final free = calloc<ffi.Uint64>();
    try {
      if (query(path, free, ffi.nullptr, ffi.nullptr) == 0 ||
          free.value < expected + 134217728) {
        return false;
      }
      return true;
    } finally {
      calloc.free(path);
      calloc.free(free);
    }
  });
}
