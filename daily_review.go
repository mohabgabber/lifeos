package main

import (
	"encoding/json"
	"slices"
)

// A limit ticket cannot request a course, a card by ID or a review history.
// Both read and grade recheck the current intervention and the same due card.
type pauseReview struct {
	Key   string `json:"key,omitempty"`
	Grade string `json:"grade,omitempty"`
}

func eligiblePause(groups []limitView, group string) bool {
	return slices.ContainsFunc(groups, func(g limitView) bool {
		return g.ID == group && g.Intervention == "Academy" && g.Blocked == "" && g.Remaining > 0
	})
}

func (s *server) handleLimits(a appRequest, in limitRequest, source string) (any, error) {
	if in.Review == nil {
		return dailyLimits(a, in, source)
	}
	r := in.Review
	if in.Group == "" || in.Rules != nil || in.Setup != nil || in.CancelChange || in.Insights || in.Reserve || len(in.Intervals) != 0 ||
		((r.Key == "") != (r.Grade == "")) || (r.Grade != "" && !slices.Contains([]string{"Again", "Hard", "Good", "Easy"}, r.Grade)) {
		return nil, forbidden
	}
	empty := fields{"available": false}
	result, err := dailyLimits(a, limitRequest{}, source)
	if err != nil {
		return nil, err
	}
	if !eligiblePause(result.(fields)["groups"].([]limitView), in.Group) {
		return empty, nil
	}
	gate, err := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "learning"})
	if err != nil {
		return nil, err
	}
	if gate.Protected || gate.check() != nil {
		return empty, nil
	}
	learn := appRequest{a.ctx, a.tx, gate}
	cursor := ""
	for {
		data, err := learn.studyPlan(cursor, true)
		if err != nil {
			return nil, err
		}
		card := data.(fields)
		id, _ := card["course"].(string)
		if id == "" {
			next, _ := card["next"].(string)
			if next == "" || next == cursor {
				return empty, nil
			}
			cursor = next
			continue
		}
		// A revision, a different due card, a new day or another device's grade
		// invalidates the previous question. No text is stored in the limit log.
		raw, err := json.Marshal([]any{a.ID, a.Session, in.Group, card})
		if err != nil {
			return nil, err
		}
		key := digest(string(raw))
		if r.Grade == "" {
			return fields{"available": true, "front": card["front"], "back": card["back"], "key": key}, nil
		}
		if key != r.Key {
			return empty, nil
		}
		item, err := learn.get(id, true)
		if err != nil {
			return nil, err
		}
		if !item.Owned || item.Kind != "course" || item.Audience != "private" {
			return empty, nil
		}
		var head learnHeader
		if err = json.Unmarshal(item.Data, &head); err != nil {
			return nil, err
		}
		snap, err := learnVersion(learn, head.Snapshot)
		if err != nil {
			return nil, err
		}
		review := learnInput{ID: id, Event: "pause-" + key[:24], Action: "rate", Grade: r.Grade,
			Version: card["version"].(int), CourseRevision: card["revision"].(int),
			Day: card["day"].(string), Card: card["card"].(string)}
		if _, err = learnReview(learn, item, snap.Course, review, "review"); err != nil {
			return nil, err
		}
		return fields{"saved": true}, nil
	}
}
