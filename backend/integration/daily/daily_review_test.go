package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPauseAcademy(t *testing.T) {

	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	do := func(user, path string, body any, status int) platform.Fields {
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
		var data platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}

	c := integrationfixtures.SampleCourse(t)
	id := do("one", "save", platform.Fields{"course": c}, 200)["id"]

	do("one", "progress", platform.Fields{"action": "complete", "lesson": "edges", "id": id}, 200)
	do("one", "progress", platform.Fields{"action": "complete", "lesson": "tiles", "version": 1, "id": id}, 200)
	g := dailymodel.LimitGroup{ID: "pause-academy-123", Name: "Social", Daily: 30, Zone: "UTC", WeekStart: 1, Targets: []string{"test.app"}, Intervention: "Academy"}
	ask := platform.Fields{"group": g.ID, "review": platform.Fields{}}
	if do("one", "limits", ask, 200)["available"] != false {
		t.Fatal("no rule should not grant review")
	}
	for _, user := range []string{"one", "two"} {
		do(user, "limits", platform.Fields{"rules": []dailymodel.LimitGroup{g}}, 200)
	}
	if do("two", "limits", ask, 200)["available"] != false {
		t.Fatal("other member accessed card")
	}
	card := do("one", "limits", ask, 200)
	if card["available"] != true || card["front"] == nil || card["back"] == nil || len(card) != 4 {
		t.Fatal(card)
	}
	grade := platform.Fields{"group": g.ID, "review": platform.Fields{"grade": "Good", "key": card["key"]}}
	if do("one", "limits", grade, 200)["saved"] != true {
		t.Fatal("grade not saved")
	}
	if do("one", "limits", grade, 200)["saved"] == true {
		t.Fatal("same grade accepted twice")
	}
	do("one", "limits", platform.Fields{"group": g.ID, "review": platform.Fields{"grade": "Resume", "key": card["key"]}}, 403)
}
