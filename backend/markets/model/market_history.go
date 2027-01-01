package model

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/shopspring/decimal"
	"io"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type HistoryPoint struct {
	Date        string `json:"date"`
	At          string `json:"at"`
	Close       string `json:"close"`
	Open        string `json:"open,omitempty"`
	High        string `json:"high,omitempty"`
	Low         string `json:"low,omitempty"`
	Volume      string `json:"volume,omitempty"`
	Sell        string `json:"sellPrice,omitempty"`
	Source      string `json:"source"`
	Revision    int    `json:"revision"`
	Partial     bool   `json:"partial"`
	NativeClose string `json:"nativeClose,omitempty"`
	FXRate      string `json:"fxRate,omitempty"`
	FXSource    string `json:"fxSource,omitempty"`
	FXDate      string `json:"fxDate,omitempty"`
	FXVersion   int64  `json:"fxVersion,omitempty"`
}

func MarketDate(s string) bool {
	t, e := time.Parse(time.DateOnly, s)
	return e == nil && t.Year() >= 1900 && t.Year() <= 9998
}

// Choose one source per session. Only combine complete constituent OHLC bars
// from one provider. Check the actual set of dates against the venue calendar.
// EGX weeks start on Sunday, US weeks on Monday.
const historySQL = `WITH daily AS (
 SELECT DISTINCT ON (day) day,observed_at,source,revision,opening,high,low,close,volume,sell,
   CASE WHEN $5='week' THEN date_trunc('week', (day+$6::int)::timestamp)::date-$6::int
        WHEN $5='month' THEN date_trunc('month',day::timestamp)::date ELSE day END AS bucket
 FROM finance_prices
 WHERE listing=$1 AND basis=$2 AND day BETWEEN $3::date AND $4::date
   AND quality NOT IN ('removed','manual') AND day < $7::date
 ORDER BY day DESC, (quality='imported') DESC,observed_at DESC,id DESC
), periods AS (
 SELECT bucket, max(day) AS last_day, (array_agg(observed_at ORDER BY day DESC))[1] AS at_time,
   (array_agg(close ORDER BY day DESC))[1] AS last_price,
   (array_agg(sell ORDER BY day DESC))[1] AS ask,
   bool_and(opening IS NOT NULL) AND min(source)=max(source) AS candle,
   (array_agg(opening ORDER BY day))[1] AS first_price, max(high) AS top, min(low) AS bottom,
   CASE WHEN count(volume)=count(*) THEN sum(volume) END AS units,
   CASE WHEN min(source)=max(source) THEN min(source) ELSE 'Multiple sources' END AS provider,
   max(revision) AS version,string_agg(to_char(day,'YYYY-MM-DD'),',' ORDER BY day) AS sessions
 FROM daily GROUP BY bucket ORDER BY bucket DESC LIMIT $8
)
SELECT bucket::text,last_day::text,at_time,last_price::text,coalesce(ask::text,''),
 coalesce((CASE WHEN candle THEN first_price END)::text,''),
 coalesce((CASE WHEN candle THEN top END)::text,''),
 coalesce((CASE WHEN candle THEN bottom END)::text,''),
 coalesce((CASE WHEN candle THEN units END)::text,''),provider,version,sessions
 FROM periods ORDER BY bucket DESC`

func MarketHistory(tx *sql.Tx, r *http.Request, l Listing, base string, coverageOnly bool) (any, error) {
	return MarketHistoryRows(tx, r, l, base, coverageOnly, 500)
}

