package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

// A revision contains the complete, explicitly supplied schedule for one
// security. New information never changes an earlier knowledge cutoff.
const ListingHistorySchema = `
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
type ListingPeriod struct {
	Ticker string `json:"ticker"`
	From   string `json:"from"`
	Until  string `json:"until,omitempty"`
}

func (p ListingPeriod) includes(day string) bool {
	return p.From <= day && (p.Until == "" || day < p.Until)
}

type ListingSchedule struct {
	SecurityID string          `json:"securityId,omitempty"`
	Version    int             `json:"version"`
	Name       string          `json:"name"`
	Source     string          `json:"source"`
	Reason     string          `json:"reason"`
	Periods    []ListingPeriod `json:"periods"`
}

func (schedule ListingSchedule) contains(ticker string) bool {
	for _, period := range schedule.Periods {
		if period.Ticker == ticker {
			return true
		}
	}
	return false
}

type ListingRevision struct {
	ListingSchedule
	Market     string    `json:"market"`
	Author     string    `json:"author"`
	RecordedAt time.Time `json:"recordedAt"`
	Seq        int64     `json:"-"`
}

type ListingHistory struct {
	Listing    string            `json:"listing"`
	Securities []ListingRevision `json:"securities"`
	History    []ListingRevision `json:"history"`
}

// A retired symbol need not appear in a current provider's catalogue. Validate
// the venue and symbol syntax separately from live price availability.
func ValidListingTicker(market, ticker string) bool {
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

func (schedule *ListingSchedule) Validate(market, ticker, today string, current []ListingRevision) error {
	schedule.Name = strings.TrimSpace(schedule.Name)
	schedule.Source = strings.TrimSpace(schedule.Source)
	schedule.Reason = strings.TrimSpace(schedule.Reason)
	if schedule.Name == "" || !finance.ValidLabel(schedule.Name, 170) || schedule.Source == "" || !finance.ValidLabel(schedule.Source, 500) ||
		schedule.Reason == "" || !finance.ValidLabel(schedule.Reason, 1000) {
		return platform.Bad("Enter the security name, source and reason on one line each")
	}
	if len(schedule.Periods) < 1 || len(schedule.Periods) > 50 {
		return platform.Bad("Enter between 1 and 50 symbol periods")
	}
	for index, period := range schedule.Periods {
		period.Ticker = strings.ToUpper(strings.TrimSpace(period.Ticker))
		if !ValidListingTicker(market, period.Ticker) {
			return platform.Bad("Enter a ticker for the selected exchange")
		}
		if !listingDay(period.From, today) || (period.Until != "" && (!listingDay(period.Until, today) || period.Until <= period.From)) {
			return platform.Bad("Use an effective date through today and a later exclusive end date through today")
		}
		if index > 0 {
			prev := schedule.Periods[index-1]
			if prev.Until == "" || period.From < prev.Until {
				return platform.Bad("Sort symbol periods by date without overlaps. Only the last can be open")
			}
		}
		schedule.Periods[index] = period
	}
	if (schedule.SecurityID == "" && schedule.Version != 0) || (schedule.SecurityID != "" && schedule.Version <= 0) {
		return platform.Bad("Use version zero for a new security or supply the existing security and version")
	}
	found, related := false, schedule.contains(ticker)
	for _, other := range current {
		if other.Market != market {
			continue
		}
		if other.SecurityID == schedule.SecurityID {
			if other.Version != schedule.Version {
				return platform.Problem{Code: 409, Text: "Security history changed. Reload it before saving"}
			}
			found = true
			related = related || other.contains(ticker)
			continue
		}
		for _, existing := range other.Periods {
			for _, proposed := range schedule.Periods {
				if existing.Ticker == proposed.Ticker && (existing.includes(proposed.From) || proposed.includes(existing.From)) {
					return platform.Problem{Code: 409, Text: "That symbol already belongs to another security during this period"}
				}
			}
		}
	}
	if schedule.SecurityID != "" && !found {
		return platform.Missing
	}
	if !related {
		return platform.Bad("Include the selected ticker in the security's history")
	}
	return nil
}

// Latest must be selected before filtering by symbol. Otherwise a correction
// that removes a mistaken alias could expose that alias from an older version.
func ListingRevisions(ctx context.Context, tx *sql.Tx, market string, knownAt time.Time, latest bool) ([]ListingRevision, error) {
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
	var revisions []ListingRevision
	for rows.Next() {
		var revision ListingRevision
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

func ReadListingHistory(ctx context.Context, tx *sql.Tx, market, ticker string) (ListingHistory, error) {
	out := ListingHistory{Listing: market + "-" + ticker, Securities: []ListingRevision{}, History: []ListingRevision{}}
	revisions, err := ListingRevisions(ctx, tx, market, ListingLatest, false)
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
var ListingLatest = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
