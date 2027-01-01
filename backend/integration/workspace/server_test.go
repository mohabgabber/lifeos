package workspace

import (
	"database/sql"
	"encoding/json"
	"lifeos/backend"
	financemodel "lifeos/backend/finance/model"
	identitymodel "lifeos/backend/identity/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"lifeos/backend/routing"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReceipt(t *testing.T) {
	r := financemodel.Extract("Market\n13/12/2026\nSubtotal 42.00\nTOTAL EGP 1,245.50")
	if r.Merchant != "Market" || r.Amount != "1245.50" || r.Date != "2026-12-13" {
		t.Fatal(r)
	}
	if financemodel.Extract("Example Market\nTOTAL EGP +0").Amount != "" || financemodel.Extract("TOTAL 0.00").Amount != "" {
		t.Fatal("zero OCR result should require review")
	}
	if financemodel.Extract("الإجمالي ١٢٣٫٤٥").Amount != "123.45" {
		t.Fatal("Arabic digits")
	}
}

func TestRates(t *testing.T) {
	q, err := routing.Quotes(strings.NewReader(`[{"base":"EGP","quote":"USD","rate":0.02},{"base":"USD","quote":"CNY","rate":3}]`), "EGP")
	if err != nil || q["USD"] != "50" || len(q) != 2 {
		t.Fatal(q, err)
	}
}

