import 'dart:async';
import 'dart:convert';
import 'dart:ffi' show DynamicLibrary;
import 'dart:io';
import 'dart:isolate';

import 'package:archive/archive_io.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:crypto/crypto.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show MethodChannel;
import 'package:path_provider/path_provider.dart';
import 'package:sherpa_onnx/sherpa_onnx.dart' as engine;

import 'api.dart';
import 'narration.dart' show Listen;

const piper = 'piper', balanced = 'ljspeech', instant = 'instant';
const _dictionary = (
  file: 'lexicon-en-us.txt',
  size: 6305773,
  hash: '8b67ae549a465eee78f92ecb74644ad90c3c58ce65f19c68baf85878a10ef73a',
);
const _packs = {
  piper: (
    file: 'vits-piper-en_US-ljspeech-medium',
    size: 67169893,
    hash: '3dfb4b759d8be032a4903a9538d128b0fda2a06ab1de6cbc2d93a97e2dd83dba',
  ),
  'Standard': (
    file: 'kokoro-int8-multi-lang-v1_0',
    size: 132371493,
    hash: '986f8279096a8feeba7debbb229c9d878cb52caed46ad53279b2a0557bf121d7',
  ),
  'High': (
    file: 'kokoro-multi-lang-v1_0',
    size: 349894751,
    hash: '554078e536e7f426be00f3bda601307dbc26b3baa3607af962abe61fe167c25c',
  ),
};
const heart = 'af_heart', george = 'bm_george';
String packLabel(String name) =>
    name == piper ? 'Balanced · Piper' : 'Natural · Kokoro $name';
String chosenVoice(Json prefs) {
  final v = prefs['voice'];
  if (v == instant && !allowsDeviceVoice(prefs)) {
    return balanced;
  }
  if (const {heart, george, balanced, instant}.contains(v)) {
    return v;
  }
  return balanced;
}

List<DropdownMenuItem<String>> voiceChoices(Json prefs) => [
  const DropdownMenuItem(value: balanced, child: Text('Balanced · US')),
  const DropdownMenuItem(value: heart, child: Text('Heart · US')),
  const DropdownMenuItem(value: george, child: Text('George · UK')),
  if (allowsDeviceVoice(prefs))
    const DropdownMenuItem(value: instant, child: Text('Instant · Device')),
];
String voiceHash(String s) => sha256.convert(utf8.encode(s)).toString();
String voiceUser(LedgerApi api) => voiceHash('${api.origin}/${api.token}');

Future<void> clearVoiceCache(LedgerApi api, [String? app]) async {
  if (app == null) sharedPiper.close();
  final who = voiceUser(api);
  try {
    final base = (await voiceRoot()).path;
    final target = Directory(app == null ? '$base/$who' : '$base/$who/$app');
    if (await target.exists()) {
      await target.delete(recursive: true);
    }
  } catch (_) {}
}

Future<void> clearRetiredAudio(String server, String member, String app) async {
  if (app != 'books' && app != 'newsroom') {
    return;
  }
  final key = voiceHash(jsonEncode([server, member, app])).substring(0, 32);
  final dir = Directory('${(await voiceRoot()).path}/kept/$key');
  if (await dir.exists()) {
    await dir.delete(recursive: true);
  }
  await LedgerApi.storage.delete(key: 'lifeos.narration.key.$key');
}

Future<Directory> voiceRoot() async =>
    Directory('${(await getApplicationSupportDirectory()).path}/listen-1')
        .create(recursive: true);
Future<Directory> voiceFolder(String owner) async =>
    Directory('${(await voiceRoot()).path}/$owner').create(recursive: true);
const _preferenceKey = 'lifeos.listen.settings';
// Pack completion and playback speed changes can finish in either order.
// Serialize updates so neither replaces the other's preferences.
Future<void>? _writes;
Future<Json> _readPreferences() async =>
    jsonDecode(await LedgerApi.storage.read(key: _preferenceKey) ?? '{}');
Future<Json> voicePreferences() async {
  if (_writes != null) {
    await _writes;
  }
  return _readPreferences();
}

Future<void> saveVoicePreferences(Json update) {
  final task = (_writes ?? Future<void>.value()).then((_) async {
    final updated = {...await _readPreferences(), ...update};
    await LedgerApi.storage.write(
      key: _preferenceKey,
      value: jsonEncode(updated),
    );
  });
  late final Future<void> tail;
  tail = task.catchError((_) {}).whenComplete(() {
    if (identical(_writes, tail)) {
      _writes = null;
    }
  });
  _writes = tail;
  return task;
}

const missingLocalVoice =
    'No offline voice available. Install Balanced in Settings → Narration → Offline voices.';

enum NarrationMode { automatic, device, cloud }

NarrationMode narrationMode(Json prefs) => prefs['localOnly'] == true
    ? NarrationMode.device
    : prefs['cloudOnly'] == true
    ? NarrationMode.cloud
    : NarrationMode.automatic;
