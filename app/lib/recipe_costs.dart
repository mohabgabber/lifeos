part of 'main.dart';

List<Json> _recipeLinks(Json options) {
  try {
    final values = jsonDecode(options['purchases'] ?? '[]');
    if (values is List) {
      return values
          .whereType<Json>()
          .where((v) => v['ref'] is String && v['percent'] is int)
          .toList();
    }
  } on Object {
    /* Missing links can be replaced in the editor. */
  }
  return [];
}

class _PurchasePicker extends StatefulWidget {
  const _PurchasePicker(this.api, this.links, this.servings);
  final LedgerApi api;
  final List<Json> links;
  final int servings;
  @override
  State<_PurchasePicker> createState() => _PurchaseState();
}

class _PurchaseState extends State<_PurchasePicker>
    with WidgetsBindingObserver {
  late List<Json> links = widget.links;
  late final LedgerApi client = widget.api;
  final query = TextEditingController(), secret = TextEditingController();
  bool busy = false, password = false, unlocked = false, closed = false;
  String error = '';
  Json? result;
  Timer? expiry;
  String t(String en, String ar) => _arabic ? ar : en;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(load());
  }

  void relock() {
    if (!unlocked) return;
    unlocked = false;
    unawaited(
      client.post('v1/security/lock', {}).then<void>((_) {}).catchError((_) {}),
    );
  }

  void close([bool keep = false]) {
    if (closed) return;
    closed = true;
    relock();
    if (mounted && ModalRoute.of(context)?.isCurrent == true) {
      Navigator.pop(context, keep ? links : null);
    } else if (mounted) {
      setState(() {
        result = null;
      });
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.hidden ||
        state == AppLifecycleState.paused) {
      close();
    }
  }

  @override
  void dispose() {
    closed = true;
    expiry?.cancel();
    relock();
    WidgetsBinding.instance.removeObserver(this);
    query.dispose();
    secret.dispose();
    super.dispose();
  }

  Future<void> load({List<Json>? next, bool unlock = false}) async {
    if (busy || closed) return;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      if (unlock) {
        final code = secret.text;
        secret.clear();
        if (code.isEmpty) {
          throw const ApiFailure('Enter your Finance PIN or password.');
        }
        await client.post('v1/security/unlock', {
          if (password) 'currentPassword': code else 'pin': code,
        });
        unlocked = true;
        if (!mounted || closed) {
          relock();
          return;
        }
      }
      final response = await client.post('v1/daily/purchases', {
        'links': next ?? links,
        'search': query.text.trim(),
        'servings': widget.servings,
      });
      if (!mounted || closed) return;
      result = response;
      if (response['locked'] == true) {
        password = response['needsPassword'] == true;
        return;
      }
      expiry?.cancel();
      expiry = Timer(
        DateTime.parse(response['expires']).difference(DateTime.now()),
        () => close(),
      );
      if (next != null) {
        links = next;
      }
    } catch (e) {
      if (!mounted || closed) return;
      if (!unlock) {
        result = null;
      }
      error = reason(e);
    } finally {
      if (mounted && !closed) {
        setState(() {
          busy = false;
        });
      }
    }
  }

  Widget purchase(Json p, bool chosen) {
    final info = '${p['amount']} ${p['currency']} · ${p['date']}';
    final ref = p['ref'];
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(p['title']),
      subtitle: Text(info),
      onTap: chosen || busy || links.length >= 16
          ? null
          : () => load(
              next: [
                ...links,
                {'ref': ref, 'percent': 100},
              ],
            ),
      trailing: chosen
          ? Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                DropdownButton<int>(
                  value: links.firstWhere((l) => l['ref'] == ref)['percent'],
                  menuMaxHeight: 320,
                  items: [
                    for (int i = 1; i <= 100; i++)
                      DropdownMenuItem(value: i, child: Text('$i%')),
                  ],
                  onChanged: busy
                      ? null
                      : (p) {
                          if (p != null) {
                            unawaited(
                              load(
                                next: [
                                  for (final link in links)
                                    if (link['ref'] == ref)
                                      {...link, 'percent': p}
                                    else
                                      link,
                                ],
                              ),
                            );
                          }
                        },
                ),
                IconButton(
                  tooltip: t('Unlink', 'إلغاء الربط'),
                  icon: const Icon(Icons.link_off),
                  onPressed: busy
                      ? null
                      : () => load(
                          next: links.where((l) => l['ref'] != ref).toList(),
                        ),
                ),
              ],
            )
          : const Icon(Icons.add),
    );
  }

  @override
  Widget build(BuildContext context) {
    final totals = (result?['totals'] as Json?) ?? {};
    final selected = rows(result?['selected'] ?? []);
    final options = rows(result?['choices'] ?? []);
    return ListView(
      shrinkWrap: true,
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 18),
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                t('Personal purchases', 'المشتريات الشخصية'),
                style: headline,
              ),
            ),
            IconButton(
              tooltip: t('Close', 'إغلاق'),
              icon: const Icon(Icons.close),
              onPressed: () => Navigator.pop(context),
            ),
          ],
        ),
        if (closed)
          Text(t('Reopen to view prices.', 'أعد فتح النافذة لعرض الأسعار.'))
        else ...[
          Text(
            t(
              'Select the share used in the recipe. Saving links never logs a meal.',
              'اختر نسبة كل عملية مستخدمة في الوصفة. لن يتم تسجيل وجبة تلقائياً.',
            ),
            style: muted,
          ),
          gap(),
          if (error.isNotEmpty) Text(error, style: TextStyle(color: coral)),
          if (busy) const LinearProgressIndicator(),
          if (result?['locked'] == true) ...[
            TextField(
              controller: secret,
              obscureText: true,
              enableSuggestions: false,
              autocorrect: false,
              keyboardType: password
                  ? TextInputType.text
                  : TextInputType.number,
              onSubmitted: (_) => load(unlock: true),
              decoration: InputDecoration(
                labelText: password
                    ? t('Current password', 'كلمة المرور')
                    : t('Finance PIN', 'رمز المالية'),
              ),
            ),
            gap(),
            actionButton(
              t('Unlock Finance', 'فتح المالية'),
              Icons.lock_open,
              busy ? null : () => load(unlock: true),
            ),
            if (result?['needsPassword'] != true)
              TextButton(
                onPressed: () {
                  secret.clear();
                  setState(() => password = !password);
                },
                child: Text(
                  password
                      ? t('Use PIN', 'استخدام الرمز')
                      : t('Use password', 'استخدام كلمة المرور'),
                ),
              ),
          ] else ...[
            for (final e in totals.entries)
              Text(
                '${e.value['total']} ${e.key} · ${e.value['perServing']} ${e.key} ${t('per serving', 'لكل حصة')}',
                style: labelStyle,
              ),
            if (number(result?['missing']) > 0)
              TextButton(
                onPressed: busy
                    ? null
                    : () => load(
                        next: links
                            .where(
                              (l) => selected.any((x) => x['ref'] == l['ref']),
                            )
                            .toList(),
                      ),
                child: Text(
                  t(
                    'Remove missing purchases excluded from total',
                    'إزالة المشتريات غير المتاحة المستبعدة من الإجمالي',
                  ),
                ),
              ),
            for (final p in selected) purchase(p, true),
            if (result != null)
              actionButton(
                t('Use links', 'استخدام الروابط'),
                Icons.check,
                busy ? null : () => close(true),
              ),
            gap(),
            TextField(
              controller: query,
              autocorrect: false,
              enableSuggestions: false,
              maxLength: 90,
              textInputAction: TextInputAction.search,
              onSubmitted: (_) => load(),
              decoration: InputDecoration(
                labelText: t('Search expenses', 'بحث في المصروفات'),
                suffixIcon: IconButton(
                  icon: const Icon(Icons.search),
                  onPressed: busy ? null : () => load(),
                ),
              ),
            ),
            if (!busy && result != null && options.isEmpty)
              Text(
                t('No more matching expenses.', 'لا توجد مصروفات أخرى.'),
                style: muted,
              ),
            for (final p in options) purchase(p, false),
          ],
        ],
      ],
    );
  }
}

