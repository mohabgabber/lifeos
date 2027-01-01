package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func syntheticBackfill(t *testing.T) backfillConfig {
	t.Helper()
	t.Setenv("LEDGER_BACKFILL_ARCHIVE", "1")
	t.Setenv("LEDGER_BACKFILL_URL", "https://history.example.test/bars")
	t.Setenv("LEDGER_BACKFILL_SOURCE", "Example daily")
	t.Setenv("LEDGER_BACKFILL_TOKEN", "synthetic-test-credential")
	t.Setenv("LEDGER_BACKFILL_DAILY_LIMIT", "24")
	t.Setenv("LEDGER_BACKFILL_MARKETS", "US,EGX")
	c := configuredBackfill()
	if c.reason != "" || c.blocked("FX") == "" {
		t.Fatal("invalid venue permissions")
	}
	return c
}

type backfillTransport func(*http.Request) (*http.Response, error)

func (f backfillTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func sampleBackfillPayload(csv, next string) backfillPayload {
	return backfillPayload{Listing: "US-AAPL", Source: "Example daily", Currency: "USD", Unit: "share", Interval: "day", Basis: "raw", CSV: &csv, NextCursor: next}
}

func TestBackfillTransport(t *testing.T) {
	c := syntheticBackfill(t)
	l, _ := identify("US-AAPL", "EGP")
	ticket := backfillTicket{backfillRange: backfillRange{"2024-01-01", "2024-02-01", "raw"}, listing: l, cursor: "abc123"}
	csv := "date,open,high,low,close,volume\n2024-01-03,2,4,1,3,11\n2024-01-02,3,5,2,4,20"
	payload := sampleBackfillPayload(csv, "new_cursor")
	fetch := func(status int) backfillPage {
		t.Helper()
		transport := backfillTransport(func(r *http.Request) (*http.Response, error) {
			data, _ := io.ReadAll(r.Body)
			if r.URL.String() != c.endpoint || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+c.token ||
				!bytes.Contains(data, []byte(`"cursor":"abc123"`)) || bytes.Contains(data, []byte(c.token)) {
				t.Fatal("unexpected outbound request")
			}
			response, _ := json.Marshal(payload)
			h := http.Header{}
			h.Set("Content-Type", "application/json")
			h.Set("Retry-After", "600")
			h.Set("Location", "https://untrusted.example.test/")
			return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(response)), Request: r}, nil
		})
		return fetchBackfillPage(t.Context(), transport, c, ticket)
	}
	if p := fetch(200); p.issue != "" || len(p.bars) != 2 || p.bars[0].Date != "2024-01-02" || p.next != "new_cursor" || len(p.checksum) != 64 {
		t.Fatal(p)
	}
	if p := fetch(429); !p.retry || p.notBefore == nil || p.notBefore.Before(time.Now().Add(9*time.Minute)) {
		t.Fatal(p)
	}
	for _, code := range []int{302, 400, 401, 403, 410} {
		if p := fetch(code); p.retry || p.issue == "" || len(p.bars) > 0 {
			t.Fatal(code, p)
		}
	}
	for _, bad := range []func(*backfillPayload){
		func(p *backfillPayload) { p.NextCursor = "abc123" },
		func(p *backfillPayload) { p.NextCursor = "https://other.test/path" },
		func(p *backfillPayload) { p.NextCursor = "a\nheader" },
		func(p *backfillPayload) { p.NextCursor = strings.Repeat("a", 513) },
		func(p *backfillPayload) { p.Currency = "EGP" },
		func(p *backfillPayload) { p.Unit = "ounce" },
		func(p *backfillPayload) { p.Listing = "US-MSFT" },
		func(p *backfillPayload) { p.Source = "Wrong source" },
		func(p *backfillPayload) { p.Interval = "month" },
		func(p *backfillPayload) { p.Basis = "adjusted" },
		func(p *backfillPayload) { b := "date,close\n2023-12-29,9"; p.CSV = &b },
		func(p *backfillPayload) { b := "date,close\n2024-01-15,0"; p.CSV = &b },
		func(p *backfillPayload) { p.CSV = nil },
	} {
		payload = sampleBackfillPayload(csv, "next")
		bad(&payload)
		if p := fetch(200); p.issue == "" || len(p.bars) > 0 {
			t.Fatal(payload, p)
		}
	}
	for _, endpoint := range []string{"http://provider.test/", "https://secret@provider.test", "https://provider.test/?token=key"} {
		t.Setenv("LEDGER_BACKFILL_URL", endpoint)
		if configuredBackfill().reason == "" {
			t.Fatal("accepted untrusted endpoint")
		}
	}
}

