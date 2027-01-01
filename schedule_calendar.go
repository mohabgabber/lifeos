package main

import (
	"encoding/json"
	"lifeos/internal/finance"
	"net/http"
)

func (s *server) scheduleCalendar(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := who(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if r.URL.Query().Get("scope") == "household" {
		return nil, forbidden
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT body FROM entries WHERE id=$1 AND owner=$2 AND body->>'kind'='recurring'`, r.PathValue("id"), me.ID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var rule finance.Record
	if err = json.Unmarshal(raw, &rule); err != nil {
		return nil, err
	}
	return map[string]any{"version": rule.Version, "items": rule.Calendar()}, nil
}
