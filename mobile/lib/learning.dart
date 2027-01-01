import 'lesson_tutor.dart';
import 'lesson_paper.dart';
import 'reader_panel.dart';
import 'narration.dart' show Listen;
import 'pane_cards.dart';
import 'native_controls.dart';

import 'dart:async';
import 'dart:convert';
import 'dart:typed_data' show BytesBuilder;
import 'dart:math' as math;

import 'package:crypto/crypto.dart';
import 'package:file_picker/file_picker.dart';

import 'app_material.dart';

import 'package:flutter/services.dart';
import 'package:flutter_math_fork/flutter_math.dart' show Math;
import 'package:pdfrx/pdfrx.dart' as pdf;
import 'package:video_player/video_player.dart';
import 'package:just_audio/just_audio.dart' as ja;

import 'api.dart';
import 'experience_book.dart';
import 'companion_feed.dart';
import 'study_links.dart';
import 'windows_courses.dart';
import 'windows_course_reader.dart';
import 'section_list.dart';
import 'main.dart'
    show
        appDock,
        workspacePage,
        appUpdate,
        appActions,
        actionButton,
        empty,
        reason,
        heading,
        headline,
        muted,
        labelStyle,
        gap,
        section,
        day,
        input,
        pick,
        rows,
        options,
        confirm,
        coral,
        mint,
        lilac,
        amber,
        blue;
import 'music.dart' show privateSheet, appFileParts, documentPage;
import 'private_module.dart';
part 'learn_edit.dart';
part 'learn_media.dart';
part 'learn_offline.dart';
part 'learn_windows.dart';
part 'learn_quiz.dart';
part 'learn_cards.dart';
part 'learn_studio.dart';
part 'academy_tools.dart';
part 'academy_retirement.dart';
part 'academy_session.dart';
part 'academy_evidence.dart';
part 'academy_experiment.dart';
part 'study_plan.dart';
part 'academy_journey.dart';

class LearningScreen extends StatelessWidget {
  const LearningScreen({
    super.key,
    required this.api,
    required this.exit,
    required this.logout,
    required this.clear,
  });
  final LedgerApi api;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  @override
  Widget build(BuildContext context) {
    final background =
        !TickerMode.valuesOf(context).enabled &&
        (api.transfers.recovering.contains('learning') ||
            api.transfers.local.any(
              (t) => t.live && t.app == 'learning' && t.flow == 'download',
            ));
    return PrivateModule(
      api: api,
      backgroundDownload: background,
      name: 'learning',
      title: 'Academy',
      exit: exit,
      logout: logout,
      clear: clear,
      builder: (s) => _Campus(room: s, visible: !background),
    );
  }
}

class _Campus extends StatefulWidget {
  const _Campus({required this.room, required this.visible});
  final bool visible;
  final ModuleSession room;
  @override
  State<_Campus> createState() => _LearningState();
}

String _size(num n) => n < 1048576
    ? '${(n / 1024).ceil()} KB'
    : '${(n / 1048576).toStringAsFixed(1)} MB';
List<String> _strings(dynamic v) => List<String>.from(v ?? []);
Widget _mathText(String v) => Wrap(
  crossAxisAlignment: WrapCrossAlignment.center,
  children: [
    for (final e in v.split(r'$').indexed)
      if (e.$1.isEven)
        SelectableText(e.$2)
      else
        SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: Math.tex(e.$2, onErrorFallback: (_) => Text(e.$2)),
        ),
  ],
);

class _LearningState extends State<_Campus> {
  ModuleSession get room => widget.room;
  bool get active => mounted && room.active;
  List<Json> library = [];
  Json state = {}, meta = {};
  Json get course => state['course'] ?? {};
  Json get progress => state['progress'] ?? {};
  String error = '',
      status = '',
      query = '',
      lesson = '',
      sectionName = 'Lessons';
  String area = 'Courses';
  int page = 1, second = 0, seek = 0, mediaKey = 0;
  bool busy = false;
  Json studySession = {}, studyDrafts = {};
  ExperienceBook? studyBook;
  String studyBranch = 'academy-session', studyHead = '';
  bool sessionReady = false, sessionDirty = false;
  bool guided = false, startListen = false;
  Future<void> sessionWrites = Future.value();
  double wordsPerMinute = 190;
  int paceAt = 0;
  Timer? pulse;
  final offline = <String, Uint8List>{};
  final downloads = <String, Json>{};
  WindowsCourses? pc;
  bool localCourses = false, localReading = false, pinned = false;
  bool checkingCopies = false;
  List<Json> savedCourses = [];
  String savingID = '', pcWarning = '';
  String? pdfSlot;
  int pcRun = 0;
  final pcUpdates = <String>{};
  final pcSync = <String, Future<Json>>{};
  bool savingFiles = false;
  String transfer = '';
  Future<Json> call(String action, [Json? data]) {
    if (localReading && action != 'open' && action != 'catalog') {
      return Future.error(
        const ApiFailure('Reconnect to use this feature.', 0, true),
      );
    }
    return room.call(action, data);
  }

  void draw() {
    if (active) {
      setState(() {});
    }
  }

  Future<void> run(Future<void> Function() task) async {
    if (busy || !active) {
      return;
    }
    busy = true;
    error = '';
    draw();
    try {
      await task();
    } catch (e) {
      error = reason(e);
    } finally {
      status = '';
      busy = false;
      draw();
    }
  }

  VoidCallback? stopNotices;
  @override
  void initState() {
    super.initState();
    unawaited(loadReaderPanes());
    if (room.grant['localIndex'] != null) {
      localCourses = true;
      unawaited(run(load));
      return;
    }
    area = widget.visible ? academyTarget(room.api, 'Overview') : 'Overview';
    unawaited(
      run(load).whenComplete(() {
        if (!active) {
          return;
        }
        stopNotices = room.api.listenNotices('learning', (_) {
          if (!active || !widget.visible) {
            return;
          }
          final due = library
              .where(
                (x) =>
                    x['kind'] == 'course' &&
                    x['data']['reminder'] != null &&
                    x['data']['reminder'] <= room.now,
              )
              .firstOrNull;
          if (due != null) {
            unawaited(run(() => enter(due['id'])));
          } else {
            query = '';
            clearDownloads();
            localReading = false;
            state = {};
            draw();
          }
        });
      }),
    );
  }

