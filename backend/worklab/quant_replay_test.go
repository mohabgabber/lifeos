package worklab

import (
	"fmt"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	worklabmodel "lifeos/backend/worklab/model"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWalkForwardEarlierFoldDoesNotSeeFuturePrices(t *testing.T) {
	points := make([]marketsmodel.HistoryPoint, 210)
	for i := range points {
		points[i] = marketsmodel.HistoryPoint{Date: fmt.Sprintf("%03d", i), Close: strconv.Itoa(100 + i%31)}
	}
	q := worklabmodel.QuantSpec{Fast: 4, Slow: 15, Delay: 2, Cost: 10, Slippage: 3}
	original, e := worklabmodel.WalkForward(points, q)
	if e != nil {
		t.Fatal(e)
	}
	for i := 105; i < len(points); i++ {
		points[i].Close = strconv.Itoa(980 - i)
	}
	perturbed, e := worklabmodel.WalkForward(points, q)
	if e != nil {
		t.Fatal(e)
	}
	f1, f2 := original["folds"].([]platform.Fields)[0], perturbed["folds"].([]platform.Fields)[0]
	if f1["model"] != f2["model"] || f1["trainReturn"] != f2["trainReturn"] || f1["trained"] != "103" || f1["from"] != "105" {
		t.Fatal(f1, f2)
	}
}

func TestOrderLagFeesAndTrailingStop(t *testing.T) {
	sim, e := worklabmodel.SimulateStrategy([]float64{1, 2, 3, 6, 8, 10, 9, 8, 8, 7, 7}, worklabmodel.QuantSpec{Strategy: "Trend", Fast: 2, Slow: 3, Delay: 2, Cost: 10, Slippage: 10, Stop: 5}, nil, 0)
	if e != nil || len(sim.Fills) != 2 || sim.Fills[0].Index != 4 || sim.Fills[1].Side != "Stop" || sim.Fills[1].Index != 8 || math.Abs(sim.Equity-.998*.998) > 1e-8 {
		t.Fatal(sim, e)
	}
}

func TestPrivateChartProviderBars(t *testing.T) {
	l, _ := marketsmodel.Identify("US-AAPL", "EGP")
	now := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	row := `{"symbol":"AAPL","timestamp":"2025-02-24T05:00:00Z","open":120.11,"high":121,"low":118,"close":120,"volume":2000.0}`
	prices, e := marketsmodel.ParseSample([]byte(row), l, now)
	if e != nil || len(prices) != 1 || prices[0].Date != "2025-02-24" || prices[0].Low != "118" {
		t.Fatal(prices, e)
	}
	for _, s := range []string{row + "\n" + row, strings.Replace(row, "AAPL", "NVDA", 1), strings.Replace(row, "118", "128", 1), strings.Replace(row, "05:", "07:", 1)} {
		if _, e = marketsmodel.ParseSample([]byte(s), l, now); e == nil {
			t.Fatal("invalid sample accepted")
		}
	}
	l = marketsmodel.Listing{Venue: "EGX", ISIN: "EG123", Kind: "stock", Zone: "Africa/Cairo"}
	raw := `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"data":{"isin":"EG123","bars":[{"date":"2025-01-19","open":20,"close":19,"high":21,"low":18,"volume":90}]}}}}`
	prices, e = marketsmodel.VerifiedEGXBars([]byte(raw), l, "raw", now)
	if e != nil || len(prices) != 1 || prices[0].Close != "19" {
		t.Fatal(prices, e)
	}
	l.ISIN = "OTHER"
	if _, e = marketsmodel.VerifiedEGXBars([]byte(raw), l, "raw", now); e == nil {
		t.Fatal("foreign ISIN accepted")
	}
}

func TestMarketDirectoryFiltersAmbiguity(t *testing.T) {
	raw := `{"status":"ok","data":[{"symbol":"X1","name":"Acme","mic_code":"XPAR","currency":"EUR"},{"symbol":"X1","name":"Other","mic_code":"XPAR","currency":"EUR"},{"symbol":"X2","name":"Metals","exchange":"LSE","currency":"GBp"},{"symbol":"../","name":"Bad","mic_code":"XPAR","currency":"EUR"}]}`
	d, e := marketsmodel.ParseDirectory(strings.NewReader(raw))
	if e != nil || len(d) != 1 || d["XLON-X2"].Currency != "GBX" {
		t.Fatal(d, e)
	}
}
