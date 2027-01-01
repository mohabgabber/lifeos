import 'dart:math' as math;

import 'api.dart';

typedef InputField = (
  String name,
  double base,
  double low,
  double high,
  String explanation,
);
typedef Calculation = (String label, double value, String formula);

/// Exercises use a private worksheet, so instructor examples never silently
/// change a committee recommendation or a saved research experiment.
class CaseBook {
  const CaseBook(this.values);
  final Json values;
  static const names = {
    'd01': 'Invoice bridge',
    'd02': 'Fleet forecast',
    'd11': 'Debt coverage',
    'd13': 'Sponsor return',
    'q14': 'Option parity',
    'q16': 'Risk budget',
  };
  static const prompts = {
    'd01': 'The job is complete in June. The crew was already paid. Change the July collection to see what happens to profit, cash and outstanding invoices.',
    'd02': 'A depot wants to invest in equipment. Change its collection assumptions and test how much cash remains before interest and financing.',
    'd11': 'A lender requires at least 1.30× debt coverage. Find the exchange rate that uses all available headroom.',
    'd13': 'A sponsor buys the whole business, with no interim cash flows. Decide how much of the return depends on the sale price.',
    'q14': 'A European call and a cash bond should settle for the same amount as a European put and a share. Reconcile the quoted prices and trading costs.',
    'q16': 'Two sleeves share a risk limit. Stress their correlation to +1, then find how much to hold in cash to respect the limit.',
  };
  static const fields = <String, Map<String, InputField>>{
    'd01': {
      'invoice': (
        'June invoice',
        120,
        0,
        1000,
        'Earned revenue. Ignore tax and assume no other costs.',
      ),
      'crew': (
        'June crew payment',
        70,
        0,
        1000,
        'Paid in cash and recognized as an expense in June.',
      ),
      'collected': (
        'July collection',
        120,
        0,
        1000,
        'Cash collected from this invoice only. Cannot exceed the invoice.',
      ),
    },
    'd02': {
      'revenue': (
        'Prior revenue',
        400,
        0,
        5000,
        'Before the growth assumption.',
      ),
      'growth': (
        'Sales growth · %',
        10,
        -100,
        100,
        'Change in revenue relative to last year.',
      ),
      'margin': (
        'EBIT margin · %',
        12,
        0,
        100,
        'Operating profit after depreciation, before interest and tax.',
      ),
      'tax': ('Cash tax · %', 25, 0, 100, 'Applies to operating profit.'),
      'da': ('Depreciation', 16, 0, 500, 'Non-cash expense included in EBIT.'),
      'capex': (
        'Equipment purchases',
        44,
        0,
        500,
        'Cash paid for new equipment.',
      ),
      'nwc0': (
        'Opening working capital',
        70,
        -500,
        500,
        'Trade receivables plus inventory less trade payables.',
      ),
      'nwc1': (
        'Closing working capital',
        88,
        -500,
        500,
        'Higher receivables absorb cash. Additional supplier credit releases it.',
      ),
    },
    'd11': {
      'cash': (
        'Cash available',
        270,
        0,
        2000,
        'Available cash flow for scheduled debt service.',
      ),
      'localService': (
        'Local debt service',
        100,
        1,
        1000,
        'Annual interest plus principal due, in EGP millions.',
      ),
      'usdService': (
        'Dollar debt service',
        2,
        .1,
        20,
        'Annual USD service, separate from the USD 18m outstanding principal.',
      ),
      'fx': (
        'EGP per USD',
        50,
        25,
        100,
        'Spot exchange rate applied to the annual dollar obligation.',
      ),
      'covenant': (
        'Required coverage',
        1.3,
        1,
        4,
        'Minimum ratio required by the facility agreement.',
      ),
    },
    'd13': {
      'entry': (
        'Purchase enterprise value',
        5040,
        3000,
        10000,
        'Cash-free, debt-free. Net debt is settled once inside the enterprise value.',
      ),
      'fees': ('Transaction costs', 60, 0, 500, 'Additional closing costs.'),
      'borrowing': (
        'New acquisition debt',
        2100,
        0,
        2900,
        'Financing used at close.',
      ),
      'exitEbitda': (
        'Exit EBITDA',
        600,
        0,
        1500,
        'Recurring operating earnings at the end of the holding period.',
      ),
      'exitMultiple': (
        'Exit multiple',
        9,
        3,
        18,
        'Enterprise value divided by EBITDA.',
      ),
      'exitDebt': (
        'Exit net debt',
        1200,
        0,
        5000,
        'Debt outstanding at sale, net of cash.',
      ),
      'years': (
        'Holding period · years',
        5,
        1,
        15,
        'Single entry and exit. No interim distributions or capital calls.',
      ),
    },
    'q14': {
      'spot': (
        'Share price',
        102,
        0,
        500,
        'Spot value of one non-dividend-paying share.',
      ),
      'strike': (
        'Strike',
        105,
        1,
        500,
        'Same currency, expiry and exercise style for both options.',
      ),
      'pv': (
        'Present value of strike',
        100,
        0,
        500,
        'Price today of a zero-coupon instrument paying the strike at expiry.',
      ),
      'call': (
        'Call midpoint',
        7,
        0,
        100,
        'Quoted call premium at the midpoint.',
      ),
      'put': ('Put midpoint', 6, 0, 100, 'Quoted put premium at the midpoint.'),
      'cost': (
        'Execution costs',
        1.2,
        0,
        50,
        'Full transaction cost per share across all trades.',
      ),
      'expiry': (
        'Share price at expiry',
        105,
        0,
        500,
        'Hypothetical price for the payoff comparison.',
      ),
    },
    'q16': {
      'weight': (
        'Sleeve A weight · %',
        50,
        0,
        100,
        'The balance goes to sleeve B before scaling.',
      ),
      'volA': (
        'A volatility · %',
        12,
        0,
        100,
        'Annualized modeled volatility of the first sleeve.',
      ),
      'volB': (
        'B volatility · %',
        16,
        0,
        100,
        'Annualized modeled volatility of the second sleeve.',
      ),
      'rho': (
        'Correlation',
        0,
        -1,
        1,
        'Correlation of the two sleeve returns under normal conditions.',
      ),
      'limit': (
        'Annual risk limit · %',
        11,
        0,
        100,
        'Binding even if both sleeves become perfectly correlated.',
      ),
    },
  };
  double value(String id, String k) {
    final (_, base, min, max, _) = fields[id]![k]!;
    final v = values[k];
    return v is num && v.isFinite ? v.clamp(min, max).toDouble() : base;
  }

