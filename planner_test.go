package main

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProjectDependenciesAndRepeat(t *testing.T) {
	p := projectNew()
	p.Title = "Test"
	first := projectTaskNew("Research")
	second := projectTaskNew("Review")
	second.Dependency = first.ID
	second.Repeat = "Weekly"
	second.Due = "2027-02-22"
	p.Tasks = []projectTask{first, second}
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	if err := p.stage(&p.Tasks[1], "Done"); err == nil {
		t.Fatal("blocked item completed")
	}
	p.Tasks[0].Parent = second.ID
	if p.validate() == nil {
		t.Fatal("circular dependency accepted")
	}
	p.Tasks[0].Parent = ""
	if err := p.stage(&p.Tasks[0], "Done"); err != nil {
		t.Fatal(err)
	}
	if err := p.stage(&p.Tasks[1], "Done"); err != nil {
		t.Fatal(err)
	}
	if err := p.stage(&p.Tasks[1], "Done"); err != nil {
		t.Fatal(err)
	}
	if len(p.Tasks) != 3 || p.Tasks[2].Due != "2027-03-01" || p.Tasks[2].Stage != "Ready" {
		t.Fatalf("unexpected recurrence %#v", p.Tasks)
	}
}
func TestProjectAccessAndExport(t *testing.T) {
	p := projectRecord{x: appItem{ID: "sample-project", owner: "creator", Version: 2}, projectData: projectNew()}
	p.Title = "Test"
	p.Roles["reader"] = "Viewer"
	p.Roles["guest"] = "Editor"
	if p.role("missing") != "" || p.edit("reader") || !p.edit("creator") || !p.edit("guest") {
		t.Fatal("project role enforcement")
	}
	task := projectTaskNew("Private progress")
	task.Logged = 75
	task.Assignee = "guest"
	task.Link = "https://example.org"
	p.Tasks = []projectTask{task}
	pkg, e := projectExport(p)
	if e != nil {
		t.Fatal(e)
	}
	m, e := readPackage(pkg["archive"].([]byte), "projects")
	if e != nil || m.Revision != 2 || len(m.Records) != 1 {
		t.Fatal(m, e)
	}
	var record struct {
		ID   string
		Data projectBundle
	}
	if !strictData(m.Records[0], &record) || len(record.Data.Tasks) != 1 {
		t.Fatal("invalid structure")
	}
	out := record.Data.Tasks[0]
	if out.Logged != 0 || out.Assignee != "" || out.Link != "" || out.Title != task.Title {
		t.Fatal("non-portable data in structure")
	}
}
func TestForecastHistoryAndScoring(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	v := planValues{"question": "Will it rain?", "rule": "Rain gauge above zero", "due": "2026-01-02", "topic": "Other", "chance": "80"}
	f, e := forecastRule(v, now)
	if e != nil {
		t.Fatal(e)
	}
	if e = forecastRevise(&f, "me", v, now); e != nil {
		t.Fatal(e)
	}
	if e = forecastRevise(&f, "me", v, now.Add(24*time.Hour)); e == nil {
		t.Fatal("revision accepted after close")
	}
	v["chance"] = "101"
	if e = forecastRevise(&f, "me", v, now); e == nil {
		t.Fatal("invalid probability accepted")
	}
	if len(f.History["me"]) != 1 {
		t.Fatal("invalid update altered history")
	}
	var s forecastStats
	s.add(80, "Yes")
	s.add(10, "No")
	s.add(75, "Ambiguous")
	if s.Count != 2 || s.Correct != 2 || math.Abs(s.Brier-.05) > 1e-9 {
		t.Fatal(s)
	}
}

