package model

import (
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"slices"
	"time"
)

// Budgets and goals use the base currency. A private payment change also
// pins its funding account and upcoming occurrence. The optional fields
// preserve the fingerprints already stored by prior versions.
type PlanWrite struct {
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
func (in PlanWrite) Validate() error {
	if in.Visibility != "private" || len(in.ID) > 128 || (in.ID == "" && in.Version != 0) || (in.ID != "" && in.Version < 1) {
		return platform.Bad("Choose a private record and its original revision")
	}
	if in.Kind != "account" && (in.Subtype != "" || in.Provider != "" || in.DisplayOrder != 0 || in.CreditLimit != "" || in.Rail != "") {
		return platform.Bad("Account fields require an account")
	}
	if in.Kind != "budget" && (in.Category != "" || in.Rollover != "" || in.StartMonth != "" || in.Threshold != 0) {
		return platform.Bad("Budget fields require a budget")
	}
	if in.Kind != "goal" && (in.Saved != "" || in.GoalArt != "" || in.EndDate != "") {
		return platform.Bad("Savings fields require a goal")
	}
	if in.Kind != "recurring" && (in.AccountID != "" || in.AccountVersion != 0 || in.NextDate != "" || in.Action != "") {
		return platform.Bad("Payment fields require a schedule")
	}
	switch in.Kind {
	case "account":
		if in.Subtype == "" || !finance.ValidCurrency(in.Currency) {
			return platform.Bad("Choose an account type and currency")
		}
	case "recurring":
		if in.ID == "" || in.AccountID == "" || len(in.AccountID) > 128 || in.AccountVersion < 1 || in.NextDate == "" || in.Date == "" || in.Note != "" ||
			!slices.Contains([]string{"amount", "skip", "reset", "future", "resetFuture"}, in.Action) {
			return platform.Bad("Choose a private schedule, payment date and account revision")
		}
	case "budget", "goal":
		if in.Date != "" {
			return platform.Bad("An opening date requires an account")
		}
	default:
		return platform.Bad("Choose a supported private record")
	}
	return nil
}

// A private schedule change is an instruction for an exact occurrence, never
// a replacement schedule. Only future payments are eligible. ChangeNext
// checks the schedule's local date, exceptions and the original revision.
func (in PlanWrite) ChangePayment(records []finance.Record, member string, now time.Time) error {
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
		return platform.Problem{Code: 409, Text: "The schedule or account changed. Review the payment calendar."}
	}
	if err := finance.ChangeNext(records, member, in.ID, finance.ScheduleChange{Version: in.Version, Date: in.Date, Action: in.Action, Amount: in.Amount}, now); err != nil {
		return MutationError(err)
	}
	return nil
}
