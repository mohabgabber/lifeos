package model

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"log"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const backfillBatch = 250

const backfillMaxBytes = 512 << 10

// Protocol for a fixed, operator-owned history endpoint. A cursor is an
// opaque value in the request body. It cannot specify a URL or HTTP header.
type backfillQuery struct {
	BackfillRange
	Listing  string `json:"listing"`
	Venue    string `json:"venue"`
	Currency string `json:"currency"`
	Unit     string `json:"unit"`
	Interval string `json:"interval"`
	Limit    int    `json:"limit"`
	Cursor   string `json:"cursor,omitempty"`
}

type BackfillPayload struct {
	Listing     string     `json:"listing"`
	Source      string     `json:"source"`
	Currency    string     `json:"currency"`
	Unit        string     `json:"unit"`
	Basis       string     `json:"basis"`
	Interval    string     `json:"interval"`
	CSV         *string    `json:"csv"`
	NextCursor  string     `json:"nextCursor,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
}

func validBackfillToken(value string) bool {
	if len(value) > 512 || value == "." || value == ".." {
		return false
	}
	for _, c := range value {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.=", c) {
			continue
		}
		return false
	}
	return true
}

func ParseBackfillPage(c BackfillConfig, t BackfillTicket, data []byte, now time.Time, p *BackfillPage) {
	p.Checksum = platform.Digest(string(data))
	var payload BackfillPayload
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || payload.CSV == nil {
		p.Issue = "The provider response is missing the requested history format."
		return
	}
	if payload.Listing != t.ID || payload.Source != c.Source || payload.Currency != t.Currency || payload.Unit != t.Unit ||
		payload.Basis != t.Basis || payload.Interval != "day" {
		p.Issue = "The provider returned a different instrument, source, currency, unit or price basis."
		return
	}
	if payload.PublishedAt != nil && (payload.PublishedAt.After(now) || payload.PublishedAt.Year() < 1900) {
		p.Issue = "The provider publication time is out of range."
		return
	}
	if !validBackfillToken(payload.NextCursor) || (payload.NextCursor != "" && payload.NextCursor == t.Cursor) {
		p.Issue = "The provider sent an invalid or repeated cursor. Check the source before restarting."
		return
	}
	p.published = payload.PublishedAt
	p.Next = payload.NextCursor
	if *payload.CSV == "" && p.Next == "" {
		return
	}
	bars, err := ParseBars(BarImport{CSV: *payload.CSV, Source: c.Source, Basis: t.Basis}, t.Listing, now)
	if err != nil || len(bars) > backfillBatch {
		p.Issue = "The provider page failed daily price validation or exceeded its row limit."
		return
	}
	for _, bar := range bars {
		if bar.Date < t.From || bar.Date > t.To {
			p.Issue = "The provider returned a session outside the requested range."
			return
		}
	}
	slices.SortFunc(bars, func(a, b HistoryPoint) int { return strings.Compare(a.Date, b.Date) })
	canonical, _ := json.Marshal(bars)
	p.hash = platform.Digest(string(canonical))
	p.Bars = bars
}

// Retry-After may be an HTTP date or delay in seconds. The standard quota
// reset field uses a delay; X-RateLimit-Reset is commonly an epoch instant.
func backfillRateLimit(h http.Header, now time.Time) *time.Time {
	var deadline time.Time
	if raw := strings.TrimSpace(h.Get("Retry-After")); raw != "" {
		if seconds, err := strconv.ParseUint(raw, 10, 32); err == nil {
			deadline = now.Add(time.Duration(seconds) * time.Second)
		} else if stamp, e := http.ParseTime(raw); e == nil {
			deadline = stamp
		}
	}
	for _, prefix := range []string{"", "X-"} {
		if strings.TrimSpace(h.Get(prefix+"RateLimit-Remaining")) != "0" {
			continue
		}
		raw := strings.TrimSpace(h.Get(prefix + "RateLimit-Reset"))
		seconds, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			continue
		}
		stamp := now.Add(time.Duration(seconds) * time.Second)
		if prefix == "X-" && seconds > 1000000000 {
			stamp = time.Unix(int64(seconds), 0)
		}
		if stamp.After(deadline) {
			deadline = stamp
		}
	}
	if deadline.After(now) {
		return &deadline
	}
	return nil
}

func FetchBackfillPage(ctx context.Context, rt http.RoundTripper, c BackfillConfig, t BackfillTicket) BackfillPage {
	var p BackfillPage
	blended := c.provider == BlendedHistory().provider
	if c.Blocked(t.Venue) != "" || c.Endpoint == "" || !blended && c.Token == "" || !validBackfillToken(t.Cursor) {
		p.Issue = "The provider or stored page cursor requires review."
		return p
	}
	query := backfillQuery{BackfillRange: t.BackfillRange, Listing: t.ID, Venue: t.Venue, Currency: t.Currency,
		Unit: t.Unit, Interval: "day", Limit: backfillBatch, Cursor: t.Cursor}
	body, _ := json.Marshal(query)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	var from, to string
	if blended {
		request, from, to, err = BlendedRequest(ctx, t)
	}
	if err != nil || request.URL.Scheme != "https" {
		p.Issue = "The configured history endpoint is invalid."
		return p
	}
	if !blended {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 20 * time.Second, Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		p.Retry, p.Issue = true, "The history service did not respond. The checkpoint is unchanged."
		return p
	}
	defer response.Body.Close()
	now := time.Now()
	p.Status = response.StatusCode
	p.NotBefore = backfillRateLimit(response.Header, now)
	switch {
	case p.Status == http.StatusUnauthorized || p.Status == http.StatusForbidden:
		p.Issue = "The provider denied access. Review its credentials and permissions before resuming."
		if p.NotBefore == nil {
			hold := now.Add(15 * time.Minute)
			p.NotBefore = &hold
		}
		return p
	case p.Status == http.StatusTooManyRequests:
		p.Retry, p.Issue = true, "The provider rate limit has been reached."
		if p.NotBefore == nil {
			hold := now.Add(5 * time.Minute)
			p.NotBefore = &hold
		}
		return p
	case p.Status >= 500 || p.Status == http.StatusRequestTimeout:
		p.Retry, p.Issue = true, "The history service is temporarily unavailable."
		return p
	case p.Status != http.StatusOK:
		p.Issue = "The provider declined the request. Restart from the first page if its cursor expired."
		return p
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" || response.ContentLength > backfillMaxBytes {
		p.Issue = "The history response has an unsupported size or content type."
		return p
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, backfillMaxBytes+1))
	if err != nil {
		p.Retry, p.Issue = true, "The provider response was interrupted."
		return p
	}
	if len(data) > backfillMaxBytes {
		p.Issue = "The history response exceeded the page size limit."
		return p
	}
	if blended {
		ParseBlended(c, t, data, now, from, to, &p)
	} else {
		ParseBackfillPage(c, t, data, now, &p)
	}
	return p
}

func BackfillWorker(s *platform.Server, ctx context.Context) {
	c := ConfiguredBackfill()
	if c.Blocked("FX") != "" {
		go runBackfills(s, ctx, BlendedHistory())
	}
	runBackfills(s, ctx, c)
}

func runBackfills(s *platform.Server, ctx context.Context, c BackfillConfig) {
	if c.Reason != "" {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		ticket, err := ReserveBackfill(s, ctx, c)
		if err == nil && ticket.Lease != "" {
			// No database connection is held over the provider request.
			page := FetchBackfillPage(ctx, nil, c, ticket)
			err = FinishBackfill(s, ctx, c, ticket, page)
		}
		if err != nil && ctx.Err() == nil {
			// Never print request data, cursors, credentials or upstream bodies.
			log.Printf("history checkpoint unavailable: %T", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
