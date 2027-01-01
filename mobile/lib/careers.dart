import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:file_picker/file_picker.dart';
import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart' as md;
import 'package:intl/intl.dart' show NumberFormat;

import 'academy_feedback.dart';
import 'academy_lab.dart';
import 'api.dart';
import 'experience_book.dart';
import 'career_audit_engine.dart';
import 'app_material.dart';
import 'native_controls.dart';

import 'package:flutter/foundation.dart' show listEquals;

import 'careers_analysis.dart';
import 'careers_cases.dart';
import 'careers_kernel.dart';
import 'careers_lab.dart';
import 'careers_workbook.dart';
import 'main.dart'
    show appDock, appActions, appUpdate, workspacePage, rows, reason;
import 'private_module.dart';
import 'narration.dart' show Listen;
part 'careers_profile.dart';
part 'careers_headings.dart';

part 'careers_overview.dart';
part 'careers_tools.dart';
part 'careers_notebook.dart';
part 'careers_chart.dart';
part 'careers_desk.dart';
part 'careers_scenarios.dart';
part 'careers_committee.dart';
part 'careers_replay.dart';
part 'career_audit.dart';
part 'career_inspection.dart';

String _number(num value, [int precision = 0]) =>
    NumberFormat.decimalPatternDigits(
      locale: 'en_US',
      decimalDigits: precision,
    ).format(value);
String _signed(num value, [int precision = 0]) =>
    '${value > 0 ? '+' : ''}${_number(value, precision)}';
String _pct(num value) => '${_number(value * 100, 2)}%';
const _tabs = ['Overview', 'Quant Lab', 'Corporate Dev', 'Files'];
const _views = [
  'Overview',
  'Quant Lab',
  'Corporate Dev',
  'Markets',
  'Forecasts',
  'Files',
  'Settings',
  'Assignment',
  'Practice review',
  'Review assignment',
  'Career record',
  'Recruitment',
  'FX stress test',
  'Acquisition model',
  'Backtest',
  'Historical replay',
  'Notebook',
  'Deal room',
  'Skill matrix',
  'Worksheets',
  'Committee',
];
const _space = SizedBox(height: 16);
const _section = SizedBox(height: 30);
const _mint = Color(0xff73ebc9);
const _night = Color(0xff0a121d);

class CareersWorkspace extends StatefulWidget {
  const CareersWorkspace({
    super.key,
    required this.room,
    this.launchIntent,
    this.marketsBuilder,
    this.forecastsBuilder,
  });
  final ValueNotifier<String?>? launchIntent;
  final Widget Function(ModuleSession)? marketsBuilder, forecastsBuilder;
  final ModuleSession room;
  @override
  State<CareersWorkspace> createState() => _CareersState();
}

