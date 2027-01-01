package main

import (
	"net/http"
	"slices"
	"strings"
	"time"
)

// Stored under the existing per-member Mind timer lock. A pause is the gap
// between two adjacent segments. Link is opaque; titles stay in Projects.
type timeSegment struct {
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

func validTimeMode(mode string) bool {
	return slices.Contains([]string{"", "Focus", "Timer", "Countdown"}, mode)
}
func (t *focusState) beginSegment(now int64) {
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
	t.Segments = append(t.Segments, timeSegment{ID: randomID(), Session: t.Session, Activity: activity, Mode: mode, Link: t.Link, Block: t.Block, Start: now, Break: rest, Round: t.Round})
	for len(t.Segments) > 1500 && t.Segments[0].Session != t.Session {
		first := t.Segments[0].Session
		for len(t.Segments) > 0 && t.Segments[0].Session == first {
			t.Segments = t.Segments[1:]
		}
	}
}
func (t *focusState) closeSegment(at int64) {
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
func (t *focusState) dropSession() {
	t.Segments = slices.DeleteFunc(t.Segments, func(v timeSegment) bool { return v.Session == t.Session })
	t.History = slices.DeleteFunc(t.History, func(v focusRound) bool { return v.Session == t.Session })
}
func (t *focusState) editTime(in mindInput, now int64) error {
	if t.AwaitingJoin {
		return bad("Join the scheduled session first")
	}
	switch in.Command {
	case "continue", "extend":
		if t.Phase != "elapsed" {
			return bad("Wait for the countdown to end")
		}
		if in.Command == "extend" && (in.Minutes < 1 || in.Minutes > 180) {
			return bad("Add one to 180 minutes")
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
		if t.Session == "" || t.active() {
			return bad("Finish before undoing a session")
		}
		// A zero-length marker allows other ledgers to distinguish undo from
		// ordinary retention. No activity time is credited to a marker.
		t.History = slices.DeleteFunc(t.History, func(v focusRound) bool { return v.Session == t.Session })
		for i, v := range t.Segments {
			if v.Session == t.Session {
				t.Segments[i] = timeSegment{ID: v.ID, Session: v.Session, Start: v.Start, End: v.Start}
			}
		}
		*t = focusState{Plan: t.Plan, Phase: "ready", Segments: t.Segments, History: t.History, AlertDevice: t.AlertDevice}
	case "link":
		if !t.active() {
			return bad("Start a session first")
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
		i := slices.IndexFunc(t.Segments, func(v timeSegment) bool { return v.ID == in.Segment })
		if i < 0 {
			return missing
		}
		v := t.Segments[i]
		if v.End == 0 || v.Session == t.Session && (t.active() || t.Phase == "elapsed") || in.Start < v.Start || in.End > v.End || in.End <= in.Start {
			return bad("Trim a finished activity within its recorded times")
		}
		if in.Split != 0 && (in.Split <= in.Start || in.Split >= in.End) {
			return bad("Split inside the activity")
		}
		if in.Merge != "" {
			if in.Split != 0 || in.End != v.End || in.Start != v.Start {
				return bad("Merge before trimming or splitting")
			}
			j := slices.IndexFunc(t.Segments, func(row timeSegment) bool { return row.ID == in.Merge })
			if j < 0 || j == i {
				return missing
			}
			next := t.Segments[j]
			if next.End <= next.Start || next.Start != v.End || next.Session != v.Session || next.Mode != v.Mode || next.Link != v.Link || next.Block != v.Block || next.Round != v.Round || next.Break != v.Break {
				return bad("Only join adjacent intervals in this round with the same task")
			}
			in.End = next.End
			t.Segments[j] = timeSegment{ID: next.ID, Session: next.Session, Start: next.Start, End: next.Start}
		}
		v.Start, v.End = in.Start, in.End
		if in.Split != 0 {
			right := v
			right.Start = in.Split
			right.ID = randomID()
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

type offlineClockCommand struct {
	Receipt  string    `json:"receipt,omitempty"`
	Command  string    `json:"command"`
	At       int64     `json:"at"`
	Mode     string    `json:"mode"`
	Activity string    `json:"activity"`
	Link     string    `json:"link"`
	Block    string    `json:"block"`
	Plan     focusPlan `json:"plan"`
}

// If a reply was lost, the first command or an entire batch may already
// have committed. Only skip that prefix when no other writer intervened.
func (t focusState) pendingSuffix(in *mindInput, version int, device string) {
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

func (t *focusState) replay(changes []offlineClockCommand, now int64, device string) error {
	if len(changes) < 1 || len(changes) > 100 {
		return bad("Sync up to 100 clock changes")
	}
	earliest := now - int64(7*24*time.Hour/time.Millisecond)
	for _, v := range t.Segments {
		earliest = max(earliest, v.Start, v.End)
	}
	earliest = max(earliest, t.PausedAt)
	for _, c := range changes {
		if c.At < earliest || c.At > now+2000 || !slices.Contains([]string{"start", "pause", "resume", "finish"}, c.Command) {
			return bad("Review the saved activity times")
		}
		earliest = c.At
		t.advance(c.At, false)
		if e := t.change(mindInput{Command: c.Command, Plan: c.Plan, Mode: c.Mode, Activity: c.Activity, Link: c.Link, Block: c.Block}, c.At, device); e != nil {
			return e
		}
	}
	t.advance(now, false)
	return nil
}
func sleepFromTimers(mind appRequest, from, to int64) ([]timeSegment, error) {
	state, err := mind.getFocusForProjects()
	if err != nil {
		return nil, err
	}
	var records []timeSegment
	for _, v := range state.Segments {
		if !v.Break && v.Activity == "Sleep" && v.End > v.Start && v.End > from && v.Start < to {
			v.Start, v.End = max(from, v.Start), min(to, v.End)
			records = append(records, v)
		}
	}
	return records, nil
}
func (s *server) dailyClockSummary(a appRequest, r *http.Request) (any, error) {
	g, e := s.appSession(a.ctx, a.tx, r, "mind")
	if e != nil {
		return nil, e
	}
	if g.check() != nil || g.ID != a.ID {
		return nil, forbidden
	}
	m := appRequest{a.ctx, a.tx, g}
	v, e := mindTimer(m, mindInput{})
	if e != nil {
		return nil, e
	}
	data := v.(fields)
	t := data["timer"].(focusState)
	elapsed := t.Elapsed
	for _, segment := range t.Segments {
		if segment.Session == t.Session && segment.End == 0 && !segment.Break {
			elapsed += max(int64(0), data["now"].(int64)-segment.Start)
		}
	}
	return fields{"mode": t.Mode, "activity": t.Activity, "phase": t.Phase, "start": t.Start, "end": t.End, "pausedAt": t.PausedAt, "version": data["version"], "activeMinutes": elapsed / 60000}, nil
}

// Project the same segment receipts across all read-only summaries. Avoid
// double-counting legacy focus rounds when their segment history is present.
func (t focusState) eachTrackedSegment(now int64, visit func(timeSegment)) {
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
		if row.End == 0 && row.Session == t.Session && t.active() {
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
		visit(timeSegment{Session: r.Session, Round: r.Round, Mode: "Focus", Start: r.At - int64(r.Minutes)*60000, End: r.At})
	}
}

func (v timeSegment) clockMinutes(loc *time.Location, visit func(string, float64)) {
	for at := v.Start; at < v.End; {
		local := time.UnixMilli(at).In(loc)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
		end := min(v.End, day.AddDate(0, 0, 1).UnixMilli())
		if end <= at {
			break
		}
		visit(lifeKey(local), float64(end-at)/60000)
		at = end
	}
}

// On-demand playback evidence. Return timing only, never track titles or IDs.
// No implicit access to a PIN-protected library, even with an old Daily grant.
func (s *server) dailyMediaSummary(a appRequest, r *http.Request) (any, error) {
	var in struct{ Day, Zone string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(in.Zone)
	if err != nil || in.Zone == "" || in.Zone == "Local" {
		return nil, bad("Check the local time zone")
	}
	start, err := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if err != nil {
		return nil, bad("Choose a day")
	}
	end := start.AddDate(0, 0, 1)
	intervals := []limitInterval{}
	expires := a.Until
	viewer, err := cinemaMember(a.ctx, a.tx, r)
	cinemaOK := err == nil && viewer.ID == a.ID && viewer.enabled && !viewer.Restricted && !viewer.protected
	if cinemaOK {
		rows, e := a.tx.QueryContext(a.ctx, `SELECT t.since_ms,t.until_ms FROM cinema_play_intervals t JOIN cinema_objects o ON o.id=t.object_id WHERE `+cinemaWhere+` AND t.member=$1 AND t.until_ms>$4 AND t.since_ms<$5`, a.ID, false, viewer.age, start.UnixMilli(), end.UnixMilli())
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var l, h int64
			if e = rows.Scan(&l, &h); e != nil {
				rows.Close()
				return nil, e
			}
			intervals = append(intervals, limitInterval{Start: max(start.UnixMilli(), l), End: min(end.UnixMilli(), h), Group: "video"})
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	grant, err := s.appSession(a.ctx, a.tx, r, "music")
	musicOK := err == nil && grant.ID == a.ID && !grant.Protected && grant.check() == nil
	if musicOK {
		settings, e := musicOptionsOf(appRequest{a.ctx, a.tx, grant})
		if e != nil {
			return nil, e
		}
		musicOK = settings.History
		if grant.Until.Before(expires) {
			expires = grant.Until
		}
	}
	if !musicOK && !cinemaOK {
		return fields{"enabled": false}, nil
	}
	if musicOK {
		rows, err := a.tx.QueryContext(a.ctx, `SELECT t.at_time,t.seconds,i.kind FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music'
 JOIN members m ON m.id=i.owner AND m.active WHERE t.member=$1 AND (i.owner=$1 OR i.audience='household') AND i.kind IN ('track','episode') AND t.at_time>$2 AND t.at_time<$3 ORDER BY t.at_time`, a.ID, start, end.Add(time.Hour))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var at time.Time
			var seconds float64
			var kind string
			if err = rows.Scan(&at, &seconds, &kind); err != nil {
				return nil, err
			}
			left := max(start.UnixMilli(), at.UnixMilli()-int64(seconds*1000))
			right := min(end.UnixMilli(), at.UnixMilli())
			if right > left {
				intervals = append(intervals, limitInterval{Start: left, End: right, Group: kind})
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return summarizePlayback(intervals, expires), nil
}

func summarizePlayback(intervals []limitInterval, expires time.Time) fields {
	slices.SortFunc(intervals, func(x, y limitInterval) int {
		if x.Start < y.Start {
			return -1
		}
		if x.Start > y.Start {
			return 1
		}
		return 0
	})
	summary := []fields{}
	var minutes float64
	var prev int64
	for _, x := range intervals {
		minutes += float64(max(int64(0), x.End-max(prev, x.Start))) / 60000
		prev = max(prev, x.End)
		if n := len(summary); n > 0 && summary[n-1]["kind"] == x.Group && summary[n-1]["end"].(int64) >= x.Start {
			summary[n-1]["end"] = max(summary[n-1]["end"].(int64), x.End)
		} else {
			summary = append(summary, fields{"kind": x.Group, "start": x.Start, "end": x.End})
		}
	}
	return fields{"enabled": true, "minutes": minutes, "intervals": summary, "expires": expires}
}
