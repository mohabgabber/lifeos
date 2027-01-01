import 'dart:async';
import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'api.dart';

// The active players and course own their state. Only a short-lived, display-only
// summary crosses the native channel. Never export a ticket or a private file.
class CompanionFeed {
  static void Function(LedgerApi, String, Json, DateTime)? publish;
  static bool Function(String)? wants;
  static Future<void> Function(String)? grade;
  static void Function()? advance;
  static String? cardID;
  static Object? owner;
  static int _artRev = 0;
  static void clear() {
    _artRev++;
    grade = null;
    advance = null;
    cardID = null;
    owner = null;
  }

  static void card(
    Object source,
    LedgerApi api,
    Json grant,
    Json? item, {
    required bool reveal,
    required Future<void> Function(String) onGrade,
  }) {
    if (grant['pinEnabled'] != false ||
        grant['restricted'] == true ||
        grant['locked'] == true ||
        item == null) {
      if (owner == source) {
        release(source);
        publish?.call(api, 'learning', {}, DateTime.now());
      }
      return;
    }
    final until = DateTime.tryParse(grant['expiresAt'] ?? '');
    if (until == null || until.isBefore(DateTime.now())) return;
    owner = source;
    cardID = item['id'];
    grade = onGrade;
    publish?.call(api, 'learning', {
      'title': item['front'],
      'detail': reveal ? item['back'] : 'Try to recall the answer',
      'left': reveal ? 'Again' : 'Reveal',
      'right': reveal ? 'Good' : 'Open',
    }, until);
  }

  static void release(Object source) {
    if (owner != source) return;
    owner = null;
    grade = null;
    cardID = null;
  }

  static void song(
    LedgerApi api,
    String title,
    String artist,
    bool playing,
    DateTime until,
    Future<Uint8List> Function()? art,
    void Function() next, {
    String? outputLabel,
  }) {
    advance = next;
    final rev = ++_artRev;
    final data = <String, dynamic>{
      'title': title,
      'detail': [
        artist.trim(),
        outputLabel?.trim() ?? '',
      ].where((t) => t.isNotEmpty).join(' · '),
      'left': playing ? 'Pause' : 'Play',
      'right': 'Next',
    };
    publish?.call(api, 'music', data, until);
    if (art != null && Platform.isAndroid && wants?.call('music') == true) {
      unawaited(_art(api, rev, data, until, art));
    }
  }

  static Future<void> _art(
    LedgerApi api,
    int rev,
    Json data,
    DateTime until,
    Future<Uint8List> Function() load,
  ) async {
    try {
      final original = await load();
      if (rev != _artRev || original.length > 12 * 1024 * 1024) return;
      final codec = await ui.instantiateImageCodec(
        original,
        targetWidth: 128,
        allowUpscaling: false,
      );
      try {
        final image = (await codec.getNextFrame()).image;
        try {
          if (image.height > 512) return;
          final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
          if (rev == _artRev && bytes != null && bytes.lengthInBytes < 180000) {
            publish?.call(api, 'music', {
              ...data,
              'art': bytes.buffer.asUint8List(),
            }, until);
          }
        } finally {
          image.dispose();
        }
      } finally {
        codec.dispose();
      }
    } catch (_) {
      // The music title and controls remain usable without a picture.
    }
  }
}
