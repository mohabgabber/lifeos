part of 'main.dart';

(int, int, int) get _palette => switch (_display['theme']) {
  'nordic' => (0xff111925, 0xff1a2637, 0xff97d9ff),
  'graphite' => (0xff151517, 0xff202124, 0xffc5d4ec),
  'obsidian' => (0xff000000, 0xff0e1012, 0xff8af2d3),
  'light' => (0xfff7f5ef, 0xfffffefa, 0xff006e5a),
  'system' when _light => (0xfff2f5f8, 0xffffffff, 0xff006e5a),
  _ => (0xff0b1017, 0xff151e27, 0xff72e3c4),
};
Color get bg => Color(_palette.$1);
Color get surface => Color(_palette.$2);
Color get edge => _light ? const Color(0xffc8d4de) : const Color(0xff2a3140);
Color get fg => _light ? const Color(0xff112736) : const Color(0xfff3f6fc);
Color get dim => _light ? const Color(0xff526471) : const Color(0xffa5b1c5);
Color get mint => _choiceAccent(_display['accent']) ?? Color(_palette.$3);
Color get blue => _light ? const Color(0xff195ca6) : const Color(0xff7eb6ff);
Color get lilac => _light ? const Color(0xff6146b4) : const Color(0xffb39aff);
Color get amber => _light ? const Color(0xff8e5100) : const Color(0xffffc47a);
Color get coral => _light ? const Color(0xffb22a2e) : const Color(0xffff9195);
TextStyle get muted => TextStyle(color: dim, fontSize: 13, height: 1.45);
TextStyle get heading => TextStyle(
  color: fg,
  fontSize: 18,
  letterSpacing: -.35,
  fontWeight: FontWeight.w600,
);
TextStyle get headline => TextStyle(
  color: fg,
  fontSize: 26,
  letterSpacing: -.6,
  fontWeight: FontWeight.w700,
);
TextStyle get labelStyle =>
    TextStyle(color: fg, fontSize: 14, fontWeight: FontWeight.w600);

Widget gap([double height = 16]) => SizedBox(height: height);
Widget gapX([double width = 8]) => SizedBox(width: width);
void notice(BuildContext c, String text, {VoidCallback? retry}) {
  ScaffoldMessenger.of(c)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text(text),
        action: retry == null
            ? null
            : SnackBarAction(label: 'Retry', onPressed: retry),
      ),
    );
}

String titleCase(String v) =>
    v.isEmpty ? '' : v[0].toUpperCase() + v.substring(1);
String day([DateTime? date]) =>
    DateFormat('yyyy-MM-dd').format(date ?? DateTime.now());
String month([DateTime? date]) =>
    DateFormat('yyyy-MM').format(date ?? DateTime.now());
String humanDay(dynamic raw) {
  final date = DateTime.tryParse(raw?.toString() ?? '');
  if (date == null) {
    return 'No date';
  }
  return _readableDay(date);
}

double number(dynamic value) => double.tryParse('$value') ?? 0;
String format(num n, {int digits = 2}) => NumberFormat.decimalPatternDigits(
  locale: _arabicDigits ? 'ar_EG' : 'en_US',
  decimalDigits: digits,
).format(n);

List<Json> rows(dynamic value) => (value as List? ?? []).cast<Json>();
Map<String, String> options(Iterable<String> values) => {
  for (final s in values) s: s,
};

Iterable<String>? _fieldAutofill(
  String name,
  String label,
  bool secret,
  TextInputType? keyboard,
) {
  final key = name.toLowerCase();
  if (secret) {
    if (const [
      'code',
      'totp',
      'otp',
      'token',
      'recovery',
      'setupkey',
    ].contains(key)) {
      return const [AutofillHints.oneTimeCode];
    }
    if (const ['magnet', 'sequence', 'seed', 'passphrase'].contains(key)) {
      return null;
    }
    if (key.startsWith('new') ||
        key.startsWith('confirm') ||
        RegExp(r'^(new|confirm)\b', caseSensitive: false).hasMatch(label)) {
      return const [AutofillHints.newPassword];
    }
    return const [AutofillHints.password];
  }
  if (key == 'email' || keyboard == TextInputType.emailAddress) {
    return const [AutofillHints.email];
  }
  if (key == 'username') {
    return const [AutofillHints.username];
  }
  if (key == 'phone' || keyboard == TextInputType.phone) {
    return const [AutofillHints.telephoneNumber];
  }
  if (key == 'fullname' || label == 'Full name') {
    return const [AutofillHints.name];
  }
  return null;
}

