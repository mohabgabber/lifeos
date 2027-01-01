package daily

import (
	"encoding/json"
	"lifeos/backend/academy"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
)

func handleLimits(s *platform.Server, a platform.AppRequest, in dailymodel.LimitRequest, source string) (any, error) {
	if in.Review == nil {
		return dailymodel.DailyLimits(a, in, source)
	}
	r := in.Review
	if in.Group == "" || in.Rules != nil || in.Setup != nil || in.CancelChange || in.Insights || in.Reserve || len(in.Intervals) != 0 ||
		((r.Key == "") != (r.Grade == "")) || (r.Grade != "" && !slices.Contains([]string{"Again", "Hard", "Good", "Easy"}, r.Grade)) {
		return nil, platform.Forbidden
	}
	empty := platform.Fields{"available": false}
	result, err := dailymodel.DailyLimits(a, dailymodel.LimitRequest{}, source)
	if err != nil {
		return nil, err
	}
	if !dailymodel.EligiblePause(result.(platform.Fields)["groups"].([]dailymodel.LimitView), in.Group) {
		return empty, nil
	}
	gate, err := s.AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "learning"})
	if err != nil {
		return nil, err
	}
	if gate.Protected || gate.Check() != nil {
		return empty, nil
	}
	learn := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: gate}
	cursor := ""
	for {
		data, err := academy.StudyPlan(learn, cursor, true)
		if err != nil {
			return nil, err
		}
		card := data.(platform.Fields)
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
		key := platform.Digest(string(raw))
		if r.Grade == "" {
			return platform.Fields{"available": true, "front": card["front"], "back": card["back"], "key": key}, nil
		}
		if key != r.Key {
			return empty, nil
		}
		item, err := learn.Get(id, true)
		if err != nil {
			return nil, err
		}
		if !item.Owned || item.Kind != "course" || item.Audience != "private" {
			return empty, nil
		}
		var head academymodel.LearnHeader
		if err = json.Unmarshal(item.Data, &head); err != nil {
			return nil, err
		}
		snap, err := academymodel.LearnVersion(learn, head.Snapshot)
		if err != nil {
			return nil, err
		}
		review := academymodel.LearnInput{ID: id, Event: "pause-" + key[:24], Action: "rate", Grade: r.Grade,
			Version: card["version"].(int), CourseRevision: card["revision"].(int),
			Day: card["day"].(string), Card: card["card"].(string)}
		if _, err = academy.LearnReview(learn, item, snap.Course, review, "review"); err != nil {
			return nil, err
		}
		return platform.Fields{"saved": true}, nil
	}
}
