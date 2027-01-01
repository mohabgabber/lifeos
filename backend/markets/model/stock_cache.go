package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/finance"
	"time"
)

func stockSource(market string) string {
	if market == "METALS" {
		return "iSagha · EGX MCP"
	}
	if market == "EGX" {
		return "EGX MCP"
	}
	return "StocksScores"
}

func LoadStockQuotes(ctx context.Context, tx *sql.Tx, records []finance.Record, enabled bool, now time.Time) (map[finance.Instrument]finance.StockQuote, error) {
	result := map[finance.Instrument]finance.StockQuote{}
	for _, r := range records {
		if r.Market == "" {
			continue
		}
		// Crypto is priced exclusively from retained daily closes by currentPrices.
		// Keep these keys out of the equity cache and provider paths.
		if r.Market == "CRYPTO" {
			if r.Kind == "stock" && r.Subtype != "brokerage" && r.Currency == "USD" && DigitalAssets[r.Ticker] != "" {
				result[r.Instrument()] = finance.StockQuote{Status: "unavailable", Source: "Kraken"}
			}
			continue
		}
		q := finance.StockQuote{Status: "pending", Source: stockSource(r.Market)}
		if !r.Instrument().Valid(r.Currency) || (r.Market != "US" && !enabled) {
			q.Status = "unavailable"
		}
		result[r.Instrument()] = q
	}
	if len(result) == 0 {
		return result, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT market,ticker,price,as_of,checked_at,failed,daily,sell_price FROM stock_prices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key finance.Instrument
		var price, sell sql.NullString
		var when sql.NullTime
		var checked time.Time
		var failed, daily bool
		if err := rows.Scan(&key.Market, &key.Ticker, &price, &when, &checked, &failed, &daily, &sell); err != nil {
			return nil, err
		}
		q, ok := result[key]
		if !ok || q.Status == "unavailable" {
			continue
		}
		p := MarketPrice{price.String, when.Time}
		if p.Valid(now) && (key.Market != "METALS" || (now.Sub(p.When) <= 48*time.Hour && finance.ValidStockPrice(sell.String))) {
			if key.Market == "METALS" {
				q.SellPrice = sell.String
			}
			q.Price = p.Price
			q.AsOf = p.When.UTC().Format(time.RFC3339)
			q.Status = "quoted"
			if daily {
				q.Source = "StocksScores · Daily snapshot"
			}
			if daily || failed || (key.Market == "METALS" && now.Sub(p.When) > 8*time.Hour) || now.Sub(p.When) > 24*time.Hour || now.Sub(checked) > 7*time.Hour {
				q.Status = "cached"
			}
		} else if failed || when.Valid || now.Sub(checked) > time.Minute {
			q.Status = "unavailable"
		}
		result[key] = q
	}
	return result, rows.Err()
}

// Poll on a short interval around each exchange's regular session. Outside
// that window, check at most every six hours and wake at the next open.
// The feed timestamp, not these approximate windows, describes freshness.
func NextStockCheck(now time.Time, market string) time.Time {
	if market == "METALS" {
		return now.Add(time.Hour)
	}
	zone := "America/New_York"
	if market == "EGX" {
		zone = "Africa/Cairo"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return now.Add(6 * time.Hour)
	}
	local := now.In(loc)
	next := now.Add(6 * time.Hour)
	session := tradingSession(market, local)
	if session.open != "" {
		hm := local.Format("15:04")
		closing, _ := time.Parse("15:04", session.close)
		// Preserve the post-close publication window.
		if hm >= session.open && hm < closing.Add(30*time.Minute).Format("15:04") {
			return now.Add(15 * time.Minute)
		}
		start, _ := time.Parse("15:04", session.open)
		open := time.Date(local.Year(), local.Month(), local.Day(), start.Hour(), start.Minute(), 0, 0, loc)
		if open.After(now) && open.Before(next) {
			return open
		}
	}
	return next
}

type StockBatch struct {
	Market  string    `json:"-"`
	Tickers []string  `json:"-"`
	Checked time.Time `json:"-"`
}
