part of 'learning.dart';

extension _WindowsStudy on _LearningState {
  Future<WindowsCourses> courseDisk() async {
    if (!active || room.expired) {
      throw const ApiFailure('Reopen Academy to continue.');
    }
    if (pc != null) {
      return pc!;
    }
    final member = room.grant['member'];
    final disk = await WindowsCourses.open(
      room.api.origin,
      member?.toString() ?? '',
    );
    if (!active || room.expired || room.grant['member'] != member) {
      throw const ApiFailure('Your Academy session changed.');
    }
    disk.allowReadAhead = () =>
        active && !room.expired && widget.visible && !savingFiles;
    disk.recordRead = (phase, ms) => room.api.observe('learning', phase, ms);
    return pc = disk;
  }

  Future<void> listSaved() async {
    final disk = await courseDisk();
    final items = await disk.catalog();
    if (!active) {
      return;
    }
    savedCourses = items;
    draw();
  }

  void showSaved() {
    localCourses = true;
    area = 'Courses';
    unawaited(run(listSaved));
  }

  Future<void> restoreWindows(Json fresh, bool local) async {
    final disk = await courseDisk();
    final String id = fresh['id'];
    final data = local
        ? fresh
        : await disk.saved(id, snapshot: fresh['header']?['snapshot']);
    if (data == null || !active) {
      return;
    }
    final copies = await disk.available(
      data,
      () => active && !room.expired,
      verify: false,
    );
    final changes = await disk.study(id);
    if (!active) {
      return;
    }
    if (local) {
      if (changes['progress'] != null &&
          (changes['version'] ?? 0) >= (fresh['progressVersion'] ?? 0)) {
        fresh['progress'] = changes['progress'];
      }
      if (changes['cursor'] != null) {
        fresh['cursor'] = changes['cursor'];
        fresh['paragraph'] = changes['cursor']['paragraph'];
      }
    } else {
      await syncStudy(disk, fresh, changes);
    }
    if (!active) {
      return;
    }
    pinned = true;
    downloads
      ..clear()
      ..addAll(copies);
  }

  // Only queue learner-created work. Never predict scores or award XP here.
  Future<void> studyOffline(Json change) async {
    final id = state['id'];
    final disk = await courseDisk();
    final edits = await disk.study(id);
    if (!active || state['id'] != id) {
      return;
    }
    final next = jsonDecode(jsonEncode(progress)) as Json;
    final actions = rows(edits['actions']).toList();
    final step = change['lesson'];
    switch (change['action']) {
      case 'complete':
        next['done'][step] = true;
        next['remind'].remove(step);
      case 'reset':
        next['done'].remove(step);
        for (final l in rows(course['lessons'])) {
          if (_strings(l['requires']).any((v) => next['done'][v] != true)) {
            next['done'].remove(l['id']);
          }
        }
      case 'note':
        final saved = {
          'id': requestKey(),
          'lesson': step,
          ...change['note'] as Json,
        };
        next['notes'].add(saved);
      default:
        throw const ApiFailure('Reconnect to make this change.');
    }
    actions.add(change);
    await disk.changeStudy(id, {
      'actions': actions,
      'progress': next,
      'version': state['progressVersion'] ?? 0,
    });
    if (!active || state['id'] != id) {
      return;
    }
    state['progress'] = next;
    nextReminder();
    draw();
  }

  Future<void> syncStudy(WindowsCourses disk, Json fresh, Json edits) async {
    if (rows(edits['actions']).isEmpty) {
      return;
    }
    // A foreground open can race the catalog repair. Only one may submit
    // a pending grade, completion or note for this account and course.
    final key = '${room.grant['member']}/${fresh['id']}';
    final result = await pcSync.putIfAbsent(
      key,
      () =>
          _syncPending(disk, fresh, edits).then((_) => fresh).whenComplete(() {
            pcSync.remove(key);
          }),
    );
    if (active &&
        !identical(fresh, result) &&
        fresh['version'] == result['version']) {
      fresh['progress'] = result['progress'];
      fresh['progressVersion'] = result['progressVersion'];
    }
  }

