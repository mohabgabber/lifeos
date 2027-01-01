part of 'main.dart';

Future<String?>? _browserJob;
Future<String?> _browserInstall() =>
    _browserJob ??= _copyCompanion().catchError((Object _) => null);

Future<String?> _copyCompanion() async {
  final base = Platform.environment['LOCALAPPDATA'];
  if (base == null || base.isEmpty || !windowsClient) {
    return null;
  }
  final source = Directory(
    '${File(Platform.resolvedExecutable).parent.path}/data/browser',
  );
  if (!await source.exists()) {
    return null;
  }
  final parent = await Directory('$base/LifeOS').create(recursive: true);
  final live = Directory('${parent.path}/Extension');
  final backup = Directory('${parent.path}/Extension.previous');
  if (!await live.exists() && await backup.exists()) {
    await backup.rename(live.path);
  }
  final files = await source
      .list(followLinks: false)
      .where((e) => e is File)
      .cast<File>()
      .toList();
  Future<bool> identicalBundle(Directory dir) async {
    for (final f in files) {
      final out = File('${dir.path}/${f.uri.pathSegments.last}');
      if (!await out.exists() ||
          await out.length() != await f.length() ||
          sha256.convert(await out.readAsBytes()) !=
              sha256.convert(await f.readAsBytes())) {
        return false;
      }
    }
    return true;
  }

  final spec = jsonDecode(
    await File('${source.path}/manifest.json').readAsString(),
  );
  if (spec['manifest_version'] != 3 || spec['key'] == null) {
    return null;
  }
  if (await identicalBundle(live)) {
    return live.path;
  }
  final stage = await parent.createTemp('Extension.stage-');
  try {
    for (final f in files) {
      await f.copy('${stage.path}/${f.uri.pathSegments.last}');
    }
    if (!await identicalBundle(stage)) {
      return null;
    }
    if (await live.exists()) {
      final old = File('${live.path}/manifest.json');
      if (!await old.exists() ||
          jsonDecode(await old.readAsString())['key'] != spec['key']) {
        return null;
      }
      if (await backup.exists()) {
        final oldSpec = jsonDecode(
          await File('${backup.path}/manifest.json').readAsString(),
        );
        if (oldSpec['key'] != spec['key']) {
          return null;
        }
        await backup.delete(recursive: true);
      }
      await live.rename(backup.path);
    }
    try {
      await stage.rename(live.path);
    } catch (_) {
      if (!await live.exists() && await backup.exists()) {
        await backup.rename(live.path);
      }
      rethrow;
    }
    return live.path;
  } finally {
    if (await stage.exists()) {
      await stage.delete(recursive: true);
    }
  }
}

class _ExtensionLocation extends StatelessWidget {
  const _ExtensionLocation();
  @override
  Widget build(BuildContext context) => FutureBuilder<String?>(
    future: _browserInstall(),
    builder: (context, state) {
      final folder = state.data;
      if (folder == null) {
        return state.connectionState == ConnectionState.done
            ? const Text('Managed extension unavailable. Use the ZIP below.')
            : const LinearProgressIndicator();
      }
      return ExpansionTile(
        leading: const Icon(Icons.extension_outlined),
        title: const Text('Browser extension'),
        subtitle: const Text('Managed by LifeOS on this PC'),
        childrenPadding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
        expandedAlignment: Alignment.centerLeft,
        children: [
          SelectableText(folder),
          Wrap(
            spacing: 8,
            children: [
              TextButton.icon(
                onPressed: () => Clipboard.setData(ClipboardData(text: folder)),
                icon: const Icon(Icons.copy),
                label: const Text('Copy path'),
              ),
              TextButton.icon(
                onPressed: () =>
                    links.launchUrl(Uri.directory(folder, windows: true)),
                icon: const Icon(Icons.folder_open),
                label: const Text('Open folder'),
              ),
            ],
          ),
          const Text(
            'Open chrome://extensions or edge://extensions. Enable Developer mode, choose Load unpacked and select this folder. After updates, use Reload on the extension card. Moving from another folder? Finish syncing there first, then switch to this copy and confirm pairing before discarding the old files.',
          ),
        ],
      );
    },
  );
}
