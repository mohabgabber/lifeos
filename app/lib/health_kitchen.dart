part of 'main.dart';

// A serving is a fraction of the original immutable ingredient list. Every
// inventory operation carries the same durable ID as its private health row.
double kitchenFraction(Json recipe, double amount, {required bool weighed}) {
  final cooked = number(recipe['kitchen']?['cooked']);
  if (amount <= 0 || !amount.isFinite || (weighed && cooked <= 0)) return 0;
  return weighed ? amount / cooked : amount * number(recipe['servings']);
}

double kitchenBalance(String batch, Iterable<Json> events) {
  final seen = <String>{};
  var balance = 1.0;
  for (final e in events) {
    if (e['kitchen']?['ref'] != batch || !seen.add(e['external'])) continue;
    final n = number(e['servings']);
    switch (e['kitchen']?['kind']) {
      case 'portion':
      case 'share':
      case 'discard':
        balance -= n;
      case 'restore':
        balance += n;
    }
  }
  return balance.abs() < 1e-8 ? 0 : balance;
}

List<Json> kitchenProject(
  List<Json> inventory,
  List<Json> history,
  List<Json> pending,
) {
  final byId = <String, Json>{};
  final external = <String, String>{};
  for (final row in [...inventory, ...history]) {
    final e = row['entry'] as Json;
    if (!const [
      'pantry',
      'meal',
      'recipe',
      'water',
      'workout',
    ].contains(e['type'])) {
      continue;
    }
    final id = e['external'] as String? ?? row['id'] as String;
    byId[id] = e;
    if (row['id'] != null) external[row['id']] = id;
  }
  for (final op in pending) {
    final e = op['entry'] as Json?;
    if (op['action'] == 'save' && e != null && e['external'] != null) {
      byId[e['external']] = e;
    } else if (op['action'] == 'erase') {
      byId.remove(external[op['id']]);
    } else if (op['action'] == 'undoMeal') {
      byId.remove(op['external']);
    }
  }
  return byId.values.toList()..sort(
    (a, b) => (b['at'] ?? '').toString().compareTo((a['at'] ?? '').toString()),
  );
}

// Keep private snapshots off the UI thread for long histories. Revision
// compares row IDs and revisions, never entire recipes or media payloads.
String _encodeKitchen(Json data) => jsonEncode(data);
int _kitchenRevision(Json snapshot) => Object.hash(
  snapshot['cacheDay'],
  snapshot['profileVersion'],
  snapshot['version'],
  jsonEncode(snapshot['body']),
  Object.hashAll(
    rows(snapshot['days'])
        .map((d) => Object.hash(d['day'], jsonEncode(d['values']))),
  ),
  _kitchenRows(rows(snapshot['entries'])),
  _kitchenRows(rows(snapshot['kitchen'])),
);
int _kitchenRows(List<Json> list) => Object.hashAll(
  list.map((r) => Object.hash(r['id'], r['version'], r['changed'])),
);

final _ingredientKeys = Expando<String>();
String _foodKey(Json e) {
  final parts = rows(e['meal']);
  final p = parts.length == 1 ? parts.first : e;
  final code = e['barcode'] ?? '';
  final product = (p['id'] ?? '').toString();
  return _ingredientKeys[e] ??= sha256
      .convert(
        utf8.encode(
          kitchenValidCode(code)
              ? kitchenCanonical(code)
              : product.startsWith('off-')
              ? kitchenCanonical(product.substring(4))
              : [e['name'], p['variant'], product, p['net']]
                    .map((v) => (v ?? '').toString().trim().toLowerCase())
                    .join('|'),
        ),
      )
      .toString();
}

extension _KitchenEntries on _HealthState {
  List<Json> get kitchenData =>
      kitchenProject(rows(snapshot['kitchen']), entries, edits);

  Future<void> savePantry(
    String op,
    String name, {
    String? ref,
    double fraction = 1,
    Json extra = const {},
  }) async {
    if (!active) return;
    final now = DateTime.now().toUtc().toIso8601String();
    await submit({
      'action': 'save',
      'version': 0,
      'review': true,
      'entry': {
        ...extra,
        'type': 'pantry',
        'name': name,
        'at': now,
        'end': now,
        'zone': zone,
        'external': requestKey(),
        'source': 'manual',
        'servings': fraction,
        'kitchen': <String, dynamic>{
          ...?extra['kitchen'] as Json?,
          'kind': op,
          'ref': ?ref,
        },
      },
    });
  }

