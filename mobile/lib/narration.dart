import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter/scheduler.dart';
import 'package:just_audio/just_audio.dart';

import 'api.dart';
import 'diary_audio.dart';
import 'music.dart' show claimStoryAudio, updateStoryAudio;
import 'narration_pack.dart';
import 'speech_english.dart';
import 'windows_offline_block.dart';
export 'narration_pack.dart' show NarrationSettings;
part 'narration_download.dart';

String _prose(String text) {
  final out = <String>[];
  for (final line in text.split('\n')) {
    final row = line.trim();
    if (row.isEmpty) {
      continue;
    }
    final list = RegExp(r'^(?:#{1,6}\s+|[-+•*]\s+|\d+[.)]\s+)').hasMatch(row);
    final words = row
        .replaceAllMapped(RegExp(r'!?\[([^\]]+)\]\([^)]+\)'), (m) => m[1]!)
        .replaceFirst(RegExp(r'^(?:#{1,6}|[-+•*])\s+'), '')
        .replaceAll(RegExp(r'https?://\S+|<[^>]{1,200}>|[*#_\x60]+'), ' ')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    if (words.isEmpty ||
        RegExp(
          r'^(?:[-:| ]+|next lesson|previous lesson|skip to content)$',
          caseSensitive: false,
        ).hasMatch(words)) {
      continue;
    }
    out.add(list && !RegExp(r'[.!?:;]$').hasMatch(words) ? '$words.' : words);
  }
  return out.join(' ');
}

bool _speechBoundary(String value, int i) {
  if (i <= 0 ||
      i >= value.length ||
      value[i] != ' ' ||
      !'.!?;'.contains(value[i - 1])) {
    return false;
  }
  return !_shortForm.hasMatch(value.substring(math.max(0, i - 12), i));
}

final _shortForm = RegExp(
  r'\b(?:dr|mrs?|ms|prof|sr|jr|vs|e\.g|i\.e|(?:[a-z]\.)+[a-z]|[a-z])\.$',
  caseSensitive: false,
);
List<String> spokenPassages(
  String text, {
  bool playback = false,
  bool monthFirst = false,
}) {
  final cleaned = prepareSpeech(
    _prose(text),
    playback: playback,
    monthFirst: monthFirst,
  );
  final parts = <String>[];
  var start = 0;
  while (start < cleaned.length) {
    // Preserve sentence boundaries used by existing offline packs and cursors.
    var limit = math.min(start + (start == 0 ? 84 : 164), cleaned.length);
    {
      for (var i = start + 1; i <= limit && i < cleaned.length; i++) {
        if (_speechBoundary(cleaned, i)) {
          limit = i;
          break;
        }
      }
    }
    final floor = start + (start == 0 ? 11 : 42);
    var end = limit;
    if (end < cleaned.length && !_speechBoundary(cleaned, end)) {
      while (end > floor && !_speechBoundary(cleaned, end)) {
        end--;
      }
      if (end <= floor) {
        end = cleaned.lastIndexOf(' ', limit);
        if (end <= start) {
          end = limit;
        }
      }
      if (cleaned.codeUnitAt(end - 1) >>> 10 == 0x36) {
        end--;
      }
    }
    parts.add(cleaned.substring(start, end).trim());
    start = end;
    while (start < cleaned.length && cleaned[start] == ' ') {
      start++;
    }
  }
  return parts;
}

// A paragraph can move when a course is updated. Keep the closest identical
// spoken sentence, never transfer an offset to a different piece of audio.
({int at, bool same}) resumeSpeech(
  List<String> lines,
  int at,
  String revision,
  String anchor,
) {
  if (lines.isEmpty) {
    return (at: 0, same: false);
  }
  final near = at.clamp(0, lines.length - 1);
  if (anchor.length != 128) {
    return (at: near, same: at == near);
  }
  final digest = anchor.substring(64);
  if (anchor.startsWith(revision) && voiceHash(lines[near]) == digest) {
    return (at: near, same: true);
  }
  for (var d = 0; d < lines.length; d++) {
    for (final i in [near - d, if (d > 0) near + d]) {
      if (i >= 0 && i < lines.length && voiceHash(lines[i]) == digest) {
        return (at: i, same: true);
      }
    }
  }
  return (at: near, same: false);
}

Iterable<String> upcomingPassages(
  List<String> lines,
  int current, {
  List<String> Function()? next,
}) sync* {
  const limit = 4;
  final rest = lines.skip(current + 1).take(limit);
  yield* rest;
  final remaining = limit - rest.length;
  if (remaining > 0 && next != null) {
    yield* next().take(remaining);
  }
}

class _NarrationEnded extends ApiFailure {
  const _NarrationEnded() : super('Return to your reader.', 403);
}

bool _privateVoice(String app) => app == 'finance' || app == 'daily';

class NarrationClips {
  bool get privateVoice => _privateVoice(app);
  // A journal may use the member's selected server voice. Keep generated
  // audio session-local and discard it when this reader closes.
  bool get _ephemeral => privateVoice || app == 'diary';
  NarrationClips(
    this.api,
    this.app,
    this.valid,
    this.active, {
    this.directory,
    this.continueAcrossScreens = false,
    String? windowsLibraries,
    String? member,
  }) : owner = voiceUser(api),
       revision = continueAcrossScreens
           ? api.sessionRevision
           : api.accessRevision,
       archiveScope =
           member != null &&
               member.isNotEmpty &&
               api.token.isNotEmpty &&
               api.origin.isNotEmpty &&
               app == 'learning'
           ? voiceHash(jsonEncode([api.origin, member, app])).substring(0, 32)
           : null,
       _generator = VoiceGenerator(
         directory: directory,
         windowsLibraries: windowsLibraries,
       );
  final int revision;
  final bool continueAcrossScreens;
  bool get hasAccess =>
      revision ==
      (continueAcrossScreens ? api.sessionRevision : api.accessRevision);
  final String? archiveScope;
  final LedgerApi api;
  final String app, owner;
  final bool Function() valid, active;
  final Directory? directory;
  String voice = balanced;
  int budget = 128;
  final VoiceGenerator _generator;
  static final _renders = <(LedgerApi, String), Future<String>>{};
  static final _backgroundJobs = <(LedgerApi, String)>{};
  static Future<void>? _instantIdle;
  // The native OS reader has a single utterance slot. Serialize background
  // preparation, explicit downloads and playback so none can cancel another.
  Future<Uint8List?> synthesize(String text, Future<void> Function() validate) {
    final next = (_instantIdle ?? Future<void>.value()).then((_) async {
      await validate();
      return const MethodChannel('lifeos/reading')
          .invokeMethod<Uint8List>('synthesize', {
            'text': text,
            'language': 'en',
          })
          .timeout(const Duration(seconds: 7));
    });
    late final Future<void> tail;
    tail = next.then<void>((_) {}, onError: (Object _) {}).whenComplete(() {
      if (identical(_instantIdle, tail)) {
        _instantIdle = null;
      }
    });
    _instantIdle = tail;
    return next;
  }

