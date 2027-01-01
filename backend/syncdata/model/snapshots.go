package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/platform"
	"log"
	"time"
)

// The local date can jump from 23:59 to 01:00 (including in Cairo).
// Find the first instant beyond a calendar date even if midnight is skipped
// or repeated, then use PostgreSQL's microsecond timestamp resolution.
func DayEnd(day time.Time, zone *time.Location) time.Time {
	y, m, d := day.Date()
	key := day.Format(time.DateOnly)
	end := time.Date(y, m, d+1, 0, 0, 0, 0, zone)
	if end.Format(time.DateOnly) > key && end.Add(-time.Microsecond).Format(time.DateOnly) == key {
		return end.Add(-time.Microsecond)
	}
	lo, hi := end.Add(-26*time.Hour).Unix(), end.Add(26*time.Hour).Unix()
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if time.Unix(mid, 0).In(zone).Format(time.DateOnly) <= key {
			lo = mid
		} else {
			hi = mid
		}
	}
	return time.Unix(hi, 0).In(zone).Add(-time.Microsecond)
}

func SnapshotWorker(s *platform.Server, ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		// Commit separately per day. A crash resumes at the first uncovered
		// day and a long correction cannot monopolize the household lock.
		for range 7 {
			advanced, err := SnapshotDay(s, ctx, time.Now())
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("valuation snapshot deferred: %T", err)
				}
				break
			}
			if !advanced {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func SnapshotDay(s *platform.Server, ctx context.Context, now time.Time) (bool, error) {
	tx, err := s.Db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var base string
	// Event recording and interactive valuation use the database clock.
	// A worker clock slightly behind PostgreSQL must not omit newly committed
	// certificate or position events from a corrected snapshot's fingerprint.
	var earliest, known time.Time
	err = tx.QueryRowContext(ctx, `SELECT currency,started,clock_timestamp() FROM household CROSS JOIN finance_history_start`).Scan(&base, &earliest, &known)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	today := now.In(s.Zone).Format(time.DateOnly)
	var day string
	err = tx.QueryRowContext(ctx, `SELECT greatest(next_day,$1::date)::text FROM finance_snapshot_cursor
	  WHERE next_day<$2::date FOR UPDATE SKIP LOCKED`, earliest.In(s.Zone).Format(time.DateOnly), today).Scan(&day)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return false, err
	}
	if day >= today {
		_, err = tx.ExecContext(ctx, "UPDATE finance_snapshot_cursor SET next_day=$1", today)
		if err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	// Calendar arithmetic, not a fixed 24 hours, handles days with DST changes.
	next := date.AddDate(0, 0, 1)
	end := DayEnd(date, s.Zone)
	rows, err := tx.QueryContext(ctx, "SELECT id FROM members WHERE active ORDER BY id")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var members []string
	for rows.Next() {
		var actor string
		if err = rows.Scan(&actor); err != nil {
			return false, err
		}
		members = append(members, actor)
	}
	if err = rows.Err(); err != nil {
		return false, err
	}
	for _, actor := range members {
		for _, scope := range []string{"mine", "household"} {
			for _, mode := range []string{"recorded", "corrected"} {
				request := financemodel.ValuationRequest{Actor: actor, Scope: scope, Mode: mode, Base: base, Earliest: earliest, Cutoff: end, Day: day, Now: known}
				result, err := request.Calculate(ctx, tx)
				if err != nil {
					return false, err
				}
				raw, err := json.Marshal(result)
				if err != nil {
					return false, err
				}
				_, err = tx.ExecContext(ctx, `WITH previous AS (
				   SELECT revision,fingerprint FROM finance_daily_snapshots
				    WHERE member=$1 AND scope=$2 AND day=$3 AND mode=$4 ORDER BY revision DESC LIMIT 1
				 ) INSERT INTO finance_daily_snapshots(member,scope,day,mode,revision,fingerprint,result,event_ids,certificate_events,equity_events)
				 SELECT $1,$2,$3,$4,coalesce((SELECT revision FROM previous),0)+1,$5,$6,$7,$8,$9
				 WHERE (SELECT fingerprint FROM previous) IS DISTINCT FROM $5`, actor, scope, day, mode, request.Fingerprint, raw, request.EventIDs, request.CertificateEvents, request.EquityEvents)
				if err != nil {
					return false, err
				}
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE finance_snapshot_cursor SET next_day=$1`, next.Format(time.DateOnly)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
