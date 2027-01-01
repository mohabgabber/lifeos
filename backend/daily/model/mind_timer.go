package model

import (
	"lifeos/backend/internal/platform"
	"strings"
)

type FocusPlan struct {
	Work   int    `json:"work"`
	Rest   int    `json:"rest"`
	Long   int    `json:"long"`
	Every  int    `json:"every"`
	Rounds int    `json:"rounds"`
	Goal   int    `json:"goal"`
	Label  string `json:"label"`
}

func (p FocusPlan) Valid() bool {
	return p.Work >= 1 && p.Work <= 180 && p.Rest >= 1 && p.Rest <= 90 && p.Long >= p.Rest && p.Long <= 120 && p.Every >= 1 && p.Every <= 24 && p.Rounds >= 1 && p.Rounds <= 24 && p.Goal >= 1 && p.Goal <= 1440 && len(p.Label) <= 250
}

type FocusRound struct {
	Session string `json:"session"`
	Round   int    `json:"round"`
	Label   string `json:"label"`
	At      int64  `json:"at"`
	Minutes int    `json:"minutes"`
}

type FocusState struct {
	Mode            string        `json:"mode,omitempty"`
	Activity        string        `json:"activity,omitempty"`
	Link            string        `json:"link,omitempty"`
	Block           string        `json:"block,omitempty"`
	Segments        []TimeSegment `json:"segments,omitempty"`
	Elapsed         int64         `json:"elapsed,omitempty"`
	OfflineID       string        `json:"offlineID,omitempty"`
	OfflineOwner    string        `json:"offlineOwner,omitempty"`
	OfflineRevision int           `json:"offlineRevision,omitempty"`
	Device          string        `json:"device,omitempty"`
	AwaitingJoin    bool          `json:"awaitingJoin,omitempty"`
	Previous        *FocusPlan    `json:"previous,omitempty"`
	Plan            FocusPlan     `json:"plan"`
	Session         string        `json:"session"`
	Started         int64         `json:"started"`
	Paused          int64         `json:"paused"`
	PausedAt        int64         `json:"pausedAt"`
	Start           int64         `json:"start"`
	End             int64         `json:"end"`
	Phase           string        `json:"phase"`
	Round           int           `json:"round"`
	History         []FocusRound  `json:"history"`
	AlertDevice     string        `json:"alertDevice"`
	AlertAt         int64         `json:"alertAt"`
}

func DefaultFocus() FocusState {
	return FocusState{Plan: FocusPlan{20, 10, 20, 4, 4, 80, ""}, Phase: "ready", History: []FocusRound{}}
}

func (t *FocusState) Active() bool {
	return t.Phase == "focus" || t.Phase == "break" || t.Phase == "long break"
}

func (t *FocusState) begin(now int64, phase string, minutes int) {
	t.Phase = phase
	t.Start = now
	t.End = now + int64(minutes)*60000
	t.PausedAt = 0
	t.beginSegment(now)
}

// Transitions are anchored to the planned deadline. A late wake does not extend
// the session, and advancing the same state twice cannot credit a round twice.
func (t *FocusState) Advance(now int64, skip bool) bool {
	changed := false
	for t.Active() && (skip || (t.PausedAt == 0 && now >= t.End)) {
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
				t.History = append(t.History, FocusRound{t.Session, t.Round, t.Plan.Label, at, t.Plan.Work})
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

func (t *FocusState) Change(in MindInput, now int64, device string) error {
	if len(in.Activity) > 80 || len(in.Link) > 128 || len(in.Block) > 128 || !ValidTimeMode(in.Mode) {
		return platform.Bad("Check the activity and timer mode")
	}
	switch in.Command {
	case "start", "plan":
		if t.Active() || t.Phase == "elapsed" {
			return platform.Bad("Reset before changing intervals")
		}
		if !in.Plan.Valid() {
			return platform.Bad("Check the intervals, rounds and goal")
		}
		in.Plan.Label = strings.TrimSpace(in.Plan.Label)
		*t = FocusState{Mode: in.Mode, Activity: strings.TrimSpace(in.Activity), Block: in.Block, Link: in.Link, Segments: t.Segments, Plan: in.Plan, History: t.History, Phase: "ready", AlertDevice: t.AlertDevice}
		if in.Command == "start" {
			t.Session = platform.RandomID()
			t.Started = now
			t.Round = 1
			t.begin(now, "focus", t.Plan.Work)
			if t.Mode == "Timer" {
				t.End = now + 7*86400000
			}
		}
	case "join":
		if !t.AwaitingJoin || t.Phase != "focus" || t.PausedAt != 0 {
			return platform.Bad("Reopen the scheduled session")
		}
		left := (t.End - now) / 60000
		if left < 1 {
			return platform.Bad("Less than one minute remains. Start a new session instead.")
		}
		t.DropSession()
		t.AwaitingJoin = false
		t.Started = now
		t.Plan.Work = int(left)
		t.begin(now, "focus", int(left))
	case "pause":
		if t.AwaitingJoin {
			return platform.Bad("Join or dismiss this scheduled session first")
		}
		if !t.Active() || t.PausedAt != 0 {
			return platform.Bad("Start or resume first")
		}
		t.closeSegment(now)
		t.PausedAt = now
	case "resume":
		if !t.Active() || t.PausedAt == 0 {
			return platform.Bad("Pause first")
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
			return platform.Bad("Finish the activity instead")
		}
		if !t.Advance(now, true) {
			return platform.Bad("Start first")
		}
	case "finish":
		if t.Phase == "elapsed" {
			t.Phase = "finished"
			t.AlertAt = 0
			return nil
		}
		if !t.Active() || t.AwaitingJoin {
			return platform.Bad("Start a session first")
		}
		stop := now
		if t.PausedAt != 0 {
			stop = t.PausedAt
			t.Paused += max(int64(0), now-stop)
		}
		t.closeSegment(stop)
		if minutes := int((stop - t.Start) / 60000); t.Phase == "focus" && minutes > 0 && t.Mode != "Timer" && t.Mode != "Countdown" {
			t.History = append(t.History, FocusRound{t.Session, t.Round, t.Plan.Label, stop, minutes})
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
			t.DropSession()
		} else {
			t.closeSegment(now)
		}
		*t = FocusState{Segments: t.Segments, Plan: t.Plan, History: t.History, Phase: "ready", AlertDevice: t.AlertDevice}
	case "alerts":
		t.AlertDevice = device
		t.AlertAt = 0
	case "silent":
		t.AlertDevice = ""
		t.AlertAt = 0
	case "clear":
		if !in.Confirm {
			return platform.Bad("Confirm clearing focus history")
		}
		t.History = []FocusRound{}
		t.Segments = nil
	default:
		return platform.Bad("Unknown timer command")
	}
	return nil
}

func (t *FocusState) Claim(device string, now int64) bool {
	if t.AlertAt == 0 || device != t.AlertDevice || now < t.AlertAt {
		return false
	}
	timely := now-t.AlertAt <= 90000
	t.AlertAt = 0
	return timely
}
