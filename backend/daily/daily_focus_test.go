package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestJoinScheduledFocus(t *testing.T) {
	start := int64(1000000)
	state := dailymodel.DefaultFocus()
	usual := state.Plan
	state.Plan.Work = 30
	state.Plan.Rounds = 1
	if err := state.Change(dailymodel.MindInput{Command: "start", Plan: state.Plan}, start, ""); err != nil {
		t.Fatal(err)
	}
	state.AwaitingJoin = true
	state.Previous = &usual
	skip := state
	if !skip.Advance(skip.End, false) || len(skip.History) != 0 || skip.Phase != "finished" || skip.Plan != usual {
		t.Fatal(skip)
	}
	if e := state.Change(dailymodel.MindInput{Command: "join"}, start+70000, ""); e != nil {
		t.Fatal(e)
	}
	if state.AwaitingJoin || state.Plan.Work != 28 || state.Start != start+70000 {
		t.Fatal(state)
	}
	state.Advance(state.End, false)
	if len(state.History) != 1 || state.History[0].Minutes != 28 {
		t.Fatal(state.History)
	}
	state.Advance(state.End, false)
	if state.Plan != usual || state.Previous != nil || state.Phase != "finished" {
		t.Fatal(state)
	}
}

func TestFocusExceptionDays(t *testing.T) {
	zone, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 12, 20, 0, 5, 0, 0, zone)
	v := dailyrecords.DailyRecord{Kind: "profile", Title: "Read", Start: due.UnixMilli(), End: due.Add(25 * time.Minute).UnixMilli(), Zone: zone.String(), Options: map[string]string{"focusDays": "17", "pauseThrough": "2026-12-20", "autoFocus": "yes", "focusWhen": "Scheduled"}}
	if v.ValidateFocus() != nil {
		t.Fatal("valid date")
	}
	for offset, expect := range map[int]string{-1: "Automatic starts paused", 0: "Automatic starts paused", 1: "", 2: "Day excluded", 7: ""} {
		reason, err := dailyrecords.FocusException((platform.AppRequest{}), v, due.AddDate(0, 0, offset))
		if err != nil || reason != expect {
			t.Fatal(offset, reason, err)
		}
	}
	for k, bad := range map[string]string{"focusDays": "1277", "pauseThrough": "2026-02-29", "skipBusy": "sometimes"} {
		saved := v.Options[k]
		v.Options[k] = bad
		if v.ValidateFocus() == nil {
			t.Fatal(k)
		}
		v.Options[k] = saved
	}
}

func TestFocusWindowCalendar(t *testing.T) {
	at := time.Date(2026, 11, 1, 3, 55, 0, 0, time.UTC)
	end := at.Add(30 * time.Minute)
	// US daylight saving ends that morning. A midnight appointment in
	// New York overlaps even though it is the next day in its local zone.
	start := time.Date(2026, 10, 25, 4, 0, 0, 0, time.UTC)
	item := dailyrecords.DailyRecord{Start: start.UnixMilli(), End: start.Add(20 * time.Minute).UnixMilli(), Repeat: "weekly", Zone: "America/New_York"}
	if _, _, busy := dailyrecords.DailyBetween(item, at, end); !busy {
		t.Fatal("missed midnight recurrence")
	}
	if _, _, busy := dailyrecords.DailyBetween(item, at, at.Add(5*time.Minute)); busy {
		t.Fatal("adjacent start")
	}
	if _, _, busy := dailyrecords.DailyBetween(item, at.Add(25*time.Minute), end); busy {
		t.Fatal("adjacent finish")
	}
}
