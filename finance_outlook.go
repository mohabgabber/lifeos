package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"lifeos/internal/finance"
	"github.com/shopspring/decimal"
)

type spendSample struct {
	day, name, category string
	amount              decimal.Decimal
}

// The forecast is read-only, scoped to owned records and never builds a second
// schedule in the ledger. Posted schedule occurrences are excluded from the
// variable baseline and repeated only by the existing calendar engine.
func financeOutlook(records []finance.Record, user, base string, rates map[string]string, now time.Time) fields {
	today := lifeKey(now)
	cutoff := lifeShift(today, -89)
	horizon := now.AddDate(0, 0, 90)
	past, owned := []finance.Record{}, []finance.Record{}
	for _, r := range records {
		if r.Owner != user {
			continue
		}
		owned = append(owned, r)
		if (r.Kind == "expense" || r.Kind == "income" || r.Kind == "transfer") && r.Date > today {
			continue
		}
		past = append(past, r)
	}
	current := finance.Snapshot(past, user, "mine", base, rates)
	posted, _ := finance.PostDue(owned, horizon)
	view := finance.Snapshot(posted, user, "mine", base, rates)
	currency := func(v decimal.Decimal) string { return v.StringFixed(finance.Scale(base)) + " " + base }
	cash, net, variable := decimal.Zero, decimal.Zero, decimal.Zero
	gaps := 0
	samples := map[string][]spendSample{}
	dates := map[string]bool{}
	start := ""
	for _, r := range current.Records {
		if r.Kind == "account" {
			if !r.Archived && slices.Contains([]string{"cash", "bank", "wallet", "savings"}, r.Subtype) {
				value, err := decimal.NewFromString(current.Values[r.ID])
				if err != nil {
					gaps++
					continue
				}
				cash = cash.Add(value)
			}
			continue
		}
		if r.Kind != "expense" && r.Kind != "income" {
			continue
		}
		value, err := decimal.NewFromString(current.Values[r.ID])
		if err != nil {
			if r.Date >= cutoff {
				gaps++
			}
			continue
		}
		if start == "" || r.Date < start {
			start = r.Date
		}
		if r.Date >= cutoff {
			dates[r.Date] = true
			delta := value
			if r.Kind == "expense" {
				delta = delta.Neg()
			}
			net = net.Add(delta)
			if !r.RecurringOrigin && r.SourceID == "" {
				variable = variable.Add(delta)
			}
		}
		if r.Kind != "expense" || r.Date < lifeShift(today, -1100) {
			continue
		}
		name := strings.TrimSpace(r.Shop)
		if name == "" {
			name = strings.TrimSpace(r.Name)
		}
		if name == "" {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(name), " "))
		samples[key] = append(samples[key], spendSample{r.Date, name, r.Category, value})
	}
	history := panel("Patterns to review", "Possible subscriptions and category suggestions are inferred from your own spending. No records are modified.")
	keys := []string{}
	for k := range samples {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		rows := samples[k]
		if len(rows) < 3 {
			continue
		}
		slices.SortStableFunc(rows, func(a, b spendSample) int { return strings.Compare(a.day, b.day) })
		last := rows[len(rows)-1]
		a, b := rows[len(rows)-3], rows[len(rows)-2]
		near := func(n, tol int, x, y string) bool { return y >= lifeShift(x, n-tol) && y <= lifeShift(x, n+tol) }
		for _, cycle := range []struct {
			name            string
			days, tolerance int
		}{{"weekly", 7, 1}, {"monthly", 30, 4}, {"annual", 365, 4}} {
			if !near(cycle.days, cycle.tolerance, a.day, b.day) || !near(cycle.days, cycle.tolerance, b.day, last.day) || lifeShift(last.day, cycle.days+cycle.tolerance) < today {
				continue
			}
			title := "Recurring expense"
			if a.amount.Equal(b.amount) && b.amount.Equal(last.amount) {
				title = "Possible subscription"
			}
			history.row(last.name, title+" · "+cycle.name+" · last payment "+currency(last.amount)+" on "+last.day+" · next estimate "+lifeShift(last.day, cycle.days))
		}
		if last.day < lifeShift(today, -30) {
			continue
		}
		prices := []decimal.Decimal{}
		votes := map[string]int{}
		for _, prior := range rows[:len(rows)-1] {
			prices = append(prices, prior.amount)
			category := strings.TrimSpace(prior.category)
			if category != "" && !strings.EqualFold(category, "Other") {
				votes[category]++
			}
		}
		slices.SortFunc(prices, func(x, y decimal.Decimal) int { return x.Cmp(y) })
		usual := prices[len(prices)/2]
		if len(prices) >= 3 && last.amount.GreaterThan(usual.Mul(decimal.NewFromInt(2))) {
			history.row(last.name+" · unusual amount", currency(last.amount)+" on "+last.day+" · previous median "+currency(usual))
		}
		for category, n := range votes {
			if category != last.category && n*4 >= len(prices)*3 {
				history.row(last.name+" · consider "+category, fmt.Sprintf("%d of %d earlier expenses used this category. Review the entry dated %s.", n, len(prices), last.day))
			}
		}
	}
	if len(history.Rows) > 30 {
		history.Rows = history.Rows[:30]
	}
	if len(history.Rows) == 0 {
		history.row("No clear patterns", "A merchant needs at least three similar entries.")
	}
	plan := panel("Upcoming payments", "Next 90 days · recorded transactions and enabled schedules, including one-time changes")
	forecast := panel("Cash outlook", "Your own liquid accounts. Estimates use current conversion rates, upcoming schedules and the previous 90 days of unscheduled income and expense. Transfers and future investment flows are excluded.")
	changes := [3]decimal.Decimal{}
	slices.SortStableFunc(view.Records, func(a, b finance.Record) int { return strings.Compare(a.Date, b.Date) })
	for _, r := range view.Records {
		if r.Date <= today || r.Date > lifeKey(horizon) || (r.Kind != "expense" && r.Kind != "income") {
			continue
		}
		amount, err := decimal.NewFromString(view.Values[r.ID])
		if err != nil {
			gaps++
			continue
		}
		if r.Kind == "expense" {
			amount = amount.Neg()
		}
		for i := range changes {
			if r.Date <= lifeShift(today, 30*(i+1)) {
				changes[i] = changes[i].Add(amount)
			}
		}
		if len(plan.Rows) < 40 {
			plan.row(r.Name, r.Date+" · "+r.Kind+" · "+currency(amount))
		}
	}
	if len(plan.Rows) == 0 {
		plan.row("Nothing scheduled", "No known payments in the next 90 days.")
	}
	if gaps > 0 {
		forecast.row("Incomplete conversion rates", fmt.Sprintf("Missing base values for %d records. Update rates to see projections.", gaps))
	} else {
		forecast.row("Liquid cash", currency(cash))
		if start == "" || start > cutoff || len(dates) < 3 {
			forecast.row("Building a baseline", fmt.Sprintf("%d days with transactions in the past 90. Projections start after 90 days of history and at least three days with entries.", len(dates)))
		} else {
			for i, x := range changes {
				delta := variable.Mul(decimal.NewFromInt(int64(i + 1))).Div(decimal.NewFromInt(3)).Add(x)
				forecast.row(fmt.Sprintf("Day %d · %s", (i+1)*30, currency(cash.Add(delta))), "Estimated net savings "+currency(delta)+" · includes "+currency(x)+" scheduled")
			}
			if net.IsNegative() {
				runway := decimal.Max(decimal.Zero, cash).Mul(decimal.NewFromInt(90)).Div(net.Neg())
				forecast.row("Cash runway · "+runway.StringFixed(0)+" days", "At the average net outflow over the previous 90 days.")
			} else {
				forecast.row("No net cash burn", "Recorded income covered expenses over the previous 90 days.")
			}
		}
	}
	return fields{"panels": []*lifePanel{forecast, plan, history}}
}
