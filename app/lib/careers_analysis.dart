import 'dart:collection';
import 'dart:math' as math;

import 'api.dart';

/// Values are EGP millions unless the row specifies another unit. The target
/// is a fictional business. Historical prices are kept in a separate model.
class MeridianModel {
  MeridianModel(this.inputs);
  final Json inputs;
  static const fields = <String, (String, double, double, double, String)>{
    'fx': (
      'EGP per USD',
      50,
      25,
      100,
      'Closing translation rate. A larger number means a weaker pound.',
    ),
    'exposure': (
      'USD debt · USD m',
      18,
      0,
      50,
      'Dollar principal exposed to FX translation. Keep the local debt and cash separate.',
    ),
    'insurance': (
      'Insurance gain',
      0,
      0,
      80,
      'Remove the non-recurring gain from reported EBITDA.',
    ),
    'rent': (
      'Annual rent uplift',
      0,
      0,
      50,
      'Normalize rent to market. A recurring expense affects the multiple.',
    ),
    'multiple': (
      'EV / EBITDA',
      10,
      3,
      18,
      'Apply to sustainable annual EBITDA, before any buyer-specific benefit.',
    ),
    'maintenance': (
      'Catch-up investment',
      0,
      0,
      150,
      'One-time price deduction. Exclude it if already modeled in cash flow.',
    ),
    'stake': (
      'Acquired stake · %',
      100,
      51,
      100,
      'Share of total equity purchased. Assumes equal economic rights and no premium.',
    ),
    'growth': (
      'Revenue growth · %',
      5,
      -10,
      25,
      'Nominal annual revenue growth in the standalone forecast.',
    ),
    'wacc': (
      'Discount rate · %',
      16,
      8,
      40,
      'Nominal cost of capital in EGP. Must exceed long-run growth.',
    ),
    'terminal': (
      'Terminal growth · %',
      3,
      0,
      7,
      'Long-run nominal growth from year six.',
    ),
    'tax': (
      'Cash tax rate · %',
      25,
      0,
      50,
      'Applies to operating income and net operating synergies.',
    ),
    'synergy': (
      'Gross synergies',
      90,
      0,
      200,
      'Annual benefit before tax and execution losses.',
    ),
    'leakage': (
      'Annual leakage',
      30,
      0,
      150,
      'Recurring costs required to realize the gross savings.',
    ),
    'integration': (
      'Integration cost',
      80,
      0,
      300,
      'One-time investment paid at close.',
    ),
  };
  double operator [](String key) {
    final (_, base, min, max, _) = fields[key]!;
    final raw = inputs[key];
    return raw is num && raw.isFinite ? raw.clamp(min, max).toDouble() : base;
  }

  double get ebitda => 540 - this['insurance'] - this['rent'];
  double get enterprise => ebitda * this['multiple'];
  double debtAt(double fx) => fx * this['exposure'] + 190 - 200;
  double get netDebt => debtAt(this['fx']);
  double bidAt(double fx) => enterprise - debtAt(fx) - this['maintenance'];
  double get bid => bidAt(this['fx']);
  double get price => bid * this['stake'] / 100;

  /// Full-equity purchase. Only the protected share pays the 1% premium
  /// on principal valued at the base rate of 50 EGP/USD.
  double fxCost(double protectedShare) {
    final covered = protectedShare.clamp(0, 100) / 100;
    return this['exposure'] * (10 * (1 - covered) + .5 * covered);
  }

  double get synergyPV =>
      (this['synergy'] - this['leakage']) *
          (1 - this['tax'] / 100) /
          (this['wacc'] / 100) -
      this['integration'];
  List<Json> get forecasts {
    var sales = 3600.0;
    return List.generate(5, (i) {
      final prior = sales;
      sales *= 1 + this['growth'] / 100;
      final e = sales * ebitda / 3600;
      final da = sales * .04;
      final capex = sales * .05;
      final wc = (sales - prior) * .12;
      final nopat = (e - da) * (1 - this['tax'] / 100);
      final flow = nopat + da - capex - wc;
      return {
        'Revenue': sales,
        'EBITDA': e,
        'D&A': da,
        'NOPAT': nopat,
        'Capex': capex,
        'Δ working capital': wc,
        'Free cash flow': flow,
        'Present value': flow / math.pow(1 + this['wacc'] / 100, i + 1),
      };
    });
  }

