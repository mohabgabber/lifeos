import 'dart:async';

import 'package:flutter/material.dart';

import 'api.dart';
import 'academy_feedback.dart';
import 'main.dart'
    show
        OptionalPinFields,
        alongsideFinance,
        appDock,
        workspacePage,
        appUpdate,
        appActions,
        input,
        reason,
        actionButton,
        coral;
import 'music.dart' show privateSheet;

class PrivateModule extends StatefulWidget {
  const PrivateModule({
    super.key,
    required this.api,
    required this.name,
    required this.title,
    required this.exit,
    required this.logout,
    required this.clear,
    required this.builder,
    this.embedded = false,
    this.backgroundDownload = false,
  });
  final LedgerApi api;
  final String name, title;
  final bool embedded, backgroundDownload;
  final Future<void> Function() exit, logout;
  final VoidCallback? clear;
  final Widget Function(ModuleSession) builder;
  @override
  State<PrivateModule> createState() => ModuleSession();
}

class ModuleSession extends State<PrivateModule> with WidgetsBindingObserver {
  Json grant = {}, auth = {};
  int epoch = 0, checked = 0;
  String view = 'Loading', error = '';
  bool checking = false;
  Timer? timer;
  int get now => DateTime.now().millisecondsSinceEpoch;
  bool get active => mounted && view == 'Open' && widget.api.token.isNotEmpty;
  LedgerApi get api => widget.api;
  Future<Json> call(String op, [Json? data]) async {
    final stamp = epoch;
    try {
      final result = await api.post('v1/${widget.name}/$op', data ?? {});
      if (!mounted || stamp != epoch) {
        throw const ApiFailure('The screen has closed.');
      }
      if (widget.name == 'learning' || widget.name == 'research') {
        academyFeedback(context, result, quiet: api.narrationApp != null);
      }
      return result;
    } on ApiFailure catch (e) {
      if (active && epoch == stamp) {
        if ((const {'projects', 'learning'}.contains(widget.name)) &&
            [401, 403, 423].contains(e.code)) {
          unawaited(widget.api.forgetShelf(widget.name));
        }
        if (e.code == 401) {
          unawaited(widget.logout());
        } else if ([403, 423].contains(e.code)) {
          unawaited(lock());
        }
      }
      rethrow;
    }
  }

  void draw() {
    if (mounted) {
      setState(() {});
    }
  }

