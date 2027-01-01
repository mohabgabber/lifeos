package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHomeBriefOptionalSourceFailure(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	call := settingsClient(t, &s)
	// An older, incompatible project must not break a valid Daily or Health summary.
	insert := func(app, kind, id string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := appSeal(app, "one", "item/"+id+"/"+kind, raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_item(app,id,owner,kind,payload) VALUES($1,$2,'one',$3,$4)", app, id, kind, sealed); err != nil {
			t.Fatal(err)
		}
	}
	insert("projects", "project", "broken", "old format")
	insert("health", "entry", "valid", healthEntry{At: time.Now().UTC(), Type: "steps", Mode: "override", Value: 1234})
	load := func() fields { return call("one", "v1/handoff", fields{"op": "brief", "state": fields{}}, 200) }
	x := load()
	if x["partial"] != true || !strings.Contains(x["audio"].(string), "1234 steps") {
		t.Fatalf("missing usable briefing: %#v", x)
	}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','health','fixture'),('one','projects','fixture')"); err != nil {
		t.Fatal(err)
	}
	x = load()
	if x["partial"] != false || strings.Contains(x["audio"].(string), "1234 steps") {
		t.Fatalf("protected inputs should be excluded: %#v", x)
	}
}

func TestHomeBriefSourceRollback(t *testing.T) {
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := appRequest{ctx: t.Context(), tx: tx}
	if briefSource(a, "test", func() error { _, e := tx.Exec("SELECT 1/0"); return e }) {
		t.Fatal("failed optional query succeeded")
	}
	if _, err = tx.Exec("SELECT 1"); err != nil {
		t.Fatal(err)
	}
}

func TestHomeBriefReadsDoNotWaitForPersonalWrites(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	writer, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	reader, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	if _, err = reader.Exec("SET LOCAL lock_timeout='400ms'"); err != nil {
		t.Fatal(err)
	}
	a := appRequest{ctx: t.Context(), tx: writer}
	a.ID = "one"
	for _, item := range [][3]string{{"mind", "timer", "focus"}, {"health", "goals", "health"}, {"health", "coach-profile", "settings"}} {
		a.App = item[0]
		if _, err = a.personal(item[1], item[2]); err != nil {
			t.Fatal(err)
		}
	}
	// Previously Home took timer → goals, whereas Health took goals →
	// profile → timer. A reader should now be able to use committed data
	// while another transaction holds all three mutation locks.
	a.tx = reader
	a.App = "mind"
	if _, err = wellbeingFocus(a); err != nil {
		t.Fatal(err)
	}
	a.App = "health"
	if _, err = healthSnapshot(a, healthInput{Day: "2026-01-01", Zone: "UTC", Days: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = decodeCoach(a.personalSnapshot("coach-profile", "settings")); err != nil {
		t.Fatal(err)
	}
	var locked int
	if err = reader.QueryRow("SELECT count(*) FROM pg_locks WHERE pid=pg_backend_pid() AND locktype='advisory'").Scan(&locked); err != nil {
		t.Fatal(err)
	}
	if locked != 0 {
		t.Fatalf("readers acquired %d advisory locks", locked)
	}
}

func TestHomeBriefSensorOnly(t *testing.T) {
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	v := dailyRecord{Kind: "measurement", Category: "steps", Value: 345, Start: day.Add(time.Hour).UnixMilli()}
	state := dailyReport(day, 1, []dailyRecord{v}, nil, nil, focusState{}, nil, nil)
	if got := state["days"].([]dailyDay)[0].Values["steps"]; got != 345 {
		t.Fatal(got)
	}
}
