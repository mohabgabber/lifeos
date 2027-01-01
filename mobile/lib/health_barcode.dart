part of 'main.dart';

bool kitchenValidCode(String value) {
  if (!const [8, 12, 13, 14].contains(value.length) ||
      !RegExp(r'^\d+$').hasMatch(value)) {
    return false;
  }
  int sum = 0;
  for (var i = 0; i < value.length; i++) {
    sum += (value.codeUnitAt(value.length - i - 1) - 48) * (i.isEven ? 1 : 3);
  }
  return sum % 10 == 0;
}

// UPC-A and an EAN-13 with one leading zero describe the same product.
// GTIN-14 package codes and EAN-8 stay distinct.
String kitchenCanonical(String code) => code.length == 12 ? '0$code' : code;

Json? kitchenProduct(Iterable<Json> inventory, String code) {
  for (final entry in inventory) {
    if (entry['kitchen']?['kind'] == 'product' &&
        kitchenCanonical(entry['barcode'] ?? '') == kitchenCanonical(code) &&
        rows(entry['meal']).length == 1) {
      return Json.of(rows(entry['meal']).first);
    }
  }
  for (final e in inventory) {
    if (e['type'] == 'meal' &&
        kitchenCanonical(e['barcode'] ?? '') == kitchenCanonical(code) &&
        rows(e['meal']).length == 1) {
      final p = rows(e['meal']).first;
      if (number(p['net']) > 0 &&
          p['id'] != null &&
          p['id'].toString().startsWith('off-') &&
          kitchenCanonical(p['id'].toString().substring(4)) ==
              kitchenCanonical(code)) {
        return Json.of(p);
      }
    }
  }
  return null;
}

double _packQuantity(Json p) => number(p['net']) > 0
    ? number(p['net']).toDouble()
    : (number(p['grams']) + number(p['ml'])).toDouble();

String _foodUnits(Json p) => p.containsKey('ml') ? 'ml' : 'g';
const _macros = ['kcal', 'protein', 'carbs', 'fat'];
const _extras = [
  'sugars',
  'fiber',
  'caffeine',
  'sodium',
  'calcium',
  'potassium',
  'iron',
];

String _portionLabel(Json p, double quantity) {
  String val(String k, String unit) {
    final v = _macros.contains(k) ? p[k] : p['minerals']?[k];
    return v == null
        ? '—'
        : '${_healthValue(number(v) * quantity / 100)} $unit';
  }

  return "${val('kcal', 'kcal')}   ·   ${val('protein', 'g')} protein\n${val('carbs', 'g')} carbs   ·   ${val('fat', 'g')} fat\nSugar ${val('sugars', 'g')}   ·   Caffeine ${val('caffeine', 'mg')}";
}

