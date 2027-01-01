package finance

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func add(t *testing.T, records []Record, id string, r Record) []Record {
	t.Helper()
	out, err := Mutate(records, "owner", "EGP", "POST", id, r, map[string]bool{"member": true})
	if err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
	return out
}

func bank(t *testing.T, records []Record, id, code, balance, visibility string) []Record {
	t.Helper()
	return add(t, records, id, Record{Name: id, Kind: "account", Currency: code, Subtype: "bank", Amount: balance, Visibility: visibility, MemberID: "member"})
}

func TestHouseholdPortfolio(t *testing.T) {
	rows := bank(t, nil, "cib", "EGP", "128400", "household")
	rows = bank(t, rows, "usd", "USD", "500", "private")
	rows = bank(t, rows, "family", "EGP", "54000", "household")
	rows = add(t, rows, "cash", Record{Name: "Cash", Kind: "account", Subtype: "cash", Amount: "9500", Visibility: "household"})
	rows = add(t, rows, "wallet", Record{Name: "Wallet", Kind: "account", Subtype: "wallet", Amount: "7500", Visibility: "household"})
	rows = add(t, rows, "gold", Record{Name: "Gold", Kind: "gold", Quantity: "80", Price: "4000", Purity: "21K", Date: "2026-01-01", Visibility: "household"})
	rows = add(t, rows, "silver", Record{Name: "Silver", Kind: "silver", Quantity: "400", Price: "50", Purity: "999", Date: "2026-01-01", Visibility: "household"})
	rows = add(t, rows, "local", Record{Name: "Bank", Kind: "stock", Ticker: "COMI", Quantity: "2000", Price: "84.25", Date: "2026-01-01", Visibility: "household"})
	rows = add(t, rows, "foreign", Record{Name: "Apple", Kind: "stock", Ticker: "AAPL", Quantity: "15", Price: "200", Currency: "USD", Date: "2026-01-01"})
	rows = add(t, rows, "cert", Record{Name: "Fixed savings", Kind: "certificate", Amount: "400000", Rate: "18", Basis: "annual", Frequency: "monthly", Date: "2026-01-01", EndDate: "2027-01-01", Visibility: "household", AccountID: "family"})
	rows = add(t, rows, "goal", Record{Name: "Reserve", Kind: "goal", Amount: "50000", Saved: "49000", Visibility: "household"})
	rows = add(t, rows, "budget", Record{Name: "Travel", Kind: "budget", Amount: "3000", Category: "Travel"})
	rates := map[string]string{"USD": "50.50", "EGP": "999"}
	mine := Snapshot(rows, "owner", "mine", "EGP", rates)
	if mine.NetWorth != "1284650.00" || mine.Balances["usd"] != "500.00" || mine.Values["usd"] != "25250.00" || mine.Values["foreign"] != "151500.00" {
		t.Fatalf("unexpected valuation: %+v", mine)
	}
	for _, scope := range []string{"mine", "household"} {
		v := Snapshot(rows, "member", scope, "EGP", rates)
		if v.NetWorth != "1107900.00" || v.Balances["usd"] != "" || v.Values["foreign"] != "" || len(v.Records) != 9 {
			t.Fatalf("private or duplicated assets in %s: %+v", scope, v)
		}
	}
	missing := Snapshot(rows, "owner", "mine", "EGP", map[string]string{"USD": "0"})
	if missing.Balances["usd"] != "500.00" || missing.NetWorth != "1107900.00" || missing.Values["usd"] != "" || missing.Values["foreign"] != "" {
		t.Fatalf("missing rates should not erase native values or assume parity: %+v", missing)
	}
}