  Future<void> importKitchenRecipe() async {
    final raw = await _describeHealth(
      context,
      'Import recipe',
      'Paste a public HTTPS recipe link',
    );
    if (raw == null || !active) return;
    final uri = Uri.tryParse(raw);
    if (uri == null ||
        uri.scheme != 'https' ||
        uri.host.isEmpty ||
        uri.userInfo.isNotEmpty) {
      throw const ApiFailure('Paste a public HTTPS recipe link.');
    }
    final link = uri.removeFragment().toString();
    final recipe = await call('recipe-import', {'query': link});
    if (!mounted || !active) return;
    final ingredients = (recipe['ingredients'] as List).cast<String>();
    final yieldHint = (recipe['yield'] ?? '').toString();
    final copy = <String, dynamic>{
      'name': recipe['name'],
      'kitchen': <String, dynamic>{
        'link': link,
        'method': recipe['method'] ?? '',
      },
      'notes': [
        if (yieldHint.isNotEmpty) 'Yield · $yieldHint',
        ...ingredients,
      ].join('\n'),
    };
    // Entered values still need review. A cup is never converted to grams
    // automatically and no missing ingredient gets a zero-valued substitute.
    if (!await confirm(
          context,
          'Review imported recipe',
          '${recipe["name"]}\n\n${ingredients.length} ingredients · ${yieldHint.isEmpty ? "Check yield" : yieldHint}\n\nMatch the ingredients to foods, then confirm their amounts and the cooked yield. Original instructions and ingredients are included.',
          proceed: 'Review ingredients',
        ) ||
        !active) {
      return;
    }
    await edit('recipe', copy: copy);
  }
}

String _kUnit(Json p) => p.containsKey('ml') ? 'ml' : 'g';
String _kAmount(Json p) =>
    '${_healthValue(number(p['ml']) + number(p['grams']))} ${_kUnit(p)}';
String _foodDetail(Json food) {
  final kcal = _mealInfo(food);
  return '${_healthValue(kcal["kcal"])} kcal  ·  ${_healthValue(kcal["protein"])} g protein';
}

class _Kitchen extends StatefulWidget {
  const _Kitchen(this.h, this.values, this.today);
  final _HealthState h;
  final Json values;
  final List<Json> today;
  @override
  State<_Kitchen> createState() => _KitchenState();
}

class _KitchenState extends State<_Kitchen> {
  _HealthState get h => widget.h;
  String tab = 'Today', query = '', selected = '';
  int limit = 20, prep = 0;
  bool busy = false;
  List<Json> data = [];
  Set<String> pins = {}, stock = {};
  void refreshIndex() {
    data = h.kitchenData;
    final pinMap = <String, bool>{}, stockMap = <String, bool>{};
    for (final e in data) {
      final k = e['kitchen'];
      if (k == null || k['ref'] == null) continue;
      if (['pin', 'unpin'].contains(k['kind'])) {
        pinMap.putIfAbsent(k['ref'], () => k['kind'] == 'pin');
      }
      if (['stock', 'out'].contains(k['kind'])) {
        stockMap.putIfAbsent(k['ref'], () => k['kind'] == 'stock');
      }
    }
    pins = {
      for (final e in pinMap.entries)
        if (e.value) e.key,
    };
    stock = {
      for (final e in stockMap.entries)
        if (e.value) e.key,
    };
  }

  @override
  void initState() {
    super.initState();
    refreshIndex();
  }

  @override
  void didUpdateWidget(_Kitchen old) {
    super.didUpdateWidget(old);
    refreshIndex();
  }

