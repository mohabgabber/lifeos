package main

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Variants are author-supplied values and worked solutions, never executable expressions.
type learnQuestionVariant struct {
	Prompt      string   `json:"prompt"`
	Answers     []string `json:"answers"`
	Explanation string   `json:"explanation,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
}

func (q learnQuestion) variant(i int) learnQuestion {
	if i > 0 && i <= len(q.Variants) {
		v := q.Variants[i-1]
		q.Prompt, q.Answers, q.Explanation, q.Tolerance = v.Prompt, v.Answers, v.Explanation, v.Tolerance
	}
	q.Variants = nil
	return q
}

func (q learnQuestion) manual() bool {
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet", "chart":
		return true
	}
	return false
}

func (q learnQuestion) valid() bool {
	if q.Diagram != "" && (q.Diagram != "flow" || q.Kind != "matching" || len(q.Left) > 12) {
		return false
	}
	if len(q.Variants) > 24 || len(q.Variants) > 0 && q.Kind != "numeric" || math.IsNaN(q.Tolerance) || math.IsInf(q.Tolerance, 0) {
		return false
	}
	for i := range q.Variants {
		if !q.variant(i + 1).valid() {
			return false
		}
	}
	if !learnText(q.Prompt, 8192) || len(q.Topic) > 250 || len(q.Explanation) > 8192 || len(q.Options) > 24 || len(q.Answers) == 0 || len(q.Answers) > 24 || len(q.Left) > 24 || q.Tolerance < 0 {
		return false
	}
	for _, a := range [][]string{q.Answers, q.Options, q.Left} {
		for _, s := range a {
			if !learnText(s, 2048) {
				return false
			}
		}
	}
	options := map[string]bool{}
	for _, s := range q.Options {
		if options[s] && q.Kind != "chart" {
			return false
		}
		options[s] = true
	}
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet":
		return len(q.Answers) == 1
	case "chart":
		if len(q.Answers) != 1 || len(q.Options) < 2 || len(q.Left) != len(q.Options) {
			return false
		}
		for _, v := range q.Options {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
				return false
			}
		}
		return true
	case "ordering":
		if len(q.Options) < 2 || len(q.Options) != len(q.Answers) {
			return false
		}
		for _, v := range q.Answers {
			if !options[v] {
				return false
			}
			delete(options, v)
		}
		return true
	case "fill":
		return true
	case "numeric":
		n, e := strconv.ParseFloat(q.Answers[0], 64)
		return e == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && len(q.Answers) == 1
	case "truefalse", "single", "multiple", "matching":
		if len(q.Options) < 2 {
			return false
		}
		if q.Kind == "truefalse" && !slices.Equal(q.Options, []string{"True", "False"}) {
			return false
		}
		if q.Kind == "matching" && (len(q.Left) < 2 || len(q.Left) != len(q.Answers)) {
			return false
		}
		if q.Kind != "matching" && q.Kind != "multiple" && len(q.Answers) != 1 {
			return false
		}
		seen := map[string]bool{}
		for _, s := range q.Answers {
			if !options[s] || q.Kind == "multiple" && seen[s] {
				return false
			}
			seen[s] = true
		}
		return true
	}
	return false
}
func (q learnQuestion) grade(answer []string) float64 {
	if len(answer) == 0 {
		return 0
	}
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet", "chart":
		return 0
	case "numeric":
		n, e := strconv.ParseFloat(strings.TrimSpace(answer[0]), 64)
		key, _ := strconv.ParseFloat(q.Answers[0], 64)
		if e == nil && len(answer) == 1 && math.Abs(n-key) <= q.Tolerance {
			return 1
		}
	case "fill":
		for _, v := range q.Answers {
			if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(answer[0])) {
				return 1
			}
		}
	case "matching", "ordering":
		hit := 0
		for i, a := range q.Answers {
			if i < len(answer) && answer[i] == a {
				hit++
			}
		}
		return float64(hit) / float64(len(q.Answers))
	case "multiple":
		hit := 0
		for i, v := range answer {
			if slices.Contains(answer[:i], v) {
				continue
			}
			if slices.Contains(q.Answers, v) {
				hit++
			} else {
				hit--
			}
		}
		return float64(max(0, hit)) / float64(len(q.Answers))
	default:
		if slices.Equal(answer, q.Answers) {
			return 1
		}
	}
	return 0
}

type learnResult struct {
	Score       float64  `json:"score"`
	Key         []string `json:"key"`
	Explanation string   `json:"explanation"`
	Self        bool     `json:"self"`
}
type learnAttempt struct {
	Credited  map[string]bool        `json:"credited,omitempty"`
	Hints     map[string]bool        `json:"hints,omitempty"`
	Variants  map[string]int         `json:"variants,omitempty"`
	Prompts   map[string]string      `json:"prompts,omitempty"`
	Seed      int64                  `json:"seed"`
	Revision  int                    `json:"revision"`
	Order     []string               `json:"order"`
	Start     int64                  `json:"start"`
	Deadline  int64                  `json:"deadline"`
	Submitted int64                  `json:"submitted"`
	Answers   map[string][]string    `json:"answers"`
	Results   map[string]learnResult `json:"results,omitempty"`
}

// Store prompt overrides with the private attempt so resuming on a different
// device always shows the question that will be marked. Never expose its key.
func (exam *learnAttempt) chooseVariants(bank map[string]learnQuestion, prior ...learnAttempt) {
	r := rand.New(rand.NewPCG(uint64(exam.Seed), 2))
	for _, id := range exam.Order {
		q := bank[id]
		if len(q.Variants) == 0 {
			continue
		}
		idx := r.IntN(len(q.Variants) + 1)
		if len(prior) > 0 && prior[0].Revision == exam.Revision && slices.Contains(prior[0].Order, id) && idx == prior[0].Variants[id] {
			idx = (idx + 1) % (len(q.Variants) + 1)
		}
		if idx == 0 {
			continue
		}
		if exam.Variants == nil {
			exam.Variants = map[string]int{}
			exam.Prompts = map[string]string{}
		}
		exam.Variants[id] = idx
		exam.Prompts[id] = q.variant(idx).Prompt
	}
}

func learnCurrent(a appRequest, id string, rev int) (fields, error) {
	x, e := a.personal("exam", id)
	if e != nil {
		return nil, e
	}
	var exam learnAttempt
	if x.Version != 0 {
		if e = json.Unmarshal(x.Data, &exam); e != nil {
			return nil, e
		}
		if exam.Revision != rev {
			exam = learnAttempt{}
		}
	}
	return fields{"version": x.Version, "data": exam, "now": time.Now().UnixMilli()}, nil
}
func learnExam(a appRequest, item appItem, c learnCourse, in learnInput) (any, error) {
	x, e := a.personal("exam", item.ID)
	if e != nil {
		return nil, e
	}
	if in.Version != x.Version {
		return nil, problem{409, "This exam changed on another screen. Reload before continuing."}
	}
	var exam learnAttempt
	if x.Version != 0 {
		if e = json.Unmarshal(x.Data, &exam); e != nil {
			return nil, e
		}
	}
	now := time.Now().UnixMilli()
	bank := map[string]learnQuestion{}
	for _, v := range c.Questions {
		bank[v.ID] = v
	}
	expired := exam.Deadline > 0 && now >= exam.Deadline
	var report learnPerformance
	adaptive := in.Difficulty == "adaptive" && in.Action == "start"
	if in.Action == "performance" || in.Action == "practiceMisses" || adaptive {
		if (!adaptive || in.CourseRevision != 0) && in.CourseRevision != c.Revision {
			return nil, problem{409, "The course changed. Reopen it to review your results."}
		}
		if exam.Revision == c.Revision && exam.Start > 0 && exam.Submitted == 0 {
			return nil, bad("Finish the current attempt first")
		}
		report, e = recentPerformance(a, item.ID, bank, exam, c.Revision)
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
			return nil, bad("Finish the current attempt first")
		}
		if in.Minutes < 0 || in.Minutes > 240 || in.Seed < 0 || in.Seed > 2147483647 || in.Limit < 0 || in.Limit > 100 {
			return nil, bad("Choose a valid time, seed and number of questions")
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
			tier := [...]string{"recall", "applied", "advanced"}[quizTier(q)]
			if !adaptive && in.Difficulty != "" && in.Difficulty != tier {
				continue
			}
			if in.Topic != "" && q.Topic != in.Topic {
				continue
			}
			if in.Action == "practiceMisses" && !report.missedIDs[q.ID] {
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
			return nil, bad("There are no matching questions")
		}
		if exam.Start > 0 {
			archived := exam
			archived.Credited = nil
			if _, e = a.save(appItem{Parent: item.ID, Kind: "attempt", Audience: "private"}, archived); e != nil {
				return nil, e
			}
		}
		r := rand.New(rand.NewPCG(uint64(in.Seed), 1))
		r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		if adaptive {
			adaptQuiz(order, bank, report)
		}
		count := in.Limit
		if count == 0 {
			count = 100
		}
		order = linkedQuestions(order, bank, count)
		if len(order) == 0 {
			return nil, bad("Choose a larger limit for this multi-part exercise")
		}
		previous := exam
		exam = learnAttempt{Credited: previous.Credited, Seed: in.Seed, Revision: c.Revision, Start: now, Order: order, Answers: map[string][]string{}}
		exam.chooseVariants(bank, previous)
		if in.Minutes > 0 {
			exam.Deadline = now + int64(in.Minutes)*60000
		}
	case "hint":
		if exam.Start == 0 || exam.Submitted != 0 || exam.Deadline != 0 || exam.Revision != c.Revision || !slices.Contains(exam.Order, in.Key) {
			return nil, bad("Hints are available during untimed practice only")
		}
		if exam.Hints == nil {
			exam.Hints = map[string]bool{}
		}
		exam.Hints[in.Key] = true
	case "answer", "submit":
		if exam.Start == 0 || exam.Submitted != 0 || exam.Revision != c.Revision {
			return nil, bad("Start a new attempt")
		}
		if !expired {
			for id, answer := range in.Answers {
				if !slices.Contains(exam.Order, id) || len(answer) > 24 {
					return nil, bad("Check the question number")
				}
				for _, v := range answer {
					if len(v) > 4096 {
						return nil, bad("Shorten the answer")
					}
				}
				exam.Answers[id] = answer
			}
		}
		if in.Action == "submit" || expired {
			exam.Submitted = now
			exam.Results = map[string]learnResult{}
			for _, id := range exam.Order {
				q := bank[id].variant(exam.Variants[id])
				exam.Results[id] = learnResult{Score: q.grade(exam.Answers[id]), Key: q.Answers, Explanation: q.Explanation, Self: q.manual()}
			}
		}
	case "mark":
		if exam.Submitted == 0 || exam.Revision != c.Revision {
			return nil, bad("Submit the exam first")
		}
		res, ok := exam.Results[in.Key]
		if !ok || !res.Self || in.Limit < 0 || in.Limit > 100 {
			return nil, bad("Choose a free response and a score from 0 to 100")
		}
		res.Score = float64(in.Limit) / 100
		res.Self = false
		exam.Results[in.Key] = res
	default:
		return nil, bad("Choose an exam action")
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
			if !ok || r.Self || bank[id].manual() || r.Score != 1 || exam.Hints[id] {
				continue
			}
			fresh = true
			credited[id] = true
		}
		exam.Credited = credited
	}
	x, e = a.save(x, exam)
	if e != nil {
		return nil, e
	}
	result := fields{"data": exam, "version": x.Version, "now": now}
	if fresh {
		for _, answers := range exam.Answers {
			if slices.ContainsFunc(answers, func(v string) bool { return strings.TrimSpace(v) != "" }) {
				reward, err := a.studyReward("quiz", item.ID, 1)
				if err != nil {
					return nil, err
				}
				if reward != nil {
					correct, demanding := 0, false
					for id, r := range exam.Results {
						q := bank[id]
						if !r.Self && !q.manual() && r.Score == 1 && !exam.Hints[id] {
							correct++
							demanding = demanding || quizTier(q) > 1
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
func assembleLearnExam(a appRequest, in learnInput) (any, error) {
	if !learnText(in.Name, 240) || len(in.Sources) < 2 || len(in.Sources) > 12 {
		return nil, bad("Name the bank and choose two to twelve courses")
	}
	ids := slices.Clone(in.Sources)
	slices.Sort(ids)
	if len(slices.Compact(ids)) != len(ids) {
		return nil, bad("Choose distinct sources")
	}
	c := learnCourse{Title: in.Name, Revision: 1, Lessons: []learnLesson{}, Cards: []learnCard{}, Questions: []learnQuestion{}}
	sources := []string{}
	fingerprint := in.Name
	for _, id := range ids {
		x, e := a.get(id, false)
		if e != nil || !x.Owned || x.Kind != "course" {
			return nil, missing
		}
		var h learnHeader
		if e = json.Unmarshal(x.Data, &h); e != nil {
			return nil, e
		}
		snapshot, e := learnVersion(a, h.Snapshot)
		if e != nil {
			return nil, e
		}
		if len(snapshot.Course.Questions) == 0 {
			return nil, bad("Select courses with question banks")
		}
		sources = append(sources, h.Title)
		fingerprint += "|" + h.Snapshot
		for _, q := range snapshot.Course.Questions {
			if q.After != "" {
				q.After = digest(id + "/" + q.After)[:32]
			}
			q.ID = digest(id + "/" + q.ID)[:32]
			q.Lesson = ""
			if q.Topic == "" && len(h.Title) < 150 {
				q.Topic = h.Title
			}
			c.Questions = append(c.Questions, q)
			if len(c.Questions) > 500 {
				return nil, bad("Choose smaller banks with up to 500 questions combined")
			}
		}
	}
	c.Summary = "Exam sources · " + strings.Join(sources, " · ")
	c.Package = "exam_" + digest(fingerprint)[:32]
	old, e := a.personal("course", c.Package)
	if e != nil {
		return nil, e
	}
	if old.Version > 0 {
		return fields{"id": old.ID}, nil
	}
	return learnImport(a, "save", learnInput{Course: &c})
}

// Place each selected question after its prerequisite chain. The package
// validator requires references to earlier items, so chains are acyclic.
func linkedQuestions(order []string, bank map[string]learnQuestion, limit int) []string {
	out := []string{}
	included := map[string]bool{}
	for _, key := range order {
		if len(out) >= limit {
			break
		}
		chain := []string{}
		for id := key; id != "" && !included[id]; id = bank[id].After {
			if len(chain) >= 100 || bank[id].ID == "" {
				return nil
			}
			chain = append(chain, id)
		}
		if len(out)+len(chain) > limit && (len(order) > 1 || len(out)+len(chain) > 100) {
			continue
		}
		slices.Reverse(chain)
		for _, id := range chain {
			included[id] = true
			out = append(out, id)
		}
	}
	return out
}
