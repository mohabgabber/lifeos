package markets

import (
	"database/sql"
	"encoding/json"
	"errors"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
	"strings"
	"time"
)

func ListingHistoryRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	const path = marketsmodel.FinanceRoot + "instruments/{id}/identity"
	register("GET "+path, platform.BindEndpoint(s, listingHistoryRequest))
	register("POST "+path, platform.BindEndpoint(s, listingHistoryRequest))
}

func listingHistoryRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	// Serializing owner updates on the household row closes the race between
	// checking for a conflicting ticker and appending either issuer's revision.
	st, err := financeservice.LoadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	if write && st.Me.Role != "owner" {
		return nil, platform.Forbidden
	}
	market, ticker, ok := strings.Cut(r.PathValue("id"), "-")
	if !ok || !marketsmodel.ValidListingTicker(market, ticker) {
		return nil, platform.Missing
	}
	if write {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" || len(key) > 256 {
			return nil, platform.Bad("Supply an Idempotency-Key up to 256 bytes")
		}
		var schedule marketsmodel.ListingSchedule
		if err = platform.Decode(r, &schedule); err != nil {
			return nil, err
		}
		raw, e := json.Marshal(schedule)
		if e != nil {
			return nil, e
		}
		fingerprint := platform.Digest(r.PathValue("id") + "\x00" + string(raw))
		var previous string
		err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM finance_listing_revision WHERE author=$1 AND key_hash=$2`,
			st.Me.ID, platform.Digest(key)).Scan(&previous)
		switch {
		case err == nil:
			if previous != fingerprint {
				return nil, platform.Problem{Code: 409, Text: "Request key already used for a different listing change"}
			}
		case errors.Is(err, sql.ErrNoRows):
			current, e := marketsmodel.ListingRevisions(ctx, tx, market, marketsmodel.ListingLatest, true)
			if e != nil {
				return nil, e
			}
			if e = schedule.Validate(market, ticker, time.Now().In(s.Zone).Format(time.DateOnly), current); e != nil {
				return nil, e
			}
			if schedule.SecurityID == "" {
				schedule.SecurityID = "security_" + platform.RandomID()
			}
			periods, e := json.Marshal(schedule.Periods)
			if e != nil {
				return nil, e
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO finance_listing_revision
				(security_id,version,market,name,periods,source,reason,author,key_hash,fingerprint)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, schedule.SecurityID, schedule.Version+1,
				market, schedule.Name, periods, schedule.Source, schedule.Reason, st.Me.ID, platform.Digest(key), fingerprint)
			if err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}
	result, err := marketsmodel.ReadListingHistory(ctx, tx, market, ticker)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if write {
		select {
		case s.StockWake <- struct{}{}:
		default:
		}
	}
	return result, nil
}
