package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScheduleFocusHistory(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	now := time.Now().UTC().Truncate(time.Minute)
	at := now.Add(5 * time.Minute)
	call := func(path string, in any, status int) fields {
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
		var result fields
		_ = json.Unmarshal(out.Body.Bytes(), &result)
		return result
	}
	params := dailyInput{Day: now.Format(time.DateOnly), Days: 7, Zone: "UTC"}
	save := func(v dailyRecord, code int) {
		t.Helper()
		body := params
		body.Changes = []dailyChange{{Entry: v, Token: randomID()}}
		call("daily/sync", body, code)
	}
	profile := dailyRecord{Kind: "profile", Title: "Reading", Zone: "UTC", Repeat: "daily", Start: at.UnixMilli(), End: at.Add(30 * time.Minute).UnixMilli(), Options: map[string]string{"autoFocus": "yes", "focusWhen": "Scheduled"}}
	if !dailyNext(profile, now).Equal(at) {
		t.Fatal("no scheduled start")
	}
	bad := profile
	bad.End = bad.Start + 181*60000
	save(bad, 400)
	save(dailyRecord{Kind: "focus-log", Title: "Forged", Zone: "UTC"}, 400)
	profile.Options["skipBusy"] = "yes"
	// A private meeting overlaps the first unlocked start. Its name must
	// stay out of Mind history, and it must not delay the next free day.
	startBusy := at.Add(48*time.Hour + time.Minute)
	save(dailyRecord{Title: "Private conversation", Kind: "appointment", Zone: "UTC", Start: startBusy.UnixMilli(), End: startBusy.Add(20 * time.Minute).UnixMilli()}, 200)
	save(profile, 200)
	run := func(d time.Time) {
		t.Helper()
		if ok, e := s.dailyDue(context.Background(), d); !ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	run(at)
	timer := func() fields { return call("mind/timer", mindInput{}, 200)["timer"].(fields) }
	if timer()["phase"] != "ready" {
		t.Fatal("assisted schedule")
	}
	save(dailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, 200)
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
	save(dailyRecord{Title: "Back to back", Kind: "event", Zone: "UTC", Start: startFree.Add(-time.Hour).UnixMilli(), End: startFree.UnixMilli()}, 200)
	save(dailyRecord{Title: "Finished", Kind: "appointment", Zone: "UTC", Start: startFree.UnixMilli(), End: startFree.Add(15 * time.Minute).UnixMilli(), Done: true}, 200)
	run(startFree)
	if timer()["awaitingJoin"] != true {
		t.Fatal("missing scheduled focus")
	}
	board := call("daily/board", params, 200)
	found := false
	for _, row := range board["items"].([]any) {
		if row.(fields)["kind"] == "focus-log" {
			log := row.(fields)["data"].(fields)
			steps := log["steps"].([]any)
			if len(steps) != 2 || steps[1] != at.Add(48*time.Hour).Format("2006-01-02 15:04")+" · Calendar conflict" {
				t.Fatal("missing private conflict outcome", steps)
			}
			opts := log["options"].(fields)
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

func TestJoinScheduledFocus(t *testing.T) {
	start := int64(1000000)
	state := defaultFocus()
	usual := state.Plan
	state.Plan.Work = 30
	state.Plan.Rounds = 1
	if err := state.change(mindInput{Command: "start", Plan: state.Plan}, start, ""); err != nil {
		t.Fatal(err)
	}
	state.AwaitingJoin = true
	state.Previous = &usual
	skip := state
	if !skip.advance(skip.End, false) || len(skip.History) != 0 || skip.Phase != "finished" || skip.Plan != usual {
		t.Fatal(skip)
	}
	if e := state.change(mindInput{Command: "join"}, start+70000, ""); e != nil {
		t.Fatal(e)
	}
	if state.AwaitingJoin || state.Plan.Work != 28 || state.Start != start+70000 {
		t.Fatal(state)
	}
	state.advance(state.End, false)
	if len(state.History) != 1 || state.History[0].Minutes != 28 {
		t.Fatal(state.History)
	}
	state.advance(state.End, false)
	if state.Plan != usual || state.Previous != nil || state.Phase != "finished" {
		t.Fatal(state)
	}
}
func TestRoutineProfileStep(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)})
	now := time.Now().UTC().Truncate(time.Minute)
	run := func(member, op string, in dailyInput, code int) fields {
		t.Helper()
		in.Day = now.Format(time.DateOnly)
		in.Days = 7
		in.Zone = "UTC"
		data, _ := json.Marshal(in)
		var body fields
		if e := json.Unmarshal(data, &body); e != nil {
			t.Fatal(e)
		}
		return call(member, "v1/daily/"+op, body, code)
	}
	save := func(v dailyRecord, status int) {
		t.Helper()
		run("one", "sync", dailyInput{Changes: []dailyChange{{Token: randomID(), Entry: v}}}, status)
	}
	idOf := func(kind string) string {
		t.Helper()
		for _, item := range run("one", "board", dailyInput{}, 200)["items"].([]any) {
			x := item.(fields)
			if x["kind"] == kind {
				return x["id"].(string)
			}
		}
		t.Fatal(kind)
		return ""
	}
	timer := func() fields { return call("one", "v1/mind/timer", fields{}, 200)["timer"].(fields) }
	profile := dailyRecord{Kind: "profile", Title: "Deep reading", Start: now.UnixMilli(), End: now.Add(22 * time.Minute).UnixMilli(), Zone: "UTC", Options: map[string]string{"focusWhen": "Routine", "autoFocus": "yes"}}
	save(profile, 200)
	key := idOf("profile")
	step := dailyStep{Action: "focus", Profile: key, Revision: 1}
	v := dailyRecord{Kind: "routine", Title: "Morning", Zone: "UTC", Steps: []string{"Prepare", "Read"}, Flow: []dailyStep{{Action: "check"}, step}}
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
		run("one", "routine", dailyInput{ID: rid, Command: action, PlanVersion: 1, Version: version}, status)
	}
	cmd("start", 0, 200)
	cmd("next", 1, 200)
	if timer()["phase"] != "ready" {
		t.Fatal("assisted start")
	}
	cmd("cancel", 2, 200)
	save(dailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, 200)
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
	if active["awaitingJoin"] != true || active["plan"].(fields)["work"] != float64(22) {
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
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	for _, scenario := range []string{"complete", "missed", "dismissed", "locked", "paused", "edited"} {
		t.Run(scenario, func(t *testing.T) {
			db := financeTestDatabase(t)
			s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
			call := settingsClient(t, &s)
			now := time.Now().UTC().Truncate(time.Minute)
			daily := func(path string, in dailyInput, code int) fields {
				t.Helper()
				in.Day, in.Days, in.Zone = now.Format(time.DateOnly), 7, "UTC"
				raw, _ := json.Marshal(in)
				var body fields
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				return call("one", "v1/daily/"+path, body, code)
			}
			save := func(v dailyRecord, id string, version, code int) {
				t.Helper()
				daily("sync", dailyInput{Changes: []dailyChange{{Entry: v, ID: id, Version: version, Token: randomID()}}}, code)
			}
			find := func(kind string) fields {
				t.Helper()
				for _, item := range daily("board", dailyInput{}, 200)["items"].([]any) {
					x := item.(fields)
					if x["kind"] == kind {
						return x
					}
				}
				t.Fatal("missing", kind)
				return nil
			}
			save(dailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Proactive"}}, "", 0, 200)
			p := dailyRecord{Kind: "profile", Title: "Study", Zone: "UTC", Start: now.UnixMilli(), End: now.Add(10 * time.Minute).UnixMilli(), Values: map[string]float64{"break": 2}, Options: map[string]string{"focusWhen": "Routine", "autoFocus": "yes"}}
			save(p, "", 0, 200)
			pid := find("profile")["id"].(string)
			linked := dailyStep{Action: "focus", Profile: pid, Revision: 1, Advance: true}
			plan := dailyRecord{Kind: "routine", Title: "Study plan", Zone: "UTC", Steps: []string{"Read", "Review", "Pack"}, Flow: []dailyStep{{Action: "check", Advance: true}, linked, {Action: "check"}}}
			save(plan, "", 0, 400)
			plan.Flow[0] = linked
			save(plan, "", 0, 200)
			id := find("routine")["id"].(string)
			cmd := func(name string, n, code int) {
				daily("routine", dailyInput{ID: id, PlanVersion: 1, Version: n, Command: name}, code)
			}
			cmd("start", 0, 200)
			cmd("tick", 1, 200)
			run := func() fields { return find("routine-run")["data"].(fields)["run"].(fields) }
			due := time.UnixMilli(int64(run()["due"].(float64)))
			if due.Sub(now) < 12*time.Minute || due.Sub(now) > 13*time.Minute {
				t.Fatalf("wrong deadline %s", due)
			}
			read := func() fields { return call("one", "v1/mind/timer", fields{}, 200) }
			timer := read()
			session := timer["timer"].(fields)["session"]
			if scenario != "missed" {
				command := "join"
				if scenario == "dismissed" {
					command = "reset"
				}
				call("one", "v1/mind/timer", fields{"command": command, "version": timer["version"]}, 200)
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
			if processed, err := s.dailyDue(context.Background(), at); err != nil || processed != (scenario != "paused") {
				t.Fatal("worker", processed, err)
			}
			if processed, err := s.dailyDue(context.Background(), at); err != nil || processed {
				t.Fatal("duplicate wake", processed, err)
			}
			r := run()
			if scenario == "complete" {
				next := read()["timer"].(fields)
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

func TestFocusExceptionDays(t *testing.T) {
	zone, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 12, 20, 0, 5, 0, 0, zone)
	v := dailyRecord{Kind: "profile", Title: "Read", Start: due.UnixMilli(), End: due.Add(25 * time.Minute).UnixMilli(), Zone: zone.String(), Options: map[string]string{"focusDays": "17", "pauseThrough": "2026-12-20", "autoFocus": "yes", "focusWhen": "Scheduled"}}
	if v.validateFocus() != nil {
		t.Fatal("valid date")
	}
	for offset, expect := range map[int]string{-1: "Automatic starts paused", 0: "Automatic starts paused", 1: "", 2: "Day excluded", 7: ""} {
		reason, err := (appRequest{}).focusException(v, due.AddDate(0, 0, offset))
		if err != nil || reason != expect {
			t.Fatal(offset, reason, err)
		}
	}
	for k, bad := range map[string]string{"focusDays": "1277", "pauseThrough": "2026-02-29", "skipBusy": "sometimes"} {
		saved := v.Options[k]
		v.Options[k] = bad
		if v.validateFocus() == nil {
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
	item := dailyRecord{Start: start.UnixMilli(), End: start.Add(20 * time.Minute).UnixMilli(), Repeat: "weekly", Zone: "America/New_York"}
	if _, _, busy := dailyBetween(item, at, end); !busy {
		t.Fatal("missed midnight recurrence")
	}
	if _, _, busy := dailyBetween(item, at, at.Add(5*time.Minute)); busy {
		t.Fatal("adjacent start")
	}
	if _, _, busy := dailyBetween(item, at.Add(25*time.Minute), end); busy {
		t.Fatal("adjacent finish")
	}
}
