package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"lifeos/internal/finance"
)

// A revision contains the complete, explicitly supplied schedule for one
// security. New information never changes an earlier knowledge cutoff.
const listingHistorySchema = `
CREATE TABLE IF NOT EXISTS finance_listing_revision (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  security_id text NOT NULL,
  version int NOT NULL CHECK(version>0),
  market text NOT NULL CHECK(market IN ('US','EGX')),
  name text NOT NULL CHECK(name<>''),
  periods jsonb NOT NULL CHECK(jsonb_array_length(periods) BETWEEN 1 AND 50),
  source text NOT NULL CHECK(source<>''),
  reason text NOT NULL CHECK(reason<>''),
  author text NOT NULL REFERENCES members(id),
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  key_hash text NOT NULL,
  fingerprint text NOT NULL,
  UNIQUE(author,key_hash),
  UNIQUE(security_id,version)
);
CREATE INDEX IF NOT EXISTS listing_revision_time ON finance_listing_revision(security_id,recorded_at DESC,seq DESC);
CREATE OR REPLACE TRIGGER immutable_listing_history BEFORE UPDATE OR DELETE ON finance_listing_revision
  FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
`

// From is inclusive and Until is exclusive. A symbol can legitimately be
// assigned to another issuer on the exact day an earlier assignment ends.
type listingPeriod struct {
	Ticker string `json:"ticker"`
	From   string `json:"from"`
	Until  string `json:"until,omitempty"`
}

func (p listingPeriod) includes(day string) bool {
	return p.From <= day && (p.Until == "" || day < p.Until)
}

type listingSchedule struct {
	SecurityID string          `json:"securityId,omitempty"`
	Version    int             `json:"version"`
	Name       string          `json:"name"`
	Source     string          `json:"source"`
	Reason     string          `json:"reason"`
	Periods    []listingPeriod `json:"periods"`
}

func (schedule listingSchedule) contains(ticker string) bool {
	for _, period := range schedule.Periods {
		if period.Ticker == ticker {
			return true
		}
	}
	return false
}

type listingRevision struct {
	listingSchedule
	Market     string    `json:"market"`
	Author     string    `json:"author"`
	RecordedAt time.Time `json:"recordedAt"`
	Seq        int64     `json:"-"`
}

type listingHistory struct {
	Listing    string            `json:"listing"`
	Securities []listingRevision `json:"securities"`
	History    []listingRevision `json:"history"`
}

// A retired symbol need not appear in a current provider's catalogue. Validate
// the venue and symbol syntax separately from live price availability.
func validListingTicker(market, ticker string) bool {
	currency := "USD"
	if market == "EGX" {
		currency = "EGP"
	} else if market != "US" {
		return false
	}
	return (finance.Instrument{Market: market, Ticker: ticker}).Valid(currency)
}

func listingDay(day, today string) bool {
	stamp, err := time.Parse(time.DateOnly, day)
	return err == nil && stamp.Year() >= 1900 && day <= today
}

func (schedule *listingSchedule) validate(market, ticker, today string, current []listingRevision) error {
	schedule.Name = strings.TrimSpace(schedule.Name)
	schedule.Source = strings.TrimSpace(schedule.Source)
	schedule.Reason = strings.TrimSpace(schedule.Reason)
	if schedule.Name == "" || !finance.ValidLabel(schedule.Name, 170) || schedule.Source == "" || !finance.ValidLabel(schedule.Source, 500) ||
		schedule.Reason == "" || !finance.ValidLabel(schedule.Reason, 1000) {
		return bad("Enter the security name, source and reason on one line each")
	}
	if len(schedule.Periods) < 1 || len(schedule.Periods) > 50 {
		return bad("Enter between 1 and 50 symbol periods")
	}
	for index, period := range schedule.Periods {
		period.Ticker = strings.ToUpper(strings.TrimSpace(period.Ticker))
		if !validListingTicker(market, period.Ticker) {
			return bad("Enter a ticker for the selected exchange")
		}
		if !listingDay(period.From, today) || (period.Until != "" && (!listingDay(period.Until, today) || period.Until <= period.From)) {
			return bad("Use an effective date through today and a later exclusive end date through today")
		}
		if index > 0 {
			prev := schedule.Periods[index-1]
			if prev.Until == "" || period.From < prev.Until {
				return bad("Sort symbol periods by date without overlaps. Only the last can be open")
			}
		}
		schedule.Periods[index] = period
	}
	if (schedule.SecurityID == "" && schedule.Version != 0) || (schedule.SecurityID != "" && schedule.Version <= 0) {
		return bad("Use version zero for a new security or supply the existing security and version")
	}
	found, related := false, schedule.contains(ticker)
	for _, other := range current {
		if other.Market != market {
			continue
		}
		if other.SecurityID == schedule.SecurityID {
			if other.Version != schedule.Version {
				return problem{409, "Security history changed. Reload it before saving"}
			}
			found = true
			related = related || other.contains(ticker)
			continue
		}
		for _, existing := range other.Periods {
			for _, proposed := range schedule.Periods {
				if existing.Ticker == proposed.Ticker && (existing.includes(proposed.From) || proposed.includes(existing.From)) {
					return problem{409, "That symbol already belongs to another security during this period"}
				}
			}
		}
	}
	if schedule.SecurityID != "" && !found {
		return missing
	}
	if !related {
		return bad("Include the selected ticker in the security's history")
	}
	return nil
}

