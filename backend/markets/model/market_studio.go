package model

import (
	"encoding/json"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Paper portfolios, hypothetical fills, drawings and notes are sealed under
// Markets. Neither the Finance ledger nor a real order endpoint is involved.
type StudioItem struct {
	ID, Kind, Symbol, Name, Body, Date, End, Price, Quantity, Currency, Source string
}

type StudioState struct {
	Lists   map[string][]string
	Entries []StudioItem
}

type StudioRequest struct {
	Inspect                                                           bool
	Action, Symbol, Name, Value, Body, Date, End, Price, Quantity, ID string
	Version                                                           int
	Symbols                                                           []string
}

type StudioBar struct {
	Date, Close string
}

func StudioBars(a platform.AppRequest, symbol string) ([]StudioBar, error) {
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT DISTINCT ON (day) day::text,close::text FROM finance_prices
 WHERE listing=$1 AND basis='raw' AND quality NOT IN ('removed','manual') AND observed_at<=now() AND close>0
 ORDER BY day DESC,observed_at DESC,id DESC LIMIT 252`, symbol)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	data := []StudioBar{}
	for rows.Next() {
		var b StudioBar
		if e = rows.Scan(&b.Date, &b.Close); e != nil {
			return nil, e
		}
		data = append(data, b)
	}
	slices.Reverse(data)
	return data, rows.Err()
}

func StudioTrigger(rule StudioItem, series []StudioBar) bool {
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

func StudioBook(rows []StudioItem, symbol, currency string) (decimal.Decimal, decimal.Decimal) {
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

func StudioEdit(state *StudioState, in StudioRequest, l Listing, now time.Time) error {
	name, body := strings.TrimSpace(in.Name), strings.TrimSpace(in.Body)
	if len(name) > 100 || len(body) > 6000 {
		return platform.Bad("Shorten the title or note")
	}
	row := StudioItem{ID: platform.RandomID(), Kind: in.Action, Symbol: l.ID, Date: now.UTC().Format(time.RFC3339), Name: name, Body: body}
	switch in.Action {
	case "remove":
		i := slices.IndexFunc(state.Entries, func(x StudioItem) bool { return x.ID == in.ID })
		if i < 0 || state.Entries[i].Kind == "trade" {
			return platform.Bad("Choose a note, event, alert or drawing")
		}
		state.Entries = slices.Delete(state.Entries, i, i+1)
		return nil
	case "reset":
		if in.Value != "RESET" {
			return platform.Bad("Confirm the paper portfolio reset")
		}
		state.Entries = slices.DeleteFunc(state.Entries, func(x StudioItem) bool { return x.Kind == "trade" })
		return nil
	case "list":
		if name == "" || len(name) > 48 || strings.ContainsAny(name, "\n\r") {
			return platform.Bad("Choose a list name up to 48 characters")
		}
		ids, ok := state.Lists[name]
		if !ok && len(state.Lists) >= 20 {
			return platform.Bad("Keep up to 20 lists")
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
			return platform.Bad("Keep up to 100 symbols in a list")
		}
		state.Lists[name] = ids
		return nil
	case "trade":
		q, ok := positiveStudio(in.Quantity)
		price, priceErr := decimal.NewFromString(l.Price)
		valid := priceErr == nil && price.IsPositive()
		if !valid || l.Price != in.Price || l.AsOf == "" {
			return platform.Bad("Refresh to confirm the latest stored quote")
		}
		if !ok || !slices.Contains([]string{"Buy", "Sell"}, name) {
			return platform.Bad("Choose buy or sell and a positive quantity")
		}
		cash, qty := StudioBook(state.Entries, l.ID, l.Currency)
		if name == "Sell" && q.GreaterThan(qty) {
			return platform.Bad("Not enough simulated units")
		}
		if name == "Buy" && price.Mul(q).GreaterThan(cash) {
			return platform.Bad("Not enough simulated cash")
		}
		row.Price = l.Price
		row.Currency = l.Currency
		row.Quantity = q.String()
		row.Source = l.Source + " · " + l.AsOf
		row.Body = ""
	case "alert":
		if !slices.Contains([]string{"Above SMA20", "Below SMA20", "Above price", "Below price"}, name) {
			return platform.Bad("Choose a condition")
		}
		if strings.HasSuffix(name, "price") {
			price, ok := positiveStudio(in.Price)
			if !ok {
				return platform.Bad("Choose a positive price")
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
				return platform.Bad("This rule already exists")
			}
		}
		if count >= 40 {
			return platform.Bad("Keep up to 40 active alerts")
		}
		row.Body = ""
	case "line":
		if !MarketDate(in.Date) || !MarketDate(in.End) || in.Date == in.End {
			return platform.Bad("Choose two different chart dates")
		}
		row.Date, row.End = in.Date, in.End
		row.Body = ""
	case "note":
		if name == "" || body == "" {
			return platform.Bad("Give this research note a title and a body")
		}
		if in.ID != "" {
			i := slices.IndexFunc(state.Entries, func(x StudioItem) bool { return x.ID == in.ID && x.Kind == "note" && x.Symbol == l.ID })
			if i < 0 {
				return platform.Missing
			}
			row.ID = in.ID
			state.Entries[i] = row
			return nil
		}
	case "event":
		if name == "" || !MarketDate(in.Date) {
			return platform.Bad("Choose a dated economic event")
		}
		row.Date = in.Date
	default:
		return platform.Bad("Unknown Markets action")
	}
	if len(state.Entries) >= 500 {
		return platform.Bad("Review old notes or reset paper trades first")
	}
	state.Entries = append(state.Entries, row)
	return nil
}

// Materialize only the facts needed for the background checker. Notebook
// contents, watchlists and trades stay sealed even while checking alerts.
func StudioSignals(state StudioState) []StudioItem {
	events := []StudioItem{}
	for _, v := range state.Entries {
		switch v.Kind {
		case "alert":
			events = append(events, StudioItem{ID: v.ID, Kind: v.Kind, Name: v.Name, Symbol: v.Symbol, Price: v.Price})
		case "event":
			events = append(events, StudioItem{ID: v.ID, Kind: v.Kind, Date: v.Date})
		}
	}
	return events
}

func MarketStudio(a platform.AppRequest, r *http.Request) (any, error) {
	var in StudioRequest
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Symbols) > 4 || len(in.Symbol) > 180 {
		return nil, platform.Bad("Compare up to four charts")
	}
	var base string
	if e := a.Tx.QueryRowContext(a.Ctx, "SELECT currency FROM household").Scan(&base); e != nil {
		return nil, e
	}
	item, e := a.Personal("studio", "v1")
	if e != nil {
		return nil, e
	}
	state := StudioState{Lists: map[string][]string{}, Entries: []StudioItem{}}
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &state); e != nil {
			return nil, e
		}
	}
	var l Listing
	if in.Symbol != "" {
		inst, ok := ListedInstrument(a, in.Symbol, base)
		if !ok {
			return nil, platform.Missing
		}
		arr := []Listing{inst}
		if e = LatestQuotes(a.Ctx, a.Tx, "", arr); e != nil {
			return nil, e
		}
		l = arr[0]
	}
	if in.Action != "" {
		if item.Version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Markets changed on another device. Refresh and review your changes."}
		}
		if l.ID == "" && in.Action != "reset" && in.Action != "remove" && in.Action != "event" {
			return nil, platform.Bad("Choose a listing")
		}
		if e = StudioEdit(&state, in, l, time.Now()); e != nil {
			return nil, e
		}
		item, e = a.Save(item, state)
		if e != nil {
			return nil, e
		}
		if in.Action == "alert" || in.Action == "event" || in.Action == "remove" {
			tile, err := a.Personal("studio-signals", "v1")
			if err != nil {
				return nil, err
			}
			rules := StudioSignals(state)
			if len(rules) == 0 && tile.Version > 0 {
				err = a.Erase(tile.ID, tile.Version)
			} else if len(rules) > 0 {
				_, err = a.Save(tile, rules)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	out := platform.Fields{"version": item.Version, "lists": state.Lists, "entries": state.Entries}
	if l.ID != "" {
		out["quote"] = l
		cash, qty := StudioBook(state.Entries, l.ID, l.Currency)
		out["cash"], out["units"] = cash.String(), qty.String()
	}
	bars := map[string][]StudioBar{}
	for _, symbol := range in.Symbols {
		if len(symbol) > 180 {
			return nil, platform.Bad("Invalid symbol")
		}
		if _, ok := ListedInstrument(a, symbol, base); !ok {
			continue
		}
		bars[symbol], e = StudioBars(a, symbol)
		if e != nil {
			return nil, e
		}
	}
	out["series"] = bars
	if in.Inspect {
		matches := map[string]string{}
		for _, v := range StudioSignals(state) {
			if v.Kind != "alert" {
				continue
			}
			series, ok := bars[v.Symbol]
			if !ok {
				series, e = StudioBars(a, v.Symbol)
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
			if StudioTrigger(v, series) {
				label = "Matched"
			}
			b := series[len(series)-1]
			matches[v.ID] = label + " · " + b.Close + " on " + b.Date
		}
		out["matches"] = matches
		if len(in.Symbols) == 0 {
			out["series"] = map[string][]StudioBar{}
		}
	}
	if in.Action == "" && in.Name != "" {
		quotes := []Listing{}
		for _, id := range state.Lists[in.Name] {
			if listing, ok := ListedInstrument(a, id, base); ok {
				quotes = append(quotes, listing)
			}
		}
		if e = LatestQuotes(a.Ctx, a.Tx, "", quotes); e != nil {
			return nil, e
		}
		out["quotes"] = quotes
	}
	return out, nil
}
