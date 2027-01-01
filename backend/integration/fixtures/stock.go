package fixtures

import (
	"context"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	"lifeos/backend/markets"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type MockStocks func(*http.Request) (*http.Response, error)

func (fn MockStocks) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func StockResponse(code int, data string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data))}
}

// Exercise the real SQL reservation path against TestHousehold's isolated schema.
func CheckStockWorker(t *testing.T, s *platform.Server) {
	t.Helper()
	// The simulated feed grants retention rights, including late trades.
	t.Setenv("LEDGER_ARCHIVE_VENUES", "US")
	var count atomic.Int32
	var offline atomic.Bool
	f := marketsmodel.Feed{Client: &http.Client{Transport: MockStocks(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		if offline.Load() {
			return StockResponse(429, ""), nil
		}
		if r.URL.String() != marketsmodel.UsURL+"AAPL" {
			return nil, errors.New("unexpected request")
		}
		return StockResponse(200, fmt.Sprintf(`{"symbol":"AAPL","quote":{"symbol":"AAPL","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":101.25,"regularMarketTime":%q}}`, time.Now().UTC().Format(time.RFC3339))), nil
	})}}
	done := make(chan error, 4)
	ctx := context.Background()
	for range 4 {
		go func() { done <- markets.RefreshStocks(s, ctx, f, "US") }()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if count.Load() != 1 {
		t.Fatal("duplicate provider requests", count.Load())
	}
	if _, err := s.Db.Exec("UPDATE stock_limits SET next_batch=now();UPDATE stock_prices SET next_check=now()"); err != nil {
		t.Fatal(err)
	}
	offline.Store(true)
	if err := markets.RefreshStocks(s, ctx, f, "US"); !errors.Is(err, marketsmodel.ErrBackoff) {
		t.Fatal("missing backoff", err)
	}
	if err := markets.RefreshStocks(s, ctx, f, "US"); err != nil || count.Load() != 2 {
		t.Fatal("backoff ignored", err)
	}
	// A delayed trade belongs in permanent history without replacing the
	// new one. Keep this provider-independent like the reservation check.
	delayed := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	f.Client = &http.Client{Transport: MockStocks(func(r *http.Request) (*http.Response, error) {
		return StockResponse(200, fmt.Sprintf(`{"symbol":"AAPL","quote":{"symbol":"AAPL","market":"us_market","currency":"USD","quoteType":"EQUITY","regularMarketPrice":99.99,"regularMarketTime":%q}}`, delayed.Format(time.RFC3339))), nil
	})}
	if _, err := s.Db.Exec("UPDATE stock_limits SET next_batch=now();UPDATE stock_prices SET next_check=now()"); err != nil {
		t.Fatal(err)
	}
	if err := markets.RefreshStocks(s, ctx, f, "US"); err != nil {
		t.Fatal(err)
	}
	var retained bool
	if err := s.Db.QueryRow("SELECT EXISTS(SELECT FROM finance_prices WHERE listing='US-AAPL' AND observed_at=$1 AND close=99.99)", delayed).Scan(&retained); err != nil || !retained {
		t.Fatal("lost delayed quote", err)
	}
}

func CheckMetalWorker(t *testing.T, s *platform.Server) {
	t.Helper()
	var calls int
	f := marketsmodel.Feed{EgxKey: "test", Client: &http.Client{Transport: MockStocks(func(r *http.Request) (*http.Response, error) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "get_metals") || !strings.Contains(string(data), `"arguments":{}`) {
			t.Error("metal call should not send holdings")
		}
		return StockResponse(200, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"data":{"egypt":{
            "gold21k":{"buy":5000.25,"sell":5100.5,"dataTime":%q,"unit":"EGP/g","source":"isagha"},
            "silver925":{"buy":15,"sell":14,"dataTime":%q,"unit":"EGP/g","source":"isagha"}
        }}}}}`, time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))), nil
	})}}
	for range 2 {
		if err := markets.RefreshStocks(s, t.Context(), f, "METALS"); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.Db.QueryRow("SELECT COUNT(*) FROM stock_prices WHERE market='METALS' AND price IS NOT NULL").Scan(&n); err != nil || n != 1 || calls != 1 {
		t.Fatal(n, calls, err)
	}
}
