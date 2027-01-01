package sessions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	activitypkg "lifeos/backend/activity"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"log"
	"slices"
	"strconv"
	"time"
)

func dailySchedule(a platform.AppRequest, id string, v dailyrecords.DailyRecord, now time.Time) error {
	if v.Done {
		if e := activitypkg.ResolveDailyNotices(a, id); e != nil {
			return e
		}
	}
	if v.Kind != "preferences" && v.Reminder == 0 && dailyrecords.DailyTransient(v) {
		return nil
	}
	at := dailyrecords.DailyNext(v, now)
	if at.IsZero() {
		_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_daily_due WHERE item=$1", id)
		return e
	}
	_, e := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_daily_due(item,due) VALUES($1,$2) ON CONFLICT(item) DO UPDATE SET due=excluded.due", id, at)
	return e
}

func DailyWorker(s *platform.Server, ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for ctx.Err() == nil {
		for i := 0; i < 200; i++ {
			ok, e := DailyDue(s, ctx, time.Now())
			if e != nil {
				if ctx.Err() == nil {
					log.Print("Daily scheduled review deferred")
				}
				break
			}
			if !ok {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func DailyDue(s *platform.Server, ctx context.Context, now time.Time) (bool, error) {
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	var id, owner string
	var due time.Time
	e = tx.QueryRowContext(ctx, `SELECT d.item,i.owner,d.due FROM lifeos_daily_due d JOIN lifeos_item i ON i.app=d.app AND i.id=d.item
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app=i.app
 WHERE d.due<=$1 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 ORDER BY d.due LIMIT 1 FOR UPDATE OF i,d SKIP LOCKED`, now).Scan(&id, &owner, &due)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "daily"}}
	x, e := a.Get(id, false)
	if e != nil {
		return false, e
	}
	var v dailyrecords.DailyRecord
	if e = json.Unmarshal(x.Data, &v); e != nil {
		return false, e
	}
	if v.Kind == "preferences" {
		loc, e := time.LoadLocation(v.Zone)
		if e != nil {
			return false, e
		}
		day := due.In(loc)
		weekly := v.Options["weeklySummary"] == "yes" && day.Weekday() == time.Sunday
		if v.Options["mode"] != "Passive" && now.Sub(due) < 24*time.Hour && (weekly || v.Options["dailySummary"] == "yes") {
			key := "daily-summary"
			if weekly {
				key = "weekly-summary"
			}
			if e = activitypkg.Notice(a, key, day.Format(time.DateOnly)); e != nil {
				return false, e
			}
		}
		if n, err := strconv.Atoi(v.Options["retention"]); err == nil && slices.Contains([]int{30, 90, 180, 365}, n) {
			_, e = tx.ExecContext(ctx, `DELETE FROM lifeos_item WHERE app='daily' AND owner=$1 AND kind IN ('usage','browser','timeline','activity','override','completion') AND changed<$2`, owner, now.In(loc).AddDate(0, 0, -n))
			if e != nil {
				return false, e
			}
		}
	} else if v.Kind == "shift" {
		if e = shiftBoundary(a, v, due, now); e != nil {
			return false, e
		}
		// A lead reminder, start and finish can fall within one polling period.
		if now.Sub(due) < time.Hour {
			now = due
		}
	} else if v.Kind == "routine-run" && v.Run != nil && !v.Done {
		changed, err := TickRun(a, &v, now)
		if err != nil {
			return false, err
		}
		if changed {
			if e = SaveRun(a, x, v, now, false); e != nil {
				return false, e
			}
			return true, tx.Commit()
		}
	} else if v.ScheduledFocus() && dailyrecords.RoutineDue(v, due) {
		if e = beginScheduledFocus(a, x, v, due, now); e != nil {
			return false, e
		}
	} else if v.AutoRoutine() && dailyrecords.RoutineDue(v, due) {
		ok, err := dailyrecords.AutomaticRoutinesAllowed(a, "Scheduled")
		if err != nil {
			return false, err
		}
		if ok && now.Sub(due) < time.Hour {
			if err = StartRun(a, x, v, now, due, "scheduled", -1); err != nil {
				return false, err
			}
			if err = activitypkg.DueNotice(a, id, due); err != nil {
				return false, err
			}
		}
	} else if now.Sub(due) < time.Hour && !v.Done {
		if e = activitypkg.DueNotice(a, id, due); e != nil {
			return false, e
		}
	}
	// A delayed lead reminder must not skip the actual start that followed it.
	if (v.AutoRoutine() || v.ScheduledFocus()) && !dailyrecords.RoutineDue(v, due) && now.Sub(due) < time.Hour {
		now = due
	}
	if e = dailySchedule(a, id, v, now); e != nil {
		return false, e
	}
	return true, tx.Commit()
}
