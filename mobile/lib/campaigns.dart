part of 'hobbies.dart';

class _Campaigns extends StatefulWidget {
  const _Campaigns(this.room);
  final _HobbiesState room;
  @override
  State<_Campaigns> createState() => _CampaignState();
}

class _CampaignState extends State<_Campaigns> {
  late final ExperienceBook book;
  late final _CampaignArchive archive;
  String id = '';
  bool pin = true;
  int volume = 30, score = 0;
  bool fx = false;
  bool vibrate = false, motion = true;
  Future<void> prefWrites = Future.value();
  bool prefChanged = false;
  Future<void> restorePrefs() async {
    try {
      final raw = await LedgerApi.storage.read(key: '${book.key}-settings');
      if (raw == null || prefChanged || !mounted) {
        return;
      }
      final Json data = jsonDecode(raw);
      setState(() {
        volume = (data['volume'] as int? ?? 30).clamp(0, 100);
        score = (data['score'] as int? ?? 0).clamp(0, 100);
        fx = data['fx'] == true;
        vibrate = data['vibrate'] == true;
        motion = data['motion'] != false;
        pin = data['pin'] != false;
      });
    } catch (_) {}
  }

  void preference(VoidCallback fn) {
    prefChanged = true;
    setState(fn);
    final payload = jsonEncode({
      'volume': volume,
      'score': score,
      'fx': fx,
      'vibrate': vibrate,
      'motion': motion,
      'pin': pin,
    });
    prefWrites = prefWrites.then((_) async {
      try {
        await LedgerApi.storage.write(
          key: '${book.key}-settings',
          value: payload,
        );
      } catch (_) {
        if (mounted) {
          notice(context, 'Could not save story preferences on this device.');
        }
      }
    });
  }

  @override
  void initState() {
    super.initState();
    final r = widget.room;
    book = ExperienceBook(
      r.widget.api,
      'hobbies',
      r.grant['member'].toString(),
      (data) => r.call('checkpoint', data),
      () => mounted && r.active && !r.expired,
    );
    book.onFork = (prior, next) {
      if (id == prior) {
        id = next;
      }
    };
    archive = _CampaignArchive(r.widget.api, book);
    archive.addListener(restoreChapters);
    book.addListener(restoreChapters);
    unawaited(archive.prepare());
    unawaited(book.open());
    unawaited(restorePrefs());
  }

  bool restoringChapters = false;
  void restoreChapters() {
    if (!mounted ||
        restoringChapters ||
        archive.busy ||
        archive.closed ||
        archive.packs.isNotEmpty ||
        !book.initialized ||
        !book.heads.any((h) => h['state']?['archive'] == 1)) {
      return;
    }
    // The optional archive is 2 KiB. A synced extended checkpoint is the
    // user's earlier opt-in. Fetch once and leave manual retry on failure.
    restoringChapters = true;
    unawaited(archive.prepare(fetch: true));
  }

  @override
  void dispose() {
    archive.dispose();
    book.dispose();
    super.dispose();
  }

  CampaignPack? pack(Json state) =>
      (state['archive'] == 1 ? archive.packs.values : originalCampaigns)
          .where(
            (p) =>
                p.id == state['pack'] &&
                p.revision == state['revision'] &&
                p.valid &&
                p.canResume(state),
          )
          .firstOrNull;
  void open(String run) => setState(() => id = run);
  void start(CampaignPack p, {bool expert = false}) {
    open(
      book.save('', {
        'pack': p.id,
        'revision': p.revision,
        if (archive.packs[p.id] == p) 'archive': 1,
        'expanded': true,
        'scene': p.scenes.first.id,
        'answers': <int>[],
        'journal': <Json>[],
        'expert': expert,
        'seed': math.Random.secure().nextInt(1 << 28),
      }),
    );
  }

  Future<void> pulse(String value, int unit) async {
    if (volume == 0) {
      return;
    }
    int at = 0;
    final notes = <_Tone>[];
    for (final s in value.split('')) {
      if (s == ' ') {
        at += unit * 2;
        continue;
      }
      final duration = s == '-' ? unit * 3 : unit;
      notes.add((start: at, hz: 620, ms: duration));
      at += duration + unit;
    }
    try {
      await _ExerciseState.audio.invokeMethod<void>(
        'play',
        _samples(notes, volume),
      );
    } catch (_) {
      if (mounted) {
        notice(context, 'Audio unavailable · Use the visual signal');
      }
    }
  }

