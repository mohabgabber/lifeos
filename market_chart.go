package main

import (
	"context"
	"encoding/json"
	"github.com/shopspring/decimal"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Short-lived display cache only. Keep vendor observations out of private
// snapshots when the household does not hold an archival entitlement.
type egxBar struct {
	Date                                                               string
	Open, High, Low, Close, AdjOpen, AdjHigh, AdjLow, AdjClose, Volume json.Number
	AdjustmentPending, RawPending                                      bool
}

var liveCharts = struct {
	sync.Mutex
	cache                map[string]chartCache
	resume, sampleResume time.Time
}{cache: map[string]chartCache{}}

type chartCache struct {
	data    []historyPoint
	expires time.Time
}

func verifiedEGXBars(raw []byte, l listing, basis string, now time.Time) ([]historyPoint, error) {
	d, e := decodeEGX(raw)
	if e != nil || d.ISIN != l.ISIN || l.ISIN == "" || l.Venue != "EGX" || len(d.Bars) > 500 {
		return nil, errQuote
	}
	var csv strings.Builder
	csv.WriteString("date,open,high,low,close,volume\n")
	for _, x := range d.Bars {
		if !marketDate(x.Date) {
			return nil, errQuote
		}
		if basis == "adjusted" {
			if x.AdjustmentPending {
				continue
			}
			x.Open, x.High, x.Low, x.Close = x.AdjOpen, x.AdjHigh, x.AdjLow, x.AdjClose
		} else if x.RawPending {
			continue
		}
		if x.Close == "" {
			continue
		}
		row := []string{x.Open.String(), x.High.String(), x.Low.String(), x.Close.String(), x.Volume.String()}
		for _, v := range row {
			if len(v) > 36 || strings.Trim(v, "0123456789.") != "" {
				return nil, errQuote
			}
		}
		csv.WriteString(x.Date + "," + strings.Join(row, ",") + "\n")
	}
	bars, e := parseBars(barImport{Basis: basis, Source: "EGX MCP", CSV: csv.String()}, l, now)
	if e != nil {
		return nil, e
	}
	for i := range bars {
		bars[i].Source = "EGX MCP · " + basis
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

func recentEGX(ctx context.Context, l listing, q quantSpec) ([]historyPoint, string) {
	key := os.Getenv("EGX_API_KEY")
	if key == "" {
		return nil, "EGX history needs a configured server feed. You can use your own daily CSV."
	}
	now := time.Now()
	zone, e := time.LoadLocation(l.Zone)
	if e != nil {
		return nil, "Exchange clock unavailable."
	}
	to := now.In(zone).AddDate(0, 0, -1)
	if q.To != "" && q.To < to.Format(time.DateOnly) {
		to, _ = time.ParseInLocation(time.DateOnly, q.To, zone)
	}
	id := l.ISIN + "/" + to.Format(time.DateOnly) + "/" + q.Basis
	liveCharts.Lock()
	v, ok := liveCharts.cache[id]
	if ok && now.Before(v.expires) {
		liveCharts.Unlock()
		return slices.Clone(v.data), ""
	}
	if now.Before(liveCharts.resume) {
		liveCharts.Unlock()
		return nil, "The EGX feed is cooling down. Retry shortly."
	}
	liveCharts.resume = now.Add(2 * time.Second)
	liveCharts.Unlock()
	f := feed{client: stockClient, egxKey: key}
	limited, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, e := f.egxTool(limited, "get_price_history", fields{"symbol": l.ISIN, "from": to.AddDate(0, -18, 0).Format(time.DateOnly), "to": to.Format(time.DateOnly), "series": q.Basis})
	if e == errBackoff {
		liveCharts.Lock()
		liveCharts.resume = time.Now().Add(time.Minute)
		liveCharts.Unlock()
	}
	if e != nil {
		return nil, "EGX history is temporarily unavailable. Try again or attach a CSV."
	}
	bars, e := verifiedEGXBars(raw, l, q.Basis, now)
	if e != nil {
		return nil, "No verified candles returned. Try the other price basis or use a CSV."
	}
	liveCharts.Lock()
	if len(liveCharts.cache) >= 96 {
		for k := range liveCharts.cache {
			delete(liveCharts.cache, k)
			break
		}
	}
	liveCharts.cache[id] = chartCache{slices.Clone(bars), now.Add(15 * time.Minute)}
	liveCharts.Unlock()
	return bars, ""
}

// Keyless sample for household research only. Never copy these bars to the
// valuation ledger or a public export. International proxies are explicitly
// labeled as bids on CFDs, with no exchange volume or saved snapshot.
func sampleCode(l listing) (string, string, string) {
	if l.Kind != "stock" || !vendorSymbol.MatchString(l.Ticker) {
		return "", "", ""
	}
	if (l.Venue == "US" || l.Venue == "XNAS" || l.Venue == "XNYS") && l.Currency == "USD" {
		return "us", l.Ticker, "Market History · US daily"
	}
	meta := map[string][2]string{
		"XTKS": {"JP", "JPY"}, "XJPX": {"JP", "JPY"}, "XHKG": {"HK", "HKD"}, "XLON": {"GB", "GBX"}, "XSWX": {"CH", "CHF"},
		"XPAR": {"FR", "EUR"}, "XMAD": {"ES", "EUR"}, "XMIL": {"IT", "EUR"}, "XBRU": {"BE", "EUR"},
	}[l.Venue]
	if meta[0] == "" || meta[1] != l.Currency {
		return "", "", ""
	}
	return "global", l.Ticker + "." + meta[0], "Market History · CFD bid proxy"
}
func parseSample(data []byte, l listing, now time.Time) ([]historyPoint, error) {
	_, symbol, source := sampleCode(l)
	zone, e := time.LoadLocation(l.Zone)
	if e != nil || symbol == "" {
		return nil, errQuote
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	var csv strings.Builder
	csv.WriteString("date,open,high,low,close,volume\n")
	for n := 0; ; n++ {
		var row struct {
			Symbol                 string
			Timestamp              time.Time
			Open, High, Low, Close json.Number
			Gap                    bool `json:"is_gap"`
			Fill                   int  `json:"gap_fill_method"`
		}
		e := dec.Decode(&row)
		if e == io.EOF {
			break
		}
		if e != nil || n >= 100 || row.Symbol != symbol || row.Timestamp.IsZero() || row.Timestamp.After(now) {
			return nil, errQuote
		}
		if row.Gap || row.Fill != 0 {
			continue
		}
		t := row.Timestamp.In(zone)
		if t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 {
			return nil, errQuote
		}
		if t.Format(time.DateOnly) >= now.In(zone).Format(time.DateOnly) {
			continue
		}
		csv.WriteString(t.Format(time.DateOnly))
		for _, num := range []json.Number{row.Open, row.High, row.Low, row.Close} {
			if len(num) > 36 || strings.Trim(num.String(), "0123456789.") != "" {
				return nil, errQuote
			}
			x, e := decimal.NewFromString(num.String())
			if e != nil {
				return nil, errQuote
			}
			csv.WriteString("," + x.Round(8).String())
		}
		csv.WriteString(",\n")
	}
	bars, e := parseBars(barImport{Basis: "raw", CSV: csv.String(), Source: source}, l, now)
	if e != nil {
		return nil, e
	}
	for i := range bars {
		bars[i].Source = source
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}
func sampleHistory(ctx context.Context, l listing) ([]historyPoint, string) {
	dataset, symbol, _ := sampleCode(l)
	if dataset == "" || os.Getenv("LIFEOS_MARKET_SAMPLES") == "0" {
		return nil, ""
	}
	now := time.Now()
	id := "sample/" + dataset + "/" + symbol
	liveCharts.Lock()
	v, ok := liveCharts.cache[id]
	if ok && now.Before(v.expires) {
		liveCharts.Unlock()
		return slices.Clone(v.data), ""
	}
	if now.Before(liveCharts.sampleResume) {
		liveCharts.Unlock()
		return nil, "The sample provider is cooling down. Retry shortly."
	}
	liveCharts.sampleResume = now.Add(2 * time.Second)
	liveCharts.Unlock()
	limited, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(limited, http.MethodGet, "https://getmarkethistory.com/api/v1/bars/stocks/"+dataset+"/"+url.PathEscape(symbol)+"/1d", nil)
	if e != nil {
		return nil, "Daily prices unavailable."
	}
	res, e := stockClient.Do(req)
	if e != nil {
		return nil, "Daily samples are unavailable. Retry or use a CSV."
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		liveCharts.Lock()
		liveCharts.sampleResume = time.Now().Add(15 * time.Minute)
		liveCharts.Unlock()
		return nil, "Daily sample limit reached. Use a CSV or try again later."
	}
	if res.StatusCode != 200 {
		return nil, "This provider has no available sample for this symbol. Try your own CSV."
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil || len(raw) >= 1<<20 {
		return nil, "Incomplete sample."
	}
	bars, e := parseSample(raw, l, now)
	if e != nil {
		return nil, "No verified daily sample. Use a CSV for this symbol."
	}
	liveCharts.Lock()
	if len(liveCharts.cache) >= 96 {
		for k := range liveCharts.cache {
			delete(liveCharts.cache, k)
			break
		}
	}
	liveCharts.cache[id] = chartCache{slices.Clone(bars), now.Add(30 * time.Minute)}
	liveCharts.Unlock()
	return bars, ""
}
func fillMarketChart(a appRequest, l listing, q quantSpec, out map[string]any) error {
	if q.CSV != "" {
		return nil
	}
	prices := []listing{l}
	if e := latestQuotes(a.ctx, a.tx, "", prices); e != nil {
		return e
	}
	out["instrument"] = prices[0]
	bars := out["items"].([]historyPoint)
	if l.Venue == "EGX" && (len(bars) < 2 || q.Interval == "day" && (len(bars) < 120 || bars[len(bars)-1].Open == "")) {
		data, msg := recentEGX(a.ctx, l, q)
		data = slices.DeleteFunc(data, func(p historyPoint) bool { return q.From != "" && p.Date < q.From || q.To != "" && p.Date > q.To })
		data = rollupMarketSessions(data, l, q.Interval, time.Now())
		if len(data) > len(bars) || len(data) >= 2 && bars[len(bars)-1].Open == "" && data[len(data)-1].Date >= bars[len(bars)-1].Date {
			bars = data
			out["items"] = bars
			if !archiveQuotes("EGX") {
				out["viewOnly"] = true
				if q.Save {
					return bad("This EGX feed is view-only. Use an authorized CSV to save experiments.")
				}
			}
		} else if msg != "" {
			out["historyNotice"] = msg
		}
	}
	if q.Basis == "raw" && (len(bars) < 2 || len(bars) < 30 && bars[len(bars)-1].Open == "") && l.Kind == "stock" && l.Venue != "EGX" {
		data, msg := sampleHistory(a.ctx, l)
		data = slices.DeleteFunc(data, func(p historyPoint) bool { return q.From != "" && p.Date < q.From || q.To != "" && p.Date > q.To })
		data = rollupMarketSessions(data, l, q.Interval, time.Now())
		if len(data) > len(bars) && (len(bars) < 2 || data[len(data)-1].Date >= bars[len(bars)-1].Date) {
			out["items"] = data
			bars = data
			out["viewOnly"] = true
			if q.Save {
				return bad("Display-only sample. Attach your own CSV to save this experiment.")
			}
			if dataset, _, _ := sampleCode(l); dataset == "global" {
				out["historyNotice"] = "Indicative CFD bid prices from SWFX. Exchange trades and volume are unavailable for this sample."
			}
		} else if msg != "" && len(bars) < 2 {
			out["historyNotice"] = msg
		}
	}
	if len(bars) < 2 && out["historyNotice"] == nil {
		if q.Interval != "day" || q.From != "" || q.To != "" {
			out["historyNotice"] = "This window has fewer than two observations. Widen the dates or use daily prices."
		} else if q.Basis == "adjusted" {
			out["historyNotice"] = "Adjusted prices unavailable. Switch to raw or attach an adjusted CSV."
		} else {
			out["historyNotice"] = "A quote is a single observation. Load daily prices or attach your own CSV to see a trend."
		}
	}
	return nil
}

// Aggregate the observed trading sessions without filling missing days,
// volume, or OHLC values. Date is always the last actual trading day,
// particularly important when replay advances across an exchange holiday.
func rollupMarketSessions(input []historyPoint, l listing, period string, now time.Time) []historyPoint {
	if period == "day" || len(input) == 0 {
		return input
	}
	var out []historyPoint
	bucket := ""
	days := []string{}
	flush := func() {
		if len(out) > 0 {
			x := &out[len(out)-1]
			x.Partial = x.Partial || incompletePeriod(l, bucket, period, strings.Join(days, ","), now)
		}
	}
	for _, p := range input {
		d, e := time.Parse(time.DateOnly, p.Date)
		if e != nil {
			return nil
		}
		key := p.Date[:7] + "-01"
		if period == "week" {
			first := time.Monday
			if l.Venue == "EGX" {
				first = time.Sunday
			}
			key = d.AddDate(0, 0, -int((d.Weekday()+7-first)%7)).Format(time.DateOnly)
		}
		if key != bucket {
			flush()
			bucket = key
			days = []string{p.Date}
			out = append(out, p)
			continue
		}
		days = append(days, p.Date)
		x := &out[len(out)-1]
		x.Date, x.At, x.Close, x.Sell = p.Date, p.At, p.Close, p.Sell
		x.Revision = max(x.Revision, p.Revision)
		x.Partial = x.Partial || p.Partial
		if x.Source != p.Source {
			x.Source = "Multiple sources"
			x.Open = ""
		}
		if x.Open == "" || p.Open == "" {
			x.Open, x.High, x.Low, x.Volume = "", "", "", ""
			continue
		}
		high, he := decimal.NewFromString(x.High)
		nh, nhe := decimal.NewFromString(p.High)
		low, le := decimal.NewFromString(x.Low)
		nl, nle := decimal.NewFromString(p.Low)
		if he != nil || le != nil || nhe != nil || nle != nil {
			return nil
		}
		if nh.GreaterThan(high) {
			x.High = p.High
		}
		if nl.LessThan(low) {
			x.Low = p.Low
		}
		v, ve := decimal.NewFromString(x.Volume)
		next, ne := decimal.NewFromString(p.Volume)
		if ve != nil || ne != nil {
			x.Volume = ""
		} else {
			x.Volume = v.Add(next).String()
		}
	}
	flush()
	return out
}
