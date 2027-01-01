package service

import (
	"database/sql"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/platform"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"time"
)

// Any published revision is matched against a fresh authorization check.
// A saved value is never a grant to see a formerly shared asset.
func Valuation(s *platform.Server, tx *sql.Tx, r *http.Request, actor, base string) (any, error) {
	ctx := r.Context()
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "mine"
	}
	if scope != "mine" && scope != "household" {
		return nil, platform.Bad("Unknown account scope")
	}
	mode := q.Get("mode")
	if mode == "" {
		mode = "recorded"
	}
	if mode != "recorded" && mode != "corrected" {
		return nil, platform.Bad("Choose recorded or corrected history")
	}
	var earliest, now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT started,clock_timestamp() FROM finance_history_start").Scan(&earliest, &now); err != nil {
		return nil, err
	}
	zone := s.Zone
	if zone == nil {
		zone = time.UTC
	}
	cutoff := now
	if date := q.Get("as_of"); date != "" {
		if day, e := time.Parse(time.DateOnly, date); e == nil {
			if date > now.In(zone).Format(time.DateOnly) {
				return nil, platform.Bad("Choose a date through today")
			}
			cutoff = syncdatamodel.DayEnd(day, zone)
			if cutoff.After(now) {
				cutoff = now
			}
		} else if instant, e := time.Parse(time.RFC3339Nano, date); e == nil && !instant.After(now) {
			cutoff = instant
		} else {
			return nil, platform.Bad("Choose a past date or timestamp with an offset")
		}
	}
	if cutoff.Before(earliest) {
		return nil, platform.Bad("Account history starts on " + earliest.In(zone).Format(time.DateOnly) + ". Earlier balances are unknown.")
	}
	day := cutoff.In(zone).Format(time.DateOnly)
	v := financemodel.ValuationRequest{Actor: actor, Base: base, Scope: scope, Mode: mode, Day: day, Earliest: earliest, Cutoff: cutoff, Now: now}
	output, err := v.Calculate(ctx, tx)
	if err != nil {
		return nil, err
	}
	if day == q.Get("as_of") && cutoff.Before(now) {
		var revision int
		err = tx.QueryRowContext(ctx, `SELECT revision FROM finance_daily_snapshots
		  WHERE member=$1 AND scope=$2 AND day=$3 AND mode=$4 AND fingerprint=$5
		  ORDER BY revision DESC LIMIT 1`, actor, scope, day, mode, v.Fingerprint).Scan(&revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if revision > 0 {
			output["snapshotRevision"] = revision
		}
	}
	return output, nil
}