  Future<void> action(Future<void> Function() job) async {
    if (busy || !mounted) return;
    setState(() => busy = true);
    try {
      await h.run(job);
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
          refreshIndex();
        });
      }
    }
  }

  Widget viewTabs() {
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Row(
        children: [
          for (final label in ['Today', 'My Foods', 'Recipes', 'Insights'])
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: ChoiceChip(
                selected: tab == label,
                label: Text(label),
                showCheckmark: false,
                onSelected: (_) => setState(() {
                  tab = label;
                  selected = '';
                  query = '';
                  limit = 20;
                }),
              ),
            ),
        ],
      ),
    );
  }

  Widget quickActions() => Wrap(
    spacing: 10,
    runSpacing: 8,
    children: [
      FilledButton.icon(
        onPressed: busy ? null : () => action(() => h.barcode()),
        icon: const Icon(Icons.qr_code_scanner),
        label: Text(windowsClient ? 'Enter barcode' : 'Scan barcode'),
      ),
      if (!windowsClient)
        TextButton(
          onPressed: busy ? null : () => action(() => h.barcode(manual: true)),
          child: const Text('Enter digits'),
        ),
      if (tab == 'Recipes') ...[
        OutlinedButton.icon(
          onPressed: busy ? null : () => action(() => h.edit('recipe')),
          icon: const Icon(Icons.add),
          label: const Text('New recipe'),
        ),
        TextButton.icon(
          onPressed: busy ? null : () => action(h.importKitchenRecipe),
          icon: const Icon(Icons.link),
          label: const Text('Import link'),
        ),
      ],
    ],
  );

  Widget today() {
    final day = h.selectedDay;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        NutritionSummary(
          widget.values,
          (type) => action(
            () => type == 'coffee'
                ? h.edit(
                    'custom',
                    copy: {'name': 'Coffee', 'unit': 'cups', 'value': 1},
                  )
                : h.edit(type),
          ),
          targets: h.currentTargets,
        ),
        h._familiarMeals(widget.values, pins: pins),
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: h._healthTile(
                'water',
                'water',
                Icons.water_drop_outlined,
                blue,
                widget.values,
                h.currentTargets,
              ),
            ),
            gapX(12),
            Expanded(
              child: h._healthTile(
                'Coffee · cups',
                'custom',
                Icons.coffee,
                amber,
                widget.values,
                h.currentTargets,
              ),
            ),
          ],
        ),
        gap(16),
        section('Meal timeline', [
          for (final op in h.edits.where(
            (op) =>
                op['entry']?['type'] == 'meal' &&
                (op['entry']?['at'] ?? '').toString().isNotEmpty &&
                _healthDate(DateTime.parse(op['entry']['at']).toLocal()) == day,
          ))
            ListTile(
              title: Text(op['entry']['name']),
              subtitle: const Text('Waiting to sync'),
              leading: const Icon(Icons.schedule),
            ),
          if (widget.today.isEmpty)
            Text('Meals and drinks you log appear here.', style: muted),
          for (final r in widget.today) h.row(r),
        ]),
        gap(12),
        suggestions(),
        gap(12),
        ExpansionTile(
          title: const Text('Meal calendar and shopping list'),
          children: [_HealthPlan(h, meals: true)],
        ),
      ],
    );
  }

  List<Json> get foods {
    final unique = <String, Json>{};
    for (final e in data) {
      if (e['type'] == 'meal' || e['kitchen']?['kind'] == 'product') {
        unique.putIfAbsent(_foodKey(e), () => e);
      }
    }
    for (final e in data.where((e) => e['type'] == 'recipe')) {
      for (final p in rows(e['meal'])) {
        final part = <String, dynamic>{
          'name': p['name'],
          'meal': [p],
          'servings': 1,
          'type': 'ingredient',
          'external': _foodKey(p),
        };
        unique.putIfAbsent(_foodKey(part), () => part);
      }
    }
    return unique.values.toList()..sort((a, b) {
      final x = pins.contains(_foodKey(a)), y = pins.contains(_foodKey(b));
      return x == y
          ? (a['name'] as String).compareTo(b['name'])
          : x
          ? -1
          : 1;
    });
  }

  Widget catalog(BoxConstraints box) {
    final isRecipe = tab == 'Recipes';
    final items =
        (isRecipe
                ? data.where(
                    (e) =>
                        e['type'] == 'recipe' ||
                        e['kitchen']?['kind'] == 'batch',
                  )
                : foods)
            .where(
              (e) => [
                e['name'],
                e['barcode'],
                ...rows(e['meal']).map((p) => p['name']),
              ].join(' ').toLowerCase().contains(query.toLowerCase()),
            )
            .toList();
    final current = items.where((e) => e['external'] == selected).firstOrNull;
    final wide =
        box.maxWidth >= 830 && MediaQuery.textScalerOf(context).scale(14) < 21;
    Widget line(Json e) {
      final batch = e['kitchen']?['kind'] == 'batch';
      final id = e['external'];
      final key = _foodKey(e);
      final sel = e == current;
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Card(
            margin: const EdgeInsets.only(bottom: 8),
            elevation: 0,
            color: sel ? mint.withValues(alpha: .13) : surface,
            child: ListTile(
              leading: _packArt(h.api, rows(e['meal']).first),
              title: Text(
                e['name'],
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(
                [
                  if (pins.contains(key)) 'Pinned',
                  if (stock.contains(key)) 'In stock',
                  if (batch)
                    'Prepared · ${_healthValue(math.max(0, kitchenBalance(id, data) / number(e['servings'])))} left',
                  if (e['type'] == 'recipe') 'Recipe',
                  _foodDetail(e),
                ].join(' · '),
              ),
              onTap: () => setState(() => selected = sel ? '' : id),
              trailing: Icon(
                sel
                    ? Icons.keyboard_arrow_up
                    : wide
                    ? Icons.chevron_right
                    : Icons.keyboard_arrow_down,
              ),
            ),
          ),
          if (sel && !wide) detail(e),
        ],
      );
    }

    final list = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final e in items.take(limit)) line(e),
        if (items.isEmpty)
          Text(
            query.isEmpty
                ? (isRecipe
                      ? 'Create a recipe or import a public recipe link.'
                      : 'Log a meal or save a product to get started.')
                : 'No matches',
            style: muted,
          ),
        if (limit < items.length)
          TextButton(
            onPressed: () => setState(() => limit += 20),
            child: const Text('Show more'),
          ),
      ],
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          key: ValueKey(tab),
          onChanged: (value) => setState(() {
            query = value;
            limit = 20;
          }),
          decoration: InputDecoration(
            prefixIcon: const Icon(Icons.search),
            hintText: isRecipe
                ? 'Find recipes, batches or ingredients'
                : 'Search by food, ingredient or barcode',
          ),
        ),
        gap(16),
        if (wide)
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(flex: 5, child: list),
              gapX(16),
              Expanded(
                flex: 6,
                child: current == null
                    ? section('Details', [
                        Text(
                          'Choose an item to see ingredients and adjust portions.',
                          style: muted,
                        ),
                      ])
                    : detail(current),
              ),
            ],
          )
        else
          list,
      ],
    );
  }

  Future<void> portion(Json e, {String operation = 'portion'}) async {
    final batch = e['kitchen']?['kind'] == 'batch';
    final id = e['external'] as String;
    final remaining = batch ? kitchenBalance(id, data) : 1.0;
    final cooked = number(e['kitchen']?['cooked']);
    final units = number(e['servings']);
    var weighed = false;
    var amount = batch && operation != 'restore'
        ? math.min(1.0, math.max(0.0, remaining / units))
        : 1.0;
    await privateSheet(
      context,
      switch (operation) {
        'share' => 'Share from batch',
        'discard' => 'Discard from batch',
        'restore' => 'Correct remaining stock',
        _ => 'Log a portion',
      },
      (draw) {
        final fraction = kitchenFraction(e, amount, weighed: weighed);
        return [
          Text(e['name'], style: heading),
          if (batch)
            Text(
              '${_healthValue(math.max(0, remaining) / units)} portions left',
              style: muted,
            ),
          if (operation == 'restore')
            const Text(
              'Increase the recorded stock without adding food to your diary.',
            ),
          gap(14),
          Wrap(
            spacing: 8,
            children: [
              for (final weight in [false, if (cooked > 0) true])
                ChoiceChip(
                  label: Text(weight ? 'Weighed plate' : 'Portions'),
                  selected: weighed == weight,
                  onSelected: (_) {
                    weighed = weight;
                    amount = weight ? fraction * cooked : fraction / units;
                    draw();
                  },
                ),
            ],
          ),
          if (cooked <= 0)
            Text(
              'Add a cooked yield in grams to the recipe before weighing a plate.',
              style: muted,
            ),
          gap(12),
          _KitchenAmount(
            value: amount,
            unit: weighed ? 'g' : 'portions',
            onChanged: (n) {
              amount = n;
              draw();
            },
          ),
          gap(12),
          if (operation == 'portion')
            Text(_foodDetail({...e, 'servings': fraction}), style: heading)
          else
            Text('Only the stock count changes.', style: muted),
        ];
      },
      () async {
        final fraction = kitchenFraction(e, amount, weighed: weighed);
        if (fraction <= 0 || fraction > 100000) {
          throw const ApiFailure('Choose a positive amount.');
        }
        if (batch && operation != 'restore' && fraction > remaining + 1e-8) {
          throw const ApiFailure(
            'Choose an amount within the remaining stock.',
          );
        }
        if (operation != 'portion') {
          await h.savePantry(operation, e['name'], ref: id, fraction: fraction);
        } else {
          await h._repeatServing({
            'name': e['name'],
            'meal': e['meal'],
            'servings': fraction,
            'barcode': ?e['barcode'],
            if (batch) 'kitchen': {'kind': 'portion', 'ref': id},
          });
        }
      },
    );
  }

  Widget detail(Json e) {
    final batch = e['kitchen']?['kind'] == 'batch';
    final recipe = e['type'] == 'recipe';
    final entry = h.entries
        .where((r) => r['entry']['external'] == e['external'])
        .firstOrNull;
    final id = e['external'] as String;
    final token = _foodKey(e),
        pinned = pins.contains(_foodKey(e)),
        stocked = stock.contains(_foodKey(e));
    final remaining = batch ? kitchenBalance(id, data) : 1.0;
    final size = number(e['servings']);
    final details = e['kitchen'];
    return section(e['name'], [
      Text(_foodDetail(e), style: heading),
      if (batch || recipe)
        Text(
          'Per portion · ${_healthValue(1 / size)} portions per batch${number(details?['cooked']) > 0 ? ' · ${_healthValue(number(details['cooked']) * size)} g each' : ''}',
          style: muted,
        ),
      if (batch) ...[
        gap(10),
        Text(
          '${_healthValue(math.max(0, remaining) / size)} of ${_healthValue(1 / size)} left · ${_healthDate(DateTime.parse(e['at']).toLocal())}',
          style: heading,
        ),
        gap(8),
        LinearProgressIndicator(value: remaining.clamp(0, 1), color: mint),
        if (remaining < 0)
          Text(
            'Overlapping logs exceed the batch by ${_healthValue(-remaining / size)} portions. Your entries are intact. Review your diary or correct stock.',
            style: TextStyle(color: coral),
          ),
      ],
      gap(12),
      Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          FilledButton.icon(
            onPressed: busy || remaining <= 0
                ? null
                : () => action(() => portion(e)),
            icon: const Icon(Icons.add),
            label: const Text('Log a portion'),
          ),
          if (recipe)
            OutlinedButton.icon(
              onPressed: busy
                  ? null
                  : () => action(() async {
                      if (!await confirm(
                            context,
                            'Prepare a batch?',
                            'Add ${_healthValue(1 / size)} portions to your leftovers. The saved recipe and diary stay unchanged.',
                            proceed: 'Prepare',
                          ) ||
                          !mounted) {
                        return;
                      }
                      await h.savePantry(
                        'batch',
                        e['name'],
                        extra: {'meal': e['meal'], 'kitchen': ?e['kitchen']},
                        fraction: size,
                      );
                    }),
              icon: const Icon(Icons.kitchen_outlined),
              label: const Text('Prepare batch'),
            ),
          if (batch)
            for (final pair in [
              ('share', 'Share'),
              ('discard', 'Discard'),
              ('restore', 'Correct stock'),
            ])
              TextButton(
                onPressed: busy
                    ? null
                    : () => action(() => portion(e, operation: pair.$1)),
                child: Text(pair.$2),
              )
          else ...[
            if (!recipe)
              TextButton.icon(
                onPressed: busy
                    ? null
                    : () => action(
                        () => h.savePantry(
                          stocked ? 'out' : 'stock',
                          e['name'],
                          ref: token,
                        ),
                      ),
                icon: Icon(
                  stocked ? Icons.check_box : Icons.check_box_outline_blank,
                ),
                label: const Text('In stock'),
              ),
            TextButton.icon(
              onPressed: busy
                  ? null
                  : () => action(
                      () => h.savePantry(
                        pinned ? 'unpin' : 'pin',
                        e['name'],
                        ref: token,
                      ),
                    ),
              icon: Icon(pinned ? Icons.push_pin : Icons.push_pin_outlined),
              label: Text(pinned ? 'Unpin' : 'Pin'),
            ),
            if (!recipe)
              TextButton(
                onPressed: busy
                    ? null
                    : () => action(() => h.edit('meal', copy: e)),
                child: const Text('Adjust and log'),
              ),
          ],
        ],
      ),
      gap(16),
      Text(batch || recipe ? 'Full recipe' : 'Ingredients', style: heading),
      for (final p in rows(e['meal']))
        ListTile(
          contentPadding: EdgeInsets.zero,
          leading: _packArt(h.api, p),
          title: Text(p['name']),
          subtitle: Text(
            '${_kAmount(p)} · ${_healthValue(number(p['kcal']) * (number(p['grams']) + number(p['ml'])) / 100)} kcal\n${p['source']}',
          ),
        ),
      if ((details?['method'] ?? '').toString().isNotEmpty)
        SelectableText(details['method']),
      if ((details?['link'] ?? '').toString().isNotEmpty)
        SelectableText(details['link'], style: muted),
      if (recipe && entry != null) h.row(entry),
      if (batch)
        for (final movement in data.where((m) => m['kitchen']?['ref'] == id))
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${_healthLabel(movement['kitchen']['kind'])} · ${_healthValue(number(movement['servings']) / size)} portions',
            ),
            subtitle: Text(
              DateFormat.yMMMd().add_jm().format(
                DateTime.parse(movement['at']).toLocal(),
              ),
            ),
          ),
    ]);
  }

  Widget suggestions() {
    final diet = (h.currentProfile['diet'] ?? '').toString();
    final training = number(widget.values['exercise']) > 0;
    final options = kitchenSuggestions(
      data,
      h.currentTargets,
      widget.values,
      diet,
      stock,
      prep,
      training,
    );
    return section('What should I eat next?', [
      if (h.currentTargets.containsKey('kcal') ||
          h.currentTargets.containsKey('protein'))
        Text(
          [
            for (final metric in ['kcal', 'protein'])
              if (number(h.currentTargets[metric]) > 0)
                '${_healthValue(math.max(0, number(h.currentTargets[metric]) - number(widget.values[metric])))} ${metric == "kcal" ? "kcal" : "g protein"} left',
          ].join(" · "),
          style: heading,
        ),
      Text(
        'Based on logged food and saved recipes. Missing entries affect estimates.',
        style: muted,
      ),
      gap(10),
      Wrap(
        spacing: 8,
        children: [
          for (final n in [0, 15, 30, 60])
            ChoiceChip(
              label: Text(n == 0 ? 'Any time' : '$n min'),
              selected: n == prep,
              onSelected: (_) => setState(() => prep = n),
            ),
        ],
      ),
      if (diet.isNotEmpty)
        Text(
          'Using your saved food preferences. Check every label for allergens and traces.',
          style: muted,
        ),
      if (options.isEmpty)
        Text(
          'Save a recipe with ingredients and preparation time to see suitable options.',
          style: muted,
        ),
      for (final option in options)
        _KitchenSuggestion(
          key: ValueKey(option['external']),
          entry: option,
          diet: diet,
          stock: stock,
          training: training,
          h: h,
          remaining:
              number(h.currentTargets['kcal']) - number(widget.values['kcal']),
        ),
    ]);
  }

  Widget insights() {
    final end = DateTime.parse(h.selectedDay);
    final days = rows(h.snapshot['days']).reversed
        .take(7)
        .toList()
        .reversed
        .toList();
    final diary = data.where((e) {
      if (e['type'] != 'meal') return false;
      final t = DateTime.tryParse(e['at'] ?? '')?.toLocal();
      return t != null &&
          !t.isBefore(_dyDay(end, -6)) &&
          t.isBefore(_dyDay(end, 1));
    }).toList();
    final total = diary.fold(0, (n, e) => n + rows(e['meal']).length);
    final logged = diary
        .map((e) => _healthDate(DateTime.parse(e['at']).toLocal()))
        .toSet()
        .length;
    final variety = diary
        .expand((e) => rows(e['meal']).map(_foodKey))
        .toSet()
        .length;
    final target = number(h.currentTargets['protein']);
    final meets = days
        .where((day) => number(day['values']['protein']) >= target)
        .length;
    final hydration = days
        .where((day) => number(day['values']['water']) > 0)
        .length;
    final caffeine = diary
        .where(
          (e) =>
              rows(e['meal'])
                  .any((p) => number(p['minerals']?['caffeine']) > 0),
        )
        .toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        section('Seven days ending ${DateFormat.MMMd().format(end)}', [
          Text(
            '$logged of 7 days with meal logs · $variety distinct foods',
            style: heading,
          ),
          gap(12),
          for (final metric in ['protein', 'water']) ...[
            Text(
              metric == 'protein'
                  ? (target > 0
                        ? 'Protein target reached on $meets days'
                        : 'Daily protein · g')
                  : 'Water logged on $hydration days · ml',
              style: muted,
            ),
            gap(8),
            Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                for (final d in days)
                  Expanded(
                    child: Builder(
                      builder: (ctx) {
                        final v = number(d['values'][metric]),
                            peak = days.fold(
                              1.0,
                              (n, x) => math.max(
                                n,
                                number(x['values'][metric]).toDouble(),
                              ),
                            );
                        return Column(
                          children: [
                            FittedBox(
                              child: Text(
                                v == 0 ? '—' : v.round().toString(),
                                style: muted,
                              ),
                            ),
                            gap(4),
                            Container(
                              height: 4 + v / peak * 54,
                              width: 15,
                              decoration: BoxDecoration(
                                color: v == 0
                                    ? edge
                                    : metric == 'protein'
                                    ? mint
                                    : blue,
                                borderRadius: BorderRadius.circular(5),
                              ),
                            ),
                          ],
                        );
                      },
                    ),
                  ),
              ],
            ),
            gap(14),
          ],
          Text('Meal timing', style: heading),
          for (final period in [
            (0, 12, 'Before noon'),
            (12, 18, 'Afternoon'),
            (18, 24, 'Evening'),
          ])
            Text(
              '${period.$3} · ${diary.where((e) {
                final hour = DateTime.parse(e['at']).toLocal().hour;
                return hour >= period.$1 && hour < period.$2;
              }).length} entries',
              style: muted,
            ),
          if (caffeine.isNotEmpty)
            Text(
              'Latest logged caffeine · ${DateFormat.MMMd().add_jm().format(DateTime.parse(caffeine.first['at']).toLocal())}',
              style: muted,
            ),
        ]),
        gap(14),
        section('Nutrient coverage', [
          Text(
            'Totals use known labels only. Missing values are unknown. A partial diary cannot establish a deficiency.',
            style: muted,
          ),
          for (final key in _extras)
            Builder(
              builder: (context) {
                var n = 0, sum = 0.0;
                for (final e in diary) {
                  for (final p in rows(e['meal'])) {
                    if (p['minerals']?[key] == null) continue;
                    n++;
                    sum +=
                        number(p['minerals'][key]) *
                        (number(p['grams']) + number(p['ml'])) *
                        number(e['servings']) /
                        100;
                  }
                }
                return ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(_healthLabel(key)),
                  subtitle: Text('$n of $total ingredients'),
                  trailing: Text(
                    n == 0
                        ? '—'
                        : '${_healthValue(sum)} ${['sugars', 'fiber'].contains(key) ? 'g' : 'mg'}',
                  ),
                );
              },
            ),
          Text('For next week', style: heading),
          gap(6),
          Text(
            logged < 5
                ? 'Start by logging a few more full days. Compare meals only when coverage is similar.'
                : target > 0 && meets < logged
                ? 'Review protein in your saved recipes and plan a higher-protein option below.'
                : 'Try a different recipe from your kitchen to vary your ingredients.',
            style: muted,
          ),
        ]),
        gap(14),
        suggestions(),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (ctx, box) => Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        viewTabs(),
        gap(12),
        quickActions(),
        gap(12),
        if (busy && ModalRoute.of(ctx)?.isCurrent == true)
          const LinearProgressIndicator(),
        if (tab == 'Today')
          today()
        else if (tab == 'Insights')
          insights()
        else
          catalog(box),
      ],
    ),
  );
}

