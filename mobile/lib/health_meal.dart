part of 'main.dart';

Future<String?> _describeHealth(
  BuildContext context,
  String title,
  String hint, {
  String preset = '',
}) {
  String value = preset, message = '';
  bool busy = false;
  int version = 0;
  return showDialog<String>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, draw) => AlertDialog(
        title: Text(title),
        content: SizedBox(
          width: 430,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextFormField(
                  key: ValueKey(version),
                  autofocus: true,
                  initialValue: value,
                  enabled: !busy,
                  maxLength: 300,
                  maxLines: 3,
                  decoration: InputDecoration(hintText: hint),
                  onChanged: (v) => draw(() => value = v),
                ),
                if (nativeSupports(NativeService.camera)) ...[
                  TextButton.icon(
                    icon: const Icon(Icons.mic_none),
                    label: const Text('Use voice typing'),
                    onPressed: busy
                        ? null
                        : () async {
                            draw(() {
                              busy = true;
                              message = '';
                            });
                            try {
                              final result = await device
                                  .invokeMethod<String>('spokenInput')
                                  .timeout(const Duration(seconds: 60));
                              if (result != null && ctx.mounted) {
                                value = [
                                  value,
                                  result,
                                ].where((s) => s.trim().isNotEmpty).join(' ');
                                version++;
                              }
                            } catch (_) {
                              message = 'Voice typing is unavailable. Type here instead.';
                            }
                            if (ctx.mounted) {
                              draw(() => busy = false);
                            }
                          },
                  ),
                  const Text(
                    'Uses Android speech recognition. Your device settings determine whether audio is sent online.',
                  ),
                ] else if (windowsClient)
                  const Text('Press Win + H for Windows voice typing.'),
                if (message.isNotEmpty) Text(message),
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: busy || value.trim().isEmpty || value.length > 300
                ? null
                : () => Navigator.pop(ctx, value.trim()),
            child: const Text('Review'),
          ),
        ],
      ),
    ),
  );
}

List<({String query, String unit, double? amount})> mealTerms(
  String description,
) {
  final all = <({String query, String unit, double? amount})>[];
  final measure = RegExp(
    r'(\d+(?:\.\d+)?)\s*(grams?|g|kg|ml|milliliters?|liters?|l|cups?|tbsp|tsp|tablespoons?|teaspoons?|مل|جرام|كوب)(?=\s|$)',
    caseSensitive: false,
  );
  for (final part
      in description
          .toLowerCase()
          .split(RegExp(r'[,،;+\n]|\s+and\s+|\s+و\s+'))
          .take(10)) {
    final m = measure.firstMatch(part);
    final query = part
        .replaceFirst(measure, '')
        .trim()
        .replaceFirst(RegExp(r'^of\s+'), '');
    if (query.isEmpty) {
      continue;
    }
    final (unit, factor) = switch (m?[2]) {
      'g' || 'gram' || 'grams' || 'جرام' => ('grams', 1),
      'kg' => ('grams', 1000),
      'l' || 'liter' || 'liters' => ('ml', 1000),
      'ml' || 'milliliter' || 'milliliters' || 'مل' => ('ml', 1),
      'cup' || 'cups' || 'كوب' => ('ml', 240),
      'tbsp' || 'tablespoon' || 'tablespoons' => ('ml', 15),
      'tsp' || 'teaspoon' || 'teaspoons' => ('ml', 5),
      _ => ('', 1),
    };
    all.add((
      query: query,
      unit: unit,
      amount: m == null ? null : double.parse(m[1]!) * factor,
    ));
  }
  return all;
}

Widget _packArt(LedgerApi api, Json product) {
  final id = product['id'], picture = product['picture'];
  const fallback = Icon(Icons.restaurant_outlined);
  if (id is! String || picture is! String || !id.startsWith('off-')) {
    return fallback;
  }
  return Tooltip(
    message: 'Open Food Facts contributors · CC BY-SA 3.0 · ${id.substring(4)}',
    child: SizedBox.square(
      dimension: 48,
      child: ArtView(
        api: api,
        id: 'food/$id/$picture',
        fetch: () => api.labelImage(id, picture),
        builder: (_, snap) => snap.hasData
            ? ClipRRect(
                borderRadius: BorderRadius.circular(8),
                child: Image.memory(
                  snap.data!,
                  fit: BoxFit.contain,
                  cacheWidth: 112,
                  errorBuilder: (_, _, _) => fallback,
                ),
              )
            : fallback,
      ),
    ),
  );
}

