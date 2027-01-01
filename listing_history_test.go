package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"lifeos/internal/finance"
)

func sampleListingSchedule() listingSchedule {
	return listingSchedule{Name: "Original issuer", Source: "Issuer bulletin", Reason: "Name change", Periods: []listingPeriod{
		{Ticker: "OLD", From: "2019-01-01", Until: "2020-07-01"},
		{Ticker: "NEW", From: "2020-07-01", Until: "2023-01-01"},
	}}
}

func listingSamples() []finance.Record {
	return []finance.Record{
		{ID: "before", Kind: "stock", Market: "US", Ticker: "OLD", Date: "2018-01-01"},
		{ID: "first", Kind: "stock", Market: "US", Ticker: "OLD", Date: "2020-06-30"},
		{ID: "second", Kind: "stock", Market: "US", Ticker: "OLD", Date: "2020-07-01"},
		{ID: "renamed", Kind: "stock", Market: "US", Ticker: "NEW", Date: "2021-01-01"},
		{ID: "unknown", Kind: "stock", Market: "US", Ticker: "OTHER", Date: "2020-01-01"},
		{ID: "unrelated", Kind: "stock", Market: "EGX", Ticker: "OLD", Date: "2020-01-01"},
	}
}

func TestListingEffectiveIntervals(t *testing.T) {
	first := listingRevision{listingSchedule: sampleListingSchedule(), Market: "US", Seq: 1}
	first.SecurityID, first.Version = "issuer1", 1
	second := listingRevision{listingSchedule: listingSchedule{Name: "Different", Source: "Exchange", Reason: "Reassignment", Periods: []listingPeriod{{Ticker: "OLD", From: "2020-07-01"}}}, Market: "US", Seq: 2}
	if err := second.validate("US", "OLD", "2024-01-01", []listingRevision{first}); err != nil {
		t.Fatal(err)
	}
	second.SecurityID, second.Version = "issuer2", 1
	records := listingSamples()
	history := []listingRevision{first, second}
	before := resolveListingPeriods(records, "2020-06-30", history)
	if before["first"].Listing != "US-OLD" || before["first"].From != "2019-01-01" || before["before"].Listing != "" {
		t.Fatal(before)
	}
	after := resolveListingPeriods(records, "2021-02-01", history)
	if after["first"].Listing != "US-NEW" || after["first"].From != "2020-07-01" || after["first"].SecurityID != "issuer1" || after["renamed"].Seq != first.Seq ||
		after["second"].SecurityID != "issuer2" || after["second"].Listing != "US-OLD" || after["second"].From != "2020-07-01" || after["before"].Status != "unresolved" ||
		after["unrelated"].Listing != "EGX-OLD" || after["unknown"].Status != "unmapped" || after["unknown"].From != "" {
		t.Fatal(after)
	}
	expired := resolveListingPeriods(records, "2023-01-01", history)
	if expired["first"].Status != "delisted" || expired["first"].Listing != "" || expired["renamed"].Listing != "" || expired["second"].Listing != "US-OLD" {
		t.Fatal(expired)
	}
	for _, change := range []func(*listingSchedule){
		func(s *listingSchedule) { s.Periods[0].From = "2019-02-29" },
		func(s *listingSchedule) { s.Periods[0].Until = "2019-01-01" },
		func(s *listingSchedule) { s.Periods[0].Until = "" },
		func(s *listingSchedule) { s.Periods[1].From = "2020-06-30" },
		func(s *listingSchedule) { s.Periods[1].Until = "2025-01-01" },
		func(s *listingSchedule) { s.Periods[1].Ticker = "NOT VALID" },
		func(s *listingSchedule) { s.Periods = nil },
		func(s *listingSchedule) { s.Source = "" },
		func(s *listingSchedule) { s.Reason = "" },
		func(s *listingSchedule) { s.Name = " " },
		func(s *listingSchedule) { s.Version = 1 },
	} {
		schedule := sampleListingSchedule()
		change(&schedule)
		if schedule.validate("US", "OLD", "2024-01-01", nil) == nil {
			t.Fatal("invalid listing schedule accepted", schedule)
		}
	}
}

func TestListingHistoryHTTP(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	const route = "/api/v1/finance/instruments/US-OLD/identity"
	request := func(method, user, key string, body any, code int) listingHistory {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, route, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("expected %d got %d %s", code, w.Code, w.Body)
		}
		var out listingHistory
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	schedule := sampleListingSchedule()
	request("POST", "two", "first", schedule, 403)
	request("POST", "one", "", schedule, 400)
	initial := request("POST", "one", "first", schedule, 200)
	if len(initial.Securities) != 1 || initial.Securities[0].Version != 1 || initial.Securities[0].Author != "one" {
		t.Fatal(initial)
	}
	original := initial.Securities[0]
	if again := request("POST", "one", "first", schedule, 200); again.Securities[0].SecurityID != original.SecurityID {
		t.Fatal(again)
	}
	request("POST", "one", "overlap", schedule, 409)
	schedule.SecurityID, schedule.Version = original.SecurityID, original.Version
	schedule.Periods[1].Ticker = "NEWB"
	schedule.Reason = "Corrected bulletin"
	request("POST", "one", "first", schedule, 409)
	request("POST", "one", "correction", schedule, 200)
	request("POST", "one", "stale", schedule, 409)
	history := request("GET", "two", "", nil, 200)
	if len(history.History) != 1 || history.History[0].Version != 1 || history.Securities[0].Version != 2 || history.History[0].Periods[1].Ticker != "NEW" {
		t.Fatal(history)
	}
	if _, err := db.Exec("DELETE FROM finance_listing_revision"); err == nil {
		t.Fatal("deleted immutable mapping")
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, tc := range []struct {
		known time.Time
		want  string
	}{{original.RecordedAt.Add(-time.Microsecond), "US-OLD"}, {original.RecordedAt, "US-NEW"}, {listingLatest, "US-NEWB"}} {
		prices, e := resolveEquityListings(t.Context(), tx, listingSamples(), "2022-01-01", tc.known)
		if e != nil || prices["first"].Listing != tc.want {
			t.Fatal(tc, prices, e)
		}
	}
}
