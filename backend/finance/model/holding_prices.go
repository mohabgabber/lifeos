package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/finance"
	"time"
)

// Overrides are tied to a specific holding and grant. They never replace a
// public observation, reprice another member's shares or edit earlier terms.
const HoldingPriceSchema = `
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

const HoldingPriceCols = "holding,id,author,identity_key,effective_at,expires_at,coalesce(price::text,''),reason"

func ScanHoldingPrice(rows *sql.Rows) (string, finance.HoldingPrice, error) {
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

func HoldingPrices(ctx context.Context, tx *sql.Tx, records []finance.Record, at, known time.Time) (map[string]finance.HoldingPrice, error) {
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
	rows, err := tx.QueryContext(ctx, `SELECT `+HoldingPriceCols+` FROM (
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
		id, p, err := ScanHoldingPrice(rows)
		if err != nil {
			return nil, err
		}
		result[id] = p
	}
	return result, rows.Err()
}
