package main

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type quantSpec struct {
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

// Work only on public reference prices. Never pass a member identifier to
// Finance discovery here: a Markets grant does not unlock the Finance ledger.
func marketsWorkspace(a appRequest, op string, r *http.Request) (any, error) {
	if op == "studio" {
		return marketStudio(a, r)
	}
	if op == "position" {
		return marketBridge(a, r)
	}
	if op == "decisions" {
		return decisionLog(a, r)
	}
	if op == "experiments" {
		var input struct{ Cursor string }
		if r.ContentLength != 0 {
			if err := decode(r, &input); err != nil {
				return nil, err
			}
		}
		rows, err := a.tx.QueryContext(a.ctx, appItemQuery+` AND i.kind='experiment' AND i.owner=$2 AND ($3='' OR (i.created,i.id)<(SELECT created,id FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind='experiment' AND id=$3)) ORDER BY i.created DESC,i.id DESC LIMIT 41`, a.App, a.ID, input.Cursor)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []fields{}
		next := ""
		for rows.Next() {
			if len(out) == 40 {
				next = out[39]["id"].(string)
				break
			}
			v, err := a.readItem(rows)
			if err != nil {
				return nil, err
			}
			var body struct {
				Spec   quantSpec
				Result fields
			}
			if err = json.Unmarshal(v.Data, &body); err != nil {
				return nil, err
			}
			body.Spec.CSV = ""
			delete(body.Result, "equity")
			delete(body.Result, "fills")
			out = append(out, fields{"id": v.ID, "date": v.Created, "spec": body.Spec, "result": body.Result})
		}
		return fields{"items": out, "nextCursor": next}, rows.Err()
	}
	if op == "experiment" {
		var q struct{ ID string }
		if err := decode(r, &q); err != nil {
			return nil, err
		}
		item, err := a.get(q.ID, false)
		if err != nil || !item.Owned || item.Kind != "experiment" {
			return nil, missing
		}
		return readExperiment(item.Data)
	}
	var base string
	if err := a.tx.QueryRowContext(a.ctx, "SELECT currency FROM household").Scan(&base); err != nil {
		return nil, err
	}
	if op == "sources" {
		return marketSources(a, r)
	}
	if op == "history-request" {
		return queueSeries(a, r, base)
	}
	// Construct a clean query. Never forward arbitrary caller overrides.
	req := r.Clone(a.ctx)
	req.URL.RawQuery = ""
	q := req.URL.Query()
	if op == "study" {
		var spec quantSpec
		if err := decode(r, &spec); err != nil {
			return nil, err
		}
		if spec.Interval == "" {
			spec.Interval = "day"
		}
		if spec.Basis == "" {
			spec.Basis = "raw"
		}
		if spec.Interval != "day" && spec.Interval != "week" && spec.Interval != "month" || spec.Basis != "raw" && spec.Basis != "adjusted" || len(spec.CSV) > 512*1024 || len(spec.Note) > 2400 || spec.Cost < 0 || spec.Cost > 1000 {
			return nil, bad("Check period, price basis, cost, note and CSV size (512 KB maximum)")
		}
		if spec.From != "" && !marketDate(spec.From) || spec.To != "" && !marketDate(spec.To) || spec.From != "" && spec.To != "" && spec.To < spec.From || spec.Slippage < 0 || spec.Slippage > 1000 || spec.Stop < 0 || spec.Stop > 100 || spec.Delay < 0 || spec.Delay > 10 {
			return nil, bad("Check dates, slippage, stop and fill delay")
		}
		q.Set("from", spec.From)
		q.Set("to", spec.To)
		req.URL.RawQuery = q.Encode()
		if len(spec.Assets) > 0 {
			return portfolioStudy(a, req, base, spec)
		}
		if spec.Strategy == "" {
			spec.Strategy = "Trend"
		}
		if !slices.Contains(strategyNames, spec.Strategy) {
			return nil, bad("Choose a strategy")
		}
		l, ok := listedInstrument(a, spec.ID, base)
		if ticker, custom := strings.CutPrefix(spec.ID, "CSV-"); custom {
			if !vendorSymbol.MatchString(ticker) || !vendorCurrency.MatchString(spec.PrivateUnit) || spec.CSV == "" {
				return nil, bad("Attach a private CSV, a valid symbol and a three-letter currency")
			}
			l = listing{Ticker: ticker, ID: spec.ID, Venue: "CSV", Name: "Private series", Currency: spec.PrivateUnit, Kind: "stock", Zone: "UTC", Unit: "share", Status: "private"}
			ok = true
		}
		if !ok || spec.Fast < 2 || spec.Fast >= spec.Slow || spec.Slow > 250 || spec.Cost < 0 || spec.Cost > 1000 {
			return nil, bad("Use two rising windows between 2 and 250 and a cost of 0–1000 basis points")
		}
		q.Set("interval", spec.Interval)
		q.Set("basis", spec.Basis)
		req.URL.RawQuery = q.Encode()
		data, err := researchHistory(a, req, l, base, spec)
		if err != nil {
			return nil, err
		}
		out := data.(map[string]any)
		if err = fillMarketChart(a, l, spec, out); err != nil {
			return nil, err
		}
		pts := out["items"].([]historyPoint)
		if l.Kind != "stock" && spec.Basis == "adjusted" {
			return nil, bad("Adjusted prices apply to equities only")
		}
		if len(pts) > 0 {
			loc, e := time.LoadLocation(l.Zone)
			if e != nil {
				return nil, e
			}
			last, err := time.Parse(time.DateOnly, pts[len(pts)-1].Date)
			if err != nil {
				return nil, err
			}
			now := time.Now().In(loc)
			incomplete := spec.Interval == "month" && now.Year() == last.Year() && now.Month() == last.Month()
			if spec.Interval == "week" {
				y, w := now.ISOWeek()
				a, b := last.ISOWeek()
				incomplete = y == a && w == b
			}
			if incomplete || last.Format(time.DateOnly) >= now.Format(time.DateOnly) {
				pts = pts[:len(pts)-1]
				out["items"] = pts
			}
		}
		out["spec"] = spec
		out["model"] = "close-v3"
		if len(l.Venue) == 4 && venueZones[l.Venue] != "" {
			var status string
			if a.tx.QueryRowContext(a.ctx, "SELECT status FROM market_imports WHERE id=$1 AND basis=$2", l.ID, spec.Basis).Scan(&status) == nil {
				out["feedStatus"] = status
			}
		}
		if spec.Basis == "adjusted" && mixedSources(pts) {
			return nil, bad("Adjusted series must come from one source. Import a consistent CSV for this study.")
		}
		if len(pts) > spec.Slow+max(1, spec.Delay)+1 {
			result, err := crossover(pts, spec)
			if err != nil {
				return nil, err
			}
			out["result"] = result
			comparisons := []fields{}
			for _, name := range strategyNames {
				alt := spec
				alt.Strategy = name
				x := result
				if name != spec.Strategy {
					x, err = crossover(pts, alt)
					if err != nil {
						return nil, err
					}
				}
				comparisons = append(comparisons, fields{"name": name, "return": x["strategy"], "drawdown": x["drawdown"], "trades": x["trades"]})
			}
			out["comparisons"] = comparisons
			validation, e := walkForward(pts, spec)
			if e != nil {
				return nil, e
			}
			if validation != nil {
				out["validation"] = validation
			}
		} else if spec.Save {
			return nil, bad("More observations are needed to save this experiment")
		}
		if spec.Save {
			saved, err := saveExperiment(a, out)
			if err != nil {
				return nil, err
			}
			out["saved"] = saved.ID
		}
		return out, nil
	}
	var in struct {
		Query, Venue, Cursor, ID string
		Watch, IncludePaper      bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	x, err := a.personal("watchlist", "")
	if err != nil {
		return nil, err
	}
	watched := []string{}
	if x.Version > 0 {
		if err = json.Unmarshal(x.Data, &watched); err != nil {
			return nil, err
		}
	}
	if op == "watch" {
		if _, ok := listedInstrument(a, in.ID, base); !ok {
			return nil, missing
		}
		i := slices.Index(watched, in.ID)
		if in.Watch && i < 0 && len(watched) >= 500 {
			return nil, bad("Remove a listing before adding another to this watchlist")
		}
		if in.Watch && i < 0 {
			watched = append(watched, in.ID)
		} else if !in.Watch && i >= 0 {
			watched = slices.Delete(watched, i, i+1)
		}
		_, err = a.save(x, watched)
		return fields{"watched": watched}, err
	}
	if in.Watch {
		items := []listing{}
		for _, id := range watched {
			if l, ok := listedInstrument(a, id, base); ok {
				items = append(items, l)
			}
		}
		watchCount := len(items)
		// An optional compact view for the user's own Markets widget. Never
		// inspect Finance records or return notes, trade sizes or cost basis.
		held := map[string]bool{}
		if in.IncludePaper {
			record, e := a.personal("studio", "v1")
			if e != nil {
				return nil, e
			}
			var state studioState
			if record.Version > 0 {
				if e = json.Unmarshal(record.Data, &state); e != nil {
					return nil, e
				}
				seen := map[string]bool{}
				for _, trade := range state.Entries {
					if trade.Kind != "trade" || seen[trade.Symbol] {
						continue
					}
					seen[trade.Symbol] = true
					if l, ok := listedInstrument(a, trade.Symbol, base); ok {
						_, qty := studioBook(state.Entries, l.ID, l.Currency)
						if qty.IsPositive() {
							held[l.ID] = true
							if !slices.Contains(watched, l.ID) {
								items = append(items, l)
							}
						}
					}
				}
			}
		}
		if err = latestQuotes(a.ctx, a.tx, "", items); err != nil {
			return nil, err
		}
		for i := range items[:watchCount] {
			items[i].Watched = true
		}
		if in.IncludePaper {
			return fields{"items": items, "paper": held}, nil
		}
		return fields{"items": items}, nil
	}
	q.Set("q", strings.TrimSpace(in.Query))
	q.Set("venue", in.Venue)
	q.Set("cursor", in.Cursor)
	req.URL.RawQuery = q.Encode()
	v, err := discover(a.tx, req, "", base, false)
	if err != nil {
		return nil, err
	}
	result := v.(map[string]any)
	items := result["items"].([]listing)
	for i, l := range items {
		items[i].Watched = slices.Contains(watched, l.ID)
	}
	return result, nil
}

// Decisions use the previous complete bar. A switch executes at the next
// close, never at the same price used to calculate its signal.
func crossover(points []historyPoint, spec quantSpec) (fields, error) {
	n := len(points)
	if spec.Fast < 2 || spec.Slow <= spec.Fast || n <= spec.Slow+2 || spec.Cost < 0 || spec.Cost > 1000 {
		return nil, bad("Insufficient observations or invalid strategy")
	}
	prices := make([]float64, n)
	for i, p := range points {
		v, err := strconv.ParseFloat(p.Close, 64)
		if err != nil || v <= 0 || !finiteStudy(v) || (i > 0 && points[i-1].Date >= p.Date) {
			return nil, bad("Check historical prices and dates")
		}
		prices[i] = v
	}
	sim, err := simulateStrategy(prices, spec, nil, 0)
	if err != nil {
		return nil, err
	}
	equity, drawdown, trades, investedPeriods, changes, curve := sim.equity, sim.drawdown, sim.trades, sim.invested, sim.changes, sim.curve
	start := sim.start
	// Deterministic 20-period historical bootstrap, no forecasting service.
	rng := rand.New(rand.NewPCG(27, 19))
	runs := make([]float64, 1000)
	for i := range runs {
		value := 100.
		for j := 0; j < 20; j++ {
			value *= changes[rng.IntN(len(changes))]
		}
		if !finiteStudy(value) {
			return nil, bad("Unstable simulated values")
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
	risk := fields{"volatility": 100 * math.Sqrt(max(0, m2)/(count-1)), "tailMean": 100 * es, "tailCount": tail, "worst": 100 * (changes[0] - 1), "best": 100 * (changes[len(changes)-1] - 1), "timeInMarket": 100 * float64(investedPeriods) / (count - 1)}
	risk["var05"] = 100 * (changes[tail-1] - 1)
	return fields{"risk": risk, "start": points[start].Date, "fills": sim.ledger(points), "grossCost": 100 * sim.cost, "ratio": sim.ratio, "underwater": sim.underwater, "end": points[n-1].Date, "observations": len(curve), "trades": trades, "strategy": 100 * (equity - 1), "benchmark": 100 * (prices[n-1]/prices[start] - 1), "drawdown": 100 * drawdown, "equity": curve, "p05": runs[49], "median": runs[499], "p95": runs[949]}, nil
}

func finiteStudy(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
