part of 'main.dart';

String _serverBytes(num? n) {
  if (n == null) return _t('Not reported');
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  var i = 0;
  var value = n.toDouble();
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i++;
  }
  return '${NumberFormat('#,##0.##').format(value)} ${units[i]}';
}

String _serviceTime(int? s) {
  if (s == null) return _t('Not reported');
  final parts = [
    if (s >= 86400) '${s ~/ 86400}d',
    if (s ~/ 3600 % 24 != 0) '${s ~/ 3600 % 24}h',
    if (s ~/ 60 % 60 != 0) '${s ~/ 60 % 60}m',
    if (s % 60 != 0 || s == 0) '${s % 60}s',
  ];
  return parts.take(2).join(' ');
}

class _ServerStatus extends StatefulWidget {
  const _ServerStatus(this.api, this.picker, this.logout);
  final LedgerApi api;
  final VoidCallback picker;
  final Future<void> Function() logout;
  @override
  State<_ServerStatus> createState() => _ServerStatusState();
}

class _ServerStatusState extends _SessionPage<_ServerStatus> {
  @override
  LedgerApi get api => widget.api;
  @override
  Future<void> logout() => widget.logout();
  @override
  String endpoint(String cursor) => 'v1/settings/server';
  Future<void> storageSheet(Json row, String title) async {
    final previous = (row['limitBytes'] ?? 0) ~/ 1048576;
    final f = <String, dynamic>{if (previous > 0) 'limitMB': previous};
    final key = GlobalKey<FormState>();
    final value = await showAppSheet<int>(
      context: context,
      builder: (c) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        child: Form(
          key: key,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text('$title storage', style: heading),
              gap(),
              input(
                f,
                'limitMB',
                'Shared limit in MiB',
                keyboard: TextInputType.number,
                check: (v) {
                  final n = int.tryParse(v);
                  return n == null || n < 1 || n > 1048576
                      ? 'Enter 1 to 1,048,576 MiB'
                      : null;
                },
              ),
              Text(
                '1,024 MiB equals 1 GiB. Lower limits can stop new uploads. Existing files stay available.',
                style: muted,
              ),
              gap(),
              FilledButton(
                onPressed: () {
                  if (key.currentState!.validate()) {
                    Navigator.pop(c, int.parse(f['limitMB'].toString()));
                  }
                },
                child: const Text('Save limit'),
              ),
              TextButton(
                onPressed: () => Navigator.pop(c, 0),
                child: const Text('Use server default'),
              ),
            ],
          ),
        ),
      ),
    );
    if (value == null || !sessionActive) {
      return;
    }
    try {
      await api.post('v1/settings/server/storage', {
        'app': row['app'],
        'previousMB': previous,
        'limitMB': value,
        'reset': value == 0,
      });
      await load();
    } catch (e) {
      await fail(e);
    }
  }

  String storageTitle(Json row) => _t(switch (row['app']) {
    'health' => 'Health',
    'mind' => 'Health · Wellbeing',
    'research' => 'Academy · Archived papers',
    'atlas' => 'Games · Geography',
    'mesh' => 'Shield · Mesh',
    'markets' => 'Work Lab · Markets',
    'forecasts' => 'Work Lab · Forecasts',
    _ => _appLabels[row['app']] ?? row['app'],
  });

  @override
  Widget build(BuildContext context) {
    final data = result;
    String stamp(String key) =>
        data[key] == null ? _t('Not reported') : _overrideStamp(data[key]);
    final int? cpu = data['cpuMillis'];
    final num? free = data['diskAvailableBytes'],
        total = data['diskTotalBytes'];
    final String rev = data['revision'] ?? '';
    final limits = rows(data['limits'])
        .where((row) => !_uncappedAcademyApps.contains(row['app']));
    final Json? sample = data['responses'];
    String milliseconds(dynamic value) =>
        value == null ? _t('Not reported') : '$value ms';
    return Scaffold(
      appBar: AppBar(
        title: Text(_t('Server')),
        actions: appActions(context),
        bottom: appUpdate(context),
      ),
      bottomNavigationBar: appDock(widget.picker),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            progress,
            if (sessionActive && data.isNotEmpty) ...[
              section(_t('Server status'), [
                pair(_t('Last checked'), stamp('sampledAt')),
                pair(_t('Uptime'), _serviceTime(data['uptimeSeconds'])),
                pair(
                  _t('CPU time'),
                  _serviceTime(cpu == null ? null : cpu ~/ 1000),
                ),
                pair(_t('Heap memory'), _serverBytes(data['heapBytes'])),
                pair(
                  _t('Release channel'),
                  data['channel'] == 'stable'
                      ? _t('Stable')
                      : data['channel'] ?? '—',
                ),
                pair(
                  _t('Revision'),
                  rev.substring(0, math.min(12, rev.length)),
                ),
                pair(
                  _t('Database connections'),
                  '${data["connections"]} / ${data["maxConnections"]}',
                ),
                Align(
                  alignment: AlignmentDirectional.centerEnd,
                  child: TextButton.icon(
                    onPressed: () => load(),
                    icon: const Icon(Icons.refresh),
                    label: Text(_t('Refresh')),
                  ),
                ),
              ]),
              if (sample != null)
                section(_t('API performance'), [
                  pair(
                    _t('Recent responses'),
                    '${sample["count"]} / ${sample["capacity"]}',
                  ),
                  pair(_t('Median time'), milliseconds(sample['p50Millis'])),
                  pair(
                    _t('95th percentile'),
                    milliseconds(sample['p95Millis']),
                  ),
                  pair(_t('Request errors (4xx)'), '${sample["clientErrors"]}'),
                  pair(_t('Server errors (5xx)'), '${sample["serverErrors"]}'),
                  Text(
                    _t(
                      'Times cover successful JSON responses. Health checks and streaming are excluded.',
                    ),
                    style: muted,
                  ),
                ]),
              section(_t('Temporary disk'), [
                pair(
                  _t('Available space'),
                  total == null || free == null
                      ? _t('Not reported')
                      : '${_serverBytes(free)} / ${_serverBytes(total)}',
                ),
                if (total != null && total > 0 && free != null)
                  LinearProgressIndicator(value: free / total),
              ]),
              section(_t('HTTP traffic'), [
                pair(_t('Received'), _serverBytes(data['receivedBytes'])),
                pair(_t('Sent'), _serverBytes(data['sentBytes'])),
                Text(
                  _t('Since the server started, including HTTP headers.'),
                  style: muted,
                ),
              ]),
              section(_t('Recovery'), [
                pair(_t('Last backup'), stamp('backupAt')),
                pair(_t('Last restore test'), stamp('restoreTestAt')),
              ]),
              section(_t('App storage limits'), [
                Text(
                  _t(
                    'Shared upload capacity. Individual allowances may be smaller.',
                  ),
                  style: muted,
                ),
                for (final row in limits)
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(storageTitle(row)),
                    subtitle: Text(
                      row['limitBytes'] == null
                          ? _t('Invalid configuration')
                          : _serverBytes(row['limitBytes']),
                    ),
                    trailing: const Icon(Icons.edit_outlined),
                    onTap: () => storageSheet(row, storageTitle(row)),
                  ),
              ]),
            ],
          ],
        ),
      ),
    );
  }
}