func TestPlanningWorkspacePrivacy(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	request := func(member, app string, c planCommand, status int) planPage {
		t.Helper()
		data, _ := json.Marshal(c)
		req := httptest.NewRequest("POST", "/api/v1/"+app+"/workspace", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+member)
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s status %d: %s", app, c.Op, w.Code, w.Body.String())
		}
		var page planPage
		if status == 200 {
			if e := json.Unmarshal(w.Body.Bytes(), &page); e != nil {
				t.Fatal(e)
			}
			if member == "two" && strings.Contains(w.Body.String(), "private reasoning") {
				t.Fatal("unresolved predictions disclosed")
			}
		}
		return page
	}
	quick := planCommand{Op: "quickTask", Tab: "My tasks", Key: "dashboard", Values: planValues{"title": "First task"}}
	dash := request("one", "projects", quick, 200)
	if dash.ID != "" || len(dash.Targets) != 1 || len(dash.Groups) != 1 || len(dash.Groups[0].Rows) != 1 {
		t.Fatal("quick capture did not return My tasks")
	}
	first := dash.Groups[0].Rows[0]
	if first.NextStage != "Done" || first.Rename == nil || first.Rename.Label != "First task" {
		t.Fatal("missing inline controls")
	}
	rec := first.Rename
	rename := planCommand{Op: "rename", ID: rec.ID, Version: rec.Version, Item: rec.Item, Tab: "My tasks", Key: "dashboard", Values: planValues{"title": "New title"}}
	request("two", "projects", rename, 404)
	edited := request("one", "projects", rename, 200)
	request("one", "projects", rename, 409)
	row := edited.Groups[0].Rows[0]
	if row.Title != "New title" || row.Stage != "Ready" || row.Rename.Item != rec.Item {
		t.Fatal("rename changed a task")
	}
	closed := request("one", "projects", planCommand{Op: "stage", Tab: "My tasks", Key: "dashboard", ID: rec.ID, Version: row.Rename.Version, Item: rec.Item, Values: planValues{"stage": "Done"}}, 200)
	if closed.ID != "" || len(closed.Groups) != 0 {
		t.Fatal("completion lost dashboard context")
	}
	fast := request("one", "projects", planCommand{Op: "quickProject", Values: planValues{"title": "Fast"}}, 200)
	if !fast.Cacheable || fast.ID == "" || len(fast.Targets) != 1 {
		t.Fatal("missing new private project")
	}
	p := request("one", "projects", planCommand{Op: "new", Values: planValues{"title": "Private study", "template": "Learning", "status": "Active", "priority": "Normal", "color": "Teal"}}, 200)
	if !p.Cacheable || p.ID == "" || len(p.Groups) != 5 || len(p.Actions) == 0 {
		t.Fatal("missing project board")
	}
	request("two", "projects", planCommand{ID: p.ID}, 404)
	action := planCommand{ID: p.ID, Op: "share", Version: p.Actions[0].Version, Values: planValues{"member": "two", "role": "Viewer"}}
	request("one", "projects", action, 200)
	request("one", "projects", action, 409)
	q := request("two", "projects", planCommand{ID: p.ID}, 200)
	if q.Cacheable || len(q.Targets) != 0 || len(q.Groups) != 5 || q.Title != p.Title {
		t.Fatal("viewer cannot read project")
	}
	action.Version = q.Actions[0].Version
	action.Values["role"] = "Remove access"
	request("one", "projects", action, 200)
	request("two", "projects", planCommand{ID: p.ID}, 404)
	forecast := planValues{"question": "Will it rain?", "topic": "Other", "rule": "At least 1mm", "due": planDateStr(time.Now().Add(72 * time.Hour)), "reason": "private reasoning", "chance": "84"}
	request("one", "forecasts", planCommand{Op: "new", Values: forecast}, 200)
	if p = request("two", "forecasts", planCommand{}, 200); len(p.Groups) > 0 {
		t.Fatal("private forecast listed")
	}
	forecast["scope"] = "Household"
	request("one", "forecasts", planCommand{Op: "new", Values: forecast}, 200)
	p = request("two", "forecasts", planCommand{Tab: "Household"}, 200)
	if len(p.Groups) != 1 || len(p.Groups[0].Rows) != 1 || len(p.Groups[0].Rows[0].Actions) != 1 {
		t.Fatal("missing household invitation")
	}
	join := p.Groups[0].Rows[0].Actions[0]
	request("two", "forecasts", planCommand{Op: "revise", ID: join.ID, Version: join.Version, Values: planValues{"chance": "12"}}, 200)
}
func TestForecastHorizonAndPrivacy(t *testing.T) {
	d, band := forecastHorizon(time.Date(2030, 2, 1, 23, 59, 0, 0, time.UTC), "2030-02-02")
	if d != 1 || band != "Up to a week" {
		t.Fatal(d, band)
	}
	var s forecastStats
	s.add(50, "No")
	if s.Neutral != 1 || s.Brier != .25 || strings.Contains(s.summary(), "correct") {
		t.Fatal(s)
	}
	v := planValues{"scope": "Household", "question": "Price above threshold?", "topic": "Markets", "rule": "Last public price", "due": "2090-01-01", "threshold": "100", "symbol": "US-AAPL"}
	if _, e := forecastRule(v, time.Now()); e == nil {
		t.Fatal("automatic resolution must stay private")
	}
}
func TestProjectForecastAndDelivery(t *testing.T) {
	p := projectNew()
	p.Hours = 1
	now := time.Date(2029, 1, 1, 12, 0, 0, 0, time.UTC)
	t1 := projectTaskNew("Draft")
	t1.Stage = "Done"
	t1.Completed = planDateStr(now)
	t2 := projectTaskNew("Review")
	t2.Minutes = 600
	p.Tasks = []projectTask{t1, t2}
	s := p.counts(now)
	if !strings.Contains(s.forecast(now, "2029-02-01"), "at risk") {
		t.Fatal("missed capacity limit")
	}
	status := deliveryCard("Builds", deliveryItem{Name: "Build", Status: "completed", Conclusion: "success", URL: "file:///private"})
	if status.State != "success" || status.URL != "" {
		t.Fatal(status)
	}
}
