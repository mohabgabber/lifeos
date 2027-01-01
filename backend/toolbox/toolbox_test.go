package toolbox

import (
	"fmt"
	toolboxmodel "lifeos/backend/toolbox/model"
	"strings"
	"testing"
)

func TestToolboxValidation(t *testing.T) {
	recipe := toolboxmodel.TbRecipe{Title: "Scans", Pattern: "{name}", Steps: []toolboxmodel.TbStep{{Op: "orient"}, {Op: "clean"}, {Op: "ocr"}}}
	ids := []string{}
	files := map[string]toolboxmodel.TbSource{}
	names := map[string]bool{}
	for i := range 300 {
		id := fmt.Sprint(i)
		ids = append(ids, id)
		files[id] = toolboxmodel.TbSource{Name: "Page.png", Size: 1200}
	}
	j, e := toolboxmodel.TbPlan(recipe, ids, files)
	if e != nil || len(j.Tasks) != 300 {
		t.Fatal(e)
	}
	for _, task := range j.Tasks {
		if names[task.Name] || !strings.HasSuffix(task.Name, ".pdf") {
			t.Fatal(task.Name)
		}
		names[task.Name] = true
	}
	if _, e = toolboxmodel.TbPlan(recipe, append(ids, "other"), files); e == nil {
		t.Fatal("count")
	}
	for _, step := range []toolboxmodel.TbStep{{Op: "resize", Args: map[string]string{"edge": "0"}}, {Op: "image", Args: map[string]string{"format": "x"}}, {Op: "shell"}, {Op: "merge"}, {Op: "hash", Args: map[string]string{"unknown": "1"}}} {
		if _, e = toolboxmodel.TbPlan(toolboxmodel.TbRecipe{Title: "bad", Steps: []toolboxmodel.TbStep{step}}, ids[:1], files); e == nil {
			t.Fatal(step.Op)
		}
	}
	if toolboxmodel.TbSafe("../private/a") != "__private_a" && strings.ContainsAny(toolboxmodel.TbSafe("../private/a"), "/\\") {
		t.Fatal("unsafe")
	}
}

func TestToolboxRedactionCoordinates(t *testing.T) {
	for _, frame := range []string{"", "sheet", "visible"} {
		args := map[string]string{"boxes": "1,10.2,20,89.8,80\n2,0,0,100,100"}
		if frame != "" {
			args["frame"] = frame
		}
		r := toolboxmodel.TbRecipe{Title: "Copy", Steps: []toolboxmodel.TbStep{{Op: "redact", Args: args}}}
		if e := toolboxmodel.TbCheckRecipe(&r); e != nil || frame == "" && args["frame"] != "sheet" {
			t.Fatal("page area", e)
		}
	}
	for _, bad := range []string{"1,0,0,0,8", "10,1,1,100,99", "1,20,4,3", "2,nan,0,1,2", "0,1,1,2,3", "81,0,0,1,1"} {
		r := toolboxmodel.TbRecipe{Title: "Bad", Steps: []toolboxmodel.TbStep{{Op: "redact", Args: map[string]string{"boxes": bad}}}}
		if toolboxmodel.TbCheckRecipe(&r) == nil {
			t.Fatal("bad rectangle", bad)
		}
	}
}

func TestToolboxPackageRecipeFlow(t *testing.T) {
	r := toolboxmodel.TbRecipe{Title: "Scans", Steps: []toolboxmodel.TbStep{{Op: "image_pdf"}, {Op: "pdf_images", Args: map[string]string{"format": "jpg"}}}}
	if err := toolboxmodel.TbCheckRecipe(&r); err != nil || r.Steps[0].Args["paper"] != "A4" || !toolboxmodel.TbFind(r.Steps[0].Op).Combine {
		t.Fatalf("image recipe: %+v %v", r, err)
	}
	r.Steps[1] = toolboxmodel.TbStep{Op: "resize"}
	if err := toolboxmodel.TbCheckRecipe(&r); err == nil {
		t.Fatal("impossible PDF to image resize accepted")
	}
}