Widget input(
  Json data,
  String field,
  String label, {
  String? hint,
  TextInputType? keyboard,
  bool secret = false,
  Iterable<String>? autofill,
  bool optional = false,
  bool numeric = false,
  String? Function(String)? check,
  ValueChanged<String>? changed,
  int lines = 1,
}) {
  return Padding(
    padding: const EdgeInsets.only(bottom: 16),
    child: TextFormField(
      key: ValueKey(field),
      initialValue: data[field]?.toString(),
      obscureText: secret,
      scrollPadding: const EdgeInsets.fromLTRB(16, 16, 16, 88),
      onTapOutside: windowsClient
          ? (_) => FocusManager.instance.primaryFocus?.unfocus()
          : null,
      autofillHints: autofill ?? _fieldAutofill(field, label, secret, keyboard),
      enableIMEPersonalizedLearning: !secret,
      autocorrect: false,
      enableSuggestions: !secret,
      maxLines: lines,
      keyboardType:
          keyboard ??
          (numeric
              ? const TextInputType.numberWithOptions(
                  decimal: true,
                  signed: true,
                )
              : null),
      textInputAction: lines == 1
          ? TextInputAction.next
          : TextInputAction.newline,
      decoration: InputDecoration(
        labelText: _t(label),
        hintText: hint == null ? null : _t(hint),
      ),
      onChanged: (v) {
        data[field] = numeric || keyboard == TextInputType.number
            ? _plainDigits(v.trim())
            : secret
            ? v
            : v.trim();
        changed?.call(v);
      },
      validator: (v) {
        final text = numeric || keyboard == TextInputType.number
            ? _plainDigits(v ?? '')
            : v ?? '';
        if (text.trim().isEmpty) {
          return optional ? null : 'Enter $label';
        }
        if (numeric &&
            (!RegExp(r'^-?\d+(?:\.\d+)?$').hasMatch(text.trim()) ||
                double.tryParse(text.trim())?.isFinite != true)) {
          return 'Use a decimal number';
        }
        return check?.call(text);
      },
    ),
  );
}

