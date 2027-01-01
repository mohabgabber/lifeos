package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestDeviceBackgroundImports(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	do := func(auth, route string, body any, status int) fields {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+route, bytes.NewReader(raw))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s HTTP %d, expected %d", route, w.Code, status)
		}
		var data fields
		if e := json.Unmarshal(w.Body.Bytes(), &data); e != nil {
			t.Fatal(e)
		}
		return data
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	issue := func(sources ...string) string {
		result := do("Bearer two", "daily/device", deviceSelection{sources}, 200)
		return result["ticket"].(string)
	}
	send := func(ticket string, status int, samples ...deviceSample) {
		result := do("Device "+ticket, "daily/device-import", fields{"samples": samples}, status)
		if status == 200 && len(result) > 1 {
			t.Fatal("write-only token returned information")
		}
	}
	end := time.Now().UTC().Add(-5 * time.Minute)
	rest := deviceSample{"sleep/gms/fixture", dailyRecord{Title: "Sleep", Kind: "sleep", Start: end.Add(-7 * time.Hour).UnixMilli(), End: end.UnixMilli(), Source: "Sleep API", Confidence: "high estimate", Zone: "UTC"}}
	token := issue("sleep")
	do("Bearer "+token, "daily/board", fields{}, 401)
	do("Bearer two", "daily/device-import", fields{}, 401)
	send(token, 200, rest)
	send(token, 200, rest)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM lifeos_item WHERE app='daily' AND owner='two' AND kind='sleep' AND audience='private' AND revision=1").Scan(&n); err != nil || n != 1 {
		t.Fatalf("sleep retry %d %v", n, err)
	}
	badSample := rest
	badSample.Entry.Kind = "routine"
	send(token, 403, badSample)
	badSample = rest
	badSample.Entry.Shared = true
	send(token, 403, badSample)
	badSample = rest
	badSample.Entry.Options = map[string]string{"corrected": "yes"}
	send(token, 403, badSample)
	wearable := deviceSample{"connect/sleep/fixture", rest.Entry}
	wearable.Entry.Source = "Health Connect"
	wearable.Entry.Confidence = "manual entry"
	if wearable.Entry.recentWake(time.Now()) {
		t.Fatal("manual sleep started a routine")
	}
	wearable.Entry.Confidence = ""
	wearable.Entry.Values = map[string]float64{"Deep": 37}
	send(token, 403, wearable)
	other := issue("rest", "phone", "movement", "vitals", "training", "usage", "calendar", "fallback")
	send(token, 401, rest)
	day := end.Truncate(24 * time.Hour)
	phone := deviceSample{"steps/" + day.Format(time.DateOnly) + "/UTC", dailyRecord{Title: "Steps", Kind: "measurement", Category: "steps", Source: "Phone sensor", Zone: "UTC", Value: 520, Start: day.UnixMilli(), End: day.AddDate(0, 0, 1).UnixMilli()}}
	send(other, 200, wearable, phone)
	phone.Entry.Value = 560
	send(other, 200, phone)
	phone.Entry.Value = 100
	send(other, 200, phone)
	if err := db.QueryRow("SELECT count(*) FROM lifeos_item WHERE app='health' AND owner='two' AND kind='entry' AND revision=2").Scan(&n); err != nil || n != 1 {
		t.Fatalf("step regression %d %v", n, err)
	}
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','health','fixture')")
	exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) SELECT digest,member,'health',now()+interval '10 minutes' FROM sessions WHERE member='two'")
	send(other, 403, wearable)
	do("Bearer two", "daily/device", deviceSelection{[]string{"rest"}}, 403)
	exec("DELETE FROM lifeos_app_lock WHERE member='two'")
	do("Bearer two", "daily/device", deviceSelection{}, 200)
	send(other, 401, wearable)
	const profile = "09afb1e3-33f4-40d1-8d8a-ef07f590e643"
	do("Bearer two", "daily/browser-connect", fields{"device": profile, "member": "one"}, 403)
	joined := do("Bearer two", "daily/browser-connect", fields{"device": profile}, 200)
	if joined["member"] != "two" || len(joined["ticket"].(string)) != 43 {
		t.Fatal("bad browser enrollment")
	}
	do("Device "+joined["ticket"].(string), "daily/device-import", fields{"samples": []deviceSample{}}, 200)
	grant := fields{"sources": []string{"browser"}, "browserMember": "one", "browserDevice": profile}
	do("Bearer two", "daily/device", grant, 403)
	grant["browserMember"] = "two"
	browser := do("Bearer two", "daily/device", grant, 200)["ticket"].(string)
	send(browser, 403, phone)
	send(browser, 403, rest)
	start := day.AddDate(0, 0, -1)
	sample := deviceSample{"chrome/" + profile + "/" + strconv.FormatInt(start.UnixMilli(), 10), dailyRecord{
		Kind: "browser", Source: "Chrome", Title: "Browsing time", Zone: "UTC", Start: start.UnixMilli(),
		End: start.Add(time.Hour).UnixMilli(), Values: map[string]float64{"site:example.org": 4},
	}}
	wrong := sample
	wrong.External = "chrome/another/profile"
	send(browser, 403, wrong)
	send(browser, 200, sample)
	send(browser, 200, sample)
	if err := db.QueryRow("SELECT count(*) FROM lifeos_item WHERE app='daily' AND owner='two' AND kind='browser' AND audience='private' AND revision=1").Scan(&n); err != nil || n != 1 {
		t.Fatalf("one private browser day expected, got %d %v", n, err)
	}
	do("Device "+browser, "daily/device-import", fields{"revoke": true}, 200)
	send(browser, 401, sample)
	last := issue("sleep")
	exec("DELETE FROM sessions WHERE member='two'")
	send(last, 401, rest)
}

func TestDailyExtensionOriginScope(t *testing.T) {
	for _, tc := range []struct {
		method, path, origin, auth, cookie string
		ok                                 bool
	}{
		{"POST", "/api/v1/daily/device-import", dailyExtensionOrigin, "Device fixture", "", true},
		{"POST", "/api/v1/daily/device-import", dailyExtensionOrigin, "Device fixture", "token=private", false},
		{"POST", "/api/v1/daily/device-import", dailyExtensionOrigin, "Bearer fixture", "", false},
		{"POST", "/api/v1/daily/device-import", "https://example.org", "Device fixture", "", false},
		{"POST", "/api/v1/daily/board", dailyExtensionOrigin, "Device fixture", "", false},
		{"GET", "/api/v1/daily/device-import", dailyExtensionOrigin, "Device fixture", "", false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("Cookie", tc.cookie)
		if dailyExtensionRequest(r) != tc.ok {
			t.Fatal(tc)
		}
	}
}
