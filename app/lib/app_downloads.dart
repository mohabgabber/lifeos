part of 'main.dart';

enum _PackageFile {
  windows(
    'Windows',
    '64-bit installer · EXE',
    Icons.desktop_windows_rounded,
    'v1/windows',
    'LifeOS-Setup-x64.exe',
  ),
  android(
    'Android',
    'Phone and tablet · APK',
    Icons.android_rounded,
    'app.apk',
    'LifeOS.apk',
  ),
  chrome(
    'Chrome extension',
    'Daily for Chrome · ZIP',
    Icons.extension_rounded,
    'v1/daily/extension.zip',
    'LifeOS-Daily.zip',
  );

  const _PackageFile(
    this.label,
    this.description,
    this.icon,
    this.path,
    this.name,
  );
  final String label, description, path, name;
  final IconData icon;
}

// This picker only affects a manual export. The installed app continues
// receiving verified, universal updates even if the user switches phones.
const _androidVariants = {
  'arm64-v8a': 'ARM64 · Most recent phones',
  'armeabi-v7a': 'ARM · Older 32-bit devices',
  'x86_64': 'x86-64 · Intel and emulators',
};

Map<String, Json> _availableVariants(Json manifest) {
  final choices = <String, Json>{};
  final available = manifest['architectures'];
  if (available is Map) {
    for (final abi in _androidVariants.keys) {
      final item = available[abi];
      if (item is! Json || item['url'] != '/api/app.apk?abi=$abi') continue;
      final hash = item['sha256'];
      final size = item['sizeBytes'];
      if (hash is String &&
          RegExp(r'^[a-f0-9]{64}$').hasMatch(hash) &&
          size is int &&
          size > 0 &&
          size <= 200 * 1024 * 1024) {
        choices[abi] = item;
      }
    }
  }
  return choices;
}

class _AppDownloads extends StatefulWidget {
  const _AppDownloads(this.api);
  final LedgerApi api;
  @override
  State<_AppDownloads> createState() => _AppDownloadsState();
}

class _AppDownloadsState extends State<_AppDownloads> {
  final pending = <_PackageFile>{};
  final result = <_PackageFile, String>{};
  Future<void> save(_PackageFile item) async {
    if (pending.contains(item)) return;
    final api = widget.api, session = api.token, origin = api.origin;
    bool current() =>
        session.isNotEmpty && session == api.token && origin == api.origin;
    if (!current()) return;
    setState(() {
      pending.add(item);
      result[item] = 'Preparing download…';
    });
    String message;
    try {
      String? abi;
      Json? android;
      if (item == _PackageFile.android) {
        final manifest = await api.publishedRelease();
        if (!mounted || !current()) return;
        if (manifest == null) throw const ApiFailure('Release unavailable.');
        android = manifest;
        final choices = _availableVariants(manifest);
        if (choices.isNotEmpty) {
          final selected = await showDialog<String>(
            context: context,
            builder: (context) => SimpleDialog(
              title: const Text('Choose Android installer'),
              children: [
                for (final option in {'': manifest, ...choices}.entries)
                  ListTile(
                    leading: Icon(
                      option.key.isEmpty
                          ? Icons.devices_rounded
                          : Icons.memory_rounded,
                    ),
                    title: Text(
                      _androidVariants[option.key] ??
                          'Universal · All supported devices',
                    ),
                    subtitle: Text(
                      option.value['sizeBytes'] is int
                          ? '${(option.value['sizeBytes'] / 1048576).toStringAsFixed(1)} MiB'
                          : 'APK',
                    ),
                    onTap: () => Navigator.pop(context, option.key),
                  ),
              ],
            ),
          );
          if (!mounted) return;
          if (selected == null || !current()) {
            setState(() {
              pending.remove(item);
              result.remove(item);
            });
            return;
          }
          if (selected.isNotEmpty) {
            abi = selected;
            android = choices[selected]!;
          }
        }
      }
      final fileName = abi == null ? item.name : 'LifeOS-$abi.apk';
      await api.transfers.run(
        'settings',
        'download',
        fileName,
        (job) async {
          await _downloadPackage(
            api,
            item,
            job,
            current,
            (progress) {
              if (mounted && current()) setState(() => result[item] = progress);
            },
            abi: abi,
            android: android,
            fileName: fileName,
          );
        },
        valid: current,
        chunks: true,
      );
      message = 'Saved to Downloads';
    } on ApiFailure catch (e) {
      message = e.reason;
    } on FileSystemException {
      message = 'Check free space and Downloads folder access.';
    } catch (_) {
      message = 'Download interrupted. Tap to retry.';
    }
    if (mounted && current()) {
      setState(() {
        pending.remove(item);
        result[item] = message;
      });
    }
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final wide = windowsClient && box.maxWidth >= 680;
      return Wrap(
        spacing: 12,
        runSpacing: 8,
        children: [
          if (windowsClient)
            SizedBox(width: box.maxWidth, child: const _ExtensionLocation()),
          for (final item in _PackageFile.values)
            SizedBox(
              width: wide ? (box.maxWidth - 24) / 3 : box.maxWidth,
              child: wide
                  ? Card(
                      clipBehavior: Clip.antiAlias,
                      child: InkWell(
                        onTap: pending.contains(item) ? null : () => save(item),
                        child: Padding(
                          padding: const EdgeInsets.all(18),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Icon(item.icon, color: mint),
                              gap(16),
                              Text(item.label, style: heading),
                              gap(6),
                              Text(
                                result[item] ?? item.description,
                                style: muted,
                              ),
                              gap(14),
                              if (pending.contains(item))
                                const LinearProgressIndicator()
                              else
                                Row(
                                  children: [
                                    Icon(
                                      Icons.download_rounded,
                                      size: 18,
                                      color: mint,
                                    ),
                                    const SizedBox(width: 8),
                                    const Text('Download'),
                                  ],
                                ),
                            ],
                          ),
                        ),
                      ),
                    )
                  : ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: Container(
                        width: 42,
                        height: 42,
                        decoration: BoxDecoration(
                          color: mint.withValues(alpha: .1),
                          borderRadius: BorderRadius.circular(14),
                        ),
                        child: Icon(item.icon, color: mint, size: 22),
                      ),
                      title: Text(item.label),
                      subtitle: Text(
                        result[item] ?? item.description,
                        style: muted,
                      ),
                      trailing: pending.contains(item)
                          ? const SizedBox.square(
                              dimension: 20,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : Tooltip(
                              message: 'Download ${item.label}',
                              child: const Icon(Icons.download_rounded),
                            ),
                      onTap: pending.contains(item) ? null : () => save(item),
                    ),
            ),
        ],
      );
    },
  );
}