Widget pick(
  Json form,
  String field,
  String label,
  Map<String, String> choices,
  ValueChanged<String> changed, {
  bool optional = false,
}) {
  final value = form[field];
  return Padding(
    padding: const EdgeInsets.only(bottom: 16),
    child: DropdownButtonFormField<String>(
      key: ValueKey('$field:$value'),
      initialValue: choices.containsKey(value) ? value : null,
      isExpanded: true,
      decoration: InputDecoration(labelText: _t(label)),
      items: choices.entries
          .map(
            (e) => DropdownMenuItem(
              value: e.key,
              child: Text(
                const {
                      'accountId',
                      'fundingId',
                      'toId',
                      'memberId',
                      'documentId',
                      'currency',
                      'ticker',
                      'marketId',
                    }.contains(field)
                    ? e.value
                    : _t(e.value),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            ),
          )
          .toList(),
      onChanged: (v) {
        if (v != null) {
          form[field] = v;
          changed(v);
        }
      },
      validator: (v) =>
          !optional && (v == null || v.isEmpty) ? 'Choose $label' : null,
    ),
  );
}

Widget dateInput(
  BuildContext context,
  Json form,
  String field,
  String label,
  VoidCallback changed, {
  bool optional = false,
}) {
  final value = form[field]?.toString() ?? '';
  return Padding(
    padding: const EdgeInsets.only(bottom: 16),
    child: TextFormField(
      readOnly: true,
      key: ValueKey('$field:$value'),
      initialValue: value.isEmpty ? '' : humanDay(value),
      validator: (v) => !optional && value.isEmpty ? 'Choose a date' : null,
      onTap: () async {
        final date = await showDatePicker(
          context: context,
          initialDate: DateTime.tryParse(value) ?? DateTime.now(),
          firstDate: DateTime(1900),
          lastDate: DateTime(2200),
        );
        if (date != null && context.mounted) {
          form[field] = day(date);
          changed();
        }
      },
      decoration: InputDecoration(
        labelText: _t(label),
        prefixIcon: const Icon(Icons.calendar_today_outlined, size: 18),
        suffixIcon: optional && value.isNotEmpty
            ? IconButton(
                tooltip: _t('Clear date'),
                icon: const Icon(Icons.close),
                onPressed: () {
                  form.remove(field);
                  changed();
                },
              )
            : null,
      ),
    ),
  );
}

Widget section(
  String title,
  List<Widget> contents, {
  Widget? right,
  Color? color,
  String? artwork,
}) {
  return Builder(
    builder: (context) {
      final tokens = LifeSurfaces.of(context);
      final space = NativeLayout.of(context, MediaQuery.sizeOf(context).width);
      final nested =
          context.findAncestorWidgetOfExactType<_SectionContent>() != null;
      final inset = nested
          ? 0.0
          : space.effectiveWidth < 360
          ? 12.0
          : space.desktop && space.panes > 1
          ? 20.0
          : 16.0;
      final base = color ?? tokens.canvas;
      final highlight = color != null || (!nested && title.isNotEmpty);
      final highContrast = MediaQuery.highContrastOf(context);
      final headingText = Semantics(
        header: true,
        child: Text(title, style: tokens.title),
      );
      final compact = space.effectiveWidth < 420;
      final content = Padding(
        padding: EdgeInsets.all(inset),
        child: _SectionContent(
          children: [
            if (title.isNotEmpty || right != null) ...[
              if (right == null)
                headingText
              else if (compact)
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  alignment: WrapAlignment.spaceBetween,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [if (title.isNotEmpty) headingText, right],
                )
              else
                Row(
                  children: [
                    Expanded(child: headingText),
                    gapX(),
                    Flexible(
                      child: Align(
                        alignment: AlignmentDirectional.centerEnd,
                        child: right,
                      ),
                    ),
                  ],
                ),
              gap(nested ? 12 : LifeSurfaces.inset),
            ],
            ...contents,
          ],
        ),
      );
      return Container(
        margin: EdgeInsets.only(bottom: nested ? 12 : 16),
        width: double.infinity,
        decoration: nested && color == null
            ? null
            : BoxDecoration(
                color: base,
                gradient: !highlight || highContrast
                    ? null
                    : LinearGradient(
                        begin: Alignment.topLeft,
                        end: Alignment.bottomRight,
                        colors: [
                          Color.alphaBlend(
                            tokens.accent.withValues(
                              alpha: color == null ? .042 : .08,
                            ),
                            base,
                          ),
                          base,
                          tokens.canvas,
                        ],
                      ),
                border: highContrast
                    ? Border.all(color: Theme.of(context).colorScheme.outline)
                    : null,
                borderRadius: BorderRadius.circular(tokens.radius),
              ),
        child: artwork == null
            ? Material(type: MaterialType.transparency, child: content)
            : WorkspaceArt(
                app: artwork,
                feature: true,
                radius: tokens.radius,
                child: content,
              ),
      );
    },
  );
}

class _SectionContent extends StatelessWidget {
  const _SectionContent({required this.children});
  final List<Widget> children;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: children,
  );
}

Widget pair(String label, String value, {Color? color}) => Padding(
  padding: const EdgeInsets.symmetric(vertical: 8),
  child: Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Expanded(flex: 4, child: Text(label, style: muted)),
      gapX(),
      Expanded(
        flex: 6,
        child: Text(
          value,
          textAlign: TextAlign.end,
          style: labelStyle.copyWith(
            color: color,
            fontFeatures: const [ui.FontFeature.tabularFigures()],
          ),
        ),
      ),
    ],
  ),
);
Widget amountLabel(String value) => FittedBox(
  fit: BoxFit.scaleDown,
  alignment: Alignment.centerLeft,
  child: Text(value, style: headline.copyWith(fontSize: 34, letterSpacing: -1)),
);
Widget tile(
  IconData icon,
  String title,
  String sub,
  VoidCallback? tap, {
  Color? tint,
  String? trailing,
  Color? valueColor,
}) {
  return Builder(
    builder: (context) {
      final layout = NativeLayout.of(context, MediaQuery.sizeOf(context).width);
      final stackValue = trailing != null && layout.effectiveWidth < 400;
      final accent = tint ?? Theme.of(context).colorScheme.primary;
      final highContrast = MediaQuery.highContrastOf(context);
      final valueStyle = labelStyle.copyWith(color: valueColor, fontSize: 13);
      return MergeSemantics(
        child: Semantics(
          button: tap != null,
          child: InkWell(
            onTap: tap,
            focusColor: LifeSurfaces.of(context).focus
                .withValues(alpha: highContrast ? .3 : .2),
            hoverColor: accent.withValues(alpha: .08),
            borderRadius: BorderRadius.circular(12),
            child: Padding(
              padding: EdgeInsets.symmetric(vertical: layout.desktop ? 8 : 12),
              child: Row(
                children: [
                  Container(
                    width: 38,
                    height: 38,
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topLeft,
                        end: Alignment.bottomRight,
                        colors: [
                          accent.withValues(alpha: .19),
                          accent.withValues(alpha: .075),
                        ],
                      ),
                      borderRadius: BorderRadius.circular(11),
                    ),
                    child: Icon(icon, color: accent, size: 20),
                  ),
                  gapX(layout.effectiveWidth < 360 ? 8 : 12),
                  Expanded(
                    flex: 6,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          title,
                          style: labelStyle,
                          maxLines: layout.scale > 1.3
                              ? null
                              : layout.effectiveWidth < 300
                              ? 3
                              : 2,
                          overflow: TextOverflow.ellipsis,
                        ),
                        if (sub.isNotEmpty)
                          Text(
                            sub,
                            style: muted.copyWith(fontSize: 12),
                            maxLines: layout.scale > 1.3 ? null : 3,
                            overflow: TextOverflow.ellipsis,
                          ),
                        if (stackValue)
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text(trailing, style: valueStyle),
                          ),
                      ],
                    ),
                  ),
                  if (trailing != null && !stackValue) ...[
                    gapX(6),
                    Flexible(
                      flex: 4,
                      child: Text(
                        trailing,
                        style: valueStyle,
                        textAlign: TextAlign.end,
                      ),
                    ),
                  ] else if (tap != null && !stackValue)
                    Icon(Icons.chevron_right, color: dim, size: 20),
                ],
              ),
            ),
          ),
        ),
      );
    },
  );
}

