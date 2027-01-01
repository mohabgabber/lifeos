import 'dart:async';
import 'dart:io';

import 'package:url_launcher/url_launcher.dart' as links;

import 'package:windows_file_picker/windows_file_picker.dart'
    show WindowsPlatformFile;
import 'package:image/image.dart' as im;

import 'dart:ui' as ui;

import 'package:flutter/rendering.dart' show RenderRepaintBoundary;
import 'package:qr_flutter/qr_flutter.dart';
import 'package:video_player/video_player.dart';

import 'dart:convert';
import 'dart:math' as math;

import 'app_material.dart';
import 'native_controls.dart';

import 'package:flutter/gestures.dart' show DragStartBehavior;
import 'package:pdfrx/pdfrx.dart' as pdf;
import 'package:flutter/services.dart'
    show MethodChannel, PlatformException, Clipboard, ClipboardData;
import 'package:flutter/foundation.dart' show compute;

import 'dart:typed_data' show Uint8List, Uint32List;

import 'package:crypto/crypto.dart';
import 'package:file_picker/file_picker.dart';
import 'package:timezone/timezone.dart' as tz;
import 'package:timezone/data/latest.dart' as zones;

import 'api.dart';
import 'section_list.dart';
import 'main.dart'
    show
        appDock,
        empty,
        workspacePage,
        appUpdate,
        appActions,
        muted,
        labelStyle,
        mint,
        coral,
        reason,
        gap,
        rows,
        input,
        pick,
        options,
        confirm;
import 'private_module.dart';
import 'music.dart' show privateSheet, appFileParts, documentPage;
part 'toolbox_bench.dart';
part 'toolbox_pdf.dart';
part 'toolbox_calc.dart';
part 'toolbox_local.dart';
part 'toolbox_workshop.dart';

