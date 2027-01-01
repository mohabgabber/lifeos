part of 'careers.dart';

extension _Inspection on _CareersState {
  Widget auditSheet(Json d, AcquisitionAudit fixture, bool locked) {
    final edits = Map<String, String>.from(d['edits']);
    final original = AuditWorkbook(fixture.original);
    final revised = AuditWorkbook({...fixture.original, ...edits});
    final cell = d['location'] as String;
    final source = revised.cells[cell] ?? '';
    final formula = d['formula'] as String? ?? source;
    final preview = AuditWorkbook({...revised.cells, cell: formula});
    final changes = rows(d['changes']);
    final overlay = d['overlay'] == true;
    final desktopOriginal = d['original'] == true;
    final traced = d['trace'] == true;
    final trail = List<String>.from(d['trail'] ?? []);
    final visible = !wide && desktopOriginal ? original : revised;
    final links = visible.trace(cell, trail);
    final walkthrough = <({String cell, String expression, double result})>[];
    String? failure;
    try {
      walkthrough.addAll(visible.calculation(cell));
    } on FormatException catch (e) {
      failure = e.message;
    }
    final drafts = Map<String, String>.from(d['drafts'] ?? {});
    final zoom = (d['zoom'] as num? ?? 1).toDouble();
    String? validation;
    try {
      preview.value(cell);
      if (revised.dependents(cell).isNotEmpty) {
        preview.value('SUMMARY!B5');
      }
    } on FormatException catch (e) {
      validation = e.message;
    }
    void select(String key) {
      if (!fixture.original.containsKey(key)) {
        message('$key has no visible source. Check for a broken reference.');
        return;
      }
      if (formula != source) {
        drafts[cell] = formula;
      } else {
        drafts.remove(cell);
      }
      final hop =
          visible.precedents(cell).contains(key) ||
          visible.dependents(cell).contains(key);
      persistReview({
        'location': key,
        'rangeEnd': null,
        'formula': drafts[key],
        'drafts': drafts,
        'trail': traced && hop
            ? <String>{cell, ...trail}.take(3).toList()
            : <String>[],
      });
    }

    void apply(String f) {
      final next = {...edits, cell: f};
      if (f == fixture.original[cell]) {
        next.remove(cell);
      }
      final test = AuditWorkbook({...fixture.original, ...next});
      persistReview({
        'drafts': drafts..remove(cell),
        'edits': next,
        'formula': null,
        'changes': [
          ...changes,
          {
            'cell': cell,
            'before': source,
            'value': revised.display(cell),
            'after': f,
            'newValue': test.display(cell),
            'source': d['source'] ?? 'Uncited',
            'revision': d['revision'],
          },
        ],
      });
    }

    String flag(String k) {
      if (!overlay) {
        return '';
      }
      if (!revised.cells[k]!.startsWith('=')) {
        return 'Input';
      }
      if (revised.precedents(k).any((x) => !revised.cells.containsKey(x))) {
        return 'Reference';
      }
      if (k.startsWith('FORECAST!') &&
          ['B5', 'B6', 'B7'].contains(k.split('!').last)) {
        final own = revised.pattern(k);
        final matches = [
          'B5',
          'B6',
          'B7',
        ].where((s) => revised.pattern('FORECAST!$s') == own);
        if (matches.length == 1) {
          return 'Pattern';
        }
      }
      return '';
    }

    Widget amount(AuditWorkbook model, String key) {
      final v = model.display(key);
      return Expanded(
        child: Tooltip(
          message: model.cells[key] ?? '',
          child: Text(
            v,
            textAlign: TextAlign.right,
            style: TextStyle(fontSize: 14 * zoom, fontWeight: FontWeight.w600),
          ),
        ),
      );
    }

    return box([
      title('Valuation workbook', size: 19),
      if (!wide)
        TextButton.icon(
          icon: const Icon(Icons.account_tree_outlined),
          label: Text('$cell · sources and links'),
          onPressed: () => showModalBottomSheet<void>(
            context: context,
            showDragHandle: true,
            builder: (ctx) {
              final linked = visible.evidence(cell, fixture.revision);
              return SafeArea(
                child: ListView(
                  shrinkWrap: true,
                  padding: const EdgeInsets.all(16),
                  children: [
                    SelectableText(
                      '$cell   ${visible.cells[cell]}   →   ${visible.display(cell)}',
                    ),
                    if (linked != null)
                      ListTile(
                        title: Text(linked),
                        subtitle: Text(fixture.sources[linked] ?? ''),
                        onTap: locked
                            ? null
                            : () {
                                Navigator.pop(ctx);
                                persistReview({'source': linked});
                              },
                      ),
                    for (final pair in [
                      ('Input', visible.precedents(cell)),
                      ('Dependent', visible.dependents(cell)),
                    ])
                      for (final k in pair.$2)
                        ListTile(
                          title: Text('${pair.$1} · $k'),
                          subtitle: Text(
                            visible.cells[k] ?? 'Missing reference',
                          ),
                          onTap: () {
                            Navigator.pop(ctx);
                            select(k);
                          },
                        ),
                  ],
                ),
              );
            },
          ),
        ),
      label(
        'All amounts in millions unless stated. Select a cell to inspect it.',
      ),
      row([
        FilterChip(
          label: const Text('Inspection overlay'),
          selected: overlay,
          onSelected: (v) => persistReview({'overlay': v}),
        ),
        FilterChip(
          label: const Text('Trace formulas'),
          selected: traced,
          onSelected: (v) => persistReview({'trace': v, 'trail': <String>[]}),
        ),
        if (!wide)
          ChoiceChip(
            label: Text(desktopOriginal ? 'Original' : 'Revised'),
            selected: desktopOriginal,
            onSelected: (v) => persistReview({'original': v}),
          ),
        IconButton(
          tooltip: 'Smaller text',
          onPressed: zoom > .81
              ? () => persistReview({'zoom': zoom - .1})
              : null,
          icon: const Icon(Icons.zoom_out),
        ),
        IconButton(
          tooltip: 'Larger text',
          onPressed: zoom < 1.29
              ? () => persistReview({'zoom': zoom + .1})
              : null,
          icon: const Icon(Icons.zoom_in),
        ),
      ]),
      if (overlay)
        label(
          'Inputs, broken links and outlying copy patterns are leads. Verify them against the sources.',
        ),
      if (traced) ...[
        row([
          label('Inputs → cell', color: accent),
          label('Cell → downstream', color: cool),
        ]),
        if (trail.isNotEmpty)
          row([
            for (final id in trail.reversed)
              ActionChip(label: Text(id), onPressed: () => select(id)),
            TextButton(
              onPressed: () => persistReview({'trail': <String>[]}),
              child: const Text('Collapse branches'),
            ),
          ]),
      ],
      Row(
        children: [
          const Expanded(flex: 2, child: Text('Cell')),
          if (wide)
            const Expanded(child: Text('Original', textAlign: TextAlign.right)),
          Expanded(
            child: Text(
              !wide && desktopOriginal ? 'Original' : 'Revised',
              textAlign: TextAlign.right,
            ),
          ),
        ],
      ),
      _TraceGrid(
        cell,
        [
          for (final k in auditLabels.keys)
            Material(
              color: cell == k
                  ? accent.withValues(alpha: .13)
                  : Colors.transparent,
              child: InkWell(
                onTap: () => select(k),
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Row(
                    children: [
                      Expanded(
                        flex: 2,
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            label(
                              '$k  ${flag(k)}',
                              color: cell == k ? accent : secondary,
                            ),
                            Text(
                              auditLabels[k]!,
                              style: TextStyle(fontSize: 14 * zoom),
                            ),
                          ],
                        ),
                      ),
                      if (wide) amount(original, k),
                      amount(!wide && desktopOriginal ? original : revised, k),
                    ],
                  ),
                ),
              ),
            ),
        ],
        links,
        accent,
        cool,
        traced,
      ),
      _space,
      title(cell, size: 17),
      SelectableText(
        'Original   ${original.cells[cell]}   →   ${original.display(cell)}',
      ),
      SelectableText('Working   $source   →   ${revised.display(cell)}'),
      ExpansionTile(
        key: ValueKey((cell, desktopOriginal)),
        title: const Text('Walk through calculation'),
        subtitle: Text(!wide && desktopOriginal ? 'Original' : 'Working copy'),
        children: [
          if (failure != null) Text(failure, style: TextStyle(color: bad)),
          for (final (i, step) in walkthrough.indexed)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${i + 1} · ${step.cell} · ${auditLabels[step.cell] ?? "Unresolved input"}',
              ),
              subtitle: SelectableText(
                '${step.expression} → ${step.result.toStringAsFixed(3)}',
              ),
              trailing: IconButton(
                icon: const Icon(Icons.near_me_outlined),
                tooltip: 'Inspect ${step.cell}',
                onPressed: () => select(step.cell),
              ),
            ),
          for (final doc
              in walkthrough
                  .map((s) => visible.evidence(s.cell, fixture.revision))
                  .whereType<String>()
                  .toSet())
            ExpansionTile(
              title: Text(doc),
              children: [
                Text(fixture.sources[doc]!),
                if (!locked)
                  TextButton(
                    onPressed: () => persistReview({'source': doc}),
                    child: const Text('Cite source'),
                  ),
              ],
            ),
        ],
      ),
      for (final (name, items) in [
        ('Inputs', visible.precedents(cell)),
        ('Used by', visible.dependents(cell)),
      ])
        if (items.isNotEmpty) ...[
          _space,
          label(name),
          row([
            for (final key in items)
              TextButton.icon(
                onPressed: () => select(key),
                icon: Icon(
                  name == 'Inputs' ? Icons.call_received : Icons.call_made,
                ),
                label: Text('$key · ${visible.display(key)}'),
              ),
          ]),
        ],
      if (!locked) ...[
        _space,
        TextFormField(
          key: ValueKey((reviewID, cell, changes.length)),
          initialValue: formula,
          maxLength: 160,
          decoration: const InputDecoration(
            labelText: 'Working formula or assumption',
          ),
          onChanged: (v) => persistReview({'formula': v}),
        ),
        if (validation != null) Text(validation, style: TextStyle(color: warm)),
        if (formula != source) ...[
          for (final k in [
            'FORECAST!B4',
            'SUMMARY!B2',
            'SUMMARY!B3',
            'SUMMARY!B5',
          ])
            Text(
              '${auditLabels[k]}   ${revised.display(k)} → ${preview.display(k)}',
            ),
          Text('Seller ask · ${fixture.bid}'),
          if (double.tryParse(preview.display('SUMMARY!B5')) case final price?)
            Text(
              'Preview · ${(price - fixture.bid).abs().toStringAsFixed(2)} per share ${price >= fixture.bid ? "above" : "below"} the seller’s ask. Reconcile every input before recommending a price.',
            ),
        ],
        row([
          TextButton(
            onPressed: validation != null || formula == source
                ? null
                : () => apply(formula),
            child: const Text('Apply change'),
          ),
          TextButton(
            onPressed: !edits.containsKey(cell)
                ? null
                : () => apply(fixture.original[cell]!),
            child: const Text('Restore original'),
          ),
        ]),
      ],
      if (changes.isNotEmpty)
        ExpansionTile(
          title: Text('Change log · ${changes.length}'),
          children: [
            for (final v in changes.reversed)
              ListTile(
                title: Text("${v['cell']} · ${v['source']}"),
                subtitle: Text(
                  "${v['before']} → ${v['after']}\n${v['value']} → ${v['newValue']}",
                ),
                onTap: () => select(v['cell']),
              ),
          ],
        ),
    ]);
  }

  Widget researchNotebook(Json d, QuantAudit fixture, bool locked) {
    final corrections = Set<String>.from(d['corrections']);
    final faults = quantErrors(fixture.index);
    final reproduced = d['reproduced'] == true;
    final baseline = fixture.run({});
    if (baseline.isEmpty) {
      return const Text(
        'The ECB observations are unavailable. Reconnect before reproducing this notebook.',
      );
    }
    final allocation = (d['allocation'] as num).toDouble();
    final committed = approvedAllocations(d);
    final revised = fixture.run(
      corrections,
      allocation: allocation,
      committed: committed,
    );
    final date = (d['observation'] as int? ?? revised.length - 1).clamp(
      0,
      revised.length - 1,
    );
    final selected = revised[date];
    final updated = rows(d['runs']);
    final python = fixture.pythonCells(corrections, allocation, committed);
    final custom = d['python'] as Json? ?? {};
    final parameters = [
      faults.contains('Signal time')
          ? 'signal = sign(return[t])'
          : 'signal = sign(return[t−2])',
      faults.contains('Universe')
          ? 'universe = constituents(report_end)'
          : 'universe = constituents(t−2)',
      faults.contains('Training window')
          ? 'fit = through(report_end)'
          : 'fit = through(${fixture.trainingEnd})',
      faults.contains('Execution')
          ? 'fee = 0, fill = 100%'
          : 'fee = contract, fill = capped',
    ];
    void change(Set<String> proposed) {
      final result = fixture
          .run(proposed, allocation: allocation, committed: committed)
          .last;
      persistReview({
        'corrections': proposed.toList(),
        'runs': [
          ...updated,
          {
            'keys': proposed.toList(),
            'net': result['net'],
            'worst': result['drawdown'],
            'allocation': allocation,
          },
        ],
      });
    }

    return box([
      title('FX research notebook', size: 19),
      label(
        'ECB · 2025-12-31 snapshot · Observations through ${fixture.until} only. Historical rates, simulated execution.',
      ),
      _space,
      Text(
        'EUR reference quotes · USD, ${fixture.symbols[1]} and ${fixture.symbols[2]}. Benchmark holds EUR against USD. Use published observation days only. December ${fixture.year - 1} estimates trend direction. Daily positions use equal weights and lagged signs. No random draws.',
      ),
      for (final (i, p) in parameters.indexed)
        ListTile(
          contentPadding: EdgeInsets.zero,
          selected: d['location'] == 'N${i + 1}',
          title: Text('N${i + 1} · $p'),
          onTap: () => persistReview({'location': 'N${i + 1}'}),
        ),
      if (!reproduced) ...[
        TextFormField(
          key: ValueKey((reviewID, d['revision'], 'hypothesis')),
          maxLength: 400,
          initialValue: d['hypothesis'] ?? '',
          maxLines: 3,
          decoration: const InputDecoration(
            labelText: 'Hypothesis and falsification test',
            helperText: 'State a testable expectation in at least five words.',
          ),
          onChanged: (s) => persistReview({'hypothesis': s}),
        ),
        primary(
          'Reproduce submission',
          (d['hypothesis'] ?? '')
                      .toString()
                      .trim()
                      .split(RegExp(r'\s+'))
                      .length <
                  5
              ? null
              : () => persistReview({
                  'reproduced': true,
                  'baseline': baseline.last,
                }),
        ),
      ] else ...[
        Text("Hypothesis · ${d['hypothesis'] ?? 'See original brief'}"),
        ExpansionTile(
          key: PageStorageKey('python-$reviewID-${d["revision"]}'),
          tilePadding: EdgeInsets.zero,
          title: const Text('Independent Python replay'),
          subtitle: const Text('Inspect and edit four cells in a working copy'),
          children: [
            label(
              'Your edits are private experiments. They cannot change the graded baseline. Untouched cells follow the selected assumptions. Restore a cell to pick up the latest inputs.',
            ),
            for (final (i, source) in python.indexed) ...[
              TextFormField(
                key: ValueKey((
                  reviewID,
                  d['revision'],
                  i,
                  d['reset$i'],
                  source,
                )),
                initialValue: custom['$i'] ?? source,
                minLines: 3,
                maxLines: 10,
                maxLength: 6000,
                style: const TextStyle(fontFamily: 'monospace', fontSize: 13),
                readOnly: locked,
                autocorrect: false,
                enableSuggestions: false,
                decoration: InputDecoration(
                  labelText: 'N${i + 1} · ${quantFaults[i]}',
                ),
                onChanged: (text) => persistReview({
                  'python': {...?draftReview?['python'] as Json?, '$i': text},
                }),
              ),
              if (!locked && custom.containsKey('$i'))
                TextButton(
                  onPressed: () => persistReview({
                    'python': Json.of(custom)..remove('$i'),
                    'reset$i': (d['reset$i'] ?? 0) + 1,
                  }),
                  child: Text('Restore N${i + 1}'),
                ),
              _space,
            ],
            primary(
              'Run working copy',
              busy
                  ? null
                  : () => guard(() async {
                      final edited = draftReview?['python'] as Json? ?? {};
                      final cutoff = fixture.until;
                      await runCareersKernel(
                        context,
                        [
                          for (final (i, source) in python.indexed)
                            _newCell('code', edited['$i'] ?? source),
                        ],
                        fixture.sample,
                        {
                          'start': '${fixture.year}-01-01',
                          'end': cutoff,
                          'symbol': 'value',
                          'lookback': 2,
                          'cost': 5,
                          'mode': 'historic review',
                        },
                      );
                    }),
              icon: Icons.play_arrow_rounded,
            ),
          ],
        ),
        if (!locked) ...[
          _space,
          title('Rerun assumptions', size: 17),
          label(
            'Select one change to isolate its effect. Combine corrections to check interactions.',
          ),
          row([
            for (final s in quantFaults)
              FilterChip(
                label: Text(s),
                selected: corrections.contains(s),
                onSelected: (v) => change(
                  {...corrections}
                    ..removeWhere((e) => e == s)
                    ..addAll(v ? [s] : <String>[]),
                ),
              ),
          ]),
          TextButton(
            onPressed: () => change({}),
            child: const Text('Reset assumptions'),
          ),
          if (!fixture.missing) ...[
            Text('Simulated allocation · ${_pct(allocation)}'),
            Slider(
              value: allocation,
              divisions: 20,
              onChanged: (v) => persistReview({'allocation': v}),
            ),
          ],
        ],
        _space,
        if (committed.isNotEmpty)
          label(
            'Prior allocations frozen · ${committed.entries.map((e) => "Month ${e.key} ${_pct(e.value)}").join(' · ')}. Corrections replay the same mandates.',
          ),
        for (final m in portfolioReview(revised))
          ExpansionTile(
            title: Text(
              "${m['month']} · ${_pct(m['net'])} vs ${_pct(m['benchmark'])}",
            ),
            subtitle: Text(
              "${m['breaches']} breach days · ${_pct(m['drawdown'])} monthly drawdown",
            ),
            children: [
              Text(
                "Peak gross ${_pct(m['exposure'])} · turnover ${_pct(m['turnover'])} · fees ${_pct(m['costs'])}",
              ),
            ],
          ),
        title('${selected['date']} · cumulative', size: 16),
        _SeriesChart(
          values: [for (final r in revised) r['net'] as double],
          compare: [for (final r in baseline) r['net'] as double],
          compareLabel: 'Original',
          labels: [for (final r in revised) r['date'] as String],
          percent: true,
          tint: accent,
          focus: date,
        ),
        Slider(
          value: date.toDouble(),
          max: (revised.length - 1).toDouble(),
          divisions: revised.length - 1,
          onChanged: (v) => persistReview({'observation': v.round()}),
        ),
        for (final k in [
          'net',
          'drawdown',
          'turnover',
          'exposure',
          'costs',
          'benchmark',
        ])
          row([
            Text(k),
            Text('${_pct(baseline[date][k])} → ${_pct(selected[k])}'),
          ], apart: true),
        Text(
          'Risk breach days · ${revised.take(date + 1).where((x) => x['breach'] == true).length}',
        ),
        for (final fill in selected['fills'])
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(fill),
            leading: Icon(
              d['location'] == "${selected['date']} · $fill"
                  ? Icons.flag
                  : Icons.outlined_flag,
            ),
            subtitle: const Text('Select this fill for a finding'),
            onTap: () =>
                persistReview({'location': "${selected['date']} · $fill"}),
          ),
        ExpansionTile(
          title: const Text('Historical observations'),
          children: [
            for (final row in fixture.sample)
              ListTile(
                title: Text(row['date']),
                leading: Icon(
                  d['location'] == row['date']
                      ? Icons.flag
                      : Icons.outlined_flag,
                ),
                subtitle: Text(
                  "USD ${row['value']} · ${fixture.symbols.skip(1).map((s) => '$s ${row[s]}').join(' · ')}",
                ),
                onTap: () => persistReview({'location': row['date']}),
              ),
          ],
        ),
        ExpansionTile(
          title: const Text('Run history'),
          children: [
            for (final run in updated.reversed)
              ListTile(
                title: Text((run['keys'] as List).join(' · ')),
                subtitle: Text(
                  "Return ${_pct(run['net'])} · drawdown ${_pct(run['worst'])} · allocation ${_pct(run['allocation'])}",
                ),
              ),
          ],
        ),
      ],
    ]);
  }
}

