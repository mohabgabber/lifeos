import 'dart:async';

import 'package:flutter/material.dart';

import 'api.dart';
import 'menu_insets.dart';

typedef YouTubeCall = Future<Json> Function(Json);
const _reasons = {
  'landing': 'No single download found. Paste the specific file link instead.',
  'unavailable': 'This video or playlist is unavailable.',
  'restricted': 'YouTube limits access to this item. Only public, unprotected media can be imported.',
  'verification': 'YouTube asked this server to sign in, even for public links. Imports stay anonymous.',
  'rate-limit': 'YouTube temporarily limited requests from this server.',
  'denied': 'YouTube refused this download. Try again later.',
  'conversion': 'Conversion failed.',
  'format': 'The file is not a supported media format.',
  'size': 'This recording is too large.',
  'quota': 'Storage is full. Free some space before retrying.',
  'timeout': 'The download timed out.',
  'worker': 'The download service is unavailable.',
  'playlist-size': 'Playlists can contain up to 5,000 entries.',
  'access': 'Check your library permissions.',
};
bool _active(Json j) => j['status'] == 'running' || j['status'] == 'queued';

Future<void> showYouTube(
  BuildContext context, {
  required YouTubeCall send,
  required bool music,
  bool direct = false,
  bool hidden = false,
  required Future<void> Function() refresh,
  required bool Function() valid,
}) async {
  if (!valid() || hidden && (!direct || music)) return;
  final queue = _Queue(send, refresh, valid, hidden);
  await showAppSheet<void>(
    context: context,
    builder: (_) => _Imports(queue: queue, music: music, direct: direct),
  );
  // Keep checking outstanding work while the same unlocked library is open.
  queue.notify = null;
}

List<String> directImportLinks(String text) =>
    text.split(RegExp(r'\s+')).where((s) => s.isNotEmpty).toSet().toList();

class _Queue {
  _Queue(this.send, this.refresh, this.valid, this.hidden);
  final bool hidden;
  final YouTubeCall send;
  final Future<void> Function() refresh;
  final bool Function() valid;
  List<Json> jobs = [];
  VoidCallback? notify;
  String error = '';
  String? last;
  bool busy = false, enabled = false;
  Timer? pulse;
  Future<void> run([
    String op = 'list',
    String value = '',
    String title = '',
    void Function(Json)? onQueued,
  ]) async {
    if (busy || !valid() || hidden && op == 'add') return;
    pulse?.cancel();
    busy = true;
    error = '';
    notify?.call();
    try {
      if (op != 'list') {
        final links = op == 'direct'
            ? directImportLinks(value)
            : const <String>[];
        final result = await send({
          'op': op,
          if (links.length > 1)
            'urls': links
          else if (op == 'add' || op == 'direct')
            'url': value
          else
            'id': value,
          if (op == 'direct' && links.length == 1 && title.isNotEmpty)
            'title': title,
        });
        if (valid()) onQueued?.call(result);
      }
      if (!valid()) return;
      final response = await send({'op': 'list'});
      if (!valid()) return;
      enabled = response['enabled'] == true;
      jobs = (response['jobs'] as List)
          .cast<Json>()
          .where((j) => !hidden || j['direct'] == true)
          .toList();
      final progress = jobs
          .where((j) => j['done'] > 0)
          .map((j) => "${j['id']}/${j['done']}")
          .join();
      if (last != null && progress != last) await refresh();
      last = progress;
    } catch (e) {
      error = e is ApiFailure ? e.reason : 'Could not read imports.';
    } finally {
      busy = false;
      if (valid()) {
        notify?.call();
        if (jobs.any(_active) && error.isEmpty) {
          pulse = Timer(const Duration(seconds: 4), run);
        }
      }
    }
  }
}

class _Imports extends StatefulWidget {
  const _Imports({
    required this.queue,
    required this.music,
    required this.direct,
  });
  final _Queue queue;
  final bool music, direct;
  @override
  State<_Imports> createState() => _ImportsState();
}

class _ImportsState extends State<_Imports> {
  final link = TextEditingController(), title = TextEditingController();
  String? linkError;
  Timer? accessCheck;
  _Queue get q => widget.queue;
  @override
  void initState() {
    super.initState();
    q.notify = () {
      if (mounted) setState(() {});
    };
    if (q.hidden) {
      accessCheck = Timer.periodic(const Duration(milliseconds: 500), (timer) {
        if (q.valid() || !mounted) return;
        timer.cancel();
        q.pulse?.cancel();
        q.jobs.clear();
        link.clear();
        title.clear();
        final route = ModalRoute.of(context);
        if (route != null && route.isActive) {
          Navigator.of(context).removeRoute(route);
        }
      });
    }
    unawaited(q.run());
  }

  @override
  void dispose() {
    accessCheck?.cancel();
    q.notify = null;
    link.dispose();
    title.dispose();
    super.dispose();
  }

