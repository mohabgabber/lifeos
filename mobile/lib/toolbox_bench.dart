part of 'toolbox.dart';

bool _canCompare(String a, String b) =>
    ['png jpg jpeg webp bmp', 'pdf', 'mp4 mov m4v avi mkv webm'].any(
      (set) => [a, b].every(
        (name) => set.split(' ').contains(name.split('.').last.toLowerCase()),
      ),
    );

class _ToolboxText extends StatefulWidget {
  const _ToolboxText(this.name, this.text);
  final String name, text;
  @override
  State<_ToolboxText> createState() => _ToolboxTextState();
}

class _ToolboxTextState extends State<_ToolboxText> {
  late final content = TextEditingController(text: widget.text);
  @override
  void dispose() {
    content.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      TextField(
        controller: content,
        minLines: 3,
        maxLines: 14,
        autocorrect: false,
        enableSuggestions: false,
        decoration: const InputDecoration(labelText: 'Editable copy'),
      ),
      TextButton.icon(
        icon: const Icon(Icons.save_alt),
        label: const Text('Save edited copy'),
        onPressed: () async {
          try {
            await _saveToolbox(
              fileName: 'edited-${widget.name}',
              bytes: utf8.encode(content.text),
            );
          } catch (e) {
            if (context.mounted) {
              ScaffoldMessenger.of(context)
                  .showSnackBar(SnackBar(content: Text(reason(e))));
            }
          }
        },
      ),
    ],
  );
}

class _ToolboxBench extends StatefulWidget {
  const _ToolboxBench(this.s, this.op, this.inputs, this.apply);
  final ModuleSession s;
  final String op;
  final List<Json> inputs;
  final void Function(Json, List<String>?) apply;
  @override
  State<_ToolboxBench> createState() => _BenchState();
}

class _BenchState extends State<_ToolboxBench> {
  final docs = <pdf.PdfDocument>[],
      images = <Uint8List>[],
      movies = <VideoPlayerController>[],
      sizes = <int>[];
  final crop = [10.0, 10.0, 90.0, 90.0];
  List<int> order = [];
  double split = .5;
  int from = 0, to = 0, page = 0;
  bool ready = false;
  String error = '';
  bool get active => mounted && widget.s.active;
  String get op => widget.op;
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  @override
  void dispose() {
    for (final d in docs) {
      unawaited(d.dispose());
    }
    for (final player in movies) {
      unawaited(player.dispose());
    }
    super.dispose();
  }

  Future<void> load() async {
    try {
      int total = 0;
      for (final file in widget.inputs) {
        if (!active) {
          return;
        }
        final r = await widget.s.call('stream', {
          'id': file['id'],
          'slot': file['slot'],
        });
        if (!active) {
          return;
        }
        final String path = r['path'],
            ext = file['name'].split('.').last.toLowerCase();
        sizes.add(r['size']);
        if (['mov', 'm4v', 'mp4', 'avi', 'mkv', 'webm'].contains(ext)) {
          if (!RegExp(r'^/api/v1/toolbox/file/[a-zA-Z0-9_-]{43}$')
              .hasMatch(path)) {
            throw const FormatException();
          }
          final api = widget.s.api;
          final player = VideoPlayerController.networkUrl(
            Uri.parse(api.origin + path),
            httpHeaders: {'Authorization': 'Bearer ${api.token}'},
          );
          movies.add(player);
          await player.initialize();
          if (!active) {
            return;
          }
          to = math.min(player.value.duration.inSeconds, 30);
          continue;
        }
        total += r['size'] as int;
        if (total > 36 << 20) {
          throw const ApiFailure(
            'Select up to 36 MiB of files for visual previews.',
          );
        }
        final b = await widget.s.api.toolboxBytes(path);
        if (!active) {
          return;
        }
        if (sha256.convert(b).toString() != file['sha']) {
          throw const ApiFailure('File verification failed.');
        }
        if (ext == 'pdf') {
          await pdf.pdfrxFlutterInitialize();
          if (!active) {
            return;
          }
          final doc = await pdf.PdfDocument.openData(
            b,
            sourceName: file['sha'],
          );
          if (!active) {
            await doc.dispose();
            return;
          }
          docs.add(doc);
        } else if (['png', 'jpg', 'jpeg', 'webp', 'bmp'].contains(ext)) {
          images.add(b);
        } else {
          throw const ApiFailure(
            'Select a compatible PDF, image or video for previews.',
          );
        }
      }
      if (!active) {
        return;
      }
      if ((['merge', 'pages'].contains(op) &&
              docs.length != widget.inputs.length) ||
          (op == 'crop' && images.isEmpty) ||
          (['poster', 'cut'].contains(op) && movies.isEmpty)) {
        throw const ApiFailure('Choose a compatible file for this tool.');
      }
      order = List.generate(
        op == 'pages'
            ? math.min(300, docs.first.pages.length)
            : widget.inputs.length,
        (i) => i,
      );
      setState(() => ready = true);
    } catch (e) {
      if (active) {
        setState(
          () => error = e is ApiFailure
              ? reason(e)
              : 'Preview unavailable for this file.',
        );
      }
    }
  }

