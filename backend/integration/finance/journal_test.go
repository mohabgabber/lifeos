package finance

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"lifeos/backend"
	financemodel "lifeos/backend/finance/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestJournalDatabase(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	var err error
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	const path = "v1/finance/transactions"
	request := func(method, route, actor, key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://example.test/api/"+route, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, code int) map[string]any {
		t.Helper()
		if w.Code != code {
			t.Fatalf("want HTTP %d got %d %s", code, w.Code, w.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	balance := func(a, b, from, to string) {
		t.Helper()
		st := check(request("GET", "state", "one", "", ""), 200)
		m := st["balances"].(map[string]any)
		if m[a] != from || m[b] != to {
			t.Fatalf("bad balances %v, wanted %s/%s", m, from, to)
		}
	}
	shared := func(amount, currency string) string {
		return `{"kind":"account","name":"Wallet","subtype":"wallet","amount":"` + amount + `","currency":"` + currency + `","visibility":"household"}`
	}
	a := check(request("POST", "records", "one", "", shared("100.50", "EGP")), 200)["id"].(string)
	b := check(request("POST", "records", "one", "", shared("0", "KWD")), 200)["id"].(string)
	check(request("POST", "records", "one", "", `{"kind":"expense","name":"Earlier","accountId":"`+a+`","amount":"0.50","date":"2025-12-31"}`), 200)
	balance(a, b, "100.00", "0.000")
	check(request("GET", path, "", "", ""), 401)
	check(request("GET", path+"?scope=unknown", "one", "", ""), 400)
	transfer := `{"name":"Currency exchange","kind":"transfer","accountId":"` + a + `","toId":"` + b + `","amount":"3","toAmount":"1.111","fee":"0.01","date":"2026-01-01","visibility":"household"}`
	check(request("POST", path, "one", "", transfer), 400)
	status := func(actor, body, want string) {
		t.Helper()
		result := check(request("POST", path+"/status", actor, "key", body), 200)
		if len(result) != 1 || result["status"] != want {
			t.Fatalf("status for %s: got %v, want %s", actor, result, want)
		}
	}
	check(request("POST", path+"/status", "", "key", transfer), 401)
	check(request("POST", path+"/status", "one", "", transfer), 400)
	status("one", transfer, "unposted")
	balance(a, b, "100.00", "0.000")
	check(request("POST", path, "two", "key", transfer), 404)
	check(request("POST", path, "one", "key", strings.Replace(transfer, `"fee":"0.01"`, `"fee":"97.01"`, 1)), 409)
	result := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { result <- request("POST", path, "one", "key", transfer) }()
	}
	id := check(<-result, 200)["id"].(string)
	if check(<-result, 200)["id"] != id {
		t.Fatal("duplicate posting")
	}
	status("one", transfer, "posted")
	status("two", transfer, "unposted")
	status("one", strings.Replace(transfer, "1.111", "1.112", 1), "different")
	check(request("POST", path, "one", "key", strings.Replace(transfer, "1.111", "1.112", 1)), 409)
	balance(a, b, "96.99", "1.111")
	var stamps int
	if err = db.QueryRow(`SELECT count(DISTINCT recorded_at) FROM finance_entry_versions WHERE entry IN ($1,$1||'.fee')`, "journal_"+id).Scan(&stamps); err != nil || stamps != 1 {
		t.Fatal("transfer and fee must appear at one historical instant", stamps, err)
	}
	// Restore the original check expressions on this isolated populated
	// schema. Upgrade twice to exercise the old checks and repeat startup.
	if _, err = db.Exec(`
		ALTER TABLE finance_journal DROP CONSTRAINT finance_journal_kind_v2,
			ADD CHECK (body->>'kind' IN ('income','expense','fee','refund','transfer'));
		ALTER TABLE finance_posting DROP CONSTRAINT finance_posting_ordinal_v2,
			DROP CONSTRAINT finance_posting_bucket_v2,
			ADD CHECK (ordinal BETWEEN 1 AND 6),
			ADD CHECK (bucket IN ('account','income','expense','fee','exchange'))`); err != nil {
		t.Fatal(err)
	}
	if err = backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err = backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	balance(a, b, "96.99", "1.111")
	check(request("DELETE", "records/journal_"+id, "one", "", ""), 409)
	check(request("DELETE", "records/journal_"+id+".fee", "one", "", ""), 409)
	for _, test := range []struct{ sql, code string }{
		{`UPDATE finance_journal SET body='{}'`, "PJT01"},
		{`DELETE FROM finance_posting`, "PJT01"},
		{`INSERT INTO finance_journal(id,owner,body,key_hash,fingerprint)
           SELECT 'incomplete',owner,body,'never','invalid' FROM finance_journal`, "23514"},
	} {
		var pg *pgconn.PgError
		if _, err = db.Exec(test.sql); !errors.As(err, &pg) || pg.Code != test.code {
			t.Fatalf("expected %s, got %v", test.code, err)
		}
	}
	list := func(actor, query string) financemodel.JournalPage {
		t.Helper()
		w := request("GET", path+query, actor, "", "")
		check(w, 200)
		var p financemodel.JournalPage
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := list("two", "?scope=household&from=2026-01-01&to=2026-01-01&accountId="+b)
	if len(p.Transactions) != 1 || p.Transactions[0].CanReverse || p.Transactions[0].ID != id || p.Transactions[0].Fee != "0.01" {
		t.Fatal(p)
	}
	var legs []struct{ Bucket, Currency, Amount string }
	if err = json.Unmarshal(p.Transactions[0].Postings, &legs); err != nil || len(legs) != 6 || legs[0].Amount != "-3" || legs[1].Currency != "KWD" || legs[1].Amount != "1.111" {
		t.Fatal(legs, err)
	}
	if len(list("two", "?kind=fee").Transactions) != 0 {
		t.Fatal("kind filter failed")
	}
	if len(list("one", "?to=2025-12-31").Transactions) != 0 {
		t.Fatal("date filter failed")
	}
	undo := path + "/" + id + "/reverse"
	check(request("POST", undo, "two", "reverse", "{}"), 404)
	update := strings.TrimSuffix(shared("0", "KWD"), "}")
	check(request("PUT", "records/"+b, "one", "", strings.Replace(update, "household", "private", 1)+`,"version":1}`), 200)
	check(request("PUT", "records/"+b, "one", "", update+`,"version":2}`), 200)
	if len(list("two", "").Transactions) != 0 || strings.Contains(request("GET", "state", "two", "", "").Body.String(), "journal_") {
		t.Fatal("journal reshared after permission reduction")
	}
	reverseID := check(request("POST", undo, "one", "reverse", "{}"), 200)["id"].(string)
	if check(request("POST", undo, "one", "reverse", "{}"), 200)["id"] != reverseID {
		t.Fatal("duplicate reversal")
	}
	check(request("POST", undo, "one", "other", "{}"), 409)
	check(request("POST", path+"/"+reverseID+"/reverse", "one", "undo-undo", "{}"), 409)
	balance(a, b, "100.00", "0.000")
	check(request("DELETE", "records/"+b, "one", "", ""), 409)
	var count int
	var balanced bool
	if err = db.QueryRow(`SELECT count(*),NOT EXISTS(SELECT FROM finance_posting GROUP BY currency,bucket,account_id HAVING sum(amount)<>0) FROM finance_posting`).Scan(&count, &balanced); err != nil || count != 12 || !balanced {
		t.Fatal(count, balanced, err)
	}
	first := list("one", "?limit=1")
	second := list("one", "?limit=1&cursor="+first.NextCursor)
	if first.NextCursor == "" || second.NextCursor != "" || len(first.Transactions) != 1 || len(second.Transactions) != 1 ||
		first.Transactions[0].ReversalOf != id || second.Transactions[0].ReversedBy != reverseID || second.Transactions[0].CanReverse {
		t.Fatal(first, second)
	}
	// Exactly one concurrent debit can consume the remaining balance.
	expense := `{"kind":"expense","name":"One payment","amount":"80","accountId":"` + a + `","date":"2026-02-01"}`
	for range 2 {
		go func() { result <- request("POST", path, "one", platform.RandomID(), expense) }()
	}
	left, right := <-result, <-result
	if left.Code != 200 {
		left, right = right, left
	}
	check(left, 200)
	check(right, 409)
	balance(a, b, "20.00", "0.000")
	// Neither a future deposit nor income after the effective date can
	// retroactively cover a debit in an empty account.
	c := check(request("POST", "records", "one", "", shared("0", "EGP")), 200)["id"].(string)
	later := `{"kind":"income","accountId":"` + c + `","name":"Future deposit","date":"2099-02-01","amount":"200"}`
	check(request("POST", "records", "one", "", later), 200)
	early := strings.Replace(expense, a, c, 1)
	check(request("POST", path, "one", "future", early), 409)
	check(request("POST", "records", "one", "", strings.Replace(later, "2099-02-01", "2026-02-02", 1)), 200)
	check(request("POST", path, "one", "backdated", early), 409)
	t.Run("split lifecycle", func(t *testing.T) {
		splits := make([]financemodel.JournalSplit, 20)
		for i := range splits {
			splits[i] = financemodel.JournalSplit{Category: "Food", Subcategory: "Lunch", Amount: "1.00"}
		}
		splits[19].Category = "Travel"
		initial := financemodel.JournalInput{Kind: "expense", AccountID: a, Name: "Outing", Date: "2026-03-01", Amount: "20",
			Visibility: "household", Tags: []string{" Trip ", "عائلة"}, Splits: splits}
		encoded, err := json.Marshal(initial)
		if err != nil {
			t.Fatal(err)
		}
		body := string(encoded)
		check(request("POST", path, "one", "sum", strings.Replace(body, `"amount":"20"`, `"amount":"19"`, 1)), 400)
		check(request("POST", path, "two", "denied", body), 404)
		id := check(request("POST", path, "one", "split", body), 200)["id"].(string)
		if check(request("POST", path, "one", "split", body), 200)["id"] != id {
			t.Fatal("repeated split was duplicated")
		}
		check(request("POST", path, "one", "split", strings.Replace(body, "Travel", "Other", 1)), 409)
		balance(a, b, "0.00", "0.000")
		page := list("two", "?kind=expense&scope=household")
		if len(page.Transactions) != 1 || len(page.Transactions[0].Splits) != 20 || page.Transactions[0].Splits[19].Category != "Travel" ||
			!slices.Equal(page.Transactions[0].Tags, []string{"Trip", "عائلة"}) {
			t.Fatal("incomplete shared split", page)
		}
		var count, instants int
		if err := db.QueryRow(`SELECT count(*),count(DISTINCT recorded_at) FROM finance_entry_versions WHERE split_part(entry,'.',1)=$1`, "journal_"+id).Scan(&count, &instants); err != nil || count != 20 || instants != 1 {
			t.Fatal("split projections were not atomic", count, instants, err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM finance_posting WHERE journal_id=$1`, id).Scan(&count); err != nil || count != 21 {
			t.Fatal("missing split legs", count, err)
		}
		check(request("DELETE", "records/journal_"+id+".part20", "one", "", ""), 409)
		check(request("POST", path+"/"+id+"/reverse", "two", "unauthorized", "{}"), 404)
		archive := "v1/finance/accounts/" + a + "/archive"
		check(request("PUT", archive, "one", "", `{"version":1,"archived":true}`), 200)
		if list("one", "?kind=expense").Transactions[0].CanReverse {
			t.Fatal("archived account offers reversal")
		}
		check(request("POST", path+"/"+id+"/reverse", "one", "unsplit", "{}"), 409)
		check(request("POST", path, "one", "archived", body), 409)
		check(request("PUT", archive, "one", "", `{"version":2,"archived":false}`), 200)
		reversal := check(request("POST", path+"/"+id+"/reverse", "one", "unsplit", "{}"), 200)["id"].(string)
		if len(list("two", "?kind=expense").Transactions) != 0 {
			t.Fatal("reversed split exposed to another member")
		}
		if err := db.QueryRow(`SELECT count(*) FROM entries WHERE split_part(id,'.',1)=$1`, "journal_"+id).Scan(&count); err != nil || count != 0 {
			t.Fatal("orphaned split projections", count, err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM finance_posting p JOIN finance_posting q USING(ordinal,bucket,currency)
			WHERE p.journal_id=$1 AND q.journal_id=$2 AND p.amount=-q.amount`, id, reversal).Scan(&count); err != nil || count != 21 {
			t.Fatal("reversal missing legs", count, err)
		}
		balance(a, b, "20.00", "0.000")
	})
	t.Run("liability credit and adjustments", func(t *testing.T) {
		card := check(request("POST", "records", "one", "", `{"kind":"account","subtype":"liability","currency":"EGP","name":"Card","date":"2026-01-01","amount":"-10","creditLimit":"25"}`), 200)["id"].(string)
		debit := `{"kind":"adjustment","direction":"decrease","accountId":"` + card + `","date":"2026-02-01","amount":"15","name":"Correction"}`
		check(request("POST", path, "one", "early-card", strings.Replace(debit, "2026-02-01", "2025-12-31", 1)), 400)
		check(request("POST", path, "one", "over-limit", strings.Replace(debit, `"amount":"15"`, `"amount":"15.01"`, 1)), 409)
		id := check(request("POST", path, "one", "exact-limit", debit), 200)["id"].(string)
		balance(a, card, "20.00", "-25.00")
		page := list("one", "?kind=adjustment")
		if len(page.Transactions) != 1 || page.Transactions[0].Direction != "decrease" || page.Transactions[0].ID != id ||
			!strings.Contains(string(page.Transactions[0].Postings), `"adjustment"`) {
			t.Fatal("wrong adjustment", page)
		}
		credit := strings.Replace(debit, "decrease", "increase", 1)
		increaseID := check(request("POST", path, "one", "raise", credit), 200)["id"].(string)
		balance(a, card, "20.00", "-10.00")
		check(request("POST", path, "one", "re-debit", debit), 200)
		check(request("POST", path+"/"+increaseID+"/reverse", "one", "over-limit", "{}"), 409)
		balance(a, card, "20.00", "-25.00")
		unlimited := check(request("POST", "records", "one", "", `{"kind":"account","subtype":"liability","currency":"EGP","name":"Loan","amount":"-10"}`), 200)["id"].(string)
		check(request("POST", path, "one", "open-debt", strings.Replace(debit, card, unlimited, 1)), 200)
		balance(a, unlimited, "20.00", "-25.00")
	})
	if _, err = db.Exec("UPDATE members SET active=false WHERE id='one'"); err != nil {
		t.Fatal(err)
	}
	check(request("GET", path, "one", "", ""), 401)
	check(request("POST", path, "one", "retry", expense), 401)
}

func TestOfflineJournalReceipt(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	post := func(path, key string, v platform.Fields, want int) platform.Fields {
		t.Helper()
		raw, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(string(raw)))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer one")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %.120s", path, w.Code, want, w.Body.String())
		}
		var out platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	const path = "v1/finance/transactions"
	account := post("records", "", platform.Fields{"kind": "account", "name": "Pocket", "currency": "EGP", "subtype": "wallet", "amount": "40", "visibility": "private"}, 200)["id"]
	if _, e := db.Exec(`INSERT INTO uploads(id,owner,name,data,mime) VALUES('mine','one','shop','receipt','image/png'),('other','two','shop','receipt','image/png')`); e != nil {
		t.Fatal(e)
	}
	entry := platform.Fields{"kind": "expense", "name": "Bread", "accountId": account, "amount": "1", "currency": "EGP", "date": "2026-01-01", "visibility": "private", "category": "Food", "documentId": "mine", "documentRevision": 1, "documentSha256": platform.Digest("receipt")}
	if _, e := db.Exec("UPDATE uploads SET revision=2,data='updated' WHERE id='mine'"); e != nil {
		t.Fatal(e)
	}
	post(path, "receipt-two", entry, 409)
	entry["documentRevision"] = 2
	post(path, "receipt-two", entry, 409)
	entry["documentSha256"] = platform.Digest("updated")
	first := post(path, "receipt-one", entry, 200)
	if post(path, "receipt-one", entry, 200)["id"] != first["id"] {
		t.Fatal("uncertain retry posted twice")
	}
	post(path, "receipt-two", entry, 200)
	entry["documentId"] = "other"
	post(path, "other", entry, 404)
	entry["documentId"] = "mine"
	delete(entry, "documentSha256")
	post(path, "incomplete", entry, 400)
	delete(entry, "documentRevision")
	post(path, "legacy", entry, 200)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM finance_journal").Scan(&count); err != nil || count != 3 {
		t.Fatal("unexpected postings", err, count)
	}
	// Generic attachments remain reusable. A reviewed receipt is proof of a
	// single expense even when another upload has a different name or ID.
	if _, e := db.Exec(`INSERT INTO uploads(id,owner,name,data,mime,review)
 VALUES ('proof','one','original','other data','image/png','{"merchant":"Bread"}'),('copy','one','copy','other data','image/png','{"merchant":"Bread"}')`); e != nil {
		t.Fatal(e)
	}
	entry["documentId"] = "proof"
	entry["date"] = "2026-01-03"
	post(path, "proof", entry, 409)
	entry["receiptMatches"] = []string{financemodel.JournalPartID(first["id"].(string), 0)}
	post(path, "proof", entry, 409)
	var ids []string
	var data []byte
	if e := db.QueryRow(`SELECT json_agg(id) FROM entries WHERE owner='one' AND body->>'kind'='expense'`).Scan(&data); e != nil {
		t.Fatal(e)
	}
	if e := json.Unmarshal(data, &ids); e != nil {
		t.Fatal(e)
	}
	entry["receiptMatches"] = ids
	saved := post(path, "proof", entry, 200)
	if post(path, "proof", entry, 200)["id"] != saved["id"] {
		t.Fatal("retry posted another reviewed receipt")
	}
	var leaked bool
	if e := db.QueryRow(`SELECT body ? 'receiptMatches' FROM finance_journal WHERE id=$1`, saved["id"]).Scan(&leaked); e != nil || leaked {
		t.Fatal("private review decisions in shared transaction", e)
	}
	entry["date"] = "2026-01-10"
	post(path, "proof-again", entry, 409)
	entry["documentId"] = "copy"
	post(path, "proof-copy", entry, 409)
	delete(entry, "receiptMatches")
	post("records", "legacy-copy", entry, 409)
}
