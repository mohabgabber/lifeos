package markets

import (
	"context"
	"database/sql"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"log"
	"os"
	"time"
)

// The per-market row serializes reservations across replicas. Nothing stays
// locked during network I/O. A crash consumes the slot just like a failed call.
func reserveStocks(s *platform.Server, ctx context.Context, market string) (marketsmodel.StockBatch, error) {
	batch := marketsmodel.StockBatch{Market: market}
	tx, err := s.Db.BeginTx(ctx, nil)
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
        FROM stock_limits WHERE market=$1 AND next_batch<=now() FOR UPDATE SKIP LOCKED`, market).Scan(&batch.Checked, &used)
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
		batch.Tickers = marketsmodel.MetalGrades
	} else {
		tickers, err := financemodel.ActiveTickers(ctx, tx, market, batch.Checked)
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
				batch.Tickers = append(batch.Tickers, ticker)
			}
		}
		if err = rows.Err(); err != nil || len(batch.Tickers) == 0 {
			return batch, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO stock_prices(market,ticker,checked_at,next_check)
        SELECT $1,unnest($2::text[]),now(),$3
        ON CONFLICT (market,ticker) DO UPDATE SET checked_at=now(),next_check=excluded.next_check`,
		market, batch.Tickers, marketsmodel.NextStockCheck(batch.Checked, market))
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

func RefreshStocks(s *platform.Server, ctx context.Context, f marketsmodel.Feed, market string) error {
	if market != "US" && f.EgxKey == "" {
		return nil
	}
	b, err := reserveStocks(s, ctx, market)
	if err != nil || len(b.Tickers) == 0 {
		return err
	}
	snapshots := map[string]bool{}
	results := map[string]marketsmodel.MarketPrice{}
	var sells map[string]string
	if market != "US" {
		if market == "METALS" {
			results, sells, err = f.Metals(ctx)
		} else {
			results, err = f.EgxQuotes(ctx, b.Tickers)
		}
		if errors.Is(err, marketsmodel.ErrProviderDown) {
			err = marketsmodel.ErrBackoff
		}
	} else {
		// A reservation holds at most four US symbols. A slow name must
		// not prevent the other positions in the batch from updating.
		type response struct {
			ticker string
			price  marketsmodel.MarketPrice
			err    error
		}
		replies := make(chan response, len(b.Tickers))
		for _, ticker := range b.Tickers {
			go func() {
				p, e := f.UsQuote(ctx, ticker)
				replies <- response{ticker, p, e}
			}()
		}
		for range b.Tickers {
			r := <-replies
			results[r.ticker] = r.price
			if errors.Is(r.err, marketsmodel.ErrProviderDown) {
				snapshots[r.ticker] = true
			}
			if errors.Is(r.err, marketsmodel.ErrBackoff) {
				err = marketsmodel.ErrBackoff
			}
		}
		if len(snapshots) > 0 {
			if err == nil && f.Daily != nil {
				prices := f.Daily.Get(ctx, f.Client, b.Checked)
				for ticker := range snapshots {
					results[ticker] = prices[ticker]
				}
			}
			err = marketsmodel.ErrBackoff
		}
	}
	if errors.Is(err, marketsmodel.ErrBackoff) {
		if _, e := s.Db.ExecContext(ctx, `UPDATE stock_limits SET next_batch=now()+interval '15 minutes' WHERE market=$1`, market); e != nil {
			return e
		}
	}
	archive := marketsmodel.ArchiveQuotes(market)
	for _, ticker := range b.Tickers {
		p := results[ticker]
		if p.Valid(b.Checked) && (market != "METALS" || b.Checked.Sub(p.When) <= 48*time.Hour) {
			// A provider can briefly regress to an earlier trade. Never
			// overwrite a newer price or a later worker's reservation.
			res, e := s.Db.ExecContext(ctx, `UPDATE stock_prices SET price=$4,as_of=$5,failed=false,daily=$6,sell_price=NULLIF($7,''),archive_allowed=$8
                WHERE market=$1 AND ticker=$2 AND checked_at=$3 AND (as_of IS NULL
                  OR (daily=$6 AND as_of<=$5) OR (daily AND NOT $6)
                  OR ($6 AND as_of < now()-interval '5 days'))`, market, ticker, b.Checked, p.Price, p.When, snapshots[ticker], sells[ticker], archive)
			if e != nil {
				return e
			}
			if n, _ := res.RowsAffected(); n > 0 || !archive {
				continue
			}
			// A valid older event may have arrived after a newer observation.
			// Preserve it without moving the projection back in time. Do not
			// let a superseded reservation revise the same timestamp.
			_, e = s.Db.ExecContext(ctx, `SELECT retain_quote(jsonb_populate_record(NULL::stock_prices,
				jsonb_build_object('market',$1::text,'ticker',$2::text,'price',$3::text,
				'as_of',$4::timestamptz,'daily',$5::boolean,'sell_price',NULLIF($6::text,''))))
				WHERE NOT EXISTS (SELECT FROM stock_prices WHERE market=$1 AND ticker=$2 AND as_of=$4)`,
				market, ticker, p.Price, p.When, snapshots[ticker], sells[ticker])
			if e != nil {
				return e
			}
		}
		_, e := s.Db.ExecContext(ctx, `UPDATE stock_prices SET failed=true,
            next_check=CASE WHEN $4 THEN LEAST(next_check, now()+interval '15 minutes') ELSE next_check END
            WHERE market=$1 AND ticker=$2 AND checked_at=$3`, market, ticker, b.Checked, market != "METALS" && errors.Is(err, marketsmodel.ErrBackoff))
		if e != nil {
			return e
		}
	}
	return err
}

func StockWorker(s *platform.Server, ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	f := marketsmodel.Feed{Client: marketsmodel.StockClient, Daily: &marketsmodel.DailyUS{}, EgxKey: os.Getenv("EGX_API_KEY")}
	var lastSignals time.Time
	for {
		for _, market := range []string{"METALS", "EGX", "US"} {
			if err := RefreshStocks(s, ctx, f, market); err != nil && !errors.Is(err, marketsmodel.ErrQuote) {
				log.Printf("%s stock update unavailable (%T)", market, err)
			}
		}
		if time.Since(lastSignals) >= 5*time.Minute {
			lastSignals = time.Now()
			if err := marketStudioCheck(s, ctx); err != nil && ctx.Err() == nil {
				log.Printf("Market alert check deferred (%T)", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.StockWake:
		}
	}
}
