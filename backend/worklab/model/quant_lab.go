package model

import (
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
)

type QuantSpec struct {
	From        string   `json:"from,omitempty"`
	To          string   `json:"to,omitempty"`
	Slippage    float64  `json:"slippage,omitempty"`
	Stop        float64  `json:"stop,omitempty"`
	Delay       int      `json:"delay,omitempty"`
	PrivateUnit string   `json:"privateUnit,omitempty"`
	Strategy    string   `json:"strategy,omitempty"`
	Note        string   `json:"note,omitempty"`
	CSV         string   `json:"csv,omitempty"`
	Assets      []string `json:"assets,omitempty"`
	Floor       float64  `json:"floor"`
	Cap         float64  `json:"cap"`

	ID       string  `json:"id"`
	Fast     int     `json:"fast"`
	Slow     int     `json:"slow"`
	Cost     float64 `json:"cost"`
	Interval string  `json:"interval"`
	Basis    string  `json:"basis"`
	Save     bool    `json:"save"`
}

// Decisions use the previous complete bar. A switch executes at the next
// close, never at the same price used to calculate its signal.
func Crossover(points []marketsmodel.HistoryPoint, spec QuantSpec) (platform.Fields, error) {
	n := len(points)
	if spec.Fast < 2 || spec.Slow <= spec.Fast || n <= spec.Slow+2 || spec.Cost < 0 || spec.Cost > 1000 {
		return nil, platform.Bad("Insufficient observations or invalid strategy")
	}
	prices := make([]float64, n)
	for i, p := range points {
		v, err := strconv.ParseFloat(p.Close, 64)
		if err != nil || v <= 0 || !FiniteStudy(v) || (i > 0 && points[i-1].Date >= p.Date) {
			return nil, platform.Bad("Check historical prices and dates")
		}
		prices[i] = v
	}
	sim, err := SimulateStrategy(prices, spec, nil, 0)
	if err != nil {
		return nil, err
	}
	equity, drawdown, trades, investedPeriods, changes, curve := sim.Equity, sim.drawdown, sim.trades, sim.invested, sim.changes, sim.curve
	start := sim.start
	// Deterministic 20-period historical bootstrap, no forecasting service.
	rng := rand.New(rand.NewPCG(27, 19))
	runs := make([]float64, 1000)
	for i := range runs {
		value := 100.
		for j := 0; j < 20; j++ {
			value *= changes[rng.IntN(len(changes))]
		}
		if !FiniteStudy(value) {
			return nil, platform.Bad("Unstable simulated values")
		}
		runs[i] = value
	}
	sort.Float64s(runs)
	// Summarize observed strategy returns at the chosen bar interval. Do
	// not annualize across mixed trading calendars or irregular data gaps.
	count := float64(len(changes))
	mean, m2 := 0., 0.
	for i, change := range changes {
		delta := change - 1 - mean
		mean += delta / float64(i+1)
		m2 += delta * (change - 1 - mean)
	}
	sort.Float64s(changes)
	tail := int(math.Ceil(count * .05))
	es := 0.
	for _, v := range changes[:tail] {
		es += (v - 1) / float64(tail)
	}
	risk := platform.Fields{"volatility": 100 * math.Sqrt(max(0, m2)/(count-1)), "tailMean": 100 * es, "tailCount": tail, "worst": 100 * (changes[0] - 1), "best": 100 * (changes[len(changes)-1] - 1), "timeInMarket": 100 * float64(investedPeriods) / (count - 1)}
	risk["var05"] = 100 * (changes[tail-1] - 1)
	return platform.Fields{"risk": risk, "start": points[start].Date, "fills": sim.ledger(points), "grossCost": 100 * sim.cost, "ratio": sim.ratio, "underwater": sim.underwater, "end": points[n-1].Date, "observations": len(curve), "trades": trades, "strategy": 100 * (equity - 1), "benchmark": 100 * (prices[n-1]/prices[start] - 1), "drawdown": 100 * drawdown, "equity": curve, "p05": runs[49], "median": runs[499], "p95": runs[949]}, nil
}

func FiniteStudy(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
