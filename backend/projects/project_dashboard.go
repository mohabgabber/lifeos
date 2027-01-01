package projects

import (
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

func projectDashboard(a platform.AppRequest, r *http.Request, c dailymodel.PlanCommand, people dailymodel.PlanValues) (any, error) {
	now := time.Now().UTC()
	if c.Zone != "" && c.Zone != "Local" && len(c.Zone) < 96 {
		if loc, e := time.LoadLocation(c.Zone); e == nil {
			now = now.In(loc)
		}
	}
	today := now.Format(time.DateOnly)
	page := dailymodel.PlanPage{Tab: c.Tab, Title: "Make room for progress", Sub: "Choose a first step or pick up where you left off.", Actions: []dailymodel.PlanAction{{Label: "New project", Op: "new"}}, Empty: "Create your first project from a template or a blank page."}
	window := 30
	if c.Tab == "Home" && c.ID == "" {
		pref, e := a.Personal("availability", "focus")
		if e != nil {
			return nil, e
		}
		if pref.Version > 0 {
			if e = json.Unmarshal(pref.Data, &window); e != nil {
				return nil, e
			}
		}
		page.Actions = append(page.Actions, dailymodel.PlanAction{Label: fmt.Sprintf("Time available · %d min", window), Op: "window"})
	}
	var projects []ProjectRecord
	layouts := map[string]string{}
	if e := dailymodel.PlanItems(a, "layout", func(x platform.AppItem) error {
		if x.Owned {
			var v string
			if json.Unmarshal(x.Data, &v) == nil {
				layouts[x.Parent] = v
			}
		}
		return nil
	}); e != nil {
		return nil, e
	}
	if e := dailymodel.PlanItems(a, "project", func(x platform.AppItem) error {
		p := ProjectRecord{X: x, view: layouts[x.ID]}
		if e := json.Unmarshal(x.Data, &p.ProjectData); e != nil {
			return e
		}
		if p.Role(a.ID) != "" {
			projects = append(projects, p)
		}
		return nil
	}); e != nil {
		return nil, e
	}
	if err := creditProjectFocus(a, r, projects); err != nil {
		return nil, err
	}
	active, due, blocked, week := 0, 0, 0, 0
	statuses := map[string]int{}
	for _, p := range projects {
		statuses[p.Status]++
		if p.Status == "Active" && p.Edit(a.ID) {
			label := p.Title
			if p.X.Audience != "private" {
				label += " · Shared"
			}
			page.Targets = append(page.Targets, p.act(label, "quickTask", ""))
		}
	}
	best := -1
	var pick dailymodel.PlanCard
	if c.Tab == "My tasks" {
		page.Title = "My tasks"
		page.Empty = "You're caught up."
	}
	if c.Tab == "Inbox" {
		page.Title = "Ideas and reviews"
		page.Empty = "Capture ideas from a project or move a task into Review."
	}
	if c.Tab == "Projects" {
		page.Title = "All projects"
	}
	if c.Tab == "Insights" {
		page.Title = "The last seven days"
		page.Sub = "Forecasts use throughput and logged effort. Ranges show the effect of ±20% on delivery time."
	}
	for _, p := range projects {
		if p.X.ID == c.ID {
			return p.detail(a, c, people, now), nil
		}
		s := p.Counts(now)
		note := fmt.Sprintf("%d of %d complete · %d blocked · %d overdue", s.Done, s.Tasks, s.Blocked, s.Overdue)
		if p.Due != "" {
			note += "\nDue " + p.Due
		}
		card := dailymodel.PlanCard{Title: p.Icon + " " + p.Title, Tag: p.Priority, Tone: p.Color, Progress: dailymodel.PlanBar(s.Done, s.Tasks), Detail: note, Actions: []dailymodel.PlanAction{p.act("Open", "open", "")}}
		if p.X.Owned {
			rename := p.act(p.Title, "rename", "")
			card.Rename = &rename
		}
		if p.Edit(a.ID) {
			card.Actions = append(card.Actions, p.act("Capture idea", "idea", ""))
		}
		if c.Tab == "Projects" {
			page.Add(p.Status, card)
		}
		if p.Status != "Active" {
			continue
		}
		active++
		week += s.Week
		due += s.Overdue
		blocked += s.Blocked
		if c.Tab == "Home" {
			page.Add("Active projects", card)
		}
		if c.Tab == "Insights" {
			card.Detail = fmt.Sprintf("%d min logged this week · %d complete · %d added\n%d min total / %d estimated · %d postponements\n%s\n%s", s.Week, s.Finished, s.Added, s.Logged, s.Estimated, s.Postponed, note, s.Forecast(now, p.Due))
			card.Detail += fmt.Sprintf("\nPrior week · %d minutes · %d complete · %d min estimated remaining", s.LastMinutes, s.LastFinished, s.Remaining)
			card.Actions = append(card.Actions, p.act("Budget and actuals", "budget", ""))
			page.Add("Weekly review", card)
		}
		for _, t := range p.Tasks {
			if t.Stage == "Done" {
				continue
			}
			mine := t.Assignee == a.ID || t.Assignee == "" && p.X.Owned
			row := p.card(t, a.ID, people)
			row.Detail = p.Title + "\n" + row.Detail
			row.Actions = append([]dailymodel.PlanAction{p.act("Project", "open", "")}, row.Actions...)
			if c.Tab == "Inbox" && (t.Kind == "Idea" || t.Stage == "Review" || t.Assignee == a.ID && t.Stage == "Ready") {
				page.Add(p.Title, row)
			}
			if mine && t.Work() && c.Tab == "My tasks" {
				page.Add(p.Title, row)
			}
			if mine && c.Tab == "Insights" {
				score, why := p.Rank(t, now, window)
				if score >= 0 {
					remaining := max(t.Minutes-t.Logged, 0)
					if s.HistoricalCount >= 3 && remaining > 0 && remaining <= s.HistoricalWork/s.HistoricalCount {
						score += 2
						why += fmt.Sprintf(" · within your typical %d min task", s.HistoricalWork/s.HistoricalCount)
					}
					if s.Capacity > 0 && s.Remaining > s.Capacity && remaining > 0 && remaining <= window {
						score += 2
						why += " · quick win in a full week"
					}
					if t.Postponed >= 2 {
						score += 2
						why += fmt.Sprintf(" · moved %d times", t.Postponed)
					}
					if t.Stage == "Review" && t.Reviewer != "" && t.Reviewer != a.ID {
						score = -1
					}
				}
				if score > best {
					best = score
					pick = row
					pick.Detail = p.Title + " · " + why
				}
				if t.Work() && (p.Blocked(t) || t.Due != "" && t.Due <= today) {
					page.Add("Needs attention", row)
				}
			}
		}
	}
	if c.ID != "" {
		return nil, platform.Missing
	}
	if c.Tab == "Home" {
		projectToday(&page, projects, a.ID, people, now)
	}
	if best >= 0 {
		page.Groups = append([]dailymodel.PlanGroup{{Name: "Suggested next", Rows: []dailymodel.PlanCard{pick}}}, page.Groups...)
	}
	page.Stats = []dailymodel.PlanCard{dailymodel.PlanStat("Active", active), dailymodel.PlanStat("Overdue", due), dailymodel.PlanStat("Blocked", blocked), dailymodel.PlanStat("Minutes this week", week)}
	if c.Tab == "Projects" {
		page.Stats = nil
		for _, status := range projectsmodel.ProjectStatuses {
			page.Stats = append(page.Stats, dailymodel.PlanStat(status, statuses[status]))
		}
	}
	return page, nil
}

func (p ProjectRecord) card(t projectsmodel.ProjectTask, me string, people dailymodel.PlanValues) dailymodel.PlanCard {
	details := []string{}
	if t.Due != "" {
		details = append(details, "Due "+t.DeadlineLabel())
	}
	if t.Minutes+t.Logged > 0 {
		details = append(details, fmt.Sprintf("%d / %d min", t.Logged, t.Minutes))
	}
	if t.Reviewer != "" {
		details = append(details, "Approval · "+people[t.Reviewer])
	}
	if t.Assignee != "" {
		details = append(details, people[t.Assignee])
	}
	if q := p.Task(t.Parent); q != nil {
		details = append(details, "In "+q.Title)
	}
	if q := p.Task(t.Dependency); q != nil {
		details = append(details, "After "+q.Title)
	}
	if t.Branch != "" {
		details = append(details, "Branch "+t.Branch)
	}
	if t.Commit != "" {
		details = append(details, "Commit "+t.Commit)
	}
	if t.Category != "" {
		details = append(details, t.Category)
	}
	row := dailymodel.PlanCard{Private: p.X.Owned && p.X.Audience == "private", Title: t.Title, Tone: p.Color, Tag: t.Kind + " · " + t.Priority + " · " + t.Stage, Detail: strings.TrimSpace(strings.Join(details, " · ") + "\n" + t.Description + "\n" + t.Checklist)}
	if t.Work() {
		row.TaskKey = platform.Digest("project-task/" + p.X.ID + "/" + t.ID)
	}
	if p.Blocked(t) {
		row.Tone = "Rose"
		row.Tag = "Blocked · " + row.Tag
	}
	if p.Edit(me) {
		rename := p.act(t.Title, "rename", t.ID)
		row.Rename = &rename
		row.Stage = t.Stage
		if t.Work() {
			row.Due, row.DueTime, row.DueZone, row.Priority = t.Due, t.DueTime, t.DueZone, t.Priority
			for _, child := range p.Tasks {
				if child.Parent == t.ID && child.Work() {
					row.Children = append(row.Children, platform.Fields{"title": child.Title, "done": child.Stage == "Done"})
				}
			}
		}
		if t.Work() {
			switch {
			case t.Stage == "Done":
				row.NextStage = "Ready"
			case p.Blocked(t):
			case t.Reviewer == "":
				row.NextStage = "Done"
			case t.Stage != "Review":
				row.NextStage = "Review"
			}
		}
		row.Actions = []dailymodel.PlanAction{p.act("Edit", "item", t.ID)}
		if t.Work() {
			row.Actions = append(row.Actions, p.act("Change stage", "stage", t.ID), p.act("Log progress", "time", t.ID), p.act("Start focus", "focus", t.ID), p.act("Schedule in Daily", "schedule", t.ID))
		}
		row.Actions = append(row.Actions, p.act("Copy brief", "brief", t.ID))
	}
	if t.Checklist != "" && p.Edit(me) {
		row.Actions = append(row.Actions, p.act("Checklist", "checklist", t.ID))
	}
	if t.Stage == "Review" && t.Reviewer == me {
		row.Actions = append([]dailymodel.PlanAction{p.act("Review", "review", t.ID)}, row.Actions...)
	}
	if t.Kind == "Milestone" {
		row.Actions = append(row.Actions, p.act("My milestone finances", "budget", t.ID))
	}
	if p.Role(me) != "Viewer" {
		row.Actions = append(row.Actions, p.act("Comment", "comment", t.ID))
	}
	if p.Role(me) != "Viewer" {
		row.Actions = append(row.Actions, p.act("Attach a file", "attach", t.ID))
	}
	for _, f := range p.Attachments {
		if f.Task != t.ID {
			continue
		}
		action := p.act("Download · "+f.Name, "download", t.ID)
		action.Key = f.ID
		row.Actions = append(row.Actions, action)
		if p.X.Owner == me || f.Owner == me {
			action.Op = "detach"
			action.Label = "Remove · " + f.Name
			row.Actions = append(row.Actions, action)
		}
	}
	if t.Link != "" {
		row.Actions = append(row.Actions, dailymodel.PlanAction{Label: "Open attachment", Op: "link", Key: t.Link})
	}
	if p.Repository != "" {
		base := strings.TrimSuffix(p.Repository, "/")
		if t.Branch != "" && !strings.Contains(t.Branch, "..") {
			prefix := "/src/branch/"
			if u, e := url.Parse(base); e == nil && strings.EqualFold(u.Host, "github.com") {
				prefix = "/tree/"
			}
			row.Actions = append(row.Actions, dailymodel.PlanAction{Label: "View branch", Op: "link", Key: base + prefix + url.PathEscape(t.Branch)})
		}
		if t.Commit != "" {
			row.Actions = append(row.Actions, dailymodel.PlanAction{Label: "View commit", Op: "link", Key: base + "/commit/" + t.Commit})
		}
	}
	if t.Work() && p.Edit(me) {
		action := p.act("Delete "+strings.ToLower(t.Kind), "deleteItem", t.ID)
		row.Actions = append(row.Actions, action)
	}
	return row
}

func (p ProjectRecord) detail(a platform.AppRequest, c dailymodel.PlanCommand, people dailymodel.PlanValues, now time.Time) dailymodel.PlanPage {
	view := c.View
	if view == "" {
		view = p.view
	}
	views := append(slices.Clone(projectsmodel.ProjectViews), "Knowledge", "Activity", "Team")
	if p.Repository != "" {
		views = append(views, "Delivery")
	}
	if !slices.Contains(views, view) {
		view = "Board"
	}
	s := p.Counts(now)
	page := dailymodel.PlanPage{Cacheable: p.X.Owned && p.X.Audience == "private" && !a.Protected && !a.Restricted, ID: p.X.ID, Title: p.Icon + " " + p.Title, Sub: strings.TrimSpace(p.Goal + "\n" + s.Forecast(now, p.Due)), Tab: c.Tab, View: view, Views: views, Layout: view, Empty: "Nothing here yet. Add an item or choose another view.", Stats: []dailymodel.PlanCard{dailymodel.PlanStat("Done", fmt.Sprintf("%d/%d", s.Done, s.Tasks)), dailymodel.PlanStat("Blocked", s.Blocked), dailymodel.PlanStat("Overdue", s.Overdue), dailymodel.PlanStat("Minutes logged", s.Logged)}}
	if p.Edit(a.ID) {
		page.Targets = []dailymodel.PlanAction{p.act(p.Title, "quickTask", "")}
		page.Actions = []dailymodel.PlanAction{p.act("Add item", "item", ""), p.act("Capture idea", "idea", ""), p.act("Copy brief", "brief", ""), p.act("Export structure", "export", ""), p.act("Recycle bin", "projectBin", "")}
	}
	if p.X.Owned {
		page.Actions = append(page.Actions, p.act("Edit project", "edit", ""), p.act("Access", "share", ""), p.act("Save template", "template", ""))
		if p.Repository != "" {
			page.Actions = append(page.Actions, p.act("Sync issues", "sync", ""))
		}
	}
	page.Actions = append(page.Actions, p.act("My project finances", "budget", ""))
	for _, file := range p.Attachments {
		if file.Task != "" {
			continue
		}
		action := p.act("Download · "+file.Name, "download", "")
		action.Key = file.ID
		page.Actions = append(page.Actions, action)
		if p.X.Owned || file.Owner == a.ID {
			action.Label = "Remove · " + file.Name
			action.Op = "detach"
			page.Actions = append(page.Actions, action)
		}
	}
	switch view {
	case "Delivery":
		page.Empty = "The project owner can sync the public repository to load activity."
		if p.RepoSync != "" {
			page.Sub += "\nLast refresh · " + p.RepoSync
		}
		for _, v := range p.Delivery {
			row := dailymodel.PlanCard{Title: v.Title, Tag: v.State, Detail: v.Date}
			if v.URL != "" && dailymodel.PlanLink(v.URL) {
				row.Actions = []dailymodel.PlanAction{{Label: "View on host", Op: "link", Key: v.URL}}
			}
			page.Add(v.Kind, row)
		}
		return page
	case "Team":
		for id, name := range p.members(people) {
			count, work := 0, 0
			for _, t := range p.Tasks {
				if t.Assignee == id && t.Work() && t.Stage != "Done" {
					count++
					work += max(0, t.Minutes-t.Logged)
				}
			}
			page.Add("Members", dailymodel.PlanCard{Title: name, Tag: p.Role(id), Detail: fmt.Sprintf("%d open · %d min remaining", count, work)})
		}
		return page
	case "Activity":
		for i := len(p.Log) - 1; i >= 0; i-- {
			l := p.Log[i]
			page.Add("Activity", dailymodel.PlanCard{Title: l.Person + " · " + l.At, Detail: l.Text})
		}
		return page
	case "Board":
		for _, s := range projectsmodel.ProjectStages {
			page.Groups = append(page.Groups, dailymodel.PlanGroup{Name: s, Drop: s, Rows: []dailymodel.PlanCard{}})
		}
	}
	first, last := dailymodel.PlanDateStr(now), dailymodel.PlanDateStr(now)
	for _, t := range p.Tasks {
		if t.Start != "" && t.Start < first {
			first = t.Start
		}
		if t.Due > last {
			last = t.Due
		}
		if t.Due != "" && t.Due < first {
			first = t.Due
		}
	}
	if view == "Gantt" || view == "Roadmap" {
		page.Sub += "\n" + first + " → " + last
	}
	for _, t := range p.Tasks {
		if view == "Knowledge" {
			if t.Work() {
				continue
			}
		} else if !t.Work() && t.Kind != "Idea" {
			continue
		}
		row := p.card(t, a.ID, people)
		group := "Items"
		switch view {
		case "Board":
			group = t.Stage
			row.Drag = p.Edit(a.ID)
		case "Calendar":
			group = t.Due
			if group == "" {
				group = "Unscheduled"
			}
		case "Gantt", "Roadmap":
			if view == "Roadmap" && t.Kind != "Milestone" && t.Kind != "Release" && t.Kind != "Subproject" {
				continue
			}
			group = "Unscheduled"
			if t.Due != "" {
				group = "Timeline"
				day := func(dt string) int { d, _ := time.Parse(time.DateOnly, dt); return int(d.Unix() / 86400) }
				span := day(last) - day(first) + 1
				start := day(t.Due)
				if t.Start != "" {
					start = day(t.Start)
				}
				row.Offset = float64(start-day(first)) / float64(span)
				row.Progress = dailymodel.PlanBar(day(t.Due)-start+1, span)
			}
		case "Progress":
			row.Progress = dailymodel.PlanBar(t.Logged, t.Minutes)
			group = "Time against estimate"
			if t.Stage == "Done" {
				group = "Completed"
			}
		case "Knowledge":
			group = t.Kind
		}
		page.Add(group, row)
	}
	if view == "Calendar" {
		sort.Slice(page.Groups, func(i, j int) bool { return page.Groups[i].Name < page.Groups[j].Name })
	}
	return page
}
