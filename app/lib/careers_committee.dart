part of 'careers.dart';

extension _Committee on _CareersState {
  Future<void> recordDecision() => guard(() async {
    final caseFile = {
      'id': requestKey(),
      'created': DateTime.now().toUtc().toIso8601String(),
      'model': {
        ...model,
        for (final k in MeridianModel.fields.keys) k: deal[k],
        'fx': 50,
        'stake': 100,
        'memo': memo.text,
      },
      'payment': payment,
      'protectedShare': protectedShare,
      'decision': recommendation,
      'note': rationale.trim(),
    };
    final data = {
      ...simulations,
      'cases': [caseFile, ...rows(simulations['cases'])],
    };
    final result = await room.call('document', {
      'key': 'portfolio',
      'version': versions['portfolio'],
      'content': jsonEncode(data),
    });
    if (!active) return;
    redraw(() {
      versions['portfolio'] = result['version'];
      simulations = data;
      decisionA = 0;
      decisionB = 1;
      rationale = '';
      roundNumber++;
    });
    message('Decision recorded. Review the outcome below.');
  });

  Widget committee() {
    final cases = rows(simulations['cases'])
        .where(
          (entry) =>
              entry['model'] is Json &&
              entry['protectedShare'] is num &&
              entry['payment'] is num,
        )
        .toList();
    if (!versions.containsKey('model')) {
      return Center(
        child: documentErrors.containsKey('model')
            ? TextButton(
                onPressed: () => guard(() => readDocument('model')),
                child: const Text('Retry loading the model'),
              )
            : const CircularProgressIndicator(),
      );
    }
    final v = deal;
    return scroll([
      pageTitle(
        'Investment committee',
        'Project Meridian   /   Simulation   /   EGP millions',
      ),
      row([
        TextButton.icon(
          onPressed: () => go('Deal room'),
          icon: const Icon(Icons.folder_open),
          label: const Text('Inspect evidence'),
        ),
        TextButton.icon(
          onPressed: () => go('Acquisition model'),
          icon: const Icon(Icons.table_chart_outlined),
          label: const Text('Review model'),
        ),
        TextButton.icon(
          onPressed: () => go('FX stress test'),
          icon: const Icon(Icons.show_chart),
          label: const Text('Stress the offer'),
        ),
        IconButton(
          tooltip: 'Reload decisions',
          onPressed: busy ? null : () => guard(() => readDocument('portfolio')),
          icon: const Icon(Icons.sync),
        ),
      ]),
      _space,
      split(
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            box([
              label('THURSDAY   /   FINAL TERMS', color: accent),
              _space,
              title('Would you buy FrostBridge?', size: 22),
              _space,
              const Text(
                'The seller has asked for a binding offer for 100% of the equity. Use the current model with an opening exchange rate of 50. Keep buyer synergies separate. A hedge locks in 50 at an up-front cost of 1% of the protected principal.',
                style: TextStyle(height: 1.5),
              ),
              _space,
              stats([
                metric('Equity ceiling', _number(v.bidAt(50))),
                metric(
                  'DCF equity',
                  _number(v.dcf! - v.debtAt(50) - v['maintenance']),
                ),
                metric('Synergy PV', _number(v.synergyPV)),
              ]),
              _space,
              row([
                for (final (id, name) in [
                  ('buy', 'Acquire'),
                  ('pass', 'Walk away'),
                ])
                  ChoiceChip(
                    showCheckmark: false,
                    label: Text(name),
                    selected: recommendation == id,
                    onSelected: busy
                        ? null
                        : (_) => redraw(() => recommendation = id),
                  ),
              ]),
              _space,
              item(
                'Price for all equity',
                proposedPayment == null
                    ? 'Tracks the current multiple bid at 50 EGP per USD'
                    : 'Your proposed cash consideration',
                Icons.edit_outlined,
                busy
                    ? null
                    : () => editField(
                        'offer',
                        field: (
                          'Price in EGP millions',
                          4150,
                          0,
                          100000,
                          'Enter the full price before any hedge premium.',
                        ),
                        initial: payment,
                        apply: (p) => redraw(() => proposedPayment = p),
                      ),
                end: _number(payment, 1),
              ),
              if (proposedPayment != null)
                TextButton(
                  onPressed: busy
                      ? null
                      : () => redraw(() => proposedPayment = null),
                  child: const Text('Use current multiple bid'),
                ),
              _space,
              label(
                'Protect ${_number(protectedShare)}% of the dollar principal',
              ),
              Slider(
                value: protectedShare,
                min: 0,
                max: 100,
                divisions: 100,
                label: '${_number(protectedShare)}%',
                onChanged: busy
                    ? null
                    : (p) => redraw(() => protectedShare = p),
              ),
              label(
                'Up-front cost on purchase   ·   EGP ${_number(.5 * v['exposure'] * protectedShare / 100, 2)}m',
              ),
            ]),
            if (dirty.contains('model')) ...[
              _space,
              label(
                'This scenario captures current inputs, including unsaved edits. Save the model separately to resume editing on another device.',
                color: warm,
              ),
            ],
          ],
        ),
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            title('Defend your decision', size: 22),
            _space,
            TextFormField(
              key: ValueKey(roundNumber),
              initialValue: rationale,
              minLines: 5,
              maxLines: 12,
              maxLength: 3000,
              enabled: !busy,
              decoration: const InputDecoration(
                hintText: 'Name your evidence, the risk to price and a condition that would change your vote.',
              ),
              onChanged: (s) => redraw(() => rationale = s),
            ),
            if (memo.text.trim().isNotEmpty && rationale.trim().isEmpty)
              TextButton(
                onPressed: () async {
                  await Clipboard.setData(ClipboardData(text: memo.text));
                  message('Memo copied. Paste the evidence you want to use.');
                },
                child: const Text('Copy committee memo'),
              ),
            _space,
            primary(
              'Commit and reveal outcome',
              busy || payment <= 0 || rationale.trim().length < 20
                  ? null
                  : recordDecision,
              icon: Icons.gavel,
            ),
            _space,
            label(
              'Use a positive offer and at least 20 characters of reasoning. This saves a snapshot of the assumptions. Walking away incurs no cash flow.',
            ),
          ],
        ),
      ),
      _section,
      if (cases.isNotEmpty) ...[
        title('Decision history'),
        _space,
        if (cases.length > 1) ...[compareDecisions(cases), _section],
        for (final (i, entry) in cases.indexed) caseOutcome(entry, i == 0),
      ],
    ]);
  }

  Widget compareDecisions(List<Json> records) {
    final a = MeridianOutcome(records[decisionA]);
    final b = MeridianOutcome(records[decisionB]);
    Widget select(bool left) => DropdownButton<int>(
      value: left ? decisionA : decisionB,
      isExpanded: true,
      onChanged: (i) {
        if (i == null) return;
        redraw(() {
          if (left) {
            decisionA = i;
          } else {
            decisionB = i;
          }
        });
      },
      items: [
        for (final (i, s) in records.indexed)
          DropdownMenuItem(
            value: i,
            child: Text(
              '#${records.length - i} · ${s['decision']} · ${_number(s['payment'])}m · ${_number(s['protectedShare'])}% hedged',
              overflow: TextOverflow.ellipsis,
            ),
          ),
      ],
    );
    final right = b.components;
    return box([
      title('Compare decisions', size: 20),
      _space,
      label('A   /   Selected decision', color: accent),
      select(true),
      _space,
      label('B   /   Alternative', color: cool),
      select(false),
      _space,
      tableScroll(
        'decision-comparison',
        child: DataTable(
          horizontalMargin: 10,
          columnSpacing: 22,
          columns: const [
            DataColumn(label: Text('EGP m')),
            DataColumn(label: Text('A'), numeric: true),
            DataColumn(label: Text('B'), numeric: true),
            DataColumn(label: Text('A − B'), numeric: true),
          ],
          rows: [
            for (final e in a.components.entries)
              DataRow(
                cells: [
                  DataCell(Text(e.key)),
                  DataCell(Text(_number(e.value, 2))),
                  DataCell(Text(_number(right[e.key]!, 2))),
                  DataCell(
                    Text(
                      _signed(e.value - right[e.key]!, 2),
                      style: TextStyle(
                        color: e.value < right[e.key]! ? bad : accent,
                      ),
                    ),
                  ),
                ],
              ),
          ],
        ),
      ),
      _space,
      label(
        'Both offers face a closing exchange rate of 60. Declined offers incur no debt revaluation, fees or payment. Change only one input when comparing hedge strategies.',
      ),
    ]);
  }

  Widget caseOutcome(Json record, bool latest) {
    final outcome = MeridianOutcome(record), v = outcome.model;
    final cover = outcome.protectedShare, price = outcome.payment;
    final before = v.bidAt(50),
        impact = v.fxCost(cover),
        after = before - impact;
    final buy = record['decision'] == 'buy', edge = after - price;
    final dcf = outcome.standalone;
    final net = outcome.hypothetical;
    final date = DateTime.tryParse(record['created']?.toString() ?? '')
        ?.toLocal();
    return ExpansionTile(
      key: PageStorageKey('case/${record['id']}'),
      initiallyExpanded: latest,
      tilePadding: EdgeInsets.zero,
      title: Text(
        '${buy ? 'Acquired' : 'Walked away'}   ·   EGP ${_number(price)}m',
      ),
      subtitle: label(
        date?.toString().split('.').first ?? 'Simulated decision',
      ),
      children: [
        box([
          label('AFTER THE VOTE   /   TREASURY UPDATE', color: warm),
          _space,
          title('The pound weakens to 60 per dollar', size: 19),
          _space,
          stats([
            metric('Opening ceiling', _number(before, 2)),
            metric('FX and hedge cost', _number(impact, 2)),
            metric('Adjusted ceiling', _number(after, 2)),
            metric(
              buy ? 'Multiple less price' : 'Actual exposure',
              buy ? _signed(edge, 2) : '0',
              color: buy && edge < 0 ? bad : accent,
            ),
          ]),
          _space,
          Text(
            'Debt rises by 10 EGP per unprotected dollar. Coverage of ${_number(cover)}% costs 0.50 per hedged dollar. The new price ceiling excludes synergies. This is a valuation change, not a realized trading profit.',
          ),
          _space,
          Text(
            buy
                ? (edge >= 0
                      ? 'The offer leaves room before synergies. Recheck whether the pending customer renewal could erase it.'
                      : 'The offer relies on buyer synergies or a price revision. Compare the shortfall with the net synergy PV of ${_number(v.synergyPV, 2)}m.')
                : 'Had you bought, the revised ceiling less the price would be ${_signed(edge, 2)}m. Judge your reasoning against what was known at the vote.',
          ),
          _space,
          title('Cash flow cross-check', size: 18),
          _space,
          stats([
            metric('DCF equity', _number(dcf, 2)),
            metric('Synergy PV', _number(v.synergyPV, 2)),
            metric(
              'Net value to buyer',
              buy ? _signed(net, 2) : '0',
              color: buy && net < 0 ? bad : accent,
            ),
          ]),
          _space,
          label(
            'Cash flow value plus net synergies, less consideration and the currency impact. ${!buy
                ? 'You declined. The modeled value on purchase was ${_signed(net, 2)}m.'
                : (edge >= 0) != (net >= 0)
                ? 'The two methods disagree. Check the multiple, cash conversion and discount rate before defending the outcome.'
                : 'Check the operating forecast against the seller’s multiple.'}',
          ),
          _space,
          label('Decision record', color: accent),
          _space,
          SelectableText(record['note']?.toString() ?? ''),
          _space,
          label(
            'Bridge   ·   ${_number(v.ebitda)} EBITDA × ${_number(v['multiple'], 2)} − ${_number(v.debtAt(50))} debt − ${_number(v['maintenance'])} catch-up − ${_number(impact, 2)} FX and hedge cost',
          ),
          _space,
          TextButton.icon(
            icon: const Icon(Icons.replay),
            label: const Text('Apply assumptions to model'),
            onPressed: () {
              revise({for (final k in MeridianModel.fields.keys) k: v[k]});
              go('Acquisition model');
            },
          ),
          TextButton.icon(
            icon: const Icon(Icons.call_split),
            label: const Text('Branch from decision'),
            onPressed: busy
                ? null
                : () async {
                    if (dirty.contains('model') ||
                        rationale.trim().isNotEmpty) {
                      final proceed = await showDialog<bool>(
                        context: context,
                        builder: (c) => AlertDialog(
                          title: const Text('Replace current draft?'),
                          content: const Text(
                            'This restores the offer, model, memo and rationale for a new vote. Saved decisions stay unchanged.',
                          ),
                          actions: [
                            TextButton(
                              onPressed: () => Navigator.pop(c),
                              child: const Text('Cancel'),
                            ),
                            primary('Restore', () => Navigator.pop(c, true)),
                          ],
                        ),
                      );
                      if (proceed != true || !active) return;
                    }
                    revise({
                      for (final k in MeridianModel.fields.keys) k: v[k],
                    });
                    redraw(() {
                      memo.text = v.inputs['memo']?.toString() ?? '';
                      dirty.add('model');
                      proposedPayment = price;
                      protectedShare = cover.clamp(0, 100).toDouble();
                      rationale = record['note']?.toString() ?? '';
                      recommendation = buy ? 'buy' : 'pass';
                      roundNumber++;
                    });
                    if (committeeScroll.hasClients) {
                      committeeScroll.jumpTo(0);
                    }
                    message(
                      'Offer restored. Edit the terms above to compare another decision.',
                    );
                  },
          ),
        ]),
      ],
    );
  }
}
