package main

import (
	"encoding/json"
	"strings"
	"time"
)

type focusPlan struct {
	Work   int    `json:"work"`
	Rest   int    `json:"rest"`
	Long   int    `json:"long"`
	Every  int    `json:"every"`
	Rounds int    `json:"rounds"`
	Goal   int    `json:"goal"`
	Label  string `json:"label"`
}

func (p focusPlan) valid() bool {
	return p.Work >= 1 && p.Work <= 180 && p.Rest >= 1 && p.Rest <= 90 && p.Long >= p.Rest && p.Long <= 120 && p.Every >= 1 && p.Every <= 24 && p.Rounds >= 1 && p.Rounds <= 24 && p.Goal >= 1 && p.Goal <= 1440 && len(p.Label) <= 250
}

type focusRound struct {
	Session string `json:"session"`
	Round   int    `json:"round"`
	Label   string `json:"label"`
	At      int64  `json:"at"`
	Minutes int    `json:"minutes"`
}

type focusState struct {
	Mode            string        `json:"mode,omitempty"`
	Activity        string        `json:"activity,omitempty"`
	Link            string        `json:"link,omitempty"`
	Block           string        `json:"block,omitempty"`
	Segments        []timeSegment `json:"segments,omitempty"`
	Elapsed         int64         `json:"elapsed,omitempty"`
	OfflineID       string        `json:"offlineID,omitempty"`
	OfflineOwner    string        `json:"offlineOwner,omitempty"`
	OfflineRevision int           `json:"offlineRevision,omitempty"`
	Device          string        `json:"device,omitempty"`
	AwaitingJoin    bool          `json:"awaitingJoin,omitempty"`
	Previous        *focusPlan    `json:"previous,omitempty"`
	Plan            focusPlan     `json:"plan"`
	Session         string        `json:"session"`
	Started         int64         `json:"started"`
	Paused          int64         `json:"paused"`
	PausedAt        int64         `json:"pausedAt"`
	Start           int64         `json:"start"`
	End             int64         `json:"end"`
	Phase           string        `json:"phase"`
	Round           int           `json:"round"`
	History         []focusRound  `json:"history"`
	AlertDevice     string        `json:"alertDevice"`
	AlertAt         int64         `json:"alertAt"`
}

func defaultFocus() focusState {
	return focusState{Plan: focusPlan{20, 10, 20, 4, 4, 80, ""}, Phase: "ready", History: []focusRound{}}
}
func (t *focusState) active() bool {
	return t.Phase == "focus" || t.Phase == "break" || t.Phase == "long break"
}
func (t *focusState) begin(now int64, phase string, minutes int) {
	t.Phase = phase
	t.Start = now
	t.End = now + int64(minutes)*60000
	t.PausedAt = 0
	t.beginSegment(now)
}

// Transitions are anchored to the planned deadline. A late wake does not extend
// the session, and advancing the same state twice cannot credit a round twice.
func (t *focusState) advance(now int64, skip bool) bool {
	changed := false
	for t.active() && (skip || (t.PausedAt == 0 && now >= t.End)) {
		changed = true
		at := t.End
		if skip {
			at = now
			t.AlertAt = 0
			if t.PausedAt != 0 {
				t.Paused += max(int64(0), now-t.PausedAt)
				t.PausedAt = 0
			}
		} else if t.AlertDevice != "" {
			t.AlertAt = at
		}
		t.closeSegment(at)
		if t.Mode == "Timer" || t.Mode == "Countdown" {
			t.Phase = "elapsed"
			t.End = at
			break
		}
		if t.AwaitingJoin {
			t.Phase = "finished"
			t.End = at
			t.AwaitingJoin = false
			t.AlertAt = 0
		} else if t.Phase == "focus" {
			if !skip {
				t.History = append(t.History, focusRound{t.Session, t.Round, t.Plan.Label, at, t.Plan.Work})
				if n := len(t.History); n > 1000 {
					t.History = t.History[n-1000:]
				}
			}
			if t.Round%t.Plan.Every == 0 {
				t.begin(at, "long break", t.Plan.Long)
			} else {
				t.begin(at, "break", t.Plan.Rest)
			}
		} else if t.Round >= t.Plan.Rounds {
			t.Phase = "finished"
			t.End = at
		} else {
			t.Round++
			t.begin(at, "focus", t.Plan.Work)
		}
		if t.Phase == "finished" && t.Previous != nil {
			t.Plan = *t.Previous
			t.Previous = nil
		}
		if skip {
			break
		}
	}
	return changed
}

