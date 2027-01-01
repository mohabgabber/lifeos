import 'app_material.dart';

import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart' as md;
import 'package:flutter_math_fork/flutter_math.dart' show Math;
import 'package:url_launcher/url_launcher.dart';

import 'academy_lab.dart';
import 'reader_panel.dart';

/// Keep paragraph numbering in sync with the web reader, including blank
/// lines inside fenced lessons. Numbering is shared by reading handoff.
List<String> lessonSections(String source) {
  final rows = <String>[], lines = <String>[];
  String fence = '';
  void flush() {
    if (lines.isNotEmpty) rows.add(lines.join('\n'));
    lines.clear();
  }

  final fenceStart = RegExp(r'^ {0,3}(\x60{3,}|~{3,})');
  final heading = RegExp(r'^#{1,6} +');
  for (final line in source.trim().split(RegExp(r'\r?\n'))) {
    if (fence.isNotEmpty) {
      lines.add(line);
      if (line.trim() == fence) {
        flush();
        fence = '';
      }
      continue;
    }
    final start = fenceStart.firstMatch(line)?[1];
    if (start != null || line.trim() == r'$$') {
      flush();
      fence = start ?? r'$$';
    } else if (line.trim().isEmpty) {
      flush();
      continue;
    } else if (heading.hasMatch(line)) {
      flush();
      rows.add(line);
      continue;
    }
    lines.add(line);
  }
  flush();
  return rows;
}

final _heading = RegExp(r'^(#{1,6}) +(.+)');
final _goal = RegExp(
  r'^(?:> *\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION|EXAMPLE|HINT|SOLUTION|DEFINITION|THEOREM|TAKEAWAY|DERIVATION)\]|(Learning (?:goal|objective)s?|Worked example|Example|Solution|Hint|Definition|Theorem|Derivation|Takeaway)s?\s*[:\n])\s*',
  caseSensitive: false,
);
final _code = RegExp(
  r'^ {0,3}(\x60{3,}|~{3,})(\w+)[^\n]*\n([\s\S]*?)\n? *\1\s*$',
  caseSensitive: false,
);
final _math = RegExp(
  r'\x60[^\x60\n]*\x60|\\\$|\$\$([^$]{1,2800})\$\$|\$([^\s$][^$\n]{0,2799})\$(?!\d)|\\\((.{1,2800}?)\\\)',
);
String? lessonHeading(String raw, bool last) {
  final heading = _heading.firstMatch(raw);
  if (heading != null) return heading[2];
  if (raw.length <= 74 &&
      !last &&
      !raw.contains('\n') &&
      RegExp(r'^[A-Z]').hasMatch(raw) &&
      !RegExp(r'[.,;!:]$').hasMatch(raw) &&
      !RegExp(r'^https?:', caseSensitive: false).hasMatch(raw)) {
    return raw;
  }
  return null;
}

String _short(String value, int max) =>
    value.length <= max ? value : value.substring(0, max);

// Legacy courses often contain an ordinary glossary or bold definition
// lines. Only link terms with a unique, explicit definition in this lesson.
Map<String, String> lessonGlossary(String text) {
  final entries = <String, String>{};
  final duplicate = <String>{};
  final line = RegExp(
    r'^(?:\*\*)?([\p{L}][\p{L}\p{N} /-]{1,60}?)(?:\*\*)? *(?::|—| means | is defined as ) *(.{12,160})$',
    unicode: true,
    caseSensitive: false,
  );
  var fenced = false;
  for (final source in text.split('\n')) {
    final trimmed = source.trim();
    if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) {
      fenced = !fenced;
      continue;
    }
    if (fenced || trimmed.length > 240 || trimmed.isEmpty) continue;
    final hit = line.firstMatch(trimmed);
    if (hit == null) continue;
    final key = hit[1]!.toLowerCase().trim();
    if (const {
      'note',
      'takeaway',
      'lesson',
      'learning goal',
      'hint',
      'example',
      'solution',
      'exercise',
      'answer',
      'summary',
      'chapter',
      'worked example',
      'source',
      'definition',
    }.contains(key)) {
      continue;
    }
    if (entries.containsKey(key)) duplicate.add(key);
    if (entries.length < 96) entries[key] = hit[2]!.trim();
  }
  entries.removeWhere((key, _) => duplicate.contains(key));
  return entries;
}

