part of 'main.dart';

class _PriceJobs extends StatefulWidget {
  const _PriceJobs({
    required this.home,
    required this.item,
    required this.current,
  });
  final _DashboardState home;
  final Json item;
  final bool Function() current;
  @override
  State<_PriceJobs> createState() => _PriceJobsState();
}

class _PriceJobsState extends _FinancePage<_PriceJobs> {
  _DashboardState get home => widget.home;
  Json get item => widget.item;
  @override
  LedgerApi get api => home.api;
  @override
  bool get sessionActive => mounted && widget.current() && super.sessionActive;
  @override
  Future<void> logout() => home.signOut();
  @override
  String endpoint(String cursor) =>
      _finance("instruments/${item['id']}/backfills");
  bool get manage =>
      home.owner && result['enabled'] == true && result['canManage'] == true;
  bool busy = false;
  final keys = <String, String>{};
  Future<void> queue() async {
    if (!sessionActive || !manage) return;
    final saved = await home.edit(
      'Request price history',
      {'from': marketStart('1Y', DateTime.now()), 'to': day(), 'basis': 'raw'},
      (context, f, rebuild) => [
        section("${item['ticker']} · ${item['venue']}", [
          dateInput(context, f, 'from', 'First date', rebuild),
          dateInput(context, f, 'to', 'Last date', rebuild),
          pick(f, 'basis', 'Price basis', {
            'raw': 'Raw',
            if (item['kind'] == 'stock') 'adjusted': 'Adjusted',
          }, (_) => rebuild()),
          Text(
            'Request up to 3,660 days through today at the listing venue. The server downloads prices using its configured source.',
            style: muted,
          ),
        ]),
      ],
      (f) async {
        final start = DateTime.parse("${f['from']}T00:00:00Z"),
            end = DateTime.parse("${f['to']}T00:00:00Z");
        if (start.isAfter(end) || end.difference(start).inDays >= 3660) {
          throw const ApiFailure('Choose 1 to 3,660 days.');
        }
        if (!sessionActive || !manage) return;
        final key = keys.putIfAbsent(jsonEncode(f), requestKey);
        await api.post(endpoint(''), f, key: key);
        keys.remove(jsonEncode(f));
      },
      button: 'Queue request',
      reloadOnSave: false,
    );
    if (saved && sessionActive) await load();
  }

  Future<void> update(Json job, String action) async {
    if (!sessionActive || !manage || busy) return;
    if (action == 'restart' &&
        !await confirm(
          context,
          'Restart this job?',
          'Restart from the first page using the configured provider. This may use additional daily requests.',
          proceed: 'Restart',
        )) {
      return;
    }
    if (!sessionActive) return;
    setState(() => busy = true);
    try {
      final url = "${endpoint('')}/${job['id']}";
      final body = <String, dynamic>{
        'version': job['version'],
        'action': action,
      };
      final key = keys.putIfAbsent('$url/${jsonEncode(body)}', requestKey);
      final next = await api.post(url, body, key: key);
      if (sessionActive) setState(() => result = next);
    } catch (e) {
      if (!sessionActive) return;
      if (e is ApiFailure && e.code == 409) await load();
      await fail(e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget jobPanel(Json job) {
    final status = job['state'];
    return section("${titleCase(status)} · ${job['basis']}", [
      Text("${job['from']} → ${job['to']}", style: muted),
      for (final label in const {
        'source': 'Source',
        'pages': 'Pages',
        'attempts': 'Attempts',
        'rows': 'Rows',
        'added': 'Added',
        'unchanged': 'Unchanged',
        'corrections': 'Corrections',
        'first': 'First price',
        'last': 'Last price',
      }.entries)
        if (job[label.key] != null) pair(label.value, "${job[label.key]}"),
      if (job['updatedAt'] != null)
        pair('Updated', _overrideStamp(job['updatedAt'])),
      if (job['retryAt'] != null)
        pair('Next attempt', _overrideStamp(job['retryAt'])),
      if ((job['issue'] ?? '') != '')
        Text(job['issue'], style: TextStyle(color: amber)),
      if ((job['checksum'] ?? '') != '')
        SelectableText(job['checksum'], style: muted),
      if (manage && status != 'complete')
        Wrap(
          children: [
            for (final action
                in status == 'paused' ? ['resume', 'restart'] : ['pause'])
              TextButton(
                onPressed: busy ? null : () => update(job, action),
                child: Text(titleCase(action)),
              ),
          ],
        ),
    ]);
  }

  @override
  Widget build(BuildContext context) {
    if (!sessionActive) return const SizedBox.shrink();
    final jobs = rows(result['jobs']);
    return Scaffold(
      appBar: AppBar(
        title: Text(_t('Historical downloads')),
        actions: [
          IconButton(
            tooltip: 'Refresh jobs',
            icon: const Icon(Icons.refresh),
            onPressed: fetching || busy ? null : () => load(),
          ),
        ],
      ),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView.builder(
              padding: const EdgeInsets.all(16),
              itemCount: jobs.length + 1,
              itemBuilder: (_, i) {
                if (i > 0) return jobPanel(jobs[i - 1]);
                return section(item['ticker'], [
                  progress,
                  if (!fetching && error == null) ...[
                    if (result['source'] != null)
                      pair(_t('Provider'), result['source']),
                    if (result['dailyLimit'] != null)
                      pair(
                        'Daily usage',
                        "${result['used']} of ${result['dailyLimit']}",
                      ),
                    if (result['nextAt'] != null)
                      pair('Next request', _overrideStamp(result['nextAt'])),
                    if (result['enabled'] != true)
                      Text(
                        result['reason'] ?? 'No history provider is enabled.',
                        style: muted,
                      ),
                    if (manage)
                      actionButton(
                        'Request price history',
                        Icons.cloud_download_outlined,
                        busy ? null : queue,
                      ),
                    if (jobs.isEmpty) empty('No downloads scheduled.'),
                  ],
                ]);
              },
            ),
          ),
        ),
      ),
    );
  }
}