  @override
  void didUpdateWidget(_Campus oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.visible == widget.visible) {
      return;
    }
    if (!widget.visible) {
      reading?.cancel();
      unawaited(saveCursor());
      return;
    }
    if (room.expired || room.grant['localIndex'] != null) {
      return;
    }
    if (studySession.isEmpty) {
      unawaited(restoreSession());
    }
    final next = academyTarget(room.api, 'Overview');
    if (next != area) {
      query = '';
      error = '';
      if (state.isNotEmpty) {
        clearDownloads();
      }
      state = {};
      localReading = false;
      area = next;
      nextReminder();
    }
    if (state.isNotEmpty) {
      rememberLesson();
    }
    if (room.api.libraryJump?['app'] == 'learning') {
      unawaited(run(openJump));
    }
  }

  Json? get dueLesson {
    Json? due;
    final now = room.now;
    for (final l in rows(course['lessons'])) {
      final int? at = progress['remind'][l['id']];
      if (at == null ||
          at > now ||
          progress['done'][l['id']] == true ||
          locked(l)) {
        continue;
      }
      if (due == null || at < progress['remind'][due['id']]) {
        due = l;
      }
    }
    return due;
  }

  void nextReminder() {
    pulse?.cancel();
    if (!active) {
      return;
    }
    final now = room.now;
    final times = state.isEmpty
        ? library
              .where((x) => x['kind'] == 'course')
              .map((x) => x['data']['reminder'])
        : (progress['remind'] as Map).values;
    int? next;
    for (final t in times.whereType<int>()) {
      if (t > now && (next == null || t < next)) {
        next = t;
      }
    }
    if (next != null) {
      pulse = Timer(Duration(milliseconds: next - now), () {
        if (!active) {
          return;
        }
        draw();
        nextReminder();
      });
    }
  }

  String displayTime(int time) {
    final date = DateTime.fromMillisecondsSinceEpoch(time);
    final local = MaterialLocalizations.of(context);
    return '${local.formatMediumDate(date)} · ${TimeOfDay.fromDateTime(date).format(context)}';
  }

  @override
  void dispose() {
    pcRun++;
    studyBook?.dispose();
    reading?.cancel();
    stopNotices?.call();
    pulse?.cancel();
    clearDownloads();
    super.dispose();
  }

  Future<void> load() async {
    if (widget.visible && studySession.isEmpty) {
      await restoreSession();
    }
    if (room.grant['localIndex'] != null) {
      await listSaved();
      return;
    }
    final data = <Json>[];
    final seen = <String>{};
    String cursor = '';
    do {
      if (!seen.add(cursor)) {
        throw const ApiFailure('Unable to finish loading courses. Try again.');
      }
      final Json page;
      try {
        page = await call('catalog', {'cursor': cursor});
      } on ApiFailure catch (e) {
        if (!e.network || !active) {
          rethrow;
        }
        await listSaved();
        localCourses = true;
        area = 'Courses';
        return;
      }
      if (!active) {
        return;
      }
      if (cursor.isEmpty) {
        meta = page;
      }
      data.addAll(rows(page['items']));
      cursor = page['next'] ?? '';
    } while (active && cursor != '');
    library = data
      ..sort((a, b) {
        final int? left = a['data']['reminder'], right = b['data']['reminder'];
        final result = (left ?? 0x7fffffffffffffff).compareTo(
          right ?? 0x7fffffffffffffff,
        );
        if (result != 0) {
          return result;
        }
        return (a['data']['title'] ?? '').toString().compareTo(
          (b['data']['title'] ?? '').toString(),
        );
      });
    nextReminder();
    if (widget.visible) {
      await openJump();
    }
    if (active && room.grant['member'] != null) {
      unawaited(updateSaved());
    }
  }

  Future<void> openJump() async {
    final target = room.api.libraryJump;
    if (target?['app'] == 'learning') {
      room.api.libraryJump = null;
      if (library.any(
        (x) => x['kind'] == 'course' && x['id'] == target?['id'],
      )) {
        area = 'Courses';
        await enter(
          target!['id'],
          requested: target['kind'] == 'lesson' ? target['archive'] : null,
          mode: switch (target['kind']) {
            'quiz' => 'Assessment',
            'flashcards' => 'Flashcards',
            _ => null,
          },
          cursor: target['kind'] == 'lesson' ? null : target['archive'],
          paragraph: (target['position'] as num?)?.toInt(),
        );
      }
    }
  }

  Future<void> enter(
    String id, {
    bool keep = false,
    bool useSaved = false,
    String? requested,
    String? cursor,
    int? paragraph,
    String? mode,
  }) async {
    Json? opened;
    if (!useSaved) {
      try {
        opened = await call('open', {'id': id});
      } on ApiFailure catch (e) {
        if (!e.network || !active) {
          rethrow;
        }
        useSaved = true;
      }
    }
    if (!active) {
      return;
    }
    if (useSaved) {
      opened = await (await courseDisk()).saved(id);
      if (opened == null) {
        throw const ApiFailure(
          'This course has not been saved on this device.',
        );
      }
    }
    final fresh = opened!;
    if (!active) {
      return;
    }
    if (state['id'] != id ||
        localReading != useSaved ||
        state['header']?['snapshot'] != fresh['header']?['snapshot']) {
      clearDownloads();
    }
    if (room.grant['member'] != null) {
      try {
        await restoreWindows(fresh, useSaved);
      } catch (e) {
        if (useSaved) {
          rethrow;
        }
        error = reason(e);
      }
    }
    if (!active) {
      return;
    }
    localReading = useSaved;
    pdfSlot = null;
    state = fresh;
    if (cursor != null) {
      state['requestedItem'] = cursor;
    }
    if (requested != null && paragraph != null) {
      state['paragraph'] = paragraph;
    }
    if (fresh['exam'] != null) {
      fresh['exam']['offset'] = fresh['exam']['now'] - room.now;
    }
    query = '';
    final saved = fresh['cursor'];
    final unlocked = rows(course['lessons']).where((x) => !locked(x));
    lesson =
        unlocked
            .where(
              (x) =>
                  x['id'] ==
                  (requested ?? dueLesson?['id'] ?? saved?['lesson']),
            )
            .firstOrNull?['id'] ??
        unlocked
            .where((x) => progress['done'][x['id']] != true)
            .firstOrNull?['id'] ??
        unlocked.firstOrNull?['id'] ??
        '';
    keyedLesson = '';
    lastParagraph = null;
    if (saved != null &&
        saved['lesson'] == lesson &&
        state['paragraph'] == null) {
      state['paragraph'] = saved['paragraph'];
    }
    nextReminder();
    page = saved?['lesson'] == lesson ? (saved['page'] ?? 1) : 1;
    seek = second = saved?['lesson'] == lesson ? (saved['second'] ?? 0) : 0;
    mediaKey++;
    if (!keep) {
      sectionName = mode == 'Assessment' && rows(course['questions']).isNotEmpty
          ? 'Quizzes'
          : (mode ?? area) == 'Flashcards' && rows(course['cards']).isNotEmpty
          ? 'Cards'
          : rows(course['lessons']).isNotEmpty
          ? 'Lessons'
          : rows(course['cards']).isNotEmpty
          ? 'Cards'
          : 'Quizzes';
    }
    if (lesson.isEmpty) {
      startListen = false;
    }
    rememberLesson();
    draw();
  }

  Timer? reading;
  bool syncingPosition = false, positionPending = false;
  int lastAttention = 0, lastSecond = 0;
  double navSize = 302, toolsSize = 290;
  bool navOpen = true, toolsOpen = false;
  static const _paneKey = 'learning.reader.panes.v1';
  int _paneVersion = 0;
  Future<void> loadReaderPanes() async {
    final version = _paneVersion;
    try {
      final raw = await LedgerApi.storage.read(key: _paneKey);
      if (!active || raw == null || version != _paneVersion) {
        return;
      }
      final parts = raw.split('/');
      if (parts.length != 2) {
        return;
      }
      final left = double.tryParse(parts.first),
          right = double.tryParse(parts.last);
      if (left == null || right == null || !left.isFinite || !right.isFinite) {
        return;
      }
      setState(() {
        navSize = left.clamp(200.0, 400.0).toDouble();
        toolsSize = right.clamp(236.0, 420.0).toDouble();
      });
    } catch (_) {
      /* Defaults also work with locked device preferences. */
    }
  }

  void saveReaderPanes() {
    _paneVersion++;
    unawaited(
      LedgerApi.storage
          .write(key: _paneKey, value: '$navSize/$toolsSize')
          .catchError((Object _) {}),
    );
  }

  Future<void> saveCursor({bool heartbeat = false}) async {
    final owner = state;
    if (!active ||
        state.isEmpty ||
        lesson.isEmpty ||
        sectionName != 'Lessons' ||
        rows(course['lessons']).any((l) => l['id'] == lesson && locked(l))) {
      return;
    }
    // Cursor writes use the server version returned by the previous write.
    // Coalesce rapid lesson changes, then save the most recent position.
    if (syncingPosition) {
      if (!heartbeat) {
        positionPending = true;
      }
      return;
    }
    if (heartbeat &&
        (WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed ||
            room.now - lastAttention > 90000 && lastSecond == second)) {
      return;
    }
    final id = lesson;
    final remembered = second;
    final paragraph = keyedLesson == id
        ? lastParagraph ?? state['paragraph'] ?? 0
        : state['paragraph'] ?? 0;
    try {
      syncingPosition = true;
      if (pinned && pc != null && !savingFiles) {
        await pc!.changeStudy(owner['id'], {
          'cursor': {
            'lesson': id,
            'page': page,
            'second': second,
            'paragraph': paragraph,
          },
        });
      }
      if (!active ||
          !identical(owner, state) ||
          localReading ||
          owner['cursor'] == null) {
        return;
      }
      final response = await call('resume', {
        'id': owner['id'],
        'lesson': id,
        'version': owner['cursor']['version'],
        'action': heartbeat ? 'active' : 'position',
        'paragraph': paragraph,
        'note': {'page': page, 'second': second},
      });
      owner['cursor'] = response;
      lastSecond = remembered;
    } on ApiFailure catch (e) {
      if (e.code == 409) {
        owner.remove('cursor');
      }
    } catch (_) {
      // A later heartbeat can retry when connected.
    } finally {
      syncingPosition = false;
      if (positionPending) {
        positionPending = false;
        if (mounted && active && state.isNotEmpty) {
          unawaited(saveCursor());
        }
      }
    }
  }

  final paragraphKeys = <int, GlobalKey>{};
  int? lastParagraph;
  String keyedLesson = '';
  Object? _readerGeometry;
  int _reflowGeneration = 0;
  bool _reflowPending = false, _atReaderStart = true;
  Widget lessonContent(Json item, ReadStyle style) => LayoutBuilder(
    builder: (context, box) => _buildPaper(item, style, (
      box.maxWidth,
      MediaQuery.textScalerOf(context).scale(18),
      style.scale,
      style.width,
      style.leading,
      style.gap,
      style.font('a'),
      style.font('ع'),
    )),
  );
  Widget _buildPaper(Json item, ReadStyle style, Object geometry) {
    if (keyedLesson != lesson) {
      keyedLesson = lesson;
      paragraphKeys.clear();
      lastParagraph = null;
      _readerGeometry = null;
      _reflowPending = false;
      _atReaderStart = true;
      _reflowGeneration++;
    }
    final requested = state.remove('paragraph');
    final changed = _readerGeometry != null && geometry != _readerGeometry;
    _readerGeometry = geometry;
    final target = requested is int
        ? requested
        : changed && !_atReaderStart
        ? lastParagraph
        : null;
    if (target != null && target >= 0) {
      lastParagraph = target;
      _reflowPending = true;
      _atReaderStart = false;
      final generation = ++_reflowGeneration;
      final courseID = state['id'];
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || generation != _reflowGeneration) {
          return;
        }
        _reflowPending = false;
        if (!active ||
            !widget.visible ||
            state['id'] != courseID ||
            lesson != item['id'] ||
            sectionName != 'Lessons') {
          return;
        }
        final index = nearestReadingParagraph(
          paragraphKeys.entries
              .where((e) => e.value.currentContext != null)
              .map((e) => e.key),
          target,
        );
        if (index == null) {
          return;
        }
        final c = paragraphKeys[index]?.currentContext;
        if (c == null) {
          return;
        }
        lastParagraph = index;
        unawaited(Scrollable.ensureVisible(c, duration: Duration.zero));
      });
    }
    return LessonPaper(
      key: ValueKey(item['id']),
      source: item['text'],
      title: "${course['title']} · ${item['title']}",
      owner: "${room.grant['member'] ?? ''}",
      lesson: item['id'],
      style: style,
      terms: (term) => rows(course['cards'])
          .where(
            (c) =>
                ((c['lesson'] ?? '') == '' ||
                    c['lesson'] == item['id'] ||
                    progress['done'][c['lesson']] == true) &&
                (c['front'] ?? '').toString().toLowerCase().contains(
                  term.toLowerCase(),
                ) &&
                (c['back'] ?? '') != '',
          )
          .take(6)
          .map((c) => (c['front'].toString(), c['back'].toString())),
      paragraph: (index) => paragraphKeys.putIfAbsent(index, () => GlobalKey()),
      tutor: (text) => passageHelp(item, text),
      annotate: (text) => run(() => annotate(item, text)),
      createCard: (text) =>
          run(() => editCard(null, answer: text, lessonId: item['id'])),
      bookmark: (text) => run(() async {
        await update({
          'action': 'note',
          'lesson': item['id'],
          'note': {
            'page': page,
            'second': second,
            'text': 'Bookmark',
            'quote': text,
          },
        });
      }),
    );
  }

  bool recordParagraph(ScrollEndNotification scroll) {
    if (!active ||
        !widget.visible ||
        _reflowPending ||
        scroll.depth != 0 ||
        sectionName != 'Lessons' ||
        lesson.isEmpty) {
      return false;
    }
    _atReaderStart = scroll.metrics.extentBefore < 1;
    final root = scroll.context?.findRenderObject();
    if (root is! RenderBox || !root.hasSize) {
      return false;
    }
    final top = root.localToGlobal(Offset.zero).dy;
    for (final entry in paragraphKeys.entries) {
      final box = entry.value.currentContext?.findRenderObject();
      if (box is! RenderBox || !box.hasSize) {
        continue;
      }
      final line = box.localToGlobal(Offset.zero).dy;
      if (line + box.size.height < top + 18) {
        continue;
      }
      if (line >= top + root.size.height || lastParagraph == entry.key) {
        break;
      }
      if (lastParagraph != null) {
        observePace(lastParagraph!, entry.key);
      }
      paceAt = room.now;
      lastParagraph = entry.key;
      room.api.rememberActivity('learning', state['id'], {
        'kind': 'lesson',
        'archive': lesson,
        'cursor': lastParagraph,
      });
      break;
    }
    return false;
  }

  void rememberLesson() {
    lastAttention = room.now;
    reading?.cancel();
    if (!widget.visible) {
      return;
    }
    if (sectionName == 'Lessons' &&
        (state['cursor'] != null || pinned) &&
        lesson.isNotEmpty) {
      unawaited(saveCursor());
      reading = Timer.periodic(
        const Duration(seconds: 25),
        (_) => unawaited(saveCursor(heartbeat: true)),
      );
    }
    if (sectionName == 'Lessons' && lesson.isNotEmpty) {
      room.api.rememberActivity('learning', state['id'], {
        'kind': 'lesson',
        'archive': lesson,
        'cursor': keyedLesson == lesson
            ? lastParagraph ?? state['paragraph']
            : state['paragraph'],
      });
    }
  }

  Future<void> update(Json values) async {
    final id = state['id'];
    final Json response;
    try {
      response = await call('progress', {
        'id': id,
        'version': state['progressVersion'],
        ...values,
      });
    } on ApiFailure catch (e) {
      if (!pinned || !e.network || !active || state['id'] != id) {
        rethrow;
      }
      await studyOffline(values);
      return;
    }
    if (!active || id != state['id']) {
      return;
    }
    state['progress'] = response['data'];
    state['progressVersion'] = response['version'];
    if (pinned && pc != null) {
      await pc!.changeStudy(id, {
        'progress': state['progress'],
        'version': response['version'],
      });
    }
    nextReminder();
    draw();
  }

  void back() {
    if (pdfSlot != null) {
      closePDF();
      return;
    }
    if (state.isEmpty) {
      return;
    }
    if (busy) {
      return;
    }
    reading?.cancel();
    unawaited(saveCursor());
    state = {};
    startListen = false;
    localReading = false;
    query = '';
    error = '';
    clearDownloads();
    draw();
    unawaited(run(load));
  }

  Future<void> upload([List<PlatformFile>? dropped]) async {
    final files = dropped ?? await FilePicker.pickFiles(type: FileType.any);
    if (!active || files.isEmpty) {
      return;
    }
    final f = files.first;
    if (RegExp(
      r'\.lifeos(?:-research|-course)?$',
      caseSensitive: false,
    ).hasMatch(f.name)) {
      throw const ApiFailure('Use LifeOS Settings → LifeOS Packages.');
    }
    final size = await f.length();
    if (size == null || size < 1 || size > 2 << 30) {
      throw const ApiFailure('Select a file up to 2 GiB.');
    }
    Json? begin;
    int offset = 0;
    try {
      await for (final part in appFileParts(f)) {
        if (!active) {
          return;
        }
        final hash = sha256.convert(part).toString();
        begin ??= await call('begin', {
          'name': f.name,
          'size': size,
          'fingerprint': sha256
              .convert(utf8.encode('$hash/${f.name}/$size'))
              .toString(),
        });
        if (offset >= begin['received']) {
          final response = await room.api.musicPart(
            begin['id'],
            offset,
            part,
            learning: true,
          );
          if (response['received'] != offset + part.length ||
              response['sha256'] != hash) {
            throw const ApiFailure('File verification failed.');
          }
        }
        offset += part.length;
        status = '${f.name} · ${_size(offset)} / ${_size(size)}';
        draw();
      }
      if (begin != null && active) {
        status = 'Verifying course…';
        draw();
        await call('finish', {'id': begin['id']});
      }
    } finally {
      if (active) {
        await load();
      }
    }
  }

  Future<void> remote() async {
    final form = <String, dynamic>{};
    await privateSheet(
      context,
      'Authorized download',
      (_) => [
        input(form, 'url', 'HTTPS file URL', keyboard: TextInputType.url),
      ],
      () async {
        String id = '';
        try {
          while (active) {
            final f = await call('fetch', {'id': id, 'url': form['url']});
            id = f['id'];
            status = '${_size(f['received'])} / ${_size(f['size'])}';
            draw();
            if (f['received'] == f['size']) {
              await call('finish', {'id': id});
              return;
            }
          }
        } finally {
          if (active) {
            await load();
          }
        }
      },
    );
  }

  Widget pending(Json x) {
    final d = x['data'], f = x['files']['original-pending'], h = d['header'];
    return section(d['name'], [
      Text("${d['status']} · ${_size(f['received'])} / ${_size(f['size'])}"),
      if (h['checksum'] != '') ...[
        Text("${h['title']} · Revision ${h['revision']}"),
        Text(
          "${h['lessons']} lessons · ${h['cards']} cards · ${h['questions']} questions",
        ),
        if (h['summary'] != null) Text(h['summary'], style: muted),
        if (['New', 'Update'].contains(d['status']))
          actionButton(
            'Approve import',
            Icons.check,
            busy
                ? null
                : () => run(() async {
                    final keep =
                        d['name'].toString().toLowerCase().endsWith('.apkg') &&
                        await confirm(
                          context,
                          'Keep Anki reviews?',
                          'LifeOS will recalculate due dates from your reviews. Cancel to start fresh.',
                        );
                    if (!active) {
                      return;
                    }
                    final item = await call('publish', {
                      'retainReviews': keep,
                      'id': f['id'],
                      'version': x['version'],
                      'checksum': h['checksum'],
                    });
                    await load();
                    await enter(item['id']);
                  }),
          ),
      ] else if (f['received'] == f['size'])
        TextButton(
          onPressed: () => run(() async {
            await call('finish', {'id': f['id']});
            await load();
          }),
          child: const Text('Verify file'),
        )
      else
        const Text('Choose the same file or link to resume.'),
      TextButton(
        onPressed: () => run(() async {
          if (await confirm(context, 'Discard import?', d['name'])) {
            await call('cancel', {'id': x['id'], 'version': x['version']});
            await load();
          }
        }),
        child: const Text('Discard'),
      ),
    ]);
  }

  Widget search(String label) => TextField(
    key: ValueKey(state['id']),
    decoration: InputDecoration(
      prefixIcon: const Icon(Icons.search),
      hintText: label,
    ),
    onChanged: (s) {
      query = s.toLowerCase().trim();
      draw();
    },
  );
  Future<void> assemble() async {
    final options = library.where(
      (x) => x['kind'] == 'course' && (x['data']['questions'] ?? 0) > 0,
    );
    final selected = <String>{};
    final data = <String, dynamic>{};
    String result = '';
    await privateSheet(
      context,
      'Build a mixed exam',
      (_) => [
        input(data, 'name', 'Assessment name'),
        const Text(
          'Combine two to twelve banks, up to 500 questions. This creates a separate assessment with its own history.',
        ),
        StatefulBuilder(
          builder: (ctx, redraw) => Column(
            children: [
              for (final x in options)
                CheckboxListTile(
                  title: Text(x['data']['title']),
                  subtitle: Text("${x['data']['questions']} questions"),
                  value: selected.contains(x['id']),
                  onChanged: (v) => redraw(() {
                    if (v == true) {
                      selected.add(x['id']);
                    } else {
                      selected.remove(x['id']);
                    }
                  }),
                ),
            ],
          ),
        ),
      ],
      () async {
        final row = await call('assemble', {
          'name': data['name'],
          'sources': selected.toList(),
        });
        result = row['id'];
      },
    );
    if (active && result != '') {
      await load();
      if (active) {
        await enter(result, mode: 'Assessment');
      }
    }
  }

  Widget catalog() => SectionList(
    section: 'learning/catalog/$area',
    holdInserts: query.isEmpty,
    padding: NativeLayout.pageInsets(context),
    children: [
      if (area == 'Flashcards')
        ReadingCards(
          api: room.api,
          grant: room.grant,
          call: (data) => call('study-links', data),
          courses: {
            for (final c in library)
              if (c['kind'] == 'course')
                c['id'] as String: c['data']['title'] as String,
          },
          enter: (id) => run(() => enter(id)),
        ),
      if (area == 'Flashcards') gap(),
      Wrap(
        spacing: 16,
        runSpacing: 10,
        crossAxisAlignment: WrapCrossAlignment.center,
        alignment: WrapAlignment.spaceBetween,
        children: [
          Semantics(header: true, child: Text(area, style: headline)),
          if (area == 'Courses')
            TextButton.icon(
              icon: const Icon(Icons.offline_pin_outlined),
              label: const Text('Saved on this device'),
              onPressed: busy ? null : showSaved,
            ),
        ],
      ),
      gap(10),
      if (area == 'Flashcards') _StudyPlan(this),
      if (area == 'Courses' && meta.isNotEmpty)
        Text("${_size(meta['used'])} used on server", style: muted),
      gap(),
      search('Find a course'),
      gap(),
      if (area == 'Courses')
        ExpansionTile(
          title: const Text('Create, import and manage'),
          children: [
            if (!busy &&
                error.isEmpty &&
                meta.isNotEmpty &&
                !library.any((x) => x['kind'] == 'course'))
              empty(
                'Start your first course or import a lesson below.',
                icon: Icons.school_outlined,
                action: 'Create a course',
                run: () => run(create),
              )
            else
              actionButton(
                'Create course',
                Icons.add,
                busy ? null : () => run(create),
              ),
            if (area == 'Courses' &&
                library
                        .where(
                          (x) =>
                              x['kind'] == 'course' &&
                              (x['data']['questions'] ?? 0) > 0,
                        )
                        .length >
                    1)
              ListTile(
                leading: const Icon(Icons.quiz_outlined),
                title: const Text('Build a mixed exam'),
                onTap: busy ? null : () => run(assemble),
              ),
            ExpansionTile(
              title: const Text('Import'),
              children: [
                const Text(
                  'Choose an Anki deck (.apkg), JSON, PDF, text, illustration, audio or video. Export slides as PDF first.',
                ),
                ListTile(
                  leading: const Icon(Icons.file_open_outlined),
                  title: const Text('Select a file'),
                  onTap: busy ? null : () => run(upload),
                ),
                if (room.grant['restricted'] != true)
                  ListTile(
                    leading: const Icon(Icons.link),
                    title: const Text('Download a link'),
                    onTap: busy ? null : () => run(remote),
                  ),
              ],
            ),
            gap(),
            for (final x in library.where((v) => v['kind'] == 'upload'))
              pending(x),
          ],
        ),
      for (final h in library.where(
        (v) =>
            v['kind'] == 'course' &&
            (area != 'Flashcards' || v['data']['cards'] > 0) &&
            "${v['data']['title']} ${v['data']['summary']}"
                .toLowerCase()
                .contains(query),
      ))
        Card(
          key: ValueKey(h['id']),
          clipBehavior: Clip.antiAlias,
          child: Ink(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                colors: [blue.withValues(alpha: .13), Colors.transparent],
              ),
            ),
            child: ListTile(
              contentPadding: const EdgeInsets.symmetric(
                vertical: 10,
                horizontal: 18,
              ),
              leading:
                  NativeLayout.of(
                        context,
                        MediaQuery.sizeOf(context).width,
                      ).effectiveWidth <
                      355
                  ? null
                  : courseIcon(h['data']['title']),
              trailing: const Icon(Icons.chevron_right_rounded),
              title: Text(
                h['data']['title'],
                style: const TextStyle(
                  fontWeight: FontWeight.w700,
                  fontSize: 17,
                ),
              ),
              subtitle: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    "${h['data']['lessons']} lessons · ${h['data']['cards']} cards · ${h['data']['questions']} questions",
                  ),
                  if (h['data']['reminder'] case final int time)
                    Padding(
                      padding: const EdgeInsets.only(top: 6),
                      child: Row(
                        children: [
                          Icon(
                            Icons.schedule,
                            size: 16,
                            color: time <= room.now ? mint : blue,
                          ),
                          const SizedBox(width: 6),
                          Expanded(
                            child: Text(
                              time <= room.now
                                  ? 'Study now'
                                  : displayTime(time),
                              style: TextStyle(
                                color: time <= room.now ? mint : blue,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                ],
              ),
              onTap: () => run(() => enter(h['id'])),
            ),
          ),
        ),
    ],
  );

  bool locked(Json lesson) =>
      _strings(lesson['requires']).any((id) => progress['done'][id] != true);
  void openLesson(Json l, [Json? note]) {
    unawaited(saveCursor());
    startListen = false;
    lesson = l['id'];
    pdfSlot = note != null && supportingPDF(l) ? l['file'] : null;
    page = note?['page'] ?? 1;
    second = seek = note?['second'] ?? 0;
    rememberLesson();
    mediaKey++;
    draw();
  }

  Future<void> annotate(Json l, [String quote = ""]) async {
    final d = <String, dynamic>{"quote": quote, 'page': page, 'second': second};
    await privateSheet(
      context,
      'Add note',
      (_) => [
        input(d, 'quote', 'Highlighted text', optional: true, lines: 2),
        input(d, 'text', 'Note', lines: 3),
        input(d, 'page', 'Page', numeric: true),
        input(d, 'second', 'Playback time in seconds', numeric: true),
      ],
      () async {
        await update({
          'action': 'note',
          'lesson': l['id'],
          'note': {
            ...d,
            'page': int.tryParse("${d['page']}") ?? 1,
            'second': int.tryParse("${d['second']}") ?? 0,
          },
        });
      },
    );
  }

  Future<void> linkSource(Json l) async {
    final d = <String, dynamic>{};
    String relation = 'Related';
    Json? selected;
    await privateSheet(
      context,
      'Link evidence or a concept',
      (_) => [
        input(d, 'text', 'Why this matters', lines: 2),
        StatefulBuilder(
          builder: (ctx, refresh) => Column(
            children: [
              DropdownButton<String>(
                value: relation,
                isExpanded: true,
                items: [
                  for (final v in [
                    'Supports',
                    'Contradicts',
                    'Definition',
                    'Related',
                  ])
                    DropdownMenuItem(value: v, child: Text(v)),
                ],
                onChanged: (v) => refresh(() => relation = v!),
              ),
              for (final x in [
                if (rows(course['cards']).isNotEmpty)
                  {
                    'app': 'learning',
                    'id': state['id'],
                    'kind': 'flashcards',
                    'title': 'Course flashcards',
                  },
                for (final v in rows(course['lessons']))
                  if (v['id'] != l['id'] && !locked(v))
                    {
                      'app': 'learning',
                      'id': v['id'],
                      'kind': 'lesson',
                      'title': v['title'],
                    },
              ])
                ListTile(
                  title: Text(x['title']),
                  selected: selected?['id'] == x['id'],
                  subtitle: Text(x['kind']),
                  onTap: () => refresh(() => selected = x),
                ),
            ],
          ),
        ),
      ],
      () async {
        if (selected == null) {
          throw const ApiFailure('Choose a resource.');
        }
        await update({
          'action': 'note',
          'lesson': l['id'],
          'note': {
            'text': d['text'],
            'page': page,
            'second': second,
            'reference': {
              'relation': relation,
              for (final field in ['id', 'archive', 'kind', 'app'])
                if (selected![field] != null) field: selected![field],
            },
          },
        });
      },
    );
  }

  Future<void> followReference(Json ref) async {
    if (ref['app'] == 'learning') {
      if (ref['kind'] == 'flashcards') {
        sectionName = 'Cards';
        draw();
        return;
      }
      final item = rows(course['lessons'])
          .where((x) => x['id'] == ref['id'] && !locked(x))
          .firstOrNull;
      if (item == null) {
        throw const ApiFailure('This lesson is unavailable.');
      }
      openLesson(item);
      return;
    }
  }

  Future<void> schedule(Json l) async {
    final now = DateTime.now();
    final suggested = now.add(const Duration(minutes: 30));
    final date = await showDatePicker(
      context: context,
      firstDate: now,
      initialDate: suggested,
      lastDate: DateTime(now.year + 5, now.month, now.day),
    );
    if (!mounted || date == null) {
      return;
    }
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(suggested),
    );
    if (!mounted || time == null) {
      return;
    }
    await update({
      'action': 'schedule',
      'lesson': l['id'],
      'at': DateTime(
        date.year,
        date.month,
        date.day,
        time.hour,
        time.minute,
      ).millisecondsSinceEpoch,
    });
  }

  Widget lessons() {
    final list = rows(course['lessons']), notes = rows(progress['notes']);
    final l =
        list.where((v) => v['id'] == lesson).firstOrNull ??
        list
            .where((v) => !locked(v) && progress['done'][v['id']] != true)
            .firstOrNull ??
        list.firstOrNull;
    if (l == null) {
      return Center(
        child: TextButton(
          onPressed: () => run(() => editLesson(null)),
          child: const Text('Add a lesson'),
        ),
      );
    }
    final id = l['id'],
        done = progress['done'][id] == true,
        reminder = progress['remind'][id];
    return Listener(
      onPointerDown: (_) => lastAttention = room.now,
      onPointerSignal: (_) => lastAttention = room.now,
      child: LayoutBuilder(
        builder: (context, constraints) {
          final layout = NativeLayout.of(context, constraints.maxWidth);
          final wide = layout.panes >= 2;
          final inspector = layout.panes >= 3;
          final navMax = (constraints.maxWidth * .34)
              .clamp(200.0, 400.0)
              .toDouble();
          final toolsMax = (constraints.maxWidth * .3)
              .clamp(236.0, 420.0)
              .toDouble();
          final navActual = navSize.clamp(200.0, navMax).toDouble();
          final toolsActual = toolsSize.clamp(236.0, toolsMax).toDouble();
          final nav = _Outline(this, id, compact: !wide);
          final index = list.indexOf(l);
          final next = list.elementAtOrNull(index + 1);
          final prev = index > 0 ? list[index - 1] : null;
          final material = <Widget>[
            gap(),
            _caption(
              Icons.auto_stories_outlined,
              [
                if ((l['section'] ?? '') != '') l['section'],
                if (!wide || !navOpen || (l['section'] ?? '') == '')
                  '${index + 1} of ${list.length}',
              ].join('   ·   '),
              _sky,
            ),
            gap(10),
            Row(
              children: [
                Expanded(
                  child: Semantics(
                    key: const ValueKey('academy.lessonHeading'),
                    header: true,
                    child: Text(
                      l['title'],
                      style: TextStyle(
                        fontWeight: FontWeight.w800,
                        fontSize: wide ? 32 : 25,
                        height: 1.22,
                        letterSpacing: -.6,
                        fontFamily:
                            RegExp(r'[\u0600-\u06ff]').hasMatch(l['title'])
                            ? null
                            : 'serif',
                      ),
                    ),
                  ),
                ),
                if (layout.effectiveWidth >= 580) ...[
                  const SizedBox(width: 16),
                  _SubjectMark(
                    (l['section'] ?? '').toString().isEmpty
                        ? course['title']
                        : l['section'],
                  ),
                ],
              ],
            ),
            gap(16),
            if (locked(l)) prerequisiteBanner(l),
            if ((l['text'] ?? '') != '') ...[
              studyMode(l),
              if (guided)
                _GuidedLesson(
                  this,
                  l,
                  key: ValueKey((state['id'], course['revision'], l['id'])),
                ),
            ],
            if (supportingPDF(l)) ...[pdfButton(l['file']), gap(12)],
            if (!supportingPDF(l))
              LessonTutor(
                lessons: rows(course['lessons']),
                lesson: l,
                done: Map<String, dynamic>.from(progress['done'] ?? const {}),
                cloud: (data) => call('tutor', {
                  ...data,
                  'id': state['id'],
                  'courseRevision': course['revision'],
                }),
              ),
            if ((l['file'] ?? '') != '' && !supportingPDF(l))
              _Attachment(
                key: ValueKey((id, mediaKey, downloads.containsKey(l['file']))),
                host: this,
                slot: l['file'],
                seek: seek,
                startPage: page,
              ),
            if (l['text'] != '')
              ReaderPanel(
                api: room.api,
                area: 'Academy',
                text: l['text'],
                listenControl: Listen(
                  key: ValueKey((state['id'], id)),
                  lessonKey: id.toString(),
                  monthFirst:
                      course['dateFormat'] == 'mdy' ||
                      (course['dateFormat'] == null &&
                          Localizations.localeOf(context).countryCode == 'US'),
                  start: startListen,
                  api: room.api,
                  app: 'learning',
                  member: room.grant['member']?.toString(),
                  title: l['title'],
                  text: l['text'],
                  source: state['id'],
                  courseText: () =>
                      rows(course['lessons'])
                          .map((row) => row['text'] as String? ?? ''),
                  prepare: true,
                  restricted:
                      room.grant['pinEnabled'] == true ||
                      room.grant['restricted'] == true,
                ),
                builder: (style) => lessonContent(l, style),
              ),
            if (supportingPDF(l)) ...[
              gap(),
              LessonTutor(
                lessons: rows(course['lessons']),
                lesson: l,
                done: Map<String, dynamic>.from(progress['done'] ?? const {}),
                cloud: (data) => call('tutor', {
                  ...data,
                  'id': state['id'],
                  'courseRevision': course['revision'],
                }),
              ),
            ],
            if (careerTrack(l) != null) ...[
              gap(),
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  onPressed: () => openCareers(careerTrack(l)!),
                  icon: const Icon(Icons.work_outline),
                  label: const Text('Open in Work Lab'),
                ),
              ),
              if (careerTrack(l) == 'quant')
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton.icon(
                    onPressed: () => openCareers('quant', studio: true),
                    icon: const Icon(Icons.functions),
                    label: const Text('Interactive math studio'),
                  ),
                ),
            ],
            gap(),
            Wrap(
              alignment: WrapAlignment.center,
              spacing: 10,
              runSpacing: 8,
              children: [
                if (prev != null)
                  TextButton.icon(
                    icon: const Icon(Icons.chevron_left),
                    label: const Text('Previous'),
                    onPressed: locked(prev) ? null : () => openLesson(prev),
                  ),
                FilledButton.icon(
                  icon: const Icon(Icons.check),
                  label: Text(done ? 'Mark incomplete' : 'Complete lesson'),
                  onPressed: busy || locked(l)
                      ? null
                      : () => run(() async {
                          await update({
                            'action': done ? 'reset' : 'complete',
                            'lesson': id,
                          });
                          lesson = id;
                        }),
                ),
                if (next != null)
                  OutlinedButton.icon(
                    icon: Icon(
                      locked(next) ? Icons.lock_outline : Icons.chevron_right,
                    ),
                    label: const Text('Next lesson'),
                    onPressed: locked(next) ? null : () => openLesson(next),
                  ),
              ],
            ),
            gap(24),
          ];
          final tools = <Widget>[
            ListTile(
              leading: const Icon(Icons.timer_outlined),
              title: const Text('Study with Daily'),
              onTap: () async {
                await saveCursor();
                if (active) {
                  room.api.openDailyFocus?.call();
                }
              },
            ),
            Wrap(
              children: [
                TextButton(
                  onPressed: () => run(() => annotate(l)),
                  child: const Text('Add note'),
                ),
                TextButton.icon(
                  icon: const Icon(Icons.link),
                  label: const Text('Link source'),
                  onPressed: () => run(() => linkSource(l)),
                ),
                TextButton(
                  onPressed: () => run(() => editLesson(l)),
                  child: const Text('Edit lesson'),
                ),
                if (!done)
                  TextButton.icon(
                    icon: const Icon(Icons.schedule),
                    onPressed: () => run(() => schedule(l)),
                    label: Text(reminder == null ? 'Remind me' : 'Reschedule'),
                  ),
              ],
            ),
            if (reminder != null)
              ListTile(
                title: Text(displayTime(reminder)),
                subtitle: const Text(
                  'The shared wall keeps lesson details private.',
                ),
                trailing: IconButton(
                  onPressed: () => run(
                    () => update({'action': 'schedule', 'lesson': id, 'at': 0}),
                  ),
                  icon: const Icon(Icons.close),
                ),
              ),
            for (final n in notes.where((n) => n['lesson'] == id))
              ListTile(
                title: Text(n['text']),
                subtitle:
                    n['reference'] != null && visibleStudyItem(n['reference'])
                    ? TextButton.icon(
                        onPressed: () =>
                            run(() => followReference(n['reference'])),
                        icon: const Icon(Icons.arrow_outward),
                        label: Text(
                          "${n['reference']['relation']} · ${n['reference']['kind']}",
                        ),
                      )
                    : Text(
                        "Page ${n['page']} · ${n['second']}s  ${n['quote']}",
                      ),
                onTap: () => openLesson(l, n),
                trailing: IconButton(
                  onPressed: () =>
                      run(() => update({'action': 'remove', 'key': n['id']})),
                  icon: const Icon(Icons.delete_outline),
                ),
              ),
          ];
          Widget column(String key, List<Widget> content) => SectionList(
            section: "learning/${state['id']}/$id/$key",
            padding: const EdgeInsets.all(15),
            children: content,
          );
          void showPane(Widget child) => showModalBottomSheet<void>(
            context: context,
            isScrollControlled: true,
            useSafeArea: true,
            showDragHandle: true,
            builder: (_) => SafeArea(
              child: FractionallySizedBox(heightFactor: .78, child: child),
            ),
          );
          Widget adjust(bool left) {
            final max = left ? navMax : toolsMax;
            final min = left ? 200.0 : 236.0;
            return SizedBox(
              width: layout.desktop ? 20 : 48,
              child: PaneDivider(
                value: left ? navActual : max + min - toolsActual,
                minimum: min,
                maximum: max,
                label: left ? 'Resize lesson outline' : 'Resize study tools',
                changed: (v) => setState(() {
                  _paneVersion++;
                  if (left) {
                    navSize = v;
                  } else {
                    toolsSize = max + min - v;
                  }
                }),
                finished: saveReaderPanes,
                reset: () {
                  setState(() {
                    if (left) {
                      navSize = 302;
                    } else {
                      toolsSize = 290;
                    }
                  });
                  saveReaderPanes();
                },
              ),
            );
          }

          return Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (wide && navOpen) ...[
                SizedBox(width: navActual, child: nav),
                adjust(true),
              ],
              Expanded(
                child: Column(
                  children: [
                    Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 3,
                      ),
                      child: Row(
                        children: [
                          IconButton(
                            tooltip: wide && navOpen
                                ? 'Hide lessons'
                                : 'Show lessons',
                            icon: const Icon(
                              Icons.format_list_bulleted_rounded,
                            ),
                            onPressed: () => wide
                                ? setState(() => navOpen = !navOpen)
                                : showPane(nav),
                          ),
                          Expanded(
                            child: Center(
                              child: ConstrainedBox(
                                constraints: const BoxConstraints(
                                  maxWidth: 268,
                                ),
                                child:
                                    wide &&
                                        navOpen &&
                                        (l['section'] ?? '') != ''
                                    ? Text(
                                        'Lesson ${index + 1} of ${list.length}',
                                        style: muted,
                                      )
                                    : _meter(
                                        list
                                            .where(
                                              (x) =>
                                                  progress['done'][x['id']] ==
                                                  true,
                                            )
                                            .length,
                                        list.length,
                                        _aqua,
                                      ),
                              ),
                            ),
                          ),
                          IconButton(
                            tooltip: 'Add note',
                            onPressed: () => run(() => annotate(l)),
                            icon: const Icon(Icons.note_add_outlined),
                          ),
                          IconButton(
                            tooltip: inspector && toolsOpen
                                ? 'Hide study tools'
                                : 'Show study tools',
                            icon: Badge(
                              isLabelVisible: notes.any(
                                (n) => n['lesson'] == id,
                              ),
                              child: const Icon(Icons.tune),
                            ),
                            onPressed: () => inspector
                                ? setState(() => toolsOpen = !toolsOpen)
                                : showPane(
                                    ListView(
                                      padding: const EdgeInsets.all(16),
                                      children: tools,
                                    ),
                                  ),
                          ),
                        ],
                      ),
                    ),
                    Expanded(
                      child: Center(
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 810),
                          child: NotificationListener<ScrollEndNotification>(
                            onNotification: recordParagraph,
                            // Keep the paper mounted even when the header fills a
                            // narrow viewport. A saved paragraph needs a RenderBox.
                            child: column('reader', [
                              Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: material,
                              ),
                            ]),
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              if (inspector && toolsOpen) ...[
                adjust(false),
                SizedBox(
                  width: toolsActual,
                  child: column("tools", [
                    Text('Study tools', style: heading),
                    ...tools,
                  ]),
                ),
              ],
            ],
          );
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.visible && state.isNotEmpty) {
      return const SizedBox.shrink();
    }
    final due = dueLesson;
    const tabs = ['Lessons', 'Cards', 'Quizzes'];
    void chooseArea(String next) {
      if (busy) {
        return;
      }
      pdfSlot = null;
      back();
      setState(() {
        area = next;
        localCourses = room.grant['localIndex'] != null;
        query = '';
      });
    }

    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && pdfSlot != null) {
          closePDF();
        }
      },
      child: workspacePage(
        workspace: 'learning',
        reading: state.isNotEmpty,
        dropTarget: 'Academy',
        onDrop: busy || state.isNotEmpty
            ? null
            : (f) => run(() async {
                if (f.length != 1) {
                  throw const ApiFailure('Choose one file at a time.');
                }
                area = 'Courses';
                await upload(f);
              }),
        appBar: AppBar(
          bottom: appUpdate(context),
          leading: state.isEmpty ? null : BackButton(onPressed: back),
          title: Text(course['title'] ?? 'Academy'),
          actions: [
            if (state.isEmpty && !localCourses)
              IconButton(
                tooltip: 'Saved courses',
                onPressed: busy ? null : showSaved,
                icon: const Icon(Icons.offline_pin_outlined),
              ),
            if (state.isNotEmpty && !localReading)
              PopupMenuButton<String>(
                onSelected: (s) => run(() => menu(s)),
                itemBuilder: (_) => [
                  for (final s in [
                    'Evidence and mistakes',
                    'Enhancement preview',
                    'Course details',
                    'Add lesson',
                    'Add card',
                    'Add question',
                    'Revision history',
                    'Export text decks',
                    'Export review events',
                    'Delete course',
                  ])
                    PopupMenuItem(value: s, child: Text(s)),
                ],
              ),
            if (room.grant['pinEnabled'] == true)
              IconButton(
                onPressed: room.lock,
                tooltip: 'Lock',
                icon: const Icon(Icons.lock_outline),
              ),
            ...appActions(context),
          ],
        ),
        body: SafeArea(
          child: Column(
            children: [
              if (state.isNotEmpty && studySession['course'] == state['id'])
                sessionBar(),
              if (state.isNotEmpty)
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 3,
                  ),
                  decoration: BoxDecoration(
                    border: Border(
                      bottom: BorderSide(
                        color: Theme.of(context).dividerColor
                            .withValues(alpha: .18),
                      ),
                    ),
                  ),
                  child: Row(
                    children: [
                      Expanded(
                        child: LayoutBuilder(
                          builder: (context, bounds) {
                            final layout = NativeLayout.of(
                              context,
                              bounds.maxWidth,
                            );
                            final compact = layout.effectiveWidth < 480;
                            final showText = layout.effectiveWidth >= 324;
                            Widget tab(int i, String t) {
                              final selected = t == sectionName;
                              final icon = Icon(
                                const [
                                  Icons.menu_book_outlined,
                                  Icons.style_outlined,
                                  Icons.quiz_outlined,
                                ][i],
                                size: 18,
                              );
                              return Semantics(
                                selected: selected,
                                child: Tooltip(
                                  message: t,
                                  excludeFromSemantics: showText,
                                  child: TextButton(
                                    key: ValueKey('academy.courseTab.$t'),
                                    style: TextButton.styleFrom(
                                      minimumSize: Size(48, layout.target),
                                      padding: EdgeInsets.symmetric(
                                        horizontal: compact ? 4 : 12,
                                      ),
                                      foregroundColor: selected
                                          ? _sky
                                          : Theme.of(context)
                                                .colorScheme
                                                .onSurfaceVariant,
                                      backgroundColor: selected
                                          ? _sky.withValues(alpha: .12)
                                          : Colors.transparent,
                                    ),
                                    onPressed: () => setState(() {
                                      pdfSlot = null;
                                      sectionName = t;
                                      rememberLesson();
                                    }),
                                    child: !showText
                                        ? icon
                                        : compact
                                        ? Text(t)
                                        : Row(
                                            mainAxisSize: MainAxisSize.min,
                                            children: [
                                              icon,
                                              const SizedBox(width: 8),
                                              Text(t),
                                            ],
                                          ),
                                  ),
                                ),
                              );
                            }

                            return Row(
                              children: [
                                for (final (i, t) in tabs.indexed)
                                  if (compact)
                                    Expanded(child: tab(i, t))
                                  else
                                    tab(i, t),
                              ],
                            );
                          },
                        ),
                      ),
                      if (windowsClient) Flexible(child: courseFiles()),
                    ],
                  ),
                ),
              if (!windowsClient &&
                  state.isNotEmpty &&
                  sectionName != 'Quizzes')
                courseFiles(),
              if (busy) const LinearProgressIndicator(),
              if (savingFiles && savingID != state['id']) stopTransfer(),
              if (status != '') Text(status),
              if (error != '')
                ListTile(
                  title: Text(error, style: TextStyle(color: coral)),
                  trailing: TextButton(
                    onPressed: () => run(
                      () => state.isEmpty
                          ? load()
                          : enter(state['id'], keep: true),
                    ),
                    child: const Text('Reload'),
                  ),
                ),
              if (due != null)
                ListTile(
                  leading: const Icon(Icons.schedule),
                  title: Text("Study · ${due['title']}"),
                  onTap: () {
                    sectionName = 'Lessons';
                    openLesson(due);
                  },
                ),
              Expanded(
                child: state.isEmpty && localCourses
                    ? savedLibrary()
                    : state.isEmpty
                    ? area == 'Insights' || area == 'Overview'
                          ? _AcademyTools(key: ValueKey(area), host: this)
                          : catalog()
                    : sectionName == 'Lessons'
                    ? lessonWithPDF()
                    : sectionName == 'Cards'
                    ? _Cards(
                        host: this,
                        key: ValueKey((state['id'], state['version'])),
                      )
                    : state['exam']?['data'] == null
                    ? const Center(
                        child: Text(
                          'Reconnect to load assessments. Your downloaded lessons remain available.',
                        ),
                      )
                    : _Quiz(host: this, key: ValueKey(state['version'])),
              ),
            ],
          ),
        ),
        bottomNavigationBar: appDock(
          room.widget.exit,
          academyTabs(
            context,
            room.api,
            state.isNotEmpty
                ? sectionName == 'Cards'
                      ? 'Flashcards'
                      : 'Courses'
                : area,
            chooseArea,
          ),
        ),
      ),
    );
  }
}