Widget actionButton(String label, IconData icon, VoidCallback? action) =>
    FilledButton.icon(
      onPressed: action,
      style: FilledButton.styleFrom(
        minimumSize: Size(48, windowsClient ? 40 : 48),
        visualDensity: VisualDensity.standard,
        tapTargetSize: windowsClient
            ? MaterialTapTargetSize.shrinkWrap
            : MaterialTapTargetSize.padded,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      ),
      icon: Icon(icon, size: 20),
      label: Text(_t(label), textAlign: TextAlign.center),
    );
Widget empty(
  String message, {
  String? action,
  VoidCallback? run,
  IconData icon = Icons.inbox_outlined,
}) => Center(
  child: ConstrainedBox(
    constraints: const BoxConstraints(maxWidth: 430),
    child: Padding(
      padding: const EdgeInsets.symmetric(vertical: 24, horizontal: 16),
      child: Builder(
        builder: (context) {
          final tint = Theme.of(context).colorScheme.primary;
          final app =
              _WorkPane.of(context)?.route ??
              context.findAncestorStateOfType<_SessionState>()?.route;
          final glyph = icon != Icons.inbox_outlined
              ? icon
              : switch (app) {
                  'daily' || 'mind' => Icons.calendar_month_outlined,
                  'health' => Icons.monitor_heart_outlined,
                  'cinema' => Icons.movie_outlined,
                  'music' => Icons.library_music_outlined,
                  'diary' => Icons.auto_stories_outlined,
                  'finance' || 'home' => Icons.account_balance_wallet_outlined,
                  'hobbies' || 'atlas' => Icons.sports_esports_outlined,
                  'learning' => Icons.school_outlined,
                  'projects' => Icons.task_alt_rounded,
                  'careers' => Icons.query_stats_outlined,
                  'shield' || 'mesh' => Icons.shield_outlined,
                  'toolbox' => Icons.construction_outlined,
                  'settings' => Icons.tune_rounded,
                  _ => icon,
                };
          return Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (MediaQuery.sizeOf(context).height >= 420)
                ExcludeSemantics(
                  child: RepaintBoundary(
                    child: CustomPaint(
                      painter: _EmptyStateArt(tint),
                      child: SizedBox(
                        width: 120,
                        height: 76,
                        child: Icon(glyph, size: 32, color: tint),
                      ),
                    ),
                  ),
                ),
              gap(12),
              Text(message, textAlign: TextAlign.center, style: muted),
              if (action != null && run != null) ...[
                gap(14),
                FilledButton.tonal(onPressed: run, child: Text(action)),
              ],
            ],
          );
        },
      ),
    ),
  ),
);