  List<Calculation> results(String id) {
    double v(String k) => value(id, k);
    switch (id) {
      case 'd01':
        final inv = v('invoice'), crew = v('crew'), collected = v('collected');
        if (collected > inv) {
          throw const ApiFailure(
            'The July collection exceeds the June invoice. Reduce the amount collected.',
          );
        }
        final profit = inv - crew;
        return [
          ('June profit', profit, 'Earned revenue − crew expense'),
          ('June receivables', inv, 'June invoice outstanding at month-end'),
          (
            'June operating cash',
            profit - inv,
            'Profit − increase in receivables',
          ),
          (
            'June equity change',
            profit,
            'Retained profit, assuming no dividends',
          ),
          ('July profit', 0, 'No new revenue on collection'),
          (
            'July receivables',
            inv - collected,
            'June receivables − cash collected',
          ),
          ('July operating cash', collected, 'Profit − change in receivables'),
          (
            'Net cash movement',
            collected - crew,
            'July collection − June payment',
          ),
          (
            'Balance check',
            (collected - crew) + (inv - collected) - profit,
            'Cash movement + closing receivables − equity change. Must be zero.',
          ),
        ];
      case 'd02':
        final sales = v('revenue') * (1 + v('growth') / 100),
            ebit = sales * v('margin') / 100;
        final nopat = ebit * (1 - v('tax') / 100), wc = v('nwc1') - v('nwc0');
        final cash = nopat + v('da') - wc;
        return [
          ('Forecast revenue', sales, 'Prior sales × (1 + growth)'),
          ('Operating profit', ebit, 'Forecast revenue × EBIT margin'),
          ('Operating profit after tax', nopat, 'EBIT × (1 − tax rate)'),
          (
            'Working capital increase',
            wc,
            'Closing − opening operating working capital',
          ),
          (
            'Cash from operations',
            cash,
            'After-tax operating profit + depreciation − working capital increase',
          ),
          (
            'Free cash flow',
            cash - v('capex'),
            'Cash from operations − equipment purchases',
          ),
        ];
      case 'd11':
        final service = v('localService') + v('usdService') * v('fx');
        return [
          (
            'Annual debt service',
            service,
            'Local debt service + USD debt service × FX',
          ),
          (
            'Coverage · ×',
            v('cash') / service,
            'Cash available ÷ debt service',
          ),
          (
            'Headroom',
            v('cash') - v('covenant') * service,
            'Cash available − minimum coverage × debt service',
          ),
          (
            'Break-even FX',
            (v('cash') / v('covenant') - v('localService')) / v('usdService'),
            '(Cash ÷ covenant − local service) ÷ USD service. Below zero means no positive rate works.',
          ),
        ];
      case 'd13':
        final total = v('entry') + v('fees'), fund = total - v('borrowing');
        final exit = v('exitEbitda') * v('exitMultiple');
        final equity = math.max(0.0, exit - v('exitDebt')),
            moic = equity / fund;
        return [
          ('Uses at close', total, 'Enterprise purchase price + fees'),
          ('Sponsor equity', fund, 'Uses − acquisition debt'),
          ('Exit enterprise value', exit, 'Exit EBITDA × sale multiple'),
          (
            'Exit equity',
            equity,
            'Exit EV − net debt, floored at zero under limited liability',
          ),
          ('Cash multiple · ×', moic, 'Exit equity ÷ sponsor equity'),
          (
            'Annualized return · %',
            (math.pow(moic, 1 / v('years')) - 1) * 100,
            'Cash multiple raised to 1 ÷ years, less one',
          ),
        ];
      case 'q14':
        final s = v('expiry'), k = v('strike');
        final gap = v('call') + v('pv') - v('spot') - v('put');
        return [
          (
            'Call + bond payoff',
            math.max(s - k, 0.0) + k,
            'max(final price − strike, 0) + strike',
          ),
          (
            'Share + put payoff',
            s + math.max(k - s, 0.0),
            'Final price + max(strike − final price, 0)',
          ),
          (
            'Implied call today',
            v('spot') + v('put') - v('pv'),
            'Spot + put − present value of strike',
          ),
          ('Parity gap', gap, 'Call + bond − spot − put'),
          (
            'Gap after costs',
            gap.abs() - v('cost'),
            'Absolute gap − execution costs. Funding, settlement and borrow constraints still matter.',
          ),
        ];
      case 'q16':
        final w = v('weight') / 100, a = w * v('volA'), b = (1 - w) * v('volB');
        final stress = a + b;
        final scale = stress == 0 ? 1.0 : math.min(1.0, v('limit') / stress);
        return [
          (
            'Ordinary risk · %',
            math.sqrt(math.max(0, a * a + b * b + 2 * v('rho') * a * b)),
            'Square root of a² + b² + 2ρab, where a and b are weighted volatilities',
          ),
          (
            'Stressed risk · %',
            stress,
            'Weighted volatilities added at correlation +1',
          ),
          (
            'Sleeve A · %',
            100 * w * scale,
            'Initial weight × min(1, limit ÷ stressed risk)',
          ),
          ('Sleeve B · %', 100 * (1 - w) * scale, 'Residual weight × scale'),
          (
            'Minimum cash · %',
            100 * (1 - scale),
            'Uninvested balance after common scaling. Assumes risk-free cash.',
          ),
        ];
      default:
        throw const ApiFailure('Unknown exercise.');
    }
  }
}
