package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
)

// Optional, non-executable practice contract. The worked solution is public
// instructional material. The server never derives a graded exam key from it.
type LearnActivity struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Concept    string `json:"concept"`
	Anchor     string `json:"anchor"`
	Objective  string `json:"objective"`
	Prediction string `json:"prediction"`
	Worked     string `json:"worked"`
	Hint       string `json:"hint"`
	Retry      string `json:"retry"`
	Solution   string `json:"solution"`
	Model      string `json:"model"`
}

func (x LearnActivity) Valid(text string) bool {
	if x.Version != 1 || !LearnID.MatchString(x.ID) || !LearnID.MatchString(x.Concept) || !LearnText(x.Anchor, 240) || !strings.Contains(text, x.Anchor) || !slices.Contains([]string{"", "compounding", "conditional", "cash-flow", "binomial", "sampling", "regression"}, x.Model) {
		return false
	}
	for _, v := range []string{x.Objective, x.Prediction, x.Worked, x.Hint, x.Retry, x.Solution} {
		if !LearnText(v, 4096) {
			return false
		}
	}
	return true
}

type StudyEvidence struct {
	Hints    int    `json:"hints"`
	Advanced int    `json:"advanced"`
	Graded   int    `json:"graded"`
	Applied  int    `json:"applied"`
	Correct  int    `json:"correct"`
	Delayed  int    `json:"delayed"`
	Recalled int    `json:"recalled"`
	Lapses   int    `json:"lapses"`
	Stage    string `json:"stage"`
}

func (e StudyEvidence) RecallStage(done bool) string {
	if e.Graded == 0 && e.Delayed == 0 && !done {
		return "Unseen"
	}
	if e.Correct == 0 {
		return "Discovered"
	}
	if e.Applied == 0 {
		return "Understood"
	}
	if e.Recalled < 1 || e.Recalled*4 < e.Delayed*3 {
		return "Practiced"
	}
	if e.Applied >= 2 && e.Recalled >= 3 && e.Correct*5 >= e.Graded*4 && e.Recalled > e.Lapses {
		return "Mastered"
	}
	return "Retained"
}

type studyMistake struct {
	Source      string `json:"source"`
	ID          string `json:"id"`
	Lesson      string `json:"lesson"`
	Topic       string `json:"topic"`
	Prompt      string `json:"prompt"`
	Answer      string `json:"answer"`
	Explanation string `json:"explanation"`
	Errors      int    `json:"errors"`
	Later       int    `json:"later"`
	At          int64  `json:"at"`
}

