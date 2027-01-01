package finance

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSinglePaymentAndCatchUp(t *testing.T) {
	rows := bank(t, nil, "a", "KWD", "100", "private")
	rows = add(t, rows, "dues", Record{Kind: "recurring", Name: "Dues", Subtype: "expense", AccountID: "a",
		Date: "2028-01-31", Frequency: "monthly", Amount: "3", ExceptionDate: "2028-01-31", ExceptionAmount: "12"})
	today := time.Date(2028, 1, 30, 23, 30, 0, 0, time.FixedZone("household", -5*3600))
	if rows[1].ExceptionDate != "" {
		t.Fatal("ordinary record creation accepted a one-time change")
	}
	skip := ScheduleChange{Date: "2028-01-31", Version: 1, Action: "skip"}
	if err := ChangeNext(rows, "owner", "dues", skip, today); err != nil {
		t.Fatal(err)
	}
	if _, included := Snapshot(rows, "owner", "mine", "KWD", nil).Values["dues"]; included {
		t.Fatal("skipped payment included in forecast")
	}
	rows = due(t, rows, "2028-01-31")
	if len(rows) != 2 || rows[1].NextDate != "2028-02-29" || rows[1].ExceptionDate != "" {
		t.Fatalf("skip changed the payment cycle: %+v", rows)
	}
	change := ScheduleChange{Date: "2028-02-29", Version: rows[1].Version, Action: "amount", Amount: "1.005"}
	if err := ChangeNext(rows, "owner", "dues", change, today); err != nil {
		t.Fatal(err)
	}
	if got := Snapshot(rows, "owner", "mine", "EGP", map[string]string{"KWD": "160"}).Values["dues"]; got != "160.80" {
		t.Fatalf("next payment forecast was %s", got)
	}
	// A legacy editor may not include the exception fields.
	oldClient := rows[1]
	oldClient.ExceptionDate, oldClient.ExceptionAmount, oldClient.Amount = "", "", "4"
	var err error
	rows, err = Mutate(rows, "owner", "KWD", "PUT", "dues", oldClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows = due(t, rows, "2028-04-30")
	if len(rows) != 5 || rows[2].Amount != "1.005" || rows[2].Date != "2028-02-29" ||
		rows[3].Date != "2028-03-31" || rows[3].Amount != "4" || rows[4].Amount != "4" ||
		rows[1].NextDate != "2028-05-31" || rows[1].ExceptionAmount != "" || rows[1].ExceptionDate != "" {
		t.Fatalf("wrong one-time change or catch-up payments: %+v", rows)
	}
	if got := Snapshot(rows, "owner", "mine", "KWD", nil).NetWorth; got != "90.995" {
		t.Fatalf("wrong balance %s", got)
	}
}

func TestScheduleChangeGuards(t *testing.T) {
	rows := bank(t, nil, "a", "JPY", "500", "household")
	rows = add(t, rows, "rule", Record{Kind: "recurring", Name: "Income", Subtype: "income", AccountID: "a",
		Date: "2027-01-01", Frequency: "weekly", Amount: "10", Visibility: "household"})
	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	day := rows[1].NextDate
	original := rows[1]
	valid := ScheduleChange{Version: 1, Date: day, Action: "amount", Amount: "25"}
	if err := ChangeNext(rows, "member", "rule", valid, today); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-owner change: %v", err)
	}
	if err := ChangeNext(rows, "owner", "rule", valid, today.AddDate(0, 0, 1)); !errors.Is(err, ErrConflict) {
		t.Fatal("changed an already due payment")
	}
	for _, invalid := range []ScheduleChange{
		{1, day, "amount", "1.1"}, {1, day, "amount", "-2"}, {1, day, "skip", "5"},
		{1, day, "other", ""}, {2, day, "skip", ""}, {1, "2027-01-09", "skip", ""},
	} {
		if err := ChangeNext(rows, "owner", "rule", invalid, today); err == nil || !reflect.DeepEqual(rows[1], original) {
			t.Fatalf("failed to reject %+v without a write", invalid)
		}
	}
	if err := ChangeNext(rows, "owner", "rule", valid, today); err != nil {
		t.Fatal(err)
	}
	move := rows[1]
	move.Date = "2027-01-08"
	if _, err := Mutate(rows, "owner", "JPY", "PUT", "rule", move, nil); err == nil {
		t.Fatal("pending one-time amount moved to a different date")
	}
	rows[1].Paused = true
	if err := ChangeNext(rows, "owner", "rule", ScheduleChange{2, day, "skip", ""}, today); err == nil {
		t.Fatal("changed a paused schedule")
	}
	if err := ChangeNext(rows, "owner", "rule", ScheduleChange{2, day, "reset", ""}, today); err != nil {
		t.Fatal(err)
	}
	rows[1].Paused = false
	rows = due(t, rows, day)
	if len(rows) != 3 || rows[2].Amount != "10" || rows[2].Kind != "income" {
		t.Fatal("reset failed to restore the regular payment")
	}
}
