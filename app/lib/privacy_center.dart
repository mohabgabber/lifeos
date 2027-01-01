part of 'main.dart';

class _PrivacyCenter extends StatefulWidget {
  const _PrivacyCenter(this.api);
  final LedgerApi api;
  @override
  State<_PrivacyCenter> createState() => _PrivacyCenterState();
}

class _PrivacyCenterState extends State<_PrivacyCenter> {
  // Explicit UI labels mirror privacyScope in privacy.go. The server always
  // checks ownership, the relevant app grants and fresh authentication.
  static const scopes = {
    'diary': 'Journal entries and attachments',
    'writing': 'Earlier reflections and voice notes',
    'routes': 'Location history and saved places',
    'browser': 'Website and app usage history',
    'planning': 'Private calendar, tasks and plans',
    'time': 'Time logs and completed activities',
    'wellbeing': 'Daily health logs and recipes',
    'reflections': 'Daily reflections and focus logs',
    'health': 'Health entries and saved foods',
    'goals': 'Health goals and plans',
    'profile': 'Health profile and AI preferences',
    'coaching': 'Daily coaching preferences',
    'photos': 'Health progress photos',
    'mind': 'Mood, meditation and sound presets',
  };
  static const guides = [
    (
      Icons.lock_outline,
      'Who can see my data?',
      'Private items are visible to you in LifeOS. Shared items are available to their recipients. Household administrators manage members and can reset passwords. An app PIN limits access in LifeOS. The server operator controls storage, backups and server keys.',
    ),
    (
      Icons.menu_book_outlined,
      'Journal',
      'Drafts stay on this device until saved. Writing, photos, recordings and transcripts sync to your server. Camera, photo and microphone access are used when you add media. Transcription goes to the configured Whisper worker. Cloud narration sends text to your server, while device-only narration stays here.',
    ),
    (
      Icons.favorite_outline,
      'Health',
      'With permission, sensor readings, workouts, health measurements and food logs sync to your server. A local summary supports offline use. Product lookup may send a barcode to Open Food Facts. Meal recognition can send an image to an AI provider configured by the operator. Progress photos are separate.',
    ),
    (
      Icons.place_outlined,
      'Daily and location',
      'Daily caches your plan and pending edits here. Calendar imports, work logs and visits sync to your server. Location permission lets the phone collect coordinates for your private route history. Deleting routes also clears place names and pauses uploads. Choose Resume in Daily to start again.',
    ),
    (
      Icons.public,
      'Browser and app use',
      'With usage access, app activity can sync to your server. The paired browser stores pending samples locally and sends domains, categories and time totals. Title classification runs locally. Open the companion popup to review its permissions, pause or disconnect. Deleting records here does not turn off collection.',
    ),
    (
      Icons.account_balance_wallet_outlined,
      'Finance',
      'Pending changes and receipt scans can stay on this device. Accounts and receipts sync to your server. Shared accounts are visible to their members. Quote providers may receive symbols. Use Finance to export transactions or manage ledger records. A privacy deletion never alters shared balances.',
    ),
    (
      Icons.devices_outlined,
      'Copies and retention',
      'Synced records remain until removed or a retention policy applies. A deletion removes the selected private records on your server. Briefing caches are invalidated. Opaque retry identifiers and deletion times prevent older devices from restoring erased records. Unsent edits, existing downloads, backups and saved references in other entries are independent. Ask your operator when backups expire.',
    ),
  ];

