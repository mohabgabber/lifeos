import 'dart:async';

import 'app_material.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'workspace_drop.dart';

// No API, page text, title or grant is persisted with a link. Only the
// target app can resolve it after the user's normal access checks.
final _handoffs =
    Expando<({String member, String target, DateTime until, Json source})>();
void sendStudy(
  LedgerApi api,
  Json grant,
  Json source, {
  String target = 'learning',
}) {
  if (api.token.isEmpty || api.launchApp == null) return;
  _handoffs[api] = (
    member: grant['member'] as String,
    target: target,
    until: DateTime.now().add(const Duration(minutes: 2)),
    source: source,
  );
  api.launchApp!(target);
}

Json? takeStudy(LedgerApi api, Json grant, String target) {
  final next = _handoffs[api];
  if (next == null ||
      next.target != target ||
      next.member != grant['member'] ||
      next.until.isBefore(DateTime.now())) {
    return null;
  }
  _handoffs[api] = null;
  return next.source;
}

class ReadingCards extends StatefulWidget {
  const ReadingCards({
    super.key,
    required this.api,
    required this.grant,
    required this.call,
    required this.courses,
    required this.enter,
  });
  final LedgerApi api;
  final Json grant;
  final Future<Json> Function(Json) call;
  final Map<String, String> courses;
  final ValueChanged<String> enter;
  @override
  State<ReadingCards> createState() => _Cards();
}

class _Cards extends State<ReadingCards> with AutomaticKeepAliveClientMixin {
  DateTime? revision;
  final question = TextEditingController(),
      answer = TextEditingController(),
      search = TextEditingController();
  int cursor = 0;
  bool expanded = false, busy = false, revealed = false;
  String failure = '', course = '', key = '';
  Json? source, editing;
  List<Json> cards = [];
  Timer? timer;
  @override
  bool get wantKeepAlive => true;
  @override
  void initState() {
    super.initState();
    studyDropRevision.addListener(_dropped);
    source = takeStudy(widget.api, widget.grant, 'learning');
    if (source != null) {
      final excerpt = source!.remove('excerpt');
      if (excerpt is String) {
        answer.text = String.fromCharCodes(excerpt.runes.take(3000));
      }
      key = requestKey();
      expanded = true;
      unawaited(run());
    }
    timer = Timer.periodic(const Duration(seconds: 30), (_) {
      if (mounted && expanded && source == null) setState(() {});
    });
  }

  void _dropped() {
    if (mounted && expanded && !busy && source == null && editing == null) {
      unawaited(run());
    }
  }

  @override
  void dispose() {
    studyDropRevision.removeListener(_dropped);
    timer?.cancel();
    question.dispose();
    answer.dispose();
    search.dispose();
    super.dispose();
  }

