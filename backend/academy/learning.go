package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

func LearningRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "learning", strings.Fields("academy checkpoint assemble study-links catalog open resume progress stream begin chunk finish cancel fetch publish save enhance history archive review events exam tutor evidence"), func(a platform.AppRequest, op string, r *http.Request) (any, error) {
		if op == "tutor" {
			return courseTutor(s, a, r)
		}
		return learningAPI(a, op, r)
	})
}

func learningAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "checkpoint" {
		return syncdatamodel.ExperienceCheckpoints(a, r)
	}
	if op == "academy" {
		return academyAPI(a, r)
	}
	if op == "study-links" {
		return academymodel.StudyLinks(a, r)
	}
	if op == "chunk" {
		return a.Chunk(r)
	}
	var in academymodel.LearnInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	switch op {
	case "assemble":
		return assembleLearnExam(a, in)
	case "catalog":
		list, next, e := a.Items([]string{"course", "upload", "preview"}, in.Cursor)
		if e != nil {
			return nil, e
		}
		if e = academymodel.StudyCatalog(a, list); e != nil {
			return nil, e
		}
		used, e := a.Usage()
		if e != nil {
			return nil, e
		}
		return platform.Fields{"items": list, "next": next, "used": used, "quotaMB": a.Quota}, e
	case "begin", "finish", "cancel", "fetch", "publish", "save", "enhance":
		return learnImport(a, op, in)
	}
	item, e := a.Get(in.ID, op != "open" && op != "stream")
	if e != nil {
		return nil, e
	}
	if item.Kind != "course" || !item.Owned {
		return nil, platform.Missing
	}
	var head academymodel.LearnHeader
	if e = json.Unmarshal(item.Data, &head); e != nil {
		return nil, e
	}
	if op == "history" {
		out := []academymodel.LearnHeader{}
		for head.Snapshot != "" && len(out) < 100 {
			out = append(out, head)
			if head.Previous == "" {
				break
			}
			prior, e := academymodel.LearnVersion(a, head.Previous)
			if e != nil {
				return nil, e
			}
			head = prior.Header
		}
		return platform.Fields{"history": out}, nil
	}
	if op == "stream" {
		if in.Version != 0 && in.Version != item.Version {
			return nil, platform.Problem{Code: 409, Text: "Course changed. Reopen it before saving media."}
		}
		if head.Mimes[in.Slot] == "" {
			return nil, platform.Missing
		}
		return a.Ticket(head.AssetSource(in.Slot), in.Slot, in.Offline)
	}
	if op == "archive" {
		if in.Version != item.Version {
			return nil, platform.Problem{Code: 409, Text: "Reload the course first"}
		}
		if _, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND parent=$3 AND kind IN ('snapshot','attempt','reviews','progress','exam','study-position','study-goal','coach-memo')", a.App, a.ID, item.ID); e != nil {
			return nil, e
		}
		return platform.Done, a.Erase(item.ID, item.Version)
	}
	snap, e := academymodel.LearnVersion(a, head.Snapshot)
	if e != nil {
		return nil, e
	}
	c := snap.Course
	if op == "evidence" {
		return academymodel.AcademyEvidence(a, item, c, in.Offset)
	}
	if op == "exam" {
		return learnExam(a, item, c, in)
	}
	if op == "review" || op == "events" {
		return LearnReview(a, item, c, in, op)
	}
	state, e := a.Personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	p := academymodel.LearnProgress{Done: map[string]bool{}, Notes: []academymodel.LearnNote{}, Remind: map[string]int64{}, Limit: 40}
	if state.Version > 0 {
		if e = json.Unmarshal(state.Data, &p); e != nil {
			return nil, e
		}
	}
	if op == "resume" {
		return courseCursor(a, in, c, p, true)
	}
	if op == "progress" {
		earned := ""
		if in.Version != state.Version {
			return nil, platform.Problem{Code: 409, Text: "Progress changed on another screen. Reopen the course before saving."}
		}
		var lesson *academymodel.LearnLesson
		for i, l := range c.Lessons {
			if l.ID == in.Lesson {
				lesson = &c.Lessons[i]
			}
		}
		if lesson == nil && in.Action != "limit" && in.Action != "remove" {
			return nil, platform.Missing
		}
		if p.Credited == nil {
			p.Credited = map[string]bool{}
			for id, done := range p.Done {
				if done {
					p.Credited[id] = true
				}
			}
		}
		switch in.Action {
		case "complete":
			for _, key := range lesson.Requires {
				if !p.Done[key] {
					return nil, platform.Bad("Complete the earlier lessons first")
				}
			}
			if !p.Done[lesson.ID] && !p.Credited[lesson.ID] {
				earned = "lesson"
				p.Credited[lesson.ID] = true
			}
			p.Done[lesson.ID] = true
			delete(p.Remind, lesson.ID)
		case "reset":
			delete(p.Done, lesson.ID)
			for _, l := range c.Lessons {
				for _, id := range l.Requires {
					if !p.Done[id] {
						delete(p.Done, l.ID)
					}
				}
			}
		case "note":
			n := in.Note
			if !n.Reference.Valid() || !academymodel.LearnText(n.Text, 8192) || len(n.Quote) > 4096 || n.Page < 0 || n.Page > 100000 || n.Second < 0 || n.Second > 604800 || len(p.Notes) >= 1000 {
				return nil, platform.Bad("Check the note and its location")
			}
			n.ID = platform.RandomID()
			n.Lesson = in.Lesson
			p.Notes = append(p.Notes, n)
			earned = "note"
		case "remove":
			p.Notes = slices.DeleteFunc(p.Notes, func(n academymodel.LearnNote) bool { return n.ID == in.Key })
		case "limit":
			if in.Limit < 1 || in.Limit > 500 {
				return nil, platform.Bad("Set a daily limit between 1 and 500")
			}
			if in.Retention != 0 {
				if !academymodel.ValidLearnRetention(in.Retention) {
					return nil, platform.Bad("Choose a recall target between 80% and 97%")
				}
				p.Retention = in.Retention
			}
			p.Limit = in.Limit
		case "schedule":
			if in.At == 0 {
				delete(p.Remind, in.Lesson)
			} else if p.Done[in.Lesson] {
				return nil, platform.Bad("Mark the lesson incomplete before scheduling it")
			} else if in.At <= time.Now().UnixMilli() || in.At > time.Now().AddDate(5, 0, 0).UnixMilli() {
				return nil, platform.Bad("Choose a future time within five years")
			} else {
				p.Remind[in.Lesson] = in.At
			}
		default:
			return nil, platform.Bad("Choose a progress action")
		}
		if in.Action == "schedule" || in.Action == "complete" {
			if e = academymodel.StudyTimes(a, item.ID, c, p); e != nil {
				return nil, e
			}
		}
		saved, err := a.Save(state, p)
		if err == nil {
			saved.Award, err = StudyReward(a, earned, item.ID+"/"+in.Lesson, 1)
			if reward := saved.Award; reward != nil && earned == "lesson" {
				chapter, graduated := true, true
				for _, l := range c.Lessons {
					if !p.Done[l.ID] {
						graduated = false
						if l.Section == lesson.Section {
							chapter = false
						}
					}
				}
				switch {
				case graduated:
					reward.Title = "Course completed"
					reward.Event = "graduation"
					reward.Major = true
				case chapter:
					reward.Title = "Chapter completed"
					reward.Event = "chapter"
					reward.Major = true
				case !reward.Major:
					reward.Title = "Lesson completed"
				}
			}
		}
		return saved, err
	}
	if op != "open" {
		return nil, platform.Missing
	}
	// Existing courses may have reminders from before the shared wall.
	if len(p.Remind) > 0 {
		if e = academymodel.StudyTimes(a, item.ID, c, p); e != nil {
			return nil, e
		}
	}
	if c.Questions == nil {
		c.Questions = []academymodel.LearnQuestion{}
	}
	if c.Cards == nil {
		c.Cards = []academymodel.LearnCard{}
	}
	if c.Lessons == nil {
		c.Lessons = []academymodel.LearnLesson{}
	}
	for i := range c.Questions {
		c.Questions[i].Variants = nil
		c.Questions[i].Answers = nil
		c.Questions[i].Explanation = ""
		c.Questions[i].Tolerance = 0
	}
	review, e := academymodel.LearnDecks(a, item.ID, p.Retention)
	if e != nil {
		return nil, e
	}
	review.HideDuplicates(c.Cards)
	exam, e := academymodel.LearnCurrent(a, item.ID, c.Revision)
	if e != nil {
		return nil, e
	}
	queueKey, err := platform.AppProof("learning", a.ID, "review queue", item.ID)
	if err != nil {
		return nil, err
	}
	assets, err := academymodel.CourseAssets(a, head)
	if err != nil {
		return nil, err
	}
	position, err := courseCursor(a, in, c, p, false)
	if err != nil {
		return nil, err
	}
	return platform.Fields{"cursor": position, "assets": assets, "reviewKey": queueKey, "id": item.ID, "version": item.Version, "course": c, "header": head, "progress": p, "progressVersion": state.Version, "deck": review, "exam": exam}, nil
}
