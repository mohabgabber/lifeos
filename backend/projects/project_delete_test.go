package projects

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"testing"
)

func TestProjectDeleteWork(t *testing.T) {
	for _, kind := range []string{"Task", "Milestone"} {
		p := ProjectRecord{ProjectData: projectsmodel.ProjectNew(), X: platform.AppItem{ID: "project", Owner: "owner", Version: 4}}
		p.Roles["editor"] = "Editor"
		p.Roles["viewer"] = "Viewer"
		a, b := projectsmodel.ProjectTaskNew("First"), projectsmodel.ProjectTaskNew("Second")
		a.Kind = kind
		b.Parent, b.Dependency = a.ID, a.ID
		p.Tasks = []projectsmodel.ProjectTask{a, b}
		p.Attachments = []projectsmodel.ProjectAttachment{{Task: a.ID}, {Task: b.ID}}
		p.Focus = []projectsmodel.ProjectFocus{{Task: a.ID}, {Task: b.ID}}
		for _, who := range []string{"owner", "editor", "viewer"} {
			found := false
			for _, act := range p.card(a, who, nil).Actions {
				if act.Op == "deleteItem" && act.Item == a.ID && act.Version == 4 {
					found = true
				}
			}
			if found != (who != "viewer") {
				t.Fatalf("%s deletion menu for %s", kind, who)
			}
			c := dailymodel.PlanCommand{Op: "deleteItem", Item: a.ID}
			if who == "viewer" {
				c.Values = dailymodel.PlanValues{"confirm": "delete"}
			}
			if _, err := p.apply(platform.AppRequest{AppSession: platform.AppSession{Member: platform.Member{ID: who}}}, nil, &c, nil); err == nil || p.Task(a.ID) == nil {
				t.Fatalf("unconfirmed or unauthorized deletion for %s", who)
			}
		}
		p.removeWork(a.ID)
		if p.Task(a.ID) != nil || len(p.Tasks) != 1 || p.Tasks[0].ID != b.ID || p.Tasks[0].Parent != "" || p.Tasks[0].Dependency != "" || len(p.Focus) != 1 || p.Focus[0].Task != b.ID || len(p.Attachments) != 2 || p.Attachments[0].Task != "" || p.Attachments[1].Task != b.ID {
			t.Fatalf("unexpected fallout after deleting %s", kind)
		}
	}
}

func TestRestoreWorkKeepsLaterEdits(t *testing.T) {
	p := ProjectRecord{ProjectData: projectsmodel.ProjectNew(), X: platform.AppItem{Owner: "owner"}}
	parent := projectsmodel.ProjectTaskNew("Parent")
	parent.Kind = "Milestone"
	a, b := projectsmodel.ProjectTaskNew("Child"), projectsmodel.ProjectTaskNew("New parent")
	a.Parent = parent.ID
	a.Dependency = parent.ID
	parent.Assignee = "revoked"
	p.Tasks = []projectsmodel.ProjectTask{parent, a, b}
	p.Log = []projectsmodel.ProjectEvent{{Task: parent.ID, Text: parent.Title}}
	p.Attachments = []projectsmodel.ProjectAttachment{{ID: "file", Task: parent.ID}}
	value := p.detachWork(parent.ID)
	if p.Task(parent.ID) != nil || p.Log[0].Text == parent.Title {
		t.Fatal("deleted title retained")
	}
	p.Task(a.ID).Parent = b.ID
	if err := p.reattachWork(value); err != nil {
		t.Fatal(err)
	}
	if p.Log[0].Text != parent.Title || p.Task(parent.ID).Assignee != "" || p.Task(a.ID).Parent != b.ID || p.Task(a.ID).Dependency != parent.ID || p.Attachments[0].Task != parent.ID {
		t.Fatal("incorrect restoration")
	}
	if err := p.reattachWork(value); err == nil {
		t.Fatal("applied restore twice")
	}
}
