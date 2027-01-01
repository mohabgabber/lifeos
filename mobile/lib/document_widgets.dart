part of 'music.dart';

Future<void> privateSheet(
  BuildContext context,
  String title,
  List<Widget> Function(VoidCallback draw) children,
  Future<void> Function()? save,
) async {
  final key = GlobalKey<FormState>();
  bool sending = false;
  String error = '';
  await showAppSheet<void>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, set) {
        void refresh() {
          if (ctx.mounted) set(() {});
        }

        final controls = <Widget>[
          Text(title, style: headline),
          gap(18),
          ...children(refresh),
          if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
        ];
        final action = save == null
            ? null
            : actionButton(
                'Save',
                Icons.check,
                sending
                    ? null
                    : () async {
                        if (!key.currentState!.validate()) return;
                        sending = true;
                        refresh();
                        try {
                          await save();
                          if (ctx.mounted) Navigator.pop(ctx);
                        } catch (e) {
                          error = reason(e);
                        } finally {
                          sending = false;
                          refresh();
                        }
                      },
              );
        // Pin the action above the keyboard and gesture bar. In a short
        // landscape viewport keep the entire form scrollable instead.
        return Form(
          key: key,
          child: LayoutBuilder(
            builder: (context, space) {
              final pinned =
                  action != null &&
                  space.hasBoundedHeight &&
                  space.maxHeight >= 240;
              final content = ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
                children: [...controls, if (!pinned && action != null) action],
              );
              if (!pinned) return content;
              return Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Flexible(child: content),
                  Padding(
                    padding: const EdgeInsets.fromLTRB(20, 8, 20, 12),
                    child: action,
                  ),
                ],
              );
            },
          ),
        );
      },
    ),
  );
}

Widget documentPage(pdfx.PdfPage page, {bool imageOnly = false}) =>
    _Pdf(page: page, select: imageOnly ? null : (s) => SelectableText(s));

class _Pdf extends StatefulWidget {
  const _Pdf({required this.page, this.select});
  final pdfx.PdfPage page;

  final Widget Function(String)? select;
  @override
  State<_Pdf> createState() => _PdfState();
}

class _PdfState extends State<_Pdf> {
  paint.Image? image;
  String text = '', error = '';
  int revision = 0;
  pdfx.PdfPageRenderCancellationToken? rendering;
  @override
  void initState() {
    super.initState();
    unawaited(render());
  }

  @override
  void didUpdateWidget(_Pdf old) {
    super.didUpdateWidget(old);
    if (old.page != widget.page) {
      image?.dispose();
      image = null;
      text = '';
      error = '';
      unawaited(render());
    }
  }

  Future<void> render() async {
    rendering?.cancel();
    final n = ++revision, p = widget.page;
    try {
      final ratio = math.min(
        1600 / p.width,
        math.sqrt(4800000 / (p.width * p.height)),
      );
      rendering = p.createCancellationToken();
      final raster = await p.render(
        cancellationToken: rendering,
        fullWidth: p.width * ratio,
        fullHeight: p.height * ratio,
      );
      if (raster == null) throw const ApiFailure('Page unavailable.');
      try {
        if (!mounted || n != revision) return;
        final next = await raster.createImage();
        if (!mounted || n != revision) {
          next.dispose();
          return;
        }
        image = next;
      } finally {
        raster.dispose();
      }
      if (widget.select != null && mounted && n == revision) {
        final pageText = await p.loadText();
        if (mounted && n == revision) text = pageText?.fullText ?? '';
      }
    } catch (e) {
      if (mounted && n == revision) error = reason(e);
    }
    if (mounted && n == revision) setState(() {});
  }

  @override
  void dispose() {
    rendering?.cancel();
    revision++;
    image?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Column(
    mainAxisSize: MainAxisSize.min,
    children: [
      AspectRatio(
        aspectRatio: widget.page.width / widget.page.height,
        child: image != null
            ? RawImage(image: image, fit: BoxFit.contain)
            : Center(child: Text(error.isEmpty ? '…' : error)),
      ),
      if (widget.select != null)
        ExpansionTile(
          title: const Text('Page text'),
          children: [
            if (text.isNotEmpty)
              widget.select!(text)
            else
              Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  image == null && error.isEmpty
                      ? 'Loading…'
                      : 'No embedded text on this page.',
                ),
              ),
          ],
        ),
    ],
  );
}