class LessonPaper extends StatefulWidget {
  const LessonPaper({
    super.key,
    required this.source,
    required this.style,
    required this.lesson,
    required this.title,
    required this.owner,
    required this.paragraph,
    required this.annotate,
    required this.bookmark,
    required this.createCard,
    this.terms,
    this.tutor,
  });
  final String source, lesson, title, owner;
  final ReadStyle style;
  final Iterable<(String, String)> Function(String)? terms;
  final ValueChanged<String>? tutor;
  final GlobalKey Function(int) paragraph;
  final ValueChanged<String> annotate, bookmark, createCard;
  @override
  State<LessonPaper> createState() => _LessonPaperState();
}

class _LessonPaperState extends State<LessonPaper> {
  late List<String> sections;
  late List<String?> headings;
  Map<String, String> glossary = {};
  RegExp? termMatcher;
  String selection = '';
  void parse() {
    glossary = lessonGlossary(widget.source);
    final keys = glossary.keys.toList()
      ..sort((a, b) => b.length.compareTo(a.length));
    termMatcher = keys.isEmpty
        ? null
        : RegExp(
            r'(^|[\s(])(' +
                keys.map(RegExp.escape).join('|') +
                r')(?=[\s.,;!?)]|$)',
            caseSensitive: false,
            unicode: true,
          );
    sections = lessonSections(widget.source);
    headings = [
      for (final (i, raw) in sections.indexed)
        lessonHeading(raw, i + 1 == sections.length),
    ];
    selection = '';
  }

  @override
  void initState() {
    super.initState();
    parse();
  }

  @override
  void didUpdateWidget(LessonPaper old) {
    super.didUpdateWidget(old);
    if (old.source != widget.source) parse();
  }

  void go(int i) {
    if (i < 0) return;
    final c = widget.paragraph(i).currentContext;
    if (c != null) {
      Scrollable.ensureVisible(
        c,
        alignment: .07,
        duration: const Duration(milliseconds: 210),
      );
    }
  }

  Future<void> contents() async {
    String query = '';
    final index = await showDialog<int>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, refresh) {
          final entries = [
            for (int i = 0; i < sections.length; i++)
              if (query.isEmpty
                  ? headings[i] != null
                  : sections[i].toLowerCase().contains(query))
                i,
          ];
          return AlertDialog(
            title: const Text('In this lesson'),
            content: SizedBox(
              width: 460,
              height: 420,
              child: Column(
                children: [
                  TextField(
                    onChanged: (s) =>
                        refresh(() => query = s.trim().toLowerCase()),
                    decoration: const InputDecoration(
                      prefixIcon: Icon(Icons.search),
                      hintText: 'Find in lesson',
                    ),
                  ),
                  const SizedBox(height: 10),
                  if (entries.isEmpty)
                    Text(query.isEmpty ? 'Search for a phrase' : 'No matches'),
                  Expanded(
                    child: ListView.builder(
                      itemCount: entries.length,
                      itemBuilder: (context, j) {
                        final i = entries[j];
                        return ListTile(
                          dense: true,
                          title: Text(
                            headings[i] ?? sections[i],
                            maxLines: 3,
                            overflow: TextOverflow.ellipsis,
                          ),
                          onTap: () => Navigator.of(context).pop(i),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.of(context).pop(),
                child: const Text('Close'),
              ),
            ],
          );
        },
      ),
    );
    if (mounted && index != null) go(index);
  }

  Future<void> follow(String? href) async {
    if (href == null) return;
    if (href.startsWith('#')) {
      final id = href.substring(1);
      go(
        headings.indexWhere(
          (h) =>
              h != null &&
              h
                      .trim()
                      .toLowerCase()
                      .replaceAll(RegExp(r'[^\p{L}\p{N}]+', unicode: true), '-')
                      .replaceAll(RegExp(r'^-|-$'), '') ==
                  id,
        ),
      );
      return;
    }
    final uri = Uri.tryParse(href);
    if (uri == null ||
        !['http', 'https'].contains(uri.scheme) ||
        uri.host.isEmpty) {
      return;
    }
    try {
      if (await launchUrl(uri, mode: LaunchMode.externalApplication)) return;
    } catch (_) {
      /* Show one actionable message below. */
    }
    if (mounted) {
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(content: Text('Could not open this link.')),
      );
    }
  }

  Widget equation(String text) {
    final style = widget.style.style(text, size: 18);
    if (text.length > 2800 ||
        RegExp(
          r'\\(?:def|gdef|newcommand|renewcommand|input|include|href|html)|\{(?:\s*\{){30}',
        ).hasMatch(text)) {
      return Text(text, style: style);
    }
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Math.tex(
        text,
        textStyle: style,
        onErrorFallback: (_) => Text(text, style: style),
      ),
    );
  }