  Widget cover(CampaignPack p, String sub, {String? title}) => ClipRRect(
    borderRadius: BorderRadius.circular(22),
    child: Container(
      constraints: const BoxConstraints(minHeight: 165),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          colors: [const Color(0xff0d1827), p.color],
          begin: Alignment.bottomLeft,
          end: Alignment.topRight,
        ),
      ),
      child: Stack(
        children: [
          Positioned.fill(child: CustomPaint(painter: _SceneArt(p.id))),
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 54, 20, 20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(p.icon, color: Colors.white, size: 30),
                gap(10),
                Text(
                  title ?? p.name,
                  style: const TextStyle(
                    color: Colors.white,
                    fontWeight: FontWeight.bold,
                    fontSize: 25,
                    height: 1.15,
                  ),
                ),
                gap(6),
                Text(sub, style: const TextStyle(color: Colors.white)),
              ],
            ),
          ),
        ],
      ),
    ),
  );
  Widget library() {
    final available = book.heads.where(
      (v) => v['state'] is Json && pack(v['state']) != null && v['id'] != null,
    );
    final active = available
        .where((v) => v['state']['scene'] != 'end')
        .firstOrNull;
    final earned = {
      for (final run in available)
        if (run['state']['scene'] == 'end') run['state']['pack'],
    };
    final activePack = active == null ? null : pack(active['state']);
    final Json? now = active?['state'];
    final objective =
        activePack
            ?.chapterList(now?['route'], now?['expanded'] == true)
            .where((s) => s.id == now?['scene'])
            .firstOrNull
            ?.task ??
        'Choose the next route';
    final awarded = <String>{
      for (final save in available) ...[
        if (save['state']['scene'] == 'end')
          "${save['state']['pack']} · Case closed",
        if (save['state']['scene'] == 'end' && save['state']['expert'] == true)
          "${save['state']['pack']} · Expert",
        if (rows(save['state']['journal']).length >= 3 &&
            rows(save['state']['journal'])
                .every((j) => j['hints'] == 0 && j['attempts'] == 1))
          "${save['state']['pack']} · First instincts",
      ],
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (active != null) ...[
          cover(pack(active['state'])!, objective),
          gap(8),
          FilledButton.icon(
            onPressed: () => open(active['id']),
            icon: const Icon(Icons.play_arrow),
            label: const Text('Continue'),
          ),
          gap(20),
        ],
        Text(
          'Campaigns · ${earned.length} of 5 solved',
          style: Theme.of(context).textTheme.titleLarge,
        ),
        const Text(
          'All five stories are included offline. A replay creates a new save.',
        ),
        Card(
          child: Column(
            children: [
              ListTile(
                leading: Icon(
                  archive.packs.isEmpty
                      ? Icons.folder_open
                      : Icons.offline_pin_outlined,
                ),
                title: const Text('Field notes · 5 extra puzzles'),
                subtitle: Text(
                  archive.packs.isEmpty
                      ? 'Optional · ${archive.received} of $_notesSize bytes on this device.'
                      : 'Verified offline · $_notesSize bytes. Start an extended story to play.',
                ),
                trailing: archive.packs.isNotEmpty
                    ? null
                    : IconButton(
                        icon: const Icon(Icons.download_rounded),
                        tooltip: archive.received > 0
                            ? 'Resume download'
                            : 'Download field notes',
                        onPressed: archive.busy
                            ? null
                            : () => archive.prepare(fetch: true),
                      ),
              ),
              if (archive.busy)
                LinearProgressIndicator(
                  value: archive.received > 0
                      ? archive.received / _notesSize
                      : null,
                ),
              if (archive.problem != '') Text(archive.problem),
              if (archive.packs.isEmpty &&
                  book.heads.any(
                    (v) => v['state'] is Json && v['state']['archive'] == 1,
                  ))
                const Text(
                  'Restoring Field notes for your saved games. If offline, reconnect and resume the download.',
                ),
            ],
          ),
        ),
        for (final p in originalCampaigns) ...[
          gap(22),
          cover(
            p,
            '${p.genre} per chapter · ${p.chapterList(0, true).length} chapters',
          ),
          Text(
            'Included offline · ${(p.bytes / 1024).toStringAsFixed(1)} KiB story data',
            style: muted,
          ),
          if (awarded.any((a) => a.startsWith('${p.id} · ')))
            Wrap(
              children: [
                for (final award in awarded.where(
                  (a) => a.startsWith('${p.id} · '),
                ))
                  Chip(
                    avatar: const Icon(Icons.verified_outlined),
                    label: Text(award.split(' · ').last),
                  ),
              ],
            ),
          Wrap(
            spacing: 10,
            children: [
              TextButton.icon(
                onPressed: () => start(p),
                icon: const Icon(Icons.add),
                label: const Text('New story'),
              ),
              if (archive.packs[p.id] case final installed?)
                TextButton.icon(
                  onPressed: () => start(installed),
                  icon: const Icon(Icons.library_add_check_outlined),
                  label: const Text('Extended story'),
                ),
              if (earned.contains(p.id))
                TextButton.icon(
                  onPressed: () => start(p, expert: true),
                  icon: const Icon(Icons.workspace_premium),
                  label: const Text('Expert · no hints'),
                ),
            ],
          ),
          for (final run in available.where((v) => v['state']['pack'] == p.id))
            ListTile(
              leading: Icon(
                run['state']['scene'] == 'end'
                    ? Icons.bookmark
                    : Icons.play_circle_outline,
              ),
              title: Text(
                run['state']['scene'] == 'end'
                    ? 'Read ending · ${run['state']['choice']}'
                    : 'Resume · ${run['state']['scene']}',
              ),
              subtitle: Text(
                '${run['state']['archive'] == 1 ? "Extended · " : ""}${rows(run['state']['journal']).length} discoveries · ${DateTime.fromMillisecondsSinceEpoch(run['state']['updated']).toLocal().toString().substring(0, 16)}',
              ),
              onTap: () => open(run['id']),
            ),
        ],
      ],
    );
  }

  Widget scene(Json state, CampaignPack p) => LayoutBuilder(
    builder: (ctx, box) =>
        sceneAtWidth(state, p, NativeLayout.of(ctx, box.maxWidth)),
  );
  Widget sceneAtWidth(Json state, CampaignPack p, NativeLayout layout) {
    final journal = rows(state['journal']);
    final chosen = List<int>.from(state['answers'] ?? []);
    final expert = state['expert'] == true;
    final branch = state['route'] as int?;
    final resources = p.resources(journal.map((e) => e['id'] as String));
    final expanded = state['expanded'] == true;
    final sequence = p.chapterList(branch, expanded);
    final current = sequence.where((s) => s.id == state['scene']).firstOrNull;
    final attempts = state['attempts'] as int? ?? 0;
    final hints = state['hints'] as int? ?? 0;
    void change(Json fields) {
      book.save(id, {...?book.get(id), ...fields});
    }

    final wide = layout.panes >= 2;
    final evidence = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          'Case file · ${journal.length}',
          style: Theme.of(context).textTheme.titleMedium,
        ),
        for (final record in journal)
          ExpansionTile(
            tilePadding: EdgeInsets.zero,
            title: Text(record['clue']),
            subtitle: Text(
              '${record['attempts']} attempts · ${record['hints']} hints',
            ),
            children: [
              Text(record['source']),
              gap(),
              Text(record['reason']),
              if (record['resources'] != null)
                for (final e in (record['resources'] as Json).entries)
                  Text('${e.key} remaining · ${e.value}'),
              if (record['next'] != null) Text('Next · ${record['next']}'),
              TextButton(
                onPressed: () {
                  final chapter = journal.indexOf(record);
                  final initial =
                      chapter < p.chapterList(null, expanded).length;
                  final next = {
                    ...state,
                    'scene': record['id'],
                    'journal': journal.take(chapter).toList(),
                    'answers': <int>[],
                    'attempts': 0,
                    'hints': 0,
                    'failed': false,
                    'mark': -1,
                    'turns': 0,
                  };
                  if (initial) {
                    next.remove('route');
                    next.remove('choice');
                  }
                  if (!wide) {
                    Navigator.of(context).pop();
                  }
                  open(book.save('', next));
                },
                child: const Text('Replay chapter in a new save'),
              ),
            ],
          ),
      ],
    );
    final challenge = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        cover(
          p,
          '${p.name}   /   ${expert ? 'Expert' : 'Story'}',
          title: state['scene'] == 'end'
              ? 'Case closed'
              : state['scene'] == 'choice'
              ? 'Decision point'
              : current != null && current.story.contains('\n')
              ? current.story.split('\n').first
              : 'Chapter ${journal.length + 1}',
        ),
        gap(12),
        LinearProgressIndicator(
          value: journal.length / p.chapterList(0, expanded).length,
        ),
        if (resources.isNotEmpty && expanded)
          Wrap(
            spacing: 6,
            children: [
              for (final e in resources.entries)
                Chip(
                  avatar: Icon(
                    e.key == 'Stage seconds'
                        ? Icons.timer_outlined
                        : Icons.battery_charging_full,
                  ),
                  label: Text("${e.key} · ${e.value}"),
                ),
            ],
          ),
        gap(15),
        if (state['scene'] == 'end') ...[
          Text(p.ends[branch!], style: Theme.of(context).textTheme.titleLarge),
          gap(12),
          Text(
            '${state['choice']} · ${journal.length} discoveries · ${journal.fold<int>(0, (n, v) => n + (v['attempts'] as int))} attempts',
          ),
          gap(10),
          FilledButton.tonal(
            onPressed: () => start(p),
            child: const Text('Replay in a new save'),
          ),
          TextButton(
            onPressed: () {
              final snapshot =
                  {
                      ...state,
                      'journal': journal
                          .take(p.chapterList(null, expanded).length)
                          .toList(),
                      'scene': 'choice',
                    }
                    ..remove('route')
                    ..remove('choice');
              open(book.save('', snapshot));
            },
            child: const Text('Replay from decision in a new save'),
          ),
        ] else if (state['scene'] == 'choice') ...[
          Text(p.fork, style: Theme.of(context).textTheme.titleLarge),
          gap(10),
          for (final (i, route) in p.routes.indexed)
            OutlinedButton(
              onPressed: () => change({
                'route': i,
                'choice': route.story,
                'scene': route.id,
              }),
              child: Text(
                "${route.story}${!expanded
                    ? ''
                    : p.id == 'gallery'
                    ? ' · ${i == 0 ? 6 : 15} seconds to cross'
                    : p.id == 'orbit'
                    ? ' · allocate 20 power to ${i == 0 ? 'the recovery arm' : 'the array'}'
                    : ''}",
              ),
            ),
        ] else if (current != null) ...[
          Text(
            current.story.split('\n').last,
            style: const TextStyle(fontSize: 17, height: 1.5),
          ),
          gap(12),
          Text(current.task, style: Theme.of(context).textTheme.titleMedium),
          gap(12),
          if (current.id == 'blackout' || current.id == 'frequency') ...[
            Wrap(
              spacing: 8,
              children: [
                TextButton.icon(
                  onPressed: volume == 0
                      ? null
                      : () => pulse(
                          current.id == 'blackout' ? '-.- .-' : '.- --',
                          100,
                        ),
                  icon: const Icon(Icons.volume_up),
                  label: const Text('Replay'),
                ),
                TextButton(
                  onPressed: volume == 0
                      ? null
                      : () => pulse(
                          current.id == 'blackout' ? '-.- .-' : '.- --',
                          200,
                        ),
                  child: const Text('Half speed'),
                ),
              ],
            ),
            if (!expert)
              const ExpansionTile(
                title: Text('Morse reference'),
                children: [Text('A  · —      K  — · —      M  — —')],
              ),
          ],
          if (current.id == 'contact-sheet')
            const SizedBox(
              height: 120,
              child: CustomPaint(painter: _SceneArt('contact')),
            ),
          if (journal.isEmpty && !expert)
            const Text(
              'Tap a tile to select it. Tap again to remove it. Check the answer when ready.',
            ),
          fieldKit(current, state, chosen, change),
          if (current.key.length > 1)
            Text(chosen.map((i) => current.tiles[i]).join('   →   ')),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final i in (List<int>.generate(
                current.tiles.length,
                (i) => i,
              )..shuffle(math.Random(state['seed']))))
                FilterChip(
                  selected: chosen.contains(i),
                  label: Text(current.tiles[i]),
                  onSelected: (on) {
                    if (!on) {
                      chosen.remove(i);
                    } else if (current.key.length == 1) {
                      chosen
                        ..clear()
                        ..add(i);
                    } else if (chosen.length < current.key.length) {
                      chosen.add(i);
                    }
                    change({
                      'answers': chosen,
                      'failed': false,
                      if (['survey', 'delta-chart'].contains(current.id))
                        'mark': chosen.isEmpty
                            ? -1
                            : int.parse(current.tiles[chosen.first][1]) +
                                  5 * int.parse(current.tiles[chosen.first][3]),
                    });
                  },
                ),
            ],
          ),
          gap(8),
          if (state['failed'] == true)
            Text(
              expert
                  ? 'That combination does not fit. Check the case file.'
                  : feedbackFor(current, chosen),
            ),
          if (hints >= 1) Text(current.hint),
          if (hints >= 2) Text(current.reason),
          gap(10),
          FilledButton(
            onPressed: chosen.length != current.key.length
                ? null
                : () {
                    if (!current.solve(chosen)) {
                      change({'failed': true, 'attempts': attempts + 1});
                      return;
                    }
                    if (vibrate) {
                      unawaited(HapticFeedback.selectionClick());
                    }
                    if (fx &&
                        volume > 0 &&
                        widget.room.widget.api.narrationApp == null) {
                      unawaited(pulse('..', 70));
                    }
                    final following = sequence.elementAtOrNull(
                      sequence.indexOf(current) + 1,
                    );
                    final next =
                        following?.id ?? (branch != null ? 'end' : 'choice');
                    change({
                      'scene': next,
                      'mark': -1,
                      'turns': 0,
                      'answers': <int>[],
                      'attempts': 0,
                      'hints': 0,
                      'failed': false,
                      'journal': [
                        ...journal,
                        {
                          'id': current.id,
                          'pack': p.id,
                          'seed': state['seed'],
                          'difficulty': expert ? 'expert' : 'story',
                          'outcome': 'solved',
                          if (resources.isNotEmpty)
                            'resources': p.resources([
                              ...journal.map((e) => e['id'] as String),
                              current.id,
                            ]),
                          'next':
                              following?.task ??
                              (next == 'end' ? 'Case closed' : p.fork),
                          'decision': state['choice'],
                          'source':
                              '${current.story}\n${current.task}\n${current.tiles.join(' · ')}',
                          'reason': current.reason,
                          'clue': current.clue,
                          'attempts': attempts + 1,
                          'hints': hints,
                          'answer': chosen,
                        },
                      ],
                    });
                  },
            child: const Text('Check evidence'),
          ),
          if (!expert && hints < 2)
            TextButton(
              onPressed: () => change({'hints': hints + 1}),
              child: Text(hints == 0 ? 'Hint' : 'Show worked solution'),
            ),
        ],
        if (journal.isNotEmpty) ...[
          gap(12),
          AnimatedSwitcher(
            duration: motion
                ? LifeSurfaces.motion(context, milliseconds: 280)
                : Duration.zero,
            child: ListTile(
              key: ValueKey(journal.last['id']),
              leading: const Icon(Icons.auto_awesome_outlined),
              title: Text('Discovery · ${journal.last['clue']}'),
              trailing: const Icon(Icons.auto_awesome),
              subtitle: Text(journal.last['reason']),
            ),
          ),
          if (!wide)
            TextButton.icon(
              onPressed: () => showModalBottomSheet<void>(
                context: context,
                useSafeArea: true,
                builder: (ctx) => SingleChildScrollView(
                  padding: const EdgeInsets.all(20),
                  child: evidence,
                ),
              ),
              icon: const Icon(Icons.inventory_2_outlined),
              label: const Text('Review evidence'),
            ),
        ],
      ],
    );
    return Column(
      children: [
        Row(
          children: [
            TextButton.icon(
              onPressed: () => open(''),
              icon: const Icon(Icons.arrow_back),
              label: const Text('Stories'),
            ),
            const Spacer(),
            if (wide && journal.isNotEmpty)
              IconButton(
                tooltip: 'Pin evidence',
                onPressed: () => preference(() => pin = !pin),
                icon: Icon(pin ? Icons.push_pin : Icons.push_pin_outlined),
              ),
          ],
        ),
        if (wide && pin && journal.isNotEmpty)
          NativePaneGroup(
            storageKey: 'games.campaign.evidence.v1',
            first: challenge,
            second: evidence,
          )
        else
          challenge,
      ],
    );
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([book, archive]),
    builder: (context, _) {
      final state = book.get(id);
      final p = state == null ? null : pack(state);
      return Align(
        alignment: Alignment.topCenter,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 1184),
          child: ListView(
            key: ValueKey((id, state?['scene'])),
            padding: EdgeInsets.all(
              NativeLayout.of(context, MediaQuery.sizeOf(context).width).gutter,
            ),
            children: [
              if (book.status.isNotEmpty) Text(book.status, style: muted),
              if (!book.initialized && book.status.isEmpty)
                const LinearProgressIndicator(),
              if (book.initialized)
                if (state != null && p != null) scene(state, p) else library(),
              ExpansionTile(
                title: const Text('Sound and touch'),
                children: [
                  if (p != null) ...[
                    Text('Story theme · $score%'),
                    Slider(
                      value: score.toDouble(),
                      max: 100,
                      onChanged: (v) => preference(() => score = v.round()),
                    ),
                    TextButton(
                      onPressed: score == 0 ? null : () => ambience(p.id),
                      child: const Text('Play chapter theme'),
                    ),
                  ],
                  SwitchListTile(
                    value: fx,
                    title: const Text('Discovery sounds'),
                    onChanged: (v) => preference(() => fx = v),
                  ),
                  Text('Radio and effects · $volume%'),
                  Slider(
                    value: volume.toDouble(),
                    max: 100,
                    onChanged: (n) => preference(() => volume = n.round()),
                  ),
                  SwitchListTile(
                    value: motion,
                    title: const Text('Chapter transitions'),
                    onChanged: (v) => preference(() => motion = v),
                  ),
                  SwitchListTile(
                    value: vibrate,
                    title: const Text('Vibrate on discovery'),
                    onChanged: (v) => preference(() => vibrate = v),
                  ),
                ],
              ),
            ],
          ),
        ),
      );
    },
  );
}

