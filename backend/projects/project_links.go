package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/shopspring/decimal"
	"io"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func (p ProjectRecord) finance(a platform.AppRequest, r *http.Request, c dailymodel.PlanCommand) (any, error) {
	member, err := platform.Who(a.Ctx, a.Tx, r)
	if err != nil || member.ID != a.ID {
		return nil, platform.Bad("Open and unlock Finance first")
	}
	// Budget fields live in the member's private Finance namespace, even when
	// multiple people share a project. Never store amounts in project activity.
	a.App = "finance"
	scope := p.X.ID
	title := "My project finances"
	logged := p.Counts(time.Now()).Logged
	if c.Item != "" {
		t := p.Task(c.Item)
		if t == nil || t.Kind != "Milestone" {
			return nil, platform.Missing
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
	prefs, err := a.Personal("project-budget", scope)
	if err != nil {
		return nil, err
	}
	budget := dailymodel.PlanValues{"tag": "p-" + platform.Digest(scope)[:10], "amount": "0", "monthly": "0"}
	if prefs.Version > 0 {
		if err = json.Unmarshal(prefs.Data, &budget); err != nil {
			return nil, err
		}
	}
	var unit string
	if err = a.Tx.QueryRowContext(a.Ctx, "SELECT currency FROM household").Scan(&unit); err != nil {
		return nil, err
	}
	if v := c.Values; v != nil {
		if len(v["tag"]) > 48 || v["tag"] == "" {
			return nil, platform.Bad("Choose a Finance tag")
		}
		for _, k := range []string{"amount", "monthly"} {
			if !regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,4})?$`).MatchString(v[k]) {
				return nil, platform.Bad("Enter a positive amount or zero")
			}
		}
		if v["revision"] != fmt.Sprint(prefs.Version) {
			return nil, dailymodel.PlanConflict
		}
		_, e := a.Save(prefs, dailymodel.PlanValues{"tag": v["tag"], "amount": v["amount"], "monthly": v["monthly"]})
		return nil, e
	}
	var cost, income decimal.Decimal
	err = a.Tx.QueryRowContext(a.Ctx, `SELECT coalesce(sum((j.body->>'amount')::numeric) FILTER (WHERE j.body->>'kind' IN ('expense','fee')),0),coalesce(sum((j.body->>'amount')::numeric) FILTER (WHERE j.body->>'kind' IN ('income','refund')),0)
 FROM finance_journal j WHERE j.owner=$1 AND j.body->>'currency'=$2 AND (j.body->'tags') ? $3 AND j.reversal_of IS NULL AND NOT EXISTS (SELECT FROM finance_journal x WHERE x.reversal_of=j.id)`, a.ID, unit, budget["tag"]).Scan(&cost, &income)
	if err != nil {
		return nil, err
	}
	limit, _ := decimal.NewFromString(budget["amount"])
	monthly, _ := decimal.NewFromString(budget["monthly"])
	form := dailymodel.PlanEditor(title, dailymodel.PlanInput("tag", "My Finance journal tag", "text", budget["tag"]), dailymodel.PlanInput("amount", "Budget · "+unit, "text", budget["amount"]), dailymodel.PlanInput("monthly", "Planned monthly costs", "text", budget["monthly"]), dailymodel.PlanInput("revision", "", "hidden", fmt.Sprint(prefs.Version)))
	form["note"] = fmt.Sprintf("Personal tagged journal in %s · Spent %s · Income %s · Net %s · Remaining %s · After next month %s. %d work minutes. Tag transactions with both milestone and project tags to include them in both views.", unit, cost, income, income.Sub(cost), limit.Sub(cost), limit.Sub(cost).Sub(monthly), logged)
	return form, nil
}

func (p ProjectRecord) schedule(a platform.AppRequest, r *http.Request, c dailymodel.PlanCommand) (any, error) {
	t := p.Task(c.Item)
	if t == nil {
		return nil, platform.Missing
	}
	d, e := projectsmodel.ProjectDaily(a, r, "daily")
	if e != nil {
		return nil, e
	}
	if c.Values == nil {
		date := t.Due
		if date == "" {
			date = dailymodel.PlanDateStr(time.Now())
		}
		return dailymodel.PlanEditor("Schedule in Daily", dailymodel.PlanInput("date", "Day", "date", date), dailymodel.PlanInput("time", "Local time · HH:MM", "time", "09:00"), dailymodel.PlanInput("zone", "Time zone", "text", "Africa/Cairo"), dailymodel.PlanInput("minutes", "Minutes", "number", fmt.Sprint(max(1, t.Minutes)))), nil
	}
	v := c.Values
	loc, e := time.LoadLocation(v["zone"])
	if e != nil {
		return nil, platform.Bad("Check the time zone")
	}
	start, e := time.ParseInLocation("2006-01-02 15:04", v["date"]+" "+v["time"], loc)
	n, ok := dailymodel.PlanNum(v["minutes"], 1440)
	if !ok || n < 1 || e != nil {
		return nil, platform.Bad("Check the date and duration")
	}
	// The private calendar never receives the project's title, attachments or discussion.
	ref := platform.Digest(p.X.ID + "." + t.ID)
	entry := dailyrecords.DailyRecord{Kind: "event", Title: "Project work", Start: start.UnixMilli(), End: start.Add(time.Duration(n) * time.Minute).UnixMilli(), Zone: v["zone"], Category: "Projects", Source: "Projects", Options: dailymodel.PlanValues{"task": ref}}
	return nil, dailysessions.DailyApply(d, dailymodel.DailyAccess{"daily": d}, dailyrecords.DailyChange{Token: "project/" + ref + "/" + fmt.Sprint(entry.Start) + "/" + fmt.Sprint(n), External: "project/" + ref, Entry: entry})
}

func (p *ProjectRecord) startFocus(a platform.AppRequest, r *http.Request, c dailymodel.PlanCommand) (any, error) {
	t := p.Task(c.Item)
	if t == nil {
		return nil, platform.Missing
	}
	if p.Blocked(*t) || t.Stage == "Done" {
		return nil, platform.Bad("Choose an unblocked open task")
	}
	if c.Values == nil {
		return dailymodel.PlanEditor("Start Daily timer", dailymodel.PlanInput("mode", "Clock", "select", "Focus", "Focus", "Countdown", "Timer"), dailymodel.PlanInput("minutes", "Minutes for this session", "number", fmt.Sprint(min(180, max(25, t.Minutes-t.Logged))))), nil
	}
	if _, e := projectsmodel.ProjectDaily(a, r, "daily"); e != nil {
		return nil, e
	}
	m, e := projectsmodel.ProjectDaily(a, r, "mind")
	if e != nil {
		return nil, e
	}
	minutes, ok := dailymodel.PlanNum(c.Values["minutes"], 180)
	if !ok || minutes < 1 {
		return nil, platform.Bad("Choose 1 to 180 minutes")
	}
	old, e := dailysessions.MindTimer(m, dailymodel.MindInput{})
	if e != nil {
		return nil, e
	}
	previous := old.(platform.Fields)
	plan := previous["timer"].(dailymodel.FocusState).Plan
	plan.Work = minutes
	plan.Rounds = 1
	plan.Label = "Project work"
	mode := c.Values["mode"]
	if mode == "" {
		mode = "Focus"
	}
	if !dailymodel.ValidTimeMode(mode) {
		return nil, platform.Bad("Choose a clock mode")
	}
	raw, e := dailysessions.MindTimer(m, dailymodel.MindInput{Command: "start", Version: previous["version"].(int), Plan: plan, Mode: mode, Activity: "Work", Link: platform.Digest(p.X.ID + "." + t.ID)})
	if e != nil {
		return nil, e
	}
	if raw.(platform.Fields)["stale"] == true {
		return nil, dailymodel.PlanConflict
	}
	t.Stage = "Doing"
	p.log(a.Name, t.ID, "Started "+mode+" · "+t.Title, 0)
	return nil, p.Persist(a)
}

func creditProjectFocus(a platform.AppRequest, r *http.Request, projects []ProjectRecord) error {
	if len(projects) == 0 {
		return nil
	}
	if _, e := projectsmodel.ProjectDaily(a, r, "daily"); e != nil {
		return nil
	}
	m, e := projectsmodel.ProjectDaily(a, r, "mind")
	if e != nil {
		return nil
	}
	item, e := projectsmodel.GetFocusForProjects(m)
	if e != nil {
		return e
	}
	rounds := map[string]int{}
	for _, h := range item.History {
		rounds[h.Session] += h.Minutes
	}
	for i := range projects {
		p := &projects[i]
		if !p.Edit(a.ID) {
			continue
		}
		pending := []projectsmodel.ProjectFocus{}
		for _, f := range p.Focus {
			if f.Member != a.ID || item.Session == f.Session && item.Phase == "focus" {
				pending = append(pending, f)
				continue
			}
			if n := rounds[f.Session]; n > 0 {
				if t := p.Task(f.Task); t != nil {
					t.Logged += n
					p.log(a.Name, t.ID, fmt.Sprintf("Focus · %s · %d min", t.Title, n), n)
				}
			}
		}
		changed := p.applyTimeCredits(a, item)
		if changed || len(pending) != len(p.Focus) {
			p.Focus = pending
			if e = p.Persist(a); e != nil {
				return e
			}
		}
	}
	return nil
}

func (p *ProjectRecord) syncRepo(a platform.AppRequest, auto, delivery bool, page int) (string, error) {
	u, e := url.Parse(strings.TrimSuffix(p.Repository, "/"))
	if e != nil || !dailymodel.PlanLink(p.Repository) || !projectsmodel.ProjectRepoPath.MatchString(u.Path) || strings.Contains(u.Path, "..") || u.RawQuery != "" || u.Fragment != "" {
		return "", platform.Bad("Use a public HTTPS repository URL ending in /owner/repository")
	}
	api := "https://" + u.Host + "/api/v1/repos" + u.Path
	if strings.EqualFold(u.Host, "github.com") {
		api = "https://api.github.com/repos" + u.Path
	}
	ctx, cancel := context.WithTimeout(a.Ctx, 10*time.Second)
	defer cancel()
	type issue struct {
		Number       int
		Title, State string
		URL          string          `json:"html_url"`
		Pull         json.RawMessage `json:"pull_request"`
	}
	var issues []issue
	e = musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: api + "/issues?state=all&per_page=100&limit=100&page=" + fmt.Sprint(page)}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Projects"}}, func(res *http.Response) error {
		return json.NewDecoder(io.LimitReader(res.Body, 3<<20)).Decode(&issues)
	})
	if e != nil {
		return "", platform.Bad("Could not read public issues. Check the repository URL or try later")
	}
	if delivery {
		p.Delivery = projectGetDelivery(ctx, api, strings.EqualFold(u.Host, "github.com"))
		p.RepoSync = time.Now().UTC().Format(time.RFC3339)
	}
	added, closed := 0, 0
	for _, it := range issues {
		if it.Number <= 0 || it.Title == "" || !dailymodel.PlanLink(it.URL) {
			continue
		}
		ref := p.Repository + "#" + fmt.Sprint(it.Number)
		var found *projectsmodel.ProjectTask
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
			t := projectsmodel.ProjectTaskNew(dailymodel.PlanBrief(it.Title, 90))
			t.Ref = ref
			t.Link = it.URL
			t.Category = fmt.Sprintf("Issue #%d", it.Number)
			if len(it.Pull) > 4 {
				t.Category = fmt.Sprintf("Pull request #%d", it.Number)
			}
			p.Tasks = append(p.Tasks, t)
			added++
		} else if auto && found.Reviewer == "" && it.State == "closed" && found.Stage != "Done" && !p.Blocked(*found) {
			if e = p.Stage(found, "Done"); e != nil {
				return "", e
			}
			closed++
		}
	}
	return fmt.Sprintf("Repository · page %d · %d records checked · %d added · %d completed", page, len(issues), added, closed), nil
}

func projectGetDelivery(ctx context.Context, api string, github bool) []projectsmodel.ProjectDelivery {
	sources := []struct{ kind, path string }{
		{"Pull requests", "/pulls?state=all&per_page=10&limit=10"},
		{"Releases", "/releases?per_page=10&limit=10"},
		{"Builds", "/actions/runs?per_page=10&limit=10"},
		{"Deployments", "/deployments?per_page=10&limit=10"},
	}
	var out []projectsmodel.ProjectDelivery
	for _, src := range sources {
		var list []projectsmodel.DeliveryItem
		e := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: api + src.path}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Projects"}}, func(res *http.Response) error {
			decoder := json.NewDecoder(io.LimitReader(res.Body, 2<<20))
			if src.kind == "Builds" {
				var data struct {
					Runs  []projectsmodel.DeliveryItem `json:"workflow_runs"`
					Other []projectsmodel.DeliveryItem `json:"runs"`
				}
				if e := decoder.Decode(&data); e != nil {
					return e
				}
				list = data.Runs
				if !github && list == nil {
					list = data.Other
				}
				if list == nil {
					return platform.Missing
				}
				return nil
			}
			return decoder.Decode(&list)
		})
		if e != nil {
			out = append(out, projectsmodel.ProjectDelivery{Kind: src.kind, Title: "Unavailable from this public repository"})
			continue
		}
		if len(list) == 0 {
			out = append(out, projectsmodel.ProjectDelivery{Kind: src.kind, Title: "No public records"})
			continue
		}
		for _, v := range list[:min(len(list), 10)] {
			out = append(out, projectsmodel.DeliveryCard(src.kind, v))
		}
	}
	return out
}
