package finance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

func (r *Record) schedule(input, previous Record) error {
	r.EndDate = input.EndDate
	if r.EndDate != "" && (!validDate(r.EndDate) || r.EndDate < r.Date) {
		return errors.New("end date must be on or after the first date")
	}
	r.Paused = input.Paused
	r.Frequency = input.Frequency
	if r.Frequency != "monthly" && r.Frequency != "annual" && !(r.Kind == "recurring" && r.Frequency == "weekly") {
		return errors.New("invalid frequency")
	}
	if r.Kind == "certificate" {
		r.DocumentID = input.DocumentID
		if r.EndDate == "" || r.EndDate == r.Date {
			return errors.New("enter a maturity date after the start")
		}
		if input.Basis != "annual" && input.Basis != "monthly" {
			return errors.New("choose an annual or monthly interest rate")
		}
		r.Basis = input.Basis
		var err error
		r.Rate, err = positive("interest rate", input.Rate, 8)
		if err != nil {
			return err
		}
		if _, err := positive("interest payout", r.payout(), Scale(r.Currency)); err != nil {
			return err
		}
		if r.nextAfter("") == "" {
			return errors.New("maturity must allow one full interest period")
		}
	} else {
		if input.Subtype != "income" && input.Subtype != "expense" {
			return errors.New("select recurring income or expense")
		}
		r.Subtype = input.Subtype
		r.Category = category(input.Category)
		r.Rail = input.Rail
	}
	r.LastDate = previous.LastDate
	r.NextDate = r.nextAfter(previous.LastDate)
	if r.Kind == "recurring" {
		if err := r.configureCalendar(input, previous); err != nil {
			return err
		}
	}
	if previous.ExceptionDate != "" {
		if previous.ExceptionDate != r.NextDate || previous.AccountID != r.AccountID ||
			previous.Currency != r.Currency || previous.Subtype != r.Subtype {
			return errors.New("reset the one-time change before moving this payment")
		}
		r.ExceptionDate, r.ExceptionAmount = previous.ExceptionDate, previous.ExceptionAmount
	}
	return nil
}

type ScheduleChange struct {
	Version int    `json:"version"`
	Date    string `json:"date"`
	Action  string `json:"action"`
	Amount  string `json:"amount,omitempty"`
}

// ChangeNext edits one occurrence under the same household lock as PostDue.
// Check both the intended day and version so a stale retry cannot roll a
// change over to a different payment, even during a worker catch-up.
func ChangeNext(records []Record, userID, id string, change ScheduleChange, today time.Time) error {
	for i, rule := range records {
		if rule.ID != id || rule.Kind != "recurring" || userID == "" || rule.Owner != userID {
			continue
		}
		if change.Version != rule.Version || rule.NextDate == "" ||
			(!rule.Blocked && rule.NextDate <= rule.localDay(today)) {
			return ErrConflict
		}
		if rule.Paused && change.Action != "reset" && change.Action != "resetFuture" {
			return errors.New("resume the schedule before changing the next payment")
		}
		if change.Date != rule.NextDate || change.Action == "future" || change.Action == "resetFuture" {
			if err := rule.changeCalendar(change); err != nil {
				return err
			}
			rule.Version++
			records[i] = rule
			return nil
		}
		if change.Action != "amount" && change.Amount != "" {
			return errors.New("only a one-time amount change accepts an amount")
		}
		switch change.Action {
		case "amount":
			amount, err := positive("amount", change.Amount, Scale(rule.Currency))
			if err != nil {
				return err
			}
			rule.ExceptionDate, rule.ExceptionAmount = change.Date, amount
		case "skip":
			rule.ExceptionDate, rule.ExceptionAmount = change.Date, ""
		case "reset":
			rule.ExceptionDate, rule.ExceptionAmount = "", ""
		default:
			return errors.New("choose skip, amount or reset")
		}
		rule.Version++
		records[i] = rule
		return nil
	}
	return ErrNotFound
}

func (r Record) nextAmount() string {
	if r.Kind == "recurring" && r.ExceptionDate != "" && r.ExceptionDate == r.NextDate {
		return r.ExceptionAmount
	}
	if r.Kind == "recurring" && r.FutureDate != "" && r.NextDate >= r.FutureDate {
		return r.FutureAmount
	}
	return r.Amount
}

