package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/shopspring/decimal"
	"io"
	"lifeos/backend/internal/finance"
	"net/http"
	"strings"
	"time"
)

const UsURL = "https://api.stocksscores.com/api/analysis/scores?symbol="

const EgxURL = "https://egx-mcp.essawy.workers.dev/mcp"

var StockClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type MarketPrice struct {
	Price string    `json:"-"`
	When  time.Time `json:"-"`
}

// Reject missing timestamps, impossible prices and quotes older than a long
// weekend. A successful HTTP response doesn't tell us the age of a trade.
func (p MarketPrice) Valid(now time.Time) bool {
	return finance.ValidStockPrice(p.Price) && !p.When.After(now.Add(2*time.Minute)) && now.Sub(p.When) <= 5*24*time.Hour
}

type Feed struct {
	Client *http.Client `json:"-"`
	EgxKey string       `json:"-"`
	Daily  *DailyUS     `json:"-"`
}

var ErrQuote = errors.New("quote unavailable")

var ErrProviderDown = errors.New("quote endpoint unavailable")

var ErrBackoff = errors.New("market temporarily unavailable")

func (f Feed) read(req *http.Request) ([]byte, error) {
	req.Header.Set("User-Agent", "LifeOS/2.8.0")
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, ErrProviderDown
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return nil, ErrProviderDown
	}
	if resp.StatusCode == 429 || resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, ErrBackoff
	}
	if resp.StatusCode != 200 {
		return nil, ErrQuote
	}
	const maxBody = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		return nil, ErrQuote
	}
	return data, nil
}

// StocksScores takes US common share classes as BRK-B. The ledger key stays
// BRK.B, including for holdings originally entered with a hyphen.
func (f Feed) UsQuote(ctx context.Context, ticker string) (MarketPrice, error) {
	symbol := strings.ReplaceAll(ticker, ".", "-")
	req, err := http.NewRequestWithContext(ctx, "GET", UsURL+symbol, nil)
	if err != nil {
		return MarketPrice{}, ErrQuote
	}
	data, err := f.read(req)
	if err != nil {
		return MarketPrice{}, err
	}
	var body struct {
		Symbol string
		Quote  struct {
			Symbol, Currency, QuoteType, Market string
			RegularMarketTime                   time.Time
			RegularMarketPrice                  json.Number
		}
	}
	if json.Unmarshal(data, &body) != nil {
		return MarketPrice{}, ErrQuote
	}
	q := body.Quote
	if body.Symbol != symbol || q.Symbol != symbol || q.Currency != "USD" || q.QuoteType != "EQUITY" || q.Market != "us_market" {
		return MarketPrice{}, ErrQuote
	}
	return MarketPrice{q.RegularMarketPrice.String(), q.RegularMarketTime}, nil
}

func (f Feed) EgxQuotes(ctx context.Context, tickers []string) (map[string]MarketPrice, error) {
	if f.EgxKey == "" || len(tickers) == 0 || len(tickers) > 20 {
		return nil, ErrQuote
	}
	raw, err := f.EgxTool(ctx, "get_quotes", map[string]any{"symbols": tickers})
	if err != nil {
		return nil, err
	}
	return ParseEGX(raw, tickers)
}

