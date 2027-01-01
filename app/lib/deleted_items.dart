import 'dart:async';

import 'app_material.dart';

import 'api.dart';

Future<bool> deletedItems(
  BuildContext context,
  LedgerApi api,
  String app,
) async {
  final rev = api.accessRevision;
  var changed = false;
  if (api.obscured.value || api.token.isEmpty) {
    return false;
  }
  await showDialog<void>(
    context: context,
    builder: (_) => _DeletedItems(
      api: api,
      revision: rev,
      app: app,
      onChange: () => changed = true,
    ),
  );
  return changed && api.accessRevision == rev && !api.obscured.value;
}

class _DeletedItems extends StatefulWidget {
  const _DeletedItems({
    required this.api,
    required this.app,
    required this.revision,
    required this.onChange,
  });
  final LedgerApi api;
  final String app;
  final int revision;
  final VoidCallback onChange;
  @override
  State<_DeletedItems> createState() => _BinState();
}

class _BinState extends State<_DeletedItems> {
  Json? data;
  bool busy = false;
  String error = '', confirm = '';
  Timer? timer;
  bool get authorized =>
      mounted &&
      !widget.api.obscured.value &&
      widget.api.accessRevision == widget.revision &&
      widget.api.token.isNotEmpty;
  @override
  void initState() {
    super.initState();
    widget.api.obscured.addListener(guard);
    timer = Timer.periodic(const Duration(seconds: 1), (_) => guard());
    unawaited(request());
  }

  void guard() {
    if (!mounted || authorized) {
      return;
    }
    timer?.cancel();
    final route = ModalRoute.of(context);
    if (route != null && route.isActive) {
      Navigator.of(context).removeRoute(route);
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    widget.api.obscured.removeListener(guard);
    super.dispose();
  }

  Future<void> request([String op = 'list', String? id]) async {
    if (busy || !authorized) {
      return;
    }
    setState(() {
      busy = true;
      error = '';
      confirm = '';
    });
    Future<Json> send(String name) => widget.api.post('v1/settings/recovery', {
      'op': name,
      'app': widget.app,
      if (name != 'list') ...{'id': id, 'confirm': true},
    });
    try {
      if (op != 'list') {
        await send(op);
        if (!authorized) {
          return;
        }
        widget.onChange();
        data = null;
      }
      final result = await send('list');
      if (authorized) {
        data = result;
      }
    } catch (e) {
      if (!authorized) {
        return;
      }
      if (e is ApiFailure && [401, 403, 423].contains(e.code)) {
        data = null;
      }
      error = e is ApiFailure
          ? e.reason
          : 'Could not refresh deleted items. Check your connection and retry.';
    } finally {
      if (authorized) {
        setState(() => busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final items = (data?['items'] as List? ?? []).cast<Json>();
    return AlertDialog(
      scrollable: true,
      title: const Text('Recently deleted'),
      content: SizedBox(
        width: 470,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (busy) const LinearProgressIndicator(),
            if (error.isNotEmpty) Text(error),
            if (authorized && data != null) ...[
              if (items.isEmpty) const Text('Nothing to restore.'),
              for (final row in items)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 10),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        row['title'],
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      Text(row['detail']),
                      Text(
                        'Expires ${MaterialLocalizations.of(context).formatMediumDate(DateTime.parse(row['created']).add(Duration(days: data!['days'])).toLocal())}',
                      ),
                      if (confirm == row['id'])
                        const Text(
                          'Delete this copy and earlier versions permanently?',
                        ),
                      Wrap(
                        spacing: 8,
                        children: [
                          if (confirm == row['id'])
                            TextButton(
                              onPressed: () => setState(() => confirm = ''),
                              child: const Text('Cancel'),
                            )
                          else
                            TextButton(
                              onPressed: busy
                                  ? null
                                  : () => request('restore', row['id']),
                              child: const Text('Restore'),
                            ),
                          TextButton(
                            onPressed: busy
                                ? null
                                : () => confirm == row['id']
                                      ? request('purge', row['id'])
                                      : setState(() => confirm = row['id']),
                            child: Text(
                              confirm == row['id']
                                  ? 'Delete forever'
                                  : 'Delete',
                              style: TextStyle(
                                color: Theme.of(context).colorScheme.error,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
            ],
          ],
        ),
      ),
      actions: [
        if (error.isNotEmpty)
          TextButton(
            onPressed: busy ? null : () => request(),
            child: const Text('Refresh'),
          ),
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Done'),
        ),
      ],
    );
  }
}
