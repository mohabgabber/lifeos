package journal

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"testing"
)

func TestDiaryDocumentValidation(t *testing.T) {
	in := diaryInput{}
	in.Text = "Read 📚\nPractice"
	in.Refs = []diaryRef{{App: "location", Title: "Home"}}
	idx := 0
	in.Media = []string{"one", "two"}
	d := &diaryDocument{Schema: 1, Cover: "one", Blocks: []diaryBlock{
		{ID: "a", Type: "heading", Text: "Read 📚", Marks: []diaryMark{{Style: "bold", Start: 5, End: 7}}},
		{ID: "b", Type: "check", Text: "Practice", Checked: true},
		{ID: "c", Type: "reference", Reference: &idx},
		{ID: "d", Type: "gallery", Media: []string{"one", "two"}},
	}}
	in.Document = d
	if err := in.validateDocument(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*diaryBlock){
		"split emoji": func(b *diaryBlock) { b.Marks = []diaryMark{{Start: 0, End: 6, Style: "italic"}} },
		"unsafe link": func(b *diaryBlock) {
			b.Marks = []diaryMark{{Start: 0, End: 3, Style: "link", URL: "javascript:alert(1)"}}
		},
		"duplicate id":      func(b *diaryBlock) { b.ID = "b" },
		"mismatch":          func(b *diaryBlock) { b.Text = "Other words" },
		"unrecognized type": func(b *diaryBlock) { b.Type = "html" },
		"unexpected media":  func(b *diaryBlock) { b.Media = []string{"two"} },
	} {
		orig := d.Blocks[0]
		mutate(&d.Blocks[0])
		if in.validateDocument() == nil {
			t.Fatal(name)
		}
		d.Blocks[0] = orig
	}
	idx = 1
	if in.validateDocument() == nil {
		t.Fatal("stale reference")
	}
	if err := (diaryInput{}).validateDocument(); err != nil {
		t.Fatal(err)
	}
}

func TestDiaryReplayRequiresExactRevisionContentAndOwnership(t *testing.T) {
	body := diaryBody{Title: "Private", Text: "My notes", Refs: []diaryRef{}, Document: &diaryDocument{Schema: 1, Blocks: []diaryBlock{{ID: "b1", Type: "quote", Text: "My notes"}}}}
	saved := DiaryEntry{ID: "entry", Version: 2, diaryBody: body, Media: []diaryMedia{{ID: "m1"}, {ID: "m2"}}}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	item := platform.AppItem{ID: "entry", Version: 2, Data: data, Kind: "entry", Audience: "private", Owned: true}
	in := diaryInput{Draft: "nonce", Version: 1, diaryBody: body, Media: []string{"m1", "m2"}}
	if _, ok := in.replay(item); !ok {
		t.Fatal("expected exact replay")
	}
	for _, mutate := range []func(*diaryInput, *platform.AppItem){
		func(v *diaryInput, _ *platform.AppItem) { v.Title = "Updated" },
		func(v *diaryInput, _ *platform.AppItem) { v.Media = []string{"m2", "m1"} },
		func(v *diaryInput, _ *platform.AppItem) { v.Version = 0 },
		func(v *diaryInput, _ *platform.AppItem) { v.Document = nil },
		func(_ *diaryInput, x *platform.AppItem) { x.Owned = false },
		func(_ *diaryInput, x *platform.AppItem) { x.Audience = "household" },
	} {
		a, b := in, item
		mutate(&a, &b)
		if _, ok := a.replay(b); ok {
			t.Fatal("invalid replay")
		}
	}
}
