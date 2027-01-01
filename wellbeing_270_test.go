package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestActiveMinutesAcrossDevices(t *testing.T) {
	var v reminderWindow
	names := []string{"Look away", "Drink water"}
	periods := map[string]int64{"Look away": 1200000, "Drink water": 3600000}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
	for i := 0; i < 40; i++ {
		at := now + 30000*int64(i)
		if label := v.accrue(at, names, periods); label != "" {
			t.Fatal("early", label)
		}
		v.accrue(at-10, names, periods)
		v.accrue(at, names, periods)
	}
	if v.Elapsed["Look away"] != 1170000 {
		t.Fatal("time counted twice", v.Elapsed)
	}
	if label := v.accrue(now+1200000, names, periods); label != "Look away" {
		t.Fatal("not due", label)
	}
	v.SpaceUntil = now + 1380000
	if label := v.accrue(now+1230000, names, periods); label != "" {
		t.Fatal("two breaks at once", label)
	}
	if label := v.accrue(now+86400000, names, periods); label != "" || v.Elapsed["Look away"] != 0 || v.Elapsed["Drink water"] != 1230000 {
		t.Fatal("idle credited incorrectly", label, v.Elapsed)
	}
	delete(periods, "Drink water")
	v.accrue(now+86430000, names[:1], periods)
	if _, found := v.Elapsed["Drink water"]; found {
		t.Fatal("old time survived disabling")
	}
}

func TestTrialPatternAndPendingCheck(t *testing.T) {
	today := "2026-11-05"
	data := map[string]map[string]float64{}
	for i := 1; i <= 28; i++ {
		data[lifeShift(today, -i)] = map[string]float64{"sleep": 8}
	}
	if trialPattern(data, today) != nil {
		t.Fatal("unlogged caffeine classified")
	}
	for i := 1; i <= 28; i++ {
		v := data[lifeShift(today, -i)]
		if i%2 == 0 {
			v["last caffeine"] = 1080
			v["sleep"] = 7
		} else {
			v["last caffeine"] = 480
		}
	}
	if p := trialPattern(data, today); p == nil || p["kind"] != "caffeine" {
		t.Fatal("missing pattern")
	}
	var b trialShelf
	start := trialCommand{ID: "test-trial-1234", Op: "start", Definition: trialDefinition{Title: "Stretching", Kind: "custom", Metric: "work", Days: 7}}
	if e := b.change(start, today); e != nil {
		t.Fatal(e)
	}
	cmd := trialCommand{ID: start.ID, Op: "check", Date: today, Check: trialCheck{Met: "yes"}, Expected: &trialCheck{}}
	for i := 0; i < 2; i++ {
		if e := b.change(cmd, today); e != nil {
			t.Fatal(e)
		}
	}
	cmd.Check.Met = "no"
	if e := b.change(cmd, today); e == nil {
		t.Fatal("stale check replaced newer result")
	}
}

func TestTrialAPIKeepsCheckInsPrivate(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	post := func(user, app string, in lifeInput) fields {
		t.Helper()
		in.Zone = "UTC"
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+app+"/life-progress", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s %d %s", user, app, w.Code, w.Body.String())
		}
		var v fields
		if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, app := range []string{"daily", "health"} {
		id := "a-unique-client-experiment-" + app
		def := trialDefinition{Title: "Try a different morning", Kind: "custom", Days: 7, Metric: "work"}
		run := func(c trialCommand) fields { return post("one", app, lifeInput{Trial: &c}) }
		run(trialCommand{Op: "view"})
		run(trialCommand{Op: "preview", Definition: def})
		start := trialCommand{Op: "start", ID: id, Definition: def}
		run(start)
		v := run(start)
		if len(v["runs"].([]any)) != 1 {
			t.Fatal("duplicate experiment")
		}
		day := v["today"].(string)
		check := trialCommand{Op: "check", ID: id, Date: day, Check: trialCheck{Met: "yes", Note: "private"}}
		run(check)
		v = run(trialCommand{Op: "view", ID: id})
		rows := v["rows"].([]any)
		if rows[len(rows)-1].(map[string]any)["Status"] != "yes" {
			t.Fatal("lost check-in")
		}
		if other := post("two", app, lifeInput{Trial: &trialCommand{Op: "view"}}); other["trial"] != nil {
			t.Fatal("another member saw the question")
		}
		if post("one", app, lifeInput{})["run"] == nil {
			t.Fatal("experiment missing on overview")
		}
	}
}
