package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

var projectRepeats = []string{"Never", "Daily", "Weekly", "Monthly", "Selected weekdays", "Last working day", "Working days", "After completion"}

func (t projectTask) deadlineLabel() string {
	if t.DueTime == "" {
		return t.Due
	}
	return t.Due + " " + t.DueTime + " " + t.DueZone
}
func (t projectTask) deadline() (time.Time, bool) {
	if t.DueTime == "" || t.DueZone == "" {
		return time.Time{}, false
	}
	loc, e := time.LoadLocation(t.DueZone)
	if e != nil {
		return time.Time{}, false
	}
	raw := t.Due + " " + t.DueTime
	due, e := time.ParseInLocation("2006-01-02 15:04", raw, loc)
	return due, e == nil && due.Format("2006-01-02 15:04") == raw
}
func (t projectTask) validSchedule() bool {
	if !slices.Contains(projectRepeats, t.Repeat) || len(t.DueZone) > 100 || len(t.Holidays) > 4096 || len(t.Weekdays) > 7 || len(t.WorkWeek) > 7 || t.Interval < 0 || t.Interval > 3650 || t.Repeat == "After completion" && t.Interval < 1 {
		return false
	}
	if t.DueTime != "" {
		if _, valid := t.deadline(); !valid {
			return false
		}
	}
	if t.DueZone != "" {
		if _, err := time.LoadLocation(t.DueZone); err != nil || t.DueZone == "Local" {
			return false
		}
	}
	if t.Repeat == "Selected weekdays" && t.Weekdays == "" {
		return false
	}
	for _, d := range t.Weekdays + t.WorkWeek {
		if d < '1' || d > '7' {
			return false
		}
	}
	for _, s := range strings.Fields(strings.ReplaceAll(t.Holidays, ",", " ")) {
		if !planDate(s) {
			return false
		}
	}
	return true
}
func (t projectTask) nextDate(completed time.Time) (string, error) {
	if !t.validSchedule() || t.Repeat == "Never" {
		return "", bad("Check the recurring schedule")
	}
	loc := time.UTC
	if t.DueZone != "" {
		loc, _ = time.LoadLocation(t.DueZone)
	}
	local := completed.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc)
	due := today
	if t.Due != "" {
		parsed, e := time.ParseInLocation(time.DateOnly, t.Due, loc)
		if e != nil {
			return "", bad("Choose a valid date")
		}
		due = parsed.Add(12 * time.Hour)
	}
	weekdays := t.WorkWeek
	if weekdays == "" {
		weekdays = "12345"
	}
	holidays := strings.Fields(strings.ReplaceAll(t.Holidays, ",", " "))
	allowed := func(at time.Time, days string) bool {
		return strings.Contains(days, strconv.Itoa(1+(int(at.Weekday())+6)%7)) && !slices.Contains(holidays, at.Format(time.DateOnly))
	}
	next := due
	switch t.Repeat {
	case "After completion":
		next = today.AddDate(0, 0, t.Interval)
	case "Daily", "Weekly":
		step := 1
		if t.Repeat == "Weekly" {
			step = 7
		}
		if due.Before(today) {
			days := int(today.Sub(due).Hours() / 24)
			next = due.AddDate(0, 0, days/step*step)
		}
		for !next.After(due) || !next.After(today) {
			next = next.AddDate(0, 0, step)
		}
	case "Working days", "Selected weekdays":
		if t.Repeat == "Selected weekdays" {
			weekdays = t.Weekdays
		}
		if next.Before(today) {
			next = today
		}
		for i := 0; i < 3000; i++ {
			next = next.AddDate(0, 0, 1)
			if allowed(next, weekdays) {
				break
			}
		}
		if !allowed(next, weekdays) {
			return "", bad("No working day available")
		}
	case "Monthly", "Last working day":
		base := due
		if today.After(base) {
			base = today
		}
		first := time.Date(base.Year(), base.Month(), 1, 12, 0, 0, 0, loc)
		for i := 0; i <= 120; i++ {
			last := first.AddDate(0, i+1, -1)
			if t.Repeat == "Monthly" {
				n := t.AnchorDay
				if n < 1 || n > 31 {
					n = due.Day()
				}
				next = time.Date(last.Year(), last.Month(), min(last.Day(), n), 12, 0, 0, 0, loc)
			} else {
				next = last
				for next.Month() == last.Month() && !allowed(next, weekdays) {
					next = next.AddDate(0, 0, -1)
				}
				if next.Month() != last.Month() {
					continue
				}
			}
			if next.After(due) && next.After(today) {
				break
			}
		}
	}
	result := next.Format(time.DateOnly)
	if !planDate(result) || !next.After(today) {
		return "", bad("Review the next occurrence")
	}
	return result, nil
}
func projectOccurrenceHash(t projectTask) string {
	// A designated reviewer is temporarily removed during an approval.
	t.Reviewer = ""
	raw, _ := json.Marshal(t)
	return digest(string(raw))
}

