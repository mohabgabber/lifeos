package records

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// A widget ticket cannot be used as a login, select a different day, request
// other metrics or open the app. Re-read revocations and PINs on every use.
func WidgetRefresh(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Widget ")
	if !ok || len(token) != 43 {
		return nil, platform.Unauthenticated
	}
	if e := platform.Decode(r, &struct{}{}); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	proof := platform.Digest("daily-widget/" + token)
	var raw []byte
	base := platform.AppSession{App: "daily"}
	var recent bool
	e = tx.QueryRowContext(ctx, `SELECT w.session_key,s.member,m.role,w.selection,
 coalesce(w.last_read>now()-interval '60 seconds',false) FROM lifeos_daily_widget w
 JOIN sessions s ON s.digest=w.session_key JOIN members m ON m.id=s.member
 WHERE w.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m FOR UPDATE OF w`, proof).
		Scan(&base.Session, &base.ID, &base.Role, &raw, &recent)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, platform.Unauthenticated
	}
	if e != nil {
		return nil, e
	}
	gate, e := s.AppPolicy(ctx, tx, base)
	if e != nil {
		return nil, e
	}
	raw, e = platform.AppSeal("daily", base.ID, "widget/"+proof, raw, false)
	if e != nil {
		return nil, e
	}
	var selection dailymodel.WidgetSelection
	if e = json.Unmarshal(raw, &selection); e != nil {
		return nil, e
	}
	access, cards, e := dailymodel.WidgetAccess(s, platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}, selection.Cards)
	if e != nil {
		return nil, e
	}
	if recent {
		return nil, platform.Problem{Code: 429, Text: "Refresh later"}
	}
	loc, e := time.LoadLocation(selection.Zone)
	if e != nil {
		return nil, e
	}
	now := time.Now().In(loc)
	result, e := widgetSnapshot(access, cards, now)
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE lifeos_daily_widget SET last_read=now() WHERE proof=$1", proof); e != nil {
		return nil, e
	}
	for _, a := range access {
		if e = a.Check(); e != nil {
			return nil, e
		}
	}
	return result, tx.Commit()
}

func widgetSnapshot(access dailymodel.DailyAccess, cards []string, now time.Time) (platform.Fields, error) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	next := day.AddDate(0, 0, 1)
	until := min(next.UnixMilli(), now.Add(30*time.Minute).UnixMilli())
	for _, g := range access {
		until = min(until, g.Until.UnixMilli())
	}
	wants := func(name string) bool { return slices.Contains(cards, name) }
	var entries []healthmodel.HealthRow
	if h, ok := access["health"]; ok {
		e := dailymodel.WidgetRows(h, []string{"entry"}, func(x platform.AppItem) error {
			var v healthmodel.HealthEntry
			if e := json.Unmarshal(x.Data, &v); e != nil {
				return e
			}
			if v.At.Before(next) && (!v.At.Before(day) || v.End.After(day)) &&
				(v.Type == "steps" && wants("Steps") || v.Type == "sleep" && wants("Sleep") || v.Type == "water" && wants("Water")) {
				entries = append(entries, healthmodel.HealthRow{ID: x.ID, Version: x.Version, Changed: x.Changed, Entry: v})
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	var state dailymodel.FocusState
	if m, ok := access["mind"]; ok {
		e := dailymodel.WidgetRows(m, []string{"timer"}, func(x platform.AppItem) error {
			if x.Parent != "focus" {
				return nil
			}
			if err := json.Unmarshal(x.Data, &state); err != nil {
				return err
			}
			// Project the current interval without advancing the saved timer,
			// claiming an alert or sending a notice from the launcher.
			state.Advance(now.UnixMilli(), false)
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	var kinds []string
	if wants("Planner") {
		kinds = append(kinds, "appointment")
	}
	if wants("Routine") {
		kinds = append(kinds, "routine-run")
	}
	if wants("Usage") {
		kinds = append(kinds, "usage")
	}
	if wants("Sleep") {
		kinds = append(kinds, "sleep")
	}
	if wants("Sleep") || wants("Focus") {
		kinds = append(kinds, "timeline", "classification", "work", "activity")
	}
	if _, ok := access["health"]; ok {
		kinds = append(kinds, "measurement")
	}
	kinds = slices.DeleteFunc(kinds, func(k string) bool { _, ok := access[dailymodel.DailyScope(k)]; return !ok })
	var records []DailyRecord
	var items []platform.AppItem
	var upcoming int64
	var step, total int
	err := dailymodel.WidgetRows(access["daily"], kinds, func(x platform.AppItem) error {
		var v DailyRecord
		if e := json.Unmarshal(x.Data, &v); e != nil {
			return e
		}
		if v.Shared {
			return nil
		}
		switch v.Kind {
		case "appointment":
			if !v.Done {
				for _, d := range []time.Time{day, next} {
					if start, _, ok := DailyOccurs(v, d); ok && start >= now.UnixMilli() && (upcoming == 0 || start < upcoming) {
						upcoming = start
					}
				}
			}
		case "routine-run":
			if !v.Done && v.Run != nil && step == 0 && v.Run.Index >= 0 && v.Run.Index < len(v.Steps) {
				step, total = v.Run.Index+1, len(v.Steps)
			}
		default:
			if v.Kind == "classification" || v.Start < next.UnixMilli() && max(v.Start, v.End) >= day.UnixMilli() {
				items = append(items, x)
				records = append(records, v)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	report := DailyReport(day, 1, records, entries, nil, state, nil, items)
	values := report["days"].([]dailymodel.DailyDay)[0].Values
	out := []platform.Fields{}
	for _, name := range cards {
		cell := platform.Fields{"key": name}
		switch name {
		case "Routine":
			if total > 0 {
				cell["value"] = step
				cell["total"] = total
			}
		case "Planner":
			if upcoming > 0 {
				cell["at"] = upcoming
				until = min(until, upcoming)
			}
		case "Focus":
			if state.PausedAt > 0 {
				cell["paused"] = true
			} else if state.Phase == "focus" && state.End > now.UnixMilli() {
				cell["end"] = state.End
			} else if n, ok := values["focus"]; ok {
				cell["value"] = math.Round(n)
			}
		default:
			k := strings.ToLower(name)
			if name == "Usage" {
				k = "screen"
			}
			n, ok := values[k]
			if ok {
				cell["value"] = n
			}
			if name == "Steps" && WidgetPhoneOnly(entries, day, n, ok) {
				cell["phone"] = true
			}
		}
		out = append(out, cell)
	}
	return platform.Fields{"cards": out, "sample": now.UnixMilli(), "until": until, "day": day.Format(time.DateOnly)}, nil
}

// Mirror the foreground source check. A live phone count may not displace
// a correction or another provider's contribution.
func WidgetPhoneOnly(entries []healthmodel.HealthRow, day time.Time, n float64, known bool) bool {
	seen := false
	for _, r := range entries {
		v := r.Entry
		if v.Type != "steps" {
			continue
		}
		if seen || v.Source != "Phone sensor" || v.Mode != "sensor" || v.External != "steps/"+day.Format(time.DateOnly)+"/"+day.Location().String() || !v.At.Equal(day) || !v.End.Equal(day.AddDate(0, 0, 1)) || v.Value != n {
			return false
		}
		seen = true
	}
	return seen == known
}
