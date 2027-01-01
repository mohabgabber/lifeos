package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPrivacyCategoriesAndSize(t *testing.T) {
	for _, id := range []string{"", "finance", "cinema", "private", "security", "../diary", "Diary"} {
		if app, _ := privacyScope(id); app != "" {
			t.Fatal("unexpected scope", id)
		}
	}
	for _, id := range []string{"diary", "writing", "routes", "browser", "planning", "time", "wellbeing", "reflections", "health", "goals", "photos", "mind", "profile", "coaching"} {
		app, kinds := privacyScope(id)
		if app == "" || len(kinds) == 0 {
			t.Fatal("missing scope", id)
		}
		for _, kind := range kinds {
			if app == "daily" && dailyScope(kind) != dailyScope(kinds[0]) {
				t.Fatal("mixed permissions", id)
			}
		}
	}
	// Exercise the former 48 MiB boundary without retaining the archive in RAM.
	z := privacyArchive{zip.NewWriter(io.Discard)}
	chunk := make([]byte, 1<<20)
	for n := 0; n < 50; n++ {
		if err := z.add(fmt.Sprintf("%d.jpg", n), chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.zip.Close(); err != nil {
		t.Fatal(err)
	}

}

func TestPersonalExportBoundary(t *testing.T) {
	s, call := diaryFixture(t)
	pass := "fixture-current-password"
	if _, err := s.db.Exec("UPDATE members SET hash=$1 WHERE id='two'", s.hash(pass, randomID())); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"one", "two"} {
		call(member, "diary/save", fields{"at": 1746129600000, "day": "2025-05-01", "text": "private-" + member}, 200)
	}
	body := fields{"scope": "diary", "currentPassword": pass}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/v1/privacy/export", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer two")
	req.Header.Set("X-Ledger", "1")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	files, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if e != nil || len(files.File) != 2 {
		t.Fatal(e)
	}
	src, e := files.File[0].Open()
	if e != nil {
		t.Fatal(e)
	}
	defer src.Close()
	data, e := io.ReadAll(src)
	if e != nil || !bytes.Contains(data, []byte("private-two")) || bytes.Contains(data, []byte("private-one")) {
		t.Fatal("incorrect export scope")
	}
	call("two", "privacy/delete", body, 400)
	body["confirmation"] = "DELETE diary"
	call("two", "privacy/delete", body, 200)
	for member, want := range map[string]int{"one": 1, "two": 0} {
		page := call(member, "diary/list", fields{}, 200)
		if len(page["items"].([]any)) != want {
			t.Fatal("wrong deletion scope")
		}
	}
}

func TestPrivacyDeletionStopsOfflineReplays(t *testing.T) {
	s, call := diaryFixture(t)
	pass := "fixture-current-password"
	if _, err := s.db.Exec("UPDATE members SET hash=$1 WHERE id='two'", s.hash(pass, randomID())); err != nil {
		t.Fatal(err)
	}
	erase := func(scope string) {
		call("two", "privacy/delete", fields{"scope": scope, "confirmation": "DELETE " + scope, "currentPassword": pass}, 200)
	}
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	draft := fields{"draft": "original-draft-123", "day": day.Format(time.DateOnly), "at": day.UnixMilli(), "text": "My day"}
	call("two", "diary/save", draft, 200)
	erase("diary")
	call("two", "diary/save", draft, 409)
	draft["draft"] = "new-draft-123"
	call("two", "diary/save", draft, 200)
	v := healthEntry{Name: "Glass", Type: "water", At: day, End: day, Value: 230, Source: "manual", Zone: "UTC", External: "daily-water-log-123"}
	call("two", "health/save", fields{"entry": v}, 200)
	erase("health")
	call("two", "health/save", fields{"entry": v}, 409)
	v.External = "daily-water-log-456"
	call("two", "health/save", fields{"entry": v}, 200)
	// Background sync uses a new token when a cumulative summary changes.
	send := func(minutes int) {
		raw := dailyRecord{Kind: "browser", Title: "Browsing time", Source: "Chrome", Start: day.UnixMilli(), End: day.Add(time.Duration(minutes) * time.Minute).UnixMilli(), Zone: "UTC", Values: map[string]float64{"site:example.org": float64(minutes)}}
		changes := []dailyChange{{Token: randomID(), Entry: raw, External: "chrome/test-install/one-day"}}
		call("two", "daily/sync", fields{"day": day.Format(time.DateOnly), "zone": "UTC", "days": 1, "browserMember": "two", "changes": changes}, 200)
	}
	send(14)
	erase("browser")
	send(17)
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM lifeos_item WHERE app='daily' AND owner='two' AND kind='browser'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestPrivacyRoutesAndPermissionBoundaries(t *testing.T) {
	s, call := diaryFixture(t)
	pass := "fixture-current-password"
	if _, err := s.db.Exec("UPDATE members SET hash=$1 WHERE id='two'", s.hash(pass, randomID())); err != nil {
		t.Fatal(err)
	}
	point := routePoint{At: time.Now().Add(-time.Hour).UnixMilli(), Lat: 1, Lon: 2}
	call("two", "daily/journey", fields{"op": "save-place", "place": fields{"name": "House", "lat": 1, "lon": 2}}, 200)
	importRoute := func() {
		grant := call("two", "daily/journey", fields{"op": "grant", "resume": true}, 200)
		raw, _ := json.Marshal(fields{"points": []routePoint{point}})
		req := httptest.NewRequest("POST", "/api/v1/daily/route-import", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Route "+grant["ticket"].(string))
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	importRoute()
	raw, _ := json.Marshal(fields{"scope": "routes", "currentPassword": pass})
	req := httptest.NewRequest("POST", "/api/v1/privacy/export", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer two")
	req.Header.Set("X-Ledger", "1")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	files, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(files.File) != 3 || files.File[0].Name != "routes/places.json" {
		t.Fatal("route ZIP", w.Code, err)
	}
	call("two", "privacy/delete", fields{"scope": "routes", "confirmation": "DELETE routes", "currentPassword": pass}, 200)
	if call("two", "daily/journey", fields{"op": "grant"}, 200)["paused"] != true {
		t.Fatal("background resumed unexpectedly")
	}
	importRoute()
	page := call("two", "daily/journey", fields{"op": "history"}, 200)
	if len(page["points"].([]any)) != 0 || len(page["places"].([]any)) != 0 {
		t.Fatal("resurrected history")
	}
	if _, err = s.db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','health','test')"); err != nil {
		t.Fatal(err)
	}
	config := call("two", "privacy/providers", fields{}, 200)
	if config["health"] != nil || config["photos"] != nil || config["daily"] == nil || len(config) > 3 {
		t.Fatal("provider status disclosed locked settings", config)
	}
	for _, scope := range []string{"wellbeing", "photos", "health", "goals", "profile"} {
		call("two", "privacy/delete", fields{"scope": scope, "confirmation": "DELETE " + scope, "currentPassword": pass}, 423)
		call("two", "privacy/export", fields{"scope": scope, "currentPassword": pass}, 423)
	}
}
