package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestRoutineDeadline(t *testing.T) {
	at := time.Date(2026, 10, 15, 13, 0, 0, 0, time.UTC)
	x := dailyrecords.DailyRecord{Title: "Afternoon", Kind: "routine", Start: at.UnixMilli(), End: at.UnixMilli(), Zone: "UTC", Repeat: "daily", Reminder: 10, Steps: []string{"Rest", "Move", "Review"}, Flow: []dailymodel.DailyStep{{Action: "timer", Seconds: 90}, {Action: "timer", Seconds: 10, Optional: true}, {Action: "check"}}, Options: map[string]string{"trigger": "Scheduled", "autoStart": "yes"}}
	if e := x.Validate(); e != nil {
		t.Fatal(e)
	}
	if !dailyrecords.DailyNext(x, at.Add(-time.Hour)).Equal(at.Add(-10*time.Minute)) || !dailyrecords.DailyNext(x, at.Add(-8*time.Minute)).Equal(at) || !dailyrecords.RoutineDue(x, at) || dailyrecords.RoutineDue(x, at.Add(-10*time.Minute)) {
		t.Fatal("schedule skipped or duplicated")
	}
	x.Run = &dailymodel.DailyRun{}
	x.NextStep(1000)
	if x.Step("skip", 1000) == nil || x.Step("next", 1000) == nil {
		t.Fatal("mandatory interval bypass")
	}
	if x.Step("pause", 3000) != nil || x.Run.Left != 88000 || x.Tick(220000) {
		t.Fatal("pause failed")
	}
	if x.Step("resume", 100000) != nil || x.Run.Due != 188000 || !x.Tick(198000) || x.Run.Index != 2 || x.Done {
		t.Fatal("catch up")
	}
	if x.Step("next", 200000) != nil || !x.Done {
		t.Fatal("completion")
	}
	if x.Validate() == nil {
		t.Fatal("forged run accepted")
	}
}

func TestShiftAcrossMidnight(t *testing.T) {
	at := time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC)
	x := dailyrecords.DailyRecord{Kind: "shift", Title: "Night", Start: at.UnixMilli(), End: at.Add(8 * time.Hour).UnixMilli(), Zone: "UTC", Repeat: "daily", Reminder: 15}
	for _, c := range []struct{ offset, want time.Duration }{{-time.Hour, -15 * time.Minute}, {-15 * time.Minute, 0}, {0, 8 * time.Hour}, {7 * time.Hour, 8 * time.Hour}, {8 * time.Hour, 24*time.Hour - 15*time.Minute}} {
		if got := dailyrecords.DailyNext(x, at.Add(c.offset)); !got.Equal(at.Add(c.want)) {
			t.Fatalf("%v got %v want %v", c.offset, got, at.Add(c.want))
		}
	}
}
