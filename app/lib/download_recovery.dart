import 'dart:async';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'api.dart';
import 'learning.dart' show matchesCourseTicket;
import 'windows_courses.dart';

const _recovery = MethodChannel('lifeos/recovery');

/// Admission is deliberately narrower than the interactive queue. Never use
/// a remembered PIN grant after the process has gone away.
bool recoveryAuthorized(Json entry, Json grant, String session, int now) =>
    session.isNotEmpty &&
    entry['sessionDigest'] == session &&
    entry['flow'] == 'download' &&
    const {'music', 'learning', 'cinema'}.contains(entry['app']) &&
    entry['paused'] == false &&
    entry['ownerPaused'] == false &&
    (entry['due'] as int? ?? 0) <= now &&
    grant['member'] != null &&
    grant['locked'] != true &&
    grant['pinEnabled'] != true &&
    grant['localIndex'] == null;

/// Android owns the lifecycle and stops this secondary engine before launching
/// an Activity. Only write verified blocks. Let the normal app reconcile its
/// manifest on next launch, even after an abrupt stop between two blocks.
Future<void> resumeDeviceDownloads() async {
  WidgetsFlutterBinding.ensureInitialized();
  final api = LedgerApi();
  String result = 'unlock';
  try {
    await api.restore();
    if (api.token.isNotEmpty && api.deviceTimeout < 0) {
      await api.request('v1/preferences');
      final center = api.transfers;
      await center.init(headless: true);
      final jobs = center.recoveryRows;
      final runner = _Recovery(api);
      bool locked = false, retry = false;
      for (final entry in jobs) {
        if (entry['paused'] == true || entry['ownerPaused'] == true) continue;
        if ((entry['due'] as int? ?? 0) > runner.now) {
          retry = true;
          continue;
        }
        final app = entry['app'];
        if (entry['sessionDigest'] != center.sessionDigest ||
            entry['flow'] != 'download' ||
            !const {'learning', 'cinema', 'music'}.contains(app)) {
          locked = true;
          continue;
        }
        try {
          final access = app == 'cinema'
              ? await api.cinema('access')
              : await api.post('v1/$app/access', {});
          if (!recoveryAuthorized(
            entry,
            access,
            center.sessionDigest,
            runner.now,
          )) {
            locked = true;
            continue;
          }
          await runner.check(entry, 0);
          if (app == 'learning') {
            await runner.lesson(entry, access['member'].toString());
          } else {
            await runner.media(entry);
          }
        } on ApiFailure catch (e) {
          if (e.code == 429 || e.network || e.code >= 500) {
            retry = true;
            break;
          }
          locked = true;
        } on TimeoutException {
          retry = true;
          break;
        } catch (_) {
          locked = true;
        }
      }
      result = retry
          ? 'retry'
          : locked
          ? 'unlock'
          : 'done';
    }
  } on ApiFailure catch (e) {
    if (e.network || e.code == 429 || e.code >= 500) result = 'retry';
  } catch (_) {
    // No diagnostic details leave the engine or reach the notification.
  } finally {
    api.client.close();
    await _recovery.invokeMethod<void>('finish', result);
  }
}

class _Recovery {
  _Recovery(this.api);
  final LedgerApi api;
  int get now => DateTime.now().millisecondsSinceEpoch;
  int last = 0, next = 0;
  Future<void> check(Json entry, int bytes) async {
    final center = api.transfers;
    if (entry['resumeDetails']?['wifi'] == true) center.wifi = true;
    if ((await center.waitReason()).isNotEmpty) {
      throw const ApiFailure(
        'Waiting for a suitable network or schedule.',
        0,
        true,
      );
    }
    if (last + 1200 < now) {
      last = now;
      final total = entry['size'] as int;
      await _recovery.invokeMethod<void>(
        'progress',
        total <= 0 ? -1 : bytes * 100 ~/ total,
      );
    }
  }

  Future<void> throttle(int bytes) async {
    final speed = api.transfers.speed;
    if (speed <= 0) return;
    next = max(now, next) + (bytes * 1000 / (1024 * speed)).ceil();
    await Future<void>.delayed(Duration(milliseconds: max(0, next - now)));
  }

