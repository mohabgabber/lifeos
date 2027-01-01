part of 'careers.dart';

// Never run code on import or render untrusted rich outputs in the editor.
String _cellText(dynamic source) =>
    source is List ? source.join() : source as String;

String? _plain(Json output) {
  final data = output['data'];
  final text = output['text'] ?? (data is Json ? data['text/plain'] : null);
  if (text is String) return text;
  if (text is List && text.every((s) => s is String)) return text.join();
  return null;
}

Json _newCell(String type, String source) => {
  'cell_type': type,
  'source': source,
  'metadata': <String, dynamic>{},
  if (type == 'code') ...{'execution_count': null, 'outputs': []},
};
Json starterNotebook() => {
  'nbformat': 4,
  'nbformat_minor': 4,
  'metadata': {
    'kernelspec': {
      'display_name': 'Python 3',
      'language': 'python',
      'name': 'python3',
    },
  },
  'cells': [
    _newCell(
      'markdown',
      '## Reproduce the strategy\nUse the ECB archive and the active backtest parameters. Check the quote direction and date order. The first column is the observation date and all quotes are units of the selected currency per euro.',
    ),
    _newCell(
      'code',
      '''# LifeOS supplies rates and the current research parameters.
from itertools import accumulate
from statistics import stdev
field = 'value' if symbol == 'USD' else symbol
dates = [r['date'] for r in rates]
p = [r[field] for r in rates]
assert dates == sorted(set(dates)) and min(p) > 0
window = [i for i,d in enumerate(dates) if start <= d <= end]
assert window, "Choose dates within the ECB archive"
first = max(window[0], 0 if mode == 'hold' else lookback)
last = window[-1]
assert last-first >= 2, "Extend your sample or shorten the lookback"
print(f"EUR/{symbol} · {mode}, {lookback} fixings, {cost} bp per fill")
print(dates[first], dates[last], last-first, "return intervals")''',
    ),
    _newCell(
      'markdown',
      '## Signal before execution\nThe signal uses observations through the previous fixing. Buy or sell at the next one. Cash earns zero, carry is excluded and final liquidation costs one additional fee if still invested. The passive benchmark is frictionless.',
    ),
    _newCell('code', '''prefix = [0.0, *accumulate(p)]
def replay(bps):
    fee = bps / 10_000
    wealth, held, fills = [10_000.0], 0, 0
    for i in range(first,last):
        if mode == 'hold':
            target = 1
        elif mode == 'breakout':
            history = p[i-lookback-1:i-1] if i > lookback else []
            target = 0 if not history else (1 if p[i-1] > max(history)
                     else 0 if p[i-1] < min(history) else held)
        else:
            avg = (prefix[i]-prefix[i-lookback])/lookback
            target = int(p[i-1] > avg if mode == 'trend' else p[i-1] < avg)
        entry = abs(target-held)
        exit_ = target if i+1 == last else 0
        growth = 1 + target * (p[i+1]/p[i] - 1)
        wealth.append(wealth[-1] * growth * (1-entry*fee) * (1-exit_*fee))
        fills += entry + exit_
        held = target
    return wealth, fills
wealth, fills = replay(cost)
stress, _ = replay(cost + 5)
benchmark = [10_000*x/p[first] for x in p[first:last+1]]
daily = [b/a - 1 for a,b in zip(wealth, wealth[1:])]
draw = [v/h - 1 for v,h in zip(wealth, accumulate(wealth, max))]
print(f"Strategy {wealth[-1]/10_000-1:.4%} · Passive {benchmark[-1]/10_000-1:.4%}")
print(f"{fills} fills · Volatility {stdev(daily)*252**0.5:.2%} · Drawdown {min(draw):.2%}")
print(f"Adding 5 bp per fill leaves {stress[-1]:,.2f} {symbol}")
assert stress[-1] <= wealth[-1] + 1e-8'''),
    _newCell(
      'markdown',
      '## Trace the downside\nCompare wealth and underwater periods with the research chart. Decide whether the worst loss happened before or after the benchmark peak.',
    ),
    _newCell('code', '''import matplotlib.pyplot as plt
from datetime import date
time = [date.fromisoformat(d) for d in dates[first:last+1]]
fig, (ax, risk) = plt.subplots(2, 1, sharex=True, figsize=(9,5),
                             gridspec_kw={'height_ratios':[3,1]})
ax.plot(time, wealth, label='After costs', color='#087866')
ax.plot(time, benchmark, label='Long EUR', color='#4958ac', alpha=.8)
ax.set(title=f"EUR/{symbol} · {mode}", ylabel=f"Wealth ({symbol})")
ax.legend()
risk.fill_between(time, [100*d for d in draw], 0, color='#cc694d', alpha=.75)
risk.set(ylabel="Drawdown %")
fig.tight_layout()'''),
    _newCell(
      'markdown',
      '## Before changing the signal\nRecord a reason the edge might persist. Reserve an unseen period and rerun with higher costs. Reference rates are indicative and do not include executable bid–ask quotes.',
    ),
  ],
};

