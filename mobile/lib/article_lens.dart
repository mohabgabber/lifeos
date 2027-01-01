import 'dart:math' as math;

import 'package:flutter/material.dart';

final _common = 'about above according after again against almost along already also always among another around because become been before being below between both could despite does during each even every first from going have help here however into just last like made many might more most much must need only other over past people said same says should since some such than that their them then there these they this those through time under very what when where which while will with would year years your الذي التي على هذا هذه وكان ذلك وفي الى'
    .split(' ')
    .toSet();
final _words = RegExp(r'[\p{L}\p{M}]{4,}', unicode: true);
final _numbers = RegExp(r'\p{N}', unicode: true);

typedef ArticleReading = ({
  List<MapEntry<String, int>> terms,
  List<String> passages,
  List<String> figures,
});
ArticleReading analyzeArticle(String text) {
  final counts = <String, int>{};
  final rows = <({String sentence, int index, Set<String> terms})>[];
  for (final raw in text.split(RegExp(r'[\r\n]+|(?<=[.?!؟。])\s+'))) {
    final sentence = raw.trim();
    if (sentence.length < 25 || sentence.length > 560) continue;
    final terms = _words
        .allMatches(sentence.toLowerCase())
        .map((m) => m[0]!)
        .where((w) => !_common.contains(w))
        .toSet();
    for (final term in terms) {
      counts[term] = (counts[term] ?? 0) + 1;
    }
    rows.add((sentence: sentence, index: rows.length, terms: terms));
  }
  final common = counts.entries.where((e) => e.value > 1).toList()
    ..sort((a, b) => b.value.compareTo(a.value));
  final terms = common.take(8).toList();
  final rank = [
    for (final r in rows)
      (
        index: r.index,
        score:
            terms.fold<int>(
              0,
              (n, e) => n + (r.terms.contains(e.key) ? e.value : 0),
            ) /
            math.sqrt(1 + r.terms.length),
      ),
  ]..sort((a, b) => b.score.compareTo(a.score));
  final indexes =
      rank.where((r) => r.score > 0).take(3).map((r) => r.index).toList()
        ..sort();
  final passages = [for (final i in indexes) rows[i].sentence];
  final figures = rows
      .where(
        (r) => _numbers.hasMatch(r.sentence) && !passages.contains(r.sentence),
      )
      .take(3)
      .map((r) => r.sentence)
      .toList();
  return (terms: terms, passages: passages, figures: figures);
}

class ArticleLens extends StatefulWidget {
  const ArticleLens({super.key, required this.text, required this.full});
  final String text;
  final bool full;
  @override
  State<ArticleLens> createState() => _Lens();
}

class _Lens extends State<ArticleLens> {
  // Parent readers use PageStorage for a double scroll offset. An expansion
  // state must never read it as a boolean or overwrite the saved position.
  final guideStorage = PageStorageBucket();
  ArticleReading? result;
  @override
  void didUpdateWidget(ArticleLens old) {
    super.didUpdateWidget(old);
    if (result != null && old.text != widget.text) {
      result = analyzeArticle(widget.text);
    }
  }

  @override
  Widget build(BuildContext context) {
    final data = result;
    return PageStorage(
      bucket: guideStorage,
      child: ExpansionTile(
        tilePadding: EdgeInsets.zero,
        expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
        leading: const Icon(Icons.auto_stories_outlined),
        title: const Text('Reading guide'),
        subtitle: Text(widget.full ? 'Full text' : 'Excerpt only'),
        onExpansionChanged: (open) {
          if (open && result == null) {
            setState(() => result = analyzeArticle(widget.text));
          }
        },
        children: [
          if (data != null) ...[
            Wrap(
              spacing: 6,
              children: [
                for (final e in data.terms)
                  Chip(label: Text('${e.key} · ${e.value}')),
              ],
            ),
            if (data.passages.isEmpty && data.figures.isEmpty)
              const Text(
                'Too little repeated language or numerical detail to highlight.',
              ),
            for (final group in [
              ('Passages with recurring terms', data.passages),
              ('Figures in context', data.figures),
            ])
              if (group.$2.isNotEmpty) ...[
                Padding(
                  padding: const EdgeInsets.only(top: 12),
                  child: Text(
                    group.$1,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                for (final sentence in group.$2)
                  Container(
                    decoration: BoxDecoration(
                      border: Border(
                        left: BorderSide(
                          color: Theme.of(context).colorScheme.primary,
                          width: 2,
                        ),
                      ),
                    ),
                    margin: const EdgeInsets.symmetric(vertical: 8),
                    padding: const EdgeInsets.only(left: 12),
                    child: Text(sentence, style: const TextStyle(height: 1.55)),
                  ),
              ],
          ],
        ],
      ),
    );
  }
}
