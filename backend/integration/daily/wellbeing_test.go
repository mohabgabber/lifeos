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

func TestPrivateRouteAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	h := backend.Handler(&s)
	do := func(auth, path string, data platform.Fields, status int) platform.Fields {
		t.Helper()
		raw, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/api/v1/daily/"+path, bytes.NewReader(raw))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("expected %d, got %d for %s", status, w.Code, path)
		}
		var out platform.Fields
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	const owner = "Bearer one"
	grant := do(owner, "journey", platform.Fields{"op": "grant"}, 200)
	ticket := "Route " + grant["ticket"].(string)
	start := time.Now().UTC().Add(-500 * 24 * time.Hour).Truncate(24 * time.Hour).UnixMilli()
	data := platform.Fields{"points": []dailymodel.RoutePoint{{At: start + dailymodel.RouteDay - 10, Lat: 31.123456}, {At: start + dailymodel.RouteDay + 10, Lat: 31.234567}}}
	do(ticket, "route-import", data, 200)
	do(ticket, "route-import", data, 200)
	day := platform.Fields{"op": "read", "start": start + 123, "end": start + dailymodel.RouteDay + 123}
	if len(do(owner, "journey", day, 200)["points"].([]any)) != 2 {
		t.Fatal("missing points crossing UTC midnight")
	}
	if len(do("Bearer two", "journey", day, 200)["points"].([]any)) != 0 {
		t.Fatal("other user saw coordinates")
	}
	for i := 2; i < 33; i++ {
		do(ticket, "route-import", platform.Fields{"points": []dailymodel.RoutePoint{{At: start + int64(i)*dailymodel.RouteDay + 1, Lat: 1}}}, 200)
	}
	view := platform.Fields{"op": "history"}
	page := do(owner, "journey", view, 200)
	pts := page["points"].([]any)
	if len(pts) != 31 || pts[0].(map[string]any)["at"].(float64) != float64(start+2*dailymodel.RouteDay+1) {
		t.Fatal("bad first page")
	}
	if len(do("Bearer two", "journey", view, 200)["points"].([]any)) != 0 {
		t.Fatal("other user saw route history")
	}
	view["end"] = page["next"]
	tail := do(owner, "journey", view, 200)
	if len(tail["points"].([]any)) != 2 || tail["next"] != float64(0) {
		t.Fatal("route cursor skipped or repeated points")
	}
	do(ticket, "journey", view, 401)
	do(ticket, "journey", day, 401)
	do(owner, "journey", platform.Fields{"op": "clear"}, 200)
	do(ticket, "route-import", data, 401)
	if do(owner, "journey", platform.Fields{"op": "grant"}, 200)["paused"] != true {
		t.Fatal("cleared locations must not return from background")
	}
	if len(do(owner, "journey", day, 200)["points"].([]any)) != 0 {
		t.Fatal("deleted route")
	}
}
