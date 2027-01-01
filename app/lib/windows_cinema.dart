import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'windows_music.dart';
import 'windows_offline_block.dart';

// The video decoder gets a revocable range reader. It never receives a
// plaintext filesystem path, a reusable server credential or a decryption key.
class CinemaStorage {
  final channel = const MethodChannel('lifeos/cinema');
  HttpServer? _server;
  Json? _grant;
  String _path = '';
  Future<WindowsMusicStore> get disk async => WindowsMusicStore(
    Directory('${(await getApplicationSupportDirectory()).path}/CinemaOffline'),
    scope: 'cinema',
  );

  Future<Map<String, int>?> invokeMapMethod<K, V>(String op, Json args) async {
    if (!windowsClient) {
      return channel.invokeMapMethod<String, int>(op, args);
    }
    return (await disk).copies((args['videos'] as Map).cast<String, int>());
  }

  Future<List<T>?> invokeListMethod<T>(String op, Json args) =>
      channel.invokeListMethod<T>(op, args);
  Future<T?> invokeMethod<T>(String op, [dynamic args]) async {
    if (!windowsClient) {
      return channel.invokeMethod<T>(op, args);
    }
    if (op == 'forget') {
      return null;
    }
    if (op == 'lock') {
      _grant = null;
      final old = _server;
      _server = null;
      _path = '';
      await old?.close(force: true);
      return null;
    }
    final g = Json.of(args as Json);
    final store = await disk;
    final id = g['id'] as String;
    if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(id)) {
      throw const ApiFailure('Invalid video.');
    }
    if (op == 'delete') {
      if (_grant?['id'] == id) {
        await invokeMethod<void>('lock');
      }
      await store.remove(id);
      final subtitles = Directory('${store.root.path}/captions/$id');
      if (await subtitles.exists()) {
        await subtitles.delete(recursive: true);
      }
      return null;
    }
    if ((g['until'] as int) <= DateTime.now().millisecondsSinceEpoch) {
      throw const ApiFailure('Unlock Cinema to renew access.');
    }
    switch (op) {
      case 'prepare':
        await store.prepare(g['size']);
        return null;
      case 'mediaBlock':
        final offset = (g['part'] as int) * 1048576;
        return await store
                .read(
                  g,
                  offset,
                  min(offset + 1048576, g['size'] as int),
                  () => g['until'] > DateTime.now().millisecondsSinceEpoch,
                )
                .first
            as T;
      case 'store':
        await store.put({...g, 'app': 'cinema'}, g['part'], g['bytes']);
        return null;
      case 'storeCaption':
      case 'readCaption':
        final track = g['track'] as String;
        if (!RegExp(r'^[a-f0-9]{64}$').hasMatch(track)) {
          throw const ApiFailure('Invalid subtitle.');
        }
        final file = File('${store.root.path}/captions/$id/$track');
        if (op == 'readCaption') {
          if (!await file.exists()) {
            return null;
          }
          try {
            final data = await windowsOfflineBlock(
              g['key'],
              'cinema/sub/$id/$track',
              await file.readAsBytes(),
              false,
            );
            return data as T;
          } catch (_) {
            return null;
          }
        }
        await file.parent.create(recursive: true);
        final data = await windowsOfflineBlock(
          g['key'],
          'cinema/sub/$id/$track',
          g['bytes'],
          true,
        );
        final temporary = await File('${file.path}.tmp')
            .writeAsBytes(data, flush: true);
        await temporary.rename(file.path);
        return true as T;
      case 'renewCinema':
        if (_grant?['id'] != id ||
            _grant?['key'] != g['key'] ||
            _grant?['size'] != g['size'] ||
            _grant?['until'] <= DateTime.now().millisecondsSinceEpoch ||
            g['uri'] != _path) {
          return false as T;
        }
        _grant = g;
        return true as T;
      case 'open':
        return await serve(g, null, null, null) as T;
      default:
        throw const ApiFailure('Video operation unavailable.');
    }
  }

  Future<String> serve(
    Json g,
    DeviceTransfer? task,
    Future<Uint8List> Function(int, int)? fetch,
    bool Function()? valid,
  ) async {
    final id = g['id'] as String;
    final store = await disk;
    await close();
    final server = await HttpServer.bind(
      InternetAddress.loopbackIPv4,
      0,
      shared: false,
    );
    final random = Random.secure();
    final route =
        '/${base64Url.encode(List.generate(32, (_) => random.nextInt(256)))}';
    _path = 'http://127.0.0.1:${server.port}$route';
    _grant = g;
    _server = server;
    bool active() =>
        _server == server &&
        _grant?['id'] == id &&
        (valid?.call() ??
            _grant!['until'] > DateTime.now().millisecondsSinceEpoch);
    server.listen((r) async {
      try {
        if (!active() ||
            r.uri.path != route ||
            !['GET', 'HEAD'].contains(r.method)) {
          r.response.statusCode = 404;
          return;
        }
        final size = g['size'] as int;
        final range = r.headers.value('range');
        int start = 0, end = size;
        if (range != null) {
          final match = RegExp(r'^bytes=(\d*)-(\d*)$').firstMatch(range);
          if (match == null || match[1] == '' && match[2] == '') {
            r.response.statusCode = 416;
            return;
          }
          start = match[1] == ''
              ? max(0, size - int.parse(match[2]!))
              : int.parse(match[1]!);
          if (match[1] != '' && match[2] != '') {
            end = min(size, int.parse(match[2]!) + 1);
          }
          if (start < 0 || start >= end) {
            r.response.statusCode = 416;
            return;
          }
          r.response.statusCode = 206;
          r.response.headers.set(
            'Content-Range',
            'bytes $start-${end - 1}/$size',
          );
        }
        r.response.headers.set('Accept-Ranges', 'bytes');
        r.response.headers.set('Cache-Control', 'no-store');
        r.response.headers.set('Content-Type', g['mime']);
        r.response.contentLength = end - start;
        if (r.method == 'GET') {
          await r.response.addStream(
            task == null
                ? store.read(g, start, end, active)
                : task.play(start, end, fetch!, active),
          );
        }
      } catch (_) {
        /* Controller closed or access ended. */
      } finally {
        try {
          await r.response.close();
        } catch (_) {}
      }
    });
    return _path;
  }

  Future<void> close() async {
    _grant = null;
    final old = _server;
    _server = null;
    _path = '';
    await old?.close(force: true);
  }
}
