package daily

import (
	"encoding/json"
	dailypkg "lifeos/backend/daily"
	dailyrecords "lifeos/backend/daily/records"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestDailyRoutineConditions(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	api := integrationfixtures.SettingsClient(t, &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)})
	now := time.Now().UTC().Truncate(time.Minute)
	run := func(member, op string, in dailypkg.DailyInput, want int) platform.Fields {
		t.Helper()
		in.Day = now.Format(time.DateOnly)
		in.Days = 7
		in.Zone = "UTC"
		data, _ := json.Marshal(in)
		var body platform.Fields
		if e := json.Unmarshal(data, &body); e != nil {
			t.Fatal(e)
		}
		return api(member, "v1/daily/"+op, body, want)
	}
	save := func(member string, v dailyrecords.DailyRecord, code int) {
		t.Helper()
		run(member, "sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Token: platform.RandomID(), Entry: v}}}, code)
	}
	get := func(kind string) platform.Fields {
		t.Helper()
		for _, i := range run("one", "board", dailypkg.DailyInput{}, 200)["items"].([]any) {
			row := i.(platform.Fields)
			if row["kind"] == kind {
				return row
			}
		}
		t.Fatal(kind)
		return nil
	}
	save("one", dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, 200)
	plan := dailyrecords.DailyRecord{Kind: "routine", Title: "Morning", Zone: "UTC", Steps: []string{"Prepare"}}
	save("one", plan, 200)
	rid := get("routine")["id"].(string)
	v := dailyrecords.DailyRecord{Kind: "profile", Title: "Work", Start: now.UnixMilli(), End: now.Add(35 * time.Minute).UnixMilli(), Zone: "UTC", Repeat: "daily", Options: map[string]string{"focusWhen": "Completion", "routineVersion": "1", "shiftWindow": "during", "autoFocus": "yes"}}
	save("one", v, 400)
	v.Options["focusRoutine"] = rid
	save("two", v, 400)
	v.Options["routineVersion"] = "2"
	save("one", v, 400)
	v.Options["routineVersion"] = "1"
	save("one", v, 200)
	timer := func() platform.Fields {
		return api("one", "v1/mind/timer", platform.Fields{}, 200)["timer"].(platform.Fields)
	}
	cmd := func(op string, revision int) {
		t.Helper()
		run("one", "routine", dailypkg.DailyInput{ID: rid, Command: op, PlanVersion: 1, Version: revision}, 200)
	}
	cmd("start", 0)
	cmd("cancel", 1)
	save("one", dailyrecords.DailyRecord{Kind: "completion", Title: "Manual", Zone: "UTC", Start: now.UnixMilli(), End: now.UnixMilli(), Options: map[string]string{"routine": rid, "planRevision": "1"}}, 200)
	if timer()["phase"] != "ready" {
		t.Fatal("unexpected start after cancellation or manual note")
	}
	check := func(at time.Time, shift, status, want string) {
		t.Helper()
		tx, e := db.Begin()
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		a := platform.AppRequest{Ctx: t.Context(), Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: "one"}, App: "daily"}}
		profile := v
		profile.Options = map[string]string{"focusWhen": "Scheduled", "shiftWindow": shift, "routineStatus": status, "focusRoutine": rid, "routineVersion": "1"}
		reason, e := dailyrecords.FocusException(a, profile, at)
		if e != nil || reason != want {
			t.Fatalf("shift=%s state=%s got %q %v, want %q", shift, status, reason, e, want)
		}
	}
	check(now, "during", "", "Outside shift hours")
	check(now, "", "done", "Routine not finished")
	check(now, "", "pending", "")
	start := now.Add(-25 * time.Hour)
	save("one", dailyrecords.DailyRecord{Kind: "shift", Title: "Private shift", Zone: "UTC", Start: start.UnixMilli(), End: start.Add(2 * time.Hour).UnixMilli(), Repeat: "daily"}, 200)
	check(now, "outside", "", "During a shift")
	check(now, "during", "", "")
	check(now.Add(time.Hour), "outside", "", "")
	cmd("start", 2)
	cmd("next", 3)
	state := timer()
	if state["awaitingJoin"] != true || state["plan"].(platform.Fields)["label"] != "Work" {
		t.Fatal("completion did not start timer", state)
	}
	at := time.Now().UTC()
	check(at, "during", "done", "")
	check(at, "", "pending", "Routine already finished")
	check(at.AddDate(0, 0, 1), "", "done", "Routine not finished")
	log := get("focus-log")["data"].(platform.Fields)
	if log["title"] != "Timer started" || len(log["steps"].([]any)) != 1 {
		t.Fatal(log)
	}
	plan.Title = "Morning revised"
	run("one", "sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Token: platform.RandomID(), ID: rid, Version: 1, Entry: plan}}}, 200)
	check(at, "", "pending", "Routine changed")
	save("one", v, 400)
}
