import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Android implements the device channel used in production', () {
    // The widget tests fake device calls. Also check the actual Android handler.
    final activity = File(
      'android/app/src/main/kotlin/co/gabber/expenseledger/MainActivity.kt',
    ).readAsStringSync();
    final handler = activity
        .split('"ledger/device"')
        .last
        .split('private fun finishRequest')
        .first;
    expect(activity, contains('"lifeos/local-files"'));
    expect(activity, contains('LocalArchive.transform('));
    expect(handler, contains('"version"'));
    expect(handler, contains('longVersionCode'));
    expect(handler, contains('"watchUpdates"'));
    final update = handler.split('"update" ->').last.split('else ->').first;
    expect(handler, contains('"update" ->'));
    expect(update, contains('Updates.open('));
    expect(update, contains('Updates.configure('));
    expect(update, contains('/api/app.apk'));
    final article = handler
        .split('"publication" ->')
        .last
        .split('"report"')
        .first;
    expect(article, contains('Intent.ACTION_VIEW'));
    expect(article, isNot(contains('Updates.open(')));
    expect(handler, contains('"readingPdf"'));
    expect(handler, contains('reportPdf('));
    // Both save operations share the native document picker. Only private
    // exports can supply a file from the dedicated temporary directory.
    final save = handler.split('"save", "savePrivacy" ->').last;
    expect(handler, contains('"save", "savePrivacy" ->'));
    expect(save, contains('Intent.ACTION_CREATE_DOCUMENT'));
    expect(save, contains('file.name == "export.part"'));
    expect(save, contains('file.parentFile?.parentFile == cacheDir.canonicalFile'));
    expect(save, contains('pendingBytes = call.argument<ByteArray>("bytes")'));
    for (final method in ['pick', 'camera']) {
      expect(handler, contains('"$method" ->'));
    }
  });
}
