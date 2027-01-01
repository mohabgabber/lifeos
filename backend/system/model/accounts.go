package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
)

func ExistingAccount(records []finance.Record, owner, id string) finance.Record {
	for _, item := range records {
		if item.Kind == "account" && item.ID == id && item.Owner == owner {
			return item
		}
	}
	return finance.Record{}
}

func PreserveAccount(ctx context.Context, tx *sql.Tx, old finance.Record, updated []finance.Record, method string) error {
	var day sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT finance_first_movement($1)", old.ID).Scan(&day); err != nil {
		return err
	}
	if !day.Valid {
		return nil
	}
	if method == http.MethodDelete {
		return platform.Problem{Code: 409, Text: "This account has activity history. Archive it instead."}
	}
	if err := finance.ValidateOpening(old, ExistingAccount(updated, old.Owner, old.ID), day.String); err != nil {
		return platform.Bad(err.Error())
	}
	return nil
}