  void apply(Json args, [List<String>? ids]) {
    if (!active) {
      return;
    }
    widget.apply(args, ids);
    Navigator.of(context).pop();
  }

  final undoOrder = <List<int>>[];
  void adjust(VoidCallback edit) {
    if (undoOrder.length == 32) {
      undoOrder.removeAt(0);
    }
    undoOrder.add([...order]);
    setState(edit);
  }

  void place(int i, int j) => adjust(() => order.insert(j, order.removeAt(i)));
  Widget pageOrder() => Column(
    children: [
      const Text('Drag to rearrange or choose Move from each page menu.'),
      Wrap(
        children: [
          TextButton.icon(
            icon: const Icon(Icons.undo),
            label: const Text('Undo'),
            onPressed: undoOrder.isEmpty
                ? null
                : () => setState(() => order = undoOrder.removeLast()),
          ),
          TextButton.icon(
            icon: const Icon(Icons.restart_alt),
            label: const Text('Reset order'),
            onPressed: () => adjust(
              () => order = List.generate(
                op == 'pages'
                    ? math.min(300, docs.first.pages.length)
                    : widget.inputs.length,
                (i) => i,
              ),
            ),
          ),
        ],
      ),
      if (op == 'pages' && docs.first.pages.length > 300)
        const Text(
          'Only the first 300 pages are shown. Use the page field to include later pages.',
        ),
      SizedBox(
        height: 320,
        child: ReorderableListView.builder(
          buildDefaultDragHandles: false,
          itemCount: order.length,
          onReorderItem: place,
          itemBuilder: (_, i) {
            final n = order[i],
                p = op == 'pages' ? docs.first.pages[n] : docs[n].pages.first;
            return ListTile(
              key: ValueKey(n),
              leading: SizedBox(
                width: 46,
                child: documentPage(p, imageOnly: true),
              ),
              title: Text(
                op == 'pages' ? 'Page ${n + 1}' : widget.inputs[n]['name'],
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  PopupMenuButton<String>(
                    tooltip: 'Move or remove',
                    onSelected: (v) {
                      if (v == 'remove') {
                        adjust(() => order.removeAt(i));
                      } else {
                        place(i, v == 'up' ? i - 1 : i + 1);
                      }
                    },
                    itemBuilder: (_) => [
                      if (i > 0)
                        const PopupMenuItem(
                          value: 'up',
                          child: Text('Move up'),
                        ),
                      if (i + 1 < order.length)
                        const PopupMenuItem(
                          value: 'down',
                          child: Text('Move down'),
                        ),
                      const PopupMenuItem(
                        value: 'remove',
                        child: Text('Remove'),
                      ),
                    ],
                  ),
                  ReorderableDragStartListener(
                    index: i,
                    child: const Padding(
                      padding: EdgeInsets.all(8),
                      child: Icon(Icons.drag_indicator),
                    ),
                  ),
                ],
              ),
            );
          },
        ),
      ),
      FilledButton(
        onPressed: order.isEmpty
            ? null
            : () => op == 'pages'
                  ? apply({'pages': order.map((n) => n + 1).join(',')})
                  : apply({}, [
                      for (final n in order) widget.inputs[n]['id'] as String,
                    ]),
        child: const Text('Use this order'),
      ),
    ],
  );
  Widget video(VideoPlayerController controller) => Column(
    children: [
      AspectRatio(
        aspectRatio: controller.value.aspectRatio,
        child: VideoPlayer(controller),
      ),
      VideoProgressIndicator(
        controller,
        allowScrubbing: true,
        padding: const EdgeInsets.symmetric(vertical: 14),
      ),
      ValueListenableBuilder<VideoPlayerValue>(
        valueListenable: controller,
        builder: (context, value, child) {
          final at = value.position.inSeconds;
          return Wrap(
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              IconButton(
                tooltip: value.isPlaying ? 'Pause' : 'Play',
                onPressed: value.isPlaying ? controller.pause : controller.play,
                icon: Icon(value.isPlaying ? Icons.pause : Icons.play_arrow),
              ),
              Text('${at}s / ${value.duration.inSeconds}s'),
              if (op == 'cut') ...[
                TextButton(
                  onPressed: () => setState(() => from = at),
                  child: const Text('Mark start'),
                ),
                TextButton(
                  onPressed: () => setState(() => to = at),
                  child: const Text('Mark end'),
                ),
              ],
              if (op == 'poster')
                TextButton(
                  onPressed: () => apply({'start': '$at'}),
                  child: const Text('Use this frame'),
                ),
            ],
          );
        },
      ),
    ],
  );
  @override
  Widget build(BuildContext context) {
    if (error.isNotEmpty) {
      return Text(error);
    }
    if (!ready) {
      return const LinearProgressIndicator();
    }
    if (['merge', 'pages'].contains(op)) {
      return pageOrder();
    }
    if (movies.isNotEmpty) {
      return Column(
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (final player in movies) Expanded(child: video(player)),
            ],
          ),
          if (op == 'cut') ...[
            Text(
              '${from}s – ${to}s · approx. ${_size(sizes[0] * math.max(0, to - from) / math.max(1, movies.first.value.duration.inSeconds))} at source bitrate',
            ),
            FilledButton(
              onPressed: from >= to || to - from > 7200
                  ? null
                  : () => apply({'start': '$from', 'duration': '${to - from}'}),
              child: const Text('Use clip'),
            ),
          ],
        ],
      );
    }
    if (docs.isNotEmpty) {
      return Column(
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (final doc in docs)
                Expanded(
                  child: page >= doc.pages.length
                      ? const Text('No page')
                      : KeyedSubtree(
                          key: ValueKey((doc, page)),
                          child: documentPage(doc.pages[page]),
                        ),
                ),
            ],
          ),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              IconButton(
                onPressed: page == 0 ? null : () => setState(() => page--),
                icon: const Icon(Icons.chevron_left),
                tooltip: 'Previous page',
              ),
              Text('Page ${page + 1}'),
              IconButton(
                onPressed: docs.every((d) => page + 1 >= d.pages.length)
                    ? null
                    : () => setState(() => page++),
                icon: const Icon(Icons.chevron_right),
                tooltip: 'Next page',
              ),
            ],
          ),
        ],
      );
    }
    final image = Image.memory(
      images.first,
      cacheWidth: 960,
      fit: BoxFit.contain,
      errorBuilder: (_, e, st) => const Text('Image unavailable'),
    );
    if (op == 'crop') {
      return Column(
        children: [
          Stack(
            children: [
              image,
              Positioned.fill(
                child: ClipRect(
                  child: LayoutBuilder(
                    builder: (_, c) => Stack(
                      children: [
                        Positioned(
                          left: c.maxWidth * crop[0] / 100,
                          top: c.maxHeight * crop[1] / 100,
                          width: c.maxWidth * (crop[2] - crop[0]) / 100,
                          height: c.maxHeight * (crop[3] - crop[1]) / 100,
                          child: DecoratedBox(
                            decoration: BoxDecoration(
                              border: Border.all(color: mint, width: 2),
                              boxShadow: const [
                                BoxShadow(
                                  color: Colors.black45,
                                  spreadRadius: 2048,
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ],
          ),
          for (int i = 0; i < 4; i++)
            Row(
              children: [
                SizedBox(
                  width: 70,
                  child: Text(['Left', 'Top', 'Right', 'Bottom'][i]),
                ),
                Expanded(
                  child: Slider(
                    value: crop[i],
                    min: i < 2 ? 0 : crop[i - 2] + 1,
                    max: i < 2 ? crop[i + 2] - 1 : 100,
                    onChanged: (x) =>
                        setState(() => crop[i] = x.roundToDouble()),
                  ),
                ),
                Text('${crop[i].round()}%'),
              ],
            ),
          FilledButton(
            onPressed: () => apply({
              'box': [
                crop[0],
                crop[1],
                crop[2] - crop[0],
                crop[3] - crop[1],
              ].map((v) => v.round()).join(','),
            }),
            child: const Text('Use crop'),
          ),
        ],
      );
    }
    return Column(
      children: [
        Stack(
          children: [
            image,
            Positioned.fill(
              child: ClipRect(
                clipper: _ImageSplit(split),
                child: ColoredBox(
                  color: Colors.black,
                  child: Image.memory(
                    images.last,
                    fit: BoxFit.contain,
                    cacheWidth: 960,
                  ),
                ),
              ),
            ),
          ],
        ),
        Text('Before ${_size(sizes.first)} · After ${_size(sizes.last)}'),
        Slider(value: split, onChanged: (x) => setState(() => split = x)),
      ],
    );
  }
}

class _ImageSplit extends CustomClipper<Rect> {
  _ImageSplit(this.value);
  final double value;
  @override
  Rect getClip(Size size) =>
      Rect.fromLTWH(0, 0, size.width * value, size.height);
  @override
  bool shouldReclip(_ImageSplit oldClipper) => value != oldClipper.value;
}

class _ClipEditor extends StatefulWidget {
  const _ClipEditor(this.session, this.file, this.poster, this.apply);
  final ModuleSession session;
  final Json file;
  final bool poster;
  final ValueChanged<Json> apply;
  @override
  State<_ClipEditor> createState() => _ClipState();
}

class _ClipState extends State<_ClipEditor> {
  VideoPlayerController? player;
  Uint8List? strip;
  List<int> peaks = [];
  int length = 0, start = 0, end = 0, progress = 0;
  bool loading = true, playing = false;
  String previewKey = '';
  String message = '', playError = '';
  final left = TextEditingController(), right = TextEditingController();
  bool get active => mounted && widget.session.active;
  @override
  void initState() {
    super.initState();
    unawaited(timeline());
    unawaited(playback());
  }

  @override
  void dispose() {
    if (loading && previewKey.isNotEmpty && widget.session.active) {
      unawaited(cancelPreview(widget.session, widget.file['id'], previewKey));
    }
    player?.removeListener(track);
    unawaited(player?.dispose());
    left.dispose();
    right.dispose();
    super.dispose();
  }

  void track() {
    final p = player;
    if (!active || p == null) {
      return;
    }
    final v = p.value;
    final at = v.position.inMilliseconds;
    if (v.hasError) {
      if (playError.isEmpty) {
        setState(() {
          playing = false;
          playError =
              'Playback unavailable. Use the timeline or enter seconds.';
        });
      }
      return;
    }
    if (playing && (at >= end * 1000 || v.isCompleted)) {
      playing = false;
      unawaited(p.pause());
    }
    if (progress != at) {
      setState(() => progress = at);
    }
  }

  void duration(double seconds) {
    if (length > 0 || seconds <= 0) {
      return;
    }
    length = math.min(86400, seconds.ceil());
    change(0, math.min(30, length));
  }

  void change(int a, int b) {
    if (playing) {
      playing = false;
      unawaited(player?.pause());
    }
    start = a;
    end = b;
    left.text = '$a';
    right.text = '$b';
  }

  static Future<void> cancelPreview(
    ModuleSession session,
    String id,
    String nonce,
  ) async {
    try {
      await session.call('timeline', {
        'id': id,
        'nonce': nonce,
        'cancel': true,
      });
    } catch (_) {}
  }

  Future<void> timeline() async {
    if (!active) {
      return;
    }
    setState(() {
      loading = true;
      message = '';
    });
    try {
      previewKey = requestKey();
      final res = await widget.session
          .call('timeline', {'id': widget.file['id'], 'nonce': previewKey})
          .timeout(const Duration(seconds: 32));
      if (!active) {
        return;
      }
      duration((res['seconds'] as num).toDouble());
      peaks = List<int>.from(res['peaks'] ?? []);
      strip = res['strip'] == '' ? null : base64Decode(res['strip']);
    } catch (e) {
      message = e is ApiFailure
          ? e.reason
          : 'Timeline unavailable. The time fields remain editable.';
    } finally {
      if (active) {
        setState(() => loading = false);
      }
    }
  }

  Future<void> playback() async {
    try {
      final token = await widget.session.call('stream', {
        'id': widget.file['id'],
        'slot': 'original',
      });
      if (!active) {
        return;
      }
      final String path = token['path'];
      if (!RegExp(r'^/api/v1/toolbox/file/[a-zA-Z0-9_-]{43}$').hasMatch(path)) {
        throw const FormatException();
      }
      final api = widget.session.api;
      final controller = player = VideoPlayerController.networkUrl(
        Uri.parse(api.origin + path),
        httpHeaders: {'Authorization': 'Bearer ${api.token}'},
      );
      await controller.initialize().timeout(const Duration(seconds: 14));
      if (!active) {
        return;
      }
      controller.addListener(track);
      setState(() => duration(controller.value.duration.inMilliseconds / 1000));
    } catch (_) {
      if (active) {
        setState(
          () => playError = 'This device cannot play the sample. The time fields remain editable.',
        );
      }
    }
  }

  Future<void> preview() async {
    final p = player;
    if (p == null) {
      return;
    }
    try {
      if (playing) {
        setState(() => playing = false);
        await p.pause();
        return;
      }
      await p.seekTo(Duration(seconds: start));
      if (!active) {
        return;
      }
      setState(() => playing = true);
      await p.play();
    } catch (_) {
      if (active) {
        setState(() {
          playing = false;
          playError = 'Playback failed. Keep editing with the time fields.';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = player;
    final hasPlayer = playError.isEmpty && p != null && p.value.isInitialized;
    final limit = length > 0 ? length : 86400;
    final valid =
        start >= 0 &&
        start < limit &&
        (widget.poster || end > start && end <= limit && end - start <= 7200);
    Widget seconds(bool first) => TextField(
      controller: first ? left : right,
      keyboardType: TextInputType.number,
      decoration: InputDecoration(labelText: first ? 'Start (s)' : 'End (s)'),
      onChanged: (text) => setState(() {
        if (playing) {
          playing = false;
          unawaited(player?.pause());
        }
        if (first) {
          start = int.tryParse(text) ?? -1;
        } else {
          end = int.tryParse(text) ?? -1;
        }
      }),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (hasPlayer &&
            toolboxGroup(widget.file['name'].toString().split('.').last) ==
                'video')
          AspectRatio(aspectRatio: p.value.aspectRatio, child: VideoPlayer(p)),
        if (loading) const LinearProgressIndicator(),
        if (message.isNotEmpty)
          TextButton.icon(
            onPressed: loading ? null : timeline,
            icon: const Icon(Icons.refresh),
            label: Text(message),
          ),
        if (playError.isNotEmpty) Text(playError),
        gap(10),
        if (length > 0) ...[
          Text('Sample · ${(progress / 1000).toStringAsFixed(1)} / ${length}s'),
          if (strip != null || peaks.isNotEmpty)
            Semantics(
              label:
                  'Timeline for $length seconds. Use the start and end fields to set the range.',
              child: GestureDetector(
                onTapDown: (details) {
                  final box = context.findRenderObject() as RenderBox?;
                  if (box == null || !hasPlayer) {
                    return;
                  }
                  final at =
                      (details.localPosition.dx /
                              box.size.width *
                              length *
                              1000)
                          .round()
                          .clamp(0, length * 1000);
                  unawaited(p.seekTo(Duration(milliseconds: at)));
                },
                child: CustomPaint(
                  foregroundPainter: _TimelinePaint(
                    peaks,
                    length,
                    progress,
                    start,
                    widget.poster ? start + 1 : end,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (strip != null)
                        Image.memory(
                          strip!,
                          height: 56,
                          fit: BoxFit.fill,
                          errorBuilder: (_, e, st) =>
                              const Text('Thumbnail unavailable'),
                        ),
                      if (peaks.isNotEmpty) const SizedBox(height: 70),
                    ],
                  ),
                ),
              ),
            ),
          if (widget.poster)
            Slider(
              value: start.clamp(0, math.max(0, length - 1)).toDouble(),
              max: math.max(1, length - 1).toDouble(),
              onChanged: (v) => setState(
                () => change(v.round(), math.min(length, v.round() + 1)),
              ),
            )
          else
            RangeSlider(
              values: RangeValues(
                start.clamp(0, limit - 1).toDouble(),
                end.clamp(start.clamp(0, limit - 1) + 1, limit).toDouble(),
              ),
              max: limit.toDouble(),
              divisions: limit,
              labels: RangeLabels('${start}s', '${end}s'),
              onChanged: (v) {
                if (v.end > v.start) {
                  setState(() => change(v.start.round(), v.end.round()));
                }
              },
            ),
        ],
        gap(8),
        Row(
          children: [
            Expanded(child: seconds(true)),
            if (!widget.poster) ...[
              const SizedBox(width: 8),
              Expanded(child: seconds(false)),
            ],
          ],
        ),
        if (!valid)
          const Text(
            'Enter whole seconds within the file. Maximum selection is two hours.',
          ),
        Wrap(
          children: [
            if (hasPlayer && !widget.poster)
              TextButton.icon(
                onPressed: valid ? preview : null,
                icon: Icon(playing ? Icons.pause : Icons.play_arrow),
                label: Text(playing ? 'Pause' : 'Play range'),
              ),
            if (hasPlayer)
              TextButton(
                onPressed: () => setState(() => change(progress ~/ 1000, end)),
                child: const Text('Mark start'),
              ),
            if (hasPlayer && !widget.poster)
              TextButton(
                onPressed: () =>
                    setState(() => change(start, (progress / 1000).ceil())),
                child: const Text('Mark end'),
              ),
            TextButton(
              onPressed: () => setState(() => change(0, math.min(30, limit))),
              child: const Text('Reset'),
            ),
          ],
        ),
        FilledButton(
          onPressed: !valid
              ? null
              : () => widget.apply({
                  'start': '$start',
                  if (!widget.poster) 'duration': '${end - start}',
                }),
          child: Text(widget.poster ? 'Use frame' : 'Use selected range'),
        ),
      ],
    );
  }
}

class _TimelinePaint extends CustomPainter {
  const _TimelinePaint(
    this.samples,
    this.length,
    this.progress,
    this.start,
    this.end,
  );
  final List<int> samples;
  final int length, progress, start, end;
  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width, h = size.height;
    final peak = samples.fold<int>(1, math.max);
    if (samples.isNotEmpty) {
      final bars = Paint()
        ..color = mint
        ..strokeWidth = math.max(1.0, w / samples.length - .4);
      for (final (i, p) in samples.indexed) {
        final x = (i + .5) * w / samples.length,
            y = h - 35,
            a = math.max(.6, p / peak * 31);
        canvas.drawLine(Offset(x, y - a), Offset(x, y + a), bars);
      }
    }
    canvas.clipRect(Offset.zero & size);
    final shade = Paint()..color = Colors.black.withValues(alpha: .55);
    final edge = Paint()
      ..color = Colors.amber
      ..strokeWidth = 2;
    final a = w * start / length, b = w * end / length;
    canvas.drawRect(Rect.fromLTRB(0, 0, a, h), shade);
    canvas.drawRect(Rect.fromLTRB(b, 0, w, h), shade);
    for (final x in [a, b]) {
      canvas.drawLine(Offset(x, 0), Offset(x, h), edge);
    }
    final x = w * progress / length / 1000;
    canvas.drawLine(Offset(x, 0), Offset(x, h), edge..color = Colors.white);
  }

  @override
  bool shouldRepaint(_TimelinePaint old) =>
      samples != old.samples ||
      progress != old.progress ||
      start != old.start ||
      end != old.end ||
      length != old.length;
}
