import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:lifeos/api.dart';

class _PrivacyFolder extends FilePickerPlatform {
  Uri? folder;
  @override
  Future<Uri?> pickDirectory({
    String? dialogTitle,
    String? initialDirectory,
    AndroidOptions androidOptions = const AndroidOptions(),
    WindowsOptions windowsOptions = const WindowsOptions(),
    LinuxOptions linuxOptions = const LinuxOptions(),
    WebOptions webOptions = const WebOptions(),
  }) async => folder;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test(
    'Private export cancellation, truncation, completed save and lock',
    () async {
      final folder = await Directory.systemTemp.createTemp(
        'lifeos-export-test-',
      );
      final original = FilePickerPlatform.instance;
      final picker = _PrivacyFolder();
      addTearDown(() async {
        FilePickerPlatform.instance = original;
        debugDefaultTargetPlatformOverride = null;
        await folder.delete(recursive: true);
      });
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      FilePickerPlatform.instance = picker;
      var requests = 0;
      var data = <int>[80, 75, 5];
      final api = LedgerApi(
        client: MockClient((req) async {
          requests++;
          expect(
            req.url.toString(),
            'https://example.org/api/v1/privacy/export',
          );
          return http.Response.bytes(
            data,
            200,
            headers: {'content-type': 'application/zip'},
          );
        }),
      )..origin = 'https://example.org';
      final body = {'scope': 'routes'};
      expect(await api.exportPersonal(body), isFalse);
      expect(requests, 0);
      picker.folder = folder.uri;
      await expectLater(api.exportPersonal(body), throwsA(isA<ApiFailure>()));
      expect(await folder.list().toList(), isEmpty);
      data = [80, 75, 5, 6, ...List.filled(18, 0)];
      var bytes = 0;
      expect(
        await api.exportPersonal(body, onProgress: (size) => bytes = size),
        isTrue,
      );
      expect(bytes, 22);
      final result = await folder.list().single as File;
      expect(result.path, endsWith('.zip'));
      expect(await result.readAsBytes(), orderedEquals(data));
      await expectLater(
        api.exportPersonal(body, onProgress: (_) => api.obscured.value = true),
        throwsA(isA<ApiFailure>()),
      );
      expect(await folder.list().length, 1);
      expect(requests, 3);
    },
  );
}
