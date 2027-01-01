package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"strconv"
	"strings"
	"time"
)

func (v DailyRecord) ApprovedFocus() bool {
	return !v.Done && (v.Kind == "profile" || v.Kind == "rule" && v.Options["approved"] == "yes") && v.Options["autoFocus"] == "yes"
}

func (v DailyRecord) ScheduledFocus() bool {
	return v.ApprovedFocus() && v.Options["focusWhen"] == "Scheduled"
}

func (v DailyRecord) ValidateFocus() error {
	if v.Kind == "focus-log" {
		return platform.Bad("Daily maintains focus history")
	}
	if v.Options["autoFocus"] != "yes" {
		return nil
	}
	if (v.Kind != "profile" && v.Kind != "rule") || v.Start <= 0 || v.End-v.Start < 60000 || v.End-v.Start > 180*60000 || (v.End-v.Start)%60000 != 0 || len(v.Title) > 250 {
		return platform.Bad("Use a short profile name and one to 180 whole minutes")
	}
	if n := v.Values["break"]; n < 0 || n > 90 || n != float64(int(n)) {
		return platform.Bad("Use a break of one to 90 minutes")
	}
	if pause := v.Options["pauseThrough"]; pause != "" {
		if _, err := time.Parse(time.DateOnly, pause); err != nil {
			return platform.Bad("Choose a valid pause end date")
		}
	}
	if days := v.Options["focusDays"]; days != "" {
		last := '0'
		for _, d := range days {
			if d <= last || d > '7' {
				return platform.Bad("Choose valid days for automatic focus")
			}
			last = d
		}
	}
	if skip := v.Options["skipBusy"]; skip != "" && skip != "yes" && skip != "no" {
		return platform.Bad("Choose whether to skip busy times")
	}
	switch v.Options["focusWhen"] {
	case "Scheduled", "Work", "After work", "Routine", "Completion":
		return v.validateConditions()
	default:
		return platform.Bad("Choose a trigger to start focus")
	}
}

// A schedule never issues a grant. Respect the opt-in mode, current member
// policy and PIN protection on both sources, including when no client is open.
func CanScheduleFocus(a platform.AppRequest, trigger string) (bool, error) {
	k, e := platform.AppProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return false, e
	}
	item, e := a.Get(platform.Digest(k), false)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	var pref DailyRecord
	if e = json.Unmarshal(item.Data, &pref); e != nil {
		return false, e
	}
	if mode := pref.Options["mode"]; mode != "Proactive" && mode != "Custom" {
		return false, nil
	}
	if key := dailymodel.DailyStartControl(trigger, true); key == "" || !pref.Permits(key) {
		return false, nil
	}
	var enabled bool
	e = a.Tx.QueryRowContext(a.Ctx, `SELECT m.active AND
 (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 AND EXISTS (SELECT FROM sessions s WHERE s.member=m.id AND s.expires>clock_timestamp() AND ($2::text='' OR s.digest=$2)
 AND NOT EXISTS(SELECT FROM lifeos_app_lock k WHERE k.member=m.id AND k.app IN ('daily','mind')
 AND NOT EXISTS(SELECT FROM lifeos_app_grant g WHERE g.app=k.app AND g.member=m.id AND g.session_key=s.digest AND g.expires>clock_timestamp())))
 FROM members m LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.app='mind' AND p.member=m.id WHERE m.id=$1`, a.ID, a.Session).Scan(&enabled)
	return enabled, e
}

// Link by ID and revision. An edit or revoked approval invalidates the link,
// even if the routine was already running when the profile changed.
func RoutineFocus(a platform.AppRequest, f dailymodel.DailyStep) (platform.AppItem, DailyRecord, bool, error) {
	var profile DailyRecord
	row, e := a.Get(f.Profile, false)
	if errors.Is(e, sql.ErrNoRows) {
		return row, profile, false, nil
	}
	if e != nil {
		return row, profile, false, e
	}
	if !row.Owned || row.Version != f.Revision || (row.Kind != "profile" && row.Kind != "rule") {
		return row, profile, false, nil
	}
	if e = json.Unmarshal(row.Data, &profile); e != nil {
		return row, profile, false, e
	}
	return row, profile, profile.ApprovedFocus() && profile.Options["focusWhen"] == "Routine" && profile.Options["practice"] == "", nil
}

// The profile's own time zone determines the day. Rules can only narrow
// existing approved triggers. Never include another member's calendar or
// record event details in Mind history.
func FocusException(a platform.AppRequest, v DailyRecord, local time.Time) (string, error) {
	if until := v.Options["pauseThrough"]; until != "" && local.Format(time.DateOnly) <= until {
		return "Automatic starts paused", nil
	}
	weekday := 1 + (int(local.Weekday())+6)%7
	if days := v.Options["focusDays"]; days != "" && !strings.Contains(days, strconv.Itoa(weekday)) {
		return "Day excluded", nil
	}
	if v.NeedsRoutine() {
		if reason, e := routineException(a, v, local); e != nil || reason != "" {
			return reason, e
		}
	}
	var kinds []string
	shift := v.Options["shiftWindow"]
	if v.Options["skipBusy"] == "yes" {
		kinds = append(kinds, "appointment", "event")
	}
	if shift != "" {
		kinds = append(kinds, "shift")
	}
	if len(kinds) == 0 {
		return "", nil
	}
	during := false
	end := local.Add(time.Duration(v.End-v.Start) * time.Millisecond)
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind=ANY($3)", a.App, a.ID, kinds)
	if e != nil {
		return "", e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.ReadItem(rows)
		if err != nil {
			return "", err
		}
		var item DailyRecord
		if err = json.Unmarshal(x.Data, &item); err != nil {
			return "", err
		}
		if item.Done {
			continue
		}
		if x.Kind == "shift" {
			if _, _, active := DailyBetween(item, local, local.Add(time.Millisecond)); active {
				during = true
				if shift == "outside" {
					return "During a shift", nil
				}
			}
			continue
		}
		if _, _, busy := DailyBetween(item, local, end); busy {
			return "Calendar conflict", nil
		}
	}
	if e = rows.Err(); e != nil {
		return "", e
	}
	if shift == "during" && !during {
		return "Outside shift hours", nil
	}
	return "", nil
}