func (f Feed) EgxTool(ctx context.Context, name string, args map[string]any) ([]byte, error) {
	if f.EgxKey == "" {
		return nil, ErrQuote
	}
	// Provider's stateless HTTP tool contract. Only public ticker strings
	// leave the ledger. No cost basis, quantities, names, or member IDs.
	payload, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	if err != nil {
		return nil, ErrQuote
	}
	req, err := http.NewRequestWithContext(ctx, "POST", EgxURL, bytes.NewReader(payload))
	if err != nil {
		return nil, ErrQuote
	}
	req.Header.Set("Authorization", "Bearer "+f.EgxKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	return f.read(req)
}

type egxData struct {
	ISIN   string
	Bars   []egxBar
	Quotes []struct {
		Ticker, Status, TradeDate, Currency, ISIN string
		DataTime                                  string
		Price                                     json.Number
		Stale                                     bool
	}
	Egypt map[string]struct {
		Unit, Source string
		DataTime     time.Time
		Buy, Sell    json.Number
	}
}

func decodeEGX(raw []byte) (*egxData, error) {
	type envelope struct {
		JSONRPC string
		ID      int
		Result  struct {
			IsError           bool
			StructuredContent struct {
				Data *egxData
			}
		}
	}
	var response envelope
	// Streamable HTTP replies can also arrive as server-sent JSON events.
	if !json.Valid(raw) {
		for line := range bytes.Lines(raw) {
			var event envelope
			if data, ok := bytes.CutPrefix(line, []byte("data:")); ok && json.Unmarshal(data, &event) == nil && event.ID == 2 {
				response = event
				break
			}
		}
	} else if json.Unmarshal(raw, &response) != nil {
		return nil, ErrQuote
	}
	if response.JSONRPC != "2.0" || response.ID != 2 || response.Result.IsError {
		return nil, ErrBackoff
	}
	data := response.Result.StructuredContent.Data
	if data == nil {
		return nil, ErrQuote
	}
	return data, nil
}

func ParseEGX(raw []byte, tickers []string) (map[string]MarketPrice, error) {
	data, err := decodeEGX(raw)
	if err != nil {
		return nil, err
	}
	quotes := data.Quotes
	if len(quotes) == 0 || len(quotes) > len(tickers) {
		return nil, ErrQuote
	}
	requested := map[string]bool{}
	for _, ticker := range tickers {
		requested[ticker] = true
	}
	result := map[string]MarketPrice{}
	for _, q := range quotes {
		if !requested[q.Ticker] || q.Status != "active" || q.Stale || (q.Currency != "" && q.Currency != "EGP") {
			continue
		}
		if !finance.MatchesEGPListing(q.Ticker, q.ISIN) {
			continue
		}
		when, err := time.Parse(time.RFC3339, q.DataTime)
		if err != nil || when.Format(time.DateOnly) != q.TradeDate {
			continue
		}
		if _, ok := result[q.Ticker]; ok {
			return nil, ErrQuote
		}
		result[q.Ticker] = MarketPrice{q.Price.String(), when}
	}
	return result, nil
}

// The published end-of-day file has a creation timestamp, not a trade
// timestamp. Keep it separate from intraday data and label it as a snapshot.
// The stock worker owns this cache and only touches it after the parallel
// single-symbol requests finish. Parse one row at a time, discarding scores.
type DailyUS struct {
	next   time.Time
	prices map[string]MarketPrice
}

func (d *DailyUS) Get(ctx context.Context, client *http.Client, now time.Time) map[string]MarketPrice {
	if now.Before(d.next) {
		return d.prices
	}
	d.next = now.Add(30 * time.Minute)
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.stocksscores.com/api/analysis/all", nil)
	if err != nil {
		return d.prices
	}
	req.Header.Set("User-Agent", "LifeOS/2.8.0")
	res, err := client.Do(req)
	if err != nil {
		return d.prices
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return d.prices
	}
	reader := json.NewDecoder(io.LimitReader(res.Body, 64<<20))
	if opener, err := reader.Token(); err != nil || opener != json.Delim('[') {
		return d.prices
	}
	prices := map[string]MarketPrice{}
	for reader.More() {
		var row struct {
			Symbol    string
			Latest    bool
			CreatedAt time.Time
			Quote     struct{ RegularMarketPrice json.Number }
		}
		if reader.Decode(&row) != nil {
			return d.prices
		}
		ticker := strings.ReplaceAll(row.Symbol, "-", ".")
		p := MarketPrice{row.Quote.RegularMarketPrice.String(), row.CreatedAt}
		if row.Latest && p.Valid(now) && (finance.Instrument{Market: "US", Ticker: ticker}).Valid("USD") {
			prices[ticker] = p
		}
	}
	if end, err := reader.Token(); err == nil && end == json.Delim(']') && len(prices) > 0 {
		d.prices = prices
		d.next = now.Add(6 * time.Hour)
	}
	return d.prices
}

var MetalGrades = []string{"gold18K", "gold21K", "gold24K", "silver925", "silver999"}

// iSagha quotes are EGP per gram for the indicated purity. The dealer's
// buy side estimates resale proceeds. Do not scale by karats a second time.
func (f Feed) Metals(ctx context.Context) (map[string]MarketPrice, map[string]string, error) {
	raw, err := f.EgxTool(ctx, "get_metals", map[string]any{})
	if err != nil {
		return nil, nil, err
	}
	data, err := decodeEGX(raw)
	if err != nil {
		return nil, nil, err
	}
	prices := map[string]MarketPrice{}
	sell := map[string]string{}
	for _, key := range MetalGrades {
		quote, ok := data.Egypt[strings.ToLower(key)]
		if !ok || quote.Unit != "EGP/g" || !strings.EqualFold(quote.Source, "isagha") {
			continue
		}
		bid, ask := quote.Buy.String(), quote.Sell.String()
		if !finance.ValidStockPrice(bid) || !finance.ValidStockPrice(ask) {
			continue
		}
		buyPrice, _ := decimal.NewFromString(bid)
		sellPrice, _ := decimal.NewFromString(ask)
		if sellPrice.LessThan(buyPrice) {
			continue
		}
		prices[key] = MarketPrice{bid, quote.DataTime}
		sell[key] = ask
	}
	if len(prices) == 0 {
		return nil, nil, ErrQuote
	}
	return prices, sell, nil
}