bool allowsServerVoice(Json prefs) =>
    narrationMode(prefs) != NarrationMode.device;
bool allowsDeviceVoice(Json prefs) =>
    narrationMode(prefs) != NarrationMode.cloud;
Future<void> setNarrationMode(NarrationMode mode) => saveVoicePreferences({
  'localOnly': mode == NarrationMode.device,
  'cloudOnly': mode == NarrationMode.cloud,
});

Future<Map<String, int>> installedVoicePacks(String root) async {
  final result = <String, int>{};
  for (final name in _packs.keys) {
    if (await voicePackReady(root, name)) {
      result[name] = await File('$root/$name/model.onnx').length();
    }
  }
  return result;
}

Future<void> rememberVoicePack(String root, String name) async {
  final selected = (await voicePreferences())['pack'];
  if (selected is String && await voicePackReady(root, selected)) {
    return;
  }
  if (await voicePackReady(root, name)) {
    await saveVoicePreferences({'pack': name});
  }
}

// Only a fully extracted, verified pack is promoted to its final directory.
// Older versions could lose the preference even though promotion succeeded.
Future<bool> voicePackReady(String root, String name) async {
  if (!_packs.containsKey(name)) {
    return false;
  }
  final dest = Directory('$root/$name'),
      backup = Directory('$root/$name.prior');
  if (!await dest.exists() &&
      await backup.exists() &&
      _installing.value == null &&
      await _validFiles(backup.path, name)) {
    try {
      await backup.rename(dest.path);
    } on FileSystemException {
      /* Another reader may have restored it already. */
    }
  }
  return _validFiles(dest.path, name);
}

Future<bool> _validFiles(String base, String name) async {
  for (final file in [
    'model.onnx',
    'tokens.txt',
    if (name == piper)
      _dictionary.file
    else ...[
      'voices.bin',
      'lexicon-gb-en.txt',
      'lexicon-us-en.txt',
      'espeak-ng-data/phontab',
    ],
  ]) {
    final stat = await File('$base/$file').stat();
    if (stat.type != FileSystemEntityType.file || stat.size <= 0) {
      return false;
    }
  }
  return true;
}

Future<String?> installedVoicePack(String root, Object? selected) async {
  if (selected is String && await voicePackReady(root, selected)) {
    return selected;
  }
  for (final name in const [piper, 'High', 'Standard']) {
    if (await voicePackReady(root, name)) {
      return name;
    }
  }
  return null;
}

Future<String?> compatiblePack(
  String root,
  String voice,
  Object? preference,
) async {
  if (voice == instant) {
    return null;
  }
  if (voice == balanced) {
    return await voicePackReady(root, piper) ? piper : null;
  }
  for (final key in {
    if (preference == 'Standard') 'Standard',
    'High',
    'Standard',
  }) {
    if (await voicePackReady(root, key)) {
      return key;
    }
  }
  return null;
}

// A downloaded Kokoro voice is usable while Piper is missing (and vice
// versa). Never pass the wrong type of ONNX model into the native engine.
Future<({String pack, String voice})?> deviceVoice(
  String root,
  String requested,
  Object? preference,
) async {
  if (requested == instant) {
    return null;
  }
  final exact = await compatiblePack(root, requested, preference);
  if (exact != null) {
    return (pack: exact, voice: requested);
  }
  final other = requested == balanced ? heart : balanced;
  final fallback = await compatiblePack(root, other, preference);
  return fallback == null ? null : (pack: fallback, voice: other);
}

Future<bool> lowPower() async {
  if (Platform.isWindows) {
    try {
      return await const MethodChannel('lifeos/window')
              .invokeMethod<bool>('powerSaving') ??
          false;
    } catch (_) {
      return false;
    }
  }
  if (!Platform.isAndroid) {
    return false;
  }
  try {
    return await device.invokeMethod<bool>('voicePowerSaving') ?? false;
  } catch (_) {
    return false;
  }
}

Future<int?> _space() async {
  try {
    if (Platform.isAndroid) {
      return await device.invokeMethod<int>('voiceFreeSpace');
    }
    if (Platform.isWindows) {
      final result = await Process.run('powershell.exe', [
        '-NoProfile',
        '-NonInteractive',
        '-Command',
        r'([System.IO.DriveInfo]::new($env:LOCALAPPDATA)).AvailableFreeSpace',
      ]);
      return int.tryParse(result.stdout.toString().trim());
    }
  } catch (_) {}
  return null;
}

