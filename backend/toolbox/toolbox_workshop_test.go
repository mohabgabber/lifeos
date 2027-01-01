package toolbox

import (
	"fmt"
	toolboxmodel "lifeos/backend/toolbox/model"
	"net"
	"testing"
)

func TestWorkshopOrderedBatchAndResume(t *testing.T) {
	recipe := toolboxmodel.TbRecipe{Title: "Prepare scanned documents", Steps: []toolboxmodel.TbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}, {Op: "size_limit", Args: map[string]string{"max": "10", "unit": "MB"}}}}
	sources := map[string]toolboxmodel.TbSource{}
	var ids []string
	for i := 0; i < 200; i++ {
		key := fmt.Sprintf("page%d", 199-i)
		sources[key] = toolboxmodel.TbSource{Name: key + ".png", Size: 8192}
		ids = append(ids, key)
	}
	j, err := toolboxmodel.TbPlan(recipe, ids, sources)
	if err != nil || len(j.Tasks) != 1 || j.Recipe.Steps[2].Args["lang"] != "eng+ara" || toolboxmodel.TbTargetBytes(j.Recipe.Steps[4]) != 10000000 {
		t.Fatal(err, j.Recipe)
	}
	task := j.Tasks[0]
	seen := map[string]bool{}
	for i, id := range ids {
		if task.Done != 0 || task.Cursor != i || task.Sources[i] != id {
			t.Fatal(task.Done, task.Cursor, id)
		}
		slot := task.WorkSlot(recipe, 2, i)
		if seen[slot] || slot == task.Slot {
			t.Fatal(slot)
		}
		seen[slot] = true
		for range 3 {
			task.Advance(recipe)
		}
	}
	if task.Done != 3 {
		t.Fatal("Combined before all pages completed")
	}
	task.Advance(recipe)
	task.Advance(recipe)
	if task.Done != 5 {
		t.Fatal("Missing final limit check")
	}
}

func TestWorkshopGuardrails(t *testing.T) {
	if toolboxmodel.TbHeaderMatches("png", []byte("%PDF-1.5")) || !toolboxmodel.TbHeaderMatches("jpg", []byte{255, 216, 255}) {
		t.Fatal("header mismatch")
	}
	for _, steps := range [][]toolboxmodel.TbStep{
		{{Op: "ocr"}, {Op: "merge"}, {Op: "merge"}},
		{{Op: "ocr"}, {Op: "resize"}},
		{{Op: "size_limit", Args: map[string]string{"unit": "GB"}}},
		{{Op: "size_limit", Args: map[string]string{"max": "97", "unit": "MiB"}}},
	} {
		r := toolboxmodel.TbRecipe{Title: "Invalid", Steps: steps}
		if toolboxmodel.TbCheckRecipe(&r) == nil {
			t.Fatal(steps)
		}
	}
	for in, want := range map[string]string{"png": "jpg", "mp3": "mp3", "mkv": "mp4", "pdf": "pdf"} {
		if out, e := toolboxmodel.TbNext(in, toolboxmodel.TbStep{Op: "size_limit"}); e != nil || out != want {
			t.Fatal(in, out, e)
		}
	}
}

func TestReplaceOneScanCheckpoint(t *testing.T) {
	recipe := toolboxmodel.TbRecipe{Title: "Scans", Pattern: "{name}", Steps: []toolboxmodel.TbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}}}
	sources := map[string]toolboxmodel.TbSource{"a": {Name: "a.png", Size: 400}, "b": {Name: "b.png", Size: 300}, "c": {Name: "c.png", Size: 200}, "d": {Name: "d.jpg", Size: 200}, "e": {Name: "e.mp3", Size: 100}}
	j, err := toolboxmodel.TbPlan(recipe, []string{"a", "b", "c"}, sources)
	if err != nil {
		t.Fatal(err)
	}
	task := &j.Tasks[0]
	task.Cursor = 1
	task.Done = 2
	task.Error = "damaged"
	for _, ids := range [][]string{{"c", "d", "a"}, {"a", "a", "c"}, {"a", "e", "c"}, {"a", "b", "c"}} {
		if _, e := toolboxmodel.TbReplaceScan(&j, ids, sources); e == nil {
			t.Fatal(ids)
		}
	}
	slot, e := toolboxmodel.TbReplaceScan(&j, []string{"a", "d", "c"}, sources)
	if e != nil || slot != "working-1" || task.Cursor != 1 || task.Done != 0 || task.Sources[0] != "a" || task.Names[1] != "d.jpg" {
		t.Fatal(slot, e, task)
	}
	task.Done = 3
	if _, e = toolboxmodel.TbReplaceScan(&j, []string{"a", "b", "c"}, sources); e == nil {
		t.Fatal("reopened merged sequence")
	}
}

func TestCorrectFailedCheckpoint(t *testing.T) {
	recipe := func() toolboxmodel.TbRecipe {
		return toolboxmodel.TbRecipe{Title: "Scan", Pattern: "{name}", Steps: []toolboxmodel.TbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}, {Op: "merge"}, {Op: "size_limit", Args: map[string]string{"max": "5", "unit": "MB"}}}}
	}
	j, err := toolboxmodel.TbPlan(recipe(), []string{"p1", "p2"}, map[string]toolboxmodel.TbSource{"p1": {Name: "a.png", Size: 1000}, "p2": {Name: "b.png", Size: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	j.Tasks[0].Error = "retry"
	j.Tasks[0].Done = 4
	change := recipe()
	change.Steps[4].Args["quality"] = "Compact"
	if err = toolboxmodel.TbCorrect(&j, change); err != nil || j.Tasks[0].Done != 4 || j.Recipe.Steps[4].Args["quality"] != "Compact" {
		t.Fatal(err, j)
	}
	bad := recipe()
	bad.Steps[0].Op = "rotate"
	if toolboxmodel.TbCorrect(&j, bad) == nil {
		t.Fatal("rewrote a completed step")
	}
	if toolboxmodel.TbQuality("1 63 0", 4000000) == "" || toolboxmodel.TbQuality("bad", 4000000) != "" {
		t.Fatal("quality report")
	}
}

func TestToolboxReplicaBoundaries(t *testing.T) {
	const base = "http://toolbox-worker:8093"
	local := net.IPv4(172, 19, 0, 4)
	if v := toolboxmodel.TbReplicaURLs(base, []net.IP{local, local, net.IPv4(8, 8, 8, 8)}); len(v) != 1 || v[0] != base {
		t.Fatal(v)
	}
	if v := toolboxmodel.TbReplicaURLs(base, []net.IP{local, local, net.IPv4(172, 19, 0, 5), net.IPv4(172, 19, 0, 6)}); len(v) != 2 || v[0] == v[1] {
		t.Fatal(v)
	}
	if v := toolboxmodel.TbReplicaURLs("https://custom.example", []net.IP{local, net.IPv4(172, 19, 0, 5)}); len(v) != 1 {
		t.Fatal(v)
	}
}