// Simple interest on the original principal, rounded once in native currency.
// The principal remains an asset until the holder records its redemption.
func (r Record) payout() string {
	numerator := value(r.Amount).Mul(value(r.Rate))
	divisor := int64(100)
	if r.Basis == "annual" && r.Frequency == "monthly" {
		divisor *= 12
	}
	if r.Basis == "monthly" && r.Frequency == "annual" {
		numerator = numerator.Mul(decimal.NewFromInt(12))
	}
	return numerator.DivRound(decimal.NewFromInt(divisor), Scale(r.Currency)).String()
}

// Reuse the original day every cycle. A January 31 payment falls on February's
// last day and returns to March 31. Leap day anniversaries behave similarly.
func anchoredMonth(start time.Time, months int) time.Time {
	first := time.Date(start.Year(), start.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(start.Day(), last)-1)
}

// nextAfter returns the next scheduled day strictly after the watermark.
// Compute from the anchor in constant time when a long-running rule is edited.
func (r Record) nextAfter(last string) string {
	start, err := time.Parse(time.DateOnly, r.Date)
	if err != nil {
		return ""
	}
	prev, _ := time.Parse(time.DateOnly, last)
	next := start
	switch r.Frequency {
	case "weekly":
		if !prev.Before(start) {
			weeks := int((prev.Unix() - start.Unix()) / (7 * 86400))
			next = start.AddDate(0, 0, (weeks+1)*7)
		}
	case "monthly", "annual":
		interval := 1
		if r.Frequency == "annual" {
			interval = 12
		}
		months := max(0, (prev.Year()-start.Year())*12+int(prev.Month()-start.Month()))
		months -= months % interval
		next = anchoredMonth(start, months)
		if !next.After(prev) || (r.Kind == "certificate" && months == 0) {
			next = anchoredMonth(start, months+interval)
		}
	default:
		return ""
	}
	day := next.Format(time.DateOnly)
	if next.Year() > 9999 || (r.EndDate != "" && day > r.EndDate) {
		return ""
	}
	return day
}

func (r Record) occurrence(day string, amount string) Record {
	digest := sha256.Sum256([]byte(r.ID + "\x00" + day))
	tx := Record{
		ID: hex.EncodeToString(digest[:16]), Version: 1, SourceID: r.ID,
		Owner: r.Owner, Visibility: r.Visibility, MemberID: r.MemberID,
		Kind: r.Subtype, Name: r.Name, AccountID: r.AccountID, Currency: r.Currency,
		Date: day, Amount: amount, Category: r.Category, Rail: r.Rail,
	}
	if r.Kind == "certificate" {
		tx.Kind = "income"
		tx.Amount = r.payout()
		tx.Category = "Interest"
		if label := r.Name + " interest"; validText(label, 200) {
			tx.Name = label
		}
	}
	return tx
}

// PostDue advances a bounded number of occurrences in one database write.
// The caller supplies the household's local day. Store the returned slice
// atomically with the cursors, including for paused schedules.
func PostDue(records []Record, today time.Time) ([]Record, bool) {
	changed := false
	remaining := 4096
	var seen map[string]bool
	var limits map[string]*creditLine
	for idx, r := range records {
		if r.Kind != "certificate" && r.Kind != "recurring" {
			continue
		}
		if r.Kind == "certificate" && r.Subtype == "funded" {
			// Funding, interest and redemption are one state machine. The
			// legacy rule would otherwise credit a second coupon.
			continue
		}
		day := r.localDay(today)
		if r.NextDate == "" || r.NextDate > day {
			continue
		}
		if seen == nil {
			seen = make(map[string]bool, len(records))
			limits = creditLines(records, "")
			for _, entry := range records {
				seen[entry.ID] = true
			}
		}
		r.Blocked = false
		for r.NextDate != "" && r.NextDate <= day && remaining > 0 {
			if amount := r.nextAmount(); !r.Paused && amount != "" {
				tx := r.occurrence(r.NextDate, amount)
				if !seen[tx.ID] {
					if !limits[r.AccountID].reserve(tx) {
						// Keep the intended date pending. Other schedules can
						// still advance, including repayments from this member.
						r.Blocked = true
						break
					}
					records = append(records, tx)
					seen[tx.ID] = true
				}
			}
			remaining--
			r.ExceptionDate, r.ExceptionAmount = "", ""
			r.LastDate = r.NextDate
			r.NextDate = r.nextAfter(r.LastDate)
			r.advanceCalendar()
		}
		if r.LastDate == records[idx].LastDate && r.Blocked == records[idx].Blocked {
			continue
		}
		r.Version++
		records[idx] = r
		changed = true
		if remaining == 0 {
			break
		}
	}
	return records, changed
}