// Use the actual logged ingredient and trace snapshots. Absence of an
// allergen from an imported label never proves a product is safe.
bool avoidsSuggestedMeal(Json meal, String preferences) {
  final diet = preferences.toLowerCase().trim();
  if (diet.isEmpty) {
    return false;
  }
  final mealParts = rows(meal['meal']);
  final restricted = RegExp(
    r'allerg|intoler|celiac|coeliac|without|avoid|free|حساسي|تحسس|بدون|no |milk|egg|nut|gluten|sesame|peanut|soy|fish|shellfish|wheat|حليب|لبن|بيض|سمسم|صويا|سمك|قمح|فول سوداني',
  ).hasMatch(diet);
  if (restricted &&
      (mealParts.isEmpty ||
          mealParts.any(
            (part) => (part['ingredientsText'] ?? '').toString().trim().isEmpty,
          ))) {
    return true;
  }
  final text = [
    meal['name'],
    for (final p in mealParts) ...[
      p['name'],
      p['ingredientsText'] ?? '',
      p['allergens'] ?? '',
    ],
  ].join(' ').toLowerCase();
  final avoid = <String>{
    if (RegExp(r'vegan|vegetarian|نباتي').hasMatch(diet)) ...[
      'meat',
      'chicken',
      'beef',
      'lamb',
      'fish',
      'tuna',
      'salmon',
      'pork',
      'chicken',
      'لحم',
      'دجاج',
      'فراخ',
      'سمك',
    ],
    if (RegExp(r'milk|dairy|vegan|lactose|حليب|لبن').hasMatch(diet)) ...[
      'milk',
      'cheese',
      'cream',
      'yogurt',
      'butter',
      'whey',
      'casein',
      'لبن',
      'جبن',
      'حليب',
    ],
    if (diet.contains('vegan')) ...['egg', 'honey'],
    if (RegExp(r'soy|صويا').hasMatch(diet)) ...['soy', 'soya', 'صويا'],
    if (RegExp(r'sesame|سمسم').hasMatch(diet)) ...[
      'sesame',
      'tahini',
      'طحينة',
      'سمسم',
    ],
    if (RegExp(r'egg|بيض').hasMatch(diet)) ...['egg', 'بيض'],
    if (RegExp(r'wheat|قمح').hasMatch(diet)) ...['wheat', 'قمح'],
    if (RegExp(r'fish|سمك').hasMatch(diet)) ...[
      'fish',
      'سمك',
      'salmon',
      'tuna',
      'shrimp',
      'prawn',
      'crab',
      'shellfish',
    ],
    if (RegExp(r'gluten|celiac|coeliac').hasMatch(diet)) ...[
      'gluten',
      'rye',
      'bread',
      'wheat',
      'barley',
      'pasta',
      'خبز',
      'عيش',
    ],
    if (RegExp(r'nut|فول سوداني|مكسرات').hasMatch(diet)) ...[
      'مكسرات',
      'فول سوداني',
      'لوز',
      'فستق',
      'peanut',
      'nuts',
      'almond',
      'walnut',
      'hazelnut',
      'cashew',
      'pistachio',
    ],
    if (diet.contains('halal')) ...['pork', 'bacon', 'ham'],
    for (final s in diet.split(RegExp(r'[,،;\n]')))
      s
          .replaceFirst(RegExp(r'^(?:no |avoid |allergic to |without )'), '')
          .trim(),
  };
  return avoid.any((term) => term.length >= 3 && text.contains(term));
}

class _MealDraft {
  final _HealthState h;
  final Json d;
  _MealDraft(this.h, this.d) : parts = rows(d['meal']).toList();
  List<Json> parts;
  List<Json> found = [], suggested = [], matches = [];
  List? signature;
  Uint8List? photo;
  String query = '', error = '';
  Timer? timer;
  bool reviewed = false, live = true, scanning = false;
  int revision = 0;
  void forget() {
    photo = null;
    error = '';
    signature = null;
    matches = [];
    suggested = [];
    d.remove('signature');
    revision++;
    scanning = false;
  }

  void close() {
    live = false;
    timer?.cancel();
    forget();
  }

