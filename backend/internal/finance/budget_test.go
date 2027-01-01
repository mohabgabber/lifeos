package finance

import "testing"

func TestBudgetRolloverAndVisibility(t *testing.T) {
	rows := bank(t, nil, "cash", "EGP", "1000", "household")
	rows = add(t, rows, "limit", Record{Kind: "budget", Name: "Food", Category: "Food", Amount: "100", Rollover: "balance", StartMonth: "2025-12", Threshold: 75, Visibility: "household"})
	for _, tx := range []struct{ id, amount, day, visibility string }{
		{"dec", "120", "2025-12-02", "private"}, {"feb", "140", "2026-02-02", "household"}, {"mar", "120", "2026-03-01", "household"},
	} {
		rows = add(t, rows, tx.id, Record{Kind: "expense", Name: "Shop", Amount: tx.amount, Date: tx.day, Visibility: tx.visibility, AccountID: "cash", Category: "FOOD"})
	}
	rows = append(rows,
		Record{ID: "refund", Owner: "owner", Kind: "income", JournalKind: "refund", Currency: "EGP", Category: "Food", Amount: "15", Date: "2026-03-02", Visibility: "household", AccountID: "cash"},
		Record{ID: "adjustment", Owner: "owner", Kind: "expense", JournalKind: "adjustment", Currency: "EGP", Category: "Food", Amount: "500", Date: "2026-03-04", Visibility: "household", AccountID: "cash"},
		Record{ID: "other", Owner: "other", Kind: "expense", Currency: "EGP", Category: "Food", Amount: "100", Date: "2026-03-04", Visibility: "household"},
	)
	check := func(actor, month, carry, available, spent, remaining, status string) {
		t.Helper()
		v := Snapshot(rows, actor, "mine", "EGP", nil)
		p := BudgetProgressFor(v, month, nil)["limit"]
		if p.Carried != carry || p.Available != available || p.Spent != spent || p.Remaining != remaining || p.Status != status {
			t.Fatalf("wrong progress for %s in %s: %+v", actor, month, p)
		}
	}
	check("owner", "2025-11", "0.00", "0.00", "0.00", "0.00", "upcoming")
	check("owner", "2025-12", "0.00", "100.00", "120.00", "-20.00", "exceeded")
	check("owner", "2026-01", "-20.00", "80.00", "0.00", "80.00", "active")
	check("owner", "2026-03", "40.00", "140.00", "105.00", "35.00", "warning")
	check("other", "2026-03", "160.00", "260.00", "105.00", "155.00", "active")
	rows[1].Rollover = "surplus"
	check("owner", "2026-03", "60.00", "160.00", "105.00", "55.00", "active")
	rows[1].Rollover = "none"
	check("owner", "2026-03", "0.00", "100.00", "105.00", "-5.00", "exceeded")
}

func TestBudgetValidationAndMissingPrices(t *testing.T) {
	plan := Record{Kind: "budget", Name: "Travel", Category: "Travel", Amount: "100", Rollover: "surplus"}
	for _, test := range []struct {
		month, policy string
		percent       int
	}{
		{"", "surplus", 75}, {"2026-00", "surplus", 75}, {"2026-01", "carry", 75}, {"2026-01", "none", 101}, {"2026-01", "balance", -1},
	} {
		plan.StartMonth, plan.Rollover, plan.Threshold = test.month, test.policy, test.percent
		if _, err := Mutate(nil, "owner", "KWD", "POST", "travel", plan, nil); err == nil {
			t.Fatal("accepted", test)
		}
	}
	plan.StartMonth, plan.Rollover, plan.Threshold = "2026-01", "balance", 0
	rows := add(t, nil, "travel", plan)
	rows = append(rows, Record{Kind: "expense", Amount: "1", Currency: "USD", Date: "2026-01-31", Category: "Travel", Owner: "owner", Visibility: "private"})
	p := BudgetProgressFor(Snapshot(rows, "owner", "mine", "EGP", nil), "2026-02", nil)["travel"]
	if p.Threshold != 80 || p.Missing != 1 || p.Status != "partial" {
		t.Fatal("hid missing prior FX", p)
	}
}
