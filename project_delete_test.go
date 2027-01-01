package main

import "testing"

func TestProjectDeleteWork(t *testing.T) {
	for _, kind := range []string{"Task", "Milestone"} {
		p := projectRecord{projectData: projectNew(), x: appItem{ID: "project", owner: "owner", Version: 4}}
		p.Roles["editor"] = "Editor"
		p.Roles["viewer"] = "Viewer"
		a, b := projectTaskNew("First"), projectTaskNew("Second")
		a.Kind = kind
		b.Parent, b.Dependency = a.ID, a.ID
		p.Tasks = []projectTask{a, b}
		p.Attachments = []projectAttachment{{Task: a.ID}, {Task: b.ID}}
		p.Focus = []projectFocus{{Task: a.ID}, {Task: b.ID}}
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
			c := planCommand{Op: "deleteItem", Item: a.ID}
			if who == "viewer" {
				c.Values = planValues{"confirm": "delete"}
			}
			if _, err := p.apply(appRequest{appSession: appSession{member: member{ID: who}}}, nil, &c, nil); err == nil || p.task(a.ID) == nil {
				t.Fatalf("unconfirmed or unauthorized deletion for %s", who)
			}
		}
		p.removeWork(a.ID)
		if p.task(a.ID) != nil || len(p.Tasks) != 1 || p.Tasks[0].ID != b.ID || p.Tasks[0].Parent != "" || p.Tasks[0].Dependency != "" || len(p.Focus) != 1 || p.Focus[0].Task != b.ID || len(p.Attachments) != 2 || p.Attachments[0].Task != "" || p.Attachments[1].Task != b.ID {
			t.Fatalf("unexpected fallout after deleting %s", kind)
		}
	}
}

func TestRestoreWorkKeepsLaterEdits(t *testing.T) {
	p := projectRecord{projectData: projectNew(), x: appItem{owner: "owner"}}
	parent := projectTaskNew("Parent")
	parent.Kind = "Milestone"
	a, b := projectTaskNew("Child"), projectTaskNew("New parent")
	a.Parent = parent.ID
	a.Dependency = parent.ID
	parent.Assignee = "revoked"
	p.Tasks = []projectTask{parent, a, b}
	p.Log = []projectEvent{{Task: parent.ID, Text: parent.Title}}
	p.Attachments = []projectAttachment{{ID: "file", Task: parent.ID}}
	value := p.detachWork(parent.ID)
	if p.task(parent.ID) != nil || p.Log[0].Text == parent.Title {
		t.Fatal("deleted title retained")
	}
	p.task(a.ID).Parent = b.ID
	if err := p.reattachWork(value); err != nil {
		t.Fatal(err)
	}
	if p.Log[0].Text != parent.Title || p.task(parent.ID).Assignee != "" || p.task(a.ID).Parent != b.ID || p.task(a.ID).Dependency != parent.ID || p.Attachments[0].Task != parent.ID {
		t.Fatal("incorrect restoration")
	}
	if err := p.reattachWork(value); err == nil {
		t.Fatal("applied restore twice")
	}
}