/// The background reader is deliberately conservative. Explicit saves use
/// their own existing storage, transfer, and access controls.
Future<bool> prepareReading(int bytes) async {
  try {
    final prefs = await voicePreferences();
    final plan = prefs['prep'] ?? 'wifi';
    if (prefs['saver'] == true ||
        plan == 'off' ||
        bytes > 24 << 20 ||
        await lowPower()) {
      return false;
    }
    final network = await Connectivity().checkConnectivity();
    if (network.contains(ConnectivityResult.none)) {
      return false;
    }
    if (plan != 'any' &&
        !network.any(
          (n) =>
              n == ConnectivityResult.wifi || n == ConnectivityResult.ethernet,
        )) {
      return false;
    }
    final free = bytes == 0 ? null : await _space();
    return free == null || free > (128 << 20) + bytes * 2;
  } catch (_) {
    return false;
  }
}

void _unpack(String compressed, String base) {
  final temp = '$base.tar';
  final input = InputFileStream(compressed), output = OutputFileStream(temp);
  try {
    if (!BZip2Decoder().decodeStream(input, output, verify: true)) {
      throw const FormatException();
    }
  } finally {
    input.closeSync();
    output.closeSync();
  }
  final tar = InputFileStream(temp);
  try {
    TarDecoder().decodeStream(
      tar,
      verify: true,
      keepEntries: false,
      callback: (entry) {
        if (!entry.isFile || entry.isSymbolicLink) {
          return;
        }
        final segments = entry.name.split('/').skip(1).toList();
        if (segments.isEmpty ||
            segments.any(
              (s) =>
                  s.isEmpty ||
                  s == '.' ||
                  s == '..' ||
                  s.contains('\\') ||
                  s.contains(':'),
            )) {
          return;
        }
        final dest = File('$base/${segments.join('/')}');
        dest.parent.createSync(recursive: true);
        final writer = OutputFileStream(dest.path);
        try {
          entry.writeContent(writer);
        } finally {
          writer.closeSync();
        }
      },
    );
  } finally {
    tar.closeSync();
  }
}

void _normalizeModel(String base) {
  final onnx = Directory(base)
      .listSync()
      .whereType<File>()
      .firstWhere((f) => f.path.endsWith('.onnx'));
  if (!File('$base/model.onnx').existsSync()) {
    onnx.renameSync('$base/model.onnx');
  }
}

class _PackProgress {
  final String status;
  final double? fraction;
  const _PackProgress(this.status, [this.fraction]);
}

final _installing = ValueNotifier<_PackProgress?>(null);
Future<void> autoInstallVoice() async {
  final prefs = await voicePreferences();
  if (!allowsDeviceVoice(prefs) || prefs['saver'] == true || await lowPower()) {
    return;
  }
  final plan = prefs['wifi'] ?? piper;
  if (plan is! String ||
      !_packs.containsKey(plan) ||
      _installing.value != null) {
    return;
  }
  if (await voicePackReady((await voiceRoot()).path, plan)) {
    return;
  }
  if ((await Connectivity().checkConnectivity()).any(
    (c) => c == ConnectivityResult.wifi || c == ConnectivityResult.ethernet,
  )) {
    await _install(plan);
  }
}