  Future<void> add() async {
    if (q.busy || !q.valid() || (!widget.direct && !q.enabled)) return;
    final raw = link.text.trim();
    final links = directImportLinks(raw);
    if (widget.direct && links.length > 100) {
      setState(() => linkError = 'Paste up to 100 links at a time.');
      return;
    }
    final uri = Uri.tryParse(raw);
    if (widget.direct &&
        links.length <= 1 &&
        (uri == null ||
            uri.scheme != 'https' ||
            uri.host.isEmpty ||
            uri.userInfo.isNotEmpty ||
            raw.contains(RegExp(r'\s')))) {
      setState(
        () => linkError =
            'Enter a public HTTPS file URL without sign-in details.',
      );
      return;
    }
    if (raw.isEmpty) return;
    FocusManager.instance.primaryFocus?.unfocus();
    await q.run(widget.direct ? 'direct' : 'add', raw, title.text.trim(), (
      response,
    ) {
      if (!mounted) return;
      final rejected =
          (response['rejected'] as List?)?.cast<int>() ?? const <int>[];
      setState(() {
        link.text = rejected.map((i) => links[i]).join('\n');
        title.clear();
        final queued = links.length - rejected.length;
        linkError = rejected.isEmpty
            ? null
            : response['full'] == true
            ? '$queued queued. Queue full. Retry remaining links later.'
            : '$queued queued. Check remaining HTTPS links and retry.';
      });
    });
  }

  @override
  Widget build(BuildContext context) {
    final count = widget.direct ? directImportLinks(link.text).length : 0;
    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  q.hidden
                      ? 'Direct URL · Hidden library'
                      : widget.direct
                      ? 'Import from URL'
                      : 'YouTube',
                  style: Theme.of(context).textTheme.titleLarge,
                ),
              ),
              IconButton(
                tooltip: 'Refresh',
                onPressed: q.busy ? null : () => q.run(),
                icon: const Icon(Icons.refresh),
              ),
            ],
          ),
          const SizedBox(height: 12),
          TextField(
            controller: link,
            readOnly: q.busy,
            keyboardType: widget.direct
                ? TextInputType.multiline
                : TextInputType.url,
            maxLines: widget.direct ? 5 : 1,
            minLines: widget.direct ? 2 : 1,
            autocorrect: false,
            enableSuggestions: false,
            enableIMEPersonalizedLearning: false,
            smartQuotesType: SmartQuotesType.disabled,
            smartDashesType: SmartDashesType.disabled,
            onChanged: (_) {
              if (widget.direct || linkError != null) {
                setState(() => linkError = null);
              }
            },
            onSubmitted: (_) => add(),
            decoration: InputDecoration(
              labelText: widget.direct
                  ? 'HTTPS links · one per line (up to 100)'
                  : 'Video or playlist link',
              prefixIcon: const Icon(Icons.link),
              errorText: linkError,
              errorMaxLines: 2,
            ),
          ),
          if (widget.direct && count <= 1) ...[
            const SizedBox(height: 12),
            TextField(
              controller: title,
              readOnly: q.busy,
              decoration: const InputDecoration(labelText: 'Title (optional)'),
              enableIMEPersonalizedLearning: false,
              onSubmitted: (_) => add(),
            ),
          ],
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: q.busy || (!widget.direct && !q.enabled) ? null : add,
            icon: const Icon(
              Icons.cloud_download_outlined,
              semanticLabel: 'Source to Cloud',
            ),
            label: Text(
              count > 1
                  ? (q.hidden
                        ? 'Import $count links to hidden library'
                        : 'Import $count links')
                  : q.hidden
                  ? 'Import to hidden library'
                  : widget.direct
                  ? (widget.music ? 'Import to Music' : 'Import to Cinema')
                  : widget.music
                  ? 'Import MP3'
                  : 'Import video',
            ),
          ),
          const SizedBox(height: 8),
          Text(
            q.hidden
                ? 'Use a public HTTPS video or page with one download link you have permission to import. The video and its progress stay in your hidden library.'
                : widget.direct
                ? 'LifeOS follows redirects and pages with one download link. Use a public ${widget.music ? 'audio' : 'video'} file you have permission to import. No sign-in required. Up to ${widget.music ? '1 GiB' : '16 GiB'}, subject to available storage.'
                : !q.enabled && !q.busy && q.error.isEmpty
                ? 'YouTube imports are unavailable on this server.'
                : 'Links with a playlist ID import the entire list in order. Only import media you have permission to download.',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          if (q.error.isNotEmpty)
            Text(
              q.error,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          if (q.busy && q.jobs.isEmpty) const LinearProgressIndicator(),
          for (final j in q.jobs)
            ListTile(
              leading: const Icon(
                Icons.cloud_outlined,
                semanticLabel: 'Destination · Cloud',
              ),
              contentPadding: EdgeInsets.zero,
              title: Text(
                j['title'],
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(
                [
                  if (j['direct'] == true) 'Direct URL' else 'YouTube',
                  if (j['status'] == 'queued' &&
                      const ['verification', 'rate-limit'].contains(j['error']))
                    'Waiting to retry automatically'
                  else
                    j['status'].toString(),
                  if (j['total'] > 0) "${j['done']} / ${j['total']}",
                  if (j['failed'] > 0) "${j['failed']} failed",
                  if (j['skipped'] > 0) "${j['skipped']} skipped",
                  if (j['direct'] == true && j['error'] == 'unavailable')
                    'Check that the link points to a public, downloadable file.'
                  else if (j['error'] != '')
                    _reasons[j['error']] ?? 'Please try again.',
                ].join(' · '),
              ),
              trailing: PopupMenuButton<String>(
                tooltip: 'Import options',
                enabled: !q.busy,
                onSelected: (action) => q.run(action, j['id']),
                itemBuilder: (_) => [
                  if (_active(j))
                    const PopupMenuItem(value: 'cancel', child: Text('Cancel'))
                  else ...[
                    if (j['status'] != 'complete' &&
                        (q.enabled || j['direct'] == true))
                      const PopupMenuItem(value: 'retry', child: Text('Retry')),
                    const PopupMenuItem(
                      value: 'dismiss',
                      child: Text('Dismiss'),
                    ),
                  ],
                ],
              ),
            ),
        ],
      ),
    );
  }
}