extension _ResearchNotebook on _CareersState {
  void useNotebook(dynamic input) {
    if (input is! Json || input['nbformat'] != 4 || input['cells'] is! List) {
      throw const ApiFailure('Open a version 4 Jupyter notebook.');
    }
    final data = rows(input['cells']);
    for (final cell in data) {
      if (!const {'code', 'markdown', 'raw'}.contains(cell['cell_type']) ||
          !(cell['source'] is String ||
              cell['source'] is List &&
                  (cell['source'] as List).every((s) => s is String))) {
        throw const ApiFailure(
          'This file contains an unsupported notebook cell.',
        );
      }
    }
    for (final e in editors.values) {
      e.dispose();
    }
    editors.clear();
    cells
      ..clear()
      ..addAll(data);
    notebook = input;
  }

  Json notebookData() => {
    ...notebook,
    'metadata': {
      if (notebook['metadata'] is Json) ...notebook['metadata'] as Json,
      'lifeos_backtest': Json.of(spec),
    },
    'cells': cells,
  };

  Future<void> runPython() => guard(() async {
    final snapshot = <Json>[
      for (final (i, cell) in cells.indexed)
        {...cell, 'source': editors[i]?.text ?? _cellText(cell['source'])},
    ];
    await runCareersKernel(context, snapshot, series, Json.of(spec));
  });