Future<void> _install(String name, {bool repair = false}) async {
  if (_installing.value != null) {
    return;
  }
  _installing.value = _PackProgress('Preparing $name');
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 20);
  try {
    final root = (await voiceRoot()).path;
    final pack = _packs[name]!;
    if (!repair && await voicePackReady(root, name)) {
      await rememberVoicePack(root, name);
      return;
    }
    final free = await _space();
    if (free != null && free < pack.size * 4) {
      throw const ApiFailure('Free up some storage to unpack this voice.');
    }
    Future<File> download(
      ({String file, int size, String hash}) source,
      String filename,
      String target,
    ) async {
      final url = Uri.parse(
        'https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/$filename',
      );
      final archive = File('$root/$target.part');
      var count = await archive.exists() ? await archive.length() : 0;
      if (count > source.size) {
        await archive.delete();
        count = 0;
      }
      if (count < source.size) {
        final request = await client.getUrl(url);
        if (count > 0) {
          request.headers.set(HttpHeaders.rangeHeader, 'bytes=$count-');
        }
        final result = await request.close().timeout(
          const Duration(seconds: 40),
        );
        if (result.statusCode == 200) {
          count = 0;
        } else if (result.statusCode != 206) {
          throw const ApiFailure(
            'Could not reach the voice download. Try again.',
          );
        }
        final sink = archive.openWrite(
          mode: count == 0 ? FileMode.write : FileMode.append,
        );
        try {
          await sink.addStream(
            result.timeout(const Duration(seconds: 45)).map((b) {
              final previous = count * 100 ~/ source.size;
              count += b.length;
              if (count > source.size) {
                throw const FormatException();
              }
              if (count * 100 ~/ source.size != previous) {
                _installing.value = _PackProgress(
                  target == name
                      ? 'Downloading ${packLabel(name)}'
                      : 'Downloading pronunciation dictionary',
                  count / source.size,
                );
              }
              return b;
            }),
          );
        } finally {
          await sink.close();
        }
      }
      _installing.value = const _PackProgress('Verifying your download');
      if (count < source.size) {
        throw const ApiFailure('Download interrupted. Tap download to resume.');
      }
      if ((await sha256.bind(archive.openRead()).first).toString() !=
          source.hash) {
        await archive.delete();
        throw const ApiFailure('Incomplete voice pack. Please download again.');
      }
      return archive;
    }

    final archive = await download(pack, '${pack.file}.tar.bz2', name);
    final dictionary = name == piper
        ? await download(_dictionary, _dictionary.file, '$name.dictionary')
        : null;
    final stage = Directory('$root/$name.stage'), path = archive.path;
    final dest = Directory('$root/$name');
    _installing.value = const _PackProgress('Unpacking voices');
    if (await stage.exists()) {
      await stage.delete(recursive: true);
    }
    final temp = File('$root/$name.stage.tar');
    final base = stage.path;
    try {
      // The path is app-owned and the archive has passed the pinned digest above.
      // Windows ships a native tar decoder. Avoid a second, very large .tar on disk.
      var extracted = false;
      final system = Platform.environment['SystemRoot'];
      if (Platform.isWindows && system != null) {
        final tool = File('$system/System32/tar.exe');
        if (await tool.exists()) {
          await stage.create();
          final result = await Process.run(tool.path, [
            '-xjf',
            path,
            '--strip-components',
            '1',
            '-C',
            base,
          ]);
          extracted = result.exitCode == 0;
        }
      }
      if (!extracted) {
        await Isolate.run(() => _unpack(path, base));
      }
      _installing.value = const _PackProgress('Checking installed voices');
      _normalizeModel(base);
      if (dictionary != null) {
        await dictionary.copy('$base/${_dictionary.file}');
      }
      if (!await _validFiles(base, name)) {
        throw const FormatException();
      }
    } catch (_) {
      throw const ApiFailure(
        'Could not unpack the voices. The verified download is saved. Retry to unpack it again.',
      );
    } finally {
      if (await temp.exists()) {
        await temp.delete();
      }
    }
    final backup = Directory('$root/$name.prior');
    if (await dest.exists()) {
      if (await backup.exists()) {
        await backup.delete(recursive: true);
      }
      await dest.rename(backup.path);
    }
    try {
      await stage.rename(dest.path);
      if (!await _validFiles(dest.path, name)) {
        throw const FormatException();
      }
    } catch (_) {
      if (await backup.exists()) {
        if (await dest.exists()) {
          await dest.rename(stage.path);
        }
        await backup.rename(dest.path);
      }
      rethrow;
    }
    await rememberVoicePack(root, name);
    try {
      if (await backup.exists()) {
        await backup.delete(recursive: true);
      }
      await archive.delete();
      await dictionary?.delete();
    } on FileSystemException {
      /* A working model may still be mapped. */
    }
  } finally {
    client.close(force: true);
    _installing.value = null;
  }
}

// Share only the neural model, never passages or audio. All output paths,
// generation checks, temporaries and caches stay scoped to NarrationClips.
final sharedPiper = VoiceGenerator();
Future<void>? _startingPiper;
Future<void> primePiper() {
  if (_startingPiper != null) return _startingPiper!;
  return _startingPiper = _primePiper().whenComplete(() {
    _startingPiper = null;
  });
}

Future<void> _primePiper() async {
  try {
    final prefs = await voicePreferences();
    if (!allowsDeviceVoice(prefs) ||
        chosenVoice(prefs) != balanced ||
        prefs['saver'] == true ||
        prefs['prep'] == 'off' ||
        await lowPower()) {
      return;
    }
    final root = await voiceRoot();
    if (!await voicePackReady(root.path, piper)) return;
    await sharedPiper.prime();
  } catch (_) {
    // Preloading is optional. Normal playback reports the actual error.
  }
}

class VoiceGenerator {
  VoiceGenerator({this.directory, this.windowsLibraries});
  Future<void> prime() async {
    if (_loading == null) await render(piper, balanced, '', '');
  }

  final Directory? directory;
  final String? windowsLibraries;
  SendPort? _commands;
  Future<SendPort>? _loading;
  String? _activeModel;
  Timer? _evict;
  int _outstanding = 0;
  Future<bool> render(
    String pack,
    String voice,
    String text,
    String path,
  ) async {
    if (!_packs.containsKey(pack)) {
      return false;
    }
    final root = (directory ?? await voiceRoot()).path;
    final base = '$root/$pack';
    if (!await File('$base/model.onnx').exists()) {
      return false;
    }
    if (_activeModel != '$base/$voice') {
      close();
      _activeModel = '$base/$voice';
    }
    final loading = _loading ??= _start(base, voice);
    late final SendPort ready;
    try {
      ready = await loading;
    } catch (_) {
      if (identical(_loading, loading)) {
        close();
      }
      return false;
    }
    if (!identical(_loading, loading) || _activeModel != '$base/$voice') {
      return false;
    }
    _commands = ready;
    _evict?.cancel();
    _outstanding++;
    final port = ReceivePort();
    try {
      ready.send([text, path, port.sendPort]);
      return await port.first.timeout(const Duration(seconds: 18)) == true;
    } on TimeoutException {
      if (identical(_loading, loading)) {
        close();
      }
      return false;
    } finally {
      port.close();
      if (--_outstanding == 0 && _loading != null) {
        _evict = Timer(const Duration(minutes: 2), close);
      }
    }
  }

