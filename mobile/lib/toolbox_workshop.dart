part of 'toolbox.dart';

class _ToolboxEmpty extends StatelessWidget {
  const _ToolboxEmpty();
  @override
  Widget build(BuildContext context) => ExcludeSemantics(
    child: SizedBox(
      width: 120,
      height: 76,
      child: Stack(
        alignment: Alignment.center,
        children: [
          for (final (i, icon) in [
            Icons.insert_drive_file_outlined,
            Icons.photo_outlined,
            Icons.graphic_eq,
          ].indexed)
            Transform.translate(
              offset: Offset((i - 1) * 32.0, i == 1 ? 0 : 7),
              child: Transform.rotate(
                angle: (i - 1) * .18,
                child: Container(
                  width: 44,
                  height: 56,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: Theme.of(context)
                        .colorScheme
                        .surfaceContainerHighest,
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(
                      color: Theme.of(context).colorScheme.outlineVariant,
                    ),
                  ),
                  child: Icon(
                    icon,
                    color: Theme.of(context).colorScheme.primary,
                  ),
                ),
              ),
            ),
        ],
      ),
    ),
  );
}

class ToolboxInbox {
  static const channel = MethodChannel('lifeos/toolbox-share');
  static final incoming = ValueNotifier<bool>(false);
  static VoidCallback? _show;
  static void bind(VoidCallback show) {
    if (!nativeSupports(NativeService.publicDownloads)) {
      return;
    }
    _show = show;
    channel.setMethodCallHandler((call) async {
      if (call.method == 'incoming') {
        await check();
      }
    });
  }

  static void unbind() {
    if (!nativeSupports(NativeService.publicDownloads)) {
      return;
    }
    channel.setMethodCallHandler(null);
    _show = null;
    incoming.value = false;
  }

  static Future<void> check() async {
    if (!nativeSupports(NativeService.publicDownloads)) {
      return;
    }
    try {
      incoming.value = await channel.invokeMethod<bool>('pending') == true;
      if (incoming.value) {
        _show?.call();
      }
    } catch (_) {}
  }
}

String toolboxGroup(String extension) => switch (extension.toLowerCase()) {
  'png' || 'jpg' || 'jpeg' || 'bmp' || 'tif' || 'tiff' || 'webp' => 'image',
  'mp3' || 'm4a' || 'flac' || 'opus' || 'wav' || 'aac' || 'ogg' => 'audio',
  'mp4' || 'avi' || 'mkv' || 'm4v' || 'mov' || 'webm' => 'video',
  'txt' ||
  'json' ||
  'md' ||
  'csv' ||
  'tsv' ||
  'xml' ||
  'log' ||
  'vtt' ||
  'ass' ||
  'srt' => 'text',
  _ => extension.toLowerCase(),
};

String toolboxProbe(String ext, List<int> bytes) {
  final head = latin1.decode(bytes.take(1024).toList());
  final ok = switch (ext) {
    'pdf' => head.contains('%PDF-'),
    'png' => head.startsWith('\x89PNG\r\n\x1a\n'),
    'jpg' || 'jpeg' => head.startsWith('\xff\xd8\xff'),
    'bmp' => head.startsWith('BM'),
    'webp' =>
      head.length >= 12 &&
          head.startsWith('RIFF') &&
          head.startsWith('WEBP', 8),
    'tif' || 'tiff' => head.startsWith('II*\x00') || head.startsWith('MM\x00*'),
    'mp4' || 'm4a' || 'mov' || 'm4v' =>
      head.length >= 12 &&
          ['ftyp', 'moov', 'mdat', 'wide'].contains(head.substring(4, 8)),
    'ogg' || 'opus' => head.startsWith('OggS'),
    'flac' => head.startsWith('fLaC') || head.startsWith('ID3'),
    'wav' || 'avi' => head.startsWith('RIFF') || head.startsWith('RF64'),
    'webm' || 'mkv' => head.startsWith('\x1a\x45\xdf\xa3'),
    'mp3' || 'aac' => head.startsWith('ID3') || head.startsWith('\xff'),
    'docx' || 'zip' || 'odt' => head.startsWith('PK'),
    _ => true,
  };
  return ok ? '' : 'File contents do not match .$ext';
}

// Read only bounded image headers. No pixel decoding, embedded GPS, user
// labels, camera names or other unrestricted values are used for paths.
({int width, int height})? toolboxPixelSize(List<int> b) {
  int u16(int i) => b[i] * 256 + b[i + 1];
  int u32(int i) => u16(i) * 65536 + u16(i + 2);
  int le(int i) => b[i] + 256 * b[i + 1] + 65536 * b[i + 2];
  int w = 0, h = 0;
  if (b.length >= 24 && b[0] == 137 && u32(12) == 0x49484452) {
    w = u32(16);
    h = u32(20);
  } else if (b.length >= 30 &&
      u32(0) == 0x52494646 &&
      u32(8) == 0x57454250 &&
      u32(12) == 0x56503858) {
    w = le(24) + 1;
    h = le(27) + 1;
  } else if (b.length >= 26 &&
      u16(0) == 0x424d &&
      b[14] >= 40 &&
      b[21] == 0 &&
      b[25] == 0) {
    w = le(18);
    h = le(22);
  } else if (b.length > 4 && u16(0) == 0xffd8) {
    int i = 2;
    while (i + 4 <= b.length && i < 131072 && b[i] == 255) {
      final segment = b[i + 1];
      if (segment == 255) {
        i++;
        continue;
      }
      if (segment == 0xda || segment == 0xd9) {
        break;
      }
      final size = u16(i + 2);
      if (size < 2 || i + 2 + size > b.length) {
        break;
      }
      if ([0xc0, 0xc1, 0xc2, 0xc3, 0xc9, 0xca].contains(segment) && size >= 8) {
        h = u16(i + 5);
        w = u16(i + 7);
        break;
      }
      i += 2 + size;
    }
  }
  if (w < 1 || h < 1 || w > 100000 || h > 100000) {
    return null;
  }
  return (width: w, height: h);
}

