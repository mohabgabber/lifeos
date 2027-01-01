package markets

import (
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	researchpkg "lifeos/backend/research"
	"net/http"
	"os"
	"slices"
	"time"
)

// Cross-app reads are explicit and short lived. The Markets session alone
// never authorizes an account balance or someone else's reading history.
func MarketBridge(a platform.AppRequest, r *http.Request) (any, error) {
	var q struct{ Instrument, Section string }
	if e := platform.Decode(r, &q); e != nil {
		return nil, e
	}
	var base string
	if e := a.Tx.QueryRowContext(a.Ctx, "SELECT currency FROM household").Scan(&base); e != nil {
		return nil, e
	}
	listing, ok := marketsmodel.ListedInstrument(a, q.Instrument, base)
	if !ok {
		return nil, platform.Missing
	}
	if q.Section == "reading" {
		return marketReading(a, r, listing)
	}
	if q.Section != "positions" {
		return nil, platform.Bad("Choose an information source")
	}
	st, e := financeservice.LoadState(a.Ctx, a.Tx, r, false)
	if e != nil || st.Me.ID != a.ID {
		return nil, platform.Bad("Open and unlock Finance before viewing your portfolio.")
	}
	records, e := financemodel.FetchRecords(a.Ctx, a.Tx)
	if e != nil {
		return nil, e
	}
	now := time.Now()
	ids, e := financemodel.EquityIdentities(a.Ctx, a.Tx, records, now, now)
	if e != nil {
		return nil, e
	}
	prices, e := financemodel.CurrentPrices(a.Ctx, a.Tx, records, ids, os.Getenv("EGX_API_KEY") != "", now)
	if e != nil {
		return nil, e
	}
	overrides, e := financemodel.HoldingPrices(a.Ctx, a.Tx, records, now, now)
	if e != nil {
		return nil, e
	}
	view := finance.SnapshotAtPrices(records, a.ID, "mine", base, st.Rates, prices, overrides, financemodel.IdentityQuotes(ids, prices))
	total, held := decimal.Zero, decimal.Zero
	gaps := 0
	list := []platform.Fields{}
	for _, v := range view.Records {
		if !slices.Contains([]string{"stock", "gold", "silver"}, v.Kind) {
			continue
		}
		n, err := decimal.NewFromString(view.Values[v.ID])
		if err != nil {
			gaps++
		} else {
			total = total.Add(n)
		}
		inst := v.Instrument()
		id := inst.Market + "-" + inst.Ticker
		if m, exists := ids[v.ID]; exists {
			id = m.Listing
		}
		if id != listing.ID {
			continue
		}
		if err == nil {
			held = held.Add(n)
		}
		qty := v.Quantity
		if v.Kind != "stock" && v.Weight != "" {
			qty = v.Weight
		}
		row := platform.Fields{"id": v.ID, "name": v.Name, "quantity": qty, "currency": v.Currency, "cost": v.Cost, "baseValue": view.Values[v.ID], "status": view.StockQuotes[v.ID].Status, "own": v.Owner == a.ID}
		units, ue := decimal.NewFromString(qty)
		cost, ce := decimal.NewFromString(v.Cost)
		if v.Kind == "stock" && ue == nil && ce == nil && units.IsPositive() {
			row["average"] = cost.DivRound(units, 8).String()
		}
		if v.Kind == "stock" && v.Subtype == "brokerage" {
			book, account, err := financemodel.LoadEquity(a.Ctx, a.Tx, v.ID, a.ID, "mine", false)
			if err != nil {
				return nil, err
			}
			row["tradable"] = v.Owner == a.ID && !account.Archived && account.Owner == a.ID && !v.Archived
			row["realized"] = book.Realized
			row["dividends"] = book.Dividends
			trades := []platform.Fields{}
			for _, t := range book.Events {
				if t.ReversedBy != "" || t.Reverses != "" || (t.Kind != "buy" && t.Kind != "sell") {
					continue
				}
				trades = append(trades, platform.Fields{"side": t.Kind, "date": t.Date, "quantity": t.Quantity, "price": t.Price})
			}
			row["trades"] = trades
		}
		list = append(list, row)
	}
	out := platform.Fields{"items": list, "base": base, "gaps": gaps, "total": total.String(), "value": held.String()}
	if total.IsPositive() {
		out["percent"] = held.Mul(decimal.NewFromInt(100)).DivRound(total, 2).String()
	}
	return out, nil
}

func marketReading(a platform.AppRequest, r *http.Request, l marketsmodel.Listing) (any, error) {
	found := []platform.Fields{}
	unavailable := []string{}
	for _, source := range []string{"research"} {
		session, e := (&platform.Server{}).AppSession(a.Ctx, a.Tx, r, source)
		if e != nil || session.Check() != nil || session.ID != a.ID {
			unavailable = append(unavailable, source)
			continue
		}
		req := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: session}
		archives, e := researchpkg.ResearchArchives(req)
		if e != nil {
			return nil, e
		}
		for _, item := range archives {
			archive, e := researchpkg.ResearchBatchOf(item)
			if e != nil {
				return nil, e
			}
			for _, paper := range archive.Rows {
				if paper.Exclude == "" && marketsmodel.MarketMention(l, paper.Title) {
					found = append(found, platform.Fields{"title": paper.Title, "source": "Academy · " + archive.Title})
					if len(found) >= 16 {
						break
					}
				}
			}
			if len(found) >= 16 {
				break
			}
		}
	}
	return platform.Fields{"items": found, "unavailable": unavailable}, nil
}