List<Json> kitchenSuggestions(
  List<Json> data,
  Json targets,
  Json values,
  String diet,
  Set<String> stock,
  int prep,
  bool training,
) {
  final kcal = number(targets['kcal']) - number(values['kcal']);
  final protein = number(targets['protein']) - number(values['protein']);
  final ranked = <({Json entry, double score})>[];
  for (final e in data) {
    if (e['type'] != 'recipe' || avoidsSuggestedMeal(e, diet)) continue;
    final minutes = number(e['kitchen']?['minutes']);
    if (prep > 0 && (minutes <= 0 || minutes > prep)) continue;
    final ing = rows(e['meal']);
    if (ing.isEmpty) continue;
    final info = _mealInfo(e);
    final match =
        ing.where((p) => stock.contains(_foodKey(p))).length / ing.length;
    final energyFit = kcal > 0
        ? 1 - (kcal - number(info['kcal'])).abs() / kcal
        : 0;
    final proteinFit = protein > 0
        ? math.min(1, number(info['protein']) / protein)
        : 0;
    ranked.add((
      entry: e,
      score: (energyFit + proteinFit * (training ? 1.5 : 1) + match * 2)
          .toDouble(),
    ));
  }
  ranked.sort((a, b) => b.score.compareTo(a.score));
  return ranked.take(3).map((v) => v.entry).toList();
}