// Latest must be selected before filtering by symbol. Otherwise a correction
// that removes a mistaken alias could expose that alias from an older version.
func listingRevisions(ctx context.Context, tx *sql.Tx, market string, knownAt time.Time, latest bool) ([]listingRevision, error) {
	selectClause := "SELECT "
	if latest {
		selectClause += "DISTINCT ON (security_id) "
	}
	rows, err := tx.QueryContext(ctx, selectClause+`seq,security_id,version,market,name,periods,source,reason,author,recorded_at
		FROM finance_listing_revision
		WHERE ($1='' OR market=$1) AND recorded_at<=$2
		ORDER BY security_id,version DESC`, market, knownAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revisions []listingRevision
	for rows.Next() {
		var revision listingRevision
		var raw []byte
		if err = rows.Scan(&revision.Seq, &revision.SecurityID, &revision.Version, &revision.Market, &revision.Name, &raw,
			&revision.Source, &revision.Reason, &revision.Author, &revision.RecordedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &revision.Periods); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	return revisions, rows.Err()
}

func readListingHistory(ctx context.Context, tx *sql.Tx, market, ticker string) (listingHistory, error) {
	out := listingHistory{Listing: market + "-" + ticker, Securities: []listingRevision{}, History: []listingRevision{}}
	revisions, err := listingRevisions(ctx, tx, market, listingLatest, false)
	if err != nil {
		return out, err
	}
	related := map[string]bool{}
	for _, rev := range revisions {
		if rev.contains(ticker) {
			related[rev.SecurityID] = true
		}
	}
	seen := map[string]bool{}
	for _, rev := range revisions {
		if !related[rev.SecurityID] {
			continue
		}
		if seen[rev.SecurityID] {
			out.History = append(out.History, rev)
		} else {
			out.Securities = append(out.Securities, rev)
			seen[rev.SecurityID] = true
		}
	}
	return out, nil
}

// The latest committed revision is required after a local insert even when
// the database's wall clock is ahead of the application server's.
var listingLatest = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

func (s *server) listingHistoryRoutes(register func(string, endpoint)) {
	const path = financeRoot + "instruments/{id}/identity"
	register("GET "+path, s.listingHistoryRequest)
	register("POST "+path, s.listingHistoryRequest)
}

func (s *server) listingHistoryRequest(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	// Serializing owner updates on the household row closes the race between
	// checking for a conflicting ticker and appending either issuer's revision.
	st, err := loadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	if write && st.Me.Role != "owner" {
		return nil, forbidden
	}
	market, ticker, ok := strings.Cut(r.PathValue("id"), "-")
	if !ok || !validListingTicker(market, ticker) {
		return nil, missing
	}
	if write {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" || len(key) > 256 {
			return nil, bad("Supply an Idempotency-Key up to 256 bytes")
		}
		var schedule listingSchedule
		if err = decode(r, &schedule); err != nil {
			return nil, err
		}
		raw, e := json.Marshal(schedule)
		if e != nil {
			return nil, e
		}
		fingerprint := digest(r.PathValue("id") + "\x00" + string(raw))
		var previous string
		err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM finance_listing_revision WHERE author=$1 AND key_hash=$2`,
			st.Me.ID, digest(key)).Scan(&previous)
		switch {
		case err == nil:
			if previous != fingerprint {
				return nil, problem{409, "Request key already used for a different listing change"}
			}
		case errors.Is(err, sql.ErrNoRows):
			current, e := listingRevisions(ctx, tx, market, listingLatest, true)
			if e != nil {
				return nil, e
			}
			if e = schedule.validate(market, ticker, time.Now().In(s.zone).Format(time.DateOnly), current); e != nil {
				return nil, e
			}
			if schedule.SecurityID == "" {
				schedule.SecurityID = "security_" + randomID()
			}
			periods, e := json.Marshal(schedule.Periods)
			if e != nil {
				return nil, e
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO finance_listing_revision
				(security_id,version,market,name,periods,source,reason,author,key_hash,fingerprint)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, schedule.SecurityID, schedule.Version+1,
				market, schedule.Name, periods, schedule.Source, schedule.Reason, st.Me.ID, digest(key), fingerprint)
			if err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}
	result, err := readListingHistory(ctx, tx, market, ticker)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if write {
		select {
		case s.stockWake <- struct{}{}:
		default:
		}
	}
	return result, nil
}
