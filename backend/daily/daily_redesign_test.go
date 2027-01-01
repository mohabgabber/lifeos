package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	homeservice "lifeos/backend/home/service"
	"testing"
	"time"
)

func TestFinishFocusCountsOnlyElapsedWholeMinutes(t *testing.T) {
	state := dailymodel.DefaultFocus()
	start := int64(123456000)
	for _, event := range []struct {
		command string
		seconds int64
	}{{"start", 0}, {"pause", 120}, {"resume", 300}, {"pause", 413}, {"finish", 799}} {
		if err := state.Change(dailymodel.MindInput{Command: event.command, Plan: state.Plan}, start+1000*event.seconds, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if state.Active() || len(state.History) != 1 || state.History[0].Minutes != 3 || state.AlertAt != 0 {
		t.Fatalf("incorrect credit: %#v", state)
	}
	if err := state.Change(dailymodel.MindInput{Command: "finish"}, start+900000, "test"); err == nil || len(state.History) != 1 {
		t.Fatal("second finish must not create another record")
	}
}

func TestStoryKeepsRollingWindowAcrossYears(t *testing.T) {
	end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.FixedZone("local", 2*3600))
	h := dailyrecords.NewLifeHistory(end, "2025-01-01")
	h.StoryStart = dailymodel.LifeKey(end.AddDate(0, 0, -364))
	for i := -370; i <= 1; i++ {
		h.At("done", end.AddDate(0, 0, i), 1)
	}
	if len(h.Data["done"]) != 365 || h.Data["done"]["2024-02-29"] != 1 || h.Data["done"]["2024-01-01"] != 0 || h.Data["done"]["2025-01-01"] != 1 {
		t.Fatalf("invalid story range %s through %s", h.StoryStart, h.Date)
	}
}

func TestHomeBriefAgendaAcrossMidnight(t *testing.T) {
	zone := time.FixedZone("local", 2*3600)
	midnight := time.Date(2026, 12, 31, 0, 0, 0, 0, zone)
	now := midnight.Add(23*time.Hour + 50*time.Minute)
	event := dailyrecords.DailyRecord{Kind: "event", Title: "New year", Source: "Subscribed calendar", Start: now.Add(20 * time.Minute).UnixMilli(), End: now.Add(40 * time.Minute).UnixMilli()}
	action, ok := homeservice.BriefAgenda("event-id", event, now, midnight)
	if !ok || action.Archive != "2027-01-01" || action.ID != "event-id" || action.Reason != "Tomorrow at 00:10" || action.Kind != "agenda" {
		t.Fatalf("bad calendar jump: %#v", action)
	}
	if n := homeservice.BriefFree(now, []dailyrecords.DailyRecord{event}); n != 15 {
		t.Fatalf("expected 15 free minutes, got %d", n)
	}
	if _, ok = homeservice.BriefAgenda("event-id", event, midnight.Add(9*time.Hour), midnight); ok {
		t.Fatal("morning brief should stay on today")
	}
	event.Start = now.Add(-24 * time.Hour).UnixMilli()
	action, ok = homeservice.BriefAgenda("event-id", event, now, midnight)
	if !ok || action.Reason != "Under way since 23:50" || homeservice.BriefFree(now, []dailyrecords.DailyRecord{event}) != 0 {
		t.Fatal("overnight event should block focus")
	}
	event.Done = true
	if _, ok = homeservice.BriefAgenda("event-id", event, now, midnight); ok || homeservice.BriefFree(now, []dailyrecords.DailyRecord{event}) != 60 {
		t.Fatal("completed events should not occupy the schedule")
	}
}
