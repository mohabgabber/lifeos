package model

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"math"
	"slices"
	"strconv"
)

// Large experiments can cross the 1 MiB encrypted record boundary. Store the
// exact observation snapshot with a small list projection for fast browsing.
// Compression precedes the existing per-member sealing and integrity checks.
func SaveExperiment(a platform.AppRequest, out map[string]any) (platform.AppItem, error) {
	raw, err := json.Marshal(out)
	if err != nil {
		return platform.AppItem{}, err
	}
	if len(raw) > 12<<20 {
		return platform.AppItem{}, platform.Bad("Narrow the research window to save a snapshot")
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err = z.Write(raw); err != nil {
		return platform.AppItem{}, err
	}
	if err = z.Close(); err != nil {
		return platform.AppItem{}, err
	}
	spec := out["spec"].(QuantSpec)
	spec.CSV = ""
	summary := platform.Fields{"strategy": out["result"].(platform.Fields)["strategy"]}
	return a.Save(platform.AppItem{Kind: "experiment", Audience: "private"}, platform.Fields{"spec": spec, "result": summary, "snapshot": b.Bytes()})
}

func ReadExperiment(data json.RawMessage) (any, error) {
	var v struct{ Snapshot []byte }
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	if len(v.Snapshot) == 0 {
		return data, nil
	}
	r, e := gzip.NewReader(bytes.NewReader(v.Snapshot))
	if e != nil {
		return nil, e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, (12<<20)+1))
	if e != nil || len(b) > 12<<20 || !json.Valid(b) {
		return nil, platform.Bad("Invalid experiment snapshot")
	}
	return json.RawMessage(b), nil
}

type replayFill struct {
	Index, Signal int
	Side          string
	Fee           float64
}

type replay struct {
	start, trades, invested, underwater int
	Equity, drawdown, cost, ratio       float64 `json:"-"`
	curve, changes                      []float64
	Fills                               []replayFill `json:"-"`
}

func (s replay) ledger(points []marketsmodel.HistoryPoint) []platform.Fields {
	out := make([]platform.Fields, 0, len(s.Fills))
	for _, v := range s.Fills {
		out = append(out, platform.Fields{"signal": points[v.Signal].Date, "fill": points[v.Index].Date, "side": v.Side, "price": points[v.Index].Close, "fee": v.Fee})
	}
	return out
}

func decision(p []float64, end int, q QuantSpec, holding bool) bool {
	fast := p[end-q.Fast : end]
	slow := p[end-q.Slow : end]
	avg := func(x []float64) float64 {
		sum := 0.
		for _, v := range x {
			sum += v
		}
		return sum / float64(len(x))
	}
	price := slow[len(slow)-1]
	switch q.Strategy {
	case "Momentum":
		return price > slow[0] && price > fast[0]
	case "Reversion":
		return avg(fast) < avg(slow)
	case "Breakout":
		if price > slices.Max(slow[:len(slow)-1]) {
			return true
		}
		if price < slices.Min(fast[:len(fast)-1]) {
			return false
		}
		return holding
	case "Dual trend":
		return price > avg(fast) && avg(fast) > avg(slow)
	case "Bands":
		center := avg(slow)
		if holding {
			return price < center
		}
		variance := 0.
		for _, x := range slow {
			variance += (x - center) * (x - center)
		}
		return price < center-2*math.Sqrt(variance/float64(len(slow)))
	case "RSI":
		gain, loss := 0., 0.
		for i := 1; i < len(fast); i++ {
			delta := fast[i] - fast[i-1]
			gain += max(0, delta)
			loss += max(0, -delta)
		}
		if gain+loss == 0 {
			return holding
		}
		value := 100 * gain / (gain + loss)
		if holding {
			return value < 70
		}
		return value < 30
	default:
		return avg(fast) > avg(slow)
	}
}

