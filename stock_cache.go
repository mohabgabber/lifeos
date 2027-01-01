package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	"lifeos/internal/finance"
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

func loadStockQuotes(ctx context.Context, tx *sql.Tx, records []finance.Record, enabled bool, now time.Time) (map[finance.Instrument]finance.StockQuote, error) {
	result := map[finance.Instrument]finance.StockQuote{}
	for _, r := range records {
		if r.Market == "" {
			continue
		}
		// Crypto is priced exclusively from retained daily closes by currentPrices.
		// Keep these keys out of the equity cache and provider paths.
		if r.Market == "CRYPTO" {
			if r.Kind == "stock" && r.Subtype != "brokerage" && r.Currency == "USD" && digitalAssets[r.Ticker] != "" {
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
		p := marketPrice{price.String, when.Time}
		if p.valid(now) && (key.Market != "METALS" || (now.Sub(p.when) <= 48*time.Hour && finance.ValidStockPrice(sell.String))) {
			if key.Market == "METALS" {
				q.SellPrice = sell.String
			}
			q.Price = p.price
			q.AsOf = p.when.UTC().Format(time.RFC3339)
			q.Status = "quoted"
			if daily {
				q.Source = "StocksScores · Daily snapshot"
			}
			if daily || failed || (key.Market == "METALS" && now.Sub(p.when) > 8*time.Hour) || now.Sub(p.when) > 24*time.Hour || now.Sub(checked) > 7*time.Hour {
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
func nextStockCheck(now time.Time, market string) time.Time {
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

type stockBatch struct {
	market  string
	tickers []string
	checked time.Time
}

// The per-market row serializes reservations across replicas. Nothing stays
// locked during network I/O. A crash consumes the slot just like a failed call.
func (s *server) reserveStocks(ctx context.Context, market string) (stockBatch, error) {
	batch := stockBatch{market: market}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return batch, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO stock_limits VALUES($1,now(),now(),0) ON CONFLICT DO NOTHING`, market)
	if err != nil {
		return batch, err
	}
	var used int
	err = tx.QueryRowContext(ctx, `SELECT now(),CASE WHEN window_start<=now()-interval '24 hours' THEN 0 ELSE calls END
        FROM stock_limits WHERE market=$1 AND next_batch<=now() FOR UPDATE SKIP LOCKED`, market).Scan(&batch.checked, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return batch, nil
	}
	if err != nil {
		return batch, err
	}
	limit := 4
	if market == "EGX" {
		if used >= 64 {
			return batch, nil
		}
		limit = 20
	}
	if market == "METALS" {
		if used >= 24 {
			return batch, nil
		}
		var due bool
		err = tx.QueryRowContext(ctx, `SELECT (EXISTS(SELECT FROM entries e JOIN members m ON e.owner=m.id AND m.active WHERE body->>'market'='METALS' AND body->>'kind' IN ('gold','silver'))
            OR EXISTS(SELECT FROM finance_watch w JOIN members m ON w.member=m.id AND m.active WHERE venue='METALS')
            OR EXISTS(SELECT FROM finance_alert w JOIN members m ON w.member=m.id AND m.active WHERE venue='METALS' AND enabled))
            AND NOT EXISTS(SELECT FROM stock_prices WHERE market='METALS' AND next_check>now())`).Scan(&due)
		if err != nil || !due {
			return batch, err
		}
		// get_metals returns all five purities together. Cache them as a
		// group even when a household only owns one, without exposing them.
		batch.tickers = metalGrades
	} else {
		tickers, err := activeTickers(ctx, tx, market, batch.checked)
		if err != nil {
			return batch, err
		}
		rows, err := tx.QueryContext(ctx, `WITH holdings AS (
        SELECT ticker,CASE WHEN $1='US' THEN 'USD' ELSE 'EGP' END AS currency FROM unnest($3::text[]) ticker
        UNION SELECT ticker,CASE WHEN venue='US' THEN 'USD' ELSE 'EGP' END FROM finance_alert w JOIN members m ON w.member=m.id AND m.active WHERE venue=$1 AND enabled
        UNION SELECT ticker,CASE WHEN venue='US' THEN 'USD' ELSE 'EGP' END FROM finance_watch w JOIN members m ON w.member=m.id AND m.active WHERE venue=$1)
        SELECT h.ticker,h.currency FROM holdings h LEFT JOIN stock_prices p ON p.market=$1 AND p.ticker=h.ticker
        WHERE p.next_check IS NULL OR p.next_check<=now()
        ORDER BY p.next_check NULLS FIRST,h.ticker LIMIT $2`, market, limit, tickers)
		if err != nil {
			return batch, err
		}
		defer rows.Close()
		for rows.Next() {
			var ticker, currency string
			if err = rows.Scan(&ticker, &currency); err != nil {
				return batch, err
			}
			if (finance.Instrument{Market: market, Ticker: ticker}).Valid(currency) {
				batch.tickers = append(batch.tickers, ticker)
			}
		}
		if err = rows.Err(); err != nil || len(batch.tickers) == 0 {
			return batch, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO stock_prices(market,ticker,checked_at,next_check)
        SELECT $1,unnest($2::text[]),now(),$3
        ON CONFLICT (market,ticker) DO UPDATE SET checked_at=now(),next_check=excluded.next_check`,
		market, batch.tickers, nextStockCheck(batch.checked, market))
	if err != nil {
		return batch, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE stock_limits SET next_batch=now()+interval '10 seconds',
        calls=$2+1,window_start=CASE WHEN $2=0 THEN now() ELSE window_start END WHERE market=$1`, market, used)
	if err != nil {
		return batch, err
	}
	return batch, tx.Commit()
}

func (s *server) refreshStocks(ctx context.Context, f feed, market string) error {
	if market != "US" && f.egxKey == "" {
		return nil
	}
	b, err := s.reserveStocks(ctx, market)
	if err != nil || len(b.tickers) == 0 {
		return err
	}
	snapshots := map[string]bool{}
	results := map[string]marketPrice{}
	var sells map[string]string
	if market != "US" {
		if market == "METALS" {
			results, sells, err = f.metals(ctx)
		} else {
			results, err = f.egxQuotes(ctx, b.tickers)
		}
		if errors.Is(err, errProviderDown) {
			err = errBackoff
		}
	} else {
		// A reservation holds at most four US symbols. A slow name must
		// not prevent the other positions in the batch from updating.
		type response struct {
			ticker string
			price  marketPrice
			err    error
		}
		replies := make(chan response, len(b.tickers))
		for _, ticker := range b.tickers {
			go func() {
				p, e := f.usQuote(ctx, ticker)
				replies <- response{ticker, p, e}
			}()
		}
		for range b.tickers {
			r := <-replies
			results[r.ticker] = r.price
			if errors.Is(r.err, errProviderDown) {
				snapshots[r.ticker] = true
			}
			if errors.Is(r.err, errBackoff) {
				err = errBackoff
			}
		}
		if len(snapshots) > 0 {
			if err == nil && f.daily != nil {
				prices := f.daily.get(ctx, f.client, b.checked)
				for ticker := range snapshots {
					results[ticker] = prices[ticker]
				}
			}
			err = errBackoff
		}
	}
	if errors.Is(err, errBackoff) {
		if _, e := s.db.ExecContext(ctx, `UPDATE stock_limits SET next_batch=now()+interval '15 minutes' WHERE market=$1`, market); e != nil {
			return e
		}
	}
	archive := archiveQuotes(market)
	for _, ticker := range b.tickers {
		p := results[ticker]
		if p.valid(b.checked) && (market != "METALS" || b.checked.Sub(p.when) <= 48*time.Hour) {
			// A provider can briefly regress to an earlier trade. Never
			// overwrite a newer price or a later worker's reservation.
			res, e := s.db.ExecContext(ctx, `UPDATE stock_prices SET price=$4,as_of=$5,failed=false,daily=$6,sell_price=NULLIF($7,''),archive_allowed=$8
                WHERE market=$1 AND ticker=$2 AND checked_at=$3 AND (as_of IS NULL
                  OR (daily=$6 AND as_of<=$5) OR (daily AND NOT $6)
                  OR ($6 AND as_of < now()-interval '5 days'))`, market, ticker, b.checked, p.price, p.when, snapshots[ticker], sells[ticker], archive)
			if e != nil {
				return e
			}
			if n, _ := res.RowsAffected(); n > 0 || !archive {
				continue
			}
			// A valid older event may have arrived after a newer observation.
			// Preserve it without moving the projection back in time. Do not
			// let a superseded reservation revise the same timestamp.
			_, e = s.db.ExecContext(ctx, `SELECT retain_quote(jsonb_populate_record(NULL::stock_prices,
				jsonb_build_object('market',$1::text,'ticker',$2::text,'price',$3::text,
				'as_of',$4::timestamptz,'daily',$5::boolean,'sell_price',NULLIF($6::text,''))))
				WHERE NOT EXISTS (SELECT FROM stock_prices WHERE market=$1 AND ticker=$2 AND as_of=$4)`,
				market, ticker, p.price, p.when, snapshots[ticker], sells[ticker])
			if e != nil {
				return e
			}
		}
		_, e := s.db.ExecContext(ctx, `UPDATE stock_prices SET failed=true,
            next_check=CASE WHEN $4 THEN LEAST(next_check, now()+interval '15 minutes') ELSE next_check END
            WHERE market=$1 AND ticker=$2 AND checked_at=$3`, market, ticker, b.checked, market != "METALS" && errors.Is(err, errBackoff))
		if e != nil {
			return e
		}
	}
	return err
}

func (s *server) stockWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	f := feed{client: stockClient, daily: &dailyUS{}, egxKey: os.Getenv("EGX_API_KEY")}
	var lastSignals time.Time
	for {
		for _, market := range []string{"METALS", "EGX", "US"} {
			if err := s.refreshStocks(ctx, f, market); err != nil && !errors.Is(err, errQuote) {
				log.Printf("%s stock update unavailable (%T)", market, err)
			}
		}
		if time.Since(lastSignals) >= 5*time.Minute {
			lastSignals = time.Now()
			if err := s.marketStudioCheck(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Market alert check deferred (%T)", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.stockWake:
		}
	}
}
