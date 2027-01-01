package toolbox

import (
	toolboxmodel "lifeos/backend/toolbox/model"
	"testing"
)

func TestToolboxAudiobookAndSubtitlePlans(t *testing.T) {
	files := map[string]toolboxmodel.TbSource{"book": {Name: "Clear Audio.AAX", Size: 30}, "film": {Name: "part.mp4", Size: 4}, "sub": {Name: "captions.srt", Size: 10}}
	plan := func(op string, ids ...string) (toolboxmodel.TbJob, error) {
		return toolboxmodel.TbPlan(toolboxmodel.TbRecipe{Title: "Private", Steps: []toolboxmodel.TbStep{{Op: op}}}, ids, files)
	}
	job, e := plan("aax", "book")
	if e != nil || len(job.Tasks) != 1 || toolboxmodel.TbSuffix(job.Tasks[0].Name) != "mp3" || job.Academy {
		t.Fatal("AAX plan", job, e)
	}
	files["book"] = toolboxmodel.TbSource{Name: "Audio.aax", Size: toolboxmodel.TbAAXLimit}
	if _, e = plan("aax", "book"); e != nil {
		t.Fatal("long clear audiobook", e)
	}
	files["book"] = toolboxmodel.TbSource{Name: "Audio.aax", Size: toolboxmodel.TbAAXLimit + 1}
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
	if e != nil || len(job.Tasks) != 1 || toolboxmodel.TbSuffix(job.Tasks[0].Name) != "mkv" {
		t.Fatal("mux plan", job, e)
	}
}
