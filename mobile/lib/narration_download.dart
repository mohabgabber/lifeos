part of 'narration.dart';

// Keep the original three indices stable for previously saved downloads.
const _archiveFormats = [
  '.mp3',
  '.wav',
  '.instant.wav',
  '.piper.wav',
  '.High.wav',
  '.Standard.wav',
];

/// Explicit saves have a separate lifetime from the disposable playback cache.
/// A complete encrypted file is one resumable unit, independent of page order.
/// No book titles, source text, or API credentials appear in filenames.
class NarrationArchive {
  NarrationArchive(this.clips, this.source);
  final NarrationClips clips;
  final String source;
  Directory? _root;
  Future<Directory> get root async {
    if (_root != null) return _root!;
    final scope = clips.archiveScope;
    final path = scope == null
        ? '${(await clips.folder()).path}/saved'
        : '${(clips.directory ?? await voiceRoot()).path}/kept/$scope';
    return _root = Directory('$path/${voiceHash(source).substring(0, 32)}');
  }

  String? _secret;
  Future<String?> secret({bool create = false}) async {
    check();
    final scope = clips.archiveScope;
    if (scope == null) return clips.api.token;
    if (_secret != null) return _secret;
    // Explicit saves survive session rotation. A per-account key is never
    // stored beside the clips and is never shared with other applications.
    final name = 'lifeos.narration.key.$scope';
    await clips.api.exclusiveStorage(() async {
      check();
      var key = await LedgerApi.storage.read(key: name);
      if (key == null && create) {
        key = requestKey();
        await LedgerApi.storage.write(key: name, value: key);
        if (await LedgerApi.storage.read(key: name) != key) {
          throw const ApiFailure('Unable to secure narration on this device.');
        }
      }
      check();
      _secret = key;
    });
    return _secret;
  }

  void check() {
    if (!clips.valid() ||
        clips.api.token.isEmpty ||
        !clips.hasAccess ||
        clips.owner != voiceUser(clips.api)) {
      throw const ApiFailure('Your session changed.', 403);
    }
  }

  Future<({String suffix, Uint8List bytes})?> read(String key) async {
    check();
    final file = File('${(await root).path}/$key.clip');
    if (!await file.exists()) return null;
    try {
      final length = await file.length();
      if (length <= offlineBlockOverhead + 65 ||
          length > (16 << 20) + offlineBlockOverhead + 1) {
        return null;
      }
      final keyMaterial = await secret();
      if (keyMaterial == null) return null;
      final data = await windowsOfflineBlock(
        keyMaterial,
        'voice-1/$key',
        await file.readAsBytes(),
        false,
      );
      check();
      if (data[0] >= _archiveFormats.length) return null;
      return (
        suffix: _archiveFormats[data[0]],
        bytes: Uint8List.sublistView(data, 1),
      );
    } on ApiFailure {
      rethrow;
    } catch (_) {
      return null;
    }
  }

  Future<void> write(String key, String path) async {
    check();
    final bytes = await File(path).readAsBytes();
    if (bytes.length < 65 || bytes.length > 16 << 20) {
      throw const ApiFailure('Could not verify the saved audio.');
    }
    final data = Uint8List(bytes.length + 1)
      ..[0] = _archiveFormats.lastIndexWhere(path.endsWith);
    data.setRange(1, data.length, bytes);
    final encoded = await windowsOfflineBlock(
      (await secret(create: true))!,
      'voice-1/$key',
      data,
      true,
    );
    check();
    final dir = await (await root).create(recursive: true);
    final tmp = File('${dir.path}/${requestKey()}.part');
    try {
      await tmp.writeAsBytes(encoded, flush: true);
      check();
      await tmp.rename('${dir.path}/$key.clip');
    } finally {
      if (await tmp.exists()) await tmp.delete();
    }
  }

  Future<Set<String>> present() async {
    check();
    final dir = await root;
    final keys = <String>{};
    if (await dir.exists()) {
      if (await secret() == null) return keys;
      await for (final file in dir.list(followLinks: false)) {
        if (file is File && file.path.endsWith('.clip')) {
          keys.add(file.uri.pathSegments.last.split('.').first);
        }
      }
    }
    return keys;
  }

  Future<void> remove() async {
    check();
    final dir = await root;
    if (await dir.exists()) await dir.delete(recursive: true);
  }

  Future<void> prepare(
    List<String> lines,
    Json settings,
    bool Function() running,
    void Function(int done) update,
  ) async {
    final seen = <String>{};
    for (final line in lines) {
      if (!running()) return;
      check();
      final key = clips.clipKey(source, line, settings);
      if (!seen.add(key)) continue;
      if (await read(key) == null) {
        final current = await voicePreferences();
        if (clips.clipKey(source, line, current) != key) {
          throw const ApiFailure(
            'Voice settings changed. Reopen your reader to continue.',
          );
        }
        if (!running()) return;
        final audio = await clips.audioFile(line, false, source: source);
        if (!running()) return;
        if (clips.clipKey(source, line, await voicePreferences()) != key) {
          throw const ApiFailure(
            'Voice settings changed. Reopen your reader to continue.',
          );
        }
        await write(key, audio);
      }
      if (!running()) return;
      update(seen.length);
    }
  }
}