  Widget prose(String raw) {
    final prefs = widget.style;
    final ink = prefs.ink ?? Theme.of(context).colorScheme.onSurface;
    final body = prefs.style(raw).copyWith(color: ink);
    final terms = <(String, String)>[];
    final matcher = termMatcher;
    if (matcher != null &&
        !raw.contains(RegExp(r'[`\[\]$|<>]')) &&
        !raw.contains('://') &&
        raw.length <= 5000) {
      final seen = <String>{};
      raw = raw.replaceAllMapped(matcher, (hit) {
        final name = hit[2]!, key = name.toLowerCase();
        final definition = glossary[key];
        if (definition == null || terms.length >= 5 || !seen.add(key)) {
          return hit[0]!;
        }
        terms.add((name, definition));
        return '${hit[1]}![definition](term:${terms.length - 1})';
      });
    }
    // Plain-text courses keep their original line breaks and accessible text.
    if (RegExp(r"^[\p{L}\p{N} ,.;?!:'’()/]+$", unicode: true).hasMatch(raw)) {
      return Text(raw, style: body);
    }
    final fill = ink.withValues(alpha: .055);
    final math = <String>[];
    // Only internal indexes are turned into math widgets. User supplied image
    // URLs cannot inject arbitrary expressions or access device files.
    final formulaData = raw.startsWith(RegExp(r'^ {0,3}(\x60{3,}|~{3,})'))
        ? raw
        : raw.replaceAllMapped(_math, (m) {
            final source = m[1] ?? m[2] ?? m[3];
            if (source == null || source.trimRight() != source) return m[0]!;
            math.add(source);
            return '![formula](math:${math.length - 1})';
          });
    final data =
        formulaData.contains('[[') &&
            !formulaData.startsWith(RegExp(r'^ {0,3}(\x60{3,}|~{3,})'))
        ? formulaData.replaceAllMapped(
            RegExp(
              r'\x60[^\x60\n]+\x60|\[\[([^:\]\n]{1,64})::([^\]\n]{1,380})\]\]',
            ),
            (m) {
              if (m[1] == null || terms.length == 16) return m[0]!;
              terms.add((m[1]!, m[2]!));
              return '![definition](term:${terms.length - 1})';
            },
          )
        : formulaData;
    return md.MarkdownBody(
      data: data,
      softLineBreak: true,
      styleSheet: md.MarkdownStyleSheet(
        p: body,
        listBullet: body,
        a: body.copyWith(
          color: Color.lerp(ink, const Color(0xff19a5bf), .5),
          decoration: TextDecoration.underline,
        ),
        code: body.copyWith(
          fontFamily: 'monospace',
          fontSize: 15 * prefs.scale,
          backgroundColor: fill,
        ),
        blockquote: body.copyWith(fontStyle: FontStyle.italic),
        blockquoteDecoration: BoxDecoration(
          color: fill,
          borderRadius: BorderRadius.circular(10),
        ),
        codeblockDecoration: BoxDecoration(
          color: fill,
          borderRadius: BorderRadius.circular(10),
        ),
        tableHead: body.copyWith(fontWeight: FontWeight.w700),
        tableBody: body.copyWith(fontSize: 15 * prefs.scale),
        tableColumnWidth: const IntrinsicColumnWidth(),
        tableHeadCellsDecoration: BoxDecoration(color: fill),
        tableBorder: TableBorder.all(color: ink.withValues(alpha: .16)),
        tableCellsPadding: const EdgeInsets.all(9),
        blockSpacing: prefs.gap,
      ),
      imageBuilder: (uri, _, alt) {
        final index = int.tryParse(uri.path);
        if (uri.scheme == 'term' &&
            index != null &&
            index >= 0 &&
            index < terms.length) {
          final (name, definition) = terms[index];
          return Tooltip(
            message: definition,
            child: TextButton(
              style: TextButton.styleFrom(
                visualDensity: VisualDensity.compact,
                padding: const EdgeInsets.symmetric(horizontal: 4),
                minimumSize: Size.zero,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              onPressed: () => showDialog<void>(
                context: context,
                builder: (ctx) => AlertDialog(
                  title: Text(name),
                  scrollable: true,
                  content: SelectableText(definition),
                  actions: [
                    TextButton(
                      onPressed: () => Navigator.pop(ctx),
                      child: const Text('Close'),
                    ),
                  ],
                ),
              ),
              child: Text(
                name,
                style: body.copyWith(
                  decoration: TextDecoration.underline,
                  decorationStyle: TextDecorationStyle.dotted,
                ),
              ),
            ),
          );
        }
        if (uri.scheme == 'math' &&
            index != null &&
            index >= 0 &&
            index < math.length) {
          return equation(math[index]);
        }
        if (uri.scheme != 'https' || uri.host.isEmpty) {
          return Text(alt ?? 'Illustration', style: body);
        }
        return _Illustration(uri, alt ?? 'Illustration');
      },
      onTapLink: (_, href, _) => follow(href),
    );
  }

  Widget box(Widget child) => Container(
    padding: const EdgeInsets.all(16),
    decoration: BoxDecoration(
      color: const Color(0xff55bcb7).withValues(alpha: .09),
      borderRadius: BorderRadius.circular(14),
      border: Border.all(color: const Color(0x5055bcb7)),
    ),
    child: Material(type: MaterialType.transparency, child: child),
  );
  Widget section(int i, String raw) {
    final style = widget.style;
    final title = headings[i];
    if (title != null) {
      final depth = _heading.firstMatch(raw)?[1]?.length ?? 2;
      return Semantics(
        header: true,
        child: Padding(
          padding: EdgeInsets.only(top: i == 0 ? 0 : 12),
          child: Text(
            title.replaceAll('**', ''),
            style: style
                .style(
                  title,
                  size: depth <= 1
                      ? 27
                      : depth == 2
                      ? 23
                      : 20,
                )
                .copyWith(fontWeight: FontWeight.w800, height: 1.28),
          ),
        ),
      );
    }
    final callout = _goal.firstMatch(raw);
    if (callout != null) {
      final label =
          callout[2] ?? callout[1]![0] + callout[1]!.substring(1).toLowerCase();
      final body = prose(
        raw
            .substring(callout.end)
            .replaceAll(RegExp(r'^> ?', multiLine: true), ''),
      );
      final heading = Text(
        label,
        style: style
            .style(label, size: 16)
            .copyWith(fontWeight: FontWeight.w800),
      );
      if (['hint', 'solution'].contains(label.toLowerCase())) {
        return box(
          ExpansionTile(
            title: heading,
            tilePadding: EdgeInsets.zero,
            children: [body],
          ),
        );
      }
      return box(
        Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [heading, const SizedBox(height: 8), body],
        ),
      );
    }
    if (raw.startsWith(r'$$') && raw.endsWith(r'$$') && raw.length > 4 ||
        raw.startsWith(r'\[') && raw.endsWith(r'\]') && raw.length > 4) {
      return box(equation(raw.substring(2, raw.length - 2).trim()));
    }
    final code = _code.firstMatch(raw);
    if (code != null) {
      final language = code[2]!.toLowerCase(), source = code[3]!;
      if (language == 'derivation') {
        final steps = source
            .split('\n')
            .map((s) => s.trim())
            .where((s) => s.isNotEmpty)
            .toList();
        if (steps.length > 1 && steps.length <= 40) {
          int shown = 1;
          return box(
            StatefulBuilder(
              builder: (_, refresh) => Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'Derivation · $shown / ${steps.length}',
                    style: style.style('Derivation', size: 16),
                  ),
                  for (final s in steps.take(shown))
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 8),
                      child: prose(s),
                    ),
                  Wrap(
                    children: [
                      if (shown > 1)
                        TextButton(
                          onPressed: () => refresh(() => shown--),
                          child: const Text('Previous'),
                        ),
                      if (shown < steps.length)
                        TextButton(
                          onPressed: () => refresh(() => shown++),
                          child: const Text('Next step'),
                        ),
                      if (shown < steps.length)
                        TextButton(
                          onPressed: () => refresh(() => shown = steps.length),
                          child: const Text('Show all'),
                        ),
                    ],
                  ),
                ],
              ),
            ),
          );
        }
      }
      if (['latex', 'math'].contains(language)) return box(equation(source));
      if (['lab', 'python', 'spreadsheet', 'scratchpad'].contains(language)) {
        return box(
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              prose(raw),
              AcademyLab(
                owner: widget.owner,
                lessonId: widget.lesson,
                text: source,
                kind: language,
              ),
            ],
          ),
        );
      }
      if (['diagram', 'mermaid'].contains(language)) {
        final labels = source
            .replaceFirst(
              RegExp(
                r'^(?:flowchart|graph)\s+(?:LR|TD|TB)\s*',
                caseSensitive: false,
              ),
              '',
            )
            .split(RegExp(r'\s*(?:-->|->|→)\s*'))
            .where((s) => s.isNotEmpty)
            .toList();
        if (labels.length > 1 &&
            !labels.any((s) => s.contains(RegExp(r'[\n;]')))) {
          return Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              for (final (j, label) in labels.indexed) ...[
                if (j > 0)
                  Icon(Icons.arrow_forward, size: 16, color: style.ink),
                box(
                  Text(
                    RegExp(r'^\w+\[([^\]]+)\]$').firstMatch(label)?[1] ?? label,
                    style: style.style(label, size: 15),
                  ),
                ),
              ],
            ],
          );
        }
      }
    }
    return prose(raw);
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: [
            TextButton.icon(
              onPressed: contents,
              icon: const Icon(Icons.toc),
              label: const Text('In this lesson'),
            ),
            IconButton(
              tooltip: 'Bookmark lesson',
              icon: const Icon(Icons.bookmark_add_outlined),
              onPressed: () => widget.bookmark(_short(widget.title, 1200)),
            ),
            AcademyLab(
              owner: widget.owner,
              lessonId: widget.lesson,
              text: widget.source,
            ),
          ],
        ),
        const SizedBox(height: 12),
        SelectionArea(
          onSelectionChanged: (value) =>
              selection = _short(value?.plainText.trim() ?? '', 1200),
          contextMenuBuilder: (context, state) {
            final quote = selection;
            ContextMenuButtonItem action(String label, VoidCallback fn) =>
                ContextMenuButtonItem(
                  label: label,
                  onPressed: () {
                    state.hideToolbar();
                    fn();
                  },
                );
            return AdaptiveTextSelectionToolbar.buttonItems(
              anchors: state.contextMenuAnchors,
              buttonItems: [
                ...state.contextMenuButtonItems,
                if (quote.isNotEmpty) ...[
                  if (widget.terms != null && quote.length < 100)
                    action('Course glossary', () {
                      final matches = widget.terms!(quote).toList();
                      showDialog<void>(
                        context: context,
                        builder: (ctx) => AlertDialog(
                          title: const Text('Course glossary'),
                          content: SingleChildScrollView(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                if (matches.isEmpty)
                                  const Text(
                                    'No matching cards in your studied lessons.',
                                  ),
                                for (final entry in matches) ...[
                                  Text(
                                    entry.$1,
                                    style: const TextStyle(
                                      fontWeight: FontWeight.bold,
                                    ),
                                  ),
                                  const SizedBox(height: 5),
                                  Text(entry.$2),
                                  const SizedBox(height: 18),
                                ],
                              ],
                            ),
                          ),
                          actions: [
                            TextButton(
                              onPressed: () => Navigator.of(ctx).pop(),
                              child: const Text('Done'),
                            ),
                          ],
                        ),
                      );
                    }),
                  if (widget.tutor != null)
                    action('Study this passage', () => widget.tutor!(quote)),
                  action('Bookmark', () => widget.bookmark(quote)),
                  action('Annotate', () => widget.annotate(quote)),
                  action('Make card', () => widget.createCard(quote)),
                  action(
                    'Cite',
                    () => Clipboard.setData(
                      ClipboardData(text: '“$quote” — ${widget.title}'),
                    ),
                  ),
                  action(
                    'Open lab',
                    () => showDialog<void>(
                      context: context,
                      builder: (context) => AlertDialog(
                        content: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              quote,
                              maxLines: 4,
                              overflow: TextOverflow.ellipsis,
                            ),
                            AcademyLab(
                              owner: widget.owner,
                              lessonId: widget.lesson,
                              text: quote,
                            ),
                          ],
                        ),
                        actions: [
                          TextButton(
                            onPressed: () => Navigator.pop(context),
                            child: const Text('Done'),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ],
            );
          },
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final (i, raw) in sections.indexed)
                Padding(
                  key: widget.paragraph(i),
                  padding: EdgeInsets.only(bottom: widget.style.gap),
                  child: section(i, raw),
                ),
            ],
          ),
        ),
      ],
    );
  }
}

class _Illustration extends StatefulWidget {
  const _Illustration(this.uri, this.alt);
  final Uri uri;
  final String alt;
  @override
  State<_Illustration> createState() => _IllustrationState();
}

class _IllustrationState extends State<_Illustration> {
  Uri? allowed;
  @override
  Widget build(BuildContext context) => allowed == widget.uri
      ? Image.network(
          widget.uri.toString(),
          semanticLabel: widget.alt,
          cacheWidth: 1280,
          errorBuilder: (_, _, _) => Text(widget.alt),
        )
      : TextButton.icon(
          icon: const Icon(Icons.image_outlined),
          onPressed: () => setState(() => allowed = widget.uri),
          label: Text('View image · ${widget.alt}'),
        );
}