// Model one open position with a single pending order. While the order is in
// flight later signals cannot retroactively change it. Re-evaluate at fill.
func SimulateStrategy(p []float64, q QuantSpec, scheduled map[int]string, begin int) (replay, error) {
	lag := max(1, q.Delay)
	start := max(begin, q.Slow+lag-1)
	v := replay{start: start, Equity: 1}
	if q.Fast < 2 || q.Slow <= q.Fast || len(p) <= start+2 || lag > 10 || q.Slippage < 0 || q.Slippage > 1000 || q.Stop < 0 || q.Stop > 100 {
		return v, platform.Bad("Need more observations for this execution delay")
	}
	holding := false
	pricePeak, peak := 0., 1.
	timeBelow, remaining := 0, 0
	pending := ""
	mean, m2 := 0., 0.
	for i := start - lag; i < len(p); i++ {
		before := v.Equity
		if holding {
			v.Equity *= p[i] / p[i-1]
			v.invested++
			pricePeak = max(pricePeak, p[i])
		}
		if pending != "" {
			remaining--
			if remaining == 0 {
				fee := v.Equity * (q.Cost + q.Slippage) / 10000
				v.Equity -= fee
				v.cost += fee
				holding = pending == "Buy"
				pricePeak = p[i]
				v.Fills = append(v.Fills, replayFill{i, i - lag, pending, fee * 100})
				v.trades++
				pending = ""
			}
		}
		if name, ok := scheduled[i]; ok {
			q.Strategy = name
		}
		if pending == "" && i+lag < len(p) {
			goal := decision(p, i+1, q, holding)
			stopped := holding && q.Stop > 0 && p[i] <= pricePeak*(1-q.Stop/100)
			if stopped {
				goal = false
			}
			if goal != holding {
				pending = "Sell"
				if goal {
					pending = "Buy"
				} else if stopped {
					pending = "Stop"
				}
				remaining = lag
			}
		}
		if i < start {
			continue
		}
		if v.Equity <= 0 || !FiniteStudy(v.Equity*100) {
			return v, platform.Bad("Unstable result. Narrow the historical range.")
		}
		peak = max(peak, v.Equity)
		v.drawdown = min(v.drawdown, v.Equity/peak-1)
		if v.Equity < peak {
			timeBelow++
			v.underwater = max(v.underwater, timeBelow)
		} else {
			timeBelow = 0
		}
		change := v.Equity / before
		v.changes = append(v.changes, change)
		v.curve = append(v.curve, v.Equity*100)
		delta := change - 1 - mean
		mean += delta / float64(len(v.curve))
		m2 += delta * (change - 1 - mean)
	}
	if m2 > 0 {
		v.ratio = mean / math.Sqrt(m2/float64(len(v.curve)-1))
	}
	if !FiniteStudy(v.ratio) || !FiniteStudy(v.cost*100) {
		return v, platform.Bad("Unstable risk estimates")
	}
	return v, nil
}

// Expanding-window walk forward. Each selection uses only completed training
// fills. The new model can signal at that close and fills after the chosen lag.
// No prices from the evaluation fold enter the preceding ranking.
func WalkForward(pts []marketsmodel.HistoryPoint, q QuantSpec) (platform.Fields, error) {
	lag := max(1, q.Delay)
	n := len(pts)
	first := max(n/2, q.Slow+lag+30)
	if n-first < 30 {
		return nil, nil
	}
	p := make([]float64, n)
	for i, x := range pts {
		var e error
		p[i], e = strconv.ParseFloat(x.Close, 64)
		if e != nil || !FiniteStudy(p[i]) || p[i] <= 0 {
			return nil, platform.Bad("Check closing prices")
		}
	}
	scheduled := map[int]string{}
	folds := []platform.Fields{}
	start := first
	for k := 0; k < 3; k++ {
		end := first + (n-first)*(k+1)/3
		cut := start - lag
		best := -math.MaxFloat64
		for _, model := range StrategyNames {
			trial := q
			trial.Strategy = model
			fit, e := SimulateStrategy(p[:cut+1], trial, nil, 0)
			if e != nil {
				return nil, e
			}
			if fit.Equity > best {
				best = fit.Equity
				scheduled[cut] = model
			}
		}
		folds = append(folds, platform.Fields{"trained": pts[cut].Date, "model": scheduled[cut], "from": pts[start].Date, "to": pts[end-1].Date, "trainReturn": 100 * (best - 1)})
		start = end
	}
	test, e := SimulateStrategy(p, q, scheduled, first)
	if e != nil {
		return nil, e
	}
	prev := 100.
	for k, f := range folds {
		finish := test.curve[(n-first)*(k+1)/3-1]
		f["return"] = 100 * (finish/prev - 1)
		prev = finish
	}
	fixed, e := SimulateStrategy(p, q, nil, first)
	if e != nil {
		return nil, e
	}
	stress := q
	stress.Slippage += 10
	if stress.Slippage > 1000 {
		stress.Slippage = 1000
	}
	stressed, e := SimulateStrategy(p, stress, scheduled, first)
	if e != nil {
		return nil, e
	}
	return platform.Fields{"folds": folds, "fixed": 100 * (fixed.Equity - 1), "adaptive": 100 * (test.Equity - 1), "benchmark": 100 * (p[n-1]/p[first] - 1), "drawdown": 100 * test.drawdown, "stressed": 100 * (stressed.Equity - 1), "impact": stress.Slippage, "trades": test.trades}, nil
}
