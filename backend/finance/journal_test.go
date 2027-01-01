package finance

import (
	"github.com/shopspring/decimal"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestJournalBalanceAndProjection(t *testing.T) {
	st := financeservice.State{Me: platform.Member{ID: "owner"}, Currency: "EGP"}
	accounts := []finance.Record{
		{ID: "a", Kind: "account", Owner: "owner", Currency: "EGP", Amount: "100", Visibility: "household"},
		{ID: "b", Kind: "account", Owner: "owner", Currency: "EGP", Amount: "0", Visibility: "household"},
		{ID: "c", Kind: "account", Owner: "owner", Currency: "KWD", Amount: "0", Visibility: "household"},
		{ID: "d", Kind: "account", Owner: "owner", Currency: "JPY", Amount: "0", Visibility: "private"},
	}
	for _, test := range []struct {
		kind, to, received, fee, sourceBalance, destBalance string
		legs                                                int
	}{
		{"income", "", "", "", "103.00", "", 2},
		{"expense", "", "", "", "97.00", "", 2},
		{"fee", "", "", "", "97.00", "", 2},
		{"refund", "", "", "", "103.00", "", 2},
		{"transfer", "b", "", "0.00", "97.00", "3.00", 2},
		{"transfer", "b", "3.00", "0.01", "96.99", "3.00", 4},
		{"transfer", "c", "1.111", "0.01", "96.99", "1.111", 6},
		{"transfer", "d", "35", "", "97.00", "35", 4},
	} {
		in := financemodel.JournalInput{Kind: test.kind, AccountID: "a", ToID: test.to, ToAmount: test.received, Fee: test.fee,
			Amount: "3.00", Date: "2026-01-03", Name: " Example "}
		body, projections, err := financeservice.BuildJournal(in, "tx", st, accounts, in.Date)
		if err != nil {
			t.Fatal(test, err)
		}
		if body.Kind != test.kind || body.Name != "Example" || body.Amount != "3" || body.Visibility != "private" {
			t.Fatal(body)
		}
		if projections[0].JournalKind != test.kind || (len(projections) == 2 && projections[1].JournalKind != "fee") {
			t.Fatalf("lost journal classification: %+v", projections)
		}
		if test.to == "c" && body.Rate != "0.370333333333333333333333" {
			t.Fatal(body.Rate)
		}
		sums := map[string]decimal.Decimal{}
		legs := body.Postings()
		if len(legs) != test.legs {
			t.Fatal(test, legs)
		}
		for _, p := range legs {
			sums[p.Currency] = sums[p.Currency].Add(p.Amount)
		}
		for code, n := range sums {
			if !n.IsZero() {
				t.Fatalf("%s imbalance: %s", code, n)
			}
		}
		v := finance.Snapshot(slices.Concat(accounts, projections), "owner", "mine", "EGP", nil)
		if v.Balances["a"] != test.sourceBalance || v.Balances[test.to] != test.destBalance {
			t.Fatal(test, v.Balances)
		}
		if test.to == "b" && test.fee == "0.00" && v.NetWorth != "100.00" {
			t.Fatal(v.NetWorth)
		}
	}

	good := financemodel.JournalInput{Kind: "transfer", AccountID: "a", ToID: "c", Amount: "3", ToAmount: "1.111", Fee: "0.01", Name: "Move", Date: "2026-01-01"}
	for _, corrupt := range []func(*financemodel.JournalInput){
		func(j *financemodel.JournalInput) { j.Amount = "0.001" },
		func(j *financemodel.JournalInput) { j.Fee = "-1" },
		func(j *financemodel.JournalInput) { j.Fee = "0.001" },
		func(j *financemodel.JournalInput) { j.Fee = "1e-2" },
		func(j *financemodel.JournalInput) { j.Currency = "KWD" },
		func(j *financemodel.JournalInput) { j.ToAmount = "1.1111" },
		func(j *financemodel.JournalInput) { j.ToID = "d" },
		func(j *financemodel.JournalInput) { j.ToID = "d"; j.ToAmount = "3"; j.Visibility = "household" },
		func(j *financemodel.JournalInput) { j.ToID = "a" },
		func(j *financemodel.JournalInput) { j.ToID = "b" },
		func(j *financemodel.JournalInput) { j.Kind = "income" },
		func(j *financemodel.JournalInput) { j.Date = "2026-01-02" },
		func(j *financemodel.JournalInput) { j.Visibility = "member"; j.MemberID = "removed" },
	} {
		in := good
		corrupt(&in)
		if _, _, err := financeservice.BuildJournal(in, "tx", st, accounts, good.Date); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	accounts[2].Owner = "other"
	if _, _, err := financeservice.BuildJournal(good, "tx", st, accounts, good.Date); err == nil {
		t.Fatal("accepted another member's destination")
	}
}

func TestJournalSplitsAndAdjustments(t *testing.T) {
	st := financeservice.State{Me: platform.Member{ID: "owner"}, Currency: "KWD"}
	accounts := []finance.Record{{ID: "a", Kind: "account", Owner: "owner", Currency: "KWD", Amount: "10", Visibility: "household"}}
	in := financemodel.JournalInput{Kind: "expense", AccountID: "a", Name: " Trip ", Date: "2026-02-01", Amount: "3.010",
		Visibility: "household", Tags: []string{" Cairo ", "سفر"}, Splits: []financemodel.JournalSplit{
			{Category: " Food ", Subcategory: " Lunch ", Amount: "3.009"},
			{Category: "Travel", Amount: "0.001"},
		}}
	for _, tc := range []struct{ kind, balance, cash, first, second string }{
		{"expense", "6.990", "-3.01", "3.009", "0.001"},
		{"income", "13.010", "3.01", "-3.009", "-0.001"},
	} {
		in.Kind = tc.kind
		body, rows, err := financeservice.BuildJournal(in, "test", st, accounts, in.Date)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0].ID != "journal_test" || rows[1].ID != "journal_test.part2" ||
			body.Category != "Split" || body.Splits[0].Category != "Food" || rows[0].Subcategory != "Lunch" ||
			rows[1].Category != "Travel" || !slices.Equal(rows[1].Tags, []string{"Cairo", "سفر"}) {
			t.Fatalf("bad split metadata: %+v %+v", body, rows)
		}
		legs := body.Postings()
		if len(legs) != 3 || legs[0].Amount.String() != tc.cash ||
			legs[1].Amount.String() != tc.first || legs[2].Amount.String() != tc.second ||
			legs[1].Bucket != tc.kind || legs[2].Bucket != tc.kind {
			t.Fatal(legs)
		}
		if got := finance.Snapshot(slices.Concat(accounts, rows), "other", "household", "KWD", nil).NetWorth; got != tc.balance {
			t.Fatal("wrong shared balance", got)
		}
	}
	for _, corrupt := range []func(*financemodel.JournalInput){
		func(j *financemodel.JournalInput) { j.Splits = j.Splits[:1] },
		func(j *financemodel.JournalInput) { j.Splits = make([]financemodel.JournalSplit, 21) },
		func(j *financemodel.JournalInput) { j.Splits[0].Amount = "3.008" },
		func(j *financemodel.JournalInput) { j.Splits[0].Amount = "3.0091"; j.Splits[1].Amount = "0.0009" },
		func(j *financemodel.JournalInput) { j.Splits[0].Amount = "0"; j.Splits[1].Amount = j.Amount },
		func(j *financemodel.JournalInput) { j.Splits[0].Category = " " },
		func(j *financemodel.JournalInput) { j.Splits[0].Subcategory = strings.Repeat("ع", 101) },
		func(j *financemodel.JournalInput) { j.Splits[0].Amount = "1e15" },
		func(j *financemodel.JournalInput) { j.Kind = "refund" },
		func(j *financemodel.JournalInput) { j.Kind = "transfer" },
		func(j *financemodel.JournalInput) { j.Kind = "adjustment"; j.Direction = "decrease" },
		func(j *financemodel.JournalInput) { j.Direction = "increase" },
		func(j *financemodel.JournalInput) { j.Tags = make([]string, 13) },
		func(j *financemodel.JournalInput) { j.Tags = []string{"A", " a "} },
		func(j *financemodel.JournalInput) { j.Tags = []string{"A\x00B"} },
		func(j *financemodel.JournalInput) { j.Tags = []string{strings.Repeat("م", 41)} },
		func(j *financemodel.JournalInput) { j.Subcategory = strings.Repeat("م", 101) },
	} {
		invalid := in
		invalid.Splits = slices.Clone(in.Splits)
		corrupt(&invalid)
		if _, rows, err := financeservice.BuildJournal(invalid, "test", st, accounts, in.Date); err == nil || len(rows) != 0 {
			t.Fatalf("accepted invalid split: %+v", invalid)
		}
	}
	in.Splits, in.Kind = nil, "adjustment"
	if _, _, err := financeservice.BuildJournal(in, "test", st, accounts, in.Date); err == nil {
		t.Fatal("adjustment must have a direction")
	}
	for _, tc := range []struct{ direction, kind, cash string }{
		{"increase", "income", "3.01"}, {"decrease", "expense", "-3.01"},
	} {
		in.Direction = tc.direction
		body, rows, err := financeservice.BuildJournal(in, "test", st, accounts, in.Date)
		if err != nil || len(rows) != 1 || rows[0].Kind != tc.kind || rows[0].JournalKind != "adjustment" {
			t.Fatal(tc, rows, err)
		}
		legs := body.Postings()
		if len(legs) != 2 || legs[0].Amount.String() != tc.cash || legs[1].Bucket != "adjustment" ||
			!legs[0].Amount.Add(legs[1].Amount).IsZero() {
			t.Fatal(legs)
		}
	}
}

func TestJournalCursor(t *testing.T) {
	j := financemodel.JournalTransaction{ID: platform.RandomID(), PostedAt: time.Date(2026, 10, 22, 3, 59, 45, 123456000, time.UTC)}
	req := httptest.NewRequest("GET", "/transactions?limit=5&cursor="+financemodel.JournalCursor(j), nil)
	at, id, n, err := financemodel.JournalBounds(req)
	if err != nil || !at.Equal(j.PostedAt) || id != j.ID || n != 5 {
		t.Fatal(at, id, n, err)
	}
	for _, q := range []string{"from=2026-02-29", "from=2026-03-01&to=2026-02-28", "limit=0", "limit=201", "cursor=x", "scope=all"} {
		if _, _, _, err = financemodel.JournalBounds(httptest.NewRequest("GET", "/transactions?"+q, nil)); err == nil {
			t.Fatal(q)
		}
	}
}
