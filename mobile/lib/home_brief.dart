part of 'main.dart';

class _DayBrief extends StatefulWidget {
  const _DayBrief(this.api, this.open, {this.zone});
  final String? zone;
  final LedgerApi api;
  final ValueChanged<String> open;
  @override
  State<_DayBrief> createState() => _DayBriefState();
}

class _DayBriefState extends State<_DayBrief> with WidgetsBindingObserver {
  Timer? poll, refresh, boundary;
  String? requested;
  bool delayedEdition = false;
  bool get reading => widget.api.narrationApp == 'home';
  void playbackChanged() {
    if (!mounted || reading || !delayedEdition) {
      return;
    }
    delayedEdition = false;
    scheduleMicrotask(() {
      if (mounted) {
        invalidate();
      }
    });
  }

  bool currentEdition(Json value) {
    final zone = widget.zone ?? value['zone'] as String?;
    if (zone != null && value['zone'] != zone) {
      return false;
    }
    final instant = skyTime(DateTime.now(), zone);
    final phase = switch (instant.hour) {
      < 5 || >= 22 => 'night',
      < 12 => 'morning',
      < 18 => 'afternoon',
      _ => 'evening',
    };
    return value['period'] == phase && value['day'] == _healthDate(instant);
  }

  void invalidate() {
    if (!mounted) {
      return;
    }
    final token = widget.api.token;
    seq++;
    refresh?.cancel();
    if (widget.api.obscured.value || token.isEmpty) {
      setState(() {
        day = null;
        prepared = null;
      });
      return;
    }
    refresh = Timer(const Duration(milliseconds: 600), () {
      if (mounted && TickerMode.valuesOf(context).enabled) {
        unawaited(load());
      }
    });
  }

