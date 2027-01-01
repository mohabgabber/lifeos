package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"lifeos/internal/finance"
)

// Overrides are tied to a specific holding and grant. They never replace a
// public observation, reprice another member's shares or edit earlier terms.
const holdingPriceSchema = `
CREATE TABLE IF NOT EXISTS finance_holding_price (
 id text PRIMARY KEY, holding text NOT NULL, author text NOT NULL REFERENCES members(id),
 identity_key text NOT NULL, effective_at timestamptz NOT NULL, expires_at timestamptz,
 recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 price numeric, reason text NOT NULL, key_hash text NOT NULL, fingerprint text NOT NULL,
 UNIQUE(author,key_hash), UNIQUE(holding,effective_at),
 CHECK ((price IS NULL AND expires_at IS NULL) OR
  (price IS NOT NULL AND price>0 AND expires_at IS NOT NULL AND expires_at>effective_at))
);
CREATE OR REPLACE TRIGGER immutable_holding_prices BEFORE UPDATE OR DELETE ON finance_holding_price
 FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
`

const holdingPriceCols = "holding,id,author,identity_key,effective_at,expires_at,coalesce(price::text,''),reason"

func scanHoldingPrice(rows *sql.Rows) (string, finance.HoldingPrice, error) {
	var id string
	var p finance.HoldingPrice
	var start time.Time
	var end sql.NullTime
	err := rows.Scan(&id, &p.ID, &p.Author, &p.Identity, &start, &end, &p.Price, &p.Reason)
	p.EffectiveAt = start.UTC().Format(time.RFC3339Nano)
	if end.Valid {
		p.ExpiresAt = end.Time.UTC().Format(time.RFC3339Nano)
	}
	return id, p, err
}

func holdingPrices(ctx context.Context, tx *sql.Tx, records []finance.Record, at, known time.Time) (map[string]finance.HoldingPrice, error) {
	ids := []string{}
	for _, r := range records {
		if r.Kind == "stock" || r.Kind == "gold" || r.Kind == "silver" {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// Expiry is checked after choosing the latest effective instruction so
	// a newer, expired price cannot reactivate the one it superseded.
	rows, err := tx.QueryContext(ctx, `SELECT `+holdingPriceCols+` FROM (
   SELECT DISTINCT ON(holding) * FROM finance_holding_price
   WHERE holding=ANY($1) AND effective_at<=$2 AND recorded_at<=$3
   ORDER BY holding,effective_at DESC
 ) latest WHERE expires_at>$2`, ids, at, known)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]finance.HoldingPrice)
	for rows.Next() {
		id, p, err := scanHoldingPrice(rows)
		if err != nil {
			return nil, err
		}
		result[id] = p
	}
	return result, rows.Err()
}

func (s *server) holdingPriceRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	st, err := loadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	var record finance.Record
	var body []byte
	if err = tx.QueryRowContext(ctx, `SELECT body FROM entries WHERE id=$1 AND owner=$2 AND body->>'kind' IN ('stock','gold','silver')`, id, st.Me.ID).Scan(&body); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(body, &record); err != nil {
		return nil, err
	}
	if !write {
		rows, err := tx.QueryContext(ctx, `SELECT `+holdingPriceCols+` FROM finance_holding_price WHERE holding=$1 AND author=$2 ORDER BY effective_at DESC`, id, st.Me.ID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result := []finance.HoldingPrice{}
		for rows.Next() {
			_, p, err := scanHoldingPrice(rows)
			if err != nil {
				return nil, err
			}
			result = append(result, p)
		}
		return map[string]any{"items": result}, rows.Err()
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in struct {
		Price       string `json:"price"`
		Reason      string `json:"reason"`
		EffectiveAt string `json:"effectiveAt"`
		ExpiresAt   string `json:"expiresAt"`
	}
	if err = decode(r, &in); err != nil {
		return nil, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	raw, _ := json.Marshal(in)
	fp := digest(id + "\x00" + string(raw))
	var prior string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint FROM finance_holding_price WHERE author=$1 AND key_hash=$2", st.Me.ID, digest(key)).Scan(&prior)
	if err == nil {
		if prior != fp {
			return nil, problem{409, "The key was used for a different price change"}
		}
		return done, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !finance.ValidLabel(in.Reason, 200) || in.Reason == "" {
		return nil, bad("Enter a reason up to 200 characters")
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now
	if in.EffectiveAt != "" {
		start, err = time.Parse(time.RFC3339Nano, in.EffectiveAt)
		if err != nil || start.After(now) || start.In(s.zone).Format(time.DateOnly) < record.Date {
			return nil, bad("Use an effective time between acquisition and now")
		}
	}
	var end *time.Time
	if in.Price != "" {
		if !finance.ValidStockPrice(in.Price) || record.Quantity == "0" {
			return nil, bad("Choose a positive price for an open holding")
		}
		expiry, err := time.Parse(time.RFC3339Nano, in.ExpiresAt)
		if err != nil || !expiry.After(now) || expiry.UTC().Year() > 9999 {
			return nil, bad("Specify a future expiry time")
		}
		end = &expiry
	} else if in.ExpiresAt != "" || in.EffectiveAt != "" {
		return nil, bad("Remove a price without specifying dates")
	}
	var last, until sql.NullTime
	err = tx.QueryRowContext(ctx, "SELECT effective_at,expires_at FROM finance_holding_price WHERE holding=$1 ORDER BY effective_at DESC LIMIT 1", id).Scan(&last, &until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if last.Valid && !start.Truncate(time.Microsecond).After(last.Time) {
		return nil, problem{409, "Choose a later effective time than the previous price"}
	}
	if in.Price == "" && (!until.Valid || !until.Time.After(now)) {
		return nil, problem{409, "There is no active price to remove"}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_holding_price(id,holding,author,identity_key,effective_at,expires_at,price,reason,key_hash,fingerprint)
  VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')::numeric,$8,$9,$10)`, randomID(), id, st.Me.ID, record.PriceIdentity(), start, end, in.Price, in.Reason, digest(key), fp); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT queue_snapshot($1::date)`, start.In(s.zone).Format(time.DateOnly)); err != nil {
		return nil, err
	}
	return done, tx.Commit()
}
