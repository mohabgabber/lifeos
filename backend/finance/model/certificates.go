package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"time"
)

type CertificateAction struct {
	Version  int    `json:"version"`
	Interest string `json:"interest,omitempty"`
	Penalty  string `json:"penalty,omitempty"`
	Renew    *bool  `json:"renew,omitempty"`
}

func LoadCertificate(ctx context.Context, tx *sql.Tx, id, actor, scope string, ownerOnly bool) (finance.CertificatePosition, []finance.Record, error) {
	var p finance.CertificatePosition
	var record, terms, source, dest []byte
	err := tx.QueryRowContext(ctx, `SELECT e.body,c.terms,to_char(c.cycle_start,'YYYY-MM-DD'),c.status,a.body,b.body
		FROM finance_certificate c JOIN entries e ON e.id=c.id AND e.owner=c.owner
		JOIN entries a ON a.id=e.body->>'toId' AND a.owner=c.owner
		JOIN entries b ON b.id=e.body->>'accountId' AND b.owner=c.owner
		WHERE c.id=$1 AND (NOT $2 OR c.owner=$3)`, id, ownerOnly, actor).Scan(&record, &terms, &p.Cycle, &p.Status, &source, &dest)
	if err != nil {
		return p, nil, err
	}
	accounts := make([]finance.Record, 2)
	for _, item := range []struct {
		body   []byte
		target any
	}{{record, &p.Record}, {terms, &p.Terms}, {source, &accounts[0]}, {dest, &accounts[1]}} {
		if err = json.Unmarshal(item.body, item.target); err != nil {
			return p, nil, err
		}
	}
	if !p.Visible(accounts, actor, scope) {
		return p, nil, platform.Missing
	}
	// Current grants can be stricter than those at purchase.
	p.Terms.Visibility, p.Terms.MemberID = p.Record.Visibility, p.Record.MemberID
	return p, accounts, nil
}

func CertificateResponse(ctx context.Context, tx *sql.Tx, p finance.CertificatePosition) (any, error) {
	rows, err := tx.QueryContext(ctx, `SELECT to_char(day,'YYYY-MM-DD'),kind,principal::text,principal_delta::text,
		interest::text,expected_interest::text,penalty::text,cash_amount::text
		FROM finance_certificate_event WHERE certificate_id=$1 ORDER BY day,seq`, p.Record.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var flows []finance.CertificateFlow
	for rows.Next() {
		f := finance.CertificateFlow{Status: "posted"}
		if err = rows.Scan(&f.Date, &f.Kind, &f.Principal, &f.PrincipalDelta, &f.Interest, &f.ExpectedInterest, &f.Penalty, &f.Amount); err != nil {
			return nil, err
		}
		flows = append(flows, f)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	upcoming, err := p.Forecast()
	if err != nil {
		return nil, MutationError(err)
	}
	result := map[string]any{"id": p.Record.ID, "version": p.Record.Version, "status": p.Status, "certificate": p.Record,
		"terms": p.Terms, "flows": append(flows, upcoming...)}
	return result, tx.Commit()
}

// The daily worker owns the household writer lock. Disabled members and
// closed accounts cannot receive a payment, even from a stale restored rule.
func ProcessCertificates(s *platform.Server, ctx context.Context, tx *sql.Tx, now time.Time) error {
	today := now.Format(time.DateOnly)
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.owner FROM finance_certificate c
		JOIN entries e ON e.id=c.id AND e.owner=c.owner
		JOIN members m ON m.id=c.owner AND m.active
		JOIN entries a ON a.id=e.body->>'toId' AND a.owner=c.owner
		JOIN entries b ON b.id=e.body->>'accountId' AND b.owner=c.owner
		WHERE c.status='active' AND e.body->>'nextDate'<=$1
		AND NOT coalesce((e.body->>'paused')::boolean,false)
		AND NOT coalesce((a.body->>'archived')::boolean,false)
		AND NOT coalesce((b.body->>'archived')::boolean,false) ORDER BY c.id`, today)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pending struct{ id, owner string }
	var batch []pending
	for rows.Next() {
		var x pending
		if err = rows.Scan(&x.id, &x.owner); err != nil {
			return err
		}
		batch = append(batch, x)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, x := range batch {
		p, accounts, err := LoadCertificate(ctx, tx, x.id, x.owner, "", true)
		if err != nil {
			return err
		}
		if err = p.CheckAccounts(accounts); err != nil {
			return err
		}
		events, err := p.Due(today)
		if err != nil {
			return err
		}
		if len(events) > 0 {
			if err = SaveCertificate(ctx, tx, p, events, false); err != nil {
				return err
			}
		}
	}
	return nil
}