func AcademyEvidence(a platform.AppRequest, item platform.AppItem, c LearnCourse, page ...int) (any, error) {
	position, e := a.PersonalSnapshot("progress", item.ID)
	if e != nil {
		return nil, e
	}
	var progress LearnProgress
	if position.Version > 0 {
		if e = json.Unmarshal(position.Data, &progress); e != nil {
			return nil, e
		}
	}
	events, e := LearnEvents(a, item.ID)
	if e != nil {
		return nil, e
	}
	deck, e := ReplayReviews(events, progress.Retention)
	if e != nil {
		return nil, e
	}
	evidence := map[string]*StudyEvidence{}
	misses := map[string]*studyMistake{}
	for _, l := range c.Lessons {
		evidence[l.ID] = &StudyEvidence{}
	}
	cards := map[string]LearnCard{}
	for _, v := range c.Cards {
		cards[v.ID] = v
		if v.Reverse {
			cards[v.ID+":reverse"] = v
		}
	}
	for id, v := range cards {
		s := deck.Cards[id]
		if f := evidence[v.Lesson]; f != nil {
			f.Delayed += s.Delayed
			f.Recalled += s.Recalled
			f.Lapses += s.Lapses
		}
	}
	omitted := map[string]bool{}
	for _, v := range events {
		if v.Undo != "" {
			omitted[v.Undo] = true
		}
	}
	type reviewMonth struct {
		Month   string `json:"month"`
		Correct int    `json:"correct"`
		Total   int    `json:"total"`
	}
	months := map[string]*reviewMonth{}
	var monthOrder []string
	priorDay := map[string]string{}
	delayedRun, bestRun := map[string]int{}, map[string]int{}
	corrections := map[string]bool{}
	for _, v := range events {
		card, ok := cards[v.Card]
		if v.Grade == "Resume" && !omitted[v.ID] {
			delete(priorDay, v.Card)
		}
		if !ok || omitted[v.ID] || v.Undo != "" || v.Grade == "Resume" {
			continue
		}
		if previous := priorDay[v.Card]; previous != "" && v.Day > previous && len(v.Day) >= 7 {
			key := v.Day[:7]
			if months[key] == nil {
				months[key] = &reviewMonth{Month: key}
				monthOrder = append(monthOrder, key)
			}
			months[key].Total++
			if v.Grade != "Again" {
				months[key].Correct++
				delayedRun[card.Lesson]++
				bestRun[card.Lesson] = max(bestRun[card.Lesson], delayedRun[card.Lesson])
			} else {
				delayedRun[card.Lesson] = 0
			}
		}
		if v.Day > priorDay[v.Card] {
			priorDay[v.Card] = v.Day
		}
		key := "card/" + v.Card
		if v.Grade == "Again" {
			front, back := card.Front, card.Back
			if strings.HasSuffix(v.Card, ":reverse") {
				front, back = back, front
			}
			n := 1
			if prev := misses[key]; prev != nil {
				n += prev.Errors
			}
			misses[key] = &studyMistake{"card", v.Card, card.Lesson, card.Topic, front, v.Response, back, n, 0, v.At}
		} else if prev := misses[key]; prev != nil && v.At > prev.At {
			prev.Later++
			corrections[key] = true
		}
	}
	var header LearnHeader
	if e = json.Unmarshal(item.Data, &header); e != nil {
		return nil, e
	}
	firstRevision := c.Revision
	if header.EvidenceFrom > 0 {
		firstRevision = header.EvidenceFrom
	}
	bank := map[string]LearnQuestion{}
	for _, q := range c.Questions {
		bank[q.ID] = q
	}
	// Only the revision that owns a submitted attempt may interpret its keys.
	// Refuse the entire report during a live assessment.
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.parent=$3 AND i.kind IN ('attempt','exam') ORDER BY CASE WHEN i.kind='exam' THEN 0 ELSE 1 END,i.created DESC,i.id DESC", a.App, a.ID, item.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	success := map[string]int{}
	applied, numeric, formula := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for rows.Next() {
		row, err := a.ReadItem(rows)
		if err != nil {
			return nil, err
		}
		var exam LearnAttempt
		if err = json.Unmarshal(row.Data, &exam); err != nil {
			return nil, err
		}
		if exam.Revision < firstRevision || exam.Revision > c.Revision {
			continue
		}
		if exam.Start > 0 && exam.Submitted == 0 {
			return nil, platform.Bad("Submit your current assessment before reviewing evidence")
		}
		if exam.Submitted == 0 {
			continue
		}
		for id, result := range exam.Results {
			q, ok := bank[id]
			if !ok || result.Self || q.Manual() {
				continue
			}
			q = q.Variant(exam.Variants[id])
			f := evidence[q.Lesson]
			if f != nil {
				f.Graded++
				if exam.Hints[id] {
					f.Hints++
				}
				if QuizTier(q) == 2 {
					f.Advanced++
				}
			}
			if result.Score == 1 {
				if exam.Hints[id] {
					continue
				}
				if q.Kind == "numeric" {
					numeric[id] = true
				}
				if q.Kind == "fill" {
					formula[id] = true
				}
				if f != nil {
					f.Correct++
					if QuizTier(q) > 0 && !applied[id] {
						f.Applied++
						applied[id] = true
					}
				}
				success[id]++
				continue
			}
			key := "exam/" + id
			if success[id] > 0 {
				corrections[key] = true
			}
			if prev := misses[key]; prev != nil {
				prev.Errors++
				continue
			}
			answer := strings.Join(exam.Answers[id], " · ")
			misses[key] = &studyMistake{"exam", id, q.Lesson, q.Topic, q.Prompt, answer, strings.Join(result.Key, " · ") + "\n" + result.Explanation, 1, success[id], exam.Submitted}
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	for id, v := range evidence {
		v.Stage = v.RecallStage(progress.Done[id])
	}
	list := make([]*studyMistake, 0, len(misses))
	for _, v := range misses {
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b *studyMistake) int {
		if a.At > b.At {
			return -1
		}
		if a.At < b.At {
			return 1
		}
		if a.Source != b.Source {
			return strings.Compare(a.Source, b.Source)
		}
		return strings.Compare(a.ID, b.ID)
	})
	corrected, retained, masters := len(corrections), 0, 0
	for id, f := range evidence {
		if f.Stage == "Mastered" {
			masters++
		}
		if bestRun[id] >= 5 {
			retained++
		}
	}
	badges := []platform.Fields{
		{"title": "The Quant", "criterion": "Solve two distinct numerical questions", "count": len(numeric), "target": 2},
		{"title": "Perfect Recall", "criterion": "Recall five consecutive delayed reviews in one lesson", "count": retained, "target": 1},
		{"title": "Comeback", "criterion": "Correct a previous error in a later attempt", "count": corrected, "target": 1},
		{"title": "Analyst", "criterion": "Apply three distinct objective questions correctly", "count": len(applied), "target": 3},
		{"title": "Mathematician", "criterion": "Solve five distinct numerical or completion questions", "count": len(numeric) + len(formula), "target": 5},
	}
	slices.Sort(monthOrder)
	history := []*reviewMonth{}
	for _, m := range monthOrder[max(0, len(monthOrder)-12):] {
		history = append(history, months[m])
	}
	offset := 0
	if len(page) > 0 {
		offset = min(max(page[0], 0), len(list))
	}
	return platform.Fields{"offset": offset, "retention": history, "badges": badges, "mastered": masters, "lessons": evidence, "mistakes": list[offset:min(len(list), offset+100)], "count": len(list)}, nil
}