// A template carries assignments, never permissions or approval decisions.
// A missing Links record denotes a pre-2.6.1 template, which inherits them.
type projectScheduleLinks struct {
	Assignee, Reviewer, Dependency, Parent, Link, Branch, Commit, Kind string
}
type projectSchedule struct {
	Title, Description, Checklist, Category, Priority           string
	Due, DueTime, DueZone, Weekdays, WorkWeek, Holidays, Repeat string
	Minutes, Interval, AnchorDay                                int
	Links                                                       *projectScheduleLinks `json:",omitempty"`
}

func (t projectTask) schedule() *projectSchedule {
	return &projectSchedule{t.Title, t.Description, t.Checklist, t.Category, t.Priority, t.Due, t.DueTime, t.DueZone, t.Weekdays, t.WorkWeek, t.Holidays, t.Repeat, t.Minutes, t.Interval, t.AnchorDay,
		&projectScheduleLinks{t.Assignee, t.Reviewer, t.Dependency, t.Parent, t.Link, t.Branch, t.Commit, t.Kind}}
}
func (t projectTask) nextTemplate() projectTask {
	if v := t.Future; v != nil {
		t.Title, t.Description, t.Checklist, t.Category, t.Priority = v.Title, v.Description, v.Checklist, v.Category, v.Priority
		t.Due, t.DueTime, t.DueZone, t.Weekdays, t.WorkWeek, t.Holidays, t.Repeat = v.Due, v.DueTime, v.DueZone, v.Weekdays, v.WorkWeek, v.Holidays, v.Repeat
		t.Minutes, t.Interval, t.AnchorDay = v.Minutes, v.Interval, v.AnchorDay
		if l := v.Links; l != nil {
			t.Assignee, t.Reviewer, t.Dependency, t.Parent = l.Assignee, l.Reviewer, l.Dependency, l.Parent
			t.Link, t.Branch, t.Commit, t.Kind = l.Link, l.Branch, l.Commit, l.Kind
		}
		t.Future = nil
	}
	return t
}
func (p *projectData) placeCard(id, before string) error {
	i := slices.IndexFunc(p.Tasks, func(x projectTask) bool { return x.ID == id })
	if i < 0 {
		return missing
	}
	if before == id {
		return nil
	}
	item := p.Tasks[i]
	j := len(p.Tasks)
	if before != "" {
		j = slices.IndexFunc(p.Tasks, func(x projectTask) bool { return x.ID == before && x.Stage == item.Stage })
		if j < 0 {
			return planConflict
		}
	}
	if i < j {
		j--
	}
	p.Tasks = slices.Delete(p.Tasks, i, i+1)
	p.Tasks = slices.Insert(p.Tasks, j, item)
	return nil
}
func (p *projectData) repeatTask(t *projectTask, completed time.Time) error {
	more := t.nextTemplate()
	if more.Repeat == "Never" {
		return nil
	}
	if t.Series == "" {
		t.Series = t.ID
	}
	if more.AnchorDay == 0 {
		if d, e := time.Parse(time.DateOnly, more.Due); e == nil {
			more.AnchorDay = d.Day()
		}
	}
	date, e := more.nextDate(completed)
	if e != nil {
		return e
	}
	successor := digest("series/" + t.Series + "/" + date)
	if p.task(successor) != nil {
		return planConflict
	}
	more.Series = t.Series
	more.ID = successor
	more.Stage = "Ready"
	more.Completed, more.Start, more.Ref = "", "", ""
	more.Logged, more.Postponed = 0, 0
	more.Checklist = strings.ReplaceAll(more.Checklist, "[x]", "[ ]")
	more.Due = date
	more.Successor, more.SuccessorHash, more.Repeated = "", "", ""
	t.Successor, t.SuccessorHash = more.ID, projectOccurrenceHash(more)
	t.Repeated, t.Repeat = t.Repeat, "Never"
	p.Tasks = append(p.Tasks, more)
	return nil
}
func (p *projectData) undoRepeat(t *projectTask) error {
	if t.Successor == "" {
		return nil
	}
	i := slices.IndexFunc(p.Tasks, func(v projectTask) bool { return v.ID == t.Successor })
	if i < 0 || projectOccurrenceHash(p.Tasks[i]) != t.SuccessorHash {
		return bad("The next occurrence changed. Review it before reopening this task.")
	}
	for _, v := range p.Tasks {
		if v.Parent == t.Successor || v.Dependency == t.Successor || v.Future != nil && v.Future.Links != nil && (v.Future.Links.Parent == t.Successor || v.Future.Links.Dependency == t.Successor) {
			return bad("The next occurrence has linked tasks")
		}
	}
	for _, v := range p.Attachments {
		if v.Task == t.Successor {
			return bad("The next occurrence has attachments")
		}
	}
	for _, v := range p.Focus {
		if v.Task == t.Successor {
			return bad("The next occurrence has a linked session")
		}
	}
	for _, v := range p.Log {
		if v.Task == t.Successor {
			return bad("The next occurrence has activity")
		}
	}
	t.Repeat = t.Repeated
	t.Repeated, t.Successor, t.SuccessorHash = "", "", ""
	p.Tasks = slices.Delete(p.Tasks, i, i+1)
	return nil
}
func (t *projectTask) setDeadline(v planValues) {
	if t.Due != v["due"] {
		t.AnchorDay = 0
	}
	t.Due = v["due"]
	t.DueTime = v["dueTime"]
	t.DueZone = v["dueZone"]
	if t.Due == "" {
		t.DueTime = ""
	}
}
func projectToday(page *planPage, projects []projectRecord, me string, people planValues, now time.Time) {
	type pick struct {
		rank              int
		due, title, group string
		card              planCard
	}
	var all []pick
	today := now.Format(time.DateOnly)
	upcoming := now.AddDate(0, 0, 7).Format(time.DateOnly)
	done, planned := 0, 0
	for _, p := range projects {
		if p.Status != "Active" {
			continue
		}
		unlock := map[string]int{}
		for _, t := range p.Tasks {
			if t.Stage != "Done" && t.Dependency != "" {
				unlock[t.Dependency]++
			}
		}
		for _, t := range p.Tasks {
			if !t.work() || !(t.Assignee == me || t.Assignee == "" && p.x.Owned) {
				continue
			}
			date := t.Due
			if at, ok := t.deadline(); ok {
				date = at.In(now.Location()).Format(time.DateOnly)
			}
			group := ""
			score := 0
			switch {
			case t.Stage == "Done":
				if t.Completed != today {
					continue
				}
				done++
				planned++
				group = "Completed today"
			case t.Start != "" && t.Start > today || p.blocked(t) || t.Stage == "Review" && t.Reviewer != "" && t.Reviewer != me:
				continue
			case date == today:
				score = 70
				group = "Due today"
				planned++
			case date != "" && date < today:
				score = 60
				group = "Overdue"
				planned++
			case t.Kind == "Milestone" && date != "" && date <= upcoming:
				group = "Upcoming milestones"
			case t.Stage == "Doing" || t.Start == today || unlock[t.ID] > 0 && (date == "" || date <= upcoming):
				score = 30
				group = "In progress"
				planned++
			default:
				continue
			}
			if score > 0 {
				score += min(12, unlock[t.ID]*4) + slices.Index(projectPriorities, t.Priority)*3
			}
			card := p.card(t, me, people)
			card.Detail = strings.TrimSpace(p.Title + " · " + card.Detail)
			if unlock[t.ID] > 0 {
				card.Detail += fmt.Sprintf(" · Unblocks %d", unlock[t.ID])
			}
			all = append(all, pick{score, date, t.Title, group, card})
		}
	}
	slices.SortStableFunc(all, func(a, b pick) int {
		if a.rank != b.rank {
			return b.rank - a.rank
		}
		if a.due != b.due {
			return strings.Compare(a.due, b.due)
		}
		return strings.Compare(a.title, b.title)
	})
	var groups []planGroup
	for _, name := range []string{"Priorities", "Overdue", "Due today", "Upcoming milestones", "In progress", "Completed today"} {
		var rows []planCard
		for i, q := range all {
			category := q.group
			if i < 3 && q.rank > 0 {
				category = "Priorities"
			}
			if category == name {
				rows = append(rows, q.card)
			}
		}
		if len(rows) > 0 {
			groups = append(groups, planGroup{Name: name, Rows: rows})
		}
	}
	page.Title = "Today"
	page.Sub = fmt.Sprintf("%d / %d completed today", done, planned)
	if planned == 0 {
		page.Sub = "No personal tasks planned for today."
	}
	page.Groups = append(groups, page.Groups...)
}
