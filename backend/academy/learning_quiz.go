package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

func learnExam(a platform.AppRequest, item platform.AppItem, c academymodel.LearnCourse, in academymodel.LearnInput) (any, error) {
	x, e := a.Personal("exam", item.ID)
	if e != nil {
		return nil, e
	}
	if in.Version != x.Version {
		return nil, platform.Problem{Code: 409, Text: "This exam changed on another screen. Reload before continuing."}
	}
	var exam academymodel.LearnAttempt
	if x.Version != 0 {
		if e = json.Unmarshal(x.Data, &exam); e != nil {
			return nil, e
		}
	}
	now := time.Now().UnixMilli()
	bank := map[string]academymodel.LearnQuestion{}
	for _, v := range c.Questions {
		bank[v.ID] = v
	}
	expired := exam.Deadline > 0 && now >= exam.Deadline
	var report academymodel.LearnPerformance
	adaptive := in.Difficulty == "adaptive" && in.Action == "start"
	if in.Action == "performance" || in.Action == "practiceMisses" || adaptive {
		if (!adaptive || in.CourseRevision != 0) && in.CourseRevision != c.Revision {
			return nil, platform.Problem{Code: 409, Text: "The course changed. Reopen it to review your results."}
		}
		if exam.Revision == c.Revision && exam.Start > 0 && exam.Submitted == 0 {
			return nil, platform.Bad("Finish the current attempt first")
		}
		report, e = academymodel.RecentPerformance(a, item.ID, bank, exam, c.Revision)
		if e != nil {
			return nil, e
		}
		if in.Action == "performance" {
			return report, nil
		}
	}
	switch in.Action {
	case "start", "retry", "practiceMisses":
		if exam.Start > 0 && exam.Submitted == 0 && exam.Revision == c.Revision {
			return nil, platform.Bad("Finish the current attempt first")
		}
		if in.Minutes < 0 || in.Minutes > 240 || in.Seed < 0 || in.Seed > 2147483647 || in.Limit < 0 || in.Limit > 100 {
			return nil, platform.Bad("Choose a valid time, seed and number of questions")
		}
		order := []string{}
		allowed := map[string]bool{}
		if in.Action == "start" && in.Lesson != "" {
			for _, l := range c.Lessons {
				if l.ID == in.Lesson {
					for _, step := range c.Lessons {
						if step.ID == l.ID || l.Section != "" && step.Section == l.Section {
							allowed[step.ID] = true
						}
					}
				}
			}
		}
		for _, q := range c.Questions {
			if in.Action == "start" && in.Lesson != "" && !allowed[q.Lesson] {
				continue
			}
			if in.Action == "start" && in.Key != "" && q.ID != in.Key {
				continue
			}
			// A difficulty is a deterministic preference for the level of recall
			// required by a question, not a guessed assessment of the learner.
			tier := [...]string{"recall", "applied", "advanced"}[academymodel.QuizTier(q)]
			if !adaptive && in.Difficulty != "" && in.Difficulty != tier {
				continue
			}
			if in.Topic != "" && q.Topic != in.Topic {
				continue
			}
			if in.Action == "practiceMisses" && !report.MissedIDs[q.ID] {
				continue
			}
			if in.Action == "retry" {
				if res, ok := exam.Results[q.ID]; !ok || res.Self || res.Score == 1 || exam.Revision != c.Revision {
					continue
				}
			}
			order = append(order, q.ID)
		}
		if len(order) == 0 {
			return nil, platform.Bad("There are no matching questions")
		}
		if exam.Start > 0 {
			archived := exam
			archived.Credited = nil
			if _, e = a.Save(platform.AppItem{Parent: item.ID, Kind: "attempt", Audience: "private"}, archived); e != nil {
				return nil, e
			}
		}
		r := rand.New(rand.NewPCG(uint64(in.Seed), 1))
		r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		if adaptive {
			academymodel.AdaptQuiz(order, bank, report)
		}
		count := in.Limit
		if count == 0 {
			count = 100
		}
		order = academymodel.LinkedQuestions(order, bank, count)
		if len(order) == 0 {
			return nil, platform.Bad("Choose a larger limit for this multi-part exercise")
		}
		previous := exam
		exam = academymodel.LearnAttempt{Credited: previous.Credited, Seed: in.Seed, Revision: c.Revision, Start: now, Order: order, Answers: map[string][]string{}}
		exam.ChooseVariants(bank, previous)
		if in.Minutes > 0 {
			exam.Deadline = now + int64(in.Minutes)*60000
		}
	case "hint":
		if exam.Start == 0 || exam.Submitted != 0 || exam.Deadline != 0 || exam.Revision != c.Revision || !slices.Contains(exam.Order, in.Key) {
			return nil, platform.Bad("Hints are available during untimed practice only")
		}
		if exam.Hints == nil {
			exam.Hints = map[string]bool{}
		}
		exam.Hints[in.Key] = true
	case "answer", "submit":
		if exam.Start == 0 || exam.Submitted != 0 || exam.Revision != c.Revision {
			return nil, platform.Bad("Start a new attempt")
		}
		if !expired {
			for id, answer := range in.Answers {
				if !slices.Contains(exam.Order, id) || len(answer) > 24 {
					return nil, platform.Bad("Check the question number")
				}
				for _, v := range answer {
					if len(v) > 4096 {
						return nil, platform.Bad("Shorten the answer")
					}
				}
				exam.Answers[id] = answer
			}
		}
		if in.Action == "submit" || expired {
			exam.Submitted = now
			exam.Results = map[string]academymodel.LearnResult{}
			for _, id := range exam.Order {
				q := bank[id].Variant(exam.Variants[id])
				exam.Results[id] = academymodel.LearnResult{Score: q.Grade(exam.Answers[id]), Key: q.Answers, Explanation: q.Explanation, Self: q.Manual()}
			}
		}
	case "mark":
		if exam.Submitted == 0 || exam.Revision != c.Revision {
			return nil, platform.Bad("Submit the exam first")
		}
		res, ok := exam.Results[in.Key]
		if !ok || !res.Self || in.Limit < 0 || in.Limit > 100 {
			return nil, platform.Bad("Choose a free response and a score from 0 to 100")
		}
		res.Score = float64(in.Limit) / 100
		res.Self = false
		exam.Results[in.Key] = res
	default:
		return nil, platform.Bad("Choose an exam action")
	}
	fresh := false
	if (in.Action == "submit" || in.Action == "answer") && exam.Submitted != 0 {
		// Retain only current IDs so retired authoring revisions cannot grow this map.
		credited := map[string]bool{}
		for id := range bank {
			if exam.Credited[id] {
				credited[id] = true
				continue
			}
			r, ok := exam.Results[id]
			if !ok || r.Self || bank[id].Manual() || r.Score != 1 || exam.Hints[id] {
				continue
			}
			fresh = true
			credited[id] = true
		}
		exam.Credited = credited
	}
	x, e = a.Save(x, exam)
	if e != nil {
		return nil, e
	}
	result := platform.Fields{"data": exam, "version": x.Version, "now": now}
	if fresh {
		for _, answers := range exam.Answers {
			if slices.ContainsFunc(answers, func(v string) bool { return strings.TrimSpace(v) != "" }) {
				reward, err := StudyReward(a, "quiz", item.ID, 1)
				if err != nil {
					return nil, err
				}
				if reward != nil {
					correct, demanding := 0, false
					for id, r := range exam.Results {
						q := bank[id]
						if !r.Self && !q.Manual() && r.Score == 1 && !exam.Hints[id] {
							correct++
							demanding = demanding || academymodel.QuizTier(q) > 1
						}
					}
					if !reward.Major {
						switch {
						case correct >= 3:
							reward.Event = "combo"
							reward.Title = "Three or more correct"
						case demanding:
							reward.Event = "applied"
							reward.Title = "Applied question solved"
						case correct > 0:
							reward.Title = "Correct answer"
						default:
							reward.Event = "submitted"
							reward.Title = "Assessment saved"
						}
					}
					result["studyAward"] = reward
				}
				break
			}
		}
	}
	return result, nil
}

