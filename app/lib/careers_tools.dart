part of 'careers.dart';

extension _CareerTools on _CareersState {
  Widget tableScroll(String id, {required DataTable child}) => LayoutBuilder(
    builder: (context, bounds) {
      return SingleChildScrollView(
        key: PageStorageKey('table/$id'),
        scrollDirection: Axis.horizontal,
        child: ConstrainedBox(
          constraints: BoxConstraints(minWidth: bounds.maxWidth),
          child: child,
        ),
      );
    },
  );
  Widget saveButton(String key) => TextButton.icon(
    onPressed: busy ? null : () => save(key),
    icon: Icon(
      dirty.contains(key)
          ? Icons.cloud_upload_outlined
          : Icons.cloud_done_outlined,
      size: 18,
    ),
    label: Text(
      dirty.contains(key)
          ? 'Save changes'
          : versions[key] == 0
          ? 'Save file'
          : 'Save',
    ),
  );
  Widget fileTools(String key, {List<Widget> extra = const []}) => row([
    saveButton(key),
    IconButton(
      tooltip: 'Reload saved version',
      onPressed: busy
          ? null
          : () async {
              if (dirty.contains(key)) {
                final discard = await showDialog<bool>(
                  context: context,
                  builder: (c) => AlertDialog(
                    title: const Text('Discard unsaved edits?'),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.pop(c),
                        child: const Text('Cancel'),
                      ),
                      TextButton(
                        onPressed: () => Navigator.pop(c, true),
                        child: const Text('Reload'),
                      ),
                    ],
                  ),
                );
                if (discard != true || !active) return;
              }
              await guard(() => readDocument(key));
            },
      icon: const Icon(Icons.refresh),
    ),
    ...extra,
  ]);
  void revise(Json updates) {
    if (updates.keys.every((key) => model[key] == updates[key])) return;
    undo.add(Json.of(model));
    if (undo.length > 100) undo.removeAt(0);
    redo.clear();
    redraw(() {
      model = {...model, ...updates};
      dirty.add('model');
    });
  }

  void step(List<Json> from, List<Json> to) {
    to.add(model);
    redraw(() {
      model = from.removeLast();
      dirty.add('model');
    });
  }

  Widget stress() {
    final v = deal;
    final base = v.bid;
    final now = v.bidAt(shock);
    const low = 25, high = 100;
    final exposedSales = 3600 * .28 * lostShare / 100;
    final lostProfit = exposedSales * contribution / 100;
    final revised =
        (v.ebitda - lostProfit) * v['multiple'] -
        v.debtAt(shock) -
        v['maintenance'];
    final hedgeNet = v['exposure'] * protectedShare / 100 * (shock - 50 - .50);
    final headroom = revised + hedgeNet - payment;
    final axis = List.generate((high - low) * 10 + 1, (i) => low + i / 10);
    return scroll([
      pageTitle(
        'Currency exposure',
        'How does a weaker pound change the maximum bid? This scenario holds enterprise value fixed.',
      ),
      title('Maximum bid · EGP bn', size: 20),
      _space,
      _SeriesChart(
        values: axis.map((f) => v.bidAt(f) / 1000).toList(),
        labels: axis.map((f) => '${_number(f, 1)} EGP/USD').toList(),
        tint: accent,
        focus: ((shock - low) * 10).round(),
      ),
      _space,
      Row(
        children: [
          const Text('FX shock'),
          Expanded(
            child: Slider(
              value: shock,
              min: low.toDouble(),
              max: high.toDouble(),
              divisions: (high - low) * 2,
              onChanged: (value) => redraw(() => shock = value),
              label: _number(shock, 1),
            ),
          ),
          Text(
            '${_signed((shock / v['fx'] - 1) * 100, 1)}%',
            style: TextStyle(color: accent, fontWeight: FontWeight.w700),
          ),
        ],
      ),
      row([
        for (final p in [50, 55, 60, 65])
          ChoiceChip(
            label: Text('$p EGP'),
            selected: shock == p,
            onSelected: (_) => redraw(() => shock = p.toDouble()),
          ),
      ]),
      _space,
      Divider(color: line),
      _space,
      stats([
        metric('At ${_number(v['fx'], 1)} EGP/USD', 'EGP ${_number(base)}m'),
        metric('Revised bid', 'EGP ${_number(now)}m', color: accent),
        metric(
          'Change',
          '${_signed(now - base, 1)}m',
          color: now < base ? bad : accent,
        ),
      ]),
      _section,
      row([
        primary('Apply to model', () {
          revise({'fx': shock});
          sheet = 0;
          selectedRow = 10;
          trace = true;
          go('Acquisition model');
        }),
        TextButton(
          onPressed: () => go('Acquisition model'),
          child: const Text('Open current model'),
        ),
        TextButton(
          onPressed: () => go('Committee'),
          child: const Text('Committee'),
        ),
      ]),
      _space,
      label(
        'Preview only until applied. Each additional pound per dollar adds EGP ${_number(v['exposure'], 1)}m of translated debt. The bid falls by the same amount. The chart shows 100% of equity before any stake adjustment.',
      ),
      _section,
      box([
        title('What if the customer walks?', size: 21),
        _space,
        const Text(
          'One customer provides 28% of revenue. Renewal is pending. Stress a permanent volume loss at the same multiple and compare it with the current offer.',
          style: TextStyle(height: 1.5),
        ),
        _space,
        for (final (name, value, set, limit)
            in <(String, double, ValueChanged<double>, double)>[
              ('Customer volume lost', lostShare, (x) => lostShare = x, 100),
              (
                'Contribution margin',
                contribution,
                (x) => contribution = x,
                45,
              ),
              (
                'Debt hedged at 50',
                protectedShare,
                (x) => protectedShare = x,
                100,
              ),
            ]) ...[
          label('$name   ·   ${_number(value)}%'),
          Slider(
            value: value,
            max: limit,
            divisions: limit.round(),
            onChanged: (x) => redraw(() => set(x)),
          ),
        ],
        stats([
          metric('Lost sales', _number(exposedSales, 1)),
          metric('Lost EBITDA', _number(lostProfit, 1)),
          metric('Net hedge payoff', _signed(hedgeNet, 1)),
          metric('Ceiling after stress', _number(revised + hedgeNet, 1)),
          metric('Offer', _number(payment, 1)),
          metric(
            'Room to spare',
            _signed(headroom, 1),
            color: headroom < 0 ? bad : accent,
          ),
        ]),
        _space,
        label(
          headroom < 0
              ? 'The offer exceeds standalone value by EGP ${_number(-headroom, 1)}m. Consider tying part of the price to renewal.'
              : 'The stressed ceiling covers the offer before synergies. Test a larger loss or a smaller hedge.',
        ),
        _space,
        label(
          'Contribution margin is an assumption. Fixed costs remain and lost sales are never replaced. The hedge payoff includes a 1% premium on protected principal at 50. Only hedge coverage carries into the committee. Customer stress stays in this preview.',
        ),
      ]),
    ]);
  }

  Future<void> editField(
    String key, {
    InputField? field,
    double? initial,
    ValueChanged<double>? apply,
  }) async {
    final (name, _, min, max, description) =
        field ?? MeridianModel.fields[key]!;
    final form = GlobalKey<FormState>();
    double number = initial ?? deal[key];
    final saved = await showDialog<double>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(name),
        content: Form(
          key: form,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(description),
                _space,
                TextFormField(
                  autofocus: true,
                  initialValue: number.toString(),
                  keyboardType: const TextInputType.numberWithOptions(
                    decimal: true,
                    signed: true,
                  ),
                  decoration: InputDecoration(
                    labelText: name,
                    helperText: '$min to $max',
                  ),
                  validator: (text) {
                    final n = double.tryParse(text ?? '');
                    if (n == null || !n.isFinite || n < min || n > max) {
                      return 'Enter a value in the range.';
                    }
                    number = n;
                    return null;
                  },
                  onFieldSubmitted: (_) {
                    if (form.currentState!.validate()) Navigator.pop(c, number);
                  },
                ),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          primary('Apply', () {
            if (form.currentState!.validate()) Navigator.pop(c, number);
          }),
        ],
      ),
    );
    if (saved != null && active) {
      if (apply == null) {
        revise({key: saved});
      } else {
        apply(saved);
      }
    }
  }

  Widget spreadsheetExercise(MeridianModel v) {
    const rates = [50.0, 55.0, 60.0, 65.0, 70.0];
    return AcademyLab(
      kind: 'spreadsheet',
      buttonLabel: 'Spreadsheet drill',
      text: jsonEncode({
        'help':
            'Meridian · FX sensitivity in EGP millions. A1 is enterprise value, B1 is debt in USD millions, C1 is local debt less cash and D1 is catch-up investment. Column A below shows exchange rates. Follow row 2 to calculate net debt in B, the 100% equity bid in C and the price for your ${v['stake']}% stake in D. This copy leaves your deal model unchanged.',
        'cells': {
          'a1': v.enterprise,
          'b1': v['exposure'],
          'c1': -10,
          'd1': v['maintenance'],
          for (final (i, rate) in rates.indexed) 'a${i + 2}': rate,
          'b2': '=B1*A2+C1',
          'c2': '=A1-B2-D1',
          'd2': '=C2*${v['stake']}/100',
        },
        'checks': {
          for (final (i, rate) in rates.indexed) ...{
            'B${i + 2}': v.debtAt(rate),
            'C${i + 2}': v.bidAt(rate),
            'D${i + 2}': v.bidAt(rate) * v['stake'] / 100,
          },
        },
        'hints': [
          'Keep row 1 fixed as you move down the scenario rows.',
          'Translation converts USD principal to EGP before adding local debt less cash.',
          'Use =B1*A3+C1 in B3, then =A1-B3-D1 in C3.',
        ],
        'tolerance': 0.005,
      }),
    );
  }

  Widget workbook() {
    final v = deal;
    final base = MeridianModel({});
    final rows = <int, (String, double, double, String, String, String?)>{
      4: (
        'EGP per USD',
        50,
        v['fx'],
        'Input',
        'Exchange rate used for USD debt.',
        'fx',
      ),
      5: (
        'USD exposure (m)',
        18,
        v['exposure'],
        'Input',
        'Unhedged foreign currency principal.',
        'exposure',
      ),
      6: (
        'Recurring EBITDA',
        540,
        v.ebitda,
        '=540 − insurance − rent',
        'Remove only non-operating or unsustainable items.',
        null,
      ),
      7: (
        'EV / EBITDA',
        10,
        v['multiple'],
        'Input',
        'Enterprise value multiple.',
        'multiple',
      ),
      8: (
        'Enterprise value',
        base.enterprise,
        v.enterprise,
        '=C6 × C7',
        'Apply the chosen multiple to normalized EBITDA.',
        null,
      ),
      9: (
        'Net debt',
        890,
        v.netDebt,
        '=C4 × C5 + 190 − 200',
        'Dollar loan plus EGP 190m local debt, less EGP 200m cash.',
        null,
      ),
      10: (
        'Maximum bid',
        base.bid,
        v.bid,
        '=C8 − C9 − C11',
        'All equity before the buyer’s share of synergies.',
        null,
      ),
      11: (
        'Catch-up investment',
        0,
        v['maintenance'],
        'Input',
        'One-time price deduction.',
        'maintenance',
      ),
      12: (
        'Acquired stake (%)',
        100,
        v['stake'],
        'Input',
        'Controlling interest in the target.',
        'stake',
      ),
      13: (
        'Stake consideration',
        base.price,
        v.price,
        '=C10 × C12 / 100',
        'Proportional value of the acquired equity.',
        null,
      ),
    };
    final selected = rows[selectedRow]!;
    final inspector = box([
      Row(
        children: [
          Expanded(child: title('Trace value', size: 20)),
          IconButton(
            tooltip: 'Close trace',
            onPressed: () => redraw(() => trace = false),
            icon: const Icon(Icons.close),
          ),
        ],
      ),
      _space,
      title(_number(selected.$3, 2), size: 27, color: accent),
      label('${selected.$1} · C$selectedRow'),
      _space,
      Text(selected.$5, style: const TextStyle(height: 1.55)),
      _space,
      label('Change from base  ${_signed(selected.$3 - selected.$2, 2)}'),
      if (selected.$6 != null) ...[
        _space,
        primary(
          'Edit assumption',
          () => editField(selected.$6!),
          icon: Icons.edit_outlined,
        ),
      ],
      _space,
      TextButton.icon(
        onPressed: () => go('FX stress test'),
        icon: const Icon(Icons.open_in_new, size: 16),
        label: const Text('FX stress test'),
      ),
    ]);
    final grid = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        row([
          label('C$selectedRow', color: accent),
          const Icon(Icons.functions, size: 16),
          SelectableText(
            selected.$4 == 'Input' ? _number(selected.$3, 2) : selected.$4,
          ),
        ]),
        _space,
        tableScroll(
          'valuation',
          child: DataTable(
            headingRowColor: WidgetStatePropertyAll(panel),
            columnSpacing: wide ? 32 : 20,
            horizontalMargin: wide ? 18 : 10,
            dataRowMinHeight: 46,
            dataRowMaxHeight: 54,
            showCheckboxColumn: false,
            columns: [
              for (final (i, n) in [
                '',
                'Assumptions',
                'Base',
                'Revised',
                'Δ',
              ].indexed)
                DataColumn(label: Text(n), numeric: i >= 2),
            ],
            rows: [
              for (final e in rows.entries)
                DataRow(
                  selected: e.key == selectedRow && trace,
                  onSelectChanged: (_) => redraw(() {
                    selectedRow = e.key;
                    trace = true;
                  }),
                  cells: [
                    DataCell(label('${e.key}')),
                    DataCell(
                      Text(
                        e.value.$1,
                        style: TextStyle(
                          fontWeight: [10, 13].contains(e.key)
                              ? FontWeight.bold
                              : FontWeight.normal,
                        ),
                      ),
                    ),
                    DataCell(Text(_number(e.value.$2, 2))),
                    DataCell(
                      Row(
                        mainAxisSize: MainAxisSize.min,
                        mainAxisAlignment: MainAxisAlignment.end,
                        children: [
                          if (e.value.$6 != null) ...[
                            Icon(Icons.edit_outlined, size: 15, color: cool),
                            const SizedBox(width: 8),
                          ],
                          Text(
                            _number(e.value.$3, 2),
                            style: TextStyle(
                              color: e.value.$6 == null ? accent : cool,
                            ),
                          ),
                        ],
                      ),
                      onTap: e.value.$6 == null
                          ? null
                          : () => editField(e.value.$6!),
                    ),
                    DataCell(Text(_signed(e.value.$3 - e.value.$2, 2))),
                  ],
                ),
            ],
          ),
        ),
        _space,
        label(
          'Select a row for its source. Edit blue values directly. All amounts in EGP millions unless marked.',
        ),
      ],
    );
    return scroll([
      fileTools(
        'model',
        extra: [
          IconButton(
            tooltip: 'Undo',
            onPressed: undo.isEmpty ? null : () => step(undo, redo),
            icon: const Icon(Icons.undo),
          ),
          IconButton(
            tooltip: 'Redo',
            onPressed: redo.isEmpty ? null : () => step(redo, undo),
            icon: const Icon(Icons.redo),
          ),
          TextButton.icon(
            onPressed: () => export(
              'Meridian.xlsx',
              meridianXlsx(deal),
              mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
            ),
            icon: const Icon(Icons.download, size: 18),
            label: const Text('Excel'),
          ),
          TextButton.icon(
            onPressed: busy ? null : loadInputs,
            icon: const Icon(Icons.file_upload_outlined, size: 18),
            label: const Text('Load inputs'),
          ),
          spreadsheetExercise(v),
        ],
      ),
      _space,
      title('FrostBridge Logistics', size: wide ? 29 : 23),
      label('Project Meridian   /   Acquisition model   ·   Simulation'),
      _space,
      row([
        for (final (i, name) in [
          'Valuation',
          'Assumptions',
          'Cash flow',
          'Synergies',
          'Sensitivity',
        ].indexed)
          ChoiceChip(
            showCheckmark: false,
            label: Text(name),
            selected: sheet == i,
            onSelected: (_) => redraw(() => sheet = i),
          ),
      ]),
      _section,
      if (sheet == 0) ...[
        if (!trace)
          grid
        else if (wide)
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(child: grid),
              const SizedBox(width: 18),
              SizedBox(width: 282, child: inspector),
            ],
          )
        else ...[
          grid,
          _space,
          inspector,
        ],
      ] else if (sheet == 1) ...[
        label(
          'Select an assumption to revise it. Edit reported earnings only where you have evidence.',
        ),
        _space,
        for (final e in MeridianModel.fields.entries)
          item(
            e.value.$1,
            e.value.$5,
            Icons.tune,
            () => editField(e.key),
            end: _number(v[e.key], 2),
          ),
      ] else if (sheet == 2) ...[
        title('Standalone DCF', size: 21),
        _space,
        if (v.dcf == null)
          Text(
            'WACC must exceed terminal growth. Edit your assumptions.',
            style: TextStyle(color: bad),
          )
        else
          stats([
            metric('Enterprise value', '${_number(v.dcf!)}m', color: accent),
            metric('PV of terminal value', '${_number(v.terminalPV!)}m'),
            metric(
              'Adjusted equity',
              '${_number(v.dcf! - v.netDebt - v['maintenance'])}m',
            ),
          ]),
        _space,
        tableScroll(
          'cash-flow',
          child: DataTable(
            headingRowColor: WidgetStatePropertyAll(panel),
            horizontalMargin: 8,
            columnSpacing: 22,
            columns: [
              const DataColumn(label: Text('EGP m')),
              for (var i = 1; i <= 5; i++)
                DataColumn(label: Text('Year $i'), numeric: true),
            ],
            rows: [
              for (final key in v.forecasts.first.keys)
                DataRow(
                  cells: [
                    DataCell(Text(key)),
                    for (final year in v.forecasts)
                      DataCell(Text(_number(year[key], 1))),
                  ],
                ),
            ],
          ),
        ),
        _space,
        label(
          'Training assumptions · Hold the adjusted EBITDA margin constant. D&A and capital spending are 4% and 5% of sales. Working capital absorbs 12% of incremental revenue. Discount each year-end free cash flow and the terminal perpetuity at WACC. Recalculate year six working capital using the terminal growth rate.',
        ),
        _space,
        TextButton(
          onPressed: () => redraw(() => sheet = 1),
          child: const Text('Edit growth, taxes and WACC'),
        ),
      ] else if (sheet == 3) ...[
        title('Buyer-specific value', size: 21),
        _space,
        stats([
          metric(
            'Net annual savings',
            '${_number((v['synergy'] - v['leakage']))}m',
          ),
          metric(
            'Net present value',
            '${_number(v.synergyPV)}m',
            color: accent,
          ),
        ]),
        _space,
        box([
          Text(
            '${_number((v['synergy'] - v['leakage']))} × (1 − ${_pct(v['tax'] / 100)}) / ${_pct(v['wacc'] / 100)} − ${_number(v['integration'])}',
            style: const TextStyle(fontSize: 18),
          ),
          _space,
          const Text(
            'Assume flat pre-tax benefits from year one and a one-time integration cost at close. Keep this value separate from the standalone offer. Ask who captures the upside and how much is achievable.',
          ),
        ]),
        _space,
        TextButton(
          onPressed: () => redraw(() => sheet = 1),
          child: const Text('Edit synergy assumptions'),
        ),
      ] else ...[
        title('Standalone value · EGP m', size: 21),
        _space,
        label(
          'Each row changes the discount rate. Each column changes terminal growth. Select a value to apply both inputs to the forecast.',
        ),
        _space,
        tableScroll(
          'sensitivity',
          child: DataTable(
            headingRowColor: WidgetStatePropertyAll(panel),
            columns: [
              const DataColumn(label: Text('WACC')),
              for (final g in [1, 2, 3, 4, 5])
                DataColumn(label: Text('$g%'), numeric: true),
            ],
            rows: [
              for (final w in [10, 12, 14, 16, 18, 20])
                DataRow(
                  cells: [
                    DataCell(Text('$w%')),
                    for (final g in [1, 2, 3, 4, 5])
                      DataCell(
                        Text(
                          _number(
                            MeridianModel({...model, 'wacc': w, 'terminal': g})
                                .dcf!,
                          ),
                          style: TextStyle(
                            color: g == v['terminal'] && w == v['wacc']
                                ? accent
                                : null,
                          ),
                        ),
                        onTap: () {
                          revise({'wacc': w, 'terminal': g});
                          redraw(() => sheet = 2);
                        },
                      ),
                  ],
                ),
            ],
          ),
        ),
      ],
      _section,
      row([
        TextButton(
          onPressed: () => go('Deal room'),
          child: const Text('Open evidence'),
        ),
        TextButton(
          onPressed: () => go('FX stress test'),
          child: const Text('FX stress test'),
        ),
      ]),
    ]);
  }

  Future<void> loadInputs() => guard(() async {
    final f = (await FilePicker.pickFiles()).firstOrNull;
    if (f == null || !active) return;
    if (!f.name.toLowerCase().endsWith('.xlsx') ||
        (await f.length() ?? meridianBytes + 1) > meridianBytes) {
      throw const ApiFailure('Select an .xlsx Meridian workbook up to 8 MB.');
    }
    final values = meridianInputs(await f.readAsBytes());
    if (!active) return;
    revise(values);
    message(
      'Loaded numeric assumptions. Use Undo to restore your previous inputs.',
    );
  });

  Widget dealRoom() => scroll([
    pageTitle(
      'Project Meridian',
      'Fictional investment committee · Prepare an offer for control of FrostBridge Logistics.',
    ),
    split(
      box([
        label('BUYER'),
        _space,
        title('NileHarvest Industries', size: 21),
        _space,
        const Text(
          'Food manufacturing and distribution since 1998. 8,450 employees, 11 factories, 14 export markets. The board wants secure cold-chain capacity. Prepare a control offer for 80% by Thursday’s committee meeting.',
        ),
        _space,
        label('EGP 14,800m revenue · 2,100m EBITDA · 3,400m net debt'),
      ]),
      box([
        label('TARGET'),
        _space,
        title('FrostBridge Logistics', size: 21),
        _space,
        const Text(
          'Family-owned operator since 2007. 2,180 employees, 23 distribution centers and 670 refrigerated vehicles. The family asks for 10× reported earnings.',
        ),
        _space,
        label('EGP 3,600m revenue · 540m EBITDA · 890m net debt'),
      ]),
    ),
    _section,
    title('Diligence records'),
    _space,
    for (final (name, text, field, value) in [
      (
        'Management accounts · Other income',
        'The operating result includes EGP 24m of insurance proceeds. The loss was isolated to a single incident. Would another owner earn this amount next year?',
        'insurance',
        24,
      ),
      (
        'Lease register · Founder property',
        'The lease will reset to market at change of control. Replacement rent adds EGP 12m per year. Separate this recurring expense from one-time costs.',
        'rent',
        12,
      ),
      (
        'Engineering review · Refrigeration',
        'The deferred replacement program requires EGP 60m at closing. The forecast excludes it. Deduct once from price or include it in cash flow, never both.',
        'maintenance',
        60,
      ),
      (
        'Facility agreement · USD loan',
        'USD 18m is unhedged. The local facility is EGP 190m and cash is EGP 200m. Reconcile to net debt at 50, then stress 60 EGP per USD.',
        'fx',
        60,
      ),
      (
        'Customer schedule · Renewal risk',
        'One contract accounts for 28% of target sales. Renewal is pending. Document a downside case and propose a contingent payment.',
        '',
        0,
      ),
      (
        'Operations memo · Integration',
        'Management estimates EGP 90m annual savings. Service overlap and attrition consume EGP 30m annually. One-time integration costs are EGP 80m.',
        '',
        0,
      ),
    ])
      ExpansionTile(
        key: PageStorageKey('record/$name'),
        tilePadding: EdgeInsets.zero,
        title: Text(name),
        children: [
          box([
            Text(text, style: const TextStyle(height: 1.55)),
            if (field.isNotEmpty) ...[
              _space,
              TextButton(
                onPressed: deal[field] == value
                    ? null
                    : () => revise({field: value}),
                child: Text(
                  deal[field] == value
                      ? 'Applied'
                      : 'Apply $value to ${MeridianModel.fields[field]!.$1}',
                ),
              ),
            ],
          ]),
        ],
      ),
    _section,
    title('Committee memo'),
    _space,
    stats([
      metric('Enterprise value', '${_number(deal.enterprise)}m'),
      metric('All equity', '${_number(deal.bid)}m', color: accent),
      metric('Consideration', '${_number(deal.price)}m'),
    ]),
    _space,
    TextField(
      controller: memo,
      maxLength: 12000,
      minLines: 5,
      maxLines: 15,
      onChanged: (_) => redraw(() => dirty.add('model')),
      decoration: const InputDecoration(
        labelText: 'Your recommendation',
        hintText: 'Proceed, revise terms or walk away? Cite the records, quantify price changes and identify the biggest unknown.',
      ),
    ),
    _space,
    fileTools(
      'model',
      extra: [
        TextButton(
          onPressed: () => go('Acquisition model'),
          child: const Text('Review model'),
        ),
        TextButton(
          onPressed: () => go('Committee'),
          child: const Text('Present to committee'),
        ),
      ],
    ),
  ]);

  void recompute() {
    tradePage = 0;
    try {
      test = CareerBacktest(series, spec);
      testIssue = '';
    } catch (e) {
      testIssue = reason(e);
      test = null;
    }
  }

  void changeSpec(Json values) => redraw(() {
    spec = {...spec, ...values};
    recompute();
  });
  Widget selector(String name, String key, Map<String, String> choices) =>
      DropdownButton<String>(
        hint: Text(name),
        value: choices.containsKey(spec[key]) ? spec[key] : null,
        onChanged: (v) => changeSpec({key: v}),
        items: [
          for (final e in choices.entries)
            DropdownMenuItem(value: e.key, child: Text(e.value)),
        ],
      );
  Future<void> dateRange() async {
    final from = DateTime.parse(series.first['date']),
        to = DateTime.parse(series.last['date']);
    DateTime within(String date) {
      final day = DateTime.tryParse(date) ?? from;
      return day.isBefore(from)
          ? from
          : day.isAfter(to)
          ? to
          : day;
    }

    final start = within(spec['start']), end = within(spec['end']);
    final range = await showDateRangePicker(
      context: context,
      firstDate: from,
      lastDate: to,
      initialDateRange: end.isBefore(start)
          ? null
          : DateTimeRange(start: start, end: end),
    );
    if (!active || range == null) return;
    String date(DateTime date) => date.toIso8601String().substring(0, 10);
    changeSpec({'start': date(range.start), 'end': date(range.end)});
  }

  Future<void> keepExperiment() async {
    final name = await showDialog<String>(
      context: context,
      builder: (c) {
        final ctrlName =
            '${spec['symbol']} · ${spec['mode']} ${spec['lookback']} · ${spec['cost']} bp';
        var text = ctrlName;
        return AlertDialog(
          title: const Text('Save experiment'),
          content: TextFormField(
            initialValue: text,
            maxLength: 100,
            onChanged: (v) => text = v,
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c),
              child: const Text('Cancel'),
            ),
            primary(
              'Save',
              () => Navigator.pop(
                c,
                text.trim().isEmpty ? ctrlName : text.trim(),
              ),
            ),
          ],
        );
      },
    );
    if (!active || name == null) return;
    redraw(() {
      experiments.insert(0, {...spec, 'name': name});
      dirty.add('experiments');
    });
    await save('experiments');
  }

  Widget backtest() {
    final r = test;
    final cost = (spec['cost'] as num).toDouble(),
        look = (spec['lookback'] as num).toDouble();
    return scroll([
      pageTitle(
        'Euro strategy lab',
        'Simulate long EUR versus ${spec['symbol']} using historical daily reference rates.',
      ),
      row([
        selector('Currency', 'symbol', {
          for (final code in ['USD', 'JPY', 'GBP', 'CHF', 'AUD', 'CAD', 'SEK'])
            code: 'EUR / $code',
        }),
        selector('Strategy', 'mode', {
          'trend': 'Above average',
          'revert': 'Below average',
          'breakout': 'Breakout',
          'hold': 'Long EUR',
        }),
        OutlinedButton.icon(
          onPressed: series.isEmpty ? null : dateRange,
          icon: const Icon(Icons.date_range, size: 18),
          label: Text('${spec['start']} – ${spec['end']}'),
        ),
      ]),
      _space,
      Wrap(
        spacing: 14,
        runSpacing: 10,
        children: [
          for (final (name, key, value, low, high, div) in [
            (
              'Window · ${_number(look)} days',
              'lookback',
              look,
              2.0,
              500.0,
              498,
            ),
            ('Cost · ${_number(cost, 1)} bps', 'cost', cost, 0.0, 500.0, 1000),
          ])
            SizedBox(
              width: 340,
              child: Row(
                children: [
                  SizedBox(width: 140, child: label(name)),
                  Expanded(
                    child: Slider(
                      min: low,
                      max: high,
                      divisions: div,
                      value: value.clamp(low, high),
                      onChanged: (v) =>
                          changeSpec({key: key == 'cost' ? v : v.round()}),
                    ),
                  ),
                ],
              ),
            ),
        ],
      ),
      _space,
      if (r == null)
        Text(testIssue, style: TextStyle(color: bad))
      else ...[
        stats([
          metric(
            'Total return',
            _pct(r.growth),
            color: r.growth < 0 ? bad : accent,
          ),
          metric('Buy & hold', _pct(r.benchmark.last / 10000 - 1)),
          metric('Worst drawdown', _pct(r.maxDrawdown), color: bad),
          metric('Fills', '${r.trades.length}'),
        ]),
        _section,
        row([
          for (final name in ['Equity', 'Spot', 'Gross', 'Drawdown', 'Trades'])
            ChoiceChip(
              showCheckmark: false,
              label: Text(name),
              selected: name == plot,
              onSelected: (_) => redraw(() => plot = name),
            ),
        ]),
        _space,
        if (plot == 'Trades') ...[
          if (r.trades.isEmpty)
            const Text('No entry or exit within the current window.'),
          for (final t in r.trades.skip(tradePage * 12).take(12))
            item(
              t.action,
              'Signal ${t.signal} → ${t.date}  ·  ${_number(t.price, 4)}  ·  cost ${_number(t.cost, 4)}',
              t.action == 'Buy EUR' ? Icons.north_east : Icons.south_east,
              null,
              end: _number(t.wealth, 2),
            ),
          row([
            TextButton(
              onPressed: tradePage == 0
                  ? null
                  : () => redraw(() => tradePage--),
              child: const Text('Previous'),
            ),
            TextButton(
              onPressed: (tradePage + 1) * 12 >= r.trades.length
                  ? null
                  : () => redraw(() => tradePage++),
              child: const Text('Next'),
            ),
          ]),
          label(
            'Amounts per 10,000 invested. Balance immediately after execution and costs.',
          ),
        ] else
          _SeriesChart(
            values: switch (plot) {
              'Equity' => r.equity,
              'Spot' => r.spot,
              'Gross' => r.gross,
              _ => r.drawdown,
            },
            labels: r.dates,
            compare: plot == 'Equity' ? r.benchmark : const [],
            percent: plot == 'Drawdown',
            decimals: plot == 'Spot' ? 4 : 2,
            tint: plot == 'Drawdown' ? bad : accent,
          ),
        _section,
        stats([
          for (final (name, value) in [
            ('CAGR', _pct(r.cagr)),
            ('Volatility', _pct(r.volatility)),
            ('Exposure', _pct(r.exposed / r.returns.length)),
            ('Sharpe', _ratio(r.sharpe)),
            ('Sortino', _ratio(r.sortino)),
            ('Calmar', _ratio(r.calmar)),
            ('Alpha', r.regression == null ? '—' : _pct(r.regression!.$1)),
            ('Beta', _ratio(r.regression?.$2)),
          ])
            metric(name, value),
        ]),
        _section,
        row([
          primary(
            'Save experiment',
            busy ? null : keepExperiment,
            icon: Icons.bookmark_add_outlined,
          ),
          TextButton(
            onPressed: () => go('Notebook'),
            child: const Text('Python notebook'),
          ),
          TextButton(
            onPressed: () => go('Historical replay'),
            child: const Text('Historical replay'),
          ),
          TextButton(
            onPressed: () => export(
              'EUR-${spec['symbol']}.csv',
              utf8.encode(
                [
                  'date,spot,nav,gross,benchmark,drawdown',
                  for (final (i, d) in r.dates.indexed)
                    '$d,${r.spot[i]},${r.equity[i]},${r.gross[i]},${r.benchmark[i]},${r.drawdown[i]}',
                ].join('\n'),
              ),
              mime: 'text/csv',
            ),
            child: const Text('Export CSV'),
          ),
        ]),
        _space,
        label(source),
        ExpansionTile(
          key: const PageStorageKey('career-robustness'),
          tilePadding: EdgeInsets.zero,
          title: const Text('Stress the rule'),
          children: [Builder(builder: (context) => sensitivity(r))],
        ),
        ExpansionTile(
          key: const PageStorageKey('execution-assumptions'),
          tilePadding: EdgeInsets.zero,
          title: const Text('Execution and performance assumptions'),
          children: [
            box([
              const Text(
                'Trend holds EUR above the moving average, reversion below. Breakout enters on a new high and exits on a new low. Long EUR enters immediately. Use data through t−2, simulate a fill at t−1 and earn the t−1 to t move. Missing days are skipped. No cash return, leverage or interest carry. Fees apply on both sides, including final liquidation. Buy and hold has no fees. ECB rates are references, not executable quotes.',
              ),
              _space,
              const Text(
                'Start with 10,000 in the quote currency. Earlier prices are used only to warm up the signal. Growth uses elapsed calendar years. Volatility uses sample standard deviation × √252. Sharpe and Sortino use zero target and annualized mean over volatility or downside RMS. Calmar uses growth divided by drawdown magnitude. Alpha and beta regress daily returns on the EUR benchmark with the intercept multiplied by 252. Short samples can be unstable.',
              ),
            ]),
          ],
        ),
      ],
      _section,
      title('Experiment history', size: 20),
      _space,
      if (experiments.isEmpty)
        label(
          'Save the assumptions above to repeat this run on another device.',
        ),
      if (dirty.contains('experiments')) fileTools('experiments'),
      for (final (index, e) in experiments.indexed)
        Row(
          children: [
            Expanded(
              child: item(
                e['name'] ?? 'Experiment',
                '${e['start']} – ${e['end']}  ·  ${e['cost']} bps',
                Icons.history,
                () {
                  changeSpec(e);
                  message('Loaded ${e['name']}');
                },
              ),
            ),
            IconButton(
              tooltip: 'Delete experiment',
              onPressed: busy ? null : () => removeExperiment(index),
              icon: const Icon(Icons.delete_outline),
            ),
          ],
        ),
    ]);
  }

  Future<void> removeExperiment(int index) async {
    final e = experiments[index];
    final confirm = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Delete saved experiment?'),
        content: Text(e['name'] ?? 'Experiment'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (!active || confirm != true || !experiments.contains(e)) return;
    redraw(() {
      experiments.remove(e);
      dirty.add('experiments');
    });
    await save('experiments');
  }

  Widget sensitivity(CareerBacktest current) {
    final gross = current.gross.last / 10000;
    final count = current.trades.length;
    final limit = count == 0 || gross <= 1
        ? null
        : 10000 * (1 - math.pow(gross, -1 / count));
    return box([
      title('Cost and signal sensitivity', size: 19),
      _space,
      label(
        limit == null
            ? 'This rule has no positive break-even fee in this sample.'
            : 'Break-even cost per fill   ·   ${_number(limit, 2)} basis points',
      ),
      _space,
      tableScroll(
        'fee-grid',
        child: DataTable(
          headingRowColor: WidgetStatePropertyAll(panel),
          columns: [
            const DataColumn(label: Text('Lookback')),
            for (final c in [0, 2, 5, 10])
              DataColumn(label: Text('$c bp'), numeric: true),
          ],
          rows: [
            for (final n
                in spec['mode'] == 'hold'
                    ? [(spec['lookback'] as num).toInt()]
                    : [10, 25, 50, 100, 200])
              sensitivityRow(n),
          ],
        ),
      ),
      _space,
      label(
        'Each fill reduces the portfolio by the same percentage. Net wealth = gross wealth × (1 − fee) raised to the number of fills. Select a cell to inspect it. These results reuse the same historical window. Reserve a later period for validation.',
      ),
    ]);
  }

  DataRow sensitivityRow(int n) {
    CareerBacktest? preview;
    try {
      preview = CareerBacktest(series, {...spec, 'cost': 0, 'lookback': n});
    } on ApiFailure {
      preview = null;
    }
    final seriesPreview = preview;
    return DataRow(
      cells: [
        DataCell(Text(spec['mode'] == 'hold' ? 'Always long' : '$n days')),
        for (final c in [0, 2, 5, 10])
          if (seriesPreview == null)
            const DataCell(Text('—'))
          else
            DataCell(
              Text(
                _pct(
                  (1 + seriesPreview.growth) *
                          math.pow(1 - c / 10000, seriesPreview.trades.length) -
                      1,
                ),
              ),
              onTap: () => changeSpec({'lookback': n, 'cost': c}),
            ),
      ],
    );
  }
}

String _ratio(double? value) => value == null ? '—' : _number(value, 2);
