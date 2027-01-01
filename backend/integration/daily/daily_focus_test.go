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

func TestScheduleFocusHistory(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	now := time.Now().UTC().Truncate(time.Minute)
	at := now.Add(5 * time.Minute)
	call := func(path string, in any, status int) platform.Fields {
		t.Helper()
		raw, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("Authorization", "Bearer two")
		out := httptest.NewRecorder()
		api.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatalf("%s expected %d got %d %.100s", path, status, out.Code, out.Body.String())
		}
		var result platform.Fields
		_ = json.Unmarshal(out.Body.Bytes(), &result)
		return result
	}
	params := dailypkg.DailyInput{Day: now.Format(time.DateOnly), Days: 7, Zone: "UTC"}
	save := func(v dailyrecords.DailyRecord, code int) {
		t.Helper()
		body := params
		body.Changes = []dailyrecords.DailyChange{{Entry: v, Token: platform.RandomID()}}
		call("daily/sync", body, code)
	}
	profile := dailyrecords.DailyRecord{Kind: "profile", Title: "Reading", Zone: "UTC", Repeat: "daily", Start: at.UnixMilli(), End: at.Add(30 * time.Minute).UnixMilli(), Options: map[string]string{"autoFocus": "yes", "focusWhen": "Scheduled"}}
	if !dailyrecords.DailyNext(profile, now).Equal(at) {
		t.Fatal("no scheduled start")
	}
	bad := profile
	bad.End = bad.Start + 181*60000
	save(bad, 400)
	save(dailyrecords.DailyRecord{Kind: "focus-log", Title: "Forged", Zone: "UTC"}, 400)
	profile.Options["skipBusy"] = "yes"
	// A private meeting overlaps the first unlocked start. Its name must
	// stay out of Mind history, and it must not delay the next free day.
	startBusy := at.Add(48*time.Hour + time.Minute)
	save(dailyrecords.DailyRecord{Title: "Private conversation", Kind: "appointment", Zone: "UTC", Start: startBusy.UnixMilli(), End: startBusy.Add(20 * time.Minute).UnixMilli()}, 200)
	save(profile, 200)
	run := func(d time.Time) {
		t.Helper()
		if ok, e := dailysessions.DailyDue(&s, context.Background(), d); !ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	run(at)
	timer := func() platform.Fields {
		return call("mind/timer", dailymodel.MindInput{}, 200)["timer"].(platform.Fields)
	}
	if timer()["phase"] != "ready" {
		t.Fatal("assisted schedule")
	}
	save(dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, 200)
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','mind','fixture')"); e != nil {
		t.Fatal(e)
	}
	run(at.Add(24 * time.Hour))
	if _, e := db.Exec("DELETE FROM lifeos_app_lock WHERE member='two' AND app='mind'"); e != nil {
		t.Fatal(e)
	}
	if timer()["phase"] != "ready" {
		t.Fatal("locked schedule")
	}
	run(at.Add(48 * time.Hour))
	if timer()["phase"] != "ready" {
		t.Fatal("calendar exception ignored")
	}
	startFree := at.Add(72 * time.Hour)
	save(dailyrecords.DailyRecord{Title: "Back to back", Kind: "event", Zone: "UTC", Start: startFree.Add(-time.Hour).UnixMilli(), End: startFree.UnixMilli()}, 200)
	save(dailyrecords.DailyRecord{Title: "Finished", Kind: "appointment", Zone: "UTC", Start: startFree.UnixMilli(), End: startFree.Add(15 * time.Minute).UnixMilli(), Done: true}, 200)
	run(startFree)
	if timer()["awaitingJoin"] != true {
		t.Fatal("missing scheduled focus")
	}
	board := call("daily/board", params, 200)
	found := false
	for _, row := range board["items"].([]any) {
		if row.(platform.Fields)["kind"] == "focus-log" {
			log := row.(platform.Fields)["data"].(platform.Fields)
			steps := log["steps"].([]any)
			if len(steps) != 2 || steps[1] != at.Add(48*time.Hour).Format("2006-01-02 15:04")+" · Calendar conflict" {
				t.Fatal("missing private conflict outcome", steps)
			}
			opts := log["options"].(platform.Fields)
			if opts["session"] != timer()["session"] || opts["revision"] != "1" || opts["musicId"] != nil {
				t.Fatal("scheduled log is not bound to the profile revision and timer")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing history")
	}
	run(at.Add(96 * time.Hour))
	if timer()["history"] != nil && len(timer()["history"].([]any)) != 0 {
		t.Fatal("unattended history")
	}
}

func TestRoutineProfileStep(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	call := integrationfixtures.SettingsClient(t, &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)})
	now := time.Now().UTC().Truncate(time.Minute)
	run := func(member, op string, in dailypkg.DailyInput, code int) platform.Fields {
		t.Helper()
		in.Day = now.Format(time.DateOnly)
		in.Days = 7
		in.Zone = "UTC"
		data, _ := json.Marshal(in)
		var body platform.Fields
		if e := json.Unmarshal(data, &body); e != nil {
			t.Fatal(e)
		}
		return call(member, "v1/daily/"+op, body, code)
	}
	save := func(v dailyrecords.DailyRecord, status int) {
		t.Helper()
		run("one", "sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Token: platform.RandomID(), Entry: v}}}, status)
	}
	idOf := func(kind string) string {
		t.Helper()
		for _, item := range run("one", "board", dailypkg.DailyInput{}, 200)["items"].([]any) {
			x := item.(platform.Fields)
			if x["kind"] == kind {
				return x["id"].(string)
			}
		}
		t.Fatal(kind)
		return ""
	}
	timer := func() platform.Fields {
		return call("one", "v1/mind/timer", platform.Fields{}, 200)["timer"].(platform.Fields)
	}
	profile := dailyrecords.DailyRecord{Kind: "profile", Title: "Deep reading", Start: now.UnixMilli(), End: now.Add(22 * time.Minute).UnixMilli(), Zone: "UTC", Options: map[string]string{"focusWhen": "Routine", "autoFocus": "yes"}}
	save(profile, 200)
	key := idOf("profile")
	step := dailymodel.DailyStep{Action: "focus", Profile: key, Revision: 1}
	v := dailyrecords.DailyRecord{Kind: "routine", Title: "Morning", Zone: "UTC", Steps: []string{"Prepare", "Read"}, Flow: []dailymodel.DailyStep{{Action: "check"}, step}}
	v.Flow[1].Revision = 2
	save(v, 400)
	v.Flow[1].Revision = 1
	v.Flow[1].Optional = true
	save(v, 400)
	v.Flow[1].Optional = false
	save(v, 200)
	rid := idOf("routine")
	cmd := func(action string, version, status int) {
		t.Helper()
		run("one", "routine", dailypkg.DailyInput{ID: rid, Command: action, PlanVersion: 1, Version: version}, status)
	}
	cmd("start", 0, 200)
	cmd("next", 1, 200)
	if timer()["phase"] != "ready" {
		t.Fatal("assisted start")
	}
	cmd("cancel", 2, 200)
	save(dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, 200)
	cmd("start", 3, 200)
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','mind','fixture')"); e != nil {
		t.Fatal(e)
	}
	cmd("next", 4, 200)
	if _, e := db.Exec("DELETE FROM lifeos_app_lock WHERE member='one' AND app='mind'"); e != nil {
		t.Fatal(e)
	}
	cmd("pause", 5, 200)
	cmd("resume", 6, 200)
	if timer()["phase"] != "ready" {
		t.Fatal("deferred attempt after unlock")
	}
	cmd("cancel", 7, 200)
	cmd("start", 8, 200)
	cmd("next", 9, 200)
	cmd("next", 9, 409)
	active := timer()
	if active["awaitingJoin"] != true || active["plan"].(platform.Fields)["work"] != float64(22) {
		t.Fatal("profile not activated")
	}
	cmd("next", 10, 200)
	cmd("start", 11, 200)
	cmd("next", 12, 200)
	if timer()["session"] != active["session"] {
		t.Fatal("existing session was replaced")
	}
}