// A relative position survives switching between the phone and a wide desk.
// Save only after user scrolling ends so restore cannot start a write loop.
class _ReviewScroll extends StatefulWidget {
  const _ReviewScroll({
    super.key,
    required this.child,
    required this.fraction,
    required this.save,
  });
  final Widget child;
  final double fraction;
  final ValueChanged<double> save;
  @override
  State<_ReviewScroll> createState() => _ReviewScrollState();
}

class _ReviewScrollState extends State<_ReviewScroll> {
  final controller = ScrollController(keepScrollOffset: false);
  bool ready = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !controller.hasClients) return;
      if (widget.fraction.isFinite && widget.fraction > 0) {
        controller.jumpTo(
          widget.fraction.clamp(0.0, 1.0) * controller.position.maxScrollExtent,
        );
      }
      ready = true;
    });
  }

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => PrimaryScrollController(
    controller: controller,
    child: NotificationListener<ScrollEndNotification>(
      onNotification: (n) {
        if (ready && n.depth == 0 && n.metrics.maxScrollExtent > 0) {
          final v = (n.metrics.pixels / n.metrics.maxScrollExtent).clamp(
            0.0,
            1.0,
          );
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted) widget.save(v);
          });
        }
        return false;
      },
      child: widget.child,
    ),
  );
}

