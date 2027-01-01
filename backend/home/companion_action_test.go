package home

import (
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/worklab"
	worklabmodel "lifeos/backend/worklab/model"
	"testing"
)

func TestCompanionRemoveReference(t *testing.T) {
	p := worklab.NewCareerProfile()
	p.Version = 2
	p.References = []homemodel.BrowserReference{{ID: "first"}, {ID: "second"}}
	edit := worklabmodel.CareerInput{ID: "first", Version: 1, Key: "remove-reference"}
	if p.Configure(edit) == nil || len(p.References) != 2 {
		t.Fatal("stale assignment edit")
	}
	edit.Version = 2
	if err := p.Configure(edit); err != nil || len(p.References) != 1 || p.References[0].ID != "second" {
		t.Fatal("removed wrong reference", err)
	}
	if p.Configure(edit) == nil {
		t.Fatal("removed a different reference")
	}
}

func TestCompanionBrowserMix(t *testing.T) {
	m := homemodel.BrowserMix{Categories: map[string]float64{"Learning": 10}, Labels: map[string]float64{"Distracting": 2}, Hours: map[string]float64{"23": 2}, Switches: 2, Sustained: 10}
	if !m.Valid(10) || m.Valid(9.999) {
		t.Fatal("activity totals")
	}
	m.Categories["page?secret"] = 0
	if m.Valid(10) {
		t.Fatal("private key accepted")
	}
	delete(m.Categories, "page?secret")
	m.Hours["23"] = 3
	if m.Valid(10) {
		t.Fatal("hours exceed labeled time")
	}
}
