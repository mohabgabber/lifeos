package main

import (
	"testing"
	"time"
)

func TestFinishFocusCountsOnlyElapsedWholeMinutes(t *testing.T) {
	state := defaultFocus()
	start := int64(123456000)
	for _, event := range []struct {
		command string
		seconds int64
	}{{"start", 0}, {"pause", 120}, {"resume", 300}, {"pause", 413}, {"finish", 799}} {
		if err := state.change(mindInput{Command: event.command, Plan: state.Plan}, start+1000*event.seconds, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if state.active() || len(state.History) != 1 || state.History[0].Minutes != 3 || state.AlertAt != 0 {
		t.Fatalf("incorrect credit: %#v", state)
	}
	if err := state.change(mindInput{Command: "finish"}, start+900000, "test"); err == nil || len(state.History) != 1 {
		t.Fatal("second finish must not create another record")
	}
}

func TestStoryKeepsRollingWindowAcrossYears(t *testing.T) {
	end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.FixedZone("local", 2*3600))
	h := newLifeHistory(end, "2025-01-01")
	h.storyStart = lifeKey(end.AddDate(0, 0, -364))
	for i := -370; i <= 1; i++ {
		h.at("done", end.AddDate(0, 0, i), 1)
	}
	if len(h.data["done"]) != 365 || h.data["done"]["2024-02-29"] != 1 || h.data["done"]["2024-01-01"] != 0 || h.data["done"]["2025-01-01"] != 1 {
		t.Fatalf("invalid story range %s through %s", h.storyStart, h.date)
	}
}

func TestHomeBriefAgendaAcrossMidnight(t *testing.T) {
	zone := time.FixedZone("local", 2*3600)
	midnight := time.Date(2026, 12, 31, 0, 0, 0, 0, zone)
	now := midnight.Add(23*time.Hour + 50*time.Minute)
	event := dailyRecord{Kind: "event", Title: "New year", Source: "Subscribed calendar", Start: now.Add(20 * time.Minute).UnixMilli(), End: now.Add(40 * time.Minute).UnixMilli()}
	action, ok := briefAgenda("event-id", event, now, midnight)
	if !ok || action.Archive != "2027-01-01" || action.ID != "event-id" || action.Reason != "Tomorrow at 00:10" || action.Kind != "agenda" {
		t.Fatalf("bad calendar jump: %#v", action)
	}
	if n := briefFree(now, []dailyRecord{event}); n != 15 {
		t.Fatalf("expected 15 free minutes, got %d", n)
	}
	if _, ok = briefAgenda("event-id", event, midnight.Add(9*time.Hour), midnight); ok {
		t.Fatal("morning brief should stay on today")
	}
	event.Start = now.Add(-24 * time.Hour).UnixMilli()
	action, ok = briefAgenda("event-id", event, now, midnight)
	if !ok || action.Reason != "Under way since 23:50" || briefFree(now, []dailyRecord{event}) != 0 {
		t.Fatal("overnight event should block focus")
	}
	event.Done = true
	if _, ok = briefAgenda("event-id", event, now, midnight); ok || briefFree(now, []dailyRecord{event}) != 60 {
		t.Fatal("completed events should not occupy the schedule")
	}
}

func TestHomeBriefPersonal(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	call := settingsClient(t, &s)
	load := func(user, op string) map[string]any {
		return call(user, "v1/handoff", fields{"op": "brief", "state": fields{"op": op, "key": "projects"}}, 200)
	}
	first := load("one", "")
	if first["owner"] != "one" || first["audio"] == "" || first["items"] == nil {
		t.Fatal("missing day briefing")
	}
	load("one", "topic")
	if load("one", "")["hidden"].(map[string]any)["projects"] != true {
		t.Fatal("topic preference did not persist")
	}
	if load("two", "")["hidden"].(map[string]any)["projects"] == true {
		t.Fatal("preferences leaked to another member")
	}
}