  int _epoch = 0;
  Future<Directory>? _scratch;
  Future<void> _discardScratch(Future<Directory> pending) async {
    try {
      final dir = await pending;
      for (final wait in [100, 500, 2000]) {
        await Future<void>.delayed(Duration(milliseconds: wait));
        try {
          await dir.delete(recursive: true);
          return;
        } on FileSystemException {
          continue;
        }
      }
    } catch (_) {}
  }

  void close() {
    _epoch++;
    _generator.close();
    final scratch = _scratch;
    _scratch = null;
    if (scratch != null) {
      unawaited(_discardScratch(scratch));
    }
  }

  Future<Directory> folder() async => _ephemeral
      ? (_scratch ??= Directory.systemTemp.createTemp('lifeos-voice-'))
      : directory == null
      ? voiceFolder('$owner/$app')
      : Directory('${directory!.path}/$owner/$app').create(recursive: true);

  // The native Windows writer can reject a path over MAX_PATH even when
  // the final clip fits. Keep staging names shorter than the cache hash
  // and in the same private folder so publishing remains an atomic rename.
  static File stagingFile(Directory folder) =>
      File('${folder.path}/${requestKey()}.part');

  String clipKey(String source, String text, Json options) => voiceHash(
    jsonEncode([
      archiveScope ?? owner,
      'speech-en-260',
      app,
      source,
      voice,
      narrationMode(options).name,
      voice == heart || voice == george ? options['pack'] : null,
      pronounceForMember(text, options, owner),
    ]),
  );

  Future<String> audioFile(
    String text,
    bool background, {
    required String source,
    bool retryShared = true,
  }) async {
    final epoch = _epoch;
    final speaker = voice;
    final options = await voicePreferences();
    bool alive() =>
        valid() &&
        api.token.isNotEmpty &&
        hasAccess &&
        owner == voiceUser(api) &&
        epoch == _epoch &&
        speaker == voice;
    void check() {
      if (!alive()) {
        throw const _NarrationEnded();
      }
    }

    check();
    final key = clipKey(source, text, options);
    final job = (
      api,
      '$owner/$revision/${_ephemeral ? identityHashCode(this) : directory?.path}/$key',
    );
    // Returning the removed Future from whenComplete would make this Future
    // wait on itself, including on a cache hit or a failed render.
    final shared = _renders.containsKey(job);
    final sharedWarmUp = shared && _backgroundJobs.contains(job);
    if (!shared && background) {
      _backgroundJobs.add(job);
    }
    final render = _renders.putIfAbsent(
      job,
      () =>
          _render(
            key,
            pronounceForMember(text, options, owner),
            background,
            source,
            speaker,
            options,
            check,
          ).whenComplete(() {
            _renders.remove(job);
            _backgroundJobs.remove(job);
          }),
    );
    final pending = shared && retryShared
        ? render.catchError((Object e) {
            check();
            if (e is _NarrationEnded ||
                (sharedWarmUp &&
                    !background &&
                    e is ApiFailure &&
                    e.code == 0)) {
              return audioFile(
                text,
                background,
                source: source,
                retryShared: false,
              );
            }
            throw e;
          })
        : render;
    // A cold neural voice can take several seconds. Racing it against system
    // speech changes the voice mid-reading and duplicates synthesis work.
    // The generator itself bounds initialization and rendering time.
    final watch = Stopwatch()..start();
    final path = await pending;
    check();
    if (!background && watch.elapsedMilliseconds > 350) {
      api.observe(
        'listen',
        'request',
        watch.elapsedMilliseconds,
        outcome: watch.elapsedMilliseconds > 2000 ? 'slow' : 'ok',
      );
    }
    return path;
  }

