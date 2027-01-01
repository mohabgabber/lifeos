part of 'learning.dart';

extension _LearningResources on _LearningState {
  bool supportingPDF(Json item) =>
      (item['text'] as String? ?? '').trim().isNotEmpty &&
      state['header']?['mimes']?[item['file']] == 'application/pdf';

  String? careerTrack(Json item) {
    final scope = [
      item['title'],
      item['section'],
      course['title'],
    ].join(' ').toLowerCase();
    if (RegExp(
      r'corporate (development|finance)|merger|acquisition|investment banking|valuation|m&a|buyout',
    ).hasMatch(scope)) {
      return 'deals';
    }
    if (RegExp(
      r'worldquant|mscfe|quantitative|finance|financial|investment|return[s]?\b|backtest|derivatives|portfolio|options pricing',
    ).hasMatch(scope)) {
      return 'quant';
    }
    return null;
  }

  Future<void> openCareers(String track, {bool studio = false}) async {
    await saveCursor();
    if (!active) return;
    room.api.returnLesson = {
      'app': 'learning',
      'kind': 'lesson',
      'id': state['id'],
      'archive': lesson,
      'position': lastParagraph ?? 0,
    };
    room.api.libraryJump = {
      'app': 'careers',
      'track': track,
      if (studio) 'studio': true,
    };
    room.api.launchApp?.call('careers');
  }

  void closePDF() {
    pdfSlot = null;
    unawaited(saveCursor());
    draw();
  }

