package model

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

var LiveCharts = struct {
	sync.Mutex
	Cache                map[string]ChartCache `json:"-"`
	Resume, sampleResume time.Time             `json:"-"`
}{Cache: map[string]ChartCache{}}

type ChartCache struct {
	Data    []HistoryPoint `json:"-"`
	Expires time.Time      `json:"-"`
}

func VerifiedEGXBars(raw []byte, l Listing, basis string, now time.Time) ([]HistoryPoint, error) {
	d, e := decodeEGX(raw)
	if e != nil || d.ISIN != l.ISIN || l.ISIN == "" || l.Venue != "EGX" || len(d.Bars) > 500 {
		return nil, ErrQuote
	}
	var csv strings.Builder
	csv.WriteString("date,open,high,low,close,volume\n")
	for _, x := range d.Bars {
		if !MarketDate(x.Date) {
			return nil, ErrQuote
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
				return nil, ErrQuote
			}
		}
		csv.WriteString(x.Date + "," + strings.Join(row, ",") + "\n")
	}
	bars, e := ParseBars(BarImport{Basis: basis, Source: "EGX MCP", CSV: csv.String()}, l, now)
	if e != nil {
		return nil, e
	}
	for i := range bars {
		bars[i].Source = "EGX MCP · " + basis
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

// Keyless sample for household research only. Never copy these bars to the
// valuation ledger or a public export. International proxies are explicitly
// labeled as bids on CFDs, with no exchange volume or saved snapshot.
func SampleCode(l Listing) (string, string, string) {
	if l.Kind != "stock" || !VendorSymbol.MatchString(l.Ticker) {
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

func ParseSample(data []byte, l Listing, now time.Time) ([]HistoryPoint, error) {
	_, symbol, source := SampleCode(l)
	zone, e := time.LoadLocation(l.Zone)
	if e != nil || symbol == "" {
		return nil, ErrQuote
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
			return nil, ErrQuote
		}
		if row.Gap || row.Fill != 0 {
			continue
		}
		t := row.Timestamp.In(zone)
		if t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 {
			return nil, ErrQuote
		}
		if t.Format(time.DateOnly) >= now.In(zone).Format(time.DateOnly) {
			continue
		}
		csv.WriteString(t.Format(time.DateOnly))
		for _, num := range []json.Number{row.Open, row.High, row.Low, row.Close} {
			if len(num) > 36 || strings.Trim(num.String(), "0123456789.") != "" {
				return nil, ErrQuote
			}
			x, e := decimal.NewFromString(num.String())
			if e != nil {
				return nil, ErrQuote
			}
			csv.WriteString("," + x.Round(8).String())
		}
		csv.WriteString(",\n")
	}
	bars, e := ParseBars(BarImport{Basis: "raw", CSV: csv.String(), Source: source}, l, now)
	if e != nil {
		return nil, e
	}
	for i := range bars {
		bars[i].Source = source
	}
	sort.Slice(bars, func(i, j int) bool { return bars[i].Date < bars[j].Date })
	return bars, nil
}

func SampleHistory(ctx context.Context, l Listing) ([]HistoryPoint, string) {
	dataset, symbol, _ := SampleCode(l)
	if dataset == "" || os.Getenv("LIFEOS_MARKET_SAMPLES") == "0" {
		return nil, ""
	}
	now := time.Now()
	id := "sample/" + dataset + "/" + symbol
	LiveCharts.Lock()
	v, ok := LiveCharts.Cache[id]
	if ok && now.Before(v.Expires) {
		LiveCharts.Unlock()
		return slices.Clone(v.Data), ""
	}
	if now.Before(LiveCharts.sampleResume) {
		LiveCharts.Unlock()
		return nil, "The sample provider is cooling down. Retry shortly."
	}
	LiveCharts.sampleResume = now.Add(2 * time.Second)
	LiveCharts.Unlock()
	limited, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(limited, http.MethodGet, "https://getmarkethistory.com/api/v1/bars/stocks/"+dataset+"/"+url.PathEscape(symbol)+"/1d", nil)
	if e != nil {
		return nil, "Daily prices unavailable."
	}
	res, e := StockClient.Do(req)
	if e != nil {
		return nil, "Daily samples are unavailable. Retry or use a CSV."
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		LiveCharts.Lock()
		LiveCharts.sampleResume = time.Now().Add(15 * time.Minute)
		LiveCharts.Unlock()
		return nil, "Daily sample limit reached. Use a CSV or try again later."
	}
	if res.StatusCode != 200 {
		return nil, "This provider has no available sample for this symbol. Try your own CSV."
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil || len(raw) >= 1<<20 {
		return nil, "Incomplete sample."
	}
	bars, e := ParseSample(raw, l, now)
	if e != nil {
		return nil, "No verified daily sample. Use a CSV for this symbol."
	}
	LiveCharts.Lock()
	if len(LiveCharts.Cache) >= 96 {
		for k := range LiveCharts.Cache {
			delete(LiveCharts.Cache, k)
			break
		}
	}
	LiveCharts.Cache[id] = ChartCache{slices.Clone(bars), now.Add(30 * time.Minute)}
	LiveCharts.Unlock()
	return bars, ""
}

// Aggregate the observed trading sessions without filling missing days,
// volume, or OHLC values. Date is always the last actual trading day,
// particularly important when replay advances across an exchange holiday.
func RollupMarketSessions(input []HistoryPoint, l Listing, period string, now time.Time) []HistoryPoint {
	if period == "day" || len(input) == 0 {
		return input
	}
	var out []HistoryPoint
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
