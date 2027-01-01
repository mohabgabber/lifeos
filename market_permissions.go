package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// The blended exchange-rate table permits retention. Latest-price access
// to a separate provider never implicitly enables its historical archive.
func archiveQuotes(venue string) bool {
	if venue == "FX" {
		return true
	}
	for _, item := range strings.Split(os.Getenv("LEDGER_ARCHIVE_VENUES"), ",") {
		if venue != "" && strings.TrimSpace(item) == venue {
			return true
		}
	}
	return false
}

func latestCachedQuotes(ctx context.Context, tx *sql.Tx, items []listing, ids []string, index map[string]int) error {
	rows, err := tx.QueryContext(ctx, `SELECT market||'-'||ticker,price,coalesce(sell_price,''),as_of,daily,failed FROM stock_prices
 WHERE NOT archive_allowed AND market||'-'||ticker=ANY($1) AND price IS NOT NULL AND as_of<=now()`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var id, price, ask string
		var at time.Time
		var daily, failed bool
		if err = rows.Scan(&id, &price, &ask, &at, &daily, &failed); err != nil {
			return err
		}
		l := &items[index[id]]
		prior, _ := time.Parse(time.RFC3339Nano, l.AsOf)
		if !at.After(prior) {
			continue
		}
		zone, err := time.LoadLocation(l.Zone)
		if err != nil {
			return err
		}
		if daily {
			zone = time.UTC
		}
		day := at.In(zone).Format(time.DateOnly)
		l.Change = ""
		if l.SessionDate != "" && l.SessionDate < day {
			prev, err := decimal.NewFromString(l.Price)
			if err != nil {
				return err
			}
			next, err := decimal.NewFromString(price)
			if err != nil {
				return err
			}
			if prev.IsPositive() {
				l.Change = next.Sub(prev).Mul(decimal.NewFromInt(100)).DivRound(prev, 4).String()
			}
		}
		l.Price, l.SellPrice, l.AsOf, l.Source, l.SessionDate, l.Status = price, ask, at.UTC().Format(time.RFC3339Nano), stockSource(l.Venue), day, "observed"
		if daily {
			l.Status = "daily"
		}
		if failed || now.Sub(at) > 24*time.Hour || l.Venue == "METALS" && now.Sub(at) > 8*time.Hour {
			l.Status = "stale"
		}
	}
	return rows.Err()
}