class _SceneArt extends CustomPainter {
  const _SceneArt(this.id);
  final String id;
  @override
  void paint(Canvas c, Size size) {
    c.save();
    c.scale(size.width / 520, size.height / 180);
    final ink = Paint()
      ..color = const Color(0x68ffffff)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2;
    final glow = Paint()..color = const Color(0x36fff5c4);
    c.drawCircle(const Offset(427, 62), 47, glow);
    for (var i = 1; i < 35; i++) {
      c.drawCircle(
        Offset((i * 103) % 520.0, (i * 73) % 152.0),
        i % 3 + .5,
        glow,
      );
    }
    void line(double x, double y, double r, double b) =>
        c.drawLine(Offset(x, y), Offset(r, b), ink);
    switch (id) {
      case 'radio':
        line(367, 169, 414, 38);
        line(414, 38, 465, 169);
        line(384, 120, 441, 120);
        for (final d in [20.0, 36.0, 52.0]) {
          c.drawArc(
            Rect.fromCircle(center: const Offset(414, 38), radius: d),
            -.8,
            1.6,
            false,
            ink,
          );
        }
      case 'ruins':
        for (var i = 0; i < 5; i++) {
          c.drawRect(
            Rect.fromLTWH(389 - i * 13.0, 51 + i * 19.0, 53 + i * 26.0, 19),
            ink,
          );
        }
      case 'gallery':
        line(325, 67, 421, 23);
        line(421, 23, 512, 67);
        line(325, 67, 512, 67);
        for (var i = 0; i < 5; i++) {
          c.drawRect(Rect.fromLTWH(346 + i * 32.0, 68, 17, 70), ink);
        }
      case 'orbit':
        c.drawOval(const Rect.fromLTWH(325, 47, 200, 32), ink);
        c.drawCircle(const Offset(356, 60), 9, ink);
      case 'case':
        c.drawCircle(const Offset(389, 65), 39, ink);
        line(417, 93, 473, 152);
        for (var i = 0; i < 4; i++) {
          line(363, 50 + i * 10.0, 414, 50 + i * 10.0);
        }
      case 'contact':
        c.drawRect(
          const Rect.fromLTWH(0, 0, 520, 180),
          Paint()..color = const Color(0xff263d44),
        );
        line(0, 130, 520, 130);
        line(180, 102, 344, 102);
        line(180, 102, 220, 130);
        line(344, 102, 303, 130);
        for (var i = 0; i < 6; i++) {
          line(215 + i * 15.0, 102, 230 + i * 15.0, 128);
        }
        line(219, 102, 240, 72);
        line(240, 72, 280, 72);
        line(280, 72, 298, 102);
        line(430, 130, 437, 26);
        line(437, 26, 451, 130);
    }
    c.restore();
  }