class _CareersState extends State<CareersWorkspace> {
  ModuleSession get room => widget.room;
  LedgerApi get api => room.api;
  bool get active => mounted && room.active && !room.expired;
  bool get dark => Theme.of(context).brightness == Brightness.dark;
  Color get accent => dark ? _mint : const Color(0xff006b57);
  Color get cool => dark ? const Color(0xff89caef) : const Color(0xff195b89);
  Color get warm => dark ? const Color(0xffffc779) : const Color(0xff8b4c00);
  Color get bad => dark ? const Color(0xffff988d) : const Color(0xffb93326);
  Color get line =>
      Theme.of(context).colorScheme.outlineVariant.withValues(alpha: .64);
  Color get secondary => Theme.of(context).colorScheme.onSurfaceVariant;
  Color get panel => dark ? const Color(0xff111f2d) : const Color(0xfff0f5fa);
  late bool wide;
  List<Json> missions = [], series = [], experiments = [];
  Json profile = {}, model = {}, answer = {}, notebook = {};
  String source = '',
      view = 'Overview',
      track = 'deals',
      selected = '',
      issue = '';
  final List<String> history = [];
  final List<Json> undo = [], redo = [];
  String caseId = 'd01';
  int reviewYear = 2024, reviewBasket = 0;
  Json scenarios = {};
  final priorScenarios = <Json>[];
  final scenarioPredictions = <String, double>{};
  Json simulations = {};
  double? proposedPayment;
  double get payment => proposedPayment ?? deal.bidAt(50);
  double protectedShare = 50;
  int decisionA = 0, decisionB = 1;
  final committeeScroll = ScrollController();
  // The list stores its offset under a PageStorageKey. Descendant tiles
  // store booleans and must not inherit that offset as their open state.
  final panelStorage = PageStorageBucket();
  String recommendation = 'buy', rationale = '';
  int roundNumber = 0;
  List<Json> runs = [];
  int runIndex = 0, orderVersion = 0;
  double weight = 50;
  String thesis = '';
  final Map<String, int> versions = {};
  final Map<String, String> documentErrors = {};
  final Set<String> dirty = {};
  final drafts = <String, _Attempt>{};
  Timer? draftDelay;
  bool savingDraft = false;
  final editedDrafts = <String>{};
  Json savedDrafts = {};
  String latestDraft = '';
  final memo = TextEditingController();
  final Map<int, TextEditingController> editors = {};
  final List<Json> cells = [];
  bool busy = false, loaded = false;
  late final ExperienceBook reviews;
  String reviewID = '';
  int generation = 0, sheet = 0, selectedRow = 10;
  bool trace = true;
  String testIssue = '';
  double shock = 50;
  double lostShare = 0, contribution = 20;
  Json settings = {};
  Json spec = {
    'name': 'EUR trend',
    'start': '2015-01-01',
    'end': '2025-12-31',
    'symbol': 'USD',
    'lookback': 50,
    'cost': 2,
    'mode': 'trend',
  };
  CareerBacktest? test;
  String plot = 'Equity';
  int tradePage = 0;
  bool get motion =>
      settings['motion'] != false && !MediaQuery.disableAnimationsOf(context);
  Json get done => profile['done'] ?? {};
  Json get missed => profile['mistakes'] ?? {};
  List<Json> get path => missions.where((x) => x['track'] == track).toList();
  Json get current =>
      missions.where((x) => x['id'] == selected).firstOrNull ?? next;
  Json get next =>
      path.where((x) => !done.containsKey(x['id'])).firstOrNull ?? path.last;
  int get stage => next['stage'] as int;
  bool isOpen(Json m) => !missions.any(
    (x) =>
        x['track'] == m['track'] &&
        x['stage'] < m['stage'] &&
        !done.containsKey(x['id']),
  );
  int get xp => done.values.whereType<int>().fold(0, (a, b) => a + b);
  MeridianModel get deal => MeridianModel(model);
  int get activeTab => _labTools.containsKey(view)
      ? (_labTools[view]!.$2 == 0
            ? (track == 'quant' ? 1 : 2)
            : _labTools[view]!.$2)
      : switch (view) {
          'Worksheets' => caseId.startsWith('q') ? 1 : 2,
          'Markets' ||
          'Forecasts' ||
          'Backtest' ||
          'FX stress test' ||
          'Notebook' ||
          'Historical replay' => 1,
          'Acquisition model' || 'Deal room' || 'Committee' => 2,
          _ => math.max(0, _tabs.indexOf(view)),
        };
  @override
  void initState() {
    super.initState();
    widget.launchIntent?.addListener(handleIntent);
    reviews = ExperienceBook(
      api,
      'careers',
      room.grant['member'].toString(),
      (data) => room.call('checkpoint', data),
      () => active,
    );
    reviews.onFork = (prior, next) {
      if (reviewID == prior) reviewID = next;
    };
    reviews.addListener(redraw);
    unawaited(reviews.open());
    unawaited(guard(load));
  }

