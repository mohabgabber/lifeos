part of 'main.dart';

const _destinations = [
  ('Overview', 'Overview', Icons.home_outlined),
  ('Accounts', 'Accounts', Icons.account_balance_outlined),
  ('Activity', 'Activity', Icons.swap_horiz),
  ('More', 'More', Icons.more_horiz),
];

// Display only available apps. Favorites are private to this deployment and member.
class _Switcher extends StatefulWidget {
  const _Switcher({required this.api, required this.current});
  final LedgerApi api;
  final String current;
  @override
  State<_Switcher> createState() => _SwitcherState();
}

class _SwitcherState extends State<_Switcher> {
  String query = '';
  late final searchFocus = FocusNode(
    onKeyEvent: (_, e) => _spotlightKeys(libraryKey, e),
  );
  final libraryKey = GlobalKey<_LibraryDeskState>();
  @override
  void dispose() {
    searchFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    const pages = {
      'Overview': Icons.home_outlined,
      'Accounts': Icons.account_balance_outlined,
      'Activity': Icons.swap_horiz,
      'Markets': Icons.candlestick_chart_outlined,
      'Journal': Icons.menu_book_outlined,
      'Investments': Icons.show_chart,
      'Exchange rates': Icons.currency_exchange,
      'Budgets': Icons.pie_chart_outline,
      'Savings goals': Icons.flag_outlined,
      'Recurring': Icons.event_repeat_outlined,
      'Reports': Icons.bar_chart,
      'Household': Icons.people_outline,
      'Sharing': Icons.shield_outlined,
      'Documents': Icons.folder_outlined,
      'Finance guide': Icons.help_outline,
    };
    bool isCurrent(String id) =>
        id == _spaceName(widget.current) ||
        id == 'finance' && pages.containsKey(widget.current);
    bool matches(String s) => s.toLowerCase().contains(query);
    final links = pages.entries.where(
      (p) => matches(p.key) || matches(_t(p.key)),
    );
    void choose(String id) => Navigator.pop(context, switch (id) {
      'finance' => 'Overview',
      'settings' => 'Settings',
      _ => _appLabels[id]!,
    });
    return ValueListenableBuilder<Json>(
      valueListenable: widget.api.preferences,
      builder: (context, prefs, _) => SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (windowsClient)
                Row(
                  children: [
                    Expanded(child: Text('Switch apps', style: headline)),
                    TextButton.icon(
                      onPressed: () => Navigator.pop(context, '__home'),
                      icon: const Icon(Icons.home_outlined),
                      label: const Text('Home'),
                    ),
                    IconButton(
                      tooltip: 'Mini apps',
                      icon: const Icon(Icons.picture_in_picture_alt_outlined),
                      onPressed: () => Navigator.pop(context, '__mini'),
                    ),
                    const CloseButton(),
                  ],
                )
              else
                Row(
                  children: [
                    Expanded(child: Text(_t('Switch apps'), style: headline)),
                    IconButton(
                      tooltip: _t('Home'),
                      icon: const Icon(Icons.home_rounded),
                      onPressed: () => Navigator.pop(context, '__home'),
                    ),
                  ],
                ),
              gap(),
              TextField(
                autofocus: windowsClient,
                focusNode: searchFocus,
                onChanged: (s) =>
                    setState(() => query = s.trim().toLowerCase()),
                textInputAction: TextInputAction.go,
                onSubmitted: (v) {
                  final id = _searchChoice(widget.api.preferences.value, v);
                  if (id != null) {
                    choose(id);
                  } else {
                    libraryKey.currentState?.openFirst();
                  }
                },
                decoration: InputDecoration(
                  prefixIcon: IconButton(
                    tooltip: 'Search LifeOS',
                    icon: const Icon(Icons.search),
                    onPressed: searchFocus.requestFocus,
                  ),
                  hintText: _t('Search apps and content'),
                ),
              ),
              gap(),
              _LibraryDesk(
                key: libraryKey,
                api: widget.api,
                choose: choose,
                query: query,
              ),
              for (final pinned in [true, false])
                if (_visibleApps(prefs, query, pinned).isNotEmpty) ...[
                  gap(),
                  Text(_t(pinned ? 'Favorites' : 'All apps'), style: muted),
                  for (final id in _visibleApps(prefs, query, pinned))
                    Row(
                      children: [
                        Expanded(
                          child: _IconSurface(
                            selected: isCurrent(id),
                            child: ListTile(
                              selected: isCurrent(id),
                              selectedColor: _appColor(id),
                              contentPadding: const EdgeInsets.symmetric(
                                horizontal: 14,
                                vertical: 4,
                              ),
                              leading: appIcon(id, size: 40),
                              title: Text(_t(_appLabels[id]!)),
                              subtitle: Text(_appCaption(id)),
                              onTap: () => choose(id),
                            ),
                          ),
                        ),
                        _AppStar(widget.api, id),
                      ],
                    ),
                ],
              if (query.isNotEmpty && links.isNotEmpty)
                for (final link in links)
                  tile(
                    link.value,
                    _t(link.key),
                    _t('Finance'),
                    () => Navigator.pop(context, link.key),
                  )
              else if (!_appInfo.keys.any((id) => _appMatch(id, query)))
                empty(_t('No matching apps or pages.')),
            ],
          ),
        ),
      ),
    );
  }
}
