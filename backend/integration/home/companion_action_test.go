package home

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	worklabmodel "lifeos/backend/worklab/model"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCompanionCaptureCurrentAndPrevious(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	h := backend.Handler(&s)
	call := func(auth, path string, body platform.Fields, want int) platform.Fields {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/daily/"+path, bytes.NewReader(b))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		if path == "device-import" {
			r.Header.Set("Origin", dailymodel.DailyExtensionOrigin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d instead of %d: %s", path, w.Code, want, w.Body.String())
		}
		var v platform.Fields
		if want == 200 {
			if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	const auth = "Bearer one"
	const id = "14db05c1-e8e7-4a0b-b74d-f369db1740e1"
	enroll := platform.Fields{"device": id}
	old := call(auth, "browser-connect", enroll, 200)
	oldAuth := "Device " + old["ticket"].(string)
	ask := platform.Fields{"dashboard": platform.Fields{"ticket": old["ticket"]}}
	call(oldAuth, "device-import", ask, 403)
	ref := platform.Fields{"kind": "Card", "title": "Original question", "text": "Answer", "member": "one", "url": "https://example.org/article", "key": "14db05c2-e8e7-4a0b-b74d-f369db1740e1"}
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
	call(oldAuth, "device-import", platform.Fields{}, 401)
	current := "Device " + active["ticket"].(string)
	call(current, "device-import", platform.Fields{"dashboard": platform.Fields{"ticket": active["clockTicket"]}}, 403)
	event := platform.Fields{"kind": "Event", "member": "one", "device": id, "key": "14db05c3-e8e7-4a0b-b74d-f369db1740e1", "title": "Meet mentor", "url": "https://example.org/meeting", "zone": "UTC", "start": time.Now().Add(time.Hour).UnixMilli(), "end": time.Now().Add(2 * time.Hour).UnixMilli()}
	call(auth, "browser-action", event, 200)
	call(auth, "browser-action", event, 200)
	ask["dashboard"] = platform.Fields{"ticket": active["dashboardTicket"]}
	snapshot := call(current, "device-import", ask, 200)
	agenda := snapshot["agenda"].([]any)
	if len(agenda) != 1 || len(agenda[0].(platform.Fields)) != 2 {
		t.Fatal("agenda scope", agenda)
	}
	task := platform.Fields{"kind": "Project", "member": "one", "device": id, "key": "14db05c4-e8e7-4a0b-b74d-f369db1740e1", "title": "Project task", "url": "https://example.org/task", "due": time.Now().Format(time.DateOnly)}
	call(auth, "browser-action", task, 200)
	if call(auth, "browser-action", task, 200)["duplicate"] != true {
		t.Fatal("task replay")
	}
	task["kind"] = "Assignment"
	task["assignment"] = worklabmodel.CareerLessons()[0].ID
	call(auth, "browser-action", task, 200)
	task["device"] = "other"
	call(auth, "browser-action", task, 403)
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','learning','fixture')"); err != nil {
		t.Fatal(err)
	}
	call(auth, "browser-action", ref, 423)
	call(current, "device-import", platform.Fields{"dashboard": platform.Fields{"ticket": active["dashboardTicket"], "disconnect": true}}, 200)
	call(current, "device-import", ask, 403)
	call(current, "device-import", platform.Fields{"revoke": true}, 200)
	call(current, "device-import", platform.Fields{}, 401)
	call(auth, "browser-action", event, 403)
}