Future<String> _pixelGroup(_Original file, bool orientation) async {
  if (file.group != 'image') {
    return 'Other files';
  }
  final head = <int>[];
  await for (final part in file.file.readAsByteStream()) {
    head.addAll(part.take(131072 - head.length));
    final v = toolboxPixelSize(head);
    if (v != null) {
      if (!orientation) {
        return '${v.width}x${v.height}';
      }
      return v.width == v.height
          ? 'Square'
          : v.width > v.height
          ? 'Landscape'
          : 'Portrait';
    }
    if (head.length >= 131072) {
      break;
    }
  }
  return 'Unknown dimensions';
}

class _Original {
  _Original(this.file, this.bytes, this.warning, this.signed);
  final PlatformFile file;
  final int bytes;
  final String warning;
  final bool signed;
  String? digest;
  bool chosen = true;
  String get ext => file.name.split('.').last.toLowerCase();
  String get group => toolboxGroup(ext);
  String get name => file.name;
  Future<String> checksum() async =>
      digest ??= (await sha256.bind(file.readAsByteStream()).first).toString();
}

List<String> toolboxScanWarnings(List<String> names, {int? expected}) {
  final missing = toolboxMissingScans(names);
  final numbers = names
      .map(
        (n) =>
            int.tryParse(RegExp(r'(\d{1,9})\.[^.]+$').firstMatch(n)?[1] ?? ''),
      )
      .whereType<int>()
      .toList();
  final seen = <int>{}, duplicates = <int>{};
  for (final n in numbers) {
    if (!seen.add(n)) {
      duplicates.add(n);
    }
  }
  final absent =
      expected != null &&
          expected >= 1 &&
          expected <= 300 &&
          numbers.length == names.length &&
          numbers.every((n) => n >= 1 && n <= expected)
      ? [
          for (int n = 1; n <= expected; n++)
            if (!seen.contains(n)) n,
        ]
      : missing;
  return [
    if (expected != null && names.length != expected)
      'Expected $expected pages · ${names.length} selected',
    if (absent.isNotEmpty)
      'Possible missing pages · ${absent.take(12).join(', ')}${absent.length > 12 ? ' …' : ''}',
    if (duplicates.isNotEmpty)
      'Repeated page numbers · ${duplicates.take(12).join(', ')}',
    if (numbers.indexed.any((p) => p.$1 > 0 && numbers[p.$1 - 1] > p.$2))
      'The page numbers are out of order.',
    if (numbers.length != names.length)
      'Some files have no page number. Check the order manually.',
  ];
}

List<int> toolboxMissingScans(Iterable<String> names) {
  final numbers = names
      .map((n) => RegExp(r'(\d+)\.[^.]+$').firstMatch(n)?[1])
      .map((n) => int.tryParse(n ?? ''))
      .whereType<int>()
      .toSet();
  if (numbers.length < 2) {
    return [];
  }
  final low = numbers.reduce(math.min), high = numbers.reduce(math.max);
  return [
    for (var i = low + 1; i < high && i < low + 1000; i++)
      if (!numbers.contains(i)) i,
  ].take(10).toList();
}

Future<List<PlatformFile>> _expandInputs(List<PlatformFile> picked) async {
  if (!windowsClient) {
    return picked;
  }
  final results = <PlatformFile>[];
  var visited = 0;
  for (final file in picked) {
    final path = file.uri.toFilePath();
    if (!RegExp(r'^[A-Za-z]:[\\/]').hasMatch(path) ||
        path.substring(2).contains(':')) {
      throw const ApiFailure('Choose a local drive or folder.');
    }
    final type = await FileSystemEntity.type(path, followLinks: false);
    if (type == FileSystemEntityType.directory) {
      final children = <String>[];
      await for (final entry in Directory(
        path,
      ).list(recursive: true, followLinks: false)) {
        if (++visited > 3000) {
          throw const ApiFailure(
            'Too many subfolders. Choose a smaller folder.',
          );
        }
        if (entry is File) {
          children.add(entry.path);
          if (children.length + results.length > 300) {
            throw const ApiFailure('Choose up to 300 files at a time.');
          }
        }
      }
      final sorted = sortOriginals(children, {
        for (final child in children) child: child,
      });
      results.addAll(sorted.map(WindowsPlatformFile.fromPath));
    } else if (type != FileSystemEntityType.link) {
      results.add(file);
    }
  }
  return results;
}

