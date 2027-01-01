part of 'main.dart';

extension _CinemaTransfers on _CinemaState {
  Future<void> manageTransfers() async {
    final revision = generation;
    if (!transfersEnabled) return;
    while (valid(revision)) {
      Future<List<Json>> list(String action, {String? id}) async {
        final data = await call('transfers', {
          'transfer': {'action': action, 'id': ?id},
        });
        return rows(data['jobs'])..sort(
          (a, b) => (a['queuePosition'] as int).compareTo(b['queuePosition']),
        );
      }

      final jobs = await list('list');
      if (!mounted || !valid(revision)) {
        return;
      }
      final form = await showAppSheet<Json>(
        context: context,
        builder: (_) => CinemaTransferQueue(
          initial: jobs,
          valid: () => valid(revision) && transfersEnabled,
          concealed: private,
          refresh: () => list('progress'),
        ),
      );
      if (!valid(revision)) return;
      if (form == null || form.isEmpty) {
        await reload();
        return;
      }
      if (form['failure'] case final Object error) {
        throw error;
      }
      if (form['collection'] case final String collection) {
        await reload();
        if (valid(revision)) {
          redraw(() {
            page = 2;
            selected = '';
            query = '';
            search.clear();
            folderId = collection;
          });
        }
        return;
      }
      final id = form['option'];
      final Json data = {};
      if (id == 'add') {
        final config = await fields(
          'New torrent',
          {},
          (f, r) => [input(f, 'magnet', 'Public magnet link', secret: true)],
          button: 'Start download',
        );
        if (config == null) continue;
        data.addAll({
          'action': 'add',
          'confirm': true,
          'magnet': config['magnet'].toString().trim(),
        });
      } else if (id == 'schedule') {
        final config = await fields(
          'Daily limits',
          {'begin': '00:00', 'end': '00:00', 'down': 0, 'up': 0},
          (f, r) => [
            const Text(
              'Use downloader time. Equal times disable scheduling. Zero rates set quiet hours.',
            ),
            for (final k in ['begin', 'end'])
              input(
                f,
                k,
                k == 'begin' ? 'From' : 'Until',
                check: (v) => RegExp(r'^([01]\d|2[0-3]):[0-5]\d$').hasMatch(v)
                    ? null
                    : 'Use HH:mm',
              ),
            for (final k in ['down', 'up'])
              input(
                f,
                k,
                k == 'down' ? 'Down · KB/s' : 'Up · KB/s',
                keyboard: TextInputType.number,
              ),
          ],
        );
        if (config == null) continue;
        data['action'] = 'schedule';
        for (final k in ['begin', 'end']) {
          final parts = (config[k] as String).split(':');
          data[k] = int.parse(parts[0]) * 60 + int.parse(parts[1]);
        }
        for (final k in ['down', 'up']) {
          data[k] = int.tryParse(config[k].toString()) ?? -1;
        }
      } else {
        final current = await list('list', id: id);
        if (!valid(revision)) {
          return;
        }
        final j = current.where((e) => e['hashString'] == id).firstOrNull;
        if (j == null) {
          continue;
        }
        final files = rows(j['files']);
        final config = await fields(
          j['name'],
          {
            'action': j['status'] == 0
                ? (j['percentDone'] == 1 ? 'verify' : 'resume')
                : 'pause',
            'down': j['downloadLimited'] == true ? j['downloadLimit'] : 0,
            'up': j['uploadLimited'] == true ? j['uploadLimit'] : 0,
            for (int i = 0; i < files.length; i++) 'f$i': j['wanted'][i] == 1,
          },
          (f, rebuild) => [
            if (j['outcomes'] is List) ...[
              for (final (i, file) in files.indexed)
                ListTile(
                  dense: true,
                  leading: Icon(
                    j['outcomes'][i] == 'In library'
                        ? Icons.check_circle_outline
                        : Icons.pending_outlined,
                  ),
                  title: Text(file['name']),
                  subtitle: Text(j['outcomes'][i]),
                ),
            ],
            pick(f, 'action', 'Action', {
              if (files.isNotEmpty && j['autoClean'] != true)
                'cleanup': 'Auto-clean after verified import',
              if (j['autoClean'] == true) 'keep': 'Keep temporary files',
              if (j['status'] == 4 && j['peersConnected'] == 0)
                'discover': 'Retry peer discovery',
              'resume': 'Apply and resume',
              'pause': 'Pause',
              'first': 'Move first',
              'last': 'Move last',
              'verify': 'Verify',
              'cancel': 'Erase staged transfer',
            }, (_) => rebuild()),
            if (f['action'] == 'resume') ...[
              const Text(
                'Use 0 for unlimited speed. Sharing ends automatically at completion.',
              ),
              if (files.isEmpty)
                const Text(
                  'Resume to receive metadata. Pause to select files when metadata arrives.',
                ),
              for (int i = 0; i < files.length; i++)
                Row(
                  children: [
                    const Icon(
                      Icons.cloud_outlined,
                      semanticLabel: 'Destination · Cloud',
                    ),
                    Expanded(
                      child: _toggle(
                        f,
                        'f$i',
                        files[i]['name'],
                        rebuild,
                        caption:
                            "${_fileSize(files[i]['bytesCompleted'])} / ${_fileSize(files[i]['length'])}",
                      ),
                    ),
                  ],
                ),
              for (final k in ['down', 'up'])
                input(
                  f,
                  k,
                  k == 'down' ? 'Down · KB/s' : 'Up · KB/s',
                  keyboard: TextInputType.number,
                ),
            ],
          ],
          button: 'Apply',
        );
        if (!valid(revision)) return;
        if (config == null) continue;
        final op = config['action'];
        if (op == 'cleanup') {
          if (!mounted) return;
          if (!await confirm(
            context,
            'Auto-clean this transfer?',
            'Erase temporary copies only when every file is verified and in Cinema. Mixed or incomplete transfers stay here.',
            proceed: 'Enable',
          )) {
            continue;
          }
        }
        if (op == 'cancel') {
          if (!mounted) return;
          if (!await confirm(
            context,
            'Cancel and erase staged transfer?',
            'Imported titles will remain.',
            proceed: 'Erase',
          )) {
            continue;
          }
        }
        data.addAll({
          'action': op,
          'id': id,
          'confirm': true,
          'wanted': [
            for (int i = 0; i < files.length; i++)
              if (config['f$i'] == true) i,
          ],
          for (final k in ['down', 'up'])
            k: int.tryParse(config[k].toString()) ?? -1,
        });
      }
      if (!valid(revision)) return;
      await call('transfers', {'transfer': data});
    }
  }
}

