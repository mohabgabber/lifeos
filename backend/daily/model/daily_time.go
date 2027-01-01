package model

import (
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

// Stored under the existing per-member Mind timer lock. A pause is the gap
// between two adjacent segments. Link is opaque; titles stay in Projects.
type TimeSegment struct {
	ID       string `json:"id"`
	Session  string `json:"session"`
	Activity string `json:"activity"`
	Mode     string `json:"mode"`
	Link     string `json:"link,omitempty"`
	Block    string `json:"block,omitempty"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Break    bool   `json:"break,omitempty"`
	Round    int    `json:"round"`
}

func ValidTimeMode(mode string) bool {
	return slices.Contains([]string{"", "Focus", "Timer", "Countdown"}, mode)
}

func (t *FocusState) beginSegment(now int64) {
	if t.Session == "" || t.AwaitingJoin {
		return
	}
	activity := t.Activity
	if activity == "" {
		activity = "Work"
	}
	rest := t.Phase != "focus"
	if rest {
		activity = "Break"
	}
	mode := t.Mode
	if mode == "" {
		mode = "Focus"
	}
	t.Segments = append(t.Segments, TimeSegment{ID: platform.RandomID(), Session: t.Session, Activity: activity, Mode: mode, Link: t.Link, Block: t.Block, Start: now, Break: rest, Round: t.Round})
	for len(t.Segments) > 1500 && t.Segments[0].Session != t.Session {
		first := t.Segments[0].Session
		for len(t.Segments) > 0 && t.Segments[0].Session == first {
			t.Segments = t.Segments[1:]
		}
	}
}

func (t *FocusState) closeSegment(at int64) {
	if len(t.Segments) == 0 {
		return
	}
	v := &t.Segments[len(t.Segments)-1]
	if v.Session != t.Session || v.End != 0 {
		return
	}
	v.End = max(v.Start, at)
	if !v.Break {
		t.Elapsed += v.End - v.Start
	}
}

func (t *FocusState) DropSession() {
	t.Segments = slices.DeleteFunc(t.Segments, func(v TimeSegment) bool { return v.Session == t.Session })
	t.History = slices.DeleteFunc(t.History, func(v FocusRound) bool { return v.Session == t.Session })
}

func (t *FocusState) editTime(in MindInput, now int64) error {
	if t.AwaitingJoin {
		return platform.Bad("Join the scheduled session first")
	}
	switch in.Command {
	case "continue", "extend":
		if t.Phase != "elapsed" {
			return platform.Bad("Wait for the countdown to end")
		}
		if in.Command == "extend" && (in.Minutes < 1 || in.Minutes > 180) {
			return platform.Bad("Add one to 180 minutes")
		}
		t.Paused += max(int64(0), now-t.End)
		t.AlertAt = 0
		t.Mode = "Countdown"
		if in.Command == "continue" {
			t.Mode = "Timer"
		}
		t.begin(now, "focus", in.Minutes)
		if t.Mode == "Timer" {
			t.Start = now - t.Elapsed
			t.End = now + 7*86400000
		}
	case "undo":
		if t.Session == "" || t.Active() {
			return platform.Bad("Finish before undoing a session")
		}
		// A zero-length marker allows other ledgers to distinguish undo from
		// ordinary retention. No activity time is credited to a marker.
		t.History = slices.DeleteFunc(t.History, func(v FocusRound) bool { return v.Session == t.Session })
		for i, v := range t.Segments {
			if v.Session == t.Session {
				t.Segments[i] = TimeSegment{ID: v.ID, Session: v.Session, Start: v.Start, End: v.Start}
			}
		}
		*t = FocusState{Plan: t.Plan, Phase: "ready", Segments: t.Segments, History: t.History, AlertDevice: t.AlertDevice}
	case "link":
		if !t.Active() {
			return platform.Bad("Start a session first")
		}
		if t.PausedAt == 0 {
			t.closeSegment(now)
		}
		if in.Assign {
			for i, v := range t.Segments {
				if v.Session == t.Session && v.Link == "" && !v.Break {
					t.Segments[i].Link = in.Link
				}
			}
		}
		t.Link = in.Link
		if t.PausedAt == 0 {
			t.beginSegment(now)
		}
	case "edit-segment":
		i := slices.IndexFunc(t.Segments, func(v TimeSegment) bool { return v.ID == in.Segment })
		if i < 0 {
			return platform.Missing
		}
		v := t.Segments[i]
		if v.End == 0 || v.Session == t.Session && (t.Active() || t.Phase == "elapsed") || in.Start < v.Start || in.End > v.End || in.End <= in.Start {
			return platform.Bad("Trim a finished activity within its recorded times")
		}
		if in.Split != 0 && (in.Split <= in.Start || in.Split >= in.End) {
			return platform.Bad("Split inside the activity")
		}
		if in.Merge != "" {
			if in.Split != 0 || in.End != v.End || in.Start != v.Start {
				return platform.Bad("Merge before trimming or splitting")
			}
			j := slices.IndexFunc(t.Segments, func(row TimeSegment) bool { return row.ID == in.Merge })
			if j < 0 || j == i {
				return platform.Missing
			}
			next := t.Segments[j]
			if next.End <= next.Start || next.Start != v.End || next.Session != v.Session || next.Mode != v.Mode || next.Link != v.Link || next.Block != v.Block || next.Round != v.Round || next.Break != v.Break {
				return platform.Bad("Only join adjacent intervals in this round with the same task")
			}
			in.End = next.End
			t.Segments[j] = TimeSegment{ID: next.ID, Session: next.Session, Start: next.Start, End: next.Start}
		}
		v.Start, v.End = in.Start, in.End
		if in.Split != 0 {
			right := v
			right.Start = in.Split
			right.ID = platform.RandomID()
			v.End = in.Split
			t.Segments = slices.Insert(t.Segments, i+1, right)
		}
		if x := strings.TrimSpace(in.Activity); x != "" && !v.Break {
			v.Activity = x
		}
		t.Segments[i] = v
		var elapsed, round int64
		for _, s := range t.Segments {
			if s.Session == v.Session && !s.Break {
				elapsed += s.End - s.Start
				if s.Round == v.Round {
					round += s.End - s.Start
				}
			}
		}
		if v.Session == t.Session {
			t.Elapsed = elapsed
		}
		for j, h := range t.History {
			if h.Session == v.Session && h.Round == v.Round {
				t.History[j].Minutes = int(round / 60000)
			}
		}
	}
	return nil
}

type OfflineClockCommand struct {
	Receipt  string    `json:"receipt,omitempty"`
	Command  string    `json:"command"`
	At       int64     `json:"at"`
	Mode     string    `json:"mode"`
	Activity string    `json:"activity"`
	Link     string    `json:"link"`
	Block    string    `json:"block"`
	Plan     FocusPlan `json:"plan"`
}

// If a reply was lost, the first command or an entire batch may already
// have committed. Only skip that prefix when no other writer intervened.
func (t FocusState) PendingSuffix(in *MindInput, version int, device string) {
	if in.Command != "offline" || t.OfflineID == "" || t.OfflineOwner != device || t.OfflineRevision != version {
		return
	}
	for i, c := range in.Offline {
		if c.Receipt == t.OfflineID {
			in.Version = version
			in.Offline = in.Offline[i+1:]
			if len(in.Offline) == 0 {
				in.Command = ""
				in.Version = -1
			}
			return
		}
	}
}

func (t *FocusState) Replay(changes []OfflineClockCommand, now int64, device string) error {
	if len(changes) < 1 || len(changes) > 100 {
		return platform.Bad("Sync up to 100 clock changes")
	}
	earliest := now - int64(7*24*time.Hour/time.Millisecond)
	for _, v := range t.Segments {
		earliest = max(earliest, v.Start, v.End)
	}
	earliest = max(earliest, t.PausedAt)
	for _, c := range changes {
		if c.At < earliest || c.At > now+2000 || !slices.Contains([]string{"start", "pause", "resume", "finish"}, c.Command) {
			return platform.Bad("Review the saved activity times")
		}
		earliest = c.At
		t.Advance(c.At, false)
		if e := t.Change(MindInput{Command: c.Command, Plan: c.Plan, Mode: c.Mode, Activity: c.Activity, Link: c.Link, Block: c.Block}, c.At, device); e != nil {
			return e
		}
	}
	t.Advance(now, false)
	return nil
}

// Project the same segment receipts across all read-only summaries. Avoid
// double-counting legacy focus rounds when their segment history is present.
func (t FocusState) EachTrackedSegment(now int64, visit func(TimeSegment)) {
	type round struct {
		session string
		number  int
	}
	covered := map[round]bool{}
	for _, row := range t.Segments {
		if row.Session == "" || row.Start <= 0 {
			continue
		}
		if !row.Break && row.Mode == "Focus" {
			covered[round{row.Session, row.Round}] = true
		}
		if row.End == 0 && row.Session == t.Session && t.Active() {
			row.End = min(now, t.End)
			if t.PausedAt > 0 {
				row.End = min(row.End, t.PausedAt)
			}
		}
		if row.End > row.Start {
			visit(row)
		}
	}
	for _, r := range t.History {
		if covered[round{r.Session, r.Round}] || r.Minutes <= 0 {
			continue
		}
		visit(TimeSegment{Session: r.Session, Round: r.Round, Mode: "Focus", Start: r.At - int64(r.Minutes)*60000, End: r.At})
	}
}

func (v TimeSegment) ClockMinutes(loc *time.Location, visit func(string, float64)) {
	for at := v.Start; at < v.End; {
		local := time.UnixMilli(at).In(loc)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
		end := min(v.End, day.AddDate(0, 0, 1).UnixMilli())
		if end <= at {
			break
		}
		visit(LifeKey(local), float64(end-at)/60000)
		at = end
	}
}

func SummarizePlayback(intervals []LimitInterval, expires time.Time) platform.Fields {
	slices.SortFunc(intervals, func(x, y LimitInterval) int {
		if x.Start < y.Start {
			return -1
		}
		if x.Start > y.Start {
			return 1
		}
		return 0
	})
	summary := []platform.Fields{}
	var minutes float64
	var prev int64
	for _, x := range intervals {
		minutes += float64(max(int64(0), x.End-max(prev, x.Start))) / 60000
		prev = max(prev, x.End)
		if n := len(summary); n > 0 && summary[n-1]["kind"] == x.Group && summary[n-1]["end"].(int64) >= x.Start {
			summary[n-1]["end"] = max(summary[n-1]["end"].(int64), x.End)
		} else {
			summary = append(summary, platform.Fields{"kind": x.Group, "start": x.Start, "end": x.End})
		}
	}
	return platform.Fields{"enabled": true, "minutes": minutes, "intervals": summary, "expires": expires}
}