  Future<String> _render(
    String key,
    String text,
    bool background,
    String item,
    String v,
    Json options,
    void Function() check,
  ) async {
    final dir = await folder();
    final path = '${dir.path}/$key';
    Future<void> validate() async {
      final prefs = await voicePreferences();
      check();
      if (narrationMode(prefs) != narrationMode(options)) {
        throw const ApiFailure(
          'Narration settings changed. Press play to retry.',
          403,
        );
      }
    }

    await validate();
    final deviceOnly = privateVoice || !allowsServerVoice(options);
    final local = privateVoice || allowsDeviceVoice(options);
    final model = !local || v == instant
        ? null
        : await deviceVoice(
            (directory ?? await voiceRoot()).path,
            v,
            options['pack'],
          );
    final neuralSuffix = model == null ? '.wav' : '.${model.pack}.wav';
    if (deviceOnly && v != instant && (model == null || model.voice != v)) {
      throw const ApiFailure(
        'Install the selected voice in Settings → Narration, or choose an installed voice and retry.',
      );
    }
    // Keep each model's audio separate. A fallback generated before a pack
    // download must never take precedence over the newly installed voice.
    final compatibleSuffixes = <String>[
      if (local && v != instant) neuralSuffix,
      if (local && v == instant) '.instant.wav',
      if (!deviceOnly && model == null && v != instant) '.mp3',
    ];
    for (final suffix in compatibleSuffixes) {
      final cached = File('$path$suffix');
      if (await cached.exists() && await cached.length() > 64) {
        await cached.setLastModified(DateTime.now());
        return cached.path;
      }
    }
    Future<String> publish(File tmp, String suffix) async {
      try {
        await validate();
        if (await tmp.length() <= 64) {
          throw const FormatException('Empty voice clip');
        }
        final f = await tmp.rename('$path$suffix');
        if (!_ephemeral) {
          scheduleTrim(dir, f.path);
        }
        return f.path;
      } finally {
        if (await tmp.exists()) {
          await tmp.delete();
        }
      }
    }

    if (!_ephemeral && item.isNotEmpty) {
      final saved = await NarrationArchive(this, item).read(key);
      if (saved != null && compatibleSuffixes.contains(saved.suffix)) {
        check();
        final tmp = await stagingFile(dir).writeAsBytes(saved.bytes);
        return await publish(tmp, saved.suffix);
      }
    }
    if (local && background && !active() && _Narration.current != null) {
      // A different reader is playing. Do not send background work to the
      // server just because the device is busy with another passage.
      throw const ApiFailure('Playback is active. Retry when it finishes.');
    }
    if (model != null) {
      final temp = stagingFile(dir);
      try {
        await validate();
        final renderer = directory == null && model.pack == piper
            ? sharedPiper
            : _generator;
        final ok = await renderer.render(
          model.pack,
          model.voice,
          text,
          temp.path,
        );
        if (ok) {
          return await publish(temp, neuralSuffix);
        }
      } on ApiFailure {
        rethrow;
      } catch (_) {
        // Try the system's installed English voice before any network work.
      } finally {
        if (await temp.exists()) {
          await temp.delete();
        }
      }
      if (deviceOnly) {
        throw const ApiFailure(
          'The installed voice could not read this passage. Retry or repair the voice in Settings → Narration.',
        );
      }
    }
    if (local && (v == instant || !deviceOnly)) {
      await validate();
      final existing = File('$path.instant.wav');
      if (await existing.exists() && await existing.length() > 64) {
        return existing.path;
      }
      try {
        final bytes = await synthesize(text, validate);
        if (bytes != null && bytes.length > 64) {
          final tmp = await stagingFile(dir).writeAsBytes(bytes);
          return await publish(tmp, '.instant.wav');
        }
      } on ApiFailure {
        rethrow;
      } catch (_) {
        // Offline speech can be unavailable on a fresh Windows/Android install.
      }
    }
    if (!deviceOnly && v != instant) {
      final cached = File('$path.mp3');
      if (await cached.exists() && await cached.length() > 64) {
        await validate();
        return cached.path;
      }
      try {
        final deadline = Stopwatch()..start();
        // The worker returns pending after up to 17 s for Natural voices,
        // with a bounded 35 s cold render. Allow the client to poll the job.
        final limit = Duration(
          seconds: local
              ? 4
              : v == balanced
              ? 20
              : 45,
        );
        for (var attempt = 0; attempt < 5; attempt++) {
          await validate();
          final remaining = limit - deadline.elapsed;
          if (remaining <= Duration.zero) {
            break;
          }
          final response = await api
              .post('v1/listen', {
                'app': app,
                'source': item,
                'text': text,
                'voice': v,
                'background': background,
              })
              .timeout(remaining);
          check();
          if (response['pending'] == true) {
            if (background && response['busy'] == true) {
              break;
            }
            await Future<void>.delayed(
              Duration(milliseconds: attempt < 2 ? 300 : 700),
            );
            continue;
          }
          final audio = response['audio'];
          if (audio is! String || audio.length > 3 << 20) {
            throw const FormatException('Missing audio');
          }
          final bytes = base64Decode(audio);
          if (bytes.length < 65 || bytes.length > 2 << 20) {
            throw const FormatException('Broken audio');
          }
          final tmp = await stagingFile(dir).writeAsBytes(bytes);
          return await publish(tmp, '.mp3');
        }
      } on ApiFailure catch (e) {
        if (!local || [401, 403, 404, 423].contains(e.code)) {
          rethrow;
        }
      } on TimeoutException {
        // The server can finish caching this clip for the next read.
      } on SocketException {
        // Offline voice is allowed in Automatic mode only.
      } on FormatException {
        // Do not cache an invalid server response.
      }
    }
    if (!local) {
      throw const ApiFailure(
        'Cloud voice took too long. Retry or choose Balanced.',
      );
    }
    if (model != null) {
      throw ApiFailure(
        '${packLabel(model.pack)} could not read this passage. Try another voice in Settings → Narration.',
      );
    }
    throw ApiFailure(
      deviceOnly ? missingLocalVoice : 'No recording available. Connect or install a voice pack under Settings → Storage & offline.',
    );
  }

  DateTime? _lastTrim;
  void scheduleTrim(Directory folder, String keep) {
    final now = DateTime.now();
    if (_lastTrim != null &&
        now.difference(_lastTrim!) < const Duration(seconds: 30)) {
      return;
    }
    _lastTrim = now;
    unawaited(trim(folder, keep));
  }

  Future<void> trim(Directory folder, String keep) async {
    try {
      final items = <File, FileStat>{};
      var total = 0;
      await for (final f in folder.parent.list(recursive: true)) {
        if (f is! File ||
            !(f.path.endsWith('.wav') || f.path.endsWith('.mp3'))) {
          continue;
        }
        final stat = await f.stat();
        total += stat.size;
        items[f] = stat;
      }
      final sorted = items.keys.toList()
        ..sort((a, b) => items[a]!.modified.compareTo(items[b]!.modified));
      for (final f in sorted) {
        if (total <= budget * 1000000) {
          break;
        }
        if (f.path == keep) {
          continue;
        }
        await f.delete();
        total -= items[f]!.size;
      }
    } catch (_) {}
  }
}

class Listen extends StatefulWidget {
  const Listen({
    super.key,
    required this.api,
    required this.app,
    required this.title,
    required this.text,
    this.source = '',
    this.language = '',
    this.lessonKey = '',
    this.monthFirst = false,
    this.chapters,
    this.page = 0,
    this.position = 0,
    this.onPosition,
    this.onBookmark,
    this.cover,
    this.compact = false,
    this.prepare = false,
    this.previews,
    this.restricted = false,
    this.start = false,
    this.preview = false,
    this.courseText,
    this.member,
  });
  final LedgerApi api;
  final String app, title, text, source, language;
  final String lessonKey;
  final bool monthFirst;
  final String? member;
  final List<({String title, String text})>? chapters;
  final Iterable<String> Function()? courseText;
  final int page;
  final double position;
  final void Function(int, double)? onPosition;
  final VoidCallback? onBookmark;
  final Widget? cover;
  final List<({String source, String text})>? previews;
  final bool compact, prepare, restricted, start, preview;
  @override
  State<Listen> createState() => _ListenState();
}

class _ListenState extends State<Listen> {
  // The screen owns speculative work only. Playback belongs to the login,
  // so a lazy list may discard and recreate this control at any time.
  _Narration? warmup;
  Timer? preparation;

  @override
  void initState() {
    super.initState();
    _Narration.changes.addListener(reportPosition);
    configure();
  }

