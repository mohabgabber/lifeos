package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRoutineDeadline(t *testing.T) {
	at := time.Date(2026, 10, 15, 13, 0, 0, 0, time.UTC)
	x := dailyRecord{Title: "Afternoon", Kind: "routine", Start: at.UnixMilli(), End: at.UnixMilli(), Zone: "UTC", Repeat: "daily", Reminder: 10, Steps: []string{"Rest", "Move", "Review"}, Flow: []dailyStep{{Action: "timer", Seconds: 90}, {Action: "timer", Seconds: 10, Optional: true}, {Action: "check"}}, Options: map[string]string{"trigger": "Scheduled", "autoStart": "yes"}}
	if e := x.validate(); e != nil {
		t.Fatal(e)
	}
	if !dailyNext(x, at.Add(-time.Hour)).Equal(at.Add(-10*time.Minute)) || !dailyNext(x, at.Add(-8*time.Minute)).Equal(at) || !routineDue(x, at) || routineDue(x, at.Add(-10*time.Minute)) {
		t.Fatal("schedule skipped or duplicated")
	}
	x.Run = &dailyRun{}
	x.nextStep(1000)
	if x.step("skip", 1000) == nil || x.step("next", 1000) == nil {
		t.Fatal("mandatory interval bypass")
	}
	if x.step("pause", 3000) != nil || x.Run.Left != 88000 || x.tick(220000) {
		t.Fatal("pause failed")
	}
	if x.step("resume", 100000) != nil || x.Run.Due != 188000 || !x.tick(198000) || x.Run.Index != 2 || x.Done {
		t.Fatal("catch up")
	}
	if x.step("next", 200000) != nil || !x.Done {
		t.Fatal("completion")
	}
	if x.validate() == nil {
		t.Fatal("forged run accepted")
	}
}
func TestRoutineSync(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	s := server{db: financeTestDatabase(t), zone: time.UTC}
	api := s.handler()
	now := time.Now().UTC()
	do := func(member, op string, in dailyInput, want int) fields {
		t.Helper()
		in.Day = now.Format(time.DateOnly)
		in.Days = 7
		in.Zone = "UTC"
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/api/v1/daily/"+op, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+member)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s want %d got %d %.120s", op, want, w.Code, w.Body.String())
		}
		var out fields
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	items := func() []any { return do("one", "board", dailyInput{}, 200)["items"].([]any) }
	start := now.Add(time.Minute)
	plan := dailyRecord{Kind: "routine", Title: "Bedtime", Zone: "UTC", Start: start.UnixMilli(), End: start.UnixMilli(), Steps: []string{"Quiet", "Tomorrow", "Rest"}, Flow: []dailyStep{{Action: "timer", Seconds: 60}, {Action: "planner", Optional: true}, {Action: "check"}}, Options: map[string]string{"trigger": "Scheduled", "autoStart": "yes"}}
	save := func(x dailyRecord, token string, n int) {
		do("one", "sync", dailyInput{Changes: []dailyChange{{Entry: x, Token: token}}}, n)
	}
	save(plan, "routine.test.1", 200)
	id := items()[0].(map[string]any)["id"].(string)
	process := func(at time.Time) {
		t.Helper()
		if ok, e := s.dailyDue(context.Background(), at); e != nil || !ok {
			t.Fatal("timer", ok, e)
		}
	}
	process(start.Add(time.Second))
	process(start.Add(65 * time.Second))
	if len(items()) != 2 {
		t.Fatal("no scheduled run")
	}
	command := func(member, action string, revision, status int) {
		do(member, "routine", dailyInput{ID: id, Command: action, PlanVersion: 1, Version: revision}, status)
	}
	command("two", "next", 2, 404)
	command("one", "skip", 2, 200)
	command("one", "next", 2, 409)
	command("one", "next", 3, 200)
	command("one", "next", 3, 409)
	if len(items()) != 3 || len(do("two", "board", dailyInput{}, 200)["items"].([]any)) != 0 {
		t.Fatal("completion duplicated or visible")
	}
	command("one", "start", 4, 200)
	command("one", "cancel", 5, 200)
	if len(items()) != 3 {
		t.Fatal("cancel logged completion")
	}
	plan.Flow = plan.Flow[:1]
	save(plan, "routine.test.invalid", 400)
	// Both boundaries come from a shift created before the templates.
	shift := dailyRecord{Kind: "shift", Title: "Overnight", Zone: "UTC", Start: start.Add(5 * time.Minute).UnixMilli(), End: start.Add(7 * time.Minute).UnixMilli()}
	save(shift, "trigger.shift", 200)
	makePlan := func(trigger string) dailyRecord {
		return dailyRecord{Kind: "routine", Title: trigger, Zone: "UTC", Start: now.Add(-24 * time.Hour).UnixMilli(), End: now.Add(-24 * time.Hour).UnixMilli(), Repeat: "daily", Steps: []string{"Check"}, Options: map[string]string{"autoStart": "yes", "trigger": trigger}}
	}
	save(makePlan("Work"), "trigger.before", 200)
	save(makePlan("After work"), "trigger.after", 200)
	save(makePlan("Wake"), "trigger.wake", 200)
	state := func(name string) (string, int) {
		t.Helper()
		for _, item := range items() {
			var x appItem
			b, _ := json.Marshal(item)
			if e := json.Unmarshal(b, &x); e != nil {
				t.Fatal(e)
			}
			var record dailyRecord
			if e := json.Unmarshal(x.Data, &record); e != nil {
				t.Fatal(e)
			}
			if x.Kind == "routine-run" && record.Title == name && record.Run != nil {
				return record.Options["routine"], x.Version
			}
		}
		return "", 0
	}
	process(start.Add(5 * time.Minute))
	if _, v := state("Work"); v != 1 {
		t.Fatal("shift start")
	}
	process(start.Add(7 * time.Minute))
	if _, v := state("After work"); v != 1 {
		t.Fatal("shift end")
	}
	wake := dailyRecord{Title: "Private sleep record", Kind: "sleep", Zone: "UTC", Source: "Sleep API", Confidence: "low estimate", Start: now.Add(-8 * time.Hour).UnixMilli(), End: now.Add(-time.Minute).UnixMilli()}
	observe := func(token string) {
		do("one", "sync", dailyInput{Changes: []dailyChange{{Entry: wake, External: token, Token: token}}}, 200)
	}
	observe("wake.low.estimate")
	if _, v := state("Wake"); v != 0 {
		t.Fatal("uncertain signal")
	}
	wake.Confidence = "high estimate"
	observe("wake.high.estimate")
	id, rev := state("Wake")
	if rev != 1 {
		t.Fatal("wake detection")
	}
	command("one", "cancel", 1, 200)
	wake.Source = "Health Connect"
	observe("wake.other.source")
	if _, v := state("Wake"); v != 0 {
		t.Fatal("wake replay")
	}
	save(dailyRecord{Kind: "preferences", Title: "Mode", Zone: "UTC", Options: map[string]string{"mode": "Passive"}}, "passive.mode", 200)
	save(makePlan("Wake"), "passive.wake", 200)
	observe("wake.passive")
	if _, v := state("Wake"); v != 0 {
		t.Fatal("passive mode started a routine")
	}
	if len(do("two", "board", dailyInput{}, 200)["items"].([]any)) != 0 {
		t.Fatal("cross-member signal")
	}

}

func TestShiftAcrossMidnight(t *testing.T) {
	at := time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC)
	x := dailyRecord{Kind: "shift", Title: "Night", Start: at.UnixMilli(), End: at.Add(8 * time.Hour).UnixMilli(), Zone: "UTC", Repeat: "daily", Reminder: 15}
	for _, c := range []struct{ offset, want time.Duration }{{-time.Hour, -15 * time.Minute}, {-15 * time.Minute, 0}, {0, 8 * time.Hour}, {7 * time.Hour, 8 * time.Hour}, {8 * time.Hour, 24*time.Hour - 15*time.Minute}} {
		if got := dailyNext(x, at.Add(c.offset)); !got.Equal(at.Add(c.want)) {
			t.Fatalf("%v got %v want %v", c.offset, got, at.Add(c.want))
		}
	}
}