Future<_Original> _inspectInput(PlatformFile file) async {
  final ext = file.name.split('.').last.toLowerCase();
  final limit = (ext == 'aax' ? 160 : 96) << 20;
  try {
    final bytes = await file.length() ?? 0;
    if (bytes < 1 || bytes > limit) {
      return _Original(
        file,
        bytes,
        'Select a nonempty file up to ${_size(limit)}.',
        false,
      )..chosen = false;
    }
    final head = await file.readAsByteStream().first;
    var issue = toolboxProbe(ext, head);
    var signature = false;
    if (ext == 'pdf' && issue.isEmpty) {
      var previous = '';
      await for (final chunk in file.readAsByteStream()) {
        final text = previous + latin1.decode(chunk);
        signature |= text.contains('/ByteRange');
        if (RegExp(r'/Encrypt\b').hasMatch(text)) {
          issue = 'Encrypted PDF. Choose an unlocked copy.';
          break;
        }
        previous = text.substring(math.max(0, text.length - 24));
      }
    }
    return _Original(file, bytes, issue, signature)..chosen = issue.isEmpty;
  } catch (_) {
    return _Original(
      file,
      0,
      'Cannot read. Check permission or reselect this file.',
      false,
    )..chosen = false;
  }
}

typedef _Decision = ({List<_Original> files, Json? tool});

Json _recipeStep(Json tool) => {
  'op': tool['key'],
  'args': <String, dynamic>{
    for (final p in rows(tool['params'])) p['key'] as String: p['value'],
  },
};

Json toolboxScanRecipe() => {
  'title': 'Prepare scanned documents',
  'pattern': 'Scan-{date}-{n}',
  'steps': <Json>[
    {'op': 'orient', 'args': <String, dynamic>{}},
    {
      'op': 'clean',
      'args': <String, dynamic>{'angle': '0'},
    },
    {
      'op': 'ocr',
      'args': <String, dynamic>{'lang': 'eng+ara'},
    },
    {'op': 'merge', 'args': <String, dynamic>{}},
    {
      'op': 'size_limit',
      'args': <String, dynamic>{
        'max': '10',
        'unit': 'MB',
        'quality': 'Balanced',
      },
    },
  ],
};

const _scanKey = 'scan_recipe';

extension _WorkshopEntry on _Work {
  Future<void> folder() async {
    final uri = await FilePicker.pickDirectory();
    if (uri != null && active) {
      await review([WindowsPlatformFile.fromPath(uri.toFilePath())]);
    }
  }

  Future<void> inbox() async {
    List<Object?> shared = [];
    ToolboxInbox.incoming.value = false;
    try {
      shared =
          await ToolboxInbox.channel.invokeListMethod<Object?>('open') ?? [];
      if (active && shared.isNotEmpty) {
        await review([
          for (final raw in shared)
            if (raw is Map)
              WindowsPlatformFile(
                name: raw['name'],
                uri: Uri.file(raw['path']),
              ),
        ]);
      }
    } finally {
      if (shared.isNotEmpty) {
        await ToolboxInbox.channel.invokeMethod<void>('release', [
          for (final raw in shared)
            if (raw is Map) raw['path'],
        ]);
      }
    }
  }

  Future<void> review(List<PlatformFile> picked) async {
    if (picked.isEmpty) {
      return;
    }
    if (picked.length > 300) {
      throw const ApiFailure('Select at most 300 files.');
    }
    final found = await _expandInputs(picked);
    if (found.isEmpty || found.length > 300) {
      throw const ApiFailure('Select 1 to 300 local files. Links are skipped.');
    }
    final inputs = <_Original>[];
    for (final file in found) {
      if (!active) {
        return;
      }
      status =
          'Checking files on this device · ${inputs.length + 1} / ${found.length}';
      draw();
      inputs.add(await _inspectInput(file));
    }
    if (!active || !mounted) {
      return;
    }
    status = '';
    final decision = await Navigator.of(context).push<_Decision>(
      MaterialPageRoute(
        fullscreenDialog: true,
        builder: (_) => _FileReview(inputs, tools, service, s),
      ),
    );
    if (!active || decision == null) {
      return;
    }
    final selected = decision.tool;
    if (selected != null) {
      leaveService();
      ids = [];
      tab = 1;
      preset = '';
      recipe = selected['key'] == _scanKey
          ? toolboxScanRecipe()
          : {
              ..._blank(),
              'title': selected['label'],
              'steps': <Json>[_recipeStep(selected)],
            };
    } else if (service == null) {
      tab = 1;
    }
    if (ids.length + decision.files.length > 300) {
      throw const ApiFailure(
        'Clear the existing selection before adding this batch.',
      );
    }
    int failed = 0;
    try {
      for (final item in decision.files) {
        if (!active || stopUpload) {
          break;
        }
        try {
          await upload(
            item.name,
            item.bytes,
            appFileParts(item.file),
            expected: item.digest,
          );
        } catch (e) {
          failed++;
          error = '$failed failed · ${item.name} · ${reason(e)}';
          if (e is ApiFailure && e.code == 413) {
            break;
          }
        }
      }
      if (stopUpload) {
        error = 'Upload stopped. Reselect the same files to resume partial transfers.';
      }
    } finally {
      stopUpload = false;
      if (active) {
        await load();
      }
    }
  }
}

class _FileReview extends StatefulWidget {
  const _FileReview(this.inputs, this.tools, this.initial, this.session);
  final List<_Original> inputs;
  final List<Json> tools;
  final Json? initial;
  final ModuleSession session;
  @override
  State<_FileReview> createState() => _ReviewState();
}

class _ReviewState extends State<_FileReview> {
  int index = 0;
  Json? selected;
  String query = '', message = '';
  bool busy = false, cancel = false;
  final duplicates = <_Original, int>{};
  List<_Original> get active => widget.inputs.where((f) => f.chosen).toList();
  _Original get current => widget.inputs[index];
  bool get alive => mounted && widget.session.active;
  @override
  void initState() {
    super.initState();
    selected = widget.initial;
  }