extension _Barcode on _HealthState {
  Future<String?> _readCode(bool manual) async {
    var code = '', hint = 'Enter the printed digits including leading zeros.';
    if (!manual && nativeSupports(NativeService.camera)) {
      try {
        final found = await _healthPlatform
            .invokeMethod<String>('barcode')
            .timeout(const Duration(minutes: 2));
        if (found == null || !active) return null;
        if (kitchenValidCode(found)) return found;
        code = found;
      } on PlatformException catch (e) {
        hint = switch (e.code) {
          'permission' => 'Allow camera access for LifeOS in Android settings, or enter the printed digits.',
          'timeout' => 'No barcode detected. Try scanning again or enter the printed digits.',
          'busy' => 'Another scan is open. Finish it or enter the printed digits.',
          _ => 'Could not open the camera. Enter the printed digits.',
        };
      } catch (_) {
        hint = 'The scan did not finish. Try again or enter the printed digits.';
      }
    }
    if (!mounted || !active) return null;
    return showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (c, draw) => AlertDialog(
          title: const Text('Product barcode'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(hint, style: muted),
              gap(14),
              TextFormField(
                initialValue: code,
                autofocus: true,
                keyboardType: TextInputType.number,
                maxLength: 14,
                inputFormatters: [FilteringTextInputFormatter.digitsOnly],
                onChanged: (s) => draw(() => code = s),
                onFieldSubmitted: (s) {
                  if (kitchenValidCode(s)) Navigator.pop(c, s);
                },
                decoration: InputDecoration(
                  labelText: 'Barcode',
                  errorText: code.isNotEmpty && !kitchenValidCode(code)
                      ? 'Check the barcode digits'
                      : null,
                ),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(c),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: kitchenValidCode(code)
                  ? () => Navigator.pop(c, code)
                  : null,
              child: const Text('Find product'),
            ),
          ],
        ),
      ),
    );
  }

  Future<Json?> _correctLabel(String code, Json? existing) async {
    final form = <String, dynamic>{
      'name': existing?['name'] ?? '',
      'brand': existing?['brand'] ?? '',
      'size': existing == null ? '' : _packQuantity(existing),
      for (final key in _macros) key: existing?[key],
      for (final key in _extras) key: existing?['minerals']?[key],
      'ingredientsText': existing?['ingredientsText'],
      'allergens': existing?['allergens'],
    };
    var unit = existing == null ? 'g' : _foodUnits(existing);
    Uint8List? picture;
    String panel = '';
    bool reading = false;
    Json? result;
    await privateSheet(
      context,
      existing == null ? 'Add product' : 'Correct label',
      (refresh) => [
        Text('Barcode $code · Private to your account', style: muted),
        gap(12),
        Text(
          'Use the package label. A photo is read on your LifeOS server and is not saved.',
          style: muted,
        ),
        Wrap(
          spacing: 8,
          children: [
            for (final camera in [
              if (nativeSupports(NativeService.camera)) true,
              false,
            ])
              TextButton.icon(
                icon: Icon(
                  camera ? Icons.camera_alt_outlined : Icons.image_outlined,
                ),
                label: Text(camera ? 'Photograph label' : 'Choose label photo'),
                onPressed: reading
                    ? null
                    : () async {
                        reading = true;
                        refresh();
                        try {
                          final file = await pickFile(camera: camera);
                          if (file == null || !active) return;
                          picture = file.bytes;
                          refresh();
                          final data = await api.analyzeMeal(
                            file.bytes,
                            panel: true,
                          );
                          panel = (data['panel'] ?? '').toString().trim();
                          if (panel.isEmpty) {
                            panel = 'Use the photo to enter the values below.';
                          }
                        } catch (_) {
                          panel = 'Cannot read this label automatically. Check the package.';
                        } finally {
                          reading = false;
                          refresh();
                        }
                      },
              ),
          ],
        ),
        if (picture != null)
          Image.memory(
            picture!,
            height: 195,
            cacheHeight: 500,
            errorBuilder: (_, _, _) => const Text('Choose a JPEG or PNG'),
          ),
        if (reading) const LinearProgressIndicator(),
        if (panel.isNotEmpty)
          ExpansionTile(
            initiallyExpanded: true,
            title: const Text('Check extracted label text'),
            children: [SelectableText(panel)],
          ),
        gap(12),
        input(form, 'brand', 'Brand', optional: true),
        input(form, 'name', 'Product and exact variant'),
        Wrap(
          spacing: 8,
          children: [
            for (final u in ['g', 'ml'])
              ChoiceChip(
                label: Text(u),
                selected: u == unit,
                onSelected: (_) {
                  unit = u;
                  refresh();
                },
              ),
          ],
        ),
        gap(12),
        input(form, 'size', 'Package size · $unit', numeric: true),
        Text('Per 100 $unit', style: heading),
        gap(8),
        Text(
          'Use zero only when the label states zero. Leave unknown optional values blank.',
          style: muted,
        ),
        gap(12),
        for (final k in [..._macros, ..._extras])
          input(
            form,
            k,
            '${_healthLabel(k)}${k == "kcal" ? "" : " · ${_macros.contains(k) || k == "sugars" || k == "fiber" ? "g" : "mg"}"}',
            numeric: true,
            optional: _extras.contains(k),
          ),
        input(
          form,
          'ingredientsText',
          'Ingredients on label',
          optional: true,
          lines: 2,
        ),
        input(form, 'allergens', 'Allergens and traces', optional: true),
      ],
      () async {
        if (!active || reading) {
          throw const ApiFailure('Wait for the label to finish.');
        }
        final size = number(form['size']);
        if (size <= 0 ||
            size > 100000 ||
            [..._macros, ..._extras].any(
              (k) =>
                  number(form[k]) < 0 ||
                  number(form[k]) >
                      (k == 'kcal'
                          ? 2000
                          : _macros.contains(k)
                          ? 105
                          : 100000),
            )) {
          throw const ApiFailure('Check package size and values per 100.');
        }
        final part = <String, dynamic>{
          'name': form['name'],
          'brand': form['brand'],
          'source': 'My label · $code',
          'portion': '$size $unit',
          'net': size,
          'grams': unit == 'g' ? size : 0,
          if (unit == 'ml') 'ml': size,
          'ingredientsText': form['ingredientsText'] ?? '',
          'allergens': form['allergens'] ?? '',
          for (final k in _macros) k: number(form[k]),
          'minerals': <String, dynamic>{
            for (final k in _extras)
              if ((form[k] ?? '').toString().trim().isNotEmpty)
                k: number(form[k]),
          },
        };
        await savePantry(
          'product',
          part['name'],
          extra: {
            'meal': [part],
            'barcode': code,
          },
        );
        result = part;
      },
    );
    return result;
  }

  Future<({Json part, String code})?> _chooseProduct({
    required bool manual,
    required bool ingredient,
  }) async {
    final stamp = generation;
    final code = await _readCode(manual);
    if (!active || code == null || generation != stamp) return null;
    Json? product = kitchenProduct(kitchenData, code);
    var failure = '', busy = false;
    if (product == null) {
      try {
        product =
            (await call('product', {
                  'query': code,
                }).timeout(const Duration(seconds: 5)))['product']
                as Json?;
      } catch (_) {
        failure = 'No saved match. Reconnect to check the catalog.';
      }
    }
    if (!mounted || !active || generation != stamp) return null;
    var quantity = product == null ? 0.0 : _packQuantity(product);
    return showAppSheet<({Json part, String code})>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (c, draw) {
          final p = product;
          final size = p == null ? 0.0 : _packQuantity(p);
          final unit = p == null ? 'g' : _foodUnits(p);
          return SafeArea(
            child: ListView(
              shrinkWrap: true,
              padding: const EdgeInsets.all(20),
              children: [
                Text(code, style: muted),
                gap(10),
                if (p == null) ...[
                  Text('No exact local match', style: headline),
                  gap(12),
                  const Text(
                    'You can send just the barcode to Open Food Facts, or add the product from its label.',
                  ),
                  gap(12),
                  OutlinedButton(
                    onPressed: busy
                        ? null
                        : () async {
                            draw(() {
                              busy = true;
                              failure = '';
                            });
                            try {
                              final match = await call('product', {
                                'query': code,
                                'confirm': true,
                              });
                              product = match['product'] as Json?;
                              if (product != null) {
                                quantity = _packQuantity(product!);
                              } else {
                                failure = 'No complete, exact match. Check the package label.';
                              }
                            } catch (_) {
                              failure = 'Online lookup unavailable.';
                            }
                            if (c.mounted) draw(() => busy = false);
                          },
                    child: const Text('Check Open Food Facts'),
                  ),
                ] else ...[
                  Row(
                    children: [
                      _packArt(api, p),
                      gapX(14),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            if ((p['brand'] ?? '').toString().isNotEmpty)
                              Text(p['brand'], style: muted),
                            Text(p['name'], style: heading),
                            Text(
                              '${p["portion"]} · ${p["source"]}',
                              style: muted,
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                  gap(16),
                  Wrap(
                    spacing: 10,
                    children: [
                      for (final f in [1.0, 0.5])
                        ChoiceChip(
                          selected: quantity == size * f,
                          label: Text(f == 1 ? 'Whole pack' : 'Half pack'),
                          onSelected: (_) => draw(() => quantity = size * f),
                        ),
                    ],
                  ),
                  gap(12),
                  _KitchenAmount(
                    value: quantity,
                    unit: unit,
                    onChanged: (n) => draw(() => quantity = n),
                  ),
                  gap(14),
                  Text(
                    _portionLabel(p, quantity),
                    style: Theme.of(c).textTheme.titleMedium
                        ?.copyWith(height: 1.7),
                  ),
                  gap(8),
                  Text(
                    '— means unknown. Check the size and variant on your package.',
                    style: muted,
                  ),
                  gap(14),
                  FilledButton.icon(
                    icon: const Icon(Icons.check),
                    onPressed: busy || quantity <= 0 || quantity > 100000
                        ? null
                        : () {
                            Navigator.pop(c, (
                              code: code,
                              part: <String, dynamic>{
                                ...p,
                                'net': size,
                                unit == 'ml' ? 'ml' : 'grams': quantity,
                              },
                            ));
                          },
                    label: Text(
                      ingredient
                          ? 'Add ingredient'
                          : selectedDay == _healthDate(DateTime.now())
                          ? 'Add to today'
                          : 'Add to $selectedDay',
                    ),
                  ),
                ],
                if (busy) const LinearProgressIndicator(),
                if (failure.isNotEmpty) Text(failure, style: muted),
                TextButton(
                  onPressed: busy
                      ? null
                      : () async {
                          final next = await _correctLabel(code, p);
                          if (c.mounted && active && next != null) {
                            draw(() {
                              product = next;
                              quantity = _packQuantity(next);
                              failure = '';
                            });
                          }
                        },
                  child: Text(p == null ? 'Add from label' : 'Correct label'),
                ),
                TextButton(
                  onPressed: () => Navigator.pop(c),
                  child: const Text('Cancel'),
                ),
              ],
            ),
          );
        },
      ),
    );
  }

  Future<void> barcode({
    bool manual = false,
    void Function(Json part, String code)? add,
  }) async {
    if (scanningProduct || !active) return;
    scanningProduct = true;
    final stamp = generation;
    try {
      final selected = await _chooseProduct(
        manual: manual,
        ingredient: add != null,
      );
      if (!active || generation != stamp || selected == null) return;
      if (add != null) {
        add(selected.part, selected.code);
        return;
      }
      await _repeatServing({
        'name': selected.part['name'],
        'meal': [selected.part],
        'servings': 1,
        'barcode': selected.code,
      });
    } finally {
      scanningProduct = false;
    }
  }
}

// Preserve edits and cursor while allowing preset chips to update the field.
class _KitchenAmount extends StatefulWidget {
  const _KitchenAmount({
    required this.value,
    required this.unit,
    required this.onChanged,
  });
  final double value;
  final String unit;
  final ValueChanged<double> onChanged;
  @override
  State<_KitchenAmount> createState() => _KitchenAmountState();
}

class _KitchenAmountState extends State<_KitchenAmount> {
  late final controller = TextEditingController(
    text: _healthValue(widget.value),
  );
  @override
  void didUpdateWidget(_KitchenAmount old) {
    super.didUpdateWidget(old);
    if (number(controller.text) != widget.value) {
      controller.text = _healthValue(widget.value);
    }
  }

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => TextField(
    controller: controller,
    keyboardType: const TextInputType.numberWithOptions(decimal: true),
    inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d.,]'))],
    decoration: InputDecoration(labelText: 'Amount · ${widget.unit}'),
    onChanged: (v) =>
        widget.onChanged(number(v.replaceAll(',', '.')).toDouble()),
  );
}