  Future<void> _syncPending(WindowsCourses disk, Json fresh, Json edits) async {
    final id = fresh['id'];
    final actions = rows(edits['actions']).toList();
    while (actions.isNotEmpty && active && !room.expired) {
      final change = actions.first;
      final item = change['lesson'];
      final current = fresh['progress'];
      if (!rows(fresh['course']['lessons']).any((v) => v['id'] == item)) {
        throw const ApiFailure(
          'The course changed. Your offline work is saved on this device.',
        );
      }
      final alreadyDone =
          change['action'] == 'complete' && current['done'][item] == true;
      final knownNote =
          change['action'] == 'note' &&
          rows(current['notes']).any(
            (note) =>
                note['lesson'] == item &&
                (change['note'] as Json).entries.every(
                  (e) => note[e.key] == e.value,
                ),
          );
      if (!alreadyDone && !knownNote) {
        if (change['action'] == 'reset' &&
            edits['version'] != fresh['progressVersion']) {
          throw const ApiFailure(
            'Progress changed elsewhere. Your offline work is saved on this device.',
          );
        }
        final reply = await room.call('progress', {
          'id': id,
          'version': fresh['progressVersion'],
          ...change,
        });
        fresh['progress'] = reply['data'];
        fresh['progressVersion'] = reply['version'];
      }
      actions.removeAt(0);
      edits['version'] = fresh['progressVersion'];
      await disk.changeStudy(id, {
        'actions': actions,
        'version': edits['version'],
        if (actions.isEmpty) 'progress': fresh['progress'],
      });
    }
  }

  Future<void> updateSaved() async {
    if (checkingCopies || savingFiles || !active || room.expired) {
      return;
    }
    checkingCopies = true;
    final center = room.api.transfers;
    final recovering = center.recovering.contains('learning');
    final pendingIds = center.pendingResources('learning');
    var version = pcRun;
    try {
      final disk = await courseDisk();
      await listSaved();
      if (!active || room.expired || pcRun != version) {
        return;
      }
      if (recovering) {
        center.reconcileSaved('learning', {
          for (final row in savedCourses) row['id'] as String,
        });
      }
      for (final row in savedCourses) {
        if (!active || room.expired || savingFiles || pcRun != version) {
          return;
        }
        final id = row['id'] as String;
        if (!widget.visible &&
            (!recovering ||
                !pendingIds.contains(id) ||
                room.grant['pinEnabled'] == true ||
                room.api.obscured.value)) {
          continue;
        }
        final entry = library
            .where((c) => c['kind'] == 'course' && c['id'] == id)
            .firstOrNull;
        if (entry == null || pcUpdates.contains(id)) {
          continue;
        }
        pcUpdates.add(id);
        final saved = await disk.saved(id, preferPending: true);
        if (saved == null) {
          continue;
        }
        final changed = entry['data']['snapshot'] != row['snapshot'];
        final files = await disk.available(
          saved,
          () => active && !room.expired && pcRun == version,
        );
        if (!active || pcRun != version || savingFiles) {
          return;
        }
        if (state['id'] == id &&
            state['header']?['snapshot'] == row['snapshot']) {
          downloads
            ..clear()
            ..addAll(files);
          draw();
        }
        final edits = widget.visible
            ? await disk.study(id)
            : <String, dynamic>{};
        final pending = widget.visible && rows(edits['actions']).isNotEmpty;
        final incomplete =
            files.length < (row['selectedCount'] ?? row['count']);
        final auto = saved['keepOffline'] == true;
        final continuePending = row['pending'] == true && row['manual'] != true;
        final eligible = auto || continuePending;
        if (auto && !changed && !incomplete && !continuePending) {
          await disk.changeStudy(id, {'checkedAt': room.now});
        }
        if (!eligible && !pending) {
          continue;
        }
        if (!pending && !changed && !incomplete && row['pending'] != true) {
          continue;
        }
        final fresh = await room.call('open', {'id': id});
        if (!active || room.expired || pcRun != version || savingFiles) {
          return;
        }
        if (pending) {
          await syncStudy(disk, fresh, edits);
        }
        if (!eligible) {
          continue;
        }
        if (!changed && !incomplete && row['pending'] != true) {
          continue;
        }
        if (saved['selected'] != null &&
            !(saved['selected'] as List).any(
              (v) => rows(fresh['assets']).any((asset) => asset['slot'] == v),
            )) {
          continue;
        }
        await saveWindows(
          fresh,
          slot: saved['selected'] == null
              ? null
              : (saved['selected'] as List).first,
          automatic: true,
        );
        if (pcRun != version + 1) {
          return;
        }
        version = pcRun;
      }
    } catch (e) {
      pcWarning = reason(e);
    } finally {
      checkingCopies = false;
      if (recovering && active) {
        center.finishRecovery('learning');
      }
      draw();
    }
  }

