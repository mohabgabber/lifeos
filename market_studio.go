package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Paper portfolios, hypothetical fills, drawings and notes are sealed under
// Markets. Neither the Finance ledger nor a real order endpoint is involved.
type studioItem struct {
	ID, Kind, Symbol, Name, Body, Date, End, Price, Quantity, Currency, Source string
}
type studioState struct {
	Lists   map[string][]string
	Entries []studioItem
}
type studioRequest struct {
	Inspect                                                           bool
	Action, Symbol, Name, Value, Body, Date, End, Price, Quantity, ID string
	Version                                                           int
	Symbols                                                           []string
}
type studioBar struct {
	Date, Close string
}

func studioBars(a appRequest, symbol string) ([]studioBar, error) {
	rows, e := a.tx.QueryContext(a.ctx, `SELECT DISTINCT ON (day) day::text,close::text FROM finance_prices
 WHERE listing=$1 AND basis='raw' AND quality NOT IN ('removed','manual') AND observed_at<=now() AND close>0
 ORDER BY day DESC,observed_at DESC,id DESC LIMIT 252`, symbol)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	data := []studioBar{}
	for rows.Next() {
		var b studioBar
		if e = rows.Scan(&b.Date, &b.Close); e != nil {
			return nil, e
		}
		data = append(data, b)
	}
	slices.Reverse(data)
	return data, rows.Err()
}
func studioTrigger(rule studioItem, series []studioBar) bool {
	if len(series) == 0 {
		return false
	}
	close, e := decimal.NewFromString(series[len(series)-1].Close)
	if e != nil || !close.IsPositive() {
		return false
	}
	threshold, e := decimal.NewFromString(rule.Price)
	switch rule.Name {
	case "Above SMA20", "Below SMA20":
		if len(series) < 20 {
			return false
		}
		sum := decimal.Zero
		for _, b := range series[len(series)-20:] {
			n, err := decimal.NewFromString(b.Close)
			if err != nil {
				return false
			}
			sum = sum.Add(n)
		}
		threshold = sum.Div(decimal.NewFromInt(20))
	case "Above price", "Below price":
		if e != nil || !threshold.IsPositive() {
			return false
		}
	default:
		return false
	}
	if strings.HasPrefix(rule.Name, "Above") {
		return close.GreaterThan(threshold)
	}
	return close.LessThan(threshold)
}
func studioBook(rows []studioItem, symbol, currency string) (decimal.Decimal, decimal.Decimal) {
	cash, units := decimal.NewFromInt(100000), decimal.Zero
	for _, x := range rows {
		if x.Currency != currency || x.Kind != "trade" {
			continue
		}
		q, _ := decimal.NewFromString(x.Quantity)
		p, _ := decimal.NewFromString(x.Price)
		if x.Name == "Sell" {
			q = q.Neg()
		}
		cash = cash.Sub(q.Mul(p))
		if x.Symbol == symbol {
			units = units.Add(q)
		}
	}
	return cash, units
}
func positiveStudio(s string) (decimal.Decimal, bool) {
	if len(s) > 22 || strings.ContainsAny(s, "eE") {
		return decimal.Zero, false
	}
	n, e := decimal.NewFromString(s)
	return n, e == nil && n.IsPositive() && n.Exponent() >= -10
}
func studioEdit(state *studioState, in studioRequest, l listing, now time.Time) error {
	name, body := strings.TrimSpace(in.Name), strings.TrimSpace(in.Body)
	if len(name) > 100 || len(body) > 6000 {
		return bad("Shorten the title or note")
	}
	row := studioItem{ID: randomID(), Kind: in.Action, Symbol: l.ID, Date: now.UTC().Format(time.RFC3339), Name: name, Body: body}
	switch in.Action {
	case "remove":
		i := slices.IndexFunc(state.Entries, func(x studioItem) bool { return x.ID == in.ID })
		if i < 0 || state.Entries[i].Kind == "trade" {
			return bad("Choose a note, event, alert or drawing")
		}
		state.Entries = slices.Delete(state.Entries, i, i+1)
		return nil
	case "reset":
		if in.Value != "RESET" {
			return bad("Confirm the paper portfolio reset")
		}
		state.Entries = slices.DeleteFunc(state.Entries, func(x studioItem) bool { return x.Kind == "trade" })
		return nil
	case "list":
		if name == "" || len(name) > 48 || strings.ContainsAny(name, "\n\r") {
			return bad("Choose a list name up to 48 characters")
		}
		ids, ok := state.Lists[name]
		if !ok && len(state.Lists) >= 20 {
			return bad("Keep up to 20 lists")
		}
		if idx := slices.Index(ids, l.ID); idx >= 0 {
			ids = slices.Delete(ids, idx, idx+1)
			if len(ids) == 0 {
				delete(state.Lists, name)
				return nil
			}
		} else if len(ids) < 100 {
			ids = append(ids, l.ID)
		} else {
			return bad("Keep up to 100 symbols in a list")
		}
		state.Lists[name] = ids
		return nil
	case "trade":
		q, ok := positiveStudio(in.Quantity)
		price, priceErr := decimal.NewFromString(l.Price)
		valid := priceErr == nil && price.IsPositive()
		if !valid || l.Price != in.Price || l.AsOf == "" {
			return bad("Refresh to confirm the latest stored quote")
		}
		if !ok || !slices.Contains([]string{"Buy", "Sell"}, name) {
			return bad("Choose buy or sell and a positive quantity")
		}
		cash, qty := studioBook(state.Entries, l.ID, l.Currency)
		if name == "Sell" && q.GreaterThan(qty) {
			return bad("Not enough simulated units")
		}
		if name == "Buy" && price.Mul(q).GreaterThan(cash) {
			return bad("Not enough simulated cash")
		}
		row.Price = l.Price
		row.Currency = l.Currency
		row.Quantity = q.String()
		row.Source = l.Source + " · " + l.AsOf
		row.Body = ""
	case "alert":
		if !slices.Contains([]string{"Above SMA20", "Below SMA20", "Above price", "Below price"}, name) {
			return bad("Choose a condition")
		}
		if strings.HasSuffix(name, "price") {
			price, ok := positiveStudio(in.Price)
			if !ok {
				return bad("Choose a positive price")
			}
			row.Price = price.String()
		}
		count := 0
		for _, entry := range state.Entries {
			if entry.Kind != "alert" {
				continue
			}
			count++
			if entry.Symbol == l.ID && entry.Name == name && entry.Price == row.Price {
				return bad("This rule already exists")
			}
		}
		if count >= 40 {
			return bad("Keep up to 40 active alerts")
		}
		row.Body = ""
	case "line":
		if !marketDate(in.Date) || !marketDate(in.End) || in.Date == in.End {
			return bad("Choose two different chart dates")
		}
		row.Date, row.End = in.Date, in.End
		row.Body = ""
	case "note":
		if name == "" || body == "" {
			return bad("Give this research note a title and a body")
		}
		if in.ID != "" {
			i := slices.IndexFunc(state.Entries, func(x studioItem) bool { return x.ID == in.ID && x.Kind == "note" && x.Symbol == l.ID })
			if i < 0 {
				return missing
			}
			row.ID = in.ID
			state.Entries[i] = row
			return nil
		}
	case "event":
		if name == "" || !marketDate(in.Date) {
			return bad("Choose a dated economic event")
		}
		row.Date = in.Date
	default:
		return bad("Unknown Markets action")
	}
	if len(state.Entries) >= 500 {
		return bad("Review old notes or reset paper trades first")
	}
	state.Entries = append(state.Entries, row)
	return nil
}

