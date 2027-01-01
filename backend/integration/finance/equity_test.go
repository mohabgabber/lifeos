package finance

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEquityHTTPAndHistoricalEvents(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	const path = "/api/v1/finance/positions"
	request := func(method, route, user, key string, input any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(input)
		r := httptest.NewRequest(method, route, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) finance.EquityBook {
		t.Helper()
		if w.Code != status {
			t.Fatalf("expected HTTP %d got %d %s", status, w.Code, w.Body)
		}
		var book finance.EquityBook
		if err := json.Unmarshal(w.Body.Bytes(), &book); err != nil {
			t.Fatal(err)
		}
		return book
	}
	account := finance.Record{Kind: "account", Subtype: "bank", Currency: "EGP", Name: "Settlement", Amount: "100", Visibility: "household", Date: "2024-01-01"}
	cash := check(request("POST", "/api/records", "one", "", account), 200).ID
	balance := func(want string) {
		t.Helper()
		w := request("GET", "/api/state", "one", "", nil)
		var current finance.View
		if err := json.Unmarshal(w.Body.Bytes(), &current); err != nil || current.Balances[cash] != want {
			t.Fatal("cash balance", want, current.Balances, err)
		}
	}
	buy := finance.EquityOpening{Name: "Example", Market: "EGX", Ticker: "COMI", AccountID: cash, Date: "2024-05-01", Quantity: "2", Price: "10", Commission: "1", Visibility: "household"}
	check(request("POST", path, "one", "", buy), 400)
	check(request("POST", path, "two", "opening", buy), 404)
	large := buy
	large.Quantity = "100"
	check(request("POST", path, "one", "opening", large), 409)
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- request("POST", path, "one", "opening", buy) }()
	}
	first := check(<-results, 200)
	if check(<-results, 200).ID != first.ID || first.Version != 1 || len(first.Lots) != 1 || first.Position.Price != "" {
		t.Fatal(first)
	}
	check(request("POST", path, "one", "opening", large), 409)
	balance("79.00")
	detail := path + "/" + first.ID
	check(request("GET", detail+"?scope=household", "two", "", nil), 200)
	check(request("DELETE", "/api/records/"+first.ID, "one", "", nil), 409)
	check(request("PUT", "/api/records/"+first.Events[0].ID+".cash", "one", "", nil), 409)
	events := detail + "/events"
	order := finance.EquityOrder{Version: 1, EquityTrade: finance.EquityTrade{Kind: "buy", Quantity: "3", Price: "20", Commission: "1", Date: "2024-05-02"}}
	check(request("POST", events, "two", "buy", order), 404)
	check(request("POST", events, "one", "buy", order), 200)
	check(request("POST", events, "one", "stale", order), 409)
	balance("18.00")
	order = finance.EquityOrder{Version: 2, EquityTrade: finance.EquityTrade{Kind: "sell", Quantity: "6", Price: "30", Commission: "2", Date: "2024-05-03"}}
	check(request("POST", events, "one", "sell", order), 400)
	order.Quantity = "3"
	for range 2 {
		sale := check(request("POST", events, "one", "sell", order), 200)
		if sale.Position.Cost != "40.67" || sale.Realized != "46.67" || sale.Version != 3 {
			t.Fatal(sale)
		}
	}
	balance("106.00")
	order = finance.EquityOrder{Version: 3, EquityTrade: finance.EquityTrade{Kind: "dividend", Amount: "6", Commission: "1", Date: "2024-05-04"}}
	check(request("POST", events, "one", "dividend", order), 200)
	order = finance.EquityOrder{Version: 4, EquityTrade: finance.EquityTrade{Kind: "split", Numerator: "3", Denominator: "2", Date: "2024-05-05"}}
	split := check(request("POST", events, "one", "split", order), 200)
	if split.Position.Quantity != "3" || split.Position.Cost != "40.67" || split.Dividends != "5" {
		t.Fatal(split)
	}
	if err := backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, step := range []struct {
		key     string
		version int
	}{{"undoSplit", 5}, {"undoDividend", 6}} {
		order = finance.EquityOrder{Version: step.version, EquityTrade: finance.EquityTrade{Kind: "reverse", Note: "Correction", Date: today}}
		check(request("POST", events, "one", step.key, order), 200)
	}
	after := check(request("GET", detail, "one", "", nil), 200)
	if len(after.Events) != 7 || after.Events[3].ReversedBy != after.Events[6].ID || after.Position.Quantity != "2" || after.Dividends != "0" {
		t.Fatal(after)
	}
	balance("106.00")
	for day, want := range map[string]string{"2024-04-30": "absent", "2024-05-01": "2", "2024-05-02": "5", "2024-05-03": "2", "2024-05-05": "3", today: "2"} {
		var actual string
		if err := db.QueryRow(`SELECT coalesce(finance_equity_record($1,$2,clock_timestamp())->>'quantity','absent')`, first.ID, day).Scan(&actual); err != nil || actual != want {
			t.Fatal(day, want, actual, err)
		}
	}
	var original string
	if err := db.QueryRow(`SELECT finance_equity_record(position_id,$1,recorded_at)->>'quantity' FROM finance_equity_event WHERE id=$2`, today, first.Events[0].ID).Scan(&original); err != nil || original != "2" {
		t.Fatal(original, err)
	}
	if _, err := db.Exec("DELETE FROM finance_equity_event WHERE position_id=$1", first.ID); err == nil {
		t.Fatal("immutable events could be deleted")
	}
	if _, err := db.Exec("UPDATE entries SET body='{}' WHERE id=$1", first.Events[0].ID+".cash"); err == nil {
		t.Fatal("immutable movement could be edited")
	}
	account.Visibility, account.Version = "private", 1
	check(request("PUT", "/api/records/"+cash, "one", "", account), 200)
	check(request("GET", detail, "two", "", nil), 404)
	if err := db.QueryRow(`SELECT finance_equity_record($1,$2,clock_timestamp())->>'visibility'`, first.ID, "2024-05-02").Scan(&original); err != nil || original != "private" {
		t.Fatal("grant leaked", original, err)
	}
}
