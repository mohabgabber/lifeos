import 'package:lifeos/download_recovery.dart' show recoveryAuthorized;
import 'package:lifeos/main.dart' show CinemaTabLease;
import 'package:lifeos/music.dart'
    show musicPlaybackLevel, speechPauseEnd;
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('only authenticated unprotected media can resume unattended', () {
    final row = <String, dynamic>{
      'app': 'music',
      'sessionDigest': 'owner',
      'flow': 'download',
      'paused': false,
      'ownerPaused': false,
      'due': 900,
    };
    final grant = <String, dynamic>{
      'member': 'member1',
      'pinEnabled': false,
      'locked': false,
    };
    bool admitted({
      Map<String, dynamic> change = const {},
      Map<String, dynamic> access = const {},
    }) => recoveryAuthorized(
      {...row, ...change},
      {...grant, ...access},
      'owner',
      1000,
    );
    for (final app in ['music', 'cinema', 'learning']) {
      expect(admitted(change: {'app': app}), isTrue);
    }
    for (final change in [
      {'app': 'private'},
      {'paused': true},
      {'ownerPaused': true},
      {'flow': 'upload'},
      {'due': 1100},
      {'sessionDigest': 'other'},
    ]) {
      expect(admitted(change: change), isFalse);
    }
    for (final access in [
      {'member': null},
      {'pinEnabled': true},
      {'locked': true},
      {'localIndex': {}},
    ]) {
      expect(admitted(access: access), isFalse);
    }
  });
  test(
    'Cinema grant retained on original tab only until revoked or expired',
    () {
      final lease = CinemaTabLease();
      final now = DateTime.utc(2026, 10, 2);
      final until = now.add(const Duration(minutes: 2));
      lease.issue(1, 9, 'proof', until);
      expect(lease.forTab(2, 9, now), isNull);
      expect(lease.forTab(1, 9, now)?['grant'], 'proof');
      expect(lease.forTab(1, 9, until), isNull);
      lease.issue(1, 9, 'proof', until);
      expect(lease.forTab(1, 10, now), isNull);
      expect(lease.forTab(1, 9, now), isNull);
      lease.issue(1, 9, 'proof', until);
      lease.revoke();
      expect(lease.forTab(1, 9, now), isNull);
    },
  );
  test('pause shortening leaves speech on both sides untouched', () {
    const pauses = [
      [1, 3],
      [8, 12],
      [40, 44],
    ];
    expect(speechPauseEnd(pauses, 8.2, trim: true), isNull);
    expect(speechPauseEnd(pauses, 8.3, trim: true), 12);
    expect(speechPauseEnd(pauses, 11.9, trim: true), isNull);
    expect(speechPauseEnd(pauses, 20), isNull);
    expect(speechPauseEnd(pauses, 43.9), 44);
    expect(
      speechPauseEnd([
        [0, null],
      ], 0),
      isNull,
    );
  });
  test('measured loudness respects sample peaks and continuous album gain', () {
    double level(double loudness, double peak, {bool album = false}) =>
        musicPlaybackLevel(
          volume: .6,
          metadata: {},
          continuousAlbum: album,
          analysis: {'integrated': loudness, 'samplePeak': peak},
        );
    expect(level(-10, .9), lessThan(.3));
    expect(level(-28, .98), lessThan(.55));
    expect(level(-28, .2), greaterThan(.6));
    expect(level(-28, .2, album: true), level(-10, .9, album: true));
  });
}
