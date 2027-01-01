package academy

import (
	"cmp"
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	systemmodel "lifeos/backend/system/model"
	"math"
	"slices"
	"strings"
	"time"
)

func setStudyGoal(a platform.AppRequest, id string, goal academymodel.StudyGoal, version int) (any, error) {
	item, err := a.Get(id, true)
	if err != nil {
		return nil, err
	}
	if item.Kind != "course" || !item.Owned || item.Audience != "private" {
		return nil, platform.Forbidden
	}
	if goal.Daily < 5 || goal.Daily > 240 {
		return nil, platform.Bad("Choose 5 to 240 study minutes per day")
	}
	if !goal.ValidRest() {
		return nil, platform.Bad("Choose up to six different rest days")
	}
	if goal.ExamDay != "" {
		_, zone := systemmodel.MemberLocalTime(a)
		day, err := time.ParseInLocation(time.DateOnly, goal.ExamDay, zone)
		if err != nil || day.Format(time.DateOnly) < time.Now().In(zone).Format(time.DateOnly) {
			return nil, platform.Bad("Choose an upcoming exam date")
		}
	}
	row, err := a.Personal("study-goal", id)
	if err != nil {
		return nil, err
	}
	if version != row.Version {
		return nil, platform.Problem{Code: 409, Text: "Your exam plan changed elsewhere. Refresh to continue."}
	}
	return a.Save(row, goal)
}

func StudyPlan(a platform.AppRequest, cursor string, cardOnly bool) (any, error) {
	_, zone := systemmodel.MemberLocalTime(a)
	now := time.Now().In(zone)
	today := now.Format(time.DateOnly)
	topics := map[string]*academymodel.Evidence{}
	plans := []platform.Fields{}
	courses, next, err := a.ItemPage([]string{"course"}, cursor, 12)
	if err != nil {
		return nil, err
	}
	parents := []string{}
	for _, item := range courses {
		if item.Owned && item.Audience == "private" {
			parents = append(parents, item.ID)
		}
	}
	records := map[string]platform.AppItem{}
	if len(parents) > 0 {
		rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.parent=ANY($3) AND i.kind IN ('exam','study-goal','progress','study-position')", a.App, a.ID, parents)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			row, e := a.ReadItem(rows)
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
		var h academymodel.LearnHeader
		if err = json.Unmarshal(item.Data, &h); err != nil {
			return nil, err
		}
		if h.Snapshot == "" || cardOnly && h.Cards == 0 {
			continue
		}
		progress := academymodel.LearnProgress{Limit: 40}
		plan := academymodel.StudyGoal{Daily: 25}
		var last academymodel.LearnAttempt
		var position academymodel.StudyCursor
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
		deck := academymodel.LearnDeck{}
		if h.Cards > 0 {
			deck, err = academymodel.LearnDecks(a, item.ID)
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
			snap, e := academymodel.LearnVersion(a, h.Snapshot)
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
			deck.HideDuplicates(course.Cards)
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
							return platform.Fields{"course": item.ID, "card": card.ID, "version": deck.Version, "revision": h.Revision, "day": today, "front": card.Front, "back": card.Back}, nil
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
						academymodel.EvidenceFor(topics, name, item.ID, academymodel.RecallEvidence(schedule))
					}
				}
			}
			if last.Revision == course.Revision && last.Submitted != 0 {
				for _, q := range course.Questions {
					if r, ok := last.Results[q.ID]; ok && !r.Self {
						academymodel.EvidenceFor(topics, q.Topic, item.ID, r.Score)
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
		projected, studyDays, resting := plan.Calendar(today, days, deadline)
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
		plans = append(plans, platform.Fields{"phase": phase, "rest": plan.Rest, "studyDays": studyDays, "resting": resting, "projected": projected, "id": item.ID, "focus": focus, "focusID": focusID, "subject": subject, "lastRead": lastRead, "completed": done, "total": h.Lessons, "cards": h.Cards, "questions": h.Questions, "title": h.Title, "action": title, "lesson": lessonID, "mode": nextMode, "dueCount": due, "reviews": reviews, "misses": misses, "dueLessons": revisions, "next": nextReview, "minutes": work, "days": days, "daily": plan.Daily, "examDay": plan.ExamDay, "deadline": deadline, "priority": priority, "courseVersion": item.Version, "version": records["study-goal/"+item.ID].Version})
	}
	data := []academymodel.TopicMemory{}
	for _, v := range topics {
		data = append(data, academymodel.TopicMemory{Name: v.Name, Confidence: int(math.Round(v.Points * 100 / float64(v.N))), Count: v.N, Courses: len(v.Courses)})
	}
	slices.SortFunc(data, func(a, b academymodel.TopicMemory) int {
		return cmp.Or(cmp.Compare(a.Confidence, b.Confidence), cmp.Compare(b.Courses, a.Courses), cmp.Compare(a.Name, b.Name))
	})
	slices.SortStableFunc(plans, func(x, y platform.Fields) int { return cmp.Compare(y["priority"].(int), x["priority"].(int)) })
	return platform.Fields{"courses": plans, "topics": data, "next": next, "today": today}, nil
}
