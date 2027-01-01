package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/finance"
	marketsmodel "lifeos/backend/markets/model"
	"strings"
	"time"
)

func resolvedKey(listing string) (finance.Instrument, bool) {
	venue, ticker, ok := strings.Cut(listing, "-")
	return finance.Instrument{Market: venue, Ticker: ticker}, ok
}

func ActiveTickers(ctx context.Context, tx *sql.Tx, market string, now time.Time) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.body->>'ticker',coalesce(e.body->>'date','')
 FROM entries e JOIN members m ON m.id=e.owner AND m.active
 WHERE e.body->>'kind'='stock' AND e.body->>'market'=$1 AND coalesce(e.body->>'quantity','')<>'0'`, market)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []finance.Record
	for rows.Next() {
		r := finance.Record{Kind: "stock", Market: market}
		if err = rows.Scan(&r.ID, &r.Ticker, &r.Date); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	mappings, err := EquityIdentities(ctx, tx, records, now, now)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range mappings {
		if key, ok := resolvedKey(m.Listing); ok && key.Market == market {
			out = append(out, key.Ticker)
		}
	}
	return out, nil
}

func EquityIdentities(ctx context.Context, tx *sql.Tx, records []finance.Record, at, known time.Time) (map[string]marketsmodel.EquityListing, error) {
	mappings := map[string]marketsmodel.EquityListing{}
	for venue, zone := range map[string]string{"US": "America/New_York", "EGX": "Africa/Cairo"} {
		var positions []finance.Record
		for _, r := range records {
			if r.Kind == "stock" && r.Market == venue {
				positions = append(positions, r)
			}
		}
		if len(positions) == 0 {
			continue
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			return nil, err
		}
		resolved, err := marketsmodel.ResolveEquityListings(ctx, tx, positions, at.In(loc).Format(time.DateOnly), known)
		if err != nil {
			return nil, err
		}
		for id, mapping := range resolved {
			mappings[id] = mapping
		}
	}
	return mappings, nil
}

func IdentityQuotes(mappings map[string]marketsmodel.EquityListing, quotes map[finance.Instrument]finance.StockQuote) map[string]finance.StockQuote {
	out := map[string]finance.StockQuote{}
	for id, m := range mappings {
		k, ok := resolvedKey(m.Listing)
		q := quotes[k]
		if !ok || q.SessionDate < m.From {
			q = finance.StockQuote{Status: "unavailable"}
		}
		q.Listing, q.ListingFrom, q.SecurityID, q.IdentityStatus = m.Listing, m.From, m.SecurityID, m.Status
		out[id] = q
	}
	return out
}

// Durable observations remain usable during provider outages and after
// dropping a disposable cache. An imported close may predate the latest tick.
func CurrentPrices(ctx context.Context, tx *sql.Tx, records []finance.Record, mappings map[string]marketsmodel.EquityListing, enabled bool, now time.Time) (map[finance.Instrument]finance.StockQuote, error) {
	resolved := make([]finance.Record, 0, len(records))
	for _, r := range records {
		if m, ok := mappings[r.ID]; ok {
			k, ok := resolvedKey(m.Listing)
			if !ok {
				continue
			}
			r.Market, r.Ticker = k.Market, k.Ticker
		}
		if r.Market != "" {
			resolved = append(resolved, r)
		}
	}
	prices, err := marketsmodel.LoadStockQuotes(ctx, tx, resolved, enabled, now)
	if err != nil || len(prices) == 0 {
		return prices, err
	}
	keys := make([]string, 0, len(prices))
	for key, q := range prices {
		keys = append(keys, key.Market+"-"+key.Ticker)
		if t, e := time.Parse(time.RFC3339Nano, q.AsOf); e == nil {
			zone := "Africa/Cairo"
			if key.Market == "US" {
				zone = "America/New_York"
			}
			loc, e := time.LoadLocation(zone)
			if e != nil {
				return nil, e
			}
			q.SessionDate = t.In(loc).Format(time.DateOnly)
			prices[key] = q
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT k,p.close::text,coalesce(p.sell::text,''),p.observed_at,p.source,to_char(p.day,'YYYY-MM-DD')
 FROM unnest($1::text[]) k CROSS JOIN LATERAL (
 SELECT close,sell,observed_at,source,day FROM finance_prices
 WHERE listing=k AND basis='raw' AND quality NOT IN ('removed','manual') AND observed_at<=$2
 ORDER BY observed_at DESC,id DESC LIMIT 1) p`, keys, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var listing string
		var observed time.Time
		var q finance.StockQuote
		if err = rows.Scan(&listing, &q.Price, &q.SellPrice, &observed, &q.Source, &q.SessionDate); err != nil {
			return nil, err
		}
		key, _ := resolvedKey(listing)
		prev := prices[key]
		t, _ := time.Parse(time.RFC3339Nano, prev.AsOf)
		if prev.Price != "" && !observed.Truncate(time.Second).After(t) {
			continue
		}
		q.AsOf = observed.UTC().Format(time.RFC3339Nano)
		q.Status = "cached"
		prices[key] = q
	}
	return prices, rows.Err()
}
