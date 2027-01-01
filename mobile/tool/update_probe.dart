// Standalone native-channel smoke test for a disposable Android emulator.
// No sign-in, household data, real APK or installer interaction is needed.
import 'package:lifeos/api.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  try {
    final build = await LedgerApi().installedBuild();
    if (build <= 0) throw StateError('Invalid installed build');
    const host = 'https://updates.invalid';
    final next = build + 1;
    await device.invokeMethod<void>('watchUpdates', {
      'origin': host,
      'versionCode': next,
    });
    final opened = await device.invokeMethod<bool>('update', {
      'url': '$host/api/app.apk',
      'versionCode': next,
      'sha256': 'a' * 64,
    });
    if (opened != false) throw StateError('Unexpected installer');
    for (final name in ['publication', 'report', 'readingPdf', 'update']) {
      try {
        await device.invokeMethod<bool>(name, {'url': 'invalid:'});
        throw StateError('Invalid input accepted');
      } on PlatformException catch (error) {
        if (error.code != 'device') rethrow;
      }
    }
    final again = await LedgerApi().installedBuild();
    if (again != build) throw StateError('Device channel busy');
    debugPrint('UPDATE_PROBE_OK installed=$build requested=$next');
    runApp(const MaterialApp(home: Text('Device update checks passed')));
  } catch (error) {
    debugPrint('UPDATE_PROBE_FAILED $error');
    rethrow;
  }
}