  Future<void> run([String command = 'list', Json? row]) async {
    if (busy) return;
    setState(() {
      busy = true;
      failure = '';
    });
    try {
      if (command != 'list') {
        final writing = command == 'edit' || command == 'create';
        await widget.call({
          'command': command,
          if (command == 'create') 'key': key,
          if (row != null) ...{'id': row['id'], 'version': row['version']},
          if (writing)
            'card': {
              'source': source,
              'course': course,
              'question': question.text.trim(),
              'answer': answer.text.trim(),
              'due': revision?.millisecondsSinceEpoch ?? 0,
            },
        });
        if (!mounted) return;
        search.clear();
        source = null;
        revision = null;
        editing = null;
        cards = [];
      }
      final all = <Json>[];
      String next = '';
      do {
        final result = await widget.call({'command': 'list', 'cursor': next});
        if (!mounted) return;
        all.addAll((result['items'] as List).cast<Json>());
        next = result['next'] ?? '';
      } while (next.isNotEmpty);
      all.sort((a, b) => (a['data']['due'] as int).compareTo(b['data']['due']));
      cards = all;
      cursor = 0;
      revealed = false;
    } catch (e) {
      failure = e is ApiFailure
          ? e.toString()
          : 'Could not sync cards. Please retry.';
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
        });
      }
    }
  }

  Future<void> remove(Json row) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Delete this private card?'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok == true && mounted) await run('delete', row);
  }

  String label(Json loc) => switch (loc['app']) {
    'web' => 'Web page',
    'wiki' => 'Wikipedia contributors · CC BY-SA 4.0',
    _ => 'Research paper',
  };
  @override
  Widget build(BuildContext context) {
    super.build(context);
    final now = DateTime.now().millisecondsSinceEpoch;
    final rows = cards.where((row) {
      final d = row['data'];
      return [
        d['question'],
        d['answer'],
        widget.courses[d['course']] ?? '',
      ].join(' ').toLowerCase().contains(search.text.trim().toLowerCase());
    }).toList();
    final row = cursor < rows.length ? rows[cursor] : null;
    final Json? d = row?['data'];
    final due = cards
        .where((r) => r['data']['answer'] != '' && r['data']['due'] <= now)
        .length;
    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(20),
        gradient: const LinearGradient(
          colors: [Color(0x2267d6bd), Color(0x127b75ca)],
        ),
      ),
      padding: const EdgeInsets.all(10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          ListTile(
            contentPadding: const EdgeInsets.symmetric(horizontal: 6),
            leading: const Icon(Icons.style_outlined),
            title: const Text('Reading cards'),
            subtitle: Text(
              expanded
                  ? '$due due now · ${cards.length} private cards'
                  : 'Review your saved reading cards',
            ),
            trailing: Icon(expanded ? Icons.expand_less : Icons.expand_more),
            onTap: () {
              setState(() => expanded = !expanded);
              if (expanded && source == null) unawaited(run());
            },
          ),
          if (expanded) ...[
            if (busy) const LinearProgressIndicator(),
            if (failure.isNotEmpty)
              ListTile(
                title: Text(failure),
                trailing: IconButton(
                  onPressed: () => run(),
                  tooltip: 'Refresh cards',
                  icon: const Icon(Icons.refresh),
                ),
              ),
            if (source != null) ...[
              Text(
                '${label(source!)} · Saving copies the link and the text below to private Academy cards.',
              ),
              const SizedBox(height: 12),
              TextField(
                controller: question,
                maxLength: 300,
                maxLines: 2,
                decoration: const InputDecoration(
                  labelText: 'What would you like to remember?',
                ),
              ),
              TextField(
                controller: answer,
                maxLength: 3000,
                minLines: 2,
                maxLines: 6,
                decoration: const InputDecoration(
                  labelText: 'Your answer or notes (optional)',
                ),
              ),
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: const Icon(Icons.event_outlined),
                title: Text(
                  revision == null
                      ? 'Schedule revision'
                      : revision!.toIso8601String().split('T').first,
                ),
                trailing: revision == null
                    ? null
                    : IconButton(
                        tooltip: 'Clear date',
                        onPressed: () => setState(() => revision = null),
                        icon: const Icon(Icons.clear),
                      ),
                onTap: busy
                    ? null
                    : () async {
                        final now = DateTime.now();
                        final date = await showDatePicker(
                          context: context,
                          initialDate: revision ?? now,
                          firstDate: now,
                          lastDate: now.add(const Duration(days: 3650)),
                        );
                        if (mounted && date != null) {
                          setState(
                            () => revision = date.add(const Duration(hours: 9)),
                          );
                        }
                      },
              ),
              DropdownButton<String>(
                isExpanded: true,
                value: course,
                items: [
                  const DropdownMenuItem(value: '', child: Text('No course')),
                  for (final c in widget.courses.entries)
                    DropdownMenuItem(
                      value: c.key,
                      child: Text(c.value, overflow: TextOverflow.ellipsis),
                    ),
                  if (course != '' && !widget.courses.containsKey(course))
                    DropdownMenuItem(
                      value: course,
                      child: const Text('Course unavailable'),
                    ),
                ],
                onChanged: (v) => setState(() => course = v ?? ''),
              ),
              Wrap(
                spacing: 8,
                children: [
                  FilledButton(
                    onPressed: busy
                        ? null
                        : () =>
                              run(editing == null ? 'create' : 'edit', editing),
                    child: const Text('Save card'),
                  ),
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => setState(() {
                            source = null;
                            revision = null;
                            editing = null;
                          }),
                    child: const Text('Cancel'),
                  ),
                ],
              ),
            ] else ...[
              TextField(
                controller: search,
                onChanged: (_) => setState(() {
                  cursor = 0;
                  revealed = false;
                }),
                decoration: InputDecoration(
                  hintText: 'Search cards or courses',
                  suffixIcon: IconButton(
                    onPressed: busy ? null : () => run(),
                    tooltip: 'Refresh cards',
                    icon: const Icon(Icons.refresh),
                  ),
                ),
              ),
              const SizedBox(height: 14),
              if (row != null && d != null) ...[
                Text(
                  '${cursor + 1} / ${rows.length} · ${label(d['source'])} · ${d['answer'] == ''
                      ? 'Awaiting answer'
                      : d['due'] <= now
                      ? 'Ready to review'
                      : 'Review ${DateTime.fromMillisecondsSinceEpoch(d['due']).toString().substring(0, 16)}'}',
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 12),
                  child: Text(
                    d['question'],
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                ),
                if (revealed)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: Text(d['answer']),
                  ),
                Wrap(
                  spacing: 8,
                  children: [
                    if (!revealed && d['answer'] != '')
                      FilledButton(
                        onPressed: () => setState(() => revealed = true),
                        child: const Text('Reveal answer'),
                      ),
                    if (revealed && d['due'] <= now) ...[
                      TextButton(
                        onPressed: busy ? null : () => run('again', row),
                        child: const Text('Again in 10 min'),
                      ),
                      FilledButton(
                        onPressed: busy ? null : () => run('known', row),
                        child: const Text('Got it'),
                      ),
                    ],
                    if (rows.length > 1)
                      TextButton(
                        onPressed: () => setState(() {
                          cursor = (cursor + 1) % rows.length;
                          revealed = false;
                        }),
                        child: const Text('Next'),
                      ),
                    if (d['source']['app'] != 'research') TextButton.icon(
                      onPressed: d['source']['app'] == 'web'
                          ? () => launchUrl(
                              Uri.parse(d['source']['document']),
                              mode: LaunchMode.externalApplication,
                            )
                          : d['source']['app'] == 'wiki'
                          ? () => launchUrl(
                              Uri.https('en.wikipedia.org', '/w/index.php', {
                                'oldid': d['source']['id'],
                              }),
                            )
                          : () => sendStudy(
                              widget.api,
                              widget.grant,
                              d['source'],
                              target: d['source']['app'],
                            ),
                      icon: const Icon(Icons.north_east),
                      label: const Text('Open source'),
                    ),
                    if (widget.courses.containsKey(d['course']))
                      TextButton(
                        onPressed: () => widget.enter(d['course']),
                        child: Text(widget.courses[d['course']]!),
                      ),
                    IconButton(
                      tooltip: 'Edit card',
                      onPressed: busy
                          ? null
                          : () => setState(() {
                              editing = row;
                              source = d['source'];
                              course = d['course'];
                              question.text = d['question'];
                              answer.text = d['answer'];
                            }),
                      icon: const Icon(Icons.edit_outlined),
                    ),
                    IconButton(
                      tooltip: 'Delete card',
                      onPressed: busy ? null : () => remove(row),
                      icon: const Icon(Icons.delete_outline),
                    ),
                  ],
                ),
              ] else if (!busy)
                Text(
                  search.text.isEmpty
                      ? 'Choose “Create study card” while reading to add a private question here.'
                      : 'No matching cards.',
                ),
            ],
          ],
        ],
      ),
    );
  }
}