  @override
  void didUpdateWidget(_DayBrief oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.zone != widget.zone) {
      day = null;
      prepared = null;
      invalidate();
    }
  }

  void nextBoundary() {
    boundary?.cancel();
    final instant = skyTime(
      DateTime.now(),
      widget.zone ?? day?['zone'] as String?,
    );
    final hour = [5, 12, 18, 22, 24].firstWhere((v) => v > instant.hour);
    boundary = Timer(
      Duration(
        seconds:
            (hour - instant.hour) * 3600 -
            instant.minute * 60 -
            instant.second +
            1,
      ),
      () {
        if (!mounted) {
          return;
        }
        if (day != null && !currentEdition(day!)) {
          setState(() {
            day = null;
            prepared = null;
          });
        }
        if (!widget.api.obscured.value &&
            TickerMode.valuesOf(context).enabled) {
          unawaited(load());
        }
      },
    );
  }

  int seq = 0;
  Json? day;
  String? prepared;
  String cacheId(String token) =>
      'home.brief.${sha256.convert(utf8.encode('${widget.api.origin}/$token'))}';
  Future<void> cached(int version, String token) async {
    try {
      final raw = await LedgerApi.storage.read(key: cacheId(token));
      if (raw == null || token.isEmpty) {
        return;
      }
      final data = jsonDecode(raw) as Json;
      final when = DateTime.parse(data['saved']).toLocal(),
          now = DateTime.now();
      if (day != null ||
          data['brief'] is! Json ||
          !currentEdition(data['brief']) ||
          widget.api.obscured.value ||
          now.difference(when) > const Duration(hours: 7) ||
          when.isAfter(now) ||
          !mounted ||
          token != widget.api.token ||
          version != seq) {
        return;
      }
      setState(() {
        day = data['brief'];
        prepared =
            '${DateUtils.isSameDay(when, now) ? "today" : "yesterday"} at ${TimeOfDay.fromDateTime(when).format(context)}';
        edit = false;
        error = false;
      });
    } catch (_) {}
  }

  bool more = false, edit = false, error = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    widget.api.briefChanges.addListener(invalidate);
    widget.api.audioStrip.addListener(playbackChanged);
    widget.api.obscured.addListener(invalidate);
    nextBoundary();
    load();
    poll = Timer.periodic(const Duration(minutes: 5), (_) {
      if (mounted &&
          TickerMode.valuesOf(context).enabled &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        load();
      }
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed &&
        TickerMode.valuesOf(context).enabled) {
      load();
    }
  }

  @override
  void dispose() {
    widget.api.briefChanges.removeListener(invalidate);
    widget.api.audioStrip.removeListener(playbackChanged);
    widget.api.obscured.removeListener(invalidate);
    boundary?.cancel();
    refresh?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    poll?.cancel();
    super.dispose();
  }

  Future<void> load([
    String op = '',
    String key = '',
    bool retry = true,
  ]) async {
    if (widget.api.obscured.value) {
      return;
    }
    if (!reading && day != null && !currentEdition(day!)) {
      setState(() {
        day = null;
        prepared = null;
      });
    }
    final version = ++seq, token = widget.api.token;
    try {
      if (day == null && !widget.api.offlineStart) {
        unawaited(cached(version, token));
      }
      if (widget.api.offlineStart) {
        await cached(version, token);
        return;
      }
      final result = await widget.api.post('v1/handoff', {
        'op': 'brief',
        'state': {'op': op, 'key': key, 'day': day?['day'] ?? ''},
      });
      if (mounted && version == seq && widget.api.token == token) {
        if (widget.api.obscured.value) {
          return;
        }
        if (reading && day != null && result['audio'] != day!['audio']) {
          if (op.isEmpty || op == 'edit-copy') {
            if (result['partial'] != true) {
              delayedEdition = true;
              return;
            }
          }
          widget.api.audioStrip.value?.close();
        }
        final save =
            day?['audio'] != result['audio'] ||
            day?['day'] != result['day'] ||
            op.isNotEmpty ||
            prepared != null ||
            day?['partial'] != result['partial'];
        setState(() {
          day = result;
          error = false;
          prepared = null;
        });
        nextBoundary();
        if (result['offerStyle'] == true &&
            requested != result['styleKey'] &&
            op.isEmpty) {
          requested = result['styleKey'];
          unawaited(load('edit-copy', requested!, false));
        }
        if (save) {
          try {
            await LedgerApi.storage.write(
              key: cacheId(token),
              value: jsonEncode({
                'saved': DateTime.now().toIso8601String(),
                'brief': result,
              }),
            );
          } catch (_) {}
        }
      }
    } catch (e) {
      if (!mounted || version != seq || widget.api.token != token) {
        return;
      }
      if (op == 'edit-copy') {
        return;
      }
      // Retries apply only to reads. Repeating a preference toggle could
      // undo a change whose response was interrupted.
      if (retry &&
          op.isEmpty &&
          e is ApiFailure &&
          (e.network || e.code >= 500)) {
        await Future<void>.delayed(const Duration(milliseconds: 800));
        if (mounted && version == seq && widget.api.token == token) {
          await load('', '', false);
        }
        return;
      }
      if (e is ApiFailure && (e.network || e.code >= 500)) {
        await cached(version, token);
        if (mounted && version == seq && day != null) {
          setState(() => error = true);
          return;
        }
        if (mounted &&
            version == seq &&
            widget.api.token == token &&
            prepared == null) {
          setState(() {
            day = null;
            error = true;
          });
        }
        return;
      }
      setState(() {
        day = null;
        error = true;
      });
      try {
        await LedgerApi.storage.delete(key: cacheId(token));
      } catch (_) {}
    }
  }

  void go(Json x) {
    widget.api.libraryJump = x;
    widget.open(x['app']);
  }

  @override
  Widget build(BuildContext context) {
    final d = day;
    if (d == null || d['items'] is! List || d['period'] is! String) {
      return error
          ? ListTile(
              contentPadding: EdgeInsets.zero,
              title: const Text('Your agenda is unavailable right now.'),
              subtitle: const Text('Open Daily to check saved plans.'),
              onTap: () => widget.open('daily'),
              trailing: IconButton(
                tooltip: 'Refresh briefing',
                onPressed: () => load(),
                icon: const Icon(Icons.refresh),
              ),
            )
          : const SizedBox(height: 140);
    }
    final phase = d['period'];
    final items = (d['items'] as List).cast<Json>();
    final (color, icon) = switch (phase) {
      'morning' => (const Color(0xff64e0ba), Icons.wb_sunny_outlined),
      'afternoon' => (const Color(0xff8bbfff), Icons.wb_twilight),
      _ => (const Color(0xffc8a5ff), Icons.bedtime_outlined),
    };
    final title = 'Your $phase';
    final theme = Theme.of(context);
    final accent = Color.lerp(theme.colorScheme.onSurface, color, .68)!;
    return Container(
      margin: const EdgeInsets.symmetric(vertical: 14),
      padding: EdgeInsets.all(windowsClient ? 24 : 16),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(24),
        border: Border.all(color: color.withValues(alpha: .22)),
        gradient: LinearGradient(
          begin: Alignment.bottomLeft,
          end: Alignment.topRight,
          colors: [color.withValues(alpha: .03), color.withValues(alpha: .15)],
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, color: accent),
              const SizedBox(width: 10),
              Expanded(child: Text(title, style: theme.textTheme.titleMedium)),
              Text(
                d['changed'] == true ? 'Updated' : d['day'],
                style: theme.textTheme.labelSmall,
              ),
              if (prepared == null)
                IconButton(
                  tooltip: 'Briefing preferences',
                  onPressed: () => setState(() => edit = !edit),
                  icon: const Icon(Icons.tune, size: 19),
                ),
            ],
          ),
          if (edit) ...[
            for (final id in ['daily', 'projects', 'health', 'music', 'cinema'])
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                value: d['hidden'][id] != true,
                onChanged: (_) => load('topic', id),
                title: Text(_appLabels[id]!),
                secondary: !['music', 'cinema'].contains(id)
                    ? IconButton(
                        tooltip: 'Prioritize',
                        onPressed: () => load('priority', id),
                        icon: Icon(
                          d['priority'] == id ? Icons.star : Icons.star_border,
                        ),
                      )
                    : null,
              ),
            if (d['reviewed'] > 0)
              TextButton(
                onPressed: () => load('reset'),
                child: const Text('Restore suggestions'),
              ),
          ],
          if (prepared != null)
            Text('Saved $prepared', style: theme.textTheme.labelSmall),
          if (error)
            TextButton.icon(
              onPressed: () => load(),
              icon: const Icon(Icons.refresh),
              label: const Text('Refresh saved briefing'),
            ),
          AnimatedSwitcher(
            duration: MediaQuery.disableAnimationsOf(context)
                ? Duration.zero
                : const Duration(milliseconds: 175),
            child: Text(
              d['lead'],
              key: ValueKey(d['lead']),
              style: theme.textTheme.bodyLarge?.copyWith(height: 1.45),
            ),
          ),
          if (d['partial'] == true)
            Text(
              'Some updates are unavailable. Showing the rest of your day.',
              style: theme.textTheme.bodySmall,
            ),
          const SizedBox(height: 10),
          for (final x in items.take(more ? 6 : 1)) ...[
            const Divider(height: 18),
            Row(
              children: [
                Expanded(
                  child: InkWell(
                    onTap: prepared == null ? () => go(x) : null,
                    borderRadius: BorderRadius.circular(12),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '${_appLabels[x["app"]]} ↗',
                            style: theme.textTheme.labelMedium?.copyWith(
                              color: accent,
                            ),
                          ),
                          Text(
                            x['title'],
                            style: theme.textTheme.titleLarge?.copyWith(
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 6),
                          Text(x['reason'], style: theme.textTheme.bodyMedium),
                        ],
                      ),
                    ),
                  ),
                ),
                if (prepared == null)
                  PopupMenuButton<String>(
                    tooltip: 'Suggestion options',
                    onSelected: (op) => load(op, x['key']),
                    itemBuilder: (_) => const [
                      PopupMenuItem(
                        value: 'done',
                        child: Text('Done for today'),
                      ),
                      PopupMenuItem(
                        value: 'dismiss',
                        child: Text('Dismiss for today'),
                      ),
                    ],
                  ),
              ],
            ),
          ],
          const SizedBox(height: 12),
          Wrap(
            spacing: 10,
            runSpacing: 6,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              Listen(
                api: widget.api,
                app: 'home',
                title: title,
                text: d['audio'],
                compact: true,
              ),
              if (prepared == null && d['minutes'] > 0)
                FilledButton.tonalIcon(
                  onPressed: () => go({
                    'app': 'daily',
                    'kind': 'focus',
                    'title': 'Focus',
                    'id': d['minutes'].toString(),
                  }),
                  icon: const Icon(Icons.timer_outlined, size: 18),
                  label: Text("Focus · ${d['minutes']} min"),
                ),
              if (items.length > 1)
                TextButton.icon(
                  onPressed: () => setState(() => more = !more),
                  icon: Icon(more ? Icons.expand_less : Icons.expand_more),
                  label: Text(more ? 'Less' : 'View plan'),
                ),
            ],
          ),
        ],
      ),
    );
  }
}
