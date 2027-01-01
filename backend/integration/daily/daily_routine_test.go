package daily

import (
	"bytes"
	"context"
	"encoding/json"
	"lifeos/backend"
	dailypkg "lifeos/backend/daily"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRoutineSync(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	s := platform.Server{Db: integrationfixtures.FinanceTestDatabase(t), Zone: time.UTC}
	api := backend.Handler(&s)
	now := time.Now().UTC()
	do := func(member, op string, in dailypkg.DailyInput, want int) platform.Fields {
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
		var out platform.Fields
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	items := func() []any { return do("one", "board", dailypkg.DailyInput{}, 200)["items"].([]any) }
	start := now.Add(time.Minute)
	plan := dailyrecords.DailyRecord{Kind: "routine", Title: "Bedtime", Zone: "UTC", Start: start.UnixMilli(), End: start.UnixMilli(), Steps: []string{"Quiet", "Tomorrow", "Rest"}, Flow: []dailymodel.DailyStep{{Action: "timer", Seconds: 60}, {Action: "planner", Optional: true}, {Action: "check"}}, Options: map[string]string{"trigger": "Scheduled", "autoStart": "yes"}}
	save := func(x dailyrecords.DailyRecord, token string, n int) {
		do("one", "sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Entry: x, Token: token}}}, n)
	}
	save(plan, "routine.test.1", 200)
	id := items()[0].(map[string]any)["id"].(string)
	process := func(at time.Time) {
		t.Helper()
		if ok, e := dailysessions.DailyDue(&s, context.Background(), at); e != nil || !ok {
			t.Fatal("timer", ok, e)
		}
	}
	process(start.Add(time.Second))
	process(start.Add(65 * time.Second))
	if len(items()) != 2 {
		t.Fatal("no scheduled run")
	}
	command := func(member, action string, revision, status int) {
		do(member, "routine", dailypkg.DailyInput{ID: id, Command: action, PlanVersion: 1, Version: revision}, status)
	}
	command("two", "next", 2, 404)
	command("one", "skip", 2, 200)
	command("one", "next", 2, 409)
	command("one", "next", 3, 200)
	command("one", "next", 3, 409)
	if len(items()) != 3 || len(do("two", "board", dailypkg.DailyInput{}, 200)["items"].([]any)) != 0 {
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
	shift := dailyrecords.DailyRecord{Kind: "shift", Title: "Overnight", Zone: "UTC", Start: start.Add(5 * time.Minute).UnixMilli(), End: start.Add(7 * time.Minute).UnixMilli()}
	save(shift, "trigger.shift", 200)
	makePlan := func(trigger string) dailyrecords.DailyRecord {
		return dailyrecords.DailyRecord{Kind: "routine", Title: trigger, Zone: "UTC", Start: now.Add(-24 * time.Hour).UnixMilli(), End: now.Add(-24 * time.Hour).UnixMilli(), Repeat: "daily", Steps: []string{"Check"}, Options: map[string]string{"autoStart": "yes", "trigger": trigger}}
	}
	save(makePlan("Work"), "trigger.before", 200)
	save(makePlan("After work"), "trigger.after", 200)
	save(makePlan("Wake"), "trigger.wake", 200)
	state := func(name string) (string, int) {
		t.Helper()
		for _, item := range items() {
			var x platform.AppItem
			b, _ := json.Marshal(item)
			if e := json.Unmarshal(b, &x); e != nil {
				t.Fatal(e)
			}
			var record dailyrecords.DailyRecord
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
	wake := dailyrecords.DailyRecord{Title: "Private sleep record", Kind: "sleep", Zone: "UTC", Source: "Sleep API", Confidence: "low estimate", Start: now.Add(-8 * time.Hour).UnixMilli(), End: now.Add(-time.Minute).UnixMilli()}
	observe := func(token string) {
		do("one", "sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Entry: wake, External: token, Token: token}}}, 200)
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
	save(dailyrecords.DailyRecord{Kind: "preferences", Title: "Mode", Zone: "UTC", Options: map[string]string{"mode": "Passive"}}, "passive.mode", 200)
	save(makePlan("Wake"), "passive.wake", 200)
	observe("wake.passive")
	if _, v := state("Wake"); v != 0 {
		t.Fatal("passive mode started a routine")
	}
	if len(do("two", "board", dailypkg.DailyInput{}, 200)["items"].([]any)) != 0 {
		t.Fatal("cross-member signal")
	}

}
