package markets

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"net/http/httptest"
	"testing"
	"time"
)

func sampleListingSchedule() marketsmodel.ListingSchedule {
	return marketsmodel.ListingSchedule{Name: "Original issuer", Source: "Issuer bulletin", Reason: "Name change", Periods: []marketsmodel.ListingPeriod{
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
	first := marketsmodel.ListingRevision{ListingSchedule: sampleListingSchedule(), Market: "US", Seq: 1}
	first.SecurityID, first.Version = "issuer1", 1
	second := marketsmodel.ListingRevision{ListingSchedule: marketsmodel.ListingSchedule{Name: "Different", Source: "Exchange", Reason: "Reassignment", Periods: []marketsmodel.ListingPeriod{{Ticker: "OLD", From: "2020-07-01"}}}, Market: "US", Seq: 2}
	if err := second.Validate("US", "OLD", "2024-01-01", []marketsmodel.ListingRevision{first}); err != nil {
		t.Fatal(err)
	}
	second.SecurityID, second.Version = "issuer2", 1
	records := listingSamples()
	history := []marketsmodel.ListingRevision{first, second}
	before := marketsmodel.ResolveListingPeriods(records, "2020-06-30", history)
	if before["first"].Listing != "US-OLD" || before["first"].From != "2019-01-01" || before["before"].Listing != "" {
		t.Fatal(before)
	}
	after := marketsmodel.ResolveListingPeriods(records, "2021-02-01", history)
	if after["first"].Listing != "US-NEW" || after["first"].From != "2020-07-01" || after["first"].SecurityID != "issuer1" || after["renamed"].Seq != first.Seq ||
		after["second"].SecurityID != "issuer2" || after["second"].Listing != "US-OLD" || after["second"].From != "2020-07-01" || after["before"].Status != "unresolved" ||
		after["unrelated"].Listing != "EGX-OLD" || after["unknown"].Status != "unmapped" || after["unknown"].From != "" {
		t.Fatal(after)
	}
	expired := marketsmodel.ResolveListingPeriods(records, "2023-01-01", history)
	if expired["first"].Status != "delisted" || expired["first"].Listing != "" || expired["renamed"].Listing != "" || expired["second"].Listing != "US-OLD" {
		t.Fatal(expired)
	}
	for _, change := range []func(*marketsmodel.ListingSchedule){
		func(s *marketsmodel.ListingSchedule) { s.Periods[0].From = "2019-02-29" },
		func(s *marketsmodel.ListingSchedule) { s.Periods[0].Until = "2019-01-01" },
		func(s *marketsmodel.ListingSchedule) { s.Periods[0].Until = "" },
		func(s *marketsmodel.ListingSchedule) { s.Periods[1].From = "2020-06-30" },
		func(s *marketsmodel.ListingSchedule) { s.Periods[1].Until = "2025-01-01" },
		func(s *marketsmodel.ListingSchedule) { s.Periods[1].Ticker = "NOT VALID" },
		func(s *marketsmodel.ListingSchedule) { s.Periods = nil },
		func(s *marketsmodel.ListingSchedule) { s.Source = "" },
		func(s *marketsmodel.ListingSchedule) { s.Reason = "" },
		func(s *marketsmodel.ListingSchedule) { s.Name = " " },
		func(s *marketsmodel.ListingSchedule) { s.Version = 1 },
	} {
		schedule := sampleListingSchedule()
		change(&schedule)
		if schedule.Validate("US", "OLD", "2024-01-01", nil) == nil {
			t.Fatal("invalid listing schedule accepted", schedule)
		}
	}
}

func TestListingHistoryHTTP(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	const route = "/api/v1/finance/instruments/US-OLD/identity"
	request := func(method, user, key string, body any, code int) marketsmodel.ListingHistory {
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
		var out marketsmodel.ListingHistory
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
	if err := backend.Migrate(db); err != nil {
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
	}{{original.RecordedAt.Add(-time.Microsecond), "US-OLD"}, {original.RecordedAt, "US-NEW"}, {marketsmodel.ListingLatest, "US-NEWB"}} {
		prices, e := marketsmodel.ResolveEquityListings(t.Context(), tx, listingSamples(), "2022-01-01", tc.known)
		if e != nil || prices["first"].Listing != tc.want {
			t.Fatal(tc, prices, e)
		}
	}
}
