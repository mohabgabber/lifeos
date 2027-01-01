package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"reflect"
	"time"
)

type Invitation struct {
	Role           string    `json:"role"`
	FinanceEnabled bool      `json:"financeEnabled"`
	Delivery       string    `json:"delivery"`
	ID             string    `json:"id"`
	Email          string    `json:"email"`
	Expires        time.Time `json:"expires"`
}

func FetchRecords(ctx context.Context, tx *sql.Tx) ([]finance.Record, error) {
	rows, err := tx.QueryContext(ctx, "SELECT body FROM entries ORDER BY created,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []finance.Record{}
	for rows.Next() {
		var raw []byte
		var record finance.Record
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &record); err != nil {
			return nil, err
		}
		items = append(items, record)
	}
	return items, rows.Err()
}

// The household row serializes writers. Only changed records need to be sent
// back to PostgreSQL, including any sharing changes on dependent entries.
func Persist(ctx context.Context, tx *sql.Tx, before, after []finance.Record) error {
	prior := make(map[string]finance.Record, len(before))
	for _, item := range before {
		prior[item.ID] = item
	}
	changed := []finance.Record{}
	for _, item := range after {
		if previous, exists := prior[item.ID]; !exists || !reflect.DeepEqual(previous, item) {
			changed = append(changed, item)
		}
		delete(prior, item.ID)
	}
	for id := range prior {
		if _, err := tx.ExecContext(ctx, "DELETE FROM entries WHERE id=$1", id); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}
	body, err := json.Marshal(changed)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO entries(id,owner,body)
 SELECT r->>'id',r->>'owner',r FROM jsonb_array_elements($1::jsonb) r
 ON CONFLICT(id) DO UPDATE SET body=excluded.body`, body)
	return err
}

func MutationError(err error) error {
	if errors.Is(err, finance.ErrNotFound) {
		return platform.Missing
	}
	if errors.Is(err, finance.ErrConflict) {
		return platform.Problem{Code: 409, Text: err.Error()}
	}
	return platform.Bad(err.Error())
}
