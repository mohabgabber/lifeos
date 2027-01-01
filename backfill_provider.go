package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
	backfillRange
	Listing  string `json:"listing"`
	Venue    string `json:"venue"`
	Currency string `json:"currency"`
	Unit     string `json:"unit"`
	Interval string `json:"interval"`
	Limit    int    `json:"limit"`
	Cursor   string `json:"cursor,omitempty"`
}

type backfillPayload struct {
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

func parseBackfillPage(c backfillConfig, t backfillTicket, data []byte, now time.Time, p *backfillPage) {
	p.checksum = digest(string(data))
	var payload backfillPayload
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || payload.CSV == nil {
		p.issue = "The provider response is missing the requested history format."
		return
	}
	if payload.Listing != t.ID || payload.Source != c.source || payload.Currency != t.Currency || payload.Unit != t.Unit ||
		payload.Basis != t.Basis || payload.Interval != "day" {
		p.issue = "The provider returned a different instrument, source, currency, unit or price basis."
		return
	}
	if payload.PublishedAt != nil && (payload.PublishedAt.After(now) || payload.PublishedAt.Year() < 1900) {
		p.issue = "The provider publication time is out of range."
		return
	}
	if !validBackfillToken(payload.NextCursor) || (payload.NextCursor != "" && payload.NextCursor == t.cursor) {
		p.issue = "The provider sent an invalid or repeated cursor. Check the source before restarting."
		return
	}
	p.published = payload.PublishedAt
	p.next = payload.NextCursor
	if *payload.CSV == "" && p.next == "" {
		return
	}
	bars, err := parseBars(barImport{CSV: *payload.CSV, Source: c.source, Basis: t.Basis}, t.listing, now)
	if err != nil || len(bars) > backfillBatch {
		p.issue = "The provider page failed daily price validation or exceeded its row limit."
		return
	}
	for _, bar := range bars {
		if bar.Date < t.From || bar.Date > t.To {
			p.issue = "The provider returned a session outside the requested range."
			return
		}
	}
	slices.SortFunc(bars, func(a, b historyPoint) int { return strings.Compare(a.Date, b.Date) })
	canonical, _ := json.Marshal(bars)
	p.hash = digest(string(canonical))
	p.bars = bars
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

func fetchBackfillPage(ctx context.Context, rt http.RoundTripper, c backfillConfig, t backfillTicket) backfillPage {
	var p backfillPage
	blended := c.provider == blendedHistory().provider
	if c.blocked(t.Venue) != "" || c.endpoint == "" || !blended && c.token == "" || !validBackfillToken(t.cursor) {
		p.issue = "The provider or stored page cursor requires review."
		return p
	}
	query := backfillQuery{backfillRange: t.backfillRange, Listing: t.ID, Venue: t.Venue, Currency: t.Currency,
		Unit: t.Unit, Interval: "day", Limit: backfillBatch, Cursor: t.cursor}
	body, _ := json.Marshal(query)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	var from, to string
	if blended {
		request, from, to, err = blendedRequest(ctx, t)
	}
	if err != nil || request.URL.Scheme != "https" {
		p.issue = "The configured history endpoint is invalid."
		return p
	}
	if !blended {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 20 * time.Second, Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		p.retry, p.issue = true, "The history service did not respond. The checkpoint is unchanged."
		return p
	}
	defer response.Body.Close()
	now := time.Now()
	p.status = response.StatusCode
	p.notBefore = backfillRateLimit(response.Header, now)
	switch {
	case p.status == http.StatusUnauthorized || p.status == http.StatusForbidden:
		p.issue = "The provider denied access. Review its credentials and permissions before resuming."
		if p.notBefore == nil {
			hold := now.Add(15 * time.Minute)
			p.notBefore = &hold
		}
		return p
	case p.status == http.StatusTooManyRequests:
		p.retry, p.issue = true, "The provider rate limit has been reached."
		if p.notBefore == nil {
			hold := now.Add(5 * time.Minute)
			p.notBefore = &hold
		}
		return p
	case p.status >= 500 || p.status == http.StatusRequestTimeout:
		p.retry, p.issue = true, "The history service is temporarily unavailable."
		return p
	case p.status != http.StatusOK:
		p.issue = "The provider declined the request. Restart from the first page if its cursor expired."
		return p
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" || response.ContentLength > backfillMaxBytes {
		p.issue = "The history response has an unsupported size or content type."
		return p
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, backfillMaxBytes+1))
	if err != nil {
		p.retry, p.issue = true, "The provider response was interrupted."
		return p
	}
	if len(data) > backfillMaxBytes {
		p.issue = "The history response exceeded the page size limit."
		return p
	}
	if blended {
		parseBlended(c, t, data, now, from, to, &p)
	} else {
		parseBackfillPage(c, t, data, now, &p)
	}
	return p
}

func (s *server) backfillWorker(ctx context.Context) {
	c := configuredBackfill()
	if c.blocked("FX") != "" {
		go s.runBackfills(ctx, blendedHistory())
	}
	s.runBackfills(ctx, c)
}

func (s *server) runBackfills(ctx context.Context, c backfillConfig) {
	if c.reason != "" {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		ticket, err := s.reserveBackfill(ctx, c)
		if err == nil && ticket.lease != "" {
			// No database connection is held over the provider request.
			page := fetchBackfillPage(ctx, nil, c, ticket)
			err = s.finishBackfill(ctx, c, ticket, page)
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
