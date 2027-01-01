package activity

import (
	"database/sql"
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	systemmodel "lifeos/backend/system/model"
	"slices"
	"time"
)

// Delivery is advisory only. The inbox remains the same authenticated,
// cross-device history even when another device owns the attention signal.
type noticeContext struct {
	Quiet     bool
	BusyUntil time.Time
	Device    string
}

func loadNoticeContext(s *platform.Server, a platform.AppRequest, now time.Time) (noticeContext, error) {
	p, loc := systemmodel.MemberLocalTime(a)
	now = now.In(loc)
	state := noticeContext{Quiet: !p.Notifications || systemmodel.QuietHoursActive(now, p)}
	err := a.Tx.QueryRowContext(a.Ctx, `SELECT d.client FROM lifeos_device d JOIN sessions s ON s.digest=d.session_key
 WHERE s.member=$1 AND s.expires>now() AND d.active_at > now()-interval '75 seconds'
 ORDER BY CASE d.client WHEN 'Windows' THEN 0 WHEN 'Web' THEN 1 ELSE 2 END, d.active_at DESC LIMIT 1`, a.ID).Scan(&state.Device)
	if err != nil && err != sql.ErrNoRows {
		return state, err
	}
	if state.Device == "" {
		state.Device = "Android"
	}
	if b, ok, err := dailymodel.WellbeingSource(s, a, "mind", true); err != nil {
		return state, err
	} else if ok {
		// Read-only. Polling must never hold the timer's lock or start a focus session.
		err = dailymodel.LifePrivate(b, "timer", func(x platform.AppItem) error {
			if x.Parent != "focus" {
				return nil
			}
			var t dailymodel.FocusState
			if e := json.Unmarshal(x.Data, &t); e != nil {
				return e
			}
			t.Advance(now.UnixMilli(), false)
			if t.Phase == "focus" && t.PausedAt == 0 && t.End > now.UnixMilli() {
				state.BusyUntil = time.UnixMilli(t.End)
			}
			return nil
		})
		if err != nil {
			return state, err
		}
	}
	if b, ok, err := dailymodel.WellbeingSource(s, a, "daily", true); err != nil {
		return state, err
	} else if ok {
		// Do not expose titles, sources or contents through notification state.
		_, events, err := dailyrecords.WellbeingCalendar(b, []string{"event", "appointment", "block"}, true)
		if err != nil {
			return state, err
		}
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		for _, v := range events {
			if v.Done || v.End-v.Start >= 24*3600000 {
				continue
			}
			start, end, ok := dailyrecords.DailyOccurs(v, day)
			if ok && now.UnixMilli() >= start && now.UnixMilli() < end && time.UnixMilli(end).After(state.BusyUntil) {
				state.BusyUntil = time.UnixMilli(end)
			}
		}
	}
	return state, nil
}

func noticeSilent(state noticeContext, channel, event string, rule profilemodel.NotificationRule, configured bool) bool {
	if state.Quiet || rule.Priority == "quiet" {
		return true
	}
	if rule.Priority == "high" || slices.Contains([]string{"shield-outage", "shield-threats", "interval", "radio-alarm", "notification-test"}, event) {
		return false
	}
	if !state.BusyUntil.IsZero() {
		return true
	}
	if state.Device == "" || channel == state.Device {
		return false
	}
	return !configured || (state.Device == "Windows" && rule.Windows || state.Device == "Android" && rule.Android || state.Device == "Web" && rule.Web)
}

// Notice subjects remain opaque, including for a batch of simultaneous reminders.
// Complete the grouped alert only after every linked reminder has been completed.
func DueNotice(a platform.AppRequest, item string, due time.Time) error {
	key := due.UTC().Truncate(5 * time.Minute).Format(time.RFC3339)
	if e := Notice(a, "daily-reminder", key); e != nil {
		return e
	}
	_, err := a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_notice_link(notice,item)
 SELECT id,$3 FROM lifeos_notice WHERE member=$1 AND app='daily' AND event='daily-reminder' AND subject=$2 ON CONFLICT DO NOTHING`, a.ID, platform.Digest(key), platform.Digest(item))
	return err
}

func ResolveDailyNotices(a platform.AppRequest, item string) error {
	_, err := a.Tx.ExecContext(a.Ctx, `WITH ended AS (
 DELETE FROM lifeos_notice_link l USING lifeos_notice n WHERE n.id=l.notice AND n.member=$1 AND n.app='daily' AND l.item=$2 RETURNING l.notice
 ) UPDATE lifeos_notice n SET seen=true,dismissed=true WHERE n.id IN (SELECT notice FROM ended)
 AND NOT EXISTS(SELECT FROM lifeos_notice_link x WHERE x.notice=n.id AND x.item<>$2)`, a.ID, platform.Digest(item))
	return err
}