  void settings() => widget.api.launchApp?.call('settings');
  Future<void> run(Future<void> Function() task) async {
    final version = epoch;
    try {
      error = '';
      await task();
    } catch (e) {
      if (!mounted || version != epoch) {
        return;
      }
      if (widget.name == 'projects' &&
          e is ApiFailure &&
          [401, 403, 423].contains(e.code)) {
        unawaited(widget.api.forgetShelf('projects'));
      }
      if (widget.name == 'learning' &&
          e is ApiFailure &&
          [401, 403, 423].contains(e.code)) {
        unawaited(widget.api.forgetShelf('learning'));
      }
      if (e is ApiFailure && e.code == 401) {
        await widget.logout();
        return;
      }
      if (e is ApiFailure && [403, 423].contains(e.code) && active) {
        await lock();
        return;
      }
      error = reason(e);
      draw();
    }
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(run(start));
    timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!active) {
        return;
      }
      if (expired) {
        unawaited(lock());
        return;
      }
      if (!checking &&
          now - checked > 15000 &&
          WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
        unawaited(run(check));
      }
    });
  }

  bool get expired =>
      DateTime.tryParse(grant['expiresAt'] ?? '')?.isBefore(DateTime.now()) ??
      true;
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (active && state == AppLifecycleState.resumed) {
      unawaited(run(expired ? lock : check));
    }
  }

  Future<void> start() async {
    final version = ++epoch;
    view = 'Loading';
    auth = {};
    draw();
    late final Json fresh;
    if (widget.backgroundDownload && widget.name == 'learning') {
      // A retained transfer must never navigate, close another vault or
      // unlock a course from an offline grant. Recheck the live session.
      fresh = await call('access');
      if (!mounted || version != epoch) {
        return;
      }
      if (fresh['member'] == null ||
          fresh['pinEnabled'] == true ||
          fresh['locked'] == true ||
          fresh['localIndex'] != null ||
          widget.api.obscured.value) {
        view = 'Locked';
        widget.api.transfers.finishRecovery('learning');
        draw();
        return;
      }
    } else if (const {
      'projects',
      'learning',
      'toolbox',
    }.contains(widget.name)) {
      fresh = await widget.api.enterLibrary(
        widget.name,
        () => call('access'),
        keepFinance: alongsideFinance(context),
      );
    } else {
      if (!alongsideFinance(context)) {
        await widget.api.post('v1/security/lock', {});
      }
      fresh = await call('access');
    }
    if (!mounted || version != epoch) {
      return;
    }
    checked = now;
    if (widget.name == 'learning' &&
        fresh['localIndex'] == null &&
        fresh['member'] != null) {
      unawaited(
        widget.api.saveShelf('learning', fresh, {'available': 'Courses'}),
      );
    }
    if (widget.name == 'toolbox' &&
        fresh['localIndex'] == null &&
        fresh['member'] != null) {
      unawaited(
        widget.api.saveShelf('toolbox', fresh, {'available': 'Device tools'}),
      );
    }
    grant = fresh;
    view = fresh['locked'] == true ? 'Locked' : 'Open';
    draw();
  }

  Future<void> check() async {
    if (!active || checking) {
      return;
    }
    checking = true;
    checked = now;
    final stamp = epoch;
    try {
      final info = await call('access');
      if (!active || stamp != epoch) {
        return;
      }
      if ((const {'projects', 'learning', 'toolbox'}.contains(widget.name)) &&
          (info['restricted'] != grant['restricted'] ||
              info['member'] != grant['member'] ||
              info['device'] != grant['device'] ||
              info['locked'] == true ||
              info['pinEnabled'] != grant['pinEnabled'])) {
        unawaited(widget.api.forgetShelf(widget.name));
        await lock();
        return;
      }
      if (info['locked'] == true || info['pinEnabled'] != grant['pinEnabled']) {
        await lock();
        return;
      }
      final reconnect =
          (const {'projects', 'learning', 'toolbox'}.contains(widget.name)) &&
          grant['localIndex'] != null;
      if (widget.name == 'learning' && info['member'] != null) {
        unawaited(
          widget.api.saveShelf('learning', info, {'available': 'Courses'}),
        );
      }
      grant = info;
      if (reconnect) {
        epoch++;
        draw();
      }
    } on ApiFailure catch (e) {
      if (!e.network) {
        rethrow;
      }
    } finally {
      checking = false;
    }
  }

  Future<void> lock() async {
    if (!active) {
      return;
    }
    if (api.narrationApp == widget.name) {
      api.audioStrip.value?.close();
    }
    epoch++;
    if (!widget.backgroundDownload) {
      widget.clear?.call();
    }
    view = 'Locked';
    auth = {};
    error = '';
    draw();
    try {
      await call('lock');
    } catch (_) {}
    if (mounted && !widget.backgroundDownload && grant['pinEnabled'] != true) {
      await run(start);
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    if (api.narrationApp == widget.name && !api.narrationMayContinue) {
      api.audioStrip.value?.close();
    }
    WidgetsBinding.instance.removeObserver(this);
    if (grant['pinEnabled'] == true) {
      unawaited(call('lock').then<void>((_) {}).catchError((_) {}));
    }
    super.dispose();
  }

  Future<void> pin() async {
    final choice = OptionalPinFields();
    final d = <String, dynamic>{};
    bool changed = false;
    await privateSheet(
      context,
      '${widget.title} PIN',
      (draw) => [
        ...choice.fields(d, draw, enabled: grant['pinEnabled'] == true),
        input(d, 'currentPassword', 'Current password', secret: true),
        input(d, 'code', 'Authenticator or recovery code', optional: true),
      ],
      () async {
        await call('pin', choice.payload(d));
        changed = true;
      },
    );
    if (mounted && changed) {
      if (api.narrationApp == widget.name) {
        api.audioStrip.value?.close();
      }
      await start();
    }
  }

  @override
  Widget build(BuildContext context) {
    final academy = widget.name == 'learning' || widget.name == 'research';
    if (active && !(academy && expired)) {
      return KeyedSubtree(key: ValueKey(epoch), child: widget.builder(this));
    }
    final area = widget.name == 'research'
        ? 'Research'
        : academyTarget(api, 'Overview');
    void select(String _) => draw();
    final gate = ListView(
      padding: const EdgeInsets.all(22),
      children: [
        if (error.isNotEmpty)
          ListTile(
            title: Text(error, style: TextStyle(color: coral)),
            trailing: TextButton(
              onPressed: () => run(start),
              child: const Text('Retry'),
            ),
          ),
        if (view == 'Locked') ...[
          input(
            auth,
            'pin',
            '${widget.title} PIN',
            keyboard: TextInputType.number,
            secret: true,
          ),
          actionButton(
            'Unlock ${widget.title}',
            Icons.lock_open,
            () => run(() async {
              await call('unlock', auth);
              if (mounted) {
                await start();
              }
            }),
          ),
          if (!widget.embedded ||
              const {'shield', 'mesh'}.contains(widget.name))
            TextButton(
              onPressed: () => run(pin),
              child: const Text('Change PIN'),
            ),
        ] else if (error.isEmpty)
          const Center(child: CircularProgressIndicator()),
      ],
    );
    if (widget.embedded) {
      return Material(type: MaterialType.transparency, child: gate);
    }
    return PopScope(
      canPop: false,
      child: workspacePage(
        workspace: widget.name,
        bottomNavigationBar: appDock(
          widget.exit,
          academy ? academyTabs(context, api, area, select) : null,
        ),
        appBar: AppBar(
          actions: appActions(context),
          bottom: appUpdate(context),
          automaticallyImplyLeading: false,
          leading: windowsClient && !academy
              ? IconButton(
                  tooltip: 'Switch apps',
                  icon: const Icon(Icons.apps_rounded),
                  onPressed: widget.exit,
                )
              : null,
          title: Text(academy ? 'Academy' : widget.title),
        ),
        body: SafeArea(child: gate),
      ),
    );
  }
}

