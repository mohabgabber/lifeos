package main

import (
	"encoding/json"
	"slices"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v3"
)

const learnAlgorithm = "interval-1"
const learnFSRS = "fsrs-5-v1"

// Reconstruct memory from all non-undone events. Legacy intervals stay intact
// until that card is reviewed again, including when a new review is undone.
func validLearnRetention(percent int) bool { return percent >= 80 && percent <= 97 }

func memoryModel(retention int) *fsrs.FSRS {
	p := fsrs.DefaultParam()
	if validLearnRetention(retention) {
		p.RequestRetention = float64(retention) / 100
	}
	p.EnableFuzz = false
	p.EnableShortTerm = false
	p.MaximumInterval = 3650
	return fsrs.NewFSRS(p)
}
func memoryGrade(g string) fsrs.Rating {
	switch g {
	case "Easy":
		return fsrs.Easy
	case "Good":
		return fsrs.Good
	case "Hard":
		return fsrs.Hard
	}
	return fsrs.Again
}

type reviewEvent struct {
	Response  string `json:"response,omitempty"`
	Retention int    `json:"retention,omitempty"`
	ID        string `json:"id"`
	Algorithm string `json:"algorithm"`
	Card      string `json:"card"`
	Day       string `json:"day"`
	At        int64  `json:"at"`
	Grade     string `json:"grade"`
	Undo      string `json:"undo,omitempty"`
	Revision  int    `json:"revision"`
}
type learnSchedule struct {
	Delayed    int            `json:"delayed,omitempty"`
	Recalled   int            `json:"recalled,omitempty"`
	Stability  float64        `json:"stability,omitempty"`
	Difficulty float64        `json:"difficulty,omitempty"`
	Next       map[string]int `json:"next,omitempty"`
	Reviewed   string         `json:"reviewed,omitempty"`

	Interval  int    `json:"interval"`
	Strength  int    `json:"strength"`
	Lapses    int    `json:"lapses"`
	Due       string `json:"due"`
	Suspended bool   `json:"suspended"`
}
type learnDeck struct {
	Hidden  map[string]bool          `json:"hidden,omitempty"`
	Award   *studyAward              `json:"studyAward,omitempty"`
	Version int                      `json:"version"`
	Cards   map[string]learnSchedule `json:"cards"`
	Days    map[string]int           `json:"days"`
	Last    string                   `json:"last"`
}

// Group exact same-deck repeats without deleting their records or hiding
// any scheduled reviews, including existing Anki and reverse histories.
func (d *learnDeck) hideDuplicates(cards []learnCard) {
	type identity struct {
		deck, lesson, front, back, image, audio, topic string
		reverse                                        bool
	}
	key := func(c learnCard) identity {
		return identity{c.Deck, c.Lesson, c.Front, c.Back, c.Image, c.Audio, c.Topic, c.Reverse}
	}
	known := map[identity]bool{}
	hasHistory := func(c learnCard) bool {
		_, seen := d.Cards[c.ID]
		_, reverse := d.Cards[c.ID+":reverse"]
		return seen || reverse
	}
	d.Hidden = nil
	for _, c := range cards {
		if hasHistory(c) {
			known[key(c)] = true
		}
	}
	for _, c := range cards {
		k := key(c)
		if known[k] && !hasHistory(c) {
			if d.Hidden == nil {
				d.Hidden = map[string]bool{}
			}
			d.Hidden[c.ID] = true
			if c.Reverse {
				d.Hidden[c.ID+":reverse"] = true
			}
		}
		known[k] = true
	}
}

