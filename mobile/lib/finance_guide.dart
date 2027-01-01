part of 'main.dart';

extension _FinanceGuide on _DashboardState {
  Widget _guideLink(IconData icon, String title, String text) => Material(
    type: MaterialType.transparency,
    child: ListTile(
      contentPadding: EdgeInsets.zero,
      leading: Icon(icon, color: mint),
      title: Text(_t(title)),
      subtitle: Text(_t(text)),
      trailing: const Icon(Icons.chevron_right),
      onTap: () => navigate(title),
    ),
  );
  List<Widget> helpPage() => [
    section(_t('Record money'), [
      _guideLink(
        Icons.account_balance_wallet_outlined,
        'Accounts',
        'Add the opening balance and currency before recording a payment.',
      ),
      _guideLink(
        Icons.menu_book_outlined,
        'Journal',
        'Post a transfer or split an expense. To correct a posting, reverse it and enter the replacement.',
      ),
      _guideLink(
        Icons.swap_horiz,
        'Activity',
        'Check whether a payment appears here before retrying after a lost connection.',
      ),
      _guideLink(
        Icons.folder_outlined,
        'Documents',
        'Upload a receipt, check its totals and attach it to a journal entry.',
      ),
    ]),
    section(_t('Plan ahead'), [
      _guideLink(
        Icons.pie_chart_outline,
        'Budgets',
        'Choose a month and set a category limit. Review what remains and how unused amounts carry over.',
      ),
      _guideLink(
        Icons.calendar_month,
        'Recurring',
        'Choose the next payment to skip it once or change the amount for future dates.',
      ),
      _guideLink(
        Icons.flag_outlined,
        'Savings goals',
        'Set a target and track how much you still need to save.',
      ),
    ]),
    section(_t('Review your records'), [
      _guideLink(
        Icons.bar_chart,
        'Reports',
        'Choose a date range and account to compare income with spending.',
      ),
      _guideLink(
        Icons.candlestick_chart_outlined,
        'Markets',
        'Look up a price without recording a purchase. Check the quote date before using it.',
      ),
      _guideLink(
        Icons.currency_exchange,
        'Exchange rates',
        'Check conversion rates when a total is missing or an account uses another currency.',
      ),
    ]),
    section(_t('Sharing and visibility'), [
      _guideLink(
        Icons.shield_outlined,
        'Sharing',
        'Review which balances and records other household members can see.',
      ),
      _guideLink(
        Icons.people_outline,
        'Household',
        'See members and shared records. Manage invitations and permissions from LifeOS settings.',
      ),
    ]),
  ];
}
