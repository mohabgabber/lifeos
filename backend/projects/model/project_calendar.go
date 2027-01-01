package model

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ProjectRepeats = []string{"Never", "Daily", "Weekly", "Monthly", "Selected weekdays", "Last working day", "Working days", "After completion"}

func (t ProjectTask) DeadlineLabel() string {
	if t.DueTime == "" {
		return t.Due
	}
	return t.Due + " " + t.DueTime + " " + t.DueZone
}

func (t ProjectTask) Deadline() (time.Time, bool) {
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

func (t ProjectTask) ValidSchedule() bool {
	if !slices.Contains(ProjectRepeats, t.Repeat) || len(t.DueZone) > 100 || len(t.Holidays) > 4096 || len(t.Weekdays) > 7 || len(t.WorkWeek) > 7 || t.Interval < 0 || t.Interval > 3650 || t.Repeat == "After completion" && t.Interval < 1 {
		return false
	}
	if t.DueTime != "" {
		if _, valid := t.Deadline(); !valid {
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
		if !dailymodel.PlanDate(s) {
			return false
		}
	}
	return true
}

func (t ProjectTask) NextDate(completed time.Time) (string, error) {
	if !t.ValidSchedule() || t.Repeat == "Never" {
		return "", platform.Bad("Check the recurring schedule")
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
			return "", platform.Bad("Choose a valid date")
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
			return "", platform.Bad("No working day available")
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
	if !dailymodel.PlanDate(result) || !next.After(today) {
		return "", platform.Bad("Review the next occurrence")
	}
	return result, nil
}

func projectOccurrenceHash(t ProjectTask) string {
	// A designated reviewer is temporarily removed during an approval.
	t.Reviewer = ""
	raw, _ := json.Marshal(t)
	return platform.Digest(string(raw))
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

func (t ProjectTask) Schedule() *projectSchedule {
	return &projectSchedule{t.Title, t.Description, t.Checklist, t.Category, t.Priority, t.Due, t.DueTime, t.DueZone, t.Weekdays, t.WorkWeek, t.Holidays, t.Repeat, t.Minutes, t.Interval, t.AnchorDay,
		&projectScheduleLinks{t.Assignee, t.Reviewer, t.Dependency, t.Parent, t.Link, t.Branch, t.Commit, t.Kind}}
}

func (t ProjectTask) NextTemplate() ProjectTask {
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

func (p *ProjectData) PlaceCard(id, before string) error {
	i := slices.IndexFunc(p.Tasks, func(x ProjectTask) bool { return x.ID == id })
	if i < 0 {
		return platform.Missing
	}
	if before == id {
		return nil
	}
	item := p.Tasks[i]
	j := len(p.Tasks)
	if before != "" {
		j = slices.IndexFunc(p.Tasks, func(x ProjectTask) bool { return x.ID == before && x.Stage == item.Stage })
		if j < 0 {
			return dailymodel.PlanConflict
		}
	}
	if i < j {
		j--
	}
	p.Tasks = slices.Delete(p.Tasks, i, i+1)
	p.Tasks = slices.Insert(p.Tasks, j, item)
	return nil
}

func (p *ProjectData) RepeatTask(t *ProjectTask, completed time.Time) error {
	more := t.NextTemplate()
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
	date, e := more.NextDate(completed)
	if e != nil {
		return e
	}
	successor := platform.Digest("series/" + t.Series + "/" + date)
	if p.Task(successor) != nil {
		return dailymodel.PlanConflict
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

func (p *ProjectData) undoRepeat(t *ProjectTask) error {
	if t.Successor == "" {
		return nil
	}
	i := slices.IndexFunc(p.Tasks, func(v ProjectTask) bool { return v.ID == t.Successor })
	if i < 0 || projectOccurrenceHash(p.Tasks[i]) != t.SuccessorHash {
		return platform.Bad("The next occurrence changed. Review it before reopening this task.")
	}
	for _, v := range p.Tasks {
		if v.Parent == t.Successor || v.Dependency == t.Successor || v.Future != nil && v.Future.Links != nil && (v.Future.Links.Parent == t.Successor || v.Future.Links.Dependency == t.Successor) {
			return platform.Bad("The next occurrence has linked tasks")
		}
	}
	for _, v := range p.Attachments {
		if v.Task == t.Successor {
			return platform.Bad("The next occurrence has attachments")
		}
	}
	for _, v := range p.Focus {
		if v.Task == t.Successor {
			return platform.Bad("The next occurrence has a linked session")
		}
	}
	for _, v := range p.Log {
		if v.Task == t.Successor {
			return platform.Bad("The next occurrence has activity")
		}
	}
	t.Repeat = t.Repeated
	t.Repeated, t.Successor, t.SuccessorHash = "", "", ""
	p.Tasks = slices.Delete(p.Tasks, i, i+1)
	return nil
}

func (t *ProjectTask) SetDeadline(v dailymodel.PlanValues) {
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
