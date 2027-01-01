import 'dart:async';

import 'app_material.dart';

import 'package:flutter/services.dart';
import 'package:qr_flutter/qr_flutter.dart';

import 'api.dart';

class MediaRoom {
  MediaRoom(
    this.title,
    this.send,
    this.sample,
    this.sync, {
    this.onEntered,
    this.onRevoked,
  });
  final VoidCallback? onEntered;
  final Future<void> Function()? onRevoked;
  final String title;
  final Future<Json> Function(Json) send;
  final Json Function() sample;
  final Future<void> Function(Json) sync;
  final view = ValueNotifier<Json>({});
  bool get hosting => view.value['host'] == true;
  bool disposed = false, busy = false;
  Timer? clock;
  String error = '';
  int generation = 0;
  bool get joined => view.value['code'] != null;
  Future<void> pending = Future.value();
  int queued = 0;
  Future<void> command(
    String action, {
    String code = '',
    String reaction = '',
    String item = '',
  }) {
    final background = action == 'poll' || action == 'publish';
    if (disposed ||
        (background && queued > 0) ||
        (queued > 0 && (action == 'start' || action == 'join'))) {
      return Future.value();
    }
    final stamp = generation;
    queued++;
    return pending = pending
        .then((_) async {
          if (disposed || generation != stamp) {
            return;
          }
          final state = view.value;
          if (action == 'join' && code.trim().isEmpty) {
            error = 'Enter a room code to join.';
            view.value = Json.of(state);
            return;
          }
          final snapshot = sample();
          final publish = action == 'publish' && snapshot['ready'] != false;
          bool received = false;
          try {
            final response = await send({
              'action': action == 'publish' && !publish ? 'poll' : action,
              'code': state['code'] ?? code.trim(),
              'reaction': reaction,
              'revision': state['revision'] ?? 0,
              'ready':
                  snapshot['ready'] == true &&
                  (action == 'start' || snapshot['item'] == state['item']),
              if (action == 'seek') 'position': snapshot['position'],
              if (action == 'start' || publish) ...snapshot,
              if (action == 'vote') 'item': item,
            }).timeout(Duration(seconds: background ? 3 : 8));
            if (disposed || stamp != generation) {
              return;
            }
            received = true;
            error = '';
            if (action == 'leave') {
              reset();
              return;
            }
            final entering = !joined;
            view.value = response;
            if (entering && joined) {
              onEntered?.call();
            }
            clock ??= Timer.periodic(
              const Duration(milliseconds: 1000),
              (_) => unawaited(command(hosting ? 'publish' : 'poll')),
            );
            if (!hosting || response['apply'] == true) {
              await sync(response);
            }
          } catch (e) {
            if (disposed || stamp != generation) {
              return;
            }
            final status = e is ApiFailure ? e.code : 0;
            if (action == 'leave') {
              reset();
              return;
            }
            error = received
                ? 'Could not play the shared item. Check playback and retry.'
                : switch (status) {
                    400 => 'Choose an available household item first.',
                    401 || 403 || 423 => 'Room or media access was revoked. Unlock the app and check sharing.',
                    404 =>
                      action == 'join'
                          ? 'This code is invalid or expired.'
                          : 'The host ended this room or its code expired.',
                    409 => 'The room changed. Reconnecting…',
                    412 => 'Choose Play here before entering a shared room.',
                    _ =>
                      joined
                          ? 'Connection interrupted. Reconnecting…'
                          : 'The room service is unavailable. Try again.',
                  };
            if ((status == 401 || status == 403 || status == 423) && joined) {
              reset(keepError: true);
              await onRevoked?.call().catchError((Object _) {});
              return;
            }
            if (!received &&
                (status == 401 ||
                    status == 403 ||
                    status == 423 ||
                    status == 404)) {
              reset(keepError: true);
            } else {
              view.value = Json.of(view.value);
            }
          }
        })
        .whenComplete(() {
          queued--;
        });
  }

  void reset({bool keepError = false}) {
    generation++;
    clock?.cancel();
    clock = null;
    if (!keepError) {
      error = '';
    }
    if (!disposed) {
      view.value = {};
    }
  }

  void dispose() {
    if (joined) {
      unawaited(
        send({'action': 'leave', 'code': view.value['code']})
            .then<void>((_) {})
            .catchError((Object _) {}),
      );
    }
    disposed = true;
    reset();
    view.dispose();
  }

