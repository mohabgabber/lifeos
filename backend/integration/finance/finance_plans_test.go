package finance

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"lifeos/backend"
	financemodel "lifeos/backend/finance/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPrivatePlanSync(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	request := func(user, device, key, route string, plan financemodel.PlanWrite) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(plan)
		r := httptest.NewRequest("POST", "/api/v1/finance/plans"+route, bytes.NewReader(raw))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-LifeOS-Device", platform.DeviceID(platform.Digest(device)))
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	do := func(user, key, route string, plan financemodel.PlanWrite, want int) platform.Fields {
		t.Helper()
		w := request(user, user, key, route, plan)
		if w.Code != want {
			t.Fatalf("want %d got %d %.192s", want, w.Code, w.Body.String())
		}
		var result platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	plan := financemodel.PlanWrite{Kind: "budget", Visibility: "private", Currency: "EGP", Name: "Groceries", Amount: "125.02", Category: "Food", StartMonth: "2026-12", Threshold: 70, Rollover: "balance"}
	if w := request("one", "two", "wrong", "", plan); w.Code != 409 {
		t.Fatal("wrong session", w.Code)
	}
	do("one", "", "", plan, 400)
	for _, change := range []func(*financemodel.PlanWrite){
		func(v *financemodel.PlanWrite) { v.Visibility = "household" }, func(v *financemodel.PlanWrite) { v.Kind = "income" }, func(v *financemodel.PlanWrite) { v.Version = 1 }, func(v *financemodel.PlanWrite) { v.Amount = "1.001" }, func(v *financemodel.PlanWrite) { v.Threshold = 130 },
	} {
		invalid := plan
		change(&invalid)
		do("one", "food", "", invalid, 400)
	}
	if do("one", "food", "/status", plan, 200)["status"] != "unposted" {
		t.Fatal("failed attempt claimed key")
	}
	// Two windows reconnect at the same time.
	replies := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { replies <- request("one", "one", "food", "", plan) }()
	}
	a, b := <-replies, <-replies
	if a.Code != 200 || b.Code != 200 || a.Body.String() != b.Body.String() {
		t.Fatal("simultaneous replay", a.Body.String(), b.Body.String())
	}
	id := do("one", "food", "", plan, 200)["id"].(string)
	edit := plan
	edit.ID = id
	edit.Version = 1
	edit.Amount = "101.01"
	if do("two", "food", "/status", plan, 200)["status"] != "unposted" {
		t.Fatal("other member received save information")
	}
	do("two", "edit", "", edit, 409)
	do("one", "update", "", edit, 200)
	do("one", "update", "", edit, 200)
	do("one", "new-key", "", edit, 409)
	edit.Amount = "999"
	do("one", "update", "", edit, 409)
	if do("one", "update", "/status", edit, 200)["status"] != "different" {
		t.Fatal("key mismatch")
	}
	var amount string
	var version, count int
	if err := db.QueryRow("SELECT body->>'amount',(body->>'version')::int FROM entries WHERE owner='one' AND id=$1", id).Scan(&amount, &version); err != nil || amount != "101.01" || version != 2 {
		t.Fatal(amount, version, err)
	}
	goal := financemodel.PlanWrite{Kind: "goal", Visibility: "private", Name: "Holiday", Currency: "EGP", Amount: "800.05", Saved: "130.73", EndDate: "2027-03-01"}
	goal.ID = do("one", "goal", "", goal, 200)["id"].(string)
	goal.Version = 1
	goal.Saved = "175"
	do("one", "saved", "", goal, 200)
	if _, err := db.Exec("DELETE FROM entries WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	do("one", "food", "", plan, 200)
	if do("one", "food", "/status", plan, 200)["status"] != "posted" {
		t.Fatal("lost receipt after deletion")
	}
	if err := db.QueryRow("SELECT count(*) FROM entries WHERE owner='one'").Scan(&count); err != nil || count != 1 {
		t.Fatal("deleted budget returned", count, err)
	}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','finance','fixture')"); err != nil {
		t.Fatal(err)
	}
	do("one", "food", "/status", plan, 423)
	do("one", "food", "", plan, 423)
}

