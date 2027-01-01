package finance

import (
	financemodel "lifeos/backend/finance/model"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/finance"
	marketsmodel "lifeos/backend/markets/model"
	systemmodel "lifeos/backend/system/model"
	"testing"
	"time"
)

func TestLifeOSFactorAndFX(t *testing.T) {
	// The six least significant digits of the RFC 6238 SHA-1 vector.
	secret := []byte("12345678901234567890")
	step, ok := identitymodel.MatchTOTP(secret, "287082", time.Unix(59, 0), -1)
	if !ok || step != 1 {
		t.Fatal("factor vector")
	}
	if _, ok = identitymodel.MatchTOTP(secret, "287082", time.Unix(59, 0), step); ok {
		t.Fatal("replayed factor")
	}
	l, _ := marketsmodel.Identify("FX-USD-EGP", "EGP")
	ticket := marketsmodel.BackfillTicket{Listing: l, BackfillRange: marketsmodel.BackfillRange{From: "2025-01-01", To: "2026-01-01", Basis: "raw"}}
	req, from, to, err := marketsmodel.BlendedRequest(t.Context(), ticket)
	if err != nil || req.URL.Query().Get("base") != "USD" || req.URL.Query().Get("quotes") != "EGP" {
		t.Fatal("incorrect rate orientation")
	}
	var p marketsmodel.BackfillPage
	marketsmodel.ParseBlended(marketsmodel.BlendedHistory(), ticket, []byte(`[{"date":"2025-01-01","base":"USD","quote":"EGP","rate":50.10}]`), time.Now(), from, to, &p)
	if p.Issue != "" || len(p.Bars) != 1 || p.Next == "" {
		t.Fatal("invalid exchange-rate page", p.Issue)
	}
}

func TestLifeOSPerformance(t *testing.T) {
	first := financemodel.ValuationRequest{View: finance.View{Values: map[string]string{"lot": "500.00"}}, Rates: map[string]string{"USD": "50"}}
	last := financemodel.ValuationRequest{Base: "EGP", View: finance.View{Values: map[string]string{"lot": "660.00"}}, Rates: map[string]string{"USD": "55"}}
	change, partial := systemmodel.PeriodChange(finance.Record{ID: "lot", Currency: "USD"}, &first, &last, nil, nil, "2026-09-01")
	if partial || change["priceChange"] != "110.00" || change["fxChange"] != "50.00" || change["result"] != "160.00" {
		t.Fatal(change)
	}
}