  Future<void> saveWindows(
    Json source, {
    String? slot,
    bool? keepOffline,
    Set<String>? excluded,
    bool automatic = false,
  }) async {
    if (!active || savingFiles) {
      return;
    }
    final generation = ++pcRun;
    final session = room.api.token;
    final id = source['id'] as String;
    final snapshot = source['header']?['snapshot'];
    final files = rows(source['assets']);
    final total = courseFileTotal(files);
    bool current() =>
        active &&
        generation == pcRun &&
        !room.expired &&
        room.api.token == session;
    bool visible() =>
        state['id'] == id && state['header']?['snapshot'] == snapshot;
    savingID = id;
    savingFiles = true;
    transfer = 'Preparing download…';
    error = '';
    pcWarning = '';
    draw();
    try {
      final disk = await courseDisk();
      if (!current()) {
        return;
      }
      int complete = 0;
      Json? ticket;
      String? tokenSlot;
      var renew = 0;
      await room.api.transfers.run<void>(
        'learning',
        'download',
        source['course']['title'],
        (job) async {
          bool valid() => current() && job.live;
          await disk.save(
            source,
            slot: slot,
            keepOffline: keepOffline,
            excluded: excluded,
            valid: valid,
            fetch: (file, start, end) async {
              for (var attempt = 0; ; attempt++) {
                if (file['slot'] != tokenSlot ||
                    room.now >= renew ||
                    attempt > 0) {
                  ticket = await room.call('stream', {
                    'id': id,
                    'version': source['version'],
                    'slot': file['slot'],
                    'offline': true,
                  });
                  if (!matchesCourseTicket(file, ticket!)) {
                    throw const ApiFailure(
                      'The course changed. Reopen it to resume this download.',
                    );
                  }
                  tokenSlot = file['slot'];
                  renew =
                      DateTime.parse(ticket!['expiresAt'])
                          .millisecondsSinceEpoch -
                      10000;
                }
                if (!valid()) {
                  throw const ApiFailure('Transfer cancelled.');
                }
                try {
                  return await room.api.learningBytes(
                    ticket!['path'],
                    start: start,
                    end: end - 1,
                  );
                } on ApiFailure catch (e) {
                  if (attempt > 0 || ![404, 410].contains(e.code)) {
                    rethrow;
                  }
                }
              }
            },
            checkpoint: (file, index, bytes) async {
              await job.checkpoint(complete + bytes);
              if (!valid()) {
                throw const ApiFailure('Transfer cancelled.');
              }
              transfer =
                  '${index + 1} / ${files.length}  ·  ${_courseBytes(complete + bytes)} / ${_courseBytes(total)}';
              draw();
            },
            onFile: (file) {
              complete += file['size'] as int;
              if (valid() && visible()) {
                pinned = true;
                seek = second;
                downloads[file['slot']] = file;
                offline.remove('$snapshot/${file["slot"]}');
                draw();
              }
            },
          );
          if (valid()) {
            job.total = complete;
            job.report(complete);
          }
        },
        total: total,
        resource: id,
        stageBeforeWait: true,
        retryAction: () {
          if (!current() || savingFiles) {
            return;
          }
          unawaited(
            run(() async {
              final fresh = await room.call('open', {'id': id});
              if (current() && !savingFiles) {
                await saveWindows(
                  fresh,
                  slot: slot,
                  keepOffline: keepOffline,
                  excluded: excluded,
                );
              }
            }),
          );
        },
        onCancel: () {
          if (current()) {
            pcRun++;
            unawaited(disk.stopDownload(id).catchError((_) {}));
          }
        },
        revision: snapshot?.toString() ?? source['version'].toString(),
        chunks: true,
        valid: current,
      );
      if (current()) {
        if (visible()) {
          pinned = true;
          if (excluded != null) {
            downloads.removeWhere((k, _) => excluded.contains(k));
          }
          await disk.changeStudy(id, {
            'checkedAt': room.now,
            'cursor': {
              'lesson': lesson,
              'page': page,
              'second': second,
              'paragraph': lastParagraph,
            },
          });
        }
        await listSaved();
      }
    } catch (e) {
      if (current()) {
        pcWarning = e is ApiFailure && e.network
            ? 'Connection interrupted. Reconnect to resume your saved files.'
            : reason(e);
        if (!automatic) {
          error = pcWarning;
        }
      }
    } finally {
      if (mounted && savingID == id) {
        savingFiles = false;
        savingID = '';
        transfer = '';
        draw();
        if (active) {
          unawaited(listSaved().catchError((_) {}));
        }
      }
    }
  }