  @override
  void didUpdateWidget(CareersWorkspace oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.launchIntent != widget.launchIntent) {
      oldWidget.launchIntent?.removeListener(handleIntent);
      widget.launchIntent?.addListener(handleIntent);
      scheduleMicrotask(handleIntent);
    }
  }

  Json? pendingInstrument;

  void deliverInstrument() {
    final target = nestedPanel;
    final notice = pendingInstrument;
    if (!active ||
        view != 'Markets' ||
        target == null ||
        !target.mounted ||
        target.widget.room.widget.name != 'markets' ||
        notice == null) {
      return;
    }
    pendingInstrument = null;
    target.widget.onNotice?.call(notice);
  }

  // Intent belongs to just this tab. Keep it until the initial grant and
  // workspace have loaded, including when a retry is needed.
  void handleIntent() {
    if (!active || !loaded || busy) return;
    final intent = widget.launchIntent;
    final destination = switch (intent?.value) {
      'markets' => 'Markets',
      'forecasts' => 'Forecasts',
      _ => null,
    };
    if (destination == null) return;
    intent!.value = null;
    pendingInstrument = null;
    if (destination == 'Markets') {
      // The shell queues the quote before it selects a tab. A listener kept
      // alive by an offstage tab would take it before that selection.
      final stop = api.listenNotices('markets', (event) {
        pendingInstrument = event;
      });
      try {
        api.deliverNotice('markets');
      } finally {
        stop();
      }
    }
    if (view == destination) {
      deliverInstrument();
      return;
    }
    if (view == 'Overview' && history.isEmpty) {
      go('Quant Lab', top: true);
    }
    go(destination);
  }

  @override
  void dispose() {
    widget.launchIntent?.removeListener(handleIntent);
    reviews.dispose();
    draftDelay?.cancel();
    committeeScroll.dispose();
    memo.dispose();
    for (final c in editors.values) {
      c.dispose();
    }
    super.dispose();
  }

  void redraw([VoidCallback? fn]) {
    if (active) setState(fn ?? () {});
  }

  Future<void> guard(Future<void> Function() work) async {
    if (!active || busy) return;
    redraw(() {
      busy = true;
      issue = '';
    });
    try {
      await work();
    } catch (e) {
      if (active) issue = reason(e);
    } finally {
      redraw(() {
        busy = false;
      });
      handleIntent();
    }
  }

  Future<void> load() async {
    final data = await room.call('workspace');
    if (!active) return;
    missions = rows(data['missions']);
    series = rows(data['series']);
    source = data['source'] ?? '';
    if (missions.isEmpty) {
      throw const ApiFailure(
        'The career curriculum could not load. Try again.',
      );
    }
    profile = data['profile'];
    settings = Json.of(profile['settings'] ?? {});
    final jump = api.libraryJump;
    final fromLesson = jump?['app'] == 'careers';
    if (fromLesson) {
      if (jump?['studio'] == true) {
        view = 'studio';
      }
      api.libraryJump = null;
    }
    track =
        (fromLesson
            ? jump!['track']
            : missions
                  .where((x) => x['id'] == profile['last'])
                  .firstOrNull?['track']) ??
        'deals';
    if (path.isEmpty) track = missions.first['track'];
    if (fromLesson && jump?['studio'] != true) {
      view = track == 'quant' ? 'Quant Lab' : 'Corporate Dev';
    }
    loaded = true;
    redraw();
    await Future.wait(
      [
        'desk',
        'workbook',
        'portfolio',
        'replay',
        'model',
        'experiments',
        'notebook',
      ].map(readDocument),
    );
    if (active &&
        !fromLesson &&
        view == 'Overview' &&
        generation == 0 &&
        latestDraft.isNotEmpty) {
      final unfinished = missions
          .where((m) => m['id'] == latestDraft)
          .firstOrNull;
      if (unfinished != null) redraw(() => track = unfinished['track']);
    }
  }

  Future<void> readDocument(String key) async {
    try {
      final record = await room.call('document', {'key': key});
      if (!active) return;
      final raw = record['content'] as String;
      final value = raw.isEmpty ? null : jsonDecode(raw);
      switch (key) {
        case 'replay':
          runs = rows(value).toList();
          runIndex = 0;
          thesis = '';
          orderVersion++;
        case 'portfolio':
          simulations = Json.of(value ?? {});
          decisionA = 0;
          decisionB = 1;
        case 'workbook':
          scenarios = Json.of(value ?? {});
          priorScenarios.clear();
        case 'desk':
          restoreDrafts(value ?? <String, dynamic>{});
        case 'model':
          model = Json.of(value ?? {});
          memo.text = model['memo'] ?? '';
          shock = deal['fx'] == 50 ? 60 : deal['fx'];
          undo.clear();
          redo.clear();
        case 'experiments':
          experiments = rows(value).where(validCareerSpec).toList();
        case 'notebook':
          useNotebook(value ?? starterNotebook());
      }
      versions[key] = record['version'];
      dirty.remove(key);
      documentErrors.remove(key);
    } catch (e) {
      documentErrors[key] = reason(e);
    }
    redraw();
  }

  void message(String text) {
    if (!active) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(text)));
  }

  final labKey = GlobalKey<CareerLabState>();
  final labChanges = <String>{};
  Future<void> leaveTool(VoidCallback next, {bool saved = false}) async {
    final state = labKey.currentState;
    if (busy) return;
    await guard(() async {
      if (!saved && state != null && !await state.beforeLeave()) {
        if (active) message('Unable to save changes. Reconnect and retry.');
        return;
      }
      if (!active) return;
      if (labChanges.contains('profile')) {
        final data = await room.call('workspace');
        if (!active) return;
        profile = data['profile'];
        settings = Json.of(profile['settings'] ?? {});
      }
      for (final key in labChanges.where(versions.containsKey)) {
        versions.remove(key);
        await readDocument(key);
      }
      labChanges.clear();
      if (active) next();
    });
  }

  void fromTool(String name) {
    unawaited(
      leaveTool(() {
        final id = name.replaceFirst('careers/', '');
        if (const {'learning', 'home'}.contains(id)) {
          if (id == 'home') {
            room.widget.exit();
          } else {
            api.launchApp?.call(id);
          }
          return;
        }
        final mission = missions
            .where((m) => m['id'] == id.split('/').last)
            .firstOrNull;
        if (mission != null && isOpen(mission)) {
          selected = mission['id'];
          track = mission['track'];
          go('Assignment', saved: true);
          return;
        }
        final destination =
            const {
              'markets': 'Markets',
              'forecasts': 'Forecasts',
              'overview': 'Overview',
              'path': 'placement',
              'skills': 'Skill matrix',
              'research': 'Backtest',
              'room': 'Deal room',
              'model': 'Acquisition model',
              'committee': 'Committee',
              'stress': 'FX stress test',
              'notebook': 'Notebook',
              'replay': 'Historical replay',
              'files': 'Files',
              'settings': 'Settings',
              'quant': 'Quant Lab',
              'deals': 'Corporate Dev',
            }[id] ??
            id;
        if (_views.contains(destination) ||
            _labTools.containsKey(destination)) {
          go(destination, saved: true);
        } else {
          back(saved: true);
        }
      }, saved: true),
    );
  }

  Future<void> openTool(String id) async {
    if (!active || busy) return;
    await flushDrafts();
    for (final key in dirty.toList()) {
      if (!await save(key)) return;
    }
    if (active && dirty.isEmpty) go(id);
  }

  Future<bool> save(String key) async {
    if (busy || !active || !versions.containsKey(key)) return false;
    var success = false;
    await guard(() async {
      final data = encoded(key);
      final record = await room.call('document', {
        'key': key,
        'version': versions[key],
        'content': data,
      });
      if (!active) return;
      versions[key] = record['version'];
      if (data == encoded(key)) dirty.remove(key);
      success = true;
      message('Saved to Work Lab');
    });
    return success;
  }

  String encoded(String key) => jsonEncode(switch (key) {
    'portfolio' => simulations,
    'workbook' => scenarios,
    'model' => {
      ...model,
      for (final k in MeridianModel.fields.keys) k: deal[k],
      'memo': memo.text,
    },
    'experiments' => experiments,
    _ => notebookData(),
  });

  void go(String destination, {bool top = false, bool saved = false}) {
    if (!active ||
        (!_views.contains(destination) &&
            !_labTools.containsKey(destination))) {
      return;
    }
    if (!saved && _labTools.containsKey(view)) {
      unawaited(leaveTool(() => go(destination, top: top, saved: true)));
      return;
    }
    if (view == 'Assignment') unawaited(flushDrafts());
    redraw(() {
      issue = '';
      if (top) {
        history.clear();
      } else if (view != destination) {
        history.add(view);
      }
      if (destination != 'Markets') pendingInstrument = null;
      view = destination;
      if (view == 'Backtest' && test == null) recompute();
      if (const {'Quant Lab', 'Markets', 'Forecasts'}.contains(view)) {
        track = 'quant';
      }
      if (view == 'Corporate Dev') track = 'deals';
      if (view == 'FX stress test') {
        shock = deal['fx'] == 50 ? 60 : deal['fx'];
      }
      generation++;
    });
  }

  void back({bool saved = false}) {
    if (!saved && _labTools.containsKey(view)) {
      unawaited(leaveTool(() => back(saved: true)));
      return;
    }
    if (view == 'studio' && history.isEmpty && api.returnLesson != null) {
      resumeLesson();
      return;
    }
    if (view == 'Assignment') unawaited(flushDrafts());
    if (history.isEmpty) {
      go('Overview', top: true, saved: saved);
      return;
    }
    final previous = history.removeLast();
    if (view != previous) {
      redraw(() {
        if (previous != 'Markets') pendingInstrument = null;
        view = previous;
        if (const {'Quant Lab', 'Markets', 'Forecasts'}.contains(view)) {
          track = 'quant';
        }
        if (view == 'Corporate Dev') track = 'deals';
        if (view == 'Assignment') track = current['track'];
        generation++;
      });
    }
  }

  void resumeLesson() {
    api.libraryJump = api.returnLesson;
    api.returnLesson = null;
    api.launchApp?.call('learning');
  }

  Future<void> export(
    String name,
    Uint8List data, {
    String mime = 'application/json',
  }) => guard(() async {
    await FilePicker.saveFile(fileName: name, bytes: data, mimeType: mime);
  });
  Widget label(String text, {Color? color}) => Text(
    text,
    style: TextStyle(fontSize: 13, height: 1.45, color: color ?? secondary),
  );
  Widget title(String text, {double size = 23, Color? color}) => Text(
    text,
    style: TextStyle(
      fontSize: size,
      height: 1.23,
      fontWeight: FontWeight.w700,
      letterSpacing: -.35,
      color: color,
    ),
  );
  Widget pageTitle(String name, String sub) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      title(name, size: wide ? 34 : 27),
      const SizedBox(height: 8),
      Text(sub, style: TextStyle(fontSize: 16, height: 1.5, color: secondary)),
      _section,
    ],
  );
  Widget row(List<Widget> children, {bool apart = false}) => Wrap(
    spacing: 10,
    runSpacing: 10,
    crossAxisAlignment: WrapCrossAlignment.center,
    alignment: apart ? WrapAlignment.spaceBetween : WrapAlignment.start,
    children: children,
  );
  Widget primary(
    String text,
    VoidCallback? action, {
    IconData icon = Icons.arrow_forward,
  }) => FilledButton.icon(
    style: FilledButton.styleFrom(
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 16),
      backgroundColor: _mint,
      foregroundColor: _night,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
    ),
    onPressed: action,
    icon: Icon(icon, size: 18),
    label: Text(text, style: const TextStyle(fontWeight: FontWeight.bold)),
  );
  Widget box(List<Widget> content, {Color? color}) => Container(
    width: double.infinity,
    padding: EdgeInsets.all(wide ? 22 : 16),
    decoration: BoxDecoration(
      color: color == null ? panel : color.withValues(alpha: .09),
      border: Border.all(color: color?.withValues(alpha: .28) ?? line),
      borderRadius: BorderRadius.circular(16),
    ),
    child: Material(
      type: MaterialType.transparency,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: content,
      ),
    ),
  );
  Widget item(
    String name,
    String detail,
    IconData icon,
    VoidCallback? action, {
    Color? color,
    String? end,
  }) => Material(
    color: Colors.transparent,
    child: InkWell(
      onTap: action,
      borderRadius: BorderRadius.circular(12),
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 15, horizontal: 6),
        decoration: BoxDecoration(
          border: Border(bottom: BorderSide(color: line, width: .65)),
        ),
        child: Row(
          children: [
            Icon(icon, color: color ?? accent, size: 23),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    name,
                    style: const TextStyle(
                      fontWeight: FontWeight.w600,
                      fontSize: 16,
                    ),
                  ),
                  if (detail.isNotEmpty) ...[
                    const SizedBox(height: 4),
                    label(detail),
                  ],
                ],
              ),
            ),
            if (end != null) ...[
              const SizedBox(width: 8),
              Text(
                end,
                style: TextStyle(
                  color: color ?? accent,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
            if (action != null) const Icon(Icons.chevron_right, size: 20),
          ],
        ),
      ),
    ),
  );
  Widget metric(String name, String data, {Color? color}) => Column(
    mainAxisSize: MainAxisSize.min,
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      label(name),
      const SizedBox(height: 5),
      title(data, size: wide ? 23 : 19, color: color),
    ],
  );
  Widget stats(List<Widget> metrics) =>
      Wrap(spacing: wide ? 34 : 19, runSpacing: 18, children: metrics);
  Widget scroll(List<Widget> children) {
    final review = view == 'Review assignment' ? draftReview : null;
    final anchor = review == null
        ? ''
        : "${review['revision']}/${review['panel'] ?? 'Brief'}";
    final reviewKey = '$reviewID/$anchor';
    if (review != null) {
      return _ReviewScroll(
        key: ValueKey(reviewKey),
        fraction: (review['positions']?[anchor] as num? ?? 0).toDouble(),
        save: (v) {
          if (!active ||
              view != 'Review assignment' ||
              draftReview == null ||
              '$reviewID/$anchor' != reviewKey) {
            return;
          }
          final prior = Json.of(draftReview?['positions'] ?? {});
          if (((prior[anchor] as num? ?? 0) - v).abs() < .002) return;
          persistReview({'positions': prior..[anchor] = v});
        },
        child: ListView(
          primary: true,
          padding: EdgeInsets.fromLTRB(
            wide ? 34 : 16,
            wide ? 26 : 18,
            wide ? 34 : 16,
            115,
          ),
          children: [
            for (final section in children)
              PageStorage(bucket: panelStorage, child: section),
          ],
        ),
      );
    }
    final list = ListView(
      controller: view == 'Committee' ? committeeScroll : null,
      key: PageStorageKey('career/$view/$track/$selected'),
      padding: EdgeInsets.fromLTRB(
        wide ? 34 : 16,
        wide ? 26 : 18,
        wide ? 34 : 16,
        115,
      ),
      children: [
        for (final section in children)
          PageStorage(bucket: panelStorage, child: section),
      ],
    );
    return view == 'Assignment'
        ? Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 880),
              child: list,
            ),
          )
        : list;
  }

  Widget split(Widget a, Widget b) => NativePaneGroup(
    storageKey: 'careers.panes.$view.v1',
    first: a,
    second: b,
  );
  String? get activeDocument => switch (view) {
    'Committee' => 'portfolio',
    'Historical replay' => 'replay',
    'Worksheets' => 'workbook',
    'Acquisition model' || 'FX stress test' || 'Deal room' => 'model',
    'Backtest' => 'experiments',
    'Notebook' => 'notebook',
    _ => null,
  };
  _WorkLabPanelState? nestedPanel;

  void handleBack() {
    if (nestedPanel?.widget.onBack?.call() == true) return;
    back();
  }

  Widget privateSection(String name, Widget Function(ModuleSession)? builder) {
    if (builder == null) {
      return const Center(child: Text('This tool is unavailable.'));
    }
    return PrivateModule(
      key: ValueKey(name),
      embedded: true,
      api: api,
      name: name,
      title: view,
      exit: () async => back(),
      logout: room.widget.logout,
      clear: room.widget.clear,
      builder: builder,
    );
  }

  Widget content() {
    final key = activeDocument;
    if (key != null && !versions.containsKey(key)) {
      return Center(
        child: documentErrors.containsKey(key)
            ? Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(documentErrors[key]!),
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => guard(() => readDocument(key)),
                    child: const Text('Retry'),
                  ),
                ],
              )
            : const CircularProgressIndicator(),
      );
    }
    return switch (view) {
      'Quant Lab' || 'Corporate Dev' => lab(),
      'Markets' => privateSection('markets', widget.marketsBuilder),
      'Forecasts' => privateSection('forecasts', widget.forecastsBuilder),
      'Assignment' => assignment(),
      'Career record' => portfolio(),
      'Recruitment' => jobs(),
      'Practice review' => mistakes(),
      'Review assignment' => assignmentReview(),
      'Skill matrix' => skills(),
      'Worksheets' => scenarioDesk(),
      'Committee' => committee(),
      'Acquisition model' => workbook(),
      'FX stress test' => stress(),
      'Deal room' => dealRoom(),
      'Backtest' => backtest(),
      'Historical replay' => replayDesk(),
      'Files' => files(),
      'Notebook' => notebookView(),
      'Settings' => preferences(),
      _ => overview(),
    };
  }

  @override
  Widget build(BuildContext context) {
    final backEnabled =
        _labTools.containsKey(view) ||
        history.isNotEmpty ||
        activeTab == 0 && view != 'Overview';
    final doc = activeDocument;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (popped, _) {
        if (popped) return;
        if (view != 'Overview') {
          handleBack();
        } else if (api.returnLesson != null) {
          resumeLesson();
        } else {
          room.widget.exit();
        }
      },
      child: workspacePage(
        workspace: 'careers',
        reading: view != 'Overview',
        appBar: AppBar(
          automaticallyImplyLeading: false,
          leading: backEnabled ? BackButton(onPressed: handleBack) : null,
          title: Text(
            view == 'Overview' ? 'Work Lab' : _labTools[view]?.$1 ?? view,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          bottom: appUpdate(context),
          actions: [
            IconButton(
              tooltip: 'Work Lab settings',
              icon: const Icon(Icons.settings_outlined),
              onPressed: busy
                  ? null
                  : view == 'Settings'
                  ? back
                  : () => go('Settings'),
            ),
            if (history.contains('Assignment') &&
                view != 'Assignment' &&
                selected.isNotEmpty)
              IconButton(
                tooltip: 'Return to assignment',
                icon: Icon(Icons.assignment_return_outlined, color: accent),
                onPressed: () {
                  history.removeRange(
                    history.lastIndexOf('Assignment') + 1,
                    history.length,
                  );
                  back();
                },
              ),
            if (doc != null && dirty.contains(doc))
              IconButton(
                tooltip: 'Save changes',
                onPressed: busy ? null : () => save(doc),
                icon: Icon(Icons.save_outlined, color: accent),
              ),
            ...appActions(context),
          ],
        ),
        bottomNavigationBar: appDock(
          room.widget.exit,
          NavigationBar(
            selectedIndex: activeTab,
            onDestinationSelected: (i) => go(_tabs[i], top: true),
            destinations: [
              for (final (i, name) in _tabs.indexed)
                NavigationDestination(
                  icon: Icon(
                    const [
                      Icons.explore_outlined,
                      Icons.bar_chart_rounded,
                      Icons.handshake_outlined,
                      Icons.folder_open,
                    ][i],
                  ),
                  label: name,
                ),
            ],
          ),
        ),
        body: SafeArea(
          child: Column(
            children: [
              if (busy) const LinearProgressIndicator(minHeight: 3),
              if (issue.isNotEmpty)
                ListTile(
                  title: Text(issue, style: TextStyle(color: bad)),
                  trailing: loaded
                      ? IconButton(
                          onPressed: () => redraw(() => issue = ''),
                          icon: const Icon(Icons.close),
                        )
                      : TextButton(
                          onPressed: () => guard(load),
                          child: const Text('Retry'),
                        ),
                ),
              if (api.returnLesson != null)
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton.icon(
                    onPressed: () => _labTools.containsKey(view)
                        ? unawaited(leaveTool(resumeLesson))
                        : resumeLesson(),
                    icon: const Icon(Icons.reply),
                    label: const Text('Return to lesson'),
                  ),
                ),
              if (loaded)
                Expanded(
                  child: LayoutBuilder(
                    builder: (context, box) {
                      wide =
                          NativeLayout.of(
                            context,
                            box.maxWidth,
                          ).effectiveWidth >=
                          800;
                      if (_labTools.containsKey(view)) {
                        return CareerLab(
                          key: labKey,
                          tool: view,
                          track: track,
                          room: room,
                          exit: fromTool,
                          changed: labChanges.add,
                        );
                      }
                      return TweenAnimationBuilder<double>(
                        key: ValueKey(generation),
                        duration: motion
                            ? LifeSurfaces.motion(context, milliseconds: 200)
                            : Duration.zero,
                        tween: Tween(begin: .5, end: 1),
                        builder: (_, t, child) =>
                            Opacity(opacity: t, child: child),
                        child: MediaQuery(
                          data: MediaQuery.of(context)
                              .copyWith(disableAnimations: !motion),
                          child: content(),
                        ),
                      );
                    },
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

// A single parent owns the route, app bar, and system Back. A tool only
// contributes local filters and can consume Back while showing a detail.
class WorkLabPanel extends StatefulWidget {
  const WorkLabPanel({
    super.key,
    required this.room,
    required this.filters,
    required this.selected,
    required this.onSelected,
    required this.child,
    this.onBack,
    this.onNotice,
  });

  final ModuleSession room;
  final Map<String, IconData> filters;
  final String selected;
  final ValueChanged<String> onSelected;
  final bool Function()? onBack;
  final ValueChanged<Json>? onNotice;
  final Widget child;

  @override
  State<WorkLabPanel> createState() => _WorkLabPanelState();
}

class _WorkLabPanelState extends State<WorkLabPanel> {
  _CareersState? host;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    host = context.findAncestorStateOfType<_CareersState>();
    host?.nestedPanel = this;
    if (host?.pendingInstrument != null) {
      scheduleMicrotask(() => host?.deliverInstrument());
    }
  }

  @override
  void dispose() {
    if (host?.nestedPanel == this) host?.nestedPanel = null;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final room = widget.room;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 8, 8),
          child: Row(
            children: [
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    spacing: 8,
                    children: [
                      for (final entry in widget.filters.entries)
                        ChoiceChip(
                          selected: widget.selected == entry.key,
                          avatar: Icon(entry.value, size: 17),
                          showCheckmark: false,
                          label: Text(entry.key),
                          onSelected: (_) => widget.onSelected(entry.key),
                        ),
                    ],
                  ),
                ),
              ),
              IconButton(
                tooltip: '${room.widget.title} PIN',
                onPressed: () => room.run(room.pin),
                icon: const Icon(Icons.lock_outline, size: 19),
              ),
            ],
          ),
        ),
        Expanded(child: widget.child),
      ],
    );
  }
}

class _Attempt {
  final answers = <int, int>{};
  bool assisted = false;
  String note = '';
  Json? result;
  bool get started => answers.isNotEmpty || note.trim().isNotEmpty || assisted;
  Json data(int count) => {
    'note': note,
    'answers': List.generate(count, (i) => answers[i] ?? -1),
    'assisted': assisted,
  };
}