func privatePlanClient(t *testing.T) (*sql.DB, func(string, string, string, any, int) platform.Fields) {
	t.Helper()
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	post := func(user, path, key string, body any, status int) platform.Fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/api/"+path, bytes.NewReader(raw))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("Authorization", "Bearer "+user)
		req.Header.Set("X-LifeOS-Device", platform.DeviceID(platform.Digest(user)))
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("POST %s want %d got %d %.180s", path, status, w.Code, w.Body.String())
		}
		result := platform.Fields{}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	return db, post
}

func TestPrivateAccountSync(t *testing.T) {
	db, post := privatePlanClient(t)
	const api = "v1/finance/plans"
	account := financemodel.PlanWrite{Kind: "account", Name: "Card", Subtype: "liability", Amount: "-20.025", Currency: "KWD", Provider: "Issuer", CreditLimit: "25.125", Rail: "Card", DisplayOrder: 15, Date: "2025-01-01", Visibility: "private", Note: "Personal"}
	for _, change := range []func(*financemodel.PlanWrite){
		func(v *financemodel.PlanWrite) { v.Visibility = "household" },
		func(v *financemodel.PlanWrite) { v.Date = "2999-12-01" },
		func(v *financemodel.PlanWrite) { v.CreditLimit = "12.9" },
		func(v *financemodel.PlanWrite) { v.Amount = "-0.0001" },
		func(v *financemodel.PlanWrite) { v.DisplayOrder = -1 },
		func(v *financemodel.PlanWrite) { v.Action = "skip" },
		func(v *financemodel.PlanWrite) { v.Kind = "goal" },
	} {
		invalid := account
		change(&invalid)
		post("one", api, "start", invalid, 400)
	}
	if post("one", api+"/status", "start", account, 200)["status"] != "unposted" {
		t.Fatal("invalid save took a key")
	}
	id := post("one", api, "start", account, 200)["id"].(string)
	if post("one", api, "start", account, 200)["id"] != id {
		t.Fatal("lost reply created another account")
	}
	change := account
	change.ID = id
	change.Version = 1
	change.DisplayOrder = 0
	change.Provider = "Updated"
	post("two", api, "change", change, 409)
	post("one", api, "change", change, 200)
	post("one", api, "change", change, 200)
	post("one", api, "stale", change, 409)
	if post("one", api+"/status", "start", account, 200)["status"] != "posted" {
		t.Fatal("missing original receipt")
	}
	var provider, opening, limit, rail string
	var version, order int
	if err := db.QueryRow("SELECT body->>'provider',body->>'amount',body->>'creditLimit',body->>'rail',(body->>'version')::int,coalesce((body->>'displayOrder')::int,0) FROM entries WHERE id=$1", id).Scan(&provider, &opening, &limit, &rail, &version, &order); err != nil || provider != "Updated" || opening != "-20.025" || limit != "25.125" || rail != "Card" || version != 2 || order != 0 {
		t.Fatal(err, provider, opening, limit, rail, version, order)
	}
	movement := post("one", "records", "spent", platform.Fields{"kind": "expense", "accountId": id, "date": "2025-01-14", "currency": "KWD", "amount": "2.001", "name": "Lunch", "visibility": "private"}, 200)["id"]
	change.Version = 2
	change.CreditLimit = "21.001"
	post("one", api, "limit", change, 409)
	if _, err := db.Exec("DELETE FROM entries WHERE id=$1", movement); err != nil {
		t.Fatal(err)
	}
	change.CreditLimit = account.CreditLimit
	change.Amount = "-10"
	post("one", api, "opening", change, 400)
	change.Amount = account.Amount
	change.Date = "2025-01-15"
	post("one", api, "date", change, 400)
	change.Date = account.Date
	change.Provider = "Owner edit"
	post("one", api, "edit", change, 200)
	if _, err := db.Exec("UPDATE entries SET body=body||'{\"visibility\":\"household\",\"version\":4}'::jsonb WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	change.Version = 4
	post("one", api, "shared", change, 409)
}

func TestPrivatePlanPaymentRetry(t *testing.T) {
	db, post := privatePlanClient(t)
	first := time.Date(time.Now().Year()+2, 1, 31, 0, 0, 0, 0, time.UTC)
	next := first.Format(time.DateOnly)
	later := first.AddDate(0, 2, 0).Format(time.DateOnly)
	account := post("one", "records", "acc", platform.Fields{"kind": "account", "name": "Daily", "currency": "KWD", "subtype": "bank", "visibility": "private", "amount": "5.001"}, 200)["id"].(string)
	rule := platform.Fields{"kind": "recurring", "name": "Weekend", "accountId": account, "currency": "KWD", "amount": "2.051", "visibility": "private", "subtype": "expense", "frequency": "monthly", "date": next, "timeZone": "Africa/Cairo"}
	id := post("one", "records", "rule", rule, 200)["id"].(string)
	change := financemodel.PlanWrite{ID: id, Version: 1, Name: "Weekend", Kind: "recurring", Visibility: "private", Currency: "KWD", AccountID: account, AccountVersion: 1, Date: next, NextDate: next, Action: "skip"}
	const plans = "v1/finance/plans"
	do := func(key string, v financemodel.PlanWrite, want int) { t.Helper(); post("one", plans, key, v, want) }
	read := func() platform.Fields {
		var raw []byte
		if err := db.QueryRow("SELECT body FROM entries WHERE id=$1", id).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		result := platform.Fields{}
		if e := json.Unmarshal(raw, &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	post("two", plans, "other", change, 409)
	bad := change
	bad.AccountVersion = 2
	do("wrong-account", bad, 409)
	bad = change
	bad.NextDate = later
	do("wrong-next", bad, 409)
	bad = change
	bad.Date = first.AddDate(0, 0, 1).Format(time.DateOnly)
	do("wrong-date", bad, 409)
	bad = change
	bad.Currency = "EGP"
	do("wrong-code", bad, 409)
	bad = change
	bad.Visibility = "household"
	do("shared", bad, 400)
	bad = change
	bad.Action = "amount"
	bad.Amount = "1.2345"
	do("precision", bad, 400)
	if post("one", plans+"/status", "skip", change, 200)["status"] != "unposted" {
		t.Fatal("unexpected receipt")
	}
	do("skip", change, 200)
	do("skip", change, 200)
	if row := read(); row["version"] != 2.0 || row["exceptionDate"] != next || row["exceptionAmount"] != nil {
		t.Fatal(row)
	}
	do("stale", change, 409)
	if post("one", plans+"/status", "skip", change, 200)["status"] != "posted" {
		t.Fatal("missing save receipt")
	}
	another := change
	another.Action = "reset"
	another.Version++
	do("skip", another, 409)
	if post("one", plans+"/status", "skip", another, 200)["status"] != "different" {
		t.Fatal("conflicting payload")
	}
	do("restore", another, 200)
	another.Version++
	another.Action = "amount"
	another.Amount = "9.718"
	do("once", another, 200)
	another.Version++
	another.Date = later
	another.Action = "future"
	another.Amount = "2.003"
	do("from", another, 200)
	if row := read(); row["version"] != 5.0 || row["futureDate"] != later || row["futureAmount"] != "2.003" || row["exceptionAmount"] != "9.718" {
		t.Fatal(row)
	}
	another.Version++
	another.Action = "resetFuture"
	another.Amount = ""
	do("clear", another, 200)
	do("skip", change, 200)
	if row := read(); row["version"] != 6.0 || row["futureDate"] != nil || row["exceptionAmount"] != "9.718" {
		t.Fatal(row)
	}
	another.Version++
	another.Action = "skip"
	if _, err := db.Exec("UPDATE entries SET body=jsonb_set(body,'{version}','2'::jsonb) WHERE id=$1", account); err != nil {
		t.Fatal(err)
	}
	do("renamed", another, 409)
	if post("one", plans+"/status", "skip", change, 200)["status"] != "posted" {
		t.Fatal("lost acknowledgement after account change")
	}
	if row := read(); row["version"] != 6.0 {
		t.Fatal("stale instruction affected schedule")
	}
}
