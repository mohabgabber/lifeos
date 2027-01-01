package main

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

// Cross-app reads are explicit and short lived. The Markets session alone
// never authorizes an account balance or someone else's reading history.
func marketBridge(a appRequest, r *http.Request) (any, error) {
	var q struct{ Instrument, Section string }
	if e := decode(r, &q); e != nil {
		return nil, e
	}
	var base string
	if e := a.tx.QueryRowContext(a.ctx, "SELECT currency FROM household").Scan(&base); e != nil {
		return nil, e
	}
	listing, ok := listedInstrument(a, q.Instrument, base)
	if !ok {
		return nil, missing
	}
	if q.Section == "reading" {
		return marketReading(a, r, listing)
	}
	if q.Section != "positions" {
		return nil, bad("Choose an information source")
	}
	st, e := loadState(a.ctx, a.tx, r, false)
	if e != nil || st.Me.ID != a.ID {
		return nil, bad("Open and unlock Finance before viewing your portfolio.")
	}
	records, e := fetchRecords(a.ctx, a.tx)
	if e != nil {
		return nil, e
	}
	now := time.Now()
	ids, e := equityIdentities(a.ctx, a.tx, records, now, now)
	if e != nil {
		return nil, e
	}
	prices, e := currentPrices(a.ctx, a.tx, records, ids, os.Getenv("EGX_API_KEY") != "", now)
	if e != nil {
		return nil, e
	}
	overrides, e := holdingPrices(a.ctx, a.tx, records, now, now)
	if e != nil {
		return nil, e
	}
	view := finance.SnapshotAtPrices(records, a.ID, "mine", base, st.Rates, prices, overrides, identityQuotes(ids, prices))
	total, held := decimal.Zero, decimal.Zero
	gaps := 0
	list := []fields{}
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
		row := fields{"id": v.ID, "name": v.Name, "quantity": qty, "currency": v.Currency, "cost": v.Cost, "baseValue": view.Values[v.ID], "status": view.StockQuotes[v.ID].Status, "own": v.Owner == a.ID}
		units, ue := decimal.NewFromString(qty)
		cost, ce := decimal.NewFromString(v.Cost)
		if v.Kind == "stock" && ue == nil && ce == nil && units.IsPositive() {
			row["average"] = cost.DivRound(units, 8).String()
		}
		if v.Kind == "stock" && v.Subtype == "brokerage" {
			book, account, err := loadEquity(a.ctx, a.tx, v.ID, a.ID, "mine", false)
			if err != nil {
				return nil, err
			}
			row["tradable"] = v.Owner == a.ID && !account.Archived && account.Owner == a.ID && !v.Archived
			row["realized"] = book.Realized
			row["dividends"] = book.Dividends
			trades := []fields{}
			for _, t := range book.Events {
				if t.ReversedBy != "" || t.Reverses != "" || (t.Kind != "buy" && t.Kind != "sell") {
					continue
				}
				trades = append(trades, fields{"side": t.Kind, "date": t.Date, "quantity": t.Quantity, "price": t.Price})
			}
			row["trades"] = trades
		}
		list = append(list, row)
	}
	out := fields{"items": list, "base": base, "gaps": gaps, "total": total.String(), "value": held.String()}
	if total.IsPositive() {
		out["percent"] = held.Mul(decimal.NewFromInt(100)).DivRound(total, 2).String()
	}
	return out, nil
}

func marketMention(l listing, title string) bool {
	if len(l.Name) > 3 && strings.Contains(strings.ToLower(title), strings.ToLower(l.Name)) {
		return true
	}
	for _, w := range strings.FieldsFunc(title, func(c rune) bool { return !unicode.IsDigit(c) && !unicode.IsLetter(c) && c != '.' }) {
		if len(w) >= 2 && strings.EqualFold(strings.Trim(w, "."), l.Ticker) {
			return true
		}
	}
	return false
}
func marketReading(a appRequest, r *http.Request, l listing) (any, error) {
	found := []fields{}
	unavailable := []string{}
	for _, source := range []string{"research"} {
		session, e := (&server{}).appSession(a.ctx, a.tx, r, source)
		if e != nil || session.check() != nil || session.ID != a.ID {
			unavailable = append(unavailable, source)
			continue
		}
		req := appRequest{a.ctx, a.tx, session}
		archives, e := researchArchives(req)
		if e != nil {
			return nil, e
		}
		for _, item := range archives {
			archive, e := researchBatchOf(item)
			if e != nil {
				return nil, e
			}
			for _, paper := range archive.Rows {
				if paper.Exclude == "" && marketMention(l, paper.Title) {
					found = append(found, fields{"title": paper.Title, "source": "Academy · " + archive.Title})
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
	return fields{"items": found, "unavailable": unavailable}, nil
}