  Future<void> lesson(Json entry, String member) async {
    final disk = await WindowsCourses.open(api.origin, member);
    final id = entry['resource'] as String;
    final source = await disk.saved(id, preferPending: true);
    if (source == null ||
        (source['header']?['snapshot'] ?? source['version']).toString() !=
            entry['revision']) {
      throw const ApiFailure('Refresh this course.');
    }
    final slot = (source['selected'] as List?)?.firstOrNull as String?;
    if (source['selected'] != null && slot == null) return;
    Json? ticket;
    int expires = 0, done = 0;
    await disk.save(
      source,
      slot: slot,
      valid: () => api.token.isNotEmpty,
      checkpoint: (_, _, part) => check(entry, done + part),
      onFile: (file) {
        done += file['size'] as int;
      },
      fetch: (file, start, end) async {
        if (ticket == null ||
            now >= expires ||
            !matchesCourseTicket(file, ticket!)) {
          final fresh = await api.post('v1/learning/stream', {
            'id': id,
            'version': source['version'],
            'slot': file['slot'],
            'offline': true,
          });
          if (!matchesCourseTicket(file, fresh)) {
            throw const ApiFailure('Course file changed.');
          }
          ticket = fresh;
          expires =
              DateTime.parse(fresh['expiresAt']).millisecondsSinceEpoch - 10000;
        }
        final bytes = await api.learningBytes(
          ticket!['path'],
          start: start,
          end: end - 1,
        );
        await throttle(bytes.length);
        return bytes;
      },
    );
  }

  Future<void> media(Json entry) async {
    const chunk = 1048576;
    final music = entry['app'] == 'music';
    final size = entry['size'] as int, id = entry['resource'];
    final details = entry['resumeDetails'] as Json,
        key = details['target'] as String;
    final stat = await _recovery.invokeMapMethod<String, int>(
      music ? 'musicDownloads' : 'cinemaDownloads',
      {
        (music ? 'tracks' : 'videos'): {key: size},
      },
    );
    var done = stat?[key] ?? 0;
    if (done == size) return;
    if (done < 0 || done > size || done % chunk != 0) {
      throw const ApiFailure('Invalid download length.');
    }
    Future<Json> grant() async {
      final ticket = music
          ? await api.post('v1/music/stream', {
              'id': id,
              'slot': details['slot'],
              'offline': true,
            })
          : await api.cinema('stream', body: {'id': id});
      if (ticket['size'] != size ||
          music && ticket['file'] != entry['revision']) {
        throw const ApiFailure('Media changed.');
      }
      final lease = music
          ? ticket
          : await api.cinema('lease', body: {'id': id});
      return {
        'app': entry['app'],
        'id': key,
        'size': size,
        'key': lease['key'],
        'verification': lease['verification'],
        'mime': ticket['mime'] ?? details['mime'],
        'until': DateTime.parse(lease['expiresAt']).millisecondsSinceEpoch,
        'path': ticket['path'],
      };
    }

    var access = await grant();
    final digest = TransferDigest(details['digest'], grant: access);
    if (!digest.required) {
      throw const ApiFailure('Open LifeOS to verify this file.');
    }
    if (done == 0) await _recovery.invokeMethod<void>('prepare', access);
    for (var cursor = 0; cursor < size; cursor += chunk) {
      await check(entry, done);
      if (access['until'] < now + 30000) {
        final renewed = await grant();
        if (access['key'] != renewed['key'] ||
            access['verification'] != renewed['verification']) {
          throw const ApiFailure('Media changed.');
        }
        access = renewed;
      }
      final block = {...access, 'part': cursor ~/ chunk};
      final end = min(size, cursor + chunk);
      final bytes = cursor < done
          ? (await _recovery.invokeMethod<Uint8List>('mediaBlock', block))!
          : music
          ? await api.musicBytes(
              access['path'],
              start: cursor,
              end: end - 1,
              expected: size,
            )
          : await api.cinemaBytes(
              access['path'],
              start: cursor,
              end: end - 1,
              expected: size,
            );
      if (bytes.length != end - cursor) {
        throw const ApiFailure('Incomplete recording.');
      }
      digest.accept(bytes);
      if (cursor < done) continue;
      if (end == size && !digest.verify()) {
        await _recovery.invokeMethod<void>('prepare', access);
        throw const ApiFailure('File verification failed.');
      }
      await _recovery.invokeMethod<void>('store', {...block, 'bytes': bytes});
      done = end;
      await throttle(bytes.length);
    }
  }
}
