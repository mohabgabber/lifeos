package main

import (
	"strings"
	"testing"
	"time"
)

func TestBriefEditingOnlyGroundedSuggestions(t *testing.T) {
	draft := newBriefDraft("morning", 2, 15, 20, false, []briefAction{{App: "projects", minutes: 30}})
	out, ok := draft.render("[progress] [focus] [scope] Try starting with a small step so you can leave a clear place to pick up later.")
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
		if _, ok := draft.render(raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
	bedtime := newBriefDraft("night", 0, 0, 120, false, nil)
	if _, ok := bedtime.render("[night] Start a small project."); ok {
		t.Error("night suggested work")
	}
}
func TestBrowserOnlyReportsCoveredMinutes(t *testing.T) {
	m := browserMix{Categories: map[string]float64{"Learning": 1}, Ranges: []browserRange{{1000, 31000, "Learning"}, {61000, 91000, "Learning"}}}
	if !m.bounded(1000, 91000) {
		t.Fatal("disjoint samples should fit")
	}
	for _, pair := range []browserRange{{30000, 31000, "Learning"}, {61000, 91001, "Learning"}, {61000, 61001, "other"}, {61000, 61000, "Learning"}, {61000, 91050, "Learning"}} {
		m.Ranges[1] = pair
		if m.bounded(1000, 91000) {
			t.Fatal(pair)
		}
	}
	m.Ranges = []browserRange{{1000, 62000, "Learning"}}
	if m.bounded(1000, 91000) {
		t.Fatal("more time than category total")
	}
}

func TestPlaybackUnionIncludesDisjointCinema(t *testing.T) {
	data := summarizePlayback([]limitInterval{
		{Start: 180000, End: 240000, Group: "cinema"},
		{Start: 60000, End: 120000, Group: "track"},
		{Start: 90000, End: 120000, Group: "cinema"},
		{Start: 240000, End: 300000, Group: "cinema"},
	}, time.Time{})
	if data["minutes"] != float64(3) || len(data["intervals"].([]fields)) != 3 {
		t.Fatal(data)
	}
}
func TestFutureAssignmentsKeepCurrentTaskIntact(t *testing.T) {
	item := projectTaskNew("Task")
	item.Title = "Recurring"
	item.Repeat = "Weekly"
	item.Due = "2026-07-05"
	item.Assignee = "first"
	next := item
	next.Assignee, next.Reviewer, next.Dependency, next.Link = "second", "owner", "other", "https://example.com"
	item.Future = next.schedule()
	p := projectData{Tasks: []projectTask{item}}
	if e := p.repeatTask(p.task(item.ID), time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)); e != nil {
		t.Fatal(e)
	}
	more := p.task(p.Tasks[0].Successor)
	if more == nil || more.Assignee != "second" || more.Dependency != "other" || more.Reviewer != "owner" || more.Link != next.Link || more.Future != nil || p.Tasks[0].Assignee != "first" {
		t.Fatal(more)
	}
	item.Future.Links = nil
	if item.nextTemplate().Assignee != "first" {
		t.Fatal("legacy recurrence lost its assignment")
	}
}
