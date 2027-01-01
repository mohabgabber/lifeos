package main

import (
	"fmt"
	"net"
	"testing"
)

func TestWorkshopOrderedBatchAndResume(t *testing.T) {
	recipe := tbRecipe{Title: "Prepare scanned documents", Steps: []tbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}, {Op: "size_limit", Args: map[string]string{"max": "10", "unit": "MB"}}}}
	sources := map[string]tbSource{}
	var ids []string
	for i := 0; i < 200; i++ {
		key := fmt.Sprintf("page%d", 199-i)
		sources[key] = tbSource{key + ".png", 8192}
		ids = append(ids, key)
	}
	j, err := tbPlan(recipe, ids, sources)
	if err != nil || len(j.Tasks) != 1 || j.Recipe.Steps[2].Args["lang"] != "eng+ara" || tbTargetBytes(j.Recipe.Steps[4]) != 10000000 {
		t.Fatal(err, j.Recipe)
	}
	task := j.Tasks[0]
	seen := map[string]bool{}
	for i, id := range ids {
		if task.Done != 0 || task.Cursor != i || task.Sources[i] != id {
			t.Fatal(task.Done, task.Cursor, id)
		}
		slot := task.workSlot(recipe, 2, i)
		if seen[slot] || slot == task.Slot {
			t.Fatal(slot)
		}
		seen[slot] = true
		for range 3 {
			task.advance(recipe)
		}
	}
	if task.Done != 3 {
		t.Fatal("Combined before all pages completed")
	}
	task.advance(recipe)
	task.advance(recipe)
	if task.Done != 5 {
		t.Fatal("Missing final limit check")
	}
}

func TestWorkshopGuardrails(t *testing.T) {
	if tbHeaderMatches("png", []byte("%PDF-1.5")) || !tbHeaderMatches("jpg", []byte{255, 216, 255}) {
		t.Fatal("header mismatch")
	}
	for _, steps := range [][]tbStep{
		{{Op: "ocr"}, {Op: "merge"}, {Op: "merge"}},
		{{Op: "ocr"}, {Op: "resize"}},
		{{Op: "size_limit", Args: map[string]string{"unit": "GB"}}},
		{{Op: "size_limit", Args: map[string]string{"max": "97", "unit": "MiB"}}},
	} {
		r := tbRecipe{Title: "Invalid", Steps: steps}
		if tbCheckRecipe(&r) == nil {
			t.Fatal(steps)
		}
	}
	for in, want := range map[string]string{"png": "jpg", "mp3": "mp3", "mkv": "mp4", "pdf": "pdf"} {
		if out, e := tbNext(in, tbStep{Op: "size_limit"}); e != nil || out != want {
			t.Fatal(in, out, e)
		}
	}
}

func TestReplaceOneScanCheckpoint(t *testing.T) {
	recipe := tbRecipe{Title: "Scans", Pattern: "{name}", Steps: []tbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}}}
	sources := map[string]tbSource{"a": {"a.png", 400}, "b": {"b.png", 300}, "c": {"c.png", 200}, "d": {"d.jpg", 200}, "e": {"e.mp3", 100}}
	j, err := tbPlan(recipe, []string{"a", "b", "c"}, sources)
	if err != nil {
		t.Fatal(err)
	}
	task := &j.Tasks[0]
	task.Cursor = 1
	task.Done = 2
	task.Error = "damaged"
	for _, ids := range [][]string{{"c", "d", "a"}, {"a", "a", "c"}, {"a", "e", "c"}, {"a", "b", "c"}} {
		if _, e := tbReplaceScan(&j, ids, sources); e == nil {
			t.Fatal(ids)
		}
	}
	slot, e := tbReplaceScan(&j, []string{"a", "d", "c"}, sources)
	if e != nil || slot != "working-1" || task.Cursor != 1 || task.Done != 0 || task.Sources[0] != "a" || task.Names[1] != "d.jpg" {
		t.Fatal(slot, e, task)
	}
	task.Done = 3
	if _, e = tbReplaceScan(&j, []string{"a", "b", "c"}, sources); e == nil {
		t.Fatal("reopened merged sequence")
	}
}

func TestCorrectFailedCheckpoint(t *testing.T) {
	recipe := func() tbRecipe {
		return tbRecipe{Title: "Scan", Pattern: "{name}", Steps: []tbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}, {Op: "size_limit", Args: map[string]string{"max": "5", "unit": "MB"}}}}
	}
	j, err := tbPlan(recipe(), []string{"p1", "p2"}, map[string]tbSource{"p1": {"a.png", 1000}, "p2": {"b.png", 1000}})
	if err != nil {
		t.Fatal(err)
	}
	j.Tasks[0].Error = "retry"
	j.Tasks[0].Done = 4
	change := recipe()
	change.Steps[4].Args["quality"] = "Compact"
	if err = tbCorrect(&j, change); err != nil || j.Tasks[0].Done != 4 || j.Recipe.Steps[4].Args["quality"] != "Compact" {
		t.Fatal(err, j)
	}
	bad := recipe()
	bad.Steps[0].Op = "rotate"
	if tbCorrect(&j, bad) == nil {
		t.Fatal("rewrote a completed step")
	}
	if tbQuality("1 63 0", 4000000) == "" || tbQuality("bad", 4000000) != "" {
		t.Fatal("quality report")
	}
}

func TestToolboxReplicaBoundaries(t *testing.T) {
	const base = "http://toolbox-worker:8093"
	local := net.IPv4(172, 19, 0, 4)
	if v := tbReplicaURLs(base, []net.IP{local, local, net.IPv4(8, 8, 8, 8)}); len(v) != 1 || v[0] != base {
		t.Fatal(v)
	}
	if v := tbReplicaURLs(base, []net.IP{local, local, net.IPv4(172, 19, 0, 5), net.IPv4(172, 19, 0, 6)}); len(v) != 2 || v[0] == v[1] {
		t.Fatal(v)
	}
	if v := tbReplicaURLs("https://custom.example", []net.IP{local, net.IPv4(172, 19, 0, 5)}); len(v) != 1 {
		t.Fatal(v)
	}
}
