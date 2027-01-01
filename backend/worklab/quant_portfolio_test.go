package worklab

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	worklabmodel "lifeos/backend/worklab/model"
	"math"
	"strings"
	"testing"
	"time"
)

func TestQuantBoundsAndConstantFactor(t *testing.T) {
	cases := [][][]float64{
		{{0, 0, 0}, {0, 2, 0}, {0, 0, 10}},
		{{0, 0, 0}, {0, 0, 0}, {0, 0, 0}},
		{{1, -1, 0}, {-1, 1, 0}, {0, 0, 1}},
	}
	for _, c := range cases {
		w := worklabmodel.OptimizeWeights(c, .15, .5)
		total := 0.
		for _, x := range w {
			if !worklabmodel.FiniteStudy(x) || x < .15 || x > .5 {
				t.Fatalf("outside constraints %v", w)
			}
			total += x
		}
		if math.Abs(total-1) > 1e-8 {
			t.Fatal(w)
		}
	}
	w := worklabmodel.OptimizeWeights([][]float64{{1, 0}, {0, 4}}, 0, 1)
	if math.Abs(w[0]-.8) > .00001 {
		t.Fatal(w)
	}
}

func TestQuantTrainingWindowDoesNotSeeHoldout(t *testing.T) {
	prices := [][]float64{}
	dates := []string{}
	spec := worklabmodel.QuantSpec{Assets: []string{"US-AAPL", "US-MSFT"}, Floor: 10, Cap: 90, Cost: 4}
	for i := 0; i < 101; i++ {
		prices = append(prices, []float64{1, 100 + float64(i%3)})
		dates = append(dates, fmt.Sprint(i))
	}
	a, e := worklabmodel.AnalyzeWeights(prices, dates, spec)
	if e != nil {
		t.Fatal(e)
	}
	prices[95][1] *= 3
	b, e := worklabmodel.AnalyzeWeights(prices, dates, spec)
	if e != nil {
		t.Fatal(e)
	}
	x := a["weights"].([]platform.Fields)
	y := b["weights"].([]platform.Fields)
	if x[0]["weight"] != y[0]["weight"] || a["strategy"] == b["strategy"] || a["trainEnd"] != "70" || a["start"] != "71" {
		t.Fatal("portfolio price leakage or misaligned holdout")
	}
	if _, ok := x[0]["beta"]; ok {
		t.Fatal("constant factor should not have a beta")
	}
	if _, e = json.Marshal(a); e != nil {
		t.Fatal(e)
	}
}

func TestPortfolioCSVRejectsMismatchedAssets(t *testing.T) {
	ids := []string{"US-AAPL", "US-MSFT"}
	raw := "date,US-AAPL,US-MSFT\n2025-02-03,123.45,203.6\n"
	rows, e := worklabmodel.PortfolioCSV(raw, ids)
	if e != nil || rows[0] != "date,close\n2025-02-03,123.45\n" {
		t.Fatal(rows, e)
	}
	for _, bad := range []string{strings.Replace(raw, "US-AAPL", "US-MSFT", 1), strings.Replace(raw, "123.45", "=1+2", 1), strings.Replace(raw, "203.6", "", 1)} {
		if _, e := worklabmodel.PortfolioCSV(bad, ids); e == nil {
			t.Fatal("unsafe CSV")
		}
	}
}

func TestWorldFeedValidatesExchangeAndUnits(t *testing.T) {
	l, ok := marketsmodel.MarketListing("XLON-HSBA", "EGP")
	if !ok || l.Currency != "GBX" || len(marketsmodel.GlobalListings) < 75 || len(marketsmodel.DigitalAssets) < 30 {
		t.Fatal("missing reference data")
	}
	sample := "{\"status\":\"ok\",\"meta\":{\"symbol\":\"HSBA\",\"mic_code\":\"XLON\",\"currency\":\"GBp\",\"interval\":\"1day\"},\"values\":[{\"datetime\":\"2025-01-03\"},{\"datetime\":\"2025-01-02\",\"open\":\"100\",\"high\":\"125\",\"low\":\"92\",\"close\":\"108\",\"volume\":\"10.0\"}]}"
	now := time.Date(2025, 1, 3, 15, 0, 0, 0, time.UTC)
	bars, e := marketsmodel.WorldCandles([]byte(sample), l, "adjusted", now)
	if e != nil || len(bars) != 1 || bars[0].Close != "108" {
		t.Fatal(bars, e)
	}
	for _, s := range []string{strings.Replace(sample, "GBp", "GBP", 1), strings.Replace(sample, "XLON", "XETR", 1), strings.Replace(sample, "125", "90", 1)} {
		if _, e := marketsmodel.WorldCandles([]byte(s), l, "raw", now); e == nil {
			t.Fatal("mismatched exchange, unit or candle")
		}
	}
}

func TestResearchStrategiesWaitForEntry(t *testing.T) {
	points := []marketsmodel.HistoryPoint{{Date: "01", Close: "10"}, {Date: "02", Close: "11"}, {Date: "03", Close: "12"}, {Date: "04", Close: "100"}, {Date: "05", Close: "100"}, {Date: "06", Close: "100"}}
	for _, name := range worklabmodel.StrategyNames {
		r, e := worklabmodel.Crossover(points, worklabmodel.QuantSpec{Strategy: name, Fast: 2, Slow: 3})
		if e != nil || r["strategy"].(float64) != 0 {
			t.Fatal(name, "signal captured same-close move", e)
		}
	}
}