  double? get terminalPV {
    final g = this['terminal'] / 100, w = this['wacc'] / 100;
    if (w <= g) return null;
    final sales = forecasts.last['Revenue'] as double;
    final normalized =
        sales *
            (1 + g) *
            ((ebitda / 3600 - .04) * (1 - this['tax'] / 100) + .04 - .05) -
        sales * g * .12;
    return normalized / (w - g) / math.pow(1 + w, 5);
  }

  double? get dcf => terminalPV == null
      ? null
      : forecasts.fold<double>(
          terminalPV!,
          (sum, f) => sum + f['Present value'],
        );
}

/// Full-equity vote in EGP millions. A positive number means value retained by
/// the buyer. A declined offer has no cash flows, including the hedge premium.
class MeridianOutcome {
  MeridianOutcome(Json entry)
    : model = MeridianModel(Json.of(entry['model'])),
      protectedShare = (entry['protectedShare'] as num).toDouble(),
      payment = (entry['payment'] as num).toDouble(),
      acquired = entry['decision'] == 'buy';
  final MeridianModel model;
  final double payment, protectedShare;
  final bool acquired;
  double get standalone => model.dcf! - model.debtAt(50) - model['maintenance'];
  double get shock => model['exposure'] * 10 * (1 - protectedShare / 100);
  double get fee => model['exposure'] * 0.5 * protectedShare / 100;
  double get hypothetical =>
      standalone + model.synergyPV - payment - shock - fee;
  double get retained => acquired ? hypothetical : 0;
  Map<String, double> get components => {
    'DCF equity': acquired ? standalone : 0,
    'Synergy PV': acquired ? model.synergyPV : 0,
    'Cash paid': acquired ? -payment : 0,
    'FX movement': acquired ? -shock : 0,
    'Hedge cost': acquired ? -fee : 0,
    'Buyer value': retained,
  };
}

class CareerTrade {
  const CareerTrade(
    this.date,
    this.action,
    this.signal,
    this.price,
    this.cost,
    this.wealth,
  );
  final String date, action, signal;
  final double price, cost, wealth;
}

bool validCareerSpec(Json v) {
  final lookback = v['lookback'],
      cost = v['cost'],
      start = v['start'],
      end = v['end'];
  return lookback is int &&
      lookback >= 2 &&
      lookback <= 500 &&
      cost is num &&
      cost.isFinite &&
      cost >= 0 &&
      cost <= 500 &&
      start is String &&
      end is String &&
      DateTime.tryParse(start) != null &&
      DateTime.tryParse(end) != null &&
      start.compareTo(end) < 0 &&
      const {'trend', 'hold', 'breakout', 'revert'}.contains(v['mode']) &&
      const {
        'USD',
        'GBP',
        'AUD',
        'JPY',
        'CHF',
        'CAD',
        'SEK',
      }.contains(v['symbol']);
}