class _EmptyStateArt extends CustomPainter {
  const _EmptyStateArt(this.tint);
  final Color tint;
  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final wash = Paint()..color = tint.withValues(alpha: .08);
    final edge = Paint()
      ..color = tint.withValues(alpha: .5)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5
      ..strokeCap = StrokeCap.round;
    canvas.drawOval(
      Rect.fromCenter(
        center: center + const Offset(0, 26),
        width: 104,
        height: 12,
      ),
      wash,
    );
    for (final side in [-1.0, 1.0]) {
      canvas.save();
      canvas.translate(center.dx + side * 16, center.dy);
      canvas.rotate(side * .21);
      canvas.drawRRect(
        RRect.fromRectAndRadius(
          const Rect.fromLTWH(-28, -21, 56, 44),
          const Radius.circular(9),
        ),
        wash,
      );
      canvas.restore();
      final star = center + Offset(side * 45, -18 + side * 6);
      canvas.drawLine(
        star + const Offset(0, -3),
        star + const Offset(0, 3),
        edge,
      );
      canvas.drawLine(
        star + const Offset(-3, 0),
        star + const Offset(3, 0),
        edge,
      );
      canvas.drawCircle(center + Offset(side * 51, 8 - side * 3), 1.4, edge);
    }
    final face = RRect.fromRectAndRadius(
      Rect.fromCenter(center: center, width: 58, height: 50),
      const Radius.circular(14),
    );
    canvas.drawRRect(face, wash);
    canvas.drawRRect(face, edge);
  }

  @override
  bool shouldRepaint(_EmptyStateArt old) => old.tint != tint;
}

Future<bool> confirm(
  BuildContext context,
  String title,
  String description, {
  String proceed = 'Remove',
}) async {
  final previous = FocusManager.instance.primaryFocus;
  List<Widget> actions(BuildContext c) => [
    TextButton(
      autofocus: windowsClient,
      onPressed: () => Navigator.pop(c, false),
      child: Text(_t('Cancel')),
    ),
    FilledButton(onPressed: () => Navigator.pop(c, true), child: Text(proceed)),
  ];
  final accepted = windowsClient
      ? await showDialog<bool>(
          context: context,
          builder: (c) => AlertDialog(
            scrollable: true,
            title: Text(title),
            content: Text(description),
            actions: actions(c),
          ),
        )
      : await showModalBottomSheet<bool>(
          context: context,
          isScrollControlled: true,
          useSafeArea: true,
          builder: (c) => SafeArea(
            top: false,
            child: SingleChildScrollView(
              padding: EdgeInsets.fromLTRB(
                24,
                4,
                24,
                16 + MediaQuery.viewInsetsOf(c).bottom,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Semantics(header: true, child: Text(title, style: heading)),
                  gap(12),
                  Text(description),
                  gap(24),
                  OverflowBar(
                    spacing: 12,
                    overflowSpacing: 8,
                    alignment: MainAxisAlignment.end,
                    children: actions(c),
                  ),
                ],
              ),
            ),
          ),
        );
  if (accepted != true &&
      context.mounted &&
      previous?.context?.mounted == true &&
      previous!.canRequestFocus) {
    previous.requestFocus();
  }
  return accepted == true && context.mounted;
}

typedef FormBody = List<Widget> Function(
  BuildContext context,
  Json values,
  VoidCallback refresh,
);

class _KeepDraft implements Exception {
  const _KeepDraft();
}

class Editor extends StatefulWidget {
  final String title, button;
  final Json initial;
  final FormBody body;
  final bool Function() current;
  final Future<void> Function(Json values) save;
  final Future<void> Function(BuildContext, Json)? switchApps;
  final void Function(Json)? draftChanged;
  const Editor({
    this.switchApps,
    this.draftChanged,
    super.key,
    required this.title,
    required this.button,
    required this.initial,
    required this.body,
    required this.current,
    required this.save,
  });
  @override
  State<Editor> createState() => _EditorState();
}

