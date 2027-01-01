package model

import (
	"lifeos/backend/internal/platform"
)

type reminderPresence struct {
	Kind string
	At   int64
}

type ReminderWindow struct {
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

type ReminderInput struct {
	Kind    string `json:"kind,omitempty"`
	Zone    string `json:"zone,omitempty"`
	Age     int64  `json:"age,omitempty"`
	Action  string `json:"action"`
	ID      string `json:"id"`
	Cadence int    `json:"cadence"`
}

// A lost acknowledgement never releases an occurrence. An explicit failure
// may release it, and overdue slots do not queue up behind a sleeping device.
func (v *ReminderWindow) Change(in ReminderInput, device string, now int64) bool {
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
			v.ID = platform.RandomID()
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
func (v *ReminderWindow) Choose(device, kind string, now, age int64) (string, int64) {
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

// One recent activity wall-clock per member. Concurrent devices cannot
// advance it twice. Never catch up during sleep, disconnection or focus.
func (v *ReminderWindow) Accrue(at int64, labels []string, intervals map[string]int64) string {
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
