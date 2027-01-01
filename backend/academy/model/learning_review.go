package model

import (
	"encoding/json"
	fsrs "github.com/open-spaced-repetition/go-fsrs/v3"
	"lifeos/backend/internal/platform"
	"time"
)

const LearnAlgorithm = "interval-1"

const LearnFSRS = "fsrs-5-v1"

// Reconstruct memory from all non-undone events. Legacy intervals stay intact
// until that card is reviewed again, including when a new review is undone.
func ValidLearnRetention(percent int) bool { return percent >= 80 && percent <= 97 }

func memoryModel(retention int) *fsrs.FSRS {
	p := fsrs.DefaultParam()
	if ValidLearnRetention(retention) {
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

type ReviewEvent struct {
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

type LearnSchedule struct {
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

type LearnDeck struct {
	Hidden  map[string]bool          `json:"hidden,omitempty"`
	Award   *platform.StudyAward     `json:"studyAward,omitempty"`
	Version int                      `json:"version"`
	Cards   map[string]LearnSchedule `json:"cards"`
	Days    map[string]int           `json:"days"`
	Last    string                   `json:"last"`
}

// Group exact same-deck repeats without deleting their records or hiding
// any scheduled reviews, including existing Anki and reverse histories.
func (d *LearnDeck) HideDuplicates(cards []LearnCard) {
	type identity struct {
		deck, lesson, front, back, image, audio, topic string
		reverse                                        bool
	}
	key := func(c LearnCard) identity {
		return identity{c.Deck, c.Lesson, c.Front, c.Back, c.Image, c.Audio, c.Topic, c.Reverse}
	}
	known := map[identity]bool{}
	hasHistory := func(c LearnCard) bool {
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

func ReplayReviews(events []ReviewEvent, target ...int) (LearnDeck, error) {
	d := LearnDeck{Cards: map[string]LearnSchedule{}, Days: map[string]int{}}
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
		if err != nil || (e.Algorithm != LearnAlgorithm && e.Algorithm != LearnFSRS) {
			return d, platform.Bad("Unknown review schedule")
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
			return d, platform.Bad("Choose Again, Hard, Good or Easy")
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
			if e.Algorithm == LearnFSRS {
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
func LearnEvents(a platform.AppRequest, id string) ([]ReviewEvent, error) {
	rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='reviews' AND i.parent=$3 ORDER BY i.created,i.id", a.App, a.ID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []ReviewEvent{}
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return nil, e
		}
		var batch []ReviewEvent
		if e = json.Unmarshal(x.Data, &batch); e != nil {
			return nil, e
		}
		events = append(events, batch...)
	}
	return events, rows.Err()
}

func LearnDecks(a platform.AppRequest, id string, target ...int) (LearnDeck, error) {
	events, e := LearnEvents(a, id)
	if e != nil {
		return LearnDeck{}, e
	}
	return ReplayReviews(events, target...)
}
