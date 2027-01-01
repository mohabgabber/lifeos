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
	"github.com/shopspring/decimal"
)

func (s *server) certificateRoutes(register func(string, endpoint)) {
	const route = "/api/v1/finance/certificates"
	register("POST "+route, s.certificateRequest)
	register("GET "+route+"/{id}", s.certificateRequest)
	for _, action := range []string{"redeem", "renewal", "resume"} {
		register("POST "+route+"/{id}/"+action, s.certificateRequest)
	}
}

type certificateAction struct {
	Version  int    `json:"version"`
	Interest string `json:"interest,omitempty"`
	Penalty  string `json:"penalty,omitempty"`
	Renew    *bool  `json:"renew,omitempty"`
}

func (s *server) certificateRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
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
	owner, id := st.Me.ID, r.PathValue("id")
	scope := r.URL.Query().Get("scope")
	if scope != "" && scope != "mine" && scope != "household" {
		return nil, bad("Choose a valid scope")
	}
	if !write {
		p, _, err := loadCertificate(ctx, tx, id, owner, scope, false)
		if err != nil {
			return nil, err
		}
		return certificateResponse(ctx, tx, p)
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var terms finance.CertificateTerms
	var action certificateAction
	var input any = &action
	if id == "" {
		input = &terms
	}
	if err = decode(r, input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	fingerprint := digest(r.Pattern + "\x00" + id + "\x00" + string(raw))
	var previous, oldID string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,certificate_id FROM finance_certificate_key WHERE owner=$1 AND key_hash=$2`,
		owner, digest(key)).Scan(&previous, &oldID)
	if err == nil {
		if previous != fingerprint {
			return nil, problem{409, "Request key already used for a different certificate action"}
		}
		p, _, err := loadCertificate(ctx, tx, oldID, owner, "", true)
		if err != nil {
			return nil, err
		}
		return certificateResponse(ctx, tx, p)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	today := time.Now().In(s.zone).Format(time.DateOnly)
	var p finance.CertificatePosition
	var events []finance.CertificateFlow
	if id == "" {
		p, events, err = openCertificate(ctx, tx, terms, st, today)
	} else {
		var accounts []finance.Record
		p, accounts, err = loadCertificate(ctx, tx, id, owner, "", true)
		if err != nil {
			return nil, err
		}
		if action.Version != p.Record.Version || p.Status != "active" {
			return nil, problem{409, "This certificate changed or closed. Reload it first"}
		}
		if err = p.CheckAccounts(accounts); err != nil {
			return nil, bad(err.Error())
		}
		verb := r.Pattern[strings.LastIndex(r.Pattern, "/")+1:]
		if (verb == "renewal") != (action.Renew != nil) || verb != "redeem" && (action.Interest != "" || action.Penalty != "") {
			return nil, bad("Check the fields for this certificate action")
		}
		if p.Record.Paused != (verb == "resume") {
			return nil, problem{409, "Review the current certificate status before continuing"}
		}
		if verb == "resume" {
			p.Record.Paused = false
			p.Record.Version++
		}
		events, err = p.Due(today)
		if err != nil {
			return nil, mutationError(err)
		}
		if p.Status != "active" && verb != "resume" {
			// The maturity has priority even if the worker has not run yet.
			if err = saveCertificate(ctx, tx, p, events, false); err != nil {
				return nil, err
			}
			if err = tx.Commit(); err != nil {
				return nil, err
			}
			return nil, problem{409, "The certificate has already matured"}
		}
		switch verb {
		case "renewal":
			p.Terms.Renew = *action.Renew
			p.Record.Version++
		case "redeem":
			var e finance.CertificateFlow
			e, err = p.Redeem(today, action.Interest, action.Penalty)
			if err != nil {
				return nil, mutationError(err)
			}
			events = append(events, e)
		}
	}
	if err != nil {
		return nil, err
	}
	if err = saveCertificate(ctx, tx, p, events, id == ""); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_certificate_key(owner,key_hash,fingerprint,certificate_id)
		VALUES($1,$2,$3,$4)`, owner, digest(key), fingerprint, p.Record.ID); err != nil {
		return nil, err
	}
	return certificateResponse(ctx, tx, p)
}

func openCertificate(ctx context.Context, tx *sql.Tx, terms finance.CertificateTerms, st state, today string) (finance.CertificatePosition, []finance.CertificateFlow, error) {
	var p finance.CertificatePosition
	dest := terms.AccountID
	if dest == terms.FundingID {
		dest = ""
	}
	accounts, err := journalAccounts(ctx, tx, st.Me.ID, terms.FundingID, dest)
	if err != nil {
		return p, nil, err
	}
	if terms.DocumentID != "" {
		var owned bool
		if err = tx.QueryRowContext(ctx, `SELECT true FROM uploads WHERE id=$1 AND owner=$2 FOR SHARE`, terms.DocumentID, st.Me.ID).Scan(&owned); err != nil {
			return p, nil, err
		}
	}
	members := map[string]bool{}
	for _, m := range st.Members {
		members[m.ID] = !m.Disabled
	}
	p, err = finance.NewCertificate(terms, accounts, members, st.Me.ID, "funded_"+randomID(), today)
	if err != nil {
		return p, nil, mutationError(err)
	}
	funding := p.Funding()
	legs := []journalLeg{{Bucket: "account", AccountID: p.Terms.FundingID, Currency: p.Record.Currency, Amount: decimal.RequireFromString(funding.Amount)}}
	if err = checkJournalDebits(ctx, tx, accounts, legs, false, p.Record.Date, today); err != nil {
		return p, nil, err
	}
	due, err := p.Due(today)
	if err != nil {
		return p, nil, mutationError(err)
	}
	return p, append([]finance.CertificateFlow{funding}, due...), nil
}

func loadCertificate(ctx context.Context, tx *sql.Tx, id, actor, scope string, ownerOnly bool) (finance.CertificatePosition, []finance.Record, error) {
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
		return p, nil, missing
	}
	// Current grants can be stricter than those at purchase.
	p.Terms.Visibility, p.Terms.MemberID = p.Record.Visibility, p.Record.MemberID
	return p, accounts, nil
}

func certificateResponse(ctx context.Context, tx *sql.Tx, p finance.CertificatePosition) (any, error) {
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
		return nil, mutationError(err)
	}
	result := map[string]any{"id": p.Record.ID, "version": p.Record.Version, "status": p.Status, "certificate": p.Record,
		"terms": p.Terms, "flows": append(flows, upcoming...)}
	return result, tx.Commit()
}

// The daily worker owns the household writer lock. Disabled members and
// closed accounts cannot receive a payment, even from a stale restored rule.
func (s *server) processCertificates(ctx context.Context, tx *sql.Tx, now time.Time) error {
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
		p, accounts, err := loadCertificate(ctx, tx, x.id, x.owner, "", true)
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
			if err = saveCertificate(ctx, tx, p, events, false); err != nil {
				return err
			}
		}
	}
	return nil
}