class _SaveNarration extends StatefulWidget {
  const _SaveNarration({
    super.key,
    required this.api,
    required this.app,
    required this.source,
    required this.member,
    required this.voice,
    required this.valid,
    required this.content,
    required this.monthFirst,
  });
  final LedgerApi api;
  final String app, source, voice;
  final String? member;
  final bool Function() valid;
  final Iterable<String> Function() content;
  final bool monthFirst;
  @override
  State<_SaveNarration> createState() => _SaveState();
}

class _SaveState extends State<_SaveNarration> {
  late final clips = NarrationClips(
    widget.api,
    widget.app,
    () => mounted && widget.valid(),
    () => mounted && running,
    member: widget.member,
  )..voice = widget.voice;
  late final archive = NarrationArchive(clips, widget.source);
  List<String> lines = [];
  Json settings = {};
  int done = 0;
  bool running = false, loading = true, hasFiles = false;
  int turn = 0;
  String error = '';
  String get label => switch (widget.app) {
    'learning' => 'course',
    _ => 'article',
  };
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  @override
  void dispose() {
    turn++;
    clips.close();
    super.dispose();
  }

  Future<void> load() async {
    try {
      final prefs = await voicePreferences();
      if (!mounted || !widget.valid()) return;
      final texts = widget.content().toList(growable: false);
      final passages = await _passages(texts, widget.monthFirst);
      final have = await archive.present();
      final saved = passages
          .where((s) => have.contains(clips.clipKey(widget.source, s, prefs)))
          .length;
      if (!mounted) return;
      setState(() {
        settings = prefs;
        clips.budget = (prefs['budget'] as num?)?.toInt() ?? 128;
        lines = passages;
        done = saved;
        hasFiles = have.isNotEmpty;
        loading = false;
      });
    } catch (_) {
      if (mounted) {
        setState(() {
          loading = false;
          error = 'Could not check saved narration.';
        });
      }
    }
  }

  static Future<List<String>> _passages(List<String> texts, bool monthFirst) =>
      Isolate.run(
        () => texts
            .expand((text) => spokenPassages(text, monthFirst: monthFirst))
            .where((s) => RegExp('[a-zA-Z]').hasMatch(s))
            .toSet()
            .toList(),
      );
  Future<void> save() async {
    final stamp = ++turn;
    setState(() {
      running = true;
      error = '';
    });
    bool live() => mounted && turn == stamp && widget.valid() && running;
    try {
      await archive.prepare(lines, settings, live, (n) {
        if (live() && n > done) {
          setState(() {
            done = n;
            hasFiles = true;
          });
        }
      });
    } catch (e) {
      if (live()) {
        setState(
          () => error = e is ApiFailure
              ? e.reason
              : 'Save interrupted. Check available space and resume.',
        );
      }
    } finally {
      if (mounted && stamp == turn) {
        clips.close();
        setState(() => running = false);
        await load();
      }
    }
  }

  void pause() {
    turn++;
    clips.close();
    setState(() => running = false);
    unawaited(load());
  }

  Future<void> remove() async {
    setState(() {
      loading = true;
      error = '';
    });
    try {
      await archive.remove();
      await load();
    } catch (_) {
      if (mounted) {
        setState(() {
          loading = false;
          error = 'Could not remove the saved narration.';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    if (loading) return const LinearProgressIndicator();
    if (lines.isEmpty) return Text(error);
    final complete = done == lines.length && !running;
    return Padding(
      padding: const EdgeInsets.only(top: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Divider(),
          Row(
            children: [
              Expanded(
                child: Text(
                  complete
                      ? '${label[0].toUpperCase()}${label.substring(1)} narration saved'
                      : 'Offline $label narration',
                  style: Theme.of(context).textTheme.titleSmall,
                ),
              ),
              if (!complete)
                TextButton.icon(
                  onPressed: running ? pause : save,
                  icon: Icon(running ? Icons.pause : Icons.download_outlined),
                  label: Text(
                    running
                        ? 'Pause'
                        : done == 0
                        ? 'Save all'
                        : 'Resume',
                  ),
                ),
              if (!running && hasFiles)
                IconButton(
                  onPressed: remove,
                  tooltip: 'Remove saved $label narration for all voices',
                  icon: const Icon(Icons.delete_outline),
                ),
            ],
          ),
          LinearProgressIndicator(value: done / lines.length),
          const SizedBox(height: 6),
          Text(
            '$done / ${lines.length} passages · ${complete ? 'Available offline with this voice' : 'Keep this panel open or resume later.'}',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          if (error.isNotEmpty)
            Text(
              error,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
        ],
      ),
    );
  }
}
