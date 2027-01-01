package projects

import (
	"encoding/json"
	"fmt"
	activitypkg "lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ProjectRecord struct {
	projectsmodel.ProjectData
	X    platform.AppItem `json:"-"`
	view string
}

func (p *ProjectRecord) act(label, op, id string) dailymodel.PlanAction {
	return dailymodel.PlanAction{Label: label, Op: op, ID: p.X.ID, Item: id, Version: p.X.Version}
}

func (p ProjectRecord) Role(id string) string {
	if id == p.X.Owner {
		return "Owner"
	}
	return p.Roles[id]
}

func (p ProjectRecord) Edit(id string) bool { return p.Role(id) == "Owner" || p.Role(id) == "Editor" }

func (p *ProjectRecord) log(actor, item, text string, minutes int) {
	p.Log = append(p.Log, projectsmodel.ProjectEvent{At: time.Now().UTC().Format(time.RFC3339), Person: actor, Text: dailymodel.PlanBrief(text, 3000), Task: item, Minutes: minutes})
}

func (p *ProjectRecord) Persist(a platform.AppRequest) error {
	if e := p.Validate(); e != nil {
		return e
	}
	p.X.Audience = "private"
	if len(p.Roles) > 0 {
		p.X.Audience = "collaborative"
	}
	x, e := a.Save(p.X, p.ProjectData)
	p.X = x
	return e
}

func projectLoad(a platform.AppRequest, id string, version int) (ProjectRecord, error) {
	x, err := a.Get(id, true)
	p := ProjectRecord{X: x}
	if err != nil || x.Kind != "project" || json.Unmarshal(x.Data, &p.ProjectData) != nil || p.Role(a.ID) == "" {
		return p, platform.Missing
	}
	if x.Version != version {
		return p, dailymodel.PlanConflict
	}
	return p, nil
}

