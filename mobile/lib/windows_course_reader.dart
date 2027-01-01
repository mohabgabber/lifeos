import 'dart:async';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'api.dart';
import 'windows_courses.dart';

// PDFium requests small ranges repeatedly. Keep only a bounded working set,
// even when the underlying book is larger than available RAM.
class CourseRangeReader {
  CourseRangeReader(this.size, this.fetch, this.valid);
  final int size;
  final Future<Uint8List> Function(int start, int end) fetch;
  final bool Function() valid;
  final _cache = <int, Future<Uint8List>>{};

  Future<int> read(Uint8List buffer, int position, int count) async {
    if (!valid() || position < 0 || position >= size) return 0;
    final bytes = min(min(count, buffer.length), size - position);
    var done = 0;
    try {
      while (done < bytes) {
        final index = (position + done) ~/ courseBlockSize;
        final start = index * courseBlockSize;
        final slice = position + done - start;
        final future =
            _cache.remove(index) ??
            fetch(start, min(start + courseBlockSize, size));
        _cache[index] = future;
        while (_cache.length > 4) {
          _cache.remove(_cache.keys.first);
        }
        final data = await future;
        if (!valid() || data.length != min(courseBlockSize, size - start)) {
          return 0;
        }
        final n = min(bytes - done, data.length - slice);
        buffer.setRange(done, done + n, data, slice);
        done += n;
      }
      return done;
    } catch (_) {
      // This callback crosses PDFium's FFI boundary.
      _cache.clear();
      return 0;
    }
  }
}

// Local audio and video decoders require a seekable URI. Serve only this
// authorized asset, only on loopback, for the lifetime of this player.
class CourseMediaServer {
  CourseMediaServer._(this._server, this._path);
  final HttpServer _server;
  final String _path;
  Uri get uri =>
      Uri(scheme: 'http', host: '127.0.0.1', port: _server.port, path: _path);
  Future<void> close() => _server.close(force: true);

  static Future<CourseMediaServer> open(
    WindowsCourses store,
    Json file,
    bool Function() valid,
  ) async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final media = CourseMediaServer._(server, '/${requestKey()}');
    server.listen((request) async {
      final response = request.response;
      try {
        if (request.uri.path != media._path ||
            !valid() ||
            !const ['HEAD', 'GET'].contains(request.method)) {
          response.statusCode = HttpStatus.notFound;
          return;
        }
        final size = file['size'] as int;
        int start = 0, end = size;
        final raw = request.headers.value(HttpHeaders.rangeHeader);
        if (raw != null) {
          final match = RegExp(r'^bytes=(\d*)-(\d*)$').firstMatch(raw);
          final first = int.tryParse(match?[1] ?? '');
          final last = int.tryParse(match?[2] ?? '');
          start = first ?? max(0, size - (last ?? 0));
          if (first != null && last != null && last < size) end = last + 1;
          if (start >= end || start < 0) {
            response.statusCode = HttpStatus.requestedRangeNotSatisfiable;
            response.headers.set(
              HttpHeaders.contentRangeHeader,
              'bytes */$size',
            );
            return;
          }
          response.statusCode = HttpStatus.partialContent;
          response.headers.set(
            HttpHeaders.contentRangeHeader,
            'bytes $start-${end - 1}/$size',
          );
        }
        response.headers
          ..set(HttpHeaders.acceptRangesHeader, 'bytes')
          ..set(HttpHeaders.cacheControlHeader, 'no-store')
          ..contentType = ContentType.parse(file['mime']);
        response.contentLength = end - start;
        if (request.method == 'GET') {
          await response.addStream(store.read(file, start, end, valid));
        }
      } catch (_) {
        // A seek, lock, or teardown can close the decoder mid-stream.
        try {
          if (!response.headers.chunkedTransferEncoding) {
            response.statusCode = HttpStatus.serviceUnavailable;
          }
        } catch (_) {}
      } finally {
        try {
          await response.close();
        } catch (_) {}
      }
    });
    return media;
  }
}