func TestHousehold(t *testing.T) {
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL")
	}
	t.Setenv("SMTP_ADDR", "")
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "check_" + platform.Digest(platform.RandomID())[:16]
	if _, err = admin.Exec("CREATE SCHEMA " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + name + " CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", name)
	u.RawQuery = query.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for range 2 {
		if err = backend.Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	s := platform.Server{Initialized: make(chan struct{}, 2), Db: db, Origin: "https://ledger.example", Secure: true, SetupKey: platform.RandomID(), Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://ledger.example/api/"+path, strings.NewReader(body))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("X-Client", "android")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	must := func(w *httptest.ResponseRecorder, code int) map[string]any {
		t.Helper()
		if w.Code != code {
			t.Fatalf("expected %d got %d: %.120s", code, w.Code, w.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !must(request("GET", "status", "", ""), 200)["fresh"].(bool) {
		t.Fatal("fresh install")
	}
	setup := `{"name":"Owner","email":"owner@example.org","household":"Home","password":"a-test-password","currency":"EGP","setupKey":"` + s.SetupKey + `"}`
	must(request("POST", "setup", "", strings.Replace(setup, s.SetupKey, "invalid", 1)), 403)
	result := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { result <- request("POST", "setup", "", setup) }()
	}
	a, b := <-result, <-result
	if a.Code != 200 {
		a, b = b, a
	}
	owner := must(a, 200)["token"].(string)
	must(b, 409)
	if len(s.Initialized) != 1 {
		t.Fatal("initial rates should be requested once")
	}
	if must(request("GET", "status", "", ""), 200)["fresh"].(bool) {
		t.Fatal("signup still open")
	}
	must(request("POST", "setup", "", setup), 409)
	must(request("GET", "state", "", ""), 401)
	invite := must(request("POST", "invites", owner, `{"email":"member@example.org"}`), 200)
	token := strings.Split(invite["link"].(string), "#join=")[1]
	join := `{"token":"` + token + `","name":"Member","password":"another-long-password"}`
	other := must(request("POST", "join", "", join), 200)["token"].(string)
	must(request("POST", "join", "", join), 400)
	must(request("POST", "invites", other, `{"email":"other@example.org"}`), 403)
	acct := `{"kind":"account","name":"Confidential","subtype":"bank","amount":"500","currency":"USD"}`
	id := must(request("POST", "records", owner, acct), 200)["id"].(string)
	must(request("POST", "rates", owner, `{"currency":"USD","rate":"50.50"}`), 200)
	st := must(request("GET", "state", owner, ""), 200)
	if st["netWorth"] != "25250.00" {
		t.Fatal(st["netWorth"])
	}
	hidden := must(request("GET", "state", other, ""), 200)
	if len(hidden["records"].([]any)) != 0 {
		t.Fatal("private account visible")
	}
	must(request("DELETE", "records/"+id, other, ""), 404)
	update := strings.TrimSuffix(acct, "}") + `,"visibility":"household","version":1}`
	must(request("PUT", "records/"+id, owner, update), 200)
	must(request("PUT", "records/"+id, owner, update), 409)
	if len(must(request("GET", "state", other, ""), 200)["records"].([]any)) != 1 {
		t.Fatal("missing shared account")
	}
	t.Run("careers private workspace", func(t *testing.T) {
		t.Setenv("LIFEOS_SECURITY_KEY", strings.Repeat("c", 40))
		post := func(op, member, body string) *httptest.ResponseRecorder {
			return request("POST", "v1/careers/"+op, member, body)
		}
		must(post("workspace", "", "{}"), 401)
		desk := must(post("workspace", owner, "{}"), 200)
		if len(desk["missions"].([]any)) != 36 || len(desk["series"].([]any)) != 6913 {
			t.Fatal("missing career data")
		}
		first := `{"key":"model","version":0,"content":"{\"fx\":52}"}`
		if must(post("document", owner, first), 200)["version"] != float64(1) {
			t.Fatal("file revision")
		}
		must(post("document", owner, first), 409)
		read := `{"key":"model"}`
		if must(post("document", owner, read), 200)["content"] != `{"fx":52}` {
			t.Fatal("document lost")
		}
		if must(post("document", other, read), 200)["content"] != "" {
			t.Fatal("private workbook disclosed")
		}
		submission := `{"id":"q01","answers":[2,0,1],"note":"Check the direction of both quotes."}`
		if must(post("submit", owner, submission), 200)["xp"] != float64(100) || must(post("submit", owner, submission), 200)["xp"] != float64(0) {
			t.Fatal("award replay")
		}
	})
	t.Run("stock pricing", func(t *testing.T) {
		t.Setenv("EGX_API_KEY", "")
		order := `{"kind":"stock","market":"US","ticker":"aapl","currency":"USD","name":"Private shares","date":"2026-01-01","quantity":"2","price":"10"}`
		sid := must(request("POST", "records", owner, order), 200)["id"].(string)
		dup := must(request("POST", "records", owner, order), 200)["id"].(string)
		pending := must(request("GET", "state", owner, ""), 200)
		if pending["values"].(map[string]any)[sid] != "1010.00" {
			t.Error("missing fallback")
		}
		integrationfixtures.CheckStockWorker(t, &s)
		priced := must(request("GET", "state", owner, ""), 200)
		quote := priced["stockQuotes"].(map[string]any)[sid].(map[string]any)
		if quote["price"] != "101.25" || quote["status"] != "cached" || priced["netWorth"] != "45702.50" {
			t.Fatal(quote, priced["netWorth"])
		}
		for _, res := range []*httptest.ResponseRecorder{request("GET", "state", other, ""), request("GET", "state?scope=household", owner, "")} {
			if len(must(res, 200)["stockQuotes"].(map[string]any)) != 0 || strings.Contains(res.Body.String(), "AAPL") {
				t.Error("private holding leaked")
			}
		}
		must(request("DELETE", "records/"+sid, owner, ""), 200)
		must(request("DELETE", "records/"+dup, owner, ""), 200)
		t.Setenv("EGX_API_KEY", "test")
		gold := `{"kind":"gold","market":"METALS","currency":"EGP","purity":"21k","quantity":"2.5","name":"Gold","date":"2026-01-01"}`
		gid := must(request("POST", "records", owner, gold), 200)["id"].(string)
		integrationfixtures.CheckMetalWorker(t, &s)
		state := must(request("GET", "state", owner, ""), 200)
		q := state["stockQuotes"].(map[string]any)[gid].(map[string]any)
		if len(state["stockQuotes"].(map[string]any)) != 1 || q["price"] != "5000.25" || q["sellPrice"] != "5100.5" || state["netWorth"] != "37750.63" {
			t.Fatal(q, state["netWorth"])
		}
		must(request("DELETE", "records/"+gid, owner, ""), 200)
	})
	mid := hidden["me"].(map[string]any)["id"].(string)
	ownerID := st["me"].(map[string]any)["id"].(string)
	must(request("DELETE", "members/"+ownerID, owner, ""), 404)
	must(request("DELETE", "members/"+mid, other, ""), 403)
	must(request("POST", "members/"+mid+"/reset", owner, "{}"), 400)
	privateID := must(request("POST", "records", other, acct), 200)["id"].(string)
	if len(must(request("GET", "state", owner, ""), 200)["records"].([]any)) != 1 {
		t.Fatal("member private record visible to owner")
	}
	var delivered string
	s.Deliver = func(email, subject, link string) bool {
		if email != "member@example.org" {
			t.Fatal("unexpected reset recipient")
		}
		delivered = strings.Split(link, "=")[1]
		return true
	}
	must(request("POST", "members/"+mid+"/reset", other, "{}"), 403)
	must(request("POST", "members/"+ownerID+"/reset", owner, "{}"), 404)
	reset := `{"currentPassword":"a-test-password","password":"fresh-password-one","confirmation":"fresh-password-one"}`
	must(request("POST", "members/"+mid+"/reset", "", reset), 401)
	must(request("POST", "members/"+mid+"/reset", owner, strings.Replace(reset, "a-test-password", "wrong-password", 1)), 400)
	confirmation := must(request("POST", "members/"+mid+"/reset", owner, reset), 200)
	if delivered != "" || confirmation["link"] != nil || confirmation["ok"] != true {
		t.Fatal("reset must be direct and private")
	}
	must(request("POST", "reset", "", reset), 404)
	must(request("GET", "state", other, ""), 401)
	other = must(request("POST", "login", "", `{"email":"member@example.org","password":"fresh-password-one"}`), 200)["token"].(string)
	rule := `{"name":"Dues","kind":"recurring","subtype":"expense","amount":"10","date":"2099-02-01","frequency":"monthly","accountId":"` + privateID + `"}`
	ruleID := must(request("POST", "records", other, rule), 200)["id"].(string)
	nextPath := "v1/finance/schedules/" + ruleID + "/next"
	skip := `{"version":1,"date":"2099-02-01","action":"skip"}`
	must(request("PUT", nextPath, owner, skip), 404)
	must(request("PUT", nextPath, other, `{"version":1,"date":"2099-02-01","action":"amount","amount":"0"}`), 400)
	must(request("PUT", nextPath, other, skip), 200)
	must(request("PUT", nextPath, other, skip), 409)
	must(request("PUT", nextPath, other, `{"version":2,"date":"2099-02-01","action":"amount","amount":"7.25"}`), 200)
	var changed bool
	if err = db.QueryRow("SELECT body->>'exceptionDate'='2099-02-01' AND body->>'exceptionAmount'='7.25' AND body->>'amount'='10' FROM entries WHERE id=$1", ruleID).Scan(&changed); err != nil || !changed {
		t.Fatal("one-time change not persisted separately from the rule", err)
	}
	must(request("PUT", nextPath, other, `{"version":3,"date":"2099-02-01","action":"reset"}`), 200)
	must(request("POST", "members/"+mid+"/reset", owner, reset), 200)
	must(request("DELETE", "members/"+mid, owner, ""), 200)
	var paused bool
	if err = db.QueryRow("SELECT (body->>'paused')::boolean FROM entries WHERE id=$1", ruleID).Scan(&paused); err != nil || !paused {
		t.Fatal("removed member still has an active schedule", err)
	}
	must(request("GET", "v1/finance/watchlists", other, ""), 401)
	must(request("POST", "reset", "", `{"token":"`+delivered+`","password":"fresh-password-two"}`), 404)
	must(request("POST", "members/"+mid+"/reset", owner, "{}"), 404)
	must(request("GET", "state", other, ""), 401)
	must(request("POST", "login", "", `{"email":"member@example.org","password":"fresh-password-one"}`), 401)
	activeMailer := s.Deliver
	s.Deliver = func(string, string, string) bool { return false }
	must(request("POST", "invites", owner, `{"email":"member@example.org"}`), 502)
	if len(must(request("GET", "state", owner, ""), 200)["invites"].([]any)) != 0 {
		t.Fatal("failed delivery left a live invitation")
	}
	s.Deliver = activeMailer
	again := must(request("POST", "invites", owner, `{"email":"member@example.org"}`), 200)
	if again["link"] != "" || again["sent"] != true {
		t.Fatal("reactivation token exposed")
	}
	newToken := delivered
	renewed := must(request("POST", "join", "", strings.Replace(join, token, newToken, 1)), 200)["token"].(string)
	if must(request("GET", "state", renewed, ""), 200)["me"].(map[string]any)["id"] != mid {
		t.Fatal("identity was not restored")
	}
	must(request("GET", "state", other, ""), 401)
	must(request("DELETE", "records/"+ruleID, renewed, ""), 200)
	must(request("DELETE", "records/"+privateID, renewed, ""), 200)
	t.Run("account history and older clients", func(t *testing.T) {
		original := `{"kind":"account","name":"Travel","subtype":"savings","provider":"Nile Bank","date":"2025-01-01","amount":"0","displayOrder":4,"visibility":"household"}`
		must(request("POST", "records", owner, strings.Replace(original, "2025-01-01", "2099-01-01", 1)), 400)
		key := must(request("POST", "records", owner, original), 200)["id"].(string)
		path := "v1/finance/accounts/" + key + "/archive"
		lookup := func(actor string) map[string]any {
			t.Helper()
			for _, row := range must(request("GET", "state", actor, ""), 200)["records"].([]any) {
				rec := row.(map[string]any)
				if rec["id"] == key {
					return rec
				}
			}
			t.Fatal("missing account")
			return nil
		}
		legacy := `{"kind":"account","name":"Trips","subtype":"savings","amount":"0","visibility":"household","version":1}`
		must(request("PUT", "records/"+key, owner, legacy), 200)
		account := lookup(owner)
		if account["provider"] != "Nile Bank" || account["displayOrder"] != float64(4) || account["date"] != "2025-01-01" {
			t.Fatal("metadata lost through legacy edit", account)
		}
		in := `{"kind":"income","name":"Entry","accountId":"` + key + `","amount":"5","date":"2025-01-01"}`
		must(request("POST", "records", owner, strings.Replace(in, "2025-01-01", "2024-12-31", 1)), 400)
		entry := must(request("POST", "records", owner, in), 200)["id"].(string)
		must(request("DELETE", "records/"+entry, owner, ""), 200)
		if err := backend.Migrate(db); err != nil {
			t.Fatal(err)
		}
		if lookup(owner)["hasHistory"] != true || lookup(renewed)["hasHistory"] != nil {
			t.Fatal("incorrect scope for history status")
		}
		must(request("DELETE", "records/"+key, owner, ""), 409)
		moved := strings.Replace(legacy, `"version":1`, `"version":2,"date":"2025-01-02"`, 1)
		must(request("PUT", "records/"+key, owner, moved), 400)
		archive := `{"version":2,"archived":true}`
		must(request("PUT", path, renewed, archive), 404)
		must(request("PUT", path, owner, archive), 200)
		must(request("POST", "records", owner, in), 400)
		if lookup(owner)["archived"] != true {
			t.Fatal("archive missing from state")
		}
		must(request("PUT", path, owner, `{"version":3,"archived":false}`), 200)
		must(request("POST", "records", owner, in), 200)
	})
	must(request("POST", "forgot", "", `{"email":"member@example.org"}`), 404)
	must(request("POST", "reset", "", `{"token":"old","password":"password-for-test"}`), 404)
	if err = identitymodel.ContainerReset(&s, t.Context(), "member@example.org", "password-for-test"); err != nil {
		t.Fatal(err)
	}
	must(request("GET", "state", renewed, ""), 401)
	must(request("POST", "logout", owner, "{}"), 200)
	must(request("GET", "state", owner, ""), 401)
	r := httptest.NewRequest(http.MethodPost, "https://ledger.example/api/login", nil)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	must(w, 403)
}