func MarketHistoryRows(tx *sql.Tx, r *http.Request, l Listing, base string, coverageOnly bool, limit int) (any, error) {
	q := r.URL.Query()
	from, to, interval, basis, cursor := q.Get("from"), q.Get("to"), q.Get("interval"), q.Get("basis"), q.Get("cursor")
	if from == "" {
		from = "1900-01-01"
	}
	if to == "" {
		to = "9998-12-31"
	}
	if cursor == "" {
		cursor = "9999-01-01"
	} else if !MarketDate(cursor) && cursor != "1899-12-31" {
		return nil, platform.Bad("Invalid page cursor")
	}
	if interval == "" {
		interval = "day"
	}
	if basis == "" {
		basis = "raw"
	}
	if !MarketDate(from) || !MarketDate(to) || from > to {
		return nil, platform.Bad("Use an inclusive start and end date in YYYY-MM-DD order")
	}
	if interval != "day" && interval != "week" && interval != "month" {
		return nil, platform.Bad("Choose day, week or month")
	}
	if basis != "raw" && basis != "adjusted" {
		return nil, platform.Bad("Choose raw or adjusted prices")
	}
	currency := q.Get("currency")
	if currency == "" {
		currency = l.Currency
	}
	if currency != l.Currency && currency != base {
		return nil, platform.Bad("Choose the native or household currency")
	}
	ctx := r.Context()
	var first, last string
	var candles bool
	err := tx.QueryRowContext(ctx, `SELECT coalesce(min(day)::text,''),coalesce(max(day)::text,''),coalesce(bool_or(opening IS NOT NULL),false)
 FROM finance_prices WHERE listing=$1 AND basis=$2 AND quality NOT IN ('removed','manual')`, l.ID, basis).Scan(&first, &last, &candles)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"instrument": l, "interval": interval, "basis": basis, "candles": candles && currency == l.Currency,
		"nativeCurrency": l.Currency, "currency": currency, "missingFxDates": []string{}, "intervals": []string{"day", "week", "month"}}
	if first != "" {
		out["earliest"] = first
		out["latest"] = last
	}
	if coverageOnly {
		return out, nil
	}
	offset := 0
	if l.Venue == "EGX" {
		offset = 1
	}
	rows, err := tx.QueryContext(ctx, historySQL, l.ID, basis, from, to, interval, offset, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := []HistoryPoint{}
	var prior string
	for rows.Next() {
		if len(points) == limit {
			out["nextCursor"] = prior
			break
		}
		var p HistoryPoint
		var at time.Time
		var sessions string
		if err = rows.Scan(&prior, &p.Date, &at, &p.Close, &p.Sell, &p.Open, &p.High, &p.Low, &p.Volume, &p.Source, &p.Revision, &sessions); err != nil {
			return nil, err
		}
		p.Partial = incompletePeriod(l, prior, interval, sessions, time.Now())
		p.At = at.UTC().Format(time.RFC3339Nano)
		points = append(points, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
		points[i], points[j] = points[j], points[i]
	}
	if currency != l.Currency {
		zone, err := time.LoadLocation(l.Zone)
		if err != nil {
			return nil, err
		}
		wanted := make(map[FxDay]bool, len(points))
		for _, p := range points {
			wanted[FxDay{l.Currency, p.Date}] = true
		}
		rates, err := DatedRates(ctx, tx, base, zone, wanted)
		if err != nil {
			return nil, err
		}
		missing := []string{}
		converted := make([]HistoryPoint, 0, len(points))
		for _, p := range points {
			quote, ok := rates[FxDay{l.Currency, p.Date}]
			if !ok {
				missing = append(missing, p.Date)
				continue
			}
			// Translate the retained end-of-session price, not the extrema
			// of a bar. Intraday FX paths are unknown. Keep the native volume.
			p.NativeClose = p.Close
			p.Close = decimal.RequireFromString(p.Close).Mul(quote.Rate).String()
			if p.Sell != "" {
				p.Sell = decimal.RequireFromString(p.Sell).Mul(quote.Rate).String()
			}
			p.Open, p.High, p.Low = "", "", ""
			p.FXDate, p.FXRate, p.FXVersion, p.FXSource = quote.day, quote.Rate.String(), quote.version, quote.source
			converted = append(converted, p)
		}
		out["missingFxDates"] = missing
		points = converted
	}
	out["items"] = points
	return out, nil
}

type BarImport struct {
	CSV     string `json:"csv"`
	Source  string `json:"source"`
	Basis   string `json:"basis"`
	Preview bool   `json:"preview"`
}

func ParseBars(input BarImport, l Listing, now time.Time) ([]HistoryPoint, error) {
	if input.Basis != "raw" && input.Basis != "adjusted" {
		return nil, platform.Bad("Choose raw or adjusted prices")
	}
	if input.Source == "" || utf8.RuneCountInString(input.Source) > 96 || strings.IndexFunc(input.Source, unicode.IsControl) >= 0 || strings.ContainsAny(input.Source[:1], "=+-@") {
		return nil, platform.Bad("Provide a short source name for these prices")
	}
	loc, err := time.LoadLocation(l.Zone)
	if err != nil {
		return nil, err
	}
	today := now.In(loc).Format(time.DateOnly)
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(input.CSV, "\ufeff")))
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, platform.Bad("Include CSV headers and at least one observation")
	}
	columns := strings.ToLower(strings.Join(header, ","))
	if !(len(header) == 2 && columns == "date,close") &&
		!(len(header) == 6 && columns == "date,open,high,low,close,volume") {
		return nil, platform.Bad("Use date,close or date,open,high,low,close,volume")
	}
	bars := []HistoryPoint{}
	seen := map[string]bool{}
	for n := 2; ; n++ {
		row, e := reader.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, platform.Bad(fmt.Sprintf("Check the CSV fields at row %d", n))
		}
		if len(bars) >= 5000 {
			return nil, platform.Bad("Import at most 5,000 rows per batch")
		}
		for i := range row {
			row[i] = strings.TrimSpace(row[i])
		}
		date := row[0]
		if !MarketDate(date) || date > today || seen[date] {
			return nil, platform.Bad(fmt.Sprintf("Row %d needs a unique date through today", n))
		}
		seen[date] = true
		// Import rows carry a session date only. Midnight in the exchange
		// zone is the date key, not a claim about the time of the last trade.
		day, e := time.ParseInLocation(time.DateOnly, date, loc)
		if e != nil {
			return nil, platform.Bad("Invalid session date")
		}
		p := HistoryPoint{Date: date, At: day.UTC().Format(time.RFC3339), Close: row[1]}
		if len(row) == 6 {
			p.Open, p.High, p.Low, p.Close, p.Volume = row[1], row[2], row[3], row[4], row[5]
			if !finance.ValidStockPrice(p.Open) || !finance.ValidStockPrice(p.High) || !finance.ValidStockPrice(p.Low) || !finance.ValidStockPrice(p.Close) {
				return nil, platform.Bad(fmt.Sprintf("Row %d needs four positive prices, up to 8 decimals", n))
			}
			o, h, lo, c := decimal.RequireFromString(p.Open), decimal.RequireFromString(p.High), decimal.RequireFromString(p.Low), decimal.RequireFromString(p.Close)
			if h.LessThan(o) || h.LessThan(c) || lo.GreaterThan(o) || lo.GreaterThan(c) {
				return nil, platform.Bad(fmt.Sprintf("Row %d has inconsistent highs or lows", n))
			}
			if p.Volume != "" && (len(p.Volume) > 24 || strings.Trim(p.Volume, "0123456789") != "") {
				return nil, platform.Bad(fmt.Sprintf("Row %d has invalid volume", n))
			}
		} else if finance.ParseRate(p.Close) != nil || (l.Kind != "fx" && !finance.ValidStockPrice(p.Close)) {
			return nil, platform.Bad(fmt.Sprintf("Check the closing price at row %d", n))
		}
		bars = append(bars, p)
	}
	if len(bars) == 0 {
		return nil, platform.Bad("Include at least one observation")
	}
	return bars, nil
}

