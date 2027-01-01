part of 'main.dart';

const _receiptCosts = {
  'subtotal': 'Subtotal',
  'discount': 'Discount',
  'tax': 'Tax',
  'tip': 'Tip',
  'total': 'Printed total',
};

bool _isPdf(Upload upload) =>
    upload.bytes.length >= 5 &&
    ascii.decode(upload.bytes.sublist(0, 5), allowInvalid: true) == '%PDF-';

// The device only renders a small preview. The archived file is unchanged.
// Percentages use the post-rotation image so camera resolution is irrelevant.
class _ScanAdjustment extends StatefulWidget {
  const _ScanAdjustment(this.image);
  final ui.Image image;
  @override
  State<_ScanAdjustment> createState() => _ScanAdjustmentState();
}

class _ScanAdjustmentState extends State<_ScanAdjustment> {
  int turns = 0;
  double tilt = 0;
  RangeValues x = const RangeValues(0, 100), y = const RangeValues(0, 100);

  @override
  void dispose() {
    widget.image.dispose();
    super.dispose();
  }

  void rotate(int direction) => setState(() {
    turns = (turns + direction) % 4;
    final oldX = x;
    x = direction > 0 ? RangeValues(100 - y.end, 100 - y.start) : y;
    y = direction > 0 ? oldX : RangeValues(100 - oldX.end, 100 - oldX.start);
  });

