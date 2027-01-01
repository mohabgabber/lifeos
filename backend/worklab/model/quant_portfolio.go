package model

import (
	"encoding/csv"
	"io"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var StrategyNames = []string{"Trend", "Momentum", "Breakout", "Reversion", "Bands", "RSI", "Dual trend"}

func MixedSources(rows []marketsmodel.HistoryPoint) bool {
	for _, p := range rows {
		if p.Source != rows[0].Source || p.Source == "Multiple sources" {
			return true
		}
	}
	return false
}

// A research CSV belongs exclusively to this encrypted experiment. It is
// never inserted into shared price history or used for ledger valuations.
func ResearchHistory(a platform.AppRequest, r *http.Request, l marketsmodel.Listing, base string, q QuantSpec) (any, error) {
	if q.CSV == "" {
		return marketsmodel.MarketHistoryRows(a.Tx, r, l, base, false, 5000)
	}
	bars, e := marketsmodel.ParseBars(marketsmodel.BarImport{CSV: q.CSV, Source: "Private CSV", Basis: q.Basis}, l, time.Now())
	if e != nil {
		return nil, e
	}
	bars = slices.DeleteFunc(bars, func(p marketsmodel.HistoryPoint) bool {
		return q.From != "" && p.Date < q.From || q.To != "" && p.Date > q.To
	})
	for i := range bars {
		bars[i].Source = "Private CSV"
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	bars = marketsmodel.RollupMarketSessions(bars, l, q.Interval, time.Now())
	if bars == nil {
		bars = []marketsmodel.HistoryPoint{}
	}
	return map[string]any{"instrument": l, "items": bars, "currency": l.Currency, "nativeCurrency": l.Currency}, nil
}

func PortfolioCSV(text string, ids []string) ([]string, error) {
	in := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	header, e := in.Read()
	if e != nil || len(header) != len(ids)+1 || strings.ToLower(header[0]) != "date" || !slices.Equal(header[1:], ids) {
		return nil, platform.Bad("CSV header must be date," + strings.Join(ids, ","))
	}
	data := make([]strings.Builder, len(ids))
	for i := range ids {
		data[i].WriteString("date,close\n")
	}
	for {
		row, e := in.Read()
		if e == io.EOF {
			break
		}
		if e != nil || !marketsmodel.MarketDate(row[0]) {
			return nil, platform.Bad("Use a session date and a close for every asset")
		}
		for i, v := range row[1:] {
			if v == "" || strings.Trim(v, "0123456789.") != "" {
				return nil, platform.Bad("Provide a numeric close for each instrument")
			}
			data[i].WriteString(row[0] + "," + v + "\n")
		}
	}
	out := make([]string, len(ids))
	for i := range out {
		out[i] = data[i].String()
	}
	return out, nil
}

func PortfolioStudy(a platform.AppRequest, r *http.Request, base string, spec QuantSpec) (any, error) {
	n := len(spec.Assets)
	if n < 2 || n > 8 || spec.Floor < 0 || spec.Cap > 100 || spec.Floor > spec.Cap || spec.Cap*float64(n) < 100-1e-8 || spec.Floor*float64(n) > 100+1e-8 || spec.Interval != "day" {
		return nil, platform.Bad("Choose 2–8 assets and feasible percentage bounds totaling 100%")
	}
	spec.Strategy = "Minimum variance"
	spec.ID = strings.Join(spec.Assets, " · ")
	prices := map[string][]float64{}
	sources := make([]string, n)
	columns := make([]string, n)
	var err error
	if spec.CSV != "" {
		columns, err = PortfolioCSV(spec.CSV, spec.Assets)
		if err != nil {
			return nil, err
		}
	}
	currency := ""
	maxSessions := 0
	for i, id := range spec.Assets {
		l, ok := marketsmodel.ListedInstrument(a, id, base)
		if !ok || slices.Contains(spec.Assets[:i], id) {
			return nil, platform.Bad("Choose distinct instruments")
		}
		if currency != "" && l.Currency != currency {
			return nil, platform.Bad("Use one currency per portfolio to avoid assuming exchange rates")
		}
		currency = l.Currency
		if spec.Basis == "adjusted" && l.Kind != "stock" {
			return nil, platform.Bad("Only equities support adjusted prices")
		}
		q := r.URL.Query()
		q.Set("basis", spec.Basis)
		q.Set("interval", "day")
		r.URL.RawQuery = q.Encode()
		one := spec
		one.CSV = columns[i]
		v, e := ResearchHistory(a, r, l, base, one)
		if e != nil {
			return nil, e
		}
		rows := v.(map[string]any)["items"].([]marketsmodel.HistoryPoint)
		if len(rows) == 0 {
			return nil, platform.Bad("No " + spec.Basis + " history for " + id + ". Load a portfolio CSV instead.")
		}
		if MixedSources(rows) {
			return nil, platform.Bad("Use one source per asset. Import a consistent portfolio CSV.")
		}
		sources[i] = rows[0].Source
		loc, e := time.LoadLocation(l.Zone)
		if e != nil {
			return nil, e
		}
		today := time.Now().In(loc).Format(time.DateOnly)
		count := 0
		for _, p := range rows {
			if p.Date >= today {
				continue
			}
			x, e := strconv.ParseFloat(p.Close, 64)
			if e != nil || x <= 0 || !FiniteStudy(x) {
				return nil, platform.Bad("Check historical prices")
			}
			if len(prices[p.Date]) == i {
				prices[p.Date] = append(prices[p.Date], x)
			}
			count++
		}
		maxSessions = max(maxSessions, count)
	}
	dates := []string{}
	for d, p := range prices {
		if len(p) == n {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)
	if len(dates) < 41 {
		return nil, platform.Bad("Use at least 41 shared closing dates for training and holdout")
	}
	rows := make([][]float64, len(dates))
	for i, d := range dates {
		rows[i] = prices[d]
	}
	result, e := AnalyzeWeights(rows, dates, spec)
	if e != nil {
		return nil, e
	}
	result["excluded"] = maxSessions - len(dates)
	out := platform.Fields{"model": "minimum-variance-v1", "spec": spec, "currency": currency, "result": result, "dates": dates, "samples": rows, "sources": sources}
	if spec.Save {
		saved, e := SaveExperiment(a, out)
		if e != nil {
			return nil, e
		}
		out["saved"] = saved.ID
	}
	return out, nil
}

func matrix(n int) [][]float64 {
	m := make([][]float64, n)
	for i := range m {
		m[i] = make([]float64, n)
	}
	return m
}

func covariance(samples [][]float64) [][]float64 {
	n := len(samples[0])
	c := matrix(n)
	mean := make([]float64, n)
	for _, row := range samples {
		for i, x := range row {
			mean[i] += x / float64(len(samples))
		}
	}
	for _, row := range samples {
		for i, x := range row {
			for j, y := range row {
				c[i][j] += (x - mean[i]) * (y - mean[j]) / float64(len(samples)-1)
			}
		}
	}
	return c
}

func dot(a, b []float64) float64 {
	x := 0.
	for i, v := range a {
		x += v * b[i]
	}
	return x
}

// Box-constrained simplex projection via a common Lagrange multiplier.
// A row-sum bound on the largest eigenvalue controls the gradient step.
func OptimizeWeights(c [][]float64, lo, hi float64) []float64 {
	n := len(c)
	w, tmp := make([]float64, n), make([]float64, n)
	bound := 0.
	for i, row := range c {
		w[i] = 1 / float64(n)
		v := 0.
		for _, x := range row {
			v += math.Abs(x)
		}
		bound = math.Max(bound, v)
	}
	if bound == 0 {
		return w
	}
	for iter := 0; iter < 1500; iter++ {
		for i, row := range c {
			tmp[i] = w[i] - dot(w, row)/bound
		}
		left, right := slices.Min(tmp)-hi, slices.Max(tmp)-lo
		for k := 0; k < 52; k++ {
			mid := (left + right) / 2
			sum := 0.
			for _, x := range tmp {
				sum += max(lo, min(hi, x-mid))
			}
			if sum > 1 {
				left = mid
			} else {
				right = mid
			}
		}
		delta := 0.
		for i, x := range tmp {
			next := max(lo, min(hi, x-right))
			delta = math.Max(delta, math.Abs(w[i]-next))
			w[i] = next
		}
		if delta < 1e-10 {
			break
		}
	}
	return w
}

func AnalyzeWeights(prices [][]float64, dates []string, q QuantSpec) (platform.Fields, error) {
	n := len(q.Assets)
	rets := make([][]float64, len(prices)-1)
	for k, row := range prices[1:] {
		r := make([]float64, n)
		for i, x := range row {
			r[i] = x/prices[k][i] - 1
			if !FiniteStudy(r[i]) || r[i] <= -1 || r[i] > 100 {
				return nil, platform.Bad("Inspect the price series for discontinuities or unadjusted corporate actions")
			}
		}
		rets[k] = r
	}
	train := len(rets) * 7 / 10
	c := covariance(rets[:train])
	w := OptimizeWeights(c, q.Floor/100, q.Cap/100)
	variance := 0.
	for i, row := range c {
		variance += w[i] * dot(row, w)
	}
	stats := []platform.Fields{}
	corr := make([][]any, n)
	for i, row := range c {
		corr[i] = make([]any, n)
		for j, x := range row {
			if c[i][i] > 0 && c[j][j] > 0 {
				corr[i][j] = max(-1., min(1., x/math.Sqrt(c[i][i]*c[j][j])))
			}
		}
		f := platform.Fields{"id": q.Assets[i], "weight": 100 * w[i], "vol": 100 * math.Sqrt(c[i][i])}
		if variance > 1e-20 {
			f["riskShare"] = 100 * w[i] * dot(row, w) / variance
		}
		if c[0][0] > 0 {
			f["beta"] = row[0] / c[0][0]
		}
		stats = append(stats, f)
	}
	// The first close after calibration is reserved for entry. Both portfolios
	// trade at that close, then rebalance at each shared close with explicit fees.
	equal := make([]float64, n)
	for i := range equal {
		equal[i] = 1 / float64(n)
	}
	cost := q.Cost / 10000
	step := func(weights, r []float64) (float64, float64) {
		gross := 1 + dot(weights, r)
		turnover := 0.
		for i, x := range weights {
			turnover += math.Abs(x*(1+r[i])/gross - x)
		}
		return gross * (1 - cost*turnover), turnover
	}
	curve := []float64{100 * (1 - cost)}
	nav, bench := curve[0], curve[0]
	peak, dd, worstDuration, under := 100., 0., 0, 0
	moves := []float64{}
	turnover, downside := 1., 0.
	contribution := make([]float64, len(w))
	fees := 100 * cost
	for _, r := range rets[train+1:] {
		a, turn := step(w, r)
		b, _ := step(equal, r)
		for j, weight := range w {
			contribution[j] += nav * weight * r[j]
		}
		fees += nav * (1 + dot(w, r)) * cost * turn
		nav *= a
		bench *= b
		turnover += turn
		if !FiniteStudy(nav) || !FiniteStudy(bench) || nav <= 0 || bench <= 0 {
			return nil, platform.Bad("Check historical prices for extreme jumps")
		}
		peak = max(peak, nav)
		dd = min(dd, nav/peak-1)
		if nav < peak {
			under++
		} else {
			under = 0
		}
		worstDuration = max(worstDuration, under)
		moves = append(moves, 100*(a-1))
		downside += math.Pow(min(a-1, 0.), 2)
		curve = append(curve, nav)
	}
	for i, x := range contribution {
		stats[i]["contribution"] = x
	}
	sort.Float64s(moves)
	tail := int(math.Ceil(.05 * float64(len(moves))))
	es := 0.
	for _, x := range moves[:tail] {
		es += x / float64(tail)
	}
	return platform.Fields{"fees": fees, "start": dates[train+1], "end": dates[len(dates)-1], "trainStart": dates[0], "trainEnd": dates[train],
		"strategy": nav - 100, "benchmark": bench - 100, "drawdown": 100 * dd, "equity": curve, "observations": len(moves), "weights": stats, "correlation": corr,
		"modelVol": 100 * math.Sqrt(max(variance, 0.)), "turnover": 100 * turnover, "downside": 100 * math.Sqrt(downside/float64(len(moves))),
		"tailMean": es, "tailCount": tail, "var05": moves[tail-1], "worst": moves[0], "underwater": worstDuration}, nil
}
