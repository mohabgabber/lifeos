package main

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
)

type studyGoal struct {
	Rest    []int  `json:"rest,omitempty"`
	ExamDay string `json:"examDay"`
	Daily   int    `json:"daily"`
}

func (g studyGoal) validRest() bool {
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
func (g studyGoal) calendar(today string, days, deadline int) (string, int, bool) {
	start, _ := time.Parse(time.DateOnly, today)
	if !g.validRest() {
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
func (a appRequest) setStudyGoal(id string, goal studyGoal, version int) (any, error) {
	item, err := a.get(id, true)
	if err != nil {
		return nil, err
	}
	if item.Kind != "course" || !item.Owned || item.Audience != "private" {
		return nil, forbidden
	}
	if goal.Daily < 5 || goal.Daily > 240 {
		return nil, bad("Choose 5 to 240 study minutes per day")
	}
	if !goal.validRest() {
		return nil, bad("Choose up to six different rest days")
	}
	if goal.ExamDay != "" {
		_, zone := memberLocalTime(a)
		day, err := time.ParseInLocation(time.DateOnly, goal.ExamDay, zone)
		if err != nil || day.Format(time.DateOnly) < time.Now().In(zone).Format(time.DateOnly) {
			return nil, bad("Choose an upcoming exam date")
		}
	}
	row, err := a.personal("study-goal", id)
	if err != nil {
		return nil, err
	}
	if version != row.Version {
		return nil, problem{409, "Your exam plan changed elsewhere. Refresh to continue."}
	}
	return a.save(row, goal)
}

func quizTier(q learnQuestion) int {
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
func recallEvidence(s learnSchedule) float64 {
	duration := math.Min(1, float64(s.Interval)/21)
	if s.Delayed == 0 {
		return duration * .5
	}
	recall := float64(s.Recalled) / float64(s.Delayed)
	difficulty := math.Max(0, s.Difficulty-5) / 5
	return math.Max(0, .6*recall+.4*duration-.1*difficulty-.05*float64(min(s.Lapses, 4)))
}

func preferredTier(score learnTotals) int {
	if score.Graded < 3 || score.Points/float64(score.Graded) < .55 {
		return 0
	}
	if score.Points/float64(score.Graded) < .82 {
		return 1
	}
	return 2
}
func adaptQuiz(order []string, bank map[string]learnQuestion, report learnPerformance) {
	topics := map[string]learnTotals{}
	for _, topic := range report.Topics {
		topics[topic.Name] = topic.learnTotals
	}
	rank := func(id string) int {
		q := bank[id]
		name := strings.TrimSpace(q.Topic)
		if name == "" {
			name = "General"
		}
		score := topics[name]
		gap := int(math.Abs(float64(quizTier(q) - preferredTier(score))))
		if report.missedIDs[id] {
			return gap
		}
		if score.Graded == 0 {
			return 5 + gap
		}
		return 4 + preferredTier(score)*3 + gap
	}
	// Preserve the seed's tie-breaking order. No prompt or key leaves the server.
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
}

type topicMemory struct {
	Name       string `json:"name"`
	Confidence int    `json:"confidence"`
	Count      int    `json:"count"`
	Courses    int    `json:"courses"`
}
type evidence struct {
	name    string
	courses map[string]bool
	points  float64
	n       int
}

func evidenceFor(topics map[string]*evidence, label, course string, point float64) {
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
		t = &evidence{name: name, courses: map[string]bool{}}
		topics[key] = t
	}
	t.courses[course] = true
	t.points += max(0, min(point, 1))
	t.n++
}

func (a appRequest) studyPlan(cursor string, cardOnly bool) (any, error) {
	_, zone := memberLocalTime(a)
	now := time.Now().In(zone)
	today := now.Format(time.DateOnly)
	topics := map[string]*evidence{}
	plans := []fields{}
	courses, next, err := a.itemPage([]string{"course"}, cursor, 12)
	if err != nil {
		return nil, err
	}
	parents := []string{}
	for _, item := range courses {
		if item.Owned && item.Audience == "private" {
			parents = append(parents, item.ID)
		}
	}
	records := map[string]appItem{}
	if len(parents) > 0 {
		rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.parent=ANY($3) AND i.kind IN ('exam','study-goal','progress','study-position')", a.App, a.ID, parents)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			row, e := a.readItem(rows)
			if e != nil {
				rows.Close()
				return nil, e
			}
			records[row.Kind+"/"+row.Parent] = row
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	for _, item := range courses {
		if !item.Owned || item.Audience != "private" {
			continue
		}
		var h learnHeader
		if err = json.Unmarshal(item.Data, &h); err != nil {
			return nil, err
		}
		if h.Snapshot == "" || cardOnly && h.Cards == 0 {
			continue
		}
		progress := learnProgress{Limit: 40}
		plan := studyGoal{Daily: 25}
		var last learnAttempt
		var position studyCursor
		focus, focusID, subject := "", "", ""
		lastRead := int64(0)
		if pos := records["study-position/"+item.ID]; pos.Version > 0 {
			lastRead = pos.Changed.UnixMilli()
		}
		for kind, target := range map[string]any{"exam": &last, "study-goal": &plan, "progress": &progress, "study-position": &position} {
			row := records[kind+"/"+item.ID]
			if row.Version > 0 {
				if e := json.Unmarshal(row.Data, target); e != nil {
					return nil, e
				}
			}
		}
		// Unstarted courses only need their header. Large course contents stay
		// on the server, and reading this view never updates review state.
		deck := learnDeck{}
		if h.Cards > 0 {
			deck, err = learnDecks(a, item.ID)
			if err != nil {
				return nil, err
			}
		}
		done, due, mature, misses, attempted := 0, h.Cards, 0, 0, 0
		lesson, lessonID := "", ""
		var dueRevision int64
		nextReview := ""
		recallLoad := h.Cards
		if h.InitialDue != nil {
			due = *h.InitialDue
		}
		if len(plans) == 0 || position.Lesson != "" || cardOnly || h.InitialDue == nil && h.Cards > 0 && h.Lessons > 0 || len(deck.Cards) > 0 || len(progress.Done) > 0 || len(progress.Remind) > 0 || last.Submitted != 0 {
			snap, e := learnVersion(a, h.Snapshot)
			if e != nil {
				return nil, e
			}
			course := snap.Course
			for _, l := range course.Lessons {
				if (focusID == "" || l.ID == position.Lesson || focusID != position.Lesson && progress.Done[focusID] && !progress.Done[l.ID]) && !slices.ContainsFunc(l.Requires, func(id string) bool { return !progress.Done[id] }) {
					focusID, focus, subject = l.ID, l.Title, l.Section
				}
				if progress.Done[l.ID] {
					done++
				}
				if lesson == "" && !progress.Done[l.ID] && !slices.ContainsFunc(l.Requires, func(id string) bool { return !progress.Done[id] }) {
					lesson = l.Title
					lessonID = l.ID
				}
			}
			due = 0
			recallLoad = 0
			deck.hideDuplicates(course.Cards)
			for _, card := range course.Cards {
				if deck.Hidden[card.ID] {
					continue
				}
				ids := []string{card.ID}
				if card.Reverse {
					ids = append(ids, card.ID+":reverse")
				}
				for _, id := range ids {
					schedule, seen := deck.Cards[id]
					if schedule.Suspended {
						continue
					}
					recallLoad++
					if !seen && card.Lesson != "" && !progress.Done[card.Lesson] {
						continue
					}
					if schedule.Due <= today {
						due++
						if cardOnly && deck.Days[today] < progress.Limit && (card.Lesson == "" || progress.Done[card.Lesson]) && id == card.ID && card.Front != "" && card.Back != "" && !strings.Contains(card.Front, "{{") && card.Image == "" && card.Audio == "" {
							return fields{"course": item.ID, "card": card.ID, "version": deck.Version, "revision": h.Revision, "day": today, "front": card.Front, "back": card.Back}, nil
						}
					} else if nextReview == "" || schedule.Due < nextReview {
						nextReview = schedule.Due
					}
					if seen {
						name := card.Topic
						if name == "" {
							name = card.Deck
						}
						if schedule.Interval >= 21 {
							mature++
						}
						evidenceFor(topics, name, item.ID, recallEvidence(schedule))
					}
				}
			}
			if last.Revision == course.Revision && last.Submitted != 0 {
				for _, q := range course.Questions {
					if r, ok := last.Results[q.ID]; ok && !r.Self {
						evidenceFor(topics, q.Topic, item.ID, r.Score)
						attempted++
						if r.Score < 1 {
							misses++
						}
					}
				}
			}
		}
		if cardOnly {
			continue
		}
		revisions := 0
		for step, at := range progress.Remind {
			if at <= 0 {
				continue
			}
			day := time.UnixMilli(at).In(zone).Format(time.DateOnly)
			if day <= today {
				revisions++
				if dueRevision == 0 || at < dueRevision {
					lessonID = step
					dueRevision = at
				}
			} else if nextReview == "" || day < nextReview {
				nextReview = day
			}
		}
		work := max(0, h.Lessons-done)*12 + (recallLoad-mature)*2 + max(0, h.Questions-attempted+misses)*2 + revisions*5
		days := (work + plan.Daily - 1) / max(1, plan.Daily)
		deadline := -1
		if day, e := time.Parse(time.DateOnly, plan.ExamDay); e == nil {
			d, _ := time.Parse(time.DateOnly, today)
			deadline = int(day.Sub(d).Hours() / 24)
		}
		projected, studyDays, resting := plan.calendar(today, days, deadline)
		phase := "Foundation · read and retrieve"
		switch {
		case deadline >= 0 && deadline <= 7 && h.Questions > 0:
			phase = "Exam readiness · timed mock and correction"
		case misses > 0 || revisions > 0 || due > 0 && done > 0:
			phase = "Reinforcement · revisit weak areas"
		case done > 0 && done*2 >= h.Lessons:
			phase = "Application · practice a case"
		}
		available := max(0, progress.Limit-deck.Days[today])
		reviews := min(due, available)
		nextMode := "Courses"
		title := lesson
		if revisions > 0 {
			title = "Revise a scheduled lesson"
		} else if reviews > 0 {
			title = "Review due cards"
			nextMode = "Flashcards"
		} else if misses > 0 || done >= h.Lessons && h.Questions > 0 {
			title = "Practice adaptive questions"
			nextMode = "Assessment"
		} else if title == "" && h.Lessons > done {
			title = "Continue your lessons"
		} else if title == "" {
			title = "Revisit your progress"
		}
		priority := revisions*8 + min(reviews, 20) + misses*3
		if deadline >= 0 && studyDays <= max(7, days) {
			priority += 50
		}
		if resting {
			priority = -2
		} else if work == 0 {
			priority = -1
		}
		plans = append(plans, fields{"phase": phase, "rest": plan.Rest, "studyDays": studyDays, "resting": resting, "projected": projected, "id": item.ID, "focus": focus, "focusID": focusID, "subject": subject, "lastRead": lastRead, "completed": done, "total": h.Lessons, "cards": h.Cards, "questions": h.Questions, "title": h.Title, "action": title, "lesson": lessonID, "mode": nextMode, "dueCount": due, "reviews": reviews, "misses": misses, "dueLessons": revisions, "next": nextReview, "minutes": work, "days": days, "daily": plan.Daily, "examDay": plan.ExamDay, "deadline": deadline, "priority": priority, "courseVersion": item.Version, "version": records["study-goal/"+item.ID].Version})
	}
	data := []topicMemory{}
	for _, v := range topics {
		data = append(data, topicMemory{v.name, int(math.Round(v.points * 100 / float64(v.n))), v.n, len(v.courses)})
	}
	slices.SortFunc(data, func(a, b topicMemory) int {
		return cmp.Or(cmp.Compare(a.Confidence, b.Confidence), cmp.Compare(b.Courses, a.Courses), cmp.Compare(a.Name, b.Name))
	})
	slices.SortStableFunc(plans, func(x, y fields) int { return cmp.Compare(y["priority"].(int), x["priority"].(int)) })
	return fields{"courses": plans, "topics": data, "next": next, "today": today}, nil
}
