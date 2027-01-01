package service

import (
	"context"
	"database/sql"
	"strings"
)

// Add response-only information after visibility filtering. In particular,
// never write a derived journal classification back to an immutable legacy row.
func (st *State) AccountDetails(ctx context.Context, tx *sql.Tx) error {
	owned := map[string]int{}
	legacy := map[string]int{}
	ids := []string{}
	for i, item := range st.Records {
		if item.Kind == "account" && item.Owner == st.Me.ID {
			owned[item.ID] = i
			ids = append(ids, item.ID)
		}
		if item.JournalKind == "" && strings.HasPrefix(item.ID, "journal_") {
			if strings.HasSuffix(item.ID, ".fee") {
				st.Records[i].JournalKind = "fee"
				continue
			}
			id := strings.TrimPrefix(item.ID, "journal_")
			legacy[id] = i
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,'' FROM entries
	  WHERE id=ANY($1) AND owner=$2 AND body->>'kind'='account'
	  AND finance_first_movement(id) IS NOT NULL
	  UNION ALL SELECT id,body->>'kind' FROM finance_journal WHERE id=ANY($1)`, ids, st.Me.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind string
		if err = rows.Scan(&id, &kind); err != nil {
			return err
		}
		if i, ok := owned[id]; ok && kind == "" {
			st.Records[i].HasHistory = true
		}
		if i, ok := legacy[id]; ok && kind != "" {
			st.Records[i].JournalKind = kind
		}
	}
	return rows.Err()
}
