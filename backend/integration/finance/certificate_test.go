package finance

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	financemodel "lifeos/backend/finance/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const certificatesPath = "/api/v1/finance/certificates"

type certificateClient struct {
	*testing.T
	api http.Handler
}

type certificateResult struct {
	ID          string
	Status      string
	Version     int
	Certificate finance.Record
	Terms       finance.CertificateTerms
	Flows       []finance.CertificateFlow
	Balances    map[string]string
	NetWorth    string
}

func (c certificateClient) send(method, path, user, key string, body any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+user)
	r.Header.Set("X-Ledger", "1")
	r.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, r)
	return w
}

func (c certificateClient) check(w *httptest.ResponseRecorder, status int) certificateResult {
	c.Helper()
	if w.Code != status {
		c.Fatalf("wanted HTTP %d, received %d %s", status, w.Code, w.Body)
	}
	var result certificateResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		c.Fatal(err)
	}
	return result
}

func (c certificateClient) account(owner, amount string) string {
	c.Helper()
	record := finance.Record{Kind: "account", Subtype: "savings", Name: "Reserve", Currency: "EGP", Amount: amount, Visibility: "household"}
	return c.check(c.send("POST", "/api/records", owner, "", record), 200).ID
}

func (c certificateClient) terms(now time.Time) finance.CertificateTerms {
	return finance.CertificateTerms{Name: "Fixed deposit", Issuer: "Issuer", Amount: "1000", Date: now.Format(time.DateOnly), EndDate: now.AddDate(1, 0, 0).Format(time.DateOnly),
		FundingID: c.account("one", "1000"), AccountID: c.account("one", "0"), Rate: "12", Basis: "annual", Frequency: "annual", DayCount: "periodic", Visibility: "household"}
}

func TestCertificateDatabase(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	c := certificateClient{t, backend.Handler(&s)}
	now := time.Now().UTC()
	terms := c.terms(now)
	c.check(c.send("POST", certificatesPath, "one", "", terms), 400)
	c.check(c.send("POST", certificatesPath, "two", "buy", terms), 404)
	c.check(c.send("GET", certificatesPath+"/unknown", "one", "", nil), 404)
	later := terms
	later.Date = now.AddDate(0, 0, 1).Format(time.DateOnly)
	c.check(c.send("POST", certificatesPath, "one", "buy", later), 400)
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- c.send("POST", certificatesPath, "one", "buy", terms) }()
	}
	purchase := c.check(<-results, 200)
	if c.check(<-results, 200).ID != purchase.ID || purchase.Status != "active" || purchase.Version != 1 || purchase.Certificate.Amount != "1000" ||
		len(purchase.Flows) < 2 || purchase.Flows[0].Amount != "-1000" || purchase.Flows[0].Status != "posted" || purchase.Flows[1].Status != "projected" {
		t.Fatal("duplicate or invalid purchase", purchase)
	}
	c.check(c.send("POST", certificatesPath, "one", "buy", later), 409)
	c.check(c.send("POST", certificatesPath, "one", "second", terms), 409)
	endpoint := certificatesPath + "/" + purchase.ID
	// Like /api/state, the member view includes shared household records.
	c.check(c.send("GET", endpoint+"?scope=mine", "two", "", nil), 200)
	c.check(c.send("GET", endpoint+"?scope=household", "two", "", nil), 200)
	c.check(c.send("DELETE", "/api/records/"+purchase.ID, "one", "", nil), 409)
	c.check(c.send("PUT", "/api/records/"+purchase.ID+"."+terms.Date+".funding.fund", "one", "", nil), 409)
	for _, id := range []string{terms.FundingID, terms.AccountID} {
		c.check(c.send("PUT", "/api/v1/finance/accounts/"+id+"/archive", "one", "", map[string]any{"version": 1, "archived": true}), 400)
		c.check(c.send("DELETE", "/api/records/"+id+"?version=1", "one", "", nil), 400)
	}
	balance := func(payout, worth string) {
		t.Helper()
		state := c.check(c.send("GET", "/api/state", "one", "", nil), 200)
		if state.Balances[terms.FundingID] != "0.00" || state.Balances[terms.AccountID] != payout || state.NetWorth != worth {
			t.Fatal("wrong principal, payout or total", state)
		}
	}
	balance("0.00", "1000.00")
	redeem := financemodel.CertificateAction{Version: 1, Interest: "2.50", Penalty: "0.50"}
	c.check(c.send("POST", endpoint+"/redeem", "two", "close", redeem), 404)
	c.check(c.send("POST", endpoint+"/redeem", "one", "close", financemodel.CertificateAction{Version: 1, Penalty: "1001"}), 400)
	for range 2 {
		result := c.check(c.send("POST", endpoint+"/redeem", "one", "close", redeem), 200)
		if result.Version != 2 || result.Status != "redeemed" || result.Certificate.Amount != "0" || result.Terms.Amount != "1000" || len(result.Flows) != 2 || result.Flows[1].Amount != "1002" {
			t.Fatal("wrong redemption", result)
		}
	}
	c.check(c.send("POST", endpoint+"/redeem", "one", "again", redeem), 409)
	balance("1002.00", "1002.00")
	if _, err := db.Exec("UPDATE finance_certificate_event SET interest=42"); err == nil {
		t.Fatal("events can be overwritten")
	}
	if _, err := db.Exec("DELETE FROM entries WHERE body->>'sourceId'=$1", purchase.ID); err == nil {
		t.Fatal("movements can be deleted")
	}
	other := terms
	other.FundingID, other.AccountID, other.Visibility = c.account("two", "1000"), "", "private"
	otherID := c.check(c.send("POST", certificatesPath, "two", "buy", other), 200).ID
	c.check(c.send("GET", certificatesPath+"/"+otherID+"?scope=household", "one", "", nil), 404)
	c.check(c.send("GET", certificatesPath+"/"+otherID+"?scope=mine", "one", "", nil), 404)
}

