part of 'main.dart';

class _ReleaseNote extends StatefulWidget {
  const _ReleaseNote(this.api, this.content);
  final LedgerApi api;
  final Widget content;
  @override
  State<_ReleaseNote> createState() => _ReleaseNoteState();
}

class _ReleaseNoteState extends State<_ReleaseNote>
    with WidgetsBindingObserver {
  late final session = widget.api.token;
  String receipt = '';
  Json? notes;
  int generation = 0;
  bool saving = false, failed = false, seen = false;
  bool get current =>
      mounted && widget.api.token == session && session.isNotEmpty;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(ContentPacks.of(widget.api).refresh());
    unawaited(check());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      unawaited(ContentPacks.of(widget.api).refresh());
      unawaited(check());
    }
  }

  Future<void> check() async {
    if (seen || saving || !current || widget.api.offlineStart) return;
    final sequence = ++generation;
    try {
      final data = notes ?? await ContentPacks.of(widget.api).installed();
      if (!current || sequence != generation) return;
      final status = await widget.api.post('v1/whats-new', {
        'version': data['version'],
      });
      if (!current || sequence != generation) return;
      setState(() {
        notes = data;
        seen = status['seen'] == true;
        receipt = status['receipt'] as String? ?? '';
      });
    } catch (_) {
      /* A failed check must never block startup. */
    }
  }

  Future<void> dismiss() async {
    if (!current || saving) return;
    generation++;
    setState(() {
      saving = true;
      failed = false;
    });
    try {
      final answer = await widget.api.post('v1/whats-new', {
        'version': notes!['version'],
        'receipt': receipt,
      });
      if (!current) return;
      if (answer['ok'] != true) {
        throw StateError('Acknowledgment failed');
      }
      setState(() {
        seen = true;
        receipt = '';
        saving = false;
      });
    } catch (_) {
      if (current) {
        setState(() {
          saving = false;
          failed = true;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final visible = receipt.isNotEmpty && current;
    return Stack(
      fit: StackFit.expand,
      children: [
        ExcludeFocus(
          excluding: visible,
          child: ExcludeSemantics(excluding: visible, child: widget.content),
        ),
        if (visible) ...[
          const ModalBarrier(color: Color(0xc7020615), dismissible: false),
          ReleaseDialog(
            version: notes!['version'],
            highlights: rows(notes!['highlights']),
            saving: saving,
            failed: failed,
            onDismiss: dismiss,
            onLater: () => setState(() => receipt = ''),
          ),
        ],
      ],
    );
  }
}
