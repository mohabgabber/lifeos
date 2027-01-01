import 'dart:convert';
import 'dart:io';

import 'package:lifeos/api.dart';
import 'package:lifeos/main.dart' show chooseCinemaCover;
import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:windows_file_picker/windows_file_picker.dart';

class _CoverPicker extends FilePickerPlatform {
  List<PlatformFile> selection = [];
  @override
  Future<List<PlatformFile>> pickFiles({
    String? dialogTitle,
    String? initialDirectory,
    FileType type = FileType.any,
    List<String>? allowedExtensions,
    Function(FilePickerStatus)? onFileLoading,
    int compressionQuality = 0,
    AndroidOptions androidOptions = const AndroidOptions(),
    DarwinOptions darwinOptions = const DarwinOptions(),
    WindowsOptions windowsOptions = const WindowsOptions(),
    LinuxOptions linuxOptions = const LinuxOptions(),
    WebOptions webOptions = const WebOptions(),
  }) async {
    expect(type, FileType.custom);
    expect(allowedExtensions, ['jpg', 'jpeg', 'png']);
    return selection;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final png = base64Decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
  );
  test('Windows collection cover reads the chosen file, rejects invalid data and allows cancellation', () async {
    final original = FilePickerPlatform.instance;
    final picker = _CoverPicker();
    final dir = await Directory.systemTemp.createTemp('cover-test-');
    addTearDown(() async {
      FilePickerPlatform.instance = original;
      debugDefaultTargetPlatformOverride = null;
      await dir.delete(recursive: true);
    });
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    FilePickerPlatform.instance = picker;
    expect(await chooseCinemaCover(), isNull);
    final file = File('${dir.path}/cover image.png');
    await file.writeAsBytes(png);
    picker.selection = [WindowsPlatformFile.fromPath(file.path)];
    expect(await chooseCinemaCover(), orderedEquals(png));
    await file.writeAsString('Not a photo');
    await expectLater(chooseCinemaCover(), throwsA(isA<ApiFailure>()));
    await file.writeAsBytes(Uint8List(10 * 1024 * 1024 + 1));
    await expectLater(
      chooseCinemaCover(),
      throwsA(
        isA<ApiFailure>().having((e) => e.reason, 'size', contains('10 MiB')),
      ),
    );
  });
  test('Android collection covers still use the Android picker', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.android;
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    addTearDown(() {
      debugDefaultTargetPlatformOverride = null;
      messenger.setMockMethodCallHandler(device, null);
    });
    messenger.setMockMethodCallHandler(device, (call) async {
      expect(call.method, 'pick');
      return {'name': 'cover.png', 'bytes': png};
    });
    expect(await chooseCinemaCover(), orderedEquals(png));
  });
}