  Widget pdfButton(String slot) {
    final file = assets.where((f) => f['slot'] == slot).firstOrNull;
    final name = slot.split('/').last;
    final saved = downloads.containsKey(slot);
    return Material(
      color: _sky.withValues(alpha: .07),
      borderRadius: BorderRadius.circular(14),
      child: ListTile(
        dense: true,
        leading: Icon(Icons.picture_as_pdf_outlined, color: _sky),
        title: const Text('PDF attachment'),
        subtitle: Text(
          [
            name,
            if (file != null) _courseBytes(file['size']),
            if (saved) 'Saved offline',
          ].join('  ·  '),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
        trailing: const Icon(Icons.open_in_new),
        onTap: () {
          pdfSlot = slot;
          draw();
        },
      ),
    );
  }

  Widget lessonWithPDF() {
    final slot = pdfSlot;
    return Stack(
      fit: StackFit.expand,
      children: [
        Offstage(
          offstage: slot != null,
          child: ExcludeFocus(excluding: slot != null, child: lessons()),
        ),
        if (slot != null)
          CallbackShortcuts(
            bindings: {
              const SingleActivator(LogicalKeyboardKey.escape): closePDF,
            },
            child: Focus(
              autofocus: true,
              child: Center(
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 970),
                  child: Column(
                    children: [
                      ListTile(
                        leading: BackButton(onPressed: closePDF),
                        title: const Text('PDF attachment'),
                        subtitle: Text(
                          slot.split('/').last,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        trailing: CloseButton(onPressed: closePDF),
                      ),
                      Expanded(
                        child: SingleChildScrollView(
                          padding: const EdgeInsets.all(16),
                          child: _Attachment(
                            key: ValueKey((
                              lesson,
                              mediaKey,
                              downloads.containsKey(slot),
                            )),
                            host: this,
                            slot: slot,
                            startPage: page,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
      ],
    );
  }
}

class _Attachment extends StatefulWidget {
  const _Attachment({
    super.key,
    required this.host,
    required this.slot,
    this.seek = 0,
    this.startPage = 1,
  });
  final _LearningState host;
  final String slot;
  final int seek, startPage;
  @override
  State<_Attachment> createState() => _MediaState();
}

class _MediaState extends State<_Attachment> {
  _LearningState get host => widget.host;
  pdf.PdfDocument? doc;
  Uint8List? image;
  VideoPlayerController? video;
  CourseMediaServer? server;
  ja.AudioPlayer? audio;
  Timer? pulse;
  int page = 1;
  bool ready = false;
  String error = '';
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  Future<void> load() async {
    final header = host.state['header'];
    final key = "${header['snapshot']}/${widget.slot}";
    final stamp = host.mediaKey;
    final owner = host.state['id'];
    final slot = widget.slot;
    final type = header['mimes'][widget.slot] as String;
    try {
      final api = host.room.api;
      final local = host.downloads[widget.slot];
      bool valid() =>
          mounted &&
          host.active &&
          !host.room.expired &&
          host.mediaKey == stamp &&
          host.state['id'] == owner &&
          widget.slot == slot &&
          host.state['header']?['snapshot'] == header['snapshot'];
      if (local == null && host.localReading) {
        throw const ApiFailure(
          'This attachment is not on this device. Reconnect to resume the download.',
        );
      }
      Future<Json> stream() => host.call('stream', {
        'id': host.state['id'],
        'slot': widget.slot,
        'version': host.state['version'],
      });
      if ((windowsClient || local != null) && type == 'application/pdf') {
        final disk = local == null ? null : await host.courseDisk();
        var ticket = local == null ? await stream() : null;
        if (!valid()) return;
        final length = (local ?? ticket!)['size'] as int;
        final reader = CourseRangeReader(length, (start, end) async {
          if (local != null) return disk!.read(local, start, end, valid).single;
          if (DateTime.parse(ticket!['expiresAt']).millisecondsSinceEpoch <
              host.room.now + 10000) {
            ticket = await stream();
          }
          return api.learningBytes(ticket!['path'], start: start, end: end - 1);
        }, valid);
        await pdf.pdfrxFlutterInitialize();
        if (!valid()) return;
        final document = await pdf.PdfDocument.openCustom(
          fileSize: length,
          sourceName: key,
          read: reader.read,
          maxSizeToCacheOnMemory: 4 << 20,
        );
        if (!valid()) {
          await document.dispose();
          return;
        }
        doc = document;
        page = widget.startPage.clamp(1, document.pages.length);
        host.page = page;
      } else if (type.startsWith('image/') || type == 'application/pdf') {
        var bytes = local == null
            ? host.offline[key]
            : await host.cachedDocument(local);
        if (!mounted || !host.active) {
          return;
        }
        if (bytes == null) {
          final t = await stream();
          if (!valid()) return;
          if (!windowsClient && t['size'] > _studyLimit) {
            throw const ApiFailure(
              'Choose a document under 128 MiB on this device.',
            );
          }
          bytes = await api.learningBytes(t['path']);
          if (!valid()) return;
          if (host.offline.values.fold<int>(0, (a, b) => a + b.length) +
                  bytes.length >
              128 << 20) {
            host.offline.clear();
          }
          host.offline[key] = bytes;
        }
        if (type == 'application/pdf') {
          await pdf.pdfrxFlutterInitialize();
          if (!valid()) return;
          final document = await pdf.PdfDocument.openData(
            bytes,
            sourceName: key,
          );
          if (!valid()) {
            await document.dispose();
            return;
          }
          doc = document;
          page = widget.startPage.clamp(1, document.pages.length);
          host.page = page;
        } else {
          image = bytes;
        }
      } else {
        final Uri uri;
        Map<String, String>? headers;
        if (local != null) {
          final source = await CourseMediaServer.open(
            await host.courseDisk(),
            local,
            valid,
          );
          if (!valid()) {
            await source.close();
            return;
          }
          server = source;
          uri = source.uri;
        } else {
          final t = await stream();
          if (!mounted || !host.active) {
            return;
          }
          uri = api.learningUri(t['path']);
          headers = {'Authorization': 'Bearer ${api.token}'};
        }
        final start = Duration(seconds: widget.seek);
        if (type.startsWith('audio/')) {
          final a = audio = ja.AudioPlayer(useProxyForRequestHeaders: false);
          await a.setAudioSource(
            ja.AudioSource.uri(uri, headers: headers),
            initialPosition: start,
          );
        } else {
          final options = VideoPlayerOptions(allowBackgroundPlayback: true);
          final v = video = VideoPlayerController.networkUrl(
            uri,
            httpHeaders: headers ?? const {},
            videoPlayerOptions: options,
          );
          await v.initialize();
          if (mounted && widget.seek > 0) await v.seekTo(start);
        }
        if (!mounted) return;
        pulse = Timer.periodic(const Duration(milliseconds: 400), (_) {
          if (mounted) {
            host.second = position.inSeconds;
            setState(() {});
          }
        });
      }
      ready = true;
    } catch (e) {
      error = reason(e);
    }
    if (mounted) setState(() {});
  }

  Duration get position =>
      video?.value.position ?? audio?.position ?? Duration.zero;
  Duration get duration =>
      video?.value.duration ?? audio?.duration ?? Duration.zero;
  bool get playing => video?.value.isPlaying ?? audio?.playing ?? false;
  @override
  void dispose() {
    pulse?.cancel();
    unawaited(server?.close());
    unawaited(video?.dispose());
    unawaited(audio?.dispose());
    unawaited(doc?.dispose());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final file = host.assets.where((f) => f['slot'] == widget.slot).firstOrNull;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        content(),
        if (host.downloads.containsKey(widget.slot))
          Text('Available offline while unlocked', style: muted)
        else if (file != null && !host.localReading)
          TextButton.icon(
            icon: const Icon(Icons.download_outlined),
            onPressed: host.savingFiles || host.busy
                ? null
                : () => host.saveMedia(widget.slot),
            label: Text('Keep offline · ${_courseBytes(file["size"])}'),
          ),
      ],
    );
  }

  Widget content() {
    if (error != '') return Text(error, style: TextStyle(color: coral));
    if (!ready) return const LinearProgressIndicator();
    if (image != null) return Image.memory(image!, cacheWidth: 1200);
    if (doc != null) {
      return Column(
        children: [
          documentPage(doc!.pages[page - 1]),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              IconButton(
                onPressed: page <= 1
                    ? null
                    : () => setState(() => host.page = --page),
                icon: const Icon(Icons.chevron_left),
              ),
              Text('Page $page / ${doc!.pages.length}'),
              IconButton(
                onPressed: page >= doc!.pages.length
                    ? null
                    : () => setState(() => host.page = ++page),
                icon: const Icon(Icons.chevron_right),
              ),
            ],
          ),
        ],
      );
    }
    return Column(
      children: [
        if (video != null)
          AspectRatio(
            aspectRatio: video!.value.aspectRatio,
            child: VideoPlayer(video!),
          ),
        Row(
          children: [
            IconButton(
              onPressed: () async {
                if (video != null) {
                  if (playing) {
                    await video!.pause();
                  } else {
                    await video!.play();
                  }
                }
                if (audio != null) {
                  if (playing) {
                    await audio!.pause();
                  } else {
                    await audio!.play();
                  }
                }
              },
              icon: Icon(playing ? Icons.pause : Icons.play_arrow),
            ),
            Expanded(
              child: Slider(
                max: math.max(1, duration.inSeconds).toDouble(),
                value: position.inSeconds
                    .clamp(0, duration.inSeconds)
                    .toDouble(),
                onChanged: (v) {
                  final to = Duration(seconds: v.round());
                  unawaited(video?.seekTo(to));
                  unawaited(audio?.seek(to));
                },
              ),
            ),
            Text(
              '${position.inMinutes}:${(position.inSeconds % 60).toString().padLeft(2, '0')}',
            ),
          ],
        ),
      ],
    );
  }
}