// These are user-requested exports. Never replace the private updater cache,
// launch a downloaded file, or pass credentials to the browser.
Future<void> _downloadPackage(
  LedgerApi api,
  _PackageFile item,
  DeviceTransfer job,
  bool Function() current,
  ValueChanged<String> progress, {
  required String fileName,
  String? abi,
  Json? android,
}) async {
  void check() {
    if (!current() || !job.live) throw const ApiFailure('Download cancelled.');
  }

  check();
  final uri = Uri.parse('${parseServer(api.origin)}/api/${item.path}')
      .replace(queryParameters: abi == null ? null : {'abi': abi});
  final token = api.token;
  String? digest;
  int? expected;
  if (item != _PackageFile.chrome) {
    final windows = item == _PackageFile.windows;
    final manifest = windows
        ? await api.request('v1/windows/release')
        : android;
    if (manifest == null || windows && !trustedWindowsRelease(manifest)) {
      throw const ApiFailure('Release verification failed. Try again later.');
    }
    digest = (manifest['sha256'] as String).toLowerCase();
    expected = manifest['sizeBytes'] as int?;
    if (expected == null || expected <= 0 || expected > 700 * 1024 * 1024) {
      throw const ApiFailure('Release size unavailable. Try again later.');
    }
  }
  check();
  final dir = windowsClient
      ? await paths.getDownloadsDirectory()
      : await paths.getTemporaryDirectory();
  if (dir == null) throw const ApiFailure('Downloads folder unavailable.');
  await dir.create(recursive: true);
  final stage = await dir.createTemp('lifeos-download-');
  final file = File('${stage.path}/download.part');
  final client = pc_http.Client();
  try {
    check();
    final request = pc_http.Request('GET', uri)
      ..followRedirects = false
      ..headers.addAll({
        'Authorization': 'Bearer $token',
        'X-Ledger': '1',
        'X-Client': windowsClient ? 'windows' : 'android',
        'Accept-Encoding': 'identity',
      });
    final response = await client
        .send(request)
        .timeout(const Duration(seconds: 40));
    if (response.statusCode != 200 ||
        (item == _PackageFile.chrome &&
            response.headers['content-type']?.split(';').first !=
                'application/zip')) {
      throw const ApiFailure('Download unavailable. Tap to retry.');
    }
    final limit = expected ?? 16 * 1024 * 1024;
    job.total = expected ?? response.contentLength ?? 0;
    final out = await file.open(mode: FileMode.write);
    var count = 0;
    final clock = Stopwatch()..start();
    try {
      await for (final bytes in response.stream.timeout(
        const Duration(seconds: 45),
      )) {
        check();
        count += bytes.length;
        if (count > limit) throw const ApiFailure('Unexpected download size.');
        await out.writeFrom(bytes);
        if (clock.elapsedMilliseconds >= 300 || count - job.bytes >= 1048576) {
          await job.checkpoint(count);
          progress(
            job.total > 0
                ? 'Downloading · ${count * 100 ~/ job.total}%'
                : 'Downloading…',
          );
          clock.reset();
        }
      }
    } finally {
      await out.close();
    }
    if (job.total == 0) job.total = count;
    await job.checkpoint(count);
    check();
    progress('Verifying download…');
    if (count == 0 ||
        (job.total > 0 && count != job.total) ||
        (digest != null && await windowsSetupDigest(file.path) != digest)) {
      throw const ApiFailure('File verification failed. Tap to retry.');
    }
    if (item == _PackageFile.chrome) {
      final header = await file.open();
      try {
        if (base64Encode(await header.read(4)) != 'UEsDBA==') {
          throw const ApiFailure('Invalid extension archive. Tap to retry.');
        }
      } finally {
        await header.close();
      }
    }
    check();
    if (windowsClient) {
      final split = fileName.lastIndexOf('.');
      for (var n = 0; ; n++) {
        final suffix = n == 0 ? '' : ' ($n)';
        final target = File(
          '${dir.path}/${fileName.substring(0, split)}$suffix${fileName.substring(split)}',
        );
        if (await target.exists()) continue;
        check();
        await target.create(exclusive: true);
        try {
          await file.rename(target.path);
        } catch (_) {
          await target.delete();
          rethrow;
        }
        break;
      }
    } else {
      final saved = await device.invokeMethod<bool>('publishLifeOSDownload', {
        'file': file.path,
        'name': fileName,
      });
      if (saved != true) throw const ApiFailure('Could not save to Downloads.');
    }
  } finally {
    client.close();
    if (await file.exists()) await file.delete();
    await stage.delete();
  }
}
