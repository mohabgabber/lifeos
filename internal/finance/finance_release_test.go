package finance

import (
	"testing"
	"time"
)

func TestLaterOccurrences(t *testing.T) {
	items := []Record{{ID: "rule", Kind: "recurring", Owner: "me", AccountID: "cash", Currency: "EGP", Subtype: "income", Amount: "10", Version: 1, Frequency: "monthly", Date: "2026-01-31", NextDate: "2026-01-31", TimeZone: "Africa/Cairo", ReminderDays: 3, ReminderEnabled: true}}
	now := time.Date(2026, 1, 29, 20, 0, 0, 0, time.UTC)
	if err := ChangeNext(items, "me", "rule", ScheduleChange{Version: 1, Date: "2026-02-28", Action: "skip"}, now); err != nil {
		t.Fatal(err)
	}
	if err := ChangeNext(items, "me", "rule", ScheduleChange{Version: 2, Date: "2026-03-31", Action: "future", Amount: "17"}, now); err != nil {
		t.Fatal(err)
	}
	days := items[0].Calendar()
	if !days[1].Skipped || days[2].Amount != "17" || days[3].Amount != "17" {
		t.Fatal(days[:4])
	}
	if len(Reminders(items, "me", "mine", now)) != 1 || len(Reminders(items, "me", "household", now)) != 0 {
		t.Fatal("reminder scope")
	}
	posted, _ := PostDue(items, time.Date(2026, 3, 30, 23, 0, 0, 0, time.UTC))
	if len(posted) != 3 || posted[2].Date != "2026-03-31" || posted[2].Amount != "17" || posted[0].NextDate != "2026-04-30" {
		t.Fatal(posted)
	}
}

func TestTroyOunceLiquidation(t *testing.T) {
	r := Record{Kind: "gold", Name: "Coin", Weight: "1", WeightUnit: "ozt", MetalPriceType: "spot", SpotPrice: "2400", Purity: "18K", Cost: "1500", AcquisitionFees: "15", Workmanship: "5", ResaleDeduction: "10", Date: "2026-01-01", Currency: "USD"}
	items, err := Mutate(nil, "user", "USD", "POST", "m", r, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := Snapshot(items, "user", "mine", "USD", nil)
	if v.NetWorth != "1790.00" || v.MetalValues["m"].Gain != "270.00" || v.MetalValues["m"].Reference != "1800.00" {
		t.Fatal(v)
	}
}
