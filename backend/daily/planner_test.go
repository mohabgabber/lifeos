package daily

import (
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"lifeos/backend/packages"
	projectspkg "lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
	"math"
	"strings"
	"testing"
	"time"
)

func TestProjectDependenciesAndRepeat(t *testing.T) {
	p := projectsmodel.ProjectNew()
	p.Title = "Test"
	first := projectsmodel.ProjectTaskNew("Research")
	second := projectsmodel.ProjectTaskNew("Review")
	second.Dependency = first.ID
	second.Repeat = "Weekly"
	second.Due = "2027-02-22"
	p.Tasks = []projectsmodel.ProjectTask{first, second}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := p.Stage(&p.Tasks[1], "Done"); err == nil {
		t.Fatal("blocked item completed")
	}
	p.Tasks[0].Parent = second.ID
	if p.Validate() == nil {
		t.Fatal("circular dependency accepted")
	}
	p.Tasks[0].Parent = ""
	if err := p.Stage(&p.Tasks[0], "Done"); err != nil {
		t.Fatal(err)
	}
	if err := p.Stage(&p.Tasks[1], "Done"); err != nil {
		t.Fatal(err)
	}
	if err := p.Stage(&p.Tasks[1], "Done"); err != nil {
		t.Fatal(err)
	}
	if len(p.Tasks) != 3 || p.Tasks[2].Due != "2027-03-01" || p.Tasks[2].Stage != "Ready" {
		t.Fatalf("unexpected recurrence %#v", p.Tasks)
	}
}

func TestProjectAccessAndExport(t *testing.T) {
	p := projectspkg.ProjectRecord{X: platform.AppItem{ID: "sample-project", Owner: "creator", Version: 2}, ProjectData: projectsmodel.ProjectNew()}
	p.Title = "Test"
	p.Roles["reader"] = "Viewer"
	p.Roles["guest"] = "Editor"
	if p.Role("missing") != "" || p.Edit("reader") || !p.Edit("creator") || !p.Edit("guest") {
		t.Fatal("project role enforcement")
	}
	task := projectsmodel.ProjectTaskNew("Private progress")
	task.Logged = 75
	task.Assignee = "guest"
	task.Link = "https://example.org"
	p.Tasks = []projectsmodel.ProjectTask{task}
	pkg, e := projectspkg.ProjectExport(p)
	if e != nil {
		t.Fatal(e)
	}
	m, e := packages.ReadPackage(pkg["archive"].([]byte), "projects")
	if e != nil || m.Revision != 2 || len(m.Records) != 1 {
		t.Fatal(m, e)
	}
	var record struct {
		ID   string
		Data projectsmodel.ProjectBundle
	}
	if !academymodel.StrictData(m.Records[0], &record) || len(record.Data.Tasks) != 1 {
		t.Fatal("invalid structure")
	}
	out := record.Data.Tasks[0]
	if out.Logged != 0 || out.Assignee != "" || out.Link != "" || out.Title != task.Title {
		t.Fatal("non-portable data in structure")
	}
}

func TestForecastHistoryAndScoring(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	v := dailymodel.PlanValues{"question": "Will it rain?", "rule": "Rain gauge above zero", "due": "2026-01-02", "topic": "Other", "chance": "80"}
	f, e := marketsmodel.ForecastRule(v, now)
	if e != nil {
		t.Fatal(e)
	}
	if e = marketsmodel.ForecastRevise(&f, "me", v, now); e != nil {
		t.Fatal(e)
	}
	if e = marketsmodel.ForecastRevise(&f, "me", v, now.Add(24*time.Hour)); e == nil {
		t.Fatal("revision accepted after close")
	}
	v["chance"] = "101"
	if e = marketsmodel.ForecastRevise(&f, "me", v, now); e == nil {
		t.Fatal("invalid probability accepted")
	}
	if len(f.History["me"]) != 1 {
		t.Fatal("invalid update altered history")
	}
	var s marketsmodel.ForecastStats
	s.Add(80, "Yes")
	s.Add(10, "No")
	s.Add(75, "Ambiguous")
	if s.Count != 2 || s.Correct != 2 || math.Abs(s.Brier-.05) > 1e-9 {
		t.Fatal(s)
	}
}

func TestForecastHorizonAndPrivacy(t *testing.T) {
	d, band := marketsmodel.ForecastHorizon(time.Date(2030, 2, 1, 23, 59, 0, 0, time.UTC), "2030-02-02")
	if d != 1 || band != "Up to a week" {
		t.Fatal(d, band)
	}
	var s marketsmodel.ForecastStats
	s.Add(50, "No")
	if s.Neutral != 1 || s.Brier != .25 || strings.Contains(s.Summary(), "correct") {
		t.Fatal(s)
	}
	v := dailymodel.PlanValues{"scope": "Household", "question": "Price above threshold?", "topic": "Markets", "rule": "Last public price", "due": "2090-01-01", "threshold": "100", "symbol": "US-AAPL"}
	if _, e := marketsmodel.ForecastRule(v, time.Now()); e == nil {
		t.Fatal("automatic resolution must stay private")
	}
}

func TestProjectForecastAndDelivery(t *testing.T) {
	p := projectsmodel.ProjectNew()
	p.Hours = 1
	now := time.Date(2029, 1, 1, 12, 0, 0, 0, time.UTC)
	t1 := projectsmodel.ProjectTaskNew("Draft")
	t1.Stage = "Done"
	t1.Completed = dailymodel.PlanDateStr(now)
	t2 := projectsmodel.ProjectTaskNew("Review")
	t2.Minutes = 600
	p.Tasks = []projectsmodel.ProjectTask{t1, t2}
	s := p.Counts(now)
	if !strings.Contains(s.Forecast(now, "2029-02-01"), "at risk") {
		t.Fatal("missed capacity limit")
	}
	status := projectsmodel.DeliveryCard("Builds", projectsmodel.DeliveryItem{Name: "Build", Status: "completed", Conclusion: "success", URL: "file:///private"})
	if status.State != "success" || status.URL != "" {
		t.Fatal(status)
	}
}