  @override
  bool shouldRepaint(_SceneArt old) => old.id != id;
}

extension _FieldTools on _CampaignState {
  Widget fieldKit(
    CampaignScene task,
    Json state,
    List<int> chosen,
    ValueChanged<Json> change,
  ) {
    final mark = (state['mark'] as int?) ?? -1;
    void select(int i) => change({
      'answers': i < 0 ? <int>[] : [i],
      'failed': false,
    });
    switch (task.id) {
      case 'chart':
        return Column(
          children: [
            const Text('Harbour chart · KA transfer'),
            for (final item in [
              (1, 'N · North pier • KA until 21:10'),
              (0, '≈ · Barge • MK all night'),
              (2, 'S · South pier • KA from 21:11'),
            ])
              ListTile(
                selected: chosen.contains(item.$1),
                leading: const Icon(Icons.cell_tower),
                title: Text(item.$2),
                onTap: () => select(item.$1),
              ),
          ],
        );
      case 'rose':
        final turns = (state['turns'] as int?) ?? 0;
        return Row(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            IconButton(
              tooltip: 'Turn left',
              onPressed: () => change({'turns': (turns + 3) % 4}),
              icon: const Icon(Icons.rotate_left),
            ),
            RotatedBox(
              quarterTurns: turns,
              child: const Icon(Icons.navigation, size: 58),
            ),
            IconButton(
              tooltip: 'Turn right',
              onPressed: () => change({'turns': (turns + 1) % 4}),
              icon: const Icon(Icons.rotate_right),
            ),
            Text(['North', 'East', 'South', 'West'][turns]),
          ],
        );
      case 'survey':
      case 'delta-chart':
        return Column(
          children: [
            const Text(
              'East → 0 to 4     North ↑ 0 to 4\nWell (1,1). Tap to mark a square or use the coordinates below.',
            ),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 300),
              child: AspectRatio(
                aspectRatio: 1,
                child: LayoutBuilder(
                  builder: (_, bounds) => GestureDetector(
                    onTapDown: (details) {
                      final x = (details.localPosition.dx / bounds.maxWidth * 5)
                          .floor()
                          .clamp(0, 4);
                      final y =
                          4 -
                          (details.localPosition.dy / bounds.maxHeight * 5)
                              .floor()
                              .clamp(0, 4);
                      final idx = task.tiles.indexOf('($x,$y)');
                      change({
                        'mark': x + y * 5,
                        'answers': idx < 0 ? <int>[] : [idx],
                        'failed': false,
                      });
                    },
                    child: CustomPaint(painter: _SignalMap(task.id, mark)),
                  ),
                ),
              ),
            ),
            if (mark >= 0)
              Text(
                'Marker (${mark % 5},${mark ~/ 5})${chosen.isEmpty ? ' · Outside surveyed positions' : ''}',
              ),
          ],
        );
      case 'grid':
      case 'buffer':
        final critical = task.id == 'grid' ? 80 : 85;
        final draw = chosen.isEmpty ? 0 : int.parse(task.tiles[chosen.first]);
        return Column(
          children: [
            for (final item in [
              ('Life support', critical - 40),
              ('Steering', 25),
              ('Shield', 15),
              ('Recovery', draw),
            ])
              Row(
                children: [
                  Expanded(child: Text(item.$1)),
                  Expanded(child: LinearProgressIndicator(value: item.$2 / 50)),
                  Text('   ${item.$2}'),
                ],
              ),
            Slider(
              min: 0,
              max: 40,
              divisions: 8,
              value: draw.toDouble(),
              onChanged: (v) => select(task.tiles.indexOf('${v.round()}')),
            ),
            Text(
              'Draw ${critical + draw}/100 · ${100 - critical - draw} unallocated',
            ),
          ],
        );
      case 'knots':
      case 'square':
      case 'rehearsal':
        final spent = task.id == 'knots'
            ? 6
            : task.id == 'square'
            ? 15
            : 0;
        final used = chosen.isEmpty
            ? spent
            : switch (task.id) {
                'knots' => spent + int.parse(task.tiles[chosen.first]) * 3 + 2,
                'square' =>
                  24 - int.parse(task.tiles[chosen.first].split(' ').first),
                _ => int.parse(task.tiles[chosen.first].split(' ').first),
              };
        return Column(
          children: [
            Wrap(
              spacing: 2,
              children: [
                for (int i = 0; i < 24; i++)
                  Container(
                    height: i % 6 == 0 ? 33 : 24,
                    width: 8,
                    color: i < spent
                        ? amber
                        : i < used
                        ? mint
                        : Colors.grey,
                  ),
              ],
            ),
            Text(
              'Stage clock · $used / 24 seconds${used > 24 ? ' · Overtime' : ''}',
            ),
          ],
        );
      case 'contact-sheet':
      case 'edition-time':
      case 'wake-route':
      case 'cue-sheet':
        return Column(
          children: [
            for (final (i, tile) in chosen.indexed)
              ListTile(
                leading: Text('${i + 1}'),
                title: Text(task.tiles[tile]),
                trailing: IconButton(
                  tooltip: 'Move earlier',
                  onPressed: i == 0
                      ? null
                      : () {
                          final order = chosen.toList();
                          order.insert(i - 1, order.removeAt(i));
                          change({'answers': order, 'failed': false});
                        },
                  icon: const Icon(Icons.arrow_upward),
                ),
              ),
          ],
        );
      default:
        return const SizedBox.shrink();
    }
  }

  String feedbackFor(CampaignScene current, List<int> chosen) {
    final i = chosen.indexed
        .where((p) => p.$1 >= current.key.length || current.key[p.$1] != p.$2)
        .firstOrNull;
    if (i == null) {
      return current.hint;
    }
    final picked = current.tiles[i.$2];
    if (current.id == 'alibi') {
      return picked == 'Weather alert'
          ? 'The weather cannot place a vessel at either pier. Find a dated sighting.'
          : 'First establish the antenna location, then place the launch beside it.';
    }
    if (current.id == 'chart') {
      return picked == 'Barge'
          ? 'MK does not match your intercepted letters.'
          : 'The North relay had already disconnected at 21:12.';
    }
    if (current.id == 'report' || current.id == 'custody') {
      return '$picked cannot establish the required claim on its own. Separate location evidence from authorization.';
    }
    return 'Revisit $picked at position ${i.$1 + 1}. ${current.hint}';
  }

  Future<void> ambience(String id) async {
    if (score == 0) {
      return;
    }
    final base = {
      'radio': 147,
      'orbit': 110,
      'case': 131,
      'ruins': 165,
      'gallery': 196,
    }[id]!;
    // A 4-section procedural score assembled in the existing tone engine.
    // Each story has its own interval pattern and pulse.
    final shape = {
      'radio': [0, 7, 3, 0, 10, 7, 2, 5],
      'orbit': [0, 12, 7, 14, 9, 5, 7, 2],
      'case': [0, 3, 5, 1, 7, 8, 5, 3],
      'ruins': [0, 7, 10, 5, 12, 7, 5, 2],
      'gallery': [0, 3, 10, 8, 7, 2, 8, 5],
    }[id]!;
    final sounds = <_Tone>[];
    final beat = {
      'radio': 595,
      'orbit': 800,
      'case': 735,
      'ruins': 775,
      'gallery': 525,
    }[id]!;
    for (final (bar, key) in [0, 5, -2, 0].indexed) {
      for (var i = 0; i < 8; i++) {
        final start = (bar * 8 + i) * beat;
        final step = bar == 3 && i == 7 ? 0 : shape[bar == 2 ? 7 - i : i] + key;
        final hz = (base * math.pow(2, step / 12)).round();
        sounds.add((start: start, hz: hz, ms: beat * (i.isEven ? 5 : 3) ~/ 6));
        if (i.isOdd && i < 7 && bar != 0) {
          sounds.add((
            start: start + beat * 2 ~/ 3,
            hz: (hz * 1.5).round(),
            ms: beat ~/ 5,
          ));
        }
      }
    }
    try {
      await _ExerciseState.audio.invokeMethod<void>(
        'play',
        _samples(sounds, score),
      );
    } catch (_) {
      if (mounted) {
        notice(context, 'Sound unavailable');
      }
    }
  }
}
