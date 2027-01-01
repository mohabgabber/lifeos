package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"hash/crc32"
	"strings"
)

// Only portable structure is exported. Membership, links, integrations,
// activity, budgets, focus sessions and completion history stay in LifeOS.
type projectBundle struct {
	Title string        `json:"title"`
	Goal  string        `json:"goal"`
	Tasks []projectTask `json:"tasks"`
}

func projectStructure(src []projectTask) []projectTask {
	dst := make([]projectTask, 0, len(src))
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
func projectExport(p projectRecord) (fields, error) {
	data := projectBundle{p.Title, p.Goal, projectStructure(p.Tasks)}
	raw, e := json.Marshal(fields{"format": "lifeos", "format_version": "2.0", "schema": "lifeos.records/1", "package_id": "projects-" + p.x.ID, "destination": fields{"app": "projects", "module": "structure"}, "revision": p.x.Version, "records": []fields{{"id": p.x.ID, "data": data}}})
	if e != nil {
		return nil, e
	}
	if len(raw) > 512<<10 {
		return nil, bad("Select a project with a smaller structure")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	n := uint64(len(raw))
	f, e := z.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CRC32: crc32.ChecksumIEEE(raw), CompressedSize64: n, UncompressedSize64: n})
	if e != nil {
		return nil, e
	}
	if _, e = f.Write(raw); e != nil {
		return nil, e
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return fields{"archive": buf.Bytes()}, nil
}
func importProject(a appRequest, raw []byte) error {
	var b projectBundle
	if !strictData(raw, &b) {
		return bad("Check the project structure")
	}
	p := projectNew()
	p.Title = b.Title
	p.Goal = b.Goal
	for i, t := range b.Tasks {
		if t.ID == "" {
			t.ID = randomID()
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
	p.Tasks = projectStructure(b.Tasks)
	if err := p.validate(); err != nil {
		return err
	}
	_, err := a.save(appItem{Kind: "project", Audience: "private"}, p)
	return err
}