  Widget preview() {
    final image = widget.image;
    final ratio = turns.isEven
        ? image.width / image.height
        : image.height / image.width;
    final source = RotatedBox(
      quarterTurns: turns,
      child: RawImage(image: image, fit: BoxFit.fill),
    );
    return Center(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: math.min(340, MediaQuery.sizeOf(context).height * .36),
        ),
        child: AspectRatio(
          aspectRatio: ratio,
          child: LayoutBuilder(
            builder: (context, bounds) {
              final w = bounds.maxWidth, h = bounds.maxHeight;
              final crop = Rect.fromLTRB(
                w * x.start / 100,
                h * y.start / 100,
                w * x.end / 100,
                h * y.end / 100,
              );
              return Stack(
                fit: StackFit.expand,
                children: [
                  Opacity(opacity: .27, child: source),
                  Positioned.fromRect(
                    rect: crop,
                    child: DecoratedBox(
                      position: DecorationPosition.foreground,
                      decoration: BoxDecoration(
                        border: Border.all(color: mint, width: 2),
                      ),
                      child: ClipRect(
                        child: ColoredBox(
                          color: Colors.white,
                          child: Transform.rotate(
                            angle: tilt * math.pi / 180,
                            child: ClipRect(
                              child: Stack(
                                children: [
                                  Positioned(
                                    left: -crop.left,
                                    top: -crop.top,
                                    width: w,
                                    height: h,
                                    child: source,
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }

  Widget cropControl(
    String label,
    RangeValues v,
    ValueChanged<RangeValues> changed,
  ) => Column(
    children: [
      pair(label, '${v.start.round()}–${v.end.round()}%'),
      RangeSlider(
        values: v,
        max: 100,
        divisions: 100,
        semanticFormatterCallback: (value) => '${value.round()} percent',
        onChanged: (next) {
          if (next.end - next.start >= 5) {
            setState(() => changed(next));
          }
        },
      ),
    ],
  );

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Adjust receipt')),
    body: SafeArea(
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 640),
          child: ListView(
            padding: const EdgeInsets.all(16),
            children: [
              preview(),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceEvenly,
                children: [
                  IconButton(
                    onPressed: () => rotate(-1),
                    tooltip: 'Rotate left',
                    icon: const Icon(Icons.rotate_left),
                  ),
                  TextButton(
                    onPressed: () => setState(() {
                      turns = 0;
                      tilt = 0;
                      x = y = const RangeValues(0, 100);
                    }),
                    child: const Text('Reset'),
                  ),
                  IconButton(
                    onPressed: () => rotate(1),
                    tooltip: 'Rotate right',
                    icon: const Icon(Icons.rotate_right),
                  ),
                ],
              ),
              cropControl('Left and right', x, (value) => x = value),
              cropControl('Top and bottom', y, (value) => y = value),
              pair('Straighten', '${tilt.toStringAsFixed(1)}°'),
              Slider(
                value: tilt,
                min: -15,
                max: 15,
                divisions: 60,
                semanticFormatterCallback: (v) =>
                    '${v.toStringAsFixed(1)} degrees',
                onChanged: (v) => setState(() => tilt = v),
              ),
              Text(
                'Only the selected area is read. Your household server keeps the original image.',
                style: muted,
              ),
              gap(),
              actionButton(
                'Read receipt',
                Icons.document_scanner_outlined,
                () => Navigator.pop(context, <String, String>{
                  'rotate': '${turns * 90}',
                  'straighten': tilt.toStringAsFixed(1),
                  'crop': jsonEncode({
                    'x': x.start.round(),
                    'y': y.start.round(),
                    'width': (x.end - x.start).round(),
                    'height': (y.end - y.start).round(),
                  }),
                }),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

void verifyDocument(Upload upload, Json document) {
  if (document['sha256'] != null &&
      document['sha256'] != sha256.convert(upload.bytes).toString()) {
    throw const ApiFailure(
      'The saved file did not match the selected file. Check Documents before retrying.',
    );
  }
}

class _ReceiptSum {
  _ReceiptSum(Json form) {
    final items = rows(form['items']);
    final subtotal = _Amount.parse(form['subtotal']);
    final printed = _Amount.parse(form['total']);
    if (items.isNotEmpty) {
      lines = items.fold<_Amount>(
        _Amount.zero,
        (sum, line) => sum + _amount(line['amount']),
      );
      if (subtotal != null && !(subtotal - lines!).isZero) {
        warnings.add('Item amounts do not add up to the subtotal.');
      }
    }
    final base = subtotal ?? lines;
    if (base != null) {
      expected =
          base -
          _amount(form['discount']) +
          _amount(form['tax']) +
          _amount(form['tip']);
      if (printed != null && !(expected! - printed).isZero) {
        warnings.add('The calculated and printed totals differ.');
      }
    }
  }
  _Amount? lines, expected;
  final warnings = <String>[];
}

extension _Receipts on _DashboardState {
  Future<Map<String, String>?> scanOptions(
    Upload upload,
    bool scan,
    bool Function() current,
  ) async {
    if (upload.bytes.length > 10 * 1024 * 1024) {
      throw const ApiFailure('Use a document up to 10 MiB.');
    }
    if (!scan || _isPdf(upload)) {
      return {};
    }
    final codec = await ui.instantiateImageCodec(
      upload.bytes,
      targetWidth: 1000,
      allowUpscaling: false,
    );
    late ui.Image image;
    try {
      image = (await codec.getNextFrame()).image;
    } finally {
      codec.dispose();
    }
    if (!mounted || !current() || ModalRoute.isCurrentOf(context) != true) {
      image.dispose();
      return null;
    }
    return Navigator.push<Map<String, String>>(
      context,
      MaterialPageRoute(builder: (_) => _ScanAdjustment(image)),
    );
  }

  List<Widget> receiptSummary(Json review) {
    final code = review['currency'] ?? currency;
    return [
      gap(),
      Text('Reviewed receipt', style: heading),
      if ((review['merchant'] ?? '') != '')
        pair(_t('Merchant'), review['merchant']),
      if ((review['category'] ?? '') != '')
        pair('Category', review['category']),
      if ((review['date'] ?? '') != '')
        pair(_t('Date'), humanDay(review['date'])),
      for (final item in rows(review['items']))
        pair(item['name'], money(item['amount'], code)),
      for (final entry in _receiptCosts.entries)
        if ((review[entry.key] ?? '') != '')
          pair(entry.value, money(review[entry.key], code)),
      if (review['mismatch'] == true)
        Text(
          'Saved with a difference in the totals.',
          style: TextStyle(color: amber),
        ),
      gap(),
    ];
  }

  Future<void> replaceDocument(Json document) async {
    if (!sessionActive || !owns(document) || masked) {
      return;
    }
    final current = scopeGuard();
    final sharedFile = records.any(
      (r) => r['documentId'] == document['id'] && r['visibility'] != 'private',
    );
    final approved = await confirm(
      context,
      'Replace ${document['name']}?',
      sharedFile
          ? 'This file is shared. Everyone with access will see the replacement. The previous file and review remain in its history.'
          : 'The previous file and review remain in its history. Linked entries will use the new document.',
      proceed: 'Choose file',
    );
    if (!approved || !current()) {
      return;
    }
    await run(() async {
      final file = await pickFile();
      if (file == null || !current()) {
        return;
      }
      final result = await api.upload(
        "documents/${document['id']}/replace",
        file,
        {
          'revision': "${document['revision']}",
          'sha256': document['sha256'],
          if (sharedFile) 'confirmShared': '1',
        },
      );
      if (!current()) {
        return;
      }
      verifyDocument(file, result['document']);
      await reload();
      if (mounted && current()) {
        notice(context, 'Document replaced.');
      }
    });
  }

  Future<void> reviewReceipt(
    Json document,
    Json raw, {
    bool duplicate = false,
    bool openDraft = false,
    Upload? file,
  }) async {
    if (!sessionActive || !owns(document) || masked) {
      return;
    }
    final current = scopeGuard();
    final codes = options(widget.currencies);
    final guess = raw['currency'] ?? '';
    final read = raw['confidence'] as String? ?? 'unavailable';
    final warnings = (raw['warnings'] as List? ?? []).cast<String>();
    final incomplete = (raw['missing'] as List? ?? []).cast<String>();
    final detected = (raw['merchant'] ?? '').toString().trim();
    final aliasKey =
        'receipt-merchants-${sha256.convert(utf8.encode(jsonEncode([api.origin, me['id']])))}';
    final fingerprint = sha256
        .convert(
          utf8.encode(detected.toLowerCase().replaceAll(RegExp(r'\s+'), ' ')),
        )
        .toString();
    final aliases = <String, String>{};
    final canLearn = !shared && detected.isNotEmpty && openDraft;
    if (canLearn) {
      try {
        final local = await LedgerApi.storage.read(key: aliasKey);
        if (local != null) {
          aliases.addAll(Map<String, String>.from(jsonDecode(local)));
        }
      } catch (_) {}
      if (!current() || masked) {
        return;
      }
    }
    final corrected = aliases[fingerprint] ?? detected;
    bool remember = false;
    final draft = <String, dynamic>{
      'merchant': corrected,
      'category': raw['category'] ?? '',
      'date': raw['date'] ?? '',
      'currency': codes.containsKey(guess) ? guess : currency,
      'items': [for (final item in rows(raw['items'])) Json.of(item)],
      for (final key in _receiptCosts.keys)
        key: raw[key] ?? (key == 'total' ? raw['amount'] : null) ?? '',
    };
    late Json reviewed;
    final saved = await edit(
      'Review receipt',
      draft,
      (context, f, rebuild) {
        final code = f['currency'] as String;
        final items = rows(f['items']);
        final totals = _ReceiptSum(f);
        String? costError(String v) => _amount(v).negative
            ? 'Use zero or more'
            : _amountError(v, code, signed: true);
        return [
          section(document['name'], [
            if (file != null && !_isPdf(file)) ...[
              SizedBox(
                height: 200,
                child: InteractiveViewer(
                  maxScale: 6,
                  child: Image.memory(
                    file.bytes,
                    cacheWidth: 1000,
                    fit: BoxFit.contain,
                  ),
                ),
              ),
              gap(),
            ],
            if (file != null) ...[
              pair(
                'Scan confidence',
                titleCase(read),
                color: read == 'high' ? mint : amber,
              ),
              Text(
                'Based on field completeness and whether the totals agree. Check every value against the original.',
                style: muted,
              ),
            ],
            if (duplicate || raw['duplicate'] == true)
              Text(
                duplicate
                    ? 'This file matches a saved document.'
                    : 'Possible duplicate amount within two days of this date.',
                style: TextStyle(color: amber),
              ),
            if (incomplete.isNotEmpty)
              Text(
                "Missing · ${incomplete.join(', ')}",
                style: TextStyle(color: amber),
              ),
            for (final msg in warnings)
              Text(msg, style: TextStyle(color: amber)),
            if ((raw['text'] ?? '') != '')
              Material(
                type: MaterialType.transparency,
                child: ExpansionTile(
                  tilePadding: EdgeInsets.zero,
                  title: const Text('Recognized text'),
                  children: [SelectableText(raw['text'])],
                ),
              ),
          ]),
          section(_t('Purchase'), [
            input(
              f,
              'merchant',
              'Merchant',
              optional: true,
              check: _categoryError,
            ),
            if (canLearn) ...[
              if (corrected != detected)
                Text(
                  'Read “$detected”. Using your earlier correction.',
                  style: muted,
                ),
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text(
                  'Remember this merchant correction on this device',
                ),
                value: remember,
                onChanged: (v) {
                  remember = v == true;
                  rebuild();
                },
              ),
              if (aliases.isNotEmpty)
                TextButton(
                  onPressed: () async {
                    if (!await confirm(
                      context,
                      'Forget merchant corrections?',
                      'Clear saved receipt names for this account on this device.',
                      proceed: 'Forget',
                    )) {
                      return;
                    }
                    if (!current() || !context.mounted) {
                      return;
                    }
                    try {
                      await LedgerApi.storage.delete(key: aliasKey);
                      if (current() && context.mounted) {
                        aliases.clear();
                        remember = false;
                        rebuild();
                      }
                    } catch (_) {
                      if (context.mounted) {
                        notice(
                          context,
                          'Could not clear saved names. Try again.',
                        );
                      }
                    }
                  },
                  child: const Text('Forget saved corrections'),
                ),
            ],
            input(
              f,
              'category',
              'Category (optional)',
              optional: true,
              check: _categoryError,
            ),
            dateInput(context, f, 'date', 'Date', rebuild, optional: true),
            pick(f, 'currency', 'Currency', codes, (_) => rebuild()),
            if (!codes.containsKey(guess))
              Text(
                'Check the currency. Your household currency is selected by default.',
                style: muted,
              ),
          ]),
          Text('Item lines', style: heading),
          gap(),
          for (final (i, item) in items.indexed)
            KeyedSubtree(
              key: ObjectKey(item),
              child: section(
                'Item ${i + 1}',
                [
                  input(
                    item,
                    'name',
                    'Item name',
                    check: (s) => s.runes.length > 160
                        ? 'Use up to 160 characters'
                        : null,
                  ),
                  input(
                    item,
                    'amount',
                    'Line total · $code',
                    numeric: true,
                    check: (v) => _amountError(v, code),
                    changed: (_) => rebuild(),
                  ),
                ],
                right: IconButton(
                  tooltip: 'Remove item ${i + 1}',
                  icon: const Icon(Icons.close),
                  onPressed: () {
                    items.removeAt(i);
                    rebuild();
                  },
                ),
              ),
            ),
          if (items.length < 200)
            OutlinedButton.icon(
              icon: const Icon(Icons.add),
              label: const Text('Add item'),
              onPressed: () {
                items.add(<String, dynamic>{});
                rebuild();
              },
            ),
          gap(),
          section('Check totals', [
            if (totals.lines != null) pair('Items', money(totals.lines, code)),
            for (final entry in _receiptCosts.entries)
              input(
                f,
                entry.key,
                '${entry.value} · $code',
                numeric: true,
                optional: entry.key != 'total',
                check: entry.key == 'total'
                    ? (v) => _amountError(v, code)
                    : costError,
                changed: (_) => rebuild(),
              ),
            if (totals.expected != null)
              pair('Calculated total', money(totals.expected, code)),
            for (final warning in totals.warnings)
              Text(warning, style: TextStyle(color: amber)),
            Text(
              'Saving the review does not change your balance.',
              style: muted,
            ),
          ]),
        ];
      },
      (f) async {
        final issues = _ReceiptSum(f).warnings;
        if (issues.isNotEmpty &&
            !await confirm(
              context,
              'Keep the printed total?',
              issues.join('\n'),
              proceed: 'Keep total',
            )) {
          throw const ApiFailure('Check the receipt before saving.');
        }
        if (!current()) {
          return;
        }
        final response = await api.request(
          "documents/${document['id']}/review",
          method: 'PUT',
          body: {
            ...f,
            'revision': document['revision'],
            'sha256': document['sha256'],
            if (issues.isNotEmpty) 'confirmMismatch': true,
          },
        );
        if (current()) {
          reviewed = response['review'];
          if (canLearn && remember) {
            final value = (reviewed['merchant'] ?? '').toString().trim();
            aliases.remove(fingerprint);
            if (value.isNotEmpty && value != detected) {
              aliases[fingerprint] = value;
            }
            while (aliases.length > 100) {
              aliases.remove(aliases.keys.first);
            }
            try {
              await LedgerApi.storage.write(
                key: aliasKey,
                value: jsonEncode(aliases),
              );
            } catch (_) {
              if (current() && mounted) {
                notice(
                  context,
                  'Receipt saved. Could not remember the correction.',
                );
              }
            }
          }
        }
      },
      button: 'Save review',
    );
    if (!saved || !mounted || !current()) {
      return;
    }
    if (openDraft) {
      final post = await confirm(
        context,
        'Create an expense?',
        "${reviewed['merchant']} · ${money(reviewed['total'], reviewed['currency'])}\nReview the account and category before posting.",
        proceed: 'Continue',
      );
      if (current() && post) {
        await useReceipt(document, reviewed);
      }
    } else {
      notice(context, 'Receipt review saved.');
    }
  }
}