class CinemaTransferQueue extends StatefulWidget {
  const CinemaTransferQueue({
    super.key,
    required this.initial,
    this.concealed = false,
    required this.refresh,
    required this.valid,
  });
  final List<Json> initial;
  final bool concealed;
  final Future<List<Json>> Function() refresh;
  final bool Function() valid;
  @override
  State<CinemaTransferQueue> createState() => _CinemaTransferQueueState();
}

class _CinemaTransferQueueState extends State<CinemaTransferQueue>
    with WidgetsBindingObserver {
  late List<Json> jobs = widget.initial;
  Timer? timer;
  bool fetching = false;
  bool get foreground =>
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    schedule();
  }

  @override
  void dispose() {
    timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    timer?.cancel();
    if (state == AppLifecycleState.resumed) {
      unawaited(update());
    }
  }

  void schedule() {
    timer?.cancel();
    if (foreground &&
        jobs.any(
          (j) =>
              j['status'] != 0 ||
              j['error'] == 0 && j['percentDone'] == 1 && j['phase'] != 'done',
        )) {
      timer = Timer(const Duration(seconds: 6), update);
    }
  }

  void choose(Json value) {
    if (mounted && ModalRoute.of(context)?.isCurrent == true) {
      timer?.cancel();
      Navigator.pop(context, value);
    }
  }

  Future<void> update() async {
    timer?.cancel();
    if (fetching || !mounted || !foreground) {
      return;
    }
    if (!widget.valid()) {
      choose({});
      return;
    }
    fetching = true;
    try {
      final current = await widget.refresh();
      if (!mounted) {
        return;
      }
      if (!widget.valid()) {
        choose({});
        return;
      }
      setState(() => jobs = current);
      schedule();
    } catch (e) {
      if (mounted) {
        choose({'failure': e});
      }
    } finally {
      fetching = false;
    }
  }

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Expanded(child: Text('Torrent downloads', style: headline)),
            IconButton(
              tooltip: 'Refresh',
              onPressed: update,
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
        if (jobs.isEmpty)
          const Text('Videos are added to a private collection automatically.'),
        for (final j in jobs) _transfer(j),
        gap(),
        FilledButton.icon(
          onPressed: () => choose({'option': 'add'}),
          icon: const Icon(Icons.add_link),
          label: const Text('Add magnet'),
        ),
        if (!widget.concealed)
          TextButton(
            onPressed: () => choose({'option': 'schedule'}),
            child: const Text('Daily bandwidth schedule'),
          ),
      ],
    ),
  );
  Widget _transfer(Json j) {
    const states = [
      'Paused',
      'Waiting to verify',
      'Verifying',
      'Queued',
      'Receiving',
      'Waiting to share',
      'Sharing',
    ];
    final double percent = (j['percentDone'] as num).toDouble().clamp(0.0, 1.0);
    final int remaining = j['leftUntilDone'] ?? 0,
        rate = j['rateDownload'] ?? 0;
    final ready = j['ready'] == true;
    final int imported = j['imported'] ?? 0;
    final done = j['phase'] == 'done';
    final String? group = j['collection'];
    final running = j['status'] == 4;
    final label = j['stageFull'] == true
        ? 'Torrent storage full'
        : j['error'] != 0
        ? 'Transfer issue'
        : ready
        ? done
              ? imported == 0
                    ? 'No supported videos'
                    : imported == 1
                    ? '1 video in library'
                    : '$imported videos in library'
              : j['phase'] == 'storage'
              ? 'Storage full · retrying automatically'
              : j['phase'] == 'retry'
              ? 'Waiting to retry'
              : 'Adding videos…'
        : j['status'] == 0 && percent == 1
        ? 'Verifying'
        : running && j['metadataPercentComplete'] != 1
        ? j['peersConnected'] == 0
              ? 'Waiting for peers'
              : 'Finding files'
        : states[j['status']];
    final minutes =
        running &&
            rate > 0 &&
            remaining > 0 &&
            j['metadataPercentComplete'] == 1 &&
            j['error'] == 0
        ? (remaining / rate / 60).ceil()
        : 0;
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 6),
      child: Padding(
        padding: const EdgeInsets.all(15),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                const Icon(
                  Icons.cloud_outlined,
                  semanticLabel: 'Destination · Cloud',
                ),
                gapX(),
                Expanded(child: Text(j['name'], style: labelStyle)),
              ],
            ),
            Text(
              ready ? label : '$label · ${(percent * 100).floor()}%',
              style: muted,
            ),
            if (running &&
                j['peersConnected'] == 0 &&
                j['error'] == 0 &&
                j['stageFull'] != true)
              Text(
                j['metadataPercentComplete'] != 1
                    ? 'Waiting for a peer to share the file list. Discovery continues automatically.'
                    : 'No peer is currently sharing data with this transfer. Discovery continues automatically.',
                style: muted,
              ),
            if (ready && !done)
              Text(
                '$imported in library · ${j["retryIn"] != null ? "Retry in ${j['retryIn']}s" : "Importing verified files"}',
                style: muted,
              ),
            if (j['autoClean'] == true)
              Text('Auto-clean on · Mixed transfers stay here', style: muted),
            if (!ready) ...[
              const SizedBox(height: 10),
              LinearProgressIndicator(
                value: percent,
                borderRadius: BorderRadius.circular(8),
              ),
              const SizedBox(height: 10),
              Text(
                [
                  "Queue ${j['queuePosition'] + 1}",
                  if (running)
                    "↓ ${_fileSize(rate)}/s · ↑ ${_fileSize(j['rateUpload'])}/s",
                  if (remaining > 0) '${_fileSize(remaining)} left',
                  if (minutes > 0)
                    minutes < 60
                        ? 'About $minutes min'
                        : 'About ${minutes ~/ 60} h${minutes % 60 == 0 ? '' : ' ${minutes % 60} min'}',
                ].join(' · '),
                style: muted,
              ),
            ],
            if (j['stageAvailable'] != null)
              Text(
                [
                  if (running && j['peersConnected'] != null)
                    "${j['peersConnected']} peers",
                  "${_fileSize(j['stageAvailable'])} free for torrents",
                  if (j['stageAvailable'] < 1073741824) 'Verified imports free space automatically. Check unfinished transfers.',
                ].join(' · '),
                style: muted,
              ),
            if ((j['skipped'] ?? 0) > 0)
              Text("${j['skipped']} unsupported", style: muted),
            if (ready && imported > 0 && group != null)
              FilledButton.icon(
                icon: const Icon(Icons.folder_open_outlined),
                onPressed: () => choose({'collection': group}),
                label: const Text('View collection'),
              ),
            TextButton(
              onPressed: () => choose({'option': j['hashString']}),
              child: const Text('Files and controls'),
            ),
          ],
        ),
      ),
    );
  }
}
