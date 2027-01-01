package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lifeos/internal/finance"
)

type mockStocks func(*http.Request) (*http.Response, error)

func (fn mockStocks) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func stockResponse(code int, data string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data))}
}

func TestStockParsing(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"data":{"quotes":[{"ticker":"COMI","isin":"EGS60121C018","status":"active","price":127.225,"currency":"EGP","dataTime":"2026-12-13T14:20:12+02:00","tradeDate":"2026-12-13","stale":false}]}}}}`
	f := feed{egxKey: "test", client: &http.Client{Transport: mockStocks(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != egxURL || r.Header.Get("Authorization") != "Bearer test" || !strings.Contains(string(body), `"symbols":["COMI"]`) {
			t.Error("EGX request")
		}
		return stockResponse(200, "event: message\ndata: "+raw+"\n\n"), nil
	})}}
	prices, err := f.egxQuotes(t.Context(), []string{"COMI"})
	if err != nil || prices["COMI"].price != "127.225" || prices["COMI"].when.UTC().Hour() != 12 {
		t.Fatal(prices, err)
	}
	for _, pair := range [][2]string{{"EGP", "USD"}, {"EGS60121C018", "EGS60322C012"}, {"COMI", "TMGH"}, {"active", "inactive"}, {"false", "true"}, {"2026-12-13T", "2026-12-10T"}, {"127.225", "-3"}, {"127.225", "1e30"}} {
		q, _ := parseEGX([]byte(strings.Replace(raw, pair[0], pair[1], 1)), []string{"COMI"})
		if q["COMI"].valid(prices["COMI"].when) {
			t.Errorf("accepted invalid %v", pair)
		}
	}
	now := prices["COMI"].when
	for _, ts := range []time.Time{now.Add(10 * time.Minute), now.Add(-6 * 24 * time.Hour), {}} {
		if (marketPrice{"10", ts}).valid(now) {
			t.Error("invalid time accepted", ts)
		}
	}
	us := `{"symbol":"BRK-B","quote":{"symbol":"BRK-B","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":502.125,"regularMarketTime":"2026-12-11T21:00:00Z"}}`
	f.client.Transport = mockStocks(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != usURL+"BRK-B" || r.Header.Get("Authorization") != "" {
			t.Error("US request")
		}
		return stockResponse(200, us), nil
	})
	if p, err := f.usQuote(t.Context(), "BRK.B"); err != nil || p.price != "502.125" {
		t.Error(p, err)
	}
	us = strings.Replace(us, "USD", "CAD", 1)
	if _, err := f.usQuote(t.Context(), "BRK.B"); err == nil {
		t.Error("mismatched currency accepted")
	}
}

func TestVenueTime(t *testing.T) {
	for _, row := range []struct {
		market, instant string
		gap             time.Duration
	}{
		{"EGX", "2026-12-13T09:00:00Z", 15 * time.Minute},
		{"US", "2026-12-13T16:00:00Z", 6 * time.Hour},
		{"US", "2026-12-14T14:20:00Z", 10 * time.Minute},
		{"US", "2026-06-15T13:45:00Z", 15 * time.Minute},
		{"EGX", "2026-06-19T08:10:00Z", 6 * time.Hour},
	} {
		now, _ := time.Parse(time.RFC3339, row.instant)
		if nextStockCheck(now, row.market).Sub(now) != row.gap {
			t.Error(row)
		}
	}
}

func TestPricedPositions(t *testing.T) {
	entry := finance.Record{Kind: "stock", Market: "EGX", Name: "Company", Ticker: "comi.ca", Currency: "EGP", Quantity: "2.5", Price: "100", Date: "2026-01-01"}
	items, err := finance.Mutate(nil, "a", "EGP", "POST", "one", entry, nil)
	if err != nil || items[0].Ticker != "COMI" {
		t.Fatal(err)
	}
	entry.Ticker = "FAITA"
	if _, err = finance.Mutate(nil, "a", "EGP", "POST", "two", entry, nil); err == nil {
		t.Error("USD denominated EGX line accepted")
	}
	entry.Ticker = "COMI"
	entry.Currency = "USD"
	if _, err = finance.Mutate(nil, "a", "EGP", "POST", "two", entry, nil); err == nil {
		t.Error("currency")
	}
	entry.Market = "US"
	entry.Price = ""
	for _, bad := range []string{"../test", "A?x", "CA:ABC", "AAPL.CA", "A.B.C", ""} {
		entry.Ticker = bad
		if _, err = finance.Mutate(nil, "a", "EGP", "POST", "two", entry, nil); err == nil {
			t.Error(bad)
		}
	}
	entry.Ticker = "brk-b"
	items, err = finance.Mutate(items, "a", "EGP", "POST", "two", entry, nil)
	if err != nil || items[1].Ticker != "BRK.B" {
		t.Fatal(err)
	}
	rates := map[string]string{"USD": "50.5"}
	v := finance.Snapshot(items, "a", "mine", "EGP", rates)
	if v.Values["two"] != "" || v.NetWorth != "250.00" || v.StockQuotes["two"].Status != "pending" {
		t.Fatal(v)
	}
	prices := map[finance.Instrument]finance.StockQuote{
		items[0].Instrument(): {Status: "quoted", Price: "123.45"},
		items[1].Instrument(): {Status: "cached", Price: "2.5"},
	}
	v = finance.SnapshotWithQuotes(items, "a", "mine", "EGP", rates, prices)
	if v.NetWorth != "624.26" || v.Records[0].Price != "100" || v.Records[1].Price != "" {
		t.Fatal(v)
	}
	v = finance.SnapshotWithQuotes(items, "b", "mine", "EGP", rates, prices)
	if len(v.StockQuotes) != 0 || v.NetWorth != "0.00" {
		t.Fatal("hidden quotes", v)
	}
}

// Exercise the real SQL reservation path against TestHousehold's isolated schema.
func checkStockWorker(t *testing.T, s *server) {
	t.Helper()
	// The simulated feed grants retention rights, including late trades.
	t.Setenv("LEDGER_ARCHIVE_VENUES", "US")
	var count atomic.Int32
	var offline atomic.Bool
	f := feed{client: &http.Client{Transport: mockStocks(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		if offline.Load() {
			return stockResponse(429, ""), nil
		}
		if r.URL.String() != usURL+"AAPL" {
			return nil, errors.New("unexpected request")
		}
		return stockResponse(200, fmt.Sprintf(`{"symbol":"AAPL","quote":{"symbol":"AAPL","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":101.25,"regularMarketTime":%q}}`, time.Now().UTC().Format(time.RFC3339))), nil
	})}}
	done := make(chan error, 4)
	ctx := context.Background()
	for range 4 {
		go func() { done <- s.refreshStocks(ctx, f, "US") }()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if count.Load() != 1 {
		t.Fatal("duplicate provider requests", count.Load())
	}
	if _, err := s.db.Exec("UPDATE stock_limits SET next_batch=now();UPDATE stock_prices SET next_check=now()"); err != nil {
		t.Fatal(err)
	}
	offline.Store(true)
	if err := s.refreshStocks(ctx, f, "US"); !errors.Is(err, errBackoff) {
		t.Fatal("missing backoff", err)
	}
	if err := s.refreshStocks(ctx, f, "US"); err != nil || count.Load() != 2 {
		t.Fatal("backoff ignored", err)
	}
	// A delayed trade belongs in permanent history without replacing the
	// new one. Keep this provider-independent like the reservation check.
	delayed := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	f.client = &http.Client{Transport: mockStocks(func(r *http.Request) (*http.Response, error) {
		return stockResponse(200, fmt.Sprintf(`{"symbol":"AAPL","quote":{"symbol":"AAPL","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":99.99,"regularMarketTime":%q}}`, delayed.Format(time.RFC3339))), nil
	})}
	if _, err := s.db.Exec("UPDATE stock_limits SET next_batch=now();UPDATE stock_prices SET next_check=now()"); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshStocks(ctx, f, "US"); err != nil {
		t.Fatal(err)
	}
	var retained bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT FROM finance_prices WHERE listing='US-AAPL' AND observed_at=$1 AND close=99.99)", delayed).Scan(&retained); err != nil || !retained {
		t.Fatal("lost delayed quote", err)
	}
}

// Opt in locally only. CI never needs a provider credential.
func TestRealStockFeeds(t *testing.T) {
	if os.Getenv("LEDGER_TEST_MARKETS") != "1" {
		t.Skip("live data disabled")
	}
	f := feed{client: stockClient, egxKey: os.Getenv("EGX_API_KEY")}
	q, err := f.egxQuotes(t.Context(), []string{"COMI", "TMGH", "FAITA"})
	if err != nil || !q["COMI"].valid(time.Now()) || !q["TMGH"].valid(time.Now()) || q["FAITA"].price != "" {
		t.Fatal("expected two recent EGP listings and a rejected USD listing", err)
	}
	for _, symbol := range []string{"COMI", "TMGH"} {
		t.Log(symbol, q[symbol].when.UTC())
	}
	metals, asks, err := f.metals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range metalGrades {
		if !metals[key].valid(time.Now()) || !finance.ValidStockPrice(asks[key]) {
			t.Fatal("grade missing", key)
		}
		t.Log(key, metals[key].when.UTC())
	}
	var daily dailyUS
	for _, symbol := range []string{"AAPL", "BRK.B"} {
		us, err := f.usQuote(t.Context(), symbol)
		if errors.Is(err, errProviderDown) {
			us = daily.get(t.Context(), f.client, time.Now())[symbol]
			t.Log("Using US daily snapshot", symbol)
			err = nil
		}
		if err != nil || !us.valid(time.Now()) {
			t.Fatal(symbol, "missing valid US quote", err)
		}
		t.Log(symbol, us.when.UTC())
	}
}

func checkMetalWorker(t *testing.T, s *server) {
	t.Helper()
	var calls int
	f := feed{egxKey: "test", client: &http.Client{Transport: mockStocks(func(r *http.Request) (*http.Response, error) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "get_metals") || !strings.Contains(string(data), `"arguments":{}`) {
			t.Error("metal call should not send holdings")
		}
		return stockResponse(200, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"data":{"egypt":{
            "gold21k":{"buy":5000.25,"sell":5100.5,"dataTime":%q,"unit":"EGP/g","source":"isagha"},
            "silver925":{"buy":15,"sell":14,"dataTime":%q,"unit":"EGP/g","source":"isagha"}
        }}}}}`, time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))), nil
	})}}
	for range 2 {
		if err := s.refreshStocks(t.Context(), f, "METALS"); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM stock_prices WHERE market='METALS' AND price IS NOT NULL").Scan(&n); err != nil || n != 1 || calls != 1 {
		t.Fatal(n, calls, err)
	}
}

func TestDailyUS(t *testing.T) {
	var daily dailyUS
	calls := 0
	client := &http.Client{Transport: mockStocks(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.stocksscores.com/api/analysis/all" {
			t.Error("wrong snapshot URL")
		}
		return stockResponse(200, `[{"symbol":"BRK-B","latest":true,"quote":{"regularMarketPrice":17.156},"createdAt":"2026-12-13T15:00:00Z"},{"symbol":"OLD","latest":true,"quote":{"regularMarketPrice":100},"createdAt":"2024-07-01T15:00:00Z"}]`), nil
	})}
	now, _ := time.Parse(time.RFC3339, "2026-12-13T16:00:00Z")
	for range 2 {
		m := daily.get(t.Context(), client, now)
		if len(m) != 1 || m["BRK.B"].price != "17.156" || calls != 1 {
			t.Fatal("unexpected daily prices", m, calls)
		}
	}
}
