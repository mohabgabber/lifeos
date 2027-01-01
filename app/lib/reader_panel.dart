import 'dart:async';
import 'dart:convert';

import 'app_material.dart';
import 'package:flutter/services.dart';

import 'api.dart';

class ReadStyle {
  const ReadStyle(this.options);
  final Json options;
  double get leading => ((options['readingLeading'] as num?) ?? 165) / 100;
  double get gap => ((options['readingGap'] as num?) ?? 14).toDouble();
  double get width => ((options['readingWidth'] as num?) ?? 740).toDouble();
  double get scale => ((options['readingScale'] as num?) ?? 100) / 100;
  Color? get background => switch (options['reader']) {
    'paper' => const Color(0xfffaf7ef),
    'sepia' => const Color(0xffe9dbbe),
    'dark' => const Color(0xff121b27),
    'oled' => Colors.black,
    _ => null,
  };
  Color? get ink => switch (options['reader']) {
    'paper' => const Color(0xff25211c),
    'sepia' => const Color(0xff473223),
    'dark' || 'oled' => const Color(0xffe9eef7),
    _ => null,
  };
  String? font(String text) {
    final arabic = RegExp(r'[\u0600-\u06FF]').hasMatch(text);
    final custom =
        (options[arabic ? 'arabic' : 'english'] as String?)?.trim() ?? '';
    if (custom.isNotEmpty) return custom;
    return switch (options['readerFont']) {
      'mono' => 'monospace',
      'serif' => 'serif',
      'sans' => 'sans-serif',
      _ => null,
    };
  }

  TextStyle style(String text, {double size = 17}) => TextStyle(
    color: ink,
    fontFamily: font(text),
    fontSize: size * scale,
    height: leading,
  );
}

class ReaderPanel extends StatefulWidget {
  const ReaderPanel({
    super.key,
    required this.api,
    required this.area,
    required this.text,
    required this.builder,
    this.fill = false,
    this.singleControl = false,
    this.onStyle,
    this.listenControl,
  });
  final LedgerApi api;
  final Widget? listenControl;
  final String area, text;
  final Widget Function(ReadStyle) builder;
  final bool fill, singleControl;
  final ValueChanged<Json>? onStyle;
  @override
  State<ReaderPanel> createState() => _ReaderPanelState();
}

