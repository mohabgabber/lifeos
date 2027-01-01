package workspace

import (
	dailymodel "lifeos/backend/daily/model"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"strings"
	"testing"
	"time"
)

func TestBriefEditingOnlyGroundedSuggestions(t *testing.T) {
	draft := homemodel.NewBriefDraft("morning", 2, 15, 20, false, []homemodel.BriefAction{{App: "projects", Minutes: 30}})
	out, ok := draft.Render("[progress] [focus] [scope] Try starting with a small step so you can leave a clear place to pick up later.")
	if !ok || !strings.Contains(out, "2 tasks") || !strings.Contains(out, "15-minute") || !strings.Contains(out, "more time") {
		t.Fatal(out)
	}
	for _, raw := range []string{
		"[progress] [focus] [scope] Call John at 10.",
		"[progress] [focus] [scope] [progress] Take a small step.",
		"[progress] [focus] [night] Take a small step.",
		"[progress] [focus] Take a small step.",
		"[progress] [focus] [scope] You missed your deadline.",
		"[progress] [focus] [scope] Take a small step. <script>",
		"[progress] [focus] [scope] Take a small step. [calendar]",
	} {
		if _, ok := draft.Render(raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
	bedtime := homemodel.NewBriefDraft("night", 0, 0, 120, false, nil)
	if _, ok := bedtime.Render("[night] Start a small project."); ok {
		t.Error("night suggested work")
	}
}

func TestBrowserOnlyReportsCoveredMinutes(t *testing.T) {
	m := homemodel.BrowserMix{Categories: map[string]float64{"Learning": 1}, Ranges: []homemodel.BrowserRange{{At: 1000, End: 31000, Category: "Learning"}, {At: 61000, End: 91000, Category: "Learning"}}}
	if !m.Bounded(1000, 91000) {
		t.Fatal("disjoint samples should fit")
	}
	for _, pair := range []homemodel.BrowserRange{{At: 30000, End: 31000, Category: "Learning"}, {At: 61000, End: 91001, Category: "Learning"}, {At: 61000, End: 61001, Category: "other"}, {At: 61000, End: 61000, Category: "Learning"}, {At: 61000, End: 91050, Category: "Learning"}} {
		m.Ranges[1] = pair
		if m.Bounded(1000, 91000) {
			t.Fatal(pair)
		}
	}
	m.Ranges = []homemodel.BrowserRange{{At: 1000, End: 62000, Category: "Learning"}}
	if m.Bounded(1000, 91000) {
		t.Fatal("more time than category total")
	}
}

func TestPlaybackUnionIncludesDisjointCinema(t *testing.T) {
	data := dailymodel.SummarizePlayback([]dailymodel.LimitInterval{
		{Start: 180000, End: 240000, Group: "cinema"},
		{Start: 60000, End: 120000, Group: "track"},
		{Start: 90000, End: 120000, Group: "cinema"},
		{Start: 240000, End: 300000, Group: "cinema"},
	}, time.Time{})
	if data["minutes"] != float64(3) || len(data["intervals"].([]platform.Fields)) != 3 {
		t.Fatal(data)
	}
}

func TestFutureAssignmentsKeepCurrentTaskIntact(t *testing.T) {
	item := projectsmodel.ProjectTaskNew("Task")
	item.Title = "Recurring"
	item.Repeat = "Weekly"
	item.Due = "2026-07-05"
	item.Assignee = "first"
	next := item
	next.Assignee, next.Reviewer, next.Dependency, next.Link = "second", "owner", "other", "https://example.com"
	item.Future = next.Schedule()
	p := projectsmodel.ProjectData{Tasks: []projectsmodel.ProjectTask{item}}
	if e := p.RepeatTask(p.Task(item.ID), time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)); e != nil {
		t.Fatal(e)
	}
	more := p.Task(p.Tasks[0].Successor)
	if more == nil || more.Assignee != "second" || more.Dependency != "other" || more.Reviewer != "owner" || more.Link != next.Link || more.Future != nil || p.Tasks[0].Assignee != "first" {
		t.Fatal(more)
	}
	item.Future.Links = nil
	if item.NextTemplate().Assignee != "first" {
		t.Fatal("legacy recurrence lost its assignment")
	}
}