func replayReviews(events []reviewEvent, target ...int) (learnDeck, error) {
	d := learnDeck{Cards: map[string]learnSchedule{}, Days: map[string]int{}}
	// A target change affects future reviews only. Replay keeps the target in effect at each grade.
	models := map[int]*fsrs.FSRS{}
	model := func(retention int) *fsrs.FSRS {
		if models[retention] == nil {
			models[retention] = memoryModel(retention)
		}
		return models[retention]
	}
	previewTarget := 0
	if len(target) > 0 {
		previewTarget = target[0]
	}
	memory := map[string]fsrs.Card{}
	undone := map[string]bool{}
	for _, e := range events {
		if e.Undo != "" {
			undone[e.Undo] = true
		}
	}
	for _, e := range events {
		if undone[e.ID] || e.Undo != "" {
			continue
		}
		day, err := time.Parse(time.DateOnly, e.Day)
		if err != nil || (e.Algorithm != learnAlgorithm && e.Algorithm != learnFSRS) {
			return d, bad("Unknown review schedule")
		}
		s := d.Cards[e.Card]
		if s.Strength == 0 {
			s.Strength = 250
		}
		switch e.Grade {
		case "Resume":
			s.Suspended = false
			s.Lapses = 0
			s.Interval = 0
		case "Again":
			s.Interval = 0
			s.Strength = max(130, s.Strength-20)
			s.Lapses++
			s.Suspended = s.Lapses >= 8
		case "Hard":
			s.Interval = max(1, (s.Interval*12+5)/10)
			s.Strength = max(130, s.Strength-15)
		case "Good":
			s.Interval = max(1, (s.Interval*s.Strength+50)/100)
		case "Easy":
			s.Interval = max(4, (s.Interval*(s.Strength+30)+50)/100)
			s.Strength = min(320, s.Strength+15)
		default:
			return d, bad("Choose Again, Hard, Good or Easy")
		}
		if e.Grade == "Resume" {
			delete(memory, e.Card)
			s.Stability = 0
			s.Difficulty = 0
			s.Reviewed = ""
		} else {
			m := memory[e.Card]
			if day.Before(m.LastReview) {
				day = m.LastReview
			}
			if !m.LastReview.IsZero() && day.After(m.LastReview) {
				s.Delayed++
				if e.Grade != "Again" {
					s.Recalled++
				}
			}
			m = model(e.Retention).Next(m, day, memoryGrade(e.Grade)).Card
			memory[e.Card] = m
			if e.Algorithm == learnFSRS {
				s.Stability = m.Stability
				s.Difficulty = m.Difficulty
				s.Reviewed = day.Format(time.DateOnly)
				if e.Grade != "Again" {
					s.Interval = max(1, int(m.ScheduledDays))
				}
			}
		}
		s.Interval = min(s.Interval, 3650)
		s.Due = day.AddDate(0, 0, s.Interval).Format(time.DateOnly)
		if e.Grade != "Resume" {
			d.Days[e.Day]++
		}
		d.Last = e.ID
		d.Cards[e.Card] = s
	}
	// Precompute next-grade intervals without using the wall clock in replay.
	// A review date later than the projected day is handled by the next server replay.
	for id, m := range memory {
		s := d.Cards[id]
		if s.Stability == 0 {
			continue
		}
		s.Next = map[string]int{}
		on := m.Due
		if s.Interval == 0 {
			on = m.LastReview
		}
		choices := model(previewTarget).Repeat(m, on)
		for _, g := range []string{"Hard", "Good", "Easy"} {
			s.Next[g] = max(1, int(choices[memoryGrade(g)].Card.ScheduledDays))
		}
		d.Cards[id] = s
	}
	d.Version = len(events)
	return d, nil
}

