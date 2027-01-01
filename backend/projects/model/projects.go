package model

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

var ProjectActions = []string{"workspace", "attachment"}

var ProjectViews = []string{"Board", "List", "Table", "Gantt", "Calendar", "Progress", "Roadmap"}

var ProjectStages = []string{"Backlog", "Ready", "Doing", "Review", "Done"}

var ProjectKinds = []string{"Task", "Subtask", "Milestone", "Release", "Subproject", "Idea", "Decision", "Note", "Reference", "Requirement", "Meeting"}

var ProjectStatuses = []string{"Active", "Paused", "Completed", "Archived", "Template"}

var ProjectPriorities = []string{"Normal", "Low", "High", "Urgent"}

var ProjectColors = []string{"Teal", "Sky", "Violet", "Gold", "Rose"}

var ProjectStarter = map[string]string{
	"Software":             "Requirements|Prototype|Implementation|Review|Release",
	"Academic research":    "Research question|Literature review|Method|Results|Paper",
	"Business plan":        "Market|Pricing|Operations|Financial model|Review",
	"Personal development": "Baseline|Habit|First review|Reflection",
	"Home renovation":      "Measurements|Quotes|Budget|Construction|Handover",
	"Product launch":       "Audience|Prototype|Beta|Launch|Review",
	"Learning":             "Prerequisites|Study plan|Practice|Assessment",
	"Financial research":   "Hypothesis|Data|Validation|Decision",
	"Writing a book":       "Outline|Draft|Edit|Proofread|Publish",
}

type ProjectTask struct {
	Future                                                                                                                          *projectSchedule `json:"future,omitempty"`
	DueTime, DueZone, Weekdays, WorkWeek, Holidays                                                                                  string           `json:",omitempty"`
	Series, Repeated, Successor, SuccessorHash                                                                                      string           `json:",omitempty"`
	Interval, AnchorDay                                                                                                             int              `json:",omitempty"`
	Reviewer                                                                                                                        string
	Branch, Commit                                                                                                                  string
	ID, Title, Kind, Stage, Start, Due, Description, Assignee, Priority, Parent, Dependency, Repeat, Link, Checklist, Category, Ref string
	Minutes, Logged, Postponed                                                                                                      int
	Completed                                                                                                                       string
}

type ProjectEvent struct {
	At, Person, Text, Task string
	Minutes                int
}

type ProjectFocus struct{ Member, Session, Task string }

type ProjectData struct {
	TimeCredits                                                 map[string]map[string]int `json:",omitempty"`
	Attachments                                                 []ProjectAttachment
	AutoClose                                                   bool
	Delivery                                                    []ProjectDelivery
	RepoSync                                                    string
	Hours                                                       int
	TestPlan, ReleasePlan                                       string
	Title, Goal, Icon, Color, Status, Priority, Due, Repository string
	Roles                                                       map[string]string
	Tasks                                                       []ProjectTask
	Log                                                         []ProjectEvent
	Focus                                                       []ProjectFocus
}

func (p ProjectData) Task(id string) *ProjectTask {
	for i := range p.Tasks {
		if p.Tasks[i].ID == id {
			return &p.Tasks[i]
		}
	}
	return nil
}

func ProjectNew() ProjectData {
	return ProjectData{Icon: "◆", Status: "Active", Color: "Teal", Priority: "Normal", Roles: map[string]string{}}
}

func ProjectTaskNew(title string) ProjectTask {
	return ProjectTask{ID: platform.RandomID(), Title: title, Kind: "Task", Stage: "Ready", Priority: "Normal", Repeat: "Never"}
}

func (p ProjectData) Validate() error {
	if p.Hours < 0 || p.Hours > 168 || len(p.TestPlan) > 4000 || len(p.ReleasePlan) > 4000 {
		return platform.Bad("Use 0–168 hours a week and concise acceptance criteria")
	}
	if strings.TrimSpace(p.Title) == "" || len(p.Title) > 240 || len(p.Goal) > 10000 || len(p.Icon) > 32 || !dailymodel.PlanDate(p.Due) || !slices.Contains(ProjectColors, p.Color) || !slices.Contains(ProjectPriorities, p.Priority) || !slices.Contains(ProjectStatuses, p.Status) || !dailymodel.PlanLink(p.Repository) {
		return platform.Bad("Check project title, icon, date and HTTPS repository")
	}
	index := map[string]ProjectTask{}
	for _, t := range p.Tasks {
		if len(t.Branch) > 200 || len(t.Commit) > 64 || t.Commit != "" && !projectCommit.MatchString(t.Commit) {
			return platform.Bad("Check the branch and commit hash")
		}
		if _, ok := index[t.ID]; ok || !dailymodel.DailyKey.MatchString(t.ID) || strings.TrimSpace(t.Title) == "" || len(t.Title) > 380 || !slices.Contains(ProjectKinds, t.Kind) || !slices.Contains(ProjectStages, t.Stage) || !slices.Contains(ProjectPriorities, t.Priority) || !t.ValidSchedule() || !dailymodel.PlanDate(t.Start) || !dailymodel.PlanDate(t.Due) || t.Start != "" && t.Due != "" && t.Start > t.Due || !dailymodel.PlanLink(t.Link) || t.Minutes < 0 || t.Minutes > 600000 || len(t.Category) > 150 {
			return platform.Bad("Check task title, dates, link and estimate")
		}
		index[t.ID] = t
	}
	state := map[string]int{}
	var check func(string) bool
	check = func(id string) bool {
		if id == "" || state[id] == 2 {
			return true
		}
		if _, ok := index[id]; !ok || state[id] == 1 {
			return false
		}
		state[id] = 1
		n := index[id]
		if !check(n.Parent) || !check(n.Dependency) {
			return false
		}
		state[id] = 2
		return true
	}
	for k := range index {
		if !check(k) {
			return platform.Bad("Choose an existing parent and dependency without a circular link")
		}
	}
	return nil
}

func (p *ProjectData) Stage(t *ProjectTask, next string) error {
	if !slices.Contains(ProjectStages, next) {
		return platform.Bad("Choose a valid stage")
	}
	if next == "Done" && t.Stage != "Done" && t.Reviewer != "" {
		return platform.Bad("Send this task to Review. Only the designated reviewer can approve it.")
	}
	if (next == "Doing" || next == "Done") && p.Blocked(*t) {
		return platform.Bad("Complete the prerequisite first")
	}
	if t.Stage == next {
		return nil
	}
	if t.Stage == "Done" && t.Successor != "" {
		id := t.ID
		if err := p.undoRepeat(t); err != nil {
			return err
		}
		t = p.Task(id)
	}
	t.Stage = next
	t.Completed = ""
	if next == "Done" {
		now := time.Now()
		if loc, e := time.LoadLocation(t.DueZone); e == nil {
			now = now.In(loc)
		}
		t.Completed = now.Format(time.DateOnly)
		return p.RepeatTask(t, now)
	}
	return nil
}

func (p ProjectData) Blocked(t ProjectTask) bool {
	prev := p.Task(t.Dependency)
	return prev != nil && prev.Stage != "Done"
}

func (t ProjectTask) Work() bool {
	return slices.Index(ProjectKinds, t.Kind) >= 0 && slices.Index(ProjectKinds, t.Kind) <= 4
}