  Future<void> readIpynb() => guard(() async {
    final f = (await FilePicker.pickFiles()).firstOrNull;
    if (f == null || !active || !mounted) return;
    if (!f.name.toLowerCase().endsWith('.ipynb')) {
      throw const ApiFailure('Choose a Python .ipynb file.');
    }
    final accepted = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Replace the open notebook?'),
        content: const Text(
          'Importing replaces the current editor contents. Export your draft first if you need a copy. Code will stay idle.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('Cancel'),
          ),
          primary('Import', () => Navigator.pop(c, true)),
        ],
      ),
    );
    if (accepted != true || !active) return;
    final raw = await f.readAsBytes();
    if (!active) return;
    try {
      useNotebook(jsonDecode(utf8.decode(raw)));
    } on FormatException {
      throw const ApiFailure('This notebook is not valid JSON.');
    }
    dirty.add('notebook');
  });

  Widget notebookView() {
    final metadata = notebook['metadata'];
    final pinned = metadata is Json ? metadata['lifeos_backtest'] : null;
    return ListView.builder(
      key: const PageStorageKey('careers-notebook'),
      padding: EdgeInsets.fromLTRB(wide ? 32 : 16, 20, wide ? 32 : 16, 105),
      itemCount: cells.length + 2,
      itemBuilder: (context, index) {
        if (index == 0) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              title('Python notebook', size: wide ? 31 : 25),
              _space,
              item(
                'EUR / ${spec['symbol']} · ${spec['mode']}',
                '${spec['start']} – ${spec['end']} · ${spec['lookback']} fixings · ${spec['cost']} bp',
                Icons.tune,
                () => go('Backtest'),
              ),
              if (pinned is Json &&
                  validCareerSpec(pinned) &&
                  [
                    'symbol',
                    'mode',
                    'start',
                    'end',
                    'lookback',
                    'cost',
                  ].any((k) => pinned[k] != spec[k]))
                TextButton.icon(
                  onPressed: () => changeSpec(pinned),
                  icon: const Icon(Icons.restore),
                  label: Text(
                    'Restore saved setup · EUR / ${pinned['symbol']}',
                  ),
                ),
              _space,
              row([
                primary(
                  'Run Python',
                  busy || !cells.any((cell) => cell['cell_type'] == 'code')
                      ? null
                      : runPython,
                  icon: Icons.play_arrow_rounded,
                ),
              ]),
              _space,
              label(
                'Run your current cells in an isolated session with the ECB data and backtest settings.',
              ),
              _space,
              fileTools(
                'notebook',
                extra: [
                  TextButton.icon(
                    onPressed: busy ? null : readIpynb,
                    icon: const Icon(Icons.upload_file),
                    label: const Text('Import'),
                  ),
                  TextButton.icon(
                    onPressed: () => export(
                      'Research.ipynb',
                      utf8.encode(encoded('notebook')),
                    ),
                    icon: const Icon(Icons.file_download_outlined),
                    label: const Text('Export'),
                  ),
                ],
              ),
              _section,
            ],
          );
        }
        if (index == cells.length + 1) {
          return row([
            for (final type in ['code', 'markdown'])
              OutlinedButton.icon(
                onPressed: () => redraw(() {
                  final c = _newCell(type, '');
                  if ((notebook['nbformat_minor'] ?? 0) >= 5) {
                    c['id'] = requestKey().substring(0, 10);
                  }
                  cells.add(c);
                  dirty.add('notebook');
                }),
                icon: const Icon(Icons.add),
                label: Text(type == 'code' ? 'Code cell' : 'Markdown'),
              ),
          ]);
        }
        final i = index - 1, c = cells[i];
        final source = editors.putIfAbsent(
          i,
          () => TextEditingController(text: _cellText(c['source'])),
        );
        final code = c['cell_type'] == 'code';
        return Padding(
          padding: const EdgeInsets.only(bottom: 17),
          child: box([
            Row(
              children: [
                Expanded(
                  child: label(
                    code
                        ? 'In [${c['execution_count'] ?? ' '}]   Python'
                        : 'Cell $index   ·   ${c['cell_type']}',
                    color: code ? accent : secondary,
                  ),
                ),
                IconButton(
                  tooltip: 'Move up',
                  onPressed: i == 0
                      ? null
                      : () => redraw(() {
                          cells.insert(i - 1, cells.removeAt(i));
                          final prev = editors.remove(i - 1);
                          editors.remove(i);
                          editors[i - 1] = source;
                          if (prev != null) editors[i] = prev;
                          dirty.add('notebook');
                        }),
                  icon: const Icon(Icons.arrow_upward, size: 18),
                ),
                IconButton(
                  tooltip: 'Remove cell',
                  onPressed: () => redraw(() {
                    cells.removeAt(i);
                    editors.remove(i)?.dispose();
                    final after = editors.keys.where((k) => k > i).toList()
                      ..sort();
                    for (final k in after) {
                      editors[k - 1] = editors.remove(k)!;
                    }
                    dirty.add('notebook');
                  }),
                  icon: const Icon(Icons.delete_outline, size: 18),
                ),
              ],
            ),
            TextField(
              key: ObjectKey(c),
              controller: source,
              autocorrect: false,
              enableSuggestions: false,
              minLines: 2,
              maxLines: 20,
              smartDashesType: SmartDashesType.disabled,
              smartQuotesType: SmartQuotesType.disabled,
              style: TextStyle(
                fontFamily: code ? 'monospace' : null,
                height: 1.5,
                fontSize: 14,
              ),
              decoration: const InputDecoration(border: InputBorder.none),
              onChanged: (v) {
                c['source'] = v;
                if (code) {
                  c['outputs'] = [];
                  c['execution_count'] = null;
                }
                if (!dirty.contains('notebook')) {
                  redraw(() => dirty.add('notebook'));
                }
              },
            ),
            if (code && c['outputs'] is List)
              for (final output in (c['outputs'] as List).whereType<Json>())
                if (_plain(output) != null)
                  SelectableText(
                    _plain(output)!,
                    style: TextStyle(color: accent, fontFamily: 'monospace'),
                  ),
          ]),
        );
      },
    );
  }
}
