package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

func (p projectRecord) finance(a appRequest, r *http.Request, c planCommand) (any, error) {
	member, err := who(a.ctx, a.tx, r)
	if err != nil || member.ID != a.ID {
		return nil, bad("Open and unlock Finance first")
	}
	// Budget fields live in the member's private Finance namespace, even when
	// multiple people share a project. Never store amounts in project activity.
	a.App = "finance"
	scope := p.x.ID
	title := "My project finances"
	logged := p.counts(time.Now()).Logged
	if c.Item != "" {
		t := p.task(c.Item)
		if t == nil || t.Kind != "Milestone" {
			return nil, missing
		}
		scope += "." + t.ID
		title = "My milestone finances · " + t.Title
		logged = t.Logged
		for _, part := range p.Tasks {
			if part.Parent == t.ID {
				logged += part.Logged
			}
		}
	}
	prefs, err := a.personal("project-budget", scope)
	if err != nil {
		return nil, err
	}
	budget := planValues{"tag": "p-" + digest(scope)[:10], "amount": "0", "monthly": "0"}
	if prefs.Version > 0 {
		if err = json.Unmarshal(prefs.Data, &budget); err != nil {
			return nil, err
		}
	}
	var unit string
	if err = a.tx.QueryRowContext(a.ctx, "SELECT currency FROM household").Scan(&unit); err != nil {
		return nil, err
	}
	if v := c.Values; v != nil {
		if len(v["tag"]) > 48 || v["tag"] == "" {
			return nil, bad("Choose a Finance tag")
		}
		for _, k := range []string{"amount", "monthly"} {
			if !regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,4})?$`).MatchString(v[k]) {
				return nil, bad("Enter a positive amount or zero")
			}
		}
		if v["revision"] != fmt.Sprint(prefs.Version) {
			return nil, planConflict
		}
		_, e := a.save(prefs, planValues{"tag": v["tag"], "amount": v["amount"], "monthly": v["monthly"]})
		return nil, e
	}
	var cost, income decimal.Decimal
	err = a.tx.QueryRowContext(a.ctx, `SELECT coalesce(sum((j.body->>'amount')::numeric) FILTER (WHERE j.body->>'kind' IN ('expense','fee')),0),coalesce(sum((j.body->>'amount')::numeric) FILTER (WHERE j.body->>'kind' IN ('income','refund')),0)
 FROM finance_journal j WHERE j.owner=$1 AND j.body->>'currency'=$2 AND (j.body->'tags') ? $3 AND j.reversal_of IS NULL AND NOT EXISTS (SELECT FROM finance_journal x WHERE x.reversal_of=j.id)`, a.ID, unit, budget["tag"]).Scan(&cost, &income)
	if err != nil {
		return nil, err
	}
	limit, _ := decimal.NewFromString(budget["amount"])
	monthly, _ := decimal.NewFromString(budget["monthly"])
	form := planEditor(title, planInput("tag", "My Finance journal tag", "text", budget["tag"]), planInput("amount", "Budget · "+unit, "text", budget["amount"]), planInput("monthly", "Planned monthly costs", "text", budget["monthly"]), planInput("revision", "", "hidden", fmt.Sprint(prefs.Version)))
	form["note"] = fmt.Sprintf("Personal tagged journal in %s · Spent %s · Income %s · Net %s · Remaining %s · After next month %s. %d work minutes. Tag transactions with both milestone and project tags to include them in both views.", unit, cost, income, income.Sub(cost), limit.Sub(cost), limit.Sub(cost).Sub(monthly), logged)
	return form, nil
}
func projectDaily(a appRequest, r *http.Request, name string) (appRequest, error) {
	s, e := (&server{}).appSession(a.ctx, a.tx, r, name)
	if e != nil || s.check() != nil || s.ID != a.ID {
		return appRequest{}, bad("Open and unlock Daily first")
	}
	return appRequest{a.ctx, a.tx, s}, nil
}
func (p projectRecord) schedule(a appRequest, r *http.Request, c planCommand) (any, error) {
	t := p.task(c.Item)
	if t == nil {
		return nil, missing
	}
	d, e := projectDaily(a, r, "daily")
	if e != nil {
		return nil, e
	}
	if c.Values == nil {
		date := t.Due
		if date == "" {
			date = planDateStr(time.Now())
		}
		return planEditor("Schedule in Daily", planInput("date", "Day", "date", date), planInput("time", "Local time · HH:MM", "time", "09:00"), planInput("zone", "Time zone", "text", "Africa/Cairo"), planInput("minutes", "Minutes", "number", fmt.Sprint(max(1, t.Minutes)))), nil
	}
	v := c.Values
	loc, e := time.LoadLocation(v["zone"])
	if e != nil {
		return nil, bad("Check the time zone")
	}
	start, e := time.ParseInLocation("2006-01-02 15:04", v["date"]+" "+v["time"], loc)
	n, ok := planNum(v["minutes"], 1440)
	if !ok || n < 1 || e != nil {
		return nil, bad("Check the date and duration")
	}
	// The private calendar never receives the project's title, attachments or discussion.
	ref := digest(p.x.ID + "." + t.ID)
	entry := dailyRecord{Kind: "event", Title: "Project work", Start: start.UnixMilli(), End: start.Add(time.Duration(n) * time.Minute).UnixMilli(), Zone: v["zone"], Category: "Projects", Source: "Projects", Options: planValues{"task": ref}}
	return nil, dailyApply(d, dailyAccess{"daily": d}, dailyChange{Token: "project/" + ref + "/" + fmt.Sprint(entry.Start) + "/" + fmt.Sprint(n), External: "project/" + ref, Entry: entry})
}
func (p *projectRecord) startFocus(a appRequest, r *http.Request, c planCommand) (any, error) {
	t := p.task(c.Item)
	if t == nil {
		return nil, missing
	}
	if p.blocked(*t) || t.Stage == "Done" {
		return nil, bad("Choose an unblocked open task")
	}
	if c.Values == nil {
		return planEditor("Start Daily timer", planInput("mode", "Clock", "select", "Focus", "Focus", "Countdown", "Timer"), planInput("minutes", "Minutes for this session", "number", fmt.Sprint(min(180, max(25, t.Minutes-t.Logged))))), nil
	}
	if _, e := projectDaily(a, r, "daily"); e != nil {
		return nil, e
	}
	m, e := projectDaily(a, r, "mind")
	if e != nil {
		return nil, e
	}
	minutes, ok := planNum(c.Values["minutes"], 180)
	if !ok || minutes < 1 {
		return nil, bad("Choose 1 to 180 minutes")
	}
	old, e := mindTimer(m, mindInput{})
	if e != nil {
		return nil, e
	}
	previous := old.(fields)
	plan := previous["timer"].(focusState).Plan
	plan.Work = minutes
	plan.Rounds = 1
	plan.Label = "Project work"
	mode := c.Values["mode"]
	if mode == "" {
		mode = "Focus"
	}
	if !validTimeMode(mode) {
		return nil, bad("Choose a clock mode")
	}
	raw, e := mindTimer(m, mindInput{Command: "start", Version: previous["version"].(int), Plan: plan, Mode: mode, Activity: "Work", Link: digest(p.x.ID + "." + t.ID)})
	if e != nil {
		return nil, e
	}
	if raw.(fields)["stale"] == true {
		return nil, planConflict
	}
	t.Stage = "Doing"
	p.log(a.Name, t.ID, "Started "+mode+" · "+t.Title, 0)
	return nil, p.persist(a)
}
func creditProjectFocus(a appRequest, r *http.Request, projects []projectRecord) error {
	if len(projects) == 0 {
		return nil
	}
	if _, e := projectDaily(a, r, "daily"); e != nil {
		return nil
	}
	m, e := projectDaily(a, r, "mind")
	if e != nil {
		return nil
	}
	item, e := m.getFocusForProjects()
	if e != nil {
		return e
	}
	rounds := map[string]int{}
	for _, h := range item.History {
		rounds[h.Session] += h.Minutes
	}
	for i := range projects {
		p := &projects[i]
		if !p.edit(a.ID) {
			continue
		}
		pending := []projectFocus{}
		for _, f := range p.Focus {
			if f.Member != a.ID || item.Session == f.Session && item.Phase == "focus" {
				pending = append(pending, f)
				continue
			}
			if n := rounds[f.Session]; n > 0 {
				if t := p.task(f.Task); t != nil {
					t.Logged += n
					p.log(a.Name, t.ID, fmt.Sprintf("Focus · %s · %d min", t.Title, n), n)
				}
			}
		}
		changed := p.applyTimeCredits(a, item)
		if changed || len(pending) != len(p.Focus) {
			p.Focus = pending
			if e = p.persist(a); e != nil {
				return e
			}
		}
	}
	return nil
}
func (m appRequest) getFocusForProjects() (focusState, error) {
	// Read only. Advance a copy to identify completed sessions without changing
	// Daily's timer, notification ownership or alert history.
	s := defaultFocus()
	key, e := appProof(m.App, m.ID, "personal/timer", "focus")
	if e != nil {
		return s, e
	}
	x, e := m.get(digest(key), false)
	if errors.Is(e, sql.ErrNoRows) {
		return s, nil
	}
	if e == nil && x.Version > 0 {
		e = json.Unmarshal(x.Data, &s)
	}
	if e == nil {
		s.advance(time.Now().UnixMilli(), false)
	}
	return s, e
}

var projectRepoPath = regexp.MustCompile(`^/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

func (p *projectRecord) syncRepo(a appRequest, auto, delivery bool, page int) (string, error) {
	u, e := url.Parse(strings.TrimSuffix(p.Repository, "/"))
	if e != nil || !planLink(p.Repository) || !projectRepoPath.MatchString(u.Path) || strings.Contains(u.Path, "..") || u.RawQuery != "" || u.Fragment != "" {
		return "", bad("Use a public HTTPS repository URL ending in /owner/repository")
	}
	api := "https://" + u.Host + "/api/v1/repos" + u.Path
	if strings.EqualFold(u.Host, "github.com") {
		api = "https://api.github.com/repos" + u.Path
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	type issue struct {
		Number       int
		Title, State string
		URL          string          `json:"html_url"`
		Pull         json.RawMessage `json:"pull_request"`
	}
	var issues []issue
	e = podcastRead(ctx, podcastOrigin{URL: api + "/issues?state=all&per_page=100&limit=100&page=" + fmt.Sprint(page)}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Projects"}}, func(res *http.Response) error {
		return json.NewDecoder(io.LimitReader(res.Body, 3<<20)).Decode(&issues)
	})
	if e != nil {
		return "", bad("Could not read public issues. Check the repository URL or try later")
	}
	if delivery {
		p.Delivery = projectGetDelivery(ctx, api, strings.EqualFold(u.Host, "github.com"))
		p.RepoSync = time.Now().UTC().Format(time.RFC3339)
	}
	added, closed := 0, 0
	for _, it := range issues {
		if it.Number <= 0 || it.Title == "" || !planLink(it.URL) {
			continue
		}
		ref := p.Repository + "#" + fmt.Sprint(it.Number)
		var found *projectTask
		for i, t := range p.Tasks {
			if t.Ref == ref {
				found = &p.Tasks[i]
				break
			}
		}
		if found == nil {
			if it.State != "open" {
				continue
			}
			t := projectTaskNew(planBrief(it.Title, 90))
			t.Ref = ref
			t.Link = it.URL
			t.Category = fmt.Sprintf("Issue #%d", it.Number)
			if len(it.Pull) > 4 {
				t.Category = fmt.Sprintf("Pull request #%d", it.Number)
			}
			p.Tasks = append(p.Tasks, t)
			added++
		} else if auto && found.Reviewer == "" && it.State == "closed" && found.Stage != "Done" && !p.blocked(*found) {
			if e = p.stage(found, "Done"); e != nil {
				return "", e
			}
			closed++
		}
	}
	return fmt.Sprintf("Repository · page %d · %d records checked · %d added · %d completed", page, len(issues), added, closed), nil
}

// Repository activity is an explicit owner refresh. The endpoint is built from
// the validated public origin. Never follow URLs supplied inside JSON.
var projectCommit = regexp.MustCompile("^[a-fA-F0-9]{6,64}$")

type projectDelivery struct{ Kind, Title, State, Date, URL string }
type deliveryItem struct {
	Name, Title, State, Status, Conclusion, Environment, Ref string
	Date                                                     string `json:"created_at"`
	Version                                                  string `json:"tag_name"`
	URL                                                      string `json:"html_url"`
}

func deliveryCard(kind string, v deliveryItem) projectDelivery {
	title := v.Title
	if title == "" {
		title = v.Name
	}
	if title == "" {
		title = v.Version
	}
	if v.Environment != "" {
		title = v.Environment + " · " + v.Ref
	}
	if title == "" {
		title = kind
	}
	state := v.State
	if state == "" {
		state = v.Status
	}
	if v.Conclusion != "" {
		state = v.Conclusion
	}
	link := v.URL
	if !planLink(link) {
		link = ""
	}
	return projectDelivery{kind, planBrief(title, 140), planBrief(state, 60), planBrief(v.Date, 36), link}
}
func projectGetDelivery(ctx context.Context, api string, github bool) []projectDelivery {
	sources := []struct{ kind, path string }{
		{"Pull requests", "/pulls?state=all&per_page=10&limit=10"},
		{"Releases", "/releases?per_page=10&limit=10"},
		{"Builds", "/actions/runs?per_page=10&limit=10"},
		{"Deployments", "/deployments?per_page=10&limit=10"},
	}
	var out []projectDelivery
	for _, src := range sources {
		var list []deliveryItem
		e := podcastRead(ctx, podcastOrigin{URL: api + src.path}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Projects"}}, func(res *http.Response) error {
			decoder := json.NewDecoder(io.LimitReader(res.Body, 2<<20))
			if src.kind == "Builds" {
				var data struct {
					Runs  []deliveryItem `json:"workflow_runs"`
					Other []deliveryItem `json:"runs"`
				}
				if e := decoder.Decode(&data); e != nil {
					return e
				}
				list = data.Runs
				if !github && list == nil {
					list = data.Other
				}
				if list == nil {
					return missing
				}
				return nil
			}
			return decoder.Decode(&list)
		})
		if e != nil {
			out = append(out, projectDelivery{Kind: src.kind, Title: "Unavailable from this public repository"})
			continue
		}
		if len(list) == 0 {
			out = append(out, projectDelivery{Kind: src.kind, Title: "No public records"})
			continue
		}
		for _, v := range list[:min(len(list), 10)] {
			out = append(out, deliveryCard(src.kind, v))
		}
	}
	return out
}