  Future<void> checksums() async {
    setState(() {
      busy = true;
      cancel = false;
      message = '';
      duplicates.clear();
    });
    try {
      final seen = <String, int>{};
      var next = 0;
      Future<void> worker() async {
        while (alive && !cancel && next < widget.inputs.length) {
          final i = next++, item = widget.inputs[i];
          if (item.warning.isNotEmpty) {
            continue;
          }
          setState(
            () => message =
                'Checking ${i + 1} / ${widget.inputs.length} on this device',
          );
          await item.checksum();
        }
      }

      await Future.wait([worker(), worker()]);
      for (final (i, item) in widget.inputs.indexed) {
        final sum = item.digest;
        if (sum == null || sum.isEmpty) {
          continue;
        }
        if (seen[sum] != null) {
          duplicates[item] = seen[sum]!;
        } else {
          seen[sum] = i + 1;
        }
      }
      message = cancel
          ? 'Check stopped.'
          : '${duplicates.length} exact duplicates. No files were removed.';
    } catch (_) {
      message = 'File changed or unreadable. Reselect it.';
    } finally {
      if (alive) {
        setState(() => busy = false);
      }
    }
  }

  bool accepts(Json tool, List<_Original> chosen) {
    final accepts = (tool['accept'] as String).split(' ');
    return chosen.isNotEmpty &&
        chosen.every(
          (f) =>
              accepts.contains('*') ||
              accepts.contains(f.ext) ||
              accepts.contains(f.group),
        );
  }

  Future<void> submit() async {
    final chosen = active;
    if (chosen.isEmpty) {
      return;
    }
    final signed = chosen.any((f) => f.signed);
    final warning = signed
        ? 'Existing PDF signature detected. Editing invalidates it. Originals remain unchanged. '
        : '';
    if (!await confirm(
          context,
          'Upload ${chosen.length} to the private server?',
          '${warning}The server stores originals until you delete them. Review the recipe before starting. Processing results expire after seven days.',
          proceed: 'Upload',
        ) ||
        !mounted ||
        !alive) {
      return;
    }
    Navigator.pop(context, (
      files: chosen,
      tool: identical(widget.initial, selected) ? null : selected,
    ));
  }

  Widget strip() => ListView.builder(
    itemCount: widget.inputs.length,
    itemBuilder: (_, i) {
      final file = widget.inputs[i];
      return ListTile(
        leading: Checkbox(
          value: file.chosen,
          onChanged: file.warning.isNotEmpty || busy
              ? null
              : (v) => setState(() {
                  file.chosen = v!;
                  selected = null;
                }),
        ),
        selected: i == index,
        selectedTileColor: mint.withValues(alpha: .10),
        onTap: () => setState(() => index = i),
        title: Text(file.name, maxLines: 2, overflow: TextOverflow.ellipsis),
        subtitle: Text(
          [
            _size(file.bytes),
            if (file.warning.isNotEmpty) file.warning,
            if (file.signed) 'Signed PDF',
            if (duplicates.containsKey(file))
              'Matches file ${duplicates[file]}',
          ].join(' · '),
        ),
      );
    },
  );

