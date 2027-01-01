package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

var widgetSources = map[string]string{
	"Steps": "health", "Water": "health", "Sleep": "health", "Focus": "mind",
	"Planner": "daily", "Routine": "daily", "Usage": "daily",
}

type widgetSelection struct {
	Cards []string `json:"cards"`
	Zone  string   `json:"zone"`
}

func (s *server) widgetAccess(a appRequest, cards []string) (dailyAccess, []string, error) {
	if a.Protected || a.check() != nil {
		return nil, nil, forbidden
	}
	allowed := dailyAccess{"daily": a}
	result := []string{}
	for _, key := range cards {
		source, ok := widgetSources[key]
		if !ok || slices.Contains(result, key) {
			return nil, nil, bad("Choose distinct widget figures")
		}
		if _, ok = allowed[source]; !ok {
			gate, e := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: source})
			if e != nil {
				return nil, nil, e
			}
			if gate.Protected || gate.check() != nil {
				continue
			}
			allowed[source] = appRequest{a.ctx, a.tx, gate}
		}
		result = append(result, key)
	}
	return allowed, result, nil
}

func (s *server) widgetSettings(a appRequest, r *http.Request) (any, error) {
	var in widgetSelection
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	if len(in.Cards) == 0 {
		_, e := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_daily_widget WHERE session_key=$1", a.Session)
		return done, e
	}
	if _, e := time.LoadLocation(in.Zone); e != nil || in.Zone == "" || in.Zone == "Local" || len(in.Cards) > 3 {
		return nil, bad("Choose up to three figures and a valid time zone")
	}
	_, cards, e := s.widgetAccess(a, in.Cards)
	if e != nil {
		return nil, e
	}
	if len(cards) != len(in.Cards) {
		return nil, forbidden
	}
	token := randomID()
	proof := digest("daily-widget/" + token)
	raw, e := json.Marshal(in)
	if e != nil {
		return nil, e
	}
	sealed, e := appSeal("daily", a.ID, "widget/"+proof, raw, true)
	if e != nil {
		return nil, e
	}
	_, e = a.tx.ExecContext(a.ctx, `INSERT INTO lifeos_daily_widget(session_key,proof,selection) VALUES ($1,$2,$3)
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,selection=excluded.selection,last_read=NULL`, a.Session, proof, sealed)
	if e != nil {
		return nil, e
	}
	return fields{"ticket": token}, nil
}

// A widget ticket cannot be used as a login, select a different day, request
// other metrics or open the app. Re-read revocations and PINs on every use.
func (s *server) widgetRefresh(_ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Widget ")
	if !ok || len(token) != 43 {
		return nil, unauthenticated
	}
	if e := decode(r, &struct{}{}); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	proof := digest("daily-widget/" + token)
	var raw []byte
	base := appSession{App: "daily"}
	var recent bool
	e = tx.QueryRowContext(ctx, `SELECT w.session_key,s.member,m.role,w.selection,
 coalesce(w.last_read>now()-interval '60 seconds',false) FROM lifeos_daily_widget w
 JOIN sessions s ON s.digest=w.session_key JOIN members m ON m.id=s.member
 WHERE w.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m FOR UPDATE OF w`, proof).
		Scan(&base.Session, &base.ID, &base.Role, &raw, &recent)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, unauthenticated
	}
	if e != nil {
		return nil, e
	}
	gate, e := s.appPolicy(ctx, tx, base)
	if e != nil {
		return nil, e
	}
	raw, e = appSeal("daily", base.ID, "widget/"+proof, raw, false)
	if e != nil {
		return nil, e
	}
	var selection widgetSelection
	if e = json.Unmarshal(raw, &selection); e != nil {
		return nil, e
	}
	access, cards, e := s.widgetAccess(appRequest{ctx, tx, gate}, selection.Cards)
	if e != nil {
		return nil, e
	}
	if recent {
		return nil, problem{429, "Refresh later"}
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
		if e = a.check(); e != nil {
			return nil, e
		}
	}
	return result, tx.Commit()
}

// Only private records for the requested fields. Do not load attachments,
// the journal, other members' records, or unrelated app settings.
func widgetRows(a appRequest, kinds []string, visit func(appItem) error) error {
	if len(kinds) == 0 {
		return nil
	}
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.audience='private' AND i.kind=ANY($3) ORDER BY i.id", a.App, a.ID, kinds)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return e
		}
		if e = visit(x); e != nil {
			return e
		}
	}
	return rows.Err()
}

func widgetSnapshot(access dailyAccess, cards []string, now time.Time) (fields, error) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	next := day.AddDate(0, 0, 1)
	until := min(next.UnixMilli(), now.Add(30*time.Minute).UnixMilli())
	for _, g := range access {
		until = min(until, g.Until.UnixMilli())
	}
	wants := func(name string) bool { return slices.Contains(cards, name) }
	var entries []healthRow
	if h, ok := access["health"]; ok {
		e := widgetRows(h, []string{"entry"}, func(x appItem) error {
			var v healthEntry
			if e := json.Unmarshal(x.Data, &v); e != nil {
				return e
			}
			if v.At.Before(next) && (!v.At.Before(day) || v.End.After(day)) &&
				(v.Type == "steps" && wants("Steps") || v.Type == "sleep" && wants("Sleep") || v.Type == "water" && wants("Water")) {
				entries = append(entries, healthRow{x.ID, x.Version, x.Changed, v})
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	var state focusState
	if m, ok := access["mind"]; ok {
		e := widgetRows(m, []string{"timer"}, func(x appItem) error {
			if x.Parent != "focus" {
				return nil
			}
			if err := json.Unmarshal(x.Data, &state); err != nil {
				return err
			}
			// Project the current interval without advancing the saved timer,
			// claiming an alert or sending a notice from the launcher.
			state.advance(now.UnixMilli(), false)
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
	kinds = slices.DeleteFunc(kinds, func(k string) bool { _, ok := access[dailyScope(k)]; return !ok })
	var records []dailyRecord
	var items []appItem
	var upcoming int64
	var step, total int
	err := widgetRows(access["daily"], kinds, func(x appItem) error {
		var v dailyRecord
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
					if start, _, ok := dailyOccurs(v, d); ok && start >= now.UnixMilli() && (upcoming == 0 || start < upcoming) {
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
	report := dailyReport(day, 1, records, entries, nil, state, nil, items)
	values := report["days"].([]dailyDay)[0].Values
	out := []fields{}
	for _, name := range cards {
		cell := fields{"key": name}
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
			if name == "Steps" && widgetPhoneOnly(entries, day, n, ok) {
				cell["phone"] = true
			}
		}
		out = append(out, cell)
	}
	return fields{"cards": out, "sample": now.UnixMilli(), "until": until, "day": day.Format(time.DateOnly)}, nil
}

// Mirror the foreground source check. A live phone count may not displace
// a correction or another provider's contribution.
func widgetPhoneOnly(entries []healthRow, day time.Time, n float64, known bool) bool {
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
