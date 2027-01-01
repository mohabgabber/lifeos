package routing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/shopspring/decimal"
	"io"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"log"
	"net/http"
	"os"
	"slices"
	"time"
)

func Quotes(r io.Reader, base string) (map[string]string, error) {
	var rows []struct {
		Base, Quote string
		Rate        json.Number
	}
	if err := json.NewDecoder(io.LimitReader(r, 2<<20)).Decode(&rows); err != nil {
		return nil, err
	}
	result := map[string]string{base: "1"}
	for _, row := range rows {
		// The feed expresses foreign units per base unit, the ledger uses the inverse.
		if row.Base != base || row.Quote == base || !finance.ValidCurrency(row.Quote) {
			continue
		}
		rate, err := decimal.NewFromString(row.Rate.String())
		if err != nil || rate.Exponent() > 20 || rate.Exponent() < -30 || !rate.IsPositive() {
			continue
		}
		value := decimal.NewFromInt(1).DivRound(rate, 12).String()
		if finance.ParseRate(value) == nil {
			result[row.Quote] = value
		}
	}
	if len(result) < 2 {
		return nil, errors.New("no usable exchange rates")
	}
	return result, nil
}

func refresh(s *platform.Server, ctx context.Context) error {
	if os.Getenv("LEDGER_FX_DISABLED") == "1" {
		return nil
	}
	// Reserve the slot before network I/O, even for failures and simultaneous replicas.
	var base string
	err := s.Db.QueryRowContext(ctx, `UPDATE household SET checked_at=now()
 WHERE checked_at IS NULL OR checked_at<=now()-interval '6 hours' RETURNING currency`).Scan(&base)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.frankfurter.dev/v2/rates?base="+base, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("quote status %d", resp.StatusCode)
	}
	values, err := Quotes(resp.Body, base)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(values)
	_, err = s.Db.ExecContext(ctx, "UPDATE household SET quotes=$1,quoted_at=now() WHERE currency=$2", body, base)
	return err
}

const PauseSchedules = `UPDATE entries SET body=body||jsonb_build_object('paused',true,'version',coalesce((body->>'version')::int,0)+1)
 WHERE body->>'kind' IN ('recurring','certificate') AND NOT coalesce((body->>'paused')::boolean,false)`

func postSchedules(s *platform.Server, ctx context.Context) error {
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().In(s.Zone)
	// Keep the household-day fast path, but also wake when another zone's
	// calendar rolls over. All rule cursors are committed under this lock.
	res, err := tx.ExecContext(ctx, `UPDATE household SET due_check=$1
	  WHERE due_check IS DISTINCT FROM $1::date OR EXISTS(
	    SELECT FROM entries WHERE body->>'kind'='recurring' AND body ? 'timeZone' AND body ? 'nextDate'
	    AND coalesce(body->>'blocked','false')<>'true'
	    AND (body->>'nextDate')::date <= (now() AT TIME ZONE (body->>'timeZone'))::date
	  )`, now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	if count, _ := res.RowsAffected(); count == 0 {
		return nil
	}
	if err = financemodel.ProcessCertificates(s, ctx, tx, now); err != nil {
		return err
	}
	items, err := financemodel.FetchRecords(ctx, tx)
	if err != nil {
		return err
	}
	before := slices.Clone(items)
	updated, changed := finance.PostDue(items, now)
	if changed {
		if err = financemodel.Persist(ctx, tx, before, updated); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func Background(s *platform.Server, ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := postSchedules(s, ctx); err != nil {
			log.Printf("schedule check failed: %T", err)
		}
		if err := refresh(s, ctx); err != nil {
			log.Printf("FX update unavailable: %v", err)
		}
		for _, query := range []string{`DELETE FROM stock_prices p WHERE NOT EXISTS (
                SELECT FROM entries WHERE body ? 'market' AND body->>'market'=p.market
                AND (p.market='METALS' OR body->>'ticker'=p.ticker))
                AND NOT EXISTS(SELECT FROM finance_watch w JOIN members m ON m.id=w.member AND m.active
                WHERE w.venue=p.market AND (p.market='METALS' OR w.ticker=p.ticker))
                AND NOT EXISTS(SELECT FROM finance_alert a WHERE a.venue=p.market AND a.enabled AND (p.market='METALS' OR a.ticker=p.ticker))
                AND NOT EXISTS(SELECT FROM finance_listing_revision l WHERE l.market=p.market AND l.periods @> jsonb_build_array(jsonb_build_object('ticker',p.ticker)))`, "DELETE FROM lifeos_playback_relay WHERE expires<now()", "DELETE FROM limits WHERE expires<now()", "DELETE FROM sessions WHERE expires<now()", "DELETE FROM links WHERE expires<now()", "DELETE FROM request_keys WHERE created<now()-interval '7 days' AND fingerprint NOT LIKE 'plan/%'"} {
			if _, err := s.Db.ExecContext(ctx, query); err != nil {
				log.Printf("expiry cleanup failed: %T", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.Initialized:
		case <-tick.C:
		}
	}
}
