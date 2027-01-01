package service

import (
	"encoding/json"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
)

func ReviewReceipt(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, err := LoadState(ctx, tx, r, true)
	if err != nil {
		return nil, err
	}
	d, err := financemodel.EditableDocument(ctx, tx, st.Me.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var in financemodel.ReceiptInput
	if err = platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if !strings.EqualFold(d.SHA256, in.SHA256) {
		return nil, platform.Problem{Code: 409, Text: "The file changed. Review it again"}
	}
	draft, err := financemodel.ValidateReview(in)
	if err != nil {
		return nil, err
	}
	// Keep potential matches private to the uploader. Persist only the
	// reviewed receipt, which can be shared with a linked transaction.
	encoded, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	if err = financemodel.DuplicateReceipt(ctx, tx, d.Owner, d.ID, &draft); err != nil {
		return nil, err
	}
	var identical bool
	if err = tx.QueryRowContext(ctx, `SELECT review IS NOT DISTINCT FROM $2::jsonb FROM uploads WHERE id=$1`, d.ID, encoded).Scan(&identical); err != nil {
		return nil, err
	}
	if !identical {
		if d.Revision != in.Revision {
			return nil, platform.Problem{Code: 409, Text: "Receipt review changed. Reload before saving"}
		}
		err = tx.QueryRowContext(ctx, `UPDATE uploads SET review=$2,revision=revision+1 WHERE id=$1 RETURNING revision`, d.ID, encoded).Scan(&d.Revision)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"ok": true, "review": draft, "revision": d.Revision}, tx.Commit()
}