// A mixed bank is an immutable starting point for a learner's own exam.
// Keys remain server-side. Its independent revision preserves old attempts
// even if an original source course subsequently changes.
func assembleLearnExam(a platform.AppRequest, in academymodel.LearnInput) (any, error) {
	if !academymodel.LearnText(in.Name, 240) || len(in.Sources) < 2 || len(in.Sources) > 12 {
		return nil, platform.Bad("Name the bank and choose two to twelve courses")
	}
	ids := slices.Clone(in.Sources)
	slices.Sort(ids)
	if len(slices.Compact(ids)) != len(ids) {
		return nil, platform.Bad("Choose distinct sources")
	}
	c := academymodel.LearnCourse{Title: in.Name, Revision: 1, Lessons: []academymodel.LearnLesson{}, Cards: []academymodel.LearnCard{}, Questions: []academymodel.LearnQuestion{}}
	sources := []string{}
	fingerprint := in.Name
	for _, id := range ids {
		x, e := a.Get(id, false)
		if e != nil || !x.Owned || x.Kind != "course" {
			return nil, platform.Missing
		}
		var h academymodel.LearnHeader
		if e = json.Unmarshal(x.Data, &h); e != nil {
			return nil, e
		}
		snapshot, e := academymodel.LearnVersion(a, h.Snapshot)
		if e != nil {
			return nil, e
		}
		if len(snapshot.Course.Questions) == 0 {
			return nil, platform.Bad("Select courses with question banks")
		}
		sources = append(sources, h.Title)
		fingerprint += "|" + h.Snapshot
		for _, q := range snapshot.Course.Questions {
			if q.After != "" {
				q.After = platform.Digest(id + "/" + q.After)[:32]
			}
			q.ID = platform.Digest(id + "/" + q.ID)[:32]
			q.Lesson = ""
			if q.Topic == "" && len(h.Title) < 150 {
				q.Topic = h.Title
			}
			c.Questions = append(c.Questions, q)
			if len(c.Questions) > 500 {
				return nil, platform.Bad("Choose smaller banks with up to 500 questions combined")
			}
		}
	}
	c.Summary = "Exam sources · " + strings.Join(sources, " · ")
	c.Package = "exam_" + platform.Digest(fingerprint)[:32]
	old, e := a.Personal("course", c.Package)
	if e != nil {
		return nil, e
	}
	if old.Version > 0 {
		return platform.Fields{"id": old.ID}, nil
	}
	return learnImport(a, "save", academymodel.LearnInput{Course: &c})
}