  @override
  Widget build(BuildContext context) {
    final chosen = active;
    final missing = toolboxMissingScans(chosen.map((f) => f.name));
    final options =
        <Json>[
              if (widget.tools.any((t) => t['key'] == 'size_limit'))
                {
                  'key': _scanKey,
                  'label': 'Prepare scanned documents',
                  'accept': 'image',
                },
              ...widget.tools,
            ]
            .where(
              (t) =>
                  accepts(t, chosen) &&
                  '${t['label']} ${t['key']}'.toLowerCase().contains(
                    query.toLowerCase(),
                  ),
            )
            .toList();
    const quick = [
      _scanKey,
      'size_limit',
      'merge',
      'pages',
      'ocr',
      'pdf_word',
      'resize',
      'cut',
      'audio',
      'image_pdf',
      'rotate',
      'zip',
    ];
    options.sort((a, b) {
      int ranking(Json t) =>
          quick.contains(t['key']) ? quick.indexOf(t['key']) : 100;
      return ranking(a).compareTo(ranking(b));
    });
    final key = selected?['key'];
    final requiresTwo =
        [
          'mux',
          'compare',
          'doc_diff',
          'merge',
          'join',
          'duplicates',
        ].contains(key) &&
        chosen.length < 2;
    final layout = NativeLayout.of(context, MediaQuery.sizeOf(context).width);
    final wide = layout.panes >= 3;
    final preview = _FileSample(
      current,
      widget.session,
      key: ObjectKey(current),
    );
    final controls = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('On this device', style: labelStyle),
        TextButton.icon(
          onPressed: busy ? () => setState(() => cancel = true) : checksums,
          icon: const Icon(Icons.fingerprint),
          label: Text(busy ? 'Stop checking' : 'Check duplicates & SHA-256'),
        ),
        if (current.digest != null)
          SelectableText(current.digest!, style: muted),
        if (windowsClient)
          TextButton.icon(
            onPressed: busy || chosen.isEmpty
                ? null
                : () => Navigator.of(context).push(
                    MaterialPageRoute<void>(
                      builder: (_) => _BatchCopies(chosen, widget.session),
                    ),
                  ),
            icon: const Icon(Icons.drive_file_rename_outline),
            label: const Text('Rename & organize copies'),
          ),
        if (message.isNotEmpty) Text(message),
        const Divider(height: 28),
        Text('Private server', style: labelStyle),
        Text(
          '${chosen.length} selected · ${_size(chosen.fold<int>(0, (sum, f) => sum + f.bytes))}',
        ),
        if (chosen.any((f) => f.signed))
          Text(
            'Signed PDF. Edits invalidate its signature.',
            style: TextStyle(color: coral),
          ),
        if (missing.isNotEmpty)
          Text(
            'Possible missing pages · ${missing.join(', ')}',
            style: TextStyle(color: coral),
          ),
        if (requiresTwo) const Text('Select at least two compatible files.'),
        if (key == _scanKey)
          const Text(
            'Auto-rotate → enhance → English + Arabic OCR → merge in order → below 10 MB when possible',
          ),
        if (key == 'size_limit')
          const Text(
            'Choose units and quality next. Image copies use JPEG on white. Audio becomes MP3 and video becomes MP4.',
          ),
        if (chosen.any((f) => f.group == 'pdf'))
          const Text(
            'Visible signatures are printed marks. Certificate signing is unavailable.',
          ),
        if (widget.tools.isEmpty) const Text('Reconnect to use server tools.'),
        if (widget.tools.isNotEmpty) ...[
          gap(12),
          TextField(
            decoration: const InputDecoration(
              labelText: 'More tools',
              prefixIcon: Icon(Icons.search),
            ),
            onChanged: (q) => setState(() => query = q),
          ),
          Wrap(
            spacing: 6,
            children: [
              for (final t in options.take(query.isEmpty ? 6 : 70))
                ChoiceChip(
                  selected: key == t['key'],
                  label: Text(t['label']),
                  onSelected: (checked) =>
                      setState(() => selected = checked ? t : null),
                ),
            ],
          ),
          if (selected != null) Text('Next · ${selected!['label']}'),
          FilledButton.icon(
            onPressed:
                busy ||
                    chosen.isEmpty ||
                    requiresTwo ||
                    (selected != null && !accepts(selected!, chosen))
                ? null
                : submit,
            icon: const Icon(Icons.cloud_upload_outlined),
            label: const Text('Review upload'),
          ),
        ],
      ],
    );
    return Scaffold(
      appBar: AppBar(title: const Text('File workshop')),
      body: SafeArea(
        child: wide
            ? Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(width: 255, child: strip()),
                  const VerticalDivider(),
                  Expanded(
                    child: SingleChildScrollView(
                      padding: const EdgeInsets.all(20),
                      child: preview,
                    ),
                  ),
                  SizedBox(
                    width: 314,
                    child: SingleChildScrollView(
                      padding: const EdgeInsets.all(14),
                      child: controls,
                    ),
                  ),
                ],
              )
            : ListView(
                padding: const EdgeInsets.all(14),
                children: [
                  preview,
                  if (widget.inputs.length > 1)
                    SizedBox(height: 182, child: strip()),
                  gap(16),
                  controls,
                ],
              ),
      ),
    );
  }
}

class _FileSample extends StatefulWidget {
  const _FileSample(this.file, this.session, {super.key});
  final _Original file;
  final ModuleSession session;
  @override
  State<_FileSample> createState() => _SampleState();
}

typedef _Transform = ({
  int turns,
  int edge,
  double x,
  double right,
  double y,
  double bottom,
});
const _initialEdit = (
  turns: 0,
  edge: 5000,
  x: 0.0,
  right: 1.0,
  y: 0.0,
  bottom: 1.0,
);

Uint8List _renderImage((Uint8List, _Transform) request) {
  final (bytes, edit) = request;
  final decoder = im.findDecoderForData(bytes)!;
  final header = decoder.startDecode(bytes)!;
  if (header.width * header.height > 16000000 || header.numFrames > 1) {
    throw const FormatException();
  }
  var value = im.bakeOrientation(decoder.decode(bytes)!);
  if (edit.turns != 0) {
    value = im.copyRotate(value, angle: edit.turns * 90);
  }
  value = im.copyCrop(
    value,
    x: (value.width * edit.x).floor(),
    y: (value.height * edit.y).floor(),
    width: math.max(1, (value.width * (edit.right - edit.x)).floor()),
    height: math.max(1, (value.height * (edit.bottom - edit.y)).floor()),
  );
  if (math.max(value.width, value.height) > edit.edge) {
    value = im.copyResize(
      value,
      width: value.width >= value.height ? edit.edge : null,
      height: value.width < value.height ? edit.edge : null,
      interpolation: im.Interpolation.average,
    );
  }
  final encoded = im.encodePng(value);
  final check = im.PngDecoder().startDecode(encoded);
  if (check?.width != value.width || check?.height != value.height) {
    throw const FormatException();
  }
  return encoded;
}

class _SampleState extends State<_FileSample> {
  String detail = '', error = '';
  Uint8List? bytes;
  pdf.PdfDocument? document;
  VideoPlayerController? player;
  bool busy = false;
  final history = <_Transform>[];
  _Transform edit = _initialEdit;
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  @override
  void dispose() {
    unawaited(document?.dispose());
    unawaited(player?.dispose());
    super.dispose();
  }