  static const scopeNotes = {
    'profile': 'Includes your Health coaching profile, body details and opt-ins. A reset turns off cloud coaching and photo analysis.',
    'coaching': 'Includes Daily coaching preferences. A reset turns off cloud coaching.',
    'routes': 'Includes private visits, GPS trails and saved place names. A date filter excludes saved names. Deleting pauses location uploads until you resume them in Daily.',
    'browser': 'After deletion, cumulative app and browser summaries that started before deletion are skipped. New full days can sync.',
    'health': 'Includes recorded meals, workouts, routines, measurements, steps, recipes and saved foods. Step totals resume on a new full day. Goals and progress photos have separate controls.',
    'goals': 'Includes current targets, previous target values and your Health plan. Logged measurements stay.',
    'planning': 'Includes private events, appointments, tasks, shifts, time blocks, groceries and plans. Shared events and Projects tasks stay.',
    'diary': 'Includes text, recordings, photos and available transcripts. Saved copies in other apps and unsent drafts stay.',
    'writing': 'Includes archived private prompts, reflections and their original voice recordings. New Journal entries stay.',
    'wellbeing': 'Includes activity, sleep, measurement, nutrition, photo, recipe, training, coffee and medication records in Daily. Unlock Health and Daily first.',
    'reflections': 'Includes Daily meditation, reflection, thought, sound and focus records. Unlock both Daily and the related wellbeing section first.',
    'time': 'Includes logged work, timeline and completion records. Planned time blocks are separate.',
    'photos': 'Includes each saved progress photo and its view and date. Removing the photo also removes its preview.',
    'mind': 'Includes your mood, meditation, sound mix and preset records. Your writing stays separate.',
  };
  bool busy = false;
  String status = '';
  String diagnostics = '';
  bool probing = false;
  Future<void> checkServer() async {
    if (probing) return;
    setState(() {
      probing = true;
      diagnostics = 'Checking connection…';
    });
    final clock = Stopwatch()..start();
    String result;
    try {
      final response = await widget.api
          .request('health', authenticated: false)
          .timeout(const Duration(seconds: 8));
      result = response['ok'] == true
          ? 'Reachable in ${clock.elapsedMilliseconds} ms'
          : 'Server health check failed';
    } catch (_) {
      result = 'Unreachable. Check your connection and server status.';
    }
    if (mounted) {
      setState(() {
        probing = false;
        diagnostics = result;
      });
    }
  }

  bool checkingProviders = false;
  String providers = '';
  Future<void> checkProviders() async {
    final api = widget.api;
    final lease = api.sessionRevision;
    setState(() {
      checkingProviders = true;
      providers = '';
    });
    var result = 'Unlock LifeOS and check your server connection.';
    try {
      final config = await api.post('v1/privacy/providers', {});
      String state(String key) => switch (config[key]) {
        true => 'Enabled',
        false => 'Off',
        _ => 'Unlock the app to check',
      };
      result = [
        config['cloudflare'] == true
            ? 'Cloudflare is configured for optional coaching and image recognition.'
            : 'Cloudflare coaching is unavailable on this server.',
        'Daily questions and briefing context · ${state("daily")}',
        'Health questions and briefing context · ${state("health")}',
        'Health photo analysis · ${state("photos")}',
        config['whisper'] == true
            ? 'Whisper is configured for Journal recordings.'
            : 'Journal transcription is not configured.',
        'This is a settings check. No prompts, images or recordings were sent.',
      ].join('\n');
    } on Object {
      // Never include an upstream error or a provider URL here.
    }
    if (mounted) {
      setState(() {
        checkingProviders = false;
        if (lease == api.sessionRevision && !api.obscured.value) {
          providers = result;
        }
      });
    }
  }