class ToolboxScreen extends StatelessWidget {
  const ToolboxScreen({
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
  Widget build(BuildContext context) => PrivateModule(
    api: api,
    name: 'toolbox',
    title: 'Toolbox',
    exit: exit,
    logout: logout,
    clear: clear,
    builder: (s) => _Desk(s),
  );
}

class _Desk extends StatefulWidget {
  const _Desk(this.s);
  final ModuleSession s;
  @override
  State<_Desk> createState() => _Work();
}

String _size(num n) => n < 1024
    ? '$n B'
    : n < 1048576
    ? '${(n / 1024).toStringAsFixed(1)} KiB'
    : '${(n / 1048576).toStringAsFixed(1)} MiB';
Json _blank() => {
  'title': 'My recipe',
  'pattern': '{name}-{n}',
  'steps': <Json>[],
};

// Compare each digit run by length and then value so scans like 2 and
// 10 are ordered numerically. Preserve the user's order for equal names.
List<String> sortOriginals(List<String> ids, Map<String, String> names) {
  final digits = RegExp(r'[0-9]+');
  String key(String name) => name.toLowerCase().replaceAllMapped(digits, (m) {
    final n = m[0]!.replaceFirst(RegExp(r'^0+(?=\d)'), '');
    return '${n.length.toString().padLeft(4, '0')}$n';
  });
  final keys = {for (final id in ids) id: key(names[id] ?? '')};
  final indices = ids.indexed.toList()
    ..sort((a, b) {
      final order = keys[a.$2]!.compareTo(keys[b.$2]!);
      return order != 0 ? order : a.$1.compareTo(b.$1);
    });
  return [for (final pair in indices) pair.$2];
}

bool toolboxSavedPart(Json transfer, int offset, int length, String hash) {
  final saved = transfer['savedParts'];
  final index = offset ~/ 1048576;
  return saved is List &&
      index < saved.length &&
      saved[index] == hash &&
      offset + length <= transfer['received'];
}

class _Work extends State<_Desk> {
  ModuleSession get s => widget.s;
  bool get active => mounted && s.active;
  int tab = 0;
  Json? service, stored;
  int resetSearch = 0;
  String query = '', qrText = '';
  final _openGroups = <String>{'Documents'};
  bool qr = false;
  final qrImage = GlobalKey();

  void leaveService() {
    if (stored != null) {
      recipe = stored!;
      stored = null;
      plan = {};
    }
    service = null;
    qr = false;
    qrText = '';
  }

  Future<void> saveQr() async {
    final box =
        qrImage.currentContext?.findRenderObject() as RenderRepaintBoundary?;
    if (box == null) {
      return;
    }
    final image = await box.toImage(pixelRatio: 4);
    try {
      final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
      if (active && bytes != null) {
        await _saveToolbox(
          fileName: 'QR.png',
          bytes: bytes.buffer.asUint8List(),
        );
      }
    } finally {
      image.dispose();
    }
  }

  Widget tile(IconData icon, String title, String group, VoidCallback action) =>
      SizedBox(
        width: 155,
        child: Card(
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: busy ? null : action,
            child: Container(
              constraints: const BoxConstraints(minHeight: 143),
              padding: const EdgeInsets.all(15),
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: [mint.withValues(alpha: .09), Colors.transparent],
                ),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Icon(icon, color: mint),
                  gap(14),
                  Text(
                    title,
                    style: const TextStyle(fontWeight: FontWeight.w600),
                  ),
                  gap(5),
                  Text(group, style: labelStyle),
                ],
              ),
            ),
          ),
        ),
      );

  List<Widget> services() {
    if (service != null || qr) {
      return [
        Align(
          alignment: Alignment.centerLeft,
          child: TextButton.icon(
            onPressed: busy
                ? null
                : () {
                    leaveService();
                    draw();
                  },
            icon: const Icon(Icons.apps),
            label: const Text('All services'),
          ),
        ),
        if (qr) ...[
          TextField(
            maxLength: 480,
            maxLines: 3,
            decoration: const InputDecoration(labelText: 'Text or link'),
            onChanged: (v) => setState(() => qrText = v),
          ),
          if (qrText.trim().isNotEmpty) ...[
            Center(
              child: RepaintBoundary(
                key: qrImage,
                child: QrImageView(
                  data: qrText,
                  size: 235,
                  padding: const EdgeInsets.all(18),
                  backgroundColor: Colors.white,
                ),
              ),
            ),
            gap(14),
            button('Save PNG', Icons.download_outlined, saveQr),
          ],
        ] else ...[
          Text(
            service!['label'],
            style: Theme.of(context).textTheme.titleLarge,
          ),
          gap(8),
          Text(
            service!['accept'] == '*'
                ? 'Any file'
                : (service!['accept'] as String).toUpperCase().replaceAll(
                    ' ',
                    ' · ',
                  ),
          ),
          if (service!['key'] == 'cutout') ...[
            const Text(
              'Remove the solid background around a subject. The top-left pixel sets the colour.',
            ),
            Slider(
              min: 0,
              max: 150,
              divisions: 150,
              label: 'Tolerance ${localTolerance.round()}',
              value: localTolerance,
              onChanged: (n) => setState(() => localTolerance = n),
            ),
            button(
              'Choose image and save PNG on this device',
              Icons.phonelink_outlined,
              localCutout,
            ),
          ],
          if (service!['key'] == 'document')
            const Text(
              'Original keeps DOCX and ODT layout and images. A4 and Letter reflow text only.',
            ),
          gap(12),
          ...originals(),
          gap(16),
          ...builder(),
        ],
      ];
    }
    final words = query
        .toLowerCase()
        .split(RegExp(r'[\s.,]+'))
        .where((w) => w.isNotEmpty && w != 'to');
    bool matches(List<dynamic> fields) =>
        words.every(fields.join(' ').toLowerCase().contains);
    final availableRecipes = items.where(
      (r) =>
          r['kind'] == 'recipe' &&
          matches([
            r['data']['title'],
            'saved recipe',
            ...rows(r['data']['steps']).map((v) => v['op']),
          ]),
    );
    final shortcuts = tools.where((t) {
      final accept = t['accept'] as String;
      return matches([
        t['label'],
        t['group'],
        accept,
        t['key'],
        t['ext'],
        if (accept.contains('image')) 'jpg jpeg png webp tif tiff bmp',
        if (accept.contains('audio')) 'mp3 wav flac ogg aac m4a opus',
        if (accept.contains('video')) 'mp4 mkv avi mov webm m4v',
        for (final p in rows(t['params']))
          if (p['key'] == 'format') p['options'],
      ]);
    });
    final groups = <String, List<Widget>>{};
    void addTile(String category, Widget card) =>
        groups.putIfAbsent(category, () => []).add(card);
    IconData categoryIcon(String category) => switch (category) {
      'Documents' => Icons.description_outlined,
      'Images' => Icons.image_outlined,
      'PDFs' => Icons.picture_as_pdf_outlined,
      'Scans & OCR' => Icons.document_scanner_outlined,
      'Audio & video' => Icons.movie_outlined,
      'Text & data' => Icons.table_chart_outlined,
      'QR codes' => Icons.qr_code,
      'Saved recipes' => Icons.layers_outlined,
      _ => Icons.file_copy_outlined,
    };
    final recent = <String>{};
    for (final j in jobs) {
      final Json recentRecipe = j['data']['recipe'];
      if (recent.length == 4) {
        break;
      }
      if (!matches([recentRecipe['title']]) ||
          !recent.add(jsonEncode(recentRecipe))) {
        continue;
      }
      addTile(
        'Recent recipes',
        tile(
          Icons.history,
          recentRecipe['title'],
          '${rows(recentRecipe['steps']).length} steps · choose new files',
          () {
            leaveService();
            preset = '';
            ids = [];
            recipe = jsonDecode(jsonEncode(recentRecipe));
            tab = 1;
            changed();
          },
        ),
      );
    }
    for (final r in availableRecipes) {
      addTile(
        'Saved recipes',
        tile(Icons.layers_outlined, r['data']['title'], 'Saved recipe', () {
          preset = r['id'];
          recipe = jsonDecode(jsonEncode(r['data'])) as Json;
          tab = 1;
          if (s.grant['pinEnabled'] != true) {
            s.api.rememberSection('toolbox', tab);
          }
          changed();
        }),
      );
    }
    for (final t in shortcuts) {
      addTile(
        t['group'],
        tile(
          categoryIcon(t['group']),
          t['label'],
          t['accept'] == '*'
              ? 'Any file'
              : (t['accept'] as String).toUpperCase().split(' ').join(' · '),
          () {
            stored = recipe;
            service = t;
            ids = [];
            recipe = {
              ..._blank(),
              'title': t['label'],
              'steps': <Json>[
                {
                  'op': t['key'],
                  'args': <String, dynamic>{
                    for (final p in rows(t['params']))
                      p['key'] as String: p['value'],
                  },
                },
              ],
            };
            changed();
          },
        ),
      );
    }
    if (matches(['generate qr code generator url on this device'])) {
      groups
          .putIfAbsent('QR codes', () => [])
          .insert(
            0,
            tile(
              Icons.qr_code,
              'Generate QR code',
              'On this device',
              () => setState(() => qr = true),
            ),
          );
    }
    Widget grid(List<Widget> cards) => LayoutBuilder(
      builder: (ctx, box) {
        final layout = NativeLayout.of(ctx, box.maxWidth);
        final columns = math.max(
          1,
          (layout.effectiveWidth / (layout.desktop ? 184 : 144)).floor(),
        );
        final width = (box.maxWidth - 8 * (columns - 1)) / columns;
        return Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [for (final c in cards) SizedBox(width: width, child: c)],
        );
      },
    );
    return [
      Card(
        clipBehavior: Clip.antiAlias,
        child: WorkspaceArt(
          app: 'toolbox',
          feature: true,
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  windowsClient
                      ? 'Drop files or folders here'
                      : 'Start with a file',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                gap(6),
                const Text(
                  'Preview and edit on this device before deciding to upload.',
                ),
                gap(14),
                Wrap(
                  spacing: 10,
                  runSpacing: 8,
                  children: [
                    button(
                      'Choose files',
                      Icons.file_open_outlined,
                      () => add(false),
                    ),
                    if (windowsClient)
                      button('Folder', Icons.folder_open, folder),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
      gap(4),
      TextFormField(
        key: ValueKey(resetSearch),
        initialValue: query,
        decoration: const InputDecoration(
          prefixIcon: Icon(Icons.search),
          hintText: 'Search tools and formats',
        ),
        onChanged: (v) => setState(() => query = v),
      ),
      gap(12),
      if (groups.isEmpty)
        empty(
          'No tools match. Try another format.',
          icon: Icons.search_off,
          action: 'Show all tools',
          run: () => setState(() {
            query = '';
            resetSearch++;
          }),
        )
      else if (query.trim().isNotEmpty)
        grid(groups.values.expand((list) => list).toList())
      else
        for (final entry in groups.entries)
          Card(
            clipBehavior: Clip.antiAlias,
            child: ExpansionTile(
              key: PageStorageKey(('toolbox-category', entry.key)),
              initiallyExpanded: _openGroups.contains(entry.key),
              onExpansionChanged: (v) {
                if (v) {
                  _openGroups.add(entry.key);
                } else {
                  _openGroups.remove(entry.key);
                }
              },
              shape: const Border(),
              collapsedShape: const Border(),
              leading: Icon(categoryIcon(entry.key), color: mint),
              title: Row(
                children: [
                  Expanded(
                    child: Text(
                      entry.key,
                      style: labelStyle.copyWith(
                        fontSize: 16,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  Text(entry.value.length.toString(), style: muted),
                ],
              ),
              childrenPadding: const EdgeInsets.fromLTRB(7, 0, 7, 9),
              children: [grid(entry.value)],
            ),
          ),
    ];
  }

  double localTolerance = 25;
  bool stopUpload = false;
  final copiedResults = <String>{};
  bool busy = false;
  String error = '', status = '', preset = '';
  Json cat = {}, recipe = _blank(), plan = {};
  List<Json> items = [], tools = [];
  List<Json> get steps => rows(recipe['steps']);
  List<String> ids = [];
  String resuming = '';
  List<Json> get jobs {
    final all = items.where((x) => x['kind'] == 'job').toList();
    final index = all.indexWhere((x) => x['id'] == resuming);
    if (index > 0) {
      all.insert(0, all.removeAt(index));
    }
    return all;
  }

  List<Json> get files => items
      .where((x) => x['kind'] == 'source' || x['kind'] == 'upload')
      .toList();
  Timer? timer;
  late final VoidCallback stopNotices;
  @override
  void initState() {
    super.initState();
    unawaited(ToolboxInbox.check());
    if (s.grant['pinEnabled'] != true) {
      tab = s.api.lastSection('toolbox', tab);
    }
    final jump = s.api.libraryJump;
    if (jump?['app'] == 'toolbox') {
      s.api.libraryJump = null;
      tab = 2;
      resuming = jump!['id'];
    }
    stopNotices = s.api.listenNotices('toolbox', (_) {
      leaveService();
      tab = 2;
      draw();
    });
    if (s.grant['localIndex'] == null) {
      unawaited(run(load));
    }
    timer = Timer.periodic(const Duration(seconds: 5), (_) {
      if (active &&
          !busy &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed &&
          jobs.any(
            (v) => ['queued', 'running'].contains(v['data']['status']),
          )) {
        unawaited(run(load, quiet: true));
      }
    });
  }

  @override
  void dispose() {
    stopNotices();
    timer?.cancel();
    super.dispose();
  }

  void draw() {
    if (active) {
      setState(() {});
    }
  }

  void changed([String? v]) {
    plan = {};
    draw();
  }

  Future<void> run(Future<void> Function() fn, {bool quiet = false}) async {
    if (!active || busy) {
      return;
    }
    busy = true;
    if (!quiet) {
      error = '';
      draw();
    }
    try {
      await fn();
    } catch (e) {
      error = reason(e);
    } finally {
      busy = false;
      stopUpload = false;
      status = '';
      draw();
    }
  }

  Future<void> load() async {
    final first = await s.call('catalog');
    final all = rows(first['items']).toList();
    String cursor = first['next'] ?? '';
    final seen = <String>{};
    while (cursor.isNotEmpty && active) {
      if (!seen.add(cursor)) {
        throw const ApiFailure('Unable to finish loading files. Try again.');
      }
      final page = await s.call('catalog', {'cursor': cursor});
      cursor = page['next'] ?? '';
      all.addAll(rows(page['items']));
    }
    if (!active) {
      return;
    }
    cat = first;
    tools = rows(first['tools']);
    items = all
      ..sort((a, b) => (b['created'] as String).compareTo(a['created']));
    final available = all.map((v) => v['id']).toSet();
    final count = ids.length;
    ids.removeWhere((id) => !available.contains(id));
    if (ids.length != count) {
      plan = {};
    }
    draw();
  }

  Future<void> upload(
    String name,
    int size,
    Stream<Uint8List> pieces, {
    String? expected,
  }) async {
    if (size < 1 ||
        size > (name.toLowerCase().endsWith('.aax') ? 160 : 96) << 20) {
      throw const ApiFailure('Choose a file up to 96 MiB, or 160 MiB for AAX.');
    }
    Json? start;
    int offset = 0;
    await for (final block in pieces) {
      if (!active || stopUpload) {
        return;
      }
      final hash = sha256.convert(block).toString();
      start ??= await s.call('begin', {
        'name': name,
        'size': size,
        'fingerprint': sha256
            .convert(utf8.encode('$name/$size/$hash'))
            .toString(),
      });
      if (offset + block.length > size) {
        throw const ApiFailure('The file grew during upload. Choose it again.');
      }
      if (offset < start['received']) {
        if (!toolboxSavedPart(start, offset, block.length, hash)) {
          throw const ApiFailure(
            'The saved upload does not match. Choose the original or delete the incomplete upload.',
          );
        }
      } else {
        final reply = await s.api.musicPart(
          start['id'],
          offset,
          block,
          toolbox: true,
        );
        if (reply['received'] != offset + block.length ||
            reply['sha256'] != hash) {
          throw const ApiFailure('Upload verification failed.');
        }
      }
      offset += block.length;
      status = '$name · ${(offset * 100 / size).floor()}%';
      draw();
    }
    if (active && offset != size) {
      throw const ApiFailure(
        'The file ended early. Choose the original again.',
      );
    }
    if (active && !stopUpload && start != null) {
      final item = await s.call('finish', {
        'id': start['id'],
        'checksum': ?expected,
      });
      if (ids.length < 300) {
        ids.add(item['id']);
      }
      plan = {};
    }
  }

  Future<void> desktopFiles(List<PlatformFile> files) =>
      run(() => review(files));

  Future<void> add(bool camera) async {
    if (!active) {
      return;
    }
    if (!camera) {
      final picked = await FilePicker.pickFiles();
      if (active) {
        await review(picked);
      }
      return;
    }
    if (!await confirm(
          context,
          'Upload camera image?',
          'Save the original on the private server until you delete it.',
          proceed: 'Continue',
        ) ||
        !active) {
      return;
    }
    try {
      if (camera) {
        final file = await pickFile(camera: true);
        if (file != null && active) {
          final bytes = file.bytes;
          await upload(
            file.name,
            bytes.length,
            Stream.fromIterable([
              for (int i = 0; i < bytes.length; i += 1048576)
                Uint8List.sublistView(
                  bytes,
                  i,
                  math.min(i + 1048576, bytes.length),
                ),
            ]),
          );
        }
      }
    } finally {
      if (active) {
        await load();
      }
    }
  }

  Future<void> getFile(
    Json x,
    String name,
    String slot,
    String checksum, {
    bool preview = false,
    Json? editor,
  }) async {
    final r = await s.call('stream', {'id': x['id'], 'slot': slot});
    if (preview && r['size'] > 12 << 20) {
      throw const ApiFailure(
        'Run a thumbnail step or download files over 12 MiB.',
      );
    }
    final b = await s.api.toolboxBytes(r['path']);
    if (sha256.convert(b).toString() != checksum) {
      throw const ApiFailure('File verification failed.');
    }
    if (!mounted || !active) {
      return;
    }
    if (!preview) {
      final destination = await _saveToolbox(fileName: name, bytes: b);
      if (Platform.isWindows && destination != null && mounted && active) {
        final file = File.fromUri(destination);
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('Saved ${destination.pathSegments.last}'),
            action: SnackBarAction(
              label: 'Open folder',
              onPressed: () => links.launchUrl(file.parent.uri),
            ),
          ),
        );
      }
      return;
    }
    final ext = name.split('.').last.toLowerCase();
    await privateSheet(
      context,
      name,
      (_) => [
        Text('${_size(b.length)} · Checksum verified', style: muted),
        if (ext == 'pdf')
          _ToolboxPdf(
            bytes: b,
            checksum: checksum,
            boxes: editor?['args']?['boxes'],
            apply: editor == null
                ? null
                : (text) {
                    if (!active ||
                        steps.isEmpty ||
                        !identical(steps.first, editor) ||
                        ids.length != 1 ||
                        ids.first != x['id']) {
                      return;
                    }
                    steps[0] = {
                      'op': 'redact',
                      'args': {'frame': 'visible', 'boxes': text},
                    };
                    changed();
                  },
          )
        else if (['png', 'jpg', 'jpeg', 'webp', 'bmp'].contains(ext))
          Image.memory(
            b,
            cacheWidth: 800,
            errorBuilder: (context, e, st) =>
                const Text('Image preview unavailable.'),
          )
        else if ([
          'txt',
          'csv',
          'xml',
          'json',
          'srt',
          'md',
          'tsv',
          'vtt',
        ].contains(ext))
          b.length <= 3 << 20
              ? _ToolboxText(name, utf8.decode(b, allowMalformed: true))
              : SelectableText(
                  utf8.decode(b.take(32768).toList(), allowMalformed: true),
                )
        else
          const Text(
            'For other formats, run the preview, video still or inspect tool.',
          ),
      ],
      null,
    );
  }

  Future<void> openBench(
    String op, {
    Json? edit,
    Json? output,
    Json? job,
  }) async {
    final selection = output == null
        ? List<String>.from(ids)
        : List<String>.from(output['sources']);
    final inputs = <Json>[];
    for (final id in selection) {
      final f = files.firstWhere((f) => f['id'] == id);
      inputs.add({
        'id': id,
        'name': f['data']['name'],
        'slot': 'original',
        'sha': f['files']['original']['checksum'],
      });
    }
    if (output != null) {
      inputs.add({
        'id': job!['id'],
        'name': output['name'],
        'slot': output['slot'],
        'sha': output['sha256'],
      });
    }
    await privateSheet(
      context,
      op == 'compare' ? 'Compare versions' : 'Visual editor',
      (_) => [
        if (op == 'cut' || op == 'poster')
          _ClipEditor(s, inputs.single, op == 'poster', (args) {
            if (!active || steps.isEmpty || !identical(steps.first, edit)) {
              return;
            }
            steps[0] = {
              'op': op,
              'args': <String, dynamic>{...edit!['args'], ...args},
            };
            changed();
            Navigator.of(context).pop();
          })
        else
          _ToolboxBench(s, op, inputs, (args, ordered) {
            if (!active || steps.isEmpty || !identical(steps.first, edit)) {
              return;
            }
            if (ordered != null) {
              ids = ordered;
            } else {
              steps[0] = {
                'op': op,
                'args': <String, dynamic>{...edit!['args'], ...args},
              };
            }
            changed();
          }),
      ],
      null,
    );
  }

  bool replaceableScan(Json job) {
    final tasks = rows(job['tasks']);
    return job['checkpointed'] == true &&
        tasks.length == 1 &&
        (tasks.single['error'] ?? '') != '' &&
        tasks.single['done'] < 3 &&
        rows(job['recipe']['steps']).take(4).map((s) => s['op']).join('/') ==
            'orient/clean/ocr/merge';
  }

  Future<void> replaceScan(Json x) async {
    final Json task = rows(x['data']['tasks']).single;
    final sourceIDs = List<String>.from(task['sources']);
    final int cursor = task['cursor'] ?? 0;
    final options = files
        .where(
          (f) =>
              f['kind'] == 'source' &&
              !sourceIDs.contains(f['id']) &&
              toolboxGroup((f['data']['name'] as String).split('.').last) ==
                  'image',
        )
        .toList();
    if (options.isEmpty) {
      throw const ApiFailure(
        'Add a replacement image under Originals, then return to this job.',
      );
    }
    final choice = await showDialog<Json>(
      context: context,
      builder: (c) => SimpleDialog(
        title: Text("Replace page ${cursor + 1} · ${task['names'][cursor]}"),
        children: [
          for (final f in options)
            SimpleDialogOption(
              onPressed: () => Navigator.pop(c, f),
              child: Text("${f['data']['name']} · ${_size(f['data']['size'])}"),
            ),
          SimpleDialogOption(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
        ],
      ),
    );
    if (!mounted ||
        !active ||
        choice == null ||
        !await confirm(
          context,
          'Rescan page ${cursor + 1}?',
          "Use ${choice['data']['name']} in this position and restart this page. Completed pages and the original files stay intact.",
          proceed: 'Replace & retry',
        ) ||
        !active) {
      return;
    }
    sourceIDs[cursor] = choice['id'];
    await control(x, 'retry', replacement: sourceIDs);
  }

  Future<void> correctStep(Json x) async {
    final Json job = x['data'];
    final Json next = jsonDecode(jsonEncode(job['recipe']));
    final task = rows(job['tasks']).single;
    final step = rows(next['steps'])[task['done']];
    final Json args = step['args'];
    final t = tools.where((e) => e['key'] == step['op']).firstOrNull;
    if (t == null || rows(t['params']).isEmpty) {
      throw const ApiFailure(
        'This step has no editable options. Check the original file.',
      );
    }
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, refresh) => AlertDialog(
          title: Text("Retry · ${t['label']}"),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(task['error']),
                const Text(
                  'Completed work stays intact. Changes apply to this input and subsequent inputs. Keep the same output format.',
                ),
                for (final p in rows(t['params']))
                  if (p['options'] != null)
                    pick(
                      args,
                      p['key'],
                      p['label'],
                      options(List<String>.from(p['options'])),
                      (_) => refresh(() {}),
                    )
                  else
                    TextFormField(
                      initialValue: args[p['key']],
                      decoration: InputDecoration(labelText: p['label']),
                      maxLength: 2048,
                      onChanged: (v) => args[p['key']] = v,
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
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Retry step'),
            ),
          ],
        ),
      ),
    );
    if (ok == true && active) {
      await control(x, 'retry', change: next);
    }
  }

  Future<void> control(
    Json x,
    String op, {
    Json? change,
    List<String>? replacement,
  }) async {
    if ((op == 'delete' || op == 'cancel') &&
        !await confirm(
          context,
          op == 'delete' ? 'Delete permanently?' : 'Cancel remaining work?',
          op == 'delete'
              ? 'The item and attached files will be removed.'
              : 'Verified outputs stay available.',
        )) {
      return;
    }
    if (!active) {
      return;
    }
    await s.call(op, {
      'id': x['id'],
      'version': x['version'],
      'recipe': ?change,
      'files': ?replacement,
    });
    if (x['kind'] == 'job') {
      if (op == 'delete') {
        if (resuming == x['id']) {
          resuming = '';
        }
        unawaited(
          s.api
              .post('v1/handoff', {
                'op': 'finish',
                'app': 'toolbox',
                'id': x['id'],
              })
              .then<void>((_) {}, onError: (Object _) {}),
        );
      } else {
        s.api.rememberActivity('toolbox', x['id'], {'kind': 'job'});
      }
    }
    plan = {};
    if (x['id'] == preset) {
      preset = '';
    }
    await load();
  }

  Widget button(String name, IconData icon, Future<void> Function() fn) =>
      TextButton.icon(
        onPressed: busy ? null : () => run(fn),
        icon: Icon(icon, size: 19),
        label: Text(name),
      );
  Widget fileCard(Json x) {
    final f = x['data'];
    final n = ids.indexOf(x['id']);
    final String? hash = x['files']?['original']?['checksum'];
    return Card(
      child: ListTile(
        contentPadding: const EdgeInsetsDirectional.only(start: 12),
        title: Text(f['name'], maxLines: 2, overflow: TextOverflow.ellipsis),
        subtitle: Text(
          '${_size(f['size'])}${hash == null ? ' · Incomplete, select the original again' : ''}',
        ),
        leading: CircleAvatar(
          radius: 16,
          backgroundColor: n < 0 ? Colors.white10 : mint,
          child: n < 0
              ? const Icon(Icons.description_outlined, size: 16)
              : Text(
                  '${n + 1}',
                  style: const TextStyle(color: Colors.black, fontSize: 12),
                ),
        ),
        onTap: hash == null || busy
            ? null
            : () {
                if (n < 0) {
                  if (ids.length < 300) {
                    ids.add(x['id']);
                  }
                } else {
                  ids.removeAt(n);
                }
                changed();
              },
        trailing: PopupMenuButton<String>(
          onSelected: (v) => run(
            () => v == 'Delete'
                ? control(x, 'delete')
                : getFile(
                    x,
                    f['name'],
                    'original',
                    hash!,
                    preview: v == 'Preview',
                  ),
          ),
          itemBuilder: (_) => [
            for (final v in [
              if (hash != null) ...['Preview', 'Save'],
              'Delete',
            ])
              PopupMenuItem(value: v, child: Text(v)),
          ],
        ),
      ),
    );
  }

  List<Widget> originals() => [
    if (service == null) localOptions(),
    gap(),
    Text(
      '${ids.length} selected · ${_size(cat['used'] ?? 0)} used',
      style: labelStyle,
    ),
    gap(10),
    const Text(
      'Select files in the order to process them. Originals stay on the household server.',
    ),
    Wrap(
      children: [
        button('Files', Icons.add, () => add(false)),
        button('Camera', Icons.photo_camera_outlined, () => add(true)),
        TextButton(
          onPressed: busy
              ? null
              : () {
                  ids = ids.isEmpty
                      ? files
                            .where((x) => x['kind'] == 'source')
                            .take(300)
                            .map((x) => x['id'] as String)
                            .toList()
                      : [];
                  changed();
                },
          child: Text(ids.isEmpty ? 'Select all' : 'Clear'),
        ),
      ],
    ),
    if (ids.isNotEmpty && service == null)
      FilledButton(
        onPressed: () {
          tab = 1;
          draw();
        },
        child: const Text('Build recipe'),
      ),
    for (final x in files) fileCard(x),
  ];
  Future<void> chooseTool() => privateSheet(
    context,
    'Add step',
    (_) => [
      for (final group in tools.map((v) => v['group']).toSet())
        ExpansionTile(
          key: PageStorageKey(("toolbox-steps", group)),
          title: Text(group),
          children: [
            for (final t in tools.where((x) => x['group'] == group))
              ListTile(
                enabled:
                    t['combine'] != true ||
                    steps.isEmpty ||
                    ([
                          'merge',
                          'image_pdf',
                          'sheet',
                          'zip',
                          'duplicates',
                        ].contains(t['key']) &&
                        !steps.any(
                          (step) => tools.any(
                            (op) =>
                                op['key'] == step['op'] &&
                                op['combine'] == true,
                          ),
                        )),
                title: Text(t['label']),
                subtitle: Text(
                  t['combine'] ? 'Combine ordered files' : t['accept'],
                ),
                trailing: const Icon(Icons.add),
                onTap: () {
                  steps.add({
                    'op': t['key'],
                    'args': <String, dynamic>{
                      for (final p in rows(t['params']))
                        p['key'] as String: p['value'],
                    },
                  });
                  Navigator.pop(context);
                  changed();
                },
              ),
          ],
        ),
    ],
    null,
  );
  void move(int n, int to) {
    final step = steps.removeAt(n);
    steps.insert(to, step);
    changed();
  }

  Widget step(Json v, int i) {
    final t = tools.where((tool) => tool['key'] == v['op']).firstOrNull;
    if (t == null) {
      return ListTile(
        title: const Text('This tool is unavailable'),
        trailing: IconButton(
          icon: const Icon(Icons.delete_outline),
          tooltip: 'Remove step',
          onPressed: () {
            steps.removeAt(i);
            changed();
          },
        ),
      );
    }
    final args = (v['args'] ??= <String, dynamic>{}) as Json;
    if (v['op'] == 'redact') {
      args['frame'] ??= 'sheet';
    }
    final original = ids.length == 1
        ? files
              .where(
                (f) =>
                    f['id'] == ids.first &&
                    f['kind'] == 'source' &&
                    (f['data']['name'] as String).toLowerCase().endsWith(
                      '.pdf',
                    ) &&
                    f['files']?['original']?['checksum'] != null,
              )
              .firstOrNull
        : null;
    final manual =
        args['frame'] != 'visible' && (args['boxes'] ?? '').trim().isNotEmpty;
    return Card(
      key: ObjectKey(v),
      child: ExpansionTile(
        initiallyExpanded: true,
        title: Text('${i + 1}. ${t['label']}'),
        childrenPadding: const EdgeInsets.all(12),
        children: [
          for (final p in rows(t['params']))
            if (p['options'] != null)
              pick(
                args,
                p['key'],
                p['label'],
                options(List<String>.from(p['options'])),
                changed,
              )
            else
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: TextFormField(
                  initialValue: args[p['key']],
                  keyboardType: p['max'] != null
                      ? const TextInputType.numberWithOptions(signed: true)
                      : TextInputType.multiline,
                  maxLines: ['boxes', 'values'].contains(p['key']) ? 4 : 1,
                  decoration: InputDecoration(labelText: p['label']),
                  onChanged: (text) {
                    args[p['key']] = text;
                    changed();
                  },
                ),
              ),
          if (v['op'] == 'aax') ...[
            const Text(
              'Unprotected AAC audio only. Protected audio files cannot be converted.',
            ),
          ],
          if (v['op'] == 'mux')
            const Text('Choose the video first, then an SRT, VTT or ASS file.'),
          if (i == 0 &&
              ['pages', 'merge', 'crop', 'cut', 'poster'].contains(v['op']))
            OutlinedButton.icon(
              icon: const Icon(Icons.tune),
              label: const Text('Open visual editor'),
              onPressed:
                  busy || ids.isEmpty || (v['op'] != 'merge' && ids.length != 1)
                  ? null
                  : () => run(() => openBench(v['op'], edit: v)),
            ),
          if (v['op'] == 'redact') ...[
            OutlinedButton.icon(
              icon: const Icon(Icons.draw_outlined),
              label: const Text('Draw rectangles'),
              onPressed: busy || manual || i != 0 || original == null
                  ? null
                  : () => run(
                      () => getFile(
                        original,
                        original['data']['name'],
                        'original',
                        original['files']['original']['checksum'],
                        preview: true,
                        editor: v,
                      ),
                    ),
            ),
            Text(
              i != 0 || original == null
                  ? 'Select one PDF and put redaction first to draw.'
                  : manual
                  ? 'Clear full-sheet coordinates before drawing on the visible page.'
                  : 'Drawing uses the visible page and omits hidden margins.',
            ),
            const Text(
              'Inspect all rectangles on the flattened PDF before sharing.',
            ),
          ],
          if (service == null)
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                IconButton(
                  onPressed: i == 0 ? null : () => move(i, i - 1),
                  tooltip: 'Earlier',
                  icon: const Icon(Icons.arrow_upward),
                ),
                IconButton(
                  onPressed: i == steps.length - 1
                      ? null
                      : () => move(i, i + 1),
                  tooltip: 'Later',
                  icon: const Icon(Icons.arrow_downward),
                ),
                IconButton(
                  onPressed: () {
                    steps.removeAt(i);
                    changed();
                  },
                  tooltip: 'Remove',
                  icon: const Icon(Icons.delete_outline),
                ),
              ],
            ),
        ],
      ),
    );
  }

  Future<void> save(bool copy) async {
    final out = await s.call('preset', {
      'recipe': recipe,
      if (!copy && preset.isNotEmpty) ...{
        'id': preset,
        'version': items.firstWhere((v) => v['id'] == preset)['version'],
      },
    });
    preset = out['id'];
    await load();
  }

  bool get scanPipeline =>
      steps.any((v) => v['op'] == 'ocr') &&
      steps.any((v) => v['op'] == 'merge');
  int? expectedScans;
  List<String> get scanWarnings {
    if (!scanPipeline || ids.isEmpty) {
      return [];
    }
    final byID = {for (final f in files) f['id']: f['data']['name'] as String};
    return toolboxScanWarnings([
      for (final id in ids) byID[id] ?? '',
    ], expected: expectedScans);
  }

  Future<void> planJob(bool start) async {
    final warnings = scanWarnings;
    if (start && warnings.isNotEmpty) {
      if (!await confirm(
            context,
            'Review scan sequence',
            "${warnings.join('\n')}\n\nOnly selected pages are included, in the order shown. Check filenames against the original.",
            proceed: 'Use this sequence',
          ) ||
          !active) {
        return;
      }
    }
    final out = await s.call(start ? 'run' : 'plan', {
      'recipe': recipe,
      'files': ids,
    });
    if (start) {
      resuming = out['id'] ?? '';
      s.api.rememberActivity('toolbox', resuming, {'kind': 'job'});
      leaveService();
      plan = {};
      tab = 2;
      await load();
    } else {
      plan = out;
    }
  }

  Widget inputOrder() {
    final names = <String, String>{
      for (final f in files) f['id'] as String: f['data']['name'] as String,
    };
    void moveInput(int i, int direction) {
      final id = ids.removeAt(i);
      ids.insert(i + direction, id);
      changed();
    }

    return Card(
      child: ExpansionTile(
        key: const PageStorageKey('toolbox-order'),
        title: Text('Input order · ${ids.length} files'),
        children: [
          Wrap(
            children: [
              TextButton(
                onPressed: busy
                    ? null
                    : () {
                        ids = sortOriginals(ids, names);
                        changed();
                      },
                child: const Text('Sort by name'),
              ),
              TextButton(
                onPressed: busy
                    ? null
                    : () {
                        ids = ids.reversed.toList();
                        changed();
                      },
                child: const Text('Reverse'),
              ),
            ],
          ),
          SizedBox(
            height: math.min(275.0, ids.length * 64.0),
            child: ListView.builder(
              primary: false,
              itemCount: ids.length,
              itemBuilder: (context, i) {
                final name = names[ids[i]] ?? '';
                return Row(
                  key: ValueKey(ids[i]),
                  children: [
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 12),
                      child: Text(
                        '${i + 1}',
                        style: labelStyle.copyWith(color: mint),
                      ),
                    ),
                    Expanded(
                      child: Text(
                        name,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    IconButton(
                      tooltip: 'Move $name earlier',
                      onPressed: busy || i == 0 ? null : () => moveInput(i, -1),
                      icon: const Icon(Icons.arrow_upward),
                    ),
                    IconButton(
                      tooltip: 'Move $name later',
                      onPressed: busy || i == ids.length - 1
                          ? null
                          : () => moveInput(i, 1),
                      icon: const Icon(Icons.arrow_downward),
                    ),
                  ],
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> builder() {
    final presets = items.where((x) => x['kind'] == 'recipe');
    final current = presets.where((x) => x['id'] == preset).firstOrNull;
    return [
      if (service == null && tools.any((t) => t['key'] == 'size_limit'))
        TextButton.icon(
          onPressed: busy
              ? null
              : () {
                  preset = '';
                  recipe = toolboxScanRecipe();
                  changed();
                },
          icon: const Icon(Icons.document_scanner_outlined),
          label: const Text('Prepare scanned documents'),
        ),
      if (steps.isNotEmpty)
        Wrap(
          spacing: 5,
          runSpacing: 4,
          children: [
            for (final (i, v) in steps.indexed)
              Chip(
                label: Text(
                  '${i + 1} · ${tools.where((t) => t['key'] == v['op']).firstOrNull?['label'] ?? v['op']}',
                ),
              ),
          ],
        ),
      if (scanPipeline) ...[
        TextFormField(
          key: ValueKey(('scan-count', preset)),
          initialValue: expectedScans?.toString() ?? '',
          keyboardType: TextInputType.number,
          enabled: !busy,
          maxLength: 3,
          decoration: const InputDecoration(
            labelText: 'Expected pages · optional, 1 to 300',
          ),
          onChanged: (v) {
            expectedScans = int.tryParse(v);
            changed();
          },
        ),
        if (expectedScans != null &&
            (expectedScans! < 1 || expectedScans! > 300))
          const Text('Enter a page count from 1 to 300.'),
        for (final warning in scanWarnings)
          Text(warning, style: TextStyle(color: coral)),
      ],
      if (ids.length > 1)
        inputOrder()
      else
        Text('${ids.length} originals selected', style: labelStyle),
      gap(14),
      if (service == null)
        pick(
          {'preset': preset},
          'preset',
          'Saved recipes',
          {
            '': 'New recipe',
            for (final r in presets)
              r['id'] as String: r['data']['title'] as String,
          },
          (id) {
            preset = id;
            recipe = id.isEmpty
                ? _blank()
                : jsonDecode(
                    jsonEncode(
                      presets.firstWhere((x) => x['id'] == id)['data'],
                    ),
                  ) as Json;
            changed();
          },
        ),
      KeyedSubtree(
        key: ObjectKey(recipe),
        child: Column(
          children: [
            if (service == null)
              input(recipe, 'title', 'Recipe name', changed: changed),
            input(
              recipe,
              'pattern',
              'Output name',
              hint: '{name} · {n} · {date} UTC',
              changed: changed,
            ),
          ],
        ),
      ),
      for (final (i, v) in steps.indexed) step(v, i),
      if (steps.length < 8 && service == null)
        OutlinedButton.icon(
          onPressed: chooseTool,
          icon: const Icon(Icons.add),
          label: const Text('Add step'),
        ),
      if (steps.isNotEmpty)
        TextButton.icon(
          onPressed: busy
              ? null
              : () async {
                  final messenger = ScaffoldMessenger.of(context);
                  try {
                    await Clipboard.setData(
                      ClipboardData(
                        text: const JsonEncoder.withIndent('  ')
                            .convert(recipe),
                      ),
                    );
                    if (active) {
                      messenger.showSnackBar(
                        const SnackBar(content: Text('Recipe copied')),
                      );
                    }
                  } catch (_) {
                    if (active) {
                      messenger.showSnackBar(
                        const SnackBar(content: Text('Clipboard unavailable')),
                      );
                    }
                  }
                },
          icon: const Icon(Icons.copy_outlined),
          label: const Text('Copy recipe JSON'),
        ),
      if (steps.isNotEmpty && service == null)
        Wrap(
          children: [
            button(
              current == null ? 'Save preset' : 'Update',
              Icons.save_outlined,
              () => save(current == null),
            ),
            if (current != null) ...[
              button('Copy', Icons.copy, () => save(true)),
              button(
                'Delete',
                Icons.delete_outline,
                () => control(current, 'delete'),
              ),
            ],
          ],
        ),
      FilledButton(
        onPressed:
            ids.isEmpty ||
                steps.isEmpty ||
                busy ||
                scanPipeline &&
                    expectedScans != null &&
                    (expectedScans! < 1 || expectedScans! > 300)
            ? null
            : () => run(() => planJob(false)),
        child: const Text('Preview output'),
      ),
      if (plan.isNotEmpty) ...[
        gap(16),
        Text(
          '${rows(plan['tasks']).length} planned outputs',
          style: labelStyle,
        ),
        for (final t in rows(plan['tasks']).take(6)) Text(t['name']),
        if (rows(plan['tasks']).length > 6)
          Text('And ${rows(plan['tasks']).length - 6} more'),
        gap(12),
        const Text(
          'Runs on the private server. Job history and outputs expire after 7 days.',
        ),
        FilledButton(
          onPressed: busy || cat['ready'] != true
              ? null
              : () => run(() => planJob(true)),
          child: Text(
            cat['ready'] == true ? 'Run on server' : 'Processor offline',
          ),
        ),
      ],
    ];
  }

  Future<void> exportResults(Json job, Iterable<Json> ready) async {
    final Directory? folder;
    const bridge = ToolboxInbox.channel;
    if (nativeSupports(NativeService.publicDownloads)) {
      if (await bridge.invokeMethod<bool>('canCopy') != true) {
        throw const ApiFailure(
          'Choose ZIP or save individual copies on this Android version.',
        );
      }
      folder = null;
    } else {
      final path = await FilePicker.pickDirectory(
        dialogTitle: 'Save verified copies',
      );
      if (path == null) return;
      folder = Directory.fromUri(path);
    }
    final items = ready.toList();
    String key(Json t) =>
        jsonEncode([folder?.path, job['id'], t['slot'], t['sha256']]);
    if (items.every((t) => copiedResults.contains(key(t)))) {
      for (final task in items) {
        copiedResults.remove(key(task));
      }
    }
    var copied = 0, failed = 0;
    for (final (i, t) in items.indexed) {
      if (!active || stopUpload) break;
      if (copiedResults.contains(key(t))) continue;
      status =
          'Saving ${i + 1} of ${items.length} · ${100 * i ~/ items.length}%';
      draw();
      try {
        final r = await s.call('stream', {'id': job['id'], 'slot': t['slot']});
        final bytes = await s.api.toolboxBytes(r['path']);
        if (!active || stopUpload) break;
        if (bytes.length != t['bytes'] ||
            sha256.convert(bytes).toString() != t['sha256']) {
          throw const ApiFailure('File verification failed.');
        }
        if (folder != null) {
          await toolboxWriteCopy(folder, t['name'], bytes);
        } else {
          await bridge.invokeMethod<void>('beginCopy', t['name']);
          await for (final chunk in _toolboxChunks(bytes)) {
            if (!active || stopUpload) throw const ApiFailure('Cancelled.');
            await bridge.invokeMethod<void>('copyChunk', chunk);
          }
          if (!active || stopUpload) throw const ApiFailure('Cancelled.');
          await bridge.invokeMethod<void>('commitCopy', t['sha256']);
        }
        copiedResults.add(key(t));
        copied++;
      } catch (_) {
        if (folder == null) {
          try {
            await bridge.invokeMethod<void>('abortCopy');
          } catch (_) {}
        }
        failed++;
      }
    }
    if (active && mounted) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            'Saved $copied copies to ${folder?.path ?? "Downloads/LifeOS"}${failed > 0 || stopUpload ? ". Retry to save remaining files." : "."}',
          ),
        ),
      );
    }
  }

  Future<void> archive(Json x) async {
    final b = await s.api.toolboxBytes('/api/v1/toolbox/archive/${x['id']}');
    if (active) {
      await _saveToolbox(fileName: 'toolbox-results.zip', bytes: b);
    }
  }

  Widget job(Json x) {
    final data = x['data'], tasks = rows(data['tasks']);
    final count = rows(data['recipe']['steps']).length;
    final String state = data['status'];
    final done = tasks.where((t) => t['bytes'] != null);
    final total = done.fold<int>(0, (v, t) => v + (t['bytes'] as int));
    final actions = ['queued', 'running'].contains(state)
        ? ['pause', 'cancel']
        : state == 'paused'
        ? ['resume', 'cancel']
        : [
            if (['partial', 'failed'].contains(state)) 'retry',
            'delete',
          ];
    return Card(
      child: ExpansionTile(
        key: PageStorageKey(x['id']),
        initiallyExpanded: resuming == x['id'],
        onExpansionChanged: (expanded) {
          if (expanded) {
            s.api.rememberActivity('toolbox', x['id'], {
              'kind': 'job',
              'progress': '${done.length}/${tasks.length}',
            });
          }
        },
        title: Text(data['recipe']['title']),
        subtitle: Text('$state · ${done.length} of ${tasks.length} ready'),
        childrenPadding: const EdgeInsets.all(14),
        children: [
          LinearProgressIndicator(
            value:
                tasks.fold<int>(0, (v, t) => v + (t['done'] as int)) /
                (tasks.length * count),
          ),
          gap(10),
          Text(
            'Expires ${DateTime.parse(data['expires']).toLocal().toString().split('.').first}',
            style: muted,
          ),
          Wrap(
            children: [
              for (final op in actions)
                TextButton(
                  onPressed: busy ? null : () => run(() => control(x, op)),
                  child: Text(
                    op == 'retry'
                        ? 'Retry failed only'
                        : op[0].toUpperCase() + op.substring(1),
                  ),
                ),
              if (actions.contains('retry') && replaceableScan(data))
                button(
                  'Replace failed page',
                  Icons.document_scanner_outlined,
                  () => replaceScan(x),
                ),
              if (actions.contains('retry') &&
                  tasks.length == 1 &&
                  data['checkpointed'] == true)
                button('Edit failed step', Icons.tune, () => correctStep(x)),
              if (total > 0 && total <= 64 << 20)
                button('ZIP', Icons.archive_outlined, () => archive(x)),
              if (done.length > 1)
                button(
                  nativeSupports(NativeService.publicDownloads)
                      ? 'Save all to Downloads'
                      : 'Save all copies',
                  Icons.drive_folder_upload_outlined,
                  () => exportResults(x, done),
                ),
              button('Manifest', Icons.list_alt, () async {
                await _saveToolbox(
                  fileName: 'manifest.json',
                  bytes: utf8.encode(
                    jsonEncode({
                      'title': data['recipe']['title'],
                      'files': tasks,
                    }),
                  ),
                );
              }),
            ],
          ),
          if (total > 64 << 20 && done.length > 1)
            const Text('Save all copies verifies each file individually.'),
          if (rows(data['recipe']['steps']).any((v) => v['op'] == 'redact'))
            const Text('Review all redacted pages before sharing.'),
          for (final t in tasks)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(t['name']),
              subtitle: Text(
                t['error'] ??
                    '${t['warning'] ?? ''} ${t['cursor'] == null ? '' : 'Input ${t['cursor'] + 1}/${t['sources'].length} · '}Step ${t['done']} of $count${t['bytes'] == null ? '' : ' · ${_size(t['bytes'])}'}',
              ),
              trailing: t['bytes'] == null
                  ? null
                  : PopupMenuButton<String>(
                      onSelected: (val) {
                        if (val == 'Compare') {
                          run(() => openBench('compare', output: t, job: x));
                          return;
                        }
                        run(
                          () => getFile(
                            x,
                            t['name'],
                            t['slot'],
                            t['sha256'],
                            preview: val == 'Open result',
                          ),
                        );
                      },
                      itemBuilder: (_) => [
                        for (final label in [
                          if (t['sources'].length == 1 &&
                              files.any((f) => f['id'] == t['sources'][0]) &&
                              _canCompare(t['names'][0], t['name']))
                            'Compare',
                          'Open result',
                          'Save copy',
                        ])
                          PopupMenuItem(value: label, child: Text(label)),
                      ],
                    ),
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: false,
    child: workspacePage(
      workspace: 'toolbox',
      dropTarget: 'Toolbox',
      onDrop: active && !busy ? desktopFiles : null,
      appBar: AppBar(
        automaticallyImplyLeading: false,
        bottom: appUpdate(context),
        title: const Text('Toolbox'),
        actions: [
          if (s.grant['pinEnabled'] == true)
            IconButton(
              onPressed: s.lock,
              tooltip: 'Lock',
              icon: const Icon(Icons.lock_outline),
            ),
          ...appActions(context),
        ],
      ),
      bottomNavigationBar: appDock(
        s.widget.exit,
        NavigationBar(
          height: 66,
          selectedIndex: tab,
          onDestinationSelected: (i) {
            if (busy) {
              return;
            }
            leaveService();
            tab = i;
            if (s.grant['pinEnabled'] != true) {
              s.api.rememberSection('toolbox', tab);
            }
            error = '';
            draw();
          },
          destinations: const [
            NavigationDestination(icon: Icon(Icons.grid_view), label: 'Tools'),
            NavigationDestination(
              icon: Icon(Icons.layers_outlined),
              label: 'Studio',
            ),
            NavigationDestination(icon: Icon(Icons.task_alt), label: 'Jobs'),
            NavigationDestination(
              icon: Icon(Icons.calculate_outlined),
              label: 'Calc',
            ),
          ],
        ),
      ),
      body: SafeArea(
        child: RefreshIndicator(
          onRefresh: () => run(load),
          child: SectionList(
            section: 'toolbox/$tab/${service?['key'] ?? qr}',
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.all(16),
            children: [
              if (busy) const LinearProgressIndicator(),
              if (nativeSupports(NativeService.publicDownloads))
                ValueListenableBuilder<bool>(
                  valueListenable: ToolboxInbox.incoming,
                  builder: (_, pending, child) => !pending
                      ? const SizedBox.shrink()
                      : Card(
                          child: Wrap(
                            children: [
                              button(
                                'Review shared files',
                                Icons.share_outlined,
                                inbox,
                              ),
                              button('Dismiss', Icons.close, () async {
                                await ToolboxInbox.channel.invokeMethod<void>(
                                  'discard',
                                );
                                ToolboxInbox.incoming.value = false;
                              }),
                            ],
                          ),
                        ),
                ),
              if (status.isNotEmpty) Text(status),
              if (busy && status.contains('%'))
                TextButton(
                  onPressed: () => setState(() => stopUpload = true),
                  child: Text(
                    status.startsWith('Saving ')
                        ? 'Stop saving'
                        : 'Stop upload',
                  ),
                ),
              if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
              gap(10),
              if (tab == 0)
                ...services()
              else if (tab == 1)
                NativePaneGroup(
                  storageKey: 'toolbox.studio.panes.v1',
                  first: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: originals(),
                  ),
                  second: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: builder(),
                  ),
                )
              else if (tab == 2) ...[
                if (jobs.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 24),
                    child: Column(
                      children: [
                        const _ToolboxEmpty(),
                        gap(16),
                        Text('No processing jobs yet', style: labelStyle),
                        const Text(
                          'Choose files in Studio and preview the recipe before starting.',
                          textAlign: TextAlign.center,
                        ),
                        gap(16),
                        FilledButton.icon(
                          onPressed: busy
                              ? null
                              : () => setState(() => tab = 1),
                          icon: const Icon(Icons.layers_outlined),
                          label: const Text('Open Studio'),
                        ),
                      ],
                    ),
                  ),
                if (!busy &&
                    resuming.isNotEmpty &&
                    !jobs.any((x) => x['id'] == resuming))
                  const Text(
                    'The selected job has expired or is no longer available.',
                  ),
                for (final x in jobs) job(x),
              ] else
                const _Calc(),
              gap(32),
            ],
          ),
        ),
      ),
    ),
  );
}