class CareerBacktest {
  CareerBacktest(List<Json> data, Json config) {
    final field = config['symbol'] == 'USD' ? 'value' : config['symbol'];
    final start = config['start'] as String, end = config['end'] as String;
    final lookback = (config['lookback'] as num).toInt();
    final fee = (config['cost'] as num) / 10000;
    final mode = config['mode'];
    if (lookback < 2 ||
        lookback > 500 ||
        !const {'trend', 'revert', 'hold', 'breakout'}.contains(mode) ||
        !fee.isFinite ||
        fee < 0 ||
        fee > .05 ||
        start.compareTo(end) >= 0) {
      throw const ApiFailure(
        'Check the dates, signal window and trading costs.',
      );
    }
    final prices = <double>[], days = <String>[];
    for (final row in data) {
      final d = row['date'] as String;
      if (d.compareTo(end) > 0) break;
      final p = row[field];
      if (p is! num || !p.isFinite || p <= 0) continue;
      if (days.isNotEmpty && days.last.compareTo(d) >= 0) {
        throw const ApiFailure('Expected unique observations ordered by date.');
      }
      prices.add(p.toDouble());
      days.add(d);
    }
    final index = days.indexWhere((d) => d.compareTo(start) >= 0);
    final first = mode == 'hold' || index < 0
        ? index
        : math.max(index, lookback);
    if (first < 0 || prices.length - first < 3) {
      throw const ApiFailure(
        'Choose a period covering three or more observations.',
      );
    }
    final initial = prices[first];
    final sum = <double>[0];
    for (final p in prices) {
      sum.add(sum.last + p);
    }
    var nav = 10000.0, peak = 10000.0, grossNav = 10000.0;
    // Monotone rolling extrema keep breakout and sensitivity sweeps linear
    // while the user scrubs the lookback slider. Exclude the signal itself.
    final highs = ListQueue<int>(), lows = ListQueue<int>();
    int scanned = math.max(0, first - 1 - lookback);
    bool long = false;
    for (int i = first; i < prices.length; i++) {
      // Signal at i-1, trade at i, then earn the next return. Use prior
      // history for warm-up only. Include liquidation as in the embedded Work Lab simulator.
      final prior = nav;
      final s = i - 1;
      if (i == first) {
        dates.add(days[i]);
        spot.add(prices[i]);
        equity.add(nav);
        gross.add(grossNav);
        benchmark.add(nav);
        drawdown.add(0);
      }
      if (i == prices.length - 1) break;
      bool target = mode == 'hold';
      if (!target && i >= lookback) {
        final avg = (sum[i] - sum[i - lookback]) / lookback;
        if (mode == 'breakout') {
          if (s >= lookback) {
            while (scanned < s) {
              while (highs.isNotEmpty &&
                  prices[highs.last] <= prices[scanned]) {
                highs.removeLast();
              }
              while (lows.isNotEmpty && prices[lows.last] >= prices[scanned]) {
                lows.removeLast();
              }
              highs.addLast(scanned);
              lows.addLast(scanned);
              scanned++;
            }
            while (highs.first < s - lookback) {
              highs.removeFirst();
            }
            while (lows.first < s - lookback) {
              lows.removeFirst();
            }
            target =
                prices[s] > prices[highs.first] ||
                long && prices[s] >= prices[lows.first];
          }
        } else {
          target = mode == 'trend' ? prices[s] > avg : prices[s] < avg;
        }
      }

      if (target != long) {
        final paid = nav * fee;
        nav -= paid;
        trades.add(
          CareerTrade(
            days[i],
            target ? 'Buy EUR' : 'Sell EUR',
            mode == 'hold' ? 'Start' : days[s],
            prices[i],
            paid,
            nav,
          ),
        );
        long = target;
      }
      if (long) {
        final change = prices[i + 1] / prices[i];
        nav *= change;
        grossNav *= change;
        exposed++;
        if (i + 2 == prices.length) {
          final paid = nav * fee;
          nav -= paid;
          trades.add(
            CareerTrade(
              days[i + 1],
              'Sell EUR',
              'End of test',
              prices[i + 1],
              paid,
              nav,
            ),
          );
        }
      }
      peak = math.max(peak, nav);
      dates.add(days[i + 1]);
      spot.add(prices[i + 1]);
      equity.add(nav);
      gross.add(grossNav);
      benchmark.add(10000 * prices[i + 1] / initial);
      drawdown.add(nav / peak - 1);
      returns.add(nav / prior - 1);
    }
  }
  final dates = <String>[];
  final spot = <double>[],
      gross = <double>[],
      equity = <double>[],
      benchmark = <double>[],
      drawdown = <double>[],
      returns = <double>[];
  final trades = <CareerTrade>[];
  int exposed = 0;
  double get growth => equity.last / 10000 - 1;
  double get maxDrawdown => drawdown.reduce(math.min);
  double get cagr =>
      math
          .pow(
            equity.last / 10000,
            365.2425 /
                DateTime.parse('${dates.last}T00:00:00Z')
                    .difference(DateTime.parse('${dates.first}T00:00:00Z'))
                    .inDays,
          )
          .toDouble() -
      1;
  double get mean => returns.reduce((a, b) => a + b) / returns.length;
  double get volatility {
    final avg = mean;
    return math.sqrt(
      252 *
          returns.fold<double>(0, (a, b) => a + (b - avg) * (b - avg)) /
          (returns.length - 1),
    );
  }

  double? get sharpe => volatility <= 1e-10 ? null : 252 * mean / volatility;
  double? get sortino {
    final downside = math.sqrt(
      252 *
          returns.fold<double>(0, (a, b) => a + (b < 0 ? b * b : 0)) /
          returns.length,
    );
    return downside == 0 ? null : 252 * mean / downside;
  }

  double? get calmar => maxDrawdown == 0 ? null : cagr / -maxDrawdown;
  (double, double)? get regression {
    final xs = List.generate(
      returns.length,
      (i) => benchmark[i + 1] / benchmark[i] - 1,
    );
    final x = xs.reduce((a, b) => a + b) / xs.length, y = mean;
    double xx = 0, xy = 0;
    for (var i = 0; i < xs.length; i++) {
      xx += (xs[i] - x) * (xs[i] - x);
      xy += (xs[i] - x) * (returns[i] - y);
    }
    return xx < 1e-24 ? null : ((y - xy / xx * x) * 252, xy / xx);
  }
}
