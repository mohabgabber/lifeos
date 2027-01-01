package finance

import (
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLifeOSScopedAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	const password = "an-isolated-test-secret"
	if _, err := db.Exec("UPDATE members SET hash=$1 WHERE id='one'", s.Hash(password, platform.RandomID())); err != nil {
		t.Fatal(err)
	}
	call := func(actor, method, path string, body any, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(string(data)))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Idempotency-Key", platform.RandomID())
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: want %d got %d %.100s", path, status, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	one := func(path string) map[string]any { return call("one", "GET", path, nil, 200) }
	start := one("state")
	cursor := start["sync"].(map[string]any)["cursor"].(string)
	if one("state?cursor=" + cursor)["unchanged"] != true {
		t.Fatal("unchanged projection was not reusable")
	}
	if call("two", "GET", "state?cursor="+cursor, nil, 200)["unchanged"] != nil {
		t.Fatal("different session reused cursor")
	}
	pin := map[string]string{"currentPassword": password, "pin": "539016", "confirmation": "539016"}
	call("one", "POST", "v1/security/pin", pin, 200)
	one("state")
	call("one", "POST", "v1/security/lock", map[string]any{}, 200)
	for _, path := range []string{"state", "export", "v1/finance/valuation", "v1/finance/watchlists", "v1/finance/transactions", "v1/finance/alerts"} {
		call("one", "GET", path, nil, 423)
	}
	if call("one", "POST", "v1/finance/access", platform.Fields{}, 200)["locked"] != true {
		t.Fatal("package importer missed Finance PIN")
	}
	call("one", "POST", "v1/finance/templates", platform.Fields{}, 423)
	call("one", "POST", "v1/finance/package", platform.Fields{}, 423)
	if one("v1/security")["locked"] != true {
		t.Fatal("missing lock")
	}
	call("one", "POST", "v1/security/unlock", map[string]string{"pin": "111111"}, 400)
	call("one", "POST", "v1/security/unlock", map[string]string{"pin": pin["pin"]}, 200)
	one("state")
	template := map[string]any{"archive": integrationfixtures.FinanceTestTemplate(t)}
	if call("one", "POST", "v1/finance/package", template, 200)["added"] != float64(1) {
		t.Fatal("template not saved")
	}
	if call("one", "POST", "v1/finance/package", template, 200)["duplicate"] != true {
		t.Fatal("duplicate template accepted")
	}
	rows := call("one", "POST", "v1/finance/templates", platform.Fields{}, 200)["items"].([]any)
	if len(rows) != 1 || len(call("two", "POST", "v1/finance/templates", platform.Fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("template privacy")
	}
	call("one", "POST", "v1/finance/templates", platform.Fields{"remove": rows[0].(map[string]any)["id"]}, 200)
	grant := map[string]any{"financeEnabled": false, "quotaMB": 5, "currentPassword": password, "version": 0, "role": "restricted"}
	call("one", "PUT", "v1/household/members/two", grant, 200)
	call("two", "GET", "state", nil, 403)
	call("two", "GET", "v1/security", nil, 200)
	call("one", "PUT", "v1/household/members/two", grant, 409)
	grant["financeEnabled"], grant["version"] = true, 1
	call("one", "PUT", "v1/household/members/two", grant, 200)
	call("two", "POST", "records", map[string]string{"kind": "account", "name": "Private only", "amount": "5", "subtype": "bank", "visibility": "household"}, 403)
	if len(one("v1/household")["audit"].([]any)) < 2 {
		t.Fatal("access changes missing from audit")
	}
	metal := call("one", "POST", "records", map[string]string{"kind": "gold", "name": "Gold", "weight": "2", "weightUnit": "g", "price": "100", "date": "2026-01-01", "purity": "21K", "metalPriceType": "manual", "resaleDeduction": "3", "visibility": "household"}, 200)
	path := "v1/finance/holdings/" + metal["id"].(string) + "/prices"
	call("one", "POST", path, map[string]string{"price": "150", "reason": "Private adjustment", "expiresAt": time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}, 200)
	shared := call("two", "GET", "state", nil, 200)
	if shared["netWorth"] != "297.00" || strings.Contains(string(integrationfixtures.MustEncodeSnapshot(t, shared)), "Private adjustment") {
		t.Fatal("shared price mismatch")
	}
	call("two", "GET", path, nil, 404)
	call("one", "POST", path, map[string]string{"price": "", "reason": "Use original quote"}, 200)
	if one("state")["netWorth"] != "197.00" {
		t.Fatal("override did not end")
	}
	call("one", "PUT", "v1/finance/alerts/US-AAPL", map[string]any{"direction": "above", "threshold": "95.00", "enabled": true}, 200)
	if len(one("v1/finance/alerts")["items"].([]any)) != 1 || len(call("two", "GET", "v1/finance/alerts", nil, 200)["items"].([]any)) != 0 {
		t.Fatal("alert ownership")
	}
}
