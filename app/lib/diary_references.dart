part of 'main.dart';

Future<Json?> pickDiaryReference(
  BuildContext context,
  LedgerApi api,
  String day, {
  String? source,
}) => showDialog<Json>(
  context: context,
  builder: (_) => _DiaryReferences(api, day, source),
);

class _DiaryReferences extends StatefulWidget {
  const _DiaryReferences(this.api, this.day, this.source);
  final String? source;
  final LedgerApi api;
  final String day;
  @override
  State<_DiaryReferences> createState() => _DiaryReferencesState();
}

class _DiaryReferencesState extends State<_DiaryReferences>
    with WidgetsBindingObserver {
  late final session = widget.api.token;
  String source = '', message = '', cursor = '', filter = '';
  bool busy = false;
  int generation = 0;
  final options = <Json>[];
  bool get valid =>
      mounted && session.isNotEmpty && widget.api.token == session;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    if (widget.source != null) unawaited(load(widget.source!));
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      reset();
    }
  }

  void reset() {
    if (!mounted) return;
    if (widget.source != null) {
      generation++;
      options.clear();
      Navigator.of(context).pop();
      return;
    }
    setState(() {
      generation++;
      busy = false;
      source = message = cursor = filter = '';
      options.clear();
    });
  }

  Future<bool> accessible(String app) async {
    final access = app == 'cinema'
        ? await widget.api.cinema('access')
        : await widget.api.post('v1/$app/access', {});
    return valid && access['allowed'] != false && access['locked'] == false;
  }

  Future<void> load(String app, {Json? pick}) async {
    if (busy || !valid) return;
    final stamp = ++generation;
    setState(() {
      source = app;
      busy = true;
      message = '';
    });
    try {
      if (!await accessible(app == 'location' ? 'daily' : app)) {
        throw const ApiFailure('Unlock this app before adding a reference.');
      }
      if (!mounted || !valid || generation != stamp) return;
      if (pick != null) {
        Navigator.pop(context, pick);
        return;
      }
      final api = widget.api;
      final choices = <Json>[];
      void add(String title, String detail, [String id = '']) {
        if (title.trim().isEmpty) return;
        String clipped(String s, int n) =>
            String.fromCharCodes(s.runes.take(n));
        choices.add({
          'app': app,
          'id': id.isEmpty ? '${widget.day}/$title' : id,
          'title': clipped(title, 128),
          'detail': clipped(detail, 500),
        });
      }

      String next = '';
      if (app == 'location') {
        final page = await api.post('v1/daily/journey', {'op': 'place-names'});
        for (final name in (page['names'] as List).whereType<String>()) {
          add(name, 'Saved place');
        }
      } else if (app == 'cinema' || app == 'music') {
        final args = <String, dynamic>{if (cursor.isNotEmpty) 'cursor': cursor};
        // Never pass a hidden-library grant or request personal scope.
        final page = app == 'cinema'
            ? await api.cinema('library', body: args)
            : await api.post('v1/music/library', args);
        next = page['nextCursor'] ?? '';
        for (final item in rows(page['items'])) {
          if (app == 'cinema') {
            if (item['purpose'] == 'video' &&
                item['state'] == 'ready' &&
                item['hidden'] != true &&
                item['personal'] != true) {
              add(item['metadata']?['title'] ?? '', 'Cinema', item['id']);
            }
          } else if (['track', 'episode'].contains(item['kind'])) {
            add(
              item['data']?['title'] ?? '',
              item['data']?['artist'] ?? 'Music',
              item['id'],
            );
          }
        }
      } else {
        final zone = windowsClient
            ? api.preferences.value['timeZone']
            : await _healthPlatform.invokeMethod<String>('zone');
        if (!valid || generation != stamp) return;
        final args = <String, dynamic>{
          'day': widget.day,
          'days': 1,
          'zone': zone == null || zone == '' ? 'UTC' : zone,
          if (app == 'daily') 'separate': true,
        };
        final result = await api.post(
          app == 'daily' ? 'v1/daily/board' : 'v1/health/snapshot',
          args,
        );
        final data = app == 'daily' ? result['report'] : result;
        final Json values =
            rows(data?['days'])
                .where((row) => row['day'] == widget.day)
                .firstOrNull?['values'] ??
            <String, dynamic>{};
        String value(String key) => _healthValue(number(values[key]));
        if (app == 'health') {
          if (values['steps'] != null) add('Steps', '${value('steps')} steps');
          final nutrition = [
            for (final k in ['kcal', 'protein', 'carbs', 'fat'])
              if (values[k] != null)
                '${value(k)}${k == 'kcal' ? ' kcal' : ' g $k'}',
          ];
          if (nutrition.isNotEmpty) add('Nutrition', nutrition.join(' · '));
          if (values['exercise'] != null) {
            add('Exercise', '${value('exercise')} min');
          }
        } else {
          for (final key in ['focus', 'work', 'screen', 'tracked']) {
            if (values[key] != null) {
              add(
                '${toBeginningOfSentenceCase(key)} time',
                '${value(key)} min',
              );
            }
          }
          for (final span in rows(data?['timeline'])) {
            if (span['category'] != 'Focus' || span['planned'] == true) {
              continue;
            }
            final minutes =
                ((number(span['end']) - number(span['start'])) / 60000).round();
            if (minutes > 0) {
              add(
                'Focus session',
                [
                  if ((span['label'] ?? '') != '') span['label'],
                  '$minutes min',
                ].join(' · '),
                "focus/${span['start']}/${span['end']}",
              );
            }
          }
        }
      }
      if (!valid || generation != stamp) return;
      options.addAll(choices);
      cursor = next;
    } catch (e) {
      if (!mounted || stamp != generation) return;
      options.clear();
      cursor = '';
      message = reason(e);
    } finally {
      if (mounted && stamp == generation) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final items = options
        .where(
          (e) => '${e['title']} ${e['detail']}'.toLowerCase().contains(filter),
        )
        .toList();
    return AlertDialog(
      insetPadding: const EdgeInsets.all(16),
      title: Row(
        children: [
          if (source.isNotEmpty && widget.source == null)
            IconButton(
              onPressed: reset,
              tooltip: 'Back',
              icon: const Icon(Icons.arrow_back),
            ),
          Expanded(
            child: Text(
              source == 'location'
                  ? 'Saved places'
                  : _appLabels[source] ?? 'Add a reference',
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 460,
        height: 390,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('Save a private snapshot for ${widget.day}', style: muted),
            gap(12),
            if (source == 'music' || source == 'cinema' || source == 'location')
              TextField(
                key: ValueKey(source),
                onChanged: (v) =>
                    setState(() => filter = v.trim().toLowerCase()),
                decoration: const InputDecoration(
                  prefixIcon: Icon(Icons.search),
                  hintText: 'Search',
                ),
              ),
            if (busy) const LinearProgressIndicator(),
            Expanded(
              child: ListView.builder(
                itemCount: source.isEmpty && widget.source == null
                    ? 4
                    : items.length + 1,
                itemBuilder: (context, i) {
                  if (source.isEmpty && widget.source == null) {
                    final app = ['music', 'cinema', 'health', 'daily'][i];
                    return ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: appIcon(app),
                      title: Text(_appLabels[app]!),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => load(app),
                    );
                  }
                  if (i == items.length) {
                    if (busy) return const SizedBox.shrink();
                    if (message.isNotEmpty) return Text(message);
                    return Column(
                      children: [
                        if (items.isEmpty)
                          Padding(
                            padding: const EdgeInsets.all(12),
                            child: Text(
                              filter.isNotEmpty
                                  ? 'No matches on these pages.'
                                  : 'No entries here yet.',
                            ),
                          ),
                        if (cursor.isNotEmpty)
                          TextButton(
                            onPressed: () => load(source),
                            child: const Text('Load more'),
                          ),
                      ],
                    );
                  }
                  final item = items[i];
                  return ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(item['title']),
                    subtitle: Text(item['detail']),
                    trailing: const Icon(Icons.add_circle_outline),
                    onTap: busy ? null : () => load(source, pick: item),
                  );
                },
              ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
      ],
    );
  }
}