func TestLinkedFocusContinuation(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	for _, scenario := range []string{"complete", "missed", "dismissed", "locked", "paused", "edited"} {
		t.Run(scenario, func(t *testing.T) {
			db := integrationfixtures.FinanceTestDatabase(t)
			s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
			call := integrationfixtures.SettingsClient(t, &s)
			now := time.Now().UTC().Truncate(time.Minute)
			daily := func(path string, in dailypkg.DailyInput, code int) platform.Fields {
				t.Helper()
				in.Day, in.Days, in.Zone = now.Format(time.DateOnly), 7, "UTC"
				raw, _ := json.Marshal(in)
				var body platform.Fields
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				return call("one", "v1/daily/"+path, body, code)
			}
			save := func(v dailyrecords.DailyRecord, id string, version, code int) {
				t.Helper()
				daily("sync", dailypkg.DailyInput{Changes: []dailyrecords.DailyChange{{Entry: v, ID: id, Version: version, Token: platform.RandomID()}}}, code)
			}
			find := func(kind string) platform.Fields {
				t.Helper()
				for _, item := range daily("board", dailypkg.DailyInput{}, 200)["items"].([]any) {
					x := item.(platform.Fields)
					if x["kind"] == kind {
						return x
					}
				}
				t.Fatal("missing", kind)
				return nil
			}
			save(dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, "", 0, 200)
			p := dailyrecords.DailyRecord{Kind: "profile", Title: "Study", Zone: "UTC", Start: now.UnixMilli(), End: now.Add(10 * time.Minute).UnixMilli(), Values: map[string]float64{"break": 2}, Options: map[string]string{"focusWhen": "Routine", "autoFocus": "yes"}}
			save(p, "", 0, 200)
			pid := find("profile")["id"].(string)
			linked := dailymodel.DailyStep{Action: "focus", Profile: pid, Revision: 1, Advance: true}
			plan := dailyrecords.DailyRecord{Kind: "routine", Title: "Study plan", Zone: "UTC", Steps: []string{"Read", "Review", "Pack"}, Flow: []dailymodel.DailyStep{{Action: "check", Advance: true}, linked, {Action: "check"}}}
			save(plan, "", 0, 400)
			plan.Flow[0] = linked
			save(plan, "", 0, 200)
			id := find("routine")["id"].(string)
			cmd := func(name string, n, code int) {
				daily("routine", dailypkg.DailyInput{ID: id, PlanVersion: 1, Version: n, Command: name}, code)
			}
			cmd("start", 0, 200)
			cmd("tick", 1, 200)
			run := func() platform.Fields { return find("routine-run")["data"].(platform.Fields)["run"].(platform.Fields) }
			due := time.UnixMilli(int64(run()["due"].(float64)))
			if due.Sub(now) < 12*time.Minute || due.Sub(now) > 13*time.Minute {
				t.Fatalf("wrong deadline %s", due)
			}
			read := func() platform.Fields { return call("one", "v1/mind/timer", platform.Fields{}, 200) }
			timer := read()
			session := timer["timer"].(platform.Fields)["session"]
			if scenario != "missed" {
				command := "join"
				if scenario == "dismissed" {
					command = "reset"
				}
				call("one", "v1/mind/timer", platform.Fields{"command": command, "version": timer["version"]}, 200)
			}
			switch scenario {
			case "locked":
				if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','mind','fixture')"); err != nil {
					t.Fatal(err)
				}
			case "paused":
				cmd("pause", 1, 200)
				cmd("resume", 2, 200)
			case "edited":
				p.Title = "Edited"
				save(p, pid, 1, 200)
			}
			at := due.Add(time.Second)
			if processed, err := dailysessions.DailyDue(&s, context.Background(), at); err != nil || processed != (scenario != "paused") {
				t.Fatal("worker", processed, err)
			}
			if processed, err := dailysessions.DailyDue(&s, context.Background(), at); err != nil || processed {
				t.Fatal("duplicate wake", processed, err)
			}
			r := run()
			if scenario == "complete" {
				next := read()["timer"].(platform.Fields)
				if r["index"] != float64(1) || next["session"] == session || next["awaitingJoin"] != true || len(next["history"].([]any)) != 1 {
					t.Fatal("next profile did not start exactly once", r, next)
				}
				cmd("tick", 1, 409)
			} else if r["index"] != float64(0) || r["due"] != float64(0) {
				t.Fatal("unexpected automatic step", r)
			}
		})
	}
}
