package markets

import (
	"errors"
	"lifeos/backend/internal/finance"
	marketsmodel "lifeos/backend/markets/model"
	"os"
	"testing"
	"time"
)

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
		if marketsmodel.NextStockCheck(now, row.market).Sub(now) != row.gap {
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

// Opt in locally only. CI never needs a provider credential.
func TestRealStockFeeds(t *testing.T) {
	if os.Getenv("LEDGER_TEST_MARKETS") != "1" {
		t.Skip("live data disabled")
	}
	f := marketsmodel.Feed{Client: marketsmodel.StockClient, EgxKey: os.Getenv("EGX_API_KEY")}
	q, err := f.EgxQuotes(t.Context(), []string{"COMI", "TMGH", "FAITA"})
	if err != nil || !q["COMI"].Valid(time.Now()) || !q["TMGH"].Valid(time.Now()) || q["FAITA"].Price != "" {
		t.Fatal("expected two recent EGP listings and a rejected USD listing", err)
	}
	for _, symbol := range []string{"COMI", "TMGH"} {
		t.Log(symbol, q[symbol].When.UTC())
	}
	metals, asks, err := f.Metals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range marketsmodel.MetalGrades {
		if !metals[key].Valid(time.Now()) || !finance.ValidStockPrice(asks[key]) {
			t.Fatal("grade missing", key)
		}
		t.Log(key, metals[key].When.UTC())
	}
	var daily marketsmodel.DailyUS
	for _, symbol := range []string{"AAPL", "BRK.B"} {
		us, err := f.UsQuote(t.Context(), symbol)
		if errors.Is(err, marketsmodel.ErrProviderDown) {
			us = daily.Get(t.Context(), f.Client, time.Now())[symbol]
			t.Log("Using US daily snapshot", symbol)
			err = nil
		}
		if err != nil || !us.Valid(time.Now()) {
			t.Fatal(symbol, "missing valid US quote", err)
		}
		t.Log(symbol, us.When.UTC())
	}
}
