package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCompanionRemoveReference(t *testing.T) {
	p := newCareerProfile()
	p.Version = 2
	p.References = []browserReference{{ID: "first"}, {ID: "second"}}
	edit := careerInput{ID: "first", Version: 1, Key: "remove-reference"}
	if p.configure(edit) == nil || len(p.References) != 2 {
		t.Fatal("stale assignment edit")
	}
	edit.Version = 2
	if err := p.configure(edit); err != nil || len(p.References) != 1 || p.References[0].ID != "second" {
		t.Fatal("removed wrong reference", err)
	}
	if p.configure(edit) == nil {
		t.Fatal("removed a different reference")
	}
}

func TestCompanionBrowserMix(t *testing.T) {
	m := browserMix{Categories: map[string]float64{"Learning": 10}, Labels: map[string]float64{"Distracting": 2}, Hours: map[string]float64{"23": 2}, Switches: 2, Sustained: 10}
	if !m.valid(10) || m.valid(9.999) {
		t.Fatal("activity totals")
	}
	m.Categories["page?secret"] = 0
	if m.valid(10) {
		t.Fatal("private key accepted")
	}
	delete(m.Categories, "page?secret")
	m.Hours["23"] = 3
	if m.valid(10) {
		t.Fatal("hours exceed labeled time")
	}
}
func TestCompanionCaptureCurrentAndPrevious(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	h := s.handler()
	call := func(auth, path string, body fields, want int) fields {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/daily/"+path, bytes.NewReader(b))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		if path == "device-import" {
			r.Header.Set("Origin", dailyExtensionOrigin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d instead of %d: %s", path, w.Code, want, w.Body.String())
		}
		var v fields
		if want == 200 {
			if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	const auth = "Bearer one"
	const id = "14db05c1-e8e7-4a0b-b74d-f369db1740e1"
	enroll := fields{"device": id}
	old := call(auth, "browser-connect", enroll, 200)
	oldAuth := "Device " + old["ticket"].(string)
	ask := fields{"dashboard": fields{"ticket": old["ticket"]}}
	call(oldAuth, "device-import", ask, 403)
	ref := fields{"kind": "Card", "title": "Original question", "text": "Answer", "member": "one", "url": "https://example.org/article", "key": "14db05c2-e8e7-4a0b-b74d-f369db1740e1"}
	call(auth, "browser-action", ref, 200)
	if call(auth, "browser-action", ref, 200)["duplicate"] != true {
		t.Fatal("lost acknowledgement duplicated the card")
	}
	ref["text"] = "Changed"
	call(auth, "browser-action", ref, 409)
	call("Bearer two", "browser-action", ref, 403)
	enroll["dashboard"] = true
	enroll["clock"] = true
	active := call(auth, "browser-connect", enroll, 200)
	call(oldAuth, "device-import", fields{}, 401)
	current := "Device " + active["ticket"].(string)
	call(current, "device-import", fields{"dashboard": fields{"ticket": active["clockTicket"]}}, 403)
	event := fields{"kind": "Event", "member": "one", "device": id, "key": "14db05c3-e8e7-4a0b-b74d-f369db1740e1", "title": "Meet mentor", "url": "https://example.org/meeting", "zone": "UTC", "start": time.Now().Add(time.Hour).UnixMilli(), "end": time.Now().Add(2 * time.Hour).UnixMilli()}
	call(auth, "browser-action", event, 200)
	call(auth, "browser-action", event, 200)
	ask["dashboard"] = fields{"ticket": active["dashboardTicket"]}
	snapshot := call(current, "device-import", ask, 200)
	agenda := snapshot["agenda"].([]any)
	if len(agenda) != 1 || len(agenda[0].(fields)) != 2 {
		t.Fatal("agenda scope", agenda)
	}
	task := fields{"kind": "Project", "member": "one", "device": id, "key": "14db05c4-e8e7-4a0b-b74d-f369db1740e1", "title": "Project task", "url": "https://example.org/task", "due": time.Now().Format(time.DateOnly)}
	call(auth, "browser-action", task, 200)
	if call(auth, "browser-action", task, 200)["duplicate"] != true {
		t.Fatal("task replay")
	}
	task["kind"] = "Assignment"
	task["assignment"] = careerLessons()[0].ID
	call(auth, "browser-action", task, 200)
	task["device"] = "other"
	call(auth, "browser-action", task, 403)
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','learning','fixture')"); err != nil {
		t.Fatal(err)
	}
	call(auth, "browser-action", ref, 423)
	call(current, "device-import", fields{"dashboard": fields{"ticket": active["dashboardTicket"], "disconnect": true}}, 200)
	call(current, "device-import", ask, 403)
	call(current, "device-import", fields{"revoke": true}, 200)
	call(current, "device-import", fields{}, 401)
	call(auth, "browser-action", event, 403)
}
