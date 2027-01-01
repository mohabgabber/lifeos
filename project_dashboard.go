package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

type projectCounts struct{ Capacity, Tasks, Done, Blocked, Overdue, Estimated, Remaining, Logged, Week, Added, Postponed, Finished, LastFinished, LastMinutes, HistoricalWork, HistoricalCount int }

func (p projectData) counts(now time.Time) projectCounts {
	s := projectCounts{Capacity: p.Hours * 60}
	week := planDateStr(now.AddDate(0, 0, -6))
	prior := planDateStr(now.AddDate(0, 0, -13))
	for _, t := range p.Tasks {
		if !t.work() {
			continue
		}
		s.Tasks++
		s.Logged += t.Logged
		s.Estimated += t.Minutes
		s.Postponed += t.Postponed
		if t.Stage == "Done" {
			s.Done++
			if t.Completed >= week {
				s.Finished++
			} else if t.Completed >= prior {
				s.LastFinished++
			}
			if t.Logged > 0 {
				s.HistoricalWork += t.Logged
				s.HistoricalCount++
			}
			continue
		}
		s.Remaining += max(0, t.Minutes-t.Logged)
		if p.blocked(t) {
			s.Blocked++
		}
		if t.Due != "" && t.Due < planDateStr(now) {
			s.Overdue++
		}
	}
	for _, e := range p.Log {
		if e.At >= prior && e.At < week {
			s.LastMinutes += e.Minutes
		}
		if e.At >= week {
			s.Week += e.Minutes
			if strings.HasPrefix(e.Text, "Added ") {
				s.Added++
			}
		}
	}
	return s
}
func (s projectCounts) forecast(now time.Time, due string) string {
	if s.Tasks == s.Done && s.Tasks != 0 {
		return "All work complete"
	}
	if s.Finished == 0 || s.Tasks == 0 {
		return "Waiting for completed work to estimate delivery"
	}
	days := float64(s.Tasks-s.Done) * 7 / float64(s.Finished)
	if s.Week > 0 {
		days = math.Max(days, float64(s.Remaining)*7/float64(s.Week))
	}
	if s.Capacity > 0 {
		days = math.Max(days, float64(s.Remaining)*7/float64(s.Capacity))
	}
	estimate := func(scale float64) string { return planDateStr(now.AddDate(0, 0, int(math.Ceil(days*scale)))) }
	label := "At this week's pace · " + estimate(.8) + " to " + estimate(1.2)
	if s.Blocked > 0 {
		label += fmt.Sprintf(" · %d blocked, subject to delays", s.Blocked)
	}
	if due != "" && estimate(1.2) > due {
		label += " · Deadline at risk"
	}
	return label
}
func (p projectData) rank(t projectTask, now time.Time, window int) (int, string) {
	if t.Stage == "Done" || !t.work() || p.blocked(t) || t.Start > planDateStr(now) {
		return -1, ""
	}
	score := map[string]int{"Low": 1, "Normal": 3, "High": 7, "Urgent": 12}[t.Priority]
	score += map[string]int{"Normal": 1, "High": 2, "Urgent": 4}[p.Priority]
	why := []string{t.Priority + " priority"}
	if t.Stage == "Doing" {
		score += 3
		why = append(why, "in progress")
	}
	if d, e := time.Parse(time.DateOnly, t.Due); e == nil && d.Before(now.AddDate(0, 0, 7)) {
		score += 10
		why = append(why, "due "+t.Due)
	}
	count := 0
	for _, q := range p.Tasks {
		if q.Dependency == t.ID && q.Stage != "Done" {
			count++
		}
	}
	if count > 0 {
		score += count * 5
		why = append(why, fmt.Sprintf("unblocks %d", count))
	}
	remaining := max(0, t.Minutes-t.Logged)
	if t.Minutes > 0 && remaining > window {
		score -= 3
		why = append(why, fmt.Sprintf("%d min left · start with %d", remaining, window))
	}
	if remaining > 0 && remaining <= window {
		score += 7
		why = append(why, fmt.Sprintf("fits %d min", window))
	}
	return score, strings.Join(why, " · ")
}
func projectDashboard(a appRequest, r *http.Request, c planCommand, people planValues) (any, error) {
	now := time.Now().UTC()
	if c.Zone != "" && c.Zone != "Local" && len(c.Zone) < 96 {
		if loc, e := time.LoadLocation(c.Zone); e == nil {
			now = now.In(loc)
		}
	}
	today := now.Format(time.DateOnly)
	page := planPage{Tab: c.Tab, Title: "Make room for progress", Sub: "Choose a first step or pick up where you left off.", Actions: []planAction{{Label: "New project", Op: "new"}}, Empty: "Create your first project from a template or a blank page."}
	window := 30
	if c.Tab == "Home" && c.ID == "" {
		pref, e := a.personal("availability", "focus")
		if e != nil {
			return nil, e
		}
		if pref.Version > 0 {
			if e = json.Unmarshal(pref.Data, &window); e != nil {
				return nil, e
			}
		}
		page.Actions = append(page.Actions, planAction{Label: fmt.Sprintf("Time available · %d min", window), Op: "window"})
	}
	var projects []projectRecord
	layouts := map[string]string{}
	if e := planItems(a, "layout", func(x appItem) error {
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
	if e := planItems(a, "project", func(x appItem) error {
		p := projectRecord{x: x, view: layouts[x.ID]}
		if e := json.Unmarshal(x.Data, &p.projectData); e != nil {
			return e
		}
		if p.role(a.ID) != "" {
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
		if p.Status == "Active" && p.edit(a.ID) {
			label := p.Title
			if p.x.Audience != "private" {
				label += " · Shared"
			}
			page.Targets = append(page.Targets, p.act(label, "quickTask", ""))
		}
	}
	best := -1
	var pick planCard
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
		if p.x.ID == c.ID {
			return p.detail(a, c, people, now), nil
		}
		s := p.counts(now)
		note := fmt.Sprintf("%d of %d complete · %d blocked · %d overdue", s.Done, s.Tasks, s.Blocked, s.Overdue)
		if p.Due != "" {
			note += "\nDue " + p.Due
		}
		card := planCard{Title: p.Icon + " " + p.Title, Tag: p.Priority, Tone: p.Color, Progress: planBar(s.Done, s.Tasks), Detail: note, Actions: []planAction{p.act("Open", "open", "")}}
		if p.x.Owned {
			rename := p.act(p.Title, "rename", "")
			card.Rename = &rename
		}
		if p.edit(a.ID) {
			card.Actions = append(card.Actions, p.act("Capture idea", "idea", ""))
		}
		if c.Tab == "Projects" {
			page.add(p.Status, card)
		}
		if p.Status != "Active" {
			continue
		}
		active++
		week += s.Week
		due += s.Overdue
		blocked += s.Blocked
		if c.Tab == "Home" {
			page.add("Active projects", card)
		}
		if c.Tab == "Insights" {
			card.Detail = fmt.Sprintf("%d min logged this week · %d complete · %d added\n%d min total / %d estimated · %d postponements\n%s\n%s", s.Week, s.Finished, s.Added, s.Logged, s.Estimated, s.Postponed, note, s.forecast(now, p.Due))
			card.Detail += fmt.Sprintf("\nPrior week · %d minutes · %d complete · %d min estimated remaining", s.LastMinutes, s.LastFinished, s.Remaining)
			card.Actions = append(card.Actions, p.act("Budget and actuals", "budget", ""))
			page.add("Weekly review", card)
		}
		for _, t := range p.Tasks {
			if t.Stage == "Done" {
				continue
			}
			mine := t.Assignee == a.ID || t.Assignee == "" && p.x.Owned
			row := p.card(t, a.ID, people)
			row.Detail = p.Title + "\n" + row.Detail
			row.Actions = append([]planAction{p.act("Project", "open", "")}, row.Actions...)
			if c.Tab == "Inbox" && (t.Kind == "Idea" || t.Stage == "Review" || t.Assignee == a.ID && t.Stage == "Ready") {
				page.add(p.Title, row)
			}
			if mine && t.work() && c.Tab == "My tasks" {
				page.add(p.Title, row)
			}
			if mine && c.Tab == "Insights" {
				score, why := p.rank(t, now, window)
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
				if t.work() && (p.blocked(t) || t.Due != "" && t.Due <= today) {
					page.add("Needs attention", row)
				}
			}
		}
	}
	if c.ID != "" {
		return nil, missing
	}
	if c.Tab == "Home" {
		projectToday(&page, projects, a.ID, people, now)
	}
	if best >= 0 {
		page.Groups = append([]planGroup{{Name: "Suggested next", Rows: []planCard{pick}}}, page.Groups...)
	}
	page.Stats = []planCard{planStat("Active", active), planStat("Overdue", due), planStat("Blocked", blocked), planStat("Minutes this week", week)}
	if c.Tab == "Projects" {
		page.Stats = nil
		for _, status := range projectStatuses {
			page.Stats = append(page.Stats, planStat(status, statuses[status]))
		}
	}
	return page, nil
}
func (p projectRecord) card(t projectTask, me string, people planValues) planCard {
	details := []string{}
	if t.Due != "" {
		details = append(details, "Due "+t.deadlineLabel())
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
	if q := p.task(t.Parent); q != nil {
		details = append(details, "In "+q.Title)
	}
	if q := p.task(t.Dependency); q != nil {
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
	row := planCard{Private: p.x.Owned && p.x.Audience == "private", Title: t.Title, Tone: p.Color, Tag: t.Kind + " · " + t.Priority + " · " + t.Stage, Detail: strings.TrimSpace(strings.Join(details, " · ") + "\n" + t.Description + "\n" + t.Checklist)}
	if t.work() {
		row.TaskKey = digest("project-task/" + p.x.ID + "/" + t.ID)
	}
	if p.blocked(t) {
		row.Tone = "Rose"
		row.Tag = "Blocked · " + row.Tag
	}
	if p.edit(me) {
		rename := p.act(t.Title, "rename", t.ID)
		row.Rename = &rename
		row.Stage = t.Stage
		if t.work() {
			row.Due, row.DueTime, row.DueZone, row.Priority = t.Due, t.DueTime, t.DueZone, t.Priority
			for _, child := range p.Tasks {
				if child.Parent == t.ID && child.work() {
					row.Children = append(row.Children, fields{"title": child.Title, "done": child.Stage == "Done"})
				}
			}
		}
		if t.work() {
			switch {
			case t.Stage == "Done":
				row.NextStage = "Ready"
			case p.blocked(t):
			case t.Reviewer == "":
				row.NextStage = "Done"
			case t.Stage != "Review":
				row.NextStage = "Review"
			}
		}
		row.Actions = []planAction{p.act("Edit", "item", t.ID)}
		if t.work() {
			row.Actions = append(row.Actions, p.act("Change stage", "stage", t.ID), p.act("Log progress", "time", t.ID), p.act("Start focus", "focus", t.ID), p.act("Schedule in Daily", "schedule", t.ID))
		}
		row.Actions = append(row.Actions, p.act("Copy brief", "brief", t.ID))
	}
	if t.Checklist != "" && p.edit(me) {
		row.Actions = append(row.Actions, p.act("Checklist", "checklist", t.ID))
	}
	if t.Stage == "Review" && t.Reviewer == me {
		row.Actions = append([]planAction{p.act("Review", "review", t.ID)}, row.Actions...)
	}
	if t.Kind == "Milestone" {
		row.Actions = append(row.Actions, p.act("My milestone finances", "budget", t.ID))
	}
	if p.role(me) != "Viewer" {
		row.Actions = append(row.Actions, p.act("Comment", "comment", t.ID))
	}
	if p.role(me) != "Viewer" {
		row.Actions = append(row.Actions, p.act("Attach a file", "attach", t.ID))
	}
	for _, f := range p.Attachments {
		if f.Task != t.ID {
			continue
		}
		action := p.act("Download · "+f.Name, "download", t.ID)
		action.Key = f.ID
		row.Actions = append(row.Actions, action)
		if p.x.owner == me || f.Owner == me {
			action.Op = "detach"
			action.Label = "Remove · " + f.Name
			row.Actions = append(row.Actions, action)
		}
	}
	if t.Link != "" {
		row.Actions = append(row.Actions, planAction{Label: "Open attachment", Op: "link", Key: t.Link})
	}
	if p.Repository != "" {
		base := strings.TrimSuffix(p.Repository, "/")
		if t.Branch != "" && !strings.Contains(t.Branch, "..") {
			prefix := "/src/branch/"
			if u, e := url.Parse(base); e == nil && strings.EqualFold(u.Host, "github.com") {
				prefix = "/tree/"
			}
			row.Actions = append(row.Actions, planAction{Label: "View branch", Op: "link", Key: base + prefix + url.PathEscape(t.Branch)})
		}
		if t.Commit != "" {
			row.Actions = append(row.Actions, planAction{Label: "View commit", Op: "link", Key: base + "/commit/" + t.Commit})
		}
	}
	if t.work() && p.edit(me) {
		action := p.act("Delete "+strings.ToLower(t.Kind), "deleteItem", t.ID)
		row.Actions = append(row.Actions, action)
	}
	return row
}
func (p projectRecord) detail(a appRequest, c planCommand, people planValues, now time.Time) planPage {
	view := c.View
	if view == "" {
		view = p.view
	}
	views := append(slices.Clone(projectViews), "Knowledge", "Activity", "Team")
	if p.Repository != "" {
		views = append(views, "Delivery")
	}
	if !slices.Contains(views, view) {
		view = "Board"
	}
	s := p.counts(now)
	page := planPage{Cacheable: p.x.Owned && p.x.Audience == "private" && !a.Protected && !a.Restricted, ID: p.x.ID, Title: p.Icon + " " + p.Title, Sub: strings.TrimSpace(p.Goal + "\n" + s.forecast(now, p.Due)), Tab: c.Tab, View: view, Views: views, Layout: view, Empty: "Nothing here yet. Add an item or choose another view.", Stats: []planCard{planStat("Done", fmt.Sprintf("%d/%d", s.Done, s.Tasks)), planStat("Blocked", s.Blocked), planStat("Overdue", s.Overdue), planStat("Minutes logged", s.Logged)}}
	if p.edit(a.ID) {
		page.Targets = []planAction{p.act(p.Title, "quickTask", "")}
		page.Actions = []planAction{p.act("Add item", "item", ""), p.act("Capture idea", "idea", ""), p.act("Copy brief", "brief", ""), p.act("Export structure", "export", ""), p.act("Recycle bin", "projectBin", "")}
	}
	if p.x.Owned {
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
		if p.x.Owned || file.Owner == a.ID {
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
			row := planCard{Title: v.Title, Tag: v.State, Detail: v.Date}
			if v.URL != "" && planLink(v.URL) {
				row.Actions = []planAction{{Label: "View on host", Op: "link", Key: v.URL}}
			}
			page.add(v.Kind, row)
		}
		return page
	case "Team":
		for id, name := range p.members(people) {
			count, work := 0, 0
			for _, t := range p.Tasks {
				if t.Assignee == id && t.work() && t.Stage != "Done" {
					count++
					work += max(0, t.Minutes-t.Logged)
				}
			}
			page.add("Members", planCard{Title: name, Tag: p.role(id), Detail: fmt.Sprintf("%d open · %d min remaining", count, work)})
		}
		return page
	case "Activity":
		for i := len(p.Log) - 1; i >= 0; i-- {
			l := p.Log[i]
			page.add("Activity", planCard{Title: l.Person + " · " + l.At, Detail: l.Text})
		}
		return page
	case "Board":
		for _, s := range projectStages {
			page.Groups = append(page.Groups, planGroup{Name: s, Drop: s, Rows: []planCard{}})
		}
	}
	first, last := planDateStr(now), planDateStr(now)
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
			if t.work() {
				continue
			}
		} else if !t.work() && t.Kind != "Idea" {
			continue
		}
		row := p.card(t, a.ID, people)
		group := "Items"
		switch view {
		case "Board":
			group = t.Stage
			row.Drag = p.edit(a.ID)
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
				row.Progress = planBar(day(t.Due)-start+1, span)
			}
		case "Progress":
			row.Progress = planBar(t.Logged, t.Minutes)
			group = "Time against estimate"
			if t.Stage == "Done" {
				group = "Completed"
			}
		case "Knowledge":
			group = t.Kind
		}
		page.add(group, row)
	}
	if view == "Calendar" {
		sort.Slice(page.Groups, func(i, j int) bool { return page.Groups[i].Name < page.Groups[j].Name })
	}
	return page
}
