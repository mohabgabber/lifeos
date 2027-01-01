package finance

import (
	"errors"
	"testing"
	"time"
)

func TestAccountArchiveAndRestore(t *testing.T) {
	today := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	rows := bank(t, nil, "a", "EGP", "10", "household")
	rows = bank(t, rows, "b", "EGP", "0", "private")
	rows[0].Date = "2026-01-01"
	rows[1].Date = "2026-02-01"
	transfer := Record{Kind: "transfer", Name: "Close account", AccountID: "a", ToID: "b", Amount: "10", Date: "2026-01-31"}
	if _, err := Mutate(rows, "owner", "EGP", "POST", "move", transfer, nil); err == nil {
		t.Fatal("transfer precedes destination opening date")
	}
	archive, restore := true, false
	close := ArchiveChange{1, &archive}
	if err := ArchiveAccount(rows, "owner", "a", close, today); err == nil {
		t.Fatal("archived a funded account")
	}
	transfer.Date = "2026-02-01"
	rows = add(t, rows, "move", transfer)
	if err := ArchiveAccount(rows, "member", "a", close, today); !errors.Is(err, ErrNotFound) {
		t.Fatal("shared reader archived an account")
	}
	if err := ArchiveAccount(rows, "owner", "a", close, today); err != nil {
		t.Fatal(err)
	}
	if err := ArchiveAccount(rows, "owner", "a", ArchiveChange{1, &restore}, today); !errors.Is(err, ErrConflict) {
		t.Fatal("restored from stale state")
	}
	s := Snapshot(rows, "owner", "mine", "EGP", nil)
	if !s.Records[0].Archived || s.NetWorth != "10.00" || s.Balances["a"] != "0.00" || s.Balances["b"] != "10.00" {
		t.Fatalf("archiving changed account totals: %+v", s)
	}
	if _, err := Mutate(rows, "owner", "EGP", "DELETE", "move", Record{}, nil); err == nil {
		t.Fatal("deleted a transfer from a closed account")
	}
	transfer.AccountID, transfer.ToID = "b", "a"
	if _, err := Mutate(rows, "owner", "EGP", "POST", "tx", transfer, nil); err == nil {
		t.Fatal("transfer into an archived account")
	}
	if err := ArchiveAccount(rows, "owner", "a", ArchiveChange{2, &restore}, today); err != nil {
		t.Fatal(err)
	}
	rows = add(t, rows, "schedule", Record{Kind: "recurring", Name: "Due", Subtype: "income", AccountID: "a", Amount: "25", Frequency: "monthly", Date: "2027-01-03", Paused: true})
	if err := ArchiveAccount(rows, "owner", "a", ArchiveChange{3, &archive}, today); err == nil {
		t.Fatal("archived an account with an unfinished paused schedule")
	}
}

func TestLiabilityAndScheduledCredit(t *testing.T) {
	card := Record{Kind: "account", Name: "Card", Subtype: "liability", Amount: "-90", CreditLimit: "100", Currency: "EGP"}
	for _, bad := range []Record{
		{Subtype: "liability", Amount: "1"}, {Subtype: "liability", Amount: "-12", CreditLimit: "10"},
		{Subtype: "savings", Amount: "1", CreditLimit: "500"}, {Subtype: "asset", Amount: "1", Provider: "A\nB"},
		{Subtype: "asset", Amount: "1", DisplayOrder: -1},
	} {
		bad.Kind, bad.Name = "account", "Account"
		if _, err := Mutate(nil, "owner", "EGP", "POST", "card", bad, nil); err == nil {
			t.Fatal("accepted invalid account", bad)
		}
	}
	rows := add(t, nil, "card", card)
	rows = add(t, rows, "future", Record{Kind: "income", AccountID: "card", Name: "Repay", Date: "2027-01-05", Amount: "50"})
	rows = add(t, rows, "dues", Record{Kind: "recurring", AccountID: "card", Name: "Dues", Date: "2026-12-01", Amount: "15", Frequency: "monthly", Subtype: "expense"})
	rows = due(t, rows, "2026-12-01")
	if !rows[2].Blocked || rows[2].NextDate != "2026-12-01" || len(rows) != 3 {
		t.Fatal("a later repayment funded an earlier debit", rows)
	}
	change := ScheduleChange{rows[2].Version, rows[2].NextDate, "amount", "10"}
	if err := ChangeNext(rows, "owner", "dues", change, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows = due(t, rows, "2026-12-01")
	if rows[2].Blocked || rows[2].NextDate != "2027-01-01" || len(rows) != 4 || rows[3].Amount != "10" {
		t.Fatal("the corrected payment did not post once", rows)
	}
	if err := ValidateCredit(rows, "owner"); err != nil {
		t.Fatal(err)
	}
	rows = add(t, rows, "extra", Record{Kind: "expense", AccountID: "card", Name: "Extra", Date: "2026-12-01", Amount: "0.01"})
	if err := ValidateCredit(rows, "owner"); err == nil {
		t.Fatal("debt above credit limit accepted")
	}
	if err := ValidateCredit(rows, "other"); err != nil {
		t.Fatal("another member's credit line blocked an unrelated write")
	}
}