  bool get active => mounted && widget.session.active;
  Future<void> load() async {
    final f = widget.file;
    if (f.warning.isNotEmpty) {
      return;
    }
    try {
      if (f.ext == 'pdf' && f.file.uri.scheme == 'file') {
        await pdf.pdfrxFlutterInitialize();
        if (!active) {
          return;
        }
        final doc = await pdf.PdfDocument.openFile(f.file.uri.toFilePath());
        if (!active) {
          await doc.dispose();
          return;
        }
        document = doc;
        detail = '${doc.pages.length} pages · first-page sample';
      } else if (['audio', 'video'].contains(f.group) &&
          f.file.uri.scheme == 'file') {
        final v = player = VideoPlayerController.file(File.fromUri(f.file.uri));
        await v.initialize().timeout(const Duration(seconds: 12));
        if (!active) {
          return;
        }
        detail =
            "${f.group.toUpperCase()} · ${v.value.duration.toString().split('.').first}";
        if (f.group == 'video') {
          detail +=
              " · ${v.value.size.width.round()} × ${v.value.size.height.round()}";
        }
      } else if (f.group == 'image' && f.bytes <= 16 << 20) {
        final data = await f.file.readAsBytes();
        if (!active) {
          return;
        }
        final buffer = await ui.ImmutableBuffer.fromUint8List(data);
        try {
          final header = await ui.ImageDescriptor.encoded(buffer);
          try {
            detail = '${header.width} × ${header.height} · sample';
            if (header.width * header.height > 16000000) {
              throw const FormatException();
            }
          } finally {
            header.dispose();
          }
        } finally {
          buffer.dispose();
        }
        bytes = data;
      } else {
        detail = '${f.group.toUpperCase()} · ${_size(f.bytes)}';
      }
    } catch (_) {
      error = 'Preview unavailable. Check the format and access, or choose a smaller file.';
    }
    if (active) {
      setState(() {});
    }
  }

  void update({
    int? turns,
    int? edge,
    RangeValues? x,
    RangeValues? y,
    bool record = false,
  }) {
    if (record) {
      history.add(edit);
    }
    if (history.length > 32) {
      history.removeAt(0);
    }
    setState(
      () => edit = (
        turns: turns ?? edit.turns,
        edge: edge ?? edit.edge,
        x: x?.start ?? edit.x,
        right: x?.end ?? edit.right,
        y: y?.start ?? edit.y,
        bottom: y?.end ?? edit.bottom,
      ),
    );
  }

