package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

var projectActions = []string{"workspace", "attachment"}
var projectViews = []string{"Board", "List", "Table", "Gantt", "Calendar", "Progress", "Roadmap"}
var projectStages = []string{"Backlog", "Ready", "Doing", "Review", "Done"}
var projectKinds = []string{"Task", "Subtask", "Milestone", "Release", "Subproject", "Idea", "Decision", "Note", "Reference", "Requirement", "Meeting"}
var projectStatuses = []string{"Active", "Paused", "Completed", "Archived", "Template"}
var projectPriorities = []string{"Normal", "Low", "High", "Urgent"}
var projectColors = []string{"Teal", "Sky", "Violet", "Gold", "Rose"}
var projectStarter = map[string]string{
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

type projectTask struct {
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
type projectEvent struct {
	At, Person, Text, Task string
	Minutes                int
}
type projectFocus struct{ Member, Session, Task string }
type projectData struct {
	TimeCredits                                                 map[string]map[string]int `json:",omitempty"`
	Attachments                                                 []projectAttachment
	AutoClose                                                   bool
	Delivery                                                    []projectDelivery
	RepoSync                                                    string
	Hours                                                       int
	TestPlan, ReleasePlan                                       string
	Title, Goal, Icon, Color, Status, Priority, Due, Repository string
	Roles                                                       map[string]string
	Tasks                                                       []projectTask
	Log                                                         []projectEvent
	Focus                                                       []projectFocus
}
type projectRecord struct {
	projectData
	x    appItem
	view string
}

func (p projectData) task(id string) *projectTask {
	for i := range p.Tasks {
		if p.Tasks[i].ID == id {
			return &p.Tasks[i]
		}
	}
	return nil
}
func (p *projectRecord) act(label, op, id string) planAction {
	return planAction{Label: label, Op: op, ID: p.x.ID, Item: id, Version: p.x.Version}
}
func (p projectRecord) role(id string) string {
	if id == p.x.owner {
		return "Owner"
	}
	return p.Roles[id]
}
func (p projectRecord) edit(id string) bool { return p.role(id) == "Owner" || p.role(id) == "Editor" }
func (p *projectRecord) log(actor, item, text string, minutes int) {
	p.Log = append(p.Log, projectEvent{time.Now().UTC().Format(time.RFC3339), actor, planBrief(text, 3000), item, minutes})
}
func projectNew() projectData {
	return projectData{Icon: "◆", Status: "Active", Color: "Teal", Priority: "Normal", Roles: map[string]string{}}
}
func projectTaskNew(title string) projectTask {
	return projectTask{ID: randomID(), Title: title, Kind: "Task", Stage: "Ready", Priority: "Normal", Repeat: "Never"}
}
func (p projectData) validate() error {
	if p.Hours < 0 || p.Hours > 168 || len(p.TestPlan) > 4000 || len(p.ReleasePlan) > 4000 {
		return bad("Use 0–168 hours a week and concise acceptance criteria")
	}
	if strings.TrimSpace(p.Title) == "" || len(p.Title) > 240 || len(p.Goal) > 10000 || len(p.Icon) > 32 || !planDate(p.Due) || !slices.Contains(projectColors, p.Color) || !slices.Contains(projectPriorities, p.Priority) || !slices.Contains(projectStatuses, p.Status) || !planLink(p.Repository) {
		return bad("Check project title, icon, date and HTTPS repository")
	}
	index := map[string]projectTask{}
	for _, t := range p.Tasks {
		if len(t.Branch) > 200 || len(t.Commit) > 64 || t.Commit != "" && !projectCommit.MatchString(t.Commit) {
			return bad("Check the branch and commit hash")
		}
		if _, ok := index[t.ID]; ok || !dailyKey.MatchString(t.ID) || strings.TrimSpace(t.Title) == "" || len(t.Title) > 380 || !slices.Contains(projectKinds, t.Kind) || !slices.Contains(projectStages, t.Stage) || !slices.Contains(projectPriorities, t.Priority) || !t.validSchedule() || !planDate(t.Start) || !planDate(t.Due) || t.Start != "" && t.Due != "" && t.Start > t.Due || !planLink(t.Link) || t.Minutes < 0 || t.Minutes > 600000 || len(t.Category) > 150 {
			return bad("Check task title, dates, link and estimate")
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
			return bad("Choose an existing parent and dependency without a circular link")
		}
	}
	return nil
}
func (p *projectData) stage(t *projectTask, next string) error {
	if !slices.Contains(projectStages, next) {
		return bad("Choose a valid stage")
	}
	if next == "Done" && t.Stage != "Done" && t.Reviewer != "" {
		return bad("Send this task to Review. Only the designated reviewer can approve it.")
	}
	if (next == "Doing" || next == "Done") && p.blocked(*t) {
		return bad("Complete the prerequisite first")
	}
	if t.Stage == next {
		return nil
	}
	if t.Stage == "Done" && t.Successor != "" {
		id := t.ID
		if err := p.undoRepeat(t); err != nil {
			return err
		}
		t = p.task(id)
	}
	t.Stage = next
	t.Completed = ""
	if next == "Done" {
		now := time.Now()
		if loc, e := time.LoadLocation(t.DueZone); e == nil {
			now = now.In(loc)
		}
		t.Completed = now.Format(time.DateOnly)
		return p.repeatTask(t, now)
	}
	return nil
}
func (p projectData) blocked(t projectTask) bool {
	prev := p.task(t.Dependency)
	return prev != nil && prev.Stage != "Done"
}
func (t projectTask) work() bool {
	return slices.Index(projectKinds, t.Kind) >= 0 && slices.Index(projectKinds, t.Kind) <= 4
}
func (p *projectRecord) persist(a appRequest) error {
	if e := p.validate(); e != nil {
		return e
	}
	p.x.Audience = "private"
	if len(p.Roles) > 0 {
		p.x.Audience = "collaborative"
	}
	x, e := a.save(p.x, p.projectData)
	p.x = x
	return e
}
func projectLoad(a appRequest, id string, version int) (projectRecord, error) {
	x, err := a.get(id, true)
	p := projectRecord{x: x}
	if err != nil || x.Kind != "project" || json.Unmarshal(x.Data, &p.projectData) != nil || p.role(a.ID) == "" {
		return p, missing
	}
	if x.Version != version {
		return p, planConflict
	}
	return p, nil
}
func projectsWorkspace(a appRequest, op string, r *http.Request) (any, error) {
	if op == "attachment" {
		return projectAttach(a, r)
	}
	var c planCommand
	if err := decode(r, &c); err != nil {
		return nil, err
	}
	if err := planCheck(c); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"Home", "Projects", "My tasks", "Inbox", "Insights"}, c.Tab) {
		c.Tab = "Home"
	}
	people, e := planMembers(a)
	if e != nil {
		return nil, e
	}
	if c.Op == "captureTask" {
		if c.ID != "" || c.Version != 0 || c.Item != "" {
			return nil, forbidden
		}
		c.Op = "quickTask"
		c.Key = "dashboard"
		if e := planItems(a, "project", func(x appItem) error {
			if !x.Owned || x.Audience != "private" {
				return nil
			}
			var p projectData
			if e := json.Unmarshal(x.Data, &p); e != nil {
				return e
			}
			if p.Title == "Personal tasks" && p.Status == "Active" {
				c.ID = x.ID
				c.Version = x.Version
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	if c.Op == "window" {
		pref, e := a.personal("availability", "focus")
		if e != nil {
			return nil, e
		}
		if c.Values == nil {
			n := 30
			if pref.Version > 0 {
				if e = json.Unmarshal(pref.Data, &n); e != nil {
					return nil, e
				}
			}
			return planEditor("Find work that fits", planInput("minutes", "Available minutes", "number", strconv.Itoa(n))), nil
		}
		n, ok := planNum(c.Values["minutes"], 1440)
		if !ok || n == 0 {
			return nil, bad("Choose 1 to 1,440 available minutes")
		}
		if _, e = a.save(pref, n); e != nil {
			return nil, e
		}
		c.Op = ""
	}
	if c.Op == "view" {
		if !slices.Contains(projectViews, c.View) {
			return nil, bad("Choose an available layout")
		}
		x, err := a.get(c.ID, false)
		var q projectRecord
		q.x = x
		if err != nil || x.Kind != "project" || json.Unmarshal(x.Data, &q.projectData) != nil || q.role(a.ID) == "" {
			return nil, missing
		}
		pref, e := a.personal("layout", x.ID)
		if e != nil {
			return nil, e
		}
		if _, e = a.save(pref, c.View); e != nil {
			return nil, e
		}
		c.Op = ""
	}
	var receipts appItem
	var accepted []string
	if c.EditToken != "" {
		if a.Restricted || a.Protected || !dailyKey.MatchString(c.EditToken) || c.ID == "" || c.Values == nil || !slices.Contains([]string{"rename", "inline", "stage", "quickTask", "bulk"}, c.Op) {
			return nil, forbidden
		}
		receipts, e = a.personal("edit-receipts", c.ID)
		if e != nil {
			return nil, e
		}
		if receipts.Version > 0 {
			if e = json.Unmarshal(receipts.Data, &accepted); e != nil {
				return nil, e
			}
		}
		if slices.Contains(accepted, c.EditToken) {
			c.Op = ""
		}
	}
	if c.Op != "" {
		p := projectRecord{projectData: projectNew(), x: appItem{Kind: "project", Audience: "private", Owned: true, owner: a.ID}}
		if c.Op == "quickProject" || (c.Op == "quickTask" && c.ID == "") {
			if c.ID != "" || c.Version != 0 || c.Item != "" {
				return nil, bad("Start with a new project")
			}
			if c.Op == "quickTask" {
				p.Title = "Personal tasks"
				// A second stale dashboard must not silently create a duplicate inbox.
				if e := planItems(a, "project", func(x appItem) error {
					if !x.Owned || x.Audience != "private" {
						return nil
					}
					var other projectData
					if err := json.Unmarshal(x.Data, &other); err != nil {
						return err
					}
					if other.Status == "Active" && other.Title == p.Title {
						return planConflict
					}
					return nil
				}); e != nil {
					return nil, e
				}
			}
		} else if c.Op != "new" {
			p, e = projectLoad(a, c.ID, c.Version)
			if e != nil {
				return nil, e
			}
		}
		// A queued edit gets a fresh membership and version check. The
		// receipt is always private to this member, even for a shared board.
		if c.EditToken != "" && !p.edit(a.ID) {
			return nil, forbidden
		}
		result, err := p.apply(a, r, &c, people)
		if result != nil || err != nil {
			return result, err
		}
		if c.EditToken != "" {
			accepted = append(accepted, c.EditToken)
			if _, e = a.save(receipts, accepted[max(0, len(accepted)-96):]); e != nil {
				return nil, e
			}
		}
	}
	if c.Key == "dashboard" && slices.Contains([]string{"quickTask", "quickProject", "rename", "stage", "deleteItem", "restoreWork", "purgeWork", "inline", "bulk"}, c.Op) {
		c.ID = ""
		c.View = ""
	}
	return projectDashboard(a, r, c, people)
}
func (p *projectRecord) apply(a appRequest, r *http.Request, c *planCommand, people planValues) (any, error) {
	v := c.Values
	title := p.Title
	role := p.role(a.ID)

	if c.Op == "brief" || c.Op == "export" {
		if !p.edit(a.ID) {
			return nil, missing
		}
		if c.Op == "brief" {
			return fields{"copy": p.brief(c.Item)}, nil
		}
		return projectExport(*p)
	}
	if c.Op == "download" || c.Op == "detach" {
		return p.attachment(a, *c)
	}
	if c.Op == "budget" {
		return p.finance(a, r, *c)
	}
	if c.Op == "schedule" {
		return p.schedule(a, r, *c)
	}
	if c.Op == "review" {
		t := p.task(c.Item)
		if t == nil || t.Reviewer != a.ID || t.Stage != "Review" {
			return nil, missing
		}
		if v == nil {
			return planEditor("Review · "+t.Title, planInput("decision", "Outcome", "select", "Approve", "Approve", "Request changes"), planInput("reason", "Reason or feedback", "memo", "")), nil
		}
		if v["decision"] != "Approve" && v["decision"] != "Request changes" {
			return nil, bad("Choose an outcome")
		}
		next := "Ready"
		if v["decision"] == "Approve" {
			next = "Done"
		}
		reviewer := t.Reviewer
		nextReviewer := reviewer
		if t.Future != nil && t.Future.Links != nil {
			nextReviewer = t.Future.Links.Reviewer
		}
		oldCount := len(p.Tasks)
		t.Reviewer = ""
		if err := p.stage(t, next); err != nil {
			return nil, err
		}
		p.task(c.Item).Reviewer = reviewer
		if len(p.Tasks) > oldCount {
			p.Tasks[oldCount].Reviewer = nextReviewer
		}
		p.log(a.Name, t.ID, v["decision"]+" · "+t.Title+" · "+v["reason"], 0)
		if t.Assignee != "" && p.role(t.Assignee) != "" && t.Assignee != a.ID {
			member := a
			member.ID = t.Assignee
			if err := member.notice("project-activity", p.x.ID+"."+time.Now().UTC().Format("2006010215")); err != nil {
				return nil, err
			}
		}
		return nil, p.persist(a)
	}
	if !p.edit(a.ID) && !(c.Op == "comment" && role == "Contributor") {
		return nil, bad("Ask the project owner for editing access")
	}
	before := "Updated " + title
	var recipient string
	switch c.Op {
	case "projectBin":
		return p.recycleBin(a)
	case "restoreWork", "purgeWork":
		return nil, p.recoverWork(a, *c)
	case "deleteItem":
		item := p.task(c.Item)
		if item == nil || !item.work() {
			return nil, missing
		}
		if v["confirm"] != "delete" && v["confirm"] != "permanent" {
			return nil, bad("Confirm deletion first")
		}
		return p.discardWork(a, c.Item, v["confirm"] == "permanent", v["days"])
	case "quickProject", "quickTask", "rename":
		if v["title"] == "" || strings.ContainsAny(v["title"], "\r\n") {
			return nil, bad("Enter a title on one line")
		}
		switch c.Op {
		case "quickProject":
			p.Title = v["title"]
			before = "Created project"
		case "quickTask":
			if c.Item != "" {
				return nil, bad("Start with a new task")
			}
			task := projectTaskNew(v["title"])
			task.setDeadline(v)
			if v["priority"] != "" {
				task.Priority = v["priority"]
			}
			if p.x.Audience == "private" && p.x.Owned {
				task.Link = v["link"]
			}
			task.Assignee = a.ID
			c.Item = task.ID
			p.Tasks = append(p.Tasks, task)
			before = "Added " + task.Title
		case "rename":
			if c.Item == "" {
				if role != "Owner" {
					return nil, missing
				}
				p.Title = v["title"]
				before = "Renamed project to " + p.Title
			} else {
				task := p.task(c.Item)
				if task == nil {
					return nil, missing
				}
				task.Title = v["title"]
				before = "Renamed item to " + task.Title
			}
		}
	case "new", "edit":
		if role != "Owner" {
			return nil, missing
		}
		if v == nil {
			label := "Edit project"
			controls := []fields{planInput("title", "Project name", "text", p.Title), planInput("goal", "Goal and acceptance criteria", "memo", p.Goal)}
			if c.Op == "new" {
				label = "New project"
				names := planValues{}
				for k := range projectStarter {
					names[k] = k
				}
				e := planItems(a, "project", func(x appItem) error {
					var q projectData
					if x.Owned && json.Unmarshal(x.Data, &q) == nil && q.Status == "Template" {
						names[x.ID] = "My template · " + q.Title
					}
					return nil
				})
				if e != nil {
					return nil, e
				}
				controls = append(controls, planSelect("template", "Start from", "", names, "Blank project"))
			}
			controls = append(controls, planInput("due", "Deadline", "date", p.Due), planInput("priority", "Priority", "select", p.Priority, projectPriorities...), planInput("status", "Status", "select", p.Status, projectStatuses...), planInput("color", "Cover", "select", p.Color, projectColors...), planInput("icon", "Symbol or emoji", "text", p.Icon), planInput("hours", "Available work hours per week · 0 uses recorded pace", "number", fmt.Sprint(p.Hours)), planInput("repo", "GitHub or Gitea repository · HTTPS", "text", p.Repository), planInput("test", "Testing and acceptance criteria", "memo", p.TestPlan), planInput("release", "Release preferences and constraints", "memo", p.ReleasePlan))
			return planEditor(label, controls...), nil
		}
		if v["repo"] != p.Repository {
			p.AutoClose = false
			p.Delivery = nil
			p.RepoSync = ""
		}
		var valid bool
		p.Hours, valid = planNum(v["hours"], 168)
		if !valid {
			return nil, bad("Enter 0–168 whole hours per week")
		}
		p.TestPlan = v["test"]
		p.ReleasePlan = v["release"]
		if c.Op == "edit" && p.Due != v["due"] {
			p.log(a.Name, "", fmt.Sprintf("Project deadline · %s → %s", p.Due, v["due"]), 0)
		}
		p.Title, p.Goal, p.Due, p.Status, p.Priority, p.Color, p.Icon, p.Repository = v["title"], v["goal"], v["due"], v["status"], v["priority"], v["color"], v["icon"], v["repo"]
		if c.Op == "new" {
			if src := v["template"]; src != "" {
				if tasks := projectStarter[src]; tasks != "" {
					for _, n := range strings.Split(tasks, "|") {
						t := projectTaskNew(n)
						t.Kind = "Milestone"
						p.Tasks = append(p.Tasks, t)
					}
				} else {
					x, err := a.get(src, false)
					var q projectData
					if err != nil || x.Kind != "project" || !x.Owned || json.Unmarshal(x.Data, &q) != nil || q.Status != "Template" {
						return nil, missing
					}
					p.Tasks = projectStructure(q.Tasks)
					if p.Goal == "" {
						p.Goal = q.Goal
					}
				}
			}
			before = "Created project"
		}
	case "template":
		if role != "Owner" {
			return nil, missing
		}
		if v == nil {
			return planEditor("Save reusable template", planInput("name", "Name", "text", title+" template")), nil
		}
		q := projectNew()
		q.Title = v["name"]
		q.Goal = p.Goal
		q.Color = p.Color
		q.Icon = p.Icon
		q.Status = "Template"
		q.Tasks = projectStructure(p.Tasks)
		if err := q.validate(); err != nil {
			return nil, err
		}
		_, e := a.save(appItem{Kind: "project", Audience: "private"}, q)
		return nil, e
	case "share":
		if role != "Owner" {
			return nil, missing
		}
		delete(people, a.ID)
		if v == nil {
			return planEditor("Manage project access", planSelect("member", "Household member", "", people, "Choose a member"), planInput("role", "Project role", "select", "Viewer", "Viewer", "Contributor", "Editor", "Remove access")), nil
		}
		person := v["member"]
		newRole := v["role"]
		if people[person] == "" || !slices.Contains([]string{"Viewer", "Contributor", "Editor", "Remove access"}, newRole) {
			return nil, bad("Choose a household member and role")
		}
		if newRole == "Remove access" || newRole == "Viewer" {
			for i, t := range p.Tasks {
				if t.Reviewer == person {
					p.Tasks[i].Reviewer = a.ID
				}
				if t.Future != nil && t.Future.Links != nil && t.Future.Links.Reviewer == person {
					t.Future.Links.Reviewer = a.ID
				}
			}
		}
		if newRole == "Remove access" {
			delete(p.Roles, person)
			for i, t := range p.Tasks {
				if t.Assignee == person {
					p.Tasks[i].Assignee = ""
				}
				if t.Future != nil && t.Future.Links != nil && t.Future.Links.Assignee == person {
					t.Future.Links.Assignee = ""
				}
			}
		} else {
			if p.Roles == nil {
				p.Roles = map[string]string{}
			}
			p.Roles[person] = newRole
			recipient = person
		}
		before = people[person] + " · " + newRole
	case "sync":
		if role != "Owner" || a.Restricted {
			return nil, missing
		}
		if v == nil {
			preference := "Keep task status"
			if p.AutoClose {
				preference = "Mark tasks done"
			}
			return planEditor("Sync public repository", planInput("page", "Issue page · up to 100 records per page", "number", "1"), planInput("detail", "Also refresh delivery activity", "select", "Yes", "Yes", "No"), planInput("close", "When imported issues close", "select", preference, "Keep task status", "Mark tasks done")), nil
		}
		var e error
		p.AutoClose = v["close"] == "Mark tasks done"
		page, ok := planNum(v["page"], 10000)
		if !ok || page < 1 {
			return nil, bad("Enter the issue page number")
		}
		before, e = p.syncRepo(a, p.AutoClose, v["detail"] == "Yes", page)
		if e != nil {
			return nil, e
		}
	case "checklist":
		t := p.task(c.Item)
		if t == nil || t.Checklist == "" {
			return nil, missing
		}
		entries := strings.Split(t.Checklist, "\n")
		if len(entries) > 32 {
			return nil, bad("Use up to 32 checklist steps or edit the full text")
		}
		form := []fields{}
		for i, entry := range entries {
			key := strconv.Itoa(i)
			state := "Pending"
			if strings.HasPrefix(entry, "[x]") {
				state = "Done"
			}
			label := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(entry, "[x]"), "[ ]"))
			form = append(form, planInput(key, label, "select", state, "Pending", "Done"))
			flag := "[ ] "
			if v[key] == "Done" {
				flag = "[x] "
			}
			entries[i] = flag + label
		}
		if v == nil {
			return planEditor("Checklist · "+t.Title, form...), nil
		}
		t.Checklist = strings.Join(entries, "\n")
		before = "Updated checklist · " + t.Title
	case "item", "idea":
		t := projectTaskNew("")
		if c.Item != "" {
			old := p.task(c.Item)
			if old == nil {
				return nil, missing
			}
			t = *old
		} else if c.Op == "idea" {
			t.Kind = "Idea"
			t.Stage = "Backlog"
		}
		if v == nil {
			return p.itemEditor(t, people), nil
		}
		if v["person"] != "" && p.role(v["person"]) == "" {
			return nil, bad("Add this person to the project first")
		}
		if v["reviewer"] != t.Reviewer && role != "Owner" && t.Reviewer != "" {
			return nil, bad("Only the project owner can change an assigned reviewer")
		}
		if id := v["reviewer"]; id != "" && (p.role(id) == "" || p.role(id) == "Viewer") {
			return nil, bad("Choose an active reviewer with contributor or editor access")
		}
		t.Reviewer = v["reviewer"]
		if t.Due != v["due"] && c.Item != "" && v["scope"] != "Future occurrences only" {
			p.log(a.Name, t.ID, fmt.Sprintf("Deadline · %s · %s → %s", t.Title, t.Due, v["due"]), 0)
		}
		if v["person"] != t.Assignee {
			recipient = v["person"]
		}
		if t.Due != "" && v["due"] > t.Due {
			t.Postponed++
		}
		n, ok := planNum(v["minutes"], 600000)
		if !ok {
			return nil, bad("Use whole minutes")
		}
		t.setDeadline(v)
		t.WorkWeek, t.Weekdays, t.Holidays = v["workWeek"], v["weekdays"], v["holidays"]
		var err error
		t.Interval, err = strconv.Atoi(v["interval"])
		if err != nil && v["interval"] != "" {
			return nil, bad("Enter a whole number of days")
		}
		t.Title, t.Description, t.Start, t.Due, t.Assignee, t.Priority, t.Kind, t.Category, t.Minutes = v["title"], v["description"], v["start"], v["due"], v["person"], v["priority"], v["kind"], v["category"], n
		t.Branch, t.Commit = v["branch"], v["commit"]
		t.Dependency, t.Parent, t.Checklist, t.Link, t.Repeat = v["after"], v["parent"], v["check"], v["link"], v["repeat"]
		if old := p.task(t.ID); old != nil && old.Stage != "Done" && (old.Repeat != "Never" || old.Future != nil) {
			if old.Future != nil && old.Future.Links != nil && old.Future.Links.Reviewer != "" && old.Future.Links.Reviewer != t.Reviewer && role != "Owner" && v["scope"] != "Only this occurrence" {
				return nil, bad("Only the project owner can change a future reviewer")
			}
			switch v["scope"] {
			case "Only this occurrence":
				if t.Future == nil {
					t.Future = old.schedule()
				}
			case "Future occurrences only":
				if t.Stage != v["stage"] || t.Start != old.Start {
					return nil, bad("Stage and start date apply to the active occurrence")
				}
				futureCopy := p.projectData
				futureCopy.Tasks = slices.Clone(p.Tasks)
				*futureCopy.task(t.ID) = t
				if err := futureCopy.validate(); err != nil {
					return nil, err
				}
				if !t.validSchedule() || strings.TrimSpace(t.Title) == "" || len(t.Title) > 380 || len(t.Category) > 150 || !slices.Contains(projectPriorities, t.Priority) || !planDate(t.Due) {
					return nil, bad("Review the future schedule and title")
				}
				future := t.schedule()
				t = *old
				t.Future = future
				recipient = ""
			case "This and future occurrences":
				t.Future = nil
			}
		}
		if c.Item == "" {
			p.Tasks = append(p.Tasks, t)
			before = "Added " + t.Title
		} else {
			*p.task(t.ID) = t
			before = "Updated " + t.Title
		}
		c.Item = t.ID
		if e := p.stage(p.task(t.ID), v["stage"]); e != nil {
			return nil, e
		}
	case "inline", "bulk":
		ids := []string{c.Item}
		if c.Op == "bulk" {
			ids = strings.Split(v["items"], ",")
		}
		if len(ids) == 0 || len(ids) > 100 {
			return nil, bad("Choose up to 100 tasks")
		}
		for _, id := range ids {
			task := p.task(id)
			if task == nil || !task.work() {
				return nil, missing
			}
			if _, ok := v["due"]; ok {
				task.setDeadline(v)
			}
			if v["priority"] != "" {
				task.Priority = v["priority"]
			}
			if v["stage"] != "" {
				if e := p.stage(task, v["stage"]); e != nil {
					return nil, e
				}
			}
		}
		before = fmt.Sprintf("Updated %d tasks", len(ids))
	case "stage", "move":
		t := p.task(c.Item)
		if t == nil {
			return nil, missing
		}
		if c.Op == "stage" && v == nil {
			return planEditor(t.Title, planInput("stage", "Status", "select", t.Stage, projectStages...)), nil
		}
		next := v["stage"]
		if c.Op == "move" {
			next = c.Key
		}
		if e := p.stage(t, next); e != nil {
			return nil, e
		}
		before = p.task(c.Item).Title + " → " + next
		if c.Op == "move" {
			if err := p.placeCard(c.Item, v["before"]); err != nil {
				return nil, err
			}
		}
	case "comment", "time":
		t := p.task(c.Item)
		if t == nil {
			return nil, missing
		}
		if v == nil {
			controls := []fields{planInput("note", "Progress, feedback or decision", "memo", "")}
			if c.Op == "time" {
				controls = append(controls, planInput("minutes", "Additional minutes", "number", ""), planInput("stage", "Status", "select", t.Stage, projectStages...))
			}
			controls = append(controls, planSelect("mention", "Notify a member", "", p.members(people), "No mention"))
			return planEditor(t.Title, controls...), nil
		}
		minutes := 0
		if c.Op == "time" {
			n, ok := planNum(v["minutes"], 1440)
			if !ok {
				return nil, bad("Enter up to one day of work")
			}
			minutes = n
			t.Logged += n
			if e := p.stage(t, v["stage"]); e != nil {
				return nil, e
			}
		}
		if minutes == 0 && v["note"] == "" {
			return nil, bad("Add some progress or a note")
		}
		recipient = v["mention"]
		if recipient != "" && p.role(recipient) == "" {
			return nil, missing
		}
		p.log(a.Name, t.ID, fmt.Sprintf("%s · %d min · %s", t.Title, minutes, v["note"]), minutes)
		before = ""
	case "focus":
		return p.startFocus(a, r, *c)
	default:
		return nil, bad("Choose a project action")
	}
	if t := p.task(c.Item); t != nil && t.Stage == "Review" && t.Reviewer != "" && c.Op != "comment" && c.Op != "rename" {
		recipient = t.Reviewer
	}
	if before != "" {
		p.log(a.Name, c.Item, before, 0)
	}
	if e := p.persist(a); e != nil {
		return nil, e
	}
	if recipient != "" && recipient != a.ID {
		member := a
		member.ID = recipient
		if e := member.notice("project-activity", p.x.ID+"."+time.Now().UTC().Format("2006010215")); e != nil {
			return nil, e
		}
	}
	c.ID = p.x.ID
	return nil, nil
}
func (p projectRecord) members(people planValues) planValues {
	names := planValues{}
	for id, name := range people {
		if p.role(id) != "" {
			names[id] = name
		}
	}
	return names
}
func (p projectRecord) itemEditor(t projectTask, people planValues) fields {
	options := planValues{}
	for _, q := range p.Tasks {
		if q.ID != t.ID && q.work() {
			options[q.ID] = q.Title
		}
	}
	label := "Edit item"
	if t.Title == "" {
		label = "New " + strings.ToLower(t.Kind)
	}
	reviewers := p.members(people)
	for id := range reviewers {
		if p.role(id) == "Viewer" {
			delete(reviewers, id)
		}
	}
	controls := []fields{planInput("title", "Title", "text", t.Title), planInput("kind", "Type", "select", t.Kind, projectKinds...), planInput("description", "Description, requirements, reasoning and alternatives", "memo", t.Description), planInput("stage", "Stage", "select", t.Stage, projectStages...), planInput("priority", "Priority", "select", t.Priority, projectPriorities...), planInput("start", "Start", "date", t.Start), planInput("due", "Due", "date", t.Due), planInput("dueTime", "Optional deadline time", "time", t.DueTime), planInput("dueZone", "Deadline time zone", "text", t.DueZone), planInput("minutes", "Estimate · minutes", "number", strconv.Itoa(t.Minutes)), planSelect("person", "Assigned to", t.Assignee, p.members(people), "Unassigned"), planSelect("reviewer", "Approval required from", t.Reviewer, reviewers, "No approval needed"), planSelect("parent", "Parent or target release", t.Parent, options, "None"), planSelect("after", "Depends on", t.Dependency, options, "None"), planInput("repeat", "Repeats", "select", t.Repeat, projectRepeats...), planInput("weekdays", "Selected weekdays · 1 Monday to 7 Sunday", "text", t.Weekdays), planInput("workWeek", "Working days · 12345 by default", "text", t.WorkWeek), planInput("holidays", "Holidays · YYYY-MM-DD separated by commas", "memo", t.Holidays), planInput("interval", "Days after completion", "number", strconv.Itoa(t.Interval)), planInput("check", "Checklist · one step per line", "memo", t.Checklist), planInput("category", "Category and complexity", "text", t.Category), planInput("link", "Attachment or document · HTTPS link", "text", t.Link), planInput("branch", "Repository branch", "text", t.Branch), planInput("commit", "Commit hash", "text", t.Commit)}
	if t.Stage != "Done" && (t.Repeat != "Never" || t.Future != nil) {
		mode := "This and future occurrences"
		if t.Future != nil {
			mode = "Only this occurrence"
		}
		controls = slices.Insert(controls, 1, planInput("scope", "Repeating task edits", "select", mode, "This and future occurrences", "Only this occurrence", "Future occurrences only"))
	}
	return planEditor(label, controls...)
}
func (p projectRecord) brief(selected string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n\nDeadline %s · %s priority\n", p.Title, p.Goal, p.Due, p.Priority)
	for _, t := range p.Tasks {
		if selected != "" && t.ID != selected && t.Kind != "Decision" && t.Kind != "Requirement" && t.Parent != selected {
			continue
		}
		fmt.Fprintf(&b, "\n## %s · %s\n%s\n%s\n%s\n", t.Kind, t.Title, t.Description, t.Checklist, t.Link)
		if q := p.task(t.Dependency); q != nil {
			fmt.Fprintf(&b, "Depends on %s\n", q.Title)
		}
	}
	if p.TestPlan != "" {
		fmt.Fprintf(&b, "\nAcceptance & tests\n%s\n", p.TestPlan)
	}
	if p.ReleasePlan != "" {
		fmt.Fprintf(&b, "\nRelease constraints\n%s\n", p.ReleasePlan)
	}
	b.WriteString("\nPreserve existing data and permissions. Verify acceptance criteria, document tests and unresolved issues, and confirm release scope before publishing.")
	return b.String()
}

// Removing a task never cascades into another person's work. Keep the
// activity log and move linked files to the project's own menu.
func (p *projectRecord) removeWork(id string) {
	p.Tasks = slices.DeleteFunc(p.Tasks, func(t projectTask) bool { return t.ID == id })
	for i := range p.Tasks {
		t := &p.Tasks[i]
		if t.Parent == id {
			t.Parent = ""
		}
		if t.Dependency == id {
			t.Dependency = ""
		}
		if t.Future != nil && t.Future.Links != nil {
			if t.Future.Links.Parent == id {
				t.Future.Links.Parent = ""
			}
			if t.Future.Links.Dependency == id {
				t.Future.Links.Dependency = ""
			}
		}
	}
	for i := range p.Attachments {
		if p.Attachments[i].Task == id {
			p.Attachments[i].Task = ""
		}
	}
	p.Focus = slices.DeleteFunc(p.Focus, func(f projectFocus) bool { return f.Task == id })
}
