package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type reminderPresence struct {
	Kind string
	At   int64
}
type reminderWindow struct {
	Elapsed    map[string]int64
	LastSeen   int64
	Current    string
	SpaceUntil int64
	Active     map[string]reminderPresence
	SelectAt   int64
	LastWater  int64
	LastBreak  int64
	Failed     string
	ID         string
	Device     string
	Claimed    int64
	Next       int64
	Delivered  bool
	LastAction string
}
type reminderInput struct {
	Kind    string `json:"kind,omitempty"`
	Zone    string `json:"zone,omitempty"`
	Age     int64  `json:"age,omitempty"`
	Action  string `json:"action"`
	ID      string `json:"id"`
	Cadence int    `json:"cadence"`
}

// A lost acknowledgement never releases an occurrence. An explicit failure
// may release it, and overdue slots do not queue up behind a sleeping device.
func (v *reminderWindow) change(in reminderInput, device string, now int64) bool {
	if in.Action == "claim" {
		if in.Cadence < 10 || in.Cadence > 360 {
			return false
		}
		if v.Next == 0 {
			v.Next = now + int64(in.Cadence)*60000
			return false
		}
		if now < v.Next || now-v.Claimed < 90000 {
			return false
		}
		if v.LastAction != "failed" {
			v.ID = randomID()
		}
		v.Failed = ""
		v.SelectAt = 0
		v.Device = device
		v.Claimed = now
		v.Delivered = false
		v.LastAction = ""
		v.Next = now + int64(in.Cadence)*60000
		return true
	}
	if in.ID == "" || in.ID != v.ID || v.Device != device || now-v.Claimed > 30*60000 || v.LastAction != "" {
		return false
	}
	switch in.Action {
	case "shown":
		v.Delivered = true
	case "failed":
		if !v.Delivered {
			v.LastAction = in.Action
			v.Next = now
			v.Claimed = 0
			v.Failed = device
			v.SelectAt = now
		}
	case "done", "skip", "snooze":
		v.Delivered = true
		v.LastAction = in.Action
		if in.Action == "snooze" {
			v.Next = now + 10*60000
		}
	}
	return false
}

// Use receipt time minus a short bounded activity age. No application title,
// key, URL or pointer coordinate is ever sent as evidence for a reminder.
func (v *reminderWindow) choose(device, kind string, now, age int64) (string, int64) {
	if v.Active == nil {
		v.Active = map[string]reminderPresence{}
	}
	for k, p := range v.Active {
		if p.At < now-45000 || p.At > now {
			delete(v.Active, k)
		}
	}
	if age >= 0 && age <= 30000 && (len(v.Active) < 16 || v.Active[device].At > 0) {
		v.Active[device] = reminderPresence{kind, now - age}
	}
	if now < v.Next || v.Next == 0 {
		return "", 0
	}
	if v.SelectAt == 0 {
		v.SelectAt = now + 2300
	}
	if v.SelectAt > now {
		return "", v.SelectAt - now
	}
	selected := ""
	var best int64
	for k, p := range v.Active {
		if k == v.Failed && now-v.Next < 45000 {
			continue
		}
		score := p.At
		if p.Kind == "browser" {
			score += 2000
		}
		if score > best || score == best && k < selected {
			selected = k
			best = score
		}
	}
	return selected, 0
}

func (s *server) dailyNudge(a appRequest, r *http.Request) (any, error) {
	var in reminderInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Kind == "browser" {
		return nil, forbidden
	}
	if in.Kind == "" {
		in.Kind = "app"
	}
	return s.nudgeCommand(a, in)
}
func (s *server) nudgeCommand(a appRequest, in reminderInput) (any, error) {
	if !slices.Contains([]string{"claim", "collect", "shown", "failed", "done", "skip", "snooze", "water", "break"}, in.Action) || !slices.Contains([]string{"android", "windows", "app", "browser"}, in.Kind) {
		return nil, forbidden
	}
	if _, e := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
		return nil, e
	}
	token, e := appProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return nil, e
	}
	source, e := a.get(digest(token), false)
	if errors.Is(e, sql.ErrNoRows) {
		return fields{"enabled": false}, nil
	}
	if e != nil {
		return nil, e
	}
	var settings dailyRecord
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
		return fields{"enabled": false}, nil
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
	device := deviceID(in.Kind + "/" + a.Session)
	item, e := a.personal("wellbeing-reminder", "cadence")
	if e != nil {
		return nil, e
	}
	var v reminderWindow
	if item.Version > 0 {
		if e = json.Unmarshal(item.Data, &v); e != nil {
			return nil, e
		}
	}
	out := fields{"enabled": true}
	switch in.Action {
	case "water", "break":
		if in.Kind == "browser" {
			return nil, forbidden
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
		p := s.defaults()
		var raw []byte
		err = a.tx.QueryRowContext(a.ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", a.ID).Scan(&raw)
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
		due := v.accrue(ms-in.Age, labels, intervals)
		out["nextIn"] = 25000
		if due != "" {
			cadence := int(intervals[due] / 60000)
			v.Next = ms
			if v.LastAction == "failed" && v.Claimed == 0 && v.SelectAt > 0 {
				v.Next = v.SelectAt
			}
			mind, err := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "mind"})
			if err != nil {
				return nil, err
			}
			if mind.check() == nil && !mind.Protected {
				f, err := (appRequest{a.ctx, a.tx, mind}).getFocusForProjects()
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
				_, e = a.save(item, v)
				return out, e
			}
			chosen, delay := v.choose(device, in.Kind, ms, in.Age)
			if delay > 0 {
				out["wait"] = delay
			} else if chosen == device && v.change(reminderInput{Action: "claim", Cadence: cadence}, device, ms) {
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
		v.change(in, device, ms)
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
	if _, e = a.save(item, v); e != nil {
		return nil, e
	}
	return out, nil
}

// One recent activity wall-clock per member. Concurrent devices cannot
// advance it twice. Never catch up during sleep, disconnection or focus.
func (v *reminderWindow) accrue(at int64, labels []string, intervals map[string]int64) string {
	if v.Elapsed == nil {
		v.Elapsed = map[string]int64{}
	}
	for name := range v.Elapsed {
		if intervals[name] == 0 {
			delete(v.Elapsed, name)
		}
	}
	if at < v.LastSeen {
		return ""
	}
	gap := at - v.LastSeen
	v.LastSeen = at
	if gap > 90000 {
		if gap >= 180000 {
			for _, s := range []string{"Stand up", "Look away", "Stretch"} {
				delete(v.Elapsed, s)
			}
		}
		gap = 0
		v.SelectAt = 0
	}
	var due string
	var overdue int64 = -1
	for _, name := range labels {
		limit := intervals[name]
		v.Elapsed[name] = min(limit+15*60000, v.Elapsed[name]+gap)
		if late := v.Elapsed[name] - limit; late > overdue && at >= v.SpaceUntil {
			due = name
			overdue = late
		}
	}
	return due
}
