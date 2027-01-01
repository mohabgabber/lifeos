package finance

import (
	"testing"

	"github.com/shopspring/decimal"
)

func sampleCertificate() CertificateTerms {
	return CertificateTerms{Name: "Reserve", Issuer: "Issuer", Amount: "1000", Currency: "EGP", FundingID: "source", AccountID: "payout",
		Date: "2028-01-31", EndDate: "2028-04-30", Rate: "12", Basis: "annual", Frequency: "monthly", DayCount: "periodic", Visibility: "household"}
}

func sampleAccounts() []Record {
	return []Record{
		{ID: "source", Owner: "owner", Kind: "account", Currency: "EGP", Amount: "2000", Visibility: "household", Date: "2025-12-01"},
		{ID: "payout", Owner: "owner", Kind: "account", Currency: "EGP", Amount: "0", Visibility: "household", Date: "2025-12-01"},
	}
}

func newPosition(t *testing.T, terms CertificateTerms) CertificatePosition {
	t.Helper()
	p, err := NewCertificate(terms, sampleAccounts(), nil, "owner", "funded_123", terms.Date)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func checkFlowBalance(t *testing.T, events []CertificateFlow) {
	t.Helper()
	for _, e := range events {
		check := value(e.PrincipalDelta).Add(value(e.Amount)).Add(value(e.Penalty)).Sub(value(e.Interest))
		if !check.IsZero() {
			t.Fatal(e, check)
		}
	}
}

func TestCertificateFundedSchedule(t *testing.T) {
	for _, tc := range []struct {
		reinvest          bool
		coupon2, maturity string
	}{{false, "10", "1010"}, {true, "10.1", "1030.3"}} {
		terms := sampleCertificate()
		terms.Reinvest = tc.reinvest
		p := newPosition(t, terms)
		preview, err := p.Forecast()
		if err != nil || len(preview) != 3 || preview[0].Status != "projected" || preview[0].Date != "2028-02-29" ||
			preview[1].Date != "2028-03-31" || preview[1].Interest != tc.coupon2 || preview[2].Amount != tc.maturity {
			t.Fatal(tc, preview, err)
		}
		if p.Record.Amount != "1000" || p.Record.Version != 1 || p.Record.NextDate != "2028-02-29" {
			t.Fatal("forecast mutated position", p)
		}
		events, err := p.Due("2028-04-30")
		if err != nil || len(events) != 3 || events[2].Status != "posted" || p.Record.Amount != "0" || p.Record.NextDate != "" ||
			p.Status != "matured" || p.Terms.Amount != "1000" {
			t.Fatal(events, p, err)
		}
		checkFlowBalance(t, append([]CertificateFlow{p.Funding()}, events...))
		if again, err := p.Due("2028-12-01"); err != nil || len(again) > 0 {
			t.Fatal("maturity repeated", again, err)
		}
	}
}

func TestCertificateAccrualAndRedemption(t *testing.T) {
	terms := sampleCertificate()
	terms.Date, terms.EndDate = "2027-04-01", "2027-05-01"
	terms.Steps = []CertificateStep{{Date: "2027-04-16", Rate: "24"}}
	for policy, want := range map[string]string{"periodic": "15", "actual365": "14.79", "actual360": "15", "30E360": "15"} {
		terms.DayCount = policy
		p := newPosition(t, terms)
		events, err := p.Forecast()
		if err != nil || len(events) != 1 || events[0].Interest != want {
			t.Fatal(policy, events, err)
		}
		p = newPosition(t, terms)
		event, err := p.Redeem("2027-04-16", "3.25", "1.50")
		if err != nil || event.Principal != "0" || event.Interest != "3.25" || event.Amount != "1001.75" || event.ExpectedInterest == event.Interest {
			t.Fatal(policy, event, err)
		}
		checkFlowBalance(t, []CertificateFlow{event})
	}
	terms = sampleCertificate()
	terms.Basis, terms.Frequency, terms.Rate = "monthly", "annual", "1.5"
	terms.Date, terms.EndDate = "2028-02-29", "2029-02-28"
	p := newPosition(t, terms)
	if pay, err := p.Due("2029-02-28"); err != nil || len(pay) != 1 || pay[0].Amount != "1180" {
		t.Fatal(pay, err)
	}
	terms.Date, terms.EndDate, terms.DayCount = "2026-01-10", "2026-01-25", "actual360"
	p = newPosition(t, terms)
	if pay, err := p.Due("2026-01-25"); err != nil || len(pay) != 1 || pay[0].Amount != "1007.5" {
		t.Fatal(pay, err)
	}
}

func TestCertificateRenewalAndTermGuards(t *testing.T) {
	terms := sampleCertificate()
	terms.Renew = true
	terms.EndDate = "2028-02-29"
	p := newPosition(t, terms)
	rows, err := p.Due("2028-03-31")
	if err != nil || len(rows) != 2 || rows[1].Kind != "renewal" || p.Record.Amount != "1000" || p.Record.EndDate != "2028-04-30" || p.Record.NextDate != "2028-04-30" {
		t.Fatal(p, rows, err)
	}
	p.Terms.Renew = false
	events, err := p.Due("2028-04-30")
	if err != nil || len(events) != 1 || !value(events[0].Principal).Equal(decimal.Zero) {
		t.Fatal(events, err)
	}
	for _, change := range []func(*CertificateTerms, []Record){
		func(t *CertificateTerms, _ []Record) { t.Issuer = " " },
		func(t *CertificateTerms, _ []Record) { t.Rate = "1e9" },
		func(t *CertificateTerms, _ []Record) { t.Amount = "0.001" },
		func(t *CertificateTerms, _ []Record) { t.Date = "2028-02-01" },
		func(t *CertificateTerms, _ []Record) { t.Basis = "weekly" },
		func(t *CertificateTerms, _ []Record) { t.DayCount = "unknown" },
		func(t *CertificateTerms, _ []Record) {
			t.Steps = []CertificateStep{{"2028-02-01", "12"}, {"2028-02-01", "13"}}
		},
		func(t *CertificateTerms, _ []Record) { t.Steps = []CertificateStep{{t.EndDate, "5"}} },
		func(t *CertificateTerms, _ []Record) { t.Steps = make([]CertificateStep, 21) },
		func(_ *CertificateTerms, a []Record) { a[1].Owner = "other" },
		func(_ *CertificateTerms, a []Record) { a[0].Archived = true },
		func(_ *CertificateTerms, a []Record) { a[1].Date = "2028-02-10" },
		func(_ *CertificateTerms, a []Record) { a[0].Visibility = "private" },
		func(_ *CertificateTerms, a []Record) { a[1].Currency = "USD" },
	} {
		x, a := terms, sampleAccounts()
		change(&x, a)
		if _, err := NewCertificate(x, a, nil, "owner", "test", terms.Date); err == nil {
			t.Fatal("invalid terms accepted", x, a)
		}
	}
}
