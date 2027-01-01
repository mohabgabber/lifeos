package finance

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

const tradeDay = "2026-08-14"

func equityFixture() (EquityOpening, Record) {
	return EquityOpening{Name: "Example", Ticker: "comi.ca", Market: "EGX", AccountID: "funds", Date: "2026-01-01", Quantity: "2", Price: "10", Commission: "1", Visibility: "household"},
		Record{ID: "funds", Owner: "owner", Visibility: "household", Currency: "EGP", Kind: "account", Date: "2025-12-01"}
}

func equityFixtureBook(t *testing.T) EquityBook {
	t.Helper()
	input, account := equityFixture()
	b, err := OpenEquity(input, account, nil, "owner", "position", "opening", tradeDay)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func recordTrade(t *testing.T, b EquityBook, id string, trade EquityTrade) EquityBook {
	t.Helper()
	if trade.Date == "" {
		trade.Date = tradeDay
	}
	result, err := b.Post(EquityOrder{Version: b.Version, EquityTrade: trade}, id, tradeDay)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestEquityLotsAndReversals(t *testing.T) {
	b := equityFixtureBook(t)
	if b.InstrumentID != "EGX-COMI" || b.Position.Quantity != "2" || b.Position.Cost != "21" || b.Events[0].Cash != "-21" || b.Position.Price != "" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "lot2", EquityTrade{Kind: "buy", Quantity: "3", Price: "20", Commission: "1"})
	b = recordTrade(t, b, "sale", EquityTrade{Kind: "sell", Quantity: "3", Price: "30", Commission: "2"})
	if b.Realized != "46.67" || b.Commissions != "4" || len(b.Lots) != 1 || b.Lots[0].ID != "lot2" || b.Lots[0].Cost != "40.67" || b.Events[2].Cash != "88" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "income", EquityTrade{Kind: "dividend", Amount: "6", Commission: "1"})
	b = recordTrade(t, b, "split", EquityTrade{Kind: "split", Numerator: "3", Denominator: "2", Amount: "1.5"})
	if b.Position.Quantity != "3" || b.Position.Cost != "40.67" || b.Dividends != "5" || b.Realized != "48.17" || b.Commissions != "5" {
		t.Fatal(b)
	}
	reverse := EquityTrade{Kind: "reverse", Note: "Correction"}
	b = recordTrade(t, b, "reverseSplit", reverse)
	if b.Position.Quantity != "2" || b.Position.Cost != "40.67" || b.Realized != "46.67" || b.Events[4].ReversedBy != "reverseSplit" || b.Events[5].Reverses != "split" || b.Events[5].Cash != "-1.5" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "reverseIncome", reverse)
	if b.Dividends != "0" || b.Commissions != "4" || b.Events[6].Cash != "-5" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "close", EquityTrade{Kind: "sell", Quantity: "2", Price: "15"})
	if b.Realized != "36" || b.Position.Cost != "0" || b.Position.Quantity != "0" || len(b.Lots) != 0 {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "reopen", EquityTrade{Kind: "buy", Quantity: "0.125", Price: "100.04"})
	if b.Position.Cost != "12.51" || b.Position.Quantity != "0.125" || b.Lots[0].ID != "reopen" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "undoReopen", reverse)
	b = recordTrade(t, b, "undoClose", reverse)
	b = recordTrade(t, b, "undoSale", reverse)
	if len(b.Lots) != 2 || b.Position.Quantity != "5" || b.Position.Cost != "82" || b.Realized != "0" || b.Commissions != "2" {
		t.Fatal(b)
	}
	b = recordTrade(t, b, "undoSecond", reverse)
	b = recordTrade(t, b, "undoFirst", reverse)
	if b.Position.Cost != "0" || b.Position.Quantity != "0" || b.Dividends != "0" || b.Commissions != "0" || b.Realized != "0" {
		t.Fatal(b)
	}
	reverse.Date = tradeDay
	if _, err := b.Post(EquityOrder{Version: b.Version, EquityTrade: reverse}, "empty", tradeDay); err == nil {
		t.Fatal("reversed an empty position")
	}
}