func (t *focusState) change(in mindInput, now int64, device string) error {
	if len(in.Activity) > 80 || len(in.Link) > 128 || len(in.Block) > 128 || !validTimeMode(in.Mode) {
		return bad("Check the activity and timer mode")
	}
	switch in.Command {
	case "start", "plan":
		if t.active() || t.Phase == "elapsed" {
			return bad("Reset before changing intervals")
		}
		if !in.Plan.valid() {
			return bad("Check the intervals, rounds and goal")
		}
		in.Plan.Label = strings.TrimSpace(in.Plan.Label)
		*t = focusState{Mode: in.Mode, Activity: strings.TrimSpace(in.Activity), Block: in.Block, Link: in.Link, Segments: t.Segments, Plan: in.Plan, History: t.History, Phase: "ready", AlertDevice: t.AlertDevice}
		if in.Command == "start" {
			t.Session = randomID()
			t.Started = now
			t.Round = 1
			t.begin(now, "focus", t.Plan.Work)
			if t.Mode == "Timer" {
				t.End = now + 7*86400000
			}
		}
	case "join":
		if !t.AwaitingJoin || t.Phase != "focus" || t.PausedAt != 0 {
			return bad("Reopen the scheduled session")
		}
		left := (t.End - now) / 60000
		if left < 1 {
			return bad("Less than one minute remains. Start a new session instead.")
		}
		t.dropSession()
		t.AwaitingJoin = false
		t.Started = now
		t.Plan.Work = int(left)
		t.begin(now, "focus", int(left))
	case "pause":
		if t.AwaitingJoin {
			return bad("Join or dismiss this scheduled session first")
		}
		if !t.active() || t.PausedAt != 0 {
			return bad("Start or resume first")
		}
		t.closeSegment(now)
		t.PausedAt = now
	case "resume":
		if !t.active() || t.PausedAt == 0 {
			return bad("Pause first")
		}
		delta := max(int64(0), now-t.PausedAt)
		t.Paused += delta
		t.End += delta
		t.Start += delta
		t.PausedAt = 0
		t.beginSegment(now)
	case "edit-segment", "link", "undo", "extend", "continue":
		return t.editTime(in, now)
	case "skip":
		if t.Mode == "Timer" || t.Mode == "Countdown" {
			return bad("Finish the activity instead")
		}
		if !t.advance(now, true) {
			return bad("Start first")
		}
	case "finish":
		if t.Phase == "elapsed" {
			t.Phase = "finished"
			t.AlertAt = 0
			return nil
		}
		if !t.active() || t.AwaitingJoin {
			return bad("Start a session first")
		}
		stop := now
		if t.PausedAt != 0 {
			stop = t.PausedAt
			t.Paused += max(int64(0), now-stop)
		}
		t.closeSegment(stop)
		if minutes := int((stop - t.Start) / 60000); t.Phase == "focus" && minutes > 0 && t.Mode != "Timer" && t.Mode != "Countdown" {
			t.History = append(t.History, focusRound{t.Session, t.Round, t.Plan.Label, stop, minutes})
			t.History = t.History[max(0, len(t.History)-1000):]
		}
		t.Phase, t.End, t.PausedAt, t.AlertAt = "finished", now, 0, 0
		if t.Previous != nil {
			t.Plan, t.Previous = *t.Previous, nil
		}
	case "reset":
		if t.Previous != nil {
			t.Plan = *t.Previous
		}
		if t.AwaitingJoin {
			t.dropSession()
		} else {
			t.closeSegment(now)
		}
		*t = focusState{Segments: t.Segments, Plan: t.Plan, History: t.History, Phase: "ready", AlertDevice: t.AlertDevice}
	case "alerts":
		t.AlertDevice = device
		t.AlertAt = 0
	case "silent":
		t.AlertDevice = ""
		t.AlertAt = 0
	case "clear":
		if !in.Confirm {
			return bad("Confirm clearing focus history")
		}
		t.History = []focusRound{}
		t.Segments = nil
	default:
		return bad("Unknown timer command")
	}
	return nil
}

func (t *focusState) claim(device string, now int64) bool {
	if t.AlertAt == 0 || device != t.AlertDevice || now < t.AlertAt {
		return false
	}
	timely := now-t.AlertAt <= 90000
	t.AlertAt = 0
	return timely
}

func mindTimer(a appRequest, in mindInput) (any, error) {
	item, err := a.personal("timer", "focus")
	if err != nil {
		return nil, err
	}
	state := defaultFocus()
	if item.Version > 0 {
		if err = json.Unmarshal(item.Data, &state); err != nil {
			return nil, err
		}
	}
	now := time.Now().UnixMilli()
	device := deviceID(a.Session)
	state.pendingSuffix(&in, item.Version, device)
	changed := state.advance(now, false)
	if changed {
		if e := a.notice("interval", randomID()); e != nil {
			return nil, e
		}
	}
	stale := in.Command != "" && (changed || in.Version != item.Version)
	if in.Command != "" && !stale {
		if in.Command == "offline" {
			err = state.replay(in.Offline, now, device)
		} else {
			err = state.change(in, now, device)
		}
		if err != nil {
			return nil, err
		}
		receipt := in.Receipt
		if in.Command == "offline" && len(in.Offline) > 0 {
			receipt = in.Offline[len(in.Offline)-1].Receipt
		}
		if dailyKey.MatchString(receipt) {
			state.OfflineID, state.OfflineOwner, state.OfflineRevision = receipt, device, item.Version+1
		}
		if in.client != "" {
			state.Device = in.client
		}
		changed = true
	}
	notify := false
	if in.Listen && state.AlertAt != 0 && state.AlertDevice == device {
		notify = state.claim(device, now)
		changed = true
	}
	if changed {
		if item, err = a.save(item, state); err != nil {
			return nil, err
		}
	}
	owner := "off"
	if state.AlertDevice != "" {
		owner = "other"
	}
	if state.AlertDevice == device {
		owner = "here"
	}
	state.AlertDevice = ""
	state.OfflineID, state.OfflineOwner, state.OfflineRevision = "", "", 0
	state.Previous = nil
	state.AlertAt = 0
	// Omit unchanged history on frequent foreground polls.
	if in.Command == "" && in.Version == item.Version && item.Version > 0 {
		state.History = nil
		state.Segments = nil
	}
	return fields{"timer": state, "version": item.Version, "now": now, "alerts": owner, "notify": notify, "stale": stale}, nil
}
