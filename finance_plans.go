package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"lifeos/internal/finance"
)

// Budgets and goals use the base currency. A private payment change also
// pins its funding account and upcoming occurrence. The optional fields
// preserve the fingerprints already stored by prior versions.
type planWrite struct {
	Subtype        string `json:"subtype,omitempty"`
	Provider       string `json:"provider,omitempty"`
	DisplayOrder   int    `json:"displayOrder,omitempty"`
	CreditLimit    string `json:"creditLimit,omitempty"`
	Rail           string `json:"rail,omitempty"`
	ID             string `json:"id,omitempty"`
	Version        int    `json:"version,omitempty"`
	Kind           string `json:"kind"`
	Visibility     string `json:"visibility"`
	Currency       string `json:"currency"`
	Name           string `json:"name"`
	Amount         string `json:"amount"`
	Note           string `json:"note,omitempty"`
	Category       string `json:"category,omitempty"`
	Rollover       string `json:"rollover,omitempty"`
	StartMonth     string `json:"startMonth,omitempty"`
	Threshold      int    `json:"threshold,omitempty"`
	GoalArt        string `json:"goalArt,omitempty"`
	Saved          string `json:"saved,omitempty"`
	EndDate        string `json:"endDate,omitempty"`
	AccountID      string `json:"accountId,omitempty"`
	AccountVersion int    `json:"accountVersion,omitempty"`
	NextDate       string `json:"nextDate,omitempty"`
	Date           string `json:"date,omitempty"`
	Action         string `json:"action,omitempty"`
}

// Keep the payload strict. A pending account save cannot archive, unshare or
// change a different kind of record. Old budget and goal fingerprints stay valid.
func (in planWrite) validate() error {
	if in.Visibility != "private" || len(in.ID) > 128 || (in.ID == "" && in.Version != 0) || (in.ID != "" && in.Version < 1) {
		return bad("Choose a private record and its original revision")
	}
	if in.Kind != "account" && (in.Subtype != "" || in.Provider != "" || in.DisplayOrder != 0 || in.CreditLimit != "" || in.Rail != "") {
		return bad("Account fields require an account")
	}
	if in.Kind != "budget" && (in.Category != "" || in.Rollover != "" || in.StartMonth != "" || in.Threshold != 0) {
		return bad("Budget fields require a budget")
	}
	if in.Kind != "goal" && (in.Saved != "" || in.GoalArt != "" || in.EndDate != "") {
		return bad("Savings fields require a goal")
	}
	if in.Kind != "recurring" && (in.AccountID != "" || in.AccountVersion != 0 || in.NextDate != "" || in.Action != "") {
		return bad("Payment fields require a schedule")
	}
	switch in.Kind {
	case "account":
		if in.Subtype == "" || !finance.ValidCurrency(in.Currency) {
			return bad("Choose an account type and currency")
		}
	case "recurring":
		if in.ID == "" || in.AccountID == "" || len(in.AccountID) > 128 || in.AccountVersion < 1 || in.NextDate == "" || in.Date == "" || in.Note != "" ||
			!slices.Contains([]string{"amount", "skip", "reset", "future", "resetFuture"}, in.Action) {
			return bad("Choose a private schedule, payment date and account revision")
		}
	case "budget", "goal":
		if in.Date != "" {
			return bad("An opening date requires an account")
		}
	default:
		return bad("Choose a supported private record")
	}
	return nil
}

