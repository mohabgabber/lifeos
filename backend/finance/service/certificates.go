package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
)

func CertificateRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	const route = "/api/v1/finance/certificates"
	register("POST "+route, platform.BindEndpoint(s, certificateRequest))
	register("GET "+route+"/{id}", platform.BindEndpoint(s, certificateRequest))
	for _, action := range []string{"redeem", "renewal", "resume"} {
		register("POST "+route+"/{id}/"+action, platform.BindEndpoint(s, certificateRequest))
	}
}

func certificateRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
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
	owner, id := st.Me.ID, r.PathValue("id")
	scope := r.URL.Query().Get("scope")
	if scope != "" && scope != "mine" && scope != "household" {
		return nil, platform.Bad("Choose a valid scope")
	}
	if !write {
		p, _, err := financemodel.LoadCertificate(ctx, tx, id, owner, scope, false)
		if err != nil {
			return nil, err
		}
		return financemodel.CertificateResponse(ctx, tx, p)
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var terms finance.CertificateTerms
	var action financemodel.CertificateAction
	var input any = &action
	if id == "" {
		input = &terms
	}
	if err = platform.Decode(r, input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	fingerprint := platform.Digest(r.Pattern + "\x00" + id + "\x00" + string(raw))
	var previous, oldID string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,certificate_id FROM finance_certificate_key WHERE owner=$1 AND key_hash=$2`,
		owner, platform.Digest(key)).Scan(&previous, &oldID)
	if err == nil {
		if previous != fingerprint {
			return nil, platform.Problem{Code: 409, Text: "Request key already used for a different certificate action"}
		}
		p, _, err := financemodel.LoadCertificate(ctx, tx, oldID, owner, "", true)
		if err != nil {
			return nil, err
		}
		return financemodel.CertificateResponse(ctx, tx, p)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	today := time.Now().In(s.Zone).Format(time.DateOnly)
	var p finance.CertificatePosition
	var events []finance.CertificateFlow
	if id == "" {
		p, events, err = openCertificate(ctx, tx, terms, st, today)
	} else {
		var accounts []finance.Record
		p, accounts, err = financemodel.LoadCertificate(ctx, tx, id, owner, "", true)
		if err != nil {
			return nil, err
		}
		if action.Version != p.Record.Version || p.Status != "active" {
			return nil, platform.Problem{Code: 409, Text: "This certificate changed or closed. Reload it first"}
		}
		if err = p.CheckAccounts(accounts); err != nil {
			return nil, platform.Bad(err.Error())
		}
		verb := r.Pattern[strings.LastIndex(r.Pattern, "/")+1:]
		if (verb == "renewal") != (action.Renew != nil) || verb != "redeem" && (action.Interest != "" || action.Penalty != "") {
			return nil, platform.Bad("Check the fields for this certificate action")
		}
		if p.Record.Paused != (verb == "resume") {
			return nil, platform.Problem{Code: 409, Text: "Review the current certificate status before continuing"}
		}
		if verb == "resume" {
			p.Record.Paused = false
			p.Record.Version++
		}
		events, err = p.Due(today)
		if err != nil {
			return nil, financemodel.MutationError(err)
		}
		if p.Status != "active" && verb != "resume" {
			// The maturity has priority even if the worker has not run yet.
			if err = financemodel.SaveCertificate(ctx, tx, p, events, false); err != nil {
				return nil, err
			}
			if err = tx.Commit(); err != nil {
				return nil, err
			}
			return nil, platform.Problem{Code: 409, Text: "The certificate has already matured"}
		}
		switch verb {
		case "renewal":
			p.Terms.Renew = *action.Renew
			p.Record.Version++
		case "redeem":
			var e finance.CertificateFlow
			e, err = p.Redeem(today, action.Interest, action.Penalty)
			if err != nil {
				return nil, financemodel.MutationError(err)
			}
			events = append(events, e)
		}
	}
	if err != nil {
		return nil, err
	}
	if err = financemodel.SaveCertificate(ctx, tx, p, events, id == ""); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO finance_certificate_key(owner,key_hash,fingerprint,certificate_id)
		VALUES($1,$2,$3,$4)`, owner, platform.Digest(key), fingerprint, p.Record.ID); err != nil {
		return nil, err
	}
	return financemodel.CertificateResponse(ctx, tx, p)
}

func openCertificate(ctx context.Context, tx *sql.Tx, terms finance.CertificateTerms, st State, today string) (finance.CertificatePosition, []finance.CertificateFlow, error) {
	var p finance.CertificatePosition
	dest := terms.AccountID
	if dest == terms.FundingID {
		dest = ""
	}
	accounts, err := financemodel.JournalAccounts(ctx, tx, st.Me.ID, terms.FundingID, dest)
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
	p, err = finance.NewCertificate(terms, accounts, members, st.Me.ID, "funded_"+platform.RandomID(), today)
	if err != nil {
		return p, nil, financemodel.MutationError(err)
	}
	funding := p.Funding()
	legs := []financemodel.JournalLeg{{Bucket: "account", AccountID: p.Terms.FundingID, Currency: p.Record.Currency, Amount: decimal.RequireFromString(funding.Amount)}}
	if err = financemodel.CheckJournalDebits(ctx, tx, accounts, legs, false, p.Record.Date, today); err != nil {
		return p, nil, err
	}
	due, err := p.Due(today)
	if err != nil {
		return p, nil, financemodel.MutationError(err)
	}
	return p, append([]finance.CertificateFlow{funding}, due...), nil
}
