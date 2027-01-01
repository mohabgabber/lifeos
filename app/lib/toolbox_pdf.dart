part of 'toolbox.dart';

class ToolboxMask {
  const ToolboxMask(this.page, this.box);
  final int page;
  final Rect box;
  static List<ToolboxMask> parse(String text, int count) {
    if (text.trim().isEmpty) return [];
    return const LineSplitter().convert(text.trim()).map((row) {
      final parts = row.split(',');
      final n = int.parse(parts.first.trim());
      final v = parts.skip(1).map(double.parse).toList();
      if (n < 1 ||
          n > count ||
          v.length != 4 ||
          !(v[0] >= 0 &&
              v[1] >= 0 &&
              v[2] > 0 &&
              v[3] > 0 &&
              v[0] + v[2] <= 100 &&
              v[1] + v[3] <= 100)) {
        throw const FormatException();
      }
      return ToolboxMask(n, Rect.fromLTWH(v[0], v[1], v[2], v[3]));
    }).toList();
  }

  static ToolboxMask? draw(int n, Offset start, Offset end, Size size) {
    final r = Rect.fromPoints(start, end).intersect(Offset.zero & size);
    if (r.isEmpty || size.isEmpty) return null;
    final x = (r.left * 1000 / size.width).floor(),
        y = (r.top * 1000 / size.height).floor();
    final right = math.min(1000, (r.right * 1000 / size.width).ceil()),
        bottom = math.min(1000, (r.bottom * 1000 / size.height).ceil());
    if (right - x < 2 || bottom - y < 2) return null;
    return ToolboxMask(
      n,
      Rect.fromLTRB(x / 10, y / 10, right / 10, bottom / 10),
    );
  }

  String encode() {
    String number(double v) =>
        v.toStringAsFixed(8).replaceFirst(RegExp(r'\.?0+$'), '');
    return [
      page.toString(),
      ...[box.left, box.top, box.width, box.height].map(number),
    ].join(',');
  }
}

class _ToolboxPdf extends StatefulWidget {
  const _ToolboxPdf({
    required this.bytes,
    required this.checksum,
    this.boxes,
    this.apply,
  });
  final Uint8List bytes;
  final String checksum;
  final String? boxes;
  final ValueChanged<String>? apply;
  @override
  State<_ToolboxPdf> createState() => _ToolboxPdfState();
}

class _ToolboxPdfState extends State<_ToolboxPdf> {
  pdf.PdfDocument? doc;
  int page = 1;
  String error = '';
  List<ToolboxMask> masks = [];
  ToolboxMask? draft;
  Offset? start;
  bool get editing => widget.apply != null;
  @override
  void initState() {
    super.initState();
    unawaited(load());
  }

  Future<void> load() async {
    try {
      await pdf.pdfrxFlutterInitialize();
      if (!mounted) return;
      final opened = await pdf.PdfDocument.openData(
        widget.bytes,
        sourceName: widget.checksum,
      );
      if (!mounted) {
        await opened.dispose();
        return;
      }
      doc = opened;
      if (opened.pages.isEmpty) {
        throw const FormatException();
      }
      if (editing && opened.pages.length > 80) {
        error = 'Redaction supports up to 80 pages.';
      }
      masks = ToolboxMask.parse(widget.boxes ?? '', opened.pages.length);
    } on FormatException {
      error = 'Check the document and the rectangle coordinates.';
    } catch (_) {
      error = 'Could not open this PDF.';
    }
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    unawaited(doc?.dispose());
    super.dispose();
  }

  void turn(int off) {
    setState(() {
      page += off;
      draft = null;
      start = null;
    });
  }

  Widget editor(pdf.PdfPage p, List<ToolboxMask> visible) {
    final aspect = p.width / p.height;
    return Center(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * .52,
        ),
        child: AspectRatio(
          aspectRatio: aspect,
          child: LayoutBuilder(
            builder: (ctx, b) {
              final size = b.biggest;
              return GestureDetector(
                behavior: HitTestBehavior.opaque,
                dragStartBehavior: DragStartBehavior.down,
                onPanStart: (e) {
                  start = e.localPosition;
                },
                onPanCancel: () => setState(() {
                  draft = null;
                  start = null;
                }),
                onPanUpdate: (e) {
                  if (start != null) {
                    setState(
                      () => draft = ToolboxMask.draw(
                        page,
                        start!,
                        e.localPosition,
                        size,
                      ),
                    );
                  }
                },
                onPanEnd: (_) => setState(() {
                  if (draft != null) masks.add(draft!);
                  start = null;
                  draft = null;
                }),
                child: Stack(
                  fit: StackFit.expand,
                  children: [
                    IgnorePointer(
                      child: KeyedSubtree(
                        key: ValueKey(page),
                        child: documentPage(p, imageOnly: true),
                      ),
                    ),
                    for (final m in [...visible, ?draft])
                      Positioned(
                        left: size.width * m.box.left / 100,
                        top: size.height * m.box.top / 100,
                        width: size.width * m.box.width / 100,
                        height: size.height * m.box.height / 100,
                        child: DecoratedBox(
                          decoration: BoxDecoration(
                            color: Colors.black,
                            border: Border.all(color: Colors.orangeAccent),
                          ),
                        ),
                      ),
                  ],
                ),
              );
            },
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    if (error != '') return Text(error, style: TextStyle(color: coral));
    final d = doc;
    if (d == null) return const LinearProgressIndicator();
    final visible = masks.where((x) => x.page == page).toList();
    final text = masks.map((m) => m.encode()).join('\n');
    final p = d.pages[page - 1];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            IconButton(
              tooltip: 'Previous PDF page',
              onPressed: page == 1 ? null : () => turn(-1),
              icon: const Icon(Icons.chevron_left),
            ),
            Expanded(
              child: Text(
                'Page $page of ${d.pages.length}',
                textAlign: TextAlign.center,
              ),
            ),
            IconButton(
              tooltip: 'Next PDF page',
              onPressed: page == d.pages.length ? null : () => turn(1),
              icon: const Icon(Icons.chevron_right),
            ),
          ],
        ),
        if (editing) ...[
          Text(
            'Drag over the visible page. These marks only edit the recipe. Inspect the flattened output before sharing.',
            style: muted,
          ),
          gap(8),
          editor(p, visible),
          gap(8),
          Text(
            '${visible.length} on this page · ${masks.length} total',
            style: muted,
          ),
          if (text.length > 2048)
            const Text('Remove a rectangle to fit the recipe limit.'),
          Wrap(
            spacing: 4,
            children: [
              TextButton(
                onPressed: visible.isEmpty
                    ? null
                    : () => setState(() => masks.remove(visible.last)),
                child: const Text('Undo'),
              ),
              TextButton(
                onPressed: visible.isEmpty
                    ? null
                    : () => setState(
                        () => masks.removeWhere((m) => m.page == page),
                      ),
                child: const Text('Clear page'),
              ),
              FilledButton(
                onPressed: masks.isEmpty || text.length > 2048
                    ? null
                    : () {
                        widget.apply!(text);
                        Navigator.of(context).pop();
                      },
                child: const Text('Use rectangles'),
              ),
            ],
          ),
        ] else
          KeyedSubtree(key: ValueKey(page), child: documentPage(p)),
      ],
    );
  }
}
