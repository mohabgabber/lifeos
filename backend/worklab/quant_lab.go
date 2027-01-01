package worklab

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"lifeos/backend/markets"
	marketsmodel "lifeos/backend/markets/model"
	systemmodel "lifeos/backend/system/model"
	worklabmodel "lifeos/backend/worklab/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Work only on public reference prices. Never pass a member identifier to
// Finance discovery here: a Markets grant does not unlock the Finance ledger.
func MarketsWorkspace(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "studio" {
		return marketsmodel.MarketStudio(a, r)
	}
	if op == "position" {
		return markets.MarketBridge(a, r)
	}
	if op == "decisions" {
		return systemmodel.DecisionLog(a, r)
	}
	if op == "experiments" {
		var input struct{ Cursor string }
		if r.ContentLength != 0 {
			if err := platform.Decode(r, &input); err != nil {
				return nil, err
			}
		}
		rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+` AND i.kind='experiment' AND i.owner=$2 AND ($3='' OR (i.created,i.id)<(SELECT created,id FROM lifeos_item WHERE app=$1 AND owner=$2 AND kind='experiment' AND id=$3)) ORDER BY i.created DESC,i.id DESC LIMIT 41`, a.App, a.ID, input.Cursor)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []platform.Fields{}
		next := ""
		for rows.Next() {
			if len(out) == 40 {
				next = out[39]["id"].(string)
				break
			}
			v, err := a.ReadItem(rows)
			if err != nil {
				return nil, err
			}
			var body struct {
				Spec   worklabmodel.QuantSpec
				Result platform.Fields
			}
			if err = json.Unmarshal(v.Data, &body); err != nil {
				return nil, err
			}
			body.Spec.CSV = ""
			delete(body.Result, "equity")
			delete(body.Result, "fills")
			out = append(out, platform.Fields{"id": v.ID, "date": v.Created, "spec": body.Spec, "result": body.Result})
		}
		return platform.Fields{"items": out, "nextCursor": next}, rows.Err()
	}
	if op == "experiment" {
		var q struct{ ID string }
		if err := platform.Decode(r, &q); err != nil {
			return nil, err
		}
		item, err := a.Get(q.ID, false)
		if err != nil || !item.Owned || item.Kind != "experiment" {
			return nil, platform.Missing
		}
		return worklabmodel.ReadExperiment(item.Data)
	}
	var base string
	if err := a.Tx.QueryRowContext(a.Ctx, "SELECT currency FROM household").Scan(&base); err != nil {
		return nil, err
	}
	if op == "sources" {
		return marketsmodel.MarketSources(a, r)
	}
	if op == "history-request" {
		return marketsmodel.QueueSeries(a, r, base)
	}
	// Construct a clean query. Never forward arbitrary caller overrides.
	req := r.Clone(a.Ctx)
	req.URL.RawQuery = ""
	q := req.URL.Query()
	if op == "study" {
		var spec worklabmodel.QuantSpec
		if err := platform.Decode(r, &spec); err != nil {
			return nil, err
		}
		if spec.Interval == "" {
			spec.Interval = "day"
		}
		if spec.Basis == "" {
			spec.Basis = "raw"
		}
		if spec.Interval != "day" && spec.Interval != "week" && spec.Interval != "month" || spec.Basis != "raw" && spec.Basis != "adjusted" || len(spec.CSV) > 512*1024 || len(spec.Note) > 2400 || spec.Cost < 0 || spec.Cost > 1000 {
			return nil, platform.Bad("Check period, price basis, cost, note and CSV size (512 KB maximum)")
		}
		if spec.From != "" && !marketsmodel.MarketDate(spec.From) || spec.To != "" && !marketsmodel.MarketDate(spec.To) || spec.From != "" && spec.To != "" && spec.To < spec.From || spec.Slippage < 0 || spec.Slippage > 1000 || spec.Stop < 0 || spec.Stop > 100 || spec.Delay < 0 || spec.Delay > 10 {
			return nil, platform.Bad("Check dates, slippage, stop and fill delay")
		}
		q.Set("from", spec.From)
		q.Set("to", spec.To)
		req.URL.RawQuery = q.Encode()
		if len(spec.Assets) > 0 {
			return worklabmodel.PortfolioStudy(a, req, base, spec)
		}
		if spec.Strategy == "" {
			spec.Strategy = "Trend"
		}
		if !slices.Contains(worklabmodel.StrategyNames, spec.Strategy) {
			return nil, platform.Bad("Choose a strategy")
		}
		l, ok := marketsmodel.ListedInstrument(a, spec.ID, base)
		if ticker, custom := strings.CutPrefix(spec.ID, "CSV-"); custom {
			if !marketsmodel.VendorSymbol.MatchString(ticker) || !marketsmodel.VendorCurrency.MatchString(spec.PrivateUnit) || spec.CSV == "" {
				return nil, platform.Bad("Attach a private CSV, a valid symbol and a three-letter currency")
			}
			l = marketsmodel.Listing{Ticker: ticker, ID: spec.ID, Venue: "CSV", Name: "Private series", Currency: spec.PrivateUnit, Kind: "stock", Zone: "UTC", Unit: "share", Status: "private"}
			ok = true
		}
		if !ok || spec.Fast < 2 || spec.Fast >= spec.Slow || spec.Slow > 250 || spec.Cost < 0 || spec.Cost > 1000 {
			return nil, platform.Bad("Use two rising windows between 2 and 250 and a cost of 0–1000 basis points")
		}
		q.Set("interval", spec.Interval)
		q.Set("basis", spec.Basis)
		req.URL.RawQuery = q.Encode()
		data, err := worklabmodel.ResearchHistory(a, req, l, base, spec)
		if err != nil {
			return nil, err
		}
		out := data.(map[string]any)
		if err = markets.FillMarketChart(a, l, spec, out); err != nil {
			return nil, err
		}
		pts := out["items"].([]marketsmodel.HistoryPoint)
		if l.Kind != "stock" && spec.Basis == "adjusted" {
			return nil, platform.Bad("Adjusted prices apply to equities only")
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
		if len(l.Venue) == 4 && marketsmodel.VenueZones[l.Venue] != "" {
			var status string
			if a.Tx.QueryRowContext(a.Ctx, "SELECT status FROM market_imports WHERE id=$1 AND basis=$2", l.ID, spec.Basis).Scan(&status) == nil {
				out["feedStatus"] = status
			}
		}
		if spec.Basis == "adjusted" && worklabmodel.MixedSources(pts) {
			return nil, platform.Bad("Adjusted series must come from one source. Import a consistent CSV for this study.")
		}
		if len(pts) > spec.Slow+max(1, spec.Delay)+1 {
			result, err := worklabmodel.Crossover(pts, spec)
			if err != nil {
				return nil, err
			}
			out["result"] = result
			comparisons := []platform.Fields{}
			for _, name := range worklabmodel.StrategyNames {
				alt := spec
				alt.Strategy = name
				x := result
				if name != spec.Strategy {
					x, err = worklabmodel.Crossover(pts, alt)
					if err != nil {
						return nil, err
					}
				}
				comparisons = append(comparisons, platform.Fields{"name": name, "return": x["strategy"], "drawdown": x["drawdown"], "trades": x["trades"]})
			}
			out["comparisons"] = comparisons
			validation, e := worklabmodel.WalkForward(pts, spec)
			if e != nil {
				return nil, e
			}
			if validation != nil {
				out["validation"] = validation
			}
		} else if spec.Save {
			return nil, platform.Bad("More observations are needed to save this experiment")
		}
		if spec.Save {
			saved, err := worklabmodel.SaveExperiment(a, out)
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
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	x, err := a.Personal("watchlist", "")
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
		if _, ok := marketsmodel.ListedInstrument(a, in.ID, base); !ok {
			return nil, platform.Missing
		}
		i := slices.Index(watched, in.ID)
		if in.Watch && i < 0 && len(watched) >= 500 {
			return nil, platform.Bad("Remove a listing before adding another to this watchlist")
		}
		if in.Watch && i < 0 {
			watched = append(watched, in.ID)
		} else if !in.Watch && i >= 0 {
			watched = slices.Delete(watched, i, i+1)
		}
		_, err = a.Save(x, watched)
		return platform.Fields{"watched": watched}, err
	}
	if in.Watch {
		items := []marketsmodel.Listing{}
		for _, id := range watched {
			if l, ok := marketsmodel.ListedInstrument(a, id, base); ok {
				items = append(items, l)
			}
		}
		watchCount := len(items)
		// An optional compact view for the user's own Markets widget. Never
		// inspect Finance records or return notes, trade sizes or cost basis.
		held := map[string]bool{}
		if in.IncludePaper {
			record, e := a.Personal("studio", "v1")
			if e != nil {
				return nil, e
			}
			var state marketsmodel.StudioState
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
					if l, ok := marketsmodel.ListedInstrument(a, trade.Symbol, base); ok {
						_, qty := marketsmodel.StudioBook(state.Entries, l.ID, l.Currency)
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
		if err = marketsmodel.LatestQuotes(a.Ctx, a.Tx, "", items); err != nil {
			return nil, err
		}
		for i := range items[:watchCount] {
			items[i].Watched = true
		}
		if in.IncludePaper {
			return platform.Fields{"items": items, "paper": held}, nil
		}
		return platform.Fields{"items": items}, nil
	}
	q.Set("q", strings.TrimSpace(in.Query))
	q.Set("venue", in.Venue)
	q.Set("cursor", in.Cursor)
	req.URL.RawQuery = q.Encode()
	v, err := marketsmodel.Discover(a.Tx, req, "", base, false)
	if err != nil {
		return nil, err
	}
	result := v.(map[string]any)
	items := result["items"].([]marketsmodel.Listing)
	for i, l := range items {
		items[i].Watched = slices.Contains(watched, l.ID)
	}
	return result, nil
}
