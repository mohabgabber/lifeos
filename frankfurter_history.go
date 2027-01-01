package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"lifeos/internal/finance"
)

const fxHistoryEndpoint = "https://api.frankfurter.dev/v2/rates"

// Only Frankfurter's blended rates carry its explicit permission for
// indefinite local storage (https://frankfurter.dev/). No provider filter,
// per-bank breakdown, credential, upstream URL or arbitrary cursor is sent.
func blendedHistory() backfillConfig {
	c := backfillConfig{endpoint: fxHistoryEndpoint, provider: digest("frankfurter/blended/v2"), source: "Frankfurter blended", markets: []string{"FX"}, limit: 24}
	if os.Getenv("LEDGER_FX_DISABLED") == "1" || os.Getenv("LEDGER_FX_HISTORY_DISABLED") == "1" {
		c.reason = "Automatic exchange-rate history is disabled on this server."
	}
	return c
}

func blendedRequest(ctx context.Context, t backfillTicket) (*http.Request, string, string, error) {
	if t.Venue != "FX" || t.Basis != "raw" || !finance.ValidCurrency(t.Unit) || !finance.ValidCurrency(t.Currency) || t.ID != "FX-"+t.Unit+"-"+t.Currency {
		return nil, "", "", bad("Invalid FX pair")
	}
	from := t.From
	if t.cursor != "" {
		from = t.cursor
	}
	start, err := time.Parse(time.DateOnly, from)
	if err != nil || from < t.From || from > t.To {
		return nil, "", "", bad("Invalid FX checkpoint")
	}
	to := min(t.To, start.AddDate(0, 0, backfillBatch-1).Format(time.DateOnly))
	q := url.Values{"base": {t.Unit}, "quotes": {t.Currency}, "from": {from}, "to": {to}}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, fxHistoryEndpoint+"?"+q.Encode(), nil)
	return r, from, to, err
}

func parseBlended(c backfillConfig, t backfillTicket, data []byte, now time.Time, from, to string, p *backfillPage) {
	var rows []struct {
		Date, Base, Quote string
		Rate              json.Number
	}
	p.checksum = digest(string(data))
	if json.Unmarshal(data, &rows) != nil || rows == nil || len(rows) > backfillBatch {
		p.issue = "The exchange-rate response needs review."
		return
	}
	if to < t.To {
		end, _ := time.Parse(time.DateOnly, to)
		p.next = end.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	if len(rows) == 0 {
		p.hash = digest(from + "|" + to + "|empty")
		return
	}
	var text strings.Builder
	text.WriteString("date,close\n")
	for _, row := range rows {
		if row.Base != t.Unit || row.Quote != t.Currency || !marketDate(row.Date) || row.Date < from || row.Date > to || finance.ParseRate(row.Rate.String()) != nil {
			p.issue = "A rate did not match the requested dates, currency pair or precision."
			return
		}
		text.WriteString(row.Date + "," + row.Rate.String() + "\n")
	}
	csv := text.String()
	payload, _ := json.Marshal(backfillPayload{Listing: t.ID, Source: c.source, Currency: t.Currency, Unit: t.Unit, Basis: "raw", Interval: "day", CSV: &csv, NextCursor: p.next})
	parseBackfillPage(c, t, payload, now, p)
	p.checksum = digest(string(data))
}
