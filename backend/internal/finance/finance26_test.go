package finance

import "testing"

func TestFundedMetalFIFOAndReversals(t *testing.T) {
	_, account := equityFixture()
	for _, metal := range []struct{ kind, grade string }{{"gold", "21K"}, {"silver", "999"}} {
		input := EquityOpening{Name: "Bars", Kind: metal.kind, Purity: metal.grade, Form: "Bar", Date: "2026-01-01", AccountID: account.ID, Quantity: "10", Pieces: "2", GramsPerPiece: "5", Price: "100", Commission: "3", Workmanship: "7"}
		b, err := OpenEquity(input, account, nil, "owner", "asset", "a", tradeDay)
		existing := input
		existing.Existing = true
		held, openErr := OpenEquity(existing, account, nil, "owner", "held", "initial", tradeDay)
		if openErr != nil || held.Position.Cost != "1010" || held.Events[0].Cash != "0" {
			t.Fatal(held, openErr)
		}
		held = recordTrade(t, held, "sale", EquityTrade{Kind: "sell", Quantity: "4", Price: "120", Commission: "2"})
		if held.Position.Cost != "606" || held.Realized != "74" || held.Events[0].Cash != "0" {
			t.Fatal(held)
		}
		if err != nil || b.Position.Cost != "1010" || b.Events[0].Cash != "-1010" {
			t.Fatal(b, err)
		}
		v, _, ok := b.Position.metalValue(StockQuote{Price: "99", SellPrice: "102"})
		if !ok || v.Liquidation != "990.00" || v.Reference != "1020.00" || v.Cost != "1010.00" {
			t.Fatal(v)
		}
		b = recordTrade(t, b, "b", EquityTrade{Kind: "sell", Quantity: "4", Price: "120", Commission: "2"})
		if b.Position.Cost != "606" || b.Position.Quantity != "6" || b.Realized != "74" || b.Events[1].Cash != "478" {
			t.Fatal(b)
		}
		for _, event := range []EquityTrade{{Kind: "sell", Quantity: "7", Price: "1"}, {Kind: "split", Numerator: "2", Denominator: "1"}, {Kind: "dividend", Amount: "100"}, {Kind: "buy", Quantity: "5", Price: "1", Pieces: "2", GramsPerPiece: "3"}} {
			event.Date = tradeDay
			if _, err = b.Post(EquityOrder{Version: b.Version, EquityTrade: event}, "x", tradeDay); err == nil {
				t.Fatal(event)
			}
		}
		b = recordTrade(t, b, "c", EquityTrade{Kind: "reverse", Note: "Correction"})
		if b.Position.Quantity != "10" || b.Position.Cost != "1010" || b.Realized != "0" || b.Events[2].Cash != "-478" {
			t.Fatal(b)
		}
	}
}

func TestGoalAllocationHistoryIsServerOwned(t *testing.T) {
	goal := Record{Name: "Home", Kind: "goal", Amount: "500", Saved: "10", GoalArt: "home", GoalHistory: []GoalChange{{Amount: "9999"}}}
	records, err := Mutate(nil, "owner", "EGP", "POST", "goal", goal, nil)
	if err != nil || len(records[0].GoalHistory) != 1 || records[0].GoalHistory[0].Amount != "10" || !records[0].GoalHistory[0].Opening {
		t.Fatal(records, err)
	}
	goal.Version = 1
	goal.Saved = "15"
	records, err = Mutate(records, "owner", "EGP", "PUT", "goal", goal, nil)
	if err != nil || len(records[0].GoalHistory) != 2 || records[0].GoalHistory[1].Amount != "5" || !validDate(records[0].GoalHistory[1].Day) {
		t.Fatal(records, err)
	}
}
