package markets

import (
	"io"
	integrationfixtures "lifeos/backend/integration/fixtures"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStockParsing(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"data":{"quotes":[{"ticker":"COMI","isin":"EGS60121C018","status":"active","price":127.225,"currency":"EGP","dataTime":"2026-12-13T14:20:12+02:00","tradeDate":"2026-12-13","stale":false}]}}}}`
	f := marketsmodel.Feed{EgxKey: "test", Client: &http.Client{Transport: integrationfixtures.MockStocks(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != marketsmodel.EgxURL || r.Header.Get("Authorization") != "Bearer test" || !strings.Contains(string(body), `"symbols":["COMI"]`) {
			t.Error("EGX request")
		}
		return integrationfixtures.StockResponse(200, "event: message\ndata: "+raw+"\n\n"), nil
	})}}
	prices, err := f.EgxQuotes(t.Context(), []string{"COMI"})
	if err != nil || prices["COMI"].Price != "127.225" || prices["COMI"].When.UTC().Hour() != 12 {
		t.Fatal(prices, err)
	}
	for _, pair := range [][2]string{{"EGP", "USD"}, {"EGS60121C018", "EGS60322C012"}, {"COMI", "TMGH"}, {"active", "inactive"}, {"false", "true"}, {"2026-12-13T", "2026-12-10T"}, {"127.225", "-3"}, {"127.225", "1e30"}} {
		q, _ := marketsmodel.ParseEGX([]byte(strings.Replace(raw, pair[0], pair[1], 1)), []string{"COMI"})
		if q["COMI"].Valid(prices["COMI"].When) {
			t.Errorf("accepted invalid %v", pair)
		}
	}
	now := prices["COMI"].When
	for _, ts := range []time.Time{now.Add(10 * time.Minute), now.Add(-6 * 24 * time.Hour), {}} {
		if (marketsmodel.MarketPrice{Price: "10", When: ts}).Valid(now) {
			t.Error("invalid time accepted", ts)
		}
	}
	us := `{"symbol":"BRK-B","quote":{"symbol":"BRK-B","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":502.125,"regularMarketTime":"2026-12-11T21:00:00Z"}}`
	f.Client.Transport = integrationfixtures.MockStocks(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != marketsmodel.UsURL+"BRK-B" || r.Header.Get("Authorization") != "" {
			t.Error("US request")
		}
		return integrationfixtures.StockResponse(200, us), nil
	})
	if p, err := f.UsQuote(t.Context(), "BRK.B"); err != nil || p.Price != "502.125" {
		t.Error(p, err)
	}
	us = strings.Replace(us, "USD", "CAD", 1)
	if _, err := f.UsQuote(t.Context(), "BRK.B"); err == nil {
		t.Error("mismatched currency accepted")
	}
}

func TestDailyUS(t *testing.T) {
	var daily marketsmodel.DailyUS
	calls := 0
	client := &http.Client{Transport: integrationfixtures.MockStocks(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.stocksscores.com/api/analysis/all" {
			t.Error("wrong snapshot URL")
		}
		return integrationfixtures.StockResponse(200, `[{"symbol":"BRK-B","latest":true,"quote":{"regularMarketPrice":17.156},"createdAt":"2026-12-13T15:00:00Z"},{"symbol":"OLD","latest":true,"quote":{"regularMarketPrice":100},"createdAt":"2024-07-01T15:00:00Z"}]`), nil
	})}
	now, _ := time.Parse(time.RFC3339, "2026-12-13T16:00:00Z")
	for range 2 {
		m := daily.Get(t.Context(), client, now)
		if len(m) != 1 || m["BRK.B"].Price != "17.156" || calls != 1 {
			t.Fatal("unexpected daily prices", m, calls)
		}
	}
}
