package finance

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type BudgetProgress struct {
	Month        string `json:"month"`
	MonthlyLimit string `json:"monthlyLimit"`
	Carried      string `json:"carried"`
	Available    string `json:"available"`
	Spent        string `json:"spent"`
	Remaining    string `json:"remaining"`
	Status       string `json:"status"`
	Threshold    int    `json:"threshold"`
	Missing      int    `json:"missing"`
}

func ValidMonth(s string) bool {
	t, err := time.Parse("2006-01", s)
	return err == nil && t.Year() >= 1900
}

func (r *Record) budgetOptions(input Record) error {
	switch input.Rollover {
	case "", "none":
		r.Rollover = "none"
	case "surplus", "balance":
		if input.StartMonth == "" {
			return errors.New("select the first month to carry budget balances from")
		}
		r.Rollover = input.Rollover
	default:
		return errors.New("choose no rollover, unused funds or the full remaining balance")
	}
	if input.StartMonth != "" && !ValidMonth(input.StartMonth) {
		return errors.New("enter a budget start month as YYYY-MM")
	}
	r.StartMonth = input.StartMonth
	r.Threshold = input.Threshold
	if r.Threshold == 0 {
		r.Threshold = 80
	}
	if r.Threshold < 1 || r.Threshold > 100 {
		return errors.New("choose an alert threshold from 1 to 100 percent")
	}
	return nil
}

func monthIndex(s string) int {
	t, _ := time.Parse("2006-01", s)
	return t.Year()*12 + int(t.Month())
}

type budgetKey struct{ owner, category string }

// BudgetProgressFor derives spending from this viewer's authorized records.
// A shared plan never conveys access to the owner's private purchases.
// Conversion operates on the effective day, including for a later refund.
func BudgetProgressFor(v View, month string, convert func(Record) (decimal.Decimal, bool)) map[string]BudgetProgress {
	result := map[string]BudgetProgress{}
	if !ValidMonth(month) {
		return result
	}
	plans := map[budgetKey]Record{}
	for _, row := range v.Records {
		if row.Kind == "budget" {
			plans[budgetKey{row.Owner, strings.ToLower(row.Category)}] = row
		}
	}
	scale := Scale(v.BaseCurrency)
	spend := map[string]map[string]decimal.Decimal{}
	missing := map[string]int{}
	for _, row := range v.Records {
		if row.JournalKind == "adjustment" || (row.Kind != "expense" && row.JournalKind != "refund") || len(row.Date) < 7 {
			continue
		}
		period := row.Date[:7]
		plan, ok := plans[budgetKey{row.Owner, strings.ToLower(row.Category)}]
		if !ok || period < plan.StartMonth || period > month ||
			(period != month && (plan.Rollover == "" || plan.Rollover == "none")) {
			continue
		}
		amount := value(row.Amount)
		if row.Currency != v.BaseCurrency {
			if convert == nil {
				missing[plan.ID]++
				continue
			}
			amount, ok = convert(row)
			if !ok {
				missing[plan.ID]++
				continue
			}
			amount = amount.Round(scale)
		}
		if row.JournalKind == "refund" {
			amount = amount.Neg()
		}
		if spend[plan.ID] == nil {
			spend[plan.ID] = map[string]decimal.Decimal{}
		}
		spend[plan.ID][period] = spend[plan.ID][period].Add(amount)
	}
	for _, plan := range plans {
		limit, carry := value(plan.Amount), decimal.Zero
		periods := spend[plan.ID]
		current := periods[month]
		if (plan.Rollover == "surplus" || plan.Rollover == "balance") && ValidMonth(plan.StartMonth) && plan.StartMonth < month {
			// Jump across empty months, including those between two sparse
			// transactions. Surplus mode discards debt at each month end.
			next := monthIndex(plan.StartMonth)
			for _, period := range slices.Sorted(maps.Keys(periods)) {
				if period >= month {
					break
				}
				end := monthIndex(period) + 1
				carry = carry.Add(limit.Mul(decimal.NewFromInt(int64(end - next)))).Sub(periods[period])
				if plan.Rollover == "surplus" && carry.IsNegative() {
					carry = decimal.Zero
				}
				next = end
			}
			carry = carry.Add(limit.Mul(decimal.NewFromInt(int64(monthIndex(month) - next))))
		}
		available := limit.Add(carry)
		threshold := plan.Threshold
		if threshold == 0 {
			threshold = 80
		}
		status := "active"
		switch {
		case plan.StartMonth > month:
			status, available = "upcoming", decimal.Zero
		case missing[plan.ID] > 0:
			status = "partial"
		case current.GreaterThan(available):
			status = "exceeded"
		case current.Mul(decimal.NewFromInt(100)).GreaterThanOrEqual(available.Mul(decimal.NewFromInt(int64(threshold)))):
			status = "warning"
		}
		result[plan.ID] = BudgetProgress{
			Month: month, MonthlyLimit: limit.StringFixed(scale), Carried: carry.StringFixed(scale), Available: available.StringFixed(scale),
			Spent: current.StringFixed(scale), Remaining: available.Sub(current).StringFixed(scale), Status: status,
			Threshold: threshold, Missing: missing[plan.ID],
		}
	}
	return result
}