// Materialize only the facts needed for the background checker. Notebook
// contents, watchlists and trades stay sealed even while checking alerts.
func studioSignals(state studioState) []studioItem {
	events := []studioItem{}
	for _, v := range state.Entries {
		switch v.Kind {
		case "alert":
			events = append(events, studioItem{ID: v.ID, Kind: v.Kind, Name: v.Name, Symbol: v.Symbol, Price: v.Price})
		case "event":
			events = append(events, studioItem{ID: v.ID, Kind: v.Kind, Date: v.Date})
		}
	}
	return events
}
func marketStudio(a appRequest, r *http.Request) (any, error) {
	var in studioRequest
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Symbols) > 4 || len(in.Symbol) > 180 {
		return nil, bad("Compare up to four charts")
	}
	var base string
	if e := a.tx.QueryRowContext(a.ctx, "SELECT currency FROM household").Scan(&base); e != nil {
		return nil, e
	}
	item, e := a.personal("studio", "v1")
	if e != nil {
		return nil, e
	}
	state := studioState{Lists: map[string][]string{}, Entries: []studioItem{}}
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &state); e != nil {
			return nil, e
		}
	}
	var l listing
	if in.Symbol != "" {
		inst, ok := listedInstrument(a, in.Symbol, base)
		if !ok {
			return nil, missing
		}
		arr := []listing{inst}
		if e = latestQuotes(a.ctx, a.tx, "", arr); e != nil {
			return nil, e
		}
		l = arr[0]
	}
	if in.Action != "" {
		if item.Version != in.Version {
			return nil, problem{409, "Markets changed on another device. Refresh and review your changes."}
		}
		if l.ID == "" && in.Action != "reset" && in.Action != "remove" && in.Action != "event" {
			return nil, bad("Choose a listing")
		}
		if e = studioEdit(&state, in, l, time.Now()); e != nil {
			return nil, e
		}
		item, e = a.save(item, state)
		if e != nil {
			return nil, e
		}
		if in.Action == "alert" || in.Action == "event" || in.Action == "remove" {
			tile, err := a.personal("studio-signals", "v1")
			if err != nil {
				return nil, err
			}
			rules := studioSignals(state)
			if len(rules) == 0 && tile.Version > 0 {
				err = a.erase(tile.ID, tile.Version)
			} else if len(rules) > 0 {
				_, err = a.save(tile, rules)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	out := fields{"version": item.Version, "lists": state.Lists, "entries": state.Entries}
	if l.ID != "" {
		out["quote"] = l
		cash, qty := studioBook(state.Entries, l.ID, l.Currency)
		out["cash"], out["units"] = cash.String(), qty.String()
	}
	bars := map[string][]studioBar{}
	for _, symbol := range in.Symbols {
		if len(symbol) > 180 {
			return nil, bad("Invalid symbol")
		}
		if _, ok := listedInstrument(a, symbol, base); !ok {
			continue
		}
		bars[symbol], e = studioBars(a, symbol)
		if e != nil {
			return nil, e
		}
	}
	out["series"] = bars
	if in.Inspect {
		matches := map[string]string{}
		for _, v := range studioSignals(state) {
			if v.Kind != "alert" {
				continue
			}
			series, ok := bars[v.Symbol]
			if !ok {
				series, e = studioBars(a, v.Symbol)
				if e != nil {
					return nil, e
				}
				bars[v.Symbol] = series
			}
			if len(series) == 0 || strings.Contains(v.Name, "SMA20") && len(series) < 20 {
				matches[v.ID] = "Waiting for more observations"
				continue
			}
			label := "Watching"
			if studioTrigger(v, series) {
				label = "Matched"
			}
			b := series[len(series)-1]
			matches[v.ID] = label + " · " + b.Close + " on " + b.Date
		}
		out["matches"] = matches
		if len(in.Symbols) == 0 {
			out["series"] = map[string][]studioBar{}
		}
	}
	if in.Action == "" && in.Name != "" {
		quotes := []listing{}
		for _, id := range state.Lists[in.Name] {
			if listing, ok := listedInstrument(a, id, base); ok {
				quotes = append(quotes, listing)
			}
		}
		if e = latestQuotes(a.ctx, a.tx, "", quotes); e != nil {
			return nil, e
		}
		out["quotes"] = quotes
	}
	return out, nil
}
func (s *server) marketStudioCheck(ctx context.Context) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, `SELECT i.owner,i.id,i.payload FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='markets'
 WHERE i.app='markets' AND i.kind='studio-signals' AND i.audience='private' AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`)
	if e != nil {
		return e
	}
	defer rows.Close()
	type check struct {
		owner string
		rule  studioItem
	}
	var checks []check
	for rows.Next() {
		var owner, id string
		var raw []byte
		if e = rows.Scan(&owner, &id, &raw); e != nil {
			return e
		}
		decoded, err := appSeal("markets", owner, "item/"+id+"/studio-signals", raw, false)
		if err != nil {
			return err
		}
		var rules []studioItem
		if err = json.Unmarshal(decoded, &rules); err != nil {
			return err
		}
		for _, v := range rules {
			if v.Kind == "alert" || v.Kind == "event" {
				checks = append(checks, check{owner, v})
			}
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	series := map[string][]studioBar{}
	for _, check := range checks {
		a := appRequest{ctx, tx, appSession{App: "markets", member: member{ID: check.owner}}}
		rule := check.rule
		if rule.Kind == "event" {
			_, loc := memberLocalTime(a)
			if rule.Date == lifeKey(time.Now().In(loc)) {
				if e = a.notice("market-event", rule.ID); e != nil {
					return e
				}
			}
			continue
		}
		data, ok := series[rule.Symbol]
		if !ok {
			data, e = studioBars(a, rule.Symbol)
			if e != nil {
				return e
			}
			series[rule.Symbol] = data
		}
		if studioTrigger(rule, data) {
			if e = a.notice("market-signal", fmt.Sprint(rule.ID, "/", data[len(data)-1].Date)); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
