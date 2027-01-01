package sessions

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	profileservice "lifeos/backend/profile/service"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func DailyNudge(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in dailymodel.ReminderInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.Kind == "browser" {
		return nil, platform.Forbidden
	}
	if in.Kind == "" {
		in.Kind = "app"
	}
	return NudgeCommand(s, a, in)
}

func NudgeCommand(s *platform.Server, a platform.AppRequest, in dailymodel.ReminderInput) (any, error) {
	if !slices.Contains([]string{"claim", "collect", "shown", "failed", "done", "skip", "snooze", "water", "break"}, in.Action) || !slices.Contains([]string{"android", "windows", "app", "browser"}, in.Kind) {
		return nil, platform.Forbidden
	}
	if _, e := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
		return nil, e
	}
	token, e := platform.AppProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return nil, e
	}
	source, e := a.Get(platform.Digest(token), false)
	if errors.Is(e, sql.ErrNoRows) {
		return platform.Fields{"enabled": false}, nil
	}
	if e != nil {
		return nil, e
	}
	var settings dailyrecords.DailyRecord
	if e = json.Unmarshal(source.Data, &settings); e != nil {
		return nil, e
	}
	labels := []string{}
	for _, name := range []string{"Drink water", "Stand up", "Stretch", "Look away", "Breathe"} {
		if slices.Contains(strings.Split(settings.Options["nudges"], "|"), name) {
			labels = append(labels, name)
		}
	}
	if len(labels) == 0 {
		return platform.Fields{"enabled": false}, nil
	}
	intervals := map[string]int64{}
	for _, name := range labels {
		n, _ := strconv.Atoi(settings.Options["every"+strings.ReplaceAll(name, " ", "")])
		if n < 10 || n > 360 {
			n, _ = strconv.Atoi(settings.Options["cadence"])
		}
		if n < 10 || n > 360 {
			n = map[string]int{"Drink water": 60, "Look away": 20, "Stand up": 60, "Stretch": 45, "Breathe": 90}[name]
		}
		intervals[name] = int64(n) * 60000
	}
	now := time.Now()
	ms := now.UnixMilli()
	device := platform.DeviceID(in.Kind + "/" + a.Session)
	item, e := a.Personal("wellbeing-reminder", "cadence")
	if e != nil {
		return nil, e
	}
	var v dailymodel.ReminderWindow
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &v); e != nil {
			return nil, e
		}
	}
	out := platform.Fields{"enabled": true}
	switch in.Action {
	case "water", "break":
		if in.Kind == "browser" {
			return nil, platform.Forbidden
		}
		if in.Action == "water" {
			v.LastWater = ms
			delete(v.Elapsed, "Drink water")
		} else {
			v.LastBreak = ms
			for k := range v.Elapsed {
				if k != "Drink water" {
					delete(v.Elapsed, k)
				}
			}
		}
	case "claim", "collect":
		zone, err := time.LoadLocation(in.Zone)
		if err != nil || in.Zone == "" || in.Zone == "Local" {
			zone = time.UTC
		}
		local := now.In(zone)
		p := profileservice.Defaults(s)
		var raw []byte
		err = a.Tx.QueryRowContext(a.Ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", a.ID).Scan(&raw)
		if err == nil {
			if e = json.Unmarshal(raw, &p); e != nil {
				return nil, e
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		at := local.Format("15:04")
		if !p.Notifications || p.QuietFrom != "" && p.QuietTo != "" && (p.QuietFrom < p.QuietTo && p.QuietFrom <= at && at < p.QuietTo || p.QuietFrom > p.QuietTo && (p.QuietFrom <= at || at < p.QuietTo)) {
			return out, nil
		}
		if in.Action == "collect" {
			last := v.Active[device]
			if last.At < ms-30000 || v.SelectAt == 0 {
				return out, nil
			}
			in.Age = ms - last.At
		}
		if in.Age < 0 || in.Age > 30000 {
			return out, nil
		}
		due := v.Accrue(ms-in.Age, labels, intervals)
		out["nextIn"] = 25000
		if due != "" {
			cadence := int(intervals[due] / 60000)
			v.Next = ms
			if v.LastAction == "failed" && v.Claimed == 0 && v.SelectAt > 0 {
				v.Next = v.SelectAt
			}
			mind, err := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "mind"})
			if err != nil {
				return nil, err
			}
			if mind.Check() == nil && !mind.Protected {
				f, err := projectsmodel.GetFocusForProjects((platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: mind}))
				if err != nil {
					return nil, err
				}
				for i := len(f.Segments) - 1; i >= 0; i-- {
					b := f.Segments[i]
					if b.Break && b.End > b.Start && b.End > v.LastBreak {
						v.LastBreak = b.End
						break
					}
				}
				if f.PausedAt == 0 && f.Phase == "focus" && (f.Mode == "" || f.Mode == "Focus" || f.Activity == "Sleep") {
					return out, nil
				}
			}
			if due != "Drink water" && v.LastBreak > 0 && ms-v.LastBreak < intervals[due] {
				delete(v.Elapsed, due)
				_, e = a.Save(item, v)
				return out, e
			}
			chosen, delay := v.Choose(device, in.Kind, ms, in.Age)
			if delay > 0 {
				out["wait"] = delay
			} else if chosen == device && v.Change(dailymodel.ReminderInput{Action: "claim", Cadence: cadence}, device, ms) {
				out["id"] = v.ID
				v.Current = due
				delete(v.Elapsed, due)
				v.SpaceUntil = ms + 3*60000
				out["labels"] = []string{due}
				if in.Kind != "browser" && due == "Drink water" {
					serving := int(settings.Values["waterQuick"])
					if serving <= 0 || serving > 2000 {
						serving = 250
					}
					out["serving"] = serving
				}
			}
		}
	default:
		before := v.LastAction
		v.Change(in, device, ms)
		if before == "" && v.LastAction != "" && v.Current != "" {
			if v.Elapsed == nil {
				v.Elapsed = map[string]int64{}
			}
			switch v.LastAction {
			case "failed":
				v.Elapsed[v.Current] = intervals[v.Current]
				v.SpaceUntil = 0
			case "snooze":
				v.Elapsed[v.Current] = intervals[v.Current] - 10*60000
			case "done":
				delete(v.Elapsed, v.Current)
			}
		}
	}
	if _, e = a.Save(item, v); e != nil {
		return nil, e
	}
	return out, nil
}
