package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDailyRanges(t *testing.T) {
	d := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	at := func(h int) int64 { return d.Add(time.Duration(h) * time.Hour).UnixMilli() }
	records := []dailyRecord{
		{Kind: "sleep", Start: at(-1), End: at(7), Source: "Sleep API"},
		{Kind: "sleep", Start: at(0), End: at(6), Source: "Health Connect"},
		{Kind: "sleep", Start: at(14), End: at(15), Source: "manual"},
		{Kind: "work", Start: at(8), End: at(11)},
		{Kind: "work", Start: at(10), End: at(12)},
		{Kind: "shift", Start: at(8), End: at(13)},
		{Kind: "timeline", Start: at(11), End: at(13), Category: "Reading"},
		{Kind: "usage", Start: at(0), End: at(14), Value: 145, Source: "Android", Values: map[string]float64{"meetingScreen": 17, "workScreen": 70, "during:meetingA": 17}},
		{Kind: "usage", Start: at(0), End: at(13), Value: 100, Source: "Android"},
	}
	x := dailyReport(d, 1, records, nil, nil, focusState{}, nil, nil)["days"].([]dailyDay)[0]
	if x.Values["work"] != 240 || x.Values["sleep"] != 7 || x.Values["screen"] != 145 || x.Values["planned"] != 300 || x.Values["tracked"] != 720 {
		t.Fatal(x)
	}
	if x.Values["meetingScreen"] != 17 || x.Values["workScreen"] != 70 || x.Values["during:meetingA"] != 0 {
		t.Fatal("usage disaggregation", x)
	}
	if _, ok := x.Values["mood"]; ok {
		t.Fatal("missing measurement invented")
	}
	zone, _ := time.LoadLocation("America/New_York")
	before := time.Date(2026, 3, 7, 9, 0, 0, 0, zone)
	repeat := dailyRecord{Kind: "event", Start: before.UnixMilli(), End: before.Add(time.Hour).UnixMilli(), Zone: zone.String(), Repeat: "daily", Reminder: 10}
	next := dailyNext(repeat, before)
	if !next.Equal(time.Date(2026, 3, 8, 8, 50, 0, 0, zone)) {
		t.Fatal(next)
	}
	repeat.Done = true
	if !dailyNext(repeat, before).IsZero() {
		t.Fatal("completed reminder")
	}
	if (preferences{DefaultApp: "mind"}).dailyView(true).DefaultApp != "daily" || (preferences{DefaultApp: "daily"}).dailyView(false).DefaultApp != "health" {
		t.Fatal("client alias")
	}
}
func TestDailyPrivacyAndRetries(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	now := time.Now().UTC()
	do := func(user, op string, data any, status int) fields {
		t.Helper()
		b, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+op, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %.130s", op, status, w.Code, w.Body.String())
		}
		var response fields
		_ = json.Unmarshal(w.Body.Bytes(), &response)
		return response
	}
	board := dailyInput{Day: now.Format(time.DateOnly), Days: 7, Zone: "UTC"}
	sync := func(member string, status int, v ...dailyChange) {
		b := board
		b.Changes = v
		do(member, "daily/sync", b, status)
	}
	old := healthEntry{Name: "Glass", Type: "water", At: now, End: now, Value: 230, Source: "manual", Zone: "UTC", External: "daily-migration-check"}
	do("two", "health/save", fields{"entry": old}, 200)
	rec := dailyRecord{Title: "Sensitive event", Kind: "event", Source: "manual", Start: now.Add(15 * time.Minute).UnixMilli(), End: now.Add(time.Hour).UnixMilli(), Zone: "UTC", Reminder: 10}
	m := dailyChange{Token: "test-retry-1", Entry: rec}
	sync("two", 200, m)
	sync("two", 200, m)
	result := do("two", "daily/board", board, 200)
	if len(result["items"].([]any)) != 1 || len(result["body"].(map[string]any)["entries"].([]any)) != 1 {
		t.Fatal("legacy data or replay")
	}
	if result["grants"].(fields)["health"].(fields)["widgetAllowed"] != true {
		t.Fatal("missing unprotected Body permission")
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','health','fixture')"); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) SELECT digest,member,'health',now()+interval '10 minutes' FROM sessions WHERE member='two'"); e != nil {
		t.Fatal(e)
	}
	unlocked := do("two", "daily/board", board, 200)
	if unlocked["body"] == nil || unlocked["grants"].(fields)["health"].(fields)["widgetAllowed"] != false {
		t.Fatal("temporary unlock exposed widget data")
	}
	if _, e := db.Exec("DELETE FROM lifeos_app_grant WHERE member='two' AND app='health'; DELETE FROM lifeos_app_lock WHERE member='two' AND app='health'"); e != nil {
		t.Fatal(e)
	}
	if _, ok := result["journal"]; ok {
		t.Fatal("journal leaked")
	}
	if len(do("one", "daily/board", board, 200)["items"].([]any)) != 0 {
		t.Fatal("private event visible to other member")
	}
	rec.Shared = true
	rec.Source = "Android calendar"
	sync("two", 400, dailyChange{Token: "test-import-private", Entry: rec})
	rec.Source = "manual"
	rec.Title = "Shared"
	sync("two", 200, dailyChange{Token: "test-shared", Entry: rec})
	shared := do("one", "daily/board", board, 200)["items"].([]any)
	if len(shared) != 1 {
		t.Fatal("missing shared event")
	}
	id := shared[0].(map[string]any)["id"].(string)
	sync("one", 404, dailyChange{Token: "test-cross-delete", Remove: true, ID: id, Version: 1})
	rec.Kind = "sleep"
	sync("two", 400, dailyChange{Token: "test-share-sleep", Entry: rec})
	rec.Shared = false
	sync("two", 200, dailyChange{Token: "test-sleep", Entry: rec, External: "test/read/sleep"})
	if _, e := db.Exec("INSERT INTO lifeos_app_policy(app,member,enabled) SELECT 'health',owner,false FROM lifeos_item WHERE app='daily' AND id=$1 ON CONFLICT(app,member) DO UPDATE SET enabled=false", id); e != nil {
		t.Fatal(e)
	}
	locked := do("two", "daily/board", board, 200)
	if locked["grants"].(fields)["health"].(fields)["widgetAllowed"] != false || locked["body"] != nil || len(locked["items"].([]any)) != 2 {
		t.Fatal("health access bypassed")
	}
	sync("two", 403, dailyChange{Token: "test-no-access", Entry: rec})
	if _, e := db.Exec("DELETE FROM lifeos_app_policy WHERE app='health' AND member=(SELECT owner FROM lifeos_item WHERE app='daily' AND id=$1)", id); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if ok, e := s.dailyDue(context.Background(), now.Add(time.Minute*6)); e != nil || !ok {
			t.Fatal("due", ok, e)
		}
	}
	var n int
	if e := db.QueryRow("SELECT count(*) FROM lifeos_notice WHERE app='daily'").Scan(&n); e != nil || n != 1 {
		t.Fatal("reminder consolidation", e, n)
	}
	board.Confirm = true
	do("two", "daily/purge", board, 200)
	sync("two", 200, m)
	fresh := do("two", "daily/board", board, 200)
	if len(fresh["items"].([]any)) != 0 || len(fresh["body"].(map[string]any)["entries"].([]any)) != 1 {
		t.Fatal("purge or stale retry affected old data")
	}
}