class _EditorState extends State<Editor> with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  void _checkpoint() {
    if (draftTimer?.isActive != true ||
        saving ||
        !mounted ||
        !widget.current()) {
      return;
    }
    draftTimer?.cancel();
    widget.draftChanged?.call(Json.of(data));
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) _checkpoint();
  }

  late final data = Json.of(widget.initial);
  Timer? draftTimer;
  void draftChanged() {
    if (widget.draftChanged == null) {
      return;
    }
    draftTimer?.cancel();
    draftTimer = Timer(const Duration(milliseconds: 420), () {
      if (mounted && !saving && widget.current()) {
        widget.draftChanged?.call(Json.of(data));
      }
    });
  }

  @override
  void dispose() {
    _checkpoint();
    WidgetsBinding.instance.removeObserver(this);
    draftTimer?.cancel();
    super.dispose();
  }

  final key = GlobalKey<FormState>();
  bool saving = false;
  String error = '';
  void refresh() {
    if (mounted) {
      setState(() {});
    }
    draftChanged();
  }

  Future<void> save() async {
    if (saving || !widget.current() || !key.currentState!.validate()) {
      return;
    }
    draftTimer?.cancel();
    FocusScope.of(context).unfocus();
    setState(() {
      saving = true;
      error = '';
    });
    try {
      await widget.save(Json.of(data));
      if (!mounted) {
        return;
      }
      if (widget.current() && ModalRoute.isCurrentOf(context) == true) {
        Navigator.pop(context, true);
      } else {
        setState(() => saving = false);
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          saving = false;
          error = widget.current() && e is! _KeepDraft ? reason(e) : '';
          if (error.isNotEmpty) draftChanged();
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final keyboard = MediaQuery.viewInsetsOf(context).bottom > 0;
    final action = NativeAction(
      _t(widget.button),
      Icons.check,
      save,
      allowed: () => mounted && widget.current(),
      available: () => !saving,
      shortcut: const SingleActivator(LogicalKeyboardKey.keyS, control: true),
    );
    return PaneActions(
      actions: [action],
      child: PopScope(
        canPop: !saving && !keyboard,
        onPopInvokedWithResult: (popped, _) {
          if (!popped && keyboard) {
            FocusManager.instance.primaryFocus?.unfocus();
          }
        },
        child: Scaffold(
          appBar: AppBar(
            title: Text(_t(widget.title)),
            actions: [
              if (widget.switchApps != null)
                IconButton(
                  tooltip: 'Switch apps and keep draft',
                  icon: const Icon(Icons.apps_rounded),
                  onPressed: saving || !widget.current()
                      ? null
                      : () => widget.switchApps!(context, Json.of(data)),
                ),
            ],
          ),
          body: SafeArea(
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 640),
                child: !widget.current()
                    ? const Text(
                        'Your view changed. Reopen this form to continue.',
                      )
                    : AbsorbPointer(
                        absorbing: saving,
                        child: Form(
                          key: key,
                          onChanged: draftChanged,
                          child: ListView(
                            keyboardDismissBehavior:
                                ScrollViewKeyboardDismissBehavior.onDrag,
                            padding: EdgeInsets.all(windowsClient ? 24 : 16),
                            children: [
                              ...widget.body(context, data, refresh),
                              if (error.isNotEmpty)
                                Padding(
                                  padding: const EdgeInsets.only(bottom: 14),
                                  child: Semantics(
                                    liveRegion: true,
                                    child: Text(
                                      error,
                                      style: TextStyle(color: coral),
                                    ),
                                  ),
                                ),
                              Tooltip(
                                message: windowsClient
                                    ? '${action.label} · Ctrl+S'
                                    : action.label,
                                excludeFromSemantics: true,
                                child: FilledButton(
                                  onPressed: saving ? null : save,
                                  child: Text(
                                    _t(saving ? 'Saving…' : widget.button),
                                  ),
                                ),
                              ),
                              gap(),
                            ],
                          ),
                        ),
                      ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _GenesisLoading extends StatefulWidget {
  const _GenesisLoading();
  @override
  State<_GenesisLoading> createState() => _GenesisLoadingState();
}

class _GenesisLoadingState extends State<_GenesisLoading>
    with SingleTickerProviderStateMixin {
  late final pulse = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1300),
  );
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context) ||
        !TickerMode.valuesOf(context).enabled) {
      pulse.stop();
      pulse.value = 1;
    } else if (!pulse.isAnimating) {
      pulse.repeat(reverse: true);
    }
  }

  @override
  void dispose() {
    pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    body: DecoratedBox(
      decoration: BoxDecoration(
        gradient: RadialGradient(
          colors: [Color.alphaBlend(const Color(0x3814ba8b), bg), bg],
        ),
      ),
      child: Center(
        child: Semantics(
          label: 'Loading',
          liveRegion: true,
          child: ScaleTransition(
            scale: Tween<double>(
              begin: .92,
              end: 1,
            ).animate(pulse.drive(CurveTween(curve: Curves.easeInOut))),
            child: SvgPicture.asset(
              'assets/brand/genesis.svg',
              width: 76,
              height: 76,
            ),
          ),
        ),
      ),
    ),
  );
}