  Widget button(
    BuildContext context, {
    Map<String, String>? tracks,
    Future<void> Function(String)? play,
  }) => ValueListenableBuilder<Json>(
    valueListenable: view,
    builder: (_, data, child) => IconButton(
      tooltip: title,
      icon: Icon(
        Icons.groups_outlined,
        color: data.isNotEmpty ? const Color(0xff78e7c8) : null,
      ),
      onPressed: () => open(context, tracks, play),
    ),
  );
  Future<void> open(
    BuildContext context,
    Map<String, String>? tracks,
    Future<void> Function(String)? play,
  ) async {
    String code = '';
    String mode = '';
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
        ],
        content: SingleChildScrollView(
          child: SizedBox(
            width: 330,
            child: ValueListenableBuilder<Json>(
              valueListenable: view,
              builder: (context, data, child) {
                final votes = (data['votes'] as Map? ?? {}).entries.toList()
                  ..sort((a, b) => (b.value as int).compareTo(a.value));
                return Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (error.isNotEmpty) Text(error),
                    if (data['code'] == null) ...[
                      const Text(
                        'Everyone needs access to the shared item. This will keep your sharing settings unchanged.',
                      ),
                      const SizedBox(height: 16),
                      if (mode.isEmpty) ...[
                        FilledButton(
                          onPressed: () {
                            final id = sample()['item'];
                            if (tracks?.containsKey(id) == true) {
                              unawaited(command('start'));
                            } else {
                              mode = 'host';
                              view.value = Json.of(data);
                            }
                          },
                          child: const Text('Host a room'),
                        ),
                        TextButton(
                          onPressed: () {
                            mode = 'join';
                            view.value = Json.of(data);
                          },
                          child: const Text('Join a room'),
                        ),
                      ] else ...[
                        TextButton.icon(
                          icon: const Icon(Icons.arrow_back),
                          onPressed: () {
                            mode = '';
                            error = '';
                            view.value = Json.of(data);
                          },
                          label: const Text('Back'),
                        ),
                        if (mode == 'host') ...[
                          Text(
                            tracks == null || tracks.isEmpty
                                ? 'No shared media available. Choose a household item in your library first.'
                                : 'Choose a shared item to host',
                          ),
                          if (tracks != null && play != null)
                            for (final entry in tracks.entries)
                              ListTile(
                                title: Text(entry.value),
                                onTap: () async {
                                  if (busy) {
                                    return;
                                  }
                                  busy = true;
                                  try {
                                    await play(entry.key);
                                    if (!disposed &&
                                        sample()['item'] == entry.key &&
                                        sample()['ready'] == true) {
                                      await command('start');
                                    } else {
                                      throw StateError('Playback unavailable');
                                    }
                                  } catch (_) {
                                    if (!disposed) {
                                      error = 'Unable to play this item. Choose another.';
                                      view.value = Json.of(view.value);
                                    }
                                  } finally {
                                    busy = false;
                                  }
                                },
                              ),
                        ] else ...[
                          TextField(
                            autocorrect: false,
                            autofocus: true,
                            decoration: const InputDecoration(
                              labelText: 'Room code',
                            ),
                            onChanged: (s) => code = s,
                            onSubmitted: (s) => command('join', code: s),
                          ),
                          FilledButton(
                            onPressed: () => command('join', code: code),
                            child: const Text('Join room'),
                          ),
                        ],
                      ],
                    ] else ...[
                      Text(
                        data['shared'] == true
                            ? 'Shared controls'
                            : 'Host controls playback',
                      ),
                      Text(
                        'Ready · ${(data['ready'] as List? ?? []).length} of ${(data['people'] as List? ?? []).length}',
                      ),
                      Text(
                        (hosting ? 'Hosting · ' : 'Listening · ') +
                            (data['people'] as List? ?? []).join(', '),
                      ),
                      ListTile(
                        contentPadding: EdgeInsets.zero,
                        title: SelectableText(data['code']),
                        subtitle: Wrap(
                          children: [
                            if (hosting) ...[
                              TextButton(
                                onPressed: () => command('invite'),
                                child: const Text('Invite household'),
                              ),
                              TextButton(
                                onPressed: () => command('controls'),
                                child: Text(
                                  data['shared'] == true
                                      ? 'Shared controls'
                                      : 'Host controls',
                                ),
                              ),
                            ] else if (data['shared'] == true) ...[
                              TextButton(
                                onPressed: () => command(
                                  data['playing'] == true ? 'pause' : 'resume',
                                ),
                                child: Text(
                                  data['playing'] == true
                                      ? 'Pause everyone'
                                      : 'Resume everyone',
                                ),
                              ),
                              TextButton(
                                onPressed: () => command('seek'),
                                child: const Text('Sync to my position'),
                              ),
                            ],
                          ],
                        ),
                        trailing: IconButton(
                          tooltip: 'Copy code',
                          onPressed: () => Clipboard.setData(
                            ClipboardData(text: data['code']),
                          ),
                          icon: const Icon(Icons.copy),
                        ),
                      ),
                      if (hosting)
                        ExpansionTile(
                          title: const Text('Show QR code'),
                          children: [
                            QrImageView(
                              data: data['code'],
                              size: 164,
                              backgroundColor: Colors.white,
                            ),
                          ],
                        ),
                      Wrap(
                        children: [
                          for (final r in ['♥', '👏', '✨', '😂'])
                            TextButton(
                              onPressed: () => command('react', reaction: r),
                              child: Text(r),
                            ),
                        ],
                      ),
                      Text((data['reactions'] as List? ?? []).join(' · ')),
                      if (title != 'Watch together' &&
                          tracks != null &&
                          tracks.isNotEmpty) ...[
                        PopupMenuButton<String>(
                          tooltip: 'Suggest or vote',
                          onSelected: (v) => command('vote', item: v),
                          itemBuilder: (_) => [
                            for (final e in tracks.entries)
                              if (e.key != data['item'])
                                PopupMenuItem(
                                  value: e.key,
                                  child: Text(e.value),
                                ),
                          ],
                          child: const ListTile(
                            leading: Icon(Icons.playlist_add),
                            title: Text('Suggest or vote'),
                          ),
                        ),
                        for (final vote in votes)
                          if (tracks.containsKey(vote.key))
                            ListTile(
                              title: Text(tracks[vote.key]!),
                              leading: Text('${vote.value}'),
                              trailing: hosting
                                  ? IconButton(
                                      tooltip: 'Play',
                                      icon: const Icon(Icons.play_arrow),
                                      onPressed: () => play?.call(vote.key),
                                    )
                                  : null,
                            ),
                      ],
                      OutlinedButton(
                        onPressed: () => command('leave'),
                        child: Text(hosting ? 'End room' : 'Leave room'),
                      ),
                    ],
                  ],
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}