  List<Json> cleaned() => [
    for (final p in parts)
      {
        ...p,
        if (p.containsKey('ml')) 'ml': number(p['ml']),
        if (p['minerals'] != null)
          'minerals': {
            for (final e in (p['minerals'] as Json).entries)
              if (e.value.toString().isNotEmpty) e.key: number(e.value),
          },
        for (final k in ['grams', 'protein', 'kcal', 'carbs', 'fat'])
          k: number(p[k]),
      },
  ];
  void search(String value, VoidCallback draw) {
    query = value;
    timer?.cancel();
    final private = <String, Json>{};
    if (value.trim().length > 1) {
      for (final r in h.entries) {
        final e = r['entry'] as Json;
        for (final p in rows(e['meal'] ?? [])) {
          if (!p['name'].toString().toLowerCase().contains(
                value.toLowerCase(),
              ) &&
              e['barcode'] != value) {
            continue;
          }
          final key = '${p["name"]}/${p["portion"]}';
          private.putIfAbsent(key, () => jsonDecode(jsonEncode(p)) as Json);
          if (private.length >= 4) {
            break;
          }
        }
        if (private.length >= 4) {
          break;
        }
      }
    }
    found = private.values.toList();
    timer = Timer(const Duration(milliseconds: 280), () async {
      if (!live) {
        return;
      }
      try {
        final res = await h.call('foods', {'query': value});
        if (live && query == value) {
          found = [...private.values, ...rows(res['foods'])];
          draw();
        }
      } catch (_) {
        if (live && query == value) {
          found = private.values.toList();
          error = found.isEmpty
              ? 'Food search is offline. Enter the label manually.'
              : 'Offline · showing your saved portions.';
          draw();
        }
      }
    });
  }

  Future<void> scan(
    bool camera,
    VoidCallback draw, [
    Uint8List? dropped,
    bool localOnly = false,
  ]) async {
    if (scanning) {
      return;
    }
    forget();
    final id = revision;
    error = '';
    scanning = true;
    draw();
    try {
      final file = dropped != null
          ? (name: 'Meal photo', bytes: dropped)
          : await pickFile(camera: camera);
      if (file == null || !h.active || !live || id != revision) {
        return;
      }
      photo = file.bytes;
      draw();
      final atStart = query;
      final res = await h.api.analyzeMeal(
        file.bytes,
        optionalCloud: !localOnly,
      );
      if (!h.active || !live || id != revision) {
        return;
      }
      signature = res['signature'];
      if (query == atStart && (res['barcode'] ?? '') != '') {
        d['barcode'] = res['barcode'];
        search(res['barcode'], draw);
      }
      suggested = rows(res['candidates']);
      for (final x in h.entries) {
        final prev = x['entry'] as Json;
        final old = prev['signature'] as List?;
        if (old?.length != 64 || signature?.length != 64) {
          continue;
        }
        double delta = 0;
        for (int i = 0; i < 64; i++) {
          delta += (number(old![i]) - number(signature![i])).abs();
        }
        if (delta < .55 && matches.length < 3) {
          matches.add(prev);
        }
      }
    } catch (e) {
      if (live && id == revision) {
        error = reason(e);
      }
    } finally {
      if (live && id == revision) {
        scanning = false;
        draw();
      }
    }
  }

  Future<void> compare(bool after, bool camera, VoidCallback draw) async {
    if (scanning) {
      return;
    }
    final id = revision;
    scanning = true;
    draw();
    try {
      final file = await pickFile(camera: camera);
      if (file == null || !h.active || !live || id != revision) {
        return;
      }
      final other = await h.api.analyzeMeal(file.bytes, optionalCloud: true);
      if (!h.active || !live || id != revision) {
        return;
      }
      if (other['confidence'] != 'estimate') {
        error = 'Could not compare photos. Check amounts manually.';
        return;
      }
      final byName = {
        for (final f in rows(other['candidates']))
          f['name'].toString().trim().toLowerCase(): f,
      };
      final adjusted = <Json>[];
      var changed = 0;
      for (final item in suggested) {
        final row = byName.remove(item['name'].toString().trim().toLowerCase());
        if (row == null) {
          adjusted.add(item);
          continue;
        }
        changed++;
        final x = number(item['grams']), y = number(row['grams']);
        final grams = (after ? x - y : (x + y) / 2).round();
        if (grams > 0) {
          adjusted.add({
            ...item,
            'grams': grams,
            'source': after
                ? 'Estimated after leftovers'
                : 'Two-photo estimate',
          });
        }
      }
      if (changed > 0 && adjusted.isNotEmpty) {
        suggested = adjusted;
        error = 'Adjusted $changed matching items. Check all amounts.';
      } else {
        error = 'No matching portions to compare. Edit amounts manually.';
      }
    } catch (e) {
      error = reason(e);
    } finally {
      if (live && id == revision) {
        scanning = false;
        draw();
      }
    }
  }

