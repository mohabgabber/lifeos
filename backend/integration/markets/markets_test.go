package markets

import (
	"database/sql"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFinanceMigrationAndHistory(t *testing.T) {
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "market_" + platform.Digest(platform.RandomID())[:16]
	if _, err = admin.Exec("CREATE SCHEMA " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + name + " CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Load the previous schema with current cache and a real ledger projection.
	exec(backend.Schema)
	exec(`INSERT INTO household(name,currency,quotes,quoted_at,overrides)
 VALUES ('Test','EGP','{"USD":"50.50"}','2026-01-01','{"USD":"50"}');
 INSERT INTO members VALUES ('a','a@example.test','A','-','owner',true),('b','b@example.test','B','-','member',true);
 INSERT INTO entries(id,owner,body) VALUES ('checking','a','{"id":"checking","owner":"a","kind":"account","subtype":"bank","name":"Old","currency":"USD","amount":"500","visibility":"private","version":1}');
 INSERT INTO stock_prices(market,ticker,price,as_of,checked_at,next_check,sell_price) VALUES
 ('METALS','gold21K','5000.251','2026-01-02 12:00+00',now(),now(),'5100.99'),
 ('US','AAPL','100.25','2026-01-02 18:00+00',now(),now(),NULL)`)
	exec("INSERT INTO sessions VALUES ($1,'a',now()+interval '1 hour'),($2,'b',now()+interval '1 hour')", platform.Digest("a"), platform.Digest("b"))
	for range 2 {
		if err = backend.Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	call := func(actor, method, path string, input any, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(input)
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(string(data)))
		r.Header.Set("X-Ledger", "1")
		if method == "POST" && strings.HasPrefix(path, "v1/finance/certificates") {
			r.Header.Set("Idempotency-Key", platform.RandomID())
		}
		if actor != "" {
			r.Header.Set("Authorization", "Bearer "+actor)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: want %d got %d %s", path, status, w.Code, w.Body.String())
		}
		var res map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	const root = "v1/finance/"
	const bars = root + "instruments/EGX-COMI/"
	get := func(path string) map[string]any { t.Helper(); return call("a", "GET", root+path, nil, 200) }
	call("", "GET", bars+"history", nil, 401)
	if get("valuation")["netWorth"] != "25000.00" || call("a", "GET", "state", nil, 200)["netWorth"] != "25000.00" {
		t.Fatal("migration changed totals")
	}
	first := get("valuation")["asOf"].(string)
	call("a", "POST", "rates", map[string]string{"currency": "USD", "rate": ""}, 200)
	if get("valuation")["netWorth"] != "25250.00" || get("valuation?as_of=" + url.QueryEscape(first))["netWorth"] != "25000.00" {
		t.Fatal("override history changed")
	}
	if call("b", "GET", root+"valuation", nil, 200)["netWorth"] != "0.00" {
		t.Fatal("private value leaked")
	}
	call("a", "GET", root+"valuation?as_of=1999-01-01", nil, 400)
	count := func(query string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil || n != want {
			t.Fatalf("got %d expected %d: %v %s", n, want, err, query)
		}
	}
	count("SELECT count(*) FROM finance_prices WHERE listing='US-AAPL'", 1)
	exec(`UPDATE stock_prices SET price='101.25' WHERE market='US';
 UPDATE stock_prices SET price='101.25' WHERE market='US';
 UPDATE stock_prices SET as_of=as_of+interval '1 minute' WHERE market='US'`)
	count("SELECT count(*) FROM finance_prices WHERE listing='US-AAPL'", 3)
	count("SELECT count(*) FROM finance_prices WHERE listing='US-AAPL' AND supersedes IS NOT NULL", 1)
	for range 2 {
		call("a", "PUT", root+"watchlists/US-AAPL", nil, 200)
	}
	if len(get("watchlists")["items"].([]any)) != 1 || len(call("b", "GET", root+"watchlists", nil, 200)["items"].([]any)) != 0 || len(get("watchlists?scope=household")["items"].([]any)) != 0 {
		t.Fatal("personal watchlist scope")
	}
	call("a", "DELETE", root+"watchlists/US-AAPL", nil, 200)
	exec("DELETE FROM stock_prices")
	if err = backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if get("instruments/US-AAPL/quote")["price"] != "101.25" || get("instruments/METALS-gold21K/quote")["sellPrice"] != "5100.99" {
		t.Fatal("lost retained quotes")
	}
	if len(get("instruments?q=" + url.QueryEscape("التجاري الدولي"))["items"].([]any)) != 1 {
		t.Fatal("alias lookup")
	}
	input := marketsmodel.BarImport{CSV: "date,open,high,low,close,volume\n2026-01-04,80,84,75,82,100\n2026-01-05,81,90,80,87,125", Source: "Synthetic", Basis: "raw", Preview: true}
	call("b", "POST", bars+"import", input, 403)
	call("a", "POST", bars+"import", input, 200)
	count("SELECT count(*) FROM finance_prices WHERE listing='EGX-COMI'", 0)
	input.Preview = false
	call("a", "POST", bars+"import", input, 200)
	if call("a", "POST", bars+"import", input, 200)["unchanged"] != float64(2) {
		t.Fatal("duplicate import")
	}
	input.CSV = strings.Replace(input.CSV, "87,125", "86,125", 1)
	if call("a", "POST", bars+"import", input, 200)["corrections"] != float64(1) {
		t.Fatal("revision")
	}
	items := get("instruments/EGX-COMI/history?from=2026-01-04&to=2026-01-05&interval=week")["items"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	point := items[0].(map[string]any)
	if point["open"] != "80" || point["high"] != "90" || point["low"] != "75" || point["volume"] != "225" || point["close"] != "86" || point["partial"] != true {
		t.Fatal(point)
	}
	if len(get("instruments/EGX-COMI/history?from=2026-01-02&to=2026-01-03")["items"].([]any)) != 0 {
		t.Fatal("invented weekend prices")
	}
	if len(get("instruments/EGX-COMI/history?basis=adjusted")["items"].([]any)) != 0 {
		t.Fatal("mixed adjustment bases")
	}
	point = get("instruments/US-AAPL/history")["items"].([]any)[0].(map[string]any)
	if point["open"] != nil || point["high"] != nil {
		t.Fatal("synthetic candles")
	}
	exec(`INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close)
 SELECT 'US-MSFT','fixture','raw',d,d::date,'daily',1 FROM generate_series('2020-01-01'::date,'2021-06-01'::date,interval '1 day') d`)
	page := get("instruments/US-MSFT/history")
	if len(page["items"].([]any)) != 500 {
		t.Fatal("wrong page size")
	}
	next := get("instruments/US-MSFT/history?cursor=" + page["nextCursor"].(string))
	if len(next["items"].([]any)) != 18 || next["nextCursor"] != nil {
		t.Fatal("cursor boundary")
	}
	t.Run("budget FX at the spending date", func(t *testing.T) {
		call("a", "GET", root+"budgets?month=2026-13", nil, 400)
		call("a", "GET", root+"budgets?scope=unknown", nil, 400)
		exec(`INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close) VALUES
		  ('FX-USD-EGP','test','raw','2022-02-01 15:00Z','2022-02-01','observed',15),
		  ('FX-USD-EGP','test','raw','2022-02-02 15:00Z','2022-02-02','manual',18),
		  ('FX-USD-EGP','test','raw','2022-02-03 15:00Z','2022-02-03','observed',17),
		  ('FX-USD-EGP','test','raw','2022-02-04 13:00Z','2022-02-04','removed',NULL)`)
		plan := call("a", "POST", "records", map[string]any{"kind": "budget", "name": "Food", "category": "Food", "amount": "100", "threshold": 50}, 200)["id"].(string)
		for _, day := range []string{"2022-02-01", "2022-02-03", "2022-02-04"} {
			call("a", "POST", "records", map[string]any{"kind": "expense", "name": "Market", "date": day, "amount": "1", "accountId": "checking", "category": "Food"}, 200)
		}
		progress := get("budgets?month=2022-02")["budgetProgress"].(map[string]any)[plan].(map[string]any)
		if progress["spent"] != "50.00" || progress["status"] != "warning" || progress["missing"] != float64(0) {
			t.Fatal(progress)
		}
		if len(get("budgets?month=2022-02&scope=household")["budgetProgress"].(map[string]any)) != 0 {
			t.Fatal("private budget exposed")
		}
		if len(call("b", "GET", root+"budgets?month=2022-02", nil, 200)["budgetProgress"].(map[string]any)) != 0 {
			t.Fatal("private budget exposed to another member")
		}
		exec(`INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close,opening,high,low,volume) VALUES
		  ('US-AAPL','fixture','raw','2022-01-31 05:00Z','2022-01-31','imported',11,10,12,9,40),
		  ('US-AAPL','fixture','raw','2022-02-02 05:00Z','2022-02-02','imported',10.03,10,12,9,52),
		  ('US-AAPL','fixture','raw','2022-02-04 05:00Z','2022-02-04','imported',10.31,10,12,9,70)`)
		path := "instruments/US-AAPL/history?from=2022-01-31&to=2022-02-04&currency="
		call("a", "GET", root+path+"CAD", nil, 400)
		data := get(path + "EGP")
		prices := data["items"].([]any)
		missing := data["missingFxDates"].([]any)
		if len(prices) != 2 || len(missing) != 1 || missing[0] != "2022-01-31" || data["candles"] != false || data["currency"] != "EGP" || data["nativeCurrency"] != "USD" {
			t.Fatal(data)
		}
		p := prices[0].(map[string]any)
		if p["nativeClose"] != "10.03" || p["close"] != "180.54" || p["fxRate"] != "18" || p["fxDate"] != "2022-02-02" || p["open"] != nil || p["volume"] != "52" || prices[1].(map[string]any)["close"] != "175.27" {
			t.Fatal(prices)
		}
		native := get(path + "USD")
		if native["candles"] != true || len(native["items"].([]any)) != 3 {
			t.Fatal("lost the native price history")
		}
	})
	t.Run("daily snapshots and corrections", func(t *testing.T) {
		day := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
		exec("UPDATE finance_history_start SET started=$1::date", day)
		exec(`INSERT INTO entries(id,owner,body) VALUES
		  ('prior','b','{"id":"prior","kind":"account","owner":"b","visibility":"household","currency":"EGP","amount":"100","subtype":"bank","version":1,"name":"New account"}')`)
		exec(`INSERT INTO finance_entry_versions(entry,body,recorded_at) SELECT id,body,$1::date FROM entries WHERE id='prior'`, day)
		exec(`UPDATE finance_snapshot_cursor SET next_day=$1`, day)
		advance := func(want bool) {
			t.Helper()
			if changed, err := syncdatamodel.SnapshotDay(&s, t.Context(), time.Now().UTC()); err != nil || changed != want {
				t.Fatalf("snapshot progression %v: %v", changed, err)
			}
		}
		lookup := func(actor, mode string, amount string, rev int) {
			t.Helper()
			data := call(actor, "GET", root+"valuation?as_of="+day+"&mode="+mode, nil, 200)
			if data["netWorth"] != amount || data["mode"] != mode || data["snapshotRevision"] != float64(rev) {
				t.Fatalf("snapshot mismatch %v", data)
			}
		}
		call("b", "GET", root+"valuation?mode=unknown", nil, 400)
		advance(true)
		advance(false)
		lookup("b", "recorded", "100.00", 1)
		lookup("b", "corrected", "100.00", 1)
		post := call("b", "POST", "records", map[string]string{"kind": "expense", "date": day, "accountId": "prior", "amount": "11.12", "name": "Backdated"}, 200)
		advance(true)
		advance(false)
		lookup("b", "recorded", "100.00", 1)
		lookup("b", "corrected", "88.88", 2)
		shared := call("a", "GET", root+"valuation?scope=household&mode=corrected&as_of="+day, nil, 200)
		if shared["netWorth"] != "88.88" || shared["eventIDs"] != nil || strings.Contains(string(integrationfixtures.MustEncodeSnapshot(t, shared)), post["id"].(string)) {
			t.Fatal("exposed private activity", shared)
		}
		count(`SELECT count(*) FROM finance_daily_snapshots WHERE member='b' AND scope='mine' AND mode='corrected' AND cardinality(event_ids)=2`, 1)
		exec(`UPDATE entries SET body=body||'{"visibility":"private","version":2}'::jsonb WHERE id='prior'`)
		// Even before recomputation, never read through a revoked share.
		if call("a", "GET", root+"valuation?scope=household&mode=corrected&as_of="+day, nil, 200)["netWorth"] != "0.00" {
			t.Fatal("revoked access returned an old snapshot")
		}
		advance(true)
		call("b", "DELETE", "records/"+post["id"].(string), nil, 200)
		advance(true)
		advance(false)
		// Changing another member's access leaves the owner's original
		// financial inputs unchanged, so no extra owner revision is created.
		count(`SELECT count(*) FROM finance_daily_snapshots WHERE member='b' AND scope='mine' AND mode='corrected' AND result->>'netWorth'='88.88'`, 1)
		lookup("b", "corrected", "100.00", 3)
		// A purchase reported a day late exchanges cash for a certificate.
		// Today's redemption must not zero out yesterday's principal.
		opened := call("b", "POST", root+"certificates", map[string]string{
			"name": "Deposit", "issuer": "Local bank", "amount": "40", "date": day,
			"endDate":   time.Now().UTC().AddDate(1, 0, 0).Format(time.DateOnly),
			"fundingId": "prior", "accountId": "prior", "rate": "5", "basis": "annual",
			"frequency": "monthly", "dayCount": "actual365", "visibility": "private",
		}, 200)
		id := opened["id"].(string)
		call("b", "POST", root+"certificates/"+id+"/redeem", map[string]any{
			"version": opened["version"], "interest": "1.00", "penalty": "0.25",
		}, 200)
		advance(true)
		advance(false)
		lookup("b", "recorded", "100.00", 1)
		lookup("b", "corrected", "100.00", 4)
		atOpening := call("b", "GET", root+"valuation?as_of="+day+"&mode=corrected", nil, 200)
		if atOpening["balances"].(map[string]any)["prior"] != "60.00" || atOpening["values"].(map[string]any)[id] != "40.00" {
			t.Fatal("backdated principal or cash mismatch", atOpening)
		}
		count(`SELECT count(*) FROM finance_daily_snapshots WHERE member='b' AND scope='mine' AND mode='corrected' AND cardinality(certificate_events)=1`, 1)
		if _, err := db.Exec("DELETE FROM finance_daily_snapshots"); err == nil {
			t.Fatal("snapshot history was mutable")
		}
	})
	exec("DELETE FROM household")
	if call("a", "GET", "status", nil, 200)["fresh"] != false {
		t.Fatal("reopened setup after loss of household")
	}
}