func ImportMarket(tx *sql.Tx, r *http.Request, l Listing, memberID string) (any, error) {
	var input BarImport
	if err := platform.Decode(r, &input); err != nil {
		return nil, err
	}
	input.Source = strings.TrimSpace(input.Source)
	if input.Basis == "" {
		input.Basis = "raw"
	}
	bars, err := ParseBars(input, l, time.Now())
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(bars)
	if err != nil {
		return nil, err
	}
	var unchanged, corrections int
	// Same transaction for the entire batch. Skip a second trip per row.
	err = tx.QueryRowContext(r.Context(), `WITH changes AS MATERIALIZED (
  SELECT retain_price($1,$2,$3,(bar->>'at')::timestamptz,(bar->>'date')::date,'imported',
    (bar->>'close')::numeric,NULL,(bar->>'open')::numeric,(bar->>'high')::numeric,
    (bar->>'low')::numeric,(bar->>'volume')::numeric,$4,$5) AS action
   FROM jsonb_array_elements($6::jsonb) AS bar)
  SELECT count(*) FILTER (WHERE action='unchanged'),count(*) FILTER (WHERE action='correction') FROM changes`,
		l.ID, "Import · "+input.Source, input.Basis, memberID, input.Preview, data).Scan(&unchanged, &corrections)
	if err != nil {
		return nil, err
	}
	if !input.Preview {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
	}
	return map[string]any{"rows": len(bars), "unchanged": unchanged, "corrections": corrections, "preview": input.Preview}, nil
}