const _academyEntries = {
  'Overview': ('learning', Icons.explore_outlined),
  'Courses': ('learning', Icons.school_outlined),
  'Flashcards': ('learning', Icons.style_outlined),
  'Insights': ('learning', Icons.insights_outlined),
};

bool visibleStudyItem(Json x) =>
    !const {'research'}.contains(x['app']) &&
    !(x['app'] == 'learning' &&
        const {'path', 'practice', 'wiki'}.contains(x['kind']));

String _liveArea(String area) => switch (area) {
  'Practice' || 'Assessment' => 'Courses',
  _ => _academyEntries.containsKey(area) ? area : 'Overview',
};

String academyTarget(LedgerApi api, String fallback) {
  fallback = _liveArea(fallback);
  final preferred = _liveArea(api.lastSection('academyDestination', fallback));
  return _academyEntries[preferred]?.$1 == _academyEntries[fallback]?.$1
      ? preferred
      : fallback;
}

void goAcademy(
  LedgerApi api,
  String current,
  String next,
  ValueChanged<String> select,
) {
  current = _liveArea(current);
  next = _liveArea(next);
  final app = _academyEntries[next]!.$1;
  api.rememberSection('academyDestination', next);
  if (app == _academyEntries[current]!.$1) {
    select(next);
  } else {
    api.launchApp?.call(app);
  }
}

void _lessonBack(LedgerApi api, String active) {
  api.libraryJump = api.returnLesson;
  api.returnLesson = null;
  goAcademy(api, active, 'Courses', (_) {});
}

NavigationBar academyTabs(
  BuildContext context,
  LedgerApi api,
  String active,
  ValueChanged<String> select,
) {
  String label(String key) => switch (key) {
    'Overview' => 'Home',
    _ => key,
  };
  final entries = _academyEntries.keys.toList();
  final resume =
      api.returnLesson != null && _academyEntries[active]?.$1 != 'learning';
  final primary = windowsClient || !resume ? entries.length : 4;
  final selected = entries.indexOf(active);
  Future<void> more() async {
    final choice = await showModalBottomSheet<String>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      builder: (ctx) => SafeArea(
        top: false,
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.fromLTRB(14, 0, 14, 16),
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(15, 0, 12, 10),
              child: Text(
                'More in Academy',
                style: Theme.of(ctx).textTheme.titleMedium,
              ),
            ),
            if (resume)
              ListTile(
                leading: const Icon(Icons.reply),
                title: const Text('Return to lesson'),
                onTap: () => Navigator.pop(ctx, 'resume'),
              ),
            for (final title in entries.skip(primary))
              ListTile(
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(16),
                ),
                selectedTileColor: Theme.of(ctx).colorScheme.primary
                    .withValues(alpha: .12),
                leading: Icon(_academyEntries[title]!.$2),
                title: Text(label(title)),
                selected: title == active,
                trailing: title == active
                    ? const Icon(Icons.check_rounded)
                    : null,
                onTap: () => Navigator.pop(ctx, title),
              ),
          ],
        ),
      ),
    );
    if (!context.mounted || choice == null) {
      return;
    }
    if (choice == 'resume') {
      _lessonBack(api, active);
      return;
    }
    goAcademy(api, active, choice, select);
  }

  return NavigationBar(
    selectedIndex: selected < 0
        ? 0
        : selected >= primary
        ? primary
        : selected,
    onDestinationSelected: (i) {
      if (i < primary) {
        goAcademy(api, active, entries[i], select);
      } else if (windowsClient) {
        _lessonBack(api, active);
      } else {
        unawaited(more());
      }
    },
    destinations: [
      for (final title in entries.take(primary))
        NavigationDestination(
          icon: Icon(_academyEntries[title]!.$2),
          label: label(title),
        ),
      if (!windowsClient && resume)
        const NavigationDestination(
          icon: Icon(Icons.more_horiz_rounded),
          label: 'More',
        )
      else if (resume)
        const NavigationDestination(
          icon: Icon(Icons.reply),
          label: 'Return to lesson',
        ),
    ],
  );
}