class _TraceGrid extends StatefulWidget {
  const _TraceGrid(
    this.cell,
    this.cells,
    this.links,
    this.input,
    this.output,
    this.enabled,
  );
  final String cell;
  final List<Widget> cells;
  final List<(String, String)> links;
  final Color input, output;
  final bool enabled;
  @override
  State<_TraceGrid> createState() => _GridState();
}

class _GridState extends State<_TraceGrid> {
  final anchors = {for (final key in auditLabels.keys) key: GlobalKey()};
  final frame = GlobalKey();
  @override
  Widget build(BuildContext context) {
    final reduced = LifeSurfaces.motion(context) == Duration.zero;
    final rows = Padding(
      padding: EdgeInsets.only(right: widget.enabled ? 44 : 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (i, key) in auditLabels.keys.indexed)
            KeyedSubtree(key: anchors[key], child: widget.cells[i]),
        ],
      ),
    );
    return TweenAnimationBuilder<double>(
      key: ValueKey((widget.cell, widget.enabled)),
      duration: Duration(milliseconds: reduced || !widget.enabled ? 0 : 390),
      tween: Tween(begin: 0, end: 1),
      child: rows,
      builder: (_, amount, child) => CustomPaint(
        key: frame,
        foregroundPainter: widget.enabled
            ? _AuditArrows(
                frame,
                anchors,
                widget.cell,
                widget.links,
                amount,
                widget.input,
                widget.output,
              )
            : null,
        child: child,
      ),
    );
  }
}

