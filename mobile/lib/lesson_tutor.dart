import 'app_material.dart';

class LessonTutor extends StatelessWidget {
  final List<Map<String, dynamic>> lessons;
  final Map<String, dynamic> lesson, done;
  final Future<Map<String, dynamic>> Function(Map<String, dynamic>)? cloud;
  const LessonTutor({
    super.key,
    required this.lessons,
    required this.lesson,
    required this.done,
    this.cloud,
  });
  @override
  Widget build(BuildContext context) =>
      (lesson['text'] ?? '').toString().trim().isEmpty
      ? const SizedBox.shrink()
      : ExpansionTile(
          key: ValueKey(lesson['id']),
          leading: const Icon(Icons.lightbulb_outline),
          title: const Text('Study tutor'),
          tilePadding: EdgeInsets.zero,
          children: [_TutorPanel(this)],
        );
}

typedef _Source = ({
  Map<String, dynamic> lesson,
  int index,
  String text,
  int score,
});

List<_Source> _passages(LessonTutor host, String question, bool compare) {
  final terms =
      RegExp(
          r'[\p{L}\p{N}]+',
          unicode: true,
        ).allMatches(question.toLowerCase()).map((x) => x.group(0)!).toSet()
        ..removeAll([
          'a',
          'an',
          'what',
          'how',
          'the',
          'in',
          'and',
          'is',
          'are',
          'of',
          'why',
          'to',
          'do',
          'does',
          'explain',
          'this',
          'by',
          'for',
        ]);
  final hits = <_Source>[];
  final list = [
    host.lesson,
    if (compare)
      ...host.lessons
          .where(
            (l) =>
                l['id'] != host.lesson['id'] &&
                (l['text'] ?? '') != '' &&
                ((l['requires'] as List?) ?? []).every(
                  (k) => host.done[k] == true,
                ),
          )
          .take(64),
  ];
  for (final item in list) {
    final pieces = (item['text'] as String).split(RegExp(r'\n[ \t\r\n]*\n'));
    _Source? best;
    for (final (i, piece) in pieces.indexed) {
      final text = piece.trim();
      if (text.length < 12 || text.startsWith('```')) continue;
      final value = text.toLowerCase();
      final score = terms.where(value.contains).length;
      if ((terms.isEmpty || score > 0) &&
          (best == null || score > best.score)) {
        best = (
          lesson: item,
          index: i,
          text: String.fromCharCodes(text.runes.take(1500)),
          score: score,
        );
      }
    }
    if (best != null) hits.add(best);
  }
  hits.sort((a, b) => b.score.compareTo(a.score));
  return hits.take(compare ? 2 : 1).toList();
}

class _TutorPanel extends StatefulWidget {
  final LessonTutor host;
  const _TutorPanel(this.host);
  @override
  State<_TutorPanel> createState() => _TutorPanelState();
}

class _TutorPanelState extends State<_TutorPanel> {
  String question = '', mode = 'hint', reply = '';
  bool busy = false;
  int step = 0;
  List<_Source>? hits;
  void reset() {
    attempted = false;
    hits = null;
    reply = '';
    step = 0;
  }

  Future<void> ask() async {
    if (busy || hits == null || hits!.isEmpty || widget.host.cloud == null) {
      return;
    }
    setState(() => busy = true);
    try {
      final result = await widget.host.cloud!({
        'cloud': true,
        'lesson': widget.host.lesson['id'],
        'mode': mode,
        'question': question.trim(),
        'passages': [
          for (final hit in hits!)
            {'lesson': hit.lesson['id'], 'index': hit.index},
        ],
      });
      reply = result['answer'] ?? '';
    } catch (_) {
      reply = '';
    }
    if (mounted) {
      setState(() {
        busy = false;
        step = 2;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    const modes = {
      'hint': 'Hints first',
      'simple': 'Explain simply',
      'steps': 'Work through a formula',
      'compare': 'Compare lessons',
      'oral': 'Oral practice',
      'feedback': 'Review my reasoning',
    };
    return Padding(
      padding: const EdgeInsets.only(bottom: 18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          DropdownButton<String>(
            isExpanded: true,
            value: mode,
            items: [
              for (final e in modes.entries)
                DropdownMenuItem(value: e.key, child: Text(e.value)),
            ],
            onChanged: busy
                ? null
                : (v) => setState(() {
                    reset();
                    mode = v ?? mode;
                  }),
          ),
          TextField(
            maxLength: 600,
            enabled: !busy,
            maxLines: 3,
            decoration: const InputDecoration(
              hintText: 'Ask about a concept or paste your reasoning…',
            ),
            onChanged: (s) {
              question = s;
              if (hits != null) setState(reset);
            },
          ),
          FilledButton.tonal(
            onPressed: busy
                ? null
                : () => setState(() {
                    reset();
                    hits = _passages(widget.host, question, mode == 'compare');
                  }),
            child: const Text('Find lesson evidence'),
          ),
          if (hits?.isEmpty == true)
            const Text('No matching passage. Try a term from the lesson.'),
          if (hits?.isNotEmpty == true) ...[
            if (reply.isNotEmpty) SelectableText('AI explanation\n$reply'),
            for (final (i, hit) in hits!.indexed) ...[
              const SizedBox(height: 12),
              Text(
                "[${i + 1}] ${hit.lesson['title']} · ¶${hit.index + 1}",
                style: Theme.of(context).textTheme.titleMedium,
              ),
              const SizedBox(height: 6),
              SelectableText(
                step == 0
                    ? (mode == 'oral'
                          ? 'Explain this topic aloud without looking. What is one concrete example?'
                          : mode == 'steps'
                          ? 'Name the unknown and list the inputs. Which units should the answer have?'
                          : 'Recall the main idea before opening the source. How does it connect to your question?')
                    : step == 1
                    ? '${String.fromCharCodes(hit.text.runes.take(85))}…'
                    : hit.text,
              ),
            ],
            if (step < 2)
              TextButton(
                onPressed: busy ? null : () => setState(() => step++),
                child: Text(step == 0 ? 'Show a clue' : 'Show source passage'),
              ),
            if (widget.host.cloud != null && reply.isEmpty) ...[
              const SizedBox(height: 12),
              const Text(
                'Optional · Send this question and the cited excerpts to Cloudflare AI. Local study stays available offline.',
              ),
              if (step == 2 && !busy && attempted)
                const Text('AI unavailable. Use the excerpts above.'),
              TextButton(
                onPressed: busy
                    ? null
                    : () {
                        attempted = true;
                        ask();
                      },
                child: Text(busy ? 'Asking…' : 'Ask AI this time'),
              ),
            ],
          ],
        ],
      ),
    );
  }

  bool attempted = false;
}