class _KitchenSuggestion extends StatefulWidget {
  const _KitchenSuggestion({
    super.key,
    required this.entry,
    required this.h,
    required this.diet,
    required this.stock,
    required this.training,
    required this.remaining,
  });
  final Json entry;
  final _HealthState h;
  final String diet;
  final Set<String> stock;
  final bool training;
  final num remaining;
  @override
  State<_KitchenSuggestion> createState() => _KitchenSuggestionState();
}

class _KitchenSuggestionState extends State<_KitchenSuggestion> {
  late List<Json> parts = rows(widget.entry['meal']).toList();
  @override
  void didUpdateWidget(_KitchenSuggestion old) {
    super.didUpdateWidget(old);
    if (old.entry['at'] != widget.entry['at'] ||
        old.diet != widget.diet ||
        jsonEncode(old.entry['meal']) != jsonEncode(widget.entry['meal'])) {
      parts = rows(widget.entry['meal']).toList();
    }
  }

  Future<void> swap(int i) async {
    final old = parts[i];
    final term = await _describeHealth(
      context,
      'Replace ${old['name']}',
      'Enter a food or ingredient',
    );
    if (term == null || !mounted || !widget.h.active) return;
    final result = await widget.h.call('foods', {'query': term});
    if (!mounted || !widget.h.active) return;
    final choices = rows(result['foods'])
        .where(
          (p) =>
              _kUnit(old) == _kUnit(p) &&
              !avoidsSuggestedMeal({
                'name': p['name'],
                'meal': [p],
              }, widget.diet),
        )
        .toList();
    final next = await showAppSheet<Json>(
      context: context,
      builder: (c) => ListView(
        shrinkWrap: true,
        children: [
          if (choices.isEmpty)
            const ListTile(
              title: Text('No compatible matches with the same unit.'),
            ),
          for (final choice in choices)
            ListTile(
              title: Text(choice['name']),
              subtitle: Text(choice['source']),
              onTap: () => Navigator.pop(c, choice),
            ),
        ],
      ),
    );
    if (next != null && mounted) {
      setState(
        () => parts[i] = {
          ...next,
          'grams': old['grams'],
          if (old['ml'] != null) 'ml': old['ml'],
        },
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final e = widget.entry;
    final active = <String, dynamic>{...e, 'meal': parts};
    final unknown = parts
        .where((p) => !widget.stock.contains(_foodKey(p)))
        .map((p) => p['name'])
        .toList();
    final method = e['kitchen']?['method'] ?? '';
    final minutes = number(e['kitchen']?['minutes']);
    return ExpansionTile(
      tilePadding: EdgeInsets.zero,
      title: Text(e['name']),
      subtitle: Text(_foodDetail(active)),
      children: [
        Text(
          [
            if (minutes > 0) '${minutes.round()} min',
            if (widget.remaining > 0)
              number(_mealInfo(active)['kcal']) <= widget.remaining
                  ? 'Fits remaining logged energy target'
                  : 'Above remaining logged energy target',
            if (widget.training) 'Training day · protein considered',
            unknown.isEmpty
                ? 'All ingredients in stock'
                : 'Check ${unknown.join(", ")}',
          ].join(' · '),
          style: muted,
        ),
        if (widget.diet.isNotEmpty)
          const Text(
            'Check all ingredients and trace warnings before using a recipe.',
          ),
        for (int i = 0; i < parts.length; i++)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(parts[i]['name']),
            subtitle: Text(_kAmount(parts[i])),
            trailing: IconButton(
              tooltip: 'Swap ingredient',
              icon: const Icon(Icons.swap_horiz),
              onPressed: () => widget.h.run(() => swap(i)),
            ),
          ),
        if (method.toString().trim().isNotEmpty)
          Text(method)
        else
          const Text('Add preparation steps to the saved recipe.'),
        TextButton(
          onPressed: () =>
              widget.h.run(() => widget.h.edit('meal', copy: active)),
          child: const Text('Review and log'),
        ),
      ],
    );
  }
}

class _ImportedIngredients extends StatefulWidget {
  const _ImportedIngredients(this.draft, this.draw);
  final _MealDraft draft;
  final VoidCallback draw;
  @override
  State<_ImportedIngredients> createState() => _ImportedIngredientsState();
}

class _ImportedIngredientsState extends State<_ImportedIngredients> {
  final done = <int>{};
  bool busy = false;
  Future<void> match(int index, String line) async {
    final d = widget.draft;
    final measure = mealTerms(line).firstOrNull;
    final term = await _describeHealth(
      context,
      'Find ingredient',
      line,
      preset: measure?.query ?? line,
    );
    if (term == null || !mounted || !d.live) return;
    setState(() => busy = true);
    try {
      final result = await d.h.call('foods', {'query': term});
      if (!mounted || !d.live) return;
      final choices = rows(result['foods']);
      final choice = await showAppSheet<Json>(
        context: context,
        builder: (ctx) => ListView(
          shrinkWrap: true,
          children: [
            ListTile(
              title: Text(line),
              subtitle: const Text(
                'Choose the correct raw or cooked food, then check the quantity.',
              ),
            ),
            if (choices.isEmpty)
              const Text(
                'No matches. Search again or add a custom ingredient.',
              ),
            for (final food in choices)
              ListTile(
                title: Text(food['name']),
                subtitle: Text('${food['source']} · ${_kAmount(food)}'),
                onTap: () => Navigator.pop(ctx, food),
              ),
          ],
        ),
      );
      if (!mounted || !d.live || choice == null) return;
      final unit = choice.containsKey('ml') ? 'ml' : 'grams';
      final qty = measure?.unit == unit ? measure?.amount : null;
      d.parts.add({...choice, unit: qty ?? ''});
      d.reviewed = false;
      done.add(index);
      widget.draw();
    } catch (e) {
      if (mounted) notice(context, reason(e));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final lines = widget.draft.d['notes'].toString().split('\n');
    return ExpansionTile(
      initiallyExpanded: widget.draft.parts.isEmpty,
      title: const Text('Original ingredients'),
      children: [
        for (int i = 0; i < lines.length; i++)
          ListTile(
            title: Text(lines[i]),
            trailing: lines[i].startsWith('Yield ·')
                ? null
                : Icon(done.contains(i) ? Icons.check : Icons.add),
            onTap: busy || done.contains(i) || lines[i].startsWith('Yield ·')
                ? null
                : () => match(i, lines[i]),
          ),
      ],
    );
  }
}