  Future<SendPort> _start(String base, String voice) async {
    final port = ReceivePort();
    Isolate? worker;
    try {
      worker = await Isolate.spawn(_generate, [
        port.sendPort,
        base,
        voice,
        windowsLibraries ?? '',
      ]);
      final sender =
          await port.first.timeout(const Duration(seconds: 4)) as SendPort;
      return sender;
    } catch (_) {
      worker?.kill(priority: Isolate.immediate);
      rethrow;
    } finally {
      port.close();
    }
  }

  void close() {
    _evict?.cancel();
    _activeModel = null;
    _commands?.send(null);
    if (_commands == null && _loading != null) {
      unawaited(
        _loading!.then<void>((p) => p.send(null), onError: (Object _) {}),
      );
    }
    _commands = null;
    _loading = null;
  }

  static void _generate(List<Object> args) {
    final recv = ReceivePort(),
        base = args[1] as String,
        british = args[2] == george;
    (args[0] as SendPort).send(recv.sendPort);
    engine.OfflineTts? tts;
    recv.listen((event) {
      if (event == null) {
        tts?.free();
        recv.close();
        return;
      }
      final reply = event[2] as SendPort;
      try {
        if (tts == null) {
          if (Platform.isWindows) {
            // A system ONNX runtime can be too old for this Sherpa build and
            // crash the process. Only use the runtime packaged with LifeOS.
            final override = args[3] as String;
            final dir = override.isEmpty
                ? File(Platform.resolvedExecutable).parent.path
                : override;
            final lib = File('$dir/onnxruntime.dll');
            if (!lib.existsSync()) {
              throw const FormatException('Missing ONNX runtime');
            }
            DynamicLibrary.open(lib.path);
            engine.initBindings(dir);
          } else {
            engine.initBindings();
          }
        }
        final isPiper = args[2] == balanced;
        tts ??= engine.OfflineTts(
          engine.OfflineTtsConfig(
            model: isPiper
                ? engine.OfflineTtsModelConfig(
                    numThreads:
                        Platform.isWindows && Platform.numberOfProcessors >= 6
                        ? 3
                        : 2,
                    vits: engine.OfflineTtsVitsModelConfig(
                      model: '$base/model.onnx',
                      tokens: '$base/tokens.txt',
                      // Sherpa 2.x ignores the old eSpeak dataDir.
                      lexicon: '$base/${_dictionary.file}',
                    ),
                  )
                : engine.OfflineTtsModelConfig(
                    numThreads: 2,
                    kokoro: engine.OfflineTtsKokoroModelConfig(
                      model: '$base/model.onnx',
                      voices: '$base/voices.bin',
                      tokens: '$base/tokens.txt',
                      lexicon: british
                          ? '$base/lexicon-gb-en.txt'
                          : '$base/lexicon-us-en.txt',
                    ),
                  ),
          ),
        );
        if (event[0] == '' && event[1] == '') {
          reply.send(true);
          return;
        }
        final sound = tts!.generate(
          text: event[0],
          sid: isPiper
              ? 0
              : british
              ? 26
              : 3,
          speed: british ? 1 : 0.99,
        );
        reply.send(
          sound.sampleRate > 0 &&
              sound.samples.any((sample) => sample.abs() > 0.001) &&
              engine.writeWave(
                filename: event[1],
                samples: sound.samples,
                sampleRate: sound.sampleRate,
              ),
        );
      } catch (_) {
        reply.send(false);
      }
    });
  }
}

class NarrationSettings extends StatefulWidget {
  const NarrationSettings({super.key, required this.api, this.voiceInventory});
  @visibleForTesting
  final Map<String, int>? voiceInventory;
  final LedgerApi api;
  @override
  State<NarrationSettings> createState() => _Settings();
}

String _size(int bytes) => '${(bytes / 1000000).toStringAsFixed(1)} MB';
String pronounceForMember(String text, Json prefs, String owner) {
  final words = prefs['pronounce.$owner'];
  if (words is! Map || words.isEmpty) {
    return text;
  }
  final keys =
      words.keys
          .whereType<String>()
          .where((k) => k.isNotEmpty && k.length <= 48)
          .take(100)
          .toList()
        ..sort((a, b) => b.length.compareTo(a.length));
  if (keys.isEmpty) {
    return text;
  }
  final pattern = RegExp(
    r'(?<![a-zA-Z0-9])(?:' +
        keys.map(RegExp.escape).join('|') +
        r')(?![a-zA-Z0-9])',
    caseSensitive: false,
  );
  final lookup = {for (final k in keys) k.toLowerCase(): words[k]};
  final spoken = text.replaceAllMapped(
    pattern,
    (match) => lookup[match[0]!.toLowerCase()] as String? ?? match[0]!,
  );
  if (spoken.length > 400) {
    throw const ApiFailure('Shorten your pronunciation for this passage.');
  }
  return spoken;
}