  Widget stopTransfer() => TextButton.icon(
    icon: const Icon(Icons.stop_circle_outlined),
    label: Text('Stop · $transfer', overflow: TextOverflow.ellipsis),
    onPressed: () {
      final center = room.api.transfers;
      final id = savingID;
      final job = center.local
          .where((j) => j.app == 'learning' && j.live && j.resource == id)
          .firstOrNull;
      if (job != null) {
        job.action('cancel');
      } else {
        pcRun++;
      }
    },
  );

  Future<void> removeWindows(String id) async {
    if (savingFiles || !active) {
      return;
    }
    pcRun++;
    final disk = await courseDisk();
    await disk.remove(id, keepStudy: true, preserveDirect: true);
    room.api.transfers.forgetResource('learning', id);
    if (!active) {
      return;
    }
    if (state['id'] == id) {
      clearDownloads();
      if (localReading) {
        reading?.cancel();
        localReading = false;
        state = {};
        localCourses = true;
      }
    }
    await listSaved();
  }

  Widget savedLibrary() => SectionList(
    section: 'learning/windows-copies',
    padding: const EdgeInsets.fromLTRB(22, 20, 22, 48),
    children: [
      Row(
        children: [
          if (room.grant['localIndex'] == null)
            BackButton(
              onPressed: () {
                localCourses = false;
                unawaited(run(load));
              },
            ),
          Expanded(child: Text('Saved on this device', style: headline)),
          IconButton(
            tooltip: 'Check downloads',
            onPressed: busy || savingFiles
                ? null
                : () => run(() async {
                    pcUpdates.clear();
                    await listSaved();
                    if (room.grant['localIndex'] == null) {
                      await updateSaved();
                    }
                  }),
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      gap(),
      Text(
        'Open lessons and saved files without a connection. Live exams and linked Work Lab exercises require access to their services.',
        style: muted,
      ),
      gap(16),
      if (pcWarning.isNotEmpty) Text(pcWarning, style: TextStyle(color: coral)),
      if (!busy && savedCourses.isEmpty)
        empty(
          'Save a course from Academy to read it here.',
          icon: Icons.offline_pin_outlined,
        ),
      for (final item in savedCourses)
        ListTile(
          leading: Icon(
            item['pending'] == true
                ? Icons.downloading
                : Icons.offline_pin_outlined,
            color: _sky,
          ),
          title: Text(item['title']),
          subtitle: Text(
            [
              'Revision ${item["revision"]}',
              if (item['manual'] == true)
                'Stopped · Open to resume'
              else if (item['pending'] == true)
                'Download interrupted'
              else if (item['keepOffline'] == true)
                'Keep offline'
              else if (item['whole'] == true)
                'Saved course'
              else
                'Selected files',
            ].join('  ·  '),
          ),
          onTap: busy
              ? null
              : () => run(() => enter(item['id'], useSaved: true)),
          trailing: IconButton(
            tooltip: 'Remove local copy',
            icon: const Icon(Icons.delete_outline),
            onPressed: busy || savingFiles
                ? null
                : () async {
                    if (await confirm(
                          context,
                          'Remove this download from this device?',
                          'Your server course, progress and notes stay in Academy. Removing a whole course keeps attachments saved separately.',
                        ) &&
                        active) {
                      await run(() => removeWindows(item['id']));
                    }
                  },
          ),
        ),
    ],
  );

  Widget windowsFiles() {
    if (savingFiles && savingID == state['id']) {
      return stopTransfer();
    }
    final all = courseFileTotal(assets);
    final complete = pinned && downloads.length == assets.length;
    return TextButton.icon(
      icon: Icon(
        complete
            ? Icons.offline_pin_outlined
            : Icons.download_for_offline_outlined,
        size: 18,
      ),
      label: Text(
        complete
            ? 'Saved on this device'
            : assets.isEmpty
            ? 'Save offline'
            : 'Offline study · ${downloads.length} of ${assets.length} files',
        overflow: TextOverflow.ellipsis,
      ),
      onPressed: busy || savingFiles
          ? null
          : () => run(() async {
              final disk = await courseDisk();
              final owner = state;
              final needed = await disk.bytesNeeded(owner);
              final local = await disk.saved(owner['id'], preferPending: true);
              final edits = await disk.study(owner['id']);
              final checked = math.max(
                (edits['checkedAt'] as int?) ?? 0,
                (local?['checkedAt'] as int?) ?? 0,
              );
              final selected = List<String>.from(
                local?['direct'] ?? local?['selected'] ?? [],
              ).toSet();
              final excluded = List<String>.from(
                local?['excluded'] ?? [],
              ).toSet()..removeAll(selected);
              if (!mounted || !active || !identical(owner, state)) {
                return;
              }
              final missing = assets
                  .where((f) => !downloads.containsKey(f['slot']))
                  .toList();
              final action = await showDialog<String>(
                context: context,
                builder: (ctx) => AlertDialog(
                  icon: const Icon(Icons.download_for_offline_outlined),
                  title: const Text('Offline study'),
                  scrollable: true,
                  content: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 430),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Text(owner['course']['title'], style: heading),
                        gap(10),
                        Text(
                          '${rows(course["lessons"]).length} lessons  ·  ${downloads.length} of ${assets.length} files  ·  ${_courseBytes(all)}',
                        ),
                        if (!complete && needed > 0)
                          Text(
                            '${_courseBytes(needed)} of additional media storage',
                            style: muted,
                          ),
                        gap(12),
                        Text(
                          'Saved copies stay encrypted on this device until you remove them. This includes all subjects, lessons and attachments. Linked Work Lab work and live exams need a connection.',
                          style: muted,
                        ),
                        gap(8),
                        const Text(
                          'Download saves this revision. Keep offline updates it when Academy checks for new material.',
                        ),
                        if (local?['keepOffline'] == true && checked > 0)
                          Text(
                            'Last checked ${DateTime.fromMillisecondsSinceEpoch(checked).toLocal().toString().substring(0, 16)}',
                            style: muted,
                          ),
                        if (assets.isNotEmpty &&
                            room.grant['localIndex'] == null)
                          ExpansionTile(
                            tilePadding: EdgeInsets.zero,
                            title: const Text('Choose offline attachments'),
                            children: [
                              SizedBox(
                                width: 410,
                                height: 218,
                                child: StatefulBuilder(
                                  builder: (c, update) => ListView.builder(
                                    primary: false,
                                    itemCount: assets.length,
                                    itemBuilder: (_, i) {
                                      final file = assets[i],
                                          slot = file['slot'] as String;
                                      return CheckboxListTile(
                                        contentPadding: EdgeInsets.zero,
                                        value: !excluded.contains(slot),
                                        title: Text(
                                          slot,
                                          maxLines: 2,
                                          overflow: TextOverflow.ellipsis,
                                        ),
                                        subtitle: Text(
                                          selected.contains(slot)
                                              ? 'Also saved individually'
                                              : _courseBytes(file['size']),
                                        ),
                                        onChanged: selected.contains(slot)
                                            ? null
                                            : (yes) => update(() {
                                                if (yes == true) {
                                                  excluded.remove(slot);
                                                } else {
                                                  excluded.add(slot);
                                                }
                                              }),
                                      );
                                    },
                                  ),
                                ),
                              ),
                            ],
                          ),
                        if (local != null && missing.isNotEmpty) ...[
                          gap(),
                          ExpansionTile(
                            tilePadding: EdgeInsets.zero,
                            title: Text(
                              '${missing.length} missing or unfinished',
                            ),
                            children: [
                              for (final item in missing)
                                ListTile(
                                  dense: true,
                                  contentPadding: EdgeInsets.zero,
                                  title: Text(
                                    item['slot'],
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                  trailing: Text(_courseBytes(item['size'])),
                                ),
                            ],
                          ),
                        ],
                        if (room.grant['pinEnabled'] == true ||
                            room.grant['restricted'] == true) ...[
                          gap(),
                          const Text(
                            'Your access settings require reconnecting to unlock Academy.',
                          ),
                        ],
                        if (pcWarning.isNotEmpty) ...[
                          gap(),
                          Text(pcWarning, style: TextStyle(color: coral)),
                        ],
                      ],
                    ),
                  ),
                  actions: [
                    if (local != null)
                      TextButton(
                        onPressed: () => Navigator.pop(ctx, 'remove'),
                        child: const Text('Remove downloads'),
                      ),
                    TextButton(
                      onPressed: () => Navigator.pop(ctx),
                      child: const Text('Close'),
                    ),
                    if (room.grant['localIndex'] == null)
                      TextButton.icon(
                        onPressed: () => Navigator.pop(ctx, 'keep'),
                        icon: const Icon(Icons.offline_pin_outlined),
                        label: const Text('Keep offline'),
                      ),
                    if (room.grant['localIndex'] == null)
                      FilledButton.icon(
                        onPressed: () => Navigator.pop(ctx, 'save'),
                        icon: Icon(
                          complete
                              ? Icons.fact_check_outlined
                              : Icons.download_outlined,
                        ),
                        label: Text(complete ? 'Verify snapshot' : 'Download'),
                      ),
                  ],
                ),
              );
              if (!mounted || !active || !identical(owner, state)) {
                return;
              }
              if (action == 'remove') {
                if (!await confirm(
                      context,
                      'Remove this download from this device?',
                      'Your server course, progress and notes stay in Academy. Removing a whole course keeps attachments saved separately.',
                    ) ||
                    !mounted ||
                    !active ||
                    !identical(owner, state)) {
                  return;
                }
                await removeWindows(owner['id']);
              } else if (action == 'save' || action == 'keep') {
                if (!mounted || !active || !identical(owner, state)) {
                  return;
                }
                if (excluded.any(downloads.containsKey) &&
                    !await confirm(
                      context,
                      'Remove excluded attachments?',
                      'Only the unchecked device copies will be removed after the new download is verified. Your notes and progress will stay.',
                    )) {
                  return;
                }
                if (!mounted || !active || !identical(owner, state)) {
                  return;
                }
                final latest = localReading
                    ? await room.call('open', {'id': owner['id']})
                    : owner;
                if (active && identical(owner, state)) {
                  unawaited(
                    saveWindows(
                      latest,
                      keepOffline: action == 'keep',
                      excluded: excluded,
                    ),
                  );
                }
              }
            }),
    );
  }
}