extension _RecipeCosts on _DailyState {
  List<Widget> recipeControls(
    Json fields,
    Json settings,
    VoidCallback refresh,
  ) {
    final links = _recipeLinks(settings);
    void update(List<Json> next) {
      settings['purchases'] = next.isEmpty ? '' : jsonEncode(next);
      if (next.isEmpty) {
        settings['mealIdea'] = 'no';
      }
      refresh();
    }

    return [
      OutlinedButton.icon(
        onPressed: () async {
          final n = number(fields['servings']);
          if (n < 0 || n > 10000 || n != n.toInt()) {
            message('Use a whole serving count.');
            return;
          }
          final next = await showAppSheet<List<Json>>(
            context: context,
            builder: (_) => _PurchasePicker(api, links, n == 0 ? 1 : n.toInt()),
          );
          if (next != null && active) {
            update(next);
          }
        },
        icon: const Icon(Icons.link),
        label: Text(
          [
            t('Estimate from Finance', 'حساب التكلفة من المالية'),
            if (links.isNotEmpty) '· ${links.length}',
          ].join(' '),
        ),
      ),
      if (links.isNotEmpty) ...[
        TextButton.icon(
          onPressed: () => update([]),
          icon: const Icon(Icons.link_off),
          label: Text(t('Unlink all', 'إلغاء الربط')),
        ),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            t(
              'Suggest this recipe in Quick meals',
              'اقترح هذه الوصفة في الوجبات السريعة',
            ),
          ),
          value: settings['mealIdea'] == 'yes',
          onChanged: (v) {
            settings['mealIdea'] = v ? 'yes' : 'no';
            refresh();
          },
        ),
      ],
      gap(),
    ];
  }
}