func ProjectsWorkspace(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "attachment" {
		return projectAttach(a, r)
	}
	var c dailymodel.PlanCommand
	if err := platform.Decode(r, &c); err != nil {
		return nil, err
	}
	if err := dailymodel.PlanCheck(c); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"Home", "Projects", "My tasks", "Inbox", "Insights"}, c.Tab) {
		c.Tab = "Home"
	}
	people, e := dailymodel.PlanMembers(a)
	if e != nil {
		return nil, e
	}
	if c.Op == "captureTask" {
		if c.ID != "" || c.Version != 0 || c.Item != "" {
			return nil, platform.Forbidden
		}
		c.Op = "quickTask"
		c.Key = "dashboard"
		if e := dailymodel.PlanItems(a, "project", func(x platform.AppItem) error {
			if !x.Owned || x.Audience != "private" {
				return nil
			}
			var p projectsmodel.ProjectData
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
		pref, e := a.Personal("availability", "focus")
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
			return dailymodel.PlanEditor("Find work that fits", dailymodel.PlanInput("minutes", "Available minutes", "number", strconv.Itoa(n))), nil
		}
		n, ok := dailymodel.PlanNum(c.Values["minutes"], 1440)
		if !ok || n == 0 {
			return nil, platform.Bad("Choose 1 to 1,440 available minutes")
		}
		if _, e = a.Save(pref, n); e != nil {
			return nil, e
		}
		c.Op = ""
	}
	if c.Op == "view" {
		if !slices.Contains(projectsmodel.ProjectViews, c.View) {
			return nil, platform.Bad("Choose an available layout")
		}
		x, err := a.Get(c.ID, false)
		var q ProjectRecord
		q.X = x
		if err != nil || x.Kind != "project" || json.Unmarshal(x.Data, &q.ProjectData) != nil || q.Role(a.ID) == "" {
			return nil, platform.Missing
		}
		pref, e := a.Personal("layout", x.ID)
		if e != nil {
			return nil, e
		}
		if _, e = a.Save(pref, c.View); e != nil {
			return nil, e
		}
		c.Op = ""
	}
	var receipts platform.AppItem
	var accepted []string
	if c.EditToken != "" {
		if a.Restricted || a.Protected || !dailymodel.DailyKey.MatchString(c.EditToken) || c.ID == "" || c.Values == nil || !slices.Contains([]string{"rename", "inline", "stage", "quickTask", "bulk"}, c.Op) {
			return nil, platform.Forbidden
		}
		receipts, e = a.Personal("edit-receipts", c.ID)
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
		p := ProjectRecord{ProjectData: projectsmodel.ProjectNew(), X: platform.AppItem{Kind: "project", Audience: "private", Owned: true, Owner: a.ID}}
		if c.Op == "quickProject" || (c.Op == "quickTask" && c.ID == "") {
			if c.ID != "" || c.Version != 0 || c.Item != "" {
				return nil, platform.Bad("Start with a new project")
			}
			if c.Op == "quickTask" {
				p.Title = "Personal tasks"
				// A second stale dashboard must not silently create a duplicate inbox.
				if e := dailymodel.PlanItems(a, "project", func(x platform.AppItem) error {
					if !x.Owned || x.Audience != "private" {
						return nil
					}
					var other projectsmodel.ProjectData
					if err := json.Unmarshal(x.Data, &other); err != nil {
						return err
					}
					if other.Status == "Active" && other.Title == p.Title {
						return dailymodel.PlanConflict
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
		if c.EditToken != "" && !p.Edit(a.ID) {
			return nil, platform.Forbidden
		}
		result, err := p.apply(a, r, &c, people)
		if result != nil || err != nil {
			return result, err
		}
		if c.EditToken != "" {
			accepted = append(accepted, c.EditToken)
			if _, e = a.Save(receipts, accepted[max(0, len(accepted)-96):]); e != nil {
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

func (p *ProjectRecord) apply(a platform.AppRequest, r *http.Request, c *dailymodel.PlanCommand, people dailymodel.PlanValues) (any, error) {
	v := c.Values
	title := p.Title
	role := p.Role(a.ID)

	if c.Op == "brief" || c.Op == "export" {
		if !p.Edit(a.ID) {
			return nil, platform.Missing
		}
		if c.Op == "brief" {
			return platform.Fields{"copy": p.brief(c.Item)}, nil
		}
		return ProjectExport(*p)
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
		t := p.Task(c.Item)
		if t == nil || t.Reviewer != a.ID || t.Stage != "Review" {
			return nil, platform.Missing
		}
		if v == nil {
			return dailymodel.PlanEditor("Review · "+t.Title, dailymodel.PlanInput("decision", "Outcome", "select", "Approve", "Approve", "Request changes"), dailymodel.PlanInput("reason", "Reason or feedback", "memo", "")), nil
		}
		if v["decision"] != "Approve" && v["decision"] != "Request changes" {
			return nil, platform.Bad("Choose an outcome")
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
		if err := p.Stage(t, next); err != nil {
			return nil, err
		}
		p.Task(c.Item).Reviewer = reviewer
		if len(p.Tasks) > oldCount {
			p.Tasks[oldCount].Reviewer = nextReviewer
		}
		p.log(a.Name, t.ID, v["decision"]+" · "+t.Title+" · "+v["reason"], 0)
		if t.Assignee != "" && p.Role(t.Assignee) != "" && t.Assignee != a.ID {
			member := a
			member.ID = t.Assignee
			if err := activitypkg.Notice(member, "project-activity", p.X.ID+"."+time.Now().UTC().Format("2006010215")); err != nil {
				return nil, err
			}
		}
		return nil, p.Persist(a)
	}
	if !p.Edit(a.ID) && !(c.Op == "comment" && role == "Contributor") {
		return nil, platform.Bad("Ask the project owner for editing access")
	}
	before := "Updated " + title
	var recipient string
	switch c.Op {
	case "projectBin":
		return p.recycleBin(a)
	case "restoreWork", "purgeWork":
		return nil, p.recoverWork(a, *c)
	case "deleteItem":
		item := p.Task(c.Item)
		if item == nil || !item.Work() {
			return nil, platform.Missing
		}
		if v["confirm"] != "delete" && v["confirm"] != "permanent" {
			return nil, platform.Bad("Confirm deletion first")
		}
		return p.discardWork(a, c.Item, v["confirm"] == "permanent", v["days"])
	case "quickProject", "quickTask", "rename":
		if v["title"] == "" || strings.ContainsAny(v["title"], "\r\n") {
			return nil, platform.Bad("Enter a title on one line")
		}
		switch c.Op {
		case "quickProject":
			p.Title = v["title"]
			before = "Created project"
		case "quickTask":
			if c.Item != "" {
				return nil, platform.Bad("Start with a new task")
			}
			task := projectsmodel.ProjectTaskNew(v["title"])
			task.SetDeadline(v)
			if v["priority"] != "" {
				task.Priority = v["priority"]
			}
			if p.X.Audience == "private" && p.X.Owned {
				task.Link = v["link"]
			}
			task.Assignee = a.ID
			c.Item = task.ID
			p.Tasks = append(p.Tasks, task)
			before = "Added " + task.Title
		case "rename":
			if c.Item == "" {
				if role != "Owner" {
					return nil, platform.Missing
				}
				p.Title = v["title"]
				before = "Renamed project to " + p.Title
			} else {
				task := p.Task(c.Item)
				if task == nil {
					return nil, platform.Missing
				}
				task.Title = v["title"]
				before = "Renamed item to " + task.Title
			}
		}
	case "new", "edit":
		if role != "Owner" {
			return nil, platform.Missing
		}
		if v == nil {
			label := "Edit project"
			controls := []platform.Fields{dailymodel.PlanInput("title", "Project name", "text", p.Title), dailymodel.PlanInput("goal", "Goal and acceptance criteria", "memo", p.Goal)}
			if c.Op == "new" {
				label = "New project"
				names := dailymodel.PlanValues{}
				for k := range projectsmodel.ProjectStarter {
					names[k] = k
				}
				e := dailymodel.PlanItems(a, "project", func(x platform.AppItem) error {
					var q projectsmodel.ProjectData
					if x.Owned && json.Unmarshal(x.Data, &q) == nil && q.Status == "Template" {
						names[x.ID] = "My template · " + q.Title
					}
					return nil
				})
				if e != nil {
					return nil, e
				}
				controls = append(controls, dailymodel.PlanSelect("template", "Start from", "", names, "Blank project"))
			}
			controls = append(controls, dailymodel.PlanInput("due", "Deadline", "date", p.Due), dailymodel.PlanInput("priority", "Priority", "select", p.Priority, projectsmodel.ProjectPriorities...), dailymodel.PlanInput("status", "Status", "select", p.Status, projectsmodel.ProjectStatuses...), dailymodel.PlanInput("color", "Cover", "select", p.Color, projectsmodel.ProjectColors...), dailymodel.PlanInput("icon", "Symbol or emoji", "text", p.Icon), dailymodel.PlanInput("hours", "Available work hours per week · 0 uses recorded pace", "number", fmt.Sprint(p.Hours)), dailymodel.PlanInput("repo", "GitHub or Gitea repository · HTTPS", "text", p.Repository), dailymodel.PlanInput("test", "Testing and acceptance criteria", "memo", p.TestPlan), dailymodel.PlanInput("release", "Release preferences and constraints", "memo", p.ReleasePlan))
			return dailymodel.PlanEditor(label, controls...), nil
		}
		if v["repo"] != p.Repository {
			p.AutoClose = false
			p.Delivery = nil
			p.RepoSync = ""
		}
		var valid bool
		p.Hours, valid = dailymodel.PlanNum(v["hours"], 168)
		if !valid {
			return nil, platform.Bad("Enter 0–168 whole hours per week")
		}
		p.TestPlan = v["test"]
		p.ReleasePlan = v["release"]
		if c.Op == "edit" && p.Due != v["due"] {
			p.log(a.Name, "", fmt.Sprintf("Project deadline · %s → %s", p.Due, v["due"]), 0)
		}
		p.Title, p.Goal, p.Due, p.Status, p.Priority, p.Color, p.Icon, p.Repository = v["title"], v["goal"], v["due"], v["status"], v["priority"], v["color"], v["icon"], v["repo"]
		if c.Op == "new" {
			if src := v["template"]; src != "" {
				if tasks := projectsmodel.ProjectStarter[src]; tasks != "" {
					for _, n := range strings.Split(tasks, "|") {
						t := projectsmodel.ProjectTaskNew(n)
						t.Kind = "Milestone"
						p.Tasks = append(p.Tasks, t)
					}
				} else {
					x, err := a.Get(src, false)
					var q projectsmodel.ProjectData
					if err != nil || x.Kind != "project" || !x.Owned || json.Unmarshal(x.Data, &q) != nil || q.Status != "Template" {
						return nil, platform.Missing
					}
					p.Tasks = projectsmodel.ProjectStructure(q.Tasks)
					if p.Goal == "" {
						p.Goal = q.Goal
					}
				}
			}
			before = "Created project"
		}
	case "template":
		if role != "Owner" {
			return nil, platform.Missing
		}
		if v == nil {
			return dailymodel.PlanEditor("Save reusable template", dailymodel.PlanInput("name", "Name", "text", title+" template")), nil
		}
		q := projectsmodel.ProjectNew()
		q.Title = v["name"]
		q.Goal = p.Goal
		q.Color = p.Color
		q.Icon = p.Icon
		q.Status = "Template"
		q.Tasks = projectsmodel.ProjectStructure(p.Tasks)
		if err := q.Validate(); err != nil {
			return nil, err
		}
		_, e := a.Save(platform.AppItem{Kind: "project", Audience: "private"}, q)
		return nil, e
	case "share":
		if role != "Owner" {
			return nil, platform.Missing
		}
		delete(people, a.ID)
		if v == nil {
			return dailymodel.PlanEditor("Manage project access", dailymodel.PlanSelect("member", "Household member", "", people, "Choose a member"), dailymodel.PlanInput("role", "Project role", "select", "Viewer", "Viewer", "Contributor", "Editor", "Remove access")), nil
		}
		person := v["member"]
		newRole := v["role"]
		if people[person] == "" || !slices.Contains([]string{"Viewer", "Contributor", "Editor", "Remove access"}, newRole) {
			return nil, platform.Bad("Choose a household member and role")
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
			return nil, platform.Missing
		}
		if v == nil {
			preference := "Keep task status"
			if p.AutoClose {
				preference = "Mark tasks done"
			}
			return dailymodel.PlanEditor("Sync public repository", dailymodel.PlanInput("page", "Issue page · up to 100 records per page", "number", "1"), dailymodel.PlanInput("detail", "Also refresh delivery activity", "select", "Yes", "Yes", "No"), dailymodel.PlanInput("close", "When imported issues close", "select", preference, "Keep task status", "Mark tasks done")), nil
		}
		var e error
		p.AutoClose = v["close"] == "Mark tasks done"
		page, ok := dailymodel.PlanNum(v["page"], 10000)
		if !ok || page < 1 {
			return nil, platform.Bad("Enter the issue page number")
		}
		before, e = p.syncRepo(a, p.AutoClose, v["detail"] == "Yes", page)
		if e != nil {
			return nil, e
		}
	case "checklist":
		t := p.Task(c.Item)
		if t == nil || t.Checklist == "" {
			return nil, platform.Missing
		}
		entries := strings.Split(t.Checklist, "\n")
		if len(entries) > 32 {
			return nil, platform.Bad("Use up to 32 checklist steps or edit the full text")
		}
		form := []platform.Fields{}
		for i, entry := range entries {
			key := strconv.Itoa(i)
			state := "Pending"
			if strings.HasPrefix(entry, "[x]") {
				state = "Done"
			}
			label := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(entry, "[x]"), "[ ]"))
			form = append(form, dailymodel.PlanInput(key, label, "select", state, "Pending", "Done"))
			flag := "[ ] "
			if v[key] == "Done" {
				flag = "[x] "
			}
			entries[i] = flag + label
		}
		if v == nil {
			return dailymodel.PlanEditor("Checklist · "+t.Title, form...), nil
		}
		t.Checklist = strings.Join(entries, "\n")
		before = "Updated checklist · " + t.Title
	case "item", "idea":
		t := projectsmodel.ProjectTaskNew("")
		if c.Item != "" {
			old := p.Task(c.Item)
			if old == nil {
				return nil, platform.Missing
			}
			t = *old
		} else if c.Op == "idea" {
			t.Kind = "Idea"
			t.Stage = "Backlog"
		}
		if v == nil {
			return p.itemEditor(t, people), nil
		}
		if v["person"] != "" && p.Role(v["person"]) == "" {
			return nil, platform.Bad("Add this person to the project first")
		}
		if v["reviewer"] != t.Reviewer && role != "Owner" && t.Reviewer != "" {
			return nil, platform.Bad("Only the project owner can change an assigned reviewer")
		}
		if id := v["reviewer"]; id != "" && (p.Role(id) == "" || p.Role(id) == "Viewer") {
			return nil, platform.Bad("Choose an active reviewer with contributor or editor access")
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
		n, ok := dailymodel.PlanNum(v["minutes"], 600000)
		if !ok {
			return nil, platform.Bad("Use whole minutes")
		}
		t.SetDeadline(v)
		t.WorkWeek, t.Weekdays, t.Holidays = v["workWeek"], v["weekdays"], v["holidays"]
		var err error
		t.Interval, err = strconv.Atoi(v["interval"])
		if err != nil && v["interval"] != "" {
			return nil, platform.Bad("Enter a whole number of days")
		}
		t.Title, t.Description, t.Start, t.Due, t.Assignee, t.Priority, t.Kind, t.Category, t.Minutes = v["title"], v["description"], v["start"], v["due"], v["person"], v["priority"], v["kind"], v["category"], n
		t.Branch, t.Commit = v["branch"], v["commit"]
		t.Dependency, t.Parent, t.Checklist, t.Link, t.Repeat = v["after"], v["parent"], v["check"], v["link"], v["repeat"]
		if old := p.Task(t.ID); old != nil && old.Stage != "Done" && (old.Repeat != "Never" || old.Future != nil) {
			if old.Future != nil && old.Future.Links != nil && old.Future.Links.Reviewer != "" && old.Future.Links.Reviewer != t.Reviewer && role != "Owner" && v["scope"] != "Only this occurrence" {
				return nil, platform.Bad("Only the project owner can change a future reviewer")
			}
			switch v["scope"] {
			case "Only this occurrence":
				if t.Future == nil {
					t.Future = old.Schedule()
				}
			case "Future occurrences only":
				if t.Stage != v["stage"] || t.Start != old.Start {
					return nil, platform.Bad("Stage and start date apply to the active occurrence")
				}
				futureCopy := p.ProjectData
				futureCopy.Tasks = slices.Clone(p.Tasks)
				*futureCopy.Task(t.ID) = t
				if err := futureCopy.Validate(); err != nil {
					return nil, err
				}
				if !t.ValidSchedule() || strings.TrimSpace(t.Title) == "" || len(t.Title) > 380 || len(t.Category) > 150 || !slices.Contains(projectsmodel.ProjectPriorities, t.Priority) || !dailymodel.PlanDate(t.Due) {
					return nil, platform.Bad("Review the future schedule and title")
				}
				future := t.Schedule()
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
			*p.Task(t.ID) = t
			before = "Updated " + t.Title
		}
		c.Item = t.ID
		if e := p.Stage(p.Task(t.ID), v["stage"]); e != nil {
			return nil, e
		}
	case "inline", "bulk":
		ids := []string{c.Item}
		if c.Op == "bulk" {
			ids = strings.Split(v["items"], ",")
		}
		if len(ids) == 0 || len(ids) > 100 {
			return nil, platform.Bad("Choose up to 100 tasks")
		}
		for _, id := range ids {
			task := p.Task(id)
			if task == nil || !task.Work() {
				return nil, platform.Missing
			}
			if _, ok := v["due"]; ok {
				task.SetDeadline(v)
			}
			if v["priority"] != "" {
				task.Priority = v["priority"]
			}
			if v["stage"] != "" {
				if e := p.Stage(task, v["stage"]); e != nil {
					return nil, e
				}
			}
		}
		before = fmt.Sprintf("Updated %d tasks", len(ids))
	case "stage", "move":
		t := p.Task(c.Item)
		if t == nil {
			return nil, platform.Missing
		}
		if c.Op == "stage" && v == nil {
			return dailymodel.PlanEditor(t.Title, dailymodel.PlanInput("stage", "Status", "select", t.Stage, projectsmodel.ProjectStages...)), nil
		}
		next := v["stage"]
		if c.Op == "move" {
			next = c.Key
		}
		if e := p.Stage(t, next); e != nil {
			return nil, e
		}
		before = p.Task(c.Item).Title + " → " + next
		if c.Op == "move" {
			if err := p.PlaceCard(c.Item, v["before"]); err != nil {
				return nil, err
			}
		}
	case "comment", "time":
		t := p.Task(c.Item)
		if t == nil {
			return nil, platform.Missing
		}
		if v == nil {
			controls := []platform.Fields{dailymodel.PlanInput("note", "Progress, feedback or decision", "memo", "")}
			if c.Op == "time" {
				controls = append(controls, dailymodel.PlanInput("minutes", "Additional minutes", "number", ""), dailymodel.PlanInput("stage", "Status", "select", t.Stage, projectsmodel.ProjectStages...))
			}
			controls = append(controls, dailymodel.PlanSelect("mention", "Notify a member", "", p.members(people), "No mention"))
			return dailymodel.PlanEditor(t.Title, controls...), nil
		}
		minutes := 0
		if c.Op == "time" {
			n, ok := dailymodel.PlanNum(v["minutes"], 1440)
			if !ok {
				return nil, platform.Bad("Enter up to one day of work")
			}
			minutes = n
			t.Logged += n
			if e := p.Stage(t, v["stage"]); e != nil {
				return nil, e
			}
		}
		if minutes == 0 && v["note"] == "" {
			return nil, platform.Bad("Add some progress or a note")
		}
		recipient = v["mention"]
		if recipient != "" && p.Role(recipient) == "" {
			return nil, platform.Missing
		}
		p.log(a.Name, t.ID, fmt.Sprintf("%s · %d min · %s", t.Title, minutes, v["note"]), minutes)
		before = ""
	case "focus":
		return p.startFocus(a, r, *c)
	default:
		return nil, platform.Bad("Choose a project action")
	}
	if t := p.Task(c.Item); t != nil && t.Stage == "Review" && t.Reviewer != "" && c.Op != "comment" && c.Op != "rename" {
		recipient = t.Reviewer
	}
	if before != "" {
		p.log(a.Name, c.Item, before, 0)
	}
	if e := p.Persist(a); e != nil {
		return nil, e
	}
	if recipient != "" && recipient != a.ID {
		member := a
		member.ID = recipient
		if e := activitypkg.Notice(member, "project-activity", p.X.ID+"."+time.Now().UTC().Format("2006010215")); e != nil {
			return nil, e
		}
	}
	c.ID = p.X.ID
	return nil, nil
}

func (p ProjectRecord) members(people dailymodel.PlanValues) dailymodel.PlanValues {
	names := dailymodel.PlanValues{}
	for id, name := range people {
		if p.Role(id) != "" {
			names[id] = name
		}
	}
	return names
}

func (p ProjectRecord) itemEditor(t projectsmodel.ProjectTask, people dailymodel.PlanValues) platform.Fields {
	options := dailymodel.PlanValues{}
	for _, q := range p.Tasks {
		if q.ID != t.ID && q.Work() {
			options[q.ID] = q.Title
		}
	}
	label := "Edit item"
	if t.Title == "" {
		label = "New " + strings.ToLower(t.Kind)
	}
	reviewers := p.members(people)
	for id := range reviewers {
		if p.Role(id) == "Viewer" {
			delete(reviewers, id)
		}
	}
	controls := []platform.Fields{dailymodel.PlanInput("title", "Title", "text", t.Title), dailymodel.PlanInput("kind", "Type", "select", t.Kind, projectsmodel.ProjectKinds...), dailymodel.PlanInput("description", "Description, requirements, reasoning and alternatives", "memo", t.Description), dailymodel.PlanInput("stage", "Stage", "select", t.Stage, projectsmodel.ProjectStages...), dailymodel.PlanInput("priority", "Priority", "select", t.Priority, projectsmodel.ProjectPriorities...), dailymodel.PlanInput("start", "Start", "date", t.Start), dailymodel.PlanInput("due", "Due", "date", t.Due), dailymodel.PlanInput("dueTime", "Optional deadline time", "time", t.DueTime), dailymodel.PlanInput("dueZone", "Deadline time zone", "text", t.DueZone), dailymodel.PlanInput("minutes", "Estimate · minutes", "number", strconv.Itoa(t.Minutes)), dailymodel.PlanSelect("person", "Assigned to", t.Assignee, p.members(people), "Unassigned"), dailymodel.PlanSelect("reviewer", "Approval required from", t.Reviewer, reviewers, "No approval needed"), dailymodel.PlanSelect("parent", "Parent or target release", t.Parent, options, "None"), dailymodel.PlanSelect("after", "Depends on", t.Dependency, options, "None"), dailymodel.PlanInput("repeat", "Repeats", "select", t.Repeat, projectsmodel.ProjectRepeats...), dailymodel.PlanInput("weekdays", "Selected weekdays · 1 Monday to 7 Sunday", "text", t.Weekdays), dailymodel.PlanInput("workWeek", "Working days · 12345 by default", "text", t.WorkWeek), dailymodel.PlanInput("holidays", "Holidays · YYYY-MM-DD separated by commas", "memo", t.Holidays), dailymodel.PlanInput("interval", "Days after completion", "number", strconv.Itoa(t.Interval)), dailymodel.PlanInput("check", "Checklist · one step per line", "memo", t.Checklist), dailymodel.PlanInput("category", "Category and complexity", "text", t.Category), dailymodel.PlanInput("link", "Attachment or document · HTTPS link", "text", t.Link), dailymodel.PlanInput("branch", "Repository branch", "text", t.Branch), dailymodel.PlanInput("commit", "Commit hash", "text", t.Commit)}
	if t.Stage != "Done" && (t.Repeat != "Never" || t.Future != nil) {
		mode := "This and future occurrences"
		if t.Future != nil {
			mode = "Only this occurrence"
		}
		controls = slices.Insert(controls, 1, dailymodel.PlanInput("scope", "Repeating task edits", "select", mode, "This and future occurrences", "Only this occurrence", "Future occurrences only"))
	}
	return dailymodel.PlanEditor(label, controls...)
}

func (p ProjectRecord) brief(selected string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n\nDeadline %s · %s priority\n", p.Title, p.Goal, p.Due, p.Priority)
	for _, t := range p.Tasks {
		if selected != "" && t.ID != selected && t.Kind != "Decision" && t.Kind != "Requirement" && t.Parent != selected {
			continue
		}
		fmt.Fprintf(&b, "\n## %s · %s\n%s\n%s\n%s\n", t.Kind, t.Title, t.Description, t.Checklist, t.Link)
		if q := p.Task(t.Dependency); q != nil {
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
func (p *ProjectRecord) removeWork(id string) {
	p.Tasks = slices.DeleteFunc(p.Tasks, func(t projectsmodel.ProjectTask) bool { return t.ID == id })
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
	p.Focus = slices.DeleteFunc(p.Focus, func(f projectsmodel.ProjectFocus) bool { return f.Task == id })
}
