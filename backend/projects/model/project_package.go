package model

import (
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"strings"
)

// Only portable structure is exported. Membership, links, integrations,
// activity, budgets, focus sessions and completion history stay in LifeOS.
type ProjectBundle struct {
	Title string        `json:"title"`
	Goal  string        `json:"goal"`
	Tasks []ProjectTask `json:"tasks"`
}

func ProjectStructure(src []ProjectTask) []ProjectTask {
	dst := make([]ProjectTask, 0, len(src))
	for _, t := range src {
		t.Stage = "Ready"
		t.Completed = ""
		t.Start = ""
		t.Due = ""
		t.DueTime, t.DueZone, t.Holidays = "", "", ""
		t.Series, t.Repeated, t.Successor, t.SuccessorHash = "", "", "", ""
		t.AnchorDay = 0
		t.Future = nil
		t.Assignee = ""
		t.Reviewer = ""
		t.Checklist = strings.ReplaceAll(t.Checklist, "[x]", "[ ]")
		t.Link = ""
		t.Logged = 0
		t.Postponed = 0
		t.Ref = ""
		t.Branch = ""
		t.Commit = ""
		dst = append(dst, t)
	}
	return dst
}

func ImportProject(a platform.AppRequest, raw []byte) error {
	var b ProjectBundle
	if !academymodel.StrictData(raw, &b) {
		return platform.Bad("Check the project structure")
	}
	p := ProjectNew()
	p.Title = b.Title
	p.Goal = b.Goal
	for i, t := range b.Tasks {
		if t.ID == "" {
			t.ID = platform.RandomID()
		}
		if t.Kind == "" {
			t.Kind = "Task"
		}
		if t.Priority == "" {
			t.Priority = "Normal"
		}
		t.Future = nil
		if t.Repeat == "" {
			t.Repeat = "Never"
		}
		b.Tasks[i] = t
	}
	p.Tasks = ProjectStructure(b.Tasks)
	if err := p.Validate(); err != nil {
		return err
	}
	_, err := a.Save(platform.AppItem{Kind: "project", Audience: "private"}, p)
	return err
}
