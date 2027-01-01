package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lifeos/internal/finance"
)

func TestFinanceOutlookOwnerAndCadence(t *testing.T) {
	day := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	rows := []finance.Record{
		{Owner: "a", ID: "bank", Kind: "account", Subtype: "bank", Currency: "EGP", Amount: "300"},
		{Owner: "a", ID: "one", Kind: "income", AccountID: "bank", Currency: "EGP", Amount: "100", Date: "2026-07-01"},
		{Owner: "b", ID: "secret", Kind: "expense", Name: "Private record", Currency: "EGP", Amount: "999", Date: "2026-11-13", Visibility: "household"},
		{Owner: "a", ID: "planned", Kind: "expense", Name: "Next bill", AccountID: "bank", Currency: "EGP", Amount: "30", Date: "2026-11-13"},
	}
	for _, d := range []string{"2026-09-01", "2026-10-01", "2026-11-01"} {
		rows = append(rows, finance.Record{Owner: "a", ID: d, AccountID: "bank", Kind: "expense", Currency: "EGP", Amount: "10", Shop: "Merchant", Date: d})
	}
	baseline, _ := json.Marshal(rows)
	b, err := json.Marshal(financeOutlook(rows, "a", "EGP", nil, day))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(rows)
	if string(baseline) != string(after) || strings.Contains(string(b), "Private record") {
		t.Fatalf("projection mutated the ledger or used another member: %s", b)
	}
	for _, expect := range []string{"Cash runway", "Day 90", "Possible subscription", "Next bill", "Merchant"} {
		if !strings.Contains(string(b), expect) {
			t.Errorf("missing %s: %s", expect, b)
		}
	}
}
func TestMarketStudioSimulationsAndSignalBoundary(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	l := listing{ID: "EGX-TEST", Currency: "EGP", Price: "10", AsOf: now.Format(time.RFC3339)}
	state := studioState{Lists: map[string][]string{}}
	trade := studioRequest{Action: "trade", Price: "10", Name: "Buy", Quantity: "2"}
	if e := studioEdit(&state, trade, l, now); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []studioRequest{
		{Action: "trade", Name: "Buy", Price: "9", Quantity: "1"},
		{Action: "trade", Name: "Sell", Price: "10", Quantity: "3"},
		{Action: "trade", Name: "Buy", Price: "10", Quantity: "-1"},
		{Action: "trade", Name: "Buy", Price: "10", Quantity: "1e10000000"},
		{Action: "trade", Name: "Buy", Price: "10", Quantity: "11000"},
		{Action: "remove", ID: state.Entries[0].ID},
		{Action: "reset"},
	} {
		if e := studioEdit(&state, bad, l, now); e == nil {
			t.Errorf("allowed invalid simulation %v", bad)
		}
	}
	cash, units := studioBook(state.Entries, l.ID, l.Currency)
	if cash.String() != "99980" || units.String() != "2" {
		t.Fatalf("bad simulated balances %s / %s", cash, units)
	}
	rule := studioItem{Kind: "alert", Name: "Above SMA20", Symbol: l.ID}
	bars := make([]studioBar, 20)
	for i := range bars {
		bars[i].Close = "10"
	}
	if studioTrigger(rule, bars) {
		t.Error("alert at threshold")
	}
	bars[19].Close = "11"
	if !studioTrigger(rule, bars) || studioTrigger(rule, bars[1:]) {
		t.Error("rolling average needs 20 valid observations")
	}
	if !studioTrigger(studioItem{Name: "Below price", Price: "12"}, bars) {
		t.Error("missing threshold alert")
	}
	state.Entries = append(state.Entries, rule, studioItem{Kind: "note", Body: "Private"}, studioItem{Kind: "event", Body: "Private", Name: "Private", Date: "2026-10-09"})
	signals := studioSignals(state)
	encoded, _ := json.Marshal(signals)
	if len(signals) != 2 || strings.Contains(string(encoded), "Private") {
		t.Fatalf("nonessential data passed to checks: %s", encoded)
	}
	if err := studioEdit(&state, studioRequest{Action: "reset", Value: "RESET"}, l, now); err != nil || len(state.Entries) != 3 {
		t.Fatal("paper reset affected private records")
	}
}