func TestBackfillCheckpoints(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	ctx := t.Context()
	api := s.handler()
	c := syntheticBackfill(t)
	route := "/api/v1/finance/instruments/US-AAPL/backfills"
	request := func(user, job, key string, input any, want int) backfillStatus {
		t.Helper()
		data, _ := json.Marshal(input)
		method := "POST"
		if input == nil {
			method = "GET"
		}
		r := httptest.NewRequest(method, route+job, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), c.token) || strings.Contains(w.Body.String(), c.endpoint) || strings.Contains(w.Body.String(), "privateCursor") {
			t.Fatalf("unexpected job response HTTP %d, expected %d", w.Code, want)
		}
		var out backfillStatus
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	dates := backfillRange{"2024-01-01", "2024-01-31", "raw"}
	request("two", "", "create", dates, 403)
	request("one", "", "", dates, 400)
	t.Setenv("LEDGER_BACKFILL_ARCHIVE", "0")
	if status := request("one", "", "", nil, 200); status.Enabled || status.Reason == "" {
		t.Fatal(status)
	}
	request("one", "", "create", dates, 409)
	t.Setenv("LEDGER_BACKFILL_ARCHIVE", "1")
	first := request("one", "", "create", dates, 200).Jobs[0]
	if retry := request("one", "", "create", dates, 200); len(retry.Jobs) != 1 || retry.Jobs[0].ID != first.ID {
		t.Fatal(retry)
	}
	job := "/" + first.ID
	reserve := func() backfillTicket {
		t.Helper()
		if _, err := db.Exec("UPDATE finance_backfill_gate SET next_at=now()"); err != nil {
			t.Fatal(err)
		}
		ticket, err := s.reserveBackfill(ctx, c)
		if err != nil || ticket.lease == "" {
			t.Fatal("no backfill reservation", err)
		}
		if competing, e := s.reserveBackfill(ctx, c); e != nil || competing.lease != "" {
			t.Fatal("two active workers", e)
		}
		return ticket
	}
	complete := func(ticket backfillTicket, row, next string) {
		t.Helper()
		data, _ := json.Marshal(sampleBackfillPayload("date,close\n"+row, next))
		p := backfillPage{status: 200}
		parseBackfillPage(c, ticket, data, time.Now(), &p)
		if err := s.finishBackfill(ctx, c, ticket, p); err != nil {
			t.Fatal(err)
		}
	}
	discard := reserve()
	active := request("one", "", "", nil, 200).Jobs[0]
	paused := request("one", job, "pause", backfillControl{active.Version, "pause"}, 200).Jobs[0]
	complete(discard, "2024-01-02,999", "")
	if current := request("one", "", "", nil, 200).Jobs[0]; current.Pages != 0 || current.State != "paused" {
		t.Fatal(current)
	}
	request("one", job, "resume", backfillControl{paused.Version, "resume"}, 200)
	firstPage := reserve()
	complete(firstPage, "2024-01-02,11", "privateCursor1")
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	second := reserve()
	if second.cursor != "privateCursor1" {
		t.Fatal("checkpoint was lost")
	}
	complete(second, "2024-01-02,11", "privateCursor2")
	third := reserve()
	complete(third, "2024-01-03,13", "privateCursor1")
	paused = request("one", "", "", nil, 200).Jobs[0]
	if paused.State != "paused" || paused.Pages != 2 || paused.Added != 1 || paused.Unchanged != 1 {
		t.Fatal("cycle or duplicate page", paused)
	}
	request("one", job, "restart", backfillControl{paused.Version, "restart"}, 200)
	fresh := reserve()
	if fresh.cursor != "" {
		t.Fatal("restart preserved the old cursor")
	}
	complete(fresh, "2024-01-02,12\n2024-01-03,13", "")
	final := request("one", "", "", nil, 200)
	finished := final.Jobs[0]
	if final.Used != 5 || finished.State != "complete" || finished.Rows != 4 || finished.Added != 2 || finished.Corrections != 1 || finished.Unchanged != 1 || finished.Last != "2024-01-03" {
		t.Fatal(final)
	}
	var rows, versions int
	if err := db.QueryRow(`SELECT count(*),max(revision) FROM finance_prices WHERE source='Backfill · Example daily'`).Scan(&rows, &versions); err != nil || rows != 3 || versions != 2 {
		t.Fatal(rows, versions, err)
	}
	if _, err := db.Exec("DELETE FROM finance_backfill_result"); err == nil {
		t.Fatal("removed immutable receipts")
	}
}
