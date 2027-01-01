package finance

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

func usesArchive(records []Record, entry Record) bool {
	if entry.AccountID == "" && entry.ToID == "" {
		return false
	}
	for _, a := range records {
		if a.Kind == "account" && a.Archived && (a.ID == entry.AccountID || a.ID == entry.ToID) {
			return true
		}
	}
	return false
}

func (r *Record) account(input, previous Record, records []Record) error {
	switch input.Subtype {
	case "bank", "cash", "wallet", "savings", "asset", "liability":
	default:
		return errors.New("choose a supported account type")
	}
	r.Provider = strings.TrimSpace(input.Provider)
	if !ValidLabel(r.Provider, 120) {
		return errors.New("enter a provider up to 120 characters on one line")
	}
	if input.DisplayOrder < 0 || input.DisplayOrder > 999999 {
		return errors.New("display order must be between 0 and 999999")
	}
	if input.Date != "" && !validDate(input.Date) {
		return errors.New("enter a valid account opening date")
	}
	r.Date, r.DisplayOrder = input.Date, input.DisplayOrder
	r.Subtype, r.Rail = input.Subtype, strings.TrimSpace(input.Rail)
	opening, err := number(input.Amount, Scale(r.Currency))
	if err != nil {
		return errors.New("invalid opening balance for this currency")
	}
	r.Amount = opening.String()
	if r.Subtype == "liability" {
		if opening.IsPositive() {
			return errors.New("record a debt as a negative opening balance")
		}
		if input.CreditLimit != "" {
			r.CreditLimit, err = positive("credit limit", input.CreditLimit, Scale(r.Currency))
			if err != nil {
				return err
			}
			if opening.Neg().GreaterThan(value(r.CreditLimit)) {
				return errors.New("the opening debt exceeds the credit limit")
			}
		}
	} else if input.CreditLimit != "" {
		return errors.New("a credit limit applies to a liability account only")
	}
	if previous.ID == "" {
		return nil
	}
	for _, entry := range records {
		if entry.AccountID != r.ID && entry.ToID != r.ID {
			continue
		}
		if entry.Date < r.Date {
			return errors.New("the opening date cannot follow linked activity")
		}
		if r.Currency != previous.Currency {
			return errors.New("cannot change currency while entries use this account")
		}
		if entry.Kind == "expense" || entry.Kind == "income" || entry.Kind == "transfer" {
			if err := ValidateOpening(previous, *r, entry.Date); err != nil {
				return err
			}
		}
	}
	return nil
}

// A deleted legacy expense or reversed journal posting still establishes an
// opening balance and currency for the historical accounts it touched.
func ValidateOpening(previous, updated Record, firstDay string) error {
	if firstDay == "" {
		return nil
	}
	if updated.Date > firstDay {
		return errors.New("the opening date cannot follow historical activity")
	}
	if previous.Currency != updated.Currency || !value(previous.Amount).Equal(value(updated.Amount)) ||
		(previous.Subtype == "liability") != (updated.Subtype == "liability") {
		return errors.New("preserve the original balance, currency and debt status of this account and post corrections as journal adjustments")
	}
	return nil
}

type ArchiveChange struct {
	Version  int   `json:"version"`
	Archived *bool `json:"archived"`
}

// ArchiveAccount keeps the account ID, its historical balances and grants.
// A paused but unfinished schedule could be resumed, so it also blocks closure.
func ArchiveAccount(records []Record, owner, id string, change ArchiveChange, today time.Time) error {
	for index, account := range records {
		if account.ID != id || account.Kind != "account" || owner == "" || account.Owner != owner {
			continue
		}
		if change.Version != account.Version {
			return ErrConflict
		}
		if change.Archived == nil {
			return errors.New("choose whether to archive or restore the account")
		}
		if *change.Archived == account.Archived {
			return nil
		}
		if *change.Archived {
			day := today.Format(time.DateOnly)
			balance := value(account.Amount)
			for _, entry := range records {
				if entry.Owner != owner || (entry.AccountID != id && entry.ToID != id) {
					continue
				}
				if (entry.Kind == "recurring" || entry.Kind == "certificate") && entry.NextDate != "" {
					return errors.New("end or move all open schedules before archiving this account")
				}
				if entry.Subtype == "brokerage" && !value(entry.Quantity).IsZero() {
					return errors.New("close open positions before archiving their cash account")
				}
				if entry.Date > day {
					return errors.New("resolve future activity before archiving this account")
				}
				balance = balance.Add(accountDelta(entry, id))
			}
			if !balance.IsZero() {
				return errors.New("bring the account balance to zero before archiving")
			}
		}
		records[index].Archived = *change.Archived
		records[index].Version++
		return nil
	}
	return ErrNotFound
}

// A transfer fee can reference the destination for sharing checks but only
// debits the source. Never count it as money arriving at the destination.
func accountDelta(entry Record, id string) decimal.Decimal {
	if entry.Kind == "transfer" && entry.ToID == id {
		return value(entry.ToAmount)
	}
	if entry.AccountID == id {
		switch entry.Kind {
		case "income":
			return value(entry.Amount)
		case "expense", "transfer":
			return value(entry.Amount).Neg()
		}
	}
	return decimal.Zero
}

// A liability's signed balance may be negative down to the agreed limit.
// Aggregate in native currency per day so that later repayments cannot fund
// an earlier debit. The ledger and CSV endpoints share this check.
type creditLine struct {
	owner   string
	initial decimal.Decimal
	flows   map[string]decimal.Decimal
}

func creditLines(records []Record, owner string) map[string]*creditLine {
	lines := map[string]*creditLine{}
	for _, a := range records {
		if a.Kind == "account" && a.Subtype == "liability" && a.CreditLimit != "" && (owner == "" || a.Owner == owner) {
			lines[a.ID] = &creditLine{a.Owner, value(a.CreditLimit).Add(value(a.Amount)), map[string]decimal.Decimal{}}
		}
	}
	if len(lines) == 0 {
		return lines
	}
	for _, entry := range records {
		for _, id := range []string{entry.AccountID, entry.ToID} {
			if line := lines[id]; line != nil && entry.Owner == line.owner {
				line.flows[entry.Date] = line.flows[entry.Date].Add(accountDelta(entry, id))
			}
		}
	}
	return lines
}

func (l *creditLine) withinLimit() bool {
	available := l.initial
	for _, date := range slices.Sorted(maps.Keys(l.flows)) {
		available = available.Add(l.flows[date])
		if available.IsNegative() {
			return false
		}
	}
	return true
}

func (l *creditLine) reserve(entry Record) bool {
	if l == nil {
		return true
	}
	before := l.flows[entry.Date]
	delta := accountDelta(entry, entry.AccountID)
	l.flows[entry.Date] = before.Add(delta)
	if delta.IsNegative() && !l.withinLimit() {
		l.flows[entry.Date] = before
		return false
	}
	return true
}

func ValidateCredit(records []Record, owner string) error {
	for _, line := range creditLines(records, owner) {
		if !line.withinLimit() {
			return errors.New("the account would exceed its credit limit")
		}
	}
	return nil
}
