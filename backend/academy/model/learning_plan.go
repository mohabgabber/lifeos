package model

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
)

type StudyGoal struct {
	Rest    []int  `json:"rest,omitempty"`
	ExamDay string `json:"examDay"`
	Daily   int    `json:"daily"`
}

func (g StudyGoal) ValidRest() bool {
	if len(g.Rest) > 6 {
		return false
	}
	for i, d := range g.Rest {
		if d < 1 || d > 7 || slices.Contains(g.Rest[:i], d) {
			return false
		}
	}
	return true
}

func (g StudyGoal) Calendar(today string, days, deadline int) (string, int, bool) {
	start, _ := time.Parse(time.DateOnly, today)
	if !g.ValidRest() {
		g.Rest = nil
	}
	active := func(offset int) bool { return !slices.Contains(g.Rest, (int(start.Weekday())+6+offset)%7+1) }
	weekly := 7 - len(g.Rest)
	available := max(deadline, 0) / 7 * weekly
	for t := 0; t < deadline%7; t++ {
		if active(t) {
			available++
		}
	}
	if days <= 0 {
		return today, available, !active(0)
	}
	weeks := (days - 1) / weekly
	left := days - weeks*weekly
	for t := 0; t < 7; t++ {
		if active(t) {
			left--
			if left == 0 {
				return start.AddDate(0, 0, weeks*7+t).Format(time.DateOnly), available, !active(0)
			}
		}
	}
	return "", available, !active(0)
}

func QuizTier(q LearnQuestion) int {
	switch q.Kind {
	case "single", "truefalse":
		return 0
	case "numeric", "free", "matching", "ordering", "chart", "case", "python", "spreadsheet", "reasoning":
		return 2
	}
	return 1
}

// A same-day success is encouraging but is not evidence of long-term recall.
// Blend demonstrated recall on later days with stability, difficulty and lapses.
func RecallEvidence(s LearnSchedule) float64 {
	duration := math.Min(1, float64(s.Interval)/21)
	if s.Delayed == 0 {
		return duration * .5
	}
	recall := float64(s.Recalled) / float64(s.Delayed)
	difficulty := math.Max(0, s.Difficulty-5) / 5
	return math.Max(0, .6*recall+.4*duration-.1*difficulty-.05*float64(min(s.Lapses, 4)))
}

func PreferredTier(score LearnTotals) int {
	if score.Graded < 3 || score.Points/float64(score.Graded) < .55 {
		return 0
	}
	if score.Points/float64(score.Graded) < .82 {
		return 1
	}
	return 2
}

func AdaptQuiz(order []string, bank map[string]LearnQuestion, report LearnPerformance) {
	topics := map[string]LearnTotals{}
	for _, topic := range report.Topics {
		topics[topic.Name] = topic.LearnTotals
	}
	rank := func(id string) int {
		q := bank[id]
		name := strings.TrimSpace(q.Topic)
		if name == "" {
			name = "General"
		}
		score := topics[name]
		gap := int(math.Abs(float64(QuizTier(q) - PreferredTier(score))))
		if report.MissedIDs[id] {
			return gap
		}
		if score.Graded == 0 {
			return 5 + gap
		}
		return 4 + PreferredTier(score)*3 + gap
	}
	// Preserve the seed's tie-breaking order. No prompt or key leaves the server.
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
}

type TopicMemory struct {
	Name       string `json:"name"`
	Confidence int    `json:"confidence"`
	Count      int    `json:"count"`
	Courses    int    `json:"courses"`
}

type Evidence struct {
	Name    string          `json:"-"`
	Courses map[string]bool `json:"-"`
	Points  float64         `json:"-"`
	N       int             `json:"-"`
}

func EvidenceFor(topics map[string]*Evidence, label, course string, point float64) {
	name := strings.Join(strings.Fields(label), " ")
	if name == "" {
		name = "General"
	}
	key := strings.ToLower(name)
	if key == "general" {
		key += "/" + course
	}
	t := topics[key]
	if t == nil {
		t = &Evidence{Name: name, Courses: map[string]bool{}}
		topics[key] = t
	}
	t.Courses[course] = true
	t.Points += max(0, min(point, 1))
	t.N++
}