  (int, int)? lastPosition;
  void reportPosition() {
    if (!mounted || widget.onPosition == null || widget.chapters == null) {
      return;
    }
    final story = active;
    if (story == null) {
      lastPosition = null;
      return;
    }
    if (story.busy || story.parts.isEmpty || story.message.isNotEmpty) {
      return;
    }
    final at = (story.chapter, story.part);
    if (lastPosition == at) {
      return;
    }
    lastPosition = at;
    widget.onPosition!(story.chapter, story.part / story.parts.length);
  }

  void configure() {
    if (widget.app == 'home' && !widget.preview) {
      unawaited(autoInstallVoice().catchError((_) {}));
    }
    if (!widget.preview && !widget.restricted) {
      unawaited(primePiper());
    }
    if (widget.start) {
      final source = widget;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && source == widget && active == null) {
          open();
        }
      });
    }
    if ((widget.prepare || widget.app == 'home') &&
        !widget.restricted &&
        !widget.preview) {
      preparation = Timer(
        widget.app == 'home'
            ? Duration.zero
            : const Duration(milliseconds: 750),
        () {
          if (!mounted ||
              !TickerMode.valuesOf(context).enabled ||
              _Narration.current != null) {
            return;
          }
          warmup = _Narration(widget);
          unawaited(warmup!.warm());
        },
      );
    }
  }

  _Narration? get active {
    final current = _Narration.current;
    return current != null && current.matches(widget) && current.ready
        ? current
        : null;
  }

  void detach() {
    preparation?.cancel();
    warmup?.stop();
    warmup = null;
  }

  @override
  void didUpdateWidget(Listen old) {
    super.didUpdateWidget(old);
    if (old.api != widget.api ||
        old.app != widget.app ||
        old.source != widget.source ||
        old.text != widget.text ||
        old.page != widget.page ||
        old.member != widget.member ||
        old.restricted != widget.restricted) {
      if ((old.preview || old.app == 'diary' || _privateVoice(old.app)) &&
          _Narration.current?.matches(old) == true) {
        _Narration.current?.stop();
      }
      detach();
      configure();
    }
  }

  @override
  void dispose() {
    _Narration.changes.removeListener(reportPosition);
    if (widget.preview || widget.app == 'diary' || _privateVoice(widget.app)) {
      active?.stop();
    }
    detach();
    super.dispose();
  }

  void open() {
    if (!mounted || widget.api.token.isEmpty) {
      return;
    }
    if (widget.app == 'diary') DiaryPlayback.stopAll();
    final playing = active;
    if (playing != null) {
      playing.toggle();
      return;
    }
    preparation?.cancel();
    final story = warmup?.valid == true ? warmup! : _Narration(widget);
    warmup = null;
    unawaited(story.begin());
  }

  void saveAudio(_Narration story) {
    if (!mounted || active != story || !story.canSave) {
      return;
    }
    final target = widget;
    showDialog<void>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Offline narration'),
        content: SizedBox(
          width: 390,
          child: SingleChildScrollView(
            child: _SaveNarration(
              key: ValueKey((
                story.owner,
                target.app,
                target.member,
                target.source,
                story.voice,
              )),
              member: target.member,
              monthFirst: target.monthFirst,
              api: target.api,
              app: target.app,
              source: target.source,
              voice: story.voice,
              valid: () =>
                  mounted &&
                  story.matches(widget) &&
                  story.valid &&
                  !widget.restricted,
              content:
                  target.courseText ??
                  () => story.chapters.map((chapter) => chapter.text),
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('Close'),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ValueListenableBuilder(
    valueListenable: _Narration.changes,
    builder: (context, _, _) => controls(context),
  );

  Widget controls(BuildContext context) {
    if (widget.previews != null) {
      return const SizedBox.shrink();
    }
    final story = active;
    if (story == null) {
      if (widget.compact) {
        return IconButton(
          tooltip: 'Listen',
          onPressed: open,
          icon: const Icon(Icons.headphones_rounded),
        );
      }
      return TextButton.icon(
        onPressed: open,
        icon: const Icon(Icons.headphones_rounded),
        label: Text(widget.preview ? 'Preview voice' : 'Listen'),
      );
    }

    final playing = story.playing;
    final busy = story.busy,
        message = story.message,
        speed = story.speed,
        status = story.status,
        voice = story.voice,
        prefs = story.prefs;
    final action = busy
        ? 'Preparing narration'
        : message.isNotEmpty
        ? 'Retry narration'
        : playing
        ? 'Pause'
        : 'Resume';
    final color = Theme.of(context).colorScheme;
    final controls = Material(
      color: color.primary.withValues(alpha: .10),
      borderRadius: BorderRadius.circular(24),
      child: IconButtonTheme(
        data: const IconButtonThemeData(
          style: ButtonStyle(
            minimumSize: WidgetStatePropertyAll(Size(40, 40)),
            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            padding: WidgetStatePropertyAll(EdgeInsets.all(7)),
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            IconButton(
              tooltip: action,
              onPressed: busy ? null : story.toggle,
              icon: busy
                  ? const SizedBox.square(
                      dimension: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : Icon(
                      message.isNotEmpty
                          ? Icons.refresh_rounded
                          : playing
                          ? Icons.pause_rounded
                          : Icons.play_arrow_rounded,
                    ),
            ),
            PopupMenuButton<String>(
              tooltip: 'Voice · ${status.isEmpty ? "Choose voice" : status}',
              icon: const Icon(Icons.record_voice_over_outlined, size: 20),
              initialValue: voice,
              onSelected: (next) => next == 'offline'
                  ? saveAudio(story)
                  : story.changeVoice(next),
              itemBuilder: (_) => [
                for (final item in voiceChoices(prefs))
                  CheckedPopupMenuItem(
                    value: item.value,
                    checked: item.value == voice,
                    child: item.child,
                  ),
                if (story.canSave) ...[
                  const PopupMenuDivider(),
                  const PopupMenuItem(
                    value: 'offline',
                    child: Text('Offline narration'),
                  ),
                ],
              ],
            ),
            PopupMenuButton<double>(
              tooltip: 'Speed',
              initialValue: speed,
              onSelected: (v) {
                if (!story.ready) {
                  return;
                }
                story.speed = v;
                unawaited(story.player?.setSpeed(v));
                unawaited(saveVoicePreferences({'speed': v}));
                story.draw();
              },
              itemBuilder: (_) => [
                for (final v in [.75, 1.0, 1.25, 1.5, 1.75, 2.0])
                  CheckedPopupMenuItem(
                    value: v,
                    checked: v == speed,
                    child: Text('$v×'),
                  ),
              ],
              child: SizedBox(
                height: 40,
                width: 48,
                child: Center(
                  child: Text(
                    '${speed == 1 ? "1" : speed}×',
                    style: Theme.of(context).textTheme.labelMedium,
                  ),
                ),
              ),
            ),
            IconButton(
              tooltip: 'Stop narration',
              onPressed: story.stop,
              icon: const Icon(Icons.stop_rounded),
            ),
          ],
        ),
      ),
    );
    if (message.isEmpty) {
      return Align(
        widthFactor: 1,
        heightFactor: 1,
        alignment: Alignment.centerLeft,
        child: controls,
      );
    }
    if (widget.compact) {
      return Tooltip(message: message, child: controls);
    }
    return Wrap(
      spacing: 12,
      runSpacing: 6,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        controls,
        Text(message, style: TextStyle(color: color.error)),
      ],
    );
  }
}

@visibleForTesting
AudioPlayer Function()? narrationPlayerFactory;
@visibleForTesting
Future<String> Function(String text)? narrationClipLoader;

class _Narration {
  // Snapshot the content without retaining a screen's context, callbacks,
  // course tree or cover after it goes away.
  _Narration(Listen source)
    : widget = Listen(
        api: source.api,
        app: source.app,
        title: source.title,
        text: source.text,
        member: source.member,
        source: source.source,
        language: source.language,
        lessonKey: source.lessonKey,
        monthFirst: source.monthFirst,
        page: source.page,
        position: source.position,
        chapters: source.chapters,
        restricted: source.restricted,
        preview: source.preview,
        previews: source.previews,
      ),
      owner = voiceUser(source.api),
      session = source.api.token,
      revision = source.api.sessionRevision,
      chapter = source.page;
  final Listen widget;
  static _Narration? current;
  static final changes = ValueNotifier<int>(0);
  bool matches(Listen other) =>
      widget.api == other.api &&
      widget.app == other.app &&
      widget.source == other.source &&
      widget.lessonKey == other.lessonKey &&
      widget.member == other.member &&
      widget.restricted == other.restricted &&
      widget.preview == other.preview &&
      widget.title == other.title &&
      (widget.app == 'home' || widget.text == other.text);

  final String owner, session;
  final int revision;
  bool paused = false;
  bool get playing =>
      !paused && message.isEmpty && (busy || player?.playing == true);

  NarrationClips? _clips;
  AudioPlayer? player;
  StreamSubscription<PlayerState>? states;
  StreamSubscription<int?>? queuedIndex;
  bool queueActive = false, queueAgain = false;
  int queueStart = 0;
  void fillQueue(AudioPlayer a, int stamp) {
    if (queueActive) {
      queueAgain = true;
      return;
    }
    queueActive = true;
    unawaited(
      _fillQueue(a, stamp).whenComplete(() {
        queueActive = false;
        if (queueAgain && ready && player == a && !busy && !paused) {
          queueAgain = false;
          fillQueue(a, generation);
        }
      }),
    );
  }

  double _renderSeconds = 0, _variation = 0;
  Future<void> _fillQueue(AudioPlayer a, int stamp) async {
    bool current() =>
        ready && player == a && stamp == generation && !busy && !paused;
    try {
      if (!current() ||
          prefs['saver'] == true ||
          await lowPower() ||
          !current()) {
        return;
      }
      // Keep references only for a short window. Large chapters restart
      // from their current passage when a complete window has drained.
      while (current() && a.sequence.isNotEmpty && a.sequence.length < 32) {
        final length = a.sequence.length;
        final next = queueStart + length;
        if (next >= parts.length || next <= part) {
          return;
        }
        final runway =
            parts
                .getRange(part + 1, next)
                .fold<int>(
                  0,
                  (total, line) => total + line.split(RegExp(r'\s+')).length,
                ) /
            (2.65 * speed);
        final target =
            (prepared.contains('Cloud') ? 16 : 9) +
            2 * _renderSeconds +
            3 * _variation;
        if (runway >= target.clamp(9, 40) ||
            next - part > (target > 23 ? 8 : 6)) {
          return;
        }
        final render = Stopwatch()..start();
        final path = await audioFile(parts[next], true);
        final seconds = render.elapsedMilliseconds / 1000;
        _variation = _variation * .7 + .3 * (seconds - _renderSeconds).abs();
        _renderSeconds = _renderSeconds * .6 + seconds * .4;
        if (!current() ||
            a.sequence.length != length ||
            a.processingState == ProcessingState.completed) {
          return;
        }
        await a
            .addAudioSource(AudioSource.file(path, tag: (stamp, next)))
            .timeout(const Duration(seconds: 4));
        if (!current() || a.sequence.length <= length) {
          return;
        }
        _buffered = math.max(0, queueStart + a.sequence.length - 1 - part);
        draw();
      }
    } catch (_) {
      /* A failed prefetch is retried interactively at the boundary. */
    }
  }

  void queuedPassage(AudioPlayer a, int stamp, int? index) {
    if (!ready ||
        stamp != generation ||
        busy ||
        player != a ||
        index == null ||
        index < 1 ||
        index >= a.sequence.length) {
      return;
    }
    final next = queueStart + index;
    if (a.sequence[index].tag != (stamp, next) ||
        next >= parts.length ||
        next <= part) {
      return;
    }
    part = next;
    _buffered = math.max(0, a.sequence.length - index - 1);
    if (syncPosition) {
      unawaited(cursor(part));
    }
    draw();
    fillQueue(a, stamp);
  }

  bool busy = false, closed = false;
  String voice = balanced, message = '', prepared = '';
  double speed = 1;
  int part = 0, generation = 0;
  Json prefs = {};
  int chapter;
  List<String> parts = [];
  List<({String title, String text})> get chapters =>
      widget.chapters ?? [(title: widget.title, text: widget.text)];
  LedgerApi get api => widget.api;
  String checkpointScope(String revision) => widget.lessonKey.isEmpty
      ? revision
      : voiceHash('lesson-v2/${widget.lessonKey}');
  String get id => voiceHash(
    [widget.app, widget.source, checkpointScope(fingerprint)].join('/'),
  );
  String fingerprint = '';

  bool get syncPosition => widget.source.isNotEmpty && widget.app == 'learning';
  String get cursorOwner =>
      widget.restricted || widget.member?.isNotEmpty != true
      ? owner
      : voiceHash(jsonEncode([api.origin, widget.member, widget.app]));
  int _cursorRequest = 0;
  int _resumeMs = 0;
  Future<int> cursor([int? n, int offset = 0]) async {
    if (!syncPosition || !valid || widget.restricted) {
      return 0;
    }
    final key = 'voice.$cursorOwner.$id', request = ++_cursorRequest;
    final stamp = DateTime.now().millisecondsSinceEpoch;
    final speaker = voice;
    bool current() =>
        (valid ||
            (n != null &&
                session.isNotEmpty &&
                session == api.token &&
                revision == api.sessionRevision &&
                owner == voiceUser(api))) &&
        request == _cursorRequest &&
        key == 'voice.$cursorOwner.$id';
    Json checkpoint = {
      'at': n ?? 0,
      if (n != null && n >= 0 && n < parts.length && fingerprint.length == 64)
        'anchor': fingerprint + voiceHash(parts[n]),
      'offsetMs': offset.clamp(0, 600000),
      'playedAt': stamp,
      'voice': speaker,
      'pending': true,
    };
    int restore() {
      final saved = resumeSpeech(
        parts,
        checkpoint['at'] as int? ?? 0,
        fingerprint,
        checkpoint['anchor'] as String? ?? '',
      );
      final at = saved.at;
      if (n == null &&
          current() &&
          saved.same &&
          checkpoint['voice'] == speaker &&
          at >= 0 &&
          at < parts.length) {
        _resumeMs = (checkpoint['offsetMs'] as int? ?? 0).clamp(0, 600000);
      }
      return at;
    }

    try {
      if (n == null) {
        final legacy = voiceHash(
          [widget.app, widget.source, fingerprint].join('/'),
        );
        final local =
            await LedgerApi.storage.read(key: key) ??
            (widget.lessonKey.isEmpty
                ? null
                : await LedgerApi.storage.read(
                    key: 'voice.$cursorOwner.$legacy',
                  ));
        if (!current()) {
          return 0;
        }
        if (local != null && local.startsWith('{')) {
          checkpoint = jsonDecode(local) as Json;
        } else {
          checkpoint = {
            'at': int.tryParse(local?.replaceFirst('!', '') ?? '') ?? 0,
            'pending': local?.startsWith('!') == true,
            'playedAt': 0,
          };
        }
      } else {
        await LedgerApi.storage.write(key: key, value: jsonEncode(checkpoint));
      }
      if (!current() ||
          !allowsServerVoice(await voicePreferences()) ||
          !current()) {
        return restore();
      }
      final pending = checkpoint['pending'] == true;
      Future<Json> sendPosition(bool write) async => await api
          .post('v1/listen-position', {
            'app': widget.app,
            'source': widget.source,
            'content': checkpointScope(fingerprint),
            if (write)
              for (final field in [
                'at',
                'voice',
                'offsetMs',
                'playedAt',
                'anchor',
              ])
                if (checkpoint[field] != null) field: checkpoint[field],
          })
          .timeout(Duration(milliseconds: n == null ? 600 : 3000));
      // Reconcile offline progress against the server before replacing a
      // later checkpoint from another device.
      if (n == null) {
        final remote = await sendPosition(false);
        if (!current()) {
          return 0;
        }
        if ((remote['playedAt'] ?? 0) > (checkpoint['playedAt'] ?? 0) ||
            (!pending &&
                (checkpoint['playedAt'] ?? 0) == 0 &&
                (remote['at'] ?? 0) > 0)) {
          checkpoint = remote;
        }
      }
      if (checkpoint['pending'] == true && current()) {
        checkpoint = await sendPosition(true);
      }
      if (current()) {
        await LedgerApi.storage.write(key: key, value: jsonEncode(checkpoint));
      }
    } catch (_) {
      /* a local pending checkpoint will retry on the next read */
    }
    return restore();
  }

  bool get valid =>
      !closed &&
      session.isNotEmpty &&
      session == api.token &&
      revision == api.sessionRevision &&
      owner == voiceUser(api);
  bool get ready => valid && current == this;
  String get status => message.isNotEmpty
      ? message
      : busy
      ? 'Preparing passage ${part + 1} of ${parts.length}'
      : _buffered > 0
      ? '$prepared · $_buffered ahead'
      : prepared;

  void draw() {
    if (!ready) {
      return;
    }
    final a = player;
    if (a != null) {
      updateStoryAudio(a, loading: busy && !paused);
    }
    api.audioStrip.value = (
      title: message.isNotEmpty
          ? message
          : widget.restricted
          ? 'Private reading'
          : widget.title,
      playing: playing,
      preview: null,
      toggle: toggle,
      close: stop,
    );
    changes.value++;
  }

  void stop() {
    if (closed) {
      return;
    }
    closed = true;
    _releaseIdle?.cancel();
    generation++;
    final old = player;
    states?.cancel();
    states = null;
    queuedIndex?.cancel();
    queuedIndex = null;
    if (current == this) {
      current = null;

      api.narrationApp = null;
      api.narrationMayContinue = false;
      final oldStrip = api.audioStrip.value;
      void clear() {
        if (identical(api.audioStrip.value, oldStrip)) {
          api.audioStrip.value = null;
        }
        changes.value++;
      }

      if (SchedulerBinding.instance.schedulerPhase ==
          SchedulerPhase.persistentCallbacks) {
        scheduleMicrotask(clear);
      } else {
        clear();
      }
    }
    player = null;
    busy = false;
    if (old != null) {
      updateStoryAudio(old, finished: true);
      unawaited(old.dispose());
    }
    _clips?.close();
    _clips = null;
    message = '';
    prepared = '';
  }

  Future<void> loadPrefs() async {
    prefs = await voicePreferences();
    voice = chosenVoice(prefs);
    speed = (prefs['speed'] as num?)?.toDouble() ?? 1;
  }

  Timer? _releaseIdle;
  int _buffered = 0;
  Future<void> warm() async {
    final stamp = generation;
    bool idle() => valid && current == null && generation == stamp;
    try {
      if (!idle()) {
        return;
      }
      final options = await voicePreferences();
      if (!idle() || options['saver'] == true || options['prep'] == 'off') {
        return;
      }
      if (chosenVoice(options) == instant) {
        return;
      }
      if (narrationMode(options) == NarrationMode.device) {
        if (await lowPower()) {
          return;
        }
      } else if (!await prepareReading(0)) {
        return;
      }
      if (!idle()) {
        return;
      }
      final lang = widget.language.toLowerCase();
      if (lang.isNotEmpty && lang != 'unknown' && !lang.startsWith('en')) {
        return;
      }
      if (widget.previews case final previews?) {
        await loadPrefs();
        for (final item in previews) {
          if (!idle()) {
            return;
          }
          final first = spokenPassages(
            item.text,
            monthFirst: widget.monthFirst,
          ).firstOrNull;
          if (first != null && RegExp('[A-Za-z]').hasMatch(first)) {
            await audioFile(first, true, source: item.source);
          }
        }
        return;
      }
      final section = widget.page.clamp(0, chapters.length - 1);
      final sample = spokenPassages(
        chapters[section].text,
        monthFirst: widget.monthFirst,
      );
      if (sample.isEmpty) {
        return;
      }
      var index = widget.chapters == null
          ? 0
          : (widget.position * sample.length).round();
      if (syncPosition && widget.chapters == null) {
        final hash = voiceHash(sample.join(' '));
        final key = voiceHash(
          [widget.app, widget.source, checkpointScope(hash)].join('/'),
        );
        final saved = await LedgerApi.storage.read(
          key: 'voice.$cursorOwner.$key',
        );
        index = saved != null && saved.startsWith('{')
            ? (jsonDecode(saved)['at'] as int? ?? 0)
            : int.tryParse(saved?.replaceFirst('!', '') ?? '') ?? 0;
      }
      if (!idle()) {
        return;
      }
      await loadPrefs();
      if (!idle()) {
        return;
      }
      for (final line
          in sample
              .skip(index.clamp(0, sample.length - 1))
              .take(widget.app == 'home' ? sample.length : 3)) {
        if (!idle() || !RegExp('[A-Za-z]').hasMatch(line)) {
          return;
        }
        await audioFile(line, true);
      }
    } catch (_) {
      // Playback retries foreground failures with an actionable message.
    } finally {
      if (idle()) {
        _releaseIdle = Timer(const Duration(seconds: 45), () {
          if (!ready) {
            _clips?.close();
          }
        });
      }
    }
  }

  Future<String> audioFile(String text, bool background, {String? source}) {
    if (narrationClipLoader case final loader?) {
      return loader(text);
    }
    final cache = _clips ??= NarrationClips(
      api,
      widget.app,
      () => valid,
      () => ready,
      member: widget.restricted ? null : widget.member,
      continueAcrossScreens: !widget.restricted && !widget.preview,
    );
    cache.voice = voice;
    cache.budget = (prefs['budget'] as num?)?.toInt() ?? 128;
    return cache.audioFile(text, background, source: source ?? widget.source);
  }

  void selectChapter(int i) {
    chapter = i;
    part = 0;
    parts = spokenPassages(
      chapters[chapter].text,
      monthFirst: widget.monthFirst,
    );
  }

  Future<void> begin() async {
    if (!valid) {
      return;
    }
    if (current != this) {
      current?.stop();
    }
    current = this;
    api.narrationApp = widget.app;
    api.narrationMayContinue = !widget.restricted && !widget.preview;
    if (windowsClient && api.musicStrip.value?.playing == true) {
      api.musicStrip.value?.toggle();
    }
    paused = false;
    message = '';
    _releaseIdle?.cancel();
    final turn = ++generation;
    busy = true;
    draw();
    try {
      final a = player =
          narrationPlayerFactory?.call() ??
          AudioPlayer(
            handleAudioSessionActivation: !windowsClient,
            handleInterruptions: !windowsClient,
          );
      await claimStoryAudio(
        a,
        valid: () => ready && turn == generation && player == a,
        pause: pause,
        resume: resume,
        stop: stop,
      ).timeout(const Duration(seconds: 4));
      if (!ready || turn != generation) {
        return;
      }
      states = a.playerStateStream.listen((state) {
        if (!ready || player != a) {
          return;
        }
        if (!busy &&
            !paused &&
            state.processingState == ProcessingState.completed &&
            a.processingState == ProcessingState.completed) {
          advance();
        } else {
          draw();
        }
      });
      await loadPrefs();
      if (!ready || turn != generation) {
        return;
      }
      if (!widget.preview &&
          !_privateVoice(widget.app) &&
          voice == balanced &&
          allowsDeviceVoice(prefs)) {
        unawaited(autoInstallVoice().catchError((_) {}));
        unawaited(primePiper());
      }
      selectChapter(widget.page.clamp(0, chapters.length - 1));
      if (widget.chapters != null) {
        part = math.max(
          0,
          math.min(parts.length - 1, (widget.position * parts.length).round()),
        );
      } else if (syncPosition) {
        fingerprint = voiceHash(parts.join(' '));
        final n = await cursor();
        if (n >= 0 && n < parts.length) {
          part = n;
        }
      }
      if (!ready || turn != generation) {
        return;
      }
      await play();
    } catch (_) {
      if (ready && turn == generation) {
        states?.cancel();
        states = null;
        final old = player;
        player = null;
        if (old != null) {
          updateStoryAudio(old, finished: true);
          unawaited(old.dispose());
        }
        busy = false;
        message = 'Could not open the audio player. Tap play to retry.';
        draw();
      }
    }
  }

  Future<void> play() async {
    final a = player;
    if (!ready || a == null) {
      return;
    }
    final timing = Stopwatch()..start();
    final stamp = ++generation;
    busy = true;
    queuedIndex?.cancel();
    queuedIndex = null;
    queueAgain = false;
    _buffered = 0;
    message = '';
    prepared = '';
    draw();
    try {
      await a.pause().timeout(const Duration(seconds: 3));
      if (!ready || stamp != generation) {
        return;
      }
      while (parts.isEmpty && chapter + 1 < chapters.length) {
        selectChapter(chapter + 1);
      }
      if (parts.isEmpty) {
        throw const ApiFailure('There is no readable text in this section.');
      }
      final text = parts[part];
      if (widget.language.isNotEmpty &&
              !widget.language.toLowerCase().startsWith('en') &&
              widget.language != 'unknown' ||
          !RegExp('[A-Za-z]').hasMatch(text)) {
        throw const ApiFailure('Narration is available for English text only.');
      }
      var path = await audioFile(text, false);
      if (!ready || stamp != generation) {
        return;
      }
      try {
        await a.setFilePath(path).timeout(const Duration(seconds: 6));
      } on PlayerException {
        // Rebuild only the materialized clip. Leave the offline archive and
        // the member's installed model untouched.
        if (!ready || stamp != generation || narrationClipLoader != null) {
          rethrow;
        }
        final f = File(path);
        if (!RegExp(r'^[a-f0-9]{64}(?:\.[a-zA-Z]+)?\.(?:mp3|wav)$')
            .hasMatch(f.uri.pathSegments.last)) {
          rethrow;
        }
        if (await f.exists()) {
          await f.delete();
        }
        if (!ready || stamp != generation) {
          return;
        }
        path = await audioFile(text, false);
        if (!ready || stamp != generation) {
          return;
        }
        await a.setFilePath(path).timeout(const Duration(seconds: 6));
      }
      if (!ready || stamp != generation) {
        return;
      }
      final seekMs = _resumeMs;
      _resumeMs = 0;
      if (seekMs > 350 && seekMs < (a.duration?.inMilliseconds ?? 0) - 150) {
        await a
            .seek(Duration(milliseconds: seekMs - 350))
            .timeout(const Duration(seconds: 2));
        if (!ready || stamp != generation) {
          return;
        }
      }
      await a.setSpeed(speed).timeout(const Duration(seconds: 3));
      if (!ready || stamp != generation) {
        return;
      }
      busy = false;
      final isPiper =
          path.endsWith('.piper.wav') ||
          (voice == balanced &&
              !path.endsWith('.High.wav') &&
              !path.endsWith('.Standard.wav'));
      prepared = path.endsWith('.instant.wav')
          ? 'Instant · On this device'
          : '${isPiper ? 'Piper' : 'Kokoro'} · ${path.endsWith('.wav') ? 'On this device' : 'Cloud'}';

      if (syncPosition) {
        unawaited(cursor(part, seekMs));
      }
      if (!paused) {
        startClip(a);
      }
      if (!paused) {
        // A progressing player is a startup proxy only. Speaker-level
        // verification remains separate from the control path.
        final engine = path.endsWith('.mp3')
            ? 'cloud'
            : path.endsWith('.instant.wav')
            ? 'instant'
            : isPiper
            ? 'piper'
            : 'kokoro';
        unawaited(
          a.positionStream
              .firstWhere((position) => position.inMilliseconds > seekMs)
              .timeout(const Duration(seconds: 6))
              .then<void>(
                (_) {
                  if (ready && !paused && stamp == generation) {
                    api.observe('listen', engine, timing.elapsedMilliseconds);
                  }
                },
                onError: (Object _) {
                  if (ready && !paused && stamp == generation) {
                    api.observe(
                      'listen',
                      engine,
                      timing.elapsedMilliseconds,
                      outcome: 'failed',
                    );
                  }
                },
              ),
        );
      }
      draw();
      if (narrationPlayerFactory == null &&
          !widget.preview &&
          part + 1 < parts.length &&
          a.sequence.length == 1) {
        queueStart = part;
        queuedIndex = a.currentIndexStream.listen(
          (index) => queuedPassage(a, stamp, index),
        );
        fillQueue(a, stamp);
        return;
      }
      if (prefs['saver'] == true ||
          await lowPower() ||
          !ready ||
          stamp != generation) {
        return;
      }
      // Keep a small sequential runway. A seek, voice change, or new session
      // supersedes this loop. Shared in-flight clips are reused on advance.
      final start = part;
      final desiredSeconds = prepared.contains('Cloud') ? 28 : 16;
      double ahead = 0;
      for (final line in upcomingPassages(
        parts,
        start,
        next: chapter + 1 < chapters.length
            ? () => spokenPassages(
                chapters[chapter + 1].text,
                monthFirst: widget.monthFirst,
              )
            : null,
      )) {
        if (!ready || stamp != generation || start != part) {
          return;
        }
        try {
          await audioFile(line, true);
          ahead += line.split(RegExp(r'\s+')).length / (2.65 * speed);
        } catch (_) {
          return;
        }
        if (!ready || stamp != generation || start != part) {
          return;
        }
        _buffered++;
        draw();
        if (ahead >= desiredSeconds) {
          break;
        }
      }
    } catch (e) {
      if (!ready || stamp != generation) {
        return;
      }
      busy = false;
      message = e is ApiFailure
          ? e.reason
          : 'Playback interrupted. Tap play to retry.';
      draw();
    }
  }

  void advance() {
    if (!ready || busy) {
      return;
    }
    if (part + 1 < parts.length) {
      part++;
    } else if (chapter + 1 < chapters.length) {
      selectChapter(chapter + 1);
    } else {
      if (syncPosition) {
        unawaited(cursor(0));
      }
      stop();
      return;
    }
    unawaited(play());
  }

  void startClip(AudioPlayer a) {
    final stamp = generation;
    unawaited(
      a.play().catchError((Object _) {
        if (ready && stamp == generation) {
          message = 'Playback interrupted. Tap play to retry.';
          draw();
        }
      }),
    );
  }

  void pause() {
    if (!ready || paused) {
      return;
    }
    paused = true;
    if (!busy && syncPosition) {
      unawaited(cursor(part, player?.position.inMilliseconds ?? 0));
    }
    unawaited(player?.pause());
    draw();
  }

  void resume() {
    if (!ready) {
      return;
    }
    paused = false;
    final a = player;
    if (!busy) {
      if (a == null) {
        unawaited(begin());
      } else if (message.isNotEmpty) {
        unawaited(play());
      } else if (a.processingState == ProcessingState.completed) {
        advance();
      } else if (!a.playing) {
        startClip(a);
        if (queuedIndex != null) {
          fillQueue(a, generation);
        }
      }
    }
    draw();
  }

  void toggle() => playing ? pause() : resume();

  bool get canSave =>
      !widget.preview &&
      !widget.restricted &&
      valid &&
      widget.source.isNotEmpty &&
      widget.app == 'learning' &&
      (widget.language.isEmpty ||
          widget.language == 'unknown' ||
          widget.language.toLowerCase().startsWith('en'));

  void changeVoice(String next) {
    if (!ready || busy || next == voice) {
      return;
    }
    voice = next;
    _clips?.close();
    unawaited(saveVoicePreferences({'voice': next}));
    if (player != null) {
      unawaited(play());
    }
    draw();
  }
}
