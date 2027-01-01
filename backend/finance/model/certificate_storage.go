package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/shopspring/decimal"
	"lifeos/backend/internal/finance"
)

// Cash movements retain their physical direction for legacy balances.
// Principal movements are adjustments and never count as earnings or spend.
func certificateCash(r finance.Record, e finance.CertificateFlow) []finance.Record {
	var entries []finance.Record
	add := func(key, kind, classification, category, amount string) {
		if decimal.RequireFromString(amount).IsZero() {
			return
		}
		item := finance.Record{
			ID: r.ID + "." + e.Date + "." + e.Kind + "." + key, SourceID: r.ID, Owner: r.Owner, Version: 1,
			Name: r.Name + " · " + category, Category: category, Kind: kind, JournalKind: classification,
			Date: e.Date, Amount: amount, Currency: r.Currency, AccountID: r.AccountID, ToID: r.ToID,
			Visibility: r.Visibility, MemberID: r.MemberID,
		}
		if key == "fund" {
			item.AccountID, item.ToID = r.ToID, r.AccountID
		}
		if item.AccountID == item.ToID {
			item.ToID = ""
		}
		entries = append(entries, item)
	}
	principal := decimal.RequireFromString(e.PrincipalDelta)
	switch {
	case e.Kind == "funding":
		add("fund", "expense", "adjustment", "Certificate funding", e.Principal)
	case principal.IsPositive():
		// Capitalized interest is already in the principal position.
	default:
		add("return", "income", "adjustment", "Principal return", principal.Neg().String())
		add("interest", "income", "income", "Interest", e.Interest)
		add("penalty", "expense", "fee", "Redemption penalty", e.Penalty)
	}
	return entries
}

func SaveCertificate(ctx context.Context, tx *sql.Tx, p finance.CertificatePosition, events []finance.CertificateFlow, creating bool) error {
	r := p.Record
	records := []finance.Record{r}
	for _, event := range events {
		records = append(records, certificateCash(r, event)...)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('lifeos.certificate',$1,true)`, r.ID); err != nil {
		return err
	}
	// One SQL statement gives the asset and every movement the exact same
	// historical observation timestamp. The database transaction includes
	// the occurrence ledger and member-scoped retry key.
	if err := Persist(ctx, tx, nil, records); err != nil {
		return err
	}
	body, err := json.Marshal(p.Terms)
	if err != nil {
		return err
	}
	if creating {
		_, err = tx.ExecContext(ctx, `INSERT INTO finance_certificate(id,owner,terms,cycle_start,status)
			VALUES($1,$2,$3,$4,$5)`, r.ID, r.Owner, body, p.Cycle, p.Status)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE finance_certificate SET terms=$3,cycle_start=$4,status=$5 WHERE id=$1 AND owner=$2`,
			r.ID, r.Owner, body, p.Cycle, p.Status)
	}
	if err != nil || len(events) == 0 {
		return err
	}
	raw, err := json.Marshal(events)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO finance_certificate_event
		(certificate_id, day, kind, principal, principal_delta, cash_amount, expected_interest, interest, penalty)
		SELECT $1,(f->>'date')::date,f->>'kind',(f->>'principal')::numeric,(f->>'principalDelta')::numeric,
			(f->>'amount')::numeric,(f->>'expectedInterest')::numeric,(f->>'interest')::numeric,(f->>'penalty')::numeric
		FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY AS flow(f,n) ORDER BY n`, r.ID, raw)
	return err
}