  Future<void> save() async {
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final png = await compute(_renderImage, (bytes!, edit));
      if (!active) {
        return;
      }
      final name = 'edited-${widget.file.name.split('.').first}.png';
      final where = await _saveToolbox(fileName: name, bytes: png);
      if (active && where != null) {
        error = 'Copy saved · ${_size(png.length)}';
      }
    } catch (_) {
      error =
          'Could not save the copy. Check space, access and image dimensions.';
    } finally {
      if (active) {
        setState(() => busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final file = widget.file;
    final doc = document;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          file.name,
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
          style: Theme.of(context).textTheme.titleLarge,
        ),
        Text(
          [
            _size(file.bytes),
            if (detail.isNotEmpty) detail,
            if (file.warning.isNotEmpty) file.warning,
          ].join(' · '),
        ),
        if (error.isNotEmpty) Text(error),
        gap(10),
        if (player?.value.isInitialized == true && error.isEmpty) ...[
          if (file.group == 'video')
            AspectRatio(
              aspectRatio: player!.value.aspectRatio,
              child: VideoPlayer(player!),
            ),
          VideoProgressIndicator(
            player!,
            allowScrubbing: true,
            padding: const EdgeInsets.symmetric(vertical: 14),
          ),
          ValueListenableBuilder<VideoPlayerValue>(
            valueListenable: player!,
            builder: (_, v, child) => TextButton.icon(
              icon: Icon(v.isPlaying ? Icons.pause : Icons.play_arrow),
              onPressed: v.isPlaying ? player!.pause : player!.play,
              label: Text(v.isPlaying ? 'Pause' : 'Play local file'),
            ),
          ),
        ],
        if (doc != null && doc.pages.isNotEmpty)
          documentPage(doc.pages.first, imageOnly: true)
        else if (bytes != null) ...[
          Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 380),
              child: Stack(
                children: [
                  RotatedBox(
                    quarterTurns: edit.turns,
                    child: Image.memory(
                      bytes!,
                      cacheWidth: 960,
                      fit: BoxFit.contain,
                    ),
                  ),
                  Positioned.fill(
                    child: LayoutBuilder(
                      builder: (_, c) => ClipRect(
                        child: Stack(
                          children: [
                            Positioned(
                              left: c.maxWidth * edit.x,
                              top: c.maxHeight * edit.y,
                              width: c.maxWidth * (edit.right - edit.x),
                              height: c.maxHeight * (edit.bottom - edit.y),
                              child: DecoratedBox(
                                decoration: BoxDecoration(
                                  border: Border.all(color: mint, width: 2),
                                  boxShadow: const [
                                    BoxShadow(
                                      color: Colors.black45,
                                      spreadRadius: 1000,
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
            ),
          ),
          for (final horizontal in [true, false])
            Row(
              children: [
                Text(horizontal ? 'Width' : 'Height'),
                Expanded(
                  child: RangeSlider(
                    values: horizontal
                        ? RangeValues(edit.x, edit.right)
                        : RangeValues(edit.y, edit.bottom),
                    divisions: 100,
                    onChangeStart: (_) => history.add(edit),
                    onChanged: busy
                        ? null
                        : (v) {
                            if (v.end - v.start >= .01) {
                              update(
                                x: horizontal ? v : null,
                                y: horizontal ? null : v,
                              );
                            }
                          },
                  ),
                ),
              ],
            ),
          Row(
            children: [
              Text('≤ ${edit.edge} px'),
              Expanded(
                child: Slider(
                  value: edit.edge.toDouble(),
                  min: 100,
                  max: 5000,
                  divisions: 49,
                  onChangeStart: (_) => history.add(edit),
                  onChanged: busy ? null : (v) => update(edge: v.round()),
                ),
              ),
            ],
          ),
          Wrap(
            children: [
              IconButton(
                tooltip: 'Rotate',
                onPressed: busy
                    ? null
                    : () => update(turns: (edit.turns + 1) % 4, record: true),
                icon: const Icon(Icons.rotate_right),
              ),
              IconButton(
                tooltip: 'Undo',
                onPressed: busy || history.isEmpty
                    ? null
                    : () => setState(() => edit = history.removeLast()),
                icon: const Icon(Icons.undo),
              ),
              IconButton(
                tooltip: 'Reset',
                onPressed: busy
                    ? null
                    : () => setState(() {
                        edit = _initialEdit;
                        history.clear();
                      }),
                icon: const Icon(Icons.restart_alt),
              ),
              FilledButton.tonalIcon(
                onPressed: busy ? null : save,
                icon: const Icon(Icons.save_alt),
                label: const Text('Save PNG copy'),
              ),
            ],
          ),
          const Text(
            'Image edits stay on this device. Upload uses the original.',
          ),
        ] else if (file.warning.isEmpty)
          const Icon(Icons.insert_drive_file_outlined, size: 82),
      ],
    );
  }
}

class _BatchCopies extends StatefulWidget {
  const _BatchCopies(this.inputs, this.session);
  final List<_Original> inputs;
  final ModuleSession session;
  @override
  State<_BatchCopies> createState() => _BatchCopyState();
}

class _BatchCopyState extends State<_BatchCopies> {
  String group = 'Type', prefix = '', message = '';
  bool busy = false, cancel = false;
  Directory? folder;
  final plan = <(_Original, File, bool)>[];
  bool get active => mounted && widget.session.active;
  Future<void> preview() async {
    final root = await FilePicker.pickDirectory();
    if (root == null || !active) {
      return;
    }
    setState(() {
      busy = true;
      plan.clear();
      message = '';
      folder = Directory(root.toFilePath());
    });
    try {
      final reserved = <String>{};
      for (final (i, f) in widget.inputs.indexed) {
        if (!active) {
          return;
        }
        final date = group == 'Modified'
            ? (await File(
                f.file.uri.toFilePath(),
              ).lastModified()).toIso8601String().substring(0, 10)
            : '';
        final sub = switch (group) {
          'Type' =>
            f.group.replaceAll(RegExp('[^a-zA-Z0-9]'), '').padRight(1, '_'),
          'Image dimensions' ||
          'Image shape' => await _pixelGroup(f, group == 'Image shape'),
          'File size' =>
            f.bytes < (1 << 20)
                ? 'Under 1 MiB'
                : f.bytes < (10 << 20)
                ? '1 to 10 MiB'
                : '10 MiB and over',
          _ => date,
        };
        final clean = localCopyName(f.name, false);
        final stem = prefix.trim().replaceAll(RegExp(r'[^a-zA-Z0-9 _-]'), '_');
        final name = stem.isEmpty
            ? clean.substring(0, clean.length - 4)
            : '$stem-${(i + 1).toString().padLeft(3, "0")}.${f.ext.replaceAll(RegExp("[^a-zA-Z0-9]"), "_")}';
        final output = File('${folder!.path}/$sub/$name');
        final collision =
            name == '.' ||
            name == '..' ||
            name.endsWith('.') ||
            RegExp(
              r'^(con|prn|aux|nul|com\d|lpt\d)(\.|$)',
              caseSensitive: false,
            ).hasMatch(name) ||
            !reserved.add(output.path.toLowerCase()) ||
            await FileSystemEntity.type(output.path, followLinks: false) !=
                FileSystemEntityType.notFound;
        plan.add((f, output, collision));
      }
    } catch (_) {
      plan.clear();
      message = 'Check access to the source files and destination.';
    } finally {
      if (active) {
        setState(() => busy = false);
      }
    }
  }

  Future<void> apply() async {
    setState(() {
      busy = true;
      cancel = false;
    });
    var done = 0, failed = 0;
    for (final (source, target, skip) in plan) {
      if (cancel || !active) {
        break;
      }
      if (skip) {
        continue;
      }
      setState(() => message = 'Copying ${done + 1} · ${source.name}');
      Directory? temp;
      try {
        await target.parent.create(recursive: true);
        if (await FileSystemEntity.type(
              target.parent.path,
              followLinks: false,
            ) !=
            FileSystemEntityType.directory) {
          throw const FormatException();
        }
        temp = await target.parent.createTemp('.workshop-');
        final partial = File('${temp.path}/copy');
        final hash = await source.checksum();
        await _writeStagedBytes(partial, source.file.readAsByteStream());
        if (await partial.length() != source.bytes ||
            (await sha256.bind(partial.openRead()).first).toString() != hash) {
          throw const FormatException();
        }
        if (cancel || !active) {
          break;
        }
        await target.create(exclusive: true);
        try {
          await partial.rename(target.path);
        } catch (_) {
          if (await target.length() == 0) {
            await target.delete();
          }
          rethrow;
        }
        done++;
      } catch (_) {
        failed++;
      } finally {
        try {
          await temp?.delete(recursive: true);
        } catch (_) {}
      }
    }
    if (active) {
      setState(() {
        busy = false;
        message =
            '$done copies saved · $failed failed · ${plan.length - done - failed} skipped. Check access and available space.';
        plan.clear();
      });
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Organize copies')),
    body: ListView(
      padding: const EdgeInsets.all(18),
      children: [
        const Text(
          'Originals stay in place. Existing destinations and name collisions are skipped.',
        ),
        TextField(
          enabled: !busy,
          decoration: const InputDecoration(
            labelText: 'Optional prefix for numbered copies',
          ),
          onChanged: (v) => setState(() {
            prefix = v;
            plan.clear();
          }),
        ),
        Wrap(
          spacing: 6,
          children: [
            for (final g in [
              'Type',
              'Modified',
              'File size',
              'Image dimensions',
              'Image shape',
              'Flat',
            ])
              ChoiceChip(
                label: Text(g),
                selected: g == group,
                onSelected: busy
                    ? null
                    : (_) => setState(() {
                        group = g;
                        plan.clear();
                      }),
              ),
          ],
        ),
        if (group.startsWith('Image'))
          const Text(
            'Uses stored pixel dimensions for PNG, JPEG, BMP or extended WebP. Camera rotation is ignored. Other images go into Unknown dimensions.',
          ),
        TextButton(
          onPressed: busy ? null : preview,
          child: const Text('Choose destination & preview'),
        ),
        if (message.isNotEmpty) Text(message),
        if (Platform.isWindows && !busy && folder != null)
          TextButton.icon(
            onPressed: () => links.launchUrl(folder!.uri),
            icon: const Icon(Icons.folder_open),
            label: const Text('Open folder'),
          ),
        if (plan.isNotEmpty)
          FilledButton(
            onPressed: busy ? () => setState(() => cancel = true) : apply,
            child: Text(busy ? 'Stop after this file' : 'Save copies'),
          ),
        for (final (source, target, skip) in plan)
          ListTile(
            title: Text(source.name),
            subtitle: Text('${skip ? "Skip · " : ""}${target.path}'),
          ),
      ],
    ),
  );
}

Future<void> _writeStagedBytes(File target, Stream<List<int>> chunks) async {
  final sink = target.openWrite();
  try {
    await sink.addStream(chunks);
  } finally {
    await sink.close();
  }
}

// Reserve a new name even if another export finishes after the preview.
Future<File> toolboxWriteCopy(
  Directory folder,
  String requested,
  Uint8List bytes,
) async {
  if (await FileSystemEntity.type(folder.path, followLinks: false) !=
      FileSystemEntityType.directory) {
    throw const ApiFailure(
      'Choose a writable directory. Links cannot be used as destinations.',
    );
  }
  final clean = localCopyName(localCopyName(requested, false), true);
  if (clean.endsWith('.') ||
      RegExp(
        r'^(con|prn|aux|nul|com\d|lpt\d)(\.|$)',
        caseSensitive: false,
      ).hasMatch(clean)) {
    throw const ApiFailure('Choose a file name supported by Windows.');
  }
  final dot = clean.lastIndexOf('.');
  final stem = dot > 0 ? clean.substring(0, dot) : clean;
  final extension = dot > 0 ? clean.substring(dot) : '';
  final scratch = await folder.createTemp('.toolbox-');
  try {
    final staging = File('${scratch.path}/new');
    final expected = sha256.convert(bytes).toString();
    await _writeStagedBytes(staging, _toolboxChunks(bytes));
    if (await staging.length() != bytes.length ||
        (await sha256.bind(staging.openRead()).first).toString() != expected) {
      throw const ApiFailure(
        'Copy verification failed. Check free space and try again.',
      );
    }
    for (int i = 0; i < 1000; i++) {
      final candidate = File(
        '${folder.path}/$stem${i == 0 ? '' : ' ($i)'}$extension',
      );
      try {
        await candidate.create(exclusive: true);
      } on FileSystemException {
        if (await FileSystemEntity.type(candidate.path, followLinks: false) ==
            FileSystemEntityType.notFound) {
          rethrow;
        }
        continue;
      }
      try {
        return await staging.rename(candidate.path);
      } catch (_) {
        if (await FileSystemEntity.type(candidate.path, followLinks: false) ==
                FileSystemEntityType.file &&
            await candidate.length() == 0) {
          await candidate.delete();
        }
        rethrow;
      }
    }
    throw const ApiFailure(
      'Choose a different destination. Too many copies have this name.',
    );
  } finally {
    try {
      await scratch.delete(recursive: true);
    } catch (_) {}
  }
}

Stream<Uint8List> _toolboxChunks(Uint8List bytes) async* {
  for (var offset = 0; offset < bytes.length; offset += 256 * 1024) {
    yield Uint8List.sublistView(
      bytes,
      offset,
      math.min(offset + 256 * 1024, bytes.length),
    );
  }
}

Future<Uri?> _saveToolbox({
  required String fileName,
  required Uint8List bytes,
}) async {
  try {
    if (Platform.isWindows) {
      final folder = await FilePicker.pickDirectory(
        dialogTitle: 'Save a new copy of $fileName',
      );
      if (folder == null) {
        return null;
      }
      return (await toolboxWriteCopy(
        Directory.fromUri(folder),
        fileName,
        bytes,
      )).uri;
    }
    if (FilePicker.supportsSaveFileFromStream) {
      return await FilePicker.saveFileFromStream(
        fileName: fileName,
        data: _toolboxChunks(bytes),
      );
    }
    return await FilePicker.saveFile(fileName: fileName, bytes: bytes);
  } on FileSystemException catch (e) {
    throw ApiFailure(switch (e.osError?.errorCode) {
      28 || 112 => 'Not enough free space. Choose another drive or clear space before retrying.',
      5 || 13 => 'Save permission lost. Choose the folder again or select a writable folder.',
      _ => 'Cannot write here. Check the drive and choose another folder.',
    });
  }
}