func TestTransferAndSharedEntryVisibility(t *testing.T) {
	rows := bank(t, nil, "foreign", "USD", "500", "member")
	rows = bank(t, rows, "local", "EGP", "1000", "household")
	rows = add(t, rows, "transfer", Record{Name: "FX", Kind: "transfer", AccountID: "foreign", Amount: "50", ToID: "local", ToAmount: "2525", Visibility: "member", MemberID: "member", Date: "2026-05-01"})
	rows = add(t, rows, "private", Record{Name: "Private medicine", Kind: "expense", AccountID: "local", Amount: "5.45", DocumentID: "sensitive", Date: "2026-05-01"})
	rates := map[string]string{"USD": "50.50"}
	v := Snapshot(rows, "member", "mine", "EGP", rates)
	if len(v.Records) != 3 || v.NetWorth != "26244.55" || v.Balances["local"] != "3519.55" || v.Balances["foreign"] != "450.00" || v.Values["private"] != "" {
		t.Fatalf("wrong member totals: %+v", v)
	}
	v = Snapshot(rows, "member", "household", "EGP", rates)
	if len(v.Records) != 1 || v.Records[0].ID != "local" || v.NetWorth != "3519.55" || v.Values["transfer"] != "" {
		t.Fatalf("targeted records exposed: %+v", v)
	}
	v = Snapshot(rows, "stranger", "mine", "EGP", map[string]string{"USD": "75"})
	if len(v.Records) != 1 || v.NetWorth != "3519.55" {
		t.Fatalf("settled transfer changed with FX or leaked details: %+v", v)
	}
	old := rows[0]
	old.Visibility = "private"
	changed, err := Mutate(rows, "owner", "EGP", "PUT", "foreign", old, nil)
	if err != nil || changed[2].Visibility != "private" || changed[2].Version != 2 || changed[2].MemberID != "" {
		t.Fatalf("visibility was not capped: %v, %+v", err, changed)
	}
	if _, err = Mutate(rows, "owner", "EGP", "DELETE", "foreign", Record{}, nil); err == nil {
		t.Fatal("deleted a linked account")
	}
	rows, err = Mutate(changed, "owner", "EGP", "DELETE", "transfer", Record{Version: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v = Snapshot(rows, "owner", "mine", "EGP", rates)
	if v.Balances["local"] != "994.55" || v.Balances["foreign"] != "500.00" {
		t.Fatalf("failed reversal: %+v", v)
	}
}

func TestMutationsFailClosed(t *testing.T) {
	rows := bank(t, nil, "a", "EGP", "5", "private")
	rows = bank(t, rows, "b", "EGP", "2", "household")
	rows = bank(t, rows, "c", "USD", "5", "household")
	before := slices.Clone(rows)
	for _, input := range []Record{
		{Kind: "income", AccountID: "a", Amount: "10", Visibility: "household"},
		{Kind: "expense", AccountID: "unknown", Amount: "10"},
		{Kind: "expense", AccountID: "b", Amount: "10", Visibility: "member", MemberID: "disabled"},
		{Kind: "expense", AccountID: "b", Amount: "1", Currency: "USD"},
		{Kind: "transfer", AccountID: "a", ToID: "a", Amount: "1"},
		{Kind: "transfer", AccountID: "a", ToID: "b", Amount: "1", ToAmount: "10"},
		{Kind: "transfer", AccountID: "a", ToID: "c", Amount: "1"},
		{Kind: "transfer", AccountID: "b", ToID: "a", Amount: "1", Visibility: "household"},
		{Kind: "transfer", AccountID: "a", ToID: "missing", Amount: "1"},
		{Kind: "gold", Quantity: "1", Price: "1", Purity: "31K"},
		{Kind: "stock", Quantity: "1", Price: "0", Ticker: "TEST"},
		{Kind: "account", Subtype: "wallet", Currency: "XYZ", Amount: "1"},
		{Kind: "recurring", Subtype: "income", Amount: "1", Frequency: "daily", AccountID: "a"},
		{Kind: "certificate", AccountID: "a", Amount: "1", Rate: "5", Basis: "annual", Frequency: "monthly", EndDate: "2025-12-31"},
		{Kind: "goal", Saved: "-1", Amount: "1"},
		{Kind: "budget", Category: "food", Amount: "1", Currency: "USD"},
		{Kind: "grant", Amount: "10"},
	} {
		input.Name = "Test"
		input.Date = "2026-01-01"
		if _, err := Mutate(rows, "owner", "EGP", "POST", "entry", input, nil); err == nil {
			t.Errorf("accepted invalid entry %+v", input)
		}
	}
	if _, err := Mutate(rows, "member", "EGP", "POST", "other", Record{Kind: "expense", Name: "Test", AccountID: "b", Amount: "10", Date: "2026-01-01"}, nil); err == nil {
		t.Error("posted to another member's account")
	}
	for _, method := range []string{"PUT", "DELETE"} {
		if _, err := Mutate(rows, "member", "EGP", method, "b", rows[1], nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("wrong ownership error %v", err)
		}
		if _, err := Mutate(rows, "owner", "EGP", method, "b", Record{Version: 9}, nil); !errors.Is(err, ErrConflict) {
			t.Errorf("wrong version error %v", err)
		}
	}
	if !reflect.DeepEqual(before, rows) {
		t.Fatal("failed writes changed state")
	}
	input := Record{ID: "b", Owner: "member", Version: 999, SourceID: "spoof", NextDate: "1990-01-01", Kind: "income", AccountID: "a", Name: "Deposit", Amount: "10", Date: "2026-01-01"}
	rows = add(t, rows, "x", input)
	posted := rows[len(rows)-1]
	if posted.Owner != "owner" || posted.ID != "x" || posted.Version != 1 || posted.Visibility != "private" || posted.SourceID != "" || posted.NextDate != "" {
		t.Fatalf("trusted server-owned fields: %+v", posted)
	}
	edited := rows[0]
	edited.Currency = "USD"
	if _, err := Mutate(rows, "owner", "EGP", "PUT", "a", edited, nil); err == nil {
		t.Fatal("converted historical amounts by changing account currency")
	}
}

func TestDecimalPrecision(t *testing.T) {
	for _, s := range []string{"-1", "-.5", "1E-2", "1e999999999", "0.0001", "0.0", "NaN", "2.0.0", "$2", "", strings.Repeat("1", 48)} {
		if _, err := positive("amount", s, 2); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if Scale("KWD") != 3 || Scale("EGP") != 2 || Scale("JPY") != 0 {
		t.Fatal("incorrect currency precision")
	}
	for _, s := range []string{"0", "1E9", "-1", "1234567890123456", "1.1234567890123"} {
		if ParseRate(s) == nil {
			t.Errorf("accepted FX quote %q", s)
		}
	}
	if ParseRate("0.000000000001") != nil {
		t.Fatal("small quote rejected")
	}
	rows := bank(t, nil, "a", "KWD", "0.001", "private")
	rows = add(t, rows, "a1", Record{Name: "Deposit", Kind: "income", Date: "2025-12-31", Amount: "0.002", AccountID: "a"})
	rows = add(t, rows, "a2", Record{Name: "Deposit", Kind: "income", Date: "2026-01-01", Amount: "0.007", AccountID: "a"})
	view := Snapshot(rows, "owner", "mine", "EGP", map[string]string{"KWD": "164.82"})
	if view.Balances["a"] != "0.010" || view.NetWorth != "1.65" {
		t.Fatalf("decimal precision: %+v", view)
	}
}

func due(t *testing.T, rows []Record, date string) []Record {
	t.Helper()
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	out, changed := PostDue(rows, day)
	if !changed {
		t.Fatalf("no progress at %s", date)
	}
	if _, again := PostDue(out, day); again {
		t.Fatalf("second pass changed %s", date)
	}
	return out
}

func TestMonthEndAndPausedSchedule(t *testing.T) {
	rows := bank(t, nil, "account", "EGP", "1000", "household")
	rows = add(t, rows, "rent", Record{Kind: "recurring", Subtype: "expense", Name: "Rent", Amount: "80", Date: "2028-01-31", EndDate: "2028-05-31", Frequency: "monthly", AccountID: "account"})
	rows = due(t, rows, "2028-02-29")
	if len(rows) != 4 || rows[2].Date != "2028-01-31" || rows[3].Date != "2028-02-29" || rows[1].NextDate != "2028-03-31" {
		t.Fatalf("shifted monthly anchor: %+v", rows)
	}
	toggle := func(paused bool) {
		t.Helper()
		input := rows[1]
		input.Paused = paused
		input.LastDate = ""
		input.NextDate = "1999-01-01"
		var err error
		rows, err = Mutate(rows, "owner", "EGP", "PUT", "rent", input, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	toggle(true)
	rows = due(t, rows, "2028-04-30")
	if len(rows) != 4 || rows[1].NextDate != "2028-05-31" {
		t.Fatalf("pause posted or lost anchor: %+v", rows)
	}
	toggle(false)
	rows = due(t, rows, "2028-06-15")
	if len(rows) != 5 || rows[4].Date != "2028-05-31" || rows[1].NextDate != "" {
		t.Fatalf("bad resume: %+v", rows)
	}
	if got := Snapshot(rows, "owner", "mine", "EGP", nil).NetWorth; got != "760.00" {
		t.Fatalf("recurring debits: %s", got)
	}
}

func TestCertificatePayout(t *testing.T) {
	rows := bank(t, nil, "account", "EGP", "0", "household")
	rows = add(t, rows, "cert", Record{Kind: "certificate", Name: "Savings", Amount: "400000", Rate: "18", Basis: "annual", Frequency: "monthly", Date: "2026-01-31", EndDate: "2026-03-31", AccountID: "account"})
	if rows[1].NextDate != "2026-02-28" {
		t.Fatalf("first payout %s", rows[1].NextDate)
	}
	rows = due(t, rows, "2026-03-31")
	if len(rows) != 4 || rows[2].Amount != "6000" || rows[2].Kind != "income" || rows[3].SourceID != "cert" {
		t.Fatalf("bad payouts: %+v", rows)
	}
	if got := Snapshot(rows, "owner", "mine", "EGP", nil).NetWorth; got != "412000.00" {
		t.Fatalf("incorrect payout total %s", got)
	}
	rows = add(t, rows, "annual", Record{Kind: "certificate", Name: "Savings", Amount: "10000", Rate: "1.5", Basis: "monthly", Frequency: "annual", Date: "2028-02-29", EndDate: "2032-02-29", AccountID: "account"})
	rows = due(t, rows, "2032-03-01")
	if len(rows) != 9 || rows[5].Amount != "1800" || rows[5].Date != "2029-02-28" || rows[8].Date != "2032-02-29" {
		t.Fatalf("leap anniversary: %+v", rows)
	}
}

func TestWeeklyPostingAndDeletedOccurrence(t *testing.T) {
	rows := bank(t, nil, "account", "EGP", "0", "household")
	rows = add(t, rows, "weekly", Record{Kind: "recurring", Subtype: "income", Name: "Weekly", Amount: "150", Date: "2026-12-01", EndDate: "2026-12-15", Frequency: "weekly", AccountID: "account"})
	rows = due(t, rows, "2026-12-12")
	if len(rows) != 4 || rows[3].Date != "2026-12-08" || rows[1].NextDate != "2026-12-15" {
		t.Fatalf("weekly catch-up failed: %+v", rows)
	}
	rows, err := Mutate(rows, "owner", "EGP", "DELETE", rows[3].ID, Record{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows = due(t, rows, "2026-12-15")
	if len(rows) != 4 || rows[3].Date != "2026-12-15" || rows[1].NextDate != "" {
		t.Fatalf("deleted occurrence was reissued: %+v", rows)
	}
}