class _AuditArrows extends CustomPainter {
  const _AuditArrows(
    this.frame,
    this.anchors,
    this.cell,
    this.links,
    this.amount,
    this.input,
    this.output,
  );
  final GlobalKey frame;
  final Map<String, GlobalKey> anchors;
  final String cell;
  final List<(String, String)> links;
  final double amount;
  final Color input, output;
  @override
  void paint(Canvas canvas, Size size) {
    final parent = frame.currentContext?.findRenderObject();
    if (parent is! RenderBox || !parent.hasSize) {
      return;
    }
    Offset? anchor(String id) {
      final box = anchors[id]?.currentContext?.findRenderObject();
      if (box is! RenderBox || !box.hasSize || !box.attached) {
        return null;
      }
      return box.localToGlobal(
        Offset(box.size.width + 3, box.size.height / 2),
        ancestor: parent,
      );
    }

    for (final (i, pair) in links.indexed) {
      final (a, b) = pair;
      final origin = anchor(a), end = anchor(b);
      if (origin == null || end == null || origin == end) {
        continue;
      }
      final color = a == cell ? output : input;
      final x = size.width - 4 - (i % 5) * 6;
      final line = Path()
        ..moveTo(origin.dx, origin.dy)
        ..lineTo(x, origin.dy)
        ..lineTo(x, end.dy)
        ..lineTo(end.dx, end.dy);
      final metric = line.computeMetrics().first;
      final pen = Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.7;
      canvas.drawPath(metric.extractPath(0, amount * metric.length), pen);
      canvas.drawCircle(origin, 2.5, Paint()..color = color);
      if (amount > .98) {
        canvas.drawPath(
          Path()
            ..moveTo(end.dx + 5, end.dy - 4)
            ..lineTo(end.dx, end.dy)
            ..lineTo(end.dx + 5, end.dy + 4),
          pen,
        );
      }
    }
  }

  @override
  bool shouldRepaint(_AuditArrows old) => true;
}