class _Settings extends State<NarrationSettings> {
  Widget pronunciations() {
    final owner = voiceUser(widget.api), key = 'pronounce.$owner';
    final dictionary = Json.of(prefs[key] ?? {});
    return ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: const Text('Personal pronunciations'),
      subtitle: Text(
        '${dictionary.length} saved for this account on this device',
      ),
      children: [
        for (final entry in dictionary.entries)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(entry.key),
            subtitle: Text(entry.value),
            trailing: Wrap(
              children: [
                Listen(
                  key: ValueKey((entry.key, entry.value, chosenVoice(prefs))),
                  api: widget.api,
                  app: 'home',
                  title: 'Pronunciation',
                  text: 'Say ${entry.key}.',
                  compact: true,
                  preview: true,
                ),
                IconButton(
                  tooltip: 'Forget pronunciation',
                  onPressed: () => run(
                    () => saveVoicePreferences({
                      key: dictionary..remove(entry.key),
                    }),
                  ),
                  icon: const Icon(Icons.close),
                ),
              ],
            ),
          ),
        if (dictionary.length < 100)
          TextButton.icon(
            icon: const Icon(Icons.add),
            label: const Text('Add a name or term'),
            onPressed: () async {
              var written = '', spoken = '';
              final ok = await showDialog<bool>(
                context: context,
                builder: (ctx) => StatefulBuilder(
                  builder: (ctx, redraw) => AlertDialog(
                    title: const Text('Pronunciation'),
                    content: SingleChildScrollView(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          TextField(
                            autofocus: true,
                            maxLength: 48,
                            decoration: const InputDecoration(
                              labelText: 'Written term',
                            ),
                            onChanged: (x) => redraw(() => written = x.trim()),
                          ),
                          TextField(
                            maxLength: 72,
                            decoration: const InputDecoration(
                              labelText: 'Read it as',
                            ),
                            onChanged: (x) => redraw(() => spoken = x.trim()),
                          ),
                        ],
                      ),
                    ),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.pop(ctx),
                        child: const Text('Cancel'),
                      ),
                      FilledButton(
                        onPressed: written.isEmpty || spoken.isEmpty
                            ? null
                            : () => Navigator.pop(ctx, true),
                        child: const Text('Save'),
                      ),
                    ],
                  ),
                ),
              );
              if (!mounted || ok != true || owner != voiceUser(widget.api)) {
                return;
              }
              dictionary.removeWhere(
                (k, _) => k.toLowerCase() == written.toLowerCase(),
              );
              dictionary[written] = spoken;
              await run(() => saveVoicePreferences({key: dictionary}));
            },
          ),
      ],
    );
  }

  Json prefs = {};
  int? free;
  Map<String, int> installed = {};
  String error = '';
  int revision = 0;
  bool loaded = false;
  String? get selectedDevicePack {
    final speaker = chosenVoice(prefs);
    if (speaker == instant || !allowsDeviceVoice(prefs)) {
      return null;
    }
    if (speaker == balanced) {
      return piper;
    }
    if (prefs['pack'] == 'Standard' && installed.containsKey('Standard')) {
      return 'Standard';
    }
    return installed.containsKey('High') ? 'High' : 'Standard';
  }

  @override
  void initState() {
    super.initState();
    _installing.addListener(completed);
    unawaited(load());
  }

  void completed() {
    if (_installing.value == null) {
      unawaited(load());
    }
  }

  @override
  void dispose() {
    _installing.removeListener(completed);
    super.dispose();
  }

  Future<void> load() async {
    final ticket = ++revision;
    try {
      final settings = await voicePreferences();
      if (!mounted || ticket != revision) {
        return;
      }
      prefs = settings;
      final available =
          widget.voiceInventory ??
          await installedVoicePacks((await voiceRoot()).path);
      final selected = settings['pack'];
      final pack = available.containsKey(selected)
          ? selected
          : (available.containsKey('High')
                ? 'High'
                : available.keys.firstOrNull);
      if (!mounted || ticket != revision) {
        return;
      }
      if (pack != settings['pack'] && _installing.value == null) {
        await saveVoicePreferences({'pack': pack});
        settings['pack'] = pack;
      }
      if (!mounted || ticket != revision) {
        return;
      }
      setState(() {
        loaded = true;
        prefs = settings;
        installed = available;
      });
      if (widget.voiceInventory != null) {
        return;
      }
      final space = await _space();
      if (mounted && ticket == revision) {
        setState(() {
          free = space;
        });
      }
    } catch (_) {
      if (mounted && ticket == revision) {
        setState(() {
          loaded = true;
          error =
              'Could not check installed voices. Reopen Settings to try again.';
        });
      }
    }
  }

  Future<void> run(Future<void> Function() action) async {
    try {
      if (mounted) {
        setState(() => error = '');
      }
      await action();
    } catch (e) {
      if (mounted) {
        setState(
          () => error = e is ApiFailure
              ? e.reason
              : 'Download interrupted. Tap download to resume.',
        );
      }
    } finally {
      await load();
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final detail = theme.textTheme.bodySmall?.copyWith(
      color: colors.onSurfaceVariant,
    );
    final mode = narrationMode(prefs);
    final speaker = chosenVoice(prefs);
    final pack = selectedDevicePack;
    final offlineReady = pack != null && installed.containsKey(pack);
    final speed = (prefs['speed'] as num?)?.toDouble() ?? 1;
    final budget = prefs['budget'] ?? 128;
    final connection = prefs['prep'] ?? 'wifi';
    final automatic = prefs['wifi'] ?? piper;

    Widget picker<T>(
      String label,
      T value,
      List<DropdownMenuItem<T>> choices,
      Future<void> Function(T) save,
    ) => DropdownButtonFormField<T>(
      key: ValueKey((label, value)),
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(
        labelText: label,
        border: const OutlineInputBorder(),
      ),
      items: choices,
      onChanged: (next) {
        if (next != null && next != value) {
          unawaited(run(() => save(next)));
        }
      },
    );

    DropdownMenuItem<T> choice<T>(T value, String label) => DropdownMenuItem(
      value: value,
      child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis),
    );

    Widget group(
      String name,
      IconData icon,
      String summary,
      List<Widget> children,
    ) => ExpansionTile(
      key: PageStorageKey(name),
      tilePadding: EdgeInsets.zero,
      childrenPadding: const EdgeInsets.only(top: 10, bottom: 12),
      expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
      leading: Icon(icon),
      title: Text(name),
      subtitle: Text(summary, style: detail),
      children: children,
    );

    if (!loaded) {
      return const LinearProgressIndicator();
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        Material(
          color: colors.primary.withValues(alpha: .06),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(18),
            side: BorderSide(color: colors.primary.withValues(alpha: .16)),
          ),
          child: Padding(
            padding: const EdgeInsets.all(14),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                picker<String>(
                  'English voice',
                  speaker,
                  voiceChoices(prefs),
                  (v) => saveVoicePreferences({'voice': v}),
                ),
                const SizedBox(height: 8),
                Text(
                  speaker == instant
                      ? 'Uses your device’s English voice.'
                      : mode == NarrationMode.cloud
                      ? 'Generated on the LifeOS server.'
                      : offlineReady
                      ? '${packLabel(pack)} is ready offline.'
                      : mode == NarrationMode.device
                      ? 'Install ${packLabel(pack!)} below or choose an installed voice to listen offline.'
                      : 'Download ${packLabel(pack!)} below to use this voice offline. Your device voice can fill in.',
                  style: detail,
                ),
                Align(
                  alignment: Alignment.centerLeft,
                  child: Listen(
                    key: ValueKey((
                      'preview',
                      speaker,
                      mode,
                      prefs['pack'],
                      speed,
                    )),
                    api: widget.api,
                    app: 'home',
                    title: 'English voice preview',
                    preview: true,
                    text: 'Good morning. Your first focus session starts at nine. Shall we review the plan together?',
                  ),
                ),
                const SizedBox(height: 4),
                pronunciations(),
                Text('Reading speed', style: theme.textTheme.labelLarge),
                const SizedBox(height: 4),
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final n in [.75, 1.0, 1.25, 1.5, 1.75, 2.0])
                      ChoiceChip(
                        showCheckmark: false,
                        label: Text(n == 1 ? '1×' : '$n×'),
                        selected: speed == n,
                        onSelected: (_) =>
                            run(() => saveVoicePreferences({'speed': n})),
                      ),
                  ],
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 20),
        picker<NarrationMode>('Where to generate audio', mode, [
          choice(NarrationMode.automatic, 'Automatic'),
          choice(NarrationMode.device, 'Device only'),
          choice(NarrationMode.cloud, 'Cloud only'),
        ], setNarrationMode),
        const SizedBox(height: 8),
        Text(switch (mode) {
          NarrationMode.device =>
            'Text stays on this device. Requires an installed voice.',
          NarrationMode.cloud =>
            'Sends text to the LifeOS server. Requires a connection.',
          NarrationMode.automatic => 'Tries your device first. Sends text to LifeOS if local speech fails.',
        }, style: detail),
        const SizedBox(height: 10),
        if (error.isNotEmpty)
          Text(error, style: TextStyle(color: colors.error)),
        ValueListenableBuilder(
          valueListenable: _installing,
          builder: (context, job, _) => job != null
              ? Column(
                  children: [
                    Text(job.status),
                    LinearProgressIndicator(value: job.fraction),
                  ],
                )
              : group(
                  'Offline voices',
                  Icons.download_outlined,
                  [
                    installed.isEmpty
                        ? 'None installed'
                        : '${installed.length} installed',
                    if (free != null) '${_size(free!)} available',
                  ].join(' · '),
                  [
                    if (installed.keys.where((k) => k != piper).length > 1) ...[
                      picker<String>(
                        'Kokoro quality',
                        prefs['pack'] == 'Standard' ? 'Standard' : 'High',
                        [
                          for (final name in installed.keys.where(
                            (k) => k != piper,
                          ))
                            choice(name, name),
                        ],
                        (v) => saveVoicePreferences({'pack': v}),
                      ),
                      const SizedBox(height: 12),
                    ],
                    Text(
                      'Balanced uses Piper. Heart and George share the Natural voice pack.',
                      style: detail,
                    ),
                    for (final item in _packs.entries)
                      ListTile(
                        onTap:
                            installed.containsKey(item.key) &&
                                allowsDeviceVoice(prefs)
                            ? () => run(
                                () => saveVoicePreferences({
                                  'voice': item.key == piper
                                      ? balanced
                                      : chosenVoice(prefs) == george
                                      ? george
                                      : heart,
                                  if (item.key != piper) 'pack': item.key,
                                }),
                              )
                            : null,
                        contentPadding: EdgeInsets.zero,
                        leading: const Icon(Icons.record_voice_over_outlined),
                        title: Text(packLabel(item.key)),
                        subtitle: Text(
                          installed.containsKey(item.key)
                              ? (item.key == selectedDevicePack
                                    ? 'Installed · Default'
                                    : allowsDeviceVoice(prefs)
                                    ? 'Tap to make default'
                                    : 'Installed')
                              : 'Download · ${_size(item.value.size + (item.key == piper ? _dictionary.size : 0))}',
                        ),
                        trailing: installed.containsKey(item.key)
                            ? Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  IconButton(
                                    tooltip: 'Repair ${packLabel(item.key)}',
                                    icon: const Icon(
                                      Icons.build_circle_outlined,
                                    ),
                                    onPressed: !loaded
                                        ? null
                                        : () => run(
                                            () => _install(
                                              item.key,
                                              repair: true,
                                            ),
                                          ),
                                  ),
                                  IconButton(
                                    tooltip: 'Remove ${item.key}',
                                    icon: const Icon(Icons.delete_outline),
                                    onPressed: () => run(() async {
                                      final path = (await voiceRoot()).path;
                                      final target = Directory(
                                        '$path/${item.key}',
                                      );
                                      if (await target.exists()) {
                                        await target.delete(recursive: true);
                                      }
                                      final prior = Directory(
                                        '$path/${item.key}.prior',
                                      );
                                      if (await prior.exists()) {
                                        await prior.delete(recursive: true);
                                      }
                                      if ((prefs['wifi'] ?? piper) ==
                                          item.key) {
                                        await saveVoicePreferences({
                                          'wifi': '',
                                        });
                                      }
                                    }),
                                  ),
                                ],
                              )
                            : IconButton(
                                tooltip: 'Download ${item.key}',
                                icon: const Icon(Icons.download_outlined),
                                onPressed: !loaded
                                    ? null
                                    : () => run(() => _install(item.key)),
                              ),
                      ),

                    const SizedBox(height: 10),
                    picker<String>(
                      'Auto-download on Wi-Fi',
                      automatic,
                      [
                        choice('', 'Off'),
                        for (final label in _packs.keys)
                          choice(label, packLabel(label)),
                      ],
                      (v) async {
                        await saveVoicePreferences({'wifi': v});
                        if (v.isNotEmpty) {
                          await autoInstallVoice();
                        }
                      },
                    ),
                  ],
                ),
        ),
        group(
          'Battery and storage',
          Icons.battery_saver_outlined,
          prefs['saver'] == true ? 'Battery saver on' : '$budget MB cache',
          [
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Save battery'),
              subtitle: const Text('Only prepare the current passage'),
              value: prefs['saver'] == true,
              onChanged: (v) => run(() => saveVoicePreferences({'saver': v})),
            ),
            if (prefs['saver'] != true) ...[
              const SizedBox(height: 12),
              picker<String>('Prepare upcoming lessons', connection, [
                choice('wifi', 'Wi-Fi or Ethernet'),
                choice('any', 'Any connection'),
                choice('off', 'Off'),
              ], (v) => saveVoicePreferences({'prep': v})),
            ],
            const SizedBox(height: 16),
            picker<int>('Audio cache', budget, [
              for (final n in [32, 64, 128, 256, 512]) choice(n, '$n MB'),
            ], (v) => saveVoicePreferences({'budget': v})),
          ],
        ),
      ],
    );
  }
}