func (s *server) planRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	if r.Header.Get("X-LifeOS-Device") != deviceID(sessionDigest(r)) {
		return nil, problem{409, "This plan belongs to a different sign-in"}
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 256 {
		return nil, bad("Supply an Idempotency-Key up to 256 bytes")
	}
	var in planWrite
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	check := r.URL.Path == "/api/v1/finance/plans/status"
	st, err := loadState(ctx, tx, r, !check)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(in)
	fingerprint := "plan/" + digest(string(raw))
	hashed := digest("private-plan\x00" + key)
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
		return fields{"status": status}, tx.Commit()
	}
	if err == nil {
		if old != fingerprint {
			return nil, problem{409, "This save was already used for a different change"}
		}
		return fields{"ok": true, "id": id}, tx.Commit()
	}
	if (in.Kind == "goal" || in.Kind == "budget") && in.Currency != st.Currency {
		return nil, problem{409, "The base currency changed. Review this plan before saving."}
	}
	records, err := fetchRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	before := slices.Clone(records)
	id = in.ID
	after := records
	if in.Kind == "account" {
		now := time.Now().In(s.zone)
		if in.Date > now.Format(time.DateOnly) {
			return nil, bad("The account opening date cannot be in the future")
		}
		// Use the same due-payment, historical activity and credit checks as
		// the online account editor while holding the household write lock.
		records, _ = finance.PostDue(records, now)
		old := existingAccount(records, st.Me.ID, id)
		method := http.MethodPost
		if id == "" {
			id = randomID()
		} else {
			if old.ID == "" || old.Version != in.Version || old.Visibility != "private" || old.Archived {
				return nil, problem{409, "Account changed. Check the latest version before saving."}
			}
			method = http.MethodPut
		}
		input := finance.Record{Kind: "account", Visibility: "private", Version: in.Version, Name: in.Name, Currency: in.Currency, Amount: in.Amount, Note: in.Note, Date: in.Date, Subtype: in.Subtype, Provider: in.Provider, DisplayOrder: in.DisplayOrder, CreditLimit: in.CreditLimit, Rail: in.Rail}
		after, err = finance.Mutate(records, st.Me.ID, st.Currency, method, id, input, nil)
		if err != nil {
			return nil, mutationError(err)
		}
		if old.ID != "" {
			if err = preserveAccount(ctx, tx, old, after, method); err != nil {
				return nil, err
			}
		}
		after, _ = finance.PostDue(after, now)
		if err = finance.ValidateCredit(after, st.Me.ID); err != nil {
			return nil, problem{409, err.Error()}
		}
	} else if in.Kind == "recurring" {
		if err = in.changePayment(records, st.Me.ID, time.Now().In(s.zone)); err != nil {
			return nil, err
		}
	} else {
		method := "POST"
		if id == "" {
			id = randomID()
		} else {
			method = "PUT"
			found := slices.ContainsFunc(records, func(p finance.Record) bool {
				return p.Owner == st.Me.ID && p.ID == id && p.Kind == in.Kind && p.Visibility == "private" && p.Currency == in.Currency && p.Version == in.Version
			})
			if !found {
				return nil, problem{409, "This plan changed or was removed. Review the current plan before saving."}
			}
		}
		input := finance.Record{Kind: in.Kind, Version: in.Version, Visibility: "private", Name: in.Name, Currency: in.Currency, Amount: in.Amount, Note: in.Note, Category: in.Category, Rollover: in.Rollover, Threshold: in.Threshold, StartMonth: in.StartMonth, Saved: in.Saved, GoalArt: in.GoalArt, EndDate: in.EndDate}
		after, err = finance.Mutate(records, st.Me.ID, st.Currency, method, id, input, nil)
		if err != nil {
			return nil, mutationError(err)
		}
	}
	if err = persist(ctx, tx, before, after); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO request_keys(member,key,fingerprint,record) VALUES($1,$2,$3,$4)`, st.Me.ID, hashed, fingerprint, id); err != nil {
		return nil, err
	}
	return fields{"ok": true, "id": id}, tx.Commit()
}

// A private schedule change is an instruction for an exact occurrence, never
// a replacement schedule. Only future payments are eligible. ChangeNext
// checks the schedule's local date, exceptions and the original revision.
func (in planWrite) changePayment(records []finance.Record, member string, now time.Time) error {
	var account, rule finance.Record
	for _, r := range records {
		if r.Owner != member {
			continue
		}
		if r.ID == in.AccountID && r.Kind == "account" {
			account = r
		}
		if r.ID == in.ID && r.Kind == "recurring" {
			rule = r
		}
	}
	if account.ID == "" || account.Archived || account.Version != in.AccountVersion || account.Currency != in.Currency ||
		rule.ID == "" || rule.Blocked || rule.AccountID != account.ID || rule.Currency != in.Currency || rule.Visibility != "private" ||
		rule.Version != in.Version || rule.NextDate != in.NextDate {
		return problem{409, "The schedule or account changed. Review the payment calendar."}
	}
	if err := finance.ChangeNext(records, member, in.ID, finance.ScheduleChange{Version: in.Version, Date: in.Date, Action: in.Action, Amount: in.Amount}, now); err != nil {
		return mutationError(err)
	}
	return nil
}
