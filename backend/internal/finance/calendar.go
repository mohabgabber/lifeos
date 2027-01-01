package finance

import (
	"errors"
	"slices"
	"strings"
	"time"
)

type OccurrenceChange struct {
	Date   string `json:"date"`
	Amount string `json:"amount,omitempty"`
}

type ScheduledDay struct {
	Date      string `json:"date"`
	Amount    string `json:"amount,omitempty"`
	Exception bool   `json:"exception"`
	Skipped   bool   `json:"skipped"`
}

func (r Record) localDay(now time.Time) string {
	if r.TimeZone != "" {
		if loc, err := time.LoadLocation(r.TimeZone); err == nil {
			now = now.In(loc)
		}
	}
	return now.Format(time.DateOnly)
}

func (r *Record) configureCalendar(in, old Record) error {
	if in.TimeZone != "" {
		if !ValidLabel(in.TimeZone, 80) || in.TimeZone == "Local" || (!strings.Contains(in.TimeZone, "/") && in.TimeZone != "UTC") {
			return errors.New("choose an IANA time zone or UTC")
		}
		if _, err := time.LoadLocation(in.TimeZone); err != nil {
			return errors.New("choose a known time zone")
		}
	}
	if in.ReminderDays < 0 || in.ReminderDays > 31 {
		return errors.New("choose a reminder between 0 and 31 days ahead")
	}
	r.TimeZone, r.ReminderEnabled, r.ReminderDays = in.TimeZone, in.ReminderEnabled, in.ReminderDays
	if len(old.Exceptions) == 0 && old.FutureDate == "" {
		return nil
	}
	if old.AccountID != r.AccountID || old.Currency != r.Currency || old.Subtype != r.Subtype || old.Date != r.Date || old.Frequency != r.Frequency || old.TimeZone != r.TimeZone {
		return errors.New("reset future changes before moving the schedule")
	}
	if r.EndDate != "" && (old.FutureDate > r.EndDate || len(old.Exceptions) > 0 && old.Exceptions[len(old.Exceptions)-1].Date > r.EndDate) {
		return errors.New("reset changes after the new end date first")
	}
	r.Exceptions = old.Exceptions
	r.FutureDate, r.FutureAmount = old.FutureDate, old.FutureAmount
	return nil
}

// The first occurrence uses the original one-off fields so older clients
// see its effective amount. Promote subsequent overrides as the rule advances.
func (r *Record) advanceCalendar() {
	if r.FutureDate != "" && r.LastDate >= r.FutureDate {
		r.Amount, r.FutureAmount, r.FutureDate = r.FutureAmount, "", ""
	}
	if len(r.Exceptions) > 0 && r.Exceptions[0].Date == r.NextDate {
		r.ExceptionDate, r.ExceptionAmount = r.Exceptions[0].Date, r.Exceptions[0].Amount
		r.Exceptions = r.Exceptions[1:]
	}
}

func (r Record) Calendar() []ScheduledDay {
	items := []ScheduledDay{}
	for i := 0; i < 240 && r.NextDate != ""; i++ {
		amt := r.nextAmount()
		items = append(items, ScheduledDay{r.NextDate, amt, r.ExceptionDate == r.NextDate, amt == ""})
		r.LastDate = r.NextDate
		r.ExceptionDate, r.ExceptionAmount = "", ""
		r.NextDate = r.nextAfter(r.LastDate)
		r.advanceCalendar()
	}
	return items
}

func (r *Record) changeCalendar(change ScheduleChange) error {
	if change.Date < r.NextDate || !slices.ContainsFunc(r.Calendar(), func(d ScheduledDay) bool { return d.Date == change.Date }) {
		return ErrConflict
	}
	if change.Action == "future" || change.Action == "amount" {
		amount, err := positive("amount", change.Amount, Scale(r.Currency))
		if err != nil {
			return err
		}
		change.Amount = amount
	} else if change.Amount != "" {
		return errors.New("only an amount change accepts an amount")
	}
	switch change.Action {
	case "future":
		r.FutureDate, r.FutureAmount = change.Date, change.Amount
	case "resetFuture":
		if r.FutureDate != change.Date {
			return ErrConflict
		}
		r.FutureDate, r.FutureAmount = "", ""
	case "amount", "skip", "reset":
		edits := slices.Clone(r.Exceptions)
		i, found := slices.BinarySearchFunc(edits, change.Date, func(e OccurrenceChange, date string) int { return strings.Compare(e.Date, date) })
		if found {
			edits = slices.Delete(edits, i, i+1)
		}
		if change.Action != "reset" {
			edits = slices.Insert(edits, i, OccurrenceChange{change.Date, change.Amount})
		}
		r.Exceptions = edits
	default:
		return errors.New("choose an occurrence or future change")
	}
	return nil
}

type Reminder struct {
	ID        string `json:"id"`
	Date      string `json:"date"`
	DaysUntil int    `json:"daysUntil"`
}

func Reminders(records []Record, owner, scope string, now time.Time) []Reminder {
	out := []Reminder{}
	if scope == "household" || owner == "" {
		return out
	}
	for _, r := range records {
		if r.Kind != "recurring" || r.Owner != owner || r.Paused || !r.ReminderEnabled || r.NextDate == "" {
			continue
		}
		day, _ := time.Parse(time.DateOnly, r.localDay(now))
		for _, item := range r.Calendar() {
			due, _ := time.Parse(time.DateOnly, item.Date)
			days := int(due.Sub(day) / (time.Hour * 24))
			if days > r.ReminderDays {
				break
			}
			if !item.Skipped {
				out = append(out, Reminder{r.ID, item.Date, days})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Reminder) int { return a.DaysUntil - b.DaysUntil })
	return out
}