func TestEquityFractionalSplit(t *testing.T) {
	b := equityFixtureBook(t)
	for _, id := range []string{"b", "c"} {
		b = recordTrade(t, b, id, EquityTrade{Kind: "buy", Price: "5", Quantity: "2"})
	}
	before := b.Lots
	b = recordTrade(t, b, "factor", EquityTrade{Kind: "split", Numerator: "1", Denominator: "3"})
	if b.Position.Quantity != "2" || b.Lots[0].Quantity != "0.66666667" || b.Lots[1].Quantity != "0.66666666" || b.Lots[2].Quantity != "0.66666667" || b.Position.Cost != "41" {
		t.Fatal(b)
	}
	restored := recordTrade(t, b, "undo", EquityTrade{Kind: "reverse", Note: "Incorrect ratio"})
	if !reflect.DeepEqual(restored.Lots, before) {
		t.Fatal("reversal changed lot precision", restored)
	}
	b = recordTrade(t, b, "all", EquityTrade{Kind: "sell", Quantity: "2", Price: "25"})
	if b.Position.Cost != "0" || len(b.Lots) != 0 || b.Realized != "9" {
		t.Fatal(b)
	}
}

func TestEquityValidation(t *testing.T) {
	for _, corrupt := range []func(*EquityOpening, *Record){
		func(a *EquityOpening, _ *Record) { a.Price = "0" },
		func(a *EquityOpening, _ *Record) { a.Ticker = "NOTLISTED" },
		func(a *EquityOpening, _ *Record) { a.Date = "2025-10-20" },
		func(a *EquityOpening, _ *Record) { a.Quantity = "0.000000001" },
		func(a *EquityOpening, _ *Record) { a.Quantity = "1e5" },
		func(a *EquityOpening, _ *Record) { a.Commission = "-1" },
		func(a *EquityOpening, _ *Record) { a.Commission = "0.001" },
		func(a *EquityOpening, _ *Record) { a.Visibility = "member"; a.MemberID = "other" },
		func(_ *EquityOpening, a *Record) { a.Owner = "other" },
		func(_ *EquityOpening, a *Record) { a.Currency = "USD" },
		func(_ *EquityOpening, a *Record) { a.Visibility = "private" },
		func(_ *EquityOpening, a *Record) { a.Archived = true },
		func(_ *EquityOpening, a *Record) { a.Subtype = "liability" },
	} {
		opening, account := equityFixture()
		corrupt(&opening, &account)
		if _, err := OpenEquity(opening, account, nil, "owner", "id", "event", tradeDay); err == nil {
			t.Fatal(opening, account)
		}
	}
	b := equityFixtureBook(t)
	for _, order := range []EquityTrade{
		{Kind: "sell", Quantity: "2.00000001", Price: "20"},
		{Kind: "sell", Quantity: "2", Price: "1.01", Commission: "2.03"},
		{Kind: "dividend", Amount: "5", Commission: "5.01"},
		{Kind: "dividend", Amount: "4", Price: "1"},
		{Kind: "dividend", Amount: "4", Date: "2025-12-31"},
		{Kind: "dividend", Amount: "4", Date: "2026-08-15"},
		{Kind: "buy", Quantity: "0.00000001", Price: "0.01"},
		{Kind: "buy", Quantity: "999999999999999", Price: "2"},
		{Kind: "split", Numerator: "0", Denominator: "3"},
		{Kind: "split", Numerator: "1", Denominator: "0"},
		{Kind: "split", Numerator: "1", Denominator: "100000000000000"},
		{Kind: "split", Numerator: "1", Denominator: "1"},
		{Kind: "reverse"},
		{Kind: "reverse", Note: "Reason", Date: "2026-01-01"},
		{Kind: "reverse", Note: "Reason", Amount: "2"},
	} {
		if order.Date == "" {
			order.Date = tradeDay
		}
		if _, err := b.Post(EquityOrder{Version: b.Version, EquityTrade: order}, "bad", tradeDay); err == nil {
			t.Fatal(order)
		}
	}
	if _, err := b.Post(EquityOrder{Version: 2}, "stale", tradeDay); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	var ratio EquityTrade
	if err := json.Unmarshal([]byte(`{"numerator":2,"denominator":"3"}`), &ratio); err != nil || ratio.Numerator != "2" || ratio.Denominator != "3" {
		t.Fatal(ratio, err)
	}
}
