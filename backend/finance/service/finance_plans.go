package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

func PlanRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	if r.Header.Get("X-LifeOS-Device") != platform.DeviceID(platform.SessionDigest(r)) {
		return nil, platform.Problem{Code: 409, Text: "This plan belongs to a different sign-in"}
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in financemodel.PlanWrite
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	check := r.URL.Path == "/api/v1/finance/plans/status"
	st, err := LoadState(ctx, tx, r, !check)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(in)
	fingerprint := "plan/" + platform.Digest(string(raw))
	hashed := platform.Digest("private-plan\x00" + key)
	var old, id string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,record FROM request_keys WHERE member=$1 AND key=$2`, st.Me.ID, hashed).Scan(&old, &id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// Check the immutable receipt before the current plan. A successful
	// save can have been edited or deleted since the response went missing.
	if check {
		status := "unposted"
		if err == nil {
			status = "different"
			if old == fingerprint {
				status = "posted"
			}
		}
		return platform.Fields{"status": status}, tx.Commit()
	}
	if err == nil {
		if old != fingerprint {
			return nil, platform.Problem{Code: 409, Text: "This save was already used for a different change"}
		}
		return platform.Fields{"ok": true, "id": id}, tx.Commit()
	}
	if (in.Kind == "goal" || in.Kind == "budget") && in.Currency != st.Currency {
		return nil, platform.Problem{Code: 409, Text: "The base currency changed. Review this plan before saving."}
	}
	records, err := financemodel.FetchRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	before := slices.Clone(records)
	id = in.ID
	after := records
	if in.Kind == "account" {
		now := time.Now().In(s.Zone)
		if in.Date > now.Format(time.DateOnly) {
			return nil, platform.Bad("The account opening date cannot be in the future")
		}
		// Use the same due-payment, historical activity and credit checks as
		// the online account editor while holding the household write lock.
		records, _ = finance.PostDue(records, now)
		old := systemmodel.ExistingAccount(records, st.Me.ID, id)
		method := http.MethodPost
		if id == "" {
			id = platform.RandomID()
		} else {
			if old.ID == "" || old.Version != in.Version || old.Visibility != "private" || old.Archived {
				return nil, platform.Problem{Code: 409, Text: "Account changed. Check the latest version before saving."}
			}
			method = http.MethodPut
		}
		input := finance.Record{Kind: "account", Visibility: "private", Version: in.Version, Name: in.Name, Currency: in.Currency, Amount: in.Amount, Note: in.Note, Date: in.Date, Subtype: in.Subtype, Provider: in.Provider, DisplayOrder: in.DisplayOrder, CreditLimit: in.CreditLimit, Rail: in.Rail}
		after, err = finance.Mutate(records, st.Me.ID, st.Currency, method, id, input, nil)
		if err != nil {
			return nil, financemodel.MutationError(err)
		}
		if old.ID != "" {
			if err = systemmodel.PreserveAccount(ctx, tx, old, after, method); err != nil {
				return nil, err
			}
		}
		after, _ = finance.PostDue(after, now)
		if err = finance.ValidateCredit(after, st.Me.ID); err != nil {
			return nil, platform.Problem{Code: 409, Text: err.Error()}
		}
	} else if in.Kind == "recurring" {
		if err = in.ChangePayment(records, st.Me.ID, time.Now().In(s.Zone)); err != nil {
			return nil, err
		}
	} else {
		method := "POST"
		if id == "" {
			id = platform.RandomID()
		} else {
			method = "PUT"
			found := slices.ContainsFunc(records, func(p finance.Record) bool {
				return p.Owner == st.Me.ID && p.ID == id && p.Kind == in.Kind && p.Visibility == "private" && p.Currency == in.Currency && p.Version == in.Version
			})
			if !found {
				return nil, platform.Problem{Code: 409, Text: "This plan changed or was removed. Review the current plan before saving."}
			}
		}
		input := finance.Record{Kind: in.Kind, Version: in.Version, Visibility: "private", Name: in.Name, Currency: in.Currency, Amount: in.Amount, Note: in.Note, Category: in.Category, Rollover: in.Rollover, Threshold: in.Threshold, StartMonth: in.StartMonth, Saved: in.Saved, GoalArt: in.GoalArt, EndDate: in.EndDate}
		after, err = finance.Mutate(records, st.Me.ID, st.Currency, method, id, input, nil)
		if err != nil {
			return nil, financemodel.MutationError(err)
		}
	}
	if err = financemodel.Persist(ctx, tx, before, after); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO request_keys(member,key,fingerprint,record) VALUES($1,$2,$3,$4)`, st.Me.ID, hashed, fingerprint, id); err != nil {
		return nil, err
	}
	return platform.Fields{"ok": true, "id": id}, tx.Commit()
}