  void combine() {
    if (parts.any((p) => number(p['ml']) > 0)) {
      error = 'Keep drinks separate to preserve milliliters.';
      return;
    }
    final values = _mealInfo({'meal': parts, 'servings': 1});
    final grams = number(values['grams']);
    if (grams <= 0) {
      return;
    }
    final minerals = <String, double>{};
    for (final p in parts) {
      for (final e in (p['minerals'] as Json? ?? {}).entries) {
        if (e.value.toString().isNotEmpty) {
          minerals[e.key] =
              (minerals[e.key] ?? 0) +
              number(e.value) * number(p['grams']) / grams;
        }
      }
    }
    parts = [
      {
        if (minerals.isNotEmpty) 'minerals': Json.of(minerals),
        'name': 'Combined ingredients',
        'source': 'Custom mixture',
        'grams': grams,
        for (final k in ['protein', 'carbs', 'fat', 'kcal'])
          k: number(values[k]) * 100 / grams,
      },
    ];
  }

  bool _canSize(Json f) =>
      const ['174852', '175099'].contains(f['id']) ||
      RegExp(
        r'\b(pepsi|cola|coke)\b|بيبسي|كولا',
        caseSensitive: false,
      ).hasMatch(f['name']?.toString() ?? '');
  List<Widget> widgets(VoidCallback refresh) {
    void update() {
      reviewed = false;
      refresh();
    }

    if (timer == null) {
      search('', refresh);
    }
    final meal = _mealInfo({...d, 'meal': parts});
    Future<void> add(Json f) async {
      if ((f['id'] ?? '').toString().startsWith('eg-')) {
        try {
          final response = await h.call('foods', {'id': f['id']});
          if (!live) {
            return;
          }
          parts.addAll(rows(response['ingredients']));
        } catch (e) {
          error = reason(e);
        }
      } else {
        parts.add(Json.of(f));
      }
      update();
    }

    final saved = h.entries
        .map((r) => r['entry'] as Json)
        .where(
          (v) =>
              ['recipe', 'meal'].contains(v['type']) &&
              [
                v['name'],
                v['barcode'],
              ].join(' ').toLowerCase().contains(query.toLowerCase()),
        )
        .take(6);
    return [
      Wrap(
        spacing: 6,
        children: [
          TextButton.icon(
            icon: const Icon(Icons.qr_code_scanner),
            label: Text(windowsClient ? 'Enter barcode' : 'Scan barcode'),
            onPressed: () => h.run(
              () => h.barcode(
                add: (part, code) {
                  if (!live) return;
                  if (parts.isEmpty && d['type'] == 'meal') {
                    d['barcode'] = code;
                    d['name'] = part['name'];
                  }
                  parts.add(part);
                  update();
                },
              ),
            ),
          ),
          TextButton.icon(
            icon: const Icon(Icons.edit_note_outlined),
            label: const Text('Describe meal'),
            onPressed: () async {
              final description = await _describeHealth(
                h.context,
                'Describe a meal',
                '150 g rice, 250 ml milk, baladi bread',
              );
              if (description == null || !live || !h.active) {
                return;
              }
              for (final term in mealTerms(description)) {
                try {
                  final list = rows(
                    (await h.call('foods', {'query': term.query}))['foods'],
                  );
                  if (!live || !h.active || !h.mounted) {
                    return;
                  }
                  final picked = await showAppSheet<Json>(
                    context: h.context,
                    builder: (ctx) => SafeArea(
                      child: ListView(
                        shrinkWrap: true,
                        padding: const EdgeInsets.all(16),
                        children: [
                          Text('Choose ${term.query}', style: heading),
                          if (list.isEmpty)
                            const Text(
                              'No match. Add the ingredient manually.',
                            ),
                          for (final item in list.take(10))
                            ListTile(
                              title: Text(item['name']),
                              subtitle: Text(
                                '${item["portion"]} · ${item["source"]}',
                              ),
                              onTap: () => Navigator.pop(ctx, item),
                            ),
                          TextButton(
                            onPressed: () => Navigator.pop(ctx),
                            child: const Text('Skip'),
                          ),
                        ],
                      ),
                    ),
                  );
                  if (!live || !h.active) {
                    return;
                  }
                  if (picked == null) {
                    continue;
                  }
                  final unit = number(picked['ml']) > 0 ? 'ml' : 'grams';
                  if (term.unit == unit &&
                      term.amount != null &&
                      term.amount! > 0 &&
                      !picked['id'].toString().startsWith('eg-')) {
                    picked[unit] = term.amount;
                  } else {
                    error =
                        'Confirm the serving for ${picked["name"]}. Cups and spoons measure volume, not weight.';
                  }
                  await add(picked);
                  if (!live) {
                    return;
                  }
                } catch (e) {
                  if (live) {
                    error = reason(e);
                    refresh();
                  }
                  break;
                }
              }
            },
          ),
          TextButton.icon(
            onPressed: scanning ? null : () => scan(true, refresh),
            icon: const Icon(Icons.photo_camera_outlined),
            label: const Text('Camera'),
          ),
          TextButton(
            onPressed: scanning ? null : () => scan(false, refresh),
            child: const Text('Choose photo'),
          ),
          if (photo != null || d['signature'] != null)
            TextButton(
              onPressed: () {
                forget();
                refresh();
              },
              child: const Text('Remove photo and colors'),
            ),
        ],
      ),
      Text(
        'Photos are processed in LifeOS unless you enable Cloudflare meal analysis in Health. Confirm foods and estimated portions.',
        style: muted,
      ),
      if (error != '') Text(error, style: TextStyle(color: coral)),
      if (scanning) ...[
        const LinearProgressIndicator(),
        if (photo != null)
          Text('Reading the photo… You can also search below.', style: muted),
      ],
      if (photo != null)
        Image.memory(
          photo!,
          height: 110,
          cacheHeight: 220,
          errorBuilder: (_, e, s) => const Text('Choose a JPEG or PNG.'),
        ),
      if (photo != null && !scanning && suggested.isEmpty) ...[
        if (signature != null)
          const Text('No clear match. Search by name or try the label.'),
        Wrap(
          spacing: 8,
          runSpacing: 6,
          children: [
            OutlinedButton.icon(
              onPressed: () => scan(false, refresh, photo),
              icon: const Icon(Icons.refresh),
              label: const Text('Retry photo'),
            ),
            TextButton.icon(
              onPressed: () => scan(false, refresh, photo, true),
              icon: const Icon(Icons.document_scanner_outlined),
              label: const Text('Read label only'),
            ),
          ],
        ),
      ],
      if (signature != null) ...[
        if ((d['barcode'] ?? '') != '')
          Text(
            'Scanned product · ${d["barcode"]} · Check saved products or enter its label.',
          ),
        if (suggested.isNotEmpty)
          Text(
            suggested.every((f) => _canSize(f))
                ? 'Choose the drink that matches the label. Check the size before saving.'
                : 'Check each estimate before saving.',
            style: muted,
          ),
        SwitchListTile(
          value: d['signature'] != null,
          title: const Text('Remember colors for future matches'),
          onChanged: (v) {
            if (v) {
              d['signature'] = signature;
            } else {
              d.remove('signature');
            }
            refresh();
          },
        ),
        if (suggested.isNotEmpty &&
            suggested.every(
              (p) => p['id'].toString().startsWith('estimate-'),
            )) ...[
          Text(
            '≈ ${number(_mealInfo({'meal': suggested, 'servings': 1})['kcal']).round()} kcal · With ±25% portions, ${(number(_mealInfo({'meal': suggested, 'servings': 1})['kcal']) * .75).round()}–${(number(_mealInfo({'meal': suggested, 'servings': 1})['kcal']) * 1.25).round()} kcal. Confirm preparation, oil and portion size.',
            style: muted,
          ),
          if (suggested.every((p) => p['source'] == 'Estimated from photo'))
            ExpansionTile(
              title: const Text('Refine with a second photo'),
              children: [
                for (final after in [false, true])
                  ListTile(
                    title: Text(after ? 'Subtract leftovers' : 'Second angle'),
                    trailing: Wrap(
                      children: [
                        if (nativeSupports(NativeService.camera))
                          IconButton(
                            tooltip: 'Camera',
                            icon: const Icon(Icons.camera_alt_outlined),
                            onPressed: scanning
                                ? null
                                : () => compare(after, true, refresh),
                          ),
                        IconButton(
                          tooltip: 'Choose photo',
                          icon: const Icon(Icons.photo_outlined),
                          onPressed: scanning
                              ? null
                              : () => compare(after, false, refresh),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          FilledButton(
            onPressed: scanning
                ? null
                : () {
                    parts.addAll(suggested.map((f) => Json.of(f)));
                    suggested = [];
                    update();
                  },
            child: const Text('Add whole plate to review'),
          ),
        ],
        for (final f in suggested)
          tile(
            Icons.add,
            f['name'],
            f['portion']?.toString() ?? 'Suggested · ${f['grams']} g',
            () => add(f),
          ),
      ],
      gap(12),
      TextFormField(
        key: ValueKey(d['barcode']),
        initialValue: query,
        decoration: const InputDecoration(
          labelText: 'Search food or saved barcode',
        ),
        onChanged: (v) {
          search(v, refresh);
          refresh();
        },
      ),
      ConstrainedBox(
        constraints: const BoxConstraints(maxHeight: 226),
        child: ListView(
          shrinkWrap: true,
          children: [
            for (final f in [...matches, ...saved])
              tile(
                Icons.add,
                f['name'],
                matches.contains(f) ? 'Similar colors' : 'Saved meal',
                () {
                  parts.addAll(
                    rows(f['meal']).map(
                      (p) => {
                        ...p,
                        'grams': number(p['grams']) * number(f['servings']),
                        if (number(p['ml']) > 0)
                          'ml': number(p['ml']) * number(f['servings']),
                      },
                    ),
                  );
                  update();
                },
              ),
            for (final f in found)
              ListTile(
                leading: _packArt(h.api, f),
                title: Text(f['name']),
                subtitle: Text(
                  [
                    f['portion'],
                    f['source'],
                    if (f['picture'] != null)
                      'Photo · Open Food Facts CC BY-SA 3.0',
                  ].whereType<String>().join(' · '),
                ),
                trailing: const Icon(Icons.add),
                onTap: () => add(f),
              ),
          ],
        ),
      ),
      Wrap(
        spacing: 6,
        children: [
          TextButton(
            onPressed: () {
              parts.add({
                'name': '',
                'source': 'Manual',
                'grams': 100,
                'kcal': 0,
                'protein': 0,
                'carbs': 0,
                'fat': 0,
              });
              update();
            },
            child: const Text('Manual ingredient'),
          ),
          TextButton.icon(
            icon: const Icon(Icons.local_drink_outlined),
            onPressed: () {
              parts.add({
                'name': '',
                'source': 'Manual',
                'ml': 100,
                'grams': 0,
                'kcal': 0,
                'protein': 0,
                'carbs': 0,
                'fat': 0,
              });
              update();
            },
            label: const Text('Drink in ml'),
          ),
          if (parts.length > 1)
            TextButton(
              onPressed: () {
                combine();
                update();
              },
              child: const Text('Merge ingredients'),
            ),
        ],
      ),
      for (final f in parts)
        KeyedSubtree(
          key: ObjectKey(f),
          child: Column(
            children: [
              if (f['picture'] != null)
                Align(
                  alignment: Alignment.centerLeft,
                  child: _packArt(h.api, f),
                ),
              input(f, 'name', 'Ingredient', changed: (_) => update()),
              if (number(f['net']) > 0 ||
                  RegExp(r'^(off-|label-)').hasMatch(f['id'] ?? ''))
                packageChips(f, update)
              else if (f.containsKey('ml')) ...[
                Text('Drink size', style: muted),
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final size in [250, 320, 330, 355, 500])
                      ChoiceChip(
                        label: Text('$size ml'),
                        selected: number(f['ml']) == size,
                        onSelected: (_) {
                          final i = parts.indexOf(f);
                          parts[i] = {...f, 'ml': size};
                          update();
                        },
                      ),
                  ],
                ),
              ],
              input(
                f,
                f.containsKey('ml') ? 'ml' : 'grams',
                f.containsKey('ml') ? 'Volume in ml' : 'Portion in grams',
                numeric: true,
                changed: (_) => update(),
              ),
              if (d['type'] == 'recipe') ...[
                Text(
                  'Use nutrition and weight from the same state.',
                  style: muted,
                ),
                Wrap(
                  spacing: 8,
                  children: [
                    for (final basis in ['raw', 'cooked', 'packaged'])
                      ChoiceChip(
                        label: Text(_healthLabel(basis)),
                        selected: f['basis'] == basis,
                        onSelected: (v) {
                          f['basis'] = v ? basis : '';
                          update();
                        },
                      ),
                  ],
                ),
              ],
              Text(
                _portionLabel(f, number(f['grams']) + number(f['ml'])),
                style: muted,
              ),
              ExpansionTile(
                title: Text(
                  '${f['source']} · per 100 ${f.containsKey('ml') ? "ml" : "g"}',
                ),
                children: [
                  TextButton.icon(
                    onPressed: () => fromPackage(f, update),
                    icon: const Icon(Icons.calculate_outlined),
                    label: const Text('Use a serving or package label'),
                  ),
                  input(f, 'source', 'Source', changed: (_) => update()),
                  input(
                    f,
                    'ingredientsText',
                    'Ingredients on label',
                    optional: true,
                    changed: (_) => update(),
                  ),
                  input(
                    f,
                    'allergens',
                    'Contains or may contain',
                    optional: true,
                    changed: (_) => update(),
                  ),
                  for (final k in [
                    'iron',
                    'sodium',
                    'potassium',
                    'calcium',
                    'caffeine',
                    'sugars',
                    'fiber',
                  ])
                    input(
                      f['minerals'] ??= <String, dynamic>{},
                      k,
                      k == 'sugars' || k == 'fiber'
                          ? '$k · g (optional)'
                          : '$k · mg (optional)',
                      numeric: true,
                      optional: true,
                      changed: (_) => update(),
                    ),
                  for (final k in ['kcal', 'protein', 'fat', 'carbs'])
                    input(f, k, k, numeric: true, changed: (_) => update()),
                ],
              ),
              Row(
                children: [
                  TextButton(
                    onPressed: () {
                      final unit = f.containsKey('ml') ? 'ml' : 'grams';
                      final half = number(f[unit]) / 2;
                      final i = parts.indexOf(f);
                      parts.replaceRange(i, i + 1, [
                        {...f, unit: half},
                        {...f, unit: half},
                      ]);
                      update();
                    },
                    child: const Text('Split'),
                  ),
                  TextButton(
                    onPressed: () {
                      parts.remove(f);
                      update();
                    },
                    child: const Text('Remove'),
                  ),
                ],
              ),
            ],
          ),
        ),
      if (d['type'] == 'recipe') ...[
        input(
          d['kitchen'],
          'cooked',
          'Cooked yield · edible grams',
          optional: true,
          numeric: true,
          changed: (_) => update(),
        ),
        input(
          d['kitchen'],
          'minutes',
          'Preparation time · minutes',
          optional: true,
          numeric: true,
          changed: (_) => update(),
        ),
        input(
          d['kitchen'],
          'method',
          'Preparation steps',
          optional: true,
          lines: 4,
          changed: (_) => update(),
        ),
        input(
          d['kitchen'],
          'link',
          'Source link',
          optional: true,
          changed: (_) => update(),
        ),
        Text(
          'Whole recipe · ${_healthValue(_mealInfo({'meal': parts, 'servings': 1})['kcal'])} kcal',
          style: heading,
        ),
        gap(10),
      ],
      if (d['type'] == 'recipe')
        TextFormField(
          initialValue: number(d['servings']) > 0
              ? (1 / number(d['servings'])).toStringAsFixed(2)
              : '1',
          decoration: const InputDecoration(
            labelText: 'Recipe yield · total portions',
          ),
          keyboardType: const TextInputType.numberWithOptions(decimal: true),
          validator: (v) => number(v) > 0 && number(v) <= 10000
              ? null
              : 'Enter a positive number of portions.',
          onChanged: (v) {
            d['servings'] = number(v) > 0 ? 1 / number(v) : 0;
            update();
          },
        )
      else
        input(
          d,
          'servings',
          'Portion multiplier · e.g. 0.5 or 2',
          numeric: true,
          changed: (_) => update(),
        ),
      input(d, 'barcode', 'Barcode', optional: true),
      Text(
        [
          '${_healthValue(meal['kcal'])} kcal',
          if (number(meal['grams']) > 0) '${_healthValue(meal['grams'])} g',
          if (number(meal['ml']) > 0) '${_healthValue(meal['ml'])} ml',
        ].join(' · '),
        style: heading,
      ),
      Text(
        '${_healthValue(meal['protein'])} g protein · ${_healthValue(meal['carbs'])} g carbs · ${_healthValue(meal['fat'])} g fat',
        style: muted,
      ),
      CheckboxListTile(
        value: reviewed,
        title: const Text('I reviewed these ingredients and portions'),
        onChanged: (v) {
          reviewed = v == true;
          refresh();
        },
      ),
    ];
  }

  Future<void> fromPackage(Json food, VoidCallback update) async {
    final liquid = food.containsKey('ml');
    final unit = liquid ? 'ml' : 'g';
    final Json label = {
      'servings': 1,
      if (number(food['net']) > 0) 'size': food['net'],
    };
    bool serving = true;
    String? warning;
    const macros = ['kcal', 'protein', 'fat', 'carbs'];
    const trace = [
      'sugars',
      'iron',
      'sodium',
      'potassium',
      'calcium',
      'caffeine',
    ];
    final result = await showDialog<Json>(
      context: h.context,
      builder: (context) => StatefulBuilder(
        builder: (context, set) => AlertDialog(
          title: const Text('Read the label'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                SegmentedButton<bool>(
                  segments: const [
                    ButtonSegment(value: true, label: Text('Per serving')),
                    ButtonSegment(value: false, label: Text('Per pack')),
                  ],
                  selected: {serving},
                  onSelectionChanged: (v) => set(() {
                    serving = v.first;
                    warning = null;
                  }),
                ),
                const SizedBox(height: 12),
                input(label, 'size', 'Whole package ($unit)', numeric: true),
                input(
                  label,
                  'servings',
                  'Servings in this package',
                  numeric: true,
                ),
                for (final key in macros)
                  input(
                    label,
                    key,
                    key == 'kcal' ? 'Calories (kcal)' : '$key (g)',
                    numeric: true,
                  ),
                for (final key in trace)
                  input(
                    label,
                    key,
                    key == 'sugars' ? 'Sugar (g)' : '$key (mg)',
                    numeric: true,
                    optional: true,
                  ),
                if (warning != null) Text(warning!),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final count = number(label['servings']),
                    net = number(label['size']);
                final factor = (serving ? count : 1) * 100 / net;
                if (net <= 0 ||
                    net > 100000 ||
                    count <= 0 ||
                    !factor.isFinite ||
                    macros.any(
                      (k) =>
                          label[k] == null ||
                          label[k].toString().trim().isEmpty ||
                          number(label[k]) < 0 ||
                          number(label[k]) * factor >
                              (k == 'kcal' ? 2000 : 105),
                    ) ||
                    trace.any(
                      (k) =>
                          number(label[k]) < 0 ||
                          number(label[k]) * factor > 100000,
                    )) {
                  set(
                    () => warning = 'Check the pack size, serving count and nutrients. Enter 0 for printed zero values.',
                  );
                  return;
                }
                Navigator.pop(context, <String, dynamic>{
                  ...food,
                  'net': net,
                  'portion':
                      '${_healthValue(net)} $unit · ${_healthValue(count)} servings',
                  'source': serving ? 'Label per serving' : 'Label per package',
                  (liquid ? 'ml' : 'grams'): serving ? net / count : net,
                  for (final k in macros) k: number(label[k]) * factor,
                  'minerals': <String, dynamic>{
                    for (final k in trace)
                      if (label[k] != null &&
                          label[k].toString().trim().isNotEmpty)
                        k: number(label[k]) * factor,
                  },
                });
              },
              child: const Text('Use amounts'),
            ),
          ],
        ),
      ),
    );
    if (result == null || !live || !h.mounted || !parts.contains(food)) {
      return;
    }
    parts[parts.indexOf(food)] = result;
    update();
  }

  Widget packageChips(Json f, VoidCallback update) {
    final size = RegExp(
      r'^(\d+(?:[.,]\d+)?)\s*(ml|cl|l|kg|g)\b',
      caseSensitive: false,
    ).firstMatch(f['portion'] ?? '');
    if (size == null) {
      return const SizedBox.shrink();
    }
    final amount =
        double.parse(size[1]!.replaceAll(',', '.')) *
        (const {'kg': 1000, 'l': 1000, 'cl': 10}[size[2]!.toLowerCase()] ?? 1);
    final k = f.containsKey('ml') ? 'ml' : 'grams';
    return Wrap(
      spacing: 8,
      runSpacing: 4,
      children: [
        for (final portion in [(0.5, 'Half'), (1.0, 'One'), (2.0, 'Two')])
          ChoiceChip(
            selected: number(f[k]) == amount * portion.$1,
            label: Text(
              '${portion.$2} · ${_healthValue(amount * portion.$1)} ${k == 'ml' ? 'ml' : 'g'}',
            ),
            onSelected: (_) {
              parts[parts.indexOf(f)] = {...f, k: amount * portion.$1};
              update();
            },
          ),
      ],
    );
  }
}
