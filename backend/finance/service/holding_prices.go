package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

func HoldingPriceRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	st, err := LoadState(ctx, tx, r, write)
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
		rows, err := tx.QueryContext(ctx, `SELECT `+financemodel.HoldingPriceCols+` FROM finance_holding_price WHERE holding=$1 AND author=$2 ORDER BY effective_at DESC`, id, st.Me.ID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result := []finance.HoldingPrice{}
		for rows.Next() {
			_, p, err := financemodel.ScanHoldingPrice(rows)
			if err != nil {
				return nil, err
			}
			result = append(result, p)
		}
		return map[string]any{"items": result}, rows.Err()
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in struct {
		Price       string `json:"price"`
		Reason      string `json:"reason"`
		EffectiveAt string `json:"effectiveAt"`
		ExpiresAt   string `json:"expiresAt"`
	}
	if err = platform.Decode(r, &in); err != nil {
		return nil, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	raw, _ := json.Marshal(in)
	fp := platform.Digest(id + "\x00" + string(raw))
	var prior string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint FROM finance_holding_price WHERE author=$1 AND key_hash=$2", st.Me.ID, platform.Digest(key)).Scan(&prior)
	if err == nil {
		if prior != fp {
			return nil, platform.Problem{Code: 409, Text: "The key was used for a different price change"}
		}
		return platform.Done, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !finance.ValidLabel(in.Reason, 200) || in.Reason == "" {
		return nil, platform.Bad("Enter a reason up to 200 characters")
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now
	if in.EffectiveAt != "" {
		start, err = time.Parse(time.RFC3339Nano, in.EffectiveAt)
		if err != nil || start.After(now) || start.In(s.Zone).Format(time.DateOnly) < record.Date {
			return nil, platform.Bad("Use an effective time between acquisition and now")
		}
	}
	var end *time.Time
	if in.Price != "" {
		if !finance.ValidStockPrice(in.Price) || record.Quantity == "0" {
			return nil, platform.Bad("Choose a positive price for an open holding")
		}
		expiry, err := time.Parse(time.RFC3339Nano, in.ExpiresAt)
		if err != nil || !expiry.After(now) || expiry.UTC().Year() > 9999 {
			return nil, platform.Bad("Specify a future expiry time")
		}
		end = &expiry
	} else if in.ExpiresAt != "" || in.EffectiveAt != "" {
		return nil, platform.Bad("Remove a price without specifying dates")
	}
	var last, until sql.NullTime
	err = tx.QueryRowContext(ctx, "SELECT effective_at,expires_at FROM finance_holding_price WHERE holding=$1 ORDER BY effective_at DESC LIMIT 1", id).Scan(&last, &until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if last.Valid && !start.Truncate(time.Microsecond).After(last.Time) {
		return nil, platform.Problem{Code: 409, Text: "Choose a later effective time than the previous price"}
	}
	if in.Price == "" && (!until.Valid || !until.Time.After(now)) {
		return nil, platform.Problem{Code: 409, Text: "There is no active price to remove"}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_holding_price(id,holding,author,identity_key,effective_at,expires_at,price,reason,key_hash,fingerprint)
  VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')::numeric,$8,$9,$10)`, platform.RandomID(), id, st.Me.ID, record.PriceIdentity(), start, end, in.Price, in.Reason, platform.Digest(key), fp); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT queue_snapshot($1::date)`, start.In(s.Zone).Format(time.DateOnly)); err != nil {
		return nil, err
	}
	return platform.Done, tx.Commit()
}