// Keep immutable events separate from the replayable projection.
func learnEvents(a appRequest, id string) ([]reviewEvent, error) {
	rows, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='reviews' AND i.parent=$3 ORDER BY i.created,i.id", a.App, a.ID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []reviewEvent{}
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return nil, e
		}
		var batch []reviewEvent
		if e = json.Unmarshal(x.Data, &batch); e != nil {
			return nil, e
		}
		events = append(events, batch...)
	}
	return events, rows.Err()
}
func learnDecks(a appRequest, id string, target ...int) (learnDeck, error) {
	events, e := learnEvents(a, id)
	if e != nil {
		return learnDeck{}, e
	}
	return replayReviews(events, target...)
}
func learnReview(a appRequest, item appItem, c learnCourse, in learnInput, op string) (any, error) {
	events, e := learnEvents(a, item.ID)
	if e != nil {
		return nil, e
	}
	if op == "events" {
		return fields{"events": events, "algorithm": learnFSRS}, nil
	}
	state, e := a.personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	progress := learnProgress{Limit: 40}
	if state.Version > 0 {
		if e = json.Unmarshal(state.Data, &progress); e != nil {
			return nil, e
		}
	}
	d, e := replayReviews(events, progress.Retention)
	if e != nil {
		return nil, e
	}
	d.hideDuplicates(c.Cards)
	if !learnID.MatchString(in.Event) {
		return nil, bad("Missing review ID")
	}
	if slices.ContainsFunc(events, func(x reviewEvent) bool { return x.ID == in.Event }) {
		return d, nil
	}
	if in.CourseRevision != 0 && in.CourseRevision != c.Revision {
		return nil, problem{409, "This course has a new revision. Check the pending grades before continuing."}
	}
	if in.Version != d.Version {
		return nil, problem{409, "This deck changed on another screen. Reload before grading."}
	}
	day, e := time.Parse(time.DateOnly, in.Day)
	now := time.Now()
	if e != nil || day.After(now.Add(24*time.Hour)) || day.Before(now.Add(-8*24*time.Hour)) {
		return nil, bad("Check your local day or sync recent reviews")
	}
	captured := now.UnixMilli()
	if in.At != 0 {
		when := time.UnixMilli(in.At)
		if when.Before(now.Add(-7*24*time.Hour)) || when.After(now.Add(5*time.Minute)) || when.Before(day.Add(-14*time.Hour)) || !when.Before(day.Add(36*time.Hour)) {
			return nil, bad("Check the review time and sync within seven days")
		}
		captured = in.At
	}
	if len(in.Response) > 2400 {
		return nil, bad("Shorten the recalled response")
	}
	entry := reviewEvent{Response: in.Response, Retention: progress.Retention, ID: in.Event, Card: in.Card, Day: in.Day, At: captured, Grade: in.Grade, Algorithm: learnFSRS, Revision: c.Revision}
	if in.Action == "undo" {
		if d.Last == "" || in.Key != d.Last {
			return nil, bad("Only the most recent grade can be undone")
		}
		entry.Undo = d.Last
		entry.Grade = "Undo"
	} else {
		if !slices.ContainsFunc(c.Cards, func(v learnCard) bool { return v.ID == in.Card || v.Reverse && v.ID+":reverse" == in.Card }) {
			return nil, missing
		}
		if in.Grade != "Resume" && d.Days[in.Day] >= progress.Limit {
			return nil, bad("Daily review limit reached")
		}
		if d.Cards[in.Card].Suspended != (in.Grade == "Resume") {
			return nil, bad("Check the suspended card before continuing")
		}
	}
	prior := d.Cards[in.Card]
	d, e = replayReviews(append(events, entry), progress.Retention)
	if e != nil {
		return nil, e
	}
	d.hideDuplicates(c.Cards)
	// The course row lock serializes append and undo across devices.
	x := appItem{Kind: "reviews", Parent: item.ID, Audience: "private"}
	offset := len(events) % 250
	if offset > 0 {
		x, e = a.readItem(a.tx.QueryRowContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='reviews' AND i.parent=$3 ORDER BY i.created DESC,i.id DESC LIMIT 1 FOR UPDATE", a.App, a.ID, item.ID))
		if e != nil {
			return nil, e
		}
	}
	_, e = a.save(x, append(events[len(events)-offset:], entry))
	if e == nil && entry.Grade != "Resume" && entry.Grade != "Undo" && entry.Grade != "Again" &&
		(prior.Due == "" || entry.Day >= prior.Due) {
		d.Award, e = a.studyReward("review", item.ID+"/"+in.Card, 1)
		if d.Award != nil && !d.Award.Major {
			switch {
			case prior.Lapses > 0 && d.Cards[in.Card].Recalled > prior.Recalled:
				d.Award.Event = "correction"
				d.Award.Title = "Recovered after a lapse"
			case prior.Difficulty >= 7:
				d.Award.Event = "applied"
				d.Award.Title = "Difficult card recalled"
			}
		}
	}
	return d, e
}
