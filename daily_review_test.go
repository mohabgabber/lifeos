package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPauseAcademy(t *testing.T) {

	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	do := func(user, path string, body any, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		route := "/api/v1/learning/" + path
		if path == "limits" {
			route = "/api/v1/daily/limits"
		}
		r := httptest.NewRequest("POST", route, bytes.NewReader(raw))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d", path, status, w.Code)
		}
		var data fields
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}

	c := sampleCourse(t)
	id := do("one", "save", fields{"course": c}, 200)["id"]

	do("one", "progress", fields{"action": "complete", "lesson": "edges", "id": id}, 200)
	do("one", "progress", fields{"action": "complete", "lesson": "tiles", "version": 1, "id": id}, 200)
	g := limitGroup{ID: "pause-academy-123", Name: "Social", Daily: 30, Zone: "UTC", WeekStart: 1, Targets: []string{"test.app"}, Intervention: "Academy"}
	ask := fields{"group": g.ID, "review": fields{}}
	if do("one", "limits", ask, 200)["available"] != false {
		t.Fatal("no rule should not grant review")
	}
	for _, user := range []string{"one", "two"} {
		do(user, "limits", fields{"rules": []limitGroup{g}}, 200)
	}
	if do("two", "limits", ask, 200)["available"] != false {
		t.Fatal("other member accessed card")
	}
	card := do("one", "limits", ask, 200)
	if card["available"] != true || card["front"] == nil || card["back"] == nil || len(card) != 4 {
		t.Fatal(card)
	}
	grade := fields{"group": g.ID, "review": fields{"grade": "Good", "key": card["key"]}}
	if do("one", "limits", grade, 200)["saved"] != true {
		t.Fatal("grade not saved")
	}
	if do("one", "limits", grade, 200)["saved"] == true {
		t.Fatal("same grade accepted twice")
	}
	do("one", "limits", fields{"group": g.ID, "review": fields{"grade": "Resume", "key": card["key"]}}, 403)
}
