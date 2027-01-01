package main

import (
	"context"
	"encoding/json"
	"errors"
	"lifeos/internal/finance"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Fixed public trading pairs. The feed never receives watchlists, portfolio
// positions, membership details, or a member-supplied URL or symbol.
var digitalAssets = finance.DigitalAssets()

func marketListing(id, base string) (listing, bool) {
	if ticker, ok := strings.CutPrefix(id, "CRYPTO-"); ok {
		name, found := digitalAssets[ticker]
		return listing{ID: id, Venue: "CRYPTO", Kind: "crypto", Ticker: ticker, Name: name, Zone: "UTC", Currency: "USD", Unit: ticker, Status: "unavailable"}, found
	}
	if x, ok := globalListings[id]; ok {
		return x.listing, true
	}
	return identify(id, base)
}

// https://docs.kraken.com/api-reference/market-data/get-ohlc-data
func digitalCandles(raw []byte, now time.Time, expected ...string) ([]historyPoint, error) {
	var body struct {
		Error  []string
		Result map[string]json.RawMessage
	}
	invalid := errors.New("invalid market feed")
	if json.Unmarshal(raw, &body) != nil || len(body.Error) != 0 || len(body.Result) != 2 || body.Result["last"] == nil {
		return nil, invalid
	}
	var bars [][]json.RawMessage
	for name, value := range body.Result {
		if name != "last" && len(expected) > 0 {
			ticker := expected[0]
			if name != ticker+"USD" && name != "X"+ticker+"ZUSD" && name != ticker+"ZUSD" && !(ticker == "XDG" && name == "DOGEUSD") {
				return nil, invalid
			}
		}
		if name != "last" && json.Unmarshal(value, &bars) != nil {
			return nil, invalid
		}
	}
	if len(bars) < 2 || len(bars) > 721 {
		return nil, invalid
	}
	result := []historyPoint{}
	// Kraken includes the still-forming final candle even for an incremental query.
	for _, bar := range bars[:len(bars)-1] {
		if len(bar) != 8 {
			return nil, invalid
		}
		var stamp int64
		if json.Unmarshal(bar[0], &stamp) != nil || stamp < 1230768000 || stamp%86400 != 0 || stamp > now.Unix()-86400 {
			return nil, invalid
		}
		start := time.Unix(stamp, 0).UTC()
		day := start.Format(time.DateOnly)
		if len(result) > 0 && result[len(result)-1].Date >= day {
			return nil, invalid
		}
		p := historyPoint{Date: day, At: start.Add(24*time.Hour - time.Second).Format(time.RFC3339), Source: "Kraken"}
		for i, target := range map[int]*string{1: &p.Open, 2: &p.High, 3: &p.Low, 4: &p.Close, 6: &p.Volume} {
			if json.Unmarshal(bar[i], target) != nil || len(*target) > 40 || strings.ContainsAny(*target, "eE+-") {
				return nil, invalid
			}
			value, e := decimal.NewFromString(*target)
			if e != nil || value.IsNegative() || i != 6 && value.IsZero() {
				return nil, invalid
			}
		}
		a, b, c, d := decimal.RequireFromString(p.Open), decimal.RequireFromString(p.High), decimal.RequireFromString(p.Low), decimal.RequireFromString(p.Close)
		if b.LessThan(a) || b.LessThan(d) || c.GreaterThan(a) || c.GreaterThan(d) {
			return nil, invalid
		}
		result = append(result, p)
	}
	return result, nil
}
func (s *server) digitalFeed(ctx context.Context, ticker string) error {
	if _, ok := digitalAssets[ticker]; !ok {
		return missing
	}
	id := "CRYPTO-" + ticker
	var since int64
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(extract(epoch from max(observed_at))::bigint,0) FROM finance_prices WHERE listing=$1 AND source='Kraken'`, id).Scan(&since)
	if err != nil || since >= time.Now().UTC().Truncate(24*time.Hour).Unix()-1 {
		return err
	}
	if ticker == "BTC" {
		ticker = "XBT"
	} else if ticker == "DOGE" {
		ticker = "XDG"
	}
	endpoint := "https://api.kraken.com/0/public/OHLC?interval=1440&pair=" + ticker + "USD"
	if since > 0 {
		endpoint += "&since=" + strconv.FormatInt(since-172800, 10)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return errMarketBackoff
	}
	if res.StatusCode != http.StatusOK {
		return errSeriesUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	bars, err := digitalCandles(raw, time.Now(), ticker)
	if err != nil {
		if strings.Contains(string(raw), "EAPI:Rate limit") || strings.Contains(string(raw), "EService:Throttled") {
			return errMarketBackoff
		}
		return errSeriesUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `SELECT retain_price($1,'Kraken','raw',x.at::timestamptz,x.date::date,'imported',x.close::numeric,NULL,x.open::numeric,x.high::numeric,x.low::numeric,x.volume::numeric) FROM jsonb_to_recordset($2::jsonb) AS x(at text,date text,close text,open text,high text,low text,volume text)`, id, asBarJSON(bars))
	if err != nil {
		return err
	}
	return tx.Commit()
}
func asBarJSON(bars []historyPoint) string { b, _ := json.Marshal(bars); return string(b) }
func (s *server) digitalWorker(ctx context.Context) {
	if os.Getenv("LIFEOS_TWELVE_DATA_ARCHIVE") == "1" && os.Getenv("LIFEOS_TWELVE_DATA_KEY") != "" {
		go s.worldWorker(ctx)
	}
	if os.Getenv("LIFEOS_KRAKEN_DAILY") != "1" {
		return
	}
	for ctx.Err() == nil {
		tickers := make([]string, 0, len(digitalAssets))
		for k := range digitalAssets {
			tickers = append(tickers, k)
		}
		sort.Strings(tickers)
		for _, ticker := range tickers {
			select {
			case <-ctx.Done():
				return
			case <-time.After(4 * time.Second):
			}
			if err := s.digitalFeed(ctx, ticker); err != nil && !errors.Is(err, errSeriesUnavailable) {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
