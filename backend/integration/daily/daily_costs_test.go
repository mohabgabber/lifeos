package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailypkg "lifeos/backend/daily"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDailyRecipePurchases(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO entries(id,owner,body) VALUES
 ('first','two','{"id":"first","name":"Apples","category":"Groceries","date":"2026-01-03","kind":"expense","currency":"EGP","amount":"50.25","note":"secret text"}'),
 ('second','two','{"id":"second","name":"Honey","category":"Food","date":"2026-01-04","kind":"expense","currency":"USD","amount":"6.00"}'),
 ('other','one','{"id":"other","name":"Other","category":"Food","date":"2026-01-04","kind":"expense","currency":"USD","amount":"30.00"}'),
 ('different','two','{"id":"different","name":"Weekend market","category":"Personal","date":"2026-01-04","kind":"expense","currency":"EGP","amount":"19"}'),
 ('notexpense','two','{"id":"notexpense","name":"Income","date":"2026-01-04","kind":"income","currency":"EGP","amount":"50"}')`)
	call := func(member string, op string, body any, status int) platform.Fields {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/daily/"+op, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+member)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d %.110s", op, status, w.Code, w.Body.String())
		}
		var out platform.Fields
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	in := dailymodel.PantryRequest{Servings: 3}
	if len(call("two", "purchases", dailymodel.PantryRequest{Servings: 1, Search: "Weekend market"}, 200)["choices"].([]any)) != 1 {
		t.Fatal("custom category search")
	}
	data := call("two", "purchases", in, 200)
	choices := data["choices"].([]any)
	if len(choices) != 2 {
		t.Fatal("scope", len(choices))
	}
	for _, ch := range choices {
		p := ch.(platform.Fields)
		if p["note"] != nil || p["id"] != nil || p["accountId"] != nil {
			t.Fatal("unneeded detail")
		}
		in.Links = append(in.Links, dailymodel.RecipeLink{Ref: p["ref"].(string), Percent: 50})
	}
	data = call("two", "purchases", in, 200)
	totals := data["totals"].(platform.Fields)
	if totals["EGP"].(platform.Fields)["total"] != "25.13" || totals["EGP"].(platform.Fields)["perServing"] != "8.38" || totals["USD"].(platform.Fields)["perServing"] != "1.00" {
		t.Fatal(totals)
	}
	call("one", "purchases", in, 400)
	bad := in
	bad.Links = []dailymodel.RecipeLink{in.Links[0], in.Links[0]}
	call("two", "purchases", bad, 400)
	raw, _ := json.Marshal(in.Links)
	now := time.Now().UTC()
	params := dailypkg.DailyInput{Zone: "UTC", Day: now.Format(time.DateOnly), Days: 1}
	note := dailyrecords.DailyRecord{Kind: "recipe", Title: "Dessert", Start: now.UnixMilli(), End: now.UnixMilli(), Zone: "UTC", Source: "manual", Options: map[string]string{"purchases": string(raw), "mealIdea": "yes"}}
	sync := params
	sync.Changes = []dailyrecords.DailyChange{{Token: "recipe-001", Entry: note}}
	call("one", "sync", sync, 400)
	call("two", "sync", sync, 200)
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','finance','fixture')")
	unavailable := call("two", "purchases", in, 200)
	if unavailable["locked"] != true || unavailable["choices"] != nil || unavailable["totals"] != nil {
		t.Fatal("finance privacy")
	}
	board := call("two", "board", params, 200)
	view, _ := json.Marshal(board)
	if bytes.Contains(view, []byte("Apples")) || bytes.Contains(view, []byte("50.25")) || bytes.Contains(view, []byte("secret text")) {
		t.Fatal("finance detail on board")
	}
	if len(board["body"].(platform.Fields)["entries"].([]any)) != 0 {
		t.Fatal("created a meal")
	}
	exec("DELETE FROM lifeos_app_lock WHERE member='two' AND app='finance'")
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','health','fixture')")
	call("two", "purchases", in, 403)
	exec("DELETE FROM lifeos_app_lock WHERE member='two' AND app='health'")
	exec("DELETE FROM entries WHERE id='first'")
	if call("two", "purchases", in, 200)["missing"] != float64(1) {
		t.Fatal("missing purchase not flagged")
	}
}