func TestCertificateWorker(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	c := certificateClient{t, backend.Handler(&s)}
	now := time.Now().UTC()
	terms := c.terms(now)
	maturity := time.Date(now.Year()+1, now.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	if now.Day() < maturity.Day() {
		maturity = now.AddDate(1, 0, 0)
	}
	terms.EndDate = maturity.Format(time.DateOnly)
	purchase := c.check(c.send("POST", certificatesPath, "one", "open", terms), 200)
	endpoint := certificatesPath + "/" + purchase.ID
	run := func(day time.Time) {
		t.Helper()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err = tx.Exec("SELECT 1 FROM household FOR UPDATE"); err != nil {
			t.Fatal(err)
		}
		if err = financemodel.ProcessCertificates(&s, t.Context(), tx, day); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE members SET active=false WHERE id='one'"); err != nil {
		t.Fatal(err)
	}
	run(maturity)
	if err := backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE members SET active=true WHERE id='one'"); err != nil {
		t.Fatal(err)
	}
	run(maturity)
	paused := c.check(c.send("GET", endpoint, "one", "", nil), 200)
	if paused.Status != "active" || paused.Version != 2 || !paused.Certificate.Paused {
		t.Fatal("resumed without owner consent", paused)
	}
	c.check(c.send("POST", endpoint+"/resume", "one", "resume", financemodel.CertificateAction{Version: 2}), 200)
	renew := true
	c.check(c.send("POST", endpoint+"/renewal", "one", "renew", financemodel.CertificateAction{Version: 2, Renew: &renew}), 409)
	c.check(c.send("POST", endpoint+"/renewal", "one", "renew", financemodel.CertificateAction{Version: 3, Renew: &renew}), 200)
	run(maturity)
	run(maturity)
	renewed := c.check(c.send("GET", endpoint, "one", "", nil), 200)
	if renewed.Version != 5 || renewed.Status != "active" || len(renewed.Flows) != 3 || renewed.Flows[1].Kind != "renewal" || renewed.Flows[1].Amount != "120" || renewed.Flows[2].Status != "projected" {
		t.Fatal("renewal was not posted exactly once", renewed)
	}
	renew = false
	c.check(c.send("POST", endpoint+"/renewal", "one", "stop", financemodel.CertificateAction{Version: 5, Renew: &renew}), 200)
	end, err := time.Parse(time.DateOnly, renewed.Certificate.EndDate)
	if err != nil {
		t.Fatal(err)
	}
	run(end)
	run(end)
	if err = backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	closed := c.check(c.send("GET", endpoint, "one", "", nil), 200)
	if closed.Version != 7 || closed.Status != "matured" || closed.Certificate.Amount != "0" || len(closed.Flows) != 3 || closed.Flows[2].Amount != "1120" || closed.Flows[2].Status != "posted" {
		t.Fatal("maturity was not posted exactly once", closed)
	}
	for day, want := range map[string]string{now.AddDate(0, 0, -1).Format(time.DateOnly): "absent", terms.Date: "1000", terms.EndDate: "1000", renewed.Certificate.EndDate: "0"} {
		var got string
		if err = db.QueryRow("SELECT coalesce(finance_certificate_principal($1,$2)::text,'absent')", purchase.ID, day).Scan(&got); err != nil || got != want {
			t.Fatal(day, want, got, err)
		}
	}
	var paid string
	if err = db.QueryRow("SELECT sum((body->>'amount')::numeric)::text FROM entries WHERE body->>'accountId'=$1 AND body->>'kind'='income'", terms.AccountID).Scan(&paid); err != nil || paid != "1240" {
		t.Fatal("missing or duplicate payouts", paid, err)
	}
}