class _ReaderPanelState extends State<ReaderPanel> with WidgetsBindingObserver {
  static const method = MethodChannel('lifeos/reading');
  static _ReaderPanelState? narrator;
  int turn = 0;
  Json local = {};
  bool get speaking => narrator == this;
  double line = 28;
  String get key => 'lifeos.reading.${widget.area}';
  ReadStyle get prefs => ReadStyle({...widget.api.preferences.value, ...local});
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(load());
  }

  Future<void> load() async {
    try {
      final data = jsonDecode(await LedgerApi.storage.read(key: key) ?? '{}');
      if (!mounted || data is! Json) return;
      setState(() => local = data);
      widget.onStyle?.call(local);
    } catch (_) {
      /* use central settings */
    }
  }

  @override
  void didUpdateWidget(ReaderPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.text != widget.text && speaking) stop();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      stop();
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!TickerMode.valuesOf(context).enabled) stop();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    stop(rebuild: false);
    super.dispose();
  }

  void stop({bool rebuild = true}) {
    if (!speaking) return;
    turn++;
    narrator = null;
    unawaited(method.invokeMethod<bool>('stop').catchError((_) => false));
    if (rebuild && mounted) setState(() {});
  }

  Future<void> listen() async {
    if (speaking) {
      stop();
      return;
    }
    narrator?.stop();
    setState(() => narrator = this);
    final stamp = ++turn;
    try {
      for (final chunk in RegExp(
        r'[\s\S]{1,650}(?:\s+|$)|[\s\S]{1,650}',
        unicode: true,
      ).allMatches(widget.text)) {
        if (!mounted || stamp != turn || !speaking) return;
        final text = chunk[0]!.trim();
        if (text.isEmpty) continue;
        final ok = await method.invokeMethod<bool>('speak', {
          'text': text,
          'language': RegExp(r'[\u0600-\u06FF]').hasMatch(text) ? 'ar' : 'en',
        });
        if (ok != true) throw const FormatException();
      }
    } catch (_) {
      if (mounted && stamp == turn) {
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          const SnackBar(
            content: Text(
              'Install a matching offline voice in device settings to listen.',
            ),
          ),
        );
      }
    } finally {
      if (stamp == turn && mounted) stop();
    }
  }

  Future<void> preferences() async {
    final draft = Json.of(local), defaults = widget.api.preferences.value;
    final result = await showDialog<Json>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (c, update) => AlertDialog(
          title: Text('${widget.area} reading'),
          content: SizedBox(
            width: 410,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('Overrides on this device'),
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    children: [
                      for (final theme in ['paper', 'sepia', 'dark', 'oled'])
                        ChoiceChip(
                          label: Text(theme == 'oled' ? 'OLED' : theme),
                          selected:
                              (draft['reader'] ?? defaults['reader']) == theme,
                          onSelected: (_) =>
                              update(() => draft['reader'] = theme),
                        ),
                    ],
                  ),
                  for (final lang in ['english', 'arabic'])
                    Padding(
                      padding: const EdgeInsets.only(top: 12),
                      child: TextFormField(
                        initialValue: draft[lang] ?? '',
                        maxLength: 64,
                        decoration: InputDecoration(
                          counterText: '',
                          labelText: lang == 'arabic'
                              ? 'Arabic font · العربية'
                              : 'English font',
                          hintText: 'Installed font name',
                        ),
                        onChanged: (v) => draft[lang] = v,
                      ),
                    ),
                  const SizedBox(height: 16),
                  for (final (id, label, min, max, base) in [
                    ('readingScale', 'Text %', 80, 200, 100),
                    ('readingLeading', 'Line height %', 110, 240, 165),
                    ('readingGap', 'Paragraph gap', 2, 60, 14),
                    ('readingWidth', 'Width', 400, 1200, 740),
                  ]) ...[
                    Text('$label · ${draft[id] ?? defaults[id] ?? base}'),
                    Slider(
                      value: ((draft[id] ?? defaults[id] ?? base) as num)
                          .clamp(min, max)
                          .toDouble(),
                      min: min.toDouble(),
                      max: max.toDouble(),
                      onChanged: (value) =>
                          update(() => draft[id] = value.round()),
                    ),
                  ],
                  SwitchListTile(
                    value:
                        draft['readingRuler'] ??
                        defaults['readingRuler'] ??
                        false,
                    contentPadding: EdgeInsets.zero,
                    title: const Text('Reading ruler'),
                    onChanged: (on) => update(() => draft['readingRuler'] = on),
                  ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, <String, dynamic>{}),
              child: const Text('Use LifeOS defaults'),
            ),
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, draft),
              child: const Text('Apply'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || result == null) return;
    setState(() => local = result);
    widget.onStyle?.call(local);
    try {
      await LedgerApi.storage.write(key: key, value: jsonEncode(result));
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.maybeOf(context)?.showSnackBar(
          const SnackBar(content: Text('Settings applied for this visit.')),
        );
      }
    }
  }

  void focus() {
    final title = widget.area;
    Navigator.push<void>(
      context,
      MaterialPageRoute(
        settings: const RouteSettings(name: 'reader/solo'),
        builder: (ctx) => Scaffold(
          appBar: AppBar(title: Text(title)),
          body: SafeArea(
            child: SingleChildScrollView(
              child: ReaderPanel(
                api: widget.api,
                area: title,
                listenControl: widget.listenControl,
                text: widget.text,
                builder: (prefs) => SelectableText(
                  widget.text,
                  style: prefs.style(widget.text),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final p = prefs;
    final control = IconButton(
      tooltip: speaking ? 'Stop reading' : 'Read aloud',
      icon: Icon(
        speaking ? Icons.stop_circle_outlined : Icons.headphones_outlined,
      ),
      onPressed: widget.text.trim().isEmpty ? null : listen,
    );
    if (widget.singleControl) {
      return PopupMenuButton<String>(
        tooltip: 'Reading options',
        icon: Icon(speaking ? Icons.headphones_outlined : Icons.text_fields),
        onSelected: (key) {
          if (key == 'style') {
            unawaited(preferences());
          } else {
            unawaited(listen());
          }
        },
        itemBuilder: (_) => [
            PopupMenuItem(
              value: 'listen',
              enabled: widget.text.trim().isNotEmpty,
              child: Text(speaking ? 'Stop reading' : 'Read this page aloud'),
            ),
          const PopupMenuItem(value: 'style', child: Text('Reading style')),
        ],
      );
    }
    final inside = widget.builder(p);
    final text = Align(
      alignment: Alignment.topCenter,
      heightFactor: widget.fill ? null : 1,
      child: Container(
        width: p.width,
        decoration: BoxDecoration(
          color: p.background,
          borderRadius: BorderRadius.circular(18),
        ),
        padding: EdgeInsets.symmetric(
          vertical: 12,
          horizontal: p.background == null ? 0 : 16,
        ),
        child: Stack(
          children: [
            DefaultTextStyle.merge(style: p.style(widget.text), child: inside),
            if (p.options['readingRuler'] == true)
              Positioned(
                left: 0,
                right: 0,
                top: line,
                child: IgnorePointer(
                  child: Container(
                    height: 32,
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(6),
                      color: const Color(0x2365c8f4),
                      border: const Border(
                        left: BorderSide(width: 3, color: Color(0xff59b2b8)),
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
    final surface = p.options['readingRuler'] == true
        ? Listener(
            onPointerHover: (e) => setState(
              () => line = (e.localPosition.dy - 28)
                  .clamp(0.0, double.infinity)
                  .toDouble(),
            ),
            onPointerDown: (e) => setState(
              () => line = (e.localPosition.dy - 28)
                  .clamp(0.0, double.infinity)
                  .toDouble(),
            ),
            child: text,
          )
        : text;
    return Column(
      mainAxisSize: widget.fill ? MainAxisSize.max : MainAxisSize.min,
      children: [
        Wrap(
          spacing: 8,
          children: [
            IconButton(
              tooltip: 'Reading style',
              icon: const Icon(Icons.text_fields),
              onPressed: preferences,
            ),
            widget.listenControl ?? control,
            if (ModalRoute.of(context)?.settings.name != 'reader/solo')
              IconButton(
                tooltip: 'Focus on text',
                onPressed: focus,
                icon: const Icon(Icons.fullscreen),
              ),
          ],
        ),
        if (widget.fill) Expanded(child: surface) else surface,
      ],
    );
  }
}