  String scope = 'diary';
  DateTimeRange? dates;
  Future<void> run(bool deleting) async {
    final api = widget.api;
    final lease = api.sessionRevision;
    var pass = '', code = '', confirm = '';
    final selected = scope;
    final range = dates;
    final title = scopes[selected]!;
    final body = await showDialog<Json>(
      context: context,
      builder: (c) => StatefulBuilder(
        builder: (c, refresh) => AlertDialog(
          title: Text(
            deleting ? 'Delete private records?' : 'Export private records',
          ),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: Theme.of(c).textTheme.titleMedium),
                gap(8),
                Text(scopeNotes[selected]!),
                if (!deleting && range != null) ...[
                  gap(8),
                  Text(
                    'UTC · ${range.start.toIso8601String().substring(0, 10)} – ${range.end.toIso8601String().substring(0, 10)}',
                  ),
                ],
                gap(12),
                Text(
                  deleting
                      ? 'Permanently delete this category from your account on the server, across all dates. Other categories and shared records stay. Offline copies, backups and unsent edits may remain. Check your operator’s backup retention policy and sync your devices first.'
                      : 'The ZIP is unencrypted. Save it somewhere private. Keep LifeOS unlocked until the transfer finishes. You can select a shorter period if storage is low.',
                ),
                gap(16),
                TextField(
                  onChanged: (v) => refresh(() => pass = v),
                  obscureText: true,
                  autocorrect: false,
                  enableSuggestions: false,
                  decoration: const InputDecoration(
                    labelText: 'Current password',
                  ),
                ),
                gap(12),
                TextField(
                  onChanged: (v) => code = v,
                  autocorrect: false,
                  decoration: const InputDecoration(
                    labelText: 'Two-step code if enabled',
                  ),
                ),
                if (deleting) ...[
                  gap(12),
                  TextField(
                    onChanged: (v) => refresh(() => confirm = v),
                    decoration: const InputDecoration(
                      labelText: 'Type DELETE to confirm',
                    ),
                  ),
                ],
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: pass.isEmpty || (deleting && confirm != 'DELETE')
                  ? null
                  : () {
                      Navigator.pop(c, <String, dynamic>{
                        'scope': selected,
                        'currentPassword': pass,
                        'code': code.trim(),
                        if (deleting) 'confirmation': 'DELETE $selected',
                        if (!deleting && range != null) ...{
                          'from': range.start.toIso8601String().substring(
                            0,
                            10,
                          ),
                          'through': range.end.toIso8601String().substring(
                            0,
                            10,
                          ),
                        },
                      });
                    },
              child: Text(deleting ? 'Delete permanently' : 'Save ZIP'),
            ),
          ],
        ),
      ),
    );
    if (body == null ||
        !mounted ||
        api.sessionRevision != lease ||
        api.obscured.value) {
      return;
    }
    setState(() {
      busy = true;
      if (deleting) providers = '';
      status = deleting ? 'Deleting…' : 'Preparing your private export…';
    });
    String message;
    try {
      if (deleting) {
        final r = await api.post('v1/privacy/delete', body);
        final app = switch (selected) {
          'health' || 'photos' || 'goals' || 'profile' => 'health',
          'diary' => 'diary',
          'writing' => 'mind-journal',
          'mind' => 'mind',
          _ => 'daily',
        };
        if (api.sessionRevision != lease) {
          if (mounted) setState(() => busy = false);
          return;
        }
        api.discovery.invalidate(app, revoke: true);
        if (app == 'health' && r['member'] is String) {
          final key = _activityKey(api, r['member']);
          // Only purge the last saved summary. Pending changes are separate.
          try {
            await api.exclusiveStorage(
              () => LedgerApi.storage.delete(key: 'health.overview.$key'),
            );
          } catch (_) {
            if (mounted) {
              setState(() {
                busy = false;
                status = 'Deleted on the server. Unlock your device and refresh Health to replace the offline summary.';
              });
            }
            return;
          }
        }
        message =
            'Deleted ${r["deleted"]} ${selected == "routes" ? "visits and route days, plus saved places" : "private records"}. Refresh other open views.';
      } else {
        message =
            await api.exportPersonal(
              body,
              onProgress: (bytes) {
                if (mounted && api.sessionRevision == lease) {
                  setState(
                    () => status =
                        'Downloading · ${(bytes / 1048576).toStringAsFixed(1)} MiB',
                  );
                }
              },
            )
            ? 'Private export saved.'
            : 'Export cancelled.';
      }
    } catch (e) {
      message = e is ApiFailure && e.code == 423
          ? 'Unlock the selected app first.'
          : reason(e);
    }
    if (mounted) {
      setState(() {
        busy = false;
        status = message;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final api = widget.api;
    final colors = Theme.of(context).colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.all(22),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(24),
            gradient: LinearGradient(
              colors: [
                colors.primary.withValues(alpha: .16),
                colors.surfaceContainerHigh,
              ],
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.shield_outlined, color: colors.primary, size: 32),
              gap(12),
              Text(
                'Privacy Center',
                style: Theme.of(context).textTheme.headlineSmall,
              ),
              gap(8),
              SelectableText(api.origin),
              gap(6),
              Text(
                api.recordPerformance
                    ? 'Performance reporting enabled'
                    : 'Performance reporting off',
              ),
            ],
          ),
        ),
        gap(20),
        ExpansionTile(
          leading: const Icon(Icons.cloud_outlined),
          title: const Text('AI and voice services'),
          childrenPadding: const EdgeInsets.fromLTRB(18, 4, 18, 18),
          children: [
            const Text(
              'See which optional services can receive your text, images or recordings. Device-only narration stays local. Server narration uses the operator’s configured speech worker.',
            ),
            gap(12),
            OutlinedButton.icon(
              onPressed: checkingProviders ? null : checkProviders,
              icon: const Icon(Icons.manage_search),
              label: Text(
                checkingProviders ? 'Checking…' : 'Check my settings',
              ),
            ),
            if (providers.isNotEmpty) ...[
              gap(12),
              Semantics(
                liveRegion: true,
                child: Text(providers, style: const TextStyle(height: 1.65)),
              ),
            ],
          ],
        ),
        for (final guide in guides)
          ExpansionTile(
            leading: Icon(guide.$1),
            title: Text(guide.$2),
            childrenPadding: const EdgeInsets.fromLTRB(18, 4, 18, 18),
            children: [Text(guide.$3, style: const TextStyle(height: 1.55))],
          ),
        gap(24),
        Text(
          'Manage private records',
          style: Theme.of(context).textTheme.titleLarge,
        ),
        gap(10),
        const Text(
          'Choose one category. Export or delete applies only to your private records in that category.',
        ),
        gap(12),
        DropdownButtonFormField<String>(
          initialValue: scope,
          isExpanded: true,
          items: [
            for (final x in scopes.entries)
              DropdownMenuItem(
                value: x.key,
                child: Text(x.value, overflow: TextOverflow.ellipsis),
              ),
          ],
          onChanged: busy
              ? null
              : (s) => setState(() {
                  scope = s!;
                  status = '';
                }),
        ),
        gap(12),
        Text(
          scopeNotes[scope]!,
          style: Theme.of(context).textTheme.bodyMedium
              ?.copyWith(height: 1.45, color: colors.onSurfaceVariant),
        ),
        gap(16),
        Wrap(
          spacing: 10,
          runSpacing: 10,
          children: [
            OutlinedButton.icon(
              icon: const Icon(Icons.date_range_outlined),
              onPressed: busy
                  ? null
                  : () async {
                      final picked = await showDateRangePicker(
                        context: context,
                        firstDate: DateTime(1970),
                        lastDate: DateTime.now().add(const Duration(days: 1)),
                        initialDateRange: dates,
                        helpText: 'Creation dates in UTC',
                      );
                      if (mounted && picked != null) {
                        setState(() => dates = picked);
                      }
                    },
              label: Text(
                dates == null
                    ? 'Export all dates'
                    : '${dates!.start.toString().substring(0, 10)} – ${dates!.end.toString().substring(0, 10)}',
              ),
            ),
            if (dates != null)
              TextButton(
                onPressed: busy ? null : () => setState(() => dates = null),
                child: const Text('Clear dates'),
              ),
            FilledButton.icon(
              onPressed: busy ? null : () => run(false),
              icon: const Icon(Icons.file_download_outlined),
              label: const Text('Export'),
            ),
            TextButton.icon(
              onPressed: busy ? null : () => run(true),
              icon: Icon(Icons.delete_outline, color: colors.error),
              label: Text(
                'Delete all dates',
                style: TextStyle(color: colors.error),
              ),
            ),
          ],
        ),
        if (busy || status.isNotEmpty) gap(14),
        if (busy) const LinearProgressIndicator(),
        if (busy) gap(10),
        if (status != '') Semantics(liveRegion: true, child: Text(status)),
        gap(24),
        ExpansionTile(
          title: const Text('Diagnostic preview'),
          leading: const Icon(Icons.monitor_heart_outlined),
          children: [
            const Text(
              'Copy this summary if you need help. It excludes names, hosts, record contents and credentials. Nothing is submitted automatically.',
            ),
            gap(10),
            SelectableText(
              'LifeOS · ${windowsClient ? "Windows" : "Android"}\nStart: ${api.offlineStart ? "Offline" : "Online"}\nPerformance reporting: ${api.recordPerformance ? "On" : "Off"}\nChannel: ${api.updateChannel}\n$diagnostics',
            ),
            OutlinedButton.icon(
              onPressed: probing ? null : checkServer,
              icon: const Icon(Icons.lan_outlined),
              label: const Text('Test connection'),
            ),
          ],
        ),
      ],
    );
  }
}
