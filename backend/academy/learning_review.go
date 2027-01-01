package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"slices"
	"time"
)

func LearnReview(a platform.AppRequest, item platform.AppItem, c academymodel.LearnCourse, in academymodel.LearnInput, op string) (any, error) {
	events, e := academymodel.LearnEvents(a, item.ID)
	if e != nil {
		return nil, e
	}
	if op == "events" {
		return platform.Fields{"events": events, "algorithm": academymodel.LearnFSRS}, nil
	}
	state, e := a.Personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	progress := academymodel.LearnProgress{Limit: 40}
	if state.Version > 0 {
		if e = json.Unmarshal(state.Data, &progress); e != nil {
			return nil, e
		}
	}
	d, e := academymodel.ReplayReviews(events, progress.Retention)
	if e != nil {
		return nil, e
	}
	d.HideDuplicates(c.Cards)
	if !academymodel.LearnID.MatchString(in.Event) {
		return nil, platform.Bad("Missing review ID")
	}
	if slices.ContainsFunc(events, func(x academymodel.ReviewEvent) bool { return x.ID == in.Event }) {
		return d, nil
	}
	if in.CourseRevision != 0 && in.CourseRevision != c.Revision {
		return nil, platform.Problem{Code: 409, Text: "This course has a new revision. Check the pending grades before continuing."}
	}
	if in.Version != d.Version {
		return nil, platform.Problem{Code: 409, Text: "This deck changed on another screen. Reload before grading."}
	}
	day, e := time.Parse(time.DateOnly, in.Day)
	now := time.Now()
	if e != nil || day.After(now.Add(24*time.Hour)) || day.Before(now.Add(-8*24*time.Hour)) {
		return nil, platform.Bad("Check your local day or sync recent reviews")
	}
	captured := now.UnixMilli()
	if in.At != 0 {
		when := time.UnixMilli(in.At)
		if when.Before(now.Add(-7*24*time.Hour)) || when.After(now.Add(5*time.Minute)) || when.Before(day.Add(-14*time.Hour)) || !when.Before(day.Add(36*time.Hour)) {
			return nil, platform.Bad("Check the review time and sync within seven days")
		}
		captured = in.At
	}
	if len(in.Response) > 2400 {
		return nil, platform.Bad("Shorten the recalled response")
	}
	entry := academymodel.ReviewEvent{Response: in.Response, Retention: progress.Retention, ID: in.Event, Card: in.Card, Day: in.Day, At: captured, Grade: in.Grade, Algorithm: academymodel.LearnFSRS, Revision: c.Revision}
	if in.Action == "undo" {
		if d.Last == "" || in.Key != d.Last {
			return nil, platform.Bad("Only the most recent grade can be undone")
		}
		entry.Undo = d.Last
		entry.Grade = "Undo"
	} else {
		if !slices.ContainsFunc(c.Cards, func(v academymodel.LearnCard) bool { return v.ID == in.Card || v.Reverse && v.ID+":reverse" == in.Card }) {
			return nil, platform.Missing
		}
		if in.Grade != "Resume" && d.Days[in.Day] >= progress.Limit {
			return nil, platform.Bad("Daily review limit reached")
		}
		if d.Cards[in.Card].Suspended != (in.Grade == "Resume") {
			return nil, platform.Bad("Check the suspended card before continuing")
		}
	}
	prior := d.Cards[in.Card]
	d, e = academymodel.ReplayReviews(append(events, entry), progress.Retention)
	if e != nil {
		return nil, e
	}
	d.HideDuplicates(c.Cards)
	// The course row lock serializes append and undo across devices.
	x := platform.AppItem{Kind: "reviews", Parent: item.ID, Audience: "private"}
	offset := len(events) % 250
	if offset > 0 {
		x, e = a.ReadItem(a.Tx.QueryRowContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='reviews' AND i.parent=$3 ORDER BY i.created DESC,i.id DESC LIMIT 1 FOR UPDATE", a.App, a.ID, item.ID))
		if e != nil {
			return nil, e
		}
	}
	_, e = a.Save(x, append(events[len(events)-offset:], entry))
	if e == nil && entry.Grade != "Resume" && entry.Grade != "Undo" && entry.Grade != "Again" &&
		(prior.Due == "" || entry.Day >= prior.Due) {
		d.Award, e = StudyReward(a, "review", item.ID+"/"+in.Card, 1)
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
