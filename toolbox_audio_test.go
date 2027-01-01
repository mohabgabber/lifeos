package main

import (
	"testing"
)

func TestToolboxAudiobookAndSubtitlePlans(t *testing.T) {
	files := map[string]tbSource{"book": {Name: "Clear Audio.AAX", Size: 30}, "film": {Name: "part.mp4", Size: 4}, "sub": {Name: "captions.srt", Size: 10}}
	plan := func(op string, ids ...string) (tbJob, error) {
		return tbPlan(tbRecipe{Title: "Private", Steps: []tbStep{{Op: op}}}, ids, files)
	}
	job, e := plan("aax", "book")
	if e != nil || len(job.Tasks) != 1 || tbSuffix(job.Tasks[0].Name) != "mp3" || job.Academy {
		t.Fatal("AAX plan", job, e)
	}
	files["book"] = tbSource{Name: "Audio.aax", Size: tbAAXLimit}
	if _, e = plan("aax", "book"); e != nil {
		t.Fatal("long clear audiobook", e)
	}
	files["book"] = tbSource{Name: "Audio.aax", Size: tbAAXLimit + 1}
	if _, e = plan("aax", "book"); e == nil {
		t.Fatal("oversized audiobook accepted")
	}
	if _, e = plan("rename", "book"); e == nil {
		t.Fatal("audio limit applied to unrelated tool")
	}
	if _, e = plan("aax", "film"); e == nil {
		t.Fatal("accepted an unsupported audiobook")
	}
	if _, e = plan("mux", "sub", "film"); e == nil {
		t.Fatal("accepted reversed video and subtitle")
	}
	job, e = plan("mux", "film", "sub")
	if e != nil || len(job.Tasks) != 1 || tbSuffix(job.Tasks[0].Name) != "mkv" {
		t.Fatal("mux plan", job, e)
	}
}
